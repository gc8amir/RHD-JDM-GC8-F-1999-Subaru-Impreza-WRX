package grid

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestLocateAscending(t *testing.T) {
	ax := []float64{800, 1200, 1600, 2000}
	for _, tc := range []struct {
		x       float64
		i       int
		f       float64
		clamped int
	}{
		{500, 0, 0, -1}, {800, 0, 0, 0}, {1000, 0, 0.5, 0}, {1200, 1, 0, 0},
		{1900, 2, 0.75, 0}, {2000, 2, 1, 0}, {2500, 2, 1, 1},
	} {
		p, err := Locate(ax, tc.x)
		if err != nil || p.Index != tc.i || !near(p.Frac, tc.f) || p.Clamped != tc.clamped {
			t.Errorf("Locate(%v) = %+v, %v; want {%d %v %d}", tc.x, p, err, tc.i, tc.f, tc.clamped)
		}
	}
}

func TestLocateDescending(t *testing.T) {
	// Sensor scale axes (for example temperature against voltage) run downwards.
	ax := []float64{205, 180, 142, 122}
	for _, tc := range []struct {
		x       float64
		i       int
		f       float64
		clamped int
	}{
		{300, 0, 0, -1}, {205, 0, 0, 0}, {192.5, 0, 0.5, 0}, {180, 1, 0, 0}, {122, 2, 1, 0}, {100, 2, 1, 1},
	} {
		p, err := Locate(ax, tc.x)
		if err != nil || p.Index != tc.i || !near(p.Frac, tc.f) || p.Clamped != tc.clamped {
			t.Errorf("Locate(%v) = %+v, %v; want {%d %v %d}", tc.x, p, err, tc.i, tc.f, tc.clamped)
		}
	}
}

func TestLocateRejects(t *testing.T) {
	if _, err := Locate([]float64{1, 2, 2, 3}, 2); err == nil {
		t.Error("repeated breakpoint accepted")
	}
	if _, err := Locate([]float64{1, 3, 2}, 2); err == nil {
		t.Error("non-monotonic axis accepted")
	}
	if _, err := Locate([]float64{1, 2}, math.NaN()); err == nil {
		t.Error("NaN accepted")
	}
	if _, err := Locate(nil, 1); err == nil {
		t.Error("empty axis accepted")
	}
	if p, err := Locate([]float64{5}, 99); err != nil || p.Index != 0 || p.Frac != 0 {
		t.Errorf("single point axis: %+v %v", p, err)
	}
}

func TestInterp(t *testing.T) {
	ax := []float64{0, 10, 20}
	v := []float64{1, 3, 7}
	for x, want := range map[float64]float64{-5: 1, 0: 1, 5: 2, 10: 3, 15: 5, 20: 7, 99: 7} {
		got, err := Interp1(ax, v, x)
		if err != nil || !near(got, want) {
			t.Errorf("Interp1(%v) = %v, %v; want %v", x, got, err, want)
		}
	}
	rows, cols := []float64{1000, 2000}, []float64{0.5, 1.5, 2.5}
	z := [][]float64{{10, 20, 30}, {30, 40, 50}}
	for _, tc := range []struct{ y, x, want float64 }{
		{1000, 0.5, 10}, {2000, 2.5, 50}, {1500, 1.0, 25}, {1250, 2.0, 30}, {500, 0, 10}, {9000, 9, 50},
	} {
		got, err := Interp2(rows, cols, z, tc.y, tc.x)
		if err != nil || !near(got, tc.want) {
			t.Errorf("Interp2(%v,%v) = %v, %v; want %v", tc.y, tc.x, got, err, tc.want)
		}
	}
	if _, err := Interp2(rows, cols, [][]float64{{1, 2, 3}}, 1, 1); err == nil {
		t.Error("mismatched table accepted")
	}
}

func TestWeightsSumToOneAndReproduceInterp(t *testing.T) {
	rows, cols := []float64{800, 1200, 1600, 2000}, []float64{0.5, 1.0, 2.0}
	z := [][]float64{{1, 2, 3}, {4, 5, 6}, {7, 8, 9}, {10, 11, 12}}
	for _, y := range []float64{700, 800, 950, 1200, 1999, 2000, 2400} {
		for _, x := range []float64{0.1, 0.5, 0.7, 1.0, 1.9, 2.0, 3.0} {
			cells, _, _, err := Weights2(rows, cols, y, x)
			if err != nil {
				t.Fatal(err)
			}
			var sum, val float64
			for _, c := range cells {
				if c.Weight <= 0 {
					t.Errorf("non-positive weight at (%v,%v): %+v", y, x, c)
				}
				sum += c.Weight
				val += c.Weight * z[c.Row][c.Col]
			}
			want, _ := Interp2(rows, cols, z, y, x)
			if !near(sum, 1) || !near(val, want) {
				t.Errorf("(%v,%v): weights sum %v, value %v want %v", y, x, sum, val, want)
			}
		}
	}
	cells, _, err := Weights1([]float64{0, 10}, 2.5)
	if err != nil || len(cells) != 2 || !near(cells[0].Weight, 0.75) || !near(cells[1].Weight, 0.25) {
		t.Errorf("Weights1: %+v %v", cells, err)
	}
}

func TestInverseLocate(t *testing.T) {
	maf := []float64{0, 2.01, 3.65, 5.33}
	p, err := InverseLocate(maf, 2.83)
	if err != nil || p.Index != 1 || !near(p.Frac, 0.5) {
		t.Errorf("%+v %v", p, err)
	}
}

func TestAccumulator(t *testing.T) {
	var a Accumulator
	if !math.IsNaN(a.Mean()) || a.Std() != 0 {
		t.Error("empty accumulator")
	}
	a.Add(1, 1)
	a.Add(3, 1)
	a.Add(100, 0)         // ignored
	a.Add(math.NaN(), 1)  // ignored
	a.Add(math.Inf(1), 1) // ignored
	if a.N != 2 || !near(a.Mean(), 2) || !near(a.Std(), 1) || a.Min != 1 || a.Max != 3 {
		t.Errorf("%+v mean=%v std=%v", a, a.Mean(), a.Std())
	}
	var b Accumulator
	b.Add(10, 3)
	b.Add(20, 1)
	if !near(b.Mean(), 12.5) {
		t.Errorf("weighted mean %v", b.Mean())
	}
}

func TestIsotonic(t *testing.T) {
	got := Isotonic([]float64{1, 3, 2, 4, 3.5, 5}, nil)
	want := []float64{1, 2.5, 2.5, 3.75, 3.75, 5}
	for i := range want {
		if !near(got[i], want[i]) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	already := []float64{1, 2, 3}
	for i, v := range Isotonic(already, []float64{1, 1, 1}) {
		if v != already[i] {
			t.Fatal("monotonic input must be unchanged")
		}
	}
	w := Isotonic([]float64{2, 1}, []float64{3, 1})
	if !near(w[0], 1.75) || !near(w[1], 1.75) {
		t.Fatalf("weighted pooling: %v", w)
	}
}

func TestSmallHelpers(t *testing.T) {
	if Median([]float64{3, 1, 2}) != 2 || Median([]float64{4, 1, 2, 3}) != 2.5 || !math.IsNaN(Median(nil)) {
		t.Error("median")
	}
	if Clamp(5, 0, 3) != 3 || Clamp(-1, 0, 3) != 0 || Clamp(2, 0, 3) != 2 {
		t.Error("clamp")
	}
	if !near(RoundTo(1.26, 0.5), 1.5) || !near(RoundTo(-1.26, 0.5), -1.5) || RoundTo(1.26, 0) != 1.26 {
		t.Error("round")
	}
	if Monotonic([]float64{1, 2, 3}) != Ascending || Monotonic([]float64{3, 2, 1}) != Descending || Monotonic([]float64{1, 1}) != NotMonotonic {
		t.Error("monotonic")
	}
}
