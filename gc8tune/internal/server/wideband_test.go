package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// fakeController stands for the serial port of a wideband controller. What
// the controller sends is handed to it with send, one piece per read; a
// read that gets nothing within the read timeout returns nothing, as one of
// go.bug.st/serial does. Every call made on it is kept, in order. Like the
// port the program opens, it has no method that writes, and none that sets
// a line or empties a buffer: the program could not call one on it.
type fakeController struct {
	name       string
	pieces     chan []byte
	failRead   chan error
	closed     chan struct{}
	closeOnce  sync.Once
	timeoutErr error // what SetReadTimeout returns
	panicRead  atomic.Bool
	// waits makes a read that begins after it is set wait past the read
	// timeout, until something arrives or the port is closed, as a read can
	// where the driver does not keep the timeout.
	waits atomic.Bool

	mu       sync.Mutex
	calls    []string
	timeout  time.Duration
	rest     []byte
	returned time.Time // when the last read that returned bytes returned
	// closeGate, while set, holds Close up until it is closed, as the
	// operating system can hold up the closing of a port (see holdClose).
	closeGate chan struct{}
}

var errFakeClosed = errors.New("made-up fault: Port has been closed")

func (p *fakeController) note(call string) {
	p.mu.Lock()
	p.calls = append(p.calls, call)
	p.mu.Unlock()
}

func (p *fakeController) Read(b []byte) (int, error) {
	p.note("Read")
	if p.panicRead.Load() {
		panic("made-up fault in the port of the controller")
	}
	p.mu.Lock()
	if len(p.rest) > 0 {
		n := copy(b, p.rest)
		p.rest = p.rest[n:]
		p.returned = time.Now()
		p.mu.Unlock()
		return n, nil
	}
	timeout := p.timeout
	p.mu.Unlock()
	var expired <-chan time.Time
	if timeout > 0 && !p.waits.Load() {
		t := time.NewTimer(timeout)
		defer t.Stop()
		expired = t.C
	}
	if p.isClosed() {
		return 0, errFakeClosed
	}
	select {
	case piece := <-p.pieces:
		n := copy(b, piece)
		p.mu.Lock()
		p.rest = append(p.rest, piece[n:]...)
		p.returned = time.Now()
		p.mu.Unlock()
		return n, nil
	case err := <-p.failRead:
		return 0, err
	case <-p.closed:
		return 0, errFakeClosed
	case <-expired:
		return 0, nil
	}
}

func (p *fakeController) SetReadTimeout(d time.Duration) error {
	p.note("SetReadTimeout " + d.String())
	if p.timeoutErr != nil {
		return p.timeoutErr
	}
	p.mu.Lock()
	p.timeout = d
	p.mu.Unlock()
	return nil
}

func (p *fakeController) Close() error {
	p.note("Close")
	p.mu.Lock()
	gate := p.closeGate
	p.mu.Unlock()
	if gate != nil {
		<-gate
	}
	p.closeOnce.Do(func() { close(p.closed) })
	return nil
}

// holdClose holds up every Close of p from now until release is called:
// a read waiting on the port does not return because of it meanwhile.
func (p *fakeController) holdClose() (release func()) {
	gate := make(chan struct{})
	p.mu.Lock()
	p.closeGate = gate
	p.mu.Unlock()
	return sync.OnceFunc(func() { close(gate) })
}

// send hands what the controller sends to the next read, and waits until a
// read has taken it.
func (p *fakeController) send(t *testing.T, s string) {
	t.Helper()
	select {
	case p.pieces <- []byte(s):
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: no read took %q", p.name, s)
	}
}

// fail makes the next read fail with err.
func (p *fakeController) fail(err error) { p.failRead <- err }

func (p *fakeController) isClosed() bool {
	select {
	case <-p.closed:
		return true
	default:
		return false
	}
}

// besidesReads is every call made on the port other than a read, in order.
func (p *fakeController) besidesReads() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	for _, c := range p.calls {
		if c != "Read" {
			out = append(out, c)
		}
	}
	return out
}

func (p *fakeController) reads() (n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.calls {
		if c == "Read" {
			n++
		}
	}
	return n
}

func (p *fakeController) lastReturn() time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.returned
}

// controllerBook opens the ports of wideband controllers in tests, and
// keeps every attempt and every port it opened.
type controllerBook struct {
	mu         sync.Mutex
	attempts   map[string][]time.Time
	opened     map[string][]*fakeController
	fail       map[string]error         // opening fails with this
	stuck      map[string]chan struct{} // opening waits until this is closed
	timeoutErr map[string]error         // SetReadTimeout of the next port opened fails with this
	overlap    int                      // openings while an earlier port of the same name was still open
}

func newControllerBook() *controllerBook {
	return &controllerBook{attempts: map[string][]time.Time{}, opened: map[string][]*fakeController{},
		fail: map[string]error{}, stuck: map[string]chan struct{}{}, timeoutErr: map[string]error{}}
}

func (b *controllerBook) set(change func(b *controllerBook)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change(b)
}

func (b *controllerBook) open(name string) (controllerPort, error) {
	b.mu.Lock()
	b.attempts[name] = append(b.attempts[name], time.Now())
	stuck, err := b.stuck[name], b.fail[name]
	b.mu.Unlock()
	if stuck != nil {
		<-stuck
	}
	if err != nil {
		return nil, err
	}
	p := &fakeController{name: name, pieces: make(chan []byte), failRead: make(chan error, 1), closed: make(chan struct{})}
	b.mu.Lock()
	defer b.mu.Unlock()
	p.timeoutErr = b.timeoutErr[name]
	delete(b.timeoutErr, name)
	for _, q := range b.opened[name] {
		if !q.isClosed() {
			b.overlap++
		}
	}
	b.opened[name] = append(b.opened[name], p)
	return p, nil
}

// tries is when each attempt to open name began.
func (b *controllerBook) tries(name string) []time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]time.Time(nil), b.attempts[name]...)
}

func (b *controllerBook) openings(name string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.opened[name])
}

// port waits for the n-th opening (from 1) of name and returns its port.
func (b *controllerBook) port(t *testing.T, name string, n int) *fakeController {
	t.Helper()
	var p *fakeController
	if !within(5*time.Second, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		if len(b.opened[name]) >= n {
			p = b.opened[name][n-1]
			return true
		}
		return false
	}) {
		t.Fatalf("%s was not opened %d time(s)", name, n)
	}
	return p
}

// newControllerApp is an app whose wideband controllers are opened from cb,
// and whose lost controller ports are opened again after 100, 200, then
// 300 ms.
func newControllerApp(t *testing.T, cb *controllerBook, mod func(cfg *Config)) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		cfg.OpenController = cb.open
		cfg.ControllerRetryDelays = []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 300 * time.Millisecond}
		if mod != nil {
			mod(cfg)
		}
	})
}

// wbView is what the status of the live link says of the wideband
// controller, and what a "wideband" event carries.
type wbView struct {
	State        string   `json:"state"`
	Port         string   `json:"port"`
	Unit         string   `json:"unit"`
	Value        *float64 `json:"value"`
	Lambda       *float64 `json:"lambda"`
	AtEnd        bool     `json:"atEnd"`
	At           string   `json:"at"`
	Accepted     int      `json:"accepted"`
	Rejected     int      `json:"rejected"`
	LastRejected string   `json:"lastRejected"`
	Note         string   `json:"note"`
	Closing      bool     `json:"closing"`
	Seq          uint64   `json:"seq"`
}

func (v wbView) value() float64 {
	if v.Value == nil {
		return math.NaN()
	}
	return *v.Value
}

// controllerView is what the status says of the controller; nil when it
// says nothing.
func controllerView(t *testing.T, a *app) *wbView {
	t.Helper()
	var st struct {
		Wideband *wbView `json:"wideband"`
	}
	a.must("GET", "/api/live/status", nil, &st)
	return st.Wideband
}

func waitController(t *testing.T, a *app, d time.Duration, what string, ok func(v wbView) bool) wbView {
	t.Helper()
	var v *wbView
	if !within(d, func() bool {
		v = controllerView(t, a)
		return v != nil && ok(*v)
	}) {
		t.Fatalf("waiting %s for %s: %+v", d, what, v)
	}
	return *v
}

// startWideband starts the controller on port and returns what the answer
// says of it.
func startWideband(t *testing.T, a *app, port, unit string) wbView {
	t.Helper()
	var st struct {
		Wideband *wbView `json:"wideband"`
	}
	a.must("POST", "/api/live/wideband/start", map[string]any{"port": port, "unit": unit}, &st)
	if st.Wideband == nil {
		t.Fatalf("started on %s: the answer says nothing of the controller", port)
	}
	return *st.Wideband
}

// currentController is the controller the program keeps.
func currentController(a *app) *wideband {
	a.sv.live.mu.Lock()
	defer a.sv.live.mu.Unlock()
	return a.sv.live.wb
}

func waitEnded(t *testing.T, w *wideband, d time.Duration) {
	t.Helper()
	select {
	case <-w.done:
	case <-time.After(d):
		t.Fatalf("the reading of %s had not ended after %s", w.port, d)
	}
}

// halted says whether the reader of w has been halted (by Stop, by a
// fault, or by the closing of the program).
func halted(w *wideband) bool {
	select {
	case <-w.stop:
		return true
	default:
		return false
	}
}

// controllerEvents is every "wideband" event that has arrived.
func controllerEvents(t *testing.T, events <-chan streamEvent) []wbView {
	t.Helper()
	var out []wbView
	for {
		select {
		case ev, open := <-events:
			if !open {
				return out
			}
			if ev.Name != "wideband" {
				continue
			}
			var v wbView
			if err := json.Unmarshal([]byte(ev.Data), &v); err != nil {
				t.Fatalf("wideband event %q: %v", ev.Data, err)
			}
			out = append(out, v)
		default:
			return out
		}
	}
}

// checkAt checks that at, as the status gives it, is the moment returned,
// to the millisecond it is written in, give or take what it takes the
// program to note the time after the read returned.
func checkAt(t *testing.T, what, at string, returned time.Time) {
	t.Helper()
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}(Z|[+-]\d\d:\d\d)$`).MatchString(at) {
		t.Errorf("%s: time %q is not written with milliseconds and the zone's offset", what, at)
		return
	}
	got, err := time.Parse(startedAtLayout, at)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if d := got.Sub(returned); d < -time.Millisecond || d > 100*time.Millisecond {
		t.Errorf("%s: time %s, but the read that completed the line returned at %s", what, at, returned.Format(startedAtLayout))
	}
}

// recordingSerial is a port of go.bug.st/serial that keeps every call made
// on it.
type recordingSerial struct {
	mu    sync.Mutex
	calls []string
}

func (r *recordingSerial) note(c string) {
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()
}

func (r *recordingSerial) SetMode(*serial.Mode) error  { r.note("SetMode"); return nil }
func (r *recordingSerial) Read(p []byte) (int, error)  { r.note("Read"); return 0, nil }
func (r *recordingSerial) Write(p []byte) (int, error) { r.note("Write"); return len(p), nil }
func (r *recordingSerial) Drain() error                { r.note("Drain"); return nil }
func (r *recordingSerial) ResetInputBuffer() error     { r.note("ResetInputBuffer"); return nil }
func (r *recordingSerial) ResetOutputBuffer() error    { r.note("ResetOutputBuffer"); return nil }
func (r *recordingSerial) SetDTR(bool) error           { r.note("SetDTR"); return nil }
func (r *recordingSerial) SetRTS(bool) error           { r.note("SetRTS"); return nil }
func (r *recordingSerial) GetModemStatusBits() (*serial.ModemStatusBits, error) {
	r.note("GetModemStatusBits")
	return &serial.ModemStatusBits{}, nil
}
func (r *recordingSerial) SetReadTimeout(t time.Duration) error {
	r.note("SetReadTimeout " + t.String())
	return nil
}
func (r *recordingSerial) Close() error              { r.note("Close"); return nil }
func (r *recordingSerial) Break(time.Duration) error { r.note("Break"); return nil }

var _ serial.Port = (*recordingSerial)(nil)

func methodNames(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumMethod(); i++ {
		out = append(out, t.Method(i).Name)
	}
	sort.Strings(out)
	return out
}

// The port of the wideband controller can only be read, given a read
// timeout and closed: the type the program holds it as has those three
// methods and no other, the type the real opener returns has those three
// and no other, and that type is no io.Writer. The calls reach the port
// and nothing else does. The port is opened as AEM's manual gives the
// controller's output (9600 bit/s, 8 data bits, no parity, 1 stop bit),
// with DTR and RTS held low from the opening on. The fake port of these
// tests has no Write either, and the controller's code calls none of the
// serial library's calls that write or set a line or a buffer.
func TestTheControllerPortCanOnlyBeReadGivenATimeoutAndClosed(t *testing.T) {
	want := []string{"Close", "Read", "SetReadTimeout"}
	if got := methodNames(reflect.TypeOf((*controllerPort)(nil)).Elem()); !slices.Equal(got, want) {
		t.Errorf("controllerPort has %v, want %v", got, want)
	}
	rec := &recordingSerial{}
	port := onlyRead(rec)
	writer := reflect.TypeOf((*io.Writer)(nil)).Elem()
	for _, typ := range []reflect.Type{reflect.TypeOf(port), reflect.PointerTo(reflect.TypeOf(port))} {
		if got := methodNames(typ); !slices.Equal(got, want) {
			t.Errorf("%s has %v, want %v", typ, got, want)
		}
		if typ.Implements(writer) {
			t.Errorf("%s is an io.Writer", typ)
		}
		for _, name := range []string{"Write", "Break", "SetDTR", "SetRTS", "ResetInputBuffer", "ResetOutputBuffer", "Drain", "SetMode", "GetModemStatusBits"} {
			if _, has := typ.MethodByName(name); has {
				t.Errorf("%s has %s", typ, name)
			}
		}
	}
	if _, ok := port.(io.Writer); ok {
		t.Error("the port the opener returns is an io.Writer")
	}
	buf := make([]byte, 8)
	port.SetReadTimeout(controllerReadTimeout)
	port.Read(buf)
	port.Close()
	rec.mu.Lock()
	calls := append([]string(nil), rec.calls...)
	rec.mu.Unlock()
	if !slices.Equal(calls, []string{"SetReadTimeout 250ms", "Read", "Close"}) {
		t.Errorf("calls that reached the serial port: %v", calls)
	}

	if _, has := reflect.TypeOf(&fakeController{}).MethodByName("Write"); has {
		t.Error("the fake port of the controller has a Write method")
	}

	m := controllerMode()
	if m.BaudRate != 9600 || m.DataBits != 8 || m.Parity != serial.NoParity || m.StopBits != serial.OneStopBit {
		t.Errorf("mode %+v, want 9600 bit/s, 8 data bits, no parity, 1 stop bit", m)
	}
	if m.InitialStatusBits == nil || m.InitialStatusBits.DTR || m.InitialStatusBits.RTS {
		t.Errorf("modem lines at the opening: %+v, want DTR and RTS held low", m.InitialStatusBits)
	}

	forbidden := regexp.MustCompile(`\.(Write|Break|SetDTR|SetRTS|ResetInputBuffer|ResetOutputBuffer|Drain|SetMode)\(`)
	for _, file := range []string{"wideband.go", "wideband_port.go"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if forbidden.MatchString(code) {
				t.Errorf("%s:%d calls %s", file, i+1, strings.TrimSpace(code))
			}
		}
	}
}

// openController opens the port by its name in the mode AEM's manual gives
// the controller's output, with DTR and RTS held low from the opening on,
// and gives the program what the serial library returns only as a port
// that can be read, given a read timeout and closed: a readOnlyPort, which
// has those three methods and is no io.Writer. A port that cannot be
// opened gives the error and no port.
func TestTheControllerPortIsOpenedInItsModeAndHeldOnlyToRead(t *testing.T) {
	defer func(open func(string, *serial.Mode) (serial.Port, error)) { serialOpen = open }(serialOpen)
	rec := &recordingSerial{}
	var names []string
	var modes []*serial.Mode
	fail := errors.New("made-up fault: Access is denied.")
	serialOpen = func(name string, mode *serial.Mode) (serial.Port, error) {
		names, modes = append(names, name), append(modes, mode)
		if name == "COM10" {
			return nil, fail
		}
		return rec, nil
	}
	port, err := openController("COM9")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"COM9"}) || len(modes) != 1 {
		t.Fatalf("opened %v", names)
	}
	m := modes[0]
	if m == nil || !reflect.DeepEqual(*m, *controllerMode()) {
		t.Errorf("opened in mode %+v, want %+v", m, controllerMode())
	}
	if m != nil && (m.InitialStatusBits == nil || m.InitialStatusBits.DTR || m.InitialStatusBits.RTS) {
		t.Errorf("modem lines at the opening: %+v, want DTR and RTS held low", m.InitialStatusBits)
	}
	if _, ok := port.(readOnlyPort); !ok {
		t.Fatalf("the opener gives a %T, want a readOnlyPort", port)
	}
	if got := methodNames(reflect.TypeOf(port)); !slices.Equal(got, []string{"Close", "Read", "SetReadTimeout"}) {
		t.Errorf("%T has %v", port, got)
	}
	if _, ok := port.(io.Writer); ok {
		t.Errorf("%T is an io.Writer", port)
	}
	port.Close()
	rec.mu.Lock()
	calls := append([]string(nil), rec.calls...)
	rec.mu.Unlock()
	if !slices.Equal(calls, []string{"Close"}) {
		t.Errorf("calls that reached the serial port: %v", calls)
	}
	if p, err := openController("COM10"); p != nil || !errors.Is(err, fail) {
		t.Errorf("a port that cannot be opened: %v, %v", p, err)
	}
}

// What a line of the controller may be: after one CR at its end is
// dropped, and the spaces and tabs around it, a plain decimal number
// within the range of the unit set, both ends included and flagged; so is
// a number within the range so close to an end that it is read as that
// end. Anything else is rejected: a number in the other unit is not
// converted (14.7 in lambda, 0.8 in AFR), and a number just outside the
// range is rejected also where a float could not tell it from the end.
func TestControllerLinesAreTakenOnlyAsPlainNumbersInRange(t *testing.T) {
	for _, c := range []struct {
		unit, line string
		ok, atEnd  bool
		v          float64
	}{
		{unitLambda, "1.00", true, false, 1},
		{unitLambda, "1.00\r", true, false, 1},
		{unitLambda, " \t0.98 \t", true, false, 0.98},
		{unitLambda, " 0.98 \r", true, false, 0.98},
		{unitLambda, "1", true, false, 1},
		{unitLambda, "0.55", true, true, 0.55},
		{unitLambda, "0.550", true, true, 0.55},
		{unitLambda, "2.00", true, true, 2},
		{unitLambda, "2", true, true, 2},
		{unitLambda, "1.99999999999999999999999", true, true, 2},
		{unitLambda, "1.99999999999999999999", true, true, 2},
		{unitLambda, "0.55000000000000000000001", true, true, 0.55},
		{unitLambda, "1.999999999999999", true, false, 1.999999999999999},
		{unitLambda, "0.550000000000001", true, false, 0.550000000000001},
		{unitLambda, "0.54", false, false, 0},
		{unitLambda, "0.5499999999999999999999", false, false, 0},
		{unitLambda, "2.01", false, false, 0},
		{unitLambda, "2.0000000000000000000001", false, false, 0},
		{unitLambda, "14.7", false, false, 0},
		{unitAFR, "14.7", true, false, 14.7},
		{unitAFR, "0.8", false, false, 0},
		{unitAFR, "8.0", true, true, 8},
		{unitAFR, "8", true, true, 8},
		{unitAFR, "20.0", true, true, 20},
		{unitAFR, "19.9999999999999999999", true, true, 20},
		{unitAFR, "8.00000000000000000001", true, true, 8},
		{unitAFR, "7.9", false, false, 0},
		{unitAFR, "7.99", false, false, 0},
		{unitAFR, "20.1", false, false, 0},
		{unitAFR, "20.01", false, false, 0},
		{unitLambda, "", false, false, 0},
		{unitLambda, "\r", false, false, 0},
		{unitLambda, " ", false, false, 0},
		{unitLambda, "AFR", false, false, 0},
		{unitLambda, "Lambda 1.00", false, false, 0},
		{unitLambda, "1.00 L", false, false, 0},
		{unitLambda, "-1.00", false, false, 0},
		{unitLambda, "+1.00", false, false, 0},
		{unitLambda, "1e0", false, false, 0},
		{unitLambda, "1E0", false, false, 0},
		{unitLambda, "1,00", false, false, 0},
		{unitLambda, "1.", false, false, 0},
		{unitLambda, ".98", false, false, 0},
		{unitLambda, "1.0.0", false, false, 0},
		{unitLambda, "1 00", false, false, 0},
		{unitLambda, "0x1", false, false, 0},
		{unitLambda, "1.00\r\r", false, false, 0},
		{unitLambda, "\r1.00", false, false, 0},
		{unitLambda, "1.00\x00", false, false, 0},
		{unitLambda, "١.٠٠", false, false, 0},
		{"volts", "1.00", false, false, 0},
	} {
		v, atEnd, ok := readControllerValue([]byte(c.line), c.unit)
		if ok != c.ok || atEnd != c.atEnd || (ok && v != c.v) {
			t.Errorf("%q in %s: %v %v %v, want %v %v %v", c.line, c.unit, v, atEnd, ok, c.v, c.atEnd, c.ok)
		}
	}
}

// What the controller sends is cut into lines at each LF, whatever the
// reads it came in: a CR before the LF stays with the line (the reading of
// the line drops it), and the lines one read completes come out of that
// read together. After every opening of the port, what comes before the
// first LF is dropped. Once 32 bytes have come without an LF, the line is
// rejected as too long and the rest of it, up to the next LF, is dropped.
func TestControllerLinesAreCutAtEachLineEnd(t *testing.T) {
	type line struct {
		text string
		long bool
	}
	spaces := func(n int) string { return strings.Repeat(" ", n) }
	for _, c := range []struct {
		name  string
		reads []string
		want  [][]line // the lines each read completes
	}{
		{"CR LF", []string{"junk\r\n1.00\r\n0.99\r\n"}, [][]line{{{"1.00\r", false}, {"0.99\r", false}}}},
		{"LF only", []string{"\n1.00\n0.99\n"}, [][]line{{{"1.00", false}, {"0.99", false}}}},
		{"one byte per read", []string{"x", "\n", "1", ".", "0", "2", "\r", "\n"},
			[][]line{nil, nil, nil, nil, nil, nil, nil, {{"1.02\r", false}}}},
		{"first line partial", []string{"0.95\n", "1.05\n"}, [][]line{nil, {{"1.05", false}}}},
		{"31 bytes and LF", []string{"\n" + spaces(27) + "1.00\n"}, [][]line{{{spaces(27) + "1.00", false}}}},
		{"32 bytes and LF", []string{"\n" + spaces(28) + "1.00\n0.99\n"}, [][]line{{{spaces(28) + "1.00", true}, {"0.99", false}}}},
		{"too long over three reads", []string{"\n" + strings.Repeat("1", 20), strings.Repeat("2", 20), "333\n1.00\n"},
			[][]line{nil, {{strings.Repeat("1", 20) + strings.Repeat("2", 12), true}}, {{"1.00", false}}}},
		{"empty lines", []string{"\n\n\r\n"}, [][]line{{{"", false}, {"\r", false}}}},
		{"no LF at all", []string{strings.Repeat("1", 100)}, [][]line{nil}},
	} {
		var s lineSplitter
		s.restart()
		for i, r := range c.reads {
			var got []line
			for _, l := range s.feed([]byte(r)) {
				got = append(got, line{string(l.text), l.long})
			}
			if !slices.Equal(got, c.want[i]) {
				t.Errorf("%s, read %d (%q): %#v, want %#v", c.name, i+1, r, got, c.want[i])
			}
		}
	}
	// Every opening drops what comes before the first LF again.
	var s lineSplitter
	s.restart()
	s.feed([]byte("\n1.0"))
	s.restart()
	if got := s.feed([]byte("5\n1.01\n")); len(got) != 1 || string(got[0].text) != "1.01" {
		t.Errorf("after a second opening: %d line(s), %+v", len(got), got)
	}
}

// The controller is read on its own port once it is started, and the
// status says what it read: the line that was going on when the port
// opened is dropped, each line taken is given the time at which the read
// that completed it returned (the lines one read completes together), and
// a line rejected (too long, text, a number out of range) is counted and
// the last one shown without its control characters. The port is given
// its read timeout and read, and nothing else is done with it until Stop
// closes it, once. The reading ends with it, and the status keeps what was
// read. While the controller is started, its status does not say closing.
func TestTheControllerIsReadOnItsOwnPort(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, nil)
	if v := controllerView(t, a); v != nil {
		t.Fatalf("status before any start: %+v", v)
	}
	// A controller that is started does not say closing: that is said only
	// of one that was stopped and still holds its port.
	if v := startWideband(t, a, " COM9 ", "lambda"); v.State != wbStarting || v.Port != "COM9" || v.Unit != "lambda" || v.Value != nil || v.At != "" || v.Closing {
		t.Fatalf("status at Start: %+v", v)
	}
	p := cb.port(t, "COM9", 1)
	if v := waitController(t, a, 2*time.Second, "the port open", func(v wbView) bool {
		return v.State == wbStarting && strings.Contains(v.Note, "COM9 is open. What came before the first line end is dropped")
	}); v.Closing {
		t.Errorf("status with the port open: %+v", v)
	}

	p.send(t, "0.9")
	p.send(t, "5\r\n1.00\r\n")
	v := waitController(t, a, 2*time.Second, "the first line", func(v wbView) bool { return v.Accepted == 1 })
	if v.State != wbReading || v.value() != 1 || v.Lambda == nil || *v.Lambda != 1 || v.AtEnd || v.Rejected != 0 || v.Note != "" || v.Closing {
		t.Errorf("after the first whole line: %+v", v)
	}
	checkAt(t, "first line", v.At, p.lastReturn())

	// One byte per read: the line is taken at the read that brought its LF.
	for _, c := range "1.02\r" {
		p.send(t, string(c))
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	p.send(t, "\n")
	v = waitController(t, a, 2*time.Second, "a line sent one byte per read", func(v wbView) bool { return v.Accepted == 2 })
	if v.value() != 1.02 {
		t.Errorf("one byte per read: %+v", v)
	}
	checkAt(t, "line sent one byte per read", v.At, p.lastReturn())

	// Two lines in one read are taken together, at the time of that read:
	// no status shows the first without the second.
	events := followStream(t, a)
	time.Sleep(300 * time.Millisecond)
	before := controllerEvents(t, events)
	time.Sleep(300 * time.Millisecond)
	p.send(t, "0.90\n1.10\n")
	v = waitController(t, a, 2*time.Second, "two lines of one read", func(v wbView) bool { return v.Accepted == 4 })
	if v.value() != 1.1 {
		t.Errorf("two lines of one read: %+v", v)
	}
	checkAt(t, "two lines of one read", v.At, p.lastReturn())
	time.Sleep(300 * time.Millisecond)
	sent := controllerEvents(t, events)
	both := false
	for _, e := range sent {
		if e.Accepted == 3 {
			t.Errorf("a status with the first of the two lines only: %+v", e)
		}
		both = both || (e.Accepted == 4 && e.value() == 1.1)
	}
	if !both {
		t.Errorf("no wideband event with both lines (events %+v, before %d)", sent, len(before))
	}

	// Lines rejected leave the reading as it was.
	p.send(t, strings.Repeat("1", 40)+"\n")
	v = waitController(t, a, 2*time.Second, "a line too long", func(v wbView) bool { return v.Rejected == 1 })
	if v.LastRejected != strings.Repeat("1", 32) {
		t.Errorf("line too long shown as %q", v.LastRejected)
	}
	p.send(t, "AFR 14.7\r\n")
	v = waitController(t, a, 2*time.Second, "text", func(v wbView) bool { return v.Rejected == 2 })
	if v.LastRejected != "AFR 14.7" {
		t.Errorf("text shown as %q", v.LastRejected)
	}
	p.send(t, "14.7\n\x01b\tad\x7f\x1b\n")
	v = waitController(t, a, 2*time.Second, "an AFR in lambda mode and control characters", func(v wbView) bool { return v.Rejected == 4 })
	if v.LastRejected != "bad" || v.Accepted != 4 || v.value() != 1.1 {
		t.Errorf("after the rejected lines: %+v", v)
	}

	// The ends of the range are taken and flagged; just outside is not.
	p.send(t, "0.55\n")
	v = waitController(t, a, 2*time.Second, "0.55", func(v wbView) bool { return v.Accepted == 5 })
	if v.value() != 0.55 || !v.AtEnd {
		t.Errorf("0.55: %+v", v)
	}
	p.send(t, "2.00\n")
	v = waitController(t, a, 2*time.Second, "2.00", func(v wbView) bool { return v.Accepted == 6 })
	if v.value() != 2 || !v.AtEnd {
		t.Errorf("2.00: %+v", v)
	}
	p.send(t, "0.54\n2.01\n")
	v = waitController(t, a, 2*time.Second, "0.54 and 2.01", func(v wbView) bool { return v.Rejected == 6 })
	if v.value() != 2 || v.LastRejected != "2.01" {
		t.Errorf("after 0.54 and 2.01: %+v", v)
	}

	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms"}) {
		t.Errorf("calls on the port while it was read, reads aside: %v", got)
	}
	w := currentController(a)
	var st struct {
		Wideband *wbView `json:"wideband"`
	}
	a.must("POST", "/api/live/wideband/stop", nil, &st)
	waitEnded(t, w, 2*time.Second)
	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms", "Close"}) {
		t.Errorf("calls on the port, reads aside: %v", got)
	}
	if st.Wideband == nil || st.Wideband.State != wbStopped || st.Wideband.value() != 2 || st.Wideband.Accepted != 6 || st.Wideband.Rejected != 6 {
		t.Errorf("status after Stop: %+v", st.Wideband)
	}
	time.Sleep(500 * time.Millisecond)
	if n := len(cb.tries("COM9")); n != 1 {
		t.Errorf("COM9 opened %d time(s)", n)
	}
	if v := controllerView(t, a); v == nil || v.State != wbStopped {
		t.Errorf("status a while after Stop: %+v", v)
	}
}

// A controller set to AFR is shown in AFR, and as lambda by AEM's own
// stoichiometric constant, 14.65 (not the 14.7 the program's log columns
// use): 11.0 is lambda 0.7509. A lambda sent to it is rejected, not
// converted; 8.0 and 20.0 are its ends.
func TestAnAFRControllerIsShownAsLambdaByAEMsConstant(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, nil)
	startWideband(t, a, "COM9", "afr")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n11.0\r\n")
	v := waitController(t, a, 2*time.Second, "11.0", func(v wbView) bool { return v.Accepted == 1 })
	if v.Unit != "afr" || v.value() != 11 || v.Lambda == nil || math.Abs(*v.Lambda-11/14.65) > 1e-12 || fmt.Sprintf("%.4f", *v.Lambda) != "0.7509" || v.AtEnd {
		t.Errorf("11.0: %+v (lambda %v)", v, v.Lambda)
	}
	p.send(t, "0.8\n")
	v = waitController(t, a, 2*time.Second, "0.8", func(v wbView) bool { return v.Rejected == 1 })
	if v.value() != 11 || v.LastRejected != "0.8" {
		t.Errorf("0.8 in AFR: %+v", v)
	}
	for i, c := range []struct {
		line  string
		v     float64
		atEnd bool
	}{{"8.0", 8, true}, {"20.0", 20, true}, {"14.7", 14.7, false}} {
		p.send(t, c.line+"\n")
		v = waitController(t, a, 2*time.Second, c.line, func(v wbView) bool { return v.Accepted == i+2 })
		if v.value() != c.v || v.AtEnd != c.atEnd || v.Lambda == nil || math.Abs(*v.Lambda-c.v/aemStoich) > 1e-12 {
			t.Errorf("%s: %+v (lambda %v)", c.line, v, *v.Lambda)
		}
	}
	p.send(t, "7.9\n20.1\n")
	v = waitController(t, a, 2*time.Second, "7.9 and 20.1", func(v wbView) bool { return v.Rejected == 3 })
	if v.value() != 14.7 {
		t.Errorf("after 7.9 and 20.1: %+v", v)
	}
}

// The state follows what arrives on the port over the last 2 s: starting
// while it has just been opened, quiet when nothing arrives, reading
// while lines are taken, no valid line while bytes arrive and none is
// taken; each with a note that says what to check. Every change of state
// is sent to the page as a "wideband" event, in order.
func TestTheControllerStatesFollowWhatArrives(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, nil)
	events := followStream(t, a)
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	waitController(t, a, 2*time.Second, "starting", func(v wbView) bool { return v.State == wbStarting })
	v := waitController(t, a, 4*time.Second, "quiet after 2 s of nothing", func(v wbView) bool { return v.State == wbQuiet })
	if v.Note != "Nothing has arrived on COM9 in the last 2 s. Check that the controller has power and that its serial output is wired to this port." {
		t.Errorf("quiet: %q", v.Note)
	}
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading && v.Note == "" })

	// Bytes go on arriving, and none of them is a line that is taken.
	stop := make(chan struct{})
	sending := make(chan struct{})
	go func() {
		defer close(sending)
		for {
			select {
			case <-stop:
				return
			case p.pieces <- []byte("14.7\n"):
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
	v = waitController(t, a, 4*time.Second, "no valid line", func(v wbView) bool { return v.State == wbNoValid })
	if v.Note != "Bytes arrive on COM9, but no line of the last 2 s was a number from 0.55 to 2.00 (lambda, as set here). Check that the controller is set to send lambda, and that this is its port." {
		t.Errorf("no valid line: %q", v.Note)
	}
	if v.value() != 1 || v.Rejected == 0 {
		t.Errorf("no valid line: the last reading taken, and the count of lines rejected: %+v", v)
	}
	close(stop)
	<-sending
	waitController(t, a, 4*time.Second, "quiet once nothing arrives", func(v wbView) bool { return v.State == wbQuiet })
	p.send(t, "0.99\n")
	waitController(t, a, 2*time.Second, "reading again", func(v wbView) bool { return v.State == wbReading && v.value() == 0.99 })
	if n := cb.openings("COM9"); n != 1 {
		t.Errorf("COM9 opened %d time(s); a quiet port is not opened again", n)
	}

	time.Sleep(300 * time.Millisecond)
	var states []string
	var last uint64
	for _, e := range controllerEvents(t, events) {
		if e.Seq <= last {
			t.Errorf("event with seq %d after %d", e.Seq, last)
		}
		last = e.Seq
		if len(states) == 0 || states[len(states)-1] != e.State {
			states = append(states, e.State)
		}
	}
	if want := []string{wbStarting, wbQuiet, wbReading, wbNoValid, wbQuiet, wbReading}; !slices.Equal(states, want) {
		t.Errorf("states sent to the page: %v, want %v", states, want)
	}
}

// A port that cannot be opened, or on which a read fails, is lost: the
// status says why and when it is tried again, the port is closed, and it
// is opened again after 2, 5, 10 s, then every 10 s (here 100, 200, 300 ms
// for the test). A port that read before it failed is tried again after
// the first wait. A port whose read timeout cannot be set is closed and
// not read. The line going on when the port opens again is dropped, as at
// the first opening. Through all of it the last reading stays, with its
// time.
func TestALostControllerPortIsOpenedAgainAfterAWait(t *testing.T) {
	var s Server
	for i, want := range []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 10 * time.Second, 10 * time.Second} {
		if got := s.controllerDelay(i); got != want {
			t.Errorf("wait after failure %d: %s, want %s", i+1, got, want)
		}
	}

	cb := newControllerBook()
	cb.fail["COM9"] = errors.New("made-up fault: Access is denied.")
	a := newControllerApp(t, cb, nil)
	startWideband(t, a, "COM9", "lambda")
	v := waitController(t, a, 3*time.Second, "lost after three failed openings", func(v wbView) bool {
		return v.State == wbLost && len(cb.tries("COM9")) >= 3
	})
	tries := cb.tries("COM9")
	if d := tries[1].Sub(tries[0]); d < 100*time.Millisecond {
		t.Errorf("second attempt %s after the first, want 100 ms or more", d)
	}
	if d := tries[2].Sub(tries[1]); d < 200*time.Millisecond {
		t.Errorf("third attempt %s after the second, want 200 ms or more", d)
	}
	v = waitController(t, a, 2*time.Second, "the note of the third failure", func(v wbView) bool { return strings.HasSuffix(v.Note, "0.3 s.") })
	if v.Note != "COM9 could not be opened (made-up fault: Access is denied). It is tried again in 0.3 s." {
		t.Errorf("note: %q", v.Note)
	}
	cb.set(func(b *controllerBook) { delete(b.fail, "COM9") })
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	v = waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	at := v.At

	p.fail(errors.New("made-up fault: The device does not recognize the command."))
	v = waitController(t, a, 2*time.Second, "lost after a failed read", func(v wbView) bool { return v.State == wbLost })
	if v.Note != "Reading COM9 failed (made-up fault: The device does not recognize the command.). The port was closed, and it is opened again in 0.1 s." {
		t.Errorf("note: %q", v.Note)
	}
	if !p.isClosed() || v.value() != 1 || v.At != at {
		t.Errorf("lost: port closed %v, status %+v", p.isClosed(), v)
	}
	q := cb.port(t, "COM9", 2)
	q.send(t, "1.0")
	q.send(t, "1\n0.97\n")
	v = waitController(t, a, 2*time.Second, "reading the second opening", func(v wbView) bool { return v.Accepted == 2 })
	if v.State != wbReading || v.value() != 0.97 || v.Rejected != 0 {
		t.Errorf("second opening: %+v", v)
	}
	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms", "Close"}) {
		t.Errorf("calls on the first port, reads aside: %v", got)
	}

	// The read timeout of the next opening cannot be set.
	cb.set(func(b *controllerBook) {
		b.timeoutErr["COM9"] = errors.New("made-up fault: the parameter is incorrect")
	})
	q.fail(errors.New("made-up fault: gone"))
	r := cb.port(t, "COM9", 3)
	v = waitController(t, a, 2*time.Second, "lost for the read timeout", func(v wbView) bool {
		return v.State == wbLost && strings.Contains(v.Note, "read timeout")
	})
	// No read came back from that opening, so the wait is the next one.
	if v.Note != "COM9 opened, but its read timeout could not be set (made-up fault: the parameter is incorrect), so it is not read. It was closed, and it is opened again in 0.2 s." {
		t.Errorf("note: %q", v.Note)
	}
	if got := r.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms", "Close"}) || r.reads() != 0 {
		t.Errorf("port whose timeout could not be set: calls %v, %d read(s)", got, r.reads())
	}
	cb.port(t, "COM9", 4).send(t, "\n0.95\n")
	waitController(t, a, 2*time.Second, "reading the fourth opening", func(v wbView) bool { return v.State == wbReading && v.value() == 0.95 })
	cb.mu.Lock()
	overlap := cb.overlap
	cb.mu.Unlock()
	if overlap != 0 {
		t.Errorf("%d opening(s) while the port opened before was still open", overlap)
	}
}

// listedPorts stands for the computer's list of serial ports, with what it
// says of each USB port.
type listedPorts struct {
	mu      sync.Mutex
	details []*enumerator.PortDetails
}

func (l *listedPorts) set(details ...*enumerator.PortDetails) {
	l.mu.Lock()
	l.details = details
	l.mu.Unlock()
}

func (l *listedPorts) get() []*enumerator.PortDetails {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*enumerator.PortDetails
	for _, d := range l.details {
		c := *d
		out = append(out, &c)
	}
	return out
}

func (l *listedPorts) names() []string {
	var out []string
	for _, d := range l.get() {
		out = append(out, d.Name)
	}
	return out
}

func newListedApp(t *testing.T, cb *controllerBook, list *listedPorts, mod func(cfg *Config)) *app {
	t.Helper()
	return newControllerApp(t, cb, func(cfg *Config) {
		cfg.ListPorts = list.names
		cfg.portDetails = list.get
		if mod != nil {
			mod(cfg)
		}
	})
}

// Where the port list gave the USB ids and the serial number of the
// controller's port at Start, a lost port is opened again only while the
// list gives the same for it: not while it lists another device under that
// name, nor while it does not list the name at all; the status says why.
// Once the port is listed as it was, it is opened again. A port the list
// gave no USB details for is opened again by its name.
func TestAControllerPortListedAsAnotherDeviceIsNotOpenedAgain(t *testing.T) {
	aem := &enumerator.PortDetails{Name: "COM9", IsUSB: true, VID: "1A86", PID: "7523", SerialNumber: "AEM001", Product: "USB Serial Port"}
	other := &enumerator.PortDetails{Name: "COM9", IsUSB: true, VID: "1A86", PID: "7523", SerialNumber: "XYZ999", Product: "USB Serial Port"}
	list := &listedPorts{}
	list.set(aem)
	cb := newControllerBook()
	a := newListedApp(t, cb, list, nil)
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })

	list.set(other)
	p.fail(errors.New("made-up fault: the device was removed"))
	v := waitController(t, a, 2*time.Second, "another device under the name", func(v wbView) bool {
		return v.State == wbLost && strings.Contains(v.Note, "now listed as")
	})
	if !strings.HasPrefix(v.Note, "COM9 is now listed as USB 1A86:7523, serial number XYZ999, not as USB 1A86:7523, serial number AEM001, as it was when the controller was started. It is not opened: another device may have that name now.") {
		t.Errorf("note: %q", v.Note)
	}
	time.Sleep(800 * time.Millisecond)
	if n := len(cb.tries("COM9")); n != 1 {
		t.Fatalf("COM9 opened again %d time(s) while it was listed as another device", n-1)
	}

	list.set()
	v = waitController(t, a, 2*time.Second, "the name not listed", func(v wbView) bool { return strings.Contains(v.Note, "not listed now") })
	if !strings.HasPrefix(v.Note, "COM9 is not listed now. It is opened again once it is listed as USB 1A86:7523, serial number AEM001, as it was when the controller was started.") || v.State != wbLost {
		t.Errorf("not listed: %+v", v)
	}
	time.Sleep(500 * time.Millisecond)
	if n := len(cb.tries("COM9")); n != 1 {
		t.Fatalf("COM9 opened again %d time(s) while it was not listed", n-1)
	}

	// Listed with the serial number in small letters: that is another
	// serial number, and the port is not opened again.
	list.set(&enumerator.PortDetails{Name: "COM9", IsUSB: true, VID: "1A86", PID: "7523", SerialNumber: "aem001"})
	v = waitController(t, a, 2*time.Second, "the serial number in small letters", func(v wbView) bool { return strings.Contains(v.Note, "serial number aem001") })
	if !strings.HasPrefix(v.Note, "COM9 is now listed as USB 1A86:7523, serial number aem001, not as USB 1A86:7523, serial number AEM001, as it was when the controller was started. It is not opened") || v.State != wbLost {
		t.Errorf("serial number in small letters: %+v", v)
	}
	time.Sleep(500 * time.Millisecond)
	if n := len(cb.tries("COM9")); n != 1 {
		t.Fatalf("COM9 opened again %d time(s) while it was listed with its serial number in small letters", n-1)
	}

	// Listed as it was (the ids written in small letters): opened again.
	list.set(&enumerator.PortDetails{Name: "COM9", IsUSB: true, VID: "1a86", PID: "7523", SerialNumber: "AEM001"})
	cb.port(t, "COM9", 2).send(t, "\n0.98\n")
	waitController(t, a, 2*time.Second, "reading again", func(v wbView) bool { return v.State == wbReading && v.value() == 0.98 })

	// A port the list gave no USB details for.
	plain := &enumerator.PortDetails{Name: "COM10"}
	list2 := &listedPorts{}
	list2.set(plain)
	cb2 := newControllerBook()
	b := newListedApp(t, cb2, list2, nil)
	startWideband(t, b, "COM10", "lambda")
	q := cb2.port(t, "COM10", 1)
	q.send(t, "\n1.00\n")
	waitController(t, b, 2*time.Second, "reading COM10", func(v wbView) bool { return v.State == wbReading })
	list2.set()
	q.fail(errors.New("made-up fault: the device was removed"))
	cb2.port(t, "COM10", 2).send(t, "\n1.01\n")
	waitController(t, b, 2*time.Second, "reading COM10 again", func(v wbView) bool { return v.State == wbReading && v.value() == 1.01 })
}

// The status of the controller is sent to the page at most about ten times
// a second while lines arrive faster, and what is left to send is sent
// once they stop. Seq grows from one status to the next.
func TestTheControllerStatusIsSentAtMostTenTimesASecond(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, nil)
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	events := followStream(t, a)
	time.Sleep(300 * time.Millisecond)
	controllerEvents(t, events)

	began := time.Now()
	const lines = 200
	for i := 0; i < lines; i++ {
		p.send(t, fmt.Sprintf("%.2f\n", 0.80+float64(i%40)/100))
		time.Sleep(5 * time.Millisecond)
	}
	took := time.Since(began)
	time.Sleep(400 * time.Millisecond)
	sent := controllerEvents(t, events)
	if most := int((took+400*time.Millisecond)/controllerSendEvery) + 2; len(sent) > most || len(sent) < 3 {
		t.Errorf("%d wideband events while %d lines came in %s, want at least 3 and at most %d", len(sent), lines, took, most)
	}
	if len(sent) > 0 {
		if last := sent[len(sent)-1]; last.Accepted != lines+1 || last.State != wbReading {
			t.Errorf("last event: %+v, want %d lines taken", last, lines+1)
		}
	}
	for i := 1; i < len(sent); i++ {
		if sent[i].Seq <= sent[i-1].Seq || sent[i].Accepted < sent[i-1].Accepted {
			t.Errorf("event %d (seq %d, %d taken) after seq %d, %d taken", i, sent[i].Seq, sent[i].Accepted, sent[i-1].Seq, sent[i-1].Accepted)
		}
	}
	// A status read afterwards is not older than the last event.
	if v := controllerView(t, a); len(sent) > 0 && v.Seq < sent[len(sent)-1].Seq {
		t.Errorf("status seq %d before the last event's %d", v.Seq, sent[len(sent)-1].Seq)
	}
}

// Stop ends the reading wherever it is: while the port is read (the port
// is closed once), while it waits to open a lost port again (no attempt
// follows), and while an opening does not come back (Stop waits as long
// as Disconnect does and says so; the port that opens later is closed
// without being read, and the controller holds the port until then).
// Started again, the controller begins afresh. A read that waits past its
// timeout does not hold Stop up: the port is closed on the side, and the
// read returns.
func TestStopEndsTheControllerWhereverItIs(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.LinkWait = 300 * time.Millisecond
		cfg.ControllerRetryDelays = []time.Duration{time.Second}
	})

	// While it waits to open a lost port again.
	cb.fail["COM9"] = errors.New("made-up fault: Access is denied.")
	startWideband(t, a, "COM9", "lambda")
	waitController(t, a, 2*time.Second, "lost", func(v wbView) bool { return v.State == wbLost })
	w := currentController(a)
	began := time.Now()
	a.must("POST", "/api/live/wideband/stop", nil, nil)
	if took := time.Since(began); took > 250*time.Millisecond {
		t.Errorf("Stop while waiting took %s", took)
	}
	waitEnded(t, w, time.Second)
	time.Sleep(1300 * time.Millisecond)
	if n := len(cb.tries("COM9")); n != 1 {
		t.Errorf("COM9 tried %d time(s), want no attempt after Stop", n)
	}

	// While an opening does not come back.
	stuck := make(chan struct{})
	cb.set(func(b *controllerBook) { delete(b.fail, "COM9"); b.stuck["COM9"] = stuck })
	startWideband(t, a, "COM9", "afr")
	if !within(2*time.Second, func() bool { return len(cb.tries("COM9")) == 2 }) {
		t.Fatal("no second attempt")
	}
	w = currentController(a)
	var st struct {
		Wideband *wbView `json:"wideband"`
	}
	began = time.Now()
	a.must("POST", "/api/live/wideband/stop", nil, &st)
	if took := time.Since(began); took < 250*time.Millisecond || took > 2*time.Second {
		t.Errorf("Stop with an opening that does not come back took %s, want about 300 ms", took)
	}
	if st.Wideband == nil || st.Wideband.State != wbStopped || st.Wideband.Note != "The reading of COM9 had not ended 0.3 s after Stop: the port is closed as soon as the operating system lets go of it, and nothing more is read from it." || !st.Wideband.Closing {
		t.Errorf("status after Stop: %+v", st.Wideband)
	}
	if !a.sv.live.controllerHolds("COM9") {
		t.Error("COM9 no longer held after a Stop that gave up waiting for the opening")
	}
	close(stuck)
	late := cb.port(t, "COM9", 1)
	waitEnded(t, w, 2*time.Second)
	if a.sv.live.controllerHolds("COM9") {
		t.Error("COM9 still held once the reading had ended")
	}
	if got := late.besidesReads(); !slices.Equal(got, []string{"Close"}) || late.reads() != 0 {
		t.Errorf("port that opened after Stop: calls %v, %d read(s)", got, late.reads())
	}
	if v := controllerView(t, a); v == nil || v.State != wbStopped || !strings.Contains(v.Note, "had not ended") || v.Closing {
		t.Errorf("status once the late port was closed: %+v", v)
	}

	// Started again: a fresh start, counts from nothing.
	cb.set(func(b *controllerBook) { delete(b.stuck, "COM9") })
	if v := startWideband(t, a, "COM9", "lambda"); v.State != wbStarting || v.Accepted != 0 || v.Value != nil || v.Note != "Opening COM9." {
		t.Errorf("started again: %+v", v)
	}
	p := cb.port(t, "COM9", 2)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading && v.Accepted == 1 })
	w = currentController(a)
	a.must("POST", "/api/live/wideband/stop", nil, nil)
	waitEnded(t, w, time.Second)
	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms", "Close"}) {
		t.Errorf("calls on the port, reads aside: %v", got)
	}

	// While a read waits past its timeout: the port is closed on the side,
	// so the read returns, and Stop does not wait for the time limit.
	startWideband(t, a, "COM9", "lambda")
	p = cb.port(t, "COM9", 3)
	p.waits.Store(true)
	n := p.reads()
	if !within(2*time.Second, func() bool { return p.reads() > n }) {
		t.Fatal("no read began")
	}
	time.Sleep(300 * time.Millisecond)
	w = currentController(a)
	var after struct {
		Wideband *wbView `json:"wideband"`
	}
	began = time.Now()
	a.must("POST", "/api/live/wideband/stop", nil, &after)
	if took := time.Since(began); took > 200*time.Millisecond {
		t.Errorf("Stop with a read waiting took %s", took)
	}
	// The reading ended before Stop answered: its port is let go already.
	if after.Wideband == nil || after.Wideband.State != wbStopped || after.Wideband.Note != "" || after.Wideband.Closing {
		t.Errorf("status after Stop with a read waiting: %+v", after.Wideband)
	}
	waitEnded(t, w, time.Second)
	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms", "Close"}) {
		t.Errorf("calls on the port with a read waiting, reads aside: %v", got)
	}

	// A second Stop changes nothing.
	a.must("POST", "/api/live/wideband/stop", nil, nil)
}

// Closing the program stops the controller: its port is closed, once, its
// reading ends, and nothing is opened or started after that.
func TestClosingTheProgramStopsTheController(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, nil)
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	w := currentController(a)
	a.sv.Close()
	waitEnded(t, w, 2*time.Second)
	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms", "Close"}) {
		t.Errorf("calls on the port, reads aside: %v", got)
	}
	if v := w.view(); v.State != wbStopped {
		t.Errorf("status after Close: %+v", v)
	}
	if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"}); code != 422 || msg != "The program is closing." {
		t.Errorf("Start after Close: %d %q", code, msg)
	}
	time.Sleep(400 * time.Millisecond)
	if n := len(cb.tries("COM9")); n != 1 {
		t.Errorf("COM9 tried %d time(s)", n)
	}
}

// A fault in the program while it reads the controller ends that reading
// only: the port is closed, the status says what happened, the port is no
// longer held, and the link to the ECU goes on.
func TestAFaultInTheControllerReaderEndsThatReadingOnly(t *testing.T) {
	cb := newControllerBook()
	book := &portBook{}
	a := newControllerApp(t, cb, func(cfg *Config) { cfg.OpenPort = book.open })
	connectFor(t, a, map[string]any{"port": "COM7"})
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	w := currentController(a)
	p.panicRead.Store(true)
	v := waitController(t, a, 3*time.Second, "stopped by the fault", func(v wbView) bool { return v.State == wbStopped })
	if !strings.Contains(v.Note, "internal error (made-up fault in the port of the controller). That is a defect in gc8tune. COM9 is closed") {
		t.Errorf("note: %q", v.Note)
	}
	waitEnded(t, w, 2*time.Second)
	if !p.isClosed() || a.sv.live.controllerHolds("COM9") {
		t.Errorf("after the fault: port closed %v, COM9 still held %v", p.isClosed(), a.sv.live.controllerHolds("COM9"))
	}
	waitLink(t, a, "the link still on", func(s linkStatus) bool { return s.State == "on" && s.Port == "COM7" })
	startWideband(t, a, "COM9", "lambda")
	cb.port(t, "COM9", 2).send(t, "\n0.99\n")
	waitController(t, a, 2*time.Second, "reading again", func(v wbView) bool { return v.State == wbReading && v.value() == 0.99 })
}

// A fault in the program while it reads the controller is sent to the page
// before the port is closed: here the operating system holds up the closing
// of the port. Meanwhile the status says stopped, what happened, and that
// the controller still holds its port (closing); the port list does not
// choose that port, which the tuner last answered on, and says why. Once
// the port is closed, the program sends the status again, without closing,
// and the port list chooses the port again.
func TestAFaultInTheControllerReaderIsSentBeforeItsPortIsClosed(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) { tunerLastOn(t, cfg, "COM9", "COM7", "COM9") })
	events := followStream(t, a)
	startWideband(t, a, "COM9", "lambda")
	w := currentController(a)
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	release := p.holdClose()
	defer release()
	p.panicRead.Store(true)
	stopped := sentStatus(t, events, "the status that says that the fault stopped the reading of COM9", func(v wbView) bool {
		return v.Port == "COM9" && v.State == wbStopped
	})
	if !stopped.Closing || stopped.Note != "Reading the wideband controller stopped because of an internal error (made-up fault in the port of the controller). That is a defect in gc8tune. COM9 is closed as soon as the operating system lets go of it; start the controller again to read it." {
		t.Errorf("status sent on the fault while the closing of COM9 is held up: %+v", stopped)
	}
	if v := controllerView(t, a); v == nil || v.State != wbStopped || !v.Closing || v.Seq != stopped.Seq {
		t.Errorf("status while the closing of COM9 is held up: %+v", v)
	}
	if p.isClosed() || !a.sv.live.controllerHolds("COM9") {
		t.Fatalf("while the closing of COM9 is held up: closed %v, COM9 held %v", p.isClosed(), a.sv.live.controllerHolds("COM9"))
	}
	if got := portListOf(t, a); got.Last != "" || got.LastNote != "COM9"+stoppedHoldNote || !slices.Equal(got.marked(), []string{"COM9"}) {
		t.Errorf("port list while the closing of COM9 is held up: %+v", got)
	}
	release()
	again := sentOnceLetGo(t, events, "COM9", stopped.Seq)
	if again.Note != stopped.Note {
		t.Errorf("note sent once COM9 was let go: %q, after %q", again.Note, stopped.Note)
	}
	waitEnded(t, w, 2*time.Second)
	if !p.isClosed() || a.sv.live.controllerHolds("COM9") {
		t.Errorf("once the reading had ended: closed %v, COM9 still held %v", p.isClosed(), a.sv.live.controllerHolds("COM9"))
	}
	if got := portListOf(t, a); got.Last != "COM9" || got.LastNote != "" || len(got.marked()) != 0 {
		t.Errorf("port list once COM9 was let go: %+v", got)
	}
}

// A fault in the clock of the controller's status ends the reading as a
// fault in its reader does, and the controller holds its port until its
// reading has ended: here the operating system holds up the closing of the
// port. Meanwhile its status says so (closing), the port list does not
// choose that port, which the tuner last answered on, Connect and Start on
// it are refused with the reason, and nothing is opened on it. Once it is
// closed, it is free: the program sends the status of the controller again,
// without closing, and the port list chooses the port again.
func TestAFaultInTheControllerClockHoldsThePortUntilItIsClosed(t *testing.T) {
	cb := newControllerBook()
	book := &portBook{}
	var armed atomic.Bool
	a := newControllerApp(t, cb, func(cfg *Config) {
		tunerLastOn(t, cfg, "COM9", "COM7", "COM9")
		cfg.OpenPort = book.open
		cfg.controllerTick = func() {
			if armed.CompareAndSwap(true, false) {
				panic("made-up fault in the clock of the controller")
			}
		}
	})
	events := followStream(t, a)
	startWideband(t, a, "COM9", "lambda")
	w := currentController(a)
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	release := p.holdClose()
	defer release()
	armed.Store(true)
	v := waitController(t, a, 3*time.Second, "stopped by the fault", func(v wbView) bool { return v.State == wbStopped })
	if v.Note != "Reading the wideband controller stopped because of an internal error (made-up fault in the clock of the controller). That is a defect in gc8tune. COM9 is closed as soon as the operating system lets go of it; start the controller again to read it." {
		t.Errorf("note: %q", v.Note)
	}
	time.Sleep(300 * time.Millisecond)
	if !a.sv.live.controllerHolds("COM9") {
		t.Fatal("COM9 no longer held while its closing is held up")
	}
	if v := controllerView(t, a); v == nil || v.State != wbStopped || !v.Closing {
		t.Errorf("status while the closing of COM9 is held up: %+v", v)
	} else if got := portListOf(t, a); got.Last != "" || got.LastNote != "COM9"+stoppedHoldNote || !slices.Equal(got.marked(), []string{"COM9"}) {
		t.Errorf("port list while the closing of COM9 is held up: %+v", got)
	}
	for _, name := range []string{"COM9", "com9"} {
		if code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": name}); code != 422 ||
			msg != name+" is still being opened or closed for the wideband controller, which was stopped. Nothing was opened or sent, and a link to the ECU that is up goes on as it was. Connect again once that has ended." {
			t.Errorf("Connect on %s while COM9 is being closed: %d %q", name, code, msg)
		}
	}
	if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"}); code != 422 ||
		msg != "COM9 is still being opened or closed for the wideband controller, which was stopped. Start it there once that has ended." {
		t.Errorf("Start on COM9 while it is being closed: %d %q", code, msg)
	}
	if book.named("COM9") != nil || len(cb.tries("COM9")) != 1 || p.isClosed() {
		t.Fatalf("while COM9 is being closed: opened for the ECU %v, tried by the controller %d time(s), closed %v", book.named("COM9") != nil, len(cb.tries("COM9")), p.isClosed())
	}
	release()
	waitEnded(t, w, 2*time.Second)
	if !p.isClosed() || a.sv.live.controllerHolds("COM9") {
		t.Errorf("once the reading had ended: closed %v, COM9 still held %v", p.isClosed(), a.sv.live.controllerHolds("COM9"))
	}
	again := sentOnceLetGo(t, events, "COM9", v.Seq)
	if again.Note != v.Note {
		t.Errorf("note sent once COM9 was let go: %q, after %q", again.Note, v.Note)
	}
	if now := controllerView(t, a); now == nil || now.State != wbStopped || now.Closing || now.Seq != again.Seq {
		t.Errorf("status once COM9 was let go: %+v", now)
	}
	if got := portListOf(t, a); got.Last != "COM9" || got.LastNote != "" || len(got.marked()) != 0 {
		t.Errorf("port list once COM9 was let go: %+v", got)
	}
	connectFor(t, a, map[string]any{"port": "COM9"})
}

// No attempt to open the controller's port begins once Stop has halted the
// reader: not where the reader was looking at the port list before it opens
// a lost port again, nor where it was about to change its state to
// starting. The reading ends there, and the status says stopped.
func TestNoOpeningOfTheControllerPortBeginsAfterStop(t *testing.T) {
	ended := func(t *testing.T, a *app, books *controllerBook, w *wideband, stopped <-chan int, tries int) {
		t.Helper()
		if code := <-stopped; code != 200 {
			t.Fatalf("Stop: %d", code)
		}
		waitEnded(t, w, 2*time.Second)
		if n := len(books.tries("COM9")); n != tries {
			t.Errorf("%d attempt(s) to open COM9 began after Stop", n-tries)
		}
		if v := controllerView(t, a); v == nil || v.State != wbStopped {
			t.Errorf("after Stop: %+v", v)
		}
	}
	t.Run("while it looks at the port list", func(t *testing.T) {
		aem := &enumerator.PortDetails{Name: "COM9", IsUSB: true, VID: "1A86", PID: "7523", SerialNumber: "AEM001"}
		var blocked atomic.Bool
		entered := make(chan struct{}, 1)
		release := make(chan struct{})
		books := newControllerBook()
		a := newControllerApp(t, books, func(cfg *Config) {
			cfg.ListPorts = func() []string { return []string{"COM9"} }
			cfg.portDetails = func() []*enumerator.PortDetails {
				if blocked.Load() {
					select {
					case entered <- struct{}{}:
					default:
					}
					<-release
				}
				c := *aem
				return []*enumerator.PortDetails{&c}
			}
			cfg.LinkWait = 3 * time.Second
		})
		startWideband(t, a, "COM9", "lambda")
		w := currentController(a)
		p := books.port(t, "COM9", 1)
		p.send(t, "\n1.00\n")
		waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
		blocked.Store(true)
		p.fail(errors.New("made-up fault: The device was removed."))
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			close(release)
			t.Fatal("the reader did not look at the port list")
		}
		tries := len(books.tries("COM9"))
		stopped := make(chan int, 1)
		go func() { stopped <- a.call("POST", "/api/live/wideband/stop", nil, nil) }()
		if !within(2*time.Second, func() bool { return halted(w) }) {
			close(release)
			t.Fatal("Stop did not halt the reader")
		}
		close(release)
		ended(t, a, books, w, stopped, tries)
	})
	t.Run("while it is about to change its state to starting", func(t *testing.T) {
		books := newControllerBook()
		books.set(func(b *controllerBook) { b.fail["COM9"] = errors.New("made-up fault: Access is denied.") })
		a := newControllerApp(t, books, func(cfg *Config) {
			cfg.ControllerRetryDelays = []time.Duration{400 * time.Millisecond}
			cfg.LinkWait = 3 * time.Second
		})
		startWideband(t, a, "COM9", "lambda")
		w := currentController(a)
		waitController(t, a, 2*time.Second, "lost", func(v wbView) bool { return v.State == wbLost })
		// The reader waits 400 ms after the failure, and then for sendMu to
		// change its state to starting.
		w.sendMu.Lock()
		time.Sleep(800 * time.Millisecond)
		tries := len(books.tries("COM9"))
		stopped := make(chan int, 1)
		go func() { stopped <- a.call("POST", "/api/live/wideband/stop", nil, nil) }()
		if !within(2*time.Second, func() bool { return halted(w) }) {
			w.sendMu.Unlock()
			t.Fatal("Stop did not halt the reader")
		}
		w.sendMu.Unlock()
		ended(t, a, books, w, stopped, tries)
	})
}

// The controller last started is kept for next time: its port, its unit
// and the USB ids and serial number the port list gave for its port. The
// next run gives it back with the port list, for the page to fill in its
// choice, and does not start it by itself. What cannot be started (the
// simulated car, another unit, no port) is not taken from the file.
func TestTheControllerIsRememberedForNextTime(t *testing.T) {
	list := &listedPorts{}
	list.set(&enumerator.PortDetails{Name: "COM9", IsUSB: true, VID: "0403", PID: "6001", SerialNumber: "AEM001"},
		&enumerator.PortDetails{Name: "COM10"})
	cb := newControllerBook()
	a := newListedApp(t, cb, list, nil)
	startWideband(t, a, "COM9", "afr")
	path := filepath.Join(a.sv.cfg.DataDir, liveSettingsFile)
	var kept struct {
		Wideband *widebandSettings `json:"wideband"`
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &kept); err != nil {
		t.Fatal(err)
	}
	want := &widebandSettings{Port: "COM9", Unit: "afr", USB: &usbIdentity{VID: "0403", PID: "6001", Serial: "AEM001"}}
	if !kept.Wideband.equal(want) {
		t.Fatalf("kept %s", data)
	}
	a.must("POST", "/api/live/wideband/stop", nil, nil)
	if after, _ := os.ReadFile(path); string(after) != string(data) {
		t.Errorf("Stop changed what is kept: %s", after)
	}

	cb2 := newControllerBook()
	b := newListedApp(t, cb2, list, func(cfg *Config) {
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg.DataDir, liveSettingsFile), data, 0o644); err != nil {
			t.Fatal(err)
		}
	})
	var ports struct {
		Wideband *widebandSettings `json:"wideband"`
		Ports    []struct {
			Name     string `json:"name"`
			Wideband bool   `json:"wideband"`
		} `json:"ports"`
	}
	b.must("GET", "/api/live/ports", nil, &ports)
	if !ports.Wideband.equal(want) {
		t.Errorf("given back with the ports: %+v", ports.Wideband)
	}
	for _, p := range ports.Ports {
		if p.Wideband {
			t.Errorf("%s marked as the controller's before any start", p.Name)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if v := controllerView(t, b); v != nil || len(cb2.tries("COM9")) != 0 {
		t.Errorf("started by itself: %+v, %d attempt(s)", v, len(cb2.tries("COM9")))
	}

	// Started on a port the list gives no USB details for: none is kept.
	startWideband(t, b, "COM10", "lambda")
	mem, _ := b.sv.liveMemory()
	if !mem.Wideband.equal(&widebandSettings{Port: "COM10", Unit: "lambda"}) {
		t.Errorf("kept for COM10: %+v", mem.Wideband)
	}

	dir := t.TempDir()
	for _, file := range []string{
		`{"wideband": {"port": "sim", "unit": "lambda"}}`,
		`{"wideband": {"port": "COM9", "unit": "volts"}}`,
		`{"wideband": {"port": "COM9", "unit": "AFR"}}`,
		`{"wideband": {"port": " ", "unit": "afr"}}`,
	} {
		path := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := loadLiveSettings(path)
		if err != nil || s.Wideband != nil {
			t.Errorf("%s: %+v, %v", file, s.Wideband, err)
		}
	}
	path = filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"wideband": {"port": " COM9 ", "unit": "lambda", "usb": {}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := loadLiveSettings(path); err != nil || !s.Wideband.equal(&widebandSettings{Port: "COM9", Unit: "lambda"}) {
		t.Errorf("a kept controller with empty USB details: %+v, %v", s.Wideband, err)
	}
}
