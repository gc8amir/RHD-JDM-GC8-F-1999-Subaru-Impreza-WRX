package autotune

import (
	"math"
	"strconv"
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
//
// The same holds for a time column of elapsed seconds (Codex's comment on
// issue 12 of 13:41 UTC): 80 readings 46,800 s apart after 80 rows without a
// time proposed nothing, and after 81 such rows, more than half of the
// file, the column was taken to be unreadable, the rows 0.1 s apart, and
// seven cells were proposed.
func TestTrimReadingsHoursApartProposeNoAirflowChange(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name          string
		step          time.Duration
		withoutTime   int
		withoutTrim   int
		wantsEvidence bool
		seconds       bool // the time column holds elapsed seconds, not dates
		rows          int  // 106 where not given
	}{
		{"ten rows a second", 100 * time.Millisecond, 0, 26, true, false, 0},
		{"13 hours apart, every row with a time", 13 * time.Hour, 0, 26, false, false, 0},
		{"13 hours apart after 26 rows without a time", 13 * time.Hour, 26, 26, false, false, 0},
		{"13 hours apart after 60 rows without a time", 13 * time.Hour, 60, 60, false, false, 0},
		{"ten rows a second after 60 rows without a time", 100 * time.Millisecond, 60, 60, true, false, 0},
		{"46,800 s apart after 80 rows without a time", 13 * time.Hour, 80, 80, false, true, 160},
		{"46,800 s apart after 81 rows without a time", 13 * time.Hour, 81, 81, false, true, 161},
		{"0.1 s apart after 81 rows without a time", 100 * time.Millisecond, 81, 81, true, true, 161},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := tc.rows
			if rows == 0 {
				rows = 106
			}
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
				if tc.seconds {
					return strconv.FormatFloat(float64(i-tc.withoutTime)*tc.step.Seconds(), 'f', 3, 64)
				}
				return start.Add(time.Duration(i) * tc.step).Format("2006-01-02 15:04:05.000")
			})
			p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantsEvidence {
				if p.Samples.Used == 0 || p.Changes() == 0 {
					t.Fatalf("readings 0.1 s apart gave no evidence: %d rows used, %d cell(s) changed; notes %v", p.Samples.Used, p.Changes(), l.Warnings)
				}
				return
			}
			if p.Samples.Used != 0 || p.Changes() != 0 {
				t.Fatalf("readings 13 hours apart counted as closed-loop running: %d rows used, %d cell(s) changed; estimated time %v, notes %v", p.Samples.Used, p.Changes(), l.TimeEstimated, l.Warnings)
			}
		})
	}
}

// Trim readings on rows whose time is written the other way from most of
// the time column are on another clock, and give no evidence. 26 numbers
// (elapsed seconds) in front of 80 dated readings 13 hours apart, with or
// without 26 rows without a time between them, were read as a column of
// numbers: the dated rows were given times 0.1 s apart, and seven cells were
// proposed (Codex's comment on issue 12, 14:09 UTC). Where the numbers lead,
// dated readings after them were given times 0.1 s apart as well. The rows
// of the other kind are held now; the readings of the column's own kind keep
// their spacing, so readings 0.1 s apart still propose.
func TestTrimReadingsOnAnotherClockProposeNoAirflowChange(t *testing.T) {
	_, cal := synth(t)
	type part struct {
		kind  byte          // 'n' elapsed seconds 0.1 s apart, 'd' dates, 'b' no time
		count int           // rows
		step  time.Duration // between two dates
		trims bool          // the rows hold trim readings
	}
	for _, tc := range []struct {
		name          string
		parts         []part
		wantsEvidence bool
	}{
		{"26 numbers, then 80 dates 13 hours apart", []part{{'n', 26, 0, false}, {'d', 80, 13 * time.Hour, true}}, false},
		{"26 numbers, 26 rows without a time, then 80 dates 13 hours apart", []part{{'n', 26, 0, false}, {'b', 26, 0, false}, {'d', 80, 13 * time.Hour, true}}, false},
		{"100 numbers, then 80 dates 13 hours apart", []part{{'n', 100, 0, false}, {'d', 80, 13 * time.Hour, true}}, false},
		{"26 numbers, then 80 dates ten to the second", []part{{'n', 26, 0, false}, {'d', 80, 100 * time.Millisecond, true}}, true},
		{"100 numbers ten to the second, then 26 dates 13 hours apart", []part{{'n', 100, 0, true}, {'d', 26, 13 * time.Hour, false}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var kinds []byte
			var trims []bool
			var steps []time.Duration
			for _, p := range tc.parts {
				for i := 0; i < p.count; i++ {
					kinds, trims, steps = append(kinds, p.kind), append(trims, p.trims), append(steps, p.step)
				}
			}
			rows := len(kinds)
			drive := handLog("drive", rows, map[string]func(int) float64{
				logdata.MAFVolts: konst(cal.Table(model.MAFScale).X[30]),
				logdata.STFT: func(i int) float64 {
					if !trims[i] {
						return math.NaN()
					}
					return 6 + 2*math.Sin(float64(i)*0.5)
				},
				logdata.LTFT: konst(0), logdata.ECT: konst(90),
				logdata.RPM: konst(2500), logdata.TPS: konst(12), logdata.LambdaTarget: konst(1),
			})
			start := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
			numbers, dates := 0, 0
			l := restamped(t, drive, rows, func(i int) string {
				switch kinds[i] {
				case 'n':
					numbers++
					return strconv.FormatFloat(float64(numbers-1)*0.1, 'f', 3, 64)
				case 'd':
					dates++
					return start.Add(time.Duration(dates-1) * steps[i]).Format("2006-01-02 15:04:05.000")
				}
				return ""
			})
			p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantsEvidence {
				if p.Samples.Used == 0 || p.Changes() == 0 {
					t.Fatalf("readings 0.1 s apart gave no evidence: %d rows used, %d cell(s) changed; notes %v", p.Samples.Used, p.Changes(), l.Warnings)
				}
				return
			}
			if p.Samples.Used != 0 || p.Changes() != 0 {
				t.Fatalf("readings on another clock counted as closed-loop running: %d rows used, %d cell(s) changed; estimated time %v, notes %v", p.Samples.Used, p.Changes(), l.TimeEstimated, l.Warnings)
			}
		})
	}
}
