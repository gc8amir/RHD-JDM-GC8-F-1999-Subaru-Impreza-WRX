package server

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// The device instance id of a COM port of Windows' own Bluetooth serial
// service holds the address of the paired device the port connects to, or
// twelve zeros for the incoming port; an id of any other form says nothing.
// The addresses here are made up.
func TestBluetoothInstanceIdsTellTheTwoPortsApart(t *testing.T) {
	for _, c := range []struct {
		id       string
		ok       bool
		outgoing bool
		address  string
	}{
		{`BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&1A2B3C4D&0&00112233AABB_C00000000`, true, true, "00:11:22:33:AA:BB"},
		{`BTHENUM\{00001101-0000-1000-8000-00805f9b34fb}_LOCALMFG&0002\7&1a2b3c4d&0&00112233aabb_c00000000`, true, true, "00:11:22:33:AA:BB"},
		{`bthenum\{00001101-0000-1000-8000-00805F9B34FB}_VID&0001005D_PID&223B\7&5E6F&0&A0B1C2D3E4F5_C00000000`, true, true, "A0:B1:C2:D3:E4:F5"},
		{`BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0000\7&1A2B3C4D&0&000000000000_00000000`, true, false, ""},
		{`USB\VID_0403&PID_6001\A12345`, false, false, ""},
		{`FTDIBUS\VID_0403+PID_6001+A12345A\0000`, false, false, ""},
		{`BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&1A2B3C4D&0&00112233AAB_C00000000`, false, false, ""},
		{`BTHENUM\{00001101-0000-1000-8000-00805F9B34FB}_LOCALMFG&0002\7&1A2B3C4D&0&00112233AAGG_C00000000`, false, false, ""},
		{`BTHENUM\`, false, false, ""},
	} {
		p, ok := parseBluetoothInstance(c.id)
		if ok != c.ok || p.Outgoing != c.outgoing || p.Address != c.address {
			t.Errorf("%s: got %+v, %v; want outgoing %v, address %q, recognised %v", c.id, p, ok, c.outgoing, c.address, c.ok)
		}
	}
}

// The port list marks each port of Windows' Bluetooth serial service as
// outgoing or incoming, with the address of the device an outgoing one
// connects to, whatever the case of its name; other ports are not marked.
func TestPortListMarksTheBluetoothPorts(t *testing.T) {
	details := []*enumerator.PortDetails{
		{Name: "COM4", Product: "Standard Serial over Bluetooth link (COM4)"},
		{Name: "COM3", IsUSB: true, VID: "0403", PID: "6001", Product: "USB Serial Port"},
	}
	bt := map[string]btPort{"COM4": {}, "COM8": {Outgoing: true, Address: "00:11:22:33:AA:BB"}}
	got := availablePorts(details, []string{"com8", "COM4"}, bt)
	if len(got) != 4 || got[0].Name != "COM3" || got[1].Name != "COM4" || got[2].Name != "com8" || !got[3].Sim {
		t.Fatalf("port list = %+v", got)
	}
	if got[0].Bluetooth != "" || !got[0].usb || got[1].Bluetooth != "incoming" || got[1].Device != "" || got[1].Detail != details[0].Product ||
		got[2].Bluetooth != "outgoing" || got[2].Device != "00:11:22:33:AA:BB" || got[3].Bluetooth != "" {
		t.Errorf("marks: %+v", got)
	}
}

type markedPortsReply struct {
	Ports []struct {
		Name      string `json:"name"`
		Bluetooth string `json:"bluetooth"`
		Device    string `json:"device"`
		Known     bool   `json:"known"`
	} `json:"ports"`
	Last     string `json:"last"`
	LastNote string `json:"lastNote"`
}

// The list says of each port whether Windows' records said what it is: a
// port without a Bluetooth mark is then none of Windows' Bluetooth serial
// ports; otherwise it may be any. The page keeps a device it chose a port
// by across a list that cannot say (Codex's review of line 23ay).
func TestThePortListSaysOfWhichPortsTheRecordsSaidWhatTheyAre(t *testing.T) {
	out := btPort{Outgoing: true, Address: "00:11:22:33:AA:BB"}
	for _, c := range []struct {
		name  string
		inv   btInventory
		known map[string]bool
	}{
		{"all read", btInventory{ports: map[string]btPort{"COM7": out}, known: true, complete: true}, map[string]bool{"COM3": true, "COM7": true}},
		{"some unread", btInventory{ports: map[string]btPort{"COM7": out}, known: true}, map[string]bool{"COM3": false, "COM7": true}},
		{"Windows not to be asked", btInventory{}, map[string]bool{"COM3": false, "COM7": false}},
	} {
		a := newAppWith(t, func(cfg *Config) {
			cfg.ListPorts = func() []string { return []string{"COM3", "COM7"} }
			cfg.btInventory = func() btInventory { return c.inv }
		})
		var got markedPortsReply
		a.must("GET", "/api/live/ports", nil, &got)
		if len(got.Ports) != 3 {
			t.Fatalf("%s: %+v", c.name, got.Ports)
		}
		for _, p := range got.Ports {
			if want := c.known[p.Name]; p.Known != want {
				t.Errorf("%s: %s known %v, want %v", c.name, p.Name, p.Known, want)
			}
		}
	}
}

// fullInventory is what Windows' records say when every one of them was
// read and bt holds the ports of its Bluetooth serial service; nil when
// Windows cannot be asked.
func fullInventory(bt map[string]btPort) btInventory {
	if bt == nil {
		return btInventory{}
	}
	return btInventory{ports: bt, known: true, complete: true}
}

// newAppWithKnownPorts is an app whose data folder holds the settings
// given, on a machine that lists names and whose Bluetooth ports are bt
// (nil when Windows cannot be asked).
func newAppWithKnownPorts(t *testing.T, settings string, names []string, bt map[string]btPort) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg.DataDir, liveSettingsFile), []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg.ListPorts = func() []string { return names }
		cfg.btInventory = func() btInventory { return fullInventory(bt) }
	})
}

// A tuner whose outgoing port Windows has given another number is found by
// the address of the device behind it, and the page is told so.
func TestARenumberedTunerIsFoundByItsDevice(t *testing.T) {
	a := newAppWithKnownPorts(t, `{"lastPort": "COM5", "lastDevice": "00:11:22:33:aa:bb"}`, []string{"COM3", "COM8"},
		map[string]btPort{"COM3": {}, "COM8": {Outgoing: true, Address: "00:11:22:33:AA:BB"}})
	var got markedPortsReply
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "COM8" || !strings.Contains(got.LastNote, "COM5") || !strings.Contains(got.LastNote, "COM8 is chosen") {
		t.Fatalf("last %q (%q), want COM8 with a note", got.Last, got.LastNote)
	}
	if len(got.Ports) != 3 || got.Ports[0].Bluetooth != "incoming" || got.Ports[1].Bluetooth != "outgoing" || got.Ports[1].Device != "00:11:22:33:AA:BB" {
		t.Errorf("ports: %+v", got.Ports)
	}
	// The same port under the same number: no note.
	b := newAppWithKnownPorts(t, `{"lastPort": "COM8", "lastDevice": "00:11:22:33:AA:BB"}`, []string{"COM8"},
		map[string]btPort{"COM8": {Outgoing: true, Address: "00:11:22:33:AA:BB"}})
	got = markedPortsReply{}
	b.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "COM8" || got.LastNote != "" {
		t.Errorf("unchanged port: %q (%q)", got.Last, got.LastNote)
	}
}

// The number the tuner last answered on is not chosen when it now belongs
// to another device, to the incoming port, to a USB port or to a port of
// no Bluetooth device, nor is any port when the device has no outgoing
// port listed. Nor is any where Windows cannot be asked which device each
// port belongs to: which device has the number cannot be checked then
// (Codex's review of line 23ay).
func TestANumberNowOfAnotherDeviceIsNotChosen(t *testing.T) {
	const kept = `{"lastPort": "COM5", "lastDevice": "00:11:22:33:AA:BB"}`
	for _, c := range []struct {
		name     string
		bt       map[string]btPort
		last     string
		noteHas  string
		usbOnCOM bool
	}{
		{"another device", map[string]btPort{"COM5": {Outgoing: true, Address: "66:77:88:99:00:11"}}, "", "belongs to another device", false},
		{"incoming port", map[string]btPort{"COM5": {}}, "", "incoming Bluetooth port", false},
		{"device gone", map[string]btPort{"COM9": {Outgoing: true, Address: "66:77:88:99:00:11"}}, "", "no outgoing port of that device", false},
		{"a port of no Bluetooth device", map[string]btPort{}, "", "belongs to another device", false},
		{"Windows cannot be asked", nil, "", "Windows could not be asked now which device each port belongs to, so whether COM5 is still that device's cannot be checked, and no port is chosen.", false},
	} {
		names := []string{"COM5"}
		if c.name == "device gone" {
			names = []string{"COM9"}
		}
		a := newAppWithKnownPorts(t, kept, names, c.bt)
		var got markedPortsReply
		a.must("GET", "/api/live/ports", nil, &got)
		if got.Last != c.last || (c.noteHas == "") != (got.LastNote == "") || !strings.Contains(got.LastNote, c.noteHas) {
			t.Errorf("%s: last %q (%q), want %q with a note holding %q", c.name, got.Last, got.LastNote, c.last, c.noteHas)
		}
	}
	// A USB port that now has the number.
	mem := liveSettings{LastPort: "COM5", LastDevice: "00:11:22:33:AA:BB"}
	ports := availablePorts([]*enumerator.PortDetails{{Name: "COM5", IsUSB: true, VID: "0403", PID: "6001"}}, nil, map[string]btPort{})
	if last, note := rememberedPort(portChoice{port: mem.LastPort, device: mem.LastDevice}, ports, fullInventory(map[string]btPort{})); last != "" || !strings.Contains(note, "another device") {
		t.Errorf("USB port on the old number: %q (%q)", last, note)
	}
	// A kept address that is not one is not used.
	a := newAppWithKnownPorts(t, `{"lastPort": "COM5", "lastDevice": "not an address"}`, []string{"COM5"},
		map[string]btPort{"COM5": {Outgoing: true, Address: "66:77:88:99:00:11"}})
	var got markedPortsReply
	a.must("GET", "/api/live/ports", nil, &got)
	if got.Last != "COM5" || got.LastNote != "" {
		t.Errorf("unreadable address: %q (%q)", got.Last, got.LastNote)
	}
}

func readLastPort(t *testing.T, a *app) (port, device string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(a.sv.cfg.DataDir, liveSettingsFile))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		LastPort   string `json:"lastPort"`
		LastDevice string `json:"lastDevice"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.LastPort, s.LastDevice
}

// A Connect that reaches the ECU through an outgoing Bluetooth port keeps
// the address of the device with the port. A port of no known device keeps
// none; where Windows cannot be asked, the address kept for the same port
// stays.
func TestConnectKeepsTheDeviceBehindThePort(t *testing.T) {
	book := &portBook{}
	var bt map[string]btPort
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.ListPorts = func() []string { return []string{"COM7", "COM9"} }
		cfg.btInventory = func() btInventory { return fullInventory(bt) }
	})
	bt = map[string]btPort{"COM7": {Outgoing: true, Address: "00:11:22:33:AA:BB"}}
	connectFor(t, a, map[string]any{"port": "COM7"})
	a.must("POST", "/api/live/disconnect", nil, nil)
	if port, device := readLastPort(t, a); port != "COM7" || device != "00:11:22:33:AA:BB" {
		t.Fatalf("kept %q, %q", port, device)
	}
	bt = nil
	connectFor(t, a, map[string]any{"port": "COM7"})
	a.must("POST", "/api/live/disconnect", nil, nil)
	if port, device := readLastPort(t, a); port != "COM7" || device != "00:11:22:33:AA:BB" {
		t.Fatalf("Windows could not be asked: kept %q, %q", port, device)
	}
	bt = map[string]btPort{"COM7": {Outgoing: true, Address: "00:11:22:33:AA:BB"}}
	connectFor(t, a, map[string]any{"port": "COM9"})
	a.must("POST", "/api/live/disconnect", nil, nil)
	if port, device := readLastPort(t, a); port != "COM9" || device != "" {
		t.Fatalf("a port of no known device: kept %q, %q", port, device)
	}
}

// codedOpenError is an open error with go.bug.st/serial's code, as its
// Windows code gives for "file not found".
type codedOpenError struct{ code serial.PortErrorCode }

func (e codedOpenError) Error() string              { return "Serial port not found" }
func (e codedOpenError) Code() serial.PortErrorCode { return e.code }

// Connect says what kept a port from opening: busy (another program
// probably has it), not there, or, for an outgoing Bluetooth port, a
// device that has to be reached first.
func TestConnectSaysWhyAPortDidNotOpen(t *testing.T) {
	book := &portBook{fail: map[string]error{
		"COM3": &serial.PortError{}, // PortBusy, the code of the zero value
		"COM4": codedOpenError{serial.PortNotFound},
		"COM6": errors.New("The semaphore timeout period has expired."),
		"COM9": errors.New("made-up fault"),
	}}
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = book.open
		cfg.ListPorts = func() []string { return []string{"COM3", "COM4", "COM6", "COM9"} }
		cfg.btInventory = func() btInventory {
			// Windows' records may spell the name in any case.
			return fullInventory(map[string]btPort{"com6": {Outgoing: true, Address: "00:11:22:33:AA:BB"}})
		}
	})
	for port, want := range map[string][]string{
		"COM3": {"COM3 is busy (Serial port busy): another program probably has it open", "Close projectLAMBDA"},
		"COM4": {"COM4 is not there (Serial port not found)", "Look again", `"Find the tuner", which asks every port listed that the wideband controller does not hold.`},
		"COM6": {"COM6 could not be opened: The semaphore timeout period has expired.", "by connecting to the device", "near the car"},
		"COM9": {"COM9 could not be opened: made-up fault.", "powered and paired"},
	} {
		a.must("POST", "/api/live/connect", map[string]any{"port": port}, nil)
		st := waitLink(t, a, port+" fails", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
		for _, w := range want {
			if !strings.Contains(st.Error, w) {
				t.Errorf("%s: %q does not hold %q", port, st.Error, w)
			}
		}
		if port != "COM6" && strings.Contains(st.Error, "Bluetooth") {
			t.Errorf("%s: a port of no known Bluetooth device: %q", port, st.Error)
		}
	}
	// "Find the tuner" tells them apart too.
	var got findReply
	a.must("POST", "/api/live/find", nil, &got)
	notes := map[string]string{}
	for _, r := range got.Results {
		notes[r.Port] = r.Note
	}
	if !strings.Contains(notes["COM3"], "another program has it open") || !strings.Contains(notes["COM4"], "it is not there") {
		t.Errorf("search notes: %q", notes)
	}
}

// Connect and "Find the tuner" say of a port that opens but on which
// nothing answers that it is Windows' incoming Bluetooth port, when Windows
// lists it so.
func TestTheIncomingBluetoothPortIsNamedWhenNothingAnswers(t *testing.T) {
	ports := newFindPorts("COM4")
	defer close(ports.slow)
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		cfg.ListPorts = func() []string { return []string{"COM3", "COM4"} }
		cfg.ProbeWait = 3500 * time.Millisecond
		cfg.btInventory = func() btInventory {
			return fullInventory(map[string]btPort{"COM3": {}, "COM4": {Outgoing: true, Address: "00:11:22:33:AA:BB"}})
		}
	})
	var got findReply
	a.must("POST", "/api/live/find", nil, &got)
	if got.Found != "COM4" || len(got.Results) != 2 || !strings.Contains(got.Results[0].Note, "incoming port of its Bluetooth serial service") {
		t.Fatalf("search: %+v", got)
	}
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM3"}, nil)
	st := waitLink(t, a, "COM3 stays silent", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	if !strings.Contains(st.Error, "Windows lists COM3 as the incoming port") || !strings.Contains(st.Error, "outgoing port") {
		t.Errorf("connect on the incoming port: %q", st.Error)
	}
}
