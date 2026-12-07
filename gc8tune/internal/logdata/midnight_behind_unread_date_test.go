package logdata

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// A clock time can stand behind a date this program cannot read: a date
// with the year last whose day cannot be told from its month (no number
// above 12 in the dates of the file, as on the first eleven days of a
// month), a month written as a word, a year of two digits, or the day of
// the week. Where such a date changes as the clock passes midnight, the time
// of day falls by nearly a day, and that shows that midnight was passed:
// the recording runs on, a tenth of a second from one row to the next, as it
// does without a date and as it did before dates counted. It is not cut in
// two with a gap of unknown length. A new recording would change what the
// analyses do with the log: no wideband column is offered for a log with
// one (server/oxygen.go), and a knock reading after it is compared with
// zero instead of the reading before it (autotune/knock.go).
func TestAClockThatPassesMidnightBehindADateItCannotReadRunsOn(t *testing.T) {
	start := time.Date(2026, 12, 5, 23, 59, 58, 0, time.UTC)
	for _, form := range []struct{ name, layout string }{
		{"month first, twelve-hour clock", "1/2/2006 3:04:05.0 PM"},
		{"day first, 24-hour clock", "02/01/2006 15:04:05.000"},
		{"the month as a word", "Jan 2 2006 15:04:05.000"},
		{"a year of two digits", "02/01/06 15:04:05.000"},
		{"the day of the week", "Mon 15:04:05.000"},
	} {
		var b strings.Builder
		b.WriteString("Timestamp,Engine Speed (rpm),Front O2 (V)\n")
		var first, last string
		for i := 0; i < 40; i++ {
			s := start.Add(time.Duration(i) * 100 * time.Millisecond).Format(form.layout)
			if i == 19 {
				first = s
			}
			if i == 20 {
				last = s
			}
			fmt.Fprintf(&b, "%s,%d,0.450\n", s, 3000+i)
		}
		l, err := ParseCSV("midnight.csv", []byte(b.String()), Options{})
		if err != nil {
			t.Fatal(err)
		}
		var restarts, gaps []int
		for i := 0; i < l.Len(); i++ {
			if l.Restarts(i) {
				restarts = append(restarts, i)
			}
			if l.Gap[i] {
				gaps = append(gaps, i)
			}
		}
		if len(restarts) > 0 || len(gaps) > 0 || len(l.Warnings) > 0 {
			t.Errorf("%s, from %q to %q: new recordings at rows %v, pauses at rows %v, notes %q; the recording runs on past midnight without either",
				form.name, first, last, restarts, gaps, l.Warnings)
		}
		if math.Abs(l.Duration()-3.9) > 1e-6 {
			t.Errorf("%s: the log lasts %.6f s, want 3.9 s", form.name, l.Duration())
		}
	}
}
