package autotune

import (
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
		}
		for _, fd := range p.Findings {
			gapNoted = gapNoted || strings.Contains(fd.Title, "Gap in the logged range")
		}
		ch, err := Apply(f, p)
		if err != nil {
			t.Fatal(err)
		}
		cal = model.Bind(f)
		t.Logf("pass %d: %d cells written, worst remaining error %.1f %% where logged, %.1f %% anywhere  (%s)", pass, len(ch), worst(cal, seen)*100, worst(cal, nil)*100, p.Summary)
		if cal.Table(model.MAFScale) == nil {
			t.Fatal("MAF curve became unusable (not monotonic?)")
		}
	}
	if end := worst(cal, seen); end > 0.02 || end > start/2 {
		t.Errorf("worst error on logged cells went from %.1f %% to %.1f %%", start*100, end*100)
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
