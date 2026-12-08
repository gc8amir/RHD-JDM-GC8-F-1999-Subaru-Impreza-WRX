package logdata

import (
	"math"
	"testing"
)

// Which readings the wideband evidence of a row rests on
// (WidebandAlignment.RestsOn): the reading at the row's moment, moved by the
// delay, or else the nearest one before that moment and the nearest one
// after it that count (ShiftedRange), each with the readings of the rows
// that share its time. User guide, "Which logs work": "Only the readings a
// row is judged by count for this". The fuelling check and the MAF analysis
// set a row's evidence aside for a reading only where it rests on that
// reading (line 23ce of WORKLOG.md).

// restsLog is a log with rows at times: an ECU row where rpm is not NaN, and
// the controller's reading where lambda is not NaN.
func restsLog(times, rpm, lambda []float64) *Log {
	l := &Log{Time: times}
	l.Add(&Channel{Key: RPM, Data: rpm})
	l.Add(&Channel{Key: Lambda, Data: lambda})
	return l
}

// restsOn says, for each of the rows, whether its evidence rests on the
// observation of the instant at, made with the same delay.
func restsOn(t *testing.T, l *Log, delay, at float64, rows ...int) []bool {
	t.Helper()
	_, engine := l.EngineRows()
	a := l.WidebandAlignment(delay)
	for _, e := range l.WidebandObservations(delay, engine) {
		if e.Time == at {
			out := make([]bool, len(rows))
			for k, i := range rows {
				out[k] = a.RestsOn(i, e)
			}
			return out
		}
	}
	t.Fatalf("no observation at %v s", at)
	return nil
}

func TestARowsEvidenceRestsOnTheReadingsItIsJudgedBy(t *testing.T) {
	nan := math.NaN()
	for _, tc := range []struct {
		name               string
		times, rpm, lambda []float64
		repeats            []bool // rows that had the time of the row before in the file (sourceRepeats)
		delay              float64
		at                 []float64 // the instants asked about
		want               [][]bool  // for each instant, for rows first and last
	}{
		{
			name:  "two polls with a reading of their own at their moment, and one between them",
			times: []float64{0, .125, .25}, rpm: []float64{3000, nan, 3000}, lambda: []float64{.80, .95, .80},
			at:   []float64{0, .125, .25},
			want: [][]bool{{true, false}, {false, false}, {false, true}},
		},
		{
			name:  "two polls without a reading of their own: the nearest before and after each count",
			times: []float64{0, .0625, .125, .1875, .25}, rpm: []float64{3000, nan, nan, nan, 3000}, lambda: []float64{nan, .90, .95, .85, nan},
			at:   []float64{.0625, .125, .1875},
			want: [][]bool{{true, false}, {false, false}, {false, true}},
		},
		{
			name:  "a delay moves each poll's moment onto the reading after it",
			times: []float64{0, .125, .25, .375}, rpm: []float64{3000, nan, 3000, nan}, lambda: []float64{.80, .90, .80, .85},
			delay: .125,
			at:    []float64{0, .125, .25, .375},
			want:  [][]bool{{false, false}, {true, false}, {false, false}, {false, true}},
		},
		{
			name:  "two readings that share a time between polls with readings of their own",
			times: []float64{0, .125, .125, .25}, rpm: []float64{3000, nan, nan, 3000}, lambda: []float64{.80, .95, .97, .80},
			at:   []float64{.125},
			want: [][]bool{{false, false}},
		},
		{
			name:  "two readings that share a time between polls without readings of their own",
			times: []float64{0, .125, .125, .25}, rpm: []float64{3000, nan, nan, 3000}, lambda: []float64{nan, .95, .97, nan},
			at:   []float64{.125},
			want: [][]bool{{true, true}},
		},
		{
			name:  "two readings with one time in the file that a coarse clock spread apart are one instant",
			times: []float64{0, .125, .15625, .25}, rpm: []float64{3000, nan, nan, 3000}, lambda: []float64{nan, .95, .95, nan},
			repeats: []bool{false, false, true, false},
			at:      []float64{.125},
			want:    [][]bool{{true, true}},
		},
		{
			name:  "a poll with the time in the file of the reading before it rests on that instant",
			times: []float64{0, .0625, .125}, rpm: []float64{3000, nan, 3000}, lambda: []float64{.80, .95, .95},
			repeats: []bool{false, false, true},
			at:      []float64{0, .0625},
			want:    [][]bool{{true, false}, {false, true}},
		},
		{
			name:  "a poll whose reading is on the next line, with its time in the file, rests on that instant",
			times: []float64{0, .0625, .75, .8125}, rpm: []float64{3000, nan, 3000, nan}, lambda: []float64{.80, .95, nan, .95},
			repeats: []bool{false, false, false, true},
			at:      []float64{0, .0625, .75},
			want:    [][]bool{{true, false}, {false, false}, {false, true}},
		},
	} {
		l := restsLog(tc.times, tc.rpm, tc.lambda)
		l.sourceRepeats = tc.repeats
		last := len(tc.times) - 1
		if tc.rpm[last] != tc.rpm[last] {
			last--
		}
		for k, at := range tc.at {
			if got := restsOn(t, l, tc.delay, at, 0, last); got[0] != tc.want[k][0] || got[1] != tc.want[k][1] {
				t.Errorf("%s: the reading at %v s rests the evidence of the first poll %v and of the last %v, want %v and %v",
					tc.name, at, got[0], got[1], tc.want[k][0], tc.want[k][1])
			}
		}
	}
}

// The alignment that tells what each row's evidence rests on is the one
// alignment of the readings an analysis makes (line 23be of WORKLOG.md).
func TestAWidebandAlignmentAlignsTheReadingsOnce(t *testing.T) {
	nan := math.NaN()
	l := restsLog([]float64{0, .125, .25}, []float64{3000, nan, 3000}, []float64{.80, .95, .80})
	before := Alignments()
	a := l.WidebandAlignment(0)
	if got := Alignments() - before; got != 1 {
		t.Errorf("WidebandAlignment aligned the readings %d times, want 1", got)
	}
	value, lo, hi, qualified, assumed := l.WidebandAligned(0)
	for i := range value {
		if !same(a.Value[i], value[i]) || !same(a.Lo[i], lo[i]) || !same(a.Hi[i], hi[i]) || !same(a.Qualified[i], qualified[i]) {
			t.Errorf("row %d: WidebandAlignment gives %v %v %v %v, WidebandAligned %v %v %v %v", i, a.Value[i], a.Lo[i], a.Hi[i], a.Qualified[i], value[i], lo[i], hi[i], qualified[i])
		}
	}
	if len(a.TimeAssumed) != len(assumed) {
		t.Errorf("WidebandAlignment gives %d time flags, WidebandAligned %d", len(a.TimeAssumed), len(assumed))
	}
}
