//go:build unix

package server

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pipe in the watched folder, or a link to one, must never be opened:
// opening it waits for a writer that does not come. Before the fix the
// watcher opened it while holding the session lock, and the program stopped
// answering with the draft still in memory.
func TestPipeInTheWatchedFolderIsNotOpened(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	dir, outside := t.TempDir(), t.TempDir()
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	time.Sleep(60 * time.Millisecond)
	pipe := filepath.Join(outside, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	if err := os.Symlink(pipe, filepath.Join(dir, "linked.csv")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	direct := filepath.Join(dir, "direct.csv")
	if err := syscall.Mkfifo(direct, 0o644); err != nil {
		t.Skipf("no named pipes here: %v", err)
	}
	// Whatever happens, let a reader that did open a pipe go at the end.
	defer func() {
		for _, p := range []string{pipe, direct} {
			if w, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
				w.Close()
			}
		}
	}()
	// Several looks at the folder later the program still answers.
	time.Sleep(300 * time.Millisecond)
	for i := 0; i < 3; i++ {
		if code, err := stateWithin(a, 3*time.Second); err != nil || code != 200 {
			t.Fatalf("the program stopped answering with a pipe in the watched folder: %v (status %d)", err, code)
		}
	}
	for _, name := range []string{"linked.csv", "direct.csv"} {
		start := time.Now()
		code, msg := a.errorOf("POST", "/api/watch/import", map[string]any{"name": name})
		if code != 422 || time.Since(start) > 3*time.Second {
			t.Errorf("import of %s: %d %q after %v", name, code, msg, time.Since(start))
		}
	}
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 0 {
		t.Errorf("logs: %+v", st.Logs)
	}
}
