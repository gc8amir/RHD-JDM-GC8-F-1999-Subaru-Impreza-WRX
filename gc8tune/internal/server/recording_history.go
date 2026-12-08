package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"gc8tune/internal/logdata"
)

const recordingPageSize = 25

// Only finalized recorder filenames belong in the history. A numeric suffix
// distinguishes recordings started in the same second.
var finalRecordingName = regexp.MustCompile(`^live_[0-9]{8}-[0-9]{6}(-(recovered|interrupted))?(-[1-9][0-9]*)?\.csv$`)

type recordingFile struct {
	Name     string    `json:"name"`
	Bytes    int64     `json:"bytes"`
	Modified time.Time `json:"modified"`
	// Ended is why the recording ended, as the last line of its file says;
	// nil where the file does not say. EndError is why that line could not
	// be read, where it could not.
	Ended    *logdata.DriveEnd `json:"ended,omitempty"`
	EndError string            `json:"endError,omitempty"`
}

type recordingPage struct {
	Recordings []recordingFile `json:"recordings"`
	Newer      string          `json:"newer,omitempty"`
	Older      string          `json:"older,omitempty"`
}

// Anchor both the directory and file opens. An alias named "logs" would
// expose a different directory, even if the entry happened to be inside DataDir.
func openRecordingDirectory(dataDir string) (*os.Root, error) {
	data, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, err
	}
	defer data.Close()
	listed, err := data.Lstat("logs")
	if err != nil {
		return nil, err
	}
	if !listed.IsDir() {
		return nil, fs.ErrPermission
	}
	dir, err := data.OpenRoot("logs")
	if err != nil {
		return nil, err
	}
	actual, err := dir.Stat(".")
	if err != nil || !os.SameFile(listed, actual) {
		dir.Close()
		return nil, fs.ErrPermission
	}
	return dir, nil
}

func compareRecordingNames(a, b string) int {
	// The timestamp is fixed width. Within one timestamp a longer numeric
	// suffix is greater (so capture 10 sorts after capture 9).
	const prefix = len("live_20060102-150405")
	if n := strings.Compare(a[:prefix], b[:prefix]); n != 0 {
		return n
	}
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func listRecordingPage(ctx context.Context, dir *os.Root, before, after, onOrBeforeDay string) (recordingPage, error) {
	page := recordingPage{Recordings: []recordingFile{}}
	stream, err := dir.Open(".")
	if err != nil {
		return page, err
	}
	defer stream.Close()
	// Keep only the 25 candidates nearest to the supplied boundary. The
	// next request can use that boundary even if a newer capture arrived.
	items := make([]recordingFile, 0, recordingPageSize+1)
	var hasNewer, hasOlder bool
	for {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		entries, readErr := stream.ReadDir(128)
		for _, e := range entries {
			name := e.Name()
			if !e.Type().IsRegular() || !finalRecordingName.MatchString(name) {
				continue
			}
			// The recorder writes its local start date into the filename.
			if onOrBeforeDay != "" && name[len("live_"):len("live_20060102")] > onOrBeforeDay {
				hasNewer = true
				continue
			}
			if before != "" && compareRecordingNames(name, before) >= 0 {
				hasNewer = true
				continue
			}
			if after != "" && compareRecordingNames(name, after) <= 0 {
				hasOlder = true
				continue
			}
			i := sort.Search(len(items), func(i int) bool {
				n := compareRecordingNames(items[i].Name, name)
				if after != "" {
					return n >= 0
				}
				return n <= 0
			})
			if len(items) == recordingPageSize {
				if after != "" {
					hasNewer = true
				} else {
					hasOlder = true
				}
				if i == len(items) {
					continue
				}
			}
			info, err := dir.Lstat(name)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return page, err
			}
			if !info.Mode().IsRegular() {
				continue
			}
			items = slices.Insert(items, i, recordingFile{Name: name, Bytes: info.Size(), Modified: info.ModTime()})
			if len(items) > recordingPageSize {
				items = items[:recordingPageSize]
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return page, readErr
		}
	}
	for i := range items {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		items[i].Ended, items[i].EndError = readRecordingEnd(dir, items[i].Name)
	}
	if after != "" {
		slices.Reverse(items)
	}
	if len(items) > 0 {
		page.Recordings = items
		if hasNewer {
			page.Newer = items[0].Name
		}
		if hasOlder {
			page.Older = items[len(items)-1].Name
		}
	} else if onOrBeforeDay != "" && hasNewer {
		// No capture exists on or before this day. This exclusive cursor
		// lets the same Newer action reach the first real captures after it.
		page.Newer = "live_" + onOrBeforeDay + "-000000.csv"
	}
	return page, nil
}

// readRecordingEnd reads why a saved recording ended from the end of its
// file (logdata.ReadDriveEnd). A file that does not say gives neither a
// reason nor an error.
func readRecordingEnd(dir *os.Root, name string) (*logdata.DriveEnd, string) {
	f, err := dir.Open(name)
	if err != nil {
		return nil, err.Error()
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err.Error()
	}
	end, err := logdata.ReadDriveEnd(f, info.Size())
	if err != nil {
		return nil, err.Error()
	}
	return end, ""
}

func recordingReadError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		fail(w, http.StatusNotFound, "The saved recording could not be found.")
	case errors.Is(err, fs.ErrPermission):
		fail(w, http.StatusForbidden, "Access to the saved recordings folder was denied.")
	default:
		fail(w, http.StatusInternalServerError, fmt.Sprintf("Could not read the saved recordings: %v", err))
	}
}

func (sv *Server) hRecordingHistory(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		fail(w, http.StatusBadRequest, "Use a valid recording history query.")
		return
	}
	q := r.Form
	before, after := q.Get("before"), q.Get("after")
	var onOrBeforeDay string
	if q.Has("onOrBefore") {
		date, err := time.Parse(time.DateOnly, q.Get("onOrBefore"))
		if err != nil || date.Year() < 1 || len(q["onOrBefore"]) != 1 || q.Has("before") || q.Has("after") {
			fail(w, http.StatusBadRequest, "Use one recording date in YYYY-MM-DD format without a page boundary.")
			return
		}
		onOrBeforeDay = date.Format("20060102")
	}
	if (before != "" && after != "") || (before != "" && !finalRecordingName.MatchString(before)) || (after != "" && !finalRecordingName.MatchString(after)) {
		fail(w, http.StatusBadRequest, "Use one valid recording filename as the page boundary.")
		return
	}
	dir, err := openRecordingDirectory(sv.cfg.DataDir)
	if errors.Is(err, fs.ErrNotExist) {
		writeJSON(w, 200, recordingPage{Recordings: []recordingFile{}})
		return
	}
	if err != nil {
		recordingReadError(w, err)
		return
	}
	defer dir.Close()
	page, err := listRecordingPage(r.Context(), dir, before, after, onOrBeforeDay)
	if err != nil {
		recordingReadError(w, err)
		return
	}
	writeJSON(w, 200, page)
}

// Keep the validated directory and file open for the entire operation.
func (sv *Server) withSavedRecording(w http.ResponseWriter, r *http.Request, serve func(*os.Root, string, *os.File, fs.FileInfo)) {
	name := r.URL.Query().Get("name")
	if !finalRecordingName.MatchString(name) {
		fail(w, http.StatusBadRequest, "Choose a filename from Saved recordings.")
		return
	}
	dir, err := openRecordingDirectory(sv.cfg.DataDir)
	if err != nil {
		recordingReadError(w, err)
		return
	}
	defer dir.Close()
	listed, err := dir.Lstat(name)
	if err != nil {
		recordingReadError(w, err)
		return
	}
	if !listed.Mode().IsRegular() {
		recordingReadError(w, fs.ErrNotExist)
		return
	}
	file, err := dir.Open(name)
	if err != nil {
		recordingReadError(w, err)
		return
	}
	defer file.Close()
	actual, err := file.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(listed, actual) {
		recordingReadError(w, fs.ErrNotExist)
		return
	}
	serve(dir, name, file, actual)
}

func (sv *Server) hRecordingDownload(w http.ResponseWriter, r *http.Request) {
	sv.withSavedRecording(w, r, func(_ *os.Root, name string, file *os.File, info fs.FileInfo) {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		http.ServeContent(w, r, name, info.ModTime(), file)
	})
}

func (sv *Server) hRecordingDetails(w http.ResponseWriter, r *http.Request) {
	sv.withSavedRecording(w, r, func(_ *os.Root, _ string, f *os.File, info fs.FileInfo) {
		details, err := logdata.ReadDriveDetails(f)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("Cannot read drive details: %v", err))
			return
		}
		// Why the recording ended is read from the end of the file, which
		// a recording saved by an earlier version does not say.
		out := map[string]any{"details": details, "ended": nil}
		if end, err := logdata.ReadDriveEnd(f, info.Size()); err != nil {
			out["endError"] = err.Error()
		} else {
			out["ended"] = end
		}
		writeJSON(w, http.StatusOK, out)
	})
}

func (sv *Server) hRecordingSHA256(w http.ResponseWriter, r *http.Request) {
	sv.withSavedRecording(w, r, func(dir *os.Root, name string, file *os.File, before fs.FileInfo) {
		h := sha256.New()
		buf := make([]byte, 64<<10)
		remaining := before.Size()
		for {
			if err := r.Context().Err(); err != nil {
				fail(w, http.StatusRequestTimeout, "The checksum request ended before the file was read.")
				return
			}
			if remaining == 0 {
				break
			}
			n, err := io.ReadFull(file, buf[:min(int64(len(buf)), remaining)])
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				fail(w, http.StatusConflict, "The saved recording changed while its checksum was being calculated. Try again.")
				return
			}
			if err != nil {
				recordingReadError(w, err)
				return
			}
			h.Write(buf[:n])
			remaining -= int64(n)
		}
		after, err := dir.Lstat(name)
		if err != nil {
			recordingReadError(w, err)
			return
		}
		if !os.SameFile(before, after) || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
			fail(w, http.StatusConflict, "The saved recording changed while its checksum was being calculated. Try again.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"name": name, "bytes": before.Size(), "sha256": hex.EncodeToString(h.Sum(nil))})
	})
}
