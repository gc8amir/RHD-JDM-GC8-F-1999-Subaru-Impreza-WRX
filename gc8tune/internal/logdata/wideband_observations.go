package logdata

import "math"

// WidebandObservation describes one distinct controller instant for warnings.
// Row is the index in the EngineRows view, and Time is the controller's
// time in seconds on the log clock, before subtracting the installed delay.
// Lo and Hi include every measured value at that instant. A conflicting or
// assumed reading can warn but cannot establish a correction or clear a cut.
// Outside marks a reading judged against no ECU sample: it lies, after the
// delay, before the first ECU sample of its stretch of the log (a stretch
// ends at a gap or where the clock starts again), after the last one, more
// than Bridge from both samples around it, or in a stretch without an ECU
// sample. FirstRow and LastRow are then the ECU samples on either side of
// it, the last one before it and the first one after it, also where a gap
// or a restart of the clock lies between (at the start or the end of the
// log, the one there is): what the engine did at its moment is not known,
// and a lean one holds them. Row is then the nearer of two samples of its
// stretch, the one sample of its stretch next to it, or, in a stretch
// without one, the one before it where there is one.
type WidebandObservation struct {
	Row, FirstRow, LastRow, Segment int
	Time, Lo, Hi                    float64
	Assumed, Conflict, Outside      bool
}

// WidebandObservations associates each source instant with its nearest ECU
// sample, separately from the interpolation used by WidebandAligned for
// sizing. Pass the original qualified log and the row mapping from EngineRows.
// The result is ordered by source time and ECU row. Multiple observations
// can belong to the same ECU row. A tie between ECU times goes to the earlier
// time. FirstRow and LastRow cover all ECU samples at that exact instant,
// or both bracketing groups when the shifted instant falls between samples.
// Assumed includes the timing of all those possible engine states.
// A change in Segment disallows joining adjacent observations across
// a recorded gap or an instant that could not be attributed; an Outside
// observation has a Segment of its own (a negative one) and joins none.
// It is dropped only where the log has no ECU sample at all.
func (l *Log) WidebandObservations(delay float64, rows []int) []WidebandObservation {
	channel := l.Channel(Lambda)
	if channel == nil || len(channel.Data) != len(l.Time) || math.IsNaN(delay) || math.IsInf(delay, 0) {
		return nil
	}
	engineCount := len(rows)
	if rows == nil {
		engineCount = len(l.Time)
	}
	fullRow := func(engine int) int {
		if rows == nil {
			return engine
		}
		return rows[engine]
	}
	// EngineRows returns a nil mapping both for an entirely engine-sampled
	// log and for a log with no usable engine sample at all.
	if rows == nil {
		hasEngine := false
		for _, key := range []string{RPM, Load, MAF, MAFVolts, TPS} {
			for _, value := range l.Get(key) {
				if !math.IsNaN(value) {
					hasEngine = true
					break
				}
			}
			if hasEngine {
				break
			}
		}
		if !hasEngine {
			return nil
		}
	}
	// A majority of missing timestamps can mark the whole log estimated
	// even though its directly timed prefix remains measured. Repeated
	// timestamps spread over a coarse clock step provide one uncertain
	// controller instant. A log with an entirely unverified clock can
	// still warn, but cannot establish how long a lean condition lasted.
	globalAssumed := l.unverifiedClock || (l.SourceSHA == "" && l.TimeEstimated && l.TimeAssumed == nil && l.sourceRepeats == nil)
	assumed := func(i int) bool { return (i < len(l.TimeAssumed) && l.TimeAssumed[i]) || l.missingStamps.has(i) }
	var events []WidebandObservation
	// Cursor groups are in original recording time. In particular, a
	// repeated ECU timestamp that was spread out for display still has
	// multiple possible engine states, whichever line carried the lambda.
	type ecuGroup struct {
		first, last int
		time        float64
		assumed     bool
	}
	engine := 0
	// The last ECU group of the stretches read so far, and the readings
	// judged against no sample that wait for the first group after them
	// (indexes in events): those of stretches without an ECU sample, and
	// those after the last group of their stretch.
	previous := ecuGroup{first: -1}
	var waiting []int
	outside := func(e *WidebandObservation, first int, near ...ecuGroup) {
		e.Outside, e.Segment = true, -1-first
		e.FirstRow, e.LastRow, e.Row = -1, -1, -1
		for _, g := range near {
			if g.first < 0 {
				continue
			}
			if e.FirstRow < 0 {
				e.FirstRow, e.Row = g.first, g.first
			}
			e.LastRow = g.last
			e.Assumed = e.Assumed || g.assumed
		}
		e.Conflict = e.Conflict || e.Lo != e.Hi
	}
	for start := 0; start < len(l.Time); {
		end := start + 1
		for end < len(l.Time) && !(end < len(l.Gap) && l.Gap[end]) && !l.Restarts(end) {
			end++
		}
		groupEnd := func(i int) int {
			j := i + 1
			for j < end && (l.Time[j] == l.Time[i] || (j < len(l.sourceRepeats) && l.sourceRepeats[j])) {
				j++
			}
			return j
		}
		groupAssumed := func(first, next int) bool {
			// spreadStamps can move the first stamp of a coarse
			// stretch, including a singleton next to a repeated group.
			return l.coarseClock && (next-first > 1 || first == start)
		}
		// reading gathers the controller values of rows first..next-1,
		// which share one controller instant.
		reading := func(first, next int) WidebandObservation {
			e := WidebandObservation{Time: l.Time[first], Lo: math.NaN(), Hi: math.NaN(), Assumed: groupAssumed(first, next)}
			for j := first; j < next; j++ {
				if v := channel.Data[j]; !math.IsNaN(v) {
					if math.IsNaN(e.Lo) {
						e.Lo, e.Hi = v, v
					} else {
						e.Lo, e.Hi = math.Min(e.Lo, v), math.Max(e.Hi, v)
					}
					e.Assumed = e.Assumed || assumed(j)
					e.Conflict = e.Conflict || (j < len(channel.timeConflict) && channel.timeConflict[j])
				}
			}
			return e
		}
		raw := start
		nextECU := func() ecuGroup {
			for engine < engineCount && fullRow(engine) < end {
				group := raw
				raw = groupEnd(raw)
				if fullRow(engine) >= raw {
					continue
				}
				g := ecuGroup{first: engine, time: l.Time[group], assumed: groupAssumed(group, raw)}
				for engine < engineCount && fullRow(engine) < raw {
					g.assumed = g.assumed || assumed(fullRow(engine))
					engine++
				}
				g.last = engine - 1
				return g
			}
			return ecuGroup{first: -1}
		}
		left := nextECU()
		if left.first < 0 {
			// No ECU sample in this stretch: its readings are judged
			// against no sample, and lie between the last group before
			// it and the first one after it.
			for i := start; i < end; {
				first := i
				i = groupEnd(i)
				e := reading(first, i)
				if math.IsNaN(e.Lo) {
					continue
				}
				e.Assumed = e.Assumed || globalAssumed
				outside(&e, first, previous)
				waiting = append(waiting, len(events))
				events = append(events, e)
			}
			start = end
			continue
		}
		for _, w := range waiting {
			e := &events[w]
			if e.FirstRow < 0 {
				e.FirstRow, e.Row = left.first, left.first
			}
			e.LastRow = left.last
			e.Assumed = e.Assumed || left.assumed
		}
		waiting = nil
		right, segment := nextECU(), start
		for i := start; i < end; {
			first := i
			i = groupEnd(i)
			e := reading(first, i)
			if math.IsNaN(e.Lo) {
				continue
			}

			target := e.Time - delay
			// A decimal source time minus its delay can land just to
			// either side of the same recorded ECU instant in float64.
			const roundoff = 1e-9 // seconds
			for right.first >= 0 && right.time <= target+roundoff {
				left, right = right, nextECU()
			}
			e.FirstRow, e.LastRow, e.Row = left.first, left.last, left.first
			e.Assumed = e.Assumed || globalAssumed || left.assumed
			if math.Abs(left.time-target) > roundoff {
				// A sample outside the ECU time envelope of this segment
				// cannot establish its engine state, even near an edge:
				// it is judged against no ECU sample. A lean one holds the
				// samples on either side of it, across the gap as well:
				// readings taken while the link to the ECU was down lie
				// before the mark of the lost link, which the recorder
				// writes on the first row after the break, and a pull can
				// begin or end while it is down (line 23bx).
				if target < left.time {
					outside(&e, first, previous, left)
					e.Row = left.first
					events = append(events, e)
					segment = i
					continue
				}
				if right.first < 0 {
					outside(&e, first, left)
					waiting = append(waiting, len(events))
					events = append(events, e)
					segment = i
					continue
				}
				before, after := target-left.time, right.time-target
				if math.Min(before, after) > Bridge+roundoff {
					outside(&e, first, left, right)
					if after+roundoff < before {
						e.Row = right.first
					}
					events = append(events, e)
					segment = i
					continue
				}
				e.LastRow = right.last
				e.Assumed = e.Assumed || right.assumed
				if after+roundoff < before {
					e.Row = right.first
				}
			}
			e.Segment = segment
			e.Conflict = e.Conflict || e.Lo != e.Hi
			events = append(events, e)
		}
		// A segment can end with ECU samples after its last wideband
		// observation. Advance the selected-row cursor past those too.
		for right.first >= 0 {
			left, right = right, nextECU()
		}
		previous = left
		for engine < engineCount && fullRow(engine) < end {
			engine++
		}
		start = end
	}
	// Readings with no ECU sample before or after them hold nothing.
	if len(waiting) > 0 {
		kept := events[:0]
		for _, e := range events {
			if e.FirstRow >= 0 {
				kept = append(kept, e)
			}
		}
		events = kept
	}
	return events
}
