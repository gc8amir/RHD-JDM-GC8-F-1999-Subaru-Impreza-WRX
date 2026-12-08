package server

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Line 23bq of WORKLOG.md (Codex's PR 29): the watched folder can list a
// name whose size and time stamp cannot be read for a while (on Linux, a
// folder that may be read but not searched). These tests make that happen
// with the folder's permissions, so they run on Linux under an account
// that the permissions hold for; they are skipped elsewhere and as root.

// hideMetadata lets the names of dir be read but not their size or time
// stamp, until the returned function is called.
func hideMetadata(t *testing.T, dir string) (restore func()) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("needs Linux folder permissions")
	}
	if err := os.Chmod(dir, 0o400); err != nil {
		t.Fatal(err)
	}
	restore = func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	entries, err := os.ReadDir(dir)
	if err != nil {
		restore()
		t.Fatalf("cannot list the folder: %v", err)
	}
	for _, e := range entries {
		if _, err := e.Info(); !errors.Is(err, fs.ErrPermission) {
			restore()
			t.Skip("this account can read the size and time stamp anyway")
		}
	}
	return restore
}

func watchedNotOpened(t *testing.T, a *app) []string {
	t.Helper()
	var st struct {
		Watch struct {
			NotOpened []struct {
				Name string `json:"name"`
			} `json:"notOpened"`
		} `json:"watch"`
	}
	a.must("GET", "/api/state", nil, &st)
	var names []string
	for _, f := range st.Watch.NotOpened {
		names = append(names, f.Name)
	}
	return names
}

// A file that lay there, a log that was opened and a file named as not
// opened stay as they were through looks that cannot read their size and
// time stamp: none of them is new when those can be read again.
func TestWatcherForgetsNothingWhileMetadataIsUnavailable(t *testing.T) {
	a := newAppLookingByHand(t)
	dir := t.TempDir()
	stamp := time.Now().Add(-24 * time.Hour)
	publishStamped(t, dir, "old.csv", smallLog, stamp)
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	publishStamped(t, dir, "new.csv", strings.ReplaceAll(smallLog, "1000", "2000"), stamp)
	publishStamped(t, dir, "junk.csv", "not a log at all\n", stamp)
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 1)
	if got := watchedNotOpened(t, a); len(got) != 1 || got[0] != "junk.csv" {
		t.Fatalf("named as not opened: %v", got)
	}

	restore := hideMetadata(t, dir)
	lookTimes(a, 2)
	if got := watchedNotOpened(t, a); len(got) != 1 || got[0] != "junk.csv" {
		t.Fatalf("named as not opened while the size and time stamp cannot be read: %v", got)
	}
	restore()
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 1)
	if got := openSorted(a); len(got) != 1 || got[0] != "new.csv" {
		t.Fatalf("open logs: %v", got)
	}
	if got := watchedNotOpened(t, a); len(got) != 1 || got[0] != "junk.csv" {
		t.Fatalf("named as not opened afterwards: %v", got)
	}
}

// Where the folder cannot be read when watching begins, a name whose size
// and time stamp cannot be read at the first look that reads the folder
// counts as one that lay there, whatever its time stamp turns out to be.
func TestNameWithoutMetadataAtTheFirstLookLayThere(t *testing.T) {
	a := newAppLookingByHand(t)
	dir := t.TempDir()
	// A stamp after watching began: judged by its stamp it would be new.
	publishStamped(t, dir, "drive.csv", smallLog, time.Now().Add(time.Hour))
	a.must("POST", "/api/watch", map[string]any{"dir": dir}, nil)
	if runtime.GOOS != "linux" {
		t.Skip("needs Linux folder permissions")
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if _, err := os.ReadDir(dir); err == nil {
		os.Chmod(dir, 0o700)
		t.Skip("this account can read the folder anyway")
	}
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	a.sv.mu.Lock()
	unread := a.sv.watch.present == nil
	a.sv.mu.Unlock()
	if !unread {
		t.Fatal("the folder was read when watching began")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	restore := hideMetadata(t, dir)
	lookTimes(a, 1)
	restore()
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 0)
	if got := openLogs(a); len(got) != 0 {
		t.Fatalf("logs opened by themselves: %v", got)
	}
}

// The first size and time stamp that can be read are taken for how such a
// file lay there: once they change, it is new.
func TestNameWithoutMetadataIsNewOnceItChanges(t *testing.T) {
	a := newAppLookingByHand(t)
	dir := t.TempDir()
	stamp := time.Now().Add(-24 * time.Hour)
	publishStamped(t, dir, "drive.csv", smallLog, stamp)
	restore := hideMetadata(t, dir)
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	restore()
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 0)
	changed := strings.ReplaceAll(smallLog, "1000", "3000") + "0.3,1300,0.8\n"
	publishStamped(t, dir, "drive.csv", changed, stamp.Add(time.Second))
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 1)
	checkWatchedDriveBytes(t, a, changed)
}
