package server

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestWatcherOpensReappearingDriveWithReusedStamp(t *testing.T) {
	for _, previous := range []string{"already present", "auto-opened", "unreadable contents"} {
		t.Run(previous, func(t *testing.T) {
			a := newAppLookingByHand(t)
			dir := t.TempDir()
			const name = "drive.csv"
			stamp := time.Now().Truncate(time.Second).Add(-24 * time.Hour)
			first := smallLog
			if previous == "unreadable contents" {
				first = strings.Repeat("x", len(smallLog))
			}
			expectedCount := 0
			if previous == "already present" {
				publishStamped(t, dir, name, first, stamp)
			}
			a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
			if previous != "already present" {
				publishStamped(t, dir, name, first, stamp)
				if previous == "auto-opened" {
					expectedCount = 1
				}
			}
			lookTimes(a, 3)
			checkWatchImportCount(t, a, expectedCount)

			// The disappearance was actually observed. The incoming file has the
			// same name, size and modification time, but different measurements.
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
			lookTimes(a, 1)
			replacement := strings.ReplaceAll(smallLog, "1000", "3000")
			publishStamped(t, dir, name, replacement, stamp)
			lookTimes(a, 1)
			checkWatchImportCount(t, a, expectedCount)
			lookTimes(a, 3)
			checkWatchImportCount(t, a, expectedCount+1)
			checkWatchedDriveBytes(t, a, replacement)
		})
	}
}

func TestWatcherKeepsListedNameWhileMetadataIsUnavailable(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux directory search permissions")
	}
	a := newAppLookingByHand(t)
	dir := t.TempDir()
	stamp := time.Now().Add(-24 * time.Hour)
	publishStamped(t, dir, "existing.csv", smallLog, stamp)
	if err := os.Chmod(dir, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0700) })
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("cannot list the filename: %v", err)
	}
	if _, err := entries[0].Info(); !errors.Is(err, fs.ErrPermission) {
		t.Skip("filesystem or account allows reading entry metadata")
	}
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	publishStamped(t, dir, "new.csv", smallLog, stamp)
	lookTimes(a, 3)
	if got := openSorted(a); len(got) != 1 || got[0] != "new.csv" {
		t.Fatalf("logs after metadata access returned: %v", got)
	}
}

func checkWatchImportCount(t *testing.T, a *app, want int) {
	t.Helper()
	var view watchView
	a.must("GET", "/api/watch", nil, &view)
	if view.Watch.Imported != want {
		t.Fatalf("counted %d automatic imports, want %d", view.Watch.Imported, want)
	}
}

func checkWatchedDriveBytes(t *testing.T, a *app, want string) {
	t.Helper()
	var state struct{ Logs []logSummary }
	a.must("GET", "/api/state", nil, &state)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(want)))
	if len(state.Logs) != 1 || state.Logs[0].SourceSHA != digest {
		t.Fatalf("expected open drive with SHA-256 %s, got %+v", digest, state.Logs)
	}
}

func TestWatcherReadsDriveWhoseFirstStampReturns(t *testing.T) {
	a := newAppLookingByHand(t)
	dir := t.TempDir()
	const name = "drive.csv"
	stamp := time.Now().Truncate(time.Second).Add(-24 * time.Hour)
	publishStamped(t, dir, name, smallLog, stamp)
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 0)

	updated := strings.ReplaceAll(smallLog, "1000", "2000")
	publishStamped(t, dir, name, updated, stamp.Add(time.Second))
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 1)
	checkWatchedDriveBytes(t, a, updated)

	// The latest stamp changed even though the file has its original date again.
	replacement := strings.ReplaceAll(smallLog, "1000", "3000")
	publishStamped(t, dir, name, replacement, stamp)
	lookTimes(a, 1)
	checkWatchImportCount(t, a, 1)
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 2)
	checkWatchedDriveBytes(t, a, replacement)
}

func TestWatcherReenableObservesAbsentDrive(t *testing.T) {
	a := newAppLookingByHand(t)
	dir := t.TempDir()
	const name = "drive.csv"
	stamp := time.Now().Truncate(time.Second).Add(-24 * time.Hour)
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": true}, nil)
	publishStamped(t, dir, name, smallLog, stamp)
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 1)
	checkWatchedDriveBytes(t, a, smallLog)

	a.must("POST", "/api/watch", map[string]any{"on": false}, nil)
	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	// The activation snapshot sees the empty directory. An incoming drive
	// with the previous file's size and date still needs two new scans.
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	replacement := strings.ReplaceAll(smallLog, "1000", "3000")
	publishStamped(t, dir, name, replacement, stamp)
	lookTimes(a, 1)
	checkWatchImportCount(t, a, 1)
	lookTimes(a, 3)
	checkWatchImportCount(t, a, 2)
	checkWatchedDriveBytes(t, a, replacement)
}
