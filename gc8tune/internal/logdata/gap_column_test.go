package logdata

import (
	"bytes"
	"strings"
	"testing"
)

// A stretch without readings that is short next to the logging rate is not
// found from the times alone. A recording of the live link marks it, and
// the mark must survive being written and read again: the analysis must
// not bridge the stretch where the link to the tuner was lost.
func TestGapColumnRoundTrip(t *testing.T) {
	const n = 20
	mk := func(gapAt int) *Log {
		l := &Log{Name: "live.csv", Time: make([]float64, n), Gap: make([]bool, n)}
		rpm := make([]float64, n)
		for i := range l.Time {
			l.Time[i] = float64(i) * 0.5
			if i >= 10 {
				l.Time[i] += 2 // 2.5 s between rows 9 and 10: five rows' worth
			}
			rpm[i] = 2000 + float64(i)*50
		}
		if gapAt > 0 {
			l.Gap[gapAt] = true
		}
		l.Add(&Channel{Name: "Engine speed", Key: RPM, Units: "rpm", SrcUnits: "rpm", Data: rpm})
		return l
	}
	write := func(l *Log) []byte {
		t.Helper()
		var buf bytes.Buffer
		if err := WriteCSV(&buf, l); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	// Without the mark the times alone do not show the stretch: this is
	// what the column is for.
	plain := write(mk(0))
	if strings.Contains(string(plain), GapColumn) {
		t.Fatalf("a log without gaps has a %q column:\n%s", GapColumn, plain)
	}
	l0, err := ParseCSV("plain.csv", plain, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l0.Gap[10] {
		t.Fatalf("the times alone already show the stretch; the test needs a shorter one")
	}

	marked := write(mk(10))
	if head := strings.SplitN(string(marked), "\r\n", 2)[0]; !strings.HasSuffix(head, ","+GapColumn) {
		t.Fatalf("header = %q", head)
	}
	l1, err := ParseCSV("marked.csv", marked, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for i, g := range l1.Gap {
		if g != (i == 10) {
			t.Errorf("row %d: gap %v", i, g)
		}
	}
	for _, c := range l1.Channels {
		if strings.Contains(c.Name, "Link lost") {
			t.Errorf("the gap column was kept as a channel: %+v", c.Name)
		}
	}
	if got := l1.Get(RPM); len(got) != n || got[10] != 2500 {
		t.Errorf("engine speed = %v", got)
	}
	warned := false
	for _, w := range l1.Warnings {
		warned = warned || strings.Contains(w, "marks 1 place(s)")
	}
	if !warned {
		t.Errorf("no note of the marked gap: %v", l1.Warnings)
	}
	// Rates of change are not taken across the gap: next to it they come
	// from one side only (50 rpm in 0.5 s). Without the mark they bridge
	// it (100 rpm in 3 s).
	if r := l1.Rate(RPM); !near(r[9], 100, 1e-9) || !near(r[10], 100, 1e-9) {
		t.Errorf("rate next to the gap: %v %v, want 100 100", r[9], r[10])
	}
	if r := l0.Rate(RPM); !near(r[9], 100.0/3, 1e-9) || !near(r[10], 100.0/3, 1e-9) {
		t.Errorf("without the mark: %v %v, want the bridged 33.3", r[9], r[10])
	}
}
