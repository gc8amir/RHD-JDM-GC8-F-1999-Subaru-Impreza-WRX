package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// trackedPort is a simulated ECU that counts what is done to it.
type trackedPort struct {
	*ssm.SimECU
	name    string
	closed  atomic.Int32
	writes  atomic.Int64
	panicAt int64 // a fault inside Read once this many requests were written; 0 for never
}

func (p *trackedPort) Close() error {
	p.closed.Add(1)
	return p.SimECU.Close()
}

func (p *trackedPort) Write(b []byte) (int, error) {
	p.writes.Add(1)
	return p.SimECU.Write(b)
}

func (p *trackedPort) Read(b []byte) (int, error) {
	if p.panicAt > 0 && p.writes.Load() >= p.panicAt {
		panic("made-up fault in the port")
	}
	return p.SimECU.Read(b)
}

// portBook hands out tracked ports and remembers them.
type portBook struct {
	mu      sync.Mutex
	ports   []*trackedPort
	delay   map[string]time.Duration // how long opening a port of that name takes
	fail    map[string]error         // ports that cannot be opened
	panicAt int64
}

func (b *portBook) open(name string) (ssm.Port, error) {
	time.Sleep(b.delay[name])
	if err := b.fail[name]; err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	p := &trackedPort{SimECU: ssm.NewSimECU(), name: name, panicAt: b.panicAt}
	p.Echo = true
	b.ports = append(b.ports, p)
	return p, nil
}

func (b *portBook) list() []*trackedPort {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]*trackedPort(nil), b.ports...)
}

func (b *portBook) named(name string) *trackedPort {
	for _, p := range b.list() {
		if p.name == name {
			return p
		}
	}
	return nil
}

func (b *portBook) writes() (n int64) {
	for _, p := range b.list() {
		n += p.writes.Load()
	}
	return n
}

func (b *portBook) stillOpen() (n int) {
	for _, p := range b.list() {
		if p.closed.Load() == 0 {
			n++
		}
	}
	return n
}

func newAppWithPorts(t *testing.T, book *portBook, linkWait time.Duration) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.LinkWait = linkWait
	})
}

type linkStatus struct {
	State     string `json:"state"`
	Port      string `json:"port"`
	Polls     int    `json:"polls"`
	Error     string `json:"error"`
	Recording bool   `json:"recording"`
	Params    []struct {
		ID string `json:"id"`
	} `json:"params"`
}

// waitLink waits until the link reports the wanted state.
func waitLink(t *testing.T, a *app, what string, ok func(linkStatus) bool) linkStatus {
	t.Helper()
	var st linkStatus
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		if ok(st) {
			return st
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("waiting for %s: %+v", what, st)
	return st
}

// Two "Connect" requests that arrive together (two tabs, or another program
// holding the token) must end as one link, and "Disconnect" must end it:
// every port that was opened is closed again and nothing is sent to the car
// afterwards. Before the fix about one round in three left a loop behind
// that no request could stop.
func TestTwoConnectsAtOnceLeaveNothingBehind(t *testing.T) {
	rounds := 14
	if testing.Short() {
		rounds = 4
	}
	for round := 0; round < rounds; round++ {
		book := &portBook{}
		a := newAppWithPorts(t, book, 0)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a.call("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
			}()
		}
		wg.Wait()
		time.Sleep(120 * time.Millisecond)
		var st linkStatus
		a.must("POST", "/api/live/disconnect", nil, &st)
		if st.State != "off" {
			t.Fatalf("round %d: after Disconnect: %+v", round, st)
		}
		time.Sleep(150 * time.Millisecond)
		before := book.writes()
		time.Sleep(250 * time.Millisecond)
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		if open, more := book.stillOpen(), book.writes()-before; open > 0 || more != 0 || st.State != "off" {
			t.Fatalf("round %d: after Disconnect %d of %d opened ports are still open, %d more requests went to the car, the status is %q",
				round, open, len(book.list()), more, st.State)
		}
		a.sv.Close()
	}
}

// A port that takes longer to fail than Disconnect waits (the wrong one of a
// Bluetooth adapter's two ports does that) must not disturb the link that
// was connected in the meantime: its status, its values, its trouble codes
// and its recording stay as they are.
func TestSlowFailingPortLeavesTheNextLinkAlone(t *testing.T) {
	book := &portBook{
		delay: map[string]time.Duration{"COM3": 700 * time.Millisecond},
		fail:  map[string]error{"COM3": os.ErrPermission},
	}
	a := newAppWithPorts(t, book, 100*time.Millisecond)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	t0 := time.Now()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM3"}, nil)
	var st linkStatus
	a.must("POST", "/api/live/disconnect", nil, &st)
	if st.State != "off" || time.Since(t0) > 500*time.Millisecond {
		t.Fatalf("Disconnect: %+v after %v", st, time.Since(t0))
	}
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM4"}, nil)
	st = waitLink(t, a, "COM4 to answer", func(s linkStatus) bool { return s.State == "on" && s.Polls >= 3 })
	if time.Since(t0) > 600*time.Millisecond {
		t.Skipf("too slow to tell: COM4 answered only after %v", time.Since(t0))
	}
	values := len(st.Params)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	// Watch the status until well after the first port has failed.
	for time.Since(t0) < 1100*time.Millisecond {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		if st.State != "on" || st.Port != "COM4" || len(st.Params) != values || st.Error != "" || !st.Recording {
			t.Fatalf("%v after the first Connect the status of the running link reads %+v", time.Since(t0).Round(time.Millisecond), st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if code, msg := a.errorOf("GET", "/api/live/codes", nil); code != 200 {
		t.Errorf("trouble codes on the running link: %d %q", code, msg)
	}
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	if rec.Log == nil || rec.Log.Samples < 3 || rec.Saved == "" {
		t.Errorf("recording: %+v, saved %q", rec.Log, rec.Saved)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	if n := book.stillOpen(); n != 0 {
		t.Errorf("%d ports still open after Disconnect", n)
	}
}

// The same with a port that does open in the end: it is closed again without
// one request being sent through it, and the running link stays as it is.
func TestSlowPortThatOpensAfterDisconnectIsClosedAgain(t *testing.T) {
	book := &portBook{delay: map[string]time.Duration{"COM3": 600 * time.Millisecond}}
	a := newAppWithPorts(t, book, 100*time.Millisecond)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM3"}, nil)
	a.must("POST", "/api/live/disconnect", nil, nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM4"}, nil)
	waitLink(t, a, "COM4 to answer", func(s linkStatus) bool { return s.State == "on" && s.Polls >= 3 })
	deadline := time.Now().Add(5 * time.Second)
	for book.named("COM3") == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	late := book.named("COM3")
	if late == nil {
		t.Fatal("the slow port never opened")
	}
	time.Sleep(300 * time.Millisecond)
	if late.closed.Load() == 0 || late.writes.Load() != 0 {
		t.Errorf("the port that opened after Disconnect: closed %d times, %d requests sent through it", late.closed.Load(), late.writes.Load())
	}
	st := waitLink(t, a, "the running link", func(s linkStatus) bool { return true })
	if st.State != "on" || st.Port != "COM4" {
		t.Errorf("the running link reads %+v", st)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	if n := book.stillOpen(); n != 0 {
		t.Errorf("%d ports still open after Disconnect", n)
	}
}

// A fault inside the link's own loop ends the link, not the program: the
// status says what happened, the port is closed, no lock stays held, and a
// recording that was running is saved, because with the link off the page
// has no button left to stop it.
func TestFaultOnTheLinkKeepsTheRecording(t *testing.T) {
	book := &portBook{panicAt: 12}
	a := newAppWithPorts(t, book, 0)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
	waitLink(t, a, "the link", func(s linkStatus) bool { return s.State == "on" && s.Polls >= 1 })
	if code, msg := a.errorOf("POST", "/api/live/record", map[string]any{"on": true}); code != 200 {
		t.Skipf("the fault came before the recording could start: %d %q", code, msg)
	}
	st := waitLink(t, a, "the fault", func(s linkStatus) bool { return s.State == "off" })
	if !strings.Contains(st.Error, "internal error") {
		t.Errorf("status after the fault: %+v", st)
	}
	// Capture stops before the log is opened and the file is published.
	// The completion record appears only after both operations finish.
	var out outcomeStatus
	if !within(15*time.Second, func() bool {
		out = outcomeStatus{}
		a.must("GET", "/api/live/status", nil, &out)
		return !out.Recording && out.LastRecording != nil
	}) {
		t.Errorf("the recording outcome was not published: %+v", out)
	}
	if n := book.stillOpen(); n != 0 {
		t.Errorf("%d ports still open after the fault", n)
	}
	var state testState
	a.must("GET", "/api/state", nil, &state)
	files, _ := filepath.Glob(filepath.Join(a.dir, "data", "logs", "live_*.csv"))
	if len(state.Logs) != 1 || len(files) != 1 {
		t.Errorf("after the fault: logs %+v, files %v", state.Logs, files)
	}
	// The status says what became of the recording: no answer to a request
	// could.
	if out.LastRecording == nil || len(files) != 1 || out.LastRecording.Saved != files[0] || out.LastRecording.Samples < 2 {
		t.Errorf("outcome of the recording after the fault: %+v, files %v", out.LastRecording, files)
	} else if data, err := os.ReadFile(files[0]); err != nil {
		t.Errorf("read published recording: %v", err)
	} else if saved, err := logdata.ParseCSV(filepath.Base(files[0]), data, logdata.Options{}); err != nil {
		t.Errorf("reopen published recording: %v", err)
	} else if saved.Len() != out.LastRecording.Samples {
		t.Errorf("on disk: %d readings, completed recording: %d", saved.Len(), out.LastRecording.Samples)
	}
	// The program still answers and the link can be used again.
	book.mu.Lock()
	book.panicAt = 0
	book.mu.Unlock()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM8"}, nil)
	waitLink(t, a, "a new link", func(s linkStatus) bool { return s.State == "on" && s.Port == "COM8" && s.Polls >= 2 })
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// A port that cannot be opened ends in a message, and the next Connect works.
func TestPortThatCannotBeOpened(t *testing.T) {
	book := &portBook{fail: map[string]error{"COM3": errors.New("no such device")}}
	a := newAppWithPorts(t, book, 0)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM3"}, nil)
	st := waitLink(t, a, "the failure", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	if !strings.Contains(st.Error, "could not be opened") || st.Port != "COM3" {
		t.Errorf("status: %+v", st)
	}
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM4"}, nil)
	waitLink(t, a, "COM4", func(s linkStatus) bool { return s.State == "on" && s.Port == "COM4" && s.Polls >= 2 })
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// streamEvent is one event of the live stream, as a page receives it.
type streamEvent struct {
	Name string
	Data string
}

// followStream follows the live stream the way a page does and hands its
// events over until the test ends.
func followStream(t *testing.T, a *app) <-chan streamEvent {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", a.ts.URL+"/api/live/stream?t=test-token", nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	out := make(chan streamEvent, 4096)
	go func() {
		defer resp.Body.Close()
		defer close(out)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		var ev streamEvent
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				ev.Name = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: "):
				ev.Data += strings.TrimPrefix(line, "data: ")
			case line == "" && ev.Name != "":
				select {
				case out <- ev:
				default:
				}
				ev = streamEvent{}
			}
		}
	}()
	return out
}

// streamStatus is what a status event of the stream says.
type streamStatus struct {
	State         string `json:"state"`
	Error         string `json:"error"`
	ROMCheck      string `json:"romCheck"`
	ROMNote       string `json:"romNote"`
	Recording     bool   `json:"recording"`
	LastRecording *struct {
		Samples int    `json:"samples"`
		Saved   string `json:"saved"`
		Note    string `json:"note"`
	} `json:"lastRecording"`
}

// drain throws away the events that have arrived so far.
func drain(events <-chan streamEvent) {
	for {
		select {
		case _, ok := <-events:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

// statusEvent waits for a status event that satisfies ok.
func statusEvent(events <-chan streamEvent, within time.Duration, ok func(streamStatus) bool) (streamStatus, bool) {
	deadline := time.After(within)
	for {
		select {
		case ev, open := <-events:
			if !open {
				return streamStatus{}, false
			}
			var st streamStatus
			if ev.Name == "status" && json.Unmarshal([]byte(ev.Data), &st) == nil && ok(st) {
				return st, true
			}
		case <-deadline:
			return streamStatus{}, false
		}
	}
}

// The firmware id the ECU reports is compared with the tune that is open as
// the current tune whenever the status of the link is read, not once when
// the link comes up: a tune can be opened, or another one opened in its
// place, while the link is up. A window that shows the Live screen is told
// by a status event.
func TestROMIdIsComparedWithTheTuneThatIsOpenNow(t *testing.T) {
	own := plainTune()
	rom := `".rom_id": "` + defSet.Rom + `"`
	if !bytes.Contains(own, []byte(rom)) {
		t.Fatalf("the test tune does not carry %s", rom)
	}
	// The same tune saved for another firmware build.
	other := bytes.Replace(own, []byte(rom), []byte(`".rom_id": "1604680499"`), 1)

	a := newAppWithCar(t)
	events := followStream(t, a)
	connectAndWait(t, a, testCarPort)
	type romView struct {
		ROMID    string `json:"romId"`
		ROMCheck string `json:"romCheck"`
		ROMNote  string `json:"romNote"`
	}
	check := func(after, want string) {
		t.Helper()
		var st romView
		a.must("GET", "/api/live/status", nil, &st)
		var full struct {
			Live romView `json:"live"`
		}
		a.must("GET", "/api/state", nil, &full)
		for _, got := range []struct {
			where string
			v     romView
		}{{"the status of the link", st}, {"the state the page draws from", full.Live}} {
			if got.v.ROMCheck != want {
				t.Errorf("after %s, %s compares the ECU's firmware id %s with the open tune as %q (%q); want %q", after, got.where, got.v.ROMID, got.v.ROMCheck, got.v.ROMNote, want)
			}
			if want == "mismatch" && !strings.Contains(got.v.ROMNote, "1604680499") {
				t.Errorf("after %s, %s does not name the firmware id of the open tune: %q", after, got.where, got.v.ROMNote)
			}
		}
	}
	check("connecting with no tune open", "none")
	for _, step := range []struct {
		what string
		do   func()
		want string
	}{
		{"opening a tune for another firmware build", func() { a.must("POST", "/api/tune?slot=current", other, nil) }, "mismatch"},
		{"opening the tune for this firmware build in its place", func() { a.must("POST", "/api/tune?slot=current", own, nil) }, "match"},
		{"opening the tune for another firmware build again", func() { a.must("POST", "/api/tune?slot=current", other, nil) }, "mismatch"},
		{"loading the demonstration", func() { a.must("POST", "/api/demo", nil, nil) }, "match"},
	} {
		drain(events)
		step.do()
		check(step.what, step.want)
		if _, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool { return s.ROMCheck == step.want }); !ok {
			t.Errorf("after %s no status event on the stream says %q: a second window on the Live screen goes on showing the comparison with the tune that was open before", step.what, step.want)
		}
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// stuckPort is a simulated ECU behind a port whose writes can stop coming
// back, as a write to a serial port can when the Bluetooth link behind it is
// gone. A stuck write stays stuck until the test lets it go, whether the port
// is closed or not: what a real port does then was not examined on hardware,
// and the next link must not depend on it.
type stuckPort struct {
	*ssm.SimECU
	stuck   atomic.Bool
	waiting atomic.Int32 // writes that got stuck
	closed  atomic.Int32
	letGo   chan struct{}
	once    sync.Once
}

func newStuckPort() *stuckPort {
	p := &stuckPort{SimECU: ssm.NewSimECU(), letGo: make(chan struct{})}
	p.Echo = true
	return p
}

func (p *stuckPort) Write(b []byte) (int, error) {
	if p.stuck.Load() {
		p.waiting.Add(1)
		<-p.letGo
	}
	return p.SimECU.Write(b)
}

func (p *stuckPort) Close() error {
	p.closed.Add(1)
	return p.SimECU.Close()
}

// stick makes the next request written to the port stay on the wire, and
// waits until one does.
func (p *stuckPort) stick(t *testing.T, name string) {
	t.Helper()
	p.stuck.Store(true)
	if !within(5*time.Second, func() bool { return p.waiting.Load() > 0 }) {
		t.Fatalf("set-up: no request was written to %s", name)
	}
}

// release lets every stuck write go on.
func (p *stuckPort) release() { p.once.Do(func() { close(p.letGo) }) }

// within reports whether ok becomes true within d.
func within(d time.Duration, ok func() bool) bool {
	deadline := time.Now().Add(d)
	for !ok() {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return true
}

// codesWithin asks for the trouble codes and waits at most d for the answer.
// It returns the status of the answer (0 when none came) and the message of
// a refusal.
func codesWithin(a *app, d time.Duration) (int, string) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", a.ts.URL+"/api/live/codes", nil)
	if err != nil {
		return 0, err.Error()
	}
	req.Header.Set("X-GC8-Token", "test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, ""
	}
	defer resp.Body.Close()
	var out struct {
		Error string `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out.Error
}

// A request that does not come back holds the lock of its link's port.
// Disconnect gives up on such a reader after LinkWait. The link connected
// next must not wait for it: it reads, and its trouble codes can be read.
// The port of the reader that was given up is closed, so that it can be
// opened again.
func TestRequestThatDoesNotComeBackHoldsUpNothingOfTheNextLink(t *testing.T) {
	ports := map[string]*stuckPort{"COM7": newStuckPort(), "COM8": newStuckPort()}
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 300 * time.Millisecond
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if p := ports[name]; p != nil {
				return p, nil
			}
			return nil, os.ErrNotExist
		}
	})
	// Registered after the app's own clean-up, so it runs first.
	t.Cleanup(func() {
		for _, p := range ports {
			p.release()
		}
	})
	first := ports["COM7"]
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
	waitLink(t, a, "the first link", func(s linkStatus) bool { return s.State == "on" && s.Polls >= 2 })
	first.stick(t, "COM7")
	var st linkStatus
	a.must("POST", "/api/live/disconnect", nil, &st)
	if st.State != "off" {
		t.Fatalf("set-up: after Disconnect the link reads %+v", st)
	}
	if !within(time.Second, func() bool { return first.closed.Load() > 0 }) {
		t.Error("Disconnect gave up on a reader whose request does not come back and left its port open: that port cannot be connected again")
	}

	a.must("POST", "/api/live/connect", map[string]any{"port": "COM8"}, nil)
	if !within(3*time.Second, func() bool {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "on" && st.Polls >= 2
	}) {
		t.Errorf("the link connected next has read nothing in 3 s (%+v): it waits for the request of the link before it, which does not come back", st)
	}
	if code, msg := codesWithin(a, 2*time.Second); code != 200 {
		t.Errorf("\"Read trouble codes\" on the link connected next: answered %d %q (0 is no answer in 2 s), not the codes", code, msg)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// "Read trouble codes" waits for the request on the wire. When that request
// does not come back, it waits no longer than Disconnect would, and the
// answer says why the codes were not read.
func TestTroubleCodesAreNotWaitedForBehindARequestThatDoesNotComeBack(t *testing.T) {
	port := newStuckPort()
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 300 * time.Millisecond
		cfg.OpenPort = func(string) (ssm.Port, error) { return port, nil }
	})
	t.Cleanup(port.release) // runs before the app's own clean-up
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
	waitLink(t, a, "the link", func(s linkStatus) bool { return s.State == "on" && s.Polls >= 2 })
	if code, msg := codesWithin(a, 2*time.Second); code != 200 {
		t.Fatalf("set-up: trouble codes on a link that answers: %d %q", code, msg)
	}
	port.stick(t, "COM7")
	t0 := time.Now()
	code, msg := codesWithin(a, 2*time.Second)
	switch {
	case code == 0:
		t.Errorf("\"Read trouble codes\" behind a request that does not come back has not answered after %v: it waits for that request without a limit", time.Since(t0).Round(time.Millisecond))
	case code != 422 || !strings.Contains(msg, "has not come back"):
		t.Errorf("\"Read trouble codes\" behind a request that does not come back: answered %d %q, not a refusal that says why", code, msg)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}
