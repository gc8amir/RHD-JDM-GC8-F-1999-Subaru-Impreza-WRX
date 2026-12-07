package server

import (
	"strings"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// A Bluetooth driver can block before handing back a port, or on the first
// identification request. Neither case has reached the polling watchdog yet.
func TestStalledConnectionStartupReleasesTheLiveScreen(t *testing.T) {
	for _, tc := range []struct {
		phase, reason string
		wantWrites    int32
	}{
		{"open", "did not open", 0},
		{"identify", "ECU identification", 1},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			old := newStuckPort()
			old.stuck.Store(true)
			defer old.release()
			a := newAppWith(t, func(cfg *Config) {
				// Long enough for a connection that works: it listens
				// for 0.3 s of quiet before it identifies the ECU
				// (ssm.Client.Init).
				cfg.ConnectTimeout = time.Second
				cfg.OpenPort = func(name string) (ssm.Port, error) {
					if name == "COM8" {
						return ssm.NewSimECU(), nil
					}
					if tc.phase == "open" {
						<-old.letGo
					}
					return old, nil
				}
			})
			events := followStream(t, a)
			a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil)
			a.sv.live.mu.Lock()
			ended := a.sv.live.ended
			a.sv.live.mu.Unlock()

			st, ok := statusEvent(events, 2*time.Second, func(s streamStatus) bool {
				return s.State == "off" && strings.Contains(s.Error, tc.reason) && strings.Contains(s.Error, "COM7")
			})
			if !ok {
				t.Fatalf("no timeout notice for a stalled %s; status %+v", tc.phase, a.sv.live.status())
			}
			if tc.phase == "identify" && !within(time.Second, func() bool { return old.closed.Load() == 1 }) {
				t.Fatalf("%q: the timed-out handle was not closed", st.Error)
			}
			connectAndWait(t, a, "COM8")
			old.release() // old handle may still open, or the old ECU may still answer
			select {
			case <-ended:
			case <-time.After(2 * time.Second):
				t.Fatal("the old worker stayed behind after its driver returned")
			}
			var replacement linkStatus
			a.must("GET", "/api/live/status", nil, &replacement)
			if replacement.State != "on" || replacement.Port != "COM8" || replacement.Error != "" || replacement.Polls < 2 {
				t.Fatalf("late %s disturbed the replacement: %+v", tc.phase, replacement)
			}
			if n, writes := old.closed.Load(), old.waiting.Load(); n != 1 || writes != tc.wantWrites {
				t.Fatalf("retired COM7 handle: %d closes, %d writes; want 1, %d", n, writes, tc.wantWrites)
			}
		})
	}
}

func TestConnectionEstablishedBeforeTheDeadlineKeepsPolling(t *testing.T) {
	const limit = time.Second // room for 0.3 s of quiet before the identification (ssm.Client.Init)
	a := newAppWith(t, func(cfg *Config) {
		cfg.ConnectTimeout = limit
		cfg.OpenPort = func(string) (ssm.Port, error) {
			time.Sleep(40 * time.Millisecond)
			return ssm.NewSimECU(), nil
		}
	})
	connectAndWait(t, a, "COM7")
	start := a.sv.live.status().Polls
	time.Sleep(limit)
	if s := a.sv.live.status(); s.State != "on" || s.Polls <= start || s.Error != "" {
		t.Fatalf("startup deadline interrupted an established connection: %+v", s)
	}
}
