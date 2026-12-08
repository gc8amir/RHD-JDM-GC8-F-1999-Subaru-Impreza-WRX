package autotune

import (
	"strings"
	"testing"
)

// SAFE-1 of the review of PR 32 (line 23bw). A verified wideband reading
// leaner than commanded between two ECU polls that read on target was to
// hold the MAF points of both polls: the polls' own readings, which do not
// hold them, are set aside. Where the long-term trim was positive, the
// calibration took a poll's own reading, corrected by that trim, as lean
// enough to hold the point by itself and kept it. The rule that holds a
// point by its own reading judges the reading as logged, against the
// logged command: it found the poll on target, nothing held the point, and
// airflow came out of it (6.2 %) next to a reading 12.5 % lean. The safety
// and limits document says such a reading can hold a reduction even where
// neither poll holds that reading.
func TestALeanReadingBetweenTwoPollsHoldsTheirMAFPointWhateverTheTrim(t *testing.T) {
	_, cal := synth(t)
	readings := func(polls, between string) map[int]string {
		return map[int]string{640: polls, 641: between, 644: polls}
	}
	for _, tc := range []struct {
		name string
		pull noPollPull
		// why is part of the reason point 40 is held. Where it is empty, the
		// polls do not hold the point by their own readings: the same log
		// without the lean reading takes airflow out of it.
		why string
	}{
		{"12.5 % lean, the polls on target, trim +5 %", noPollPull{readings: readings("0.80", "0.90"), ltft: 5}, ""},
		{"7.5 % lean, the polls on target, trim +5 %", noPollPull{readings: readings("0.80", "0.86"), ltft: 5}, ""},
		{"12.5 % lean, the polls 1.25 % rich, trim +5.5 %", noPollPull{readings: readings("0.79", "0.90"), ltft: 5.5}, ""},
		{"12.5 % lean, the polls 5 % rich, trim +10 %", noPollPull{readings: readings("0.76", "0.90"), ltft: 10}, ""},
		{"12.5 % lean, the polls on target, no trim", noPollPull{readings: readings("0.80", "0.90")}, ""},
		// A poll whose own reading is more than 4 % lean holds the point by
		// itself, and keeps its reading.
		{"12.5 % lean, the polls 5 % lean, trim +5 %", noPollPull{readings: readings("0.84", "0.90"), ltft: 5}, "more than 4 % leaner than commanded under load"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := tc.pull
			base.readings = map[int]string{640: tc.pull.readings[640], 644: tc.pull.readings[644]}
			if b := noPollRun(t, cal, base); tc.why == "" && !(b.maf < 0) {
				t.Fatalf("the pull takes no airflow out of point 40 without the lean reading (%+.1f %%, held for %q); the case proves nothing", b.maf, b.mafHold)
			}
			r := noPollRun(t, cal, tc.pull)
			if r.maf < 0 || r.mafHold == "" {
				t.Errorf("airflow %+.1f %% at point 40, held for %q, next to a reading leaner than commanded between two of its polls", r.maf, r.mafHold)
			}
			if !strings.Contains(r.mafHold, tc.why) {
				t.Errorf("point 40 is held for %q, want %q", r.mafHold, tc.why)
			}
			if r.fuel < 0 {
				t.Errorf("fuel %+.1f %% taken out of cell [8 11] next to the lean reading", r.fuel)
			}
		})
	}
}
