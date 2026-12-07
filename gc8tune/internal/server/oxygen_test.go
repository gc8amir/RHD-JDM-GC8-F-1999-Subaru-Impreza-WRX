package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// The same CSV is tested through the same HTTP routes the Logs and Auto-tune
// screens use. The input values are invented; no vendor or vehicle files.
func TestOxygenAttestationAndSupersededExport(t *testing.T) {
	a := newApp(t)
	base := plainTune()
	f, err := tune.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	tbl := model.Bind(f).Table(model.FuelBase)
	const header = "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Wideband lambda (lambda),Front O2 sensor (V),Knock Retard (deg),Fine learning knock correction (deg),Ignition advance multiplier (fraction),Manifold absolute pressure (kPa),Barometric pressure (kPa),Boost target absolute (kPa),Injector duty cycle (%)"
	var csv strings.Builder
	fmt.Fprintln(&csv, header)
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&csv, "%.1f,%g,%g,100,90,0.80,0,0,0.83,0.85,0,0,1,152,100,155,55\n", float64(i)/10, tbl.Y[8], tbl.X[11])
	}
	a.must("POST", "/api/tune?slot=current", base, nil)
	var opened struct{ Log logSummary }
	a.must("POST", "/api/logs", []byte(csv.String()), &opened)
	drive := opened.Log
	if len(drive.OxygenChoices) != 1 {
		t.Fatalf("eligible inputs %+v", drive.OxygenChoices)
	}
	run := func() proposalView {
		t.Helper()
		var result struct{ View proposalView }
		a.must("POST", "/api/autotune/run", map[string]any{"module": "fuel", "options": map[string]bool{"correct": true}}, &result)
		return result.View
	}
	if before := run(); before.Pending != 0 {
		t.Fatal("header alone produced an editable change")
	}
	delay := 0.0
	req := oxygenRequest{ID: drive.ID, SourceSHA: sha([]byte(csv.String())), TuneSHA: sha(base), Added: drive.Added,
		Column: drive.OxygenChoices[0].Column, Key: logdata.ControllerLambda, Controller: "bench controller / separate serial input",
		Calibration: "controller output in lambda checked against display", Installation: "installation receipt matched baseline hash",
		Timing: "logger and controller clocks aligned on the comparison trace", Delay: &delay}
	incomplete := req
	incomplete.Calibration = ""
	if code, _ := a.errorOf("POST", "/api/logs/oxygen", incomplete); code != 422 {
		t.Fatalf("missing evidence HTTP %d", code)
	}
	var state stateView
	a.must("POST", "/api/logs/oxygen", req, &state)
	if state.Logs[0].Oxygen == nil {
		t.Fatal("verified source absent from log view")
	}
	if code, _ := a.errorOf("POST", "/api/logs/oxygen", req); code != 409 {
		t.Fatalf("replayed outdated form HTTP %d", code)
	}
	// A second filename for the same verified bytes contributes no second drive.
	a.must("POST", "/api/logs", []byte(csv.String()), nil)
	approved := run()
	if len(approved.From) != 1 || approved.Pending == 0 {
		t.Fatalf("qualified control has %d unique drives and %d eligible cells: %+v", len(approved.From), approved.Pending, approved.Proposal.Findings)
	}
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "fuel", "run": approved.Run, "rev": approved.Rev}, nil)
	var written struct{ Result writeResult }
	a.must("POST", "/api/draft/write", map[string]any{"name": "qualified", "ack": true, "ackKey": a.ackKey()}, &written)
	report, err := os.ReadFile(written.Result.Draft.Report)
	if err != nil || !strings.Contains(string(report), req.Calibration) || !strings.Contains(string(report), req.SourceSHA) {
		t.Fatalf("export missing its verification record, %v", err)
	}
	// A new run must not erase the origin of the existing accepted edit.
	latest := run()
	a.must("GET", "/api/state", nil, &state)
	req.Clear = true
	req.Added = state.Logs[0].Added
	state = stateView{}
	a.must("POST", "/api/logs/oxygen", req, &state)
	if state.Draft.EvidenceHold == "" || state.Logs[1].Oxygen != nil || !state.Written[0].OxygenSuperseded {
		t.Fatal("withdrawing the source did not invalidate the draft and duplicate")
	}
	if code, _ := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "fuel", "run": latest.Run, "rev": latest.Rev, "force": true}); code != http.StatusConflict {
		t.Fatalf("obsolete proposal accepted: HTTP %d", code)
	}
	if code, _ := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "superseded", "ack": true, "ackKey": a.ackKey()}); code != 422 {
		t.Fatalf("obsolete accepted step exported: HTTP %d", code)
	}
	if after := run(); after.Pending != 0 {
		t.Fatal("source withdrawal generated a new change")
	}
	a.must("POST", "/api/undo", map[string]any{}, nil)
	state = stateView{}
	a.must("GET", "/api/state", nil, &state)
	if state.Draft.EvidenceHold != "" {
		t.Fatal("undo did not clear the obsolete active step")
	}
}

func TestConvertedFrontEvidenceRequiresInstalledCurveAndExpiresOnRestart(t *testing.T) {
	office := t.TempDir()
	start := func() *app { return newAppWith(t, func(cfg *Config) { cfg.DataDir = office }) }
	a := start()
	base := plainTune()
	f, err := tune.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	load := func(a *app, b []byte) logSummary {
		a.must("POST", "/api/tune?slot=current", b, nil)
		csv := "Time (s),RPM,Air/Fuel Sensor #1 (lambda),Oxygen Sensor Voltage - Front (mV)\n0,2000,0.82,180\n0.1,2010,0.81,190\n0.2,2015,0.82,180\n"
		var opened struct{ Log logSummary }
		a.must("POST", "/api/logs", []byte(csv), &opened)
		return opened.Log
	}
	log := load(a, base)
	delay := 0.1
	req := oxygenRequest{ID: log.ID, SourceSHA: log.SourceSHA, TuneSHA: sha(base), Added: log.Added, Key: logdata.FrontLambda, Column: "Air/Fuel Sensor #1",
		Controller: "controller analog output to front input", Calibration: "conversion checked against controller display", Installation: "installed-revision receipt for the selected tune", Timing: "measured delay against reference pulse", Delay: &delay}
	if code, _ := a.errorOf("POST", "/api/logs/oxygen", req); code != 422 {
		t.Fatalf("disabled native conversion accepted: HTTP %d", code)
	}
	if err = f.Map(model.WidebandOn).SetText(0, 0, "1"); err != nil {
		t.Fatal(err)
	}
	current := f.Bytes()
	log = load(a, current)
	if code, _ := a.errorOf("POST", "/api/logs/oxygen", req); code != 409 {
		t.Fatalf("form for previous tune accepted: HTTP %d", code)
	}
	req.ID, req.Added, req.TuneSHA = log.ID, log.Added, sha(current)
	var state stateView
	a.must("POST", "/api/logs/oxygen", req, &state)
	if state.Logs[len(state.Logs)-1].Oxygen == nil {
		t.Fatal("valid converted front missing from state")
	}
	// A new process using the same on-disk folder must not trust the headers
	// or an old checkbox. Historical change reports remain ordinary files.
	reopened := load(start(), current)
	if reopened.Oxygen != nil || len(reopened.OxygenChoices) != 1 {
		t.Fatal("restart reused native source verification or lost original input")
	}
}
