package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// Nothing the program reads shows that an intake temperature sensor is
// fitted, or where it sits (logdata/intake.go). These tests hold the
// analyses to that: no finding about the air's temperature, and the one use
// left, as the number the ECU reported for the boost target's intake
// temperature compensation, named as such where it is made.

// setIntake gives every row of a log the intake temperature v, adding the
// column where the log lacks one.
func setIntake(l *logdata.Log, v float64) {
	if d := l.Get(logdata.IAT); d != nil {
		for i := range d {
			d[i] = v
		}
		return
	}
	info, _ := logdata.InfoFor(logdata.IAT)
	data := make([]float64, l.Len())
	for i := range data {
		data[i] = v
	}
	l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: data})
}

// withIntakeComp returns the synthetic tune with the intake temperature
// compensation of the boost target switched on or off, its table holding
// pct in every cell.
func withIntakeComp(t *testing.T, on bool, pct float64) (*tune.File, *model.Cal) {
	t.Helper()
	f, _ := synth(t)
	flag := 0.0
	if on {
		flag = 1
	}
	setCell(t, f, model.BoostIATOn, 0, 0, flag)
	m := f.Map(model.BoostIATComp)
	if m == nil {
		t.Fatal("the synthetic tune has no intake temperature compensation table")
	}
	for r := 0; r < m.Rows(); r++ {
		for c := 0; c < m.Cols(); c++ {
			setCell(t, f, model.BoostIATComp, r, c, pct)
		}
	}
	return f, model.Bind(f)
}

// Hot intake readings at knock and in a fuelling log draw no finding about
// the air: the two findings that used to read the column as the air's
// temperature are gone, and the events carry the reading as logged.
func TestNoFindingAboutTheAirIsDrawnFromIntakeTemperature(t *testing.T) {
	t.Run("knock events", func(t *testing.T) {
		cal, ref, l := knockingDrive(t)
		setIntake(l, 70)
		p, err := Knock(cal, ref, []*logdata.Log{l}, DefaultKnockOptions())
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) == 0 {
			t.Fatal("the drive gave no knock events")
		}
		for _, e := range ev {
			if e.IAT != 70 {
				t.Fatalf("an event carries %v, not the intake temperature as logged (70)", e.IAT)
			}
		}
		for _, f := range p.Findings {
			if strings.Contains(strings.ToLower(f.Title+" "+f.Detail), "intake air") {
				t.Errorf("a finding about the intake air: %s: %s", f.Title, f.Detail)
			}
		}
	})
	t.Run("fuelling check", func(t *testing.T) {
		_, cal := synth(t)
		e := sim.NewEngine(cal, sim.DefaultTruth(), 7)
		l := e.Drive("hot intake", sim.MixedDrive(2))
		setIntake(l, 80)
		p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		if p.Samples.Total == 0 {
			t.Fatal("the fuelling check read no rows")
		}
		for _, f := range p.Findings {
			if strings.Contains(strings.ToLower(f.Title+" "+f.Detail), "intake air") {
				t.Errorf("a finding about the intake air: %s: %s", f.Title, f.Detail)
			}
		}
	})
}

// A boost target worked out from the tune reads the tune's intake
// temperature compensation at the reading as logged, where the tune switches
// it on; the result names that reading as unverified, and only then.
func TestAnEstimatedBoostTargetNamesTheIntakeReadingItUsed(t *testing.T) {
	const rows = 30
	drive := func(intake bool) *logdata.Log {
		cols := map[string]func(i int) float64{
			logdata.RPM:    konst(4000),
			logdata.TPS:    konst(100),
			logdata.MAP:    konst(190),
			logdata.Baro:   konst(100),
			logdata.WGDuty: konst(40),
		}
		if intake {
			cols[logdata.IAT] = konst(-40)
		}
		return handLog("no target", rows, cols)
	}
	const sentence = "the estimate reads the current tune's intake temperature compensation of the boost target at the intake temperature as logged. That reading is not taken as the temperature of the air: it stands for the number the ECU reported, and whether the ECU's compensation works from that same number is not known."
	cases := []struct {
		name         string
		on, intake   bool
		wantSentence bool
	}{
		{"compensation on, reading logged", true, true, true},
		{"compensation off", false, true, false},
		{"no intake reading", true, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, cal := withIntakeComp(t, c.on, -10)
			p, err := Boost(cal, []*logdata.Log{drive(c.intake)}, DefaultBoostOptions())
			if err != nil {
				t.Fatal(err)
			}
			text := findingText(p, "Boost target not logged")
			if !strings.HasPrefix(text, fmt.Sprintf("%d row(s) lacked a usable logged boost target.", rows)) {
				t.Fatalf("finding \"Boost target not logged\": %q", text)
			}
			got := strings.Contains(text, fmt.Sprintf("On %d of them %s", rows, sentence))
			if got != c.wantSentence {
				t.Fatalf("names the intake reading: %v, want %v: %q", got, c.wantSentence, text)
			}
			if !c.wantSentence && strings.Contains(text, "intake") {
				t.Fatalf("speaks of the intake reading where none was used: %q", text)
			}
		})
	}
}

// The boost target shown along a logged drive reads the compensation at the
// reading as logged, and the drive's notes say so for the tunes that switch
// it on, and only for those.
func TestTheProjectedBoostTargetNamesTheIntakeReadingItUsed(t *testing.T) {
	const rows = 20
	drive := func(intake bool) *logdata.Log {
		cols := map[string]func(i int) float64{
			logdata.RPM:      konst(4000),
			logdata.TPS:      konst(100),
			logdata.MAFVolts: konst(3),
			logdata.Baro:     konst(100),
		}
		if intake {
			cols[logdata.IAT] = konst(-40)
		}
		return handLog("drive", rows, cols)
	}
	_, on := withIntakeComp(t, true, -10)
	_, off := withIntakeComp(t, false, -10)
	note := func(p *Projection) string {
		for _, n := range p.Notes {
			if strings.Contains(n, "intake temperature") {
				return n
			}
		}
		return ""
	}
	const rest = " on the intake temperature compensation of the boost target. The boost target shown for %s is read at the intake temperature as logged, on %d row(s). That reading is not taken as the temperature of the air: it stands for the number the ECU reported, and whether the ECU's compensation works from that same number is not known."

	p, err := Project(drive(true), map[string]*model.Cal{TuneCurrent: on, TuneDraft: off})
	if err != nil {
		t.Fatal(err)
	}
	if want := "The current tune switches" + fmt.Sprintf(rest, "it", rows); note(p) != want {
		t.Fatalf("note\n got %q\nwant %q", note(p), want)
	}
	// The target shown is the one read at the logged reading.
	cur := p.Series["boostTarget"][TuneCurrent]
	with, without := on.BoostTargetComp(4000, 100, 100, -40), on.BoostTargetComp(4000, 100, 100, math.NaN())
	if math.Abs(with-without) < 1 {
		t.Fatalf("the fixture's compensation does not move the target: %v against %v", with, without)
	}
	if math.Abs(cur[0]-with) > 1e-9 {
		t.Fatalf("the current tune's boost target is %v, not %v read at the logged reading", cur[0], with)
	}

	p, err = Project(drive(true), map[string]*model.Cal{TuneCurrent: on, TuneDraft: on})
	if err != nil {
		t.Fatal(err)
	}
	if want := "The current tune and the draft tune switch" + fmt.Sprintf(rest, "them", rows); note(p) != want {
		t.Fatalf("note for two tunes\n got %q\nwant %q", note(p), want)
	}

	for name, tunes := range map[string]map[string]*model.Cal{
		"compensation off":  {TuneCurrent: off, TuneDraft: off},
		"no intake reading": nil,
	} {
		l := drive(true)
		if tunes == nil {
			tunes, l = map[string]*model.Cal{TuneCurrent: on}, drive(false)
		}
		p, err := Project(l, tunes)
		if err != nil {
			t.Fatal(err)
		}
		if n := note(p); n != "" {
			t.Fatalf("%s: a note on the intake reading where none was used: %q", name, n)
		}
	}
}
