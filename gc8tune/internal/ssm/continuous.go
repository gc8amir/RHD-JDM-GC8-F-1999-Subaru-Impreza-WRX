package ssm

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"time"
)

// StreamPort is a port whose transport can physically interrupt repeated
// K-line replies. A generic serial or Bluetooth port does not imply this
// capability. Closing the port must release blocked driver operations.
type StreamPort interface {
	Port
	InterruptStream() error
}

var errStreamActive = errors.New("ssm: continuous read may be active; stop it before another request")

var errUnexpectedRepeat = errors.New("ssm: unexpected command or length in continuous reply")

type continuousRead struct {
	plan    *Plan
	size    int // data bytes in each answer: the selection's, and those of the addresses it was lengthened with (prepare)
	request []byte
	from    int64 // the place among the received bytes when the request was written (asked)
	arrival time.Time
	readErr error // no further samples until a verified stop
	stopErr error // retire this connection; previous stop was not verified
	learned bool  // its addresses were noted as answered (learn)
}

// CanStream reports whether an idle client can request this whole selection
// in a single continuous read. It sends nothing to the port.
func (c *Client) CanStream(pl *Plan) bool {
	_, ok := c.port.(StreamPort)
	return ok && c.gone == nil && c.stream == nil && pl != nil && pl.Requests() == 1 && pl.Bytes() > 0 && pl.Bytes() <= planMax
}

// StartStream sends one continuous read of a fixed layout. After an error,
// call StopStream before trying ordinary polling; on a failed stop close the
// port. All client operations (including stop) share the caller's wire lock.
//
// The answers of a continuous read have a size no answer still on its way
// has, as those of every read (Client): where the selection's size is
// taken, the request also names addresses it does not need (prepare).
// After a continuous read was stopped, the ECU identifies itself before
// this one is asked for (stoppedRepeat).
func (c *Client) StartStream(pl *Plan) error { return c.startStream(pl, 0) }

// StartTrialStream starts a continuous read that is meant to be stopped
// after a few answers, to see whether the ECU repeats and whether the
// interruption ends it. Where it can, it asks for one address more than
// the selection (spare): the answers of a continuous read of the selection
// alone, started after it, then differ from its answers in size, and that
// one need not be lengthened.
func (c *Client) StartTrialStream(pl *Plan) error { return c.startStream(pl, 1) }

func (c *Client) startStream(pl *Plan, least int) error {
	if c.gone != nil {
		return c.gone
	}
	if c.stream != nil {
		return errStreamActive
	}
	if !c.CanStream(pl) {
		return errors.New("ssm: continuous read requires one request and a transport with a physical interrupt")
	}
	// Params is public: freeze both the selection and its decoding for this
	// stream, and reject a selection that no longer matches the prepared plan.
	frozen, err := NewPlan(pl.Params)
	if err != nil || !slices.Equal(frozen.addrs, pl.addrs) || !slices.Equal(frozen.offs, pl.offs) {
		return errors.New("ssm: continuous read plan changed after it was prepared")
	}
	s := &continuousRead{plan: frozen, size: frozen.Bytes()}
	c.stream = s
	// A flowing or unreadable line before we sent anything may belong to
	// another reader. Never interrupt it or fall back on it. What arrived
	// is kept: it may be the beginning of a late answer.
	got, err := observeQuiet(c.port, c.quietWindow())
	c.rx = append(c.rx, got...)
	c.leftovers()
	if c.gone != nil {
		c.stream = nil
		return c.gone
	}
	if err != nil {
		s.stopErr = fmt.Errorf("ssm: line was not quiet before continuous read: %w", err)
		return s.stopErr
	}
	// Where a size for the answers takes the ECU's identification first
	// (prepare) and it does not come, nothing of the continuous read has
	// been written: the client stays free for ordinary reads.
	ask, err := c.prepare(frozen.addrs, least)
	if err == nil {
		s.request, err = addressRequest(ask, true)
	}
	if err != nil {
		c.stream = nil
		return fmt.Errorf("ssm: continuous read not started: %w", err)
	}
	s.size = len(ask)
	s.from = c.rxBase + int64(len(c.rx))
	if err := c.write(s.request, asked{kind: askedRepeat, size: s.size}); err != nil {
		if errors.Is(err, ErrUnanswered) {
			c.stream = nil // nothing was written
			return err
		}
		s.readErr = err
		return err
	}
	return nil
}

// NextStream returns the next complete reply in wire order. Arrival is the
// host time at which the read containing its last byte completed. Frames
// delivered in the same read have the same time.
func (c *Client) NextStream() ([]float64, time.Time, error) {
	s := c.stream
	if s == nil {
		return nil, time.Time{}, errors.New("ssm: continuous read has not started")
	}
	if s.stopErr != nil {
		return nil, time.Time{}, s.stopErr
	}
	if s.readErr != nil {
		return nil, time.Time{}, s.readErr
	}
	values, err := c.nextRepeat(s)
	if err != nil {
		s.readErr = err
		return nil, time.Time{}, err
	}
	return values, s.arrival, nil
}

func (c *Client) nextRepeat(s *continuousRead) ([]float64, error) {
	deadline := time.Now().Add(c.Timeout)
	for {
		for len(c.rx) > 0 {
			if c.gone != nil {
				return nil, c.gone
			}
			at := c.rxBase
			f, rest, state := nextFrame(c.rx)
			if state == frameIncomplete {
				// Discard a misaligned header. A plausible foreign packet
				// must be consumed whole: its data can resemble an E8 reply.
				b := c.rx
				if len(b) >= 5 && !c.accounts(b) && !bytes.HasPrefix(s.request, b) {
					if b[1] == toolAdr && b[2] == ecuAddr {
						if b[4] != respInit {
							c.stray()
						}
						return nil, errUnexpectedRepeat
					}
					if b[1] != toolAdr && b[2] != toolAdr {
						c.take(1)
						continue
					}
				}
				break
			}
			if state == frameBadChecksum {
				if c.passedOver(f, at, s.from) {
					continue
				}
				if c.accounts(f) && !expectedReply(f, respRead, s.size) {
					// The answer to an earlier request, late and damaged:
					// all of it is passed over.
					c.take(len(f))
					continue
				}
				// Never interpret bytes inside a damaged frame as data
				// from a separate reply.
				c.take(len(c.rx) - len(rest))
				return nil, ErrDamaged
			}
			c.take(len(c.rx) - len(rest))
			if state != frameOK {
				continue
			}
			if c.Trace != nil {
				c.Trace("rx", f)
			}
			if f[1] != toolAdr || f[2] != ecuAddr {
				continue
			}
			e, newest, ok := c.note(f, at)
			if c.gone != nil {
				return nil, c.gone
			}
			if !ok {
				if f[4] != respInit {
					c.stray()
				}
				return nil, errUnexpectedRepeat
			}
			if newest && e.kind == askedRepeat {
				if !s.learned {
					c.learn(s.plan.addrs)
					s.learned = true
				}
				return s.plan.decode(f[5 : 5+s.plan.Bytes()]), nil
			}
			// The answer to an earlier request, late: it is passed over.
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, ErrNoAnswer
		}
		if err := c.port.SetReadTimeout(min(left, 60*time.Millisecond)); err != nil {
			return nil, &PortError{Op: "read timeout", Err: err}
		}
		_, err := c.fill()
		s.arrival = time.Now()
		if err != nil {
			return nil, err
		}
	}
}

// At 4800 8N1, two largest allowed ECU replies take ~158 ms. Wait at
// least this long and normally a full response timeout before line reuse.
func (c *Client) quietWindow() time.Duration {
	return min(2*time.Second, max(160*time.Millisecond, c.Timeout))
}

// StopStream physically interrupts the transmission and observes silence
// before freeing the client for any other command. What arrives while the
// line falls quiet is kept and noted (leftovers): an answer whose beginning
// came during the check and whose rest comes later is joined to its rest.
// On failure this client cannot be reused, even if a subsequent driver
// operation appears to work.
func (c *Client) StopStream() error {
	s := c.stream
	if s == nil {
		return nil
	}
	if s.stopErr != nil {
		return s.stopErr
	}
	quiet := c.quietWindow()
	port := c.port.(StreamPort)
	type stopped struct {
		got []byte
		err error
	}
	done := make(chan stopped, 1)
	go func() {
		if err := port.InterruptStream(); err != nil {
			done <- stopped{err: &PortError{Op: "stream interrupt", Err: err}}
			return
		}
		got, err := observeQuiet(port, quiet)
		done <- stopped{got, err}
	}()
	select {
	case r := <-done:
		if r.err == nil {
			c.stream = nil
			for i := len(c.out) - 1; i >= 0; i-- {
				if c.out[i].kind == askedRepeat {
					c.out[i].kind = stoppedRepeat
					break
				}
			}
			c.rx = append(c.rx, r.got...)
			c.leftovers()
			return nil
		}
		s.stopErr = fmt.Errorf("ssm: continuous stop not verified: %w", r.err)
	case <-time.After(2*quiet + 250*time.Millisecond):
		s.stopErr = errors.New("ssm: timed out verifying continuous stop; close the port")
	}
	return s.stopErr
}

// observeQuiet reads until nothing has arrived for quiet, for at most twice
// that. It returns what arrived.
func observeQuiet(port Port, quiet time.Duration) ([]byte, error) {
	start := time.Now()
	last := start
	var got []byte
	var buf [256]byte
	for time.Since(start) < 2*quiet {
		if err := port.SetReadTimeout(min(40*time.Millisecond, quiet)); err != nil {
			return got, &PortError{Op: "read timeout", Err: err}
		}
		n, err := port.Read(buf[:])
		got = append(got, buf[:n]...)
		if err != nil {
			return got, &PortError{Op: "read", Err: err}
		}
		now := time.Now()
		if n > 0 {
			last = now
		} else if now.Sub(last) >= quiet {
			return got, nil
		}
	}
	return got, errors.New("ssm: traffic continued during the quiet-line check")
}
