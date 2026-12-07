package server

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// Expose an ordinary serial driver's BREAK API, independently of the mock
// ECU's own StreamPort methods. This exercises the named-port opt-in.
type parkedSerialFixture struct {
	ssm.Port
	ecu         *ssm.SimECU
	mu          sync.Mutex
	events      []string
	refuseBreak bool
}

func (p *parkedSerialFixture) Write(b []byte) (int, error) {
	if len(b) > 5 && b[4] == 0xA8 {
		event := "one request"
		if b[5] == 1 {
			event = "start stream"
		}
		p.mu.Lock()
		p.events = append(p.events, event)
		p.mu.Unlock()
	}
	return p.Port.Write(b)
}
func (p *parkedSerialFixture) Break(d time.Duration) error {
	p.mu.Lock()
	p.events = append(p.events, "interrupt")
	p.mu.Unlock()
	if d <= 0 || p.refuseBreak {
		return errors.New("adapter rejected BREAK")
	}
	return p.ecu.InterruptStream()
}
func (p *parkedSerialFixture) observed() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.events)
}

func waitAcquisition(t *testing.T, a *app, check func(liveStatus) bool) liveStatus {
	t.Helper()
	var st liveStatus
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st = liveStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		if check(st) {
			return st
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out: %+v", st)
	return st
}

func TestContinuousConnectionQualificationAndCodes(t *testing.T) {
	ecu := ssm.NewSimECU()
	ecu.RealTime = true
	p := &parkedSerialFixture{Port: ecu, ecu: ecu}
	a := newAppWith(t, func(cfg *Config) {
		cfg.ContinuousPort = testCarPort
		cfg.OpenPort = func(string) (ssm.Port, error) { return p, nil }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true, "recordOnConnect": true}, nil)
	st := waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 })
	if !st.Recording || st.RecSamples < 4 || st.LastPollMS < 0 || !slices.Equal(p.observed(), []string{"start stream", "interrupt", "start stream"}) {
		t.Fatalf("qualification: %+v events=%v", st, p.observed())
	}
	a.must("GET", "/api/live/codes", nil, nil)
	st = waitAcquisition(t, a, func(s liveStatus) bool {
		return s.AcquisitionMode == "polling" && strings.Contains(s.AcquisitionNote, "trouble-code")
	})
	got := p.observed()
	if len(got) < 5 || !slices.Equal(got[:5], []string{"start stream", "interrupt", "start stream", "interrupt", "one request"}) {
		t.Fatalf("DTC issued without an interruption: %v", got)
	}
	var off liveStatus
	a.must("POST", "/api/live/disconnect", nil, &off)
	if !st.Recording || off.LastRecording == nil || off.LastRecording.Saved == "" {
		t.Fatal("recording was lost at the mode transition")
	}
}

func TestContinuousInterruptionFailureRetiresNamedPort(t *testing.T) {
	ecu := ssm.NewSimECU()
	ecu.RealTime = true
	p := &parkedSerialFixture{Port: ecu, ecu: ecu, refuseBreak: true}
	a := newAppWith(t, func(cfg *Config) {
		cfg.ContinuousPort = testCarPort
		cfg.OpenPort = func(string) (ssm.Port, error) { return p, nil }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true, "recordOnConnect": true}, nil)
	st := waitAcquisition(t, a, func(s liveStatus) bool {
		return s.State == "off" && strings.Contains(s.Error, "retired") && s.LastRecording != nil
	})
	if st.LastRecording.Saved == "" || st.LastRecording.Samples != 2 {
		t.Fatalf("retirement did not save the two received frames: %+v", st)
	}
	if code, _ := a.errorOf("GET", "/api/live/codes", nil); code == 200 {
		t.Fatal("retired link still accepted DTC")
	}
	if got := p.observed(); !slices.Equal(got, []string{"start stream", "interrupt"}) {
		t.Fatalf("request escaped after unsuccessful stop: %v", got)
	}
}

func TestContinuousModeRequiresExactPortAndSingleRequest(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cfg     string
		all     bool
		enabled bool
		why     string
	}{
		{"ordinary port", "OTHER", false, true, "no configured"},
		{"large profile", testCarPort, true, true, "more than one"},
		{"explicit opt-in", testCarPort, false, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ecu := ssm.NewSimECU()
			ecu.RealTime = true
			p := &parkedSerialFixture{Port: ecu, ecu: ecu}
			a := newAppWith(t, func(cfg *Config) {
				cfg.ContinuousPort = tc.cfg
				cfg.OpenPort = func(string) (ssm.Port, error) { return p, nil }
			})
			req := map[string]any{"port": testCarPort, "continuous": tc.enabled}
			if tc.all {
				req["profile"] = allSupportedProfile
			} else {
				req["params"] = []string{"rpm"}
			}
			a.must("POST", "/api/live/connect", req, nil)
			st := waitAcquisition(t, a, func(s liveStatus) bool { return s.Polls >= 2 })
			if st.AcquisitionMode != "polling" || !strings.Contains(st.AcquisitionNote, tc.why) || slices.Contains(p.observed(), "start stream") {
				t.Fatalf("%+v events=%v", st, p.observed())
			}
		})
	}
}

func TestManualRecorderPreservesCoalescedReceiptBoundaries(t *testing.T) {
	start := time.Now()
	rec := recording{start: start, sim: true, params: ssm.Params[:1], cols: make([][]float64, 1)}
	rec.addScan(start.Add(-time.Millisecond), []float64{777})
	for _, v := range []float64{900, 950} {
		rec.addScan(start, []float64{v})
	}
	rec.addScan(start.Add(250*time.Millisecond), []float64{1000})
	if !slices.Equal(rec.t, []float64{0, 0, 0.25}) || !slices.Equal(rec.cols[0], []float64{900, 950, 1000}) {
		t.Fatalf("sample receipts: %v, values: %v", rec.t, rec.cols[0])
	}
}

func TestStreamCadenceIncludesFramesThatArrivedTogether(t *testing.T) {
	var c streamCadence
	start := time.Now()
	for _, d := range []time.Duration{0, 0, 250 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond, 500 * time.Millisecond, 750 * time.Millisecond, 750 * time.Millisecond} {
		if _, ready := c.observe(start.Add(d)); ready {
			t.Fatal("window published prematurely")
		}
	}
	hz, ready := c.observe(start.Add(time.Second))
	if !ready || hz != 8 {
		t.Fatalf("got %v Hz, ready %v; eight frame intervals in one second", hz, ready)
	}
}
