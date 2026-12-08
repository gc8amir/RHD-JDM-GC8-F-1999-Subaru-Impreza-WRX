package autotune

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The tests of this file look at what the MAF sensor calibration makes of
// the readings a verified wideband controller writes between two ECU polls
// (user guide, "MAF sensor calibration"; safety and limits, "Which oxygen
// reading counts, and what it cannot show"). The controller reads 32 times
// a second and the ECU is polled on every fourth of its readings.

// mafReadingsPoll is what one ECU poll of a mafReadingsDrive holds. NaN
// leaves a field empty.
type mafReadingsPoll struct {
	rpm, load, tps, ect, volts, target, ltft, stft, o2 float64
}

// mafReadingsPE is a poll in power mode on fuel cell [8 11] at MAF point
// point, with the command target.
func mafReadingsPE(cal *model.Cal, point int, target float64) *mafReadingsPoll {
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	return &mafReadingsPoll{rpm: fb.Y[8], load: fb.X[11], tps: 100, ect: 90, volts: scale.X[point], target: target, o2: 0.88}
}

// mafReadingsCL is a poll of a cruise in closed loop at 2500 rpm on MAF
// point 20, with short-term trims around zero.
func mafReadingsCL(cal *model.Cal, tick int) *mafReadingsPoll {
	scale := cal.Table(model.MAFScale)
	return &mafReadingsPoll{rpm: 2500, load: 0.8, tps: 15, ect: 90, volts: scale.X[20], target: 1, stft: .5 * math.Sin(float64(tick)), o2: 0.45}
}

// mafReadingsDrive writes a merged log of an ECU and a wideband controller
// that reads hz times a second, for secs seconds, and reads it with the
// controller verified and its delay set to delay. poll gives the ECU's
// readings at a tick (nil: no poll there); readings gives what the
// controller wrote at a tick, one value for each line written with that
// time ("" for an empty field); the first of those lines carries the poll.
// provenance, if set, writes a Row time provenance column: the flag of the
// line'th line of a tick.
type mafReadingsDrive struct {
	hz         int
	secs       float64
	delay      float64
	poll       func(tick int) *mafReadingsPoll
	readings   func(tick int) []string
	provenance func(tick, line int) string
}

func (d mafReadingsDrive) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	field := func(v float64) string {
		if math.IsNaN(v) {
			return ""
		}
		return fmt.Sprintf("%.5f", v)
	}
	header := "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)"
	if d.provenance != nil {
		header += ",Row time provenance"
	}
	var csv strings.Builder
	fmt.Fprintln(&csv, header)
	for tick := 0; tick < int(d.secs*float64(d.hz)); tick++ {
		lines := d.readings(tick)
		if len(lines) == 0 {
			lines = []string{""}
		}
		for k, lambda := range lines {
			engine := strings.Repeat(",", 8)
			if p := d.poll(tick); k == 0 && p != nil {
				engine = strings.Join([]string{field(p.rpm), field(p.load), field(p.tps), field(p.ect), field(p.volts), field(p.target), field(p.ltft), field(p.stft), field(p.o2)}, ",")
			}
			line := fmt.Sprintf("%.6f,%s,%s", float64(tick)/float64(d.hz), engine, lambda)
			if d.provenance != nil {
				line += "," + d.provenance(tick, k)
			}
			fmt.Fprintln(&csv, line)
		}
	}
	l, err := logdata.ParseCSV("controller-between-polls.csv", []byte(csv.String()), logdata.Options{})
	if err != nil || l.TimeEstimated {
		t.Fatalf("expected a measured clock: %v", err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), d.delay)
}

const mafReadingsHz, mafReadingsEvery = 32, 4

// mafReadingsPull is a pull in power mode with the polls from from seconds
// up to to seconds on MAF point point. The controller reads it 5 % rich
// (lambda 0.760 against 0.80 commanded), which asks for less airflow there.
type mafReadingsPull struct {
	from, to float64
	point    int
}

// mafReadingsPlan lays out a mafReadingsDrive: a cruise in closed loop on
// MAF point 20 that the controller reads at lambda 1.000, broken by pulls.
// edits change the poll of a tick, lines replace what the controller wrote
// at a tick, and untimed gives, for a tick, the first of its lines whose
// time is an assumption (Row time provenance mark, 1 where it is empty):
// that line and those after it.
type mafReadingsPlan struct {
	secs    float64
	delay   float64
	pulls   []mafReadingsPull
	edits   map[int]func(p *mafReadingsPoll)
	lines   map[int][]string
	untimed map[int]int
	mark    string
}

func (pl mafReadingsPlan) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	pullAt := func(tick int) (mafReadingsPull, bool) {
		s := float64(tick) / mafReadingsHz
		for _, p := range pl.pulls {
			if s >= p.from && s < p.to {
				return p, true
			}
		}
		return mafReadingsPull{}, false
	}
	d := mafReadingsDrive{hz: mafReadingsHz, secs: pl.secs, delay: pl.delay,
		poll: func(tick int) *mafReadingsPoll {
			if tick%mafReadingsEvery != 0 {
				return nil
			}
			p := mafReadingsCL(cal, tick)
			if pull, ok := pullAt(tick); ok {
				p = mafReadingsPE(cal, pull.point, .80)
			}
			if edit := pl.edits[tick]; edit != nil {
				edit(p)
			}
			return p
		},
		readings: func(tick int) []string {
			if v, ok := pl.lines[tick]; ok {
				return v
			}
			if _, ok := pullAt(tick); ok {
				return []string{"0.760"}
			}
			return []string{"1.000"}
		},
	}
	if pl.untimed != nil {
		mark := pl.mark
		if mark == "" {
			mark = "1"
		}
		d.provenance = func(tick, line int) string {
			if first, ok := pl.untimed[tick]; ok && line >= first {
				return mark
			}
			return "0"
		}
	}
	return d.log(t, cal)
}

// mafReadingsMAF runs the MAF sensor calibration on one log.
func mafReadingsMAF(t *testing.T, cal *model.Cal, l *logdata.Log, opt MAFOptions) *Proposal {
	t.Helper()
	m, err := MAF(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// mafReadingsSay words what a result does at some points of the curve and
// what it found, for a failure message.
func mafReadingsSay(m *Proposal, points ...int) string {
	var b strings.Builder
	for _, p := range points {
		ev := m.Maps[0].Evidence[0][p]
		fmt.Fprintf(&b, "\n  point %d: change %+.2f %%, weight %.0f, mean %+.2f %%, hold %q", p, changed(m, 0, p), ev.Weight, ev.Mean, ev.Hold)
	}
	for _, f := range m.Findings {
		fmt.Fprintf(&b, "\n  [%s] %s: %s", f.Severity, f.Title, f.Detail)
	}
	fmt.Fprintf(&b, "\n  used %d, left out %v", m.Samples.Used, m.Samples.Rejected)
	return b.String()
}

// mafReadingsReduces checks the control drive of a test: point is given
// less airflow there.
func mafReadingsReduces(t *testing.T, m *Proposal, point int) {
	t.Helper()
	if changed(m, 0, point) > -1 {
		t.Fatalf("the control drive does not reduce point %d:%s", point, mafReadingsSay(m, point))
	}
}

// A pull reads rich on MAF point 40, which asks for less airflow there. On
// one of its polls the MAF voltage is beyond the top of the scale, and the
// controller reads lambda 1.20 against 0.80 commanded at that moment. The
// reading is leaner than Ignore trims beyond, and which points of the curve
// it falls on is not known, so it may fall on point 40: point 40 keeps its
// airflow, and the reason it gives is that reading. User guide, "MAF sensor
// calibration": a reading leaner than Ignore trims beyond "is not dropped:
// the points of the curve it falls on lose no airflow"; where a poll cannot
// be placed on the MAF scale ("no MAF reading, or one beyond the ends of
// the scale"), the report "says that the position is unresolved".
func TestAVeryLeanReadingBeyondTheEndOfTheMAFScaleKeepsEveryPointsAirflow(t *testing.T) {
	_, cal := synth(t)
	scale := cal.Table(model.MAFScale)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}}
	mafReadingsReduces(t, mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions()), 40)

	plan.edits = map[int]func(*mafReadingsPoll){800: func(p *mafReadingsPoll) { p.volts = scale.X[len(scale.X)-1] + 0.1 }}
	plan.lines = map[int][]string{800: {"1.200"}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	const why = "lean wideband reading without a calibrated airflow position"
	if changed(m, 0, 40) != 0 || m.Maps[0].Evidence[0][40].Hold != why {
		t.Fatalf("point 40 must keep its airflow, held by %q:%s", why, mafReadingsSay(m, 40))
	}
}

// A pull reads rich on MAF point 40, and between two of its polls, in
// steady running, the controller reads lambda 1.20 against 0.80 commanded
// once. Point 40 keeps its airflow, and the serious warning gives the
// reading and counts point 40 among the points kept because of it. User
// guide, "MAF sensor calibration": a reading leaner than Ignore trims
// beyond "is not dropped: the points of the curve it falls on lose no
// airflow, and a warning gives the reading (lambda measured against
// commanded, and where)". How many points it kept is said by the warning
// itself, not by the user guide: "no airflow is taken out at the points of
// the curve they fall on (N kept as they are because of this)".
func TestAVeryLeanReadingBetweenTwoPollsIsCountedAmongThePointsItKept(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}, lines: map[int][]string{801: {"1.200"}}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	text := findingText(m, "Wideband read very lean in power mode")
	if changed(m, 0, 40) != 0 || !strings.Contains(text, "lambda 1.20 against 0.80 commanded") || !strings.Contains(text, "(1 kept as they are because of this)") {
		t.Fatalf("point 40 must keep its airflow and the warning must count it:%s", mafReadingsSay(m, 40))
	}
}

// A pull reads rich on MAF point 40. Between two of its polls, in steady
// running, the controller reads lambda 1.20 against 0.80 commanded once:
// leaner than Ignore trims beyond. Both polls are in power mode with a
// logged command, and it is 50 % lean against both: it says the same
// against both, so it is judged against the nearer poll, and that poll is a
// power-mode sample that reads leaner than the outlier limit: it sizes
// nothing, and the result lists it under why the rest were left out, as
// "power mode, leaner than the limit for trims". User guide, "MAF sensor
// calibration": a reading between two polls "is judged against the nearer
// poll only where it says the same against both", and one leaner than
// Ignore trims beyond "is too far out to size a correction"; safety and
// limits, "MAF calibration": power-mode samples that read leaner than the
// outlier limit "size nothing". The program leaves the farther poll out as
// well; nothing in the documents asks for that, so the test asks only that
// at least one poll is left out for this reason.
func TestPollsBesideAReadingBeyondIgnoreTrimsBeyondSizeNothing(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}}
	base := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	plan.lines = map[int][]string{801: {"1.200"}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	const why = "power mode, leaner than the limit for trims"
	if m.Samples.Rejected[why] <= base.Samples.Rejected[why] || m.Samples.Used >= base.Samples.Used {
		t.Fatalf("the poll the reading is judged against must be left out as %q (without it: used %d, left out %v):%s", why, base.Samples.Used, base.Samples.Rejected, mafReadingsSay(m, 40))
	}
}

// A pull reads rich on MAF point 40. One of its polls has a reading of its
// own, lambda 0.760, and the controller wrote the same reading once more
// with that time, on a row whose time is an assumption. Rows written with
// the same time are one moment, so the poll is judged by that reading as
// well: it sizes nothing, it is left out as "time of the row assumed, not
// read from the log", and to the rules that hold a change it lacks a
// wideband reading, so point 40 keeps its airflow. User guide, "Which logs
// work", the time of some rows is an assumption: the readings a row is
// judged by include "the readings of the rows written with the same time as
// its own row", and of such a reading "The airflow and fuelling analyses
// size nothing from it and count the sample as above; to the rules that
// hold a change ("The readings on a row") the row lacks a wideband
// reading"; "MAF sensor calibration": a row whose time is an assumption
// sizes nothing, nor does a wideband reading moved onto another row from
// such a row.
func TestAPollSharingItsTimeWithAReadingWhoseTimeIsAnAssumptionSizesNothing(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}}
	base := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	mafReadingsReduces(t, base, 40)

	plan.lines, plan.untimed = map[int][]string{800: {"0.760", "0.760"}}, map[int]int{800: 1}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	const left, why = "time of the row assumed, not read from the log", "qualified wideband or logged commanded lambda is missing or implausible"
	if m.Samples.Rejected[left] != base.Samples.Rejected[left]+1 || m.Samples.Used != base.Samples.Used-1 ||
		changed(m, 0, 40) != 0 || m.Maps[0].Evidence[0][40].Hold != why {
		t.Fatalf("the poll must be left out as %q and point 40 held by %q (without the second reading: used %d, left out %v):%s", left, why, base.Samples.Used, base.Samples.Rejected, mafReadingsSay(m, 40))
	}
}

// One pull reads rich on MAF point 44, which asks for less airflow there.
// A later pull runs on point 40 and ends on point 44: its last poll on
// point 40 is in steady power mode, the next one, on point 44, is in the
// last 0.3 s of power mode. The controller reads lambda 0.88 against 0.80
// commanded (10 % lean) at the moment of the poll on point 44, a short lean
// moment in those 0.3 s, which is left out: point 44 still loses airflow.
// Then the controller reads lambda 0.88 once more, between the two polls.
// Both polls are in power mode with a logged command, and it is 10 % lean
// against both: it says the same against both, so it is judged against the
// nearer one, the poll on point 40 in steady power mode. But the airflow
// went from one point to the other between the two polls, so the reading
// may lie on either, and point 44 keeps its airflow too, with that as its
// reason. User guide, "MAF sensor calibration": a reading between two polls
// "is judged against the nearer poll only where it says the same against
// both"; "One qualified lean reading among rich ones can hold a reduction",
// and the report on such a reading: "When the two ECU polls around it give
// different MAF voltages, it shows both"; safety and limits, "Which oxygen
// reading counts": a verified reading between two polls "can hold a
// reduction even where neither poll holds that reading".
func TestALeanReadingBetweenPollsOnTwoPointsKeepsTheAirflowOfBoth(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{5, 15, 44}, {20, 29.6, 40}, {29.6, 30, 44}},
		lines: map[int][]string{948: {"0.880"}}}
	mafReadingsReduces(t, mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions()), 44)

	plan.lines[945] = []string{"0.880"}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	const why = "wideband peak between different ECU operating points"
	if changed(m, 0, 44) != 0 || m.Maps[0].Evidence[0][44].Hold != why {
		t.Fatalf("point 44 must keep its airflow, held by %q:%s", why, mafReadingsSay(m, 40, 44))
	}
}

// mafReadingsEdgeRun is a drive with a pull that reads rich on MAF point
// 40, and later a burst of power mode half a second long on that point:
// five polls, each of them in the first or the last 0.3 s of power mode.
// With lean set, the controller reads lambda 0.864 against 0.80 commanded
// (8 % lean) on every reading of the burst, and lambda 1.20 once between
// each two of its polls.
func mafReadingsEdgeRun(t *testing.T, cal *model.Cal, lean bool) *logdata.Log {
	t.Helper()
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{5, 15, 40}, {20, 20.53, 40}}, lines: map[int][]string{}}
	for tick := 640; lean && tick <= 656; tick++ {
		plan.lines[tick] = []string{"0.864"}
		if tick%4 == 1 && tick < 656 {
			plan.lines[tick] = []string{"1.200"}
		}
	}
	return plan.log(t, cal)
}

// The controller reads more than 4 % lean for half a second at a stretch on
// a burst of power mode whose polls all lie in its first or last 0.3 s, and
// between them. Each reading beyond Ignore trims beyond among them is a
// moment in those 0.3 s, which by itself is left out. Point 40, which a rich
// pull elsewhere asks to lose airflow, keeps its airflow because of the
// stretch, and the warning says so. User guide, "MAF sensor calibration":
// "More than 4 % leaner than commanded for half a second or more at a
// stretch, on samples of either kind: the points of the curve those samples
// fall on lose no airflow, whatever their other samples average", named as
// a warning where that kept a point from losing airflow; safety and limits,
// "Which oxygen reading counts": a verified wideband's readings count each
// at its own time.
func TestALeanStretchAtBothEndsOfPowerModeKeepsItsPointsAirflow(t *testing.T) {
	_, cal := synth(t)
	mafReadingsReduces(t, mafReadingsMAF(t, cal, mafReadingsEdgeRun(t, cal, false), DefaultMAFOptions()), 40)
	m := mafReadingsMAF(t, cal, mafReadingsEdgeRun(t, cal, true), DefaultMAFOptions())
	if changed(m, 0, 40) != 0 || !strings.Contains(findingText(m, "Wideband read lean in power mode for a while"), "1 of them were kept as they are because of this") {
		t.Fatalf("point 40 must keep its airflow, and the warning must say so:%s", mafReadingsSay(m, 40))
	}
}

// The same lean stretch: none of its readings lies on a poll that can size a
// correction, as all of them are in the first or last 0.3 s of power mode,
// and the result says that of every one of them. User guide, "MAF sensor
// calibration": a correction is sized only from samples with "power mode
// neither just entered nor about to end (0.3 s either way)", and "Other
// power-mode samples size nothing, but a lean wideband on them still
// counts". How many of the lean observations were on rows that could not
// size a correction is said by the warning itself, not by the user guide:
// "N observations were associated with rows that could not size a
// correction".
func TestALeanStretchAtBothEndsOfPowerModeIsCountedAsUnsized(t *testing.T) {
	_, cal := synth(t)
	m := mafReadingsMAF(t, cal, mafReadingsEdgeRun(t, cal, true), DefaultMAFOptions())
	text := findingText(m, "Wideband read lean in power mode for a while")
	samples := regexp.MustCompile(`^On (\d+) power-mode sample\(s\)`).FindStringSubmatch(text)
	unsized := regexp.MustCompile(` (\d+) observations were associated with rows that could not size a correction\.`).FindStringSubmatch(text)
	if samples == nil || unsized == nil || samples[1] == "0" || unsized[1] != samples[1] {
		t.Fatalf("every lean reading of the stretch must be counted as one that sizes nothing:%s", mafReadingsSay(m, 40))
	}
}

// The log ends in a pull on MAF point 40 that the controller, read with a
// delay of 0.25 s, reads 8 % lean (lambda 0.864 against 0.80) for its last
// second. The last poll lies on point 44, which an earlier pull that reads
// rich asks to lose airflow. That poll ends before its delayed reading
// could arrive, and no controller reading lies on it after the delay; the
// last reading of the log is the one it is judged by, and it is lean, as
// part of the stretch. Point 44 keeps its airflow. User guide, "MAF sensor
// calibration": more than 4 % lean for half a second or more at a stretch,
// on samples of either kind, keeps the airflow of the points those samples
// fall on; the last rows of a recording are held only by what they show.
func TestALeanStretchKeepsTheAirflowOfTheLastPollOfTheLog(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, delay: 0.25, pulls: []mafReadingsPull{{5, 15, 44}, {36, 40, 40}},
		edits: map[int]func(*mafReadingsPoll){1276: func(p *mafReadingsPoll) { p.volts = cal.Table(model.MAFScale).X[44] }}}
	mafReadingsReduces(t, mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions()), 44)

	plan.lines = map[int][]string{}
	for tick := 1248; tick < 1280; tick++ {
		plan.lines[tick] = []string{"0.864"}
	}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	if changed(m, 0, 44) != 0 {
		t.Fatalf("point 44 must keep its airflow:%s", mafReadingsSay(m, 40, 44))
	}
}

// A pull reads rich on MAF point 40, with Ignore trims beyond set to 10 %.
// Its polls have a long-term trim of 0, except one with +8 %. Between that
// one and the poll before it the controller reads lambda 0.824 against 0.80
// commanded at both: 3 % lean, not more than 4 % leaner than either, and
// beyond Ignore trims beyond only against the poll with the trim (worked
// out with the trim taken out, 11 %). The reading says different things
// against the two polls: it is judged against neither, the points of both
// lose no airflow, and the warning counts it. User guide, "MAF sensor
// calibration": a reading between two polls is judged against the nearer
// one only where it says the same against both, among other things, "where
// it is not more than 4 % leaner than either, whether it is beyond Ignore
// trims beyond"; one beyond Ignore trims beyond against a poll in power
// mode keeps the points of both polls, and "Wideband peak between different
// ECU operating conditions" counts it.
func TestAReadingBeyondIgnoreTrimsBeyondAgainstOnePollOnlyIsJudgedAgainstNeither(t *testing.T) {
	_, cal := synth(t)
	opt := DefaultMAFOptions()
	opt.MaxTrim = 10
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}},
		edits: map[int]func(*mafReadingsPoll){804: func(p *mafReadingsPoll) { p.ltft = 8 }}}
	mafReadingsReduces(t, mafReadingsMAF(t, cal, plan.log(t, cal), opt), 40)

	plan.lines = map[int][]string{801: {"0.824"}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), opt)
	text := findingText(m, "Wideband peak between different ECU operating conditions")
	const why = "wideband peak between different ECU operating points"
	if !strings.HasPrefix(text, "On 1 controller reading(s),") || !strings.Contains(text, "lambda 0.82") ||
		changed(m, 0, 40) != 0 || m.Maps[0].Evidence[0][40].Hold != why {
		t.Fatalf("the reading must be counted in the warning and keep point 40, held by %q:%s", why, mafReadingsSay(m, 40))
	}
}

// A pull reads rich on MAF point 40. Between two of its polls the
// controller reads lambda 0.864 against 0.80 commanded once, on a row whose
// time is an assumption. Point 40 keeps its airflow, and the note that
// counts lean readings of unknown duration names it, with its time an
// assumption; it is not reported as one isolated reading. User guide, "MAF
// sensor calibration": "Where there are several such readings, or lean
// readings whose time is an assumption, however many in a row, one note
// counts them, says how many of them have a time that is an assumption,
// and quotes the leanest."
func TestALeanReadingWhoseTimeIsAnAssumptionIsCountedInTheNoteOnUnknownDurations(t *testing.T) {
	_, cal := synth(t)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 30, 40}}, lines: map[int][]string{801: {"0.864"}}, untimed: map[int]int{801: 0}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	text := findingText(m, "Wideband readings of unknown duration at held MAF breakpoints")
	if changed(m, 0, 40) != 0 || findingText(m, "Isolated wideband reading at a held MAF breakpoint") != "" ||
		!strings.HasPrefix(text, "On 1 controller reading(s)") || !strings.Contains(text, ": 1 of them on rows whose time is an assumption") {
		t.Fatalf("the reading must be counted as one whose time is an assumption:%s", mafReadingsSay(m, 40))
	}
}

// A pull reads rich on MAF point 40 and ends on point 44, on which nothing
// asks for less airflow. Between its last poll on point 40, in steady power
// mode, and the first on point 44 the controller reads lambda 0.864 against
// 0.80 commanded once. Point 40 keeps its airflow because of it, and the
// MAF report identifies the reading, with the MAF voltages of both polls.
// User guide, "MAF sensor calibration": "If an isolated, moderately lean
// reading holds a MAF decrease supported by the other samples, the MAF
// report identifies the peak and its unknown duration. When the two ECU
// polls around it give different MAF voltages, it shows both".
func TestAnIsolatedLeanReadingThatHoldsOnePointOfTwoIsReported(t *testing.T) {
	_, cal := synth(t)
	scale := cal.Table(model.MAFScale)
	plan := mafReadingsPlan{secs: 40, pulls: []mafReadingsPull{{20, 29.6, 40}, {29.6, 30, 44}}, lines: map[int][]string{945: {"0.864"}}}
	m := mafReadingsMAF(t, cal, plan.log(t, cal), DefaultMAFOptions())
	text := findingText(m, "Isolated wideband reading at a held MAF breakpoint")
	between := fmt.Sprintf("between ECU samples at %.2f and %.2f V", scale.X[40], scale.X[44])
	if changed(m, 0, 40) != 0 || !strings.Contains(text, "lambda 0.86 against 0.80 commanded") || !strings.Contains(text, between) {
		t.Fatalf("point 40 must keep its airflow and the report must give the reading %s:%s", between, mafReadingsSay(m, 40, 44))
	}
}
