package server

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gc8tune/internal/sim"
)

const cruiseCSV = "Time (s),Engine Speed (rpm),Fuel Trim - Short Term (%)\n0,2000,1\n1,2200,2\n2,2400,1\n"

func cruiseInstallRequest(tune []byte, previous int) map[string]any {
	return map[string]any{"tuneSHA": sha(tune), "previousAssignment": previous, "hardware": "Stock oxygen sensor", "fuel": "Owner fuel sample A", "confirmed": true}
}

func cruisePairRequest(s cruiseStatus, log cruiseOpenLog, drive string) map[string]any {
	return map[string]any{"assignmentId": s.Active.ID, "tuneSHA": s.LoadedTuneSHA, "logId": log.ID, "logSHA": log.SHA, "driveId": drive, "confirmed": true}
}

func TestCruiseAssignmentRestartAndRevision(t *testing.T) {
	a := newApp(t)
	var s cruiseStatus
	a.must("GET", "/api/cruise/status", nil, &s)
	if s.Status != "open_tune" || s.Active != nil || s.LoadEscalationAllowed {
		t.Fatalf("initial status %+v", s)
	}
	tuneA := plainTune()
	a.must("POST", "/api/tune?slot=current", tuneA, nil)
	a.must("POST", "/api/logs", []byte(cruiseCSV), nil)
	a.must("GET", "/api/cruise/status", nil, &s)
	if s.Status != "attest_install" || len(s.Logs) != 1 || s.Logs[0].SHA != sha([]byte(cruiseCSV)) {
		t.Fatalf("upload implicitly paired or hash wrong: %+v", s)
	}
	record := cruiseInstallRequest(tuneA, 0)
	a.must("POST", "/api/cruise/install", record, &s)
	if s.Status != "pair_drive" || s.Active.ID != 1 || s.BaselineSHA != sha(tuneA) || s.Active.AttestedAt.IsZero() || len(s.Active.Drives) != 0 {
		t.Fatalf("installed %+v", s)
	}
	timeA := s.Active.AttestedAt
	a.must("POST", "/api/cruise/install", record, &s)
	if s.Active.AttestedAt != timeA {
		t.Fatal("retry created another assignment")
	}
	req := cruisePairRequest(s, s.Logs[0], "drive A")
	a.must("POST", "/api/cruise/pair", req, &s)
	first := s.Active.Drives[0]
	if s.Status != "review_cruise" || s.LoadEscalationAllowed || first.LogSHA != sha([]byte(cruiseCSV)) || first.PairedAt.IsZero() {
		t.Fatalf("paired %+v", s)
	}
	a.must("POST", "/api/cruise/pair", req, &s)
	if len(s.Active.Drives) != 1 || s.Active.Drives[0] != first {
		t.Fatal("the replayed request changed the evidence")
	}

	// A separate server starts with an empty workspace and the existing data folder.
	b := newAppWith(t, func(c *Config) { c.DataDir = a.sv.cfg.DataDir })
	b.must("GET", "/api/cruise/status", nil, &s)
	if s.Status != "open_tune" || s.Active.Drives[0] != first || len(s.Logs) != 0 {
		t.Fatalf("reopened %+v", s)
	}
	if c, _ := b.errorOf("POST", "/api/cruise/pair", req); c != 409 {
		t.Fatalf("missing open tune accepted (%d)", c)
	}
	b.must("POST", "/api/tune?slot=current", tuneA, nil)
	b.must("POST", "/api/logs", []byte(cruiseCSV), nil)
	b.must("GET", "/api/cruise/status", nil, &s)
	b.must("POST", "/api/cruise/pair", cruisePairRequest(s, s.Logs[0], "Drive  A"), &s)
	if len(s.Active.Drives) != 1 || s.Active.Drives[0] != first {
		t.Fatal("restart recounted the drive")
	}
	newDrive := cruisePairRequest(s, s.Logs[0], "Different drive")
	if c, _ := b.errorOf("POST", "/api/cruise/pair", newDrive); c != 409 {
		t.Fatalf("renamed original counted (%d)", c)
	}
	b.must("POST", "/api/logs", []byte(strings.Replace(cruiseCSV, "2400", "2425", 1)), nil)
	b.must("GET", "/api/cruise/status", nil, &s)
	overlap := cruisePairRequest(s, s.Logs[1], "drive A")
	if c, _ := b.errorOf("POST", "/api/cruise/pair", overlap); c != 409 {
		t.Fatalf("separate capture of same drive counted (%d)", c)
	}

	tuneB := bytes.Replace(tuneA, []byte("test tune"), []byte("changed tune"), 1)
	b.must("POST", "/api/tune?slot=current", tuneB, nil)
	if c, _ := b.errorOf("POST", "/api/cruise/pair", req); c != 409 {
		t.Fatalf("previous tune accepted (%d)", c)
	}
	b.must("GET", "/api/cruise/status", nil, &s)
	if s.Status != "attest_install" || s.Active.ID != 1 {
		t.Fatalf("loading a different file changed installation: %+v", s)
	}
	if c, _ := b.errorOf("POST", "/api/cruise/install", cruiseInstallRequest(tuneB, 0)); c != 409 {
		t.Fatalf("stale previous assignment accepted (%d)", c)
	}
	b.must("POST", "/api/cruise/install", cruiseInstallRequest(tuneB, 1), &s)
	if s.Active.ID != 2 || s.Status != "pair_drive" || len(s.Active.Drives) != 0 || s.BaselineSHA != sha(tuneA) || s.LoadEscalationAllowed {
		t.Fatalf("advanced %+v", s)
	}
	if c, _ := b.errorOf("POST", "/api/cruise/pair", cruisePairRequest(s, s.Logs[0], "different drive")); c != 409 {
		t.Fatalf("old log paired to new tune (%d)", c)
	}
	b.must("POST", "/api/cruise/pair", cruisePairRequest(s, s.Logs[1], "second trip"), &s)
	if len(s.Active.Drives) != 1 || s.Active.Drives[0].DriveID != "second trip" {
		t.Fatal("new drive failed")
	}
	// Reinstalling the same bytes and configuration starts another physical
	// installation. Retrying the original POST does not start a fourth one.
	reinstall := cruiseInstallRequest(tuneB, 2)
	b.must("POST", "/api/cruise/install", reinstall, &s)
	b.must("POST", "/api/cruise/install", reinstall, &s)
	if s.Active.ID != 3 || len(s.Active.Drives) != 0 || s.Status != "pair_drive" {
		t.Fatalf("reinstall reused old drive evidence: %+v", s)
	}

}

func TestCruiseRejectUnqualifiedAndCorruptState(t *testing.T) {
	a := newApp(t)
	tune := plainTune()
	var s cruiseStatus
	a.must("POST", "/api/tune?slot=current", sim.Tune(sim.TuneOptions{}), nil)
	a.must("GET", "/api/cruise/status", nil, &s)
	if s.Status != "unsupported_tune" {
		t.Fatal(s.Status)
	}
	if c, _ := a.errorOf("POST", "/api/cruise/install", cruiseInstallRequest(sim.Tune(sim.TuneOptions{}), 0)); c != 422 {
		t.Fatalf("demo accepted (%d)", c)
	}
	a.must("POST", "/api/tune?slot=current", tune, nil)
	for _, field := range []string{"fuel", "hardware", "previousAssignment", "confirmed", "tuneSHA"} {
		req := cruiseInstallRequest(tune, 0)
		delete(req, field)
		if code, _ := a.errorOf("POST", "/api/cruise/install", req); code < 400 {
			t.Fatalf("accepted install without %s", field)
		}
	}
	a.must("POST", "/api/cruise/install", cruiseInstallRequest(tune, 0), &s)
	a.must("POST", "/api/logs", []byte(cruiseCSV), nil)
	a.must("GET", "/api/cruise/status", nil, &s)
	for _, field := range []string{"driveId", "logId", "logSHA", "assignmentId", "confirmed", "tuneSHA"} {
		req := cruisePairRequest(s, s.Logs[0], "drive")
		delete(req, field)
		if code, _ := a.errorOf("POST", "/api/cruise/pair", req); code < 400 {
			t.Fatalf("accepted pair without %s", field)
		}
	}
	wrong := cruisePairRequest(s, s.Logs[0], "drive")
	wrong["logSHA"] = sha([]byte("stale capture"))
	if code, _ := a.errorOf("POST", "/api/cruise/pair", wrong); code != 409 {
		t.Fatalf("stale log hash accepted (%d)", code)
	}
	snapshot := filepath.Join(a.sv.cruiseDir(), "000000000001", "installed.tune")
	raw, err := os.ReadFile(snapshot)
	if err != nil || !bytes.Equal(raw, tune) {
		t.Fatal("exact baseline snapshot missing", err)
	}
	if err = os.WriteFile(snapshot, []byte("damaged snapshot"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _ := a.errorOf("GET", "/api/cruise/status", nil); code != 500 {
		t.Fatalf("corrupt baseline trusted (%d)", code)
	}
	if code, _ := a.errorOf("POST", "/api/cruise/pair", cruisePairRequest(s, s.Logs[0], "drive")); code != 500 {
		t.Fatalf("pair with corrupt baseline (%d)", code)
	}
}

func TestCruiseAssignmentConcurrentInstall(t *testing.T) {
	a := newApp(t)
	b := newAppWith(t, func(c *Config) { c.DataDir = a.sv.cfg.DataDir })
	tune := plainTune()
	for _, app := range []*app{a, b} {
		app.must("POST", "/api/tune?slot=current", tune, nil)
	}
	var wg sync.WaitGroup
	res := make(chan int, 2)
	start := make(chan struct{})
	for i, app := range []*app{a, b} {
		req := cruiseInstallRequest(tune, 0)
		if i == 1 {
			req["hardware"] = "another setup"
		}
		wg.Add(1)
		go func() { defer wg.Done(); <-start; res <- app.call("POST", "/api/cruise/install", req, nil) }()
	}
	close(start)
	wg.Wait()
	close(res)
	codes := map[int]int{}
	for c := range res {
		codes[c]++
	}
	if codes[200] != 1 || codes[409] != 1 {
		t.Fatalf("concurrent outcomes %v", codes)
	}
	var s cruiseStatus
	a.must("GET", "/api/cruise/status", nil, &s)
	if s.Active.ID != 1 {
		t.Fatalf("two competing installations: %+v", s)
	}
}

// The layout is one nothing explains: six PE delay values. (Five is the
// table's second known size, and a file that holds five can be worked on:
// second_size_test.go.)
func TestCruiseCanRecordAnInstalledUnqualifiedLayoutWithoutAuthorizingAnEdit(t *testing.T) {
	a := newApp(t)
	file := withMaps(t, withoutMap(t, plainTune(), "pe_delay"), mapBlock("pe_delay", "", "7, 8, 9, 6, 5, 4"))
	a.must("POST", "/api/tune?slot=current", file, nil)
	var state cruiseStatus
	a.must("GET", "/api/cruise/status", nil, &state)
	if state.Status != "attest_install" || !strings.Contains(state.AnalysisHold, "pe_delay") {
		t.Fatalf("expected an installation with a layout hold: %+v", state)
	}
	a.must("POST", "/api/cruise/install", cruiseInstallRequest(file, 0), &state)
	a.must("POST", "/api/logs", []byte(cruiseCSV), nil)
	a.must("GET", "/api/cruise/status", nil, &state)
	a.must("POST", "/api/cruise/pair", cruisePairRequest(state, state.Logs[0], "Test trip"), &state)
	if state.Status != "paired_read_only" || len(state.Active.Drives) != 1 || state.LoadEscalationAllowed {
		t.Fatalf("unsupported layout lost its hold: %+v", state)
	}
	var rejected struct{ Error string }
	if code := a.call("POST", "/api/autotune/run", map[string]any{"module": "fuel"}, &rejected); code == 200 || !strings.Contains(rejected.Error, "pe_delay") {
		t.Fatalf("expected layout hold after pairing, got %d %q", code, rejected.Error)
	}
}
