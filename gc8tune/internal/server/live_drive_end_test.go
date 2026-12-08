package server

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// savedDrive waits for the one saved recording of a and returns its path
// and bytes.
func savedDrive(t *testing.T, a *app) (string, []byte) {
	t.Helper()
	var files []string
	if !within(8*time.Second, func() bool {
		files, _ = filepath.Glob(filepath.Join(a.sv.cfg.DataDir, "logs", "live_*.csv"))
		return len(files) == 1
	}) {
		t.Fatalf("saved recordings: %v, want one", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	return files[0], data
}

// endOf reads why the recording in data ended, from its last line.
func endOf(t *testing.T, data []byte) logdata.DriveEnd {
	t.Helper()
	end, err := logdata.ReadDriveEnd(bytes.NewReader(data), int64(len(data)))
	if err != nil || end == nil {
		t.Fatalf("the saved recording does not say why it ended (%v); it ends %q", err, data[max(0, len(data)-300):])
	}
	return *end
}

// rowsOf returns the rows of a saved recording (lines that begin with a
// digit) with the index of its "Scan missed before this row" column.
func rowsOf(t *testing.T, data []byte) ([][]string, int) {
	t.Helper()
	missed := -1
	var rows [][]string
	for _, line := range strings.Split(string(data), "\r\n") {
		if strings.HasPrefix(line, "Time (s),") {
			for i, h := range strings.Split(line, ",") {
				if h == logdata.MissedScanColumn {
					missed = i
				}
			}
		}
		if line != "" && line[0] >= '0' && line[0] <= '9' {
			rows = append(rows, strings.Split(line, ","))
		}
	}
	if missed < 0 || len(rows) == 0 {
		t.Fatalf("no rows or no %q column in %q", logdata.MissedScanColumn, data)
	}
	return rows, missed
}

// A port that stops working ends the link: three readings fail on it and
// the recording that was running is saved. The saved drive says so, with
// the count of the readings that failed after its last row, and its rows
// keep their flags: no row says that a scan was missed before it, as none
// was. The program started again on the same data folder lists the drive
// with why it ended, under Saved recordings and under Drive details. (Codex's
// acceptance on issue 7, 14:30 UTC of 2026-12-07: after a terminal hangup
// neither the details nor the history told the run from a manual stop.)
func TestASavedDriveSaysWhyItEndedAcrossARestart(t *testing.T) {
	ports := &failingPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	connectAndWait(t, a, "COM7")
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.last().gone.Store(true)
	var st linkStatus
	if !within(8*time.Second, func() bool {
		st = linkStatus{}
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "off"
	}) {
		t.Fatalf("the link did not end: %+v", st)
	}
	path, data := savedDrive(t, a)
	end := endOf(t, data)
	if end.Reason != logdata.EndLink || end.Detail != st.Error || end.FailedAfterLastRow != portFaultLimit || end.Fault != "" {
		t.Fatalf("the saved drive says it ended %+v; want the link ending with %q after %d failed readings", end, st.Error, portFaultLimit)
	}
	rows, missed := rowsOf(t, data)
	for i, row := range rows {
		if row[missed] != "0" {
			t.Errorf("row %d of %d says a scan was missed before it: %v", i+1, len(rows), row)
		}
	}
	// The program is started again on the same data folder.
	fresh := newAppWith(t, func(cfg *Config) { cfg.DataDir = a.sv.cfg.DataDir })
	var page recordingPage
	fresh.must("GET", "/api/live/history", nil, &page)
	if len(page.Recordings) != 1 || page.Recordings[0].Name != filepath.Base(path) || page.Recordings[0].Ended == nil ||
		*page.Recordings[0].Ended != end || page.Recordings[0].EndError != "" {
		t.Fatalf("Saved recordings after a restart: %+v; want the drive with %+v", page.Recordings, end)
	}
	var details struct {
		Ended    *logdata.DriveEnd `json:"ended"`
		EndError string            `json:"endError"`
	}
	fresh.must("GET", "/api/live/history/details?name="+url.QueryEscape(filepath.Base(path)), nil, &details)
	if details.Ended == nil || *details.Ended != end || details.EndError != "" {
		t.Fatalf("Drive details after a restart: %+v; want %+v", details, end)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// Each way a recording is ended by hand or by the program is kept as such:
// Stop recording, Disconnect, Connect again (which ends the link that was
// there) and closing the program. None of them had a failed reading.
func TestASavedDriveSaysHowItWasEnded(t *testing.T) {
	for _, c := range []struct {
		name   string
		reason string
		end    func(a *app)
	}{
		{"Stop recording", logdata.EndStop, func(a *app) { a.must("POST", "/api/live/record", map[string]any{"on": false}, nil) }},
		{"Disconnect", logdata.EndDisconnect, func(a *app) { a.must("POST", "/api/live/disconnect", nil, nil) }},
		{"Connect again", logdata.EndConnect, func(a *app) { a.must("POST", "/api/live/connect", map[string]any{"port": "COM7"}, nil) }},
		{"program closed", logdata.EndClose, func(a *app) { a.sv.Close() }},
	} {
		t.Run(c.name, func(t *testing.T) {
			ports := &failingPorts{}
			a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
			connectAndWait(t, a, "COM7")
			a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
			waitForPolls(t, a, 3)
			c.end(a)
			_, data := savedDrive(t, a)
			if end := endOf(t, data); end != (logdata.DriveEnd{Reason: c.reason}) {
				t.Errorf("the saved drive says it ended %+v; want %q with no failed reading", end, c.reason)
			}
			a.sv.Close()
		})
	}
}

// An ECU that stops answering is waited for, and the recording goes on
// without rows. Stopped by hand then, the drive says so, and how many
// readings failed after its last row; none of its rows says that a scan
// was missed before it.
func TestASavedDriveCountsTheReadingsThatFailedAfterItsLastRow(t *testing.T) {
	ports := &failingPorts{}
	a := newAppWith(t, func(cfg *Config) { cfg.OpenPort = ports.open })
	connectAndWait(t, a, "COM7")
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 3)
	ports.last().mute.Store(true)
	var st struct {
		State  string `json:"state"`
		Errors int    `json:"errors"`
	}
	if !within(15*time.Second, func() bool {
		a.must("GET", "/api/live/status", nil, &st)
		return st.State == "silent"
	}) {
		t.Fatalf("the link is %q, not waiting for a silent ECU", st.State)
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, nil)
	a.must("GET", "/api/live/status", nil, &st)
	_, data := savedDrive(t, a)
	end := endOf(t, data)
	if end.Reason != logdata.EndStop || end.FailedAfterLastRow < 3 || end.FailedAfterLastRow > st.Errors {
		t.Fatalf("the saved drive says it ended %+v; want Stop after 3 to %d failed readings", end, st.Errors)
	}
	rows, missed := rowsOf(t, data)
	for i, row := range rows {
		if row[missed] != "0" {
			t.Errorf("row %d of %d says a scan was missed before it: %v", i+1, len(rows), row)
		}
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
}

// A recording whose file stopped taking rows after a write failed says,
// in its last line, why it ended and what the write failed with. The line
// takes the place of what the failed write left after the last row.
func TestAnInterruptedRecordingSaysWhyItsRowsStopped(t *testing.T) {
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
	r.spool.fault = errors.New("made-up fault: the disk is full")
	r.end = &logdata.DriveEnd{Reason: logdata.EndStop}
	_, saved, note, err := (&Server{s: newSession(nil)}).endRecording(r)
	if err != nil || !strings.HasSuffix(saved, "-interrupted.csv") || strings.Contains(note, "could not be written") {
		t.Fatalf("saved %q, note %q, %v", saved, note, err)
	}
	got, err := os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	line, err := logdata.DriveEndLine(logdata.DriveEnd{Reason: logdata.EndStop, Fault: "made-up fault: the disk is full"})
	if err != nil {
		t.Fatal(err)
	}
	if want := append(append([]byte{}, prefix...), line...); !bytes.Equal(got, want) {
		t.Fatalf("the interrupted recording is\n%q\nwant\n%q", got, want)
	}
}

// Where the last line cannot be written, the file ends with its last row,
// nothing of the line is left in it, and the answer says that the file
// does not say why the recording ended. A write that stops short without
// an error counts as one that failed.
func TestARecordingWhoseEndCannotBeWrittenSaysSo(t *testing.T) {
	for _, c := range []struct {
		name, why string
		err       error
	}{
		{"half written, with an error", "no room", errors.New("made-up fault: no room")},
		{"half written, without an error", io.ErrShortWrite.Error(), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			now := time.Now()
			r := spoolForTest(t, root, now, ssm.Params[:1])
			for i := 0; i < 2; i++ {
				r.addScan(now.Add(time.Duration(i)*time.Second), []float64{float64(i)})
			}
			rows, err := os.ReadFile(r.spool.path)
			if err != nil {
				t.Fatal(err)
			}
			old := writeAt
			writeAt = func(f *os.File, b []byte, off int64) (int, error) {
				n, _ := f.WriteAt(b[:len(b)/2], off)
				return n, c.err
			}
			defer func() { writeAt = old }()
			r.end = &logdata.DriveEnd{Reason: logdata.EndStop}
			_, saved, note, err := (&Server{s: newSession(nil)}).endRecording(r)
			if err != nil || saved == "" || strings.HasSuffix(saved, "-interrupted.csv") ||
				!strings.Contains(note, "Why the recording ended could not be written to its file") || !strings.Contains(note, c.why) {
				t.Fatalf("saved %q, note %q, %v", saved, note, err)
			}
			got, err := os.ReadFile(saved)
			if err != nil || !bytes.Equal(got, rows) {
				t.Fatalf("the file is %q (%v); want its rows only, %q", got, err, rows)
			}
		})
	}
}

// journalWithEnd leaves the journal of a recording of n rows as a program
// that stopped leaves it, with tail written after its rows; with receipt,
// the receipt of a recording that was closed is written for exactly those
// bytes. With gap, the recording has the column that marks a lost link.
func journalWithEnd(t *testing.T, root string, rows int, tail string, receipt, gap bool) *captureSpool {
	t.Helper()
	now := time.Now()
	s, err := newCaptureSpool(root, now, ssm.Params[:1], gap)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s.file != nil {
			_ = s.file.Close()
		}
		s.release(false)
	})
	r := &recording{start: now, params: ssm.Params[:1], spool: s}
	for i := 0; i < rows; i++ {
		r.addScan(now.Add(time.Duration(i)*time.Second), []float64{float64(i)})
	}
	if _, err := s.file.WriteString(tail); err != nil {
		t.Fatal(err)
	}
	if receipt {
		if _, err := s.lease.WriteString(strings.Join([]string{strconv.Itoa(int(s.size) + len(tail)), strconv.Itoa(s.rows), ""}, " ") + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.file.Close()
	s.file = nil
	s.release(false)
	return s
}

// A recording whose program stopped after it had written why the
// recording ended is recovered with that line: as the recording it was,
// where the receipt of the closed file names those bytes, and as a
// recovered one otherwise. A line after it, one before any row, one after
// the line on the ports of a lost link that its row should follow, or one
// not in the recorder's form is not what the recorder writes: the journal
// is left for inspection. Half of the line, without its end, is cut off
// with any other torn tail.
func TestRecoveryKeepsTheLineThatSaysWhyARecordingEnded(t *testing.T) {
	line, err := logdata.DriveEndLine(logdata.DriveEnd{Reason: logdata.EndLink, Detail: "made-up", FailedAfterLastRow: 2})
	if err != nil {
		t.Fatal(err)
	}
	ports := logdata.LinkPortsLine(logdata.PortChange{LostOn: "COM7", BackOn: "COM15"})
	for _, c := range []struct {
		name    string
		rows    int
		tail    string
		receipt bool
		gap     bool
		suffix  string // "" for the recording as it was; "refused" where nothing is published
		ends    bool
	}{
		{"closed, receipt written", 2, string(line), true, false, "", true},
		{"line written, no receipt", 2, string(line), false, false, "-recovered", true},
		{"half of the line", 2, string(line[:len(line)/2]), false, false, "-recovered", false},
		{"a row after the line", 2, string(line) + "5.000,5,0\r\n", false, false, "refused", false},
		{"two lines", 2, string(line) + string(line), false, false, "refused", false},
		{"no row before the line", 0, string(line), false, false, "refused", false},
		{"the ports of a lost link before the line", 2, ports + string(line), false, true, "refused", false},
		{"a line not in the recorder's form", 2, "# gc8tune drive ended: {\"reason\":\"stopped\",\"failedAfterLastRow\":0}\r\n", false, false, "refused", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			s := journalWithEnd(t, root, c.rows, c.tail, c.receipt, c.gap)
			err := recoverCapture(root, filepath.Base(s.path), s.stem)
			files, _ := filepath.Glob(filepath.Join(root, "logs", "*.csv"))
			if c.suffix == "refused" {
				if err == nil || len(files) != 0 {
					t.Fatalf("recovered %v (%v); want the journal left for inspection", files, err)
				}
				if _, err := os.Stat(s.path); err != nil {
					t.Fatalf("the journal is gone: %v", err)
				}
				return
			}
			want := filepath.Join(root, "logs", s.stem+c.suffix+".csv")
			if err != nil || len(files) != 1 || files[0] != want {
				t.Fatalf("recovered %v (%v); want %s", files, err, want)
			}
			data, err := os.ReadFile(want)
			if err != nil {
				t.Fatal(err)
			}
			end, err := logdata.ReadDriveEnd(bytes.NewReader(data), int64(len(data)))
			if err != nil || (end != nil) != c.ends {
				t.Fatalf("the recovered file says it ended %+v (%v); want a line: %v", end, err, c.ends)
			}
			if c.ends && (end.Reason != logdata.EndLink || end.FailedAfterLastRow != 2) {
				t.Fatalf("the recovered file says it ended %+v", end)
			}
			if !c.ends && !bytes.HasSuffix(data, []byte("1.000,1,0\r\n")) {
				t.Fatalf("the recovered file does not end with its last row: %q", data)
			}
		})
	}
}

// A failed write leaves part of a row after the last complete one, which
// can hold a line end of its own. The line that says why the recording
// ended takes the place of all of it: a program that stops right after
// writing the line leaves a journal that is recovered with it.
func TestTheLineThatSaysWhyARecordingEndedTakesThePlaceOfATornWrite(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	r := spoolForTest(t, root, now, ssm.Params[:1])
	for i := 0; i < 2; i++ {
		r.addScan(now.Add(time.Duration(i)*time.Second), []float64{float64(i)})
	}
	s := r.spool
	torn := "# gc8tune link lost on \"" + strings.Repeat("x", 120) + "\", back on \"COM15\"\r\n2.0"
	if _, err := s.file.WriteAt([]byte(torn), s.size); err != nil {
		t.Fatal(err)
	}
	if err := s.writeEnd(logdata.DriveEnd{Reason: logdata.EndStop, FailedAfterLastRow: 1, Fault: "made-up fault: no room"}); err != nil {
		t.Fatal(err)
	}
	// The program stops here, before the file is closed.
	_ = s.file.Close()
	s.file = nil
	s.release(false)
	if err := recoverCapture(root, filepath.Base(s.path), s.stem); err != nil {
		t.Fatalf("the journal was not recovered: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "logs", s.stem+"-recovered.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if end := endOf(t, data); end.Reason != logdata.EndStop || end.FailedAfterLastRow != 1 || end.Fault != "made-up fault: no room" {
		t.Fatalf("the recovered file says it ended %+v", end)
	}
	if bytes.Contains(data, []byte("xxx")) {
		t.Fatalf("the recovered file keeps part of the torn write: %q", data)
	}
}

// View rows shows the rows of a saved recording, not the line that says
// why it ended: 50 rows and that line are one page with no more after it,
// and the last page is the same 50 rows. With 51 rows the second page
// holds the last row alone.
func TestViewRowsPassesOverTheLineThatSaysWhyARecordingEnded(t *testing.T) {
	for _, n := range []int{50, 51} {
		root := t.TempDir()
		now := time.Now()
		r := spoolForTest(t, root, now, ssm.Params[:1])
		for i := 0; i < n; i++ {
			r.addScan(now.Add(time.Duration(i)*time.Second), []float64{float64(i)})
		}
		r.end = &logdata.DriveEnd{Reason: logdata.EndLink, Detail: "made-up", FailedAfterLastRow: 4}
		_, saved, _, err := (&Server{s: newSession(nil)}).endRecording(r)
		if err != nil || saved == "" {
			t.Fatalf("%d rows: saved %q, %v", n, saved, err)
		}
		read := func(start int64) recordingRowsPage {
			f, err := os.Open(saved)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			page, err := readRecordingPage(context.Background(), f, start)
			if err != nil {
				t.Fatalf("%d rows, from row %d: %v", n, start, err)
			}
			return page
		}
		first := read(1)
		if len(first.Rows) != 50 || first.HasMore != (n > 50) {
			t.Errorf("%d rows: the first page holds %d rows, more %v", n, len(first.Rows), first.HasMore)
		}
		last := read(0)
		if len(last.Rows) != 50 || last.First != int64(n-49) || last.Rows[49][0] != strconv.Itoa(n-1)+".000" {
			t.Errorf("%d rows: the last page holds %d rows from row %d, the last %v", n, len(last.Rows), last.First, last.Rows[len(last.Rows)-1])
		}
		if n > 50 {
			second := read(51)
			if len(second.Rows) != 1 || second.HasMore || second.Rows[0][0] != "50.000" {
				t.Errorf("%d rows: the second page %+v", n, second)
			}
		}
	}
}

// A recording saved by an earlier version has no such line: Saved
// recordings and Drive details say nothing of why it ended, and give no
// error. A last line that begins as such a line and cannot be read is an
// error of that file alone, and its rows can still be viewed.
func TestADriveSavedWithoutTheLineEndedForAReasonNotKnown(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := "# gc8tune recording source: SSM2\r\nTime (s),Engine Speed (rpm),Scan missed before this row\r\n0.000,800,0\r\n0.250,810,0\r\n"
	odd := old + "# gc8tune drive ended: {\"reason\":\"stopped\",\"failedAfterLastRow\":0}\r\n"
	for name, body := range map[string]string{"live_20261201-100000.csv": old, "live_20261202-100000.csv": odd} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var page recordingPage
	a.must("GET", "/api/live/history", nil, &page)
	if len(page.Recordings) != 2 {
		t.Fatalf("Saved recordings: %+v", page.Recordings)
	}
	for _, f := range page.Recordings {
		switch f.Name {
		case "live_20261201-100000.csv":
			if f.Ended != nil || f.EndError != "" {
				t.Errorf("the drive saved without the line: %+v", f)
			}
		default:
			if f.Ended != nil || !strings.Contains(f.EndError, "unknown reason") {
				t.Errorf("the drive with a line that cannot be read: %+v", f)
			}
		}
	}
	var details map[string]any
	a.must("GET", "/api/live/history/details?name=live_20261201-100000.csv", nil, &details)
	if ended, ok := details["ended"]; !ok || ended != nil || details["endError"] != nil {
		t.Errorf("Drive details of the drive saved without the line: %v", details)
	}
	details = nil
	a.must("GET", "/api/live/history/details?name=live_20261202-100000.csv", nil, &details)
	if why, _ := details["endError"].(string); details["ended"] != nil || !strings.Contains(why, "unknown reason") {
		t.Errorf("Drive details of the drive with a line that cannot be read: %v", details)
	}
	var rows recordingRowsPage
	a.must("GET", "/api/live/history/rows?name=live_20261202-100000.csv&start=1", nil, &rows)
	if len(rows.Rows) != 2 || rows.HasMore {
		t.Errorf("View rows of the drive with a line that cannot be read: %+v", rows)
	}
}
