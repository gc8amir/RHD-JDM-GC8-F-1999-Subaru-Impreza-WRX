package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
)

// The defaults must lie inside the limits, or every run would start with a
// note about settings nobody changed.
func TestDefaultSettingsAreWithinTheLimits(t *testing.T) {
	m, k, b, f := DefaultMAFOptions(), DefaultKnockOptions(), DefaultBoostOptions(), DefaultFuelOptions()
	for name, l := range map[string]*limiter{"maf": m.limit(), "knock": k.limit(), "boost": b.limit(), "fuel": f.limit()} {
		if len(l.notes) > 0 {
			t.Errorf("%s: %v", name, l.notes)
		}
	}
	if m != DefaultMAFOptions() || k != DefaultKnockOptions() || b != DefaultBoostOptions() || f != DefaultFuelOptions() {
		t.Error("a default setting was moved")
	}
}

func noNaN(t *testing.T, name string, p *Proposal) {
	t.Helper()
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if nan(c.Old, c.New) {
				t.Errorf("%s: %s cell %d,%d: %v -> %v", name, mc.MapID, c.Row, c.Col, c.Old, c.New)
			}
		}
	}
}

// Wastegate duty: whatever is typed, a cell is only raised where the ECU was
// adding duty and only lowered where it was taking duty away, and never by
// more than the hard limits.
func TestBoostSettingsCannotReverseACorrection(t *testing.T) {
	for _, tc := range []struct {
		name string
		gain float64
	}{{"turbo needs more duty", 1.6}, {"turbo needs less duty", 2.3}} {
		_, cal := synth(t)
		tr := sim.DefaultTruth()
		tr.WGGain = tc.gain
		l := sim.NewEngine(cal, tr, 61).Drive("boost", sim.MixedDrive(4))
		for _, set := range []func(o *BoostOptions){
			func(o *BoostOptions) { o.MaxLower = -6 },
			func(o *BoostOptions) { o.MaxRaise = -3 },
			func(o *BoostOptions) { o.Gain = -0.7 },
			func(o *BoostOptions) { o.Gain = 25 },
			func(o *BoostOptions) { o.MaxRaise, o.MaxLower = 90, 90 },
			func(o *BoostOptions) { o.MinWeight, o.Deadband = -1, -1 },
			func(o *BoostOptions) { o.MinWeight, o.Deadband, o.Gain = 0, 0, math.NaN() },
		} {
			opt := DefaultBoostOptions()
			set(&opt)
			p, err := Boost(cal, []*logdata.Log{l}, opt)
			if err != nil {
				t.Fatal(err)
			}
			if !hasFinding(p.Findings, "Settings outside their limits") {
				t.Errorf("%s %+v: no note about the settings", tc.name, opt)
			}
			noNaN(t, tc.name, p)
			ev := p.Maps[0].Evidence
			for _, c := range p.Maps[0].Cells {
				d, mean := c.New-c.Old, ev[c.Row][c.Col].Mean
				if d*mean < 0 {
					t.Errorf("%s %+v: cell %d,%d moves %+.2f although the ECU's correction there was %+.2f", tc.name, opt, c.Row, c.Col, d, mean)
				}
				if d > 6+0.25 || d < -20-0.25 {
					t.Errorf("%s %+v: cell %d,%d moves %+.2f, beyond the hard limits", tc.name, opt, c.Row, c.Col, d)
				}
			}
			used := p.Options.(BoostOptions)
			if used.Gain < 0 || used.Gain > 1 || used.MaxRaise < 0 || used.MaxRaise > 6 || used.MaxLower < 0 || used.MaxLower > 20 || used.MinWeight < 2 {
				t.Errorf("%s: the settings reported as used are outside the limits: %+v", tc.name, used)
			}
		}
	}
}

// Ignition timing: with restoring switched off, no setting makes the
// analysis add timing anywhere.
func TestKnockSettingsCannotAddTiming(t *testing.T) {
	_, cal := synth(t)
	_, c0 := synth(t)
	_, ref := synth(t)
	l := sim.NewEngine(cal, knockTruth(c0), 31).Drive("knock", sim.MixedDrive(4))
	for _, set := range []func(o *KnockOptions){
		func(o *KnockOptions) { o.MaxChange = -3 },
		func(o *KnockOptions) { o.Margin = -8 },
		func(o *KnockOptions) { o.Step = -1 },
		func(o *KnockOptions) { o.Step, o.Margin, o.MaxChange = 0, -0.5, 99 },
		func(o *KnockOptions) { o.Target = "somewhere else" },
		func(o *KnockOptions) { o.MinEvents, o.DeepEvent = -4, -4 },
	} {
		opt := DefaultKnockOptions()
		set(&opt)
		p, err := Knock(cal, ref, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Settings outside their limits") {
			t.Errorf("%+v: no note about the settings", opt)
		}
		noNaN(t, "knock", p)
		for _, mc := range p.Maps {
			for _, c := range mc.Cells {
				if c.New > c.Old {
					t.Errorf("%+v: %s cell %d,%d gains timing (%v -> %v)", opt, mc.MapID, c.Row, c.Col, c.Old, c.New)
				}
				if c.Old-c.New > 10+1e-9 {
					t.Errorf("%+v: %s cell %d,%d loses %.1f°, beyond the hard limit", opt, mc.MapID, c.Row, c.Col, c.Old-c.New)
				}
			}
		}
	}
}

// Restoring timing: a cell the logs never visited carries no evidence, so it
// must not gain timing even when the required knock-free time is typed as
// zero, and no cell may gain more than the hard limit per pass.
func TestKnockRestoreNeedsEvidence(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 3, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	// Two full five-second visits and a final half-second visit, all
	// exactly on breakpoints. Mixture and boost follow their commands,
	// with quiet knock readings and a full ignition advance multiplier.
	const rowA, rowB, briefRow, col = 5, 9, 12, 9
	cols := quietCell(base)
	cols[logdata.Load] = konst(base.X[col])
	cols[logdata.RPM] = func(i int) float64 {
		switch {
		case i < 50:
			return base.Y[rowA]
		case i < 100:
			return base.Y[rowB]
		default:
			return base.Y[briefRow]
		}
	}
	l := knockFixtureLog("quiet measured visits", 105, cols)
	opt := DefaultKnockOptions()
	opt.Advance = true
	opt.AdvanceTime = 0
	opt.AdvanceStep = 50
	p, err := Knock(cal, ref, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(p.Findings, "Settings outside their limits") {
		t.Error("no note about the settings")
	}
	ev := p.Maps[0].Evidence
	gained := map[int]bool{}
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New <= c.Old {
				continue
			}
			if c.Col != col || (c.Row != rowA && c.Row != rowB) {
				t.Errorf("%s cell %d,%d gained timing outside the two sustained visits", mc.MapID, c.Row, c.Col)
			}
			gained[c.Row] = true
			// Knock-free time counts for the cell the engine ran nearest
			// to, at least 1 s of it. The nearest of the four cells around
			// an operating point carries a quarter of it or more, so the
			// time on the cell, which is weighted by that share, is at
			// least a quarter of a second.
			if ev[c.Row][c.Col].Seconds < 0.25 {
				t.Errorf("%s cell %d,%d gains timing with %.2f s of running on it", mc.MapID, c.Row, c.Col, ev[c.Row][c.Col].Seconds)
			}
			if c.New-c.Old > 2+1e-9 {
				t.Errorf("%s cell %d,%d gains %.1f°, beyond the hard limit of 2° per pass", mc.MapID, c.Row, c.Col, c.New-c.Old)
			}
		}
	}
	if !gained[rowA] || !gained[rowB] {
		t.Fatalf("expected restoration on both five-second visits at column %d, rows %d and %d, got %v (%v)", col, rowA, rowB, gained, p.Findings)
	}
}

// Fuel: with removal of fuel switched off, no setting makes the analysis
// take fuel away from a cell that read lean.
func TestFuelSettingsCannotRemoveFuel(t *testing.T) {
	_, cal := synth(t)
	tr := sim.DefaultTruth()
	tr.Wideband = true
	tr.FuelError = -0.07
	l := sim.NewEngine(cal, tr, 93).Drive("wb", sim.MixedDrive(4))
	if !l.Has(logdata.Lambda) {
		t.Fatal("the simulated log has no wideband channel")
	}
	for _, set := range []func(o *FuelOptions){
		func(o *FuelOptions) { o.Gain = -0.8 },
		func(o *FuelOptions) { o.MaxChange = -4 },
		func(o *FuelOptions) { o.Gain, o.MaxChange = 40, 400 },
		func(o *FuelOptions) { o.MinWeight, o.Deadband = -5, -5 },
		func(o *FuelOptions) { o.MinWeight, o.Deadband, o.Gain = 0, 0, math.NaN() },
		func(o *FuelOptions) { o.WidebandDelay = -3 },
	} {
		opt := DefaultFuelOptions()
		opt.Correct = true
		set(&opt)
		p, err := Fuel(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Settings outside their limits") {
			t.Errorf("%+v: no note about the settings", opt)
		}
		noNaN(t, "fuel", p)
		for _, mc := range p.Maps {
			for _, c := range mc.Cells {
				pc := (c.New/c.Old - 1) * 100
				if pc < 0 {
					t.Errorf("%+v: %s cell %d,%d loses fuel (%v -> %v)", opt, mc.MapID, c.Row, c.Col, c.Old, c.New)
				}
				if pc > 10+0.1 {
					t.Errorf("%+v: %s cell %d,%d gains %.1f %%, beyond the hard limit", opt, mc.MapID, c.Row, c.Col, pc)
				}
			}
		}
	}
}

// MAF curve: the direction of every change with data behind it follows the
// measured error, whatever is typed.
func TestMAFSettingsCannotReverseACorrection(t *testing.T) {
	_, cal := synth(t)
	_, c0 := synth(t)
	tr := sim.DefaultTruth()
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * (1 + plantedError(v)) }
	l := sim.NewEngine(cal, tr, 11).Drive("drive", sim.MixedDrive(4))
	bias := cal.MAFBiasValue()
	for _, set := range []func(o *MAFOptions){
		func(o *MAFOptions) { o.Gain = -1 },
		func(o *MAFOptions) { o.MaxChange = -8 },
		func(o *MAFOptions) { o.Gain, o.MaxChange = 30, 900 },
		func(o *MAFOptions) { o.MinWeight, o.Deadband = -3, -3 },
		func(o *MAFOptions) { o.Taper, o.FillGap = -2, 500 },
		func(o *MAFOptions) { o.MaxTrim, o.SettleTime = -1, -1 },
	} {
		opt := DefaultMAFOptions()
		opt.Smooth = false
		set(&opt)
		p, err := MAF(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Settings outside their limits") {
			t.Errorf("%+v: no note about the settings", opt)
		}
		noNaN(t, "maf", p)
		ev := p.Maps[0].Evidence[0]
		used := p.Options.(MAFOptions)
		if used.MaxChange < 0 || used.MaxChange > 25 || used.Gain < 0 || used.Gain > 1 {
			t.Errorf("the settings reported as used are outside the limits: %+v", used)
		}
		for _, c := range p.Maps[0].Cells {
			flow := c.Old - bias
			pc := ((c.New-bias)/flow - 1) * 100
			// The limit per pass holds for every cell, the ones moved to
			// keep the curve rising included. Stored values have two
			// decimals, which is a visible share of a very small airflow.
			if tol := math.Max(0.3, 100*0.02/flow); math.Abs(pc) > used.MaxChange+tol {
				t.Errorf("%+v: cell %d changes by %+.1f %%, beyond the limit of %v %% per pass", opt, c.Col, pc, used.MaxChange)
			}
			if strings.Contains(c.Reason, "keep the curve rising") {
				continue
			}
			if e := ev[c.Col]; e.Weight >= 20 && pc*e.Mean < 0 {
				t.Errorf("%+v: cell %d changes by %+.1f %% although the measured error there is %+.1f %%", opt, c.Col, pc, e.Mean)
			}
		}
	}
}

// A limit of zero is a legitimate setting. The result must then say that
// corrections were held back, not that nothing needed correcting.
func TestSummariesWhenALimitOfZeroHoldsEverythingBack(t *testing.T) {
	_, cal := synth(t)
	_, c0 := synth(t)

	tr := sim.DefaultTruth()
	tr.WGGain = 2.3
	bo := DefaultBoostOptions()
	bo.MaxLower, bo.MaxRaise = 0, 0
	p, err := Boost(cal, []*logdata.Log{sim.NewEngine(cal, tr, 61).Drive("boost", sim.MixedDrive(4))}, bo)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 || !strings.Contains(p.Summary, "but no cell is changed") {
		t.Errorf("boost: %d changes, summary %q", p.Changes(), p.Summary)
	}

	tr = sim.DefaultTruth()
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * (1 + plantedError(v)) }
	mo := DefaultMAFOptions()
	mo.Gain = 0
	p, err = MAF(cal, []*logdata.Log{sim.NewEngine(cal, tr, 11).Drive("drive", sim.MixedDrive(4))}, mo)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 || !strings.Contains(p.Summary, "no stored value changes") {
		t.Errorf("maf: %d changes, summary %q", p.Changes(), p.Summary)
	}

	ko := DefaultKnockOptions()
	ko.MaxChange = 0
	p, err = Knock(cal, nil, []*logdata.Log{sim.NewEngine(cal, knockTruth(c0), 31).Drive("knock", sim.MixedDrive(4))}, ko)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 || !strings.Contains(p.Summary, "set to zero") {
		t.Errorf("knock: %d changes, summary %q", p.Changes(), p.Summary)
	}

	tr = sim.DefaultTruth()
	tr.Wideband = true
	tr.FuelError = -0.07
	fo := DefaultFuelOptions()
	fo.Correct = true
	fo.MaxChange = 0
	p, err = Fuel(cal, []*logdata.Log{sim.NewEngine(cal, tr, 93).Drive("wb", sim.MixedDrive(4))}, fo)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Errorf("fuel: %d changes with a limit of zero", p.Changes())
	}
	if len(findings(p, Danger)) == 0 && !strings.Contains(p.Summary, "no stored value changes") {
		t.Errorf("fuel: summary %q", p.Summary)
	}
}
