// Package tune reads and writes projectLAMBDA ".tune" files without changing
// a single byte that an edit did not intend to change.
//
// A tune is a JSON document: identification fields (".cal_id", ".car_id",
// ".rom_id", ".version"), a ".meta" object, and "maps": a list of
// {data, id, units} objects. Each data entry is one table row written as a
// string of comma-separated decimal tokens ("25.0, 22.0, 18.0"). Values are
// engineering units, formatted with a fixed number of decimals per map.
//
// Safety model. The vendor application replaces any map it cannot load with
// factory values, so a subtly malformed file is an engine-safety problem, not
// a cosmetic one. Parse therefore refuses any document it cannot reproduce
// byte for byte, tokens are only ever replaced by tokens of the same shape,
// and table dimensions can never change.
package tune

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gc8tune/internal/jsonx"
)

// Separator is the exact text between two values of a row.
const Separator = ", "

var numberToken = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// Map is one table (or scalar) of a tune.
type Map struct {
	ID    string
	Units string

	rows  [][]string // exact tokens
	nodes []*jsonx.Value
	// ReadOnly is set, with the reason, when the map does not follow the
	// canonical conventions and therefore must not be edited by this tool.
	ReadOnly string
}

// File is a parsed tune.
type File struct {
	Path string

	root  *jsonx.Value
	style jsonx.Style

	Maps []*Map
	byID map[string]*Map
}

// Parse decodes a tune and proves it can be written back unchanged.
func Parse(data []byte) (*File, error) {
	root, style, err := jsonx.RoundTrips(data)
	if err != nil {
		return nil, fmt.Errorf("tune: %w", err)
	}
	if root.Kind != jsonx.Object {
		return nil, errors.New("tune: document is not a JSON object")
	}
	mapsNode := root.Get("maps")
	if mapsNode == nil || mapsNode.Kind != jsonx.Array {
		return nil, errors.New(`tune: missing "maps" list`)
	}
	f := &File{root: root, style: style, byID: map[string]*Map{}}
	for i, mn := range mapsNode.Arr {
		if mn.Kind != jsonx.Object {
			return nil, fmt.Errorf("tune: maps[%d] is not an object", i)
		}
		id, ok := mn.Get("id").StringOf()
		if !ok || id == "" {
			return nil, fmt.Errorf("tune: maps[%d] has no id", i)
		}
		if f.byID[id] != nil {
			return nil, fmt.Errorf("tune: duplicate map id %q", id)
		}
		m := &Map{ID: id}
		if u := mn.Get("units"); u != nil {
			if s, ok := u.StringOf(); ok {
				m.Units = s
			} else {
				m.ReadOnly = "units is not a string"
			}
		}
		dn := mn.Get("data")
		if dn == nil || dn.Kind != jsonx.Array || len(dn.Arr) == 0 {
			return nil, fmt.Errorf("tune: map %q has no data rows", id)
		}
		for r, rn := range dn.Arr {
			s, ok := rn.StringOf()
			if !ok {
				return nil, fmt.Errorf("tune: map %q row %d is not a string", id, r)
			}
			toks := strings.Split(s, Separator)
			for c, t := range toks {
				if !validToken(t) && m.ReadOnly == "" {
					m.ReadOnly = fmt.Sprintf("row %d column %d holds %q, which is not a plain decimal value", r, c, t)
				}
			}
			m.rows = append(m.rows, toks)
			m.nodes = append(m.nodes, rn)
		}
		for r := range m.rows {
			if len(m.rows[r]) != len(m.rows[0]) {
				return nil, fmt.Errorf("tune: map %q is not rectangular (row %d has %d values, row 0 has %d)",
					id, r, len(m.rows[r]), len(m.rows[0]))
			}
		}
		f.Maps = append(f.Maps, m)
		f.byID[id] = m
	}
	return f, nil
}

// Load reads and parses a tune file.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f.Path = path
	return f, nil
}

func validToken(t string) bool {
	return t == "inf" || t == "-inf" || numberToken.MatchString(t)
}

// Bytes renders the tune in its original layout.
func (f *File) Bytes() []byte { return f.root.Encode(f.style) }

// Clone returns an independent copy.
func (f *File) Clone() *File {
	c, err := Parse(f.Bytes())
	if err != nil {
		// Bytes() of a parsed file always parses; anything else is a bug.
		panic("tune: clone failed: " + err.Error())
	}
	c.Path = f.Path
	return c
}

// Map returns the map with the given id, or nil.
func (f *File) Map(id string) *Map { return f.byID[id] }

// Field returns a top-level string field such as ".cal_id".
func (f *File) Field(key string) string {
	s, _ := f.root.Get(key).StringOf()
	return s
}

// CalID is the ECU calibration id the tune was made for (for example AE481).
func (f *File) CalID() string { return f.Field(".cal_id") }

// CarID is the vendor's vehicle definition id.
func (f *File) CarID() string { return f.Field(".car_id") }

// RomID identifies the firmware build the tune belongs to.
func (f *File) RomID() string { return f.Field(".rom_id") }

// Version is the version of the application that wrote the tune.
func (f *File) Version() string { return f.Field(".version") }

// Meta returns a field of the ".meta" object (Author, Comments, ...).
func (f *File) Meta(key string) string {
	s, _ := f.root.Get(".meta").Get(key).StringOf()
	return s
}

// MetaKeys lists the keys of the ".meta" object in file order.
func (f *File) MetaKeys() []string {
	var keys []string
	if m := f.root.Get(".meta"); m != nil && m.Kind == jsonx.Object {
		for _, kv := range m.Obj {
			keys = append(keys, kv.Key)
		}
	}
	return keys
}

// SetMeta replaces an existing ".meta" string field. Fields are never added:
// the set of keys the vendor application expects is not known to this tool.
func (f *File) SetMeta(key, value string) error {
	m := f.root.Get(".meta")
	if m == nil || m.Kind != jsonx.Object {
		return errors.New(`tune: file has no ".meta" object`)
	}
	cur := m.Get(key)
	if cur == nil || cur.Kind != jsonx.String {
		return fmt.Errorf("tune: .meta has no string field %q", key)
	}
	cur.Str = value
	return nil
}

// Rows is the number of rows of the map.
func (m *Map) Rows() int { return len(m.rows) }

// Cols is the number of values per row.
func (m *Map) Cols() int { return len(m.rows[0]) }

// IsScalar reports whether the map holds a single value.
func (m *Map) IsScalar() bool { return m.Rows() == 1 && m.Cols() == 1 }

// Text returns the exact token stored at (row, col).
func (m *Map) Text(r, c int) string { return m.rows[r][c] }

// Value returns the numeric value at (row, col). "inf" yields +Inf.
func (m *Map) Value(r, c int) float64 { return parseToken(m.rows[r][c]) }

func parseToken(t string) float64 {
	switch t {
	case "inf":
		return math.Inf(1)
	case "-inf":
		return math.Inf(-1)
	}
	v, err := strconv.ParseFloat(t, 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

// Values returns all values as a rows x cols matrix.
func (m *Map) Values() [][]float64 {
	out := make([][]float64, m.Rows())
	for r := range out {
		out[r] = make([]float64, m.Cols())
		for c := range out[r] {
			out[r][c] = m.Value(r, c)
		}
	}
	return out
}

// Decimals is the number of digits after the decimal point of the token at
// (row, col); new values written to that cell use the same number.
func (m *Map) Decimals(r, c int) int {
	t := m.rows[r][c]
	if i := strings.IndexByte(t, '.'); i >= 0 {
		return len(t) - i - 1
	}
	return 0
}

// Format renders v the way the cell at (row, col) is written.
func (m *Map) Format(r, c int, v float64) (string, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", fmt.Errorf("tune: %s[%d][%d]: value is not finite", m.ID, r, c)
	}
	s := strconv.FormatFloat(v, 'f', m.Decimals(r, c), 64)
	if strings.Trim(s, "-0.") == "" { // "-0", "-0.0", ... are written without the sign
		s = strings.TrimPrefix(s, "-")
	}
	return s, nil
}

// Set writes v to (row, col) using the cell's existing number of decimals and
// returns the token that was stored.
func (m *Map) Set(r, c int, v float64) (string, error) {
	if err := m.editable(r, c); err != nil {
		return "", err
	}
	if !numberToken.MatchString(m.rows[r][c]) {
		return "", fmt.Errorf("tune: %s[%d][%d] holds %q and cannot be replaced by a number", m.ID, r, c, m.rows[r][c])
	}
	s, err := m.Format(r, c, v)
	if err != nil {
		return "", err
	}
	m.store(r, c, s)
	return s, nil
}

// SetText writes an exact token to (row, col). The token must be a plain
// decimal with the same number of decimals as the one it replaces.
func (m *Map) SetText(r, c int, tok string) error {
	if err := m.editable(r, c); err != nil {
		return err
	}
	old := m.rows[r][c]
	if tok == old {
		return nil
	}
	if !numberToken.MatchString(tok) || !numberToken.MatchString(old) {
		return fmt.Errorf("tune: %s[%d][%d]: cannot replace %q with %q", m.ID, r, c, old, tok)
	}
	if decimalsOf(tok) != decimalsOf(old) {
		return fmt.Errorf("tune: %s[%d][%d]: %q does not have the %d decimals this map is written with",
			m.ID, r, c, tok, decimalsOf(old))
	}
	m.store(r, c, tok)
	return nil
}

func decimalsOf(t string) int {
	if i := strings.IndexByte(t, '.'); i >= 0 {
		return len(t) - i - 1
	}
	return 0
}

func (m *Map) editable(r, c int) error {
	if m.ReadOnly != "" {
		return fmt.Errorf("tune: map %s is read-only: %s", m.ID, m.ReadOnly)
	}
	if r < 0 || r >= m.Rows() || c < 0 || c >= m.Cols() {
		return fmt.Errorf("tune: %s has no cell [%d][%d]", m.ID, r, c)
	}
	return nil
}

func (m *Map) store(r, c int, tok string) {
	m.rows[r][c] = tok
	m.nodes[r].Str = strings.Join(m.rows[r], Separator)
}

// Change is one cell that differs between two tunes.
type Change struct {
	MapID    string  `json:"map"`
	Row      int     `json:"row"`
	Col      int     `json:"col"`
	Old      string  `json:"old"`
	New      string  `json:"new"`
	OldValue float64 `json:"-"`
	NewValue float64 `json:"-"`
}

// Delta is NewValue - OldValue (NaN when either side is not finite).
func (c Change) Delta() float64 {
	d := c.NewValue - c.OldValue
	if math.IsInf(d, 0) {
		return math.NaN()
	}
	return d
}

// Diff lists the cells whose text differs between a (old) and b (new), and
// separately every structural difference (maps present on one side only,
// different dimensions or units, different identification fields). A
// structural difference means the two files are not revisions of each other.
func Diff(a, b *File) (cells []Change, structural []string) {
	for _, k := range []string{".cal_id", ".car_id", ".rom_id"} {
		if a.Field(k) != b.Field(k) {
			structural = append(structural, fmt.Sprintf("%s differs: %q vs %q", k, a.Field(k), b.Field(k)))
		}
	}
	for _, ma := range a.Maps {
		mb := b.Map(ma.ID)
		if mb == nil {
			structural = append(structural, fmt.Sprintf("map %s is missing from the second tune", ma.ID))
			continue
		}
		if ma.Rows() != mb.Rows() || ma.Cols() != mb.Cols() {
			structural = append(structural, fmt.Sprintf("map %s is %dx%d in the first tune and %dx%d in the second",
				ma.ID, ma.Rows(), ma.Cols(), mb.Rows(), mb.Cols()))
			continue
		}
		if ma.Units != mb.Units {
			structural = append(structural, fmt.Sprintf("map %s units differ: %q vs %q", ma.ID, ma.Units, mb.Units))
		}
		for r := 0; r < ma.Rows(); r++ {
			for c := 0; c < ma.Cols(); c++ {
				if ma.rows[r][c] != mb.rows[r][c] {
					cells = append(cells, Change{MapID: ma.ID, Row: r, Col: c,
						Old: ma.rows[r][c], New: mb.rows[r][c],
						OldValue: ma.Value(r, c), NewValue: mb.Value(r, c)})
				}
			}
		}
	}
	for _, mb := range b.Maps {
		if a.Map(mb.ID) == nil {
			structural = append(structural, fmt.Sprintf("map %s is missing from the first tune", mb.ID))
		}
	}
	return cells, structural
}

// SameVehicle reports whether two tunes are for the same ECU calibration and
// firmware build, which is the precondition for overlaying or merging them.
func SameVehicle(a, b *File) error {
	if a.CalID() != b.CalID() {
		return fmt.Errorf("calibration ids differ (%q vs %q)", a.CalID(), b.CalID())
	}
	if a.CarID() != b.CarID() {
		return fmt.Errorf("car ids differ (%q vs %q)", a.CarID(), b.CarID())
	}
	if a.RomID() != b.RomID() {
		return fmt.Errorf("firmware build ids differ (%q vs %q)", a.RomID(), b.RomID())
	}
	return nil
}

// readFile reads a file back after it was written. Tests replace it to
// stand for a drive or a program that gets in the way at that moment.
var readFile = os.ReadFile

// discard removes a file that was written but did not pass, and reports
// why. If it cannot be removed either, the error says that it is still
// there.
func discard(path string, why error) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%w. The file could not be removed either (%v): %s is still there and must not be used", why, err, filepath.Base(path))
	}
	return why
}

// WriteNew writes the tune to path, refusing to replace an existing file, and
// re-reads it to prove that what is on disk is exactly what was intended. A
// file that could not be written in full, read back or matched is removed.
func (f *File) WriteNew(path string) error {
	data := f.Bytes()
	if _, err := Parse(data); err != nil {
		return fmt.Errorf("tune: refusing to write a file that does not re-parse: %w", err)
	}
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := fh.Write(data); err != nil {
		fh.Close()
		return discard(path, err)
	}
	if err := fh.Sync(); err != nil {
		fh.Close()
		return discard(path, err)
	}
	if err := fh.Close(); err != nil {
		return discard(path, err)
	}
	back, err := readFile(path)
	if err != nil {
		return discard(path, fmt.Errorf("tune: the file could not be read back after writing, so it was not kept: %w", err))
	}
	if !bytes.Equal(back, data) {
		return discard(path, errors.New("tune: what was read back after writing is not what was written, so the file was not kept"))
	}
	return nil
}
