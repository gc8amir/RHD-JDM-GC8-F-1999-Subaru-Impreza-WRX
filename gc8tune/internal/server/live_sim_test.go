package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What a finished recording comes back as.
type recordResult struct {
	Log *struct {
		ID       int      `json:"id"`
		Name     string   `json:"name"`
		Source   string   `json:"source"`
		Samples  int      `json:"samples"`
		Warnings []string `json:"warnings"`
	} `json:"log"`
	Saved string    `json:"saved"`
	Note  string    `json:"note"`
	State testState `json:"state"`
}

// connectAndWait connects to a port and waits until values are being read.
func connectAndWait(t *testing.T, a *app, port string) {
	t.Helper()
	a.must("POST", "/api/live/connect", map[string]any{"port": port}, nil)
	waitForPolls(t, a, 2)
}

// waitForPolls waits for n more readings.
func waitForPolls(t *testing.T, a *app, n int) {
	t.Helper()
	var st struct {
		State string `json:"state"`
		Polls int    `json:"polls"`
		Error string `json:"error"`
	}
	a.must("GET", "/api/live/status", nil, &st)
	want := st.Polls + n
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		a.must("GET", "/api/live/status", nil, &st)
		if st.State == "on" && st.Polls >= want {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("live link: %+v", st)
}

// recordingFiles lists everything in the folder recordings are saved to.
func recordingFiles(a *app) []string {
	files, _ := filepath.Glob(filepath.Join(a.dir, "data", "logs", "*"))
	return files
}

// The simulated car gives made-up values. A recording of it is part of the
// demonstration: it says so, no file is written, and it goes when a tune of
// the owner's is opened, so that no analysis of that tune can read it.
func TestSimulatedCarRecordingIsDemonstrationData(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	connectAndWait(t, a, SimPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 6)
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	a.must("POST", "/api/live/disconnect", nil, nil)

	if rec.Log == nil || rec.Log.Samples < 3 {
		t.Fatalf("recording: %+v", rec.Log)
	}
	if rec.Log.Source != "demo" {
		t.Errorf("source %q, want the demonstration's", rec.Log.Source)
	}
	if !strings.Contains(rec.Log.Name, "simulated") || strings.HasPrefix(rec.Log.Name, "live_") {
		t.Errorf("the name %q does not say what the recording is", rec.Log.Name)
	}
	if len(rec.Log.Warnings) == 0 || !strings.Contains(rec.Log.Warnings[0], "simulated car") || !strings.Contains(rec.Log.Warnings[0], "made up") {
		t.Errorf("the first note on the log does not say that it is made up: %q", rec.Log.Warnings)
	}
	if rec.Saved != "" {
		t.Errorf("reported as saved to %q", rec.Saved)
	}
	if !strings.Contains(rec.Note, "not saved to a file") {
		t.Errorf("note for the owner: %q", rec.Note)
	}
	if files := recordingFiles(a); len(files) != 0 {
		t.Errorf("files written for a recording of the simulated car: %v", files)
	}

	// The owner opens a tune of their own.
	var st testState
	a.must("POST", "/api/tune?slot=current", plainTune(), &st)
	if st.Current == nil || st.Current.Demo {
		t.Fatalf("current: %+v", st.Current)
	}
	for _, l := range st.Logs {
		t.Errorf("the log %q of the simulated car is still open next to the owner's tune", l.Name)
	}
	for _, module := range []string{"maf", "knock", "boost", "fuel"} {
		if code, msg := a.errorOf("POST", "/api/autotune/run", map[string]any{"module": module}); code == 200 {
			t.Errorf("%s: the analysis of the owner's tune ran although no log of the owner's is open", module)
		} else if !strings.Contains(msg, "log") {
			t.Errorf("%s: refused with %q", module, msg)
		}
	}
}

// With a tune of the owner's open the simulated car is not recorded at all.
func TestSimulatedCarIsNotRecordedNextToAnOwnTune(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectAndWait(t, a, SimPort)
	code, msg := a.errorOf("POST", "/api/live/record", map[string]any{"on": true})
	if code != 422 || !strings.Contains(msg, "simulated car") || !strings.Contains(msg, "demonstration") {
		t.Fatalf("recording the simulated car next to an own tune: status %d, %q", code, msg)
	}
	var live struct {
		Recording bool `json:"recording"`
	}
	a.must("GET", "/api/live/status", nil, &live)
	if live.Recording {
		t.Error("a recording is running")
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 0 || len(recordingFiles(a)) != 0 {
		t.Errorf("logs %+v, files %v", st.Logs, recordingFiles(a))
	}
}

// A recording of the simulated car that is still running when the owner opens
// a tune of their own is dropped when it ends, whichever way it ends.
func TestSimulatedCarRecordingIsDroppedOnceAnOwnTuneIsOpen(t *testing.T) {
	for _, how := range []string{"stopped", "disconnected"} {
		t.Run(how, func(t *testing.T) {
			a := newApp(t)
			a.must("POST", "/api/demo", nil, nil)
			connectAndWait(t, a, SimPort)
			a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
			waitForPolls(t, a, 4)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			waitForPolls(t, a, 2)
			if how == "stopped" {
				var rec recordResult
				a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
				if rec.Log != nil {
					t.Errorf("the recording was kept as %q", rec.Log.Name)
				}
				if !strings.Contains(rec.Note, "not kept") || !strings.Contains(rec.Note, "simulated car") {
					t.Errorf("note for the owner: %q", rec.Note)
				}
				if len(rec.State.Logs) != 0 {
					t.Errorf("logs in the answer: %+v", rec.State.Logs)
				}
			}
			a.must("POST", "/api/live/disconnect", nil, nil)
			var st testState
			a.must("GET", "/api/state", nil, &st)
			if len(st.Logs) != 0 || len(recordingFiles(a)) != 0 {
				t.Errorf("logs %+v, files %v", st.Logs, recordingFiles(a))
			}
		})
	}
}

// With no tune open, a recording of the simulated car is kept as
// demonstration data and closed by the first tune of the owner's.
func TestSimulatedCarRecordingWithoutATune(t *testing.T) {
	a := newApp(t)
	connectAndWait(t, a, SimPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 4)
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	a.must("POST", "/api/live/disconnect", nil, nil)
	if rec.Log == nil || rec.Log.Source != "demo" || len(recordingFiles(a)) != 0 {
		t.Fatalf("recording %+v, files %v", rec.Log, recordingFiles(a))
	}
	var st testState
	a.must("POST", "/api/tune?slot=current", plainTune(), &st)
	if len(st.Logs) != 0 {
		t.Errorf("logs open next to the owner's tune: %+v", st.Logs)
	}
}

// A recording from the car is saved under its own name and carries no word
// about a simulation: the rules above are for the simulated car only.
func TestRecordingFromTheCarIsSavedAndKept(t *testing.T) {
	a := newAppWithCar(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectAndWait(t, a, testCarPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 4)
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	a.must("POST", "/api/live/disconnect", nil, nil)
	if rec.Log == nil || rec.Log.Source != "live" || !strings.HasPrefix(rec.Log.Name, "live_") {
		t.Fatalf("recording: %+v", rec.Log)
	}
	if rec.Saved == "" || rec.Note != "" {
		t.Errorf("saved %q, note %q", rec.Saved, rec.Note)
	}
	if _, err := os.Stat(rec.Saved); err != nil {
		t.Errorf("the file is not there: %v", err)
	}
	for _, w := range rec.Log.Warnings {
		if strings.Contains(strings.ToLower(w), "simulated") {
			t.Errorf("a recording from the car is called simulated: %q", w)
		}
	}
	// Another tune of the owner's: the recording stays.
	var st testState
	a.must("POST", "/api/tune?slot=current", plainTune(), &st)
	if len(st.Logs) != 1 {
		t.Errorf("logs after opening another tune: %+v", st.Logs)
	}
}

// When the file cannot be written the owner is told, in the answer and on
// the log; "saved" is not what the program says then.
func TestRecordingThatCannotBeSavedSaysSo(t *testing.T) {
	a := newAppWithCar(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	// A file where the folder for recordings would be.
	logs := filepath.Join(a.dir, "data", "logs")
	if err := os.RemoveAll(logs); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(logs), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logs, []byte("in the way"), 0o644); err != nil {
		t.Fatal(err)
	}
	connectAndWait(t, a, testCarPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 4)
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	a.must("POST", "/api/live/disconnect", nil, nil)
	if rec.Log == nil || rec.Log.Samples < 3 {
		t.Fatalf("the readings were dropped: %+v", rec.Log)
	}
	if rec.Saved != "" {
		t.Errorf("reported as saved to %q", rec.Saved)
	}
	if !strings.Contains(rec.Note, "could NOT be saved") || !strings.Contains(rec.Note, "lost when the program ends") {
		t.Errorf("note for the owner: %q", rec.Note)
	}
	told := false
	for _, w := range rec.Log.Warnings {
		if strings.Contains(w, "could not be saved") {
			told = true
		}
	}
	if !told {
		t.Errorf("the log does not say that no file holds it: %q", rec.Log.Warnings)
	}
}
