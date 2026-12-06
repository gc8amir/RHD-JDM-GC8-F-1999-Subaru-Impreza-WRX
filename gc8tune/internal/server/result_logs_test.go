package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/sim"
)

// resultAnswer is what the program says about a result of an analysis: on
// its own, after a run, and when suggestions are accepted or refused.
type resultAnswer struct {
	View *struct {
		Run      int    `json:"run"`
		Rev      int    `json:"rev"`
		Pending  int    `json:"pending"`
		Applied  int    `json:"applied"`
		Outdated string `json:"outdated"`
		From     []struct {
			Name    string `json:"name"`
			Samples int    `json:"samples"`
			Now     string `json:"now"`
		} `json:"from"`
	} `json:"view"`
	Result struct {
		Changes []json.RawMessage `json:"changes"`
	} `json:"result"`
	Error string       `json:"error"`
	Stale bool         `json:"stale"`
	State *resultState `json:"state"`
}

type resultState struct {
	Draft *struct {
		Rev     int `json:"rev"`
		Changes int `json:"changes"`
	} `json:"draft"`
	Logs []struct {
		ID      int       `json:"id"`
		Name    string    `json:"name"`
		Samples int       `json:"samples"`
		Added   time.Time `json:"added"`
	} `json:"logs"`
	Proposals map[string]struct {
		Pending  int  `json:"pending"`
		Outdated bool `json:"outdated"`
	} `json:"proposals"`
}

// resultApp is an app with what the tests of results and their logs ask
// again and again.
type resultApp struct {
	*app
	folder string
}

func (r resultApp) state() resultState {
	r.t.Helper()
	var st resultState
	r.must("GET", "/api/state", nil, &st)
	return st
}

// log returns the id and the number of samples of the open log of that
// name, and whether there is one.
func (r resultApp) log(name string) (id, samples int, ok bool) {
	r.t.Helper()
	for _, l := range r.state().Logs {
		if l.Name == name {
			return l.ID, l.Samples, true
		}
	}
	return 0, 0, false
}

// opened waits until the watcher has opened the log of that name, or read
// it again so that it holds another number of samples than before, and
// returns its id and that number.
func (r resultApp) opened(name string, before int) (id, samples int) {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		id, n, ok := r.log(name)
		if ok && n != before {
			return id, n
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("in 5 s the watcher has not read %s (open: %v with %d samples, %d before)", name, ok, n, before)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r resultApp) run(module string, logs ...int) resultAnswer {
	r.t.Helper()
	var ans resultAnswer
	r.must("POST", "/api/autotune/run", map[string]any{"module": module, "logs": logs}, &ans)
	if ans.View == nil {
		r.t.Fatalf("%s: a run without a result", module)
	}
	return ans
}

func (r resultApp) result(module string) resultAnswer {
	r.t.Helper()
	var ans resultAnswer
	r.must("GET", "/api/autotune/proposal?module="+module, nil, &ans)
	if ans.View == nil {
		r.t.Fatalf("%s: no result", module)
	}
	return ans
}

// from says which logs the result was worked out from, as its view lists
// them: "name (samples; what became of it)", one after the other.
func (ans resultAnswer) from() string {
	var parts []string
	for _, f := range ans.View.From {
		parts = append(parts, fmt.Sprintf("%s (%d; %s)", f.Name, f.Samples, f.Now))
	}
	return strings.Join(parts, ", ")
}

// accept asks for every suggestion of the result that was shown, the way
// the screen does: with the number of the result and the revision of the
// draft the view carried.
func (r resultApp) accept(module string, shown resultAnswer) (int, resultAnswer) {
	r.t.Helper()
	var ans resultAnswer
	code := r.call("POST", "/api/autotune/apply", map[string]any{"module": module, "run": shown.View.Run, "rev": shown.View.Rev}, &ans)
	return code, ans
}

// refused checks that the program did not accept the suggestions of a
// result, said why in a way that names every one of the logs, and left the
// draft as it was.
func (r resultApp) refused(when, module string, names ...string) {
	r.t.Helper()
	shown := r.result(module)
	before := r.state()
	code, ans := r.accept(module, shown)
	if code != 409 || !ans.Stale {
		r.t.Errorf("%s: accepting the suggestions answered %d (stale: %v), want 409 and stale; %d change(s) made: %s", when, code, ans.Stale, len(ans.Result.Changes), ans.Error)
	}
	for _, name := range names {
		if !strings.Contains(ans.Error, name) {
			r.t.Errorf("%s: the refusal does not name %s: %q", when, name, ans.Error)
		}
	}
	if !strings.Contains(ans.Error, "Run the analysis again.") || !strings.HasSuffix(ans.Error, " Nothing was changed.") {
		r.t.Errorf("%s: the refusal should say what to do and that nothing was changed: %q", when, ans.Error)
	}
	after := r.state()
	if after.Draft.Changes != before.Draft.Changes || after.Draft.Rev != before.Draft.Rev {
		r.t.Errorf("%s: the draft was touched: %d change(s) at revision %d before, %d at revision %d after", when, before.Draft.Changes, before.Draft.Rev, after.Draft.Changes, after.Draft.Rev)
	}
}

// offAirflow is an engine whose airflow sensor reads 8 % more air than the
// tune takes its voltage for, at every voltage: the airflow analysis has
// something to suggest from a drive with it.
func offAirflow() sim.Truth {
	tr := sim.DefaultTruth()
	tr.Airflow = func(v float64) float64 { return sim.SynthAirflow(v) * 1.08 }
	return tr
}

// csvOf writes a log the way the program does and returns the whole text
// and the text of its first rows, as much as the given share.
func csvOf(t *testing.T, l *logdata.Log, share float64) (whole, part string) {
	t.Helper()
	var buf bytes.Buffer
	if err := logdata.WriteCSV(&buf, l); err != nil {
		t.Fatal(err)
	}
	whole = buf.String()
	lines := strings.SplitAfter(whole, "\n")
	return whole, strings.Join(lines[:1+int(float64(len(lines)-1)*share)], "")
}

// A result of an analysis is worked out from the logs as they are when it is
// run. A log file in the watched folder that changes afterwards (the program
// that writes it went on logging) is read again under the same entry, and
// every screen then shows the longer drive, while the result beside it was
// made from the shorter one: knock or a lean mixture in what was added is no
// part of it. The program used to go on accepting the suggestions of such a
// result. It now marks the result, says which log was read again, and
// accepts nothing of it until the analysis is run again.
func TestAResultIsNotAcceptedAfterALogItWasMadeFromWasReadAgain(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.folder = filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)

	// Two drives with the same airflow error in them: one comes from the
	// watched folder, at first with its first half only, the other is
	// opened by hand.
	cal := a.sv.s.current.Cal
	whole, half := csvOf(t, sim.NewEngine(cal, offAirflow(), 3).Drive("drive", sim.MixedDrive(2)), 0.5)
	other, _ := csvOf(t, sim.NewEngine(cal, offAirflow(), 4).Drive("other", sim.MixedDrive(2)), 1)
	appear(t, a.folder, "drive.csv", half)
	drive, short := a.opened("drive.csv", 0)
	a.must("POST", "/api/logs", []byte(other), nil)
	byHand, hand, ok := a.log("upload.bin")
	if !ok {
		t.Fatalf("the log opened by hand is not open: %+v", a.state().Logs)
	}

	// The airflow analysis is run on the drive of the folder, the ignition
	// analysis on the one opened by hand.
	maf := a.run("maf", drive)
	knock := a.run("knock", byHand)
	if maf.View.Pending < 5 {
		t.Fatalf("the airflow analysis suggests %d cell(s) from half a drive with an airflow error; the test needs suggestions", maf.View.Pending)
	}
	if maf.View.Outdated != "" || knock.View.Outdated != "" || maf.State.Proposals["maf"].Outdated {
		t.Fatalf("a result that was just worked out is marked: %q, %q, %+v", maf.View.Outdated, knock.View.Outdated, maf.State.Proposals)
	}
	// Each result names the logs it was worked out from, with the number
	// of samples they held: the ticks on the screen may be others by now.
	halfDrive := fmt.Sprintf("drive.csv (%d; ", short)
	wholeOther := fmt.Sprintf("upload.bin (%d; ", hand)
	if got, want := maf.from(), halfDrive+"open)"; got != want {
		t.Errorf("the airflow result says it was worked out from %q, want %q", got, want)
	}
	if got, want := knock.from(), wholeOther+"open)"; got != want {
		t.Errorf("the ignition result says it was worked out from %q, want %q", got, want)
	}

	// The file grows to the whole drive and the watcher reads it again.
	appear(t, a.folder, "drive.csv", whole)
	again, long := a.opened("drive.csv", short)
	if again != drive || long <= short {
		t.Fatalf("drive.csv should be read again under the same entry with more samples: entry %d with %d before, %d with %d now", drive, short, again, long)
	}
	got := a.result("maf")
	want := "drive.csv was read again from the log folder after this result was worked out. The result was worked out from the log as it was before, not as it is now, so its suggestions are no longer accepted. Run the analysis again."
	if got.View.Outdated != want {
		t.Errorf("the result made from the first half of drive.csv says\n  %q\nwant\n  %q", got.View.Outdated, want)
	}
	// The log is listed as it was when the analysis read it: with the
	// samples of the first half, not with those it holds now.
	if g, w := got.from(), halfDrive+"read again)"; g != w {
		t.Errorf("after drive.csv grew the airflow result says it was worked out from %q, want %q", g, w)
	}
	if got.View.Pending != maf.View.Pending || got.View.Run != maf.View.Run {
		t.Errorf("the result itself should stay as it was shown: %d waiting in result %d, %d in result %d before", got.View.Pending, got.View.Run, maf.View.Pending, maf.View.Run)
	}
	st := a.state()
	if !st.Proposals["maf"].Outdated {
		t.Errorf("the state does not say that the airflow result is out of date: %+v", st.Proposals)
	}
	a.refused("after drive.csv grew", "maf", "drive.csv")

	// The result that was made from the other log alone stands.
	if k := a.result("knock"); k.View.Outdated != "" || st.Proposals["knock"].Outdated || k.from() != wholeOther+"open)" {
		t.Errorf("the ignition result was made from the log opened by hand, which was not read again, and is marked: %q, %+v, worked out from %q", k.View.Outdated, st.Proposals, k.from())
	}
	if code, ans := a.accept("knock", a.result("knock")); code != 200 {
		t.Errorf("the suggestions of the ignition result were refused (%d): %s", code, ans.Error)
	}

	// A file that changes a second time is still named once.
	appear(t, a.folder, "drive.csv", half)
	a.opened("drive.csv", long)
	if got := a.result("maf").View.Outdated; got != want {
		t.Errorf("after drive.csv was read a third time the result says\n  %q\nwant\n  %q", got, want)
	}

	// Closing the log does not bring the result back: it was worked out
	// from a file as it was at one moment, and that stays so.
	a.must("POST", "/api/logs/remove", map[string]any{"id": drive}, nil)
	if got := a.result("maf"); got.View.Outdated != want || got.from() != halfDrive+"read again)" {
		t.Errorf("after drive.csv was closed the result says\n  %q\nwant\n  %q\nand that it was worked out from %q, want %q", got.View.Outdated, want, got.from(), halfDrive+"read again)")
	}
	a.refused("after drive.csv was closed", "maf", "drive.csv")

	// Run again, the analysis works from the logs as they are and its
	// suggestions are accepted. A log that is closed without having been
	// read again marks nothing: the result says what was in it.
	fresh := a.run("maf", byHand)
	if fresh.View.Outdated != "" || fresh.State.Proposals["maf"].Outdated || fresh.View.Pending < 5 {
		t.Fatalf("the analysis run again: marked %q (state: %+v), %d waiting", fresh.View.Outdated, fresh.State.Proposals, fresh.View.Pending)
	}
	a.must("POST", "/api/logs/remove", map[string]any{"id": byHand}, nil)
	if got := a.result("maf"); got.View.Outdated != "" || got.from() != wholeOther+"closed)" {
		t.Errorf("a log that was closed, not read again: the result is marked %q and says it was worked out from %q, want no mark and %q", got.View.Outdated, got.from(), wholeOther+"closed)")
	}
	code, ans := a.accept("maf", a.result("maf"))
	if code != 200 || len(ans.Result.Changes) < 5 {
		t.Errorf("the suggestions of the analysis that was run again: status %d, %d change(s): %s", code, len(ans.Result.Changes), ans.Error)
	}
}

// A result made from several logs names every one of them that was read
// again, whichever way that came about: the watcher read a file that had
// changed, or the file was opened again from the list of the folder. The
// logs are named in the order they were read again; the list of what the
// result was worked out from keeps the order they were analysed in, each
// with the samples it held then.
func TestAResultNamesEveryLogThatWasReadAgain(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.folder = filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	cal := a.sv.s.current.Cal
	// Four logs of four lengths: the first 30, 40, 50 and 60 % of a drive.
	names := []string{"one.csv", "two.csv", "three.csv", "four.csv"}
	whole := map[string]string{}
	ids := map[string]int{}
	short := map[string]int{}
	for i, name := range names {
		w, part := csvOf(t, sim.NewEngine(cal, offAirflow(), int64(10+i)).Drive(name, sim.MixedDrive(1)), 0.3+0.1*float64(i))
		whole[name] = w
		appear(t, a.folder, name, part)
		ids[name], short[name] = a.opened(name, 0)
	}
	if short["one.csv"] >= short["two.csv"] || short["two.csv"] >= short["three.csv"] || short["three.csv"] >= short["four.csv"] {
		t.Fatalf("the four logs should hold four numbers of samples: %v", short)
	}
	a.run("maf", ids["one.csv"], ids["two.csv"], ids["three.csv"], ids["four.csv"])

	const one = " was read again from the log folder after this result was worked out. The result was worked out from the log as it was before, not as it is now, so its suggestions are no longer accepted. Run the analysis again."
	const several = " were read again from the log folder after this result was worked out. The result was worked out from the logs as they were before, not as they are now, so its suggestions are no longer accepted. Run the analysis again."
	says := func(when, want string) {
		t.Helper()
		if got := a.result("maf").View.Outdated; got != want {
			t.Errorf("%s the result says\n  %q\nwant\n  %q", when, got, want)
		}
	}

	// The third log is opened again from the list of the folder, as it is.
	a.must("POST", "/api/watch/import", map[string]any{"name": "three.csv"}, nil)
	if id, _, _ := a.log("three.csv"); id != ids["three.csv"] {
		t.Fatalf("three.csv, opened again from the list of the folder, should keep its entry %d: it is %d now", ids["three.csv"], id)
	}
	says("after three.csv was opened again from the list of the folder", "three.csv"+one)
	// Then the second file grows, and then the first.
	appear(t, a.folder, "two.csv", whole["two.csv"])
	a.opened("two.csv", short["two.csv"])
	says("after two.csv grew as well", "three.csv and two.csv"+several)
	appear(t, a.folder, "one.csv", whole["one.csv"])
	a.opened("one.csv", short["one.csv"])
	says("after one.csv grew as well", "three.csv, two.csv and one.csv"+several)

	wantFrom := fmt.Sprintf("one.csv (%d; read again), two.csv (%d; read again), three.csv (%d; read again), four.csv (%d; open)", short["one.csv"], short["two.csv"], short["three.csv"], short["four.csv"])
	if g := a.result("maf").from(); g != wantFrom {
		t.Errorf("the result says it was worked out from\n  %q\nwant\n  %q", g, wantFrom)
	}
	a.refused("after three of four logs were read again", "maf", "one.csv", "two.csv", "three.csv")
}
