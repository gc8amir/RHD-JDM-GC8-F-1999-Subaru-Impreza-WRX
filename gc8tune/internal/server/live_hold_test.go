package server

import (
	"encoding/csv"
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

// bluetoothPorts stands for the tuner's outgoing Bluetooth port. Every
// opening gives a fresh simulated ECU behind a port that can fail (the
// Bluetooth link is gone); opening itself can be made to fail, as it does
// while the tuner is out of reach or without power.
type bluetoothPorts struct {
	failingPorts
	down  atomic.Bool  // opening fails
	opens atomic.Int64 // attempts to open
	romID atomic.Value // [5]byte: the firmware id of ECUs opened from now on
	caps  atomic.Value // []byte: what ECUs opened from now on offer
}

func (b *bluetoothPorts) open(name string) (ssm.Port, error) {
	b.opens.Add(1)
	if b.down.Load() {
		// Windows ends its messages with a full stop.
		return nil, errors.New("made-up fault: The semaphore timeout period has expired.")
	}
	p, err := b.failingPorts.open(name)
	if id, ok := b.romID.Load().([5]byte); ok && err == nil {
		p.(*failingPort).ROMID = id
	}
	if caps, ok := b.caps.Load().([]byte); ok && err == nil {
		p.(*failingPort).Caps = caps
	}
	return p, err
}

// loseLink makes the port of the link fail and keeps the tuner out of reach.
func (b *bluetoothPorts) loseLink() {
	b.down.Store(true)
	b.last().gone.Store(true)
}

type holdStatus struct {
	State     string `json:"state"`
	Port      string `json:"port"`
	Error     string `json:"error"`
	Polls     int    `json:"polls"`
	Recording bool   `json:"recording"`
	Reconnect bool   `json:"reconnect"`
	Restored  int    `json:"restored"`
	Retry     *struct {
		Tries  int    `json:"tries"`
		NextAt int64  `json:"nextAt"`
		NoMore bool   `json:"noMore"`
		Since  int64  `json:"since"`
		Until  int64  `json:"until"`
		Last   string `json:"last"`
	} `json:"retry"`
	Params []struct {
		ID string `json:"id"`
	} `json:"params"`
	LastRecording *struct {
		Name    string `json:"name"`
		Samples int    `json:"samples"`
		Saved   string `json:"saved"`
	} `json:"lastRecording"`
}

func waitHold(t *testing.T, a *app, d time.Duration, what string, ok func(holdStatus) bool) holdStatus {
	t.Helper()
	var st holdStatus
	if !within(d, func() bool {
		st = holdStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		return ok(st)
	}) {
		t.Fatalf("waiting %s for %s: %+v (retry %+v)", d, what, st, st.Retry)
	}
	return st
}

func newHoldApp(t *testing.T, ports *bluetoothPorts, holdFor time.Duration) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = holdFor
	})
}

// logWarnings returns the notes of the log opened under that name.
func logWarnings(a *app, name string) []string {
	a.sv.mu.Lock()
	defer a.sv.mu.Unlock()
	for _, e := range a.sv.s.logs {
		if e.Name == name && e.Log != nil {
			return append([]string(nil), e.Log.Warnings...)
		}
	}
	return nil
}

func hasNote(notes []string, part string) bool {
	for _, n := range notes {
		if strings.Contains(n, part) {
			return true
		}
	}
	return false
}

// The Bluetooth link to the tuner drops while a drive is being recorded.
// With "Reconnect by itself" the link is not ended: it says that it is
// reconnecting, keeps trying the same port, and once the tuner is back it
// reads the same values again, into the same recording. The stretch without
// readings is a gap in the saved log, which says when and for how long the
// link was lost.
func TestALostLinkComesBackByItselfAndTheRecordingGoesOn(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	before := waitHold(t, a, 5*time.Second, "the link", func(s holdStatus) bool { return s.State == "on" })
	if !before.Reconnect || before.Restored != 0 {
		t.Fatalf("status before the link was lost: %+v", before)
	}
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	first := ports.last()
	ports.loseLink()

	st := waitHold(t, a, 5*time.Second, "reconnecting, with an attempt made", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1
	})
	if !st.Recording || st.Port != "COM7" || !strings.Contains(st.Error, "Reconnecting by itself") || !strings.Contains(st.Error, "the device is not connected") {
		t.Errorf("status while reconnecting: %+v", st)
	}
	if !strings.Contains(st.Retry.Last, "could not be opened") || strings.Contains(st.Retry.Last, "..") || st.Retry.Until <= st.Retry.Since {
		t.Errorf("retry status: %+v", st.Retry)
	}
	if !within(3*time.Second, func() bool { return first.closed.Load() == 1 }) {
		t.Errorf("the port that failed was closed %d times, want once", first.closed.Load())
	}
	time.Sleep(400 * time.Millisecond) // a stretch without readings
	ports.down.Store(false)

	back := waitHold(t, a, 5*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" })
	if back.Restored != 1 || !back.Recording || len(back.Params) != len(before.Params) {
		t.Fatalf("status once the link is back: %+v (before: %d values)", back, len(before.Params))
	}
	for i := range back.Params {
		if back.Params[i].ID != before.Params[i].ID {
			t.Fatalf("values read once the link is back: %+v, before: %+v", back.Params, before.Params)
		}
	}
	waitForPolls(t, a, 3)
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}

	// The file marks the stretch as a gap, so that it stays one whenever
	// the log is opened again; nothing is bridged across it.
	data, err := os.ReadFile(stopped.Saved)
	if err != nil {
		t.Fatal(err)
	}
	lg, err := logdata.ParseCSV(filepath.Base(stopped.Saved), data, logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	gaps := 0
	for i := 1; i < lg.Len(); i++ {
		if lg.Gap[i] {
			gaps++
			if d := lg.Time[i] - lg.Time[i-1]; d < 0.4 {
				t.Errorf("gap at row %d after only %.2f s", i, d)
			}
		}
	}
	if gaps != 1 {
		t.Errorf("the saved recording has %d gap(s), want 1", gaps)
	}
	if !strings.Contains(string(data), logdata.GapColumn) {
		t.Errorf("the saved recording does not mark where the link was lost (no %q column)", logdata.GapColumn)
	}
	notes := logWarnings(a, filepath.Base(stopped.Saved))
	if !hasNote(notes, "lost 1 time(s) during this recording and came back by itself") || !hasNote(notes, "has a gap at each") {
		t.Errorf("notes of the saved recording: %q", notes)
	}
}

// A tuner that does not come back within the hold is given up: the link
// ends with the reason, and the recording that was running is saved with
// what it holds. Its file says that the lost link was given up, with the
// reason the status gives.
func TestALostLinkIsGivenUpAfterAWhile(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 700*time.Millisecond)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.loseLink()

	waitHold(t, a, 5*time.Second, "reconnecting", func(s holdStatus) bool { return s.State == "reconnecting" })
	st := waitHold(t, a, 6*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	if !strings.Contains(st.Error, "did not come back on COM7") || !strings.Contains(st.Error, "Connect again") {
		t.Errorf("the status should say that the link was given up, and what to do: %q", st.Error)
	}
	givenUp := st.Error
	// The status goes to off first; the recording is saved right after.
	st = waitHold(t, a, 5*time.Second, "the recording saved", func(s holdStatus) bool { return !s.Recording && s.LastRecording != nil })
	if st.LastRecording.Saved == "" || st.LastRecording.Samples < 3 {
		t.Fatalf("the recording that was running: %+v", st.LastRecording)
	}
	data, err := os.ReadFile(st.LastRecording.Saved)
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, data); end.Reason != logdata.EndGivenUp || end.Detail != givenUp || end.Fault != "" {
		t.Errorf("the saved drive says it ended %+v; want given up, with the status's reason %q", end, givenUp)
	}
	notes := logWarnings(a, filepath.Base(st.LastRecording.Saved))
	if !hasNote(notes, "ended while the link was lost") {
		t.Errorf("notes of the saved recording: %q", notes)
	}
	opens := ports.opens.Load()
	time.Sleep(400 * time.Millisecond)
	if n := ports.opens.Load(); n != opens {
		t.Errorf("the port was opened %d more times after the link was given up", n-opens)
	}
}

// What comes back on the port must be the same ECU: another firmware id is
// not read into the same recording.
func TestALostLinkComesBackOnlyToTheSameECU(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.romID.Store([5]byte{0x16, 0x04, 0x68, 0x04, 0x99})
	ports.loseLink()
	waitHold(t, a, 5*time.Second, "reconnecting", func(s holdStatus) bool { return s.State == "reconnecting" })
	ports.down.Store(false)

	st := waitHold(t, a, 5*time.Second, "the link ended", func(s holdStatus) bool { return s.State == "off" })
	if !strings.Contains(st.Error, "1604680499") || !strings.Contains(st.Error, "1604680405") {
		t.Errorf("the status should name both firmware ids: %q", st.Error)
	}
	st = waitHold(t, a, 5*time.Second, "the recording saved", func(s holdStatus) bool { return !s.Recording && s.LastRecording != nil })
	if st.LastRecording.Saved == "" {
		t.Fatalf("the recording that was running was not saved: %+v", st.LastRecording)
	}
}

// Disconnect while the link is being brought back stops the trying at once.
func TestDisconnectWhileReconnectingStopsTrying(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 2)
	ports.loseLink()
	waitHold(t, a, 5*time.Second, "an attempt", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1
	})
	a.must("POST", "/api/live/disconnect", nil, nil)
	st := holdStatus{}
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "off" || st.Recording || st.LastRecording == nil || st.LastRecording.Saved == "" {
		t.Fatalf("after Disconnect: %+v (last recording %+v)", st, st.LastRecording)
	}
	opens := ports.opens.Load()
	ports.down.Store(false)
	time.Sleep(500 * time.Millisecond)
	if n := ports.opens.Load(); n != opens {
		t.Errorf("the port was opened %d more times after Disconnect", n-opens)
	}
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "off" {
		t.Errorf("the link came back after Disconnect: %+v", st)
	}
}

// A request that does not come back (a write to a Bluetooth port whose
// link is gone can block) is a lost link too: with "Reconnect by itself"
// the link is brought back rather than ended.
func TestARequestThatDoesNotComeBackIsReconnected(t *testing.T) {
	stuck := newStuckPort()
	defer stuck.release()
	var opened atomic.Int64
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 300 * time.Millisecond
		cfg.StuckAfter = 700 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond}
		cfg.HoldFor = 20 * time.Second
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opened.Add(1) == 1 {
				return stuck, nil
			}
			p := &failingPort{SimECU: ssm.NewSimECU()}
			p.Echo = true
			return p, nil
		}
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	stuck.stick(t, "COM7")

	st := waitHold(t, a, 8*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if !st.Recording {
		t.Errorf("the recording should go on once the link is back: %+v", st)
	}
	if opened.Load() != 2 {
		t.Errorf("the port was opened %d times, want 2", opened.Load())
	}
}

// A recording can be stopped while the link is being brought back: it is
// saved with what it holds, its notes say that it ended while the link was
// lost, and the trying goes on.
func TestARecordingCanBeStoppedWhileReconnecting(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.loseLink()
	waitHold(t, a, 5*time.Second, "reconnecting", func(s holdStatus) bool { return s.State == "reconnecting" })
	if code, msg := a.errorOf("POST", "/api/live/record", map[string]any{"on": true}); code != 422 {
		t.Errorf("a second recording while reconnecting: %d %q", code, msg)
	}
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}
	if notes := logWarnings(a, filepath.Base(stopped.Saved)); !hasNote(notes, "ended while the link was lost") {
		t.Errorf("notes: %q", notes)
	}
	st := holdStatus{}
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "reconnecting" || st.Recording {
		t.Errorf("after Stop: %+v", st)
	}
	ports.down.Store(false)
	back := waitHold(t, a, 5*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" })
	if back.Recording || back.Restored != 1 {
		t.Errorf("once back: %+v", back)
	}
}

// A lost link is given up when its hold runs out, also while the attempt to
// bring it back is still opening its port: the recording is saved then, and
// a port that opens later is not taken. (Codex's reproduction from its
// review of the reconnect code, companion repository 9d32698.)
func TestIndependentRetryDeadlineFinalizesTheRecording(t *testing.T) {
	var ports failingPorts
	var n atomic.Int32
	opened := make(chan struct{})
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		cfg.HoldFor = 250 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if n.Add(1) == 2 {
				close(opened)
				<-gate
			}
			return ports.open(name)
		}
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.last().gone.Store(true)
	select {
	case <-opened:
	case <-time.After(3 * time.Second):
		t.Fatal("no reopen attempted")
	}
	const grace = 500 * time.Millisecond
	time.Sleep(250*time.Millisecond + grace)
	var expired holdStatus
	a.must("GET", "/api/live/status", nil, &expired)
	t.Logf("hold=250ms; still >500ms past deadline: state=%s recording=%v saved=%v", expired.State, expired.Recording, expired.LastRecording != nil)
	release()
	after := waitHold(t, a, 2*time.Second, "old attempt returned", func(s holdStatus) bool { return s.State == "on" || s.State == "off" && s.LastRecording != nil })
	t.Logf("after late-open release: state=%s recording=%v restored=%d saved=%v", after.State, after.Recording, after.Restored, after.LastRecording != nil)
	if expired.State != "off" || expired.Recording || expired.LastRecording == nil || expired.LastRecording.Saved == "" {
		t.Error("recording was not finalized within the bounded reconnect window")
	}
	if after.State != "off" || after.Restored != 0 {
		t.Error("connection accepted after the deadline")
	}
}

// blockedOpen stands for a Bluetooth port that Windows does not come back
// from opening: the second opening waits until the test lets it go.
type blockedOpen struct {
	failingPorts
	n       atomic.Int32
	began   chan struct{}
	gate    chan struct{}
	release func()
}

func newBlockedOpen() *blockedOpen {
	b := &blockedOpen{began: make(chan struct{}), gate: make(chan struct{})}
	b.release = sync.OnceFunc(func() { close(b.gate) })
	return b
}

func (b *blockedOpen) open(name string) (ssm.Port, error) {
	if b.n.Add(1) == 2 {
		close(b.began)
		<-b.gate
	}
	return b.failingPorts.open(name)
}

func (b *blockedOpen) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.ports)
}

// The port of an attempt that was given up opens after all, while a new
// link is already up on the same port name. The late port is closed again
// and nothing is sent to it, and the new link goes on reading.
func TestAPortThatOpensAfterTheLinkWasGivenUpIsClosedUnused(t *testing.T) {
	ports := newBlockedOpen()
	defer ports.release()
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		cfg.HoldFor = 250 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = ports.open
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	ports.last().gone.Store(true)
	select {
	case <-ports.began:
	case <-time.After(3 * time.Second):
		t.Fatal("no attempt to open the port again")
	}
	st := waitHold(t, a, 2*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	for _, part := range []string{"did not come back on COM7 within", "was still opening the port", "nothing is sent to it", "Connect again"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status does not say %q: %q", part, st.Error)
		}
	}

	connectAndWait(t, a, "COM7")
	if n := ports.count(); n != 2 {
		t.Fatalf("%d ports opened so far, want the first link's and the new link's", n)
	}
	ports.release()
	if !within(2*time.Second, func() bool { return ports.count() == 3 }) {
		t.Fatal("the opening that was let go never came back")
	}
	late := ports.last()
	if !within(2*time.Second, func() bool { return late.closed.Load() > 0 }) {
		t.Fatal("the port that opened late was not closed")
	}
	time.Sleep(150 * time.Millisecond)
	if n := late.tries.Load(); n != 0 {
		t.Errorf("%d request(s) were sent to the port that opened after the link was given up", n)
	}
	var now holdStatus
	a.must("GET", "/api/live/status", nil, &now)
	polls := now.Polls
	if now.State != "on" || now.Restored != 0 {
		t.Fatalf("the new link after the late opening: %+v", now)
	}
	if !within(3*time.Second, func() bool {
		a.must("GET", "/api/live/status", nil, &now)
		return now.State == "on" && now.Polls > polls
	}) {
		t.Errorf("the new link stopped reading after the late opening: %+v", now)
	}
}

// No attempt to bring the link back begins once the hold has run out. When
// the wait before the next attempt would end later than that, the status
// says that no further attempt begins, and none does.
func TestNoAttemptBeginsOnceTheHoldHasRunOut(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.LinkWait = 100 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 10 * time.Second}
		cfg.HoldFor = 600 * time.Millisecond
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	before := ports.opens.Load()
	ports.loseLink()
	st := waitHold(t, a, 3*time.Second, "the wait that outlasts the hold", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.NoMore
	})
	if st.Retry.NextAt != 0 || st.Retry.Tries != 1 {
		t.Errorf("the status of that wait names a next attempt, or not the one made: %+v", st.Retry)
	}
	st = waitHold(t, a, 3*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	if !strings.Contains(st.Error, "1 attempt(s)") || strings.Contains(st.Error, "When the time ran out") {
		t.Errorf("the status should name the one attempt made, and no attempt under way: %q", st.Error)
	}
	time.Sleep(200 * time.Millisecond)
	if n := ports.opens.Load() - before; n != 1 {
		t.Errorf("the port was opened %d times while the link was held, want the one attempt that fitted", n)
	}
}

// An attempt that has its port open and is waiting for the ECU when the
// hold runs out is not waited for either: the link is given up then, the
// recording is saved, and the port is closed.
func TestALinkIsGivenUpWhileAnAttemptWaitsForTheECU(t *testing.T) {
	var ports failingPorts
	var n atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		cfg.HoldFor = 400 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			p, err := ports.open(name)
			if n.Add(1) >= 2 {
				p.(*failingPort).mute.Store(true) // opens, and nothing answers
			}
			return p, err
		}
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.last().gone.Store(true)
	// Asking a port that says nothing takes the link about ten seconds;
	// the hold is over long before.
	st := waitHold(t, a, 2500*time.Millisecond, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	for _, part := range []string{"had opened the port and was waiting for the ECU to identify itself", "the port is closed", "Connect again"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status does not say %q: %q", part, st.Error)
		}
	}
	st = waitHold(t, a, 2*time.Second, "the recording saved", func(s holdStatus) bool { return !s.Recording && s.LastRecording != nil })
	if st.LastRecording.Saved == "" {
		t.Errorf("the recording that was running: %+v", st.LastRecording)
	}
	silent := ports.last()
	if !within(2*time.Second, func() bool { return silent.closed.Load() > 0 }) {
		t.Error("the port of the attempt that was given up was not closed")
	}
}

// midReadingPort is a simulated ECU whose port fails in the middle of a
// reading: from its failFrom-th read request on, nothing can be written to
// it or read from it.
type midReadingPort struct {
	*ssm.SimECU
	reads    atomic.Int64
	failFrom atomic.Int64
	gone     atomic.Bool
}

func (p *midReadingPort) Write(b []byte) (int, error) {
	if len(b) > 4 && b[0] == 0x80 && b[4] == 0xA8 {
		if n, from := p.reads.Add(1), p.failFrom.Load(); from > 0 && n >= from {
			p.gone.Store(true)
		}
	}
	if p.gone.Load() {
		return 0, errors.New("made-up fault: the device is not connected")
	}
	return p.SimECU.Write(b)
}

func (p *midReadingPort) Read(b []byte) (int, error) {
	if p.gone.Load() {
		return 0, errors.New("made-up fault: the device is not connected")
	}
	return p.SimECU.Read(b)
}

// The link drops in the middle of a reading that takes two requests: the
// first has been answered, the second can no longer be sent. Nothing of
// that reading reaches the recording. The link comes back to the same ECU
// and reads the same values in the same order; the saved file marks the
// gap, and every row of it is a whole reading from one of the two
// connections, never part of one and part of the other. (The test Codex
// asked for before reconnecting and the reading of every advertised value
// are used together; companion repository, 9d32698.)
func TestALinkLostInTheMiddleOfAReadingLeavesNoPartOfItInTheRecording(t *testing.T) {
	// Every byte the first connection reads is 0x40, every byte the second
	// reads 0x90, so that a row says which connection each value is from.
	fill := func(e *ssm.SimECU, v byte) {
		for _, p := range ssm.Params {
			for b := 0; b < p.Size; b++ {
				e.Mem[p.Addr+uint32(b)] = v
			}
		}
	}
	var opened atomic.Int32
	first := &midReadingPort{SimECU: ssm.NewSimECU()}
	fill(first.SimECU, 0x40)
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond}
		cfg.HoldFor = 20 * time.Second
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opened.Add(1) == 1 {
				return first, nil
			}
			e := ssm.NewSimECU()
			fill(e, 0x90)
			return e, nil
		}
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "profile": "all-supported", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	var plan struct {
		RequestsPerPoll int `json:"requestsPerPoll"`
	}
	a.must("GET", "/api/live/status", nil, &plan)
	if plan.RequestsPerPoll != 2 {
		t.Fatalf("a reading of every advertised value takes %d request(s); the test is written for 2", plan.RequestsPerPoll)
	}
	before := waitHold(t, a, 5*time.Second, "the link", func(s holdStatus) bool { return s.State == "on" })
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	// Read requests come in pairs. The port fails when the second request
	// of a reading is written, at least one whole request from now.
	at := first.reads.Load() + 2
	at += at % 2
	first.failFrom.Store(at)

	back := waitHold(t, a, 10*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if !back.Recording || len(back.Params) != len(before.Params) {
		t.Fatalf("status once the link is back: recording %v, %d values (before: %d)", back.Recording, len(back.Params), len(before.Params))
	}
	for i := range back.Params {
		if back.Params[i].ID != before.Params[i].ID {
			t.Fatalf("value %d read once the link is back is %s, before it was %s", i, back.Params[i].ID, before.Params[i].ID)
		}
	}
	if n := first.reads.Load(); n < at || n%2 != 0 && n == at-1 {
		t.Fatalf("the first port saw %d read requests; it was to fail at request %d", n, at)
	}
	waitForPolls(t, a, 3)
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}
	f, err := os.Open(stopped.Saved)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rd := csv.NewReader(f)
	rd.Comment = '#'
	rows, err := rd.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) < 7 {
		t.Fatalf("the file holds %d rows from its heading on", len(rows))
	}
	head, rows := rows[0], rows[1:]
	if head[0] != "Time (s)" {
		t.Fatalf("unexpected time heading %q", head[0])
	}
	if len(head) != len(before.Params)+3 || head[len(head)-2] != logdata.MissedScanColumn || head[len(head)-1] != logdata.GapColumn {
		t.Fatalf("the file has %d columns ending in %q; want the time, %d values and %q", len(head), head[len(head)-1], len(before.Params), logdata.GapColumn)
	}
	for i, r := range rows {
		if len(r) != len(head) {
			t.Fatalf("row %d has %d fields, the heading %d: part of a reading", i, len(r), len(head))
		}
	}
	values := func(r []string) string { return strings.Join(r[1:len(r)-2], ",") }
	old, fresh := values(rows[0]), values(rows[len(rows)-1])
	if old == fresh {
		t.Fatal("the two connections read the same values; the test cannot tell them apart")
	}
	gapAt := -1
	for i, r := range rows {
		if r[len(r)-1] == "1" {
			if gapAt >= 0 {
				t.Fatalf("the file marks a gap at rows %d and %d, want one", gapAt, i)
			}
			gapAt = i
		}
	}
	if gapAt < 3 {
		t.Fatalf("the gap is marked at row %d; at least 3 readings were recorded before the link was lost", gapAt)
	}
	for i, r := range rows {
		want, which := old, "the first connection"
		if i >= gapAt {
			want, which = fresh, "the second connection"
		}
		if got := values(r); got != want {
			t.Fatalf("row %d (gap at row %d) is not a whole reading from %s:\n got  %s\n want %s", i, gapAt, which, got, want)
		}
	}
}

// What follows is about the time the status shows when a link is lost
// (Retry.Until): it is the limit for everything done to bring the link back.

// closeGate holds the return of a port's Close back until the test lets it
// go: a driver that does not come back from closing a port whose Bluetooth
// link is gone.
type closeGate struct {
	closing chan struct{} // closed when Close is called for the first time
	gate    chan struct{}
	once    sync.Once
	letGo   func() // lets Close come back; may be called more than once
}

func newCloseGate() *closeGate {
	g := &closeGate{closing: make(chan struct{}), gate: make(chan struct{})}
	g.letGo = sync.OnceFunc(func() { close(g.gate) })
	return g
}

// hold is what Close does first: it waits until the test lets it go.
func (g *closeGate) hold() {
	g.once.Do(func() { close(g.closing) })
	<-g.gate
}

// awaitClosing waits until the port is being closed.
func (g *closeGate) awaitClosing(t *testing.T) {
	t.Helper()
	select {
	case <-g.closing:
	case <-time.After(5 * time.Second):
		t.Fatal("set-up: the port that failed was never closed")
	}
}

// writeTimes notes when each write to a port was attempted.
type writeTimes struct {
	mu sync.Mutex
	at []time.Time
}

func (w *writeTimes) note() {
	w.mu.Lock()
	w.at = append(w.at, time.Now())
	w.mu.Unlock()
}

// after counts the writes attempted later than t.
func (w *writeTimes) after(t time.Time) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, at := range w.at {
		if at.After(t) {
			n++
		}
	}
	return n
}

// slowClosePort is a simulated ECU behind a port that can stop working, whose
// Close the test holds back, and which notes when it was written to.
type slowClosePort struct {
	*failingPort
	*closeGate
	writeTimes
}

func newSlowClosePort() *slowClosePort {
	p := &slowClosePort{failingPort: &failingPort{SimECU: ssm.NewSimECU()}, closeGate: newCloseGate()}
	p.Echo = true
	return p
}

func (p *slowClosePort) Close() error {
	p.hold()
	return p.failingPort.Close()
}

func (p *slowClosePort) Write(b []byte) (int, error) {
	p.note()
	return p.failingPort.Write(b)
}

// recordOnCOM7 connects to COM7 with "Reconnect by itself", reads the engine
// speed and starts a recording.
func recordOnCOM7(t *testing.T, a *app) {
	t.Helper()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"rpm"}, "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
}

// shownLimit waits until the status shows the link as lost and being brought
// back. It returns that status, and the time it shows for when trying stops.
func shownLimit(t *testing.T, a *app) (holdStatus, time.Time) {
	t.Helper()
	st := waitHold(t, a, 5*time.Second, "the link shown as lost", func(s holdStatus) bool { return s.State == "reconnecting" && s.Retry != nil })
	return st, time.UnixMilli(st.Retry.Until)
}

// The time shown when the link is lost is the limit for all that follows,
// the closing of the port that failed included. Here the driver does not
// come back from closing that port. The link must not stay "reconnecting"
// with its recording open for as long as that takes: when the time shown
// has passed, the link is given up and the recording is saved, and when the
// driver lets go at last, nothing is brought back. (The reproduction comes
// from the review of commit 037da41.)
func TestALostLinkIsGivenUpAtTheTimeShownWhileItsPortIsStillBeingClosed(t *testing.T) {
	first := newSlowClosePort()
	defer first.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 250 * time.Millisecond
		cfg.LinkWait = 40 * time.Millisecond
		cfg.StuckAfter = 15 * time.Second
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return ssm.NewSimECU(), nil
		}
	})
	recordOnCOM7(t, a)
	first.gone.Store(true)
	first.awaitClosing(t)
	_, limit := shownLimit(t, a)
	time.Sleep(time.Until(limit.Add(350 * time.Millisecond)))
	var late holdStatus
	a.must("GET", "/api/live/status", nil, &late)
	if late.State != "off" || late.Recording || late.LastRecording == nil || late.LastRecording.Saved == "" {
		t.Errorf("%s after the time shown, with the port that failed still being closed: state %q, recording %v, last recording %+v; want the link given up and the recording saved",
			time.Since(limit).Round(time.Millisecond), late.State, late.Recording, late.LastRecording)
	}
	for _, part := range []string{"did not come back on COM7 within", "had not been closed yet", "Connect again"} {
		if !strings.Contains(late.Error, part) {
			t.Errorf("the status does not say %q: %q", part, late.Error)
		}
	}

	first.letGo()
	if !within(2*time.Second, func() bool { return first.closed.Load() == 1 }) {
		t.Fatal("the port that failed never came back from being closed")
	}
	time.Sleep(300 * time.Millisecond) // longer than an attempt takes to begin and to bring the link back
	var after holdStatus
	a.must("GET", "/api/live/status", nil, &after)
	if after.State != "off" || after.Restored != 0 || after.Recording {
		t.Errorf("after the driver let go of the port: state %q, restored %d, recording %v; want the link to stay given up", after.State, after.Restored, after.Recording)
	}
	if n := opens.Load(); n != 1 {
		t.Errorf("the port was opened %d more time(s) after the link was given up", n-1)
	}
}

// The same wait is inside the time shown when the link was lost to a request
// that did not come back: the reader stuck in that request is waited for
// (LinkWait) before its port is closed on the side. When the time shown
// passes during that wait, the link is given up then, and no attempt to
// open the port begins when the wait is over.
func TestALostLinkIsGivenUpAtTheTimeShownWhileItsStuckRequestIsWaitedFor(t *testing.T) {
	stuck := newStuckPort()
	defer stuck.release()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 300 * time.Millisecond
		cfg.LinkWait = 1200 * time.Millisecond
		cfg.StuckAfter = 500 * time.Millisecond
		cfg.RetryDelays = []time.Duration{20 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return stuck, nil
			}
			p := &failingPort{SimECU: ssm.NewSimECU()}
			p.Echo = true
			return p, nil
		}
	})
	recordOnCOM7(t, a)
	stuck.stick(t, "COM7")
	_, limit := shownLimit(t, a)
	time.Sleep(time.Until(limit.Add(350 * time.Millisecond)))
	var late holdStatus
	a.must("GET", "/api/live/status", nil, &late)
	if late.State != "off" || late.Recording || late.LastRecording == nil || late.LastRecording.Saved == "" {
		t.Errorf("%s after the time shown, with the stuck request still waited for: state %q, recording %v, last recording %+v; want the link given up and the recording saved",
			time.Since(limit).Round(time.Millisecond), late.State, late.Recording, late.LastRecording)
	}
	if !strings.Contains(late.Error, "had not been closed yet") {
		t.Errorf("the status does not say that the port had not been closed yet: %q", late.Error)
	}
	// The wait for the stuck request ends 1.2 s after the link was lost.
	time.Sleep(time.Until(limit.Add(1300 * time.Millisecond)))
	var after holdStatus
	a.must("GET", "/api/live/status", nil, &after)
	if after.State != "off" || after.Restored != 0 || after.Recording {
		t.Errorf("after the wait for the stuck request: state %q, restored %d, recording %v; want the link to stay given up", after.State, after.Restored, after.Recording)
	}
	if n := opens.Load(); n != 1 {
		t.Errorf("the port was opened %d more time(s) after the link was given up", n-1)
	}
}

// lateAnswerPort is a simulated ECU (without echo) whose first answer is
// held back, after it has arrived, until the test lets it go.
type lateAnswerPort struct {
	*failingPort
	writeTimes
	answered chan struct{} // closed when the first answer has arrived
	gate     chan struct{}
	once     sync.Once
}

func (p *lateAnswerPort) Write(b []byte) (int, error) {
	p.note()
	return p.failingPort.Write(b)
}

func (p *lateAnswerPort) Read(b []byte) (int, error) {
	n, err := p.failingPort.Read(b)
	if n > 0 {
		p.once.Do(func() {
			close(p.answered)
			<-p.gate
		})
	}
	return n, err
}

// Whether the link is taken back is decided at the moment it would become
// the link that is up, with the state of the link locked, and not earlier.
// Here the ECU has identified itself in time, but the state of the link
// cannot be changed until the time shown has passed: the loop that would
// take the link back and the one that gives it up both wait. Whichever
// goes first, the link is given up, the recording is saved, the port is
// closed and nothing more is sent to it. (The reproduction comes from the
// review of commit 037da41.)
func TestALinkIsNotTakenBackOnceTheTimeShownHasPassed(t *testing.T) {
	first := &failingPort{SimECU: ssm.NewSimECU()}
	again := &lateAnswerPort{failingPort: &failingPort{SimECU: ssm.NewSimECU()}, answered: make(chan struct{}), gate: make(chan struct{})}
	letGo := sync.OnceFunc(func() { close(again.gate) })
	defer letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 600 * time.Millisecond
		cfg.LinkWait = 50 * time.Millisecond
		cfg.RetryDelays = []time.Duration{25 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return again, nil
		}
	})
	recordOnCOM7(t, a)
	first.gone.Store(true)
	select {
	case <-again.answered:
	case <-time.After(5 * time.Second):
		t.Fatal("set-up: the ECU was not asked to identify itself again")
	}
	_, limit := shownLimit(t, a)
	if !time.Now().Before(limit) {
		t.Fatalf("set-up: the ECU answered only after the time shown")
	}
	a.sv.live.mu.Lock()
	letGo()
	time.Sleep(time.Until(limit.Add(150 * time.Millisecond)))
	a.sv.live.mu.Unlock()

	st := waitHold(t, a, 3*time.Second, "the link taken back or given up", func(s holdStatus) bool {
		return s.State == "on" || s.State == "off" && s.LastRecording != nil
	})
	if st.State != "off" || st.Restored != 0 || st.Recording || st.LastRecording.Saved == "" {
		t.Errorf("%s after the time shown: state %q, restored %d, recording %v, last recording %+v; want the link given up and the recording saved",
			time.Since(limit).Round(time.Millisecond), st.State, st.Restored, st.Recording, st.LastRecording)
	}
	for _, part := range []string{"did not come back on COM7 within", "the ECU answered it, but not in time", "nothing more is sent to it", "Connect again"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status does not say %q: %q", part, st.Error)
		}
	}
	if !within(2*time.Second, func() bool { return again.closed.Load() > 0 }) {
		t.Error("the port of the attempt that came too late was not closed")
	}
	time.Sleep(200 * time.Millisecond)
	if n := again.after(limit.Add(time.Millisecond)); n != 0 {
		t.Errorf("%d request(s) were written to the port after the time shown", n)
	}
	if n := opens.Load(); n != 2 {
		t.Errorf("the port was opened %d times, want the first link's and the one attempt", n)
	}
}

// An attempt looks at the clock when it has its port, with the state of the
// link locked: a port it finds open only after the time shown is closed
// again and nothing is sent to it, also when the link has not been given
// up yet at that moment. Here the operating system comes back from opening
// the port in time, but the state of the link cannot be looked at until
// the time shown has passed, so that the attempt gets to its port before
// the link is given up.
func TestAnAttemptDoesNotUseAPortItFindsOpenOnlyAfterTheTimeShown(t *testing.T) {
	ports := newBlockedOpen()
	defer ports.release()
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		cfg.HoldFor = 500 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = ports.open
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	ports.last().gone.Store(true)
	select {
	case <-ports.began:
	case <-time.After(5 * time.Second):
		t.Fatal("set-up: no attempt to open the port again")
	}
	_, limit := shownLimit(t, a)
	if !time.Now().Before(limit) {
		t.Fatalf("set-up: the attempt began only after the time shown")
	}
	a.sv.live.mu.Lock()
	ports.release()
	time.Sleep(time.Until(limit.Add(100 * time.Millisecond)))
	a.sv.live.mu.Unlock()

	st := waitHold(t, a, 3*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	for _, part := range []string{"did not come back on COM7 within", "was still opening the port", "nothing is sent to it", "Connect again"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status does not say %q: %q", part, st.Error)
		}
	}
	if !within(2*time.Second, func() bool { return ports.count() == 2 }) {
		t.Fatal("the opening that was let go never came back")
	}
	late := ports.last()
	if !within(2*time.Second, func() bool { return late.closed.Load() > 0 }) {
		t.Error("the port the attempt found open after the time shown was not closed")
	}
	time.Sleep(150 * time.Millisecond)
	if n := late.tries.Load(); n != 0 {
		t.Errorf("%d request(s) were sent to the port the attempt found open after the time shown", n)
	}
}

// An identification that gets no answer is asked again, up to twice, 1.2 s
// apart. Once the time shown has passed, those requests do not go out any
// more, also when closing the port of the attempt does not come back.
func TestNothingIsWrittenToThePortOfAnAttemptAfterTheTimeShown(t *testing.T) {
	var ports failingPorts
	again := newSlowClosePort()
	again.mute.Store(true) // opens, and nothing answers
	defer again.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		// The line is checked for 0.3 s of quiet before the ECU is asked
		// to identify itself (ssm.Client.Init): that request goes out
		// before the time shown, the next one after it.
		cfg.HoldFor = time.Second
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return ports.open(name)
			}
			return again, nil
		}
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	ports.last().gone.Store(true)
	_, limit := shownLimit(t, a)
	waitHold(t, a, 3*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	if n := again.after(time.Time{}) - again.after(limit); n == 0 {
		t.Fatal("set-up: the ECU was not asked to identify itself before the time shown")
	}
	// The second request of that identification would go out about 0.5 s
	// after the time shown, the third 1.2 s later.
	if within(1700*time.Millisecond, func() bool { return again.after(limit.Add(time.Millisecond)) > 0 }) {
		t.Errorf("%d request(s) were written to the port of the attempt after the time shown", again.after(limit.Add(time.Millisecond)))
	}
}

// The time shown does not move while the link is being brought back: it is
// the one fixed when the link was lost, however long closing the port that
// failed takes.
func TestTheTimeAtWhichTryingStopsDoesNotMoveOnceTheLinkIsLost(t *testing.T) {
	first := newSlowClosePort()
	defer first.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 10 * time.Second
		cfg.LinkWait = 40 * time.Millisecond
		cfg.RetryDelays = []time.Duration{20 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return nil, errors.New("made-up fault: the tuner is out of reach")
		}
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	first.gone.Store(true)
	first.awaitClosing(t)
	lost, _ := shownLimit(t, a)
	time.Sleep(200 * time.Millisecond) // closing the port takes this long
	first.letGo()
	tried := waitHold(t, a, 5*time.Second, "an attempt to open the port again", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1
	})
	if tried.Retry.Until != lost.Retry.Until || tried.Retry.Since != lost.Retry.Since {
		t.Errorf("when the link was lost the status showed it lost at %d and trying to stop at %d; once the port that failed was closed it shows %d and %d (the limit moved by %d ms)",
			lost.Retry.Since, lost.Retry.Until, tried.Retry.Since, tried.Retry.Until, tried.Retry.Until-lost.Retry.Until)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// Closing the port that failed can take so long that the link is found
// stuck as well. That does not start the time anew, and the status goes on
// giving the reason the link was lost for: the attempts begin, and they
// stop at the time first shown.
func TestALinkFoundStuckWhileItsPortIsBeingClosedKeepsTheTimeShown(t *testing.T) {
	first := newSlowClosePort()
	defer first.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 10 * time.Second
		cfg.LinkWait = 40 * time.Millisecond
		cfg.StuckAfter = 600 * time.Millisecond
		cfg.RetryDelays = []time.Duration{20 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return nil, errors.New("made-up fault: the tuner is out of reach")
		}
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	first.gone.Store(true)
	first.awaitClosing(t)
	lost, _ := shownLimit(t, a)
	// The port is still being closed when the attempts begin.
	tried := waitHold(t, a, 5*time.Second, "an attempt to open the port again", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1
	})
	if tried.Retry.Until != lost.Retry.Until || tried.Retry.Since != lost.Retry.Since {
		t.Errorf("when the link was lost the status showed it lost at %d and trying to stop at %d; after the link was found stuck it shows %d and %d (the limit moved by %d ms)",
			lost.Retry.Since, lost.Retry.Until, tried.Retry.Since, tried.Retry.Until, tried.Retry.Until-lost.Retry.Until)
	}
	if !strings.Contains(tried.Error, "stopped working") || strings.Contains(tried.Error, "had not come back for") {
		t.Errorf("the status no longer gives the reason the link was lost for: %q", tried.Error)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// The status says what the attempt was doing when the time ran out. An
// attempt before it had opened the port and failed; the one under way was
// still opening its port. The status must not say that this one had opened
// the port and was waiting for the ECU.
func TestTheStatusOfALinkGivenUpNamesWhatTheLastAttemptWasDoing(t *testing.T) {
	gate := make(chan struct{})
	letGo := sync.OnceFunc(func() { close(gate) })
	defer letGo()
	var ports failingPorts
	var opens atomic.Int32
	began := make(chan struct{})
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		cfg.HoldFor = 500 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			switch opens.Add(1) {
			case 1:
				return ports.open(name)
			case 2:
				// Opens, and fails as soon as it is written to.
				p, err := ports.open(name)
				p.(*failingPort).gone.Store(true)
				return p, err
			default:
				close(began)
				<-gate
				return ports.open(name)
			}
		}
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	ports.last().gone.Store(true)
	select {
	case <-began:
	case <-time.After(5 * time.Second):
		t.Fatal("set-up: no second attempt to open the port")
	}
	st := waitHold(t, a, 3*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
	for _, part := range []string{"1 attempt(s)", "was still opening the port", "nothing is sent to it"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status does not say %q: %q", part, st.Error)
		}
	}
	if strings.Contains(st.Error, "was waiting for the ECU") {
		t.Errorf("the status says that the attempt under way had opened the port; it was the attempt before that had: %q", st.Error)
	}
}

// "Disconnect (stop trying)" ends the trying at once, also while the port
// that failed is still being closed: the recording is saved, the status is
// off without a reason, and it stays that way when the time shown passes
// and when the driver lets go of the port.
func TestDisconnectStopsTryingWhileThePortThatFailedIsStillBeingClosed(t *testing.T) {
	first := newSlowClosePort()
	defer first.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 600 * time.Millisecond
		cfg.LinkWait = 40 * time.Millisecond
		cfg.StuckAfter = 15 * time.Second
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return ssm.NewSimECU(), nil
		}
	})
	recordOnCOM7(t, a)
	first.gone.Store(true)
	first.awaitClosing(t)
	_, limit := shownLimit(t, a)
	began := time.Now()
	a.must("POST", "/api/live/disconnect", nil, nil)
	if took := time.Since(began); took > time.Second {
		t.Errorf("Disconnect took %s with the port that failed still being closed", took.Round(time.Millisecond))
	}
	var off holdStatus
	a.must("GET", "/api/live/status", nil, &off)
	if off.State != "off" || off.Error != "" || off.Recording || off.LastRecording == nil || off.LastRecording.Saved == "" {
		t.Fatalf("after Disconnect: state %q, error %q, recording %v, last recording %+v", off.State, off.Error, off.Recording, off.LastRecording)
	}
	time.Sleep(time.Until(limit.Add(250 * time.Millisecond)))
	var later holdStatus
	a.must("GET", "/api/live/status", nil, &later)
	if later.State != "off" || later.Error != "" || later.LastRecording == nil || later.LastRecording.Saved != off.LastRecording.Saved {
		t.Errorf("when the time shown passed after Disconnect: state %q, error %q, last recording %+v; want the status as Disconnect left it", later.State, later.Error, later.LastRecording)
	}
	first.letGo()
	if !within(2*time.Second, func() bool { return first.closed.Load() == 1 }) {
		t.Fatal("the port that failed never came back from being closed")
	}
	time.Sleep(300 * time.Millisecond)
	a.must("GET", "/api/live/status", nil, &later)
	if later.State != "off" || later.Error != "" || opens.Load() != 1 {
		t.Errorf("after the driver let go of the port: state %q, error %q, the port opened %d time(s); want nothing tried after Disconnect", later.State, later.Error, opens.Load())
	}
}

// A link that came back is no longer being brought back: nothing happens to
// it when the time that was shown while it was away passes.
func TestALinkThatCameBackStaysUpWhenTheTimeShownPasses(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 1500*time.Millisecond)
	recordOnCOM7(t, a)
	ports.loseLink()
	_, limit := shownLimit(t, a)
	ports.down.Store(false)
	waitHold(t, a, 5*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if !time.Now().Before(limit) {
		t.Fatal("set-up: the link came back only after the time shown")
	}
	time.Sleep(time.Until(limit.Add(300 * time.Millisecond)))
	var st holdStatus
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "on" || st.Restored != 1 || !st.Recording || st.Error != "" {
		t.Fatalf("when the time shown passed with the link back: state %q, restored %d, recording %v, %q", st.State, st.Restored, st.Recording, st.Error)
	}
	waitForPolls(t, a, 2)
}

// A link that ended while it was being brought back, because another ECU
// answered, keeps that reason when the time that was shown passes.
func TestALinkEndedOverAnotherECUKeepsItsReasonWhenTheTimeShownPasses(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 1500*time.Millisecond)
	recordOnCOM7(t, a)
	ports.romID.Store([5]byte{0x16, 0x04, 0x68, 0x04, 0x99})
	ports.loseLink()
	_, limit := shownLimit(t, a)
	ports.down.Store(false)
	ended := waitHold(t, a, 5*time.Second, "the link ended and the recording saved", func(s holdStatus) bool {
		return s.State == "off" && !s.Recording && s.LastRecording != nil
	})
	if !strings.Contains(ended.Error, "1604680499") || !time.Now().Before(limit) {
		t.Fatalf("set-up: the link did not end over the other ECU before the time shown: %q", ended.Error)
	}
	time.Sleep(time.Until(limit.Add(300 * time.Millisecond)))
	var st holdStatus
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "off" || st.Error != ended.Error || st.LastRecording == nil || st.LastRecording.Saved != ended.LastRecording.Saved {
		t.Errorf("when the time shown passed: state %q, %q, last recording %+v; want the status as the other ECU left it: %q", st.State, st.Error, st.LastRecording, ended.Error)
	}
}

// An attempt whose turn has come begins only before the time shown. Here
// the wait before the attempt ends in time, but the state of the link
// cannot be looked at until the time shown has passed: the loop that would
// begin the attempt and the one that gives the link up both wait. When
// they go on, the link is given up and the port is not opened again.
//
// The clock that gives the link up at the time shown goes off then, and
// takes its turn between the two looks the loop of the attempt has at the
// state of the link (the end of the wait, the beginning of the attempt).
// The second case stops that clock: what keeps the attempt from beginning
// is then the attempt's own look at the time, as when the clock goes off
// late.
func TestNoAttemptBeginsAfterTheTimeShownWhenItsTurnComesLate(t *testing.T) {
	for _, clock := range []bool{true, false} {
		name := "the clock gives the link up"
		if !clock {
			name = "the clock has not gone off"
		}
		t.Run(name, func(t *testing.T) {
			var ports failingPorts
			var opens atomic.Int32
			a := newAppWith(t, func(cfg *Config) {
				cfg.LinkWait = 40 * time.Millisecond
				cfg.HoldFor = 700 * time.Millisecond
				cfg.RetryDelays = []time.Duration{300 * time.Millisecond}
				cfg.OpenPort = func(name string) (ssm.Port, error) {
					opens.Add(1)
					return ports.open(name)
				}
			})
			a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
			waitForPolls(t, a, 2)
			ports.last().gone.Store(true)
			waiting := waitHold(t, a, 5*time.Second, "the wait before the first attempt", func(s holdStatus) bool {
				return s.State == "reconnecting" && s.Retry != nil && s.Retry.NextAt != 0
			})
			turn, limit := time.UnixMilli(waiting.Retry.NextAt), time.UnixMilli(waiting.Retry.Until)
			a.sv.live.mu.Lock()
			inTime := time.Now().Before(turn) && turn.Before(limit)
			if !clock {
				if h := a.sv.live.hold; h == nil || !h.timer.Stop() {
					a.sv.live.mu.Unlock()
					t.Fatal("set-up: the clock of the lost link had gone off already, or there was none")
				}
			}
			time.Sleep(time.Until(limit.Add(100 * time.Millisecond)))
			a.sv.live.mu.Unlock()
			if !inTime {
				t.Fatalf("set-up: the turn of the attempt (%s) had come before the state of the link was locked, or was not before the time shown (%s)", turn.Format("15:04:05.000"), limit.Format("15:04:05.000"))
			}

			st := waitHold(t, a, 3*time.Second, "the link given up", func(s holdStatus) bool { return s.State == "off" })
			if !strings.Contains(st.Error, "did not come back on COM7 within") || strings.Contains(st.Error, "attempt") {
				t.Errorf("the status should say that the link did not come back, and name no attempt: %q", st.Error)
			}
			time.Sleep(300 * time.Millisecond) // longer than an attempt takes to open the port
			if n := opens.Load(); n != 1 {
				t.Errorf("the port was opened %d more time(s) after the time shown", n-1)
			}
		})
	}
}
