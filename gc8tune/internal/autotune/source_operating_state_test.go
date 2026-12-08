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

// stateChangePoll is what one ECU poll of a pull writes in the fields of
// engine speed, load, throttle and the commanded lambda, as it stands in
// the file; "" leaves the field empty.
type stateChangePoll struct{ rpm, load, tps, target string }

// stateChangeCapture writes a log of an ECU and a verified wideband
// controller merged by time: hz controller ticks a second and an ECU poll
// every `every` ticks. Before start and after end seconds the engine
// cruises in closed loop at 2500 rpm; between them it is on a pull, and
// poll(n) gives the fields of ECU poll n (the one at tick n*every). The
// controller's reading at a tick shows the engine delay seconds earlier:
// mixture(tick) is what it read of the engine at that tick of the
// engine's clock, "" for no reading. With noCommand the cruise polls log no
// commanded mixture either. provenance, if set, writes a Row time
// provenance column. The log is read with the wideband's delay set to
// delay.
type stateChangeCapture struct {
	hz, every        int
	secs, start, end float64
	delay            float64
	noCommand        bool
	poll             func(n int) stateChangePoll
	mixture          func(tick int) string
	provenance       func(tick int) string
}

// pulling says whether the engine is on the pull at a tick of its clock.
func (c stateChangeCapture) pulling(tick int) bool {
	ts := float64(tick) / float64(c.hz)
	return ts >= c.start && ts < c.end
}

func (c stateChangeCapture) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	scale := cal.Table(model.MAFScale)
	lag := int(math.Round(c.delay * float64(c.hz)))
	cruise := "1.000"
	if c.noCommand {
		cruise = ""
	}
	header := "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)"
	if c.provenance != nil {
		header += ",Row time provenance"
	}
	var csv strings.Builder
	fmt.Fprintln(&csv, header)
	for tick := 0; tick < int(c.secs*float64(c.hz)); tick++ {
		engine := strings.Repeat(",", 8)
		if tick%c.every == 0 {
			if c.pulling(tick) {
				p := c.poll(tick / c.every)
				engine = fmt.Sprintf("%s,%s,%s,90,%.5f,%s,0,0,0.88", p.rpm, p.load, p.tps, scale.X[40], p.target)
			} else {
				engine = fmt.Sprintf("2500,0.80000,15,90,%.5f,%s,0,%.2f,0.45", scale.X[20], cruise, .5*math.Sin(float64(tick)))
			}
		}
		line := fmt.Sprintf("%.5f,%s,%s", float64(tick)/float64(c.hz), engine, c.mixture(tick-lag))
		if c.provenance != nil {
			line += "," + c.provenance(tick)
		}
		fmt.Fprintln(&csv, line)
	}
	l, err := logdata.ParseCSV("state-change.csv", []byte(csv.String()), logdata.Options{})
	if err != nil || l.TimeEstimated {
		t.Fatalf("expected a measured clock: %v", err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), c.delay)
}

// stateChangeLeanTitles are the findings that give a lean reading a lean
// percentage, or a duration, against a command.
var stateChangeLeanTitles = []string{
	"Leaner than commanded under load",
	"Lean under load, commanded mixture not logged",
	"Wideband read very lean in power mode",
	"Wideband read very lean for a moment in power mode",
}

// A controller at 32 Hz and the ECU at 8 Hz, the wideband 0.25 s late: one
// reading lies between two polls of a steady pull in power mode, nearer the
// second (poll 120, at 15 s). The two polls are in different engine states,
// and the reading is more than 4 % leaner than the command of each. User
// guide, "Fuelling check": a reading between two ECU polls is judged
// against the nearer poll only where both polls are in the same state (in
// power mode or not, or not showing it; at 400 rpm or more or not; at a
// load of 1.2 g/rev or more or not; with a logged command or without); any
// other such reading is judged against neither, and where it is more than
// 4 % leaner than the command of a poll at 400 rpm or more in power mode,
// outside the first and last 0.3 s of power mode, the report counts it
// under "Wideband reading at a change of operating state", without a lean
// percentage or a duration, and no fuel is taken out of the cells of either
// poll. Judged against the second poll alone, the reading would be a lean
// finding with a percentage where that poll lacks only the command, and
// would be lost in the other cases: below 1.2 g/rev or 400 rpm it is not
// judged, and at 1.25 g/rev the step in load is a change of airflow, in
// which one lean reading does not count.
func TestAReadingBetweenPollsInDifferentEngineStatesIsJudgedAgainstNeither(t *testing.T) {
	_, cal := synth(t)
	const row, col = 8, 11
	fb := cal.Table(model.FuelBase)
	rpm, load := fmt.Sprintf("%.0f", fb.Y[row]), fmt.Sprintf("%.5f", fb.X[col])
	steady := stateChangePoll{rpm, load, "100", "0.800"}
	for _, tc := range []struct {
		name      string
		second    stateChangePoll // poll 120; every other poll of the pull is steady
		noCommand bool
		lambda    string
	}{
		{"the second poll below 1.2 g/rev", stateChangePoll{rpm, "1.00000", "100", "0.800"}, false, "0.880"},
		{"the second poll below 400 rpm", stateChangePoll{"0", load, "100", "0.800"}, false, "0.880"},
		{"the second poll without the commanded mixture", stateChangePoll{rpm, load, "100", ""}, false, "1.060"},
		// Without the commanded mixture in the log the throttle and the
		// load tell power mode: 1.25 g/rev is under the tune's threshold
		// for it (1.30 g/rev) with the throttle above its own, so the
		// second poll does not show whether it is in power mode.
		{"the second poll not showing power mode", stateChangePoll{rpm, "1.25000", "100", ""}, true, "1.060"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const between = 479 // engine tick of the reading: poll 119 is at 476, poll 120 at 480
			c := stateChangeCapture{hz: 32, every: 4, secs: 30, start: 5, end: 25, delay: .25, noCommand: tc.noCommand,
				poll: func(n int) stateChangePoll {
					if n == 120 {
						return tc.second
					}
					if tc.noCommand {
						return stateChangePoll{rpm, load, "100", ""}
					}
					return steady
				}}
			c.mixture = func(tick int) string {
				switch {
				case tick == between:
					return tc.lambda
				case c.pulling(tick):
					// 5 % richer than commanded: where every poll logs the
					// command, the cell would lose fuel without the reading
					// between the two polls.
					return "0.760"
				}
				return "1.000"
			}
			f, _ := fuelAndMAF(t, cal, c.log(t, cal))
			lam := "lambda " + tc.lambda[:4]
			stamp := fmt.Sprintf("controller time %.7g s", float64(between+8)/32)
			got := findingText(f, "Wideband reading at a change of operating state")
			if !strings.HasPrefix(got, "1 controller reading(s)") || !strings.Contains(got, lam) || !strings.Contains(got, stamp) {
				t.Errorf("want the one reading, %s and its %s under the change of operating state, got %q", lam, stamp, got)
			}
			for _, title := range stateChangeLeanTitles {
				if text := findingText(f, title); strings.Contains(text, lam) {
					t.Errorf("the reading was judged against a poll: %q: %s", title, text)
				}
			}
			if c := changed(f, row, col); c < 0 {
				t.Errorf("fuel cell [%d %d] changed by %+.1f %% next to the reading", row, col, c)
			}
		})
	}
}

// A controller at 4 Hz and the ECU at 8 Hz, the wideband 0.25 s late: two
// lean readings 0.25 s apart in a steady pull in power mode, and between
// them an ECU poll without a reading of its own. User guide, "Fuelling
// check": lean controller readings that follow one another are reported
// with how long they lasted at the controller's sampling resolution; a
// pause ends the count, and so do an ECU poll whose time is an assumption
// and a change of the engine's state between two ECU polls (here: with a
// logged command or without). With an ordinary poll between them (the
// control) the two readings are half a second of lean mixture. Where the
// poll between them logs no command, they are two readings of unknown
// duration, each counted by itself in steady running. Where its time is an
// assumption, only the first counts: the second lies on the first row
// after that poll, where the time since throttle and airflow last changed
// is zero (user guide, "Which logs work"), so it counts neither by itself
// nor as part of a stretch of half a second.
func TestALeanCountEndsAtAChangeOfEngineStateBetweenTwoReadings(t *testing.T) {
	_, cal := synth(t)
	const row, col = 8, 11
	fb := cal.Table(model.FuelBase)
	rpm, load := fmt.Sprintf("%.0f", fb.Y[row]), fmt.Sprintf("%.5f", fb.X[col])
	steady := stateChangePoll{rpm, load, "100", "0.800"}
	const between = 121 // engine tick of the poll between the two readings (15.125 s)
	for _, tc := range []struct {
		name    string
		poll    stateChangePoll // the poll between the two readings
		assumed bool            // its time is an assumption
		want    string
	}{
		{"an ordinary poll", steady, false, "For 0.5 s under load the wideband read"},
		{"a poll without the commanded mixture", stateChangePoll{rpm, load, "100", ""}, false, "On 2 controller reading(s) under load,"},
		{"a poll whose time is an assumption", steady, true, "On 1 controller reading(s) under load,"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := stateChangeCapture{hz: 8, every: 1, secs: 30, start: 5, end: 25, delay: .25,
				poll: func(n int) stateChangePoll {
					if n == between {
						return tc.poll
					}
					return steady
				}}
			c.mixture = func(tick int) string {
				switch {
				case tick%2 != 0:
					return "" // the controller reads on every other row
				case tick == between-1 || tick == between+1:
					return "0.880"
				case c.pulling(tick):
					return "0.760"
				}
				return "1.000"
			}
			if tc.assumed {
				c.provenance = func(tick int) string {
					if tick == between {
						return "1"
					}
					return "0"
				}
			}
			f, _ := fuelAndMAF(t, cal, c.log(t, cal))
			got := findingText(f, "Leaner than commanded under load")
			if !strings.HasPrefix(got, tc.want) || !strings.Contains(got, "lambda 0.88") {
				t.Errorf("want %q, got %q", tc.want, got)
			}
			if timed := strings.HasPrefix(tc.want, "For "); timed == strings.Contains(got, "Dwell is unknown") {
				t.Errorf("measured duration %v, but the finding reads %q", timed, got)
			}
		})
	}
}

// The tune holds a power-mode target leaner than stoichiometric, lambda
// 1.10, at 800 rpm and 1.24 g/rev, and the log holds no commanded mixture.
// The engine runs steadily at 4000 rpm and 1.24 g/rev with the throttle
// open: above 1.2 g/rev, but under the tune's load threshold for power
// mode (1.30 g/rev) with the throttle above its own, so no poll shows
// whether the engine is in power mode. One poll logs no engine speed, and
// a reading of 1.06 lies between it and the poll before. Safety and
// limits, "What the analyses assume", Fuelling check: without the
// commanded mixture a reading is compared with the leanest mixture the
// ECU can have commanded, which is stoichiometric unless one of the tune's
// power-mode targets is leaner still. At 4000 rpm and 1.24 g/rev that is
// stoichiometric, and the reading is lean against it; at 1.24 g/rev and an
// engine speed that is not logged it can be the 1.10 at 800 rpm, and the
// reading is not lean against it. User guide, "Fuelling check": a reading
// between two ECU polls is judged against the nearer poll only where it
// says the same against the command of each; any other is judged against
// neither, and where it is more than 4 % leaner than the command of a
// poll at 400 rpm or more that does not show whether it is in power mode,
// it is counted under "Wideband reading at a change of operating state".
// With a tune whose power-mode targets are all richer than stoichiometric
// the reading is lean against both, so it is judged against the nearer
// poll and is a lean finding. The polls are in the same state either way:
// none shows whether the engine is in power mode, and none is below
// 400 rpm.
func TestAReadingBesideARowWithoutEngineSpeedIsJudgedAgainstTheLeanestTargetOfTheTune(t *testing.T) {
	const row, col = 8, 6 // 4000 rpm, 1.24 g/rev
	for _, leaner := range []bool{false, true} {
		t.Run(fmt.Sprintf("a target leaner than stoichiometric %v", leaner), func(t *testing.T) {
			f, cal := synth(t)
			if leaner {
				setCell(t, f, model.PEInitial, 0, col, 1.10)
				cal = model.Bind(f)
			}
			fb := cal.Table(model.FuelBase)
			rpm, load := fmt.Sprintf("%.0f", fb.Y[row]), fmt.Sprintf("%.5f", fb.X[col])
			if v, ok := cal.LeanestCommanded(fb.Y[row], fb.X[col]); !ok || v != 1 {
				t.Fatalf("leanest command at the pull: %v, %v", v, ok)
			}
			if s := cal.PE(fb.Y[row], fb.X[col], 100); s != model.PEMaybe || fb.X[col] < DefaultFuelOptions().HighLoad {
				t.Fatalf("the polls show whether the engine is in power mode (%v), or lie below 1.2 g/rev (%v)", s, fb.X[col])
			}
			const between = 477 // engine tick of the reading: polls at 476 and 484, the one at 480 without engine speed
			c := stateChangeCapture{hz: 32, every: 4, secs: 30, start: 5, end: 25, delay: .25, noCommand: true,
				poll: func(n int) stateChangePoll {
					if n == 120 {
						return stateChangePoll{"", load, "100", ""}
					}
					return stateChangePoll{rpm, load, "100", ""}
				}}
			c.mixture = func(tick int) string {
				switch {
				case tick == between:
					return "1.060"
				case c.pulling(tick):
					return "0.800"
				}
				return "1.000"
			}
			p, _ := fuelAndMAF(t, cal, c.log(t, cal))
			ambiguous := findingText(p, "Wideband reading at a change of operating state")
			lean := findingText(p, "Lean under load, commanded mixture not logged")
			if leaner {
				if !strings.HasPrefix(ambiguous, "1 controller reading(s)") || !strings.Contains(ambiguous, "lambda 1.06") {
					t.Errorf("want the reading under the change of operating state, got %q", ambiguous)
				}
				if strings.Contains(lean, "lambda 1.06") {
					t.Errorf("the reading was judged against a poll: %s", lean)
				}
				return
			}
			if ambiguous != "" || !strings.Contains(lean, "lambda 1.06") {
				t.Errorf("want the reading judged against the nearer poll, got %q and %q", ambiguous, lean)
			}
		})
	}
}

// stateChangeTuneWithInf binds the simulated tune with the text inf in
// place of the number in row r, column c of map id, as a published tune
// holds it in two cells.
func stateChangeTuneWithInf(t *testing.T, id string, r, c int) *model.Cal {
	t.Helper()
	f, _ := synth(t)
	m := f.Map(id)
	row := make([]string, m.Cols())
	for k := range row {
		row[k] = m.Text(r, k)
	}
	old := `"` + strings.Join(row, tune.Separator) + `"`
	row[c] = "inf"
	// The file writes a map's rows one to a line, after the line that
	// opens its data list and before the line with its id.
	data := string(f.Bytes())
	end := strings.Index(data, `"id": "`+id+`"`)
	if end < 0 {
		t.Fatalf("no map %s in the tune", id)
	}
	lines := strings.Split(data[:end], "\n")
	open := -1
	for k, line := range lines {
		if strings.Contains(line, `"data": [`) {
			open = k
		}
	}
	if open < 0 || open+1+r >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[open+1+r]), old) {
		t.Fatalf("row %d of %s not found in the tune", r, id)
	}
	lines[open+1+r] = strings.Replace(lines[open+1+r], old, `"`+strings.Join(row, tune.Separator)+`"`, 1)
	g, err := tune.Parse([]byte(strings.Join(lines, "\n") + data[end:]))
	if err != nil {
		t.Fatal(err)
	}
	if v := g.Map(id).Value(r, c); !math.IsInf(v, 1) {
		t.Fatalf("%s[%d][%d] holds %v", id, r, c, v)
	}
	return model.Bind(g)
}

// The tune's second power-mode target (pe_final) holds the text inf at
// 4400 rpm and 2.19 g/rev, and the log holds no commanded mixture. On a
// pull at 2.19 g/rev with the throttle moving on every poll, all polls are
// at 4000 rpm but one at 4400 rpm; three readings 8 % leaner than
// stoichiometric come before it and three after, 0.125 s apart, and a
// reading of 1.00 lies between it and the next poll, nearer to it. Safety
// and limits, "What the analyses assume", Fuelling check: without the
// commanded mixture a reading is compared with the leanest mixture the ECU
// can have commanded, stoichiometric unless one of the tune's power-mode
// targets is leaner still; at 4000 rpm that is stoichiometric, at 4400 rpm,
// where a target is inf, there is none to judge a reading by. User guide,
// "Fuelling check": a reading between two polls is judged against the
// nearer poll only where the reading says the same against the command of
// each, whether there is one to judge it by and whether it is more than
// 4 % leaner; while the throttle is moving, lean readings count where they
// last half a second or more at a stretch, and a reading that is not lean
// ends the count. The reading of 1.00 is not lean against the poll at
// 4000 rpm and has nothing to judge it by at the other, so it is judged
// against neither and ends the count: the lean readings make two stretches
// of less than half a second, which are not reported. Without that reading
// (the control) they are one stretch of more than half a second, which is.
func TestAReadingWithACommandToJudgeItByAtOnlyOneOfItsPollsEndsALeanCount(t *testing.T) {
	cal := stateChangeTuneWithInf(t, model.PEFinal, 9, 11)
	const row, col = 8, 11
	fb, pe := cal.Table(model.FuelBase), cal.Table(model.PEFinal)
	if fb.Y[row] != 4000 || pe.Y[9] != 4400 || pe.X[col] != fb.X[col] {
		t.Fatalf("the pull is not where the tune holds inf: %v %v %v %v", fb.Y[row], pe.Y[9], pe.X[col], fb.X[col])
	}
	if v, ok := cal.LeanestCommanded(4000, fb.X[col]); !ok || v != 1 {
		t.Fatalf("leanest command at 4000 rpm: %v, %v", v, ok)
	}
	load := fmt.Sprintf("%.5f", fb.X[col])
	const odd = 120 // the poll at 4400 rpm (engine tick 480, 15 s)
	for _, between := range []bool{true, false} {
		t.Run(fmt.Sprintf("a reading of 1.00 between the stretches %v", between), func(t *testing.T) {
			c := stateChangeCapture{hz: 32, every: 4, secs: 30, start: 5, end: 25, delay: .25, noCommand: true,
				poll: func(n int) stateChangePoll {
					// The throttle runs 60, 70, 80, 90 % over and over: it
					// moves faster than 15 %/s on every poll.
					tps := fmt.Sprint(60 + 10*(n%4))
					if n == odd {
						return stateChangePoll{"4400", load, tps, ""}
					}
					return stateChangePoll{"4000", load, tps, ""}
				}}
			c.mixture = func(tick int) string {
				switch {
				case tick == 4*odd+1 && between:
					return "1.000"
				case tick%4 != 0 || tick == 4*odd:
					return ""
				case tick >= 4*odd-12 && tick <= 4*odd+12:
					return "1.080"
				case c.pulling(tick):
					return "0.900"
				}
				return "1.000"
			}
			f, _ := fuelAndMAF(t, cal, c.log(t, cal))
			got := findingText(f, "Lean under load, commanded mixture not logged")
			if between && got != "" {
				t.Errorf("the lean count went on through the reading of 1.00: %s", got)
			}
			// Not lean against the one poll with a mixture to judge it by,
			// the reading of 1.00 is no reading at a change of state either.
			if text := findingText(f, "Wideband reading at a change of operating state"); text != "" {
				t.Errorf("the reading of 1.00 was counted as lean: %s", text)
			}
			if !between {
				var secs float64
				if _, err := fmt.Sscanf(got, "For %g s above", &secs); err != nil || secs < spellMin || !strings.Contains(got, "lambda 1.08") {
					t.Errorf("want the six lean readings as one stretch of half a second or more, got %q", got)
				}
			}
		})
	}
}
