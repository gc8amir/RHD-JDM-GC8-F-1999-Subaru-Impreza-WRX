package autotune

import (
	"math"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 23cf (found by the checks of line 23bz). Without the commanded
// mixture in the log, a wideband reading is compared with the leanest
// mixture the ECU can have commanded: stoichiometric, or a power-mode target
// of the tune at that point that is leaner still (safety and limits, "What
// the analyses assume", Fuelling check; user guide, "Fuelling check"). Next
// to a poll without engine speed, it was compared with the leanest target of
// the whole tune, also one at another load than the poll's.

// leanBoundTune is the simulated tune with one power-mode target leaner than
// stoichiometric: lambda 1.10 (1.0987 on the map's grid) at the lowest
// engine speed and load of the first power-mode map. Every other target of
// the three maps is stoichiometric or richer.
func leanBoundTune(t *testing.T) *model.Cal {
	t.Helper()
	f, _ := synth(t)
	for _, id := range []string{model.PEInitial, model.PEFinal, model.PESafe} {
		m := f.Map(id)
		if m == nil {
			t.Fatalf("the simulated tune has no map %s", id)
		}
	}
	if _, err := f.Map(model.PEInitial).Set(0, 0, 1.10); err != nil {
		t.Fatal(err)
	}
	cal := model.Bind(f)
	for _, id := range []string{model.PEInitial, model.PEFinal, model.PESafe} {
		tb := cal.Table(id)
		for r, row := range tb.Z {
			for c, v := range row {
				if (r != 0 || c != 0 || id != model.PEInitial) && v > 1 {
					t.Fatalf("%s[%d][%d] = %v is leaner than stoichiometric", id, r, c, v)
				}
			}
		}
	}
	return cal
}

// A steady pull at full throttle on cell 8,11 of the fuel map, 4000 rpm and
// 2.19 g/rev, where no power-mode target of the tune is leaner than
// stoichiometric, so that the leanest mixture the ECU can have commanded
// there is stoichiometric. The
// controller reads lambda 1.10, 10 % leaner than that, at each of its 100
// readings from 18.75 s to 21.84 s. The poll at 20 s, among them, lacks its
// engine speed, or its load. The target of 1.10 lies at another engine
// speed and another load: next to that poll the readings are just as lean,
// and the finding must be that of the drive with the poll complete.
func TestALeanReadingNextToAPollWithoutEngineSpeedOrLoadIsJudgedAtWhatThePollShows(t *testing.T) {
	cal := leanBoundTune(t)
	fb, pe := cal.Table(model.FuelBase), cal.Table(model.PEInitial)
	rpm, load := fb.Y[8], fb.X[11]
	if pe.Y[0] >= rpm || pe.X[0] >= load || math.Abs(pe.Z[0][0]-1.10) > .002 {
		t.Fatalf("the lean target is not at a lower engine speed and load than the pull: %v rpm, %v g/rev, lambda %v", pe.Y[0], pe.X[0], pe.Z[0][0])
	}
	// The leanest mixture the ECU can have commanded at the pull's load at
	// any engine speed, and at its engine speed at any load, is
	// stoichiometric. The lookup interpolates between breakpoints and holds
	// the last value beyond them, so it takes no value between two
	// breakpoints that lies beyond theirs.
	for _, id := range []string{model.PEInitial, model.PEFinal, model.PESafe} {
		tb := cal.Table(id)
		for _, y := range tb.Y {
			if v, ok := cal.LeanestCommanded(y, load); !ok || v != 1 {
				t.Fatalf("leanest command at %v rpm and %v g/rev: %v, %v", y, load, v, ok)
			}
		}
		for _, x := range tb.X {
			if v, ok := cal.LeanestCommanded(rpm, x); !ok || v != 1 {
				t.Fatalf("leanest command at %v rpm and %v g/rev: %v, %v", rpm, x, v, ok)
			}
		}
	}
	finding := func(kind string) string {
		return partialPollFuel(t, cal, partialPollDrive(cal, rpm, load, func(int) float64 { return 100 },
			partialPollAt(640, kind), func(tick int) bool { return tick >= 600 && tick < 700 }))
	}
	want := finding("complete")
	if want == "" {
		t.Fatalf("with the poll complete the drive should bring %q", partialPollFinding)
	}
	for _, kind := range []string{"no speed", "no load"} {
		if got := finding(kind); got != want {
			t.Errorf("poll at 20 s with %s:\n got  %q\n want %q", kind, got, want)
		}
	}
}

// The other side: where the poll lacks both its engine speed and its load,
// the ECU can have commanded the leanest target of the whole tune, 1.0987,
// so the readings of 1.10 next to it are not lean against it. They are lean against
// the polls on either side, and are counted as readings at a change of
// operating state (user guide, "Fuelling check").
func TestALeanReadingNextToAPollWithoutEngineSpeedAndLoadIsJudgedAgainstTheWholeTune(t *testing.T) {
	cal := leanBoundTune(t)
	fb := cal.Table(model.FuelBase)
	l := partialPollDrive(cal, fb.Y[8], fb.X[11], func(int) float64 { return 100 },
		partialPollAt(640, "partial"), func(tick int) bool { return tick >= 600 && tick < 700 })
	p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	if findingText(p, "Wideband reading at a change of operating state") == "" {
		t.Errorf("readings next to a poll without engine speed and load, lean against the polls on either side only, should be counted at a change of operating state: %v", p.Findings)
	}
}
