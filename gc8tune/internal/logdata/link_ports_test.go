package logdata

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

// The line on the ports of a lost link reads back what was written, with
// any port name, with or without its line end; any other line, and one
// that names no port or one port twice, is no such line.
func TestALineOnThePortsOfALostLinkReadsBackWhatWasWritten(t *testing.T) {
	for _, c := range []PortChange{
		{LostOn: "COM7", BackOn: "COM15"},
		{LostOn: "COM15", BackOn: "COM19"},
		{LostOn: `COM"7`, BackOn: "COM,15"},
		{LostOn: "COM\r\n7", BackOn: `\\.\COM15`},
	} {
		line := LinkPortsLine(c)
		if !strings.HasPrefix(line, "# gc8tune link lost on ") || !strings.HasSuffix(line, "\r\n") || strings.Count(line, "\n") != 1 {
			t.Errorf("%+v: the line %q is not one line of this tool's layout", c, line)
		}
		for _, form := range []string{line, strings.TrimSuffix(line, "\r\n"), strings.TrimSuffix(line, "\r\n") + "\n"} {
			got, ok := LinkPorts([]byte(form))
			if !ok || got != c {
				t.Errorf("%q read as %+v, %v; want %+v", form, got, ok, c)
			}
		}
	}
	if got := LinkPortsLine(PortChange{LostOn: "COM7", BackOn: "COM15"}); got != "# gc8tune link lost on \"COM7\", back on \"COM15\"\r\n" {
		t.Errorf("the line: %q", got)
	}
	for _, line := range []string{
		"# gc8tune link lost on \"COM7\", back on \"com7\"\r\n",
		"# gc8tune link lost on \"COM7\", back on \"COM7\"",
		"# gc8tune link lost on \"\", back on \"COM15\"",
		"# gc8tune link lost on \"COM7\", back on \"\"",
		"# gc8tune link lost on 'C', back on \"COM15\"",
		"# gc8tune link lost on `COM7`, back on \"COM15\"",
		"# gc8tune link lost on \"COM7\", back on `COM15`",
		"# gc8tune link lost on \"COM7\" back on \"COM15\"",
		"# gc8tune link lost on \"COM7\", back on \"COM15\" and more",
		"# gc8tune link lost on \"COM7\", back on \"COM15",
		"# gc8tune link lost on COM7, back on COM15",
		"# gc8tune link back on \"COM15\"",
		" # gc8tune link lost on \"COM7\", back on \"COM15\"",
		"# a comment",
		"1.500,2000,1",
		"",
	} {
		if got, ok := LinkPorts([]byte(line)); ok {
			t.Errorf("%q read as %+v", line, got)
		}
	}
}

const portsHeading = "Time (s),Engine speed (rpm),Link lost before this row\r\n"

func portsLine(lostOn, backOn string) string {
	return LinkPortsLine(PortChange{LostOn: lostOn, BackOn: backOn})
}

// A line on the ports of a lost link is kept with the row after it, where
// the link-lost column marks that row; before any other row, and where a
// row the program skips comes between, it says nothing. The notes say
// where and on which ports, and the program's own layout writes the lines
// again before the same rows.
func TestTheLineOnThePortsOfALostLinkIsKeptWithTheRowAfterIt(t *testing.T) {
	file := portsHeading +
		portsLine("COM1", "COM2") + // before the first row
		"0.000,1000,0\r\n" +
		"0.500,1000,0\r\n" +
		portsLine("COM7", "COM15") +
		"1.500,2000,1\r\n" + // row 2
		portsLine("COM3", "COM4") +
		"2.000,2000,0\r\n" + // no lost link before it
		"# gc8tune link lost on \"COM15\", back on \"COM15\"\r\n" +
		"3.000,2500,1\r\n" + // row 4: a lost link, back on the same port
		portsLine("COM15", "COM19") +
		"not,a row,of,this file\r\n" + // skipped
		"4.000,3000,1\r\n" + // row 5
		portsLine("COM15", "COM19") +
		"5.000,3000,1\r\n" + // row 6
		"5.500,3000,0\r\n" +
		portsLine("COM19", "COM20") // after the last row
	lg, err := ParseCSV("drive.csv", []byte(file), Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]PortChange{2: {LostOn: "COM7", BackOn: "COM15"}, 6: {LostOn: "COM15", BackOn: "COM19"}}
	if !reflect.DeepEqual(lg.PortChanges, want) {
		t.Errorf("ports kept: %v, want %v", lg.PortChanges, want)
	}
	if !reflect.DeepEqual(lg.LinkLosses, map[int]bool{2: true, 4: true, 5: true, 6: true}) || len(lg.Time) != 8 {
		t.Errorf("link losses %v in %d rows", lg.LinkLosses, len(lg.Time))
	}
	note := `at 2 of the places the column "Link lost before this row" marks, the file says that the link came back on another port than the one it was lost on: lost on COM7 and back on COM15 before the reading at 1.5 s; lost on COM15 and back on COM19 before the reading at 5.0 s`
	found := 0
	for _, w := range lg.Warnings {
		if w == note {
			found++
		}
		if strings.Contains(w, "COM1 ") || strings.Contains(w, "COM2") || strings.Contains(w, "COM3") || strings.Contains(w, "COM20") {
			t.Errorf("a note names a port the file names before no lost link: %q", w)
		}
	}
	if found != 1 {
		t.Errorf("notes %q; want once %q", lg.Warnings, note)
	}

	var out bytes.Buffer
	if err := WriteCSV(&out, lg); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\r\n"), "\r\n")
	var ports []string
	for i, line := range lines {
		if strings.HasPrefix(line, "# gc8tune link lost on ") {
			if i+1 >= len(lines) || !strings.HasSuffix(lines[i+1], ",1") {
				t.Errorf("written line %q is not before a row after a lost link", line)
			}
			ports = append(ports, line+"\r\n"+lines[i+1])
		}
	}
	wantPorts := []string{portsLine("COM7", "COM15") + "1.500,2000,1", portsLine("COM15", "COM19") + "5.000,3000,1"}
	if !reflect.DeepEqual(ports, wantPorts) {
		t.Errorf("written lines and their rows: %q, want %q", ports, wantPorts)
	}
	// An entry for a row after no lost link is not written.
	stray := *lg
	stray.PortChanges = map[int]PortChange{3: {LostOn: "COM3", BackOn: "COM4"}}
	var none bytes.Buffer
	if err := WriteCSV(&none, &stray); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(none.String(), "# gc8tune link lost on ") {
		t.Errorf("a line on the ports before a row after no lost link:\n%s", none.String())
	}
	again, err := ParseCSV("again.csv", out.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.PortChanges, want) || !reflect.DeepEqual(again.LinkLosses, lg.LinkLosses) {
		t.Errorf("read again: ports %v, link losses %v", again.PortChanges, again.LinkLosses)
	}
}

// Rows without an engine reading are left out of the analysis. A lost
// link among them is a lost link before the next row that is kept, and of
// their ports the first lost on and the last back on are those of the
// rows on either side: where that is one port, nothing is kept.
func TestRowsLeftOutKeepThePortsOfTheLinksLostAmongThem(t *testing.T) {
	file := portsHeading +
		"0.000,1000,0\r\n" +
		portsLine("COM7", "COM15") +
		"1.000,,1\r\n" + // left out
		portsLine("COM15", "COM19") +
		"2.000,,1\r\n" + // left out
		"3.000,3000,0\r\n" + // kept: lost on COM7, back on COM19
		portsLine("COM19", "COM7") +
		"4.000,,1\r\n" + // left out
		portsLine("COM7", "COM19") +
		"5.000,3000,1\r\n" + // kept: lost on COM19 and back on COM19
		"6.000,,0\r\n" + // left out
		portsLine("COM19", "COM21") +
		"7.000,2000,1\r\n" + // kept: lost on COM19, back on COM21
		"8.000,2000,0\r\n"
	lg, err := ParseCSV("drive.csv", []byte(file), Options{})
	if err != nil {
		t.Fatal(err)
	}
	engine, rows := lg.EngineRows()
	if !reflect.DeepEqual(rows, []int{0, 3, 5, 7, 8}) {
		t.Fatalf("rows kept: %v", rows)
	}
	if !reflect.DeepEqual(engine.LinkLosses, map[int]bool{1: true, 2: true, 3: true}) {
		t.Errorf("link losses kept: %v", engine.LinkLosses)
	}
	want := map[int]PortChange{1: {LostOn: "COM7", BackOn: "COM19"}, 3: {LostOn: "COM19", BackOn: "COM21"}}
	if !reflect.DeepEqual(engine.PortChanges, want) {
		t.Errorf("ports kept: %v, want %v", engine.PortChanges, want)
	}
	if len(lg.PortChanges) != 5 {
		t.Errorf("the log itself: %v", lg.PortChanges)
	}
}

func TestPortNamesRequireTheRecordedLinkFlag(t *testing.T) {
	for _, flag := range []string{"1", "0", "2", "-1", "0.5", "1.0", "+1"} {
		t.Run(flag, func(t *testing.T) {
			note := portsLine("COM7", "COM15")
			text := portsHeading + "0,1000,0\r\n" + note + "1,1100," + flag + "\r\n2,1200,1\r\n"
			lg, err := ParseCSV("drive.csv", []byte(text), Options{})
			if err != nil {
				t.Fatal(err)
			}
			wantNote := flag == "1"
			var out bytes.Buffer
			if err := WriteCSV(&out, lg); err != nil {
				t.Fatal(err)
			}
			_, attached := lg.PortChanges[1]
			if attached != wantNote || strings.Contains(out.String(), note) != wantNote || lg.PortChanges[2].Changed() {
				t.Fatalf("flag %q: imported port changes %v, exported %q", flag, lg.PortChanges, out.String())
			}
			if lg.LinkLosses[1] != (flag != "0") || !lg.LinkLosses[2] || lg.Len() != 3 {
				t.Fatalf("flag %q: boundaries %v across %d rows", flag, lg.LinkLosses, lg.Len())
			}
		})
	}
}
