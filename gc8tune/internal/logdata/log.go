// Package logdata reads data logs (CSV) into a common vocabulary of channels
// and units, so that every analysis works the same way whichever program
// recorded the log.
package logdata

import (
	"math"
	"slices"
	"sort"
	"sync/atomic"
)

// StandardBaro is the fixed standard sea-level pressure in kPa. The same
// number is used as a labeled atmosphere estimate when a log has no barometer.
const StandardBaro = 101.325

// Channel is one column of a log.
type Channel struct {
	// Conflicting wideband observations at an original timestamp, including
	// conflicts whose other row disappears when interleaved rows are filtered.
	timeConflict    []bool
	Name            string    // column name as written in the file, without units
	SrcUnits        string    // units as written in the file
	Key             string    // canonical key, or "" when the column is not mapped
	Units           string    // units of Data: canonical when Key is set, else SrcUnits
	Note            string    // conversion or assumption applied while importing
	Derived         bool      // computed from other channels rather than read from the file
	ByHand          bool      // what the column is read as was set by hand (Options.Mapping), not by its name
	UnverifiedScale bool      // scale inferred by magnitude (display only)
	Data            []float64 // one value per sample; NaN when missing
}

// Log is a time series of channels sampled together.
type Log struct {
	Name             string
	SourceSHA        string    // SHA-256 of the original CSV bytes
	SSMRecording     bool      // created from the diagnostic link
	WidebandTune     string    // current tune SHA-256 when this sensor was verified
	WidebandKey      string    // canonical candidate selected during verification
	ExternalWideband bool      // verified independent external controller
	WidebandDelay    *float64  // documented sensor and transport delay in seconds
	Time             []float64 // seconds from the first sample, never decreasing
	Gap              []bool    // Gap[i] reports a discontinuity between sample i-1 and i
	// The native recorder distinguishes a failed scan from a disconnected link.
	// Each map contains only marked row indices. A nil map means the column
	// was absent; Gap also includes discontinuities inferred from the clock.
	MissedScans map[int]bool
	LinkLosses  map[int]bool
	// PortChanges holds, for a row of LinkLosses, what the file says of the
	// ports of that lost link (LinkPortsLine). Nil when it says nothing.
	PortChanges map[int]PortChange
	// Restart[i] is set where a new recording begins at sample i: the time
	// in the file went backwards, or the date in front of it changed in a
	// way that could not be read or jumped by more than 366 days. How long
	// lies between sample i-1 and i is then not known, whatever Time says.
	// Nil when there is none.
	Restart  []bool
	Channels []*Channel
	Warnings []string

	// DriveDetails holds the original recorder identification and parameter
	// selection for display. Older and third-party CSVs generally omit it.
	DriveDetails *DriveDetails
	// TimeEstimated is set when the times of the rows are not what the file
	// says: it has no usable time column, one in which more than half of
	// the rows hold no time that can be read, or one that is coarser than
	// the logging rate. How long something lasted is then an estimate, and
	// nothing that needs that as evidence is drawn from the log.
	TimeEstimated bool
	// unverifiedClock applies to every row: the time unit is unknown
	// or the normalized input explicitly marked its clock as estimated.
	// Other reasons for TimeEstimated may affect only part of the log.
	unverifiedClock bool
	coarseClock     bool               // repeated recording timestamps were spread on a coarse clock
	missingStamps   missingClockStamps // no timestamp read for these original rows, including bounded interpolation
	// TimeAssumed marks the rows whose time is an assumption: it is not read
	// from the file, nor worked out between two rows whose time is. That is
	// every row where the time column is missing or cannot be read; the rows
	// without a readable time that were given times a usual step apart from
	// one side only (at the start or the end of a log, next to a row whose
	// time is written the other way, next to a stretch the owner's list of
	// disturbed clocks names); and the rows that keep no time of their own
	// and lie in a pause (a row whose time is written the other way, a row
	// of such a stretch, a row without a time that nothing frames). How long
	// such a row took is not known, and neither is the time between it and
	// the rows next to it. Nil where there is none.
	TimeAssumed []bool

	// Preserve an explicit normalized layout even if every flag is zero:
	// a full-width log may need its separate allowance for clock metadata.
	hasRowTimeColumn bool

	// sourceRepeats records rows that shared their time with the preceding
	// row before coarse clocks were spread for display.
	sourceRepeats []bool
	byKey         map[string]*Channel
}

// missingClockStamps allocates one bit per absent timestamp in occupied
// 64-row blocks. Most imports supply a clock stamp for every recorded row.
type missingClockStamps map[int]uint64

func (m missingClockStamps) mark(row int)     { m[row/64] |= uint64(1) << (row % 64) }
func (m missingClockStamps) has(row int) bool { return m[row/64]&(uint64(1)<<(row%64)) != 0 }

// Len returns the number of samples.
func (l *Log) Len() int { return len(l.Time) }

// Restarts reports whether a new recording begins at sample i.
func (l *Log) Restarts(i int) bool {
	return i >= 0 && i < len(l.Restart) && l.Restart[i]
}

// Duration returns the logged time span in seconds.
func (l *Log) Duration() float64 {
	if len(l.Time) == 0 {
		return 0
	}
	return l.Time[len(l.Time)-1] - l.Time[0]
}

// Channel returns the channel mapped to a canonical key, or nil.
func (l *Log) Channel(key string) *Channel {
	if l.byKey == nil {
		l.reindex()
	}
	return l.byKey[key]
}

// Get returns the samples of a canonical channel, or nil when the log does
// not have it.
func (l *Log) Get(key string) []float64 {
	if c := l.Channel(key); c != nil {
		return c.Data
	}
	return nil
}

// EvidenceIAM returns a calibrated 0..1 ignition multiplier. A scale guessed
// from a CSV column's magnitude cannot establish full ignition authority.
func (l *Log) EvidenceIAM() []float64 {
	c := l.Channel(IAM)
	if c == nil || c.Derived || c.UnverifiedScale {
		return nil
	}
	// Live and synthetic channels can be built without going through CSV validation.
	for _, v := range c.Data {
		if v < 0 || v > 1 {
			return nil
		}
	}
	return c.Data
}

// Has reports whether the log has every listed canonical channel.
func (l *Log) Has(keys ...string) bool {
	for _, k := range keys {
		if l.Channel(k) == nil {
			return false
		}
	}
	return true
}

// Missing returns the listed canonical channels the log does not have.
func (l *Log) Missing(keys ...string) []string {
	var out []string
	for _, k := range keys {
		if l.Channel(k) == nil {
			out = append(out, k)
		}
	}
	return out
}

// Keys returns the canonical keys present, sorted.
func (l *Log) Keys() []string {
	if l.byKey == nil {
		l.reindex()
	}
	out := make([]string, 0, len(l.byKey))
	for k := range l.byKey {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (l *Log) reindex() {
	l.byKey = map[string]*Channel{}
	for _, c := range l.Channels {
		if c.Key != "" {
			if _, dup := l.byKey[c.Key]; !dup {
				l.byKey[c.Key] = c
			}
		}
	}
}

// Add appends a channel and makes it available by key. A key that is already
// taken is cleared on the new channel so the first mapping stays in effect.
func (l *Log) Add(c *Channel) {
	if l.byKey == nil {
		l.reindex()
	}
	if c.Key != "" {
		if _, dup := l.byKey[c.Key]; dup {
			c.Key = ""
		} else {
			l.byKey[c.Key] = c
		}
	}
	l.Channels = append(l.Channels, c)
}

// SampleInterval returns the median time between consecutive samples,
// ignoring gaps, or 0 when it cannot be determined.
func (l *Log) SampleInterval() float64 {
	var d []float64
	for i := 1; i < len(l.Time); i++ {
		if l.Gap != nil && l.Gap[i] {
			continue
		}
		if dt := l.Time[i] - l.Time[i-1]; dt > 0 {
			d = append(d, dt)
		}
	}
	if len(d) == 0 {
		return 0
	}
	sort.Float64s(d)
	return d[len(d)/2]
}

// Rate returns the time derivative of a channel (units per second) using
// central differences. Samples next to a gap, and samples whose neighbours are
// missing, are NaN: a rate is never computed across a discontinuity.
func (l *Log) Rate(key string) []float64 {
	v := l.Get(key)
	if v == nil {
		return nil
	}
	n := len(v)
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	gap := func(i int) bool { return l.Gap != nil && i >= 0 && i < n && l.Gap[i] }
	for i := 0; i < n; i++ {
		lo, hi := i-1, i+1
		if lo < 0 || gap(i) {
			lo = i
		}
		if hi >= n || gap(hi) {
			hi = i
		}
		if lo == hi {
			continue
		}
		dt := l.Time[hi] - l.Time[lo]
		if dt <= 0 || math.IsNaN(v[hi]) || math.IsNaN(v[lo]) {
			continue
		}
		out[i] = (v[hi] - v[lo]) / dt
	}
	return out
}

// EngineRows returns the log without the rows that hold no reading of any
// channel a sample is placed with (engine speed, load, mass airflow, MAF
// voltage, throttle), and for each row that is left the number of its row
// in l. A log into which a second log was merged by time has such rows: the
// readings of the second source, a wideband controller for example, sit on
// rows of their own between the rows of the ECU. To an analysis that goes
// from row to row they are holes in every engine channel: no rate of change
// can be worked out next to one, and nothing lasts longer than one row.
// Without them the log is what the ECU's logger wrote.
//
// A row that holds a reading of one of the channels named in keep is left
// in as well. An analysis names the channels there whose readings it must
// not lose sight of on any row: knock retard on a row without engine speed
// is still retard the ECU held.
//
// A log that has no such row is returned as it is, with a nil list. What a
// channel shows on a row that was taken out is not in the result: read such
// a channel from l by time (Shifted, ShiftedRange) and take the rows with
// Pick.
func (l *Log) EngineRows(keep ...string) (*Log, []int) {
	n := l.Len()
	var cols [][]float64
	for _, k := range []string{RPM, Load, MAF, MAFVolts, TPS} {
		if v := l.Get(k); v != nil {
			cols = append(cols, v)
		}
	}
	if len(cols) == 0 {
		return l, nil
	}
	for _, k := range keep {
		if v := l.Get(k); v != nil {
			cols = append(cols, v)
		}
	}
	rows := make([]int, 0, n)
	for i := 0; i < n; i++ {
		for _, v := range cols {
			if !math.IsNaN(v[i]) {
				rows = append(rows, i)
				break
			}
		}
	}
	if len(rows) == n || len(rows) == 0 {
		return l, nil
	}
	copyLog := *l
	out := &copyLog
	out.byKey, out.Channels, out.Restart, out.TimeAssumed = nil, nil, nil, nil
	if l.TimeAssumed != nil {
		out.TimeAssumed = make([]bool, len(rows))
	}
	if l.missingStamps != nil {
		out.missingStamps = make(missingClockStamps)
	}
	if l.sourceRepeats != nil {
		out.sourceRepeats = make([]bool, len(rows))
	}
	out.Time = make([]float64, len(rows))
	out.Gap = make([]bool, len(rows))
	if l.MissedScans != nil {
		out.MissedScans = make(map[int]bool)
	}
	if l.LinkLosses != nil {
		out.LinkLosses = make(map[int]bool)
	}
	out.PortChanges = nil
	if l.PortChanges != nil {
		out.PortChanges = make(map[int]PortChange)
	}
	if l.Restart != nil {
		out.Restart = make([]bool, len(rows))
	}
	for k, i := range rows {
		out.Time[k] = l.Time[i]
		if out.TimeAssumed != nil {
			out.TimeAssumed[k] = l.TimeAssumed[i]
		}
		if l.missingStamps.has(i) {
			out.missingStamps.mark(k)
		}
		if k == 0 {
			// The first row that is left is where the log starts.
			continue
		}
		if out.sourceRepeats != nil {
			out.sourceRepeats[k] = true
		}
		// A break anywhere since the row before is a break before this row.
		// Of the ports of the links lost there, the first lost on and the
		// last back on are those of the rows on either side.
		var ports PortChange
		for j := rows[k-1] + 1; j <= i; j++ {
			if out.sourceRepeats != nil && !l.sourceRepeats[j] {
				out.sourceRepeats[k] = false
			}
			if l.Gap != nil && l.Gap[j] {
				out.Gap[k] = true
			}
			if l.MissedScans[j] {
				out.MissedScans[k] = true
			}
			if l.LinkLosses[j] {
				out.LinkLosses[k] = true
				if c, ok := l.PortChanges[j]; ok {
					if ports.LostOn == "" {
						ports.LostOn = c.LostOn
					}
					ports.BackOn = c.BackOn
				}
			}
			if l.Restarts(j) {
				out.Restart[k] = true
			}
		}
		if ports.Changed() {
			out.PortChanges[k] = ports
		}
	}
	for _, c := range l.Channels {
		cc := *c
		cc.Data = Pick(c.Data, rows)
		if c.timeConflict != nil {
			cc.timeConflict = make([]bool, len(rows))
			for k, i := range rows {
				cc.timeConflict[k] = c.timeConflict[i]
			}
		}
		out.Add(&cc)
	}
	return out, rows
}

// Pick returns the values of v on the given rows. With a nil list, or
// without v, it returns v as it is.
func Pick(v []float64, rows []int) []float64 {
	if v == nil || rows == nil {
		return v
	}
	out := make([]float64, len(rows))
	for k, i := range rows {
		out[k] = v[i]
	}
	return out
}

// Bridge is the longest time, in seconds, between two readings of a channel
// across which Shifted reads a value, and the furthest a reading may lie
// from a moment and still be counted as taken near it by ShiftedRange. A
// wideband controller that is polled more slowly than the ECU, or a wideband
// log merged into an ECU log by time, leaves empty fields between its
// readings.
const Bridge = 0.5

// Shifted returns a channel as it would read if it had been recorded delay
// seconds earlier: out[i] is the value the channel shows at Time[i]+delay.
// It compensates for sensors that report late, such as a wideband mounted
// downstream of the turbine.
//
// The value is read off the straight line between the nearest reading at or
// before that time and the nearest at or after it. Empty fields between two
// readings are read across when the readings are no more than Bridge
// seconds apart. The result is NaN where the time falls outside the
// recording the row belongs to, where there is no reading on one side, and
// where the readings on the two sides are further apart than that. With a
// delay, it is NaN too where the time of the row, or of a row a reading is
// taken from or of a row with a reading that shares its time, is an
// assumption (TimeAssumed): when that reading was taken, against the row's
// moment, is not known. With none, a row keeps its own reading.
func (l *Log) Shifted(key string, delay float64) []float64 {
	val, _, _, _, _, _, _ := l.shifted(key, delay, false)
	return val
}

// ShiftedRange returns, for each row, the smallest and the largest of the
// readings the channel holds around Time[i]+delay: the nearest reading at or
// before that time and the nearest at or after it, within the recording the
// row belongs to. A reading counts when it lies in the row at or next before
// that time, in the row next after it, or no more than Bridge seconds from
// it. Rows that share their time in the file are one moment: where the
// reading of one of them counts, so do those of the others, whatever the
// order of the rows. With no delay, a row's own reading counts, with those
// of the rows that share its time. Both are NaN where no reading counts.
//
// Shifted reads a value off the line between two readings, which halves a
// reading that stands alone between two others. Whoever has to know whether
// the channel read beyond a limit near a moment asks here. A reading counts
// only for the rows whose range it is part of. One taken in the first delay
// seconds of the recording can be part of none, and so can one where the
// rows lie further apart delay seconds before it than around it, as where
// the logging rate rose (line 23bn of WORKLOG.md: rows 1/8 s apart, then
// 1/16 s apart, with a delay of 0.25 s, leave every other reading of the
// first 0.25 s of the faster part out of every range).
func (l *Log) ShiftedRange(key string, delay float64) (lo, hi []float64) {
	_, lo, hi, _, _, _, _ = l.shifted(key, delay, false)
	return lo, hi
}

// ValidLambda is the supported measurement range for correction sizing.
func ValidLambda(v float64) bool { return v >= 0.5 && v <= 1.6 }

// WidebandEvidence returns the delay-aligned value for sizing, the observed
// range for warnings, and the leaner endpoint for qualifying a reduction.
// Sizing and qualification need a direct reading or a bracket no wider than
// Bridge. A lone nearby sample may warn of a problem but cannot clear a cut.
// Nor can a reading moved from a row whose time is an assumption, or onto
// one (WidebandTimeAssumed).
func (l *Log) WidebandEvidence(delay float64) (value, lo, hi, qualified []float64) {
	value, lo, hi, qualified, _ = l.WidebandAligned(delay)
	return
}

// WidebandAligned gives what WidebandEvidence and WidebandTimeAssumed give,
// from one alignment of the readings. The fuelling check and the MAF
// analysis need both; asked for each on its own, they aligned the readings
// of every log twice (line 23be of WORKLOG.md).
func (l *Log) WidebandAligned(delay float64) (value, lo, hi, qualified []float64, timeAssumed []bool) {
	value, lo, hi, qualified, timeAssumed, _, _ = l.shifted(Lambda, delay, false)
	qualifyWideband(value, lo, hi, qualified)
	return
}

// qualifyWideband leaves a row's value and qualified reading empty where
// the readings around its moment are not all in the range a correction can
// be sized from (ValidLambda).
func qualifyWideband(value, lo, hi, qualified []float64) {
	for i, v := range qualified {
		if math.IsNaN(v) || !ValidLambda(lo[i]) || !ValidLambda(hi[i]) {
			qualified[i] = math.NaN()
			value[i] = math.NaN()
		}
	}
}

// WidebandAlignment is what WidebandAligned gives, from one alignment of
// the readings, with what the wideband evidence of each row rests on
// (RestsOn).
type WidebandAlignment struct {
	Value, Lo, Hi, Qualified []float64
	TimeAssumed              []bool
	// before and after hold, for each row, the first row of the group of
	// readings (rows that share their time, or shared it in the file before
	// a coarse clock was spread) that its evidence rests on: the reading at
	// its moment or the nearest one before it, and the nearest one after
	// it; -1 where none counts (shifted). time is the log's Time.
	before, after []int32
	time          []float64
}

// WidebandAlignment aligns the wideband readings once, as WidebandAligned
// does, and keeps for each row which readings its evidence rests on. The
// fuelling check and the MAF analysis need that to tell a reading a row is
// judged by from one that only lies next to it (line 23ce of WORKLOG.md).
func (l *Log) WidebandAlignment(delay float64) WidebandAlignment {
	var a WidebandAlignment
	a.Value, a.Lo, a.Hi, a.Qualified, a.TimeAssumed, a.before, a.after = l.shifted(Lambda, delay, true)
	a.time = l.Time
	qualifyWideband(a.Value, a.Lo, a.Hi, a.Qualified)
	return a
}

// RestsOn says whether the wideband evidence of row i (its Value, Lo, Hi,
// Qualified and TimeAssumed) rests on the readings of observation e, which
// WidebandObservations made from the same log and placed next to row i:
// whether they are the readings at the row's moment, moved by the delay, or
// the nearest before it or the nearest after it that count (ShiftedRange),
// with those of the rows that share their time. Readings that are none of
// these change nothing for the row's evidence (user guide, "Which logs
// work": "Only the readings a row is judged by count for this"). An instant
// is told by its time, that of the first row of its group (e.Time): a row's
// evidence rests only on readings between the same two breaks in the
// recording (Gap), and there the time never goes back, so that no two
// groups share one.
func (a WidebandAlignment) RestsOn(i int, e WidebandObservation) bool {
	if i < 0 || i >= len(a.before) {
		return false
	}
	at := func(r int32) bool { return r >= 0 && int(r) < len(a.time) && a.time[r] == e.Time }
	return at(a.before[i]) || at(a.after[i])
}

// alignments counts the alignments of a channel's readings (shifted).
var alignments atomic.Uint64

// Alignments says how many times the readings of a channel have been
// aligned since the program started, so that a test can tell how many
// alignments an analysis makes.
func Alignments() uint64 { return alignments.Load() }

// WidebandTimeAssumed says, for each row, whether the wideband evidence of
// WidebandEvidence rests on a time that is an assumption (TimeAssumed): the
// row's own reading on such a row, or a reading moved by the delay, or read
// across from a row next to it, where the row it is moved onto or a row it
// is taken from has such a time, or a row that shares the time of a row it
// is taken from (with no delay, of the row itself) has one. Then when the
// reading was taken, against the row's moment, is not known: it sizes
// nothing and qualifies nothing, and how long a lean reading lasted is not
// known either (Codex's issue 24). What it read still counts in the range,
// which warns. Only the readings the row's range is made of count (see
// ShiftedRange): a reading of such a row further away changes nothing for
// the row. Nil when no row's time is an assumption.
func (l *Log) WidebandTimeAssumed(delay float64) []bool {
	_, _, _, _, untimed, _, _ := l.shifted(Lambda, delay, false)
	return untimed
}

// Interleaved controller and ECU rows can share a timestamp. Empty
// peer fields are ordinary. Distinct observations at the same instant
// have no unique measured value for sizing or proving a safe margin.
func (l *Log) conflictingTimes(v []float64) []bool {
	var conflict []bool
	for start := 0; start < len(v); {
		end := start + 1
		for end < len(v) && (l.Gap == nil || !l.Gap[end]) && (l.Time[end] == l.Time[start] || (l.sourceRepeats != nil && l.sourceRepeats[end])) {
			end++
		}
		if end > start+1 {
			first := math.NaN()
			for _, x := range v[start:end] {
				if math.IsNaN(x) {
					continue
				}
				if math.IsNaN(first) {
					first = x
					continue
				}
				if x != first {
					if conflict == nil {
						conflict = make([]bool, len(v))
					}
					for j := start; j < end; j++ {
						conflict[j] = true
					}
					break
				}
			}
		}
		start = end
	}
	return conflict
}

// shifted aligns the readings of a channel to each row's moment moved by
// delay: what Shifted, ShiftedRange, WidebandAligned and WidebandTimeAssumed
// give. With rests, before and after give for each row the first row of the
// group of the readings its evidence rests on, as useA and useB below choose
// them: the reading at its moment or the nearest one before it, and the
// nearest one after it; -1 where none counts. A row index fits an int32:
// each row is a line of the file, and the program reads no log larger than
// 128 MB (server/logs.go).
func (l *Log) shifted(key string, delay float64, rests bool) (val, lo, hi, qualified []float64, untimed []bool, before, after []int32) {
	alignments.Add(1)
	v := l.Get(key)
	if v == nil {
		return nil, nil, nil, nil, nil, nil, nil
	}
	n := len(v)
	if rests {
		before, after = make([]int32, n), make([]int32, n)
		for i := range before {
			before[i], after[i] = -1, -1
		}
	}
	// assumed says whether the time of row k is an assumption.
	assumed := func(k int) bool { return k >= 0 && k < len(l.TimeAssumed) && l.TimeAssumed[k] }
	if slices.Contains(l.TimeAssumed, true) {
		untimed = make([]bool, n)
	}
	var conflict []bool
	if key == Lambda {
		conflict = l.Channel(key).timeConflict
		if conflict == nil {
			conflict = l.conflictingTimes(v)
		}
	}
	agrees := func(i int) bool { return conflict == nil || !conflict[i] }
	// Rows that share their time in the file, or here, are one moment:
	// every reading of such a group is as near to a moment as any other of
	// it, whatever the order of the rows (Codex's issue 27: with a lean
	// 1.20 and the commanded 0.80 at each of four shared times, the
	// fuelling check warned of lean running where the lean reading came
	// first in each pair, and not where it came second). A range that
	// takes in a reading of a group takes in all of them (gLo, gHi, kept on
	// the group's first row), and a reading of the group whose time is an
	// assumption flags the row (gLate). Rows are grouped as
	// conflictingTimes groups them, never across a gap.
	grp := make([]int, n) // the first row of the group of row i
	gLo, gHi := make([]float64, n), make([]float64, n)
	gLate := make([]bool, n)
	for i := 0; i < n; i++ {
		grp[i] = i
		if i > 0 && (l.Gap == nil || !l.Gap[i]) && (l.Time[i] == l.Time[grp[i-1]] || l.sourceRepeats != nil && l.sourceRepeats[i]) {
			grp[i] = grp[i-1]
		}
		g := grp[i]
		if g == i {
			gLo[g], gHi[g] = math.NaN(), math.NaN()
		}
		if x := v[i]; !math.IsNaN(x) {
			if math.IsNaN(gLo[g]) {
				gLo[g], gHi[g] = x, x
			} else {
				gLo[g], gHi[g] = math.Min(gLo[g], x), math.Max(gHi[g], x)
			}
			if assumed(i) {
				gLate[g] = true
			}
		}
	}
	qualified = make([]float64, n)
	val, lo, hi = make([]float64, n), make([]float64, n), make([]float64, n)
	// Segment boundaries: a shifted lookup never crosses a gap.
	segEnd := make([]int, n) // last index of the segment containing i
	segStart := make([]int, n)
	start := 0
	for i := 0; i < n; i++ {
		if i > 0 && l.Gap != nil && l.Gap[i] {
			for j := start; j < i; j++ {
				segEnd[j] = i - 1
			}
			start = i
		}
		segStart[i] = start
	}
	for j := start; j < n; j++ {
		segEnd[j] = n - 1
	}
	// The nearest row with a reading at or before each row, and at or after
	// it, within the row's own segment; -1 where there is none.
	prev, next := make([]int, n), make([]int, n)
	for i := 0; i < n; i++ {
		switch {
		case !math.IsNaN(v[i]):
			prev[i] = i
		case i > segStart[i]:
			prev[i] = prev[i-1]
		default:
			prev[i] = -1
		}
	}
	for i := n - 1; i >= 0; i-- {
		switch {
		case !math.IsNaN(v[i]):
			next[i] = i
		case i < segEnd[i]:
			next[i] = next[i+1]
		default:
			next[i] = -1
		}
	}
	nan := math.NaN()
	j := 0
	for i := 0; i < n; i++ {
		val[i], lo[i], hi[i], qualified[i] = nan, nan, nan, nan
		if delay == 0 && !math.IsNaN(v[i]) {
			// The row's own reading, whatever the clock says, with those
			// of the rows that share its time.
			g := grp[i]
			val[i], lo[i], hi[i] = v[i], gLo[g], gHi[g]
			if rests {
				before[i] = int32(g)
			}
			if agrees(i) {
				qualified[i] = v[i]
			}
			if untimed != nil {
				untimed[i] = gLate[g]
			}
			continue
		}
		t := l.Time[i] + delay
		first, last := segStart[i], segEnd[i]
		// a is the row of the nearest reading at or before t, b the one at
		// or after it. nearA and nearB say whether that row is the one at
		// or next before t, or the one next after it: one step of the log's
		// clock, however long that step is.
		a, b := -1, -1
		nearA, nearB := false, false
		switch {
		case t < l.Time[first]:
			b = next[first]
		case t > l.Time[last]:
			a = prev[last]
		default:
			// j is the last row of the segment whose time is not after t.
			if j < first {
				j = first
			}
			if j > last {
				j = last
			}
			for j > first && l.Time[j] > t {
				j--
			}
			for j < last && l.Time[j+1] <= t {
				j++
			}
			a = prev[j]
			nearA = a == j
			if l.Time[j] >= t {
				b = next[j]
				nearB = b == j
			} else if j < last {
				b = next[j+1]
				nearB = b == j+1
			}
		}
		// The readings the row's evidence rests on: a reading at exactly
		// that time, or else the nearest one before it (useA) and the
		// nearest one after it (useB), each where it lies in the row at or
		// next before that time, in the row next after it, or no more than
		// Bridge seconds from it. The range is made of these, and a value
		// read off the line between two readings is read between these
		// two.
		exact := a >= 0 && l.Time[a] >= t
		useA := a >= 0 && (exact || nearA || t-l.Time[a] <= Bridge)
		useB := !exact && b >= 0 && (nearB || l.Time[b]-t <= Bridge)
		if rests {
			if useA {
				before[i] = int32(grp[a])
			}
			if useB {
				after[i] = int32(grp[b])
			}
		}
		// A reading moved onto a row whose time is an assumption, or taken
		// from one, is not known to belong to this row's moment: it sizes
		// and qualifies nothing. What it read still counts in the range. A
		// reading the row's evidence does not rest on changes nothing for
		// the row (Codex's report of 19:25 UTC on line 23au: an untimed
		// reading 24.9 s after a lean one cut the lean one's measured time
		// from 1.0 s to 0.5 s).
		late := untimed != nil && (assumed(i) || useA && gLate[grp[a]] || useB && gLate[grp[b]])
		if late {
			untimed[i] = true
		}
		if exact {
			// A reading at exactly that time.
			lo[i], hi[i] = gLo[grp[a]], gHi[grp[a]]
			if !late {
				val[i] = v[a]
				if agrees(a) {
					qualified[i] = v[a]
				}
			}
			continue
		}
		if useA {
			lo[i], hi[i] = gLo[grp[a]], gHi[grp[a]]
		}
		if useB {
			if math.IsNaN(lo[i]) {
				lo[i], hi[i] = gLo[grp[b]], gHi[grp[b]]
			} else {
				lo[i], hi[i] = math.Min(lo[i], gLo[grp[b]]), math.Max(hi[i], gHi[grp[b]])
			}
		}
		if a >= 0 && b >= 0 && agrees(a) && agrees(b) && l.Time[b]-l.Time[a] <= Bridge && lo[i] > 0 && !late {
			qualified[i] = hi[i]
		}
		switch {
		case a < 0 || b < 0 || late:
		case l.Time[b] <= l.Time[a]:
			val[i] = v[a]
		case l.Time[b]-l.Time[a] > Bridge && b != a+1:
			// Empty fields over more than Bridge seconds: nothing is known
			// about the time in between. Two neighbouring rows are always
			// read across: that is one step of the log's clock.
		default:
			f := (t - l.Time[a]) / (l.Time[b] - l.Time[a])
			val[i] = v[a] + f*(v[b]-v[a])
		}
	}
	return val, lo, hi, qualified, untimed, before, after
}

// derive fills in channels that can be computed from the ones present. Each
// derived channel records what it was computed from.
func (l *Log) derive() {
	n := l.Len()
	mk := func(key, note string, f func(i int) float64) {
		info, _ := InfoFor(key)
		c := &Channel{Name: info.Name, Key: key, Units: info.Units, Note: note, Derived: true, Data: make([]float64, n)}
		for i := 0; i < n; i++ {
			c.Data[i] = f(i)
		}
		l.Add(c)
	}
	baro := l.Get(Baro)
	baroAt := func(i int) float64 {
		if baro == nil {
			return StandardBaro
		}
		if baro[i] > 50 && baro[i] < 110 {
			return baro[i]
		}
		return math.NaN()
	}
	baroNote := "logged atmospheric pressure; rows without a valid reading are blank"
	if baro == nil {
		baroNote = "standard atmosphere (101.3 kPa); no atmospheric pressure channel in the log"
	}
	// A sea-level-relative reading has a fixed zero. Local atmosphere is
	// needed only for local gauge pressure; a recorded MAP always wins.
	if fixed := l.Get(SeaLevelBoost); fixed != nil && !l.Has(MAP) {
		mk(MAP, "recorded sea-level-relative manifold pressure plus its fixed 101.325 kPa reference", func(i int) float64 { return fixed[i] + StandardBaro })
	}
	if m := l.Get(MAP); m != nil && !l.Has(Boost) {
		mk(Boost, "manifold absolute pressure minus "+baroNote, func(i int) float64 { return m[i] - baroAt(i) })
	} else if b := l.Get(Boost); b != nil && !l.Has(MAP) {
		mk(MAP, "relative pressure plus "+baroNote, func(i int) float64 { return b[i] + baroAt(i) })
	}
	rpm := l.Get(RPM)
	if maf := l.Get(MAF); maf != nil && rpm != nil && !l.Has(Load) {
		mk(Load, "mass airflow × 60 ÷ engine speed", func(i int) float64 {
			if !(rpm[i] > 0) {
				return math.NaN()
			}
			return maf[i] * 60 / rpm[i]
		})
	} else if load := l.Get(Load); load != nil && rpm != nil && !l.Has(MAF) {
		mk(MAF, "engine load × engine speed ÷ 60", func(i int) float64 { return load[i] * rpm[i] / 60 })
	}
	if pw := l.Get(InjPW); pw != nil && rpm != nil && !l.Has(InjDuty) {
		mk(InjDuty, "pulse width × engine speed ÷ 1200 (one injection per cycle)", func(i int) float64 { return pw[i] * rpm[i] / 1200 })
	}
}
