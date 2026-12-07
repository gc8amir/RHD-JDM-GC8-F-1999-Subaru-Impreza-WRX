package autotune

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

func knockEvents(p *Proposal) []KnockEvent {
	ev, _ := p.Extra["events"].([]KnockEvent)
	return ev
}

func findingText(p *Proposal, title string) string {
	for _, f := range p.Findings {
		if f.Title == title {
			return f.Detail
		}
	}
	return ""
}

// pullCSV writes a pull at 2.2 g/rev as a log file, ten rows a second. The
// clock of the file is stamp(i); knock(i) is the knock retard, NaN for an
// empty field.
func pullCSV(t *testing.T, rows int, stamp func(i int) float64, knock func(i int) float64) *logdata.Log {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),IAM (0..1)\r\n")
	for i := 0; i < rows; i++ {
		k := ""
		if v := knock(i); !math.IsNaN(v) {
			k = fmt.Sprintf("%.1f", v)
		}
		fmt.Fprintf(&b, "%.1f,%.0f,%.2f,100,90,%s,0,1\r\n", stamp(i), 4000+5*float64(i), 2.2, k)
	}
	l, err := logdata.ParseCSV("pull.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Retard that is in plain view counts as knock, whether or not the step
// itself was logged: after a stall of the logger, after one reading the
// program does not understand, at the start of a recording, and at the start
// of a second recording in the same file.
func TestKnockRetardInViewIsAnEvent(t *testing.T) {
	_, cal := synth(t)
	tenth := func(i int) float64 { return float64(i) * 0.1 }
	stall := func(at int, hole float64) func(int) float64 {
		return func(i int) float64 {
			if i >= at {
				return float64(i)*0.1 + hole
			}
			return float64(i) * 0.1
		}
	}
	from := func(row int) func(int) float64 {
		return func(i int) float64 {
			if i >= row {
				return -4.2
			}
			return 0
		}
	}
	for _, tc := range []struct {
		name    string
		stamp   func(int) float64
		knock   func(int) float64
		events  int
		inPlace int
	}{
		{"every row logged", tenth, from(100), 1, 0},
		{"the logger stalls for 0.8 s where the retard steps", stall(100, 0.8), from(100), 1, 0},
		{"the logger stalls for 1.2 s where the retard steps", stall(100, 1.2), from(100), 1, 1},
		{"a single reading above zero on the row before the step", tenth, func(i int) float64 {
			if i == 99 {
				return 1.5
			}
			return from(100)(i)
		}, 1, 0},
		{"the recording starts with the retard in place", tenth, from(0), 1, 1},
		{"a second recording in the file starts with the retard in place", func(i int) float64 {
			return float64(i%150) * 0.1
		}, from(100), 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := pullCSV(t, 300, tc.stamp, tc.knock)
			p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
			if err != nil {
				t.Fatal(err)
			}
			ev := knockEvents(p)
			late := 0
			for _, e := range ev {
				if e.InPlace {
					late++
				}
			}
			if len(ev) != tc.events || late != tc.inPlace {
				t.Errorf("%d event(s), %d of them with the retard already in place; want %d and %d. Notes on the log: %q", len(ev), late, tc.events, tc.inPlace, l.Warnings)
			}
			if n, _ := timingCuts(p); n == 0 {
				t.Errorf("4.2° of retard is read on a pull at 2.2 g/rev and no timing is removed: %s", p.Summary)
			}
			if strings.Contains(p.Summary, "No knock") {
				t.Errorf("summary: %s", p.Summary)
			}
			text := findingText(p, "Knock events")
			if text == "" {
				t.Fatalf("no finding on the knock events: %+v", p.Findings)
			}
			if said := strings.Contains(text, "already in place"); said != (tc.inPlace > 0) {
				t.Errorf("finding: %s", text)
			}
		})
	}
}

// Retard that stays where it is is one event, not one for every pause,
// unreadable value or empty row it is seen across. Only when nothing was
// read for longer than the program trusts an old reading does retard that is
// still in place count again.
func TestKnockRetardThatStaysIsCountedOnce(t *testing.T) {
	_, cal := synth(t)
	stays := func(i int) float64 {
		if i >= 50 {
			return -2.1 // shallower than a single event that is acted on
		}
		return 0
	}
	tenth := func(i int) float64 { return float64(i) * 0.1 }
	without := func(first, last int) func(int) float64 {
		return func(i int) float64 {
			if i >= first && i <= last {
				return math.NaN()
			}
			return stays(i)
		}
	}
	for _, tc := range []struct {
		name   string
		stamp  func(int) float64
		knock  func(int) float64
		events int
	}{
		{"nothing in between", tenth, stays, 1},
		{"a stall of 1.2 s while the retard is in place", func(i int) float64 {
			if i >= 100 {
				return float64(i)*0.1 + 1.2
			}
			return float64(i) * 0.1
		}, stays, 1},
		{"one reading above zero while the retard is in place", tenth, func(i int) float64 {
			if i == 100 {
				return 1.5
			}
			return stays(i)
		}, 1},
		{"three seconds without a reading", tenth, without(100, 129), 1},
		{"six seconds without a reading", tenth, without(100, 159), 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := pullCSV(t, 300, tc.stamp, tc.knock)
			p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
			if err != nil {
				t.Fatal(err)
			}
			ev := knockEvents(p)
			if len(ev) != tc.events {
				t.Fatalf("%d event(s), want %d: %s", len(ev), tc.events, findingText(p, "Knock events"))
			}
			if ev[len(ev)-1].InPlace != (tc.events > 1) {
				t.Errorf("events: %+v", ev)
			}
			if tc.events == 1 {
				if n, _ := timingCuts(p); n != 0 {
					t.Errorf("one shallow event removes timing on %d cell(s): %s", n, p.Summary)
				}
			}
		})
	}
}

// sparsePull is a minute at idle and then a pull, with a knock column that
// holds a reading only now and then: 0 on the first row, -4.2° once a second
// during the pull.
func sparsePull() *logdata.Log {
	at := func(idle, pull float64) func(int) float64 {
		return func(i int) float64 {
			if i < 600 {
				return idle
			}
			return pull
		}
	}
	return handLog("sparse", 700, map[string]func(i int) float64{
		logdata.RPM:  at(800, 5600),
		logdata.Load: at(0.3, 2.4),
		logdata.TPS:  konst(100),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			switch {
			case i == 0:
				return 0
			case i >= 620 && i%10 == 0:
				return -4.2
			}
			return math.NaN()
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
}

// A step found against a reading taken long before is placed where the
// retard was read, not half way to where the old reading was taken: timing
// goes where the engine ran, and the event counts under the load it was read
// at.
func TestKnockEventIsPlacedWhereTheRetardWasRead(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	for _, minLoad := range []float64{0, 1.5} {
		opt := DefaultKnockOptions()
		opt.MinLoad = minLoad
		p, err := Knock(cal, nil, []*logdata.Log{sparsePull()}, opt)
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 {
			t.Fatalf("ignore below %.1f g/rev: %d event(s), want one: %+v", minLoad, len(ev), ev)
		}
		if e := ev[0]; e.RPM != 5600 || e.Load != 2.4 || !e.InPlace {
			t.Errorf("ignore below %.1f g/rev: the retard was read at 5600 rpm and 2.4 g/rev; the event is placed at %.0f rpm and %.2f g/rev (retard already in place: %v)", minLoad, e.RPM, e.Load, e.InPlace)
		}
		cut := 0
		for _, mc := range p.Maps {
			for _, c := range mc.Cells {
				if c.New >= c.Old {
					continue
				}
				cut++
				if base.Y[c.Row] < 5000 {
					t.Errorf("ignore below %.1f g/rev: timing removed in %s at %.0f rpm and %.2f g/rev; the engine ran at 800 rpm and at 5600 rpm only", minLoad, mc.MapID, base.Y[c.Row], base.X[c.Col])
				}
			}
		}
		if cut == 0 {
			t.Errorf("ignore below %.1f g/rev: nothing is removed where 4.2° of retard was read: %s", minLoad, p.Summary)
		}
		if text := findingText(p, "Light-load events ignored"); text != "" {
			t.Errorf("ignore below %.1f g/rev: an event read at 2.4 g/rev counts as light load: %s", minLoad, text)
		}
		if text := findingText(p, "Knock events"); !strings.Contains(text, "already in place") || !strings.Contains(text, "5600 rpm") {
			t.Errorf("finding: %s", text)
		}
	}
}

// Between two fresh readings the knock happened between them, and the event
// is placed midway as before, also in a log written once a second and with
// a knock reading on every second row only.
func TestKnockEventBetweenFreshReadings(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name    string
		every   float64 // seconds between rows
		readOn  int     // a knock reading on every n-th row
		wantRPM float64
	}{
		{"ten rows a second", 0.1, 1, 4950},
		{"one row a second", 1.0, 1, 4950},
		{"a reading on every second row", 0.1, 2, 4900},
	} {
		l := handLog("pull", 60, map[string]func(i int) float64{
			logdata.RPM:  func(i int) float64 { return 2000 + 100*float64(i) },
			logdata.Load: konst(2.2),
			logdata.TPS:  konst(100),
			logdata.ECT:  konst(90),
			logdata.Knock: func(i int) float64 {
				switch {
				case i%tc.readOn != 0:
					return math.NaN()
				case i >= 30:
					return -4.2
				}
				return 0
			},
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		})
		for i := range l.Time {
			l.Time[i] = float64(i) * tc.every
		}
		p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 {
			t.Fatalf("%s: %d event(s), want one", tc.name, len(ev))
		}
		if e := ev[0]; e.RPM != tc.wantRPM || e.InPlace {
			t.Errorf("%s: the event is placed at %.0f rpm (retard already in place: %v), want %.0f rpm and a step that was seen", tc.name, e.RPM, e.InPlace, tc.wantRPM)
		}
		if strings.Contains(findingText(p, "Knock events"), "already in place") {
			t.Errorf("%s: finding: %s", tc.name, findingText(p, "Knock events"))
		}
	}
}

// tipIn is one drive logged every so many seconds: 20 s of cruising at
// 3600 rpm and 0.66 g/rev, then the throttle floored. Half a second later
// the load is at 1.94 g/rev, and after that at 2.26 g/rev, while engine speed
// rises by 200 rpm a second. The feedback retard reads -4.2° from the first
// row at 1.94 g/rev on and comes back by 0.7° every half second.
func tipIn(every float64) *logdata.Log {
	since := func(i int) float64 { return float64(i)*every - 20 }
	l := handLog(fmt.Sprintf("tip-in every %.2f s", every), int(26/every+1e-9)+1, map[string]func(i int) float64{
		logdata.RPM: func(i int) float64 { return 3600 + 200*math.Max(0, since(i)) },
		logdata.Load: func(i int) float64 {
			switch d := since(i); {
			case d <= 1e-9:
				return 0.66
			case d < 0.5-1e-9:
				return 0.66 + (1.94-0.66)*d/0.5
			case d < 0.5+1e-9:
				return 1.94
			}
			return 2.26
		},
		logdata.TPS: func(i int) float64 {
			if since(i) > 1e-9 {
				return 100
			}
			return 14
		},
		logdata.ECT: konst(90),
		logdata.Knock: func(i int) float64 {
			d := since(i)
			if d < 0.5-1e-9 {
				return 0
			}
			return math.Min(0, -4.2+0.7*math.Floor((d-0.5)/0.5+1e-9))
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	for i := range l.Time {
		l.Time[i] = float64(i) * every
	}
	return l
}

// A knock step seen between two readings that lie more than a cell of the
// spark map apart is placed where the retard was read, not half way. On a
// tip-in logged a few times a second the reading before the step is the last
// one at cruise and the next is on boost: half way between them is a load
// the engine passed in an instant, and timing taken out there would leave
// the cells on which the retard was read as they were. "Ignore below load"
// is judged by the load at which the retard was read.
func TestKnockStepBetweenReadingsFarApartOnTheMapIsPlacedWhereTheRetardWasRead(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	for _, every := range []float64{0.1, 0.25, 0.5, 1} {
		l := tipIn(every)
		knock, rpm, load := l.Get(logdata.Knock), l.Get(logdata.RPM), l.Get(logdata.Load)
		first := -1
		for i, k := range knock {
			if k < 0 {
				first = i
				break
			}
		}
		at := fmt.Sprintf("logged every %.2f s, %.1f° of retard first read at %.0f rpm and %.2f g/rev, the row before at %.0f rpm and %.2f g/rev", every, -knock[first], rpm[first], load[first], rpm[first-1], load[first-1])
		for _, minLoad := range []float64{0, 1.5} {
			opt := DefaultKnockOptions()
			opt.MinLoad = minLoad
			p, err := Knock(cal, nil, []*logdata.Log{l}, opt)
			if err != nil {
				t.Fatal(err)
			}
			ev := knockEvents(p)
			if len(ev) != 1 {
				t.Fatalf("%s: %d event(s), want one: %+v", at, len(ev), ev)
			}
			if e := ev[0]; e.RPM != rpm[first] || e.Load != load[first] || e.InPlace {
				t.Errorf("%s: the event is placed at %.0f rpm and %.2f g/rev (retard already in place: %v), want where the retard was read and a step that was seen", at, e.RPM, e.Load, e.InPlace)
			}
			if text := findingText(p, "Knock events"); !strings.Contains(text, "In 1 of them the reading before the step lay more than one row or one column of the spark map away") {
				t.Errorf("%s: the finding on the knock events does not say that the reading before the step lay further away: %s", at, text)
			}
			if text := findingText(p, "Light-load events ignored"); text != "" {
				t.Errorf("%s, ignore below %.1f g/rev: the event counts as light load: %s", at, minLoad, text)
			}
			ec := p.Maps[0].Evidence
			cut := map[[2]int]bool{}
			for _, mc := range p.Maps {
				if mc.MapID != model.SparkBase && mc.MapID != model.SparkLearned {
					continue
				}
				for _, c := range mc.Cells {
					if c.New >= c.Old {
						continue
					}
					cut[[2]int{c.Row, c.Col}] = true
					if ec[c.Row][c.Col].Seconds == 0 {
						t.Errorf("%s, ignore below %.1f g/rev: %s loses timing at %.0f rpm and %.2f g/rev, where the log holds not one row", at, minLoad, mc.MapID, base.Y[c.Row], base.X[c.Col])
					}
				}
			}
			cells, _, _, err := grid.Weights2(base.Y, base.X, rpm[first], load[first])
			if err != nil {
				t.Fatal(err)
			}
			near := cells[0]
			for _, c := range cells {
				if c.Weight > near.Weight {
					near = c
				}
			}
			if !cut[[2]int{near.Row, near.Col}] {
				t.Errorf("%s, ignore below %.1f g/rev: the cell at %.0f rpm and %.2f g/rev, nearest to where the retard was read, keeps its timing; cells that lose timing: %v. Summary: %s", at, minLoad, base.Y[near.Row], base.X[near.Col], cut, p.Summary)
			}
		}
	}
}

// An event placed midway between two readings on the same cell is still
// judged light load or not by the load at which the retard was read.
func TestLightLoadIsJudgedByTheLoadAtWhichTheRetardWasRead(t *testing.T) {
	_, cal := synth(t)
	// Once a second, the load rising by 0.10 g/rev a second from 1.32 g/rev:
	// 1.42 g/rev on the last row without retard, 1.52 g/rev on the first
	// with it. Both lie nearest to the column at 1.46 g/rev.
	l := handLog("slow climb", 20, map[string]func(i int) float64{
		logdata.RPM:  konst(3600),
		logdata.Load: func(i int) float64 { return 1.32 + 0.1*float64(i) },
		logdata.TPS:  konst(60),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i >= 2 {
				return -4.2
			}
			return 0
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	for i := range l.Time {
		l.Time[i] = float64(i)
	}
	opt := DefaultKnockOptions()
	opt.MinLoad = 1.5
	p, err := Knock(cal, nil, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	ev := knockEvents(p)
	if len(ev) != 1 || math.Abs(ev[0].Load-1.47) > 1e-9 || ev[0].InPlace {
		t.Fatalf("4.2° of retard first read at 1.52 g/rev, the reading a second before at 1.42 g/rev: want one event placed midway at 1.47 g/rev, got %+v", ev)
	}
	if text := findingText(p, "Light-load events ignored"); text != "" {
		t.Errorf("ignore below 1.5 g/rev, retard read at 1.52 g/rev and the event placed midway at 1.47 g/rev: the event counts as light load: %s", text)
	}
	if n, _ := timingCuts(p); n == 0 {
		t.Errorf("ignore below 1.5 g/rev: 4.2° of retard read at 1.52 g/rev and no timing is removed: %s", p.Summary)
	}
}
