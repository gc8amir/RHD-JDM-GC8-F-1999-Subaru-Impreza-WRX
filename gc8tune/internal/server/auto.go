package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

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
	// accepted: a log it was worked out from has been read again since.
	// Empty for a result that stands.
	Outdated string `json:"outdated,omitempty"`
}

func (s *session) viewProposal(p *autotune.Proposal) *proposalView {
	v := &proposalView{Proposal: p, Names: map[string]string{}, State: map[string]map[string]string{}, Blocked: map[string]string{}, Run: s.runs[p], Rev: s.rev, Outdated: s.outdated(p)}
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
	if len(logs) == 0 {
		return nil, errors.New("open at least one log first")
	}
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
	s.nextRun++
	s.runs[p] = s.nextRun
	s.madeFrom[p] = s.entriesOf(logs)
	s.proposals[module] = p
	return p, nil
}

// entriesOf lists the entries the given logs are open under.
func (s *session) entriesOf(logs []*logdata.Log) []int {
	var ids []int
	for _, l := range logs {
		for _, e := range s.logs {
			if e.Log == l {
				ids = append(ids, e.ID)
				break
			}
		}
	}
	return ids
}

// noteReadAgain is called when the log of an entry is about to be replaced
// by what its file holds now. It marks every result that was worked out from
// the log as it was.
func (s *session) noteReadAgain(e *logEntry) {
	for p, ids := range s.madeFrom {
		for _, id := range ids {
			if id == e.ID && !slices.Contains(s.readAgain[p], e.Name) {
				s.readAgain[p] = append(s.readAgain[p], e.Name)
			}
		}
	}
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
// A log that was closed without having been read again does not mark a
// result: the result says what was in the logs it names.
func (s *session) outdated(p *autotune.Proposal) string {
	names := s.readAgain[p]
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0] + " was read again from the log folder after this result was worked out. The result was worked out from the log as it was before, not as it is now, so its suggestions are no longer accepted. Run the analysis again."
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " were read again from the log folder after this result was worked out. The result was worked out from the logs as they were before, not as they are now, so its suggestions are no longer accepted. Run the analysis again."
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
