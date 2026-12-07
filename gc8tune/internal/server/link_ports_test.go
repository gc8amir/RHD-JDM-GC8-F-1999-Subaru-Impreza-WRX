package server

import (
	"bytes"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

var (
	portsCOM7to15  = logdata.PortChange{LostOn: "COM7", BackOn: "COM15"}
	portsCOM15to19 = logdata.PortChange{LostOn: "COM15", BackOn: "COM19"}
)

// openedLog is the log opened under that name.
func openedLog(a *app, name string) *logdata.Log {
	a.sv.mu.Lock()
	defer a.sv.mu.Unlock()
	for _, e := range a.sv.s.logs {
		if e.Name == name && e.Log != nil {
			return e.Log
		}
	}
	return nil
}

// portLines lists the lines of a saved drive that say on which ports a
// lost link was lost and came back, each with the row after it.
func portLines(t *testing.T, data []byte) []string {
	t.Helper()
	lines := strings.Split(string(data), "\r\n")
	var out []string
	for i, line := range lines {
		if strings.HasPrefix(line, "# gc8tune link lost on ") {
			if i+1 >= len(lines) {
				t.Fatalf("the line %q is the last of the file", line)
			}
			out = append(out, line+"\r\n"+lines[i+1])
		}
	}
	return out
}

// The line on the ports of a lost link is written with the reading after
// it, in the same write, only where that reading is the first after a lost
// link that came back on another port, and never before the first reading.
// A drive saved at Stop, one cut short by a storage fault and one found
// after a crash keep it with its row; a line whose reading never made it
// to the disk goes with the torn reading. Saved rows read as rows, the
// line as what it says.
func TestTheLineOnThePortsOfALostLinkSurvivesTheJournal(t *testing.T) {
	rpm, _ := ssm.ParamByID("rpm")
	write := func(t *testing.T, dir string) *captureSpool {
		t.Helper()
		s, err := newCaptureSpool(dir, time.Now(), []ssm.Param{rpm}, true)
		if err != nil {
			t.Fatal(err)
		}
		for i, step := range []struct {
			lost  bool
			ports logdata.PortChange
		}{
			{true, portsCOM7to15},  // the first reading: no lost link before it
			{false, portsCOM7to15}, // no lost link
			{true, portsCOM7to15},
			{true, logdata.PortChange{LostOn: "COM15", BackOn: "com15"}}, // back on the same port
			{true, portsCOM15to19},
			{false, logdata.PortChange{}},
		} {
			if err := s.append(float64(i), []float64{float64(1000 * (i + 1))}, false, step.lost, step.ports); err != nil {
				t.Fatal(err)
			}
		}
		return s
	}
	wantLines := []string{
		logdata.LinkPortsLine(portsCOM7to15) + "2.000,3000,0,1",
		logdata.LinkPortsLine(portsCOM15to19) + "4.000,5000,0,1",
	}
	// A recording without the column for a lost link has no such line.
	plain, err := newCaptureSpool(t.TempDir(), time.Now(), []ssm.Param{rpm}, false)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := plain.append(float64(i), []float64{1000}, false, true, portsCOM7to15); err != nil {
			t.Fatal(err)
		}
	}
	if data, err := os.ReadFile(plain.path); err != nil || len(portLines(t, data)) != 0 {
		t.Errorf("a recording without the column for a lost link: %v\n%s", err, data)
	}
	_ = plain.discard()
	for _, mode := range []string{"stopped", "storage fault", "crash", "crash after a line on the ports", "crash with the line written alone"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			s := write(t, dir)
			prefix, err := os.ReadFile(s.path)
			if err != nil {
				t.Fatal(err)
			}
			if got := portLines(t, prefix); !reflect.DeepEqual(got, wantLines) {
				t.Fatalf("lines on the ports in the journal: %q, want %q", got, wantLines)
			}
			torn := map[string]string{
				"storage fault":                     "6.000,70",
				"crash":                             "6.000,70",
				"crash after a line on the ports":   logdata.LinkPortsLine(logdata.PortChange{LostOn: "COM19", BackOn: "COM21"}) + "6.000,70",
				"crash with the line written alone": logdata.LinkPortsLine(logdata.PortChange{LostOn: "COM19", BackOn: "COM21"}),
			}[mode]
			if torn != "" {
				if _, err := s.file.WriteString(torn); err != nil {
					t.Fatal(err)
				}
			}
			var saved string
			switch mode {
			case "stopped", "storage fault":
				if mode == "storage fault" {
					s.fault = os.ErrPermission
				}
				sv := &Server{s: newSession(nil)}
				if _, saved, _, err = sv.finishCapture(s, ""); err != nil {
					t.Fatal(err)
				}
			default:
				if err := s.file.Close(); err != nil {
					t.Fatal(err)
				}
				s.file = nil
				s.release(false) // the crashed process no longer owns its OS lease
				if err := recoverCapture(dir, filepath.Base(s.path), s.stem); err != nil {
					t.Fatal(err)
				}
				saved = filepath.Join(dir, "logs", s.stem+"-recovered.csv")
			}
			got, err := os.ReadFile(saved)
			if err != nil || !bytes.Equal(got, prefix) {
				t.Fatalf("saved bytes differ from the complete readings: %v\n%q\n%q", err, got, prefix)
			}
			lg, err := logdata.ParseCSV("drive.csv", got, logdata.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if want := map[int]logdata.PortChange{2: portsCOM7to15, 4: portsCOM15to19}; !reflect.DeepEqual(lg.PortChanges, want) ||
				!reflect.DeepEqual(lg.LinkLosses, map[int]bool{2: true, 3: true, 4: true}) || len(lg.Time) != 6 {
				t.Errorf("read back: ports %v, link losses %v, %d rows", lg.PortChanges, lg.LinkLosses, len(lg.Time))
			}
			for _, start := range []int64{1, 0} {
				page, err := readRecordingPage(context.Background(), bytes.NewReader(got), start)
				if err != nil {
					t.Fatal(err)
				}
				want := []rowPorts{{Row: 3, PortChange: portsCOM7to15}, {Row: 5, PortChange: portsCOM15to19}}
				if len(page.Rows) != 6 || page.First != 1 || !reflect.DeepEqual(page.Ports, want) || page.Rows[2][1] != "3000" || page.Rows[4][1] != "5000" {
					t.Errorf("View rows from %d: first %d, rows %q, ports %+v", start, page.First, page.Rows, page.Ports)
				}
			}
		})
	}
}

// A journal with a line on the ports of a lost link where the program
// never writes one is not taken for a drive: before the first reading,
// before a reading that follows no lost link, twice before one reading, or
// in a recording without the column for a lost link.
func TestAJournalWithALineOnThePortsWhereThereCanBeNoneIsNotRecovered(t *testing.T) {
	rpm, _ := ssm.ParamByID("rpm")
	line := logdata.LinkPortsLine(portsCOM7to15)
	for _, c := range []struct {
		name     string
		gap      bool
		readings int
		tail     string
	}{
		{"before the first reading", true, 0, line + "0.000,1000,0,1\r\n"},
		{"before a reading that follows no lost link", true, 2, line + "2.000,3000,0,0\r\n"},
		{"twice before one reading", true, 2, line + line + "2.000,3000,0,1\r\n"},
		{"without the column for a lost link", false, 2, line + "2.000,3000,1\r\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			s, err := newCaptureSpool(dir, time.Now(), []ssm.Param{rpm}, c.gap)
			if err != nil {
				t.Fatal(err)
			}
			for i := 0; i < c.readings; i++ {
				if err := s.append(float64(i), []float64{1000}, false, false, logdata.PortChange{}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.file.WriteString(c.tail); err != nil {
				t.Fatal(err)
			}
			if err := s.file.Close(); err != nil {
				t.Fatal(err)
			}
			s.file = nil
			s.release(false)
			if err := recoverCapture(dir, filepath.Base(s.path), s.stem); err == nil {
				t.Error("the journal was taken for a drive")
			}
			if _, err := os.Stat(s.path); err != nil {
				t.Errorf("the journal is gone: %v", err)
			}
			if names, _ := filepath.Glob(filepath.Join(dir, "logs", "*")); len(names) != 0 {
				t.Errorf("saved: %v", names)
			}
		})
	}
}

// A recording put together in memory and saved at its end keeps the ports
// of its lost links as a drive on disk does.
func TestARecordingKeptInMemoryKeepsThePortsOfItsLostLinks(t *testing.T) {
	rpm, _ := ssm.ParamByID("rpm")
	r := &recording{start: time.Now(), params: []ssm.Param{rpm},
		t:    []float64{0, 0.5, 1.5, 2, 3, 3.5, 4.5},
		cols: [][]float64{{1000, 1000, 2000, 2000, 2500, 2700, 3000}},
		outages: []outage{
			{From: 0.6, To: 1.5, Row: 2, Port: "COM15", LostOn: "COM7"},
			{From: 2.1, To: 3, Row: 4, LostOn: "COM15"},                  // back on the port it was on
			{From: 3.1, To: 3.5, Row: 5, Port: "com15", LostOn: "COM15"}, // the same port by another name
			{From: 3.6, To: 4.5, Row: 6, Port: "COM19", LostOn: "COM15"},
		}}
	want := map[int]logdata.PortChange{2: portsCOM7to15, 6: portsCOM15to19}
	check := func(what string, data []byte) {
		t.Helper()
		lg, err := logdata.ParseCSV("kept.csv", data, logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(lg.PortChanges, want) || !reflect.DeepEqual(lg.LinkLosses, map[int]bool{2: true, 4: true, 5: true, 6: true}) {
			t.Errorf("%s: ports %v, link losses %v", what, lg.PortChanges, lg.LinkLosses)
		}
		if n := len(portLines(t, data)); n != 2 {
			t.Errorf("%s: %d line(s) on the ports, want 2", what, n)
		}
	}
	data, err := recordingLog(r, "kept.csv")
	if err != nil {
		t.Fatal(err)
	}
	check("in this tool's layout", data)
	sv := &Server{s: newSession(nil), cfg: Config{DataDir: t.TempDir()}}
	_, saved, _, err := sv.endRecording(r)
	if err != nil || saved == "" {
		t.Fatalf("saved %q: %v", saved, err)
	}
	data, err = os.ReadFile(saved)
	if err != nil {
		t.Fatal(err)
	}
	check("saved", data)
}

// Codex's case of 19:25 UTC (issue 7): adapter A moves from COM7 to COM15
// and then to COM19 while a drive is recorded. The drive keeps every
// reading, both gaps, and before the first reading after each gap a line
// that names the port the link was lost on and the port it came back on,
// and nothing else of the device. The program, started again, offers the
// same file and shows the lines in View rows; the file, opened as a log,
// says on which ports.
func TestADriveWhoseLinkMovesTwiceKeepsThePortOfEveryStretch(t *testing.T) {
	A := newAdapter(deviceA, 1000)
	b := newBench()
	b.at["COM7"] = A
	a := newBenchApp(t, b, 20*time.Second)
	recordOnA(t, a)
	move := func(from, to string, rpm int64, restored int) {
		t.Helper()
		A.rpm.Store(rpm * 4)
		b.set(func(b *bench) {
			delete(b.at, from)
			b.at[to] = A
		})
		A.last().gone.Store(true)
		back := waitHold(t, a, 6*time.Second, "the link back on "+to, func(s holdStatus) bool { return s.State == "on" && s.Restored == restored })
		if back.Port != to || !back.Recording {
			t.Fatalf("status once the link is back: %+v", back)
		}
		waitForPolls(t, a, 3)
	}
	move("COM7", "COM15", 2000, 1)
	move("COM15", "COM19", 3000, 2)
	var stopped struct {
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &stopped)
	if stopped.Saved == "" {
		t.Fatal("the recording was not saved")
	}
	name := filepath.Base(stopped.Saved)
	data, err := os.ReadFile(stopped.Saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{deviceA, strings.ToLower(deviceA), strings.ReplaceAll(deviceA, ":", ""), "AA:BB"} {
		if bytes.Contains(data, []byte(address)) {
			t.Errorf("the saved drive holds the device address %q", address)
		}
	}
	_, rows := downloadedDrive(t, a, stopped.Saved)
	if rows[0][1] != "Engine speed (rpm)" || rows[0][len(rows[0])-1] != logdata.GapColumn {
		t.Fatalf("heading: %q", rows[0])
	}
	readings := rows[1:]
	// count is how many readings of each stretch, and where the gaps are.
	count := map[string]int{}
	var gaps []int
	for i, row := range readings {
		count[row[1]]++
		if row[len(row)-1] == "1" {
			gaps = append(gaps, i+1)
		}
		if i > 0 && row[1] < readings[i-1][1] {
			t.Errorf("row %d: %v after %v", i+1, row, readings[i-1])
		}
	}
	if len(count) != 3 || count["1000"] < 3 || count["2000"] < 3 || count["3000"] < 3 || len(gaps) != 2 {
		t.Fatalf("readings by engine speed %v, gaps before rows %v", count, gaps)
	}
	if readings[gaps[0]-1][1] != "2000" || readings[gaps[0]-2][1] != "1000" || readings[gaps[1]-1][1] != "3000" || readings[gaps[1]-2][1] != "2000" {
		t.Errorf("the gaps are not where the port changed: rows %v of %v", gaps, readings)
	}
	lines := portLines(t, data)
	if len(lines) != 2 || !strings.HasPrefix(lines[0], logdata.LinkPortsLine(portsCOM7to15)) || !strings.HasPrefix(lines[1], logdata.LinkPortsLine(portsCOM15to19)) ||
		!strings.Contains(lines[0], ","+readings[gaps[0]-1][1]+",") || !strings.Contains(lines[1], ","+readings[gaps[1]-1][1]+",") {
		t.Errorf("lines on the ports with their rows: %q", lines)
	}
	notes := []string{"lost on COM7 and back on COM15 before the reading at", "lost on COM15 and back on COM19 before the reading at"}
	for _, note := range notes {
		if !hasNote(logWarnings(a, name), note) {
			t.Errorf("notes of the saved drive: %q; want one with %q", logWarnings(a, name), note)
		}
	}

	// The program is started again on the same folder.
	dir := a.sv.cfg.DataDir
	a.sv.Close()
	again := newAppWith(t, func(cfg *Config) { cfg.DataDir = dir })
	if disk, err := os.ReadFile(stopped.Saved); err != nil || !bytes.Equal(disk, data) {
		t.Fatalf("the saved drive changed: %v", err)
	}
	downloadedDrive(t, again, stopped.Saved)
	var page recordingRowsPage
	again.must("GET", "/api/live/history/rows?name="+url.QueryEscape(name)+"&start=1", nil, &page)
	wantPorts := []rowPorts{{Row: int64(gaps[0]), PortChange: portsCOM7to15}, {Row: int64(gaps[1]), PortChange: portsCOM15to19}}
	if len(page.Rows) != len(readings) || page.HasMore || !reflect.DeepEqual(page.Ports, wantPorts) || !reflect.DeepEqual(page.Rows, readings) {
		t.Errorf("View rows after a restart: %d rows (more: %v), ports %+v; want %d rows, ports %+v", len(page.Rows), page.HasMore, page.Ports, len(readings), wantPorts)
	}

	// The file, opened as a log.
	again.mustUploadAs("/api/logs", "imported.csv", data)
	lg := openedLog(again, "imported.csv")
	if lg == nil {
		t.Fatal("the file was not opened")
	}
	want := map[int]logdata.PortChange{gaps[0] - 1: portsCOM7to15, gaps[1] - 1: portsCOM15to19}
	if len(lg.Time) != len(readings) || !reflect.DeepEqual(lg.PortChanges, want) || !reflect.DeepEqual(lg.LinkLosses, map[int]bool{gaps[0] - 1: true, gaps[1] - 1: true}) {
		t.Errorf("opened as a log: %d rows, ports %v, link losses %v", len(lg.Time), lg.PortChanges, lg.LinkLosses)
	}
	for _, note := range notes {
		if !hasNote(lg.Warnings, note) {
			t.Errorf("notes of the opened file: %q; want one with %q", lg.Warnings, note)
		}
	}
}
