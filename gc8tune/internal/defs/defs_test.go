package defs

import (
	"os"
	"path/filepath"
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
				}
			}
		}
	}
}
