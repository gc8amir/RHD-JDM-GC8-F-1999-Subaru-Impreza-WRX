package defs

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/tune"
)

func TestEmbeddedDefinitions(t *testing.T) {
	s := AE481()
	if s.Calibration != "AE481" || len(s.Maps) < 150 {
		t.Fatalf("calibration %q with %d maps", s.Calibration, len(s.Maps))
	}
	cats := map[string]bool{}
	for _, c := range s.Categories {
		cats[c.ID] = true
	}
	for _, m := range s.Maps {
		if m.Name == "" || !cats[m.Cat] {
			t.Errorf("%s: missing name or category", m.ID)
		}
		for _, a := range []*Axis{m.X, m.Y} {
			if a == nil {
				continue
			}
			if a.Count < 2 {
				t.Errorf("%s: axis %q has %d points", m.ID, a.Name, a.Count)
			}
			switch a.Kind {
			case KindIndex:
				im := s.Map(a.MapID)
				if im == nil || !im.IsAxis || im.Cols() != a.Count {
					t.Errorf("%s: bad axis map %q", m.ID, a.MapID)
				}
			case KindValues:
				if len(a.Values) != a.Count {
					t.Errorf("%s: axis %q count mismatch", m.ID, a.Name)
				}
			case KindLabels:
				if len(a.Labels) != a.Count {
					t.Errorf("%s: axis %q label count mismatch", m.ID, a.Name)
				}
			default:
				t.Errorf("%s: axis kind %q", m.ID, a.Kind)
			}
		}
		if lo, hi := m.Bounds(); !(lo < hi) {
			t.Errorf("%s: bounds %v..%v", m.ID, lo, hi)
		}
		if m.Twin != "" && s.Map(m.Twin) == nil {
			t.Errorf("%s: twin %q missing", m.ID, m.Twin)
		}
	}
	// The MAF voltage axis is the one the whole airflow analysis rests on.
	maf := s.Map("maf_scale")
	if maf == nil || maf.X == nil || maf.X.Count != 64 || maf.X.Values[1] != 0.08 || maf.X.Values[63] != 5.04 || maf.X.Channel != "maf_v" {
		t.Errorf("maf_scale axis = %+v", maf.X)
	}
	// Grids.
	if v, ok := s.Map("wg_base").OnGrid(35.0); !ok || math.Abs(v-35.15625) > 1e-9 {
		t.Errorf("wg_base grid: 35.0 -> %v, %v", v, ok)
	}
	if v, ok := s.Map("pe_initial").OnGrid(0.80); !ok || math.Abs(v-256.0/320) > 1e-12 {
		t.Errorf("pe_initial grid: 0.80 -> %v, %v", v, ok)
	}
	if v, _ := s.Map("pe_initial").OnGrid(1.05); v != 1 {
		t.Errorf("pe_initial grid: 1.05 -> %v, want the lean end of the scale (1.0)", v)
	}
	if _, ok := s.Map("maf_scale").OnGrid(12.34); ok {
		t.Error("maf_scale should have no grid")
	}
	// One step up or down stays on the grid.
	wg := s.Map("wg_base")
	if v, ok := wg.StepFrom(35.15625, 1); !ok || math.Abs(v-35.546875) > 1e-9 {
		t.Errorf("wg_base one step up from 35.15625 = %v, %v", v, ok)
	}
	if v, ok := wg.StepFrom(35.0, -2); !ok || math.Abs(v-34.375) > 1e-9 {
		t.Errorf("wg_base two steps down from 35.0 (nearest grid point 35.15625) = %v, %v", v, ok)
	}
	// On the reciprocal scale a larger value is one count less.
	pe := s.Map("pe_initial")
	if v, ok := pe.StepFrom(256.0/320, 1); !ok || math.Abs(v-256.0/319) > 1e-12 {
		t.Errorf("pe_initial one step up from 0.8 = %v, %v", v, ok)
	}
	if v, ok := pe.StepFrom(256.0/320, -1); !ok || math.Abs(v-256.0/321) > 1e-12 {
		t.Errorf("pe_initial one step down from 0.8 = %v, %v", v, ok)
	}
	if v, ok := pe.StepFrom(1, 5); !ok || v != 1 {
		t.Errorf("pe_initial cannot go above 1.0: %v, %v", v, ok)
	}
	for _, v := range []float64{0.75, 0.801, 0.9, 1} {
		up, _ := pe.StepFrom(v, 1)
		down, _ := pe.StepFrom(v, -1)
		if g, _ := pe.OnGrid(up); g != up {
			t.Errorf("pe_initial step up from %v = %v is off the grid", v, up)
		}
		if g, _ := pe.OnGrid(down); g != down || down >= up && v < 1 {
			t.Errorf("pe_initial step down from %v = %v (up = %v)", v, down, up)
		}
	}
	if _, ok := s.Map("maf_scale").StepFrom(12.34, 1); ok {
		t.Error("maf_scale has no grid to step on")
	}
	if n := s.Map("speed_limit").SpecialNote(510); n == "" {
		t.Error("speed_limit 510 should be a special value")
	}
	if len(s.Map("base_spark_mt").Mirror) != 2 || s.Map("base_spark_mt").Snap {
		t.Errorf("base_spark_mt: mirror %v snap %v", s.Map("base_spark_mt").Mirror, s.Map("base_spark_mt").Snap)
	}
	if !s.Supports("AE481") || s.Supports("AE480") {
		t.Error("Supports is wrong")
	}
}

// TestRealTunes checks the definitions against real tune files when a
// directory of them is supplied. The files themselves are not part of this
// repository.
func TestRealTunes(t *testing.T) {
	dir := os.Getenv("GC8TUNE_REAL_TUNES")
	if dir == "" {
		t.Skip("set GC8TUNE_REAL_TUNES to a directory of .tune files to run")
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(p) == ".tune" {
			files = append(files, p)
		}
		return nil
	})
	if len(files) == 0 {
		t.Fatalf("no .tune files under %s", dir)
	}
	s := AE481()
	checked := 0
	defer func() {
		if checked == 0 {
			t.Errorf("no AE481 tune among %d files", len(files))
		}
	}()
	for _, p := range files {
		f, err := tune.Load(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		r := s.Check(f)
		if f.CalID() != "AE481" {
			// Files for other cars must be turned away, not half-understood.
			if r.Supported {
				t.Errorf("%s (%s) reported as supported", filepath.Base(p), f.CalID())
			}
			continue
		}
		checked++
		if !r.Supported {
			t.Errorf("%s: not supported", filepath.Base(p))
		}
		for _, is := range r.Issues {
			t.Errorf("%s: %s %s: %s", filepath.Base(p), is.Severity, is.MapID, is.Message)
		}
		usable := 0
		for _, ok := range r.Usable {
			if ok {
				usable++
			}
		}
		if usable != len(f.Maps) {
			t.Errorf("%s: %d of %d maps usable", filepath.Base(p), usable, len(f.Maps))
		}
		for _, m := range s.Maps {
			for _, a := range []*Axis{m.X, m.Y} {
				if _, err := s.AxisValues(f, a); err != nil {
					t.Errorf("%s: %s: %v", filepath.Base(p), m.ID, err)
				}
			}
			// Every value in the real files must lie inside the editing
			// bounds, otherwise the bounds are wrong.
			tm := f.Map(m.ID)
			lo, hi := m.Bounds()
			for r := 0; r < tm.Rows(); r++ {
				for c := 0; c < tm.Cols(); c++ {
					v := tm.Value(r, c)
					if tm.Text(r, c) == "inf" {
						continue
					}
					if v < lo || v > hi {
						t.Errorf("%s: %s[%d][%d] = %v is outside the bounds %v..%v", filepath.Base(p), m.ID, r, c, v, lo, hi)
					}
					// A grid must reproduce every published value exactly,
					// otherwise it is not the ECU's grid.
					if g, ok := m.OnGrid(v); ok {
						if tok, err := tm.Format(r, c, g); err != nil || tok != tm.Text(r, c) {
							t.Errorf("%s: %s[%d][%d] = %s is not on the map's grid (nearest grid value formats as %s)", filepath.Base(p), m.ID, r, c, tm.Text(r, c), tok)
						}
					}
				}
			}
		}
	}
}

// A map and the copies that are kept in step with it take the same values:
// same range, same value steps, same number of decimals. Otherwise a value
// typed into one could reach another that would have refused it. And every
// described map has a lower limit and, where its unit gives one, an upper
// limit; the few that are left open above are closed by the program's
// backstop when a value is typed.
func TestCopiesShareTheRulesOfTheirMap(t *testing.T) {
	set := AE481()
	groups := 0
	for _, m := range set.Maps {
		for _, id := range m.Mirror {
			groups++
			p := set.Map(id)
			if p == nil {
				t.Errorf("%s is kept in step with %s, which has no description", m.ID, id)
				continue
			}
			lo, hi := m.Bounds()
			plo, phi := p.Bounds()
			if lo != plo || hi != phi {
				t.Errorf("%s accepts %v to %v, its copy %s accepts %v to %v", m.ID, lo, hi, id, plo, phi)
			}
			if m.Step != p.Step || m.Grid != p.Grid || m.Snap != p.Snap || m.Dec != p.Dec || m.Units != p.Units {
				t.Errorf("%s and its copy %s differ in value steps, decimals or units", m.ID, id)
			}
		}
	}
	if groups == 0 {
		t.Fatal("no map is kept in step with another; the definitions lost their mirror groups")
	}
	for _, m := range set.Maps {
		lo, _ := m.Bounds()
		if math.IsInf(lo, 0) {
			t.Errorf("%s (%s) has no lower limit", m.ID, m.Units)
		}
	}
}

// "Axis breakpoints that can be changed are maps of their own: one-row maps
// with ids ending in _index" (tune-file-format.md), and they are locked
// unless expert mode is on and kept in order (safety-and-limits.md). Both
// rest on the description marking every such map as an axis. The vendor's
// own definitions read the boundaries of the power-mode delay bands
// (pe_delay_index) as the index of the delay map; this program's did not,
// so they could be edited freely and put out of order.
func TestEveryIndexMapIsAnAxis(t *testing.T) {
	s := AE481()
	n := 0
	for _, m := range s.Maps {
		if !strings.HasSuffix(m.ID, "_index") {
			continue
		}
		n++
		if !m.IsAxis {
			t.Errorf("%s (%q) ends in _index but is not described as an axis: it is not locked and its order is not kept", m.ID, m.Name)
		}
	}
	if n != 19 {
		t.Errorf("%d maps with an id ending in _index; the published files hold nineteen", n)
	}
}
