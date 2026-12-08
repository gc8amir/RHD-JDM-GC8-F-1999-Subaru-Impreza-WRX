package server

import (
	"errors"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// A wideband controller on a second serial port.
//
// The owner's AEM 30-0310 sends its reading on a serial line of its own
// (see wideband_port.go). Once the owner starts it here, the program reads
// that line on its own port while the link to the ECU runs, and shows the
// reading on the Live screen. It does not record it, and it does not count
// as a measured mixture anywhere. Nothing is sent to that port.
//
// What AEM's manual does not say is not assumed: how often the controller
// sends, what it sends while its sensor warms up or has a fault, how it
// writes a number, and the electrical level of the line. A line is taken
// only when it is a plain decimal number within the controller's range in
// the unit the owner set; anything else is counted as rejected, and the
// last such line is shown.
//
// From Start until its reading has ended, also while the port is lost and
// being opened again, and after Stop until the port it had open is closed,
// the controller holds its port: the link to the ECU does not open it
// (Connect, "Find the tuner", bringing a lost link back), and it is not
// chosen as the tuner's port. The other way round, the controller is not
// started on the port of a link to the ECU that is connecting, up or being
// brought back, on a port still being opened or closed for the ECU, nor
// while "Find the tuner" asks the ports.

// The units the controller can be set to send.
const (
	unitLambda = "lambda"
	unitAFR    = "afr"
)

// aemStoich is the stoichiometric air-fuel ratio AEM's manual gives for the
// 30-0310 (document 10-0310): its lambda is its AFR divided by this. It is
// not logdata.StoichAFR, which is for the columns of logs.
const aemStoich = 14.65

// The states of the controller, as the status gives them.
const (
	wbStarting = "starting"      // the port is being opened, or was opened less than 2 s ago and no line has been taken since
	wbReading  = "reading"       // a line was taken in the last 2 s
	wbNoValid  = "no valid line" // bytes arrived in the last 2 s, and no line was taken
	wbQuiet    = "quiet"         // nothing arrived in the last 2 s
	wbLost     = "lost"          // the port could not be opened, or reading it failed; it is opened again after a wait
	wbStopped  = "stopped"       // stopped by the owner, or when the program closed
)

const (
	// controllerReadTimeout is the longest one read of the port waits.
	controllerReadTimeout = 250 * time.Millisecond
	// controllerWindow is the time the states look back over.
	controllerWindow = 2 * time.Second
	// controllerSendEvery is the shortest time between two sendings of the
	// controller's status to the page for a new reading or count; a
	// change of state or note is sent at once.
	controllerSendEvery = 100 * time.Millisecond
	// maxControllerLine is the longest line taken, counted with its LF.
	// Once that many bytes have come without an LF, the line is rejected
	// and what follows of it, up to the next LF, is dropped.
	maxControllerLine = 32
)

// defaultControllerDelays are the waits before each attempt to open the
// port of a controller that was lost; the last one is repeated.
var defaultControllerDelays = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second}

// controllerDelay is the wait before the attempt that follows the i-th
// failed one in a row (from 0).
func (sv *Server) controllerDelay(i int) time.Duration {
	d := sv.cfg.ControllerRetryDelays
	if len(d) == 0 {
		d = defaultControllerDelays
	}
	if i >= len(d) {
		return d[len(d)-1]
	}
	return d[i]
}

// controllerRange is the range of readings in one unit, as AEM's manual
// gives it. Both ends are taken, and flagged: a controller may sit at an
// end while it is not reading. loEnd and hiEnd are the ends as floats.
type controllerRange struct {
	lo, hi         *big.Rat
	loEnd, hiEnd   float64
	loText, hiText string
}

func rangeOf(lo, hi string) controllerRange {
	l, _ := new(big.Rat).SetString(lo)
	h, _ := new(big.Rat).SetString(hi)
	loEnd, _ := l.Float64()
	hiEnd, _ := h.Float64()
	return controllerRange{lo: l, hi: h, loEnd: loEnd, hiEnd: hiEnd, loText: lo, hiText: hi}
}

var controllerRanges = map[string]controllerRange{
	unitLambda: rangeOf("0.55", "2.00"),
	unitAFR:    rangeOf("8.0", "20.0"),
}

// unitName is how a unit is written in a message.
func unitName(unit string) string {
	if unit == unitAFR {
		return "AFR"
	}
	return "lambda"
}

// plainDecimal says whether s is digits, optionally followed by one dot and
// more digits: no sign, no exponent, no comma, nothing else.
func plainDecimal(s string) bool {
	before, after, dot := 0, 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case '0' <= c && c <= '9':
			if dot {
				after++
			} else {
				before++
			}
		case c == '.' && !dot:
			dot = true
		default:
			return false
		}
	}
	return before > 0 && (!dot || after > 0)
}

// readControllerValue reads one line of the controller (what came before
// its LF): one CR at its end is dropped, then the spaces and tabs around
// it. ok is set only for a plain decimal number within the range of unit;
// atEnd says that its value is one of the two ends of that range: the
// number is an end, or it is so close to one that it is read as that end
// (1.99999999999999999999999 lambda is read as 2). A number is compared
// with the range as it is written, not as a float.
func readControllerValue(line []byte, unit string) (v float64, atEnd, ok bool) {
	if n := len(line); n > 0 && line[n-1] == '\r' {
		line = line[:n-1]
	}
	s := strings.Trim(string(line), " \t")
	rg, known := controllerRanges[unit]
	if !known || !plainDecimal(s) {
		return 0, false, false
	}
	r, good := new(big.Rat).SetString(s)
	if !good {
		return 0, false, false
	}
	lo, hi := r.Cmp(rg.lo), r.Cmp(rg.hi)
	if lo < 0 || hi > 0 {
		return 0, false, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false, false
	}
	return v, v == rg.loEnd || v == rg.hiEnd, true
}

// shownRejected is a rejected line as the status shows it: without control
// characters, and cut to 32 characters.
func shownRejected(line []byte) string {
	var out []rune
	for _, r := range string(line) {
		if unicode.IsControl(r) {
			continue
		}
		if len(out) == maxControllerLine {
			break
		}
		out = append(out, r)
	}
	return string(out)
}

// controllerLine is one line of the controller: what came before its LF,
// or, for a line too long, the first 32 bytes of it.
type controllerLine struct {
	text []byte
	long bool
}

// lineSplitter cuts what the controller sends into lines at each LF.
type lineSplitter struct {
	skip bool // what comes up to the next LF is dropped
	line []byte
}

// restart is called after every opening of the port: what comes before
// the first LF is dropped, as that line may have begun before the port was
// opened.
func (s *lineSplitter) restart() {
	s.skip = true
	s.line = s.line[:0]
}

// feed takes what one read gave and returns the lines it completed.
func (s *lineSplitter) feed(b []byte) []controllerLine {
	var out []controllerLine
	for _, c := range b {
		if c == '\n' {
			if !s.skip {
				out = append(out, controllerLine{text: append([]byte(nil), s.line...)})
			}
			s.skip = false
			s.line = s.line[:0]
			continue
		}
		if s.skip {
			continue
		}
		s.line = append(s.line, c)
		if len(s.line) == maxControllerLine {
			out = append(out, controllerLine{text: append([]byte(nil), s.line...), long: true})
			s.skip = true
			s.line = s.line[:0]
		}
	}
	return out
}

// usbIdentity is what the port list said of a USB serial port: its vendor
// and product ids and its serial number. A port the list said none of
// this about has none.
type usbIdentity struct {
	VID    string `json:"vid,omitempty"`
	PID    string `json:"pid,omitempty"`
	Serial string `json:"serial,omitempty"`
}

func (u usbIdentity) known() bool { return u.VID != "" || u.PID != "" || u.Serial != "" }

// same says whether u and o name the same device.
func (u usbIdentity) same(o usbIdentity) bool {
	return strings.EqualFold(u.VID, o.VID) && strings.EqualFold(u.PID, o.PID) && u.Serial == o.Serial
}

func (u usbIdentity) String() string {
	if !u.known() {
		return "a port the list gave no USB details for"
	}
	s := fmt.Sprintf("USB %s:%s", u.VID, u.PID)
	if u.Serial == "" {
		return s + ", without a serial number"
	}
	return s + ", serial number " + u.Serial
}

// wideband is a controller started by the owner, with the state of its
// reading. One is kept in live.wb from its Start on, also once it has been
// stopped (its status then says so), until another one is started. It is
// in live.wbHolding, and holds its port, from its Start until its reading
// has ended (done).
type wideband struct {
	port string      // as the owner named it
	key  string      // portKey(port)
	unit string      // unitLambda or unitAFR
	usb  usbIdentity // what the port list said of the port at Start
	stop chan struct{}
	// done is closed once the reader and its clock have ended and the port
	// they had open is closed.
	done     chan struct{}
	stopOnce sync.Once

	// started is set from Start until Stop, or until a fault in the
	// program ended the reading. It is guarded by live.mu. The port is
	// held longer: until done is closed (see live.wbHolding).
	started bool

	// sendMu makes the changes to the status one at a time, each together
	// with what it sends to the page, so that the page gets them in order.
	sendMu sync.Mutex
	// mu guards what follows. live.mu may be held when it is taken, never
	// the other way round.
	mu    sync.Mutex
	state string
	note  string
	ended bool // stopped: nothing changes any more, but that its port is let go
	// released is set once the controller has let go of its port (see
	// letGo). Its status says that it was stopped before that, and still
	// holds its port, with closing.
	released bool
	// closePort closes the port that is open, once; nil when none is.
	closePort func()
	// openedAt is when the port that is open was opened, zero while none
	// is. lastBytes and lastValid are when the last bytes arrived on it and
	// when the last line was taken from it.
	openedAt, lastBytes, lastValid time.Time
	// The last line taken, from whichever opening of the port: its value,
	// whether it is an end of the range, and when the read that completed
	// it returned.
	has    bool
	value  float64
	atEnd  bool
	at     time.Time
	counts struct{ accepted, rejected int }
	// lastRejected is the last line rejected, as shownRejected gives it.
	lastRejected string
	dirty        bool      // a reading or a count changed since the status was last sent
	sentAt       time.Time // when the status was last sent
	seq          uint64
}

// widebandStatus is what the status of the live link says of the
// controller, and what a "wideband" event carries.
type widebandStatus struct {
	State string `json:"state"`
	Port  string `json:"port"`
	Unit  string `json:"unit"`
	// Value is the last line taken, in the unit set; Lambda is the same
	// reading as lambda (for AFR, the value divided by 14.65). Both are
	// absent until a line has been taken.
	Value  *float64 `json:"value,omitempty"`
	Lambda *float64 `json:"lambda,omitempty"`
	// AtEnd says that the value is one of the ends of the range.
	AtEnd bool `json:"atEnd"`
	// At is when the read that completed the line of the value returned,
	// by the computer's clock, with the offset of its time zone.
	At           string `json:"at,omitempty"`
	Accepted     int    `json:"accepted"`
	Rejected     int    `json:"rejected"`
	LastRejected string `json:"lastRejected,omitempty"`
	Note         string `json:"note,omitempty"`
	// Closing says that the controller is stopped and still holds its port:
	// an opening of it, its reading or its closing has not ended yet (see
	// letGo).
	Closing bool `json:"closing,omitempty"`
	// Seq grows with every change. Of two statuses of the controller, the
	// one with the larger Seq is the later one, whichever arrived last.
	Seq uint64 `json:"seq"`
}

func newWideband(port, unit string, usb usbIdentity) *wideband {
	return &wideband{port: port, key: portKey(port), unit: unit, usb: usb, stop: make(chan struct{}), done: make(chan struct{}),
		state: wbStarting, note: fmt.Sprintf("Opening %s.", port)}
}

// view is the status of the controller now.
func (w *wideband) view() *widebandStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.viewLocked()
}

func (w *wideband) viewLocked() *widebandStatus {
	v := &widebandStatus{State: w.state, Port: w.port, Unit: w.unit, Accepted: w.counts.accepted, Rejected: w.counts.rejected,
		LastRejected: w.lastRejected, Note: w.note, Closing: w.ended && !w.released, Seq: w.seq}
	if w.has {
		value, lambda := w.value, w.value
		if w.unit == unitAFR {
			lambda = w.value / aemStoich
		}
		v.Value, v.Lambda, v.AtEnd, v.At = &value, &lambda, w.atEnd, w.at.Format(startedAtLayout)
	}
	return v
}

// evaluateLocked works out, for a port that is open, which of starting,
// reading, no valid line and quiet the controller is in at now, with the
// note that goes with it. While no port is open (it is being opened, or
// it was lost) the state is the one it was given.
func (w *wideband) evaluateLocked(now time.Time) {
	if w.openedAt.IsZero() {
		return
	}
	switch {
	case !w.lastValid.IsZero() && now.Sub(w.lastValid) < controllerWindow:
		w.state, w.note = wbReading, ""
	case w.lastValid.IsZero() && now.Sub(w.openedAt) < controllerWindow:
		w.state, w.note = wbStarting, fmt.Sprintf("%s is open. What came before the first line end is dropped, as that line may have begun before the port was opened.", w.port)
	case !w.lastBytes.IsZero() && now.Sub(w.lastBytes) < controllerWindow:
		rg := controllerRanges[w.unit]
		w.state, w.note = wbNoValid, fmt.Sprintf("Bytes arrive on %s, but no line of the last %g s was a number from %s to %s (%s, as set here). Check that the controller is set to send %s, and that this is its port.",
			w.port, controllerWindow.Seconds(), rg.loText, rg.hiText, unitName(w.unit), unitName(w.unit))
	default:
		w.state, w.note = wbQuiet, fmt.Sprintf("Nothing has arrived on %s in the last %g s. Check that the controller has power and that its serial output is wired to this port.", w.port, controllerWindow.Seconds())
	}
}

// takeLocked counts one line of the controller, completed by a read that
// returned at at.
func (w *wideband) takeLocked(line controllerLine, at time.Time) {
	if !line.long {
		if v, atEnd, ok := readControllerValue(line.text, w.unit); ok {
			w.counts.accepted++
			w.has, w.value, w.atEnd, w.at, w.lastValid = true, v, atEnd, at, at
			return
		}
	}
	w.counts.rejected++
	w.lastRejected = shownRejected(line.text)
}

// changeController applies f to the controller with it locked, unless it
// has been stopped, and sends the page its status as it is then: at once
// when the state or the note changed, or when f says so; otherwise, when
// a reading or a count changed, once 100 ms have passed since it was last
// sent (the clock sends what is left).
func (sv *Server) changeController(w *wideband, f func(now time.Time) (send bool)) {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	if v := w.change(f, sv.live.nextSeq); v != nil {
		sv.live.publish("wideband", v)
	}
}

func (w *wideband) change(f func(now time.Time) bool, seq func() uint64) *widebandStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return nil
	}
	now := time.Now()
	state, note := w.state, w.note
	send := f(now)
	w.evaluateLocked(now)
	w.seq = seq()
	if w.state != state || w.note != note {
		send = true
	}
	if !send && (!w.dirty || now.Sub(w.sentAt) < controllerSendEvery) {
		return nil
	}
	w.dirty, w.sentAt = false, now
	return w.viewLocked()
}

// attach gives the controller the way to close the port the reader has
// opened, unless it has been stopped meanwhile (false: the reader closes
// the port itself).
func (w *wideband) attach(closeNow func()) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	select {
	case <-w.stop:
		return false
	default:
	}
	w.closePort = closeNow
	return true
}

func (w *wideband) detach() {
	w.mu.Lock()
	w.closePort = nil
	w.mu.Unlock()
}

// closeOpen closes the port that is open, if one is, and returns once it
// is closed.
func (w *wideband) closeOpen() {
	w.mu.Lock()
	closePort := w.closePort
	w.mu.Unlock()
	if closePort != nil {
		closePort()
	}
}

// halt stops the reader: no attempt to open the port begins after it (the
// reader looks at stop with mu held, as it changes the state to starting;
// see runController), and the port that is open is closed on the side, so
// that a read waiting on it returns.
func (w *wideband) halt() {
	w.mu.Lock()
	w.stopOnce.Do(func() { close(w.stop) })
	closePort := w.closePort
	w.mu.Unlock()
	if closePort != nil {
		go closePort()
	}
}

// nextSeq is the next number for the status of a controller.
func (l *live) nextSeq() uint64 { return l.wbSeq.Add(1) }

// controllerOnLocked is the wideband controller that holds port, nil when
// none does. One that was stopped holds its port until its reading has
// ended (see runController); a controller is not started on a port another
// one still holds, so at most one holds a port. The caller holds l.mu.
func (l *live) controllerOnLocked(port string) *wideband {
	if port == "" {
		return nil
	}
	key := portKey(port)
	for w := range l.wbHolding {
		if w.key == key {
			return w
		}
	}
	return nil
}

// controllerHoldsLocked says whether a wideband controller holds port. The
// caller holds l.mu.
func (l *live) controllerHoldsLocked(port string) bool { return l.controllerOnLocked(port) != nil }

// controllerHolds says whether a wideband controller holds port.
func (l *live) controllerHolds(port string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.controllerHoldsLocked(port)
}

// holdWordsLocked says how w holds its port, in words that follow the name
// of the port in a message. One that was stopped holds it until an opening
// that had not come back, its reading and the closing of the port have
// ended. The caller holds live.mu.
func (w *wideband) holdWordsLocked() string {
	if w.started {
		return "is the port of the wideband controller, which is started on it"
	}
	return "is still being opened or closed for the wideband controller, which was stopped"
}

// heldLocked says how a wideband controller holds port, in words that
// follow the name of the port in a message; "" when none holds it. The
// caller holds l.mu.
func (l *live) heldLocked(port string) string {
	if w := l.controllerOnLocked(port); w != nil {
		return w.holdWordsLocked()
	}
	return ""
}

// held is heldLocked for a caller that does not hold l.mu.
func (l *live) held(port string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.heldLocked(port)
}

// heldKeys is the keys (portKey) of the ports the wideband controllers
// hold.
func (l *live) heldKeys() map[string]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]bool{}
	for w := range l.wbHolding {
		out[w.key] = true
	}
	return out
}

// letGo ends the hold of w on its port, once its reading has ended and the
// port it had open is closed. Where w was stopped before that, its status
// said that it still held its port (closing): while w is still the
// controller the status of the link gives, its status is sent again,
// without that, so that the page lists the ports again. Its number is
// taken with l.mu held while l.wb is w. A controller started later is put
// in l.wb with l.mu held before its first status takes a number (see
// startController), so this status has the smaller number, and the page,
// which keeps the status with the larger one, never shows it in place of a
// status of that controller. It is not sent under sendMu: where it reaches
// the page before the status that said stopped, the page keeps it all the
// same, by its number.
func (l *live) letGo(w *wideband) {
	l.mu.Lock()
	delete(l.wbHolding, w)
	v := w.release(l.wb == w, l.nextSeq)
	l.mu.Unlock()
	if v != nil {
		l.publish("wideband", v)
	}
}

// release notes that w has let go of its port. Where w had been stopped by
// then, and shown says that it is the controller the status of the link
// gives, it returns the status of w to send, with a new number. The caller
// holds live.mu.
func (w *wideband) release(shown bool, seq func() uint64) *widebandStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.released = true
	if !w.ended || !shown {
		return nil
	}
	w.seq = seq()
	return w.viewLocked()
}

// linkOnLocked says how the link to the ECU is on the port with key while
// it is connecting, up or being brought back; "" when it is not on that
// port. The port the status names is the one being connected or up, and,
// while the link is being brought back, the one the last attempt was made
// on; besides it, a link being brought back is on the port it was lost on
// and on the one its attempt opens or is to open. The caller holds l.mu.
func (l *live) linkOnLocked(key string) string {
	var how string
	switch l.st.State {
	case "connecting":
		how = "is connecting"
	case "on", "silent":
		how = "is up"
	case "reconnecting":
		how = "is being brought back"
	default:
		return ""
	}
	ports := []string{l.st.Port}
	if l.hold != nil {
		ports = append(ports, l.hold.req.Port, l.hold.port)
	}
	for _, p := range ports {
		if p != "" && portKey(p) == key {
			return how
		}
	}
	return ""
}

// connectRefusal is what Connect says on a port a wideband controller
// holds; "" when none holds it.
func (l *live) connectRefusal(port string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.controllerOnLocked(port)
	if w == nil {
		return ""
	}
	then := "Connect again once that has ended."
	if w.started {
		then = "Choose the tuner's port, or stop the wideband controller first."
	}
	return fmt.Sprintf("%s %s. Nothing was opened or sent, and a link to the ECU that is up goes on as it was. %s", port, w.holdWordsLocked(), then)
}

// widebandRequest is what the page sends to start the controller.
type widebandRequest struct {
	Port string `json:"port"`
	Unit string `json:"unit"` // what the controller is set to send: "lambda" or "afr"
}

// startController starts reading the wideband controller on the port the
// request names, and keeps that port, the unit and the USB identity the
// port list gives for the port for next time.
func (sv *Server) startController(req widebandRequest) error {
	port, unit := strings.TrimSpace(req.Port), strings.TrimSpace(req.Unit)
	switch {
	case port == "":
		return errors.New("Choose the port the wideband controller is on.")
	case unit != unitLambda && unit != unitAFR:
		return errors.New("Say what the controller is set to send: lambda or AFR.")
	case portKey(port) == portKey(SimPort):
		return errors.New("The simulated car is not a serial port: no wideband controller can be read there.")
	}
	// "Find the tuner" holds linkMu while it asks the ports. A Start that
	// comes while it does is refused, not held up until it has finished;
	// one that was already waiting for linkMu when a search began waits
	// for that search and is refused then. finding is set before searches
	// counts the search, so a search counted before the first look at the
	// count is seen as running by the look at finding that follows it.
	searches := sv.searches.Load()
	finding := errors.New("\"Find the tuner\" is asking every serial port the wideband controller does not hold for the ECU's identification. Start the wideband controller once it has finished.")
	if sv.finding.Load() {
		return finding
	}
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	if sv.searches.Load() != searches {
		return finding
	}
	select {
	case <-sv.done:
		return errors.New("The program is closing.")
	default:
	}
	w := newWideband(port, unit, usbIdentity{})
	for _, p := range sv.listPorts() {
		if !p.Sim && portKey(p.Name) == w.key {
			w.usb = p.usbID()
			break
		}
	}
	l := sv.live
	l.mu.Lock()
	if old := l.wb; old != nil && old.started {
		l.mu.Unlock()
		return fmt.Errorf("The wideband controller is already started on %s. Stop it first.", old.port)
	}
	if how := l.linkOnLocked(w.key); how != "" {
		l.mu.Unlock()
		return fmt.Errorf("The link to the ECU %s on %s, so the wideband controller is not started there. Choose the controller's own port.", how, port)
	}
	if by := l.ecuOpeningOn(w.key); by != "" {
		l.mu.Unlock()
		return fmt.Errorf("%s is still being opened or closed %s. Start the wideband controller once that has ended.", port, by)
	}
	if l.controllerHoldsLocked(port) {
		l.mu.Unlock()
		return fmt.Errorf("%s is still being opened or closed for the wideband controller, which was stopped. Start it there once that has ended.", port)
	}
	w.started = true
	l.wbHolding[w] = true
	l.wb = w
	l.mu.Unlock()
	sv.rememberController(port, unit, w.usb)
	sv.changeController(w, func(time.Time) bool { return true })
	go sv.runController(w)
	return nil
}

// stopController stops the wideband controller, if one is started: its
// reader ends and its port is closed. It waits for that as long as
// Disconnect waits for the link's reader. Where the reading has not ended
// by then, the controller holds its port until it has (see runController),
// and its status says so meanwhile (closing; see letGo).
func (sv *Server) stopController() {
	sv.linkMu.Lock()
	defer sv.linkMu.Unlock()
	l := sv.live
	l.mu.Lock()
	w := l.wb
	if w == nil || !w.started {
		l.mu.Unlock()
		return
	}
	l.mu.Unlock()
	w.halt()
	note := ""
	select {
	case <-w.done:
	case <-time.After(sv.cfg.LinkWait):
		note = fmt.Sprintf("The reading of %s had not ended %g s after Stop: the port is closed as soon as the operating system lets go of it, and nothing more is read from it.", w.port, sv.cfg.LinkWait.Seconds())
	}
	l.mu.Lock()
	w.started = false
	l.mu.Unlock()
	sv.changeController(w, func(time.Time) bool {
		w.state, w.note, w.ended, w.openedAt = wbStopped, note, true, time.Time{}
		return true
	})
}

// controllerFault ends the reading of a controller after a fault in the
// program: the port is closed, the controller is no longer started, and its
// status says what happened. It holds its port until its reading has ended
// (see runController), and its status says so meanwhile (closing; see
// letGo). The controller is no longer started from the moment that status
// takes its number: both are done with l.mu held, while l.wb is w, as the
// status sent on letting go is (see letGo). A controller started later is
// put in l.wb with l.mu held, once w is no longer started, before its first
// status takes a number (see startController), so that status has the
// larger number, and the page, which keeps the status with the larger one,
// never shows the stopped status of w in its place. Where l.wb is another
// controller by then, w's own state is changed and nothing is sent.
func (sv *Server) controllerFault(w *wideband, v any) {
	log.Printf("internal error while reading the wideband controller: %v\n%s", v, debug.Stack())
	w.halt()
	note := fmt.Sprintf("Reading the wideband controller stopped because of an internal error (%v). That is a defect in gc8tune. %s is closed as soon as the operating system lets go of it; start the controller again to read it.", v, w.port)
	l := sv.live
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	l.mu.Lock()
	w.started = false
	st := w.fault(note, l.wb == w, l.nextSeq)
	l.mu.Unlock()
	if st != nil {
		l.publish("wideband", st)
	}
}

// fault notes that a fault in the program ended the reading of w: unless w
// was stopped before, its state is stopped from then on, with note. Where
// shown says that w is the controller the status of the link gives, it
// returns the status of w to send, with a new number. The caller holds
// live.mu.
func (w *wideband) fault(note string, shown bool, seq func() uint64) *widebandStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ended {
		return nil
	}
	w.state, w.note, w.ended, w.openedAt = wbStopped, note, true, time.Time{}
	if !shown {
		return nil
	}
	w.seq = seq()
	return w.viewLocked()
}

// controllerFailure is a port of the controller that stopped working.
type controllerFailure struct {
	timeout bool // its read timeout could not be set
	err     error
}

// runController reads the controller until it is stopped. A port that
// cannot be opened, or on which a read fails, is closed and opened again
// after a wait (controllerDelay). Where the port list gave a USB identity
// for the port at Start, the port is opened again only while the list
// gives the same one; otherwise it is opened again by its name. Once it
// has ended, with its clock, and the port it had open is closed, the
// controller lets go of its port.
func (sv *Server) runController(w *wideband) {
	readerDone, clockDone := make(chan struct{}), make(chan struct{})
	go sv.controllerClock(w, readerDone, clockDone)
	defer func() {
		close(readerDone)
		<-clockDone
		sv.live.letGo(w)
		close(w.done)
	}()
	// After a fault, the status says stopped, and that the controller still
	// holds its port (closing), before the port is closed: the operating
	// system can hold the closing up. The controller lets go of its port
	// once it is closed.
	defer func() {
		if v := recover(); v != nil {
			sv.controllerFault(w, v)
			w.closeOpen()
		}
	}()
	failures := 0
	// lost says why the port is not read now and waits before the next
	// attempt. It reports false when the controller was stopped meanwhile.
	lost := func(why func(next string) string) bool {
		failures++
		delay := sv.controllerDelay(failures - 1)
		sv.changeController(w, func(time.Time) bool {
			w.state, w.note, w.openedAt = wbLost, why(fmt.Sprintf("%g s", delay.Seconds())), time.Time{}
			return true
		})
		t := time.NewTimer(delay)
		defer t.Stop()
		select {
		case <-w.stop:
			return false
		case <-t.C:
			return true
		}
	}
	var split lineSplitter
	buf := make([]byte, 256)
	for attempt := 0; ; attempt++ {
		select {
		case <-w.stop:
			return
		default:
		}
		if attempt > 0 && w.usb.known() {
			if why := sv.controllerListed(w); why != "" {
				if !lost(func(next string) string { return why + " This is looked at again in " + next + "." }) {
					return
				}
				continue
			}
		}
		// No attempt begins once the controller has been stopped: that is
		// looked at with the controller locked, in the step that changes
		// its state to starting, and halt closes stop with it locked.
		begin := false
		sv.changeController(w, func(time.Time) bool {
			select {
			case <-w.stop:
				return false
			default:
			}
			begin = true
			w.state, w.note, w.openedAt = wbStarting, fmt.Sprintf("Opening %s.", w.port), time.Time{}
			return false
		})
		if !begin {
			return
		}
		p, err := sv.cfg.OpenController(w.port)
		if err != nil {
			select {
			case <-w.stop:
				return
			default:
			}
			if !lost(func(next string) string {
				return fmt.Sprintf("%s could not be opened (%s). It is tried again in %s.", w.port, openReason(err), next)
			}) {
				return
			}
			continue
		}
		closeNow := sync.OnceFunc(func() { p.Close() })
		if !w.attach(closeNow) {
			closeNow()
			return
		}
		readOK, fault := sv.readController(w, p, &split, buf)
		closeNow()
		w.detach()
		if fault == nil {
			return
		}
		if readOK {
			failures = 0
		}
		if !lost(func(next string) string {
			if fault.timeout {
				return fmt.Sprintf("%s opened, but its read timeout could not be set (%v), so it is not read. It was closed, and it is opened again in %s.", w.port, fault.err, next)
			}
			return fmt.Sprintf("Reading %s failed (%v). The port was closed, and it is opened again in %s.", w.port, fault.err, next)
		}) {
			return
		}
	}
}

// readController reads an open port of the controller until the controller
// is stopped (nil) or the port fails. readOK says whether a read returned
// without an error. Every line a read completes is given the time at which
// that read returned: the lines one read completes share it.
func (sv *Server) readController(w *wideband, p controllerPort, split *lineSplitter, buf []byte) (readOK bool, fault *controllerFailure) {
	if err := p.SetReadTimeout(controllerReadTimeout); err != nil {
		return false, &controllerFailure{timeout: true, err: err}
	}
	split.restart()
	sv.changeController(w, func(now time.Time) bool {
		w.openedAt, w.lastBytes, w.lastValid = now, time.Time{}, time.Time{}
		return false
	})
	for {
		n, err := p.Read(buf)
		at := time.Now()
		select {
		case <-w.stop:
			return readOK, nil
		default:
		}
		if n > 0 {
			lines := split.feed(buf[:n])
			sv.changeController(w, func(time.Time) bool {
				w.lastBytes, w.dirty = at, true
				for _, line := range lines {
					w.takeLocked(line, at)
				}
				return false
			})
		}
		if err != nil {
			return readOK, &controllerFailure{err: err}
		}
		readOK = true
	}
}

// controllerClock looks at the time while the reader runs, so that the
// state follows it also while a read waits, and sends what is left to send
// of the status.
func (sv *Server) controllerClock(w *wideband, readerDone <-chan struct{}, clockDone chan<- struct{}) {
	defer close(clockDone)
	defer func() {
		if v := recover(); v != nil {
			sv.controllerFault(w, v)
		}
	}()
	t := time.NewTicker(controllerSendEvery)
	defer t.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-readerDone:
			return
		case <-t.C:
			if sv.cfg.controllerTick != nil {
				sv.cfg.controllerTick()
			}
			sv.changeController(w, func(time.Time) bool { return false })
		}
	}
}

// controllerListed says why the port of a controller that was lost is not
// opened again now; "" when it is to be opened. It is asked only where the
// port list gave a USB identity for the port at Start: the port is opened
// again only while the list gives the same one for it.
func (sv *Server) controllerListed(w *wideband) string {
	for _, p := range sv.listPorts() {
		if p.Sim || portKey(p.Name) != w.key {
			continue
		}
		now := p.usbID()
		if now.same(w.usb) {
			return ""
		}
		return fmt.Sprintf("%s is now listed as %s, not as %s, as it was when the controller was started. It is not opened: another device may have that name now. To read the controller on another port, stop it and start it there.", w.port, now, w.usb)
	}
	return fmt.Sprintf("%s is not listed now. It is opened again once it is listed as %s, as it was when the controller was started.", w.port, w.usb)
}

func (sv *Server) hWidebandStart(w http.ResponseWriter, r *http.Request) {
	var req widebandRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := sv.startController(req); err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, sv.live.status())
}

func (sv *Server) hWidebandStop(w http.ResponseWriter, r *http.Request) {
	sv.stopController()
	writeJSON(w, 200, sv.live.status())
}
