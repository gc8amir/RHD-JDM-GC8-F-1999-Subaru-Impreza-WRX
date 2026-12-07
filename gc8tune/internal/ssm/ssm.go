// Package ssm reads live data from the engine ECU over SSM2, the diagnostic
// protocol Subaru ECUs of this era speak on the K-line at 4800 baud.
//
// The package is read-only by construction: it implements the ECU
// identification request and the "read these addresses" request and no
// other request. There is no code here that can write ECU memory, clear
// learned values or put the ECU into a programming mode.
//
// The read request can carry the flag that makes the ECU repeat its answer
// (continuous.go). What ends that is not a request: the transport
// interrupts the line (StreamPort), on a real port with a serial break. It
// is the one thing besides the two requests that is put on the line.
//
// The protocol facts (framing, commands, the standard parameter addresses in
// params.go) come from the open-source FreeSSM and RomRaider projects.
package ssm

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	header  = 0x80
	ecuAddr = 0x10 // engine control unit
	toolAdr = 0xF0 // diagnostic tool

	cmdRead     = 0xA8 // read single addresses
	cmdInit     = 0xBF // identify
	respRead    = 0xE8
	respInit    = 0xFF
	maxPerFrame = 32 // addresses per request; keeps a frame well inside the ECU's buffer
)

// Baud is the line speed of SSM2 on the K-line.
const Baud = 4800

// Port is the serial link to the car. A serial port opened by the caller
// (for the Bluetooth tuner: the COM port Windows calls "Outgoing") satisfies
// it.
type Port interface {
	io.ReadWriteCloser
	SetReadTimeout(time.Duration) error
}

// Client talks SSM2 over a Port.
type Client struct {
	port    Port
	stream  *continuousRead
	Timeout time.Duration // time allowed for a complete answer
	Retries int           // extra attempts after a failed exchange
	// Trace, when set, receives every frame sent and received.
	Trace func(dir string, frame []byte)

	// An SSM2 answer names neither the request it answers nor the
	// addresses it read. One that comes late would be taken for the answer
	// to whatever was asked last. The client therefore keeps count of the
	// answers that may still be on their way, and lets them arrive before
	// it asks for anything else (see settle).
	owed   int  // requests given up on whose answers may still arrive
	astray bool // an answer arrived that cannot belong to the request it followed
}

// NewClient wraps an open port.
func NewClient(p Port) *Client {
	return &Client{port: p, Timeout: 1200 * time.Millisecond, Retries: 2}
}

// Close stops any continuous read and closes the port even if the stop failed.
func (c *Client) Close() error {
	if err := c.StopStream(); err != nil {
		return errors.Join(err, c.port.Close())
	}
	return c.port.Close()
}

// frame builds a request to the engine ECU.
func frame(payload ...byte) []byte {
	f := make([]byte, 0, len(payload)+5)
	f = append(f, header, ecuAddr, toolAdr, byte(len(payload)))
	f = append(f, payload...)
	return append(f, checksum(f))
}

func checksum(b []byte) byte {
	var s byte
	for _, x := range b {
		s += x
	}
	return s
}

// ErrNoAnswer means nothing valid came back in time.
var ErrNoAnswer = errors.New("ssm: no answer from the ECU")

// ErrDamaged means the answer that was expected (an answer from the ECU with
// the right command and the right length) came back whole but damaged: its
// checksum is wrong. The request is sent again without waiting out the time
// an answer is given; on a noisy line (the owner's own logs hold minutes
// with several damaged answers a second) that wait would cost more readings
// than the noise does. A damaged frame that is not the expected answer ends
// nothing early: the answer may still come.
var ErrDamaged = errors.New("ssm: the ECU's answer arrived damaged (wrong checksum)")

// PortError is a failure of the serial port itself: it could not be written
// to or read from. That is another matter than an ECU that does not answer
// (ErrNoAnswer) or answers something else. A port that fails again and
// again is gone, an adapter unplugged or a Bluetooth connection lost, and
// nothing sent to it will come back.
type PortError struct {
	Op  string // "write" or "read"
	Err error
}

func (e *PortError) Error() string { return "ssm: " + e.Op + ": " + e.Err.Error() }

// Unwrap returns what the port reported.
func (e *PortError) Unwrap() error { return e.Err }

// errOutOfStep is matched by an error that means: an answer arrived that
// cannot belong to the request it followed.
var errOutOfStep = errors.New("ssm: an answer arrived that does not belong to the request")

type outOfStep struct{ msg string }

func (e *outOfStep) Error() string        { return e.msg }
func (e *outOfStep) Is(target error) bool { return target == errOutOfStep }

// exchange sends a request and returns the payload of the ECU's answer.
// A K-line is a single wire, so most interfaces echo what was sent; the
// reader therefore scans the incoming bytes for a frame addressed from the
// ECU to the tool and skips everything else, including its own echo.
func (c *Client) exchange(req []byte, want byte, readBytes int) ([]byte, error) {
	if c.stream != nil {
		return nil, errStreamActive
	}
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		// A try that repeats the request before it can take the late
		// answer to that one: both read the same. Before a request that
		// asks for something else, answers still on their way are let
		// arrive and discarded.
		if attempt == 0 {
			c.settle()
		} else {
			c.drain()
		}
		if c.Trace != nil {
			c.Trace("tx", req)
		}
		n, err := c.port.Write(req)
		if err != nil {
			return nil, &PortError{Op: "write", Err: err}
		}
		if n != len(req) {
			return nil, &PortError{Op: "write", Err: io.ErrShortWrite}
		}
		p, err := c.readAnswer(req, want, readBytes)
		if err == nil {
			return p, nil
		}
		// A try that got no answer, or the answer to something else, has
		// its own answer still to come. A damaged answer has arrived.
		if errors.Is(err, ErrNoAnswer) || errors.Is(err, errOutOfStep) {
			c.owed++
		}
		last = err
	}
	return nil, last
}

// settle is called before a request that asks for something new. With
// nothing on its way it only discards what is already there. Otherwise it
// waits until the answers that are owed have arrived, or, after an answer
// that was out of step, until none has arrived for half of Timeout; in
// both cases for no longer than Timeout. What arrives is discarded.
func (c *Client) settle() {
	if c.owed == 0 && !c.astray {
		c.drain()
		return
	}
	start := time.Now()
	deadline, quietSince := start.Add(c.Timeout), start
	c.port.SetReadTimeout(60 * time.Millisecond)
	var acc []byte
	buf := make([]byte, 256)
	for time.Now().Before(deadline) {
		if c.astray {
			if time.Since(quietSince) >= c.Timeout/2 {
				break
			}
		} else if c.owed <= 0 {
			break
		}
		n, err := c.port.Read(buf)
		if err != nil && err != io.EOF {
			break // the request that follows reports the port
		}
		acc = append(acc, buf[:n]...)
		for {
			late := damagedAnswer(acc)
			var f []byte
			if late {
				f, acc = acc[:int(acc[3])+5], acc[int(acc[3])+5:]
			} else {
				var state int
				var rest []byte
				f, rest, state = nextFrame(acc)
				if state == frameIncomplete {
					break
				}
				acc = rest
				late = state == frameOK && f[1] == toolAdr && f[2] == ecuAddr
			}
			if late {
				if c.Trace != nil {
					c.Trace("late", f)
				}
				c.owed--
				quietSince = time.Now()
			}
		}
	}
	c.owed, c.astray = 0, false
}

// drain discards bytes left over from an earlier exchange.
func (c *Client) drain() {
	c.port.SetReadTimeout(15 * time.Millisecond)
	buf := make([]byte, 256)
	for i := 0; i < 8; i++ {
		n, err := c.port.Read(buf)
		if n == 0 || err != nil {
			return
		}
	}
}

func (c *Client) readAnswer(req []byte, want byte, readBytes int) ([]byte, error) {
	deadline := time.Now().Add(c.Timeout)
	c.port.SetReadTimeout(60 * time.Millisecond)
	var acc []byte
	var unexpected error
	damaged := false
	buf := make([]byte, 256)
	for time.Now().Before(deadline) {
		n, err := c.port.Read(buf)
		if err != nil && err != io.EOF {
			return nil, &PortError{Op: "read", Err: err}
		}
		acc = append(acc, buf[:n]...)
		for {
			f, rest, state := nextFrame(acc)
			if state == frameIncomplete {
				// A spurious length in junk must not hide a good reply later in
				// this read. Preserve a partial real reply or the exact request echo.
				if len(acc) >= 5 && !expectedReply(acc, want, readBytes) && !bytes.HasPrefix(req, acc) {
					acc = acc[1:]
					continue
				}
				if damaged && (len(acc) == 0 || n == 0) {
					return nil, ErrDamaged
				}
				break
			}
			if state == frameBadChecksum && expectedReply(f, want, readBytes) {
				damaged = true
				rest = acc[len(f):]
				// A truncated answer can borrow bytes from the next header.
				// Recover a matching frame that crosses that boundary, never
				// one embedded entirely within the damaged answer's data.
				if len(rest) > 0 && rest[0] != header {
					for i := 1; i < len(f); i++ {
						next := acc[i:]
						if expectedReply(next, want, readBytes) && i+5+int(next[3]) > len(f) {
							rest = next
							break
						}
					}
				}
			}
			acc = rest
			if state != frameOK {
				continue
			}
			if c.Trace != nil {
				c.Trace("rx", f)
			}
			if f[1] == toolAdr && f[2] == ecuAddr {
				if f[4] == want {
					return f[5 : len(f)-1], nil // caller checks valid replies' sizes
				}
				// The answer to something else: a late one. The answer to
				// this request may still follow it within the time allowed.
				unexpected = &outOfStep{"ssm: unexpected answer " + hexs(f)}
			}
		}
	}
	if damaged {
		return nil, ErrDamaged
	}
	if unexpected != nil {
		return nil, unexpected
	}
	return nil, ErrNoAnswer
}

// damagedAnswer reports whether b begins with a whole frame from the ECU to
// the tool whose checksum is wrong, whatever it answers. settle counts such
// a frame as an answer that has arrived.
func damagedAnswer(b []byte) bool {
	if len(b) < 5 || b[0] != header || b[1] != toolAdr || b[2] != ecuAddr || b[3] == 0 {
		return false
	}
	n := int(b[3]) + 5
	return len(b) >= n && checksum(b[:n-1]) != b[n-1]
}

// expectedReply checks the header and declared payload size. Identification has
// eight mandatory bytes after its command followed by a variable capability list.
func expectedReply(b []byte, want byte, readBytes int) bool {
	if len(b) < 5 || b[0] != header || b[1] != toolAdr || b[2] != ecuAddr || b[4] != want {
		return false
	}
	if want == respInit {
		return b[3] >= 9
	}
	return int(b[3]) == 1+readBytes
}

const (
	frameOK = iota
	frameIncomplete
	frameSkipped
	frameBadChecksum
)

// nextFrame looks for one complete, checksum-correct frame at the start of b.
// It returns the frame and the remaining bytes. frameSkipped means bytes were
// discarded. frameBadChecksum also returns the declared frame, while allowing
// resynchronization from the byte after its header.
func nextFrame(b []byte) (f, rest []byte, state int) {
	i := 0
	for i < len(b) && b[i] != header {
		i++
	}
	if i > 0 {
		return nil, b[i:], frameSkipped
	}
	if len(b) < 5 {
		return nil, b, frameIncomplete
	}
	n := int(b[3]) + 5
	if b[3] == 0 {
		return nil, b[1:], frameSkipped
	}
	if len(b) < n {
		return nil, b, frameIncomplete
	}
	if checksum(b[:n-1]) != b[n-1] {
		return b[:n], b[1:], frameBadChecksum
	}
	return b[:n], b[n:], frameOK
}

func hexs(b []byte) string {
	var sb strings.Builder
	for i, x := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02X", x)
	}
	return sb.String()
}

// ECUInfo is what the ECU says about itself.
type ECUInfo struct {
	SSMID string // 3 bytes, hex
	ROMID string // 5 bytes, hex; the same form as the rom id in a tune file
	Caps  []byte // capability flags: which standard parameters the ECU supports
}

// Supports reports whether a capability flag is set. byteNo counts from 1,
// bit from 1 (least significant) to 8, as the parameter table gives them.
func (e *ECUInfo) Supports(byteNo, bit int) bool {
	if byteNo < 1 || byteNo > len(e.Caps) || bit < 1 || bit > 8 {
		return false
	}
	return e.Caps[byteNo-1]&(1<<(bit-1)) != 0
}

// Init asks the ECU to identify itself.
func (c *Client) Init() (*ECUInfo, error) {
	p, err := c.exchange(frame(cmdInit), respInit, 0)
	if err != nil {
		return nil, err
	}
	if len(p) < 8 {
		return nil, fmt.Errorf("ssm: identification answer too short (%d bytes)", len(p))
	}
	return &ECUInfo{
		SSMID: strings.ReplaceAll(hexs(p[0:3]), " ", ""),
		ROMID: strings.ReplaceAll(hexs(p[3:8]), " ", ""),
		Caps:  append([]byte(nil), p[8:]...),
	}, nil
}

// ReadBytes reads one byte from each address.
func (c *Client) ReadBytes(addrs []uint32) ([]byte, error) {
	out := make([]byte, 0, len(addrs))
	for len(addrs) > 0 {
		n := len(addrs)
		if n > maxPerFrame {
			n = maxPerFrame
		}
		req, err := addressRequest(addrs[:n], false)
		if err != nil {
			return nil, err
		}
		p, err := c.exchange(req, respRead, n)
		if err != nil {
			return nil, err
		}
		if len(p) != n {
			// The answer to another request, or an ECU that reads less
			// than it was asked for. Whatever else is on its way is let
			// arrive before the next request.
			c.astray = true
			return nil, &outOfStep{fmt.Sprintf("ssm: asked for %d bytes, got %d", n, len(p))}
		}
		out = append(out, p...)
		addrs = addrs[n:]
	}
	return out, nil
}

func addressRequest(addrs []uint32, continuous bool) ([]byte, error) {
	payload := make([]byte, 2, 2+3*len(addrs))
	payload[0] = cmdRead
	if continuous {
		payload[1] = 1
	}
	for _, a := range addrs {
		if a > 0xFFFFFF {
			return nil, fmt.Errorf("ssm: address %#x out of range", a)
		}
		payload = append(payload, byte(a>>16), byte(a>>8), byte(a))
	}
	return frame(payload...), nil
}
