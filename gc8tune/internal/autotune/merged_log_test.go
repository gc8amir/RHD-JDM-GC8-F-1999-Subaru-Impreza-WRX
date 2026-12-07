package autotune

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// merged turns a log into the form that a wideband log merged into an ECU
// log by time takes: every row of the ECU channels is followed, offset
// seconds later, by a row that holds the wideband reading of that ECU row
// and nothing else. With an offset of zero the two rows carry the same time,
// and the merged log says exactly what the log it was made from says.
func merged(src *logdata.Log, offset float64) *logdata.Log {
	n := src.Len()
	l := &logdata.Log{Name: src.Name, TimeEstimated: src.TimeEstimated}
	// The synthetic controller recording retains its known timing. Moving
	// its rows later adds that offset to the controller's measured delay.
	if src.WidebandDelay != nil {
		delay := *src.WidebandDelay + offset
		l.WidebandDelay = &delay
	}
	l.Time = make([]float64, 2*n)
	l.Gap = make([]bool, 2*n)
	if src.Restart != nil {
		l.Restart = make([]bool, 2*n)
	}
	for i := 0; i < n; i++ {
		l.Time[2*i] = src.Time[i]
		l.Time[2*i+1] = src.Time[i] + offset
		l.Gap[2*i] = src.Gap[i]
		if src.Restarts(i) {
			l.Restart[2*i] = true
		}
	}
	for _, c := range src.Channels {
		d := make([]float64, 2*n)
		for i := 0; i < n; i++ {
			d[2*i], d[2*i+1] = c.Data[i], math.NaN()
			if c.Key == logdata.Lambda {
				d[2*i], d[2*i+1] = math.NaN(), c.Data[i]
			}
		}
		cc := *c
		cc.Data = d
		l.Add(&cc)
	}
	return l
}

func mergedAll(logs []*logdata.Log, offset float64) []*logdata.Log {
	out := make([]*logdata.Log, len(logs))
	for i, l := range logs {
		out[i] = merged(l, offset)
	}
	return out
}

// outcome puts what an analysis suggests and reports into one text: every
// cell with its new value, every finding with its severity, and the
// summary. The note about rows without an engine channel is left out, and
// with full=false so are the texts of the findings and the summary (figures
// in them, such as a number of samples, can differ by a row).
func outcome(p *Proposal, full bool) string {
	var b strings.Builder
	for _, m := range p.Maps {
		cells := append([]CellChange(nil), m.Cells...)
		sort.Slice(cells, func(i, j int) bool {
			if cells[i].Row != cells[j].Row {
				return cells[i].Row < cells[j].Row
			}
			return cells[i].Col < cells[j].Col
		})
		for _, c := range cells {
			fmt.Fprintf(&b, "%s[%d][%d] %.9g -> %.9g\n", m.MapID, c.Row, c.Col, c.Old, c.New)
		}
	}
	for _, f := range p.Findings {
		if f.Title == "Rows without an engine channel" {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\n", f.Severity, f.Title)
		if full {
			fmt.Fprintf(&b, "  %s\n", f.Detail)
		}
	}
	if full {
		fmt.Fprintf(&b, "summary: %s\nused: %d\n", p.Summary, p.Samples.Used)
	}
	return b.String()
}

// firstDifference returns the first line in which two texts differ.
func firstDifference(a, b string) string {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < len(la) || i < len(lb); i++ {
		x, y := "(nothing)", "(nothing)"
		if i < len(la) {
			x = la[i]
		}
		if i < len(lb) {
			y = lb[i]
		}
		if x != y {
			return fmt.Sprintf("as logged: %s\n  merged:    %s", x, y)
		}
	}
	return ""
}

// A wideband log merged into an ECU log by time gives a file in which the
// rows of the two sources alternate: the ECU's rows hold no wideband
// reading, and the wideband's rows hold nothing else. From row to row such
// a file is full of holes. No rate of change can be worked out next to a
// hole, nothing lasts longer than one row, and power mode seems to start and
// end on every row. The analyses set the rows without an engine channel
// aside and go through the log the ECU's logger wrote, with the wideband
// read from the whole file by time. What they suggest and report is then
// what they suggest and report for the log as it was before the merge.
func TestMergedLogIsAnalysedLikeTheLogItWasMadeFrom(t *testing.T) {
	pr := newPromises(t)
	cal := pr.cal
	// run compares the analyses of the logs with those of their merged
	// form. wideband says whether the two analyses that read the wideband
	// are compared too, full whether every text has to agree as well.
	run := func(what string, logs []*logdata.Log, s settings, offset float64, wideband, full bool) {
		t.Helper()
		m := mergedAll(logs, offset)
		type analysis struct {
			name string
			run  func(l []*logdata.Log) (*Proposal, error)
			wb   bool // reads the wideband
		}
		for _, a := range []analysis{
			{"airflow", func(l []*logdata.Log) (*Proposal, error) { return MAF(cal, l, s.maf) }, true},
			{"fuelling", func(l []*logdata.Log) (*Proposal, error) { return Fuel(cal, l, s.fuel) }, true},
			{"ignition", func(l []*logdata.Log) (*Proposal, error) { return Knock(cal, pr.ref, l, s.knock) }, s.knock.Advance},
			{"boost", func(l []*logdata.Log) (*Proposal, error) { return Boost(cal, l, s.boost) }, true},
		} {
			if a.wb && !wideband {
				continue
			}
			p, err := a.run(logs)
			q, err2 := a.run(m)
			if (err == nil) != (err2 == nil) {
				t.Errorf("%s, %s analysis: as logged %v, merged %v", what, a.name, err, err2)
				continue
			}
			if err != nil {
				continue
			}
			// An analysis that does not read the wideband sees the same
			// log whatever the offset, so everything has to agree.
			if d := firstDifference(outcome(p, full || !a.wb), outcome(q, full || !a.wb)); d != "" {
				t.Errorf("%s, %s analysis, wideband rows %.2f s after the ECU's: the merged log is not analysed like the log it was made from\n  %s", what, a.name, offset, d)
			}
			if !hasFinding(q.Findings, "Rows without an engine channel") || q.Samples.Total != 2*p.Samples.Total {
				t.Errorf("%s, %s analysis: note about the rows that were set aside: %v; samples %d, as logged %d", what, a.name, hasFinding(q.Findings, "Rows without an engine channel"), q.Samples.Total, p.Samples.Total)
			}
			if hasFinding(p.Findings, "Rows without an engine channel") {
				t.Errorf("%s, %s analysis: the log as it was logged is said to have rows without an engine channel", what, a.name)
			}
		}
	}

	// Pulls made by hand, with every channel: a wideband that reads 30 %,
	// 20 % and 6 % lean through a quick pull, one that is on target, a pull
	// at one point of the curve with a reading that sizes a correction, and
	// the same on an engine that is not warm. The wideband's rows come
	// 0.04 s after the ECU's, as they would from a second clock; with a
	// reading that does not change through the pull that moves nothing.
	def := settings{maf: DefaultMAFOptions(), knock: DefaultKnockOptions(), boost: DefaultBoostOptions(), fuel: DefaultFuelOptions()}
	for _, secs := range []float64{2, 3.5, 6} {
		for _, lam := range []float64{1.04, 0.96, 0.85, 0.80} {
			run(fmt.Sprintf("pull of %.1f s with the wideband at %.2f", secs, lam), []*logdata.Log{quickPull(cal, secs, lam)}, def, 0.04, true, false)
		}
	}
	for _, lam := range []float64{1.04, 0.84, 0.80, 0.76} {
		l, _ := pullAtOnePoint(cal, func(int) float64 { return lam }, nil)
		run(fmt.Sprintf("pull at one point with the wideband at %.2f", lam), []*logdata.Log{l}, def, 0.04, true, false)
		l, _ = pullAtOnePoint(cal, func(int) float64 { return lam }, func(cols map[string]func(int) float64) {
			cols[logdata.ECT] = func(i int) float64 {
				if i >= pullStart {
					return 66
				}
				return 90
			}
		})
		run(fmt.Sprintf("pull at one point, engine not warm, wideband at %.2f", lam), []*logdata.Log{l}, def, 0.04, true, false)
	}

	// Drives made at random, with knock, boost on and off target, closed
	// loop and power mode: with the wideband's rows at the times of the
	// ECU's rows the merged log holds the same readings at the same times,
	// and every figure of all four analyses has to agree. With the
	// wideband's rows a little later, only analyses that do not read the wideband still have to.
	rng := rand.New(rand.NewSource(77))
	rounds := 60
	if testing.Short() {
		rounds = 15
	}
	changes := 0
	for round := 0; round < rounds; round++ {
		sc := newScene(rng, cal)
		var logs []*logdata.Log
		for k, n := 0, 1+rng.Intn(3); k < n; k++ {
			logs = append(logs, quietDrive(rng, cal, sc, fmt.Sprintf("drive %d", k+1), false).log)
		}
		s := usualSettings(rng)
		run(fmt.Sprintf("round %d", round), logs, s, 0, true, true)
		run(fmt.Sprintf("round %d", round), logs, s, 0.04, false, true)
		if p, err := MAF(cal, logs, s.maf); err == nil {
			changes += p.Changes()
		}
	}
	if changes < rounds {
		t.Errorf("the random drives changed %d cell(s) of the MAF curve in %d rounds: they no longer give the analyses anything to do", changes, rounds)
	}
}

// One row in three of a pull says nothing: its MAF voltage, airflow and
// engine speed fields are empty, as when the logger missed a reading. Such
// a row cannot be placed on the curve or on the fuel map. It does not end a
// run of lean samples either: the wideband read 20 % lean on the rows before
// it and on the rows after it, which is lean for the whole pull.
func TestRowsThatSayNothingDoNotEndALeanRun(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	for _, secs := range []float64{2, 3.5} {
		l := quickPull(cal, secs, 0.96)
		holes := 0
		for i := 1600; i < 1600+int(secs*10); i++ {
			if i%3 == 1 {
				for _, k := range []string{logdata.MAFVolts, logdata.MAF, logdata.RPM} {
					l.Get(k)[i] = math.NaN()
				}
				holes++
			}
		}
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		lost := 0
		for _, c := range p.Maps[0].Cells {
			if pc := ((c.New-bias)/(c.Old-bias) - 1) * 100; pc < 0 && tbl.X[c.Col] >= 3.3 && tbl.X[c.Col] <= 4.5 {
				lost++
			}
		}
		if lost > 0 || !hasFinding(p.Findings, "Wideband read lean in power mode for a while") {
			t.Errorf("airflow analysis, pull of %.1f s with the wideband 20 %% lean and %d rows without an airflow reading: %d point(s) the pull crossed lose airflow; warnings %v; summary: %s; samples left out: %v",
				secs, holes, lost, findings(p, Warn), p.Summary, p.Samples.Rejected)
		}
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(f.Findings, "Leaner than commanded under load") {
			t.Errorf("fuelling check, pull of %.1f s with the wideband 20 %% lean and %d rows without engine speed: serious findings %v; summary: %s; samples left out: %v",
				secs, holes, findings(f, Danger), f.Summary, f.Samples.Rejected)
		}
	}
}
