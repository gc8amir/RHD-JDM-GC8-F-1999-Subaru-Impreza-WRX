package server

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"gc8tune/internal/ssm"
)

// This file stores owner-named requests independently of the automatic
// last selection in live-settings.json. Applying one still goes through
// the normal explicit-channel selection and original recording metadata.
const namedProfilesFile = "logging-profiles.json"

type namedProfileKey struct {
	Name  string `json:"name"`
	ROMID string `json:"romId"`
	SSMID string `json:"ssmId"`
}

type namedProfileRequest struct {
	namedProfileKey
	Expected []string `json:"expectedParams,omitempty"` // channel preview shown by this window
}

type namedProfile struct {
	namedProfileKey
	Params []string `json:"params"`
}

func (k namedProfileKey) sameECU(rom, ssmID string) bool {
	return strings.EqualFold(k.ROMID, rom) && strings.EqualFold(k.SSMID, ssmID)
}

func (k namedProfileKey) matches(p namedProfile) bool {
	return k.sameECU(p.ROMID, p.SSMID) && strings.EqualFold(k.Name, p.Name)
}

func (k namedProfileKey) validate() error {
	if strings.TrimSpace(k.Name) == "" || utf8.RuneCountInString(k.Name) > 64 || strings.IndexFunc(k.Name, unicode.IsControl) >= 0 {
		return errors.New("give the logging profile a name of 1 to 64 characters without control characters")
	}
	if _, err := hex.DecodeString(k.ROMID); err != nil || len(k.ROMID) != 10 {
		return errors.New("the logging profile needs the ten-digit ECU firmware ID")
	}
	if _, err := hex.DecodeString(k.SSMID); err != nil || len(k.SSMID) != 6 {
		return errors.New("the logging profile needs the six-digit SSM ID")
	}
	return nil
}

func (p namedProfile) validate() error {
	if err := p.namedProfileKey.validate(); err != nil {
		return err
	}
	if len(p.Params) == 0 {
		return errors.New("choose at least one logging channel")
	}
	for i, id := range p.Params {
		if _, ok := ssm.ParamByID(id); !ok || slices.Contains(p.Params[:i], id) {
			return fmt.Errorf("unknown or duplicate logging channel %q", id)
		}
	}
	return nil
}

// The caller holds setMu through read/modify/replace. Return a read error
// instead of replacing an unreadable file with somebody's new profile.
func (sv *Server) readNamedProfiles() ([]namedProfile, error) {
	path := filepath.Join(sv.cfg.DataDir, namedProfilesFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []namedProfile{}, nil
	}
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("%s contains invalid UTF-8", namedProfilesFile)
	}
	var profiles []namedProfile
	if err := json.Unmarshal(data, &profiles); err != nil || profiles == nil {
		return nil, fmt.Errorf("could not read %s as a list of named profiles", namedProfilesFile)
	}
	for i, p := range profiles {
		if err := p.validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", namedProfilesFile, err)
		}
		if slices.ContainsFunc(profiles[:i], p.matches) {
			return nil, fmt.Errorf("%s contains duplicate names for the same ECU", namedProfilesFile)
		}
	}
	return profiles, nil
}

func (sv *Server) hNamedProfiles(w http.ResponseWriter, r *http.Request) {
	sv.setMu.Lock()
	defer sv.setMu.Unlock()
	profiles, err := sv.readNamedProfiles()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"profiles": profiles})
}

func (sv *Server) hChangeNamedProfile(w http.ResponseWriter, r *http.Request) {
	var req struct {
		namedProfile
		Remove bool `json:"remove"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	p := req.namedProfile
	p.Name = strings.TrimSpace(p.Name)
	p.ROMID, p.SSMID = strings.ToUpper(p.ROMID), strings.ToUpper(p.SSMID)
	if err := p.validate(); err != nil {
		fail(w, 422, err.Error())
		return
	}
	if !req.Remove {
		st := sv.live.status()
		if (st.State != "on" && st.State != "silent") || st.Sim || !p.sameECU(st.ROMID, st.SSMID) {
			fail(w, 409, "connect to the ECU with these firmware and SSM IDs to save its channel profile")
			return
		}
	}
	sv.setMu.Lock()
	defer sv.setMu.Unlock()
	// Lock a stable name across app instances. The JSON itself is replaced
	// on every write, so locking its old file would leave the new one exposed.
	if err := os.MkdirAll(sv.cfg.DataDir, 0o755); err != nil {
		fail(w, 500, err.Error())
		return
	}
	lock, err := os.OpenFile(filepath.Join(sv.cfg.DataDir, namedProfilesFile+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer lock.Close() // closing the handle releases the lock on both platforms
	if err := lockCapture(lock); err != nil {
		if captureBusy(err) {
			fail(w, 409, "another gc8tune window is saving logging profiles; try again")
		} else {
			fail(w, 500, err.Error())
		}
		return
	}
	profiles, err := sv.readNamedProfiles()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	i := slices.IndexFunc(profiles, p.matches)
	switch {
	case req.Remove && (i < 0 || !slices.Equal(profiles[i].Params, p.Params)):
		fail(w, 409, "this logging profile has changed; choose it again before removing it")
		return
	case req.Remove:
		profiles = slices.Delete(profiles, i, i+1)
	case i >= 0:
		fail(w, 409, "this ECU already has a profile with that name")
		return
	default:
		profiles = append(profiles, p)
	}
	if err := writeSettingsFile(sv.cfg.DataDir, namedProfilesFile, profiles); err != nil {
		fail(w, 500, "could not save the logging profile: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"profiles": profiles})
}

// Resolve the name before opening a port. Called under linkMu while off.
// A second identity check uses the ECU's fresh reply before selecting values.
func (sv *Server) prepareNamedProfile(req *connectRequest) error {
	k := req.Named
	if err := k.validate(); err != nil {
		return err
	}
	if req.Port == SimPort || req.Profile != "" || req.Standard || req.Params != nil {
		return errors.New("a named profile requires a hardware port and no other channel selection")
	}
	st := sv.live.status()
	if st.State != "off" || st.Recording {
		return errors.New("stop any recording and disconnect before selecting a named logging profile")
	}
	sv.setMu.Lock()
	defer sv.setMu.Unlock()
	profiles, err := sv.readNamedProfiles()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(profiles, k.matches)
	if i < 0 {
		return errors.New("no named logging profile with that name exists for these ECU IDs")
	}
	if k.Expected != nil && !slices.Equal(k.Expected, profiles[i].Params) {
		return errors.New("the saved profile changed since it was displayed; review its channels and connect again")
	}
	for _, id := range profiles[i].Params {
		p, _ := ssm.ParamByID(id)
		if p.CapByte == 0 && !req.Unverified {
			return fmt.Errorf("the named profile requests %s; explicitly enable unconfirmed channels before connecting", p.Name)
		}
	}
	req.Named.namedProfileKey = profiles[i].namedProfileKey
	req.Params = profiles[i].Params
	return nil
}
