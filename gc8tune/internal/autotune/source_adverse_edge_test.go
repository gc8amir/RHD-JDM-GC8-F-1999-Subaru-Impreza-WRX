package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The finding and the hold reason that a controller reading judged against
// neither of two ECU polls in different states leads to, and the lean
// finding of the fuelling check.
const (
	adverseEdgeChangeOfState = "Wideband reading at a change of operating state"
	adverseEdgeSpansStates   = "controller reading spans different ECU operating states"
	adverseEdgeLeanUnderLoad = "Leaner than commanded under load"
)

// adverseEdgePoll is what one ECU poll logs; a NaN field is left empty.
type adverseEdgePoll struct {
	rpm, load, tps, volts, target, stft, o2 float64
}

// adverseEdgeDrive writes a merged log: a controller reading every 1/hz s,
// an ECU poll on every `every`-th of them. reading(shown) is the reading
// that, lag seconds late, shows the mixture of controller tick shown; the
// log is read with the wideband's delay set to lag. The other readings the
// hold rules need (knock, pressures, boost target, injector duty) are those
// of nominalMixtureProtection, whose manifold pressure shows boost only on
// polls with a logged command richer than 0.995: "boost" in the tests below
// names the load and throttle of boost at part throttle, by which, with the
// logged command, the fuelling check tells power mode.
type adverseEdgeDrive struct {
	hz, every int
	secs, lag float64
	poll      func(poll int) adverseEdgePoll
	reading   func(shown int) float64
}

func adverseEdgeField(v float64, format string) string {
	if math.IsNaN(v) {
		return ""
	}
	return fmt.Sprintf(format, v)
}

func (d adverseEdgeDrive) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	var csv strings.Builder
	fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)")
	lagTicks := int(math.Round(d.lag * float64(d.hz)))
	for tick := 0; tick < int(d.secs*float64(d.hz)); tick++ {
		engine := strings.Repeat(",", 8)
		if tick%d.every == 0 {
			p := d.poll(tick / d.every)
			engine = strings.Join([]string{
				adverseEdgeField(p.rpm, "%.0f"), adverseEdgeField(p.load, "%.5f"), adverseEdgeField(p.tps, "%.1f"), "90",
				adverseEdgeField(p.volts, "%.5f"), adverseEdgeField(p.target, "%.3f"), "0", adverseEdgeField(p.stft, "%.2f"), adverseEdgeField(p.o2, "%.2f"),
			}, ",")
		}
		fmt.Fprintf(&csv, "%.5f,%s,%s\n", float64(tick)/float64(d.hz), engine, adverseEdgeField(d.reading(tick-lagTicks), "%.3f"))
	}
	l, err := logdata.ParseCSV("adverse-edge.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), d.lag)
}

// adverseEdgeFuel runs the fuelling check, allowed to take fuel out.
func adverseEdgeFuel(t *testing.T, cal *model.Cal, l *logdata.Log) *Proposal {
	t.Helper()
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	p, err := Fuel(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// adverseEdgeHeld lists the cells of a proposal's first map held for reason.
func adverseEdgeHeld(p *Proposal, reason string) [][2]int {
	var out [][2]int
	for r, row := range p.Maps[0].Evidence {
		for c, ev := range row {
			if ev.Hold == reason {
				out = append(out, [2]int{r, c})
			}
		}
	}
	return out
}

// adverseEdgeCruise is a poll of closed-loop cruising at 2800 rpm.
func adverseEdgeCruise(cal *model.Cal, poll int, target float64) adverseEdgePoll {
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	return adverseEdgePoll{rpm: fb.Y[5], load: .8, tps: 15, volts: scale.X[20], target: target, stft: .5 * math.Sin(float64(poll)), o2: .45}
}

// adverseEdgePull is a poll of a full-throttle pull in power mode on fuel
// cell [8 11] and MAF point 40, 0.80 commanded.
func adverseEdgePull(cal *model.Cal) adverseEdgePoll {
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	return adverseEdgePoll{rpm: fb.Y[8], load: fb.X[11], tps: 100, volts: scale.X[40], target: .80, stft: 0, o2: .88}
}

// adverseEdgeLift drives a pull in power mode from 5 to 10 s at 4 polls a
// second (the controller at 32 Hz, 0.25 s late) that reads 0.76 against
// 0.80, 5 % rich. From the next poll, 10.25 s, to 14 s the driver holds
// 40 % throttle and the engine stays on boost at 4000 rpm and 1.62 g/rev,
// with command logged on those polls (NaN leaves the field empty); then it
// cruises in closed loop. lean gives the readings that differ, by the
// controller tick they show.
func adverseEdgeLift(cal *model.Cal, command float64, lean map[int]float64) adverseEdgeDrive {
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	return adverseEdgeDrive{hz: 32, every: 8, secs: 20, lag: .25,
		poll: func(poll int) adverseEdgePoll {
			switch ts := float64(poll) / 4; {
			case ts >= 5 && ts <= 10:
				return adverseEdgePull(cal)
			case ts > 10 && ts <= 14:
				return adverseEdgePoll{rpm: fb.Y[8], load: fb.X[8], tps: 40, volts: scale.X[34], target: command, stft: .5 * math.Sin(float64(poll)), o2: .45}
			}
			return adverseEdgeCruise(cal, poll, 1)
		},
		reading: func(shown int) float64 {
			if lam, ok := lean[shown]; ok {
				return lam
			}
			if ts := float64(shown) / 32; ts >= 5 && ts < 10.25 {
				return .76
			}
			return 1
		},
	}
}

// A pull in power mode, 0.80 commanded, ends with its poll at 10 s; from
// the next poll, 10.25 s, the driver holds 40 % throttle and the engine
// stays on boost at 4000 rpm and 1.62 g/rev until 14 s, and the log holds
// no command for those polls, so it cannot show whether the ECU was still
// in power mode (boost at part throttle without the commanded mixture). A
// controller reading of lambda 1.10 between the last poll of the pull and
// the first of the boost (it shows 10.125 s and was read at 10.375 s) is
// judged against neither poll. Against the boost poll it is more than 4 %
// leaner than the leanest command the ECU can have had there, and that
// poll lies outside the last 0.3 s of the power mode the log shows, in the
// middle of the stretch at 1.2 g/rev or more, with the next poll that
// shows the ECU out of power mode 4 s later. So the report counts it under
// "Wideband reading at a change of operating state", and no fuel is taken
// out of the cells of either poll: the pull's cell [8 11] keeps its fuel
// though the pull read 5 % rich. With 1.00 logged on the boost polls
// (closed loop) the same reading is lean only against a closed-loop poll
// and against the last poll of power mode, in its last 0.3 s: it is left
// out, and [8 11] loses fuel. User guide, "Fuelling check": "Where it is
// more than 4 % leaner than the command of a poll at 400 rpm or more that
// is in power mode, or does not show whether it is, outside the first and
// last 0.3 s of power mode, the report counts it [...] and no fuel is taken
// out of the cells of either poll; where it is lean only against polls in
// those 0.3 s, it is left out".
func TestALeanReadingNextToAPollThatCannotShowPowerModeIsCountedAndKeepsFuel(t *testing.T) {
	_, cal := synth(t)
	lean := map[int]float64{324: 1.10}
	t.Run("no command logged on boost", func(t *testing.T) {
		p := adverseEdgeFuel(t, cal, adverseEdgeLift(cal, math.NaN(), lean).log(t, cal))
		got := findingText(p, adverseEdgeChangeOfState)
		for _, want := range []string{"1 controller reading(s) could be lean", "The largest was lambda 1.10", "at controller time 10.375 s"} {
			if !strings.Contains(got, want) {
				t.Fatalf("the reading next to a poll that cannot show power mode is not counted (%q missing): %q; findings %v", want, got, findings(p, Warn))
			}
		}
		if c := changed(p, 8, 11); c != 0 {
			t.Fatalf("fuel taken out of the pull's cell next to a reading judged against neither poll: %+.2f %%", c)
		}
		if ev := p.Maps[0].Evidence[8][11]; ev.Hold != adverseEdgeSpansStates {
			t.Fatalf("[8 11] is not held for the reading at the change of state: %q", ev.Hold)
		}
	})
	t.Run("closed loop logged on boost", func(t *testing.T) {
		p := adverseEdgeFuel(t, cal, adverseEdgeLift(cal, 1, lean).log(t, cal))
		if got := findingText(p, adverseEdgeChangeOfState); got != "" {
			t.Fatalf("a reading lean only against a closed-loop poll and the last poll of power mode is counted: %q", got)
		}
		if c := changed(p, 8, 11); !(c < 0) {
			t.Fatalf("the pull read 5 %% rich, but [8 11] keeps its fuel: %+.2f %% (%q)", c, p.Maps[0].Evidence[8][11].Hold)
		}
	})
}

// Two readings lie between the last poll of the pull and the first poll of
// the boost without a logged command: lambda 1.08 read at 10.3125 s and
// lambda 1.20 read at 10.40625 s. Both are counted under "Wideband reading
// at a change of operating state", and the finding quotes the larger, with
// its controller time, not the first. User guide, "Fuelling check": "For a
// lean finding, read the quoted peak, its controller time and the number
// of distinct readings"; the finding itself says "The largest was".
func TestTheChangeOfStateFindingQuotesItsLeanestReading(t *testing.T) {
	_, cal := synth(t)
	p := adverseEdgeFuel(t, cal, adverseEdgeLift(cal, math.NaN(), map[int]float64{322: 1.08, 325: 1.20}).log(t, cal))
	got := findingText(p, adverseEdgeChangeOfState)
	for _, want := range []string{"2 controller reading(s) could be lean", "The largest was lambda 1.20", "at controller time 10.40625 s"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the finding does not quote the leanest of its readings (%q missing): %q", want, got)
		}
	}
}

// A pull with the wideband 0.25 s late: the reading that shows the last
// moment of closed loop before power mode, 4.94 s, reads lambda 1.06, 6 %
// leaner than the 1.00 of the closed-loop poll before it (4.875 s) and
// leaner still than the 0.80 of the first power-mode poll (5.0 s). It is
// judged against neither poll; the closed-loop poll is not one in power
// mode or one that does not show whether it is, and the power-mode poll
// is in the first 0.3 s of power mode, so the reading is left out: no
// "Wideband reading at a change of operating state", no cell held for it,
// and the pull, 5 % rich, loses fuel from [8 11]. User guide, "Fuelling
// check": only a reading more than 4 % leaner than the command of a poll at
// 400 rpm or more "that is in power mode, or does not show whether it is,
// outside the first and last 0.3 s of power mode" is counted; "at the
// start of power mode a lagging wideband can still show the closed-loop
// mixture".
func TestALeanTipInMomentBeforeTheFirstPowerModePollIsLeftOut(t *testing.T) {
	_, cal := synth(t)
	pull := commandPull{hz: 32, every: 4, lag: .25, secs: 20, start: 5, end: 15, command: func(int) float64 { return .80 },
		mixture: func(tick int, command float64) float64 {
			switch {
			case tick == 158:
				return 1.06
			case command >= 1:
				return 1
			}
			return .76
		}}
	p := adverseEdgeFuel(t, cal, pull.log(t, cal))
	if got := findingText(p, adverseEdgeChangeOfState); got != "" {
		t.Fatalf("a reading lean against a closed-loop poll and the first power-mode poll is counted: %q", got)
	}
	if held := adverseEdgeHeld(p, adverseEdgeSpansStates); len(held) > 0 {
		t.Fatalf("cells held for a reading that is left out: %v", held)
	}
	if c := changed(p, 8, 11); !(c < 0) {
		t.Fatalf("the pull read 5 %% rich, but [8 11] keeps its fuel: %+.2f %% (%q)", c, p.Maps[0].Evidence[8][11].Hold)
	}
}

// The engine is cranked with the throttle wide open for 5 s, then idles in
// closed loop at 1000 rpm; no command is logged. The wideband reads air,
// lambda 1.55, up to the moment the engine catches, so the readings
// between the last cranking poll and the first idle poll are lean against
// the leanest command the ECU can have had at the cranking poll, which does
// not show whether it is in power mode. At 200 rpm that poll is one of an
// engine that was not running: the readings are not counted, and no cell
// is held for them. Cranking at 450 rpm instead, the same readings are
// counted. User guide, "Fuelling check": counted is a reading more than
// 4 % leaner than the command "of a poll at 400 rpm or more"; "The readings
// on a row" looks only at rows on which the engine ran (400 rpm or more).
func TestAReadingNextToACrankingPollIsNotCountedAsAChangeOfState(t *testing.T) {
	_, cal := synth(t)
	scale := cal.Table(model.MAFScale)
	start := func(crank float64) *Proposal {
		d := adverseEdgeDrive{hz: 32, every: 8, secs: 20, lag: .25,
			poll: func(poll int) adverseEdgePoll {
				if poll < 20 {
					return adverseEdgePoll{rpm: crank, load: .1, tps: 100, volts: scale.X[4], target: math.NaN(), stft: math.NaN(), o2: .05}
				}
				return adverseEdgePoll{rpm: 1000, load: .4, tps: 5, volts: scale.X[14], target: math.NaN(), stft: .5 * math.Sin(float64(poll)), o2: .45}
			},
			reading: func(shown int) float64 {
				if shown < 158 {
					return 1.55
				}
				return 1
			},
		}
		return adverseEdgeFuel(t, cal, d.log(t, cal))
	}
	t.Run("cranking at 200 rpm", func(t *testing.T) {
		p := start(200)
		if got := findingText(p, adverseEdgeChangeOfState); got != "" {
			t.Fatalf("readings next to a poll of an engine that was not running are counted: %q", got)
		}
		if held := adverseEdgeHeld(p, adverseEdgeSpansStates); len(held) > 0 {
			t.Fatalf("cells held for readings next to a poll of an engine that was not running: %v", held)
		}
	})
	t.Run("running at 450 rpm", func(t *testing.T) {
		p := start(450)
		if got := findingText(p, adverseEdgeChangeOfState); !strings.Contains(got, "The largest was lambda 1.55") {
			t.Fatalf("readings next to a poll at 450 rpm that cannot show power mode are not counted: %q", got)
		}
	})
}

// Boost at part throttle without the commanded mixture in the log, from 5
// to 10 s at 3200 rpm and 1.5 g/rev, so the log cannot show whether the ECU
// was in power mode, and the result says so; then the throttle shuts and
// the wideband reads the fuel cut, lambda 1.45, from the moment between the
// last boost poll (9.75 s) and the first overrun poll (10.0 s), which shows
// the ECU out of power mode. Had the ECU been in power mode at the last
// boost poll, that power mode ended within the 0.25 s to the overrun poll,
// so the boost poll lies in its last 0.3 s; had it not, the boost poll is
// not one in power mode. Either way the reading is lean only against polls
// that do not count, and it is left out: no "Wideband reading at a change
// of operating state", and no cell held for it. The documents do not say
// how the first and last 0.3 s of power mode are told at a poll that does
// not show power mode; the program tells them by the stretch at 1.2 g/rev
// or more, which ends here with the last boost poll. Leaving the reading
// out takes no fuel out all the same: the readings on the boost polls
// cannot be judged without the commanded mixture, and the other polls are
// not in power mode. User guide, "Fuelling check": a reading lean only
// against polls in the first and last 0.3 s of power mode is left out;
// without the commanded mixture "the result says so", and a cell keeps its
// fuel "where a reading could not be judged"; "MAF sensor calibration": the
// moment left out without a word is one in the first or last 0.3 s of power
// mode, where the wideband shows "the fuel cut after the throttle shuts";
// the same section names boost at part throttle without the commanded
// mixture as the usual case of a log that does not show whether the ECU was
// in power mode.
func TestTheFuelCutAfterBoostWithoutALoggedCommandIsLeftOut(t *testing.T) {
	_, cal := synth(t)
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	d := adverseEdgeDrive{hz: 32, every: 8, secs: 20, lag: .25,
		poll: func(poll int) adverseEdgePoll {
			switch ts := float64(poll) / 4; {
			case ts >= 5 && ts < 10:
				return adverseEdgePoll{rpm: fb.Y[6], load: 1.5, tps: 40, volts: scale.X[34], target: math.NaN(), stft: math.NaN(), o2: .85}
			case ts >= 10:
				return adverseEdgePoll{rpm: fb.Y[5], load: .3, tps: 0, volts: scale.X[12], target: math.NaN(), stft: math.NaN(), o2: .05}
			}
			return adverseEdgeCruise(cal, poll, math.NaN())
		},
		reading: func(shown int) float64 {
			switch {
			case shown >= 317 && shown < 384:
				return 1.45
			case shown >= 160 && shown < 317:
				return .95
			}
			return 1
		},
	}
	p := adverseEdgeFuel(t, cal, d.log(t, cal))
	if findingText(p, "Wideband reading where power mode cannot be told") == "" {
		t.Fatalf("scenario: the result should say that the boost polls do not show whether the ECU was in power mode; findings %v", findings(p, Warn))
	}
	if got := findingText(p, adverseEdgeChangeOfState); got != "" {
		t.Fatalf("the fuel cut after boost is counted as a reading at a change of operating state: %q", got)
	}
	if held := adverseEdgeHeld(p, adverseEdgeSpansStates); len(held) > 0 {
		t.Fatalf("cells held for the fuel cut after boost: %v", held)
	}
	for _, c := range p.Maps[0].Cells {
		if c.New < c.Old {
			t.Fatalf("fuel taken out of [%d %d] in a drive whose boost polls hold no logged command: %.2f -> %.2f", c.Row, c.Col, c.Old, c.New)
		}
	}
}

// A pull from 5 to 15 s reads lambda 0.84 against 0.80 commanded, 5 % lean,
// for 9 s; later the engine runs in closed loop at 2800 rpm and 1.25 g/rev,
// with 1.00 logged, and the wideband reads 1.10 there for 8 s. The lean
// finding of the fuelling check is about power mode: it gives the 9 s and
// the 288 readings of the pull, and quotes 0.84 against 0.80, not the
// closed-loop readings. User guide, "Fuelling check": "The reading it quotes
// as the leanest is one from inside power mode", and lean readings count
// by the rules of the MAF calibration, where a lean stretch ends "at a
// sample that shows otherwise (closed loop, or a reading that is not
// lean)"; safety-and-limits, "What the analyses assume": "A lean wideband
// counts on any power-mode sample".
func TestClosedLoopUnderLoadIsNotPartOfTheLeanFinding(t *testing.T) {
	_, cal := synth(t)
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	d := adverseEdgeDrive{hz: 32, every: 8, secs: 40, lag: .25,
		poll: func(poll int) adverseEdgePoll {
			switch ts := float64(poll) / 4; {
			case ts >= 5 && ts < 15:
				return adverseEdgePull(cal)
			case ts >= 22 && ts < 32:
				return adverseEdgePoll{rpm: fb.Y[5], load: 1.25, tps: 30, volts: scale.X[30], target: 1, stft: .5 * math.Sin(float64(poll)), o2: .45}
			}
			return adverseEdgeCruise(cal, poll, 1)
		},
		reading: func(shown int) float64 {
			switch ts := float64(shown) / 32; {
			case ts >= 5.5 && ts < 14.5:
				return .84
			case ts >= 23 && ts < 31:
				return 1.10
			case ts >= 5 && ts < 15:
				return .76
			}
			return 1
		},
	}
	p := adverseEdgeFuel(t, cal, d.log(t, cal))
	got := findingText(p, adverseEdgeLeanUnderLoad)
	for _, want := range []string{"For 9.0 s under load", "The controller supplied 288 distinct reading(s)", "The leanest was lambda 0.84 against 0.80 commanded"} {
		if !strings.Contains(got, want) {
			t.Fatalf("the lean finding is not that of the pull alone (%q missing): %q", want, got)
		}
	}
}

// A slow controller, two readings a second, with the ECU read once a
// second. A pull in power mode from 5 to 12 s reads 0.76 against 0.80; the
// reading on its last poll, 12 s, reads 0.86, 7.5 % lean, with the readings
// before and after it each half a second away. On the last poll of power
// mode that is a lean moment in its last 0.3 s: it is left out, as alone it
// is no run of lean readings that lasts half a second (the reading before
// it is rich, and the one after it, at the change to closed loop, is judged
// against neither poll). The same reading at 9 s, inside power
// mode, as the throttle eases from 100 % to 60 % (still in power mode), is
// a serious finding: so slow a controller cannot show that the lean moment
// was short. User guide, "Fuelling check": a sample "in the first or last
// 0.3 s of power mode, counts where the lean readings last half a second or
// more at a stretch", and the slow-controller rule holds for a reading
// taken "while throttle or airflow was changing, outside the first and last
// 0.3 s of power mode"; safety-and-limits, "What the analyses assume": "A
// lean moment shorter than that at the start or the end of power mode is
// left out".
func TestASlowControllersLeanReadingOnTheLastPollOfPowerModeIsLeftOut(t *testing.T) {
	_, cal := synth(t)
	pull := func(ease int, lean int) *Proposal {
		d := adverseEdgeDrive{hz: 2, every: 2, secs: 20, lag: 0,
			poll: func(poll int) adverseEdgePoll {
				if poll >= 5 && poll <= 12 {
					p := adverseEdgePull(cal)
					if ease >= 0 && poll >= ease {
						p.tps = 60
					}
					return p
				}
				return adverseEdgeCruise(cal, poll, 1)
			},
			reading: func(shown int) float64 {
				switch {
				case shown == lean:
					return .86
				case shown >= 10 && shown <= 24:
					return .76
				}
				return 1
			},
		}
		return adverseEdgeFuel(t, cal, d.log(t, cal))
	}
	t.Run("on the last poll of power mode", func(t *testing.T) {
		p := pull(-1, 24)
		if got := findingText(p, adverseEdgeLeanUnderLoad); got != "" {
			t.Fatalf("a single lean reading in the last 0.3 s of power mode is reported: %q", got)
		}
	})
	t.Run("as the throttle eases inside power mode", func(t *testing.T) {
		p := pull(9, 18)
		got := findingText(p, adverseEdgeLeanUnderLoad)
		if !strings.Contains(got, "On 1 controller reading(s) under load") || !strings.Contains(got, "lambda 0.86 against 0.80 commanded") {
			t.Fatalf("the slow controller's lean reading inside power mode is not reported: %q; findings %v", got, findings(p, Danger))
		}
	})
}
