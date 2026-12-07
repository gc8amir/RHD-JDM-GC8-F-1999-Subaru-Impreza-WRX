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
	// NarrowbandBelow5000 lets the stock front oxygen sensor count as the
	// reading of the mixture on cells the ECU reads below 5000 rpm, where
	// duty is to be raised. Off, only a qualified wideband counts. From
	// 5000 rpm on only a wideband counts whatever this is set to.
	NarrowbandBelow5000 bool `json:"narrowbandBelow5000"`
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
	minCutGap := math.Inf(1)
	var limitAt, baroAt, rpmAt, mapAt, timeAt float64
	var logAt, unplaced string
	holds := make(map[[2]int]string)
	heldReasons := make(map[string]int)
	fingerprint := WidebandTuneFingerprint(cal)
	// high: the rows of the map the ECU reads at wideOnlyRPM or above, on
	// which only a wideband counts whatever the settings (against.go).
	high := reachesHigh(wg.Y)
	// unplacedHigh: a row that cannot be placed and lacks nothing but a
	// wideband, with the front oxygen sensor counting below wideOnlyRPM. It
	// may lie on a row of the map on which that sensor does not count.
	var unplacedHigh string
	// Preserve a veto across recordings and transient rows. Every interpolation
	// corner that contributed to an adverse observation keeps that evidence.
	// strict is what holds the row on a cell on which only a wideband
	// counts, low what holds it on the others (protectionSignals.rowHold).
	mark := func(rev, throttle float64, strict, low string) {
		nowhere := func() {
			if low != "" {
				unplaced = low
			} else {
				unplacedHigh = strict
			}
		}
		if !inside(rev, 400, 10000) || !inside(throttle, -5, 105) {
			nowhere()
			return
		}
		cells, _, _, err := grid.Weights2(wg.Y, wg.X, rev, throttle)
		if err != nil {
			nowhere()
			return
		}
		for _, cell := range cells {
			reason := low
			if high[cell.Row] {
				reason = strict
			}
			if cell.Weight > 0 && reason != "" {
				holds[[2]int{cell.Row, cell.Col}] = reason
			}
		}
	}
	var satSecs, creepSecs, creepRPM float64
	satLo, satHi := math.Inf(1), math.Inf(-1)
	var targetFromTune int
	// Of those, the rows on which the estimate read the tune's intake
	// temperature compensation at the intake temperature as logged.
	var targetAtIAT int
	// Rows that read an engine speed below 400 rpm and boost at once, and
	// the logs they are in.
	stoppedBoost, stoppedLogs := 0, map[string]int{}

	side := sideRows{kept: "knock retard, fine knock learning or the ignition advance multiplier"}
	defer func() { side.report(p, true) }()
	for _, full := range logs {
		// Rows that hold no engine channel are set aside.
		full = full.QualifiedWideband(fingerprint)
		l, sourceRows := side.engine(p, full, logdata.Knock, logdata.FineKnock, logdata.IAM)
		signals := newProtectionSignals(cal, l)
		signals.nearTarget = opt.NearTarget
		wide, why := protectionReadings(cal, full, sourceRows)
		if why != "" {
			unplaced = why
		}
		rpm, tps, mapv := l.Get(logdata.RPM), l.Get(logdata.TPS), l.Get(logdata.MAP)
		baro, iat := l.Get(logdata.Baro), l.Get(logdata.IAT)
		tgt, duty, integ := l.Get(logdata.BoostTarget), l.Get(logdata.WGDuty), l.Get(logdata.WGIntegral)
		// Local cut headroom belongs to the pressure reading itself. The
		// maximum pressure and the smallest local margin can be different rows.
		for i, actual := range full.Get(logdata.MAP) {
			b := at(full.Get(logdata.Baro), i)
			if !inside(actual, 1, 500) || !(b > 50 && b < 110) {
				continue
			}
			if c := full.Channel(logdata.Baro); c == nil || c.Derived {
				continue
			}
			cut := cal.BoostCut(b)
			if inside(cut, 1, 1000) && cut-actual < minCutGap {
				minCutGap, limitAt, baroAt, rpmAt, mapAt, timeAt, logAt = cut-actual, cut, b, at(full.Get(logdata.RPM), i), actual, full.Time[i], full.Name
			}
		}
		if rpm == nil || tps == nil || mapv == nil {
			unplaced = "a selected log has no usable engine speed, throttle or manifold pressure"
			p.find(Warn, "Log skipped", "%s lacks engine speed, throttle or manifold pressure.", l.Name)
			continue
		}
		if duty == nil && integ == nil {
			p.find(Warn, "Log skipped", "%s has neither wastegate duty nor the wastegate correction, so there is nothing to learn the base duty from. Its boost readings are still used for the report.", l.Name)
		}
		usedLogs++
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
			if !(rpm[i] >= 0 && rpm[i] < 400) {
				if strict, low := signals.rowHold(i, at(wide, i), opt.NarrowbandBelow5000); strict != "" {
					mark(rpm[i], tps[i], strict, low)
				}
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
			if rpm[i] < 400 {
				// The engine was not running. Such a row is not asked what
				// it holds against more duty (above), so it sizes nothing
				// either, in either direction. An engine that is not
				// running makes no boost: where the row shows boost all
				// the same, the engine speed column is something else.
				flush()
				if mapv[i] > b+8 {
					stoppedBoost++
					stoppedLogs[l.Name]++
				}
				p.Samples.reject("engine not running")
				continue
			}
			target := at(tgt, i)
			if nan(target) || target <= 0 {
				targetFromTune++
				if !nan(at(iat, i)) && cal.BoostIATCompOn() {
					targetAtIAT++
				}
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
					const reason = "wastegate duty does not match this calibration and its logged correction"
					mark(rpm[i], tps[i], reason, reason)
					p.Samples.reject("wastegate controller mismatch")
					continue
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
			if pr.assumed(i) {
				// Whether boost was still changing here is worked out from
				// a time that is an assumption (timeAssumed). What the row
				// shows against more duty has been noted above.
				p.Samples.reject(timeAssumed)
				continue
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
	if usedLogs == 0 && math.IsInf(minCutGap, 1) {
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
	wgEnabled, enableKnown := cal.Scalar("wastegate_enable")
	prop, controllerKnown := cal.Scalar("boost_prop_enable")
	def := cal.Defs.Map(model.WGBase)
	raised, lowered, capped, wanted := 0, 0, 0, 0
	// Cells that would have gained duty and are held: by what was read at
	// their engine speed or is missing on them (held), and by something that
	// is true of every cell (heldAll).
	var held heldBy
	heldAll := 0
	// heldOnly counts the cells that only the readings on the cell itself
	// hold (protection_evidence.go); the findings "Duty increase held" name
	// their reasons.
	heldOnly := 0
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
			bySigns := false // held by what against.go noted on the cell
			if d > 0 {
				most = opt.MaxRaise
				why = ag.held(moreDuty, speaks[r][c])
				bySigns = len(why) > 0
				// The second half of the rule (protection_evidence.go):
				// every row the cell has a share in must hold clean
				// readings of knock, learning, mixture and pressure with
				// their targets, and the tune must show the wastegate under
				// the control this analysis models. A cell is held when
				// either half holds it.
				veto := holds[[2]int{r, c}]
				switch {
				case controllerKnown && prop != 0:
					// The proportional share of the duty is not in the
					// logged correction, so how much duty the cell lacks
					// is not known. It holds increases only: a correction
					// that takes duty out is sized as on any other tune.
					veto = "proportional boost control is enabled in this tune, and its share of the duty is not in the logged correction"
				case !enableKnown || wgEnabled != 1 || !controllerKnown:
					veto = "active wastegate control mode is unconfirmed"
				case wmax == nil || !sameAxes(wg, wmax) || !inside(wmax.Z[r][c], 0, 100):
					veto = "maximum wastegate duty for the candidate cell is unconfirmed"
				}
				if unplaced != "" {
					veto = unplaced
				} else if veto == "" && high[r] {
					veto = unplacedHigh
				}
				if veto != "" {
					heldReasons[veto]++
					why = append(why, Against{What: veto})
				}
				if len(why) > 0 {
					mc.Evidence[r][c].Hold = why[len(why)-1].What
				}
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
				if bySigns {
					held.count(moreDuty, speaks[r][c])
					if len(ag.barred(moreDuty)) > 0 {
						heldAll++
					}
				} else {
					heldOnly++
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
	if minCutGap < opt.LimitGap || minCutGap <= 0 {
		where := fmt.Sprintf("%s at %.1f s", logAt, timeAt)
		if !nan(rpmAt) {
			where += fmt.Sprintf(", %.0f rpm", rpmAt)
		}
		if minCutGap <= 0 {
			p.find(Danger, "Boost reached the fuel-cut limit", "At %s, manifold pressure was %.1f kPa against a local limit of %.1f kPa at %.1f kPa atmospheric pressure.", where, mapAt, limitAt, baroAt)
		} else {
			p.find(Warn, "Boost close to the fuel-cut limit", "At %s, manifold pressure %.1f kPa left %.1f kPa to the local limit of %.1f kPa.", where, mapAt, minCutGap, limitAt)
		}
	}
	for _, why := range sortedKeys(heldReasons) {
		p.find(Warn, "Duty increase held", "The increase was withheld on %d cell(s) (%s).", heldReasons[why], why)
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
	if stoppedBoost > 0 {
		p.find(Warn, "Engine speed column in doubt", "%d row(s) of %s read an engine speed below 400 rpm with the manifold pressure more than 8 kPa above the barometer. An engine that is not running makes no boost, so that column is not the engine speed in rpm (thousands of rpm, or another channel). Rows below 400 rpm size nothing and count for nothing here; check the column in the log view.", stoppedBoost, nameList(sortedKeys(stoppedLogs), 4))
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
		p.find(Warn, "Logged duty does not match this tune", "In %d of %d samples the logged duty differs from this tune's base duty plus the logged correction by more than 3 %%. Check the calibration and controller mode. The analysis excluded the inconsistent rows from sizing duty.", mismatch, mismatchN)
	}
	if targetFromTune > 0 {
		msg := fmt.Sprintf("%d row(s) lacked a usable logged boost target. The pressure report uses a target estimated from the current tune for those rows. They cannot justify an increase.", targetFromTune)
		if targetAtIAT > 0 {
			msg += fmt.Sprintf(" On %d of them the estimate reads the current tune's intake temperature compensation of the boost target at the intake temperature as logged. That reading is not taken as the temperature of the air: it stands for the number the ECU reported, and whether the ECU's compensation works from that same number is not known.", targetAtIAT)
		}
		p.find(Info, "Boost target not logged", "%s", msg)
	}
	if p.Samples.Used == 0 {
		p.find(Info, "No steady on-target boost", "No samples had boost steady and within %.0f kPa of target at more than %.0f %% throttle, so there is nothing to learn the base duty from. A third- or fourth-gear pull from low engine speed gives the most useful data.", opt.NearTarget, opt.MinTPS)
	}
	switch {
	case raised+lowered > 0:
		p.Summary = fmt.Sprintf("Base wastegate duty would change in %d cell(s): %d lowered, %d raised.", raised+lowered, lowered, raised)
		if n := held.n + heldOnly; n > 0 {
			p.Summary += fmt.Sprintf(" %d more would have gained duty and are held: see the warnings.", n)
		}
	case held.n+heldOnly > 0:
		p.Summary = fmt.Sprintf("The ECU's wastegate correction is beyond the deadband on %d cell(s), but no cell is changed. %d would have gained duty and are held, because readings in the logs, readings missing from them or a setting of the tune speak against more duty: see the warnings and the held changes listed with the map.", wanted, held.n+heldOnly)
	case wanted > 0:
		p.Summary = fmt.Sprintf("The ECU's wastegate correction is beyond the deadband on %d cell(s), but no cell is changed: the settings (share applied, limits per pass), the maximum duty table or the readings on the cell (see the warnings) leave each where it is.", wanted)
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
