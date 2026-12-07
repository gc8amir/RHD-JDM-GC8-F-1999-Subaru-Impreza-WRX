package server

import (
	"errors"
	"fmt"
	"time"

	"gc8tune/internal/ssm"
)

// A named serial port is eligible for a parked test. A driver accepting BREAK
// does not establish that an adapter carried it through to the ECU.
type breakPort struct {
	ssm.Port
	line interface{ Break(time.Duration) error }
}

func (p breakPort) InterruptStream() error { return p.line.Break(20 * time.Millisecond) }

func candidatePort(p ssm.Port, name, configured string) ssm.Port {
	if configured != "" && name == configured {
		if line, ok := p.(interface{ Break(time.Duration) error }); ok {
			return breakPort{Port: p, line: line}
		}
	}
	return p
}

// All access after publication is serialized by the connection's wire lock.
type acquisition struct {
	client              *ssm.Client
	plan                *ssm.Plan
	mode, note          string
	running             bool
	qualificationFrames int
	fatal               error
	// portLost is set with fatal when the stream ended because the port
	// itself failed (a read or a write returned an error) and the stop
	// that followed could not be verified either: the port is gone, as
	// after three failed readings when polling. A stop that fails on a
	// port that still delivers leaves it nil.
	portLost *ssm.PortError
}

func newAcquisition(client *ssm.Client, plan *ssm.Plan, requested bool) *acquisition {
	a := &acquisition{client: client, plan: plan, mode: "polling"}
	if !requested {
		return a
	}
	switch {
	case plan.Requests() != 1:
		a.note = "Using polling because the selected channels require more than one read request."
	case !client.CanStream(plan):
		a.note = "Using polling because this connection has no configured continuous-read interruption."
	default:
		a.mode = "qualifying"
		a.note = "Checking repeated frames and whether the stream stops on this connection."
	}
	return a
}

// A failed stop permanently retires this reader. In particular, a later DTC
// request cannot use the connection even if it wins the wire lock.
func (a *acquisition) stop(note string) error {
	if a.fatal != nil {
		return a.fatal
	}
	if a.running {
		if err := a.client.StopStream(); err != nil {
			a.fatal = fmt.Errorf("continuous reading could not be stopped and verified quiet; the link was retired: %w. The ECU may still be sending readings nobody asks for: switch the ignition off and on again before you connect", err)
			a.mode, a.note = "stopped", a.fatal.Error()
			return a.fatal
		}
		a.running = false
	}
	if a.mode != "polling" {
		a.mode, a.note = "polling", note
	}
	return nil
}

func (a *acquisition) next() ([]float64, time.Time, error) {
	if a.fatal != nil {
		return nil, time.Time{}, a.fatal
	}
	if a.mode == "polling" {
		v, e := a.client.Poll(a.plan)
		return v, time.Now(), e
	}
	if a.mode == "qualifying" && a.qualificationFrames >= 2 {
		if err := a.stop(""); err != nil {
			return nil, time.Time{}, err
		}
		a.mode, a.note = "continuous", "Repeated frames and an interrupted, quiet interval were observed on this connection."
	}
	if !a.running {
		// Even a failed write may have reached the ECU. Stop must verify
		// the link before another request can be sent.
		a.running = true
		// The trial asks for one address more than the selection has, so
		// that an answer of it which arrives late differs in size from the
		// answers of the continuous read that follows (ssm.Client).
		start := a.client.StartStream
		if a.mode == "qualifying" {
			start = a.client.StartTrialStream
		}
		if err := start(a.plan); err != nil {
			return a.streamFailure(err)
		}
	}
	v, at, err := a.client.NextStream()
	if err != nil {
		return a.streamFailure(err)
	}
	if a.mode == "qualifying" {
		a.qualificationFrames++
	}
	return v, at, nil
}

func (a *acquisition) streamFailure(err error) ([]float64, time.Time, error) {
	note := fmt.Sprintf("Using polling after continuous reading failed (%v) and the link was verified quiet.", err)
	stopErr := a.stop(note)
	var pe *ssm.PortError
	if stopErr != nil && a.portLost == nil && errors.As(err, &pe) {
		a.portLost = pe
	}
	return nil, time.Time{}, errors.Join(err, stopErr)
}

// Frames in one driver read share their true receipt timestamp. Count every
// frame over a window, instead of treating individual arrival gaps as rates.
type streamCadence struct {
	start  time.Time
	frames int
}

func (c *streamCadence) observe(at time.Time) (float64, bool) {
	if c.start.IsZero() {
		c.start = at
		return 0, false
	}
	c.frames++
	span := at.Sub(c.start)
	if span < time.Second {
		return 0, false
	}
	rate := float64(c.frames) / span.Seconds()
	c.start, c.frames = at, 0
	return rate, true
}
