package logdata

import (
	"math"
	"reflect"
	"testing"
)

// A controller reading in a stretch of the log without any ECU sample
// (between two pauses here, or before the first one) is judged against no
// ECU sample, and kept: it lies between the last ECU sample before its
// stretch and the first one after it, or next to the only one of the two
// there is. Each such reading has a segment of its own. The safety and
// limits document: a reading in a part of the log without a poll is judged
// against no poll, and a lean one holds the polls nearest it.
func TestWidebandObservationsInAStretchWithoutAnECUSample(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{0, .1, .2, .3, .4, .5, .6}}
	l.Add(&Channel{Key: RPM, Data: []float64{nan, 1000, nan, nan, 2000, nan, nan}})
	l.Add(&Channel{Key: Lambda, Data: []float64{.9, nan, .95, 1.05, nan, 1.1, nan}})
	// Pauses before rows 1, 2 and 4: rows 0 and 2..3 have no ECU sample
	// in their stretch; row 5 comes after the last one of its stretch.
	l.Gap = []bool{false, true, true, false, true, false, false}
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 0, FirstRow: 0, LastRow: 0, Segment: -1, Time: 0, Lo: .9, Hi: .9, Outside: true},
		{Row: 0, FirstRow: 0, LastRow: 1, Segment: -3, Time: .2, Lo: .95, Hi: .95, Outside: true},
		{Row: 0, FirstRow: 0, LastRow: 1, Segment: -4, Time: .3, Lo: 1.05, Hi: 1.05, Outside: true},
		{Row: 1, FirstRow: 1, LastRow: 1, Segment: -6, Time: .5, Lo: 1.1, Hi: 1.1, Outside: true},
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("readings without an ECU sample in their stretch:\ngot  %+v\nwant %+v", got, want)
	}
	// A restart of the clock separates stretches as a pause does.
	l.Gap, l.Restart = nil, []bool{false, true, true, false, true, false, false}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("a restart did not separate the stretches as a pause does:\ngot  %+v\nwant %+v", got, want)
	}
	// With no ECU sample at all there is nothing a reading could hold.
	if got := l.WidebandObservations(0, []int{}); len(got) != 0 {
		t.Fatalf("readings were kept without any ECU sample: %+v", got)
	}
}

// A reading whose time is an assumption, in a stretch without an ECU
// sample, keeps that: what it says is counted, not timed.
func TestWidebandObservationsWithoutAnECUSampleKeepAnAssumedTime(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{0, .1, .2}}
	l.Add(&Channel{Key: RPM, Data: []float64{1000, nan, 2000}})
	l.Add(&Channel{Key: Lambda, Data: []float64{nan, 1.2, nan}})
	l.Gap = []bool{false, true, true}
	l.TimeAssumed = []bool{false, true, false}
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 0, FirstRow: 0, LastRow: 1, Segment: -2, Time: .1, Lo: 1.2, Hi: 1.2, Assumed: true, Outside: true},
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("a reading with an assumed time between two pauses:\ngot  %+v\nwant %+v", got, want)
	}
}

// A reading judged against no ECU sample keeps what it says of itself, as
// any other reading does (line 23bx): readings at one controller instant
// that disagree conflict, and the time of a reading next to an ECU sample
// whose time is an assumption, or on a log whose clock is not verified, is
// an assumption too. Here rows 1 and 2 are one controller instant in a
// stretch without an ECU sample, between two pauses.
func TestWidebandObservationsJudgedAgainstNoECUSampleKeepWhatTheySay(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{0, .1, .1, .2}}
	l.Add(&Channel{Key: RPM, Data: []float64{1000, nan, nan, 2000}})
	l.Add(&Channel{Key: Lambda, Data: []float64{nan, .95, 1.05, nan}})
	l.Gap = []bool{false, true, false, true}
	_, rows := l.EngineRows()
	want := []WidebandObservation{{Row: 0, FirstRow: 0, LastRow: 1, Segment: -2, Time: .1, Lo: .95, Hi: 1.05, Conflict: true, Outside: true}}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("readings that disagree at one instant:\ngot  %+v\nwant %+v", got, want)
	}
	want[0].Assumed = true
	// The first ECU sample after the stretch has an assumed time.
	l.TimeAssumed = []bool{false, false, false, true}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("next to an ECU sample with an assumed time:\ngot  %+v\nwant %+v", got, want)
	}
	l.TimeAssumed, l.unverifiedClock = nil, true
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("on a log whose clock is not verified:\ngot  %+v\nwant %+v", got, want)
	}
}

// The ECU samples nearest a reading judged against no ECU sample (line
// 23bx). A reading more than Bridge from both samples around it is quoted
// with the nearer one: here 0.8 s from the second and 1.2 s from the first.
// A reading in a stretch without an ECU sample lies after the last ECU
// sample of the stretch before it, also where that sample comes after the
// last reading of its stretch: here the third sample, at 2.1 s.
func TestWidebandObservationsJudgedAgainstNoECUSampleNameTheNearestSamples(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{0, 1.2, 2, 2.1, 2.3, 2.4}}
	l.Add(&Channel{Key: RPM, Data: []float64{1000, nan, 2000, 3000, nan, 4000}})
	l.Add(&Channel{Key: Lambda, Data: []float64{nan, .9, .95, nan, 1.1, nan}})
	// Pauses before rows 4 and 5.
	l.Gap = []bool{false, false, false, false, true, true}
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 1, FirstRow: 0, LastRow: 1, Segment: -2, Time: 1.2, Lo: .9, Hi: .9, Outside: true},
		{Row: 1, FirstRow: 1, LastRow: 1, Segment: 2, Time: 2, Lo: .95, Hi: .95},
		{Row: 2, FirstRow: 2, LastRow: 3, Segment: -5, Time: 2.3, Lo: 1.1, Hi: 1.1, Outside: true},
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("the ECU samples nearest readings judged against none:\ngot  %+v\nwant %+v", got, want)
	}
}

// The ECU samples nearest a reading judged against no ECU sample lie on
// either side of it, also across a pause or a restart of the clock (line
// 23bx): the last one before it and the first one after it. Readings taken
// while the link to the ECU was down lie before the mark of the lost link,
// which the recorder writes on the first row after the break, and a pull
// can begin or end while the link is down. Here a pause before row 3
// separates two stretches with one ECU sample each (rows 1 and 4). The
// reading at row 0 comes before the first sample of the log, which is the
// only one nearest it; the one at row 5 comes after the last one of the
// log, the same. The readings at rows 2 and 3 lie between the two samples,
// on either side of the pause, and both samples are nearest them.
func TestWidebandObservationsJudgedAgainstNoECUSampleLookAcrossAPause(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{0, .1, .2, .3, .4, .5}}
	l.Add(&Channel{Key: RPM, Data: []float64{nan, 1000, nan, nan, 2000, nan}})
	l.Add(&Channel{Key: Lambda, Data: []float64{.9, nan, .95, 1.05, nan, 1.1}})
	l.Gap = []bool{false, false, false, true, false, false}
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 0, FirstRow: 0, LastRow: 0, Segment: -1, Time: 0, Lo: .9, Hi: .9, Outside: true},
		{Row: 0, FirstRow: 0, LastRow: 1, Segment: -3, Time: .2, Lo: .95, Hi: .95, Outside: true},
		{Row: 1, FirstRow: 0, LastRow: 1, Segment: -4, Time: .3, Lo: 1.05, Hi: 1.05, Outside: true},
		{Row: 1, FirstRow: 1, LastRow: 1, Segment: -6, Time: .5, Lo: 1.1, Hi: 1.1, Outside: true},
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("readings next to a pause:\ngot  %+v\nwant %+v", got, want)
	}
	l.Gap, l.Restart = nil, []bool{false, false, false, true, false, false}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("readings next to a restart of the clock:\ngot  %+v\nwant %+v", got, want)
	}
	// The time of the sample after the pause is an assumption: so is the
	// time of each reading it is nearest.
	l.TimeAssumed = []bool{false, false, false, false, true, false}
	for i := 1; i < len(want); i++ {
		want[i].Assumed = true
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("readings next to a sample with an assumed time:\ngot  %+v\nwant %+v", got, want)
	}
}
