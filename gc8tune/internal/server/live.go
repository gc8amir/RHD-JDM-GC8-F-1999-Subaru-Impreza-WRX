package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/ssm"
	"gc8tune/internal/tune"
)

// SimPort is the name of the built-in simulated car in the port list.
const SimPort = "sim"

// endingRead returns the reason a reading's error ends the link, or "" for
// an error after which the link goes on trying.
func endingRead(err error) string {
	switch {
	case errors.Is(err, ssm.ErrOtherECU):
		return "The live link has ended: " + err.Error() + ". Connect again to read the ECU that answers now."
	case errors.Is(err, ssm.ErrLineBusy):
		return "The live link has ended: " + err.Error() + "."
	case errors.Is(err, ssm.ErrUnanswered):
		return "The live link has ended: the ECU left so many requests unanswered (the ignition has been off a long time, or the link dropped) that nothing more is sent on this connection. Connect again once the ignition is on."
	}
	return ""
}

// portFaultLimit is the number of readings in a row that have to fail on
// the serial port itself (a read or a write that returns an error, not an
// answer that does not come) before the port is taken to be gone and the
// link is ended. Count failed readings here. A response read can be retried
// within one reading. A failed pre-request receive ends that reading.
const portFaultLimit = 3

// stuckMargin is added to the longest time a reading can take on a port
// that works (ssm.Client.MaxPoll) before a reading that has not come back
// is taken to be stuck in the port. It leaves room for the trouble codes,
// which are read between two readings.
const stuckMargin = 15 * time.Second

type portInfo struct {
	Name   string `json:"name"`
	Detail string `json:"detail"`
	Sim    bool   `json:"sim,omitempty"`
	// Bluetooth is btOutgoing or btIncoming for a port of Windows' own
	// Bluetooth serial service (see btPort); empty for any other port, and
	// for every port where Windows could not be asked.
	Bluetooth string `json:"bluetooth,omitempty"`
	// Device is the Bluetooth address of the paired device an outgoing
	// Bluetooth port connects to.
	Device string `json:"device,omitempty"`
	// Known is set where Windows' records said what the port is: one of
	// the ports of its Bluetooth serial service (Bluetooth says which), or
	// none of them. It is not set where Windows could not be asked, or
	// where the records of the port could not be read: a port without a
	// Bluetooth mark may then be any.
	Known bool `json:"known,omitempty"`
	// Wideband is set on the port the wideband controller holds (see
	// wideband.go): it is not the tuner's.
	Wideband bool `json:"wideband,omitempty"`
	usb      bool
	// The vendor and product ids and the serial number of a USB port, as
	// the list gave them (see usbID).
	vid, pid, serial string
}

// usbID is what the list said of a USB port; nothing for any other port.
func (p portInfo) usbID() usbIdentity {
	if !p.usb {
		return usbIdentity{}
	}
	return usbIdentity{VID: p.vid, PID: p.pid, Serial: p.serial}
}

const (
	btOutgoing = "outgoing"
	btIncoming = "incoming"
)

// listPorts returns the serial ports of the machine.
func (sv *Server) listPorts() []portInfo {
	ports, _ := sv.portList()
	return ports
}

// portList returns the serial ports of the machine, each port of Windows'
// own Bluetooth serial service marked outgoing or incoming, and what
// Windows' records said of those ports (inv).
func (sv *Server) portList() (ports []portInfo, inv btInventory) {
	inv = sv.btInventory()
	if sv.cfg.ListPorts != nil {
		var details []*enumerator.PortDetails
		if sv.cfg.portDetails != nil {
			details = sv.cfg.portDetails()
		}
		ports = availablePorts(details, sv.cfg.ListPorts(), inv.ports)
	} else {
		details, detailErr := enumerator.GetDetailedPortsList()
		var names []string
		// Windows exposes registered COM names and device descriptions
		// through separate APIs. A successful description lookup can omit a
		// paired port.
		if detailErr != nil || runtime.GOOS == "windows" {
			names, _ = serial.GetPortsList()
		}
		ports = availablePorts(details, names, inv.ports)
	}
	held := sv.live.heldKeys()
	for i := range ports {
		if !ports[i].Sim {
			ports[i].Known = inv.identify(ports[i].Name).known
			ports[i].Wideband = held[portKey(ports[i].Name)]
		}
	}
	return ports, inv
}

// btInventory reads which ports Windows lists as ports of its own
// Bluetooth serial service, with their names in capitals. Nothing is
// opened or sent to find out (see systemBluetoothPorts).
func (sv *Server) btInventory() btInventory {
	read := sv.cfg.btInventory
	if read == nil {
		if sv.cfg.ListPorts != nil {
			return btInventory{}
		}
		read = systemBluetoothPorts
	}
	got := read()
	if !got.known {
		return btInventory{}
	}
	inv := btInventory{ports: make(map[string]btPort, len(got.ports)), known: true, complete: got.complete}
	for name, p := range got.ports {
		inv.ports[strings.ToUpper(name)] = p
	}
	return inv
}

// availablePorts merges the two lists of serial ports and marks the ports
// of Windows' own Bluetooth serial service, from bt (by name in capitals).
func availablePorts(details []*enumerator.PortDetails, names []string, bt map[string]btPort) []portInfo {
	var out []portInfo
	seen := make(map[string]bool)
	for _, d := range details {
		if d.Name == "" || seen[d.Name] {
			continue
		}
		p := portInfo{Name: d.Name, Detail: strings.TrimSpace(d.Product), usb: d.IsUSB}
		if d.IsUSB {
			p.Detail = strings.TrimSpace(fmt.Sprintf("USB %s:%s %s", d.VID, d.PID, d.Product))
			p.vid, p.pid, p.serial = strings.TrimSpace(d.VID), strings.TrimSpace(d.PID), strings.TrimSpace(d.SerialNumber)
		}
		out = append(out, p)
		seen[p.Name] = true
	}
	for _, name := range names {
		if name != "" && !seen[name] {
			out = append(out, portInfo{Name: name})
			seen[name] = true
		}
	}
	for i := range out {
		if b, ok := bt[strings.ToUpper(out[i].Name)]; ok {
			out[i].Bluetooth = btIncoming
			if b.Outgoing {
				out[i].Bluetooth, out[i].Device = btOutgoing, b.Address
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return append(out, portInfo{Name: SimPort, Detail: "Simulated car, for trying the live screen without the car", Sim: true})
}

func openSerial(name string) (ssm.Port, error) {
	p, err := serial.Open(name, &serial.Mode{BaudRate: ssm.Baud, DataBits: 8, Parity: serial.NoParity, StopBits: serial.OneStopBit})
	if err != nil {
		return nil, err
	}
	return p, nil
}

type liveParam struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Units      string `json:"units"`
	Key        string `json:"key,omitempty"`
	Switch     bool   `json:"switch,omitempty"`
	Core       bool   `json:"core,omitempty"`
	Unverified bool   `json:"unverified,omitempty"`
}

func paramView(p ssm.Param) liveParam {
	return liveParam{ID: p.ID, Name: p.Name, Units: p.Units, Key: p.Key, Switch: p.Bit > 0, Core: p.Core, Unverified: p.Unverified}
}

// lineLimit is what the diagnostic line allows for a set of values, worked
// out from the bytes one reading puts on it (ssm.Plan), not measured.
type lineLimit struct {
	Values         int     `json:"values"`
	Bytes          int     `json:"bytes"`          // bytes of values in one reading
	Requests       int     `json:"requests"`       // requests of one reading
	LineBytes      int     `json:"lineBytes"`      // bytes on the line for one reading asked for
	MostPolled     float64 `json:"mostPolled"`     // readings a second at most, each asked for
	MostContinuous float64 `json:"mostContinuous"` // readings a second at most, the ECU repeating its answer; 0 for a set of more than one request
}

func limitOf(pl *ssm.Plan) *lineLimit {
	polled, continuous := pl.MostPerSecond()
	return &lineLimit{Values: len(pl.Params), Bytes: pl.Bytes(), Requests: pl.Requests(), LineBytes: pl.LineBytes(), MostPolled: polled, MostContinuous: continuous}
}

// omittedLiveParam explains the disposition of an explicitly requested channel.
type omittedLiveParam struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type liveStatus struct {
	AcquisitionMode string             `json:"acquisitionMode,omitempty"` // polling, qualifying, continuous, stopped
	AcquisitionNote string             `json:"acquisitionNote,omitempty"`
	State           string             `json:"state"`             // off, connecting, on, silent, reconnecting
	Profile         string             `json:"profile,omitempty"` // the profile asked for: "" or "all-supported"
	Port            string             `json:"port"`
	Sim             bool               `json:"sim"`
	Error           string             `json:"error,omitempty"`
	ROMID           string             `json:"romId,omitempty"`
	SSMID           string             `json:"ssmId,omitempty"`
	ROMCheck        string             `json:"romCheck,omitempty"` // match, mismatch, none
	ROMNote         string             `json:"romNote,omitempty"`
	Params          []liveParam        `json:"params"`            // being read
	Available       []liveParam        `json:"available"`         // what the ECU says it supports, and the unconfirmed definitions
	Omitted         []omittedLiveParam `json:"omitted,omitempty"` // asked for by id and not read, each with the reason
	Rate            float64            `json:"rate"`              // readings per second
	Polls           int                `json:"polls"`
	Errors          int                `json:"errors"`
	Recording       bool               `json:"recording"`
	RecSamples      int                `json:"recSamples"`
	RecSeconds      float64            `json:"recSeconds"`
	RecError        string             `json:"recError,omitempty"` // the recording can no longer be written
	CodeFormat      bool               `json:"codeFormat"`         // trouble codes can be decoded
	// Reconnect says that the link reconnects by itself when its port
	// fails or stops answering (see live_hold.go).
	Reconnect bool `json:"reconnect,omitempty"`
	// Retry says how reconnecting is going, while State is "reconnecting".
	Retry *retryStatus `json:"retry,omitempty"`
	// Restored counts the times the link came back by itself since Connect.
	Restored int `json:"restored,omitempty"`
	// ProfileNote says where the values being read came from, when they
	// were not the ones asked for or the standard set.
	ProfileNote string `json:"profileNote,omitempty"`
	// NotRead lists, for a link that reads every standard value the ECU
	// offered when it started (the profile "all-supported"), the values
	// the ECU that answered last offers and the link does not read: a link
	// that comes back reads what it read before (see notReadOf).
	NotRead []string `json:"notRead,omitempty"`
	// LastRecording says what became of the recording that ended last,
	// however it ended: by "Stop", with the link, or with a fault on it.
	LastRecording   *lastRecording `json:"lastRecording,omitempty"`
	RequestsPerPoll int            `json:"requestsPerPoll,omitempty"` // planned read requests, before any retries
	LastPollMS      float64        `json:"lastPollMs,omitempty"`      // elapsed time inside the last successful Poll
	// LineLimit is what the line allows for the values being read: worked
	// out, not measured (the page says so).
	LineLimit *lineLimit `json:"lineLimit,omitempty"`
	// Wideband is the status of the wideband controller on its own port
	// (see wideband.go); absent until one has been started. It is kept
	// apart from the link to the ECU and put in here by status().
	Wideband *widebandStatus `json:"wideband,omitempty"`
}

// lastRecording is the outcome of a recording.
type lastRecording struct {
	Name    string `json:"name,omitempty"`  // analysis or history filename; empty when no capture was kept
	Samples int    `json:"samples"`         // readings in it
	Saved   string `json:"saved,omitempty"` // the file that holds it, when one was written
	Note    string `json:"note,omitempty"`  // why no file holds it, or why it was not kept
	Sim     bool   `json:"sim,omitempty"`   // a recording of the simulated car
}

type recording struct {
	start  time.Time
	sim    bool // read from the built-in simulated car, not from an ECU
	t      []float64
	cols   [][]float64
	params []ssm.Param
	// lostAt is when the link was lost while this recording ran, until a
	// reading comes again; outages lists the stretches without readings
	// that ended with the link back (see live_hold.go).
	// A failed scan inside this recording marks only the next complete row.
	// Real drives stream that flag to disk; only an in-memory capture needs
	// to keep the indices of its marked rows.
	missedScan bool
	missedRows map[int]bool
	// failedAfterRow counts the readings that failed after the last row
	// of the recording, as the Live screen counts failed readings; end is
	// why the recording ended, once it has (see stopRecordingIf). Both go
	// into the last line of its file (logdata.DriveEnd). A recording kept
	// in memory, the simulated car's, is never written to a file, so its
	// count is not kept up.
	failedAfterRow int
	end            *logdata.DriveEnd
	lostAt         time.Time
	outages        []outage
	// lostOn is the port the link was on when it was lost, and backOn the
	// port it came back on, where that is another than the port it was on
	// before; both until the first reading after it (see resumeAt).
	lostOn string
	backOn string
	spool  *captureSpool // real link recordings append directly to disk
}

// wireLock is the lock of one link's port: one request on the wire at a time.
type wireLock chan struct{}

func newWireLock() wireLock { return make(wireLock, 1) }

func (w wireLock) lock()   { w <- struct{}{} }
func (w wireLock) unlock() { <-w }

// lockWithin takes the lock, or gives up after d and reports false.
func (w wireLock) lockWithin(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case w <- struct{}{}:
		return true
	case <-t.C:
		return false
	}
}

type live struct {
	mu     sync.Mutex
	st     liveStatus
	client *ssm.Client
	info   *ssm.ECUInfo
	plan   *ssm.Plan
	stop   chan struct{}
	ended  chan struct{}
	subs   map[chan []byte]bool
	rec    *recording
	// recNumber identifies the most recent start, including while its file is being saved.
	recNumber uint64
	// wire is the lock of the current link's port. Every link has a lock of
	// its own: a request of a link that was given up, stuck on a port that
	// does not come back, holds up nothing of the link connected after it.
	wire              wireLock
	acquisition       *acquisition
	interruptionError string // guarded by mu; carried through an explicit disconnect
	// closePort closes the port of the current link, once. Disconnect uses
	// it when the link's reader does not let go of the port in time.
	closePort func()
	// lastRec outlives the link it was made on: the status of a link that
	// is off still says what became of its recording.
	lastRec *lastRecording
	last    []float64
	lastAt  time.Time
	// tuneROM is the ROM id of the tune that is open as the current tune,
	// and tuneOpen whether one is open. The firmware id the ECU reported is
	// compared with it whenever the status is read.
	tuneROM  string
	tuneOpen bool
	// cur is what the link that is up, or being reconnected, was asked for
	// and found: what reconnecting needs to bring the same link back.
	cur *linkInfo
	// openingAs is what is known so far of the port of a link that Connect
	// is opening, until it is up and cur is set: what the request named or
	// replaced, and then what Windows' records said of the port before it
	// was opened and once the ECU had answered (see noteOpeningIdentity).
	// A request for the same port in the meantime is held to it, as to
	// cur's (see connect).
	openingAs portIdentity
	// hold is the lost link being brought back, from the moment the link is
	// lost until it is back, given up or ended (see live_hold.go). It holds
	// the time at which trying stops, and the clock that gives the link up
	// then.
	hold *holding
	// restored counts the times the link came back by itself since Connect.
	restored int
	ownTune  bool // the open tune belongs to the owner, so simulator recordings are blocked
	// wb is the wideband controller last started, from its Start on, also
	// once it has been stopped, until another one is started (see
	// wideband.go). Its own state is guarded by its own lock, not by mu:
	// st is replaced whole in many places, and the controller runs apart
	// from the link to the ECU.
	wb *wideband
	// wbHolding is every wideband controller that holds its port: from its
	// Start until its reading has ended and the port it had open is
	// closed, also after Stop (see runController).
	wbHolding map[*wideband]bool
	// wbSeq numbers the statuses of the controllers (widebandStatus.Seq).
	wbSeq atomic.Uint64
	// ecuMu guards ecuOpen. It is taken after mu, never before it.
	ecuMu sync.Mutex
	// ecuOpen counts, by port (portKey), the openings of a port for the
	// ECU that have begun and whose port has not been closed again or
	// failed to open, also where the link or the search that began them
	// has gone on without them (see openingForECU). The wideband
	// controller is not started on such a port.
	ecuOpen map[string]ecuOpening
}

// ecuOpening counts the openings of one port for the ECU that have begun
// and whose port has not been closed again: by a link (Connect, bringing a
// lost link back) and by "Find the tuner".
type ecuOpening struct{ link, find int }

func newLive() *live {
	return &live{st: liveStatus{State: "off"}, subs: map[chan []byte]bool{}, wbHolding: map[*wideband]bool{}, ecuOpen: map[string]ecuOpening{}}
}

// openingForECU notes that an opening of port for the ECU begins, by a
// link or by "Find the tuner" (find), and returns what ends the note, to
// be called once the port is closed again or could not be opened; calling
// it again changes nothing. The wideband controller is not started on the
// port in between (see startController). It takes ecuMu only.
func (l *live) openingForECU(port string, find bool) (end func()) {
	key := portKey(port)
	count := func(by int) {
		l.ecuMu.Lock()
		defer l.ecuMu.Unlock()
		o := l.ecuOpen[key]
		if find {
			o.find += by
		} else {
			o.link += by
		}
		if o == (ecuOpening{}) {
			delete(l.ecuOpen, key)
		} else {
			l.ecuOpen[key] = o
		}
	}
	count(1)
	return sync.OnceFunc(func() { count(-1) })
}

// ecuOpeningOn says what is opening the port with key for the ECU, or has
// it open, in words that follow "still being opened or closed"; "" when
// nothing is or has.
func (l *live) ecuOpeningOn(key string) string {
	l.ecuMu.Lock()
	defer l.ecuMu.Unlock()
	switch o := l.ecuOpen[key]; {
	case o.link > 0 && o.find > 0:
		return "for the link to the ECU and by \"Find the tuner\""
	case o.link > 0:
		return "for the link to the ECU"
	case o.find > 0:
		return "by \"Find the tuner\""
	}
	return ""
}

func (l *live) status() liveStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.st
	// The comparison is with the tune that is open now, not with the one
	// that was open when the link came up: a tune can be opened or
	// exchanged while the link is up.
	if st.State == "on" || st.State == "silent" {
		st.ROMCheck, st.ROMNote = romCheck(st.ROMID, l.tuneROM, l.tuneOpen)
		if st.Sim {
			st.ROMNote = "Simulated car: the values are made up."
		}
	}
	if l.rec != nil {
		st.Recording = true
		st.RecSamples = l.rec.samples()
		if l.rec.spool != nil && l.rec.spool.fault != nil {
			st.RecError = l.rec.spool.fault.Error()
		}
		st.RecSeconds = time.Since(l.rec.start).Seconds()
	}
	st.LastRecording = l.lastRec
	if l.wb != nil {
		st.Wideband = l.wb.view()
	}
	return st
}

func (l *live) publish(event string, v any) {
	b, err := json.Marshal(plain(reflectValue(v)))
	if err != nil {
		return
	}
	msg := []byte("event: " + event + "\ndata: " + string(b) + "\n\n")
	l.mu.Lock()
	for ch := range l.subs {
		select {
		case ch <- msg:
		default: // a slow listener misses a reading rather than holding up the car link
		}
	}
	l.mu.Unlock()
}

func (l *live) subscribe() chan []byte {
	ch := make(chan []byte, 64)
	l.mu.Lock()
	l.subs[ch] = true
	l.mu.Unlock()
	return ch
}

func (l *live) unsubscribe(ch chan []byte) {
	l.mu.Lock()
	delete(l.subs, ch)
	l.mu.Unlock()
}

type connectRequest struct {
	Named      *namedProfileRequest `json:"namedProfile,omitempty"`
	Continuous bool                 `json:"continuous"` // try the continuous read (see live_acquisition.go)
	Port       string               `json:"port"`
	Profile    string               `json:"profile"`
	Params     []string             `json:"params"`
	Unverified bool                 `json:"unverified"`
	// RecordOnConnect starts a recording with the first complete reading.
	RecordOnConnect bool `json:"recordOnConnect"`
	// Standard asks for the standard set of values, and forgets the values
	// chosen for this ECU before (see live_settings.go).
	Standard bool `json:"standard"`
	// Reconnect asks the link to reconnect by itself when its port fails
	// or stops answering, instead of ending (see live_hold.go).
	Reconnect bool `json:"reconnect"`
	// Device is the Bluetooth device the page listed Port as the outgoing
	// port of, when it did. A port Windows lists as anything else when it
	// is to be opened is not opened (see bindIdentity). For the port of the
	// link that is up or being opened, what is known of that link counts
	// instead (active; see connect).
	Device string `json:"device,omitempty"`
	// active is what is known of Port from the link this request replaces,
	// when that link is on the same port: what Windows' records said of it
	// while the ECU first answered on the link that is up, or what was
	// known so far of a link still being opened (live.openingAs). Where it
	// is known, it stands in for Device: a window asking for other values
	// on that link opens no other device, whether it sends no device or
	// another one.
	active portIdentity
	// unidentified is set when the link this request replaces, on the same
	// port, is one of which nothing is known (active is not known): which
	// device it is on cannot be told. Such a request is refused where it
	// names a device or Windows lists the port as one of its Bluetooth
	// serial ports (see unidentifiedRequest); otherwise the port is opened
	// again, and the new link is ended where Windows lists the port as one
	// of them before it is opened or once the ECU has answered (see
	// startLinkLocked).
	unidentified bool
}

// expected is what Port is to be: what is known of it from the link this
// request replaces, or else what the page listed it as.
func (req connectRequest) expected() portIdentity {
	if req.active.known {
		return req.active
	}
	return listedAs(req.Device)
}

const allSupportedProfile = "all-supported"

// romCheck compares the firmware id the ECU reported with the ROM id of the
// tune that is open as the current tune (open is false when none is).
func romCheck(ecu, tuneROM string, open bool) (string, string) {
	if !open {
		return "none", "No tune is open to compare with."
	}
	want := strings.ToUpper(tuneROM)
	got := strings.ToUpper(ecu)
	if want == got {
		return "match", "The ECU reports the same firmware id as the open tune."
	}
	return "mismatch", fmt.Sprintf("The ECU reports firmware id %s; the open tune is for %s. Do not assume this tune belongs to this ECU.", got, want)
}

// showTune passes the current tune to the live link while the session lock
// is held. Every window sees the new ROM comparison when the link is up.
func (sv *Server) showTune() {
	l := sv.live
	current := sv.s.current
	l.mu.Lock()
	l.tuneROM, l.tuneOpen = "", current != nil
	l.ownTune = current != nil && !current.Demo
	if current != nil {
		l.tuneROM = current.File.RomID()
	}
	up := l.st.State == "on" || l.st.State == "silent"
	l.mu.Unlock()
	if up {
		l.publish("status", l.status())
	}
}

// connect opens the port and starts reading in the background.
//
// There is one link at a time. Connecting and disconnecting are done one
// after the other, never interleaved, and every link has a stop channel of
// its own. A background loop that finds another channel in l.stop is no
// longer the link the program talks about: it was disconnected or replaced
// (a port that takes long to open can come back after that). Such a loop
// closes its port and goes, without touching the status, the readings or a
// recording.
func (sv *Server) connect(req connectRequest) error {
	if req.Port == "" {
		return errors.New("choose a port")
	}
	if req.Profile != "" && req.Profile != allSupportedProfile {
		return fmt.Errorf("unknown live profile %q", req.Profile)
	}
	if req.Profile == allSupportedProfile && (req.Params != nil || req.Unverified) {
		return errors.New("omit params and leave unverified off when using the all-supported profile")
	}
	if req.Device != "" && !validBluetoothAddress(req.Device) {
		return fmt.Errorf("device %q is not a Bluetooth address", req.Device)
	}
	req.Device = strings.ToUpper(req.Device)
	if req.Port == SimPort {
		req.Device = ""
	}
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	l := sv.live
	// The port a wideband controller holds is not opened for the ECU.
	if req.Port != SimPort {
		if refusal := l.connectRefusal(req.Port); refusal != "" {
			return errors.New(refusal)
		}
	}
	if req.Named != nil {
		if err := sv.prepareNamedProfile(&req); err != nil {
			return err
		}
	}
	if req.RecordOnConnect && req.Port == SimPort {
		l.mu.Lock()
		blocked := l.ownTune
		l.mu.Unlock()
		if blocked {
			return errors.New(simNotKept)
		}
	}
	if req.Port != SimPort {
		// The link this request replaces, on the same port, says what the
		// port is to be (connectRequest.active), whatever device the
		// window that sent it remembers for the port: a request for the
		// port of the link that is up changes what that link reads, and
		// another device is connected to once the link is off (Codex's
		// review of 20:37 UTC on issue 26: a window that remembered B at
		// A's number had B opened, and recorded, once B had that number
		// back). A link still being opened says what was known of its port
		// so far (live.openingAs). Where nothing is known of the port of
		// the link this request replaces, which device that link is on
		// cannot be told, and so neither whether the device the request
		// names, or the one Windows lists the port as now, is that one
		// (Codex's review of 22:33 UTC on issue 26, and its PR 30: from a
		// window that named A, one that named B and one that named none,
		// B, which had A's number by then, was opened and recorded): such
		// a request is refused, and the link goes on as it was.
		l.mu.Lock()
		if l.st.State != "off" && strings.EqualFold(l.st.Port, req.Port) {
			if l.cur != nil {
				req.active = l.cur.ident
			} else if l.st.State == "connecting" {
				req.active = l.openingAs
			}
			req.unidentified = !req.active.known
		}
		l.mu.Unlock()
		if req.unidentified {
			if err := unidentifiedRequest(req, sv.btInventory()); err != nil {
				return err
			}
		}
	}
	sv.disconnectLocked(logdata.EndConnect)
	l.mu.Lock()
	l.restored = 0
	l.mu.Unlock()
	sv.startLinkLocked(req, nil)
	return nil
}

// unidentifiedRequest refuses a request for the port of a link of which
// nothing is known (connectRequest.unidentified) where the request names a
// device or Windows lists the port as one of its Bluetooth serial ports
// (inv): which device the link is on cannot be told, so it cannot be
// checked against either. A request that does neither is not refused.
func unidentifiedRequest(req connectRequest, inv btInventory) error {
	var against string
	if req.Device != "" {
		against = "Bluetooth device " + req.Device + ", which this request names"
	} else if now := inv.identify(req.Port); now.side != "" {
		against = "what Windows now lists that port as: " + now.String()
	} else {
		return nil
	}
	return fmt.Errorf("Which device the link on %s is on is not known, so it cannot be checked against %s. Nothing was changed: the link goes on as it was. To read other values, choose \"Disconnect\", then \"Look again\", then the tuner's port, and connect.", req.Port, against)
}

// noteOpeningIdentity keeps what has been found of the port of the link
// Connect is opening (live.openingAs), while it is the link being opened
// (stop) and has not come up. Nothing that is not known is kept.
func (l *live) noteOpeningIdentity(stop chan struct{}, id portIdentity) {
	if !id.known {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stop == stop && l.st.State == "connecting" {
		l.openingAs = id
	}
}

// dialed is what opening a port and identifying the ECU gave.
type dialed struct {
	port     ssm.Port
	closeNow func() // closes the port once, whoever comes first, and then ends the note of its opening (end)
	// end ends the note that the port is being opened for the ECU (see
	// live.openingForECU), once the port is closed again or could not be
	// opened; nil for the simulated car.
	end    func()
	client *ssm.Client
	info   *ssm.ECUInfo
}

// dial opens the port of the link and asks the ECU to identify itself, up
// to three times. It fills d as soon as each part exists, so that the
// caller can close the port if anything goes wrong. It returns a message
// for the owner when that did not work (the port is closed then), and
// given up when the link was given up meanwhile (the port is closed then
// too, and nothing is to be said).
//
// With hold, the link is a lost one being brought back, and the time for
// that is the limit here too (see live_hold.go): a port that opens after it
// is closed again without anything being sent to it, no request goes out
// to the ECU after it, and the link is given up, if it has not been
// already. No request goes out either once the trying has been stopped
// (Disconnect, a new Connect).
func (sv *Server) dial(req connectRequest, cal *model.Cal, stop chan struct{}, hold *holding, d *dialed) (msg string, givenUp bool) {
	l := sv.live
	var err error
	if req.Port == SimPort {
		if cal == nil {
			f, perr := tune.Parse(sim.Tune(sim.TuneOptions{}))
			if perr != nil {
				return perr.Error(), false
			}
			cal = model.Bind(f)
		}
		d.port = ssm.NewSimCar(cal, time.Now().UnixNano())
	} else {
		// The port is noted as being opened for the ECU from before the
		// opening begins until the port is closed again, or the opening
		// failed, also where the link goes on without it: the wideband
		// controller is not started on it meanwhile. A link given up
		// before this point opens nothing: the controller may have been
		// started on its port since.
		l.mu.Lock()
		if l.stop != stop {
			l.mu.Unlock()
			return "", true
		}
		d.end = l.openingForECU(req.Port, false)
		l.mu.Unlock()
		if d.port, err = sv.cfg.OpenPort(req.Port); err != nil {
			d.port = nil
			d.end()
			return sv.openFailure(req.Port, err), false
		}
	}
	// Opening can take long (a Bluetooth port whose device is not there).
	// If the link was given up meanwhile, the port is closed again and
	// nothing is said. Otherwise the link keeps a way to close it, for
	// Disconnect.
	port, end := d.port, d.end
	d.closeNow = sync.OnceFunc(func() {
		port.Close()
		if end != nil {
			end()
		}
	})
	l.mu.Lock()
	mine := l.stop == stop
	// The port of a lost link that opened only after the time for bringing
	// the link back is not used, also when the link has not been given up
	// yet at this moment.
	late := mine && hold != nil && hold.over()
	if mine && !late {
		l.closePort = d.closeNow
	}
	l.mu.Unlock()
	if !mine || late {
		d.closeNow()
		if late {
			sv.expireHold(hold)
		}
		return "", true
	}
	line := candidatePort(port, req.Port, sv.cfg.ContinuousPort)
	// Nothing is written to this port once the link has been ended
	// (Disconnect, a new Connect), also in the middle of an identification:
	// the attempt that is waiting for an answer then asks no more.
	line = untilEnded(line, stop)
	if hold != nil {
		// Nothing is written to this port after that time, or after the
		// trying was stopped, whatever the request and whoever sends it,
		// unless the link was taken back before that.
		line = hold.limit(line)
	}
	d.client = ssm.NewClient(line)
	for try := 0; try < 3 && d.info == nil; try++ {
		select {
		case <-stop:
			d.closeNow()
			return "", true
		default:
		}
		d.info, err = d.client.Init()
		if errors.Is(err, errHoldOver) {
			// Bringing the link back was over before a request of this
			// identification went out, and it was not sent: its time had
			// run out, or the trying was stopped. That is not an attempt
			// that failed: the link is given up, if it has not been ended
			// already.
			d.closeNow()
			sv.expireHold(hold)
			return "", true
		}
	}
	if err != nil {
		d.closeNow()
		if errors.Is(err, ssm.ErrDamaged) {
			return "The ECU answered, but each of its answers arrived damaged (wrong checksum). The link to it is noisy: check that the tuner sits firmly in the diagnostic connector, and connect again.", false
		}
		if errors.Is(err, ssm.ErrNoAnswer) {
			if sv.incomingPort(req.Port) {
				return fmt.Sprintf("%s opened, but nothing answered. Windows lists %s as the incoming port of its Bluetooth serial service, on which Windows waits for a device to connect to the computer. The tuner is reached through its outgoing port: choose the port marked outgoing, or \"Find the tuner\".", req.Port, req.Port), false
			}
			return "The port opened, but the ECU did not answer. Check that the ignition is on, that the tuner is plugged into the diagnostic connector, and that this is the tuner's outgoing port (Windows creates two; \"Find the tuner\" tries them all).", false
		}
		return err.Error(), false
	}
	return "", false
}

// startLinkLocked starts a link for a caller that holds linkMu and has
// ended the link before. With hold, the link is one that was lost and is
// being brought back (see live_hold.go): it waits before each attempt,
// keeps trying until the hold runs out, takes only the same ECU and reads
// the same values, into the recording that was running. The hold has been
// running since the link was lost; if the link was given up meanwhile,
// nothing is started.
func (sv *Server) startLinkLocked(req connectRequest, hold *holding) {
	l := sv.live
	sv.mu.Lock()
	var cal *model.Cal
	if sv.s.current != nil {
		cal = sv.s.current.Cal
	}
	sv.mu.Unlock()

	stop, ended := make(chan struct{}), make(chan struct{})
	l.mu.Lock()
	if hold == nil {
		l.openingAs = req.expected()
		l.st = liveStatus{State: "connecting", Port: req.Port, Profile: req.Profile, Sim: req.Port == SimPort, Reconnect: req.Reconnect}
	} else {
		if l.hold != hold {
			l.mu.Unlock()
			return
		}
		l.st = hold.status(req, l.restored)
	}
	l.stop, l.ended = stop, ended
	l.mu.Unlock()
	l.publish("status", l.status())

	startPort := req.Port
	startupTimer := time.AfterFunc(sv.cfg.ConnectTimeout, func() {
		l.expireStartup(stop, startPort)
	})
	go func() {
		defer startupTimer.Stop()
		defer close(ended)
		// current reports whether this loop is still the link. Hold l.mu.
		current := func() bool { return l.stop == stop }
		var omitted []omittedLiveParam
		fail := func(msg string) {
			l.mu.Lock()
			if !current() {
				l.mu.Unlock()
				return
			}
			// A link that ends here while it was being brought back is no
			// longer being brought back: its reason stands when the time
			// shown for it passes.
			l.endHoldLocked()
			l.st = liveStatus{State: "off", Port: req.Port, Profile: req.Profile, Error: msg, Omitted: omitted}
			l.client, l.cur, l.acquisition = nil, nil, nil
			l.mu.Unlock()
			l.publish("status", l.status())
		}
		// endWith ends the link from inside this loop: the status goes to
		// off with the reason, and a recording that was running is saved,
		// because with the link off the page offers no way to stop it.
		endWith := func(msg string) {
			fail(msg)
			defer func() {
				if v := recover(); v != nil {
					log.Printf("internal error while saving the recording: %v\n%s", v, debug.Stack())
				}
			}()
			sv.stopLinkRecording(stop, logdata.DriveEnd{Reason: logdata.EndLink, Detail: msg})
		}
		var d dialed
		// before is what Windows' records said of the port just before it
		// was opened (see bindIdentity).
		var before portIdentity
		// This loop runs on its own, outside any request. A fault in it
		// (an answer from the ECU the code does not expect, say) ends the
		// link, not the program.
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			log.Printf("internal error on the live link: %v\n%s", v, debug.Stack())
			if d.closeNow != nil {
				d.closeNow()
			} else {
				if d.port != nil {
					d.port.Close()
				}
				if d.end != nil {
					d.end()
				}
			}
			endWith(fmt.Sprintf("The live link stopped because of an internal error (%v). That is a defect in gc8tune; the open tune and draft are not affected.", v))
		}()
		for {
			if hold != nil && !sv.waitToRetry(stop, req, hold) {
				return
			}
			// held says how a wideband controller holds the port of this
			// attempt to bring the link back; "" when none does.
			held := ""
			if hold != nil {
				// No attempt begins once the time for bringing the link
				// back has run out.
				l.mu.Lock()
				begin := current() && !hold.over()
				if begin {
					hold.dialing = true
				}
				l.mu.Unlock()
				if !begin {
					sv.expireHold(hold)
					return
				}
				// The port to open is looked up afresh each time (see
				// heldPortFor): a link lost on the outgoing port of a
				// Bluetooth device comes back only through that device.
				inv := sv.btInventory()
				port, why := heldPortFor(hold.link.ident, req.Port, inv)
				if why != "" {
					endWith(hold.notBroughtBack(why))
					return
				}
				req.Port, before = port, inv.identify(port)
				// The port a wideband controller holds is not opened.
				// That is looked at with the state of the link locked, in
				// the step that names the port of the attempt: Start of the
				// controller looks at that port with the same lock held.
				l.mu.Lock()
				hold.port = port
				held = l.heldLocked(port)
				l.mu.Unlock()
			} else if req.Port != SimPort {
				before = sv.btInventory().identify(req.Port)
				// A request for the port of a link of which nothing was
				// known opens it again only while Windows does not list it
				// as one of its Bluetooth serial ports (see connect).
				if req.unidentified && before.side != "" {
					fail(fmt.Sprintf("Windows now lists %s as %s. Which device the link that was on that port before was on is not known, so it cannot be checked against that: nothing was opened. Choose \"Look again\", then the tuner's port, and connect.", req.Port, before))
					return
				}
				if _, was, now, clash := bindIdentity(req.expected(), before); clash {
					fail(fmt.Sprintf("%s was listed as %s, and Windows now lists it as %s. Nothing was opened. Choose \"Look again\", then the tuner's port.", req.Port, was, now))
					return
				}
				l.noteOpeningIdentity(stop, before)
			}
			d = dialed{}
			var msg string
			if held != "" {
				// Nothing is opened: the attempt counts as one that failed,
				// and the next one looks again.
				msg = fmt.Sprintf("%s %s, so it is not opened for the link to the ECU.", req.Port, held)
			} else {
				var givenUp bool
				msg, givenUp = sv.dial(req, cal, stop, hold, &d)
				if givenUp {
					return
				}
				if msg == "" {
					break
				}
			}
			if hold == nil {
				fail(msg)
				return
			}
			l.mu.Lock()
			hold.dialing = false
			hold.tries++
			hold.last = msg
			// The port of the attempt that failed has been closed: the next
			// attempt has none until it has opened its own.
			if current() {
				l.closePort = nil
			}
			l.mu.Unlock()
			if hold.over() {
				sv.expireHold(hold)
				return
			}
		}
		client, info, closeNow := d.client, d.info, d.closeNow
		if hold != nil {
			hold.answered.Store(true)
		}
		// What Windows' records say of the port now that the ECU has
		// answered, with the port still open, must agree with what they
		// said before (bindIdentity): otherwise which device answered is
		// not known, and nothing more is sent to it. Where the port was
		// known before as a port of Windows' Bluetooth serial service, they
		// must say so again: records that cannot be read then confirm
		// nothing. A lost link of which nothing was known when it came up,
		// and a request for the port of such a link, end where the records
		// now list the port as one of Windows' Bluetooth serial ports:
		// which device the link was on cannot be told, so the device that
		// answered cannot be checked against it.
		var ident portIdentity
		if req.Port != SimPort {
			first := req.expected()
			if hold != nil {
				first = hold.link.ident
			}
			at := sv.btInventory().identify(req.Port)
			if !first.known && at.side != "" && (hold != nil || req.unidentified) {
				closeNow()
				if hold != nil {
					endWith(fmt.Sprintf("The link to the tuner was lost (%s) and the ECU answered on %s, but once it had answered Windows listed that port as %s, and which device the link was on is not known: Windows' records said nothing of the port when the link came up. The link has ended rather than read another device into the same recording. Choose \"Look again\" or \"Find the tuner\", then connect.", hold.why, req.Port, at))
					return
				}
				fail(fmt.Sprintf("The ECU answered on %s, but once it had answered Windows listed that port as %s. Which device the link that was on that port before was on is not known, so it cannot be checked against that: nothing more is sent to the ECU, the port is closed and nothing is remembered. Choose \"Look again\", then the tuner's port, and connect.", req.Port, at))
				return
			}
			var was, now portIdentity
			var clash bool
			ident, was, now, clash = bindIdentity(first, before, at)
			if clash && hold != nil {
				closeNow()
				endWith(fmt.Sprintf("The link to the tuner was lost (%s) and the ECU answered on %s, but Windows' records of that port changed: it was %s, and once the ECU had answered it was %s. The link has ended rather than read another device into the same recording. Choose \"Look again\" or \"Find the tuner\", then connect.", hold.why, req.Port, was, now))
				return
			}
			if clash {
				closeNow()
				fail(fmt.Sprintf("The ECU answered on %s, but Windows' records of that port changed while connecting: it was %s, and once the ECU had answered it was %s. Which device answered is not known, so nothing more is sent to it and nothing is remembered. Choose \"Look again\", then connect again.", req.Port, was, now))
				return
			}
			if was, _, _, _ := bindIdentity(first, before); was.side != "" && !at.known {
				closeNow()
				if hold != nil {
					endWith(fmt.Sprintf("The link to the tuner was lost (%s) and the ECU answered on %s, which was %s, but once it had answered Windows' records could not be read, or not all of them, and did not say what %s is. The link has ended rather than read another device into the same recording. Choose \"Look again\" or \"Find the tuner\", then connect.", hold.why, req.Port, was, req.Port))
					return
				}
				fail(fmt.Sprintf("The ECU answered on %s, which was %s, but once the ECU had answered Windows' records could not be read, or not all of them, and did not say what %s is. Which device answered is not known, so nothing more is sent to it and nothing is remembered. Choose \"Look again\", then connect again.", req.Port, was, req.Port))
				return
			}
		}
		l.noteOpeningIdentity(stop, ident)
		var chosen []ssm.Param
		link := &linkInfo{req: req}
		if hold != nil {
			link = hold.link
			// The link that was lost is brought back only to the same ECU,
			// reading the same values in the same order, so that the
			// recording goes on with the same columns.
			if !strings.EqualFold(info.ROMID, link.details.ROMID) {
				closeNow()
				endWith(fmt.Sprintf("The link to the tuner was lost (%s) and a connection came back on %s, but the ECU there reports firmware id %s, not %s as before. The link has ended rather than read another ECU into the same recording. Connect again to read this one.", hold.why, req.Port, strings.ToUpper(info.ROMID), strings.ToUpper(link.details.ROMID)))
				return
			}
			if !strings.EqualFold(info.SSMID, link.details.SSMID) {
				closeNow()
				endWith(fmt.Sprintf("The link to the tuner was lost (%s) and a connection came back on %s, but the ECU there reports SSM system id %s, not %s as before. The link has ended rather than read another ECU into the same recording. Connect again to read this one.", hold.why, req.Port, strings.ToUpper(info.SSMID), strings.ToUpper(link.details.SSMID)))
				return
			}
			offered := map[string]ssm.Param{}
			for _, p := range ssm.Available(info, true) {
				offered[p.ID] = p
			}
			var missing []string
			for _, id := range link.details.Recorded {
				if p, ok := offered[id]; ok {
					chosen = append(chosen, p)
				} else {
					missing = append(missing, id)
				}
			}
			if len(missing) > 0 {
				closeNow()
				endWith(fmt.Sprintf("The link to the tuner was lost (%s) and came back, but the ECU no longer reports %s as supported. The link has ended rather than go on with other columns in the same recording. Connect again.", hold.why, names(missing)))
				return
			}
		} else {
			if k := req.Named; k != nil && !k.sameECU(info.ROMID, info.SSMID) {
				closeNow()
				fail(fmt.Sprintf("Logging profile %q expects firmware %s and SSM %s. The ECU reported %s and %s. No channels were read.", k.Name, k.ROMID, k.SSMID, info.ROMID, info.SSMID))
				return
			}
			// A choice kept for this ECU stands in only where neither a
			// profile nor values were asked for.
			var kept []string
			if req.Port != SimPort && req.Profile == "" {
				mem, _ := sv.liveMemory()
				kept = mem.Profiles[strings.ToUpper(info.ROMID)]
			}
			choice := chooseValues(req, ssm.Available(info, req.Unverified), kept)
			if req.Named != nil {
				choice.note = fmt.Sprintf("Logging profile %q requested %s.", req.Named.Name, names(choice.requested))
			}
			chosen, omitted = choice.params, choice.omitted
			link.details = &logdata.DriveDetails{
				ROMID: info.ROMID, SSMID: info.SSMID, Selection: choice.mode,
				Requested: choice.requested, Recorded: paramIDs(chosen),
			}
			link.profileNote, link.omitted, link.leftOut = choice.note, choice.omitted, choice.leftOut
			link.ident = ident
		}
		if len(chosen) == 0 {
			closeNow()
			if req.Profile == allSupportedProfile {
				fail("The ECU did not advertise any standard channel this logger knows how to read.")
			} else {
				fail("The ECU answered, but none of the requested channels can be read.")
			}
			return
		}
		plan, err := ssm.NewPlan(chosen)
		if err != nil {
			closeNow()
			fail(err.Error())
			return
		}
		// The comparison of ROM ids is made by status(), against the tune
		// that is open whenever the status is read.
		st := liveStatus{State: "on", Port: req.Port, Profile: req.Profile, Sim: req.Port == SimPort, ROMID: info.ROMID, SSMID: info.SSMID, CodeFormat: info.SubaruCodes(), Reconnect: req.Reconnect, ProfileNote: link.profileNote, Omitted: link.omitted}
		for _, p := range chosen {
			st.Params = append(st.Params, paramView(p))
		}
		for _, p := range ssm.Available(info, true) {
			st.Available = append(st.Available, paramView(p))
		}
		// What was left out when the link started stays left out when it
		// comes back; where the ECU offers it now, the card says so.
		offered := ssm.Available(info, req.Unverified)
		st.Omitted = omittedNow(link.omitted, offered)
		st.ProfileNote += offeredNow(link.leftOut, offered)
		// A link that reads every value the ECU offered when it started
		// goes on with those when it comes back to an ECU that offers
		// more, so that a recording keeps its columns; the card names what
		// it does not read (Codex's receipt of 22:39 UTC on issue 7: both
		// windows said that every value was read, and offered no way to
		// read the one the ECU offered since).
		if req.Profile == allSupportedProfile {
			st.NotRead = notReadOf(chosen, offered)
			if note := offeredNotRead(st.NotRead); note != "" {
				st.ProfileNote = strings.TrimSpace(st.ProfileNote + " " + note)
			}
		}
		source := newAcquisition(client, plan, req.Continuous)
		st.AcquisitionMode, st.AcquisitionNote = source.mode, source.note
		wire := newWireLock()
		l.mu.Lock()
		if !current() {
			l.mu.Unlock()
			closeNow()
			return
		}
		// A lost link is taken back only before the time for bringing it
		// back has run out. That is looked at here, with the state of the
		// link locked, in the step that makes it the link that is up: the
		// loop that gives the link up at that time waits for the same lock,
		// and whichever of the two goes first, a link that would be back
		// only after that time is given up. The ECU has answered, but the
		// port is closed and nothing more is sent to it.
		if hold != nil && hold.over() {
			l.mu.Unlock()
			closeNow()
			sv.expireHold(hold)
			return
		}
		// A different tune may have been opened during identification.
		if hold == nil && req.RecordOnConnect && st.Sim && l.ownTune {
			l.mu.Unlock()
			closeNow()
			fail(simNotKept)
			return
		}
		if hold != nil {
			// The link is back: the time shown for bringing it back means
			// nothing any more, and its port may be written to from now on.
			// back is set before the hold is ended (see holding.shut).
			l.restored++
			hold.back.Store(true)
			l.endHoldLocked()
			// Back on the device's port under another number: the link is
			// on that port from now on, and the recording says so.
			if !strings.EqualFold(link.req.Port, req.Port) {
				if l.rec != nil {
					l.rec.backOn = req.Port
				}
				link.req.Port = req.Port
			}
		}
		st.Restored = l.restored
		st.RequestsPerPoll = plan.Requests()
		st.LineLimit = limitOf(plan)
		l.st, l.client, l.info, l.plan, l.wire, l.acquisition = st, client, info, plan, wire, source
		l.cur = link
		l.interruptionError = ""
		// "Connect and record" starts a recording with the link. A link
		// that came back goes on with the recording that was running, and
		// starts none.
		if hold == nil && req.RecordOnConnect {
			if err := sv.armRecordingLocked(); err != nil {
				l.mu.Unlock()
				closeNow()
				fail(err.Error())
				return
			}
		}
		l.mu.Unlock()
		startupTimer.Stop()
		l.publish("status", l.status())
		if req.Port != SimPort {
			sv.rememberPort(req.Port, ident)
			switch {
			case hold != nil:
			case len(req.Params) > 0:
				// What is kept is what was asked for, not what this
				// connection could deliver (ids): a value the ECU did not
				// offer this time is read at a later connect that offers it.
				if asked := askedFor(req.Params); len(asked) > 0 {
					sv.rememberChoice(info.ROMID, asked)
				}
			case req.Standard:
				sv.rememberChoice(info.ROMID, nil)
			}
		}

		start := time.Now()
		lastPoll := start
		var cadence streamCadence
		misses := 0
		// Readings in a row that failed on the port itself (see
		// portFaultLimit).
		portFaults := 0
		// When a reading last came back on this link; until one has, when
		// the link came up (see quietFor).
		answered := start
		// The first reading of a link brought back follows the time the
		// link was lost (see gap below).
		resumed := hold != nil
		// closePort closes the port once no request is on the wire.
		closePort := func() {
			wire.lock()
			defer wire.unlock()
			if err := source.stop("Disconnected."); err != nil {
				log.Printf("closing %s: %v", req.Port, err)
				l.mu.Lock()
				if l.acquisition == source {
					l.interruptionError = err.Error()
				}
				l.mu.Unlock()
			}
			closeNow()
		}
		// A request can stop coming back (a write to a port whose
		// Bluetooth link is gone can block). This loop then sits inside it
		// and can report nothing, so somebody else has to notice. turn
		// counts the readings this loop has begun. A reading that has been
		// out for longer than one can take on a port that works ends the
		// link, as Disconnect would, or has it reconnected.
		var turn atomic.Int64
		limit := sv.cfg.StuckAfter
		if limit <= 0 {
			limit = client.MaxPoll(plan) + stuckMargin
		}
		go func() {
			every := limit / 4
			if every > time.Second {
				every = time.Second
			}
			tick := time.NewTicker(every)
			defer tick.Stop()
			seen, last := turn.Load(), time.Now()
			var out time.Duration // how long the reading seen has been out
			for {
				select {
				case <-stop:
					return
				case <-ended:
					return
				case <-tick.C:
				}
				now := time.Now()
				step := now.Sub(last)
				last = now
				// Time in which this program did not run at all (the
				// computer slept) is not time the request was out.
				if step > 2*every {
					step = 2 * every
				}
				if t := turn.Load(); t != seen {
					seen, out = t, 0
					continue
				}
				if out += step; out > limit {
					go sv.linkStuck(stop, req.Port, out)
					return
				}
			}
		}()
		for {
			select {
			case <-stop:
				closePort()
				return
			default:
			}
			turn.Add(1)
			// The lock is released on the way out whatever happens inside,
			// so a fault while reading cannot leave the link locked.
			var readDuration time.Duration
			var mode, modeNote string
			var fatal error
			var portLost *ssm.PortError
			vals, now, err := func() ([]float64, time.Time, error) {
				wire.lock()
				defer wire.unlock()
				select {
				case <-stop:
					return nil, time.Time{}, errors.New("link closed")
				default:
				}
				pollStart := time.Now()
				values, at, readErr := source.next()
				readDuration = time.Since(pollStart)
				mode, modeNote, fatal, portLost = source.mode, source.note, source.fatal, source.portLost
				return values, at, readErr
			}()
			if fatal != nil {
				// A continuous read that could not be ended retires the
				// link: nothing more may be asked on a line that may still
				// carry answers. Where the port itself failed, that is a
				// lost link like any other, and with Reconnect it is
				// brought back (see live_hold.go); a new link checks the
				// line anew. Where the port still delivers and the ECU
				// could not be made to stop, bringing the link back would
				// only start the same again, so the link ends.
				if portLost != nil && req.Reconnect {
					why := fmt.Sprintf("the serial port %s stopped working during continuous reading (%v)", req.Port, portLost.Err)
					sv.markLost(stop, why)
					closePort()
					go sv.holdLink(stop, why)
					return
				}
				endWith(fatal.Error())
				closePort()
				return
			}
			// An ECU that identified itself as another one, a line that
			// keeps carrying answers no request asked for, a link on which
			// too many requests went unanswered: the reader asks nothing
			// more on this connection, and the link ends with the reason.
			// The recording keeps what was read before.
			if msg := endingRead(err); msg != "" {
				endWith(msg)
				closePort()
				return
			}
			// What this reading does to the status is worked out with the
			// lock held, and the lock is released on the way out whatever
			// happens inside.
			var sample map[string]any
			var gone *ssm.PortError // set when the port is given up
			var quiet time.Duration // set when no reading has come back on a link with Reconnect for too long
			mine, changed := func() (bool, bool) {
				l.mu.Lock()
				defer l.mu.Unlock()
				if !current() {
					return false, false
				}
				modeChanged := l.st.AcquisitionMode != mode || l.st.AcquisitionNote != modeNote
				if mode != l.st.AcquisitionMode {
					cadence = streamCadence{}
					l.st.Rate = 0
				}
				l.st.AcquisitionMode, l.st.AcquisitionNote = mode, modeNote
				if err != nil {
					l.st.Errors++
					if l.rec != nil && l.rec.samples() > 0 {
						l.rec.missedScan = true
						l.rec.failedAfterRow++
					}
					misses++
					var pe *ssm.PortError
					if errors.As(err, &pe) {
						if portFaults++; portFaults >= portFaultLimit {
							gone = pe
							return true, false
						}
					} else {
						portFaults = 0
					}
					// A port that goes quiet without reporting an error
					// (a Bluetooth link that dropped, it may be) cannot be
					// told from an ECU that does not answer. With
					// Reconnect it is waited for no longer than quietFor:
					// the link is then taken as lost, as one whose port
					// failed is.
					if req.Reconnect {
						if q := time.Since(answered); q >= sv.quietFor() {
							quiet = q
							return true, false
						}
					}
					if misses >= 3 && l.st.State == "on" {
						l.st.State = "silent"
						l.st.Error = "The ECU stopped answering (ignition off, or the link dropped). Still trying. If the readings do not come back with the ignition on, disconnect and connect again."
						if req.Reconnect {
							l.st.Error = fmt.Sprintf("The ECU stopped answering (ignition off, or the link dropped). Still trying. Once no reading has come back for %.0f s, the port is closed and the link is brought back by itself.", sv.quietFor().Seconds())
						}
						return true, true
					}
					return true, modeChanged
				}
				// A reading after readings that failed, or the first one of
				// a link brought back, follows a stretch without readings:
				// its sample says so (gap), so that a chart does not join
				// it to the readings before.
				gap := misses > 0 || resumed
				resumed = false
				recovered := l.st.State == "silent" || modeChanged
				misses, portFaults = 0, 0
				answered = time.Now()
				l.st.State, l.st.Error = "on", ""
				l.st.Polls++
				l.st.LastPollMS = readDuration.Seconds() * 1000
				if mode == "continuous" || mode == "qualifying" {
					if hz, ready := cadence.observe(now); ready {
						l.st.Rate = hz
					}
				} else if dt := now.Sub(lastPoll).Seconds(); dt > 0 {
					inst := 1 / dt
					if l.st.Rate == 0 {
						l.st.Rate = inst
					} else {
						l.st.Rate += 0.2 * (inst - l.st.Rate)
					}
				}
				lastPoll = now
				l.last, l.lastAt = vals, now
				recN := 0
				if l.rec != nil {
					if l.rec.addScan(now, vals) {
						recovered = true
					} // publish first storage fault
					recN = l.rec.samples()
				}
				sample = map[string]any{"t": now.Sub(start).Seconds(), "completedAtMs": now.UnixMilli(), "v": Floats(vals), "n": l.st.Polls, "rate": l.st.Rate, "lastPollMs": l.st.LastPollMS, "rec": recN}
				if gap {
					sample["gap"] = true
				}
				return true, recovered
			}()
			if !mine {
				closePort()
				return
			}
			if quiet > 0 {
				why := fmt.Sprintf("no reading came back from the ECU on %s for %.0f s, %d in a row failed; the ignition may be off, or the Bluetooth connection dropped without the port reporting an error", req.Port, quiet.Seconds(), misses)
				sv.markLost(stop, why)
				closePort()
				go sv.holdLink(stop, why)
				return
			}
			if gone != nil {
				// An ECU that does not answer is waited for. A port that
				// fails is not: nothing sent to it comes back, and a link
				// shown as "still trying" would keep a recording open that
				// no reading is added to. With Reconnect the port is closed
				// and opened anew (see live_hold.go); otherwise the
				// recording is saved and the windows are told before the
				// port is closed, so that neither waits for a port that
				// takes long to close.
				how := "reading from it"
				switch gone.Op {
				case "write":
					how = "writing to it"
				case "read timeout":
					how = "setting its read timeout"
				}
				if req.Reconnect {
					why := fmt.Sprintf("the serial port %s stopped working: %s failed on %d readings in a row (%v)", req.Port, how, portFaultLimit, gone.Err)
					sv.markLost(stop, why)
					closePort()
					go sv.holdLink(stop, why)
					return
				}
				endWith(fmt.Sprintf("The serial port %s stopped working: %s failed on %d readings in a row (%v). The connection to the tuner was most likely lost. The link has ended. Connect again once the tuner is back.", req.Port, how, portFaultLimit, gone.Err))
				closePort()
				return
			}
			if changed {
				l.publish("status", l.status())
			}
			if err != nil {
				select {
				case <-stop:
				case <-time.After(250 * time.Millisecond):
				}
				continue
			}
			l.publish("sample", sample)
		}
	}()
}

// expireStartup detaches the attempt even if the OS has not returned from
// opening the port or the first request. The worker closes a late-opened
// handle itself. Once connected, the polling watchdog owns timeouts.
func (l *live) expireStartup(stop chan struct{}, port string) {
	l.mu.Lock()
	if l.stop != stop || l.st.State != "connecting" {
		l.mu.Unlock()
		return
	}
	closePort := l.closePort
	why := fmt.Sprintf("The serial port %s did not open before the connection timed out. Check that the tuner is powered and paired, then connect again using its outgoing port.", port)
	if closePort != nil {
		why = fmt.Sprintf("ECU identification on %s did not finish before the connection timed out. Check the ignition and the outgoing port, then connect again.", port)
	}
	l.stop, l.ended, l.closePort = nil, nil, nil
	l.st = liveStatus{State: "off", Port: port, Profile: l.st.Profile, Error: why}
	close(stop)
	l.mu.Unlock()
	if closePort != nil {
		go closePort()
	}
	l.publish("status", l.status())
}

// disconnect stops reading and closes the port, as Disconnect does. A
// recording that is still running is finalized just as it would be on a
// manual Stop.
func (sv *Server) disconnect() { sv.disconnectFor(logdata.EndDisconnect) }

// disconnectFor is disconnect for a caller that ends the link for another
// reason: reason is what a recording that was running says of why it
// ended (logdata.DriveEnd).
func (sv *Server) disconnectFor(reason string) {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	sv.disconnectLocked(reason)
}

// linkStuck ends a link whose reading has not come back from the port for
// the time out, or, with Reconnect, has it brought back (see live_hold.go).
// stop names the link that was found stuck: if it has been disconnected or
// replaced since, nothing is done.
func (sv *Server) linkStuck(stop chan struct{}, port string, out time.Duration) {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	l := sv.live
	l.mu.Lock()
	mine := l.stop == stop
	reconnect := mine && l.cur != nil && l.cur.req.Reconnect
	l.mu.Unlock()
	if !mine {
		return
	}
	if reconnect {
		why := fmt.Sprintf("a request sent to the serial port %s had not come back for %.0f s", port, out.Seconds())
		sv.markLost(stop, why)
		sv.holdLinkLocked(stop, why)
		return
	}
	sv.endLinkLocked(port, fmt.Sprintf("A request sent to the serial port %s has not come back for %.0f s, so the port is not responding. A Bluetooth connection that was lost can do this. The link has ended. Connect again once the tuner is back.", port, out.Seconds()), logdata.EndLink)
}

// disconnectLocked is disconnectFor for a caller that holds linkMu.
func (sv *Server) disconnectLocked(reason string) { sv.endLinkLocked("", "", reason) }

// endLinkLocked ends the link for a caller that holds linkMu. With a
// reason, the status of the link that is now off names the port and says
// why it ended; Disconnect gives none. reason is what a recording that
// was running says of why it ended, with why as its detail
// (logdata.DriveEnd).
func (sv *Server) endLinkLocked(port, why, reason string) {
	l := sv.live
	l.mu.Lock()
	stop, ended, closePort := l.stop, l.ended, l.closePort
	l.stop, l.ended, l.closePort = nil, nil, nil
	// A lost link that was being brought back is no longer: nothing is
	// tried after this, and nothing happens when the time shown for it
	// passes.
	l.endHoldLocked()
	l.mu.Unlock()
	if stop != nil {
		close(stop)
		// A loop that is stuck is not waited for beyond this: one that is
		// opening its port, or one inside a request that does not come back
		// (a write to a port whose Bluetooth link is gone can block). It
		// finds itself replaced when it comes back, and goes. A port it has
		// open is closed now, so that it can be opened again and a request
		// stuck on it can end. That is done on the side, so that Disconnect
		// answers even if closing the port takes long.
		select {
		case <-ended:
		case <-time.After(sv.cfg.LinkWait):
			if closePort != nil {
				go closePort()
			}
		}
	}
	l.mu.Lock()
	recording := l.rec != nil
	l.mu.Unlock()
	if recording {
		sv.stopRecording(logdata.DriveEnd{Reason: reason, Detail: why})
	}
	l.mu.Lock()
	if why == "" && l.interruptionError != "" {
		why, port = l.interruptionError, l.st.Port
	}
	l.interruptionError = ""
	l.st = liveStatus{State: "off"}
	if why != "" {
		l.st.Port, l.st.Error = port, why
	}
	l.client, l.wire, l.rec, l.cur, l.acquisition = nil, nil, nil, nil, nil
	l.mu.Unlock()
	l.publish("status", l.status())
}

// simNotKept says why a recording of the simulated car has no place next to
// a tune of the owner's.
const simNotKept = "The simulated car is not your car: every value it gives is made up. " +
	"A recording of it is kept only with the demonstration data, never next to a tune of your own, where it would sit among your logs like a drive that happened. " +
	"To try recording, choose \"Try it with demonstration data\" on the start page."

// simLogNote is the first note on a recording of the simulated car.
const simLogNote = "Recorded from the built-in simulated car, not from an ECU: every reading in it is made up. " +
	"It is demonstration data. It is not saved to a file, and it is closed when a tune of your own is opened."

// simNotSaved is what the page is told in place of a file name.
const simNotSaved = "It came from the simulated car, so it is demonstration data: it is not saved to a file, and it is closed when a tune of your own is opened."

// startRecording begins a recording. Every window is told by a status event,
// so that each of them offers "Stop" from then on.
func (sv *Server) startRecording() error {
	l := sv.live
	l.mu.Lock()
	if l.stop == nil || (l.st.State != "on" && l.st.State != "silent") {
		l.mu.Unlock()
		return errors.New("connect first")
	}
	if l.st.Sim && l.ownTune {
		l.mu.Unlock()
		return errors.New(simNotKept)
	}
	if l.rec != nil {
		l.mu.Unlock()
		return errors.New("already recording")
	}
	err := sv.armRecordingLocked()
	l.mu.Unlock()
	if err != nil {
		return err
	}
	l.publish("status", l.status())
	return nil
}

// armRecordingLocked starts the normal recorder on the identified link's
// exact polling plan. Both manual Start and record-on-connect use it.
func (sv *Server) armRecordingLocked() error {
	l := sv.live
	r := &recording{start: time.Now(), sim: l.st.Sim, params: l.plan.Params}
	if r.sim {
		r.cols = make([][]float64, len(r.params))
	} else {
		var err error
		// A link that reconnects by itself can lose readings in the middle
		// of a recording; its file has a column that marks where.
		r.spool, err = newCaptureSpoolWithDetails(sv.cfg.DataDir, r.start, r.params, l.st.Reconnect, l.cur.details)
		if err != nil {
			return fmt.Errorf("cannot start a disk recording: %w", err)
		}
	}
	l.rec = r
	l.recNumber++
	l.lastRec = nil
	return nil
}

func (r *recording) samples() int {
	if r.spool != nil {
		return r.spool.rows
	}
	return len(r.t)
}

// addScan reports a new storage fault so every open window receives it.
func (r *recording) addScan(at time.Time, vals []float64) bool {
	// Several frames can arrive in one driver read before manual Record.
	if at.Before(r.start) || len(vals) != len(r.params) {
		return false
	}
	linkLost := r.resumeAt(at)
	missed := r.missedScan
	r.missedScan = false
	stamp := at.Sub(r.start).Seconds()
	if r.spool != nil {
		if r.spool.fault == nil {
			var ports logdata.PortChange
			if linkLost {
				ports = r.outages[len(r.outages)-1].ports()
			}
			r.spool.fault = r.spool.append(stamp, vals, missed, linkLost, ports)
			if r.spool.fault == nil {
				r.failedAfterRow = 0
			}
			return r.spool.fault != nil
		}
		return false
	}
	if missed {
		if r.missedRows == nil {
			r.missedRows = make(map[int]bool)
		}
		r.missedRows[len(r.t)] = true
	}
	r.t = append(r.t, stamp)
	for i, value := range vals {
		r.cols[i] = append(r.cols[i], value)
	}
	return false
}

// recordingLog turns a finished recording into a log in this tool's CSV
// layout, so that it goes through exactly the same import as any other log.
func recordingLog(r *recording, name string) ([]byte, error) {
	if len(r.t) < 2 {
		return nil, errors.New("the recording holds no readings")
	}
	lg := captureLayout(r.params)
	lg.Name, lg.Time, lg.Gap = name, r.t, make([]bool, len(r.t))
	for row := range r.missedRows {
		lg.MissedScans[row] = true
		lg.Gap[row] = true
	}
	if len(r.outages) > 0 {
		lg.LinkLosses = make(map[int]bool)
	}
	for _, o := range r.outages {
		if o.Row > 0 && o.Row < len(r.t) {
			lg.LinkLosses[o.Row] = true
			lg.Gap[o.Row] = true
			if c := o.ports(); c.Changed() {
				if lg.PortChanges == nil {
					lg.PortChanges = make(map[int]logdata.PortChange)
				}
				lg.PortChanges[o.Row] = c
			}
		}
	}
	for i, ch := range lg.Channels {
		ch.Data = r.cols[i]
	}
	var buf bytes.Buffer
	if err := logdata.WriteCSV(&buf, lg); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// stopRecording ends the recording, saves it and opens it as a log. It
// returns the log, the file it was saved as, and a note for the owner where
// there is no such file (or no log): what happened to the recording instead.
// errNotRecording is the answer to "Stop" when nothing is being recorded.
var errNotRecording = errors.New("not recording")

// stopRecording ends the recording, saves it and opens it as a log. What
// became of it is kept in the status of the link and written to the
// program's own output, so that it is known however the recording ended:
// by "Stop", by "Disconnect", by a fault on the link or when the program is
// closed, when no page is there to show an answer. A status event tells
// every window that the recording has ended.
//
// Real disk recordings retain even a single complete scan. Opening a log in
// the analysis session requires two scans and enough room for the whole CSV.
//
// end says why the recording ends; its file keeps that as its last line,
// with the count of the readings that failed after its last row
// (logdata.DriveEnd).
func (sv *Server) stopRecording(end logdata.DriveEnd) (e *logEntry, saved, note string, err error) {
	return sv.stopRecordingIf(nil, end)
}

// With a link token, a retiring worker may stop only its own recorder.
func (sv *Server) stopLinkRecording(stop chan struct{}, end logdata.DriveEnd) (e *logEntry, saved, note string, err error) {
	return sv.stopRecordingIf(func(l *live) bool { return stop == nil || l.stop == stop }, end)
}

// stopRecordingOf stops r only if it is still the recording that is
// running: a recording started after it, on a link connected since, is not
// stopped.
func (sv *Server) stopRecordingOf(r *recording, end logdata.DriveEnd) (e *logEntry, saved, note string, err error) {
	return sv.stopRecordingIf(func(l *live) bool { return l.rec == r }, end)
}

// stopRecordingIf is stopRecording for a caller that may stop only a
// recording of its own: mine looks at the state of the live link, with that
// state locked, and reports whether the recording running is the caller's
// to stop. Without mine, the recording running is stopped, whichever it is.
func (sv *Server) stopRecordingIf(mine func(l *live) bool, end logdata.DriveEnd) (e *logEntry, saved, note string, err error) {
	l := sv.live
	l.mu.Lock()
	if mine != nil && !mine(l) {
		l.mu.Unlock()
		return nil, "", "", errNotRecording
	}
	number := l.recNumber
	r := l.rec
	l.rec = nil
	if r != nil {
		// No reading is added to r or counted against it from here on:
		// the link loop reaches a recording only through l.rec.
		end.FailedAfterLastRow = r.failedAfterRow
		r.end = &end
	}
	l.mu.Unlock()
	if r == nil {
		return nil, "", "", errNotRecording
	}
	n := r.samples()
	if n == 0 || (r.spool == nil && n < 2) {
		note = fmt.Sprintf("It was stopped after %d reading(s), before it held the two a log needs, so there was nothing to keep.", n)
		if r.spool != nil {
			if r.spool.fault != nil {
				note = "No complete reading was saved: " + r.spool.fault.Error()
			}
			if discardErr := r.spool.discard(); discardErr != nil {
				note += " " + discardErr.Error()
			}
		}
	} else {
		e, saved, note, err = sv.endRecording(r)
	}
	out := &lastRecording{Samples: n, Saved: saved, Note: note, Sim: r.sim}
	if saved != "" {
		out.Name = filepath.Base(saved)
	}
	if e != nil {
		out.Name = e.Name
	}
	if err != nil {
		out.Note = err.Error()
	}
	l.mu.Lock()
	if l.recNumber == number {
		l.lastRec = out
	}
	l.mu.Unlock()
	l.publish("status", l.status())
	switch {
	case saved != "":
		log.Printf("recording saved: %d readings in %s", out.Samples, saved)
	case r.sim:
	default:
		log.Printf("recording of %d readings NOT saved to a file. %s", out.Samples, out.Note)
	}
	return e, saved, note, err
}

// writeTo writes settings and the completion receipt. Tests inject a storage
// fault or a slow final save without changing the serial poll path.
var writeTo = func(f *os.File, data []byte) (int, error) { return f.Write(data) }

func (sv *Server) endRecording(r *recording) (*logEntry, string, string, error) {
	if r.sim {
		return sv.keepSimRecording(r)
	}
	// A preassembled recording can also be supplied by an in-process caller.
	if r.spool == nil {
		s, err := newCaptureSpool(sv.cfg.DataDir, r.start, r.params, len(r.outages) > 0)
		if err != nil {
			return nil, "", "", err
		}
		r.spool = s
		after := map[int]bool{}
		ports := map[int]logdata.PortChange{}
		for _, o := range r.outages {
			after[o.Row] = true
			ports[o.Row] = o.ports()
		}
		row := make([]float64, len(r.params))
		for i, stamp := range r.t {
			for j := range row {
				row[j] = r.cols[j][i]
			}
			if err := s.append(stamp, row, r.missedRows[i], i > 0 && after[i], ports[i]); err != nil {
				s.fault = err
				break
			}
		}
	}
	r.spool.end = r.end
	return sv.finishCapture(r.spool, outageNote(r))
}

// keepSimRecording deals with a recording of the simulated car. It is
// made-up data and is treated as part of the demonstration: it says what it
// is in its name and in its first note, it is closed when a tune of the
// owner's is opened, and it is never written to a file, where a later
// session would take it for a real drive. Next to a tune of the owner's it
// is not kept at all.
func (sv *Server) keepSimRecording(r *recording) (*logEntry, string, string, error) {
	name := "simulated-car_" + r.start.Format("20060102-150405") + ".csv"
	data, err := recordingLog(r, name)
	if err != nil {
		return nil, "", "", err
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.s.current != nil && !sv.s.current.Demo {
		return nil, "", "The recording was not kept. " + simNotKept, nil
	}
	e, err := sv.s.importLog(name, "demo", "", data)
	if err != nil {
		return nil, "", "", err
	}
	e.Log.Warnings = append([]string{simLogNote}, e.Log.Warnings...)
	return e, "", simNotSaved, nil
}

// readCodes reads the trouble code memory between two polls. It waits for
// the request on the wire for as long as Disconnect waits for a reader
// (wait); a request that has not come back by then is not waited for, and
// the answer says so.
func (l *live) readCodes(wait time.Duration) ([]ssm.Code, error) {
	l.mu.Lock()
	client, info, state, wire, source := l.client, l.info, l.st.State, l.wire, l.acquisition
	l.mu.Unlock()
	if client == nil || wire == nil || state == "off" || state == "connecting" {
		return nil, errors.New("connect first")
	}
	if !wire.lockWithin(wait) {
		return nil, fmt.Errorf("The trouble codes were not read: the request before them has not come back from the ECU after %s. The tuner may have lost its connection; disconnect and connect again.", wait)
	}
	defer wire.unlock()
	current := func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.client == client && l.stop != nil
	}
	changed := errors.New("the connection changed while reading trouble codes")
	if !current() {
		return nil, changed
	}
	if source != nil {
		if err := source.stop("Using polling after the trouble-code request."); err != nil {
			return nil, err
		}
		if !current() {
			return nil, changed
		}
	}
	codes, err := client.ReadCodes(info)
	if !current() {
		return nil, changed
	}
	return codes, err
}
