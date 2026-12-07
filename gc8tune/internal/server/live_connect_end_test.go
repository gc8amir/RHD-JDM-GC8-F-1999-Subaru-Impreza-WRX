package server

import (
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// Disconnect while the first identification of a Connect is under way. The
// ECU has been asked to identify itself once and says nothing. From the
// moment Disconnect is asked for, nothing more may be written to that port.
// Before, the identification went on asking, twice more 1.2 s apart, while
// Disconnect waited for it (Codex's reader acceptance, companion issue 1,
// 2026-12-07 13:29 UTC). The same was fixed for a lost link being brought
// back in 3bc1858 (TestDisconnectStopsAnIdentificationUnderWayAtOnce).
func TestDisconnectStopsTheFirstIdentificationOfAConnectAtOnce(t *testing.T) {
	port := newSlowClosePort() // notes when it is written to
	port.mute.Store(true)      // opens, and nothing answers
	port.letGo()               // closing it comes back at once
	a := newAppWith(t, func(cfg *Config) {
		// LinkWait is left at the 5 s the program uses.
		cfg.OpenPort = func(string) (ssm.Port, error) { return port, nil }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
	if !within(5*time.Second, func() bool { return port.after(time.Time{}) > 0 }) {
		t.Fatal("set-up: the ECU was not asked to identify itself")
	}
	asked := time.Now()
	a.must("POST", "/api/live/disconnect", nil, nil)
	took := time.Since(asked)
	time.Sleep(200 * time.Millisecond)
	var st holdStatus
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "off" || st.Error != "" {
		t.Fatalf("set-up: after Disconnect the state is %q with the error %q", st.State, st.Error)
	}
	if n := port.after(asked); n != 0 {
		t.Errorf("%d request(s) to identify were written to the port after Disconnect was asked for; Disconnect came back after %s", n, took.Round(10*time.Millisecond))
	}
}

// A link that reads is ended by Disconnect in the middle of a reading: the
// request of that reading is out and nothing answers. No request may follow
// it. Here the ECU stops answering once the link is up, Disconnect is asked
// for while the next reading waits, and the port notes every write.
func TestDisconnectInTheMiddleOfAReadingSendsNothingMore(t *testing.T) {
	port := newSlowClosePort()
	port.letGo()
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) { return port, nil }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"rpm"}}, nil)
	waitForPolls(t, a, 2)
	port.mute.Store(true)
	before := port.after(time.Time{})
	if !within(5*time.Second, func() bool { return port.after(time.Time{}) > before }) {
		t.Fatal("set-up: no reading was asked for after the ECU fell silent")
	}
	asked := time.Now()
	a.must("POST", "/api/live/disconnect", nil, nil)
	took := time.Since(asked)
	time.Sleep(200 * time.Millisecond)
	if n := port.after(asked); n != 0 {
		t.Errorf("%d request(s) were written to the port after Disconnect was asked for; Disconnect came back after %s", n, took.Round(10*time.Millisecond))
	}
}

// Disconnect in the middle of a continuous read ends it with the break, the
// one thing besides "identify" and "read" that the program puts on the line
// (AGENTS.md), and sends no request after it. The port of a link that has
// been ended refuses every write; the break must still go through.
func TestDisconnectEndsAContinuousReadWithTheBreakAndNothingElse(t *testing.T) {
	ports := &streamPorts{}
	a := newStreamApp(t, ports, 30*time.Second)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "continuous": true}, nil)
	waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 })
	p := ports.opened()[0]
	breaks, frames := p.breaks.Load(), len(p.frames())
	a.must("POST", "/api/live/disconnect", nil, nil)
	var st liveStatus
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "off" || st.Error != "" {
		t.Errorf("after Disconnect: state %q, error %q; want off without an error", st.State, st.Error)
	}
	if n := p.breaks.Load() - breaks; n != 1 {
		t.Errorf("Disconnect interrupted the continuous read %d times, want once", n)
	}
	if n := len(p.frames()) - frames; n != 0 {
		t.Errorf("%d request(s) were written after Disconnect", n)
	}
}
