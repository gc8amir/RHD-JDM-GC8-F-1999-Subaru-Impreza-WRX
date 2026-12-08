package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 23ci (found with the tests of line 23cf). In a log without the
// commanded mixture, a reading that cannot be judged against one ECU poll
// is counted where it is "more than 4 % leaner than the command of a poll at
// 400 rpm or more that is in power mode, or does not show whether it is"
// (user guide, "Fuelling check"), and the command of a poll is then the
// leanest the ECU can have commanded at what the poll shows: for one
// without its load, "the leanest at its engine speed at any load". For a
// poll without the command and without its load, that check had no command
// to compare with, so a lean reading next to it was counted nowhere, and,
// with "Count the front oxygen sensor below 5000 rpm" switched on, timing
// was given back and wastegate duty raised on the cells it holds.

// unjudgedCruise is the drive of partialPollDrive at 2500 rpm and 0.80 g/rev
// with the throttle at 15 % from 5 s to 25 s: below both thresholds of power
// mode, so that each complete poll shows the ECU in closed loop. poll gives
// the kind of each poll in that stretch, and the controller reads lambda
// 1.10 on the ticks lean gives.
func unjudgedCruise(cal *model.Cal, poll func(int) string, lean func(int) bool) *logdata.Log {
	return partialPollDrive(cal, 2500, 0.80, func(int) float64 { return 15 }, poll, lean)
}

// unjudgedFindings gives the text of the two warnings that count a reading
// judged against no single poll: at a change of operating state, and
// judged against no poll.
func unjudgedFindings(t *testing.T, cal *model.Cal, l *logdata.Log) (change, outside string) {
	t.Helper()
	p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	return findingText(p, "Wideband reading at a change of operating state"), findingText(p, outsideTitle)
}

// The simulated tune holds no power-mode target leaner than stoichiometric,
// so lambda 1.10 is 10 % leaner than anything the ECU can have commanded at
// 2500 rpm, whatever the load, and anywhere in the maps.
func unjudgedBound(t *testing.T, cal *model.Cal) {
	t.Helper()
	if v, ok := cal.LeanestCommandedAny(2500, math.NaN()); !ok || v != 1 {
		t.Fatalf("leanest command at 2500 rpm at any load: %v, %v", v, ok)
	}
	if v, ok := cal.LeanestCommandedAny(math.NaN(), math.NaN()); !ok || v != 1 {
		t.Fatalf("leanest command anywhere in the maps: %v, %v", v, ok)
	}
}

// Nine readings of 1.10, from 19.875 s to 20.125 s (ticks 636 to 644),
// around the poll at 20 s. Where that poll lacks its load, or its engine
// speed and load, it does not show whether the ECU is in power mode, and
// its load is not below 1.2 g/rev as that of the polls on either side is:
// the readings between it and those polls are judged against neither, and
// as they are more than 4 % leaner than its command, they are counted
// under "Wideband reading at a change of operating state". Where it is
// complete, or left out, every poll around them shows closed loop, and they
// are not.
func TestALeanReadingNextToAPollWithoutLoadAndCommandIsCountedAtAChangeOfState(t *testing.T) {
	_, cal := synth(t)
	unjudgedBound(t, cal)
	lean := func(tick int) bool { return tick >= 636 && tick <= 644 }
	for _, kind := range []string{"no load", "partial"} {
		change, outside := unjudgedFindings(t, cal, unjudgedCruise(cal, partialPollAt(640, kind), lean))
		if !strings.Contains(change, "9 controller reading(s)") || !strings.Contains(change, "lambda 1.10") || outside != "" {
			t.Errorf("poll at 20 s %s: the 9 readings of 1.10 next to it should be counted under a change of operating state, and none as judged against no poll, got %q and %q", kind, change, outside)
		}
	}
	for _, kind := range []string{"complete", "none"} {
		if change, outside := unjudgedFindings(t, cal, unjudgedCruise(cal, partialPollAt(640, kind), lean)); change != "" || outside != "" {
			t.Errorf("poll at 20 s %s: closed loop on either side, no warning wanted, got %q and %q", kind, change, outside)
		}
	}
}

// The other side, on the tune of leanBoundTune, whose one power-mode target
// leaner than stoichiometric, lambda 1.10, lies at the lowest engine speed
// and load of pe_initial. Next to a poll without engine speed and load, the
// ECU can have commanded 1.10, the leanest target anywhere in the maps, and
// the nine readings of 1.10 are not more than 4 % leaner than that: neither
// warning counts them. Next to a poll without its load only, the leanest the
// ECU can have commanded at 2500 rpm at any load is stoichiometric, and they
// are counted as on the simulated tune.
func TestALeanReadingNextToAPollWithoutSpeedLoadAndCommandIsComparedWithTheWholeTune(t *testing.T) {
	cal := leanBoundTune(t)
	if v, ok := cal.LeanestCommandedAny(math.NaN(), math.NaN()); !ok || v != 1.10 {
		t.Fatalf("leanest command anywhere in the maps: %v, %v; want 1.10", v, ok)
	}
	if v, ok := cal.LeanestCommandedAny(2500, math.NaN()); !ok || v != 1 {
		t.Fatalf("leanest command at 2500 rpm at any load: %v, %v; want 1", v, ok)
	}
	lean := func(tick int) bool { return tick >= 636 && tick <= 644 }
	if change, outside := unjudgedFindings(t, cal, unjudgedCruise(cal, partialPollAt(640, "partial"), lean)); change != "" || outside != "" {
		t.Errorf("poll at 20 s without engine speed and load: 1.10 is the leanest target of the tune, no warning wanted, got %q and %q", change, outside)
	}
	if change, _ := unjudgedFindings(t, cal, unjudgedCruise(cal, partialPollAt(640, "no load"), lean)); !strings.Contains(change, "9 controller reading(s)") {
		t.Errorf("poll at 20 s without its load: the 9 readings of 1.10 should be counted under a change of operating state, got %q", change)
	}
}

// unjudgedOutsidePoll is poll for partialPollDrive: the poll at 20 s (tick
// 640) is kind, those at 20.25 s, 20.5 s and 20.75 s are left out, and the
// others are complete. unjudgedOutsideLean gives the ticks from 20.28 s to
// 20.47 s, more than half a second from the polls at 19.75 s and 21 s.
func unjudgedOutsidePoll(kind string) func(int) string {
	return func(tick int) string {
		switch {
		case tick == 640:
			return kind
		case tick > 640 && tick < 672:
			return "none"
		}
		return "complete"
	}
}

func unjudgedOutsideLean(tick int) bool { return tick >= 649 && tick <= 655 }

// The polls at 20.25 s, 20.5 s and 20.75 s are left out, and the controller
// reads 1.10 from 20.28 s to 20.47 s (ticks 649 to 655). A poll at 20 s
// without its load, or without its engine speed and load, places no
// reading: the polls nearest those seven are those at 19.75 s and 21 s, more
// than half a second away, and they are judged against no poll. The poll at
// 20 s lies between those two and does not show whether the ECU is in
// power mode, and the readings are more than 4 % leaner than its command:
// they are counted under "Wideband reading judged against no ECU poll".
// With that poll complete, they lie within half a second of it and are
// judged against it, in closed loop; with it left out, both polls nearest
// them show closed loop. Neither gives a warning.
func TestALeanReadingJudgedAgainstNoPollIsComparedWithAPollWithoutLoadAndCommandBetween(t *testing.T) {
	_, cal := synth(t)
	unjudgedBound(t, cal)
	lean := unjudgedOutsideLean
	poll := unjudgedOutsidePoll
	for _, kind := range []string{"no load", "partial"} {
		change, outside := unjudgedFindings(t, cal, unjudgedCruise(cal, poll(kind), lean))
		if !strings.Contains(outside, "7 controller reading(s)") || !strings.Contains(outside, "lambda 1.10") || change != "" {
			t.Errorf("poll at 20 s %s: the 7 readings of 1.10 should be counted as judged against no poll, and none at a change of operating state, got %q and %q", kind, outside, change)
		}
	}
	for _, kind := range []string{"complete", "none"} {
		if change, outside := unjudgedFindings(t, cal, unjudgedCruise(cal, poll(kind), lean)); change != "" || outside != "" {
			t.Errorf("poll at 20 s %s: closed loop around the readings, no warning wanted, got %q and %q", kind, change, outside)
		}
	}
}

// unjudgedMoves gives the cells of map id that analyse raises on the drive
// of partialPollDrive at 2500 rpm and 0.80 g/rev with the throttle at 50 %,
// and those it holds for a lean reading that cannot be judged against one
// poll (ucLean). At 50 % the boost analysis judges the duty, and the ECU
// stays out of power mode: the thresholds of the simulated tune are 55 % and
// 1.3 g/rev there.
func unjudgedMoves(t *testing.T, cal *model.Cal, id string, analyse func(*logdata.Log) (*Proposal, error), poll func(int) string, lean func(int) bool) (raised, held map[[2]int]bool) {
	t.Helper()
	p, err := analyse(partialPollDrive(cal, 2500, 0.80, func(int) float64 { return 50 }, poll, lean))
	if err != nil {
		t.Fatal(err)
	}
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
			if whyOf(&mc.Held[i], ucLean) != nil {
				held[[2]int{mc.Held[i].Row, mc.Held[i].Col}] = true
			}
		}
	}
	return raised, held
}

// unjudgedHolds checks what an analysis that asks more of the engine, run by
// analyse, raises on map id and holds next to the lean readings of the two
// tests above, with the throttle at 50 %. Without the lean readings it
// raises cells. With them, next to a poll without its load, or without its
// engine speed and load, it raises none and holds those cells for them, as
// the fuelling check counts them; with that poll complete or left out, it
// raises the same cells as without them and holds none.
func unjudgedHolds(t *testing.T, cal *model.Cal, id string, analyse func(*logdata.Log) (*Proposal, error)) {
	t.Helper()
	if s := cal.PE(2500, 0.80, 50); s != model.PEOff {
		t.Fatalf("power mode at 2500 rpm, 0.80 g/rev and 50 %% throttle: %v, want off", s)
	}
	never := func(int) bool { return false }
	for _, d := range []struct {
		name string
		poll func(kind string) func(int) string
		lean func(int) bool
	}{
		{"next to the poll at 20 s", func(kind string) func(int) string { return partialPollAt(640, kind) }, func(tick int) bool { return tick >= 636 && tick <= 644 }},
		{"judged against no poll", unjudgedOutsidePoll, unjudgedOutsideLean},
	} {
		for _, kind := range []string{"no load", "partial", "complete", "none"} {
			free, none := unjudgedMoves(t, cal, id, analyse, d.poll(kind), never)
			if len(free) == 0 || len(none) != 0 {
				t.Fatalf("%s, poll at 20 s %s, without lean readings: raised %v, held for them %v; some cells should be raised and none held", d.name, kind, free, none)
			}
			raised, held := unjudgedMoves(t, cal, id, analyse, d.poll(kind), d.lean)
			want, wantHeld := map[[2]int]bool{}, free
			if kind == "complete" || kind == "none" {
				want, wantHeld = free, map[[2]int]bool{}
			}
			if fmt.Sprint(raised, held) != fmt.Sprint(want, wantHeld) {
				t.Errorf("%s, poll at 20 s %s: raised %v, held for the lean readings %v; want %v and %v", d.name, kind, raised, held, want, wantHeld)
			}
		}
	}
}

// With "Count the front oxygen sensor below 5000 rpm" switched on, the front
// oxygen sensor reads rich and no knock is read, so the cruise clears more
// timing. Next to a poll without its load and command, the lean readings
// that hold it went uncounted, and the timing was given back.
func TestALeanReadingNextToAPollWithoutLoadAndCommandHoldsTiming(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	opt := restoring()
	opt.NarrowbandBelow5000 = true
	unjudgedHolds(t, cal, model.SparkBase, func(l *logdata.Log) (*Proposal, error) {
		return Knock(cal, ref, []*logdata.Log{l}, opt)
	})
}

// The same for wastegate duty: the cells the lean readings hold got more
// duty.
func TestALeanReadingNextToAPollWithoutLoadAndCommandHoldsDuty(t *testing.T) {
	_, cal := synth(t)
	opt := DefaultBoostOptions()
	opt.NarrowbandBelow5000 = true
	unjudgedHolds(t, cal, model.WGBase, func(l *logdata.Log) (*Proposal, error) {
		return Boost(cal, []*logdata.Log{l}, opt)
	})
}
