package logdata

import (
	"math"
	"testing"
	"time"
)

// A device that does not know the time yet may write a placeholder date,
// such as the start of its clock without a battery (1970-01-01 00:00:00),
// the smallest date of .NET (0001-01-01 00:00:00) or its largest
// (9999-12-31 23:59:59). Such a row lies decades or thousands of years
// from the rows of the recording. A date that jumps by more than 366 days
// from one row to the next is taken for a clock that was set: how long lies
// between the two rows is not known, a new recording starts there, and the
// notes say so. A log of twenty seconds does not last for years, and the
// rows of the recording stay as far apart as their stamps say, to within a
// millionth of a millisecond.
func TestAPlaceholderDateNeitherStretchesTheLogOverYearsNorBlursItsTimes(t *testing.T) {
	const form = "2006-01-02 15:04:05.000"
	at := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	// rows returns the stamps of rows from to to-1 of a recording written
	// ten times a second.
	rows := func(from, to int) []string {
		var s []string
		for i := from; i < to; i++ {
			s = append(s, at.Add(time.Duration(i)*100*time.Millisecond).Format(form))
		}
		return s
	}
	join := func(parts ...[]string) []string {
		var s []string
		for _, p := range parts {
			s = append(s, p...)
		}
		return s
	}
	for _, tc := range []struct {
		name   string
		stamps []string
		odd    int   // the row with the placeholder date
		starts []int // the rows at which a new recording starts
	}{
		{"a first row dated 1970-01-01 00:00:00.000", join([]string{"1970-01-01 00:00:00.000"}, rows(0, 200)), 0, []int{1}},
		{"a first row dated 0001-01-01 00:00:00.000", join([]string{"0001-01-01 00:00:00.000"}, rows(0, 200)), 0, []int{1}},
		{"a first row dated 9999-12-31 23:59:59.000", join([]string{"9999-12-31 23:59:59.000"}, rows(0, 200)), 0, []int{1}},
		{"a row dated 9999-12-31 23:59:59.000 in the middle", join(rows(0, 100), []string{"9999-12-31 23:59:59.000"}, rows(100, 200)), 100, []int{100, 101}},
	} {
		l := stampedLog(t, tc.stamps...)
		if d := l.Duration(); d > 365*86400 {
			t.Errorf("%s: the log lasts %.6g s (%.1f years); the rows of the recording were written over 19.9 s", tc.name, d, d/86400/365.25)
		}
		worst, where := 0.0, 0
		for i := 1; i < l.Len(); i++ {
			if i == tc.odd || i == tc.odd+1 {
				continue // a step to or from the placeholder row
			}
			if e := math.Abs(l.Time[i] - l.Time[i-1] - 0.1); e > worst {
				worst, where = e, i
			}
		}
		if worst > 1e-6 {
			t.Errorf("%s: rows written 0.1 s apart are up to %.3g s more or less than that apart in the log (rows %d and %d: %.17g s); the usual step of the log is taken to be %.17g s",
				tc.name, worst, where-1, where, l.Time[where]-l.Time[where-1], l.SampleInterval())
		}
		var starts []int
		for i := 0; i < l.Len(); i++ {
			if l.Restarts(i) {
				starts = append(starts, i)
			}
		}
		if len(starts) != len(tc.starts) || !hasWarning(l, "jumps by more than 366 days") || len(l.Warnings) != 1 {
			t.Errorf("%s: new recordings start at rows %v, want %v; notes %q", tc.name, starts, tc.starts, l.Warnings)
		}
		for i, r := range tc.starts {
			if i < len(starts) && starts[i] != r {
				t.Errorf("%s: new recordings start at rows %v, want %v", tc.name, starts, tc.starts)
				break
			}
		}
	}

	// In a file of three rows the jump is not taken for the usual step of
	// the file either: the log lasts as long as its rows were written apart.
	l := stampedLog(t, "2026-12-05 12:00:00.000", "9999-12-31 23:59:59.000", "9999-12-31 23:59:59.100")
	if err := timesAre(l, 0, 0.1, 0.2); err != nil {
		t.Errorf("three rows, the last two dated 9999-12-31: %v", err)
	}
	if err := breaksAt(l, true, 1); err != nil {
		t.Errorf("three rows, the last two dated 9999-12-31: %v", err)
	}
}

// Up to 366 days the date is taken as written, forward or back: a log that
// pauses for a year lies a year apart, and a clock set back by a year starts
// the time again, as a clock set back by an hour does. From 367 days on how
// long lies between the two rows is not known.
func TestADateThatJumpsByMoreThanAYearIsAClockThatWasSet(t *testing.T) {
	// 2027-12-06 is 366 days after 2026-12-05, 2027-12-07 is 367 days after.
	l := stampedLog(t, "2026-12-05 12:00:00.000", "2026-12-05 12:00:00.250", "2027-12-06 12:00:00.500", "2027-12-06 12:00:00.750")
	if err := timesAre(l, 0, 0.25, 366*86400+0.5, 366*86400+0.75); err != nil {
		t.Errorf("366 days forward: %v", err)
	}
	if err := breaksAt(l, false, 2); err != nil || len(l.Warnings) != 0 {
		t.Errorf("366 days forward: %v, notes %q", err, l.Warnings)
	}

	l = stampedLog(t, "2027-12-06 12:00:00.000", "2027-12-06 12:00:00.250", "2026-12-05 12:00:00.500", "2026-12-05 12:00:00.750")
	if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
		t.Errorf("366 days back: %v", err)
	}
	if err := breaksAt(l, true, 2); err != nil || !hasWarning(l, "time restarts 1 time(s)") || len(l.Warnings) != 1 {
		t.Errorf("366 days back: %v, notes %q", err, l.Warnings)
	}

	for _, tc := range []struct {
		name   string
		stamps []string
	}{
		{"367 days forward", []string{"2026-12-05 12:00:00.000", "2026-12-05 12:00:00.250", "2027-12-07 12:00:00.500", "2027-12-07 12:00:00.750"}},
		{"367 days back", []string{"2027-12-07 12:00:00.000", "2027-12-07 12:00:00.250", "2026-12-05 12:00:00.500", "2026-12-05 12:00:00.750"}},
	} {
		l := stampedLog(t, tc.stamps...)
		if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if err := breaksAt(l, true, 2); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		want := `jumps by more than 366 days 1 time(s) (for example from "` + tc.stamps[1][:10] + `" to "` + tc.stamps[2][:10] + `")`
		if len(l.Warnings) != 1 || !hasWarning(l, want) || !hasWarning(l, "has a gap at each such place") {
			t.Errorf("%s: notes %q, want one that says %q", tc.name, l.Warnings, want)
		}
	}
}
