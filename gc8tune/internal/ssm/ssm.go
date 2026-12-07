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
	"slices"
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

	// planMax is the most addresses one request of a reading names. It is
	// maxExtra fewer than a frame may carry: a request is lengthened by up
	// to maxExtra addresses (lengthen).
	planMax  = maxPerFrame - maxExtra
	maxExtra = 3

	// identBytes is the least an identification carries: three bytes of
	// SSM id and five of ROM id.
	identBytes = 8

	// maxOut bounds the ledger (Client). Every request written stays in it
	// until the answer to it or to a later request arrives. Where nothing
	// comes back, requests to identify gather there: an ECU that does not
	// answer at all (the ignition is off) gets about three every four
	// seconds from the live link, so maxOut of them take about 24 hours.
	// With maxOut unanswered, nothing more is written on the connection
	// (ErrUnanswered).
	maxOut = 1 << 16

	// openQuiet is how long the line must stay silent before a connection
	// sends its first request (Init). An ECU that repeats its answer leaves
	// no such pause: the owner's archived recordings show about ten answers
	// of 47 bytes a second, which is all a 4800 baud line carries.
	openQuiet = 300 * time.Millisecond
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
	// written whose answers may still arrive, oldest first: every request,
	// none left out. It writes no read whose answer would have the size of
	// one of them. Such a read also asks for one to three addresses it does
	// not need, ones the ECU advertised or has answered (lengthen), and the
	// bytes of those are dropped. Where that cannot be done, the ECU is
	// first asked to identify itself (settle). An answer of the size just
	// asked for is then the answer to that request, and an answer of a size
	// asked for earlier is a late one and is passed over. No request names
	// an address twice: how this ECU answers one that does is not known,
	// and an ECU that answers once for each address it was asked for would
	// give a shorter answer that could pass for another one.
	//
	// Answers arrive in the order their requests were written. An answer
	// that is attributed to a request therefore settles every request
	// written before it (arrived), with one exception: a continuous read
	// that was stopped is settled only by the answer to a read written
	// after it (stoppedSettled).
	//
	// After an answer that nothing in the ledger accounts for, the line
	// must fall quiet and the ECU identify itself before the next read is
	// written (settle).
	out []asked

	// known holds addresses the ECU advertised at the first identification
	// or has answered on this connection, lowest first: a read is
	// lengthened with them (spare).
	known []uint32

	// rx holds what the port delivered that has not been taken as a whole
	// frame yet. It is kept from one exchange to the next and through the
	// checks that the line is quiet: the beginning of an answer whose rest
	// comes later is joined to its rest, not lost and its rest read as
	// something else.
	rx []byte
	// rxBase counts the bytes taken from the front of rx: rxBase+i is the
	// place of rx[i] among all the bytes the client has received.
	rxBase int64

	// began is set once the line was found quiet before the first request.
	began bool
	// ident is what the ECU said about itself at the first Init: its SSM
	// id, ROM id and capabilities, as it sent them.
	ident []byte
	// gone is set once the ECU has identified itself differently from
	// that: nothing more is asked on this client.
	gone error
}

// asked is a request that was written and whose answer may still arrive.
type asked struct {
	kind byte // askedOnce, askedRepeat, askedIdent or unexplained
	size int  // data bytes in the answer to a read
	// from is the place among the received bytes that the next byte to
	// arrive had when the request was written. An answer that begins
	// before it was on its way before the request was: it is not the
	// answer to it.
	from int64
}

const (
	askedOnce   = 'r' // a read, answered once
	askedRepeat = 's' // a read the ECU answers again and again until the line is interrupted
	// stoppedRepeat is a continuous read that was stopped. Its answers
	// may still arrive, and the interruption may have cut one short in the
	// middle: what follows such a beginning would be read as its rest. No
	// read is written until the ECU has identified itself after the stop
	// (prepare): an identification is longer than any answer to a read, so
	// it fills the length an answer cut short declared, and is found after
	// it (passedOver).
	stoppedRepeat = 'S'
	// stoppedSettled is a continuous read that was stopped and after which
	// the ECU has identified itself. Over a link that hands answers over in
	// the order they were sent, none of its answers can arrive any more;
	// over one that holds an answer back and lets later ones pass, one
	// can. It stays in the ledger until the answer to a read written after
	// it arrives, and until then no read asks for the size of its answers
	// (lengthen).
	stoppedSettled = 'z'
	askedIdent     = 'i' // identify
	// unexplained marks the moment an answer arrived that no request in
	// the ledger accounts for. What else may arrive is then unknown, and no
	// read is written until the answer to a request written after that
	// moment has arrived.
	unexplained = 'x'
)

// arrived takes note of a whole, undamaged answer from the ECU with command
// cmd and n data bytes that begins after every byte received so far. See
// arrivedAt.
func (c *Client) arrived(cmd byte, n int) (e asked, newest, ok bool) {
	return c.arrivedAt(cmd, n, c.rxBase+int64(len(c.rx)))
}

// arrivedAt takes note of a whole, undamaged answer from the ECU with
// command cmd and n data bytes, whose first byte has the place at among
// the received bytes. An answer to a read is attributed to the read in the
// ledger that asked for n bytes, an identification to the oldest identify
// request in it (the client cannot tell their answers apart, and the
// oldest claims the least). A request written after the answer had begun
// to arrive is passed over. The request found and everything written
// before it then leave the ledger, except that an identification leaves
// stopped continuous reads in it (stoppedSettled). A continuous read
// stays: more of its answers can follow. newest says that the answer is
// to the request written last; ok is false for an answer nothing in the
// ledger accounts for.
func (c *Client) arrivedAt(cmd byte, n int, at int64) (e asked, newest, ok bool) {
	i := -1
	for k, s := range c.out {
		if at < s.from {
			break // written after the answer began, and so is the rest
		}
		if s.kind == askedIdent && cmd == respInit && n >= identBytes ||
			s.read() && cmd == respRead && s.size == n {
			i = k
			break
		}
	}
	if i < 0 {
		return asked{}, false, false
	}
	e, newest = c.out[i], i == len(c.out)-1
	var kept []asked
	if e.kind == askedIdent {
		for _, s := range c.out[:i] {
			if s.kind == stoppedRepeat || s.kind == stoppedSettled {
				s.kind = stoppedSettled
				kept = append(kept, s)
			}
		}
	}
	if !e.repeat() {
		i++
	}
	if kept != nil {
		c.out = append(kept, c.out[i:]...)
	} else {
		c.out = append(c.out[:0], c.out[i:]...)
	}
	return e, newest, true
}

// read reports whether the request is a read: one answered once, or one
// answered again and again.
func (s asked) read() bool {
	return s.kind == askedOnce || s.repeat()
}

// repeat reports whether the request is a continuous read, running or
// stopped: more of its answers can follow.
func (s asked) repeat() bool {
	return s.kind == askedRepeat || s.kind == stoppedRepeat || s.kind == stoppedSettled
}

// stray records that an answer arrived which nothing in the ledger accounts
// for.
func (c *Client) stray() {
	if n := len(c.out); n == 0 || c.out[n-1].kind != unexplained {
		c.out = append(c.out, asked{kind: unexplained, from: c.rxBase + int64(len(c.rx))})
	}
}

// open reports whether the answer to a read, or an answer that cannot be
// accounted for, may still arrive over a link that keeps the answers in
// order.
func (c *Client) open() bool {
	for _, s := range c.out {
		if s.kind != askedIdent && s.kind != stoppedSettled {
			return true
		}
	}
	return false
}

// stopped reports whether a continuous read was stopped and the ECU has not
// identified itself since.
func (c *Client) stopped() bool {
	for _, s := range c.out {
		if s.kind == stoppedRepeat {
			return true
		}
	}
	return false
}

// unaccounted reports whether an answer arrived that nothing in the ledger
// accounted for, and no answer to a later request has arrived since.
func (c *Client) unaccounted() bool {
	for _, s := range c.out {
		if s.kind == unexplained {
			return true
		}
	}
	return false
}

// free returns n+least when no read in the ledger asked for that many
// addresses and a request can hold them, and 0 otherwise.
func (c *Client) free(n, least int) int {
	size := n + least
	if size > maxPerFrame {
		return 0
	}
	for _, s := range c.out {
		if s.read() && s.size == size {
			return 0
		}
	}
	return size
}

// prepare returns the addresses to ask for in a read of addrs: addrs and,
// where an answer of their size may still arrive, as few further addresses
// as give the answer a size that may not (lengthen); least further ones at
// the fewest where there are any to add. The ECU is first asked to identify
// itself (settle) after an answer that nothing accounted for, after a
// continuous read was stopped, and where no size is free otherwise. If that
// fails, the read must not be written.
func (c *Client) prepare(addrs []uint32, least int) ([]uint32, error) {
	if n := len(addrs); n < 1 || n > planMax {
		return nil, fmt.Errorf("ssm: %d addresses cannot be asked for in one request", n)
	}
	if c.unaccounted() || c.stopped() {
		if err := c.settle(); err != nil {
			return nil, err
		}
	}
	if ask := c.lengthen(addrs, least); ask != nil {
		return ask, nil
	}
	if c.open() {
		if err := c.settle(); err != nil {
			return nil, err
		}
		if ask := c.lengthen(addrs, least); ask != nil {
			return ask, nil
		}
	}
	// What is still in the way are continuous reads that were stopped and
	// after which the ECU identified itself, and there is nothing to
	// lengthen the read with. Over a link that keeps the answers in order,
	// they are settled.
	c.out = slices.DeleteFunc(c.out, func(s asked) bool { return s.kind == stoppedSettled })
	return addrs, nil
}

// lengthen returns addrs with as few further addresses (spare), and least
// at the fewest, as give the answer a size that no read in the ledger asked
// for. It returns nil where no size a request can hold is free, or where
// there are not enough addresses to add.
func (c *Client) lengthen(addrs []uint32, least int) []uint32 {
	for k := least; k <= maxExtra; k++ {
		if c.free(len(addrs), k) == 0 {
			continue
		}
		if k == 0 {
			return addrs
		}
		extra := c.spare(addrs, k)
		if len(extra) < k {
			return nil
		}
		return append(slices.Clip(addrs), extra...)
	}
	return nil
}

// spare returns up to k addresses to lengthen a read of addrs with: ones
// the ECU advertised at the first identification or has answered on this
// connection, that addrs does not name, lowest first.
func (c *Client) spare(addrs []uint32, k int) []uint32 {
	var out []uint32
	for _, a := range c.known {
		if len(out) == k {
			break
		}
		if !slices.Contains(addrs, a) {
			out = append(out, a)
		}
	}
	return out
}

// learn notes addresses that the ECU answers (spare).
func (c *Client) learn(addrs []uint32) {
	for _, a := range addrs {
		if i, found := slices.BinarySearch(c.known, a); !found {
			c.known = slices.Insert(c.known, i, a)
		}
	}
}

// settle asks the ECU to identify itself and waits until no answer to a
// read is open any more. The identification that arrives is attributed to
// the oldest identify request still in the ledger, so after requests to
// identify that went unanswered it can take more than one call. It returns
// nil only with nothing open.
//
// After an answer that nothing accounted for, the line must first fall
// quiet. Without that, an identification would settle nothing: the
// answers of a continuous read the client does not know of (one started
// by an earlier connection, whose stop failed) keep coming after it.
func (c *Client) settle() error {
	if err := c.drain(); err != nil {
		return err
	}
	if c.gone != nil {
		return c.gone
	}
	if !c.open() {
		return nil // what was open arrived while the line was being cleared
	}
	if c.unaccounted() {
		if err := c.lineQuiet(); err != nil {
			return err
		}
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
// wrote in part, may have reached the ECU all the same. With maxOut requests
// in the ledger, nothing is written.
func (c *Client) write(req []byte, e asked) error {
	if len(c.out) >= maxOut {
		return ErrUnanswered
	}
	if c.Trace != nil {
		c.Trace("tx", req)
	}
	e.from = c.rxBase + int64(len(c.rx))
	n, err := c.port.Write(req)
	c.out = append(c.out, e)
	if err != nil {
		return &PortError{Op: "write", Err: err}
	}
	if n != len(req) {
		return &PortError{Op: "write", Err: io.ErrShortWrite}
	}
	return nil
}

// take removes the first n bytes of rx.
func (c *Client) take(n int) {
	c.rx = c.rx[n:]
	c.rxBase += int64(n)
	if len(c.rx) == 0 {
		c.rx = nil
	}
}

// fill reads once from the port and keeps what came. The caller sets the
// time the read may wait.
func (c *Client) fill() (int, error) {
	var buf [256]byte
	n, err := c.port.Read(buf[:])
	c.rx = append(c.rx, buf[:n]...)
	if err != nil && err != io.EOF {
		return n, &PortError{Op: "read", Err: err}
	}
	return n, nil
}

// note takes account of a whole, undamaged frame from the ECU to the tool
// that begins at place at among the received bytes: an identification is
// compared with the one the session began with, and an answer is
// attributed with the ledger (arrivedAt).
func (c *Client) note(f []byte, at int64) (e asked, newest, ok bool) {
	if f[4] == respInit {
		c.checkIdent(f[5 : len(f)-1])
	}
	return c.arrivedAt(f[4], len(f)-6, at)
}

// passedOver takes a damaged frame f from the front of rx when it began
// before place from, where the request now waited for was written: it is
// not the answer to that request. Where its declared length reaches past
// from, it was cut short (a continuous read interrupted in the middle of
// an answer) and took in bytes that came after the request: those are
// kept. Otherwise nothing inside a damaged answer is read as another
// answer. It reports whether it took f.
func (c *Client) passedOver(f []byte, at, from int64) bool {
	switch {
	case at >= from:
		return false
	case from < at+int64(len(f)):
		c.take(int(from - at))
	case answerHeader(f):
		c.take(len(f))
	default:
		c.take(1)
	}
	return true
}

// ErrOtherECU is matched by the error of a client whose ECU identified
// itself, in the middle of the session, differently from the start of it:
// with another SSM id or ROM id, or other capabilities. What its memory
// holds then follows another layout, and nothing more is asked on that
// client.
var ErrOtherECU = errors.New("ssm: the ECU identified itself as another one")

type otherECU struct{ was, now []byte }

func (e *otherECU) Error() string {
	hex := func(p []byte) string { return strings.ReplaceAll(hexs(p), " ", "") }
	ssmWas, romWas := e.was[0:3], e.was[3:8]
	ssmNow, romNow := e.now[0:3], e.now[3:8]
	switch {
	case !bytes.Equal(romWas, romNow):
		return fmt.Sprintf("in the middle of the session the ECU identified itself as ROM id %s, and the session began with ROM id %s; nothing more is read on this connection", hex(romNow), hex(romWas))
	case !bytes.Equal(ssmWas, ssmNow):
		return fmt.Sprintf("in the middle of the session the ECU (ROM id %s) identified itself with SSM id %s, and the session began with SSM id %s; nothing more is read on this connection", hex(romNow), hex(ssmNow), hex(ssmWas))
	}
	return fmt.Sprintf("in the middle of the session the ECU (ROM id %s) reported other capabilities than at its start; nothing more is read on this connection", hex(romNow))
}

func (e *otherECU) Is(target error) bool { return target == ErrOtherECU }

// checkIdent compares an identification with the one the session began
// with. Another one ends the session (gone).
func (c *Client) checkIdent(p []byte) {
	if c.ident == nil || c.gone != nil || len(p) < identBytes || bytes.Equal(p, c.ident) {
		return
	}
	c.gone = &otherECU{was: c.ident, now: bytes.Clone(p)}
}

// ErrLineBusy is matched by the error of a request that was not written
// because answers kept arriving that no request of this connection asked
// for: the line did not fall quiet.
var ErrLineBusy = errors.New("ssm: answers keep arriving that no request of this connection asked for")

type lineBusy struct{ err error }

func (e *lineBusy) Error() string {
	return "answers keep arriving on the line that no request of this connection asked for, so nothing was sent: a continuous read may still be running (one an earlier connection could not stop, or one of another program). Switch the ignition off and on again before you connect (" + e.err.Error() + ")"
}

func (e *lineBusy) Is(target error) bool { return target == ErrLineBusy }
func (e *lineBusy) Unwrap() error        { return e.err }

// lineQuiet waits until nothing has arrived for openQuiet (at most twice
// that). What arrives meanwhile is kept and noted like every answer. Bytes
// that keep arriving count against the line only where one of them begins
// an answer from the ECU: others (an adapter's own) cannot be taken for a
// reading.
func (c *Client) lineQuiet() error {
	got, err := observeQuiet(c.port, min(openQuiet, c.quietWindow()))
	c.rx = append(c.rx, got...)
	c.leftovers()
	if c.gone != nil {
		return c.gone
	}
	var pe *PortError
	if err != nil && !errors.As(err, &pe) {
		if !bytes.Contains(got, []byte{header, toolAdr, ecuAddr}) {
			return nil
		}
		return &lineBusy{err}
	}
	return err
}

// ErrUnanswered means that so many requests have gone unanswered that
// nothing more is written on the connection (maxOut).
var ErrUnanswered = errors.New("ssm: so many requests went unanswered that nothing more is sent on this connection; connect again")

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
// than the noise does. Its size byte may be the damaged one, so the frame
// does not show which request it answered: the request stays in the
// ledger, and the one sent again asks for an answer of another size
// (prepare). A damaged frame that is not the expected answer ends nothing
// early: the answer may still come.
var ErrDamaged = errors.New("ssm: the ECU's answer arrived damaged (wrong checksum)")

// PortError is a failure of the serial port itself: it could not be written
// to or read from. That is another matter than an ECU that does not answer
// (ErrNoAnswer) or answers something else. A port that fails again and
// again is gone, an adapter unplugged or a Bluetooth connection lost, and
// nothing sent to it will come back.
type PortError struct {
	Op  string // "write", "read", or "read timeout" (the port refused the timeout a read needs)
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

// errTwice is the error for a read that names an address more than once.
var errTwice = errors.New("ssm: a read names an address twice; how the ECU answers that is not known, and nothing was sent")

// final reports whether an error ends what the client can do on this
// connection, so that a read is not tried again after it. A port that
// refused a read timeout is not asked again within the same reading: each
// try would put another request on the line whose answer cannot be read.
func final(err error) bool {
	var pe *PortError
	return errors.As(err, &pe) && (pe.Op == "write" || pe.Op == "read timeout") ||
		errors.Is(err, ErrOtherECU) || errors.Is(err, ErrLineBusy) || errors.Is(err, ErrUnanswered)
}

// read asks once for one byte from each of the addresses and returns them.
// A K-line is a single wire, so most interfaces echo what was sent; the
// reader therefore scans the incoming bytes for a frame addressed from the
// ECU to the tool and skips everything else, including its own echo.
//
// A try that got no answer leaves an answer that may still arrive, and the
// next try must not take it for its own: it asks for an answer of another
// size (prepare).
func (c *Client) read(addrs []uint32) ([]byte, error) {
	if c.gone != nil {
		return nil, c.gone
	}
	if c.stream != nil {
		return nil, errStreamActive
	}
	for i, a := range addrs {
		for _, b := range addrs[:i] {
			if a == b {
				return nil, errTwice
			}
		}
	}
	n := len(addrs)
	if _, err := addressRequest(addrs, false); err != nil {
		return nil, err
	}
	var last error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if err := c.drain(); err != nil {
			return nil, err
		}
		ask, err := c.prepare(addrs, 0)
		if err != nil {
			if final(err) {
				return nil, err
			}
			last = err
			continue
		}
		req, err := addressRequest(ask, false)
		if err != nil {
			return nil, err
		}
		if err := c.write(req, asked{kind: askedOnce, size: len(ask)}); err != nil {
			return nil, err
		}
		p, err := c.readAnswer(req, respRead, len(ask), false)
		if err == nil {
			c.learn(addrs)
			return p[:n], nil
		}
		if final(err) {
			return nil, err
		}
		last = err
	}
	return nil, last
}

// drain takes in what arrived since the last exchange. A whole answer
// among it is noted in the ledger, so that a late one no longer counts as
// on its way and one that nothing accounts for is not missed; the
// beginning of an answer whose rest has not arrived stays in rx.
//
// Where the port refuses the short read timeout drain needs (a driver can:
// on Windows, SetCommTimeouts), nothing is read, and the refusal is
// returned as an error of the port. The exchange that drain comes before
// does not begin then: a read would wait as long as the timeout set before
// allows.
func (c *Client) drain() error {
	if err := c.port.SetReadTimeout(15 * time.Millisecond); err != nil {
		return &PortError{Op: "read timeout", Err: err}
	}
	// A driver may return both bytes and an error. Account for those bytes
	// before returning the error, so a later request cannot claim them.
	var readErr error
	for i := 0; i < 8; i++ {
		var n int
		n, readErr = c.fill()
		if n == 0 || readErr != nil {
			break
		}
	}
	c.leftovers()
	if c.gone != nil {
		// A completed identification can end the connection during this
		// drain, including when its final bytes arrive with a driver error.
		return errors.Join(c.gone, readErr)
	}
	return readErr
}

// leftovers takes every whole frame at the front of rx and notes the
// answers among them: they answer requests written earlier.
func (c *Client) leftovers() {
	for len(c.rx) > 0 && c.gone == nil {
		at := c.rxBase
		f, rest, state := nextFrame(c.rx)
		if state == frameIncomplete {
			return
		}
		if state == frameBadChecksum && answerHeader(f) {
			// Nothing inside a damaged answer is read as another answer.
			c.take(len(f))
			continue
		}
		c.take(len(c.rx) - len(rest))
		if state != frameOK || f[1] != toolAdr || f[2] != ecuAddr {
			continue
		}
		if c.Trace != nil {
			c.Trace("late", f)
		}
		if _, _, ok := c.note(f, at); !ok && f[4] != respInit {
			c.stray()
		}
	}
}

// readAnswer waits for the answer to the request just written: to a read
// (want respRead) the answer with size data bytes, to identify (want
// respInit) an identification. Every whole answer from the ECU that arrives
// meanwhile is attributed with the ledger (arrivedAt). One to an earlier
// request is passed over, and so is one that began before the request was
// written. While a read is waited for, one that nothing accounts for ends
// the wait: an answer that followed it could be anyone's. While an
// identification is waited for, it is marked (stray) and the wait goes on.
// With settling set, an identification ends the wait only once no answer
// to a read is open.
func (c *Client) readAnswer(req []byte, want byte, size int, settling bool) ([]byte, error) {
	deadline := time.Now().Add(c.Timeout)
	// Nothing is read with a timeout the port refused (see drain): the
	// request is out, and its answer, if it comes, is a late one.
	if err := c.port.SetReadTimeout(60 * time.Millisecond); err != nil {
		return nil, &PortError{Op: "read timeout", Err: err}
	}
	damaged := false
	since := c.rxBase + int64(len(c.rx)) // where the request was written (write)
	for time.Now().Before(deadline) {
		n, err := c.fill()
		if err != nil {
			return nil, err
		}
		for len(c.rx) > 0 {
			if c.gone != nil {
				return nil, c.gone
			}
			at := c.rxBase
			f, rest, state := nextFrame(c.rx)
			if state == frameIncomplete {
				// A spurious length in junk must not hide a good reply later in
				// this read. Preserve a partial answer that a request in the
				// ledger accounts for, and the exact request echo.
				b := c.rx
				if len(b) >= 5 && !c.accounts(b) && !bytes.HasPrefix(req, b) {
					if want == respRead && answerHeader(b) && b[4] != respInit {
						err := c.astray(b[:5], size)
						c.take(1)
						return nil, err
					}
					c.take(1)
					continue
				}
				break
			}
			if state == frameBadChecksum {
				if c.passedOver(f, at, since) {
					continue
				}
				if c.accounts(f) {
					// The answer waited for, damaged; or a late answer to an
					// earlier request, damaged: that one is passed over whole.
					if expectedReply(f, want, size) {
						damaged = true
					}
					rest = c.rx[len(f):]
					// A truncated answer can borrow bytes from the next header.
					// Recover a frame that crosses that boundary, never one
					// embedded entirely within the damaged answer's data.
					if len(rest) > 0 && rest[0] != header {
						for i := 1; i < len(f); i++ {
							next := c.rx[i:]
							if c.accounts(next) && i+5+int(next[3]) > len(f) {
								rest = next
								break
							}
						}
					}
				}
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
			_, newest, ok := c.note(f, at)
			if c.gone != nil {
				return nil, c.gone
			}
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
			case f[4] == respInit:
				// An identification nobody waits for cannot be taken for
				// the answer to a read.
			case want == respInit:
				// It cannot be taken for the identification waited for.
				// What it was is unknown, and so is what else may come.
				c.stray()
			default:
				return nil, c.astray(f, size)
			}
		}
		if damaged && (len(c.rx) == 0 || n == 0) {
			return nil, c.gotDamaged(want, size)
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
// damaged. Its size byte may be the damaged byte, and then the frame was
// another one: nothing is taken as settled by it, and the request stays in
// the ledger. The request written again asks for an answer of another size
// (prepare).
func (c *Client) gotDamaged(want byte, size int) error {
	return ErrDamaged
}

// answerHeader reports whether b begins like a frame from the ECU to the
// tool that carries a command.
func answerHeader(b []byte) bool {
	return len(b) >= 5 && b[0] == header && b[1] == toolAdr && b[2] == ecuAddr && b[3] != 0
}

// accounts reports whether b begins like an answer that a request in the
// ledger accounts for, as arrivedAt attributes them: the answer to a read
// of a size that was asked for (a continuous read that was stopped
// included), or an identification while one is open. It looks at the
// header and the declared size only.
func (c *Client) accounts(b []byte) bool {
	if !answerHeader(b) {
		return false
	}
	n := int(b[3]) - 1
	for _, s := range c.out {
		switch {
		case s.kind == askedIdent:
			if b[4] == respInit && n >= identBytes {
				return true
			}
		case s.read():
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

// Init asks the ECU to identify itself. Before the first request of the
// connection the line must be quiet (lineQuiet): answers that arrive with
// nothing asked belong to a continuous read that is still running, and
// any read of the same size would take them for its own. The first
// identification is what the rest of the session is compared with
// (ErrOtherECU), and the values it advertises are noted: a read can be
// lengthened with their addresses (spare).
func (c *Client) Init() (*ECUInfo, error) {
	if c.gone != nil {
		return nil, c.gone
	}
	if c.stream != nil {
		return nil, errStreamActive
	}
	if !c.began {
		if err := c.lineQuiet(); err != nil {
			return nil, err
		}
		c.began = true
	}
	req := frame(cmdInit)
	var p []byte
	for attempt := 0; ; attempt++ {
		if err := c.drain(); err != nil {
			return nil, err
		}
		if c.gone != nil {
			return nil, c.gone
		}
		err := c.write(req, asked{kind: askedIdent})
		if err != nil {
			return nil, err
		}
		// An identification has identBytes at least (arrivedAt).
		if p, err = c.readAnswer(req, respInit, 0, false); err == nil {
			break
		}
		if final(err) || attempt >= c.Retries {
			return nil, err
		}
	}
	if c.ident == nil {
		c.ident = bytes.Clone(p)
		for _, q := range Available(&ECUInfo{Caps: p[8:]}, false) {
			for b := 0; b < q.Size; b++ {
				c.learn([]uint32{q.Addr + uint32(b)})
			}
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
