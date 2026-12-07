package logdata

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startupLog is a log whose first rows hold mark in the time column, as a
// logger may write before its clock has started, followed by rows with a
// time step apart: dates, or elapsed seconds where seconds is set. The time
// column is the second: a line whose first cell begins with "#" is a
// comment line.
func startupLog(mark string, before, after int, step time.Duration, seconds bool) string {
	var b strings.Builder
	if seconds {
		b.WriteString("Engine Speed (rpm),Time (s),Front O2 (V)\n")
	} else {
		b.WriteString("Engine Speed (rpm),Timestamp,Front O2 (V)\n")
	}
	start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	for i := 0; i < before+after; i++ {
		stamp := mark
		if i >= before {
			d := time.Duration(i-before) * step
			if seconds {
				stamp = strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
			} else {
				stamp = start.Add(d).Format("2006-01-02 15:04:05.000")
			}
		}
		fmt.Fprintf(&b, "%d,%s,0.450\n", 2000+i%50, stamp)
	}
	return b.String()
}

// assumedRows lists the rows whose time is an assumption.
func assumedRows(l *Log) []int {
	var out []int
	for i, a := range l.TimeAssumed {
		if a {
			out = append(out, i)
		}
	}
	return out
}

// rowsFrom lists the rows from a to b.
func rowsFrom(a, b int) []int {
	var out []int
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

func sameRows(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A cell that says the row holds no time ("N/A" and the like) is an empty
// cell. 81 of them in front of 80 dated rows 13 hours apart, or 80 elapsed
// times 46,800 s apart, made the whole column unreadable: every row was
// given a time 0.1 s after the one before, and the airflow analysis took
// the 80 trims for eight seconds of running (Codex's comment on issue 12,
// 14:48 UTC). 81 empty cells did not. The times that are read are kept now,
// with a pause between rows 13 hours apart; the 81 rows keep no time of
// their own.
func TestCellsThatSayTheRowHasNoTimeCountAsEmpty(t *testing.T) {
	for _, mark := range []string{"N/A", "n/a", "NA", "#N/A", "-", "--", "null", "None", "NaN", " N/A "} {
		for _, seconds := range []bool{false, true} {
			kind := "dates"
			if seconds {
				kind = "elapsed seconds"
			}
			t.Run(fmt.Sprintf("%q before %s", mark, kind), func(t *testing.T) {
				l := mustParse(t, startupLog(mark, 81, 80, 13*time.Hour, seconds))
				if hasWarning(l, "the time column could not be read") {
					t.Fatalf("the time column was taken to be unreadable: %v", l.Warnings)
				}
				for i := 82; i < 161; i++ {
					if got := l.Time[i] - l.Time[i-1]; !near(got, 46800, 1e-6) {
						t.Fatalf("rows %d and %d are %.3f s apart, want 46,800 s", i-1, i, got)
					}
					if !l.Gap[i] {
						t.Fatalf("no pause before row %d, 13 hours after the row before it", i)
					}
				}
				if !l.TimeEstimated {
					t.Error("81 of 161 rows hold no time, and the times are not marked as estimates")
				}
				if !hasWarning(l, "the time could not be read on 81 of 161 rows") {
					t.Errorf("the notes do not count the rows without a time: %v", l.Warnings)
				}
				if got := assumedRows(l); !sameRows(got, rowsFrom(0, 80)) {
					t.Errorf("rows whose time is an assumption: %v, want rows 0 to 80", got)
				}
			})
		}
	}
	// The note names what the cells hold.
	l := mustParse(t, startupLog("N/A", 81, 80, 13*time.Hour, false))
	if !hasWarning(l, `(for example "N/A")`) {
		t.Errorf("the note does not name the cells: %v", l.Warnings)
	}

	// Cells that hold something else are still unreadable times, and a
	// column in which most of them are is still not read.
	l = mustParse(t, startupLog("x", 81, 80, 13*time.Hour, false))
	if !hasWarning(l, `the time column could not be read: 81 of 161 rows hold neither a number nor a clock time this program knows (for example "x")`) {
		t.Fatalf("81 cells of text in front of 80 dates: %v", l.Warnings)
	}
	if got := assumedRows(l); !sameRows(got, rowsFrom(0, 160)) {
		t.Errorf("a column that cannot be read: rows whose time is an assumption %v, want every row", got)
	}
}

// A zone at the end of a time written with AM or PM is read. A column of
// such times (`2026-12-01 07:00:00.000 AM +09:00`) was taken to be one that
// cannot be read, and its rows to be 0.1 s apart (Codex's comment on issue
// 12, 14:48 UTC).
func TestAZoneBehindAMOrPMIsRead(t *testing.T) {
	for _, tc := range []struct {
		in          string
		tod, offset float64
		date        string
	}{
		{"2026-12-01 07:00:00.000 AM +09:00", 7 * 3600, 9 * 3600, "2026-12-01"},
		{"2026-12-01 07:00:00.000 PM +09:00", 19 * 3600, 9 * 3600, "2026-12-01"},
		{"12/01/2026 12:30:15 AM -0500", 30*60 + 15, -5 * 3600, "12/01/2026"},
		{"7:05:00 P.M. +02", 19*3600 + 5*60, 2 * 3600, ""},
		{"11:59:59.5 PM Z", 23*3600 + 59*60 + 59.5, 0, ""},
	} {
		st, ok := readStamp(tc.in)
		if !ok || !near(st.tod, tc.tod, 1e-9) || !st.zone || st.offset != tc.offset || st.date != tc.date {
			t.Errorf("%q: read as %+v (%v), want %.1f s, zone %+.0f s, date %q", tc.in, st, ok, tc.tod, tc.offset, tc.date)
		}
	}

	var stamps []string
	for i := 0; i < 50; i++ {
		stamps = append(stamps, fmt.Sprintf("2026-12-01 07:00:%06.3f AM +09:00", float64(i)*0.1))
	}
	l := mustParse(t, datedLog(stamps...))
	if l.TimeEstimated || l.TimeAssumed != nil {
		t.Fatalf("times with AM and a zone were not read: estimated %v, notes %v", l.TimeEstimated, l.Warnings)
	}
	if got := l.Time[49]; !near(got, 4.9, 1e-6) {
		t.Errorf("50 rows 0.1 s apart span %.3f s, want 4.9 s", got)
	}
}

// A row whose time is not read from the file, nor worked out between two
// rows whose time is, has a time that is an assumption: rows without a time
// at the start and the end of a log, or next to a row whose time is
// written the other way or a stretch of the owner's list, and every row of
// a log whose time column is missing or cannot be read. Rows without a time
// between two rows with one are not: the time between those two is read.
func TestATimeThatIsNotReadIsAnAssumption(t *testing.T) {
	numbers := func(stamp func(i int) string, n int) string {
		var b strings.Builder
		b.WriteString("Time (s),Engine Speed (rpm),Front O2 (V)\n")
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "%s,%d,0.450\n", stamp(i), 2000+i)
		}
		return b.String()
	}
	tenth := func(i int) string { return strconv.FormatFloat(float64(i)*0.1, 'f', 3, 64) }

	// Rows 0-9, 30-34 and 55-64 without a time.
	l := mustParse(t, numbers(func(i int) string {
		if i < 10 || i >= 30 && i < 35 || i >= 55 {
			return ""
		}
		return tenth(i)
	}, 65))
	want := append(rowsFrom(0, 9), rowsFrom(55, 64)...)
	if got := assumedRows(l); !sameRows(got, want) {
		t.Errorf("rows without a time at the start, in the middle and at the end: assumed %v, want %v", got, want)
	}
	if !near(l.Time[32]-l.Time[29], 0.3, 1e-9) {
		t.Errorf("the rows between two times are not spread between them: %v", l.Time[28:37])
	}

	// A clock time in a column of numbers (row 20) is held; the three rows
	// without a time after it go by row 24 only.
	l = mustParse(t, numbers(func(i int) string {
		switch {
		case i == 20:
			return "12:00:00"
		case i > 20 && i < 24:
			return ""
		}
		return tenth(i)
	}, 44))
	if got := assumedRows(l); !sameRows(got, rowsFrom(20, 23)) {
		t.Errorf("a held row and the rows without a time after it: assumed %v, want rows 20 to 23", got)
	}

	// A stretch of the owner's list (rows 11 to 15 as the list counts
	// them, 10 to 14 here) and two rows without a time after it.
	file := numbers(func(i int) string {
		if i == 15 || i == 16 {
			return ""
		}
		return tenth(i)
	}, 30)
	l, err := ParseCSV("drive.csv", []byte(file), Options{ClockExclusions: clockList(t, file, 30, [2]int{11, 15})})
	if err != nil {
		t.Fatal(err)
	}
	if got := assumedRows(l); !sameRows(got, rowsFrom(10, 16)) {
		t.Errorf("a stretch of the list and the rows without a time after it: assumed %v, want rows 10 to 16", got)
	}

	// A list that names every row of a file: no row has a time.
	l, err = ParseCSV("drive.csv", []byte(file), Options{ClockExclusions: clockList(t, file, 30, [2]int{1, 30})})
	if err != nil {
		t.Fatal(err)
	}
	if got := assumedRows(l); !sameRows(got, rowsFrom(0, 29)) {
		t.Errorf("a list that names every row: assumed %v, want every row", got)
	}

	// No time column, and one that cannot be read.
	for name, csv := range map[string]string{
		"no time column": "Engine Speed (rpm),Front O2 (V)\n2000,0.45\n2010,0.45\n2020,0.45\n",
		"text in it":     numbers(func(int) string { return "soon" }, 3),
		"nothing in it":  numbers(func(int) string { return "" }, 3),
		"only N/A in it": numbers(func(int) string { return "N/A" }, 3),
	} {
		l := mustParse(t, csv)
		if got := assumedRows(l); !sameRows(got, rowsFrom(0, 2)) {
			t.Errorf("%s: assumed %v, want every row", name, got)
		}
	}

	// A log whose every row has a time has none.
	if l := mustParse(t, numbers(tenth, 30)); l.TimeAssumed != nil {
		t.Errorf("a time on every row, and rows are marked as assumed: %v", assumedRows(l))
	}
}

// The rows an analysis keeps when it leaves out the rows without an engine
// channel keep their mark.
func TestEngineRowsKeepTheMarkOfAnAssumedTime(t *testing.T) {
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm),Wideband Lambda (lambda)\n")
	for i := 0; i < 40; i++ {
		stamp, rpm := "", "2500"
		if i >= 10 {
			stamp = strconv.FormatFloat(float64(i)*0.1, 'f', 3, 64)
		}
		if i%2 == 1 {
			rpm = "" // a row of the wideband only
		}
		fmt.Fprintf(&b, "%s,%s,1.00\n", stamp, rpm)
	}
	l := mustParse(t, b.String())
	e, rows := l.EngineRows()
	if rows == nil {
		t.Fatal("no row was left out")
	}
	for k, i := range rows {
		if e.TimeAssumed == nil || e.TimeAssumed[k] != (i < 10) {
			t.Fatalf("row %d of the file (%d of the engine rows): assumed %v, want %v", i, k, e.TimeAssumed != nil && e.TimeAssumed[k], i < 10)
		}
	}
}

// A line that begins with "#" is a comment, among the data rows too: where
// the time is the first column, "#N/A" there takes the whole line out, and
// the notes do not count it (user guide, "Which logs work").
func TestALineThatBeginsWithAHashIsAComment(t *testing.T) {
	l, err := ParseCSV("x.csv", []byte("Time (s),Engine Speed (rpm)\n0.0,1000\n#N/A,1100\n0.2,1200\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rpm := l.Get(RPM); l.Len() != 2 || len(rpm) != 2 || rpm[1] != 1200 || len(l.Warnings) != 0 || l.TimeAssumed != nil {
		t.Errorf("%d rows, engine speed %v, notes %q, assumed %v; want rows 1000 and 1200 and no note", l.Len(), rpm, l.Warnings, l.TimeAssumed)
	}
}
