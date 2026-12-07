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

// bluetoothPorts stands for the tuner's outgoing Bluetooth port. Every
// opening gives a fresh simulated ECU behind a port that can fail (the
// Bluetooth link is gone); opening itself can be made to fail, as it does
// while the tuner is out of reach or without power.
type bluetoothPorts struct {
	failingPorts
	down  atomic.Bool  // opening fails
	opens atomic.Int64 // attempts to open
	romID atomic.Value // [5]byte: the firmware id of ECUs opened from now on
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
// what it holds.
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
	// The status goes to off first; the recording is saved right after.
	st = waitHold(t, a, 5*time.Second, "the recording saved", func(s holdStatus) bool { return !s.Recording && s.LastRecording != nil })
	if st.LastRecording.Saved == "" || st.LastRecording.Samples < 3 {
		t.Fatalf("the recording that was running: %+v", st.LastRecording)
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
