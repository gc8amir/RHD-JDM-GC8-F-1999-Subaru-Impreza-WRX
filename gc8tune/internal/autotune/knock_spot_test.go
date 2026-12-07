package autotune

import (
	"math"
	"testing"

	"gc8tune/internal/grid"
)

// How far along an axis a reading lies is counted in cells, past the ends of
// the axis too, and on an axis that runs downwards as well.
func TestSpotCountsCellsAlongAnAxisAlsoPastItsEnds(t *testing.T) {
	up := []float64{800, 1200, 1600, 2000, 2400}
	down := []float64{2400, 2000, 1600, 1200, 800}
	for _, tc := range []struct {
		axis []float64
		v    float64
		want float64
	}{
		{up, 800, 0}, {up, 1000, 0.5}, {up, 2400, 4}, {up, 2300, 3.75},
		{up, 2600, 4.5}, {up, 3200, 6}, {up, 600, -0.5}, {up, 0, -2},
		{down, 2400, 0}, {down, 2200, 0.5}, {down, 800, 4},
		{down, 3200, -2}, {down, 0, 6},
		{[]float64{1000}, 5000, 0},
	} {
		p, err := grid.Locate(tc.axis, tc.v)
		if err != nil {
			t.Fatal(err)
		}
		if got := along(tc.axis, p, tc.v); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%.0f on the axis %v lies %.3f cells along it, want %.3f", tc.v, tc.axis, got, tc.want)
		}
	}
	// A reading that is off any scale is far from everything, and nothing
	// breaks on it.
	p, err := grid.Locate(up, math.Inf(1))
	if err != nil {
		t.Fatal(err)
	}
	if far := (spot{along(up, p, math.Inf(1)), 3}); nextTo(far, spot{4, 3}) || nextTo(far, far) {
		t.Errorf("a reading without end counts as next to something: %+v", far)
	}
	for _, tc := range []struct {
		a, b spot
		want bool
	}{
		{spot{5, 5}, spot{5, 5}, true},
		{spot{5, 5}, spot{6, 5}, true},
		{spot{5, 5}, spot{5, 4}, true},
		{spot{5, 5}, spot{6, 6}, true},
		{spot{5.2, 5.9}, spot{4.3, 5.1}, true},
		{spot{5, 5}, spot{6.01, 5}, false},
		{spot{5, 5}, spot{5, 3.99}, false},
		{spot{5, 5}, spot{7, 5}, false},
		{spot{5, 5}, spot{5, 7}, false},
		{spot{15, 5}, spot{17, 5}, false},
		{spot{-0.6, 5}, spot{0.5, 5}, false},
	} {
		if got := nextTo(tc.a, tc.b); got != tc.want {
			t.Errorf("%+v and %+v count as close together: %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := nextTo(tc.b, tc.a); got != tc.want {
			t.Errorf("%+v and %+v count as close together: %v, want %v", tc.b, tc.a, got, tc.want)
		}
	}
}
