package server

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// timeoutRefusingPort is the simulated ECU behind a serial driver that, once
// refuse is set, refuses the read timeout the program sets before it reads
// an answer, as SetCommTimeouts can on Windows. A refused setting leaves the
// one before it in place.
type timeoutRefusingPort struct {
	*ssm.SimECU
	refuse atomic.Bool
}

func (p *timeoutRefusingPort) SetReadTimeout(d time.Duration) error {
	if p.refuse.Load() && d == 60*time.Millisecond {
		return errors.New("made-up driver fault: SetCommTimeouts was not accepted")
	}
	return p.SimECU.SetReadTimeout(d)
}

// A port whose driver refuses the read timeout of every reading fails like a
// port that cannot be read: after three readings in a row the link ends, and
// the status says what failed, in the driver's words. Before, the readings
// went on with the timeout set before, Live counted no error, and a reading
// without an answer was put down to a silent ECU (Codex, companion issue
// 14).
func TestAReadTimeoutTheDriverRefusesEndsTheLinkInTheDriversWords(t *testing.T) {
	port := &timeoutRefusingPort{SimECU: ssm.NewSimECU()}
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) { return port, nil }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"rpm"}}, nil)
	waitForPolls(t, a, 2)
	port.refuse.Store(true)
	var st liveStatus
	if !within(10*time.Second, func() bool {
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "off"
	}) {
		t.Fatalf("with the read timeout of every reading refused, the link did not end: state %q, %d error(s), %q", st.State, st.Errors, st.Error)
	}
	for _, part := range []string{"setting its read timeout failed on 3 readings in a row", "SetCommTimeouts was not accepted"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status does not say %q: %q", part, st.Error)
		}
	}
}
