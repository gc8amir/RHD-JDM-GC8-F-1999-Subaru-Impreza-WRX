package server

import (
	"encoding/json"
	"errors"
	"fmt"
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
}

func (s *session) viewProposal(p *autotune.Proposal) *proposalView {
	v := &proposalView{Proposal: p, Names: map[string]string{}, State: map[string]map[string]string{}, Blocked: map[string]string{}, Run: s.runs[p], Rev: s.rev}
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
	delete(s.runs, s.proposals[module])
	s.nextRun++
	s.runs[p] = s.nextRun
	s.proposals[module] = p
	return p, nil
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
