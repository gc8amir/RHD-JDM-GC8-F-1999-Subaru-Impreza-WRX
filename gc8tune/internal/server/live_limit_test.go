package server

import (
	"math"
	"strings"
	"sync/atomic"
	"testing"

	"gc8tune/internal/ssm"
)

// The page shows what the line allows for the values ticked, before they
// are read, and for the values being read. Both are worked out from the
// bytes on the line: engine speed alone is 2 bytes, 21 on the line for a
// reading asked for, so at most 480/21 readings a second, or 60 with
// continuous reads; the standard set is 17 bytes, 81 on the line. A set of
// more than one request cannot be read continuously. Unknown ids, and no
// id, are refused. No port is opened for it.
func TestTheLineLimitIsGivenBeforeAndWhileReading(t *testing.T) {
	var opened atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) {
			opened.Add(1)
			port := ssm.NewSimECU()
			port.Caps = []byte{1} // engine speed only
			return port, nil
		}
	})
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }

	var l lineLimit
	a.must("GET", "/api/live/limit?ids=rpm,rpm,%20rpm", nil, &l)
	if l.Values != 1 || l.Bytes != 2 || l.Requests != 1 || l.LineBytes != 21 || !near(l.MostPolled, 480.0/21) || !near(l.MostContinuous, 60) {
		t.Fatalf("engine speed: %+v", l)
	}

	var core, all []string
	for _, p := range ssm.Params {
		all = append(all, p.ID)
		if p.Core {
			core = append(core, p.ID)
		}
	}
	a.must("GET", "/api/live/limit?ids="+strings.Join(core, ","), nil, &l)
	if l.Values != len(core) || l.Bytes != 17 || l.Requests != 1 || l.LineBytes != 81 || !near(l.MostPolled, 480.0/81) || !near(l.MostContinuous, 480.0/23) {
		t.Fatalf("standard set: %+v", l)
	}
	a.must("GET", "/api/live/limit?ids="+strings.Join(all, ","), nil, &l)
	if l.Requests < 2 || l.MostContinuous != 0 || l.LineBytes != 13*l.Requests+4*l.Bytes || !near(l.MostPolled, 480/float64(l.LineBytes)) {
		t.Fatalf("every value: %+v", l)
	}

	for _, query := range []string{"", "?ids=", "?ids=,%20,", "?ids=rpm,warp_drive"} {
		if code, msg := a.errorOf("GET", "/api/live/limit"+query, nil); code != 400 || msg == "" {
			t.Errorf("limit%s: %d %q, want 400 with a reason", query, code, msg)
		}
	}
	if n := opened.Load(); n != 0 {
		t.Fatalf("a port was opened %d times for the line limit", n)
	}

	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}}, nil)
	waitLink(t, a, "engine speed", func(st linkStatus) bool { return st.State == "on" && st.Polls > 0 })
	var status liveStatus
	a.must("GET", "/api/live/status", nil, &status)
	got := status.LineLimit
	if got == nil || got.Values != 1 || got.Bytes != 2 || got.Requests != 1 || got.LineBytes != 21 || !near(got.MostPolled, 480.0/21) || !near(got.MostContinuous, 60) {
		t.Fatalf("line limit of the values being read: %+v", got)
	}
}
