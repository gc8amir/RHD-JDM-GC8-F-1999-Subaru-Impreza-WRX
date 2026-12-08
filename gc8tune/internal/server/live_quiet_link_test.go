package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// A Bluetooth link can drop without its port reporting an error: what is
// written goes nowhere and nothing comes back, as with the ignition off.
// With "Reconnect by itself" such a link was waited for until Disconnect,
// on a port that may never deliver again (line 19f). A reading that fails
// once no reading has come back from the ECU for QuietFor now has the link
// taken as lost, as one whose port failed: its port is closed and the link
// is brought back, into the same recording, with a gap where it was away.
// Until then it is an ECU that does not answer: the status says so and
// when the link will be brought back, and the port stays open. The time
// counts from the last reading that came back, not from Connect: the link
// here has been up for longer than QuietFor before it goes quiet.
func TestAQuietLinkIsBroughtBackByItselfWithReconnect(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for four unanswered readings, about 16 s")
	}
	ports := &bluetoothPorts{}
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = 30 * time.Second
		cfg.QuietFor = 14 * time.Second
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	time.Sleep(5 * time.Second)
	waitForPolls(t, a, 2)

	first := ports.last()
	// The tuner cannot be reached again until the test says so, so that
	// the link is seen being brought back.
	ports.down.Store(true)
	muted := time.Now()
	first.mute.Store(true)

	st := waitHold(t, a, 30*time.Second, "the link to say that the ECU is not answering", func(s holdStatus) bool {
		return s.State == "silent" || s.State == "reconnecting" || s.State == "off"
	})
	t.Logf("silent after %.1f s", time.Since(muted).Seconds())
	if st.State != "silent" {
		t.Fatalf("%.1f s after the ECU stopped answering the link is %q (%s); want an ECU that does not answer, waited for until no reading has come back for 14 s", time.Since(muted).Seconds(), st.State, st.Error)
	}
	if !strings.Contains(st.Error, "The ECU stopped answering") || !strings.Contains(st.Error, "Once no reading has come back for 14 s, the port is closed and the link is brought back by itself.") {
		t.Errorf("the status while the ECU is not answering should say when the link is brought back; got %q", st.Error)
	}
	if !st.Recording || first.closed.Load() != 0 || ports.opens.Load() != 1 {
		t.Errorf("while the ECU is not answering: recording %v, port closed %d times, ports opened %d; want the recording running and the one port open", st.Recording, first.closed.Load(), ports.opens.Load())
	}

	st = waitHold(t, a, 20*time.Second, "the link taken as lost", func(s holdStatus) bool { return s.State != "silent" })
	t.Logf("lost after %.1f s: %s", time.Since(muted).Seconds(), st.Error)
	if since := time.Since(muted); st.State != "reconnecting" || since < 13*time.Second {
		t.Fatalf("%.1f s after the ECU stopped answering the link is %q (%s); want it taken as lost and brought back once 14 s have passed without an answer", since.Seconds(), st.State, st.Error)
	}
	for _, part := range []string{
		"The link to the tuner was lost: no reading came back from the ECU on COM7 for ",
		" in a row failed; the ignition may be off, or the Bluetooth connection dropped without the port reporting an error. Reconnecting by itself.",
	} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status of the link taken as lost should say why; %q is not in %q", part, st.Error)
		}
	}
	if !st.Recording || st.Port != "COM7" || st.Retry == nil {
		t.Errorf("status while the link is brought back: %+v", st)
	}
	if !within(3*time.Second, func() bool { return first.closed.Load() == 1 }) {
		t.Errorf("the port that went quiet was closed %d times, want once", first.closed.Load())
	}
	waitHold(t, a, 5*time.Second, "an attempt made", func(s holdStatus) bool { return s.Retry != nil && s.Retry.Tries >= 1 })

	ports.down.Store(false)
	back := waitHold(t, a, 10*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" })
	if back.Restored != 1 || !back.Recording || ports.opens.Load() < 2 {
		t.Fatalf("status once the link is back: %+v, ports opened %d", back, ports.opens.Load())
	}
	waitForPolls(t, a, 3)
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}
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
			if d := lg.Time[i] - lg.Time[i-1]; d < 13 {
				t.Errorf("gap at row %d after only %.2f s", i, d)
			}
		}
	}
	if gaps != 1 {
		t.Errorf("the saved recording has %d gap(s), want 1", gaps)
	}
	notes := logWarnings(a, filepath.Base(stopped.Saved))
	if !hasNote(notes, "lost 1 time(s) during this recording and came back by itself") {
		t.Errorf("notes of the saved recording: %q", notes)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// A quiet link that is taken as lost is shown as lost at once, as a link
// whose port failed is, and the time shown then is the limit for all that
// follows, the closing of the port that went quiet included. Here the
// driver does not come back from closing that port: the status says that
// the link is lost and being brought back while the port is still being
// closed, and once the time shown has passed, the link is given up and the
// recording saved, without waiting for the driver.
func TestAQuietLinkIsShownLostWhileItsPortIsStillBeingClosed(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for a reading that gets no answer, about 4 s")
	}
	first := newSlowClosePort()
	defer first.letGo()
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 2 * time.Second
		cfg.LinkWait = 40 * time.Millisecond
		cfg.QuietFor = 100 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return first, nil
			}
			return ssm.NewSimECU(), nil
		}
	})
	recordOnCOM7(t, a)
	first.mute.Store(true)
	select {
	case <-first.closing:
	case <-time.After(40 * time.Second):
		t.Fatal("the port that went quiet was never closed")
	}
	st, limit := shownLimit(t, a)
	// A reading that gets no answer takes longer than the 0.1 s set here,
	// so the first one that fails ends the wait.
	if !st.Recording || !strings.Contains(st.Error, "no reading came back from the ECU on COM7 for ") || !strings.Contains(st.Error, " 1 in a row failed;") {
		t.Errorf("status of the quiet link while its port is being closed: recording %v, %q; want it lost at the first failed reading, with the recording running", st.Recording, st.Error)
	}
	time.Sleep(time.Until(limit.Add(350 * time.Millisecond)))
	var late holdStatus
	a.must("GET", "/api/live/status", nil, &late)
	if late.State != "off" || late.Recording || late.LastRecording == nil || late.LastRecording.Saved == "" {
		t.Errorf("%s after the time shown, with the port that went quiet still being closed: state %q, recording %v, last recording %+v; want the link given up and the recording saved",
			time.Since(limit).Round(time.Millisecond), late.State, late.Recording, late.LastRecording)
	}
	for _, part := range []string{"no reading came back from the ECU on COM7", "did not come back on COM7 within", "had not been closed yet", "Connect again"} {
		if !strings.Contains(late.Error, part) {
			t.Errorf("the status does not say %q: %q", part, late.Error)
		}
	}
	first.letGo()
	if !within(2*time.Second, func() bool { return first.closed.Load() >= 1 }) {
		t.Fatal("the port that went quiet never came back from being closed")
	}
	time.Sleep(300 * time.Millisecond)
	if n := opens.Load(); n != 1 {
		t.Errorf("the port was opened %d more time(s) after the link was given up", n-1)
	}
}

// With nothing set, a link with "Reconnect by itself" waits 10 s without an
// answer, as the user guide says; a time set in Config stands instead.
func TestAQuietLinkIsWaitedForTenSecondsUnlessSetOtherwise(t *testing.T) {
	if got := (&Server{}).quietFor(); got != 10*time.Second {
		t.Errorf("default quiet time %v, want 10 s", got)
	}
	if got := (&Server{cfg: Config{QuietFor: 3 * time.Second}}).quietFor(); got != 3*time.Second {
		t.Errorf("quiet time set to 3 s gives %v", got)
	}
}

// quietOnFirstReading is a simulated ECU that identifies itself and then
// answers no reading: from the first request to read on, what is written
// goes nowhere, as on a link that dropped right after Connect.
type quietOnFirstReading struct {
	*failingPort
}

func (p quietOnFirstReading) Write(b []byte) (int, error) {
	if len(b) > 4 && b[4] == 0xA8 { // a request to read addresses
		p.mute.Store(true)
	}
	return p.failingPort.Write(b)
}

// While no reading has come back on a link yet, the time without a reading
// counts from when the link came up: a link on which the ECU identifies
// itself and then answers no reading is waited for as long as one that
// went quiet later, and is not taken as lost at the first reading that
// fails.
func TestAQuietLinkIsWaitedForFromWhenItCameUp(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for two unanswered readings, about 8 s")
	}
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor = 30 * time.Second
		cfg.LinkWait = 40 * time.Millisecond
		cfg.QuietFor = 6 * time.Second
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond}
		cfg.OpenPort = func(string) (ssm.Port, error) {
			if opens.Add(1) > 1 {
				// Windows ends its messages with a full stop.
				return nil, errors.New("made-up fault: The semaphore timeout period has expired.")
			}
			p := &failingPort{SimECU: ssm.NewSimECU()}
			p.Echo = true
			return quietOnFirstReading{p}, nil
		}
	})
	asked := time.Now()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"rpm"}, "reconnect": true}, nil)
	st := waitHold(t, a, 30*time.Second, "the link taken as lost", func(s holdStatus) bool { return s.State == "reconnecting" || s.State == "off" })
	since := time.Since(asked)
	t.Logf("lost %.1f s after Connect: %s", since.Seconds(), st.Error)
	if st.State != "reconnecting" || since < 6*time.Second {
		t.Errorf("%.1f s after Connect, with no reading back on the link yet, it is %q (%s); want it taken as lost once 6 s have passed since it came up, not before", since.Seconds(), st.State, st.Error)
	}
	if !strings.Contains(st.Error, "no reading came back from the ECU on COM7 for ") || !strings.Contains(st.Error, " 2 in a row failed;") {
		t.Errorf("the status of the link taken as lost should say that no reading came back, and that the second reading in a row failed; got %q", st.Error)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}
