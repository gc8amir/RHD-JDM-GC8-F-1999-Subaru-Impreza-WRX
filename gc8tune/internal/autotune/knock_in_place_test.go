package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Retard that was already in place when it was first read is knock whose
// beginning is not in the log: it happened before the recording began, in a
// pause, or since a reading too old to compare with. It may have been on a
// cell the log shows as quiet later on. Timing used to be given back there
// on the strength of that quiet running, in the same pass.
//
// Each drive holds ten seconds or more of quiet running at 4400 rpm and
// 2.26 g/rev, on a tune 2° below its reference, and one knock event read
// somewhere else.
func TestNothingIsRestoredWhileRetardOfUnknownOriginIsInTheLogs(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const row, col = 9, 11 // 4400 rpm and 2.26 g/rev
	type drive struct {
		name  string
		build func(knock bool) *logdata.Log
	}
	cols := func(n int, boost func(i int) bool, retard func(i int) float64) *logdata.Log {
		return withReadings(handLog("drive", n, map[string]func(i int) float64{
			logdata.RPM: func(i int) float64 {
				if boost(i) {
					return base.Y[row]
				}
				return base.Y[3] // 2000 rpm
			},
			logdata.Load: func(i int) float64 {
				if boost(i) {
					return base.X[col]
				}
				return base.X[1] // 0.66 g/rev
			},
			logdata.TPS:       konst(60),
			logdata.ECT:       konst(90),
			logdata.Knock:     retard,
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}))
	}
	for _, d := range []drive{
		{"retard in place when the recording begins", func(knock bool) *logdata.Log {
			// Three seconds of cruising while the retard comes back to
			// zero, then ten seconds on boost.
			return cols(130, func(i int) bool { return i >= 30 }, func(i int) float64 {
				if !knock || i >= 30 {
					return 0
				}
				return -4.2 + 0.14*float64(i)
			})
		}},
		{"retard in place after a pause in the recording", func(knock bool) *logdata.Log {
			l := cols(130, func(i int) bool { return i < 100 }, func(i int) float64 {
				if !knock || i < 100 {
					return 0
				}
				return -4.2 + 0.14*float64(i-100)
			})
			l.Gap[100] = true
			for i := 100; i < len(l.Time); i++ {
				l.Time[i] += 60
			}
			return l
		}},
		{"a log written every two seconds", func(knock bool) *logdata.Log {
			l := cols(16, func(i int) bool { return i < 10 }, func(i int) float64 {
				if !knock || i < 10 {
					return 0
				}
				return -4.2
			})
			for i := range l.Time {
				l.Time[i] = 2 * float64(i)
			}
			return l
		}},
	} {
		quiet, err := Knock(cal, ref, []*logdata.Log{d.build(false)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		if g := gainedAt(quiet)[[2]int{row, col}]; g <= 0 {
			t.Fatalf("%s, without the retard: the cell at %.0f rpm and %.2f g/rev should be given timing back; gains: %v; warnings: %v", d.name, base.Y[row], base.X[col], cellNames(base, gainedAt(quiet)), findings(quiet, Warn))
		}
		p, err := Knock(cal, ref, []*logdata.Log{d.build(true)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 || !ev[0].InPlace {
			t.Fatalf("%s: want one event, with its retard already in place: %+v", d.name, ev)
		}
		if g := gainedAt(p); len(g) > 0 {
			t.Errorf("%s: timing is given back at %v. The finding: %s", d.name, cellNames(base, g), findingText(p, "Knock events"))
		}
		if why := nothingRestored(t, p); !strings.Contains(why, "already in place when it was first read (drive;") {
			t.Errorf("%s: the reason for restoring nothing should be the retard that was already in place, and name the log: %s", d.name, why)
		}
		if text := findingText(p, "Knock events"); !strings.Contains(text, "no timing is restored while such an event is in the logs") {
			t.Errorf("%s: the finding on the events does not say that nothing is restored: %s", d.name, text)
		}
	}
}
