package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// commandPull writes a merged log: an ECU poll every `every` ticks of a
// controller sampled hz times a second. Outside the pull (start to end
// seconds) the engine cruises in closed loop at 2500 rpm; inside it, it
// runs in power mode on fuel cell [8 11] and MAF point 40, with the logged
// command of each poll from command. A reading shows the mixture of the
// engine lag seconds earlier: mixture(tick, command) of the tick it shows
// and the command in force then (1 outside the pull). The log is read with
// the wideband's delay set to lag. provenance, if set, writes a Row time
// provenance column.
type commandPull struct {
	hz, every        int
	secs, start, end float64
	lag              float64
	command          func(poll int) float64
	mixture          func(tick int, command float64) float64
	provenance       func(tick int) string
}

func (c commandPull) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	hz := float64(c.hz)
	inPull := func(tick int) bool {
		ts := float64(tick) / hz
		return ts >= c.start && ts < c.end
	}
	// The command in force at a tick is that of the last poll at or before it.
	commandAt := func(tick int) float64 {
		poll := tick / c.every
		if tick < 0 || !inPull(poll*c.every) {
			return 1
		}
		return c.command(poll)
	}
	header := "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)"
	if c.provenance != nil {
		header += ",Row time provenance"
	}
	var csv strings.Builder
	fmt.Fprintln(&csv, header)
	for tick := 0; tick < int(c.secs*hz); tick++ {
		engine := strings.Repeat(",", 8)
		if tick%c.every == 0 {
			if inPull(tick) {
				engine = fmt.Sprintf("%.0f,%.5f,100,90,%.5f,%.3f,0,0,0.88", fb.Y[8], fb.X[11], scale.X[40], c.command(tick/c.every))
			} else {
				engine = fmt.Sprintf("2500,0.80000,15,90,%.5f,1.000,0,%.2f,0.45", scale.X[20], .5*math.Sin(float64(tick)))
			}
		}
		shown := int(math.Floor(float64(tick) - c.lag*hz + 1e-9))
		line := fmt.Sprintf("%.5f,%s,%.3f", float64(tick)/hz, engine, c.mixture(shown, commandAt(shown)))
		if c.provenance != nil {
			line += "," + c.provenance(tick)
		}
		fmt.Fprintln(&csv, line)
	}
	l, err := logdata.ParseCSV("command-pull.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), c.lag)
}

// fuelAndMAF runs the fuelling check, allowed to take fuel out, and the MAF
// calibration on one log.
func fuelAndMAF(t *testing.T, cal *model.Cal, l *logdata.Log) (*Proposal, *Proposal) {
	t.Helper()
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	f, err := Fuel(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	m, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	return f, m
}

// changed is how much a proposal changes one cell of its first map, in
// percent (0 where it leaves the cell alone).
func changed(p *Proposal, row, col int) float64 {
	for _, c := range p.Maps[0].Cells {
		if c.Row == row && c.Col == col {
			return (c.New/c.Old - 1) * 100
		}
	}
	return 0
}

// The commanded mixture of a pull can step on every ECU poll. A wideband
// reading between two polls that is lean against both commands is lean
// whichever applied: it counts, and its duration is measured, as on a pull
// with one command. PR 32 review: with the command alternating 0.80/0.81 a
// steady 8 % lean pull lost its serious finding and its added fuel.
func TestALeanReadingBetweenTwoCommandsIsLeanAgainstBoth(t *testing.T) {
	_, cal := synth(t)
	alternating := func(poll int) float64 { return .80 + .01*float64(poll%2) }
	stepping := func(poll int) float64 { return math.Round((.82-.0004*float64(poll))*1000) / 1000 }
	lean := func(_ int, command float64) float64 {
		if command >= 1 {
			return 1
		}
		return command * 1.08
	}
	for _, tc := range []struct {
		name string
		pull commandPull
	}{
		{"one logger at 10 Hz, delay 0.15 s, alternating command", commandPull{hz: 10, every: 1, lag: .15, command: alternating}},
		{"ECU at 8 Hz, controller at 32 Hz, delay 0.25 s, alternating command", commandPull{hz: 32, every: 4, lag: .25, command: alternating}},
		{"ECU at 8 Hz, controller at 32 Hz, delay 0.25 s, command stepping down", commandPull{hz: 32, every: 4, lag: .25, command: stepping}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pull := tc.pull
			pull.secs, pull.start, pull.end, pull.mixture = 30, 5, 25, lean
			f, m := fuelAndMAF(t, cal, pull.log(t, cal))
			got := findingText(f, "Leaner than commanded under load")
			var secs float64
			if _, err := fmt.Sscanf(got, "For %f s under load", &secs); err != nil || secs < 19 {
				t.Errorf("want a measured lean run of about 20 s, got %q", got)
			}
			for _, x := range f.Findings {
				if x.Title == "Leaner than commanded under load" && x.Severity != Danger {
					t.Errorf("lean under load is %s, want %s", x.Severity, Danger)
				}
			}
			if c := changed(f, 8, 11); !(c > 0) {
				t.Errorf("the lean cell gets %+.1f %% fuel, want more", c)
			}
			if findingText(m, "Wideband read lean in power mode for a while") == "" {
				t.Error("MAF names no lean run")
			}
			for _, unresolved := range []struct {
				p     *Proposal
				title string
			}{
				{f, "Wideband reading at a change of operating state"},
				{m, "Wideband peak between different ECU operating conditions"},
			} {
				if got := findingText(unresolved.p, unresolved.title); got != "" {
					t.Errorf("%s %q: %s", unresolved.p.Module, unresolved.title, got)
				}
			}
		})
	}
}

// At the start of power mode a lagging wideband still shows the closed-loop
// mixture on a reading that the delay places between the last closed-loop
// poll and the first power-mode one. A short moment in the first 0.3 s of
// power mode is left out (user guide, "MAF calibration"); PR 32 review: it
// held the cells of every clean pull and warned of a reading at a change of
// operating state.
func TestACleanPullKeepsItsReductionsWithALaggingWideband(t *testing.T) {
	_, cal := synth(t)
	rich := func(_ int, command float64) float64 {
		if command >= 1 {
			return 1
		}
		return .76
	}
	for _, tc := range []struct {
		name string
		pull commandPull
	}{
		{"one logger at 10 Hz, delay 0.15 s", commandPull{hz: 10, every: 1, lag: .15}},
		{"one logger at 10 Hz, delay 0.10 s", commandPull{hz: 10, every: 1, lag: .10}},
		{"ECU at 8 Hz, controller at 32 Hz, delay 0.25 s", commandPull{hz: 32, every: 4, lag: .25}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pull := tc.pull
			pull.secs, pull.start, pull.end, pull.mixture = 20, 5, 15, rich
			pull.command = func(int) float64 { return .80 }
			f, m := fuelAndMAF(t, cal, pull.log(t, cal))
			if c := changed(f, 8, 11); !(c < 0) {
				t.Errorf("the rich cell changes by %+.1f %%, want less fuel; hold %q", c, f.Maps[0].Evidence[8][11].Hold)
			}
			if c := changed(m, 0, 40); !(c < 0) {
				t.Errorf("the rich MAF point changes by %+.1f %%, want less airflow; hold %q", c, m.Maps[0].Evidence[0][40].Hold)
			}
			for _, p := range []*Proposal{f, m} {
				for _, x := range p.Findings {
					if x.Severity != Info {
						t.Errorf("%s [%s] %s: %s", p.Module, x.Severity, x.Title, x.Detail)
					}
				}
			}
		})
	}
}

// Two lean controller readings 1/64 s apart measure 0.03 s of lean mixture.
// The finding must not say that lasted 0.0 s (PR 32 review).
func TestAMeasuredLeanMomentShorterThanATenthIsNotNoTime(t *testing.T) {
	_, cal := synth(t)
	pull := commandPull{hz: 64, every: 8, secs: 30, start: 5, end: 25, command: func(int) float64 { return .80 },
		mixture: func(tick int, command float64) float64 {
			switch {
			case command >= 1:
				return 1
			case tick == 961 || tick == 962:
				return .864
			}
			return .76
		}}
	f, _ := fuelAndMAF(t, cal, pull.log(t, cal))
	if got := findingText(f, "Leaner than commanded under load"); !strings.HasPrefix(got, "For less than 0.1 s under load") {
		t.Errorf("want the measured 0.03 s written as less than 0.1 s, got %q", got)
	}
}

// Sixteen lean readings in a row whose time is an assumption are no isolated
// observation: the MAF note counts them (PR 32 review).
func TestUntimedLeanReadingsAtAHeldMAFPointAreCounted(t *testing.T) {
	_, cal := synth(t)
	lean := func(tick int) bool { return tick >= 120 && tick < 136 }
	for _, flag := range []string{"1", "I"} {
		t.Run("provenance "+flag, func(t *testing.T) {
			pull := commandPull{hz: 8, every: 1, secs: 30, start: 5, end: 25, command: func(int) float64 { return .80 },
				mixture: func(tick int, command float64) float64 {
					switch {
					case command >= 1:
						return 1
					case lean(tick):
						return .864
					}
					return .76
				},
				provenance: func(tick int) string {
					if lean(tick) {
						return flag
					}
					return "0"
				}}
			_, m := fuelAndMAF(t, cal, pull.log(t, cal))
			got := findingText(m, "Wideband readings of unknown duration at held MAF breakpoints")
			if !strings.Contains(got, "On 16 controller reading(s)") || !strings.Contains(got, "16 of them on rows whose time is an assumption") || !uncertainDwell.MatchString(got) {
				t.Errorf("want the 16 readings counted with an unknown duration, got %q", got)
			}
			if got := findingText(m, "Isolated wideband reading at a held MAF breakpoint"); got != "" {
				t.Errorf("16 readings in a row reported as one isolated observation: %s", got)
			}
		})
	}
}

// A reading between two polls that is lean against both commands is lean
// whichever applied, also where it is beyond the outlier limit against one
// of them only: it is judged against the nearer poll and is a serious
// finding, not a reading "at a change of operating state". Docs review of
// PR 32: lambda 1.12 between commands 0.80 (40 % lean) and 0.95 (18 %)
// brought only the two warnings of a reading that could be lean.
func TestAReadingLeanAgainstBothCommandsIsSeriousWhicheverIsBeyondTheLimit(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name        string
		when        int
		fuel, flowT string
		flowSev     string
	}{
		{"nearer the 0.80 poll: 40 % lean", 641, "Wideband read very lean in power mode", "Wideband read very lean in power mode", Danger},
		{"nearer the 0.95 poll: 18 % lean", 643, "Leaner than commanded under load", "Isolated wideband reading at a held MAF breakpoint", Info},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := commandPull{hz: 32, every: 4, secs: 45, start: 5, end: 40,
				command: func(poll int) float64 {
					if poll*4 >= 644 {
						return .95
					}
					return .80
				},
				mixture: func(tick int, command float64) float64 {
					switch {
					case tick == tc.when:
						return 1.12
					case command == 1:
						return 1
					}
					return .76
				},
			}
			f, m := fuelAndMAF(t, cal, c.log(t, cal))
			for _, p := range []*Proposal{f, m} {
				for _, unresolved := range []string{"Wideband reading at a change of operating state", "Wideband peak between different ECU operating conditions"} {
					if got := findingText(p, unresolved); got != "" {
						t.Errorf("%s: %q: %s", p.Module, unresolved, got)
					}
				}
			}
			found := false
			for _, finding := range f.Findings {
				found = found || finding.Title == tc.fuel && finding.Severity == Danger && strings.Contains(finding.Detail, "lambda 1.12")
			}
			if !found {
				t.Errorf("fuel: want a serious %q quoting lambda 1.12, got %+v", tc.fuel, f.Findings)
			}
			found = false
			for _, finding := range m.Findings {
				found = found || finding.Title == tc.flowT && finding.Severity == tc.flowSev && strings.Contains(finding.Detail, "lambda 1.12")
			}
			if !found {
				t.Errorf("MAF: want %q quoting lambda 1.12, got %+v", tc.flowT, m.Findings)
			}
			if got := changed(f, 8, 11); got < 0 {
				t.Errorf("fuel [8 11] changed by %.1f %% next to a lean reading", got)
			}
			if got := changed(m, 0, 40); got < 0 {
				t.Errorf("MAF point 40 changed by %.1f %% next to a lean reading", got)
			}
		})
	}
}
