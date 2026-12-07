package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
)

func findings(p *Proposal, sev string) []string {
	var out []string
	for _, f := range p.Findings {
		if f.Severity == sev {
			out = append(out, f.Title)
		}
	}
	return out
}

func hasFinding(fs []Finding, part string) bool {
	for _, f := range fs {
		if strings.Contains(f.Title, part) {
			return true
		}
	}
	return false
}

// knockTruth makes the engine knock 2.5° short of the original map timing in
// one region and nowhere else.
func knockTruth(c0 *model.Cal) sim.Truth {
	tr := sim.DefaultTruth()
	tr.KnockLimit = func(rpm, load float64) float64 {
		if load > 1.9 && rpm > 3800 && rpm < 5400 {
			return c0.Spark(rpm, load, 1) - 2.5
		}
		return 90
	}
	return tr
}

func TestKnockRemovesTimingWhereItKnocks(t *testing.T) {
	f, cal := synth(t)
	_, c0 := synth(t)
	tr := knockTruth(c0)
	e := sim.NewEngine(cal, tr, 31)
	l := e.Drive("knock", sim.MixedDrive(4))
	first := e.Events
	if first < 4 {
		t.Fatalf("the simulated engine only knocked %d times", first)
	}
	p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s  (%d events simulated)", p.Summary, first)
	for _, fd := range p.Findings {
		t.Logf("[%s] %s: %s", fd.Severity, fd.Title, fd.Detail)
	}
	if p.Changes() == 0 {
		t.Fatal("no timing change suggested")
	}
	base := cal.Table(model.SparkBase)
	opt := DefaultKnockOptions()
	inRegion := 0
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New >= c.Old {
				t.Errorf("%s[%d][%d]: %v -> %v is not a reduction", mc.MapID, c.Row, c.Col, c.Old, c.New)
			}
			if c.Old-c.New > opt.MaxChange+1e-9 {
				t.Errorf("%s[%d][%d]: reduction of %.1f° exceeds the per-pass limit", mc.MapID, c.Row, c.Col, c.Old-c.New)
			}
			if k := (c.Old - c.New) / opt.Step; math.Abs(k-math.Round(k)) > 1e-6 {
				t.Errorf("%s[%d][%d]: reduction of %v° is not a multiple of the %v° step", mc.MapID, c.Row, c.Col, c.Old-c.New, opt.Step)
			}
			rpm, load := base.Y[c.Row], base.X[c.Col]
			if rpm < 3200 || rpm > 6000 || load < 1.6 {
				t.Errorf("%s changed at %.0f rpm / %.2f g/rev, far from where the engine knocked", mc.MapID, rpm, load)
			} else {
				inRegion++
			}
		}
	}
	if inRegion == 0 {
		t.Error("nothing changed in the knocking region")
	}
	// Map set B must follow where it was identical.
	if len(p.Maps) < 3 {
		t.Errorf("map set B was not mirrored: %d maps in the proposal", len(p.Maps))
	}
	// Applying the suggestions over a few passes must quieten the engine.
	last := first
	for pass := 1; pass <= 4; pass++ {
		if _, err := Apply(f, p); err != nil {
			t.Fatal(err)
		}
		cal = model.Bind(f)
		e = sim.NewEngine(cal, tr, int64(40+pass))
		l = e.Drive("knock", sim.MixedDrive(4))
		last = e.Events
		if p, err = Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions()); err != nil {
			t.Fatal(err)
		}
		t.Logf("pass %d: %d knock events; next: %s", pass, last, p.Summary)
	}
	if last > first/4 {
		t.Errorf("knock events went from %d to %d; expected a clear reduction", first, last)
	}
	// Sets A and B must still be identical.
	a, b := cal.Table(model.SparkBase), cal.Table(model.SparkBaseB)
	if diffCells(a.Z, b.Z, 0) != 0 {
		t.Error("map sets A and B drifted apart")
	}
}

func TestKnockQuietEngineAndRestore(t *testing.T) {
	f, cal := synth(t)
	_, ref := synth(t)
	// No knock: nothing to do, and by default nothing is ever added.
	e := sim.NewEngine(cal, sim.DefaultTruth(), 51)
	l := e.Drive("quiet", sim.MixedDrive(3))
	p, err := Knock(cal, ref, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Fatalf("%d changes on a knock-free log", p.Changes())
	}
	// Take 2° out of a block of cells, then let the module restore it.
	base := cal.Table(model.SparkBase)
	cut := 0
	for r, rpm := range base.Y {
		for c, load := range base.X {
			if rpm >= 2400 && rpm <= 3600 && load >= 0.6 && load <= 1.0 {
				if _, err := f.Map(model.SparkBase).Set(r, c, base.Z[r][c]-2); err != nil {
					t.Fatal(err)
				}
				cut++
			}
		}
	}
	cal = model.Bind(f)
	cols := quietCell(base)
	cols[logdata.RPM], cols[logdata.Load] = konst(2800), konst(.82)
	l = knockFixtureLog("quiet", 600, cols)
	opt := DefaultKnockOptions()
	if p, err = Knock(cal, ref, []*logdata.Log{l}, opt); err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Fatal("timing was added without the restore option")
	}
	opt.Advance = true
	if p, err = Knock(cal, ref, []*logdata.Log{l}, opt); err != nil {
		t.Fatal(err)
	}
	if p.Changes() == 0 {
		t.Fatalf("restore option on, %d cells below the reference, nothing restored", cut)
	}
	rb := ref.Table(model.SparkBase)
	for _, mc := range p.Maps {
		if mc.MapID != model.SparkBase && mc.MapID != model.SparkBaseB {
			t.Errorf("unexpected map %s in a restore", mc.MapID)
			continue
		}
		for _, c := range mc.Cells {
			if c.New <= c.Old || c.New-c.Old > opt.AdvanceStep+1e-9 {
				t.Errorf("%s[%d][%d]: %v -> %v is not a restore of at most %.1f°", mc.MapID, c.Row, c.Col, c.Old, c.New, opt.AdvanceStep)
			}
			if c.New > rb.Z[c.Row][c.Col]+1e-9 {
				t.Errorf("%s[%d][%d]: %v is above the reference %v", mc.MapID, c.Row, c.Col, c.New, rb.Z[c.Row][c.Col])
			}
		}
	}
	// Without a reference nothing can be restored.
	if p, err = Knock(cal, nil, []*logdata.Log{l}, opt); err != nil || p.Changes() != 0 {
		t.Errorf("restore without a reference: %d changes, err %v", p.Changes(), err)
	}
	// A reference with other breakpoints on a spark axis: its cells are not
	// the same engine speed and load as the cells of this tune, so "no
	// further than the reference" has no meaning cell by cell. Nothing is
	// restored, and the result says why.
	for _, axis := range []string{"base_spark_map_index", "base_spark_rpm_index"} {
		fr, _ := synth(t)
		scaleAxis(t, fr, axis, 1.1)
		p, err = Knock(cal, model.Bind(fr), []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if p.Changes() != 0 {
			t.Errorf("reference with another %s: %d cells restored towards cells that mean something else", axis, p.Changes())
		}
		if f := finding(p.Findings, "Nothing restored", ""); f == nil || !strings.Contains(f.Detail, "other breakpoints") {
			t.Errorf("reference with another %s: nothing says why no timing was restored: %+v", axis, p.Findings)
		}
	}
}

func meanTrim(l *logdata.Log) float64 {
	wi, tps, rpm := l.Get(logdata.WGIntegral), l.Get(logdata.TPS), l.Get(logdata.RPM)
	var s float64
	var n int
	for i := range wi {
		if tps[i] > 95 && rpm[i] > 4000 && rpm[i] < 6200 {
			s += wi[i]
			n++
		}
	}
	return s / float64(n)
}

func TestBoostLearnsBaseDuty(t *testing.T) {
	for _, tc := range []struct {
		name string
		gain float64
		sign float64
	}{{"turbo needs more duty", 1.6, +1}, {"turbo needs less duty", 2.3, -1}} {
		f, cal := synth(t)
		tr := sim.DefaultTruth()
		tr.WGGain = tc.gain
		startingDuty := cal.WGBaseDuty(4800, 100)
		relog := func(seed int64) *logdata.Log {
			if tc.sign > 0 {
				// A steady dyno hold whose target requires the same total
				// duty on each pass. Re-measure the integral against the
				// updated base each time.
				trim := startingDuty + 8 - cal.WGBaseDuty(4800, 100)
				return monitoredBoostDrive("steady dyno", steady(cal, 60, 4800, -.5, trim), true)
			}
			return sim.NewEngine(cal, tr, seed).Drive("boost", sim.MixedDrive(4))
		}
		l := relog(61)
		start := meanTrim(l)
		if start*tc.sign < 2 {
			t.Fatalf("%s: simulated correction %.1f %% is not clearly in the expected direction", tc.name, start)
		}
		opt := DefaultBoostOptions()
		var p *Proposal
		var err error
		end := start
		for pass := 1; pass <= 5; pass++ {
			if p, err = Boost(cal, []*logdata.Log{l}, opt); err != nil {
				t.Fatal(err)
			}
			if pass == 1 {
				t.Logf("%s: %s  used %d of %d; rejected %v", tc.name, p.Summary, p.Samples.Used, p.Samples.Total, p.Samples.Rejected)
				for _, fd := range p.Findings {
					t.Logf("  [%s] %s: %s", fd.Severity, fd.Title, fd.Detail)
				}
				if p.Changes() == 0 {
					t.Fatalf("%s: no change suggested", tc.name)
				}
				if _, ok := p.Extra["byRpm"].([]BoostBin); !ok {
					t.Errorf("%s: no boost-by-rpm report", tc.name)
				}
			}
			net := 0.0
			for _, c := range p.Maps[0].Cells {
				d := c.New - c.Old
				net += d
				if d > opt.MaxRaise+0.25 || d < -opt.MaxLower-0.25 {
					t.Errorf("%s: cell %d,%d moves %+.1f, beyond the per-pass limits", tc.name, c.Row, c.Col, d)
				}
			}
			if pass == 1 && net*tc.sign <= 0 {
				t.Errorf("%s: the first pass moves duty by %+.1f in total, against the expected direction", tc.name, net)
			}
			if _, err = Apply(f, p); err != nil {
				t.Fatal(err)
			}
			cal = model.Bind(f)
			l = relog(int64(70 + pass))
			end = meanTrim(l)
			t.Logf("%s: pass %d, mean correction on boost %+.1f %%", tc.name, pass, end)
		}
		if math.Abs(end) > math.Abs(start)/2 {
			t.Errorf("%s: the ECU's correction went from %+.1f %% to %+.1f %%; expected it to shrink", tc.name, start, end)
		}
	}
}

// The simulated car of TestBoostLearnsBaseDuty, its turbo in need of more
// duty, logged as the owner's car is: the front oxygen sensor and no
// wideband. No duty is raised on a row the ECU reads from 5000 rpm on, and
// cells there that ask for more are listed as held for the lack of a
// wideband.
func TestBoostWithoutAWidebandRaisesNoDutyFrom5000RPM(t *testing.T) {
	_, cal := synth(t)
	tr := sim.DefaultTruth()
	tr.WGGain = 1.6
	l := sim.NewEngine(cal, tr, 61).Drive("boost", sim.MixedDrive(4))
	if l.Has(logdata.Lambda) || !l.Has(logdata.O2Front) {
		t.Fatal("the simulated log should hold the front oxygen sensor and no wideband")
	}
	// As the analysis is set at first, only a wideband counts: no duty is
	// raised anywhere.
	strict, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if n := gains(strict); n > 0 {
		t.Errorf("%d cell(s) gain duty on a log without a wideband, with the front sensor not set to count: %s", n, strict.Summary)
	}
	// Set to let the front sensor count below 5000 rpm, it still raises
	// none from 5000 rpm on.
	opt := DefaultBoostOptions()
	opt.NarrowbandBelow5000 = true
	p, err := Boost(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	wg := cal.Table(model.WGBase)
	high := reachesHigh(wg.Y)
	for _, c := range p.Maps[0].Cells {
		if c.New > c.Old && high[c.Row] {
			t.Errorf("duty raised at %.0f rpm and %.0f %% throttle, on a row the ECU reads from 5000 rpm on, without a wideband: %s", wg.Y[c.Row], wg.X[c.Col], c.Reason)
		}
	}
	n := 0
	for _, h := range p.Maps[0].Held {
		if high[h.Row] && whyOf(&h, "only the front oxygen sensor (a narrowband) read the mixture, on a cell the ECU reads at 5000 rpm or more") != nil {
			n++
		}
	}
	if n == 0 {
		t.Errorf("no cell from 5000 rpm on is listed as held for the lack of a wideband: %s; held: %+v", p.Summary, p.Maps[0].Held)
	}
}

func TestBoostRefusesAndReports(t *testing.T) {
	f, cal := synth(t)
	// Idle-only log: nothing to learn, no error.
	e := sim.NewEngine(cal, sim.DefaultTruth(), 81)
	l := e.Drive("idle", []sim.Segment{{Dur: 30, RPM0: 800, RPM1: 800, TPS0: 0.8, TPS1: 0.8}})
	p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
	if err != nil || p.Changes() != 0 {
		t.Fatalf("idle log: %v, %d changes", err, p.Changes())
	}
	// Boost close to the limit must be reported.
	lim := f.Map(model.BoostLimit)
	for c := 0; c < lim.Cols(); c++ {
		if _, err := lim.Set(0, c, 222); err != nil {
			t.Fatal(err)
		}
	}
	cal = model.Bind(f)
	e = sim.NewEngine(cal, sim.DefaultTruth(), 82)
	l = e.Drive("pull", sim.MixedDrive(1))
	if p, err = Boost(cal, []*logdata.Log{l}, DefaultBoostOptions()); err != nil {
		t.Fatal(err)
	}
	if !hasFinding(p.Findings, "fuel-cut limit") {
		t.Errorf("boost within reach of the limit was not reported: %v", p.Findings)
	}
	// Wastegate control off: refuse.
	f.Map("wastegate_enable").Set(0, 0, 0)
	if _, err := Boost(model.Bind(f), []*logdata.Log{l}, DefaultBoostOptions()); err == nil {
		t.Error("expected a refusal with wastegate control off")
	}
}

func TestFuelCheck(t *testing.T) {
	_, cal := synth(t)
	// Healthy engine, narrowband only: no serious findings, no changes.
	e := sim.NewEngine(cal, sim.DefaultTruth(), 91)
	l := e.Drive("ok", sim.MixedDrive(2))
	p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if d := findings(p, Danger); len(d) != 0 || p.Changes() != 0 {
		t.Errorf("healthy engine: danger findings %v, %d changes", d, p.Changes())
	}
	if !hasFinding(p.Findings, "No wideband data") {
		t.Error("expected the note about missing wideband data")
	}
	// Fuel delivery 30 % short: the narrowband sensor goes lean under load.
	tr := sim.DefaultTruth()
	tr.FuelError = -0.30
	e = sim.NewEngine(cal, tr, 92)
	l = e.Drive("lean", sim.MixedDrive(2))
	if p, err = Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions()); err != nil {
		t.Fatal(err)
	}
	if !hasFinding(p.Findings, "not rich under load") {
		t.Errorf("a grossly lean engine was not flagged: %v", p.Findings)
	}
	// Wideband, 7 % lean: evidence everywhere, changes only when asked, and
	// then only upwards and within the per-pass limit.
	tr = sim.DefaultTruth()
	tr.Wideband = true
	tr.FuelError = -0.07
	e = sim.NewEngine(cal, tr, 93)
	l = e.Drive("wb", sim.MixedDrive(4))
	opt := DefaultFuelOptions()
	if p, err = Fuel(cal, []*logdata.Log{l}, opt); err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Error("changes suggested without being asked")
	}
	fb := cal.Table(model.FuelBase)
	seen := 0
	for r := range p.Maps[0].Evidence {
		for c, ev := range p.Maps[0].Evidence[r] {
			if ev.Weight < 30 {
				continue
			}
			seen++
			// In closed loop the trims carry the whole error, about
			// +7.5 %. In power mode the simulated ECU keeps applying
			// its long-term trim, which covers part of the error, and
			// the wideband shows what is left.
			if ev.Mean < 3 || ev.Mean > 10 {
				t.Errorf("%.0f rpm / %.2f g/rev: measured error %+.1f %%, planted about +7.5", fb.Y[r], fb.X[c], ev.Mean)
			}
		}
	}
	if seen < 10 {
		t.Errorf("only %d well-covered cells", seen)
	}
	opt.Correct = true
	if p, err = Fuel(cal, []*logdata.Log{l}, opt); err != nil {
		t.Fatal(err)
	}
	if p.Changes() == 0 {
		t.Fatal("no change suggested with the option on and a wideband showing 7 % lean")
	}
	for _, c := range p.Maps[0].Cells {
		pc := (c.New/c.Old - 1) * 100
		if pc <= 0 || pc > opt.MaxChange+0.1 {
			t.Errorf("cell %d,%d changes by %+.1f %%", c.Row, c.Col, pc)
		}
	}
	// Rich engine: nothing is removed unless explicitly allowed.
	tr.FuelError = +0.07
	// A deliberately under-target, steady pull isolates the effect of
	// enabling a fuel reduction. The mixed drive also models overshoot.
	tr.WGGain = 1.0
	e = sim.NewEngine(cal, tr, 94)
	e.Noise = 0
	e.SetIAM(1)
	l = e.Drive("rich", []sim.Segment{{Dur: 40, RPM0: 4000, RPM1: 4000, TPS0: 100, TPS1: 100, Gear: 3}})
	// The in-memory engine supplies pulse width and RPM. Include the
	// injector duty a logger can compute from these independent values.
	duty := make([]float64, l.Len())
	for i, r := range l.Get(logdata.RPM) {
		duty[i] = r * l.Get(logdata.InjPW)[i] / 1200
	}
	l.Add(&logdata.Channel{Name: "simulated injector duty", Key: logdata.InjDuty, Units: "%", Data: duty})
	if p, err = Fuel(cal, []*logdata.Log{l}, opt); err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Errorf("%d cells would lose fuel without the option", p.Changes())
	}
	opt.AllowLeaner = true
	if p, err = Fuel(cal, []*logdata.Log{l}, opt); err != nil {
		t.Fatal(err)
	}
	if p.Changes() == 0 {
		reasons := map[string]int{}
		for _, row := range p.Maps[0].Evidence {
			for _, cell := range row {
				if cell.Weight > 0 {
					reasons[cell.Hold]++
				}
			}
		}
		t.Errorf("no change with fuel removal allowed and a rich engine: %v", reasons)
	}
}

func TestLint(t *testing.T) {
	f, cal := synth(t)
	_, ref := synth(t)
	// The synthetic tune must always be flagged as demonstration data.
	base := Lint(cal, ref)
	if !hasFinding(base, "Demonstration data") {
		t.Fatal("the synthetic tune was not flagged")
	}
	for _, fd := range base {
		if fd.Severity != Info && fd.Title != "Demonstration data" {
			t.Errorf("unchanged tune: unexpected finding [%s] %s: %s", fd.Severity, fd.Title, fd.Detail)
		}
	}
	if !hasFinding(Lint(cal, nil), "No reference tune") {
		t.Error("expected a note when no reference is loaded")
	}
	set := func(id string, r, c int, v float64) {
		t.Helper()
		if _, err := f.Map(id).Set(r, c, v); err != nil {
			t.Fatal(err)
		}
	}
	// Changes that must each be noticed.
	sb := cal.Table(model.SparkBase)
	hr, hc := len(sb.Y)-6, len(sb.X)-3 // a high-load cell
	set(model.SparkBase, hr, hc, sb.Z[hr][hc]+4)
	set(model.SparkBase, hr-2, hc, sb.Z[hr-2][hc]-3) // retarded in set A only
	pe := cal.Table(model.PEInitial)
	pr, pc := len(pe.Y)-5, len(pe.X)-2
	set(model.PEInitial, pr, pc, pe.Z[pr][pc]+0.05)
	bl := cal.Table(model.BoostLimit)
	for c := range bl.Z[0] {
		set(model.BoostLimit, 0, c, bl.Z[0][c]+15)
	}
	set("learning_enable", 0, 0, 0)
	set(model.IAMInit, 0, 0, 1)
	rl := cal.Table(model.RevLimit)
	for c := range rl.Z[0] {
		set(model.RevLimit, 0, c, rl.Z[0][c]+300)
	}
	bt := cal.Table(model.BoostTarget)
	set(model.BoostTarget, len(bt.Y)-3, len(bt.X)-1, bt.Z[len(bt.Y)-3][len(bt.X)-1]+25)
	fs := Lint(model.Bind(f), ref)
	for _, want := range []string{"More ignition advance", "Leaner power-mode target", "Boost limit raised", "Learning switched off", "Higher starting IAM", "Rev limit raised", "Higher boost target", "Variant map left behind"} {
		if !hasFinding(fs, want) {
			t.Errorf("missing finding %q", want)
		}
	}
	sev := map[string]string{}
	for _, fd := range fs {
		sev[fd.Title] = fd.Severity
	}
	for _, title := range []string{"More ignition advance than the reference", "Leaner power-mode target than the reference", "Learning switched off", "Higher boost target than the reference"} {
		if sev[title] != Danger {
			t.Errorf("%q should be a danger finding, got %q", title, sev[title])
		}
	}
	// A MAF curve that goes backwards.
	f2, _ := synth(t)
	m := f2.Map(model.MAFScale)
	if _, err := m.Set(0, 30, m.Value(0, 29)-1); err != nil {
		t.Fatal(err)
	}
	if !hasFinding(Lint(model.Bind(f2), ref), "MAF curve goes backwards") {
		t.Error("a MAF curve that falls was not flagged")
	}
}

func TestProject(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	e := sim.NewEngine(cur, sim.DefaultTruth(), 101)
	l := e.Drive("drive", sim.MixedDrive(2))
	// Draft: MAF reads 5 % more air from 2.0 V up, and 2° less base spark
	// everywhere above 1.2 g/rev.
	fd := fc.Clone()
	mt := cur.Table(model.MAFScale)
	bias := cur.MAFBiasValue()
	for i, v := range mt.X {
		if v >= 2.0 {
			if _, err := fd.Map(model.MAFScale).Set(0, i, (mt.Z[0][i]-bias)*1.05+bias); err != nil {
				t.Fatal(err)
			}
		}
	}
	sb := cur.Table(model.SparkBase)
	for r := range sb.Y {
		for c, load := range sb.X {
			if load >= 1.2 {
				fd.Map(model.SparkBase).Set(r, c, sb.Z[r][c]-2)
			}
		}
	}
	draft := model.Bind(fd)
	p, err := Project(l, map[string]*model.Cal{TuneCurrent: cur, TuneDraft: draft, TuneReference: ref})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Tunes) != 3 || len(p.Time) != l.Len() {
		t.Fatalf("tunes %v, %d samples", p.Tunes, len(p.Time))
	}
	volts := l.Get(logdata.MAFVolts)
	air, load, spark, fuel := p.Series["airflow"], p.Series["load"], p.Series["spark"], p.Series["fuel"]
	checked := 0
	for i := range p.Time {
		if math.IsNaN(air[TuneDraft][i]) || volts[i] < 2.1 || volts[i] > 4.4 {
			continue
		}
		checked++
		if r := air[TuneDraft][i] / air[TuneCurrent][i]; math.Abs(r-1.05) > 0.003 {
			t.Fatalf("sample %d: airflow ratio %.4f at %.2f V, want 1.05", i, r, volts[i])
		}
		if air[TuneReference][i] != air[TuneCurrent][i] {
			t.Fatalf("sample %d: reference and current airflow differ", i)
		}
		if load[TuneDraft][i] < load[TuneCurrent][i]-1e-9 {
			t.Fatalf("sample %d: more air but less load", i)
		}
		if load[TuneCurrent][i] >= 1.4 && spark[TuneDraft][i] > spark[TuneCurrent][i]-1.5 {
			t.Fatalf("sample %d: spark %.1f vs %.1f at load %.2f; expected about 2° less", i, spark[TuneDraft][i], spark[TuneCurrent][i], load[TuneCurrent][i])
		}
		if fuel[TuneCurrent][i] != 0 && !math.IsNaN(fuel[TuneCurrent][i]) {
			t.Fatalf("sample %d: the current tune differs from itself", i)
		}
	}
	if checked < 500 {
		t.Fatalf("only %d samples checked", checked)
	}
	var sparkStat, airStat *DeltaStat
	for i := range p.Stats {
		s := &p.Stats[i]
		if s.Against == TuneCurrent && s.Key == "spark" {
			sparkStat = s
		}
		if s.Against == TuneCurrent && s.Key == "airflow" {
			airStat = s
		}
	}
	if sparkStat == nil || airStat == nil {
		t.Fatal("statistics missing")
	}
	if sparkStat.Min > -1.5 || sparkStat.Max > 0.6 || sparkStat.Changed <= 0 {
		t.Errorf("spark statistics %+v", *sparkStat)
	}
	if airStat.Max < 5 || airStat.Min < -1e-9 {
		t.Errorf("airflow statistics %+v", *airStat)
	}
	// A tune with a MAF limit of 0 is projected with the limit as it
	// stands, and a note says so and that the other reading is possible.
	fz := fd.Clone()
	setCell(t, fz, model.MAFLimit, 0, 0, 0)
	pz, err := Project(l, map[string]*model.Cal{TuneCurrent: cur, TuneDraft: model.Bind(fz), TuneReference: ref})
	if err != nil {
		t.Fatal(err)
	}
	zeroNote := ""
	for _, n := range pz.Notes {
		if strings.Contains(n, "MAF limit of 0") {
			zeroNote = n
		}
	}
	if !strings.Contains(zeroNote, "held in the draft tune.") || !strings.Contains(zeroNote, "This program does not know which.") {
		t.Errorf("a draft with a MAF limit of 0: the note about it is %q; all notes: %q", zeroNote, pz.Notes)
	}
	for i, v := range pz.Series["airflow"][TuneDraft] {
		if !math.IsNaN(v) && v != 0 {
			t.Fatalf("sample %d: a MAF limit of 0 applied as it stands leaves %v g/s", i, v)
		}
	}
	for _, n := range p.Notes {
		if strings.Contains(n, "MAF limit of 0") {
			t.Errorf("a note about a MAF limit of 0 where no tune holds one: %s", n)
		}
	}
	// Without MAF voltage the projection falls back to the logged airflow.
	l2 := &logdata.Log{Name: "no volts", Time: l.Time, Gap: l.Gap}
	for _, k := range []string{logdata.RPM, logdata.TPS, logdata.MAF, logdata.Load, logdata.IAM} {
		ch := *l.Channel(k)
		l2.Add(&ch)
	}
	p2, err := Project(l2, map[string]*model.Cal{TuneCurrent: cur, TuneDraft: draft})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Notes) == 0 {
		t.Error("expected a note about the missing MAF voltage")
	}
	n := 0
	for i := range p2.Time {
		a, b := p2.Series["airflow"][TuneDraft][i], p2.Series["airflow"][TuneCurrent][i]
		if math.IsNaN(a) || b < 30 || b > 150 {
			continue
		}
		n++
		if math.Abs(a/b-1.05) > 0.01 {
			t.Fatalf("sample %d: airflow ratio %.4f without logged voltage", i, a/b)
		}
	}
	if n < 100 {
		t.Errorf("only %d samples checked without voltage", n)
	}
}
