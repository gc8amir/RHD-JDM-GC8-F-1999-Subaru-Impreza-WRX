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

	// A read request can be lengthened by up to maxPad addresses, so that
	// its answer differs in size from every answer that may still arrive
	// (see Client). A reading is divided into requests of planMax
	// addresses at most, which leaves each of them that room.
	maxPad  = 3
	planMax = maxPerFrame - maxPad

	// identBytes is the least an identification carries: three bytes of
	// SSM id and five of ROM id.
	identBytes = 8
	// maxIdents is how many identify requests without an answer the
	// ledger holds. One more is still written; its answer is then counted
	// as that of an older one, which claims less.
	maxIdents = 8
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
	// addresses it read: it has a command and a size, nothing else. One
	// that comes late would be taken for the answer to whatever was asked
	// last. The client therefore keeps a ledger of the requests it has
	// written whose answers may still arrive, oldest first, and writes no
	// read whose answer would have the size of one of them: the request is
	// lengthened by repeating its last address (sizeFor). An answer of the
	// size just asked for is then the answer to that request, and an answer
	// of a size asked for earlier is a late one and is passed over.
	//
	// Answers arrive in the order their requests were written. An answer
	// that is attributed to a request therefore settles every request
	// written before it (arrived).
	//
	// When no size is left, or an answer arrived that nothing in the ledger
	// accounts for, the ECU is asked to identify itself before the next
	// read is written. An identification cannot be taken for the answer to
	// a read, and once it has arrived no answer to a read written before it
	// is still on its way (settle).
	out []asked
}

// asked is a request that was written and whose answer may still arrive.
type asked struct {
	kind byte // askedOnce, askedRepeat, askedIdent or unexplained
	size int  // data bytes in the answer to a read
}

const (
	askedOnce   = 'r' // a read, answered once
	askedRepeat = 's' // a read the ECU answers again and again until the line is interrupted
	askedIdent  = 'i' // identify
	// unexplained marks the moment an answer arrived that no request in
	// the ledger accounts for. What else may arrive is then unknown, and no
	// read is written until the answer to a request written after that
	// moment has arrived.
	unexplained = 'x'
)

// arrived takes note of a whole, undamaged answer from the ECU with command
// cmd and n data bytes. An answer to a read is attributed to the read in
// the ledger that asked for n bytes, an identification to the oldest
// identify request in it (the client cannot tell their answers apart, and
// the oldest claims the least). That request and everything written before
// it then leave the ledger. A continuous read stays: more of its answers
// can follow. newest says that the answer is to the request written last;
// ok is false for an answer nothing in the ledger accounts for.
func (c *Client) arrived(cmd byte, n int) (e asked, newest, ok bool) {
	at := -1
	for i, s := range c.out {
		if s.kind == askedIdent && cmd == respInit && n >= identBytes ||
			(s.kind == askedOnce || s.kind == askedRepeat) && cmd == respRead && s.size == n {
			at = i
			break
		}
	}
	if at < 0 {
		return asked{}, false, false
	}
	e, newest = c.out[at], at == len(c.out)-1
	if e.kind != askedRepeat {
		at++
	}
	c.out = append(c.out[:0], c.out[at:]...)
	return e, newest, true
}

// stray records that an answer arrived which nothing in the ledger accounts
// for.
func (c *Client) stray() {
	if n := len(c.out); n == 0 || c.out[n-1].kind != unexplained {
		c.out = append(c.out, asked{kind: unexplained})
	}
}

// open reports whether the answer to a read, or an answer that cannot be
// accounted for, may still arrive.
func (c *Client) open() bool {
	for _, s := range c.out {
		if s.kind != askedIdent {
			return true
		}
	}
	return false
}

// free returns the smallest number of addresses from n+least to n+maxPad
// that no read in the ledger asked for. It returns 0 when there is none,
// and after an answer that could not be accounted for: no size is then
// known to be safe.
func (c *Client) free(n, least int) int {
	var taken [maxPerFrame + 1]bool
	for _, s := range c.out {
		switch s.kind {
		case unexplained:
			return 0
		case askedOnce, askedRepeat:
			if s.size <= maxPerFrame {
				taken[s.size] = true
			}
		}
	}
	for size := n + least; size <= n+maxPad && size <= maxPerFrame; size++ {
		if !taken[size] {
			return size
		}
	}
	return 0
}

// sizeFor returns how many addresses the next read asks for when it is to
// read n of them: n, or up to maxPad more (at least least more), so that
// its answer has a size no answer still on its way has. Where there is no
// such size the ECU is first asked to identify itself (settle); if that
// fails the read is not written.
func (c *Client) sizeFor(n, least int) (int, error) {
	if size := c.free(n, least); size > 0 {
		return size, nil
	}
	if err := c.settle(); err != nil {
		return 0, err
	}
	return n + least, nil
}

// lengthened returns addrs with its last address repeated until there are
// size of them. The ECU reads that byte again; no address is read that the
// request did not already read.
func lengthened(addrs []uint32, size int) []uint32 {
	if size <= len(addrs) || len(addrs) == 0 {
		return addrs
	}
	out := make([]uint32, 0, size)
	out = append(out, addrs...)
	for len(out) < size {
		out = append(out, addrs[len(addrs)-1])
	}
	return out
}

// settle asks the ECU to identify itself and waits until no answer to a
// read is open any more. The identification that arrives is attributed to
// the oldest identify request still in the ledger, so after requests to
// identify that went unanswered it can take more than one call. It returns
// nil only with nothing open.
func (c *Client) settle() error {
	c.drain()
	if !c.open() {
		return nil // what was open arrived while the line was being cleared
	}
	req := frame(cmdInit)
	if err := c.write(req, asked{kind: askedIdent}); err != nil {
		return err
	}
	_, err := c.readAnswer(req, respInit, 0, true)
	return err
}

// write puts a request on the line and enters it in the ledger. It is
// entered whatever the port reports: a request the port could not write, or
// wrote in part, may have reached the ECU all the same.
func (c *Client) write(req []byte, e asked) error {
	if c.Trace != nil {
		c.Trace("tx", req)
	}
	n, err := c.port.Write(req)
	idents := 0
	for _, s := range c.out {
		if s.kind == askedIdent {
			idents++
		}
	}
	if e.kind != askedIdent || idents < maxIdents {
		c.out = append(c.out, e)
	}
	if err != nil {
		return &PortError{Op: "write", Err: err}
	}
	if n != len(req) {
		return &PortError{Op: "write", Err: io.ErrShortWrite}
	}
	return nil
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

// read asks once for one byte from each of the addresses and returns them.
// A K-line is a single wire, so most interfaces echo what was sent; the
// reader therefore scans the incoming bytes for a frame addressed from the
// ECU to the tool and skips everything else, including its own echo.
//
// Every try is a request of its own size (sizeFor): a try that got no
// answer leaves an answer that may still arrive, and the next try must not
// take it for its own.
func (c *Client) read(addrs []uint32) ([]byte, error) {
	if c.stream != nil {
		return nil, errStreamActive
	}
	n := len(addrs)
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		c.drain()
		size, err := c.sizeFor(n, 0)
		if err != nil {
			var pe *PortError
			if errors.As(err, &pe) && pe.Op == "write" {
				return nil, err
			}
			last = err
			continue
		}
		req, err := addressRequest(lengthened(addrs, size), false)
		if err != nil {
			return nil, err
		}
		if err := c.write(req, asked{kind: askedOnce, size: size}); err != nil {
			return nil, err
		}
		p, err := c.readAnswer(req, respRead, size, false)
		if err == nil {
			return p[:n], nil
		}
		last = err
	}
	return nil, last
}

// drain discards bytes left over from an earlier exchange. A whole answer
// among them is noted in the ledger first, so that a late one no longer
// counts as on its way and one that nothing accounts for is not missed.
func (c *Client) drain() {
	c.port.SetReadTimeout(15 * time.Millisecond)
	buf := make([]byte, 256)
	var acc []byte
	for i := 0; i < 8; i++ {
		n, err := c.port.Read(buf)
		if n == 0 || err != nil {
			break
		}
		acc = append(acc, buf[:n]...)
	}
	for len(acc) > 0 {
		f, rest, state := nextFrame(acc)
		if state == frameIncomplete {
			return
		}
		if state == frameBadChecksum && answerHeader(f) {
			// Nothing inside a damaged answer is read as another answer.
			acc = acc[len(f):]
			continue
		}
		acc = rest
		if state != frameOK || f[1] != toolAdr || f[2] != ecuAddr {
			continue
		}
		if c.Trace != nil {
			c.Trace("late", f)
		}
		if _, _, ok := c.arrived(f[4], len(f)-6); !ok && f[4] != respInit {
			c.stray()
		}
	}
}

// readAnswer waits for the answer to the request just written: to a read
// (want respRead) the answer with size data bytes, to identify (want
// respInit) an identification. Every whole answer from the ECU that arrives
// meanwhile is attributed with the ledger (arrived). One to an earlier
// request is passed over. While a read is waited for, one that nothing
// accounts for ends the wait: an answer that followed it could be anyone's.
// With settling set, an identification ends the wait only once no answer
// to a read is open.
func (c *Client) readAnswer(req []byte, want byte, size int, settling bool) ([]byte, error) {
	deadline := time.Now().Add(c.Timeout)
	c.port.SetReadTimeout(60 * time.Millisecond)
	var acc []byte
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
				// this read. Preserve a partial answer that a request in the
				// ledger accounts for, and the exact request echo.
				if len(acc) >= 5 && !c.accounts(acc) && !bytes.HasPrefix(req, acc) {
					if want == respRead && answerHeader(acc) && acc[4] != respInit {
						return nil, c.astray(acc[:5], size)
					}
					acc = acc[1:]
					continue
				}
				if damaged && (len(acc) == 0 || n == 0) {
					return nil, c.gotDamaged(want, size)
				}
				break
			}
			if state == frameBadChecksum && c.accounts(f) {
				// The answer waited for, damaged; or a late answer to an
				// earlier request, damaged: that one is passed over whole.
				if expectedReply(f, want, size) {
					damaged = true
				}
				rest = acc[len(f):]
				// A truncated answer can borrow bytes from the next header.
				// Recover a frame that crosses that boundary, never one
				// embedded entirely within the damaged answer's data.
				if len(rest) > 0 && rest[0] != header {
					for i := 1; i < len(f); i++ {
						next := acc[i:]
						if c.accounts(next) && i+5+int(next[3]) > len(f) {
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
			if f[1] != toolAdr || f[2] != ecuAddr {
				continue
			}
			_, newest, ok := c.arrived(f[4], len(f)-6)
			switch {
			case ok && want == respInit && f[4] == respInit:
				if !settling || !c.open() {
					return f[5 : len(f)-1], nil
				}
			case ok && want == respRead && f[4] == respRead && newest:
				return f[5 : len(f)-1], nil
			case ok:
				// The answer to an earlier request, late. The answer to
				// this one may still follow it within the time allowed.
			case f[4] == respInit || want == respInit:
				// An identification nobody waits for cannot be taken for
				// the answer to a read. And whatever arrives while an
				// identification is waited for was asked before it: the
				// identification settles it.
			default:
				return nil, c.astray(f, size)
			}
		}
	}
	if damaged {
		return nil, c.gotDamaged(want, size)
	}
	return nil, ErrNoAnswer
}

// astray records an answer that nothing in the ledger accounts for, and
// returns the error for the read it ends. b holds at least its header.
func (c *Client) astray(b []byte, size int) error {
	c.stray()
	if b[4] == respRead {
		return &outOfStep{fmt.Sprintf("ssm: an answer of %d bytes arrived that no request accounts for (%d were asked for)", int(b[3])-1, size)}
	}
	return &outOfStep{"ssm: unexpected answer " + hexs(b)}
}

// gotDamaged is called when the answer that was waited for came back
// damaged. It has arrived all the same and leaves the ledger: the request
// is then repeated as it was. For an identification that is the oldest
// identify request, as in arrived; nothing else is taken as settled by a
// frame that cannot be trusted.
func (c *Client) gotDamaged(want byte, size int) error {
	at := -1
	for i, s := range c.out {
		switch {
		case want == respRead && s.kind == askedOnce && s.size == size:
			at = i // the sizes in the ledger differ: this is the read written last
		case want == respInit && s.kind == askedIdent && at < 0:
			at = i
		}
	}
	if at >= 0 {
		c.out = append(c.out[:at], c.out[at+1:]...)
	}
	return ErrDamaged
}

// answerHeader reports whether b begins like a frame from the ECU to the
// tool that carries a command.
func answerHeader(b []byte) bool {
	return len(b) >= 5 && b[0] == header && b[1] == toolAdr && b[2] == ecuAddr && b[3] != 0
}

// accounts reports whether b begins like an answer that a request in the
// ledger accounts for: the answer to a read of a size that was asked for,
// or an identification while one is open. It looks at the header and the
// declared size only.
func (c *Client) accounts(b []byte) bool {
	if !answerHeader(b) {
		return false
	}
	n := int(b[3]) - 1
	for _, s := range c.out {
		switch s.kind {
		case askedIdent:
			if b[4] == respInit && n >= identBytes {
				return true
			}
		case askedOnce, askedRepeat:
			if b[4] == respRead && s.size == n {
				return true
			}
		}
	}
	return false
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
	if c.stream != nil {
		return nil, errStreamActive
	}
	req := frame(cmdInit)
	var p []byte
	for attempt := 0; ; attempt++ {
		c.drain()
		err := c.write(req, asked{kind: askedIdent})
		if err != nil {
			return nil, err
		}
		// An identification has identBytes at least (arrived).
		if p, err = c.readAnswer(req, respInit, 0, false); err == nil {
			break
		}
		if attempt >= c.Retries {
			return nil, err
		}
	}
	return &ECUInfo{
		SSMID: strings.ReplaceAll(hexs(p[0:3]), " ", ""),
		ROMID: strings.ReplaceAll(hexs(p[3:8]), " ", ""),
		Caps:  append([]byte(nil), p[8:]...),
	}, nil
}

// ReadBytes reads one byte from each address.
func (c *Client) ReadBytes(addrs []uint32) ([]byte, error) {
	for _, a := range addrs {
		if a > 0xFFFFFF {
			return nil, fmt.Errorf("ssm: address %#x out of range", a)
		}
	}
	out := make([]byte, 0, len(addrs))
	for len(addrs) > 0 {
		n := min(len(addrs), planMax)
		p, err := c.read(addrs[:n])
		if err != nil {
			return nil, err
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
