package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// fuelLeanPeak keeps the actual controller reading and the ECU context it
// was compared with. stamp is on the controller clock, before delay correction.
type fuelLeanPeak struct {
	err, rpm, load, lam, target, stamp float64
	byLimit, assumed                   bool
	log                                string
}

func (w fuelLeanPeak) description() string {
	var result string
	if w.byLimit {
		result = fmt.Sprintf("lambda %.2f at the nearest ECU poll (%.0f rpm, %.2f g/rev), %.0f %% leaner than %.2f, which is the leanest mixture the ECU can have commanded there (stoichiometric or the leanest power-mode target; the commanded mixture is not in the log)", w.lam, w.rpm, w.load, w.err, w.target)
	} else {
		result = fmt.Sprintf("lambda %.2f against %.2f commanded (%.0f %% lean) at the nearest ECU poll (%.0f rpm, %.2f g/rev)", w.lam, w.target, w.err, w.rpm, w.load)
	}
	if w.assumed {
		return result + fmt.Sprintf(" in %s (controller or aligned engine time assumed)", w.log)
	}
	return result + fmt.Sprintf(" in %s at controller time %.7g s", w.log, w.stamp)
}

type fuelLeanReadings struct {
	seconds                  float64
	count, assumed, isolated int
	inside, edge             fuelLeanPeak
}

func (r *fuelLeanReadings) add(w fuelLeanPeak, seconds float64, edge bool) {
	r.count++
	r.seconds += seconds
	switch {
	case w.assumed:
		r.assumed++
	case seconds == 0:
		r.isolated++
	}
	peak := &r.inside
	if edge {
		peak = &r.edge
	}
	if w.err > peak.err {
		*peak = w
	}
}

func (r fuelLeanReadings) when(where string) string {
	if r.seconds == 0 && r.assumed == 0 {
		return fmt.Sprintf("On %d controller reading(s) %s,", r.count, where)
	}
	return leanFor(where, r.seconds, r.assumed)
}

func (r fuelLeanReadings) evidence() string {
	result := fmt.Sprintf(" The controller supplied %d distinct reading(s).", r.count)
	if r.isolated > 0 {
		result += fmt.Sprintf(" Dwell is unknown for %d reading(s) without adjacent timed lean evidence.", r.isolated)
	}
	return result + leanUntimed(r.assumed)
}

func (r fuelLeanReadings) leanest() string {
	if r.inside.err > 0 {
		return r.inside.description()
	}
	return r.edge.description() + " (read as power mode started or ended, where the wideband shows the mixture of the state next to it as much as that of the engine under load; the lean run holds no reading from inside power mode)"
}

type fuelSourceFindings struct {
	underLoad, limit, extreme, brief fuelLeanReadings
	ambiguous, outside               int
	ambiguousPeak, outsidePeak       fuelLeanPeak
}

// fuelSourceRow is what the controller readings say about one ECU row.
// outside: a lean reading judged against no ECU poll lies next to it
// (logdata.WidebandObservation.Outside).
type fuelSourceRow struct {
	conflict, assumed, extreme, holdExtreme, holdSustained, unknownContext, outside bool
	peak                                                                            float64
}

// A controller record can land on a partial ECU poll. Locate it between the
// nearest actual RPM/load samples for diagnostics, while retaining all rows
// between those bounds when checking for an operating-state transition.
func fuelObservations(full, engine *logdata.Log, original []int, delay float64) []logdata.WidebandObservation {
	if !full.Has(logdata.Lambda) {
		return nil
	}
	rpm, load := engine.Get(logdata.RPM), engine.Get(logdata.Load)
	if rpm == nil || load == nil {
		return nil
	}
	var usable, fullRows []int
	for i := range rpm {
		if nan(rpm[i], load[i]) {
			continue
		}
		usable = append(usable, i)
		row := i
		if original != nil {
			row = original[i]
		}
		fullRows = append(fullRows, row)
	}
	if len(usable) == 0 {
		return nil
	}
	events := full.WidebandObservations(delay, fullRows)
	for j, e := range events {
		events[j].Row = usable[e.Row]
		events[j].FirstRow = usable[e.FirstRow]
		events[j].LastRow = usable[e.LastRow]
	}
	return events
}

// inspect compares each distinct controller instant once. The interpolation
// used for calibration remains on the engine clock and cannot create a source
// observation. A source-only observation can hold its assigned ECU row.
//
// rests says whether the wideband evidence of a row rests on a reading
// (restsOn): only then can the reading's time or its disagreement set that
// row's evidence aside.
func (f *fuelSourceFindings) inspect(cal *model.Cal, events []logdata.WidebandObservation, l *logdata.Log, pr *prepared, pe, known, edge []bool, opt FuelOptions, delay float64, logN int, seen func(mark), rests func(int, logdata.WidebandObservation) bool) []fuelSourceRow {
	if len(events) == 0 {
		return nil
	}
	rows := make([]fuelSourceRow, l.Len())
	rpm, load, target := l.Get(logdata.RPM), l.Get(logdata.Load), l.Get(logdata.LambdaTarget)
	air, tps, volts := l.Get(logdata.MAF), l.Get(logdata.TPS), l.Get(logdata.MAFVolts)

	mild, extreme := make([]sourceLeanState, len(events)), make([]sourceLeanState, len(events))
	peaks := make([]fuelLeanPeak, len(events))
	// A sparse controller cadence limits the resolution even if the ECU
	// changed state between its samples. Only actual recording boundaries
	// constrain the cadence estimate; ECU state still constrains duration.
	sparse := make([]bool, len(events))
	for j := range events {
		sparse[j] = sparseSource(events, j)
	}
	loaded, loadKnown := make([]bool, l.Len()), make([]bool, l.Len())
	for i := range loaded {
		loaded[i] = at(load, i) >= opt.HighLoad
		loadKnown[i] = !nan(at(load, i))
	}
	loadEdges := peEdges(l, loaded, loadKnown)
	partialUnlogged := func(k int) bool {
		return nan(at(rpm, k), at(load, k)) && !logdata.ValidLambda(at(target, k))
	}
	// A change of engine state between two ECU rows. A different logged
	// command alone is not one: a power-mode target can step on every poll
	// of a pull, and a reading leaner than each command it can belong to is
	// lean whichever applied (compatible, below). Splitting lean runs there
	// would leave a steady lean pull with no duration (PR 32 review).
	operatingStateChanged := func(a, b int) bool {
		if logdata.ValidLambda(at(target, a)) != logdata.ValidLambda(at(target, b)) ||
			(at(rpm, a) < 400) != (at(rpm, b) < 400) || (at(load, a) < opt.HighLoad) != (at(load, b) < opt.HighLoad) {
			return true
		}
		if partialUnlogged(a) || partialUnlogged(b) {
			return false
		}
		return known[a] != known[b] || pe[a] != pe[b]
	}
	splitSourceRuns(events, func(a, b int) bool { return pr.assumed(a) || pr.assumed(b) || l.Gap[b] || operatingStateChanged(a, b) })
	// A row without the command and without its engine speed, its load or
	// both still has a leanest command to compare a reading with: the
	// leanest the ECU can have commanded at any engine speed at its load,
	// at any load at its engine speed, or anywhere in the maps (line 23cf).
	reference := func(i int) (float64, bool) {
		if partialUnlogged(i) {
			if ref, ok := cal.LeanestCommandedAny(at(rpm, i), at(load, i)); ok {
				return ref, true
			}
			return math.NaN(), true
		}
		return mixtureReference(cal, at(target, i), at(rpm, i), at(load, i))
	}
	// verdict is what a reading says against the reference of one row:
	// whether there is none, and whether the reading is lean. Lean against
	// every row it can belong to, it is lean whichever applied, also where
	// it is beyond the outlier limit against one of them only; it is then
	// judged against the nearest row (PR 32 review).
	verdict := func(lam float64, k int) [2]bool {
		ref, _ := reference(k)
		return [2]bool{nan(ref), exceedsPercent((lam/ref-1)*100, leanMin)}
	}
	// The first or last 0.3 s of power mode, where the wideband shows the
	// mixture of the state next to it as much as that of the engine.
	onEdgeRow := func(k int) bool { return edge[k] || !known[k] && loadEdges[k] }
	// adverse: the reading is more than 4 % leaner than the command of one
	// of the rows first..last at 400 rpm or more that the log shows in power
	// mode, or does not show whether it is; with edges, one outside the first
	// and last 0.3 s of power mode. The command of a row without one is the
	// leanest the ECU can have commanded at what the row shows, as for the
	// verdict: also where the row lacks its engine speed or its load
	// (line 23ci).
	adverse := func(lam float64, first, last int, edges bool) bool {
		for k := first; k <= last; k++ {
			ref, _ := reference(k)
			if !(at(rpm, k) < 400) && (pe[k] || !known[k]) && !(edges && onEdgeRow(k)) && exceedsPercent((lam/ref-1)*100, leanMin) {
				return true
			}
		}
		return false
	}
	// unjudged notes a lean reading that the check counts but cannot judge
	// against one poll: like a lean reading between two polls, it holds
	// timing and duty at the place of each poll it can belong to, as it
	// holds their fuel cells. How lean it was, and for how long, is not
	// known (line 23cb).
	unjudged := func(e logdata.WidebandObservation) {
		if seen == nil {
			return
		}
		i := e.Row
		m := mark{sign: sLean, unjudged: true, log: l.Name, logN: logN, time: e.Time - delay, rpm: at(rpm, i), load: at(load, i), tps: at(tps, i), volts: at(volts, i), air: at(air, i)}
		for k := e.FirstRow; k <= e.LastRow; k++ {
			if k != i {
				m.also = append(m.also, engineAt{rpm: at(rpm, k), load: at(load, k), tps: at(tps, k)})
			}
		}
		seen(m)
	}
	for j, e := range events {
		i := e.Row
		if e.Outside {
			// Judged against no ECU poll: what the engine did at its
			// moment is not known. Lean against a poll nearest it, as a
			// reading that cannot be judged against one poll is (below),
			// it holds those polls and is counted; it sizes nothing.
			// Unlike that reading, it is not left out where those polls
			// are in the first or last 0.3 s of power mode: as what the
			// engine did at its moment is not known, a lean one is not
			// put down to a wideband that lags behind the start or end
			// of power mode (line 23bx).
			if adverse(e.Hi, e.FirstRow, e.LastRow, false) {
				f.outside++
				if e.Hi > f.outsidePeak.lam {
					f.outsidePeak = fuelLeanPeak{lam: e.Hi, stamp: e.Time, assumed: e.Assumed, log: l.Name}
				}
				for k := e.FirstRow; k <= e.LastRow; k++ {
					rows[k].outside = true
				}
				unjudged(e)
			}
			continue
		}
		// Only a row whose evidence rests on the reading is judged by it:
		// a reading between two polls that each have one at their moment
		// changes nothing for them, whatever its time or value (user guide,
		// "Which logs work": "Only the readings a row is judged by count
		// for this"; line 23ce).
		for k := e.FirstRow; k <= e.LastRow; k++ {
			if !rests(k, e) {
				continue
			}
			rows[k].conflict = rows[k].conflict || e.Conflict || !logdata.ValidLambda(e.Lo) || !logdata.ValidLambda(e.Hi)
			rows[k].assumed = rows[k].assumed || e.Assumed
		}
		// The reading is judged against the nearest row only when every row
		// it can belong to is in the same engine state and gives it the same
		// verdict.
		compatible := compatibleSource(e, func(a, b int) bool {
			return !operatingStateChanged(a, b) && verdict(e.Hi, a) == verdict(e.Hi, b)
		})
		if !compatible {
			// A reading lean only against a row in the first or last 0.3 s
			// of power mode is left out, as a short lean moment there is
			// (user guide, "Fuelling check"): at power-mode entry with a
			// lagging wideband, one reading always still shows closed loop.
			if adverse(e.Hi, e.FirstRow, e.LastRow, true) {
				f.ambiguous++
				if e.Hi > f.ambiguousPeak.lam {
					f.ambiguousPeak = fuelLeanPeak{lam: e.Hi, stamp: e.Time, assumed: e.Assumed, log: l.Name}
				}
				for k := e.FirstRow; k <= e.LastRow; k++ {
					rows[k].unknownContext = true
				}
				unjudged(e)
			}
			continue
		}
		r, ld := at(rpm, i), at(load, i)
		if logdata.ValidLambda(e.Hi) {
			for k := e.FirstRow; k <= e.LastRow; k++ {
				rows[k].peak = math.Max(rows[k].peak, e.Hi)
			}
		}
		if r < 400 || known[i] && !pe[i] {
			continue
		}
		if nan(r, ld) || !(e.Hi > 0) {
			mild[j], extreme[j] = sourceSilent, sourceSilent
			continue
		}
		ref, byLimit := mixtureReference(cal, at(target, i), r, ld)
		if nan(ref) {
			mild[j], extreme[j] = sourceSilent, sourceSilent
			continue
		}
		diff := (e.Hi/ref - 1) * 100
		peaks[j] = fuelLeanPeak{err: diff, rpm: r, load: ld, target: ref, lam: e.Hi, stamp: e.Time, log: l.Name, assumed: e.Assumed, byLimit: byLimit}
		if ld >= opt.HighLoad && exceedsPercent(diff, leanMin) {
			mild[j] = sourceLean
		}
		if known[i] && pe[i] && diff > fuelMaxErr {
			extreme[j] = sourceLean
			for k := e.FirstRow; k <= e.LastRow; k++ {
				rows[k].extreme = true
			}
		}
	}
	mildTime, extremeTime := sourceLeanTimes(events, mild), sourceLeanTimes(events, extreme)
	for j, e := range events {
		i, peak := e.Row, peaks[j]
		mt, et := mildTime[j], extremeTime[j]
		onEdge := edge[i] || !known[i] && loadEdges[i]
		steady := (pr.quiet[i] >= 0.3 || e.Assumed) && !onEdge
		poorResolution := sparse[j] && !onEdge
		warnMild := mild[j] == sourceLean && (mt.Sustained || steady || poorResolution)
		warnExtreme := extreme[j] == sourceLean && (et.Sustained || !edge[i])
		if warnMild {
			r := &f.underLoad
			if peak.byLimit {
				r = &f.limit
			}
			r.add(peak, mt.Seconds, onEdge)
			if mt.Sustained {
				for k := e.FirstRow; k <= e.LastRow; k++ {
					rows[k].holdSustained = true
				}
			}
		}
		if warnExtreme {
			r := &f.extreme
			if !et.Sustained && !steady && !poorResolution {
				r = &f.brief
			}
			r.add(peak, et.Seconds, edge[i])
			for k := e.FirstRow; k <= e.LastRow; k++ {
				rows[k].holdExtreme = true
			}
		}
		if seen != nil && (warnMild || warnExtreme) {
			seconds := et.Seconds
			if warnMild {
				seconds = mt.Seconds
			}
			m := mark{sign: sLean, log: l.Name, logN: logN, time: e.Time - delay, dt: seconds, rpm: peak.rpm, load: peak.load, tps: at(tps, i), volts: at(volts, i), air: at(air, i), by: peak.err}
			// Between two ECU polls the reading can belong to either: it
			// holds timing and duty at the place of each, and of each row
			// between them, as it holds the fuel cells of all of them
			// (above; line 23by).
			for k := e.FirstRow; k <= e.LastRow; k++ {
				if k != i {
					m.also = append(m.also, engineAt{rpm: at(rpm, k), load: at(load, k), tps: at(tps, k)})
				}
			}
			seen(m)
		}
	}
	return rows
}
