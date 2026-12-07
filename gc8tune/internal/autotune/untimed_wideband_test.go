package autotune

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// pullWithLateWideband is one of the captures of Codex's issue 24: a steady
// pull of 180 rows 0.1 s apart on one cell of the fuel map and one point of
// the MAF curve, commanded lambda 0.80, whose wideband controller reading
// (lam; empty for none) is in the last 40 rows only. With timed, every row
// holds its time. Without it the last 40 rows hold none: they are given
// times a usual step apart from the row before them, which are an
// assumption (user guide, "Which logs work").
func pullWithLateWideband(t *testing.T, cal *model.Cal, k int, lam string, timed bool) *logdata.Log {
	t.Helper()
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	var csv strings.Builder
	fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
	for i := 0; i < 180; i++ {
		stamp, read := timedRow(i), ""
		if i >= 140 {
			read = lam
			if !timed {
				stamp = ""
			}
		}
		fmt.Fprintf(&csv, "%s,%.0f,%.3f,100,90,%.3f,0.80,0,0.00,0.88,%s\n", stamp, fb.Y[row], fb.X[col], volts, read)
	}
	l, err := logdata.ParseCSV(fmt.Sprintf("capture-%d.csv", k), []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return nominalMixtureProtection(l)
}

// measuredClaims lists the findings that report what a wideband measured.
func measuredClaims(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		for _, part := range []string{"Wideband read", "Leaner than commanded", "Lean under load", "lean in power mode"} {
			if strings.Contains(f.Title, part) {
				out = append(out, f.Title)
				break
			}
		}
	}
	return out
}

// Codex's issue 24: twelve captures, each a pull whose wideband readings
// are all on rows whose time is an assumption. The controller's delay is
// 0.3 s, so the last three rows before those readings, whose times were
// read, lined up with readings of rows whose time is an assumption, and in
// Codex's captures 36 such samples changed two fuel cells and seven points
// of the MAF curve. A reading moved from or onto a row whose time is an
// assumption sizes nothing now; the samples are turned down for that, and
// a lean reading among them is still reported. The controls: the same
// captures with every time written size changes as before, and without
// the readings, or with a controller whose source is not confirmed,
// nothing is sized and nothing is said of a measured mixture.
func TestAReadingFromARowWhoseTimeIsAnAssumptionSizesNothing(t *testing.T) {
	_, cal := synth(t)
	run := func(lam string, timed, confirmed bool) (fuel, air *Proposal) {
		t.Helper()
		var logs []*logdata.Log
		for k := 0; k < 12; k++ {
			l := pullWithLateWideband(t, cal, k, lam, timed)
			if confirmed {
				l = knownMixtureSource(cal, l, 0.3)
			}
			logs = append(logs, l)
		}
		opts := DefaultFuelOptions()
		opts.Correct, opts.AllowLeaner = true, true
		fuel, err := Fuel(cal, logs, opts)
		if err != nil {
			t.Fatal(err)
		}
		air, err = MAF(cal, logs, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		return fuel, air
	}
	// The readings are 5 % leaner than commanded: enough to size more fuel
	// and more airflow, which no hold on a cell keeps from going in, and to
	// be reported as lean under load.
	const lean = "0.840"

	fuel, air := run(lean, true, true)
	if fuel.Samples.Used == 0 || fuel.Changes() == 0 || air.Samples.Used == 0 || air.Changes() == 0 {
		t.Fatalf("every time written: %d fuel samples used, %d cell(s) changed; %d airflow samples used, %d point(s) changed; rejected %v / %v",
			fuel.Samples.Used, fuel.Changes(), air.Samples.Used, air.Changes(), fuel.Samples.Rejected, air.Samples.Rejected)
	}
	if f := findingTitled(fuel.Findings, "Leaner than commanded under load"); f == nil || !strings.HasPrefix(f.Detail, "For ") || strings.Contains(f.Detail, "assumption") {
		t.Errorf("every time written: the lean finding is %+v, want one that says for how long", f)
	}

	fuel, air = run(lean, false, true)
	// 40 rows of each capture hold no time of their own, and at least the
	// three before them line up with readings of such rows.
	const turnedDown = 12 * (40 + 3)
	if fuel.Samples.Used != 0 || fuel.Changes() != 0 || fuel.Samples.Rejected[timeAssumed] < turnedDown {
		t.Errorf("fuelling, the readings on rows whose time is an assumption: %d samples used, %d cell(s) changed, %d turned down for an assumed time, want at least %d; rejected %v",
			fuel.Samples.Used, fuel.Changes(), fuel.Samples.Rejected[timeAssumed], turnedDown, fuel.Samples.Rejected)
	}
	if air.Samples.Used != 0 || air.Changes() != 0 || air.Samples.Rejected[timeAssumed] < turnedDown {
		t.Errorf("airflow, the readings on rows whose time is an assumption: %d samples used, %d point(s) changed, %d turned down for an assumed time, want at least %d; rejected %v",
			air.Samples.Used, air.Changes(), air.Samples.Rejected[timeAssumed], turnedDown, air.Samples.Rejected)
	}
	// The lean readings are reported all the same, counted and not timed.
	if f := findingTitled(fuel.Findings, "Leaner than commanded under load"); f == nil || !strings.HasPrefix(f.Detail, "On ") || !strings.Contains(f.Detail, "reading(s) under load whose time is an assumption,") {
		t.Errorf("the lean readings on rows whose time is an assumption: finding %+v", f)
	}

	for _, c := range []struct {
		name           string
		lam            string
		confirmed      bool
		timedAndUnused bool
	}{
		{"without the readings", "", true, false},
		{"a controller whose source is not confirmed", lean, false, false},
	} {
		for _, timed := range []bool{true, false} {
			fuel, air = run(c.lam, timed, c.confirmed)
			if fuel.Samples.Used != 0 || fuel.Changes() != 0 || air.Changes() != 0 {
				t.Errorf("%s, times written %v: %d fuel samples used, %d cell(s) and %d point(s) changed", c.name, timed, fuel.Samples.Used, fuel.Changes(), air.Changes())
			}
			if m := append(measuredClaims(fuel.Findings), measuredClaims(air.Findings)...); len(m) > 0 {
				t.Errorf("%s, times written %v: findings %q report a measured mixture", c.name, timed, m)
			}
		}
	}
}

// findingTitled returns the first finding whose title holds part, or nil.
func findingTitled(fs []Finding, part string) *Finding {
	for i := range fs {
		if strings.Contains(fs[i].Title, part) {
			return &fs[i]
		}
	}
	return nil
}

// A lean reading on a row whose time is an assumption is reported however
// short, and counted, not timed: how long it lasted is not known. Codex's
// issue 24 found one such reading reported as lasting 0.1 s, and ten as
// 1.0 s. Readings whose time was read are still timed, in the same finding
// where there are both.
func TestLeanReadingsWhoseTimeIsAnAssumptionAreCountedNotTimed(t *testing.T) {
	_, cal := synth(t)
	for _, c := range []struct {
		name   string
		stamp  func(i int) string
		lean   int
		lambda float64
		title  string
		want   string // how the finding begins
	}{
		{"one reading without a time", untimedFrom(299), 299, 0.900, "Leaner than commanded under load", "On 1 reading(s) under load whose time is an assumption, the wideband read"},
		{"ten readings without a time", untimedFrom(290), 290, 0.900, "Leaner than commanded under load", "On 10 reading(s) under load whose time is an assumption, the wideband read"},
		{"five readings with a time, five without", untimedFrom(295), 290, 0.900, "Leaner than commanded under load", "For 0.5 s under load, and on 5 reading(s) whose time is an assumption, the wideband read"},
		{"ten readings with a time", timedRow, 290, 0.900, "Leaner than commanded under load", "For 1.0 s under load the wideband read"},
		{"two very lean readings without a time", untimedFrom(298), 298, 1.080, "Wideband read very lean in power mode", "On 2 reading(s) in power mode whose time is an assumption, the wideband read"},
		{"two very lean readings with a time", timedRow, 298, 1.080, "Wideband read very lean in power mode", "For 0.2 s in power mode the wideband read"},
	} {
		p, err := Fuel(cal, []*logdata.Log{leanEnd(t, cal, c.stamp, c.lean, c.lambda)}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		f := findingTitled(p.Findings, c.title)
		if f == nil {
			t.Errorf("%s: no finding %q; findings %v", c.name, c.title, p.Findings)
			continue
		}
		if !strings.HasPrefix(f.Detail, c.want) {
			t.Errorf("%s: the finding reads %q, want it to begin %q", c.name, f.Detail, c.want)
		}
		if untimed := strings.Contains(c.want, "assumption"); untimed != strings.Contains(f.Detail, "How long the readings whose time is an assumption lasted is not known") {
			t.Errorf("%s: the finding reads %q; it should say that how long such readings lasted is not known exactly where there are some", c.name, f.Detail)
		}
	}
}

// A reading that is not known to belong to the moment of its row cannot be
// set aside as one taken while throttle or airflow was changing: like a
// reading on a row whose time is an assumption, it is taken at its word as
// on a row of steady running, by both checks. Here the throttle moves on
// the last five rows whose time was read, and the rows among them that line
// up with the readings 0.3 s later read 35 % leaner than commanded, for 0.4
// s at most. With every time written that is a lean reading for a moment
// while the throttle moved; without the last 40 times it is not known to
// be one.
func TestAVeryLeanReadingFromARowWhoseTimeIsAnAssumptionIsTakenAtItsWord(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	capture := func(timed bool) *logdata.Log {
		t.Helper()
		var csv strings.Builder
		fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
		for i := 0; i < 180; i++ {
			stamp, tps, read := timedRow(i), 100.0, "0.800"
			if i >= 135 && i < 140 {
				tps = 100 - 6*float64(i-134) // 60 % a second and more
			}
			if i >= 140 && i < 143 {
				read = "1.080"
			}
			if i >= 140 && !timed {
				stamp = ""
			}
			fmt.Fprintf(&csv, "%s,%.0f,%.3f,%g,90,%.3f,0.80,0,0.00,0.88,%s\n", stamp, fb.Y[row], fb.X[col], tps, volts, read)
		}
		l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return knownMixtureSource(cal, nominalMixtureProtection(l), 0.3)
	}
	for _, timed := range []bool{true, false} {
		logs := []*logdata.Log{capture(timed)}
		fuel, err := Fuel(cal, logs, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		air, err := MAF(cal, logs, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			check string
			p     *Proposal
		}{{"fuelling", fuel}, {"airflow", air}} {
			steady := hasFinding(c.p.Findings, "Wideband read very lean in power mode")
			moment := hasFinding(c.p.Findings, "Wideband read very lean for a moment in power mode")
			if steady == timed || moment != timed {
				t.Errorf("%s, times written %v: very lean as on steady running %v, for a moment %v; findings %v", c.check, timed, steady, moment, c.p.Findings)
			}
		}
		if f := findingTitled(fuel.Findings, "Wideband read very lean in power mode"); !timed && f != nil && !strings.HasPrefix(f.Detail, "On ") {
			t.Errorf("fuelling, the last 40 times left out: the finding reads %q, want a count of readings", f.Detail)
		}
	}
}

// Without the commanded mixture in the log, a reading is judged against the
// leanest mixture the ECU can have commanded there, and the finding of its
// own counts lean readings whose time is an assumption the same way. Here
// the last four rows of a steady pull read lambda 1.10, 10 % leaner than
// stoichiometric. (Three rows of 0.1 s can add up to a little less than
// 0.3 s: line 23aw of the work log.)
func TestLeanReadingsWithoutTheCommandedMixtureAreCountedWhereTheTimeIsAnAssumption(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	for _, c := range []struct {
		name  string
		stamp func(i int) string
		want  string
	}{
		{"a time on every row", timedRow, "For 0.4 s above 1.2 g/rev the wideband read"},
		{"the last four rows without a time", untimedFrom(296), "On 4 reading(s) above 1.2 g/rev whose time is an assumption, the wideband read"},
	} {
		var csv strings.Builder
		fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
		for i := 0; i < 300; i++ {
			read := 0.800
			if i >= 296 {
				read = 1.100
			}
			fmt.Fprintf(&csv, "%s,%.0f,%.3f,100,90,%.3f,0,0.00,0.88,%.3f\n", c.stamp(i), fb.Y[row], fb.X[col], volts, read)
		}
		l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		p, err := Fuel(cal, []*logdata.Log{knownMixtureSource(cal, nominalMixtureProtection(l), 0)}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		f := findingTitled(p.Findings, "Lean under load, commanded mixture not logged")
		if f == nil || !strings.HasPrefix(f.Detail, c.want) {
			t.Errorf("%s: finding %+v, want one that begins %q; findings %v", c.name, f, c.want, p.Findings)
		}
	}
}

// pickFlags takes the flags of the rows given, in their order, and leaves
// the flags as they are without a list.
func TestPickFlags(t *testing.T) {
	v := []bool{false, true, false, true, true}
	if got := pickFlags(v, []int{1, 2, 4}); fmt.Sprint(got) != "[true false true]" {
		t.Errorf("rows 1, 2 and 4: %v", got)
	}
	if got := pickFlags(v, nil); len(got) != len(v) || pickFlags(nil, []int{0}) != nil {
		t.Errorf("without a list: %v", got)
	}
}
