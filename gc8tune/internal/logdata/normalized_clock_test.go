package logdata

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func normalizedClockCSV(t *testing.T, l *Log) string {
	t.Helper()
	var out bytes.Buffer
	if err := WriteCSV(&out, l); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestNormalizedClockPrecisionAcrossTwoImports(t *testing.T) {
	for _, tc := range []struct {
		stamp string
		admit bool
	}{
		{"0.4998", true},
		{"0.49999999999999994", true},
		{"0.500", true},
		{"0.5000000000000001", false},
		{"0.5002", false},
	} {
		t.Run(tc.stamp, func(t *testing.T) {
			const header = "Time (s),Engine speed (rpm),AEM Lambda Ratio (lambda)\n"
			input := header + "0,3200,.80\n.25,3200,\n" + tc.stamp + ",3200,.90\n.75,3200,.85\n1,3200,.85\n1.25,3200,.85\n"
			original := mustParse(t, input)
			l := original
			for round := 0; round <= 2; round++ {
				if !slices.Equal(l.Time, original.Time) {
					t.Fatalf("round %d clock %v, want %v", round, l.Time, original.Time)
				}
				delay := 0.0
				l.WidebandTune, l.WidebandDelay, l.ExternalWideband, l.WidebandKey = "check", &delay, true, ControllerLambda
				values, _, _, qualified := l.QualifiedWideband("check").WidebandEvidence(0)
				hasValue, hasQualified := !math.IsNaN(values[1]), !math.IsNaN(qualified[1])
				if hasValue != tc.admit || hasQualified != tc.admit {
					t.Fatalf("round %d: sizing %g, qualified %g, want admitted=%t", round, values[1], qualified[1], tc.admit)
				}
				export := normalizedClockCSV(t, l)
				lines := strings.Split(export, "\n")
				for i, want := range []string{"0.000", "0.250", tc.stamp, "0.750", "1.000", "1.250"} {
					if got, _, _ := strings.Cut(lines[i+1], ","); got != want {
						t.Fatalf("round %d row %d time %q, want %q", round, i, got, want)
					}
				}
				l = mustParse(t, export)
			}
		})
	}
}

func TestNormalizedClockEvidenceAcrossTwoImports(t *testing.T) {
	const header = "Time (s),Engine speed (rpm)," + MissedScanColumn + "," + GapColumn + "\n"
	for _, tc := range []struct {
		name   string
		stamps []string
		marks  []int
	}{
		{"measured", []string{"0", ".1", ".2", ".3", ".4", ".5", ".6"}, nil},
		{"interpolated", []string{"0", ".1", "", ".3", ".4", ".5", ".6"}, nil},
		{"one-sided", []string{"", ".1", ".2", "", ".4", "", ""}, []int{0, 5, 6}},
		{"all-assumed", []string{"", "", "", "", "", "", ""}, []int{0, 1, 2, 3, 4, 5, 6}},
		{"restart-and-held", []string{"0", ".1", ".2", "0", "12:00:00", ".1", ".2"}, []int{4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var input strings.Builder
			input.WriteString(header)
			for i, v := range tc.stamps {
				fmt.Fprintf(&input, "%s,%d,%d,%d\n", v, 1000+i, i/3%2, i/4%2)
			}
			original := mustParse(t, input.String())
			if !slices.Equal(assumedRows(original), tc.marks) {
				t.Fatalf("invalid fixture: %v", assumedRows(original))
			}
			l := original
			for n := 1; n <= 2; n++ {
				csv := normalizedClockCSV(t, l)
				if strings.Contains(csv, rowTimeColumn) != (len(tc.marks) > 0 || len(original.missingStamps) > 0) {
					t.Fatalf("round %d: unexpected clock layout: %s", n, csv)
				}
				l = mustParse(t, csv)
				if !slices.Equal(assumedRows(l), tc.marks) || l.TimeEstimated != original.TimeEstimated || !slices.Equal(l.Gap, original.Gap) {
					t.Fatalf("round %d: assumptions %v, estimated %t, gaps %v", n, assumedRows(l), l.TimeEstimated, l.Gap)
				}
				if len(l.Channels) != len(original.Channels) || !slices.Equal(l.Get(RPM), original.Get(RPM)) {
					t.Fatalf("round %d gained a sensor or changed an RPM", n)
				}
				for i, want := range original.Time {
					if !near(l.Time[i], want, 1e-9) || l.Restarts(i) != original.Restarts(i) ||
						l.MissedScans[i] != original.MissedScans[i] || l.LinkLosses[i] != original.LinkLosses[i] {
						t.Fatalf("round %d: row %d time %g/%g or boundary cause changed", n, i, l.Time[i], want)
					}
				}
			}
		})
	}
}

func TestNormalizedClockHeldRowsDoNotAcquireTime(t *testing.T) {
	const n = 30
	input := clockFile()
	for _, spans := range [][][2]int{{{1, 3}, {11, 15}, {28, n}}, {{1, n}}} {
		l := parseWith(t, "original.csv", input, clockList(t, input, n, spans...))
		want := l
		for range 2 {
			l = mustParse(t, normalizedClockCSV(t, l))
			if !slices.Equal(l.TimeAssumed, want.TimeAssumed) || !slices.Equal(l.Gap, want.Gap) || l.TimeEstimated != want.TimeEstimated {
				t.Fatalf("holds %v: assumed %v, gaps %v, estimated %t", spans, l.TimeAssumed, l.Gap, l.TimeEstimated)
			}
			for i, w := range want.Time {
				if !near(l.Time[i], w, 1e-9) {
					t.Fatalf("holds %v: row %d time %g, want %g", spans, i, l.Time[i], w)
				}
			}
		}
	}
}

func TestNormalizedClockRejectsInvalidFlagsAndKeepsIndependentEvidence(t *testing.T) {
	const head = "Time (s),Engine speed (rpm)," + rowTimeColumn
	for _, bad := range []string{"", "-1", "3", "1.0", "NaN", "no", "true", "rpm"} {
		for _, row := range []string{"1000", ""} {
			data := head + "\n0," + row + "," + bad + "\n.1,1001,0\n"
			if l, err := ParseCSV("bad.csv", []byte(data), Options{}); err == nil || l != nil {
				t.Errorf("accepted bad flag %q on first row with RPM %q", bad, row)
			}
		}
	}
	for _, input := range []string{
		head + "," + strings.ToUpper(rowTimeColumn) + "\n0,1000,0,1\n",
		head + " (s)\n0,1000,0\n",
		head + "\n0,1000,1\n.1,1001\n.2,1002,0\n",
	} {
		if l, err := ParseCSV("invalid.csv", []byte(input), Options{}); err == nil || l != nil {
			t.Errorf("accepted invalid provenance layout %q", input)
		}
	}
	// Zero cannot vouch for a missing timestamp. Sparse valid rows stay
	// aligned even when the first line looks like a CSV units row.
	l := mustParse(t, head+",A,B,C,D\n,,0,,,,\n.1,1001,1,,,,\n.2,1002,0,,,,\n")
	if !slices.Equal(assumedRows(l), []int{0, 1}) || l.Len() != 3 {
		t.Fatalf("rows %d, assumptions %v", l.Len(), assumedRows(l))
	}
}

func TestNormalizedClockLeavesLegacyAndRecorderLayoutsAlone(t *testing.T) {
	const csv = "Time (s),Engine speed (rpm)\r\n0.000,1000\r\n0.100,1100\r\n"
	for _, prefix := range []string{"", estimatedTimeMarker + "\r\n"} {
		l := mustParse(t, prefix+csv)
		if l.TimeAssumed != nil || l.TimeEstimated != (prefix != "") || normalizedClockCSV(t, l) != prefix+csv {
			t.Fatalf("legacy clock changed for prefix %q", prefix)
		}
		l.TimeAssumed = []bool{false, false}
		if normalizedClockCSV(t, l) != prefix+csv {
			t.Fatal("an allocated all-false mask changed the measured layout")
		}
		l.TimeAssumed[0] = true
		l.SSMRecording = true
		var original bytes.Buffer
		if err := WriteCSVHeading(&original, l, true); err != nil {
			t.Fatal(err)
		}
		if got, want := original.String(), prefix+ssmMarker+"\r\nTime (s),Engine speed (rpm),"+GapColumn+"\r\n"; got != want {
			t.Fatalf("original recorder heading changed: %q", got)
		}
		l.TimeAssumed = []bool{true}
		var out bytes.Buffer
		if err := WriteCSV(&out, l); err == nil || out.Len() != 0 {
			t.Fatal("an inconsistent mask produced output")
		}
	}
}

func TestNormalizedClockAtColumnLimit(t *testing.T) {
	heads, values := make([]string, MaxColumns), make([]string, MaxColumns)
	for i := range heads {
		heads[i] = fmt.Sprintf("sensor %d", i)
		values[i] = "10"
	}
	input := strings.Join(heads, ",") + "\n" + strings.Join(values, ",") + "\n"
	for _, source := range []string{input, "Time (s)," + strings.Join(heads, ",") + "," + strings.ToLower(rowTimeColumn) +
		"\n0," + strings.Join(values, ",") + ",0\n"} {
		l := mustParse(t, source)
		want := assumedRows(l)
		for range 2 {
			l = mustParse(t, normalizedClockCSV(t, l))
			if l.Len() != 1 || len(l.Channels) != MaxColumns || !slices.Equal(assumedRows(l), want) {
				t.Fatalf("lost wide original: %d rows, %d channels, clock %v", l.Len(), len(l.Channels), l.TimeAssumed)
			}
		}
	}
	for _, suffix := range []string{"", "," + rowTimeColumn + ",Time (s)"} {
		fields := "extra," + strings.Join(heads, ",") + suffix
		row := "1," + strings.Join(values, ",") + strings.Repeat(",0", strings.Count(suffix, ","))
		if parsed, err := ParseCSV("too-wide.csv", []byte(fields+"\n"+row+"\n"), Options{}); err == nil || parsed != nil {
			t.Fatalf("accepted %d physical columns", MaxColumns+1)
		}
	}
}

func TestNormalizedClockMetadataDoesNotConsumeNumericCellBudget(t *testing.T) {
	old := maxCells
	maxCells = 60
	defer func() { maxCells = old }()
	var data strings.Builder
	data.WriteString("Time (s),Engine speed (rpm),Coolant temperature (C)\n")
	for i := range 21 {
		if i < 10 {
			fmt.Fprintf(&data, "%.1f", float64(i)*0.1)
		}
		fmt.Fprintf(&data, ",%d,90\n", 1000+i)
	}
	l := mustParse(t, data.String())
	for range 2 {
		if l.Len() != 20 || l.Get(RPM)[19] != 1019 || len(assumedRows(l)) != 10 {
			t.Fatalf("rows %d; RPM %v; assumptions %v", l.Len(), l.Get(RPM), assumedRows(l))
		}
		l = mustParse(t, normalizedClockCSV(t, l))
	}

	// A full source without a clock acquires both a display clock and
	// the provenance column. Neither should displace any of its values.
	maxCells = 64
	data.Reset()
	data.WriteString("Engine speed (rpm),b,c,d,e,f,g,h\n")
	for i := range 8 {
		fmt.Fprintf(&data, "%d,2,3,4,5,6,7,8\n", 1000+i)
	}
	l = mustParse(t, data.String())
	for range 2 {
		l = mustParse(t, normalizedClockCSV(t, l))
		if l.Len() != 8 || l.Get(RPM)[7] != 1007 || len(assumedRows(l)) != 8 {
			t.Fatal("generated clock displaced source readings")
		}
	}
}

func TestNormalizedClockCannotClaimAnOriginalRecordedParameter(t *testing.T) {
	const drive = `{"romId":"0102030405","ssmId":"AABBCC","selection":"explicit","requested":["rpm","speed"],"recorded":["rpm","speed"]}`
	preamble := ssmMarker + "\n" + driveDetailsPrefix + " " + drive + "\n"
	for _, h := range []string{rowTimeColumn, strings.ToLower(rowTimeColumn), "Vehicle speed (km/h)"} {
		input := preamble + "Time (s),Engine speed (rpm)," + h + "\n0,1000,0\n.1,1001,1\n"
		genuine := h == "Vehicle speed (km/h)"
		d, err := ReadDriveDetails(strings.NewReader(input))
		if (err == nil) != genuine || (d != nil) != genuine {
			t.Fatalf("recorded signals for %q: %v, %v", h, d, err)
		}
		_, _, _, err = ReadRecordingHeading(bufio.NewReader(strings.NewReader(input)))
		if (err == nil) != genuine {
			t.Fatalf("original header with %q: %v", h, err)
		}
		l := mustParse(t, input)
		if (l.DriveDetails != nil) != genuine || l.Len() != 2 {
			t.Fatalf("analysis import of %q: drive details %v, rows %d", h, l.DriveDetails, l.Len())
		}
		if !genuine && (len(l.Channels) != 1 || !slices.Equal(l.TimeAssumed, []bool{false, true})) {
			t.Fatalf("metadata in %q affected channels or row flags", h)
		}
	}
}

func TestNormalizedBoundedSourceTimeKeepsClockAndSizing(t *testing.T) {
	const sample = "Time (s),Engine speed (rpm),AEM Lambda Ratio (lambda)\n0,2000,.8\n.125,2000,.8\n,2000,1.2\n.375,2000,.8\n.5,2000,.8\n"
	l := mustParse(t, sample)
	for round := 0; round <= 2; round++ {
		delay := 0.0
		l.WidebandKey, l.WidebandTune, l.ExternalWideband, l.WidebandDelay = ControllerLambda, "test", true, &delay
		q := l.QualifiedWideband("test")
		_, rows := q.EngineRows()
		events := q.WidebandObservations(0, rows)
		if l.TimeEstimated || len(l.TimeAssumed) != 0 || len(events) != 5 ||
			events[1].Assumed || !events[2].Assumed || events[3].Assumed ||
			events[2].Hi != 1.2 || events[2].Time != .25 {
			t.Fatalf("round %d: new source warning changed a timestamp or lost its provenance: %+v", round, events)
		}
		_, _, _, qualified := q.WidebandEvidence(0)
		if !slices.Equal(qualified, []float64{.8, .8, 1.2, .8, .8}) {
			t.Fatalf("round %d: original aligned sizing path changed: %v", round, qualified)
		}
		if round < 2 {
			saved := normalizedClockCSV(t, l)
			if !strings.Contains(saved, "0.250,2000,1.2,I\r\n") || strings.Contains(saved, rowEstimatedSourceMarker) {
				t.Fatalf("round %d: bounded source time has wrong format: %s", round, saved)
			}
			l = mustParse(t, saved)
		}
	}
}

func TestNormalizedSourceClockScopeCannotClearOtherRestrictions(t *testing.T) {
	const head = "Time (s),Engine speed (rpm)," + rowTimeColumn + "\n"
	const data = "0,2000,0\n.125,2000,1\n.125,2000,2\n.25,2000,0\n.375,2000,I\n.5,2000,0\n"
	const marker = rowEstimatedSourceMarker + "\n"
	const estimated = estimatedTimeMarker + "\n"
	const coarse = coarseSourceMarker + "\n"
	unused := fmt.Sprintf("The line %q was not used", rowEstimatedSourceMarker)
	// Missing, duplicate, or conflicting format markers cannot override
	// a legacy filewide estimate, or be mistaken for a verified clock. Like
	// any other line that begins with #, such a marker is then a comment:
	// the file opens as it would without it, and its notes say so.
	for _, invalid := range []struct {
		csv       string
		estimated bool
	}{
		{marker + head + data, false},
		{estimated + marker + marker + head + data, true},
		{estimated + estimated + marker + head + data, true},
		{estimated + marker + coarse + coarse + head + data, true},
		{estimated + marker + "Time (s),Engine speed (rpm)\n0,2000\n.125,2000\n.25,2000\n", true},
	} {
		l := mustParse(t, invalid.csv)
		if l.TimeEstimated != invalid.estimated || l.unverifiedClock != invalid.estimated || !slices.ContainsFunc(l.Warnings, func(w string) bool { return strings.HasPrefix(w, unused) }) {
			t.Fatalf("invalid source clock scope used, or not said: estimated %v, unverified %v, notes %q in %q", l.TimeEstimated, l.unverifiedClock, l.Warnings, invalid.csv)
		}
	}
	// Any other line that begins as a source clock marker is a comment.
	for _, comment := range []string{"# gc8tune source clock: my note\n", "  # gc8tune source clock: row estimates, more\n"} {
		plain := mustParse(t, comment+"Time (s),Engine speed (rpm)\n0,2000\n.1,2000\n.2,2000\n")
		if plain.TimeEstimated || plain.unverifiedClock || !slices.Equal(plain.Time, []float64{0, .1, .2}) {
			t.Fatalf("a comment changed the clock: %v, %v, %v", plain.TimeEstimated, plain.unverifiedClock, plain.Time)
		}
		with, without := mustParse(t, estimated+marker+comment+head+data), mustParse(t, estimated+marker+head+data)
		if with.unverifiedClock != without.unverifiedClock || !slices.Equal(assumedRows(with), assumedRows(without)) || !slices.Equal(with.Warnings, without.Warnings) {
			t.Fatalf("a comment changed a scoped clock: %v, %v, %q", with.unverifiedClock, assumedRows(with), with.Warnings)
		}
	}
	if l := mustParse(t, estimated+marker+head+"0,2000,0\n.125,2000,0\n.25,2000,0\n"); !l.unverifiedClock {
		t.Fatal("row scope cleared the global estimate with no matching row evidence")
	}
	// Even a well-formed scoped export cannot certify the physical unit of
	// its own input. Nor can I turn a legacy assumed row back into a measurement.
	for _, scope := range []string{"", marker} {
		l := mustParse(t, estimated+scope+strings.Replace(head, "Time (s)", "Time", 1)+data)
		if !l.unverifiedClock || !slices.Equal(assumedRows(l), []int{1, 2}) ||
			!l.missingStamps.has(4) || !l.Gap[2] {
			t.Fatalf("scope %q replaced independent clock restrictions: %v, %v", scope, l.TimeAssumed, l.Gap)
		}
	}
}
