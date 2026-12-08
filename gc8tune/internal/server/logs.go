package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"gc8tune/internal/logdata"
)

const maxLogBytes = 128 << 20

type chanInfo struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Units   string `json:"units"`
	Note    string `json:"note,omitempty"`
	Derived bool   `json:"derived,omitempty"`
	// ByHand: what this column is was set by hand. SrcUnits: the unit the
	// file states for it.
	ByHand   bool   `json:"byHand,omitempty"`
	SrcUnits string `json:"srcUnits,omitempty"`
}

func infoOf(c *logdata.Channel) chanInfo {
	return chanInfo{Key: c.Key, Name: displayName(c), Units: c.Units, Note: c.Note, Derived: c.Derived, ByHand: c.ByHand, SrcUnits: c.SrcUnits}
}

type logSummary struct {
	ID       int        `json:"id"`
	Name     string     `json:"name"`
	Source   string     `json:"source"`
	Samples  int        `json:"samples"`
	Duration float64    `json:"duration"`
	Interval float64    `json:"interval"`
	Channels []chanInfo `json:"channels"`
	Warnings []string   `json:"warnings"`
	Added    time.Time  `json:"added"`
	// Fixed says why the columns of this log cannot be set by hand; empty
	// when they can.
	Fixed         string          `json:"fixed,omitempty"`
	SourceSHA     string          `json:"sourceSHA,omitempty"`
	Oxygen        *oxygenEvidence `json:"oxygen,omitempty"`
	OxygenChoices []oxygenChoice  `json:"oxygenChoices,omitempty"`
}

func summarise(e *logEntry) logSummary {
	ls := logSummary{SourceSHA: e.Log.SourceSHA, Oxygen: e.Oxygen, OxygenChoices: oxygenChoices(e), ID: e.ID, Name: e.Name, Source: e.Source, Samples: e.Log.Len(), Duration: e.Log.Duration(),
		Interval: e.Log.SampleInterval(), Warnings: e.Log.Warnings, Added: e.Added, Fixed: fixedColumns(e)}
	for _, c := range e.Log.Channels {
		ls.Channels = append(ls.Channels, infoOf(c))
	}
	return ls
}

func displayName(c *logdata.Channel) string {
	if c.Key != "" {
		if info, ok := logdata.InfoFor(c.Key); ok {
			return info.Name
		}
	}
	return c.Name
}

type logData struct {
	logSummary
	DriveDetails *logdata.DriveDetails `json:"driveDetails,omitempty"`
	Time         Floats                `json:"time"`
	Gap          []bool                `json:"gap"`
	Data         []chanData            `json:"data"`
}

type chanData struct {
	chanInfo
	Column string `json:"column"` // the column name in the file
	Values Floats `json:"values"`
}

func logView(e *logEntry) *logData {
	ld := &logData{logSummary: summarise(e), Time: e.Log.Time, Gap: e.Log.Gap, DriveDetails: e.Log.DriveDetails}
	for _, c := range e.Log.Channels {
		ld.Data = append(ld.Data, chanData{chanInfo: infoOf(c), Column: c.Name, Values: c.Data})
	}
	return ld
}

// parseLog reads a log file's bytes. A log is whatever another program wrote,
// so a fault while reading one is reported like any other unreadable file
// and never ends the program, which may be holding an unsaved draft.
//
// columns says what the owner set columns to by hand (see columns.go); nil
// for a log the program made itself.
func parseLog(name string, data []byte, columns map[string]string, clock *logdata.ClockExclusions) (l *logdata.Log, err error) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("internal error while reading %s: %v\n%s", name, v, debug.Stack())
			l, err = nil, fmt.Errorf("its layout is one this program fails on (%v); that is a defect in gc8tune, please report it", v)
		}
	}()
	return logdata.ParseCSV(name, data, logdata.Options{MaxBytes: maxLogBytes, Mapping: columns, ClockExclusions: clock})
}

// readLog reads a log file of the watched folder from disk. Only a plain
// file is read: a name that is a link, a pipe or a device leads somewhere
// else, and a file in the folder must not be a way out of it. A file larger
// than the limit is refused even if it grew after it was listed.
func readLog(path string) ([]byte, error) {
	name := filepath.Base(path)
	listed, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !listed.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file (a link, a pipe or a device), so it was not opened", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// What was opened must be the file that was looked at.
	if opened, err := f.Stat(); err != nil || !opened.Mode().IsRegular() || !os.SameFile(listed, opened) {
		return nil, fmt.Errorf("%s changed while it was being opened, so it was not read", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLogBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxLogBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", name, maxLogBytes>>20)
	}
	return data, nil
}

// maxPendingReads is how many reads of one folder may be waiting for the
// disk at once. A folder that stops answering (a network share that is gone)
// is not asked again and again.
const maxPendingReads = 3

// readFolderFile reads one file of the watched folder and gives up waiting
// after a while. It is called without the session lock, so a folder that
// does not answer cannot stop the program from answering. The reads that
// have not come back are counted for each folder: a folder chosen in place
// of one that stopped answering is read as usual.
func (sv *Server) readFolderFile(path string) ([]byte, error) {
	dir := filepath.Dir(path)
	sv.pendingMu.Lock()
	n := sv.readsPending[dir]
	if n < maxPendingReads {
		if sv.readsPending == nil {
			sv.readsPending = map[string]int{}
		}
		sv.readsPending[dir]++
	}
	sv.pendingMu.Unlock()
	if n >= maxPendingReads {
		return nil, fmt.Errorf("the folder %s is not answering: %d earlier read(s) of it have not come back", dir, n)
	}
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		defer sv.readDone(dir)
		data, err := sv.cfg.ReadFile(path)
		ch <- result{data, err}
	}()
	wait := time.NewTimer(sv.cfg.ReadWait)
	defer wait.Stop()
	select {
	case r := <-ch:
		return r.data, r.err
	case <-wait.C:
		return nil, fmt.Errorf("%s could not be read within %s; it was left alone", filepath.Base(path), sv.cfg.ReadWait)
	}
}

// readDone counts a read of a file in dir as come back.
func (sv *Server) readDone(dir string) {
	sv.pendingMu.Lock()
	defer sv.pendingMu.Unlock()
	if sv.readsPending[dir]--; sv.readsPending[dir] <= 0 {
		delete(sv.readsPending, dir)
	}
}

// readNamedLog turns the bytes of a file into a log. It touches nothing of
// the session, so it runs without the session lock. clock is the owner's
// list of disturbed clock stretches (see clock_list.go); nil for a log the
// program made itself, which the list cannot name.
func readNamedLog(name string, data []byte, columns map[string]string, clock *logdata.ClockExclusions) (*logdata.Log, error) {
	l, err := parseLog(name, data, columns, clock)
	if err != nil {
		return nil, fmt.Errorf("%s could not be read as a log: %w", name, err)
	}
	if l.Len() < 2 {
		return nil, fmt.Errorf("%s holds no samples", name)
	}
	return l, nil
}

// putLog opens a log that was read. A log with the same key (the path of a
// file in the watched folder) is replaced. raw is the bytes it was read
// from, kept for a log whose columns can be set by hand.
func (s *session) putLog(name, source, key string, l *logdata.Log, raw []byte) *logEntry {
	if key != "" {
		for _, e := range s.logs {
			if e.Key == key {
				s.noteReadAgain(e, false)
				e.Log, e.Added, e.Raw = l, time.Now(), raw
				s.bindOxygen(e)
				return e
			}
		}
	}
	return s.addLog(name, source, key, l, raw)
}

// importLog opens a log the program made itself (a recording of the live
// link, a recording of the simulated car). It is read as the program wrote
// it: what the owner set columns of other loggers to does not apply.
func (s *session) importLog(name, source, key string, data []byte) (*logEntry, error) {
	l, err := readNamedLog(name, data, nil, nil)
	if err != nil {
		return nil, err
	}
	return s.putLog(name, source, key, l, nil), nil
}

// watcher follows a folder (normally the vendor program's "Data Logs"
// folder) and imports logs that appear in it.
type watcher struct {
	Dir string `json:"dir"`
	On  bool   `json:"on"`
	// Since is the moment watching began: when the switch was turned on or
	// the folder was chosen, whichever came last.
	Since    time.Time `json:"since"`
	Imported int       `json:"imported"`
	// Error is trouble with the folder itself, or with reading a file of it
	// that is tried again at the next look.
	Error  string `json:"error,omitempty"`
	Exists bool   `json:"exists"`
	// NotOpened names the new files that were not opened, each with the
	// reason, the latest first; NotOpenedMore counts those it leaves out.
	// A file stays named for as long as it stays as it was. Choosing a
	// folder or turning the switch starts the list again.
	NotOpened     []notOpened `json:"notOpened,omitempty"`
	NotOpenedMore int         `json:"notOpenedMore,omitempty"`

	stamps map[string]fileStamp
	done   map[string]fileStamp
	// present holds the files of the folder, each as it was, when watching
	// began, read as the switch was turned on or the folder was chosen. A
	// file that lay in the folder then is not new while it stays as it
	// was, whatever its time stamp says (line 23az: a log written just
	// after the switch was turned on carried a stamp from just before that
	// moment, and was taken for one that lay there already). nil while the
	// folder has not been read since watching began; the first look that
	// reads it fills it (see scan).
	present map[string]fileStamp
	// passed holds every new file that was not opened, the latest first.
	passed []notOpened
	// gen counts the changes to the folder and to the switch. A look at
	// the folder that began before the last change is thrown away.
	gen int
	// told is the status as the windows were last told it (see tellWatch).
	told string
}

type fileStamp struct {
	size int64
	mod  time.Time
}

// notOpened is a new file of the watched folder that was not opened by
// itself: it is not a log, it is empty or it is too large.
type notOpened struct {
	Name   string    `json:"name"`
	Reason string    `json:"reason"` // a sentence that names the file
	st     fileStamp // the file as it was when it was looked at
}

// maxNotOpenedShown is how many of these files the status names. The status
// goes out with most answers, so it stays small whatever lands in the folder.
const maxNotOpenedShown = 10

// setNotOpened takes the new files that were not opened, the latest first,
// and puts the first of them into the status.
func (w *watcher) setNotOpened(all []notOpened) {
	w.passed, w.NotOpened, w.NotOpenedMore = all, nil, 0
	switch {
	case len(all) > maxNotOpenedShown:
		w.NotOpened, w.NotOpenedMore = all[:maxNotOpenedShown:maxNotOpenedShown], len(all)-maxNotOpenedShown
	case len(all) > 0:
		w.NotOpened = all
	}
}

// tellWatch sends the status of the watcher to every window, over the stream
// that carries the status of the live link, whenever it says something else
// than it did when it was last sent: a log was opened, a new file was not
// opened, the folder cannot be read, the folder or the switch was changed.
// No page asks for any of that; a page that is told asks for the state and
// draws it. It is called with the session lock held.
func (sv *Server) tellWatch() {
	b, err := json.Marshal(plain(reflectValue(sv.watch)))
	if err != nil || string(b) == sv.watch.told {
		return
	}
	sv.watch.told = string(b)
	sv.live.publish("watch", sv.watch)
}

type folderFile struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Open     bool      `json:"open"`
}

// folderListing distinguishes a name seen in the directory from a readable
// CSV. An entry's metadata can be temporarily unavailable on a shared folder.
type folderListing struct {
	files      []folderFile
	unreadable []string
}

// A real file size is nonnegative. A listed name with no metadata also
// counts as present, until a successful listing no longer includes it.
const unreadableSize = -1

func (l folderListing) stamps() map[string]fileStamp {
	out := make(map[string]fileStamp, len(l.files)+len(l.unreadable))
	for _, f := range l.files {
		out[f.Name] = fileStamp{f.Size, f.Modified}
	}
	for _, name := range l.unreadable {
		out[name] = fileStamp{size: unreadableSize}
	}
	return out
}

// listFolder lists plain CSV files. Links, pipes and devices are excluded.
func listFolder(dir string) (folderListing, error) {
	var listing folderListing
	entries, err := os.ReadDir(dir)
	if err != nil {
		return listing, err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.EqualFold(filepath.Ext(e.Name()), ".csv") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			listing.unreadable = append(listing.unreadable, e.Name())
			continue
		}
		if fi.Mode().IsRegular() {
			listing.files = append(listing.files, folderFile{Name: e.Name(), Size: fi.Size(), Modified: fi.ModTime()})
		}
	}
	files := listing.files
	sort.Slice(files, func(i, j int) bool { return files[i].Modified.After(files[j].Modified) })
	return listing, nil
}

// scan imports files that were not in the folder when watching began
// (watcher.present), or have changed since, and whose size and time stamp
// have stopped changing, which is how a finished recording looks from
// outside. A new file that is not
// opened (it is not a log, it is empty, it is too large) is named in the
// status with the reason, and stays named until it changes.
//
// The folder is looked at and its files are read without the session lock:
// a folder that does not answer must not stop the program from answering,
// with a draft in memory that has not been written yet. Only one scan runs
// at a time (the watch loop), so the maps it works from do not change under
// it; a change to the folder or the switch in the meantime voids the look.
func (sv *Server) scan() {
	sv.mu.Lock()
	w := sv.watch
	dir, on, since, gen := w.Dir, w.On, w.Since, w.gen
	stamps, done, present := w.stamps, w.done, w.present
	columns, columnsRev := sv.mapping(), sv.columnsRev
	sv.mu.Unlock()

	_, err := os.Stat(dir)
	exists := err == nil && dir != ""
	type found struct {
		name, path string
		st         fileStamp
		data       []byte
		log        *logdata.Log
		readErr    error // the file could not be read: tried again at the next look
		logErr     error // the file is not a log, is empty or is too large: not tried again while it stays as it is
	}
	var (
		listErr error
		next    map[string]fileStamp
		got     []found
	)
	if on {
		var listing folderListing
		if listing, listErr = listFolder(dir); listErr == nil {
			next = listing.stamps()
			if present == nil {
				// The folder was not read when watching began: a file
				// with a time stamp from before that moment counts as one
				// that lay in it then.
				present = maps.Clone(next)
				maps.DeleteFunc(present, func(_ string, st fileStamp) bool {
					return st.size != unreadableSize && !st.mod.Before(since)
				})
			}
			for _, f := range listing.files {
				st := next[f.Name]
				if was, ok := present[f.Name]; ok && (was == st || was.size == unreadableSize) {
					continue
				}
				if prev, ok := stamps[f.Name]; !ok || prev != st || done[f.Name] == st {
					continue
				}
				it := found{name: f.Name, path: filepath.Join(dir, f.Name), st: st}
				switch {
				case f.Size == 0:
					it.logErr = fmt.Errorf("%s is empty", f.Name)
				case f.Size > maxLogBytes:
					it.logErr = fmt.Errorf("%s is larger than %d MB", f.Name, maxLogBytes>>20)
				default:
					if it.data, it.readErr = sv.readFolderFile(it.path); it.readErr == nil {
						it.log, it.logErr = sv.readFile(it.name, it.data, columns)
					}
				}
				got = append(got, it)
			}
		}
	}

	sv.mu.Lock()
	defer sv.mu.Unlock()
	if w.gen != gen {
		return
	}
	// What this look changes in the status is sent to the windows.
	defer sv.tellWatch()
	w.Exists = exists
	if !on {
		return
	}
	if listErr != nil {
		w.Error = listErr.Error()
		return
	}
	w.Error = ""
	if w.present == nil {
		w.present = present
	}
	// Once the initial file disappears or changes, it can never become the
	// initial file again just by reusing its old timestamp and size.
	for name, was := range w.present {
		st, listed := next[name]
		switch {
		case !listed:
			delete(w.present, name)
		case st.size == unreadableSize:
			continue
		case was.size == unreadableSize:
			w.present[name] = st
		case st != was:
			delete(w.present, name)
		}
	}
	maps.DeleteFunc(w.done, func(name string, processed fileStamp) bool {
		st, listed := next[name]
		return !listed || (st.size != unreadableSize && st != processed)
	})
	var passed []notOpened
	named := map[string]bool{}
	for _, it := range got {
		if it.readErr == nil && it.logErr == nil && it.log != nil {
			// A column may have been set by hand while the file was read.
			it.log, it.logErr = sv.asSetNow(it.name, it.data, it.log, columnsRev)
		}
		switch {
		case it.readErr != nil:
			w.Error = it.readErr.Error()
		case it.logErr != nil:
			// The file is not looked at again while it stays as it is, so
			// the reason is kept for as long: in the status, and in the
			// program's own output.
			w.done[it.name] = it.st
			passed = append(passed, notOpened{Name: it.name, Reason: it.logErr.Error(), st: it.st})
			named[it.name] = true
			log.Printf("log folder: a new file was not opened: %v", it.logErr)
		default:
			w.done[it.name] = it.st
			sv.s.putLog(it.name, "folder", it.path, it.log, it.data)
			w.Imported++
		}
	}
	// A file named at an earlier look stays named while it is as it was
	// then. One that changed is looked at afresh; one that is gone is not
	// spoken of any more.
	for _, p := range w.passed {
		st, listed := next[p.Name]
		if listed && (st == p.st || st.size == unreadableSize) && !named[p.Name] {
			passed = append(passed, p)
		}
	}
	w.setNotOpened(passed)
	w.stamps = next
}

func (sv *Server) watchLoop() {
	t := time.NewTicker(sv.cfg.WatchInterval)
	defer t.Stop()
	for {
		select {
		case <-sv.done:
			return
		case <-t.C:
			sv.scanSafely()
		}
	}
}

// scanSafely keeps a fault in one look at the folder from ending the
// program: this loop runs on its own, outside any request.
func (sv *Server) scanSafely() {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("internal error while looking for new logs: %v\n%s", v, debug.Stack())
		}
	}()
	sv.scan()
}

// importFromFolder opens one file of the watched folder by name. Only what
// the folder list offers is accepted: a plain name ending in .csv, of a
// plain file. It is called without the session lock and takes it only to
// open the log once the file is read.
func (sv *Server) importFromFolder(name string) (*logEntry, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) ||
		!strings.EqualFold(filepath.Ext(name), ".csv") || reservedName(name) {
		return nil, fmt.Errorf("not the name of a log file in this folder")
	}
	sv.mu.Lock()
	dir := sv.watch.Dir
	sv.mu.Unlock()
	if dir == "" {
		return nil, fmt.Errorf("no folder is chosen")
	}
	path := filepath.Join(dir, name)
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a plain file (a link, a pipe or a device), so it was not opened", name)
	}
	if fi.Size() > maxLogBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", name, maxLogBytes>>20)
	}
	data, err := sv.readFolderFile(path)
	if err != nil {
		return nil, err
	}
	columns, columnsRev := sv.mappingNow()
	l, err := sv.readFile(name, data, columns)
	if err != nil {
		return nil, err
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.watch.Dir != dir {
		return nil, fmt.Errorf("another folder was chosen while %s was being read", name)
	}
	if l, err = sv.asSetNow(name, data, l, columnsRev); err != nil {
		return nil, err
	}
	return sv.s.putLog(name, "folder", path, l, data), nil
}
