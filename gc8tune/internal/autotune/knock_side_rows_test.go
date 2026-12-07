package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The analyses set aside the rows that hold no engine channel (engine speed,
// load, airflow, MAF voltage, throttle): a second log merged in by time
// leaves such rows. In a log with no throttle and no airflow column, a row
// on which engine speed and load were not read is such a row too. The
// ignition analysis used to set it aside before it counted the rows that
// cannot be placed, so knock retard on it was seen by nothing: the cell got
// timing back, the result read "No knock to act on", and the note on knock
// events said that the retard "never stepped back".
//
// A row that holds a reading of knock retard, of fine knock learning or of
// the advance multiplier is no longer set aside by the ignition analysis. It
// counts as what it is: a row without engine speed or load. What the
// analysis makes of a log must not depend on whether the log also holds a
// throttle column.
//
// The log of each case: a minute at 4400 rpm and 1.94 g/rev, quiet and warm,
// on a tune 2° below its reference, with restoring switched on. On some rows
// engine speed and load were not read.
func TestRowsWithAKnockReadingAreNeverSetAside(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	nanv := math.NaN()

	type want struct {
		gains   bool   // the cell gets timing back
		title   string // a finding with this title ...
		holds   string // ... whose text holds this
		danger  bool   // the finding is one of the most serious kind
		notSaid string // the note on knock events must not hold this
	}
	for _, tc := range []struct {
		name string
		rows func(i int) bool // rows without engine speed and load
		// what the knock retard, the fine knock learning and the advance
		// multiplier read on those rows (NaN: nothing)
		knock, fine, iam float64
		want             want
	}{
		{"knock retard of -4.2° on three rows", func(i int) bool { return i >= 300 && i < 303 }, -4.2, nanv, nanv,
			want{title: "Knock retard on rows that cannot be placed", holds: "-4.2°", notSaid: "never stepped back"}},
		{"fine knock learning of -1.4° on three rows, and nothing else", func(i int) bool { return i >= 300 && i < 303 }, nanv, -1.4, nanv,
			want{title: "Knock retard on rows that cannot be placed", holds: "-1.4°", notSaid: "never stepped back"}},
		{"an advance multiplier of 0.6 on three rows, and nothing else", func(i int) bool { return i >= 300 && i < 303 }, nanv, nanv, 0.6,
			want{title: "Ignition advance multiplier dropped", holds: "0.60", danger: true}},
		{"a knock retard reading of zero on one row in six", func(i int) bool { return i%6 == 5 }, 0, 0, 1,
			want{title: "Engine speed or load missing on many rows", holds: "100 row(s)"}},
		{"a knock retard reading of zero on three rows", func(i int) bool { return i >= 300 && i < 303 }, 0, 0, 1,
			want{gains: true}},
	} {
		var texts []string
		for _, withTPS := range []bool{true, false} {
			c := quietCell(base)
			if !withTPS {
				delete(c, logdata.TPS)
			}
			gone, tcc := tc.rows, tc
			unless := func(on float64, v func(i int) float64) func(i int) float64 {
				return func(i int) float64 {
					if gone(i) {
						return on
					}
					return v(i)
				}
			}
			c[logdata.RPM] = unless(nanv, c[logdata.RPM])
			c[logdata.Load] = unless(nanv, c[logdata.Load])
			c[logdata.ECT] = unless(nanv, c[logdata.ECT])
			c[logdata.Knock] = unless(tcc.knock, c[logdata.Knock])
			c[logdata.FineKnock] = unless(tcc.fine, c[logdata.FineKnock])
			c[logdata.IAM] = unless(tcc.iam, c[logdata.IAM])
			p, err := Knock(cal, ref, []*logdata.Log{knockFixtureLog("drive", 600, c)}, restoring())
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			at := fmt.Sprintf("%s without engine speed and load (throttle column in the log: %v)", tc.name, withTPS)
			texts = append(texts, outcome(p, true))
			n, most := timingGains(p)
			if tc.want.gains != (n > 0) {
				t.Errorf("%s: %d cell(s) gain up to %.1f° (%v), wanted gains: %v. Summary: %q. Warnings: %v. Samples left out: %v", at, n, most, cellNames(base, gainedAt(p)), tc.want.gains, p.Summary, findings(p, Warn), p.Samples.Rejected)
			}
			if tc.want.title != "" {
				d := findingText(p, tc.want.title)
				if !strings.Contains(d, tc.want.holds) {
					t.Errorf("%s: the finding %q should hold %q, and reads %q. Summary: %q. Warnings: %v", at, tc.want.title, tc.want.holds, d, p.Summary, findings(p, Warn))
				}
				if tc.want.danger && !hasFinding(findingsOf(p, Danger), tc.want.title) {
					t.Errorf("%s: %q is not among the most serious findings: %v", at, tc.want.title, findings(p, Danger))
				}
			}
			if tc.want.notSaid != "" {
				if d := findingText(p, "No knock events"); strings.Contains(d, tc.want.notSaid) {
					t.Errorf("%s: the note on knock events says %q although the ECU held timing back on rows of this log: %q", at, tc.want.notSaid, d)
				}
			}
			if hasFinding(p.Findings, "Rows without an engine channel") {
				t.Errorf("%s: rows were set aside although each of them holds a knock reading: %q", at, findingText(p, "Rows without an engine channel"))
			}
			if p.Samples.Total != 600 {
				t.Errorf("%s: %d samples counted, the log has 600 rows", at, p.Samples.Total)
			}
		}
		if d := firstDifference(texts[0], texts[1]); d != "" {
			t.Errorf("%s: the result depends on whether the log holds a throttle column (first line: with, second: without)\n  %s", tc.name, d)
		}
	}
}

// findingsOf returns the findings of one severity.
func findingsOf(p *Proposal, sev string) []Finding {
	var out []Finding
	for _, f := range p.Findings {
		if f.Severity == sev {
			out = append(out, f)
		}
	}
	return out
}

// The same with two logs ticked, as in
// TestNothingIsRestoredWhileATickedLogCanBePlacedOnAlmostNoRow: one log is a
// minute of quiet running on a cell. The other is a drive on the same cell
// with -4.2° of knock retard on every row but the first, in which engine
// speed and load were read on the first row only. Without a throttle column
// in that log, 599 of its 600 rows used to be set aside, the log counted as
// one that was used, and the cell gained timing.
func TestALogPlacedOnItsFirstRowOnlyRulesOutRestoringWithoutAThrottleColumnToo(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	complete := knockFixtureLog("complete", 600, quietCell(base))
	firstRowOnly := func(v float64) func(i int) float64 {
		return func(i int) float64 {
			if i == 0 {
				return v
			}
			return math.NaN()
		}
	}
	for _, withTPS := range []bool{true, false} {
		c := quietCell(base)
		if !withTPS {
			delete(c, logdata.TPS)
		}
		c[logdata.RPM] = firstRowOnly(base.Y[9])
		c[logdata.Load] = firstRowOnly(base.X[9])
		c[logdata.Knock] = func(i int) float64 {
			if i == 0 {
				return 0
			}
			return -4.2
		}
		other := knockFixtureLog("other drive", 600, c)
		for _, logs := range [][]*logdata.Log{{complete, other}, {other, complete}} {
			p, err := Knock(cal, ref, logs, restoring())
			if err != nil {
				t.Fatal(err)
			}
			at := fmt.Sprintf("a quiet log and a drive on the same cell with engine speed and load read on its first row only and -4.2° of knock retard on the 599 rows after it, both ticked (throttle column in that log: %v; first log: %s)", withTPS, logs[0].Name)
			if n, most := timingGains(p); n > 0 {
				t.Errorf("%s: %d cell(s) gain up to %.1f° (%v). Summary: %q. Warnings: %v. Samples left out: %v", at, n, most, cellNames(base, gainedAt(p)), p.Summary, findings(p, Warn), p.Samples.Rejected)
			}
			if w := findingText(p, "Knock retard on rows that cannot be placed"); !strings.Contains(w, "other drive") || !strings.Contains(w, "599 row(s)") {
				t.Errorf("%s: no warning about the retard on rows that cannot be placed names the log and its 599 rows: %q", at, w)
			}
			if w := findingText(p, "Engine speed or load missing on many rows"); !strings.Contains(w, "other drive") {
				t.Errorf("%s: no warning says that most rows of the log cannot be placed: %q", at, w)
			}
		}
	}
}

// Rows of a second source are still set aside by the ignition analysis: a
// wideband log merged in by time leaves rows that hold a wideband reading
// and nothing else, as many as the ECU wrote. They hold no knock reading,
// they are not rows without engine speed "of the drive", and the result is
// that of the log before the merge. The note that counts them says which
// readings would have kept a row.
func TestTheIgnitionAnalysisStillSetsAsideTheRowsOfASecondSource(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	c := quietCell(base)
	c[logdata.Lambda] = konst(.8)
	c[logdata.RPM] = func(i int) float64 {
		if i == 0 {
			return 0
		}
		return base.Y[9]
	}
	asLogged := knockFixtureLog("drive", 600, c)
	p, err := Knock(cal, ref, []*logdata.Log{asLogged}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	q, err := Knock(cal, ref, []*logdata.Log{merged(asLogged, 0.04)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingGains(p); n != 1 {
		t.Fatalf("the log as it was logged: %d cell(s) gain timing, wanted the one the engine ran on. Summary: %q", n, p.Summary)
	}
	if d := firstDifference(outcome(p, true), outcome(q, true)); d != "" {
		t.Errorf("the merged log is not analysed like the log it was made from\n  %s", d)
	}
	note := findingText(q, "Rows without an engine channel")
	for _, part := range []string{"600 row(s) in 1 log(s)", "hold no reading of engine speed, load, airflow, MAF voltage or throttle, and none of knock retard, fine knock learning or the ignition advance multiplier."} {
		if !strings.Contains(note, part) {
			t.Errorf("the note on the rows that were set aside should hold %q, and reads %q", part, note)
		}
	}
	if q.Samples.Rejected["row without an engine channel"] != 600 || q.Samples.Total != 1200 {
		t.Errorf("samples of the merged log: %d in all, %d set aside; wanted 1200 and 600", q.Samples.Total, q.Samples.Rejected["row without an engine channel"])
	}
	// Boost also keeps rows with independent knock evidence.
	b, err := Boost(cal, []*logdata.Log{merged(asLogged, 0.04)}, DefaultBoostOptions())
	if err == nil {
		if note := findingText(b, "Rows without an engine channel"); !strings.Contains(note, "knock") {
			t.Errorf("the boost analysis' note on rows that were set aside omits knock readings: %q", note)
		}
	}
}
