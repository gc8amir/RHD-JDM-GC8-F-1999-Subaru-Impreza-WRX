package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// lostAt and gainedAt add up, per cell of the two main spark maps, the
// timing a result takes out or gives back.
func lostAt(p *Proposal) map[[2]int]float64 {
	out := map[[2]int]float64{}
	for _, mc := range p.Maps {
		if mc.MapID != model.SparkBase && mc.MapID != model.SparkLearned {
			continue
		}
		for _, c := range mc.Cells {
			if c.New < c.Old {
				out[[2]int{c.Row, c.Col}] += c.Old - c.New
			}
		}
	}
	return out
}

func gainedAt(p *Proposal) map[[2]int]float64 {
	out := map[[2]int]float64{}
	for _, mc := range p.Maps {
		if mc.MapID != model.SparkBase && mc.MapID != model.SparkLearned {
			continue
		}
		for _, c := range mc.Cells {
			if c.New > c.Old {
				out[[2]int{c.Row, c.Col}] += c.New - c.Old
			}
		}
	}
	return out
}

// cellNames lists cells as engine speed and load, for a message.
func cellNames(base *model.Table, cells map[[2]int]float64) []string {
	var out []string
	for r := range base.Y {
		for c := range base.X {
			if v, ok := cells[[2]int{r, c}]; ok {
				out = append(out, fmt.Sprintf("%.0f rpm / %.2f g/rev (%.1f°)", base.Y[r], base.X[c], v))
			}
		}
	}
	return out
}

// mixedDriveWithTipIn is one drive logged every so many seconds, on a tune
// that runs 2° less timing than its reference everywhere:
//
//	 0 to 30 s  steady part throttle at 3600 rpm and 1.30 g/rev, no knock
//	30 to 50 s  cruising at 3600 rpm and 0.66 g/rev
//	50 s        the throttle floored: 1.94 g/rev half a second later, then
//	            2.26 g/rev; with knock, the feedback retard reads -4.2° from
//	            the row at 1.94 g/rev on and comes back by 0.7° every half
//	            second
//
// It is the tip-in of TestKnockStepBetweenReadingsFarApartOnTheMapIsPlacedWhereTheRetardWasRead
// with half a minute of quiet running, earlier in the drive, on a load the
// tip-in passes through.
func mixedDriveWithTipIn(every float64, knock bool) *logdata.Log {
	n := int(56/every+1e-9) + 1
	tm := func(i int) float64 { return float64(i) * every }
	since := func(i int) float64 { return tm(i) - 50 }
	l := knockFixtureLog("mixed drive", n, map[string]func(i int) float64{
		logdata.RPM: func(i int) float64 { return 3600 + 200*math.Max(0, since(i)) },
		logdata.Load: func(i int) float64 {
			switch d := since(i); {
			case tm(i) < 30-1e-9:
				return 1.30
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
			return 30
		},
		logdata.ECT: konst(90),
		logdata.Knock: func(i int) float64 {
			d := since(i)
			if !knock || d < 0.5-1e-9 {
				return 0
			}
			return math.Min(0, -4.2+0.7*math.Floor((d-0.5)/0.5+1e-9))
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	for i := range l.Time {
		l.Time[i] = tm(i)
	}
	return withReadings(l)
}

// A knock step between two readings that lie far apart on the map is placed
// where the retard was read. The knock happened between the two readings,
// so it may have begun on any cell from the one to the other. None of them
// is given timing back in the same pass, and no cell next to one either,
// however long the engine ran quietly there earlier in the drive.
//
// The cell at 3600 rpm and 1.30 g/rev used to gain 1° here on the strength
// of the half minute at the start: logged twice a second or once a second
// it lies between the two readings, logged four times a second it is the
// cell of the reading before the step.
func TestNoTimingIsRestoredBetweenTheTwoReadingsOfAKnockStep(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const row, col = 7, 5 // 3600 rpm and 1.30 g/rev
	for _, every := range []float64{0.25, 0.5, 1} {
		// Without the knock the cell is given timing back: the half minute
		// on it is evidence enough.
		quiet, err := Knock(cal, ref, []*logdata.Log{mixedDriveWithTipIn(every, false)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		if g := gainedAt(quiet)[[2]int{row, col}]; g <= 0 {
			t.Fatalf("logged every %.2f s, no knock: the cell at %.0f rpm and %.2f g/rev gains %.1f°; this test needs it to be restored without the knock. Gains: %v", every, base.Y[row], base.X[col], g, cellNames(base, gainedAt(quiet)))
		}

		l := mixedDriveWithTipIn(every, true)
		knock, rpm, load := l.Get(logdata.Knock), l.Get(logdata.RPM), l.Get(logdata.Load)
		first := -1
		for i, k := range knock {
			if k < 0 {
				first = i
				break
			}
		}
		p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		at := fmt.Sprintf("logged every %.2f s: %.1f° of retard first read at %.0f rpm and %.2f g/rev, the reading before at %.0f rpm and %.2f g/rev", every, -knock[first], rpm[first], load[first], rpm[first-1], load[first-1])
		said := findingText(p, "Knock events")
		if ev := knockEvents(p); len(ev) != 1 || !ev[0].Apart {
			t.Fatalf("%s: want one event, marked as a step between readings far apart: %+v", at, ev)
		}
		if !strings.Contains(said, "no timing is restored on those cells or on the ones next to them") {
			t.Errorf("%s: the finding does not say that nothing is restored between the two readings: %s", at, said)
		}
		for rc, g := range gainedAt(p) {
			x, y := base.X[rc[1]], base.Y[rc[0]]
			// From the reading before the step to the reading with the
			// retard, both included, and one cell around.
			if x >= load[first-1]-0.16-0.08 && x <= load[first]+0.16+0.08 && y >= rpm[first-1]-400-200 && y <= rpm[first]+400+200 {
				t.Errorf("%s. %.1f° is given back at %.0f rpm and %.2f g/rev, between the two or next to it. The finding: %s", at, g, y, x, said)
			}
		}
		if g := gainedAt(p)[[2]int{row, col}]; g > 0 {
			t.Errorf("%s. The cell at %.0f rpm and %.2f g/rev gains %.1f°", at, base.Y[row], base.X[col], g)
		}
	}
}

// A log written once a second, on a tune that runs 2° less timing than its
// reference everywhere. Ten seconds on boost at 4400 rpm and 2.26 g/rev with
// no retard; then the driver eases off to 1.94 g/rev, two columns of the
// spark map lower, and the feedback retard reads -4.2° on that row.
//
// The knock happened in the second between the two readings, and the engine
// was at 2.26 g/rev when that second began. The event is placed at
// 1.94 g/rev, where the retard was read. The cell the engine came from is
// two columns away from it; it used to get timing back on the strength of
// the ten seconds before the knock.
//
// The same along the other axis (a gear change, two rows down), for a cell
// next to the one the engine came from, and for retard that is first read
// at light load right after boost with "Ignore below load" set: the event
// is not acted on, but the knock behind it may well have begun on boost.
func TestNoTimingIsRestoredOnTheCellTheEngineCameFromBeforeAKnockStep(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	type at struct{ row, col int }
	for _, tc := range []struct {
		name    string
		quiet   []at // ten seconds on each, no retard
		read    at   // then six seconds here, with -4.2°
		minLoad float64
	}{
		{name: "eased off by two columns", quiet: []at{{9, 11}}, read: at{9, 9}},
		{name: "a gear change, two rows down", quiet: []at{{11, 11}}, read: at{9, 11}},
		{name: "ten seconds on the cell beside the one the engine came from", quiet: []at{{9, 12}, {9, 11}}, read: at{9, 9}},
		{name: "retard first read at light load, right after boost", quiet: []at{{9, 11}}, read: at{9, 1}, minLoad: 1.5},
	} {
		nq := 10 * len(tc.quiet)
		where := func(i int) at {
			if i < nq {
				return tc.quiet[i/10]
			}
			return tc.read
		}
		drive := func(knock bool) *logdata.Log {
			l := knockFixtureLog("once a second", nq+6, map[string]func(i int) float64{
				logdata.RPM:  func(i int) float64 { return base.Y[where(i).row] },
				logdata.Load: func(i int) float64 { return base.X[where(i).col] },
				logdata.TPS:  konst(100),
				logdata.ECT:  konst(90),
				logdata.Knock: func(i int) float64 {
					if !knock || i < nq {
						return 0
					}
					return -4.2
				},
				logdata.FineKnock: konst(0),
				logdata.IAM:       konst(1),
			})
			for i := range l.Time {
				l.Time[i] = float64(i)
			}
			return withReadings(l)
		}
		opt := restoring()
		opt.MinLoad = tc.minLoad
		quiet, err := Knock(cal, ref, []*logdata.Log{drive(false)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range tc.quiet {
			if g := gainedAt(quiet)[[2]int{q.row, q.col}]; g <= 0 {
				t.Fatalf("%s: without the knock the cell at %.0f rpm and %.2f g/rev should be given timing back; gains: %v", tc.name, base.Y[q.row], base.X[q.col], cellNames(base, gainedAt(quiet)))
			}
		}
		p, err := Knock(cal, ref, []*logdata.Log{drive(true)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 {
			t.Fatalf("%s: %d event(s), want one: %+v", tc.name, len(ev), ev)
		}
		if e := ev[0]; !e.Apart || e.Load != base.X[tc.read.col] || e.RPM != base.Y[tc.read.row] {
			t.Errorf("%s: the event is placed at %.0f rpm and %.2f g/rev (a step between readings far apart: %v); want %.0f rpm and %.2f g/rev, where the retard was read", tc.name, e.RPM, e.Load, e.Apart, base.Y[tc.read.row], base.X[tc.read.col])
		}
		last := tc.quiet[len(tc.quiet)-1]
		if g := gainedAt(p); len(g) > 0 {
			t.Errorf("%s: 4.2° of retard first read at %.0f rpm and %.2f g/rev, the reading a second before at %.0f rpm and %.2f g/rev with no retard. Timing is given back at %v. The finding: %s",
				tc.name, base.Y[tc.read.row], base.X[tc.read.col], base.Y[last.row], base.X[last.col], cellNames(base, g), findingText(p, "Knock events"))
		}
		lost := lostAt(p)
		if tc.minLoad > 0 {
			if len(lost) > 0 || findingText(p, "Light-load events ignored") == "" {
				t.Errorf("%s, ignore below %.1f g/rev: timing comes out of %v; light-load finding: %q", tc.name, tc.minLoad, cellNames(base, lost), findingText(p, "Light-load events ignored"))
			}
		} else if lost[[2]int{tc.read.row, tc.read.col}] <= 0 {
			t.Errorf("%s: no timing is taken out where the retard was read: %v", tc.name, cellNames(base, lost))
		}
	}
}

// A pull to the top of the rev range logged once a second, which is the rate
// knockNear leaves room for. The spark map of the test tune ends at
// 6800 rpm. The last row before the gear change is at 7600 rpm and
// 2.26 g/rev with no retard; a second later, in the next gear, the engine is
// at 6250 rpm and the feedback retard reads -4.2°.
//
// The two readings are 1350 rpm apart, more than three rows of the map. But
// every engine speed above the last row is nearest to that last row, so
// judged by the nearest cells the two were next to each other, the event
// was placed half way at 6925 rpm, beyond the map again, and all of it
// landed on the last row. The rows on which the retard was read kept their
// timing.
func TestKnockStepAfterAReadingBeyondTheLastRowOfTheMapIsPlacedWhereTheRetardWasRead(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	top := base.Y[len(base.Y)-1]
	const before, after, load = 7600.0, 6250.0, 2.26
	if before <= top+400 {
		t.Fatalf("the spark map of the test tune ends at %.0f rpm; this test needs a reading well above it", top)
	}
	l := knockFixtureLog("pull to the red line, once a second", 26, map[string]func(i int) float64{
		logdata.RPM: func(i int) float64 {
			switch {
			case i < 20:
				return 3800 + 200*float64(i) // 3800 ... 7600 rpm
			case i == 20:
				return after
			}
			return after + 150*float64(i-20)
		},
		logdata.Load: konst(load),
		logdata.TPS:  konst(100),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i < 20 {
				return 0
			}
			return -4.2
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	for i := range l.Time {
		l.Time[i] = float64(i)
	}
	p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	ev := knockEvents(p)
	if len(ev) != 1 {
		t.Fatalf("%d event(s), want one: %+v", len(ev), ev)
	}
	at := fmt.Sprintf("4.2° of retard first read at %.0f rpm and %.2f g/rev, the reading a second before at %.0f rpm (the map ends at %.0f rpm)", after, load, before, top)
	if e := ev[0]; e.RPM != after || !e.Apart {
		t.Errorf("%s: the event is placed at %.0f rpm and %.2f g/rev (a step between readings far apart: %v); want where the retard was read", at, e.RPM, e.Load, e.Apart)
	}
	cells, _, _, err := grid.Weights2(base.Y, base.X, after, load)
	if err != nil {
		t.Fatal(err)
	}
	near := nearestCell(cells)
	if lost := lostAt(p); lost[[2]int{near.Row, near.Col}] <= 0 {
		t.Errorf("%s: the cell at %.0f rpm and %.2f g/rev, nearest to where the retard was read, keeps its timing; timing comes out of %v only. Summary: %s", at, base.Y[near.Row], base.X[near.Col], cellNames(base, lost), p.Summary)
	}
}

// The same at the other edge of the map. The load axis of the test tune ends
// at 2.90 g/rev. On boost the engine is at 3.60 g/rev with no retard; a
// second later the load has come down to 2.70 g/rev and the feedback retard
// reads -4.2°. The two readings are 0.90 g/rev apart, more than five columns
// of the map.
func TestKnockStepAfterAReadingBeyondTheLastColumnOfTheMapIsPlacedWhereTheRetardWasRead(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	top := base.X[len(base.X)-1]
	const before, after, rpm = 3.60, 2.70, 4400.0
	if before <= top+2*(base.X[1]-base.X[0]) {
		t.Fatalf("the load axis of the test tune ends at %.2f g/rev; this test needs a reading well above it", top)
	}
	l := knockFixtureLog("on boost, once a second", 16, map[string]func(i int) float64{
		logdata.RPM: konst(rpm),
		logdata.Load: func(i int) float64 {
			if i < 10 {
				return before
			}
			return after
		},
		logdata.TPS: konst(100),
		logdata.ECT: konst(90),
		logdata.Knock: func(i int) float64 {
			if i < 10 {
				return 0
			}
			return -4.2
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	for i := range l.Time {
		l.Time[i] = float64(i)
	}
	p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	ev := knockEvents(p)
	if len(ev) != 1 {
		t.Fatalf("%d event(s), want one: %+v", len(ev), ev)
	}
	at := fmt.Sprintf("4.2° of retard first read at %.0f rpm and %.2f g/rev, the reading a second before at %.2f g/rev (the load axis ends at %.2f g/rev)", rpm, after, before, top)
	if e := ev[0]; e.Load != after || !e.Apart {
		t.Errorf("%s: the event is placed at %.0f rpm and %.2f g/rev (a step between readings far apart: %v); want where the retard was read", at, e.RPM, e.Load, e.Apart)
	}
	cells, _, _, err := grid.Weights2(base.Y, base.X, rpm, after)
	if err != nil {
		t.Fatal(err)
	}
	near := nearestCell(cells)
	if lost := lostAt(p); lost[[2]int{near.Row, near.Col}] <= 0 {
		t.Errorf("%s: the cell at %.0f rpm and %.2f g/rev, nearest to where the retard was read, keeps its timing; timing comes out of %v only. Summary: %s", at, base.Y[near.Row], base.X[near.Col], cellNames(base, lost), p.Summary)
	}
}

// Two readings beyond the same edge of the map that lie close together are
// still close together: the event is placed half way, which the map reads at
// its last row.
func TestKnockStepBetweenTwoReadingsCloseTogetherBeyondTheMapIsPlacedHalfWay(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	last := len(base.Y) - 1
	l := knockFixtureLog("at the red line", 30, map[string]func(i int) float64{
		logdata.RPM:  func(i int) float64 { return 7000 + 20*float64(i) },
		logdata.Load: konst(2.26),
		logdata.TPS:  konst(100),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i < 20 {
				return 0
			}
			return -4.2
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	ev := knockEvents(p)
	if len(ev) != 1 {
		t.Fatalf("%d event(s), want one: %+v", len(ev), ev)
	}
	if e := ev[0]; e.Apart || e.InPlace || e.RPM != 7390 {
		t.Errorf("retard first read at 7400 rpm, the row before at 7380 rpm: the event is placed at %.0f rpm (far apart: %v, already in place: %v); want half way", e.RPM, e.Apart, e.InPlace)
	}
	if lost := lostAt(p); lost[[2]int{last, 11}] <= 0 {
		t.Errorf("no timing comes out of the last row of the map at 2.26 g/rev: %v", cellNames(base, lost))
	}
}

// How far apart two readings may lie for the event to be placed half way:
// no more than one row and no more than one column of the map. The distance
// counts, not the cells the readings are nearest to.
func TestKnockStepIsPlacedHalfWayOnlyBetweenReadingsNoMoreThanACellApart(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name                 string
		rpm0, load0          float64 // the reading before the step
		rpm1, load1          float64 // the reading with the retard
		apart                bool
		wantRPM, wantLoad    float64
		lose                 [][2]int // cells that must lose timing
		keep                 [][2]int // cells that must keep it
		everyRowHoldsReading bool
	}{
		{name: "one row up", rpm0: 3600, load0: 2.10, rpm1: 4000, load1: 2.10, wantRPM: 3800, wantLoad: 2.10, lose: [][2]int{{7, 10}, {8, 10}}},
		{name: "one row down", rpm0: 4000, load0: 2.10, rpm1: 3600, load1: 2.10, wantRPM: 3800, wantLoad: 2.10, lose: [][2]int{{7, 10}, {8, 10}}},
		// 1.375 rows: the nearest cells are next to each other, the
		// readings are not.
		{name: "a row and three eighths up", rpm0: 3600, load0: 2.10, rpm1: 4150, load1: 2.10, apart: true, wantRPM: 4150, wantLoad: 2.10, lose: [][2]int{{8, 10}, {9, 10}}, keep: [][2]int{{7, 10}}},
		{name: "two rows up", rpm0: 3600, load0: 2.10, rpm1: 4400, load1: 2.10, apart: true, wantRPM: 4400, wantLoad: 2.10, lose: [][2]int{{9, 10}}, keep: [][2]int{{7, 10}, {8, 10}}},
		{name: "two rows down", rpm0: 4400, load0: 2.10, rpm1: 3600, load1: 2.10, apart: true, wantRPM: 3600, wantLoad: 2.10, lose: [][2]int{{7, 10}}, keep: [][2]int{{8, 10}, {9, 10}}},
		{name: "one column up", rpm0: 4000, load0: 1.94, rpm1: 4000, load1: 2.10, wantRPM: 4000, wantLoad: 2.02, lose: [][2]int{{8, 9}, {8, 10}}},
		{name: "a column and three eighths up", rpm0: 4000, load0: 1.94, rpm1: 4000, load1: 2.16, apart: true, wantRPM: 4000, wantLoad: 2.16, lose: [][2]int{{8, 10}, {8, 11}}, keep: [][2]int{{8, 9}}},
		{name: "two columns down", rpm0: 4000, load0: 2.26, rpm1: 4000, load1: 1.94, apart: true, wantRPM: 4000, wantLoad: 1.94, lose: [][2]int{{8, 9}}, keep: [][2]int{{8, 10}, {8, 11}}},
		// Two readings 20 rpm and 0.02 g/rev apart that are nearest to
		// cells which touch at a corner only.
		{name: "close together around the corner of four cells", rpm0: 3790, load0: 2.01, rpm1: 3810, load1: 2.03, wantRPM: 3800, wantLoad: 2.02, lose: [][2]int{{7, 9}, {7, 10}, {8, 9}, {8, 10}}},
	} {
		const n0 = 40
		l := knockFixtureLog(tc.name, n0+10, map[string]func(i int) float64{
			logdata.RPM: func(i int) float64 {
				if i < n0 {
					return tc.rpm0
				}
				return tc.rpm1
			},
			logdata.Load: func(i int) float64 {
				if i < n0 {
					return tc.load0
				}
				return tc.load1
			},
			logdata.TPS: konst(80),
			logdata.ECT: konst(90),
			logdata.Knock: func(i int) float64 {
				if i < n0 {
					return 0
				}
				return -4.2
			},
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		})
		for i := range l.Time {
			l.Time[i] = float64(i) * 0.25
		}
		p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 {
			t.Fatalf("%s: %d event(s), want one: %+v", tc.name, len(ev), ev)
		}
		e := ev[0]
		if e.Apart != tc.apart || e.InPlace || math.Abs(e.RPM-tc.wantRPM) > 1e-6 || math.Abs(e.Load-tc.wantLoad) > 1e-9 {
			t.Errorf("%s: from %.0f rpm / %.2f g/rev to %.0f rpm / %.2f g/rev the event is placed at %.0f rpm / %.3f g/rev (far apart: %v, already in place: %v); want %.0f rpm / %.2f g/rev (far apart: %v)",
				tc.name, tc.rpm0, tc.load0, tc.rpm1, tc.load1, e.RPM, e.Load, e.Apart, e.InPlace, tc.wantRPM, tc.wantLoad, tc.apart)
		}
		text := findingText(p, "Knock events")
		if says := strings.Contains(text, "more than one row or one column of the spark map away"); says != tc.apart {
			t.Errorf("%s: the finding says the readings lay far apart: %v, want %v: %s", tc.name, says, tc.apart, text)
		}
		base := cal.Table(model.SparkBase)
		lost := lostAt(p)
		for _, rc := range tc.lose {
			if lost[rc] <= 0 {
				t.Errorf("%s: no timing comes out at %.0f rpm / %.2f g/rev; it comes out of %v", tc.name, base.Y[rc[0]], base.X[rc[1]], cellNames(base, lost))
			}
		}
		for _, rc := range tc.keep {
			if lost[rc] > 0 {
				t.Errorf("%s: %.1f° comes out at %.0f rpm / %.2f g/rev", tc.name, lost[rc], base.Y[rc[0]], base.X[rc[1]])
			}
		}
		ec := p.Maps[0].Evidence
		for rc, d := range lost {
			if ec[rc[0]][rc[1]].Seconds == 0 {
				t.Errorf("%s: %.1f° comes out at %.0f rpm / %.2f g/rev, where the log holds not one row", tc.name, d, base.Y[rc[0]], base.X[rc[1]])
			}
		}
	}
}

// An event placed half way takes no timing out of a cell that neither of the
// two readings lay on.
//
// With the engine on the breakpoints, from 3600 rpm and 1.94 g/rev to
// 4000 rpm and 2.10 g/rev, half way is the middle of four cells. Each has a
// quarter of the event there, and a quarter is enough for the full
// correction: all four used to lose 3°, two of which the log holds no row
// of. Now the two cells the engine was read on lose it.
func TestKnockStepAcrossACornerTakesNoTimingOutOfACellWithoutARow(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	for _, tc := range []struct {
		name        string
		rpm0, load0 float64
		rpm1, load1 float64
		retard      float64
		lose, keep  [][2]int
	}{
		{"on the breakpoints", 3600, 1.94, 4000, 2.10, -4.2, [][2]int{{7, 9}, {8, 10}}, [][2]int{{7, 10}, {8, 9}}},
		// A tenth of a column further up the load axis. Half way lies
		// with a fifth on the cell at 4000 rpm and 1.94 g/rev, which
		// neither reading lay on, and four fifths of 5.6° would be
		// enough to act on a single event.
		{"a tenth of a column off the breakpoints", 3600, 1.956, 4000, 2.116, -5.6, [][2]int{{7, 9}, {7, 10}, {8, 10}}, [][2]int{{8, 9}}},
	} {
		const n1 = 40
		l := knockFixtureLog(tc.name, 50, map[string]func(i int) float64{
			logdata.RPM: func(i int) float64 {
				if i < n1 {
					return tc.rpm0
				}
				return tc.rpm1
			},
			logdata.Load: func(i int) float64 {
				if i < n1 {
					return tc.load0
				}
				return tc.load1
			},
			logdata.TPS: konst(80),
			logdata.ECT: konst(90),
			logdata.Knock: func(i int) float64 {
				if i < n1 {
					return 0
				}
				return tc.retard
			},
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		})
		for i := range l.Time {
			l.Time[i] = float64(i) * 0.25
		}
		p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 {
			t.Fatalf("%s: %d event(s), want one: %+v", tc.name, len(ev), ev)
		}
		at := fmt.Sprintf("%s: %.1f° of retard first read at %.0f rpm and %.3f g/rev, the row before at %.0f rpm and %.3f g/rev; the event is placed at %.0f rpm and %.3f g/rev", tc.name, -tc.retard, tc.rpm1, tc.load1, tc.rpm0, tc.load0, ev[0].RPM, ev[0].Load)
		if e := ev[0]; e.Apart || e.InPlace || e.RPM != (tc.rpm0+tc.rpm1)/2 {
			t.Errorf("%s (far apart: %v, already in place: %v); want half way", at, e.Apart, e.InPlace)
		}
		lost := lostAt(p)
		ec := p.Maps[0].Evidence
		for rc, d := range lost {
			if ec[rc[0]][rc[1]].Seconds == 0 {
				t.Errorf("%s: %.1f° comes out at %.0f rpm and %.2f g/rev, where the log holds not one row", at, d, base.Y[rc[0]], base.X[rc[1]])
			}
		}
		for _, rc := range tc.lose {
			if lost[rc] <= 0 {
				t.Errorf("%s: no timing comes out at %.0f rpm and %.2f g/rev, which a reading lay on; it comes out of %v", at, base.Y[rc[0]], base.X[rc[1]], cellNames(base, lost))
			}
		}
		for _, rc := range tc.keep {
			if lost[rc] > 0 {
				t.Errorf("%s: %.1f° comes out at %.0f rpm and %.2f g/rev, which neither reading lay on", at, lost[rc], base.Y[rc[0]], base.X[rc[1]])
			}
		}
	}
}

// quietCell is quiet, warm running on the cell at 4400 rpm and 1.94 g/rev,
// with the readings that rule out knock, a lean mixture and boost above its
// target on every row: the wideband on the commanded mixture, boost on its
// logged target, the barometer and the injector duty.
func quietCell(base *model.Table) map[string]func(i int) float64 {
	return map[string]func(i int) float64{
		logdata.RPM:          konst(base.Y[9]),
		logdata.Load:         konst(base.X[9]),
		logdata.TPS:          konst(70),
		logdata.ECT:          konst(90),
		logdata.Knock:        konst(0),
		logdata.FineKnock:    konst(0),
		logdata.IAM:          konst(1),
		logdata.LambdaTarget: konst(0.8),
		logdata.Lambda:       konst(0.8),
		logdata.MAP:          konst(190),
		logdata.BoostTarget:  konst(190),
		logdata.Baro:         konst(100),
		logdata.InjDuty:      konst(55),
	}
}

// Two logs are ticked. One is complete: a minute of quiet, warm running on a
// cell 2° below the reference. The other is a drive on the same cell in
// which the knock retard reads -4.2° on every row but the first, and engine
// speed (or load) was read on its first row only, so 599 of its 600 rows
// cannot be placed on the spark map.
//
// A log with no engine speed at all rules out restoring and is named: the
// drive in it may have knocked where another log shows quiet running. This
// one held engine speed on one row in six hundred, counted as a log that was
// used, and the cell got timing back without a word about it.
func TestNothingIsRestoredWhileATickedLogCanBePlacedOnAlmostNoRow(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	complete := knockFixtureLog("complete", 600, quietCell(base))
	if p, err := Knock(cal, ref, []*logdata.Log{complete}, restoring()); err != nil {
		t.Fatal(err)
	} else if g := gainedAt(p)[[2]int{9, 9}]; g <= 0 {
		t.Fatalf("the complete log alone should give timing back at %.0f rpm and %.2f g/rev: %v, %v", base.Y[9], base.X[9], cellNames(base, gainedAt(p)), findings(p, Warn))
	}
	firstRowOnly := func(v float64) func(i int) float64 {
		return func(i int) float64 {
			if i == 0 {
				return v
			}
			return math.NaN()
		}
	}
	after := func(v float64) func(i int) float64 {
		return func(i int) float64 {
			if i == 0 {
				return 0
			}
			return v
		}
	}
	for _, tc := range []struct {
		what, key   string
		v           float64
		knock, fine func(i int) float64
		reading     string // what the warning has to name
	}{
		{"engine speed", logdata.RPM, base.Y[9], after(-4.2), konst(0), "-4.2°"},
		{"load", logdata.Load, base.X[9], after(-4.2), konst(0), "-4.2°"},
		// No feedback retard, but the ECU has learned retard for the zone
		// the engine was in.
		{"engine speed", logdata.RPM, base.Y[9], konst(0), after(-1.4), "-1.4°"},
		{"load", logdata.Load, base.X[9], after(-2.1), after(-1.4), "-3.5°"},
	} {
		c := quietCell(base)
		c[tc.key] = firstRowOnly(tc.v)
		c[logdata.Knock], c[logdata.FineKnock] = tc.knock, tc.fine
		other := knockFixtureLog("other drive", 600, c)
		for _, logs := range [][]*logdata.Log{{complete, other}, {other, complete}} {
			p, err := Knock(cal, ref, logs, restoring())
			if err != nil {
				t.Fatalf("%s on the first row only: %v", tc.what, err)
			}
			at := fmt.Sprintf("a quiet log and a drive on the same cell with %s read on its first row only and retard on the 599 rows after it (%s), both ticked", tc.what, tc.reading)
			if n, most := timingGains(p); n > 0 {
				t.Errorf("%s: %d cell(s) gain up to %.1f°. Warnings: %v. Samples left out: %v", at, n, most, findings(p, Warn), p.Samples.Rejected)
			}
			if n, _ := timingCuts(p); n > 0 {
				t.Errorf("%s: timing is taken out of %d cell(s), though no row with retard can be placed", at, n)
			}
			if d := nothingRestored(t, p); !strings.Contains(d, "rows that cannot be placed on the spark maps (other drive;") {
				t.Errorf("%s: the reason for restoring nothing should be the retard on rows that cannot be placed, and name the log: %s", at, d)
			}
			w := findingText(p, "Knock retard on rows that cannot be placed")
			if !strings.Contains(w, "In other drive") || !strings.Contains(w, "down to "+tc.reading) || !strings.Contains(w, "on 599 row(s)") {
				t.Errorf("%s: the warning should name the log, the deepest reading and the number of rows: %q", at, w)
			}
			if w := findingText(p, "Engine speed or load missing on many rows"); !strings.Contains(w, "In other drive 599 row(s) hold no reading of engine speed or of load, against 1 that hold both") {
				t.Errorf("%s: no warning that most rows cannot be placed: %q", at, w)
			}
		}
	}
}

// One row that cannot be placed is enough when it shows retard: the ECU was
// holding timing back, and nothing says on which cells.
func TestRetardOnOneRowThatCannotBePlacedRulesOutRestoring(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	for _, tc := range []struct {
		name     string
		retard   float64
		restored bool
	}{
		{"-2.1° on the row", -2.1, false},
		{"-0.35° on the row", -0.35, false},
		{"no retard on the row", 0, true},
	} {
		c := quietCell(base)
		c[logdata.RPM] = func(i int) float64 {
			if i == 300 {
				return math.NaN()
			}
			return base.Y[9]
		}
		c[logdata.Knock] = func(i int) float64 {
			if i == 300 {
				return tc.retard
			}
			return 0
		}
		p, err := Knock(cal, ref, []*logdata.Log{knockFixtureLog("drive", 600, c)}, restoring())
		if err != nil {
			t.Fatal(err)
		}
		n, most := timingGains(p)
		if (n > 0) != tc.restored {
			t.Errorf("a minute on one cell, one row without engine speed, %s: %d cell(s) gain up to %.1f°; timing restored: want %v. Warnings: %v", tc.name, n, most, tc.restored, findings(p, Warn))
		}
		w := findingText(p, "Knock retard on rows that cannot be placed")
		if (w != "") == tc.restored {
			t.Errorf("%s: the warning about retard on rows that cannot be placed: %q", tc.name, w)
		}
		if !tc.restored {
			if d := nothingRestored(t, p); !strings.Contains(d, "rows that cannot be placed on the spark maps (drive;") {
				t.Errorf("%s: the reason for restoring nothing: %s", tc.name, d)
			}
		}
		if w := findingText(p, "Engine speed or load missing on many rows"); w != "" {
			t.Errorf("%s: one row in six hundred is not many rows: %s", tc.name, w)
		}
	}
}

// Rows without engine speed or load that show no retard: more than one row
// in ten of them rule out restoring, since nothing says where the engine was
// on those rows. Rows on which the engine was not running hold a reading and
// do not count.
func TestEngineSpeedOrLoadMissingOnMoreThanOneRowInTenRulesOutRestoring(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	for _, tc := range []struct {
		name     string
		key      string
		missing  int // rows without the reading, of 600
		stopped  int // rows before the drive with the engine not running
		knockToo bool
		restored bool
	}{
		{"engine speed missing on one row in six", logdata.RPM, 100, 0, false, false},
		{"load missing on one row in six", logdata.Load, 100, 0, false, false},
		{"engine speed missing on 61 rows of 600", logdata.RPM, 61, 0, false, false},
		{"engine speed missing on 60 rows of 600", logdata.RPM, 60, 0, false, true},
		{"engine speed missing on one row in twelve", logdata.RPM, 50, 0, false, true},
		// The knock reading missing on the same rows: they say nothing
		// at all, and there are too many of them.
		{"engine speed and knock retard missing on one row in six", logdata.RPM, 100, 0, true, false},
		// Ten minutes with the ignition on before the engine is started.
		{"engine not running for 6000 rows", logdata.RPM, 0, 6000, false, true},
		{"engine not running for 6000 rows, then engine speed missing on one row in six", logdata.RPM, 100, 6000, false, false},
	} {
		n := tc.stopped + 600
		gone := func(i int) bool {
			j := i - tc.stopped
			// Spread over the drive, not in one block.
			return j >= 0 && tc.missing > 0 && j%6 == 3 && j/6 < tc.missing
		}
		c := quietCell(base)
		for _, key := range []string{logdata.RPM, logdata.Load} {
			key, was := key, c[key]
			c[key] = func(i int) float64 {
				switch {
				case i < tc.stopped && key == logdata.RPM:
					return 0
				case gone(i) && key == tc.key:
					return math.NaN()
				}
				return was(i)
			}
		}
		if tc.knockToo {
			c[logdata.Knock] = func(i int) float64 {
				if gone(i) {
					return math.NaN()
				}
				return 0
			}
		}
		p, err := Knock(cal, ref, []*logdata.Log{knockFixtureLog("drive", n, c)}, restoring())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, most := timingGains(p)
		if (got > 0) != tc.restored {
			t.Errorf("%s: %d cell(s) gain up to %.1f°; timing restored: want %v. Warnings: %v. Samples: %+v", tc.name, got, most, tc.restored, findings(p, Warn), p.Samples)
		}
		w := findingText(p, "Engine speed or load missing on many rows")
		if tc.restored {
			if w != "" {
				t.Errorf("%s: warned about missing rows: %s", tc.name, w)
			}
			continue
		}
		if want := fmt.Sprintf("In drive %d row(s) hold no reading of engine speed or of load, against %d that hold both", tc.missing, 600-tc.missing); !strings.Contains(w, want) {
			t.Errorf("%s: the warning should give the two counts (%q): %q", tc.name, want, w)
		}
		if d := nothingRestored(t, p); !strings.Contains(d, "more than one row in ten of a log holds no engine speed or no load (drive;") {
			t.Errorf("%s: the reason for restoring nothing: %s", tc.name, d)
		}
		if w := findingText(p, "Knock retard on rows that cannot be placed"); w != "" {
			t.Errorf("%s: no row shows retard, yet: %s", tc.name, w)
		}
	}
}

// When no log can be used, the refusal says why. "The column is there but
// empty" is only the reason when it is the reason for every log.
func TestRefusalWhenNoLogCanBeUsedNamesWhatIsMissing(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	usable := func() map[string]func(i int) float64 { return quietCell(base) }
	emptyKnock := func(name string) *logdata.Log {
		c := usable()
		c[logdata.Knock] = konst(math.NaN())
		delete(c, logdata.FineKnock)
		return knockFixtureLog(name, 100, c)
	}
	noKnock := func(name string) *logdata.Log {
		c := usable()
		delete(c, logdata.Knock)
		delete(c, logdata.FineKnock)
		return knockFixtureLog(name, 100, c)
	}
	noSpeed := func(name string) *logdata.Log {
		c := usable()
		delete(c, logdata.RPM)
		return knockFixtureLog(name, 100, c)
	}
	const empty, general = "in %d of them the column is there but empty", "none of the logs has the channels this module needs"
	for _, tc := range []struct {
		name string
		logs []*logdata.Log
		want string
	}{
		{"one log, the column empty", []*logdata.Log{emptyKnock("a")}, fmt.Sprintf(empty, 1)},
		{"two logs, the column empty in both", []*logdata.Log{emptyKnock("a"), emptyKnock("b")}, fmt.Sprintf(empty, 2)},
		{"the column empty in one, not there in the other", []*logdata.Log{emptyKnock("a"), noKnock("b")}, general},
		{"not there in one, empty in the other", []*logdata.Log{noKnock("a"), emptyKnock("b")}, general},
		{"the column empty in one, no engine speed in the other", []*logdata.Log{emptyKnock("a"), noSpeed("b")}, general},
		{"no knock column in any", []*logdata.Log{noKnock("a"), noKnock("b")}, general},
	} {
		_, err := Knock(cal, nil, tc.logs, DefaultKnockOptions())
		if err == nil {
			t.Errorf("%s: analysed", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: the refusal should say %q: %v", tc.name, tc.want, err)
		}
		if tc.want == general && strings.Contains(err.Error(), "there but empty") {
			t.Errorf("%s: the refusal gives the empty column as the reason for every log: %v", tc.name, err)
		}
	}
}
