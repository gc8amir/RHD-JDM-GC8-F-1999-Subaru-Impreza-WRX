package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// Tests for the rule that a reading which speaks against a change holds it
// (against.go). The outside review of 2026-12-06 found wastegate duty raised
// and ignition timing given back on rows that showed knock retard, a mixture
// leaner than commanded and boost above its target, and on a tune with knock
// protection switched off.

// driveWith is a made-up boost drive (see boostDrive) with the wastegate
// correction, the knock readings at rest (no retard, nothing learned, the
// advance multiplier at 1), a wideband on the commanded mixture (with the
// load to judge it by), the barometer and the injector duty, and with the
// channels in more added to it. A channel given as nil is left out.
func driveWith(name string, rs []boostRow, more map[string]func(i int) float64) *logdata.Log {
	cols := map[string]func(i int) float64{
		logdata.RPM:          func(i int) float64 { return rs[i].rpm },
		logdata.TPS:          func(i int) float64 { return rs[i].tps },
		logdata.MAP:          func(i int) float64 { return rs[i].mapv },
		logdata.BoostTarget:  func(i int) float64 { return rs[i].target },
		logdata.WGDuty:       func(i int) float64 { return rs[i].duty },
		logdata.WGIntegral:   func(i int) float64 { return rs[i].integ },
		logdata.Baro:         konst(100),
		logdata.Knock:        konst(0),
		logdata.FineKnock:    konst(0),
		logdata.IAM:          konst(1),
		logdata.Load:         konst(2),
		logdata.LambdaTarget: konst(0.8),
		logdata.Lambda:       konst(0.8),
		logdata.InjDuty:      konst(55),
	}
	for k, f := range more {
		if f == nil {
			delete(cols, k)
		} else {
			cols[k] = f
		}
	}
	return handLog(name, len(rs), cols)
}

// gains counts the cells of a result that move up.
func gains(p *Proposal) int {
	n := 0
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New > c.Old {
				n++
			}
		}
	}
	return n
}

// heldAt returns the held change of a map on a cell, or nil.
func heldAt(p *Proposal, id string, r, c int) *HeldChange {
	for _, mc := range p.Maps {
		if mc.MapID != id {
			continue
		}
		for i := range mc.Held {
			if mc.Held[i].Row == r && mc.Held[i].Col == c {
				return &mc.Held[i]
			}
		}
	}
	return nil
}

// whyOf returns the reason of a held change that holds part, or nil.
func whyOf(h *HeldChange, part string) *Against {
	if h == nil {
		return nil
	}
	for i := range h.Why {
		if strings.Contains(h.Why[i].What, part) {
			return &h.Why[i]
		}
	}
	return nil
}

func whats(h *HeldChange) []string {
	var out []string
	if h != nil {
		for _, w := range h.Why {
			out = append(out, w.What)
		}
	}
	return out
}

// A minute of boost steady on its target at 4000 rpm and full throttle, the
// ECU adding 5 % duty: the cell at 4000 rpm in the last throttle column is
// asked to gain duty. Each case adds one thing that speaks against it, or
// one that does not.
func TestDutyIsNotRaisedWhereSomethingSpeaksAgainstIt(t *testing.T) {
	const row, col = 4, 7 // 4000 rpm, the last throttle column
	_, plain := synth(t)
	cut := plain.BoostCut(100)
	on := func() []boostRow { return steady(plain, 60, 4000, 0, 5) }
	cruise := func(name string, rpm float64, more map[string]func(int) float64) *logdata.Log {
		cols := map[string]func(int) float64{
			logdata.RPM: konst(rpm), logdata.TPS: konst(20), logdata.MAP: konst(80), logdata.Baro: konst(100), logdata.Knock: konst(0),
		}
		for k, f := range more {
			cols[k] = f
		}
		return handLog(name, 30, cols)
	}
	for _, tc := range []struct {
		name  string
		rows  []boostRow
		more  map[string]func(int) float64
		other *logdata.Log
		tune  func(t *testing.T, f *tune.File)
		// want is part of the reason the cell is held for; "" means that
		// duty is raised. inLog names the log the reason points to. says is
		// part of the reason of a raised cell. narrow runs the analysis
		// with the front oxygen sensor set to count below 5000 rpm.
		want, inLog, says string
		narrow            bool
	}{
		{name: "a quiet drive"},
		{name: "knock retard on the same rows", more: map[string]func(int) float64{logdata.Knock: konst(-4.2)}, want: "knock retard, up to 4.2°", inLog: "pull"},
		{name: "learned retard on the same rows", more: map[string]func(int) float64{logdata.FineKnock: konst(-1.4)}, want: "knock retard, up to 1.4°", inLog: "pull"},
		{name: "knock retard at this engine speed in another log, off boost", other: cruise("cruise", 4000, map[string]func(int) float64{logdata.Knock: konst(-2.1)}), want: "knock retard, up to 2.1°", inLog: "cruise"},
		{name: "knock retard at another engine speed", other: cruise("cruise", 6000, map[string]func(int) float64{logdata.Knock: konst(-2.1)})},
		{name: "the wideband leaner than commanded", more: map[string]func(int) float64{logdata.Load: konst(2), logdata.LambdaTarget: konst(0.8), logdata.Lambda: konst(1.0)}, want: "25 % leaner than commanded", inLog: "pull"},
		{name: "the wideband on the commanded mixture", more: map[string]func(int) float64{logdata.Load: konst(2), logdata.LambdaTarget: konst(0.8), logdata.Lambda: konst(0.8)}},
		{name: "no wideband, the front sensor lean in power mode", more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.2)}, want: "front oxygen sensor read lean", inLog: "pull"},
		// 4000 rpm is a row the ECU reads up to 4800 rpm. Only a wideband
		// counts there, unless the analysis is set to let the front sensor
		// count below 5000 rpm.
		{name: "no wideband, the front sensor rich in power mode", more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.85)}, want: "so a wideband is asked for. The setting \"" + NarrowSetting + "\" lets these rows count", inLog: "pull"},
		{name: "no wideband, the front sensor rich in power mode and set to count below 5000 rpm", narrow: true, more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.85)}, says: "only the front oxygen sensor (a narrowband) read the mixture"},
		{name: "no wideband, the front sensor lean in power mode and set to count below 5000 rpm", narrow: true, more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.2)}, want: "front oxygen sensor read lean", inLog: "pull"},
		{name: "no reading of the mixture", more: map[string]func(int) float64{logdata.Lambda: nil}, want: "rows without a reading of the mixture", inLog: "pull"},
		{name: "a wideband reading no mixture gives", more: map[string]func(int) float64{logdata.Lambda: konst(0.2)}, want: "rows without a reading of the mixture", inLog: "pull"},
		{name: "boost without a logged target", more: map[string]func(int) float64{logdata.BoostTarget: nil}, want: "with no logged boost target", inLog: "pull"},
		{name: "a drive at this engine speed and throttle without manifold pressure", other: handLog("no pressure", 30, map[string]func(int) float64{
			logdata.RPM: konst(4000), logdata.TPS: konst(100), logdata.Baro: konst(100), logdata.Knock: konst(0), logdata.Load: konst(2), logdata.LambdaTarget: konst(0.8), logdata.Lambda: konst(0.8),
		}), want: "rows without a usable boost reading", inLog: "no pressure"},
		{name: "boost close to the fuel cut", rows: func() []boostRow {
			rs := on()
			for i := range rs {
				rs[i].mapv, rs[i].target = cut-5, cut-5
			}
			return rs
		}(), want: "within 5 kPa of the fuel-cut limit", inLog: "pull"},
		{name: "boost above its target at this engine speed in another log", other: driveWith("overshoot", steady(plain, 10, 4000, 22, -6), nil), want: "22 kPa above its target", inLog: "overshoot"},
		{name: "knock learning switched off in the tune", tune: func(t *testing.T, f *tune.File) {
			if _, err := f.Map("learning_enable").Set(0, 0, 0); err != nil {
				t.Fatal(err)
			}
		}, want: "learning switched off"},
		{name: "the advance multiplier down", more: map[string]func(int) float64{logdata.IAM: konst(0.75)}, want: "advance multiplier was down to 0.75", inLog: "pull"},
		{name: "no knock retard channel", more: map[string]func(int) float64{logdata.Knock: nil}, want: "rows without a knock retard reading", inLog: "pull"},
		{name: "a knock retard column that reads above zero", more: map[string]func(int) float64{logdata.Knock: konst(3)}, want: "rows without a knock retard reading", inLog: "pull"},
		{name: "retard on rows without engine speed", other: handLog("no engine speed", 20, map[string]func(int) float64{logdata.Knock: konst(-3)}), want: "rows that hold no engine speed (no engine speed)"},
		{name: "a mixture reading without engine load", other: handLog("no load", 20, map[string]func(int) float64{logdata.RPM: konst(3000), logdata.TPS: konst(100), logdata.MAP: konst(150), logdata.Lambda: konst(1.0)}), want: "cannot be judged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, cal := synth(t)
			if tc.tune != nil {
				tc.tune(t, f)
				cal = model.Bind(f)
			}
			rows := tc.rows
			if rows == nil {
				rows = on()
			}
			logs := []*logdata.Log{driveWith("pull", rows, tc.more)}
			if tc.other != nil {
				logs = append(logs, tc.other)
			}
			opt := DefaultBoostOptions()
			opt.NarrowbandBelow5000 = tc.narrow
			p, err := Boost(cal, logs, opt)
			if err != nil {
				t.Fatal(err)
			}
			h := heldAt(p, model.WGBase, row, col)
			if tc.want == "" {
				if gains(p) == 0 {
					t.Fatalf("no duty is raised: %s; held for %q", p.Summary, whats(h))
				}
				if h != nil || len(p.Maps[0].Held) > 0 {
					t.Errorf("a change is listed as held (%q) on a drive nothing speaks against", whats(h))
				}
				for _, c := range p.Maps[0].Cells {
					if c.New > c.Old && !strings.Contains(c.Reason, "every row of the logs on this cell holds a knock retard reading, a reading of the mixture") {
						t.Errorf("the reason of a raised cell does not say what the logs held: %s", c.Reason)
					}
					if c.New > c.Old && !strings.Contains(c.Reason, tc.says) {
						t.Errorf("the reason of a raised cell does not say %q: %s", tc.says, c.Reason)
					}
					if c.New > c.Old && tc.says == "" && strings.Contains(c.Reason, "narrowband") {
						t.Errorf("the reason of a raised cell speaks of a narrowband on a drive with a wideband: %s", c.Reason)
					}
				}
				return
			}
			for _, c := range p.Maps[0].Cells {
				if c.New > c.Old {
					t.Errorf("duty is raised at %d,%d from %v to %v (%s)", c.Row, c.Col, c.Old, c.New, c.Reason)
				}
			}
			if h == nil {
				t.Fatalf("the cell at 4000 rpm is not listed as held: %s; held: %+v", p.Summary, p.Maps[0].Held)
			}
			if !(h.Wanted > h.Old) || h.Reason == "" {
				t.Errorf("the held change does not say what was asked for: %+v", *h)
			}
			w := whyOf(h, tc.want)
			if w == nil {
				t.Fatalf("the cell is held for %q, want a reason that holds %q", whats(h), tc.want)
			}
			if w.Log != tc.inLog {
				t.Errorf("the reason points to log %q, want %q", w.Log, tc.inLog)
			}
			if tc.inLog != "" && !(w.From <= w.At && w.At <= w.To) {
				t.Errorf("the reason does not say when: from %v, at %v, to %v", w.From, w.At, w.To)
			}
			if !strings.Contains(p.Summary, "held") {
				t.Errorf("the summary does not say that a change is held: %s", p.Summary)
			}
			warned := false
			for _, f := range p.Findings {
				if f.Severity != Info && (strings.HasPrefix(f.Title, "Duty not raised") || f.Title == "No duty raised") {
					warned = true
				}
			}
			if !warned && !strings.Contains(tc.want, "above its target") {
				t.Errorf("no warning says that duty was held: %v", findings(p, Warn))
			}
		})
	}
}

// What speaks against more duty does not keep duty from coming down.
func TestDutyComesDownWhateverSpeaksAgainstMore(t *testing.T) {
	_, cal := synth(t)
	l := driveWith("pull", steady(cal, 60, 4000, 0, -5), map[string]func(int) float64{
		logdata.Knock: konst(-4.2), logdata.Load: konst(2), logdata.LambdaTarget: konst(0.8), logdata.Lambda: konst(1.0),
	})
	p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	lowered := 0
	for _, c := range p.Maps[0].Cells {
		if c.New < c.Old {
			lowered++
		}
	}
	if lowered == 0 || len(p.Maps[0].Held) > 0 {
		t.Errorf("%d cell(s) lose duty and %d are held; the ECU took duty out, and nothing holds that: %s", lowered, len(p.Maps[0].Held), p.Summary)
	}
}

// A minute of quiet, warm running on a cell that is 2° below the reference:
// the cell is asked to get timing back. Each case adds one thing that
// speaks against it, or one that does not.
func TestTimingIsNotRestoredWhereSomethingSpeaksAgainstIt(t *testing.T) {
	const row, col = 9, 9 // 4400 rpm, 1.94 g/rev
	_, plain := synth(t)
	cut := plain.BoostCut(100) // the barometer of quietCell
	for _, tc := range []struct {
		name string
		more map[string]func(int) float64
		tune func(t *testing.T, f *tune.File)
		// want is part of the reason the cell is held for; "" means that
		// timing is restored. nothing is part of the "Nothing restored"
		// finding where the whole step is off. missing says that want is a
		// reading that is missing. says is part of the reason of a restored
		// cell. narrow runs the analysis with the front oxygen sensor set
		// to count below 5000 rpm.
		want, nothing, says string
		missing, narrow     bool
	}{
		{name: "a quiet drive"},
		{name: "the wideband leaner than commanded", more: map[string]func(int) float64{logdata.LambdaTarget: konst(0.8), logdata.Lambda: konst(1.0)}, want: "25 % leaner than commanded"},
		{name: "the wideband on the commanded mixture", more: map[string]func(int) float64{logdata.LambdaTarget: konst(0.8), logdata.Lambda: konst(0.79)}},
		{name: "no wideband, the front sensor lean in power mode", more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.2)}, want: "front oxygen sensor read lean"},
		// 4400 rpm is a row the ECU reads up to 4800 rpm. Only a wideband
		// counts there, unless the analysis is set to let the front sensor
		// count below 5000 rpm.
		{name: "no wideband, the front sensor rich in power mode", more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.88)}, want: "so a wideband is asked for. The setting \"" + NarrowSetting + "\" lets these rows count", missing: true},
		{name: "no wideband, the front sensor rich in power mode and set to count below 5000 rpm", narrow: true, more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.88)}, says: "only the front oxygen sensor (a narrowband) read the mixture"},
		{name: "no wideband, the front sensor lean in power mode and set to count below 5000 rpm", narrow: true, more: map[string]func(int) float64{logdata.Lambda: nil, logdata.O2Front: konst(0.2)}, want: "front oxygen sensor read lean"},
		{name: "no reading of the mixture", more: map[string]func(int) float64{logdata.Lambda: nil}, want: "rows without a reading of the mixture", missing: true},
		{name: "boost without a logged target", more: map[string]func(int) float64{logdata.BoostTarget: nil}, want: "with no logged boost target", missing: true},
		{name: "no manifold pressure", more: map[string]func(int) float64{logdata.MAP: nil}, want: "rows without a usable boost reading", missing: true},
		{name: "boost above its target", more: map[string]func(int) float64{logdata.BoostTarget: konst(200), logdata.MAP: konst(230)}, want: "30 kPa above its target"},
		{name: "boost on its target", more: map[string]func(int) float64{logdata.BoostTarget: konst(200), logdata.MAP: konst(200)}},
		{name: "boost close to the fuel cut", more: map[string]func(int) float64{logdata.BoostTarget: konst(cut - 5), logdata.MAP: konst(cut - 5)}, want: "within 5 kPa of the fuel-cut limit"},
		{name: "knock learning switched off in the tune", tune: func(t *testing.T, f *tune.File) {
			if _, err := f.Map("learning_enable").Set(0, 0, 0); err != nil {
				t.Fatal(err)
			}
		}, nothing: "learning switched off"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := synth(t)
			_, ref := synth(t)
			lowerAll(t, f, 2, model.SparkBase)
			if tc.tune != nil {
				tc.tune(t, f)
			}
			cal := model.Bind(f)
			cols := quietCell(cal.Table(model.SparkBase))
			for k, fn := range tc.more {
				if fn == nil {
					delete(cols, k)
				} else {
					cols[k] = fn
				}
			}
			opt := restoring()
			opt.NarrowbandBelow5000 = tc.narrow
			p, err := Knock(cal, ref, []*logdata.Log{handLog("drive", 600, cols)}, opt)
			if err != nil {
				t.Fatal(err)
			}
			n, _ := timingGains(p)
			h := heldAt(p, model.SparkBase, row, col)
			switch {
			case tc.want == "" && tc.nothing == "":
				if n == 0 {
					t.Fatalf("no timing is restored: %s; held for %q; %q", p.Summary, whats(h), findingText(p, "Nothing restored"))
				}
				if h != nil {
					t.Errorf("the cell is listed as held (%q) on a drive nothing speaks against", whats(h))
				}
				for _, c := range p.Maps[0].Cells {
					if c.New > c.Old && !strings.Contains(c.Reason, tc.says) {
						t.Errorf("the reason of a restored cell does not say %q: %s", tc.says, c.Reason)
					}
					if c.New > c.Old && tc.says == "" && strings.Contains(c.Reason, "narrowband") {
						t.Errorf("the reason of a restored cell speaks of a narrowband on a drive with a wideband: %s", c.Reason)
					}
				}
			case tc.nothing != "":
				if n > 0 {
					t.Errorf("timing is restored on %d cell(s): %s", n, p.Summary)
				}
				if d := findingText(p, "Nothing restored"); !strings.Contains(d, tc.nothing) {
					t.Errorf("\"Nothing restored\" says %q, want it to hold %q", d, tc.nothing)
				}
			default:
				if n > 0 {
					t.Errorf("timing is restored on %d cell(s): %s", n, p.Summary)
				}
				if h == nil {
					t.Fatalf("the cell is not listed as held: %s", p.Summary)
				}
				if !(h.Wanted > h.Old) || !strings.Contains(h.Reason, "knock-free running") {
					t.Errorf("the held change does not say what was asked for: %+v", *h)
				}
				w := whyOf(h, tc.want)
				if w == nil {
					t.Fatalf("the cell is held for %q, want a reason that holds %q", whats(h), tc.want)
				}
				if w.Log != "drive" || !(w.From <= w.At && w.At <= w.To) || w.To < 59 {
					t.Errorf("the reason does not say where it was read: log %q, from %v, at %v, to %v", w.Log, w.From, w.At, w.To)
				}
				title := "Timing not restored where the engine was at a limit"
				if tc.missing {
					title = "Timing not restored where a reading was missing"
				}
				if !hasFinding(p.Findings, title) {
					t.Errorf("no warning %q: %v", title, findings(p, Warn))
				}
				if !strings.Contains(p.Summary, "held") {
					t.Errorf("the summary does not say that a change is held: %s", p.Summary)
				}
			}
		})
	}
}

// A reading that speaks against more timing holds the cells the engine was
// on when it was read, and no others.
func TestWhatSpeaksAgainstMoreTimingHoldsItsOwnCellsOnly(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const n = 600
	// The first minute on the cell at 4400 rpm and 1.94 g/rev, the second on
	// the cell at 2800 rpm and 2.42 g/rev, 30 kPa above the boost target.
	second := func(i int) bool { return i >= n }
	pick := func(a, b float64) func(int) float64 {
		return func(i int) float64 {
			if second(i) {
				return b
			}
			return a
		}
	}
	cols := quietCell(base)
	cols[logdata.RPM] = pick(base.Y[9], base.Y[5])
	cols[logdata.Load] = pick(base.X[9], base.X[12])
	cols[logdata.BoostTarget] = konst(200)
	cols[logdata.MAP] = pick(200, 230)
	p, err := Knock(cal, ref, []*logdata.Log{handLog("drive", 2*n, cols)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	gained := map[[2]int]bool{}
	for _, mc := range p.Maps {
		for _, c := range mc.Cells {
			if c.New > c.Old {
				gained[[2]int{c.Row, c.Col}] = true
			}
		}
	}
	if !gained[[2]int{9, 9}] {
		t.Errorf("the cell on which boost was on target gets no timing back: %s", p.Summary)
	}
	if gained[[2]int{5, 12}] {
		t.Errorf("the cell on which boost was 30 kPa above its target gets timing back")
	}
	if h := heldAt(p, model.SparkBase, 5, 12); whyOf(h, "above its target") == nil {
		t.Errorf("the cell on which boost was above its target is not listed as held for it: %q", whats(h))
	}
	if h := heldAt(p, model.SparkBase, 9, 9); h != nil {
		t.Errorf("the cell on which boost was on target is listed as held: %q", whats(h))
	}
}

// A cell that is not given timing back because of knock next to it is
// listed as held as well, so that the screen can say why nothing came of a
// minute of quiet running.
func TestACellHeldByKnockNextToItIsListed(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	const n = 600
	// A minute of quiet running on the cell at 4400 rpm and 1.94 g/rev,
	// then two knock events on the cell one row up.
	cols := quietCell(base)
	cols[logdata.RPM] = func(i int) float64 {
		if i >= n {
			return base.Y[10]
		}
		return base.Y[9]
	}
	cols[logdata.Knock] = func(i int) float64 {
		if i >= n+10 && (i-n)%20 < 5 {
			return -2.8
		}
		return 0
	}
	p, err := Knock(cal, ref, []*logdata.Log{handLog("drive", n+60, cols)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingGains(p); n > 0 {
		t.Fatalf("timing is restored next to knock: %s", p.Summary)
	}
	h := heldAt(p, model.SparkBase, 9, 9)
	if whyOf(h, "on this cell or on one next to it") == nil {
		t.Fatalf("the quiet cell next to the knock is not listed as held for it: %q (%s)", whats(h), p.Summary)
	}
	if !hasFinding(p.Findings, "Timing not restored next to knock") {
		t.Errorf("no note says so: %v", findings(p, Info))
	}
}

// The rows that hold a change for a lean mixture are the rows the fuelling
// check counts as lean: no more and no fewer. A lean reading for a moment
// as power mode starts shows the mixture of the state before it, the
// fuelling check does not count it, and it holds nothing.
func TestTheRowsThatHoldForALeanMixtureAreTheOnesTheFuellingCheckCounts(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	// Two seconds of cruise, then power mode. The wideband goes on reading
	// 1.00 for lag rows of power mode before it reads the commanded 0.80.
	drive := func(lag int) *logdata.Log {
		pe := func(i int) bool { return i >= 20 }
		return handLog("tip-in", 80, map[string]func(int) float64{
			logdata.RPM: konst(fb.Y[8]),
			logdata.Load: func(i int) float64 {
				if pe(i) {
					return fb.X[11]
				}
				return fb.X[4]
			},
			logdata.TPS: func(i int) float64 {
				if pe(i) {
					return 100
				}
				return 20
			},
			logdata.LambdaTarget: func(i int) float64 {
				if pe(i) {
					return 0.8
				}
				return 1
			},
			logdata.Lambda: func(i int) float64 {
				if pe(i) && i >= 20+lag {
					return 0.8
				}
				return 1
			},
			logdata.ECT: konst(90), logdata.LTFT: konst(0),
		})
	}
	for _, tc := range []struct {
		lag  int
		lean bool
	}{{2, false}, {12, true}} {
		logs := []*logdata.Log{drive(tc.lag)}
		// With its default settings, which is how the other analyses ask.
		p, err := Fuel(cal, logs, DefaultFuelOptions())
		if err != nil {
			t.Fatal(err)
		}
		reported := hasFinding(p.Findings, "Leaner than commanded under load")
		a := gather(cal, logs, DefaultBoostOptions().watch())
		a.mixture(cal, logs)
		secs := 0.0
		for _, m := range a.marks {
			if m.sign == sLean {
				secs += m.dt
			}
		}
		if reported != tc.lean {
			t.Errorf("wideband %d rows late: the fuelling check reports a lean mixture = %v, want %v (the test's own premise)", tc.lag, reported, tc.lean)
		}
		if (secs > 0) != reported {
			t.Errorf("wideband %d rows late: %.1f s hold a change for a lean mixture, and the fuelling check reports a lean mixture = %v", tc.lag, secs, reported)
		}
		if reported {
			var told float64
			if _, err := fmt.Sscanf(findingText(p, "Leaner than commanded under load"), "For %f s", &told); err != nil {
				t.Fatal(err)
			}
			if math.Abs(told-secs) > 0.051 {
				t.Errorf("wideband %d rows late: the fuelling check reports %.1f s lean, and %.1f s hold a change for it", tc.lag, told, secs)
			}
		}
	}
}

// The owner's rule: from 5000 rpm on only a wideband counts as a reading of
// the mixture, below it the front oxygen sensor (a narrowband) as well. A
// cell counts as at 5000 rpm or above when the ECU reads it at any engine
// speed from 5000 rpm on: from its own breakpoint to the next higher one,
// and the cell on the highest breakpoint at any engine speed above it.
func TestCellsTheECUReadsFrom5000RPM(t *testing.T) {
	for _, tc := range []struct {
		ys   []float64
		want []bool
	}{
		{[]float64{2400, 2800, 3200, 3600, 4000, 4800, 5600, 6800}, []bool{false, false, false, false, false, true, true, true}},
		{[]float64{4400, 4800, 5000, 5200}, []bool{false, false, true, true}},
		{[]float64{6800, 5600, 4800, 4000}, []bool{true, true, true, false}},
		{[]float64{3000}, []bool{true}},
	} {
		if got := reachesHigh(tc.ys); fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%v: %v, want %v", tc.ys, got, tc.want)
		}
	}
}

// A minute at 4800 rpm, on a row of the wastegate map and one of the spark
// map that the ECU reads up to 5600 and 5200 rpm: with only the front
// oxygen sensor reading the mixture, neither more duty nor more timing is
// suggested, and the held change says why. With a wideband both are.
func TestOnlyAWidebandCountsFrom5000RPM(t *testing.T) {
	for _, wideband := range []bool{false, true} {
		// The setting that lets the front sensor count below 5000 rpm
		// changes nothing from 5000 rpm on.
		for _, setting := range []bool{false, true} {
			onlyAWidebandCountsFrom5000RPM(t, wideband, setting)
		}
	}
}

func onlyAWidebandCountsFrom5000RPM(t *testing.T, wideband, setting bool) {
	const narrow = "only the front oxygen sensor (a narrowband) read the mixture, on a cell the ECU reads at 5000 rpm or more"
	{
		more := map[string]func(int) float64{logdata.O2Front: konst(0.85)}
		if !wideband {
			more[logdata.Lambda] = nil
		}

		_, cal := synth(t)
		bo := DefaultBoostOptions()
		bo.NarrowbandBelow5000 = setting
		p, err := Boost(cal, []*logdata.Log{driveWith("pull", steady(cal, 60, 4800, 0, 5), more)}, bo)
		if err != nil {
			t.Fatal(err)
		}
		h := heldAt(p, model.WGBase, 5, 7)
		if wideband {
			if gains(p) == 0 || h != nil {
				t.Errorf("duty, with a wideband: %d cell(s) gain duty, held for %q: %s", gains(p), whats(h), p.Summary)
			}
		} else {
			if gains(p) > 0 {
				t.Errorf("duty, with only the front sensor: %d cell(s) gain duty at 4800 rpm: %s", gains(p), p.Summary)
			}
			if w := whyOf(h, narrow); w == nil || w.Log != "pull" {
				t.Errorf("duty, with only the front sensor: the cell at 4800 rpm is held for %q, want %q", whats(h), narrow)
			}
			if !hasFinding(p.Findings, "Duty not raised where a reading was missing") {
				t.Errorf("duty, with only the front sensor: no warning says why: %v", findings(p, Warn))
			}
		}

		f, _ := synth(t)
		_, ref := synth(t)
		lowerAll(t, f, 2, model.SparkBase)
		kc := model.Bind(f)
		base := kc.Table(model.SparkBase)
		cols := quietCell(base)
		cols[logdata.RPM] = konst(base.Y[10])
		cols[logdata.O2Front] = konst(0.88)
		if !wideband {
			delete(cols, logdata.Lambda)
		}
		ko := restoring()
		ko.NarrowbandBelow5000 = setting
		k, err := Knock(kc, ref, []*logdata.Log{handLog("drive", 600, cols)}, ko)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := timingGains(k)
		h = heldAt(k, model.SparkBase, 10, 9)
		if wideband {
			if n == 0 || h != nil {
				t.Errorf("timing, with a wideband: %d cell(s) gain timing, held for %q: %s", n, whats(h), k.Summary)
			}
		} else {
			if n > 0 {
				t.Errorf("timing, with only the front sensor: %d cell(s) gain timing at 4800 rpm: %s", n, k.Summary)
			}
			if w := whyOf(h, narrow); w == nil || w.Log != "drive" {
				t.Errorf("timing, with only the front sensor: the cell at 4800 rpm is held for %q, want %q", whats(h), narrow)
			}
			if !hasFinding(k.Findings, "Timing not restored where a reading was missing") {
				t.Errorf("timing, with only the front sensor: no warning says why: %v", findings(k, Warn))
			}
		}
	}
}
