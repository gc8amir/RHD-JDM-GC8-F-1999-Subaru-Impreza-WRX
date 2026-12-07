package server

import (
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

func TestRecordOnConnectKeepsTheFirstReadingAndSavesOnDisconnect(t *testing.T) {
	rpm, _ := ssm.ParamByID("rpm")
	ecu := ssm.NewSimECU()
	ecu.RealTime = true
	n := 0
	ecu.Refresh = func(mem map[uint32]byte) {
		n++
		ssm.Encode(mem, rpm, float64(1000+n))
	}
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) { return ecu, nil }
	})
	events := followStream(t, a)
	a.must("POST", "/api/live/connect", map[string]any{
		"port": testCarPort, "params": []string{"rpm", "unknown"}, "recordOnConnect": true,
	}, nil)
	first, ok := statusEvent(events, 3*time.Second, func(s streamStatus) bool { return s.State == "on" })
	if !ok || !first.Recording {
		t.Fatalf("first connected status: %+v", first)
	}
	waitForPolls(t, a, 3)
	if code, msg := a.errorOf("POST", "/api/live/record", map[string]any{"on": true}); code != 422 || msg != "already recording" {
		t.Fatalf("duplicate Start: HTTP %d %q", code, msg)
	}
	var off liveStatus
	a.must("POST", "/api/live/disconnect", nil, &off)
	r := off.LastRecording
	if off.Recording || off.State != "off" || r == nil || r.Sim || r.Saved == "" || r.Note != "" || r.Samples < 3 {
		t.Fatalf("disconnect did not save the live recording: %+v", off)
	}
	data, err := os.ReadFile(r.Saved)
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := logdata.ParseCSV(r.Name, data, logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := recorded.Get(logdata.RPM)
	if !recorded.SSMRecording || len(recorded.Channels) != 1 || len(got) != r.Samples {
		t.Fatalf("saved unexpected channels or sample count: %+v, %d readings", recorded.Keys(), recorded.Len())
	}
	for i, value := range got {
		if value != float64(1001+i) {
			t.Fatalf("CSV row %d: got RPM %v, want %d", i, value, 1001+i)
		}
	}
}

func TestRecordOnConnectLeavesEarlierOutcomeAfterFailureOrCancellation(t *testing.T) {
	old := newStuckPort()
	old.stuck.Store(true)
	defer old.release()
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 30 * time.Millisecond
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			switch name {
			case "unavailable":
				return nil, os.ErrPermission
			case "stalled":
				return old, nil
			default:
				ecu := ssm.NewSimECU()
				ecu.RealTime = true
				return ecu, nil
			}
		}
	})
	connectAndWait(t, a, testCarPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 2)
	var saved liveStatus
	a.must("POST", "/api/live/disconnect", nil, &saved)
	if saved.LastRecording == nil || saved.LastRecording.Saved == "" {
		t.Fatalf("setup did not save a recording: %+v", saved)
	}
	checkOutcome := func() {
		t.Helper()
		var s liveStatus
		a.must("GET", "/api/live/status", nil, &s)
		if s.Recording || s.LastRecording == nil || *s.LastRecording != *saved.LastRecording {
			t.Fatalf("earlier outcome lost: %+v", s)
		}
	}
	a.must("POST", "/api/live/connect", map[string]any{"port": "unavailable", "recordOnConnect": true}, nil)
	waitLink(t, a, "failed open", func(s linkStatus) bool { return s.State == "off" && s.Error != "" })
	checkOutcome()

	a.must("POST", "/api/live/connect", map[string]any{"port": "stalled", "recordOnConnect": true}, nil)
	if !within(2*time.Second, func() bool { return old.waiting.Load() == 1 }) {
		t.Fatal("identification did not begin")
	}
	checkOutcome()
	a.sv.live.mu.Lock()
	ended := a.sv.live.ended
	a.sv.live.mu.Unlock()
	a.must("POST", "/api/live/disconnect", nil, nil)
	connectAndWait(t, a, testCarPort)
	old.release()
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled identification did not return")
	}
	checkOutcome()
	if got := len(recordingFiles(a)); got != 1 {
		t.Fatalf("cancelled connection produced a recording: %d files", got)
	}
}

func TestRecordOnConnectSimulatorIsolation(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/live/connect", map[string]any{"port": SimPort, "recordOnConnect": true}, nil)
	waitForPolls(t, a, 3)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	var off liveStatus
	a.must("POST", "/api/live/disconnect", nil, &off)
	r := off.LastRecording
	if r == nil || !r.Sim || r.Samples < 3 || r.Name != "" || r.Saved != "" || !strings.Contains(r.Note, "not kept") {
		t.Fatalf("simulator outcome after opening owner tune: %+v", r)
	}
	connectAndWait(t, a, SimPort)
	code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": SimPort, "recordOnConnect": true})
	if code != 422 || !strings.Contains(msg, "simulated car") {
		t.Fatalf("simulator recording next to owner's tune: HTTP %d %q", code, msg)
	}
	var status liveStatus
	a.must("GET", "/api/live/status", nil, &status)
	if status.State != "on" || status.Recording || status.LastRecording == nil || *status.LastRecording != *r {
		t.Fatalf("refused request disturbed monitor or previous outcome: %+v", status)
	}
	var state testState
	a.must("GET", "/api/state", nil, &state)
	if len(state.Logs) != 0 || len(recordingFiles(a)) != 0 {
		t.Fatalf("simulator capture escaped into owner logs: %+v", state.Logs)
	}
}

// The first manual Stop is still saving when a second connection identifies
// and starts its recorder. Both recordings must keep their own outcome.
func TestSlowStopDoesNotPublishOverRecordOnConnect(t *testing.T) {
	a := newAppWithCar(t)
	connectAndWait(t, a, testCarPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	writing, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	ordinary := writeTo
	writeTo = func(f *os.File, data []byte) (int, error) {
		close(writing)
		<-release
		return ordinary(f, data)
	}
	done := make(chan struct{})
	var first recordResult
	go func() {
		defer close(done)
		a.must("POST", "/api/live/record", map[string]any{"on": false}, &first)
	}()
	defer func() {
		unblock()
		<-done
		writeTo = ordinary
	}()
	select {
	case <-writing:
	case <-time.After(2 * time.Second):
		t.Fatal("first recording did not begin saving")
	}
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "recordOnConnect": true}, nil)
	waitForPolls(t, a, 2)
	unblock()
	<-done
	var status liveStatus
	a.must("GET", "/api/live/status", nil, &status)
	if first.Saved == "" || !status.Recording || status.RecSamples < 2 || status.LastRecording != nil {
		t.Fatalf("previous stop overwrote current recorder status: saved %q, status %+v", first.Saved, status)
	}
}
