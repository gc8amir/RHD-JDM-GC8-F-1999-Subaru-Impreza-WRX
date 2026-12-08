package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 16b: the owner's rule, that from 5000 rpm on only a wideband counts
// as a reading of the mixture, holds for the closed-loop fuel trims of the
// MAF calibration too. A closed-loop trim is the ECU's answer to the front
// oxygen sensor, a narrowband.

const wideOnlyNote = "Fuel trims from 5000 rpm on left out"

// wideOnlyPoint is the first point of the made-up MAF curve with 68 g/s or
// more: point 38, which at 3000 rpm is a load the ECU reads in power mode.
func wideOnlyPoint(t *testing.T, cal *model.Cal) int {
	t.Helper()
	tbl := cal.Table(model.MAFScale)
	for i, v := range tbl.X {
		if cal.Airflow(v) >= 68 {
			return i
		}
	}
	t.Fatal("no point of the curve with 68 g/s or more")
	return -1
}

// trimStretch is steady, warm closed-loop running on MAF point k at engine
// speed rpm with the short-term trim around stft and no wideband. rpm NaN
// leaves the field of every row empty; noRPM leaves the column out.
// withTarget logs the commanded mixture (1.00).
func trimStretch(cal *model.Cal, name string, k int, rpm, stft float64, n int, withTarget, noRPM bool) *logdata.Log {
	tbl := cal.Table(model.MAFScale)
	air := cal.Airflow(tbl.X[k])
	cols := map[string]func(int) float64{
		logdata.MAFVolts: konst(tbl.X[k]),
		logdata.STFT:     func(i int) float64 { return stft + 0.5*math.Sin(float64(i)) },
		logdata.LTFT:     konst(0),
		logdata.ECT:      konst(90),
		logdata.TPS:      konst(20),
		logdata.MAP:      konst(80),
		logdata.Baro:     konst(100),
		logdata.O2Front:  func(i int) float64 { return 0.45 + 0.4*math.Sin(float64(i)) },
	}
	if !noRPM {
		cols[logdata.RPM] = konst(rpm)
		if !math.IsNaN(rpm) {
			cols[logdata.Load] = konst(air * 60 / rpm)
		}
	}
	if withTarget {
		cols[logdata.LambdaTarget] = konst(1)
	}
	return handLog(name, n, cols)
}

func runMAF(t *testing.T, cal *model.Cal, logs ...*logdata.Log) *Proposal {
	t.Helper()
	p, err := MAF(cal, logs, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// mafCell is the change suggested for point k, or nil.
func mafCell(p *Proposal, k int) *CellChange {
	if len(p.Maps) == 0 {
		return nil
	}
	for i, c := range p.Maps[0].Cells {
		if c.Row == 0 && c.Col == k {
			return &p.Maps[0].Cells[i]
		}
	}
	return nil
}

// airflowChange is the change of the final airflow of a suggested point, in %.
func airflowChange(cal *model.Cal, c *CellChange) float64 {
	b := cal.MAFBiasValue()
	return ((c.New-b)/(c.Old-b) - 1) * 100
}

func describeCells(cal *model.Cal, p *Proposal) string {
	if len(p.Maps) == 0 {
		return "no map"
	}
	var parts []string
	for _, c := range p.Maps[0].Cells {
		parts = append(parts, fmt.Sprintf("point %d %+.2f %% (%s)", c.Col, airflowChange(cal, &c), c.Reason))
	}
	return strings.Join(parts, "; ")
}

// Closed-loop trims at 5000 rpm or more size no point of the curve, in
// either direction, and are counted; below 5000 rpm the same trims do.
func TestClosedLoopTrimsFrom5000RPMSizeNoPoint(t *testing.T) {
	_, cal := synth(t)
	k := wideOnlyPoint(t, cal)
	for _, rpm := range []float64{5000, 5500, 6500} {
		for _, stft := range []float64{-8, 6} {
			p := runMAF(t, cal, trimStretch(cal, "cruise", k, rpm, stft, 600, true, false))
			if n := p.Changes(); n != 0 {
				t.Errorf("%.0f rpm, trim %+.0f %%: %d point(s) changed: %s", rpm, stft, n, describeCells(cal, p))
			}
			if p.Samples.Rejected[trimsFrom5000] == 0 {
				t.Errorf("%.0f rpm, trim %+.0f %%: nothing counted under %q (rejected %v)", rpm, stft, trimsFrom5000, p.Samples.Rejected)
			}
			if f := finding(p.Findings, wideOnlyNote, ""); f == nil || !strings.Contains(f.Detail, fmt.Sprintf("%d closed-loop sample(s)", p.Samples.Rejected[trimsFrom5000])) {
				t.Errorf("%.0f rpm, trim %+.0f %%: note %q missing or miscounted: %+v", rpm, stft, wideOnlyNote, f)
			}
			if f := finding(p.Findings, "No usable samples", ""); f == nil || !strings.Contains(f.Detail, "closed loop with active fuel trim below 5000 rpm") {
				t.Errorf("%.0f rpm, trim %+.0f %%: no usable samples not said with the 5000 rpm line: %+v", rpm, stft, f)
			}
		}
	}
	// Below the line the trims size the point as before.
	p := runMAF(t, cal, trimStretch(cal, "cruise", k, 4900, -8, 600, true, false))
	c := mafCell(p, k)
	if c == nil || math.Abs(airflowChange(cal, c)+7.92) > 0.1 {
		t.Fatalf("4900 rpm, trim -8 %%: point %d not sized from the trims: %s", k, describeCells(cal, p))
	}
	if p.Samples.Rejected[trimsFrom5000] != 0 || finding(p.Findings, wideOnlyNote, "") != nil {
		t.Errorf("4900 rpm: trims below the line counted as left out: %v", p.Samples.Rejected)
	}
	if strings.Contains(c.Reason, "5000 rpm") {
		t.Errorf("4900 rpm: reason speaks of samples left out: %q", c.Reason)
	}
}

// A closed-loop row without an engine speed reading may have been taken
// at 5000 rpm or more: it sizes nothing either.
func TestClosedLoopTrimsWithoutEngineSpeedSizeNoPoint(t *testing.T) {
	_, cal := synth(t)
	k := wideOnlyPoint(t, cal)
	for _, tc := range []struct {
		name  string
		rpm   float64
		noRPM bool
	}{
		{"engine speed field empty on every row", math.NaN(), false},
		{"no engine speed column", 0, true},
	} {
		p := runMAF(t, cal, trimStretch(cal, "cruise", k, tc.rpm, -8, 600, true, tc.noRPM))
		if n := p.Changes(); n != 0 {
			t.Errorf("%s: %d point(s) changed: %s", tc.name, n, describeCells(cal, p))
		}
		if p.Samples.Rejected[trimsFrom5000] == 0 || finding(p.Findings, wideOnlyNote, "") == nil {
			t.Errorf("%s: not counted as left out: %v", tc.name, p.Samples.Rejected)
		}
	}
}

// Rows from 5000 rpm on fill no gap between points and do not reach a
// neighbour by smoothing.
func TestTrimsFrom5000RPMReachNoOtherPoint(t *testing.T) {
	_, cal := synth(t)
	// Gap fill: 38 at 4000 rpm and 42 at 5500 rpm, both -6 %.
	p := runMAF(t, cal, trimStretch(cal, "a", 38, 4000, -6, 300, true, false), trimStretch(cal, "b", 42, 5500, -6, 300, true, false))
	if c := mafCell(p, 38); c == nil || math.Abs(airflowChange(cal, c)+6) > 0.2 {
		t.Errorf("gap: point 38 not sized from its rows at 4000 rpm: %s", describeCells(cal, p))
	}
	for k := 39; k <= 42; k++ {
		if c := mafCell(p, k); c != nil {
			t.Errorf("gap: point %d changed by %+.2f %% (%s); its only data were trims at 5500 rpm", k, airflowChange(cal, c), c.Reason)
		}
	}
	p = runMAF(t, cal, trimStretch(cal, "a", 38, 5500, -6, 300, true, false), trimStretch(cal, "b", 42, 5500, -6, 300, true, false))
	if n := p.Changes(); n != 0 {
		t.Errorf("gap, both at 5500 rpm: %d point(s) changed: %s", n, describeCells(cal, p))
	}
	// Fade: an increase at 5500 rpm is not faded into neighbours.
	p = runMAF(t, cal, trimStretch(cal, "a", 44, 5500, 6, 300, true, false))
	if n := p.Changes(); n != 0 {
		t.Errorf("fade, 44 at 5500 rpm +6 %%: %d point(s) changed: %s", n, describeCells(cal, p))
	}
	// Smoothing: 37 at 4500 rpm -1.5 % alone, and beside 38 at 5500 rpm -8 %.
	alone := mafCell(runMAF(t, cal, trimStretch(cal, "a", 37, 4500, -1.5, 60, true, false)), 37)
	p = runMAF(t, cal, trimStretch(cal, "a", 37, 4500, -1.5, 60, true, false), trimStretch(cal, "b", 38, 5500, -8, 2000, true, false))
	beside := mafCell(p, 37)
	if alone == nil || beside == nil || beside.New != alone.New {
		t.Errorf("smoothing: point 37 is %+v beside trims at 5500 rpm, %+v alone: %s", beside, alone, describeCells(cal, p))
	}
	if c := mafCell(p, 38); c != nil {
		t.Errorf("smoothing: point 38 changed by %+.2f %% from trims at 5500 rpm (%s)", airflowChange(cal, c), c.Reason)
	}
}

// A point with closed-loop rows on both sides of 5000 rpm is sized from
// those below it only, and the reason says how long the others lay on it.
func TestAPointIsSizedFromItsTrimsBelow5000RPMOnly(t *testing.T) {
	_, cal := synth(t)
	for _, high := range []float64{6, -8} {
		p := runMAF(t, cal, trimStretch(cal, "a", 38, 4000, -3, 200, true, false), trimStretch(cal, "b", 38, 5500, high, 400, true, false))
		c := mafCell(p, 38)
		if c == nil || math.Abs(airflowChange(cal, c)+3.01) > 0.1 {
			t.Errorf("trims %+.0f %% at 5500 rpm: point 38 not sized from its rows at 4000 rpm alone: %s", high, describeCells(cal, p))
			continue
		}
		if !strings.Contains(c.Reason, "; 39.5 s of closed-loop running on this point at 5000 rpm or more, or without an engine speed reading, left out") {
			t.Errorf("trims %+.0f %% at 5500 rpm: reason does not say how long the trims left out lay on the point: %q", high, c.Reason)
		}
		for _, other := range p.Maps[0].Cells {
			if other.Col != 38 {
				t.Errorf("trims %+.0f %% at 5500 rpm: point %d changed too (%s)", high, other.Col, other.Reason)
			}
		}
	}
}

// Trims from 5000 rpm on do not keep a point from the airflow that its
// power-mode wideband samples ask for.
func TestTrimsFrom5000RPMDoNotHoldBackAWidebandEnrichment(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	const k = 38
	air := cal.Airflow(tbl.X[k])
	for _, pullRPM := range []float64{3000, 5500} {
		wb := nominalMixtureLog("wb", 300, map[string]func(int) float64{
			logdata.MAFVolts:     konst(tbl.X[k]),
			logdata.RPM:          konst(pullRPM),
			logdata.Load:         konst(air * 60 / pullRPM),
			logdata.TPS:          konst(80),
			logdata.ECT:          konst(90),
			logdata.STFT:         konst(0),
			logdata.LTFT:         konst(0),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda:       konst(0.80 * 1.035),
		})
		p := runMAF(t, cal, wb, trimStretch(cal, "cl", k, 5500, -8, 600, true, false))
		c := mafCell(p, k)
		if c == nil || math.Abs(airflowChange(cal, c)-3.5) > 0.1 {
			t.Errorf("pull at %.0f rpm: point %d not given the airflow the wideband asks for: %s", pullRPM, k, describeCells(cal, p))
			continue
		}
		if !strings.Contains(c.Reason, "59.5 s of closed-loop running on this point at 5000 rpm or more") {
			t.Errorf("pull at %.0f rpm: reason %q", pullRPM, c.Reason)
		}
		if hasFinding(p.Findings, "Closed-loop and power-mode data disagree") {
			t.Errorf("pull at %.0f rpm: trims left out still disagree with the wideband", pullRPM)
		}
	}
}

// Guard: a power-mode wideband whose source is confirmed sizes the curve at
// 5000 rpm and above, in both directions.
func TestAWidebandStillSizesTheCurveFrom5000RPM(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	const k = 38
	air := cal.Airflow(tbl.X[k])
	for _, tc := range []struct {
		ratio, want float64
	}{{1.035, 3.5}, {0.97, -3.01}} {
		wb := nominalMixtureLog("wb", 300, map[string]func(int) float64{
			logdata.MAFVolts:     konst(tbl.X[k]),
			logdata.RPM:          konst(5500),
			logdata.Load:         konst(air * 60 / 5500),
			logdata.TPS:          konst(80),
			logdata.ECT:          konst(90),
			logdata.STFT:         konst(0),
			logdata.LTFT:         konst(0),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda:       konst(0.80 * tc.ratio),
		})
		p := runMAF(t, cal, wb)
		c := mafCell(p, k)
		if c == nil || math.Abs(airflowChange(cal, c)-tc.want) > 0.1 {
			t.Errorf("wideband at 5500 rpm, measured/commanded %.3f: want %+.2f %%, got %s", tc.ratio, tc.want, describeCells(cal, p))
		}
		if finding(p.Findings, wideOnlyNote, "") != nil {
			t.Errorf("wideband at 5500 rpm: power-mode samples counted as trims left out")
		}
	}
}

// A point that changes without data of its own, faded out from a corrected
// neighbour, still says how long closed-loop running from 5000 rpm on lay
// on it.
func TestTheReasonOfAFadedPointSaysWhatWasLeftOut(t *testing.T) {
	_, cal := synth(t)
	p := runMAF(t, cal, trimStretch(cal, "a", 38, 4000, 6, 300, true, false), trimStretch(cal, "b", 40, 5500, -8, 300, true, false))
	c := mafCell(p, 40)
	if c == nil {
		t.Fatalf("point 40 not faded from point 38: %s", describeCells(cal, p))
	}
	if !strings.Contains(c.Reason, "faded out") || !strings.Contains(c.Reason, "29.5 s of closed-loop running on this point at 5000 rpm or more, or without an engine speed reading, left out: from 5000 rpm on only a wideband counts") {
		t.Errorf("reason of the faded point 40: %q", c.Reason)
	}
	if airflowChange(cal, c) <= 0 {
		t.Errorf("point 40 lost airflow (%+.2f %%) from trims at 5500 rpm", airflowChange(cal, c))
	}
	if c := mafCell(p, 39); c != nil && strings.Contains(c.Reason, "5000 rpm") {
		t.Errorf("point 39 had no trims from 5000 rpm on: %q", c.Reason)
	}
}

// Guard: the fuelling check already keeps the line. From 5000 rpm on it
// suggests nothing from closed-loop running or from the front oxygen
// sensor, warns when that sensor reads lean under load, and sizes from a
// wideband whose source has been confirmed. (A power-mode suggestion can
// still take the long-term trim into account, only ever towards more
// fuel; this test logs it as 0.)
func TestTheFuellingCheckSizesFrom5000RPMOnlyFromAWideband(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	run := func(logs ...*logdata.Log) *Proposal {
		t.Helper()
		p, err := Fuel(cal, logs, opt)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	hi := fb.X[len(fb.X)-4]
	cl := handLog("cl-5600", 400, map[string]func(int) float64{
		logdata.RPM:          konst(5600),
		logdata.Load:         konst(fb.X[4]),
		logdata.TPS:          konst(20),
		logdata.ECT:          konst(90),
		logdata.STFT:         func(i int) float64 { return -8 + 0.5*math.Sin(float64(i)) },
		logdata.LTFT:         konst(0),
		logdata.LambdaTarget: konst(1),
		logdata.MAP:          konst(80),
		logdata.Baro:         konst(100),
		logdata.O2Front:      func(i int) float64 { return 0.45 + 0.4*math.Sin(float64(i)) },
	})
	if p := run(cl); p.Changes() != 0 {
		t.Errorf("closed loop at 5600 rpm, trims -8 %%: %d cell(s) changed", p.Changes())
	}
	pull := func(volts float64) *logdata.Log {
		return handLog("pull-6000", 100, map[string]func(int) float64{
			logdata.RPM:          konst(6000),
			logdata.Load:         konst(hi),
			logdata.TPS:          konst(100),
			logdata.ECT:          konst(90),
			logdata.STFT:         konst(0),
			logdata.LTFT:         konst(0),
			logdata.LambdaTarget: konst(0.78),
			logdata.MAP:          konst(180),
			logdata.BoostTarget:  konst(180),
			logdata.Baro:         konst(100),
			logdata.InjDuty:      konst(60),
			logdata.Knock:        konst(0),
			logdata.FineKnock:    konst(0),
			logdata.IAM:          konst(1),
			logdata.O2Front:      konst(volts),
		})
	}
	if p := run(pull(0.85)); p.Changes() != 0 {
		t.Errorf("pull at 6000 rpm, front sensor rich: %d cell(s) changed", p.Changes())
	}
	p := run(pull(0.30))
	if p.Changes() != 0 {
		t.Errorf("pull at 6000 rpm, front sensor lean: %d cell(s) changed", p.Changes())
	}
	if f := findingTitled(p.Findings, "Front oxygen sensor not rich under load"); f == nil || f.Severity != Danger {
		t.Errorf("pull at 6000 rpm, front sensor lean: no serious finding: %+v", f)
	}
	wb := nominalMixtureLog("wb-6000", 100, map[string]func(int) float64{
		logdata.RPM:          konst(6000),
		logdata.Load:         konst(hi),
		logdata.TPS:          konst(100),
		logdata.ECT:          konst(90),
		logdata.STFT:         konst(0),
		logdata.LTFT:         konst(0),
		logdata.LambdaTarget: konst(0.78),
		logdata.Lambda:       konst(0.78 * 0.97),
		logdata.MAP:          konst(180),
		logdata.BoostTarget:  konst(180),
		logdata.O2Front:      konst(0.85),
	})
	if p := run(wb); p.Changes() == 0 {
		t.Errorf("wideband pull at 6000 rpm, 3 %% rich: nothing sized")
	}
}

// The time left out is shared between the two points a sample lies
// between, as the samples that size the curve are.
func TestLeftOutTimeIsSharedBetweenTwoPoints(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	between := trimStretch(cal, "c", 38, 5500, -8, 600, true, false)
	quarter := tbl.X[38] + 0.25*(tbl.X[39]-tbl.X[38])
	for i := range between.Channel(logdata.MAFVolts).Data {
		between.Channel(logdata.MAFVolts).Data[i] = quarter
	}
	p := runMAF(t, cal, trimStretch(cal, "a", 38, 4000, -3, 200, true, false), trimStretch(cal, "b", 39, 4000, -3, 200, true, false), between)
	for _, tc := range []struct {
		k    int
		secs string
	}{{38, "; 44.6 s of closed-loop"}, {39, "; 14.9 s of closed-loop"}} {
		c := mafCell(p, tc.k)
		if c == nil || !strings.Contains(c.Reason, tc.secs) {
			t.Errorf("point %d: want %q in the reason: %s", tc.k, tc.secs, describeCells(cal, p))
		}
	}
}

// A share of the time left out that rounds to nothing is not printed as
// "0.0 s".
func TestATinyShareOfTimeLeftOutIsNotPrinted(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	near38 := trimStretch(cal, "c", 37, 5500, -8, 50, true, false)
	v := tbl.X[37] + 0.999*(tbl.X[38]-tbl.X[37])
	for i := range near38.Channel(logdata.MAFVolts).Data {
		near38.Channel(logdata.MAFVolts).Data[i] = v
	}
	p := runMAF(t, cal, trimStretch(cal, "a", 37, 4000, -3, 200, true, false), near38)
	c := mafCell(p, 37)
	if c == nil {
		t.Fatalf("point 37 is not sized from its own rows: %s", describeCells(cal, p))
	}
	if strings.Contains(c.Reason, "0.0 s") || strings.Contains(c.Reason, "5000 rpm") {
		t.Errorf("point 37 prints a share of time that rounds to nothing: %q", c.Reason)
	}
	if finding(p.Findings, wideOnlyNote, "") == nil {
		t.Errorf("the samples left out are not counted in the note")
	}
}
