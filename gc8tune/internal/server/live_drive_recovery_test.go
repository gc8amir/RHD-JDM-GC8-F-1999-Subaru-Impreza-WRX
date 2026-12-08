package server

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

func TestDriveDetailsSurviveInterruptedJournalAndNormalSave(t *testing.T) {
	details := &logdata.DriveDetails{ROMID: "0102030405", SSMID: "AABBCC", Selection: "explicit",
		Requested: []string{"future", "rpm"}, Recorded: []string{"rpm"}}
	rpm, _ := ssm.ParamByID("rpm")
	for _, mode := range []string{"stopped", "crash", "storage-fault"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			start := time.Now()
			s, err := newCaptureSpoolWithDetails(dir, start, []ssm.Param{rpm}, true, details)
			if err != nil {
				t.Fatal(err)
			}
			// The file keeps the details of the link with the start of
			// this recording; the link's own details are left as they
			// are, for the next recording on it.
			want := *details
			want.StartedAt = start.Format(startedAtLayout)
			if details.StartedAt != "" {
				t.Fatalf("starting a recording changed the details of its link: %+v", details)
			}
			for i := 0; i < 3; i++ {
				if err := s.append(float64(i), []float64{float64(1000 + i)}, i == 1, i == 2, logdata.PortChange{}); err != nil {
					t.Fatal(err)
				}
			}
			prefix, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			var saved string
			if mode == "crash" {
				if _, err := s.file.WriteString("3.000,19"); err != nil {
					t.Fatal(err)
				}
				if err := s.file.Close(); err != nil {
					t.Fatal(err)
				}
				s.file = nil
				s.release(false) // the crashed process no longer owns its OS lease
				if err := recoverCapture(dir, filepath.Base(s.path), s.stem); err != nil {
					t.Fatal(err)
				}
				saved = filepath.Join(dir, "logs", s.stem+"-recovered.csv")
			} else {
				if mode == "storage-fault" {
					if _, err := s.file.WriteString("3.000,19"); err != nil {
						t.Fatal(err)
					}
					s.fault = os.ErrPermission
				}
				sv := &Server{s: newSession(nil)}
				var entry *logEntry
				entry, saved, _, err = sv.finishCapture(s, "")
				if err != nil {
					t.Fatal(err)
				}
				if mode == "stopped" && (entry == nil || !reflect.DeepEqual(entry.Log.DriveDetails, &want)) {
					t.Fatal("auto-opened drive lost the snapshot")
				}
				if mode == "storage-fault" && (entry != nil || !strings.HasSuffix(saved, "-interrupted.csv")) {
					t.Fatal("storage fault lost its interrupted disposition")
				}
			}
			got, err := os.ReadFile(saved)
			if err != nil || !bytes.Equal(got, prefix) {
				t.Fatalf("saved bytes differ from the complete prefix: %v", err)
			}
			reopened, err := logdata.ReadDriveDetails(bytes.NewReader(got))
			if err != nil || !reflect.DeepEqual(reopened, &want) {
				t.Fatalf("saved metadata %+v, err %v", reopened, err)
			}
			parsed, err := logdata.ParseCSV("drive.csv", got, logdata.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(parsed.MissedScans, map[int]bool{1: true}) || !reflect.DeepEqual(parsed.LinkLosses, map[int]bool{2: true}) {
				t.Fatalf("saved marker rows: missed scans %v, link losses %v", parsed.MissedScans, parsed.LinkLosses)
			}
		})
	}
}

func TestDriveDetailsMustMatchPlanOrder(t *testing.T) {
	details := &logdata.DriveDetails{ROMID: "0102030405", SSMID: "AABBCC", Selection: "standard",
		Requested: []string{"rpm", "maf"}, Recorded: []string{"maf", "rpm"}}
	_, err := newCaptureSpoolWithDetails(t.TempDir(), time.Now(), ssm.Params[:2], false, details)
	if err == nil {
		t.Fatal("recorder accepted a parameter list that did not match the physical column order")
	}
}
