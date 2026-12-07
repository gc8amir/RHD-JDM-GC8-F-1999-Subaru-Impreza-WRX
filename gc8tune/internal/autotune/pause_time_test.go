package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/sim"
)

// Tests for what a pause in a log is worth to an analysis: nothing. The
// time across it is not time the engine ran, and it is not time in which
// throttle and airflow were steady.

// datedDrive is a log whose time column holds the local date and time of
// each row, as given, at one engine speed, throttle opening and airflow.
func datedDrive(t *testing.T, stamps ...string) *logdata.Log {
	t.Helper()
	var b strings.Builder
	b.WriteString("Timestamp,Engine Speed (rpm),Throttle (%),Mass Airflow (g/s)\n")
	for _, s := range stamps {
		b.WriteString(s + ",3000,30,40\n")
	}
	l, err := logdata.ParseCSV("drive.csv", []byte(b.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != len(stamps) || l.Get(logdata.TPS) == nil || l.Get(logdata.MAF) == nil {
		t.Fatalf("the log was read as %d rows with channels %v; the test needs %d rows with throttle and airflow", l.Len(), l.Keys(), len(stamps))
	}
	return l
}

// A day between two rows is in the time of the log, and no row stands for
// it: the rows of the log together stand for as long as they would without
// the day. That holds in a file of two rows, a day and a quarter of a second
// apart, where the day is itself the usual step of the file.
func TestADayShownByTheDatesIsNotTimeTheEngineRan(t *testing.T) {
	sum := func(pr *prepared) float64 {
		total := 0.0
		for _, d := range pr.dt {
			total += d
		}
		return total
	}

	// Two rows, a day and 250 ms apart.
	l := datedDrive(t, "2026-12-05 12:00:00.000", "2026-12-06 12:00:00.250")
	if math.Abs(l.Duration()-86400.25) > 1e-6 {
		t.Fatalf("two rows a day and 250 ms apart: the log lasts %.3f s", l.Duration())
	}
	pr := prepare(l, 1e9, 1e9)
	if got := sum(pr); got > 1 {
		t.Errorf("two rows a day and 250 ms apart stand for %.3f s of running (%v)", got, pr.dt)
	}
	if pr.quiet[1] != 0 {
		t.Errorf("two rows a day and 250 ms apart: on the second, throttle and airflow count as steady for %.3f s", pr.quiet[1])
	}

	// Twenty rows a quarter of a second apart from noon on, on each of two
	// days.
	var stamps []string
	for day := 5; day <= 6; day++ {
		for i := 0; i < 20; i++ {
			stamps = append(stamps, fmt.Sprintf("2026-12-%02d 12:00:%06.3f", day, 0.25*float64(i)))
		}
	}
	l = datedDrive(t, stamps...)
	if math.Abs(l.Duration()-(86400+19*0.25)) > 1e-6 {
		t.Fatalf("twenty rows on each of two days: the log lasts %.3f s", l.Duration())
	}
	pr = prepare(l, 1e9, 1e9)
	if got := sum(pr); math.Abs(got-40*0.25) > 1e-6 {
		t.Errorf("forty rows a quarter of a second apart stand for %.3f s of running, want %.3f s", got, 40*0.25)
	}
	for i, d := range pr.dt {
		if math.Abs(d-0.25) > 1e-6 {
			t.Errorf("row %d stands for %.3f s", i, d)
		}
	}
	// Throttle and airflow did not move on either day. On the last row of
	// the first day they had been steady for the 4.75 s the log shows; on
	// the first row of the second they have been seen steady for no time
	// at all, not for a day.
	if math.Abs(pr.quiet[19]-19*0.25) > 1e-6 {
		t.Errorf("last row of the first day: steady for %.3f s, want %.3f s", pr.quiet[19], 19*0.25)
	}
	for i := 20; i < 40; i++ {
		if want := 0.25 * float64(i-20); math.Abs(pr.quiet[i]-want) > 1e-6 {
			t.Errorf("row %d, %d rows into the second day: steady for %.3f s, want %.3f s", i, i-20, pr.quiet[i], want)
		}
	}
}

// The same for a pause in any log. What throttle and airflow did while
// nothing was written is not in the log, so a row after a pause counts as
// steady only for the time since the pause.
func TestTheTimeAcrossAPauseIsNotSteadyRunning(t *testing.T) {
	// Seconds in a column of numbers: twenty rows a tenth of a second
	// apart, half a minute without rows, twenty more.
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm),Throttle (%),Mass Airflow (g/s)\n")
	for i := 0; i < 40; i++ {
		at := 0.1 * float64(i)
		if i >= 20 {
			at += 30
		}
		fmt.Fprintf(&b, "%.3f,3000,30,40\n", at)
	}
	l, err := logdata.ParseCSV("drive.csv", []byte(b.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !l.Gap[20] || l.Restarts(20) || math.Abs(l.Time[20]-l.Time[19]-30.1) > 1e-6 {
		t.Fatalf("the test needs a pause of 30.1 s before row 20: gap %v, new recording %v, step %.3f s", l.Gap[20], l.Restarts(20), l.Time[20]-l.Time[19])
	}
	pr := prepare(l, 1e9, 1e9)
	for i := range pr.quiet {
		want := 0.1 * float64(i)
		if i >= 20 {
			want = 0.1 * float64(i-20)
		}
		if math.Abs(pr.quiet[i]-want) > 1e-6 {
			t.Errorf("row %d: steady for %.3f s, want %.3f s", i, pr.quiet[i], want)
		}
	}

	// A second recording in the same file, joined to the first one usual
	// step later: its first row has been steady for no time either.
	l = handLog("two recordings", 40, map[string]func(i int) float64{logdata.RPM: konst(3000), logdata.TPS: konst(30), logdata.MAF: konst(40)})
	l.Gap[20] = true
	l.Restart = make([]bool, 40)
	l.Restart[20] = true
	pr = prepare(l, 1e9, 1e9)
	if pr.quiet[20] != 0 || math.Abs(pr.quiet[23]-0.3) > 1e-6 || math.Abs(pr.quiet[19]-1.9) > 1e-6 {
		t.Errorf("steady for %.3f s on the last row of the first recording, %.3f s on the first row of the second and %.3f s three rows on; want 1.9, 0 and 0.3", pr.quiet[19], pr.quiet[20], pr.quiet[23])
	}
}

// What that means for a result. The airflow analysis sizes a correction
// from fuel trim only after half a second of steady running. A drive cut
// into pairs of rows, with a pause of five seconds before each pair, never
// shows half a second of anything, so it sizes nothing. The first row after
// a pause was always set aside; the second used to count as steady for the
// length of the pause, and its trim was used.
func TestRowsBetweenPausesSizeNoAirflowCorrection(t *testing.T) {
	_, cal := synth(t)
	l := sim.NewEngine(cal, sim.DefaultTruth(), 11).Drive("drive", sim.MixedDrive(1))
	opt := DefaultMAFOptions()
	if opt.SettleTime != 0.5 {
		t.Fatalf("the test is written for half a second of steady running; the analysis asks for %v s", opt.SettleTime)
	}
	p, err := MAF(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Samples.Used < 100 {
		t.Fatalf("the test needs a drive the analysis uses: %d of %d rows used, set aside %v", p.Samples.Used, p.Samples.Total, p.Samples.Rejected)
	}

	// The same rows in pairs: each pair as far apart as the two rows were,
	// and five seconds after the pair before it.
	step := make([]float64, l.Len())
	for i := 1; i < l.Len(); i++ {
		step[i] = l.Time[i] - l.Time[i-1]
		if step[i] <= 0 || step[i] > 0.25 {
			t.Fatalf("the test needs rows less than a quarter of a second apart; row %d follows %.3f s after the row before", i, step[i])
		}
	}
	for i := 1; i < l.Len(); i++ {
		if i%2 == 0 {
			l.Time[i] = l.Time[i-1] + 5
			l.Gap[i] = true
		} else {
			l.Time[i] = l.Time[i-1] + step[i]
		}
	}
	p, err = MAF(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Samples.Used != 0 || p.Changes() != 0 {
		t.Errorf("pairs of rows between pauses: %d of %d rows used as steady running, %d cells changed; set aside %v", p.Samples.Used, p.Samples.Total, p.Changes(), p.Samples.Rejected)
	}
	if p.Samples.Rejected["transient"] == 0 || p.Samples.Rejected["start of a recording"] == 0 {
		t.Errorf("pairs of rows between pauses: set aside %v; want the first row of a pair set aside as the start of a recording and the second as not steady", p.Samples.Rejected)
	}
}
