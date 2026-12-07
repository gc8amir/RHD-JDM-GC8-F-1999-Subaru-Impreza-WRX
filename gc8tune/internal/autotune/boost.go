package autotune

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// BoostOptions controls the boost control module.
type BoostOptions struct {
	MinTPS     float64 `json:"minTps"`     // % throttle above which boost control is judged
	NearTarget float64 `json:"nearTarget"` // kPa either side of the target that counts as "on target"
	MaxRate    float64 `json:"maxRate"`    // kPa/s; faster pressure change counts as a transient
	MinWeight  float64 `json:"minWeight"`  // samples needed on a cell before it is changed
	Deadband   float64 `json:"deadband"`   // % duty of correction below which a cell is left alone
	Gain       float64 `json:"gain"`       // share of the measured correction applied
	MaxLower   float64 `json:"maxLower"`   // % duty; largest reduction of a cell in one pass
	MaxRaise   float64 `json:"maxRaise"`   // % duty; largest increase of a cell in one pass
	Overshoot  float64 `json:"overshoot"`  // kPa above target that is reported as overshoot; the hold on raising duty does not depend on it
	LimitGap   float64 `json:"limitGap"`   // kPa; warn when boost comes this close to the fuel-cut limit
}

// DefaultBoostOptions lowers duty more readily than it raises it.
func DefaultBoostOptions() BoostOptions {
	return BoostOptions{MinTPS: 50, NearTarget: 6, MaxRate: 25, MinWeight: 6, Deadband: 1, Gain: 0.7, MaxLower: 6, MaxRaise: 3, Overshoot: 10, LimitGap: 12}
}

// BoostBin summarises boost control over one band of engine speed.
type BoostBin struct {
	RPM     float64 `json:"rpm"`
	Seconds float64 `json:"seconds"`
	Target  float64 `json:"target"` // kPa absolute, mean
	Actual  float64 `json:"actual"` // kPa absolute, mean
	Peak    float64 `json:"peak"`   // kPa absolute
	Duty    float64 `json:"duty"`   // %, mean
	Trim    float64 `json:"trim"`   // % duty the ECU added to the base table, mean
}

// Boost suggests changes to the base wastegate duty so that the ECU's
// running correction is no longer needed, and reports how well boost followed
// its target.
//
// The reasoning: the ECU starts from the base duty table and steps the duty
// up or down until boost meets the target. Where boost is steady and on
// target, base duty plus that running correction is the duty the turbo
// needs; moving the correction into the base table makes boost arrive on
// target without the ECU having to hunt for it. Boost targets themselves are
// never changed by this module.
//
// Duty is never raised at an engine speed at which the logs show boost above
// its target by more than the on-target window. That holds for every such
// sample, not only for the peak of a pull, and whatever the reporting
// threshold for overshoot is set to. Nor is it raised at an engine speed at
// which the logs show knock retard, a lean mixture under load or boost close
// to the fuel-cut limit, on a tune that has knock protection switched off,
// or on a cell where the logs cannot rule these out: a cell with a row that
// holds no knock retard reading, no wideband reading, or boost and no logged
// boost target. See against.go, which holds these rules for all the
// analyses. A cell that is held is listed with the map, with what asked for
// the change and what speaks against it.
func Boost(cal *model.Cal, logs []*logdata.Log, opt BoostOptions) (*Proposal, error) {
	lim := opt.limit()
	p := &Proposal{Module: "boost", Title: "Boost control (wastegate base duty)", Options: opt}
	lim.report(p)
	if err := cal.Need(model.WGBase, model.BoostTarget); err != nil {
		return nil, err
	}
	wg := cal.Table(model.WGBase)
	if wg.X == nil || wg.Y == nil {
		return nil, fmt.Errorf("the wastegate map axes are not usable")
	}
	if cal.Table("wastegate_enable") != nil && !cal.Flag("wastegate_enable") {
		return nil, fmt.Errorf("wastegate control is switched off in this tune, so there is no boost control to learn from")
	}
	rows, cols := len(wg.Y), len(wg.X)
	acc := make([][]grid.Accumulator, rows)
	secs := make([][]float64, rows)
	for r := range acc {
		acc[r] = make([]grid.Accumulator, cols)
		secs[r] = make([]float64, cols)
	}
	const binW = 500.0
	bins := map[int]*struct {
		s, t, a, d, tr, trN float64
		peak                float64
	}{}
	type shoot struct {
		log          string
		time, rpm    float64
		over, target float64
	}
	var shoots []shoot
	// What the logs and the tune hold against more duty, cell by cell: the
	// rows of the logs at an engine speed a cell has a share in on which
	// boost was above its target by more than the on-target window, the ECU
	// held timing back, the mixture read lean under load, or boost came
	// close to the fuel cut; and the rows on the cell that lack a knock
	// retard reading, a wideband reading, or with boost a logged target.
	ag := gather(cal, logs, opt.watch())
	ag.mixture(cal, logs)
	speaks := ag.onDuty(wg.Y, wg.X)
	// Samples with a value no engine can produce, by channel. One such
	// sample must not decide a cell, and a column that is something else
	// than its name says must not be learned from.
	implausible := map[string]int{}
	var usedLogs, mismatch, mismatchN int
	var maxMAP, maxMAPBaro, maxMAPRpm float64
	var satSecs, creepSecs, creepRPM float64
	satLo, satHi := math.Inf(1), math.Inf(-1)
	var targetFromTune int

	var side sideRows
	defer func() { side.report(p, false) }()
	for _, full := range logs {
		// Rows that hold no engine channel are set aside.
		l, _ := side.engine(p, full)
		rpm, tps, mapv := l.Get(logdata.RPM), l.Get(logdata.TPS), l.Get(logdata.MAP)
		baro, iat := l.Get(logdata.Baro), l.Get(logdata.IAT)
		tgt, duty, integ := l.Get(logdata.BoostTarget), l.Get(logdata.WGDuty), l.Get(logdata.WGIntegral)
		if rpm == nil || tps == nil || mapv == nil {
			p.find(Warn, "Log skipped", "%s lacks engine speed, throttle or manifold pressure.", l.Name)
			continue
		}
		if duty == nil && integ == nil {
			p.find(Warn, "Log skipped", "%s has neither wastegate duty nor the wastegate correction, so there is nothing to learn the base duty from. Its boost readings are still used for the report.", l.Name)
		}
		usedLogs++
		if tgt == nil {
			targetFromTune++
		}
		pr := prepare(l, 1e9, 1e9)
		rate := l.Rate(logdata.MAP)
		inPull := false
		var pull shoot
		flush := func() {
			if inPull && pull.over >= opt.Overshoot {
				shoots = append(shoots, pull)
			}
			inPull = false
		}
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			if l.Gap[i] {
				flush()
			}
			if nan(rpm[i], tps[i], mapv[i]) {
				p.Samples.reject("no reading")
				continue
			}
			if what := implausibleBoost(rpm[i], tps[i], mapv[i], at(baro, i), at(iat, i), at(tgt, i), at(duty, i), at(integ, i)); what != "" {
				implausible[what]++
				p.Samples.reject("implausible reading")
				continue
			}
			b := 101.3
			if baro != nil && !nan(baro[i]) {
				b = baro[i]
			}
			if mapv[i] > maxMAP {
				maxMAP, maxMAPBaro, maxMAPRpm = mapv[i], b, rpm[i]
			}
			target := at(tgt, i)
			if nan(target) {
				target = cal.BoostTargetComp(rpm[i], tps[i], b, at(iat, i))
			}
			if tps[i] < opt.MinTPS || nan(target) || target < b+8 {
				flush()
				p.Samples.reject("not asking for boost")
				continue
			}
			// Report: boost against target by engine speed.
			k := int(math.Floor(rpm[i] / binW))
			bn := bins[k]
			if bn == nil {
				bn = &struct {
					s, t, a, d, tr, trN float64
					peak                float64
				}{}
				bins[k] = bn
			}
			dt := pr.dt[i]
			bn.s += dt
			bn.t += target * dt
			bn.a += mapv[i] * dt
			bn.peak = math.Max(bn.peak, mapv[i])
			d := at(duty, i)
			if !nan(d) {
				bn.d += d * dt
			}
			over := mapv[i] - target
			if !inPull {
				inPull, pull = true, shoot{log: l.Name, over: math.Inf(-1)}
			}
			if over > pull.over {
				pull.over, pull.time, pull.rpm, pull.target = over, l.Time[i], rpm[i], target
			}
			// Boost above target by more than the on-target window: no duty
			// is added at the engine speeds this sample lies between. Every
			// such sample counts, not only the peak of the pull. gather has
			// noted it, by the same reading of the row as here.
			// The correction the ECU was applying on top of the base table.
			baseNow := cal.WGBaseDuty(rpm[i], tps[i])
			trim := at(integ, i)
			if nan(trim) {
				if nan(d) || nan(baseNow) {
					p.Samples.reject("no wastegate reading")
					continue
				}
				trim = d - baseNow
			} else if !nan(d) && !nan(baseNow) {
				// Cross-check: base + correction should be the commanded duty
				// unless the duty is at a limit.
				mismatchN++
				mx := cal.WGMaxDuty(rpm[i], tps[i])
				if math.Abs(baseNow+trim-d) > 3 && d > 0.5 && (nan(mx) || d < mx-0.5) {
					mismatch++
				}
			}
			bn.tr += trim * dt
			bn.trN += dt
			mx := cal.WGMaxDuty(rpm[i], tps[i])
			if !nan(d) && !nan(mx) && d >= mx-0.5 && over < -opt.NearTarget {
				satSecs += dt
				satLo, satHi = math.Min(satLo, rpm[i]), math.Max(satHi, rpm[i])
			}
			if !nan(d) && d <= 0.5 && over > opt.NearTarget {
				creepSecs += dt
				creepRPM += rpm[i] * dt
			}
			if rate != nil && !nan(rate[i]) && math.Abs(rate[i]) > opt.MaxRate {
				p.Samples.reject("boost still changing")
				continue
			}
			if math.Abs(over) > opt.NearTarget {
				p.Samples.reject("boost not on target")
				continue
			}
			cells, _, _, err := grid.Weights2(wg.Y, wg.X, rpm[i], tps[i])
			if err != nil {
				p.Samples.reject("outside the wastegate map")
				continue
			}
			p.Samples.Used++
			for _, c := range cells {
				acc[c.Row][c.Col].Add(trim, c.Weight)
				secs[c.Row][c.Col] += dt * c.Weight
			}
		}
		flush()
	}
	if usedLogs == 0 {
		return nil, fmt.Errorf("none of the logs has the channels this module needs (engine speed, throttle and manifold pressure)")
	}

	mc := &MapChange{MapID: model.WGBase, Quantity: "wastegate correction the ECU added, % duty", Evidence: make([][]Evidence, rows)}
	lo, hi := cal.Defs.Map(model.WGBase).Bounds()
	if math.IsInf(lo, 0) || math.IsNaN(lo) {
		lo = 0
	}
	if math.IsInf(hi, 0) || math.IsNaN(hi) {
		hi = 100
	}
	wmax := cal.Table(model.WGMax)
	def := cal.Defs.Map(model.WGBase)
	raised, lowered, capped, wanted := 0, 0, 0, 0
	// Cells that would have gained duty and are held: by what was read at
	// their engine speed or is missing on them (held), and by something that
	// is true of every cell (heldAll).
	var held heldBy
	heldAll := 0
	for r := 0; r < rows; r++ {
		mc.Evidence[r] = make([]Evidence, cols)
		for c := 0; c < cols; c++ {
			a := acc[r][c]
			ev := Evidence{Weight: a.W, Seconds: secs[r][c]}
			if a.W > 0 {
				ev.Mean, ev.Std, ev.Min, ev.Max = a.Mean(), a.Std(), a.Min, a.Max
			}
			mc.Evidence[r][c] = ev
			if a.W < opt.MinWeight || math.Abs(ev.Mean) < opt.Deadband {
				continue
			}
			wanted++
			d := ev.Mean * opt.Gain
			reason := fmt.Sprintf("on target the ECU ran %+.1f %% duty away from this cell over %.0f samples", ev.Mean, a.W)
			most := opt.MaxLower // the furthest this cell may move in one pass
			// More duty is more boost. What speaks against that at this
			// engine speed, or everywhere, holds the cell: it is worked out
			// like any other, and listed as held instead of suggested.
			var why []Against
			if d > 0 {
				most = opt.MaxRaise
				why = ag.held(moreDuty, speaks[r][c])
				if d > opt.MaxRaise {
					d = opt.MaxRaise
					reason += fmt.Sprintf("; increase limited to %s %% per pass", trimNum(opt.MaxRaise))
				}
			} else if d < -opt.MaxLower {
				d = -opt.MaxLower
				reason += fmt.Sprintf("; reduction limited to %s %% per pass", trimNum(opt.MaxLower))
			}
			old := wg.Z[r][c]
			nv := grid.Clamp(old+d, lo, hi)
			if wmax != nil && r < len(wmax.Z) && c < len(wmax.Z[r]) && nv > wmax.Z[r][c] && d > 0 {
				nv = math.Max(old, wmax.Z[r][c])
				if len(why) == 0 {
					capped++
				}
				reason += "; held at the maximum duty table"
			}
			nv = storable(def, nv)
			// Rounding onto the values the ECU can store must not carry the
			// cell past the limit of one pass: step back towards the old
			// value until it is within it.
			for n := 0; n < 4 && math.Abs(nv-old) > most+1e-9; n++ {
				dir := -1
				if nv < old {
					dir = 1
				}
				s, ok := def.StepFrom(nv, dir)
				if !ok {
					nv = old + math.Copysign(most, nv-old)
					break
				}
				nv = storable(def, s)
			}
			// Nor may it move the cell against the correction, which happens
			// when the step wanted is smaller than the distance to the
			// nearest storable value on the other side.
			if math.Abs(nv-old) > most+1e-9 || (nv-old)*d <= 0 {
				nv = old
			}
			if nv > old && wmax != nil && r < len(wmax.Z) && c < len(wmax.Z[r]) && nv > wmax.Z[r][c] {
				nv = old // rounding onto the value grid must not lift it past the ceiling
			}
			if nan(nv) || nv == old {
				continue
			}
			if len(why) > 0 {
				mc.Held = append(mc.Held, HeldChange{Row: r, Col: c, Old: old, Wanted: nv, Reason: reason, Why: why})
				held.count(moreDuty, speaks[r][c])
				if len(ag.barred(moreDuty)) > 0 {
					heldAll++
				}
				continue
			}
			if nv > old {
				raised++
				reason += "; every row of the logs on this cell holds a knock retard reading, a reading of the mixture and, with boost, a logged boost target, and nothing in the logs speaks against more duty at this engine speed"
				reason += narrowNote(speaks[r][c])
			} else {
				lowered++
			}
			mc.Cells = append(mc.Cells, CellChange{Row: r, Col: c, Old: old, New: nv, Reason: reason})
		}
	}
	p.Maps = []*MapChange{mc}

	// Report by engine speed.
	var keys []int
	for k := range bins {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var report []BoostBin
	for _, k := range keys {
		b := bins[k]
		if b.s < 0.2 {
			continue
		}
		bb := BoostBin{RPM: (float64(k) + 0.5) * binW, Seconds: b.s, Target: b.t / b.s, Actual: b.a / b.s, Peak: b.peak, Duty: b.d / b.s}
		if b.trN > 0 {
			bb.Trim = b.tr / b.trN
		}
		report = append(report, bb)
	}
	p.Extra = map[string]any{"byRpm": report}

	// Findings.
	if cut := cal.BoostCut(maxMAPBaro); maxMAP > 0 && !math.IsNaN(cut) && cut > 0 {
		switch gap := cut - maxMAP; {
		case gap <= 0:
			p.find(Danger, "Boost reached the fuel-cut limit", "Manifold pressure peaked at %.0f kPa at %.0f rpm; the boost limit at that atmospheric pressure is %.0f kPa.", maxMAP, maxMAPRpm, cut)
		case gap < opt.LimitGap:
			p.find(Warn, "Boost close to the fuel-cut limit", "Manifold pressure peaked at %.0f kPa at %.0f rpm, %.0f kPa below the boost limit of %.0f kPa. A cold day adds boost; leave more room or lower the target.", maxMAP, maxMAPRpm, gap, cut)
		}
	}
	for i, s := range shoots {
		if i >= 3 {
			p.find(Warn, "Overshoot", "%d further overshoot(s) not listed.", len(shoots)-i)
			break
		}
		p.find(Warn, "Overshoot", "Boost peaked %.0f kPa above its target of %.0f kPa at %.0f rpm (%s, %.1f s).", s.over, s.target, s.rpm, s.log, s.time)
	}
	if n := held.sign[sOver]; n > 0 {
		p.find(Info, "Duty not raised where boost overshot", "%d cell(s) would have gained duty, but at their engine speed the logs show boost above its target by more than the on-target window of %s kPa (by up to %.0f kPa), so they were left alone. Sort out the overshoot first.", n, trimNum(opt.NearTarget), held.worst[sOver].by)
	}
	if held.limit > 0 {
		limits := held.only(func(s sign) bool { return !s.missing() && s != sOver })
		p.find(Warn, "Duty not raised where the engine was at a limit", "%d cell(s) would have gained duty and were left alone: %s. More duty is more boost, which an engine that knocks, runs lean or is close to the fuel cut can do without. The cells are listed with the map as held changes, each with the log and the time of the reading that holds it. Find the cause first.", held.limit, limits.parts("at their engine speed"))
	}
	if held.missing > 0 {
		missing := held.only(sign.missing)
		p.find(Warn, "Duty not raised where a reading was missing", "%d cell(s) would have gained duty and were left alone: %s. Duty is raised only on a cell where every row of the logs can rule out knock, a lean mixture and boost above its target: a knock retard reading, a reading of the mixture (a wideband; on a cell the ECU reads below 5000 rpm the front oxygen sensor as well) and, with boost, the boost target the ECU logged. Log them with the boost channels. The cells are listed with the map as held changes.", held.missing, missing.parts(""))
	}
	if heldAll > 0 {
		var whats []string
		for _, w := range ag.barred(moreDuty) {
			whats = append(whats, w.What)
		}
		p.find(Warn, "No duty raised", "%d cell(s) would have gained duty. None is raised: %s.", heldAll, strings.Join(whats, "; "))
	}
	if len(implausible) > 0 {
		total := 0
		var parts []string
		for _, k := range sortedKeys(implausible) {
			total += implausible[k]
			parts = append(parts, fmt.Sprintf("%s (%d)", k, implausible[k]))
		}
		p.find(Warn, "Implausible readings left out", "%d sample(s) hold a value that no engine produces and were left out of everything: %s. If a whole column reads like that, it is not what its name says; check it in the log view.", total, strings.Join(parts, ", "))
	}
	if capped > 0 {
		p.find(Info, "Held at the maximum duty table", "%d cell(s) could not be raised further because the maximum duty table is lower. That table is a deliberate ceiling; this module does not change it.", capped)
	}
	if satSecs >= 0.5 {
		p.find(Info, "Target not reached at maximum duty", "For %.1f s (between %.0f and %.0f rpm) the wastegate was at its maximum duty and boost was still more than %.0f kPa under target. At low engine speed that is simply the turbo not yet up to speed. If it happens in the mid-range or at the top end, suspect a boost leak or a target this turbo cannot make; raising duty will not help there.", satSecs, satLo, satHi, opt.NearTarget)
	}
	if creepSecs >= 0.5 {
		p.find(Warn, "Boost above target with the wastegate fully open", "For %.1f s (around %.0f rpm) duty was at zero and boost was still more than %.0f kPa over target. That is boost creep: a mechanical limit of the wastegate, not something a table can fix.", creepSecs, creepRPM/creepSecs, opt.NearTarget)
	}
	if mismatchN > 20 && float64(mismatch) > 0.25*float64(mismatchN) {
		p.find(Warn, "Logged duty does not match this tune", "In %d of %d samples the logged duty differs from this tune's base duty plus the logged correction by more than 3 %%. The log was probably recorded with a different tune; corrections learned from it may not apply to this one.", mismatch, mismatchN)
	}
	if targetFromTune > 0 {
		p.find(Info, "Boost target not logged", "%d log(s) lack the boost target channel; the target was worked out from this tune's tables instead. Logging it is more reliable.", targetFromTune)
	}
	if p.Samples.Used == 0 {
		p.find(Info, "No steady on-target boost", "No samples had boost steady and within %.0f kPa of target at more than %.0f %% throttle, so there is nothing to learn the base duty from. A third- or fourth-gear pull from low engine speed gives the most useful data.", opt.NearTarget, opt.MinTPS)
	}
	switch {
	case raised+lowered > 0:
		p.Summary = fmt.Sprintf("Base wastegate duty would change in %d cell(s): %d lowered, %d raised.", raised+lowered, lowered, raised)
		if held.n > 0 {
			p.Summary += fmt.Sprintf(" %d more would have gained duty and are held: see the warnings.", held.n)
		}
	case held.n > 0:
		p.Summary = fmt.Sprintf("The ECU's wastegate correction is beyond the deadband on %d cell(s), but no cell is changed. %d would have gained duty and are held, because readings in the logs, readings missing from them or a setting of the tune speak against more duty: see the warnings and the held changes listed with the map.", wanted, held.n)
	case wanted > 0:
		p.Summary = fmt.Sprintf("The ECU's wastegate correction is beyond the deadband on %d cell(s), but no cell is changed: the settings (share applied, limits per pass) or the maximum duty table hold them.", wanted)
	case p.Samples.Used > 0:
		p.Summary = "The ECU's wastegate correction is within the deadband wherever boost was on target; no change suggested."
	default:
		p.Summary = "Not enough steady boost data to suggest anything."
	}
	return p, nil
}

// implausibleBoost names the first reading of a sample that no engine
// produces, or returns "" when all are possible. A reading that is missing
// (NaN) is not judged here.
func implausibleBoost(rpm, tps, mapv, baro, iat, target, duty, trim float64) string {
	out := func(v, lo, hi float64) bool { return !nan(v) && (v < lo || v > hi) }
	switch {
	case out(rpm, 0, 10000):
		return "engine speed outside 0 to 10,000 rpm"
	case out(tps, -5, 105):
		return "throttle outside 0 to 100 %"
	case out(mapv, 0, 500):
		return "manifold pressure outside 0 to 500 kPa"
	case out(baro, 50, 110):
		return "atmospheric pressure outside 50 to 110 kPa"
	case out(iat, -60, 200):
		return "intake air temperature outside -60 to 200 °C"
	case out(target, 0, 500):
		return "boost target outside 0 to 500 kPa"
	case out(duty, -0.5, 100.5):
		return "wastegate duty outside 0 to 100 %"
	case out(trim, -50, 50):
		return "wastegate correction beyond 50 % duty either way"
	}
	return ""
}

// trimNum prints a setting with no more decimals than it has, two at most.
func trimNum(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}
