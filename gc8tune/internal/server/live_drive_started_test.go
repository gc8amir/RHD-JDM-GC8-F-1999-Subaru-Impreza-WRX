package server

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// A recording keeps when it started in the drive line of its file, by the
// computer's clock, with the offset of its time zone and to the
// millisecond (line 19h of WORKLOG.md). Before, only its file name had it,
// as local time without the zone: a file moved to a computer in another
// zone, or made in the hour the clocks go back, could not be placed. The
// name keeps the same local time, and the details of the link the
// recording is made on are left as they are.
func TestARecordingKeepsItsStartWithItsTimeZone(t *testing.T) {
	details := &logdata.DriveDetails{ROMID: "1604680405", SSMID: "A01000", Selection: "explicit",
		Requested: []string{"rpm"}, Recorded: []string{"rpm"}}
	rpm, _ := ssm.ParamByID("rpm")
	for _, c := range []struct {
		start time.Time
		want  string
	}{
		{time.Date(2026, 12, 8, 7, 34, 56, 123456789, time.FixedZone("EST", -5*3600)), "2026-12-08T07:34:56.123-05:00"},
		{time.Date(2026, 12, 8, 21, 34, 56, 0, time.FixedZone("JST", 9*3600)), "2026-12-08T21:34:56.000+09:00"},
		{time.Date(2026, 12, 8, 12, 34, 56, 999999999, time.UTC), "2026-12-08T12:34:56.999Z"},
	} {
		s, err := newCaptureSpoolWithDetails(t.TempDir(), c.start, []ssm.Param{rpm}, false, details)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := s.append(float64(i)/10, []float64{1500}, false, false, logdata.PortChange{}); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.closeRows(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(s.path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := logdata.ReadDriveDetails(bytes.NewReader(data))
		if err != nil || got == nil || got.StartedAt != c.want {
			t.Errorf("started %v: details %+v, %v; want the start %s", c.start, got, err, c.want)
		}
		if name := filepath.Base(s.path); !strings.HasPrefix(name, "live_"+c.start.Format("20060102-150405")+"-") {
			t.Errorf("started %v: file %s does not have the local time in its name", c.start, name)
		}
		if err := s.discard(); err != nil {
			t.Fatal(err)
		}
	}
	if details.StartedAt != "" {
		t.Errorf("starting a recording changed the details of its link: %+v", details)
	}
}

// Each recording on a link keeps its own start, the moment Start recording
// was answered, and Drive details shows it.
func TestEachRecordingOnALinkKeepsItsOwnStart(t *testing.T) {
	ports := &bluetoothPorts{}
	a := newHoldApp(t, ports, 20*time.Second)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "params": []string{"rpm"}}, nil)
	waitForPolls(t, a, 2)
	record := func() (string, time.Time, time.Time) {
		t.Helper()
		before := time.Now()
		a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
		after := time.Now()
		waitForPolls(t, a, 2)
		var saved recordResult
		a.must("POST", "/api/live/record", map[string]any{"on": false}, &saved)
		if saved.Saved == "" {
			t.Fatal("the recording was not saved")
		}
		return saved.Saved, before, after
	}
	var last time.Time
	for i := 0; i < 2; i++ {
		path, before, after := record()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		d, err := logdata.ReadDriveDetails(bytes.NewReader(data))
		if err != nil || d == nil {
			t.Fatalf("recording %d: details %+v, %v", i+1, d, err)
		}
		at, err := time.Parse(time.RFC3339, d.StartedAt)
		if err != nil {
			t.Fatalf("recording %d: start %q: %v", i+1, d.StartedAt, err)
		}
		if at.Before(before.Truncate(time.Millisecond)) || at.After(after) || !at.After(last) {
			t.Errorf("recording %d started at %s; Start recording was asked at %s and answered at %s, the one before started at %s",
				i+1, d.StartedAt, before.Format(time.RFC3339Nano), after.Format(time.RFC3339Nano), last.Format(time.RFC3339Nano))
		}
		if _, off := at.Zone(); off != func() int { _, o := before.Zone(); return o }() {
			t.Errorf("recording %d: start %s is not in the computer's time zone", i+1, d.StartedAt)
		}
		if name := filepath.Base(path); !strings.HasPrefix(name, "live_"+at.In(time.Local).Format("20060102-150405")) {
			t.Errorf("recording %d: file %s and start %s differ", i+1, name, d.StartedAt)
		}
		var shown struct {
			Details struct {
				StartedAt string `json:"startedAt"`
			} `json:"details"`
		}
		a.must("GET", "/api/live/history/details?name="+url.QueryEscape(filepath.Base(path)), nil, &shown)
		if shown.Details.StartedAt != d.StartedAt {
			t.Errorf("recording %d: Drive details are given the start %q, the file has %q", i+1, shown.Details.StartedAt, d.StartedAt)
		}
		last = at
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}
