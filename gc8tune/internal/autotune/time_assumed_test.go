package autotune

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// cruise is closed-loop cruising, ten rows a second, at one point of the
// airflow curve; the trims ask for about 6 % more airflow there.
func cruise(cal *model.Cal, n int, volts func(i int) float64, trim func(i int) float64) *logdata.Log {
	return handLog("drive", n, map[string]func(int) float64{
		logdata.MAFVolts: volts,
		logdata.STFT:     trim,
		logdata.LTFT:     konst(0), logdata.ECT: konst(90), logdata.Load: konst(0.8),
		logdata.RPM: konst(2500), logdata.TPS: konst(12), logdata.LambdaTarget: konst(1),
	})
}

// withoutTimeColumn writes l without its time column.
func withoutTimeColumn(t *testing.T, l *logdata.Log) *logdata.Log {
	t.Helper()
	var b bytes.Buffer
	if err := logdata.WriteCSV(&b, l); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, ln := range strings.Split(strings.TrimSuffix(b.String(), "\r\n"), "\r\n") {
		out.WriteString(ln[strings.IndexByte(ln, ',')+1:] + "\r\n")
	}
	got, err := logdata.ParseCSV("drive.csv", []byte(out.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A time that is an assumption sizes nothing. Where the time column cannot
// be read or is missing, the rows are given times 0.1 s apart; trims on
// them then passed for running that had been steady for as long as the
// analysis asks, and the airflow analysis proposed changes from them (Codex's
// comment on issue 12, 14:48 UTC). The same holds for rows without a time
// at the start of a log, which are given times a usual step apart counted
// back from the first row with one.
func TestAnAssumedTimeSizesNoAirflowCorrection(t *testing.T) {
	_, cal := synth(t)
	x := cal.Table(model.MAFScale).X
	run := func(l *logdata.Log) *Proposal {
		t.Helper()
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	steady := cruise(cal, 300, konst(x[30]), func(i int) float64 { return 6 + 2*math.Sin(float64(i)*0.5) })

	// With a time on every row the trims count.
	if p := run(steady); p.Samples.Used == 0 || p.Changes() == 0 {
		t.Fatalf("a time on every row: %d samples used, %d cell(s) changed", p.Samples.Used, p.Changes())
	}
	for name, l := range map[string]*logdata.Log{
		"a time column that cannot be read": restamped(t, steady, 300, func(int) string { return "soon" }),
		"no time column":                    withoutTimeColumn(t, steady),
	} {
		p := run(l)
		if p.Samples.Used != 0 || p.Changes() != 0 {
			t.Errorf("%s: %d samples used, %d cell(s) changed; rejected %v", name, p.Samples.Used, p.Changes(), p.Samples.Rejected)
		}
		if p.Samples.Rejected[timeAssumed] == 0 {
			t.Errorf("%s: no sample was turned down because its time is an assumption: %v", name, p.Samples.Rejected)
		}
	}

	// 150 rows without a time, at another point of the curve and with
	// other trims, in front of 150 rows with one: the first 150 count for
	// nothing, as if they held no trim.
	front := func(trims bool) *logdata.Log {
		l := cruise(cal, 300, func(i int) float64 {
			if i < 150 {
				return x[34]
			}
			return x[30]
		}, func(i int) float64 {
			if i < 150 {
				if !trims {
					return math.NaN()
				}
				return -9 + math.Sin(float64(i))
			}
			return 6 + 2*math.Sin(float64(i)*0.5)
		})
		return restamped(t, l, 300, func(i int) string {
			if i < 150 {
				return ""
			}
			return strconv.FormatFloat(float64(i)*0.1, 'f', 3, 64)
		})
	}
	with, without := run(front(true)), run(front(false))
	if with.Samples.Used != without.Samples.Used || with.Changes() != without.Changes() {
		t.Errorf("trims on 150 rows without a time: %d samples used, %d cell(s) changed; without those trims %d and %d", with.Samples.Used, with.Changes(), without.Samples.Used, without.Changes())
	}
	if got := with.Samples.Rejected[timeAssumed]; got != 150 {
		t.Errorf("%d samples turned down because their time is an assumption, want 150: %v", got, with.Samples.Rejected)
	}
}

// Codex's case of issue 12 (14:48 UTC): 81 cells of "N/A" in front of 80
// trim readings 13 hours apart, dated or as elapsed seconds. The readings
// keep their times and the pauses between them, and propose nothing; the
// same readings 0.1 s apart still do.
func TestTrimReadingsAfterCellsOfNAProposeNoAirflowChange(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name          string
		step          time.Duration
		seconds       bool
		wantsEvidence bool
	}{
		{"dates 13 hours apart", 13 * time.Hour, false, false},
		{"46,800 s apart", 13 * time.Hour, true, false},
		{"0.1 s apart", 100 * time.Millisecond, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drive := cruise(cal, 161, konst(cal.Table(model.MAFScale).X[30]), func(i int) float64 {
				if i < 81 {
					return math.NaN()
				}
				return 6 + 2*math.Sin(float64(i)*0.5)
			})
			start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
			l := restamped(t, drive, 161, func(i int) string {
				if i < 81 {
					return "N/A"
				}
				d := time.Duration(i-81) * tc.step
				if tc.seconds {
					return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
				}
				return start.Add(d).Format("2006-01-02 15:04:05.000")
			})
			p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantsEvidence {
				if p.Samples.Used == 0 || p.Changes() == 0 {
					t.Fatalf("readings 0.1 s apart gave no evidence: %d rows used, %d cell(s) changed; notes %v", p.Samples.Used, p.Changes(), l.Warnings)
				}
				return
			}
			if p.Samples.Used != 0 || p.Changes() != 0 {
				t.Fatalf("readings 13 hours apart counted as closed-loop running: %d rows used, %d cell(s) changed; notes %v", p.Samples.Used, p.Changes(), l.Warnings)
			}
		})
	}
}

// The fuelling analysis takes no closed-loop trim from a row whose time is
// an assumption either.
func TestAnAssumedTimeSizesNoFuelCorrection(t *testing.T) {
	_, cal := synth(t)
	steady := cruise(cal, 300, konst(cal.Table(model.MAFScale).X[30]), func(i int) float64 { return 6 + 2*math.Sin(float64(i)*0.5) })
	run := func(l *logdata.Log) *Proposal {
		t.Helper()
		opt := DefaultFuelOptions()
		opt.Correct = true
		p, err := Fuel(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := run(steady); p.Samples.Used == 0 {
		t.Fatalf("a time on every row: no trim used; rejected %v", p.Samples.Rejected)
	}
	p := run(restamped(t, steady, 300, func(int) string { return "soon" }))
	if p.Samples.Used != 0 || p.Samples.Rejected[timeAssumed] == 0 {
		t.Errorf("a time column that cannot be read: %d trims used; rejected %v", p.Samples.Used, p.Samples.Rejected)
	}
}

// Timing is restored only on the strength of how long the engine ran on a
// cell without knock, and a row whose time is an assumption shows no such
// time: not the 40 rows without a time at the start of a log, given times a
// usual step apart, and not the 40 rows of a stretch of the owner's list of
// disturbed clocks, which keep no time of their own. Each counted a usual
// step of knock-free running, four seconds on a cell the rest of the drive
// never ran on, and that cell got timing back.
func TestAnAssumedTimeRestoresNoTiming(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ra, ca, rb, cb = 5, 4, 12, 12
	file := func(stamp func(i int) string) string {
		var b bytes.Buffer
		b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction),Wideband Lambda (lambda),Lambda target (lambda),Manifold Absolute Pressure (kPa),Boost target (kPa),Atmospheric Pressure (kPa),Injector duty (%)\r\n")
		for i := 0; i < 200; i++ {
			rpm, load := base.Y[ra], base.X[ca]
			if i < 40 { // 4 s on another cell, as the rows count
				rpm, load = base.Y[rb], base.X[cb]
			}
			fmt.Fprintf(&b, "%s,%.0f,%.3f,40,90,0,0,1,0.80,0.80,190,190,100,55\r\n", stamp(i), rpm, load)
		}
		return b.String()
	}
	tenth := func(i int) string { return strconv.FormatFloat(float64(i)*0.1, 'f', 3, 64) }
	read := func(f string, list *logdata.ClockExclusions) *logdata.Log {
		t.Helper()
		l, err := logdata.ParseCSV("drive.csv", []byte(f), logdata.Options{ClockExclusions: list})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	gains := func(l *logdata.Log) map[[2]int]bool {
		t.Helper()
		p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		out := map[[2]int]bool{}
		for _, mc := range p.Maps {
			if mc.MapID != model.SparkBase {
				continue
			}
			for _, c := range mc.Cells {
				if c.New > c.Old {
					out[[2]int{c.Row, c.Col}] = true
				}
			}
		}
		return out
	}

	// A time on every row: both cells get timing back.
	if g := gains(read(file(tenth), nil)); !g[[2]int{ra, ca}] || !g[[2]int{rb, cb}] {
		t.Fatalf("a time on every row: restored %v, want cells %d,%d and %d,%d", g, ra, ca, rb, cb)
	}

	blank := read(file(func(i int) string {
		if i < 40 {
			return ""
		}
		return tenth(i)
	}), nil)
	if blank.TimeEstimated {
		t.Fatalf("40 of 200 rows without a time, and the log is marked as having estimated times: %v", blank.Warnings)
	}
	listed := file(tenth)
	list, err := logdata.ReadClockExclusions([]byte(fmt.Sprintf(`{"formatVersion":1,"files":{"%x":{"dataRowCount":200,"exclude":[{"firstDataRow":1,"lastDataRow":40}]}}}`, sha256.Sum256([]byte(listed)))))
	if err != nil {
		t.Fatal(err)
	}
	for name, l := range map[string]*logdata.Log{
		"40 rows without a time at the start":      blank,
		"40 rows of a stretch of the owner's list": read(listed, list),
	} {
		if g := gains(l); !g[[2]int{ra, ca}] || g[[2]int{rb, cb}] {
			t.Errorf("%s: restored %v, want cell %d,%d only", name, g, ra, ca)
		}
	}
}

// After rows whose time is an assumption, the time since throttle and
// airflow last changed starts again, as after a pause: the first rows with a
// time of their own are not taken for steady running on the strength of the
// rows before them. After a pause the first row is turned down as the start
// of a recording, the next ones as transient.
func TestTheTimeSinceTheLastChangeStartsAgainAfterAnAssumedTime(t *testing.T) {
	_, cal := synth(t)
	x := cal.Table(model.MAFScale).X
	drive := cruise(cal, 300, konst(x[30]), func(i int) float64 {
		if i < 150 {
			return math.NaN()
		}
		return 6 + 2*math.Sin(float64(i)*0.5)
	})
	transient := func(stamp func(i int) string) int {
		t.Helper()
		p, err := MAF(cal, []*logdata.Log{restamped(t, drive, 300, stamp)}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		return p.Samples.Rejected["transient"] + p.Samples.Rejected["start of a recording"]
	}
	tenth := func(i int) string { return strconv.FormatFloat(float64(i)*0.1, 'f', 3, 64) }
	assumed := transient(func(i int) string {
		if i < 150 {
			return ""
		}
		return tenth(i)
	})
	paused := transient(func(i int) string {
		if i < 150 {
			return tenth(i)
		}
		return tenth(i + 36000) // an hour later
	})
	running := transient(tenth)
	if assumed == 0 || assumed != paused || running != 0 {
		t.Errorf("samples turned down as transient or as the start of a recording: %d after rows whose time is an assumption, %d after a pause, %d with a time on every row; want the first two equal and above zero, the last zero", assumed, paused, running)
	}
}

// A power-mode reading of a qualified wideband, on a row whose time is an
// assumption, sizes nothing in either analysis and is counted under that
// reason: how the reading lines up with the airflow it belongs to rests on
// the time between the rows.
func TestAnAssumedTimeSizesNothingFromAPowerModeWidebandReading(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	capture := func(stamp func(i int) string) *logdata.Log {
		t.Helper()
		var csv strings.Builder
		fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
		for i := 0; i < 300; i++ {
			fmt.Fprintf(&csv, "%s,%.0f,%.3f,100,90,%.3f,0.80,0,0.00,0.88,0.760\n", stamp(i), fb.Y[row], fb.X[col], volts)
		}
		l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return knownMixtureSource(cal, nominalMixtureProtection(l), 0)
	}
	run := func(l *logdata.Log) (fuel, air *Proposal) {
		t.Helper()
		opts := DefaultFuelOptions()
		opts.Correct, opts.AllowLeaner = true, true
		fuel, err := Fuel(cal, []*logdata.Log{l}, opts)
		if err != nil {
			t.Fatal(err)
		}
		air, err = MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		return fuel, air
	}
	fuel, air := run(capture(func(i int) string { return strconv.FormatFloat(float64(i)*0.1, 'f', 2, 64) }))
	if fuel.Samples.Used == 0 || air.Samples.Used == 0 {
		t.Fatalf("a time on every row: %d fuel and %d airflow samples used; rejected %v / %v", fuel.Samples.Used, air.Samples.Used, fuel.Samples.Rejected, air.Samples.Rejected)
	}
	fuel, air = run(capture(func(int) string { return "soon" }))
	if fuel.Samples.Used != 0 || fuel.Samples.Rejected[timeAssumed] == 0 || fuel.Changes() != 0 {
		t.Errorf("fuelling, a time column that cannot be read: %d samples used, %d cell(s) changed; rejected %v", fuel.Samples.Used, fuel.Changes(), fuel.Samples.Rejected)
	}
	if air.Samples.Used != 0 || air.Samples.Rejected[timeAssumed] == 0 || air.Changes() != 0 {
		t.Errorf("airflow, a time column that cannot be read: %d samples used, %d cell(s) changed; rejected %v", air.Samples.Used, air.Changes(), air.Samples.Rejected)
	}
	// The last 50 rows hold no time: they are given times a usual step
	// apart from the row before them, after 25 s of steady running. Each of
	// them is turned down for that, and the rows before them still count.
	fuel, air = run(capture(func(i int) string {
		if i >= 250 {
			return ""
		}
		return strconv.FormatFloat(float64(i)*0.1, 'f', 2, 64)
	}))
	if fuel.Samples.Used == 0 || fuel.Samples.Rejected[timeAssumed] != 50 {
		t.Errorf("fuelling, the last 50 rows without a time: %d samples used, %d turned down for an assumed time, want 50; rejected %v", fuel.Samples.Used, fuel.Samples.Rejected[timeAssumed], fuel.Samples.Rejected)
	}
	if air.Samples.Used == 0 || air.Samples.Rejected[timeAssumed] != 50 {
		t.Errorf("airflow, the last 50 rows without a time: %d samples used, %d turned down for an assumed time, want 50; rejected %v", air.Samples.Used, air.Samples.Rejected[timeAssumed], air.Samples.Rejected)
	}
}

// The time since throttle and airflow last changed is zero on a row whose
// time is an assumption and on the first row after it, and runs on from
// there: rows 0 to 4 and 15 to 19 here, around ten rows with a time of
// their own. At the end of the log too, where no pause follows, an assumed
// row shows no steady running.
func TestTheTimeSinceTheLastChangeDoesNotRunOnAnAssumedTime(t *testing.T) {
	l := handLog("drive", 20, map[string]func(int) float64{logdata.TPS: konst(12), logdata.MAFVolts: konst(2)})
	l.TimeAssumed = make([]bool, 20)
	for i := range l.TimeAssumed {
		l.TimeAssumed[i] = i < 5 || i >= 15
	}
	pr := prepare(l, 15, 0.25)
	for i, q := range pr.quiet {
		want := 0.0
		if i > 5 && i < 15 {
			want = float64(i-5) * 0.1
		}
		if math.Abs(q-want) > 1e-9 {
			t.Errorf("row %d: %.3f s since the last change, want %.1f s", i, q, want)
		}
	}
}

// A lean reading on a row whose time is an assumption sizes nothing, but it
// is taken at its word as on a row of steady running, not only as part of a
// run of half a second or more: the fuelling check reports it, and so do
// the rules that hold timing and duty, which are the fuelling check's own.
// Here the last four rows of a steady pull read 12.5 % leaner than
// commanded: 0.4 s in all, enough for the finding (0.3 s) and short of a
// run.
func TestALeanReadingOnAnAssumedTimeStillCounts(t *testing.T) {
	_, cal := synth(t)
	for _, c := range []struct {
		name  string
		stamp func(i int) string
	}{
		{"a time on every row", timedRow},
		{"the last four rows without a time", untimedFrom(296)},
	} {
		l := leanEnd(t, cal, c.stamp, 296, 0.900)
		var marked []int
		for i, a := range l.TimeAssumed {
			if a {
				marked = append(marked, i)
			}
		}
		if want := c.name != "a time on every row"; want && fmt.Sprint(marked) != "[296 297 298 299]" || !want && marked != nil {
			t.Fatalf("%s: rows %v marked as assumed", c.name, marked)
		}
		opts := DefaultFuelOptions()
		p, err := Fuel(cal, []*logdata.Log{l}, opts)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Leaner than commanded under load") {
			t.Errorf("%s: the four lean readings are not reported; findings %v", c.name, p.Findings)
		}
	}
}

// A lean reading keeps its measured time when the wideband reads once more,
// on a row whose time is an assumption, long after it (Codex's report of
// 19:25 UTC on line 23au: one untimed 0.80 reading about 24.9 s after a
// measured lean reading changed the fuelling check's report from 1.0 s to
// 0.5 s and four readings whose time is an assumption). Here the wideband
// reads on the first 50 rows of a steady pull, the last ten of them lean,
// and on the last row, whose time is not written; the rows between have
// none. Neither the fuelling check's lean finding nor the MAF analysis's
// lean findings change with that last reading.
func TestALeanReadingKeepsItsTimeBesideAFarReadingOnAnAssumedTime(t *testing.T) {
	_, cal := synth(t)
	report := func(far bool) (fuel string, maf []string) {
		l := leanThenFar(t, cal, far)
		pf, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		pm, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range pm.Findings {
			if strings.Contains(strings.ToLower(f.Title), "lean") {
				maf = append(maf, f.Title+": "+f.Detail)
			}
		}
		return findingText(pf, "Leaner than commanded under load"), maf
	}
	fuel, maf := report(false)
	if !strings.HasPrefix(fuel, "For ") || strings.Contains(fuel, "whose time is an assumption") {
		t.Fatalf("without the last reading: %q", fuel)
	}
	fuelFar, mafFar := report(true)
	if fuelFar != fuel {
		t.Errorf("the fuelling check, with the last reading:\n%s\nwithout it:\n%s", fuelFar, fuel)
	}
	if strings.Join(mafFar, "\n") != strings.Join(maf, "\n") {
		t.Errorf("the MAF analysis, with the last reading:\n%s\nwithout it:\n%s", strings.Join(mafFar, "\n"), strings.Join(maf, "\n"))
	}
}

// leanThenFar is a steady pull like leanEnd's, with the wideband read on
// rows 0 to 49 only, lambda 0.900 on rows 40 to 49 and the commanded 0.80
// before, and the time of row 299 not written. With far, the wideband
// reads 0.80 on row 299 too.
func leanThenFar(t *testing.T, cal *model.Cal, far bool) *logdata.Log {
	t.Helper()
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	var csv strings.Builder
	fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
	for i := 0; i < 300; i++ {
		read := ""
		switch {
		case i >= 40 && i < 50:
			read = "0.900"
		case i < 40 || far && i == 299:
			read = "0.800"
		}
		stamp := timedRow(i)
		if i == 299 {
			stamp = ""
		}
		fmt.Fprintf(&csv, "%s,%.0f,%.3f,100,90,%.3f,0.80,0,0.00,0.88,%s\n", stamp, fb.Y[row], fb.X[col], volts, read)
	}
	l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range l.TimeAssumed {
		if a != (i == 299) {
			t.Fatalf("row %d marked as assumed: %v; want row 299 only", i, a)
		}
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), 0)
}

// leanEnd is a steady pull on one cell of the fuel map and one point of the
// MAF curve, 300 rows 0.1 s apart, with a wideband whose source is
// confirmed. It reads the commanded lambda 0.80, and lean (lambda) on the
// rows from row lean on. stamp writes the time of a row.
func leanEnd(t *testing.T, cal *model.Cal, stamp func(i int) string, lean int, lambda float64) *logdata.Log {
	t.Helper()
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	var csv strings.Builder
	fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
	for i := 0; i < 300; i++ {
		read := 0.800
		if i >= lean {
			read = lambda
		}
		fmt.Fprintf(&csv, "%s,%.0f,%.3f,100,90,%.3f,0.80,0,0.00,0.88,%.3f\n", stamp(i), fb.Y[row], fb.X[col], volts, read)
	}
	l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), 0)
}

// timedRow writes row i at i tenths of a second.
func timedRow(i int) string { return strconv.FormatFloat(float64(i)*0.1, 'f', 2, 64) }

// untimedFrom writes no time from row n on.
func untimedFrom(n int) func(i int) string {
	return func(i int) string {
		if i >= n {
			return ""
		}
		return timedRow(i)
	}
}

// A reading too lean to size a correction from holds the points of the MAF
// curve it falls on either way. On a row whose time is an assumption it is
// taken at its word as on a row of steady running: the warning is the one
// for steady running, not the one for a moment while throttle or airflow
// was changing. Here the last two rows read 27.5 % leaner than commanded.
func TestAVeryLeanReadingOnAnAssumedTimeIsTakenAtItsWord(t *testing.T) {
	_, cal := synth(t)
	for _, c := range []struct {
		name  string
		stamp func(i int) string
	}{
		{"a time on every row", timedRow},
		{"the last two rows without a time", untimedFrom(298)},
	} {
		p, err := MAF(cal, []*logdata.Log{leanEnd(t, cal, c.stamp, 298, 1.020)}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(p.Findings, "Wideband read very lean in power mode") || hasFinding(p.Findings, "very lean for a moment") {
			t.Errorf("%s: findings %v", c.name, p.Findings)
		}
	}
}

// The boost analysis sizes no duty from a row whose time is an assumption:
// whether boost was still changing there is worked out from that time. A
// drive with every row's time an assumption sizes nothing, and with the
// last 30 rows of its steady stretch so, it leaves those out.
func TestAnAssumedTimeSizesNoBoostCorrection(t *testing.T) {
	_, cal := synth(t)
	rs := offBoost(10)
	rs = append(rs, steady(cal, 60, 4800, -2, 5)...)
	rs = append(rs, offBoost(10)...)
	run := func(assumed func(i int) bool) *Proposal {
		t.Helper()
		l := monitoredBoostDrive("pull", rs, true)
		if assumed != nil {
			l.TimeAssumed = make([]bool, l.Len())
			for i := range l.TimeAssumed {
				l.TimeAssumed[i] = assumed(i)
			}
		}
		p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := run(nil)
	used := p.Samples.Used
	if used == 0 || p.Changes() == 0 {
		t.Fatalf("a time on every row: %d samples used, %d cell(s) changed; rejected %v", used, p.Changes(), p.Samples.Rejected)
	}
	p = run(func(int) bool { return true })
	if p.Samples.Used != 0 || p.Samples.Rejected[timeAssumed] == 0 || p.Changes() != 0 {
		t.Errorf("every row's time an assumption: %d samples used, %d cell(s) changed; rejected %v", p.Samples.Used, p.Changes(), p.Samples.Rejected)
	}
	p = run(func(i int) bool { return i >= 40 && i < 70 })
	if p.Samples.Rejected[timeAssumed] != 30 || p.Samples.Used >= used {
		t.Errorf("the last 30 rows of the steady stretch with an assumed time: %d samples used (%d with every row timed); rejected %v", p.Samples.Used, used, p.Samples.Rejected)
	}
}
