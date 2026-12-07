package server

import (
	"slices"
	"sync"
	"testing"

	"gc8tune/internal/ssm"
)

// startSizes records how many addresses each continuous read asks for.
type startSizes struct {
	*parkedSerialFixture
	mu    sync.Mutex
	sizes []int
}

func (p *startSizes) Write(b []byte) (int, error) {
	if len(b) > 5 && b[4] == 0xA8 && b[5] == 1 {
		p.mu.Lock()
		p.sizes = append(p.sizes, (len(b)-7)/3)
		p.mu.Unlock()
	}
	return p.parkedSerialFixture.Write(b)
}

// Before a continuous read the program makes a trial: two answers, the
// interruption, a quiet line. An answer of the trial can still arrive
// after the continuous read has started, and an answer carries nothing but
// its size. The trial therefore asks for one address more than the
// selection has (engine speed: two bytes), and the continuous read for
// the selection as it is.
func TestTheTrialAsksForOneAddressMoreThanTheContinuousRead(t *testing.T) {
	ecu := ssm.NewSimECU()
	ecu.RealTime = true
	p := &startSizes{parkedSerialFixture: &parkedSerialFixture{Port: ecu, ecu: ecu}}
	a := newAppWith(t, func(cfg *Config) {
		cfg.ContinuousPort = testCarPort
		cfg.OpenPort = func(string) (ssm.Port, error) { return p, nil }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "continuous": true}, nil)
	waitAcquisition(t, a, func(s liveStatus) bool { return s.AcquisitionMode == "continuous" && s.Polls >= 4 })
	p.mu.Lock()
	got := slices.Clone(p.sizes)
	p.mu.Unlock()
	if !slices.Equal(got, []int{3, 2}) {
		t.Errorf("the trial and the continuous read asked for %v addresses; want [3 2]: engine speed is two bytes, and the trial asks for one address more", got)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}
