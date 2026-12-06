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

// readOnly says why a map cannot be edited, or "": it holds text in a cell,
// or the tune that is open can only be looked at.
func (s *session) readOnly(m *tune.Map) string {
	if m.ReadOnly == "" && s.locked() != nil {
		return "the tune that is open can only be looked at (the Start page says why)"
	}
	return m.ReadOnly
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
			Flag: d.Flag, IsAxis: d.IsAxis, Known: d.Known, Variant: d.Variant, ReadOnly: s.readOnly(m),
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

// traceView says where on a map the logged driving took place and, when a
// channel was asked for, what that channel read there.
type traceView struct {
	Seconds  Matrix   `json:"seconds"` // time attributed to each cell
	Total    float64  `json:"total"`   // seconds of log data that could be placed
	Outside  float64  `json:"outside"` // seconds beyond the first or last breakpoint (counted on the edge cells)
	Channels []string `json:"channels"`
	Note     string   `json:"note,omitempty"`
	// Offer lists what the logs hold, for the choice of a channel to lay
	// over the map. It is empty when driving cannot be placed on the map.
	Offer  []channelOffer `json:"offer,omitempty"`
	Logged *loggedView    `json:"logged,omitempty"`
}

// channelOffer is one channel of the logs that can be laid over a map.
type channelOffer struct {
	ID    string `json:"id"` // "k:" and a canonical key, or "n:" and the name of a column the program does not know
	Name  string `json:"name"`
	Units string `json:"units"`
	Logs  int    `json:"logs"` // how many of the logs hold it
	// Derived says what the channel was worked out from, where a log does
	// not hold it as a column of its own (the first such log speaks).
	Derived string `json:"derived,omitempty"`
}

// loggedView is what one channel of the logs read on each cell of a map.
//
// Every row of a log counts on one cell: the one nearest to where the engine
// ran on that row (the cell with the largest share of the lookup; of cells
// with equal shares, the first). A cell then shows the mean, the lowest and
// the highest reading of its rows. The mean is weighted by how long each row
// stands, so that a log written at an uneven rate does not count its fast
// stretches more. A row counts only when it can be placed on the map and
// holds a reading of the channel. (The shading "where the logs ran" divides
// a row among the cells around it instead; the two answer different
// questions.)
type loggedView struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Units   string  `json:"units"`
	Mean    Matrix  `json:"mean"`
	Min     Matrix  `json:"min"`
	Max     Matrix  `json:"max"`
	Seconds Matrix  `json:"seconds"` // time of the rows with a reading nearest to each cell
	Rows    [][]int `json:"rows"`    // how many rows with a reading lay nearest to each cell
	Total   float64 `json:"total"`   // seconds with a reading that could be placed
	Without float64 `json:"without"` // seconds that could be placed, in logs that hold the channel, on rows without a reading of it
	// Lacking names the logs that do not hold the channel, Other the logs
	// that hold a column of its name in another unit. Neither counts.
	Lacking []string `json:"lacking,omitempty"`
	Other   []string `json:"other,omitempty"`
}

// offerOf lists the channels of the logs: the ones the program knows in
// their usual order, then the columns it does not know as they come.
func offerOf(logs []*logdata.Log) []channelOffer {
	var out []channelOffer
	at := map[string]int{}
	put := func(id, name string, c *logdata.Channel) {
		i, ok := at[id]
		if !ok {
			i = len(out)
			at[id] = i
			out = append(out, channelOffer{ID: id, Name: name, Units: c.Units})
		}
		out[i].Logs++
		if c.Derived && out[i].Derived == "" {
			out[i].Derived = c.Note
			if c.Note == "" {
				out[i].Derived = "other columns of the log"
			}
		}
	}
	for _, info := range logdata.Known {
		for _, l := range logs {
			if c := l.Channel(info.Key); c != nil {
				put("k:"+info.Key, info.Name, c)
			}
		}
	}
	for _, l := range logs {
		seen := map[string]bool{}
		for _, c := range l.Channels {
			if c.Key == "" && c.Name != "" && !seen[c.Name] {
				seen[c.Name] = true
				put("n:"+c.Name, c.Name, c)
			}
		}
	}
	return out
}

// loggedChannel finds a channel of a log by the id of an offer.
func loggedChannel(l *logdata.Log, id string) *logdata.Channel {
	switch {
	case strings.HasPrefix(id, "k:"):
		return l.Channel(id[2:])
	case strings.HasPrefix(id, "n:"):
		for _, c := range l.Channels {
			if c.Key == "" && c.Name == id[2:] {
				return c
			}
		}
	}
	return nil
}

// loggedName says what a channel id stands for when no log holds it: the
// name and units of a channel the program knows, or the name of the column.
func loggedName(id string) (name, units string, err error) {
	switch {
	case strings.HasPrefix(id, "k:"):
		if info, ok := logdata.InfoFor(id[2:]); ok {
			return info.Name, info.Units, nil
		}
	case strings.HasPrefix(id, "n:") && len(id) > 2:
		return id[2:], "", nil
	}
	return "", "", fmt.Errorf("the logs have no channel %q", id)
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
//
// With a channel named, the result also says what that channel read on each
// cell: see loggedView.
func (s *session) trace(id string, logs []*logdata.Log, channel string) (*traceView, error) {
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
	grid2 := func(fill float64) [][]float64 {
		g := make([][]float64, m.Rows())
		for r := range g {
			g[r] = make([]float64, m.Cols())
			for c := range g[r] {
				g[r][c] = fill
			}
		}
		return g
	}
	sec := grid2(0)
	tv.Offer = offerOf(logs)
	// What the channel that was asked for read on the rows nearest to each
	// cell: their readings times how long each stands, summed, and the
	// lowest and the highest of them.
	var lv *loggedView
	var sum [][]float64
	held := false // a log holds the channel
	if channel != "" {
		lv = &loggedView{ID: channel, Mean: grid2(math.NaN()), Min: grid2(math.NaN()), Max: grid2(math.NaN()), Seconds: grid2(0), Rows: make([][]int, m.Rows())}
		if lv.Name, lv.Units, err = loggedName(channel); err != nil {
			return nil, err
		}
		for r := range lv.Rows {
			lv.Rows[r] = make([]int, m.Cols())
		}
		sum = grid2(0)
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
		var cv []float64
		if lv != nil {
			switch ch := loggedChannel(l, channel); {
			case ch == nil:
				lv.Lacking = append(lv.Lacking, l.Name)
			case !held:
				// The first log that holds the channel says in what
				// unit it is shown.
				held, lv.Units, cv = true, ch.Units, ch.Data
			case ch.Units != lv.Units:
				unit := ch.Units
				if unit == "" {
					unit = "no unit"
				}
				lv.Other = append(lv.Other, fmt.Sprintf("%s (%s)", l.Name, unit))
			default:
				cv = ch.Data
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
			near := -1 // the cell with the largest share
			for k, c := range cells {
				if c.Row < len(sec) && c.Col < len(sec[c.Row]) {
					sec[c.Row][c.Col] += dt * c.Weight
					if near < 0 || c.Weight > cells[near].Weight {
						near = k
					}
				}
			}
			tv.Total += dt
			if clamped {
				tv.Outside += dt
			}
			if cv == nil || near < 0 {
				continue
			}
			v := cv[i]
			if math.IsNaN(v) {
				lv.Without += dt
				continue
			}
			lv.Total += dt
			n := cells[near]
			lv.Seconds[n.Row][n.Col] += dt
			sum[n.Row][n.Col] += v * dt
			lv.Rows[n.Row][n.Col]++
			if lo := lv.Min[n.Row][n.Col]; math.IsNaN(lo) || v < lo {
				lv.Min[n.Row][n.Col] = v
			}
			if hi := lv.Max[n.Row][n.Col]; math.IsNaN(hi) || v > hi {
				lv.Max[n.Row][n.Col] = v
			}
		}
	}
	tv.Seconds = sec
	if lv != nil {
		for r := range sum {
			for c := range sum[r] {
				if lv.Seconds[r][c] > 0 {
					// A sum of readings times their time, divided by
					// the time, can leave the range of the readings
					// by a rounding step; the mean of a cell never
					// lies outside its lowest and highest reading.
					lv.Mean[r][c] = math.Min(math.Max(sum[r][c]/lv.Seconds[r][c], lv.Min[r][c]), lv.Max[r][c])
				}
			}
		}
		tv.Logged = lv
	}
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
