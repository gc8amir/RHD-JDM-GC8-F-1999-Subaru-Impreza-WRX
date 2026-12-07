package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

type outcomeStatus struct {
	State         string `json:"state"`
	Recording     bool   `json:"recording"`
	LastRecording *struct {
		Name    string `json:"name"`
		Samples int    `json:"samples"`
		Saved   string `json:"saved"`
		Note    string `json:"note"`
		Sim     bool   `json:"sim"`
	} `json:"lastRecording"`
}

// blockLogsFolder puts a file where the folder for recordings would be.
func blockLogsFolder(t *testing.T, a *app) {
	t.Helper()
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
}

// A recording that ends with the link, without "Stop", has no answer of its
// own to say what became of it. The status of the link says it: saved and
// where, or that no file holds it.
func TestOutcomeOfARecordingThatEndsWithTheLink(t *testing.T) {
	for _, tc := range []struct {
		name    string
		blocked bool
	}{
		{"the file can be written", false},
		{"the file cannot be written", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAppWithCar(t)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			if tc.blocked {
				blockLogsFolder(t, a)
			}
			connectAndWait(t, a, testCarPort)
			a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
			var st outcomeStatus
			a.must("GET", "/api/live/status", nil, &st)
			if !st.Recording || st.LastRecording != nil {
				t.Fatalf("while recording: %+v", st)
			}
			waitForPolls(t, a, 4)
			// Disconnect without stopping the recording first.
			st = outcomeStatus{}
			a.must("POST", "/api/live/disconnect", nil, &st)
			if st.State != "off" || st.Recording || st.LastRecording == nil {
				t.Fatalf("the answer to Disconnect says nothing about the recording: %+v", st)
			}
			r := st.LastRecording
			if r.Samples < 3 || !strings.HasPrefix(r.Name, "live_") || r.Sim {
				t.Errorf("outcome: %+v", r)
			}
			if tc.blocked {
				if r.Saved != "" || !strings.Contains(r.Note, "could NOT be saved") || !strings.Contains(r.Note, "lost when the program ends") {
					t.Errorf("a recording that could not be written: %+v", r)
				}
			} else {
				if _, err := os.Stat(r.Saved); r.Saved == "" || err != nil || r.Note != "" {
					t.Errorf("a recording that was written: %+v (%v)", r, err)
				}
			}
			// It is open as a log either way, and the status keeps saying
			// what became of it.
			var state testState
			a.must("GET", "/api/state", nil, &state)
			if len(state.Logs) != 1 || state.Logs[0].Name != r.Name {
				t.Errorf("logs: %+v", state.Logs)
			}
			st = outcomeStatus{}
			a.must("GET", "/api/live/status", nil, &st)
			if st.LastRecording == nil || st.LastRecording.Name != r.Name {
				t.Errorf("status afterwards: %+v", st)
			}
			// Stopping when nothing is recorded changes nothing of that.
			if code, msg := a.errorOf("POST", "/api/live/record", map[string]any{"on": false}); code != 422 || msg != "not recording" {
				t.Errorf("Stop without a recording: %d %q", code, msg)
			}
			st = outcomeStatus{}
			a.must("GET", "/api/live/status", nil, &st)
			if st.LastRecording == nil {
				t.Error("the outcome was forgotten")
			}
			// The next recording starts with a clean sheet.
			if !tc.blocked {
				connectAndWait(t, a, testCarPort)
				a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
				st = outcomeStatus{}
				a.must("GET", "/api/live/status", nil, &st)
				if st.LastRecording != nil {
					t.Errorf("a new recording still shows the outcome of the last one: %+v", st.LastRecording)
				}
				a.must("POST", "/api/live/disconnect", nil, nil)
			}
		})
	}
}

// A recording of the simulated car says in its outcome what it is.
func TestOutcomeOfASimulatedRecording(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	connectAndWait(t, a, SimPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 4)
	var st outcomeStatus
	a.must("POST", "/api/live/disconnect", nil, &st)
	r := st.LastRecording
	if r == nil || !r.Sim || r.Saved != "" || !strings.Contains(r.Name, "simulated") || !strings.Contains(r.Note, "not saved to a file") {
		t.Errorf("outcome: %+v", r)
	}
}

// A file that could only be written in part is taken away again: half a
// recording under the name of a recording would pass for the whole drive.
func TestPartlyWrittenRecordingIsNotLeftBehind(t *testing.T) {
	old := writeTo
	writeTo = func(f *os.File, data []byte) (int, error) {
		n, _ := f.Write(data[:len(data)/2])
		return n, errors.New("made-up fault: the disk is full")
	}
	defer func() { writeTo = old }()

	a := newAppWithCar(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectAndWait(t, a, testCarPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 4)
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	a.must("POST", "/api/live/disconnect", nil, nil)
	if rec.Log == nil || rec.Saved != "" || !strings.Contains(rec.Note, "the disk is full") {
		t.Errorf("recording %+v, saved %q, note %q", rec.Log, rec.Saved, rec.Note)
	}
	if files := recordingFiles(a); len(files) != 0 {
		t.Errorf("left in the folder for recordings: %v", files)
	}
}

// A recording can be started in one window and stopped in another, and it
// can end with the link. Every window is told when a recording starts and
// when it ends, by a status event on the stream: a window that is not told
// goes on offering only "Stop" for a recording that has ended, and says
// nothing of what became of it.
func TestEveryWindowIsToldWhenARecordingStartsAndEnds(t *testing.T) {
	a := newAppWithCar(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	events := followStream(t, a)
	connectAndWait(t, a, testCarPort)

	drain(events)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	if _, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool { return s.Recording }); !ok {
		t.Error("a recording was started in one window, and no status event on the stream says so: the other windows go on offering \"Start recording\"")
	}
	waitForPolls(t, a, 3)
	drain(events)
	var rec recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	st, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool { return !s.Recording })
	switch {
	case !ok:
		t.Error("a recording was stopped in one window, and no status event on the stream says so: the other windows go on showing \"Recording\" with only a Stop button")
	case st.LastRecording == nil || rec.Saved == "" || st.LastRecording.Saved != rec.Saved:
		t.Errorf("the status event after Stop does not say what became of the recording (saved as %q): %+v", rec.Saved, st.LastRecording)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// A Stop that comes before the recording holds two readings (a double click
// on "Start recording" is enough: Stop takes its place) ends the recording
// all the same. It is answered as a Stop, with a note that there was nothing
// to keep, not as an error after which a page would take the recording to
// be still running.
func TestStopBeforeTwoReadingsEndsTheRecording(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	events := followStream(t, a)
	for _, n := range []int{0, 1} {
		r := &recording{start: time.Now(), params: ssm.Params[:2], t: make([]float64, n)}
		r.cols = [][]float64{make([]float64, n), make([]float64, n)}
		a.sv.live.mu.Lock()
		a.sv.live.rec = r
		a.sv.live.mu.Unlock()
		drain(events)
		var rec struct {
			recordResult
			Error string `json:"error"`
		}
		if code := a.call("POST", "/api/live/record", map[string]any{"on": false}, &rec); code != 200 {
			t.Errorf("Stop with %d reading(s) in the recording: answered %d %q; the recording has ended all the same", n, code, rec.Error)
		} else if rec.Log != nil || rec.Saved != "" || !strings.Contains(rec.Note, "nothing to keep") {
			t.Errorf("Stop with %d reading(s): log %+v, saved %q, note %q", n, rec.Log, rec.Saved, rec.Note)
		}
		var st outcomeStatus
		a.must("GET", "/api/live/status", nil, &st)
		if st.Recording || st.LastRecording == nil || st.LastRecording.Samples != n || !strings.Contains(st.LastRecording.Note, "nothing to keep") {
			t.Errorf("status after a Stop with %d reading(s): recording %v, last recording %+v", n, st.Recording, st.LastRecording)
		}
		if _, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool { return !s.Recording && s.LastRecording != nil }); !ok {
			t.Errorf("after a Stop with %d reading(s) no status event on the stream says that the recording has ended", n)
		}
		if files := recordingFiles(a); len(files) != 0 {
			t.Errorf("a recording with %d reading(s) left files: %v", n, files)
		}
	}
	var state testState
	a.must("GET", "/api/state", nil, &state)
	if len(state.Logs) != 0 {
		t.Errorf("a recording with fewer than two readings was opened as a log: %+v", state.Logs)
	}
}
