package server

import (
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// swappedPort is a simulated ECU that, once swap is set, identifies itself
// with another ROM id from its next read request on, and hands over an
// answer nobody asked for ahead of its answer to that request. After such
// an answer the reader asks the ECU to identify itself before it reads
// again.
type swappedPort struct {
	*ssm.SimECU
	swap   atomic.Bool
	closed atomic.Int32
	writes atomic.Int64
	// stray is set while the simulated ECU answers a request, with its
	// lock held, and handed over by the reads after it: both on the
	// goroutine that reads the ECU.
	stray []byte
}

func newSwappedPort() *swappedPort {
	p := &swappedPort{SimECU: ssm.NewSimECU()}
	p.Echo = true
	p.Refresh = func(map[uint32]byte) {
		if p.swap.CompareAndSwap(true, false) {
			p.ROMID[0] ^= 1
			f := []byte{0x80, 0xF0, 0x10, 8, 0xE8, 9, 9, 9, 9, 9, 9, 9}
			var sum byte
			for _, b := range f {
				sum += b
			}
			p.stray = append(f, sum)
		}
	}
	return p
}

func (p *swappedPort) Write(b []byte) (int, error) {
	p.writes.Add(1)
	return p.SimECU.Write(b)
}

func (p *swappedPort) Read(b []byte) (int, error) {
	if len(p.stray) > 0 {
		n := copy(b, p.stray)
		p.stray = p.stray[n:]
		return n, nil
	}
	return p.SimECU.Read(b)
}

func (p *swappedPort) Close() error {
	p.closed.Add(1)
	return p.SimECU.Close()
}

// In the middle of the session the ECU identifies itself with another ROM
// id: what its memory holds follows another layout, and the values the
// link reads would be read from the wrong places. Nothing more is asked on
// that connection, and the link ends with the reason: the status names both
// ROM ids and says to connect again, the port is closed, and the recording
// that was running is saved with what was read before.
func TestAnotherECUInTheMiddleOfTheSessionEndsTheLink(t *testing.T) {
	var opened atomic.Pointer[swappedPort]
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) {
			p := newSwappedPort()
			opened.Store(p)
			return p, nil
		}
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectAndWait(t, a, "COM7")
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	port := opened.Load()
	port.swap.Store(true)

	var st linkStatus
	if !within(10*time.Second, func() bool {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "off"
	}) {
		t.Fatalf("10 s after the ECU identified itself as another one the link is still %q (%q): it goes on reading an ECU whose memory follows another layout", st.State, st.Error)
	}
	for _, part := range []string{"1704680405", "1604680405", "Connect again"} {
		if !strings.Contains(st.Error, part) {
			t.Errorf("the status should name both ROM ids and say what to do; %q is missing from %q", part, st.Error)
		}
	}
	var out outcomeStatus
	okOut := within(5*time.Second, func() bool {
		out = outcomeStatus{}
		a.must("GET", "/api/live/status", nil, &out)
		return !out.Recording && out.LastRecording != nil
	})
	files, _ := filepath.Glob(filepath.Join(a.dir, "data", "logs", "live_*.csv"))
	if !okOut || len(files) != 1 || out.LastRecording.Saved != files[0] || out.LastRecording.Samples < 3 {
		t.Fatalf("the recording that was running: status %+v (last recording %+v), files %v; want it saved with what was read before", out, out.LastRecording, files)
	}
	if !within(3*time.Second, func() bool { return port.closed.Load() == 1 }) {
		t.Errorf("the port was closed %d times, want once", port.closed.Load())
	}
	before := port.writes.Load()
	time.Sleep(500 * time.Millisecond)
	if after := port.writes.Load(); after != before {
		t.Errorf("%d more requests were written after the link had ended", after-before)
	}
}
