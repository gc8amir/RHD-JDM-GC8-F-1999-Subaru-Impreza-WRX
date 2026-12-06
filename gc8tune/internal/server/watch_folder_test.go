package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// stateWithin asks for the state and gives up after d.
func stateWithin(a *app, d time.Duration) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", a.ts.URL+"/api/state", nil)
	req.Header.Set("X-GC8-Token", "test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

const smallLog = "Time,Engine Speed,Engine Load\n0.0,1000,0.5\n0.1,1100,0.6\n0.2,1200,0.7\n"

type watchView struct {
	Watch struct {
		Imported int    `json:"imported"`
		Error    string `json:"error"`
	} `json:"watch"`
	Files []struct {
		Name string `json:"name"`
	} `json:"files"`
}

// A name in the watched folder that is a link leads somewhere else. It is
// not listed, not imported by the watcher and not opened on request; a plain
// file next to it is.
func TestWatchedFolderDoesNotFollowLinks(t *testing.T) {
	a := newApp(t)
	dir, outside := t.TempDir(), t.TempDir()
	elsewhere := filepath.Join(outside, "elsewhere.txt")
	if err := os.WriteFile(elsewhere, []byte(smallLog), 0o600); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	time.Sleep(60 * time.Millisecond)
	if err := os.Symlink(elsewhere, filepath.Join(dir, "linked.csv")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	// The watcher imports the plain file and leaves the link alone.
	var st testState
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.must("GET", "/api/state", nil, &st)
		if len(st.Logs) > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 1 || st.Logs[0].Name != "plain.csv" {
		t.Fatalf("logs after watching: %+v", st.Logs)
	}
	var wv watchView
	a.must("GET", "/api/watch", nil, &wv)
	for _, f := range wv.Files {
		if f.Name == "linked.csv" {
			t.Error("the link is offered in the list of the folder")
		}
	}
	if len(wv.Files) != 1 {
		t.Errorf("files listed: %+v", wv.Files)
	}
	// Asked for by name, it is refused.
	code, msg := a.errorOf("POST", "/api/watch/import", map[string]any{"name": "linked.csv"})
	if code != 422 || !strings.Contains(msg, "not a plain file") {
		t.Errorf("import of the link: %d %q", code, msg)
	}
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 1 {
		t.Errorf("logs after asking for the link: %+v", st.Logs)
	}
	// The plain file can still be opened by name.
	a.must("POST", "/api/watch/import", map[string]any{"name": "plain.csv"}, nil)
}

// slowDisk stands in for a folder that stops answering: reads of it wait
// until they are let go.
type slowDisk struct {
	mu      sync.Mutex
	letGo   chan struct{}
	started atomic.Int32
}

func (d *slowDisk) read(path string) ([]byte, error) {
	d.started.Add(1)
	d.mu.Lock()
	ch := d.letGo
	d.mu.Unlock()
	if ch != nil {
		<-ch
	}
	return readLog(path)
}

// A watched folder that does not answer (a network share that is gone) must
// not stop the program from answering: the file is read without the session
// lock, the wait for it has an end, and a folder that keeps not answering is
// not asked again and again. When it answers again the log is imported.
func TestWatchedFolderThatDoesNotAnswer(t *testing.T) {
	disk := &slowDisk{letGo: make(chan struct{})}
	a := newAppWith(t, func(cfg *Config) {
		cfg.ReadFile = disk.read
		cfg.ReadWait = 150 * time.Millisecond
	})
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	dir := filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	time.Sleep(60 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(dir, "drive.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	// While the read hangs, every request is answered promptly.
	deadline := time.Now().Add(10 * time.Second)
	for disk.started.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if disk.started.Load() == 0 {
		t.Fatal("the watcher never tried to read the file")
	}
	for i := 0; i < 5; i++ {
		start := time.Now()
		if code, err := stateWithin(a, 2*time.Second); err != nil || code != 200 {
			t.Fatalf("the program stopped answering while the folder did not: %v (status %d) after %v", err, code, time.Since(start))
		}
		time.Sleep(40 * time.Millisecond)
	}
	// The owner is told, and the folder is not asked without end.
	var wv watchView
	told := false
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		wv = watchView{}
		a.must("GET", "/api/watch", nil, &wv)
		if strings.Contains(wv.Watch.Error, "not answering") {
			told = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !told {
		t.Errorf("the watch status does not say that the folder is not answering: %q", wv.Watch.Error)
	}
	time.Sleep(400 * time.Millisecond)
	if n := disk.started.Load(); n > maxPendingReads {
		t.Errorf("%d reads were started against a folder that does not answer; the limit is %d", n, maxPendingReads)
	}
	// Asked for by name, the file is not waited for without end either.
	start := time.Now()
	code, msg := a.errorOf("POST", "/api/watch/import", map[string]any{"name": "drive.csv"})
	if code != 422 || time.Since(start) > 3*time.Second {
		t.Errorf("import by name from a folder that does not answer: %d %q after %v", code, msg, time.Since(start))
	}
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 0 {
		t.Errorf("logs: %+v", st.Logs)
	}
	// The folder answers again.
	disk.mu.Lock()
	close(disk.letGo)
	disk.letGo = nil
	disk.mu.Unlock()
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.must("GET", "/api/state", nil, &st)
		if len(st.Logs) == 1 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if len(st.Logs) != 1 || st.Logs[0].Name != "drive.csv" {
		t.Errorf("after the folder answered again: logs %+v", st.Logs)
	}
	wv = watchView{} // an empty error is left out of the answer
	a.must("GET", "/api/watch", nil, &wv)
	if wv.Watch.Error != "" || wv.Watch.Imported != 1 {
		t.Errorf("watch status afterwards: %+v", wv.Watch)
	}
}

// The reads that have not come back are counted for each folder. When the
// owner gives up on a folder that stopped answering and chooses another, the
// files of the new folder are read, by the watcher and on request. The
// message about the folder that does not answer names it.
func TestFolderThatStoppedAnsweringHoldsUpNoOtherFolder(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "share-that-is-gone")
	stuck := make(chan struct{})
	a := newAppWith(t, func(cfg *Config) {
		cfg.ReadWait = 100 * time.Millisecond
		cfg.ReadFile = func(path string) ([]byte, error) {
			if filepath.Dir(path) == gone {
				<-stuck
			}
			return readLog(path)
		}
	})
	t.Cleanup(func() { close(stuck) }) // runs before the app's own clean-up
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/watch", map[string]any{"dir": gone, "on": true}, nil)
	time.Sleep(60 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(gone, "drive.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	var wv watchView
	if !within(10*time.Second, func() bool {
		wv = watchView{}
		a.must("GET", "/api/watch", nil, &wv)
		return strings.Contains(wv.Watch.Error, "not answering")
	}) {
		t.Fatalf("set-up: the folder that stopped answering was never reported: %q", wv.Watch.Error)
	}
	if !strings.Contains(wv.Watch.Error, gone) {
		t.Errorf("the message about the folder that does not answer does not say which folder that is: %q", wv.Watch.Error)
	}

	local := filepath.Join(a.dir, "local-logs")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "today.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/watch", map[string]any{"dir": local, "on": true}, nil)
	if code, msg := a.errorOf("POST", "/api/watch/import", map[string]any{"name": "today.csv"}); code != 200 {
		t.Errorf("\"Open\" on a file of the folder chosen in place of the one that stopped answering: answered %d %q", code, msg)
	}
	time.Sleep(60 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(local, "new-drive.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	if !within(3*time.Second, func() bool {
		var st testState
		a.must("GET", "/api/state", nil, &st)
		for _, l := range st.Logs {
			if l.Name == "new-drive.csv" {
				return true
			}
		}
		return false
	}) {
		wv = watchView{}
		a.must("GET", "/api/watch", nil, &wv)
		t.Errorf("in 3 s the watcher has not opened a new file of the folder chosen in place of the one that stopped answering: imported %d, message %q", wv.Watch.Imported, wv.Watch.Error)
	}
}

// openLogs returns the names of the logs that are open, in the order they
// were opened.
func openLogs(a *app) []string {
	a.t.Helper()
	var st testState
	a.must("GET", "/api/state", nil, &st)
	var names []string
	for _, l := range st.Logs {
		names = append(names, l.Name)
	}
	return names
}

// A log that lies in a folder when the folder is chosen did not appear there
// while it was watched. With "Open new logs as they appear" on already, it
// is listed and left alone, however recently it was written; a log that
// appears afterwards is opened. And what the status said about the folder
// before (how many logs were opened from it, a message about it) is not said
// about the folder chosen in its place.
func TestLogsLyingInAFolderWhenItIsChosenAreNotOpenedByThemselves(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	// The switch is turned on for the folder the program starts with, and a
	// log that appears there is opened.
	first := filepath.Join(a.dir, "vendor-logs")
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	time.Sleep(60 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(first, "morning.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	if !within(5*time.Second, func() bool { return len(openLogs(a)) == 1 }) {
		t.Fatalf("set-up: the watcher did not open the log that appeared in the first folder: %v", openLogs(a))
	}
	// Somewhere else lie two logs, written after the switch was turned on
	// and before that folder is chosen.
	other := filepath.Join(a.dir, "other-logs")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"earlier-1.csv", "earlier-2.csv"} {
		if err := os.WriteFile(filepath.Join(other, name), []byte(smallLog), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The first folder goes away, and the status says that it cannot be read.
	if err := os.RemoveAll(first); err != nil {
		t.Fatal(err)
	}
	var wv watchView
	if !within(5*time.Second, func() bool {
		wv = watchView{}
		a.must("GET", "/api/watch", nil, &wv)
		return wv.Watch.Error != ""
	}) {
		t.Fatal("set-up: the status has no message about the first folder, which is gone")
	}
	if wv.Watch.Imported != 1 {
		t.Fatalf("set-up: %d logs counted as opened from the first folder, want 1", wv.Watch.Imported)
	}
	time.Sleep(100 * time.Millisecond)

	// The owner chooses the other folder. The switch stays as it is: on.
	var chosen struct {
		Watch struct {
			On       bool   `json:"on"`
			Imported int    `json:"imported"`
			Error    string `json:"error"`
		} `json:"watch"`
	}
	a.must("POST", "/api/watch", map[string]any{"dir": other}, &chosen)
	if !chosen.Watch.On {
		t.Fatal("set-up: choosing another folder turned the switch off")
	}
	if chosen.Watch.Imported != 0 || chosen.Watch.Error != "" {
		t.Errorf("the status of the folder just chosen says what was true of the folder before: %d log(s) opened from it, message %q", chosen.Watch.Imported, chosen.Watch.Error)
	}
	time.Sleep(600 * time.Millisecond) // twenty looks at the folder
	if got := openLogs(a); len(got) != 1 {
		t.Errorf("logs that lay in the folder when it was chosen were opened by themselves; nothing appeared in it since. Open now: %v", got)
	}
	wv = watchView{}
	a.must("GET", "/api/watch", nil, &wv)
	if wv.Watch.Imported != 0 {
		t.Errorf("%d log(s) counted as opened by themselves from the folder just chosen; nothing appeared in it since", wv.Watch.Imported)
	}
	if len(wv.Files) != 2 {
		t.Errorf("the logs that lay in the folder are not all listed, to be opened by hand: %+v", wv.Files)
	}

	// A log that appears now is opened; those that lay there stay as they are.
	if err := os.WriteFile(filepath.Join(other, "later.csv"), []byte(smallLog), 0o644); err != nil {
		t.Fatal(err)
	}
	if !within(5*time.Second, func() bool { return len(openLogs(a)) >= 2 }) {
		t.Fatalf("a log that appeared in the folder after it was chosen was not opened in 5 s: %v", openLogs(a))
	}
	time.Sleep(200 * time.Millisecond)
	got := openLogs(a)
	if len(got) != 2 || got[0] != "morning.csv" || got[1] != "later.csv" {
		t.Errorf("open logs after one log appeared in the chosen folder: %v; want morning.csv from the first folder and later.csv", got)
	}
	wv = watchView{}
	a.must("GET", "/api/watch", nil, &wv)
	if wv.Watch.Imported != 1 {
		t.Errorf("%d log(s) counted as opened by themselves from the chosen folder, want the one that appeared", wv.Watch.Imported)
	}
	// One that lay there is opened when it is asked for.
	a.must("POST", "/api/watch/import", map[string]any{"name": "earlier-1.csv"}, nil)
	if got := openLogs(a); len(got) != 3 {
		t.Errorf("open logs after \"Open\" on a log that lay in the folder: %v", got)
	}
}

// A file of a few megabytes with very many columns is refused before it can
// take the memory of a file a thousand times its size, and the answers that
// carry the state stay small.
func TestLogWithTooManyColumnsIsRefused(t *testing.T) {
	a := newApp(t)
	wide := func(cols int) []byte {
		var b strings.Builder
		b.WriteString("Time")
		for i := 1; i < cols; i++ {
			fmt.Fprintf(&b, ",c%d", i)
		}
		for r := 0; r < 3; r++ {
			fmt.Fprintf(&b, "\n%d.0", r)
			for i := 1; i < cols; i++ {
				b.WriteString(",1")
			}
		}
		b.WriteString("\n")
		return []byte(b.String())
	}
	start := time.Now()
	code, msg := a.errorOf("POST", "/api/logs", wide(200_000))
	if code != 422 || !strings.Contains(msg, "200000 columns") || !strings.Contains(msg, "up to 512") {
		t.Errorf("a log with 200,000 columns: %d %q", code, msg)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("refusing it took %v", d)
	}
	if code, _ := a.errorOf("POST", "/api/logs", wide(513)); code != 422 {
		t.Errorf("a log with 513 columns: %d", code)
	}
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 0 {
		t.Errorf("logs: %+v", st.Logs)
	}
	// The widest log that is accepted.
	a.must("POST", "/api/logs", wide(512), nil)
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 1 {
		t.Errorf("a log with 512 columns was not opened: %+v", st.Logs)
	}
}
