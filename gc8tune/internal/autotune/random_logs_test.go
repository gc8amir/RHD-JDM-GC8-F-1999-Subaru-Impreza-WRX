package autotune

import (
	"fmt"
	"math"
	"math/rand"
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

// The four analyses are run on thousands of random logs with random settings
// inside their ranges. Whatever the log holds, a suggestion is a number, stays
// within the limit of one pass, points the way the evidence points, and keeps
// the promises of its module (no timing added unless asked, never past the
// reference, no duty above the maximum duty table, no fuel removed unless
// allowed). The seed is fixed, so a failure can be run again.
func TestAnalysesKeepTheirPromisesOnRandomLogs(t *testing.T) {
	_, cal := synth(t)
	fref, _ := synth(t)
	// The reference carries 3° more base spark than the current tune.
	lowerAll(t, fref, -3, model.SparkBase, model.SparkBaseB, "base_spark_aet")
	ref := model.Bind(fref)
	bias := cal.MAFBiasValue()
	wmax := cal.Table(model.WGMax)
	rb := ref.Table(model.SparkBase)
	rl := ref.Table(model.SparkLearned)
	rng := rand.New(rand.NewSource(20261204))
	bad := map[string]int{}
	report := func(kind, format string, a ...any) {
		bad[kind]++
		if bad[kind] <= 3 {
			t.Errorf("%s: %s", kind, fmt.Sprintf(format, a...))
		}
	}
	rounds := 1500
	if testing.Short() {
		rounds = 300
	}
	worstDir := 0.0
	tiny := 0
	for round := 0; round < rounds; round++ {
		n := []int{0, 1, 2, 3, 50, 400, 1500}[rng.Intn(7)]
		var logs []*logdata.Log
		for k := 0; k < 1+rng.Intn(2); k++ {
			logs = append(logs, wildLog(rng, n))
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					report("PANIC", "round %d: %v", round, r)
				}
			}()
			// MAF
			mo := MAFOptions{MinECT: pick(rng, 0, 110), MaxTPSRate: pick(rng, 1, 200), MaxAirRate: pick(rng, 0.01, 5), SettleTime: pick(rng, 0, 10), MinWeight: pick(rng, 5, 60), Deadband: pick(rng, 0, 20), MaxChange: pick(rng, 0, 25), Gain: pick(rng, 0, 1), Smooth: rng.Intn(2) == 0, Taper: rng.Intn(9), FillGap: rng.Intn(9), OpenLoop: rng.Intn(2) == 0, WidebandDelay: pick(rng, 0, 2), MaxTrim: pick(rng, 5, 40)}
			if p, err := MAF(cal, logs, mo); err == nil {
				for _, c := range p.Maps[0].Cells {
					if nan(c.New) {
						report("MAF NaN", "round %d cell %d: %v", round, c.Col, c.New)
						continue
					}
					flow := c.Old - bias
					if flow <= 0 {
						report("MAF zero-flow cell changed", "round %d cell %d %v->%v", round, c.Col, c.Old, c.New)
						continue
					}
					pc := ((c.New-bias)/flow - 1) * 100
					if tol := math.Max(0.3, 100*0.02/flow); math.Abs(pc) > mo.MaxChange+tol {
						report("MAF limit", "round %d cell %d: %+.2f %% with limit %v (%s)", round, c.Col, pc, mo.MaxChange, c.Reason)
					}
				}
			}
			// Knock
			ko := KnockOptions{MinEvents: 1 + rng.Intn(50), DeepEvent: pick(rng, 0.5, 20), MinLoad: pick(rng, 0, 2), MaxChange: pick(rng, 0, 10), Step: pick(rng, 0.1, 5), Margin: pick(rng, 0, 5), Target: []string{"auto", "base", "learned"}[rng.Intn(3)], MirrorB: rng.Intn(2) == 0, Advance: rng.Intn(2) == 0, AdvanceStep: pick(rng, 0.1, 2), AdvanceTime: pick(rng, 1, 600), MinECT: pick(rng, 0, 110)}
			if p, err := Knock(cal, ref, logs, ko); err == nil {
				type key struct{ r, c int }
				removed := map[key]float64{}
				for _, mc := range p.Maps {
					for _, c := range mc.Cells {
						if nan(c.New) {
							report("Knock NaN", "round %d %s", round, mc.MapID)
							continue
						}
						d := c.New - c.Old
						if math.Abs(d) < 1e-9 {
							tiny++
							report("Knock lists a cell that does not change", "round %d %s[%d][%d] %v", round, mc.MapID, c.Row, c.Col, c.Old)
							continue
						}
						if d > 0 {
							if !ko.Advance {
								report("Knock adds timing with restore off", "round %d %s[%d][%d] %v->%v", round, mc.MapID, c.Row, c.Col, c.Old, c.New)
							}
							if d > ko.AdvanceStep+0.051 {
								report("Knock restore step", "round %d %s[%d][%d] +%.2f with step %v", round, mc.MapID, c.Row, c.Col, d, ko.AdvanceStep)
							}
							if mc.MapID == model.SparkBase && c.New > rb.Z[c.Row][c.Col]+0.051 || mc.MapID == model.SparkLearned && c.New > rl.Z[c.Row][c.Col]+0.051 {
								report("Knock past reference", "round %d %s[%d][%d] %v", round, mc.MapID, c.Row, c.Col, c.New)
							}
							ev := p.Maps[0].Evidence[c.Row][c.Col]
							if ev.Seconds <= 0 {
								report("Knock restore without time on the cell", "round %d %s[%d][%d]", round, mc.MapID, c.Row, c.Col)
							}
							if ev.Min < 0 {
								report("Knock restore on a cell with retard logged", "round %d %s[%d][%d] min %v", round, mc.MapID, c.Row, c.Col, ev.Min)
							}
						} else if mc.MapID == model.SparkBase || mc.MapID == model.SparkLearned {
							removed[key{c.Row, c.Col}] += -d
						}
					}
				}
				for k, v := range removed {
					if v > ko.MaxChange+0.051 {
						report("Knock removal limit", "round %d cell %v: %.2f° with limit %v", round, k, v, ko.MaxChange)
					}
				}
			}
			// Boost
			bo := BoostOptions{MinTPS: pick(rng, 10, 100), NearTarget: pick(rng, 1, 20), MaxRate: pick(rng, 1, 200), MinWeight: pick(rng, 2, 30), Deadband: pick(rng, 0, 20), Gain: pick(rng, 0, 1), MaxLower: pick(rng, 0, 20), MaxRaise: pick(rng, 0, 6), Overshoot: pick(rng, 2, 50), LimitGap: pick(rng, 0, 50)}
			if p, err := Boost(cal, logs, bo); err == nil {
				ev := p.Maps[0].Evidence
				for _, c := range p.Maps[0].Cells {
					if nan(c.New) {
						report("Boost NaN", "round %d cell %d,%d (mean %v, gain %v)", round, c.Row, c.Col, ev[c.Row][c.Col].Mean, bo.Gain)
						continue
					}
					d := c.New - c.Old
					if d > bo.MaxRaise+1e-6 || d < -bo.MaxLower-1e-6 {
						report("Boost limit", "round %d cell %d,%d moves %+.2f (limits +%v/-%v)", round, c.Row, c.Col, d, bo.MaxRaise, bo.MaxLower)
					}
					if d*ev[c.Row][c.Col].Mean <= 0 {
						if math.Abs(d) > worstDir {
							worstDir = math.Abs(d)
						}
						report("Boost direction", "round %d cell %d,%d moves %+.2f, mean correction %+.2f (gain %v, maxRaise %v, maxLower %v; %s)", round, c.Row, c.Col, d, ev[c.Row][c.Col].Mean, bo.Gain, bo.MaxRaise, bo.MaxLower, c.Reason)
					}
					if d > 0 && c.New > wmax.Z[c.Row][c.Col]+1e-9 {
						report("Boost above max duty", "round %d cell %d,%d: %v > %v", round, c.Row, c.Col, c.New, wmax.Z[c.Row][c.Col])
					}
				}
			}
			// Fuel
			fo := FuelOptions{WidebandDelay: pick(rng, 0, 2), MinWeight: pick(rng, 2, 30), Correct: true, AllowLeaner: rng.Intn(2) == 0, Deadband: pick(rng, 0, 20), MaxChange: pick(rng, 0, 10), Gain: pick(rng, 0, 1), HighLoad: pick(rng, 0.3, 4), RichVolts: pick(rng, 0.3, 1), DutyWarn: pick(rng, 50, 100)}
			if p, err := Fuel(cal, logs, fo); err == nil {
				for _, mc := range p.Maps {
					for _, c := range mc.Cells {
						if nan(c.New) {
							report("Fuel NaN", "round %d", round)
							continue
						}
						pc := (c.New/c.Old - 1) * 100
						if pc < 0 && !fo.AllowLeaner {
							report("Fuel removed without the option", "round %d %s[%d][%d] %v->%v", round, mc.MapID, c.Row, c.Col, c.Old, c.New)
						}
						if math.Abs(pc) > fo.MaxChange+0.1 {
							report("Fuel limit", "round %d %s[%d][%d] %+.2f %% with limit %v", round, mc.MapID, c.Row, c.Col, pc, fo.MaxChange)
						}
					}
				}
			}
		}()
	}
	t.Logf("%d rounds; violations by kind: %v; largest move against the correction %.3f; %d knock cells listed whose value does not change", rounds, bad, worstDir, tiny)
}
