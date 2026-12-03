package autotune

import (
	"fmt"
	"math"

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
	Overshoot  float64 `json:"overshoot"`  // kPa above target that is reported as overshoot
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
	overRows := make([]bool, rows)
	var usedLogs, mismatch, mismatchN int
	var maxMAP, maxMAPBaro, maxMAPRpm float64
	var satSecs, creepSecs, creepRPM float64
	satLo, satHi := math.Inf(1), math.Inf(-1)
	var targetFromTune int

	for _, l := range logs {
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
				if pos, err := grid.Locate(wg.Y, pull.rpm); err == nil {
					overRows[pos.Index] = true
					if pos.Index+1 < rows {
						overRows[pos.Index+1] = true
					}
				}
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
	raised, lowered, held, capped, wanted := 0, 0, 0, 0, 0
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
			if d > 0 {
				if overRows[r] {
					held++
					continue // do not add duty where boost overshot
				}
				if d > opt.MaxRaise {
					d = opt.MaxRaise
					reason += fmt.Sprintf("; increase limited to %.0f %% per pass", opt.MaxRaise)
				}
			} else if d < -opt.MaxLower {
				d = -opt.MaxLower
				reason += fmt.Sprintf("; reduction limited to %.0f %% per pass", opt.MaxLower)
			}
			old := wg.Z[r][c]
			nv := grid.Clamp(old+d, lo, hi)
			if wmax != nil && r < len(wmax.Z) && c < len(wmax.Z[r]) && nv > wmax.Z[r][c] && d > 0 {
				nv = math.Max(old, wmax.Z[r][c])
				capped++
				reason += "; held at the maximum duty table"
			}
			nv = storable(cal.Defs.Map(model.WGBase), nv)
			if nv > old && wmax != nil && r < len(wmax.Z) && c < len(wmax.Z[r]) && nv > wmax.Z[r][c] {
				nv = old // rounding onto the value grid must not lift it past the ceiling
			}
			if nv == old {
				continue
			}
			if nv > old {
				raised++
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
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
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
	if held > 0 {
		p.find(Info, "Duty not raised where boost overshot", "%d cell(s) would have gained duty, but boost overshot in that engine speed range, so they were left alone. Sort out the overshoot first.", held)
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
	case wanted > 0:
		p.Summary = fmt.Sprintf("The ECU's wastegate correction is beyond the deadband on %d cell(s), but no cell is changed: the settings (share applied, limits per pass), an overshoot at that engine speed or the maximum duty table hold them.", wanted)
	case p.Samples.Used > 0:
		p.Summary = "The ECU's wastegate correction is within the deadband wherever boost was on target; no change suggested."
	default:
		p.Summary = "Not enough steady boost data to suggest anything."
	}
	return p, nil
}
