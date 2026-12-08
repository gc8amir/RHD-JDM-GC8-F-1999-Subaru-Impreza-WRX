package server

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// The tests in this file are about the end of bringing a lost link back
// (live_hold.go), by Disconnect or by the link being given up: what ends
// with it and what does not. An identification that is under way asks the
// ECU no more, and the recording of a link connected after it goes on.

// peekLive reports what ok finds in the state of the live link, looked at
// with that state locked, so that nothing is sent to the page meanwhile.
func peekLive(a *app, ok func(l *live) bool) bool {
	l := a.sv.live
	l.mu.Lock()
	defer l.mu.Unlock()
	return ok(l)
}

// "Disconnect (stop trying)" stops the trying at once (user guide, Reconnect
// by itself). Here an attempt to bring the link back has opened the port and
// asked the ECU to identify itself once, and the ECU says nothing. Disconnect
// is asked for right after that request. From then on nothing more may be
// written to the port of that attempt.
func TestDisconnectStopsAnIdentificationUnderWayAtOnce(t *testing.T) {
	var ports failingPorts
	again := newSlowClosePort() // notes when it is written to
	again.mute.Store(true)      // opens, and nothing answers
	again.letGo()               // closing it comes back at once
	var opens atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		// LinkWait is left at the 5 s the program uses.
		cfg.HoldFor = 20 * time.Second
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if opens.Add(1) == 1 {
				return ports.open(name)
			}
			return again, nil
		}
	})
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 2)
	ports.last().gone.Store(true)
	if !within(5*time.Second, func() bool { return again.after(time.Time{}) > 0 }) {
		t.Fatal("set-up: the ECU was not asked to identify itself again")
	}
	asked := time.Now()
	a.must("POST", "/api/live/disconnect", nil, nil)
	took := time.Since(asked)
	time.Sleep(200 * time.Millisecond)
	var st holdStatus
	a.must("GET", "/api/live/status", nil, &st)
	if st.State != "off" {
		t.Fatalf("set-up: after Disconnect the state is %q", st.State)
	}
	if n := again.after(asked); n != 0 {
		t.Errorf("%d request(s) to identify were written to the port of the attempt after Disconnect (stop trying) was asked for; Disconnect came back after %s", n, took.Round(10*time.Millisecond))
	}
}

// A lost link that is given up saves the recording that was running with
// it. That recording is the only one it may stop. Here the owner, seeing
// the link given up, stops that recording and connects again with "Connect
// and record" before the program has got round to saving it. The recording
// of the new link must keep running.
//
// The program publishes the status of the link it gave up before it saves
// the recording. The goroutine that gives the link up is held between the
// two (Server.givenUpSaving) until the new link records: the owner's steps
// fall in that window in every run.
func TestALinkGivenUpDoesNotStopTheRecordingOfTheLinkConnectedAfterIt(t *testing.T) {
	var ports failingPorts
	var away atomic.Bool
	a := newAppWith(t, func(cfg *Config) {
		cfg.LinkWait = 40 * time.Millisecond
		cfg.HoldFor = 1500 * time.Millisecond
		cfg.RetryDelays = []time.Duration{10 * time.Millisecond, time.Minute}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if away.Load() {
				return nil, errors.New("made-up fault: the tuner is out of reach")
			}
			return ports.open(name)
		}
	})
	held, release := make(chan struct{}), make(chan struct{})
	var holdOnce, releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	defer letGo()
	a.sv.givenUpSaving = func() {
		holdOnce.Do(func() { close(held) })
		<-release
	}
	recordOnCOM7(t, a)
	away.Store(true)
	ports.last().gone.Store(true)
	if !within(5*time.Second, func() bool {
		return peekLive(a, func(l *live) bool { return l.st.Retry != nil && l.st.Retry.Tries >= 1 })
	}) {
		t.Fatal("set-up: no attempt to bring the link back failed")
	}
	select {
	case <-held:
	case <-time.After(10 * time.Second):
		t.Fatal("set-up: the link was not given up with its recording")
	}
	if !peekLive(a, func(l *live) bool { return l.st.State == "off" && l.rec != nil }) {
		t.Fatal("set-up: when the link was given up, its state was not off with the recording still running")
	}
	away.Store(false)
	// The owner stops the recording of the link that was given up ...
	go a.sv.stopRecording(logdata.DriveEnd{Reason: logdata.EndStop})
	if !within(5*time.Second, func() bool {
		return peekLive(a, func(l *live) bool { return l.rec == nil })
	}) {
		t.Fatal("set-up: the recording of the link that was given up was not stopped")
	}
	// ... and connects again, with a recording.
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"rpm"}, "reconnect": true, "recordOnConnect": true}, nil)
	var number uint64
	if !within(5*time.Second, func() bool {
		return peekLive(a, func(l *live) bool {
			number = l.recNumber
			return l.st.State == "on" && l.rec != nil
		})
	}) {
		t.Fatal("set-up: the new link did not come up with its recording")
	}
	// The link given up now saves what it was recording.
	letGo()
	if within(2*time.Second, func() bool {
		return peekLive(a, func(l *live) bool { return l.rec == nil })
	}) {
		var st holdStatus
		a.must("GET", "/api/live/status", nil, &st)
		t.Errorf("the recording started with the new link (number %d) was stopped by the link given up before it: state %q, recording %v, last recording %+v", number, st.State, st.Recording, st.LastRecording)
	}
}
