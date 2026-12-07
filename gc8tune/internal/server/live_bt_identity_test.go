package server

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.bug.st/serial"

	"gc8tune/internal/ssm"
)

// Codex's issue 26: when Windows gives the tuner's outgoing port another
// number and the old one to another adapter, a lost link must come back
// only through the tuner's own device. The addresses here are made up.
const (
	deviceA = "00:11:22:33:AA:BB"
	deviceB = "66:77:88:99:00:11"
)

// adapter is a made-up Bluetooth adapter: the device behind an outgoing
// port. Every opening gives a fresh simulated ECU reporting the same ids
// whatever the adapter, with the adapter's engine speed.
type adapter struct {
	address string
	rpm     atomic.Int64 // raw value: engine speed × 4
	mu      sync.Mutex
	opened  []*adapterPort
}

// adapterPort is one opening of an adapter's port. It counts the requests
// written to it by their command: identify and read.
type adapterPort struct {
	*failingPort
	inits, reads atomic.Int64
}

func (p *adapterPort) Write(b []byte) (int, error) {
	if len(b) > 4 && b[0] == 0x80 {
		switch b[4] {
		case 0xBF:
			p.inits.Add(1)
		case 0xA8:
			p.reads.Add(1)
		}
	}
	return p.failingPort.Write(b)
}

func newAdapter(address string, rpm int64) *adapter {
	a := &adapter{address: address}
	a.rpm.Store(rpm * 4)
	return a
}

func (a *adapter) open() *adapterPort {
	p := &adapterPort{failingPort: &failingPort{SimECU: ssm.NewSimECU()}}
	p.Echo = true
	raw := a.rpm.Load()
	p.Mem[0x0e], p.Mem[0x0f] = byte(raw>>8), byte(raw)
	a.mu.Lock()
	a.opened = append(a.opened, p)
	a.mu.Unlock()
	return p
}

func (a *adapter) last() *adapterPort {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.opened[len(a.opened)-1]
}

// requests counts what was written to every opening of the adapter.
func (a *adapter) requests() (inits, reads int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.opened {
		inits += p.inits.Load()
		reads += p.reads.Load()
	}
	return inits, reads
}

// bench is the computer's serial ports and Windows' records of them.
type bench struct {
	mu       sync.Mutex
	at       map[string]*adapter // the outgoing port of each adapter, by COM name
	wired    map[string]*adapter // adapters on ports of no Bluetooth device (a USB cable, say)
	incoming map[string]bool     // ports Windows lists as incoming Bluetooth ports
	unread   map[string]bool     // ports whose records cannot be read
	known    bool                // Windows can be asked
	complete bool                // every record other than unread ones can be read
	down     bool                // opening fails, as while the tuner is out of reach
	opens    map[string]int
	// afterOpen is called, with mu held, once a port has been opened: it
	// can change what the records say while the port is open.
	afterOpen func(b *bench, name string)
	// beforeOpen is called, with mu held, when a port is to be opened,
	// before anything is looked up: it can change what is behind the port
	// and what the records say after they were read for the opening.
	beforeOpen func(b *bench, name string)
	// afterClose is called, with mu held, once a port opened while it was
	// set has been closed: it can change what the records say after that.
	afterClose func(b *bench, name string)
}

// closingPort calls closed once it has been closed.
type closingPort struct {
	ssm.Port
	closed func()
}

func (p closingPort) Close() error {
	err := p.Port.Close()
	p.closed()
	return err
}

func newBench() *bench {
	return &bench{at: map[string]*adapter{}, wired: map[string]*adapter{}, incoming: map[string]bool{}, unread: map[string]bool{}, known: true, complete: true, opens: map[string]int{}}
}

func (b *bench) set(change func(b *bench)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	change(b)
}

func (b *bench) inventory() btInventory {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.known {
		return btInventory{}
	}
	inv := btInventory{ports: map[string]btPort{}, known: true, complete: b.complete && len(b.unread) == 0}
	for name, a := range b.at {
		if !b.unread[name] {
			inv.ports[name] = btPort{Outgoing: true, Address: a.address}
		}
	}
	for name := range b.incoming {
		if !b.unread[name] {
			inv.ports[name] = btPort{}
		}
	}
	return inv
}

func (b *bench) names() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	// A port listed twice (an incoming port with an adapter behind it, say)
	// is one port.
	seen := map[string]bool{}
	for name := range b.at {
		seen[name] = true
	}
	for name := range b.incoming {
		seen[name] = true
	}
	for name := range b.wired {
		seen[name] = true
	}
	var out []string
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func (b *bench) open(name string) (ssm.Port, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opens[name]++
	if b.beforeOpen != nil {
		b.beforeOpen(b, name)
	}
	if b.down {
		return nil, errors.New("made-up fault: The semaphore timeout period has expired.")
	}
	a := b.at[name]
	if a == nil {
		a = b.wired[name]
	}
	if a == nil {
		return nil, codedOpenError{serial.PortNotFound}
	}
	p := a.open()
	if b.afterOpen != nil {
		b.afterOpen(b, name)
	}
	if b.afterClose != nil {
		return closingPort{Port: p, closed: func() {
			b.set(func(b *bench) {
				if b.afterClose != nil {
					b.afterClose(b, name)
				}
			})
		}}, nil
	}
	return p, nil
}

func (b *bench) opened() (n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, k := range b.opens {
		n += k
	}
	return n
}

func newBenchApp(t *testing.T, b *bench, holdFor time.Duration) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = b.open
		cfg.ListPorts = b.names
		cfg.btInventory = b.inventory
		cfg.LinkWait = 300 * time.Millisecond
		cfg.RetryDelays = []time.Duration{50 * time.Millisecond, 100 * time.Millisecond}
		cfg.HoldFor = holdFor
		cfg.ProbeWait = 3 * time.Second
	})
}

// recordOnA connects to adapter A on COM7, asking for the engine speed
// only, with "Reconnect by itself", and records a few readings.
func recordOnA(t *testing.T, a *app) {
	t.Helper()
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectFor(t, a, map[string]any{"port": "COM7", "params": []string{"rpm"}, "reconnect": true})
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
}

// settingsPort reads the port and device kept between runs; both empty
// when nothing was kept.
func settingsPort(t *testing.T, a *app) (port, device string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(a.sv.cfg.DataDir, liveSettingsFile)); errors.Is(err, os.ErrNotExist) {
		return "", ""
	}
	return readLastPort(t, a)
}

// Codex's case: adapter A, on COM7, is lost while a drive is recorded.
// Windows now lists A's outgoing port as COM15 and gives COM7 to adapter
// B, which reports the same ECU ids. The link comes back on COM15, through
// A; B is never opened, gets no request and adds no row; the drive has one
// gap; and A, on COM15, is what is remembered.
func TestALostLinkComesBackOnlyThroughTheDeviceItWasOn(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	recordOnA(t, a)
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Fatalf("kept before the link was lost: %q, %q", port, device)
	}

	A.rpm.Store(2000 * 4)
	b.set(func(b *bench) {
		b.at["COM15"] = A
		b.at["COM7"] = B
	})
	opensOfCOM7 := func() int { b.mu.Lock(); defer b.mu.Unlock(); return b.opens["COM7"] }
	before := opensOfCOM7()
	A.last().gone.Store(true)

	back := waitHold(t, a, 6*time.Second, "the link back through A", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	if back.Port != "COM15" || !back.Recording {
		t.Fatalf("status once the link is back: %+v", back)
	}
	waitForPolls(t, a, 3)
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}
	if n := opensOfCOM7() - before; n != 0 {
		t.Errorf("COM7, now B's, was opened %d time(s) after the link was lost", n)
	}
	if inits, reads := B.requests(); inits != 0 || reads != 0 || len(B.opened) != 0 {
		t.Errorf("B: %d opening(s), %d identify and %d read request(s), want none", len(B.opened), inits, reads)
	}

	_, rows := downloadedDrive(t, a, stopped.Saved)
	if len(rows) < 4 || rows[0][1] != "Engine speed (rpm)" || rows[0][3] != "Link lost before this row" {
		t.Fatalf("saved drive: %q", rows)
	}
	marks, seenA2 := 0, false
	for i, row := range rows[1:] {
		switch row[1] {
		case "1000":
			if seenA2 {
				t.Errorf("row %d: a reading of the first stretch after the gap: %v", i+1, row)
			}
		case "2000":
			if !seenA2 && row[3] != "1" {
				t.Errorf("row %d: the first reading after the link came back is not marked: %v", i+1, row)
			}
			seenA2 = true
		default:
			t.Errorf("row %d: a reading of neither stretch of A: %v", i+1, row)
		}
		if row[3] == "1" {
			marks++
		}
	}
	if marks != 1 || !seenA2 {
		t.Errorf("%d gap(s), readings after the gap: %v; want one gap and A's readings after it", marks, seenA2)
	}
	notes := logWarnings(a, filepath.Base(stopped.Saved))
	if !hasNote(notes, "back on COM15, which Windows listed as the outgoing port of the same Bluetooth device") {
		t.Errorf("notes of the saved recording: %q", notes)
	}
	if port, device := settingsPort(t, a); port != "COM15" || device != deviceA {
		t.Errorf("kept once the link was back: %q, %q; want COM15 and A", port, device)
	}

	// Lost again: the link is on COM15 now, and that is where it is
	// brought back.
	A.last().gone.Store(true)
	again := waitHold(t, a, 6*time.Second, "reconnecting again", func(s holdStatus) bool { return s.State == "reconnecting" })
	if again.Port != "COM15" {
		t.Errorf("reconnecting again on %q, want COM15", again.Port)
	}
	back = waitHold(t, a, 6*time.Second, "back again", func(s holdStatus) bool { return s.State == "on" && s.Restored == 2 })
	if back.Port != "COM15" || opensOfCOM7() != before {
		t.Errorf("back again on %q; COM7 opened %d more time(s)", back.Port, opensOfCOM7()-before)
	}
}

// A link lost on A's outgoing port, where what Windows' records say then
// leaves no port that is surely A's, is not brought back through any: no
// port is opened, the link ends with the reason, the recording is saved
// with A's readings only, and A stays what is remembered.
func TestALostLinkEndsWhenTheDeviceItWasOnCannotBeFoundForSure(t *testing.T) {
	for _, c := range []struct {
		name  string
		after func(b *bench, A, B *adapter)
		says  string
	}{
		{"another device on the old number", func(b *bench, A, B *adapter) { b.at["COM7"] = B },
			"Windows now lists COM7 as the outgoing port of Bluetooth device " + deviceB + ", and no outgoing port of " + deviceA},
		{"the incoming port on the old number", func(b *bench, A, B *adapter) { delete(b.at, "COM7"); b.incoming["COM7"] = true },
			"Windows now lists COM7 as the incoming port of Windows' Bluetooth serial service"},
		{"two outgoing ports of the device, neither the old one", func(b *bench, A, B *adapter) { delete(b.at, "COM7"); b.at["COM15"], b.at["COM16"] = A, A },
			"Windows now lists more than one outgoing port of that device (COM15, COM16)"},
		{"one outgoing port of the device, some records unread", func(b *bench, A, B *adapter) { delete(b.at, "COM7"); b.at["COM15"] = A; b.complete = false },
			"Windows lists COM15 as an outgoing port of that device, but the records of some ports could not be read"},
		{"no record can be read", func(b *bench, A, B *adapter) { b.known = false },
			"Windows could not be asked which device each port belongs to now, so whether COM7 still is cannot be checked"},
		{"no outgoing port of the device", func(b *bench, A, B *adapter) { delete(b.at, "COM7") },
			"Windows lists no outgoing port of that device now"},
		{"no outgoing port of the device among the records read", func(b *bench, A, B *adapter) { delete(b.at, "COM7"); b.complete = false },
			"the records of some ports could not be read, and none of the others is an outgoing port of that device"},
	} {
		t.Run(c.name, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.at["COM7"] = A
			a := newBenchApp(t, b, 20*time.Second)
			recordOnA(t, a)
			b.set(func(b *bench) { c.after(b, A, B) })
			opens := b.opened()
			A.last().gone.Store(true)

			st := waitHold(t, a, 6*time.Second, "the link ended and the drive saved", func(s holdStatus) bool {
				return s.State == "off" && !s.Recording && s.LastRecording != nil && s.LastRecording.Saved != ""
			})
			for _, want := range []string{"It was on COM7, the outgoing port of Bluetooth device " + deviceA, c.says, "No port was opened to bring it back"} {
				if !strings.Contains(st.Error, want) {
					t.Errorf("the status does not say %q: %q", want, st.Error)
				}
			}
			if n := b.opened() - opens; n != 0 {
				t.Errorf("%d port(s) opened after the link was lost", n)
			}
			if inits, reads := B.requests(); inits != 0 || reads != 0 {
				t.Errorf("B got %d identify and %d read request(s)", inits, reads)
			}
			_, rows := downloadedDrive(t, a, st.LastRecording.Saved)
			for _, row := range rows[1:] {
				if row[1] != "1000" {
					t.Errorf("a reading not from A before the link was lost: %v", row)
				}
			}
			if notes := logWarnings(a, filepath.Base(st.LastRecording.Saved)); !hasNote(notes, "ended while the link was lost") {
				t.Errorf("notes of the saved recording: %q", notes)
			}
			if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
				t.Errorf("kept: %q, %q; want COM7 and A as before", port, device)
			}
		})
	}
}

// The controls: while Windows lists the port the link was on as A's
// outgoing port, the link comes back there, also while A is out of reach
// for a while, also where Windows lists a second outgoing port of A, and
// also where some other records cannot be read.
func TestALostLinkComesBackOnThePortOfItsDevice(t *testing.T) {
	for _, c := range []struct {
		name  string
		after func(b *bench, A *adapter)
	}{
		{"same port, same device", func(b *bench, A *adapter) {}},
		{"a second outgoing port of the device listed", func(b *bench, A *adapter) { b.at["COM9"] = A }},
		{"some other records unread", func(b *bench, A *adapter) { b.complete = false }},
	} {
		t.Run(c.name, func(t *testing.T) {
			A := newAdapter(deviceA, 1000)
			b := newBench()
			b.at["COM7"] = A
			a := newBenchApp(t, b, 20*time.Second)
			recordOnA(t, a)
			b.set(func(b *bench) { c.after(b, A); b.down = true })
			A.last().gone.Store(true)
			waitHold(t, a, 6*time.Second, "attempts while A is out of reach", func(s holdStatus) bool {
				return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 2
			})
			b.set(func(b *bench) { b.down = false })
			back := waitHold(t, a, 6*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
			if back.Port != "COM7" || !back.Recording {
				t.Errorf("status once the link is back: %+v", back)
			}
			b.mu.Lock()
			com9 := b.opens["COM9"]
			b.mu.Unlock()
			if com9 != 0 {
				t.Errorf("COM9 opened %d time(s)", com9)
			}
		})
	}
}

// The ECU answers on COM7, but Windows' records of COM7 change between
// the moment it is opened and the ECU's answer: which device answered is
// not known, so no value is read and nothing is remembered.
func TestRecordsThatChangeWhileConnectingEndTheLink(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	b.afterOpen = func(b *bench, name string) { b.at[name] = B }
	a := newBenchApp(t, b, 20*time.Second)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true, "recordOnConnect": true}, nil)
	st := waitLink(t, a, "the link ended", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	for _, want := range []string{"The ECU answered on COM7, but Windows' records of that port changed while connecting",
		"it was the outgoing port of Bluetooth device " + deviceA, "once the ECU had answered it was the outgoing port of Bluetooth device " + deviceB,
		"nothing more is sent to it and nothing is remembered"} {
		if !strings.Contains(st.Error, want) {
			t.Errorf("the status does not say %q: %q", want, st.Error)
		}
	}
	if inits, reads := A.requests(); inits == 0 || reads != 0 {
		t.Errorf("A got %d identify and %d read request(s); want the identification only", inits, reads)
	}
	if port, device := settingsPort(t, a); port != "" || device != "" {
		t.Errorf("kept: %q, %q; want nothing", port, device)
	}
	if st.Recording {
		t.Error("a recording runs")
	}
}

// A lost link whose port Windows lists as A's when it is opened again, and
// as B's once the ECU has answered, is ended the same way: the identify
// request is all the port gets, and the drive is saved.
func TestRecordsThatChangeWhileALostLinkIsBroughtBackEndTheLink(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	recordOnA(t, a)
	b.set(func(b *bench) { b.afterOpen = func(b *bench, name string) { b.at[name] = B } })
	A.last().gone.Store(true)
	st := waitHold(t, a, 6*time.Second, "the link ended and the drive saved", func(s holdStatus) bool {
		return s.State == "off" && !s.Recording && s.LastRecording != nil && s.LastRecording.Saved != ""
	})
	if !strings.Contains(st.Error, "the ECU answered on COM7, but Windows' records of that port changed: it was the outgoing port of Bluetooth device "+deviceA) ||
		!strings.Contains(st.Error, "rather than read another device into the same recording") {
		t.Errorf("status: %q", st.Error)
	}
	reopened := A.last()
	if reopened.inits.Load() == 0 || reopened.reads.Load() != 0 {
		t.Errorf("the port opened again got %d identify and %d read request(s); want the identification only", reopened.inits.Load(), reopened.reads.Load())
	}
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Errorf("kept: %q, %q; want COM7 and A as before", port, device)
	}
}

// Connect sends the device the page listed the port with. If Windows lists
// the port as anything else when it is to be opened, it is not opened.
// Where Windows cannot be asked, the port is opened, and nothing but the
// identification is sent unless the records say once the ECU has
// answered that the port is the device's. An address that is not one is
// refused.
func TestConnectOpensNoPortThatChangedDeviceSinceItWasListed(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM5"] = B
	a := newBenchApp(t, b, 20*time.Second)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM5", "device": strings.ToLower(deviceA)}, nil)
	st := waitLink(t, a, "the connect refused", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	want := "COM5 was listed as the outgoing port of Bluetooth device " + deviceA + ", and Windows now lists it as the outgoing port of Bluetooth device " + deviceB + ". Nothing was opened."
	if !strings.Contains(st.Error, want) {
		t.Errorf("status: %q, want %q", st.Error, want)
	}
	if n := b.opened(); n != 0 {
		t.Errorf("%d port(s) opened", n)
	}
	// The incoming port under the number listed as A's.
	b.set(func(b *bench) { delete(b.at, "COM5"); b.incoming["COM5"] = true })
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM5", "device": deviceA}, nil)
	st = waitLink(t, a, "the connect refused", func(s linkStatus) bool { return s.State == "off" && strings.Contains(s.Error, "incoming") })
	if !strings.Contains(st.Error, "Windows now lists it as the incoming port of Windows' Bluetooth serial service. Nothing was opened.") || b.opened() != 0 {
		t.Errorf("incoming: %q, %d opened", st.Error, b.opened())
	}
	// The port still A's: connected.
	b.set(func(b *bench) { delete(b.incoming, "COM5"); b.at["COM5"] = A })
	connectFor(t, a, map[string]any{"port": "COM5", "device": deviceA})
	a.must("POST", "/api/live/disconnect", nil, nil)
	// Windows cannot be asked: nothing contradicts what the page listed
	// before the port is opened, but nothing confirms it once the ECU has
	// answered either, so nothing more is sent (Codex's review of line
	// 23ay).
	b.set(func(b *bench) { b.known = false })
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM5", "device": deviceA}, nil)
	st = waitLink(t, a, "the link ended", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	if !strings.Contains(st.Error, "The ECU answered on COM5, which was the outgoing port of Bluetooth device "+deviceA+", but once the ECU had answered Windows' records could not be read") || A.last().reads.Load() != 0 {
		t.Errorf("Windows not to be asked: %q, %d read request(s)", st.Error, A.last().reads.Load())
	}
	// Without a device, a port Windows says nothing of before or after is
	// opened and read as before.
	connectFor(t, a, map[string]any{"port": "COM5"})
	a.must("POST", "/api/live/disconnect", nil, nil)
	// Windows cannot be asked when the port is opened, and lists it as B's
	// once the ECU has answered: what the page listed is contradicted then.
	b.set(func(b *bench) {
		b.afterOpen = func(b *bench, name string) { b.known, b.at[name] = true, B }
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM5", "device": deviceA}, nil)
	st = waitLink(t, a, "the link ended", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	if !strings.Contains(st.Error, "it was the outgoing port of Bluetooth device "+deviceA+", and once the ECU had answered it was the outgoing port of Bluetooth device "+deviceB) {
		t.Errorf("contradicted once the ECU answered: %q", st.Error)
	}
	if reads := A.last().reads.Load(); reads != 0 {
		t.Errorf("%d read request(s) after the contradiction", reads)
	}
	b.set(func(b *bench) { b.afterOpen = nil })
	if code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": "COM5", "device": "COM5"}); code != 422 || !strings.Contains(msg, "not a Bluetooth address") {
		t.Errorf("an address that is not one: %d %q", code, msg)
	}
}

// "Find the tuner" keeps the device Windows listed the port with while the
// ECU answered there. If the records of that port change during the
// search, the port is neither chosen nor remembered.
func TestFindKeepsTheDeviceTheECUAnsweredThrough(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	var got struct {
		Found       string `json:"found"`
		FoundDevice string `json:"foundDevice"`
		Note        string `json:"note"`
	}
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "COM7" || got.FoundDevice != deviceA {
		t.Fatalf("search: %+v", got)
	}
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Fatalf("kept: %q, %q", port, device)
	}
	// While the search has COM7 open, Windows lists it as B's, and A's
	// outgoing port as COM12.
	b.set(func(b *bench) {
		b.afterOpen = func(b *bench, name string) {
			if name == "COM7" {
				b.at["COM7"], b.at["COM12"] = B, A
			}
		}
	})
	got.Found, got.FoundDevice = "", ""
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "" || got.FoundDevice != "" || !strings.Contains(got.Note, "The ECU answered on COM7, but Windows' records of that port changed during the search: it was the outgoing port of Bluetooth device "+deviceA+", and while the ECU answered it was the outgoing port of Bluetooth device "+deviceB) {
		t.Errorf("search while the records change: %+v", got)
	}
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Errorf("kept: %q, %q; want COM7 and A as before", port, device)
	}
	// A's port is COM12 now. Its record cannot be read once the search has
	// opened it: the records do not say, while the ECU answers, that the
	// port is still A's, so no port is chosen and what was kept stays
	// (Codex's review of line 23ay).
	b.set(func(b *bench) {
		b.at = map[string]*adapter{"COM12": A}
		b.afterOpen = func(b *bench, name string) { b.unread[name] = true }
	})
	got.Found, got.FoundDevice = "", ""
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "" || got.FoundDevice != "" || !strings.Contains(got.Note, "The ECU answered on COM12, which was the outgoing port of Bluetooth device "+deviceA+" before the search, but while it answered Windows' records could not be read, or not all of them, and did not say what COM12 is.") ||
		!strings.Contains(got.Note, "no port is chosen or remembered") {
		t.Errorf("search with the record unread while the ECU answered: %+v", got)
	}
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Errorf("kept: %q, %q; want COM7 and A as before", port, device)
	}
	// The control: the record read again, COM12 is A's while the ECU
	// answers, and it is chosen and remembered with A.
	b.set(func(b *bench) { b.unread = map[string]bool{}; b.afterOpen = nil })
	got.Found, got.FoundDevice = "", ""
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "COM12" || got.FoundDevice != deviceA {
		t.Errorf("search with the records read: %+v", got)
	}
	if port, device := settingsPort(t, a); port != "COM12" || device != deviceA {
		t.Errorf("kept: %q, %q; want COM12 and A", port, device)
	}
}

// "Find the tuner" takes what the port is from Windows' records read while
// the port is still open on the ECU's answer. Records read once the search
// has closed the port say nothing of the device that answered (Codex's
// review of line 23ay): here the record of COM7 cannot be read before the
// search or while A answers on it, and once the search has closed COM7,
// Windows lists it as B's outgoing port. COM7 is chosen, without a device,
// and B is not kept for it.
func TestFindTakesNoDeviceFromRecordsReadOnceThePortWasClosed(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	b.unread["COM7"] = true
	b.afterClose = func(b *bench, name string) {
		if name == "COM7" {
			delete(b.unread, "COM7")
			b.at["COM7"] = B
		}
	}
	a := newBenchApp(t, b, 20*time.Second)
	var got struct {
		Found       string `json:"found"`
		FoundDevice string `json:"foundDevice"`
		Note        string `json:"note"`
	}
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "COM7" || got.FoundDevice != "" {
		t.Errorf("search: %+v; want COM7 without a device", got)
	}
	if port, device := settingsPort(t, a); port != "COM7" || device != "" {
		t.Errorf("kept: %q, %q; want COM7 without a device", port, device)
	}
	if inits, reads := B.requests(); inits != 0 || reads != 0 || len(B.opened) != 0 {
		t.Errorf("B: %d opening(s), %d identify and %d read request(s)", len(B.opened), inits, reads)
	}
}

// Codex's review of line 23ay: Windows lists COM7 as A's outgoing port when
// Connect reads its records, then gives COM7 to B before the port is
// opened, and once B's ECU has answered, the records do not say what COM7
// is. That the port is still A's is not confirmed at the port that
// answered, so B gets the identify request and nothing more, no recording
// starts and nothing is remembered: with the device the page listed and
// without one.
func TestConnectReadsNothingFromAPortItsRecordsDoNotConfirm(t *testing.T) {
	for _, c := range []struct {
		name string
		req  map[string]any
		lose func(b *bench, B *adapter)
	}{
		{"with the device, the record unread", map[string]any{"port": "COM7", "device": deviceA, "recordOnConnect": true}, func(b *bench, B *adapter) { b.unread["COM7"] = true }},
		{"without a device, Windows not to be asked", map[string]any{"port": "COM7", "recordOnConnect": true}, func(b *bench, B *adapter) { b.known = false }},
		{"without a device, COM7 missing from records that are incomplete", map[string]any{"port": "COM7", "recordOnConnect": true}, func(b *bench, B *adapter) {
			delete(b.at, "COM7")
			b.wired["COM7"], b.complete = B, false
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.at["COM7"] = A
			b.beforeOpen = func(b *bench, name string) {
				if name == "COM7" {
					b.at["COM7"], b.at["COM23"] = B, A
					c.lose(b, B)
				}
			}
			a := newBenchApp(t, b, 20*time.Second)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			a.must("POST", "/api/live/connect", c.req, nil)
			st := waitHold(t, a, 6*time.Second, "the link ended", func(s holdStatus) bool { return s.State == "off" && s.Error != "" })
			for _, want := range []string{"The ECU answered on COM7, which was the outgoing port of Bluetooth device " + deviceA,
				"but once the ECU had answered Windows' records could not be read, or not all of them, and did not say what COM7 is",
				"nothing more is sent to it and nothing is remembered"} {
				if !strings.Contains(st.Error, want) {
					t.Errorf("the status does not say %q: %q", want, st.Error)
				}
			}
			if inits, reads := B.requests(); inits == 0 || reads != 0 {
				t.Errorf("B got %d identify and %d read request(s); want the identification only", inits, reads)
			}
			if inits, reads := A.requests(); inits != 0 || reads != 0 {
				t.Errorf("A got %d identify and %d read request(s)", inits, reads)
			}
			if st.Recording || st.LastRecording != nil {
				t.Errorf("a recording: %+v", st)
			}
			if port, device := settingsPort(t, a); port != "" || device != "" {
				t.Errorf("kept: %q, %q; want nothing", port, device)
			}
		})
	}
}

// The same at an attempt to bring a lost link back: Windows lists COM7 as
// A's when the attempt reads the records, gives COM7 to B before the port
// is opened, and once the ECU has answered, the record of COM7 cannot be
// read. The link ends rather than read B into A's drive: B gets the
// identify request and nothing more, the drive is saved with A's readings
// only, and A on COM7 stays what is remembered.
func TestALostLinkIsNotBroughtBackOnAPortItsRecordsDoNotConfirm(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	recordOnA(t, a)
	b.set(func(b *bench) {
		b.beforeOpen = func(b *bench, name string) {
			if name == "COM7" {
				b.at["COM7"], b.at["COM23"] = B, A
				b.unread["COM7"] = true
			}
		}
	})
	A.last().gone.Store(true)
	st := waitHold(t, a, 6*time.Second, "the link ended and the drive saved", func(s holdStatus) bool {
		return s.State == "off" && !s.Recording && s.LastRecording != nil && s.LastRecording.Saved != ""
	})
	for _, want := range []string{"the ECU answered on COM7, which was the outgoing port of Bluetooth device " + deviceA,
		"but once it had answered Windows' records could not be read, or not all of them, and did not say what COM7 is",
		"rather than read another device into the same recording"} {
		if !strings.Contains(st.Error, want) {
			t.Errorf("the status does not say %q: %q", want, st.Error)
		}
	}
	if inits, reads := B.requests(); inits == 0 || reads != 0 {
		t.Errorf("B got %d identify and %d read request(s); want the identification only", inits, reads)
	}
	_, rows := downloadedDrive(t, a, st.LastRecording.Saved)
	if len(rows) < 2 {
		t.Fatalf("saved drive: %q", rows)
	}
	for _, row := range rows[1:] {
		if row[1] != "1000" {
			t.Errorf("a reading not from A: %v", row)
		}
	}
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Errorf("kept: %q, %q; want COM7 and A as before", port, device)
	}
}

// Matching ECU IDs cannot prove which Bluetooth device answered the first
// time. If the lost link had no identity, a later Bluetooth listing stops
// the old recording, even if the listing appears only after serial open.
func TestAnUnidentifiedLinkCannotResumeThroughNewlyListedBluetooth(t *testing.T) {
	for _, tc := range []struct {
		name      string
		late      bool
		wantOpens int
	}{
		{"known before reopen", false, 0}, {"known at identification", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.known, b.at["COM7"] = false, A
			a := newBenchApp(t, b, 20*time.Second)
			recordOnA(t, a)
			b.set(func(b *bench) {
				b.at["COM7"], b.at["COM9"] = B, A
				b.known = !tc.late
				if tc.late {
					b.afterOpen = func(b *bench, _ string) { b.known = true }
				}
			})
			A.last().gone.Store(true)
			st := waitHold(t, a, 8*time.Second, "held drive to finish or resume", func(s holdStatus) bool {
				return s.State == "off" && s.LastRecording != nil && s.LastRecording.Saved != "" || s.Restored > 0 && s.Polls >= 2
			})
			if st.State != "off" || !strings.Contains(st.Error, deviceB) {
				t.Errorf("automatic reconnect: state %q, error %q", st.State, st.Error)
			}
			if inits, reads := B.requests(); inits != int64(tc.wantOpens) || reads != 0 || b.opened() != 1+tc.wantOpens {
				t.Errorf("replacement: %d opens, %d identifies, %d reads", b.opened()-1, inits, reads)
			}
			if st.LastRecording == nil || st.LastRecording.Saved == "" {
				t.Fatal("original recording was not finalized")
			}
			_, rows := downloadedDrive(t, a, st.LastRecording.Saved)
			if len(rows) < 2 {
				t.Fatal("empty original recording")
			}
			for _, row := range rows[1:] {
				if row[1] != "1000" {
					t.Fatalf("unexpected engine speed in original: %v", row)
				}
			}
		})
	}
}

// The same holds for a port Windows listed as the incoming port of its
// Bluetooth serial service before it was opened (an adapter answers on it
// here): once the ECU has answered, the records must say so again, in
// "Find the tuner" and at Connect.
func TestAnIncomingPortIsNotTakenUnlessItsRecordsSayAgainWhatItIs(t *testing.T) {
	A := newAdapter(deviceA, 1000)
	b := newBench()
	b.incoming["COM8"], b.wired["COM8"] = true, A
	b.afterOpen = func(b *bench, name string) { b.unread[name] = true }
	a := newBenchApp(t, b, 20*time.Second)
	var got struct {
		Found string `json:"found"`
		Note  string `json:"note"`
	}
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "" || !strings.Contains(got.Note, "The ECU answered on COM8, which was the incoming port of Windows' Bluetooth serial service before the search, but while it answered Windows' records could not be read") {
		t.Errorf("search: %+v", got)
	}
	b.set(func(b *bench) { b.unread = map[string]bool{} })
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM8"}, nil)
	st := waitLink(t, a, "the link ended", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	if !strings.Contains(st.Error, "The ECU answered on COM8, which was the incoming port of Windows' Bluetooth serial service, but once the ECU had answered Windows' records could not be read") {
		t.Errorf("connect: %q", st.Error)
	}
	if inits, reads := A.requests(); inits == 0 || reads != 0 {
		t.Errorf("%d identify and %d read request(s); want the identification only", inits, reads)
	}
	if port, device := settingsPort(t, a); port != "" || device != "" {
		t.Errorf("kept: %q, %q; want nothing", port, device)
	}
}

// Codex's review of line 23ay: a request for other values on the link that
// is up (another choice of values, sent without a device) is held to what
// the link's port was when its ECU first answered. While the link is up on
// A's outgoing port, Windows gives that number to B: the request opens
// nothing, and B gets nothing.
func TestARequestForOtherValuesOnTheLinkThatIsUpOpensNoOtherDevice(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	recordOnA(t, a)
	b.set(func(b *bench) { b.at["COM7"], b.at["COM23"] = B, A })
	opens := b.opened()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "profile": "all-supported"}, nil)
	st := waitHold(t, a, 6*time.Second, "the request refused", func(s holdStatus) bool { return s.State == "off" && s.Error != "" })
	want := "COM7 was listed as the outgoing port of Bluetooth device " + deviceA + ", and Windows now lists it as the outgoing port of Bluetooth device " + deviceB + ". Nothing was opened."
	if !strings.Contains(st.Error, want) {
		t.Errorf("status: %q, want %q", st.Error, want)
	}
	if n := b.opened() - opens; n != 0 {
		t.Errorf("%d port(s) opened", n)
	}
	if inits, reads := B.requests(); inits != 0 || reads != 0 || len(B.opened) != 0 {
		t.Errorf("B: %d opening(s), %d identify and %d read request(s)", len(B.opened), inits, reads)
	}
	// The control: with the records unchanged, the same request reads the
	// other values on A.
	b.set(func(b *bench) { b.at = map[string]*adapter{"COM7": A} })
	connectFor(t, a, map[string]any{"port": "COM7", "params": []string{"rpm"}})
	connectFor(t, a, map[string]any{"port": "COM7", "profile": "all-supported"})
	if inits, reads := B.requests(); inits != 0 || reads != 0 {
		t.Errorf("B got %d identify and %d read request(s)", inits, reads)
	}
	// A request for another port, without a device, is not held to the
	// link that is up: an adapter on a USB cable there is read.
	C := newAdapter("", 2000)
	b.set(func(b *bench) { b.wired["COM3"] = C })
	connectFor(t, a, map[string]any{"port": "COM3"})
	if _, reads := C.requests(); reads == 0 {
		t.Error("the adapter on COM3 was not read")
	}
}

// Codex's review of 20:37 UTC on issue 26: a window that remembers B at
// the number of the link that is up asks for other values with B's
// address. The request is held to the link that is up, not to the window's
// device: while COM7 is still A's it reads the other values on A, and once
// Windows gives COM7 to B it opens nothing and B gets nothing. With the
// link off, the same request is a connection of its own, and reads B.
func TestARequestForOtherValuesNamingAnotherDeviceIsHeldToTheLinkThatIsUp(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	recordOnA(t, a)
	_, before := A.requests()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "device": deviceB, "params": []string{"rpm"}}, nil)
	st := waitHold(t, a, 6*time.Second, "the other values read, or the request refused", func(s holdStatus) bool {
		return s.State == "on" && s.Polls >= 1 || s.State == "off" && s.Error != ""
	})
	if _, reads := A.requests(); st.State != "on" || reads <= before {
		t.Fatalf("with COM7 still A's: %+v; %d read request(s) to A before, %d after", st, before, reads)
	}
	b.set(func(b *bench) { b.at["COM7"], b.at["COM23"] = B, A })
	opens := b.opened()
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "device": deviceB, "profile": "all-supported"}, nil)
	st = waitHold(t, a, 6*time.Second, "the request refused", func(s holdStatus) bool { return s.State == "off" && s.Error != "" })
	want := "COM7 was listed as the outgoing port of Bluetooth device " + deviceA + ", and Windows now lists it as the outgoing port of Bluetooth device " + deviceB + ". Nothing was opened."
	if !strings.Contains(st.Error, want) {
		t.Errorf("status: %q, want %q", st.Error, want)
	}
	if n := b.opened() - opens; n != 0 {
		t.Errorf("%d port(s) opened", n)
	}
	if inits, reads := B.requests(); inits != 0 || reads != 0 || len(B.opened) != 0 {
		t.Errorf("B: %d opening(s), %d identify and %d read request(s)", len(B.opened), inits, reads)
	}
	connectFor(t, a, map[string]any{"port": "COM7", "device": deviceB, "params": []string{"rpm"}})
	if _, reads := B.requests(); reads == 0 {
		t.Error("B was not read once the link was off")
	}
}

// The active COM number was never identified. A request from another window
// or a fresh Windows listing cannot prove which adapter gave the original
// readings. A refusal must leave the original handle and its recording live.
func TestChangingProfileOnAnUnidentifiedBluetoothLinkKeepsItsRecording(t *testing.T) {
	for _, tc := range []struct {
		name, device     string
		moved, inventory bool
	}{
		{"same A", deviceA, false, true},
		{"remembered A after B took COM7", deviceA, true, true},
		{"stale B after B took COM7", deviceB, true, true},
		{"no address but COM7 is now Bluetooth", "", true, true},
		{"window knows A but Windows still cannot identify it", deviceA, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.known, b.at["COM7"] = false, A
			a := newBenchApp(t, b, 20*time.Second)
			recordOnA(t, a)
			b.set(func(b *bench) {
				b.known = tc.inventory
				if tc.moved {
					b.at["COM7"], b.at["COM9"] = B, A
				}
			})
			code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": "COM7", "device": tc.device, "profile": allSupportedProfile})
			if code != 422 || !strings.Contains(msg, "Disconnect") || !strings.Contains(msg, "Look again") {
				t.Fatalf("profile request: HTTP %d, %q", code, msg)
			}
			var after holdStatus
			a.must("GET", "/api/live/status", nil, &after)
			if after.State != "on" || !after.Recording || len(after.Params) != 1 || after.Params[0].ID != "rpm" {
				t.Fatalf("original profile or recording changed: %+v", after)
			}
			waitHold(t, a, 4*time.Second, "more original readings after refusal", func(s holdStatus) bool {
				return s.Recording && s.Polls > after.Polls
			})
			a.must("POST", "/api/live/disconnect", map[string]any{}, nil)
			a.must("GET", "/api/live/status", nil, &after)
			if after.LastRecording == nil || after.LastRecording.Saved == "" {
				t.Fatal("original recording was not saved at disconnect")
			}
			_, rows := downloadedDrive(t, a, after.LastRecording.Saved)
			if len(rows) < 2 {
				t.Fatal("empty original recording")
			}
			for _, row := range rows[1:] {
				if row[1] != "1000" {
					t.Fatalf("unexpected engine speed in original: %v", row)
				}
			}
			if inits, reads := B.requests(); b.opened() != 1 || inits != 0 || reads != 0 {
				t.Errorf("%d total opens; replacement got %d identifications and %d reads", b.opened(), inits, reads)
			}
			if tc.inventory {
				selected := A
				if tc.moved {
					selected = B
				}
				connectFor(t, a, map[string]any{"port": "COM7", "device": selected.address, "profile": allSupportedProfile})
				if _, reads := selected.requests(); reads == 0 || b.opened() != 2 {
					t.Fatalf("deliberate connection: %d opens, %d reads", b.opened(), reads)
				}
			}
		})
	}
}

// The inventory can become readable only after the previous connection has
// been released. A profile change must still take no data from a new device.
func TestUnidentifiedLinkBecomesBluetoothWhileReopening(t *testing.T) {
	for _, tc := range []struct {
		name      string
		visibleAt int32
		wantInits int64
	}{
		{"before opening", 2, 0}, {"after identification", 3, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.at["COM7"] = A
			var changed atomic.Bool
			var inventories atomic.Int32
			a := newAppWith(t, func(cfg *Config) {
				cfg.OpenPort, cfg.ListPorts = b.open, b.names
				cfg.btInventory = func() btInventory {
					if changed.Load() && inventories.Add(1) >= tc.visibleAt {
						return b.inventory()
					}
					return btInventory{}
				}
			})
			recordOnA(t, a)
			b.set(func(b *bench) { b.at["COM7"], b.at["COM9"] = B, A })
			changed.Store(true)
			a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "profile": allSupportedProfile}, nil)
			st := waitHold(t, a, 5*time.Second, "reopen checked", func(s holdStatus) bool {
				return s.State == "off" && s.Error != "" || s.State == "on" && s.Polls > 0
			})
			if st.State != "off" || !strings.Contains(st.Error, "Which device the link that was on that port before was on is not known") || st.LastRecording == nil || st.LastRecording.Saved == "" {
				t.Fatalf("reopen: %+v", st)
			}
			if inits, reads := B.requests(); inits != tc.wantInits || reads != 0 {
				t.Errorf("replacement got %d identifications and %d reads", inits, reads)
			}
		})
	}
}

// A second window can change the profile again before the preceding Connect
// finishes opening the port. Keep any device already named by the first
// request or found by its pre-open Windows inventory.
func TestConnectingPortKeepsItsDeviceAcrossAnotherProfileRequest(t *testing.T) {
	for _, known := range []bool{false, true} {
		label := "device from first request"
		first := map[string]any{"port": "COM7", "device": deviceA, "params": []string{"rpm"}}
		if known {
			label = "device from first inventory"
			delete(first, "device")
		}
		t.Run(label, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.known, b.at["COM7"] = known, A
			entered, release := make(chan struct{}), make(chan struct{})
			var firstOpen atomic.Bool
			a := newAppWith(t, func(cfg *Config) {
				cfg.ListPorts, cfg.btInventory = b.names, b.inventory
				cfg.OpenPort = func(port string) (ssm.Port, error) {
					p, err := b.open(port)
					if firstOpen.CompareAndSwap(false, true) {
						close(entered)
						<-release
					}
					return p, err
				}
				cfg.LinkWait = 25 * time.Millisecond
			})
			defer close(release)
			a.must("POST", "/api/live/connect", first, nil)
			select {
			case <-entered:
			case <-time.After(4 * time.Second):
				t.Fatal("first request did not reach the serial open")
			}
			b.set(func(b *bench) { b.known, b.at["COM7"], b.at["COM9"] = true, B, A })
			a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "device": deviceB, "profile": allSupportedProfile}, nil)
			checkReplacementWasHeld(t, a, B)
		})
	}
}

func checkReplacementWasHeld(t *testing.T, a *app, replacement *adapter) {
	t.Helper()
	st := waitHold(t, a, 6*time.Second, "profile request to finish", func(s holdStatus) bool {
		return s.State == "on" && s.Polls >= 1 || s.State == "off" && s.Error != ""
	})
	if st.State != "off" || !strings.Contains(st.Error, deviceA) || !strings.Contains(st.Error, deviceB) {
		t.Errorf("profile change: state %q, error %q", st.State, st.Error)
	}
	replacement.mu.Lock()
	opens := len(replacement.opened)
	replacement.mu.Unlock()
	if init, reads := replacement.requests(); opens != 0 || init != 0 || reads != 0 {
		t.Errorf("replacement adapter: %d opens, %d identifications and %d reads", opens, init, reads)
	}
}

// Codex's review of 20:37 UTC on issue 26: on a page opened afresh while
// Windows cannot be asked which device each port belongs to, the list
// chooses no port for A, remembered on COM7, and says for which port and
// device it chose none (withheld), for the page to send A with COM7 when
// COM7 is chosen by hand. COM7 sent with A then reads nothing from B, which
// has COM7 now. Once Windows can be asked again, A is found on COM9 and
// nothing is withheld. A port remembered without a device is chosen by its
// number, and nothing is withheld either.
func TestThePortListSaysForWhichRememberedPortItChoseNone(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	connectFor(t, a, map[string]any{"port": "COM7", "params": []string{"rpm"}})
	a.must("POST", "/api/live/disconnect", nil, nil)
	type list struct {
		Last     string            `json:"last"`
		LastNote string            `json:"lastNote"`
		Withheld map[string]string `json:"withheld"`
	}
	b.set(func(b *bench) { b.known = false; b.at = map[string]*adapter{"COM7": B, "COM9": A} })
	var l list
	a.must("GET", "/api/live/ports", nil, &l)
	if l.Last != "" || !strings.Contains(l.LastNote, "cannot be checked") || len(l.Withheld) != 2 || l.Withheld["port"] != "COM7" || l.Withheld["device"] != deviceA {
		t.Errorf("Windows not to be asked: %+v", l)
	}
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "device": deviceA, "params": []string{"rpm"}}, nil)
	waitHold(t, a, 6*time.Second, "the link ended", func(s holdStatus) bool { return s.State == "off" && s.Error != "" })
	if _, reads := B.requests(); reads != 0 {
		t.Errorf("B: %d read request(s)", reads)
	}
	b.set(func(b *bench) { b.known = true })
	l = list{}
	a.must("GET", "/api/live/ports", nil, &l)
	if l.Last != "COM9" || l.Withheld != nil {
		t.Errorf("Windows to be asked again: %+v", l)
	}
	C := newAdapter("", 2000)
	b.set(func(b *bench) { b.wired["COM3"] = C })
	connectFor(t, a, map[string]any{"port": "COM3", "params": []string{"rpm"}})
	a.must("POST", "/api/live/disconnect", nil, nil)
	b.set(func(b *bench) { b.known = false })
	l = list{}
	a.must("GET", "/api/live/ports", nil, &l)
	if l.Last != "COM3" || l.LastNote != "" || l.Withheld != nil {
		t.Errorf("a port remembered without a device: %+v", l)
	}
}

// A link on a port of no Bluetooth device (a USB cable, say) is brought
// back on the same port, as before; but not once Windows lists that port
// as the outgoing port of a Bluetooth device.
func TestALinkOnAPortOfNoBluetoothDeviceComesBackOnTheSamePort(t *testing.T) {
	for _, c := range []struct {
		name  string
		after func(b *bench, A, B *adapter)
		back  bool
	}{
		{"the same port", func(b *bench, A, B *adapter) {}, true},
		{"the port now a Bluetooth device's", func(b *bench, A, B *adapter) { delete(b.wired, "COM3"); b.at["COM3"] = B }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
			b := newBench()
			b.wired["COM3"] = A
			a := newBenchApp(t, b, 20*time.Second)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			connectFor(t, a, map[string]any{"port": "COM3", "params": []string{"rpm"}, "reconnect": true})
			a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
			waitForPolls(t, a, 3)
			b.set(func(b *bench) { c.after(b, A, B) })
			A.last().gone.Store(true)
			if c.back {
				back := waitHold(t, a, 6*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
				if back.Port != "COM3" {
					t.Errorf("back on %q", back.Port)
				}
				return
			}
			st := waitHold(t, a, 6*time.Second, "the link ended and the drive saved", func(s holdStatus) bool {
				return s.State == "off" && !s.Recording && s.LastRecording != nil && s.LastRecording.Saved != ""
			})
			if !strings.Contains(st.Error, "It was on COM3, a port that is not one of Windows' Bluetooth serial ports; Windows now lists that port as the outgoing port of Bluetooth device "+deviceB) {
				t.Errorf("status: %q", st.Error)
			}
			if inits, reads := B.requests(); inits != 0 || reads != 0 || len(B.opened) != 0 {
				t.Errorf("B: %d opening(s), %d identify and %d read request(s)", len(B.opened), inits, reads)
			}
		})
	}
}

// A connection on a port whose record cannot be read keeps the address
// kept for that port (Codex: a partial lookup cleared a confirmed one).
// With that record unread, the port is not chosen by its number; once the
// records can be read, the device is found under its new number.
func TestAnUnreadRecordDoesNotForgetTheDevice(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	connectFor(t, a, map[string]any{"port": "COM7"})
	a.must("POST", "/api/live/disconnect", nil, nil)
	b.set(func(b *bench) { b.unread["COM7"] = true })
	connectFor(t, a, map[string]any{"port": "COM7"})
	a.must("POST", "/api/live/disconnect", nil, nil)
	if port, device := settingsPort(t, a); port != "COM7" || device != deviceA {
		t.Fatalf("kept after a connection with the record unread: %q, %q", port, device)
	}
	var got markedPortsReply
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "" || !strings.Contains(got.LastNote, "The records of some ports could not be read, so whether COM7 still belongs to that device is not known") {
		t.Errorf("record unread: %q (%q)", got.Last, got.LastNote)
	}
	b.set(func(b *bench) { delete(b.unread, "COM7"); b.at["COM7"], b.at["COM9"] = B, A })
	got = markedPortsReply{}
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "COM9" || !strings.Contains(got.LastNote, "COM9 is chosen") {
		t.Errorf("records read again: %q (%q)", got.Last, got.LastNote)
	}
}

// The port list chooses the port the ECU last answered on while Windows
// lists it as the device's outgoing port, also where it lists a second
// one. Otherwise it chooses the device's one outgoing port, and none where
// there are two or more or where not every record could be read.
func TestTheRememberedServiceIsPreferredAndOtherwiseOnlyAUniqueOne(t *testing.T) {
	const kept = `{"lastPort": "COM7", "lastDevice": "` + deviceA + `"}`
	out := btPort{Outgoing: true, Address: deviceA}
	for _, c := range []struct {
		name     string
		names    []string
		bt       map[string]btPort
		complete bool
		last     string
		noteHas  string
	}{
		{"the old port and a second one", []string{"COM7", "COM10"}, map[string]btPort{"COM7": out, "COM10": out}, true, "COM7", ""},
		{"two others", []string{"COM9", "COM10"}, map[string]btPort{"COM9": out, "COM10": out}, true, "", "more than one outgoing port of that device (COM10, COM9)"},
		{"one other, some records unread", []string{"COM9"}, map[string]btPort{"COM9": out}, false, "", "Windows lists COM9 as an outgoing port of that device, but the records of some ports could not be read"},
		{"one other", []string{"COM9"}, map[string]btPort{"COM9": out}, true, "COM9", "COM9 is chosen"},
		{"none, some records unread", []string{"COM3"}, map[string]btPort{}, false, "", "Windows lists no outgoing port of that device among the others"},
		// Codex's review of line 23ay: the device's outgoing ports are
		// counted in all of the records, also those of ports not listed.
		{"one other in the records, not listed", []string{"COM3"}, map[string]btPort{"COM9": out}, true, "", "Windows' records give COM9 as the outgoing port of that device, but it is not among the ports listed, so no port is chosen"},
		{"two others in the records, one not listed", []string{"COM10"}, map[string]btPort{"COM10": out, "COM11": out}, true, "", "more than one outgoing port of that device (COM10, COM11)"},
	} {
		a := newAppWith(t, func(cfg *Config) {
			if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(cfg.DataDir, liveSettingsFile), []byte(kept), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg.ListPorts = func() []string { return c.names }
			cfg.btInventory = func() btInventory { return btInventory{ports: c.bt, known: true, complete: c.complete} }
		})
		var got markedPortsReply
		a.must("GET", "/api/live/ports", nil, &got)
		if got.Last != c.last || (c.noteHas == "") != (got.LastNote == "") || !strings.Contains(got.LastNote, c.noteHas) {
			t.Errorf("%s: %q (%q), want %q with a note holding %q", c.name, got.Last, got.LastNote, c.last, c.noteHas)
		}
	}
}

// The page asks about the port chosen on it, with the device it listed it
// with: the same port while it is still that device's, the device's port
// under its new number, or none, each with the page's own note.
func TestThePortChosenOnThePageIsLookedForByItsDevice(t *testing.T) {
	A, B := newAdapter(deviceA, 1000), newAdapter(deviceB, 3000)
	b := newBench()
	b.at["COM5"], b.at["COM3"] = A, B
	a := newBenchApp(t, b, 20*time.Second)
	ask := func(query string) markedPortsReply {
		var got markedPortsReply
		a.must("GET", "/api/live/ports?"+query, nil, &got)
		return got
	}
	if got := ask("port=COM5&device=" + deviceA); got.Last != "COM5" || got.LastNote != "" {
		t.Errorf("unchanged: %q (%q)", got.Last, got.LastNote)
	}
	b.set(func(b *bench) { b.at["COM5"], b.at["COM9"] = B, A })
	if got := ask("port=COM5&device=" + strings.ToLower(deviceA)); got.Last != "COM9" || !strings.Contains(got.LastNote, "COM5 was chosen on this page. Windows now lists the outgoing port of the same Bluetooth device as COM9, so COM9 is chosen.") {
		t.Errorf("moved: %q (%q)", got.Last, got.LastNote)
	}
	b.set(func(b *bench) { delete(b.at, "COM9") })
	if got := ask("port=COM5&device=" + deviceA); got.Last != "" || !strings.Contains(got.LastNote, "COM5, chosen on this page, was listed as the outgoing port of a Bluetooth device. COM5 now belongs to another device") {
		t.Errorf("gone: %q (%q)", got.Last, got.LastNote)
	}
	// Without a device, or with one that is not an address, the port is
	// given by its name.
	for _, q := range []string{"port=COM3", "port=COM3&device=nonsense"} {
		if got := ask(q); got.Last != "COM3" || got.LastNote != "" {
			t.Errorf("%s: %q (%q)", q, got.Last, got.LastNote)
		}
	}
	// Without a port, the port the ECU last answered on is asked about.
	if got := ask(""); got.Last != "" || got.LastNote != "" {
		t.Errorf("nothing remembered: %q (%q)", got.Last, got.LastNote)
	}
}

// Windows' records of the present ports: complete only when the walk
// through them ended normally and every record needed was read and
// understood.
func TestTheRecordsOfThePortsAreCompleteOnlyWhenAllWereRead(t *testing.T) {
	const (
		outA = `BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&1A2B3C4D&0&00112233AABB_C00000000`
		outB = `BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&1A2B3C4D&0&667788990011_C00000000`
		in   = `BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0000\7&1A2B3C4D&0&000000000000_00000000`
		odd  = `BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_X\7&1&0&NOTANADDRESS_C0`
		usb  = `USB\VID_0403&PID_6001\A12345`
		usb2 = `USB\VID_0403&PID_6001\B67890`
	)
	fault := errors.New("made-up fault")
	good := []portRecord{{id: outA, name: "com7"}, {id: in, name: "COM8"}, {id: usb}}
	for _, c := range []struct {
		name     string
		records  []portRecord
		end      error
		ports    map[string]btPort
		complete bool
	}{
		{"all read", good, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}, "COM8": {}}, true},
		{"the walk cut short", good, fault, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}, "COM8": {}}, false},
		{"an id unread", append(append([]portRecord(nil), good...), portRecord{idErr: fault}), nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}, "COM8": {}}, false},
		{"a Bluetooth id of another form", []portRecord{{id: outA, name: "COM7"}, {id: `BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_X\7&1&0&NOTANADDRESS_C0`}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}}, false},
		{"a port name unread", []portRecord{{id: outA, nameErr: fault}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM8": {}}, false},
		{"a port name empty", []portRecord{{id: outA}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM8": {}}, false},
		{"one name, two devices", []portRecord{{id: outA, name: "COM7"}, {id: outB, name: "COM7"}, {id: outA, name: "com7"}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM8": {}}, false},
		{"one name, the same device twice", []portRecord{{id: outA, name: "COM7"}, {id: outA, name: "COM7"}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}}, true},
		// Codex's review of line 23ay: a name that a record of a port of
		// another device gives too leaves it unknown which device the port
		// leads to.
		{"one name, a Bluetooth port and a USB port", []portRecord{{id: outA, name: "COM7"}, {id: usb, name: "com7"}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM8": {}}, false},
		{"one name, a Bluetooth port and a Bluetooth record of another form", []portRecord{{id: outA, name: "COM7"}, {id: odd, name: "COM7"}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM8": {}}, false},
		{"one name, two USB ports", []portRecord{{id: usb, name: "COM3"}, {id: usb2, name: "COM3"}, {id: outA, name: "COM7"}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}}, true},
		{"a USB port of another name", []portRecord{{id: outA, name: "COM7"}, {id: usb, name: "COM3"}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}}, true},
		{"a USB port's name unread", []portRecord{{id: outA, name: "COM7"}, {id: usb, nameErr: fault}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}}, false},
		// Codex's review of 20:37 UTC on issue 26: a record whose id could
		// not be read may be any device's: a port name it gives too
		// leaves it unknown which device the port leads to; another name
		// leaves the port as it is.
		{"an id unread, its port name the Bluetooth port's", []portRecord{{id: outA, name: "COM7"}, {idErr: fault, name: "com7"}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM8": {}}, false},
		{"an id unread, its port name another", []portRecord{{id: outA, name: "COM7"}, {idErr: fault, name: "COM9"}, {id: in, name: "COM8"}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}, "COM8": {}}, false},
		{"an id and its port name unread", []portRecord{{id: outA, name: "COM7"}, {idErr: fault, nameErr: fault}}, nil, map[string]btPort{"COM7": {Outgoing: true, Address: deviceA}}, false},
		{"no port at all", nil, nil, map[string]btPort{}, true},
	} {
		inv := readBluetoothRecords(c.records, c.end)
		if !inv.known || inv.complete != c.complete || len(inv.ports) != len(c.ports) {
			t.Errorf("%s: %+v, want complete %v and %v", c.name, inv, c.complete, c.ports)
			continue
		}
		for name, p := range c.ports {
			if inv.ports[name] != p {
				t.Errorf("%s: %s is %+v, want %+v", c.name, name, inv.ports[name], p)
			}
		}
	}
}

// The walk through the records reads the port name of every record, also
// of one whose id could not be read (Codex's review of 20:37 UTC on issue
// 26: that name was not read, and COM7, which it gives too, was taken as
// A's). A record of no Bluetooth port for which Windows keeps no name
// gives none; one of a Bluetooth port gives the error. The walk ends where
// Windows says there are no more records, where moving to the next one
// fails, and after maxPortDevices records.
func TestTheWalkReadsThePortNameOfEveryRecord(t *testing.T) {
	const (
		outA = `BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&1A2B3C4D&0&00112233AABB_C00000000`
		usb  = `USB\VID_0403&PID_6001\A12345`
	)
	fault, missing := errors.New("made-up fault"), errors.New("made-up: no name kept")
	walk := func(recs []portRecord, end error, limit int) ([]portRecord, error) {
		var cur portRecord
		return walkPortRecords(portRecordSource{
			next: func(i int) (bool, error) {
				switch {
				case i < len(recs):
					cur = recs[i]
					return true, nil
				case i < limit:
					cur = portRecord{id: usb, nameErr: missing}
					return true, nil
				}
				return false, end
			},
			id:     func() (string, error) { return cur.id, cur.idErr },
			name:   func() (string, error) { return cur.name, cur.nameErr },
			noName: func(err error) bool { return err == missing },
		})
	}
	records, end := walk([]portRecord{{id: outA, name: "COM7"}, {idErr: fault, name: "COM7"}, {id: usb, nameErr: missing}, {id: outA, nameErr: missing}, {idErr: fault, nameErr: missing}, {id: usb, nameErr: fault}}, nil, 0)
	want := []portRecord{{id: outA, name: "COM7"}, {idErr: fault, name: "COM7"}, {id: usb}, {id: outA, nameErr: missing}, {idErr: fault}, {id: usb, nameErr: fault}}
	if end != nil || !reflect.DeepEqual(records, want) {
		t.Errorf("records %+v, end %v; want %+v", records, end, want)
	}
	if id := readBluetoothRecords(records, end).identify("COM7"); id.known {
		t.Errorf("COM7, which a record of an unread id gives too, is %v", id)
	}
	if records, end = walk([]portRecord{{id: outA, name: "COM7"}}, fault, 0); end != fault || len(records) != 1 {
		t.Errorf("cut short: %d record(s), end %v", len(records), end)
	}
	if records, end = walk(nil, nil, maxPortDevices+5); end != errTooManyPorts || len(records) != maxPortDevices {
		t.Errorf("too many: %d record(s), end %v", len(records), end)
	}
}

// Reads of one port agree when every known one says the same.
func TestReadsOfAPortAreBoundOnlyWhenTheyAgree(t *testing.T) {
	a := portIdentity{known: true, side: btOutgoing, device: deviceA}
	b := portIdentity{known: true, side: btOutgoing, device: deviceB}
	none := portIdentity{known: true}
	var unknown portIdentity
	for _, c := range []struct {
		reads []portIdentity
		id    portIdentity
		clash bool
	}{
		{nil, unknown, false},
		{[]portIdentity{unknown, unknown}, unknown, false},
		{[]portIdentity{unknown, a, unknown, a}, a, false},
		{[]portIdentity{a, b}, unknown, true},
		{[]portIdentity{unknown, a, unknown, none}, unknown, true},
		{[]portIdentity{none, none}, none, false},
	} {
		id, was, now, clash := bindIdentity(c.reads...)
		if id != c.id || clash != c.clash || clash && (was == now || !was.known || !now.known) {
			t.Errorf("%+v: %+v (%+v, %+v, %v)", c.reads, id, was, now, clash)
		}
	}
	if s := (portIdentity{known: true, side: btIncoming}).String(); s != "the incoming port of Windows' Bluetooth serial service" {
		t.Errorf("incoming: %q", s)
	}
	if s := none.String(); s != "a port that is not one of Windows' Bluetooth serial ports" {
		t.Errorf("none: %q", s)
	}
}

// A lost link that does not come back within the time, after Windows gave
// its device another port number, says on which port it was lost and on
// which the attempts were made.
func TestALinkGivenUpNamesThePortItWasTriedOn(t *testing.T) {
	A := newAdapter(deviceA, 1000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 1500*time.Millisecond)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectFor(t, a, map[string]any{"port": "COM7", "params": []string{"rpm"}, "reconnect": true})
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	b.set(func(b *bench) { b.at = map[string]*adapter{"COM15": A}; b.down = true })
	A.last().gone.Store(true)
	st := waitHold(t, a, 8*time.Second, "the link given up and the drive saved", func(s holdStatus) bool {
		return s.State == "off" && !s.Recording && s.LastRecording != nil && s.LastRecording.Saved != ""
	})
	if want := "on COM7 and did not come back on COM15, the outgoing port Windows listed for the same Bluetooth device, within"; !strings.Contains(st.Error, want) {
		t.Errorf("status: %q", st.Error)
	}
	b.mu.Lock()
	tried := b.opens["COM15"]
	b.mu.Unlock()
	if tried == 0 {
		t.Error("no attempt on COM15")
	}
}
