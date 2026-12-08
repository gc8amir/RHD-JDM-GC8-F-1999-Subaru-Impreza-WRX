package autotune

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// sharedRow is one of two rows of a capture written with the same time:
// whether it holds the readings of the ECU, and what the wideband read on
// it.
type sharedRow struct {
	ecu    bool
	lambda string
}

// sharedTimeCapture is the capture of Codex's issue 27: a steady pull on
// one cell of the fuel map and one point of the MAF curve, 300 rows 1/8 s
// apart, with a wideband whose source is confirmed for the tune and whose
// delay is 0.25 s. The wideband reads the commanded lambda 0.80, but at
// four moments (rows 60, 120, 180 and 240) the capture holds two rows
// written with the same time, pair.
func sharedTimeCapture(t *testing.T, cal *model.Cal, pair [2]sharedRow) *logdata.Log {
	t.Helper()
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	engine := fmt.Sprintf("%.0f,%.3f,100,90,%.3f,0.80,0,0.00,0.88", fb.Y[row], fb.X[col], volts)
	none := strings.Repeat(",", 8)
	var csv strings.Builder
	fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
	for i := 0; i < 300; i++ {
		stamp := strconv.FormatFloat(float64(i)*0.125, 'f', 3, 64)
		if i == 0 || i%60 != 0 {
			fmt.Fprintf(&csv, "%s,%s,0.800\n", stamp, engine)
			continue
		}
		for _, r := range pair {
			fields := none
			if r.ecu {
				fields = engine
			}
			fmt.Fprintf(&csv, "%s,%s,%s\n", stamp, fields, r.lambda)
		}
	}
	l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), 0.25)
}

// Codex's issue 27: at four moments of a pull the wideband controller's
// readings, lambda 1.20 and the commanded 0.80, share the time written for
// them. Where the lean reading came first in each pair, the fuelling check
// previously attributed 0.5 s to the four instants and MAF reported four lean
// samples; with the two rows of each pair the other way round, neither
// did. Both orders now give the same findings, which warn: the two readings
// of one time are one moment, and a sample that reads that moment reads
// both. The pair is two rows of the ECU, or one of them is a row of the
// controller alone (as a log merged by time leaves it), holding the lean
// reading or the commanded one. Different readings at one time size
// nothing: with two rows of the ECU, the MAF analysis judges four samples
// fewer than with 0.80 in both rows of each pair, and then nothing is
// lean.
func TestReadingsThatShareATimeWarnWhateverTheirOrder(t *testing.T) {
	_, cal := synth(t)
	report := func(pair [2]sharedRow) (lean string, fuel, maf []string, judged string) {
		t.Helper()
		l := sharedTimeCapture(t, cal, pair)
		pf, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		pm, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range pf.Findings {
			fuel = append(fuel, f.Title+": "+f.Detail)
		}
		for _, f := range pm.Findings {
			maf = append(maf, f.Title+": "+f.Detail)
		}
		judged, _, _ = strings.Cut(findingText(pm, "Wideband data used"), " power-mode samples were judged")
		return findingText(pf, "Leaner than commanded under load"), fuel, maf, judged
	}
	commanded := sharedRow{true, "0.800"}
	_, fuel, maf, judged := report([2]sharedRow{commanded, commanded})
	for _, f := range append(fuel, maf...) {
		if title, _, _ := strings.Cut(f, ": "); strings.Contains(strings.ToLower(title), "lean") {
			t.Errorf("0.80 in both rows of each pair: %s", f)
		}
	}
	control, err := strconv.Atoi(judged)
	if err != nil {
		t.Fatalf("0.80 in both rows of each pair: the MAF analysis judged %q samples", judged)
	}
	for _, c := range []struct {
		name string
		lean sharedRow
		rich sharedRow
	}{
		{"two rows of the ECU", sharedRow{true, "1.200"}, sharedRow{true, "0.800"}},
		{"the lean reading on a row of the controller alone", sharedRow{false, "1.200"}, sharedRow{true, "0.800"}},
		{"the commanded reading on a row of the controller alone", sharedRow{true, "1.200"}, sharedRow{false, "0.800"}},
	} {
		leanFirst, fuelFirst, mafFirst, judgedFirst := report([2]sharedRow{c.lean, c.rich})
		_, fuelSecond, mafSecond, judgedSecond := report([2]sharedRow{c.rich, c.lean})
		if !strings.Contains(leanFirst, "4 distinct reading(s)") || !strings.Contains(leanFirst, "Dwell is unknown for 4") || strings.HasPrefix(leanFirst, "For ") {
			t.Errorf("%s, the lean reading first: the fuelling check gives %q", c.name, leanFirst)
		}
		if !strings.Contains(strings.Join(mafFirst, "\n"), "on 4 sample(s)") {
			t.Errorf("%s, the lean reading first: the MAF analysis gives\n%s", c.name, strings.Join(mafFirst, "\n"))
		}
		if a, b := strings.Join(fuelFirst, "\n"), strings.Join(fuelSecond, "\n"); a != b {
			t.Errorf("%s: the fuelling check, the lean reading first:\n%s\nsecond:\n%s", c.name, a, b)
		}
		if a, b := strings.Join(mafFirst, "\n"), strings.Join(mafSecond, "\n"); a != b {
			t.Errorf("%s: the MAF analysis, the lean reading first:\n%s\nsecond:\n%s", c.name, a, b)
		}
		if c.lean.ecu && c.rich.ecu && (judgedFirst != strconv.Itoa(control-4) || judgedSecond != judgedFirst) {
			t.Errorf("%s: the MAF analysis judged %s samples with the lean reading first and %s with it second; want %d, four fewer than with 0.80 in both", c.name, judgedFirst, judgedSecond, control-4)
		}
	}
}
