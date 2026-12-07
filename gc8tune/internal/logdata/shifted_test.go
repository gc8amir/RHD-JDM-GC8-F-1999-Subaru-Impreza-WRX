package logdata

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// sparse builds a log sampled every step seconds whose channel holds a
// reading only where at returns a number.
func sparse(n int, step float64, at func(i int) float64) *Log {
	l := &Log{Name: "sparse", Time: make([]float64, n), Gap: make([]bool, n)}
	d := make([]float64, n)
	for i := range d {
		l.Time[i] = float64(i) * step
		d[i] = at(i)
	}
	l.Add(&Channel{Name: "Lambda", Key: Lambda, Data: d})
	return l
}

// A channel that is read less often than the log is written leaves empty
// fields between its readings. Up to Bridge seconds they are read across;
// further apart, nothing is made up for the time in between.
func TestShiftedReadsAcrossEmptyFields(t *testing.T) {
	nan := math.NaN()
	// A reading every third row of a 10 Hz log: 0.3 s apart.
	l := sparse(31, 0.1, func(i int) float64 {
		if i%3 != 0 {
			return nan
		}
		return 0.80 + 0.01*float64(i/3)
	})
	got := l.Shifted(Lambda, 0.15)
	for i := 0; i < 28; i++ {
		// Time[i]+0.15 lies between the readings at rows 3k and 3k+3.
		tm := float64(i)*0.1 + 0.15
		want := 0.80 + 0.01*tm/0.3
		if !near(got[i], want, 1e-9) {
			t.Fatalf("row %d: got %v, want %v (read off the line between the readings on both sides)", i, got[i], want)
		}
	}
	for i := 29; i < 31; i++ {
		if !math.IsNaN(got[i]) {
			t.Errorf("row %d: got %v past the last reading, want no value", i, got[i])
		}
	}
	// With no delay a row keeps its own reading, and a row without one is
	// read off the line.
	zero := l.Shifted(Lambda, 0)
	if zero[3] != 0.81 || !near(zero[4], 0.81+0.01/3, 1e-9) {
		t.Errorf("no delay: row 3 = %v, row 4 = %v", zero[3], zero[4])
	}

	// A reading once a second in a 10 Hz log: 1 s apart, further than
	// Bridge. Nothing is read off a line that long.
	l = sparse(41, 0.1, func(i int) float64 {
		if i%10 != 0 {
			return nan
		}
		return 0.80
	})
	got = l.Shifted(Lambda, 0.15)
	for i, v := range got {
		if !math.IsNaN(v) {
			t.Fatalf("row %d: got %v between readings %v s apart, want no value", i, v, 1.0)
		}
	}
	// A log written once a second holds a reading in every row. Two
	// neighbouring rows are one step of its clock and are read across.
	l = sparse(5, 1, func(i int) float64 { return 0.80 + 0.1*float64(i) })
	got = l.Shifted(Lambda, 0.25)
	if !near(got[0], 0.825, 1e-9) || !near(got[3], 1.125, 1e-9) || !math.IsNaN(got[4]) {
		t.Errorf("slow log: %v", got)
	}
}

// Every reading of a recording is seen by at least one row of ShiftedRange,
// at full size: a reading that stands alone between two others is not
// halved, and a reading with empty fields around it is not lost.
func TestShiftedRangeSeesEveryReading(t *testing.T) {
	nan := math.NaN()
	type layout struct {
		name  string
		n     int
		step  float64
		every int // a reading in every so many rows
		delay float64
	}
	for _, c := range []layout{
		{"every row, 10 Hz", 60, 0.1, 1, 0.15},
		{"every row, 10 Hz, delay a whole number of rows", 60, 0.1, 1, 0.1},
		{"every row, no delay", 60, 0.1, 1, 0},
		{"every third row", 60, 0.1, 3, 0.15},
		{"once a second in a 10 Hz log", 100, 0.1, 10, 0.15},
		{"once in three seconds in a 10 Hz log", 200, 0.1, 30, 0.15},
		{"a log written once a second", 30, 1, 1, 0.15},
		{"a log written every two seconds, long delay", 30, 2, 1, 0.75},
		{"long delay in a fast log", 120, 0.1, 1, 1.2},
	} {
		for spike := 0; spike < c.n; spike += c.every {
			if float64(spike)*c.step < c.delay+c.step {
				continue // taken before the recording can place it
			}
			l := sparse(c.n, c.step, func(i int) float64 {
				switch {
				case i%c.every != 0:
					return nan
				case i == spike:
					return 1.04
				}
				return 0.78
			})
			lo, hi := l.ShiftedRange(Lambda, c.delay)
			seen := 0
			for i := range hi {
				if hi[i] == 1.04 {
					seen++
				}
				if !math.IsNaN(hi[i]) && (hi[i] != 0.78 && hi[i] != 1.04 || lo[i] != 0.78 && lo[i] != 1.04 || lo[i] > hi[i]) {
					t.Fatalf("%s: row %d holds %v..%v, which is no reading of the channel", c.name, i, lo[i], hi[i])
				}
			}
			if seen == 0 {
				t.Fatalf("%s: the reading of 1.04 in row %d (%.1f s) is seen by no row", c.name, spike, float64(spike)*c.step)
			}
			// A reading is not spread over more of the recording than the
			// reach on either side of it, or one step of the clock.
			reach := 2*Bridge + 2*c.step
			if got := float64(seen) * c.step; got > reach+1e-9 {
				t.Fatalf("%s: the reading in row %d is seen by %d rows (%.1f s), more than %.1f s", c.name, spike, seen, got, reach)
			}
		}
	}
}

// The range does not reach across a pause in the recording, and a row with
// no reading within reach has none.
func TestShiftedRangeStaysInItsRecording(t *testing.T) {
	nan := math.NaN()
	l := sparse(40, 0.1, func(i int) float64 {
		switch i {
		case 5:
			return 1.04
		case 30:
			return 0.78
		}
		return nan
	})
	l.Gap[10] = true // rows 10.. belong to another recording
	for i := 10; i < 40; i++ {
		l.Time[i] += 100
	}
	lo, hi := l.ShiftedRange(Lambda, 0.15)
	for i := 0; i < 40; i++ {
		tm := l.Time[i] + 0.15
		var want float64
		switch {
		case i < 10 && math.Abs(tm-0.5) <= Bridge+1e-9:
			want = 1.04
		case i >= 10 && math.Abs(tm-103.0) <= Bridge+1e-9:
			want = 0.78
		default:
			want = nan
		}
		if math.IsNaN(want) != math.IsNaN(hi[i]) || !math.IsNaN(want) && (hi[i] != want || lo[i] != want) {
			t.Errorf("row %d (%.2f s): range %v..%v, want %v", i, l.Time[i], lo[i], hi[i], want)
		}
	}
}

// A log into which a wideband log was merged by time: the rows of the ECU
// alternate with rows that hold the wideband reading and nothing else, and
// the file was stopped and started again half way. Without the rows that
// hold no engine channel the log is what the ECU's logger wrote; the
// wideband is read from the whole log by time and picked for those rows.
func TestEngineRows(t *testing.T) {
	const n = 40
	l := &Log{Name: "merged", TimeEstimated: true, Warnings: []string{"a note"}}
	l.Time = make([]float64, 2*n)
	l.Gap = make([]bool, 2*n)
	l.Restart = make([]bool, 2*n)
	rpm, maf, lam, other := make([]float64, 2*n), make([]float64, 2*n), make([]float64, 2*n), make([]float64, 2*n)
	for i := 0; i < n; i++ {
		at := float64(i) * 0.1
		if i >= n/2 {
			at += 100 // the second recording
		}
		l.Time[2*i], l.Time[2*i+1] = at, at+0.04
		rpm[2*i], rpm[2*i+1] = 3000+float64(i), math.NaN()
		maf[2*i], maf[2*i+1] = 2+float64(i)*0.01, math.NaN()
		lam[2*i], lam[2*i+1] = math.NaN(), 0.8+float64(i)*0.001
		other[2*i], other[2*i+1] = math.NaN(), 7
	}
	// The break falls between the two sources' rows: it is flagged on the
	// first row after it, which is an ECU row here.
	l.Gap[n], l.Restart[n] = true, true
	// One ECU row lost its engine speed but kept its MAF voltage: still an
	// engine row. One lost both: no engine row.
	rpm[10] = math.NaN()
	rpm[20], maf[20] = math.NaN(), math.NaN()
	l.Add(&Channel{Name: "Engine Speed", Key: RPM, Data: rpm})
	l.Add(&Channel{Name: "MAF Voltage", Key: MAFVolts, Data: maf})
	l.Add(&Channel{Name: "Lambda", Key: Lambda, Data: lam})
	l.Add(&Channel{Name: "EGT", Data: other})

	e, rows := l.EngineRows()
	if e == l || len(rows) != n-1 || e.Len() != n-1 {
		t.Fatalf("%d rows left of %d, list of %d", e.Len(), 2*n, len(rows))
	}
	if !e.TimeEstimated || len(e.Warnings) != 1 || e.Name != "merged" || len(e.Channels) != 4 {
		t.Errorf("what belongs to the log was not carried over: %+v", e)
	}
	for k, i := range rows {
		if i%2 != 0 || i == 20 {
			t.Fatalf("row %d of the log is among the engine rows", i)
		}
		if e.Time[k] != l.Time[i] || !same(e.Get(RPM)[k], rpm[i]) || !same(e.Get(MAFVolts)[k], maf[i]) || !math.IsNaN(e.Get(Lambda)[k]) {
			t.Fatalf("engine row %d is not row %d of the log", k, i)
		}
		wantBreak := i == n
		if e.Gap[k] != wantBreak || e.Restarts(k) != wantBreak {
			t.Errorf("engine row %d (row %d of the log): break %v, restart %v, want %v", k, i, e.Gap[k], e.Restarts(k), wantBreak)
		}
	}
	// The wideband, read from the whole log at the time of each engine row
	// and picked: every engine row away from the break has a value, read
	// between the two wideband rows around it.
	w := Pick(l.Shifted(Lambda, 0), rows)
	for k, i := range rows {
		if i == 0 || i == n {
			continue // no reading before the first row of a recording
		}
		if math.IsNaN(w[k]) || math.Abs(w[k]-(0.8+float64(i/2)*0.001)) > 0.001 {
			t.Errorf("engine row %d (row %d of the log): wideband %v", k, i, w[k])
		}
	}

	// A break that is flagged on a row that is set aside counts for the
	// next engine row.
	l.Gap[n], l.Restart[n] = false, false
	l.Gap[n-1], l.Restart[n-1] = true, true
	e, rows = l.EngineRows()
	for k, i := range rows {
		if want := i == n; e.Gap[k] != want || e.Restarts(k) != want {
			t.Errorf("break on a row that was set aside: engine row %d (row %d of the log): break %v, restart %v", k, i, e.Gap[k], e.Restarts(k))
		}
	}

	// A log that has no such row comes back as it is, as does one without
	// any engine channel and one whose engine channels are empty.
	plain := &Log{Time: []float64{0, 0.1}, Gap: make([]bool, 2)}
	plain.Add(&Channel{Name: "Engine Speed", Key: RPM, Data: []float64{800, 810}})
	plain.Add(&Channel{Name: "Lambda", Key: Lambda, Data: []float64{math.NaN(), 1}})
	if e, rows := plain.EngineRows(); e != plain || rows != nil {
		t.Error("a log with an engine reading on every row was copied")
	}
	bare := &Log{Time: []float64{0, 0.1}, Gap: make([]bool, 2)}
	bare.Add(&Channel{Name: "Lambda", Key: Lambda, Data: []float64{math.NaN(), 1}})
	if e, rows := bare.EngineRows(); e != bare || rows != nil {
		t.Error("a log without engine channels was copied")
	}
	empty := &Log{Time: []float64{0, 0.1}, Gap: make([]bool, 2)}
	empty.Add(&Channel{Name: "Engine Speed", Key: RPM, Data: []float64{math.NaN(), math.NaN()}})
	if e, rows := empty.EngineRows(); e != empty || rows != nil {
		t.Error("a log whose engine channels are empty was copied")
	}
	if v := []float64{1, 2, 3}; len(Pick(v, nil)) != 3 || Pick(nil, []int{0}) != nil || Pick(v, []int{2, 0})[0] != 3 {
		t.Error("Pick")
	}
}

func same(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }

// A row that holds a reading of a channel the caller names is left in: an
// analysis names the channels whose readings it must not lose sight of. Only
// the channels that are named keep a row, and a log without any engine
// column is still returned whole.
func TestEngineRowsKeepsARowThatHoldsANamedReading(t *testing.T) {
	const n = 12
	nan := math.NaN()
	l := &Log{Name: "drive"}
	l.Time = make([]float64, n)
	l.Gap = make([]bool, n)
	rpm, knock, fine, lam := make([]float64, n), make([]float64, n), make([]float64, n), make([]float64, n)
	for i := 0; i < n; i++ {
		l.Time[i] = float64(i) * 0.1
		rpm[i], knock[i], fine[i], lam[i] = 3000, 0, nan, nan
	}
	// Rows 3 to 6 hold no engine speed. Row 3 holds a knock retard reading,
	// row 4 a fine learning reading, row 5 a wideband reading, row 6 nothing.
	for i := 3; i <= 6; i++ {
		rpm[i], knock[i] = nan, nan
	}
	knock[3], fine[4], lam[5] = -2.1, -1.4, 0.8
	l.Add(&Channel{Name: "Engine Speed", Key: RPM, Data: rpm})
	l.Add(&Channel{Name: "Knock Correction", Key: Knock, Data: knock})
	l.Add(&Channel{Name: "Fine Learning Knock Correction", Key: FineKnock, Data: fine})
	l.Add(&Channel{Name: "Lambda", Key: Lambda, Data: lam})

	list := func(rows []int) string { return fmt.Sprint(rows) }
	for _, tc := range []struct {
		what string
		keep []string
		want string // the rows that are left
	}{
		{"no channel named", nil, "[0 1 2 7 8 9 10 11]"},
		{"the knock retard named", []string{Knock}, "[0 1 2 3 7 8 9 10 11]"},
		{"the fine learning named", []string{FineKnock}, "[0 1 2 4 7 8 9 10 11]"},
		{"both named", []string{Knock, FineKnock}, "[0 1 2 3 4 7 8 9 10 11]"},
		{"a channel named that the log does not hold", []string{IAM}, "[0 1 2 7 8 9 10 11]"},
	} {
		e, rows := l.EngineRows(tc.keep...)
		if list(rows) != tc.want || e.Len() != len(rows) {
			t.Errorf("%s: rows %v are left (%d in the log that is returned), wanted %s", tc.what, rows, e.Len(), tc.want)
			continue
		}
		for k, i := range rows {
			if !same(e.Get(Knock)[k], knock[i]) || !same(e.Get(FineKnock)[k], fine[i]) || e.Time[k] != l.Time[i] {
				t.Errorf("%s: row %d of the result is not row %d of the log", tc.what, k, i)
			}
		}
	}
	// With the wideband named as well, only the row that holds nothing at
	// all is taken out.
	if e, rows := l.EngineRows(Knock, FineKnock, Lambda); e.Len() != n-1 || len(rows) != n-1 {
		t.Errorf("with the wideband named as well, %d rows are left; wanted all but the empty one", e.Len())
	}
	// No engine column at all: nothing says which rows are the ECU's, and
	// the log is returned whole whatever is named.
	bare := &Log{Name: "bare", Time: l.Time, Gap: l.Gap}
	bare.Add(&Channel{Name: "Knock Correction", Key: Knock, Data: knock})
	if e, rows := bare.EngineRows(Knock); e != bare || rows != nil {
		t.Errorf("a log without an engine column was not returned as it is: %d rows left of %d", e.Len(), n)
	}
}

func TestWidebandEvidenceNeedsADatedBracket(t *testing.T) {
	l := &Log{Time: []float64{0, .2, .4, 2, 2.1}, Gap: []bool{false, false, false, false, true}}
	l.Add(&Channel{Key: Lambda, Data: []float64{.8, .85, .9, .7, .72}})
	value, _, _, safe := l.WidebandEvidence(.1)
	if math.Abs(value[0]-.825) > 1e-8 || safe[0] != .85 {
		t.Fatalf("close bracket: %v, worst %v", value[0], safe[0])
	}
	for _, i := range []int{2, 3, 4} {
		if !math.IsNaN(value[i]) || !math.IsNaN(safe[i]) {
			t.Errorf("row %d, sparsity, pause or endpoint produced value %v, validation %v", i, value[i], safe[i])
		}
	}
	value, _, _, safe = l.WidebandEvidence(0)
	if value[4] != .72 || safe[4] != .72 {
		t.Fatal("direct reading after pause rejected")
	}
}

func TestInvalidRichEndpointCannotQualifyAnOtherwisePlausiblePair(t *testing.T) {
	l := &Log{Time: []float64{0, 0.1}, Gap: []bool{false, false}}
	l.Add(&Channel{Key: Lambda, Data: []float64{.2, .75}})
	v, lo, hi, qualified := l.WidebandEvidence(.05)
	if !math.IsNaN(v[0]) || !math.IsNaN(qualified[0]) || lo[0] != .2 || hi[0] != .75 {
		t.Fatalf("invalid %.2f/%.2f bracket used as %v, qualifies %v", lo[0], hi[0], v[0], qualified[0])
	}
}

func TestConflictingCoTimedWidebandCannotClearTheCell(t *testing.T) {
	l := &Log{Time: []float64{0, .1, .1, .2}, Gap: []bool{false, false, false, false}}
	l.Add(&Channel{Key: Lambda, Data: []float64{.75, .75, .85, .75}})
	v, _, _, q := l.WidebandEvidence(0)
	for _, i := range []int{1, 2} {
		if !math.IsNaN(q[i]) || !math.IsNaN(v[i]) {
			t.Fatalf("conflicting readings accepted at row %d", i)
		}
	}
	_, _, _, q = l.WidebandEvidence(.05)
	if !math.IsNaN(q[0]) || !math.IsNaN(q[2]) {
		t.Fatal("brackets touching conflicting evidence still accepted")
	}
	l.Get(Lambda)[2] = math.NaN()
	_, _, _, q = l.WidebandEvidence(0)
	if q[1] != .75 || q[2] != .75 {
		t.Fatalf("a co-timed ECU row with no sensor reading must not invalidate the controller reading: %v", q)
	}
}

// A reading on a row whose time is an assumption counts only for the rows
// whose range it is part of (ShiftedRange); for any other row it changes
// nothing (Codex's report of 19:25 UTC on line 23au: an untimed reading
// 24.9 s after a lean one cut the lean one's measured time from 1.0 s to
// 0.5 s). Here a 10 Hz log has readings on 50 rows at one end and one more,
// on a row whose time is an assumption, at the other end, with no reading
// between. Each row has what it has in the same log without that reading
// and is flagged as it is there, unless the reading is part of its range:
// then the range is the one the log gives with every time read, the row is
// flagged, and the reading sizes nothing there (with no delay, the row of
// that reading keeps it, flagged). Those rows lie within Bridge seconds,
// or one row, of it.
func TestAReadingOnAnAssumedTimeChangesNothingForRowsItIsNotPartOf(t *testing.T) {
	nan := math.NaN()
	same := func(a, b float64) bool { return a == b || math.IsNaN(a) && math.IsNaN(b) }
	for _, c := range []struct {
		name   string
		readOn func(i int) bool
		far    int
	}{
		{"a reading 25 s after the others", func(i int) bool { return i < 50 || i == 299 }, 299},
		{"a reading 25 s before the others", func(i int) bool { return i == 0 || i >= 250 }, 0},
	} {
		read := func(i int) float64 {
			if !c.readOn(i) {
				return nan
			}
			return 0.80 + 0.001*float64(i%50)
		}
		without := func(i int) float64 {
			if i == c.far {
				return nan
			}
			return read(i)
		}
		for _, delay := range []float64{0, 0.35} {
			l, ref, timed := sparse(300, 0.1, read), sparse(300, 0.1, without), sparse(300, 0.1, read)
			l.TimeAssumed, ref.TimeAssumed = make([]bool, 300), make([]bool, 300)
			l.TimeAssumed[c.far], ref.TimeAssumed[c.far] = true, true
			val, lo, hi, q := l.WidebandEvidence(delay)
			rVal, rLo, rHi, rQ := ref.WidebandEvidence(delay)
			_, tLo, tHi, _ := timed.WidebandEvidence(delay)
			flags, rFlags := l.WidebandTimeAssumed(delay), ref.WidebandTimeAssumed(delay)
			reached := 0
			for i := 0; i < 300; i++ {
				part := !same(tLo[i], rLo[i]) || !same(tHi[i], rHi[i])
				if !part {
					if flags[i] != rFlags[i] || !same(val[i], rVal[i]) || !same(lo[i], rLo[i]) || !same(hi[i], rHi[i]) || !same(q[i], rQ[i]) {
						t.Errorf("%s, delay %v, row %d: flagged %v, value %v, range %v..%v, qualified %v; want flagged %v, %v, %v..%v, %v as without the reading", c.name, delay, i, flags[i], val[i], lo[i], hi[i], q[i], rFlags[i], rVal[i], rLo[i], rHi[i], rQ[i])
					}
					continue
				}
				reached++
				own := nan
				if delay == 0 && i == c.far {
					own = read(i)
				}
				if !flags[i] || !same(lo[i], tLo[i]) || !same(hi[i], tHi[i]) || !same(val[i], own) || !same(q[i], own) {
					t.Errorf("%s, delay %v, row %d: flagged %v, value %v, range %v..%v, qualified %v; want flagged, value %v, the range %v..%v, qualified %v", c.name, delay, i, flags[i], val[i], lo[i], hi[i], q[i], own, tLo[i], tHi[i], own)
				}
				if d := math.Abs(l.Time[i] + delay - l.Time[c.far]); d > Bridge+0.1+1e-9 {
					t.Errorf("%s, delay %v, row %d: the reading is part of its range %.2f s from its moment", c.name, delay, i, d)
				}
			}
			if reached == 0 {
				t.Errorf("%s, delay %v: the reading is part of no row's range", c.name, delay)
			}
		}
	}
}

// In a log written once a second, the reading in the row at or next before
// a row's moment and the one in the row next after it are both part of its
// range, though more than Bridge seconds from it: each is one step of the
// log's clock away (ShiftedRange). Here the readings alternate between 0.80
// and 0.90, and the wideband's delay is 0.7 s.
func TestARangeHoldsTheReadingsOfTheRowsNextToTheMomentInASlowLog(t *testing.T) {
	l := sparse(10, 1, func(i int) float64 {
		if i%2 == 0 {
			return 0.80
		}
		return 0.90
	})
	lo, hi := l.ShiftedRange(Lambda, 0.7)
	for i := 0; i < 9; i++ {
		if lo[i] != 0.80 || hi[i] != 0.90 {
			t.Errorf("row %d: range %v..%v, want 0.80..0.90", i, lo[i], hi[i])
		}
	}
}

// A row with a reading at exactly its moment is judged by that reading
// alone, also where it is another row's: the next reading, on a row whose
// time is an assumption, does not flag it. Here two rows share a time, as
// where ECU rows and wideband rows were merged by time, and only the first
// has a reading.
func TestAReadingAtTheMomentIsNotFlaggedByTheNextOnAnAssumedTime(t *testing.T) {
	nan := math.NaN()
	l := &Log{Name: "merged", Time: []float64{0, 0.1, 0.1, 0.2, 0.3}, Gap: make([]bool, 5)}
	l.Add(&Channel{Name: "Lambda", Key: Lambda, Data: []float64{0.80, 0.81, nan, 0.82, 0.83}})
	l.TimeAssumed = []bool{false, false, false, true, false}
	flags := l.WidebandTimeAssumed(0)
	val, lo, hi, q := l.WidebandEvidence(0)
	if flags[2] || val[2] != 0.81 || lo[2] != 0.81 || hi[2] != 0.81 || q[2] != 0.81 {
		t.Errorf("row 2: flagged %v, value %v, range %v..%v, qualified %v; want not flagged, 0.81 throughout", flags[2], val[2], lo[2], hi[2], q[2])
	}
	if !flags[3] {
		t.Errorf("row 3, whose time is an assumption, is not flagged")
	}
}

// A reading on a row whose time is an assumption is part of a row's range,
// and flags the row, up to Bridge seconds from the row's moment, and 2^-20 s
// further away it is neither, before the moment as after it (Codex's review
// of 20:37 UTC on line 23bd: at 0.500001 s such a reading had left the range
// but still flagged the row). The log has 32 rows 1/16 s apart, so every
// time and every difference here is exact in binary; the wideband's delay
// is 0.25 s, so row 12's moment is 1.0 s, the time of row 16, which has no
// reading. A measured 0.82 lies one row from that moment on the other side.
// The reading of 0.95 is the only one that high: a range reaching 0.95
// holds it, and every row but its own is flagged exactly where that is so.
func TestAnAssumedReadingCountsUpToHalfASecondFromTheMomentAndNoFurther(t *testing.T) {
	const eps = 1.0 / (1 << 20)
	const row, delay = 12, 0.25
	nan := math.NaN()
	for _, after := range []bool{true, false} {
		for _, c := range []struct {
			name   string
			offset float64
			counts bool
		}{
			{"2^-20 s nearer than Bridge", Bridge - eps, true},
			{"Bridge away", Bridge, true},
			{"2^-20 s beyond Bridge", Bridge + eps, false},
		} {
			name := "before the moment, " + c.name
			measured, far, farTime := 17, 8, 1.0-c.offset
			if after {
				name = "after the moment, " + c.name
				measured, far, farTime = 15, 24, 1.0+c.offset
			}
			l := sparse(32, 1.0/16, func(i int) float64 {
				switch i {
				case measured:
					return 0.82
				case far:
					return 0.95
				}
				return nan
			})
			l.Time[far] = farTime
			l.TimeAssumed = make([]bool, 32)
			l.TimeAssumed[far] = true
			if l.Time[row]+delay != 1.0 || math.Abs(l.Time[far]-1.0) != c.offset || !slices.IsSorted(l.Time) {
				t.Fatalf("%s: the log is not the one described", name)
			}
			val, lo, hi, q := l.WidebandEvidence(delay)
			flags := l.WidebandTimeAssumed(delay)
			wantHi := 0.82
			if c.counts {
				wantHi = 0.95
			}
			if lo[row] != 0.82 || hi[row] != wantHi || flags[row] != c.counts || !math.IsNaN(val[row]) || !math.IsNaN(q[row]) {
				t.Errorf("%s: row %d: range %v..%v, flagged %v, value %v, qualified %v; want 0.82..%v, flagged %v, no value, nothing qualified", name, row, lo[row], hi[row], flags[row], val[row], q[row], wantHi, c.counts)
			}
			for i := 0; i < 32; i++ {
				if part := hi[i] == 0.95; i != far && flags[i] != part {
					t.Errorf("%s: row %d: flagged %v, range %v..%v: flagged exactly where the reading on the row whose time is an assumption is part of the range", name, i, flags[i], lo[i], hi[i])
				}
			}
			if !flags[far] {
				t.Errorf("%s: row %d, whose time is an assumption, is not flagged", name, far)
			}
		}
	}
}

// A reading moved by the wideband's delay from a row whose time is an
// assumption, or onto one, is not known to belong to the moment of the row
// it is moved onto (Codex's issue 24): it sizes and qualifies nothing, and
// WidebandTimeAssumed flags the row. What it read still counts in the
// range, which warns: the range is the one the log gives with every time
// read. With no delay a row keeps its own reading, flagged where its own
// time is an assumption. The delays are chosen so that no moment falls on a
// row's time but where it does exactly (0.25 s rows, 0.5 s delay).
func TestAReadingMovedFromOrOntoAnAssumedTimeSizesNothing(t *testing.T) {
	read := func(i int) float64 { return 0.80 + 0.001*float64(i) }
	for _, c := range []struct {
		name         string
		step, delay  float64
		assumed      func(i int) bool
		late, timely []int
	}{
		{"the last ten rows of a 10 Hz log", 0.1, 0.35, func(i int) bool { return i >= 20 }, rowsFrom(16, 29), rowsFrom(0, 15)},
		{"three rows in the middle of a 10 Hz log", 0.1, 0.35, func(i int) bool { return i >= 10 && i <= 12 }, rowsFrom(6, 12), append(rowsFrom(0, 5), rowsFrom(13, 25)...)},
		{"the last ten rows, readings at the very moment", 0.25, 0.5, func(i int) bool { return i >= 20 }, rowsFrom(18, 29), rowsFrom(0, 17)},
	} {
		l, ref := sparse(30, c.step, read), sparse(30, c.step, read)
		l.TimeAssumed = make([]bool, 30)
		for i := range l.TimeAssumed {
			l.TimeAssumed[i] = c.assumed(i)
		}
		val, lo, hi, q := l.WidebandEvidence(c.delay)
		rVal, rLo, rHi, rQ := ref.WidebandEvidence(c.delay)
		flags := l.WidebandTimeAssumed(c.delay)
		sv, rSv := l.Shifted(Lambda, c.delay), ref.Shifted(Lambda, c.delay)
		if len(flags) != 30 {
			t.Fatalf("%s: %d flags for 30 rows", c.name, len(flags))
		}
		for i := 0; i < 30; i++ {
			if lo[i] != rLo[i] && !(math.IsNaN(lo[i]) && math.IsNaN(rLo[i])) || hi[i] != rHi[i] && !(math.IsNaN(hi[i]) && math.IsNaN(rHi[i])) {
				t.Errorf("%s, row %d: range %v..%v, want %v..%v as with every time read", c.name, i, lo[i], hi[i], rLo[i], rHi[i])
			}
		}
		for _, i := range c.late {
			if !flags[i] || !math.IsNaN(val[i]) || !math.IsNaN(q[i]) || math.IsNaN(lo[i]) || !math.IsNaN(sv[i]) {
				t.Errorf("%s, row %d: flagged %v, value %v (Shifted %v), qualified %v, range %v..%v; want flagged, no value, not qualified, a range", c.name, i, flags[i], val[i], sv[i], q[i], lo[i], hi[i])
			}
		}
		for _, i := range c.timely {
			if flags[i] || val[i] != rVal[i] || q[i] != rQ[i] || math.IsNaN(val[i]) || math.IsNaN(q[i]) || sv[i] != rSv[i] {
				t.Errorf("%s, row %d: flagged %v, value %v (Shifted %v), qualified %v; want not flagged, %v (%v), %v", c.name, i, flags[i], val[i], sv[i], q[i], rVal[i], rSv[i], rQ[i])
			}
		}
		val, _, _, q = l.WidebandEvidence(0)
		flags = l.WidebandTimeAssumed(0)
		for i := 0; i < 30; i++ {
			if flags[i] != c.assumed(i) || val[i] != read(i) || q[i] != read(i) {
				t.Errorf("%s, no delay, row %d: flagged %v, value %v, qualified %v; want flagged %v, its own reading %v", c.name, i, flags[i], val[i], q[i], c.assumed(i), read(i))
			}
		}
	}
	if f := sparse(30, 0.1, read).WidebandTimeAssumed(0.35); f != nil {
		t.Errorf("no row's time an assumption: flags %v, want none", f)
	}
}
