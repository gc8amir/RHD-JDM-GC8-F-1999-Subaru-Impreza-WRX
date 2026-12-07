package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// "Proportional boost control enabled" in the tune holds increases of the
// base duty: the proportional share of the duty is not in the logged
// correction. It holds nothing else. A correction that takes duty out on
// target is sized as on any other tune, and the result does not say that no
// sample was on target.
func TestProportionalBoostControlHoldsIncreasesOnly(t *testing.T) {
	for _, prop := range []float64{0, 1} {
		f, _ := synth(t)
		setCell(t, f, "boost_prop_enable", 0, 0, prop)
		cal := model.Bind(f)

		// The ECU takes 5 % duty out on target.
		l := monitoredBoostDrive("pull", steady(cal, 60, 4000, 0, -5), true)
		p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
		if err != nil {
			t.Fatalf("flag %v: %v", prop, err)
		}
		down := 0
		for _, c := range p.Maps[0].Cells {
			if c.New < c.Old {
				down++
			}
		}
		if down == 0 || p.Samples.Used != 60 {
			t.Errorf("flag %v: %d cell(s) lowered, %d of 60 rows used, rejected %v; summary %s", prop, down, p.Samples.Used, p.Samples.Rejected, p.Summary)
		}
		if hasFinding(p.Findings, "No steady on-target boost") {
			t.Errorf("flag %v: the result says that no sample was on target", prop)
		}

		// The ECU adds 5 % duty on target, with every reading clean.
		l = monitoredBoostDrive("pull", steady(cal, 60, 4000, -.5, 5), true)
		p, err = Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
		if err != nil {
			t.Fatalf("flag %v: %v", prop, err)
		}
		up := 0
		for _, c := range p.Maps[0].Cells {
			if c.New > c.Old {
				up++
			}
		}
		held := ""
		for _, fd := range p.Findings {
			if fd.Title == "Duty increase held" {
				held += fd.Detail
			}
		}
		switch {
		case prop == 0 && up == 0:
			t.Errorf("flag off: the clean drive raises no duty: %s; warn %v", p.Summary, findings(p, Warn))
		case prop == 1 && up != 0:
			t.Errorf("flag on: duty raised on %d cell(s)", up)
		case prop == 1 && !strings.Contains(held, "proportional boost control is enabled in this tune"):
			t.Errorf("flag on: the held increase does not name the flag: %q; warn %v", held, findings(p, Warn))
		}
	}
}
