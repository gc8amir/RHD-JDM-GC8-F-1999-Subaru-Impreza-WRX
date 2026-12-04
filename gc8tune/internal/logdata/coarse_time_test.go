package logdata

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// stamped builds a log of n rows whose time column is whatever stamp gives.
func stamped(t *testing.T, n int, stamp func(i int) string) *Log {
	t.Helper()
	var b strings.Builder
	b.WriteString("Time,Engine Speed (rpm),Throttle Opening Angle (%)\r\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "%s,%d,%d\r\n", stamp(i), 2000+i, 20+i%5)
	}
	l, err := ParseCSV("drive.csv", []byte(b.String()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func coarseNote(l *Log) string {
	for _, w := range l.Warnings {
		if strings.Contains(w, "coarser than the logging rate") {
			return w
		}
	}
	return ""
}

// A clock that counts whole seconds, written ten times a second. Every row
// used to count for a whole second: twenty seconds of driving were taken for
// three minutes of evidence. The rows of one second are now spread over that
// second, the log says so, and it is marked as having estimated times.
func TestTimeColumnCoarserThanTheLoggingRate(t *testing.T) {
	const n = 200
	for _, tc := range []struct {
		name  string
		stamp func(i int) string
	}{
		{"whole seconds as a number", func(i int) string { return fmt.Sprint(i / 10) }},
		{"whole seconds, 12-hour clock", func(i int) string { return fmt.Sprintf("7/4/2026 3:30:%02d PM", 20+i/10) }},
		{"whole seconds, 24-hour clock", func(i int) string { return fmt.Sprintf("15:30:%02d", 20+i/10) }},
		{"milliseconds in steps of a second", func(i int) string { return fmt.Sprint(1000 * (i / 10)) }},
	} {
		l := stamped(t, n, tc.stamp)
		if !l.TimeEstimated || coarseNote(l) == "" {
			t.Errorf("%s: not reported (estimated %v, notes %q)", tc.name, l.TimeEstimated, l.Warnings)
		}
		if d := l.Duration(); math.Abs(d-19.9) > 0.15 {
			t.Errorf("%s: %d rows at ten a second last %.2f s", tc.name, n, d)
		}
		if s := l.SampleInterval(); math.Abs(s-0.1) > 0.005 {
			t.Errorf("%s: rows are %.3f s apart, want 0.1", tc.name, s)
		}
		for i := 1; i < n; i++ {
			if l.Gap[i] || !(l.Time[i] > l.Time[i-1]) {
				t.Errorf("%s: row %d: time %v after %v, gap %v", tc.name, i, l.Time[i], l.Time[i-1], l.Gap[i])
				break
			}
		}
		// A rate of change can be worked out again on every row inside.
		missing := 0
		for i, r := range l.Rate(RPM) {
			if i > 0 && i < n-1 && math.IsNaN(r) {
				missing++
			}
		}
		if missing > 0 {
			t.Errorf("%s: no rate of change on %d rows", tc.name, missing)
		}
	}
}

// The recording rarely starts on the stroke of a second: the first stamp is
// cut short. Its rows end where the next stamp begins, at the pace of the
// complete ones; the rows of the last stamp run on from it at that pace.
func TestCoarseTimeColumnWithPartStampsAtTheEnds(t *testing.T) {
	// 4 rows in the first second, 10 in each of the next five, 3 in the last.
	l := stamped(t, 57, func(i int) string { return fmt.Sprint(20 + (i+6)/10) })
	if !l.TimeEstimated {
		t.Fatalf("not marked: %q", l.Warnings)
	}
	for i := 1; i < l.Len(); i++ {
		if d := l.Time[i] - l.Time[i-1]; math.Abs(d-0.1) > 1e-9 {
			t.Fatalf("row %d is %.4f s after the row before, want 0.1 throughout; times %v", i, d, l.Time)
		}
	}
	if l.Time[0] != 0 {
		t.Errorf("the first row is at %v", l.Time[0])
	}
}

// Hours and minutes only (what a spreadsheet writes when a log with a date
// and time is saved again). With two stamps, both cut short, how far apart
// the rows are cannot be told from the column: the log says that its layout
// there is a guess.
func TestTimeColumnInMinutes(t *testing.T) {
	l := stamped(t, 200, func(i int) string { return fmt.Sprintf("7/4/2026 3:%02d PM", 30+i/100) })
	note := coarseNote(l)
	if !l.TimeEstimated || !strings.Contains(note, "guess") {
		t.Errorf("estimated %v, notes %q", l.TimeEstimated, l.Warnings)
	}
	if d := l.Duration(); d > 120 {
		t.Errorf("two minutes on the clock became %.0f s", d)
	}
	for i := 1; i < l.Len(); i++ {
		if !(l.Time[i] > l.Time[i-1]) {
			t.Fatalf("row %d: time %v after %v", i, l.Time[i], l.Time[i-1])
		}
	}
	// One stamp for the whole file: nothing to go by at all.
	l = stamped(t, 50, func(i int) string { return "7/4/2026 3:30 PM" })
	if !l.TimeEstimated || len(l.Warnings) == 0 {
		t.Errorf("one stamp for every row: estimated %v, notes %q", l.TimeEstimated, l.Warnings)
	}
}

// A time column that changes on every row is left exactly as it is, and so
// is one in which a stamp repeats now and then.
func TestFineTimeColumnIsLeftAlone(t *testing.T) {
	l := stamped(t, 200, func(i int) string { return fmt.Sprintf("7/4/2026 3:30:%04.1f PM", 20+float64(i)*0.1) })
	if l.TimeEstimated || len(l.Warnings) != 0 {
		t.Errorf("tenths of a second: estimated %v, notes %q", l.TimeEstimated, l.Warnings)
	}
	for i := 0; i < l.Len(); i++ {
		if math.Abs(l.Time[i]-0.1*float64(i)) > 1e-6 {
			t.Fatalf("row %d is at %v", i, l.Time[i])
		}
	}
	// Rows 50 and 120 repeat the stamp of the row before.
	l = stamped(t, 200, func(i int) string {
		if i == 50 || i == 120 {
			i--
		}
		return fmt.Sprintf("%.1f", 0.1*float64(i))
	})
	if l.TimeEstimated || coarseNote(l) != "" {
		t.Errorf("two repeated stamps in 200 rows: estimated %v, notes %q", l.TimeEstimated, l.Warnings)
	}
	for i := 1; i < l.Len(); i++ {
		if !(l.Time[i] > l.Time[i-1]) || l.Time[i]-l.Time[i-1] > 0.11 {
			t.Fatalf("row %d: time %v after %v", i, l.Time[i], l.Time[i-1])
		}
	}
	if d := l.Duration(); math.Abs(d-19.9) > 1e-6 {
		t.Errorf("duration %v", d)
	}
}

// A pause in a recording with a coarse clock is still a pause.
func TestCoarseTimeColumnKeepsAPause(t *testing.T) {
	l := stamped(t, 200, func(i int) string {
		s := i / 10
		if i >= 100 {
			s += 60
		}
		return fmt.Sprint(s)
	})
	if !l.TimeEstimated {
		t.Fatalf("not marked: %q", l.Warnings)
	}
	gaps := 0
	for i := 1; i < l.Len(); i++ {
		if l.Gap[i] {
			gaps++
			if i != 100 {
				t.Errorf("a pause is marked at row %d", i)
			}
		}
		if l.Time[i] < l.Time[i-1] {
			t.Fatalf("time runs backwards at row %d", i)
		}
	}
	if gaps != 1 {
		t.Errorf("%d pauses marked, want 1", gaps)
	}
	if d := l.Time[100] - l.Time[99]; d < 55 || d > 65 {
		t.Errorf("the pause lasts %.1f s, want about 60", d)
	}
}

// A file without a time column, or with one that cannot be read, is marked
// the same way: its times are an assumption.
func TestAssumedTimesAreMarked(t *testing.T) {
	l, err := ParseCSV("no-time.csv", []byte("Engine Speed (rpm),Throttle Opening Angle (%)\r\n2000,20\r\n2010,21\r\n2020,22\r\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !l.TimeEstimated {
		t.Errorf("no time column: not marked (%q)", l.Warnings)
	}
	l = stamped(t, 20, func(i int) string { return "noon" })
	if !l.TimeEstimated {
		t.Errorf("unreadable time column: not marked (%q)", l.Warnings)
	}
}

// Two recordings in one file: the row at which the second begins is marked,
// because how long lies between the two is not known. A pause in one
// recording is not marked that way: the clock says how long it lasted.
func TestNewRecordingInTheSameFileIsMarked(t *testing.T) {
	two := stamped(t, 300, func(i int) string { return fmt.Sprintf("%.1f", float64(i%150)*0.1) })
	if !hasWarning(two, "restarts 1 time") {
		t.Fatalf("notes: %q", two.Warnings)
	}
	for i := 0; i < two.Len(); i++ {
		if two.Restarts(i) != (i == 150) {
			t.Errorf("row %d: marked as the start of a new recording: %v", i, two.Restarts(i))
		}
	}
	if !two.Gap[150] {
		t.Error("the row at which the second recording begins is not a break")
	}
	if two.Restarts(-1) || two.Restarts(two.Len()) {
		t.Error("rows outside the log are marked")
	}

	paused := stamped(t, 300, func(i int) string {
		if i >= 150 {
			return fmt.Sprintf("%.1f", float64(i)*0.1+30)
		}
		return fmt.Sprintf("%.1f", float64(i)*0.1)
	})
	if !paused.Gap[150] {
		t.Error("a pause of 30 s is not a break")
	}
	for i := 0; i < paused.Len(); i++ {
		if paused.Restarts(i) {
			t.Errorf("row %d of a recording that only paused is marked as a new recording", i)
		}
	}
}
