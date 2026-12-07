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

// wildLog builds a random, often hostile log: channels come and go, values
// walk, stand still, turn into NaN, change sign or jump to the largest number
// a float holds, and the clock can stand still, crawl or jump.
func wildLog(rng *rand.Rand, n int) *logdata.Log {
	l := &logdata.Log{Name: "wild"}
	l.Time = make([]float64, n)
	l.Gap = make([]bool, n)
	mode := rng.Intn(5)
	tm := 0.0
	for i := 0; i < n; i++ {
		switch mode {
		case 0: // constant time
		case 1:
			tm += 0.1
		case 2:
			tm += rng.Float64() * 0.3
		case 3:
			if rng.Intn(20) == 0 {
				tm += 30
				l.Gap[i] = true
			} else {
				tm += 0.05
			}
		case 4:
			tm += 1e-9
		}
		l.Time[i] = tm
	}
	type gen struct {
		key      string
		lo, hi   float64
		walk     float64
		wild     float64
		presence float64
	}
	gens := []gen{
		{logdata.RPM, 0, 7500, 150, 1e6, 0.97},
		{logdata.Load, 0, 3.2, 0.1, 1e3, 0.9},
		{logdata.MAF, 0, 300, 8, 1e5, 0.8},
		{logdata.MAFVolts, 0, 5, 0.1, 50, 0.8},
		{logdata.MAP, 20, 260, 6, 1e5, 0.9},
		{logdata.Baro, 60, 105, 0.1, 1e4, 0.5},
		{logdata.TPS, 0, 100, 6, 1e4, 0.95},
		{logdata.ECT, -10, 110, 0.5, 1e4, 0.8},
		{logdata.IAT, -10, 80, 0.5, 1e4, 0.6},
		{logdata.Knock, -8, 0, 0.7, 100, 0.85},
		{logdata.FineKnock, -6, 2, 0.2, 100, 0.6},
		{logdata.IAM, 0, 1, 0.02, 16, 0.7},
		{logdata.STFT, -25, 25, 1.5, 1e3, 0.9},
		{logdata.LTFT, -15, 15, 0.1, 1e3, 0.7},
		{logdata.Lambda, 0.6, 1.5, 0.02, 20, 0.6},
		{logdata.LambdaTarget, 0.7, 1.0, 0.02, 20, 0.6},
		{logdata.O2Front, 0, 1, 0.1, 10, 0.6},
		{logdata.InjPW, 0, 20, 0.5, 1e3, 0.5},
		{logdata.WGDuty, 0, 100, 3, 1e4, 0.8},
		{logdata.WGIntegral, -20, 20, 1.5, 1e4, 0.5},
		{logdata.BoostTarget, 90, 230, 4, 1e4, 0.6},
	}
	style := rng.Intn(4)
	for _, g := range gens {
		if rng.Float64() > g.presence {
			continue
		}
		d := make([]float64, n)
		v := g.lo + rng.Float64()*(g.hi-g.lo)
		hold := rng.Intn(3) == 0
		for i := range d {
			if !hold {
				v += rng.NormFloat64() * g.walk
				if v < g.lo {
					v = g.lo
				}
				if v > g.hi {
					v = g.hi
				}
			}
			x := v
			switch style {
			case 1:
				if rng.Intn(15) == 0 {
					x = math.NaN()
				}
			case 2:
				if rng.Intn(40) == 0 {
					x = (rng.Float64()*2 - 1) * g.wild
				}
			case 3:
				switch rng.Intn(60) {
				case 0:
					x = math.NaN()
				case 1:
					x = (rng.Float64()*2 - 1) * g.wild
				case 2:
					x = -x
				case 3:
					x = 1e300 * (rng.Float64()*2 - 1)
				case 4, 5:
					x = 1.7e308 * float64(1-2*rng.Intn(2))
				}
			}
			d[i] = x
		}
		l.Add(&logdata.Channel{Name: g.key, Key: g.key, Data: d})
	}
	return l
}

// pick returns a setting between lo and hi, often exactly one of the two.
func pick(rng *rand.Rand, lo, hi float64) float64 {
	switch rng.Intn(6) {
	case 0:
		return lo
	case 1:
		return hi
	}
	return lo + rng.Float64()*(hi-lo)
}

// settings is one draw of the settings of the four analyses.
type settings struct {
	maf   MAFOptions
	knock KnockOptions
	boost BoostOptions
	fuel  FuelOptions
}

// wideSettings draws every setting from its whole range, often exactly one
// end of it.
func wideSettings(rng *rand.Rand) settings {
	var s settings
	s.maf = MAFOptions{MinECT: pick(rng, 0, 110), MaxTPSRate: pick(rng, 1, 200), MaxAirRate: pick(rng, 0.01, 5), SettleTime: pick(rng, 0, 10), MinWeight: pick(rng, 5, 60), Deadband: pick(rng, 0, 20), MaxChange: pick(rng, 0, 25), Gain: pick(rng, 0, 1), Smooth: rng.Intn(2) == 0, Taper: rng.Intn(9), FillGap: rng.Intn(9), OpenLoop: rng.Intn(2) == 0, WidebandDelay: pick(rng, 0, 2), MaxTrim: pick(rng, 5, 40)}
	s.knock = KnockOptions{MinEvents: 1 + rng.Intn(50), DeepEvent: pick(rng, 0.5, 20), MinLoad: pick(rng, 0, 2), MaxChange: pick(rng, 0, 10), Step: pick(rng, 0.1, 5), Margin: pick(rng, 0, 5), Target: []string{"auto", "base", "learned"}[rng.Intn(3)], MirrorB: rng.Intn(2) == 0, Advance: rng.Intn(2) == 0, AdvanceStep: pick(rng, 0.1, 2), AdvanceTime: pick(rng, 1, 600), MinECT: pick(rng, 0, 110)}
	s.boost = BoostOptions{MinTPS: pick(rng, 10, 100), NearTarget: pick(rng, 1, 20), MaxRate: pick(rng, 1, 200), MinWeight: pick(rng, 2, 30), Deadband: pick(rng, 0, 20), Gain: pick(rng, 0, 1), MaxLower: pick(rng, 0, 20), MaxRaise: pick(rng, 0, 6), Overshoot: pick(rng, 2, 50), LimitGap: pick(rng, 0, 50)}
	s.fuel = FuelOptions{WidebandDelay: pick(rng, 0, 2), MinWeight: pick(rng, 2, 30), Correct: true, AllowLeaner: rng.Intn(2) == 0, Deadband: pick(rng, 0, 20), MaxChange: pick(rng, 0, 10), Gain: pick(rng, 0, 1), HighLoad: pick(rng, 0.3, 4), RichVolts: pick(rng, 0.3, 1), DutyWarn: pick(rng, 50, 100)}
	return s
}

// promises checks what the four analyses suggest against what they promise,
// and counts how often each promise was put to the test.
type promises struct {
	t        *testing.T
	cal, ref *model.Cal
	bad      map[string]int // promises broken, by kind
	reach    map[string]int // how often the things the promises are about happened
}

func newPromises(t *testing.T) *promises {
	t.Helper()
	_, cal := synth(t)
	fref, _ := synth(t)
	// The reference carries 3° more base spark than the current tune.
	lowerAll(t, fref, -3, model.SparkBase, model.SparkBaseB, "base_spark_aet")
	return &promises{t: t, cal: cal, ref: model.Bind(fref), bad: map[string]int{}, reach: map[string]int{}}
}

// broken records a broken promise. The first three of a kind are printed.
func (pr *promises) broken(kind, format string, a ...any) {
	pr.bad[kind]++
	if pr.bad[kind] <= 3 {
		pr.t.Errorf("%s: %s", kind, fmt.Sprintf(format, a...))
	}
}

// summary prints what was broken and what was reached.
func (pr *promises) summary(rounds int) {
	var keys []string
	for k := range pr.reach {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&b, "\n  %6d  %s", pr.reach[k], k)
	}
	pr.t.Logf("%d rounds; promises broken, by kind: %v; reached:%s", rounds, pr.bad, b.String())
}

// check runs the four analyses on the logs and checks every suggestion.
// Whatever the logs hold, a suggestion is a number, stays within the limit
// of one pass, points the way the evidence points, and keeps the promises of
// its module (no timing added unless asked, never past the reference, no
// duty above the maximum duty table, no fuel removed unless allowed).
//
// With tr, what the generator of the logs knows about them, the promises
// that depend on what the engine did are checked too: timing is restored
// only where the engine ran long enough without knock, away from any retard
// and from logs that show all of it; timing is removed only where retard
// was read; duty changes only where boost was on target and is not raised
// at an engine speed where boost overshot; and a point of the MAF curve does
// not lose more airflow than its own power-mode data supports.
func (pr *promises) check(round int, logs []*logdata.Log, s settings, tr *truth) {
	defer func() {
		if r := recover(); r != nil {
			pr.broken("PANIC", "round %d: %v", round, r)
		}
	}()
	pr.maf(round, logs, s.maf, tr)
	pr.knock(round, logs, s.knock, tr)
	pr.boost(round, logs, s.boost, tr)
	pr.fuel(round, logs, s.fuel)
}

func (pr *promises) maf(round int, logs []*logdata.Log, mo MAFOptions, tr *truth) {
	p, err := MAF(pr.cal, logs, mo)
	if err != nil {
		return
	}
	bias := pr.cal.MAFBiasValue()
	moved := map[int]float64{} // % of airflow by which a cell moves
	for _, c := range p.Maps[0].Cells {
		if nan(c.New) {
			pr.broken("MAF NaN", "round %d cell %d: %v", round, c.Col, c.New)
			continue
		}
		flow := c.Old - bias
		if flow <= 0 {
			pr.broken("MAF zero-flow cell changed", "round %d cell %d %v->%v", round, c.Col, c.Old, c.New)
			continue
		}
		pc := ((c.New-bias)/flow - 1) * 100
		moved[c.Col] = pc
		if tol := math.Max(0.3, 100*0.02/flow); math.Abs(pc) > mo.MaxChange+tol {
			pr.broken("MAF limit", "round %d cell %d: %+.2f %% with limit %v (%s)", round, c.Col, pc, mo.MaxChange, c.Reason)
		}
		if pc > 0 {
			pr.reach["airflow: cells that gain airflow"]++
		} else {
			pr.reach["airflow: cells that lose airflow"]++
		}
	}
	if tr == nil {
		return
	}
	tbl := pr.cal.Table(model.MAFScale)
	floor, sure := tr.mafFloor(mo)
	for k := range floor {
		flow := tbl.Z[0][k] - bias
		if !sure[k] || flow <= 0 {
			continue
		}
		pr.reach["airflow: cells with power-mode data"]++
		if pc, tol := moved[k], math.Max(0.05, 100*0.01/flow); pc < floor[k]-tol {
			pr.broken("MAF takes out more airflow than the power-mode data of the cell supports", "round %d cell %d (%.2f V): %+.2f %%, and the power-mode data leaves room for %+.2f %%", round, k, tbl.X[k], pc, floor[k])
		}
	}
	if findingText(p, "Closed-loop and power-mode data disagree") != "" {
		pr.reach["airflow: rounds in which closed loop asked for less than the power-mode data supports"]++
	}
	for _, title := range []string{"Wideband read very lean in power mode", "Wideband reading without the commanded mixture"} {
		if text := findingText(p, title); text != "" && !strings.Contains(text, "(0 kept") {
			pr.reach["airflow: rounds in which a wideband reading that sizes nothing kept a cell"]++
			break
		}
	}
}

func (pr *promises) knock(round int, logs []*logdata.Log, ko KnockOptions, tr *truth) {
	p, err := Knock(pr.cal, pr.ref, logs, ko)
	if err != nil {
		return
	}
	rb, rl := pr.ref.Table(model.SparkBase), pr.ref.Table(model.SparkLearned)
	var quiet [][]float64
	var retard [][]bool
	var unread [][]string
	spoiled := ""
	if tr != nil {
		quiet, retard, spoiled = tr.quietSeconds(ko.MinECT), tr.retardCells(), tr.spoiled()
		spark := pr.cal.Table(model.SparkBase)
		unread = tr.unread(spark.Y, spark.X, func(s stretch) float64 { return s.load }, DefaultBoostOptions().MinTPS)
	}
	type key struct{ r, c int }
	removed := map[key]float64{}
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if nan(c.New) {
				pr.broken("Knock NaN", "round %d %s", round, mc.MapID)
				continue
			}
			d := c.New - c.Old
			if math.Abs(d) < 1e-9 {
				pr.broken("Knock lists a cell that does not change", "round %d %s[%d][%d] %v", round, mc.MapID, c.Row, c.Col, c.Old)
				continue
			}
			if d < 0 {
				if mc.MapID == model.SparkBase || mc.MapID == model.SparkLearned {
					removed[key{c.Row, c.Col}] += -d
				}
				if tr != nil && !retard[c.Row][c.Col] {
					pr.broken("Knock removes timing where no retard was read", "round %d %s[%d][%d] %v->%v (%s)", round, mc.MapID, c.Row, c.Col, c.Old, c.New, c.Reason)
				}
				continue
			}
			pr.reach["ignition: cells that gain timing"]++
			if !ko.Advance {
				pr.broken("Knock adds timing with restore off", "round %d %s[%d][%d] %v->%v", round, mc.MapID, c.Row, c.Col, c.Old, c.New)
			}
			if d > ko.AdvanceStep+0.051 {
				pr.broken("Knock restore step", "round %d %s[%d][%d] +%.2f with step %v", round, mc.MapID, c.Row, c.Col, d, ko.AdvanceStep)
			}
			if mc.MapID == model.SparkBase && c.New > rb.Z[c.Row][c.Col]+0.051 || mc.MapID == model.SparkLearned && c.New > rl.Z[c.Row][c.Col]+0.051 {
				pr.broken("Knock past reference", "round %d %s[%d][%d] %v", round, mc.MapID, c.Row, c.Col, c.New)
			}
			ev := p.Maps[0].Evidence[c.Row][c.Col]
			if ev.Seconds <= 0 {
				pr.broken("Knock restore without time on the cell", "round %d %s[%d][%d]", round, mc.MapID, c.Row, c.Col)
			}
			if ev.Min < 0 {
				pr.broken("Knock restore on a cell with retard logged", "round %d %s[%d][%d] min %v", round, mc.MapID, c.Row, c.Col, ev.Min)
			}
			if tr == nil {
				continue
			}
			if spoiled != "" {
				pr.broken("Knock restores timing from logs that rule it out", "round %d %s[%d][%d]: in one of the logs %s", round, mc.MapID, c.Row, c.Col, spoiled)
			}
			if mc.MapID == model.SparkBase && unread[c.Row][c.Col] != "" {
				pr.broken("Knock restores timing on a cell where a reading is missing", "round %d %s[%d][%d]: %s", round, mc.MapID, c.Row, c.Col, unread[c.Row][c.Col])
			}
			if quiet[c.Row][c.Col] < ko.AdvanceTime-1e-6 {
				pr.broken("Knock restores timing without the knock-free running asked for", "round %d %s[%d][%d]: the engine ran %.1f s nearest to this cell warm and without retard, and %.1f s are asked for", round, mc.MapID, c.Row, c.Col, quiet[c.Row][c.Col], ko.AdvanceTime)
			}
			for dr := -1; dr <= 1; dr++ {
				for dc := -1; dc <= 1; dc++ {
					rr, cc := c.Row+dr, c.Col+dc
					if rr >= 0 && rr < len(retard) && cc >= 0 && cc < len(retard[rr]) && retard[rr][cc] {
						pr.broken("Knock restores timing beside retard", "round %d %s[%d][%d]: retard was read with a share of cell [%d][%d]", round, mc.MapID, c.Row, c.Col, rr, cc)
					}
				}
			}
		}
	}
	pr.reach["ignition: cells that lose timing"] += len(removed)
	for k, v := range removed {
		if v > ko.MaxChange+0.051 {
			pr.broken("Knock removal limit", "round %d cell %v: %.2f° with limit %v", round, k, v, ko.MaxChange)
		}
	}
	if spoiled != "" && ko.Advance {
		if findingText(p, "Nothing restored") == "" {
			pr.broken("Knock does not say why nothing is restored", "round %d: in one of the logs %s", round, spoiled)
		}
		pr.reach["ignition: rounds in which a defect in a log ruled out restoring"]++
	}
	if findingText(p, "Timing not restored where a reading was missing") != "" {
		pr.reach["ignition: rounds in which a reading that is missing kept timing from being restored"]++
	}
}

func (pr *promises) boost(round int, logs []*logdata.Log, bo BoostOptions, tr *truth) {
	p, err := Boost(pr.cal, logs, bo)
	if err != nil {
		return
	}
	wmax := pr.cal.Table(model.WGMax)
	var overshot, retardAt []bool
	var onTarget [][]bool
	var unread [][]string
	if tr != nil {
		overshot, onTarget = tr.overshot(bo.MinTPS), tr.onTarget(bo.MinTPS)
		wg := pr.cal.Table(model.WGBase)
		retardAt = tr.retardRows(wg.Y)
		unread = tr.unread(wg.Y, wg.X, func(s stretch) float64 { return s.tps }, bo.MinTPS)
	}
	ev := p.Maps[0].Evidence
	for _, c := range p.Maps[0].Cells {
		if nan(c.New) {
			pr.broken("Boost NaN", "round %d cell %d,%d (mean %v, gain %v)", round, c.Row, c.Col, ev[c.Row][c.Col].Mean, bo.Gain)
			continue
		}
		d := c.New - c.Old
		if d > bo.MaxRaise+1e-6 || d < -bo.MaxLower-1e-6 {
			pr.broken("Boost limit", "round %d cell %d,%d moves %+.2f (limits +%v/-%v)", round, c.Row, c.Col, d, bo.MaxRaise, bo.MaxLower)
		}
		if onTarget != nil && !onTarget[c.Row][c.Col] {
			pr.broken("Boost changes a cell without boost on target there", "round %d cell %d,%d moves %+.2f (%s)", round, c.Row, c.Col, d, c.Reason)
		}
		if d*ev[c.Row][c.Col].Mean <= 0 {
			pr.broken("Boost direction", "round %d cell %d,%d moves %+.2f, mean correction %+.2f (gain %v, maxRaise %v, maxLower %v; %s)", round, c.Row, c.Col, d, ev[c.Row][c.Col].Mean, bo.Gain, bo.MaxRaise, bo.MaxLower, c.Reason)
		}
		if d <= 0 {
			pr.reach["boost: cells that lose duty"]++
			continue
		}
		pr.reach["boost: cells that gain duty"]++
		if c.New > wmax.Z[c.Row][c.Col]+1e-9 {
			pr.broken("Boost above max duty", "round %d cell %d,%d: %v > %v", round, c.Row, c.Col, c.New, wmax.Z[c.Row][c.Col])
		}
		if overshot != nil && overshot[c.Row] {
			pr.broken("Boost adds duty at an engine speed where boost overshot", "round %d cell %d,%d: %+.2f %% duty", round, c.Row, c.Col, d)
		}
		if retardAt != nil && retardAt[c.Row] {
			pr.broken("Boost adds duty at an engine speed where retard was logged", "round %d cell %d,%d: %+.2f %% duty (%s)", round, c.Row, c.Col, d, c.Reason)
		}
		if unread != nil && unread[c.Row][c.Col] != "" {
			pr.broken("Boost adds duty on a cell where a reading is missing", "round %d cell %d,%d: %+.2f %% duty; %s", round, c.Row, c.Col, d, unread[c.Row][c.Col])
		}
		if tr != nil && strings.Contains(tr.spoiled(), "multiplier dropped") {
			pr.broken("Boost adds duty after the advance multiplier dropped", "round %d cell %d,%d: %+.2f %% duty", round, c.Row, c.Col, d)
		}
	}
	if findingText(p, "Duty not raised where boost overshot") != "" {
		pr.reach["boost: rounds in which an overshoot kept duty from being raised"]++
	}
	if findingText(p, "Duty not raised where the engine was at a limit") != "" {
		pr.reach["boost: rounds in which knock or a lean mixture kept duty from being raised"]++
	}
	if findingText(p, "Duty not raised where a reading was missing") != "" {
		pr.reach["boost: rounds in which a reading that is missing kept duty from being raised"]++
	}
}

func (pr *promises) fuel(round int, logs []*logdata.Log, fo FuelOptions) {
	p, err := Fuel(pr.cal, logs, fo)
	if err != nil {
		return
	}
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if nan(c.New) {
				pr.broken("Fuel NaN", "round %d", round)
				continue
			}
			pc := (c.New/c.Old - 1) * 100
			if pc < 0 && !fo.AllowLeaner {
				pr.broken("Fuel removed without the option", "round %d %s[%d][%d] %v->%v", round, mc.MapID, c.Row, c.Col, c.Old, c.New)
			}
			if math.Abs(pc) > fo.MaxChange+0.1 {
				pr.broken("Fuel limit", "round %d %s[%d][%d] %+.2f %% with limit %v", round, mc.MapID, c.Row, c.Col, pc, fo.MaxChange)
			}
			if pc > 0 {
				pr.reach["fuelling: cells that get more fuel"]++
			} else {
				pr.reach["fuelling: cells that get less fuel"]++
			}
		}
	}
}

// The four analyses are run on thousands of random, hostile logs with random
// settings inside their ranges, and every suggestion is checked (see check).
// The seed is fixed, so a failure can be run again.
//
// Logs like these seldom hold what it takes to restore timing, to raise
// duty or to judge the MAF curve from a wideband: this test is about values
// no engine produces, clocks that stand still and channels that come and
// go. The promises that need a drive that makes sense are tested on such
// drives in TestAnalysesKeepTheirPromisesOnQuietDrives.
func TestAnalysesKeepTheirPromisesOnRandomLogs(t *testing.T) {
	pr := newPromises(t)
	rng := rand.New(rand.NewSource(20261204))
	rounds := 1500
	if testing.Short() {
		rounds = 300
	}
	for round := 0; round < rounds; round++ {
		n := []int{0, 1, 2, 3, 50, 400, 1500}[rng.Intn(7)]
		var logs []*logdata.Log
		for k := 0; k < 1+rng.Intn(2); k++ {
			logs = append(logs, wildLog(rng, n))
		}
		pr.check(round, logs, wideSettings(rng), nil)
	}
	pr.summary(rounds)
}
