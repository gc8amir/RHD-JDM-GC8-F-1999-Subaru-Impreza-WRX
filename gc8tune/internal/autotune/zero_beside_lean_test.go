package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Codex's review of 22:05 UTC on issue 27: at four moments of a pull the
// wideband controller logged lambda 1.20 and, with the same time, 0.00, a
// reading of no mixture at all. The fuelling check and the MAF analysis
// both dropped the lean reading, in either order of the two rows, though
// the alignment kept 1.20 as the leanest reading of each moment: a moment
// whose richest reading was 0 or below was taken to have no reading. The
// lean reading now warns as it does beside the commanded 0.80, in both
// orders and whichever of the two rows is the ECU's; a moment with 0 in
// both rows gives no lean finding, and a moment with 0 beside 0.80 none
// either. Neither moment sizes anything (as before), and a moment with 0
// beside 0.80 is counted as an implausible reading in both analyses.
func TestALeanReadingBesideAReadingOfZeroAtTheSameTimeWarns(t *testing.T) {
	_, cal := synth(t)
	type report struct {
		fuelLean, mafLean, judged string
		fuel, maf                 []string
		implausible               [2]int // samples left out as such, by the fuelling check and the MAF analysis
	}
	run := func(pair [2]sharedRow) report {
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
		var r report
		r.implausible = [2]int{pf.Samples.Rejected["implausible reading"], pm.Samples.Rejected["implausible reading"]}
		for _, f := range pf.Findings {
			r.fuel = append(r.fuel, f.Title+": "+f.Detail)
		}
		for _, f := range pm.Findings {
			r.maf = append(r.maf, f.Title+": "+f.Detail)
			if strings.Contains(f.Detail, "on 4 sample(s)") {
				r.mafLean = f.Title + ": " + f.Detail
			}
		}
		r.fuelLean = findingText(pf, "Leaner than commanded under load")
		r.judged, _, _ = strings.Cut(findingText(pm, "Wideband data used"), " power-mode samples were judged")
		return r
	}
	lean := func(r report) []string {
		var out []string
		for _, f := range append(append([]string{}, r.fuel...), r.maf...) {
			if title, _, _ := strings.Cut(f, ": "); strings.Contains(strings.ToLower(title), "lean") {
				out = append(out, f)
			}
		}
		return out
	}
	for _, c := range []struct {
		name       string
		lean, zero sharedRow
		rich       sharedRow // the same, with the commanded 0.80 for the 0
	}{
		{"two rows of the ECU", sharedRow{true, "1.200"}, sharedRow{true, "0.000"}, sharedRow{true, "0.800"}},
		{"the lean reading on a row of the controller alone", sharedRow{false, "1.200"}, sharedRow{true, "0.000"}, sharedRow{true, "0.800"}},
		{"the 0 on a row of the controller alone", sharedRow{true, "1.200"}, sharedRow{false, "0.000"}, sharedRow{false, "0.800"}},
	} {
		want := run([2]sharedRow{c.lean, c.rich})
		if !strings.Contains(want.fuelLean, "4 distinct reading(s)") || !strings.Contains(want.fuelLean, "Dwell is unknown for 4") || strings.HasPrefix(want.fuelLean, "For ") || want.mafLean == "" {
			t.Fatalf("%s, 1.20 beside 0.80: the fuelling check gives %q, the MAF analysis %q", c.name, want.fuelLean, want.mafLean)
		}
		for _, order := range []struct {
			name string
			pair [2]sharedRow
		}{{"1.20 first", [2]sharedRow{c.lean, c.zero}}, {"0 first", [2]sharedRow{c.zero, c.lean}}} {
			got := run(order.pair)
			if got.fuelLean != want.fuelLean {
				t.Errorf("%s, %s: the fuelling check gives %q, want %q as beside 0.80", c.name, order.name, got.fuelLean, want.fuelLean)
			}
			if got.mafLean != want.mafLean {
				t.Errorf("%s, %s: the MAF analysis gives %q, want %q as beside 0.80", c.name, order.name, got.mafLean, want.mafLean)
			}
			if got.judged != want.judged {
				t.Errorf("%s, %s: the MAF analysis judged %s samples, %s beside 0.80", c.name, order.name, got.judged, want.judged)
			}
		}
		for _, pair := range [][2]sharedRow{{c.zero, c.zero}, {c.zero, c.rich}, {c.rich, c.zero}} {
			r := run(pair)
			if f := lean(r); len(f) > 0 {
				t.Errorf("%s, %s and %s: %s", c.name, pair[0].lambda, pair[1].lambda, strings.Join(f, "\n"))
			}
			if pair[0] != pair[1] && (r.implausible[0] == 0 || r.implausible[1] == 0) {
				t.Errorf("%s, %s and %s: samples left out as an implausible reading: %d by the fuelling check, %d by the MAF analysis", c.name, pair[0].lambda, pair[1].lambda, r.implausible[0], r.implausible[1])
			}
		}
		if r := run([2]sharedRow{c.rich, c.rich}); r.implausible != [2]int{} {
			t.Errorf("%s, 0.80 in both rows: samples left out as an implausible reading: %v", c.name, r.implausible)
		}
	}
}

// A wideband reading of 0 is no reading of the mixture, beside a lean one
// or on its own. Where two rows in four of a pull 20 % lean read 0, so that
// the readings around some moments are all 0, the pull is lean all the
// same: such a moment says nothing and does not end the run of lean
// samples, in the fuelling check or in the MAF analysis, and no airflow is
// taken out where the pull ran.
func TestAWidebandReadingOfZeroDoesNotEndALeanRun(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	for _, secs := range []float64{2, 3.5} {
		l := quickPull(cal, secs, 0.96)
		lam := l.Get(logdata.Lambda)
		zeros := 0
		for i := 1600; i < 1600+int(secs*10); i++ {
			if i%4 == 1 || i%4 == 2 {
				lam[i] = 0
				zeros++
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
			t.Errorf("airflow analysis, pull of %.1f s with the wideband 20 %% lean and %d readings of 0: %d point(s) the pull crossed lose airflow; warnings %v; summary: %s; samples left out: %v",
				secs, zeros, lost, findings(p, Warn), p.Summary, p.Samples.Rejected)
		}
		f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if !hasFinding(f.Findings, "Leaner than commanded under load") {
			t.Errorf("fuelling check, pull of %.1f s with the wideband 20 %% lean and %d readings of 0: serious findings %v; summary: %s; samples left out: %v",
				secs, zeros, findings(f, Danger), f.Summary, f.Samples.Rejected)
		}
	}
}
