package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 23cj. "What the analyses assume" in docs/safety-and-limits.md: a row
// with an empty field is left out by the analysis that needs that field,
// and how long something lasted is then judged from the rows that are left.
// The fuelling check left out a poll without engine speed or load, and its
// time with it: every duration of the check lost a quarter of a second at
// such a poll of a log at 4 polls a second.

// The time of a row that is not read goes with the row read before it, as
// on the log without it; a pause anywhere between two rows read is a pause
// before the second; a row not read stands for nothing.
func TestStandForGivesTheTimeOfARowNotReadToTheRowBefore(t *testing.T) {
	l := &logdata.Log{Time: []float64{0, 0.25, 0.5, 0.75, 1, 1.25}, Gap: make([]bool, 6)}
	skip := func(rows ...int) func(int) bool {
		return func(i int) bool {
			for _, r := range rows {
				if r == i {
					return false
				}
			}
			return true
		}
	}
	for _, c := range []struct {
		name  string
		pause int // the row with a pause before it, or -1
		read  func(int) bool
		want  string
	}{
		{"all rows", -1, skip(), "[0.25 0.25 0.25 0.25 0.25 0.25]"},
		{"row 2 not read", -1, skip(2), "[0.25 0.5 0 0.25 0.25 0.25]"},
		{"rows 2 and 3 not read", -1, skip(2, 3), "[0.25 0.75 0 0 0.25 0.25]"},
		{"the last row not read", -1, skip(5), "[0.25 0.25 0.25 0.25 0.25 0]"},
		{"row 2 not read, a pause before it", 2, skip(2), "[0.25 0.25 0 0.25 0.25 0.25]"},
		{"row 2 not read, a pause before row 3", 3, skip(2), "[0.25 0.25 0 0.25 0.25 0.25]"},
		{"row 2 read, a pause before it", 2, skip(), "[0.25 0.25 0.25 0.25 0.25 0.25]"},
		{"row 4 not read, a pause before row 2", 2, skip(4), "[0.25 0.25 0.25 0.5 0 0.25]"},
	} {
		for i := range l.Gap {
			l.Gap[i] = i == c.pause
		}
		if got := fmt.Sprint(standFor(l, c.read)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// rowsLeftPull is a narrowband log of 4 polls a second, without a wideband
// and without the commanded mixture: cruise at 2500 rpm, and from 5 s to 25
// s a pull on cell 8,11 of the fuel map of the simulated tune (4000 rpm and
// 2.19 g/rev) on boost, with the throttle at throttle(t) and the front
// oxygen sensor at 0.88 V, or at 0.45 V on the polls lean names. The poll
// at is kind: "complete", "no speed", "no load", "partial" (neither) or
// "none" (left out). With pause the log has a pause before that poll; where
// it is left out, before the poll after it.
func rowsLeftPull(cal *model.Cal, throttle func(t float64) float64, at int, kind string, pause bool, lean ...int) *logdata.Log {
	fb := cal.Table(model.FuelBase)
	l := &logdata.Log{Name: "pull"}
	cols := map[string][]float64{}
	for poll := 0; poll < 120; poll++ {
		if poll == at && kind == "none" {
			continue
		}
		tm := float64(poll) / 4
		r, ld, tps, manifold, front := 2500.0, 0.80, 15.0, 60.0, 0.45
		if tm >= 5 && tm < 25 {
			r, ld, tps, manifold, front = fb.Y[8], fb.X[11], throttle(tm), 190, 0.88
			for _, k := range lean {
				if k == poll {
					front = 0.45
				}
			}
		}
		duty := cal.WGBaseDuty(r, tps) + 5
		if poll == at {
			switch kind {
			case "partial":
				r, ld = math.NaN(), math.NaN()
			case "no speed":
				r = math.NaN()
			case "no load":
				ld = math.NaN()
			}
		}
		l.Time = append(l.Time, tm)
		l.Gap = append(l.Gap, pause && (poll == at || (kind == "none" && poll == at+1)))
		for k, v := range map[string]float64{
			logdata.RPM: r, logdata.Load: ld, logdata.TPS: tps, logdata.ECT: 90, logdata.O2Front: front,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1,
			logdata.MAP: manifold, logdata.BoostTarget: manifold, logdata.Baro: 100, logdata.InjDuty: 55,
			logdata.WGDuty: duty, logdata.WGIntegral: 5,
		} {
			cols[k] = append(cols[k], v)
		}
	}
	for _, info := range logdata.Known {
		if d, ok := cols[info.Key]; ok {
			l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: d})
		}
	}
	return l
}

func fullThrottle(float64) float64 { return 100 }

// rowsLeftFinding runs the fuelling check on l and returns the text of the
// finding title.
func rowsLeftFinding(t *testing.T, cal *model.Cal, l *logdata.Log, title string) string {
	t.Helper()
	p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	return findingText(p, title)
}

const notRich = "Front oxygen sensor not rich under load"

var partialKinds = []string{"no speed", "no load", "partial"}

// In a log without the commanded mixture, the note on the wideband readings
// that could not be judged gave 19.8 s for the 20 s pull where one poll of
// it lacks its engine speed, its load or both, and 20.0 s where that poll
// is complete or left out.
func TestTheWidebandWithoutCommandNoteKeepsTheTimeOfAPollWithoutSpeedOrLoad(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const title = "Wideband reading without the commanded mixture"
	for _, kind := range append([]string{"complete", "none"}, partialKinds...) {
		l := partialPollDrive(cal, fb.Y[8], fb.X[11], func(int) float64 { return 100 }, partialPollAt(640, kind), func(int) bool { return false })
		if got := rowsLeftFinding(t, cal, l, title); !strings.HasPrefix(got, "For 20.0 s in power mode") {
			t.Errorf("poll at 20 s %s: %q, want it to start with \"For 20.0 s in power mode\"", kind, got)
		}
	}
}

// Two lean polls of the front oxygen sensor in a pull: the second without
// its engine speed, its load or both gave no warning, while the same poll
// complete, or left out, gives "Front oxygen sensor not rich under load".
// The check now reads the log as it reads it without that poll, whatever
// the voltages around it: the poll before stands for its time, and the
// voltage on it is not read (line 23ck).
func TestTheNarrowbandCheckReadsALogWithAPollWithoutSpeedOrLoadAsWithoutIt(t *testing.T) {
	_, cal := synth(t)
	for _, c := range []struct {
		name string
		lean []int
		warn bool // whether the log without the poll gives the warning
	}{
		{"lean on polls 80 and 81", []int{80, 81}, true},
		{"lean on poll 80", []int{80}, true},
		{"lean on poll 81", []int{81}, false},
		{"lean on polls 81 and 82", []int{81, 82}, false},
		{"rich", nil, false},
	} {
		without := rowsLeftFinding(t, cal, rowsLeftPull(cal, fullThrottle, 81, "none", false, c.lean...), notRich)
		if (without != "") != c.warn {
			t.Fatalf("%s, poll 81 left out: %q, want a warning %v", c.name, without, c.warn)
		}
		for _, kind := range partialKinds {
			if got := rowsLeftFinding(t, cal, rowsLeftPull(cal, fullThrottle, 81, kind, false, c.lean...), notRich); got != without {
				t.Errorf("%s, poll 81 %s: %q, want as without it: %q", c.name, kind, got, without)
			}
		}
	}
	if got := rowsLeftFinding(t, cal, rowsLeftPull(cal, fullThrottle, 81, "complete", false, 80, 81), notRich); got == "" {
		t.Error("lean on polls 80 and 81, all complete: no warning")
	}
}

// Where the throttle is still opening, the check reads the front sensor
// once the engine has been in power mode under load for half a second. The
// time of a poll without engine speed or load near the start of the pull
// counts toward it: two lean polls half a second into power mode give the
// warning with that poll complete or left out, and gave none with it
// lacking engine speed or load.
func TestPowerModeTimeRunsOnPastAPollWithoutSpeedOrLoad(t *testing.T) {
	_, cal := synth(t)
	opening := func(t float64) float64 { return math.Min(100, 60+20*(t-5)) }
	if s := cal.PE(4000, 2.19, opening(5)); s != model.PEOn {
		t.Fatalf("power mode at the start of the pull: %v, want on", s)
	}
	for _, kind := range append([]string{"complete", "none"}, partialKinds...) {
		if got := rowsLeftFinding(t, cal, rowsLeftPull(cal, opening, 21, kind, false, 22, 23), notRich); got == "" {
			t.Errorf("poll 21 %s, lean on polls 22 and 23: no warning", kind)
		}
	}
	// Without the half second the two polls are not read: the throttle is
	// still opening.
	if got := rowsLeftFinding(t, cal, rowsLeftPull(cal, opening, 21, "complete", false, 21, 22), notRich); got != "" {
		t.Errorf("lean on polls 21 and 22, a quarter of a second into power mode: %q, want no warning", got)
	}
}

// A pause before a poll without engine speed or load is a pause before the
// poll after it: the poll before the pause stands for its own time, not for
// the time up to the poll after it.
func TestAPauseAtAPollWithoutSpeedOrLoadEndsTheTimeOfThePollBefore(t *testing.T) {
	_, cal := synth(t)
	without := rowsLeftFinding(t, cal, rowsLeftPull(cal, fullThrottle, 81, "none", true, 80, 81), notRich)
	if without != "" {
		t.Fatalf("poll 81 left out, a pause before poll 82: %q, want no warning", without)
	}
	for _, kind := range partialKinds {
		if got := rowsLeftFinding(t, cal, rowsLeftPull(cal, fullThrottle, 81, kind, true, 80, 81), notRich); got != without {
			t.Errorf("poll 81 %s with a pause before it: %q, want as without it: %q", kind, got, without)
		}
	}
}
