package autotune

import (
	"math"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Trim readings written hours apart are not a stretch of closed-loop
// running, also where the logger wrote rows without a time before its clock
// started. 80 readings 13 hours apart after 26 such rows were taken to be
// 0.1 s apart, and the airflow analysis proposed seven cells from them; the
// same readings with every time present proposed nothing. Found by Codex
// (companion repository, issue 12, `TestPeerSparseMAFAfterLoggerClockStarts`).
// The rows without a time carry no trim, so they give no evidence in any
// of the cases; ten rows a second is the case that must still propose.
func TestTrimReadingsHoursApartProposeNoAirflowChange(t *testing.T) {
	_, cal := synth(t)
	const rows = 106
	for _, tc := range []struct {
		name          string
		step          time.Duration
		withoutTime   int
		withoutTrim   int
		wantsEvidence bool
	}{
		{"ten rows a second", 100 * time.Millisecond, 0, 26, true},
		{"13 hours apart, every row with a time", 13 * time.Hour, 0, 26, false},
		{"13 hours apart after 26 rows without a time", 13 * time.Hour, 26, 26, false},
		{"13 hours apart after 60 rows without a time", 13 * time.Hour, 60, 60, false},
		{"ten rows a second after 60 rows without a time", 100 * time.Millisecond, 60, 60, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drive := handLog("drive", rows, map[string]func(int) float64{
				logdata.MAFVolts: konst(cal.Table(model.MAFScale).X[30]),
				logdata.STFT: func(i int) float64 {
					if i < tc.withoutTrim {
						return math.NaN()
					}
					return 6 + 2*math.Sin(float64(i)*0.5)
				},
				logdata.LTFT: konst(0), logdata.ECT: konst(90),
				logdata.RPM: konst(2500), logdata.TPS: konst(12), logdata.LambdaTarget: konst(1),
			})
			start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
			l := restamped(t, drive, rows, func(i int) string {
				if i < tc.withoutTime {
					return ""
				}
				return start.Add(time.Duration(i) * tc.step).Format("2006-01-02 15:04:05.000")
			})
			p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantsEvidence {
				if p.Samples.Used == 0 || p.Changes() == 0 {
					t.Fatalf("ten rows a second gave no evidence: %d rows used, %d cell(s) changed; notes %v", p.Samples.Used, p.Changes(), l.Warnings)
				}
				return
			}
			if p.Samples.Used != 0 || p.Changes() != 0 {
				t.Fatalf("readings 13 hours apart counted as closed-loop running: %d rows used, %d cell(s) changed; estimated time %v, notes %v", p.Samples.Used, p.Changes(), l.TimeEstimated, l.Warnings)
			}
		})
	}
}
