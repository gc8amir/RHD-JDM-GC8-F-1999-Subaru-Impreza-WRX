// Package server is the local web application: it holds the open tunes and
// logs, applies the editing and safety rules, and serves the user interface
// to a browser on the same machine. It listens on the loopback address only.
package server

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.bug.st/serial/enumerator"

	"gc8tune/internal/autotune"
	"gc8tune/internal/defs"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/ssm"
	"gc8tune/internal/tune"
)

// Version of the application.
const Version = "0.1.0"

//go:embed web
var webFS embed.FS

// Config sets up a Server.
type Config struct {
	ContinuousPort string                              // exact serial port selected for a manually requested parked continuous-mode test
	DataDir        string                              // drafts and recorded logs are written below this folder
	WatchDir       string                              // folder to look for the vendor program's logs in
	Token          string                              // secret the browser must present; generated when empty
	OpenPort       func(name string) (ssm.Port, error) // opens a serial port; defaults to the real thing
	WatchInterval  time.Duration                       // how often the log folder is looked at
	LinkWait       time.Duration                       // how long Disconnect, or a request for the trouble codes, waits for the live link to let go of its port
	ConnectTimeout time.Duration                       // how long opening a port and identifying the ECU may take together; 0 for 30 s
	StuckAfter     time.Duration                       // how long a reading may be out before the live link takes its port to be stuck; 0 for the longest a reading can take on a port that works, and 15 s more
	ReadWait       time.Duration                       // how long a file of the watched folder may take to read
	ReadFile       func(path string) ([]byte, error)   // reads a file of the watched folder; nil for the disk
	WebDir         string                              // serve the page from this folder instead of the built-in copy (for working on the page)
	ListPorts      func() []string                     // lists the serial ports; nil for the machine's own
	ProbeWait      time.Duration                       // how long "Find the tuner" waits for one port; 0 for 20 s
	ProbeCloseWait time.Duration                       // how long it waits for a port it opened to be closed again; 0 for 5 s
	RetryDelays    []time.Duration                     // waits before each attempt to bring a lost link back, the last one repeated; nil for 2, 5, 10, 20 s
	HoldFor        time.Duration                       // how long a lost link is tried before it is given up; 0 for 5 min
	QuietFor       time.Duration                       // with Reconnect, how long no reading may come back from the ECU before a reading that fails has the link taken as lost; 0 for 10 s

	// OpenController opens the port of a wideband controller (see
	// wideband_port.go); nil for the real thing. What it returns can only
	// be read, given a read timeout and closed.
	OpenController func(name string) (controllerPort, error)
	// ControllerRetryDelays are the waits before each attempt to open the
	// port of a wideband controller that was lost, the last one repeated;
	// nil for 2, 5, 10 s.
	ControllerRetryDelays []time.Duration

	// btInventory stands in tests for Windows' device records of the
	// serial ports (see systemBluetoothPorts). Nil reads the machine's own
	// records, except when ListPorts is set: then Windows cannot be asked.
	btInventory func() btInventory
	// portDetails stands in tests, with ListPorts, for what the machine's
	// list of ports says of each port (its USB ids and serial number).
	portDetails func() []*enumerator.PortDetails
	// watchRead stands in tests for the moment a request that changes the
	// log folder or its switch has looked at the folder and has not yet
	// taken the session lock again (see hWatchSet).
	watchRead func()
	// controllerTick, when set, is called by the clock of the wideband
	// controller at every tick, before it looks at the time (see
	// controllerClock). Only tests set it, to make a fault there.
	controllerTick func()
}

// Server is the application.
type Server struct {
	cfg   Config
	mu    sync.Mutex // guards s and watch
	s     *session
	watch *watcher
	live  *live
	// linkMu makes connecting and disconnecting the live link one step at
	// a time, and starting and stopping the wideband controller with them.
	// It is taken before mu and before the link's own lock, never after
	// them.
	linkMu sync.Mutex
	// finding is set while "Find the tuner" asks the ports, and searches
	// counts the searches begun (see findTuner and startController).
	finding  atomic.Bool
	searches atomic.Uint64
	// readsPending counts, for each folder, the reads of its files that have
	// not come back from the disk yet. A folder that stopped answering holds
	// up the reads of that folder only.
	pendingMu    sync.Mutex
	readsPending map[string]int
	// columns holds what the owner set columns of logs to by hand, by the
	// name of the column as logdata.Normalize reads it. columnsRev counts
	// the changes to it, and columnsNote says when the settings could not
	// be read from or written to the data folder. All three are guarded
	// by mu. See columns.go.
	columns     map[string]columnSetting
	columnsRev  int
	columnsNote string
	// liveSet is what the live link remembers between runs, and liveSetNote
	// says when it could not be read or written. Both are guarded by setMu.
	// See live_settings.go.
	setMu       sync.Mutex
	liveSet     liveSettings
	liveSetNote string
	// clockList is the owner's list of disturbed clock stretches, read from
	// clockPath at the start (nil for none), and clockNote says why it is
	// not used where it is not. None of the three changes after New. See
	// clock_list.go.
	clockList *logdata.ClockExclusions
	clockPath string
	clockNote string
	done      chan struct{}
	mux       *http.ServeMux
	// givenUpSaving, when set, is called by the goroutine that gives a lost
	// link up, after it has published the status and before it saves the
	// recording that ran with the link (expireHold). Only tests set it,
	// before they connect.
	givenUpSaving func()
}

// New prepares a server. Call Close when done.
func New(cfg Config) (*Server, error) {
	if cfg.DataDir == "" {
		return nil, errors.New("server: no data folder")
	}
	if cfg.Token == "" {
		b := make([]byte, 24)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		cfg.Token = hex.EncodeToString(b)
	}
	if cfg.OpenPort == nil {
		cfg.OpenPort = openSerial
	}
	if cfg.OpenController == nil {
		cfg.OpenController = openController
	}
	if cfg.WatchInterval <= 0 {
		cfg.WatchInterval = 3 * time.Second
	}
	if cfg.ReadWait <= 0 {
		cfg.ReadWait = 30 * time.Second
	}
	if cfg.ReadFile == nil {
		cfg.ReadFile = readLog
	}
	if cfg.LinkWait <= 0 {
		cfg.LinkWait = 5 * time.Second
	}
	if cfg.ConnectTimeout <= 0 {
		// Identification can take nine 1.2-second attempts. Allow time for
		// a Bluetooth serial port to open as well.
		cfg.ConnectTimeout = 30 * time.Second
	}
	sv := &Server{cfg: cfg, s: newSession(nil), live: newLive(), done: make(chan struct{}), mux: http.NewServeMux()}
	sv.watch = &watcher{Dir: cfg.WatchDir, stamps: map[string]fileStamp{}, done: map[string]fileStamp{}}
	var err error
	if sv.columns, err = loadColumns(filepath.Join(cfg.DataDir, columnsFile)); err != nil {
		sv.columnsNote = fmt.Sprintf("What columns of logs were set to by hand could not be read from the data folder (%v), so no column is set by hand now. Setting one writes the file anew.", err)
		log.Printf("column settings not read: %v", err)
	}
	if sv.liveSet, err = loadLiveSettings(filepath.Join(cfg.DataDir, liveSettingsFile)); err != nil {
		sv.liveSetNote = fmt.Sprintf("What the live link remembers (the tuner's port, the values chosen for each ECU, the wideband controller's port and unit) could not be read from the data folder (%v). It starts afresh, and the file is written anew when something is remembered.", err)
		log.Printf("live settings not read: %v", err)
	}
	sv.clockPath = filepath.Join(cfg.DataDir, clockListFile)
	sv.clockList, sv.clockNote = loadClockList(sv.clockPath)
	sv.routes()
	go recoverLiveCaptures(cfg.DataDir)
	go sv.watchLoop()
	return sv, nil
}

// Token returns the secret the browser has to present.
func (sv *Server) Token() string { return sv.cfg.Token }

// Close stops background work and releases the serial ports: the link's
// and the wideband controller's.
func (sv *Server) Close() {
	select {
	case <-sv.done:
	default:
		close(sv.done)
	}
	sv.disconnectFor(logdata.EndClose)
	sv.stopController()
}

// Handler returns the HTTP handler, with the access checks applied.
func (sv *Server) Handler() http.Handler { return safely(sv.guard(sv.mux)) }

// safely turns a fault inside a handler into an error reply. The fault is a
// defect either way, but the page gets an answer it can show, the details go
// to the program's window, and the open tune and draft stay in memory.
func safely(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			// The path only: the query can carry the access token.
			log.Printf("internal error in %s %s: %v\n%s", r.Method, r.URL.Path, v, debug.Stack())
			fail(w, http.StatusInternalServerError, "An internal error stopped this request before it was finished. That is a defect in gc8tune. Look at what the screen shows now before you go on, and please report what you were doing; the program's window holds the details.")
		}()
		next.ServeHTTP(w, r)
	})
}

// guard lets through only what a browser on this machine, showing this
// application's own page, would send.
//
//   - The Host header must name the loopback address. A web page elsewhere
//     that tricks the browser into resolving its own name to 127.0.0.1 still
//     sends its own name here and is refused.
//   - A request carrying an Origin header must come from this application's
//     own page, so another site open in the same browser cannot post to it.
//   - Every /api/ request must carry the secret token, which only the page
//     opened by the launcher knows.
func (sv *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" && host != "[::1]" && host != "::1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || u.Host != r.Host {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			tok := r.Header.Get("X-GC8-Token")
			if tok == "" && r.Method == http.MethodGet {
				tok = r.URL.Query().Get("t")
			}
			if subtle.ConstantTimeCompare([]byte(tok), []byte(sv.cfg.Token)) != 1 {
				fail(w, http.StatusUnauthorized, "This page is not connected to the running program. Open the address shown in the gc8tune window.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (sv *Server) routes() {
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	if sv.cfg.WebDir != "" {
		sv.mux.Handle("/", http.FileServer(http.Dir(sv.cfg.WebDir)))
	} else {
		sv.mux.Handle("/", http.FileServer(http.FS(sub)))
	}

	get := func(path string, h func(w http.ResponseWriter, r *http.Request)) {
		sv.mux.HandleFunc("GET "+path, h)
	}
	post := func(path string, h func(w http.ResponseWriter, r *http.Request)) {
		sv.mux.HandleFunc("POST "+path, h)
	}
	get("/api/state", sv.hState)
	get("/api/cruise/status", sv.hCruiseStatus)
	post("/api/cruise/install", sv.hCruiseInstall)
	post("/api/cruise/pair", sv.hCruisePair)
	post("/api/tune", sv.hTune)
	post("/api/reference/close", sv.hCloseReference)
	post("/api/demo", sv.hDemo)
	get("/api/maps", sv.hMaps)
	get("/api/map", sv.hMap)
	post("/api/edit", sv.hEdit)
	post("/api/undo", sv.hUndo)
	post("/api/redo", sv.hRedo)
	post("/api/revert", sv.hRevert)
	post("/api/logs", sv.hLogUpload)
	post("/api/logs/remove", sv.hLogRemove)
	post("/api/logs/oxygen", sv.hOxygen)
	get("/api/log", sv.hLog)
	get("/api/trace", sv.hTrace)
	get("/api/columns", sv.hColumnsGet)
	post("/api/columns", sv.hColumnsSet)
	get("/api/autotune/options", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, defaultOptions()) })
	post("/api/autotune/run", sv.hRun)
	get("/api/autotune/proposal", sv.hProposal)
	post("/api/autotune/apply", sv.hApply)
	get("/api/lint", sv.hLint)
	get("/api/project", sv.hProject)
	get("/api/diff", sv.hDiff)
	post("/api/draft/write", sv.hWrite)
	get("/api/draft/download", sv.hDownload)
	post("/api/roundtrip", sv.hRoundTrip)
	get("/api/watch", sv.hWatchGet)
	post("/api/watch", sv.hWatchSet)
	post("/api/watch/import", sv.hWatchImport)
	get("/api/live/ports", sv.hPorts)
	post("/api/live/find", sv.hFind)
	get("/api/live/profiles", sv.hNamedProfiles)
	post("/api/live/profiles", sv.hChangeNamedProfile)
	get("/api/live/limit", sv.hLineLimit)
	get("/api/live/status", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, sv.live.status()) })
	post("/api/live/connect", sv.hConnect)
	post("/api/live/disconnect", func(w http.ResponseWriter, r *http.Request) {
		sv.disconnect()
		writeJSON(w, 200, sv.live.status())
	})
	post("/api/live/record", sv.hRecord)
	get("/api/live/history", sv.hRecordingHistory)
	get("/api/live/history/download", sv.hRecordingDownload)
	get("/api/live/history/details", sv.hRecordingDetails)
	get("/api/live/history/rows", sv.hRecordingRows)
	get("/api/live/history/sha256", sv.hRecordingSHA256)
	post("/api/live/wideband/start", sv.hWidebandStart)
	post("/api/live/wideband/stop", sv.hWidebandStop)
	get("/api/live/codes", sv.hCodes)
	get("/api/live/stream", sv.hStream)
}

func allParams() []liveParam {
	out := make([]liveParam, 0, len(ssm.Params))
	for _, p := range ssm.Params {
		out = append(out, paramView(p))
	}
	return out
}

func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "the file is too large or could not be read")
		return nil, false
	}
	return data, true
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	data, ok := readBody(w, r, 4<<20)
	if !ok {
		return false
	}
	if len(data) == 0 {
		return true
	}
	if err := json.Unmarshal(data, dst); err != nil {
		fail(w, http.StatusBadRequest, "the request could not be read")
		return false
	}
	return true
}

// staleAnswer refuses a request that was made from a screen which no
// longer shows what the program holds, and sends the state to draw instead.
func (sv *Server) staleAnswer(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusConflict, map[string]any{"error": msg, "stale": true, "state": sv.state()})
}

// fromThisDraft reports whether a request that changes or writes the draft
// was made from the draft as it is now. Every such request carries the
// revision of the draft its screen was drawn from. A screen that shows
// another state (a second window is the usual way to get one) has not shown
// its user what the request would change or write, so the request is
// refused and the answer carries the state to draw instead. It is called
// with the session lock held, before anything is changed.
func (sv *Server) fromThisDraft(w http.ResponseWriter, rev *int) bool {
	switch {
	case rev == nil:
		sv.staleAnswer(w, "This request does not say which state of the draft it was made from, so it was refused. Nothing was changed or written. Reload the page.")
	case *rev != sv.s.rev:
		sv.staleAnswer(w, "The draft was changed since this screen was drawn, in another window or tab of this program. Nothing was changed or written. The screen now shows the draft as it is: look at it, and repeat the step if it is still what you want.")
	default:
		return true
	}
	return false
}

// canReplaceDraft validates the state the Start screen offered to discard.
// Initial loads into an empty session also work for older clients.
func (sv *Server) canReplaceDraft(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	if sv.s.current == nil && !q.Has("rev") {
		return true
	}
	rev, err := strconv.Atoi(q.Get("rev"))
	if err != nil {
		return sv.fromThisDraft(w, nil)
	}
	if !sv.fromThisDraft(w, &rev) {
		return false
	}
	if q.Get("discard") != "true" && sv.s.current != nil && len(sv.s.netChanges()) > 0 {
		sv.staleAnswer(w, "Replacing this session would discard draft changes. Review the draft and confirm its replacement on the Start screen.")
		return false
	}
	return true
}

// revRequest is the body of a request that carries nothing but the
// revision of the draft it was made from.
type revRequest struct {
	Rev *int `json:"rev"`
}

// fileName returns the name the browser sent for an uploaded file, reduced
// to its last path element.
func fileName(r *http.Request, fallback string) string {
	n, err := url.QueryUnescape(r.Header.Get("X-Filename"))
	if err != nil || n == "" {
		return fallback
	}
	n = strings.ReplaceAll(n, "\\", "/")
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, n)
	if n == "" {
		return fallback
	}
	if len(n) > 200 {
		n = n[:200]
	}
	return n
}

type kv struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type slotView struct {
	Name    string       `json:"name"`
	SHA     string       `json:"sha256"`
	CalID   string       `json:"calId"`
	CarID   string       `json:"carId"`
	RomID   string       `json:"romId"`
	Version string       `json:"version"`
	Meta    []kv         `json:"meta"`
	Demo    bool         `json:"demo"`
	Maps    int          `json:"maps"`
	Cells   int          `json:"cells"`
	Issues  []defs.Issue `json:"issues"`
	Loaded  time.Time    `json:"loaded"`
	// ViewOnly says why this tune can be looked at but not edited,
	// analysed or written from; empty for a tune that can be worked on.
	ViewOnly string `json:"viewOnly,omitempty"`
}

func viewSlot(sl *slot) *slotView {
	if sl == nil {
		return nil
	}
	v := &slotView{Name: sl.Name, SHA: sl.SHA, CalID: sl.File.CalID(), CarID: sl.File.CarID(), RomID: sl.File.RomID(),
		Version: sl.File.Version(), Demo: sl.Demo, Maps: len(sl.File.Maps), Issues: sl.Cal.Report.Issues, Loaded: sl.Loaded, ViewOnly: sl.ViewOnly}
	for _, k := range sl.File.MetaKeys() {
		v.Meta = append(v.Meta, kv{k, sl.File.Meta(k)})
	}
	for _, m := range sl.File.Maps {
		v.Cells += m.Rows() * m.Cols()
	}
	return v
}

type groupView struct {
	ID     int       `json:"id"`
	Label  string    `json:"label"`
	Source string    `json:"source"`
	Time   time.Time `json:"time"`
	Cells  int       `json:"cells"`
}

type draftView struct {
	Rev          int         `json:"rev"`
	Changes      int         `json:"changes"`
	Maps         int         `json:"maps"`
	VsRef        int         `json:"vsRef"`
	CanUndo      bool        `json:"canUndo"`
	CanRedo      bool        `json:"canRedo"`
	EvidenceHold string      `json:"evidenceHold,omitempty"`
	UndoLabel    string      `json:"undoLabel,omitempty"`
	RedoLabel    string      `json:"redoLabel,omitempty"`
	History      []groupView `json:"history"`
	Comments     string      `json:"comments"`
	Name         string      `json:"suggestedName"`
}

type proposalSummary struct {
	Title    string `json:"title"`
	Summary  string `json:"summary"`
	Pending  int    `json:"pending"`
	Applied  int    `json:"applied"`
	Conflict int    `json:"conflict"`
	Danger   int    `json:"danger"`
	Warn     int    `json:"warn"`
	// Held counts the changes the data asked for that are not suggested,
	// because the logs speak against them or cannot rule out what would.
	Held int `json:"held,omitempty"`
	// Outdated: a log this result was worked out from was read again
	// since, or the reference it was worked out with is no longer the one
	// that is open, and its suggestions are no longer accepted.
	Outdated bool `json:"outdated,omitempty"`
}

type stateView struct {
	Version     string                     `json:"version"`
	Calibration string                     `json:"calibration"`
	Current     *slotView                  `json:"current"`
	Reference   *slotView                  `json:"reference"`
	Draft       *draftView                 `json:"draft"`
	Logs        []logSummary               `json:"logs"`
	Proposals   map[string]proposalSummary `json:"proposals"`
	Written     []writtenDraft             `json:"written"`
	DataDir     string                     `json:"dataDir"`
	Watch       *watcher                   `json:"watch"`
	Live        liveStatus                 `json:"live"`
	ClockList   *clockListView             `json:"clockList,omitempty"`
}

func (sv *Server) state() *stateView {
	s := sv.s
	st := &stateView{Version: Version, Calibration: defSet.Calibration, Current: viewSlot(s.current), Reference: viewSlot(s.reference),
		DataDir: sv.cfg.DataDir, Watch: sv.watch, Live: sv.live.status(), Proposals: map[string]proposalSummary{}, Written: s.written, ClockList: sv.clockListState()}
	for _, e := range s.logs {
		st.Logs = append(st.Logs, summarise(e))
	}
	if s.current != nil {
		ch := s.netChanges()
		d := &draftView{EvidenceHold: s.staleOxygenEdit(), Rev: s.rev, Changes: len(ch), CanUndo: len(s.undo) > 0, CanRedo: len(s.redo) > 0,
			Comments: s.current.File.Meta("Comments"), Name: defaultDraftName(s.current.Name, time.Now())}
		maps := map[string]bool{}
		for _, c := range ch {
			maps[c.MapID] = true
		}
		d.Maps = len(maps)
		d.VsRef = -1
		if s.reference != nil {
			rc, _ := tune.Diff(s.reference.File, s.draft)
			d.VsRef = len(rc)
		}
		if d.CanUndo {
			d.UndoLabel = s.undo[len(s.undo)-1].Label
		}
		if d.CanRedo {
			d.RedoLabel = s.redo[len(s.redo)-1].Label
		}
		for _, g := range s.undo {
			d.History = append(d.History, groupView{g.ID, g.Label, g.Source, g.Time, len(g.Cells)})
		}
		st.Draft = d
		for k, p := range s.proposals {
			pv := s.viewProposal(p)
			ps := proposalSummary{Title: p.Title, Summary: p.Summary, Pending: pv.Pending, Applied: pv.Applied, Conflict: pv.Conflict, Outdated: pv.Outdated != ""}
			for _, f := range p.Findings {
				switch f.Severity {
				case autotune.Danger:
					ps.Danger++
				case autotune.Warn:
					ps.Warn++
				}
			}
			for _, mc := range p.Maps {
				ps.Held += len(mc.Held)
			}
			st.Proposals[k] = ps
		}
	}
	return st
}

func (sv *Server) hState(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	writeJSON(w, 200, sv.state())
}

func (sv *Server) hTune(w http.ResponseWriter, r *http.Request) {
	which := r.URL.Query().Get("slot")
	if which != "current" && which != "reference" {
		fail(w, 400, "unknown slot")
		return
	}
	data, ok := readBody(w, r, 16<<20)
	if !ok {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if which == "current" && !sv.canReplaceDraft(w, r) {
		return
	}
	if err := sv.s.loadTune(which, fileName(r, "tune.tune"), data); err != nil {
		fail(w, 422, err.Error())
		return
	}
	sv.showTune()
	writeJSON(w, 200, sv.state())
}

func (sv *Server) hCloseReference(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	sv.s.closeReference()
	writeJSON(w, 200, sv.state())
}

// demoData builds a made-up tune, a reference and two simulated drives, so
// the program can be explored without a car or a real tune. The engine in
// the simulation deliberately disagrees with the tune in three ways the
// analyses are meant to find.
func demoData() (current, reference []byte, logs []*logdata.Log, err error) {
	reference = sim.Tune(sim.TuneOptions{Author: "gc8tune", Comments: "Reference for the demonstration"})
	rf, err := tune.Parse(reference)
	if err != nil {
		return nil, nil, nil, err
	}
	cf := rf.Clone()
	bump := func(id string, rows, cols [2]int, by float64) {
		m := cf.Map(id)
		if m == nil {
			return
		}
		d := defSet.Describe(m)
		for r := rows[0]; r <= rows[1] && r < m.Rows(); r++ {
			for c := cols[0]; c <= cols[1] && c < m.Cols(); c++ {
				v := m.Value(r, c) + by
				if g, ok := d.OnGrid(v); ok && d.Snap {
					v = g
				}
				m.Set(r, c, v)
			}
		}
	}
	// The "current" tune of the demonstration has had some work done on it.
	for _, id := range []string{"base_spark_mt", "base_spark_at", "base_spark_aet"} {
		bump(id, [2]int{9, 12}, [2]int{10, 14}, 2)
	}
	bump("boost_target", [2]int{3, 5}, [2]int{5, 7}, 8)
	current = cf.Bytes()
	cal := model.Bind(cf)
	ref := model.Bind(rf)
	tr := sim.DefaultTruth()
	tr.Airflow = func(v float64) float64 {
		e := 0.03
		switch {
		case v < 1.9:
			e = 0.06
		case v < 2.1:
			e = 0.06 - (v-1.9)/0.2*0.11
		case v < 3.1:
			e = -0.05
		case v < 3.3:
			e = -0.05 + (v-3.1)/0.2*0.08
		}
		return ref.Airflow(v) * (1 + e)
	}
	tr.KnockLimit = func(rpm, load float64) float64 {
		if load > 1.9 && rpm > 3800 && rpm < 5400 {
			return ref.Spark(rpm, load, 1) + 0.5
		}
		return 90
	}
	tr.WGGain = 2.2
	for i, seed := range []int64{7, 8} {
		e := sim.NewEngine(cal, tr, seed)
		logs = append(logs, e.Drive(fmt.Sprintf("demo drive %d", i+1), sim.MixedDrive(3)))
	}
	return current, reference, logs, nil
}

func (sv *Server) hDemo(w http.ResponseWriter, r *http.Request) {
	cur, ref, logs, err := demoData()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.canReplaceDraft(w, r) {
		return
	}
	sv.s = newSession(sv.s)
	err = sv.s.loadTune("current", "demo-current.tune", cur)
	sv.showTune()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	if err := sv.s.loadTune("reference", "demo-reference.tune", ref); err != nil {
		fail(w, 500, err.Error())
		return
	}
	for _, l := range logs {
		sv.s.addLog(l.Name, "demo", "", l, nil)
	}
	writeJSON(w, 200, sv.state())
}

func (sv *Server) hMaps(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	writeJSON(w, 200, map[string]any{"categories": defSet.Categories, "maps": sv.s.mapList()})
}

func (sv *Server) hMap(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	v, err := sv.s.mapView(r.URL.Query().Get("id"))
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	writeJSON(w, 200, v)
}

// cellInput is a cell as a request names it. The value is a pointer so that
// a cell sent without one can be told from a cell that is to be set to 0.
type cellInput struct {
	R int      `json:"r"`
	C int      `json:"c"`
	V *float64 `json:"v"`
}

type editRequest struct {
	MapID  string      `json:"mapId"`
	Cells  []cellInput `json:"cells"`
	Mirror *bool       `json:"mirror"`
	Expert bool        `json:"expert"`
	Label  string      `json:"label"`
	// Nudge, when not zero, moves the listed cells that many of the smallest
	// steps up or down from the value they hold; the values sent with the
	// cells are then ignored.
	Nudge int `json:"nudge"`
	// Rev is the revision of the draft the screen showed.
	Rev *int `json:"rev"`
}

func (sv *Server) hEdit(w http.ResponseWriter, r *http.Request) {
	var req editRequest
	if !readJSON(w, r, &req) {
		return
	}
	mirror := true
	if req.Mirror != nil {
		mirror = *req.Mirror
	}
	cells := make([]cellValue, 0, len(req.Cells))
	for _, c := range req.Cells {
		cv := cellValue{R: c.R, C: c.C}
		switch {
		case c.V != nil:
			cv.V = *c.V
		case req.Nudge == 0:
			// Without this a missing value would be read as 0 and written.
			fail(w, 422, fmt.Sprintf("cell %d,%d was sent without a value. Nothing was changed", c.R+1, c.C+1))
			return
		}
		cells = append(cells, cv)
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.fromThisDraft(w, req.Rev) {
		return
	}
	if req.Nudge != 0 {
		var err error
		if cells, err = sv.s.nudged(req.MapID, cells, req.Nudge); err != nil {
			fail(w, 422, err.Error())
			return
		}
	}
	res, err := sv.s.edit(req.MapID, cells, mirror, req.Expert, req.Label)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"result": res, "state": sv.state()})
}

func (sv *Server) hUndo(w http.ResponseWriter, r *http.Request) {
	var req revRequest
	if !readJSON(w, r, &req) {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.fromThisDraft(w, req.Rev) {
		return
	}
	g, err := sv.s.undoLast()
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"group": g, "state": sv.state()})
}

func (sv *Server) hRedo(w http.ResponseWriter, r *http.Request) {
	var req revRequest
	if !readJSON(w, r, &req) {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.fromThisDraft(w, req.Rev) {
		return
	}
	g, err := sv.s.redoLast()
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"group": g, "state": sv.state()})
}

type revertRequest struct {
	MapID  string   `json:"mapId"`
	Cells  [][2]int `json:"cells"`
	Mirror *bool    `json:"mirror"`
	Rev    *int     `json:"rev"` // the revision of the draft the screen showed
}

func (sv *Server) hRevert(w http.ResponseWriter, r *http.Request) {
	var req revertRequest
	if !readJSON(w, r, &req) {
		return
	}
	mirror := true
	if req.Mirror != nil {
		mirror = *req.Mirror
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.fromThisDraft(w, req.Rev) {
		return
	}
	ch, err := sv.s.revert(req.MapID, req.Cells, mirror)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"changes": ch, "state": sv.state()})
}

func (sv *Server) hLogUpload(w http.ResponseWriter, r *http.Request) {
	data, ok := readBody(w, r, maxLogBytes)
	if !ok {
		return
	}
	// A large log takes a while to read; that is done without the lock.
	name := fileName(r, "log.csv")
	columns, columnsRev := sv.mappingNow()
	l, err := sv.readFile(name, data, columns)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if l, err = sv.asSetNow(name, data, l, columnsRev); err != nil {
		fail(w, 422, err.Error())
		return
	}
	e := sv.s.putLog(name, "file", "", l, data)
	writeJSON(w, 200, map[string]any{"log": summarise(e), "state": sv.state()})
}

func (sv *Server) hLogRemove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID int `json:"id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.s.removeLog(req.ID) {
		fail(w, 404, "that log is not open")
		return
	}
	writeJSON(w, 200, sv.state())
}

func (sv *Server) findLog(idText string) *logEntry {
	id, err := strconv.Atoi(idText)
	if err != nil {
		return nil
	}
	for _, e := range sv.s.logs {
		if e.ID == id {
			return e
		}
	}
	return nil
}

func (sv *Server) hLog(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	e := sv.findLog(r.URL.Query().Get("id"))
	if e == nil {
		fail(w, 404, "that log is not open")
		return
	}
	writeJSON(w, 200, logView(e))
}

func parseIDs(text string) ([]int, error) {
	var ids []int
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.Atoi(part)
		if err != nil {
			return nil, errors.New("bad log id")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (sv *Server) hTrace(w http.ResponseWriter, r *http.Request) {
	ids, err := parseIDs(r.URL.Query().Get("logs"))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	logs, err := sv.s.logsByID(ids)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	tv, err := sv.s.trace(r.URL.Query().Get("map"), logs, r.URL.Query().Get("channel"))
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, tv)
}

type runRequest struct {
	Module  string          `json:"module"`
	Logs    []int           `json:"logs"`
	Options json.RawMessage `json:"options"`
}

func (sv *Server) hRun(w http.ResponseWriter, r *http.Request) {
	var req runRequest
	if !readJSON(w, r, &req) {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	logs, err := sv.s.logsByID(req.Logs)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	p, err := sv.s.runModule(req.Module, logs, req.Options)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"view": sv.s.viewProposal(p), "state": sv.state()})
}

func (sv *Server) hProposal(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	p := sv.s.proposals[r.URL.Query().Get("module")]
	if p == nil {
		writeJSON(w, 200, map[string]any{"view": nil})
		return
	}
	writeJSON(w, 200, map[string]any{"view": sv.s.viewProposal(p)})
}

type applyRequest struct {
	Module string `json:"module"`
	Cells  []struct {
		MapID string `json:"mapId"`
		Row   int    `json:"row"`
		Col   int    `json:"col"`
	} `json:"cells"` // empty: everything
	Force bool `json:"force"`
	// Rev is the revision of the draft and Run the number of the result
	// the screen showed (both come with the view of a result).
	Rev *int `json:"rev"`
	Run *int `json:"run"`
}

func (sv *Server) hApply(w http.ResponseWriter, r *http.Request) {
	var req applyRequest
	if !readJSON(w, r, &req) {
		return
	}
	var only map[string]map[[2]int]bool
	if len(req.Cells) > 0 {
		only = map[string]map[[2]int]bool{}
		for _, c := range req.Cells {
			if only[c.MapID] == nil {
				only[c.MapID] = map[[2]int]bool{}
			}
			only[c.MapID][[2]int{c.Row, c.Col}] = true
		}
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if !sv.fromThisDraft(w, req.Rev) {
		return
	}
	// The request names cells, not values. It must be for the result the
	// screen showed: an analysis that was run again since (from another
	// window, or with other logs or settings) holds other values in the
	// same cells.
	if p := sv.s.proposals[req.Module]; p != nil {
		// A log this result was worked out from was read again since, or
		// the reference it was worked out with was replaced or closed. The
		// result is not one for the logs and tunes as they are open now,
		// whatever the screen that asks shows.
		if why := sv.s.outdated(p); why != "" {
			sv.staleAnswer(w, why+" Nothing was changed.")
			return
		}
	}
	if p := sv.s.proposals[req.Module]; p != nil && (req.Run == nil || *req.Run != sv.s.runs[p]) {
		sv.staleAnswer(w, "This analysis was run again since this screen was drawn, so the suggestions on it are no longer the ones the program holds. Nothing was changed. The screen now shows the suggestions as they are: look at them, and accept again if they are still what you want.")
		return
	}
	res, err := sv.s.applyProposal(req.Module, only, req.Force)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"result": res, "view": sv.s.viewProposal(sv.s.proposals[req.Module]), "state": sv.state()})
}

func (sv *Server) hLint(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.s.current == nil {
		writeJSON(w, 200, map[string]any{"findings": []autotune.Finding{}, "rev": sv.s.rev})
		return
	}
	findings := autotune.LintDraft(sv.s.cal(), sv.s.current.Cal, sv.s.refCal())
	writeJSON(w, 200, map[string]any{
		"findings":     findings,
		"hasReference": sv.s.reference != nil,
		// Sent back with the confirmation, so that it counts for these
		// serious warnings of this draft and no others.
		"ackKey": sv.s.ackKey(findings),
		// The revision of the draft these checks were run on. The Review
		// screen sends it back when it asks for the draft to be written.
		"rev": sv.s.rev,
	})
}

func (sv *Server) hProject(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.s.current == nil {
		fail(w, 422, "open the current tune first")
		return
	}
	e := sv.findLog(r.URL.Query().Get("log"))
	if e == nil {
		fail(w, 404, "that log is not open")
		return
	}
	p, err := autotune.Project(e.Log, sv.s.tunes())
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	if r.URL.Query().Get("stats") == "1" {
		p.Series, p.Time = nil, nil
	}
	writeJSON(w, 200, p)
}

func (sv *Server) hDiff(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	if sv.s.current == nil {
		writeJSON(w, 200, map[string]any{"maps": []diffMap{}, "rev": sv.s.rev})
		return
	}
	out := map[string]any{"maps": sv.s.diffMaps(sv.s.current.File, sv.s.draft), "rev": sv.s.rev}
	if sv.s.reference != nil {
		out["vsReference"] = sv.s.diffMaps(sv.s.reference.File, sv.s.draft)
	}
	writeJSON(w, 200, out)
}

func (sv *Server) hWrite(w http.ResponseWriter, r *http.Request) {
	var req writeRequest
	if !readJSON(w, r, &req) {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	// The file must hold what the Review screen listed, so the request
	// counts only for the draft that screen was drawn from.
	if !sv.fromThisDraft(w, req.Rev) {
		return
	}
	res, err := sv.writeDraft(req)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"result": res, "state": sv.state()})
}

func (sv *Server) hDownload(w http.ResponseWriter, r *http.Request) {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	// The link names the draft by the SHA-256 of its file, so that a link
	// kept from before the current tune was opened again cannot return
	// another draft: it returns the bytes it names, or nothing.
	sum := r.URL.Query().Get("sha")
	if sum == "" {
		fail(w, 400, "this link does not say which written draft it is for (the SHA-256 of the draft). Nothing was sent. Reload the page and use the link there")
		return
	}
	wd := sv.s.writtenBySHA(sum)
	if wd == nil {
		fail(w, 404, notListed+". Nothing was sent")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(wd.Path)))
	w.Write(wd.data)
}

func (sv *Server) hRoundTrip(w http.ResponseWriter, r *http.Request) {
	data, ok := readBody(w, r, 16<<20)
	if !ok {
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	res, err := sv.s.roundTrip(r.URL.Query().Get("sha"), fileName(r, "tune.tune"), data)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, res)
}

func (sv *Server) hWatchGet(w http.ResponseWriter, r *http.Request) {
	// The folder is listed without the session lock: one that does not
	// answer must not hold up every other request.
	sv.mu.Lock()
	dir := sv.watch.Dir
	sv.mu.Unlock()
	listing, err := listFolder(dir)
	sv.mu.Lock()
	defer sv.mu.Unlock()
	out := map[string]any{"watch": sv.watch}
	if err == nil && sv.watch.Dir == dir {
		files := listing.files
		open := map[string]bool{}
		for _, e := range sv.s.logs {
			open[e.Key] = true
		}
		for i := range files {
			files[i].Open = open[filepath.Join(sv.watch.Dir, files[i].Name)]
		}
		if len(files) > 200 {
			files = files[:200]
		}
		out["files"] = files
	} else {
		out["files"] = []folderFile{}
	}
	writeJSON(w, 200, out)
}

func (sv *Server) hWatchSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dir *string `json:"dir"`
		On  *bool   `json:"on"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	// The folder is looked at without the session lock.
	sv.mu.Lock()
	dir, generation := sv.watch.Dir, sv.watch.gen
	sv.mu.Unlock()
	if req.Dir != nil {
		dir = strings.TrimSpace(*req.Dir)
	}
	fi, err := os.Stat(dir)
	exists := err == nil && dir != ""
	if req.Dir != nil && dir != "" && (!exists || !fi.IsDir()) {
		fail(w, 422, "that folder does not exist")
		return
	}
	// What lies in the folder as watching begins is read here too, without
	// the session lock: it is not new (watcher.present).
	var present map[string]fileStamp
	if req.Dir != nil || req.On != nil && *req.On {
		if listing, err := listFolder(dir); err == nil {
			present = listing.stamps()
		}
	}
	if sv.cfg.watchRead != nil {
		sv.cfg.watchRead()
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	// Another request chose a folder or turned the switch meanwhile: what
	// was read above may be of a folder that is no longer the one watched,
	// and the screen this request came from did not show the folder as it
	// now is.
	if sv.watch.gen != generation {
		sv.staleAnswer(w, "The log folder or its switch was changed by another request (from another window or tab of this program, or a second click) while this one was under way. Nothing was changed by this one. The screen now shows the folder as it is: look at it, and make the change again if it is still what you want.")
		return
	}
	if req.Dir != nil {
		// A folder that is chosen starts afresh. What lies in it now did not
		// appear while it was watched, so it is not new, also when the
		// switch is on already. The count of logs opened and the message
		// are about the folder before.
		sv.watch.Dir = dir
		sv.watch.stamps, sv.watch.done = map[string]fileStamp{}, map[string]fileStamp{}
		sv.watch.Since, sv.watch.present = time.Now(), present
		sv.watch.Imported, sv.watch.Error = 0, ""
		sv.watch.setNotOpened(nil)
		sv.watch.gen++
	}
	// The other windows are told what was changed here, whichever way out.
	defer sv.tellWatch()
	if req.On != nil {
		if *req.On && sv.watch.Dir == "" {
			fail(w, 422, "choose a folder first")
			return
		}
		if *req.On && !sv.watch.On {
			sv.watch.Since, sv.watch.present = time.Now(), present
			sv.watch.stamps, sv.watch.done = map[string]fileStamp{}, map[string]fileStamp{}
		}
		if *req.On != sv.watch.On {
			// The files that were not opened are named for the time the
			// folder is watched. Nobody looks at them while the switch is
			// off, and after it is turned on again they are not new.
			sv.watch.setNotOpened(nil)
			sv.watch.gen++
		}
		sv.watch.On = *req.On
	}
	if sv.watch.Dir == dir {
		sv.watch.Exists = exists
	}
	writeJSON(w, 200, sv.state())
}

func (sv *Server) hWatchImport(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	e, err := sv.importFromFolder(req.Name)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	writeJSON(w, 200, map[string]any{"log": summarise(e), "state": sv.state()})
}

func (sv *Server) hConnect(w http.ResponseWriter, r *http.Request) {
	var req connectRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := sv.connect(req); err != nil {
		fail(w, 422, err.Error())
		return
	}
	writeJSON(w, 200, sv.live.status())
}

func (sv *Server) hRecord(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.On {
		if err := sv.startRecording(); err != nil {
			fail(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"live": sv.live.status()})
		return
	}
	e, saved, note, err := sv.stopRecording(logdata.DriveEnd{Reason: logdata.EndStop})
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	out := map[string]any{"log": nil, "saved": saved, "note": note, "state": sv.state()}
	if e != nil {
		out["log"] = summarise(e)
	}
	writeJSON(w, 200, out)
}

func (sv *Server) hCodes(w http.ResponseWriter, r *http.Request) {
	codes, err := sv.live.readCodes(sv.cfg.LinkWait)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	if codes == nil {
		codes = []ssm.Code{}
	}
	writeJSON(w, 200, map[string]any{"codes": codes, "read": time.Now()})
}

func (sv *Server) hStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "streaming is not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	ch := sv.live.subscribe()
	defer sv.live.unsubscribe(ch)
	first, _ := json.Marshal(plain(reflectValue(sv.live.status())))
	fmt.Fprintf(w, "event: status\ndata: %s\n\n", first)
	// What the folder watcher says, for a page that was not listening when
	// it last changed: one that is just loading, or one that lost the
	// stream for a while.
	sv.mu.Lock()
	watch, _ := json.Marshal(plain(reflectValue(sv.watch)))
	sv.mu.Unlock()
	fmt.Fprintf(w, "event: watch\ndata: %s\n\n", watch)
	fl.Flush()
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-sv.done:
			return
		case msg := <-ch:
			w.Write(msg)
			fl.Flush()
		case <-keep.C:
			io.WriteString(w, ": keep-alive\n\n")
			fl.Flush()
		}
	}
}
