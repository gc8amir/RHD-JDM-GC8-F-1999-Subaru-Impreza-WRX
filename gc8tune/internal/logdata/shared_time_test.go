package logdata

import (
	"fmt"
	"math"
	"slices"
	"testing"
)

// sharedTime builds an 8 Hz log with a wideband reading on every row,
// lambda 0.80, but for two rows written with the same time, 2.0 s (rows 16
// and 17), which read first and second. With spread, the second of them
// lies halfway to the next row, as the importer lays out rows that share a
// time, and is marked as sharing the time of the row before
// (sourceRepeats); without, both carry 2.0 s. The step and the delays the
// tests use are sums of powers of two, so that a row's moment, moved by the
// delay, falls exactly on a row where the tests say it does.
func sharedTime(first, second float64, spread bool) *Log {
	const n = 32
	l := &Log{Name: "shared", Time: make([]float64, n), Gap: make([]bool, n)}
	d := make([]float64, n)
	for i := range d {
		d[i] = 0.80
		switch {
		case i < 17:
			l.Time[i] = float64(i) * 0.125
		case i == 17:
			l.Time[i] = 2.0
		default:
			l.Time[i] = float64(i-1) * 0.125
		}
	}
	d[16], d[17] = first, second
	if spread {
		l.Time[17] = 2.0625
		l.sourceRepeats = make([]bool, n)
		l.sourceRepeats[17] = true
	}
	l.Add(&Channel{Name: "Lambda", Key: Lambda, Data: d})
	return l
}

// sameAll says whether two lists hold the same numbers, NaN where the
// other holds NaN.
func sameAll(a, b []float64) bool { return slices.EqualFunc(a, b, same) }

// Codex's issue 27: two readings written with the same time, a lean 1.20
// and the commanded 0.80, are one moment. Where one of them counts for a
// row, both do, whatever the order of the two rows: the range of every row
// is the same in both orders, and the rows whose range takes in the pair
// read from 0.80 to 1.20. Different readings at one time size nothing and
// qualify nothing (WidebandEvidence). Before, a row took in only the
// reading of the pair that lay nearest to its moment in the file, so the
// lean reading counted for a row in one order and for none in the other.
// The control, 0.80 in both readings, sizes as any other reading does.
//
// touched lists, for each delay, the rows whose range takes in the pair:
// with no delay, the two rows themselves; with one, the rows whose moment,
// moved by the delay, lies on the pair or next to it.
func TestReadingsThatShareATimeCountTogetherWhateverTheirOrder(t *testing.T) {
	for _, c := range []struct {
		spread  bool
		touched map[float64][]int
	}{
		{false, map[float64][]int{0: {16, 17}, 0.0625: {15, 16, 17}, 0.125: {15}, 0.1875: {14, 15}, 0.25: {14}}},
		{true, map[float64][]int{0: {16, 17}, 0.0625: {15, 16}, 0.125: {15}, 0.1875: {14, 15}, 0.25: {14}}},
	} {
		for _, delay := range []float64{0, 0.0625, 0.125, 0.1875, 0.25} {
			name := fmt.Sprintf("spread %v, delay %g s", c.spread, delay)
			leanFirst, leanSecond := sharedTime(1.20, 0.80, c.spread), sharedTime(0.80, 1.20, c.spread)
			lo1, hi1 := leanFirst.ShiftedRange(Lambda, delay)
			lo2, hi2 := leanSecond.ShiftedRange(Lambda, delay)
			if !sameAll(lo1, lo2) || !sameAll(hi1, hi2) {
				t.Errorf("%s: the range depends on the order of the two rows:\nlean first  %v\n            %v\nlean second %v\n            %v", name, lo1, hi1, lo2, hi2)
			}
			var touched []int
			for i := range hi1 {
				if hi1[i] == 1.20 {
					touched = append(touched, i)
				}
			}
			if want := c.touched[delay]; !slices.Equal(touched, want) {
				t.Errorf("%s: rows %v read the lean reading of the pair; want %v", name, touched, want)
			}
			control := sharedTime(0.80, 0.80, c.spread)
			cv, clo, chi, cq := control.WidebandEvidence(delay)
			for _, l := range []*Log{leanFirst, leanSecond} {
				v, lo, hi, q := l.WidebandEvidence(delay)
				for i := range v {
					if slices.Contains(touched, i) {
						if lo[i] != 0.80 || hi[i] != 1.20 || !math.IsNaN(v[i]) || !math.IsNaN(q[i]) {
							t.Errorf("%s: row %d reads %v to %v, value %v, qualified %v; want 0.8 to 1.2, nothing for sizing", name, i, lo[i], hi[i], v[i], q[i])
						}
						if cv[i] != 0.80 || clo[i] != 0.80 || chi[i] != 0.80 || cq[i] != 0.80 {
							t.Errorf("%s, 0.80 in both readings: row %d reads %v to %v, value %v, qualified %v; want 0.8 throughout", name, i, clo[i], chi[i], cv[i], cq[i])
						}
						continue
					}
					if !sameAll([]float64{v[i], lo[i], hi[i], q[i]}, []float64{cv[i], clo[i], chi[i], cq[i]}) {
						t.Errorf("%s: row %d, which does not read the pair, has %v %v %v %v; with 0.80 in both readings of the pair %v %v %v %v", name, i, v[i], lo[i], hi[i], q[i], cv[i], clo[i], chi[i], cq[i])
					}
				}
			}
		}
	}
}

// Where the two rows of the pair hold the only readings of the log, every
// row whose range takes in a reading takes in both, also where its range
// is made of the reading after its moment alone, whatever the order of the
// two rows.
func TestReadingsThatShareATimeCountTogetherWhereNothingElseIsRead(t *testing.T) {
	for _, spread := range []bool{false, true} {
		for _, delay := range []float64{0, 0.0625, 0.125, 0.25} {
			var lows, highs [2][]float64
			for k, first := range []float64{1.20, 0.80} {
				l := sharedTime(first, 2.0-first, spread)
				d := l.Get(Lambda)
				for i := range d {
					if i != 16 && i != 17 {
						d[i] = math.NaN()
					}
				}
				lo, hi := l.ShiftedRange(Lambda, delay)
				lows[k], highs[k] = lo, hi
				var read []int
				for i := range lo {
					if math.IsNaN(lo[i]) && math.IsNaN(hi[i]) {
						continue
					}
					read = append(read, i)
					if lo[i] != 0.80 || hi[i] != 1.20 {
						t.Errorf("spread %v, delay %g s, %v first: row %d reads %v to %v; want 0.8 to 1.2", spread, delay, first, i, lo[i], hi[i])
					}
				}
				if len(read) == 0 || !slices.Contains(read, 15) {
					t.Errorf("spread %v, delay %g s, %v first: rows %v read the pair; want row 15 among them", spread, delay, first, read)
				}
			}
			if !sameAll(lows[0], lows[1]) || !sameAll(highs[0], highs[1]) {
				t.Errorf("spread %v, delay %g s: the range depends on the order of the two rows", spread, delay)
			}
		}
	}
}

// Rows of two recordings are never one moment, even where the second
// recording starts at the time the first one ended: a reading of one
// recording counts for no row of the other, and two readings of the same
// time on either side of the break are no conflict. Here the first
// recording ends on lambda 1.20 at 2.0 s (row 16) and the second starts
// on 0.80 at 2.0 s (row 17).
func TestRowsThatShareATimeAcrossABreakAreNotOneMoment(t *testing.T) {
	for _, spread := range []bool{false, true} {
		l := sharedTime(1.20, 0.80, spread)
		l.Gap[17] = true
		for _, delay := range []float64{0, 0.0625, 0.125, 0.25} {
			v, lo, hi, q := l.WidebandEvidence(delay)
			for i := range v {
				if i >= 17 && hi[i] > 0.80 {
					t.Errorf("spread %v, delay %g s: row %d of the second recording reads up to %v from the first", spread, delay, i, hi[i])
				}
			}
			if delay == 0 && (q[16] != 1.20 || q[17] != 0.80 || v[16] != 1.20 || v[17] != 0.80) {
				t.Errorf("spread %v: the last reading of the first recording and the first of the second qualify as %v and %v (value %v, %v); want each its own", spread, q[16], q[17], v[16], v[17])
			}
			if delay == 0.125 && (q[15] != 1.20 || lo[15] != 1.20) {
				t.Errorf("spread %v, delay 0.125 s: row 15, moved onto the last reading of its recording, reads %v to %v, qualified %v; want 1.2", spread, lo[15], hi[15], q[15])
			}
		}
	}
}

// A reading of a row whose time is an assumption counts in the range of
// the rows that read the moment it shares with another row, whichever of
// the two comes first, and flags them (WidebandTimeAssumed): when it was
// read, against that moment, is not known. With no delay that is both
// rows of the pair; the row on an assumed time is flagged at any delay.
func TestAReadingOnAnAssumedTimeFlagsTheRowsOfTheMomentItShares(t *testing.T) {
	for _, c := range []struct {
		name    string
		first   float64
		assumed int
	}{
		{"the row on an assumed time first", 1.20, 16},
		{"the row on an assumed time second", 0.80, 17},
	} {
		for _, delay := range []float64{0, 0.125, 0.25} {
			l := sharedTime(c.first, 2.0-c.first, false)
			l.TimeAssumed = make([]bool, l.Len())
			l.TimeAssumed[c.assumed] = true
			flags := l.WidebandTimeAssumed(delay)
			var flagged []int
			for i, f := range flags {
				if f {
					flagged = append(flagged, i)
				}
			}
			want := map[float64][]int{0: {16, 17}, 0.125: {15}, 0.25: {14}}[delay]
			if delay != 0 {
				want = append(want, c.assumed)
			}
			if !slices.Equal(flagged, want) {
				t.Errorf("%s, delay %g s: rows %v flagged; want %v", c.name, delay, flagged, want)
			}
		}
	}
}
