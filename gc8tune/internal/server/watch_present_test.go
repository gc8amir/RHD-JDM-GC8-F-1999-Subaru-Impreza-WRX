package server

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

// newAppLookingByHand is newApp with a watcher that looks at the folder only
// when the test says so (sv.scan), so that the order of looks and files is
// the test's.
func newAppLookingByHand(t *testing.T) *app {
	t.Helper()
	a := newAppWith(t, func(cfg *Config) { cfg.WatchInterval = time.Hour })
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	return a
}

// publishStamped puts a file into dir with the given time stamp the way a copy
// that keeps its date arrives: written elsewhere, then renamed into dir
// whole.
func publishStamped(t *testing.T, dir, name, body string, stamp time.Time) {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(p, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
}

// watchSince is the moment watching began.
func watchSince(a *app) time.Time {
	a.sv.mu.Lock()
	defer a.sv.mu.Unlock()
	return a.sv.watch.Since
}

// lookTimes has the watcher look at the folder n times.
func lookTimes(a *app, n int) {
	for i := 0; i < n; i++ {
		a.sv.scan()
	}
}

// openSorted is openLogs in the order of their names.
func openSorted(a *app) []string {
	names := openLogs(a)
	sort.Strings(names)
	return names
}

// Line 23az: a log written just after "Open new logs as they appear" was
// ticked can carry a time stamp from just before that moment (on Linux the
// kernel stamps files from a clock that moves in steps), and a copy keeps
// the date it had. What lay in the folder when the box was ticked is known
// from the list read then, not from time stamps (Codex's review of 20:37
// UTC on issue 13 found both errors of time stamps: new logs missed, an old
// one with a clock ahead opened). A log that was not in that list is opened
// whatever its stamp: one 1 ms before the box was ticked, a day before, the
// stamp of a log that lay there, or a later one; so is one that lay there
// and changed, also with a stamp from before the box was ticked. That holds
// whether the folder was looked at before the logs appeared or not. A log
// that lay there is left alone while it stays as it was, also with a stamp
// ahead of this computer's clock. Each log is opened once it has stopped
// changing, as before. A log written while the box was unticked lay there
// when it is ticked again.
func TestALogThatAppearsAfterTheBoxIsTickedIsOpenedWhateverItsTimeStamp(t *testing.T) {
	for _, lookFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("looked at before the logs appeared: %v", lookFirst), func(t *testing.T) {
			a := newAppLookingByHand(t)
			dir := filepath.Join(a.dir, "vendor-logs")
			now := time.Now()
			old := now.Add(-time.Hour)
			publishStamped(t, dir, "ahead.csv", smallLog, now.Add(time.Hour))
			publishStamped(t, dir, "grown.csv", smallLog, old)
			a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
			if lookFirst {
				lookTimes(a, 1)
			}
			since := watchSince(a)
			just := since.Add(-time.Millisecond)
			publishStamped(t, dir, "new.csv", smallLog, just)
			publishStamped(t, dir, "kept-date.csv", smallLog, since.Add(-24*time.Hour))
			publishStamped(t, dir, "twin.csv", smallLog, old)
			publishStamped(t, dir, "later.csv", smallLog, since.Add(time.Second))
			publishStamped(t, dir, "grown.csv", smallLog+"0.3,1300,0.8\n", just)
			lookTimes(a, 1)
			if got := openLogs(a); len(got) != 0 {
				t.Errorf("at the first look that found the logs: opened %v", got)
			}
			lookTimes(a, 2)
			if got, want := openSorted(a), []string{"grown.csv", "kept-date.csv", "later.csv", "new.csv", "twin.csv"}; !reflect.DeepEqual(got, want) {
				t.Errorf("opened %v, want %v", got, want)
			}
			a.must("POST", "/api/watch", map[string]any{"on": false}, nil)
			publishStamped(t, dir, "between.csv", smallLog, time.Now())
			a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
			lookTimes(a, 3)
			if got := openLogs(a); len(got) != 5 {
				t.Errorf("after the box was ticked again: opened %v", got)
			}
		})
	}
}

// The same holds for a folder chosen while the box is ticked: what lies in
// it then is left alone, also with a stamp ahead of this computer's clock,
// and a log that appears afterwards is opened, also with a stamp from just
// before the folder was chosen.
func TestALogThatAppearsAfterTheFolderIsChosenIsOpenedWhateverItsTimeStamp(t *testing.T) {
	a := newAppLookingByHand(t)
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	other := filepath.Join(a.dir, "other-logs")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	publishStamped(t, other, "ahead.csv", smallLog, time.Now().Add(time.Hour))
	a.must("POST", "/api/watch", map[string]any{"dir": other}, nil)
	publishStamped(t, other, "new.csv", smallLog, watchSince(a).Add(-time.Millisecond))
	lookTimes(a, 3)
	if got := openLogs(a); !reflect.DeepEqual(got, []string{"new.csv"}) {
		t.Errorf("opened %v, want [new.csv]", got)
	}
}

// Where the folder cannot be read when the box is ticked (projectLAMBDA
// creates it the first time it saves a log), the first look that can read
// it takes a log with a time stamp from before that moment for one that lay
// there already, and a later one for a new one. From that look on, what lay
// there is known: a log that appears afterwards is opened whatever its
// stamp.
func TestAFolderUnreadWhenTheBoxWasTickedIsJudgedByTimeStampsOnlyAtTheFirstLook(t *testing.T) {
	a := newAppLookingByHand(t)
	dir := filepath.Join(a.dir, "vendor-logs")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	since := watchSince(a)
	lookTimes(a, 1)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	publishStamped(t, dir, "before.csv", smallLog, since.Add(-time.Hour))
	publishStamped(t, dir, "after.csv", smallLog, since.Add(time.Second))
	lookTimes(a, 3)
	if got := openLogs(a); !reflect.DeepEqual(got, []string{"after.csv"}) {
		t.Errorf("at the first looks that could read the folder: opened %v", got)
	}
	publishStamped(t, dir, "late.csv", smallLog, since.Add(-time.Millisecond))
	lookTimes(a, 3)
	if got, want := openSorted(a), []string{"after.csv", "late.csv"}; !reflect.DeepEqual(got, want) {
		t.Errorf("afterwards: opened %v, want %v", got, want)
	}
}
