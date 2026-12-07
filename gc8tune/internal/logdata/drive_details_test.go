package logdata

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestOriginalRecordingDriveDetailsRoundTrip(t *testing.T) {
	d := &DriveDetails{
		ROMID: "0A1B2C3D4E", SSMID: "FF0011", Selection: "explicit",
		Requested: []string{"out,side\n# fake", "rpm"}, Recorded: []string{"rpm"},
	}
	l := &Log{SSMRecording: true, DriveDetails: d}
	l.Add(&Channel{Name: "Engine speed", Key: RPM, Units: "rpm"})
	var b bytes.Buffer
	if err := WriteCSVHeading(&b, l, true); err != nil {
		t.Fatal(err)
	}
	heading := b.String()
	if strings.Count(heading, "\r\n") != 3 || !strings.HasPrefix(heading, ssmMarker+"\r\n"+driveDetailsPrefix+" ") {
		t.Fatal("native recording does not have a one-line drive description between the source and column headings")
	}
	b.WriteString("0.000,1500,0\r\n0.100,1503,0\r\n")
	for _, name := range []string{"original", "utf8-bom-lf"} {
		t.Run(name, func(t *testing.T) {
			data := b.Bytes()
			if name == "utf8-bom-lf" {
				data = append([]byte{0xef, 0xbb, 0xbf}, bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))...)
			}
			// A large history file only needs its prefix read for these details.
			source := io.MultiReader(bytes.NewReader(data), strings.NewReader(strings.Repeat("0,0,0\n", 3000)))
			limit := &io.LimitedReader{R: source, N: 8192}
			got, err := ReadDriveDetails(limit)
			if err != nil || !reflect.DeepEqual(got, d) || limit.N == 0 {
				t.Fatalf("history details %+v, err %v, remaining read budget %d", got, err, limit.N)
			}
			parsed, err := ParseCSV("drive.csv", data, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(parsed.DriveDetails, d) || !parsed.SSMRecording || parsed.Len() != 2 ||
				!reflect.DeepEqual(parsed.Get(RPM), []float64{1500, 1503}) || parsed.Has(Lambda) {
				t.Fatal("import changed the metadata, signal values or evidence source")
			}
			var normalized bytes.Buffer
			if err := WriteCSV(&normalized, parsed); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(normalized.Bytes(), []byte(driveDetailsPrefix)) {
				t.Fatal("a transformed export claims the original acquisition's column layout")
			}
		})
	}
}

func TestMissingAndMalformedRecordingDriveDetails(t *testing.T) {
	const headings = "Time (s),Engine speed (rpm)\n"
	for _, input := range []string{headings, ssmMarker + "\r\n" + headings, ""} {
		d, err := ReadDriveDetails(strings.NewReader(input))
		if err != nil || d != nil {
			t.Fatalf("invented details for an older file: %+v %v", d, err)
		}
	}
	const valid = `{"romId":"0102030405","ssmId":"AABBCC","selection":"explicit","requested":["rpm"],"recorded":["rpm"]}`
	for _, tc := range []struct{ name, payload string }{
		{"invalid-json", "{"}, {"missing-fields", "{}"},
		{"invalid-identity", strings.Replace(valid, "0102030405", "other", 1)},
		{"columns", strings.Replace(valid, `"recorded":["rpm"]`, `"recorded":["rpm","maf"]`, 1)},
		{"duplicate-details", valid + "\n" + driveDetailsPrefix + " " + valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte(ssmMarker + "\n" + driveDetailsPrefix + " " + tc.payload + "\n" + headings + "0,1000\n1,1001\n")
			d, err := ReadDriveDetails(bytes.NewReader(data))
			if err == nil || d != nil {
				t.Fatal("malformed metadata accepted")
			}
			parsed, err := ParseCSV("import.csv", data, Options{})
			if err != nil || parsed.DriveDetails != nil || !parsed.SSMRecording || parsed.Len() != 2 ||
				!strings.Contains(strings.Join(parsed.Warnings, "\n"), "drive details could not be read") {
				t.Fatalf("bad details must be reported without losing the imported rows: %v", err)
			}
		})
	}
}

func TestDriveDetailsMatchOnlySignalColumns(t *testing.T) {
	const description = `{"romId":"0102030405","ssmId":"AABBCC","selection":"explicit","requested":["rpm"],"recorded":["rpm"]}`
	const rpm = "Engine speed (rpm)"
	for _, tc := range []struct {
		columns string
		valid   bool
	}{
		{rpm, true},
		{rpm + "," + GapColumn, true},
		{rpm + "," + MissedScanColumn, true},
		{rpm + "," + MissedScanColumn + "," + GapColumn, true},
		{rpm + "," + GapColumn + "," + MissedScanColumn, false},
		{rpm + "," + MissedScanColumn + "," + MissedScanColumn, false},
		{MissedScanColumn + "," + GapColumn, false},
		{BoundaryColumn, false},
		{rpm + ",Other signal," + MissedScanColumn + "," + GapColumn, false},
	} {
		t.Run(tc.columns, func(t *testing.T) {
			header := ssmMarker + "\n" + driveDetailsPrefix + " " + description + "\nTime (s)," + tc.columns + "\n"
			details, err := ReadDriveDetails(strings.NewReader(header))
			if tc.valid {
				if err != nil || details == nil || !reflect.DeepEqual(details.Recorded, []string{"rpm"}) {
					t.Fatalf("valid original recording lost its RPM attribution: %+v, %v", details, err)
				}
			} else if err == nil || details != nil {
				t.Fatalf("invalid header accepted: %+v, %v", details, err)
			}
		})
	}
}

func TestDriveDetailsCannotMapSensorEvidence(t *testing.T) {
	// A same-width imported file can claim any IDs. Only its actual channel
	// names, units, independent sensor verification and data qualify evidence.
	const raw = "# gc8tune recording source: SSM2\n" +
		"# gc8tune drive: {\"romId\":\"0102030405\",\"ssmId\":\"AABBCC\",\"selection\":\"explicit\",\"requested\":[\"wideband\"],\"recorded\":[\"wideband\"]}\n" +
		"Time (s),Engine speed (rpm)\n0,1000\n1,1100\n"
	l, err := ParseCSV("renamed.csv", []byte(raw), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.DriveDetails == nil || l.DriveDetails.Recorded[0] != "wideband" ||
		l.Has(Lambda) || l.ExternalWideband || !reflect.DeepEqual(l.Get(RPM), []float64{1000, 1100}) {
		t.Fatal("embedded claims affected the meaning of the physical sensor channel")
	}
}
