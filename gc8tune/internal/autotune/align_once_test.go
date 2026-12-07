package autotune

import (
	"testing"

	"gc8tune/internal/logdata"
)

// Line 23be of WORKLOG.md: the fuelling check and the MAF analysis each
// aligned the wideband readings of a log twice, once for the readings and
// once to learn which of them rest on a time that is an assumption
// (12,845,056 bytes against 6,422,528 for one alignment of a 100,000-row
// file, by Codex's measurement). Each now aligns them once per log.
func TestAnAnalysisAlignsTheWidebandOfALogOnce(t *testing.T) {
	_, cal := synth(t)
	plain := [2]sharedRow{{ecu: true, lambda: "0.800"}, {ecu: true, lambda: "0.800"}}
	logs := []*logdata.Log{sharedTimeCapture(t, cal, plain), sharedTimeCapture(t, cal, plain)}
	for _, analysis := range []struct {
		name string
		run  func() error
	}{
		{"fuel", func() error { _, err := Fuel(cal, logs, DefaultFuelOptions()); return err }},
		{"MAF", func() error { _, err := MAF(cal, logs, DefaultMAFOptions()); return err }},
	} {
		before := logdata.Alignments()
		if err := analysis.run(); err != nil {
			t.Fatal(err)
		}
		if got := logdata.Alignments() - before; got != uint64(len(logs)) {
			t.Errorf("the %s analysis aligned the wideband readings of %d logs %d times, want %d", analysis.name, len(logs), got, len(logs))
		}
	}
}
