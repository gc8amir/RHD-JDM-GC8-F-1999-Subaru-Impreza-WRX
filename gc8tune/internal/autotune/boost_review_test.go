package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Tests for what the second review found in the boost analysis: duty raised
// at engine speeds where the same pull was still far over target, a hold
// that a reporting setting could switch off, and readings no engine produces
// deciding a cell.

type boostRow struct{ rpm, tps, mapv, target, duty, integ float64 }

func boostDrive(name string, rs []boostRow, withInteg bool) *logdata.Log {
	cols := map[string]func(i int) float64{
		logdata.RPM:         func(i int) float64 { return rs[i].rpm },
		logdata.TPS:         func(i int) float64 { return rs[i].tps },
		logdata.MAP:         func(i int) float64 { return rs[i].mapv },
		logdata.BoostTarget: func(i int) float64 { return rs[i].target },
		logdata.WGDuty:      func(i int) float64 { return rs[i].duty },
		logdata.Baro:        konst(100),
	}
	if withInteg {
		cols[logdata.WGIntegral] = func(i int) float64 { return rs[i].integ }
	}
	return handLog(name, len(rs), cols)
}

// monitoredBoostDrive adds quiet knock and on-command wideband evidence
// to a fixture about the boost controller, with the engine load to judge
// the mixture by (against.go). boostDrive alone deliberately holds only
// pressure and duty, as a limited logger would.
func monitoredBoostDrive(name string, rs []boostRow, withInteg bool) *logdata.Log {
	l := boostDrive(name, rs, withInteg)
	for _, kv := range []struct {
		key   string
		value float64
	}{
		{logdata.Knock, 0}, {logdata.FineKnock, 0}, {logdata.IAM, 1}, {logdata.Lambda, .8}, {logdata.LambdaTarget, .8}, {logdata.InjDuty, 55}, {logdata.Load, 2},
	} {
		info, _ := logdata.InfoFor(kv.key)
		data := make([]float64, len(rs))
		for i := range data {
			data[i] = kv.value
		}
		l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, Data: data})
	}
	return l
}

// offBoost is a stretch off the throttle; it separates two pulls.
func offBoost(n int) []boostRow {
	rs := make([]boostRow, n)
	for i := range rs {
		rs[i] = boostRow{rpm: 3000, tps: 5, mapv: 50, target: 100}
	}
	return rs
}

// steady holds boost at over kPa from the target with the ECU's correction
// at integ % duty, for n samples at one engine speed.
func steady(cal *model.Cal, n int, rpm, over, integ float64) []boostRow {
	const target = 215.0
	rs := make([]boostRow, n)
	base := cal.WGBaseDuty(rpm, 100)
	for i := range rs {
		rs[i] = boostRow{rpm: rpm, tps: 100, mapv: target + over, target: target, duty: base + integ, integ: integ}
	}
	return rs
}

// overAtRows returns, for each engine speed row of the duty table, the
// largest amount by which boost was above target at an engine speed that row
// has a share in.
func overAtRows(ys []float64, rs []boostRow, minTPS float64) []float64 {
	out := make([]float64, len(ys))
	for _, r := range rs {
		if r.tps < minTPS {
			continue
		}
		for k, y := range ys {
			lo, hi := y, y
			if k > 0 {
				lo = ys[k-1]
			}
			if k+1 < len(ys) {
				hi = ys[k+1]
			}
			in := r.rpm > lo && r.rpm < hi
			if k == 0 && r.rpm <= y || k == len(ys)-1 && r.rpm >= y {
				in = true
			}
			if in {
				out[k] = math.Max(out[k], r.mapv-r.target)
			}
		}
	}
	return out
}

// One pull overshoots by 22 kPa at 3800 rpm and comes down slowly: still
// 12 kPa over at 4800 rpm. A second pull sits 2 kPa under target with the
// ECU adding duty. Only the two rows around the peak used to be held, and
// duty was raised at 4800 rpm.
func TestBoostHoldsDutyWhereverBoostWasOverTarget(t *testing.T) {
	_, cal := synth(t)
	wg := cal.Table(model.WGBase)
	const target = 215.0
	rs := offBoost(10)
	for i := 0; i < 120; i++ {
		rpm := 3000 + 25*float64(i)
		over := 0.0
		switch {
		case rpm < 3600:
			over = -85 + 85*(rpm-3000)/600 // spooling up
		case rpm < 3800:
			over = 22 * (rpm - 3600) / 200
		case rpm <= 5000:
			over = 22 - (rpm-3800)*0.01
		case rpm < 5500:
			over = 10 - (rpm-5000)*0.02
		}
		integ := -2.0
		if over > 6 {
			integ = -6
		}
		rs = append(rs, boostRow{rpm: rpm, tps: 100, mapv: target + over, target: target, duty: cal.WGBaseDuty(rpm, 100) + integ, integ: integ})
	}
	rs = append(rs, offBoost(10)...)
	// The second pull runs on to 7000 rpm, past every engine speed at which
	// the first one was over target.
	for i := 0; i < 260; i++ {
		rpm := 4400 + 10*float64(i)
		rs = append(rs, boostRow{rpm: rpm, tps: 100, mapv: target - 2, target: target, duty: cal.WGBaseDuty(rpm, 100) + 5, integ: 5})
	}
	rs = append(rs, offBoost(10)...)

	opt := DefaultBoostOptions()
	p, err := Boost(cal, []*logdata.Log{monitoredBoostDrive("two pulls", rs, true)}, opt)
	if err != nil {
		t.Fatal(err)
	}
	over := overAtRows(wg.Y, rs, opt.MinTPS)
	raised := 0
	for _, c := range p.Maps[0].Cells {
		if c.New <= c.Old {
			continue
		}
		raised++
		if over[c.Row] > opt.NearTarget {
			t.Errorf("duty raised at %.0f rpm (%v -> %v) although boost was %.1f kPa above its target at an engine speed this row has a share in", wg.Y[c.Row], c.Old, c.New, over[c.Row])
		}
	}
	if raised == 0 {
		t.Errorf("no duty raised at all, also not at the top where boost was never over target: %s", p.Summary)
	}
	f := finding(p.Findings, "Duty not raised where boost overshot", "")
	if f == nil {
		t.Fatalf("no note that cells were held: %v", findings(p, Info))
	}
	if !strings.Contains(f.Detail, "on-target window of 6 kPa") {
		t.Errorf("the note should name the window that decides: %s", f.Detail)
	}
}

// The hold must not depend on the size from which overshoot is reported.
func TestBoostHoldDoesNotDependOnTheReportingThreshold(t *testing.T) {
	_, cal := synth(t)
	wg := cal.Table(model.WGBase)
	rs := offBoost(10)
	rs = append(rs, steady(cal, 5, 4800, 22, -6)...) // half a second 22 kPa over
	rs = append(rs, steady(cal, 60, 4800, -2, 5)...) // then 2 kPa under, the ECU adding duty
	rs = append(rs, offBoost(10)...)
	for _, report := range []float64{10, 30, 50} {
		opt := DefaultBoostOptions()
		opt.Overshoot = report
		p, err := Boost(cal, []*logdata.Log{monitoredBoostDrive("overshoot, then under", rs, true)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Maps[0].Cells {
			if c.New > c.Old {
				t.Errorf("reporting from %v kPa: duty raised at %.0f rpm (%v -> %v) although boost was 22 kPa over target there", report, wg.Y[c.Row], c.Old, c.New)
			}
		}
		if !hasFinding(p.Findings, "Duty not raised where boost overshot") {
			t.Errorf("reporting from %v kPa: no note that the cell was held: %s", report, p.Summary)
		}
		if got, want := hasFinding(p.Findings, "Overshoot"), report <= 22; got != want {
			t.Errorf("reporting from %v kPa: overshoot of 22 kPa reported = %v, want %v", report, got, want)
		}
	}

	// The same running without the overshoot: the cell gains duty.
	rs = append(offBoost(10), steady(cal, 60, 4800, -2, 5)...)
	p, err := Boost(cal, []*logdata.Log{monitoredBoostDrive("under target", rs, true)}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(p.Maps[0].Cells); n == 0 {
		t.Errorf("without the overshoot the correction should be taken into the table: %s", p.Summary)
	}
}

// One reading that no engine produces must not decide a cell. 39 samples say
// the ECU took 4 % duty out; one sample of the correction at 250 % used to
// turn the suggestion into more duty.
func TestBoostOneImpossibleSampleDoesNotDecide(t *testing.T) {
	_, cal := synth(t)
	clean := func() []boostRow {
		return append(append(offBoost(5), steady(cal, 40, 4000, 0, -4)...), offBoost(5)...)
	}
	run := func(rs []boostRow) *Proposal {
		t.Helper()
		p, err := Boost(cal, []*logdata.Log{monitoredBoostDrive("steady", rs, true)}, DefaultBoostOptions())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	want := run(clean())
	if len(want.Maps[0].Cells) == 0 || want.Maps[0].Cells[0].New >= want.Maps[0].Cells[0].Old {
		t.Fatalf("a steady -4 %% correction should lower the cell: %s", want.Summary)
	}
	for _, tc := range []struct {
		name  string
		spoil func(r *boostRow)
		named string
	}{
		{"correction at 250 %", func(r *boostRow) { r.integ = 250 }, "wastegate correction"},
		{"correction at -99 %", func(r *boostRow) { r.integ = -99 }, "wastegate correction"},
		{"duty at 300 %", func(r *boostRow) { r.duty = 300 }, "wastegate duty"},
		{"engine speed at 64,000 rpm", func(r *boostRow) { r.rpm = 64000 }, "engine speed"},
		{"manifold pressure at 6,500 kPa", func(r *boostRow) { r.mapv = 6500 }, "manifold pressure"},
		{"boost target at 6,500 kPa", func(r *boostRow) { r.target = 6500 }, "boost target"},
		{"throttle at 400 %", func(r *boostRow) { r.tps = 400 }, "throttle"},
	} {
		rs := clean()
		tc.spoil(&rs[25])
		p := run(rs)
		if len(p.Maps[0].Cells) != len(want.Maps[0].Cells) {
			t.Errorf("%s: %d cell(s) change, %d without the bad sample (%s)", tc.name, len(p.Maps[0].Cells), len(want.Maps[0].Cells), p.Summary)
			continue
		}
		for i, c := range p.Maps[0].Cells {
			w := want.Maps[0].Cells[i]
			if c.Row != w.Row || c.Col != w.Col || c.New != w.New {
				t.Errorf("%s: cell %d,%d goes to %v; without the bad sample cell %d,%d goes to %v", tc.name, c.Row, c.Col, c.New, w.Row, w.Col, w.New)
			}
		}
		if p.Samples.Rejected["implausible reading"] != 1 {
			t.Errorf("%s: the sample is not counted as left out: %v", tc.name, p.Samples.Rejected)
		}
		f := finding(p.Findings, "Implausible readings left out", "")
		if f == nil || f.Severity != Warn || !strings.Contains(f.Detail, tc.named) {
			t.Errorf("%s: no warning that names the reading: %+v", tc.name, f)
		}
		if f := finding(p.Findings, "Boost reached the fuel-cut limit", ""); f != nil {
			t.Errorf("%s: the bad sample is reported as boost at the fuel-cut limit: %s", tc.name, f.Detail)
		}
	}
}

// A column that is something else than engine speed (a counter, a time
// stamp) used to make one report line per 500 "rpm" and sort them slowly:
// the analysis did not come back for a long log.
func TestBoostGarbageEngineSpeedIsLeftOut(t *testing.T) {
	_, cal := synth(t)
	const n = 200000
	l := handLog("counter as engine speed", n, map[string]func(i int) float64{
		logdata.RPM:         func(i int) float64 { return float64(i) * 700 },
		logdata.TPS:         konst(100),
		logdata.MAP:         konst(200),
		logdata.BoostTarget: konst(205),
		logdata.WGDuty:      konst(40),
		logdata.Baro:        konst(100),
		// The fixture isolates boost-control behavior with verified, quiet
		// knock channels and a wideband exactly at the command.
		logdata.Knock: konst(0), logdata.FineKnock: konst(0), logdata.IAM: konst(1),
		logdata.Lambda: konst(.8), logdata.LambdaTarget: konst(.8),
	})
	p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	bins, _ := p.Extra["byRpm"].([]BoostBin)
	if len(bins) > 21 {
		t.Errorf("%d report lines by engine speed; no engine covers more than 21 bands of 500 rpm", len(bins))
	}
	if got := p.Samples.Rejected["implausible reading"]; got < n-20 {
		t.Errorf("%d of %d samples left out as implausible; all but the first 15 lie above 10,000 rpm", got, n)
	}
	if f := finding(p.Findings, "Implausible readings left out", ""); f == nil || !strings.Contains(f.Detail, "engine speed") {
		t.Errorf("no warning about the engine speed column: %+v", f)
	}
}

// The limit of one pass holds for the value that is stored, not only for the
// value before it is rounded onto what the ECU can store. And rounding must
// not move a cell against the correction.
func TestBoostPerPassLimitHoldsAfterRounding(t *testing.T) {
	f, cal := synth(t)
	for _, tc := range []struct {
		integ    float64
		raise    float64
		lower    float64
		wantMove bool
	}{
		{+5, 3, 6, true},
		{+12, 0.5, 6, true},
		{+12, 1, 6, true},
		{+12, 2, 6, true},
		{+12, 4.3, 6, true},
		{+12, 6, 6, true},
		{+12, 0.2, 6, false}, // less than one storable step
		{-12, 3, 0.5, true},
		{-12, 3, 1, true},
		{-12, 3, 3.3, true},
		{-12, 3, 6, true},
		{-30, 3, 12, true},
		{-12, 3, 0.2, false},
	} {
		opt := DefaultBoostOptions()
		opt.MaxRaise, opt.MaxLower, opt.Gain = tc.raise, tc.lower, 1
		rs := append(append(offBoost(5), steady(cal, 60, 4000, 0, tc.integ)...), offBoost(5)...)
		p, err := Boost(cal, []*logdata.Log{monitoredBoostDrive("steady", rs, true)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if moved := len(p.Maps[0].Cells) > 0; moved != tc.wantMove {
			t.Errorf("correction %+v, limits +%v/-%v: cells change = %v, want %v (%s)", tc.integ, tc.raise, tc.lower, moved, tc.wantMove, p.Summary)
		}
		for _, c := range p.Maps[0].Cells {
			d := c.New - c.Old
			if d > tc.raise+1e-9 || d < -tc.lower-1e-9 {
				t.Errorf("correction %+v, limits +%v/-%v: cell %d,%d moves %+.3f (%s)", tc.integ, tc.raise, tc.lower, c.Row, c.Col, d, c.Reason)
			}
			if d*tc.integ <= 0 {
				t.Errorf("correction %+v: cell %d,%d moves %+.3f, against the correction", tc.integ, c.Row, c.Col, d)
			}
		}
	}

	// A cell whose value lies between two storable values, and a correction
	// smaller than the way to the nearer one on the far side: rounding would
	// carry the cell down although the ECU added duty.
	const r, c = 4, 7
	if err := f.Map(model.WGBase).SetText(r, c, "49.9"); err != nil {
		t.Fatal(err)
	}
	cal = model.Bind(f)
	opt := DefaultBoostOptions()
	opt.Gain = 0.03
	rs := append(append(offBoost(5), steady(cal, 60, 4000, 0, +1.2)...), offBoost(5)...)
	p, err := Boost(cal, []*logdata.Log{monitoredBoostDrive("small step", rs, true)}, opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range p.Maps[0].Cells {
		if ch.New < ch.Old {
			t.Errorf("cell %d,%d goes from %v to %v although the ECU added duty there", ch.Row, ch.Col, ch.Old, ch.New)
		}
	}

	// Nothing applied: no cell may change, whatever rounding would do.
	opt = DefaultBoostOptions()
	opt.Gain = 0
	p, err = Boost(cal, []*logdata.Log{monitoredBoostDrive("share of zero", rs, true)}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Errorf("%d cell(s) change with a share of zero applied", p.Changes())
	}
}
