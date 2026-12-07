package autotune

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The tests in this file come from the fifth review. Each one drives the
// airflow analysis or the fuelling check with a log in which the wideband
// read lean in power mode, in a form in which the reading used to be left
// out before anything could hold a cell or warn: a wideband column with
// empty fields, a pull log without the fuel-trim columns, a pull that is a
// transient from end to end, boost at part throttle without the commanded
// mixture, a narrow band that reads lean beside a wideband that cannot be
// judged, and one lean reading among rich ones.

// sparseWidebandPull writes a log file: 30 s of closed-loop cruising with
// fuel trims of -6 % at one point of the MAF curve, then a 6 s pull in power
// mode at the same MAF voltage, 2800 rpm and 2.4 g/rev, with 0.80 commanded.
// The wideband column holds a reading on every "every"-th row only (a
// wideband controller polled more slowly than the ECU channels, or two logs
// merged by time); each reading it does hold in the pull is lambda 1.04, 30 %
// leaner than commanded. The narrow-band sensor reads nb volts in the pull.
func sparseWidebandPull(t *testing.T, cal *model.Cal, every int, nb float64) (*logdata.Log, int) {
	t.Helper()
	const cell, nClosed, nOpen = 38, 300, 60
	volts := cal.Table(model.MAFScale).X[cell]
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Mass Airflow Sensor Voltage (V),A/F Correction #1 (%),A/F Learning #1 (%),Lambda target,AEM Lambda Ratio (lambda),Front O2 Sensor (V)\r\n")
	for i := 0; i < nClosed+nOpen; i++ {
		rpm, load, tps, stft, target, lam, o2 := 4400.0, 0.9, 22.0, -6+0.5*math.Sin(float64(i)), 1.0, 1.0, 0.5
		if i >= nClosed {
			rpm, load, tps, stft, target, lam, o2 = 2800, 2.4, 100, 0, 0.80, 1.04, nb
		}
		wb := ""
		if i%every == 0 {
			wb = fmt.Sprintf("%.2f", lam)
		}
		fmt.Fprintf(&b, "%.1f,%.0f,%.2f,%.0f,90,%.2f,%.2f,0,%.2f,%s,%.2f\r\n", float64(i)*0.1, rpm, load, tps, volts, stft, target, wb, o2)
	}
	l, err := logdata.ParseCSV("pull.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	l = knownMixtureSource(cal, nominalMixtureProtection(l), DefaultFuelOptions().WidebandDelay)
	if len(l.Warnings) != 0 {
		t.Fatalf("notes on the log: %q", l.Warnings)
	}
	for _, k := range []string{logdata.Lambda, logdata.LambdaTarget, logdata.STFT, logdata.LTFT, logdata.MAFVolts, logdata.O2Front} {
		if l.Get(k) == nil {
			t.Fatalf("channel %s was not recognised", k)
		}
	}
	return l, cell
}

// Every reading of such a column is judged: the point of the curve keeps its
// airflow, and both analyses report the lean reading. Up to half a second
// apart the readings are read across; further apart, each one stands for the
// samples within half a second of it.
func TestSparseWidebandColumnIsJudged(t *testing.T) {
	_, cal := synth(t)
	bias := cal.MAFBiasValue()
	const veryLean = "Wideband read very lean in power mode"
	for _, every := range []int{1, 2, 3, 5, 10, 20} {
		// The narrow band reads rich here, so that the wideband alone has
		// to bring the warning.
		l, cell := sparseWidebandPull(t, cal, every, 0.85)
		readings := 0
		for i, v := range l.Get(logdata.Lambda) {
			if i >= 300 && !math.IsNaN(v) {
				readings++
			}
		}

		// The airflow analysis, default settings.
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		pc := 0.0
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				pc = ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		if pc < 0 || !hasFinding(p.Findings, veryLean) {
			t.Errorf("airflow analysis, a wideband reading on every %d. row (%d readings in the pull, all lambda 1.04 against 0.80 commanded): the point of the curve changes by %+.1f %% airflow; warning about the lean reading: %v; summary: %s; samples left out: %v",
				every, readings, pc, hasFinding(p.Findings, veryLean), p.Summary, p.Samples.Rejected)
		}

		// The fuelling check, default settings.
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(f.Findings, veryLean) || !hasFinding(f.Findings, "Leaner than commanded under load") || strings.Contains(f.Summary, "No serious") {
			t.Errorf("fuelling check, a wideband reading on every %d. row (%d readings in the pull, all lambda 1.04 against 0.80 commanded at 2.4 g/rev): serious findings %v; summary: %s; samples left out: %v",
				every, readings, findings(f, Danger), f.Summary, f.Samples.Rejected)
		}
		if hasFinding(f.Findings, "oxygen sensors disagree") || hasFinding(f.Findings, "Front oxygen sensor not rich") {
			t.Errorf("fuelling check, a wideband reading on every %d. row: the narrow band read rich and the wideband lean; findings %v / %v", every, findings(f, Danger), findings(f, Warn))
		}
	}

	// A wideband column that holds no reading at all in the pull says
	// nothing about it, and the result says so. The narrow band is then
	// what is left, and it is looked at.
	l, _ := sparseWidebandPull(t, cal, 1, 0.2)
	lam := l.Get(logdata.Lambda)
	for i := 300; i < len(lam); i++ {
		lam[i] = math.NaN()
	}
	p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(p.Findings, "Power-mode samples without a wideband reading") {
		t.Errorf("airflow analysis, wideband column empty throughout the pull: warnings %v", findings(p, Warn))
	}
	f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFinding(f.Findings, "Power mode without a wideband reading") || !hasFinding(f.Findings, "Front oxygen sensor not rich under load") {
		t.Errorf("fuelling check, wideband column empty throughout the pull, narrow band at 0.2 V: %v / %v", findings(f, Danger), findings(f, Warn))
	}
}

// Two logs of one day: a cruise in closed loop with both fuel trims, and a
// full-throttle pull logged with a shorter channel list (engine speed, load,
// throttle, coolant, MAF voltage, commanded mixture, wideband) and without
// the fuel trims, which say nothing at full throttle. The wideband reads
// lambda 1.04 against 0.80 commanded in the pull, at the MAF voltage the
// cruise was at. The airflow analysis needs the short-term trim for
// closed-loop samples only: the pull log is not skipped for lacking it, its
// wideband readings hold the point and are reported, and a warning says what
// the log could and could not be used for.
func TestPullLogWithoutFuelTrimsKeepsItsWideband(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const cell = 38
	cruise := handLog("cruise", 300, map[string]func(int) float64{
		logdata.MAFVolts: konst(tbl.X[cell]),
		logdata.RPM:      konst(4400),
		logdata.TPS:      konst(22),
		logdata.Load:     konst(0.9),
		logdata.ECT:      konst(90),
		logdata.STFT:     func(i int) float64 { return -6 + 0.5*math.Sin(float64(i)) },
		logdata.LTFT:     konst(0),
	})
	pull := func(withTrims bool) *logdata.Log {
		cols := map[string]func(int) float64{
			logdata.MAFVolts:     konst(tbl.X[cell]),
			logdata.RPM:          konst(2800),
			logdata.TPS:          konst(100),
			logdata.Load:         konst(2.4),
			logdata.ECT:          konst(90),
			logdata.LambdaTarget: konst(0.80),
			logdata.Lambda:       konst(1.04),
		}
		if withTrims {
			cols[logdata.STFT] = konst(0)
			cols[logdata.LTFT] = konst(0)
		}
		return nominalMixtureLog("pull", 60, cols)
	}
	run := func(withTrims bool) (*Proposal, float64) {
		p, err := MAF(cal, []*logdata.Log{cruise, pull(withTrims)}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				return p, ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		return p, 0
	}
	const veryLean = "Wideband read very lean in power mode"

	// The same pull with the two trim columns in the log: the cell is held
	// and the reading is reported.
	if p, pc := run(true); pc != 0 || !hasFinding(p.Findings, veryLean) {
		t.Fatalf("with the fuel trims in the pull log the cell should be held: %+.1f %%, %s", pc, p.Summary)
	}

	p, pc := run(false)
	if !hasFinding(p.Findings, "Log without fuel trims") || hasFinding(p.Findings, "Log skipped") {
		t.Errorf("the pull log without fuel trims: warnings %v", findings(p, Warn))
	}
	if pc < 0 || !hasFinding(p.Findings, veryLean) {
		t.Errorf("the pull log holds a wideband reading of lambda 1.04 against 0.80 commanded on 60 rows in power mode at %.2f V, and no fuel trim columns: the point of the curve at %.2f V changes by %+.1f %% airflow; warning about the lean reading: %v; summary: %s; warnings: %v",
			tbl.X[cell], tbl.X[cell], pc, hasFinding(p.Findings, veryLean), p.Summary, findings(p, Warn))
	}
}

// quickPull builds a drive logged ten times a second with every channel:
// 160 s of closed-loop cruising, ten seconds on each of sixteen points of the
// MAF curve (3.20 V to 4.40 V) with fuel trims of -6 %, then one
// full-throttle pull from 2800 to 7000 rpm that lasts pullSecs seconds, the
// MAF voltage rising evenly from 3.2 V to 4.6 V. Throughout the pull the ECU
// commands lambda 0.80 and the wideband reads lam (1.04 is 30 % lean).
func quickPull(cal *model.Cal, pullSecs, lam float64) *logdata.Log {
	tbl := cal.Table(model.MAFScale)
	const nCruise = 1600
	nPull := int(pullSecs * 10)
	pull := func(i int) bool { return i >= nCruise && i < nCruise+nPull }
	volts := func(i int) float64 {
		switch {
		case i < nCruise:
			return tbl.X[40+i/100]
		case pull(i):
			return 3.2 + float64(i-nCruise)/float64(nPull)*(4.6-3.2)
		}
		return tbl.X[40]
	}
	rpm := func(i int) float64 {
		if pull(i) {
			return 2800 + float64(i-nCruise)/float64(nPull)*4200
		}
		return 4400
	}
	either := func(inPull, otherwise float64) func(int) float64 {
		return func(i int) float64 {
			if pull(i) {
				return inPull
			}
			return otherwise
		}
	}
	return nominalMixtureLog("drive", nCruise+nPull+50, map[string]func(int) float64{
		logdata.MAFVolts: volts,
		logdata.MAF:      func(i int) float64 { return cal.Airflow(volts(i)) },
		logdata.Load:     func(i int) float64 { return cal.Airflow(volts(i)) * 60 / rpm(i) },
		logdata.RPM:      rpm,
		logdata.TPS:      either(100, 22),
		logdata.ECT:      konst(90),
		logdata.STFT: func(i int) float64 {
			if pull(i) {
				return 0
			}
			return -6 + 0.5*math.Sin(float64(i))
		},
		logdata.LTFT:         konst(0),
		logdata.LambdaTarget: either(0.80, 1),
		logdata.Lambda:       either(lam, 1),
		logdata.O2Front: func(i int) float64 {
			if !pull(i) {
				return .5
			}
			if lam <= .8 {
				return .85
			}
			return .2
		},
	})
}

// A pull in first or second gear takes the engine from 2800 to 7000 rpm in two
// to four seconds. Airflow then rises by more than a quarter of its reading
// every second, which is what both analyses call a transient, for the whole
// pull. A transient sample sizes nothing. A wideband that reads lean from the
// first row of the pull to the last still keeps the airflow of the points it
// was read on, and both analyses report it.
func TestLeanWidebandThroughAQuickPullHoldsAndIsReported(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const veryLean = "Wideband read very lean in power mode"

	// The same reading in a pull that takes six seconds is held and reported
	// by both analyses.
	slow := quickPull(cal, 6, 1.04)
	if p, err := MAF(cal, []*logdata.Log{slow}, DefaultMAFOptions()); err != nil || len(p.Maps[0].Cells) != 0 || !hasFinding(p.Findings, veryLean) {
		t.Fatalf("six-second pull, airflow analysis: %v, %d cells change, findings %v", err, len(p.Maps[0].Cells), findings(p, Danger))
	}
	if f, err := Fuel(cal, []*logdata.Log{slow}, DefaultFuelOptions()); err != nil || !hasFinding(f.Findings, veryLean) {
		t.Fatalf("six-second pull, fuelling check: %v, findings %v", err, findings(f, Danger))
	}

	for _, secs := range []float64{2, 3.5} {
		l := quickPull(cal, secs, 1.04)
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		lost, most := 0, 0.0
		for _, c := range p.Maps[0].Cells {
			if pc := ((c.New-bias)/(c.Old-bias) - 1) * 100; pc < 0 && tbl.X[c.Col] >= 3.2 && tbl.X[c.Col] <= 4.6 {
				lost++
				most = math.Max(most, -pc)
			}
		}
		if lost > 0 || !hasFinding(p.Findings, veryLean) {
			t.Errorf("airflow analysis, pull of %.1f s with the wideband at lambda 1.04 against 0.80 commanded on every row: %d point(s) of the curve between 3.2 V and 4.6 V, which the pull crossed, lose up to %.1f %% airflow; warning about the lean reading: %v; summary: %s; samples left out: %v",
				secs, lost, most, hasFinding(p.Findings, veryLean), p.Summary, p.Samples.Rejected)
		}
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if len(findings(f, Danger)) == 0 || strings.Contains(f.Summary, "No serious") {
			t.Errorf("fuelling check, pull of %.1f s with the wideband at lambda 1.04 against 0.80 commanded on every row (narrow band at 0.2 V): serious findings %v; summary: %s; samples left out: %v",
				secs, findings(f, Danger), f.Summary, f.Samples.Rejected)
		}
	}
}

// The same pull with the wideband 20 % lean, which is inside the limit
// beyond which a reading sizes nothing whatever the conditions. It is lean
// for seconds all the same.
func TestWidebandLeanWithinTheLimitThroughAQuickPull(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const sizesNothing = "Wideband read lean in power mode for a while"
	for _, secs := range []float64{2, 3.5} {
		l := quickPull(cal, secs, 0.96)
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		lost := 0
		for _, c := range p.Maps[0].Cells {
			if pc := ((c.New-bias)/(c.Old-bias) - 1) * 100; pc < 0 && tbl.X[c.Col] >= 3.25 && tbl.X[c.Col] <= 4.55 {
				lost++
			}
		}
		if lost > 0 || !hasFinding(p.Findings, sizesNothing) {
			t.Errorf("airflow analysis, pull of %.1f s with the wideband at lambda 0.96 against 0.80 commanded on every row: %d point(s) the pull crossed lose airflow; warnings %v; summary: %s; samples left out: %v", secs, lost, findings(p, Warn), p.Summary, p.Samples.Rejected)
		}
		if hasFinding(p.Findings, "Wideband data used") {
			t.Errorf("airflow analysis, pull of %.1f s: transient samples sized a correction", secs)
		}
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(f.Findings, "Leaner than commanded under load") || strings.Contains(f.Summary, "No serious") {
			t.Errorf("fuelling check, pull of %.1f s with the wideband at lambda 0.96 against 0.80 commanded on every row: serious findings %v; summary: %s", secs, findings(f, Danger), f.Summary)
		}
	}
	// The wideband on target through the same pull: nothing is held and
	// nothing is reported, and the closed-loop trims decide.
	l := quickPull(cal, 3.5, 0.80)
	p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	lost := 0
	for _, c := range p.Maps[0].Cells {
		if pc := ((c.New-bias)/(c.Old-bias) - 1) * 100; pc < -4 {
			lost++
		}
	}
	if lost < 10 || len(findings(p, Warn))+len(findings(p, Danger)) != 0 {
		t.Errorf("wideband on target through the pull: %d point(s) follow the closed-loop trims; findings %v / %v", lost, findings(p, Danger), findings(p, Warn))
	}
}

// The same order of tests left out a second kind of sample before its
// wideband could be judged: one from an engine that is not warm yet. Here the
// pull is made at 66 °C, a few degrees short of the temperature from which
// the engine counts as warm. Nothing is sized from such a sample. A wideband
// that reads lean through it still keeps the airflow of the point it falls
// on, and the result names both the lean reading and the cold engine.
func TestLeanWidebandOnAnEngineNotYetWarm(t *testing.T) {
	_, cal := synth(t)
	const (
		veryLean = "Wideband read very lean in power mode"
		aWhile   = "Wideband read lean in power mode for a while"
		notWarm  = "Wideband read lean before the engine was warm"
		noTarget = "Wideband reading without the commanded mixture"
	)
	at := func(coolant float64, more func(cols map[string]func(int) float64)) func(cols map[string]func(int) float64) {
		return func(cols map[string]func(int) float64) {
			cols[logdata.ECT] = func(i int) float64 {
				if i >= pullStart {
					return coolant
				}
				return 90
			}
			if more != nil {
				more(cols)
			}
		}
	}
	run := func(lam float64, change func(cols map[string]func(int) float64)) (*Proposal, float64) {
		t.Helper()
		l, cell := pullAtOnePoint(cal, func(int) float64 { return lam }, change)
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		return p, cellChange(cal, p, cell)
	}

	// 30 % lean through the pull.
	p, pc := run(1.04, at(66, nil))
	if pc < 0 || !hasFinding(p.Findings, veryLean) || !hasFinding(p.Findings, notWarm) {
		t.Errorf("pull at 66 °C with the wideband at lambda 1.04 against 0.80 commanded: the point changes by %+.1f %% airflow; findings: lean %v, cold engine %v; summary: %s; samples left out: %v",
			pc, hasFinding(p.Findings, veryLean), hasFinding(p.Findings, notWarm), p.Summary, p.Samples.Rejected)
	}
	if p.Samples.Rejected["engine not warm"] != pullRows+30 || hasFinding(p.Findings, "Wideband data used") {
		t.Errorf("pull at 66 °C: samples left out %v (the %d rows from the pull on were taken on an engine that was not warm); a correction sized from them: %v",
			p.Samples.Rejected, pullRows+30, hasFinding(p.Findings, "Wideband data used"))
	}
	// The same pull on a warm engine, for comparison: the same hold, and no
	// word about a cold engine.
	p, pc = run(1.04, at(90, nil))
	if pc < 0 || !hasFinding(p.Findings, veryLean) || hasFinding(p.Findings, notWarm) {
		t.Errorf("the same pull at 90 °C: the point changes by %+.1f %% airflow; findings: lean %v, cold engine %v", pc, hasFinding(p.Findings, veryLean), hasFinding(p.Findings, notWarm))
	}

	// 6 % lean through the pull: inside the limit for trims, and lean for
	// six seconds.
	p, pc = run(0.85, at(66, nil))
	if pc < 0 || !hasFinding(p.Findings, aWhile) || !hasFinding(p.Findings, notWarm) {
		t.Errorf("pull at 66 °C with the wideband at lambda 0.85 against 0.80 commanded: the point changes by %+.1f %% airflow; findings: lean for a while %v, cold engine %v; summary: %s; samples left out: %v",
			pc, hasFinding(p.Findings, aWhile), hasFinding(p.Findings, notWarm), p.Summary, p.Samples.Rejected)
	}

	// A reading that cannot be judged, for want of the commanded mixture.
	p, pc = run(0.90, at(66, func(cols map[string]func(int) float64) { delete(cols, logdata.LambdaTarget) }))
	if pc < 0 || !hasFinding(p.Findings, noTarget) {
		t.Errorf("pull at 66 °C with a wideband and without the commanded mixture: the point changes by %+.1f %% airflow; warnings: %v; samples left out: %v", pc, findings(p, Warn), p.Samples.Rejected)
	}

	// A wideband on target through a pull on an engine that is not warm
	// says nothing either way: the sample sizes nothing and holds nothing,
	// and the point follows its closed-loop data.
	p, pc = run(0.80, at(66, nil))
	if pc > -5 || hasFinding(p.Findings, veryLean) || hasFinding(p.Findings, aWhile) || hasFinding(p.Findings, notWarm) {
		t.Errorf("pull at 66 °C with the wideband on target: the point changes by %+.1f %% airflow (the closed-loop trims ask for -6 %%); warnings: %v", pc, findings(p, Warn))
	}
}

// boostWithoutTarget writes a log with a wideband column and without the
// column for the commanded mixture: 30 s of closed-loop cruising with fuel
// trims of -6 % at one point of the MAF curve, then 6 s on boost at the same
// MAF voltage, 2800 rpm and 2.4 g/rev, with the throttle at tps. On boost the
// short-term trim stands still at zero, the wideband reads lambda 1.04 and
// the narrow-band sensor 0.2 V.
func boostWithoutTarget(t *testing.T, cal *model.Cal, tps float64) (*logdata.Log, int) {
	t.Helper()
	const cell, nClosed, nBoost = 38, 300, 60
	volts := cal.Table(model.MAFScale).X[cell]
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Mass Airflow Sensor Voltage (V),A/F Correction #1 (%),A/F Learning #1 (%),AEM Lambda Ratio (lambda),Front O2 Sensor (V)\r\n")
	for i := 0; i < nClosed+nBoost; i++ {
		rpm, load, th, stft, lam, o2 := 4400.0, 0.9, 22.0, -6+0.5*math.Sin(float64(i)), 1.0, 0.5
		if i >= nClosed {
			rpm, load, th, stft, lam, o2 = 2800, 2.4, tps, 0, 1.04, 0.2
		}
		fmt.Fprintf(&b, "%.1f,%.0f,%.2f,%.0f,90,%.2f,%.2f,0,%.2f,%.2f\r\n", float64(i)*0.1, rpm, load, th, volts, stft, lam, o2)
	}
	l, err := logdata.ParseCSV("drive.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	l = knownMixtureSource(cal, nominalMixtureProtection(l), DefaultFuelOptions().WidebandDelay)
	if len(l.Warnings) != 0 {
		t.Fatalf("notes on the log: %q", l.Warnings)
	}
	for _, k := range []string{logdata.Lambda, logdata.STFT, logdata.LTFT, logdata.MAFVolts, logdata.O2Front, logdata.TPS} {
		if l.Get(k) == nil {
			t.Fatalf("channel %s was not recognised", k)
		}
	}
	if l.Get(logdata.LambdaTarget) != nil {
		t.Fatal("the log holds a commanded mixture")
	}
	return l, cell
}

// A wideband logged without the commanded mixture. At full throttle the
// reading that cannot be judged keeps the airflow of the point it falls on
// and a warning names the column to add. On boost at part throttle (load
// above the power-mode threshold of the tune, throttle below it) the program
// cannot tell closed loop from power mode. The sample may be one of power
// mode: the point keeps its airflow there too, and a warning of its own
// names the column.
func TestWidebandWhereModeCannotBeToldHoldsTheCell(t *testing.T) {
	_, cal := synth(t)
	bias := cal.MAFBiasValue()
	for _, tps := range []float64{100, 50} {
		if tps == 50 && cal.PE(2800, 2.4, tps) != model.PEMaybe {
			t.Fatalf("2800 rpm, 2.4 g/rev and %.0f %% throttle is not above one power-mode threshold only", tps)
		}
		l, cell := boostWithoutTarget(t, cal, tps)
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		pc := 0.0
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				pc = ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		title := "Wideband reading without the commanded mixture"
		if tps == 50 {
			title = "Wideband reading where power mode cannot be told"
		}
		named := strings.Contains(findingText(p, title), "\"Lambda target\"")
		if pc != 0 || !named {
			var titles []string
			for _, f := range p.Findings {
				titles = append(titles, f.Title)
			}
			t.Errorf("throttle at %.0f %% on boost, wideband at lambda 1.04 on 60 rows at 2.4 g/rev with the trim standing still, no commanded mixture in the log: the point of the curve at %.2f V changes by %+.1f %% airflow; warning that names the column to add: %v; summary: %s; findings: %q; samples left out: %v",
				tps, cal.Table(model.MAFScale).X[cell], pc, named, p.Summary, titles, p.Samples.Rejected)
		}
		// The fuelling check says the same, and the narrow band, which
		// reads lean, is looked at where the ECU is known to be in power
		// mode.
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(findingText(f, title), "\"Lambda target\"") {
			t.Errorf("fuelling check, throttle at %.0f %%: no warning %q that names the column: %v", tps, title, findings(f, Warn))
		}
		if tps == 100 && !hasFinding(f.Findings, "Front oxygen sensor not rich under load") {
			t.Errorf("fuelling check, throttle at 100 %%: the narrow band at 0.2 V is not reported: %v", findings(f, Danger))
		}
	}
}

// leanNarrowBandPull writes a log without the column for the commanded
// mixture: 30 s of closed-loop cruising, then a 6 s pull at full throttle,
// 2800 rpm and 2.4 g/rev, in which the narrow-band sensor reads 0.2 V. With
// wideband set, the log also holds a wideband column that reads lambda 1.04
// in the pull.
func leanNarrowBandPull(t *testing.T, cal *model.Cal, wideband bool) *logdata.Log {
	t.Helper()
	volts := cal.Table(model.MAFScale).X[38]
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Mass Airflow Sensor Voltage (V),A/F Correction #1 (%),A/F Learning #1 (%),Front O2 Sensor (V)")
	if wideband {
		b.WriteString(",AEM Lambda Ratio (lambda)")
	}
	b.WriteString("\r\n")
	for i := 0; i < 360; i++ {
		rpm, load, tps, stft, lam, o2 := 4400.0, 0.9, 22.0, 0.5*math.Sin(float64(i)), 1.0, 0.5
		if i >= 300 {
			rpm, load, tps, stft, lam, o2 = 2800, 2.4, 100, 0, 1.04, 0.2
		}
		fmt.Fprintf(&b, "%.1f,%.0f,%.2f,%.0f,90,%.2f,%.2f,0,%.2f", float64(i)*0.1, rpm, load, tps, volts, stft, o2)
		if wideband {
			fmt.Fprintf(&b, ",%.2f", lam)
		}
		b.WriteString("\r\n")
	}
	l, err := logdata.ParseCSV("pull.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	l = knownMixtureSource(cal, nominalMixtureProtection(l), DefaultFuelOptions().WidebandDelay)
	if len(l.Warnings) != 0 {
		t.Fatalf("notes on the log: %q", l.Warnings)
	}
	if l.Get(logdata.O2Front) == nil || l.Has(logdata.Lambda) != wideband || l.Get(logdata.LambdaTarget) != nil {
		t.Fatalf("channels were not read as meant: narrow band %v, wideband %v, commanded mixture %v", l.Get(logdata.O2Front) != nil, l.Has(logdata.Lambda), l.Get(logdata.LambdaTarget) != nil)
	}
	return l
}

// The fuelling check on a pull in which the narrow-band sensor reads lean for
// six seconds. Without a wideband column that is a serious finding. With a
// wideband column that reads lean as well, but without the commanded mixture,
// the wideband cannot be judged. The narrow band is looked at wherever the
// wideband gives nothing to go by, so the finding stays.
func TestLeanNarrowBandIsReportedBesideAWidebandThatCannotBeJudged(t *testing.T) {
	_, cal := synth(t)
	for _, wideband := range []bool{false, true} {
		p, err := Fuel(cal, []*logdata.Log{leanNarrowBandPull(t, cal, wideband)}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		var serious, others []string
		for _, f := range p.Findings {
			if f.Severity == Danger {
				serious = append(serious, f.Title)
			} else {
				others = append(others, f.Title)
			}
		}
		t.Logf("wideband column %v: serious %q; other findings %q; summary: %s", wideband, serious, others, p.Summary)
		if !hasFinding(p.Findings, "Front oxygen sensor not rich under load") {
			t.Errorf("wideband column in the log: %v. For 6 s at full throttle, 2800 rpm and 2.4 g/rev the narrow-band sensor read 0.2 V (and the wideband lambda 1.04). The fuelling check has no serious finding; summary: %s; other findings: %q; samples left out: %v",
				wideband, p.Summary, others, p.Samples.Rejected)
		}
	}
}

// oneLeanReadingPull writes a log: 30 s of closed-loop cruising with fuel
// trims of -6 % at one point of the MAF curve, then a 6 s pull in power mode
// at the same MAF voltage with 0.80 commanded. The wideband reads 3 % rich in
// the pull, except on "lean" rows in a row in the middle of it, where it
// reads lambda 1.04: 30 % leaner than commanded.
func oneLeanReadingPull(t *testing.T, cal *model.Cal, lean int) (*logdata.Log, int) {
	t.Helper()
	const cell, nClosed, nOpen = 38, 300, 60
	volts := cal.Table(model.MAFScale).X[cell]
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Mass Airflow Sensor Voltage (V),A/F Correction #1 (%),A/F Learning #1 (%),Lambda target,AEM Lambda Ratio (lambda)\r\n")
	for i := 0; i < nClosed+nOpen; i++ {
		rpm, load, tps, stft, target, lam := 4400.0, 0.9, 22.0, -6+0.5*math.Sin(float64(i)), 1.0, 1.0
		if i >= nClosed {
			rpm, load, tps, stft, target, lam = 2800, 2.4, 100, 0, 0.80, 0.80*0.97
			if k := i - nClosed - nOpen/2; k >= 0 && k < lean {
				lam = 1.04
			}
		}
		fmt.Fprintf(&b, "%.1f,%.0f,%.2f,%.0f,90,%.2f,%.2f,0,%.2f,%.3f\r\n", float64(i)*0.1, rpm, load, tps, volts, stft, target, lam)
	}
	l, err := logdata.ParseCSV("pull.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	l = knownMixtureSource(cal, nominalMixtureProtection(l), DefaultFuelOptions().WidebandDelay)
	if len(l.Warnings) != 0 {
		t.Fatalf("notes on the log: %q", l.Warnings)
	}
	return l, cell
}

// "They size nothing, but one of them is enough to keep the airflow of the
// points it falls on, and it is reported" (safety-and-limits.md, on power-mode
// samples leaner than "Ignore trims beyond"). With the default wideband delay
// of 0.15 s and a log of ten rows a second, the value read off the line
// between two readings is half as lean as one lean reading among rich ones,
// and inside the limit. Whether the wideband read lean is therefore judged by
// the leaner of the two readings around a sample's moment.
func TestOneVeryLeanReadingIsEnough(t *testing.T) {
	_, cal := synth(t)
	bias := cal.MAFBiasValue()
	for _, tc := range []struct {
		lean  int
		delay float64
	}{
		{2, 0.15}, // what the repository tests: holds
		{1, 0.10}, // one reading, delay a whole number of rows: holds
		{1, 0.15}, // one reading, default delay
	} {
		l, cell := oneLeanReadingPull(t, cal, tc.lean)
		opt := DefaultMAFOptions()
		opt.WidebandDelay = tc.delay
		p, err := MAF(cal, []*logdata.Log{l}, opt)
		if err != nil {
			t.Fatal(err)
		}
		pc := 0.0
		for _, c := range p.Maps[0].Cells {
			if c.Col == cell {
				pc = ((c.New-bias)/(c.Old-bias) - 1) * 100
			}
		}
		warned := findingText(p, "Wideband read very lean in power mode") != ""
		t.Logf("%d reading(s) of lambda 1.04 against 0.80, wideband delay %.2f s: point changes by %+.1f %%; lean reading reported: %v; summary: %s", tc.lean, tc.delay, pc, warned, p.Summary)
		if pc < 0 || !warned {
			t.Errorf("%d reading(s) of lambda 1.04 against 0.80 commanded (30 %% lean, limit 25 %%) among power-mode readings 3 %% rich, wideband delay %.2f s: the point of the curve changes by %+.1f %% airflow; the lean reading is reported: %v; summary: %s; samples left out: %v",
				tc.lean, tc.delay, pc, warned, p.Summary, p.Samples.Rejected)
		}
	}
}
