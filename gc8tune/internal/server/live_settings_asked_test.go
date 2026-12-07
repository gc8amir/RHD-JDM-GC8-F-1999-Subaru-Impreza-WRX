package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/ssm"
)

// Tests for what is remembered for an ECU: the values that were asked for,
// not the ones a connection could deliver. Remembered as delivered, a value
// the ECU did not offer once was never read again without being ticked
// again, also when a later connection offered it.

// ecuBench is the program with a port behind which a different ECU can
// stand at each connect.
type ecuBench struct {
	t    *testing.T
	a    *app
	next chan *ssm.SimECU
}

func newECUBench(t *testing.T, before func(cfg *Config)) *ecuBench {
	t.Helper()
	b := &ecuBench{t: t, next: make(chan *ssm.SimECU, 1)}
	b.a = newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) { return <-b.next, nil }
		if before != nil {
			before(cfg)
		}
	})
	return b
}

// connect opens a link to the ECU given, waits for readings and returns the
// status of the link.
func (b *ecuBench) connect(ecu *ssm.SimECU, req map[string]any) liveStatus {
	b.t.Helper()
	b.next <- ecu
	connectFor(b.t, b.a, req)
	var st liveStatus
	b.a.must("GET", "/api/live/status", nil, &st)
	return st
}

func (b *ecuBench) disconnect() {
	b.t.Helper()
	b.a.must("POST", "/api/live/disconnect", nil, nil)
}

// remembered is what is kept for the ECU with this firmware id.
func (b *ecuBench) remembered(rom string) string {
	mem, _ := b.a.sv.liveMemory()
	return strings.Join(mem.Profiles[rom], ",")
}

// onlyEngineSpeed is an ECU that reports engine speed as the one value it
// supports.
func onlyEngineSpeed() *ssm.SimECU {
	ecu := ssm.NewSimECU()
	ecu.Caps = []byte{1}
	return ecu
}

func readIDs(st liveStatus) string {
	out := make([]string, len(st.Params))
	for i, p := range st.Params {
		out[i] = p.ID
	}
	return strings.Join(out, ",")
}

func offers(st liveStatus, id string) bool {
	for _, p := range st.Available {
		if p.ID == id {
			return true
		}
	}
	return false
}

// The firmware id every simulated ECU of these tests reports.
const benchROM = "1604680405"

// Engine speed and MAF sensor voltage are asked for on a connection that
// offers engine speed only. Both are remembered. The next connect to an ECU
// that still does not offer the voltage reads engine speed and names the
// voltage as left out; the connect after that, to an ECU that offers it,
// reads both.
func TestAValueAskedForIsReadOnceTheECUOffersIt(t *testing.T) {
	b := newECUBench(t, nil)
	asked := map[string]any{"port": "COM7", "params": []string{"rpm", "maf_v"}}

	first := b.connect(onlyEngineSpeed(), asked)
	wantOmitted := omittedLiveParam{ID: "maf_v", Name: "MAF sensor voltage", Reason: "The ECU did not advertise this channel when this link started."}
	if readIDs(first) != "rpm" || len(first.Omitted) != 1 || first.Omitted[0] != wantOmitted || offers(first, "maf_v") || first.ROMID != benchROM {
		t.Fatalf("the test needs a first connection that reads engine speed only and says why: %+v", first)
	}
	if got := b.remembered(benchROM); got != "rpm,maf_v" {
		t.Errorf("remembered for this ECU: %q; asked for were engine speed and MAF sensor voltage", got)
	}
	b.disconnect()

	// The same ECU again, without saying what to read.
	second := b.connect(onlyEngineSpeed(), map[string]any{"port": "COM7"})
	if readIDs(second) != "rpm" || len(second.Omitted) != 0 {
		t.Errorf("the next connect to an ECU that offers engine speed only reads %q, omitted %+v", readIDs(second), second.Omitted)
	}
	for _, part := range []string{"chosen for this ECU last time", "1 of them was not offered when this link started and is left out: MAF sensor voltage"} {
		if !strings.Contains(second.ProfileNote, part) {
			t.Errorf("the note does not say %q: %q", part, second.ProfileNote)
		}
	}
	if got := b.remembered(benchROM); got != "rpm,maf_v" {
		t.Errorf("after a connect that could not read the voltage, remembered: %q", got)
	}
	b.disconnect()

	// An ECU with the same firmware id that offers the voltage.
	third := b.connect(ssm.NewSimECU(), map[string]any{"port": "COM7"})
	if third.ROMID != benchROM || !offers(third, "maf_v") {
		t.Fatalf("the test needs a third connection to the same firmware id that offers the voltage: %+v", third)
	}
	if readIDs(third) != "rpm,maf_v" || len(third.Omitted) != 0 {
		t.Errorf("the connect to an ECU that offers the voltage reads %q, omitted %+v; want engine speed and the voltage", readIDs(third), third.Omitted)
	}
	if want := "Reading the values chosen for this ECU last time. \"Back to the standard set\" forgets that choice."; third.ProfileNote != want {
		t.Errorf("note %q, want %q", third.ProfileNote, want)
	}
	b.disconnect()

	// Asked for by name on such an ECU, both are read, as before.
	if control := b.connect(ssm.NewSimECU(), asked); readIDs(control) != "rpm,maf_v" || len(control.Omitted) != 0 || control.ProfileNote != "" {
		t.Errorf("asked for on an ECU that offers both: reads %q, omitted %+v, note %q", readIDs(control), control.Omitted, control.ProfileNote)
	}
	b.disconnect()

	// Kept in the data folder, for the next run of the program.
	sv2, err := New(b.a.sv.cfg)
	if err != nil {
		t.Fatal(err)
	}
	mem, note := sv2.liveMemory()
	sv2.Close()
	if note != "" || strings.Join(mem.Profiles[benchROM], ",") != "rpm,maf_v" {
		t.Errorf("after a restart: %+v (%q)", mem, note)
	}
}

// What is remembered: each value asked for that this program knows, once,
// in the order the program reads them, whether or not the connection could
// read it. An id the program does not know is not remembered. A request of
// which nothing can be read brings up no link and changes nothing, and
// neither does a connect that reads what is remembered.
func TestWhatIsRememberedForAnECUIsWhatWasAskedFor(t *testing.T) {
	b := newECUBench(t, nil)
	iam, ok := ssm.ParamByID("iam")
	if !ok || iam.CapByte != 0 {
		t.Fatal("the test needs the advance multiplier as a value without a capability flag")
	}

	// Twice the same, a value the ECU does not report, an unconfirmed one
	// while those are switched off, an id from somewhere else, and none.
	st := b.connect(onlyEngineSpeed(), map[string]any{"port": "COM7", "params": []string{"batt", "rpm", "maf_v", "iam", "future_sensor", "maf_v", "rpm", ""}})
	if readIDs(st) != "rpm" || len(st.Omitted) != 5 {
		t.Fatalf("the test needs a connection that reads engine speed only: reads %q, omitted %+v", readIDs(st), st.Omitted)
	}
	const asked = "rpm,maf_v,batt,iam"
	if got := b.remembered(benchROM); got != asked {
		t.Errorf("remembered: %q, want %q", got, asked)
	}
	b.disconnect()

	// Nothing of this request can be read: no link, and what was
	// remembered stays.
	b.next <- onlyEngineSpeed()
	b.a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"maf_v", "future_sensor"}}, nil)
	failed := waitLink(t, b.a, "a request of which nothing can be read", func(st linkStatus) bool { return st.State == "off" && st.Error != "" })
	if !strings.Contains(failed.Error, "none of the requested channels can be read") {
		t.Errorf("the link ended with %q", failed.Error)
	}
	if got := b.remembered(benchROM); got != asked {
		t.Errorf("after a request of which nothing could be read, remembered: %q, want %q", got, asked)
	}

	// A connect that reads what is remembered leaves it as it is, and names
	// what it leaves out.
	st = b.connect(onlyEngineSpeed(), map[string]any{"port": "COM7"})
	left := "3 of them were not offered when this link started and are left out: MAF sensor voltage, Battery voltage, " + iam.Name
	if readIDs(st) != "rpm" || !strings.Contains(st.ProfileNote, left) {
		t.Errorf("reads %q, note %q; want engine speed and a note that says %q", readIDs(st), st.ProfileNote, left)
	}
	if got := b.remembered(benchROM); got != asked {
		t.Errorf("after a connect that read what was remembered: %q, want %q", got, asked)
	}
	b.disconnect()

	// An ECU that reports them all, with unconfirmed values switched on:
	// everything that was asked for is read, in the order of an explicit
	// request.
	st = b.connect(ssm.NewSimECU(), map[string]any{"port": "COM7", "unverified": true})
	if readIDs(st) != asked || strings.Contains(st.ProfileNote, "left out") {
		t.Errorf("reads %q, note %q; want %q and nothing left out", readIDs(st), st.ProfileNote, asked)
	}
	b.disconnect()
	explicit := b.connect(ssm.NewSimECU(), map[string]any{"port": "COM7", "unverified": true, "params": []string{"iam", "batt", "maf_v", "rpm"}})
	if readIDs(explicit) != readIDs(st) {
		t.Errorf("asked for by id the same values are read as %q, remembered as %q", readIDs(explicit), readIDs(st))
	}
}

// A settings file written by the program before what was asked for was
// kept apart from what was delivered: it holds the port and, for each
// firmware id, a list of ids. It is read as it always was, and the file
// keeps that layout.
func TestLiveSettingsWrittenBeforeAreStillRead(t *testing.T) {
	const before = `{
  "lastPort": "COM7",
  "profiles": {
    "1604680405": [
      "rpm",
      "boost",
      "batt"
    ]
  }
}
`
	var path string
	b := newECUBench(t, func(cfg *Config) {
		path = filepath.Join(cfg.DataDir, liveSettingsFile)
		if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	var pr portsReply
	b.a.must("GET", "/api/live/ports", nil, &pr)
	if pr.Last != "COM7" || pr.Note != "" {
		t.Errorf("last port %q, note %q", pr.Last, pr.Note)
	}
	st := b.connect(ssm.NewSimECU(), map[string]any{"port": "COM7"})
	if readIDs(st) != "rpm,boost,batt" || !strings.Contains(st.ProfileNote, "chosen for this ECU last time") || strings.Contains(st.ProfileNote, "left out") {
		t.Errorf("reads %q, note %q; want the values of the file", readIDs(st), st.ProfileNote)
	}
	b.disconnect()
	if data, err := os.ReadFile(path); err != nil || string(data) != before {
		t.Errorf("the file after a connect that read it: %q (%v)", data, err)
	}

	// What the program writes now, after a request of which one value
	// could not be read: the same layout, with that value in the list.
	b.connect(onlyEngineSpeed(), map[string]any{"port": "COM7", "params": []string{"rpm", "maf_v"}})
	b.disconnect()
	const after = `{
  "lastPort": "COM7",
  "profiles": {
    "1604680405": [
      "rpm",
      "maf_v"
    ]
  }
}
`
	if data, err := os.ReadFile(path); err != nil || string(data) != after {
		t.Errorf("the file after a new request:\n%s(%v)\nwant:\n%s", data, err, after)
	}
}
