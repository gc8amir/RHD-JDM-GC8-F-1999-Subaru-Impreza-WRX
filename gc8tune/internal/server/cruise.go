package server

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type cruiseDrive struct {
	DriveID  string    `json:"driveId"`
	LogSHA   string    `json:"logSHA"`
	LogName  string    `json:"logName"`
	PairedAt time.Time `json:"pairedAt"`
}

type cruiseAssignment struct {
	ID         int           `json:"id"`
	TuneSHA    string        `json:"tuneSHA"`
	TuneName   string        `json:"tuneName"`
	Hardware   string        `json:"hardware"`
	Fuel       string        `json:"fuel"`
	AttestedAt time.Time     `json:"attestedAt"`
	Drives     []cruiseDrive `json:"drives"`
}

// Each journal entry is either an owner installation attestation or one paired
// drive. An installation entry also retains the exact tune bytes in its directory.
type cruiseEvent struct {
	Version      int               `json:"version"`
	AssignmentID int               `json:"assignmentId"`
	Install      *cruiseAssignment `json:"install,omitempty"`
	Pair         *cruiseDrive      `json:"pair,omitempty"`
}

type cruiseHistory struct {
	events int
	visits []cruiseAssignment
}

func (h *cruiseHistory) active() *cruiseAssignment {
	if len(h.visits) == 0 {
		return nil
	}
	return &h.visits[len(h.visits)-1]
}

func originalHash(s string) bool {
	if len(s) != 64 || s != strings.ToLower(s) {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (h *cruiseHistory) previousDrive(d cruiseDrive) (*cruiseAssignment, *cruiseDrive) {
	for i := range h.visits {
		assignment := &h.visits[i]
		for j := range assignment.Drives {
			old := &assignment.Drives[j]
			if old.LogSHA == d.LogSHA || strings.EqualFold(old.DriveID, d.DriveID) {
				return assignment, old
			}
		}
	}
	return nil, nil
}

func (h *cruiseHistory) accept(e cruiseEvent) error {
	if e.Version != 1 || (e.Install == nil) == (e.Pair == nil) {
		return errors.New("unrecognized cruise record")
	}
	if a := e.Install; a != nil {
		if e.AssignmentID != len(h.visits)+1 || a.ID != e.AssignmentID || !originalHash(a.TuneSHA) ||
			a.Hardware == "" || a.Fuel == "" || a.AttestedAt.IsZero() || len(a.Drives) != 0 {
			return errors.New("invalid installation record")
		}
		h.visits = append(h.visits, *a)
	} else {
		a := h.active()
		d := e.Pair
		owner, _ := h.previousDrive(*d)
		if a == nil || e.AssignmentID != a.ID || !originalHash(d.LogSHA) || d.DriveID == "" || d.PairedAt.IsZero() || owner != nil {
			return errors.New("invalid or repeated cruise drive")
		}
		a.Drives = append(a.Drives, *d)
	}
	h.events++
	return nil
}

func (sv *Server) cruiseDir() string {
	return filepath.Join(sv.cfg.DataDir, "cruise-assignments")
}

// Read the committed entries in sequence. Interrupted writes use .pending-*
// directories and never appear in the history. A damaged entry blocks changes.
func (sv *Server) readCruiseHistory() (*cruiseHistory, error) {
	dir := sv.cruiseDir()
	items, err := os.ReadDir(dir)
	h := &cruiseHistory{}
	if errors.Is(err, os.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".pending-") {
			continue
		}
		if item.Name() != fmt.Sprintf("%012d", h.events+1) || !item.IsDir() {
			return nil, errors.New("unexpected file or missing entry in cruise history")
		}
		path := filepath.Join(dir, item.Name())
		data, err := os.ReadFile(filepath.Join(path, "record.json"))
		if err != nil {
			return nil, err
		}
		var e cruiseEvent
		if err = json.Unmarshal(data, &e); err != nil {
			return nil, err
		}
		if err = h.accept(e); err != nil {
			return nil, err
		}
		if e.Install != nil {
			tune, err := os.ReadFile(filepath.Join(path, "installed.tune"))
			if err != nil || sha(tune) != e.Install.TuneSHA {
				return nil, errors.New("an installed tune snapshot is missing or no longer matches its fingerprint")
			}
		}
	}
	return h, nil
}

func syncCruiseFile(name string, data []byte) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

var errConcurrentCruise = errors.New("another session updated the cruise assignment; refresh and retry")

// Publishing a complete, nonempty directory also prevents two program instances
// sharing the data folder from replacing each other's entry for the same number.
func (sv *Server) commitCruise(h *cruiseHistory, e cruiseEvent, tune []byte) error {
	if err := h.accept(e); err != nil {
		return err
	}
	dir := sv.cruiseDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if e.Install != nil {
		if sha(tune) != e.Install.TuneSHA {
			return errors.New("the open tune bytes no longer match their original fingerprint")
		}
		if err = syncCruiseFile(filepath.Join(tmp, "installed.tune"), tune); err != nil {
			return err
		}
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err = syncCruiseFile(filepath.Join(tmp, "record.json"), data); err != nil {
		return err
	}
	final := filepath.Join(dir, fmt.Sprintf("%012d", h.events))
	if err = os.Rename(tmp, final); err != nil {
		if _, exists := os.Stat(final); exists == nil {
			return errConcurrentCruise
		}
	}
	return err
}

type cruiseOpenLog struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	SHA  string `json:"sha256"`
}

type cruiseStatus struct {
	Status                string            `json:"status"`
	NextStep              string            `json:"nextStep"`
	LoadedTuneSHA         string            `json:"loadedTuneSHA"`
	AnalysisHold          string            `json:"analysisHold,omitempty"`
	BaselineSHA           string            `json:"baselineSHA"`
	Active                *cruiseAssignment `json:"active"`
	Logs                  []cruiseOpenLog   `json:"logs"`
	LoadEscalationAllowed bool              `json:"loadEscalationAllowed"`
}

func (sv *Server) cruiseStatus(h *cruiseHistory) cruiseStatus {
	current := sv.s.current
	v := cruiseStatus{Active: h.active()}
	if current != nil {
		v.LoadedTuneSHA = current.SHA
		v.AnalysisHold = current.ViewOnly
	}
	if len(h.visits) > 0 {
		v.BaselineSHA = h.visits[0].TuneSHA
	}
	for _, l := range sv.s.logs {
		if l.Source != "demo" && l.Log.SourceSHA != "" {
			v.Logs = append(v.Logs, cruiseOpenLog{ID: l.ID, Name: l.Name, SHA: l.Log.SourceSHA})
		}
	}
	switch {
	case current == nil:
		v.Status, v.NextStep = "open_tune", "Open the exact installed tune as the current tune."
	case current.Demo || defSet.Unexpected(current.File) != "":
		v.Status, v.NextStep = "unsupported_tune", "Open a supported owner tune to record an installation."
	case v.Active == nil || current.SHA != v.Active.TuneSHA:
		v.Status, v.NextStep = "attest_install", "Confirm which tune is installed and record the hardware and fuel used."
	case len(v.Active.Drives) == 0:
		v.Status, v.NextStep = "pair_drive", "Pair an original cruise recording taken after installation under the recorded hardware and fuel conditions."
	case current.ViewOnly != "":
		v.Status, v.NextStep = "paired_read_only", "The drive is paired. Calibration analysis is on hold until the file layout is qualified."
	default:
		v.Status, v.NextStep = "review_cruise", "Review the paired drive for warm, steady closed-loop cruise coverage. Operating conditions and measured mixture under load remain unverified."
	}
	return v
}

func cruiseError(w http.ResponseWriter, err error) {
	if errors.Is(err, errConcurrentCruise) {
		fail(w, http.StatusConflict, err.Error())
		return
	}
	fail(w, http.StatusInternalServerError, "Cannot read or save the cruise history: "+err.Error())
}

func (sv *Server) hCruiseStatus(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	h, err := sv.readCruiseHistory()
	if err != nil {
		cruiseError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sv.cruiseStatus(h))
}

func (sv *Server) currentCruiseTune(w http.ResponseWriter, expected string) bool {
	v := sv.s.current
	if v == nil || expected == "" || expected != v.SHA {
		fail(w, http.StatusConflict, "Reopen the expected current tune and verify its fingerprint.")
		return false
	}
	if v.Demo || defSet.Unexpected(v.File) != "" {
		fail(w, http.StatusUnprocessableEntity, "Installation evidence requires an owner file with the supported ROM and car identity.")
		return false
	}
	return true
}

func (sv *Server) hCruiseInstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TuneSHA   string `json:"tuneSHA"`
		Previous  *int   `json:"previousAssignment"`
		Hardware  string `json:"hardware"`
		Fuel      string `json:"fuel"`
		Confirmed bool   `json:"confirmed"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Hardware = strings.TrimSpace(req.Hardware)
	req.Fuel = strings.TrimSpace(req.Fuel)
	if !req.Confirmed || req.Previous == nil || req.Hardware == "" || req.Fuel == "" || len(req.Hardware) > 2000 || len(req.Fuel) > 1000 {
		fail(w, 422, "Confirm the installation, identify the previous assignment, and describe the hardware and fuel.")
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.currentCruiseTune(w, req.TuneSHA) {
		return
	}
	h, err := sv.readCruiseHistory()
	if err != nil {
		cruiseError(w, err)
		return
	}
	count := len(h.visits)
	// A retry names the predecessor of the active installation. A fresh
	// attestation names the active installation, even for identical tune bytes.
	if a := h.active(); a != nil && *req.Previous == count-1 &&
		a.TuneSHA == req.TuneSHA && a.Hardware == req.Hardware && a.Fuel == req.Fuel {
		writeJSON(w, 200, sv.cruiseStatus(h))
		return
	}
	if *req.Previous != count {
		fail(w, 409, "The installed assignment changed. Refresh and verify the tune again.")
		return
	}
	c := sv.s.current
	a := cruiseAssignment{ID: count + 1, TuneSHA: c.SHA, TuneName: c.Name, Hardware: req.Hardware, Fuel: req.Fuel, AttestedAt: time.Now().UTC()}
	if err = sv.commitCruise(h, cruiseEvent{Version: 1, AssignmentID: a.ID, Install: &a}, c.File.Bytes()); err != nil {
		cruiseError(w, err)
		return
	}
	writeJSON(w, 200, sv.cruiseStatus(h))
}

func (sv *Server) hCruisePair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AssignmentID int    `json:"assignmentId"`
		TuneSHA      string `json:"tuneSHA"`
		LogID        int    `json:"logId"`
		LogSHA       string `json:"logSHA"`
		DriveID      string `json:"driveId"`
		Confirmed    bool   `json:"confirmed"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.DriveID = strings.Join(strings.Fields(req.DriveID), " ")
	if !req.Confirmed || req.AssignmentID <= 0 || req.LogID <= 0 || !originalHash(req.LogSHA) || req.DriveID == "" || len(req.DriveID) > 160 {
		fail(w, 422, "Identify the drive and confirm the recording was taken on this installed tune, hardware and fuel.")
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.currentCruiseTune(w, req.TuneSHA) {
		return
	}
	h, err := sv.readCruiseHistory()
	if err != nil {
		cruiseError(w, err)
		return
	}
	a := h.active()
	if a == nil || a.ID != req.AssignmentID || a.TuneSHA != req.TuneSHA {
		fail(w, 409, "The recording must be paired to the active installed revision. Refresh and verify the assignment.")
		return
	}
	var selected *logEntry
	for _, l := range sv.s.logs {
		if l.ID == req.LogID {
			selected = l
			break
		}
	}
	if selected == nil || selected.Source == "demo" || selected.Log.SourceSHA != req.LogSHA {
		fail(w, 409, "The selected original recording is unavailable or has changed. Reopen it and check the fingerprint.")
		return
	}
	d := cruiseDrive{DriveID: req.DriveID, LogSHA: selected.Log.SourceSHA, LogName: selected.Name, PairedAt: time.Now().UTC()}
	if owner, old := h.previousDrive(d); old != nil {
		if owner.ID == a.ID && old.LogSHA == d.LogSHA && strings.EqualFold(old.DriveID, d.DriveID) {
			writeJSON(w, 200, sv.cruiseStatus(h))
		} else {
			fail(w, 409, "This recording or physical drive is already paired. Use a different drive for new evidence.")
		}
		return
	}
	if err = sv.commitCruise(h, cruiseEvent{Version: 1, AssignmentID: a.ID, Pair: &d}, nil); err != nil {
		cruiseError(w, err)
		return
	}
	writeJSON(w, 200, sv.cruiseStatus(h))
}
