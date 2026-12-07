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
	size    int // data bytes in each answer: those of the plan, and what the request was lengthened by
	request []byte
	buffer  []byte
	arrival time.Time
	readErr error // no further samples until a verified stop
	stopErr error // retire this connection; previous stop was not verified
}

// CanStream reports whether an idle client can request this whole selection
// in a single continuous read. It sends nothing to the port.
func (c *Client) CanStream(pl *Plan) bool {
	_, ok := c.port.(StreamPort)
	return ok && c.stream == nil && pl != nil && pl.Requests() == 1 && pl.Bytes() > 0 && pl.Bytes() <= planMax
}

// StartStream sends one continuous read of a fixed layout. After an error,
// call StopStream before trying ordinary polling; on a failed stop close the
// port. All client operations (including stop) share the caller's wire lock.
//
// The answers of a continuous read have a size no answer still on its way
// has, as those of every read (Client). After a continuous read of the
// same selection that was stopped a moment ago, that takes one address
// more, and every answer is one byte longer for as long as the read runs.
func (c *Client) StartStream(pl *Plan) error { return c.startStream(pl, 0) }

// StartTrialStream starts a continuous read that is meant to be stopped
// after a few answers, to see whether the ECU repeats and whether the
// interruption ends it. It asks for one address more than the selection
// has, so that the continuous read of the same selection which follows
// needs none: an answer of the trial that arrives late then differs in
// size from every answer of that read.
func (c *Client) StartTrialStream(pl *Plan) error { return c.startStream(pl, 1) }

func (c *Client) startStream(pl *Plan, least int) error {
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
	s := &continuousRead{plan: frozen}
	c.stream = s
	// A flowing or unreadable line before we sent anything may belong to
	// another reader. Never interrupt it or fall back on it.
	if err := observeQuiet(c.port, c.quietWindow()); err != nil {
		s.stopErr = fmt.Errorf("ssm: line was not quiet before continuous read: %w", err)
		return s.stopErr
	}
	// Where a size for the answers takes the ECU's identification first
	// (sizeFor) and it does not come, nothing of the continuous read has
	// been written: the client stays free for ordinary reads.
	if s.size, err = c.sizeFor(frozen.Bytes(), least); err == nil {
		s.request, err = addressRequest(lengthened(frozen.addrs, s.size), true)
	}
	if err != nil {
		c.stream = nil
		return fmt.Errorf("ssm: continuous read not started: %w", err)
	}
	if err := c.write(s.request, asked{kind: askedRepeat, size: s.size}); err != nil {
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
	var incoming [256]byte
	for {
		for len(s.buffer) > 0 {
			f, rest, state := nextFrame(s.buffer)
			if state == frameIncomplete {
				// Discard a misaligned header. A plausible foreign packet
				// must be consumed whole: its data can resemble an E8 reply.
				if len(s.buffer) >= 5 && !c.accounts(s.buffer) && !bytes.HasPrefix(s.request, s.buffer) {
					if s.buffer[1] == toolAdr && s.buffer[2] == ecuAddr {
						if s.buffer[4] != respInit {
							c.stray()
						}
						return nil, errUnexpectedRepeat
					}
					if s.buffer[1] != toolAdr && s.buffer[2] != toolAdr {
						s.buffer = s.buffer[1:]
						continue
					}
				}
				break
			}
			if state == frameBadChecksum {
				if c.accounts(f) && !expectedReply(f, respRead, s.size) {
					// The answer to an earlier request, late and damaged:
					// all of it is passed over.
					s.buffer = s.buffer[len(f):]
					continue
				}
				// Never interpret bytes inside a damaged frame as data
				// from a separate reply.
				s.buffer = rest
				return nil, ErrDamaged
			}
			s.buffer = rest
			if state != frameOK {
				continue
			}
			if c.Trace != nil {
				c.Trace("rx", f)
			}
			if f[1] != toolAdr || f[2] != ecuAddr {
				continue
			}
			e, newest, ok := c.arrived(f[4], len(f)-6)
			if !ok {
				if f[4] != respInit {
					c.stray()
				}
				return nil, errUnexpectedRepeat
			}
			if newest && e.kind == askedRepeat {
				return s.plan.decode(f[5 : len(f)-1]), nil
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
		n, err := c.port.Read(incoming[:])
		s.arrival = time.Now()
		if err != nil {
			return nil, &PortError{Op: "read", Err: err}
		}
		s.buffer = append(s.buffer, incoming[:n]...)
	}
}

// At 4800 8N1, two largest allowed ECU replies take ~158 ms. Wait at
// least this long and normally a full response timeout before line reuse.
func (c *Client) quietWindow() time.Duration {
	return min(2*time.Second, max(160*time.Millisecond, c.Timeout))
}

// StopStream physically interrupts the transmission and observes silence
// before freeing the client for any other command. On failure this client
// cannot be reused, even if a subsequent driver operation appears to work.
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
	done := make(chan error, 1)
	go func() {
		if err := port.InterruptStream(); err != nil {
			done <- &PortError{Op: "stream interrupt", Err: err}
			return
		}
		done <- observeQuiet(port, quiet)
	}()
	select {
	case err := <-done:
		if err == nil {
			c.stream = nil
			return nil
		}
		s.stopErr = fmt.Errorf("ssm: continuous stop not verified: %w", err)
	case <-time.After(2*quiet + 250*time.Millisecond):
		s.stopErr = errors.New("ssm: timed out verifying continuous stop; close the port")
	}
	return s.stopErr
}

func observeQuiet(port Port, quiet time.Duration) error {
	start := time.Now()
	last := start
	var buf [256]byte
	for time.Since(start) < 2*quiet {
		if err := port.SetReadTimeout(min(40*time.Millisecond, quiet)); err != nil {
			return &PortError{Op: "read timeout", Err: err}
		}
		n, err := port.Read(buf[:])
		if err != nil {
			return &PortError{Op: "read", Err: err}
		}
		now := time.Now()
		if n > 0 {
			last = now
		} else if now.Sub(last) >= quiet {
			return nil
		}
	}
	return errors.New("ssm: traffic continued during the quiet-line check")
}
