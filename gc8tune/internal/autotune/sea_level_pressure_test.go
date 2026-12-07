package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

func TestSeaLevelPressureEvidence(t *testing.T) {
	file, _ := synth(t)
	cal := model.Bind(file)
	for _, tc := range []struct {
		name, heading, row string
		excess, qualified  bool
	}{
		// Absolute MAP is 151.325 kPa in these cases. Comparing it to the
		// 140 kPa absolute target needs no local atmosphere. Complete
		// pressure evidence for clearing a change does need one.
		{"fixed, no baro", "Manifold Relative Pressure (kPa relative sea level)", "50", true, false},
		{"fixed, invalid baro", "Manifold Relative Pressure (kPa relative sea level),Baro (kPa)", "50,120", true, false},
		{"fixed, measured baro", "Manifold Relative Pressure (kPa relative sea level),Baro (kPa)", "50,80", true, true},
		{"direct MAP wins", "Manifold Relative Pressure (kPa relative sea level),MAP (kPa),Baro (kPa)", "50,140,80", false, true},
		{"local gauge, no baro", "Boost (psig)", "8", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "Time (s),Boost Target (kPa)," + tc.heading + "\n0,140," + tc.row + "\n1,140," + tc.row + "\n"
			l, err := logdata.ParseCSV("synthetic.csv", []byte(body), logdata.Options{})
			if err != nil {
				t.Fatal(err)
			}
			s := newProtectionSignals(cal, l)
			_, _, _, ok := s.pressure(0)
			reason := s.adverse(0, math.NaN())
			if ok != tc.qualified || strings.Contains(reason, "exceeded the logged boost target") != tc.excess {
				t.Errorf("complete pressure evidence %v, adverse %q", ok, reason)
			}
		})
	}
}
