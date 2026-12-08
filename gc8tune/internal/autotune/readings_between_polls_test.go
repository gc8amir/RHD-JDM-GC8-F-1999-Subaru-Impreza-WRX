package autotune

import (
	"fmt"
	"maps"
	"strings"
	"testing"
)

// What a controller reading between two ECU polls does to the polls when
// neither is judged by it, and when one is (line 23ce of WORKLOG.md). User
// guide, "Which logs work": "Only the readings a row is judged by count for
// this: the reading at the row's moment, moved by the wideband's delay, or
// else the nearest reading before that moment and the nearest after it ...
// A reading on a row whose time is an assumption that is none of these
// changes nothing for that row." "MAF sensor calibration": rows written with
// the same time are one moment, "a sample judged by the reading of one of
// them is judged by those of all of them ... and where they read
// differently, none of them sizes anything"; "a wideband reading of 0 or
// below is no reading of the mixture".

// readingsNoPollIsJudgedBy are the lines a controller writes at one moment
// between two polls that each have a reading of their own at their moment,
// rich as those readings are, that neither poll is judged by: provenance
// gives the row time provenance of the line (rowFlagLine).
var readingsNoPollIsJudgedBy = []struct {
	name  string
	lines []rowFlagLine
}{
	{"a reading whose time is an assumption (provenance 1)", []rowFlagLine{{"0.760", "1"}}},
	{"a reading whose time is an assumption (provenance I)", []rowFlagLine{{"0.760", "I"}}},
	{"two readings with one time that differ", []rowFlagLine{{lambda: "0.760"}, {lambda: "0.780"}}},
	{"a reading of 0", []rowFlagLine{{lambda: "0.000"}}},
}

// sameSamples says whether two results used and left out the same samples
// for the same reasons, apart from the rows without an engine channel: a
// log with one more line of the controller's has one more of those.
func sameSamples(a, b *Proposal) bool {
	left := func(p *Proposal) string {
		out := maps.Clone(p.Samples.Rejected)
		delete(out, "row without an engine channel")
		return fmt.Sprint(out)
	}
	return a.Samples.Used == b.Samples.Used && left(a) == left(b)
}

// Polls at 4 Hz command lambda 0.80 in a pull on fuel cell [8 11], and each
// has a reading 0.76 of its own at its moment: the cell loses fuel. At
// 20.094 s, between the polls at 20 s and 20.25 s, the controller writes
// one of the readingsNoPollIsJudgedBy. Neither poll is judged by it, so the
// cell, its hold and the samples used and left out are those of the drive
// with a plain reading 0.76 there.
func TestAReadingNoPollIsJudgedByChangesNothingInTheFuellingCheck(t *testing.T) {
	_, cal := synth(t)
	drive := func(at []rowFlagLine) rowFlagDrive {
		return rowFlagDrive{every: 8, provenance: true, lines: func(tick int) []rowFlagLine {
			if tick == 643 {
				return at
			}
			return rowFlagRich
		}}
	}
	base := rowFlagFuel(t, cal, drive(rowFlagRich))
	if c := changed(base, 8, 11); c >= 0 {
		t.Fatalf("the control drive should take fuel out of cell [8 11], changed by %+.2f %%", c)
	}
	for _, tc := range readingsNoPollIsJudgedBy {
		f := rowFlagFuel(t, cal, drive(tc.lines))
		if changed(f, 8, 11) != changed(base, 8, 11) || f.Maps[0].Evidence[8][11].Hold != base.Maps[0].Evidence[8][11].Hold || !sameSamples(f, base) {
			t.Errorf("%s between the polls at 20 s and 20.25 s: cell [8 11] changes %+.2f %% (%+.2f %% without it), hold %q, %d samples used (%d without it), left out %v (%v without it)",
				tc.name, changed(f, 8, 11), changed(base, 8, 11), f.Maps[0].Evidence[8][11].Hold, f.Samples.Used, base.Samples.Used, f.Samples.Rejected, base.Samples.Rejected)
		}
	}
}

// The other side of the rule above: the poll at 20 s has no reading of its
// own at its moment, so it is judged by the nearest reading before it and
// the nearest after it. Where one of those has a time that is an assumption
// (provenance I, which the analyses learn only from the controller's
// readings), the poll sizes nothing and is left out as a row whose time is
// assumed, and the cell keeps its fuel for want of a reading (as in
// TestAPollReadOnlyByAReadingWithAnUncertainTimeSizesNothing).
func TestAPollJudgedByANeighbouringReadingOfUncertainTimeSizesNothing(t *testing.T) {
	_, cal := synth(t)
	for _, tick := range []int{639, 641} {
		f := rowFlagFuel(t, cal, rowFlagDrive{every: 8, provenance: true, lines: func(at int) []rowFlagLine {
			switch at {
			case 640:
				return nil
			case tick:
				return []rowFlagLine{{"0.760", "I"}}
			}
			return rowFlagRich
		}})
		if got := f.Samples.Rejected[timeAssumed]; got != 1 {
			t.Errorf("reading marked I at %.3f s: want the poll at 20 s left out as %q, got %d (left out: %v)", float64(tick)/32, timeAssumed, got, f.Samples.Rejected)
		}
		if c := changed(f, 8, 11); c != 0 {
			t.Errorf("reading marked I at %.3f s: fuel taken out of the cell of a poll judged by it: %+.2f %%", float64(tick)/32, c)
		}
		if got := f.Maps[0].Evidence[8][11].Hold; !strings.HasPrefix(got, "qualified wideband or logged commanded lambda is missing") {
			t.Errorf("reading marked I at %.3f s: want the cell held for want of a qualified reading, got %q", float64(tick)/32, got)
		}
	}
}

// A pull reads rich on MAF point 40, which asks for less airflow there.
// Between the polls at 25 s and 25.125 s, each of which has a reading of its
// own at its moment, the controller writes one of the
// readingsNoPollIsJudgedBy. Neither poll is judged by it, so the change of
// point 40, its hold and the samples used and left out are those of the
// drive without it.
func TestAReadingNoPollIsJudgedByChangesNothingInTheMAFCalibration(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}}
	base := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	mafReadingsReduces(t, base, 40)
	for _, tc := range readingsNoPollIsJudgedBy {
		plan.lines, plan.untimed, plan.mark = map[int][]string{801: nil}, nil, ""
		for k, line := range tc.lines {
			plan.lines[801] = append(plan.lines[801], line.lambda)
			if line.provenance != "" && plan.untimed == nil {
				plan.untimed, plan.mark = map[int]int{801: k}, line.provenance
			}
		}
		m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
		if changed(m, 0, 40) != changed(base, 0, 40) || m.Maps[0].Evidence[0][40].Hold != "" || !sameSamples(m, base) {
			t.Errorf("%s between the polls at 25 s and 25.125 s: point 40 changes %+.2f %% (%+.2f %% without it), left out %v (%v without it):%s",
				tc.name, changed(m, 0, 40), changed(base, 0, 40), m.Samples.Rejected, base.Samples.Rejected, mafReadingsSay(m, 40))
		}
	}
}

// With Ignore trims beyond at 10 % and a long-term trim of +8 % at the poll
// at 25.125 s, a reading 0.824 against 0.80 commanded between it and the
// poll at 25 s is beyond that limit against the one and not against the
// other. User guide, "MAF sensor calibration": where such a reading is
// "beyond **Ignore trims beyond** against it, the points of both polls lose
// no airflow", but "Those two readings size the sample whatever else is
// said of them": each poll is sized by its own reading, as without that
// reading between them, and point 40 is held.
func TestAReadingBetweenPollsThatSaysDifferentThingsAgainstThemSizesNothingByItself(t *testing.T) {
	_, cal := synth(t)
	opt := DefaultMAFOptions()
	opt.MaxTrim = 10
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}},
		edits: map[int]func(*mafReadingsPoll){804: func(p *mafReadingsPoll) { p.ltft = 8 }}}
	base := mafReadingsMAF(t, cal, plan.log(t, cal), opt)
	mafReadingsReduces(t, base, 40)
	plan.lines = map[int][]string{801: {"0.824"}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), opt)
	if !sameSamples(m, base) {
		t.Errorf("the reading between the polls changed the samples: used %d, left out %v; without it used %d, left out %v",
			m.Samples.Used, m.Samples.Rejected, base.Samples.Used, base.Samples.Rejected)
	}
	const why = "wideband peak between different ECU operating points"
	if changed(m, 0, 40) != 0 || m.Maps[0].Evidence[0][40].Hold != why {
		t.Errorf("point 40 must keep its airflow, held by %q:%s", why, mafReadingsSay(m, 40))
	}
}

// The same in a log with a poll on every line, as an ECU logger writes it
// with the wideband on one of its inputs: no row is without an engine
// channel. The poll at 25 s (20 s in the fuelling check's drive) has its
// reading on its own line, with a time that is an assumption (provenance
// I). It sizes nothing: the fuelling check leaves it out as a row whose time
// is assumed, and the MAF calibration uses one sample fewer than where its
// time is read from the log.
func TestInALogWithAPollOnEveryLineAPollReadByAReadingOfUncertainTimeSizesNothing(t *testing.T) {
	_, cal := synth(t)
	fuel := func(mark string) *Proposal {
		return rowFlagFuel(t, cal, rowFlagDrive{every: 1, provenance: true, lines: func(tick int) []rowFlagLine {
			if tick == 640 {
				return []rowFlagLine{{"0.760", mark}}
			}
			return rowFlagRich
		}})
	}
	timed, marked := fuel("0"), fuel("I")
	if got := timed.Samples.Rejected[timeAssumed]; got != 0 {
		t.Fatalf("with every time read from the log, %d polls left out as %q", got, timeAssumed)
	}
	if got := marked.Samples.Rejected[timeAssumed]; got != 1 {
		t.Errorf("fuelling check: want the poll at 20 s left out as %q, got %d (left out: %v)", timeAssumed, got, marked.Samples.Rejected)
	}
	maf := func(mark string) *Proposal {
		d := mafReadingsDrive{hz: mafReadingsHz, secs: 40,
			poll: func(tick int) *mafReadingsPoll {
				if s := float64(tick) / mafReadingsHz; s >= 20 && s < 30 {
					return mafReadingsPE(cal, 40, .80)
				}
				return mafReadingsCL(cal, tick)
			},
			readings: func(tick int) []string {
				if s := float64(tick) / mafReadingsHz; s >= 20 && s < 30 {
					return []string{"0.760"}
				}
				return []string{"1.000"}
			},
			provenance: func(tick, line int) string {
				if tick == 800 {
					return mark
				}
				return "0"
			},
		}
		return mafReadingsMAF(t, cal, d.log(t, cal), DefaultMAFOptions())
	}
	base, m := maf("0"), maf("I")
	mafReadingsReduces(t, base, 40)
	if m.Samples.Used != base.Samples.Used-1 {
		t.Errorf("MAF calibration: %d samples used, want %d:%s", m.Samples.Used, base.Samples.Used-1, mafReadingsSay(m, 40))
	}
}

// The other side of the rule in the MAF calibration: the poll at 25 s has
// no reading of its own at its moment, and the nearest reading before it or
// the nearest after it has a time that is an assumption (provenance I).
// The poll is judged by that reading, so it sizes nothing: one sample fewer
// is used than where it has a reading of its own.
func TestAPollJudgedByANeighbouringReadingOfUncertainTimeSizesNoAirflow(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}}
	base := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	for _, tick := range []int{799, 801} {
		plan.lines = map[int][]string{800: {""}}
		plan.untimed, plan.mark = map[int]int{tick: 0}, "I"
		m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
		if m.Samples.Used != base.Samples.Used-1 {
			t.Errorf("reading marked I at %.3f s next to the poll at 25 s without a reading of its own: %d samples used, want %d:%s",
				float64(tick)/32, m.Samples.Used, base.Samples.Used-1, mafReadingsSay(m, 40))
		}
	}
}
