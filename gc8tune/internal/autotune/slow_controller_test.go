package autotune

import (
	"math"
	"regexp"
	"testing"

	"gc8tune/internal/logdata"
)

// A controller whose readings lie half a second or more apart cannot show
// that a lean reading taken while the airflow changed lasted less than half
// a second. Such a reading counts as a lean condition, as one in steady
// running does. The same reading from a controller that reads ten times a
// second, with readings that are not lean next to it, lasted a moment only.
func TestASlowControllerCannotShowALeanReadingWasBrief(t *testing.T) {
	_, cal := synth(t)
	const (
		brief     = "Wideband read very lean for a moment in power mode"
		serious   = "Wideband read very lean in power mode"
		underLoad = "Leaner than commanded under load"
		at        = 1600 + 15 // 1.5 s into a pull of 3.5 s
	)
	titled := func(p *Proposal, title string) *Finding {
		for i := range p.Findings {
			if p.Findings[i].Title == title {
				return &p.Findings[i]
			}
		}
		return nil
	}
	claimed := regexp.MustCompile(`\bFor [0-9]+(\.[0-9]+)? s\b`)
	for _, tc := range []struct {
		name        string
		every       int // the controller reads on one row in every so many (rows are 0.1 s apart)
		lambda      float64
		fuelSerious bool // fuelling check: very lean, serious
		fuelBrief   bool // fuelling check: very lean for a moment
		fuelUnder   bool // fuelling check: leaner than commanded under load
		mafSerious  bool
		mafBrief    bool
	}{
		{"very lean, ten readings a second", 1, 1.20, false, true, false, false, true},
		{"very lean, two readings a second", 5, 1.20, true, false, true, true, false},
		{"moderately lean, ten readings a second", 1, 0.90, false, false, false, false, false},
		{"moderately lean, two readings a second", 5, 0.90, false, false, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := quickPull(cal, 3.5, 0.80*0.97)
			lam := l.Get(logdata.Lambda)
			for i := range lam {
				if i%tc.every != 0 {
					lam[i] = math.NaN()
				}
			}
			lam[at] = tc.lambda
			o2 := l.Get(logdata.O2Front)
			for i := range o2 {
				o2[i] = 0.85 // the narrow band reads rich throughout
			}
			f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
			if err != nil {
				t.Fatal(err)
			}
			m, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range []struct {
				p     *Proposal
				title string
				want  bool
			}{
				{f, serious, tc.fuelSerious}, {f, brief, tc.fuelBrief}, {f, underLoad, tc.fuelUnder},
				{m, serious, tc.mafSerious}, {m, brief, tc.mafBrief},
			} {
				got := titled(c.p, c.title)
				if (got != nil) != c.want {
					t.Errorf("%s %q = %v, want %v; serious %v, warnings %v", c.p.Module, c.title, got != nil, c.want, findings(c.p, Danger), findings(c.p, Warn))
					continue
				}
				if got == nil || tc.every == 1 {
					continue
				}
				// One reading from a slow controller: how long it lasted is
				// not known, and the finding does not give it a duration.
				if got.Severity != Danger || claimed.MatchString(got.Detail) || !uncertainDwell.MatchString(got.Detail) {
					t.Errorf("%s %q: want a serious finding without a duration that says the duration is unknown, got %s: %s", c.p.Module, c.title, got.Severity, got.Detail)
				}
			}
		})
	}
}
