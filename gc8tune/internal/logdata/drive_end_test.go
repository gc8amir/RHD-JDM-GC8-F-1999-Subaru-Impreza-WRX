package logdata

import (
	"bytes"
	"strings"
	"testing"
	"unicode/utf8"
)

// A recording of the live link ends with a line that says why it ended
// and how many readings failed after its last row (Codex's acceptance on
// issue 7, 14:30 UTC of 2026-12-07: a durable end reason and count after
// the last good sample, old captures with an unknown reason). The line
// reads back as it was written, from the end of a file of any size, and
// nothing else reads as such a line.
func TestTheLineThatSaysWhyARecordingEndedReadsBack(t *testing.T) {
	head := ssmMarker + "\r\nTime (s),Engine Speed (rpm),Scan missed before this row\r\n0.000,800,0\r\n0.250,810,0\r\n"
	for _, end := range []DriveEnd{
		{Reason: EndStop},
		{Reason: EndDisconnect, FailedAfterLastRow: 2},
		{Reason: EndConnect},
		{Reason: EndClose},
		{Reason: EndLink, Detail: "The serial port COM7 stopped working: reading from it failed on 3 readings in a row (made-up fault). The link has ended.", FailedAfterLastRow: 3},
		{Reason: EndGivenUp, Detail: `The link to the tuner was lost ("quoted", <b>&</b>) and did not come back on COM7 within 5m0s.`, FailedAfterLastRow: 1, Fault: "disk full"},
	} {
		line, err := DriveEndLine(end)
		if err != nil {
			t.Fatalf("%+v: %v", end, err)
		}
		if !bytes.HasPrefix(line, []byte(driveEndPrefix+" ")) || !bytes.HasSuffix(line, []byte("\r\n")) || bytes.Count(line, []byte("\n")) != 1 {
			t.Fatalf("%+v: the line is not one line of its own form: %q", end, line)
		}
		got, ok, err := DriveEndOf(line)
		if !ok || err != nil || *got != end {
			t.Fatalf("%+v: read back as %+v, %v, %v from %q", end, got, ok, err, line)
		}
		file := []byte(head + string(line))
		got, err = ReadDriveEnd(bytes.NewReader(file), int64(len(file)))
		if err != nil || got == nil || *got != end {
			t.Fatalf("%+v: the end of the file read as %+v, %v", end, got, err)
		}
		// Behind a long file the end is found all the same.
		long := append(bytes.Repeat([]byte("1.000,820,0\r\n"), 20000), line...)
		got, err = ReadDriveEnd(bytes.NewReader(long), int64(len(long)))
		if err != nil || got == nil || *got != end {
			t.Fatalf("%+v: the end of a long file read as %+v, %v", end, got, err)
		}
		// The line is meant to be read in the file as it is: < > & are
		// written as they are.
		if strings.ContainsAny(end.Detail, "<>&") && !bytes.Contains(line, []byte("<b>&</b>")) {
			t.Fatalf("%+v: the line writes < > & otherwise: %q", end, line)
		}
	}
	// A detail with bytes that are not UTF-8 is written, and read back,
	// with U+FFFD in their place.
	line, err := DriveEndLine(DriveEnd{Reason: EndLink, Detail: "port \xff gone"})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := DriveEndOf(line); !ok || err != nil || got.Detail != "port \ufffd gone" || !utf8.Valid(line) {
		t.Fatalf("a detail that is not UTF-8 read back as %+v, %v, %v from %q", got, ok, err, line)
	}
	// A file that became shorter than its size while its end was read says
	// so.
	file := []byte(head + string(line))
	if got, err := ReadDriveEnd(bytes.NewReader(file), int64(len(file))+5); got != nil || err == nil || !strings.Contains(err.Error(), "became shorter") {
		t.Fatalf("a file shorter than its size read as %+v, %v", got, err)
	}
	// A line of the longest length there can be is found behind any rows;
	// the same line one byte longer on the end of a longer last line is
	// not taken for one.
	longest := lineOfLength(t, MaxDriveEndLine)
	if line, err := DriveEndLine(longest); err != nil || len(line) != MaxDriveEndLine {
		t.Fatalf("a line of %d bytes was written as %d bytes (%v)", MaxDriveEndLine, len(line), err)
	}
	line, err = DriveEndLine(longest)
	if err != nil {
		t.Fatal(err)
	}
	file = append([]byte(head), line...)
	if got, err := ReadDriveEnd(bytes.NewReader(file), int64(len(file))); err != nil || got == nil || *got != longest {
		t.Fatalf("the end of a line of %d bytes read as %+v, %v", MaxDriveEndLine, got, err)
	}
	over, err := encodeDriveEnd(ptr(lineOfLength(t, MaxDriveEndLine+1)))
	if err != nil || len(over) != MaxDriveEndLine+1 {
		t.Fatalf("a line of %d bytes: %d, %v", MaxDriveEndLine+1, len(over), err)
	}
	file = append([]byte(head+"x"), over...)
	if got, err := ReadDriveEnd(bytes.NewReader(file), int64(len(file))); got != nil || err != nil {
		t.Fatalf("a last line longer than the line can be read as %+v, %v", got, err)
	}
	// A file that ends with a row, or with any other line, does not say.
	for _, file := range []string{
		head,
		head + "# a comment of somebody else\r\n",
		head + "1.000,820,0",
		"",
		head + strings.Repeat("9", MaxDriveEndLine+10) + "\r\n",
	} {
		got, err := ReadDriveEnd(strings.NewReader(file), int64(len(file)))
		if got != nil || err != nil {
			t.Errorf("a file without the line read as %+v, %v (%.40q...)", got, err, file)
		}
	}
}

// Only the recorder's own form counts: a line that begins as one and is
// written any other way is an error, so that it is not read as saying what
// it does not.
func TestALineOnTheEndOfARecordingInAnyOtherFormIsAnError(t *testing.T) {
	for _, line := range []string{
		driveEndPrefix + `{"reason":"stop","failedAfterLastRow":0}` + "\r\n",
		driveEndPrefix + ` {"reason":"stop","failedAfterLastRow":0}` + "\n",
		driveEndPrefix + ` {"reason":"stop","failedAfterLastRow":0}`,
		driveEndPrefix + ` {"Reason":"stop","failedAfterLastRow":0}` + "\r\n",
		driveEndPrefix + ` {"reason":"stop","failedAfterLastRow":0,"extra":1}` + "\r\n",
		driveEndPrefix + ` {"reason":"link","reason":"stop","failedAfterLastRow":0}` + "\r\n",
		driveEndPrefix + ` {"reason": "stop","failedAfterLastRow":0}` + "\r\n",
		driveEndPrefix + ` {"reason":"stop","failedAfterLastRow":0} ` + "\r\n",
		driveEndPrefix + ` {"reason":"stop"}` + "\r\n",
		driveEndPrefix + ` {"reason":"stopped","failedAfterLastRow":0}` + "\r\n",
		driveEndPrefix + ` {"reason":"stop","failedAfterLastRow":-1}` + "\r\n",
		driveEndPrefix + ` {"reason":"link","failedAfterLastRow":3}` + "\r\n",
		driveEndPrefix + ` {"reason":"given-up","failedAfterLastRow":0}` + "\r\n",
		driveEndPrefix + ` {"reason":"stop","failedAfterLastRow":1.5}` + "\r\n",
		driveEndPrefix + "\r\n",
	} {
		end, ok, err := DriveEndOf([]byte(line))
		if !ok || err == nil || end != nil {
			t.Errorf("%q: read as %+v, ok %v, error %v; want an error", line, end, ok, err)
		}
		file := []byte("0.000,800,0\r\n" + line)
		if got, err := ReadDriveEnd(bytes.NewReader(file), int64(len(file))); got != nil || err == nil {
			t.Errorf("%q at the end of a file: read as %+v, %v; want an error", line, got, err)
		}
	}
	if _, ok, _ := DriveEndOf([]byte("# gc8tune drive: {}\r\n")); ok {
		t.Error("the line of the drive details was taken for the end of the recording")
	}
	if _, err := DriveEndLine(DriveEnd{Reason: EndLink}); err == nil {
		t.Error("an end by the link itself was written without what it ended with")
	}
}

// lineOfLength returns an end by the link whose line is n bytes long.
func lineOfLength(t *testing.T, n int) DriveEnd {
	t.Helper()
	end := DriveEnd{Reason: EndLink, FailedAfterLastRow: 4}
	end.Detail = "d"
	line, err := encodeDriveEnd(&end)
	if err != nil {
		t.Fatal(err)
	}
	end.Detail = strings.Repeat("d", n-len(line)+1)
	return end
}

func ptr(e DriveEnd) *DriveEnd { return &e }

// A detail too long for the line is cut, at a character, and the cut is
// marked; the rest of the line is kept.
func TestALongDetailIsCutToFitTheLine(t *testing.T) {
	detail := strings.Repeat("Ä", MaxDriveEndLine) + "end"
	line, err := DriveEndLine(DriveEnd{Reason: EndLink, Detail: detail, FailedAfterLastRow: 7, Fault: strings.Repeat("\x01", MaxDriveEndLine)})
	if err != nil {
		t.Fatal(err)
	}
	if len(line) > MaxDriveEndLine {
		t.Fatalf("the line is %d bytes, more than %d", len(line), MaxDriveEndLine)
	}
	got, ok, err := DriveEndOf(line)
	if !ok || err != nil {
		t.Fatalf("the cut line does not read back: %v %v", ok, err)
	}
	if got.Reason != EndLink || got.FailedAfterLastRow != 7 || !utf8.ValidString(got.Detail) ||
		!strings.HasSuffix(got.Detail, "…") || !strings.HasPrefix(detail, strings.TrimSuffix(got.Detail, "…")) || len(got.Detail) < 100 {
		t.Fatalf("the cut detail: %+v", got)
	}

	// One cut that falls inside a character is moved to its start.
	detail = "a" + strings.Repeat("Ä", MaxDriveEndLine/2+4)
	line, err = DriveEndLine(DriveEnd{Reason: EndGivenUp, Detail: detail})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err = DriveEndOf(line)
	if !ok || err != nil || strings.ContainsRune(got.Detail, utf8.RuneError) ||
		!strings.HasPrefix(detail, strings.TrimSuffix(got.Detail, "…")) || len(got.Detail) < MaxDriveEndLine/3 {
		t.Fatalf("a detail cut once read back as %+v, %v, %v", got, ok, err)
	}

	// A reason that needs a detail keeps the mark of the cut where all of
	// a short detail had to go for a long fault.
	line, err = DriveEndLine(DriveEnd{Reason: EndLink, Detail: "x", Fault: strings.Repeat("f", 3*MaxDriveEndLine)})
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err = DriveEndOf(line)
	if !ok || err != nil || got.Detail != "…" || !strings.HasSuffix(got.Fault, "f…") || len(line) > MaxDriveEndLine {
		t.Fatalf("a short detail beside a long fault read back as %+v, %v, %v (%d bytes)", got, ok, err, len(line))
	}
}

// The line is a comment to the analysis: a recording with it opens with
// the same rows, values and flags as without it.
func TestTheEndOfARecordingIsNoRowOfTheLog(t *testing.T) {
	body := ssmMarker + "\r\nTime (s),Engine Speed (rpm),Scan missed before this row,Link lost before this row\r\n" +
		"0.000,800,0,0\r\n0.250,810,1,0\r\n0.500,820,0,1\r\n"
	line, err := DriveEndLine(DriveEnd{Reason: EndLink, Detail: "made-up", FailedAfterLastRow: 3})
	if err != nil {
		t.Fatal(err)
	}
	without, err := ParseCSV("drive.csv", []byte(body), Options{})
	if err != nil {
		t.Fatal(err)
	}
	with, err := ParseCSV("drive.csv", append([]byte(body), line...), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(with.Time) != 3 || len(with.Time) != len(without.Time) {
		t.Fatalf("rows with the line %d, without %d", len(with.Time), len(without.Time))
	}
	for i := range with.Time {
		if with.Time[i] != without.Time[i] || with.MissedScans[i] != without.MissedScans[i] || with.LinkLosses[i] != without.LinkLosses[i] {
			t.Fatalf("row %d differs: time %v/%v, missed %v/%v, lost %v/%v", i, with.Time[i], without.Time[i],
				with.MissedScans[i], without.MissedScans[i], with.LinkLosses[i], without.LinkLosses[i])
		}
	}
	if strings.Join(with.Warnings, "\n") != strings.Join(without.Warnings, "\n") {
		t.Fatalf("the notes differ:\n%s\n---\n%s", strings.Join(with.Warnings, "\n"), strings.Join(without.Warnings, "\n"))
	}
}
