package logdata

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
)

// The owner's list of stretches whose clock is disturbed (Codex's issue 13
// of the companion repository). The files and digests here are made up:
// the owner's own stay out of every repository.

// clockFile is a log of 30 rows ten to the second whose rows 11 to 15 (as
// the list counts them, under the heading) carry a disturbed clock: it
// jumps ahead by a quarter of an hour, then back to before where it was.
func clockFile() string { return clockFileOf(true) }

// clockFileOf is clockFile, with its clock disturbed or not.
func clockFileOf(disturbed bool) string {
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm),Coolant Temp (C)\r\n")
	for i := 0; i < 30; i++ {
		tm := fmt.Sprintf("%.1f", float64(i)*0.1)
		switch {
		case !disturbed:
		case i >= 10 && i < 13:
			tm = fmt.Sprintf("%.1f", 900+float64(i)*0.1)
		case i >= 13 && i < 15:
			tm = fmt.Sprintf("%.1f", 0.2+float64(i-13)*0.1)
		}
		fmt.Fprintf(&b, "%s,%d,%d\r\n", tm, 2000+10*i, 80+i%3)
	}
	return b.String()
}

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

// clockList is a list in format version 1 that names the given file with
// the given number of data rows and stretches.
func clockList(t *testing.T, file string, rows int, spans ...[2]int) *ClockExclusions {
	t.Helper()
	return clockListOf(t, map[string]int{digest(file): rows}, spans...)
}

func clockListOf(t *testing.T, files map[string]int, spans ...[2]int) *ClockExclusions {
	t.Helper()
	var ex []string
	for _, s := range spans {
		ex = append(ex, fmt.Sprintf(`{"firstDataRow":%d,"lastDataRow":%d}`, s[0], s[1]))
	}
	var entries []string
	for sha, rows := range files {
		entries = append(entries, fmt.Sprintf(`%q:{"dataRowCount":%d,"exclude":[%s]}`, sha, rows, strings.Join(ex, ",")))
	}
	list, err := ReadClockExclusions([]byte(`{"formatVersion":1,"rowNumbering":"1-based data rows after one header line","files":{` + strings.Join(entries, ",") + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func parseWith(t *testing.T, name, file string, list *ClockExclusions) *Log {
	t.Helper()
	l, err := ParseCSV(name, []byte(file), Options{ClockExclusions: list})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func values(l *Log) map[string][]float64 {
	out := map[string][]float64{}
	for _, c := range l.Channels {
		out[c.Name] = c.Data
	}
	return out
}

// A stretch the list names keeps every row and every reading, for the page
// and the row view, and no time of its own: each of its rows lies in a
// pause, as does the first row after it, and the clock it carried has no
// say. Without the list the jump back of that clock is read as a new
// recording, and its rows are timed as if they had run.
func TestClockExclusionListHoldsItsStretchAndKeepsEveryRow(t *testing.T) {
	file := clockFile()
	plain := parseWith(t, "drive.csv", file, nil)
	if !strings.Contains(strings.Join(plain.Warnings, "\n"), "time restarts") {
		t.Fatalf("without the list the disturbed clock should read as a restart; notes %v", plain.Warnings)
	}
	l := parseWith(t, "drive.csv", file, clockList(t, file, 30, [2]int{11, 15}))
	if l.Len() != 30 || l.SourceSHA != digest(file) {
		t.Fatalf("%d rows kept of 30, digest %s of %s", l.Len(), l.SourceSHA, digest(file))
	}
	if !reflect.DeepEqual(values(l), values(plain)) {
		t.Errorf("the readings differ from those of the file read without the list")
	}
	for i := 0; i < 30; i++ {
		want := float64(i) * 0.1
		held := i >= 10 && i < 15
		if held {
			want = 0.9
		}
		if math.Abs(l.Time[i]-want) > 1e-9 {
			t.Errorf("row %d: time %.3f, want %.3f", i, l.Time[i], want)
		}
		if wantGap := held || i == 15; l.Gap[i] != wantGap {
			t.Errorf("row %d: pause %v, want %v", i, l.Gap[i], wantGap)
		}
	}
	notes := strings.Join(l.Warnings, "\n")
	if !strings.Contains(notes, "The clock exclusion list names 5 of the 30 data rows of this file") || !strings.Contains(notes, "rows 11 to 15") {
		t.Errorf("the note on the stretch is missing; notes %v", l.Warnings)
	}
	if strings.Contains(notes, "time restarts") || l.TimeEstimated || l.Restart != nil {
		t.Errorf("the disturbed clock still had a say: estimated %v, restarts %v, notes %v", l.TimeEstimated, l.Restart, l.Warnings)
	}
}

// The rows outside the stretches come out as they do from the file with the
// stretch taken out and a pause marked in its place: the same times, the
// same pauses and the same notes on the time column, whose counts are of
// the rows outside the stretches. The rows of a stretch have no say in how
// the column is read: with 13 of the 25 other rows without a time, more
// than half of them, the times are estimates; with 13 of them unreadable,
// or none of them with a time, the column cannot be read.
func TestClockExclusionListMatchesTheFileWithTheStretchTakenOut(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cells map[int]string // time cells written otherwise, by row (from 0)
	}{
		{"a disturbed clock", nil},
		// Rows without a time next to the stretch are left out: the file
		// with the stretch taken out fills them from across it.
		{"13 rows without a time", cells(append(span(1, 8), span(20, 24)...), "")},
		{"13 rows with a time that cannot be read", cells(span(15, 27), "x")},
		{"no row with a time", cells(append(span(0, 9), span(15, 29)...), "")},
		{"two clock times among the numbers", map[int]string{20: "12:00:01.000", 21: "12:00:01.100"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := strings.Split(strings.TrimSuffix(clockFile(), "\r\n"), "\r\n")
			for i, cell := range tc.cells {
				ln := lines[i+1]
				lines[i+1] = cell + ln[strings.IndexByte(ln, ','):]
			}
			file := strings.Join(lines, "\r\n") + "\r\n"
			l := parseWith(t, "drive.csv", file, clockList(t, file, 30, [2]int{11, 15}))
			var b strings.Builder
			b.WriteString(lines[0] + "," + BoundaryColumn + "\r\n")
			for d := 1; d < len(lines); d++ {
				switch {
				case d >= 11 && d <= 15:
					continue
				case d == 16:
					b.WriteString(lines[d] + ",1\r\n")
				default:
					b.WriteString(lines[d] + ",0\r\n")
				}
			}
			cut := parseWith(t, "cut.csv", b.String(), nil)
			var kept []int
			for i := 0; i < 30; i++ {
				if i < 10 || i >= 15 {
					kept = append(kept, i)
				}
			}
			if cut.Len() != len(kept) {
				t.Fatalf("the file with the stretch taken out has %d rows, want %d", cut.Len(), len(kept))
			}
			// Where the column cannot be read the rows are laid out by their
			// number, so only the steps between them are compared there.
			evenly := strings.Contains(strings.Join(cut.Warnings, "\n"), "the time column could not be read")
			for k, i := range kept {
				if cut.Gap[k] != l.Gap[i] {
					t.Errorf("row %d: pause %v with the list, %v with the stretch taken out", i, l.Gap[i], cut.Gap[k])
				}
				if !evenly && math.Abs(cut.Time[k]-l.Time[i]) > 1e-9 {
					t.Errorf("row %d: time %.3f with the list, %.3f with the stretch taken out", i, l.Time[i], cut.Time[k])
				}
				if k > 0 && !cut.Gap[k] && math.Abs((cut.Time[k]-cut.Time[k-1])-(l.Time[i]-l.Time[kept[k-1]])) > 1e-9 {
					t.Errorf("row %d: %.3f s after the row before with the list, %.3f s with the stretch taken out", i, l.Time[i]-l.Time[kept[k-1]], cut.Time[k]-cut.Time[k-1])
				}
			}
			if l.TimeEstimated != cut.TimeEstimated {
				t.Errorf("times estimated %v with the list, %v with the stretch taken out", l.TimeEstimated, cut.TimeEstimated)
			}
			notes := func(w []string) []string {
				var out []string
				for _, n := range w {
					if !strings.Contains(n, "clock exclusion list") && !strings.Contains(n, BoundaryColumn) {
						out = append(out, n)
					}
				}
				return out
			}
			if got, want := notes(l.Warnings), notes(cut.Warnings); !reflect.DeepEqual(got, want) {
				t.Errorf("notes with the list:\n%s\nwith the stretch taken out:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			if tc.name != "a disturbed clock" && len(notes(l.Warnings)) == 0 {
				t.Errorf("the case should have a note on its time column")
			}
		})
	}
}

func span(a, b int) []int {
	var out []int
	for i := a; i <= b; i++ {
		out = append(out, i)
	}
	return out
}

func cells(rows []int, cell string) map[int]string {
	out := map[int]string{}
	for _, i := range rows {
		out[i] = cell
	}
	return out
}

// A clock that counts whole seconds is counted on the rows outside the
// stretches.
func TestClockExclusionListCountsTheOtherRowsOfACoarseClock(t *testing.T) {
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm)\r\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "%d,%d\r\n", i/10, 2000+i)
	}
	file := b.String()
	l := parseWith(t, "drive.csv", file, clockList(t, file, 60, [2]int{21, 30}))
	if notes := strings.Join(l.Warnings, "\n"); !strings.Contains(notes, "of 50 rows carry the same time as the row before") {
		t.Fatalf("the note on the coarse clock should count the 50 rows outside the stretch; notes %v", l.Warnings)
	}
}

// The list names bytes, not names. The same bytes under another name are
// held all the same; a copy with one figure changed, and a file the list
// does not name, are read as they are without the list.
func TestClockExclusionListNamesOnlyTheseBytes(t *testing.T) {
	file := clockFile()
	list := clockList(t, file, 30, [2]int{11, 15})
	if l := parseWith(t, "renamed.csv", file, list); !l.Gap[12] || l.Time[12] != l.Time[9] {
		t.Errorf("the same bytes under another name were not held")
	}
	changed := strings.Replace(file, "\r\n0.5,2050,", "\r\n0.5,2051,", 1)
	if changed == file {
		t.Fatal("the copy was not changed")
	}
	other := strings.Replace(clockFile(), "Coolant Temp (C)", "Coolant Temperature (C)", 1)
	for name, f := range map[string]string{"drive.csv": changed, "other.csv": other} {
		with, without := parseWith(t, name, f, list), parseWith(t, name, f, nil)
		if !reflect.DeepEqual(with.Time, without.Time) || !reflect.DeepEqual(with.Gap, without.Gap) ||
			!reflect.DeepEqual(with.Warnings, without.Warnings) || !reflect.DeepEqual(values(with), values(without)) {
			t.Errorf("%s: a file the list does not name came out differently with the list; notes %v", name, with.Warnings)
		}
	}
}

// A file the list names by its digest that does not hold the rows the list
// counts, under a heading on its first line, is not read: which rows the
// list means cannot be told. The digest is of the bytes as they are, so
// these files can only come from a list that was made wrong.
func TestClockExclusionListMustLineUpWithTheFile(t *testing.T) {
	file := clockFile()
	head, rest, _ := strings.Cut(file, "\r\n")
	units := head + "\r\ns,rpm,C\r\n" + rest
	blank := strings.Replace(file, "\r\n0.5,", "\r\n\r\n0.5,", 1)
	comment := "# a note\r\n" + file
	for _, tc := range []struct {
		name, file string
		rows       int
		want       string
	}{
		{"another number of rows", file, 31, "this program reads 30 data rows"},
		{"a row of units", units, 30, "a row of units under the heading"},
		{"a blank line among the rows", blank, 30, "with lines among them that are not data rows"},
		{"a line in front of the heading", comment, 30, "the heading on line 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseCSV("drive.csv", []byte(tc.file), Options{ClockExclusions: clockList(t, tc.file, tc.rows, [2]int{11, 15})})
			if err == nil || !strings.Contains(err.Error(), "clock exclusion list") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want a refusal that says %q", err, tc.want)
			}
			// Without the list the file is read.
			if _, err := ParseCSV("drive.csv", []byte(tc.file), Options{}); err != nil {
				t.Fatalf("without the list: %v", err)
			}
		})
	}
}

// A stretch at the end of the file has no row after it; a stretch of one
// row and two stretches next to each other are held as well.
func TestClockExclusionListAtTheEndAndSideBySide(t *testing.T) {
	file := clockFileOf(false)
	l := parseWith(t, "drive.csv", file, clockList(t, file, 30, [2]int{3, 3}, [2]int{4, 5}, [2]int{28, 30}))
	for i := 0; i < 30; i++ {
		held := i >= 2 && i <= 4 || i >= 27
		if wantGap := held || i == 5; l.Gap[i] != wantGap {
			t.Errorf("row %d: pause %v, want %v", i, l.Gap[i], wantGap)
		}
		if held && l.Time[i] != l.Time[i-1] {
			t.Errorf("row %d: time %.3f, want that of the row before (%.3f)", i, l.Time[i], l.Time[i-1])
		}
	}
	if l.Len() != 30 {
		t.Fatalf("%d rows kept of 30", l.Len())
	}
}

// Every row in the list: no row has a time, and none is lost.
func TestClockExclusionListOverAWholeFile(t *testing.T) {
	file := clockFile()
	l := parseWith(t, "drive.csv", file, clockList(t, file, 30, [2]int{1, 30}))
	for i := 0; i < 30; i++ {
		if !l.Gap[i] || l.Time[i] != 0 {
			t.Fatalf("row %d: time %.3f, pause %v", i, l.Time[i], l.Gap[i])
		}
	}
	// There is nothing to read the time from, and nothing to say about it.
	if notes := strings.Join(l.Warnings, "\n"); strings.Contains(notes, "time column") || strings.Contains(notes, "time could not") {
		t.Errorf("notes on a time column none of whose rows is read: %v", l.Warnings)
	}
}

// The same names within different braces, and spaces and line ends after
// the list, are as they should be.
func TestReadClockExclusionsTakesAListWithSpacesAfterIt(t *testing.T) {
	a, b := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	list := `{"formatVersion":1,"files":{"` + a + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2},{"firstDataRow":4,"lastDataRow":5}]},"` + b + `":{"dataRowCount":9,"exclude":[{"firstDataRow":3,"lastDataRow":4}]}}}` + " \r\n\t\n"
	c, err := ReadClockExclusions([]byte(list))
	if err != nil || c.Files() != 2 || c.Rows() != 6 {
		t.Fatalf("files %d, rows %d, error %v", c.Files(), c.Rows(), err)
	}
	// A name this program does not read is passed over, whatever it
	// holds, as it was before the list was read twice; a text that is a
	// value, also in a list of values, is not a name.
	c, err = ReadClockExclusions([]byte(`{"formatVersion":1,"made":1e400,"by":"by","to":["x","x","x"],"files":{"` + a + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}}}`))
	if err != nil || c.Files() != 1 || c.Rows() != 2 {
		t.Fatalf("with a large number under another name: files %d, rows %d, error %v", c.Files(), c.Rows(), err)
	}
}

// A name that encoding/json does not take for one the list gives is not a
// second giving of it (Codex's review of 20:37 UTC on issue 13): a list
// that also holds "fıles" or "fİles", with a dotless i or a capital I with
// a dot, is read, and that name is passed over as any other name this
// program does not read, before the list's own names or after them. Names
// that do fill the same field, in other capitals or with a long s, are
// still refused (TestReadClockExclusionsRefusesABrokenList).
func TestReadClockExclusionsPassesOverANameTheReaderTakesForNoOther(t *testing.T) {
	a := strings.Repeat("ab", 32)
	files := `"files":{"` + a + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}}`
	for _, name := range []string{"fıles", "fİles", "FİLES", "formatVersıon"} {
		for _, list := range []string{
			`{"` + name + `":{},"formatVersion":1,` + files + `}`,
			`{"formatVersion":1,` + files + `,"` + name + `":[1,2]}`,
		} {
			c, err := ReadClockExclusions([]byte(list))
			if err != nil || c.Files() != 1 || c.Rows() != 2 {
				t.Errorf("%s: files %d, rows %d, error %v", list, c.Files(), c.Rows(), err)
			}
		}
	}
}

// jsonName gives two names the same text exactly where encoding/json fills
// the same field with them.
func TestJSONNameIsHowTheReaderMatchesNames(t *testing.T) {
	type fields struct {
		Files int `json:"files"`
		Kart  int `json:"kart"`
		Sigma int `json:"σ"`
	}
	tags := map[string]func(f fields) int{
		"files": func(f fields) int { return f.Files },
		"kart":  func(f fields) int { return f.Kart },
		"σ":     func(f fields) int { return f.Sigma },
	}
	for _, name := range []string{"files", "FILES", "Files", "fileſ", "fıles", "fİles", "FILEſ",
		"kart", "KART", "Kart", "KART", "Σ", "ς", "σ", "s", "kar"} {
		var f fields
		if err := json.Unmarshal([]byte(`{"`+name+`":1}`), &f); err != nil {
			t.Fatal(err)
		}
		for tag, got := range tags {
			if fills, same := got(f) == 1, jsonName(name) == jsonName(tag); fills != same {
				t.Errorf("%q and %q: the reader fills the field %v, jsonName the same %v", name, tag, fills, same)
			}
		}
	}
}

// A list with anything wrong in it is refused as a whole.
func TestReadClockExclusionsRefusesABrokenList(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	entry := func(body string) string { return `{"formatVersion":1,"files":{"` + sha + `":` + body + `}}` }
	for _, tc := range []struct{ name, list, want string }{
		{"not JSON", "a list", "not a list this program can read"},
		{"two lists", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}`) + "{}", "more than one list"},
		{"no version", `{"files":{}}`, "format version 1"},
		{"another version", `{"formatVersion":2,"files":{}}`, "format version 1"},
		{"no file", `{"formatVersion":1,"files":{}}`, "names no file"},
		{"a short digest", `{"formatVersion":1,"files":{"abc":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}}}`, "not a SHA-256"},
		{"the same digest twice", `{"formatVersion":1,"files":{"` + sha + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]},"` + strings.ToUpper(sha) + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}}}`, "twice"},
		{"no row count", entry(`{"exclude":[{"firstDataRow":1,"lastDataRow":2}]}`), "no number of data rows"},
		{"no stretch", entry(`{"dataRowCount":5,"exclude":[]}`), "names no rows"},
		{"no last row", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1}]}`), "no first or no last row"},
		{"row 0", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":0,"lastDataRow":2}]}`), "does not lie within"},
		{"backwards", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":3,"lastDataRow":2}]}`), "does not lie within"},
		{"past the end", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":4,"lastDataRow":6}]}`), "does not lie within"},
		{"a row that is not a whole number", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1.5,"lastDataRow":2}]}`), "not a list this program can read"},
		{"overlapping", entry(`{"dataRowCount":9,"exclude":[{"firstDataRow":5,"lastDataRow":7},{"firstDataRow":1,"lastDataRow":5}]}`), "overlap"},
		// encoding/json keeps the last of two equal names without a word,
		// and does not look past the one list (Codex's review of line 23ae).
		{"the same digest twice, written alike", `{"formatVersion":1,"files":{"` + sha + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]},"` + sha + `":{"dataRowCount":9,"exclude":[{"firstDataRow":3,"lastDataRow":4}]}}}`, "names the file " + sha + " twice"},
		{"a stray bracket after the list", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}`) + "]", "something follows the list"},
		{"a stray brace after the list", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}`) + "\n}", "something follows the list"},
		{"a word after the list", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}`) + " x", "something follows the list"},
		{"the version twice", `{"formatVersion":1,"formatVersion":1,"files":{}}`, `gives "formatVersion" twice`},
		{"the version twice, in other capitals", `{"FormatVersion":2,"formatVersion":1,"files":{"` + sha + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}}}`, `gives "formatVersion" twice`},
		{"the files twice", `{"formatVersion":1,"files":{},"files":{"` + sha + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}}}`, `gives "files" twice`},
		{"the files twice, once with a long s", `{"formatVersion":1,"files":{"` + sha + `":{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}},"file` + "\u017f" + `":{}}`, `gives "file` + "\u017f" + `" twice`},
		{"a row count twice", entry(`{"dataRowCount":50,"exclude":[{"firstDataRow":1,"lastDataRow":2}],"dataRowCount":5}`), `gives "dataRowCount" twice`},
		{"a last row twice", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":4,"lastDataRow":2}]}`), `gives "lastDataRow" twice`},
		{"another list after it", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}]}`) + "\n{\"formatVersion\":1}", "more than one list"},
		{"the stretches twice", entry(`{"dataRowCount":5,"exclude":[{"firstDataRow":1,"lastDataRow":2}],"exclude":[{"firstDataRow":3,"lastDataRow":4}]}`), `gives "exclude" twice`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadClockExclusions([]byte(tc.list)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want an error that says %q", err, tc.want)
			}
		})
	}
	list, err := ReadClockExclusions([]byte(`{"formatVersion":1,"files":{"` + strings.ToUpper(sha) + `":{"dataRowCount":9,"exclude":[{"firstDataRow":5,"lastDataRow":7},{"firstDataRow":1,"lastDataRow":4}]}}}`))
	if err != nil || list.Files() != 1 || list.Rows() != 7 {
		t.Fatalf("a good list: %v, %d file(s), %d row(s)", err, list.Files(), list.Rows())
	}
	if e, ok := list.entry(sha); !ok || !reflect.DeepEqual(e.spans, [][2]int{{1, 4}, {5, 7}}) {
		t.Fatalf("a digest in capitals is the same digest; stretches %v", e.spans)
	}
}
