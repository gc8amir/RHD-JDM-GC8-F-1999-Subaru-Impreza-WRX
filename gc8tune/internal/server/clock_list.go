package server

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"

	"gc8tune/internal/logdata"
)

// clockListFile is the name of the owner's list of stretches of their logs
// whose clock is disturbed, in the data folder (see logdata.ClockExclusions).
// The list is made outside this program and never goes into a repository.
const clockListFile = "gc8-owner-clock-exclusions.json"

// maxClockListBytes bounds the size of the list that is read.
const maxClockListBytes = 16 << 20

// clockListView is what the page shows about the list.
type clockListView struct {
	Path  string `json:"path"`
	Files int    `json:"files"`
	Rows  int    `json:"rows"`
	// Note says why the list is not used, where it is not.
	Note string `json:"note,omitempty"`
}

// loadClockList reads the list at the start. No file is no list. A list
// that cannot be read, or that has anything wrong in it, is not used at
// all, and the note says why.
func loadClockList(path string) (*logdata.ClockExclusions, string) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ""
	}
	refuse := func(why string) (*logdata.ClockExclusions, string) {
		note := fmt.Sprintf("The clock exclusion list %s is not used: %s. Every log is read without it, and the stretches it names are not held, until the list is put right and the program is started again.", path, why)
		log.Print(note)
		return nil, note
	}
	switch {
	case err != nil:
		return refuse(err.Error())
	case !fi.Mode().IsRegular():
		return refuse("it is not a plain file")
	case fi.Size() > maxClockListBytes:
		return refuse(fmt.Sprintf("it is larger than %d MB", maxClockListBytes>>20))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return refuse(err.Error())
	}
	list, err := logdata.ReadClockExclusions(data)
	if err != nil {
		return refuse(err.Error())
	}
	log.Printf("clock exclusion list %s: %d file(s), %d row(s)", path, list.Files(), list.Rows())
	return list, ""
}

// readFile reads a log from a file the program did not make itself (a
// file opened by hand, one of the log folder, and either of them read again
// for a column set by hand), with what the owner set columns to and with
// the owner's clock exclusion list. Every such file is read here, so that
// none is read without the list.
func (sv *Server) readFile(name string, data []byte, columns map[string]string) (*logdata.Log, error) {
	return readNamedLog(name, data, columns, sv.clockList)
}

// clockListState is what the page is told about the list; nil where there
// is no list.
func (sv *Server) clockListState() *clockListView {
	if sv.clockList == nil && sv.clockNote == "" {
		return nil
	}
	return &clockListView{Path: sv.clockPath, Files: sv.clockList.Files(), Rows: sv.clockList.Rows(), Note: sv.clockNote}
}
