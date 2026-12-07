package server

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
)

// The owner's list of stretches whose clock is disturbed, in the data folder
// (clock_list.go; Codex's issue 13 of the companion repository). The file
// and the digests here are made up: the owner's own stay out of every
// repository.

// clockDrive is a log of 40 rows ten to the second whose rows 11 to 20 (as
// the list counts them, under the heading) carry a clock that jumped a
// quarter of an hour ahead. Its third column has a name of its own, so that
// it can be set by hand.
func clockDrive() string {
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm),Kuehlwasser\r\n")
	for i := 0; i < 40; i++ {
		tm := float64(i) * 0.1
		if i >= 10 && i < 20 {
			tm += 900
		}
		fmt.Fprintf(&b, "%.1f,%d,%d\r\n", tm, 2000+10*i, 80+i%3)
	}
	return b.String()
}

func clockListFor(file string, rows int) string {
	return fmt.Sprintf(`{"formatVersion":1,"files":{"%x":{"dataRowCount":%d,"exclude":[{"firstDataRow":11,"lastDataRow":20}]}}}`, sha256.Sum256([]byte(file)), rows)
}

type clockState struct {
	ClockList *clockListView `json:"clockList"`
	Logs      []struct {
		ID       int      `json:"id"`
		Name     string   `json:"name"`
		Samples  int      `json:"samples"`
		Warnings []string `json:"warnings"`
	} `json:"logs"`
}

func (a *app) clockState() clockState {
	a.t.Helper()
	var st clockState
	a.must("GET", "/api/state", nil, &st)
	return st
}

// held says whether the open log of that name carries the note on a
// stretch of the list, and checks, in what the page is sent, that its rows
// are held where it does: a pause on rows 11 to 21 (as the list counts
// them), each of rows 11 to 20 at the time of row 10. Where it does not,
// rows 12 to 20 are timed by the clock they carry, without a pause.
func (a *app) held(name string) bool {
	a.t.Helper()
	for _, l := range a.clockState().Logs {
		if l.Name != name {
			continue
		}
		if l.Samples != 40 {
			a.t.Errorf("%s: %d rows open, want all 40", name, l.Samples)
		}
		noted := strings.Contains(strings.Join(l.Warnings, "\n"), "The clock exclusion list names 10 of the 40 data rows of this file")
		var ld logData
		a.must("GET", fmt.Sprintf("/api/log?id=%d", l.ID), nil, &ld)
		for i := 10; i <= 20; i++ {
			pause, still := ld.Gap[i], ld.Time[i] == ld.Time[9]
			bad := noted && (!pause || i < 20 && !still) || !noted && i >= 11 && i < 20 && (pause || still)
			if bad {
				a.t.Errorf("%s, row %d: pause %v at %.1f s (row 10 at %.1f s), note on the stretch %v", name, i+1, pause, ld.Time[i], ld.Time[9], noted)
			}
		}
		return noted
	}
	a.t.Fatalf("%s is not open", name)
	return false
}

func dataFolderWith(t *testing.T, list string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, clockListFile), []byte(list), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The list in the data folder is read at the start and used however a log
// is opened: by hand, by the watcher, from the list of the log folder, and
// when a log is read again for a column set by hand. A copy of the file with
// one figure changed gains nothing from it.
func TestTheClockExclusionListInTheDataFolderHoldsItsStretches(t *testing.T) {
	file := clockDrive()
	dir := dataFolderWith(t, clockListFor(file, 40))
	a := resultApp{app: newAppWith(t, func(c *Config) { c.DataDir = dir })}
	a.folder = filepath.Join(a.dir, "vendor-logs")
	// The folder is watched from the start: only a file that is written
	// after that is opened by itself.
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	if st := a.clockState(); st.ClockList == nil || st.ClockList.Files != 1 || st.ClockList.Rows != 10 || st.ClockList.Note != "" ||
		st.ClockList.Path != filepath.Join(dir, clockListFile) {
		t.Fatalf("the page is told %+v", st.ClockList)
	}

	a.mustUploadAs("/api/logs", "a.csv", []byte(file))
	if !a.held("a.csv") {
		t.Errorf("a log opened by hand was not held")
	}
	changed := strings.Replace(file, "\r\n0.5,2050,", "\r\n0.5,2051,", 1)
	if changed == file {
		t.Fatal("the copy was not changed")
	}
	a.mustUploadAs("/api/logs", "b.csv", []byte(changed))
	if a.held("b.csv") {
		t.Errorf("a copy with one figure changed was held")
	}

	appear(t, a.folder, "folder.csv", file)
	fid, _ := a.opened("folder.csv", 0)
	if !a.held("folder.csv") {
		t.Errorf("a log opened by the watcher was not held")
	}
	a.must("POST", "/api/logs/remove", map[string]any{"id": fid}, nil)
	a.must("POST", "/api/watch/import", map[string]any{"name": "folder.csv"}, nil)
	if !a.held("folder.csv") {
		t.Errorf("a log opened from the list of the log folder was not held")
	}

	if ans := a.setColumn("Kuehlwasser", logdata.ECT); len(ans.Reread) != 3 {
		t.Fatalf("read again: %v, want the three logs", ans.Reread)
	}
	if !a.held("a.csv") || !a.held("folder.csv") || a.held("b.csv") {
		t.Errorf("after the logs were read again for a column set by hand the stretches are held in a.csv %v, folder.csv %v, b.csv %v", a.held("a.csv"), a.held("folder.csv"), a.held("b.csv"))
	}
}

// A list with a fault is not used at all, and the page says so; the logs
// are read as they are without it.
func TestAClockExclusionListWithAFaultIsNotUsed(t *testing.T) {
	file := clockDrive()
	dir := dataFolderWith(t, strings.Replace(clockListFor(file, 40), `"formatVersion":1`, `"formatVersion":2`, 1))
	a := newAppWith(t, func(c *Config) { c.DataDir = dir })
	st := a.clockState()
	if st.ClockList == nil || !strings.Contains(st.ClockList.Note, "is not used") || !strings.Contains(st.ClockList.Note, "format version 1") || st.ClockList.Files != 0 {
		t.Fatalf("the page is told %+v", st.ClockList)
	}
	a.mustUploadAs("/api/logs", "a.csv", []byte(file))
	if a.held("a.csv") {
		t.Errorf("a list that is not used held a stretch")
	}
}

// A list with a stray bracket after it, or that names a file twice
// written alike (encoding/json kept the last one), is not used either, and
// the page says why (Codex's review of line 23ae).
func TestAClockExclusionListWithSomethingAfterItOrAFileTwiceIsNotUsed(t *testing.T) {
	file := clockDrive()
	sha := fmt.Sprintf("%x", sha256.Sum256([]byte(file)))
	twice := strings.Replace(clockListFor(file, 40), `"files":{`, `"files":{"`+sha+`":{"dataRowCount":40,"exclude":[{"firstDataRow":1,"lastDataRow":2}]},`, 1)
	for _, c := range []struct{ name, list, why string }{
		{"a stray bracket", clockListFor(file, 40) + "]", "something follows the list"},
		{"a file twice", twice, "names the file " + sha + " twice"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := dataFolderWith(t, c.list)
			a := newAppWith(t, func(cfg *Config) { cfg.DataDir = dir })
			st := a.clockState()
			if st.ClockList == nil || !strings.Contains(st.ClockList.Note, "is not used") || !strings.Contains(st.ClockList.Note, c.why) || st.ClockList.Files != 0 {
				t.Fatalf("the page is told %+v", st.ClockList)
			}
			a.mustUploadAs("/api/logs", "a.csv", []byte(file))
			if a.held("a.csv") {
				t.Errorf("a list that is not used held a stretch")
			}
		})
	}
}

// Without a list the page is told nothing about one.
func TestNoClockExclusionListIsNoNote(t *testing.T) {
	if st := newApp(t).clockState(); st.ClockList != nil {
		t.Fatalf("the page is told %+v", st.ClockList)
	}
}

// A file the list names whose rows do not line up with the list is not
// opened, and the reason is given.
func TestAFileTheClockExclusionListNamesThatDoesNotLineUpIsNotOpened(t *testing.T) {
	file := clockDrive()
	a := newAppWith(t, func(c *Config) { c.DataDir = dataFolderWith(t, clockListFor(file, 41)) })
	req, err := http.NewRequest("POST", a.ts.URL+"/api/logs", bytes.NewReader([]byte(file)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-GC8-Token", "test-token")
	req.Header.Set("X-Filename", url.PathEscape("a.csv"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 422 || !strings.Contains(string(body), "does not line up with the list") || !strings.Contains(string(body), "the list counts 41 data rows") {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	if len(a.clockState().Logs) != 0 {
		t.Errorf("the file was opened")
	}
}
