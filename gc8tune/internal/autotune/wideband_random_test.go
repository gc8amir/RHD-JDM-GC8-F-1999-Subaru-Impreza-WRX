package autotune

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// A pull with a lean spell in it, drawn at random, and what its generator
// knows about it. The drive is two logs: a cruise in closed loop with fuel
// trims of -6 % at every point of the MAF curve the pull crosses and at the
// engine speeds and the load of the pull, and the pull itself between a few
// seconds of light running. In the pull the ECU commands lambda 0.80. The
// mixture is on target or 5 % rich except in a window of 1.2 s or more that
// lies at least 0.7 s inside the pull, where it is lean by a set percentage.
// The wideband shows the mixture late.
//
// What varies: how often the log was written, whether the pull is at one
// point of the curve or a sweep through second gear, how many rows lie
// between two wideband readings, whether the commanded mixture and the fuel
// trims are in the pull log, the throttle (at part throttle on boost the
// program cannot tell closed loop from power mode without the commanded
// mixture), whether the engine was warm, how far off the delay setting is,
// and the form of the file: as the logger wrote it, with the wideband merged
// in from a second log, or with rows that lost their airflow and engine
// speed fields.
type leanPull struct {
	step     float64
	quick    bool    // a sweep from 3.2 V to 4.6 V; otherwise one point of the curve
	point    float64 // MAF voltage of a pull at one point
	every    int     // a wideband reading on every "every"-th row
	phase    int
	target   bool   // the commanded mixture is in the pull log
	trims    string // "both", "no long-term", "none"
	tps      float64
	coolant  float64
	form     string  // "as logged", "merged", "holes"
	off      float64 // merged: how much later the wideband's rows are stamped
	base     float64 // lambda outside the window
	leanPct  float64 // % leaner than commanded inside the window
	from, to float64 // the pull, seconds into the pull log
	w0, w1   float64 // the window
	delay    float64 // how late the wideband shows the mixture
	setting  float64 // the delay setting of the analyses
}

const leanPullTarget = 0.80

func (lp *leanPull) String() string {
	shape := fmt.Sprintf("at %.2f V", lp.point)
	if lp.quick {
		shape = "sweep 3.2-4.6 V"
	}
	return fmt.Sprintf("pull of %.1f s %s, logged every %.2f s, wideband on every %d. row, %.0f %% lean from %.2f s to %.2f s of it (lambda %.3f outside), commanded mixture logged: %v, trims: %s, throttle %.0f %%, coolant %.0f °C, file %s (wideband rows %.2f s later), wideband late by %.2f s, setting %.2f s",
		lp.to-lp.from, shape, lp.step, lp.every, lp.leanPct, lp.w0-lp.from, lp.w1-lp.from, lp.base, lp.target, lp.trims, lp.tps, lp.coolant, lp.form, lp.off, lp.delay, lp.setting)
}

func drawLeanPull(rng *rand.Rand, cal *model.Cal) *leanPull {
	between := func(lo, hi float64) float64 { return lo + rng.Float64()*(hi-lo) }
	tbl := cal.Table(model.MAFScale)
	lp := &leanPull{
		step:    []float64{0.05, 0.1, 0.25}[rng.Intn(3)],
		quick:   rng.Intn(2) == 0,
		every:   []int{1, 1, 2, 3, 5, 10}[rng.Intn(6)],
		target:  rng.Intn(3) != 0,
		trims:   []string{"both", "both", "no long-term", "none"}[rng.Intn(4)],
		tps:     []float64{100, 100, 50}[rng.Intn(3)],
		coolant: []float64{90, 90, 66}[rng.Intn(3)],
		form:    []string{"as logged", "as logged", "merged", "holes"}[rng.Intn(4)],
		base:    []float64{leanPullTarget, 0.76}[rng.Intn(2)],
		from:    4,
		delay:   between(0, 0.3),
	}
	lp.phase = rng.Intn(lp.every)
	if lp.form == "merged" {
		lp.off = []float64{0, 0.03}[rng.Intn(2)]
	}
	// Lean by 6 to 22 % or by 32 to 40 %: clear of the limit for trims
	// (25 %) and of the 30 % that reads lambda 1.04, which is where a
	// reading without the commanded mixture starts to count as lean.
	lp.leanPct = between(6, 22)
	if rng.Intn(2) == 0 {
		lp.leanPct = between(32, 40)
	}
	// A point of the curve between 3.3 V and 4.5 V.
	var points []float64
	for _, x := range tbl.X {
		if x >= 3.3 && x <= 4.5 {
			points = append(points, x)
		}
	}
	lp.point = points[rng.Intn(len(points))]
	rows := math.Round(between(2.8, 6) / lp.step)
	lp.to = lp.from + rows*lp.step
	lp.w0 = between(lp.from+0.7, lp.to-0.7-1.2)
	lp.w1 = between(lp.w0+1.2, lp.to-0.7)
	lp.setting = math.Max(0, lp.delay+lp.off+between(-0.05, 0.05))
	return lp
}

// leanPullRPM is the engine speed that goes with a MAF voltage in these
// drives: 2800 rpm at 3.2 V, 6800 rpm at 4.6 V.
func leanPullRPM(volts float64) float64 { return 2800 + (volts-3.2)/(4.6-3.2)*4000 }

// columnLog builds a log from times and columns.
func columnLog(name string, times []float64, cols map[string][]float64) *logdata.Log {
	l := &logdata.Log{Name: name, Time: times, Gap: make([]bool, len(times))}
	for _, info := range logdata.Known {
		if d, ok := cols[info.Key]; ok {
			l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: d})
		}
	}
	return l
}

// logs builds the two logs. With lean=false the window is left out: the
// mixture is the same from the first row of the pull to the last. That is
// the drive to compare with.
func (lp *leanPull) logs(cal *model.Cal, lean bool) []*logdata.Log {
	tbl := cal.Table(model.MAFScale)
	// The cruise: eight seconds at every point of the curve from 3.1 V to
	// 4.7 V, ten rows a second, every channel, the engine warm, below 5000
	// rpm: closed-loop trims from 5000 rpm on size nothing (line 16b).
	var ct []float64
	cc := map[string][]float64{}
	add := func(m map[string][]float64, k string, v float64) { m[k] = append(m[k], v) }
	for _, x := range tbl.X {
		if x < 3.1 || x > 4.7 {
			continue
		}
		for i := 0; i < 80; i++ {
			ct = append(ct, float64(len(ct))*0.1)
			add(cc, logdata.MAFVolts, x)
			add(cc, logdata.MAF, cal.Airflow(x))
			add(cc, logdata.RPM, math.Min(leanPullRPM(x), 4900))
			add(cc, logdata.Load, 2.4)
			add(cc, logdata.TPS, 22)
			add(cc, logdata.ECT, 90)
			add(cc, logdata.STFT, -6+0.5*math.Sin(float64(len(ct))))
			add(cc, logdata.LTFT, 0)
			add(cc, logdata.LambdaTarget, 1)
			add(cc, logdata.Lambda, 1)
		}
	}
	cruise := columnLog("cruise", ct, cc)

	// The pull log.
	mixture := func(at float64) float64 {
		switch {
		case at < lp.from || at >= lp.to:
			return 1
		case lean && at >= lp.w0 && at <= lp.w1:
			return leanPullTarget * (1 + lp.leanPct/100)
		}
		return lp.base
	}
	n := int(math.Round((lp.to + 4) / lp.step))
	pt := make([]float64, n)
	pc := map[string][]float64{}
	for i := 0; i < n; i++ {
		at := float64(i) * lp.step
		pt[i] = at
		in := at >= lp.from-1e-9 && at < lp.to-1e-9
		volts, rpm, load, tps, stft, target := 2.6, 3000.0, 0.9, 22.0, -6+0.5*math.Sin(float64(i)), 1.0
		if in {
			volts = lp.point
			if lp.quick {
				volts = 3.2 + (at-lp.from)/(lp.to-lp.from)*(4.6-3.2)
			}
			rpm, load, tps, stft, target = leanPullRPM(volts), 2.4, lp.tps, 0, leanPullTarget
		}
		hole := lp.form == "holes" && in && i%3 == 1
		if hole {
			add(pc, logdata.MAFVolts, math.NaN())
			add(pc, logdata.MAF, math.NaN())
			add(pc, logdata.RPM, math.NaN())
		} else {
			add(pc, logdata.MAFVolts, volts)
			add(pc, logdata.MAF, cal.Airflow(volts))
			add(pc, logdata.RPM, rpm)
		}
		add(pc, logdata.Load, load)
		add(pc, logdata.TPS, tps)
		add(pc, logdata.ECT, lp.coolant)
		if lp.trims != "none" {
			add(pc, logdata.STFT, stft)
		}
		if lp.trims == "both" {
			add(pc, logdata.LTFT, 0)
		}
		if lp.target {
			add(pc, logdata.LambdaTarget, target)
		}
		wb := math.NaN()
		if i%lp.every == lp.phase {
			wb = mixture(at - lp.delay)
		}
		add(pc, logdata.Lambda, wb)
	}
	pull := nominalMixtureProtection(columnLog("pull", pt, pc))
	if lp.form == "merged" {
		pull = lp.merge(pull)
	}
	return []*logdata.Log{cruise, pull}
}

// merge moves every wideband reading of a log to a row of its own, stamped
// off seconds later, as a wideband log merged in by time would have it.
func (lp *leanPull) merge(src *logdata.Log) *logdata.Log {
	lam := src.Get(logdata.Lambda)
	type row struct {
		at  float64
		src int  // row of the source
		wb  bool // a row of the wideband
	}
	var rows []row
	for i, at := range src.Time {
		rows = append(rows, row{at, i, false})
		if !math.IsNaN(lam[i]) {
			rows = append(rows, row{at + lp.off, i, true})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].at < rows[j].at })
	times := make([]float64, len(rows))
	cols := map[string][]float64{}
	for k, r := range rows {
		times[k] = r.at
		for _, c := range src.Channels {
			v := math.NaN()
			if (c.Key == logdata.Lambda) == r.wb {
				v = c.Data[r.src]
			}
			cols[c.Key] = append(cols[c.Key], v)
		}
	}
	return columnLog(src.Name, times, cols)
}

// leanRows works out, from the pull log as it was written, which samples of
// the pull the wideband read lean on, by the rule the documents give: a
// sample is judged by the two wideband readings around its moment (its time
// plus the delay setting), each of which counts when it lies within half a
// second of that moment. sees are the samples for which one of the two is a
// reading from the lean window; both are those for which the two readings
// are both from the window and no more than half a second apart, so that
// the value read between them is lean as well.
func (lp *leanPull) leanRows(pull *logdata.Log) (sees, both []int) {
	// The half second of the documents, written out here and not read from
	// the program, so that the test holds the program to the number.
	const halfSecond = 0.5
	lam := pull.Get(logdata.Lambda)
	type reading struct {
		at   float64
		lean bool
	}
	var rd []reading
	for i, v := range lam {
		if math.IsNaN(v) {
			continue
		}
		shown := pull.Time[i] - lp.off - lp.delay // the moment whose mixture this reading shows
		rd = append(rd, reading{pull.Time[i], shown >= lp.w0 && shown <= lp.w1})
	}
	volts, rpm := pull.Get(logdata.MAFVolts), pull.Get(logdata.RPM)
	for i, at := range pull.Time {
		if at < lp.from-1e-9 || at >= lp.to-1e-9 || math.IsNaN(volts[i]) || math.IsNaN(rpm[i]) {
			continue
		}
		t := at + lp.setting
		k := sort.Search(len(rd), func(j int) bool { return rd[j].at > t }) // the first reading after t
		var a, b *reading
		if k > 0 {
			a = &rd[k-1]
		}
		if a != nil && a.at == t {
			b = a
		} else if k < len(rd) {
			b = &rd[k]
		}
		aNear := a != nil && t-a.at <= halfSecond-1e-9
		bNear := b != nil && b.at-t <= halfSecond-1e-9
		if aNear && a.lean || bNear && b.lean {
			sees = append(sees, i)
		}
		if aNear && bNear && a.lean && b.lean && b.at-a.at <= halfSecond-1e-9 {
			both = append(both, i)
		}
	}
	return sees, both
}

// What the analyses promise about a wideband that read lean in power mode,
// put to drives drawn at random. For every drive the test works out from the
// file which samples the wideband read lean on, and asks:
//
//   - the airflow analysis takes no airflow out of a point of the curve such
//     a sample falls on, and names the reading in a finding;
//   - the fuelling check reports the lean mixture as a serious finding, or,
//     where the commanded mixture is not in the log and the reading is not
//     lean of every mixture the ECU can have commanded, warns that the
//     reading could not be judged;
//   - the fuelling check, allowed to take fuel out, takes none out of a cell
//     such a sample falls on.
//
// Which rule holds a point depends on the drive: a reading that cannot be
// judged (no commanded mixture, no long-term trim, power mode not known)
// holds on any sample; one beyond the limit for trims holds on any sample of
// a lean spell this long; one inside the limit holds where the lean readings
// are close enough together to make half a second of lean samples, which is
// asked only of files with a reading every quarter second or more often.
//
// Each drive is run a second time without the lean window. Where the points
// in question lose airflow or fuel then, the lean reading is what kept them,
// and the test fails when that stops happening often enough to mean
// anything.
func TestLeanWidebandPromisesOnRandomPulls(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	fb := cal.Table(model.FuelBase)
	rng := rand.New(rand.NewSource(20261206))
	rounds := 500
	if testing.Short() {
		rounds = 120
	}
	reach := map[string]int{}
	bad := map[string]int{}
	broken := func(kind string, lp *leanPull, format string, a ...any) {
		bad[kind]++
		if bad[kind] <= 3 {
			t.Errorf("%s: %s\n  drive: %v", kind, fmt.Sprintf(format, a...), lp)
		}
	}
	lost := func(p *Proposal, cells map[[2]int]bool) (n int) {
		for _, c := range p.Maps[0].Cells {
			if c.New < c.Old && cells[[2]int{c.Row, c.Col}] {
				n++
			}
		}
		return n
	}
	for round := 0; round < rounds; round++ {
		lp := drawLeanPull(rng, cal)
		logs := lp.logs(cal, true)
		pull := logs[1]
		sees, both := lp.leanRows(pull)
		if len(sees) == 0 {
			reach["drives without a lean reading in the window (nothing asked)"]++
			continue
		}
		volts, rpm, load, tps := pull.Get(logdata.MAFVolts), pull.Get(logdata.RPM), pull.Get(logdata.Load), pull.Get(logdata.TPS)

		// Which rule applies, from what the log holds.
		known, unknown := 0, 0
		if !lp.target {
			for _, i := range sees {
				switch cal.PE(rpm[i], load[i], tps[i]) {
				case model.PEOn:
					known++
				case model.PEMaybe:
					unknown++
				}
			}
			if known+unknown != len(sees) || known > 0 && unknown > 0 {
				reach["drives in which the maps put the pull in closed loop or in both states (nothing asked)"]++
				continue
			}
		}
		rule, rows, title := "", sees, ""
		switch {
		case unknown > 0:
			rule, title = "power mode not known", "Wideband reading where power mode cannot be told"
		case !lp.target:
			rule, title = "no commanded mixture", "Wideband reading without the commanded mixture"
		case lp.leanPct > 25:
			rule, title = "beyond the limit for trims", "Wideband read very lean in power mode"
		case lp.trims != "both":
			rule, title = "no long-term trim", "Wideband reading without the long-term trim"
		default:
			rule, title = "lean inside the limit", "Wideband read lean in power mode for a while"
			rows = both
			span := 0.0
			if len(both) > 0 {
				span = pull.Time[both[len(both)-1]] - pull.Time[both[0]]
			}
			if float64(lp.every)*lp.step > 0.25+1e-9 || span < 0.6 {
				reach["drives lean inside the limit with readings too far apart (airflow not asked)"]++
				rows = nil
			}
		}
		reach["drives asked, rule: "+rule]++
		reach["drives asked, file "+lp.form]++

		mo := DefaultMAFOptions()
		mo.WidebandDelay = lp.setting
		fo := DefaultFuelOptions()
		fo.WidebandDelay, fo.Correct, fo.AllowLeaner = lp.setting, true, true
		control := lp.logs(cal, false)

		// The airflow analysis.
		if rows != nil {
			cells := map[[2]int]bool{}
			for _, i := range rows {
				for _, c := range shares(tbl.X, volts[i]) {
					cells[[2]int{0, c}] = true
				}
			}
			p, err := MAF(cal, logs, mo)
			if err != nil {
				t.Fatal(err)
			}
			if n := lost(p, cells); n > 0 {
				broken("airflow taken out where the wideband read lean ("+rule+")", lp, "%d of %d point(s) of the curve lose airflow; summary: %s; samples left out: %v", n, len(cells), p.Summary, p.Samples.Rejected)
			}
			if !hasFinding(p.Findings, title) {
				broken("airflow analysis without its finding ("+rule+")", lp, "no finding %q; warnings %v, serious %v", title, findings(p, Warn), findings(p, Danger))
			}
			if lp.coolant < 70 && (rule == "beyond the limit for trims" || rule == "lean inside the limit") && !hasFinding(p.Findings, "before the engine was warm") {
				broken("airflow analysis without the note on a cold engine", lp, "findings %v / %v", findings(p, Warn), findings(p, Info))
			}
			if lp.form == "merged" != hasFinding(p.Findings, "Rows without an engine channel") {
				broken("airflow analysis, note on rows without an engine channel", lp, "file %s, note %v", lp.form, hasFinding(p.Findings, "Rows without an engine channel"))
			}
			reach["airflow: points kept"] += len(cells)
			if q, err := MAF(cal, control, mo); err == nil {
				if n := lost(q, cells); n > 0 {
					reach["airflow: points kept that lose airflow without the lean window"] += n
					reach["airflow: drives in which the lean window is what kept a point, rule: "+rule]++
				}
			}
		}

		// The fuelling check.
		f, err := Fuel(cal, logs, fo)
		if err != nil {
			t.Fatal(err)
		}
		want := "Leaner than commanded under load"
		if !lp.target {
			leanest := 0.0
			for _, i := range sees {
				ref, ok := cal.LeanestCommanded(rpm[i], load[i])
				if !ok {
					t.Fatal("the made-up tune has no power-mode targets")
				}
				leanest = math.Max(leanest, ref)
			}
			switch lam := leanPullTarget * (1 + lp.leanPct/100); {
			case lam > leanest*1.045:
				want = "Lean under load, commanded mixture not logged"
			case lam < leanest*1.035 && unknown > 0:
				want = "Wideband reading where power mode cannot be told"
			case lam < leanest*1.035:
				want = "Wideband reading without the commanded mixture"
			default:
				want = ""
			}
		}
		if want != "" && !hasFinding(f.Findings, want) {
			broken("fuelling check without its finding", lp, "no finding %q; serious %v, warnings %v; samples left out: %v", want, findings(f, Danger), findings(f, Warn), f.Samples.Rejected)
		}
		if want != "" {
			reach["fuelling: finding asked: "+want]++
		}
		fcells := map[[2]int]bool{}
		for _, i := range sees {
			for _, r := range shares(fb.Y, rpm[i]) {
				for _, c := range shares(fb.X, load[i]) {
					fcells[[2]int{r, c}] = true
				}
			}
		}
		if n := lost(f, fcells); n > 0 {
			broken("fuel taken out where the wideband read lean", lp, "%d cell(s) lose fuel; summary: %s", n, f.Summary)
		}
		reach["fuelling: cells kept"] += len(fcells)
		if q, err := Fuel(cal, control, fo); err == nil {
			if n := lost(q, fcells); n > 0 {
				reach["fuelling: cells kept that lose fuel without the lean window"] += n
			}
		}
	}

	var keys []string
	for k := range reach {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "\n  %6d  %s", reach[k], k)
	}
	t.Logf("%d rounds; promises broken, by kind: %v; reached:%s", rounds, bad, b.String())
	for _, least := range []struct {
		what  string
		share float64 // of the rounds
	}{
		{"drives asked, rule: power mode not known", 0.02},
		{"drives asked, rule: no commanded mixture", 0.05},
		{"drives asked, rule: beyond the limit for trims", 0.1},
		{"drives asked, rule: no long-term trim", 0.05},
		{"drives asked, rule: lean inside the limit", 0.05},
		{"drives asked, file merged", 0.1},
		{"drives asked, file holes", 0.1},
		{"airflow: points kept that lose airflow without the lean window", 0.5},
		{"airflow: drives in which the lean window is what kept a point, rule: beyond the limit for trims", 0.03},
		{"airflow: drives in which the lean window is what kept a point, rule: lean inside the limit", 0.01},
		{"fuelling: cells kept that lose fuel without the lean window", 0.03},
		{"fuelling: finding asked: Leaner than commanded under load", 0.3},
		{"fuelling: finding asked: Lean under load, commanded mixture not logged", 0.03},
	} {
		if got, wanted := reach[least.what], int(least.share*float64(rounds)); got < wanted {
			t.Errorf("%q happened %d time(s) in %d rounds, and at least %d are wanted: the drives no longer put that promise to the test", least.what, got, rounds, wanted)
		}
	}
}
