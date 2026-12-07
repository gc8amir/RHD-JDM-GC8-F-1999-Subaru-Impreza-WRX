package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gc8tune/internal/logdata"
)

// What the owner said a column of a log is.
//
// The program recognises the columns of a log by their names. A logger may
// name a column in a way it does not know, or in a way it takes for
// something else. The owner can then say what a column is, or that it is
// not to be used. Such a setting goes by the name of the column, holds for
// every log with a column of that name, and is kept in the data folder so
// that the next log of the same logger is read the same way.
//
// The importer believes a setting within limits (see logdata.Options): a
// column set by hand has to pass what every column of that channel has to
// pass, and its readings must be ones the channel can read on this engine.
//
// The logs the program made itself (a recording of the live link, the
// demonstration drives) are read as the program wrote them, whatever the
// settings say.

// columnSetting is one column that was set by hand.
type columnSetting struct {
	Column string `json:"column"` // the name of the column, as it was written when it was set
	As     string `json:"as"`     // the key of a channel, or "-" for a column that is not used
}

// columnsFile is the file in the data folder that keeps the settings.
const columnsFile = "columns.json"

// maxColumnSettings bounds the number of settings that are kept. A log has
// at most logdata.MaxColumns columns; a few loggers' worth is plenty. (A
// variable so that a test can reach the bound.)
var maxColumnSettings = 2000

type columnsOnDisk struct {
	Columns []columnSetting `json:"columns"`
}

// loadColumns reads the settings an earlier run kept. A file that is not
// there is no settings; a file that cannot be read is said so and left as
// it is until a setting is made.
func loadColumns(path string) (map[string]columnSetting, error) {
	out := map[string]columnSetting{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	var disk columnsOnDisk
	if err := json.Unmarshal(data, &disk); err != nil {
		return out, fmt.Errorf("%s does not hold what this program wrote there (%v)", filepath.Base(path), err)
	}
	for _, c := range disk.Columns {
		n := logdata.Normalize(c.Column)
		if _, known := logdata.InfoFor(c.As); n == "" || (!known && c.As != "-") || len(out) >= maxColumnSettings {
			continue
		}
		out[n] = c
	}
	return out, nil
}

// columnsList returns the settings in the order of their column names.
func (sv *Server) columnsList() []columnSetting {
	out := make([]columnSetting, 0, len(sv.columns))
	for _, c := range sv.columns {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Column), strings.ToLower(out[j].Column)
		if a != b {
			return a < b
		}
		return out[i].Column < out[j].Column
	})
	return out
}

// saveColumns writes the settings to the data folder: to a file beside the
// one that is kept, which then takes its place, so that a write that fails
// half way leaves the settings of before.
func (sv *Server) saveColumns() error {
	data, err := json.MarshalIndent(columnsOnDisk{Columns: sv.columnsList()}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(sv.cfg.DataDir, 0o755); err != nil {
		return err
	}
	path := filepath.Join(sv.cfg.DataDir, columnsFile)
	tmp, err := os.CreateTemp(sv.cfg.DataDir, columnsFile+".*.tmp")
	if err != nil {
		return err
	}
	_, err = writeTo(tmp, append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// mapping returns the settings as the importer takes them: the name of a
// column as logdata.Normalize reads it, and what it is. The caller holds
// the lock; the map is a copy and may be used without it.
func (sv *Server) mapping() map[string]string {
	if len(sv.columns) == 0 {
		return nil
	}
	m := make(map[string]string, len(sv.columns))
	for n, c := range sv.columns {
		m[n] = c.As
	}
	return m
}

// mappingNow is mapping for a caller that does not hold the lock. It also
// returns the state of the settings, to be compared when the log that was
// read with them is opened (see asSetNow).
func (sv *Server) mappingNow() (map[string]string, int) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.mapping(), sv.columnsRev
}

// asSetNow returns a log read with the settings as they are now. A file is
// read without the lock, which can take a while; a column may be set in the
// meantime. The log is then read once more, with the lock held.
func (sv *Server) asSetNow(name string, data []byte, l *logdata.Log, rev int) (*logdata.Log, error) {
	if rev == sv.columnsRev {
		return l, nil
	}
	return readNamedLog(name, data, sv.mapping())
}

// fixedColumns says why the columns of a log cannot be set by hand, or "".
func fixedColumns(e *logEntry) string {
	if e.Raw != nil {
		return ""
	}
	return "This log was made by the program itself (a recording of the live link, or demonstration data). Its columns are read as the program wrote them and cannot be set by hand."
}

type channelChoice struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Units string `json:"units"`
}

// columnsView is what the page needs to offer the choice.
type columnsView struct {
	Channels []channelChoice `json:"channels"` // what a column can be set to
	ByHand   []columnSetting `json:"byHand"`   // every setting that is kept
	// Note says that the settings could not be read from, or written to,
	// the data folder: they hold until the program ends.
	Note string `json:"note,omitempty"`
}

func (sv *Server) columnsView() columnsView {
	v := columnsView{ByHand: sv.columnsList(), Note: sv.columnsNote}
	for _, info := range logdata.Known {
		v.Channels = append(v.Channels, channelChoice{Key: info.Key, Name: info.Name, Units: info.Units})
	}
	return v
}

func (sv *Server) hColumnsGet(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	writeJSON(w, 200, sv.columnsView())
}

// hColumnsSet takes what a column is: the key of a channel, "-" for a column
// that is not to be used, or "" to leave it to the program again. Every
// open log that holds a column of that name is read again from the bytes
// that were kept of it, and the results that were worked out from such a
// log are marked: they were made from the log as it was read before.
func (sv *Server) hColumnsSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Column string `json:"column"`
		As     string `json:"as"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Column = strings.TrimSpace(req.Column)
	norm := logdata.Normalize(req.Column)
	if norm == "" || len(req.Column) > 200 {
		fail(w, 400, "the name of this column holds no letter or digit the program could tell it by (it goes by the letters a to z and the digits), so it cannot be set by hand")
		return
	}
	if _, known := logdata.InfoFor(req.As); !known && req.As != "-" && req.As != "" {
		fail(w, 400, fmt.Sprintf("%q is not a channel a column can be set to", req.As))
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	before, had := sv.columns[norm]
	switch {
	case req.As == "" && !had, had && before.As == req.As:
		// Nothing changes: no log is read again and no result is marked.
		writeJSON(w, 200, map[string]any{"state": sv.state(), "columns": sv.columnsView(), "reread": []string{}, "failed": []string{}})
		return
	case req.As == "":
		delete(sv.columns, norm)
	case !had && len(sv.columns) >= maxColumnSettings:
		fail(w, 422, fmt.Sprintf("%d columns are set by hand already, which is as many as the program keeps; set one back to automatic first", maxColumnSettings))
		return
	default:
		sv.columns[norm] = columnSetting{Column: req.Column, As: req.As}
	}
	sv.columnsRev++
	sv.columnsNote = ""
	if err := sv.saveColumns(); err != nil {
		sv.columnsNote = fmt.Sprintf("The settings could not be written to %s (%v). They hold until the program ends.", filepath.Join(sv.cfg.DataDir, columnsFile), err)
		log.Printf("column settings NOT saved: %v", err)
	}
	reread, failed := sv.readAgainWith(norm)
	writeJSON(w, 200, map[string]any{"state": sv.state(), "columns": sv.columnsView(), "reread": reread, "failed": failed})
}

// readAgainWith reads again every open log that holds a column of the given
// name (as logdata.Normalize reads it), with the settings as they are now.
// It returns the names of the logs that were read again and, for a log that
// could not be, why: such a log stays open as it was read before.
func (sv *Server) readAgainWith(norm string) (reread, failed []string) {
	reread, failed = []string{}, []string{}
	m := sv.mapping()
	for _, e := range sv.s.logs {
		if e.Raw == nil || !holdsColumn(e.Log, norm) {
			continue
		}
		l, err := readNamedLog(e.Name, e.Raw, m)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		if hash := e.Log.SourceSHA; hash != "" && sv.s.oxygenSources[hash] == nil && (mappedOxygen(e.Log, norm) || mappedOxygen(l, norm)) {
			sv.s.setOxygen(hash, nil)
		}
		sv.s.noteReadAgain(e, true)
		e.Log, e.Added = l, time.Now()
		sv.s.bindOxygen(e)
		reread = append(reread, e.Name)
	}
	return reread, failed
}

// holdsColumn reports whether a log has a column of that name.
func holdsColumn(l *logdata.Log, norm string) bool {
	for _, c := range l.Channels {
		if !c.Derived && logdata.Normalize(c.Name) == norm {
			return true
		}
	}
	return false
}
