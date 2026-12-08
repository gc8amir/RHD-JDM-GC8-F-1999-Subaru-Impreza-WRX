package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// failingPort is a simulated ECU behind a serial port that can stop working:
// from then on every read and every write returns an error, as a port does
// whose adapter was unplugged or whose Bluetooth connection is gone.
type failingPort struct {
	*ssm.SimECU
	closed   atomic.Int32
	tries    atomic.Int64 // writes attempted, failed ones included
	gone     atomic.Bool  // every read and write fails
	mute     atomic.Bool  // what is written goes nowhere: the port works, nothing answers
	hiccups  atomic.Int64 // this many response reads fail, then the port works again
	response atomic.Bool
}

func (p *failingPort) SetReadTimeout(d time.Duration) error {
	p.response.Store(d == 60*time.Millisecond)
	return p.SimECU.SetReadTimeout(d)
}

func (p *failingPort) Close() error {
	p.closed.Add(1)
	return p.SimECU.Close()
}

func (p *failingPort) Write(b []byte) (int, error) {
	p.tries.Add(1)
	if p.gone.Load() {
		return 0, errors.New("made-up fault: the device is not connected")
	}
	if p.mute.Load() {
		return len(b), nil
	}
	return p.SimECU.Write(b)
}

func (p *failingPort) Read(b []byte) (int, error) {
	if p.gone.Load() {
		return 0, errors.New("made-up fault: the device is not connected")
	}
	if p.response.Load() && p.hiccups.Load() > 0 {
		p.hiccups.Add(-1)
		return 0, errors.New("made-up fault: one failed read")
	}
	return p.SimECU.Read(b)
}

// failingPorts hands out failing ports and remembers them.
type failingPorts struct {
	mu    sync.Mutex
	ports []*failingPort
}

func (f *failingPorts) open(string) (ssm.Port, error) {
	p := &failingPort{SimECU: ssm.NewSimECU()}
	p.Echo = true
	f.mu.Lock()
	f.ports = append(f.ports, p)
	f.mu.Unlock()
	return p, nil
}

func (f *failingPorts) last() *failingPort {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ports[len(f.ports)-1]
}

// A serial port that stops working is not an ECU that stopped answering.
// With the ignition off the port is still there and the readings come back
// by themselves; a port that fails on every read and write is gone, and
// nothing sent to it comes back however long the program keeps trying. The
// link ends then: the port is closed, a recording that was running is saved
// (the page would otherwise show it as running on a link that reads
// nothing, and it would be lost with the program), and the status says why,
// in every window.
func TestAPortThatStopsWorkingEndsTheLinkAndKeepsTheRecording(t *testing.T) {
	ports := &failingPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	events := followStream(t, a)
	connectAndWait(t, a, "COM7")
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	drain(events)
	port := ports.last()
	port.gone.Store(true)

	var st linkStatus
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		if st.State == "off" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.State != "off" {
		t.Fatalf("8 s after the port stopped working the link is still shown as %q (%q), recording %v: it keeps trying a port that is gone", st.State, st.Error, st.Recording)
	}
	if !strings.Contains(st.Error, "serial port") || !strings.Contains(st.Error, "the device is not connected") || !strings.Contains(st.Error, "Connect again") {
		t.Errorf("the status should say that the port failed, with what the port reported, and what to do; got %q", st.Error)
	}
	// The recording that was running is saved and opened as a log.
	var out outcomeStatus
	okOut := within(5*time.Second, func() bool {
		out = outcomeStatus{}
		a.must("GET", "/api/live/status", nil, &out)
		return !out.Recording && out.LastRecording != nil
	})
	files, _ := filepath.Glob(filepath.Join(a.dir, "data", "logs", "live_*.csv"))
	if !okOut || len(files) != 1 || out.LastRecording.Saved != files[0] || out.LastRecording.Samples < 3 {
		t.Fatalf("the recording that was running when the port failed: status %+v (last recording %+v), files %v", out, out.LastRecording, files)
	}
	var state testState
	a.must("GET", "/api/state", nil, &state)
	if len(state.Logs) != 1 {
		t.Errorf("the saved recording should be open as a log: %+v", state.Logs)
	}
	// Every window is told, with the reason.
	if _, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool {
		return s.State == "off" && !s.Recording && s.LastRecording != nil && s.LastRecording.Saved != ""
	}); !ok {
		t.Errorf("no status event told the windows that the link is off and the recording saved")
	}
	// The port is closed and nothing more is sent to it.
	if !within(3*time.Second, func() bool { return port.closed.Load() == 1 }) {
		t.Errorf("the port that failed was closed %d times, want once", port.closed.Load())
	}
	before := port.tries.Load()
	time.Sleep(700 * time.Millisecond)
	if after := port.tries.Load(); after != before {
		t.Errorf("%d more requests were written to the port after the link had ended", after-before)
	}
	// The link can be used again.
	connectAndWait(t, a, "COM7")
	if ports.last() == port {
		t.Errorf("connecting again did not open the port anew")
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// One reading that fails on the port, or two in a row, does not end the
// link: the port is given up after three in a row, and a reading that
// arrives starts the count again.
func TestAFewFailedReadsDoNotEndTheLink(t *testing.T) {
	ports := &failingPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	connectAndWait(t, a, "COM7")
	port := ports.last()
	for round := 0; round < 3; round++ {
		// Fail the three response attempts for each of two readings.
		// A pre-request driver failure would end its reading immediately.
		port.hiccups.Store(6)
		if !within(5*time.Second, func() bool { return port.hiccups.Load() == 0 }) {
			t.Fatalf("round %d: the failed reads were never used up; is the link still reading?", round)
		}
		waitForPolls(t, a, 2)
		var live liveStatus
		a.must("GET", "/api/live/status", nil, &live)
		if live.Errors != 2*(round+1) {
			t.Fatalf("round %d: counted %d failed readings", round, live.Errors)
		}
	}
	var st linkStatus
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "on" || st.Error != "" || port.closed.Load() != 0 {
		t.Errorf("after three times two lost readings, each followed by good ones: state %q, error %q, port closed %d times; want the link up", st.State, st.Error, port.closed.Load())
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// An ECU that stops answering (ignition off) is waited for: the link stays
// up, says that it is still trying, keeps a running recording, and reads on
// when the answers come back. The first row after the silence says that a
// scan was missed before it, and the saved drive counts no failed reading
// after its last row.
func TestAnECUThatStopsAnsweringIsWaitedFor(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for three unanswered readings, about 12 s")
	}
	ports := &failingPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectAndWait(t, a, "COM7")
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 2)
	port := ports.last()
	port.mute.Store(true)
	st := waitLink(t, a, "the link to say that the ECU is not answering", func(s linkStatus) bool { return s.State == "silent" })
	if !strings.Contains(st.Error, "Still trying") || !strings.Contains(st.Error, "disconnect and connect again") {
		t.Errorf("the status while the ECU is not answering should say that the program keeps trying and what to do if that does not help; got %q", st.Error)
	}
	if !st.Recording || port.closed.Load() != 0 {
		t.Errorf("while the ECU is not answering: recording %v, port closed %d times; want the recording kept running and the port open", st.Recording, port.closed.Load())
	}
	port.mute.Store(false)
	st = waitLink(t, a, "the readings to come back", func(s linkStatus) bool { return s.State == "on" })
	if st.Error != "" || !st.Recording {
		t.Errorf("after the answers came back: error %q, recording %v", st.Error, st.Recording)
	}
	waitForPolls(t, a, 2)
	var res recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &res)
	if res.Log == nil || res.Saved == "" || res.Log.Samples < 4 {
		t.Fatalf("the recording that ran through the silence: %+v", res)
	}
	// The readings that failed came before rows, which say so: the end of
	// the file counts none after its last row.
	data, err := os.ReadFile(res.Saved)
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, data); end.Reason != logdata.EndStop || end.FailedAfterLastRow != 0 {
		t.Errorf("the saved drive says it ended %+v; want Stop with no reading failed after its last row", end)
	}
	rows, missed := rowsOf(t, data)
	flagged := 0
	for _, row := range rows {
		if row[missed] == "1" {
			flagged++
		}
	}
	if flagged != 1 {
		t.Errorf("%d rows say that a scan was missed before them; want the first row after the silence", flagged)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// A request that does not come back is the third way a lost connection can
// show (a write to a port whose Bluetooth link is gone can block). The loop
// that reads the values then sits inside that request: it reports nothing,
// so the status stayed "connected" with the last values, and a recording
// that was running stayed open, for as long as nobody pressed anything.
// A reading that has been out for longer than a reading can take on a port
// that works ends the link the way Disconnect does: the port is closed, the
// recording is saved, and the status says why. The saved file says that
// the link ended, with the reason the status gives.
func TestARequestThatDoesNotComeBackEndsTheLink(t *testing.T) {
	port := newStuckPort()
	next := newStuckPort()
	opened := 0
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 300 * time.Millisecond
		cfg.StuckAfter = 700 * time.Millisecond
		cfg.OpenPort = func(string) (ssm.Port, error) {
			opened++
			if opened == 1 {
				return port, nil
			}
			return next, nil
		}
	})
	defer port.release()
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	events := followStream(t, a)
	connectAndWait(t, a, "COM7")
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	drain(events)
	port.stick(t, "COM7")

	var st linkStatus
	if !within(8*time.Second, func() bool {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "off"
	}) {
		t.Fatalf("8 s after a request stopped coming back the link is still shown as %q (%q), recording %v", st.State, st.Error, st.Recording)
	}
	if !strings.Contains(st.Error, "has not come back") || !strings.Contains(st.Error, "COM7") || !strings.Contains(st.Error, "Connect again") {
		t.Errorf("the status should say that a request did not come back, on which port, and what to do; got %q", st.Error)
	}
	var out outcomeStatus
	a.must("GET", "/api/live/status", nil, &out)
	files, _ := filepath.Glob(filepath.Join(a.dir, "data", "logs", "live_*.csv"))
	if out.Recording || out.LastRecording == nil || len(files) != 1 || out.LastRecording.Saved != files[0] || out.LastRecording.Samples < 3 {
		t.Fatalf("the recording that was running: status %+v (last recording %+v), files %v", out, out.LastRecording, files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, data); end.Reason != logdata.EndLink || end.Detail != st.Error {
		t.Errorf("the saved drive says it ended %+v; want the link ended, with the status's reason %q", end, st.Error)
	}
	// One event tells the windows that the link is off, with the reason.
	if _, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool { return s.State == "off" && s.Error != "" }); !ok {
		t.Errorf("no status event told the windows that the link has ended and why")
	}
	if !within(3*time.Second, func() bool { return port.closed.Load() == 1 }) {
		t.Errorf("the port whose request did not come back was closed %d times, want once", port.closed.Load())
	}
	// The link can be used again while the old request is still out, and
	// the old request changes nothing when it does come back.
	connectAndWait(t, a, "COM8")
	port.release()
	time.Sleep(300 * time.Millisecond)
	st = linkStatus{}
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "on" || st.Port != "COM8" || st.Error != "" {
		t.Errorf("after the old request came back: %+v; want the new link untouched", st)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}
