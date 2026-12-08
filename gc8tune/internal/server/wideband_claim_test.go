package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// From Start until Stop, the port of the wideband controller is not opened
// for the ECU: Connect on it is refused with the reason, however the port
// is written, and nothing is opened. A link to the ECU on another port
// runs at the same time, and a Connect naming the controller's port while
// it is up leaves it as it was. Once the controller is stopped, the port
// is the tuner's to take.
func TestThePortOfTheControllerIsNotOpenedForTheECU(t *testing.T) {
	cb := newControllerBook()
	book := &portBook{}
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.LinkWait = 2 * time.Second
	})
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	for _, name := range []string{"COM9", "com9", `\\.\COM9`} {
		code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": name})
		if code != 422 || msg != name+" is the port of the wideband controller, which is started on it. Nothing was opened or sent, and a link to the ECU that is up goes on as it was. Choose the tuner's port, or stop the wideband controller first." {
			t.Errorf("Connect on %s: %d %q", name, code, msg)
		}
	}
	if n := len(book.list()); n != 0 {
		t.Fatalf("%d port(s) opened for the ECU", n)
	}
	if v := controllerView(t, a); v.State != wbReading || p.isClosed() {
		t.Errorf("controller after the refused Connects: %+v", v)
	}

	connectFor(t, a, map[string]any{"port": "COM7"})
	p.send(t, "0.99\n")
	waitController(t, a, 2*time.Second, "a line while the link is up", func(v wbView) bool { return v.Accepted == 2 && v.State == wbReading })
	if code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": "COM9"}); code != 422 || !strings.Contains(msg, "is the port of the wideband controller") {
		t.Errorf("Connect on COM9 while the link is up: %d %q", code, msg)
	}
	waitLink(t, a, "the link on COM7", func(s linkStatus) bool { return s.State == "on" && s.Port == "COM7" })
	if book.named("COM9") != nil {
		t.Error("COM9 opened for the ECU")
	}

	a.must("POST", "/api/live/disconnect", nil, nil)
	a.must("POST", "/api/live/wideband/stop", nil, nil)
	if !p.isClosed() {
		t.Error("the controller's port is open after Stop")
	}
	connectFor(t, a, map[string]any{"port": "COM9"})
	if book.named("COM9") == nil {
		t.Error("COM9 not opened for the ECU once the controller was stopped")
	}
}

// The controller is not started on the simulated car, nor on the port of
// a link to the ECU that is connecting or up, however the port is written,
// nor a second time; nor without a port or a unit it knows. Nothing is
// opened for it then.
func TestTheControllerIsNotStartedOnThePortOfTheLink(t *testing.T) {
	cb := newControllerBook()
	book := &portBook{delay: map[string]time.Duration{"COM7": 1500 * time.Millisecond}}
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.LinkWait = 3 * time.Second
	})
	start := func(port, unit string) (int, string) {
		t.Helper()
		return a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": port, "unit": unit})
	}
	for _, c := range []struct{ port, unit, msg string }{
		{"", "lambda", "Choose the port the wideband controller is on."},
		{" ", "lambda", "Choose the port the wideband controller is on."},
		{"COM9", "", "Say what the controller is set to send: lambda or AFR."},
		{"COM9", "volts", "Say what the controller is set to send: lambda or AFR."},
		{"sim", "lambda", "The simulated car is not a serial port: no wideband controller can be read there."},
		{"SIM", "afr", "The simulated car is not a serial port: no wideband controller can be read there."},
	} {
		if code, msg := start(c.port, c.unit); code != 422 || msg != c.msg {
			t.Errorf("Start on %q in %q: %d %q", c.port, c.unit, code, msg)
		}
	}

	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
	for _, name := range []string{"COM7", "com7"} {
		if code, msg := start(name, "lambda"); code != 422 || msg != "The link to the ECU is connecting on "+name+", so the wideband controller is not started there. Choose the controller's own port." {
			t.Errorf("Start on %s while the link connects: %d %q", name, code, msg)
		}
	}
	waitLink(t, a, "the link up", func(s linkStatus) bool { return s.State == "on" })
	if code, msg := start("COM7", "afr"); code != 422 || msg != "The link to the ECU is up on COM7, so the wideband controller is not started there. Choose the controller's own port." {
		t.Errorf("Start on COM7 while the link is up: %d %q", code, msg)
	}
	startWideband(t, a, "COM9", "lambda")
	if code, msg := start("COM10", "lambda"); code != 422 || msg != "The wideband controller is already started on COM9. Stop it first." {
		t.Errorf("a second Start: %d %q", code, msg)
	}
	if n := len(cb.tries("COM7")) + len(cb.tries("com7")) + len(cb.tries("COM10")); n != 0 {
		t.Errorf("%d attempt(s) to open a refused port for the controller", n)
	}
	waitLink(t, a, "the link still up", func(s linkStatus) bool { return s.State == "on" && s.Port == "COM7" })
}

// Nor is it started on the port of a link to the ECU that is lost and being
// brought back. Once that link has ended, the port is free.
func TestTheControllerIsNotStartedOnThePortOfALinkBeingBroughtBack(t *testing.T) {
	ports := &bluetoothPorts{}
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = 20 * time.Second
	})
	recordOnCOM7(t, a)
	ports.loseLink()
	waitHold(t, a, 5*time.Second, "the link being brought back", func(s holdStatus) bool { return s.State == "reconnecting" })
	if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM7", "unit": "lambda"}); code != 422 ||
		msg != "The link to the ECU is being brought back on COM7, so the wideband controller is not started there. Choose the controller's own port." {
		t.Errorf("Start on COM7 while the link is brought back: %d %q", code, msg)
	}
	if n := len(cb.tries("COM7")); n != 0 {
		t.Errorf("COM7 opened %d time(s) for the controller", n)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	waitHold(t, a, 5*time.Second, "the link off", func(s holdStatus) bool { return s.State == "off" })
	startWideband(t, a, "COM7", "lambda")
	cb.port(t, "COM7", 1)
}

// Nor on the port a lost link is being brought back on, where that is
// another number of the tuner's Bluetooth device than the one the link was
// lost on: here while the first attempt there is still opening the port,
// and the status of the link still names the port it was lost on; nor on
// that port. Once the link is back on the new number, the old one is free.
func TestTheControllerIsNotStartedOnThePortALostLinkIsTriedOn(t *testing.T) {
	A := newAdapter(deviceA, 1000)
	b := newBench()
	b.at["COM7"] = A
	var held atomic.Bool
	var waiting atomic.Int32
	gate := make(chan struct{})
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if name == "COM15" && held.Load() {
				waiting.Add(1)
				<-gate
			}
			return b.open(name)
		}
		cfg.ListPorts = b.names
		cfg.btInventory = b.inventory
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = 20 * time.Second
	})
	recordOnA(t, a)
	held.Store(true)
	b.set(func(b *bench) {
		delete(b.at, "COM7")
		b.at["COM15"] = A
	})
	A.last().gone.Store(true)
	if !within(6*time.Second, func() bool { return waiting.Load() == 1 }) {
		t.Fatal("no attempt on COM15")
	}
	if st := waitHold(t, a, time.Second, "the link being brought back", func(s holdStatus) bool { return s.State == "reconnecting" }); st.Port != "COM7" {
		t.Errorf("status names %q while the first attempt opens COM15", st.Port)
	}
	for _, port := range []string{"COM15", "COM7"} {
		if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": port, "unit": "lambda"}); code != 422 ||
			msg != "The link to the ECU is being brought back on "+port+", so the wideband controller is not started there. Choose the controller's own port." {
			t.Errorf("Start on %s while the link is tried on COM15: %d %q", port, code, msg)
		}
	}
	if n := len(cb.tries("COM15")) + len(cb.tries("COM7")); n != 0 {
		t.Errorf("%d attempt(s) to open a port of the link for the controller", n)
	}
	close(gate)
	back := waitHold(t, a, 6*time.Second, "the link back on COM15", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if back.Port != "COM15" {
		t.Fatalf("back on %q", back.Port)
	}
	startWideband(t, a, "COM7", "lambda")
	cb.port(t, "COM7", 1)
}

// findSkipReply is the answer of "Find the tuner", with the ports it did
// not ask.
type findSkipReply struct {
	Results []struct {
		Port     string `json:"port"`
		Answered bool   `json:"answered"`
		Skipped  bool   `json:"skipped"`
		Note     string `json:"note"`
	} `json:"results"`
	Found string `json:"found"`
	Note  string `json:"note"`
}

// "Find the tuner" does not open the port of the wideband controller: the
// answer lists it as not asked, with the reason, and the controller goes on
// reading. Where it is the only port listed, the answer says that no port
// was asked.
func TestFindTheTunerDoesNotAskThePortOfTheController(t *testing.T) {
	ports := newFindPorts("COM4")
	defer close(ports.slow)
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = ports.list
		cfg.ProbeWait = time.Second
	})
	startWideband(t, a, "COM3", "lambda")
	p := cb.port(t, "COM3", 1)
	p.send(t, "\n1.00\n")
	var got findSkipReply
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "COM4" || len(got.Results) != 4 {
		t.Fatalf("found %q: %+v", got.Found, got.Results)
	}
	for _, r := range got.Results {
		skipped := r.Port == "COM3"
		if r.Skipped != skipped {
			t.Errorf("%s: skipped %v", r.Port, r.Skipped)
		}
		if skipped && (r.Answered || r.Note != "not asked: it is the port of the wideband controller, which is started on it, so it was not opened and nothing was sent to it") {
			t.Errorf("COM3: %+v", r)
		}
	}
	if n := len(ports.ports("COM3")); n != 0 {
		t.Errorf("COM3 opened %d time(s) by the search", n)
	}
	if port, _ := readLastPort(t, a); port != "COM4" {
		t.Errorf("kept %q", port)
	}
	p.send(t, "0.99\n")
	waitController(t, a, 2*time.Second, "reading after the search", func(v wbView) bool { return v.State == wbReading && v.Accepted == 2 })
	if p.isClosed() {
		t.Error("the controller's port was closed by the search")
	}

	cb2 := newControllerBook()
	book := &portBook{}
	b := newControllerApp(t, cb2, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.ListPorts = func() []string { return []string{"COM3"} }
	})
	startWideband(t, b, "com3", "afr")
	got = findSkipReply{}
	b.must("POST", "/api/live/find", nil, &got)
	if got.Found != "" || len(got.Results) != 1 || !got.Results[0].Skipped ||
		got.Note != "No port was asked: the only serial port listed is the port of the wideband controller, which is started on it. Pair the tuner in the Windows Bluetooth settings (with the ignition on and the tuner plugged in), then look again." {
		t.Errorf("only the controller's port listed: %+v", got)
	}
	if n := len(book.list()); n != 0 {
		t.Errorf("%d port(s) opened by the search", n)
	}
}

// While "Find the tuner" asks the ports, the controller is not started:
// Start is refused with the reason, and nothing is opened for it. Once the
// search is over, it starts.
func TestTheControllerIsNotStartedWhileFindTheTunerAsksThePorts(t *testing.T) {
	ports := newFindPorts("COM4")
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = ports.list
		cfg.ProbeWait = 3 * time.Second
	})
	done := make(chan int, 1)
	go func() { done <- a.call("POST", "/api/live/find", nil, nil) }()
	if !within(3*time.Second, func() bool { return a.sv.finding.Load() && len(ports.ports("COM4")) > 0 }) {
		t.Fatal("the search did not begin")
	}
	for _, port := range []string{"COM3", "COM4"} {
		if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": port, "unit": "lambda"}); code != 422 ||
			msg != `"Find the tuner" is asking every serial port the wideband controller does not hold for the ECU's identification. Start the wideband controller once it has finished.` {
			t.Errorf("Start on %s during the search: %d %q", port, code, msg)
		}
	}
	close(ports.slow)
	if code := <-done; code != 200 {
		t.Fatalf("search: %d", code)
	}
	if n := len(cb.tries("COM3")) + len(cb.tries("COM4")); n != 0 {
		t.Errorf("%d attempt(s) to open a port for the controller during the search", n)
	}
	if v := controllerView(t, a); v != nil {
		t.Errorf("controller after the refused Start: %+v", v)
	}
	startWideband(t, a, "COM3", "lambda")
	cb.port(t, "COM3", 1)
}

// A Start that came before "Find the tuner" began and waited for it is
// refused once the search is over, as one that comes during the search
// is; nothing is opened for it. Here the search and the Start both wait
// for a step of the link to end, the search first.
func TestAStartThatWaitedForASearchIsRefused(t *testing.T) {
	ports := newFindPorts("COM4")
	close(ports.slow)
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = ports.list
		cfg.ProbeWait = time.Second
	})
	type reply struct {
		code int
		msg  string
	}
	a.sv.linkMu.Lock()
	found, started := make(chan int, 1), make(chan reply, 1)
	go func() { found <- a.call("POST", "/api/live/find", nil, nil) }()
	time.Sleep(300 * time.Millisecond)
	go func() {
		var e struct {
			Error string `json:"error"`
		}
		code := a.call("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"}, &e)
		started <- reply{code, e.Error}
	}()
	time.Sleep(300 * time.Millisecond)
	a.sv.linkMu.Unlock()
	if code := <-found; code != 200 {
		t.Fatalf("search: %d", code)
	}
	if r := <-started; r.code != 422 ||
		r.msg != `"Find the tuner" is asking every serial port the wideband controller does not hold for the ECU's identification. Start the wideband controller once it has finished.` {
		t.Errorf("Start that waited for the search: %d %q", r.code, r.msg)
	}
	if n := len(cb.tries("COM9")); n != 0 {
		t.Errorf("COM9 opened %d time(s) for the controller", n)
	}
	if v := controllerView(t, a); v != nil {
		t.Errorf("controller after the refused Start: %+v", v)
	}
	startWideband(t, a, "COM9", "lambda")
	cb.port(t, "COM9", 1)
}

// A port a link to the ECU began to open is not the controller's until the
// link has closed it again, or the opening failed, also where the link has
// gone on without it: here the opening has not come back when the time for
// connecting runs out, or when Disconnect stops waiting for it. Start on
// that port is refused with the reason, however the port is written, and
// opens nothing; once the port that opened late is closed, the controller
// starts there. An opening that failed, and a fault while the port opens,
// end the opening as well.
func TestTheControllerIsNotStartedOnAPortStillBeingOpenedForTheLink(t *testing.T) {
	for _, c := range []struct {
		name string
		mod  func(cfg *Config)
		end  func(t *testing.T, a *app)
	}{
		{"the time for connecting ran out", func(cfg *Config) { cfg.ConnectTimeout = 300 * time.Millisecond }, func(t *testing.T, a *app) {}},
		{"Disconnect stopped waiting", func(cfg *Config) { cfg.LinkWait = 300 * time.Millisecond }, func(t *testing.T, a *app) {
			a.must("POST", "/api/live/disconnect", nil, nil)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			book := &portBook{}
			gate := make(chan struct{})
			release := sync.OnceFunc(func() { close(gate) })
			defer release()
			var opening, whileOpen atomic.Int32
			cb := newControllerBook()
			a := newControllerApp(t, cb, func(cfg *Config) {
				cfg.OpenPort = func(name string) (ssm.Port, error) {
					opening.Add(1)
					<-gate
					return book.open(name)
				}
				cfg.OpenController = func(name string) (controllerPort, error) {
					if p := book.named("COM9"); p != nil && p.closed.Load() == 0 {
						whileOpen.Add(1)
					}
					return cb.open(name)
				}
				c.mod(cfg)
			})
			a.must("POST", "/api/live/connect", map[string]any{"port": "COM9"}, nil)
			if !within(3*time.Second, func() bool { return opening.Load() == 1 }) {
				t.Fatal("the link did not begin to open COM9")
			}
			c.end(t, a)
			waitLink(t, a, "the link off", func(s linkStatus) bool { return s.State == "off" })
			for _, name := range []string{"COM9", "com9", `\\.\COM9`} {
				if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": name, "unit": "lambda"}); code != 422 ||
					msg != name+" is still being opened or closed for the link to the ECU. Start the wideband controller once that has ended." {
					t.Errorf("Start on %s while the link's opening has not come back: %d %q", name, code, msg)
				}
			}
			if n := len(cb.tries("COM9")) + len(cb.tries("com9")) + len(cb.tries(`\\.\COM9`)); n != 0 {
				t.Errorf("%d attempt(s) to open the port for the controller", n)
			}
			release()
			if !within(5*time.Second, func() bool {
				code, _ := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"})
				return code == 200
			}) {
				t.Fatal("the controller was not started once the link's port was closed")
			}
			cb.port(t, "COM9", 1)
			if p := book.named("COM9"); p == nil || p.closed.Load() == 0 || p.writes.Load() != 0 {
				t.Errorf("the port the link opened late: %+v", p)
			}
			if n := whileOpen.Load(); n != 0 {
				t.Errorf("the controller opened COM9 %d time(s) while the link had it open", n)
			}
		})
	}
	t.Run("a fault while opening", func(t *testing.T) {
		cb := newControllerBook()
		a := newControllerApp(t, cb, func(cfg *Config) {
			cfg.OpenPort = func(name string) (ssm.Port, error) { panic("made-up fault while opening " + name) }
		})
		a.must("POST", "/api/live/connect", map[string]any{"port": "COM9"}, nil)
		st := waitLink(t, a, "the link ended by the fault", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
		if !strings.Contains(st.Error, "made-up fault while opening COM9") {
			t.Errorf("the link ended with %q", st.Error)
		}
		startWideband(t, a, "COM9", "lambda")
		cb.port(t, "COM9", 1)
	})
	t.Run("an opening that failed", func(t *testing.T) {
		cb := newControllerBook()
		a := newControllerApp(t, cb, func(cfg *Config) {
			cfg.OpenPort = func(name string) (ssm.Port, error) { return nil, errors.New("made-up fault") }
		})
		a.must("POST", "/api/live/connect", map[string]any{"port": "COM9"}, nil)
		st := waitLink(t, a, "the link ended by the opening that failed", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
		if !strings.Contains(st.Error, "COM9 could not be opened: made-up fault.") {
			t.Errorf("the link ended with %q", st.Error)
		}
		startWideband(t, a, "COM9", "lambda")
		cb.port(t, "COM9", 1)
	})
}

// A link to the ECU that was given up before the opening of its port began
// opens nothing: here the time for connecting runs out while the link reads
// Windows' records of the port, the controller is started on that port,
// and the link then goes on. The port is not opened for the ECU, and the
// controller goes on reading.
func TestALinkGivenUpBeforeItsOpeningBeganOpensNothing(t *testing.T) {
	book := &portBook{}
	var armed atomic.Bool
	var reached atomic.Int32
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.ConnectTimeout = 300 * time.Millisecond
		cfg.btInventory = func() btInventory {
			if armed.CompareAndSwap(true, false) {
				reached.Add(1)
				<-gate
			}
			return btInventory{}
		}
	})
	armed.Store(true)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM9"}, nil)
	if !within(3*time.Second, func() bool { return reached.Load() == 1 }) {
		t.Fatal("the link did not read Windows' records of the port")
	}
	waitLink(t, a, "the time for connecting run out", func(s linkStatus) bool { return s.State == "off" })
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	release()
	p.send(t, "\n1.00\n")
	time.Sleep(300 * time.Millisecond)
	if n := len(book.list()); n != 0 {
		t.Fatalf("%d port(s) opened for the ECU by a link given up before it began to open COM9", n)
	}
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading && v.Accepted == 1 })
	if p.isClosed() {
		t.Error("the controller's port was closed")
	}
}

// gatedClosePort is a port whose Close waits until gate is closed, as the
// operating system can hold up the closing of a port.
type gatedClosePort struct {
	ssm.Port
	gate <-chan struct{}
}

func (p gatedClosePort) Close() error {
	<-p.gate
	return p.Port.Close()
}

// Nor is the controller started on a port "Find the tuner" has not let go
// of: one whose opening had not come back when the search reported on it,
// and one the search had not got closed again. Start on it is refused with
// the reason and opens nothing; once the port is closed, the controller
// starts there.
func TestTheControllerIsNotStartedOnAPortFindTheTunerHasNotLetGo(t *testing.T) {
	for _, c := range []struct {
		name    string
		closing bool
	}{{"still opening", false}, {"still closing", true}} {
		t.Run(c.name, func(t *testing.T) {
			gate := make(chan struct{})
			release := sync.OnceFunc(func() { close(gate) })
			defer release()
			var closed atomic.Int32
			cb := newControllerBook()
			a := newControllerApp(t, cb, func(cfg *Config) {
				cfg.ListPorts = func() []string { return []string{"COM9"} }
				cfg.ProbeWait = 300 * time.Millisecond
				cfg.ProbeCloseWait = 300 * time.Millisecond
				cfg.OpenPort = func(name string) (ssm.Port, error) {
					if !c.closing {
						<-gate
					}
					e := ssm.NewSimECU()
					e.Echo = true
					return gatedClosePort{Port: closeCount{e, &closed}, gate: gate}, nil
				}
			})
			var got findSkipReply
			a.must("POST", "/api/live/find", nil, &got)
			if len(got.Results) != 1 || got.Results[0].Skipped {
				t.Fatalf("search: %+v", got)
			}
			if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"}); code != 422 ||
				msg != `COM9 is still being opened or closed by "Find the tuner". Start the wideband controller once that has ended.` {
				t.Errorf("Start on COM9: %d %q", code, msg)
			}
			if n := len(cb.tries("COM9")); n != 0 {
				t.Errorf("COM9 opened %d time(s) for the controller", n)
			}
			release()
			if !within(5*time.Second, func() bool {
				code, _ := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"})
				return code == 200
			}) {
				t.Fatal("the controller was not started once the search had closed the port")
			}
			cb.port(t, "COM9", 1)
			if closed.Load() != 1 {
				t.Errorf("the search's port closed %d time(s)", closed.Load())
			}
		})
	}
}

// closeCount counts the closings of a port.
type closeCount struct {
	ssm.Port
	n *atomic.Int32
}

func (p closeCount) Close() error {
	p.n.Add(1)
	return p.Port.Close()
}

// The note that a port is being opened for the ECU is kept under the name
// of the port however it is written, and says who is opening it: the
// link, "Find the tuner", or both. Its end ends it once, however often it
// is called: after an opening that failed has ended it, the fault path of
// the link may call it again.
func TestAnOpeningForTheECUIsNotedByItsPortUntilItHasEnded(t *testing.T) {
	l := newLive()
	failed := l.openingForECU("COM9", false)
	failed()
	failed()
	if by := l.ecuOpeningOn("COM9"); by != "" {
		t.Errorf("an opening that has ended: %q", by)
	}
	link := l.openingForECU(`\\.\com9`, false)
	if by := l.ecuOpeningOn("COM9"); by != "for the link to the ECU" {
		t.Errorf("an opening by the link: %q", by)
	}
	find := l.openingForECU("Com9", true)
	if by := l.ecuOpeningOn("COM9"); by != `for the link to the ECU and by "Find the tuner"` {
		t.Errorf("openings by the link and by the search: %q", by)
	}
	link()
	if by := l.ecuOpeningOn("COM9"); by != `by "Find the tuner"` {
		t.Errorf("an opening by the search: %q", by)
	}
	find()
	if by := l.ecuOpeningOn("COM9"); by != "" || len(l.ecuOpen) != 0 {
		t.Errorf("once both have ended: %q, %v", by, l.ecuOpen)
	}
}

// The port of a controller that was stopped is held until its reading has
// ended, also where Stop gave up waiting for an opening of the port that
// did not come back: Connect on it is refused, the port list marks it and
// does not choose it for the tuner, "Find the tuner" does not ask it, and
// the controller is not started there again, each with the reason; it may
// be started on another port. Nothing is opened on it meanwhile. Once the
// opening has come back and the port is closed, it is free.
func TestThePortOfAStoppedControllerIsHeldUntilItsReadingHasEnded(t *testing.T) {
	book := &portBook{}
	cb := newControllerBook()
	stuck := make(chan struct{})
	release := sync.OnceFunc(func() { close(stuck) })
	defer release()
	cb.set(func(b *controllerBook) { b.stuck["COM9"] = stuck })
	// openOnCOM9 says whether a port the controller opened on COM9 is
	// still open.
	openOnCOM9 := func() bool {
		cb.mu.Lock()
		defer cb.mu.Unlock()
		for _, q := range cb.opened["COM9"] {
			if !q.isClosed() {
				return true
			}
		}
		return false
	}
	var overlap atomic.Int32
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.ListPorts = func() []string { return []string{"COM9", "COM10"} }
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if portKey(name) == "COM9" && openOnCOM9() {
				overlap.Add(1)
			}
			return book.open(name)
		}
		cfg.LinkWait = 300 * time.Millisecond
		cfg.ProbeWait = time.Second
	})
	startWideband(t, a, "COM9", "lambda")
	if !within(2*time.Second, func() bool { return len(cb.tries("COM9")) == 1 }) {
		t.Fatal("no attempt to open COM9")
	}
	w := currentController(a)
	var st struct {
		Wideband *wbView `json:"wideband"`
	}
	a.must("POST", "/api/live/wideband/stop", nil, &st)
	if st.Wideband == nil || st.Wideband.State != wbStopped || !strings.HasPrefix(st.Wideband.Note, "The reading of COM9 had not ended 0.3 s after Stop") {
		t.Fatalf("after Stop: %+v", st.Wideband)
	}

	for _, name := range []string{"COM9", "com9"} {
		if code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": name}); code != 422 ||
			msg != name+" is still being opened or closed for the wideband controller, which was stopped. Nothing was opened or sent, and a link to the ECU that is up goes on as it was. Connect again once that has ended." {
			t.Errorf("Connect on %s: %d %q", name, code, msg)
		}
	}
	var listed struct {
		Ports []struct {
			Name     string `json:"name"`
			Wideband bool   `json:"wideband"`
		} `json:"ports"`
		Last     string `json:"last"`
		LastNote string `json:"lastNote"`
	}
	a.must("GET", "/api/live/ports?port=COM9", nil, &listed)
	if listed.Last != "" || listed.LastNote != "COM9 is still being opened or closed for the wideband controller, which was stopped, so it is not chosen for the tuner." {
		t.Errorf("port list asked about COM9: last %q, note %q", listed.Last, listed.LastNote)
	}
	for _, q := range listed.Ports {
		if q.Wideband != (q.Name == "COM9") {
			t.Errorf("%s marked as the controller's: %v", q.Name, q.Wideband)
		}
	}
	var got findSkipReply
	a.must("POST", "/api/live/find", nil, &got)
	if len(got.Results) != 2 || got.Found != "COM10" ||
		got.Results[0].Port != "COM10" || got.Results[0].Skipped ||
		got.Results[1].Port != "COM9" || !got.Results[1].Skipped || got.Results[1].Answered ||
		got.Results[1].Note != "not asked: it is still being opened or closed for the wideband controller, which was stopped, so it was not opened and nothing was sent to it" {
		t.Errorf("search: %+v", got)
	}
	if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"}); code != 422 ||
		msg != "COM9 is still being opened or closed for the wideband controller, which was stopped. Start it there once that has ended." {
		t.Errorf("Start on COM9: %d %q", code, msg)
	}
	startWideband(t, a, "COM10", "afr")
	cb.port(t, "COM10", 1)
	got = findSkipReply{}
	a.must("POST", "/api/live/find", nil, &got)
	notes := map[string]string{}
	for _, r := range got.Results {
		if r.Skipped {
			notes[r.Port] = r.Note
		}
	}
	if got.Found != "" || len(got.Results) != 2 || len(notes) != 2 ||
		notes["COM9"] != "not asked: it is still being opened or closed for the wideband controller, which was stopped, so it was not opened and nothing was sent to it" ||
		notes["COM10"] != "not asked: it is the port of the wideband controller, which is started on it, so it was not opened and nothing was sent to it" ||
		got.Note != "No port was asked: every serial port listed is held by a wideband controller. Pair the tuner in the Windows Bluetooth settings (with the ignition on and the tuner plugged in), then look again." {
		t.Errorf("search with both ports held: %+v", got)
	}
	a.must("POST", "/api/live/wideband/stop", nil, nil)
	if p := book.named("COM9"); p != nil {
		t.Fatal("COM9 opened for the ECU while the stopped controller held it")
	}

	release()
	waitEnded(t, w, 2*time.Second)
	if a.sv.live.controllerHolds("COM9") || !cb.port(t, "COM9", 1).isClosed() {
		t.Errorf("once the reading had ended: COM9 held %v, closed %v", a.sv.live.controllerHolds("COM9"), cb.port(t, "COM9", 1).isClosed())
	}
	connectFor(t, a, map[string]any{"port": "COM9"})
	if n := overlap.Load(); n != 0 {
		t.Errorf("COM9 opened for the ECU %d time(s) while the controller had it open", n)
	}
}

// Nor on the port a lost link was lost on, while the attempts to bring it
// back are made on another number of the tuner's Bluetooth device and fail
// there: the status then names the port of the last attempt, not the one
// the link was lost on. Once the link is back on the new number, the old
// one is free.
func TestTheControllerIsNotStartedOnThePortALostLinkWasLostOn(t *testing.T) {
	A := newAdapter(deviceA, 1000)
	b := newBench()
	b.at["COM7"] = A
	var failing atomic.Bool
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if name == "COM15" && failing.Load() {
				return nil, errors.New("made-up fault: Access is denied.")
			}
			return b.open(name)
		}
		cfg.ListPorts = b.names
		cfg.btInventory = b.inventory
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 300 * time.Millisecond}
		cfg.HoldFor = 20 * time.Second
	})
	recordOnA(t, a)
	failing.Store(true)
	b.set(func(b *bench) {
		delete(b.at, "COM7")
		b.at["COM15"] = A
	})
	A.last().gone.Store(true)
	waitHold(t, a, 6*time.Second, "a failed attempt on COM15", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1 && s.Port == "COM15"
	})
	for _, port := range []string{"COM7", "COM15"} {
		if code, msg := a.errorOf("POST", "/api/live/wideband/start", map[string]any{"port": port, "unit": "lambda"}); code != 422 ||
			msg != "The link to the ECU is being brought back on "+port+", so the wideband controller is not started there. Choose the controller's own port." {
			t.Errorf("Start on %s while the attempts on COM15 fail: %d %q", port, code, msg)
		}
	}
	if n := len(cb.tries("COM7")) + len(cb.tries("COM15")); n != 0 {
		t.Errorf("%d attempt(s) to open a port of the link for the controller", n)
	}
	failing.Store(false)
	back := waitHold(t, a, 6*time.Second, "the link back on COM15", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if back.Port != "COM15" {
		t.Fatalf("back on %q", back.Port)
	}
	startWideband(t, a, "COM7", "lambda")
	cb.port(t, "COM7", 1)
}

// A lost link to the ECU is not brought back on the port of the wideband
// controller. Here Windows lists the tuner's outgoing port under the
// number the controller was started on, while the link is lost: every
// attempt says so and opens nothing, and the controller goes on reading.
// Once the controller is stopped, the attempts say so while its port is
// still being closed, and open nothing; once it is closed, the link comes
// back there.
func TestALostLinkIsNotBroughtBackOnThePortOfTheController(t *testing.T) {
	A := newAdapter(deviceA, 1000)
	b := newBench()
	b.at["COM7"] = A
	cb := newControllerBook()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = b.open
		cfg.ListPorts = b.names
		cfg.btInventory = b.inventory
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = 20 * time.Second
	})
	recordOnA(t, a)
	startWideband(t, a, "COM15", "lambda")
	p := cb.port(t, "COM15", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })

	b.set(func(b *bench) {
		delete(b.at, "COM7")
		b.at["COM15"] = A
	})
	A.last().gone.Store(true)
	st := waitHold(t, a, 6*time.Second, "attempts on the controller's port", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 3
	})
	if st.Retry.Last != "COM15 is the port of the wideband controller, which is started on it, so it is not opened for the link to the ECU." {
		t.Errorf("last attempt: %q", st.Retry.Last)
	}
	b.mu.Lock()
	opened := b.opens["COM15"]
	b.mu.Unlock()
	if opened != 0 {
		t.Fatalf("COM15 opened %d time(s) for the ECU", opened)
	}
	p.send(t, "0.98\n")
	waitController(t, a, 2*time.Second, "reading while the link is lost", func(v wbView) bool { return v.State == wbReading && v.Accepted == 2 })
	var listed struct {
		Ports []struct {
			Name     string `json:"name"`
			Wideband bool   `json:"wideband"`
		} `json:"ports"`
	}
	a.must("GET", "/api/live/ports", nil, &listed)
	for _, q := range listed.Ports {
		if q.Wideband != (q.Name == "COM15") {
			t.Errorf("%s marked as the controller's: %v", q.Name, q.Wideband)
		}
	}

	release := p.holdClose()
	defer release()
	a.must("POST", "/api/live/wideband/stop", nil, nil)
	waitHold(t, a, 6*time.Second, "attempts while the controller's port is being closed", func(s holdStatus) bool {
		return s.State == "reconnecting" && s.Retry != nil &&
			s.Retry.Last == "COM15 is still being opened or closed for the wideband controller, which was stopped, so it is not opened for the link to the ECU."
	})
	b.mu.Lock()
	opened = b.opens["COM15"]
	b.mu.Unlock()
	if opened != 0 || p.isClosed() {
		t.Fatalf("while the controller's port is being closed: COM15 opened %d time(s) for the ECU, closed %v", opened, p.isClosed())
	}
	release()
	back := waitHold(t, a, 6*time.Second, "the link back on COM15", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if back.Port != "COM15" || !p.isClosed() {
		t.Errorf("once the controller's port was closed: %+v, controller's port closed %v", back, p.isClosed())
	}
}

// The port the tuner last answered on is not chosen for it while the
// wideband controller holds that port, also when the page asks about it
// by name; the port list marks the controller's port and gives back the
// controller last started. Nor is the controller's port kept as the
// tuner's. Once the controller is stopped, the port is chosen and kept
// again.
func TestTheTunersPortIsNotChosenWhileTheControllerHoldsIt(t *testing.T) {
	type reply struct {
		Ports []struct {
			Name     string `json:"name"`
			Wideband bool   `json:"wideband"`
		} `json:"ports"`
		Last     string            `json:"last"`
		LastNote string            `json:"lastNote"`
		Withheld map[string]string `json:"withheld"`
		Wideband *widebandSettings `json:"wideband"`
	}
	withSettings := func(t *testing.T, settings string, names []string, bt map[string]btPort) func(cfg *Config) {
		return func(cfg *Config) {
			if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg.DataDir, liveSettingsFile), []byte(settings), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg.ListPorts = func() []string { return names }
			cfg.btInventory = func() btInventory { return fullInventory(bt) }
		}
	}
	marked := func(r reply) []string {
		var out []string
		for _, p := range r.Ports {
			if p.Wideband {
				out = append(out, p.Name)
			}
		}
		return out
	}
	const held = "COM9 is the port of the wideband controller, which is started on it, so it is not chosen for the tuner."

	cb := newControllerBook()
	a := newControllerApp(t, cb, withSettings(t, `{"lastPort": "COM9"}`, []string{"COM7", "COM9"}, map[string]btPort{}))
	var got reply
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "COM9" || got.LastNote != "" || got.Wideband != nil || len(marked(got)) != 0 {
		t.Fatalf("before the controller is started: %+v", got)
	}
	startWideband(t, a, "COM9", "afr")
	got = reply{}
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "" || got.LastNote != held || got.Withheld != nil {
		t.Errorf("while the controller holds COM9: %+v", got)
	}
	if m := marked(got); !slices.Equal(m, []string{"COM9"}) {
		t.Errorf("ports marked as the controller's: %v", m)
	}
	if !got.Wideband.equal(&widebandSettings{Port: "COM9", Unit: "afr"}) {
		t.Errorf("controller given back: %+v", got.Wideband)
	}
	got = reply{}
	a.must("GET", "/api/live/ports?port=com9", nil, &got)
	if got.Last != "" || !strings.HasPrefix(got.LastNote, "com9 is the port of the wideband controller") {
		t.Errorf("asked about com9: %+v", got)
	}

	a.sv.rememberPort("COM7", portIdentity{})
	a.sv.rememberPort("COM9", portIdentity{})
	a.sv.rememberPort(`\\.\com9`, portIdentity{})
	if port, _ := readLastPort(t, a); port != "COM7" {
		t.Errorf("kept %q while the controller holds COM9", port)
	}

	a.must("POST", "/api/live/wideband/stop", nil, nil)
	a.sv.rememberPort("COM9", portIdentity{})
	if port, _ := readLastPort(t, a); port != "COM9" {
		t.Errorf("kept %q once the controller was stopped", port)
	}
	got = reply{}
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "COM9" || got.LastNote != "" || len(marked(got)) != 0 {
		t.Errorf("once the controller was stopped: %+v", got)
	}

	// A Bluetooth port remembered with its device: no device is offered to
	// go with the port either.
	cb2 := newControllerBook()
	b := newControllerApp(t, cb2, withSettings(t, `{"lastPort": "COM9", "lastDevice": "00:11:22:33:AA:BB"}`, []string{"COM9"},
		map[string]btPort{"COM9": {Outgoing: true, Address: deviceA}}))
	startWideband(t, b, "COM9", "lambda")
	got = reply{}
	b.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "" || got.LastNote != held || got.Withheld != nil {
		t.Errorf("Bluetooth port held by the controller: %+v", got)
	}
}

// Disconnect ends the link to the ECU and leaves the controller as it is:
// its port stays open and it goes on reading, also through the next
// Connect.
func TestDisconnectLeavesTheControllerReading(t *testing.T) {
	cb := newControllerBook()
	book := &portBook{}
	a := newControllerApp(t, cb, func(cfg *Config) { cfg.OpenPort = book.open })
	connectFor(t, a, map[string]any{"port": "COM7"})
	startWideband(t, a, "COM9", "lambda")
	p := cb.port(t, "COM9", 1)
	p.send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	a.must("POST", "/api/live/disconnect", nil, nil)
	waitLink(t, a, "the link off", func(s linkStatus) bool { return s.State == "off" })
	if book.stillOpen() != 0 {
		t.Errorf("%d port(s) of the link still open", book.stillOpen())
	}
	p.send(t, "0.99\n")
	v := waitController(t, a, 2*time.Second, "a line after Disconnect", func(v wbView) bool { return v.Accepted == 2 })
	if v.State != wbReading || p.isClosed() {
		t.Errorf("after Disconnect: %+v, port closed %v", v, p.isClosed())
	}
	connectFor(t, a, map[string]any{"port": "COM7"})
	p.send(t, "0.98\n")
	waitController(t, a, 2*time.Second, "a line after the next Connect", func(v wbView) bool { return v.Accepted == 3 && v.State == wbReading })
	if got := p.besidesReads(); !slices.Equal(got, []string{"SetReadTimeout 250ms"}) {
		t.Errorf("calls on the controller's port, reads aside: %v", got)
	}
	if n := cb.openings("COM9"); n != 1 {
		t.Errorf("COM9 opened %d time(s)", n)
	}
}

// Start of the controller and Connect on the same port at the same moment
// end with one of them on the port, never both: the other is refused and
// opens nothing. Each round is ended with Disconnect and Stop, which leave
// no port open.
func TestStartAndConnectOnOnePortAtTheSameMomentEndWithOne(t *testing.T) {
	cb := newControllerBook()
	book := &portBook{}
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.LinkWait = 2 * time.Second
	})
	ecuOpenings := func() (n int) {
		for _, p := range book.list() {
			if p.name == "COM9" {
				n++
			}
		}
		return n
	}
	won := map[string]int{}
	for round := 1; round <= 25; round++ {
		ecuBefore, controllerBefore := ecuOpenings(), len(cb.tries("COM9"))
		var startCode, connectCode int
		var wg sync.WaitGroup
		begin := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-begin
			startCode = a.call("POST", "/api/live/wideband/start", map[string]any{"port": "COM9", "unit": "lambda"}, nil)
		}()
		go func() {
			defer wg.Done()
			<-begin
			connectCode = a.call("POST", "/api/live/connect", map[string]any{"port": "COM9"}, nil)
		}()
		close(begin)
		wg.Wait()
		switch {
		case startCode == 200 && connectCode == 422:
			won["controller"]++
			if !within(2*time.Second, func() bool { return len(cb.tries("COM9")) > controllerBefore }) {
				t.Fatalf("round %d: the controller did not open its port", round)
			}
			if n := ecuOpenings() - ecuBefore; n != 0 {
				t.Fatalf("round %d: COM9 opened %d time(s) for the ECU while the controller held it", round, n)
			}
		case connectCode == 200 && startCode == 422:
			won["link"]++
			if n := len(cb.tries("COM9")) - controllerBefore; n != 0 {
				t.Fatalf("round %d: COM9 opened %d time(s) for the controller while the link was on it", round, n)
			}
		default:
			t.Fatalf("round %d: Start %d, Connect %d", round, startCode, connectCode)
		}
		a.must("POST", "/api/live/disconnect", nil, nil)
		a.must("POST", "/api/live/wideband/stop", nil, nil)
		if !within(2*time.Second, func() bool { return book.stillOpen() == 0 }) {
			t.Fatalf("round %d: %d port(s) of the link still open", round, book.stillOpen())
		}
		cb.mu.Lock()
		for _, p := range cb.opened["COM9"] {
			if !p.isClosed() {
				t.Errorf("round %d: a port of the controller still open", round)
			}
		}
		cb.mu.Unlock()
	}
	t.Logf("the controller had the port in %d round(s), the link in %d", won["controller"], won["link"])
}

// portListReply is what the port list says, as far as the wideband
// controller goes.
type portListReply struct {
	Ports []struct {
		Name     string `json:"name"`
		Wideband bool   `json:"wideband"`
	} `json:"ports"`
	Last     string `json:"last"`
	LastNote string `json:"lastNote"`
}

// marked is the ports the list marks as held by a wideband controller.
func (r portListReply) marked() []string {
	var out []string
	for _, p := range r.Ports {
		if p.Wideband {
			out = append(out, p.Name)
		}
	}
	return out
}

// portListOf is the port list a page gets on which no port is chosen.
func portListOf(t *testing.T, a *app) portListReply {
	t.Helper()
	var r portListReply
	a.must("GET", "/api/live/ports", nil, &r)
	return r
}

// tunerLastOn makes the program remember port as the one the tuner last
// answered on, on a machine that lists names, none of them a port of
// Windows' Bluetooth serial service.
func tunerLastOn(t *testing.T, cfg *Config, port string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.DataDir, liveSettingsFile), []byte(`{"lastPort": "`+port+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.ListPorts = func() []string { return names }
	cfg.btInventory = func() btInventory { return fullInventory(map[string]btPort{}) }
}

// stoppedHoldNote is what the port list says of the port the tuner last
// answered on where a controller that was stopped still holds it, after
// the name of the port.
const stoppedHoldNote = " is still being opened or closed for the wideband controller, which was stopped, so it is not chosen for the tuner."

// stopWhileOpening starts the controller on port, whose opening the test
// holds up, and stops it: Stop gives up waiting for the opening. It returns
// the controller and what the answer to Stop says of it.
func stopWhileOpening(t *testing.T, a *app, cb *controllerBook, port string) (*wideband, wbView) {
	t.Helper()
	startWideband(t, a, port, "lambda")
	if !within(2*time.Second, func() bool { return len(cb.tries(port)) == 1 }) {
		t.Fatalf("no attempt to open %s", port)
	}
	w := currentController(a)
	var st struct {
		Wideband *wbView `json:"wideband"`
	}
	a.must("POST", "/api/live/wideband/stop", nil, &st)
	if st.Wideband == nil || st.Wideband.State != wbStopped || !strings.HasPrefix(st.Wideband.Note, "The reading of "+port+" had not ended") {
		t.Fatalf("after Stop: %+v", st.Wideband)
	}
	return w, *st.Wideband
}

// sentStatus waits for a status of a controller that ok accepts to be sent
// to the page, and returns it as soon as it has arrived.
func sentStatus(t *testing.T, events <-chan streamEvent, what string, ok func(v wbView) bool) wbView {
	t.Helper()
	var sent []wbView
	limit := time.After(2 * time.Second)
	for {
		select {
		case ev, open := <-events:
			if !open {
				t.Fatalf("the stream ended before %s was sent: %+v", what, sent)
			}
			if ev.Name != "wideband" {
				continue
			}
			var v wbView
			if err := json.Unmarshal([]byte(ev.Data), &v); err != nil {
				t.Fatalf("wideband event %q: %v", ev.Data, err)
			}
			sent = append(sent, v)
			if ok(v) {
				return v
			}
		case <-limit:
			t.Fatalf("%s was not sent within 2 s: %+v", what, sent)
		}
	}
}

// sentOnceLetGo waits for the status of the controller on port that the
// program sends once that controller, stopped while it held its port, has
// let go of it: stopped, without closing, and numbered after the status
// numbered after. It returns that status as soon as it has arrived.
func sentOnceLetGo(t *testing.T, events <-chan streamEvent, port string, after uint64) wbView {
	t.Helper()
	return sentStatus(t, events, "the status of the controller on "+port+" once it had let go of its port", func(v wbView) bool {
		return v.Port == port && v.Seq > after && v.State == wbStopped && !v.Closing
	})
}

// A controller stopped while an opening of its port had not come back says
// so in its status (closing), and the port list, asked with no port chosen
// on the page, does not choose that port, which the tuner last answered on,
// and says why. Once the opening has come back and the port is closed, the
// program sends the status of the controller again, without closing and
// with its note as it was; the status says the same, and the port list
// chooses the port again and marks it no longer. It does so as soon as that
// status has arrived: the program sends it only once the port is let go.
func TestAControllerStoppedWhileItsPortIsHeldSaysWhenItHasLetGo(t *testing.T) {
	cb := newControllerBook()
	stuck := make(chan struct{})
	release := sync.OnceFunc(func() { close(stuck) })
	defer release()
	cb.set(func(b *controllerBook) { b.stuck["COM9"] = stuck })
	a := newControllerApp(t, cb, func(cfg *Config) {
		tunerLastOn(t, cfg, "COM9", "COM7", "COM9")
		cfg.LinkWait = 300 * time.Millisecond
	})
	events := followStream(t, a)
	w, stopped := stopWhileOpening(t, a, cb, "COM9")
	if !stopped.Closing {
		t.Errorf("Stop gave up waiting for the opening of COM9, and its answer does not say that the port is still held: %+v", stopped)
	}
	if v := controllerView(t, a); v == nil || !v.Closing || v.Seq != stopped.Seq {
		t.Errorf("status while COM9 is held: %+v", v)
	}
	if got := portListOf(t, a); got.Last != "" || got.LastNote != "COM9"+stoppedHoldNote || !slices.Equal(got.marked(), []string{"COM9"}) {
		t.Errorf("port list while COM9 is held: %+v", got)
	}

	release()
	// Nothing else is waited for: the port list is asked as soon as the
	// status has arrived.
	again := sentOnceLetGo(t, events, "COM9", stopped.Seq)
	if got := portListOf(t, a); got.Last != "COM9" || got.LastNote != "" || len(got.marked()) != 0 {
		t.Errorf("port list as soon as the status sent on letting go of COM9 had arrived: %+v", got)
	}
	if again.Note != stopped.Note || again.Unit != "lambda" {
		t.Errorf("status sent once COM9 was let go: %+v, after %+v", again, stopped)
	}
	waitEnded(t, w, 2*time.Second)
	if v := controllerView(t, a); v == nil || v.State != wbStopped || v.Closing || v.Seq != again.Seq {
		t.Errorf("status once COM9 was let go: %+v", v)
	}
	if got := portListOf(t, a); got.Last != "COM9" || got.LastNote != "" || len(got.marked()) != 0 {
		t.Errorf("port list once COM9 was let go: %+v", got)
	}
}

// heldClosePort is a port of a controller whose Close says that it has
// begun, and then waits until gate is closed, as the operating system can
// hold up the closing of a port.
type heldClosePort struct {
	controllerPort
	begun chan<- struct{}
	gate  <-chan struct{}
}

func (p heldClosePort) Close() error {
	select {
	case p.begun <- struct{}{}:
	default:
	}
	<-p.gate
	return p.controllerPort.Close()
}

// olderStatusesComeFirst checks the statuses of the controllers the page
// has been sent: each one of the controller on older is numbered before
// each one of the controller started later on newer. The page keeps the
// status with the larger number, so it never shows the older controller's
// in place of the later one's.
func olderStatusesComeFirst(t *testing.T, events <-chan streamEvent, older, newer string) {
	t.Helper()
	time.Sleep(300 * time.Millisecond)
	var last, first uint64
	seen := false
	for _, v := range controllerEvents(t, events) {
		switch {
		case v.Port == older && v.Seq > last:
			last = v.Seq
		case v.Port == newer && (!seen || v.Seq < first):
			first, seen = v.Seq, true
		}
	}
	if !seen {
		t.Fatalf("no status of the controller on %s was sent", newer)
	}
	if last >= first {
		t.Errorf("a status of the controller on %s, numbered %d, was sent after the first one of the controller started later on %s, numbered %d: the page shows it in place of the later one's", older, last, newer, first)
	}
}

// The status of a controller that was stopped while it held its port is
// sent again, once it has let go of the port, only while it is the
// controller the status of the link gives: never in place of a status of a
// controller started later on another port. Where that one was started
// before the older one let go, nothing is sent for the older one; where it
// is started while the older one lets go, the older one's status is
// numbered before the first status of the later one.
func TestTheStatusOfAControllerStartedLaterIsNotReplacedByOneStoppedBefore(t *testing.T) {
	t.Run("started before the older one lets go", func(t *testing.T) {
		cb := newControllerBook()
		stuck := make(chan struct{})
		release := sync.OnceFunc(func() { close(stuck) })
		defer release()
		cb.set(func(b *controllerBook) { b.stuck["COM9"] = stuck })
		a := newControllerApp(t, cb, func(cfg *Config) { cfg.LinkWait = 300 * time.Millisecond })
		events := followStream(t, a)
		old, _ := stopWhileOpening(t, a, cb, "COM9")
		startWideband(t, a, "COM10", "lambda")
		cb.port(t, "COM10", 1)
		release()
		waitEnded(t, old, 2*time.Second)
		olderStatusesComeFirst(t, events, "COM9", "COM10")
		if v := controllerView(t, a); v == nil || v.Port != "COM10" || v.State == wbStopped {
			t.Errorf("status once the controller on COM9 had let go: %+v", v)
		}
		if a.sv.live.controllerHolds("COM9") {
			t.Error("COM9 still held once its reading had ended")
		}
	})
	t.Run("started while the older one lets go", func(t *testing.T) {
		cb := newControllerBook()
		stuck := make(chan struct{})
		release := sync.OnceFunc(func() { close(stuck) })
		defer release()
		cb.set(func(b *controllerBook) { b.stuck["COM9"] = stuck })
		closing, gate := make(chan struct{}, 1), make(chan struct{})
		closed := sync.OnceFunc(func() { close(gate) })
		defer closed()
		a := newControllerApp(t, cb, func(cfg *Config) {
			cfg.LinkWait = 300 * time.Millisecond
			cfg.OpenController = func(name string) (controllerPort, error) {
				p, err := cb.open(name)
				if err != nil || name != "COM9" {
					return p, err
				}
				return heldClosePort{controllerPort: p, begun: closing, gate: gate}, nil
			}
		})
		events := followStream(t, a)
		old, _ := stopWhileOpening(t, a, cb, "COM9")
		release()
		select {
		case <-closing:
		case <-time.After(3 * time.Second):
			t.Fatal("the port that opened after Stop is not being closed")
		}
		// The reader of COM9 waits for its port to close; once it has, it
		// lets go of COM9. That is held up here where it takes the lock of
		// the controller, and a Start on COM10 comes meanwhile.
		old.mu.Lock()
		unlock := sync.OnceFunc(old.mu.Unlock)
		defer unlock()
		closed()
		time.Sleep(200 * time.Millisecond)
		started := make(chan int, 1)
		go func() {
			started <- a.call("POST", "/api/live/wideband/start", map[string]any{"port": "COM10", "unit": "lambda"}, nil)
		}()
		time.Sleep(300 * time.Millisecond)
		unlock()
		if code := <-started; code != 200 {
			t.Fatalf("Start on COM10: %d", code)
		}
		waitEnded(t, old, 2*time.Second)
		olderStatusesComeFirst(t, events, "COM9", "COM10")
	})
}

// A controller that lets go of its port sends its status again only where
// it was stopped before that, and only while it is the controller the
// status of the link gives (shown). One that was not stopped by then sends
// nothing: the status that says stopped, which follows, says already that
// it no longer holds its port. From then on, every status of it says so.
func TestAControllerSendsItsStatusOnLettingGoOnlyWhereItWasStoppedAndIsShown(t *testing.T) {
	for _, c := range []struct {
		name         string
		ended, shown bool
	}{
		{"not stopped yet", false, true},
		{"stopped, while another controller is shown", true, false},
		{"stopped and shown", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWideband("COM9", unitLambda, usbIdentity{})
			w.state, w.seq = wbReading, 5
			if c.ended {
				w.state, w.ended = wbStopped, true
				if v := w.view(); !v.Closing {
					t.Errorf("stopped while it holds its port: %+v", v)
				}
			}
			taken := 0
			v := w.release(c.shown, func() uint64 { taken++; return 9 })
			sent, want := c.ended && c.shown, 0
			if sent {
				want = 1
			}
			if (v != nil) != sent || taken != want {
				t.Fatalf("on letting go: sent %+v, %d number(s) taken", v, taken)
			}
			if v != nil && (v.State != wbStopped || v.Closing || v.Seq != 9) {
				t.Errorf("status sent on letting go: %+v", v)
			}
			// The status that says stopped, where it comes after.
			w.state, w.ended = wbStopped, true
			if v := w.view(); v.Closing {
				t.Errorf("once it has let go of its port: %+v", v)
			}
		})
	}
}

// A fault in the program that ends the reading of a controller makes its
// state stopped, with what happened, unless it was stopped before: a fault
// after that changes nothing. The status takes a number, and is to be
// sent, only where the controller is the one the status of the link gives
// (shown).
func TestAFaultStopsTheControllerAndNumbersItsStatusOnlyWhereItIsShown(t *testing.T) {
	const note = "Reading the wideband controller stopped because of an internal error (made-up fault)."
	for _, c := range []struct {
		name         string
		ended, shown bool
	}{
		{"started and shown", false, true},
		{"started, while another controller is shown", false, false},
		{"stopped before the fault", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWideband("COM9", unitLambda, usbIdentity{})
			w.state, w.note, w.seq = wbReading, "", 5
			if c.ended {
				w.state, w.note, w.ended = wbStopped, "Stopped by the owner.", true
			}
			taken := 0
			v := w.fault(note, c.shown, func() uint64 { taken++; return 9 })
			sent, want := !c.ended && c.shown, 0
			if sent {
				want = 1
			}
			if (v != nil) != sent || taken != want {
				t.Fatalf("on the fault: to send %+v, %d number(s) taken", v, taken)
			}
			if v != nil && (v.State != wbStopped || v.Note != note || !v.Closing || v.Seq != 9) {
				t.Errorf("status to send on the fault: %+v", v)
			}
			now := w.view()
			switch {
			case c.ended:
				if now.State != wbStopped || now.Note != "Stopped by the owner." || now.Seq != 5 {
					t.Errorf("a fault after the controller was stopped changed its status: %+v", now)
				}
			case now.State != wbStopped || now.Note != note || !now.Closing || now.Seq != uint64(5+4*want):
				t.Errorf("status of the controller after the fault: %+v", now)
			}
		})
	}
}

// A fault noted for a controller that is not the one the status of the
// link gives changes that controller's own state only: it is no longer
// started, its status says stopped and what happened, no number is taken
// for it, and nothing is sent to the page. The controller the status gives
// is shown as it was.
func TestAFaultOfAControllerThatIsNotShownSendsNothing(t *testing.T) {
	cb := newControllerBook()
	a := newControllerApp(t, cb, nil)
	events := followStream(t, a)
	startWideband(t, a, "COM10", "lambda")
	cb.port(t, "COM10", 1).send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading on COM10", func(v wbView) bool { return v.Port == "COM10" && v.State == wbReading })
	w := newWideband("COM9", unitLambda, usbIdentity{})
	w.state, w.note, w.seq = wbReading, "", 3
	a.sv.live.mu.Lock()
	w.started = true
	a.sv.live.mu.Unlock()
	a.sv.controllerFault(w, "made-up fault")
	time.Sleep(300 * time.Millisecond)
	for _, v := range controllerEvents(t, events) {
		if v.Port == "COM9" {
			t.Errorf("status sent for the controller on COM9, which is not shown: %+v", v)
		}
	}
	if v := w.view(); v.State != wbStopped || !v.Closing || v.Seq != 3 ||
		v.Note != "Reading the wideband controller stopped because of an internal error (made-up fault). That is a defect in gc8tune. COM9 is closed as soon as the operating system lets go of it; start the controller again to read it." {
		t.Errorf("status of the controller on COM9 after its fault: %+v", v)
	}
	a.sv.live.mu.Lock()
	started := w.started
	a.sv.live.mu.Unlock()
	if started || !halted(w) {
		t.Errorf("after the fault: started %v, halted %v", started, halted(w))
	}
	if v := controllerView(t, a); v == nil || v.Port != "COM10" || v.State != wbReading {
		t.Errorf("status of the link after the fault of the controller on COM9: %+v", v)
	}
}

// A fault in the program that ends the reading of a controller makes it no
// longer started, and numbers the status that says so, in one step. A
// Start on another port that comes while the fault is being noted starts
// the controller there once that step is done, and every status of the
// controller that had the fault is numbered before the first status of the
// one started later: the page, which keeps the status with the larger
// number, never shows the stopped one in place of the later one's.
func TestAControllerStartedWhileAFaultIsNotedIsNotReplacedByTheStatusOfTheFault(t *testing.T) {
	cb := newControllerBook()
	var armed atomic.Bool
	entered, panicNow := make(chan struct{}, 1), make(chan struct{})
	letPanic := sync.OnceFunc(func() { close(panicNow) })
	defer letPanic()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.controllerTick = func() {
			if armed.CompareAndSwap(true, false) {
				entered <- struct{}{}
				<-panicNow
				panic("made-up fault in the clock of the controller")
			}
		}
	})
	events := followStream(t, a)
	startWideband(t, a, "COM9", "lambda")
	old := currentController(a)
	cb.port(t, "COM9", 1).send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	armed.Store(true)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the clock of the controller did not tick")
	}
	// The fault is held up where it takes the lock that keeps the changes to
	// the status in order, and then where it takes the lock of the
	// controller; a Start on COM10 comes meanwhile.
	old.sendMu.Lock()
	unlockSend := sync.OnceFunc(old.sendMu.Unlock)
	defer unlockSend()
	letPanic()
	if !within(2*time.Second, func() bool { return halted(old) }) {
		t.Fatal("the fault did not halt the reader of COM9")
	}
	old.mu.Lock()
	unlock := sync.OnceFunc(old.mu.Unlock)
	defer unlock()
	unlockSend()
	time.Sleep(200 * time.Millisecond)
	started := make(chan int, 1)
	go func() {
		started <- a.call("POST", "/api/live/wideband/start", map[string]any{"port": "COM10", "unit": "lambda"}, nil)
	}()
	time.Sleep(300 * time.Millisecond)
	unlock()
	if code := <-started; code != 200 {
		t.Fatalf("Start on COM10: %d", code)
	}
	waitEnded(t, old, 2*time.Second)
	olderStatusesComeFirst(t, events, "COM9", "COM10")
	if v := controllerView(t, a); v == nil || v.Port != "COM10" || v.State == wbStopped {
		t.Errorf("status once COM10 was started: %+v", v)
	}
	if v := old.view(); v.State != wbStopped || !strings.HasPrefix(v.Note, "Reading the wideband controller stopped because of an internal error (made-up fault in the clock of the controller).") {
		t.Errorf("status of the controller on COM9: %+v", v)
	}
}

// A fault in the program that ends the reading of a controller waits for a
// change of the controller's status that is being sent, and holds nothing
// meanwhile that the status of the link needs: the controller is still
// started, the status of the link can be read, and no stopped status is
// sent until that change has been sent. The stopped status, which says
// what happened, is then numbered after it, so the page, which keeps the
// status with the larger number, never keeps the older one in its place.
func TestAFaultWaitsForTheStatusBeingSentWithoutHoldingTheLiveState(t *testing.T) {
	cb := newControllerBook()
	var armed atomic.Bool
	entered, panicNow := make(chan struct{}, 1), make(chan struct{})
	letPanic := sync.OnceFunc(func() { close(panicNow) })
	defer letPanic()
	a := newControllerApp(t, cb, func(cfg *Config) {
		cfg.controllerTick = func() {
			if armed.CompareAndSwap(true, false) {
				entered <- struct{}{}
				<-panicNow
				panic("made-up fault in the clock of the controller")
			}
		}
	})
	events := followStream(t, a)
	startWideband(t, a, "COM9", "lambda")
	w := currentController(a)
	cb.port(t, "COM9", 1).send(t, "\n1.00\n")
	waitController(t, a, 2*time.Second, "reading", func(v wbView) bool { return v.State == wbReading })
	armed.Store(true)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the clock of the controller did not tick")
	}
	// A change of the status of the controller is being sent: the test
	// holds the lock that keeps those changes in order.
	w.sendMu.Lock()
	unlockSend := sync.OnceFunc(w.sendMu.Unlock)
	defer unlockSend()
	letPanic()
	if !within(2*time.Second, func() bool { return halted(w) }) {
		t.Fatal("the fault did not halt the reader of COM9")
	}
	time.Sleep(300 * time.Millisecond)
	got := make(chan bool, 1)
	go func() {
		a.sv.live.mu.Lock()
		defer a.sv.live.mu.Unlock()
		got <- w.started
	}()
	select {
	case started := <-got:
		if !started {
			t.Error("the controller was no longer started while a change of its status was being sent")
		}
	case <-time.After(time.Second):
		t.Error("the live state was held while the fault waited for the change of the status being sent")
	}
	for _, v := range controllerEvents(t, events) {
		if v.State == wbStopped {
			t.Errorf("a stopped status was sent while a change of the status was being sent: %+v", v)
		}
	}
	unlockSend()
	v := waitController(t, a, 2*time.Second, "the stopped status", func(v wbView) bool { return v.State == wbStopped })
	if !strings.HasPrefix(v.Note, "Reading the wideband controller stopped because of an internal error (made-up fault in the clock of the controller).") {
		t.Errorf("status after the fault: %+v", v)
	}
	waitEnded(t, w, 2*time.Second)
}
