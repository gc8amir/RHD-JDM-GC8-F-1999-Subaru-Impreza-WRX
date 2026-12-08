package logdata

import (
	"fmt"
	"strings"
	"testing"
)

// sourceAssumptions lists, per wideband observation, whether its time is an
// assumption, as Fuel and MAF see it.
func sourceAssumptions(l *Log) []bool {
	delay := 0.0
	l.WidebandKey, l.WidebandTune, l.ExternalWideband, l.WidebandDelay = ControllerLambda, "test", true, &delay
	qualified := l.QualifiedWideband("test")
	_, rows := qualified.EngineRows()
	var out []bool
	for _, e := range qualified.WidebandObservations(delay, rows) {
		out = append(out, e.Assumed)
	}
	return out
}

// A normalized copy of a log must not make the time of a wideband reading
// a measurement where the original left it an assumption (PR 32 review,
// F2). A clock that moved in coarse steps and restarted was read with five
// assumed observations; the copy's scoped marker reopened them as timed
// once the coarse steps no longer showed in the copy.
func TestNormalizedCopyKeepsEverySourceAssumption(t *testing.T) {
	stamps := []string{"0", "N/A", "0.05", "0.1", "0.15", "0.2", "0.25", "0", "0.05", "0.1", "xx", "0.15", "0.2", "0.25", "0.25",
		"N/A", "0.3", "", "0.35", "0.4", "0.45", "0.5", "0.55", "0.6", "0.6", "0.65", "0.7", "0.75", "0.75", "0.8"}
	lambda := []string{".9", ".82", ".8", ".8", "1.2", ".9", ".82", ".8", ".9", ".82", ".82", ".82", ".82", ".82", "1.2",
		"1.2", ".82", "1.2", "1.2", ".8", "1.2", ".9", "1.2", ".82", ".82", ".9", "1.2", ".82", "1.2", "1.2"}
	var coarse strings.Builder
	coarse.WriteString("Time (s),Engine speed (rpm),AEM Lambda Ratio (lambda)\n")
	for i, stamp := range stamps {
		fmt.Fprintf(&coarse, "%s,%d,%s\n", stamp, 2000+10*i, lambda[i])
	}
	var noClock strings.Builder
	noClock.WriteString("Engine speed (rpm),AEM Lambda Ratio (lambda)\n")
	for i := range 12 {
		fmt.Fprintf(&noClock, "%d,%s\n", 2000+10*i, lambda[i])
	}
	for _, tc := range []struct {
		name, csv string
		scoped    bool // whether the copy may name its row estimates
	}{
		{"coarse steps and a restart", coarse.String(), true},
		{"no clock at all", noClock.String(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := mustParse(t, tc.csv)
			if !l.TimeEstimated {
				t.Fatal("the original's clock should be an estimate")
			}
			original := sourceAssumptions(l)
			for round := 1; round <= 2; round++ {
				out := normalizedClockCSV(t, l)
				if !tc.scoped && strings.Contains(out, rowEstimatedSourceMarker) {
					t.Fatalf("round %d: a copy of a log with no clock names row estimates:\n%s", round, out)
				}
				l = mustParse(t, out)
				got := sourceAssumptions(l)
				if len(got) != len(original) {
					t.Fatalf("round %d: %d observations, want %d", round, len(got), len(original))
				}
				for i := range original {
					if original[i] && !got[i] {
						t.Errorf("round %d: observation %d was an assumption and is timed in the copy", round, i)
					}
				}
			}
		})
	}
}
