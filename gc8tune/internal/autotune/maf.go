package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// MAFOptions controls the MAF calibration module.
type MAFOptions struct {
	MinECT        float64 `json:"minEct"`        // °C; 0 = taken from the tune's warm-up table, at least 70
	MaxTPSRate    float64 `json:"maxTpsRate"`    // %/s; faster throttle movement counts as a transient
	MaxAirRate    float64 `json:"maxAirRate"`    // fraction/s; faster airflow change counts as a transient
	SettleTime    float64 `json:"settleTime"`    // s of steady running required before a sample counts
	MinWeight     float64 `json:"minWeight"`     // samples needed on a cell before it is changed
	Deadband      float64 `json:"deadband"`      // % error below which a cell is left alone
	MaxChange     float64 `json:"maxChange"`     // % largest change to a cell in one pass
	Gain          float64 `json:"gain"`          // share of the measured error applied (0..1)
	Smooth        bool    `json:"smooth"`        // smooth the correction between neighbouring cells
	Taper         int     `json:"taper"`         // cells over which an upward correction fades out past the logged range
	FillGap       int     `json:"fillGap"`       // longest run of cells without data that is bridged by interpolation
	OpenLoop      bool    `json:"openLoop"`      // also use wideband data in power mode
	WidebandDelay float64 `json:"widebandDelay"` // s the wideband reads late
	MaxTrim       float64 `json:"maxTrim"`       // % total trim beyond which a sample is treated as an outlier
}

// stoppedAirflow is the airflow, in g/s, above which a row that reads an
// engine speed below 400 rpm is taken to show that the engine speed column
// is something else: an engine turning that slowly is being cranked, and
// draws less than this.
const stoppedAirflow = 5.0

// DefaultMAFOptions are deliberately cautious.
func DefaultMAFOptions() MAFOptions {
	return MAFOptions{MaxTPSRate: 15, MaxAirRate: 0.25, SettleTime: 0.5, MinWeight: 20, Deadband: 1.0, MaxChange: 8, Gain: 1.0, Smooth: true, Taper: 3, FillGap: 3, OpenLoop: true, WidebandDelay: 0.15, MaxTrim: 25}
}

// MAF suggests changes to the MAF sensor calibration from fuel trims logged
// in closed loop and, when a wideband channel exists, from measured versus
// commanded lambda in power mode.
//
// The reasoning: in closed loop the ECU trims fuel until the mixture is
// stoichiometric, so a total trim of +5 % at some sensor voltage means the
// airflow read at that voltage is about 5 % low. The correction is applied
// to the final airflow (curve minus bias), which is what the ECU uses.
//
// Closed-loop trims count only on rows below wideOnlyRPM: the trim is the
// ECU's answer to the front oxygen sensor, a narrowband, and from 5000 rpm
// on only a wideband counts as a reading of the mixture (the owner's rule).
func MAF(cal *model.Cal, logs []*logdata.Log, opt MAFOptions) (*Proposal, error) {
	lim := opt.limit()
	p := &Proposal{Module: "maf", Title: "MAF sensor calibration", Options: opt}
	lim.report(p)
	if err := cal.Need(model.MAFScale); err != nil {
		return nil, err
	}
	if cal.UsesSpeedDensity() {
		return nil, fmt.Errorf("this tune blends in speed-density airflow (or has the MAF disabled), so fuel trims do not isolate the MAF calibration; this module only handles a pure MAF setup")
	}
	if cal.Table("stft_enable") != nil && !cal.Flag("stft_enable") {
		return nil, fmt.Errorf("short-term fuel trim is switched off in this tune, so there is no closed-loop correction to learn from")
	}
	tbl := cal.Table(model.MAFScale)
	n := len(tbl.X)
	bias := cal.MAFBiasValue()
	minECT := opt.MinECT
	if minECT <= 0 {
		minECT = math.Max(70, cal.WarmECT())
	}
	closed := make([]grid.Accumulator, n)
	open := make([]grid.Accumulator, n)
	secs := make([]float64, n)
	// Power-mode samples in which the wideband read leaner than the limit
	// for trims: how much of them fell on each cell, how many there were,
	// the leanest and where it was.
	veryLean := make([]float64, n)
	// leanest is one such sample: how far lean, where on the curve, the
	// reading, what it was compared with, and whether that was the leanest
	// target of the tune's maps for want of the commanded mixture.
	type leanest struct {
		err, at, far, lam, tgt   float64
		byMap, assumed, unplaced bool
		stamp                    float64
		log                      string
	}
	leanN, briefN := 0, 0 // samples that count as a lean condition, and ones that lasted a moment only
	// worstOf holds the leanest reading of a kind twice: among the samples
	// inside power mode, and among those taken as power mode started or
	// ended (see peEdge). A reading there shows the mixture of the state
	// next to it: it counts as part of a lean run that lasted, but the
	// reading quoted as the leanest comes from the samples inside power
	// mode while there are any.
	type worstOf struct{ inside, edge leanest }
	note := func(w *worstOf, r leanest, onEdge bool) {
		into := &w.inside
		if onEdge {
			into = &w.edge
		}
		if r.err > into.err {
			*into = r
		}
	}
	quoted := func(w worstOf) (r leanest, onEdge bool) {
		if w.inside.err > 0 {
			return w.inside, false
		}
		return w.edge, true
	}
	isolatedSevere, ambiguous, outside := 0, 0, 0
	var ambiguousPeak, outsidePeak leanest
	// Moderately lean controller readings without a measured duration, with
	// the breakpoints each one lies on: isolated readings, and readings whose
	// time is an assumption, however many of those there are in a row.
	type undated struct {
		w      leanest
		points []int
	}
	var isolatedModerate []undated
	var leanWorst worstOf
	var briefWorst leanest
	// Samples with a wideband reading that could not be judged, because the
	// commanded mixture or the long-term trim of that moment is missing, or
	// because the log does not show whether the ECU was in power mode: how
	// much of them fell on each cell, and how many there were of each kind.
	blind := make([]float64, n)
	blindNoTarget, blindNoTrim, blindUnknown := 0, 0, 0
	// Power-mode samples in which the wideband read lean for spellMin
	// seconds or more at a stretch: how much of them fell on each cell, how
	// many there were, the leanest, and how many of them size nothing
	// (taken while throttle or airflow was changing, as power mode started
	// or ended, or with no second reading close enough to read a value
	// between the two).
	slow := make([]float64, n)
	slowN, slowUnsized, slowUntimed := 0, 0, 0
	var slowWorst worstOf
	// How many of the lean samples counted above were taken on an engine
	// that was not warm.
	coldLean := 0
	noReading := 0       // power-mode samples of a log with a wideband column, without a reading near them
	ignoredWideband := 0 // samples with a wideband reading that may be power mode, with the option switched off
	var missingLTFT, noECT, usedVolts, usedAir, openUsed int
	// Closed-loop samples that the owner's rule leaves out (wideOnlyRPM),
	// and how long they lay on each point of the curve.
	highTrims := 0
	highSecs := make([]float64, n)
	var maxAbsTrim float64
	var openTrim grid.Accumulator // long-term trim during the power-mode samples

	// Rows that read an engine speed below 400 rpm and airflow at once, and
	// the logs they are in.
	stoppedAir, stoppedLogs := 0, map[string]int{}
	tuneSHA := WidebandTuneFingerprint(cal)
	holds := make([]mixtureHold, n)
	var unplaced mixtureHold
	var side sideRows
	for _, full := range logs {
		full = full.QualifiedWideband(tuneSHA)
		delay := mixtureDelay(full, opt.WidebandDelay)
		// Rows that hold no engine channel are set aside; the wideband is
		// read from the whole log by time further down.
		l, rows := side.engine(p, full)
		rpm, tps, ect := l.Get(logdata.RPM), l.Get(logdata.TPS), l.Get(logdata.ECT)
		volts, air, load := l.Get(logdata.MAFVolts), l.Get(logdata.MAF), l.Get(logdata.Load)
		stft, ltft := l.Get(logdata.STFT), l.Get(logdata.LTFT)
		lamT, pw := l.Get(logdata.LambdaTarget), l.Get(logdata.InjPW)
		if volts == nil && air == nil {
			p.find(Warn, "Unplaced airflow evidence", "%s has neither MAF voltage nor mass airflow. Under-load observations cannot be assigned to a unique breakpoint.", l.Name)
		}
		hasWB := l.Has(logdata.Lambda)
		if stft == nil && !hasWB {
			p.find(Warn, "No airflow sizing evidence", "%s has no short-term trim or qualified wideband. Its recorded operating regions are still checked.", l.Name)
		}
		if stft == nil && hasWB {
			p.find(Warn, "Log without fuel trims", "%s has no short-term fuel trim channel, so its closed-loop samples say nothing about the curve. Its wideband readings were still looked at: a reading in power mode that is lean, or that cannot be judged, keeps the points of the curve it falls on from losing airflow.", l.Name)
		}
		if ltft == nil {
			missingLTFT++
		}
		if ect == nil {
			noECT++
		}
		pr := prepare(l, opt.MaxTPSRate, opt.MaxAirRate)
		var act []bool
		if stft != nil {
			act = active(l, stft, 1.0, 0.2)
		}
		// The wideband reading, moved back by its delay. lamW is the value
		// read off the line between the two readings around a sample's
		// moment, which is what a correction is sized from. lamLo and lamHi
		// are the richest and the leanest of the readings around the moment
		// as they were logged: those two, with the readings of rows that
		// share the time of one of them (logdata.Log.ShiftedRange). This
		// range can veto a correction at either neighboring breakpoint.
		// Warning counts below come from the underlying controller instants.
		var lamW, lamLo, lamHi, qualified []float64
		var wbAssumed []bool
		var aligned logdata.WidebandAlignment
		if hasWB {
			aligned = full.WidebandAlignment(delay)
			lamW, qualified = logdata.Pick(aligned.Value, rows), logdata.Pick(aligned.Qualified, rows)
			lamLo, lamHi = logdata.Pick(aligned.Lo, rows), logdata.Pick(aligned.Hi, rows)
			wbAssumed = pickFlags(aligned.TimeAssumed, rows)
		}
		rests := restsOn(aligned, rows)
		// keep notes that a sample speaks against taking airflow out of
		// the cells it lies on.
		keep := func(what []float64, pos grid.Position) {
			what[pos.Index] += 1 - pos.Frac
			if pos.Index+1 < n && pos.Frac > 0 {
				what[pos.Index+1] += pos.Frac
			}
		}
		where := func(pos grid.Position) float64 {
			x := tbl.X[pos.Index]
			if pos.Index+1 < n && pos.Frac > 0 {
				x += pos.Frac * (tbl.X[pos.Index+1] - tbl.X[pos.Index])
			}
			return x
		}
		loadAt := func(i int) float64 {
			ld := at(load, i)
			if nan(ld) && air != nil && rpm != nil && rpm[i] > 0 {
				ld = air[i] * 60 / rpm[i]
			}
			return ld
		}
		// mode says whether the ECU was in power mode (open loop) on a
		// sample, and whether the log shows that.
		mode := func(i int) (inPE, known bool) {
			if lamT != nil && logdata.ValidLambda(lamT[i]) {
				return lamT[i] < 0.995, true
			}
			if rpm != nil && tps != nil {
				switch cal.PE(at(rpm, i), loadAt(i), at(tps, i)) {
				case model.PEOff:
					return false, true
				case model.PEOn:
					return true, true
				}
			}
			return false, false
		}
		pe, modeKnown := make([]bool, l.Len()), make([]bool, l.Len())
		for i := range pe {
			pe[i], modeKnown[i] = mode(i)
		}
		edge := peEdges(l, pe, modeKnown)
		// Runs of power-mode samples in which the wideband read leaner
		// than the limit for trims, and in which it read lean at all.
		var lean, lean4 spell
		place := func(i int) (grid.Position, bool) {
			if volts != nil && !nan(volts[i]) {
				pos, err := grid.Locate(tbl.X, volts[i])
				return pos, err == nil
			}
			if air != nil && !nan(air[i]) {
				return cal.MAFPosition(air[i])
			}
			return grid.Position{}, false
		}
		holdAt := func(pos grid.Position, placed bool, h mixtureHold) {
			if !placed {
				unplaced.add(h)
				return
			}
			if pos.Frac < 1 {
				holds[pos.Index].add(h)
			}
			if pos.Frac > 0 && pos.Index+1 < n {
				holds[pos.Index+1].add(h)
			}
		}
		add := func(acc []grid.Accumulator, pos grid.Position, e, w float64, dt float64) {
			if pos.Clamped != 0 {
				return
			}
			acc[pos.Index].Add(e, w*(1-pos.Frac))
			secs[pos.Index] += dt * (1 - pos.Frac)
			if pos.Index+1 < n && pos.Frac > 0 {
				acc[pos.Index+1].Add(e, w*pos.Frac)
				secs[pos.Index+1] += dt * pos.Frac
			}
		}
		// A missing logged command can still bound a severe observation against
		// the leanest mixture the ECU could have commanded.
		reference := func(i int) (float64, bool) {
			return mixtureReference(cal, at(lamT, i), at(rpm, i), loadAt(i))
		}
		leanError := func(i int, peak, ref float64, byMap bool) float64 {
			ratio := peak / ref
			err := (ratio - 1) * 100
			if lt := at(ltft, i); !byMap && !nan(lt) {
				err = math.Max(err, (ratio*(1+lt/100)-1)*100)
			}
			return err
		}

		protect := newProtectionSignals(cal, l)
		// A controller can supply many readings between ECU polls. Count
		// each source instant once, at the operating point reached after
		// applying sensor delay. These observations can veto an optimistic
		// row, but never provide an interpolated value for correction sizing.
		// outsideRow: a lean reading judged against no ECU poll lies next
		// to the row, which sizes nothing (below).
		var severeRow, sparse, outsideRow []bool
		var events []logdata.WidebandObservation
		var severe, moderate []sourceLeanState
		if hasWB {
			events = full.WidebandObservations(delay, rows)
			severe, moderate = make([]sourceLeanState, len(events)), make([]sourceLeanState, len(events))
			severeRow, outsideRow = make([]bool, l.Len()), make([]bool, l.Len())
			sparse = make([]bool, len(events))
			for j := range events {
				sparse[j] = sparseSource(events, j)
			}
			splitSourceRuns(events, func(a, b int) bool {
				return l.Gap[b] || pr.assumed(a) || pr.assumed(b) ||
					modeKnown[a] != modeKnown[b] || pe[a] != pe[b] ||
					(at(rpm, a) < 400) != (at(rpm, b) < 400)
			})
			for j, e := range events {
				// A fast controller may land between rows with different commands.
				// A possible lean reading holds both endpoints. Declare it lean
				// only when all plausible operating points agree: their commands
				// may differ (a power-mode target can step on every poll of a
				// pull) as long as the reading is lean, or not, against each.
				// Lean against each, it is judged against the nearest row also
				// where it is beyond the outlier limit against one of them only;
				// not lean against either, the outlier limit has to agree too, as
				// the long-term trim can take one row beyond it.
				eligible := func(k int) bool {
					return !(at(rpm, k) < 400) && pe[k] && modeKnown[k]
				}
				if e.Outside {
					// Judged against no ECU poll: what the engine did at
					// its moment is not known. Lean against a poll nearest
					// it, as below, or beyond the outlier limit against
					// one, it holds the points of those polls, and they
					// size nothing. Unlike a reading below, it is not left
					// out where those polls are in the first or last 0.3 s
					// of power mode: as what the engine did at its moment
					// is not known, a lean one is not put down to a
					// wideband that lags behind the start or end of power
					// mode (line 23bx).
					lean := false
					for k := e.FirstRow; k <= e.LastRow; k++ {
						ref, byMap := reference(k)
						if eligible(k) && (exceedsPercent((e.Hi/ref-1)*100, leanMin) || leanError(k, e.Hi, ref, byMap) > opt.MaxTrim) {
							lean = true
						}
					}
					if lean {
						if opt.OpenLoop {
							outside++
							if e.Hi > outsidePeak.lam {
								outsidePeak = leanest{lam: e.Hi, stamp: e.Time, assumed: e.Assumed, log: l.Name}
							}
						}
						for k := e.FirstRow; k <= e.LastRow; k++ {
							qualified[k], lamW[k], outsideRow[k] = math.NaN(), math.NaN(), true
							pos, ok := place(k)
							holdAt(pos, ok, mixtureHold{reduction: outsideHold})
						}
					}
					continue
				}
				// Only a row whose evidence rests on the reading is judged
				// by it: a reading between two polls that each have one at
				// their moment changes nothing for them, whatever its time
				// or value (user guide, "Which logs work": "Only the
				// readings a row is judged by count for this"; line 23ce).
				for k := e.FirstRow; k <= e.LastRow; k++ {
					if (e.Conflict || e.Assumed || !logdata.ValidLambda(e.Lo) || !logdata.ValidLambda(e.Hi)) && rests(k, e) {
						qualified[k], lamW[k] = math.NaN(), math.NaN()
					}
				}
				compatible := compatibleSource(e, func(a, b int) bool {
					ar, am := reference(a)
					br, bm := reference(b)
					leanA := exceedsPercent((e.Hi/ar-1)*100, leanMin)
					return eligible(a) == eligible(b) && am == bm && nan(ar) == nan(br) &&
						leanA == exceedsPercent((e.Hi/br-1)*100, leanMin) &&
						(leanA || (leanError(a, e.Hi, ar, am) > opt.MaxTrim) == (leanError(b, e.Hi, br, bm) > opt.MaxTrim))
				})
				samePosition := compatibleSource(e, func(a, b int) bool {
					pa, oka := place(a)
					pb, okb := place(b)
					return oka && okb && pa == pb
				})
				// A reading lean only against rows in the first or last 0.3 s
				// of power mode is left out here, as the aligned analysis
				// leaves out a short lean moment there (safety-and-limits.md):
				// the wideband shows the mixture of the state next to it, and
				// at power-mode entry with a lagging wideband one reading
				// always still shows closed loop. A run of half a second or
				// more still counts (below).
				adverse := false
				for k := e.FirstRow; k <= e.LastRow; k++ {
					ref, byMap := reference(k)
					if eligible(k) && !edge[k] {
						adverse = adverse || exceedsPercent((e.Hi/ref-1)*100, leanMin) || leanError(k, e.Hi, ref, byMap) > opt.MaxTrim
					}
				}
				if adverse {
					if !compatible && opt.OpenLoop {
						ambiguous++
						if e.Hi > ambiguousPeak.lam {
							ambiguousPeak = leanest{lam: e.Hi, stamp: e.Time, assumed: e.Assumed, log: l.Name}
						}
					}
					for k := e.FirstRow; k <= e.LastRow; k++ {
						// A nearer reading that does not hold the row by
						// itself cannot clear this observation. What holds
						// a row by its own reading (mixtureSafety) judges
						// it as logged, against the logged command: a
						// reading lean only once the long-term trim is
						// taken out holds nothing there (line 23bw).
						// Where the reading says different things against
						// the polls, it sizes nothing by itself, but the
						// readings a poll's sample rests on size it
						// whatever else is said of them (user guide, "MAF
						// sensor calibration"): its points are held below.
						if !compatible || protect.adverse(k, qualified[k]) == "" {
							qualified[k] = math.NaN()
						}
						if !compatible || !samePosition {
							pos, ok := place(k)
							holdAt(pos, ok, mixtureHold{reduction: "wideband peak between different ECU operating points"})
						}
					}
				}
				if !opt.OpenLoop || !compatible {
					continue
				}
				i := e.Row
				if l.Gap[i] || at(rpm, i) < 400 || modeKnown[i] && !pe[i] {
					continue
				}
				if !modeKnown[i] || !(e.Hi > 0) {
					severe[j], moderate[j] = sourceSilent, sourceSilent
					continue
				}
				ref, byMap := reference(i)
				err := leanError(i, e.Hi, ref, byMap)
				if err > opt.MaxTrim {
					severe[j], moderate[j] = sourceLean, sourceLean
					for k := e.FirstRow; k <= e.LastRow; k++ {
						severeRow[k] = true
					}
				} else if exceedsPercent((e.Hi/ref-1)*100, leanMin) {
					// Lean against the commanded mixture or against the
					// leanest the ECU can have commanded, with or without
					// the long-term trim, as on the ECU's polls below
					// (lines 23cn, 23cp). How far lean it was is known
					// only against the commanded mixture.
					moderate[j] = sourceLean
					if byMap {
						severe[j] = sourceSilent
					}
				} else if byMap || nan(ref) {
					severe[j], moderate[j] = sourceSilent, sourceSilent
				}
			}
		}
		front := stockFrontVoltage(cal, l)
		opportunities := mixtureOpportunity(full, rows, delay)
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			pos, ok := place(i)
			inPE, known := mode(i)
			if r := at(rpm, i); !(r < 400) {
				h := mixtureSafety(protect, i, loadAt(i), at(qualified, i), inPE, known, edge[i], opportunities[i], front, DefaultFuelOptions().RichVolts)
				if h.reason() != "" {
					holdAt(pos, ok, h)
				}
			}
			if l.Gap[i] {
				lean.end()
				lean4.end()
				p.Samples.reject("start of a recording")
				continue
			}
			if r := at(rpm, i); r < 400 {
				// The engine was not running. Such a row is not asked what
				// it holds against taking airflow out (above), so it sizes
				// nothing either. Where it reads airflow all the same, the
				// engine speed column is something else.
				lean.endAt(i, l.Time[i])
				lean4.endAt(i, l.Time[i])
				if ok && pos.Clamped == 0 && tbl.Z[0][pos.Index] > stoppedAirflow {
					stoppedAir++
					stoppedLogs[l.Name]++
				}
				p.Samples.reject("engine not running")
				continue
			}
			// An engine that is not warm sizes nothing: the ECU enriches the
			// mixture then, and the trims answer for that as well. A
			// wideband reading taken in power mode still counts against
			// taking airflow out of the cells it lies on, as it does on any
			// other sample that sizes nothing.
			cold := ect == nil || nan(ect[i]) || ect[i] < minECT
			if known && !inPE {
				// A sample that is not one of power mode ends a run of lean
				// power-mode samples. One that says nothing does not, and
				// the time it stands for is part of the run where such a
				// sample ends it soon after (spell.endAt, line 23cl).
				lean.endAt(i, l.Time[i])
				lean4.endAt(i, l.Time[i])
			}
			// Is there a wideband reading taken near this moment?
			near := hasWB && !nan(lamHi[i])
			if cold && !(ok && pos.Clamped == 0 && near && opt.OpenLoop && (inPE || !known)) {
				p.Samples.reject("engine not warm")
				continue
			}
			if !ok {
				p.Samples.reject("no airflow reading")
				continue
			}
			if pos.Clamped != 0 {
				p.Samples.reject("outside the MAF curve")
				continue
			}
			// left counts a sample that sizes nothing under its reason; on
			// an engine that is not warm, that is the reason.
			left := func(reason string) {
				if cold {
					reason = "engine not warm"
				}
				p.Samples.reject(reason)
			}
			if !known {
				// The sample may be one of power mode. A wideband reading
				// on it cannot be judged, and it may have read lean: it
				// speaks against taking airflow out of the cells it lies on.
				switch {
				case near && opt.OpenLoop:
					keep(blind, pos)
					blindUnknown++
					left("power mode cannot be told, wideband reading that cannot be judged")
				case near:
					ignoredWideband++
					p.Samples.reject("cannot tell closed loop from power mode")
				default:
					p.Samples.reject("cannot tell closed loop from power mode")
				}
				continue
			}
			lt := 0.0
			if ltft != nil {
				lt = ltft[i]
			}
			if inPE {
				// Open loop: only usable with a wideband.
				if !near {
					if hasWB {
						noReading++
						p.Samples.reject("power mode (open loop), no wideband reading near")
					} else {
						p.Samples.reject("power mode (open loop)")
					}
					continue
				}
				if !opt.OpenLoop {
					ignoredWideband++
					p.Samples.reject("power mode (open loop)")
					continue
				}
				// No reading of the mixture: 0 or below. A moment with a
				// reading above 0 as well is judged by its leanest reading,
				// and sizes nothing (fuel.go has the same rule).
				if lamHi[i] <= 0 {
					left("implausible reading")
					continue
				}
				// A sample is taken at its word on its own when the engine
				// was warm and ran steadily, and power mode neither just
				// started nor is about to end. Any other sample sizes
				// nothing, and a lean reading on it counts only as part of
				// a run of spellMin seconds or more: see peEdge and
				// spellMin. A row whose time is an assumption sizes nothing
				// (below), but a lean reading on it is taken at its word as
				// on a row of steady running: whether the engine ran
				// steadily before it is not known, and a lean reading is
				// not set aside on a guess. So is a reading moved onto the
				// row from one whose time is an assumption, by the
				// wideband's delay: untimed (fuel.go has the same rule).
				untimed := pr.assumed(i) || (wbAssumed != nil && wbAssumed[i])
				steady := (pr.quiet[i] >= 0.3 || untimed) && !cold
				onEdge := edge[i]
				// What the reading is compared with: the mixture the ECU
				// commanded at that moment. Where the log does not hold it,
				// the leanest mixture the ECU can have commanded there says
				// at least whether the reading was lean whichever applied.
				tgt := at(lamT, i)
				haveTgt := logdata.ValidLambda(tgt)
				noTrim := ltft == nil || nan(lt)
				ref, byMap := reference(i)
				m := leanError(i, lamHi[i], ref, byMap)
				if m > opt.MaxTrim {
					// Too far lean to size a correction from, and too lean
					// to ignore: it speaks against taking airflow out of
					// the cells it lies on. Whether it counts is settled
					// when the run of such samples ends.
					// The aligned range also protects neighboring breakpoints.
					// Only the source pass above counts the observation.
					lean.add(i, l.Time[i], pr.dt[i], func(long bool) {
						if long || !onEdge {
							keep(veryLean, pos)
						}
					})
					lean4.add(i, l.Time[i], pr.dt[i], func(long bool) {
						if long {
							keep(slow, pos)
						}
					})
					left("power mode, leaner than the limit for trims")
					continue
				}
				if severeRow[i] {
					left("power mode, leaner than the limit for trims")
					continue
				}
				if haveTgt {
					// Judged against the commanded mixture and not that far
					// out: a run of very lean samples ends here.
					lean.endAt(i, l.Time[i])
				}
				// Whether a sample is lean for a run of lean samples goes
				// by the leanest of the readings around its moment, as in
				// the fuelling check, compared with the mixture the ECU
				// commanded or, where the log does not hold it, with the
				// leanest it can have commanded there: more than 4 % leaner
				// than that is lean whichever applied, with or without the
				// long-term trim. A reading that is not lean against the
				// commanded mixture ends the run; one compared with the
				// leanest command that is not lean against it could not be
				// judged, and says nothing (lines 23cn, 23co, 23cp).
				if exceedsPercent((lamHi[i]/ref-1)*100, leanMin) {
					lean4.add(i, l.Time[i], pr.dt[i], func(long bool) {
						if long {
							keep(slow, pos)
						}
					})
				} else if haveTgt {
					lean4.endAt(i, l.Time[i])
				}
				// A wideband reading says nothing without the mixture the
				// ECU commanded at that moment, and it cannot be worked out
				// both ways without the long-term trim. Such a sample sizes
				// nothing, but the wideband may have read lean there: it
				// speaks against taking airflow out of the cells it lies on.
				if !haveTgt || noTrim {
					keep(blind, pos)
					if !haveTgt {
						blindNoTarget++
					} else {
						blindNoTrim++
					}
					left("power mode, wideband reading that cannot be judged")
					continue
				}
				if !steady || onEdge || nan(lamW[i]) || pr.assumed(i) {
					switch {
					case cold:
						p.Samples.reject("engine not warm")
					case untimed:
						p.Samples.reject(timeAssumed)
					case !steady:
						p.Samples.reject("transient")
					case onEdge:
						p.Samples.reject("power mode just entered or about to end")
					case lamLo[i] <= 0:
						p.Samples.reject("implausible reading")
					case i < len(outsideRow) && outsideRow[i]:
						p.Samples.reject(outsideHold)
					default:
						p.Samples.reject("power mode, no second wideband reading close by")
					}
					continue
				}
				// lambda measured / target = real air / air the ECU fuelled
				// for. If the ECU kept applying its long-term trim, the
				// airflow error is that ratio with the trim taken out; if
				// it did not, the ratio alone. Which of the two this ECU
				// does is not known here, so both are worked out and the
				// one that reads more air is used. The other one would
				// mean less fuel on the strength of an assumption.
				ratio := lamW[i] / tgt
				e := math.Max((ratio-1)*100, (ratio*(1+lt/100)-1)*100)
				if math.IsNaN(e) || e < -opt.MaxTrim {
					p.Samples.reject("implausible reading")
					continue
				}
				add(open, pos, e, 1, pr.dt[i])
				openTrim.Add(lt, 1)
				p.Samples.Used++
				openUsed++
				continue
			}
			if stft == nil || nan(stft[i], lt) {
				p.Samples.reject("no fuel trim reading")
				continue
			}
			if pw != nil && !nan(pw[i]) && pw[i] < 0.3 {
				p.Samples.reject("fuel cut")
				continue
			}
			if !act[i] {
				p.Samples.reject("fuel trim not active (open loop or fuel cut)")
				continue
			}
			if pr.assumed(i) {
				p.Samples.reject(timeAssumed)
				continue
			}
			if pr.quiet[i] < opt.SettleTime {
				p.Samples.reject("transient")
				continue
			}
			e := ((1+stft[i]/100)*(1+lt/100) - 1) * 100
			if math.Abs(e) > maxAbsTrim {
				maxAbsTrim = math.Abs(e)
			}
			if math.Abs(e) > opt.MaxTrim {
				p.Samples.reject("fuel trim at its limit")
				continue
			}
			if i < len(outsideRow) && outsideRow[i] {
				// A lean reading judged against no ECU poll lies next to
				// this poll: the polls nearest it size nothing, in closed
				// loop as in power mode (line 23bx).
				p.Samples.reject(outsideHold)
				continue
			}
			if !(at(rpm, i) < wideOnlyRPM) {
				// From wideOnlyRPM on only a wideband counts as a reading
				// of the mixture (against.go). A closed-loop trim is the
				// ECU's answer to the front oxygen sensor, a narrowband,
				// so it sizes nothing there, nor on a row without an
				// engine speed reading, which may have been taken there.
				// The curve has no engine speed axis, so each row is
				// judged by its own engine speed.
				// Its time is split between the points it lies between as
				// add splits it (a sample off the curve was left out above).
				p.Samples.reject(trimsFrom5000)
				highTrims++
				highSecs[pos.Index] += pr.dt[i] * (1 - pos.Frac)
				if pos.Index+1 < n && pos.Frac > 0 {
					highSecs[pos.Index+1] += pr.dt[i] * pos.Frac
				}
				continue
			}
			add(closed, pos, e, 1, pr.dt[i])
			p.Samples.Used++
			if volts != nil {
				usedVolts++
			} else {
				usedAir++
			}
		}
		lean.end()
		lean4.end()
		// A slow controller cannot establish that a transient excursion was
		// brief. Its peak can warn without any measured controller duration.
		veryTime, moderateTime := sourceLeanTimes(events, severe), sourceLeanTimes(events, moderate)
		for j, e := range events {
			if moderate[j] != sourceLean {
				continue
			}
			i := e.Row
			ref, byMap := reference(i)
			onEdge := edge[i]
			cold := ect == nil || nan(ect[i]) || ect[i] < minECT
			steady := (pr.quiet[i] >= 0.3 || pr.assumed(i) || e.Assumed) && !cold
			w := leanest{err: (e.Hi/ref - 1) * 100, at: math.Inf(1), far: math.Inf(-1), lam: e.Hi, tgt: ref, byMap: byMap,
				assumed: e.Assumed, stamp: e.Time, log: l.Name}
			for k := e.FirstRow; k <= e.LastRow; k++ {
				if placed, ok := place(k); ok && placed.Clamped == 0 {
					w.at, w.far = math.Min(w.at, where(placed)), math.Max(w.far, where(placed))
					if moderateTime[j].Sustained {
						keep(slow, placed)
					}
					if severe[j] == sourceLean && (veryTime[j].Sustained || !edge[k]) {
						keep(veryLean, placed)
					}
				} else {
					w.unplaced = true
					if severe[j] == sourceLean && !edge[k] || moderateTime[j].Sustained {
						unplaced.add(mixtureHold{reduction: "lean wideband reading without a calibrated airflow position"})
					}
				}
			}
			if severe[j] == sourceLean {
				w.err = leanError(i, e.Hi, ref, byMap)
				switch {
				case veryTime[j].Sustained || (steady || sparse[j]) && !onEdge:
					leanN++
					if veryTime[j].Seconds == 0 {
						isolatedSevere++
					}
					note(&leanWorst, w, onEdge)
				case !onEdge:
					briefN++
					if w.err > briefWorst.err {
						briefWorst = w
					}
				}
				if cold && (veryTime[j].Sustained || !onEdge) {
					coldLean++
				}
			} else if moderateTime[j].Sustained {
				slowN++
				if moderateTime[j].Seconds == 0 {
					slowUntimed++
				}
				note(&slowWorst, w, onEdge)
				if !steady || onEdge || nan(lamW[i]) || pr.assumed(i) || severeRow[i] || byMap || nan(at(ltft, i)) {
					slowUnsized++
				}
				if cold {
					coldLean++
				}
			} else if !onEdge && moderateTime[j].Seconds == 0 {
				reading := undated{w: w}
				for k := e.FirstRow; k <= e.LastRow; k++ {
					pos, ok := place(k)
					if !ok || pos.Clamped != 0 {
						continue
					}
					if pos.Frac < 1 {
						reading.points = append(reading.points, pos.Index)
					}
					if pos.Frac > 0 && pos.Index+1 < n {
						reading.points = append(reading.points, pos.Index+1)
					}
				}
				isolatedModerate = append(isolatedModerate, reading)
			}
		}
	}

	// Per-cell estimate: closed- and open-loop evidence combined by weight.
	mc := &MapChange{MapID: model.MAFScale, Quantity: "fuelling error, % (positive = airflow reads low)", Evidence: [][]Evidence{make([]Evidence, n)}}
	corr := make([]float64, n)   // % correction to apply
	have := make([]bool, n)      // cell has enough data
	weight := make([]float64, n) // evidence weight
	// floor is the lowest correction a cell's own power-mode data supports.
	// The two kinds of evidence are pooled, and a cell with much closed-loop
	// data and a little power-mode data follows the closed-loop data. Where
	// that would take out more airflow than the wideband supports, it would
	// lean the mixture in power mode, where nothing corrects it. So a cell
	// with power-mode data is never moved below that data: not at all when
	// the wideband read on target or lean, and no further than the wideband
	// shows when it read rich.
	floor := make([]float64, n)
	both := make([]string, n) // the two figures, for the printed reason
	type clash struct {
		at            int
		closed, power float64
	}
	var clashes []clash
	hold := func(i int) bool {
		if corr[i] < floor[i] {
			corr[i] = floor[i]
			return true
		}
		return false
	}
	leanHeld := 0  // cells kept from losing airflow by very lean power-mode samples
	blindHeld := 0 // the same, by wideband readings that could not be judged
	slowHeld := 0  // the same, by lean readings that size nothing
	for i := 0; i < n; i++ {
		holds[i].add(unplaced)
		floor[i] = math.Inf(-1)
		if open[i].W > 0 {
			floor[i] = math.Min(open[i].Mean(), 0)
		}
		// A power-mode sample that read leaner than the limit for trims was
		// not used to size anything, but it does hold the cell: one such
		// sample is enough.
		if veryLean[i] > 0 {
			floor[i] = 0
		}
		// So does a wideband reading in power mode that could not be judged,
		// and a run of lean readings.
		if blind[i] > 0 || slow[i] > 0 {
			floor[i] = 0
		}
		if holds[i].reason() != "" {
			floor[i] = 0
		}
		w := closed[i].W + open[i].W
		ev := Evidence{Weight: w, Seconds: secs[i], Hold: holds[i].reason()}
		if w > 0 {
			// Pool the closed- and open-loop evidence by weight.
			var sx, s2 float64
			ev.Min, ev.Max = math.Inf(1), math.Inf(-1)
			parts := []grid.Accumulator{closed[i], open[i]}
			for _, a := range parts {
				if a.W > 0 {
					sx += a.WX
					ev.Min, ev.Max = math.Min(ev.Min, a.Min), math.Max(ev.Max, a.Max)
				}
			}
			mean := sx / w
			for _, a := range parts {
				if a.W > 0 {
					d := a.Mean() - mean
					s2 += a.W * (a.Std()*a.Std() + d*d)
				}
			}
			ev.Mean, ev.Std = mean, math.Sqrt(s2/w)
			weight[i] = w
			if w >= opt.MinWeight {
				have[i] = true
				corr[i] = mean
			}
			if closed[i].W > 0 && open[i].W > 0 {
				both[i] = fmt.Sprintf(" (closed loop %+.1f %% over %.0f, power mode %+.1f %% over %.0f)", closed[i].Mean(), closed[i].W, open[i].Mean(), open[i].W)
			}
		}
		mc.Evidence[0][i] = ev
	}
	raw := append([]float64(nil), corr...)
	for i := 0; i < n; i++ {
		if !have[i] || !hold(i) || raw[i] > -opt.Deadband {
			continue
		}
		switch {
		case veryLean[i] > 0:
			leanHeld++
		case blind[i] > 0:
			blindHeld++
		case open[i].W > 0 && raw[i] < math.Min(open[i].Mean(), 0):
			// The samples a correction is sized from hold the cell by
			// themselves.
			clashes = append(clashes, clash{i, closed[i].Mean(), open[i].Mean()})
		default:
			slowHeld++
		}
	}

	// Smooth between neighbouring cells that both have data. Smoothing is
	// there to even out noise, not to overrule a cell: a cell with enough
	// data of its own stays within smoothReach of what that data shows,
	// however much more data the cell next to it has.
	if opt.Smooth {
		sm := append([]float64(nil), corr...)
		for i := 0; i < n; i++ {
			if !have[i] {
				continue
			}
			sw, sx := 2*weight[i], 2*weight[i]*corr[i]
			for _, j := range []int{i - 1, i + 1} {
				if j >= 0 && j < n && have[j] {
					sw += weight[j]
					sx += weight[j] * corr[j]
				}
			}
			sm[i] = grid.Clamp(sx/sw, corr[i]-smoothReach, corr[i]+smoothReach)
		}
		copy(corr, sm)
		for i := 0; i < n; i++ {
			hold(i)
		}
	}
	// Neighbouring cells whose own data is far apart.
	jumps, worst, worstAt := 0, 0.0, -1
	for i := 0; i+1 < n; i++ {
		if !have[i] || !have[i+1] {
			continue
		}
		if d := math.Abs(raw[i] - raw[i+1]); d >= neighbourJump {
			jumps++
			if d > worst {
				worst, worstAt = d, i
			}
		}
	}
	reason := make([]string, n)
	beyond := 0 // cells with data whose error is outside the deadband
	for i := 0; i < n; i++ {
		if !have[i] {
			continue
		}
		if math.Abs(corr[i]) < opt.Deadband {
			corr[i] = 0
			continue
		}
		beyond++
		evened := ""
		switch {
		case corr[i] == floor[i] && raw[i] < floor[i]-0.05:
			evened = fmt.Sprintf("; held at %+.1f %%, which is as far as the power-mode data of this cell goes", corr[i])
			switch {
			case veryLean[i] > 0:
				evened = "; no airflow taken out, because the wideband read very lean here in power mode"
			case blind[i] > 0:
				evened = "; no airflow taken out, because a wideband reading taken here could not be judged"
			case slow[i] > 0:
				evened = "; no airflow taken out, because the wideband read lean here in power mode for a while"
			}
		case math.Abs(corr[i]-raw[i]) >= 0.05:
			evened = fmt.Sprintf("; evened out with the neighbouring cells to %+.1f %%", corr[i])
		}
		c := corr[i] * opt.Gain
		lim := ""
		if math.Abs(c) > opt.MaxChange {
			c = math.Copysign(opt.MaxChange, c)
			lim = fmt.Sprintf("; limited to %.0f %% per pass", opt.MaxChange)
		}
		corr[i] = c
		reason[i] = fmt.Sprintf("measured error %+.1f %% over %.0f samples%s%s%s", raw[i], weight[i], both[i], evened, lim)
	}
	// Fill short gaps between corrected cells by interpolation, and fade the
	// correction out into longer gaps and past the ends of the logged range,
	// so the curve keeps its shape instead of getting a step.
	first, last := -1, -1
	for i := 0; i < n; i++ {
		if have[i] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	type span struct{ from, to int } // cells from..to (inclusive) have no data
	var gaps []span
	// Only corrections that add airflow are faded into cells without data.
	// Reading less air means less fuel and, through the lower load, more
	// ignition advance; a cell is never leaned out on the strength of one
	// neighbour alone. (A short run of empty cells between two corrected
	// cells is a different case: it is filled from both sides, below.)
	fade := func(edge, dir, room int) {
		if corr[edge] <= 0 {
			return
		}
		for k := 1; k <= opt.Taper && k <= room; k++ {
			j := edge + dir*k
			if j < 0 || j >= n {
				break
			}
			corr[j] = corr[edge] * (1 - float64(k)/float64(opt.Taper+1))
			reason[j] = "no data here; correction faded out from the nearest logged cell"
		}
	}
	if first >= 0 {
		prev := first
		for i := first + 1; i <= last; i++ {
			if !have[i] {
				continue
			}
			empty := i - prev - 1
			switch {
			case empty > 0 && empty <= opt.FillGap:
				for j := prev + 1; j < i; j++ {
					f := float64(j-prev) / float64(empty+1)
					corr[j] = corr[prev]*(1-f) + corr[i]*f
					if corr[j] != 0 {
						reason[j] = "interpolated between neighbouring cells that have data"
					}
				}
			case empty > opt.FillGap:
				gaps = append(gaps, span{prev + 1, i - 1})
				fade(prev, +1, empty/2)
				fade(i, -1, empty/2)
			}
			prev = i
		}
		fade(first, -1, n)
		fade(last, +1, n)
	}
	// Cells that were filled in from their neighbours can have power-mode
	// data of their own, too little to count as enough. It still holds.
	for i := 0; i < n; i++ {
		if hold(i) {
			if corr[i] == 0 {
				reason[i] = ""
			} else {
				reason[i] += fmt.Sprintf("; held at %+.1f %%, which is as far as the power-mode data of this cell goes", corr[i])
			}
		}
	}

	// Neither smoothing nor tapering may alter a breakpoint that also ran
	// under load without measured mixture.
	for i, h := range holds {
		if h.fixed != "" {
			corr[i] = 0
			reason[i] = ""
		}
	}

	// New stored values.
	old := tbl.Z[0]
	newV := append([]float64(nil), old...)
	for i := 0; i < n; i++ {
		flow := old[i] - bias
		if corr[i] == 0 || flow <= 0 {
			if flow <= 0 {
				corr[i] = 0
			}
			continue
		}
		newV[i] = math.Round(((flow*(1+corr[i]/100))+bias)*100) / 100
	}
	// The curve must keep rising with voltage. Wherever a suggestion would
	// make a pair of neighbouring points fall that rises (or is level) in
	// the current tune, the upper point is raised until it does not. Only
	// ever raised: that leaves a cell with more airflow than its data asked
	// for, which is the rich side, and it never takes airflow out of a cell
	// that had no data saying so. A pair that already falls in the current
	// tune is left as it is; the checks on the draft report it.
	// Preserve an immovable upper breakpoint by backing out conflicting
	// increases to its left before the ordinary rising-curve repair.
	anchored := false
	for i := n - 1; i > 0; i-- {
		anchored = anchored || holds[i].fixed != ""
		if anchored && newV[i-1] > old[i-1] && ((old[i] > old[i-1] && newV[i-1] >= newV[i]) || (old[i] == old[i-1] && newV[i-1] > newV[i])) {
			newV[i-1] = old[i-1]
		} else {
			anchored = false
		}
	}
	fixed := 0
	for i := 1; i < n; i++ {
		var v float64
		switch {
		case old[i] > old[i-1] && newV[i] <= newV[i-1]:
			v = math.Round((newV[i-1]+0.01)*100) / 100
		case old[i] == old[i-1] && newV[i] < newV[i-1]:
			v = newV[i-1]
		default:
			continue
		}
		newV[i] = v
		fixed++
		if reason[i] == "" {
			reason[i] = "raised to keep the curve rising"
		} else {
			reason[i] += "; raised to keep the curve rising"
		}
	}
	changed, limited := 0, 0
	lo, hi := math.Inf(1), math.Inf(-1)
	for i := 0; i < n; i++ {
		if newV[i] == old[i] {
			continue
		}
		why := reason[i]
		if secs := math.Round(highSecs[i]*10) / 10; secs > 0 {
			if why != "" {
				why += "; "
			}
			why += fmt.Sprintf("%.1f s of closed-loop running on this point at 5000 rpm or more, or without an engine speed reading, left out: from 5000 rpm on only a wideband counts", secs)
		}
		mc.Cells = append(mc.Cells, CellChange{Row: 0, Col: i, Old: old[i], New: newV[i], Reason: why})
		changed++
		if flow := old[i] - bias; flow > 0 {
			pc := ((newV[i]-bias)/flow - 1) * 100
			lo, hi = math.Min(lo, pc), math.Max(hi, pc)
		}
		if have[i] && math.Abs(raw[i])*opt.Gain > opt.MaxChange {
			limited++
		}
	}
	p.Maps = []*MapChange{mc}

	// Findings.
	var held int
	for _, h := range holds {
		if h.reason() != "" {
			held++
		}
	}
	if held > 0 {
		p.find(Warn, "Airflow changes held under load", "%d breakpoints share under-load observations with missing or adverse protection evidence; inspect the cell hold reasons.", held)
	}
	if p.Samples.Used == 0 {
		p.find(Warn, "No usable samples", "None of the %d log samples met the conditions for judging the MAF curve (warm engine, steady running, closed loop with active fuel trim below 5000 rpm). See the rejection counts.", p.Samples.Total)
	}
	if highTrims > 0 {
		p.find(Info, "Fuel trims from 5000 rpm on left out", "%d closed-loop sample(s) at 5000 rpm or more, or on rows without an engine speed reading, were left out. A closed-loop fuel trim is the ECU's answer to the front oxygen sensor, a narrowband, and from 5000 rpm on only a wideband counts as a reading of the mixture. Power-mode samples with a wideband whose source has been confirmed can size the curve from 5000 rpm on as below it.", highTrims)
	}
	if first >= 0 {
		p.find(Info, "Coverage", "Cells with enough data span %.2f V to %.2f V (%d of %d cells). Outside that range the curve is unchanged, except that a correction which adds airflow is faded out over up to %d cells; a reduction ends at the last cell with data. Inside the range, up to %d cells in a row without data are filled in from the corrected cells on both sides of them.", tbl.X[first], tbl.X[last], count(have), n, opt.Taper, opt.FillGap)
	}
	for _, g := range gaps {
		p.find(Info, "Gap in the logged range", "No usable data between %.2f V and %.2f V (%d cells), so those cells keep their current values (apart from the fade-out of an upward correction next to them). This band is usually crossed only briefly on the way into boost; a steady part-throttle climb in a high gear fills it.", tbl.X[g.from], tbl.X[g.to], g.to-g.from+1)
	}
	if stoppedAir > 0 {
		p.find(Warn, "Engine speed column in doubt", "%d row(s) of %s read an engine speed below 400 rpm on a point of the curve that stands for more than %.0f g/s of air. An engine that is not running draws no air, so that column is not the engine speed in rpm (thousands of rpm, or another channel). Rows below 400 rpm size nothing and count for nothing here; check the column in the log view.", stoppedAir, nameList(sortedKeys(stoppedLogs), 4), stoppedAirflow)
	}
	if missingLTFT > 0 {
		p.find(Warn, "Long-term trim not logged", "%d log(s) have no long-term fuel trim channel. Whatever the ECU has already learned is invisible, so the corrections may understate the error. Log both trims.", missingLTFT)
	}
	if noECT > 0 {
		p.find(Warn, "Coolant temperature not logged", "%d log(s) have no coolant temperature channel. Those samples cannot size airflow corrections; adverse under-load observations can still hold a change.", noECT)
	}
	if usedAir > 0 {
		p.find(Info, "MAF voltage not logged", "%d samples were placed on the curve from the airflow reading because MAF voltage was not logged. That works, but logging the voltage is more direct.", usedAir)
	}
	if limited > 0 {
		p.find(Info, "Per-pass limit reached", "%d cell(s) show an error larger than the %.0f %% per-pass limit. Flash the draft, log again and run another pass rather than raising the limit.", limited, opt.MaxChange)
	}
	if fixed > 0 {
		p.find(Warn, "Curve adjusted to stay monotonic", "%d cell(s) were raised so that airflow still rises with voltage. This usually means noisy or sparse data near those cells; look at them before accepting.", fixed)
	}
	if maxAbsTrim > opt.MaxTrim {
		p.find(Warn, "Fuel trim reached its limit", "Total trim reached %.0f %%. Samples beyond ±%.0f %% were ignored. Trims that large point to a fault (intake leak, fuel delivery, sensor) rather than a calibration error.", maxAbsTrim, opt.MaxTrim)
	}
	if openUsed > 0 {
		p.find(Info, "Wideband data used", "%d power-mode samples were judged from measured versus commanded lambda after aligning each recording to its wideband delay. The long-term trim averaged %+.1f %% while they were taken. This program does not know whether this ECU keeps applying that trim in power mode, so each sample was worked out both ways and the result that reads more air was used. Where the trim is large, the top of the curve can come out a little rich on this pass rather than lean; the next log shows what is left. A cell is not given less airflow than its own power-mode samples support, whatever its closed-loop samples say.", openUsed, openTrim.Mean())
	}
	peakLocation := func(w leanest) string {
		location := fmt.Sprintf(" in %s at controller time %g s", w.log, w.stamp)
		if w.assumed {
			location = fmt.Sprintf(" in %s (controller or aligned engine time assumed)", w.log)
		}
		return location
	}
	if ambiguous > 0 {
		p.find(Warn, "Wideband peak between different ECU operating conditions", "On %d controller reading(s), the surrounding engine samples disagreed about the conditions needed to judge the mixture. The highest was lambda %.2f%s. Its duration and exact operating point are unknown. The possible breakpoints are held against an airflow reduction.", ambiguous, ambiguousPeak.lam, peakLocation(ambiguousPeak))
	}
	if outside > 0 {
		p.find(Warn, outsideTitle, "On %d controller reading(s), the log has no ECU poll to judge the mixture by (%s), and each is lean against a poll nearest it in power mode. The highest was lambda %.2f%s. What the engine did at that moment is not known, and the readings size nothing by themselves. The breakpoints of the polls nearest them are held against an airflow reduction, and those polls size nothing.", outside, outsideWhere, outsidePeak.lam, peakLocation(outsidePeak))
	}
	against := func(w leanest) string {
		location := peakLocation(w)
		position := fmt.Sprintf("at %.2f V", w.at)
		if w.unplaced {
			position = "with the MAF position unresolved"
		} else if w.far != w.at {
			position = fmt.Sprintf("between ECU samples at %.2f and %.2f V", w.at, w.far)
		}
		if w.byMap {
			return fmt.Sprintf("lambda %.2f %s, %.0f %% leaner than %.2f, which is the leanest mixture the ECU can have commanded there (stoichiometric, or the leanest of this tune's power-mode targets for that engine speed and load; the commanded mixture is not in the log)", w.lam, position, w.err, w.tgt) + location
		}
		return fmt.Sprintf("lambda %.2f against %.2f commanded (%.0f %% lean), %s", w.lam, w.tgt, w.err, position) + location
	}
	// A moderate singleton does not establish a sustained excursion. If
	// a reduction the pooled data supported was held at its breakpoint,
	// retain the observed peak in the MAF report as well as the fuel check.
	// Each reading counts once, however many held breakpoints it lies on.
	var isolatedHeld leanest
	isolatedN, isolatedUntimed := 0, 0
	for _, reading := range isolatedModerate {
		held := false
		for _, i := range reading.points {
			held = held || have[i] && raw[i] <= -opt.Deadband && newV[i] >= old[i]
		}
		if !held {
			continue
		}
		isolatedN++
		if reading.w.assumed {
			isolatedUntimed++
		}
		if reading.w.err > isolatedHeld.err {
			isolatedHeld = reading.w
		}
	}
	switch {
	case isolatedN == 1 && isolatedUntimed == 0:
		p.find(Info, "Isolated wideband reading at a held MAF breakpoint", "The controller read %s. Dwell is unknown for this isolated observation. The combined samples at the affected breakpoint supported a decrease, and the under-load evidence kept its airflow from being reduced.", against(isolatedHeld))
	case isolatedN > 0:
		// A run of readings whose time is an assumption is no isolated
		// observation, and its count is part of the evidence (PR 32 review).
		p.find(Info, "Wideband readings of unknown duration at held MAF breakpoints", "On %d controller reading(s) the wideband read more than %g %% leaner than commanded without a measured duration: %d of them on rows whose time is an assumption, the others isolated. How long they lasted is not known. The leanest was %s. The combined samples at the affected breakpoints supported a decrease, and the under-load evidence kept their airflow from being reduced.", isolatedN, leanMin, isolatedUntimed, against(isolatedHeld))
	}
	// leanestOf words the reading that is quoted as the leanest of a kind,
	// and says so when it is one taken as power mode started or ended.
	leanestOf := func(w worstOf) string {
		r, onEdge := quoted(w)
		if onEdge {
			return against(r) + " (read as power mode started or ended, where the wideband shows the mixture of the state next to it as much as that of the engine under load; the lean run holds no reading from inside power mode)"
		}
		return against(r)
	}
	if leanN > 0 {
		sev, what := Warn, "That is more than a sensor curve that is a little off explains. If it repeats, check the fuel supply (pump, filter, pressure regulator, injectors) and the wideband itself."
		// How serious it is goes by the leanest reading of either kind:
		// what is quoted is the better figure, not a reason to warn less.
		if math.Max(leanWorst.inside.err, leanWorst.edge.err) >= veryLeanDanger {
			sev, what = Danger, "If the reading is right, the engine ran dangerously lean under load. Check the fuel supply (pump, filter, pressure regulator, injectors) and the wideband itself before driving at full load again."
		}
		if isolatedSevere > 0 {
			what += fmt.Sprintf(" Dwell is unknown for %d of these controller readings.", isolatedSevere)
		}
		p.find(sev, "Wideband read very lean in power mode", "In power mode the wideband read more than %.0f %% leaner than commanded on %d sample(s). The leanest was %s. Each controller timestamp counts once. If readings at that timestamp disagree, the leanest is reported. Readings that far out are not used to size a correction (that is what \"Ignore trims beyond\" is for), but they are not ignored either: no airflow is taken out at the points of the curve they fall on (%d kept as they are because of this). %s", opt.MaxTrim, leanN, leanestOf(leanWorst), leanHeld, what)
	}
	if briefN > 0 {
		p.find(Warn, "Wideband read very lean for a moment in power mode", "On %d power-mode sample(s) taken while throttle or airflow was changing, the wideband read more than %.0f %% leaner than commanded, without establishing a run of %.1f s. The leanest was %s. A lean reading for a moment while the airflow changes can come from the wideband reading late as well as from the mixture, so it is not counted as a lean condition here. It is not ignored either: no airflow is taken out at the points of the curve these readings fall on. If it shows on every pull, look at the pull in the log viewer.", briefN, opt.MaxTrim, spellMin, against(briefWorst))
	}
	if blindNoTarget > 0 {
		p.find(Warn, "Wideband reading without the commanded mixture", "On %d power-mode sample(s) the logs hold a wideband reading but not the mixture the ECU commanded, so the reading could not be judged: the tune has several power-mode targets and the log does not say which one applied. Those samples size nothing. No airflow is taken out at the points of the curve they fall on (%d kept as they are because of this): less airflow there is a leaner mixture in power mode, and the wideband may have read lean. Log the commanded mixture as well. This program reads it from a column named, for example, \"Lambda target\" or \"Power Mode - Fuel Ratio Target\".", blindNoTarget, blindHeld)
	}
	if blindUnknown > 0 {
		p.find(Warn, "Wideband reading where power mode cannot be told", "On %d sample(s) the logs hold a wideband reading, and this program cannot tell whether the ECU was in power mode: the commanded mixture is not in the log, and engine speed, load and throttle are above one of the tune's two thresholds for power mode but not the other (or one of them is not in the log). Boost at part throttle is the usual case. Those samples size nothing. No airflow is taken out at the points of the curve they fall on: if the ECU was in power mode there, less airflow is a leaner mixture, and the wideband may have read lean. Log the commanded mixture as well. This program reads it from a column named, for example, \"Lambda target\" or \"Power Mode - Fuel Ratio Target\".", blindUnknown)
	}
	if blindNoTrim > 0 {
		p.find(Warn, "Wideband reading without the long-term trim", "On %d power-mode sample(s) with a wideband reading the long-term fuel trim is not in the log, or its field is empty, so the reading could not be worked out with and without that trim. Those samples size nothing, and no airflow is taken out at the points of the curve they fall on. Log the long-term fuel trim as well.", blindNoTrim)
	}
	if slowN > 0 {
		// Where the curve reads low, a lean wideband in power mode is what
		// the correction is made from, and nothing is held back: a note.
		// Where it kept a point from losing airflow that the closed-loop
		// trims wanted out, the person has to know.
		sev, held := Info, "None of them had to be kept from losing airflow because of this."
		if slowHeld > 0 {
			sev, held = Warn, fmt.Sprintf("%d of them were kept as they are because of this, against what the closed-loop fuel trims ask for.", slowHeld)
		}
		duration := fmt.Sprintf("in a series spanning at least %.1f s at the recorded controller sampling rate", spellMin)
		if slowUntimed > 0 {
			duration = fmt.Sprintf("across a run of observations with unknown dwell for %d reading(s)", slowUntimed)
		}
		p.find(sev, "Wideband read lean in power mode for a while", "On %d power-mode sample(s) the wideband read more than %.0f %% leaner than commanded, %s. The leanest was %s. %d observations were associated with rows that could not size a correction. The affected points keep their airflow. %s The fuelling check reports how long the mixture was lean under load.", slowN, leanMin, duration, leanestOf(slowWorst), slowUnsized, held)
	}
	if coldLean > 0 {
		p.find(Info, "Wideband read lean before the engine was warm", "%d of the lean power-mode samples named above were taken with the coolant below %.0f °C. Nothing is sized from a sample of an engine that is not warm, because the ECU enriches the mixture then. A lean wideband in power mode counts there as it does anywhere else: the points of the curve those samples fall on lose no airflow. If the log starts with a cold start, bear in mind that a wideband controller does not measure the mixture while its sensor heats up, and what it puts out then can look like a lean reading.", coldLean, minECT)
	}
	side.report(p, true)
	if noReading > 0 {
		p.find(Warn, "Power-mode samples without a wideband reading", "%d power-mode sample(s) of logs that hold a wideband column have no wideband reading within %.1f s of their moment. Nothing is known about the mixture there, so they were left out like the power-mode samples of a log without a wideband. Missing measurements cannot clear a reduction on those points.", noReading, logdata.Bridge)
	}
	if ignoredWideband > 0 {
		p.find(Warn, "Wideband data ignored", "The logs hold a wideband reading on %d sample(s) in power mode (or where power mode cannot be ruled out), and \"Use wideband data in power mode\" is switched off. The curve was judged from the closed-loop fuel trims alone. Under-load protection checks still apply when these readings are excluded from sizing.", ignoredWideband)
	}
	if len(clashes) > 0 {
		c := clashes[0]
		for _, x := range clashes {
			if x.power-x.closed > c.power-c.closed {
				c = x
			}
		}
		p.find(Warn, "Closed-loop and power-mode data disagree", "At %d point(s) of the curve the fuel trims in closed loop ask for less airflow than the wideband supports in power mode. The widest gap is at %.2f V: closed loop %+.1f %%, power mode %+.1f %%. A sensor curve cannot be right and wrong at the same voltage, so something else differs between the two conditions: the fuel compensation by load, the injector data, or how this ECU applies its long-term trim in power mode. Those cells were not given less airflow than their power-mode data supports, because that would lean the mixture where nothing corrects it.", len(clashes), tbl.X[c.at], c.closed, c.power)
	}
	if jumps > 0 {
		p.find(Warn, "Neighbouring cells disagree", "At %.2f V the data shows %+.1f %% and at %.2f V, the next point of the curve, %+.1f %% (%d such pair(s) in all). A sensor curve does not jump like that from one point to the next, so at least one of the two is probably not a calibration error: too little data, a transient, or a leak that shows at one airflow only. Each cell follows its own data here; smoothing moves a cell by no more than %.0f %%. Look at both cells before accepting.", tbl.X[worstAt], raw[worstAt], tbl.X[worstAt+1], raw[worstAt+1], jumps, smoothReach)
	}
	patterns(p, tbl.X, raw, have, bias, old)
	switch {
	case changed == 0 && len(clashes)+leanHeld+slowHeld > 0 && beyond == 0:
		p.Summary = fmt.Sprintf("No change suggested. On %d cell(s) the closed-loop fuel trims ask for less airflow than the power-mode data supports; those cells were left alone.", len(clashes)+leanHeld+blindHeld+slowHeld)
	case changed == 0 && blindHeld > 0 && beyond == 0:
		p.Summary = fmt.Sprintf("No change suggested. On %d cell(s) the closed-loop fuel trims ask for less airflow where a wideband reading in power mode could not be judged; those cells were left alone.", blindHeld)
	case changed == 0 && beyond > 0:
		p.Summary = fmt.Sprintf("The fuel trims are beyond the deadband on %d cell(s), but no stored value changes with these settings (share applied, limit per pass).", beyond)
	case changed == 0 && p.Samples.Used > 0:
		p.Summary = "The logged fuel trims are within the deadband everywhere there is enough data; no change suggested."
	case changed > 0:
		p.Summary = fmt.Sprintf("%d cell(s) of the MAF curve would change by %+.1f %% to %+.1f %% of airflow.", changed, lo, hi)
	default:
		p.Summary = "Not enough usable data to suggest anything."
	}
	if leanN > 0 {
		r, _ := quoted(leanWorst)
		p.Summary += fmt.Sprintf(" The wideband read up to %.0f %% lean in power mode: read that warning first.", r.err)
	}
	if blindHeld > 0 && changed > 0 {
		p.Summary += fmt.Sprintf(" %d cell(s) keep their airflow because a wideband reading in power mode could not be judged.", blindHeld)
	}
	return p, nil
}

// veryLeanDanger is how far lean of the commanded mixture, in percent, a
// power-mode wideband reading has to be for the warning about it to be a
// serious one. With 0.80 commanded that is lambda 0.92.
const veryLeanDanger = 15.0

// trimsFrom5000 is what a closed-loop sample that the owner's rule leaves
// out (wideOnlyRPM) is counted under.
const trimsFrom5000 = "closed loop at 5000 rpm or more, or without engine speed (only a wideband counts there)"

// smoothReach is how far, in percentage points, smoothing may move a cell
// away from what its own data shows.
const smoothReach = 1.0

// neighbourJump is the difference, in percentage points, between the data of
// two neighbouring cells of the MAF curve that is reported.
const neighbourJump = 5.0

func count(b []bool) int {
	n := 0
	for _, x := range b {
		if x {
			n++
		}
	}
	return n
}

// patterns adds notes about error shapes that usually have a mechanical
// cause. They are hints for the person, not conclusions.
func patterns(p *Proposal, volts, err []float64, have []bool, bias float64, stored []float64) {
	var lowS, lowN, highS, highN, allS, allN float64
	mn, mx := math.Inf(1), math.Inf(-1)
	for i := range err {
		if !have[i] {
			continue
		}
		flow := stored[i] - bias
		allS += err[i]
		allN++
		mn, mx = math.Min(mn, err[i]), math.Max(mx, err[i])
		if flow < 12 {
			lowS += err[i]
			lowN++
		} else if flow > 30 {
			highS += err[i]
			highN++
		}
	}
	if allN < 4 {
		return
	}
	mean := allS / allN
	if math.Abs(mean) >= 5 && mx-mn <= 4 {
		p.find(Info, "Uniform error across the curve", "The error is about %+.0f %% at every airflow that was logged. A sensor curve rarely drifts evenly; an even offset is also what fuel pressure, injector flow or fuel quality differences look like. Worth ruling those out before reshaping the curve.", mean)
	}
	if lowN >= 2 && highN >= 2 {
		l, h := lowS/lowN, highS/highN
		if l-h >= 6 && l >= 6 {
			p.find(Info, "Error concentrated at low airflow", "Trims average %+.0f %% at idle and light load but %+.0f %% at higher airflow. Extra fuel needed only at low airflow is also the signature of unmetered air (an intake or vacuum leak). Check for leaks before accepting large low-airflow corrections.", l, h)
		}
	}
}
