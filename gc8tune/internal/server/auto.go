package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gc8tune/internal/autotune"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// proposalView is a proposal plus what the user interface needs to show it
// against the draft.
type proposalView struct {
	Proposal *autotune.Proposal           `json:"proposal"`
	Names    map[string]string            `json:"names"`
	State    map[string]map[string]string `json:"state"` // map id → "row,col" → pending | applied | conflict
	Pending  int                          `json:"pending"`
	Applied  int                          `json:"applied"`
	Conflict int                          `json:"conflict"`
	Primary  []string                     `json:"primary"` // maps that are not just a mirror of another map in the proposal
	Blocked  map[string]string            `json:"blocked"` // map id → why its suggestions cannot be applied to this draft
	// Run is the number of this result and Rev the revision of the draft
	// its cells were compared with. A request to accept suggestions sends
	// both back, so that it counts only for what this view showed.
	Run int `json:"run"`
	Rev int `json:"rev"`
	// Outdated says why the suggestions of this result are no longer
	// accepted: a log it was worked out from has been read again since, or
	// the reference tune it read is not the one that is open now. Empty for
	// a result that stands.
	Outdated string `json:"outdated,omitempty"`
	// From lists the logs this result was worked out from, as they were
	// then, with what has become of each since. The ticks beside the logs
	// on the screen say what the next run would use, not what this one did.
	From []resultLog `json:"from"`
}

// resultLog is one of the logs a result was worked out from.
type resultLog struct {
	// ID is the log's number among the open logs when the analysis read
	// it, and Added the time it was read at. The result names a log by its
	// place in this list (Against.LogN, KnockEvent.SourceIndex), not by its
	// name, which two logs can share; the page shows a moment of it only
	// while Now is "open" and an open log holds both this number and this
	// time.
	ID    int       `json:"id"`
	Added time.Time `json:"added"`
	Name  string    `json:"name"`
	// Samples is the number of samples the log held when the analysis read
	// it, whatever it holds now.
	Samples int `json:"samples"`
	// Now is "open" for a log that is open as it was then, "read again"
	// for one that was read again since (also when it was closed after
	// that), and "closed" for one that was closed without that.
	Now string `json:"now"`
}

func (s *session) viewProposal(p *autotune.Proposal) *proposalView {
	v := &proposalView{Proposal: p, Names: map[string]string{}, State: map[string]map[string]string{}, Blocked: map[string]string{}, Run: s.runs[p], Rev: s.rev, Outdated: s.outdated(p), From: s.from(p)}
	inProposal := map[string]bool{}
	for _, mc := range p.Maps {
		inProposal[mc.MapID] = true
	}
	for _, mc := range p.Maps {
		dm := s.draft.Map(mc.MapID)
		if dm == nil {
			continue
		}
		v.Names[mc.MapID] = defSet.Describe(dm).Name
		if moved := s.movedAxes(defSet.Describe(dm)); len(moved) > 0 {
			why := axesMovedText(moved)
			v.Blocked[mc.MapID] = strings.ToUpper(why[:1]) + why[1:] + "."
		}
		st := map[string]string{}
		for _, c := range mc.Cells {
			if c.Row < 0 || c.Row >= dm.Rows() || c.Col < 0 || c.Col >= dm.Cols() {
				continue
			}
			newTok, e1 := dm.Format(c.Row, c.Col, c.New)
			oldTok, e2 := dm.Format(c.Row, c.Col, c.Old)
			cur := dm.Text(c.Row, c.Col)
			state := "conflict"
			switch {
			case e1 != nil || e2 != nil:
			case cur == newTok:
				state = "applied"
				v.Applied++
			case cur == oldTok:
				state = "pending"
				v.Pending++
			}
			if state == "conflict" {
				v.Conflict++
			}
			st[fmt.Sprintf("%d,%d", c.Row, c.Col)] = state
		}
		v.State[mc.MapID] = st
		// A map counts as primary unless it is listed as the mirror of a
		// map that is also in this proposal.
		primary := true
		if d := defSet.Map(mc.MapID); d != nil && len(d.Mirror) == 0 {
			for _, peer := range mirrorPeers[mc.MapID] {
				if pd := defSet.Map(peer); pd != nil && len(pd.Mirror) > 0 && inProposal[peer] {
					primary = false
				}
			}
		}
		if primary {
			v.Primary = append(v.Primary, mc.MapID)
		}
	}
	return v
}

// runModule runs one auto-tune module on the chosen logs against the
// current tune, which is the tune the logs were recorded with.
func (s *session) runModule(module string, logs []*logdata.Log, rawOpt json.RawMessage) (*autotune.Proposal, error) {
	if s.current == nil {
		return nil, errors.New("open the current tune first")
	}
	if err := s.locked(); err != nil {
		return nil, err
	}
	if len(logs) == 0 {
		return nil, errors.New("open at least one log first")
	}
	// Identical imported bytes under two filenames represent one drive.
	seen := map[string]*logdata.Log{}
	unique := make([]*logdata.Log, 0, len(logs))
	for _, l := range logs {
		if l.SourceSHA != "" {
			if prior := seen[l.SourceSHA]; prior != nil {
				if prior.WidebandKey != l.WidebandKey || prior.WidebandTune != l.WidebandTune || prior.SSMRecording != l.SSMRecording {
					return nil, errors.New("duplicate copies of the recording have different source interpretations; select one original")
				}
				continue
			}
			seen[l.SourceSHA] = l
		}
		unique = append(unique, l)
	}
	logs = unique
	// readsRef is set by an analysis that reads the reference tune.
	readsRef := false
	set := func(dst any) error {
		if len(rawOpt) == 0 || string(rawOpt) == "null" {
			return nil
		}
		if err := json.Unmarshal(rawOpt, dst); err != nil {
			return fmt.Errorf("the options could not be read: %w", err)
		}
		return nil
	}
	cur := s.current.Cal
	var p *autotune.Proposal
	var err error
	switch module {
	case "maf":
		opt := autotune.DefaultMAFOptions()
		if err = set(&opt); err == nil {
			p, err = autotune.MAF(cur, logs, opt)
		}
	case "knock":
		opt := autotune.DefaultKnockOptions()
		if err = set(&opt); err == nil {
			if opt.Advance && s.reference != nil && s.reference.ViewOnly != "" {
				return nil, fmt.Errorf("cannot restore timing from this reference: %s", s.reference.ViewOnly)
			}
			readsRef = true
			p, err = autotune.Knock(cur, s.refCal(), logs, opt)
		}
	case "boost":
		opt := autotune.DefaultBoostOptions()
		if err = set(&opt); err == nil {
			p, err = autotune.Boost(cur, logs, opt)
		}
	case "fuel":
		opt := autotune.DefaultFuelOptions()
		if err = set(&opt); err == nil {
			p, err = autotune.Fuel(cur, logs, opt)
		}
	default:
		return nil, fmt.Errorf("unknown analysis %q", module)
	}
	if err != nil {
		return nil, err
	}
	before := s.proposals[module]
	delete(s.runs, before)
	delete(s.madeFrom, before)
	delete(s.readAgain, before)
	delete(s.refFor, before)
	s.nextRun++
	s.runs[p] = s.nextRun
	s.madeFrom[p] = s.entriesOf(logs)
	if readsRef {
		s.refFor[p] = s.refNow()
	}
	s.proposals[module] = p
	return p, nil
}

// entriesOf lists the given logs as an analysis reads them, each with the
// entry it is open under.
func (s *session) entriesOf(logs []*logdata.Log) []usedLog {
	var used []usedLog
	for _, l := range logs {
		for _, e := range s.logs {
			if e.Log == l {
				var proof *oxygenEvidence
				if e.Oxygen != nil && s.current != nil && e.Oxygen.TuneSHA == s.current.SHA {
					proof = e.Oxygen
				}
				used = append(used, usedLog{ID: e.ID, Added: e.Added, Name: e.Name, Samples: l.Len(), SHA: l.SourceSHA, OxygenVersion: s.oxygenVersions[l.SourceSHA], Oxygen: proof})
				break
			}
		}
	}
	return used
}

// noteReadAgain is called when the log of an entry is about to be replaced
// by the same file read again: because the file holds something else now
// (it changed in the log folder), or, with columns set, because what one of
// its columns is was set by hand. It marks every result that was worked out
// from the log as it was. A log that is read again a second time is noted
// once, with the first reason.
func (s *session) noteReadAgain(e *logEntry, columns bool) {
	if hash := e.Log.SourceSHA; hash != "" && s.oxygenSources[hash] != nil {
		s.setOxygen(hash, nil)
	}
	for p, used := range s.madeFrom {
		for _, u := range used {
			if u.ID == e.ID && !s.wasReadAgain(p, e.ID) {
				s.readAgain[p] = append(s.readAgain[p], readNote{ID: e.ID, Columns: columns})
			}
		}
	}
}

func (s *session) wasReadAgain(p *autotune.Proposal, id int) bool {
	return slices.ContainsFunc(s.readAgain[p], func(n readNote) bool { return n.ID == id })
}

// from lists the logs a result was worked out from, for its view.
func (s *session) from(p *autotune.Proposal) []resultLog {
	out := []resultLog{}
	for _, u := range s.madeFrom[p] {
		now := "closed"
		for _, e := range s.logs {
			if e.ID == u.ID {
				now = "open"
			}
		}
		if s.wasReadAgain(p, u.ID) {
			now = "read again"
		}
		out = append(out, resultLog{ID: u.ID, Added: u.Added, Name: u.Name, Samples: u.Samples, Now: now})
	}
	return out
}

// outdated says, as sentences for the page, why the suggestions of a result
// are no longer accepted, and is empty for a result that stands.
//
// A log file in the watched folder that changes (the program that writes it
// went on logging, or wrote the file anew) is read again under the same
// entry, and the screens then show the log as it is now. A result made
// before that was worked out from the log as it was: knock or a lean mixture
// in what was added is no part of it, while the list of logs beside it shows
// the longer drive. Such a result stays marked until the analysis is run
// again, also when the log is closed afterwards.
//
// The same holds for a log that was read again because what one of its
// columns is was set by hand: the result was worked out with the column as
// it was read before.
//
// A log that was closed without having been read again does not mark a
// result: the result says what was in the logs it names.
//
// A result of an analysis that reads the reference tune (the ignition
// analysis takes from it how far timing may be restored) was worked out with
// the reference that was open then. When another reference is open now, or
// none, or one where none was, the result is not what the analysis would say
// with the tunes as they are open, and its suggestions are no longer
// accepted either. The same file opened again is the same reference.
func (s *session) outdated(p *autotune.Proposal) string {
	var folder, columns []string
	for _, n := range s.readAgain[p] {
		for _, u := range s.madeFrom[p] {
			if u.ID != n.ID {
				continue
			}
			if n.Columns {
				columns = append(columns, u.Name)
			} else {
				folder = append(folder, u.Name)
			}
		}
	}
	list := func(names []string) string {
		if len(names) == 1 {
			return names[0] + " was"
		}
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " were"
	}
	var said []string
	if s.staleOxygen(s.madeFrom[p]) {
		said = append(said, "The oxygen source evidence for a recording changed after this result was calculated.")
	}
	if len(folder) > 0 {
		said = append(said, list(folder)+" read again from the log folder after this result was worked out.")
	}
	if len(columns) > 0 {
		whose := "its"
		if len(columns) > 1 {
			whose = "their"
		}
		said = append(said, list(columns)+" read again after this result was worked out, because what one of "+whose+" columns is was set by hand.")
	}
	switch len(folder) + len(columns) {
	case 0:
	case 1:
		said = append(said, "The result was worked out from the log as it was before, not as it is now, so its suggestions are no longer accepted.")
	default:
		said = append(said, "The result was worked out from the logs as they were before, not as they are now, so its suggestions are no longer accepted.")
	}
	if was, reads := s.refFor[p]; reads {
		if now := s.refNow(); now.SHA != was.SHA {
			switch {
			case was.SHA == "":
				said = append(said, fmt.Sprintf("A reference tune was opened after this result was worked out: %s. None was open before.", now))
			case now.SHA == "":
				said = append(said, fmt.Sprintf("The reference tune was closed after this result was worked out: %s.", was))
			default:
				said = append(said, fmt.Sprintf("The reference tune was replaced after this result was worked out: it was %s, it is %s now.", was, now))
			}
			said = append(said, "The analysis took from the reference how far timing may be restored, so its suggestions are no longer accepted.")
		}
	}
	if len(said) == 0 {
		return ""
	}
	return strings.Join(said, " ") + " Run the analysis again."
}

func defaultOptions() map[string]any {
	return map[string]any{
		"maf":   autotune.DefaultMAFOptions(),
		"knock": autotune.DefaultKnockOptions(),
		"boost": autotune.DefaultBoostOptions(),
		"fuel":  autotune.DefaultFuelOptions(),
	}
}

func (s *session) tunes() map[string]*model.Cal {
	out := map[string]*model.Cal{}
	if s.current != nil {
		out[autotune.TuneCurrent] = s.current.Cal
		out[autotune.TuneDraft] = s.cal()
	}
	if s.reference != nil {
		out[autotune.TuneReference] = s.reference.Cal
	}
	return out
}

// diffMap is the change list of one map.
type diffMap struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Cat   string     `json:"cat"`
	Units string     `json:"units"`
	Cells []diffCell `json:"cells"`
	Min   float64    `json:"min"`
	Max   float64    `json:"max"`
	Mean  float64    `json:"mean"`
	Size  int        `json:"size"`
}

type diffCell struct {
	Row      int     `json:"row"`
	Col      int     `json:"col"`
	RowLabel string  `json:"rowLabel"`
	ColLabel string  `json:"colLabel"`
	Old      string  `json:"old"`
	New      string  `json:"new"`
	Delta    float64 `json:"delta"`
}

func (s *session) diffMaps(a, b *tune.File) []diffMap {
	cells, _ := tune.Diff(a, b)
	byMap := map[string]*diffMap{}
	var order []string
	for _, c := range cells {
		dm := byMap[c.MapID]
		if dm == nil {
			m := b.Map(c.MapID)
			d := defSet.Describe(m)
			dm = &diffMap{ID: c.MapID, Name: d.Name, Cat: d.Cat, Units: m.Units, Size: m.Rows() * m.Cols()}
			byMap[c.MapID] = dm
			order = append(order, c.MapID)
		}
		dm.Cells = append(dm.Cells, diffCell{Row: c.Row, Col: c.Col, Old: c.Old, New: c.New, Delta: c.Delta()})
	}
	out := make([]diffMap, 0, len(order))
	for _, id := range order {
		dm := byMap[id]
		m := b.Map(id)
		d := defSet.Describe(m)
		var xa, ya *axisView
		if d.X != nil {
			xa = s.axisOf(d.X, m.Cols(), b)
		}
		if d.Y != nil {
			ya = s.axisOf(d.Y, m.Rows(), b)
		}
		n := 0
		for i := range dm.Cells {
			c := &dm.Cells[i]
			if xa != nil && c.Col < len(xa.Labels) {
				c.ColLabel = xa.Labels[c.Col]
			}
			if ya != nil && c.Row < len(ya.Labels) {
				c.RowLabel = ya.Labels[c.Row]
			}
			if c.Delta == c.Delta {
				if n == 0 || c.Delta < dm.Min {
					dm.Min = c.Delta
				}
				if n == 0 || c.Delta > dm.Max {
					dm.Max = c.Delta
				}
				dm.Mean += c.Delta
				n++
			}
		}
		if n > 0 {
			dm.Mean /= float64(n)
		}
		out = append(out, *dm)
	}
	return out
}
