package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// FuelOptions controls the fuelling check.
type FuelOptions struct {
	WidebandDelay float64 `json:"widebandDelay"` // s the wideband reads late
	MinWeight     float64 `json:"minWeight"`     // samples needed on a cell before it is judged
	Correct       bool    `json:"correct"`       // suggest changes to the fuel load compensation from wideband data
	AllowLeaner   bool    `json:"allowLeaner"`   // let a suggestion remove fuel (off: suggestions only add fuel)
	Deadband      float64 `json:"deadband"`      // % error below which a cell is left alone
	MaxChange     float64 `json:"maxChange"`     // % largest change to a cell in one pass
	Gain          float64 `json:"gain"`          // share of the measured error applied
	HighLoad      float64 `json:"highLoad"`      // g/rev above which the lean-under-load check applies
	RichVolts     float64 `json:"richVolts"`     // V the narrowband sensor should exceed in power mode
	DutyWarn      float64 `json:"dutyWarn"`      // % injector duty that is reported
}

// DefaultFuelOptions only reports; it suggests nothing unless asked.
func DefaultFuelOptions() FuelOptions {
	return FuelOptions{WidebandDelay: 0.15, MinWeight: 5, Deadband: 2, MaxChange: 4, Gain: 0.8, HighLoad: 1.2, RichVolts: 0.65, DutyWarn: 85}
}

// Fuel checks fuelling across engine speed and load and reports conditions
// that matter for engine safety: a lean mixture under load, injectors or the
// MAF sensor at their limit, trims that have run away.
//
// With the stock narrowband sensor the open-loop mixture cannot be measured,
// only checked for the sensor reading rich. With a wideband channel in the
// log, measured lambda is compared with the commanded target cell by cell,
// and (only when asked) a correction to the fuel load compensation map is
// suggested.
func Fuel(cal *model.Cal, logs []*logdata.Log, opt FuelOptions) (*Proposal, error) {
	return fuel(cal, logs, opt, nil)
}

// fuel is Fuel with a listener. seen, when given, is told of every sample
// that counts here as a lean mixture under load: a wideband reading that
// counts towards "Leaner than commanded under load" or its counterpart
// without the commanded mixture, one that is too lean to size anything
// from (unless it is the reading of a moment as power mode starts or
// ends), and the front oxygen sensor not reading rich in power mode. The
// other analyses hold their changes by these rows: see against.go.
func fuel(cal *model.Cal, logs []*logdata.Log, opt FuelOptions, seen func(mark)) (*Proposal, error) {
	lim := opt.limit()
	p := &Proposal{Module: "fuel", Title: "Fuelling check", Options: opt}
	lim.report(p)
	if err := cal.Need(model.FuelBase); err != nil {
		return nil, err
	}
	fb := cal.Table(model.FuelBase)
	if fb.X == nil || fb.Y == nil {
		return nil, fmt.Errorf("the fuel map axes are not usable")
	}
	rows, cols := len(fb.Y), len(fb.X)
	closed := make([][]grid.Accumulator, rows)
	open := make([][]grid.Accumulator, rows)
	// open holds the power-mode error as measured: wideband lambda against
	// the commanded lambda, with whatever trims the ECU applied at the time.
	// openAdj is the same with the long-term trim of the moment taken out:
	// what the wideband would have shown had the ECU applied no learned
	// correction. Whether this ECU applies that trim in power mode is not
	// known here, so openAdj never starts a suggestion. It is a second
	// opinion that has to agree before fuel is taken out.
	openAdj := make([][]grid.Accumulator, rows)
	secs := make([][]float64, rows)
	for r := 0; r < rows; r++ {
		closed[r] = make([]grid.Accumulator, cols)
		open[r] = make([]grid.Accumulator, cols)
		openAdj[r] = make([]grid.Accumulator, cols)
		secs[r] = make([]float64, cols)
	}
	var noTarget float64
	var peTrim grid.Accumulator
	var usedLogs, wbLogs, nbLogs, o2AsWideband, o2Unclassified int
	var leanSecs, leanWorstV, leanRPM, leanLoad float64
	leanWorstV = math.Inf(1)
	var leanLog string
	var leanTime float64
	// The narrow-band sensor reading lean under load where the wideband
	// reads on target or rich: the two disagree.
	var oddSecs, oddWorstV, oddRPM, oddLoad, oddLam float64
	oddWorstV = math.Inf(1)
	var dutyMax, dutyRPM, dutySecs float64
	var mafVMax, mafMaxSecs, capSecs, capRPM float64
	var trim grid.Accumulator
	var ectMax, rpmMax float64
	// lean is a wideband reading under load that was leaner than what it is
	// compared with: how far, where, the reading and what it was compared
	// with. byLimit says that this was not the commanded mixture, which the
	// log does not hold, but the leanest mixture the ECU can have commanded.
	type lean struct {
		err, rpm, load, lam, tgt float64
		byLimit                  bool
	}
	worse := func(worst *lean, w lean) {
		if w.err > worst.err {
			*worst = w
		}
	}
	// worstOf holds the leanest reading of a kind twice: among the samples
	// inside power mode, and among those taken as power mode started or
	// ended (see peEdge). As the throttle closes, the fuel cut that follows
	// shows on the last samples of power mode, because the wideband reads
	// late. Such a reading counts as part of a lean run that lasted, but it
	// is not how lean the engine ran: the reading quoted as the leanest
	// comes from the samples inside power mode while there are any.
	type worstOf struct{ inside, edge lean }
	note := func(w *worstOf, r lean, onEdge bool) {
		if onEdge {
			worse(&w.edge, r)
		} else {
			worse(&w.inside, r)
		}
	}
	quoted := func(w worstOf) (r lean, onEdge bool) {
		if w.inside.err > 0 {
			return w.inside, false
		}
		return w.edge, true
	}
	// Time under load with the wideband leaner than commanded by more than
	// leanMin, and leaner than the leanest mixture the ECU can have
	// commanded where the log does not hold the commanded one.
	var wbLean, limLean float64
	// Lean samples whose time is an assumption (see untimed below): they
	// are counted, not timed.
	var wbLeanN, limLeanN int
	var wbWorst, limWorst worstOf
	// Power-mode samples in which the wideband read leaner than can be used
	// for a suggestion: how much of them fell on each cell, for how long,
	// and the leanest of them; and the ones that lasted a moment only,
	// while throttle or airflow was changing.
	veryLean := make([][]float64, rows)
	// Cells on which a wideband reading in power mode could not be judged,
	// cells with a power-mode reading whose long-term trim is not known,
	// and cells on which the wideband read lean for a while on samples
	// that size nothing. None of them is a cell to take fuel out of.
	blind := make([][]float64, rows)
	noTrim := make([][]float64, rows)
	slow := make([][]float64, rows)
	for r := 0; r < rows; r++ {
		veryLean[r] = make([]float64, cols)
		blind[r] = make([]float64, cols)
		noTrim[r] = make([]float64, cols)
		slow[r] = make([]float64, cols)
	}
	var vlSecs, vlBrief float64
	var vlN int // very lean samples whose time is an assumption
	var vlWorst worstOf
	var vlBriefWorst lean
	var unknownWB float64 // s with a wideband reading where power mode cannot be told
	var noReading float64 // s of power mode in logs with a wideband column, without a reading near
	mafLimit, hasLimit := cal.Scalar(model.MAFLimit)

	tuneSHA := WidebandTuneFingerprint(cal)
	holds := make([][]mixtureHold, rows)
	for r := range holds {
		holds[r] = make([]mixtureHold, cols)
	}
	var side sideRows
	for logN, full := range logs {
		full = full.QualifiedWideband(tuneSHA)
		delay := mixtureDelay(full, opt.WidebandDelay)
		// Rows that hold no engine channel are set aside; the wideband is
		// read from the whole log by time further down.
		l, rows := side.engine(p, full)
		rpm, load, tps := l.Get(logdata.RPM), l.Get(logdata.Load), l.Get(logdata.TPS)
		if rpm == nil || load == nil {
			p.find(Warn, "Log skipped for fuel sizing", "%s lacks engine speed or load. Its protection evidence is checked across possible cells.", l.Name)
		} else {
			usedLogs++
		}
		stft, ltft := l.Get(logdata.STFT), l.Get(logdata.LTFT)
		lamT, o2 := l.Get(logdata.LambdaTarget), l.Get(logdata.O2Front)
		duty, volts, air := l.Get(logdata.InjDuty), l.Get(logdata.MAFVolts), l.Get(logdata.MAF)
		ect := l.Get(logdata.ECT)
		// The wideband reading, moved back by its delay. lamM is the value
		// read off the line between the two readings around a sample's
		// moment, which is what a suggestion is sized from. lamLo and lamHi
		// are the richest and the leanest of the readings around the moment
		// as they were logged: those two, with the readings of rows that
		// share the time of one of them (logdata.Log.ShiftedRange). Whether
		// the wideband read lean is judged by the leanest, so that a reading
		// is never halved by the one next to it.
		hasWB := l.Has(logdata.Lambda)
		var lamM, lamLo, lamHi, qualified []float64
		var wbAssumed []bool
		if hasWB {
			var timeAssumed []bool
			lamM, lamLo, lamHi, qualified, timeAssumed = full.WidebandAligned(delay)
			lamM, qualified = logdata.Pick(lamM, rows), logdata.Pick(qualified, rows)
			lamLo, lamHi = logdata.Pick(lamLo, rows), logdata.Pick(lamHi, rows)
			wbAssumed = pickFlags(timeAssumed, rows)
			wbLogs++
		}
		// The front oxygen sensor is checked for reading rich under load
		// wherever the wideband gives nothing to go by. Not where the tune
		// reads that input as a wideband signal: the voltage is then no
		// narrow-band voltage.
		nb := stockFrontVoltage(cal, l) != nil
		switch {
		case nb:
			nbLogs++
		case o2 != nil && cal.Flag(model.WidebandOn):
			o2AsWideband++
		case o2 != nil:
			o2Unclassified++
		}
		pr := prepare(l, 15, 0.25)
		var act []bool
		if stft != nil {
			act = active(l, stft, 1.0, 0.2)
		}
		// mode says whether the ECU was in power mode (open loop) on a
		// sample, and whether the log shows that.
		mode := func(i int) (inPE, known bool) {
			if lamT != nil && logdata.ValidLambda(lamT[i]) {
				return lamT[i] < 0.995, true
			}
			if tps != nil && !nan(at(rpm, i), at(load, i)) {
				switch cal.PE(rpm[i], load[i], tps[i]) {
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
		// Runs of samples in which the wideband read lean under load, and
		// in which it read leaner than can be used.
		var lean4, lean30 spell
		leanRun, oddRun := 0.0, 0.0
		peRun, wasPE := 0.0, false // how long the engine has been in power mode under load
		protect := newProtectionSignals(cal, l)
		front := stockFrontVoltage(cal, l)
		opportunities := mixtureOpportunity(full, rows, delay)
		// Identical missing-coordinate spans can occur on every row of an
		// incomplete recording. Apply each restriction to that span once.
		spans := make(map[[4]int]mixtureHold)
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			inPE, known := mode(i)
			if r, ld := at(rpm, i), at(load, i); !(r < 400) {
				h := mixtureSafety(protect, i, ld, at(qualified, i), inPE, known, edge[i], opportunities[i], front, math.Max(opt.RichVolts, DefaultFuelOptions().RichVolts))
				if h.reason() != "" {
					r0, r1 := contributingRange(fb.Y, r)
					c0, c1 := contributingRange(fb.X, ld)
					span := [4]int{r0, r1, c0, c1}
					prev := spans[span]
					next := prev
					next.add(h)
					if next != prev {
						spans[span] = next
						for r := r0; r <= r1; r++ {
							for c := c0; c <= c1; c++ {
								holds[r][c].add(h)
							}
						}
					}
				}
			}
			if l.Gap[i] {
				leanRun, oddRun = 0, 0
				peRun, wasPE = 0, false
				lean4.end()
				lean30.end()
			}
			if nan(at(rpm, i), at(load, i)) {
				// A row that says nothing: what is being followed from row
				// to row goes on past it.
				p.Samples.reject("engine not running or no reading")
				continue
			}
			if rpm[i] < 400 {
				leanRun, oddRun = 0, 0
				peRun, wasPE = 0, false
				lean4.end()
				lean30.end()
				p.Samples.reject("engine not running or no reading")
				continue
			}
			dt := pr.dt[i]
			// tell passes a sample that counts as lean on to the listener:
			// by is how far lean the wideband read, in percent, or the
			// voltage of the front sensor.
			tell := func(by float64, front bool) {
				if seen != nil {
					seen(mark{sign: sLean, log: full.Name, logN: logN, time: l.Time[i], dt: dt, rpm: rpm[i], load: load[i], tps: at(tps, i), volts: at(volts, i), air: at(air, i), by: by, front: front})
				}
			}
			rpmMax = math.Max(rpmMax, rpm[i])
			if v := at(ect, i); !nan(v) {
				ectMax = math.Max(ectMax, v)
			}
			if v := at(duty, i); !nan(v) {
				if v > dutyMax {
					dutyMax, dutyRPM = v, rpm[i]
				}
				if v >= opt.DutyWarn {
					dutySecs += dt
				}
			}
			if v := at(volts, i); !nan(v) {
				mafVMax = math.Max(mafVMax, v)
			}
			if a := at(air, i); !nan(a) && hasLimit && mafLimit > 0 && a >= mafLimit-0.5 {
				mafMaxSecs += dt
			}
			if lim := cal.LoadCap(rpm[i]); !nan(lim) && load[i] >= lim-0.005 {
				capSecs += dt
				capRPM += rpm[i] * dt
			}
			// Classify load separately from the logged open/closed-loop command.
			highLoad := load[i] >= opt.HighLoad
			// A sample is taken at its word on its own when the engine ran
			// steadily and power mode neither just started nor is about to
			// end. Any other sample sizes nothing, and a lean reading on it
			// counts only as part of a run of spellMin seconds or more: see
			// peEdge and spellMin. A row whose time is an assumption sizes
			// nothing (below), but what it shows is taken at its word as on
			// a row of steady running: whether the engine ran steadily
			// before it is not known, and a lean reading is not set aside
			// on a guess.
			steady := pr.quiet[i] >= 0.3 || pr.assumed(i)
			// untimed: the wideband reading of this sample rests on a time
			// that is an assumption, the row's own or that of a row the
			// reading was moved from by the wideband's delay
			// (logdata.Log.WidebandTimeAssumed). It sizes nothing. A lean
			// one is taken at its word as on a row of steady running, and
			// counted, not timed: how long it lasted is not known (Codex's
			// issue 24).
			untimed := pr.assumed(i) || (wbAssumed != nil && wbAssumed[i])
			steadyWB := steady || untimed
			onEdge := edge[i]
			if known && inPE && highLoad {
				if wasPE && i > 0 {
					peRun += pr.dt[i-1]
				}
				wasPE = true
			} else {
				peRun, wasPE = 0, false
			}
			// What the wideband says about this sample. The reading is
			// compared with the mixture the ECU commanded at that moment.
			// Where the log does not hold it, the leanest mixture the ECU
			// can have commanded there says at least whether the reading
			// was lean whichever applied.
			//
			// A reading of 0 or below is no reading of the mixture. A
			// moment whose readings are all such has none; one that also
			// has a reading above 0 is judged by its leanest reading, as
			// any other (Codex's review of 22:05 UTC on issue 27: lambda
			// 1.20 logged with 0.00 at the same time was not seen). Such a
			// moment sizes nothing (below).
			near := hasWB && !nan(lamHi[i]) && lamHi[i] > 0
			tgt := at(lamT, i)
			haveTgt := logdata.ValidLambda(tgt)
			ref, byLimit := tgt, false
			if !haveTgt {
				ref = math.NaN()
				if v, ok := cal.LeanestCommanded(rpm[i], load[i]); ok {
					ref, byLimit = v, true
				}
			}
			m := math.NaN() // % leaner than that, by the leaner of the readings around the moment
			if near && (inPE || !known) {
				m = (lamHi[i]/ref - 1) * 100
			}
			cells, _, _, cerr := grid.Weights2(fb.Y, fb.X, rpm[i], load[i])
			mark := func(what [][]float64) {
				if cerr != nil {
					return
				}
				for _, c := range cells {
					what[c.Row][c.Col] += c.Weight
				}
			}
			// A run of lean samples ends at a sample that shows otherwise:
			// one that is known not to be power mode, or one whose reading
			// was judged and is not lean (or not under load). A sample that
			// says nothing does not end it.
			if known && !inPE {
				lean4.end()
				lean30.end()
			}
			if !nan(m) && !(highLoad && exceedsPercent(m, leanMin)) {
				lean4.end()
			}
			if !nan(m) && known && m <= fuelMaxErr {
				lean30.end()
			}
			if !nan(m) && highLoad && exceedsPercent(m, leanMin) {
				w := lean{m, rpm[i], load[i], lamHi[i], ref, byLimit}
				lean4.add(i, l.Time[i], dt, func(long bool) {
					if long || steadyWB && !onEdge {
						switch {
						case w.byLimit && untimed:
							limLeanN++
						case w.byLimit:
							limLean += dt
						case untimed:
							wbLeanN++
						default:
							wbLean += dt
						}
						if w.byLimit {
							note(&limWorst, w, onEdge)
						} else {
							note(&wbWorst, w, onEdge)
						}
						tell(w.err, false)
					}
					// Lean for a while: the cells in question are not ones
					// to take fuel out of, whatever their other samples
					// average.
					if long {
						mark(slow)
					}
				})
			}
			if !nan(m) && known && inPE && m > fuelMaxErr {
				// Too far lean to size a correction from, and too lean to
				// ignore: it speaks against taking fuel out of the cells it
				// lies on, and it is reported. Whether it counts is settled
				// when the run of such samples ends.
				w := lean{m, rpm[i], load[i], lamHi[i], ref, byLimit}
				lean30.add(i, l.Time[i], dt, func(long bool) {
					switch {
					case long || steadyWB && !onEdge:
						mark(veryLean)
						if untimed {
							vlN++
						} else {
							vlSecs += dt
						}
						note(&vlWorst, w, onEdge)
						tell(w.err, false)
					case onEdge:
						// The reading of a moment as power mode starts or
						// ends: the mixture of the state next to it.
					default:
						mark(veryLean)
						vlBrief += dt
						worse(&vlBriefWorst, w)
						tell(w.err, false)
					}
				})
			}
			// Narrowband: in power mode under load the sensor must read
			// rich. Looked at once the engine has run steadily for a
			// moment, or has been in power mode under load for half a
			// second, so that a pull which is a transient from end to end
			// is still checked. Where the wideband read on target or rich
			// against the commanded mixture at the same moment, the two
			// sensors disagree, which is a finding of its own.
			if nb && !nan(o2[i]) && known && inPE && highLoad && (steady || peRun >= 0.5) && o2[i] < opt.RichVolts {
				if !nan(m) && !byLimit && !exceedsPercent(m, leanMin) {
					leanRun = 0
					oddRun += dt
					if oddRun >= 0.3 {
						oddSecs += dt
						if o2[i] < oddWorstV {
							oddWorstV, oddRPM, oddLoad, oddLam = o2[i], rpm[i], load[i], lamHi[i]
						}
						// One of the two sensors is wrong, and it may be
						// the wideband.
						tell(o2[i], true)
					}
				} else {
					oddRun = 0
					leanRun += dt
					if leanRun >= 0.3 {
						leanSecs += dt
						if o2[i] < leanWorstV {
							leanWorstV, leanRPM, leanLoad, leanLog, leanTime = o2[i], rpm[i], load[i], l.Name, l.Time[i]
						}
						tell(o2[i], true)
					}
				}
			} else {
				leanRun, oddRun = 0, 0
			}
			if !known {
				if near {
					// The sample may be one of power mode, and a wideband
					// reading on it cannot be judged.
					unknownWB += dt
					mark(blind)
				}
				p.Samples.reject("cannot tell closed loop from power mode")
				continue
			}
			if cerr != nil {
				p.Samples.reject("outside the fuel map")
				continue
			}
			lt, haveLT := 0.0, false
			if ltft != nil && !nan(ltft[i]) {
				lt, haveLT = ltft[i], true
			}
			var e, adj float64
			var dst [][]grid.Accumulator
			switch {
			case inPE && near:
				if m > fuelMaxErr {
					p.Samples.reject("power mode, leaner than can be used")
					continue
				}
				if !haveTgt {
					// A measured mixture without the commanded one cannot
					// be judged: the tune holds several power-mode targets
					// and the log does not say which one applied.
					noTarget += dt
					mark(blind)
					p.Samples.reject("power mode with a wideband reading but no commanded mixture in the log")
					continue
				}
				if untimed {
					p.Samples.reject(timeAssumed)
					continue
				}
				if !steady {
					p.Samples.reject("transient")
					continue
				}
				if onEdge {
					p.Samples.reject("power mode just entered or about to end")
					continue
				}
				if lamLo[i] <= 0 {
					p.Samples.reject("implausible reading")
					continue
				}
				if nan(lamM[i]) {
					p.Samples.reject("power mode, no second wideband reading close by")
					continue
				}
				// The evidence is what was measured against what was
				// commanded, with whatever trims the ECU applied at the
				// time. That is what the engine ran on.
				e = (lamM[i]/tgt - 1) * 100
				adj = ((lamM[i]/tgt)*(1+lt/100) - 1) * 100
				dst = open
				if !haveLT {
					// The second opinion below cannot be formed.
					mark(noTrim)
				}
			case inPE:
				if hasWB {
					noReading += dt
				}
				p.Samples.reject("power mode (open loop), no wideband")
				continue
			case stft != nil && !nan(stft[i]) && act != nil && act[i] && pr.assumed(i):
				p.Samples.reject(timeAssumed)
				continue
			case stft != nil && !nan(stft[i]) && act != nil && act[i] && pr.quiet[i] >= 0.5:
				e = ((1+stft[i]/100)*(1+lt/100) - 1) * 100
				dst = closed
				trim.Add(e, dt)
			default:
				p.Samples.reject("closed loop not settled")
				continue
			}
			if math.Abs(e) > fuelMaxErr {
				p.Samples.reject("implausible reading")
				continue
			}
			p.Samples.Used++
			for _, c := range cells {
				dst[c.Row][c.Col].Add(e, c.Weight)
				if inPE {
					openAdj[c.Row][c.Col].Add(adj, c.Weight)
				}
				secs[c.Row][c.Col] += dt * c.Weight
			}
			if inPE {
				peTrim.Add(lt, dt)
			}
		}
		lean4.end()
		lean30.end()
	}
	if usedLogs == 0 {
		return nil, fmt.Errorf("none of the logs has engine speed and load")
	}

	mc := &MapChange{MapID: model.FuelBase, Quantity: "fuelling error, % (positive = more fuel was needed)", Evidence: make([][]Evidence, rows)}
	lo, hi := cal.Defs.Map(model.FuelBase).Bounds()
	richer, leaner, skippedLean, heldByTrim, heldByLean, wanted := 0, 0, 0, 0, 0, 0
	heldBlind, heldNoTrim, heldSlow := 0, 0, 0 // cells that keep their fuel because the wideband data on them is incomplete
	heldByHold := 0                            // cells that read rich enough to lose fuel and keep it because of a hold
	for r := 0; r < rows; r++ {
		mc.Evidence[r] = make([]Evidence, cols)
		for c := 0; c < cols; c++ {
			a, b := closed[r][c], open[r][c]
			w := a.W + b.W
			ev := Evidence{Weight: w, Seconds: secs[r][c], Hold: holds[r][c].reason()}
			if w > 0 {
				ev.Mean = (a.WX + b.WX) / w
				ev.Min, ev.Max = math.Inf(1), math.Inf(-1)
				var s2 float64
				for _, x := range []grid.Accumulator{a, b} {
					if x.W > 0 {
						ev.Min, ev.Max = math.Min(ev.Min, x.Min), math.Max(ev.Max, x.Max)
						d := x.Mean() - ev.Mean
						s2 += x.W * (x.Std()*x.Std() + d*d)
					}
				}
				ev.Std = math.Sqrt(s2 / w)
			}
			mc.Evidence[r][c] = ev
			// Suggestions come from wideband data in power mode only. A
			// hold on the cell (wideband_source.go) keeps fuel from coming
			// out of it, further down. It does not keep fuel from going in:
			// what a qualified wideband shows to be missing is added
			// whatever else the logs lack on the cell.
			if !opt.Correct || b.W < opt.MinWeight {
				continue
			}
			e := b.Mean()
			if math.Abs(e) < opt.Deadband {
				continue
			}
			reason := fmt.Sprintf("measured lambda was %+.1f %% away from the target over %.0f samples", e, b.W)
			// The wideband decides whether a cell changes and in which
			// direction. How much is a second question: this program does
			// not know whether this ECU applies the long-term trim in
			// power mode, nor whether that trim will still be there after
			// the MAF curve has been corrected. So the size is taken from
			// whichever of the two figures leaves more fuel in: the larger
			// one where fuel is added, the smaller one where it comes out.
			adj := openAdj[r][c].Mean()
			if e < 0 {
				if !opt.AllowLeaner {
					skippedLean++
					continue
				}
				// A cell on which the wideband also read far leaner than
				// commanded is not one to take fuel out of, whatever the
				// rest of its samples average.
				if veryLean[r][c] > 0 {
					heldByLean++
					continue
				}
				// Nor is one on which a wideband reading could not be
				// judged, or on which the wideband read lean for a while
				// on samples that size nothing: the wideband may have read
				// lean there. And where the long-term trim of a sample is
				// not known, the second opinion below cannot be formed.
				if blind[r][c] > 0 {
					heldBlind++
					continue
				}
				if slow[r][c] > 0 {
					heldSlow++
					continue
				}
				if noTrim[r][c] > 0 {
					heldNoTrim++
					continue
				}
				// Where a trim that adds fuel is what keeps the cell rich,
				// taking fuel out would leave it lean the day that trim is
				// gone.
				if adj > -opt.Deadband {
					heldByTrim++
					continue
				}
				if holds[r][c].reason() != "" {
					heldByHold++
					continue
				}
				if adj > e {
					reason += fmt.Sprintf("; with the long-term trim of that time taken out it is %+.1f %%, and the smaller figure is used", adj)
					e = adj
				}
			} else if adj > e {
				reason += fmt.Sprintf("; with the long-term trim of that time taken out it is %+.1f %%, and the larger figure is used", adj)
				e = adj
			}
			wanted++
			d := e * opt.Gain
			if math.Abs(d) > opt.MaxChange {
				d = math.Copysign(opt.MaxChange, d)
				reason += fmt.Sprintf("; limited to %.0f %% per pass", opt.MaxChange)
			}
			old := fb.Z[r][c]
			nv := storable(cal.Defs.Map(model.FuelBase), grid.Clamp(old*(1+d/100), lo, hi))
			if nv == old {
				continue
			}
			if nv > old {
				richer++
			} else {
				leaner++
			}
			mc.Cells = append(mc.Cells, CellChange{Row: r, Col: c, Old: old, New: nv, Reason: reason})
		}
	}
	p.Maps = []*MapChange{mc}
	if n, _ := mirror(p, cal, mc, nil); n > 0 {
		p.find(Info, "Variant map differs", "%d of the changed cells hold a different value in the traction-control fuel map, so they were not repeated there.", n)
	}

	// Findings.
	if leanSecs > 0 {
		p.find(Danger, "Front oxygen sensor not rich under load", "For %.1f s in power mode above %.1f g/rev the front sensor read below %.2f V (lowest %.2f V at %.0f rpm, %.2f g/rev; %s, %.1f s). A narrowband sensor should sit rich the whole time the engine is on boost. Stop and find out why before driving it hard: fuel delivery, a MAF reading low, or a sensor fault.", leanSecs, opt.HighLoad, opt.RichVolts, leanWorstV, leanRPM, leanLoad, leanLog, leanTime)
	}
	against := func(w lean) string {
		if w.byLimit {
			return fmt.Sprintf("lambda %.2f at %.0f rpm, %.2f g/rev, %.0f %% leaner than %.2f, which is the leanest mixture the ECU can have commanded there (stoichiometric, or the leanest of this tune's power-mode targets for that engine speed and load; the commanded mixture is not in the log)", w.lam, w.rpm, w.load, w.err, w.tgt)
		}
		return fmt.Sprintf("lambda %.2f against %.2f commanded (%.0f %% lean) at %.0f rpm, %.2f g/rev", w.lam, w.tgt, w.err, w.rpm, w.load)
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
	if oddSecs > 0 {
		p.find(Warn, "The two oxygen sensors disagree under load", "For %.1f s in power mode above %.1f g/rev the front sensor read below %.2f V (lowest %.2f V at %.0f rpm, %.2f g/rev), which is lean, while the wideband read on target or rich against the commanded mixture (lambda %.2f at that moment). One of the two is wrong. A wideband with the wrong calibration or scaling reads rich while the engine runs lean, so do not take the wideband's word for it: check both sensors before driving the car hard.", oddSecs, opt.HighLoad, opt.RichVolts, oddWorstV, oddRPM, oddLoad, oddLam)
	}
	if vlSecs > 0 || vlN > 0 {
		held := ""
		if heldByLean > 0 {
			held = fmt.Sprintf(" %d cell(s) that otherwise read rich keep their fuel because of this.", heldByLean)
		}
		p.find(Danger, "Wideband read very lean in power mode", "%s the wideband read more than %.0f %% leaner than commanded.%s The leanest was %s. A sample is judged by the leanest of the wideband readings around its moment, so that one lean reading is not evened out by the one next to it. Readings that far out are not used to size a suggestion, and no fuel is taken out of the cells they fall on.%s If the reading is right, the engine ran dangerously lean. Check the fuel supply (pump, filter, pressure regulator, injectors) and the wideband itself before driving at full load again.", leanFor("in power mode", vlSecs, vlN), fuelMaxErr, leanUntimed(vlN), leanestOf(vlWorst), held)
	}
	if vlBrief > 0 {
		p.find(Warn, "Wideband read very lean for a moment in power mode", "For %.1f s in all, each time for less than %.1f s and while throttle or airflow was changing, the wideband read more than %.0f %% leaner than commanded in power mode. The leanest was %s. A lean reading for a moment while the airflow changes can come from the wideband reading late as well as from the mixture, so it is not counted as a lean condition here. No fuel is taken out of the cells these readings fall on. If it shows on every pull, look at the pull in the log viewer.", vlBrief, spellMin, fuelMaxErr, against(vlBriefWorst))
	}
	if wbLean >= 0.3 || wbLeanN > 0 {
		p.find(Danger, "Leaner than commanded under load", "%s the wideband read more than %.0f %% leaner than the commanded target.%s The leanest was %s. Samples taken in steady running count one by one; samples taken while throttle or airflow was changing, or as power mode started or ended, count where the lean readings lasted %.1f s or more.", leanFor("under load", wbLean, wbLeanN), leanMin, leanUntimed(wbLeanN), leanestOf(wbWorst), spellMin)
	}
	if limLean >= 0.3 || limLeanN > 0 {
		p.find(Danger, "Lean under load, commanded mixture not logged", "%s the wideband read more than %.0f %% leaner than the leanest mixture the ECU can have commanded there.%s The leanest was %s. Whichever target applied, the mixture was leaner than it. Stop and find out why before driving the car hard: fuel delivery, a MAF reading low, or the wideband itself. Log the commanded mixture as well, so that the reading can be compared with it.", leanFor(fmt.Sprintf("above %.1f g/rev", opt.HighLoad), limLean, limLeanN), leanMin, leanUntimed(limLeanN), leanestOf(limWorst))
	}
	switch {
	case dutyMax >= 95:
		p.find(Danger, "Injectors at their limit", "Injector duty reached %.0f %% at %.0f rpm. Above about 90 %% an injector can no longer be relied on to deliver what is asked of it.", dutyMax, dutyRPM)
	case dutyMax >= opt.DutyWarn:
		p.find(Warn, "High injector duty", "Injector duty reached %.0f %% at %.0f rpm (%.1f s at or above %.0f %%). There is little headroom left for more airflow.", dutyMax, dutyRPM, dutySecs, opt.DutyWarn)
	}
	if mafMaxSecs > 0 {
		p.find(Warn, "Airflow at the MAF limit", "For %.1f s the airflow reading sat at the tune's MAF limit of %.0f g/s. Beyond that point the ECU no longer adds fuel for extra air.", mafMaxSecs, mafLimit)
	}
	if mafVMax >= 4.9 {
		p.find(Warn, "MAF sensor near the top of its range", "MAF voltage reached %.2f V. The sensor cannot report more air than its range allows.", mafVMax)
	}
	if capSecs >= 0.3 {
		p.find(Info, "Load at the tune's load limit", "For %.1f s (around %.0f rpm) engine load sat at the load limit table. Fuel and spark are looked up at the limited value there, not the real one.", capSecs, capRPM/capSecs)
	}
	if trim.W > 5 {
		m := trim.Mean()
		switch {
		case math.Abs(m) >= 10:
			p.find(Warn, "Large fuel trims", "Closed-loop trims average %+.0f %% (range %+.0f to %+.0f %%). The ECU is correcting a sizeable error; run the MAF calibration module, and look for a mechanical cause if the error is uneven.", m, trim.Min, trim.Max)
		case math.Abs(m) >= 4:
			p.find(Info, "Fuel trims off centre", "Closed-loop trims average %+.1f %% (range %+.0f to %+.0f %%).", m, trim.Min, trim.Max)
		default:
			p.find(Info, "Fuel trims centred", "Closed-loop trims average %+.1f %% (range %+.0f to %+.0f %%).", m, trim.Min, trim.Max)
		}
	}
	if ectMax >= 105 {
		p.find(Warn, "High coolant temperature", "Coolant reached %.0f °C.", ectMax)
	}
	if cut, ok := cal.RevCut(); ok && rpmMax >= cut-150 {
		p.find(Info, "Rev limiter reached", "Engine speed reached %.0f rpm; the limiter starts cutting at %.0f rpm.", rpmMax, cut)
	}
	var held int
	for _, row := range holds {
		for _, h := range row {
			if h.reason() != "" {
				held++
			}
		}
	}
	if held > 0 {
		kept := ""
		if heldByHold > 0 {
			kept = fmt.Sprintf(" %d of them read rich enough to lose fuel in this result, and keep it.", heldByHold)
		}
		p.find(Warn, "Fuel changes held under load", "%d cell(s) carry missing or adverse under-load evidence; the reason is shown with each cell. No fuel is taken out of them. Fuel that the wideband shows to be missing is still added to them.%s", held, kept)
	}
	if wbLogs == 0 {
		msg := "None of the logs has a qualified wideband measurement for this tune. Delivered mixture in open loop is unknown."
		if nbLogs > 0 {
			msg += " The narrowband sensor was checked for reading rich under load, which catches a gross lean condition but says nothing about how rich the mixture is."
		}
		p.find(Info, "No wideband data", "%s", msg)
	}
	if o2Unclassified > 0 {
		p.find(Warn, "Front oxygen sensor type unknown", "%d log(s) contain front voltage without a verified stock or simulated input mode. The raw voltage remains available for review.", o2Unclassified)
	}
	if o2AsWideband > 0 {
		p.find(Info, "Front oxygen sensor voltage not checked", "%d log(s) hold the front oxygen sensor voltage, and this tune reads that input as a wideband signal. The voltage is then no narrow-band voltage, so it was not checked for reading rich under load.", o2AsWideband)
	}
	if opt.Correct && wbLogs == 0 {
		p.find(Warn, "No suggestions without a wideband", "Open-loop fuel changes require a calibrated, time-aligned wideband measurement tied to this recording and tune.")
	}
	if noTarget >= 0.3 {
		p.find(Warn, "Wideband reading without the commanded mixture", "For %.1f s in power mode the logs hold a wideband reading but not the mixture the ECU commanded, so the reading could not be judged: the tune has several power-mode targets and the log does not say which one applied. It was compared with the leanest mixture the ECU can have commanded (stoichiometric, or a power-mode target of the tune that is leaner still), which catches a reading more than 4 %% leaner than that, above lambda 1.04 against stoichiometric, and nothing short of it. No fuel is taken out of the cells these readings fall on. Log the commanded mixture as well. This program reads it from a column named, for example, \"Lambda target\" or \"Power Mode - Fuel Ratio Target\".", noTarget)
	}
	if unknownWB >= 0.3 {
		p.find(Warn, "Wideband reading where power mode cannot be told", "For %.1f s the logs hold a wideband reading, and this program cannot tell whether the ECU was in power mode: the commanded mixture is not in the log, and engine speed, load and throttle are above one of the tune's two thresholds for power mode but not the other (or the throttle position is not in the log). Boost at part throttle is the usual case. The reading was compared with the leanest mixture the ECU can have commanded (stoichiometric, or a power-mode target of the tune that is leaner still), which catches a reading more than 4 %% leaner than that, above lambda 1.04 against stoichiometric, and nothing short of it. No fuel is taken out of the cells these readings fall on. Log the commanded mixture as well. This program reads it from a column named, for example, \"Lambda target\" or \"Power Mode - Fuel Ratio Target\".", unknownWB)
	}
	side.report(p, true)
	if noReading >= 0.3 {
		p.find(Warn, "Power mode without a wideband reading", "For %.1f s in power mode, logs that hold a wideband column have no wideband reading within %.1f s of the moment. Nothing is known about the mixture there from the wideband.", noReading, logdata.Bridge)
	}
	if n := heldBlind + heldSlow + heldNoTrim; n > 0 {
		p.find(Info, "Fuel left in where the wideband data is incomplete", "%d cell(s) read richer than commanded on the samples a suggestion is sized from, and keep their fuel all the same: on %d a wideband reading in power mode could not be judged, on %d the wideband read lean under load for %.1f s or more at a stretch, and on %d the long-term fuel trim of a sample is not in the log, so the figure with that trim taken out, which has to agree before fuel comes out, cannot be worked out.", n, heldBlind, heldSlow, spellMin, heldNoTrim)
	}
	if heldByTrim > 0 {
		p.find(Info, "Fuel left in where a trim adds it", "%d cell(s) read richer than commanded while the long-term trim was adding fuel. With that trim taken out they would be on target or lean, so no fuel is taken out there.", heldByTrim)
	}
	if peTrim.W > 0 && math.Abs(peTrim.Mean()) >= 3 {
		p.find(Info, "Long-term trim during power mode", "While the wideband samples were taken the long-term trim averaged %+.1f %%. This program does not know whether this ECU applies that trim in power mode. If it does, part of what the wideband shows comes from the trim and moves when the MAF curve is corrected. Suggestions here are sized so that the mixture comes out on target or richer either way, never leaner. Better still: correct the MAF curve first, log again, and only then change this map.", peTrim.Mean())
	}
	if skippedLean > 0 {
		p.find(Info, "Richer-than-target cells left alone", "%d cell(s) ran richer than commanded. Suggestions that remove fuel are off by default; switch them on only if you trust the wideband and its placement.", skippedLean)
	}
	if richer+leaner > 0 {
		p.find(Info, "Run the MAF module first", "An error in the MAF calibration shows up here as well. Correct the MAF curve first and use this map only for what remains at particular engine speeds and loads.")
		p.Summary = fmt.Sprintf("Fuel load compensation would change in %d cell(s): %d with more fuel, %d with less.", richer+leaner, richer, leaner)
	} else {
		danger := 0
		for _, f := range p.Findings {
			if f.Severity == Danger {
				danger++
			}
		}
		switch {
		case danger > 0:
			p.Summary = fmt.Sprintf("%d serious finding(s). Read them before driving the car hard.", danger)
		case wanted > 0:
			p.Summary = fmt.Sprintf("Measured lambda is off target beyond the deadband on %d cell(s), but no stored value changes with these settings (share applied, limit per pass).", wanted)
		case wbLogs == 0 && held > 0:
			p.Summary = "Nothing is changed by this check: these logs hold no qualified measurement of the delivered mixture under load."
		case heldByHold > 0:
			p.Summary = fmt.Sprintf("%d cell(s) read rich enough to lose fuel and keep it, because they carry missing or adverse under-load evidence: see \"Fuel changes held under load\".", heldByHold)
		case held > 0 && p.Samples.Used > 0:
			p.Summary = fmt.Sprintf("Nothing is changed by this check. %d cell(s) carry missing or adverse under-load evidence: see \"Fuel changes held under load\".", held)
		case p.Samples.Used == 0:
			p.Summary = "No usable samples."
		default:
			p.Summary = "No serious fuelling problems in these logs. Nothing is changed by this check."
		}
	}
	return p, nil
}

// fuelMaxErr is the largest difference, in percent, between measured and
// commanded mixture (or the largest closed-loop trim) that is used as
// evidence for the fuel map. Beyond it a reading is not a calibration error.
const fuelMaxErr = 30.0
