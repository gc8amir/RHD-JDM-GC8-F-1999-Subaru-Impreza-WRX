package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"gc8tune/internal/autotune"
	"gc8tune/internal/defs"
	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

var defSet = defs.AE481()

// mirrorPeers maps a map id to the other maps normally kept identical to it.
var mirrorPeers = func() map[string][]string {
	out := map[string][]string{}
	for _, m := range defSet.Maps {
		if len(m.Mirror) == 0 {
			continue
		}
		group := append([]string{m.ID}, m.Mirror...)
		for _, id := range group {
			for _, other := range group {
				if other != id {
					out[id] = append(out[id], other)
				}
			}
		}
	}
	return out
}()

// slot is a loaded tune that is never modified.
type slot struct {
	File   *tune.File
	Cal    *model.Cal
	Name   string
	SHA    string
	Demo   bool
	Loaded time.Time
	// ViewOnly says why the tune can be looked at but not worked on: it
	// names an unexpected ROM or car, or contains an unqualified table layout. Empty for a tune
	// that can be worked on.
	ViewOnly string
}

// viewOnly says why a tune can be looked at but not worked on, or "".
func viewOnly(cal *model.Cal) string {
	what := defSet.Unexpected(cal.Tune)
	if what == "" {
		for _, issue := range cal.Report.Issues {
			if issue.Kind == defs.ShapeMismatch {
				return fmt.Sprintf("The layout of %q is unverified (%s). The file can be looked at and compared here. It cannot be edited, no analysis is run on it and no draft is written from it.", issue.MapID, issue.Message)
			}
		}
		return ""
	}
	cars := make([]string, len(defSet.Cars))
	for i, c := range defSet.Cars {
		cars[i] = fmt.Sprintf("%q", c)
	}
	return fmt.Sprintf("This file names %s. The program was made and checked for calibration %s with ROM %q and the car ids %s; for anything else nothing says that its descriptions of the maps hold. The file can be looked at and compared here. It cannot be edited, no analysis is run on it and no draft is written from it.",
		what, defSet.Calibration, defSet.Rom, strings.Join(cars, " and "))
}

// locked returns why nothing may be changed, suggested or written (the
// current tune can only be looked at), or nil.
func (s *session) locked() error {
	if s.current != nil && s.current.ViewOnly != "" {
		return errors.New(s.current.ViewOnly)
	}
	return nil
}

// editGroup is one undoable step: a manual edit, an accepted auto-tune
// proposal, a revert.
type editGroup struct {
	ID     int           `json:"id"`
	Label  string        `json:"label"`
	Source string        `json:"source"`
	Time   time.Time     `json:"time"`
	Cells  []tune.Change `json:"cells"`
	From   []usedLog     `json:"-"`
}

type logEntry struct {
	ID     int
	Name   string
	Source string
	Log    *logdata.Log
	Added  time.Time
	Key    string // identity of the source file, to avoid importing it twice
	// Raw holds the bytes of the file the log was read from, so that it
	// can be read again when what one of its columns is gets set by hand.
	// Nil for a log the program made itself, which is read as written.
	Raw    []byte
	Oxygen *oxygenEvidence
}

type writtenDraft struct {
	Path             string    `json:"path"`
	Report           string    `json:"report"`
	SHA              string    `json:"sha256"`
	Time             time.Time `json:"time"`
	Cells            int       `json:"cells"`
	data             []byte
	sources          []usedLog
	OxygenSuperseded bool `json:"oxygenSuperseded,omitempty"`
}

// session is everything the user has open. It is guarded by Server.mu.
type session struct {
	current   *slot
	reference *slot
	draft     *tune.File
	draftCal  *model.Cal
	rev       int

	undo, redo []editGroup
	nextGroup  int

	logs           []*logEntry
	nextLog        int
	oxygenSources  map[string]*oxygenEvidence
	oxygenVersions map[string]int

	proposals map[string]*autotune.Proposal
	// runs numbers the results of the analyses, so that a request to
	// accept suggestions can say which result its screen showed. A number
	// is never used twice.
	runs    map[*autotune.Proposal]int
	nextRun int
	// madeFrom keeps, for each result, the logs it was worked out from as
	// they were then, and readAgain the entries of those that were read
	// again since, in the order that happened, each with the reason. A log
	// is read again under the same entry when its file changes in the
	// watched folder, and when what one of its columns is gets set by
	// hand; a result made before that was worked out from the log as it
	// was, not as it is (see outdated).
	madeFrom  map[*autotune.Proposal][]usedLog
	readAgain map[*autotune.Proposal][]readNote
	// refFor keeps, for each result of an analysis that reads the
	// reference, which reference that was (see outdated).
	refFor  map[*autotune.Proposal]refNote
	written []writtenDraft
}

// usedLog is a log as an analysis read it: the entry it was open under, its
// name and the number of samples it held then.
type usedLog struct {
	Added         time.Time
	ID            int
	Name          string
	Samples       int
	SHA           string
	OxygenVersion int
	Oxygen        *oxygenEvidence
}

// readNote is a log that was read again after a result was worked out from
// it: the entry it is open under, and whether that was because what one of
// its columns is was set by hand (otherwise its file changed in the log
// folder).
type readNote struct {
	ID      int
	Columns bool
}

// refNote is the reference tune an analysis read: the SHA-256 and the name
// of its file, both empty when none was open.
type refNote struct {
	SHA, Name string
}

func (n refNote) String() string {
	if len(n.SHA) < 8 {
		return "none"
	}
	return fmt.Sprintf("%s (SHA-256 %s…)", n.Name, n.SHA[:8])
}

// refNow is the reference that is open now.
func (s *session) refNow() refNote {
	if s.reference == nil {
		return refNote{}
	}
	return refNote{SHA: s.reference.SHA, Name: s.reference.Name}
}

// newSession starts an empty session. The revision of the draft and the
// numbers of the analysis results go on from the session it replaces, if
// there is one. A screen names the draft and a result by these numbers, and
// a window drawn before the session was replaced (by the demonstration) still
// holds them: started again, they would come round to a number that window
// holds, and its step would be taken for one from a screen that shows the
// draft as it is. So no number is used twice in one run of the program.
func newSession(before *session) *session {
	s := &session{oxygenSources: map[string]*oxygenEvidence{}, oxygenVersions: map[string]int{}, proposals: map[string]*autotune.Proposal{}, runs: map[*autotune.Proposal]int{},
		madeFrom: map[*autotune.Proposal][]usedLog{}, readAgain: map[*autotune.Proposal][]readNote{},
		refFor: map[*autotune.Proposal]refNote{}}
	if before != nil {
		s.rev, s.nextRun = before.rev, before.nextRun
	}
	return s
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func isDemo(f *tune.File) bool {
	return bytes.Contains(f.Bytes(), []byte(sim.Marker))
}

// loadTune parses a tune and places it in a slot.
func (s *session) loadTune(which, name string, data []byte) error {
	f, err := tune.Parse(data)
	if err != nil {
		return fmt.Errorf("this file cannot be used: %w", err)
	}
	cal := model.Bind(f)
	if !cal.Supported() {
		return fmt.Errorf("this tool is built for calibration %s only; the file is for %q (car %q)", defSet.Calibration, f.CalID(), f.CarID())
	}
	sl := &slot{File: f, Cal: cal, Name: name, SHA: sha(data), Demo: isDemo(f), Loaded: time.Now(), ViewOnly: viewOnly(cal)}
	switch which {
	case "current":
		// What belongs to the demonstration goes with it. Its reference and
		// its drives are made up; left open, they would be what the owner's
		// tune is compared with and analysed against.
		ref := s.reference
		if !sl.Demo && ref != nil && ref.Demo {
			ref = nil
		}
		if ref != nil {
			if err := tune.SameVehicle(f, ref.File); err != nil {
				return fmt.Errorf("this tune and the loaded reference are not for the same ECU: %w. Close the reference first", err)
			}
		}
		s.reference = ref
		if !sl.Demo {
			kept := make([]*logEntry, 0, len(s.logs))
			for _, e := range s.logs {
				if e.Source != "demo" {
					kept = append(kept, e)
				}
			}
			s.logs = kept
		}
		s.current = sl
		s.draft = f.Clone()
		// A map held in its second size is kept as it is (defs.Alt): every
		// way of changing a cell asks the map of the draft.
		for id, why := range cal.Report.Kept {
			if m := s.draft.Map(id); m != nil && m.ReadOnly == "" {
				m.ReadOnly = why
			}
		}
		s.draftCal = nil
		s.rev++
		s.undo, s.redo = nil, nil
		s.proposals = map[string]*autotune.Proposal{}
		s.runs = map[*autotune.Proposal]int{}
		s.madeFrom = map[*autotune.Proposal][]usedLog{}
		s.readAgain = map[*autotune.Proposal][]readNote{}
		s.refFor = map[*autotune.Proposal]refNote{}
		s.written = nil
	case "reference":
		if s.current != nil {
			if err := tune.SameVehicle(s.current.File, f); err != nil {
				return fmt.Errorf("the reference is not for the same ECU as the current tune: %w", err)
			}
		}
		s.reference = sl
	default:
		return errors.New("unknown slot")
	}
	return nil
}

func (s *session) closeReference() { s.reference = nil }

func (s *session) cal() *model.Cal {
	if s.draft == nil {
		return nil
	}
	if s.draftCal == nil {
		s.draftCal = model.Bind(s.draft)
	}
	return s.draftCal
}

func (s *session) refCal() *model.Cal {
	if s.reference == nil {
		return nil
	}
	return s.reference.Cal
}

func (s *session) touched() {
	s.rev++
	s.draftCal = nil
}

// netChanges lists every cell in which the draft differs from the current
// tune, however it got there.
func (s *session) netChanges() []tune.Change {
	if s.current == nil {
		return nil
	}
	cells, _ := tune.Diff(s.current.File, s.draft)
	return cells
}

// write is one planned cell replacement.
type write struct {
	m        *tune.Map
	id       string
	r, c     int
	old, tok string
}

// commit performs planned writes as one undoable step. Either every write
// succeeds or the draft is left as it was.
func (s *session) commit(plan []write, label, source string) ([]tune.Change, error) {
	// One write per cell, and none that changes nothing: a step that names
	// a cell twice could never be undone, because the second entry would
	// expect a value the first one has already replaced.
	type cell struct {
		m    *tune.Map
		r, c int
	}
	seen := map[cell]bool{}
	clean := make([]write, 0, len(plan))
	for _, w := range plan {
		k := cell{w.m, w.r, w.c}
		if seen[k] || w.tok == w.old {
			continue
		}
		seen[k] = true
		if w.m.Text(w.r, w.c) != w.old {
			return nil, fmt.Errorf("the draft no longer holds what this step started from in %q; nothing was changed", w.id)
		}
		clean = append(clean, w)
	}
	plan = clean
	if len(plan) == 0 {
		return nil, nil
	}
	if err := axisOrder(plan); err != nil {
		return nil, err
	}
	out := make([]tune.Change, 0, len(plan))
	for i, w := range plan {
		oldVal := w.m.Value(w.r, w.c)
		if err := w.m.SetText(w.r, w.c, w.tok); err != nil {
			for _, u := range plan[:i] {
				u.m.SetText(u.r, u.c, u.old)
			}
			return nil, err
		}
		out = append(out, tune.Change{MapID: w.id, Row: w.r, Col: w.c, Old: w.old, New: w.tok, OldValue: oldVal, NewValue: w.m.Value(w.r, w.c)})
	}
	s.nextGroup++
	s.undo = append(s.undo, editGroup{ID: s.nextGroup, Label: label, Source: source, Time: time.Now(), Cells: out})
	s.redo = nil
	s.touched()
	return out, nil
}

// axisOrder refuses a step that would leave axis breakpoints out of order.
// It holds for every way of changing the draft, not only for typed values:
// putting a single breakpoint back to the current tune's value can break the
// order just as well. An axis that is out of order already may be changed
// freely, so that it can be repaired.
func axisOrder(plan []write) error {
	byMap := map[*tune.Map][]write{}
	var order []*tune.Map
	for _, w := range plan {
		if byMap[w.m] == nil {
			order = append(order, w.m)
		}
		byMap[w.m] = append(byMap[w.m], w)
	}
	for _, m := range order {
		d := defSet.Describe(m)
		if !d.IsAxis || m.Rows() != 1 {
			continue
		}
		before := m.Values()[0]
		dir := grid.Monotonic(before)
		if dir == 0 {
			continue
		}
		after := append([]float64(nil), before...)
		for _, w := range byMap[m] {
			after[w.c] = parseFloat(w.tok)
		}
		if grid.Monotonic(after) != dir {
			return fmt.Errorf("the breakpoints of %q must keep rising (or falling) from one position to the next; this change would put them out of order. Change the neighbouring breakpoints in the same step. Nothing was changed", d.Name)
		}
	}
	return nil
}

func (s *session) setTokens(cells []tune.Change, useNew bool) error {
	var done []tune.Change
	for _, c := range cells {
		m := s.draft.Map(c.MapID)
		tok, back := c.Old, c.New
		if useNew {
			tok, back = c.New, c.Old
		}
		if m == nil || m.Text(c.Row, c.Col) != back {
			for _, d := range done {
				t := d.New
				if useNew {
					t = d.Old
				}
				s.draft.Map(d.MapID).SetText(d.Row, d.Col, t)
			}
			return errors.New("the draft no longer matches the history; nothing was changed")
		}
		if err := m.SetText(c.Row, c.Col, tok); err != nil {
			for _, d := range done {
				s.draft.Map(d.MapID).SetText(d.Row, d.Col, back2(d, useNew))
			}
			return err
		}
		done = append(done, c)
	}
	return nil
}

// back2 is the token a cell held before setTokens moved it.
func back2(c tune.Change, useNew bool) string {
	if useNew {
		return c.Old
	}
	return c.New
}

func (s *session) undoLast() (*editGroup, error) {
	if len(s.undo) == 0 {
		return nil, errors.New("nothing to undo")
	}
	g := s.undo[len(s.undo)-1]
	if err := s.setTokens(g.Cells, false); err != nil {
		return nil, err
	}
	s.undo = s.undo[:len(s.undo)-1]
	s.redo = append(s.redo, g)
	s.touched()
	return &g, nil
}

func (s *session) redoLast() (*editGroup, error) {
	if len(s.redo) == 0 {
		return nil, errors.New("nothing to redo")
	}
	g := s.redo[len(s.redo)-1]
	if err := s.setTokens(g.Cells, true); err != nil {
		return nil, err
	}
	s.redo = s.redo[:len(s.redo)-1]
	s.undo = append(s.undo, g)
	s.touched()
	return &g, nil
}

type cellValue struct {
	R int     `json:"r"`
	C int     `json:"c"`
	V float64 `json:"v"`
}

type editResult struct {
	Changes   []tune.Change `json:"changes"`
	Warnings  []string      `json:"warnings"`
	Snapped   int           `json:"snapped"`
	Unchanged int           `json:"unchanged"`
	Mirrored  int           `json:"mirrored"`
}

func isNumberToken(t string) bool {
	v := parseFloat(t)
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// limits returns the range accepted for a new value in a map of the draft,
// and whether a side of it is only a backstop. The range of the map's
// description comes first. Where that is open on a side (a map without a
// description, or one in a unit this program has no range for) the limit on
// that side is a backstop against a slip of the hand: ten times the largest
// number the map holds in the current tune, and never less than what sixteen
// bits hold at the number of decimals the map is written with. A backstop
// says nothing about what the engine tolerates; it only keeps a number with a
// few digits too many out of the file.
func (s *session) limits(d *defs.Map, id string) (lo, hi float64, backstop bool) {
	lo, hi = d.Bounds()
	if !math.IsInf(lo, 0) && !math.IsInf(hi, 0) {
		return lo, hi, false
	}
	var m *tune.Map
	if s.current != nil {
		m = s.current.File.Map(id)
	}
	if m == nil && s.draft != nil {
		m = s.draft.Map(id)
	}
	most, dec := 0.0, 0
	if m != nil {
		for r := 0; r < m.Rows(); r++ {
			for c := 0; c < m.Cols(); c++ {
				if !isNumberToken(m.Text(r, c)) {
					continue
				}
				most = math.Max(most, math.Abs(m.Value(r, c)))
				if n := m.Decimals(r, c); n > dec {
					dec = n
				}
			}
		}
	}
	back := math.Max(10*most, 65535*math.Pow(10, -float64(dec)))
	if math.IsInf(lo, 0) {
		lo = -back
	}
	if math.IsInf(hi, 0) {
		hi = back
	}
	return lo, hi, true
}

// edit applies values typed or computed in the editor to one map of the
// draft, with the safety rules of this tool: limits, the ECU's value steps,
// warnings about values with a meaning of their own, and keeping variant
// maps in step.
func (s *session) edit(mapID string, cells []cellValue, mirror, expert bool, label string) (*editResult, error) {
	if s.draft == nil {
		return nil, errors.New("no tune is open")
	}
	if err := s.locked(); err != nil {
		return nil, err
	}
	m := s.draft.Map(mapID)
	if m == nil {
		return nil, fmt.Errorf("the tune has no map %q", mapID)
	}
	if m.ReadOnly != "" {
		return nil, fmt.Errorf("this map cannot be edited: %s", m.ReadOnly)
	}
	d := defSet.Describe(m)
	if d.IsAxis && !expert {
		return nil, errors.New("this map holds axis breakpoints: changing it moves every cell of the maps that use it. Switch on expert editing to change it")
	}
	if !d.Known && !expert {
		return nil, errors.New("this tool has no description of this map, so it cannot check what is typed into it. Switch on expert editing to change it")
	}
	if len(cells) == 0 {
		return &editResult{}, nil
	}
	res := &editResult{}
	lo, hi, _ := s.limits(d, mapID)
	warned := map[string]bool{}
	warn := func(msg string) {
		if !warned[msg] {
			warned[msg] = true
			res.Warnings = append(res.Warnings, msg)
		}
	}
	seen := map[[2]int]bool{}
	var plan []write
	for _, c := range cells {
		if c.R < 0 || c.R >= m.Rows() || c.C < 0 || c.C >= m.Cols() {
			return nil, fmt.Errorf("cell %d,%d is outside the map", c.R+1, c.C+1)
		}
		if seen[[2]int{c.R, c.C}] {
			return nil, fmt.Errorf("cell %d,%d is listed twice", c.R+1, c.C+1)
		}
		seen[[2]int{c.R, c.C}] = true
		old := m.Text(c.R, c.C)
		if !isNumberToken(old) {
			return nil, fmt.Errorf("cell %d,%d holds %q, which is not a number this tool will replace", c.R+1, c.C+1, old)
		}
		v := c.V
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("cell %d,%d: the new value is not a number", c.R+1, c.C+1)
		}
		// The value as the file would hold it if it were stored as asked.
		asked, err := m.Format(c.R, c.C, v)
		if err != nil {
			return nil, err
		}
		if asked == old {
			// The cell already holds this value, so it is left exactly as
			// it is, whatever else is true of that value. The tools on the
			// page send the cells they do not mean to change too (the two
			// ends of an interpolation, a pasted block that repeats what is
			// there), and those must not be moved to another value step or
			// refused for a range the cell was outside of before.
			res.Unchanged++
			continue
		}
		if v < lo || v > hi {
			return nil, fmt.Errorf("cell %d,%d: %v is outside the range this tool accepts for this map (%v to %v %s)", c.R+1, c.C+1, v, lo, hi, d.Units)
		}
		snapped := false
		if g, ok := d.OnGrid(v); ok {
			tol := 0.5 * math.Pow(10, -float64(d.Dec))
			if d.Snap {
				if g < lo || g > hi {
					return nil, fmt.Errorf("cell %d,%d: the nearest value the ECU can store (%v) is outside the range this tool accepts for this map (%v to %v %s)", c.R+1, c.C+1, g, lo, hi, d.Units)
				}
				snapped = true
				v = g
			} else if math.Abs(g-v) > tol {
				warn(fmt.Sprintf("The published values of this map all sit on steps of %s. The ECU may round a value in between.", stepText(d)))
			}
		}
		tok, err := m.Format(c.R, c.C, v)
		if err != nil {
			return nil, err
		}
		if snapped && tok != asked {
			// Counted only where the file ends up holding another number
			// than the one asked for.
			res.Snapped++
		}
		if tok == old {
			res.Unchanged++
			continue
		}
		if note := d.SpecialNote(parseFloat(old)); note != "" {
			warn(fmt.Sprintf("A cell held %s: %s. Changing it may switch that behaviour on or off.", old, note))
		}
		if note := d.SpecialNote(parseFloat(tok)); note != "" {
			warn(fmt.Sprintf("%s is a special value in this map: %s.", tok, note))
		}
		plan = append(plan, write{m, mapID, c.R, c.C, old, tok})
	}
	if d.IsAxis {
		before := m.Values()
		dir := 0
		if m.Rows() == 1 {
			dir = grid.Monotonic(before[0])
			after := append([]float64(nil), before[0]...)
			for _, w := range plan {
				after[w.c] = parseFloat(w.tok)
			}
			if dir != 0 && grid.Monotonic(after) != dir {
				return nil, errors.New("the breakpoints must keep rising (or falling) from one position to the next; this edit would put them out of order")
			}
		}
		if len(plan) > 0 {
			warn("Axis breakpoints changed: every map that uses this axis now means something different at each cell.")
		}
	}
	base := len(plan)
	for _, pid := range mirrorPeers[mapID] {
		pm := s.draft.Map(pid)
		if pm == nil || pm.Rows() != m.Rows() || pm.Cols() != m.Cols() || pm.ReadOnly != "" {
			continue
		}
		pd := defSet.Describe(pm)
		pname := pd.Name
		plo, phi, _ := s.limits(pd, pid)
		same, differs := 0, 0
		for _, w := range plan[:base] {
			if pm.Text(w.r, w.c) != w.old {
				differs++
				continue
			}
			same++
			if mirror {
				// The copy gets the value only if it would be accepted
				// when typed into the copy itself.
				if v := parseFloat(w.tok); v < plo || v > phi {
					return nil, fmt.Errorf("cell %d,%d: %s is outside the range this tool accepts for %q (%v to %v %s), which is kept in step with this map. Nothing was changed", w.r+1, w.c+1, w.tok, pname, plo, phi, pd.Units)
				}
				plan = append(plan, write{pm, pid, w.r, w.c, w.old, w.tok})
			}
		}
		switch {
		case mirror && differs > 0:
			warn(fmt.Sprintf("%q already differed from this map in %d of the edited cells; those were left alone.", pname, differs))
		case !mirror && same > 0:
			warn(fmt.Sprintf("%q is normally kept identical to this map and now differs in %d cells. Which of the two the ECU uses is not something this tool can tell.", pname, same))
		}
		if mirror {
			res.Mirrored += same
		}
	}
	if label == "" {
		label = fmt.Sprintf("Edit %s (%d cells)", d.Name, base)
	}
	ch, err := s.commit(plan, label, "manual")
	if err != nil {
		return nil, err
	}
	res.Changes = ch
	return res, nil
}

// nudged returns the listed cells with the value each would hold after moving
// n of the smallest steps up (n > 0) or down from what the draft holds now.
// Where the ECU's value grid is known a step is one grid point; elsewhere it
// is one unit of the last decimal the file shows for that cell. The result
// goes through edit like any typed value, so every rule there still applies.
func (s *session) nudged(mapID string, cells []cellValue, n int) ([]cellValue, error) {
	if s.draft == nil {
		return nil, errors.New("no tune is open")
	}
	m := s.draft.Map(mapID)
	if m == nil {
		return nil, fmt.Errorf("the tune has no map %q", mapID)
	}
	if n < -100 || n > 100 {
		return nil, errors.New("at most 100 steps at a time")
	}
	d := defSet.Describe(m)
	out := make([]cellValue, 0, len(cells))
	for _, c := range cells {
		if c.R < 0 || c.R >= m.Rows() || c.C < 0 || c.C >= m.Cols() {
			return nil, fmt.Errorf("cell %d,%d is outside the map", c.R+1, c.C+1)
		}
		old := m.Text(c.R, c.C)
		if !isNumberToken(old) {
			return nil, fmt.Errorf("cell %d,%d holds %q, which is not a number this tool will replace", c.R+1, c.C+1, old)
		}
		cur := parseFloat(old)
		v, ok := d.StepFrom(cur, n)
		if !ok {
			dec := 0
			if i := strings.IndexByte(old, '.'); i >= 0 && !strings.ContainsAny(old, "eE") {
				dec = len(old) - i - 1
			}
			v = cur + float64(n)*math.Pow(10, -float64(dec))
		}
		out = append(out, cellValue{R: c.R, C: c.C, V: v})
	}
	return out, nil
}

func stepText(d *defs.Map) string {
	if d.Grid == "recip256" {
		return "256/(256+n)"
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", d.Step), "0"), ".") + " " + d.Units
}

func parseFloat(tok string) float64 {
	v, err := strconv.ParseFloat(tok, 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

// revert puts cells of the draft back to what the current tune holds. With
// no cells listed the whole map is reverted; with no map, the whole draft.
func (s *session) revert(mapID string, cells [][2]int, mirror bool) ([]tune.Change, error) {
	if s.draft == nil {
		return nil, errors.New("no tune is open")
	}
	if err := s.locked(); err != nil {
		return nil, err
	}
	var plan []write
	add := func(id string, r, c int) {
		dm, cm := s.draft.Map(id), s.current.File.Map(id)
		if dm == nil || cm == nil {
			return
		}
		if dm.Text(r, c) != cm.Text(r, c) {
			plan = append(plan, write{dm, id, r, c, dm.Text(r, c), cm.Text(r, c)})
		}
	}
	label := "Revert everything to the current tune"
	switch {
	case mapID == "":
		for _, ch := range s.netChanges() {
			add(ch.MapID, ch.Row, ch.Col)
		}
	default:
		dm := s.draft.Map(mapID)
		if dm == nil {
			return nil, fmt.Errorf("the tune has no map %q", mapID)
		}
		ids := []string{mapID}
		if mirror {
			ids = append(ids, mirrorPeers[mapID]...)
		}
		label = "Revert " + defSet.Describe(dm).Name
		if len(cells) == 0 {
			for _, id := range ids {
				if m := s.draft.Map(id); m != nil {
					for r := 0; r < m.Rows(); r++ {
						for c := 0; c < m.Cols(); c++ {
							add(id, r, c)
						}
					}
				}
			}
		} else {
			label += fmt.Sprintf(" (%d cells)", len(cells))
			for _, rc := range cells {
				if rc[0] < 0 || rc[0] >= dm.Rows() || rc[1] < 0 || rc[1] >= dm.Cols() {
					return nil, errors.New("a cell is outside the map")
				}
				for _, id := range ids {
					if m := s.draft.Map(id); m != nil && m.Rows() == dm.Rows() && m.Cols() == dm.Cols() {
						add(id, rc[0], rc[1])
					}
				}
			}
		}
	}
	return s.commit(plan, label, "revert")
}

// applyResult reports what accepting a proposal did.
type applyResult struct {
	Changes   []tune.Change `json:"changes"`
	Already   int           `json:"already"`   // cells that already held the suggested value
	Conflicts int           `json:"conflicts"` // cells the draft had changed to something else
	// Overwritten counts the cells that held such a value and were written
	// all the same, because the request asked for it.
	Overwritten int      `json:"overwritten"`
	Notes       []string `json:"notes"`
}

// applyProposal writes accepted suggestions into the draft. Suggestions are
// worked out against the current tune (the one the logs were recorded with).
// A cell is written when the draft still holds the current value; a cell the
// draft has already moved elsewhere is a conflict and is skipped unless
// force is set.
func (s *session) applyProposal(module string, only map[string]map[[2]int]bool, force bool) (*applyResult, error) {
	p := s.proposals[module]
	if p == nil {
		return nil, errors.New("run the analysis first")
	}
	if err := s.locked(); err != nil {
		return nil, err
	}
	selected := func(id string, r, c int) bool {
		if only == nil {
			return true
		}
		if only[id][[2]int{r, c}] {
			return true
		}
		for _, peer := range mirrorPeers[id] {
			if only[peer][[2]int{r, c}] {
				return true
			}
		}
		return false
	}
	res := &applyResult{}
	var plan []write
	for _, mc := range p.Maps {
		dm := s.draft.Map(mc.MapID)
		if dm == nil {
			return nil, fmt.Errorf("the tune has no map %q", mc.MapID)
		}
		if dm.ReadOnly != "" {
			return nil, fmt.Errorf("%s cannot be edited: %s", mc.MapID, dm.ReadOnly)
		}
		// A suggestion passes the same absolute limits as a typed value.
		// The analyses keep to them; this is the last gate before the draft.
		dd := defSet.Describe(dm)
		lo, hi, _ := s.limits(dd, mc.MapID)
		moved := s.movedAxes(dd)
		for _, c := range mc.Cells {
			if c.Row < 0 || c.Row >= dm.Rows() || c.Col < 0 || c.Col >= dm.Cols() {
				return nil, fmt.Errorf("%s: a suggested cell is outside the map", mc.MapID)
			}
			if !selected(mc.MapID, c.Row, c.Col) {
				continue
			}
			// The analysis placed the logged driving on the cells of the
			// tune that was in the car. With other breakpoints in the draft
			// the same cells are other operating points.
			if len(moved) > 0 {
				return nil, fmt.Errorf("%s: %s. Nothing was changed", dd.Name, axesMovedText(moved))
			}
			if !isNumberToken(dm.Text(c.Row, c.Col)) {
				return nil, fmt.Errorf("%s: cell %d,%d holds %q, which is not a number this tool will replace", dd.Name, c.Row+1, c.Col+1, dm.Text(c.Row, c.Col))
			}
			if math.IsNaN(c.New) || math.IsInf(c.New, 0) || c.New < lo || c.New > hi {
				return nil, fmt.Errorf("%s: the suggestion for cell %d,%d (%v) is outside the range this tool accepts for this map (%v to %v %s). Nothing was changed; run the analysis again, and report this if it repeats", dd.Name, c.Row+1, c.Col+1, c.New, lo, hi, dd.Units)
			}
			newTok, err := dm.Format(c.Row, c.Col, c.New)
			if err != nil {
				return nil, err
			}
			oldTok, err := dm.Format(c.Row, c.Col, c.Old)
			if err != nil {
				return nil, err
			}
			cur := dm.Text(c.Row, c.Col)
			switch {
			case cur == newTok:
				res.Already++
			case cur == oldTok:
				plan = append(plan, write{dm, mc.MapID, c.Row, c.Col, cur, newTok})
			case force:
				plan = append(plan, write{dm, mc.MapID, c.Row, c.Col, cur, newTok})
				res.Overwritten++
			default:
				res.Conflicts++
			}
		}
	}
	if res.Conflicts > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("%d cells were skipped: the draft already holds a different value there than the tune the analysis started from.", res.Conflicts))
	}
	label := fmt.Sprintf("Auto-tune: %s (%d cells)", p.Title, len(plan))
	ch, err := s.commit(plan, label, "auto:"+module)
	if err != nil {
		return nil, err
	}
	if len(ch) > 0 {
		s.undo[len(s.undo)-1].From = s.madeFrom[p]
	}
	res.Changes = ch
	if res.Overwritten > 0 {
		res.Notes = append(res.Notes, fmt.Sprintf("%d cells held a value the draft had been given since the analysis started from the current tune, by hand or by another step. They now hold the suggestion instead, as asked. Undo puts them back.", res.Overwritten))
	}
	return res, nil
}

// movedAxes names the axis maps of a map whose breakpoints the draft holds
// differently from the current tune.
func (s *session) movedAxes(d *defs.Map) []string {
	if s.current == nil || s.draft == nil || d == nil {
		return nil
	}
	var out []string
	for _, a := range []*defs.Axis{d.X, d.Y} {
		if a == nil || a.Kind != defs.KindIndex {
			continue
		}
		dm, cm := s.draft.Map(a.MapID), s.current.File.Map(a.MapID)
		if dm == nil || cm == nil {
			continue
		}
		same := dm.Rows() == cm.Rows() && dm.Cols() == cm.Cols()
		for r := 0; same && r < dm.Rows(); r++ {
			for c := 0; c < dm.Cols(); c++ {
				if dm.Text(r, c) != cm.Text(r, c) {
					same = false
					break
				}
			}
		}
		if !same {
			out = append(out, defSet.Describe(dm).Name)
		}
	}
	return out
}

// axesMovedText says why suggestions cannot go into a map whose axis the
// draft has moved.
func axesMovedText(names []string) string {
	return fmt.Sprintf("the draft has other breakpoints in %s than the tune the logs were recorded with. The suggestions were worked out for the old breakpoints; in this draft the same cells stand for other operating points, so they cannot be applied. Undo the change to the axis to use them, or flash a tune with the new axis, record new logs with it, open it as the current tune and run the analysis again", strings.Join(names, " and "))
}

// logsByID returns the listed logs, or all of them when ids is empty: each
// log once, in the order in which the logs were opened, however the list
// names them. A log that is named twice must not count twice as evidence,
// and what is made of the logs must not depend on the order of the list.
func (s *session) logsByID(ids []int) ([]*logdata.Log, error) {
	var out []*logdata.Log
	if len(ids) == 0 {
		for _, e := range s.logs {
			out = append(out, e.Log)
		}
		return out, nil
	}
	asked := map[int]bool{}
	for _, id := range ids {
		asked[id] = true
	}
	for _, e := range s.logs {
		if asked[e.ID] {
			out = append(out, e.Log)
			delete(asked, e.ID)
		}
	}
	for _, id := range ids {
		if asked[id] {
			return nil, fmt.Errorf("log %d is not open", id)
		}
	}
	return out, nil
}

func (s *session) addLog(name, source, key string, l *logdata.Log, raw []byte) *logEntry {
	s.nextLog++
	e := &logEntry{ID: s.nextLog, Name: name, Source: source, Log: l, Added: time.Now(), Key: key, Raw: raw}
	s.bindOxygen(e)
	s.logs = append(s.logs, e)
	return e
}

func (s *session) removeLog(id int) bool {
	for i, e := range s.logs {
		if e.ID == id {
			s.logs = append(s.logs[:i], s.logs[i+1:]...)
			return true
		}
	}
	return false
}

// changedByMap counts differing cells per map between two tunes.
func changedByMap(a, b *tune.File) map[string]int {
	out := map[string]int{}
	if a == nil || b == nil {
		return out
	}
	cells, _ := tune.Diff(a, b)
	for _, c := range cells {
		out[c.MapID]++
	}
	return out
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
