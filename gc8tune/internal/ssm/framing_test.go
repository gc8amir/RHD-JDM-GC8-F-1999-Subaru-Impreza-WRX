package ssm

import (
	"bytes"
	"fmt"
	"slices"
	"testing"
	"time"
)

// splitPort is the simulated ECU behind a link that also hands over what
// the test gives it: now before anything else, next once the next request
// has been written, ahead of that request's answer. Both keep the order in
// which the ECU sent its bytes. With hold, the answer to the next request
// is kept back (kept). A continuous read that is interrupted leaves
// nothing of the ECU's own in transit; atBreak can put something there.
// written runs once, after the next request has been written.
type splitPort struct {
	*SimECU
	now, next []byte
	hold      bool
	kept      []byte
	atBreak   func(p *splitPort)
	written   func(p *splitPort)
	wrote     [][]byte
}

func (p *splitPort) Write(b []byte) (int, error) {
	p.wrote = append(p.wrote, bytes.Clone(b))
	n, err := p.SimECU.Write(b)
	p.mu.Lock()
	if p.hold {
		p.kept, p.out, p.hold = append(p.kept, p.out...), nil, false
	}
	p.mu.Unlock()
	p.now, p.next = append(p.now, p.next...), nil
	if f := p.written; f != nil {
		p.written = nil
		f(p)
	}
	return n, err
}

func (p *splitPort) Read(b []byte) (int, error) {
	if len(p.now) > 0 {
		n := copy(b, p.now)
		p.now = p.now[n:]
		return n, nil
	}
	return p.SimECU.Read(b)
}

func (p *splitPort) InterruptStream() error {
	err := p.SimECU.InterruptStream()
	p.mu.Lock()
	p.out = nil
	p.mu.Unlock()
	if p.atBreak != nil {
		p.atBreak(p)
	}
	return err
}

// layered fills the memory of a simulated ECU so that a read of twelve
// addresses from 0x100 is answered with a frame whose data hold another
// whole frame: the answer to a read of two addresses, 08 00, which as
// engine speed reads 512 rpm. The ECU's engine speed (0x0E, 0x0F) is
// 20 00: 2,048 rpm. It returns the twelve addresses and their answer.
func layered(e *SimECU) (twelve []uint32, outer []byte) {
	data := append(ecuRepeat(respRead, 0x08, 0x00), 0x11, 0x22, 0x33, 0x44)
	twelve = block(0x100, len(data))
	for i, a := range twelve {
		e.Mem[a] = data[i]
	}
	e.Mem[0x0E], e.Mem[0x0F] = 0x20, 0x00
	return twelve, ecuRepeat(append([]byte{respRead}, data...)...)
}

func bytesPlan(t *testing.T, addrs []uint32) *Plan {
	t.Helper()
	var ps []Param
	for i, a := range addrs {
		ps = append(ps, Param{ID: fmt.Sprintf("b%d", i), Addr: a, Size: 1})
	}
	pl, err := NewPlan(ps)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func rpmPlan(t *testing.T) *Plan {
	t.Helper()
	rpm, ok := ParamByID("rpm")
	if !ok {
		t.Fatal("no engine speed in the table")
	}
	pl, err := NewPlan([]Param{rpm})
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

// A continuous read is stopped while one of its answers is on the line:
// the beginning arrives while the line falls quiet, the rest only with
// the next exchange. The answer is joined to its rest and passed over as
// a late one; the engine speed read next is the ECU's, 2,048 rpm, and not
// the 512 rpm of the frame inside the late answer's data. At every place
// the answer can be split, and whether ordinary reading or another
// continuous read comes next.
func TestAnAnswerSplitAcrossTheStopIsJoinedToItsRest(t *testing.T) {
	_, outer := layered(NewSimECU())
	for _, then := range []string{"poll", "stream"} {
		for k := 1; k < len(outer); k++ {
			t.Run(fmt.Sprintf("%s/%d", then, k), func(t *testing.T) {
				t.Parallel()
				p := &splitPort{SimECU: NewSimECU()}
				twelve, outer := layered(p.SimECU)
				c := NewClient(p)
				c.Retries, c.Timeout = 0, 100*time.Millisecond
				defer c.Close()
				if err := c.StartStream(bytesPlan(t, twelve)); err != nil {
					t.Fatal(err)
				}
				if _, _, err := c.NextStream(); err != nil {
					t.Fatal(err)
				}
				p.atBreak = func(p *splitPort) { p.now, p.next = bytes.Clone(outer[:k]), bytes.Clone(outer[k:]) }
				if err := c.StopStream(); err != nil {
					t.Fatal(err)
				}
				if len(p.now) != 0 {
					t.Fatal("fixture: the beginning of the answer was not read while the line fell quiet")
				}
				var got []float64
				var err error
				if then == "poll" {
					got, err = c.Poll(rpmPlan(t))
				} else if err = c.StartStream(rpmPlan(t)); err == nil {
					got, _, err = c.NextStream()
				}
				if len(p.next) != 0 {
					t.Fatal("fixture: the rest of the answer was never handed over")
				}
				if err != nil || !slices.Equal(got, []float64{2048}) {
					t.Fatalf("after an answer split at byte %d of %d across the stop: %v, %v; want 2048 rpm (the split answer holds a frame that reads 512)", k, len(outer), got, err)
				}
			})
		}
	}
}

// The answer to a read is late. Its beginning arrives between two
// exchanges, while the line is cleared before the next request; its rest
// after that request was written. It is joined to its rest and passed
// over, and the next reading is the ECU's engine speed.
func TestAnAnswerSplitAcrossTheDrainIsJoinedToItsRest(t *testing.T) {
	_, outer := layered(NewSimECU())
	for k := 1; k < len(outer); k++ {
		t.Run(fmt.Sprint(k), func(t *testing.T) {
			t.Parallel()
			p := &splitPort{SimECU: NewSimECU()}
			twelve, outer := layered(p.SimECU)
			c := NewClient(p)
			c.Retries, c.Timeout = 0, 30*time.Millisecond
			p.hold = true
			if got, err := c.ReadBytes(twelve); err == nil || got != nil || !bytes.Equal(p.kept, outer) {
				t.Fatalf("fixture: a read whose answer is kept back: % X, %v; kept % X", got, err, p.kept)
			}
			p.now, p.next = bytes.Clone(outer[:k]), bytes.Clone(outer[k:])
			got, err := c.Poll(rpmPlan(t))
			if len(p.now)+len(p.next) != 0 {
				t.Fatal("fixture: the late answer was not handed over")
			}
			if err != nil || !slices.Equal(got, []float64{2048}) {
				t.Fatalf("after a late answer split at byte %d of %d: %v, %v; want 2048 rpm", k, len(outer), got, err)
			}
		})
	}
}

// The beginning of an answer arrives while it is waited for, its rest
// only after the wait has ended and the next request has been written.
func TestAnAnswerSplitAcrossAWaitThatEndedIsJoinedToItsRest(t *testing.T) {
	_, outer := layered(NewSimECU())
	for k := 1; k < len(outer); k++ {
		t.Run(fmt.Sprint(k), func(t *testing.T) {
			t.Parallel()
			p := &splitPort{SimECU: NewSimECU()}
			twelve, outer := layered(p.SimECU)
			c := NewClient(p)
			c.Retries, c.Timeout = 0, 30*time.Millisecond
			p.hold = true
			p.written = func(p *splitPort) { p.now, p.next = bytes.Clone(outer[:k]), bytes.Clone(outer[k:]) }
			if got, err := c.ReadBytes(twelve); err == nil || got != nil {
				t.Fatalf("fixture: a read whose answer is only begun: % X, %v", got, err)
			}
			if len(p.now) != 0 {
				t.Fatal("fixture: the beginning was not read while the answer was waited for")
			}
			got, err := c.Poll(rpmPlan(t))
			if err != nil || !slices.Equal(got, []float64{2048}) {
				t.Fatalf("after an answer split at byte %d of %d across the end of a wait: %v, %v; want 2048 rpm", k, len(outer), got, err)
			}
		})
	}
}

// The interruption cuts an answer short: its beginning arrives, its rest
// never does. What follows it on the line would be read as its rest. After
// the stop the ECU identifies itself before anything is read; the
// identification is longer than the rest the cut answer declared, and the
// reading after it is the ECU's engine speed, without a wait for an answer
// that does not come (the reading is not tried a second time).
func TestAnAnswerCutShortByTheStopDoesNotTakeTheNextReading(t *testing.T) {
	_, outer := layered(NewSimECU())
	for _, then := range []string{"poll", "stream"} {
		for k := 1; k < len(outer); k++ {
			t.Run(fmt.Sprintf("%s/%d", then, k), func(t *testing.T) {
				t.Parallel()
				p := &splitPort{SimECU: NewSimECU()}
				twelve, outer := layered(p.SimECU)
				c := NewClient(p)
				c.Retries, c.Timeout = 0, 100*time.Millisecond
				defer c.Close()
				if err := c.StartStream(bytesPlan(t, twelve)); err != nil {
					t.Fatal(err)
				}
				if _, _, err := c.NextStream(); err != nil {
					t.Fatal(err)
				}
				p.atBreak = func(p *splitPort) { p.now = bytes.Clone(outer[:k]) }
				if err := c.StopStream(); err != nil {
					t.Fatal(err)
				}
				var got []float64
				var err error
				if then == "poll" {
					got, err = c.Poll(rpmPlan(t))
				} else if err = c.StartStream(rpmPlan(t)); err == nil {
					got, _, err = c.NextStream()
				}
				if err != nil || !slices.Equal(got, []float64{2048}) {
					t.Fatalf("after an answer cut short at byte %d of %d by the stop: %v, %v; want 2048 rpm", k, len(outer), got, err)
				}
				if w := p.wrote; len(w) < 3 || !bytes.Equal(w[len(w)-2], frame(cmdInit)) {
					t.Errorf("requests written: % X; want a request to identify right after the stop", w)
				}
			})
		}
	}
}
