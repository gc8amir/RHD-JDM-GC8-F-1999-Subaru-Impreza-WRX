package logdata

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// timeColumnLog builds a log of engine speed against a time column written
// cell by cell: 1,000 rpm on the first row that has one and 3,000 rpm from
// the second on.
func timeColumnLog(t *testing.T, heading string, cells []string) *Log {
	t.Helper()
	var b strings.Builder
	b.WriteString(heading + ",Engine Speed (rpm)\n")
	for i, c := range cells {
		rpm := 3000
		if i == 0 {
			rpm = 1000
		}
		fmt.Fprintf(&b, "%s,%d\n", c, rpm)
	}
	l, err := ParseCSV("clock.csv", []byte(b.String()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != len(cells) {
		t.Fatalf("%d rows read of %d", l.Len(), len(cells))
	}
	return l
}

// Two rows twelve hours or more apart have a pause between them whatever
// the time column holds, not only where it holds dates. In a column of
// elapsed seconds whose every step was 13 hours, no step was a pause, and
// engine speed was read off the line between two rows 13 hours apart:
// 2,000 rpm halfway between 1,000 and 3,000 (Codex's comment on issue 12,
// 13:41 UTC). Rows ten to the second keep that reading.
func TestTwelveHoursApartIsAPauseInEveryTimeColumn(t *testing.T) {
	elapsed := func(blank int, step float64, f string) []string {
		var c []string
		for i := 0; i < blank; i++ {
			c = append(c, "")
		}
		for i := 0; i < 5; i++ {
			c = append(c, fmt.Sprintf(f, float64(i)*step))
		}
		return c
	}
	for _, tc := range []struct {
		name, heading string
		cells         []string
		first         int     // the first row with a time
		step          float64 // seconds between two rows with a time
	}{
		{"elapsed seconds, 13 hours apart", "Time (s)", elapsed(0, 46800, "%.3f"), 0, 46800},
		{"elapsed seconds, 13 hours apart, after 26 rows without a time", "Time (s)", elapsed(26, 46800, "%.3f"), 26, 46800},
		{"milliseconds, 13 hours apart", "Time (ms)", elapsed(0, 46800000, "%.0f"), 0, 46800},
		{"elapsed seconds, exactly 12 hours apart", "Time (s)", elapsed(0, 43200, "%.3f"), 0, 43200},
		// A time of day can rise by twelve hours or more only once a day:
		// a fall of more than twelve hours is midnight passed.
		{"time of day, 12.5 hours apart", "Time", []string{"00:00:00.000", "12:30:00.000"}, 0, 45000},
		{"elapsed seconds, ten rows a second", "Time (s)", elapsed(0, 0.1, "%.3f"), 0, 0.1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := timeColumnLog(t, tc.heading, tc.cells)
			pause := tc.step >= 43200
			// Rows without a time in front: one usual step apart. A step of
			// twelve hours is no step of the logging rate, so where every
			// step is one, the usual step is not known and 0.1 s is taken.
			for i := 1; i <= tc.first; i++ {
				if d := l.Time[i] - l.Time[i-1]; math.Abs(d-0.1) > 1e-6 {
					t.Fatalf("row %d without a time is %.3f s after the row before, want 0.1 s", i, d)
				}
			}
			for i := tc.first + 1; i < l.Len(); i++ {
				if d := l.Time[i] - l.Time[i-1]; math.Abs(d-tc.step) > 1e-6 {
					t.Fatalf("row %d is %.3f s after the row before, want %.3f s", i, d, tc.step)
				}
				if l.Gap[i] != pause {
					t.Fatalf("row %d: pause %v, want %v; notes %v", i, l.Gap[i], pause, l.Warnings)
				}
			}
			// What the log reads halfway to the next row: nothing across a
			// pause, the line between the two rows within a recording.
			mid := l.Shifted(RPM, tc.step/2)[tc.first]
			if pause && !math.IsNaN(mid) {
				t.Fatalf("%.0f rpm read halfway across %.0f s", mid, tc.step)
			}
			if !pause && math.Abs(mid-2000) > 0.01 {
				t.Fatalf("halfway between two rows 0.1 s apart: %v rpm, want 2000", mid)
			}
		})
	}
}

// A time column is read the way most of its cells are written, and a row
// written the other way is held: it keeps no time of its own, it lies in a
// pause, and so does the row with a time after it. 26 numbers in front of
// 80 dates 13 hours apart, with or without 26 empty cells between them,
// were read as a column of numbers: the dated rows were given times 0.1 s
// apart (Codex's comment on issue 12, 14:09 UTC). Where the numbers lead,
// the rows with a date were given times in step with the numbers.
func TestRowsWrittenTheOtherWayInATimeColumnAreHeld(t *testing.T) {
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	date := func(n int, step time.Duration) string {
		return start.Add(time.Duration(n) * step).Format("2006-01-02 15:04:05.000")
	}
	num := func(n int) string { return fmt.Sprintf("%.3f", float64(n)*0.1) }
	type run struct {
		kind  byte // 'n' number, 'd' date, 'b' nothing
		count int
		step  time.Duration // between two dates
	}
	for _, tc := range []struct {
		name  string
		runs  []run
		held  string // the note on the held rows
		other byte   // the kind of the held rows
	}{
		{"26 numbers, then 80 dates 13 hours apart", []run{{'n', 26, 0}, {'d', 80, 13 * time.Hour}}, "26 of 106 rows hold a number in a time column read as clock times (for example \"0.000\")", 'n'},
		{"26 numbers, 26 rows without a time, then 80 dates 13 hours apart", []run{{'n', 26, 0}, {'b', 26, 0}, {'d', 80, 13 * time.Hour}}, "26 of 132 rows hold a number in a time column read as clock times", 'n'},
		{"80 numbers, then 26 dates 13 hours apart", []run{{'n', 80, 0}, {'d', 26, 13 * time.Hour}}, "26 of 106 rows hold a clock time in a time column read as numbers (for example \"2026-12-01 08:00:00.000\")", 'd'},
		{"50 dates, a number, 49 dates, ten rows a second", []run{{'d', 50, 100 * time.Millisecond}, {'n', 1, 0}, {'d', 49, 100 * time.Millisecond}}, "1 of 100 rows hold a number in a time column read as clock times", 'n'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cells []string
			var kinds []byte
			dated, counted := 0, 0
			for _, r := range tc.runs {
				for i := 0; i < r.count; i++ {
					switch r.kind {
					case 'n':
						cells = append(cells, num(counted))
						counted++
					case 'd':
						step := r.step
						cells = append(cells, date(dated, step))
						dated++
						if r.step == 100*time.Millisecond && i+1 == r.count {
							dated++ // the row written the other way took one step of the clock
						}
					default:
						cells = append(cells, "")
					}
					kinds = append(kinds, r.kind)
				}
			}
			l := timeColumnLog(t, "Time (s)", cells)
			if !strings.Contains(strings.Join(l.Warnings, "\n"), tc.held) {
				t.Fatalf("no note %q; notes %v", tc.held, l.Warnings)
			}
			if l.TimeEstimated {
				t.Fatalf("times marked as estimates; notes %v", l.Warnings)
			}
			// Rows written the other way are not counted among the rows
			// whose time could not be read; rows that hold nothing are.
			blank := strings.Count(string(kinds), "b")
			notes := strings.Join(l.Warnings, "\n")
			unread := fmt.Sprintf("the time could not be read on %d of %d rows", blank, len(cells))
			if blank > 0 && !strings.Contains(notes, unread) || blank == 0 && strings.Contains(notes, "the time could not be read") {
				t.Fatalf("rows that could not be read: want %q (none where 0); notes %v", unread, l.Warnings)
			}
			last := -1 // the last row with a time of its own
			for i := range cells {
				switch {
				case kinds[i] == tc.other:
					// Held: no time of its own, in a pause, and so is the
					// row with a time after it.
					if !l.Gap[i] {
						t.Fatalf("row %d (%q) is not in a pause", i, cells[i])
					}
					if last >= 0 && l.Time[i] != l.Time[last] {
						t.Fatalf("row %d (%q) was given %.3f s, after %.3f s on row %d", i, cells[i], l.Time[i], l.Time[last], last)
					}
					if i+1 < len(cells) && kinds[i+1] != tc.other && !l.Gap[i+1] {
						t.Fatalf("row %d after the held row %d is not in a pause", i+1, i)
					}
				case kinds[i] == 'd' && last >= 0 && kinds[last] == 'd':
					want := 0.1
					if tc.runs[len(tc.runs)-1].step == 13*time.Hour {
						want = 46800
					}
					if kinds[i-1] == tc.other {
						want *= 2 // across the held row, which took one step
					}
					if d := l.Time[i] - l.Time[last]; math.Abs(d-want) > 1e-6 {
						t.Fatalf("dated row %d is %.3f s after row %d, want %.3f s", i, d, last, want)
					}
					if pause := want >= 43200 || kinds[i-1] == tc.other; l.Gap[i] != pause {
						t.Fatalf("dated row %d: pause %v, want %v", i, l.Gap[i], pause)
					}
					last = i
				case kinds[i] == 'n' && last >= 0 && kinds[last] == 'n':
					if d := l.Time[i] - l.Time[last]; math.Abs(d-0.1) > 1e-6 || l.Gap[i] {
						t.Fatalf("row %d: %.3f s after row %d, pause %v; want 0.1 s and none", i, d, last, l.Gap[i])
					}
					last = i
				default:
					last = i
				}
			}
		})
	}
}

// Rows without a time inside a step of twelve hours or more are not given
// times, in a column of elapsed seconds as in a dated one: they lie in the
// pause. In a column whose usual step is 11 hours, two such rows inside a
// 13-hour step were spread over it.
func TestRowsWithoutATimeInsideATwelveHourStepGetNone(t *testing.T) {
	l := timeColumnLog(t, "Time (s)", []string{"0.000", "39600.000", "79200.000", "", "", "126000.000", "165600.000"})
	for _, i := range []int{3, 4} {
		if !l.Gap[i] || l.Time[i] != l.Time[2] {
			t.Fatalf("row %d without a time: %.0f s, pause %v; want %.0f s and a pause", i, l.Time[i], l.Gap[i], l.Time[2])
		}
	}
	if !l.Gap[5] || math.Abs(l.Time[5]-l.Time[2]-46800) > 1e-6 {
		t.Fatalf("row 5: %.0f s after row 2, pause %v; want 46800 s and a pause", l.Time[5]-l.Time[2], l.Gap[5])
	}
}

// A step of twelve hours or more is a pause also where the usual step of the
// file is long: among rows written two hours apart, one step of 13 hours
// does not stand out by being ten usual steps long, and in a column of
// elapsed seconds it was taken for time the engine ran.
func TestATwelveHourStepAmongLongStepsIsAPause(t *testing.T) {
	l := timeColumnLog(t, "Time (s)", []string{"0.000", "7200.000", "14400.000", "61200.000", "68400.000"})
	if !l.Gap[3] || math.Abs(l.Time[3]-l.Time[2]-46800) > 1e-6 {
		t.Fatalf("row 3: %.0f s after row 2, pause %v; want 46800 s and a pause", l.Time[3]-l.Time[2], l.Gap[3])
	}
}
