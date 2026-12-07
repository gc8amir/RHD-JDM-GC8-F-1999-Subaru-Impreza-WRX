package ssm

import (
	"errors"
	"testing"
	"time"
)

// brokenPort is a simulated ECU behind a port whose reads or writes fail.
type brokenPort struct {
	*SimECU
	failWrite, failRead bool
}

var errMadeUp = errors.New("made-up fault: the device is not connected")

func (p *brokenPort) Write(b []byte) (int, error) {
	if p.failWrite {
		return 0, errMadeUp
	}
	return p.SimECU.Write(b)
}

func (p *brokenPort) Read(b []byte) (int, error) {
	if p.failRead {
		return 0, errMadeUp
	}
	return p.SimECU.Read(b)
}

// A port that cannot be written to or read from is told apart from an ECU
// that does not answer: the caller waits for the one and gives up the other.
func TestAFailingPortIsNotASilentECU(t *testing.T) {
	for _, tc := range []struct {
		name string
		port *brokenPort
		op   string
	}{
		{"a write that fails", &brokenPort{SimECU: NewSimECU(), failWrite: true}, "write"},
		{"a read that fails", &brokenPort{SimECU: NewSimECU(), failRead: true}, "read"},
	} {
		c := NewClient(tc.port)
		c.Timeout = 100 * time.Millisecond
		_, err := c.Init()
		var pe *PortError
		if !errors.As(err, &pe) {
			t.Errorf("%s: got %v, want a PortError", tc.name, err)
			continue
		}
		if pe.Op != tc.op || !errors.Is(err, errMadeUp) || errors.Is(err, ErrNoAnswer) {
			t.Errorf("%s: got %+v (%v); want the operation %q, what the port reported, and not \"no answer\"", tc.name, pe, err, tc.op)
		}
		if want := "ssm: " + tc.op + ": " + errMadeUp.Error(); err.Error() != want {
			t.Errorf("%s: the message reads %q, want %q", tc.name, err.Error(), want)
		}
	}
	// An ECU that says nothing on a port that works.
	quiet := NewSimECU()
	quiet.Mute = true
	c := NewClient(quiet)
	c.Timeout = 100 * time.Millisecond
	_, err := c.Init()
	var pe *PortError
	if !errors.Is(err, ErrNoAnswer) || errors.As(err, &pe) {
		t.Errorf("an ECU that does not answer: got %v, want \"no answer\" and no PortError", err)
	}
}

// MaxPoll is what the live link measures a reading against before it takes
// the port to be stuck, so it must not be shorter than the slowest reading
// on a port that works: an ECU that says nothing, with every request tried
// as often as allowed. A reading of more addresses than fit one request
// takes more requests, and is allowed more time.
func TestMaxPollCoversAnECUThatSaysNothing(t *testing.T) {
	quiet := NewSimECU()
	quiet.Mute = true
	quiet.Echo = true
	c := NewClient(quiet)
	c.Timeout = 150 * time.Millisecond
	var few, all []Param
	for _, p := range Params {
		if p.Core {
			few = append(few, p)
		}
		all = append(all, p)
	}
	for _, ps := range [][]Param{few, all} {
		pl, err := NewPlan(ps)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err = c.Poll(pl)
		took := time.Since(start)
		if !errors.Is(err, ErrNoAnswer) {
			t.Fatalf("%d values, ECU silent: %v", len(ps), err)
		}
		if most := c.MaxPoll(pl); took > most {
			t.Errorf("a reading of %d values (%d addresses) took %v on a silent ECU; MaxPoll says %v at most", len(ps), len(pl.addrs), took, most)
		}
	}
	one, _ := NewPlan(few)
	var many []Param
	for i := range 2*maxPerFrame + 1 {
		many = append(many, Param{Addr: uint32(i), Size: 1})
	}
	big, err := NewPlan(many)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := c.MaxPoll(one), c.MaxPoll(big); b != 3*a {
		t.Errorf("a reading of three requests is allowed %v, one of a single request %v; want three times as long", b, a)
	}
}
