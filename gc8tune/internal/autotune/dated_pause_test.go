package autotune

import (
	"testing"
)

// The safety notes: "In such a log two rows twelve hours or more apart have
// a pause between them. The time across a pause is not time the engine ran
// and not time in which throttle and airflow were steady". A handful of rows
// stands for about as long as the rows were written apart, not for hours:
// where the last two rows are exactly twelve hours apart, and where rows
// whose time cannot be read lie in a pause of a day.
func TestHoursBetweenDatedRowsAreNotTimeTheEngineRan(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stamps []string
	}{
		{"three rows, the last two exactly twelve hours apart", []string{"2026-12-04 23:59:59.901", "2026-12-05 00:00:00.001", "2026-12-05 12:00:00.001"}},
		{"five rows, the last a day after the second, two rows without a time between them", []string{"2026-12-05 12:00:00.000", "2026-12-06 12:00:00.000", "--", "--", "2026-12-07 12:00:00.000"}},
	} {
		l := datedDrive(t, tc.stamps...)
		pr := prepare(l, 1e9, 1e9)
		total := 0.0
		for _, d := range pr.dt {
			total += d
		}
		if total > 1 {
			t.Errorf("%s: the %d rows stand for %.0f s of running (%v)", tc.name, l.Len(), total, pr.dt)
		}
		last := l.Len() - 1
		if pr.quiet[last] > 1 {
			t.Errorf("%s: on the last row, throttle and airflow count as steady for %.0f s", tc.name, pr.quiet[last])
		}
	}
}
