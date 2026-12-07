// Package defs describes the maps of the one calibration this tool is built
// for: AE481, the 1999 JDM Impreza WRX (EJ207) ECU. It says what each map in
// a tune file is, what its axes are and which data-log channel drives each
// axis. Nothing here is needed to read or write a tune file; the definitions
// add meaning on top of it.
package defs

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"gc8tune/internal/grid"
	"gc8tune/internal/tune"
)

//go:embed ae481.json
var raw []byte

// Axis kinds.
const (
	KindValues = "values" // fixed numeric breakpoints
	KindLabels = "labels" // named positions
	KindIndex  = "index"  // breakpoints stored in another map of the tune
)

// Axis describes one axis of a map.
type Axis struct {
	Name    string    `json:"name"`
	Units   string    `json:"units"`
	Channel string    `json:"channel,omitempty"` // canonical log channel that drives the axis
	Kind    string    `json:"kind"`
	Values  []float64 `json:"values,omitempty"`
	Labels  []string  `json:"labels,omitempty"`
	MapID   string    `json:"mapId,omitempty"`
	Count   int       `json:"count"`
}

// Map describes one map of the calibration.
type Map struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Cat     string   `json:"cat"`
	Units   string   `json:"units"`
	Dec     int      `json:"dec"` // decimals the file format uses for this map
	Desc    string   `json:"desc,omitempty"`
	X       *Axis    `json:"x,omitempty"` // columns
	Y       *Axis    `json:"y,omitempty"` // rows
	Flag    bool     `json:"flag,omitempty"`
	Variant string   `json:"variant,omitempty"` // "at": for automatic-transmission cars
	Twin    string   `json:"twin,omitempty"`    // id of the map this one mirrors
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	IsAxis  bool     `json:"isAxis,omitempty"` // the map holds breakpoints for other maps
	Known   bool     `json:"known"`            // false for maps this tool has no definition for

	// Step and Grid describe the values the ECU appears able to store for
	// this map, worked out from the values in the published base maps. Snap
	// says the inference is firm enough to round new values onto the grid;
	// without it the grid is only used for a warning.
	Step    float64   `json:"step,omitempty"`
	Grid    string    `json:"grid,omitempty"` // "recip256": value = 256/(256+k)
	Snap    bool      `json:"snap,omitempty"`
	Mirror  []string  `json:"mirror,omitempty"`  // variant maps normally kept identical to this one
	Special []Special `json:"special,omitempty"` // values with a meaning of their own
	Alt     *Alt      `json:"alt,omitempty"`     // a second size files are known to hold this map in

	axisName    string
	axisChannel string
}

// Alt is a second size a map is known to have in files for this ECU. A
// file that holds the map in that size is no cause to doubt the rest of
// the file, as an unexplained size is; but the definition (axes, limits,
// grid) was written for the first size, so the map itself is shown in file
// order, kept as it is, and not edited.
type Alt struct {
	Rows int    `json:"rows"`
	Cols int    `json:"cols"`
	Note string `json:"note"` // where the second size comes from and what is not known about it
}

// Special is a stored value that stands for something other than a setting.
type Special struct {
	Value float64 `json:"v"`
	Note  string  `json:"note"`
}

// OnGrid returns the value nearest to v that the ECU appears able to store,
// and whether a grid is known for this map at all.
func (m *Map) OnGrid(v float64) (float64, bool) {
	switch {
	case m.Grid == "recip256":
		if !(v > 0) {
			return v, true
		}
		k := math.Round(256/v - 256)
		if k < 0 {
			k = 0
		}
		if k > 255 {
			k = 255
		}
		return 256 / (256 + k), true
	case m.Step > 0:
		return math.Round(v/m.Step) * m.Step, true
	}
	return v, false
}

// StepFrom returns the value n steps above (n > 0) or below (n < 0) v on the
// grid the ECU appears to store for this map, and whether such a grid is
// known. The result always lies on the grid, so stepping from a value between
// two grid points first moves to the nearest one.
func (m *Map) StepFrom(v float64, n int) (float64, bool) {
	switch {
	case m.Grid == "recip256":
		if !(v > 0) {
			return v, false
		}
		// A larger value is a smaller k.
		k := math.Round(256/v-256) - float64(n)
		if k < 0 {
			k = 0
		}
		if k > 255 {
			k = 255
		}
		return 256 / (256 + k), true
	case m.Step > 0:
		return (math.Round(v/m.Step) + float64(n)) * m.Step, true
	}
	return v, false
}

// SpecialNote returns the note for a stored value that has a meaning of its
// own (for example "limiter switched off"), or "".
func (m *Map) SpecialNote(v float64) string {
	for _, s := range m.Special {
		if math.Abs(s.Value-v) < 1e-9 {
			return s.Note
		}
	}
	return ""
}

// Rows and Cols give the shape the definition expects.
func (m *Map) Rows() int {
	if m.Y != nil {
		return m.Y.Count
	}
	return 1
}

func (m *Map) Cols() int {
	if m.X != nil {
		return m.X.Count
	}
	return 1
}

// Category groups maps for display.
type Category struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Set is the full definition of a calibration.
type Set struct {
	Calibration string
	Rom         string
	Cars        []string
	Categories  []Category
	Maps        []*Map

	byID map[string]*Map
}

type rawAxis struct {
	Name    string    `json:"name"`
	Units   string    `json:"units"`
	Channel string    `json:"channel"`
	From    *float64  `json:"from"`
	Step    *float64  `json:"step"`
	Count   int       `json:"count"`
	Values  []float64 `json:"values"`
	Labels  []string  `json:"labels"`
}

type rawMap struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Cat     string    `json:"cat"`
	Units   string    `json:"units"`
	Dec     int       `json:"dec"`
	Desc    string    `json:"desc"`
	X       string    `json:"x"`
	Y       string    `json:"y"`
	Flag    bool      `json:"flag"`
	Variant string    `json:"variant"`
	Twin    string    `json:"twin"`
	Min     *float64  `json:"min"`
	Max     *float64  `json:"max"`
	Axis    *rawAxis  `json:"axis"`
	Step    float64   `json:"step"`
	Grid    string    `json:"grid"`
	Snap    bool      `json:"snap"`
	Mirror  []string  `json:"mirror"`
	Special []Special `json:"special"`
	Alt     *Alt      `json:"alt"`
}

type rawSet struct {
	Calibration string             `json:"calibration"`
	Rom         string             `json:"rom"`
	Cars        []string           `json:"cars"`
	Categories  []Category         `json:"categories"`
	Axes        map[string]rawAxis `json:"axes"`
	Maps        []rawMap           `json:"maps"`
}

var (
	once   sync.Once
	loaded *Set
	loadEr error
)

// AE481 returns the definitions for the AE481 calibration.
func AE481() *Set {
	once.Do(func() { loaded, loadEr = parse(raw) })
	if loadEr != nil {
		panic("defs: embedded definitions are invalid: " + loadEr.Error())
	}
	return loaded
}

func parse(data []byte) (*Set, error) {
	var rs rawSet
	if err := json.Unmarshal(data, &rs); err != nil {
		return nil, err
	}
	s := &Set{Calibration: rs.Calibration, Rom: rs.Rom, Cars: rs.Cars, Categories: rs.Categories, byID: map[string]*Map{}}
	cats := map[string]bool{}
	for _, c := range rs.Categories {
		cats[c.ID] = true
	}
	raws := map[string]rawMap{}
	for _, m := range rs.Maps {
		if _, dup := raws[m.ID]; dup {
			return nil, fmt.Errorf("map %q is defined twice", m.ID)
		}
		raws[m.ID] = m
	}
	axis := func(owner, ref string) (*Axis, error) {
		if ref == "" {
			return nil, nil
		}
		if ref[0] == '@' {
			id := ref[1:]
			im, ok := raws[id]
			if !ok || im.Axis == nil {
				return nil, fmt.Errorf("map %q: axis map %q is not defined as an axis", owner, id)
			}
			return &Axis{Name: im.Axis.Name, Units: im.Units, Channel: im.Axis.Channel, Kind: KindIndex, MapID: id, Count: im.Axis.Count}, nil
		}
		ra, ok := rs.Axes[ref]
		if !ok {
			return nil, fmt.Errorf("map %q: unknown axis %q", owner, ref)
		}
		a := &Axis{Name: ra.Name, Units: ra.Units, Channel: ra.Channel}
		switch {
		case len(ra.Labels) > 0:
			a.Kind, a.Labels, a.Count = KindLabels, ra.Labels, len(ra.Labels)
		case len(ra.Values) > 0:
			a.Kind, a.Values, a.Count = KindValues, ra.Values, len(ra.Values)
		case ra.From != nil && ra.Step != nil && ra.Count > 0:
			a.Kind, a.Count = KindValues, ra.Count
			a.Values = make([]float64, ra.Count)
			for i := range a.Values {
				a.Values[i] = math.Round((*ra.From+float64(i)**ra.Step)*1e4) / 1e4
			}
		default:
			return nil, fmt.Errorf("axis %q has no values", ref)
		}
		if a.Kind == KindValues && grid.Monotonic(a.Values) == 0 {
			return nil, fmt.Errorf("axis %q is not monotonic", ref)
		}
		return a, nil
	}
	for _, rm := range rs.Maps {
		if !cats[rm.Cat] {
			return nil, fmt.Errorf("map %q: unknown category %q", rm.ID, rm.Cat)
		}
		m := &Map{ID: rm.ID, Name: rm.Name, Cat: rm.Cat, Units: rm.Units, Dec: rm.Dec, Desc: rm.Desc, Flag: rm.Flag, Variant: rm.Variant, Twin: rm.Twin, Min: rm.Min, Max: rm.Max, Known: true,
			Step: rm.Step, Grid: rm.Grid, Snap: rm.Snap, Mirror: rm.Mirror, Special: rm.Special}
		if m.Grid != "" && m.Grid != "recip256" {
			return nil, fmt.Errorf("map %q: unknown grid %q", rm.ID, m.Grid)
		}
		for _, id := range m.Mirror {
			if _, ok := raws[id]; !ok {
				return nil, fmt.Errorf("map %q: mirror %q is not defined", rm.ID, id)
			}
		}
		var err error
		if m.X, err = axis(rm.ID, rm.X); err != nil {
			return nil, err
		}
		if m.Y, err = axis(rm.ID, rm.Y); err != nil {
			return nil, err
		}
		if rm.Axis != nil {
			if rm.X != "" || rm.Y != "" || rm.Axis.Count < 2 {
				return nil, fmt.Errorf("map %q: an axis map needs a count and no axes of its own", rm.ID)
			}
			m.IsAxis = true
			m.axisName, m.axisChannel = rm.Axis.Name, rm.Axis.Channel
			// An axis map is a 1 x N row whose positions are simply numbered.
			m.X = &Axis{Name: "Breakpoint", Kind: KindLabels, Count: rm.Axis.Count, Labels: numbered(rm.Axis.Count)}
		}
		if rm.Twin != "" {
			if _, ok := raws[rm.Twin]; !ok {
				return nil, fmt.Errorf("map %q: twin %q is not defined", rm.ID, rm.Twin)
			}
		}
		if a := rm.Alt; a != nil {
			if a.Rows < 1 || a.Cols < 1 || a.Note == "" || (a.Rows == m.Rows() && a.Cols == m.Cols()) || m.IsAxis {
				return nil, fmt.Errorf("map %q: a second size needs rows, columns and a note, must differ from the first, and is not for an axis map", rm.ID)
			}
			m.Alt = a
		}
		s.Maps = append(s.Maps, m)
		s.byID[m.ID] = m
	}
	return s, nil
}

func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprint(i + 1)
	}
	return out
}

// Map returns the definition of a map, or nil.
func (s *Set) Map(id string) *Map { return s.byID[id] }

// Describe returns the definition for a map of a tune. Maps this tool has no
// definition for get a generic description so they can still be shown.
func (s *Set) Describe(tm *tune.Map) *Map {
	if m := s.byID[tm.ID]; m != nil {
		return m
	}
	m := &Map{ID: tm.ID, Name: tm.ID, Cat: "other", Units: tm.Units}
	// Every axis map in the published files is a single row whose id ends
	// in "_index". A map of that shape without a description is treated as
	// one, so that editing it is checked for keeping its order.
	if strings.HasSuffix(tm.ID, "_index") && tm.Rows() == 1 && tm.Cols() > 1 {
		m.IsAxis = true
	}
	if tm.Cols() > 1 {
		m.X = &Axis{Name: "Column", Kind: KindLabels, Count: tm.Cols(), Labels: numbered(tm.Cols())}
	}
	if tm.Rows() > 1 {
		m.Y = &Axis{Name: "Row", Kind: KindLabels, Count: tm.Rows(), Labels: numbered(tm.Rows())}
	}
	return m
}

// Supports reports whether a tune's calibration id is the one these
// definitions were written for.
func (s *Set) Supports(calID string) bool { return calID == s.Calibration }

// Unexpected says what a tune of the supported calibration names that this
// set of definitions was not made for: its ROM, its car, or both. It
// returns "" for a tune that names the ROM and one of the cars of the set.
// The definitions (what each map means, its axes and its limits) were made
// and checked for that ROM; for another one nothing says that they hold.
func (s *Set) Unexpected(t *tune.File) string {
	var parts []string
	if rom := t.RomID(); rom != s.Rom {
		parts = append(parts, fmt.Sprintf("ROM %q", rom))
	}
	car, known := t.CarID(), false
	for _, c := range s.Cars {
		known = known || c == car
	}
	if !known {
		parts = append(parts, fmt.Sprintf("car %q", car))
	}
	return strings.Join(parts, " and ")
}

// AxisValues resolves the numeric breakpoints of an axis for a given tune.
// Label axes have none and return nil.
func (s *Set) AxisValues(t *tune.File, a *Axis) ([]float64, error) {
	if a == nil {
		return nil, nil
	}
	switch a.Kind {
	case KindValues:
		return a.Values, nil
	case KindLabels:
		return nil, nil
	case KindIndex:
		im := t.Map(a.MapID)
		if im == nil {
			return nil, fmt.Errorf("axis map %q is missing from the tune", a.MapID)
		}
		if im.Rows() != 1 {
			return nil, fmt.Errorf("axis map %q is not a single row", a.MapID)
		}
		v := im.Values()[0]
		for _, x := range v {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, fmt.Errorf("axis map %q holds a value that is not a number", a.MapID)
			}
		}
		if grid.Monotonic(v) == 0 {
			return nil, fmt.Errorf("axis map %q is not strictly increasing or decreasing", a.MapID)
		}
		return v, nil
	}
	return nil, fmt.Errorf("unknown axis kind %q", a.Kind)
}

// Severity of a compatibility finding.
const (
	Info  = "info"
	Warn  = "warn"
	Error = "error"
)

// Kinds of issue that callers treat as a group.
const (
	ShapeMismatch = "shape-mismatch" // a defined table has different dimensions
	SecondSize    = "second-size"    // a defined table has the second size its definition names
	NoDefinition  = "no-definition"  // the file holds a map this tool has no definition for
	NotInFile     = "not-in-file"    // a defined map is absent from the file
)

// Issue is one finding from checking a tune against the definitions.
type Issue struct {
	Severity string `json:"severity"`
	MapID    string `json:"mapId,omitempty"`
	Message  string `json:"message"`
	Kind     string `json:"kind,omitempty"`
}

// Report is the result of checking a tune against the definitions.
type Report struct {
	Supported bool            `json:"supported"` // the calibration is the one this tool is built for
	Issues    []Issue         `json:"issues"`
	Usable    map[string]bool `json:"-"` // maps whose shape, units and axes match their definition
	// Kept names the maps that are held in their second size, each with
	// the reason it is kept as it is: shown and written back, not edited.
	Kept map[string]string `json:"-"`
}

// Check compares a tune with the definitions. A map is usable for analysis
// only when its shape and units are the expected ones and its axes resolve;
// everything else can still be viewed, and is always preserved on save.
func (s *Set) Check(t *tune.File) *Report {
	r := &Report{Usable: map[string]bool{}, Kept: map[string]string{}}
	add := func(sev, id, format string, a ...any) {
		r.Issues = append(r.Issues, Issue{Severity: sev, MapID: id, Message: fmt.Sprintf(format, a...)})
	}
	r.Supported = s.Supports(t.CalID())
	if !r.Supported {
		add(Error, "", "this file is for calibration %q; this tool only works with %s (1999 JDM Impreza WRX, EJ207)", t.CalID(), s.Calibration)
	}
	if car := t.CarID(); r.Supported {
		known := false
		for _, c := range s.Cars {
			known = known || c == car
		}
		if !known {
			add(Warn, "", "the file names vehicle %q, which is not one this tool expects for %s", car, s.Calibration)
		}
	}
	if rom := t.RomID(); r.Supported && rom != s.Rom {
		add(Warn, "", "the file names ROM %q; %s is expected", rom, s.Rom)
	}
	seen := map[string]bool{}
	for _, tm := range t.Maps {
		seen[tm.ID] = true
		d := s.byID[tm.ID]
		if d == nil {
			add(Info, tm.ID, "no definition for this map; it is shown as plain numbers and left untouched by automatic tuning")
			r.Issues[len(r.Issues)-1].Kind = NoDefinition
			continue
		}
		ok := true
		if tm.Rows() != d.Rows() || tm.Cols() != d.Cols() {
			if a := d.Alt; a != nil && tm.Rows() == a.Rows && tm.Cols() == a.Cols {
				add(Info, tm.ID, "size is %d×%d; the description here is for %d×%d. %s", tm.Rows(), tm.Cols(), d.Rows(), d.Cols(), a.Note)
				r.Issues[len(r.Issues)-1].Kind = SecondSize
				r.Kept[tm.ID] = fmt.Sprintf("it is %d×%d in this file, and the description here is for %d×%d. %s", tm.Rows(), tm.Cols(), d.Rows(), d.Cols(), a.Note)
			} else {
				add(Warn, tm.ID, "size is %d×%d but %d×%d is expected", tm.Rows(), tm.Cols(), d.Rows(), d.Cols())
				r.Issues[len(r.Issues)-1].Kind = ShapeMismatch
			}
			ok = false
		}
		if tm.Units != d.Units {
			add(Warn, tm.ID, "units are %q but %q is expected", tm.Units, d.Units)
			ok = false
		}
		r.Usable[tm.ID] = ok
	}
	// Axes must resolve for a map to be usable.
	for _, d := range s.Maps {
		if !r.Usable[d.ID] {
			continue
		}
		for _, a := range []*Axis{d.X, d.Y} {
			if a == nil || a.Kind != KindIndex {
				continue
			}
			if !r.Usable[a.MapID] {
				add(Warn, d.ID, "its axis map %q is missing or unexpected", a.MapID)
				r.Usable[d.ID] = false
				continue
			}
			if _, err := s.AxisValues(t, a); err != nil {
				add(Warn, d.ID, "%v", err)
				r.Usable[d.ID] = false
			}
		}
	}
	var missing []string
	for _, d := range s.Maps {
		if !seen[d.ID] {
			missing = append(missing, d.ID)
		}
	}
	sort.Strings(missing)
	for _, id := range missing {
		add(Info, id, "this map is not in the file")
		r.Issues[len(r.Issues)-1].Kind = NotInFile
	}
	return r
}

// AxisUse describes how an axis map is used, for display.
func (m *Map) AxisUse() (name, channel string) { return m.axisName, m.axisChannel }

// Bounds returns the editing limits for a map: the definition's own, or wide
// defaults by unit when it has none. The limits are sanity checks against
// typing mistakes, not tuning advice.
func (m *Map) Bounds() (lo, hi float64) {
	lo, hi = math.Inf(-1), math.Inf(1)
	switch m.Units {
	case "%":
		lo, hi = -100, 400
	case "rpm":
		lo, hi = 0, 16000
	case "km/h":
		lo, hi = 0, 510
	case "°C":
		lo, hi = -60, 260
	case "kPa":
		lo, hi = -300, 600
	case "λ":
		lo, hi = 0.5, 1.5
	case "°", "°BTDC", "°ATDC":
		lo, hi = -60, 90
	case "V":
		lo, hi = 0, 20
	case "ms":
		lo, hi = 0, 100000
	case "g/s":
		lo, hi = 0, 700
	case "g/rev":
		lo, hi = 0, 12
	}
	if m.Flag {
		lo, hi = 0, 1
	}
	if m.Min != nil {
		lo = *m.Min
	}
	if m.Max != nil {
		hi = *m.Max
	}
	return lo, hi
}
