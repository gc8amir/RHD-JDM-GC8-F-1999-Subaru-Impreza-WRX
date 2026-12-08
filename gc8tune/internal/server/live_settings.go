package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gc8tune/internal/ssm"
)

// liveSettingsFile is the file in the data folder that keeps what the live
// link remembers between runs: the port the tuner last answered on, the
// values chosen for each ECU (by the firmware id it reports), and the
// wideband controller last started. projectLAMBDA keeps "logging profiles"
// tied to an ECU id in the same spirit; nothing of its files is read or
// written here.
const liveSettingsFile = "live-settings.json"

// maxProfiles bounds the number of ECUs whose choice is kept. This program
// is for one car; a handful is plenty.
const maxProfiles = 50

type liveSettings struct {
	LastPort string `json:"lastPort,omitempty"`
	// LastDevice is the Bluetooth address of the device behind LastPort,
	// when Windows listed that port as an outgoing port of its own
	// Bluetooth serial service while the ECU answered there (see
	// rememberPort and rememberedPort).
	LastDevice string              `json:"lastDevice,omitempty"`
	Profiles   map[string][]string `json:"profiles,omitempty"` // firmware id → ids of the values asked for (see askedFor)
	// Wideband is the wideband controller last started (see
	// rememberController).
	Wideband *widebandSettings `json:"wideband,omitempty"`
}

// widebandSettings is the wideband controller the owner last started: its
// port, the unit it was set to send, and what the port list said of the
// port then, where it said anything. It is given back to the page to fill
// in its choice. The controller is started only when the owner starts it.
type widebandSettings struct {
	Port string       `json:"port"`
	Unit string       `json:"unit"`
	USB  *usbIdentity `json:"usb,omitempty"`
}

// keptController is what the settings keep of a controller started on port
// with unit, whose port the list gave usb for.
func keptController(port, unit string, usb usbIdentity) *widebandSettings {
	out := &widebandSettings{Port: port, Unit: unit}
	if usb.known() {
		out.USB = &usb
	}
	return out
}

// clone is a copy of s that shares nothing with it.
func (s *widebandSettings) clone() *widebandSettings {
	if s == nil {
		return nil
	}
	out := *s
	if s.USB != nil {
		usb := *s.USB
		out.USB = &usb
	}
	return &out
}

// equal says whether s and o keep the same.
func (s *widebandSettings) equal(o *widebandSettings) bool {
	if s == nil || o == nil {
		return s == o
	}
	if s.Port != o.Port || s.Unit != o.Unit || (s.USB == nil) != (o.USB == nil) {
		return false
	}
	return s.USB == nil || *s.USB == *o.USB
}

// loadLiveSettings reads what an earlier run kept. A file that is not there
// is no settings; one that cannot be read is said so and left as it is until
// something is remembered again.
func loadLiveSettings(path string) (liveSettings, error) {
	out := liveSettings{Profiles: map[string][]string{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var disk liveSettings
	if err := json.Unmarshal(data, &disk); err != nil {
		return out, fmt.Errorf("%s does not hold what this program wrote there (%v)", filepath.Base(path), err)
	}
	out.LastPort = strings.TrimSpace(disk.LastPort)
	if out.LastPort != "" && validBluetoothAddress(disk.LastDevice) {
		out.LastDevice = strings.ToUpper(disk.LastDevice)
	}
	// A controller is kept only with a port other than the simulated car
	// and one of the two units.
	if wb := disk.Wideband; wb != nil {
		port := strings.TrimSpace(wb.Port)
		if port != "" && portKey(port) != portKey(SimPort) && (wb.Unit == unitLambda || wb.Unit == unitAFR) {
			var usb usbIdentity
			if wb.USB != nil {
				usb = *wb.USB
			}
			out.Wideband = keptController(port, wb.Unit, usb)
		}
	}
	known := map[string]bool{}
	for _, p := range ssm.Params {
		known[p.ID] = true
	}
	for rom, ids := range disk.Profiles {
		rom = strings.ToUpper(strings.TrimSpace(rom))
		var keep []string
		seen := map[string]bool{}
		for _, id := range ids {
			if known[id] && !seen[id] {
				keep = append(keep, id)
				seen[id] = true
			}
		}
		if rom == "" || len(keep) == 0 || len(out.Profiles) >= maxProfiles {
			continue
		}
		out.Profiles[rom] = keep
	}
	return out, nil
}

// saveLiveSettings writes the settings to the data folder: to a file beside
// the one that is kept, which then takes its place, so that a write that
// fails half way leaves the settings of before. The caller holds setMu.
func (sv *Server) saveLiveSettings() error {
	return writeSettingsFile(sv.cfg.DataDir, liveSettingsFile, sv.liveSet)
}

func writeSettingsFile(dir, name string, settings any) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	_, err = writeTo(tmp, append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// changeLiveSettings applies change to the settings and writes them. A
// change that changes nothing writes nothing. A failed write is noted (the
// settings still hold until the program ends) and logged.
func (sv *Server) changeLiveSettings(change func(s *liveSettings) bool) {
	sv.setMu.Lock()
	defer sv.setMu.Unlock()
	if sv.liveSet.Profiles == nil {
		sv.liveSet.Profiles = map[string][]string{}
	}
	if !change(&sv.liveSet) {
		return
	}
	if err := sv.saveLiveSettings(); err != nil {
		sv.liveSetNote = fmt.Sprintf("What the live link remembers (the tuner's port, the values chosen for this ECU, the wideband controller's port and unit) could not be written to %s (%v). It holds until the program ends.", filepath.Join(sv.cfg.DataDir, liveSettingsFile), err)
		log.Printf("live settings not written: %v", err)
		return
	}
	sv.liveSetNote = ""
}

// rememberPort keeps the port a real ECU answered on and, for an outgoing
// Bluetooth port, the address of the device behind it, as Windows' records
// said it was while the ECU answered there (id, from bindIdentity), not as
// they say later. Where the records said nothing of the port, the address
// kept with the same port stays.
//
// A port a wideband controller holds is not kept: it is not the tuner's.
func (sv *Server) rememberPort(port string, id portIdentity) {
	if port == "" || port == SimPort || sv.live.controllerHolds(port) {
		return
	}
	device := id.device
	sv.changeLiveSettings(func(s *liveSettings) bool {
		if !id.known && strings.EqualFold(s.LastPort, port) {
			device = s.LastDevice
		}
		if s.LastPort == port && s.LastDevice == device {
			return false
		}
		s.LastPort, s.LastDevice = port, device
		return true
	})
}

// rememberController keeps the wideband controller started on port, with
// the unit it was set to send and what the port list gave for its port
// (usb), for the page to fill in its choice next time.
func (sv *Server) rememberController(port, unit string, usb usbIdentity) {
	kept := keptController(port, unit, usb)
	sv.changeLiveSettings(func(s *liveSettings) bool {
		if s.Wideband.equal(kept) {
			return false
		}
		s.Wideband = kept
		return true
	})
}

// askedFor is what a request for values by id is remembered as: the values
// asked for that this program knows, each once, in the order this program
// reads them. A value the connection could not deliver is among them. What
// is kept for an ECU is what was asked for, and each connect reads of it
// what the ECU offers then (chooseValues); kept as what one connection
// delivered, a value the ECU did not offer once would never be read again.
// An id this program does not know is not kept: nothing can be read for it,
// and loadLiveSettings would drop it.
func askedFor(ids []string) []string {
	asked := map[string]bool{}
	for _, id := range ids {
		asked[id] = true
	}
	var out []string
	for _, p := range ssm.Params {
		if asked[p.ID] {
			out = append(out, p.ID)
		}
	}
	return out
}

// rememberChoice keeps the values chosen for the ECU with this firmware id;
// with no values it forgets the choice.
func (sv *Server) rememberChoice(rom string, ids []string) {
	rom = strings.ToUpper(strings.TrimSpace(rom))
	if rom == "" {
		return
	}
	sv.changeLiveSettings(func(s *liveSettings) bool {
		old, had := s.Profiles[rom]
		if len(ids) == 0 {
			if !had {
				return false
			}
			delete(s.Profiles, rom)
			return true
		}
		if had && strings.Join(old, ",") == strings.Join(ids, ",") {
			return false
		}
		if !had && len(s.Profiles) >= maxProfiles {
			// The oldest cannot be told from the others; the one first in
			// order goes, so that the newest choice is kept.
			roms := make([]string, 0, len(s.Profiles))
			for r := range s.Profiles {
				roms = append(roms, r)
			}
			sort.Strings(roms)
			delete(s.Profiles, roms[0])
		}
		s.Profiles[rom] = append([]string(nil), ids...)
		return true
	})
}

// liveMemory returns what the live link remembers, and a note when it could
// not be read or written.
func (sv *Server) liveMemory() (liveSettings, string) {
	sv.setMu.Lock()
	defer sv.setMu.Unlock()
	out := liveSettings{LastPort: sv.liveSet.LastPort, LastDevice: sv.liveSet.LastDevice, Profiles: map[string][]string{}, Wideband: sv.liveSet.Wideband.clone()}
	for rom, ids := range sv.liveSet.Profiles {
		out.Profiles[rom] = append([]string(nil), ids...)
	}
	return out, sv.liveSetNote
}

type liveChoice struct {
	mode      string
	requested []string
	params    []ssm.Param
	note      string
	omitted   []omittedLiveParam
	leftOut   []string // values asked for that the ECU did not offer, named in note
}

// notAdvertised is why a value asked for by id is not read when the ECU
// does not offer it. It is said of the moment the link started: a link
// that is lost and comes back goes on reading what it read before, also
// where the ECU offers more now (line 23bf of WORKLOG.md: the card said
// that the ECU "did not advertise" a value it listed as offered).
const notAdvertised = "The ECU did not advertise this channel when this link started."

// offeredBy says whether the ECU offers the value with this id.
func offeredBy(offered []ssm.Param, id string) bool {
	return slices.ContainsFunc(offered, func(p ssm.Param) bool { return p.ID == id })
}

// omittedNow is the list of values asked for by id and left out when the
// link started, as it stands with the ECU that answered last: where that
// ECU offers one the ECU did not advertise then, the reason says so.
func omittedNow(omitted []omittedLiveParam, offered []ssm.Param) []omittedLiveParam {
	var out []omittedLiveParam
	for i, item := range omitted {
		if item.Reason == notAdvertised && offeredBy(offered, item.ID) {
			if out == nil {
				out = slices.Clone(omitted)
			}
			out[i].Reason += " It offers it now: connect again to read it."
		}
	}
	if out == nil {
		return omitted
	}
	return out
}

// offeredNow says which of the remembered values left out when the link
// started (ids) the ECU that answered last offers, to be added to the note
// that names them; "" where it offers none of them.
func offeredNow(ids []string, offered []ssm.Param) string {
	var now []string
	for _, id := range ids {
		if offeredBy(offered, id) {
			now = append(now, id)
		}
	}
	if len(now) == 0 {
		return ""
	}
	return fmt.Sprintf(" The ECU offers %s now: connect again to read %s.", names(now), plural3(len(now), "it", "them"))
}

// notReadOf lists the ids of the values the ECU offers (offered) that a
// link does not read (read), in the order the ECU's list has them.
func notReadOf(read, offered []ssm.Param) []string {
	var out []string
	for _, p := range offered {
		if !offeredBy(read, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}

// offeredNotRead says which values the ECU that answered last offers and
// a link reading every value offered when it started does not read (ids),
// and how to read them; "" where there are none.
func offeredNotRead(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return fmt.Sprintf("The ECU offers %s now, which this link does not read: %s not offered when this link started, and a link that comes back reads what it read before, so that a recording keeps its columns. \"Read all ECU-advertised standard channels\" connects again and reads %s; a running recording is ended and saved first.",
		names(ids), plural3(len(ids), "it was", "they were"), plural3(len(ids), "it", "them"))
}

func paramIDs(params []ssm.Param) []string {
	ids := make([]string, len(params))
	for i, p := range params {
		ids[i] = p.ID
	}
	return ids
}

// chooseValues picks what a new link reads from what the ECU offers (avail,
// with unconfirmed values only when the owner asked for them). The profile
// "all-supported" reads every one of them. Values asked for by id are read
// as asked, and each one that cannot be read is named in omitted with the
// reason. Without either the standard set is read, unless a choice was kept
// for this ECU and the request does not ask for the standard set. The note
// says where the choice came from when it is not the one asked for or the
// standard set.
func chooseValues(req connectRequest, avail []ssm.Param, kept []string) (choice liveChoice) {
	byID := make(map[string]ssm.Param, len(avail))
	for _, p := range avail {
		byID[p.ID] = p
	}
	switch {
	case req.Profile == allSupportedProfile:
		return liveChoice{mode: "all-supported", params: avail, requested: paramIDs(avail)}
	case len(req.Params) > 0:
		choice.mode = "explicit"
		seen := map[string]bool{}
		for _, id := range req.Params {
			if seen[id] {
				continue
			}
			seen[id] = true
			choice.requested = append(choice.requested, id)
			if _, offered := byID[id]; !offered {
				item := omittedLiveParam{ID: id, Name: id, Reason: "Unknown channel ID."}
				if p, ok := ssm.ParamByID(id); ok {
					item.Name = p.Name
					item.Reason = notAdvertised
					if p.CapByte == 0 && !req.Unverified {
						item.Reason = "Unconfirmed channels are turned off."
					}
				} else if id == "" {
					item.Name = "(empty channel ID)"
				}
				choice.omitted = append(choice.omitted, item)
			}
		}
		for _, p := range avail {
			if seen[p.ID] {
				choice.params = append(choice.params, p)
			}
		}
		return choice
	case !req.Standard && len(kept) > 0:
		choice.mode = "saved"
		choice.requested = slices.Clone(kept)
		var missing []string
		for _, id := range kept {
			if p, ok := byID[id]; ok {
				choice.params = append(choice.params, p)
			} else {
				missing = append(missing, id)
			}
		}
		if len(choice.params) > 0 {
			choice.note = "Reading the values chosen for this ECU last time. \"Back to the standard set\" forgets that choice."
			if len(missing) > 0 {
				choice.note += fmt.Sprintf(" %d of them %s not offered when this link started and %s left out: %s (unconfirmed values are switched off, or the ECU does not report them).", len(missing), plural3(len(missing), "was", "were"), plural3(len(missing), "is", "are"), names(missing))
				choice.leftOut = missing
			}
			return choice
		}
		choice.mode = "saved-fallback-standard"
		choice.note = fmt.Sprintf("None of the values chosen for this ECU last time was offered when this link started (%s), so the standard set is read.", names(missing))
		choice.leftOut = missing
	default:
		choice.mode = "standard"
	}
	for _, p := range avail {
		if p.Core {
			choice.params = append(choice.params, p)
		}
	}
	// A value of the standard set that the ECU does not offer is left out,
	// and named: in the note, and, where the standard set was asked for,
	// among the values asked for and not recorded in the details of a
	// recording.
	var standard, notOffered []string
	for _, p := range ssm.Params {
		if !p.Core {
			continue
		}
		standard = append(standard, p.ID)
		if _, offered := byID[p.ID]; !offered {
			notOffered = append(notOffered, p.ID)
		}
	}
	if choice.mode == "standard" {
		choice.requested = standard
	}
	if len(notOffered) > 0 {
		n := len(notOffered)
		choice.note = strings.TrimSpace(choice.note + " " + fmt.Sprintf("%d of the standard values %s not offered when this link started and %s left out: %s.", n, plural3(n, "was", "were"), plural3(n, "is", "are"), names(notOffered)))
		for _, id := range notOffered {
			if !slices.Contains(choice.leftOut, id) {
				choice.leftOut = append(choice.leftOut, id)
			}
		}
	}
	return choice
}

func plural3(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// names gives the names of the values with these ids.
func names(ids []string) string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		name := id
		for _, p := range ssm.Params {
			if p.ID == id {
				name = p.Name
				break
			}
		}
		out = append(out, name)
	}
	return strings.Join(out, ", ")
}
