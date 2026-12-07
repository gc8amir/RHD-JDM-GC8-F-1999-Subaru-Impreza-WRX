package logdata

import (
	"bytes"
	"slices"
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
			l.LinkLosses = map[int]bool{gapAt: true}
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

// Both markers break interpolation, including after filtering or exporting
// the log. Only the marker actually emitted by the recorder names the cause.
func TestMissedScanAndLinkLossSurviveExportAndFiltering(t *testing.T) {
	const head = "Time (s),Engine speed (rpm)," + MissedScanColumn + "," + GapColumn + "\n"
	source := head + "0,1000,1,1\n0.1,1100,0,0\n0.2,,1,0\n0.3,1300,0,0\n0.4,1400,1,1\n0.5,1500,0,1\n0.6,1600,,\n"
	read := func(data []byte) *Log {
		t.Helper()
		lg, err := ParseCSV("mixed.csv", data, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return lg
	}
	check := func(lg *Log, missed, lost []int) {
		t.Helper()
		for i := range lg.Time {
			m, l := slices.Contains(missed, i), slices.Contains(lost, i)
			if lg.MissedScans[i] != m || lg.LinkLosses[i] != l || lg.Gap[i] != (m || l) {
				t.Fatalf("wrong boundary at row %d: missed=%v, link lost=%v, gap=%v", i, lg.MissedScans[i], lg.LinkLosses[i], lg.Gap[i])
			}
		}
		for _, channel := range lg.Channels {
			if channel.Name == MissedScanColumn || channel.Name == GapColumn {
				t.Fatal("recording marker became a sensor channel")
			}
		}
	}
	lg := read([]byte(source))
	check(lg, []int{2, 4}, []int{4, 5})
	filtered, _ := lg.EngineRows(RPM)
	check(filtered, []int{2, 3}, []int{3, 4})
	var out bytes.Buffer
	if err := WriteCSV(&out, filtered); err != nil {
		t.Fatal(err)
	}
	check(read(out.Bytes()), []int{2, 3}, []int{3, 4})

	// Existing originals that contain only the link marker, or no
	// markers at all, must retain their original interpretation.
	for _, tc := range []struct {
		source string
		link   bool
	}{
		{"Time (s),Engine speed (rpm)\n0,1000\n.1,1100\n", false},
		{"Time (s),Engine speed (rpm)," + GapColumn + "\n0,1000,0\n.1,1100,1\n", true},
	} {
		old := read([]byte(tc.source))
		if old.MissedScans != nil || old.Gap[1] != tc.link {
			t.Fatalf("legacy markers: missed=%v gap=%v", old.MissedScans, old.Gap)
		}
		out.Reset()
		if err := WriteCSV(&out, old); err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(out.Bytes(), []byte(MissedScanColumn)) {
			t.Fatal("legacy log acquired invented scan information")
		}
	}
}

// A backward clock is normalized to a small positive interval. That interval
// must still be a boundary on reopen even when a different row was marked
// as missed, or the new clock alone could allow interpolation across it.
func TestExportKeepsUnattributedBoundaryAlongsideObservedMarkers(t *testing.T) {
	const source = "Time (s),Engine speed (rpm)," + MissedScanColumn + "," + GapColumn + "\n" +
		"0,1000,0,0\n1,1100,1,0\n2,1200,0,0\n0,1300,0,0\n1,1400,0,1\n2,1500,0,0\n0,1600,1,1\n1,1700,0,0\n"
	lg, err := ParseCSV("clock-reset.csv", []byte(source), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !lg.Restarts(3) || !lg.Gap[3] {
		t.Fatal("fixture did not restart at row 3")
	}
	// Add an unlabeled analysis gap while retaining the timestamp boundary.
	// The first export must distinguish both codes, then reopen them unchanged.
	lg.Gap[7] = true
	for range 2 {
		var out bytes.Buffer
		if err := WriteCSV(&out, lg); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(out.Bytes(), []byte(BoundaryColumn+","+MissedScanColumn+","+GapColumn)) {
			t.Fatalf("lost boundary cause: %s", out.Bytes())
		}
		lg, err = ParseCSV("normalized.csv", out.Bytes(), Options{})
		if err != nil {
			t.Fatal(err)
		}
		for i := range lg.Time {
			if lg.MissedScans[i] != (i == 1 || i == 6) || lg.LinkLosses[i] != (i == 4 || i == 6) ||
				lg.Gap[i] != (i == 1 || i == 3 || i == 4 || i == 6 || i == 7) || lg.Restarts(i) != (i == 3 || i == 6) {
				t.Fatalf("row %d: missed=%v, lost=%v, gap=%v", i, lg.MissedScans, lg.LinkLosses, lg.Gap)
			}
		}
	}
}
