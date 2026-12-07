package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

type profileStatus struct {
	State       string `json:"state"`
	Polls       int    `json:"polls"`
	ProfileNote string `json:"profileNote"`
	Params      []struct {
		ID string `json:"id"`
	} `json:"params"`
}

func (s profileStatus) ids() string {
	out := make([]string, len(s.Params))
	for i, p := range s.Params {
		out[i] = p.ID
	}
	return strings.Join(out, ",")
}

// connectFor connects with the request given and waits for readings.
func connectFor(t *testing.T, a *app, req map[string]any) profileStatus {
	t.Helper()
	a.must("POST", "/api/live/connect", req, nil)
	var st profileStatus
	if !within(10*time.Second, func() bool {
		st = profileStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "on" && st.Polls >= 1
	}) {
		t.Fatalf("connect %v: %+v", req, st)
	}
	return st
}

func coreIDs() string {
	var out []string
	for _, p := range ssm.Params {
		if p.Core {
			out = append(out, p.ID)
		}
	}
	return strings.Join(out, ",")
}

// The values chosen for an ECU are read again the next time it is
// connected, also after the program was closed, until "Back to the
// standard set" forgets them. projectLAMBDA keeps logging profiles per ECU
// id in the same spirit.
func TestTheValuesChosenForAnECUAreReadAgain(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	chosen := connectFor(t, a, map[string]any{"port": "COM7", "params": []string{"batt", "rpm", "boost"}})
	if chosen.ids() != "rpm,boost,batt" || chosen.ProfileNote != "" {
		t.Fatalf("values asked for: %q (%q)", chosen.ids(), chosen.ProfileNote)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)

	again := connectFor(t, a, map[string]any{"port": "COM7"})
	if again.ids() != chosen.ids() || !strings.Contains(again.ProfileNote, "chosen for this ECU last time") {
		t.Fatalf("the next connect read %q (%q), want %q", again.ids(), again.ProfileNote, chosen.ids())
	}
	var pr portsReply
	a.must("GET", "/api/live/ports", nil, &pr)
	if pr.Last != "COM7" {
		t.Errorf("last port %q", pr.Last)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)

	// Kept in the data folder, for the next run of the program.
	sv2, err := New(a.sv.cfg)
	if err != nil {
		t.Fatal(err)
	}
	mem, note := sv2.liveMemory()
	sv2.Close()
	if note != "" || mem.LastPort != "COM7" || strings.Join(mem.Profiles["1604680405"], ",") != chosen.ids() {
		t.Fatalf("after a restart: %+v (%q)", mem, note)
	}

	std := connectFor(t, a, map[string]any{"port": "COM7", "standard": true})
	if std.ids() != coreIDs() || std.ProfileNote != "" {
		t.Errorf("the standard set: %q (%q), want %q", std.ids(), std.ProfileNote, coreIDs())
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	if mem, _ := a.sv.liveMemory(); len(mem.Profiles) != 0 {
		t.Errorf("the choice was not forgotten: %+v", mem.Profiles)
	}
	plain := connectFor(t, a, map[string]any{"port": "COM7"})
	if plain.ids() != coreIDs() || plain.ProfileNote != "" {
		t.Errorf("after forgetting: %q (%q)", plain.ids(), plain.ProfileNote)
	}
}

// Another ECU (another firmware id) does not get the choice made for this
// one.
func TestTheChoiceIsKeptPerECU(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	connectFor(t, a, map[string]any{"port": "COM7", "params": []string{"rpm", "batt"}})
	a.must("POST", "/api/live/disconnect", nil, nil)
	ports.romID.Store([5]byte{0x16, 0x04, 0x68, 0x04, 0x99})
	other := connectFor(t, a, map[string]any{"port": "COM7"})
	if other.ids() != coreIDs() || other.ProfileNote != "" {
		t.Errorf("another ECU read %q (%q), want the standard set", other.ids(), other.ProfileNote)
	}
}

// The simulated car is made up: neither its port nor a choice made on it is
// remembered.
func TestTheSimulatedCarIsNotRemembered(t *testing.T) {
	a := newApp(t)
	connectFor(t, a, map[string]any{"port": SimPort, "params": []string{"rpm", "batt"}})
	a.must("POST", "/api/live/disconnect", nil, nil)
	mem, _ := a.sv.liveMemory()
	if mem.LastPort != "" || len(mem.Profiles) != 0 {
		t.Errorf("remembered from the simulated car: %+v", mem)
	}
	if _, err := os.Stat(filepath.Join(a.sv.cfg.DataDir, liveSettingsFile)); err == nil {
		t.Errorf("%s was written for the simulated car", liveSettingsFile)
	}
}

// A settings file that cannot be read is said so; the link works, and the
// file is written anew once something is remembered.
func TestUnreadableLiveSettingsAreSaid(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = ports.open
		os.MkdirAll(cfg.DataDir, 0o755)
		os.WriteFile(filepath.Join(cfg.DataDir, liveSettingsFile), []byte("{not what this program writes"), 0o644)
	})
	var pr portsReply
	a.must("GET", "/api/live/ports", nil, &pr)
	if !strings.Contains(pr.Note, "could not be read") {
		t.Errorf("note: %q", pr.Note)
	}
	connectFor(t, a, map[string]any{"port": "COM7"})
	a.must("GET", "/api/live/ports", nil, &pr)
	if pr.Note != "" || pr.Last != "COM7" {
		t.Errorf("after a connect: last %q, note %q", pr.Last, pr.Note)
	}
	data, err := os.ReadFile(filepath.Join(a.sv.cfg.DataDir, liveSettingsFile))
	var disk liveSettings
	if err != nil || json.Unmarshal(data, &disk) != nil || disk.LastPort != "COM7" {
		t.Errorf("the file written anew: %q (%v)", data, err)
	}
}

// noisyPort is the tuner on a noisy K-line, as in the owner's projectLAMBDA
// logs, where a stretch of a few minutes held hundreds of "invalid
// checksum" and thousands of "invalid header" lines: some answers arrive
// with a wrong checksum, and stray bytes come before others.
type noisyPort struct {
	*ssm.SimECU
	n       int
	pending []byte
}

func (p *noisyPort) Write(b []byte) (int, error) {
	p.n++
	if p.n%3 == 0 {
		p.Garble = 1
	}
	if p.n%4 == 0 {
		p.pending = append(p.pending, 0x00, 0x13, 0x7F, 0x10)
	}
	return p.SimECU.Write(b)
}

func (p *noisyPort) Read(b []byte) (int, error) {
	if len(p.pending) > 0 && len(b) > 0 {
		n := copy(b, p.pending)
		p.pending = p.pending[n:]
		return n, nil
	}
	return p.SimECU.Read(b)
}

// A noisy link is not a lost link: readings that arrive damaged are thrown
// away and asked for again, the link stays up, and no damaged value reaches
// the readings or a recording.
func TestANoisyLinkKeepsReadingAndKeepsOnlyGoodValues(t *testing.T) {
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) {
			p := &noisyPort{SimECU: ssm.NewSimECU()}
			p.Echo = true
			p.Mem[0x0E], p.Mem[0x0F] = 0x1F, 0x40 // 8000 / 4 = 2000 rpm
			p.Mem[0x08] = 130                     // 90 °C
			return p, nil
		}
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	events := followStream(t, a)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	began := time.Now()
	waitForPolls(t, a, 40)
	// A damaged answer is asked for again at once. Waiting out the time
	// an answer is given (1.2 s) after each one made 40 readings take
	// about 20 s here.
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("40 readings on the noisy link took %s", took.Round(time.Millisecond))
	}
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	var st struct {
		State  string `json:"state"`
		Errors int    `json:"errors"`
	}
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "on" {
		t.Errorf("state %q on a noisy link", st.State)
	}
	if s, bad := statusEvent(events, 200*time.Millisecond, func(s streamStatus) bool {
		return s.State == "silent" || s.State == "reconnecting" || s.State == "off" && s.Error != ""
	}); bad {
		t.Errorf("the link left the state \"on\" on a noisy link: %+v", s)
	}
	data, err := os.ReadFile(stopped.Saved)
	if err != nil {
		t.Fatal(err)
	}
	lg, err := logdata.ParseCSV("noisy.csv", data, logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	rpm, ect := lg.Get(logdata.RPM), lg.Get(logdata.ECT)
	if len(rpm) < 40 {
		t.Fatalf("%d readings recorded", len(rpm))
	}
	for i := range rpm {
		if rpm[i] != 2000 || ect[i] != 90 {
			t.Fatalf("reading %d: %v rpm, %v °C; a damaged answer was taken", i, rpm[i], ect[i])
		}
	}
	for i := 1; i < lg.Len(); i++ {
		if lg.Gap[i] {
			t.Errorf("a gap at row %d of a link that was never lost", i)
		}
	}
}
