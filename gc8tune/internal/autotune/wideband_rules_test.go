package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The rules by which a wideband reading in power mode counts: see spellMin,
// peEdge and leanMin.

func TestSpellSettlesEachSampleWhenTheRunEnds(t *testing.T) {
	var s spell
	var got []string
	note := func(name string) func(bool) {
		return func(long bool) {
			if long {
				got = append(got, name+":long")
			} else {
				got = append(got, name+":short")
			}
		}
	}
	// add puts in row i of a log written ten times a second.
	add := func(i int, name string) { s.add(i, float64(i)*0.1, 0.1, note(name)) }
	check := func(what, want string) {
		t.Helper()
		if strings.Join(got, " ") != want {
			t.Errorf("%s: got %v, want %s", what, got, want)
		}
		got = nil
	}
	// Three samples in a row, 0.3 s in all: a short run.
	add(10, "a")
	add(11, "b")
	add(12, "c")
	if len(got) != 0 {
		t.Fatalf("settled before the run ended: %v", got)
	}
	// More than spellGap later the next sample starts a new run, which
	// lasts 0.6 s.
	for i := 20; i < 26; i++ {
		add(i, "d")
	}
	s.end()
	s.end() // nothing left
	check("two runs", "a:short b:short c:short d:long d:long d:long d:long d:long d:long")

	// Rows in between that say nothing do not end a run, and the time they
	// stand for is part of it: rows 30, 32 and 34 with rows 31 and 33 not
	// added span 0.5 s.
	add(30, "e")
	add(32, "e")
	add(34, "e")
	s.end()
	check("a run with rows that say nothing in it", "e:long e:long e:long")

	// The same three rows with the owner ending the run at rows 31 and 33,
	// which show the condition is over: three runs of one row each.
	add(30, "f")
	s.end()
	add(32, "f")
	s.end()
	add(34, "f")
	s.end()
	check("a run ended by its owner", "f:short f:short f:short")

	// A silence of exactly spellGap is still one run; a longer one is not.
	add(40, "g")
	add(46, "g") // 0.5 s after row 40 ended
	s.end()
	check("a silence of half a second", "g:long g:long")
	add(40, "h")
	add(47, "h")
	s.end()
	check("a silence of more than half a second", "h:short h:short")

	// Rows that follow each other are one run whatever their times say: a
	// pause in the log that is no break in the recording counts for what
	// the rows stand for, not for the pause.
	s.add(50, 5.0, 0.1, note("i"))
	s.add(51, 8.0, 0.1, note("i"))
	s.end()
	check("two rows either side of a pause", "i:short i:short")
}

func TestPEEdges(t *testing.T) {
	// Ten rows a second. Power mode on rows 0-4 (starts with the
	// recording), 20-39, and 50-59 (ends with the recording, which pauses
	// before row 60), and again from row 60 to the end.
	n := 80
	l := &logdata.Log{Time: make([]float64, n), Gap: make([]bool, n)}
	pe, known := make([]bool, n), make([]bool, n)
	for i := range pe {
		l.Time[i] = float64(i) * 0.1
		pe[i] = i < 5 || i >= 20 && i < 40 || i >= 50
		known[i] = true
	}
	l.Gap[60] = true
	want := map[int]bool{
		2: true, 3: true, 4: true, // about to end
		20: true, 21: true, 22: true, // just entered
		37: true, 38: true, 39: true, // about to end
		50: true, 51: true, 52: true, // just entered; the recording ends at 59
	}
	check := func(what string, edge []bool) {
		t.Helper()
		for i := range edge {
			if edge[i] != want[i] {
				t.Errorf("%s, row %d: edge %v, want %v", what, i, edge[i], want[i])
			}
		}
	}
	check("every row known", peEdges(l, pe, known))

	// Rows whose mode is not known do not end a run of power mode and are
	// not marked themselves: rows 25-29 inside the second run, row 45
	// between two runs, and every second row of the last recording.
	for _, i := range []int{25, 26, 27, 28, 29, 45, 61, 63, 65, 67, 69} {
		pe[i], known[i] = false, false
	}
	check("some rows not known", peEdges(l, pe, known))

	// A run that begins after rows whose mode is not known, with no row
	// before them that is known not to be power mode, starts with the
	// recording as far as the log shows: rows 0-9 unknown, power mode from
	// row 10, closed loop from row 30.
	for i := range pe {
		pe[i], known[i] = i >= 10 && i < 30, i >= 10
	}
	l.Gap[60] = false
	want = map[int]bool{27: true, 28: true, 29: true}
	check("unknown rows before the first run", peEdges(l, pe, known))
}

// pullAtOnePoint builds a drive logged ten times a second: 30 s of
// closed-loop cruising with fuel trims of -6 % at one point of the MAF
// curve, then a pull in power mode at the same MAF voltage, 2800 rpm and
// 2.4 g/rev with 0.80 commanded, then 3 s with the throttle shut. cols can
// change or remove columns; lam gives the wideband reading by row of the
// pull (row 0 is its first), and after the pull the wideband reads 1.5: the
// fuel is cut.
const pullStart, pullRows = 300, 60

func pullAtOnePoint(cal *model.Cal, lam func(k int) float64, change func(cols map[string]func(int) float64)) (*logdata.Log, int) {
	const cell = 38
	volts := cal.Table(model.MAFScale).X[cell]
	in := func(i int) bool { return i >= pullStart && i < pullStart+pullRows }
	pick := func(cruise, pull, after float64) func(int) float64 {
		return func(i int) float64 {
			switch {
			case i < pullStart:
				return cruise
			case in(i):
				return pull
			}
			return after
		}
	}
	cols := map[string]func(int) float64{
		logdata.MAFVolts: konst(volts),
		logdata.RPM:      pick(4400, 2800, 2800),
		logdata.Load:     pick(0.9, 2.4, 0.4),
		logdata.TPS:      pick(22, 100, 0),
		logdata.ECT:      konst(90),
		logdata.STFT: func(i int) float64 {
			if i < pullStart {
				return -6 + 0.5*math.Sin(float64(i))
			}
			return 0
		},
		logdata.LTFT:         konst(0),
		logdata.LambdaTarget: pick(1, 0.80, 1),
		logdata.Lambda: func(i int) float64 {
			switch {
			case i < pullStart:
				return 1
			case in(i):
				return lam(i - pullStart)
			}
			return 1.5
		},
	}
	if change != nil {
		change(cols)
	}
	return nominalMixtureLog("pull", pullStart+pullRows+30, cols), cell
}

func cellChange(cal *model.Cal, p *Proposal, cell int) float64 {
	bias := cal.MAFBiasValue()
	for _, c := range p.Maps[0].Cells {
		if c.Col == cell {
			return ((c.New-bias)/(c.Old-bias) - 1) * 100
		}
	}
	return 0
}

// As the ECU goes into power mode the richer mixture has not reached the
// wideband yet, and as the throttle shuts, the fuel cut that follows shows
// on the last samples of power mode. Neither is a lean condition: the cell
// follows the samples in between, and nothing is reported.
func TestReadingsAsPowerModeStartsAndEndsAreNotALeanCondition(t *testing.T) {
	_, cal := synth(t)
	// 6 % rich through the pull, except that the first two readings still
	// show the closed-loop mixture. With the wideband delay of 0.15 s the
	// last two samples of the pull read between the pull and the fuel cut.
	lam := func(k int) float64 {
		if k < 3 {
			return 1.0
		}
		return 0.80 * 0.94
	}
	for _, delay := range []float64{0.05, 0.15, 0.25} {
		l, cell := pullAtOnePoint(cal, lam, nil)
		opt := DefaultMAFOptions()
		opt.WidebandDelay = delay
		p, err := MAF(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if pc := cellChange(cal, p, cell); pc > -5 || pc < -6.5 {
			t.Errorf("wideband delay %.2f s: the cell changes by %+.1f %%, want about -6 %% (closed loop and power mode agree); summary: %s; left out: %v", delay, pc, p.Summary, p.Samples.Rejected)
		}
		if hasFinding(p.Findings, "very lean") || hasFinding(p.Findings, "lean in power mode for a while") {
			t.Errorf("wideband delay %.2f s: a reading taken as power mode starts or ends is reported: %v / %v", delay, findings(p, Danger), findings(p, Warn))
		}
		fo := DefaultFuelOptions()
		fo.WidebandDelay = delay
		f, err := Fuel(cal, []*logdata.Log{l}, fo)
		if err != nil {
			t.Fatal(err)
		}
		if len(findings(f, Danger)) != 0 || hasFinding(f.Findings, "very lean") {
			t.Errorf("fuelling check, wideband delay %.2f s: %v / %v", delay, findings(f, Danger), findings(f, Warn))
		}
	}
	// The same readings for a second and a half at the start of power mode
	// are no longer the mixture arriving late.
	late := func(k int) float64 {
		if k < 15 {
			return 1.04
		}
		return 0.80 * 0.94
	}
	l, cell := pullAtOnePoint(cal, late, nil)
	p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if pc := cellChange(cal, p, cell); pc != 0 || !hasFinding(p.Findings, "Wideband read very lean in power mode") {
		t.Errorf("30 %% lean for the first 1.5 s of power mode: the cell changes by %+.1f %%; findings %v / %v", pc, findings(p, Danger), findings(p, Warn))
	}
}

// One or two lean readings while the airflow is changing hold the cells they
// fall on and bring a warning, not a serious one. The same readings in
// steady running are a serious finding, as before.
func TestBriefLeanReadingWhileTheAirflowChanges(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const brief, serious = "Wideband read very lean for a moment in power mode", "Wideband read very lean in power mode"

	// A pull of 3.5 s that is a transient from end to end, the wideband 3 %
	// rich except for two readings in the middle.
	l := quickPull(cal, 3.5, 0.80*0.97)
	lam := l.Get(logdata.Lambda)
	v := l.Get(logdata.MAFVolts)
	const at = 1600 + 17
	lam[at], lam[at+1] = 1.04, 1.04
	o2 := l.Get(logdata.O2Front)
	for i := range o2 {
		o2[i] = 0.85 // the narrow band reads rich throughout
	}
	p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(p.Findings, brief) || len(findings(p, Danger)) != 0 {
		t.Errorf("two lean readings in a quick pull: serious %v, warnings %v", findings(p, Danger), findings(p, Warn))
	}
	held, lost := 0, 0
	for i, x := range tbl.X {
		if x < 3.2 || x > 4.45 {
			continue
		}
		pc := 0.0
		for _, c := range p.Maps[0].Cells {
			if c.Col == i {
				pc = ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		near := math.Abs(x-v[at-1]) < 0.12 || math.Abs(x-v[at]) < 0.12
		switch {
		case pc == 0:
			held++
			if !near {
				t.Errorf("%.2f V keeps its airflow, and the lean readings were taken at %.2f V", x, v[at])
			}
		case pc < -4:
			lost++
		}
	}
	if held < 1 || held > 4 || lost < 8 {
		t.Errorf("%d point(s) held, %d follow the closed-loop trims; summary: %s", held, lost, p.Summary)
	}
	f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(f.Findings, brief) || len(findings(f, Danger)) != 0 {
		t.Errorf("fuelling check, two lean readings in a quick pull: serious %v, warnings %v", findings(f, Danger), findings(f, Warn))
	}

	// The same two readings in the middle of a steady pull.
	steady, cell := pullAtOnePoint(cal, func(k int) float64 {
		if k == 30 || k == 31 {
			return 1.04
		}
		return 0.80 * 0.97
	}, nil)
	p, err = MAF(cal, []*logdata.Log{steady}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if pc := cellChange(cal, p, cell); pc != 0 || !hasFinding(p.Findings, serious) || hasFinding(p.Findings, brief) {
		t.Errorf("two lean readings in a steady pull: the cell changes by %+.1f %%; serious %v, warnings %v", pc, findings(p, Danger), findings(p, Warn))
	}
	f, err = Fuel(cal, []*logdata.Log{steady}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(f.Findings, serious) {
		t.Errorf("fuelling check, two lean readings in a steady pull: serious %v", findings(f, Danger))
	}
}

// A wideband reading in power mode cannot be worked out both ways without
// the long-term trim. A log without that column is no different from a row
// on which its field is empty.
func TestWidebandWithoutTheLongTermTrimColumn(t *testing.T) {
	_, cal := synth(t)
	rich := func(int) float64 { return 0.80 * 0.94 }
	with, cell := pullAtOnePoint(cal, rich, nil)
	p, err := MAF(cal, []*logdata.Log{with}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if pc := cellChange(cal, p, cell); pc > -5 {
		t.Fatalf("with the long-term trim in the log the cell should follow the data: %+.1f %%", pc)
	}
	without, _ := pullAtOnePoint(cal, rich, func(cols map[string]func(int) float64) { delete(cols, logdata.LTFT) })
	p, err = MAF(cal, []*logdata.Log{without}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if pc := cellChange(cal, p, cell); pc != 0 || !hasFinding(p.Findings, "Wideband reading without the long-term trim") || hasFinding(p.Findings, "Wideband data used") {
		t.Errorf("no long-term trim column: the cell changes by %+.1f %%; warnings %v; summary: %s", pc, findings(p, Warn), p.Summary)
	}
}

// The narrow band reads lean under load and the wideband on target: one of
// the two is wrong, and the result says so instead of taking the wideband's
// word for it.
func TestOxygenSensorsThatDisagree(t *testing.T) {
	_, cal := synth(t)
	l, _ := pullAtOnePoint(cal, func(int) float64 { return 0.80 }, func(cols map[string]func(int) float64) {
		cols[logdata.O2Front] = func(i int) float64 {
			if i >= pullStart && i < pullStart+pullRows {
				return 0.2
			}
			return 0.5
		}
	})
	f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(f.Findings, "The two oxygen sensors disagree under load") || hasFinding(f.Findings, "Front oxygen sensor not rich") {
		t.Errorf("narrow band 0.2 V, wideband on target: %v / %v", findings(f, Danger), findings(f, Warn))
	}
	if strings.Contains(f.Summary, "No serious") && len(findings(f, Warn)) == 0 {
		t.Errorf("summary: %s", f.Summary)
	}

	// Where the tune reads the front sensor input as a wideband signal,
	// its voltage is no narrow-band voltage and is not checked.
	ft, _ := synth(t)
	setCell(t, ft, model.WidebandOn, 0, 0, 1)
	wb := model.Bind(ft)
	if !wb.Flag(model.WidebandOn) {
		t.Fatal("the switch was not set")
	}
	nb, _ := pullAtOnePoint(cal, nil, func(cols map[string]func(int) float64) {
		delete(cols, logdata.Lambda)
		cols[logdata.O2Front] = konst(0.2)
	})
	f, err = Fuel(wb, []*logdata.Log{nb}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if hasFinding(f.Findings, "Front oxygen sensor not rich") || !hasFinding(f.Findings, "Front oxygen sensor voltage not checked") {
		t.Errorf("wideband input switched on in the tune: %v / %v", findings(f, Danger), findings(f, Info))
	}
	f, err = Fuel(cal, []*logdata.Log{nb}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(f.Findings, "Front oxygen sensor not rich") {
		t.Errorf("the same log with the stock sensor: %v", findings(f, Danger))
	}
}

// Without the commanded mixture a wideband reading can still be compared
// with the leanest mixture the ECU can have commanded: stoichiometric. A
// reading more than 4 % leaner than that under load is lean whichever
// target applied; a reading short of that is named as one that could not
// be judged, and the warning has to say where the line lies, or it reads
// as "not lean" (the documents said "leaner than stoichiometric" without
// the margin).
func TestLeanOfStoichiometricWithoutTheCommandedMixture(t *testing.T) {
	_, cal := synth(t)
	const title = "Lean under load, commanded mixture not logged"
	if v, ok := cal.LeanestCommanded(2800, 2.4); !ok || v != 1 {
		t.Fatalf("leanest mixture the ECU can have commanded at 2800 rpm, 2.4 g/rev: %v, %v", v, ok)
	}
	for _, tc := range []struct {
		lam, tps float64
		serious  bool
	}{
		{1.10, 100, true},
		{1.10, 50, true}, // boost at part throttle: power mode cannot be told
		{1.02, 100, false},
		{1.03, 100, false}, // leaner than stoichiometric, inside the margin
		{1.03, 50, false},
		{0.90, 100, false}, // lean of any power-mode target, but not of stoichiometric
	} {
		l, _ := pullAtOnePoint(cal, func(int) float64 { return tc.lam }, func(cols map[string]func(int) float64) {
			delete(cols, logdata.LambdaTarget)
			tps := cols[logdata.TPS]
			cols[logdata.TPS] = func(i int) float64 {
				if i >= pullStart && i < pullStart+pullRows {
					return tc.tps
				}
				return tps(i)
			}
		})
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if hasFinding(f.Findings, title) != tc.serious {
			t.Errorf("wideband %.2f, throttle %.0f %%, no commanded mixture: serious %v, warnings %v", tc.lam, tc.tps, findings(f, Danger), findings(f, Warn))
		}
		if tc.serious && !strings.Contains(findingText(f, title), "stoichiometric") {
			t.Errorf("the finding does not say what the reading was compared with: %s", findingText(f, title))
		}
		want := "Wideband reading without the commanded mixture"
		if tc.tps == 50 {
			want = "Wideband reading where power mode cannot be told"
		}
		if !hasFinding(f.Findings, want) {
			t.Errorf("wideband %.2f, throttle %.0f %%: no warning %q: %v", tc.lam, tc.tps, want, findings(f, Warn))
		}
		if text := findingText(f, want); !strings.Contains(text, "more than 4 % leaner") || !strings.Contains(text, "above lambda 1.04") {
			t.Errorf("wideband %.2f, throttle %.0f %%: the warning %q does not say how lean a reading has to be to be reported: %s", tc.lam, tc.tps, want, text)
		}
	}
}

// Fuel comes out of a cell only where the wideband data on it is complete:
// not where a reading could not be judged, not where the wideband read lean
// under load for a while, and not where the long-term
// trim of a sample is unknown, because the figure with the trim taken out
// has to agree before fuel comes out.
func TestFuelStaysInWhereTheWidebandDataIsIncomplete(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col = 8, 11
	const title = "Fuel left in where the wideband data is incomplete"
	// 300 samples in steady power mode on one cell, 6 % richer than
	// commanded.
	rich := func(change func(cols map[string]func(int) float64)) *logdata.Log {
		cols := map[string]func(int) float64{
			logdata.RPM:          konst(fb.Y[row]),
			logdata.Load:         konst(fb.X[col]),
			logdata.TPS:          konst(100),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda:       konst(0.80 * 0.94),
			logdata.LTFT:         konst(0),
			logdata.STFT:         konst(0),
		}
		if change != nil {
			change(cols)
		}
		return nominalMixtureLog("rich", 300, cols)
	}
	run := func(logs ...*logdata.Log) (*Proposal, float64) {
		t.Helper()
		opt := DefaultFuelOptions()
		opt.Correct, opt.AllowLeaner = true, true
		p, err := Fuel(cal, logs, opt)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Maps[0].Cells {
			if c.Row == row && c.Col == col {
				return p, (c.New/c.Old - 1) * 100
			}
		}
		return p, 0
	}
	if cal.PE(fb.Y[row], fb.X[col], 100) != model.PEOn || fb.X[col] < DefaultFuelOptions().HighLoad {
		t.Fatal("the test cell is not in power mode under load")
	}
	p, pc := run(rich(nil))
	if pc >= 0 || hasFinding(p.Findings, title) {
		t.Fatalf("complete data: the cell changes by %+.1f %%, findings %v", pc, findings(p, Info))
	}

	// A second log of the same cell without the commanded mixture.
	blind := handLog("no-target", 50, map[string]func(int) float64{
		logdata.RPM:    konst(fb.Y[row]),
		logdata.Load:   konst(fb.X[col]),
		logdata.TPS:    konst(100),
		logdata.Lambda: konst(0.80),
	})
	if p, pc := run(rich(nil), blind); pc != 0 || !strings.Contains(findingText(p, title), "on 1 a wideband reading in power mode could not be judged") {
		t.Errorf("a reading that cannot be judged on the cell: it changes by %+.1f %%; %s", pc, findingText(p, title))
	}

	// The long-term trim is not in the log.
	if p, pc := run(rich(func(cols map[string]func(int) float64) { delete(cols, logdata.LTFT) })); pc != 0 || !strings.Contains(findingText(p, title), "on 1 the long-term fuel trim of a sample is not in the log") {
		t.Errorf("no long-term trim: the cell changes by %+.1f %%; %s", pc, findingText(p, title))
	}

	// A second log in which the wideband read 10 % lean on the cell for a
	// second while the throttle was moving.
	moving := handLog("moving", 30, map[string]func(int) float64{
		logdata.RPM:          konst(fb.Y[row]),
		logdata.Load:         konst(fb.X[col]),
		logdata.TPS:          func(i int) float64 { return 70 + 10*float64(i%3) },
		logdata.LambdaTarget: konst(0.80),
		logdata.Lambda:       konst(0.88),
		logdata.LTFT:         konst(0),
		logdata.STFT:         konst(0),
	})
	p, pc = run(rich(nil), moving)
	if pc != 0 || !strings.Contains(findingText(p, title), "on 1 the wideband read lean") {
		t.Errorf("lean for a second while the throttle moved: the cell changes by %+.1f %%; %s; left out: %v", pc, findingText(p, title), p.Samples.Rejected)
	}
	if !hasFinding(p.Findings, "Leaner than commanded under load") {
		t.Errorf("10 %% lean for three seconds is not reported: %v", findings(p, Danger))
	}
}
