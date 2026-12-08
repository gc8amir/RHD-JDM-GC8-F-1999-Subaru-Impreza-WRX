package logdata

import (
	"bytes"
	"strings"
	"testing"
)

// A recording keeps when it started in its drive details (line 19h of
// WORKLOG.md): before, only its file name had it, as local time without
// the time zone. The start is read back as written; one that is not a time
// in RFC 3339 is refused when it is written, and makes the details of a
// file unreadable, with a warning, when it is read.
func TestDriveDetailsKeepWhenTheRecordingStarted(t *testing.T) {
	heading := func(started string) ([]byte, error) {
		d := &DriveDetails{ROMID: "1604680405", SSMID: "A01000", Selection: "standard",
			Requested: []string{"rpm", "maf_v"}, Recorded: []string{"rpm"}, StartedAt: started}
		l := &Log{SSMRecording: true, DriveDetails: d}
		l.Add(&Channel{Name: "Engine speed", Key: RPM, Units: "rpm"})
		var b bytes.Buffer
		err := WriteCSVHeading(&b, l, true)
		b.WriteString("0.000,1500,0\r\n0.100,1503,0\r\n")
		return b.Bytes(), err
	}
	for _, at := range []string{"2026-12-08T07:34:56.123-05:00", "2026-12-08T12:34:56.123Z", "2026-12-08T21:34:56+09:00"} {
		data, err := heading(at)
		if err != nil {
			t.Fatalf("%s: %v", at, err)
		}
		if !bytes.Contains(data, []byte(`"startedAt":"`+at+`"`)) {
			t.Errorf("%s: the drive line does not keep the start as written: %q", at, data)
		}
		got, err := ReadDriveDetails(bytes.NewReader(data))
		if err != nil || got == nil || got.StartedAt != at {
			t.Errorf("%s: read back %+v, %v", at, got, err)
		}
		lg, err := ParseCSV("drive.csv", data, Options{})
		if err != nil {
			t.Fatalf("%s: %v", at, err)
		}
		if lg.DriveDetails == nil || lg.DriveDetails.StartedAt != at {
			t.Errorf("%s: opened log has details %+v", at, lg.DriveDetails)
		}
	}
	// Without a start (recordings made before it was kept), nothing is
	// written for it and nothing is missed.
	data, err := heading("")
	if err != nil || bytes.Contains(data, []byte("startedAt")) {
		t.Fatalf("details without a start: %q, %v", data, err)
	}
	if got, err := ReadDriveDetails(bytes.NewReader(data)); err != nil || got == nil || got.StartedAt != "" {
		t.Errorf("details without a start read back as %+v, %v", got, err)
	}
	for _, bad := range []string{"yesterday", "2026-12-08 07:34:56", "2026-12-08T07:34:56"} {
		if _, err := heading(bad); err == nil || !strings.Contains(err.Error(), "invalid start time") {
			t.Errorf("start %q was written: %v", bad, err)
		}
		good, _ := heading("2026-12-08T07:34:56.123-05:00")
		data := bytes.Replace(good, []byte("2026-12-08T07:34:56.123-05:00"), []byte(bad), 1)
		if got, err := ReadDriveDetails(bytes.NewReader(data)); err == nil || got != nil {
			t.Errorf("start %q was read: %+v, %v", bad, got, err)
		}
		lg, err := ParseCSV("drive.csv", data, Options{})
		if err != nil {
			t.Fatalf("start %q: %v", bad, err)
		}
		if lg.DriveDetails != nil || !hasWarning(lg, "The saved drive details could not be read: ") || lg.Len() != 2 {
			t.Errorf("start %q: opened with details %+v, warnings %q", bad, lg.DriveDetails, lg.Warnings)
		}
	}
}
