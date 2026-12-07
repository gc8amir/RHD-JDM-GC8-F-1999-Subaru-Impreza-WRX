package server

import (
	"bytes"
	"encoding/csv"
	"errors"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// One failed acquisition while the link stays open. A delayed successful
// response exercises the same elapsed time without losing a scan.
type missedScanPort struct {
	*ssm.SimECU
	polls    int
	failures int
	slow     bool
	resume   chan struct{}
}

func (p *missedScanPort) Write(b []byte) (int, error) {
	if len(b) > 5 && b[4] == 0xa8 && b[5] == 0 {
		p.polls++
		if p.polls >= 5 && p.polls < 5+p.failures {
			return 0, errors.New("synthetic single-poll failure")
		}
		if p.polls == 5 && p.slow {
			time.Sleep(250 * time.Millisecond)
		}
		if p.polls == 5+p.failures && p.resume != nil {
			<-p.resume
		}
		rpm := 1000.
		if p.polls >= 5 {
			rpm = 3000
		}
		param, _ := ssm.ParamByID("rpm")
		ssm.Encode(p.Mem, param, rpm)
	}
	return p.SimECU.Write(b)
}

func stopScanTestRecording(t *testing.T, a *app, reconnect bool, wantRow int) *logdata.Log {
	t.Helper()
	var stopped recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	data, err := os.ReadFile(stopped.Saved)
	if err != nil {
		t.Fatal(err)
	}
	rd := csv.NewReader(bytes.NewReader(data))
	rd.Comment = '#'
	rows, err := rd.ReadAll()
	if err != nil || len(rows) < 4 {
		t.Fatalf("saved rows=%d err=%v", len(rows), err)
	}
	missed := slices.Index(rows[0], logdata.MissedScanColumn)
	lost := slices.Index(rows[0], logdata.GapColumn)
	if missed < 0 || (lost >= 0) != reconnect {
		t.Fatalf("unexpected marker columns: %v", rows[0])
	}
	for i, row := range rows[1:] {
		flag := "0"
		if i == wantRow {
			flag = "1"
		}
		if row[missed] != flag || (lost >= 0 && row[lost] != "0") {
			t.Fatalf("row %d got %v, want missed=%s without a reconnect", i, row, flag)
		}
	}
	lg, err := logdata.ParseCSV("reopened.csv", data, logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return lg
}

func TestRecordingMarksFirstCompleteScanAfterAcquisitionFailure(t *testing.T) {
	for _, tc := range []struct {
		name            string
		failures        int
		slow, reconnect bool
	}{
		{name: "clean"}, {name: "slow success", slow: true},
		{name: "miss without reconnect", failures: 1},
		{name: "miss with reconnect enabled", failures: 1, reconnect: true},
		{name: "two consecutive misses", failures: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := &missedScanPort{SimECU: ssm.NewSimECU(), failures: tc.failures, slow: tc.slow}
			a := newAppWith(t, func(c *Config) { c.OpenPort = func(string) (ssm.Port, error) { return port, nil } })
			a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "recordOnConnect": true, "reconnect": tc.reconnect}, nil)
			waitForPolls(t, a, 9)
			var live liveStatus
			a.must("GET", "/api/live/status", nil, &live)
			if live.Errors != tc.failures || live.Restored != 0 {
				t.Fatalf("errors=%d restored=%d", live.Errors, live.Restored)
			}
			mark := -1
			if tc.failures > 0 {
				mark = 4
			}
			lg := stopScanTestRecording(t, a, tc.reconnect, mark)
			rpm := lg.Get(logdata.RPM)
			if slices.Index(rpm, 3000) != 4 || rpm[3] != 1000 {
				t.Fatalf("unexpected transition: %v", rpm)
			}
			mid := lg.Shifted(logdata.RPM, (lg.Time[4]-lg.Time[3])/2)[3]
			if tc.failures > 0 && (!lg.Gap[4] || !math.IsNaN(mid)) {
				t.Fatalf("interpolation crossed missed scan: %v", mid)
			}
			if tc.failures == 0 && (lg.Gap[4] || math.Abs(mid-2000) > 0.001 || math.IsNaN(mid)) {
				t.Fatalf("interrupted a complete scan: %v", mid)
			}
		})
	}
}

func TestMissedScanStaysWithItsRecording(t *testing.T) {
	for _, initial := range []bool{false, true} {
		name := "before manual start"
		if initial {
			name = "stopped before next success"
		}
		t.Run(name, func(t *testing.T) {
			resume := make(chan struct{})
			port := &missedScanPort{SimECU: ssm.NewSimECU(), failures: 1, resume: resume}
			a := newAppWith(t, func(c *Config) { c.OpenPort = func(string) (ssm.Port, error) { return port, nil } })
			// Release a blocked synthetic response even if a preceding assertion fails.
			t.Cleanup(func() {
				select {
				case <-resume:
				default:
					close(resume)
				}
			})
			a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"rpm"}, "recordOnConnect": initial}, nil)
			waitAcquisition(t, a, func(s liveStatus) bool { return s.Errors == 1 })
			if initial {
				stopScanTestRecording(t, a, false, -1)
			}
			a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
			close(resume)
			waitForPolls(t, a, 5)
			lg := stopScanTestRecording(t, a, false, -1)
			if lg.Get(logdata.RPM)[0] != 3000 {
				t.Fatalf("new capture included an earlier scan: %v", lg.Get(logdata.RPM))
			}
		})
	}
}
