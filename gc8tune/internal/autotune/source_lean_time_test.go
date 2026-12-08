package autotune

import (
	"math"
	"testing"

	"gc8tune/internal/logdata"
)

func TestControllerRunTimeAtSourceResolution(t *testing.T) {
	for _, tc := range []struct {
		name     string
		times    []float64
		state    []sourceLeanState
		segment  []int
		assumed  int
		conflict int
		want     []float64
		long     bool
	}{
		{"isolated", []float64{0, .25, .5}, []sourceLeanState{sourceClear, sourceLean, sourceClear}, nil, -1, -1, []float64{0, 0, 0}, false},
		{"regular", []float64{0, .25, .5}, []sourceLeanState{sourceLean, sourceLean, sourceClear}, nil, -1, -1, []float64{.25, .25, 0}, true},
		{"shorter final bin", []float64{0, .25, .3}, []sourceLeanState{sourceLean, sourceLean, sourceClear}, nil, -1, -1, []float64{.25, .05, 0}, false},
		{"gap", []float64{0, .25}, []sourceLeanState{sourceLean, sourceLean}, []int{0, 1}, -1, -1, []float64{0, 0}, false},
		{"run immediately before a break", []float64{1, 1.5, 1.55}, []sourceLeanState{sourceLean, sourceLean, sourceClear}, []int{0, 0, 1}, -1, -1, []float64{.5, .05, 0}, true},
		{"assumed suffix after measured run", []float64{0, .1, .2}, []sourceLeanState{sourceLean, sourceLean, sourceLean}, []int{0, 0, 1}, 2, -1, []float64{.1, .1, 0}, false},
		{"long interval", []float64{0, .75}, []sourceLeanState{sourceLean, sourceLean}, nil, -1, -1, []float64{0, 0}, false},
		{"assumed neighbor", []float64{0, .25}, []sourceLeanState{sourceLean, sourceLean}, nil, 1, -1, []float64{0, 0}, false},
		{"conflicting neighbor", []float64{0, .25}, []sourceLeanState{sourceLean, sourceLean}, nil, -1, 1, []float64{0, 0}, false},
		{"missing mixture between hits", []float64{0, .25, .5}, []sourceLeanState{sourceLean, sourceSilent, sourceLean}, nil, -1, -1, []float64{0, 0, 0}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := make([]logdata.WidebandObservation, len(tc.times))
			for i, stamp := range tc.times {
				events[i].Time = stamp
				events[i].Assumed = i == tc.assumed
				events[i].Conflict = i == tc.conflict
				if tc.segment != nil {
					events[i].Segment = tc.segment[i]
				}
			}
			got := sourceLeanTimes(events, tc.state)
			for i, actual := range got {
				wantLong := tc.long && tc.state[i] == sourceLean
				if math.Abs(actual.Seconds-tc.want[i]) > 1e-9 || actual.Sustained != wantLong {
					t.Errorf("source %d = %+v, want seconds %.6f sustained %t", i, actual, tc.want[i], wantLong)
				}
			}
		})
	}
}
