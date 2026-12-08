package logdata

import (
	"strings"
	"testing"
)

// Line 23cc. A line above the heading with a field for each column, as a
// title followed by a delimiter for each column or a line of group names
// over the columns, was taken for the heading where a row of readings lay
// within two lines of it: the columns were named from that line, and the
// heading under it was set aside. The heading is now found under such a
// line where it names more columns than the line above it and no more than
// half of its names are units this program knows.

// lineAboveHeading reads m and the same log without the line above its
// heading, and checks that the two read alike: the same channels, rows,
// times and notes.
func lineAboveHeading(t *testing.T, m merged) {
	t.Helper()
	l, err := ParseCSV("merged.csv", []byte(m.csv()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := m
	c.pre = ""
	control, err := ParseCSV("merged.csv", []byte(c.csv()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if control.Get(RPM) == nil {
		t.Fatalf("without the line above the heading: channels %v, warnings %q", keysOf(control), control.Warnings)
	}
	if got, want := strings.Join(keysOf(l), " "), strings.Join(keysOf(control), " "); got != want {
		t.Fatalf("channels %q, want those of the same log without the line above the heading: %q (warnings %q)", got, want, l.Warnings)
	}
	if l.Len() != control.Len() {
		t.Fatalf("%d rows read, want %d", l.Len(), control.Len())
	}
	for r := 0; r < l.Len(); r++ {
		if l.Time[r] != control.Time[r] {
			t.Fatalf("row %d at %v s, want %v s", r, l.Time[r], control.Time[r])
		}
	}
	for _, k := range keysOf(control) {
		a, b := l.Get(k), control.Get(k)
		for r := range b {
			if a[r] != b[r] && !(a[r] != a[r] && b[r] != b[r]) {
				t.Fatalf("%s on row %d: %v, want %v", k, r, a[r], b[r])
			}
		}
	}
	if got, want := strings.Join(l.Warnings, "\n"), strings.Join(control.Warnings, "\n"); got != want {
		t.Errorf("warnings %q, want those of the same log without the line above the heading: %q", got, want)
	}
}

// A title followed by a delimiter for each column, over a log whose first
// row is a poll of the ECU's: the title was taken for the heading. Fields
// of a title that hold only spaces name no column either.
func TestATitleAboveTheHeadingOfAnECULogIsPassedOver(t *testing.T) {
	for _, pre := range []string{"Drive of the day,,,,,", "Drive of the day, , , , , "} {
		for _, end := range []string{"", ","} {
			lineAboveHeading(t, merged{head: mergedHead, pre: pre, first: 0, bare: -1, end: end})
		}
	}
}

// A line of group names over the columns, with a name over the time and
// one over the controller's reading, above a merged log whose first row
// is a row of the controller's: the line of group names was taken for the
// heading (line 23ca).
func TestALineOfGroupNamesAboveTheHeadingIsPassedOver(t *testing.T) {
	for _, first := range []int{0, 1, 2} {
		lineAboveHeading(t, merged{head: mergedHead, pre: "Clock,ECU,,,,Wideband", first: first, bare: -1})
	}
}

// A title over a line of group names over the heading: the title has no
// row of readings within two lines of it, and the line of group names is
// passed over as above. Before, every engine channel was lost.
func TestATitleOverALineOfGroupNamesIsPassedOver(t *testing.T) {
	lineAboveHeading(t, merged{head: mergedHead, pre: "Drive of the day,,,,,\nClock,ECU,,,,Wideband", first: 0, bare: -1})
}

// A heading of short names, half of which are units this program knows,
// is found under a title as well.
func TestATitleAboveAHeadingOfShortNamesIsPassedOver(t *testing.T) {
	const short = "Time,RPM,Load,TPS,AFR,Lambda"
	if n := unitsIn(headerFields(short, ',')); n != 3 {
		t.Fatalf("%d of the names are units, want 3", n)
	}
	lineAboveHeading(t, merged{head: short, pre: "Drive of the day,,,,,", first: 0, bare: -1})
}

// A row of units under a heading that leaves a column without a name is
// no heading, though it names more columns than the heading: it is mostly
// units. It is read as a row of units, as before.
func TestARowOfUnitsUnderAHeadingWithAnEmptyNameIsNoHeading(t *testing.T) {
	const head = "Time,Engine speed,,Throttle opening,Lambda target,AEM Lambda Ratio"
	m := merged{head: head, units: "s,rpm,g/rev,%,lambda,lambda", first: 0, bare: -1}
	l, err := ParseCSV("merged.csv", []byte(m.csv()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if ch := l.Channel(RPM); ch == nil || ch.SrcUnits != "rpm" {
		t.Fatalf("the row of units was not read as one: %+v, channels %v, warnings %q", ch, keysOf(l), l.Warnings)
	}
	if l.Len() != 12 {
		t.Errorf("%d rows read, want 12", l.Len())
	}
}

// A heading and a row of units that names every column: the row of units
// names no more columns than the heading, and is read as a row of units.
func TestARowOfUnitsThatNamesEveryColumnIsNoHeading(t *testing.T) {
	const plain = "Time,Engine speed,Engine load,Throttle opening,Lambda target,AEM Lambda Ratio"
	l, err := ParseCSV("merged.csv", []byte(merged{head: plain, units: "s,rpm,g/rev,%,lambda,lambda", first: 0, bare: -1}.csv()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if ch := l.Channel(RPM); ch == nil || ch.SrcUnits != "rpm" {
		t.Fatalf("the row of units was not read as one: %+v, channels %v", ch, keysOf(l))
	}
}

// A second line of names under the heading, which names no more columns
// than the heading, is no heading: it is set aside, as before, and the
// columns are named from the heading.
func TestASecondLineOfNamesUnderTheHeadingIsNoHeading(t *testing.T) {
	l, err := ParseCSV("merged.csv", []byte(merged{head: mergedHead, units: "t,n,m,p,q,w", first: 0, bare: -1}.csv()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Get(RPM) == nil || l.Len() != 12 {
		t.Fatalf("channels %v, %d rows; want engine speed and 12 rows (warnings %q)", keysOf(l), l.Len(), l.Warnings)
	}
	if !hasWarning(l, "it was set aside, not read as a row of units") {
		t.Errorf("no warning says that the second line was set aside: %q", l.Warnings)
	}
}

// A heading that leaves a column without a name, directly over the rows of
// readings, is the heading. The first row of readings fills every field, so
// it names more columns than the heading, but it is the row of readings
// itself, not a line between the heading and one.
func TestAHeadingWithAnEmptyNameOverItsReadingsIsTheHeading(t *testing.T) {
	const csv = "Time,Engine speed,,Throttle opening,Lambda target,AEM Lambda Ratio\n" +
		"0.000,2500,0.80,15,1.00,1.00\n" +
		"0.125,2510,0.81,15,1.00,1.01\n" +
		"0.250,2520,0.82,16,1.00,0.99\n" +
		"0.375,2530,0.83,16,1.00,1.00\n"
	l, err := ParseCSV("heading.csv", []byte(csv), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Get(RPM) == nil || l.Len() != 4 {
		t.Fatalf("channels %v, %d rows; want engine speed and 4 rows (warnings %q)", keysOf(l), l.Len(), l.Warnings)
	}
}

// Readings with a field more than the heading names do not fit it. The line
// above it, which has a field for each, is taken for the heading, as any
// line followed by a row of readings that fits it is: the columns are named
// from that line, and the heading is a row that does not fit, skipped with
// a warning (the user guide, "Rows of a second source").
func TestALineAboveAHeadingThatTheReadingsDoNotFitIsTakenForTheHeading(t *testing.T) {
	const csv = "Clock,ECU,,,,,Wideband\n" +
		"Time,Engine speed,Engine load,Throttle opening,Lambda target,AEM Lambda Ratio\n" +
		"0.000,2500,0.80,15,1.00,1.00,0.98\n" +
		"0.125,2510,0.81,15,1.00,1.01,0.99\n" +
		"0.250,2520,0.82,16,1.00,0.99,1.00\n" +
		"0.375,2530,0.83,16,1.00,1.00,1.01\n"
	l, err := ParseCSV("above.csv", []byte(csv), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 4 || l.Get(RPM) != nil {
		t.Fatalf("%d rows, channels %v; want the 4 rows read under the line above the heading, without engine speed (warnings %q)", l.Len(), keysOf(l), l.Warnings)
	}
	if !hasWarning(l, "with a different number of fields were skipped") {
		t.Errorf("no warning that the heading was skipped as a row that does not fit: %q", l.Warnings)
	}
}
