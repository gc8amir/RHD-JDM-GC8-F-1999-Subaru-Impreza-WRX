package server

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

func spoolForTest(t *testing.T, root string, start time.Time, params []ssm.Param) *recording {
	t.Helper()
	s, err := newCaptureSpool(root, start, params, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s.file != nil {
			_ = s.file.Close()
		}
		s.release(false)
	})
	return &recording{start: start, params: params, spool: s}
}

func TestDiskRecordingMatchesCanonicalCSV(t *testing.T) {
	root := t.TempDir()
	start := time.Now()
	params := ssm.Params
	r := spoolForTest(t, root, start, params)
	memory := &recording{start: start, params: params, cols: make([][]float64, len(params))}
	vals := make([]float64, len(params))
	for i := 0; i < 4; i++ {
		for j := range vals {
			vals[j] = float64(i*j) / 3
		}
		vals[0] = math.NaN()
		at := start.Add(time.Duration(i) * 123456 * time.Microsecond)
		r.addScan(at, vals)
		memory.addScan(at, vals)
	}
	want, err := recordingLog(memory, "reference.csv")
	if err != nil {
		t.Fatal(err)
	}
	actual, err := os.ReadFile(r.spool.path)
	if err != nil || !bytes.Equal(actual, want) || r.t != nil || r.cols != nil {
		t.Fatalf("durable CSV differs or real rows accumulated in RAM: %v", err)
	}
	sv := &Server{s: newSession(nil)}
	e, saved, note, err := sv.endRecording(r)
	if err != nil || e == nil || saved == "" || note != "" {
		t.Fatalf("end: %v %q %q %v", e, saved, note, err)
	}
	actual, err = os.ReadFile(saved)
	if err != nil || !bytes.Equal(actual, want) || e.Log.SourceSHA != fmt.Sprintf("%x", sha256.Sum256(actual)) {
		t.Fatalf("saved CSV or bound source hash differs: %v", err)
	}
}

func TestLargeDiskRecordingKeepsEveryScan(t *testing.T) {
	root := t.TempDir()
	start := time.Now()
	r := spoolForTest(t, root, start, ssm.Params)
	vals := make([]float64, len(r.params))
	for i := range vals {
		vals[i] = 12345.123456
	}
	const rows = 35_000
	for i := 0; i < rows; i++ {
		vals[0] = float64(i)
		if r.addScan(start.Add(time.Duration(i)*time.Second), vals) {
			t.Fatal(r.spool.fault)
		}
	}
	if r.spool.canOpen() || r.spool.size < captureOpenBytes || r.t != nil || r.cols != nil || r.samples() != rows {
		t.Fatalf("real recorder accumulated rows or incorrect count: %d rows, %d bytes", r.samples(), r.spool.size)
	}
	e, saved, note, err := (&Server{s: newSession(nil)}).endRecording(r)
	if e != nil || err != nil || saved == "" || !strings.Contains(note, "complete CSV") {
		t.Fatalf("unsuitable for automatic analysis: %v, %s, %s, %v", e, saved, note, err)
	}
	f, err := os.Open(saved)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	for i := 0; i < 2; i++ {
		if !scan.Scan() {
			t.Fatal("missing header")
		}
	}
	for i := 0; i < rows; i++ {
		if !scan.Scan() {
			t.Fatalf("missing row %d", i)
		}
		raw := scan.Bytes()
		stamp, rest, found := bytes.Cut(raw, []byte(","))
		value, _, hasMore := bytes.Cut(rest, []byte(","))
		if !found || !hasMore || string(stamp) != strconv.Itoa(i)+".000" || string(value) != strconv.Itoa(i) || bytes.Count(raw, []byte(",")) != len(vals) {
			t.Fatalf("changed row %d", i)
		}
	}
	if scan.Scan() || scan.Err() != nil {
		t.Fatal("unexpected trailing output", scan.Err())
	}
}

func TestConcurrentDiskRecordingNamesCannotCollide(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	sv := &Server{s: newSession(nil)}
	var records []*recording
	for i := 0; i < 3; i++ {
		r := spoolForTest(t, root, now, ssm.Params[:2])
		r.addScan(now, []float64{float64(i), 2})
		records = append(records, r)
	}
	out := make(chan string, len(records))
	for _, r := range records {
		go func() {
			e, saved, _, err := sv.endRecording(r)
			if err != nil || e != nil || saved == "" {
				t.Errorf("single-scan completion: %q %v", saved, err)
			}
			out <- saved
		}()
	}
	seen := map[string]bool{}
	for range records {
		path := <-out
		if seen[path] {
			t.Fatalf("replaced %s", path)
		}
		seen[path] = true
	}
	for i := 0; i < 3; i++ {
		suffix := ""
		if i > 0 {
			suffix = "-" + strconv.Itoa(i+1)
		}
		if !seen[filepath.Join(root, "logs", now.Format("live_20060102-150405")+suffix+".csv")] {
			t.Fatal("missing collision-safe history name")
		}
	}
}

func TestRecoverLiveDiskRowsAfterProcessExit(t *testing.T) {
	const helperEnv = "GC8_TEST_CRASH_SPOOL"
	if root := os.Getenv(helperEnv); root != "" {
		s, err := newCaptureSpool(root, time.Now(), ssm.Params[:2], false)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 3; i++ {
			if err := s.append(float64(i), []float64{float64(i), 2}, false); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.file.WriteString("3.000,10"); err != nil {
			t.Fatal(err)
		}
		// Simulate abrupt termination: no Stop, Close, receipt, or cleanup.
		os.Exit(0)
	}
	root := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestRecoverLiveDiskRowsAfterProcessExit$")
	cmd.Env = append(os.Environ(), helperEnv+"="+root)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	sv, err := New(Config{DataDir: root})
	if err != nil {
		t.Fatal(err)
	}
	defer sv.Close()
	var files []string
	for deadline := time.Now().Add(5 * time.Second); ; {
		files, err = filepath.Glob(filepath.Join(root, "logs", "*-recovered.csv"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("startup did not recover %v", files)
		}
		time.Sleep(10 * time.Millisecond)
	}
	actual, err := os.ReadFile(files[0])
	if err != nil || !bytes.HasSuffix(actual, []byte("0.000,0,2\r\n1.000,1,2\r\n2.000,2,2\r\n")) {
		t.Fatalf("incorrect surviving rows: %q %v", actual, err)
	}
	recoverLiveCaptures(root)
	files, _ = filepath.Glob(filepath.Join(root, "logs", "*.csv"))
	if len(files) != 1 {
		t.Fatalf("duplicate after another restart: %v", files)
	}
}

func TestRecoverSkipsActiveWriterAndRetainsInvalidInterior(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	r := spoolForTest(t, root, now, ssm.Params[:1])
	r.addScan(now, []float64{4})
	recoverLiveCaptures(root)
	if _, err := os.Stat(r.spool.path); err != nil {
		t.Fatal("recovery touched another active writer", err)
	}
	r.addScan(now.Add(time.Second), []float64{5})
	s := r.spool
	if _, err := s.file.WriteString("broken,row\n2.000,6\r\n"); err != nil {
		t.Fatal(err)
	}
	_ = s.file.Close()
	s.file = nil
	s.release(false)
	err := recoverCapture(root, filepath.Base(s.path), s.stem)
	if err == nil || !strings.Contains(err.Error(), "invalid value") {
		t.Fatalf("invalid interior was accepted: %v", err)
	}
	if _, err := os.Stat(s.path); err != nil {
		t.Fatal("damaged capture should remain for inspection", err)
	}
	files, _ := filepath.Glob(filepath.Join(root, "logs", "*.csv"))
	if len(files) != 0 {
		t.Fatal("damaged interior silently published", files)
	}
}

func TestDiskErrorKeepsOnlyCompletePrefix(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	r := spoolForTest(t, root, now, ssm.Params[:1])
	for i := 0; i < 2; i++ {
		r.addScan(now.Add(time.Duration(i)*time.Second), []float64{float64(i)})
	}
	prefix, err := os.ReadFile(r.spool.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.spool.file.WriteString("2.000,"); err != nil {
		t.Fatal(err)
	}
	r.spool.fault = io.ErrShortWrite
	r.addScan(now.Add(3*time.Second), []float64{3})
	l := newLive()
	l.rec = r
	if st := l.status(); st.RecSamples != 2 || st.RecError == "" {
		t.Fatalf("fault hidden: %+v", st)
	}
	e, saved, note, err := (&Server{s: newSession(nil)}).endRecording(r)
	if e != nil || err != nil || !strings.HasSuffix(saved, "-interrupted.csv") || !strings.Contains(note, "2 complete readings") {
		t.Fatalf("incomplete capture presented as complete: %v %s %s %v", e, saved, note, err)
	}
	got, err := os.ReadFile(saved)
	if err != nil || !bytes.Equal(got, prefix) {
		t.Fatalf("torn row survived: %q %v", got, err)
	}
}

func TestRecoverRetriesFailedPublish(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	r := spoolForTest(t, root, now, ssm.Params[:1])
	r.addScan(now, []float64{1})
	block := filepath.Join(root, "logs")
	if err := os.WriteFile(block, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, saved, note, err := (&Server{s: newSession(nil)}).endRecording(r)
	if err != nil || saved != "" || !strings.Contains(note, "recovery journal") {
		t.Fatalf("%s %s %v", saved, note, err)
	}
	if _, err := os.Stat(r.spool.path); err != nil {
		t.Fatal("journal lost after publish failure", err)
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	recoverLiveCaptures(root)
	want := filepath.Join(root, "logs", r.spool.stem+".csv")
	if _, err := os.Stat(want); err != nil {
		t.Fatal("valid receipt not recovered as clean recording", err)
	}
	if _, err := os.Stat(r.spool.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("consumed journal still present", err)
	}
}
