package logdata

import (
	"math"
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
