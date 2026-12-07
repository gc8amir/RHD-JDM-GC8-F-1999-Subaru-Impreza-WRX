package ssm

import (
	"math"
	"testing"
	"time"
)

// countingPort is a simulated ECU that counts the bytes written to it and
// the bytes read from it.
type countingPort struct {
	*SimECU
	written, read int
}

func (p *countingPort) Write(b []byte) (int, error) {
	n, err := p.SimECU.Write(b)
	p.written += n
	return n, err
}

func (p *countingPort) Read(b []byte) (int, error) {
	n, err := p.SimECU.Read(b)
	p.read += n
	return n, err
}

// The line limit of a plan: the standard set is 17 bytes in one request,
// 58 bytes asked for and 23 answered, so the 480 bytes a second of the line
// allow at most 5.9 readings a second asked for and 20.9 repeated by the ECU
// (the figures in the user guide). A plan of more than one request cannot be
// read continuously. One reading of a plan on a simulated ECU puts exactly
// LineBytes on the line, requests and answers.
func TestTheLineLimitOfAPlan(t *testing.T) {
	var core, all []Param
	for _, p := range Params {
		all = append(all, p)
		if p.Core {
			core = append(core, p)
		}
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }

	standard, err := NewPlan(core)
	if err != nil {
		t.Fatal(err)
	}
	polled, continuous := standard.MostPerSecond()
	if standard.Bytes() != 17 || standard.Requests() != 1 || standard.LineBytes() != 81 || !near(polled, 480.0/81) || !near(continuous, 480.0/23) {
		t.Fatalf("standard set: %d bytes, %d requests, %d on the line, %.3f and %.3f a second; want 17, 1, 81, 5.926 and 20.870",
			standard.Bytes(), standard.Requests(), standard.LineBytes(), polled, continuous)
	}
	if got := math.Round(polled*10) / 10; got != 5.9 {
		t.Errorf("polled rounds to %.1f, the user guide says 5.9", got)
	}
	if got := math.Round(continuous*10) / 10; got != 20.9 {
		t.Errorf("continuous rounds to %.1f, the user guide says 20.9", got)
	}

	rpm, _ := ParamByID("rpm")
	one, err := NewPlan([]Param{rpm})
	if err != nil {
		t.Fatal(err)
	}
	if polled, continuous := one.MostPerSecond(); one.LineBytes() != 21 || !near(polled, 480.0/21) || !near(continuous, 60) {
		t.Errorf("engine speed alone: %d bytes on the line, %.3f and %.3f a second; want 21, 22.857 and 60", one.LineBytes(), polled, continuous)
	}

	every, err := NewPlan(all)
	if err != nil {
		t.Fatal(err)
	}
	if every.Requests() < 2 {
		t.Fatalf("every value fits one request (%d bytes): the test needs a plan of two", every.Bytes())
	}
	if want := 13*every.Requests() + 4*every.Bytes(); every.LineBytes() != want {
		t.Errorf("every value: %d bytes on the line, want %d", every.LineBytes(), want)
	}
	if _, continuous := every.MostPerSecond(); continuous != 0 {
		t.Errorf("a plan of %d requests can be read at %.1f a second continuously", every.Requests(), continuous)
	}

	for _, pl := range []*Plan{standard, one, every} {
		p := &countingPort{SimECU: NewSimECU()}
		c := NewClient(p)
		c.Timeout = 50 * time.Millisecond
		if _, err := c.Init(); err != nil {
			t.Fatal(err)
		}
		p.written, p.read = 0, 0
		if _, err := c.Poll(pl); err != nil {
			t.Fatal(err)
		}
		if p.written+p.read != pl.LineBytes() {
			t.Errorf("a reading of %d bytes in %d requests wrote %d bytes and read %d, %d in all; LineBytes says %d",
				pl.Bytes(), pl.Requests(), p.written, p.read, p.written+p.read, pl.LineBytes())
		}
	}
}
