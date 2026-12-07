package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

func synth(t *testing.T) (*tune.File, *model.Cal) {
	t.Helper()
	f, err := tune.Parse(sim.Tune(sim.TuneOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	return f, model.Bind(f)
}

// plantedError is the MAF error hidden in the simulated sensor, as a
// fraction of airflow at each voltage.
func plantedError(v float64) float64 {
	switch {
	case v < 1.9:
		return 0.06
	case v < 2.1:
		return 0.06 - (v-1.9)/0.2*0.11
	case v < 3.1:
		return -0.05
	case v < 3.3:
		return -0.05 + (v-3.1)/0.2*0.08
	}
	return 0.03
}

func TestMAFRecoversPlantedError(t *testing.T) {
	_, cal := synth(t)
	_, c0 := synth(t)
	tr := sim.DefaultTruth()
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * (1 + plantedError(v)) }
	e := sim.NewEngine(cal, tr, 11)
	l := e.Drive("drive", sim.MixedDrive(4))
	p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s  used %d of %d; rejected %v", p.Summary, p.Samples.Used, p.Samples.Total, p.Samples.Rejected)
	mc := p.Maps[0]
	if len(mc.Cells) < 8 {
		t.Fatalf("only %d cells changed", len(mc.Cells))
	}
	for _, c := range mc.Cells {
		if math.IsNaN(c.New) || math.IsInf(c.New, 0) {
			t.Fatalf("cell %d: suggested value %v", c.Col, c.New)
		}
	}
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	checked := 0
	for _, c := range mc.Cells {
		ev := mc.Evidence[0][c.Col]
		if ev.Weight < 40 {
			continue // sparse or tapered cells are not held to the tight tolerance
		}
		v := tbl.X[c.Col]
		got := (c.New-bias)/(c.Old-bias) - 1
		want := plantedError(v)
		// Near the steps of the planted error the neighbours blur it.
		tol := 0.02
		if (v > 1.7 && v < 2.3) || (v > 2.9 && v < 3.5) {
			tol = 0.045
		}
		if math.IsNaN(got) || math.Abs(got-want) > tol {
			t.Errorf("%.2f V: correction %+.3f, planted %+.3f (weight %.0f)", v, got, want, ev.Weight)
		}
		checked++
	}
	if checked < 6 {
		t.Errorf("only %d well-supported cells", checked)
	}
	// Without a wideband nothing may be learned from power mode.
	if p.Samples.Rejected["power mode (open loop)"] == 0 {
		t.Error("expected power-mode samples to be rejected without a wideband")
	}
	for _, f := range p.Findings {
		if strings.Contains(f.Title, "Wideband") {
			t.Error("wideband finding without a wideband channel")
		}
	}
}

func TestMAFIterationConverges(t *testing.T) {
	f, cal := synth(t)
	_, c0 := synth(t)
	tr := sim.DefaultTruth()
	tr.Wideband = true
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * (1 + plantedError(v)) }
	// Convergence is judged where the logs gave the module something to work
	// with; cells the drive never dwelt on must simply be left alone.
	tbl := cal.Table(model.MAFScale)
	seen := make([]bool, len(tbl.X))
	eligible := make([]bool, len(tbl.X))
	worst := func(c *model.Cal, only []bool) float64 {
		w := 0.0
		for i, v := range tbl.X {
			if only != nil && !only[i] {
				continue
			}
			if a := c.Airflow(v); a > 0 && v >= 1.2 && v <= 4.3 {
				w = math.Max(w, math.Abs(tr.Airflow(v)/a-1))
			}
		}
		return w
	}
	start := worst(cal, nil)
	before := append([]float64(nil), tbl.Z[0]...)
	gapNoted := false
	for pass := 1; pass <= 3; pass++ {
		e := sim.NewEngine(cal, tr, int64(20+pass))
		l := e.Drive("drive", sim.MixedDrive(4))
		opt := DefaultMAFOptions()
		p, err := MAF(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		for i, ev := range p.Maps[0].Evidence[0] {
			seen[i] = seen[i] || ev.Weight >= 2*opt.MinWeight
			eligible[i] = eligible[i] || ev.Weight >= 2*opt.MinWeight && ev.Hold == ""
		}
		for _, fd := range p.Findings {
			gapNoted = gapNoted || strings.Contains(fd.Title, "Gap in the logged range")
		}
		ch, err := Apply(f, p)
		if err != nil {
			t.Fatal(err)
		}
		cal = model.Bind(f)
		t.Logf("pass %d: %d cells written, worst remaining error %.1f %% where eligible, %.1f %% anywhere  (%s)", pass, len(ch), worst(cal, eligible)*100, worst(cal, nil)*100, p.Summary)
		if cal.Table(model.MAFScale) == nil {
			t.Fatal("MAF curve became unusable (not monotonic?)")
		}
	}
	if count(eligible) < 8 {
		t.Fatalf("only %d protected cells with enough measurements for convergence", count(eligible))
	}
	if end := worst(cal, eligible); end > 0.02 || end > start/2 {
		t.Errorf("worst error on eligible cells went from %.1f %% to %.1f %%", start*100, end*100)
	}
	if end := worst(cal, nil); end > start+1e-9 {
		t.Errorf("the curve got worse somewhere: worst error %.1f %% -> %.1f %%", start*100, end*100)
	}
	// Cells far from any data must be untouched.
	after := cal.Table(model.MAFScale).Z[0]
	for i := range after {
		near := false
		for j := i - 3; j <= i+3; j++ {
			near = near || (j >= 0 && j < len(seen) && seen[j])
		}
		if !near && after[i] != before[i] {
			t.Errorf("%.2f V changed (%v -> %v) although nothing was logged near it", tbl.X[i], before[i], after[i])
		}
	}
	if !gapNoted {
		t.Log("note: the simulated drive covered the whole range (no gap finding)")
	}
	// A further pass on the corrected tune should find little to do.
	e := sim.NewEngine(cal, tr, 99)
	l := e.Drive("drive", sim.MixedDrive(4))
	p, _ := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	for _, c := range p.Maps[0].Cells {
		if pc := math.Abs((c.New-16.5)/(c.Old-16.5) - 1); pc > 0.03 {
			t.Errorf("cell %d still wants %.1f %% after convergence", c.Col, pc*100)
		}
	}
}

func TestMAFGuards(t *testing.T) {
	f, cal := synth(t)
	tr := sim.DefaultTruth()
	_, c0 := synth(t)
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * 1.05 }

	// A cold engine must contribute nothing.
	e := sim.NewEngine(cal, tr, 5)
	e.SetCold(20)
	l := e.Drive("cold", sim.MixedDrive(1))
	p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if p.Samples.Used != 0 || p.Changes() != 0 || p.Samples.Rejected["engine not warm"] == 0 {
		t.Errorf("cold log: used %d, changes %d, rejected %v", p.Samples.Used, p.Changes(), p.Samples.Rejected)
	}

	// Speed density in use: refuse.
	if _, err := f.Map("sd_blend_ratio").Set(0, 3, 50); err != nil {
		t.Fatal(err)
	}
	if _, err := MAF(model.Bind(f), []*logdata.Log{l}, DefaultMAFOptions()); err == nil {
		t.Error("expected a refusal with speed density blended in")
	}
	f.Map("sd_blend_ratio").Set(0, 3, 0)

	// Closed loop switched off: refuse.
	f.Map("stft_enable").Set(0, 0, 0)
	if _, err := MAF(model.Bind(f), []*logdata.Log{l}, DefaultMAFOptions()); err == nil {
		t.Error("expected a refusal with short-term trim disabled")
	}
	f.Map("stft_enable").Set(0, 0, 1)

	// The per-pass limit holds even for a large error.
	_, cal = synth(t)
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * 1.20 }
	e = sim.NewEngine(cal, tr, 6)
	l = e.Drive("big", sim.MixedDrive(3))
	opt := DefaultMAFOptions()
	p, err = MAF(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() == 0 {
		t.Fatal("no changes for a 20 % error")
	}
	for _, c := range p.Maps[0].Cells {
		if pc := ((c.New-16.5)/(c.Old-16.5) - 1) * 100; pc > opt.MaxChange+0.3 {
			t.Errorf("cell %d changes by %.1f %%, above the %.0f %% limit", c.Col, pc, opt.MaxChange)
		}
	}
	found := false
	for _, fd := range p.Findings {
		found = found || strings.Contains(fd.Title, "Per-pass limit")
	}
	if !found {
		t.Error("expected a finding about the per-pass limit")
	}
}

func TestMAFKeepsCurveRising(t *testing.T) {
	f, cal := synth(t)
	// Hand-made log: strong negative error on one stretch of the curve only,
	// which on its own would push those cells below their neighbours.
	l := &logdata.Log{Name: "hand"}
	var tm, v, st, lt, ect, rpm, tps, lam []float64
	for i := 0; i < 4000; i++ {
		tm = append(tm, float64(i)*0.1)
		volt := 2.40 + 0.08*float64(i%2)
		v = append(v, volt)
		st = append(st, -24+0.5*math.Sin(float64(i)))
		lt = append(lt, 0)
		ect = append(ect, 90)
		rpm = append(rpm, 2500)
		tps = append(tps, 12)
		lam = append(lam, 1)
	}
	l.Time, l.Gap = tm, make([]bool, len(tm))
	for k, d := range map[string][]float64{logdata.MAFVolts: v, logdata.STFT: st, logdata.LTFT: lt, logdata.ECT: ect, logdata.RPM: rpm, logdata.TPS: tps, logdata.LambdaTarget: lam} {
		l.Add(&logdata.Channel{Name: k, Key: k, Data: d})
	}
	opt := DefaultMAFOptions()
	opt.MaxChange = 24
	opt.Taper = 0
	opt.Smooth = false
	p, err := MAF(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(p.Findings, "Curve adjusted to stay monotonic") {
		t.Fatal("the log did not provoke the adjustment this test is about")
	}
	// Moving cells to keep the curve rising must not take any of them
	// further than the limit per pass.
	bias := cal.MAFBiasValue()
	for _, c := range p.Maps[0].Cells {
		flow := c.Old - bias
		pc := ((c.New-bias)/flow - 1) * 100
		if tol := math.Max(0.3, 100*0.02/flow); math.Abs(pc) > opt.MaxChange+tol {
			t.Errorf("cell %d changes by %+.1f %%, beyond the limit of %v %% per pass (%s)", c.Col, pc, opt.MaxChange, c.Reason)
		}
	}
	if _, err := Apply(f, p); err != nil {
		t.Fatal(err)
	}
	if model.Bind(f).Table(model.MAFScale) == nil {
		t.Fatal("the proposal broke the curve's monotonicity")
	}
}

// Smoothing evens out noise; it does not overrule a cell. A cell with enough
// data of its own showing that airflow reads low must not be given less
// airflow because the cell next to it has far more data showing the opposite.
func TestMAFSmoothingKeepsToTheCellsOwnData(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const heavy, light = 30, 31
	nH, nL := 4000, 60
	l := handLog("hand", nH+nL, map[string]func(int) float64{
		logdata.MAFVolts: func(i int) float64 {
			if i < nH {
				return tbl.X[heavy]
			}
			return tbl.X[light]
		},
		logdata.STFT: func(i int) float64 {
			if i < nH {
				return -10 + 0.5*math.Sin(float64(i))
			}
			return +4 + 0.5*math.Sin(float64(i))
		},
		logdata.LTFT:         konst(0),
		logdata.ECT:          konst(90),
		logdata.RPM:          konst(2500),
		logdata.TPS:          konst(12),
		logdata.LambdaTarget: konst(1),
	})
	for _, smooth := range []bool{true, false} {
		opt := DefaultMAFOptions()
		opt.Smooth = smooth
		p, err := MAF(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		ev := p.Maps[0].Evidence[0]
		if ev[light].Weight < opt.MinWeight || ev[light].Mean < 3.4 || ev[light].Mean > 4.6 {
			t.Fatalf("the light cell does not hold the data the test planted: %+v", ev[light])
		}
		var got *CellChange
		for i, c := range p.Maps[0].Cells {
			if c.Col == light {
				got = &p.Maps[0].Cells[i]
			}
		}
		if got == nil {
			t.Fatalf("smooth %v: the cell whose data shows %+.1f %% is left unchanged", smooth, ev[light].Mean)
		}
		pc := ((got.New-bias)/(got.Old-bias) - 1) * 100
		if pc < ev[light].Mean-smoothReach-0.3 || pc > ev[light].Mean+smoothReach+0.3 {
			t.Errorf("smooth %v: airflow changes by %+.2f %% where the cell's own data shows %+.1f %%", smooth, pc, ev[light].Mean)
		}
		if !strings.Contains(got.Reason, fmt.Sprintf("%+.1f %%", ev[light].Mean)) {
			t.Errorf("smooth %v: the reason does not give the cell's own data: %s", smooth, got.Reason)
		}
		if smooth && math.Abs(pc-ev[light].Mean) > 0.3 && !strings.Contains(got.Reason, "evened out") {
			t.Errorf("the value was moved by smoothing and the reason does not say so: %s", got.Reason)
		}
		if !hasFinding(p.Findings, "Neighbouring cells disagree") {
			t.Errorf("smooth %v: two neighbouring cells 14 %% apart go unmentioned: %v", smooth, p.Findings)
		}
	}
}

// In power mode the airflow error is worked out with and without the
// long-term trim, and the result that reads more air is used. A wideband
// reading leaner than commanded never ends in less airflow.
func TestMAFPowerModeNeverGoesAgainstTheWideband(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	cell := len(tbl.X) - 8
	if tbl.Z[0][cell]-bias <= 0 {
		t.Fatal("the test cell has no airflow")
	}
	run := func(ratio, ltft float64) (float64, float64, bool) {
		t.Helper()
		l := nominalMixtureLog("wb", 400, map[string]func(int) float64{
			logdata.MAFVolts:     konst(tbl.X[cell]),
			logdata.RPM:          konst(4500),
			logdata.Load:         konst(2.0),
			logdata.TPS:          konst(100),
			logdata.ECT:          konst(90),
			logdata.STFT:         konst(0),
			logdata.LTFT:         konst(ltft),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda:       konst(0.80 * ratio),
		})
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Wideband data used") {
			t.Fatalf("the wideband samples were not used: %v, rejected %v", p.Findings, p.Samples.Rejected)
		}
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				return p.Maps[0].Evidence[0][cell].Mean, ((c.New-bias)/(c.Old-bias) - 1) * 100, true
			}
		}
		return p.Maps[0].Evidence[0][cell].Mean, 0, false
	}
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.3 }
	// 5 % leaner than commanded while the trim takes 8 % out: with the trim
	// taken out the figure is -3.4 %. More air, not less.
	if ev, pc, ok := run(1.05, -8); !near(ev, 5) || !ok || !near(pc, 5) {
		t.Errorf("lean 5 %%, trim -8 %%: evidence %+.2f, change %+.2f %% (%v)", ev, pc, ok)
	}
	// 4 % leaner while the trim adds 3.4 %: with the trim taken out, 7.5 %.
	if ev, pc, ok := run(1.04, 3.4); !near(ev, 7.5) || !ok || !near(pc, 7.5) {
		t.Errorf("lean 4 %%, trim +3.4 %%: evidence %+.2f, change %+.2f %% (%v)", ev, pc, ok)
	}
	// 5 % richer while the trim adds 6 %: with the trim taken out it is on
	// target, so no air is taken out.
	if ev, pc, ok := run(0.95, 6); ok || !near(ev, 0.7) {
		t.Errorf("rich 5 %%, trim +6 %%: evidence %+.2f, change %+.2f %% (%v)", ev, pc, ok)
	}
	// 5 % richer while the trim takes 8 % out: rich both ways, and the
	// smaller figure, the measured one, is used.
	if ev, pc, ok := run(0.95, -8); !near(ev, -5) || !ok || !near(pc, -5) {
		t.Errorf("rich 5 %%, trim -8 %%: evidence %+.2f, change %+.2f %% (%v)", ev, pc, ok)
	}
}

// The curve is kept rising whatever the rest of the current curve looks like.
// Two equal points anywhere used to switch the repair off for the whole
// curve. And the repair only ever raises a point: it never takes airflow out
// of a cell that had no data asking for it.
func TestMAFKeepsCurveRisingBesideAFlatPair(t *testing.T) {
	stretch := func() *logdata.Log {
		// A strong negative error at 3.52 V and 3.60 V only.
		return handLog("hand", 4000, map[string]func(int) float64{
			logdata.MAFVolts:     func(i int) float64 { return 3.52 + 0.08*float64(i%2) },
			logdata.STFT:         func(i int) float64 { return -9 + 0.5*math.Sin(float64(i)) },
			logdata.LTFT:         konst(0),
			logdata.ECT:          konst(90),
			logdata.RPM:          konst(2500),
			logdata.TPS:          konst(12),
			logdata.LambdaTarget: konst(1),
		})
	}
	for _, tc := range []struct {
		name string
		a, b int // cell b is set to the value of cell a; a < 0 leaves the curve alone
	}{
		{"untouched curve", -1, -1},
		{"flat pair at the top", 62, 63},
		{"flat pair at the bottom", 0, 1},
	} {
		f, _ := synth(t)
		if tc.a >= 0 {
			setCell(t, f, model.MAFScale, 0, tc.b, f.Map(model.MAFScale).Value(0, tc.a))
		}
		cal := model.Bind(f)
		tbl := cal.Table(model.MAFScale)
		if tbl == nil {
			t.Fatalf("%s: the curve is not usable", tc.name)
		}
		p, err := MAF(cal, []*logdata.Log{stretch()}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Curve adjusted to stay monotonic") {
			t.Errorf("%s: the log did not provoke the adjustment: %s", tc.name, p.Summary)
		}
		newV := append([]float64(nil), tbl.Z[0]...)
		touched := map[int]bool{}
		for _, c := range p.Maps[0].Cells {
			newV[c.Col], touched[c.Col] = c.New, true
			if c.Col != 44 && c.Col != 45 && c.New < c.Old {
				t.Errorf("%s: cell %d at %.2f V had no data and loses airflow: %v -> %v (%s)", tc.name, c.Col, tbl.X[c.Col], c.Old, c.New, c.Reason)
			}
		}
		if !touched[44] || !touched[45] {
			t.Fatalf("%s: the cells at 3.52 V and 3.60 V were expected to change, got %v", tc.name, touched)
		}
		for i := 1; i < len(newV); i++ {
			if newV[i] < newV[i-1] {
				t.Errorf("%s: the suggested curve falls from %.2f g/s at %.2f V to %.2f g/s at %.2f V", tc.name, newV[i-1], tbl.X[i-1], newV[i], tbl.X[i])
			}
		}
		if _, err := Apply(f, p); err != nil {
			t.Fatal(err)
		}
		if hasFinding(Lint(model.Bind(f), nil), "MAF curve goes backwards") {
			t.Errorf("%s: the checks find a falling curve in the result", tc.name)
		}
	}
}

// The same MAF voltage is crossed in closed loop (high engine speed, light
// load) and in power mode (lower engine speed, full throttle). A cell must
// not lose airflow against its own power-mode data, however many closed-loop
// samples it has.
func TestMAFCellFollowsItsPowerModeData(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const cell, nClosed, nOpen = 38, 300, 40
	mixed := func(stft, lamT, lam float64) *logdata.Log {
		split := func(a, b float64) func(int) float64 {
			return func(i int) float64 {
				if i < nClosed {
					return a
				}
				return b
			}
		}
		return nominalMixtureLog("mixed", nClosed+nOpen, map[string]func(int) float64{
			logdata.MAFVolts: konst(tbl.X[cell]),
			logdata.RPM:      split(4400, 2800),
			logdata.TPS:      split(22, 100),
			logdata.ECT:      konst(90),
			logdata.STFT: func(i int) float64 {
				if i < nClosed {
					return stft + 0.5*math.Sin(float64(i))
				}
				return 0
			},
			logdata.LTFT:         konst(0),
			logdata.LambdaTarget: split(1, lamT),
			logdata.Lambda:       split(1, lam),
		})
	}
	change := func(p *Proposal) (pc float64, reason string) {
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				return ((c.New-bias)/(c.Old-bias) - 1) * 100, c.Reason
			}
		}
		return 0, ""
	}
	run := func(l *logdata.Log) *Proposal {
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Wideband data used") {
			t.Fatal("the power-mode samples were not used")
		}
		return p
	}
	const clash = "Closed-loop and power-mode data disagree"

	// Closed loop -6 %, wideband 5 % leaner than commanded: left alone.
	p := run(mixed(-6, 0.80, 0.84))
	if pc, reason := change(p); pc != 0 {
		t.Errorf("wideband lean in power mode, cell changes by %+.1f %% (%s)", pc, reason)
	}
	if !hasFinding(p.Findings, clash) || !strings.Contains(p.Summary, "left alone") {
		t.Errorf("the disagreement is not reported: %s / %v", p.Summary, findings(p, Warn))
	}

	// Closed loop -6 %, wideband 2 % richer than commanded: no further than
	// the wideband goes, and the reason gives both figures.
	p = run(mixed(-6, 0.80, 0.784))
	pc, reason := change(p)
	if pc > -1.5 || pc < -2.5 {
		t.Errorf("wideband 2 %% rich in power mode, cell changes by %+.1f %% (%s)", pc, reason)
	}
	if !strings.Contains(reason, "closed loop -6.0 %") || !strings.Contains(reason, "power mode -2.0 %") || !strings.Contains(reason, "held at") {
		t.Errorf("reason: %s", reason)
	}
	if !hasFinding(p.Findings, clash) {
		t.Error("the disagreement is not reported")
	}

	// Both ask for less airflow by about the same: pooled as before.
	p = run(mixed(-6, 0.80, 0.752))
	if pc, reason := change(p); pc > -5.5 || pc < -6.5 {
		t.Errorf("both at -6 %%, cell changes by %+.1f %% (%s)", pc, reason)
	}
	if hasFinding(p.Findings, clash) {
		t.Error("agreement reported as a disagreement")
	}

	// Closed loop asks for more airflow, the wideband for less: adding
	// airflow is the rich side and stays.
	p = run(mixed(6, 0.80, 0.76))
	if pc, reason := change(p); pc < 3 {
		t.Errorf("closed loop +6 %%, cell changes by %+.1f %% (%s)", pc, reason)
	}
}

// A wideband that reads leaner in power mode than "Ignore trims beyond" lets
// through cannot size a correction, but it must not be dropped either: the
// cell it falls on keeps its airflow, and the reading is reported as what it
// is. Before the fix such samples were thrown away as implausible, and the
// closed-loop trims then took airflow out exactly where the wideband read
// leanest.
func TestMAFVeryLeanPowerModeSamplesHoldTheCell(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const cell, nClosed, nOpen = 38, 300, 40
	// nClosed closed-loop rows with the given trim, then nOpen power-mode
	// rows; lam gives the wideband reading of each of those.
	mixed := func(volts func(i int) float64, stft, lamT float64, lam func(k int) float64) *logdata.Log {
		split := func(a, b float64) func(int) float64 {
			return func(i int) float64 {
				if i < nClosed {
					return a
				}
				return b
			}
		}
		return nominalMixtureLog("mixed", nClosed+nOpen, map[string]func(int) float64{
			logdata.MAFVolts: volts,
			logdata.RPM:      split(4400, 2800),
			logdata.TPS:      split(22, 100),
			logdata.ECT:      konst(90),
			logdata.STFT: func(i int) float64 {
				if i < nClosed {
					return stft + 0.5*math.Sin(float64(i))
				}
				return 0
			},
			logdata.LTFT:         konst(0),
			logdata.LambdaTarget: split(1, lamT),
			logdata.Lambda: func(i int) float64 {
				if i < nClosed {
					return 1
				}
				return lam(i - nClosed)
			},
		})
	}
	change := func(p *Proposal, col int) float64 {
		for _, c := range p.Maps[0].Cells {
			if c.Col == col {
				return ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		return 0
	}
	severity := func(p *Proposal, title string) string {
		for _, f := range p.Findings {
			if f.Title == title {
				return f.Severity
			}
		}
		return ""
	}
	const title = "Wideband read very lean in power mode"
	const label = "power mode, leaner than the limit for trims"
	onCell := konst(tbl.X[cell])

	for _, tc := range []struct {
		name          string
		maxTrim, lean float64 // the limit, and wideband over commanded
		stft          float64
		want          string // severity of the warning
	}{
		{"30 % lean with the default limit", 25, 1.30, -6, Danger},
		{"12 % lean with the limit at 10 %", 10, 1.12, -6, Warn},
		{"6 % lean with the limit at its lowest", 5, 1.06, -4, Warn},
		{"16 % lean with the limit at 10 %", 10, 1.16, -6, Danger},
	} {
		opt := DefaultMAFOptions()
		opt.MaxTrim = tc.maxTrim
		p, err := MAF(cal, []*logdata.Log{mixed(onCell, tc.stft, 0.80, konst(0.80*tc.lean))}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if pc := change(p, cell); pc != 0 {
			t.Errorf("%s: the cell changes by %+.1f %% although its power-mode samples read lean", tc.name, pc)
		}
		if got := severity(p, title); got != tc.want {
			t.Errorf("%s: warning %q, want %q; findings %v", tc.name, got, tc.want, p.Findings)
		}
		if p.Samples.Rejected[label] == 0 || p.Samples.Rejected["implausible reading"] != 0 {
			t.Errorf("%s: left out as %v", tc.name, p.Samples.Rejected)
		}
		if !strings.Contains(p.Summary, "lean in power mode") || !strings.Contains(p.Summary, "left alone") {
			t.Errorf("%s: summary %q", tc.name, p.Summary)
		}
		for _, f := range p.Findings {
			if f.Title == title && !strings.Contains(f.Detail, fmt.Sprintf("lambda %.2f against 0.80 commanded", 0.80*tc.lean)) {
				t.Errorf("%s: the warning does not give the reading: %s", tc.name, f.Detail)
			}
		}
	}

	// One very lean reading among power-mode samples that read rich: the
	// cell still keeps its airflow. (A sample is judged by the leaner of
	// the two readings around its moment, so the reading is not halved by
	// the rich one next to it.)
	one := func(k int) float64 {
		if k == nOpen/2 {
			return 0.80 * 1.30
		}
		return 0.80 * 0.97
	}
	p, err := MAF(cal, []*logdata.Log{mixed(onCell, -6, 0.80, one)}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if pc := change(p, cell); pc != 0 {
		t.Errorf("a very lean moment: the cell changes by %+.1f %%", pc)
	}
	if severity(p, title) != Danger {
		t.Errorf("a very lean moment: findings %v", p.Findings)
	}

	// A very lean sample between two points of the curve holds both.
	between := func(i int) float64 {
		if i >= nClosed {
			return (tbl.X[cell] + tbl.X[cell+1]) / 2
		}
		if i%2 == 0 {
			return tbl.X[cell]
		}
		return tbl.X[cell+1]
	}
	p, err = MAF(cal, []*logdata.Log{mixed(between, -6, 0.80, konst(0.80*1.30))}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []int{cell, cell + 1} {
		if pc := change(p, c); pc < 0 {
			t.Errorf("very lean between two points: point %d loses %.1f %% airflow", c, -pc)
		}
	}

	// Very rich beyond the limit is still left out as implausible and holds
	// nothing: it does not speak against taking airflow out.
	p, err = MAF(cal, []*logdata.Log{mixed(onCell, -6, 0.80, konst(0.80*0.70))}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if pc := change(p, cell); pc > -5.5 || pc < -6.5 {
		t.Errorf("very rich in power mode: the cell changes by %+.1f %%, want about -6", pc)
	}
	if severity(p, title) != "" || p.Samples.Rejected["implausible reading"] == 0 {
		t.Errorf("very rich in power mode: findings %v, left out %v", p.Findings, p.Samples.Rejected)
	}
}

// A wideband logged next to the ECU's channels, without the column for the
// mixture the ECU commanded: the reading cannot be judged, so it sizes
// nothing. It still keeps airflow from being taken out of the cell it was
// taken on, and the result says so. Before the fix those samples were dropped
// as "power mode (open loop)" without a word and the cell lost airflow.
func TestMAFWidebandThatCannotBeJudgedHoldsTheCell(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const cell, nClosed, nOpen = 38, 300, 40
	split := func(a, b float64) func(int) float64 {
		return func(i int) float64 {
			if i < nClosed {
				return a
			}
			return b
		}
	}
	// 300 closed-loop samples with a trim of -6 % and 40 power-mode samples
	// at the same MAF voltage.
	build := func(change func(cols map[string]func(int) float64)) *logdata.Log {
		cols := map[string]func(int) float64{
			logdata.MAFVolts: konst(tbl.X[cell]),
			logdata.RPM:      split(4400, 2800),
			logdata.TPS:      split(22, 100),
			logdata.Load:     split(0.9, 2.4),
			logdata.ECT:      konst(90),
			logdata.STFT: func(i int) float64 {
				if i < nClosed {
					return -6 + 0.5*math.Sin(float64(i))
				}
				return 0
			},
			logdata.LTFT: konst(0),
		}
		change(cols)
		return nominalMixtureLog("wb", nClosed+nOpen, cols)
	}
	run := func(l *logdata.Log, opt MAFOptions) (*Proposal, float64) {
		p, err := MAF(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				return p, ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		return p, 0
	}
	const (
		noTarget = "Wideband reading without the commanded mixture"
		noTrim   = "Wideband reading without the long-term trim"
		ignored  = "Wideband data ignored"
		veryLean = "Wideband read very lean in power mode"
		label    = "power mode, wideband reading that cannot be judged"
	)
	if cal.PE(2800, 2.4, 100) != model.PEOn {
		t.Fatal("the test log is not in power mode where it should be")
	}

	// A power-mode visit without a qualified wideband holds the shared point.
	p, pc := run(build(func(map[string]func(int) float64) {}), DefaultMAFOptions())
	if pc != 0 || hasFinding(p.Findings, noTarget) {
		t.Errorf("no wideband in the log: cell changes by %+.1f %%, findings %v", pc, findings(p, Warn))
	}

	for _, tc := range []struct {
		name     string
		wideband float64
		change   func(cols map[string]func(int) float64)
		finding  string
	}{
		{"the commanded mixture is not logged, wideband 0.92", 0.92, func(map[string]func(int) float64) {}, noTarget},
		{"the commanded mixture is not logged, wideband leaner than any power-mode target", 1.03, func(map[string]func(int) float64) {}, noTarget},
		{"the commanded mixture is not logged, wideband rich", 0.74, func(map[string]func(int) float64) {}, noTarget},
		{"the commanded mixture is empty on the power-mode rows", 0.92, func(cols map[string]func(int) float64) {
			cols[logdata.LambdaTarget] = split(1, math.NaN())
		}, noTarget},
		{"the commanded mixture reads zero on the power-mode rows", 0.92, func(cols map[string]func(int) float64) {
			cols[logdata.LambdaTarget] = func(i int) float64 {
				if i < nClosed {
					return 1
				}
				if i%2 == 0 {
					return 0
				}
				return math.NaN()
			}
		}, noTarget},
		{"the long-term trim is empty on the power-mode rows", 0.92, func(cols map[string]func(int) float64) {
			cols[logdata.LambdaTarget] = split(1, 0.80)
			cols[logdata.LTFT] = split(0, math.NaN())
		}, noTrim},
	} {
		l := build(func(cols map[string]func(int) float64) {
			cols[logdata.Lambda] = split(1, tc.wideband)
			tc.change(cols)
		})
		p, pc := run(l, DefaultMAFOptions())
		if pc != 0 {
			t.Errorf("%s: the cell changes by %+.2f %% (%s)", tc.name, pc, p.Summary)
		}
		if !hasFinding(p.Findings, tc.finding) {
			t.Errorf("%s: no finding %q: %v", tc.name, tc.finding, findings(p, Warn))
		}
		if hasFinding(p.Findings, veryLean) || hasFinding(p.Findings, "Wideband data used") {
			t.Errorf("%s: a reading that cannot be judged was judged: %v", tc.name, findings(p, Warn))
		}
		if n := p.Samples.Rejected[label]; n < 30 || n > nOpen {
			t.Errorf("%s: %d samples counted as %q: %v", tc.name, n, label, p.Samples.Rejected)
		}
		if !strings.Contains(p.Summary, "could not be judged") || !strings.Contains(p.Summary, "left alone") {
			t.Errorf("%s: summary: %s", tc.name, p.Summary)
		}
	}

	// The closed-loop trims ask for more airflow: nothing holds that back.
	l := build(func(cols map[string]func(int) float64) {
		cols[logdata.Lambda] = split(1, 0.92)
		cols[logdata.STFT] = func(i int) float64 {
			if i < nClosed {
				return 6 + 0.5*math.Sin(float64(i))
			}
			return 0
		}
	})
	if p, pc := run(l, DefaultMAFOptions()); pc < 5 || !hasFinding(p.Findings, noTarget) {
		t.Errorf("trims ask for more airflow: cell changes by %+.1f %%, findings %v", pc, findings(p, Warn))
	}

	// Disabling wideband sizing leaves under-load protection checks active
	// on points shared with the closed-loop samples.
	opt := DefaultMAFOptions()
	opt.OpenLoop = false
	l = build(func(cols map[string]func(int) float64) {
		cols[logdata.Lambda] = split(1, 0.92)
		cols[logdata.LambdaTarget] = split(1, 0.80)
	})
	p, pc = run(l, opt)
	if pc != 0 {
		t.Errorf("wideband switched off: cell changes by %+.1f %%", pc)
	}
	if !hasFinding(p.Findings, ignored) || hasFinding(p.Findings, noTarget) {
		t.Errorf("wideband switched off: findings %v", findings(p, Warn))
	}
	// Without a wideband in the log the option has nothing to report.
	if p, _ := run(build(func(map[string]func(int) float64) {}), opt); hasFinding(p.Findings, ignored) {
		t.Errorf("no wideband in the log: %v", findings(p, Warn))
	}
}
