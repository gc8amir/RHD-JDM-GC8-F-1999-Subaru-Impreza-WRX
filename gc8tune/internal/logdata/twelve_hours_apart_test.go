package logdata

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// stampedLog reads a log whose time column holds the given stamps.
func stampedLog(t *testing.T, stamps ...string) *Log {
	t.Helper()
	var b strings.Builder
	b.WriteString("Timestamp,Engine Speed (rpm),Front O2 (V)\n")
	for i, s := range stamps {
		fmt.Fprintf(&b, "%s,%d,0.450\n", s, 2000+10*i)
	}
	l, err := ParseCSV("stamped.csv", []byte(b.String()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != len(stamps) {
		t.Fatalf("%d rows read of %d", l.Len(), len(stamps))
	}
	return l
}

// The user guide: "In a log whose time column holds a date the program
// reads, two rows twelve hours or more apart always have a pause between
// them, also in a file of two or three rows". Two rows exactly twelve hours
// apart by their dates and times are twelve hours or more apart, whatever
// the millisecond they were written at. Their times are sums of decimal
// fractions, which can come out a few trillionths of a second short of
// twelve hours.
func TestRowsExactlyTwelveHoursApartAlwaysHaveAPause(t *testing.T) {
	const form = "2006-01-02 15:04:05.000"
	// Two files whose last two rows come out short of twelve hours apart.
	for _, stamps := range [][]string{
		{"2026-12-05 07:00:00.040", "2026-12-05 19:00:00.040"},
		{"2026-12-04 23:59:59.901", "2026-12-05 00:00:00.001", "2026-12-05 12:00:00.001"},
	} {
		l := stampedLog(t, stamps...)
		last := l.Len() - 1
		if !l.Gap[last] {
			t.Errorf("%q: no pause between the last two rows, which their dates and times show to be twelve hours apart: the log has them %.17g s apart, and takes the usual step of the file to be %.17g s",
				stamps, l.Time[last]-l.Time[last-1], l.SampleInterval())
		}
	}

	// The same pair of rows, twelve hours apart, the first of them written
	// in the first second of one of some hours of a day, at each hundredth
	// of that second: alone, behind a row a tenth of a second before the
	// first of them, and behind rows two hours apart. In the last of these
	// the usual step of the file is two hours, and twelve hours do not stand
	// out from it by themselves.
	base := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	missed, tried := 0, 0
	var examples []string
	for _, h := range []int{0, 5, 7, 13} {
		for ms := 0; ms < 1000; ms += 10 {
			a := base.Add(time.Duration(h)*time.Hour + time.Duration(ms)*time.Millisecond)
			b := a.Add(12 * time.Hour)
			for _, stamps := range [][]string{
				{a.Format(form), b.Format(form)},
				{a.Add(-100 * time.Millisecond).Format(form), a.Format(form), b.Format(form)},
				{a.Add(-6 * time.Hour).Format(form), a.Add(-4 * time.Hour).Format(form), a.Add(-2 * time.Hour).Format(form), a.Format(form), b.Format(form)},
			} {
				l := stampedLog(t, stamps...)
				tried++
				last := l.Len() - 1
				if !l.Gap[last] {
					missed++
					if len(examples) < 3 {
						examples = append(examples, fmt.Sprintf("%d rows, %s to %s: %.17g s", len(stamps), stamps[len(stamps)-2], stamps[last], l.Time[last]-l.Time[last-1]))
					}
				}
			}
		}
	}
	if missed > 0 {
		t.Errorf("%d of %d files with two rows exactly twelve hours apart have no pause between them, for example %q", missed, tried, examples)
	}
}
