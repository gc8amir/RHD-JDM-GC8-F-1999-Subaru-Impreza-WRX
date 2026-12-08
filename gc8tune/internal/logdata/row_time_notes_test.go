package logdata

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The notes of a file in this program's own layout say which rows its
// "Row time provenance" column marks, and how many of them are held.
func TestTheNotesSayWhichRowsTheRowTimeColumnMarks(t *testing.T) {
	const head = "Time (s),Engine speed (rpm)," + rowTimeColumn + "\n"
	note := func(l *Log) string {
		for _, w := range l.Warnings {
			if strings.Contains(w, fmt.Sprintf("The column %q marks", rowTimeColumn)) {
				return w
			}
		}
		return ""
	}
	// One row assumed, then two held: three marked, two of them held.
	l := mustParse(t, head+"0,1000,0\n0.1,1001,1\n0.1,1002,2\n0.1,1003,2\n0.4,1004,0\n0.5,1005,0\n")
	if got := note(l); !strings.Contains(got, "marks 3 of the 6 rows") || !strings.Contains(got, "2 of them are held") {
		t.Fatalf("note %q; notes %q", got, l.Warnings)
	}
	// Assumed and none held: nothing is said of holding.
	l = mustParse(t, head+"0,1000,1\n0.1,1001,0\n0.2,1002,0\n")
	if got := note(l); !strings.Contains(got, "marks 1 of the 3 rows") || strings.Contains(got, "held") {
		t.Fatalf("note %q; notes %q", got, l.Warnings)
	}
	// Every row 0, or no such column: no note.
	for _, data := range []string{head + "0,1000,0\n0.1,1001,0\n", "Time (s),Engine speed (rpm)\n0,1000\n0.1,1001\n"} {
		if got := note(mustParse(t, data)); got != "" {
			t.Fatalf("note %q for %q", got, data)
		}
	}
}

// The note on the limit on values counts the columns the limit counts: in a
// file with a "Row time provenance" column, not the time column and the
// columns that mark rows, which it names.
func TestTheCellLimitNoteCountsTheColumnsItCounts(t *testing.T) {
	old := maxCells
	maxCells = 12
	defer func() { maxCells = old }()
	for _, tc := range []struct {
		head, tail, want string
		rows             int
	}{
		// Five columns, three not counted: two count, so six rows fit.
		{"Time (s),Engine speed (rpm),Coolant temperature (C)," + rowTimeColumn + "," + GapColumn, ",0,0", `only the first 6 rows were read: with 2 columns besides these 3: "Time (s)", "Row time provenance", "Link lost before this row", the file holds more values than this program keeps from one log (12)`, 6},
		// Without that column every column counts: four rows of three fit.
		{"Time (s),Engine speed (rpm),Coolant temperature (C)", "", "only the first 4 rows were read: with 3 columns the file holds more values than this program keeps from one log (12)", 4},
	} {
		var b strings.Builder
		b.WriteString(tc.head + "\n")
		for i := 0; i < 10; i++ {
			fmt.Fprintf(&b, "%.1f,%d,90%s\n", float64(i)*0.1, 1000+i, tc.tail)
		}
		l := mustParse(t, b.String())
		if l.Len() != tc.rows || !slices.ContainsFunc(l.Warnings, func(w string) bool { return strings.HasPrefix(w, tc.want) }) {
			t.Fatalf("%s: rows %d, notes %q", tc.head, l.Len(), l.Warnings)
		}
	}
}
