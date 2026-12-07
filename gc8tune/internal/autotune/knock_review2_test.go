package autotune

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// "No knock" is said of the logs that could be used. With a ticked log that
// could not be used at all, the summary and the finding say so, also when
// timing is not being restored: that drive is no part of the result, and a
// summary of "No knock activity" would read as if it were.
func TestAQuietKnockResultSaysWhichLogItLeavesOut(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	cols := func() map[string]func(i int) float64 {
		return map[string]func(i int) float64{
			logdata.RPM:       konst(base.Y[9]),
			logdata.Load:      konst(base.X[9]),
			logdata.TPS:       konst(70),
			logdata.ECT:       konst(90),
			logdata.Knock:     konst(0),
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}
	}
	without := func(keys ...string) map[string]func(i int) float64 {
		c := cols()
		for _, k := range keys {
			delete(c, k)
		}
		return c
	}
	empty := func(keys ...string) map[string]func(i int) float64 {
		c := cols()
		for _, k := range keys {
			c[k] = konst(math.NaN())
		}
		return c
	}
	complete := handLog("complete", 600, cols())
	alone, err := Knock(cal, nil, []*logdata.Log{complete}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(alone.Summary, "No knock activity") || strings.Contains(findingText(alone, "No knock events"), "could not be used") {
		t.Fatalf("a quiet, complete log by itself: summary %q, finding %q", alone.Summary, findingText(alone, "No knock events"))
	}
	for _, tc := range []struct {
		what string
		cols map[string]func(i int) float64
	}{
		{"has no knock retard and no fine learning column", without(logdata.Knock, logdata.FineKnock)},
		{"has both knock columns empty on every row", empty(logdata.Knock, logdata.FineKnock)},
		{"has no engine speed column", without(logdata.RPM)},
		{"has its engine speed column empty on every row", empty(logdata.RPM)},
	} {
		other := handLog("other drive", 600, tc.cols)
		p, err := Knock(cal, nil, []*logdata.Log{complete, other}, DefaultKnockOptions())
		if err != nil {
			t.Fatalf("a quiet log and one that %s: %v", tc.what, err)
		}
		if strings.Contains(p.Summary, "No knock activity") || !strings.Contains(p.Summary, "1 ticked log(s) could not be used") {
			t.Errorf("a quiet log and one that %s, both ticked: the summary does not say that one log is no part of the result: %q", tc.what, p.Summary)
		}
		d := findingText(p, "No knock events")
		if !strings.Contains(d, "other drive") || !strings.Contains(d, "could not be used") {
			t.Errorf("a quiet log and one that %s, both ticked: the finding should name the log it says nothing about; got %q", tc.what, d)
		}
		if strings.Contains(d, "in these logs") {
			t.Errorf("a quiet log and one that %s, both ticked: the finding speaks of \"these logs\" although one of them was not read: %q", tc.what, d)
		}
	}
	// Rows left out and a log left out are both said.
	thin := handLog("thin", 600, cols())
	blank(thin, func(i int) bool { return i%3 == 0 }, logdata.Knock)
	p, err := Knock(cal, nil, []*logdata.Log{thin, handLog("other drive", 600, without(logdata.Knock, logdata.FineKnock))}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Summary, "rows were left out") || !strings.Contains(p.Summary, "1 ticked log(s) could not be used") {
		t.Errorf("a log with a knock reading on one row in three and a log without knock columns: the summary should name both gaps: %q", p.Summary)
	}
}

// A row with no row after it (the last of a log, the last of a recording in
// it, the last before a pause) does not say how long it stands for. It is
// given the time of the row before it, and no more than the typical row of
// the file. In a file written once a second and then ten times a second,
// the last row used to stand for a whole second.
func TestARowWithNoRowAfterItStandsForNoLongerThanTheRowBeforeIt(t *testing.T) {
	cols := map[string]func(i int) float64{logdata.RPM: konst(3000), logdata.Load: konst(1), logdata.TPS: konst(30)}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Errorf("%s stands for %.3f s, want %.3f s", what, got, want)
		}
	}

	// 60 rows a second apart, then 20 rows a tenth of a second apart.
	l := handLog("two rates", 80, cols)
	for i := range l.Time {
		if i < 60 {
			l.Time[i] = float64(i)
		} else {
			l.Time[i] = 59 + 0.1*float64(i-59)
		}
	}
	if typ := l.SampleInterval(); math.Abs(typ-1) > 1e-9 {
		t.Fatalf("the typical row of this file is %.3f s; the test needs it to be a whole second", typ)
	}
	pr := prepare(l, 1e9, 1e9)
	near("the last row of a file whose last rows are a tenth of a second apart", pr.dt[79], 0.1)
	near("a row among those", pr.dt[70], 0.1)
	near("a row of the slow part", pr.dt[10], 1)

	// The same file with a second recording starting at row 70: row 69 is
	// the last of its recording.
	l.Gap[70] = true
	pr = prepare(l, 1e9, 1e9)
	near("the last row of a recording whose last rows are a tenth of a second apart", pr.dt[69], 0.1)
	near("the last row of the file", pr.dt[79], 0.1)
	l.Gap[70] = false

	// A pause after row 69 that is not marked as a new recording.
	for i := 70; i < 80; i++ {
		l.Time[i] += 300
	}
	pr = prepare(l, 1e9, 1e9)
	near("the last row before a pause, among rows a tenth of a second apart", pr.dt[69], 0.1)

	// The other way round, the row is given no more than the typical row:
	// 60 rows a tenth of a second apart, then 6 rows 0.4 s apart.
	l = handLog("slow at the end", 66, cols)
	for i := range l.Time {
		if i < 60 {
			l.Time[i] = 0.1 * float64(i)
		} else {
			l.Time[i] = 5.9 + 0.4*float64(i-59)
		}
	}
	pr = prepare(l, 1e9, 1e9)
	near("the last row of a file whose last rows are slower than the rest", pr.dt[65], 0.1)
	near("a row of the slow part", pr.dt[62], 0.4)

	// A file written at one rate is as before, and so is a recording of a
	// single row, which has no row before it either.
	l = handLog("one rate", 50, cols)
	l.Gap[49] = true
	pr = prepare(l, 1e9, 1e9)
	for i, d := range pr.dt {
		near(fmt.Sprintf("row %d of a file written ten times a second", i), d, 0.1)
	}
}

// An event that is listed where the retard was read says why: because the
// retard was already in place, or because the reading before the step lay
// too far away on the map for the step to be placed between the two. The
// page words the two differently, so the result has to tell them apart.
func TestAKnockEventPlacedWhereItWasReadSaysWhy(t *testing.T) {
	_, cal := synth(t)
	one := func(l *logdata.Log) KnockEvent {
		t.Helper()
		p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
		if err != nil {
			t.Fatal(err)
		}
		ev := knockEvents(p)
		if len(ev) != 1 {
			t.Fatalf("%s: %d event(s), want one", l.Name, len(ev))
		}
		return ev[0]
	}
	fields := func(e KnockEvent) map[string]any {
		t.Helper()
		// These logs hold no intake temperature; the server turns a value
		// that is not a number into null before it encodes the result.
		e.IAT = 0
		b, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	// A tip-in logged four times a second: the reading before the step is
	// at cruise, the retard is read on boost.
	e := one(tipIn(0.25))
	if !e.Apart || e.InPlace {
		t.Errorf("a step between readings far apart on the map: apart %v, already in place %v; want it marked as apart only", e.Apart, e.InPlace)
	}
	if m := fields(e); m["apart"] != true || m["inPlace"] != nil {
		t.Errorf("a step between readings far apart on the map, as the page gets it: %v", m)
	}

	// A step between two readings on the same cell is placed midway.
	slow := handLog("slow climb", 20, map[string]func(i int) float64{
		logdata.RPM:  konst(3600),
		logdata.Load: func(i int) float64 { return 1.32 + 0.1*float64(i) },
		logdata.TPS:  konst(60),
		logdata.ECT:  konst(90),
		logdata.Knock: func(i int) float64 {
			if i >= 2 {
				return -4.2
			}
			return 0
		},
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	for i := range slow.Time {
		slow.Time[i] = float64(i)
	}
	e = one(slow)
	if e.Apart || e.InPlace {
		t.Errorf("a step between two readings on one cell: apart %v, already in place %v; want neither", e.Apart, e.InPlace)
	}
	if m := fields(e); m["apart"] != nil || m["inPlace"] != nil {
		t.Errorf("a step between two readings on one cell, as the page gets it: %v", m)
	}

	// Retard that is there on the first row of a recording.
	there := handLog("retard from the first row", 50, map[string]func(i int) float64{
		logdata.RPM:       konst(4200),
		logdata.Load:      konst(2.2),
		logdata.TPS:       konst(100),
		logdata.ECT:       konst(90),
		logdata.Knock:     konst(-2.8),
		logdata.FineKnock: konst(0),
		logdata.IAM:       konst(1),
	})
	e = one(there)
	if e.Apart || !e.InPlace {
		t.Errorf("retard on the first row of a recording: apart %v, already in place %v; want it marked as already in place only", e.Apart, e.InPlace)
	}
}
