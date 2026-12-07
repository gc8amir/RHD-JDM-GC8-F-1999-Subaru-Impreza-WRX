package server

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// The tests in this file look at the limit of a lost link from inside (see
// live_hold.go): at the attempt alone, without the loop that gives the link
// up, and at the port of an attempt alone. The tests that look at it from
// outside, through the status, are in live_hold_test.go and
// live_stream_hold_test.go.

// A request to identify that is due after the time shown is not sent, and
// the attempt it belongs to is not one that failed: opening the port and
// asking the ECU comes back as given up, with nothing to say about the
// port, and the port is closed. This is looked at from inside, without the
// loop that gives the link up at that time, so that the attempt alone
// decides what becomes of the request that was not sent.
func TestAnIdentificationCutOffByTheTimeShownIsNotAnAttemptThatFailed(t *testing.T) {
	again := newSlowClosePort()
	again.mute.Store(true) // opens, and nothing answers
	again.letGo()          // closing it comes back at once
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) { return again, nil }
	})
	req := connectRequest{Port: "COM7", Reconnect: true}
	stop := make(chan struct{})
	l := a.sv.live
	l.mu.Lock()
	l.stop = stop
	l.mu.Unlock()
	defer func() {
		l.mu.Lock()
		l.stop, l.closePort = nil, nil
		l.mu.Unlock()
	}()
	now := time.Now()
	// The line is checked for 0.3 s of quiet before the request to identify
	// goes out (ssm.Client.Init). The time shown falls in the 1.2 s that
	// request is waited for.
	hold := &holding{req: req, why: "made up", lost: now, until: now.Add(time.Second), cleared: true, dialing: true}
	var d dialed
	msg, givenUp := a.sv.dial(req, nil, stop, hold, &d)
	took := time.Since(now)
	if msg != "" || !givenUp {
		t.Errorf("the attempt came back with %q, given up %v; want it given up with nothing to say", msg, givenUp)
	}
	if n := again.after(time.Time{}) - again.after(hold.until); n != 1 {
		t.Errorf("%d request(s) were written before the time shown, want the one request to identify", n)
	}
	if n := again.after(hold.until); n != 0 {
		t.Errorf("%d request(s) were written after the time shown", n)
	}
	if again.closed.Load() == 0 {
		t.Error("the port of the attempt was not closed")
	}
	// The quiet line takes 0.3 s and the first request is waited for for
	// 1.2 s. Asking twice more would take 1.2 s each, in which the answers
	// still owed are waited for.
	if took > 2500*time.Millisecond {
		t.Errorf("the attempt went on for %s after its request was not sent", took.Round(10*time.Millisecond))
	}
}

// countingLine is a simulated ECU that counts what is put on its line.
type countingLine struct {
	*ssm.SimECU
	writes, breaks atomic.Int32
}

func (p *countingLine) Write(b []byte) (int, error) {
	p.writes.Add(1)
	return p.SimECU.Write(b)
}

func (p *countingLine) InterruptStream() error {
	p.breaks.Add(1)
	return p.SimECU.InterruptStream()
}

// The port of an attempt puts nothing on the line once the time for
// bringing the link back has run out: no request, and no break. It does
// before that, and it does again on a link that was taken back, which can
// only have been before that time. A port whose line can be interrupted
// stays one, and one whose line cannot does not become one.
func TestThePortOfAnAttemptSendsNothingOnceTheTimeHasRunOut(t *testing.T) {
	line := &countingLine{SimECU: ssm.NewSimECU()}
	identify := []byte{0x80, 0x10, 0xF0, 0x01, 0xBF, 0x40}
	now := time.Now()
	hold := &holding{lost: now, until: now.Add(150 * time.Millisecond)}
	port := hold.limit(line)
	breaker, ok := port.(ssm.StreamPort)
	if !ok {
		t.Fatal("the port of the attempt has lost the way to interrupt its line")
	}
	if _, err := port.Write(identify); err != nil || line.writes.Load() != 1 {
		t.Errorf("before the time has run out: write: %v, %d written; want the request sent", err, line.writes.Load())
	}
	if err := breaker.InterruptStream(); err != nil || line.breaks.Load() != 1 {
		t.Errorf("before the time has run out: break: %v, %d sent; want the break sent", err, line.breaks.Load())
	}

	time.Sleep(time.Until(hold.until.Add(5 * time.Millisecond)))
	if _, err := port.Write(identify); !errors.Is(err, errHoldOver) || line.writes.Load() != 1 {
		t.Errorf("after the time has run out: write: %v, %d written in all; want the request refused and not sent", err, line.writes.Load())
	}
	if err := breaker.InterruptStream(); !errors.Is(err, errHoldOver) || line.breaks.Load() != 1 {
		t.Errorf("after the time has run out: break: %v, %d sent in all; want the break refused and not sent", err, line.breaks.Load())
	}

	hold.back.Store(true)
	if _, err := port.Write(identify); err != nil || line.writes.Load() != 2 {
		t.Errorf("on a link that was taken back: write: %v, %d written in all; want the request sent", err, line.writes.Load())
	}
	if err := breaker.InterruptStream(); err != nil || line.breaks.Load() != 2 {
		t.Errorf("on a link that was taken back: break: %v, %d sent in all; want the break sent", err, line.breaks.Load())
	}

	if _, ok := hold.limit(struct{ ssm.Port }{line}).(ssm.StreamPort); ok {
		t.Error("a port whose line cannot be interrupted became one that can")
	}
}
