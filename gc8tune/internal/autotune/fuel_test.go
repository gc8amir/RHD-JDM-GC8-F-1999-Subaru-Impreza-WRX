package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// A log with a wideband reading but without the commanded mixture must give
// a result that says what is missing, not an internal error.
func TestFuelWidebandWithoutTheCommandedMixture(t *testing.T) {
	_, cal := synth(t)
	if cal.PE(4000, 2.0, 100) != model.PEOn {
		t.Fatal("the test point is not in power mode")
	}
	l := handLog("wb-no-target", 100, map[string]func(int) float64{
		logdata.RPM:    konst(4000),
		logdata.Load:   konst(2.0),
		logdata.TPS:    konst(100),
		logdata.Lambda: konst(0.80),
	})
	opt := DefaultFuelOptions()
	opt.Correct = true
	p, err := Fuel(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Errorf("%d changes from a reading that cannot be judged", p.Changes())
	}
	if !hasFinding(p.Findings, "without the commanded mixture") {
		t.Errorf("no finding about the missing channel: %v", p.Findings)
	}
	if p.Samples.Used != 0 {
		t.Errorf("%d samples used", p.Samples.Used)
	}
	found := false
	for reason := range p.Samples.Rejected {
		if strings.Contains(reason, "no commanded mixture") {
			found = true
		}
	}
	if !found {
		t.Errorf("the samples were not counted under a reason of their own: %v", p.Samples.Rejected)
	}
}

// The wideband decides. A long-term trim in the log never turns a lean
// reading into a suggestion for less fuel, and never has the program say the
// engine ran rich when it measured lean. Fuel comes out only where the
// reading is rich both as measured and with the trim taken out.
func TestFuelNeverGoesAgainstTheWideband(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col = 8, 11
	mk := func(ratio, ltft float64) *logdata.Log {
		return nominalMixtureLog("wb", 300, map[string]func(int) float64{
			logdata.RPM:          konst(fb.Y[row]),
			logdata.Load:         konst(fb.X[col]),
			logdata.TPS:          konst(100),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda:       konst(0.80 * ratio),
			logdata.LTFT:         konst(ltft),
			logdata.STFT:         konst(0),
		})
	}
	run := func(ratio, ltft float64, leaner bool) (*Proposal, *CellChange) {
		t.Helper()
		opt := DefaultFuelOptions()
		opt.Correct, opt.AllowLeaner = true, leaner
		p, err := Fuel(cal, []*logdata.Log{mk(ratio, ltft)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		var hit *CellChange
		for i, c := range p.Maps[0].Cells {
			if c.Row != row || c.Col != col {
				t.Errorf("measured/target %.2f, trim %+.0f: cell %d,%d changes, which has no data", ratio, ltft, c.Row, c.Col)
			}
			hit = &p.Maps[0].Cells[i]
		}
		return p, hit
	}
	text := func(p *Proposal) string {
		var b strings.Builder
		b.WriteString(p.Summary)
		for _, f := range p.Findings {
			b.WriteString(" | " + f.Title + ": " + f.Detail)
		}
		return b.String()
	}

	// Measured 5 % lean while the trim takes 8 % out.
	for _, leaner := range []bool{false, true} {
		p, c := run(1.05, -8, leaner)
		if c == nil || c.New <= c.Old {
			t.Fatalf("measured 5 %% lean, trim -8 %%, removal allowed %v: no fuel added (%v)", leaner, c)
		}
		if !strings.Contains(c.Reason, "+5.0 %") {
			t.Errorf("the reason does not give what was measured: %s", c.Reason)
		}
		if ev := p.Maps[0].Evidence[row][col]; ev.Mean < 4.9 || ev.Mean > 5.1 {
			t.Errorf("the evidence shows %+.2f %% where +5 %% was measured", ev.Mean)
		}
		if s := text(p); strings.Contains(s, "richer than commanded") || strings.Contains(s, "with less") && !strings.Contains(s, "0 with less") {
			t.Errorf("a lean reading is described as rich: %s", s)
		}
		if !hasFinding(p.Findings, "Long-term trim during power mode") {
			t.Errorf("a trim of -8 %% during the wideband samples goes unmentioned: %v", p.Findings)
		}
	}

	// Measured 3 % lean while the trim adds 1 %: without the trim it would
	// be about 4 % lean, and that larger figure sets the size.
	var p *Proposal
	_, c := run(1.03, +1, false)
	if c == nil || c.New <= c.Old {
		t.Fatalf("measured 3 %% lean with a trim of +1 %%: %v", c)
	}
	if pc := (c.New/c.Old - 1) * 100; pc < 3*DefaultFuelOptions().Gain || pc > 4.03*DefaultFuelOptions().Gain+0.5 {
		t.Errorf("%.2f %% added where the two figures are 3.0 and 4.0 %%", pc)
	}
	if !strings.Contains(c.Reason, "+3.0 %") || !strings.Contains(c.Reason, "larger figure") {
		t.Errorf("the reason does not give both figures: %s", c.Reason)
	}

	// Measured 5 % rich while the trim adds 6 %: the trim is what keeps it
	// rich, so nothing is taken out, and the result says why.
	p, c = run(0.95, +6, true)
	if c != nil {
		t.Errorf("measured 5 %% rich with a trim of +6 %%: %v -> %v", c.Old, c.New)
	}
	if !hasFinding(p.Findings, "Fuel left in where a trim adds it") {
		t.Errorf("no explanation for the cell left alone: %v", p.Findings)
	}
	// The same reading with removal off is only reported.
	p, c = run(0.95, +6, false)
	if c != nil || !hasFinding(p.Findings, "Richer-than-target cells left alone") {
		t.Errorf("removal off: change %v, findings %v", c, p.Findings)
	}

	// Measured 5 % rich, no trim: fuel comes out when allowed, by no more
	// than what was measured.
	if _, c = run(0.95, 0, true); c == nil || c.New >= c.Old || (1-c.New/c.Old)*100 > 5 {
		t.Errorf("measured 5 %% rich, no trim, removal allowed: %v", c)
	}
	// Measured 5 % rich while the trim adds 2 %: rich by both figures, and
	// the smaller one (about 3.1 %) sets the size.
	_, c = run(0.95, +2, true)
	if c == nil || c.New >= c.Old {
		t.Fatalf("measured 5 %% rich with a trim of +2 %%: %v", c)
	}
	if pc := (1 - c.New/c.Old) * 100; pc > 3.1*DefaultFuelOptions().Gain+0.5 {
		t.Errorf("%.2f %% taken out where the smaller figure is 3.1 %%", pc)
	}
	if !strings.Contains(c.Reason, "smaller figure") {
		t.Errorf("the reason does not say which figure was used: %s", c.Reason)
	}
	// Measured 5 % rich while the trim takes 8 % out: rich by both, and the
	// measured figure is the smaller one.
	_, c = run(0.95, -8, true)
	if c == nil || c.New >= c.Old || (1-c.New/c.Old)*100 > 5 {
		t.Errorf("measured 5 %% rich with a trim of -8 %%: %v", c)
	}
	// On target with a large trim: nothing changes.
	if _, c = run(1.00, -8, true); c != nil {
		t.Errorf("on target: %v -> %v", c.Old, c.New)
	}
	if _, c = run(1.00, +8, true); c != nil {
		t.Errorf("on target: %v -> %v", c.Old, c.New)
	}
}

// A wideband reading far leaner than commanded cannot size a suggestion,
// but it is not thrown away: no fuel is taken out of a cell it falls on,
// whatever the rest of that cell's samples average, and it is reported.
func TestFuelVeryLeanWidebandHoldsTheCell(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col = 8, 11
	const n = 300
	// The cell reads 8 % rich, except for two seconds at 40 % lean.
	mk := func(leanFrom, leanTo int) *logdata.Log {
		return nominalMixtureLog("wb", n, map[string]func(int) float64{
			logdata.RPM:          konst(fb.Y[row]),
			logdata.Load:         konst(fb.X[col]),
			logdata.TPS:          konst(100),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda: func(i int) float64 {
				if i >= leanFrom && i < leanTo {
					return 0.80 * 1.40
				}
				return 0.80 * 0.92
			},
			logdata.LTFT: konst(0),
			logdata.STFT: konst(0),
		})
	}
	run := func(l *logdata.Log, leaner bool) *Proposal {
		t.Helper()
		opt := DefaultFuelOptions()
		opt.Correct, opt.AllowLeaner = true, leaner
		p, err := Fuel(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	const title = "Wideband read very lean in power mode"
	const label = "power mode, leaner than can be used"

	// Without the lean stretch the cell loses fuel when that is allowed:
	// the test would prove nothing otherwise.
	if p := run(mk(0, 0), true); p.Changes() == 0 || p.Maps[0].Cells[0].New >= p.Maps[0].Cells[0].Old {
		t.Fatalf("a cell that reads 8 %% rich throughout is not leaned out with removal allowed: %s", p.Summary)
	}

	for _, leaner := range []bool{true, false} {
		p := run(mk(100, 120), leaner)
		for _, c := range p.Maps[0].Cells {
			if c.New < c.Old {
				t.Errorf("removal allowed %v: fuel comes out of cell %d,%d (%v -> %v) although the wideband read 40 %% lean there: %s", leaner, c.Row, c.Col, c.Old, c.New, c.Reason)
			}
		}
		var found *Finding
		for i, f := range p.Findings {
			if f.Title == title {
				found = &p.Findings[i]
			}
		}
		if found == nil || found.Severity != Danger {
			t.Fatalf("removal allowed %v: the lean reading is not reported as serious: %v", leaner, p.Findings)
		}
		if !strings.Contains(found.Detail, "lambda 1.12 against 0.80 commanded") {
			t.Errorf("the warning does not give the reading: %s", found.Detail)
		}
		if leaner && !strings.Contains(found.Detail, "keep their fuel because of this") {
			t.Errorf("the warning does not say that a cell was held: %s", found.Detail)
		}
		if p.Samples.Rejected[label] == 0 || p.Samples.Rejected["implausible reading"] != 0 {
			t.Errorf("left out as %v", p.Samples.Rejected)
		}
	}

	// Every sample very lean: nothing is suggested, and it is reported.
	p := run(mk(0, n), true)
	if p.Changes() != 0 {
		t.Errorf("%d changes from readings 40 %% lean", p.Changes())
	}
	if !hasFinding(p.Findings, title) {
		t.Errorf("not reported: %v", p.Findings)
	}
}
