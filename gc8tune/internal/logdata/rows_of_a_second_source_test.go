package logdata

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

const mergedHead = "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Lambda target (lambda),AEM Lambda Ratio (lambda)"

// merged is a wideband controller's log merged into the ECU's by time: 12
// rows 1/32 s apart, the ECU polled on every fourth from row first, the
// controller's reading of 0.82 on every other row, each row holding the
// time and the readings of one source only.
type merged struct {
	head, pre, units string // the heading; a line before it and one under it, where not empty
	first, bare      int    // the first row the ECU was polled on; a row that holds only its time (-1: none)
	end              string // written at the end of every line
	clock            bool   // the time written as a time of day
	none             string // what a field without a reading holds
}

func (m merged) csv() string {
	var b strings.Builder
	for _, ln := range []string{m.pre, m.head, m.units} {
		if ln != "" {
			fmt.Fprintf(&b, "%s%s\n", ln, m.end)
		}
	}
	n := m.none
	for r := 0; r < 12; r++ {
		at := fmt.Sprintf("%.5f", float64(r)/32)
		if m.clock {
			at = fmt.Sprintf("12:00:%08.5f", float64(r)/32)
		}
		switch {
		case r == m.bare:
			fmt.Fprintf(&b, "%s,%s,%s,%s,%s,%s%s\n", at, n, n, n, n, n, m.end)
		case r >= m.first && (r-m.first)%4 == 0:
			fmt.Fprintf(&b, "%s,3000,1.2,40,0.80,%s%s\n", at, n, m.end)
		default:
			fmt.Fprintf(&b, "%s,%s,%s,%s,%s,0.82%s\n", at, n, n, n, n, m.end)
		}
	}
	return b.String()
}

// The user guide, "Rows of a second source": a wideband controller's log
// merged into the ECU's by time gives a file in which the wideband's rows
// hold nothing else, and the analyses go through the rest (line 23ca). The
// heading was taken only above a row with a number in at least half of its
// fields, and a line under it with fewer was taken for a row of units:
// where the file began with two rows of the controller's, the heading was
// not found above them and the file was read with no time column and none
// of its columns recognised; where it began with one, that row was dropped
// as a row of units, with a warning that it was not read as one.
func TestAMergedLogThatBeginsWithRowsOfTheControllerIsRead(t *testing.T) {
	const plain = "Time,Engine speed,Engine load,Throttle opening,Lambda target,AEM Lambda Ratio"
	for _, tc := range []struct {
		name string
		m    merged
	}{
		{"the ECU polled on the first row", merged{head: mergedHead, first: 0, bare: -1}},
		{"one row of the controller's first", merged{head: mergedHead, first: 1, bare: -1}},
		{"two rows of the controller's first", merged{head: mergedHead, first: 2, bare: -1}},
		{"three rows of the controller's first", merged{head: mergedHead, first: 3, bare: -1}},
		{"three rows of the controller's first, a delimiter at the end of every line", merged{head: mergedHead, first: 3, bare: -1, end: ","}},
		{"three rows of the controller's first, the time a time of day", merged{head: mergedHead, first: 3, bare: -1, clock: true}},
		{`three rows of the controller's first, "N/A" in each field without a reading`, merged{head: mergedHead, first: 3, bare: -1, none: "N/A"}},
		{"a row of units, then three rows of the controller's", merged{head: plain, units: "s,rpm,g/rev,%,lambda,lambda", first: 3, bare: -1}},
		// A title above the heading, with as many fields once the delimiter
		// at the end of the line is dropped, names no column over the
		// controller's reading: the row under it is not read as a row of
		// readings under the title.
		{"a title above the heading, one row of the controller's first", merged{head: mergedHead, pre: "Drive of the day,,,,,", first: 1, bare: -1, end: ","}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := ParseCSV("merged.csv", []byte(tc.m.csv()), Options{})
			if err != nil {
				t.Fatal(err)
			}
			if l.Len() != 12 {
				t.Fatalf("%d rows read, want 12 (channels %v, warnings %q)", l.Len(), keysOf(l), l.Warnings)
			}
			rpm, wb := l.Get(RPM), l.Get(ControllerLambda)
			if rpm == nil || wb == nil {
				t.Fatalf("engine speed or the controller's reading not recognised: channels %v", keysOf(l))
			}
			for r := 0; r < 12; r++ {
				if got, want := l.Time[r]-l.Time[0], float64(r)/32; math.Abs(got-want) > 1e-9 {
					t.Fatalf("row %d at %v s from the first, want %v s", r, got, want)
				}
				polled := r >= tc.m.first && (r-tc.m.first)%4 == 0
				if polled && (rpm[r] != 3000 || !math.IsNaN(wb[r])) || !polled && (!math.IsNaN(rpm[r]) || wb[r] != 0.82) {
					t.Fatalf("row %d: engine speed %v, controller %v; polled: %v", r, rpm[r], wb[r], polled)
				}
			}
			if tc.m.units != "" {
				if ch := l.Channel(RPM); ch == nil || ch.SrcUnits != "rpm" {
					t.Errorf("the row of units was not read as one: %+v", ch)
				}
			}
			// The notes are those of the same log polled from its first row,
			// without a title: a title above the heading is taken for the
			// heading where a row with a number in at least half of its
			// fields lies within two lines of it (line 23cc).
			c := tc.m
			c.first, c.pre = 0, ""
			control, err := ParseCSV("merged.csv", []byte(c.csv()), Options{})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Join(l.Warnings, "\n") != strings.Join(control.Warnings, "\n") {
				t.Errorf("warnings %q, want those of the same log polled from its first row, without a title: %q", l.Warnings, control.Warnings)
			}
		})
	}
}

// A line under a heading that holds a single number counts as no row of
// readings: a title above the heading that names the first column only
// would otherwise be taken for the heading of a first row that holds only
// its time. Such a row directly under the heading is set aside as before,
// and the warning says so: it said only that the line was not read as a
// row of units.
func TestATitleAboveARowThatHoldsOnlyItsTimeIsNoHeading(t *testing.T) {
	l, err := ParseCSV("merged.csv", []byte(merged{head: mergedHead, pre: "Drive of the day,,,,,", first: 1, bare: 0, end: ","}.csv()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	rpm := l.Get(RPM)
	if rpm == nil || l.Get(ControllerLambda) == nil {
		t.Fatalf("the title was taken for the heading: channels %v, warnings %q", keysOf(l), l.Warnings)
	}
	if l.Len() != 11 || rpm[0] != 3000 || math.Abs(l.Time[1]-l.Time[0]-1.0/32) > 1e-9 {
		t.Fatalf("%d rows, the first at %v rpm, the second %v s after it; want the 11 after the row that holds only its time", l.Len(), rpm[0], l.Time[1]-l.Time[0])
	}
	if !hasWarning(l, "it was set aside, not read as a row of units") {
		t.Errorf("no warning says that the line under the heading was set aside: %q", l.Warnings)
	}
}

func keysOf(l *Log) []string {
	var k []string
	for _, ch := range l.Channels {
		k = append(k, ch.Key)
	}
	return k
}
