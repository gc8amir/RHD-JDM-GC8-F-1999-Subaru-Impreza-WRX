package autotune

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// restamped writes the first keep rows of a log as CSV with the time column
// replaced by stamp, and reads the file back the way a log is opened.
func restamped(t *testing.T, l *logdata.Log, keep int, stamp func(i int) string) *logdata.Log {
	t.Helper()
	var b bytes.Buffer
	if err := logdata.WriteCSV(&b, l); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(b.String(), "\r\n")
	var out strings.Builder
	out.WriteString(lines[0] + "\r\n")
	for i := 0; i < keep; i++ {
		ln := lines[i+1]
		out.WriteString(stamp(i) + ln[strings.IndexByte(ln, ','):] + "\r\n")
	}
	got, err := logdata.ParseCSV("drive.csv", []byte(out.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// The drive of TestLeanWidebandThroughAQuickPullHoldsAndIsReported: 160 s of
// closed-loop cruising whose trims ask for 6 % less airflow between 3.2 V and
// 4.4 V, then a full-throttle pull on which the wideband reads lambda 1.04
// against 0.80 commanded (30 % lean) on every row, then five more seconds of
// cruising. The logger writes ten rows a second throughout.
//
// With a clock that runs, no point the pull crossed loses airflow and both
// analyses report the lean reading. In the other cases the time column does
// not move while the rows of the pull are written:
//
//   - the clock stands still through a pull of two seconds, and the recording
//     ends with the pull;
//   - the clock stands still through the pull and then catches up, two
//     seconds on, and the drive goes on;
//   - the clock counts tenths of a second up to the pull and whole seconds
//     from there; the pull takes one second and ends the recording;
//   - nothing is written for the two seconds of the pull, then its twenty
//     rows come with one time, and the drive goes on (a logger that held its
//     rows back).
//
// In the first three the rows of the pull share the last time of a recording
// (a jump of the clock by more than a second starts a new one), in the
// fourth the first. Such rows were kept inside one usual step of the time
// column, a tenth of a second here: the pull was over in a tenth of a
// second, both analyses dropped it as a moment at the edge of power mode,
// the points lost 6 % airflow and the fuelling check found nothing serious.
// They are laid out at the pace of the rows near them, the longest they can
// have taken.
func TestLeanPullOnRowsThatShareATimeStillHoldsItsPoints(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const lam, nCruise = 1.04, 1600
	tenths := func(i int) string { return fmt.Sprintf("%.1f", float64(i)*0.1) }
	for _, tc := range []struct {
		name  string
		secs  float64 // length of the pull
		after int     // rows of the drive kept after the pull
		stamp func(i int) string
	}{
		{"a clock that runs, the recording ends with the pull", 2, 0, tenths},
		{"a clock that runs, the drive goes on", 2, 50, tenths},
		{"a clock that stands still through the pull, the recording ends with the pull", 2, 0, func(i int) string { return tenths(min(i, nCruise)) }},
		{"a clock that stands still through the pull and then catches up, the drive goes on", 2, 50, func(i int) string {
			if i >= nCruise && i < nCruise+20 {
				return tenths(nCruise)
			}
			return tenths(i)
		}},
		{"a clock in tenths of a second up to the pull and in whole seconds from there, a pull of one second ends the recording", 1, 0, func(i int) string {
			if i >= nCruise {
				return fmt.Sprintf("%d", i/10)
			}
			return tenths(i)
		}},
		{"nothing written during the pull, then its rows with one time, the drive goes on", 2, 50, func(i int) string {
			if i >= nCruise && i < nCruise+20 {
				return tenths(nCruise + 20)
			}
			if i >= nCruise+20 {
				return tenths(i + 1)
			}
			return tenths(i)
		}},
	} {
		src := quickPull(cal, tc.secs, lam)
		nPull := int(tc.secs * 10)
		l := restamped(t, src, nCruise+nPull+tc.after, tc.stamp)
		what := fmt.Sprintf("%s (the pull's %d rows are laid out from %.2f to %.2f s; estimated times: %v)", tc.name, nPull, l.Time[nCruise], l.Time[nCruise+nPull-1], l.TimeEstimated)
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		lost, most := 0, 0.0
		for _, c := range p.Maps[0].Cells {
			if pc := ((c.New-bias)/(c.Old-bias) - 1) * 100; pc < 0 && tbl.X[c.Col] >= 3.25 && tbl.X[c.Col] <= 4.55 {
				lost++
				most = math.Max(most, -pc)
			}
		}
		if lost > 0 || len(findings(p, Danger))+len(findings(p, Warn)) == 0 {
			t.Errorf("%s, airflow analysis: the wideband read lambda %.2f against 0.80 commanded on every row of the pull; %d point(s) of the curve the pull crossed lose up to %.1f %% airflow. Summary: %s Warnings: %v; serious: %v; samples left out: %v", what, lam, lost, most, p.Summary, findings(p, Warn), findings(p, Danger), p.Samples.Rejected)
		}
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if len(findings(f, Danger)) == 0 {
			t.Errorf("%s, fuelling check: the wideband read lambda %.2f against 0.80 commanded on every row of the pull, the narrow band 0.2 V; no serious finding. Summary: %s Samples left out: %v", what, lam, f.Summary, f.Samples.Rejected)
		}
	}
}

// A clock in whole seconds and a drive logged once a second, which such a
// clock is fine enough for. In second 300 the logger writes ten rows (the
// engine is on another cell for that second), then nothing for a few seconds
// (the next row carries 309: nine seconds, under the ten from which the
// importer takes a break for a pause), then one row a second again.
//
// Whether the ten rows took the one second the clock shows, or the nine up
// to the next row (a clock that stood still and caught up), is not in the
// file. They are laid out over the nine seconds; they used to pass for nine
// seconds of knock-free running on their cell without a word, and the cell
// got timing back. The log is now marked as having estimated times, and
// nothing is restored from it.
func TestRowsThatShareATimeBeforeAHoleInTheClockRestoreNothing(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ra, ca, rb, cb = 5, 4, 12, 12
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction),Wideband Lambda (lambda),Lambda target (lambda),Manifold Absolute Pressure (kPa),Boost target (kPa),Atmospheric Pressure (kPa),Injector duty (%)\r\n")
	row := func(stamp int, r, c int) {
		fmt.Fprintf(&b, "%d,%.0f,%.3f,40,90,0,0,1,0.8,0.8,160,160,100,55\r\n", stamp, base.Y[r], base.X[c])
	}
	for s := 0; s < 300; s++ { // one row a second
		row(s, ra, ca)
	}
	for i := 0; i < 10; i++ { // ten rows while the clock shows 300
		row(300, rb, cb)
	}
	for s := 309; s < 609; s++ { // one row a second again
		row(s, ra, ca)
	}
	l, err := logdata.ParseCSV("drive.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	first, last := l.Time[300], l.Time[309]
	if !l.TimeEstimated && last-first >= 1 {
		t.Errorf("the clock shows 300 s on ten rows in the middle of the recording; they are laid out from %.1f to %.1f s, %.1f s apart, and the log is not marked as having estimated times (notes %q)", first, last, l.Time[301]-l.Time[300], l.Warnings)
	}
	p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New > c.Old {
				t.Errorf("%s gains %.1f° on the cell in row %d, column %d (%s); the times of this log are estimates. \"Nothing restored\": %q", mc.MapID, c.New-c.Old, c.Row, c.Col, c.Reason, findingText(p, "Nothing restored"))
			}
		}
	}
	if why := nothingRestored(t, p); !strings.Contains(why, "estimates") {
		t.Errorf("reason given for restoring nothing: %s", why)
	}
}

// The file of TestKnockRestoreNeedsRealTimesInEveryPartOfALog with its last
// second cut short, as a recording that does not end on the stroke of a
// second is: ten minutes at one row a second on one cell, then ten rows a
// second. The engine is on another cell for the last 22 rows: the ten rows of
// second 603, the ten of second 604 and two rows of second 605. That is 2.2 s
// at the rate the logger was writing, and "Knock-free running needed" is at
// its default of 3 s.
//
// With two rows on its last time the log is not marked, and its rows are
// laid out as the logger wrote them, 0.1 s apart. The last row of the log is
// then no longer than the row before it. It used to be given the usual
// interval of the whole file, one second, although the rows around it are a
// tenth of a second apart: the cell was credited with 3.1 s and got timing
// back. The same with a clock in milliseconds, where no row shares a time.
func TestLastRowOfALogCountsForNoMoreThanTheRowsNextToIt(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ra, ca, rb, cb = 5, 4, 12, 12
	for _, tc := range []struct {
		name  string
		stamp func(sec, part int) string
	}{
		{"a clock in whole seconds", func(sec, part int) string { return fmt.Sprint(sec) }},
		{"a clock in milliseconds", func(sec, part int) string { return fmt.Sprintf("%d.%d00", sec, part) }},
	} {
		var b bytes.Buffer
		b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction),Wideband Lambda (lambda),Lambda target (lambda),Manifold Absolute Pressure (kPa),Boost target (kPa),Atmospheric Pressure (kPa),Injector duty (%)\r\n")
		row := func(sec, part, r, c int) {
			fmt.Fprintf(&b, "%s,%.0f,%.3f,40,90,0,0,1,0.8,0.8,160,160,100,55\r\n", tc.stamp(sec, part), base.Y[r], base.X[c])
		}
		for s := 0; s < 600; s++ { // one row a second
			row(s, 0, ra, ca)
		}
		onB := 0
		for s := 600; s <= 605; s++ { // ten rows a second
			for part := 0; part < 10; part++ {
				if s == 605 && part == 2 {
					break // the recording ends here
				}
				if s >= 603 {
					row(s, part, rb, cb)
					onB++
				} else {
					row(s, part, ra, ca)
				}
			}
		}
		l, err := logdata.ParseCSV("drive.csv", b.Bytes(), logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		n := l.Len()
		opt := restoring()
		p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		for _, mc := range p.Maps {
			for _, c := range mc.Cells {
				if c.Row == rb && c.Col == cb && c.New > c.Old {
					t.Errorf("%s: the engine was on the cell at %.0f rpm and %.2f g/rev for the last %d rows, laid out from %.1f to %.1f s (%.1f s at ten rows a second); with %.0f s of knock-free running needed, %s gains %.1f° there (%s). The log is marked as having estimated times: %v; notes %q",
						tc.name, base.Y[rb], base.X[cb], onB, l.Time[n-onB], l.Time[n-1], float64(onB)*0.1, opt.AdvanceTime, mc.MapID, c.New-c.Old, c.Reason, l.TimeEstimated, l.Warnings)
				}
			}
		}
	}
}
