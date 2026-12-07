package server

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

type drainReceiveFaultPort struct {
	*ssm.SimECU
	timeout                    time.Duration
	armed                      atomic.Bool
	failures, writesAfterFault atomic.Int32
}

func (p *drainReceiveFaultPort) SetReadTimeout(d time.Duration) error {
	p.timeout = d
	return p.SimECU.SetReadTimeout(d)
}

func (p *drainReceiveFaultPort) Read(b []byte) (int, error) {
	if p.armed.Load() && p.timeout == 15*time.Millisecond {
		p.failures.Add(1)
		return 0, errors.New("test serial driver: receive failed")
	}
	return p.SimECU.Read(b)
}

func (p *drainReceiveFaultPort) Write(b []byte) (int, error) {
	if p.failures.Load() > 0 {
		p.writesAfterFault.Add(1)
	}
	return p.SimECU.Write(b)
}

func TestDrainReadFailuresEndOrRestoreARecordedLink(t *testing.T) {
	for _, tc := range []struct {
		name      string
		reconnect bool
	}{{"end", false}, {"restore", true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			rpm, _ := ssm.ParamByID("rpm")
			first := &drainReceiveFaultPort{SimECU: ssm.NewSimECU()}
			first.RealTime = true
			ssm.Encode(first.Mem, rpm, 2000)
			var opens atomic.Int32
			a := newAppWith(t, func(c *Config) {
				c.DataDir = dir
				c.OpenPort = func(string) (ssm.Port, error) {
					if opens.Add(1) == 1 {
						return first, nil
					}
					again := ssm.NewSimECU()
					again.RealTime = true
					ssm.Encode(again.Mem, rpm, 3000)
					return again, nil
				}
			})
			connectFor(t, a, map[string]any{"port": testCarPort, "params": []string{"rpm"}, "recordOnConnect": true, "reconnect": tc.reconnect})
			waitForPolls(t, a, 4)
			first.armed.Store(true)
			var file string
			if tc.reconnect {
				waitAcquisition(t, a, func(s liveStatus) bool { return s.State == "on" && s.Restored == 1 && s.Polls >= 2 })
				file = endDetailDrive(t, a)
			} else {
				s := waitAcquisition(t, a, func(s liveStatus) bool { return s.State == "off" && s.LastRecording != nil })
				if !strings.Contains(s.Error, "3 readings in a row") || !strings.Contains(s.Error, "test serial driver: receive failed") {
					t.Fatalf("driver cause absent from Live: %q", s.Error)
				}
				file = s.LastRecording.Saved
			}
			if first.failures.Load() != 3 || first.writesAfterFault.Load() != 0 {
				t.Fatalf("driver faults %d, writes after first fault %d", first.failures.Load(), first.writesAfterFault.Load())
			}
			files, err := filepath.Glob(filepath.Join(dir, "logs", "*.csv"))
			if err != nil || len(files) != 1 || files[0] != file {
				t.Fatalf("original drive: %v %v", files, err)
			}
			a.sv.Close()
			fresh := newAppWith(t, func(c *Config) { c.DataDir = dir })
			details, rows := downloadedDrive(t, fresh, file)
			if !slices.Equal(details.Recorded, []string{"rpm"}) || !slices.Equal(details.Requested, []string{"rpm"}) {
				t.Fatalf("lost channel evidence: %+v", details)
			}
			miss, link := slices.Index(rows[0], logdata.MissedScanColumn), slices.Index(rows[0], logdata.GapColumn)
			if miss < 0 || (link >= 0) != tc.reconnect {
				t.Fatal(rows[0])
			}
			freshRows, oldRows := 0, 0
			for _, row := range rows[1:] {
				flag := "0"
				switch row[1] {
				case "2000":
					if freshRows > 0 {
						t.Fatal("earlier value after recovery")
					}
					oldRows++
				case "3000":
					if freshRows == 0 {
						flag = "1"
					}
					freshRows++
				default:
					t.Fatalf("unknown RPM: %q", row[1])
				}
				if row[miss] != flag || link >= 0 && row[link] != flag {
					t.Fatalf("unexpected boundary: %v", row)
				}
			}
			if oldRows < 4 || (freshRows > 0) != tc.reconnect {
				t.Fatalf("rows from the two ports: %d, %d", oldRows, freshRows)
			}
		})
	}
}
