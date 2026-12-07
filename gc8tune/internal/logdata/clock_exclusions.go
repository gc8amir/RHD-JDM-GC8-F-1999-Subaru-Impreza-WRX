package logdata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
)

// ClockExclusions lists stretches of rows whose clock is known to be
// disturbed, each in a file known by the SHA-256 of all its bytes. The list
// is made outside this program from the owner's own logs and is kept out of
// every repository (Codex's issue 13 of the companion repository, format
// version 1 of its file). A stretch it names stays in the log, to be looked
// at, and its rows are held as rows on another clock are (see buildTime): no
// time of their own and a pause each, as does the row after the stretch, so
// that nothing that needs time as evidence is drawn from them. A file whose
// bytes differ in any way, whatever its name, gets nothing from the list.
type ClockExclusions struct {
	files map[string]clockEntry
	rows  int // rows named, over all files
}

// clockEntry is what the list says about one file: how many data rows it
// holds under its heading, and the stretches of them, by the number of
// their first and last data row (both counted, the first data row is 1).
type clockEntry struct {
	rows  int
	spans [][2]int
}

// Files is the number of files the list names; 0 for no list.
func (c *ClockExclusions) Files() int {
	if c == nil {
		return 0
	}
	return len(c.files)
}

// Rows is the number of rows the list names, over all its files.
func (c *ClockExclusions) Rows() int {
	if c == nil {
		return 0
	}
	return c.rows
}

func (c *ClockExclusions) entry(sha string) (clockEntry, bool) {
	if c == nil {
		return clockEntry{}, false
	}
	e, ok := c.files[sha]
	return e, ok
}

// ReadClockExclusions reads a list of disturbed clock stretches. A list
// with anything wrong in it is refused as a whole: which rows it means
// could not be told.
func ReadClockExclusions(data []byte) (*ClockExclusions, error) {
	var doc struct {
		FormatVersion *int `json:"formatVersion"`
		Files         map[string]*struct {
			DataRowCount *int `json:"dataRowCount"`
			Exclude      []*struct {
				First *int `json:"firstDataRow"`
				Last  *int `json:"lastDataRow"`
			} `json:"exclude"`
		} `json:"files"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("it is not a list this program can read (%v)", err)
	}
	if err := checkNamesAndEnd(data); err != nil {
		return nil, err
	}
	if doc.FormatVersion == nil || *doc.FormatVersion != 1 {
		return nil, errors.New("it is not of format version 1, the only one this program knows")
	}
	if len(doc.Files) == 0 {
		return nil, errors.New("it names no file")
	}
	c := &ClockExclusions{files: map[string]clockEntry{}}
	keys := make([]string, 0, len(doc.Files))
	for k := range doc.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		f := doc.Files[key]
		sha := strings.ToLower(key)
		if !isSHA256(sha) {
			return nil, fmt.Errorf("it names a file by %q, which is not a SHA-256 (64 hexadecimal digits)", key)
		}
		if _, twice := c.files[sha]; twice {
			return nil, fmt.Errorf("it names the file %s twice", sha)
		}
		if f == nil || f.DataRowCount == nil || *f.DataRowCount < 1 {
			return nil, fmt.Errorf("it gives the file %s no number of data rows", sha)
		}
		if len(f.Exclude) == 0 {
			return nil, fmt.Errorf("it names no rows of the file %s", sha)
		}
		e := clockEntry{rows: *f.DataRowCount}
		for _, s := range f.Exclude {
			if s == nil || s.First == nil || s.Last == nil {
				return nil, fmt.Errorf("a stretch of the file %s has no first or no last row", sha)
			}
			first, last := *s.First, *s.Last
			if first < 1 || last < first || last > e.rows {
				return nil, fmt.Errorf("the stretch of rows %d to %d of the file %s does not lie within its %d data rows", first, last, sha, e.rows)
			}
			e.spans = append(e.spans, [2]int{first, last})
		}
		sort.Slice(e.spans, func(a, b int) bool { return e.spans[a][0] < e.spans[b][0] })
		for k := 1; k < len(e.spans); k++ {
			if e.spans[k][0] <= e.spans[k-1][1] {
				return nil, fmt.Errorf("two stretches of the file %s overlap (rows %d to %d and %d to %d)", sha, e.spans[k-1][0], e.spans[k-1][1], e.spans[k][0], e.spans[k][1])
			}
		}
		for _, s := range e.spans {
			c.rows += s[1] - s[0] + 1
		}
		c.files[sha] = e
	}
	return c, nil
}

func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// jsonName is name as encoding/json matches it with the name of a field:
// two names fill the same field where they are the same under Unicode's
// simple case folding, rune by rune (bytes.EqualFold), and jsonName gives
// each rune the smallest rune it folds with. So "fileſ", with a long s, is
// "files", and "fıles" and "fİles", with a dotless i or a capital I with a
// dot, are not: neither fills that field, and a list that also holds such a
// name is read as one without it (Codex's review of 20:37 UTC on issue 13:
// upper and then lower case made them "files").
func jsonName(name string) string {
	var b strings.Builder
	for _, r := range name {
		for {
			f := unicode.SimpleFold(r)
			if f <= r {
				r = f
				break
			}
			r = f
		}
		b.WriteRune(r)
	}
	return b.String()
}

// clockStretches describes the stretches of a file, as the list numbers
// their rows, for a note.
func clockStretches(spans [][2]int) string {
	var parts []string
	for k, s := range spans {
		if k == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(spans)-k))
			break
		}
		if s[0] == s[1] {
			parts = append(parts, fmt.Sprintf("row %d", s[0]))
		} else {
			parts = append(parts, fmt.Sprintf("rows %d to %d", s[0], s[1]))
		}
	}
	return strings.Join(parts, ", ")
}

// checkNamesAndEnd reads data once more, token by token, for what
// encoding/json lets pass without a word: a name given twice within one
// pair of braces (the last one would count; two names that differ only in
// capitals fill the same field, see jsonName) and anything but spaces, tabs
// and line ends after the one list (a stray closing bracket there is not
// read at all).
// Numbers are kept as written, so that none is refused here for its size.
func checkNamesAndEnd(data []byte) error {
	type level struct {
		names   map[string]bool // nil in an array
		wantKey bool
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var stack []*level
	done := false // the list has been read
	ended := func() {
		if len(stack) == 0 {
			done = true
		} else if top := stack[len(stack)-1]; top.names != nil {
			top.wantKey = true
		}
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if done {
			if tok == json.Delim('{') {
				return errors.New("it holds more than one list")
			}
			return errors.New("something follows the list")
		}
		if err != nil {
			return fmt.Errorf("it is not a list this program can read (%v)", err)
		}
		if n := len(stack); n > 0 && stack[n-1].wantKey {
			if name, ok := tok.(string); ok {
				fold := jsonName(name)
				if stack[n-1].names[fold] {
					if sha := strings.ToLower(name); isSHA256(sha) {
						return fmt.Errorf("it names the file %s twice", sha)
					}
					return fmt.Errorf("it gives %q twice within one pair of braces", name)
				}
				stack[n-1].names[fold] = true
				stack[n-1].wantKey = false
				continue
			}
		}
		switch tok {
		case json.Delim('{'):
			stack = append(stack, &level{names: map[string]bool{}, wantKey: true})
		case json.Delim('['):
			stack = append(stack, &level{})
		case json.Delim('}'), json.Delim(']'):
			stack = stack[:len(stack)-1]
			ended()
		default:
			ended()
		}
	}
}
