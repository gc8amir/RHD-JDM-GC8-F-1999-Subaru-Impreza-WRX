package logdata

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// clockMarkerTrustCSV writes twelve rows of a 3000 rpm pull with a lambda
// controller column under the given heading, and under a units row when
// one is given. The time column counts 0, 100, 200 and so on.
func clockMarkerTrustCSV(heading, units string) string {
	var b strings.Builder
	b.WriteString(heading + "\n")
	if units != "" {
		b.WriteString(units + "\n")
	}
	for i := range 12 {
		fmt.Fprintf(&b, "%d,%d,%.2f\n", i*100, 3000+10*i, .8+.01*float64(i%3))
	}
	return b.String()
}

// clockMarkerTrustAllAssumed says whether there are readings and the time
// of every one of them is an assumption.
func clockMarkerTrustAllAssumed(assumed []bool) bool {
	return len(assumed) > 0 && !slices.Contains(assumed, false)
}

// clockMarkerTrustModelAssumptions lists, per wideband observation of a log
// built in memory, whether its time is an assumption. Such a log has no
// file bytes behind it and supplies its measured channel directly, as
// QualifiedWideband leaves it; here that is a copy of its controller
// column.
func clockMarkerTrustModelAssumptions(l *Log) []bool {
	view := *l
	view.Channels, view.byKey = nil, nil
	for _, c := range l.Channels {
		view.Add(c)
	}
	measured := *l.Channel(ControllerLambda)
	measured.Key = Lambda
	view.Add(&measured)
	_, rows := view.EngineRows()
	var out []bool
	for _, e := range view.WidebandObservations(0, rows) {
		out = append(out, e.Assumed)
	}
	return out
}

// clockMarkerTrustCopyKeepsTheClockUnverified checks the copy of a log in
// the program's own layout: it may not name row estimates, which would say
// that only the rows marked 1, 2 or I hold estimated times, and read back
// it must still leave the time of every wideband reading an assumption.
func clockMarkerTrustCopyKeepsTheClockUnverified(t *testing.T, l *Log) {
	t.Helper()
	out := normalizedClockCSV(t, l)
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		lines = append(lines, strings.TrimSuffix(line, "\r"))
	}
	if !slices.Contains(lines, estimatedTimeMarker) || slices.Contains(lines, rowEstimatedSourceMarker) {
		t.Fatalf("the copy of a log with an unverified clock must mark all its times as estimates and name no row estimates:\n%s", out)
	}
	back := mustParse(t, out)
	if got := sourceAssumptions(back); !clockMarkerTrustAllAssumed(got) {
		t.Fatalf("read back, the copy times wideband readings of an unverified clock: assumed %v, notes %q", got, back.Warnings)
	}
}

// A time header that names two units, "Time ms (s)", does not say whether
// its numbers are milliseconds or seconds. The log's notes say that the
// elapsed time is unverified, and then the clock counts as measured for no
// row: every wideband reading's time is an assumption, so no lean reading
// of the log can be given a duration, and a copy of the log in the
// program's own layout does not say that only some rows hold estimates.
// The user guide ("Which logs work", Time) supports declared seconds,
// milliseconds and microseconds only, and says that where the times are
// estimates, how long the engine ran somewhere is not known from the log;
// safety-and-limits ("What the program verifies by itself") counts a time
// column whose unit is not known among those with estimated times. The
// meaning of the row estimates line is in the user guide under Row time
// provenance.
func TestATimeHeaderWithTwoUnitsLeavesTheTimeOfEveryReadingAnAssumption(t *testing.T) {
	l := mustParse(t, clockMarkerTrustCSV("Time ms (s),Engine speed (rpm),AEM Lambda Ratio (lambda)", ""))
	if !hasWarning(l, `The time header "Time ms (s)" has conflicting units; elapsed time is unverified.`) {
		t.Fatalf("the notes do not say that the clock is unverified: %q", l.Warnings)
	}
	if got := sourceAssumptions(l); !clockMarkerTrustAllAssumed(got) {
		t.Fatalf("a clock with conflicting units times wideband readings as if it were verified: assumed %v", got)
	}
	clockMarkerTrustCopyKeepsTheClockUnverified(t, l)
}

// A units row that gives the time column a unit the program does not know
// ("ticks" under "Time ms") leaves it unknown how far apart the rows are.
// The notes say that the elapsed time is unverified, and every wideband
// reading's time is an assumption, also in a copy of the log in the
// program's own layout. Same promises as for a time header with two units:
// user guide, "Which logs work" (Time; Row time provenance), and
// safety-and-limits, "What the program verifies by itself" (a time column
// whose unit is not known).
func TestAnUnknownTimeUnitLeavesTheTimeOfEveryReadingAnAssumption(t *testing.T) {
	l := mustParse(t, clockMarkerTrustCSV("Time ms,Engine speed,AEM Lambda Ratio", "ticks,rpm,lambda"))
	if !hasWarning(l, `The time column unit "ticks" is unknown; elapsed time is unverified.`) {
		t.Fatalf("the notes do not say that the clock is unverified: %q", l.Warnings)
	}
	if got := sourceAssumptions(l); !clockMarkerTrustAllAssumed(got) {
		t.Fatalf("a clock in an unknown unit times wideband readings as if it were verified: assumed %v", got)
	}
	clockMarkerTrustCopyKeepsTheClockUnverified(t, l)
}

// A log built in memory, with no file bytes behind it, whose times are
// estimates (here a clock that stood at 0.5 s for four rows) gives no
// wideband reading a time of its own: every one is an assumption. A copy in
// the program's own layout must keep it so. It may not name row estimates,
// which would say that only rows marked 1, 2 or I hold estimated times,
// and read back the readings of the rows outside the coarse step must not
// become timed. User guide, "Which logs work": Row time provenance (what
// the row estimates line says) and "The time of some rows is an
// assumption" (a lean reading whose time is an assumption is counted, not
// timed).
func TestACopyOfAnEstimatedLogWithoutFileBytesNamesNoRowEstimates(t *testing.T) {
	l := &Log{Name: "model", TimeEstimated: true}
	l.Time = []float64{0, .25, .5, .5, .5, .5, .75, 1, 1.25, 1.5, 1.75, 2}
	l.Gap = make([]bool, len(l.Time))
	rpm, lambda := make([]float64, len(l.Time)), make([]float64, len(l.Time))
	for i := range rpm {
		rpm[i], lambda[i] = 3000+10*float64(i), .8+.01*float64(i%3)
	}
	l.Add(&Channel{Name: "Engine speed", Key: RPM, Units: "rpm", SrcUnits: "rpm", Data: rpm})
	l.Add(&Channel{Name: "AEM Lambda Ratio", Key: ControllerLambda, Units: "lambda", SrcUnits: "lambda", Data: lambda})
	if got := clockMarkerTrustModelAssumptions(l); !clockMarkerTrustAllAssumed(got) {
		t.Fatalf("scenario: the readings of the log in memory should all be assumptions, got %v", got)
	}
	clockMarkerTrustCopyKeepsTheClockUnverified(t, l)
}
