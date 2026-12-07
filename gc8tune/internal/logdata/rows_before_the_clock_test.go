package logdata

import (
	"fmt"
	"testing"
)

// Rows with nothing in the time column, as a logger writes them before its
// clock has started, do not count against the times that follow them. The
// importer decides whether a column holds clock times from its first rows;
// rows without a time took part in that vote, and 26 of them in front of 24
// dated rows were enough to throw every date of the file away: the rows were
// then taken to be 0.1 s apart. Found by Codex (companion repository, issue
// 12, `TestPeerDatedRowsAfterLoggerClockStarts`).

// rowsAfterTheClockStarts is a log of blank rows without a time, then 30
// rows a second apart on 5 December and 30 more from the same time of day
// on 6 December.
func rowsAfterTheClockStarts(blank int) string {
	var stamps []string
	for i := 0; i < blank; i++ {
		stamps = append(stamps, "")
	}
	for _, day := range []int{5, 6} {
		for s := 0; s < 30; s++ {
			stamps = append(stamps, fmt.Sprintf("2026-12-%02d 12:00:%02d.000", day, s))
		}
	}
	return datedLog(stamps...)
}

func TestDatedRowsAfterRowsWithoutATimeKeepTheirDates(t *testing.T) {
	for _, blank := range []int{0, 5, 26, 49} {
		t.Run(fmt.Sprintf("%d rows without a time", blank), func(t *testing.T) {
			l := mustParse(t, rowsAfterTheClockStarts(blank))
			last, first := blank+29, blank+30 // the last row of the 5th, the first of the 6th
			if l.TimeEstimated {
				t.Fatalf("the times were taken for estimates: %v", l.Warnings)
			}
			if got := l.Time[first] - l.Time[last]; !near(got, 86371, 1e-6) {
				t.Errorf("the last row of one day and the first of the next are %.3f s apart, want 86371 s", got)
			}
			if !l.Gap[first] {
				t.Error("no gap between two rows almost a day apart")
			}
			if got := l.Time[blank+29] - l.Time[blank]; !near(got, 29, 1e-6) {
				t.Errorf("the 30 rows of the first day span %.3f s, want 29 s", got)
			}
			if blank > 0 && !hasWarning(l, fmt.Sprintf("the time could not be read on %d of %d rows", blank, blank+60)) {
				t.Errorf("the notes do not count the rows without a time: %v", l.Warnings)
			}
		})
	}
}

// blankThenDated is a log of blank rows without a time, then dated rows a
// second apart from noon on 5 December, and after them, where pause is
// set, as many again from the same time of day on 6 December.
func blankThenDated(blank, dated int, pause bool) string {
	var b []string
	for i := 0; i < blank; i++ {
		b = append(b, "")
	}
	days := []int{5}
	if pause {
		days = append(days, 6)
	}
	for _, day := range days {
		for s := 0; s < dated; s++ {
			b = append(b, fmt.Sprintf("2026-12-%02d 12:%02d:%02d.000", day, s/60, s%60))
		}
	}
	return datedLog(b...)
}

// More rows without a time than with one: the times that are there are
// still read, and a pause between them is still seen. The rows without one
// in front of them are given times in step with them, and the notes count
// those. As most of the times of the log are then guesses, the log is
// marked as having estimated times.
func TestMostRowsWithoutATimeLeaveTheOthersTheirTimes(t *testing.T) {
	l := mustParse(t, blankThenDated(60, 20, true))
	if !l.TimeEstimated {
		t.Errorf("60 of 100 rows without a time, and the times are not marked as estimates: %v", l.Warnings)
	}
	if got := l.Time[79] - l.Time[60]; !near(got, 19, 1e-6) {
		t.Errorf("the 20 rows of 5 December span %.3f s, want 19 s", got)
	}
	if got := l.Time[80] - l.Time[79]; !near(got, 86381, 1e-6) || !l.Gap[80] {
		t.Errorf("the last row of 5 December and the first of 6 December are %.3f s apart (gap %v), want 86381 s and a gap", got, l.Gap[80])
	}
	if got := l.Time[60] - l.Time[0]; !near(got, 60, 1e-6) {
		t.Errorf("the 60 rows in front of them span %.3f s, want 60 s (one second a row, as the rows after them)", got)
	}
	if !hasWarning(l, "the time could not be read on 60 of 100 rows") || !hasWarning(l, "marked as estimates") {
		t.Errorf("the notes do not count the rows without a time or do not say that the times are estimates: %v", l.Warnings)
	}
}

// Half of the rows without a time is not more than half: the log keeps its
// times as read and filled, and is not marked.
func TestHalfOfTheRowsWithoutATimeLeaveTheTimesMeasured(t *testing.T) {
	l := mustParse(t, blankThenDated(50, 25, true))
	if l.TimeEstimated || hasWarning(l, "marked as estimates") {
		t.Errorf("50 of 100 rows without a time, and the times are marked as estimates: %v", l.Warnings)
	}
	if !hasWarning(l, "the time could not be read on 50 of 100 rows") {
		t.Errorf("the notes do not count the rows without a time: %v", l.Warnings)
	}
}

// Where most of the rows that hold something in the time column hold
// something the program cannot read, the column cannot be read, also when
// the rows that hold nothing there are many: the times that are read
// cannot be told from a misreading then. Here 40 of the 70 rows that hold
// something cannot be read; they are fewer than half of all 130 rows.
func TestMostFilledTimeCellsUnreadableLeaveTheColumnUnread(t *testing.T) {
	var b []string
	for i := 0; i < 60; i++ {
		b = append(b, "")
	}
	for s := 0; s < 30; s++ {
		b = append(b, fmt.Sprintf("2026-12-05 12:00:%02d.000", s))
	}
	for i := 0; i < 40; i++ {
		b = append(b, "--:--:--")
	}
	l := mustParse(t, datedLog(b...))
	if !l.TimeEstimated || !hasWarning(l, "the time column could not be read: 100 of 130 rows") || !near(l.Time[129], 12.9, 1e-9) {
		t.Errorf("estimated %v, last row at %.2f s, notes %v; want the column not read and the rows 0.1 s apart", l.TimeEstimated, l.Time[129], l.Warnings)
	}
}

// A column of which no row holds a time the program knows is still a
// column that cannot be read, also where most of its rows are empty.
func TestATimeColumnWithOnlyEmptyAndUnknownCellsCannotBeRead(t *testing.T) {
	var b []string
	for i := 0; i < 60; i++ {
		b = append(b, "")
	}
	for i := 0; i < 40; i++ {
		b = append(b, fmt.Sprintf("sample %d", i))
	}
	l := mustParse(t, datedLog(b...))
	if !l.TimeEstimated || !hasWarning(l, "time column could not be read") || !near(l.Time[99], 9.9, 1e-9) {
		t.Errorf("estimated %v, last row at %.2f s, notes %v; want the column not read and the rows 0.1 s apart", l.TimeEstimated, l.Time[99], l.Warnings)
	}
}
