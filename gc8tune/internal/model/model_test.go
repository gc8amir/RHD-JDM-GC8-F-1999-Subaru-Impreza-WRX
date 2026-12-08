package model_test

import (
	"bytes"
	"math"
	"testing"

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

// set writes one cell and binds the file again.
func set(t *testing.T, f *tune.File, id string, r, c int, v float64) *model.Cal {
	t.Helper()
	m := f.Map(id)
	if m == nil {
		t.Fatalf("no map %s", id)
	}
	if _, err := m.Set(r, c, v); err != nil {
		t.Fatalf("%s[%d][%d] = %v: %v", id, r, c, v, err)
	}
	return model.Bind(f)
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestTableAt(t *testing.T) {
	tb := &model.Table{
		X: []float64{0, 10, 20},
		Y: []float64{1000, 2000},
		Z: [][]float64{{0, 10, 20}, {100, 110, 120}},
	}
	for _, c := range []struct{ y, x, want float64 }{
		{1000, 0, 0},
		{2000, 20, 120},
		{1500, 5, 55},   // the middle of four cells
		{1000, 15, 15},  // along a row
		{1250, 10, 35},  // along a column
		{500, -5, 0},    // below both axes: held at the corner
		{9000, 99, 120}, // above both axes: held at the corner
		{1500, 99, 70},  // off one axis only
	} {
		if got := tb.At(c.y, c.x); !near(got, c.want, 1e-9) {
			t.Errorf("At(%v, %v) = %v, want %v", c.y, c.x, got, c.want)
		}
	}
	row := &model.Table{X: []float64{1, 2, 4}, Z: [][]float64{{10, 20, 40}}}
	if got := row.At(12345, 3); !near(got, 30, 1e-9) {
		t.Errorf("one-row table: At(_, 3) = %v, want 30 (the row axis is ignored)", got)
	}
	one := &model.Table{Z: [][]float64{{7}}}
	if got := one.At(1, 2); got != 7 {
		t.Errorf("single value: got %v", got)
	}
}

func TestBindPreparesTheCoreMaps(t *testing.T) {
	_, c := synth(t)
	if !c.Supported() {
		t.Fatal("the synthetic AE481 tune is not accepted")
	}
	core := []string{
		model.MAFScale, model.LoadMax, model.FuelBase, model.PEInitial, model.PEFinal, model.PESafe,
		model.PEEnableLoad, model.PEEnableTPS, model.SparkBase, model.SparkLearned, model.SparkBaseB,
		model.SparkLearnedB, model.BoostTarget, model.BoostLimit, model.WGBase, model.WGMax, model.RevLimit,
	}
	if err := c.Need(core...); err != nil {
		t.Fatal(err)
	}
	if !c.Has(core...) || c.Has("no_such_map") {
		t.Error("Has disagrees with Need")
	}
	if err := c.Need("no_such_map", model.SparkBase); err == nil {
		t.Error("Need did not report a missing map")
	}
	for _, id := range core {
		tb := c.Table(id)
		if tb.Y != nil && len(tb.Y) != len(tb.Z) {
			t.Errorf("%s: %d row breakpoints for %d rows", id, len(tb.Y), len(tb.Z))
		}
		for r := range tb.Z {
			if tb.X != nil && len(tb.X) != len(tb.Z[r]) {
				t.Errorf("%s: %d column breakpoints for %d columns", id, len(tb.X), len(tb.Z[r]))
			}
		}
		for _, ax := range [][]float64{tb.X, tb.Y} {
			for i := 1; i < len(ax); i++ {
				if !(ax[i] > ax[i-1]) {
					t.Errorf("%s: axis is not rising at %d: %v", id, i, ax)
					break
				}
			}
		}
	}
	// The two spark map sets and the two parts of each share one grid, or
	// base + learned could not be added cell by cell.
	a, l := c.Table(model.SparkBase), c.Table(model.SparkLearned)
	if len(a.X) != len(l.X) || len(a.Y) != len(l.Y) {
		t.Fatalf("base and learned spark have different shapes")
	}
}

func TestBindRejectsAnotherCalibration(t *testing.T) {
	raw := sim.Tune(sim.TuneOptions{})
	other := bytes.Replace(raw, []byte(`".cal_id": "AE481"`), []byte(`".cal_id": "AE999"`), 1)
	if bytes.Equal(raw, other) {
		t.Fatal("the test could not change the calibration id")
	}
	f, err := tune.Parse(other)
	if err != nil {
		t.Fatal(err)
	}
	c := model.Bind(f)
	if c.Supported() {
		t.Fatal("a tune for another calibration was accepted")
	}
	if c.Table(model.SparkBase) != nil || c.Has(model.SparkBase) {
		t.Error("tables of an unsupported tune must not be offered")
	}
	// Nothing may be worked out from it, and nothing may crash.
	if v := c.Spark(3000, 1.0, 1); !math.IsNaN(v) {
		t.Errorf("Spark on an unsupported tune = %v, want NaN", v)
	}
	if v := c.Airflow(2.5); !math.IsNaN(v) {
		t.Errorf("Airflow on an unsupported tune = %v, want NaN", v)
	}
	if _, ok := c.Scalar(model.IAMInit); ok {
		t.Error("Scalar on an unsupported tune reported a value")
	}
	if c.Flag("learning_enable") || c.UsesSpeedDensity() {
		t.Error("switches of an unsupported tune must read as off")
	}
	if c.PE(3000, 1, 50) != model.PEUnknown {
		t.Error("power mode state must be unknown")
	}
	if _, ok := c.RevCut(); ok {
		t.Error("RevCut reported a value")
	}
	if v, g := c.AirflowCurve(); v != nil || g != nil {
		t.Error("AirflowCurve returned data")
	}
}

func TestAirflow(t *testing.T) {
	f, c := synth(t)
	m := c.Table(model.MAFScale)
	bias := c.MAFBiasValue()
	volts, gps := c.AirflowCurve()
	if len(volts) != len(m.X) || len(gps) != len(m.X) {
		t.Fatalf("AirflowCurve has %d/%d points for %d breakpoints", len(volts), len(gps), len(m.X))
	}
	lim, hasLim := c.Scalar(model.MAFLimit)
	for i, v := range m.X {
		want := math.Max(0, m.Z[0][i]-bias)
		if !near(gps[i], want, 1e-9) {
			t.Errorf("curve point %d: %v, want %v", i, gps[i], want)
		}
		if hasLim && lim > 0 {
			want = math.Min(want, lim)
		}
		if got := c.Airflow(v); !near(got, want, 1e-9) {
			t.Errorf("Airflow(%.2f V) = %v, want %v", v, got, want)
		}
	}
	// Between two breakpoints the reading is on the straight line.
	i := len(m.X) / 2
	mid := (m.X[i] + m.X[i+1]) / 2
	want := (m.Z[0][i]+m.Z[0][i+1])/2 - bias
	if got := c.Airflow(mid); !near(got, want, 1e-9) {
		t.Errorf("Airflow between breakpoints = %v, want %v", got, want)
	}
	// MAFPosition is the way back from a logged airflow to the curve.
	p, ok := c.MAFPosition(want)
	if !ok || p.Index != i || !near(p.Frac, 0.5, 1e-6) {
		t.Errorf("MAFPosition(%v) = %+v, %v; want index %d, half way", want, p, ok, i)
	}
	if _, ok := c.MAFPosition(math.NaN()); ok {
		t.Error("MAFPosition accepted NaN")
	}
	// A bias larger than the curve never yields negative airflow.
	if f.Map(model.MAFBias) != nil {
		c2 := set(t, f, model.MAFBias, 0, 0, m.Z[0][0]+5)
		if got := c2.Airflow(m.X[0]); got != 0 {
			t.Errorf("airflow below the bias = %v, want 0", got)
		}
		_, g2 := c2.AirflowCurve()
		if g2[0] != 0 {
			t.Errorf("curve below the bias = %v, want 0", g2[0])
		}
	}
}

func TestAirflowIsCappedAtTheLimit(t *testing.T) {
	f, c := synth(t)
	if _, ok := c.Scalar(model.MAFLimit); !ok {
		t.Skip("the tune has no MAF limit")
	}
	m := c.Table(model.MAFScale)
	top := m.Z[0][len(m.X)-1] - c.MAFBiasValue()
	c2 := set(t, f, model.MAFLimit, 0, 0, math.Floor(top/2))
	lim, _ := c2.Scalar(model.MAFLimit)
	if got := c2.Airflow(m.X[len(m.X)-1]); !near(got, lim, 1e-9) {
		t.Errorf("airflow at the top of the curve = %v, want the limit %v", got, lim)
	}
	if got := c2.Airflow(m.X[0]); got > lim {
		t.Errorf("airflow at the bottom of the curve = %v, above the limit", got)
	}
}

func TestLoad(t *testing.T) {
	_, c := synth(t)
	rpm := 3000.0
	capAt := c.LoadCap(rpm)
	if math.IsNaN(capAt) || capAt <= 0 {
		t.Fatalf("load limit at %v rpm = %v", rpm, capAt)
	}
	// 25 g/s at 3000 rpm is 0.5 g per revolution.
	if got := c.Load(25, rpm); !near(got, 0.5, 1e-9) {
		t.Errorf("Load(25 g/s, 3000 rpm) = %v, want 0.5", got)
	}
	// Far more air than the limit allows reads as the limit.
	if got := c.Load(capAt*rpm/60*2, rpm); !near(got, capAt, 1e-9) {
		t.Errorf("load above the limit = %v, want %v", got, capAt)
	}
	for _, bad := range []float64{0, -100, math.NaN()} {
		if got := c.Load(25, bad); !math.IsNaN(got) {
			t.Errorf("Load at %v rpm = %v, want NaN", bad, got)
		}
	}
}

func TestSpark(t *testing.T) {
	_, c := synth(t)
	b, l := c.Table(model.SparkBase), c.Table(model.SparkLearned)
	r, k := len(b.Y)/2, len(b.X)/2
	rpm, load := b.Y[r], b.X[k]
	for _, iam := range []float64{0, 0.5, 1} {
		want := b.Z[r][k] + l.Z[r][k]*iam
		if got := c.Spark(rpm, load, iam); !near(got, want, 1e-9) {
			t.Errorf("Spark at a breakpoint with IAM %v = %v, want %v", iam, got, want)
		}
	}
	bb, lb := c.Table(model.SparkBaseB), c.Table(model.SparkLearnedB)
	want := bb.Z[r][k] + lb.Z[r][k]
	if got := c.SparkB(bb.Y[r], bb.X[k], 1); !near(got, want, 1e-9) {
		t.Errorf("SparkB = %v, want %v", got, want)
	}
	fb := c.Table(model.FuelBase)
	if got := c.FuelComp(fb.Y[1], fb.X[1]); !near(got, fb.Z[1][1]/100, 1e-12) {
		t.Errorf("FuelComp = %v, want %v", got, fb.Z[1][1]/100)
	}
	pe := c.Table(model.PEInitial)
	if got := c.PETarget(pe.Y[2], pe.X[2]); !near(got, pe.Z[2][2], 1e-12) {
		t.Errorf("PETarget = %v, want %v", got, pe.Z[2][2])
	}
}

func TestPowerModeState(t *testing.T) {
	_, c := synth(t)
	lt, tt := c.Table(model.PEEnableLoad), c.Table(model.PEEnableTPS)
	rpm := lt.X[len(lt.X)/2]
	load, tps := lt.At(0, rpm), tt.At(0, rpm)
	for _, k := range []struct {
		load, tps float64
		want      model.PEState
	}{
		{load + 0.1, tps + 5, model.PEOn},
		{load, tps, model.PEOn}, // on the thresholds counts as reached
		{load - 0.1, tps - 5, model.PEOff},
		{load + 0.1, tps - 5, model.PEMaybe},
		{load - 0.1, tps + 5, model.PEMaybe},
		{math.NaN(), tps, model.PEUnknown},
		{load, math.NaN(), model.PEUnknown},
	} {
		if got := c.PE(rpm, k.load, k.tps); got != k.want {
			t.Errorf("PE(load %v, throttle %v) = %v, want %v", k.load, k.tps, got, k.want)
		}
	}
}

func TestBoostTargetAndLimit(t *testing.T) {
	f, c := synth(t)
	bt := c.Table(model.BoostTarget)
	r, k := len(bt.Y)/2, len(bt.X)-1
	rpm, tps := bt.Y[r], bt.X[k]
	base := c.BoostTargetBase(rpm, tps)
	if !near(base, bt.Z[r][k], 1e-9) {
		t.Fatalf("BoostTargetBase = %v, want %v", base, bt.Z[r][k])
	}
	// No known pressure or temperature: no compensation.
	if got := c.BoostTargetComp(rpm, tps, math.NaN(), math.NaN()); !near(got, base, 1e-9) {
		t.Errorf("target with nothing known = %v, want the table value %v", got, base)
	}
	// The pressure compensation is a percentage of the target.
	if bc := c.Table(model.BoostBaroComp); bc != nil {
		baro := bc.X[0]
		want := base * (1 + bc.Z[0][0]/100)
		if got := c.BoostTargetComp(rpm, tps, baro, math.NaN()); !near(got, want, 1e-9) {
			t.Errorf("target at %v kPa = %v, want %v", baro, got, want)
		}
	}
	// The temperature compensation applies only while its switch is on.
	if ic := c.Table(model.BoostIATComp); ic != nil && f.Map(model.BoostIATOn) != nil {
		iat := ic.X[len(ic.X)-1]
		k := ic.At(rpm, iat)
		off := set(t, f, model.BoostIATOn, 0, 0, 0)
		if got := off.BoostTargetComp(rpm, tps, math.NaN(), iat); !near(got, base, 1e-9) {
			t.Errorf("temperature compensation applied while switched off: %v", got)
		}
		on := set(t, f, model.BoostIATOn, 0, 0, 1)
		if got := on.BoostTargetComp(rpm, tps, math.NaN(), iat); !near(got, base*(1+k/100), 1e-9) {
			t.Errorf("target at %v °C = %v, want %v", iat, got, base*(1+k/100))
		}
	}
	// The doubler doubles both the target and the fuel-cut limit.
	bl := c.Table(model.BoostLimit)
	cut := c.BoostCut(bl.X[len(bl.X)-1])
	if !near(cut, bl.Z[0][len(bl.X)-1], 1e-9) {
		t.Fatalf("BoostCut = %v, want %v", cut, bl.Z[0][len(bl.X)-1])
	}
	if f.Map(model.BoostDoubler) != nil {
		d := set(t, f, model.BoostDoubler, 0, 0, 1)
		if got := d.BoostTargetBase(rpm, tps); !near(got, 2*base, 1e-9) {
			t.Errorf("doubled target = %v, want %v", got, 2*base)
		}
		if got := d.BoostCut(bl.X[len(bl.X)-1]); !near(got, 2*cut, 1e-9) {
			t.Errorf("doubled limit = %v, want %v", got, 2*cut)
		}
	}
	wb := c.Table(model.WGBase)
	if got := c.WGBaseDuty(wb.Y[1], wb.X[1]); !near(got, wb.Z[1][1], 1e-9) {
		t.Errorf("WGBaseDuty = %v, want %v", got, wb.Z[1][1])
	}
	wm := c.Table(model.WGMax)
	if got := c.WGMaxDuty(wm.Y[1], wm.X[1]); !near(got, wm.Z[1][1], 1e-9) {
		t.Errorf("WGMaxDuty = %v, want %v", got, wm.Z[1][1])
	}
}

func TestRevCutIsTheLowestCut(t *testing.T) {
	f, c := synth(t)
	rl := c.Table(model.RevLimit)
	if len(rl.Z[0]) != 5 {
		t.Fatalf("the rev limit map has %d values, expected 5", len(rl.Z[0]))
	}
	got, ok := c.RevCut()
	want := math.Min(rl.Z[0][2], math.Min(rl.Z[0][3], rl.Z[0][4]))
	if !ok || got != want {
		t.Fatalf("RevCut = %v, %v; want %v", got, ok, want)
	}
	// The resume speed (position 1) is not a cut and must not be reported
	// even when it is the lowest value.
	if rl.Z[0][1] >= want {
		t.Skipf("the resume speed (%v) is not below the cuts (%v) in this tune", rl.Z[0][1], want)
	}
	c2 := set(t, f, model.RevLimit, 0, 2, want+100)
	c2 = set(t, f, model.RevLimit, 0, 3, want+100)
	c2 = set(t, f, model.RevLimit, 0, 4, want+100)
	if got, _ := c2.RevCut(); got != want+100 {
		t.Errorf("RevCut after raising every cut = %v, want %v", got, want+100)
	}
}

func TestWarmECT(t *testing.T) {
	_, c := synth(t)
	ft := c.Table(model.FuelECT)
	if ft == nil || ft.X == nil {
		t.Skip("no warm-up enrichment table")
	}
	got := c.WarmECT()
	want := 80.0
	for i, v := range ft.Z[0] {
		if v <= 0 {
			want = ft.X[i]
			break
		}
	}
	if got != want {
		t.Errorf("WarmECT = %v, want %v", got, want)
	}
}

func TestUsesSpeedDensity(t *testing.T) {
	f, c := synth(t)
	if c.UsesSpeedDensity() {
		t.Fatal("the synthetic tune is a MAF tune")
	}
	if f.Map(model.SDBlend) != nil {
		if !set(t, f, model.SDBlend, 0, 0, 50).UsesSpeedDensity() {
			t.Error("a blend ratio above zero was not noticed")
		}
		set(t, f, model.SDBlend, 0, 0, 0)
	}
	if f.Map(model.MAFDelete) != nil {
		if !set(t, f, model.MAFDelete, 0, 0, 1).UsesSpeedDensity() {
			t.Error("a disabled MAF sensor was not noticed")
		}
	}
}

func TestScalarAndFlag(t *testing.T) {
	f, c := synth(t)
	if v, ok := c.Scalar(model.IAMInit); !ok || v < 0 || v > 1 {
		t.Errorf("starting IAM = %v, %v", v, ok)
	}
	if _, ok := c.Scalar(model.SparkBase); ok {
		t.Error("a table was read as a single value")
	}
	if !c.Flag("learning_enable") {
		t.Fatal("learning is on in the synthetic tune")
	}
	if set(t, f, "learning_enable", 0, 0, 0).Flag("learning_enable") {
		t.Error("the switch still reads as on")
	}
	if c.Flag("no_such_switch") {
		t.Error("a missing switch must read as off")
	}
}

// LeanestCommandedAny is LeanestCommanded for a point of which the engine
// speed, the load or both are not known: a value that is not a finite
// number stands for any value of its axis (line 23cf).
func TestLeanestCommandedAny(t *testing.T) {
	f, c := synth(t)
	pe := c.Table(model.PEInitial)
	ny, nx := len(pe.Y), len(pe.X)
	nan, inf := math.NaN(), math.Inf(1)
	// No power-mode target of the simulated tune is leaner than
	// stoichiometric.
	for _, y := range []float64{pe.Y[0], pe.Y[ny-1], nan} {
		for _, x := range []float64{pe.X[0], pe.X[nx-1], nan} {
			if v, ok := c.LeanestCommandedAny(y, x); !ok || v != 1 {
				t.Errorf("simulated tune: LeanestCommandedAny(%v, %v) = %v, %v; want 1", y, x, v, ok)
			}
		}
	}
	// One target leaner than stoichiometric, at the lowest engine speed and
	// load of the first power-mode map.
	c = set(t, f, model.PEInitial, 0, 0, 1.10)
	pe = c.Table(model.PEInitial)
	lean, next := pe.Z[0][0], pe.Z[0][1]
	if !near(lean, 1.10, .002) || next > 1 {
		t.Fatalf("pe_initial[0][0] = %v, [0][1] = %v", lean, next)
	}
	for _, k := range []struct {
		why             string
		rpm, load, want float64
	}{
		{"at the lean target", pe.Y[0], pe.X[0], lean},
		{"at another point", pe.Y[ny-1], pe.X[nx-1], 1},
		{"any engine speed at the load of the lean target", nan, pe.X[0], lean},
		{"any engine speed at another load", nan, pe.X[nx-1], 1},
		{"any engine speed between two load breakpoints", nan, (pe.X[0] + pe.X[1]) / 2, max(1, (lean+next)/2)},
		{"any load at the engine speed of the lean target", pe.Y[0], nan, lean},
		{"any load at another engine speed", pe.Y[ny-1], nan, 1},
		{"anywhere in the maps", nan, nan, lean},
		{"an infinite engine speed stands for any", inf, pe.X[0], lean},
		{"an infinite load stands for any", pe.Y[ny-1], -inf, 1},
		{"both infinite", -inf, inf, lean},
	} {
		if v, ok := c.LeanestCommandedAny(k.rpm, k.load); !ok || !near(v, k.want, 1e-9) {
			t.Errorf("%s: LeanestCommandedAny(%v, %v) = %v, %v; want %v", k.why, k.rpm, k.load, v, ok, k.want)
		}
	}
	// LeanestCommanded takes no unknown coordinate, and a known point gives
	// the same as LeanestCommandedAny.
	for _, k := range [][2]float64{{nan, pe.X[0]}, {pe.Y[0], nan}, {nan, nan}} {
		if v, ok := c.LeanestCommanded(k[0], k[1]); ok {
			t.Errorf("LeanestCommanded(%v, %v) = %v, want no value", k[0], k[1], v)
		}
	}
	if v, ok := c.LeanestCommanded(pe.Y[0], pe.X[0]); !ok || v != lean {
		t.Errorf("LeanestCommanded at the lean target = %v, %v; want %v", v, ok, lean)
	}
	// The other two power-mode maps count as well.
	for _, id := range []string{model.PEFinal, model.PESafe} {
		g, _ := synth(t)
		c := set(t, g, id, 0, 0, 1.10)
		tb := c.Table(id)
		lean := tb.Z[0][0]
		if !near(lean, 1.10, .002) {
			t.Fatalf("%s[0][0] = %v", id, lean)
		}
		if v, ok := c.LeanestCommandedAny(nan, nan); !ok || v != lean {
			t.Errorf("a lean target in %s: LeanestCommandedAny anywhere = %v, %v; want %v", id, v, ok, lean)
		}
		if v, ok := c.LeanestCommanded(tb.Y[0], tb.X[0]); !ok || v != lean {
			t.Errorf("a lean target in %s: LeanestCommanded there = %v, %v; want %v", id, v, ok, lean)
		}
	}
	// Without the power-mode maps there is no leanest command.
	other := bytes.Replace(sim.Tune(sim.TuneOptions{}), []byte(`".cal_id": "AE481"`), []byte(`".cal_id": "AE999"`), 1)
	g, err := tune.Parse(other)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := model.Bind(g).LeanestCommandedAny(nan, nan); ok {
		t.Errorf("a tune without power-mode maps: LeanestCommandedAny = %v, want no value", v)
	}
}

// Highest is the largest value At gives at a point, where a coordinate that
// is not a finite number stands for any value of its axis (line 23cf).
func TestTableHighest(t *testing.T) {
	nan, inf := math.NaN(), math.Inf(1)
	tb := &model.Table{
		X: []float64{0, 10, 20},
		Y: []float64{1000, 2000},
		Z: [][]float64{{0, 10, 50}, {100, 110, 20}},
	}
	for _, c := range []struct{ y, x, want float64 }{
		{1500, 5, 55},   // a known point: as At
		{nan, 5, 105},   // any row: the larger of 5 and 105
		{nan, 15, 65},   // between two columns: the larger of 30 and 65
		{nan, 99, 50},   // beyond the last column: held there, 50 and 20
		{1000, nan, 50}, // any column of the first row
		{1500, nan, 60}, // between two rows: 50, 60 and 35
		{nan, nan, 110}, // anywhere
		{inf, 20, 50},   // an infinity stands for any value too
		{1000, -inf, 50},
	} {
		if got := tb.Highest(c.y, c.x); !near(got, c.want, 1e-9) {
			t.Errorf("Highest(%v, %v) = %v, want %v", c.y, c.x, got, c.want)
		}
	}
	row := &model.Table{X: []float64{1, 2, 4}, Z: [][]float64{{10, 20, 40}}}
	if got := row.Highest(nan, 3); !near(got, 30, 1e-9) {
		t.Errorf("one-row table: Highest(NaN, 3) = %v, want 30 (the row axis is ignored)", got)
	}
	if got := row.Highest(12345, nan); got != 40 {
		t.Errorf("one-row table: Highest(_, NaN) = %v, want 40", got)
	}
	if got := (&model.Table{Z: [][]float64{{7}}}).Highest(nan, nan); got != 7 {
		t.Errorf("single value: got %v", got)
	}
	// A lookup that fails, or none to make, gives no value.
	bad := &model.Table{X: []float64{0, 10}, Y: []float64{1000, 2000}, Z: [][]float64{{0, nan}, {100, 110}}}
	if got := bad.Highest(nan, nan); !math.IsNaN(got) {
		t.Errorf("a table holding NaN: Highest = %v, want NaN", got)
	}
	empty := &model.Table{X: []float64{}, Y: []float64{1000}, Z: [][]float64{{}}}
	if got := empty.Highest(1000, nan); !math.IsNaN(got) {
		t.Errorf("a table without columns: Highest = %v, want NaN", got)
	}
}
