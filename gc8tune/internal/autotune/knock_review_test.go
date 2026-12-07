package autotune

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// Tests for what the second review found in the ignition analysis: readings
// that are missing or not understood, knock-free time credited to cells the
// engine only grazed, restored timing repeated past the reference in a
// variant map, and a summary that did not match the cells.

// knockFixtureLog holds mixture and boost on command so the event location,
// amount removed and restoration checks can be tested independently.
func knockFixtureLog(name string, rows int, cols map[string]func(int) float64) *logdata.Log {
	for key, v := range map[string]float64{logdata.Lambda: .8, logdata.LambdaTarget: .8, logdata.MAP: 190, logdata.BoostTarget: 190, logdata.Baro: 100, logdata.InjDuty: 55} {
		if _, ok := cols[key]; !ok {
			cols[key] = konst(v)
		}
	}
	return handLog(name, rows, cols)
}

// lowerAll takes deg off every cell of the given maps.
func lowerAll(t *testing.T, f *tune.File, deg float64, ids ...string) {
	t.Helper()
	for _, id := range ids {
		m := f.Map(id)
		for r := 0; r < m.Rows(); r++ {
			for c := 0; c < m.Cols(); c++ {
				if _, err := m.Set(r, c, m.Value(r, c)-deg); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// lowerBlock takes deg off the cells between 2400 and 3600 rpm and 0.6 and
// 1.0 g/rev, where a mixed drive spends much of its time.
func lowerBlock(t *testing.T, f *tune.File, id string, deg float64) {
	t.Helper()
	tb := model.Bind(f).Table(id)
	m := f.Map(id)
	for r, rpm := range tb.Y {
		for c, load := range tb.X {
			if rpm >= 2400 && rpm <= 3600 && load >= 0.6 && load <= 1.0 {
				if _, err := m.Set(r, c, tb.Z[r][c]-deg); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// timingGains counts the cells of any map that gain timing.
func timingGains(p *Proposal) (n int, most float64) {
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New > c.Old {
				n++
				most = math.Max(most, c.New-c.Old)
			}
		}
	}
	return
}

// timingCuts adds up, per cell position, what the two main spark maps give
// up, and returns the number of positions and the largest sum.
func timingCuts(p *Proposal) (n int, most float64) {
	sum := map[[2]int]float64{}
	for _, mc := range p.Maps {
		if mc.MapID != model.SparkBase && mc.MapID != model.SparkLearned {
			continue
		}
		for _, c := range mc.Cells {
			if c.New < c.Old {
				sum[[2]int{c.Row, c.Col}] += c.Old - c.New
			}
		}
	}
	for _, v := range sum {
		n++
		most = math.Max(most, v)
	}
	return
}

// knockingDrive returns a tune that runs 3° less timing than its reference
// everywhere, the reference, and a drive of an engine that still knocks on it
// between 3800 and 5400 rpm above 1.9 g/rev.
func knockingDrive(t *testing.T) (cal, ref *model.Cal, l *logdata.Log) {
	t.Helper()
	f, _ := synth(t)
	_, ref = synth(t)
	_, c0 := synth(t)
	lowerAll(t, f, 3, model.SparkBase, model.SparkBaseB, "base_spark_aet")
	cal = model.Bind(f)
	tr := sim.DefaultTruth()
	tr.KnockLimit = func(rpm, load float64) float64 {
		if load > 1.9 && rpm > 3800 && rpm < 5400 {
			return c0.Spark(rpm, load, 1) - 3.5
		}
		return 90
	}
	e := sim.NewEngine(cal, tr, 31)
	l = e.Drive("knocking", sim.MixedDrive(4))
	if e.Events < 4 {
		t.Fatalf("the simulated engine only knocked %d times", e.Events)
	}
	return cal, ref, l
}

func blank(l *logdata.Log, keep func(i int) bool, keys ...string) {
	for _, k := range keys {
		d := l.Channel(k).Data
		for i := range d {
			if !keep(i) {
				d[i] = math.NaN()
			}
		}
	}
}

func restoring() KnockOptions {
	opt := DefaultKnockOptions()
	opt.Advance = true
	return opt
}

// nothingRestored returns the detail of the "Nothing restored" finding.
func nothingRestored(t *testing.T, p *Proposal) string {
	t.Helper()
	for _, f := range p.Findings {
		if f.Title == "Nothing restored" {
			return f.Detail
		}
	}
	t.Fatalf("no finding says why nothing was restored; findings: %v", findings(p, Warn))
	return ""
}

// A column that is there but empty says nothing. It used to read as "no
// knock, multiplier at its maximum", and timing was restored on the strength
// of it, also where the engine had knocked.
func TestKnockNeedsAReading(t *testing.T) {
	cal, ref, l := knockingDrive(t)
	p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingCuts(p); n == 0 {
		t.Fatalf("with every reading in place the knock should be acted on: %s", p.Summary)
	}

	// The knock retard column empty, the rest in place.
	blank(l, func(int) bool { return false }, logdata.Knock)
	p, err = Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, most := timingGains(p); n > 0 {
		t.Errorf("%d cell(s) gain up to %.1f° from a log without a single knock retard reading", n, most)
	}
	if f := finding(p.Findings, "Knock retard not logged", ""); f == nil || f.Severity != Warn {
		t.Errorf("no warning that the knock retard was not logged: %v", findings(p, Warn))
	}
	if d := nothingRestored(t, p); !strings.Contains(d, "knock retard channel") {
		t.Errorf("the reason for restoring nothing should be the missing knock retard: %s", d)
	}
	if f := finding(p.Findings, "No knock events", ""); f != nil && strings.Contains(f.Detail, "never stepped back") {
		t.Errorf("without a knock reading nothing can be said about steps of the retard: %s", f.Detail)
	}

	// All three columns empty: there is nothing to analyse.
	blank(l, func(int) bool { return false }, logdata.FineKnock, logdata.IAM)
	if _, err = Knock(cal, ref, []*logdata.Log{l}, restoring()); err == nil {
		t.Fatal("a log without one knock reading was analysed")
	} else if !strings.Contains(err.Error(), "empty") {
		t.Errorf("the refusal should say that the column is empty: %v", err)
	}
}

// A knock reading on every fifth row: knock is still found from the readings
// that are there, the gaps are reported, and nothing is restored.
func TestKnockSparseReadings(t *testing.T) {
	cal, ref, l := knockingDrive(t)
	blank(l, func(i int) bool { return i%5 == 0 }, logdata.Knock, logdata.FineKnock, logdata.IAM)
	p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingCuts(p); n == 0 {
		t.Errorf("the readings that are left show knock, yet no timing is removed: %s", p.Summary)
	}
	if n, most := timingGains(p); n > 0 {
		t.Errorf("%d cell(s) gain up to %.1f° although four rows in five hold no knock reading", n, most)
	}
	if f := finding(p.Findings, "Knock retard missing on many rows", ""); f == nil || f.Severity != Warn {
		t.Errorf("no warning about the missing readings: %v", findings(p, Warn))
	}
	if d := nothingRestored(t, p); !strings.Contains(d, "nine rows in ten") {
		t.Errorf("the reason for restoring nothing should be the missing readings: %s", d)
	}
	if p.Samples.Rejected["no knock reading on the row"] == 0 {
		t.Errorf("rows without a reading are not counted as left out: %v", p.Samples.Rejected)
	}
	if p.Samples.Used+p.Samples.Rejected["no knock reading on the row"] > p.Samples.Total {
		t.Errorf("the sample counts do not add up: %+v", p.Samples)
	}
}

// A knock column that counts the other way (retard as a positive number)
// used to read as a drive without knock: every reading was clipped to zero.
func TestKnockReadingsAboveZero(t *testing.T) {
	cal, ref, l := knockingDrive(t)
	kn := l.Channel(logdata.Knock).Data
	flipped := 0
	for i := range kn {
		if kn[i] < 0 {
			flipped++
		}
		kn[i] = -kn[i]
	}
	if flipped == 0 {
		t.Fatal("the drive holds no knock retard")
	}
	fk := l.Channel(logdata.FineKnock).Data
	for i := range fk {
		fk[i] = 0
	}
	p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, most := timingGains(p); n > 0 {
		t.Errorf("%d cell(s) gain up to %.1f° from a log whose knock column is not understood", n, most)
	}
	f := finding(p.Findings, "Knock readings above zero", "")
	if f == nil || f.Severity != Warn {
		t.Fatalf("no warning about the readings above zero: %v", findings(p, Warn))
	}
	if d := nothingRestored(t, p); !strings.Contains(d, "above zero") {
		t.Errorf("the reason for restoring nothing should be the readings above zero: %s", d)
	}
	if g := finding(p.Findings, "No knock events", ""); g != nil && strings.Contains(g.Detail, "never stepped back") {
		t.Errorf("rows were left out, so \"never\" is more than the log shows: %s", g.Detail)
	}
	text := p.Summary
	for _, f := range p.Findings {
		text += " " + f.Detail
	}
	if strings.Contains(text, "-0.0") {
		t.Errorf("a depth is printed as -0.0: %s", text)
	}

	// Without the fine learning channel such a row holds nothing this module
	// can use, and it is counted as left out.
	h := knockFixtureLog("other way round", 300, map[string]func(i int) float64{
		logdata.RPM:  konst(4500),
		logdata.Load: konst(2.0),
		logdata.TPS:  konst(100),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i >= 100 && i < 150 {
				return 4.2
			}
			return 0
		},
		logdata.IAM: konst(1),
	})
	p, err = Knock(cal, ref, []*logdata.Log{h}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Samples.Rejected["knock reading above zero"]; got != 50 {
		t.Errorf("%d rows counted as left out for a reading above zero, 50 hold one: %v", got, p.Samples.Rejected)
	}
	if p.Changes() != 0 {
		t.Errorf("%d cell(s) change on the strength of readings that are not understood: %s", p.Changes(), p.Summary)
	}
}

// Quiet running only counts when the row shows all of it: a warm engine, the
// feedback retard at zero, no learned retard and the multiplier at 1.
func TestKnockRestoreNeedsEveryChannel(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	cols := func() map[string]func(i int) float64 {
		return map[string]func(i int) float64{
			logdata.RPM:       konst(base.Y[9]),
			logdata.Load:      konst(base.X[9]),
			logdata.TPS:       konst(70),
			logdata.ECT:       konst(90),
			logdata.Knock:     konst(0),
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}
	}
	run := func(name string, c map[string]func(i int) float64) *Proposal {
		t.Helper()
		p, err := Knock(cal, ref, []*logdata.Log{knockFixtureLog(name, 600, c)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := run("everything logged", cols())
	if n, _ := timingGains(p); n == 0 {
		t.Fatalf("a minute of quiet, warm running on a cell 2° below the reference restores nothing: %s", p.Summary)
	}
	for _, c := range p.Maps[0].Cells {
		if c.Row != 9 || c.Col != 9 {
			t.Errorf("timing restored at cell %d,%d; the engine ran on cell 9,9 only", c.Row, c.Col)
		}
	}

	for _, tc := range []struct {
		name, drop, why, note string
	}{
		{"no coolant temperature", logdata.ECT, "coolant", "Coolant temperature not logged"},
		{"no fine knock learning", logdata.FineKnock, "fine knock learning", "Fine knock learning not logged"},
		{"no multiplier", logdata.IAM, "multiplier", "IAM not logged"},
	} {
		c := cols()
		delete(c, tc.drop)
		p := run(tc.name, c)
		if n, most := timingGains(p); n > 0 {
			t.Errorf("%s: %d cell(s) gain up to %.1f°", tc.name, n, most)
		}
		if d := nothingRestored(t, p); !strings.Contains(d, tc.why) {
			t.Errorf("%s: the reason for restoring nothing should name it: %s", tc.name, d)
		}
		if !hasFinding(p.Findings, tc.note) {
			t.Errorf("%s: finding %q is missing", tc.name, tc.note)
		}
	}

	// A cold engine: the channel is there and says the running does not count.
	c := cols()
	c[logdata.ECT] = konst(20)
	if n, _ := timingGains(run("cold", c)); n > 0 {
		t.Errorf("%d cell(s) gain timing from running at 20 °C", n)
	}

	// Retard the ECU has memorised for the zone: with the channel the cell
	// loses timing, without it the same running must not add any.
	c = cols()
	c[logdata.FineKnock] = konst(-2.8)
	p = run("learned retard", c)
	if n, _ := timingCuts(p); n == 0 {
		t.Errorf("2.8° of learned retard is not acted on: %s", p.Summary)
	}
	if n, _ := timingGains(p); n > 0 {
		t.Errorf("%d cell(s) gain timing on a zone with learned retard", n)
	}
	delete(c, logdata.FineKnock)
	if n, _ := timingGains(run("learned retard not logged", c)); n > 0 {
		t.Errorf("%d cell(s) gain timing once the fine learning channel is left out of the log", n)
	}
}

// A ticked log that cannot be used at all says nothing about knock on the
// cells it ran on, so it stands in the way of restoring timing as a log
// without the knock retard does. It used to be skipped with a warning, and
// timing was restored on the strength of the other log alone.
func TestNothingIsRestoredWhileATickedLogCannotBeUsed(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	cols := func() map[string]func(i int) float64 {
		return map[string]func(i int) float64{
			logdata.RPM:       konst(base.Y[9]),
			logdata.Load:      konst(base.X[9]),
			logdata.TPS:       konst(70),
			logdata.ECT:       konst(90),
			logdata.Knock:     konst(0),
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}
	}
	// A minute of quiet, warm running on a cell 2° below the reference.
	complete := knockFixtureLog("complete", 600, cols())
	p, err := Knock(cal, ref, []*logdata.Log{complete}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingGains(p); n == 0 {
		t.Fatalf("the complete log alone restores nothing, so this test shows nothing: %s", p.Summary)
	}
	without := func(keys ...string) map[string]func(i int) float64 {
		c := cols()
		for _, k := range keys {
			delete(c, k)
		}
		return c
	}
	empty := func(keys ...string) map[string]func(i int) float64 {
		c := cols()
		for _, k := range keys {
			c[k] = konst(math.NaN())
		}
		return c
	}
	// The other log is a drive on the same cell from which nothing can be
	// read about knock there.
	for _, tc := range []struct {
		what string
		cols map[string]func(i int) float64
	}{
		{"has no knock retard and no fine learning column", without(logdata.Knock, logdata.FineKnock)},
		{"has both knock columns empty on every row", empty(logdata.Knock, logdata.FineKnock)},
		{"has no engine speed column", without(logdata.RPM)},
		{"has its engine speed column empty on every row", empty(logdata.RPM)},
	} {
		other := knockFixtureLog("other drive", 600, tc.cols)
		p, err := Knock(cal, ref, []*logdata.Log{complete, other}, restoring())
		if err != nil {
			t.Fatalf("a quiet log and one that %s: %v", tc.what, err)
		}
		if n, most := timingGains(p); n > 0 {
			t.Errorf("a quiet log and one that %s, both ticked: %d cell(s) gain up to %.1f°. Summary: %s. Warnings: %v", tc.what, n, most, p.Summary, findings(p, Warn))
		}
		if !hasFinding(p.Findings, "Log skipped") {
			t.Errorf("a quiet log and one that %s, both ticked: no warning that the second log was skipped: %v", tc.what, findings(p, Warn))
		}
		if d := findingText(p, "Nothing restored"); !strings.Contains(d, "other drive") || !strings.Contains(d, "knock") {
			t.Errorf("a quiet log and one that %s, both ticked: the reason for restoring nothing should name that log and the knock it cannot show; got %q", tc.what, d)
		}
	}
}

// Knock-free time counts for the cell the engine ran nearest to. A cell that
// carried a sixteenth of each sample used to collect enough "time" in a
// minute to have timing restored at a load the engine never reached.
func TestKnockRestoresOnlyTheNearestCell(t *testing.T) {
	quiet := func(n int, rpm, load func(i int) float64) *logdata.Log {
		return withReadings(handLog("cruise", n, map[string]func(i int) float64{
			logdata.RPM:       rpm,
			logdata.Load:      load,
			logdata.TPS:       konst(30),
			logdata.ECT:       konst(90),
			logdata.Knock:     konst(0),
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}))
	}

	// Only the cells from 1.3 g/rev up run less timing than the reference;
	// the engine cruises at 1.15 g/rev, next to the 1.14 g/rev column.
	f, _ := synth(t)
	_, ref := synth(t)
	base := model.Bind(f).Table(model.SparkBase)
	bm := f.Map(model.SparkBase)
	for r := range base.Y {
		for c, load := range base.X {
			if load >= 1.29 {
				if _, err := bm.Set(r, c, base.Z[r][c]-2); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	cal := model.Bind(f)
	p, err := Knock(cal, ref, []*logdata.Log{quiet(600, konst(3200), konst(1.15))}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	for _, mc := range p.Maps {
		for _, ch := range mc.Cells {
			if ch.New > ch.Old {
				t.Errorf("%s: timing added at %.0f rpm / %.2f g/rev; the highest load in the log is 1.15 g/rev", mc.MapID, base.Y[ch.Row], base.X[ch.Col])
			}
		}
	}
	var far float64
	for r := range base.Y {
		for c, load := range base.X {
			if load >= 1.29 {
				far = math.Max(far, p.Maps[0].Evidence[r][c].Seconds)
			}
		}
	}
	if far < 3 {
		t.Fatalf("the 1.3 g/rev column should carry more than 3 s of weighted time for this test to mean anything, it carries %.1f s", far)
	}

	// Every cell below the reference: the cell the engine ran nearest to is
	// restored, the three it shared each sample with are not.
	f, _ = synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal = model.Bind(f)
	const r, c = 7, 9
	rpm := base.Y[r] + 0.3*(base.Y[r+1]-base.Y[r])
	load := base.X[c] + 0.3*(base.X[c+1]-base.X[c])
	p, err = Knock(cal, ref, []*logdata.Log{quiet(1200, konst(rpm), konst(load))}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	got := 0
	for _, mc := range p.Maps {
		for _, ch := range mc.Cells {
			if ch.New <= ch.Old {
				continue
			}
			got++
			if ch.Row != r || ch.Col != c {
				t.Errorf("%s: timing added at %.0f rpm / %.2f g/rev; the engine ran at %.0f rpm / %.2f g/rev, nearest to %.0f rpm / %.2f g/rev",
					mc.MapID, base.Y[ch.Row], base.X[ch.Col], rpm, load, base.Y[r], base.X[c])
			}
		}
	}
	if got == 0 {
		t.Errorf("two minutes nearest to one cell restore nothing there: %s", p.Summary)
	}
}

// Two cells side by side, each with its own knock-free running, are both
// restored: which one comes first in the map decides nothing. A cell beside
// one that knocked is left alone.
func TestKnockRestoreDoesNotDependOnCellOrder(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const r, c = 7, 4
	cols := func(knock func(i int) float64) map[string]func(i int) float64 {
		return map[string]func(i int) float64{
			logdata.RPM: konst(base.Y[r]),
			logdata.Load: func(i int) float64 {
				if i < 300 {
					return base.X[c]
				}
				return base.X[c+1]
			},
			logdata.TPS:       konst(60),
			logdata.ECT:       konst(90),
			logdata.Knock:     knock,
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}
	}
	restored := func(p *Proposal) map[[2]int]bool {
		m := map[[2]int]bool{}
		for _, ch := range p.Maps[0].Cells {
			if ch.New > ch.Old {
				m[[2]int{ch.Row, ch.Col}] = true
			}
		}
		return m
	}

	p, err := Knock(cal, ref, []*logdata.Log{knockFixtureLog("two cells", 600, cols(konst(0)))}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if got := restored(p); !got[[2]int{r, c}] || !got[[2]int{r, c + 1}] || len(got) != 2 {
		t.Errorf("half a minute of quiet running on each of two neighbouring cells should restore both and nothing else, restored: %v", got)
	}

	// The second cell knocks hard once: it loses timing, and its neighbour
	// is not given any.
	p, err = Knock(cal, ref, []*logdata.Log{withReadings(handLog("second cell knocks", 600, cols(func(i int) float64 {
		if i >= 450 && i < 500 {
			return -4.2
		}
		return 0
	})))}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if got := restored(p); len(got) != 0 {
		t.Errorf("timing restored beside a cell that knocked: %v", got)
	}
	if n, _ := timingCuts(p); n == 0 {
		t.Errorf("a 4.2° knock event is not acted on: %s", p.Summary)
	}
}

// Restored timing is repeated in a variant map no further than the reference
// holds in that map. The variant used to follow the main map past its own
// reference.
func TestKnockMirroredRestoreStaysWithinTheReference(t *testing.T) {
	fr, _ := synth(t)
	lowerBlock(t, fr, model.SparkBaseB, 2) // the reference runs less timing in set B
	ref := model.Bind(fr)
	f, _ := synth(t)
	lowerBlock(t, f, model.SparkBase, 2)
	lowerBlock(t, f, model.SparkBaseB, 2)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	c := quietCell(base)
	c[logdata.RPM], c[logdata.Load] = konst(2800), konst(.82)
	l := knockFixtureLog("quiet", 600, c)
	p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	main := 0
	for _, mc := range p.Maps {
		rt := ref.Table(mc.MapID)
		for _, c := range mc.Cells {
			if c.New > c.Old && mc.MapID == model.SparkBase {
				main++
			}
			if c.New > c.Old && c.New > rt.Z[c.Row][c.Col]+1e-9 {
				t.Errorf("%s[%d][%d]: %v -> %v, the reference holds %v there", mc.MapID, c.Row, c.Col, c.Old, c.New, rt.Z[c.Row][c.Col])
			}
		}
	}
	if main == 0 {
		t.Fatalf("nothing was restored in the main map, so the test shows nothing: %s", p.Summary)
	}
	if !hasFinding(p.Findings, "Restored timing not repeated in full") {
		t.Errorf("no note that the variant map was held back: %v", findings(p, Info))
	}
}

// With the learned-advance map as the only target, a cell can give up less
// than the knock called for, or nothing. The summary and the reasons used to
// state what was wanted.
func TestKnockSummaryMatchesTheCells(t *testing.T) {
	f, cal := synth(t)
	_, c0 := synth(t)
	tr := sim.DefaultTruth()
	tr.KnockLimit = func(rpm, load float64) float64 {
		if rpm > 2500 && rpm < 3500 && load > 0.55 && load < 0.9 {
			return c0.Spark(rpm, load, 1) - 2.5
		}
		return 90
	}
	l := sim.NewEngine(cal, tr, 31).Drive("knock", sim.MixedDrive(4))
	opt := DefaultKnockOptions()
	opt.Target = "learned"
	p, err := Knock(cal, nil, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	n, most := timingCuts(p)
	if n == 0 {
		t.Fatalf("no timing removed: %s", p.Summary)
	}
	if want := fmt.Sprintf("Timing would be reduced in %d cell(s) by up to %.1f°.", n, most); p.Summary != want {
		t.Errorf("summary %q, the cells say %q", p.Summary, want)
	}
	if !hasFinding(p.Findings, "Not all timing could be removed") {
		t.Errorf("no warning that the learned map could not give all of it: %v", findings(p, Warn))
	}
	short := 0
	for _, mc := range p.Maps {
		if mc.MapID == model.SparkBase && len(mc.Cells) > 0 {
			t.Errorf("the base map changes although the learned map was chosen as the target")
		}
		if mc.MapID != model.SparkLearned {
			continue
		}
		for _, c := range mc.Cells {
			if c.New < -1e-9 {
				t.Errorf("learned advance taken below zero at %d,%d: %v", c.Row, c.Col, c.New)
			}
			if c.New == 0 && !strings.Contains(c.Reason, "is all the learned-advance map holds to give here") {
				short++
			}
		}
	}
	if short == n {
		t.Errorf("no reason says that the cell gave less than the knock called for")
	}

	// The learned map empty: nothing can be removed, and the result says so
	// instead of counting cells that do not change.
	lm := f.Map(model.SparkLearned)
	for r := 0; r < lm.Rows(); r++ {
		for c := 0; c < lm.Cols(); c++ {
			if _, err := lm.Set(r, c, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	cal = model.Bind(f)
	p, err = Knock(cal, nil, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Fatalf("%d cell(s) change although the learned map holds nothing to give", p.Changes())
	}
	if !strings.Contains(p.Summary, "nothing is removed") || !strings.Contains(p.Summary, "learned-advance map") {
		t.Errorf("the summary should say that nothing is removed and why: %s", p.Summary)
	}
}

// A step of the retard is found against the last reading that could be
// placed on the map, also when a row without engine speed lies between.
func TestKnockStepAcrossARowWithoutEngineSpeed(t *testing.T) {
	_, cal := synth(t)
	l := knockFixtureLog("pull", 200, map[string]func(i int) float64{
		logdata.RPM: func(i int) float64 {
			if i >= 100 && i <= 102 {
				return math.NaN()
			}
			return 4500
		},
		logdata.Load: konst(2.0),
		logdata.TPS:  konst(100),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i >= 100 {
				return -4.2
			}
			return 0
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := p.Extra["eventsTotal"].(int); n != 1 {
		t.Errorf("%d knock event(s) found, the retard stepped back once: %s", n, p.Summary)
	}
	if n, _ := timingCuts(p); n == 0 {
		t.Errorf("a 4.2° step is not acted on: %s", p.Summary)
	}
}

// A log with the fine knock learning but without the knock retard is used
// for what it shows, and says what it cannot show.
func TestKnockLogWithFineLearningOnly(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	l := knockFixtureLog("fine only", 600, map[string]func(i int) float64{
		logdata.RPM:       konst(base.Y[9]),
		logdata.Load:      konst(base.X[9]),
		logdata.TPS:       konst(70),
		logdata.ECT:       konst(90),
		logdata.FineKnock: konst(-1.4),
		logdata.IAM:       konst(1),
	})
	p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingCuts(p); n != 1 {
		t.Errorf("1.4° of learned retard on one cell should take timing out of that cell: %s", p.Summary)
	}
	if n, _ := timingGains(p); n > 0 {
		t.Errorf("%d cell(s) gain timing from a log without the knock retard", n)
	}
	if f := finding(p.Findings, "Knock retard not logged", ""); f == nil {
		t.Errorf("no warning that the knock retard is missing: %v", findings(p, Warn))
	}
	if f := finding(p.Findings, "No knock events", ""); f == nil || !strings.Contains(f.Detail, "cannot be found") {
		t.Errorf("the result should say that events cannot be found in this log: %+v", f)
	}
}

// The base map at the lowest value it can hold: nothing more is taken out,
// and the result does not count the cell as reduced.
func TestKnockBaseMapAtItsLowestValue(t *testing.T) {
	f, _ := synth(t)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	lo, _ := cal.Defs.Map(model.SparkBase).Bounds()
	if math.IsInf(lo, 0) {
		t.Skip("the base spark map has no lower bound")
	}
	for _, id := range []string{model.SparkBase} {
		for _, rc := range [][2]int{{8, 9}, {9, 9}, {10, 9}, {8, 8}, {9, 8}, {10, 8}, {8, 10}, {9, 10}, {10, 10}} {
			setCell(t, f, id, rc[0], rc[1], lo)
		}
	}
	cal = model.Bind(f)
	l := knockFixtureLog("pull", 200, map[string]func(i int) float64{
		logdata.RPM:  konst(base.Y[9]),
		logdata.Load: konst(base.X[9]),
		logdata.TPS:  konst(100),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i >= 100 {
				return -4.2
			}
			return 0
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	opt := DefaultKnockOptions()
	opt.Target = "base"
	p, err := Knock(cal, nil, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	if p.Changes() != 0 {
		t.Fatalf("%d cell(s) change although the base map is at its lowest value", p.Changes())
	}
	if !strings.Contains(p.Summary, "lowest value") {
		t.Errorf("the summary should say that the map is at its lowest value: %s", p.Summary)
	}
	if f := finding(p.Findings, "Base spark map at its lowest value", ""); f == nil || f.Severity != Warn {
		t.Errorf("no warning about the map at its lowest value: %v", findings(p, Warn))
	}
}

// The whole way from a file to the result: a log whose time column is a
// date and time with a zone, a twelve-hour clock, or text that is no time at
// all. Every row of such a log used to count as the start of a recording,
// so that a step of the knock retard was never seen and the result read "No
// knock activity".
func TestKnockIsSeenWhateverTheTimeColumnLooksLike(t *testing.T) {
	_, cal := synth(t)
	for name, stamp := range map[string]func(i int) string{
		"seconds":           func(i int) string { return fmt.Sprintf("%.1f", float64(i)*0.1) },
		"ISO 8601 with Z":   func(i int) string { return fmt.Sprintf("2026-07-04T15:%02d:%04.1fZ", 30+i/600, float64(i%600)*0.1) },
		"twelve-hour clock": func(i int) string { return fmt.Sprintf("7/4/2026 3:%02d:%04.1f PM", 30+i/600, float64(i%600)*0.1) },
		"no time at all":    func(i int) string { return fmt.Sprintf("row %d", i) },
	} {
		var b bytes.Buffer
		b.WriteString("Time,Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction)\r\n")
		for i := 0; i < 600; i++ {
			rpm, load, tps, knock := 2500.0, 0.6, 20.0, 0.0
			if i >= 300 && i < 380 {
				rpm, load, tps = 3500+15*float64(i-300), 2.4, 100
				if i >= 330 {
					knock = -4
				}
			}
			fmt.Fprintf(&b, "%s,%.0f,%.2f,%.0f,90,%.1f,0,1\r\n", stamp(i), rpm, load, tps, knock)
		}
		l, err := logdata.ParseCSV(name+".csv", b.Bytes(), logdata.Options{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n, _ := p.Extra["eventsTotal"].(int); n != 1 {
			t.Errorf("%s: %d knock event(s) found, the retard stepped back once (%s; import warnings %v)", name, n, p.Summary, l.Warnings)
		}
		if n, _ := timingCuts(p); n == 0 {
			t.Errorf("%s: a 4° knock event at 2.4 g/rev is not acted on: %s", name, p.Summary)
		}
		if name == "no time at all" && len(l.Warnings) == 0 {
			t.Errorf("%s: the import says nothing about the time column", name)
		}
	}
}

// How long the engine ran on a cell without knock is the evidence for giving
// timing back. A log whose time column counts whole seconds while the logger
// writes ten rows a second used to credit every row with a whole second, so
// four rows (0.4 s) on a cell passed for four seconds and the cell got
// timing back. The times of such a log are estimates now, and nothing is
// restored from estimates.
func TestKnockRestoreNeedsRealTimes(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ra, ca, rb, cb = 5, 4, 12, 12
	build := func(header string, stamp func(i int) string) *logdata.Log {
		var b bytes.Buffer
		b.WriteString(header + "Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction),Wideband Lambda (lambda),Lambda target (lambda),Manifold Absolute Pressure (kPa),Boost target (kPa),Atmospheric Pressure (kPa),Injector duty (%)\r\n")
		for i := 0; i < 200; i++ {
			rpm, load := base.Y[ra], base.X[ca]
			if i >= 100 && i < 104 { // 0.4 s on another cell
				rpm, load = base.Y[rb], base.X[cb]
			}
			fmt.Fprintf(&b, "%s%.0f,%.3f,40,90,0,0,1,0.80,0.80,190,190,100,55\r\n", stamp(i), rpm, load)
		}
		l, err := logdata.ParseCSV("drive.csv", b.Bytes(), logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	gains := func(p *Proposal) map[[2]int]float64 {
		out := map[[2]int]float64{}
		for _, mc := range p.Maps {
			if mc.MapID != model.SparkBase {
				continue
			}
			for _, c := range mc.Cells {
				if c.New > c.Old {
					out[[2]int{c.Row, c.Col}] = c.New - c.Old
				}
			}
		}
		return out
	}

	// A time column that changes on every row: the cell with 19.6 s gets
	// timing back, the cell with 0.4 s does not.
	l := build("Time,", func(i int) string { return fmt.Sprintf("7/4/2026 3:30:%04.1f PM,", 20+float64(i)*0.1) })
	p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	g := gains(p)
	if len(g) != 1 || g[[2]int{ra, ca}] <= 0 {
		t.Fatalf("with a time on every row: restored %v, want cell %d,%d only", g, ra, ca)
	}

	for _, tc := range []struct {
		name, header string
		stamp        func(i int) string
	}{
		{"whole seconds, 12-hour clock", "Time,", func(i int) string { return fmt.Sprintf("7/4/2026 3:30:%02d PM,", 20+i/10) }},
		{"whole seconds, 24-hour clock", "Time,", func(i int) string { return fmt.Sprintf("15:30:%02d,", 20+i/10) }},
		{"whole seconds as a number", "Time,", func(i int) string { return fmt.Sprintf("%d,", i/10) }},
		{"hours and minutes only", "Time,", func(i int) string { return fmt.Sprintf("7/4/2026 3:%02d PM,", 30+i/100) }},
		{"no time column", "", func(i int) string { return "" }},
	} {
		l := build(tc.header, tc.stamp)
		if !l.TimeEstimated {
			t.Errorf("%s: the log is not marked as having estimated times (%q)", tc.name, l.Warnings)
		}
		p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		if g := gains(p); len(g) != 0 {
			t.Errorf("%s: timing restored on %v", tc.name, g)
		}
		if why := nothingRestored(t, p); !strings.Contains(why, "estimates") {
			t.Errorf("%s: reason given: %s", tc.name, why)
		}
		// The seconds shown as evidence are those of the drive, not ten
		// times as many.
		if tc.header != "" && tc.name != "hours and minutes only" {
			total := 0.0
			for _, row := range p.Maps[0].Evidence {
				for _, ev := range row {
					total += ev.Seconds
				}
			}
			if total > 21 {
				t.Errorf("%s: %.0f s of evidence from a drive of 20 s", tc.name, total)
			}
		}
	}
}

// A clock in whole seconds, fine enough for the first ten minutes of a drive
// (one row a second) and too coarse for the last six seconds (ten rows a
// second). Fewer than one row in ten of the file shares its time with the
// row before. The ten rows of the last second, on a cell of their own, used
// to be laid out a second apart: they passed for ten seconds of running on
// that cell, and it got timing back. The log is now marked as having
// estimated times, and nothing is restored from it.
func TestKnockRestoreNeedsRealTimesInEveryPartOfALog(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ra, ca, rb, cb = 5, 4, 12, 12
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction),Wideband Lambda (lambda),Lambda target (lambda),Manifold Absolute Pressure (kPa),Boost target (kPa),Atmospheric Pressure (kPa),Injector duty (%)\r\n")
	for i := 0; i < 660; i++ {
		stamp, rpm, load := i, base.Y[ra], base.X[ca]
		if i >= 600 {
			stamp = 600 + (i-600)/10
		}
		if i >= 650 {
			rpm, load = base.Y[rb], base.X[cb]
		}
		fmt.Fprintf(&b, "%d,%.0f,%.3f,40,90,0,0,1,0.8,0.8,160,160,100,55\r\n", stamp, rpm, load)
	}
	l, err := logdata.ParseCSV("drive.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !l.TimeEstimated {
		t.Errorf("the log is not marked as having estimated times (notes %q)", l.Warnings)
	}
	p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New > c.Old {
				t.Errorf("%s gains %.1f° on the cell in row %d, column %d (%s)", mc.MapID, c.New-c.Old, c.Row, c.Col, c.Reason)
			}
		}
	}
	if why := nothingRestored(t, p); !strings.Contains(why, "estimates") {
		t.Errorf("reason given: %s", why)
	}
}
