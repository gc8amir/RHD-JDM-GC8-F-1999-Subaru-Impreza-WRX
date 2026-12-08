package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 23cd (found by the mutation run of line 23bz). In a log without the
// commanded mixture, a wideband reading that could belong to an ECU poll
// with empty engine speed and load fields counted no time in a lean
// stretch. Safety and limits, "What the analyses assume", says otherwise:
// "a row with an empty field is left out by the analysis that needs that
// field, and how long something lasted is then judged from the rows that
// are left." A lean stretch of 3.1 s was reported as 2.7 s, and one of half
// a second while the throttle moved brought no lean warning. With the
// setting "Count the front oxygen sensor below 5000 rpm" switched on,
// timing was then given back and wastegate duty raised on the cells that
// stretch holds with the poll complete.

// partialPollDrive is a log merged by time from an external controller read
// 32 times a second and the ECU polled 4 times a second, for 30 s: cruise at
// 2500 rpm and 0.80 g/rev, then from 5 s to 25 s a pull at rpm and load on
// boost (190 kPa, on its target) with the throttle at throttle(tick), the
// front oxygen sensor reading rich (0.88 V), no knock, and the ECU adding 5 %
// wastegate duty, then cruise again. The log holds no commanded mixture.
// The controller reads lambda 1.00 in cruise, 0.76 in the pull and 1.10 on
// the ticks lean(tick) gives. poll(tick) says whether a poll in the pull is
// there with every field ("complete"), with empty engine speed and load
// fields ("partial"), with an empty engine speed field ("no speed") or load
// field ("no load") only, or not at all ("none"). The controller's source
// is confirmed for the tune, with no delay.
func partialPollDrive(cal *model.Cal, rpm, load float64, throttle func(tick int) float64, poll func(tick int) string, lean func(tick int) bool) *logdata.Log {
	const hz, every, ticks = 32, 8, 30 * 32
	l := &logdata.Log{Name: "pull"}
	l.Time, l.Gap = make([]float64, ticks), make([]bool, ticks)
	cols := map[string][]float64{logdata.Lambda: make([]float64, ticks)}
	for tick := 0; tick < ticks; tick++ {
		l.Time[tick] = float64(tick) / hz
		inPull := l.Time[tick] >= 5 && l.Time[tick] < 25
		cols[logdata.Lambda][tick] = 1.00
		kind := "complete"
		if inPull {
			cols[logdata.Lambda][tick] = 0.76
			if lean(tick) {
				cols[logdata.Lambda][tick] = 1.10
			}
			kind = poll(tick)
		}
		if tick%every != 0 || kind == "none" {
			continue
		}
		r, ld, tps, manifold, front := 2500.0, 0.80, 15.0, 60.0, 0.45
		if inPull {
			r, ld, tps, manifold, front = rpm, load, throttle(tick), 190, 0.88
		}
		duty := cal.WGBaseDuty(r, tps) + 5
		switch kind {
		case "partial":
			r, ld = math.NaN(), math.NaN()
		case "no speed":
			r = math.NaN()
		case "no load":
			ld = math.NaN()
		}
		for k, v := range map[string]float64{
			logdata.RPM: r, logdata.Load: ld, logdata.TPS: tps, logdata.ECT: 90, logdata.O2Front: front,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1,
			logdata.MAP: manifold, logdata.BoostTarget: manifold, logdata.Baro: 100, logdata.InjDuty: 55,
			logdata.WGDuty: duty, logdata.WGIntegral: 5,
		} {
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
	return knownMixtureSource(cal, l, 0)
}

// partialPollAt is poll for partialPollDrive: the poll at tick is kind, the
// others complete.
func partialPollAt(tick int, kind string) func(int) string {
	return func(t int) string {
		if t == tick {
			return kind
		}
		return "complete"
	}
}

// partialPollMoving is the pull of partialPollDrive on cell 8,11 of the fuel
// map (4000 rpm and 2.19 g/rev of the simulated tune) with the throttle
// closing at 20 % a second from 18.75 s to 20.5 s, from 100 % to 65 %:
// power mode stays on, but the engine is not in steady running. The
// controller reads lambda 1.10 from tick first to 19.97 s (tick 639), and
// the poll at 19.75 s (tick 632) is kind.
func partialPollMoving(cal *model.Cal, first int, kind string) *logdata.Log {
	fb := cal.Table(model.FuelBase)
	return partialPollDrive(cal, fb.Y[8], fb.X[11], func(tick int) float64 {
		return 100 - 5*float64(min(max(tick, 600), 656)-600)/8
	}, partialPollAt(632, kind), func(tick int) bool { return tick >= first && tick < 640 })
}

const (
	partialPollFinding = "Lean under load, commanded mixture not logged"
	partialPollWhy     = "the mixture read up to 10 % leaner than commanded"
)

func partialPollFuel(t *testing.T, cal *model.Cal, l *logdata.Log) string {
	t.Helper()
	p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	return findingText(p, partialPollFinding)
}

// A steady pull at full throttle on cell 8,11 of the fuel map: the
// controller reads lambda 1.10, 10 % leaner than stoichiometric, the
// leanest mixture the ECU can have commanded there, at each of its 100
// readings from 18.75 s to 21.84 s: 3.1 s at 32 readings a second. The
// poll at 20 s, among them, has empty engine speed and load fields. The
// lean finding must be that of the drive with the poll complete or left
// out, and give the 3.1 s; it gave 2.7 s.
func TestAPollWithoutEngineSpeedAndLoadShortensNoLeanStretch(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	finding := func(kind string) string {
		return partialPollFuel(t, cal, partialPollDrive(cal, fb.Y[8], fb.X[11], func(int) float64 { return 100 },
			partialPollAt(640, kind), func(tick int) bool { return tick >= 600 && tick < 700 }))
	}
	want := finding("none")
	if !strings.HasPrefix(want, "For 3.1 s") {
		t.Fatalf("with the poll at 20 s left out the lean stretch should be reported as 3.1 s, got %q", want)
	}
	for _, kind := range []string{"complete", "partial"} {
		if got := finding(kind); got != want {
			t.Errorf("poll at 20 s %s: the lean finding reads\n %q\nwant\n %q", kind, got, want)
		}
	}
}

// User guide, "Fuelling check": "A sample taken while throttle or airflow
// was changing ... counts where the lean readings last half a second or
// more at a stretch." In the pull of partialPollMoving the controller reads
// lambda 1.10 at its 16 readings from 19.5 s to 19.97 s: half a second. The
// lean warning must be given as for the drive with the poll at 19.75 s
// complete or left out, also where that poll has empty engine speed and
// load fields; it was not given. 15 such readings bring none.
func TestAHalfSecondLeanStretchWhileTheThrottleMovesIsWarnedThoughOnePollLacksSpeedAndLoad(t *testing.T) {
	_, cal := synth(t)
	want := partialPollFuel(t, cal, partialPollMoving(cal, 624, "complete"))
	if !strings.HasPrefix(want, "For 0.5 s") {
		t.Fatalf("with the poll at 19.75 s complete the half-second lean stretch should be warned about, got %q", want)
	}
	for _, kind := range []string{"none", "partial"} {
		if got := partialPollFuel(t, cal, partialPollMoving(cal, 624, kind)); got != want {
			t.Errorf("poll at 19.75 s %s: the lean finding reads\n %q\nwant\n %q", kind, got, want)
		}
		if got := partialPollFuel(t, cal, partialPollMoving(cal, 625, kind)); got != "" {
			t.Errorf("poll at 19.75 s %s: 15 lean readings while the throttle moves should bring no warning, got %q", kind, got)
		}
	}
}

// partialPollMoves returns the cells of map id that p raises, and those it
// holds for the lean readings of partialPollMoving.
func partialPollMoves(p *Proposal, id string) (raised, held map[[2]int]bool) {
	raised, held = map[[2]int]bool{}, map[[2]int]bool{}
	for _, mc := range p.Maps {
		if mc.MapID != id {
			continue
		}
		for _, c := range mc.Cells {
			if c.New > c.Old {
				raised[[2]int{c.Row, c.Col}] = true
			}
		}
		for i := range mc.Held {
			if whyOf(&mc.Held[i], partialPollWhy) != nil {
				held[[2]int{mc.Held[i].Row, mc.Held[i].Col}] = true
			}
		}
	}
	return raised, held
}

// partialPollHolds checks what an analysis that asks more of the engine,
// run by analyse on the pull of partialPollMoving, raises on map id and
// holds for the lean readings. Without lean readings it raises cells; 16
// lean readings hold some of them, as with the poll at 19.75 s complete,
// whether that poll is complete, left out or without engine speed and load;
// 15 hold none.
func partialPollHolds(t *testing.T, cal *model.Cal, id string, analyse func(l *logdata.Log) (*Proposal, error)) {
	t.Helper()
	moves := func(first int, kind string) (raised, held map[[2]int]bool) {
		t.Helper()
		p, err := analyse(partialPollMoving(cal, first, kind))
		if err != nil {
			t.Fatal(err)
		}
		return partialPollMoves(p, id)
	}
	free, _ := moves(2000, "complete")
	raised, held := moves(624, "complete")
	if len(free) == 0 || len(held) == 0 {
		t.Fatalf("without lean readings cells should be raised (%v), and with 16 lean readings some held for them (%v)", free, held)
	}
	for cell := range held {
		if !free[cell] {
			t.Fatalf("cell %v is held for the lean readings but not raised without them (%v)", cell, free)
		}
	}
	for _, kind := range []string{"none", "partial"} {
		if r, h := moves(624, kind); fmt.Sprint(r, h) != fmt.Sprint(raised, held) {
			t.Errorf("16 lean readings, poll at 19.75 s %s: raised %v, held for the lean readings %v; want %v and %v", kind, r, h, raised, held)
		}
		if r, h := moves(625, kind); fmt.Sprint(r, h) != fmt.Sprint(free, map[[2]int]bool{}) {
			t.Errorf("15 lean readings, poll at 19.75 s %s: raised %v, held for the lean readings %v; want %v and none", kind, r, h, free)
		}
	}
}

// With "Count the front oxygen sensor below 5000 rpm" switched on, the rows
// of the pull clear more timing: the front oxygen sensor reads rich on
// boost, and no knock is read. A lean mixture under load holds timing
// (against.go, stops), so the half-second lean stretch holds the timing of
// the cells it can belong to. With the poll at 19.75 s without engine speed
// and load, those cells got timing back.
func TestAHalfSecondLeanStretchHoldsTimingThoughOnePollLacksSpeedAndLoad(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	opt := restoring()
	opt.NarrowbandBelow5000 = true
	partialPollHolds(t, cal, model.SparkBase, func(l *logdata.Log) (*Proposal, error) {
		return Knock(cal, ref, []*logdata.Log{l}, opt)
	})
}

// The same for wastegate duty: with the poll at 19.75 s without engine
// speed and load, the cells the lean stretch holds got more duty.
func TestAHalfSecondLeanStretchHoldsDutyThoughOnePollLacksSpeedAndLoad(t *testing.T) {
	_, cal := synth(t)
	opt := DefaultBoostOptions()
	opt.NarrowbandBelow5000 = true
	partialPollHolds(t, cal, model.WGBase, func(l *logdata.Log) (*Proposal, error) {
		return Boost(cal, []*logdata.Log{l}, opt)
	})
}
