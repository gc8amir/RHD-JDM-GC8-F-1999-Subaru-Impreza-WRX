// Package grid holds the numeric building blocks shared by the map viewer and
// the auto-tune modules: breakpoint lookup, linear and bilinear
// interpolation in the form an ECU performs it, the matching interpolation
// weights (used to attribute a logged sample to the table cells that produced
// it), and a few robust statistics.
package grid

import (
	"errors"
	"math"
	"sort"
)

// Direction of a breakpoint axis.
const (
	Ascending    = 1
	Descending   = -1
	NotMonotonic = 0
)

// Monotonic reports whether axis is strictly ascending, strictly descending
// or neither. Axes with fewer than two points are ascending by convention.
func Monotonic(axis []float64) int {
	if len(axis) < 2 {
		return Ascending
	}
	up, down := true, true
	for i := 1; i < len(axis); i++ {
		if !(axis[i] > axis[i-1]) {
			up = false
		}
		if !(axis[i] < axis[i-1]) {
			down = false
		}
	}
	switch {
	case up:
		return Ascending
	case down:
		return Descending
	}
	return NotMonotonic
}

// Position is where a value falls on a breakpoint axis: between points Index
// and Index+1, Frac of the way to the upper one. Clamped is -1 or +1 when the
// value was outside the axis and has been limited to its first or last point,
// which is what an ECU table lookup does.
type Position struct {
	Index   int
	Frac    float64
	Clamped int
}

// ErrAxis is returned for axes that cannot be searched.
var ErrAxis = errors.New("grid: axis is not strictly monotonic")

// Locate finds x on a strictly monotonic axis (either direction).
func Locate(axis []float64, x float64) (Position, error) {
	n := len(axis)
	if n == 0 {
		return Position{}, errors.New("grid: empty axis")
	}
	if n == 1 {
		return Position{}, nil
	}
	dir := Monotonic(axis)
	if dir == NotMonotonic {
		return Position{}, ErrAxis
	}
	if math.IsNaN(x) {
		return Position{}, errors.New("grid: lookup value is NaN")
	}
	below := func(a, b float64) bool { // a strictly before b along the axis
		if dir == Ascending {
			return a < b
		}
		return a > b
	}
	if !below(axis[0], x) { // at or before the first point
		p := Position{Index: 0}
		if below(x, axis[0]) {
			p.Clamped = -1
		}
		return p, nil
	}
	if !below(x, axis[n-1]) { // at or past the last point
		p := Position{Index: n - 2, Frac: 1}
		if below(axis[n-1], x) {
			p.Clamped = 1
		}
		return p, nil
	}
	// First index whose point is not before x; the segment starts one earlier.
	hi := sort.Search(n, func(i int) bool { return !below(axis[i], x) })
	lo := hi - 1
	f := (x - axis[lo]) / (axis[hi] - axis[lo])
	if f >= 1 { // exactly on a breakpoint: express it as the start of the next segment
		if hi <= n-2 {
			return Position{Index: hi}, nil
		}
		return Position{Index: lo, Frac: 1}, nil
	}
	return Position{Index: lo, Frac: f}, nil
}

// Interp1 looks x up in a one-dimensional table.
func Interp1(axis, values []float64, x float64) (float64, error) {
	if len(axis) != len(values) {
		return 0, errors.New("grid: axis and values differ in length")
	}
	p, err := Locate(axis, x)
	if err != nil {
		return 0, err
	}
	if len(values) == 1 {
		return values[0], nil
	}
	return values[p.Index]*(1-p.Frac) + values[p.Index+1]*p.Frac, nil
}

// Cell is one table cell with the share of a sample attributed to it.
type Cell struct {
	Row, Col int
	Weight   float64
}

// Weights1 returns the (up to two) cells of a one-dimensional table that
// determine its output at x, with their interpolation weights (summing to 1).
func Weights1(axis []float64, x float64) ([]Cell, Position, error) {
	p, err := Locate(axis, x)
	if err != nil {
		return nil, p, err
	}
	if len(axis) == 1 {
		return []Cell{{Col: 0, Weight: 1}}, p, nil
	}
	out := make([]Cell, 0, 2)
	if w := 1 - p.Frac; w > 0 {
		out = append(out, Cell{Col: p.Index, Weight: w})
	}
	if p.Frac > 0 {
		out = append(out, Cell{Col: p.Index + 1, Weight: p.Frac})
	}
	return out, p, nil
}

// Weights2 returns the (up to four) cells of a table that determine its
// output at (y on the row axis, x on the column axis), with bilinear weights.
func Weights2(rowAxis, colAxis []float64, y, x float64) ([]Cell, Position, Position, error) {
	pr, err := Locate(rowAxis, y)
	if err != nil {
		return nil, pr, Position{}, err
	}
	pc, err := Locate(colAxis, x)
	if err != nil {
		return nil, pr, pc, err
	}
	type part struct {
		i int
		w float64
	}
	split := func(p Position, n int) []part {
		if n == 1 {
			return []part{{0, 1}}
		}
		var ps []part
		if w := 1 - p.Frac; w > 0 {
			ps = append(ps, part{p.Index, w})
		}
		if p.Frac > 0 {
			ps = append(ps, part{p.Index + 1, p.Frac})
		}
		return ps
	}
	var out []Cell
	for _, r := range split(pr, len(rowAxis)) {
		for _, c := range split(pc, len(colAxis)) {
			out = append(out, Cell{Row: r.i, Col: c.i, Weight: r.w * c.w})
		}
	}
	return out, pr, pc, nil
}

// Interp2 looks (y, x) up in a rows x cols table.
func Interp2(rowAxis, colAxis []float64, z [][]float64, y, x float64) (float64, error) {
	if len(z) != len(rowAxis) || len(z) == 0 || len(z[0]) != len(colAxis) {
		return 0, errors.New("grid: table does not match its axes")
	}
	cells, _, _, err := Weights2(rowAxis, colAxis, y, x)
	if err != nil {
		return 0, err
	}
	var s float64
	for _, c := range cells {
		s += z[c.Row][c.Col] * c.Weight
	}
	return s, nil
}

// InverseLocate finds where the output value v of a strictly monotonic
// one-dimensional table lies between its entries, i.e. it searches the table
// values instead of the axis. It is used to place a logged mass-airflow
// reading on the MAF scaling table without needing the sensor voltage.
func InverseLocate(values []float64, v float64) (Position, error) {
	return Locate(values, v)
}

// Accumulator collects weighted observations for one table cell.
type Accumulator struct {
	W, WX, WXX float64 // sum of weights, weights*x, weights*x*x
	N          int     // number of contributing samples
	Min, Max   float64
}

// Add records observation x with weight w (w <= 0 is ignored).
func (a *Accumulator) Add(x, w float64) {
	if !(w > 0) || math.IsNaN(x) || math.IsInf(x, 0) {
		return
	}
	if a.N == 0 || x < a.Min {
		a.Min = x
	}
	if a.N == 0 || x > a.Max {
		a.Max = x
	}
	a.W += w
	a.WX += w * x
	a.WXX += w * x * x
	a.N++
}

// Mean is the weighted mean (NaN when empty).
func (a *Accumulator) Mean() float64 {
	if a.W <= 0 {
		return math.NaN()
	}
	return a.WX / a.W
}

// Std is the weighted standard deviation (0 when fewer than two samples).
func (a *Accumulator) Std() float64 {
	if a.W <= 0 || a.N < 2 {
		return 0
	}
	m := a.WX / a.W
	v := a.WXX/a.W - m*m
	if v < 0 {
		v = 0
	}
	return math.Sqrt(v)
}

// Median returns the median of xs (NaN when empty). xs is not modified.
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// Isotonic returns the non-decreasing sequence closest to y in the weighted
// least-squares sense (pool-adjacent-violators). Weights <= 0 count as tiny.
// It is used to keep a corrected sensor curve monotonic without inventing a
// shape: values are only pooled where the proposal would have gone backwards.
func Isotonic(y, w []float64) []float64 {
	n := len(y)
	type block struct {
		sum, w float64
		n      int
	}
	blocks := make([]block, 0, n)
	for i := 0; i < n; i++ {
		wi := 1.0
		if w != nil {
			wi = w[i]
			if !(wi > 0) {
				wi = 1e-9
			}
		}
		blocks = append(blocks, block{y[i] * wi, wi, 1})
		for len(blocks) > 1 {
			a, b := blocks[len(blocks)-2], blocks[len(blocks)-1]
			if a.sum/a.w <= b.sum/b.w {
				break
			}
			blocks = blocks[:len(blocks)-2]
			blocks = append(blocks, block{a.sum + b.sum, a.w + b.w, a.n + b.n})
		}
	}
	out := make([]float64, 0, n)
	for _, b := range blocks {
		for k := 0; k < b.n; k++ {
			out = append(out, b.sum/b.w)
		}
	}
	return out
}

// Clamp limits x to [lo, hi].
func Clamp(x, lo, hi float64) float64 {
	if x < lo {
		return lo
	}
	if x > hi {
		return hi
	}
	return x
}

// RoundTo rounds x to the nearest multiple of step (step <= 0 returns x).
func RoundTo(x, step float64) float64 {
	if !(step > 0) {
		return x
	}
	return math.Round(x/step) * step
}
