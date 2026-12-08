package server

import (
	"encoding/json"
	"testing"
	"time"
)

// The small charts on Live draw the latest readings one after the other.
// After a lost link came back they joined the readings before the break to
// those after it, as if nothing had been missed (line 19g); so after
// readings that failed. A reading that follows readings that failed, or
// the first one of a link brought back, follows a stretch without
// readings, and its sample now says so (gap), so that the page can leave a
// break there. Every other sample carries no such mark.
func TestASampleAfterAStretchWithoutReadingsSaysSo(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	events := followStream(t, a)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "reconnect": true}, nil)
	waitForPolls(t, a, 3)
	// One reading fails on the port (three failed reads); the one after it
	// comes back.
	port := ports.last()
	port.hiccups.Store(3)
	if !within(5*time.Second, func() bool { return port.hiccups.Load() == 0 }) {
		t.Fatal("the failed reads were never used up; is the link still reading?")
	}
	waitForPolls(t, a, 3)
	// The link is lost, and comes back.
	ports.loseLink()
	waitHold(t, a, 5*time.Second, "reconnecting", func(s holdStatus) bool { return s.State == "reconnecting" })
	ports.down.Store(false)
	waitHold(t, a, 5*time.Second, "the link back", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	waitForPolls(t, a, 3)
	a.must("POST", "/api/live/disconnect", nil, nil)

	type sample struct {
		N   int  `json:"n"`
		Gap bool `json:"gap"`
	}
	var seq []string // "s" for a sample, "g" for a sample marked as a gap, "r" for the link shown as being brought back
	quiet := time.NewTimer(500 * time.Millisecond)
	defer quiet.Stop()
read:
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				break read
			}
			switch ev.Name {
			case "sample":
				var s sample
				if err := json.Unmarshal([]byte(ev.Data), &s); err != nil {
					t.Fatalf("sample %q: %v", ev.Data, err)
				}
				if s.Gap {
					seq = append(seq, "g")
				} else {
					seq = append(seq, "s")
				}
			case "status":
				var st holdStatus
				if err := json.Unmarshal([]byte(ev.Data), &st); err != nil {
					t.Fatalf("status %q: %v", ev.Data, err)
				}
				if st.State == "reconnecting" && (len(seq) == 0 || seq[len(seq)-1] != "r") {
					seq = append(seq, "r")
				}
			}
			quiet.Reset(500 * time.Millisecond)
		case <-quiet.C:
			break read
		}
	}
	// Samples, one marked after the failed reading, more samples, the
	// link lost, and the first sample after it marked.
	var gaps, beforeLost, afterLost int
	lost := -1
	for i, e := range seq {
		switch {
		case e == "r":
			lost = i
		case e == "g":
			gaps++
			if lost < 0 {
				beforeLost++
				if i < 3 {
					t.Errorf("sample %d is marked as following a stretch without readings, before any reading failed", i)
				}
			} else {
				afterLost++
				if seq[i-1] != "r" {
					t.Errorf("the mark after the lost link is on sample %d, not on the first one after it", i)
				}
			}
		}
	}
	if lost < 0 || beforeLost != 1 || afterLost != 1 || gaps != 2 {
		t.Errorf("samples marked as following a stretch without readings: %d before the link was lost (want 1, after the failed reading), %d after (want 1, the first); the link was shown as lost: %v; sequence %v", beforeLost, afterLost, lost >= 0, seq)
	}
	if lost >= 0 && (lost+1 >= len(seq) || seq[lost+1] != "g") {
		t.Errorf("the first sample after the link came back is not marked: %v", seq[lost:])
	}
}
