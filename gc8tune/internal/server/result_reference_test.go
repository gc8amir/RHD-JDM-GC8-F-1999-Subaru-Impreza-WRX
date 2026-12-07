package server

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// The ignition analysis takes from the reference tune how far timing may be
// restored: a cell that knock learning has shown to be quiet is suggested
// back toward the value the reference holds, and no further. A result is
// therefore one for the reference that was open when it was worked out. The
// program used to go on accepting its suggestions after the reference was
// replaced by one that permits no increase, or closed. It now keeps which
// reference a result was worked out with, marks the result when another one
// (or none, or one where none was) is open, and accepts nothing of it until
// the analysis is run again. The same file opened again is the same
// reference.

// restoreCase is a current tune that holds 2° less than the reference in one
// cell of the base ignition map, and a log that sits in that cell without
// any knock: the ignition analysis, asked to restore timing, suggests
// putting timing back toward the reference there. The log holds what the
// ignition analysis needs before it gives timing back: the front oxygen
// sensor reading rich (the cell is one the ECU reads below 5000 rpm), and
// boost on the target the ECU logged.
type restoreCase struct {
	resultApp
	cur, ref []byte
	r, c     int
}

func newRestoreCase(t *testing.T) restoreCase {
	t.Helper()
	rc := restoreCase{resultApp: resultApp{app: newApp(t)}, ref: plainTune(), r: 9, c: 9}
	cur, err := tune.Parse(rc.ref)
	if err != nil {
		t.Fatal(err)
	}
	m := cur.Map(model.SparkBase)
	if _, err := m.Set(rc.r, rc.c, m.Value(rc.r, rc.c)-2); err != nil {
		t.Fatal(err)
	}
	rc.cur = cur.Bytes()
	rc.must("POST", "/api/tune?slot=current", rc.cur, nil)
	base := model.Bind(cur).Table(model.SparkBase)
	uploadMeasuredSparkDrive(rc.app, rc.cur, base.Y[rc.r], base.X[rc.c])
	return rc
}

// uploadMeasuredSparkDrive creates a quiet bench visit to one cell using the
// same uploaded measurements and recorded controller confirmation as the app.
func uploadMeasuredSparkDrive(a *app, tune []byte, rpm, load float64) {
	a.t.Helper()
	var csv strings.Builder
	csv.WriteString("Time (s),Engine speed (rpm),Engine load (g/rev),Throttle position (%),Coolant temperature (°C),Feedback knock correction (deg),Fine learning knock correction (deg),Ignition advance multiplier (fraction),Wideband lambda (lambda),Lambda target (lambda),Manifold absolute pressure (kPa),Barometric pressure (kPa),Boost target absolute (kPa),Injector duty cycle (%)\n")
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&csv, "%.1f,%g,%g,70,90,0,0,1,.80,.80,160,100,160,55\n", float64(i)/10, rpm, load)
	}
	uploadSynchronousController(a, tune, []byte(csv.String()))
}

func uploadSynchronousController(a *app, tune, csv []byte) {
	a.t.Helper()
	var opened struct{ Log logSummary }
	a.must("POST", "/api/logs", csv, &opened)
	l := opened.Log
	if len(l.OxygenChoices) != 1 {
		a.t.Fatalf("expected one eligible synthetic controller, got %+v", l.OxygenChoices)
	}
	zero := 0.0
	a.must("POST", "/api/logs/oxygen", oxygenRequest{
		ID: l.ID, SourceSHA: l.SourceSHA, TuneSHA: sha(tune), Added: l.Added,
		Column: l.OxygenChoices[0].Column, Key: logdata.ControllerLambda,
		Controller: "separate simulated wideband input", Calibration: "bench publishes lambda directly",
		Installation: "simulator loaded the named baseline", Timing: "bench recorded on the ECU clock", Delay: &zero,
	}, nil)
}

// restore runs the ignition analysis with "restore timing" on.
func (rc restoreCase) restore() resultAnswer {
	rc.t.Helper()
	var ans resultAnswer
	rc.must("POST", "/api/autotune/run", map[string]any{"module": "knock", "options": map[string]any{"advance": true}}, &ans)
	if ans.View == nil {
		rc.t.Fatal("the ignition analysis gave no result")
	}
	return ans
}

// openRef opens a reference under a name.
func (rc restoreCase) openRef(name string, data []byte) {
	rc.t.Helper()
	rc.mustUploadAs("/api/tune?slot=reference", name, data)
}

// stands checks that the result is not marked and that its suggestions are
// accepted, and takes them back again.
func (rc restoreCase) stands(when string) {
	rc.t.Helper()
	shown := rc.result("knock")
	if shown.View.Outdated != "" || rc.state().Proposals["knock"].Outdated {
		rc.t.Errorf("%s: the result is marked: %q", when, shown.View.Outdated)
		return
	}
	code, ans := rc.accept("knock", shown)
	if code != 200 || len(ans.Result.Changes) == 0 {
		rc.t.Errorf("%s: accepting the suggestions answered %d with %d change(s): %s", when, code, len(ans.Result.Changes), ans.Error)
		return
	}
	rc.must("POST", "/api/undo", nil, nil)
}

// marked checks that the result says exactly why it is no longer accepted,
// in its own view and in the list of results, and that nothing of it is
// accepted.
func (rc restoreCase) marked(when, want string) {
	rc.t.Helper()
	shown := rc.result("knock")
	if shown.View.Outdated != want {
		rc.t.Errorf("%s: the result says\n   %q\nwant\n   %q", when, shown.View.Outdated, want)
	}
	if !rc.state().Proposals["knock"].Outdated {
		rc.t.Errorf("%s: the list of results does not mark the ignition result", when)
	}
	rc.refused(when, "knock")
	code, ans := rc.accept("knock", shown)
	if code != 409 || ans.Error != want+" Nothing was changed." {
		rc.t.Errorf("%s: the refusal says %d %q", when, code, ans.Error)
	}
}

const tookFromRef = " The analysis took from the reference how far timing may be restored, so its suggestions are no longer accepted. Run the analysis again."

func TestAResultIsNotAcceptedAfterItsReferenceWasReplacedOrClosed(t *testing.T) {
	rc := newRestoreCase(t)
	rc.openRef("stock.tune", rc.ref)
	first := rc.restore()
	if first.View.Pending == 0 {
		t.Fatalf("the analysis suggests nothing to restore; the test needs a suggestion: %+v", first.View)
	}
	stock := fmt.Sprintf("stock.tune (SHA-256 %s…)", sha(rc.ref)[:8])
	flat := fmt.Sprintf("as-it-is.tune (SHA-256 %s…)", sha(rc.cur)[:8])
	rc.stands("with the reference it was worked out with")

	// Another reference: the current tune itself, which permits no
	// increase anywhere.
	rc.openRef("as-it-is.tune", rc.cur)
	rc.marked("after the reference was replaced", "The reference tune was replaced after this result was worked out: it was "+stock+", it is "+flat+" now."+tookFromRef)

	// The same file again, under another name: the same reference.
	rc.openRef("stock-copy.tune", rc.ref)
	rc.stands("with the same reference file opened again")

	// No reference.
	rc.must("POST", "/api/reference/close", nil, nil)
	rc.marked("after the reference was closed", "The reference tune was closed after this result was worked out: "+stock+"."+tookFromRef)

	// Run again without one: a result of its own, which stands until a
	// reference is opened.
	without := rc.restore()
	if without.View.Outdated != "" {
		t.Fatalf("a new result is marked: %q", without.View.Outdated)
	}
	rc.openRef("as-it-is.tune", rc.cur)
	rc.marked("after a reference was opened where none was", "A reference tune was opened after this result was worked out: "+flat+". None was open before."+tookFromRef)
	rc.must("POST", "/api/reference/close", nil, nil)
	if got := rc.result("knock").View.Outdated; got != "" {
		t.Errorf("with no reference again, as when the result was worked out, it is marked: %q", got)
	}

	// A run with the reference that is open now is a result for it.
	rc.openRef("as-it-is.tune", rc.cur)
	again := rc.restore()
	if again.View.Outdated != "" || again.View.Run == without.View.Run {
		t.Errorf("a new run is marked or is not a new result: %q (run %d, before %d)", again.View.Outdated, again.View.Run, without.View.Run)
	}
	if again.View.Pending != 0 {
		t.Errorf("with a reference that holds what the current tune holds, %d cell(s) are still suggested", again.View.Pending)
	}
}

// What the reference permits is part of the result: the suggestion that was
// worked out with one reference must not reach the draft after another one
// was opened, whatever the page that asks still shows. This is the case the
// outside review of 2026-12-06 reported (finding 1.3).
func TestAnAdvanceDoesNotOutliveItsReference(t *testing.T) {
	for _, action := range []string{"replace", "close"} {
		t.Run(action, func(t *testing.T) {
			rc := newRestoreCase(t)
			rc.openRef("stock.tune", rc.ref)
			shown := rc.restore()
			if shown.View.Pending == 0 {
				t.Fatal("the test needs a suggestion to restore timing")
			}
			if action == "replace" {
				rc.openRef("as-it-is.tune", rc.cur)
			} else {
				rc.must("POST", "/api/reference/close", nil, nil)
			}
			code, ans := rc.accept("knock", shown)
			if code != 409 || !ans.Stale || len(ans.Result.Changes) != 0 {
				t.Errorf("after the reference was %sd, accepting answered %d (stale %v) with %d change(s)", action, code, ans.Stale, len(ans.Result.Changes))
			}
			var mv testMap
			rc.must("GET", "/api/map?id="+model.SparkBase, nil, &mv)
			if got, was := mv.Draft.Text[rc.r][rc.c], mv.Current.Text[rc.r][rc.c]; got != was {
				t.Errorf("the cell went from %s to %s", was, got)
			}
			if st := rc.state(); st.Draft.Changes != 0 {
				t.Errorf("the draft holds %d change(s)", st.Draft.Changes)
			}
		})
	}
}

// Only the ignition analysis reads the reference. The results of the other
// analyses say what the logs and the current tune say, and stand whatever
// reference is open.
func TestAResultThatDoesNotReadTheReferenceStandsWhenItChanges(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	whole, _ := csvOf(t, sim.NewEngine(a.sv.s.current.Cal, offAirflow(), 3).Drive("drive", sim.MixedDrive(2)), 1)
	a.must("POST", "/api/logs", []byte(whole), nil)
	id, _, ok := a.log("upload.bin")
	if !ok {
		t.Fatal("the drive is not open")
	}
	maf := a.run("maf", id)
	if maf.View.Pending == 0 {
		t.Fatal("the airflow analysis suggests nothing; the test needs a suggestion")
	}
	other, err := tune.Parse(plainTune())
	if err != nil {
		t.Fatal(err)
	}
	m := other.Map(model.SparkBase)
	if _, err := m.Set(3, 3, m.Value(3, 3)-1); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		what string
		do   func()
	}{
		{"a reference was opened", func() { a.mustUploadAs("/api/tune?slot=reference", "stock.tune", plainTune()) }},
		{"the reference was replaced", func() { a.mustUploadAs("/api/tune?slot=reference", "other.tune", other.Bytes()) }},
		{"the reference was closed", func() { a.must("POST", "/api/reference/close", nil, nil) }},
	} {
		step.do()
		if got := a.result("maf"); got.View.Outdated != "" || a.state().Proposals["maf"].Outdated {
			t.Errorf("after %s the airflow result is marked: %q", step.what, got.View.Outdated)
		}
	}
	if code, ans := a.accept("maf", a.result("maf")); code != 200 || len(ans.Result.Changes) == 0 {
		t.Errorf("accepting the airflow suggestions answered %d with %d change(s): %s", code, len(ans.Result.Changes), ans.Error)
	}
}

// A result that is marked for its logs and for its reference says both, and
// says once what to do.
func TestAResultSaysEveryReasonItIsNoLongerAccepted(t *testing.T) {
	rc := newRestoreCase(t)
	rc.openRef("stock.tune", rc.ref)
	rc.restore()
	// A column of the log is set by hand (to what it was read as anyway),
	// so the log is read again; and the reference is closed.
	if ans := rc.setColumn("Coolant temperature", "ect"); len(ans.Reread) != 1 {
		t.Fatalf("setting a column: %+v", ans)
	}
	rc.must("POST", "/api/reference/close", nil, nil)
	got := rc.result("knock").View.Outdated
	want := "The oxygen source evidence for a recording changed after this result was calculated. " +
		"upload.bin was read again after this result was worked out, because what one of its columns is was set by hand. " +
		"The result was worked out from the log as it was before, not as it is now, so its suggestions are no longer accepted. " +
		fmt.Sprintf("The reference tune was closed after this result was worked out: stock.tune (SHA-256 %s…).", sha(rc.ref)[:8]) + tookFromRef
	if got != want {
		t.Errorf("the result says\n   %q\nwant\n   %q", got, want)
	}
	if n := strings.Count(got, "Run the analysis again."); n != 1 {
		t.Errorf("the result says %d times what to do", n)
	}
}
