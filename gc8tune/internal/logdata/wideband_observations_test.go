package logdata

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestWidebandObservationsAssociateControllerInstantsOnce(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{0, .125, .25, .3125, .34375, .375, .4375, .50}}
	l.sourceRepeats = []bool{false, false, false, false, true, false, false, false}
	l.TimeAssumed = []bool{false, false, false, false, true, false, false, false}
	l.Add(&Channel{Key: RPM, Data: []float64{1000, nan, 2000, nan, nan, nan, nan, 3000}})
	l.Add(&Channel{Key: Lambda, Data: []float64{nan, 0, .8, 1.2, 0, .85, .8, .82}})
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 0, Time: .125, Lo: 0, Hi: 0},
		{Row: 0, LastRow: 1, Time: .25, Lo: .8, Hi: .8}, // shifted to .125, tied between rows at 0 and .25
		{Row: 1, LastRow: 1, Time: .3125, Lo: 0, Hi: 1.2, Assumed: true, Conflict: true},
		{Row: 1, FirstRow: 1, LastRow: 1, Time: .375, Lo: .85, Hi: .85},
		{Row: 1, FirstRow: 1, LastRow: 2, Time: .4375, Lo: .8, Hi: .8},
		{Row: 1, FirstRow: 1, LastRow: 2, Time: .5, Lo: .82, Hi: .82},
	}
	if got := l.WidebandObservations(.125, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("source to ECU assignment:\ngot  %+v\nwant %+v", got, want)
	}
	values := l.Get(Lambda)
	values[3], values[4] = values[4], values[3]
	if got := l.WidebandObservations(.125, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("order of simultaneous readings changed their evidence: %+v", got)
	}
}

func TestWidebandObservationsKeepClockAndEngineLimits(t *testing.T) {
	nan := math.NaN()
	const step = .0002
	l := &Log{Time: []float64{0, .5, .5 + step, 1.5, 1.75, 2, 2.125, 2.25, 2.5}}
	l.Add(&Channel{Key: RPM, Data: []float64{1000, nan, nan, 1300, nan, 2000, nan, 2500, nan}})
	l.Add(&Channel{Key: Lambda, Data: []float64{.8, 1, 1.1, 1.2, 1.3, 1.4, 1.5, 1.55, 1.6}})
	l.Gap = []bool{false, false, false, false, false, true, false, false, false}
	l.TimeAssumed = []bool{false, false, false, true, false, false, false, false, false}
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 0, Time: 0, Lo: .8, Hi: .8},
		{Row: 0, LastRow: 1, Time: .5, Lo: 1, Hi: 1, Assumed: true}, // exactly Bridge from row 0
		// The source at .5002 is too far from both samples: it is judged
		// against neither, lies between them, and has a segment of its
		// own, so that a previous observation is not joined to the next
		// one across it.
		{Row: 0, LastRow: 1, Segment: -3, Time: .5002, Lo: 1.1, Hi: 1.1, Assumed: true, Outside: true},
		{Row: 1, FirstRow: 1, LastRow: 1, Segment: 3, Time: 1.5, Lo: 1.2, Hi: 1.2, Assumed: true},
		// 1.75 comes after the segment's last engine reading: the first
		// one after the pause is the other one nearest it (line 23bx).
		// 2.5 (below) comes after the last one of the log, which is the
		// only one nearest it.
		{Row: 1, FirstRow: 1, LastRow: 2, Segment: -5, Time: 1.75, Lo: 1.3, Hi: 1.3, Assumed: true, Outside: true},
		{Row: 2, FirstRow: 2, LastRow: 2, Segment: 5, Time: 2, Lo: 1.4, Hi: 1.4},
		{Row: 2, FirstRow: 2, LastRow: 3, Segment: 5, Time: 2.125, Lo: 1.5, Hi: 1.5},
		{Row: 3, FirstRow: 3, LastRow: 3, Segment: 5, Time: 2.25, Lo: 1.55, Hi: 1.55},
		{Row: 3, FirstRow: 3, LastRow: 3, Segment: -9, Time: 2.5, Lo: 1.6, Hi: 1.6, Outside: true},
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("boundaries or assumed times changed:\ngot  %+v\nwant %+v", got, want)
	}
	for _, e := range l.WidebandObservations(.125, rows) {
		if (e.Time == 0 || e.Time == 2 || e.Time == 2.5) && !e.Outside {
			t.Errorf("delay projected %+v beyond its recording segment, and it was judged against a row there", e)
		}
	}
	l.Gap = nil
	l.Restart = []bool{false, false, false, false, false, true, false, false, false}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("recording restart did not separate controller evidence: %+v", got)
	}
}

func TestWidebandObservationsNeedEngineAndQualifiedSource(t *testing.T) {
	l := &Log{Time: []float64{0, .1}}
	l.Add(&Channel{Key: O2Front, Data: []float64{.85, .8}})
	if got := l.WidebandObservations(0, nil); len(got) != 0 {
		t.Fatalf("narrowband yielded controller observations: %+v", got)
	}
	l.Add(&Channel{Key: Lambda, Data: []float64{1.2, 1.2}, timeConflict: []bool{false, true}})
	if got := l.WidebandObservations(0, nil); len(got) != 0 {
		t.Fatalf("controller-only input was assigned an engine context: %+v", got)
	}
	l.Add(&Channel{Key: RPM, Data: []float64{0, 900}})
	l.TimeEstimated = true
	events := l.WidebandObservations(0, nil)
	if len(events) != 2 || events[0].Row != 0 || events[1].Row != 1 || !events[0].Assumed || !events[1].Conflict {
		t.Fatalf("physical RPM=0, global estimated time or retained original conflict lost: %+v", events)
	}
}

func TestWidebandObservationsRetainAllPlausibleEngineStates(t *testing.T) {
	nan := math.NaN()
	// The controller and two ECU lines all carried .25 in the file. The
	// second ECU line is timed by assumption. At .375 either the pair at
	// .25 or the engine state at .50 could describe the mixture's target.
	l := &Log{Time: []float64{0, .25, .275, .30, .375, .5, .75}}
	l.sourceRepeats = []bool{false, false, true, true, false, false, false}
	l.TimeAssumed = []bool{false, false, false, true, false, false, false}
	l.Add(&Channel{Key: RPM, Data: []float64{1500, nan, 0, 2500, nan, 3000, 2500}})
	l.Add(&Channel{Key: Lambda, Data: []float64{nan, .85, nan, nan, .90, .82, nan}})
	_, rows := l.EngineRows()
	want := []WidebandObservation{
		{Row: 1, FirstRow: 1, LastRow: 2, Time: .25, Lo: .85, Hi: .85, Assumed: true},
		{Row: 1, FirstRow: 1, LastRow: 3, Time: .375, Lo: .90, Hi: .90, Assumed: true},
		{Row: 3, FirstRow: 3, LastRow: 3, Time: .5, Lo: .82, Hi: .82},
	}
	if got := l.WidebandObservations(0, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("off-grid or co-timed engine state missing:\ngot  %+v\nwant %+v", got, want)
	}
}

func TestWidebandObservationsDecimalDelayAtExactEngineBoundary(t *testing.T) {
	nan := math.NaN()
	l := &Log{Time: []float64{1, 1.4, 1.6}}
	l.Add(&Channel{Key: RPM, Data: []float64{2000, nan, 3000}})
	l.Add(&Channel{Key: Lambda, Data: []float64{nan, .8, nan}})
	_, rows := l.EngineRows()
	want := []WidebandObservation{{Row: 0, FirstRow: 0, LastRow: 0, Time: 1.4, Lo: .8, Hi: .8}}
	if got := l.WidebandObservations(.4, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("exact first ECU time lost to rounding: %+v", got)
	}
}

func TestWidebandObservationsDistinguishKnownAndEstimatedCSVTimes(t *testing.T) {
	for _, tc := range []struct {
		name, clock, prefix string
		times               []string
		assumed             []bool
	}{
		{"missing suffix", "Time (s)", "", []string{"0", ".1", ".2", "", "", "", ""}, []bool{false, false, false, true, true, true, true}},
		{"missing middle", "Time (s)", "", []string{"0", ".1", "", "", "", "", ".6"}, []bool{false, false, true, true, true, true, false}},
		{"unknown scale and missing suffix", "Time", "", []string{"0", ".1", ".2", "", "", "", ""}, []bool{true, true, true, true, true, true, true}},
		{"normalized estimated", "Time (s)", estimatedTimeMarker + "\n", []string{"0", ".1", ".2"}, []bool{true, true, true}},
		{"coarse original ticks", "Time (s)", "", []string{"0", "0", "0", ".25", ".50", ".75", "1", "1", "1"}, []bool{true, false, false, false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var csv strings.Builder
			csv.WriteString(tc.prefix + tc.clock + ",Engine speed (rpm),AEM Lambda Ratio (lambda)\n")
			for _, stamp := range tc.times {
				csv.WriteString(stamp + ",2000,.8\n")
			}
			l, err := ParseCSV("test.csv", []byte(csv.String()), Options{})
			if err != nil {
				t.Fatal(err)
			}
			for round := 0; round <= 2; round++ {
				if !l.TimeEstimated {
					t.Fatal("estimated display clock lost on round", round)
				}
				delay := 0.0
				l.WidebandKey, l.WidebandTune, l.ExternalWideband, l.WidebandDelay = ControllerLambda, "test", true, &delay
				qualified := l.QualifiedWideband("test")
				_, rows := qualified.EngineRows()
				events := qualified.WidebandObservations(delay, rows)
				var got []bool
				for _, e := range events {
					got = append(got, e.Assumed)
				}
				if !reflect.DeepEqual(got, tc.assumed) {
					t.Fatalf("round %d: source-clock assumptions %v, want %v, events %+v", round, got, tc.assumed, events)
				}
				if round < 2 {
					l = mustParse(t, normalizedClockCSV(t, l))
				}
			}
		})
	}
}

func TestWidebandObservationsMissingInterpolatedEngineBracket(t *testing.T) {
	// The line at .4 is an actual controller stamp. The next engine
	// reading had no written time; its reconstructed time is .6. With
	// original ECU sampling context uncertain the .4 event cannot time a run.
	const csv = "Time (s),Engine speed (rpm),AEM Lambda Ratio (lambda)\n" +
		"0,1500,.8\n.2,1800,\n.4,,.9\n,2000,\n.8,2200,.8\n"
	l, err := ParseCSV("test.csv", []byte(csv), Options{})
	if err != nil {
		t.Fatal(err)
	}
	delay := 0.0
	l.WidebandKey, l.WidebandTune, l.ExternalWideband, l.WidebandDelay = ControllerLambda, "test", true, &delay
	l = l.QualifiedWideband("test")
	engine, rows := l.EngineRows()
	events := l.WidebandObservations(0, rows)
	if len(events) != 3 || events[0].Assumed || !events[1].Assumed || events[2].Assumed ||
		events[1].FirstRow != 1 || events[1].LastRow != 2 || !engine.missingStamps.has(2) || engine.missingStamps.has(3) {
		t.Fatalf("controller or engine clock provenance lost: %+v, selected %v", events, rows)
	}
}
