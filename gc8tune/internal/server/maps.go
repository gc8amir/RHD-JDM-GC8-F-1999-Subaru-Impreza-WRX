package server

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"gc8tune/internal/defs"
	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// mapInfo is one line of the map list.
type mapInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Cat      string `json:"cat"`
	Units    string `json:"units"`
	Rows     int    `json:"rows"`
	Cols     int    `json:"cols"`
	Flag     bool   `json:"flag"`
	IsAxis   bool   `json:"isAxis"`
	Known    bool   `json:"known"`
	Variant  string `json:"variant,omitempty"`
	ReadOnly string `json:"readOnly,omitempty"`
	Changed  int    `json:"changed"` // cells where the draft differs from the current tune
	VsRef    int    `json:"vsRef"`   // cells where the draft differs from the reference; -1 without one
}

func (s *session) mapList() []mapInfo {
	if s.draft == nil {
		return nil
	}
	changed := changedByMap(s.current.File, s.draft)
	var vsRef map[string]int
	if s.reference != nil {
		vsRef = changedByMap(s.reference.File, s.draft)
	}
	out := make([]mapInfo, 0, len(s.draft.Maps))
	for _, m := range s.draft.Maps {
		d := defSet.Describe(m)
		mi := mapInfo{ID: m.ID, Name: d.Name, Cat: d.Cat, Units: m.Units, Rows: m.Rows(), Cols: m.Cols(),
			Flag: d.Flag, IsAxis: d.IsAxis, Known: d.Known, Variant: d.Variant, ReadOnly: m.ReadOnly,
			Changed: changed[m.ID], VsRef: -1}
		if vsRef != nil {
			mi.VsRef = vsRef[m.ID]
		}
		out = append(out, mi)
	}
	return out
}

type axisView struct {
	Name    string   `json:"name"`
	Units   string   `json:"units"`
	Channel string   `json:"channel,omitempty"`
	Values  Floats   `json:"values"` // numeric breakpoints, null for label axes
	Labels  []string `json:"labels"` // text for every position
	MapID   string   `json:"mapId,omitempty"`
	Problem string   `json:"problem,omitempty"`
}

type layer struct {
	Text  [][]string `json:"text"`
	Value Matrix     `json:"value"`
}

type mapView struct {
	Info      mapInfo        `json:"info"`
	Desc      string         `json:"desc"`
	Dec       int            `json:"dec"`
	Lo        *float64       `json:"lo"`
	Hi        *float64       `json:"hi"`
	Backstop  bool           `json:"backstop"` // a side of the range is only a guard against typing mistakes
	Step      float64        `json:"step,omitempty"`
	Grid      string         `json:"grid,omitempty"`
	Snap      bool           `json:"snap"`
	Special   []defs.Special `json:"special"`
	Peers     []peerView     `json:"peers"`
	UsedBy    []string       `json:"usedBy"` // for axis maps: the maps that use it
	X         *axisView      `json:"x"`
	Y         *axisView      `json:"y"`
	Current   *layer         `json:"current"`
	Draft     *layer         `json:"draft"`
	Reference *layer         `json:"reference"`
	RefNote   string         `json:"refNote,omitempty"`
	CurNote   string         `json:"curNote,omitempty"`
	Rev       int            `json:"rev"`
}

type peerView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Differs int    `json:"differs"` // cells in which the peer differs from this map in the draft
}

func layerOf(m *tune.Map) *layer {
	l := &layer{Value: Matrix(m.Values())}
	l.Text = make([][]string, m.Rows())
	for r := range l.Text {
		l.Text[r] = make([]string, m.Cols())
		for c := range l.Text[r] {
			l.Text[r][c] = m.Text(r, c)
		}
	}
	return l
}

func (s *session) axisOf(a *defs.Axis, n int, t *tune.File) *axisView {
	if a == nil {
		return nil
	}
	av := &axisView{Name: a.Name, Units: a.Units, Channel: a.Channel, MapID: a.MapID}
	vals, err := defSet.AxisValues(t, a)
	if err != nil {
		av.Problem = err.Error()
	}
	switch {
	case vals != nil && len(vals) == n:
		av.Values = vals
		dec := 0
		if a.MapID != "" {
			if im := t.Map(a.MapID); im != nil {
				dec = im.Decimals(0, 0)
			}
		} else {
			for _, v := range vals {
				for d := dec; d < 3; d++ {
					if math.Abs(v*math.Pow(10, float64(d))-math.Round(v*math.Pow(10, float64(d)))) < 1e-6 {
						break
					}
					dec = d + 1
				}
			}
		}
		for _, v := range vals {
			av.Labels = append(av.Labels, fmt.Sprintf("%.*f", dec, v))
		}
	case len(a.Labels) == n:
		av.Labels = a.Labels
	default:
		for i := 0; i < n; i++ {
			av.Labels = append(av.Labels, fmt.Sprint(i+1))
		}
	}
	return av
}

func (s *session) mapView(id string) (*mapView, error) {
	if s.draft == nil {
		return nil, errors.New("no tune is open")
	}
	m := s.draft.Map(id)
	if m == nil {
		return nil, fmt.Errorf("the tune has no map %q", id)
	}
	d := defSet.Describe(m)
	v := &mapView{Desc: d.Desc, Dec: d.Dec, Step: d.Step, Grid: d.Grid, Snap: d.Snap, Special: d.Special, Rev: s.rev}
	for _, mi := range s.mapList() {
		if mi.ID == id {
			v.Info = mi
		}
	}
	lo, hi, backstop := s.limits(d, id)
	v.Lo, v.Hi, v.Backstop = &lo, &hi, backstop
	if v.Special == nil {
		v.Special = []defs.Special{}
	}
	if d.X != nil {
		v.X = s.axisOf(d.X, m.Cols(), s.draft)
	}
	if d.Y != nil {
		v.Y = s.axisOf(d.Y, m.Rows(), s.draft)
	}
	v.Draft = layerOf(m)
	v.Current = layerOf(s.current.File.Map(id))
	if moved := s.movedAxes(d); len(moved) > 0 {
		v.CurNote = fmt.Sprintf("The draft has other breakpoints in %s than the current tune, so the cells of the current tune do not line up one to one with the draft's: the same cell stands for another operating point. A cell that shows no change can still give the engine another value.", strings.Join(moved, " and "))
	}
	if s.reference != nil {
		if rm := s.reference.File.Map(id); rm != nil && rm.Rows() == m.Rows() && rm.Cols() == m.Cols() {
			v.Reference = layerOf(rm)
			// A reference whose axis breakpoints differ is not comparable
			// cell by cell: say so instead of showing a misleading overlay.
			for _, a := range []*defs.Axis{d.X, d.Y} {
				if a != nil && a.MapID != "" {
					if n := changedByMap(s.reference.File, s.draft)[a.MapID]; n > 0 {
						v.RefNote = "The reference uses different axis breakpoints for this map, so its cells do not line up one to one with the draft."
					}
				}
			}
		}
	}
	for _, pid := range mirrorPeers[id] {
		pm := s.draft.Map(pid)
		if pm == nil || pm.Rows() != m.Rows() || pm.Cols() != m.Cols() {
			continue
		}
		pv := peerView{ID: pid, Name: defSet.Describe(pm).Name}
		for r := 0; r < m.Rows(); r++ {
			for c := 0; c < m.Cols(); c++ {
				if pm.Text(r, c) != m.Text(r, c) {
					pv.Differs++
				}
			}
		}
		v.Peers = append(v.Peers, pv)
	}
	if d.IsAxis {
		for _, om := range defSet.Maps {
			if (om.X != nil && om.X.MapID == id) || (om.Y != nil && om.Y.MapID == id) {
				if s.draft.Map(om.ID) != nil {
					v.UsedBy = append(v.UsedBy, om.Name)
				}
			}
		}
	}
	return v, nil
}

// traceView says where on a map the logged driving took place.
type traceView struct {
	Seconds  Matrix   `json:"seconds"` // time attributed to each cell
	Total    float64  `json:"total"`   // seconds of log data that could be placed
	Outside  float64  `json:"outside"` // seconds beyond the first or last breakpoint (counted on the edge cells)
	Channels []string `json:"channels"`
	Note     string   `json:"note,omitempty"`
}

// channelFor returns the samples of an axis channel, working out engine load
// or MAF voltage from the tune when the log does not carry them.
func channelFor(l *logdata.Log, cal *model.Cal, key string) []float64 {
	if v := l.Get(key); v != nil {
		return v
	}
	switch key {
	case logdata.Load:
		maf, rpm := l.Get(logdata.MAF), l.Get(logdata.RPM)
		if maf == nil || rpm == nil || cal == nil {
			return nil
		}
		out := make([]float64, l.Len())
		for i := range out {
			out[i] = cal.Load(maf[i], rpm[i])
		}
		return out
	case logdata.MAFVolts:
		maf := l.Get(logdata.MAF)
		if maf == nil || cal == nil {
			return nil
		}
		volts, _ := cal.AirflowCurve()
		if volts == nil {
			return nil
		}
		out := make([]float64, l.Len())
		for i := range out {
			out[i] = math.NaN()
			if pos, ok := cal.MAFPosition(maf[i]); ok && pos.Index+1 < len(volts) {
				out[i] = volts[pos.Index] + pos.Frac*(volts[pos.Index+1]-volts[pos.Index])
			} else if ok {
				out[i] = volts[pos.Index]
			}
		}
		return out
	}
	return nil
}

// trace attributes log time to the cells of a map using the same
// interpolation weights the model's table lookup uses.
//
// The breakpoints are those of the draft, because the map view shows the
// draft's axes: the answer is "which cells of the table on screen does this
// driving fall on". They are the current tune's breakpoints unless the draft
// has moved an axis. Engine load and MAF voltage, where a log does not carry
// them, are worked out with the current tune, which is the tune the logs
// were recorded with.
func (s *session) trace(id string, logs []*logdata.Log) (*traceView, error) {
	if s.draft == nil {
		return nil, errors.New("no tune is open")
	}
	m := s.draft.Map(id)
	if m == nil {
		return nil, fmt.Errorf("the tune has no map %q", id)
	}
	d := defSet.Describe(m)
	tv := &traceView{}
	var xs, ys []float64
	var err error
	if d.X != nil {
		if xs, err = defSet.AxisValues(s.draft, d.X); err != nil {
			return nil, err
		}
	}
	if d.Y != nil {
		if ys, err = defSet.AxisValues(s.draft, d.Y); err != nil {
			return nil, err
		}
	}
	xKey, yKey := "", ""
	if d.X != nil {
		xKey = d.X.Channel
	}
	if d.Y != nil {
		yKey = d.Y.Channel
	}
	if (xs == nil || xKey == "") && (ys == nil || yKey == "") || d.IsAxis {
		tv.Note = "This map is not indexed by anything a log records, so driving cannot be placed on it."
		return tv, nil
	}
	if (xs != nil && xKey == "") || (ys != nil && yKey == "") || (d.X != nil && xs == nil && m.Cols() > 1) || (d.Y != nil && ys == nil && m.Rows() > 1) {
		tv.Note = "One axis of this map is not something a log records, so driving cannot be placed on it."
		return tv, nil
	}
	sec := make([][]float64, m.Rows())
	for r := range sec {
		sec[r] = make([]float64, m.Cols())
	}
	missing := map[string]bool{}
	for _, l := range logs {
		var xv, yv []float64
		if xs != nil {
			if xv = channelFor(l, s.current.Cal, xKey); xv == nil {
				missing[xKey] = true
				continue
			}
		}
		if ys != nil {
			if yv = channelFor(l, s.current.Cal, yKey); yv == nil {
				missing[yKey] = true
				continue
			}
		}
		typ := l.SampleInterval()
		if typ <= 0 {
			typ = 0.1
		}
		for i := 0; i < l.Len(); i++ {
			dt := typ
			if i+1 < l.Len() && !l.Gap[i+1] {
				if v := l.Time[i+1] - l.Time[i]; v > 0 && v < 5*typ {
					dt = v
				}
			}
			var cells []grid.Cell
			clamped := false
			switch {
			case xs != nil && ys != nil:
				if math.IsNaN(xv[i]) || math.IsNaN(yv[i]) {
					continue
				}
				cs, py, px, err := grid.Weights2(ys, xs, yv[i], xv[i])
				if err != nil {
					continue
				}
				cells, clamped = cs, py.Clamped != 0 || px.Clamped != 0
			case xs != nil:
				if math.IsNaN(xv[i]) {
					continue
				}
				cs, px, err := grid.Weights1(xs, xv[i])
				if err != nil {
					continue
				}
				cells, clamped = cs, px.Clamped != 0
			default:
				if math.IsNaN(yv[i]) {
					continue
				}
				cs, py, err := grid.Weights1(ys, yv[i])
				if err != nil {
					continue
				}
				// A one-column map: Weights1 reports positions as columns.
				for _, c := range cs {
					cells = append(cells, grid.Cell{Row: c.Col, Col: 0, Weight: c.Weight})
				}
				clamped = py.Clamped != 0
			}
			for _, c := range cells {
				if c.Row < len(sec) && c.Col < len(sec[c.Row]) {
					sec[c.Row][c.Col] += dt * c.Weight
				}
			}
			tv.Total += dt
			if clamped {
				tv.Outside += dt
			}
		}
	}
	tv.Seconds = sec
	if xKey != "" {
		tv.Channels = append(tv.Channels, xKey)
	}
	if yKey != "" {
		tv.Channels = append(tv.Channels, yKey)
	}
	for k := range missing {
		info, _ := logdata.InfoFor(k)
		tv.Note = fmt.Sprintf("Some logs have no %q channel and were left out.", info.Name)
	}
	return tv, nil
}
