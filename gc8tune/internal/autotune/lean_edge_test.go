package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
)

// As the throttle closes at the end of a pull, the fuel cut that follows
// shows on the last samples of power mode, because the wideband reads late.
// Such a reading counts as part of a lean run that lasted, but it is not
// how lean the engine ran: the reading quoted as the leanest comes from the
// samples inside power mode while there are any. A pull 12 % lean
// throughout used to be reported with "the leanest was lambda 1.50 (88 %
// lean)", which is the fuel cut.
func TestTheLeanestReadingQuotedIsNotTheFuelCutAtTheEndOfAPull(t *testing.T) {
	_, cal := synth(t)
	const nCruise, nPull = 1600, 60
	pull := func(last float64) *logdata.Log {
		// Six seconds at lambda 0.90 against 0.80 commanded; the last row
		// of the pull reads what the wideband shows of the state after it.
		l := quickPull(cal, 6, 0.90)
		l.Channel(logdata.Lambda).Data[nCruise+nPull-1] = last
		return l
	}
	detail := func(p *Proposal, title string) string {
		t.Helper()
		d := findingText(p, title)
		if d == "" {
			t.Fatalf("no finding %q; findings: %v %v %v", title, findings(p, Danger), findings(p, Warn), findings(p, Info))
		}
		return d
	}

	// The fuelling check, with the fuel cut on the last row.
	f, err := Fuel(cal, []*logdata.Log{pull(1.50)}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	d := detail(f, "Leaner than commanded under load")
	if !strings.Contains(d, "The leanest was lambda 0.90 against 0.80 commanded") || strings.Contains(d, "lambda 1.50") {
		t.Errorf("fuelling check, a pull at lambda 0.90 against 0.80 with lambda 1.50 on its last row: the finding should quote 0.90 as the leanest: %s", d)
	}

	// The airflow analysis, with a reading on the last row that is leaner
	// than the pull and inside the limit beyond which nothing is sized.
	p, err := MAF(cal, []*logdata.Log{pull(0.98)}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	d = detail(p, "Wideband read lean in power mode for a while")
	if !strings.Contains(d, "lambda 0.90") || strings.Contains(d, "lambda 0.98") {
		t.Errorf("airflow analysis, a pull at lambda 0.90 against 0.80 with lambda 0.98 on its last row: the finding should quote 0.90 as the leanest: %s", d)
	}
	f, err = Fuel(cal, []*logdata.Log{pull(0.98)}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	d = detail(f, "Leaner than commanded under load")
	if !strings.Contains(d, "The leanest was lambda 0.90 against 0.80 commanded") {
		t.Errorf("fuelling check, the same pull: the finding should quote 0.90 as the leanest: %s", d)
	}

	// A reading inside power mode that is leaner than the rest is quoted,
	// as before: it is the engine's own.
	l := quickPull(cal, 6, 0.90)
	l.Channel(logdata.Lambda).Data[nCruise+30] = 0.98
	f, err = Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if d = detail(f, "Leaner than commanded under load"); !strings.Contains(d, "The leanest was lambda 0.98 against 0.80 commanded") {
		t.Errorf("fuelling check, lambda 0.98 in the middle of a pull at 0.90: the finding should quote 0.98 as the leanest: %s", d)
	}

	// Where a lean run lies at the end of power mode as a whole, its
	// readings are all there is to quote. Half a second and more of them
	// count as a lean condition: the pull is on target until its last
	// 0.6 s. The last three rows lie within 0.3 s of the end.
	l = quickPull(cal, 6, 0.80)
	for i := nCruise + nPull - 6; i < nCruise+nPull; i++ {
		l.Channel(logdata.Lambda).Data[i] = 0.92
	}
	l.Channel(logdata.Lambda).Data[nCruise+nPull-1] = 0.96
	f, err = Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if d = detail(f, "Leaner than commanded under load"); !strings.Contains(d, "The leanest was lambda 0.92 against 0.80 commanded") {
		t.Errorf("fuelling check, the last 0.6 s of a pull lean at 0.92 with 0.96 on the last row: the finding should quote 0.92, read inside power mode: %s", d)
	}
}

// A stretch of power mode so short that every sample of it lies within 0.3 s
// of its start or its end has no reading from inside power mode. Lean for
// half a second or more, it is still reported, and the reading quoted says
// where it was taken.
func TestALeanReadingQuotedFromTheEdgeOfPowerModeSaysSo(t *testing.T) {
	_, cal := synth(t)
	l := quickPull(cal, 0.6, 0.92)
	f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	d := findingText(f, "Leaner than commanded under load")
	if d == "" {
		t.Fatalf("0.6 s of power mode at lambda 0.92 against 0.80 commanded: no finding; findings: %v %v %v", findings(f, Danger), findings(f, Warn), findings(f, Info))
	}
	if !strings.Contains(d, "read as power mode started or ended") || !strings.Contains(d, "holds no reading from inside power mode") {
		t.Errorf("0.6 s of power mode, lean throughout: the reading quoted was taken as power mode started or ended, and the finding should say so: %s", d)
	}
	// A pull that lasts gives a reading from inside, and nothing of the kind is said.
	f, err = Fuel(cal, []*logdata.Log{quickPull(cal, 6, 0.92)}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if d = findingText(f, "Leaner than commanded under load"); d == "" || strings.Contains(d, "read as power mode started or ended") {
		t.Errorf("six seconds of power mode, lean throughout: %s", d)
	}
}
