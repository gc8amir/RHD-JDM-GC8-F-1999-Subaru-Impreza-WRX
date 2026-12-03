package sim

import (
	"bytes"
	"strings"
	"testing"

	"gc8tune/internal/defs"
	"gc8tune/internal/grid"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

func TestSyntheticTuneIsWellFormed(t *testing.T) {
	src := Tune(TuneOptions{})
	f, err := tune.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.Bytes(), src) {
		t.Fatal("synthetic tune does not round-trip")
	}
	if !strings.Contains(f.Meta("Comments"), Marker) {
		t.Fatal("marker missing")
	}
	c := model.Bind(f)
	if !c.Supported() {
		t.Fatal("not supported")
	}
	for _, is := range c.Report.Issues {
		t.Errorf("%s %s: %s", is.Severity, is.MapID, is.Message)
	}
	d := defs.AE481()
	if len(f.Maps) != len(d.Maps) {
		t.Fatalf("%d maps, want %d", len(f.Maps), len(d.Maps))
	}
	for _, m := range d.Maps {
		if c.Table(m.ID) == nil {
			t.Errorf("%s not usable", m.ID)
			continue
		}
		tm := f.Map(m.ID)
		lo, hi := m.Bounds()
		for r := 0; r < tm.Rows(); r++ {
			for col := 0; col < tm.Cols(); col++ {
				if tm.Text(r, col) == "inf" {
					continue
				}
				if v := tm.Value(r, col); v < lo || v > hi {
					t.Errorf("%s[%d][%d] = %v outside %v..%v", m.ID, r, col, v, lo, hi)
				}
				if tm.Decimals(r, col) != m.Dec {
					t.Errorf("%s decimals = %d, want %d", m.ID, tm.Decimals(r, col), m.Dec)
				}
			}
		}
	}
	if grid.Monotonic(f.Map("maf_scale").Values()[0]) != grid.Ascending {
		t.Error("synthetic MAF curve is not strictly increasing")
	}
	// Spot checks of the model on known synthetic values.
	if a := c.Airflow(0.3); a != 0 {
		t.Errorf("airflow below the bias should be zero, got %v", a)
	}
	if a, want := c.Airflow(3.0), SynthAirflow(3.0); a < want-0.1 || a > want+0.1 {
		t.Errorf("airflow(3.0 V) = %v, want %v", a, want)
	}
	if got := c.PE(3000, 2.0, 80); got != model.PEOn {
		t.Errorf("PE state = %v", got)
	}
	if got := c.PE(3000, 0.6, 10); got != model.PEOff {
		t.Errorf("PE state = %v", got)
	}
	if got := c.PE(3000, 2.0, 10); got != model.PEMaybe {
		t.Errorf("PE state = %v", got)
	}
	if w := c.WarmECT(); w != 70 {
		t.Errorf("warm ECT = %v", w)
	}
	if rc, ok := c.RevCut(); !ok || rc != 7500 {
		t.Errorf("rev cut = %v %v", rc, ok)
	}
	if c.UsesSpeedDensity() {
		t.Error("speed density should be off")
	}
}
