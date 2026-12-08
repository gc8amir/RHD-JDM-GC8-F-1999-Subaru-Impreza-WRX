package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// watchAnswer is what a request that changes the log folder or its switch
// gets back, as far as these tests look at it.
type watchAnswer struct {
	Error string `json:"error"`
	Stale bool   `json:"stale"`
	State struct {
		Watch struct {
			Dir string `json:"dir"`
			On  bool   `json:"on"`
		} `json:"watch"`
	} `json:"state"`
}

// postWatch sends a change of the log folder or its switch. It can be called
// from any goroutine: it reports trouble instead of ending the test.
func postWatch(a *app, body map[string]any) (int, watchAnswer, error) {
	var out watchAnswer
	j, err := json.Marshal(body)
	if err != nil {
		return 0, out, err
	}
	req, err := http.NewRequest("POST", a.ts.URL+"/api/watch", bytes.NewReader(j))
	if err != nil {
		return 0, out, err
	}
	req.Header.Set("X-GC8-Token", "test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, out, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, out, err
	}
	return resp.StatusCode, out, json.Unmarshal(raw, &out)
}

// Line 23bq of WORKLOG.md (Codex's PR 29): a request that changes the log
// folder or its switch looks at the folder without the session lock. Where
// another request chose a folder or turned the switch meanwhile, it is
// refused and changes nothing: what it read may be of a folder that is no
// longer the one watched, and the screen it came from did not show the
// folder as it now is. The answer carries the state to draw instead.
func TestWatchSettingsChangedMeanwhileAreRefused(t *testing.T) {
	type folders struct{ first, second, third string }
	for _, c := range []struct {
		name            string
		slow, meanwhile func(f folders) map[string]any
		wantDir         func(f folders) string
		wantOn          bool
	}{
		{
			// Without the refusal the switch would be turned on for the
			// second folder with what lay in the first, so the log that
			// lay in the second when it was chosen would be taken for new.
			name:      "switch turned on while another folder is chosen",
			slow:      func(folders) map[string]any { return map[string]any{"on": true} },
			meanwhile: func(f folders) map[string]any { return map[string]any{"dir": f.second} },
			wantDir:   func(f folders) string { return f.second },
		},
		{
			name:      "folder chosen while another folder is chosen",
			slow:      func(f folders) map[string]any { return map[string]any{"dir": f.third, "on": true} },
			meanwhile: func(f folders) map[string]any { return map[string]any{"dir": f.second} },
			wantDir:   func(f folders) string { return f.second },
		},
		{
			name:      "folder chosen while the switch is turned on",
			slow:      func(f folders) map[string]any { return map[string]any{"dir": f.second} },
			meanwhile: func(folders) map[string]any { return map[string]any{"on": true} },
			wantDir:   func(f folders) string { return f.first },
			wantOn:    true,
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := folders{t.TempDir(), t.TempDir(), t.TempDir()}
			// A log lies in the second and the third folder from the start.
			old := time.Now().Add(-time.Hour)
			publishStamped(t, f.second, "drive.csv", smallLog, old)
			publishStamped(t, f.third, "drive.csv", smallLog, old)

			var armed atomic.Bool
			reached, release := make(chan struct{}), make(chan struct{})
			a := newAppWith(t, func(cfg *Config) {
				cfg.WatchInterval = time.Hour
				cfg.watchRead = func() {
					if armed.CompareAndSwap(true, false) {
						close(reached)
						<-release
					}
				}
			})
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			a.must("POST", "/api/watch", map[string]any{"dir": f.first}, nil)

			type result struct {
				code int
				out  watchAnswer
				err  error
			}
			slow := make(chan result, 1)
			armed.Store(true)
			go func() {
				code, out, err := postWatch(a, c.slow(f))
				slow <- result{code, out, err}
			}()
			select {
			case <-reached:
			case <-time.After(10 * time.Second):
				t.Fatal("the first request never read the folder")
			}
			a.must("POST", "/api/watch", c.meanwhile(f), nil)
			close(release)
			var got result
			select {
			case got = <-slow:
			case <-time.After(10 * time.Second):
				t.Fatal("the first request was never answered")
			}
			if got.err != nil {
				t.Fatal(got.err)
			}
			if got.code != http.StatusConflict || !got.out.Stale {
				t.Fatalf("the request read before the change got %d (stale %v), want 409 with stale: %+v", got.code, got.out.Stale, got.out)
			}
			want := c.wantDir(f)
			if got.out.State.Watch.Dir != want || got.out.State.Watch.On != c.wantOn {
				t.Fatalf("the refusal carries folder %q, switch %v; want %q, %v", got.out.State.Watch.Dir, got.out.State.Watch.On, want, c.wantOn)
			}
			var now struct {
				Watch struct {
					Dir string `json:"dir"`
					On  bool   `json:"on"`
				} `json:"watch"`
			}
			a.must("GET", "/api/watch", nil, &now)
			if now.Watch.Dir != want || now.Watch.On != c.wantOn {
				t.Fatalf("after the refusal the folder is %q, switch %v; want %q, %v", now.Watch.Dir, now.Watch.On, want, c.wantOn)
			}
			// The log that lay in the folder when it was chosen is not new.
			lookTimes(a, 3)
			if got := openLogs(a); len(got) != 0 {
				t.Fatalf("logs opened by themselves: %v", got)
			}
		})
	}
}
