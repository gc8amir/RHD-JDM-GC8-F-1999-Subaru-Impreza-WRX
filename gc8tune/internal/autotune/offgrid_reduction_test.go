package autotune

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// A rich baseline must actually earn reductions at the visited breakpoints.
// Move just the adverse reading off the ECU grid to test its protective effect
// separately from interpolated correction sizing and from the warning text.
func TestControllerReadingProtectsARichCellBetweenECUPolls(t *testing.T) {
	_, cal := synth(t)
	const fuelRow, fuelCol, mafPoint = 8, 11, 40
	fb := cal.Table(model.FuelBase)
	scale := cal.Table(model.MAFScale)
	const hz, firstPoll, nextPoll = 32, 640, 644
	for _, tc := range []struct {
		name       string
		when       int
		measured   float64
		nextTarget float64
		wantCuts   bool
		ambiguous  bool
		move       bool
	}{
		{"rich baseline", -1, .76, .80, true, false, false},
		{"moderately lean on ECU poll", firstPoll, .90, .80, false, false, false},
		{"moderately lean between ECU polls", firstPoll + 1, .90, .80, false, false, false},
		{"very lean between ECU polls", firstPoll + 1, 1.20, .80, false, false, false},
		{"rich at two breakpoints with the same command", -1, .76, .80, true, false, true},
		{"moderate peak between breakpoints with the same command", firstPoll + 1, .90, .80, false, false, true},
		{"severe peak between breakpoints with the same command", firstPoll + 1, 1.20, .80, false, false, true},
		{"different commands at surrounding ECU polls", firstPoll + 1, .90, .95, false, true, false},
		{"changing breakpoints without an adverse reading", -1, .76, .95, true, false, true},
		{"adverse reading between different breakpoints", firstPoll + 1, .90, .95, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var csv strings.Builder
			fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
			for tick := 0; tick < hz*45; tick++ {
				engine := strings.Repeat(",", 8)
				if tick%4 == 0 {
					target := .80
					row, col, point := fuelRow, fuelCol, mafPoint
					if tick >= nextPoll {
						target = tc.nextTarget
						if tc.move {
							row, col, point = fuelRow+1, fuelCol+1, mafPoint+4
						}
					}
					engine = fmt.Sprintf("%.0f,%.5f,100,90,%.5f,%.2f,0,0,0.88", fb.Y[row], fb.X[col], scale.X[point], target)
				}
				// For the moving-point control, remove all source readings between
				// the two polls except the one adverse reading under test.
				if tc.move && tick > firstPoll && tick < nextPoll && tick != tc.when {
					continue
				}
				source := .76
				if tick == tc.when {
					source = tc.measured
				}
				fmt.Fprintf(&csv, "%.5f,%s,%.2f\n", float64(tick)/hz, engine, source)
			}
			l, err := logdata.ParseCSV("synthetic-rich-baseline.csv", []byte(csv.String()), logdata.Options{})
			if err != nil || l.TimeEstimated {
				t.Fatalf("expected a measured clock: %v", err)
			}
			l = knownMixtureSource(cal, nominalMixtureProtection(l), 0)
			opt := DefaultFuelOptions()
			opt.Correct, opt.AllowLeaner = true, true
			f, err := Fuel(cal, []*logdata.Log{l}, opt)
			if err != nil {
				t.Fatal(err)
			}
			m, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			const isolated = "Isolated wideband reading at a held MAF breakpoint"
			wantIsolated := tc.measured == .90 && !tc.ambiguous
			found := false
			for _, finding := range m.Findings {
				if finding.Title != isolated {
					continue
				}
				found = true
				stamp := fmt.Sprintf("controller time %g s", float64(tc.when)/hz)
				if finding.Severity != Info || !strings.Contains(finding.Detail, "lambda 0.90") ||
					!strings.Contains(finding.Detail, stamp) || !uncertainDwell.MatchString(finding.Detail) {
					t.Errorf("expected the measured peak, source time and unknown dwell in an informational finding, got %+v", finding)
				}
				if tc.move {
					for _, point := range []int{mafPoint, mafPoint + 4} {
						if !strings.Contains(finding.Detail, fmt.Sprintf("%.2f", scale.X[point])) {
							t.Errorf("the two ECU readings bound the peak's voltage; missing %.2f V in %q", scale.X[point], finding.Detail)
						}
					}
				}
			}
			if wantIsolated && findingText(m, "Wideband read lean in power mode for a while") != "" {
				t.Error("a single reading was also reported as a sustained lean run")
			}
			if found != wantIsolated {
				t.Errorf("isolated MAF observation at a held breakpoint = %v, want %v", found, wantIsolated)
			}
			// A reading between two different commands is reported as one
			// that cannot be judged against either, with its source time.
			stamp := fmt.Sprintf("controller time %g s", float64(tc.when)/hz)
			for _, unresolved := range []struct {
				p     *Proposal
				title string
			}{
				{f, "Wideband reading at a change of operating state"},
				{m, "Wideband peak between different ECU operating conditions"},
			} {
				p := unresolved.p
				got := findingText(p, unresolved.title)
				if (got != "") != tc.ambiguous {
					t.Errorf("%s %q = %q, want present %v", p.Module, unresolved.title, got, tc.ambiguous)
				} else if got != "" && (!strings.Contains(got, "lambda 0.90") || !strings.Contains(got, stamp) || !strings.Contains(got, "1 controller reading")) {
					t.Errorf("%s %q: want the one reading, lambda 0.90 and its %s, got %q", p.Module, unresolved.title, stamp, got)
				}
			}
			cases := []struct {
				proposal *Proposal
				row, col int
			}{{f, fuelRow, fuelCol}, {m, 0, mafPoint}, {f, fuelRow + 1, fuelCol + 1}, {m, 0, mafPoint + 4}}
			if !tc.move {
				cases = cases[:2]
			}
			for _, analysis := range cases {
				p := analysis.proposal
				cut := false
				for _, c := range p.Maps[0].Cells {
					if c.Row == analysis.row && c.Col == analysis.col && c.New < c.Old {
						cut = true
					}
				}
				if cut != tc.wantCuts {
					t.Errorf("%s reduced breakpoint [%d][%d] = %v, want %v", p.Module, analysis.row, analysis.col, cut, tc.wantCuts)
				}
				if tc.ambiguous {
					for _, finding := range p.Findings {
						if strings.Contains(finding.Detail, "lambda 0.90 against 0.80 commanded") {
							t.Errorf("%s asserted a rich command where the other bracket commands 0.95: %s", p.Module, finding.Detail)
						}
					}
				}
			}
		})
	}
}
