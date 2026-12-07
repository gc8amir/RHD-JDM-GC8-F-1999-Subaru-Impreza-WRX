package logdata

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Tests for a date in the time column. A logger can write the local date
// and time of each row and nothing else, as the CSV export of the PROTOCOL
// app does: a column "Timestamp" that holds "2026-12-05 23:59:59.900", with
// no zone. The importer read such a column by its time of day alone. Two
// rows a day and a quarter of a second apart came out a quarter of a second
// apart, as one recording that ran on, with the clock taken as measured.

// datedLog is a log in that layout: the stamps given, an engine speed that
// rises by 10 rpm a row and a front oxygen sensor voltage.
func datedLog(stamps ...string) string {
	var b strings.Builder
	b.WriteString("Timestamp,Engine Speed (rpm),Front O2 (V)\n")
	for i, s := range stamps {
		fmt.Fprintf(&b, "%s,%d,0.450\n", s, 2000+10*i)
	}
	return b.String()
}

// timesAre reports the first row whose time is not the one wanted.
func timesAre(l *Log, want ...float64) error {
	if l.Len() != len(want) {
		return fmt.Errorf("%d rows, want %d", l.Len(), len(want))
	}
	for i, w := range want {
		if !near(l.Time[i], w, 1e-6) {
			return fmt.Errorf("row %d is at %.6f s, want %.6f s (times %v)", i, l.Time[i], w, l.Time)
		}
	}
	return nil
}

// breaksAt reports whether the log has a gap before exactly the rows named,
// and whether those gaps are the starts of new recordings or pauses.
func breaksAt(l *Log, restart bool, rows ...int) error {
	want := map[int]bool{}
	for _, r := range rows {
		want[r] = true
	}
	for i := range l.Gap {
		if l.Gap[i] != want[i] {
			return fmt.Errorf("row %d: gap %v, want %v (gaps %v)", i, l.Gap[i], want[i], l.Gap)
		}
		if l.Restarts(i) != (want[i] && restart) {
			return fmt.Errorf("row %d: marked as the start of a new recording: %v, want %v", i, l.Restarts(i), want[i] && restart)
		}
	}
	return nil
}

// Two rows a day and 250 ms apart, in every form of a date this program
// reads. The day is in the time of the log, and it is a pause: nothing is
// worked out across it, and it is not a step of the logging rate. That
// holds in a file of two rows, where so long a step is itself the usual
// step of the file.
func TestRowsADayApartByTheirDatesAreADayApart(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stamps []string
		want   float64
	}{
		{"date and time as the logger app writes them", []string{"2026-12-05 12:00:00.000", "2026-12-06 12:00:00.250"}, 86400.25},
		{"a T between date and time", []string{"2026-12-05T12:00:00.000", "2026-12-06T12:00:00.250"}, 86400.25},
		{"slashes in the date", []string{"2026/12/05 12:00:00.000", "2026/12/06 12:00:00.250"}, 86400.25},
		{"points in the date", []string{"2026.12.05 12:00:00.000", "2026.12.06 12:00:00.250"}, 86400.25},
		{"no fraction of a second", []string{"2026-12-05 12:00:00", "2026-12-06 12:00:00"}, 86400},
		{"a comma before the fraction", []string{`"2026-12-05 12:00:00,000"`, `"2026-12-06 12:00:00,250"`}, 86400.25},
		{"no leading zeros", []string{"2026-7-4 12:00:00.000", "2026-7-5 12:00:00.250"}, 86400.25},
		{"the end of a month", []string{"2026-02-28 12:00:00.000", "2026-03-01 12:00:00.250"}, 86400.25},
		{"the end of a year", []string{"2026-12-31 12:00:00.000", "2027-01-01 12:00:00.250"}, 86400.25},
		{"the 29th of February in a leap year", []string{"2028-02-28 12:00:00.000", "2028-03-01 12:00:00.250"}, 2*86400 + 0.25},
		{"a week", []string{"2026-12-05 12:00:00.000", "2026-12-12 12:00:00.250"}, 7*86400 + 0.25},
		{"the year last, the day shown by a number above 12", []string{"25/12/2026 12:00:00.000", "26/12/2026 12:00:00.250"}, 86400.25},
		{"the year last, month first, a twelve-hour clock", []string{"12/25/2026 1:00:00.000 PM", "12/26/2026 1:00:00.250 PM"}, 86400.25},
	} {
		l := mustParse(t, datedLog(tc.stamps...))
		if err := timesAre(l, 0, tc.want); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if err := breaksAt(l, false, 1); err != nil {
			t.Errorf("%s: the day between the two rows is not a pause: %v", tc.name, err)
		}
		if l.TimeEstimated || len(l.Warnings) != 0 {
			t.Errorf("%s: estimated %v, notes %q; the dates say how far apart the rows are", tc.name, l.TimeEstimated, l.Warnings)
		}
		for i, r := range l.Rate(RPM) {
			if !math.IsNaN(r) {
				t.Errorf("%s: row %d: engine speed changes by %v rpm/s, worked out across the day", tc.name, i, r)
			}
		}
		if step := l.SampleInterval(); step != 0 {
			t.Errorf("%s: the log is taken to be written every %v s", tc.name, step)
		}
	}
}

// The same in files with more rows. In three rows the day is still the
// usual step of the file, by the way that step is found; from four rows on
// it stands out by itself. Half a day is where the dates alone make a
// pause.
func TestALongStepShownByTheDatesIsAPauseInAFileOfAnyLength(t *testing.T) {
	l := mustParse(t, datedLog("2026-12-05 12:00:00.000", "2026-12-05 12:00:00.250", "2026-12-06 12:00:00.500"))
	if err := timesAre(l, 0, 0.25, 86400.5); err != nil {
		t.Errorf("three rows: %v", err)
	}
	if err := breaksAt(l, false, 2); err != nil {
		t.Errorf("three rows: %v", err)
	}

	// Twenty rows a quarter of a second apart on each of two days.
	var stamps []string
	for day := 5; day <= 6; day++ {
		for i := 0; i < 20; i++ {
			stamps = append(stamps, fmt.Sprintf("2026-12-%02d 12:00:%06.3f", day, float64(i)*0.25))
		}
	}
	l = mustParse(t, datedLog(stamps...))
	if err := breaksAt(l, false, 20); err != nil {
		t.Errorf("two days of twenty rows: %v", err)
	}
	if !near(l.Time[20]-l.Time[19], 86400-19*0.25, 1e-6) || !near(l.Duration(), 86400+19*0.25, 1e-6) {
		t.Errorf("two days of twenty rows: the second day starts %.3f s after the last row of the first, and the log lasts %.3f s", l.Time[20]-l.Time[19], l.Duration())
	}
	if !near(l.SampleInterval(), 0.25, 1e-6) || l.TimeEstimated || len(l.Warnings) != 0 {
		t.Errorf("two days of twenty rows: written every %v s, estimated %v, notes %q", l.SampleInterval(), l.TimeEstimated, l.Warnings)
	}

	// Twelve hours, to the second, in a file of two rows.
	l = mustParse(t, datedLog("2026-12-05 12:00:00.000", "2026-12-06 00:00:00.000"))
	if err := timesAre(l, 0, 43200); err != nil {
		t.Errorf("twelve hours: %v", err)
	}
	if err := breaksAt(l, false, 1); err != nil {
		t.Errorf("twelve hours: %v", err)
	}
}

// A clock with a date that passes midnight runs on: the rows are as far
// apart as their dates and times say, with no gap. The rest of the file is
// read as it is: an empty field stays empty, the voltage stays a voltage,
// and the log still names the bytes it was read from.
func TestADatedClockRunsOnPastMidnight(t *testing.T) {
	for _, tc := range []struct{ name, first, second, third string }{
		{"date and time as the logger app writes them", "2026-12-05 23:59:59.900", "2026-12-06 00:00:00.150", "2026-12-06 00:00:00.650"},
		{"a T between date and time", "2026-12-05T23:59:59.900", "2026-12-06T00:00:00.150", "2026-12-06T00:00:00.650"},
		{"slashes in the date", "2026/12/05 23:59:59.900", "2026/12/06 00:00:00.150", "2026/12/06 00:00:00.650"},
		{"a zone at the end", "2026-12-05T23:59:59.900Z", "2026-12-06T00:00:00.150Z", "2026-12-06T00:00:00.650Z"},
		{"the turn of the year", "2026-12-31 23:59:59.900", "2027-01-01 00:00:00.150", "2027-01-01 00:00:00.650"},
	} {
		file := "Timestamp,Engine Speed (rpm),Front O2 (V)\n" +
			tc.first + ",2000,0.450\n" +
			tc.second + ",2010,\n" +
			tc.third + ",2020,0.470\n"
		l := mustParse(t, file)
		if err := timesAre(l, 0, 0.25, 0.75); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if err := breaksAt(l, false); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if l.TimeEstimated || len(l.Warnings) != 0 {
			t.Errorf("%s: estimated %v, notes %q", tc.name, l.TimeEstimated, l.Warnings)
		}
		o2 := l.Channel(O2Front)
		if o2 == nil || o2.Units != "V" || o2.SrcUnits != "V" || len(o2.Data) != 3 || o2.Data[0] != 0.45 || !math.IsNaN(o2.Data[1]) || o2.Data[2] != 0.47 {
			t.Errorf("%s: the front oxygen sensor voltage was read as %+v", tc.name, o2)
		}
		if rpm := l.Get(RPM); len(rpm) != 3 || rpm[0] != 2000 || rpm[1] != 2010 || rpm[2] != 2020 {
			t.Errorf("%s: engine speed %v", tc.name, rpm)
		}
		if want := fmt.Sprintf("%x", sha256.Sum256([]byte(file))); l.SourceSHA != want {
			t.Errorf("%s: the log names %s as its source, the file is %s", tc.name, l.SourceSHA, want)
		}
	}
}

// A clock without a date reads as it did before dates counted, to the last
// digit: a fall of more than twelve hours is midnight, a smaller one a time
// that starts again, and a whole day between two rows cannot be seen.
func TestAClockWithoutADateReadsAsBefore(t *testing.T) {
	// Midnight. The times are those of the rule as it always was: the time
	// of day, a day added from midnight on, less the time of the first row.
	stamps := []string{"23:59:59.700", "23:59:59.800", "23:59:59.900", "00:00:00.000", "00:00:00.100", "00:00:00.200"}
	tod := []float64{86399.7, 86399.8, 86399.9, 0, 0.1, 0.2}
	l := mustParse(t, datedLog(stamps...))
	for i := range tod {
		day := 0.0
		if i >= 3 {
			day = 86400
		}
		if want := tod[i] + day - tod[0]; l.Time[i] != want {
			t.Errorf("midnight: row %d is at %v s, want exactly %v s", i, l.Time[i], want)
		}
	}
	if err := breaksAt(l, false); err != nil {
		t.Errorf("midnight: %v", err)
	}
	if l.TimeEstimated || len(l.Warnings) != 0 {
		t.Errorf("midnight: estimated %v, notes %q", l.TimeEstimated, l.Warnings)
	}

	// Midnight on a twelve-hour clock, and with a zone that stays the same.
	// The times wanted are worked out as above, by the same steps as the
	// importer takes, so that the last digit is the same.
	tod = []float64{86399.8, 86399.9, 0, 0.1}
	for _, stamps := range [][]string{
		{"11:59:59.800 PM", "11:59:59.900 PM", "12:00:00.000 AM", "12:00:00.100 AM"},
		{"23:59:59.800+02:00", "23:59:59.900+02:00", "00:00:00.000+02:00", "00:00:00.100+02:00"},
	} {
		l = mustParse(t, datedLog(stamps...))
		for i := range tod {
			day := 0.0
			if i >= 2 {
				day = 86400
			}
			if want := tod[i] + day - tod[0]; l.Time[i] != want {
				t.Errorf("%s: row %d is at %v s, want exactly %v s", stamps[0], i, l.Time[i], want)
			}
		}
		if err := breaksAt(l, false); err != nil || len(l.Warnings) != 0 {
			t.Errorf("%s: %v, notes %q", stamps[0], err, l.Warnings)
		}
	}

	// A day and 250 ms without a date: the column does not hold the day.
	l = mustParse(t, datedLog("12:00:00.000", "12:00:00.250"))
	if err := timesAre(l, 0, 0.25); err != nil {
		t.Errorf("a day that is not in the column: %v", err)
	}
	if err := breaksAt(l, false); err != nil {
		t.Errorf("a day that is not in the column: %v", err)
	}

	// The same with the date in a column of its own, which is not read.
	l = mustParse(t, "Date,Time,Engine Speed (rpm)\n2026-12-05,12:00:00.000,2000\n2026-12-06,12:00:00.250,2010\n")
	if err := timesAre(l, 0, 0.25); err != nil {
		t.Errorf("a date in a column of its own: %v", err)
	}
	if err := breaksAt(l, false); err != nil {
		t.Errorf("a date in a column of its own: %v", err)
	}

	// A time of day that falls by an hour: the time starts again.
	l = mustParse(t, datedLog("12:00:00.000", "12:00:00.250", "11:00:00.000", "11:00:00.250"))
	if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
		t.Errorf("a time that starts again: %v", err)
	}
	if err := breaksAt(l, true, 2); err != nil {
		t.Errorf("a time that starts again: %v", err)
	}
	if !hasWarning(l, "restarts 1 time") {
		t.Errorf("a time that starts again: notes %q", l.Warnings)
	}
}

// A zone at the end of a time says which moment it is. Where the zone
// changes in a file, as when summer time ends, the same clock time is
// written twice, an hour apart, and the zone tells the two apart.
func TestAZoneAtTheEndOfATimeCounts(t *testing.T) {
	// The clock is set back from 03:00 to 02:00, and the offset says so:
	// the rows are a quarter of a second apart, and the time does not
	// start again.
	for _, stamps := range [][]string{
		{"2026-10-25T02:59:59.650+02:00", "2026-10-25T02:59:59.900+02:00", "2026-10-25T02:00:00.150+01:00", "2026-10-25T02:00:00.400+01:00"},
		{"2026-10-25 02:59:59.650+0200", "2026-10-25 02:59:59.900+0200", "2026-10-25 02:00:00.150+0100", "2026-10-25 02:00:00.400+0100"},
		{"02:59:59.650+02", "02:59:59.900+02", "02:00:00.150+01", "02:00:00.400+01"},
		// The same moments, written first in a zone and then in UTC.
		{"2026-10-25T02:59:59.650+02:00", "2026-10-25T02:59:59.900+02:00", "2026-10-25T01:00:00.150Z", "2026-10-25T01:00:00.400Z"},
		// West of Greenwich, across midnight there and a change of zone.
		{"2026-11-01T23:59:59.650-04:00", "2026-11-01T23:59:59.900-04:00", "2026-11-01T23:00:00.150-05:00", "2026-11-01T23:00:00.400-05:00"},
		// The same moments written on two days: eight in the morning of the
		// 6th, nine hours ahead of UTC, is eleven at night of the 5th in UTC.
		{"2026-12-06T08:00:00.000+09:00", "2026-12-06T08:00:00.250+09:00", "2026-12-05T23:00:00.500Z", "2026-12-05T23:00:00.750Z"},
		// Without a date, the time of day that passes midnight is the one in
		// the first zone of the file. A change of zone that takes the written
		// time back past midnight, or on past it, is no midnight there.
		{"08:00:00.000+09:00", "08:00:00.250+09:00", "23:00:00.500Z", "23:00:00.750Z"},
		{"23:00:00.000Z", "23:00:00.250Z", "08:00:00.500+09:00", "08:00:00.750+09:00"},
		{"00:30:00.000+02:00", "00:30:00.250+02:00", "23:30:00.500+01:00", "23:30:00.750+01:00"},
		{"23:30:00.000+01:00", "23:30:00.250+01:00", "00:30:00.500+02:00", "00:30:00.750+02:00"},
		// Midnight as written, an hour before midnight in the first zone; and
		// midnight in the first zone, an hour before midnight as written.
		{"22:59:59.500+01:00", "22:59:59.750+01:00", "00:00:00.000+02:00", "00:00:00.250+02:00"},
		{"23:59:59.500+02:00", "23:59:59.750+02:00", "23:00:00.000+01:00", "23:00:00.250+01:00"},
		// A row without a zone is read in the zone of the last row before it
		// that carries one, and in the first zone of the file where none does.
		{"12:00:00.000+02:00", "12:00:00.250", "11:00:00.500+01:00", "11:00:00.750"},
		{"12:00:00.000", "12:00:00.250+02:00", "11:00:00.500+01:00", "11:00:00.750"},
	} {
		l := mustParse(t, datedLog(stamps...))
		if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
			t.Errorf("%s: %v", stamps[0], err)
			continue
		}
		if err := breaksAt(l, false); err != nil {
			t.Errorf("%s: %v", stamps[0], err)
		}
		if len(l.Warnings) != 0 {
			t.Errorf("%s: notes %q", stamps[0], l.Warnings)
		}
	}

	// A day and 250 ms between two rows with an offset.
	for _, stamps := range [][]string{
		{"2026-12-05T12:00:00.000+09:00", "2026-12-06T12:00:00.250+09:00"},
		{"2026-12-05T12:00:00.000Z", "2026-12-06T12:00:00.250Z"},
		// 21:00 in Tokyo on the 5th is 12:00 UTC on the 5th.
		{"2026-12-05T21:00:00.000+09:00", "2026-12-06T12:00:00.250Z"},
	} {
		l := mustParse(t, datedLog(stamps...))
		if err := timesAre(l, 0, 86400.25); err != nil {
			t.Errorf("%s: %v", stamps[0], err)
			continue
		}
		if err := breaksAt(l, false, 1); err != nil {
			t.Errorf("%s: %v", stamps[0], err)
		}
	}

	// Without a zone the start of summer time, 02:00 becoming 03:00, cannot
	// be told from an hour without rows: the rows lie an hour further
	// apart, with a pause between them.
	l := mustParse(t, datedLog("2026-03-29 01:59:59.650", "2026-03-29 01:59:59.900", "2026-03-29 03:00:00.150", "2026-03-29 03:00:00.400"))
	if err := timesAre(l, 0, 0.25, 3600.5, 3600.75); err != nil {
		t.Errorf("a clock without a zone set forward: %v", err)
	}
	if err := breaksAt(l, false, 2); err != nil || len(l.Warnings) != 0 {
		t.Errorf("a clock without a zone set forward: %v, notes %q", err, l.Warnings)
	}
}

// Many made-up logs, in each form of a date and time this program reads,
// with rows that lie anything from a few hundredths of a second to days
// apart. However the moments of the rows are written, the times of the log
// are the times between those moments: with the date in front in any of its
// forms, with each row in a zone of its own, and, for rows less than twelve
// hours apart, without a date.
func TestTheTimesOfALogAreTheTimesBetweenItsRows(t *testing.T) {
	zones := []*time.Location{time.UTC}
	for _, minutes := range []int{120, 540, -300, 330, -210, 840, -720} {
		zones = append(zones, time.FixedZone("", minutes*60))
	}
	const (
		dated     = 1 << iota // the date stands in front: rows may lie days apart
		zoned                 // each row is written in one of the zones above
		whole                 // the form holds whole seconds
		dayShown              // the year stands last: the first row holds a day above 12, which shows the order
		unchanged             // read this way before dates and zones counted
	)
	for _, form := range []struct {
		name, layout string
		is           int
	}{
		{"date and time as the logger app writes them", "2006-01-02 15:04:05.000", dated},
		{"a T between date and time", "2006-01-02T15:04:05.000", dated},
		{"slashes in the date", "2006/01/02 15:04:05.000", dated},
		{"points in the date, whole seconds", "2006.01.02 15:04:05", dated | whole},
		{"no leading zeros in the date", "2006-1-2 15:04:05.000", dated},
		{"an offset with a colon, Z for UTC", "2006-01-02T15:04:05.000Z07:00", dated | zoned},
		{"an offset without a colon", "2006-01-02 15:04:05.000-0700", dated | zoned},
		{"the year last, day first", "02/01/2006 15:04:05.000", dated | dayShown},
		{"the year last, month first, a twelve-hour clock", "01/02/2006 3:04:05.000 PM", dated | dayShown},
		{"the year last, day first, an offset", "02.01.2006 15:04:05.000-07:00", dated | zoned | dayShown},
		{"a time of day", "15:04:05.000", unchanged},
		{"a time of day on a twelve-hour clock", "3:04:05.000 PM", unchanged},
		{"a time of day with an offset", "15:04:05.000Z07:00", zoned},
	} {
		r := rand.New(rand.NewSource(7))
		for n := 0; n < 150; n++ {
			day := 1 + r.Intn(28)
			if form.is&dayShown != 0 {
				// Above 12 in every zone, which can be a day ahead or behind.
				day = 14 + r.Intn(13)
			}
			at := time.Date(2026, time.Month(1+r.Intn(12)), day, r.Intn(24), r.Intn(60), r.Intn(60), 0, time.UTC)
			zone := zones[r.Intn(len(zones))]
			rows := 2 + r.Intn(40)
			stamps := make([]string, rows)
			want := make([]float64, rows)
			var long []int // the rows that follow twelve hours or more after the row before
			start := at
			for i := range stamps {
				if i > 0 {
					var ms int64
					switch p := r.Float64(); {
					case p < 0.8:
						ms = 20 + r.Int63n(480) // the logging rate
					case p < 0.9:
						ms = 1000 + r.Int63n(600_000) // up to ten minutes
					case p < 0.97 || form.is&dated == 0:
						ms = 600_000 + r.Int63n(11*3600_000) // up to eleven hours and ten minutes
					default:
						ms = 12*3600_000 + r.Int63n(5*86400_000) // twelve hours and more, up to days
						long = append(long, i)
					}
					if form.is&whole != 0 {
						ms = (ms/1000 + 1) * 1000
					}
					at = at.Add(time.Duration(ms) * time.Millisecond)
				}
				if form.is&zoned != 0 && r.Float64() < 0.2 {
					zone = zones[r.Intn(len(zones))]
				}
				if form.is&zoned != 0 {
					stamps[i] = at.In(zone).Format(form.layout)
				} else {
					stamps[i] = at.Format(form.layout)
				}
				want[i] = at.Sub(start).Seconds()
			}
			l := mustParse(t, datedLog(stamps...))
			if err := timesAre(l, want...); err != nil {
				t.Errorf("%s, log %d: %v\n%s", form.name, n, err, strings.Join(stamps, "\n"))
				break
			}
			if l.Restart != nil || l.TimeEstimated || len(l.Warnings) != 0 {
				t.Errorf("%s, log %d: new recordings %v, estimated %v, notes %q\n%s", form.name, n, l.Restart, l.TimeEstimated, l.Warnings, strings.Join(stamps, "\n"))
				break
			}
			for _, i := range long {
				if !l.Gap[i] {
					t.Errorf("%s, log %d: row %d follows %.3f s after the row before, with no pause between them\n%s", form.name, n, i, want[i]-want[i-1], strings.Join(stamps, "\n"))
				}
			}
			for i := 1; i < rows; i++ {
				if l.Gap[i] && want[i]-want[i-1] <= 1 {
					t.Errorf("%s, log %d: a pause before row %d, %.3f s after the row before", form.name, n, i, want[i]-want[i-1])
				}
			}
		}
	}
}

// A date and time without a zone is the clock of the device that wrote it.
// Where that clock goes back, the time of the log goes back: a new
// recording starts there, how long lies between is not known, and the
// notes say so. With the date this is seen where the time of day alone
// would hide it.
func TestADatedClockThatGoesBackStartsANewRecording(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stamps []string
	}{
		// The time of day moves on by a quarter of a second; the date is
		// the day before.
		{"a day back", []string{"2026-12-06 12:00:00.000", "2026-12-06 12:00:00.250", "2026-12-05 12:00:00.500", "2026-12-05 12:00:00.750"}},
		// 22 hours back on one date. By the time of day alone that is a
		// fall of more than twelve hours, which reads as midnight.
		{"22 hours back on the same date", []string{"2026-12-05 23:00:00.000", "2026-12-05 23:00:00.250", "2026-12-05 01:00:00.000", "2026-12-05 01:00:00.250"}},
		// A month back.
		{"a month back", []string{"2026-12-05 12:00:00.000", "2026-12-05 12:00:00.250", "2026-11-05 12:00:00.500", "2026-11-05 12:00:00.750"}},
		// The end of summer time, without a zone: 03:00 becomes 02:00.
		{"an hour back", []string{"2026-10-25 02:59:59.650", "2026-10-25 02:59:59.900", "2026-10-25 02:00:00.150", "2026-10-25 02:00:00.400"}},
		// The same date on two rows is the same day, also where the program
		// cannot read the date.
		{"22 hours back on a date that cannot be read", []string{"Dec 5 2026 23:00:00.000", "Dec 5 2026 23:00:00.250", "Dec 5 2026 01:00:00.000", "Dec 5 2026 01:00:00.250"}},
	} {
		l := mustParse(t, datedLog(tc.stamps...))
		// The second recording follows the first one usual step later.
		if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if err := breaksAt(l, true, 2); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if !hasWarning(l, "time restarts 1 time(s) in this file") || len(l.Warnings) != 1 {
			t.Errorf("%s: notes %q", tc.name, l.Warnings)
		}
	}
}

// Behind a date, a time of two parts is a time of day in hours and minutes:
// a date is followed by a time of day. It was read as minutes and seconds,
// so rows a minute apart came out a second apart. Without a date two parts
// stay what they were, an elapsed time in minutes and seconds.
func TestATimeOfTwoPartsBehindADateIsHoursAndMinutes(t *testing.T) {
	for _, stamps := range [][]string{
		{"2026-12-05 23:58", "2026-12-05 23:59", "2026-12-06 00:00", "2026-12-06 00:01"},
		{"2026-12-05T23:58", "2026-12-05T23:59", "2026-12-06T00:00", "2026-12-06T00:01"},
		{"31/12/2026 23:58", "31/12/2026 23:59", "01/01/2027 00:00", "01/01/2027 00:01"},
	} {
		l := mustParse(t, datedLog(stamps...))
		if err := timesAre(l, 0, 60, 120, 180); err != nil {
			t.Errorf("%s: %v", stamps[0], err)
			continue
		}
		if err := breaksAt(l, false); err != nil || len(l.Warnings) != 0 || l.TimeEstimated {
			t.Errorf("%s: %v, estimated %v, notes %q", stamps[0], err, l.TimeEstimated, l.Warnings)
		}
	}
	for _, tc := range []struct {
		in   string
		want float64
	}{
		{"2026-07-04 15:30", 15*3600 + 30*60},
		{"2026-07-04T15:30Z", 15*3600 + 30*60},
		{"7/4/2026 15:30", 15*3600 + 30*60},
		{"7/4/2026 3:30 PM", 15*3600 + 30*60},
		{"15:30", 15*60 + 30},
		{"75:30.5", 75*60 + 30.5},
		{"run 15:30", 15*60 + 30}, // what stands in front is not a date
	} {
		if got, ok := parseClock(tc.in); !ok || !near(got, tc.want, 1e-9) {
			t.Errorf("%q is read as %v s (%v), want %v s", tc.in, got, ok, tc.want)
		}
	}
	l := mustParse(t, datedLog("23:58", "23:59", "24:00", "24:01"))
	if err := timesAre(l, 0, 1, 2, 3); err != nil {
		t.Errorf("minutes and seconds without a date: %v", err)
	}
	if err := breaksAt(l, false); err != nil || len(l.Warnings) != 0 {
		t.Errorf("minutes and seconds without a date: %v, notes %q", err, l.Warnings)
	}
}

// A date with the year last does not say which of its other two numbers is
// the day. The order is not guessed. Where the date changes and the dates
// of the file do not settle it, only the time of day tells how far apart
// the two rows are. Where it does not fall by more than twelve hours, as it
// does at midnight, the change of date shows a day or more between the two
// rows that the time of day does not show, and how long is not known: a
// new recording starts there, and a note names the two dates. The same
// holds for a date in a form this program does not read. (At midnight the
// clock runs on: TestAClockThatPassesMidnightBehindADateItCannotReadRunsOn.)
func TestADateThatCannotBeReadIsNotGuessed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stamps []string
		note   []string
	}{
		{"day and month both up to 12",
			[]string{"05/12/2026 12:00:00.000", "05/12/2026 12:00:00.250", "06/12/2026 12:00:00.500", "06/12/2026 12:00:00.750"},
			[]string{"changes 1 time(s) where its day cannot be told from its month", `from "05/12/2026" to "06/12/2026"`, "does not fall there by more than twelve hours", "has a gap at each such place"}},
		{"day and month both up to 12, a twelve-hour clock",
			[]string{"12/5/2026 1:00:00.000 PM", "12/5/2026 1:00:00.250 PM", "12/6/2026 1:00:00.500 PM", "12/6/2026 1:00:00.750 PM"},
			[]string{"changes 1 time(s) where its day cannot be told from its month", `from "12/5/2026" to "12/6/2026"`}},
		{"a number above 12 in either place",
			[]string{"13/05/2026 12:00:00.000", "13/05/2026 12:00:00.250", "05/14/2026 12:00:00.500", "05/14/2026 12:00:00.750"},
			[]string{"changes 1 time(s) where its day cannot be told from its month", `from "13/05/2026" to "05/14/2026"`}},
		{"the month as a word",
			[]string{"Dec 5 2026 12:00:00.000", "Dec 5 2026 12:00:00.250", "Dec 6 2026 12:00:00.500", "Dec 6 2026 12:00:00.750"},
			[]string{"changes 1 time(s) to or from a date this program cannot read", `from "Dec 5 2026" to "Dec 6 2026"`, "does not fall there by more than twelve hours", "has a gap at each such place"}},
		{"a year of two digits",
			[]string{"05/12/26 12:00:00.000", "05/12/26 12:00:00.250", "06/12/26 12:00:00.500", "06/12/26 12:00:00.750"},
			[]string{"changes 1 time(s) to or from a date this program cannot read", `from "05/12/26" to "06/12/26"`}},
		{"a day the month does not have",
			[]string{"2026-02-28 12:00:00.000", "2026-02-28 12:00:00.250", "2026-02-30 12:00:00.500", "2026-02-30 12:00:00.750"},
			[]string{"changes 1 time(s) to or from a date this program cannot read", `from "2026-02-28" to "2026-02-30"`}},
		// A time of day that falls, but by less than twelve hours: no
		// midnight by the time of day.
		{"the time of day falls by ten hours",
			[]string{"Dec 5 2026 23:00:00.000", "Dec 5 2026 23:00:00.250", "Dec 6 2026 13:00:00.500", "Dec 6 2026 13:00:00.750"},
			[]string{"changes 1 time(s) to or from a date this program cannot read", `from "Dec 5 2026" to "Dec 6 2026"`}},
		// From a date that cannot be read to one that can.
		{"to a date that can be read",
			[]string{"Dec 5 2026 12:00:00.000", "Dec 5 2026 12:00:00.250", "2026-12-06 12:00:00.500", "2026-12-06 12:00:00.750"},
			[]string{"changes 1 time(s) to or from a date this program cannot read", `from "Dec 5 2026" to "2026-12-06"`}},
	} {
		l := mustParse(t, datedLog(tc.stamps...))
		if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if err := breaksAt(l, true, 2); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if len(l.Warnings) != 1 {
			t.Errorf("%s: notes %q", tc.name, l.Warnings)
			continue
		}
		for _, part := range tc.note {
			if !strings.Contains(l.Warnings[0], part) {
				t.Errorf("%s: the note does not say %q: %q", tc.name, part, l.Warnings[0])
			}
		}
		if hasWarning(l, "restarts") || l.TimeEstimated {
			t.Errorf("%s: estimated %v, notes %q", tc.name, l.TimeEstimated, l.Warnings)
		}
	}

	// Where a number above 12 shows which place holds the day, the dates
	// are read, and the clock runs on past midnight.
	for _, stamps := range [][]string{
		{"30/11/2026 23:59:59.650", "30/11/2026 23:59:59.900", "01/12/2026 00:00:00.150", "01/12/2026 00:00:00.400"},
		{"11/30/2026 11:59:59.650 PM", "11/30/2026 11:59:59.900 PM", "12/01/2026 12:00:00.150 AM", "12/01/2026 12:00:00.400 AM"},
		{"30.11.2026 23:59:59.650", "30.11.2026 23:59:59.900", "1.12.2026 00:00:00.150", "1.12.2026 00:00:00.400"},
	} {
		l := mustParse(t, datedLog(stamps...))
		if err := timesAre(l, 0, 0.25, 0.5, 0.75); err != nil {
			t.Errorf("%s: %v", stamps[0], err)
			continue
		}
		if err := breaksAt(l, false); err != nil || len(l.Warnings) != 0 {
			t.Errorf("%s: %v, notes %q", stamps[0], err, l.Warnings)
		}
	}

	// A date that stays the same through the file changes nothing, whether
	// it can be read or not.
	for _, date := range []string{"05/12/2026", "Dec 5 2026", "05/12/26"} {
		l := mustParse(t, datedLog(date+" 12:00:00.000", date+" 12:00:00.250", date+" 12:00:00.500"))
		if err := timesAre(l, 0, 0.25, 0.5); err != nil {
			t.Errorf("%s on every row: %v", date, err)
			continue
		}
		if err := breaksAt(l, false); err != nil || len(l.Warnings) != 0 {
			t.Errorf("%s on every row: %v, notes %q", date, err, l.Warnings)
		}
	}
}

// Whatever a time column with dates and zones in it holds, reading the file
// ends in an error or in a log whose times never go back, with a gap
// wherever a new recording starts.
func FuzzClockColumnWithDates(f *testing.F) {
	for _, stamps := range [][]string{
		{"2026-12-05 23:59:59.900", "2026-12-06 00:00:00.150", "2026-12-06 00:00:00.650"},
		{"2026-12-05 12:00:00.000", "2026-12-06 12:00:00.250"},
		{"2026-10-25T02:59:59.900+02:00", "2026-10-25T02:00:00.150+01:00", "2026-10-25T01:00:00.400Z"},
		{"05/12/2026 23:59", "13/12/2026 00:00", "Dec 14 2026 00:01", "00:02"},
		{"12/25/2026 11:59:59.900 PM", "12/26/2026 12:00:00.150 AM", "12:00:01"},
		{"08:00:00.000+09:00", "23:00:00.250Z", "23:00:00.500-12", "9999-12-31 23:59:59", "0000-01-01 00:00"},
	} {
		f.Add([]byte(datedLog(stamps...)))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := ParseCSV("f.csv", data, Options{})
		if err != nil {
			return
		}
		n := l.Len()
		if len(l.Gap) != n || (l.Restart != nil && len(l.Restart) != n) {
			t.Fatalf("%d samples, %d gap flags, %d flags for the start of a recording", n, len(l.Gap), len(l.Restart))
		}
		for i := 1; i < n; i++ {
			if l.Time[i] < l.Time[i-1] {
				t.Fatalf("time goes backwards at sample %d: %v after %v", i, l.Time[i], l.Time[i-1])
			}
			if l.Restarts(i) && !l.Gap[i] {
				t.Fatalf("a new recording starts at sample %d without a gap", i)
			}
		}
	})
}
