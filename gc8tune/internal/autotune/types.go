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
	// named lists the maps among deps that the text of the finding names as
	// differing from the side they were compared with.
	named []string
	// stoodIn is set on a finding of the draft checks whose comparison was
	// made with the tune the draft came from, because the reference does
	// not hold the map in a size that can be compared.
	stoodIn bool
}

// Evidence summarises the log samples attributed to one table cell.
type Evidence struct {
	Hold    string  `json:"hold,omitempty"` // reason a proposed direction was withheld
	Weight  float64 `json:"weight"`         // sample-equivalents
	Seconds float64 `json:"seconds"`        // time spent on the cell
	Mean    float64 `json:"mean"`           // mean of the measured quantity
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
	// Held lists the changes the data asks for that are not suggested,
	// because something speaks against them: see against.go. They are not
	// among Cells, so nothing that accepts suggestions can apply them.
	Held []HeldChange `json:"held,omitempty"`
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
	quiet []float64 // seconds since the last transient (throttle or airflow) or pause
}

// assumed reports whether the time of row i is an assumption: the file
// holds none for it (logdata.Log.TimeAssumed).
func (p *prepared) assumed(i int) bool {
	a := p.log.TimeAssumed
	return a != nil && i >= 0 && i < len(a) && a[i]
}

// prepare computes sample durations and time-since-transient. A transient is
// a throttle movement faster than tpsRate (%/s) or an airflow change faster
// than airRate (fraction of the reading per second). A pause in the log
// counts like one: the time since starts again at the first row after it.
// So does a row whose time is an assumption (logdata.Log.TimeAssumed): how
// long lies between it and the rows next to it is not known, as across a
// pause. The time since is zero on such a row and on the first row after
// it, and runs on from there: such a row never shows steady running, at the
// end of a log either, where no pause follows it.
func prepare(l *logdata.Log, tpsRate, airRate float64) *prepared {
	n := l.Len()
	p := &prepared{log: l, n: n, dt: make([]float64, n), quiet: make([]float64, n)}
	typ := l.SampleInterval()
	if typ <= 0 {
		typ = 0.1
	}
	for i := 0; i < n; i++ {
		d, known := typ, false
		if i+1 < n && !l.Gap[i+1] {
			if v := l.Time[i+1] - l.Time[i]; v > 0 && v < 5*typ {
				d, known = v, true
			}
		}
		// A row with no row after it (the last of the log or of a recording
		// in it, or the last before a pause) does not say how long it stands
		// for. It is given the time of the row before it, and no more than
		// the typical row of the file: where the last rows of a file are
		// written faster than the rest, the last of them is no longer than
		// the others. How long the engine ran on a cell is evidence, so the
		// shorter of the two is taken.
		if !known && i > 0 && !l.Gap[i] {
			if v := l.Time[i] - l.Time[i-1]; v > 0 && v < d {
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
		if l.Gap[i] || p.assumed(i) {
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
		} else if i > 0 && !l.Gap[i] && !p.assumed(i) && !p.assumed(i-1) {
			// The time across a pause is not time in which throttle and
			// airflow were steady: what they did meanwhile is not in the
			// log. Nor is time that is an assumption.
			q += l.Time[i] - l.Time[i-1]
		}
		p.quiet[i] = q
	}
	return p
}

// standFor returns how long each row of l stands for in an analysis that
// reads only the rows for which read says so: what prepare gives on the log
// without the others. A row that is not read stands for nothing, and its
// time goes with the row read before it, within the limits prepare sets. A
// pause anywhere between two rows read is a pause before the second, as
// where rows are set aside (logdata.Log.EngineRows). This keeps what "What
// the analyses assume" in docs/safety-and-limits.md says of a row with an
// empty field: how long something lasted is judged from the rows that are
// left (line 23cj).
func standFor(l *logdata.Log, read func(i int) bool) []float64 {
	out := make([]float64, l.Len())
	left := &logdata.Log{}
	var rows []int
	pause := false
	for i := range out {
		if l.Gap != nil && l.Gap[i] {
			pause = true
		}
		if !read(i) {
			continue
		}
		left.Time = append(left.Time, l.Time[i])
		left.Gap = append(left.Gap, pause && len(rows) > 0)
		rows = append(rows, i)
		pause = false
	}
	pr := prepare(left, 1e9, 1e9)
	for k, i := range rows {
		out[i] = pr.dt[k]
	}
	return out
}

// pickFlags is logdata.Pick for flags: v at the rows given, or v itself
// where either is nil.
func pickFlags(v []bool, rows []int) []bool {
	if v == nil || rows == nil {
		return v
	}
	out := make([]bool, len(rows))
	for k, i := range rows {
		out[k] = v[i]
	}
	return out
}

// restsOn says whether the wideband evidence of engine row k rests on the
// readings of observation e (logdata.WidebandAlignment.RestsOn). rows maps
// the engine rows to the rows of the log the alignment and the observations
// were made from (nil: the same rows). Without an alignment, the evidence
// of no row rests on any reading.
func restsOn(a logdata.WidebandAlignment, rows []int) func(int, logdata.WidebandObservation) bool {
	return func(k int, e logdata.WidebandObservation) bool {
		if rows != nil {
			if k < 0 || k >= len(rows) {
				return false
			}
			k = rows[k]
		}
		return a.RestsOn(k, e)
	}
}

// leanFor begins a finding on lean wideband readings: for how long they
// lasted where their time was read from the log (secs), and on how many
// readings it was an assumption (untimed), the row's own time or that of a
// row the reading was moved from by the wideband's delay. How long those
// lasted is not known, so they are counted, not timed (Codex's issue 24).
// where says under what condition ("under load").
func leanFor(where string, secs float64, untimed int) string {
	switch {
	case untimed == 0:
		return fmt.Sprintf("For %s s %s", leanSeconds(secs), where)
	case secs == 0:
		return fmt.Sprintf("On %d reading(s) %s whose time is an assumption,", untimed, where)
	default:
		return fmt.Sprintf("For %s s %s, and on %d reading(s) whose time is an assumption,", leanSeconds(secs), where, untimed)
	}
}

// A controller reading judged against no ECU poll
// (logdata.WidebandObservation.Outside): the title of the warning that
// counts such readings, where they lie, and the hold they put on a cell
// or point.
const (
	outsideTitle = "Wideband reading judged against no ECU poll"
	outsideWhere = "before the first poll of the log or after a pause, after the last one before a pause or the end of the log, between two polls more than half a second from both, or in a part of the log without a poll"
	outsideHold  = "controller reading judged against no ECU poll"
)

// leanSeconds writes a measured duration to a tenth of a second. Two
// controller readings 1/64 s apart are 0.03 s of measured lean mixture,
// which must not read as no time at all (PR 32 review).
func leanSeconds(secs float64) string {
	if secs > 0 && secs < 0.05 {
		return "less than 0.1"
	}
	return fmt.Sprintf("%.1f", secs)
}

// leanUntimed says, after leanFor, what readings whose time is an
// assumption leave open.
func leanUntimed(untimed int) string {
	if untimed == 0 {
		return ""
	}
	return " How long the readings whose time is an assumption lasted is not known (user guide, \"Which logs work\"), so they are reported however few they are."
}

// timeAssumed is why a sample that would size a correction is not taken
// where the time of its row is an assumption (logdata.Log.TimeAssumed): how
// long it took, and how long the engine had run steadily before it, is not
// known. Codex's comment on issue 12 (14:48 UTC): rows given times 0.1 s
// apart where the time column could not be read made seven airflow
// proposals.
const timeAssumed = "time of the row assumed, not read from the log"

// spellMin is how long, in seconds, a run of lean wideband readings has to
// last for its samples to count as a lean condition when they were taken
// while throttle or airflow was changing. A reading or two that far out as
// the throttle opens can come from the wideband's delay as much as from the
// mixture; half a second of them cannot.
const spellMin = 0.5

// timeSlack is what two lengths of time may differ by and still count as
// the same, in seconds. Times in a log are sums and differences of decimal
// fractions, which do not come out exact: five samples of 0.1 s must not
// fall short of half a second by a rounding error.
const timeSlack = 1e-6

// spellGap is how long, in seconds, a run of samples that share a condition
// survives without one of its samples. Samples in between that say nothing
// about the condition (an empty field, a sample that cannot be placed or
// judged) do not end the run; a longer silence does.
const spellGap = 0.5

// spell follows a run of samples that share a condition, such as the
// wideband reading lean in power mode. When the run ends, each of its
// samples is told whether the run lasted at least spellMin seconds. What a
// sample makes of that is its own business: one taken in steady running
// usually counts whatever the answer.
//
// A run ends when its owner says so, which it does at a sample that shows
// the condition is over (endAt) and at a break in the recording (end), or
// when more than spellGap seconds pass without a sample of the run. Samples
// that say nothing either way are simply not added: the time they stand
// for is part of the run where a sample of the run, or the one that ends
// it, follows them within spellGap seconds.
type spell struct {
	last int     // the last sample of the run
	to   float64 // where the run reaches to: the time of its last sample plus what that sample stands for
	dur  float64
	rows []func(long bool)
}

// add puts sample i, taken at time at and standing for dt seconds, into the
// run. A sample is added once.
func (s *spell) add(i int, at, dt float64, settle func(long bool)) {
	if len(s.rows) > 0 && i != s.last+1 {
		// Samples in between said nothing. A short silence is part of the
		// run; a long one ends it.
		switch silent := at - s.to; {
		case silent > spellGap+timeSlack:
			s.end()
		case silent > 0:
			s.dur += silent
		}
	}
	s.last, s.to = i, at+dt
	s.dur += dt
	s.rows = append(s.rows, settle)
}

// endAt ends the run, if there is one, at sample i, taken at time at,
// which shows that the condition is over. Samples between the last one of
// the run and i said nothing either way: as between two samples of the run
// (add), a short silence is part of the run and a longer one is not. So
// how long the run lasted is judged from the samples that are left, as
// "What the analyses assume" in docs/safety-and-limits.md says of a row
// with an empty field, also where such a row is the last before the one
// that ends the run (line 23cl).
func (s *spell) endAt(i int, at float64) {
	if len(s.rows) > 0 && i != s.last+1 {
		if silent := at - s.to; silent > 0 && silent <= spellGap+timeSlack {
			s.dur += silent
		}
	}
	s.end()
}

// end closes the run, if there is one, and settles its samples.
func (s *spell) end() {
	long := s.dur >= spellMin-timeSlack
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
// the start or the end of their run of power mode. pe says whether a sample
// is one of power mode, known whether the log shows that at all. A run
// starts after a sample that is known not to be power mode and ends before
// the next such sample; samples whose mode is not known lie inside a run or
// outside it without ending it, and are not marked themselves. A run that
// starts with the recording has no start in this sense, and one that ends
// with it no end: nothing changed there.
func peEdges(l *logdata.Log, pe, known []bool) []bool {
	n := len(pe)
	out := make([]bool, n)
	for a := 0; a < n; {
		// One recording: samples a..b-1.
		b := a + 1
		for b < n && !l.Gap[b] {
			b++
		}
		// The samples of it whose mode is known, in order.
		var ks []int
		for i := a; i < b; i++ {
			if known[i] {
				ks = append(ks, i)
			}
		}
		for u := 0; u < len(ks); {
			if !pe[ks[u]] {
				u++
				continue
			}
			v := u
			for v+1 < len(ks) && pe[ks[v+1]] {
				v++
			}
			// The run is the known samples ks[u]..ks[v].
			startsInside, endsInside := u > 0, v+1 < len(ks)
			first, last := l.Time[ks[u]], l.Time[ks[v]]
			for _, k := range ks[u : v+1] {
				if startsInside && l.Time[k]-first < peEdge {
					out[k] = true
				}
				if endsInside && last-l.Time[k] < peEdge {
					out[k] = true
				}
			}
			u = v + 1
		}
		a = b
	}
	return out
}

// sideRows counts the rows that were set aside because they hold no engine
// channel: see logdata.Log.EngineRows.
type sideRows struct {
	rows, logs int
	name       string // the first such log
	// kept names, for the note, the readings that keep a row from being set
	// aside in this analysis besides the engine channels.
	kept string
}

// engine returns the log an analysis goes through, which is the log without
// such rows, and the row of the full log each of its rows is. The rows that
// were set aside are counted as samples that were left out. A row that
// holds a reading of one of the channels named in keep is not set aside.
func (s *sideRows) engine(p *Proposal, full *logdata.Log, keep ...string) (*logdata.Log, []int) {
	l, rows := full.EngineRows(keep...)
	if rows == nil {
		return l, nil
	}
	k := full.Len() - l.Len()
	s.rows += k
	s.logs++
	if s.name == "" {
		s.name = full.Name
	}
	p.Samples.Total += k
	if p.Samples.Rejected == nil {
		p.Samples.Rejected = map[string]int{}
	}
	p.Samples.Rejected["row without an engine channel"] += k
	return l, rows
}

// report says that rows were set aside, and what became of what they hold.
func (s *sideRows) report(p *Proposal, wideband bool) {
	if s.rows == 0 {
		return
	}
	what := "Nothing on those rows is used by this analysis."
	if wideband {
		what = "The analysis aligns a wideband reading on one of those rows to its recorded time."
	}
	hold := "hold no reading of engine speed, load, airflow, MAF voltage or throttle"
	if s.kept != "" {
		hold += ", and none of " + s.kept
	}
	p.find(Info, "Rows without an engine channel", "%d row(s) in %d log(s) (%s is one) %s. A log has such rows when a second log, a wideband controller's for example, was merged into it by time. They were set aside, and the analysis went through the rows of the engine channels as the ECU's logger wrote them. %s", s.rows, s.logs, s.name, hold, what)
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
