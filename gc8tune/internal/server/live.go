package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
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

// portFaultLimit is the number of readings in a row that have to fail on
// the serial port itself (a read or a write that returns an error, not an
// answer that does not come) before the port is taken to be gone and the
// link is ended. A reading is tried three times, so one failed read or
// write does not count as a failed reading.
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
}

// listPorts returns the serial ports of the machine. Bluetooth serial ports
// look like any other COM port; Windows does not say through this interface
// which of the tuner's two ports is the outgoing one.
func listPorts() []portInfo {
	var out []portInfo
	if det, err := enumerator.GetDetailedPortsList(); err == nil {
		for _, d := range det {
			p := portInfo{Name: d.Name}
			if d.IsUSB {
				p.Detail = strings.TrimSpace(fmt.Sprintf("USB %s:%s %s", d.VID, d.PID, d.Product))
			}
			out = append(out, p)
		}
	} else if names, err := serial.GetPortsList(); err == nil {
		for _, n := range names {
			out = append(out, portInfo{Name: n})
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

type liveStatus struct {
	State      string      `json:"state"` // off, connecting, on, silent
	Port       string      `json:"port"`
	Sim        bool        `json:"sim"`
	Error      string      `json:"error,omitempty"`
	ROMID      string      `json:"romId,omitempty"`
	SSMID      string      `json:"ssmId,omitempty"`
	ROMCheck   string      `json:"romCheck,omitempty"` // match, mismatch, none
	ROMNote    string      `json:"romNote,omitempty"`
	Params     []liveParam `json:"params"`    // being read
	Available  []liveParam `json:"available"` // what the ECU says it supports
	Rate       float64     `json:"rate"`      // readings per second
	Polls      int         `json:"polls"`
	Errors     int         `json:"errors"`
	Recording  bool        `json:"recording"`
	RecSamples int         `json:"recSamples"`
	RecSeconds float64     `json:"recSeconds"`
	CodeFormat bool        `json:"codeFormat"` // trouble codes can be decoded
	// LastRecording says what became of the recording that ended last,
	// however it ended: by "Stop", with the link, or with a fault on it.
	LastRecording *lastRecording `json:"lastRecording,omitempty"`
}

// lastRecording is the outcome of a recording.
type lastRecording struct {
	Name    string `json:"name,omitempty"`  // as listed under Logs; empty when it was not kept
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
	// wire is the lock of the current link's port. Every link has a lock of
	// its own: a request of a link that was given up, stuck on a port that
	// does not come back, holds up nothing of the link connected after it.
	wire wireLock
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
}

func newLive() *live {
	return &live{st: liveStatus{State: "off"}, subs: map[chan []byte]bool{}}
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
		st.RecSamples = len(l.rec.t)
		st.RecSeconds = time.Since(l.rec.start).Seconds()
	}
	st.LastRecording = l.lastRec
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
	Port       string   `json:"port"`
	Params     []string `json:"params"`
	Unverified bool     `json:"unverified"`
}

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

// setTune tells the link which tune is open as the current tune (nil for
// none). While a link is up, a status event goes out with the comparison
// against that tune, so that every window shows it.
func (l *live) setTune(f *tune.File) {
	l.mu.Lock()
	l.tuneROM, l.tuneOpen = "", f != nil
	if f != nil {
		l.tuneROM = f.RomID()
	}
	up := l.st.State == "on" || l.st.State == "silent"
	l.mu.Unlock()
	if up {
		l.publish("status", l.status())
	}
}

// showTune passes the current tune to the live link. It is called with the
// session lock held by every request that opens or replaces the current tune.
func (sv *Server) showTune() {
	var f *tune.File
	if sv.s.current != nil {
		f = sv.s.current.File
	}
	sv.live.setTune(f)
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
	l := sv.live
	if req.Port == "" {
		return errors.New("choose a port")
	}
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	sv.disconnectLocked()
	sv.mu.Lock()
	var cal *model.Cal
	if sv.s.current != nil {
		cal = sv.s.current.Cal
	}
	sv.mu.Unlock()

	stop, ended := make(chan struct{}), make(chan struct{})
	l.mu.Lock()
	l.st = liveStatus{State: "connecting", Port: req.Port, Sim: req.Port == SimPort}
	l.stop, l.ended = stop, ended
	l.mu.Unlock()
	l.publish("status", l.status())

	go func() {
		defer close(ended)
		// current reports whether this loop is still the link. Hold l.mu.
		current := func() bool { return l.stop == stop }
		fail := func(msg string) {
			l.mu.Lock()
			if !current() {
				l.mu.Unlock()
				return
			}
			l.st = liveStatus{State: "off", Port: req.Port, Error: msg}
			l.client = nil
			l.mu.Unlock()
			l.publish("status", l.status())
		}
		// endWith ends the link from inside this loop: the status goes to
		// off with the reason, and a recording that was running is saved,
		// because with the link off the page offers no way to stop it.
		endWith := func(msg string) {
			fail(msg)
			l.mu.Lock()
			recording := current() && l.rec != nil
			l.mu.Unlock()
			if recording {
				func() {
					defer func() {
						if v := recover(); v != nil {
							log.Printf("internal error while saving the recording: %v\n%s", v, debug.Stack())
						}
					}()
					sv.stopRecording()
				}()
				l.publish("status", l.status())
			}
		}
		var port ssm.Port
		var err error
		// closeNow closes the port once, whoever comes first: this loop, or
		// Disconnect when this loop does not let go of the port in time.
		var closeNow func()
		// This loop runs on its own, outside any request. A fault in it
		// (an answer from the ECU the code does not expect, say) ends the
		// link, not the program.
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			log.Printf("internal error on the live link: %v\n%s", v, debug.Stack())
			if closeNow != nil {
				closeNow()
			} else if port != nil {
				port.Close()
			}
			endWith(fmt.Sprintf("The live link stopped because of an internal error (%v). That is a defect in gc8tune; the open tune and draft are not affected.", v))
		}()
		if req.Port == SimPort {
			if cal == nil {
				f, perr := tune.Parse(sim.Tune(sim.TuneOptions{}))
				if perr != nil {
					fail(perr.Error())
					return
				}
				cal = model.Bind(f)
			}
			port = ssm.NewSimCar(cal, time.Now().UnixNano())
		} else if port, err = sv.cfg.OpenPort(req.Port); err != nil {
			fail(fmt.Sprintf("%s could not be opened: %v. Check that the tuner is powered and paired, and that no other program (projectLAMBDA included) has the port open.", req.Port, err))
			return
		}
		// Opening can take long (a Bluetooth port whose device is not
		// there). If the link was given up meanwhile, the port is closed
		// again and nothing is said. Otherwise the link keeps a way to
		// close it, for Disconnect.
		closeNow = sync.OnceFunc(func() { port.Close() })
		l.mu.Lock()
		mine := current()
		if mine {
			l.closePort = closeNow
		}
		l.mu.Unlock()
		if !mine {
			closeNow()
			return
		}
		client := ssm.NewClient(port)
		var info *ssm.ECUInfo
		for try := 0; try < 3 && info == nil; try++ {
			select {
			case <-stop:
				closeNow()
				return
			default:
			}
			info, err = client.Init()
		}
		if err != nil {
			closeNow()
			if errors.Is(err, ssm.ErrNoAnswer) {
				fail("The port opened, but the ECU did not answer. Check that the ignition is on, that the tuner is plugged into the diagnostic connector, and that this is the tuner's outgoing port (Windows creates two).")
			} else {
				fail(err.Error())
			}
			return
		}
		avail := ssm.Available(info, req.Unverified)
		var chosen []ssm.Param
		if len(req.Params) > 0 {
			want := map[string]bool{}
			for _, id := range req.Params {
				want[id] = true
			}
			for _, p := range avail {
				if want[p.ID] {
					chosen = append(chosen, p)
				}
			}
		} else {
			for _, p := range avail {
				if p.Core {
					chosen = append(chosen, p)
				}
			}
		}
		if len(chosen) == 0 {
			closeNow()
			fail("The ECU answered, but reports none of the requested values as supported.")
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
		st := liveStatus{State: "on", Port: req.Port, Sim: req.Port == SimPort, ROMID: info.ROMID, SSMID: info.SSMID, CodeFormat: info.SubaruCodes()}
		for _, p := range chosen {
			st.Params = append(st.Params, paramView(p))
		}
		for _, p := range ssm.Available(info, true) {
			st.Available = append(st.Available, paramView(p))
		}
		wire := newWireLock()
		l.mu.Lock()
		if !current() {
			l.mu.Unlock()
			closeNow()
			return
		}
		l.st, l.client, l.info, l.plan, l.wire = st, client, info, plan, wire
		l.mu.Unlock()
		l.publish("status", l.status())

		start := time.Now()
		lastPoll := start
		misses := 0
		// Readings in a row that failed on the port itself (see
		// portFaultLimit).
		portFaults := 0
		// closePort closes the port once no request is on the wire.
		closePort := func() {
			wire.lock()
			defer wire.unlock()
			closeNow()
		}
		// A request can stop coming back (a write to a port whose
		// Bluetooth link is gone can block). This loop then sits inside it
		// and can report nothing, so somebody else has to notice. turn
		// counts the readings this loop has begun. A reading that has been
		// out for longer than one can take on a port that works ends the
		// link, as Disconnect would.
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
			vals, err := func() ([]float64, error) {
				wire.lock()
				defer wire.unlock()
				return client.Poll(plan)
			}()
			now := time.Now()
			// What this reading does to the status is worked out with the
			// lock held, and the lock is released on the way out whatever
			// happens inside.
			var sample map[string]any
			var gone *ssm.PortError // set when the port is given up
			mine, changed := func() (bool, bool) {
				l.mu.Lock()
				defer l.mu.Unlock()
				if !current() {
					return false, false
				}
				if err != nil {
					l.st.Errors++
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
					if misses >= 3 && l.st.State == "on" {
						l.st.State = "silent"
						l.st.Error = "The ECU stopped answering (ignition off, or the link dropped). Still trying. If the readings do not come back with the ignition on, disconnect and connect again."
						return true, true
					}
					return true, false
				}
				recovered := l.st.State == "silent"
				misses, portFaults = 0, 0
				l.st.State, l.st.Error = "on", ""
				l.st.Polls++
				if dt := now.Sub(lastPoll).Seconds(); dt > 0 {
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
					if len(vals) == len(l.rec.cols) {
						l.rec.t = append(l.rec.t, now.Sub(l.rec.start).Seconds())
						for i := range vals {
							l.rec.cols[i] = append(l.rec.cols[i], vals[i])
						}
					}
					recN = len(l.rec.t)
				}
				sample = map[string]any{"t": now.Sub(start).Seconds(), "v": Floats(vals), "n": l.st.Polls, "rate": l.st.Rate, "rec": recN}
				return true, recovered
			}()
			if !mine {
				closePort()
				return
			}
			if gone != nil {
				// An ECU that does not answer is waited for. A port that
				// fails is not: nothing sent to it comes back, and a link
				// shown as "still trying" would keep a recording open that
				// no reading is added to. The recording is saved and the
				// windows are told before the port is closed, so that
				// neither waits for a port that takes long to close.
				how := "reading from it"
				if gone.Op == "write" {
					how = "writing to it"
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
	return nil
}

// disconnect stops reading and closes the port. A recording that is still
// running is kept: it is saved and opened as a log, as if it had been
// stopped by hand. (One with fewer than two readings holds nothing to keep.)
func (sv *Server) disconnect() {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	sv.disconnectLocked()
}

// linkStuck ends a link whose reading has not come back from the port for
// the time out. stop names the link that was found stuck: if it has been
// disconnected or replaced since, nothing is done.
func (sv *Server) linkStuck(stop chan struct{}, port string, out time.Duration) {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	l := sv.live
	l.mu.Lock()
	mine := l.stop == stop
	l.mu.Unlock()
	if !mine {
		return
	}
	sv.endLinkLocked(port, fmt.Sprintf("A request sent to the serial port %s has not come back for %.0f s, so the port is not responding. A Bluetooth connection that was lost can do this. The link has ended. Connect again once the tuner is back.", port, out.Seconds()))
}

// disconnectLocked is disconnect for a caller that holds linkMu.
func (sv *Server) disconnectLocked() { sv.endLinkLocked("", "") }

// endLinkLocked ends the link for a caller that holds linkMu. With a
// reason, the status of the link that is now off names the port and says
// why it ended; Disconnect gives none.
func (sv *Server) endLinkLocked(port, why string) {
	l := sv.live
	l.mu.Lock()
	stop, ended, closePort := l.stop, l.ended, l.closePort
	l.stop, l.ended, l.closePort = nil, nil, nil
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
		sv.stopRecording()
	}
	l.mu.Lock()
	l.st = liveStatus{State: "off"}
	if why != "" {
		l.st.Port, l.st.Error = port, why
	}
	l.client, l.wire, l.rec = nil, nil, nil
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

// ownTune reports whether the current tune is one of the owner's, as
// opposed to none or the demonstration.
func (sv *Server) ownTune() bool {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.s.current != nil && !sv.s.current.Demo
}

// startRecording begins a recording of the values being read. The simulated
// car is not recorded while a tune of the owner's is open.
func (sv *Server) startRecording() error {
	if sv.live.status().Sim && sv.ownTune() {
		return errors.New(simNotKept)
	}
	return sv.live.startRecording()
}

// startRecording begins a recording. Every window is told by a status event,
// so that each of them offers "Stop" from then on.
func (l *live) startRecording() error {
	l.mu.Lock()
	if l.st.State != "on" && l.st.State != "silent" {
		l.mu.Unlock()
		return errors.New("connect first")
	}
	if l.rec != nil {
		l.mu.Unlock()
		return errors.New("already recording")
	}
	r := &recording{start: time.Now(), sim: l.st.Sim, params: l.plan.Params}
	r.cols = make([][]float64, len(r.params))
	l.rec = r
	l.lastRec = nil
	l.mu.Unlock()
	l.publish("status", l.status())
	return nil
}

// recordingLog turns a finished recording into a log in this tool's CSV
// layout, so that it goes through exactly the same import as any other log.
func recordingLog(r *recording, name string) ([]byte, error) {
	if len(r.t) < 2 {
		return nil, errors.New("the recording holds no readings")
	}
	lg := &logdata.Log{Name: name, Time: r.t, Gap: make([]bool, len(r.t))}
	for i, p := range r.params {
		ch := &logdata.Channel{Name: p.Name, Units: p.Units, SrcUnits: p.Units, Data: r.cols[i]}
		if info, ok := logdata.InfoFor(p.Key); ok {
			ch.Name, ch.Key = info.Name, p.Key
		}
		lg.Add(ch)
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
// A recording stopped before it held two readings has nothing to keep. That
// is said in the note; it is not an error, because the recording has ended
// all the same.
func (sv *Server) stopRecording() (e *logEntry, saved, note string, err error) {
	l := sv.live
	l.mu.Lock()
	r := l.rec
	l.rec = nil
	l.mu.Unlock()
	if r == nil {
		return nil, "", "", errNotRecording
	}
	if len(r.t) < 2 {
		note = fmt.Sprintf("It was stopped after %d reading(s), before it held the two a log needs, so there was nothing to keep.", len(r.t))
	} else {
		e, saved, note, err = sv.endRecording(r)
	}
	out := &lastRecording{Samples: len(r.t), Saved: saved, Note: note, Sim: r.sim}
	if e != nil {
		out.Name = e.Name
	}
	if err != nil {
		out.Note = "The recording could not be kept: " + err.Error()
	}
	l.mu.Lock()
	l.lastRec = out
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

// saveNewFile writes data to a file that must not exist yet. Part of a
// recording is not a recording: a file that could only be written in part
// is taken away again rather than left to be mistaken for the drive.
func saveNewFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = writeTo(f, data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// writeTo writes to a file. A variable so that a test can make it fail.
var writeTo = func(f *os.File, data []byte) (int, error) { return f.Write(data) }

// endRecording saves a finished recording and opens it as a log.
func (sv *Server) endRecording(r *recording) (e *logEntry, saved, note string, err error) {
	if r.sim {
		return sv.keepSimRecording(r)
	}
	dir := filepath.Join(sv.cfg.DataDir, "logs")
	mkErr := os.MkdirAll(dir, 0o755)
	// One file per recording: a second recording begun within the same
	// second gets a number after its name and replaces nothing.
	stem := "live_" + r.start.Format("20060102-150405")
	name := stem + ".csv"
	for i := 2; i < 1000; i++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			break
		}
		name = fmt.Sprintf("%s-%d.csv", stem, i)
	}
	data, err := recordingLog(r, name)
	if err != nil {
		return nil, "", "", err
	}
	path := filepath.Join(dir, name)
	saved = path
	saveErr := mkErr
	if saveErr == nil {
		saveErr = saveNewFile(path, data)
	}
	if saveErr != nil {
		// The readings are still worth having: the log is opened from
		// memory, and the owner is told that no file holds it.
		saved = ""
		note = fmt.Sprintf("It could NOT be saved to a file (%v). It is open under Logs for now and is lost when the program ends.", saveErr)
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	e, err = sv.s.importLog(name, "live", path, data)
	if err == nil && e != nil && e.Log != nil {
		e.Log.Warnings = append(e.Log.Warnings, liveLogNote)
		if saveErr != nil {
			e.Log.Warnings = append(e.Log.Warnings, "This recording could not be saved to a file. It is lost when the program ends.")
		}
	}
	return e, saved, note, err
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

// liveLogNote is attached to every log recorded over the diagnostic link.
const liveLogNote = "Recorded over the diagnostic link, which reads a few values several times a second. " +
	"Knock correction is the single value the tuner reports at the standard address; what it holds on this ECU is not confirmed, " +
	"and the advance multiplier and the fine learning value are not part of the recording. " +
	"For knock work, prefer a projectLAMBDA log of the same drive."

// readCodes reads the trouble code memory between two polls. It waits for
// the request on the wire for as long as Disconnect waits for a reader
// (wait); a request that has not come back by then is not waited for, and
// the answer says so.
func (l *live) readCodes(wait time.Duration) ([]ssm.Code, error) {
	l.mu.Lock()
	client, info, state, wire := l.client, l.info, l.st.State, l.wire
	l.mu.Unlock()
	if client == nil || wire == nil || state == "off" || state == "connecting" {
		return nil, errors.New("connect first")
	}
	if !wire.lockWithin(wait) {
		return nil, fmt.Errorf("The trouble codes were not read: the request before them has not come back from the ECU after %s. The tuner may have lost its connection; disconnect and connect again.", wait)
	}
	defer wire.unlock()
	return client.ReadCodes(info)
}
