package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// noPollPull writes a merged log of 45 s: a controller read 32 times a
// second, the ECU polled on every fourth tick (8 times a second). From 5 to
// 40 s the engine runs in power mode at 0.80 commanded on fuel cell [8 11]
// and MAF point 40, after a first second on cell [6 9] and point 30 and
// before a last second there, so that the start and end of power mode do
// not touch the cell and point under test; before and after, it cruises in
// closed loop at 2500 rpm. The controller reads 0.70 in power mode (rich,
// so that the fuelling check takes fuel out of [8 11] and the MAF
// calibration airflow out of point 40) and 1.00 outside it, except where
// readings says otherwise. The wideband lags the ECU by delay (none by
// default). The long-term trim reads ltft (%) in power mode and 0 outside
// it.
type noPollPull struct {
	readings   map[int]string // the controller's value at a tick
	ltft       float64        // the long-term trim in power mode (%)
	linkLost   int            // a "Link lost before this row" mark at this tick (0: none)
	ecuEnds    int            // no ECU poll from this tick on (0: none)
	hole       [2]int         // no ECU poll in the ticks hole[0] to hole[1]-1
	provenance map[int]string // a Row time provenance column: these values, 0 elsewhere
	slow       int            // the ECU poll at this tick reads 250 rpm, with power mode commanded (0: none)
	delay      float64        // the wideband's delay, in seconds
}

const noPollTicks = 32 * 45

func (c noPollPull) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	inPull := func(tick int) bool { return tick >= 160 && tick < 1280 }
	header := "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)," + logdata.GapColumn
	if c.provenance != nil {
		header += ",Row time provenance"
	}
	var csv strings.Builder
	fmt.Fprintln(&csv, header)
	for tick := 0; tick < noPollTicks; tick++ {
		engine := strings.Repeat(",", 8)
		polled := tick%4 == 0 && !(c.ecuEnds > 0 && tick >= c.ecuEnds) && !(tick >= c.hole[0] && tick < c.hole[1])
		if polled {
			if inPull(tick) {
				row, col, point := 8, 11, 40
				if tick < 192 || tick >= 1248 {
					row, col, point = 6, 9, 30
				}
				engine = fmt.Sprintf("%.0f,%.5f,100,90,%.5f,0.800,%g,0,0.88", fb.Y[row], fb.X[col], scale.X[point], c.ltft)
			} else {
				engine = fmt.Sprintf("2500,0.80000,15,90,%.5f,1.000,0,%.2f,0.45", scale.X[20], .5*math.Sin(float64(tick)))
			}
		}
		value := "1.00"
		if inPull(tick) {
			value = "0.70"
		}
		if v, ok := c.readings[tick]; ok {
			value = v
		}
		if polled && c.slow > 0 && tick == c.slow {
			engine = fmt.Sprintf("250,0.30000,5,90,%.5f,0.800,0,0,0.88", scale.X[0])
		}
		gap := "0"
		if tick == c.linkLost {
			gap = "1"
		}
		line := fmt.Sprintf("%.6f,%s,%s,%s", float64(tick)/32, engine, value, gap)
		if c.provenance != nil {
			p, ok := c.provenance[tick]
			if !ok {
				p = "0"
			}
			line += "," + p
		}
		fmt.Fprintln(&csv, line)
	}
	l, err := logdata.ParseCSV("no-poll.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), c.delay)
}

// noPollResult is what the user sees of fuel cell [8 11] and MAF point 40:
// how much each analysis changes it, the reason it was held, and whether
// the warning that counts readings judged against no ECU poll was given.
type noPollResult struct {
	fuel, maf                 float64
	fuelHold, mafHold         string
	fuelWarning, mafWarning   bool
	fuelFindings, mafFindings string
}

func noPollRun(t *testing.T, cal *model.Cal, c noPollPull) noPollResult {
	t.Helper()
	f, m := fuelAndMAF(t, cal, c.log(t, cal))
	r := noPollResult{fuel: changed(f, 8, 11), maf: changed(m, 0, 40), fuelHold: f.Maps[0].Evidence[8][11].Hold, mafHold: m.Maps[0].Evidence[0][40].Hold}
	titles := func(p *Proposal, flag *bool) string {
		var out []string
		for _, x := range p.Findings {
			if x.Title == outsideTitle {
				*flag = true
			}
			out = append(out, x.Title)
		}
		return strings.Join(out, "; ")
	}
	r.fuelFindings, r.mafFindings = titles(f, &r.fuelWarning), titles(m, &r.mafWarning)
	return r
}

// SAFE-2 of the review of PR 32 (line 23bx). A verified wideband reading
// 12.5 % lean (0.90 against 0.80 commanded) that lies, after the delay,
// where the log has no ECU poll to judge it by was dropped: fuel and
// airflow were taken out of the cell and point next to it (4.0 and 6.2 %)
// without a finding. The safety and limits document now says such a
// reading is judged against no poll, sizes nothing, and where it is more
// than 4 % leaner than the command of a poll nearest it in power mode, the
// cells and points of those polls lose no fuel or airflow and a warning
// counts it. Each case below puts the reading in one of the places the
// documents name.
func TestALeanReadingJudgedAgainstNoECUPollHoldsTheNearestPolls(t *testing.T) {
	_, cal := synth(t)
	lean := map[int]string{641: "0.90"}
	for _, tc := range []struct {
		name string
		pull noPollPull
	}{
		{"after the last poll before a pause", noPollPull{readings: lean, linkLost: 642}},
		{"before the first poll after a pause, on the row after it", noPollPull{readings: lean, linkLost: 641}},
		{"before the first poll after a pause, a row later", noPollPull{readings: map[int]string{642: "0.90"}, linkLost: 641}},
		{"after the last poll of the log", noPollPull{readings: lean, ecuEnds: 641}},
		{"more than half a second from both polls around it", noPollPull{readings: map[int]string{670: "0.90"}, hole: [2]int{641, 700}}},
		{"in a part of the log without a poll (Row time provenance 2)", noPollPull{readings: lean, provenance: map[int]string{641: "2"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := noPollRun(t, cal, tc.pull)
			if r.fuel < 0 || r.maf < 0 {
				t.Errorf("fuel %+.1f %%, airflow %+.1f %% taken out next to a lean reading judged against no ECU poll", r.fuel, r.maf)
			}
			if !strings.Contains(r.fuelHold, outsideHold) || !strings.Contains(r.mafHold, outsideHold) {
				t.Errorf("the cell and point are not held for the reading: fuel %q, MAF %q", r.fuelHold, r.mafHold)
			}
			if !r.fuelWarning || !r.mafWarning {
				t.Errorf("no warning %q: fuel findings %q, MAF findings %q", outsideTitle, r.fuelFindings, r.mafFindings)
			}
		})
	}
}

// A reading judged against no ECU poll that is not lean, or lean only
// against a poll in closed loop, holds nothing and is not counted: the cell
// and point lose fuel and airflow as in the same log without the reading,
// and the warning is not given.
func TestAReadingJudgedAgainstNoECUPollThatIsNotLeanUnderLoadChangesNothing(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name       string
		pull, base noPollPull
	}{
		{"rich, after the last poll before a pause", noPollPull{readings: map[int]string{641: "0.75"}, linkLost: 642}, noPollPull{linkLost: 642}},
		{"lean against closed loop, after the last poll before a pause", noPollPull{readings: map[int]string{101: "1.10"}, linkLost: 102}, noPollPull{linkLost: 102}},
		{"lean against a poll below 400 rpm, after the last poll of the log", noPollPull{readings: map[int]string{641: "0.90"}, ecuEnds: 641, slow: 640}, noPollPull{ecuEnds: 641, slow: 640}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := noPollRun(t, cal, tc.base)
			if !(base.fuel < 0) || !(base.maf < 0) {
				t.Fatalf("the rich pull takes nothing out without the reading (fuel %+.1f %%, airflow %+.1f %%); the case proves nothing", base.fuel, base.maf)
			}
			r := noPollRun(t, cal, tc.pull)
			if r.fuelWarning || r.mafWarning {
				t.Errorf("warning %q given: fuel findings %q, MAF findings %q", outsideTitle, r.fuelFindings, r.mafFindings)
			}
			if strings.Contains(r.fuelHold, outsideHold) || strings.Contains(r.mafHold, outsideHold) {
				t.Errorf("held for a reading that is not lean under load: fuel %q, MAF %q", r.fuelHold, r.mafHold)
			}
			if !(r.fuel < 0) || !(r.maf < 0) {
				t.Errorf("fuel %+.2f %% and airflow %+.2f %%, where the log without the reading takes out %+.2f %% and %+.2f %%", r.fuel, r.maf, base.fuel, base.maf)
			}
		})
	}
}

// The documents: a lean reading judged against no ECU poll is not left out
// where the polls nearest it are in the first or last 0.3 s of power mode,
// as a reading between two polls is (line 23bx). Here the ECU polls only at
// the very start and end of the pull, 35 s apart, and the reading lies
// half-way: the first poll is in the first 0.3 s of power mode and the
// last one in the last 0.3 s. Both lie on fuel cell [6 9] and MAF point 30.
func TestALeanReadingJudgedAgainstNoECUPollHoldsPollsAtTheStartAndEndOfPowerMode(t *testing.T) {
	_, cal := synth(t)
	f, m := fuelAndMAF(t, cal, noPollPull{readings: map[int]string{641: "0.90"}, hole: [2]int{161, 1276}}.log(t, cal))
	for _, a := range []struct {
		name string
		p    *Proposal
		hold string
	}{
		{"fuelling check", f, f.Maps[0].Evidence[6][9].Hold},
		{"MAF calibration", m, m.Maps[0].Evidence[0][30].Hold},
	} {
		warned := false
		for _, x := range a.p.Findings {
			warned = warned || x.Title == outsideTitle
		}
		if !warned || !strings.Contains(a.hold, outsideHold) {
			t.Errorf("%s: warning %q given %v, hold on the cell or point of the polls %q", a.name, outsideTitle, warned, a.hold)
		}
	}
}

// The polls nearest a lean reading judged against no ECU poll size nothing
// either (line 23bx). The reading here lies after the last poll before a
// pause, and the polls nearest it are that one and the first one after the
// pause. The first sizes in the same log without the reading, the second in
// neither log: each analysis leaves out the first and counts it under the
// reason the hold gives.
func TestThePollNearestALeanReadingJudgedAgainstNoECUPollSizesNothing(t *testing.T) {
	_, cal := synth(t)
	bf, bm := fuelAndMAF(t, cal, noPollPull{linkLost: 642}.log(t, cal))
	f, m := fuelAndMAF(t, cal, noPollPull{readings: map[int]string{641: "0.90"}, linkLost: 642}.log(t, cal))
	for _, a := range []struct {
		name    string
		base, p *Proposal
	}{{"fuelling check", bf, f}, {"MAF calibration", bm, m}} {
		if a.p.Samples.Used != a.base.Samples.Used-1 || a.p.Samples.Rejected[outsideHold] < 1 {
			t.Errorf("%s: %d samples used (%d without the reading), %d left out as %q", a.name, a.p.Samples.Used, a.base.Samples.Used, a.p.Samples.Rejected[outsideHold], outsideHold)
		}
	}
}

// A reading judged against no ECU poll that is leaner than Ignore trims
// beyond allows against the poll nearest it is counted by that warning only:
// the MAF calibration does not report it as a reading that read very lean
// in power mode, as that would judge it against the poll (line 23bx).
func TestAVeryLeanReadingJudgedAgainstNoECUPollIsCountedAsSuchOnly(t *testing.T) {
	_, cal := synth(t)
	r := noPollRun(t, cal, noPollPull{readings: map[int]string{641: "1.05"}, linkLost: 642})
	if !r.mafWarning || strings.Contains(r.mafFindings, "Wideband read very lean in power mode") {
		t.Errorf("MAF findings for a reading 31 %% lean judged against no ECU poll: %q", r.mafFindings)
	}
}

// ticks gives the controller value v from tick from to tick to-1, and the
// values of more where it names a tick.
func ticks(from, to int, v string, more map[int]string) map[int]string {
	out := map[int]string{}
	for tick := from; tick < to; tick++ {
		out[tick] = v
	}
	for tick, x := range more {
		out[tick] = x
	}
	return out
}

// The polls nearest a lean reading judged against no ECU poll are the last
// poll before it and the first one after it, also where a pause lies between
// them (line 23bx): readings taken while the link to the ECU was down lie
// before the mark of the lost link, which the recorder writes on the first
// row after the break, and a pull can begin or end while it is down. Before,
// only the poll on the reading's side of the pause was held. In the pulls
// here the poll at tick 188 lies on fuel cell [6 9] and MAF point 30 and the
// one at tick 192 on cell [8 11] and point 40; in the last case the pull
// begins while the link is down (ticks 141 to 199, closed loop at tick 140)
// and its first poll, at tick 200, carries the mark. In each case the cell
// and point of the poll across the pause are held and lose no fuel or
// airflow, and the warning is given; the same log without the lean reading
// takes fuel out of that cell.
func TestALeanReadingNextToAPauseHoldsThePollsOnEitherSideOfIt(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name       string
		pull, base noPollPull
		row, col   int // the fuel cell of the poll across the pause
		point      int // its MAF point
	}{
		{"after the last poll before a pause: the first poll after it", noPollPull{readings: map[int]string{189: "0.90"}, linkLost: 190}, noPollPull{linkLost: 190}, 8, 11, 40},
		{"before the first poll after a pause: the last poll before it", noPollPull{readings: map[int]string{191: "0.90"}, linkLost: 190}, noPollPull{linkLost: 190}, 6, 9, 30},
		{"while the link was down, the mark on the first row after the break", noPollPull{hole: [2]int{141, 200}, linkLost: 200, readings: ticks(141, 200, "0.70", ticks(170, 200, "0.90", nil))}, noPollPull{hole: [2]int{141, 200}, linkLost: 200, readings: ticks(141, 200, "0.70", nil)}, 8, 11, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bf, _ := fuelAndMAF(t, cal, tc.base.log(t, cal))
			if !(changed(bf, tc.row, tc.col) < 0) {
				t.Fatalf("the log without the lean reading takes no fuel out of [%d %d] (%+.2f %%); the case proves nothing", tc.row, tc.col, changed(bf, tc.row, tc.col))
			}
			f, m := fuelAndMAF(t, cal, tc.pull.log(t, cal))
			fuel, maf := changed(f, tc.row, tc.col), changed(m, 0, tc.point)
			fuelHold, mafHold := f.Maps[0].Evidence[tc.row][tc.col].Hold, m.Maps[0].Evidence[0][tc.point].Hold
			if fuel < 0 || maf < 0 || !strings.Contains(fuelHold, outsideHold) || !strings.Contains(mafHold, outsideHold) {
				t.Errorf("across the pause: fuel [%d %d] %+.2f %% (hold %q), airflow at point %d %+.2f %% (hold %q)", tc.row, tc.col, fuel, fuelHold, tc.point, maf, mafHold)
			}
			for _, p := range []*Proposal{f, m} {
				warned := false
				for _, x := range p.Findings {
					warned = warned || x.Title == outsideTitle
				}
				if !warned {
					t.Errorf("%s: no warning %q", p.Module, outsideTitle)
				}
			}
		})
	}
}

// The polls nearest a lean reading judged against no ECU poll size nothing
// in closed loop as in power mode (line 23bx). Here the pull begins while
// the link to the ECU is down (ticks 141 to 199); the last poll before the
// break, at tick 140, is closed-loop cruise, and the first one after it, at
// tick 200, is in power mode and carries the mark of the lost link. During
// the break the controller reads 0.90 from tick 170, 12.5 % leaner than the
// command of the poll after it. The closed-loop poll sizes in the same log
// without the lean readings, the poll after the break in neither: each
// analysis leaves out the closed-loop poll and counts it under the reason
// the hold gives.
func TestAClosedLoopPollNearestALeanReadingJudgedAgainstNoECUPollSizesNothing(t *testing.T) {
	_, cal := synth(t)
	hole := [2]int{141, 200}
	bf, bm := fuelAndMAF(t, cal, noPollPull{hole: hole, linkLost: 200, readings: ticks(141, 200, "0.70", nil)}.log(t, cal))
	f, m := fuelAndMAF(t, cal, noPollPull{hole: hole, linkLost: 200, readings: ticks(141, 200, "0.70", ticks(170, 200, "0.90", nil))}.log(t, cal))
	for _, a := range []struct {
		name    string
		base, p *Proposal
	}{{"fuelling check", bf, f}, {"MAF calibration", bm, m}} {
		if a.p.Samples.Used != a.base.Samples.Used-1 || a.p.Samples.Rejected[outsideHold] < 1 {
			t.Errorf("%s: %d samples used (%d without the lean readings), %d left out as %q", a.name, a.p.Samples.Used, a.base.Samples.Used, a.p.Samples.Rejected[outsideHold], outsideHold)
		}
	}
	if w, bw := m.Maps[0].Evidence[0][20].Weight, bm.Maps[0].Evidence[0][20].Weight; !(w < bw) {
		t.Errorf("MAF point 20, the closed-loop poll's: evidence weight %.2f, %.2f without the lean readings", w, bw)
	}
}

// The warning for readings judged against no ECU poll says what it counts
// (line 23bx). The fuelling check counts a reading more than 4 % leaner
// than the command of a poll nearest it at 400 rpm or more that is in power
// mode or does not show whether it is: here the log has neither the
// commanded mixture nor the throttle opening, so it does not show whether
// any poll is, and the warning says so instead of naming power mode only.
func TestTheWarningForReadingsJudgedAgainstNoECUPollWhenTheModeIsNotKnown(t *testing.T) {
	_, cal := synth(t)
	l := noPollPull{readings: map[int]string{641: "1.10"}, linkLost: 642}.log(t, cal)
	for _, key := range []string{logdata.LambdaTarget, logdata.TPS} {
		c := l.Channel(key)
		for i := range c.Data {
			c.Data[i] = math.NaN()
		}
	}
	f, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range f.Findings {
		if x.Title == outsideTitle {
			if !strings.Contains(x.Detail, "at 400 rpm or more that is in power mode or does not show whether it is") {
				t.Errorf("the warning does not say the log may not show whether the poll is in power mode: %q", x.Detail)
			}
			return
		}
	}
	t.Fatalf("no warning %q", outsideTitle)
}

// The warning for readings judged against no ECU poll names each place
// such a reading can lie (line 23bx), the start of the log too: here the
// controller records from the start and the ECU's first poll is at tick 200,
// in power mode at 0.80 commanded (the ECU's values of the ticks before it
// are taken out of the log once it is read). The readings of 1.00 before
// the pull are counted by both analyses.
func TestTheWarningForReadingsJudgedAgainstNoECUPollNamesTheStartOfTheLog(t *testing.T) {
	_, cal := synth(t)
	l := noPollPull{}.log(t, cal)
	for _, c := range l.Channels {
		switch c.Key {
		case logdata.ControllerLambda, logdata.Lambda, logdata.Knock, logdata.FineKnock, logdata.IAM, logdata.MAP, logdata.BoostTarget, logdata.Baro, logdata.InjDuty:
			continue
		}
		for tick := 0; tick < 200; tick++ {
			c.Data[tick] = math.NaN()
		}
	}
	f, m := fuelAndMAF(t, cal, l)
	for _, p := range []*Proposal{f, m} {
		found := false
		for _, x := range p.Findings {
			if x.Title == outsideTitle {
				found = true
				if !strings.Contains(x.Detail, "before the first poll of the log or after a pause") {
					t.Errorf("%s: the warning names no place before the first poll of the log: %q", p.Module, x.Detail)
				}
			}
		}
		if !found {
			t.Errorf("%s: no warning %q", p.Module, outsideTitle)
		}
	}
}

// A reading judged against no ECU poll sizes nothing by itself, but it can
// still be one of the two readings around a poll's moment from which that
// poll is sized, as any reading next to that moment is (the documents, line
// 23bx). Here the wideband lags the ECU by half a controller tick: the
// moment of the poll at tick 640, the last before a pause, lies between the
// readings at ticks 640 and 641, and the second lies after that poll once
// its delay is taken off. It is rich, so it holds nothing; where it reads
// 0.56 instead of 0.70, the poll's evidence on fuel cell [8 11] and MAF
// point 40 is richer.
func TestAReadingJudgedAgainstNoECUPollCanBeOneOfTheTwoAroundAPollsMoment(t *testing.T) {
	_, cal := synth(t)
	run := func(v string) (float64, float64) {
		f, m := fuelAndMAF(t, cal, noPollPull{readings: map[int]string{641: v}, linkLost: 642, delay: 1.0 / 64}.log(t, cal))
		return f.Maps[0].Evidence[8][11].Mean, m.Maps[0].Evidence[0][40].Mean
	}
	f1, m1 := run("0.70")
	f2, m2 := run("0.56")
	if !(f2 < f1) || !(m2 < m1) {
		t.Errorf("evidence with the reading at 0.70: fuel %.4f %%, MAF %.4f %%; at 0.56: fuel %.4f %%, MAF %.4f %%", f1, m1, f2, m2)
	}
}
