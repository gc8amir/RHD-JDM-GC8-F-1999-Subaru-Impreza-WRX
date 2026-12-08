package autotune

import (
	"math"

	"gc8tune/internal/logdata"
)

// A silent observation (for example, a controller error value) supplies no
// mixture evidence either way. A clear observation or ineligible engine state
// ends the run. Callers classify each distinct physical controller instant at
// the appropriate threshold and operating state.
type sourceLeanState uint8

const (
	sourceClear sourceLeanState = iota
	sourceSilent
	sourceLean
)

type sourceLeanTime struct {
	Seconds   float64 // duration represented at the controller's sampling resolution
	Sustained bool    // protective run classification, including short unknowns
}

// sourceLeanTimes keeps the clock used for a lean warning on the controller.
// A measured instant must have an adjacent, measured lean neighbor to carry
// duration. As for other sampled runs, a regular 8 Hz run of 16 lean readings
// represents 2 s. The final reading uses at most the preceding in-run spacing,
// shortened when the next sample arrived sooner. An isolated instant receives
// no bin, whatever the rate of the ECU logging those engine conditions.
func sourceLeanTimes(events []logdata.WidebandObservation, state []sourceLeanState) []sourceLeanTime {
	out := make([]sourceLeanTime, len(events))
	timed := func(i int) bool {
		return i >= 0 && i < len(events) && state[i] == sourceLean && !events[i].Assumed && !events[i].Conflict
	}
	spacing := func(i, j int) float64 {
		if i < 0 || j >= len(events) || events[i].Segment != events[j].Segment {
			return 0
		}
		d := events[j].Time - events[i].Time
		if d <= 0 || d > spellGap+timeSlack {
			return 0
		}
		return d
	}
	for i := range events {
		if !timed(i) {
			continue
		}
		next := spacing(i, i+1)
		if timed(i+1) && next > 0 {
			out[i].Seconds = next
		} else if timed(i - 1) {
			out[i].Seconds = spacing(i-1, i)
			if i+1 < len(events) && !events[i+1].Assumed {
				// Even after a break, the next known instant can shorten the
				// last sample bin. It cannot supply positive lean evidence.
				remaining := math.Max(0, events[i+1].Time-events[i].Time)
				out[i].Seconds = math.Min(out[i].Seconds, remaining)
			}
		}
	}

	// Short stretches without a valid mixture cannot clear the protective
	// hold between lean observations. They add no measured seconds above.
	start, last := -1, -1
	finish := func() {
		if start >= 0 && last > start && events[last].Time-events[start].Time+out[last].Seconds >= spellMin-timeSlack {
			for i := start; i <= last; i++ {
				out[i].Sustained = state[i] == sourceLean
			}
		}
		start, last = -1, -1
	}
	for i, event := range events {
		if last >= 0 && (events[last].Segment != event.Segment || event.Time-events[last].Time > spellGap+timeSlack) {
			finish()
		}
		if state[i] == sourceClear || event.Assumed {
			finish()
		} else if state[i] == sourceLean {
			if start < 0 {
				start = i
			}
			last = i
		}
	}
	finish()
	return out
}

// compatibleSource checks all recorded operating points that could belong to
// an off-grid or simultaneous controller reading.
func compatibleSource(e logdata.WidebandObservation, matches func(first, other int) bool) bool {
	for k := e.FirstRow + 1; k <= e.LastRow; k++ {
		if !matches(e.FirstRow, k) {
			return false
		}
	}
	return true
}

// splitSourceRuns also checks ECU rows between observations. For example,
// a switch out of power mode splits a run even when no controller sample
// was logged while the engine was in closed loop.
func splitSourceRuns(events []logdata.WidebandObservation, changed func(left, right int) bool) {
	segment, prevSegment, lastRow := 0, -1, -1
	for j, e := range events {
		if e.Segment != prevSegment {
			segment++
			prevSegment = e.Segment
		}
		for k := lastRow + 1; k <= e.Row; k++ {
			if k > 0 && changed(k-1, k) {
				segment++
			}
		}
		lastRow, events[j].Segment = e.Row, segment
	}
}

// A slow controller can observe a genuine excursion but cannot resolve
// whether it was brief. Preserve the warning on an interior transient and
// let sourceLeanTimes determine the support for its duration independently.
func sparseSource(events []logdata.WidebandObservation, i int) bool {
	e := events[i]
	return i > 0 && i+1 < len(events) && events[i-1].Segment == e.Segment && events[i+1].Segment == e.Segment &&
		e.Time-events[i-1].Time >= spellMin-timeSlack && events[i+1].Time-e.Time >= spellMin-timeSlack
}
