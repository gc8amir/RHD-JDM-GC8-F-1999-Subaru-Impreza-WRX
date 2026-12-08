package autotune

import (
	"fmt"
	"math"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 23by (review of PR 32): a lean wideband reading between two ECU polls
// was placed, for the rules that hold more timing and more duty
// (against.go), at the poll it was judged against only. Which of the two the
// engine was nearer at its moment is not known, and the cells of the other
// poll got timing back or duty raised.

// bpDrive is a log merged by time from an external controller read 32 times
// a second and the ECU polled on every fourth tick: with the channels of
// ecu(false) before tick sw and those of ecu(true) from there on. Every
// controller reading is lambda 0.80 but those of the ticks in lean, which
// are 0.90. The controller's source is confirmed for the tune, with no
// delay.
func bpDrive(cal *model.Cal, ticks, sw int, lean []int, ecu func(second bool) map[string]float64) *logdata.Log {
	return bpDriveWithHole(cal, ticks, sw, lean, [2]int{}, 0, ecu)
}

// bpDriveWithHole is bpDrive with no ECU poll in the ticks hole[0] to
// hole[1]-1, as where the link to the ECU stalled, and with the
// controller's readings delay ticks behind the engine. The ECU is not
// polled in the last delay ticks, which no reading would cover.
func bpDriveWithHole(cal *model.Cal, ticks, sw int, lean []int, hole [2]int, delay int, ecu func(second bool) map[string]float64) *logdata.Log {
	const hz, every = 32, 4
	l := &logdata.Log{Name: "pull"}
	l.Time = make([]float64, ticks)
	l.Gap = make([]bool, ticks)
	cols := map[string][]float64{logdata.Lambda: make([]float64, ticks)}
	for tick := 0; tick < ticks; tick++ {
		l.Time[tick] = float64(tick) / hz
		cols[logdata.Lambda][tick] = 0.80
	}
	for _, tick := range lean {
		cols[logdata.Lambda][tick] = 0.90
	}
	for tick := 0; tick < ticks; tick++ {
		if tick%every != 0 || (tick >= hole[0] && tick < hole[1]) || tick >= ticks-delay {
			continue
		}
		for k, v := range ecu(tick >= sw) {
			if cols[k] == nil {
				cols[k] = make([]float64, ticks)
				for i := range cols[k] {
					cols[k][i] = math.NaN()
				}
			}
			cols[k][tick] = v
		}
	}
	for _, info := range logdata.Known {
		if d, ok := cols[info.Key]; ok {
			l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: d})
		}
	}
	return knownMixtureSource(cal, l, float64(delay)/hz)
}

// bpCase is where the lean readings lie, and which of the two places they
// hold. A single lean reading has no duration; two in a row last a tick
// (1/32 s) each, and run says so.
type bpCase struct {
	name         string
	lean         []int
	heldA, heldB bool
	run          bool
}

// bpCases puts a lean reading on the last poll before the switch at tick
// sw, between that poll and the first poll after it, or on that poll, and
// two lean readings between the two polls.
func bpCases(sw int) []bpCase {
	return []bpCase{
		{"no lean reading", nil, false, false, false},
		{"on the last poll of the first place", []int{sw - 4}, true, false, false},
		{"a tick after that poll", []int{sw - 3}, true, true, false},
		{"a tick before the first poll of the second place", []int{sw - 1}, true, true, false},
		{"on that poll", []int{sw}, false, true, false},
		{"two ticks in a row between the two polls", []int{sw - 3, sw - 2}, true, true, true},
	}
}

// at is the time of the first lean reading of a case, which the reason of a
// held change quotes (the readings are equally lean).
func (c bpCase) at() float64 { return float64(c.lean[0]) / 32 }

const bpLean = "the mixture read up to 12 % leaner than commanded"

// A minute on boost at 4000 rpm and full throttle, then a minute at 4800
// rpm, each steady on its target with the ECU adding 5 % duty: both engine
// speeds are asked to gain duty. The reading holds the duty of the engine
// speed of each poll it can belong to.
func TestALeanReadingBetweenTwoPollsHoldsDutyAtTheEngineSpeedOfEach(t *testing.T) {
	_, plain := synth(t)
	wg := plain.Table(model.WGBase)
	const rowA, rowB, ticks, sw = 4, 5, 32 * 125, 1920
	col := len(wg.X) - 1
	ecu := func(second bool) map[string]float64 {
		rpm := wg.Y[rowA]
		if second {
			rpm = wg.Y[rowB]
		}
		return map[string]float64{
			logdata.RPM: rpm, logdata.TPS: 100, logdata.MAP: 215, logdata.BoostTarget: 215,
			logdata.WGDuty: plain.WGBaseDuty(rpm, 100) + 5, logdata.WGIntegral: 5, logdata.Baro: 100,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.Load: 2,
			logdata.LambdaTarget: 0.8, logdata.InjDuty: 55,
		}
	}
	for _, tc := range bpCases(sw) {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Boost(plain, []*logdata.Log{bpDrive(plain, ticks, sw, tc.lean, ecu)}, DefaultBoostOptions())
			if err != nil {
				t.Fatal(err)
			}
			raised := map[int]float64{}
			for _, mc := range p.Maps {
				if mc.MapID != model.WGBase {
					continue
				}
				for _, c := range mc.Cells {
					if c.Col == col && c.New > c.Old {
						raised[c.Row] = c.New - c.Old
					}
				}
			}
			for _, x := range []struct {
				row  int
				held bool
			}{{rowA, tc.heldA}, {rowB, tc.heldB}} {
				h := heldAt(p, model.WGBase, x.row, col)
				w := whyOf(h, bpLean)
				switch {
				case x.held && (raised[x.row] > 0 || w == nil):
					t.Errorf("%.0f rpm: duty %+.2f, held for %q; want it held for the lean reading", wg.Y[x.row], raised[x.row], whats(h))
				case x.held && (w.Log != "pull" || math.Abs(w.At-tc.at()) > 1e-9):
					t.Errorf("%.0f rpm: the reason quotes log %q at %v s, want the reading at %v s", wg.Y[x.row], w.Log, w.At, tc.at())
				case x.held && tc.run && math.Abs(w.Secs-2.0/32) > 1e-9:
					// Each reading holds the duty of both engine speeds
					// with all of its time.
					t.Errorf("%.0f rpm: the lean readings showed %v s on the cell, want %v s", wg.Y[x.row], w.Secs, 2.0/32)
				case !x.held && (!(raised[x.row] > 0) || h != nil):
					t.Errorf("%.0f rpm: duty %+.2f, held for %q; want it raised", wg.Y[x.row], raised[x.row], whats(h))
				}
			}
		})
	}
}

// A minute of quiet running on the cell at 4400 rpm and 1.94 g/rev, then a
// minute on the cell at 2800 rpm and 2.42 g/rev, 2° below the reference:
// both cells are asked to get timing back. The reading holds the cells of
// each poll it can belong to.
func TestALeanReadingBetweenTwoPollsHoldsTimingOnTheCellsOfEach(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ticks, sw = 32 * 125, 1920
	a, b := [2]int{9, 9}, [2]int{5, 12}
	ecu := func(second bool) map[string]float64 {
		at := a
		if second {
			at = b
		}
		return map[string]float64{
			logdata.RPM: base.Y[at[0]], logdata.Load: base.X[at[1]], logdata.TPS: 70, logdata.ECT: 90,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.LambdaTarget: 0.8,
			logdata.MAP: 190, logdata.BoostTarget: 190, logdata.Baro: 100, logdata.InjDuty: 55,
		}
	}
	for _, tc := range bpCases(sw) {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Knock(cal, ref, []*logdata.Log{bpDrive(cal, ticks, sw, tc.lean, ecu)}, restoring())
			if err != nil {
				t.Fatal(err)
			}
			gained := map[[2]int]bool{}
			for _, mc := range p.Maps {
				if mc.MapID != model.SparkBase {
					continue
				}
				for _, c := range mc.Cells {
					if c.New > c.Old {
						gained[[2]int{c.Row, c.Col}] = true
					}
				}
			}
			for _, x := range []struct {
				cell [2]int
				held bool
			}{{a, tc.heldA}, {b, tc.heldB}} {
				h := heldAt(p, model.SparkBase, x.cell[0], x.cell[1])
				w := whyOf(h, bpLean)
				switch {
				case x.held && (gained[x.cell] || w == nil):
					t.Errorf("cell %v: timing given back %v, held for %q; want it held for the lean reading", x.cell, gained[x.cell], whats(h))
				case x.held && (w.Log != "pull" || math.Abs(w.At-tc.at()) > 1e-9):
					t.Errorf("cell %v: the reason quotes log %q at %v s, want the reading at %v s", x.cell, w.Log, w.At, tc.at())
				case x.held && tc.run && math.Abs(w.Secs-1.0/32) > 1e-9:
					// On the spark maps the time of each reading is split
					// equally between the two cells.
					t.Errorf("cell %v: the lean readings showed %v s on the cell, want %v s", x.cell, w.Secs, 1.0/32)
				case !x.held && (!gained[x.cell] || h != nil):
					t.Errorf("cell %v: timing given back %v, held for %q; want it given back", x.cell, gained[x.cell], whats(h))
				}
			}
		})
	}
}

// Line 23cb (review of line 23bx): a lean reading that the fuelling check
// counts but cannot judge against one poll held the fuel cells of its polls
// and nothing else: the ignition analysis gave timing back, and the boost
// analysis raised duty, at the place of each poll. Like a lean reading
// between two polls (line 23by), it now holds them at the place of each
// poll it can belong to. How lean it was and for how long are not known:
// the reason gives neither.

const ucLean = "the mixture read more than 4 % leaner than the command of a poll nearest it, and cannot be judged against one poll"

// ucCase is a reading of 0.90 at the switch from the first place to the
// second at tick sw, judged against no poll where the ECU stalls (no poll
// in the ticks hole[0] to hole[1]-1) or next to a pause (gapAt: a pause
// before that tick), or at a change of operating state where the polls of
// the second place command targetB, with the controller's readings delay
// ticks behind the engine. Each case without a lean reading is the control
// of the case after it.
type ucCase struct {
	name    string
	lean    []int
	hole    [2]int
	gapAt   int
	targetB float64
	delay   int
}

func ucCases(sw int) []ucCase {
	stall := [2]int{sw - 36, sw + 40}
	return []ucCase{
		{"no lean reading, the ECU stalling for 2.4 s at the switch", nil, stall, 0, 0.8, 0},
		{"1.25 s from both polls around it, the ECU stalling at the switch", []int{sw}, stall, 0, 0.8, 0},
		{"no lean reading, the ECU stalling, the wideband 0.25 s behind", nil, stall, 0, 0.8, 8},
		{"1.25 s from both polls once the wideband's delay of 0.25 s is taken off, the ECU stalling", []int{sw + 8}, stall, 0, 0.8, 8},
		{"no lean reading, a pause at the switch", nil, [2]int{}, sw - 2, 0.8, 0},
		{"after the last poll before a pause at the switch", []int{sw - 3}, [2]int{}, sw - 2, 0.8, 0},
		{"before the first poll after a pause at the switch", []int{sw - 1}, [2]int{}, sw - 1, 0.8, 0},
		{"no lean reading, the second place commanding 0.88", nil, [2]int{}, 0, 0.88, 0},
		{"between the polls, lean against the first place's 0.80 only, the second commanding 0.88", []int{sw - 2}, [2]int{}, 0, 0.88, 0},
	}
}

func (c ucCase) drive(cal *model.Cal, ticks, sw int, ecu func(second bool, target float64) map[string]float64) *logdata.Log {
	l := bpDriveWithHole(cal, ticks, sw, c.lean, c.hole, c.delay, func(second bool) map[string]float64 {
		target := 0.8
		if second {
			target = c.targetB
		}
		return ecu(second, target)
	})
	if c.gapAt > 0 {
		l.Gap[c.gapAt] = true
	}
	return l
}

// check reports what is wrong with the hold of one place: with a lean
// reading, it must be held for it, quoted at the reading's time on the
// engine's clock (the wideband's delay taken off) without a duration;
// without one, it must change.
func (c ucCase) check(changed bool, h *HeldChange) string {
	w := whyOf(h, ucLean)
	at := float64(c.lean0()-c.delay) / 32
	switch {
	case c.lean == nil && (!changed || h != nil):
		return fmt.Sprintf("changed %v, held for %q; want it changed", changed, whats(h))
	case c.lean != nil && (changed || w == nil):
		return fmt.Sprintf("changed %v, held for %q; want it held for the lean reading", changed, whats(h))
	case c.lean != nil && (w.Log != "pull" || math.Abs(w.At-at) > 1e-9 || w.Secs != 0):
		return fmt.Sprintf("the reason quotes log %q at %v s for %v s; want the reading at %v s, without a duration", w.Log, w.At, w.Secs, at)
	}
	return ""
}

// lean0 is the tick of the first lean reading, or 0 without one.
func (c ucCase) lean0() int {
	if c.lean == nil {
		return 0
	}
	return c.lean[0]
}

// The quiet running of TestALeanReadingBetweenTwoPollsHoldsTimingOnTheCellsOfEach:
// the reading holds the cells of each poll it can belong to.
func TestALeanReadingThatCannotBeJudgedAgainstOnePollHoldsTimingOnTheCellsOfEach(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const ticks, sw = 32 * 125, 1920
	a, b := [2]int{9, 9}, [2]int{5, 12}
	ecu := func(second bool, target float64) map[string]float64 {
		at := a
		if second {
			at = b
		}
		return map[string]float64{
			logdata.RPM: base.Y[at[0]], logdata.Load: base.X[at[1]], logdata.TPS: 70, logdata.ECT: 90,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.LambdaTarget: target,
			logdata.MAP: 190, logdata.BoostTarget: 190, logdata.Baro: 100, logdata.InjDuty: 55,
		}
	}
	for _, tc := range ucCases(sw) {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Knock(cal, ref, []*logdata.Log{tc.drive(cal, ticks, sw, ecu)}, restoring())
			if err != nil {
				t.Fatal(err)
			}
			gained := map[[2]int]bool{}
			for _, mc := range p.Maps {
				if mc.MapID != model.SparkBase {
					continue
				}
				for _, c := range mc.Cells {
					if c.New > c.Old {
						gained[[2]int{c.Row, c.Col}] = true
					}
				}
			}
			for _, cell := range [][2]int{a, b} {
				if msg := tc.check(gained[cell], heldAt(p, model.SparkBase, cell[0], cell[1])); msg != "" {
					t.Errorf("cell %v: timing %s", cell, msg)
				}
			}
		})
	}
}

// The boost of TestALeanReadingBetweenTwoPollsHoldsDutyAtTheEngineSpeedOfEach:
// the reading holds the duty of the engine speed of each poll it can belong
// to.
func TestALeanReadingThatCannotBeJudgedAgainstOnePollHoldsDutyAtTheEngineSpeedOfEach(t *testing.T) {
	_, plain := synth(t)
	wg := plain.Table(model.WGBase)
	const rowA, rowB, ticks, sw = 4, 5, 32 * 125, 1920
	col := len(wg.X) - 1
	ecu := func(second bool, target float64) map[string]float64 {
		rpm := wg.Y[rowA]
		if second {
			rpm = wg.Y[rowB]
		}
		return map[string]float64{
			logdata.RPM: rpm, logdata.TPS: 100, logdata.MAP: 215, logdata.BoostTarget: 215,
			logdata.WGDuty: plain.WGBaseDuty(rpm, 100) + 5, logdata.WGIntegral: 5, logdata.Baro: 100,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.Load: 2,
			logdata.LambdaTarget: target, logdata.InjDuty: 55,
		}
	}
	for _, tc := range ucCases(sw) {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Boost(plain, []*logdata.Log{tc.drive(plain, ticks, sw, ecu)}, DefaultBoostOptions())
			if err != nil {
				t.Fatal(err)
			}
			raised := map[int]bool{}
			for _, mc := range p.Maps {
				if mc.MapID != model.WGBase {
					continue
				}
				for _, c := range mc.Cells {
					if c.Col == col && c.New > c.Old {
						raised[c.Row] = true
					}
				}
			}
			for _, row := range []int{rowA, rowB} {
				if msg := tc.check(raised[row], heldAt(p, model.WGBase, row, col)); msg != "" {
					t.Errorf("%.0f rpm: duty %s", wg.Y[row], msg)
				}
			}
		})
	}
}

// Of two lean readings that hold one place, the held change quotes the one
// with a figure: a reading on the last poll of the first place, 12.5 % lean
// against it, and one two ticks later that is lean against that place's
// 0.80 only, the second place commanding 0.88. The first place is held for
// both and quotes the first; the second place is held for the second only.
func TestOfTwoLeanReadingsOnOnePlaceTheOneWithAFigureIsQuoted(t *testing.T) {
	_, plain := synth(t)
	wg := plain.Table(model.WGBase)
	const rowA, rowB, ticks, sw = 4, 5, 32 * 125, 1920
	col := len(wg.X) - 1
	ecu := func(second bool, target float64) map[string]float64 {
		rpm := wg.Y[rowA]
		if second {
			rpm = wg.Y[rowB]
		}
		return map[string]float64{
			logdata.RPM: rpm, logdata.TPS: 100, logdata.MAP: 215, logdata.BoostTarget: 215,
			logdata.WGDuty: plain.WGBaseDuty(rpm, 100) + 5, logdata.WGIntegral: 5, logdata.Baro: 100,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.Load: 2,
			logdata.LambdaTarget: target, logdata.InjDuty: 55,
		}
	}
	c := ucCase{lean: []int{sw - 4, sw - 2}, targetB: 0.88}
	p, err := Boost(plain, []*logdata.Log{c.drive(plain, ticks, sw, ecu)}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	a := heldAt(p, model.WGBase, rowA, col)
	if w := whyOf(a, bpLean); w == nil || math.Abs(w.At-float64(sw-4)/32) > 1e-9 || whyOf(a, ucLean) != nil {
		t.Errorf("%.0f rpm: held for %q; want the reading with a figure quoted, at %v s", wg.Y[rowA], whats(a), float64(sw-4)/32)
	}
	b := heldAt(p, model.WGBase, rowB, col)
	if w := whyOf(b, ucLean); w == nil || math.Abs(w.At-float64(sw-2)/32) > 1e-9 {
		t.Errorf("%.0f rpm: held for %q; want the reading without a figure quoted, at %v s", wg.Y[rowB], whats(b), float64(sw-2)/32)
	}
}
