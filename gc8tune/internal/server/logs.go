package server

import (
	"fmt"
	"io"
	"log"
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
}

func summarise(e *logEntry) logSummary {
	ls := logSummary{ID: e.ID, Name: e.Name, Source: e.Source, Samples: e.Log.Len(), Duration: e.Log.Duration(),
		Interval: e.Log.SampleInterval(), Warnings: e.Log.Warnings, Added: e.Added}
	for _, c := range e.Log.Channels {
		ls.Channels = append(ls.Channels, chanInfo{Key: c.Key, Name: displayName(c), Units: c.Units, Note: c.Note, Derived: c.Derived})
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
	Time Floats     `json:"time"`
	Gap  []bool     `json:"gap"`
	Data []chanData `json:"data"`
}

type chanData struct {
	chanInfo
	Column string `json:"column"` // the column name in the file
	Values Floats `json:"values"`
}

func logView(e *logEntry) *logData {
	ld := &logData{logSummary: summarise(e), Time: e.Log.Time, Gap: e.Log.Gap}
	for _, c := range e.Log.Channels {
		ld.Data = append(ld.Data, chanData{chanInfo: chanInfo{Key: c.Key, Name: displayName(c), Units: c.Units, Note: c.Note, Derived: c.Derived}, Column: c.Name, Values: c.Data})
	}
	return ld
}

// parseLog reads a log file's bytes. A log is whatever another program wrote,
// so a fault while reading one is reported like any other unreadable file
// and never ends the program, which may be holding an unsaved draft.
func parseLog(name string, data []byte) (l *logdata.Log, err error) {
	defer func() {
		if v := recover(); v != nil {
			log.Printf("internal error while reading %s: %v\n%s", name, v, debug.Stack())
			l, err = nil, fmt.Errorf("its layout is one this program fails on (%v); that is a defect in gc8tune, please report it", v)
		}
	}()
	return logdata.ParseCSV(name, data, logdata.Options{MaxBytes: maxLogBytes})
}

// readLog reads a log file from disk, refusing one that is larger than the
// limit even if it grew after it was listed.
func readLog(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLogBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxLogBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", filepath.Base(path), maxLogBytes>>20)
	}
	return data, nil
}

func (s *session) importLog(name, source, key string, data []byte) (*logEntry, error) {
	l, err := parseLog(name, data)
	if err != nil {
		return nil, fmt.Errorf("%s could not be read as a log: %w", name, err)
	}
	if l.Len() < 2 {
		return nil, fmt.Errorf("%s holds no samples", name)
	}
	if key != "" {
		for _, e := range s.logs {
			if e.Key == key {
				e.Log, e.Added = l, time.Now()
				return e, nil
			}
		}
	}
	return s.addLog(name, source, key, l), nil
}

// watcher follows a folder (normally the vendor program's "Data Logs"
// folder) and imports logs that appear in it.
type watcher struct {
	Dir      string    `json:"dir"`
	On       bool      `json:"on"`
	Since    time.Time `json:"since"`
	Imported int       `json:"imported"`
	Error    string    `json:"error,omitempty"`
	Exists   bool      `json:"exists"`

	stamps map[string]fileStamp
	done   map[string]fileStamp
}

type fileStamp struct {
	size int64
	mod  time.Time
}

type folderFile struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Open     bool      `json:"open"`
}

func (w *watcher) list() ([]folderFile, error) {
	ents, err := os.ReadDir(w.Dir)
	if err != nil {
		return nil, err
	}
	var out []folderFile
	for _, e := range ents {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".csv") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, folderFile{Name: e.Name(), Size: fi.Size(), Modified: fi.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}

// scan imports files that are new since watching began and whose size has
// stopped changing, which is how a finished recording looks from outside.
func (sv *Server) scan() {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	w := sv.watch
	_, err := os.Stat(w.Dir)
	w.Exists = err == nil
	if !w.On {
		return
	}
	files, err := w.list()
	if err != nil {
		w.Error = err.Error()
		return
	}
	w.Error = ""
	next := map[string]fileStamp{}
	for _, f := range files {
		st := fileStamp{f.Size, f.Modified}
		next[f.Name] = st
		if f.Modified.Before(w.Since) || f.Size == 0 || f.Size > maxLogBytes {
			continue
		}
		if prev, ok := w.stamps[f.Name]; !ok || prev != st || w.done[f.Name] == st {
			continue
		}
		path := filepath.Join(w.Dir, f.Name)
		data, err := readLog(path)
		if err != nil {
			w.Error = err.Error()
			continue
		}
		w.done[f.Name] = st
		if _, err := sv.s.importLog(f.Name, "folder", path, data); err != nil {
			w.Error = err.Error()
			continue
		}
		w.Imported++
	}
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
// the folder list offers is accepted: a plain name ending in .csv.
func (sv *Server) importFromFolder(name string) (*logEntry, error) {
	if name == "" || name != filepath.Base(name) || strings.ContainsAny(name, `/\:`) ||
		!strings.EqualFold(filepath.Ext(name), ".csv") || reservedName(name) {
		return nil, fmt.Errorf("not the name of a log file in this folder")
	}
	path := filepath.Join(sv.watch.Dir, name)
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", name)
	}
	if fi.Size() > maxLogBytes {
		return nil, fmt.Errorf("%s is larger than %d MB", name, maxLogBytes>>20)
	}
	data, err := readLog(path)
	if err != nil {
		return nil, err
	}
	return sv.s.importLog(name, "folder", path, data)
}
