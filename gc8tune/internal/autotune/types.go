// Package autotune turns data logs into suggested changes to a tune. Every
// suggestion carries the evidence it rests on, nothing is applied until the
// caller asks, and each pass is limited in how far it may move a cell.
//
// The modules work from what the stock sensors of this car can show: fuel
// trims for the MAF calibration, knock retard for ignition timing, and the
// wastegate correction for boost control. Open-loop fuelling is only judged
// when a wideband channel is present.
package autotune

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"

	"gc8tune/internal/defs"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// Severity levels of a finding.
const (
	Info   = "info"
	Warn   = "warn"
	Danger = "danger"
)

// Finding is an observation about the logs or the tune that the user should
// read. Findings never change the tune by themselves.
type Finding struct {
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	MapID    string `json:"mapId,omitempty"`
	// Inherited is set by LintDraft when the draft does not add to the
	// finding: the tune the draft was made from already had it.
	Inherited bool `json:"inherited,omitempty"`
	// deps lists maps besides MapID that the finding was worked out from.
	deps []string
	// stoodIn is set on a finding of the draft checks whose comparison was
	// made with the tune the draft came from, because the reference does
	// not hold the map in a size that can be compared.
	stoodIn bool
}

// Evidence summarises the log samples attributed to one table cell.
type Evidence struct {
	Weight  float64 `json:"weight"`  // sample-equivalents
	Seconds float64 `json:"seconds"` // time spent on the cell
	Mean    float64 `json:"mean"`    // mean of the measured quantity
	Std     float64 `json:"std"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Events  float64 `json:"events,omitempty"` // discrete events (knock)
}

// CellChange is a suggested new value for one cell.
type CellChange struct {
	Row    int     `json:"row"`
	Col    int     `json:"col"`
	Old    float64 `json:"old"`
	New    float64 `json:"new"`
	Reason string  `json:"reason"`
}

// MapChange holds the suggestions and evidence for one map.
type MapChange struct {
	MapID    string       `json:"mapId"`
	Quantity string       `json:"quantity"` // what Evidence.Mean measures, e.g. "fuel trim %"
	Cells    []CellChange `json:"cells"`
	Evidence [][]Evidence `json:"evidence"` // rows × cols, same shape as the map
}

// Proposal is the output of one auto-tune module.
type Proposal struct {
	Module   string         `json:"module"`
	Title    string         `json:"title"`
	Summary  string         `json:"summary"`
	Maps     []*MapChange   `json:"maps"`
	Findings []Finding      `json:"findings"`
	Samples  SampleCounts   `json:"samples"`
	Options  any            `json:"options"`
	Extra    map[string]any `json:"extra,omitempty"`
}

// SampleCounts explains what happened to the log samples a module looked at.
type SampleCounts struct {
	Total    int            `json:"total"`
	Used     int            `json:"used"`
	Rejected map[string]int `json:"rejected"` // reason → count
}

func (s *SampleCounts) reject(reason string) {
	if s.Rejected == nil {
		s.Rejected = map[string]int{}
	}
	s.Rejected[reason]++
}

func (p *Proposal) find(sev, title, format string, a ...any) {
	p.Findings = append(p.Findings, Finding{Severity: sev, Title: title, Detail: fmt.Sprintf(format, a...)})
}

// Changes returns the number of cells the proposal would change.
func (p *Proposal) Changes() int {
	n := 0
	for _, m := range p.Maps {
		n += len(m.Cells)
	}
	return n
}

// ErrStale is returned by Apply when a cell no longer holds the value the
// proposal was computed from.
var ErrStale = errors.New("the tune changed after this analysis was run; run the analysis again")

// Apply writes a proposal's cell changes into a tune. Values are stored with
// the file's own number of decimals, so the stored value can differ slightly
// from the suggestion; the returned changes list what was actually written.
// Cells whose stored text does not change are left out.
//
// Apply is all-or-nothing. Every cell is checked first: it must exist, it
// must still hold the value the proposal started from, and the new value
// must be writable. Only then is anything changed.
func Apply(t *tune.File, p *Proposal) ([]tune.Change, error) {
	type write struct {
		m        *tune.Map
		id       string
		r, c     int
		old, tok string
		oldVal   float64
	}
	var plan []write
	for _, mc := range p.Maps {
		m := t.Map(mc.MapID)
		if m == nil {
			return nil, fmt.Errorf("map %q is not in the tune", mc.MapID)
		}
		if m.ReadOnly != "" {
			return nil, fmt.Errorf("%s cannot be edited: %s", mc.MapID, m.ReadOnly)
		}
		for _, c := range mc.Cells {
			if c.Row < 0 || c.Row >= m.Rows() || c.Col < 0 || c.Col >= m.Cols() {
				return nil, fmt.Errorf("%s: cell %d,%d is outside the map", mc.MapID, c.Row, c.Col)
			}
			if nan(c.New) {
				return nil, fmt.Errorf("%s[%d][%d]: the suggested value is not a number", mc.MapID, c.Row, c.Col)
			}
			oldTok := m.Text(c.Row, c.Col)
			was, err := m.Format(c.Row, c.Col, c.Old)
			if err != nil || was != oldTok {
				return nil, fmt.Errorf("%s[%d][%d] holds %s, the analysis started from %s: %w", mc.MapID, c.Row, c.Col, oldTok, was, ErrStale)
			}
			tok, err := m.Format(c.Row, c.Col, c.New)
			if err != nil {
				return nil, fmt.Errorf("%s[%d][%d]: %w", mc.MapID, c.Row, c.Col, err)
			}
			if tok != oldTok {
				plan = append(plan, write{m, mc.MapID, c.Row, c.Col, oldTok, tok, m.Value(c.Row, c.Col)})
			}
		}
	}
	out := make([]tune.Change, 0, len(plan))
	for i, w := range plan {
		if err := w.m.SetText(w.r, w.c, w.tok); err != nil {
			for _, u := range plan[:i] {
				u.m.SetText(u.r, u.c, u.old)
			}
			return nil, fmt.Errorf("%s[%d][%d]: %w", w.id, w.r, w.c, err)
		}
		out = append(out, tune.Change{MapID: w.id, Row: w.r, Col: w.c, Old: w.old, New: w.tok, OldValue: w.oldVal, NewValue: w.m.Value(w.r, w.c)})
	}
	return out, nil
}

// prepared holds per-sample helpers computed once per log.
type prepared struct {
	log   *logdata.Log
	n     int
	dt    []float64 // time represented by each sample, seconds
	quiet []float64 // seconds since the last transient (throttle or airflow)
}

// prepare computes sample durations and time-since-transient. A transient is
// a throttle movement faster than tpsRate (%/s) or an airflow change faster
// than airRate (fraction of the reading per second).
func prepare(l *logdata.Log, tpsRate, airRate float64) *prepared {
	n := l.Len()
	p := &prepared{log: l, n: n, dt: make([]float64, n), quiet: make([]float64, n)}
	typ := l.SampleInterval()
	if typ <= 0 {
		typ = 0.1
	}
	for i := 0; i < n; i++ {
		d := typ
		if i+1 < n && !l.Gap[i+1] {
			if v := l.Time[i+1] - l.Time[i]; v > 0 && v < 5*typ {
				d = v
			}
		}
		p.dt[i] = d
	}
	tr := l.Rate(logdata.TPS)
	var ar []float64
	air := l.Get(logdata.MAF)
	if air == nil {
		air = l.Get(logdata.MAFVolts)
	}
	if air != nil {
		key := logdata.MAF
		if l.Get(logdata.MAF) == nil {
			key = logdata.MAFVolts
		}
		ar = l.Rate(key)
	}
	q := 0.0
	for i := 0; i < n; i++ {
		if l.Gap[i] {
			q = 0
		}
		transient := false
		if tr != nil && !math.IsNaN(tr[i]) && math.Abs(tr[i]) > tpsRate {
			transient = true
		}
		if ar != nil && !math.IsNaN(ar[i]) && air[i] > 0 && math.Abs(ar[i])/math.Max(air[i], 1) > airRate {
			transient = true
		}
		if transient {
			q = 0
		} else if i > 0 {
			q += l.Time[i] - l.Time[i-1]
		}
		p.quiet[i] = q
	}
	return p
}

// spellMin is how long, in seconds, a run of lean wideband readings has to
// last for its samples to count as a lean condition when they were taken
// while throttle or airflow was changing. A reading or two that far out as
// the throttle opens can come from the wideband's delay as much as from the
// mixture; half a second of them cannot.
const spellMin = 0.5

// spell follows a run of consecutive samples that share a condition, such
// as the wideband reading lean in power mode. When the run ends, each of
// its samples is told whether the run lasted at least spellMin seconds.
// What a sample makes of that is its own business: one taken in steady
// running usually counts whatever the answer.
type spell struct {
	last int // the last sample of the run
	dur  float64
	rows []func(long bool)
}

// add puts sample i, which stands for dt seconds, into the run. A sample
// that does not follow the last one starts a new run. A sample is added
// once.
func (s *spell) add(i int, dt float64, settle func(long bool)) {
	if len(s.rows) > 0 && s.last != i-1 {
		s.end()
	}
	s.last = i
	s.dur += dt
	s.rows = append(s.rows, settle)
}

// end closes the run, if there is one, and settles its samples.
func (s *spell) end() {
	long := s.dur >= spellMin
	for _, settle := range s.rows {
		settle(long)
	}
	s.rows, s.dur = s.rows[:0], 0
}

// leanMin is how far lean of the commanded mixture, in percent, a wideband
// reading in power mode has to be to count as lean.
const leanMin = 4.0

// peEdge is how long, in seconds, after power mode starts and before it
// ends a wideband reading is not taken at its word on its own. As the ECU
// goes into power mode the richer mixture has not reached the sensor yet,
// and as the throttle closes, the fuel cut that follows shows on the last
// samples of power mode, because the wideband reads late. A lean reading
// there counts only as part of a run of spellMin seconds or more.
const peEdge = 0.3

// peEdges marks the samples of power mode that lie within peEdge seconds of
// the start or the end of their run of power mode. A run that starts with
// the recording has no start in this sense, and one that ends with it no
// end: nothing changed there.
func peEdges(l *logdata.Log, pe []bool) []bool {
	n := len(pe)
	out := make([]bool, n)
	for i := 0; i < n; {
		if !pe[i] {
			i++
			continue
		}
		j := i
		for j+1 < n && pe[j+1] && !l.Gap[j+1] {
			j++
		}
		// The run is samples i..j.
		startsInside := i > 0 && !l.Gap[i]
		endsInside := j+1 < n && !l.Gap[j+1]
		for k := i; k <= j; k++ {
			if startsInside && l.Time[k]-l.Time[i] < peEdge {
				out[k] = true
			}
			if endsInside && l.Time[j]-l.Time[k] < peEdge {
				out[k] = true
			}
		}
		i = j + 1
	}
	return out
}

// active reports, for each sample, whether a channel is moving: its range
// over a window of ±half seconds exceeds minRange. Short-term fuel trim that
// sits perfectly still means the ECU is not correcting, i.e. open loop.
//
// The window's smallest and largest value are tracked with two queues, so
// the work grows with the number of samples and not with the number of
// samples times the window length. A log whose clock stands still puts every
// sample into every window; counting through each window would then take
// hours for a long recording.
func active(l *logdata.Log, v []float64, half, minRange float64) []bool {
	n := len(v)
	out := make([]bool, n)
	// maxQ holds sample numbers whose values fall from front to back, minQ
	// ones whose values rise: the front of each is the window's extreme.
	var maxQ, minQ []int
	lo, hi := 0, -1 // the window is samples lo..hi
	for i := 0; i < n; i++ {
		for hi+1 < n && (hi < i || l.Time[hi+1]-l.Time[i] <= half) {
			hi++
			x := v[hi]
			if math.IsNaN(x) {
				continue
			}
			for len(maxQ) > 0 && v[maxQ[len(maxQ)-1]] <= x {
				maxQ = maxQ[:len(maxQ)-1]
			}
			maxQ = append(maxQ, hi)
			for len(minQ) > 0 && v[minQ[len(minQ)-1]] >= x {
				minQ = minQ[:len(minQ)-1]
			}
			minQ = append(minQ, hi)
		}
		for lo < i && l.Time[i]-l.Time[lo] > half {
			lo++
		}
		for len(maxQ) > 0 && maxQ[0] < lo {
			maxQ = maxQ[1:]
		}
		for len(minQ) > 0 && minQ[0] < lo {
			minQ = minQ[1:]
		}
		if len(maxQ) > 0 && len(minQ) > 0 {
			out[i] = v[maxQ[0]]-v[minQ[0]] > minRange
		}
	}
	return out
}

func nan(v ...float64) bool {
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return true
		}
	}
	return false
}

func at(v []float64, i int) float64 {
	if v == nil {
		return math.NaN()
	}
	return v[i]
}

func roundStep(x, step float64) float64 { return math.Round(x/step) * step }

// storable returns v as the tune file will hold it: moved onto the map's
// value grid where that grid is known firmly, and rounded to the map's
// decimals the same way the file writer rounds.
func storable(d *defs.Map, v float64) float64 {
	if d == nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return v
	}
	if d.Snap {
		if g, ok := d.OnGrid(v); ok {
			v = g
		}
	}
	out, err := strconv.ParseFloat(strconv.FormatFloat(v, 'f', d.Dec, 64), 64)
	if err != nil {
		return v
	}
	return out
}

// mirror repeats a map's changes in its variant maps (for example map set B
// of the spark tables) wherever the variant held the same value as the main
// map before the change, so that maps which were identical stay identical.
//
// allowed, when given, has the last word on each repeated value: it gets the
// variant map, the cell, the old value and the value the main map moves to,
// and returns the value the variant may move to. That is how a rule the main
// change obeys (no further than the reference) is kept in the variant, whose
// reference can hold something else.
//
// It returns the number of changed cells whose variant differed and was
// therefore left alone, and the number that allowed held back in part or in
// full.
func mirror(p *Proposal, cal *model.Cal, src *MapChange, allowed func(id string, row, col int, old, nv float64) float64) (differs, held int) {
	d := cal.Defs.Map(src.MapID)
	if d == nil || len(src.Cells) == 0 {
		return 0, 0
	}
	for _, id := range d.Mirror {
		tw := cal.Table(id)
		if tw == nil {
			continue
		}
		mc := &MapChange{MapID: id, Quantity: src.Quantity, Evidence: src.Evidence}
		for _, ch := range src.Cells {
			if !(ch.Row < len(tw.Z) && ch.Col < len(tw.Z[ch.Row]) && tw.Z[ch.Row][ch.Col] == ch.Old) {
				differs++
				continue
			}
			nv, reason := ch.New, "kept identical to "+name(cal, src.MapID)+": "+ch.Reason
			if allowed != nil {
				if nv = allowed(id, ch.Row, ch.Col, ch.Old, ch.New); nv != ch.New {
					held++
					reason = "following " + name(cal, src.MapID) + " as far as the reference holds in this map: " + ch.Reason
				}
			}
			if nv != ch.Old {
				mc.Cells = append(mc.Cells, CellChange{Row: ch.Row, Col: ch.Col, Old: ch.Old, New: nv, Reason: reason})
			}
		}
		if len(mc.Cells) > 0 {
			p.Maps = append(p.Maps, mc)
		}
	}
	return differs, held
}

func sortedKeys(m map[string]int) []string {
	k := make([]string, 0, len(m))
	for s := range m {
		k = append(k, s)
	}
	sort.Strings(k)
	return k
}
