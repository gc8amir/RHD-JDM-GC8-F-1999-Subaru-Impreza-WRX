package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/defs"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// Tests for the findings of the second part of the fifth review run in the
// checks on a draft: a lowered load limit with a reference that lacks maps
// read at it, copies changed in step with their main map, a MAF limit of 0
// that the tune already holds, and a change the other way beside a
// difference the current tune carries.

// namedFor is the criterion of the tests that change every map: a finding
// that counts for the draft (one not carried over from the current tune) is
// about the map, names it among the differing maps it is worked out from,
// or lists it among the maps that differ.
func namedFor(fs []Finding, id, name string) (string, bool) {
	lists := []string{"Other maps differ from", "Changes the checks do not warn about"}
	for _, f := range fs {
		if f.Inherited {
			continue
		}
		if f.MapID == id {
			return f.Severity + ": " + f.Title, true
		}
		// A finding that is worked out from several maps and carries the
		// name of another one has to say that this map differs.
		for _, dep := range f.deps {
			if dep == id && strings.Contains(f.Detail, "these differ from") && strings.Contains(f.Detail, name) {
				return f.Severity + ": " + f.Title + " (named in the text)", true
			}
		}
		for _, l := range lists {
			if strings.HasPrefix(f.Title, l) && strings.Contains(f.Detail, name+" (") {
				return f.Severity + ": " + f.Title, true
			}
		}
	}
	return "", false
}

// numberCells returns the first and the last cell of m that hold a number.
func numberCells(m *tune.Map) (r0, c0, r1, c1 int, ok bool) {
	for r := 0; r < m.Rows(); r++ {
		for c := 0; c < m.Cols(); c++ {
			if v := m.Value(r, c); !math.IsNaN(v) && !math.IsInf(v, 0) {
				if !ok {
					r0, c0, ok = r, c, true
				}
				r1, c1 = r, c
			}
		}
	}
	return
}

// changesFor returns what the tests that change every map set a cell that
// holds v to: one step of the map's last decimal up and down, a large step
// up and down, and 0. A switch is turned the other way.
func changesFor(d *defs.Map, v float64) []float64 {
	if d.Flag {
		return []float64{1 - v}
	}
	step := math.Pow(10, -float64(d.Dec))
	big := math.Max(5*step, math.Abs(v)*0.2)
	return []float64{v + step, v - step, v + big, v - big, 0}
}

// setAll sets cell r,c of every map in ids to v, as the map editor does with
// "Keep in step". It reports whether every one of them changed.
func setAll(f *tune.File, ids []string, r, c int, v float64) bool {
	for _, id := range ids {
		m := f.Map(id)
		if m == nil {
			return false
		}
		before := m.Text(r, c)
		if _, err := m.Set(r, c, v); err != nil || m.Text(r, c) == before {
			return false
		}
	}
	return true
}

// A lowered load limit is judged through the maps that are read at it. Where
// the reference lacks one of them, or the axis it is read through, that map
// is compared with the current tune, as every other comparison is, and the
// finding names it: a reference that cannot be compared in a map must not
// weigh less than no reference at all.
//
// The draft lowers the load limit at 2000 rpm from 2.0 to 1.81 g/rev (9 %).
// Read at 1.81 g/rev the power-mode targets are 0.06 lambda leaner than at
// 2.0 g/rev. Compared with a complete reference, and with no reference, that
// is a serious finding.
func TestLintLoadLimitWithAReferenceLackingTheMapsReadAtIt(t *testing.T) {
	fc, cur := synth(t)
	fd := fc.Clone()
	setCell(t, fd, model.LoadMax, 0, 5, 1.81)
	draft := model.Bind(fd)
	load := func(fs []Finding) *Finding {
		f := finding(fs, "Load limit lowered", model.LoadMax)
		if f == nil {
			t.Fatalf("no finding about the load limit: %q", newFindings(fs))
		}
		return f
	}
	for name, ref := range map[string]*model.Cal{"a complete reference": cur, "no reference": nil} {
		f := load(LintDraft(draft, cur, ref))
		if f.Severity != Danger || !strings.Contains(f.Detail, "0.060 lambda leaner") {
			t.Fatalf("with %s the test needs a serious finding that shows 0.060 lambda: %s: %s", name, f.Severity, f.Detail)
		}
		if strings.Contains(f.Detail, "compared with the current tune instead") {
			t.Errorf("with %s no map read at the limit had to be compared with the current tune: %s", name, f.Detail)
		}
	}
	pe := []string{model.PEInitial, model.PEFinal, model.PESafe}
	var peNames []string
	for _, id := range pe {
		peNames = append(peNames, cur.Defs.Map(id).Name)
	}
	for _, lacking := range [][]string{{"pe_load_index"}, {"pe_rpm_index"}, pe, {model.PESafe}} {
		fs := LintDraft(draft, cur, refWithout(t, lacking...))
		if finding(fs, "Reference cannot be compared in every map", "") == nil {
			t.Fatalf("reference without %v: the warning that names the maps is missing", lacking)
		}
		f := load(fs)
		if f.Severity != Danger || !strings.Contains(f.Detail, "0.060 lambda leaner") {
			t.Errorf("the reference lacks %v: the lowered load limit is %s and does not show the 0.060 lambda that a complete reference and no reference both show: %s", lacking, f.Severity, f.Detail)
		}
		if strings.Contains(f.Detail, "0.000 lambda leaner") {
			t.Errorf("the reference lacks %v: the finding states a power-mode target \"up to 0.000 lambda leaner\" for maps it did not compare: %s", lacking, f.Detail)
		}
		// The maps that were compared with the current tune are named;
		// a map the reference holds is compared with the reference. The
		// fuel map is read through the axes of the power-mode maps.
		var want []string
		switch lacking[0] {
		case "pe_load_index", "pe_rpm_index":
			want = append(append(want, peNames...), cur.Defs.Map(model.FuelBase).Name)
		case model.PESafe:
			want = peNames[2:]
		default:
			want = peNames
		}
		if !strings.Contains(f.Detail, "those were compared with the current tune instead: "+strings.Join(want, "; ")+".") {
			t.Errorf("the reference lacks %v: the finding does not name %q as compared with the current tune: %s", lacking, want, f.Detail)
		}
	}
	// A map read at the limit that no side compared holds in this tune's
	// size is not compared, and named as such; no figure is given for it.
	// Without the tune the draft was made from, a reference that lacks the
	// fuel map leaves it so.
	fuel := cur.Defs.Map(model.FuelBase).Name
	f := load(Lint(draft, refWithout(t, model.FuelBase)))
	if !strings.Contains(f.Detail, "Not compared, because they cannot be read on both sides in the same size: "+fuel+".") || strings.Contains(f.Detail, "less fuel compensation") || !strings.Contains(f.Detail, "0.060 lambda leaner") {
		t.Errorf("the reference lacks the fuel map and the current tune is not known: %s", f.Detail)
	}
	// With the tune the draft was made from, the fuel map is compared with it.
	f = load(LintDraft(draft, cur, refWithout(t, model.FuelBase)))
	if !strings.Contains(f.Detail, "those were compared with the current tune instead: "+fuel+".") || strings.Contains(f.Detail, "Not compared") {
		t.Errorf("the reference lacks the fuel map: %s", f.Detail)
	}
}

// The map editor changes a main map and its copies together ("Keep in
// step", the default). A copy that is a twin of its main map in the draft,
// the current tune and the reference is judged with its main map; the
// findings about the main map name it, so that every map that differs is
// still named by a finding. Each group of maps kept in step is changed in
// one cell, up and down, by a little and by a lot.
func TestLintCopiesChangedInStepAreNamed(t *testing.T) {
	fc, cur := synth(t)
	groups, tried := 0, 0
	how := map[string]int{}
	for _, dm := range cur.Defs.Maps {
		if len(dm.Mirror) == 0 || fc.Map(dm.ID) == nil {
			continue
		}
		groups++
		ids := append([]string{dm.ID}, dm.Mirror...)
		m := fc.Map(dm.ID)
		r0, c0, _, _, ok := numberCells(m)
		if !ok {
			t.Fatalf("%s holds no number", dm.ID)
		}
		for _, to := range changesFor(dm, m.Value(r0, c0)) {
			fd := fc.Clone()
			if !setAll(fd, ids, r0, c0, to) {
				continue
			}
			for side, ref := range map[string]*model.Cal{"the reference": cur, "no reference": nil} {
				tried++
				fs := LintDraft(model.Bind(fd), cur, ref)
				for _, id := range ids {
					by, ok := namedFor(fs, id, cur.Defs.Map(id).Name)
					if !ok {
						t.Errorf("%v changed in step in cell %d,%d to %v, checked with %s: no finding names %s (%s). The findings: %q", ids, r0+1, c0+1, to, side, id, cur.Defs.Map(id).Name, newFindings(fs))
						continue
					}
					how[by]++
				}
			}
		}
	}
	if groups != 3 {
		t.Errorf("%d groups of maps kept in step; the descriptions hold three", groups)
	}
	if tried < 2*groups*3 {
		t.Errorf("only %d changes were tried on %d groups", tried, groups)
	}
	t.Logf("%d changes on %d groups, named by: %v", tried, groups, how)
}

// A MAF limit of 0 already held in the tune. Taken as it stands, the
// airflow of every tune that holds it is 0 g/s everywhere and nothing the
// draft does to the MAF curve could be told apart. The comparison is made
// both ways (with the limit as it stands and with 0 read as "no limit"),
// and the reading in which the tunes differ more is the one reported. A
// finding by value says that the program does not know which the ECU does.
func TestLintMAFLimitOfZeroInTheTuneIsReadBothWays(t *testing.T) {
	fc, cur := synth(t)
	scaled := func(base *tune.File, k float64) *tune.File {
		fd := base.Clone()
		m := fd.Map(model.MAFScale)
		for c := 0; c < m.Cols(); c++ {
			setCell(t, fd, model.MAFScale, 0, c, m.Value(0, c)*k)
		}
		return fd
	}
	// The control: with the limit the test tune comes with, every point of
	// the curve 30 % lower is serious.
	if f := finding(LintDraft(model.Bind(scaled(fc, 0.7)), cur, cur), "MAF calibration far from the reference", model.MAFScale); f == nil || f.Severity != Danger {
		t.Fatalf("the test needs a serious finding for the MAF curve 30 %% lower: %+v", f)
	}
	f0 := fc.Clone()
	setCell(t, f0, model.MAFLimit, 0, 0, 0)
	cur0 := model.Bind(f0)
	// The tune on its own: the finding by value.
	if f := finding(LintDraft(cur0, cur0, cur0), "MAF limit of 0", model.MAFLimit); f == nil || f.Severity != Warn || !strings.Contains(f.Detail, "This program does not know what the ECU does with a limit of 0") {
		t.Errorf("a tune that holds a MAF limit of 0, on its own: %+v", f)
	}
	for side, ref := range map[string]*model.Cal{"the reference, which holds the same limit of 0": cur0, "no reference": nil} {
		fs := LintDraft(model.Bind(scaled(f0, 0.7)), cur0, ref)
		title := "MAF calibration far from the reference"
		if ref == nil {
			title = "MAF calibration far from the current tune"
		}
		f := finding(fs, title, model.MAFScale)
		if f == nil || f.Severity != Danger || f.Inherited {
			t.Errorf("a draft with the MAF curve 30 %% lower from a tune with a MAF limit of 0, checked with %s: %+v; the findings: %q", side, f, newFindings(fs))
			continue
		}
		if !strings.Contains(f.Detail, `reads 0 as "no limit" instead`) || !strings.Contains(f.Detail, "this program does not know which the ECU does") {
			t.Errorf("checked with %s, the finding does not say how the limit of 0 was read: %s", side, f.Detail)
		}
		if z := finding(fs, "MAF limit of 0", model.MAFLimit); z == nil || !z.Inherited {
			t.Errorf("checked with %s, the finding by value is missing or counted for the draft, which left the limit alone: %+v", side, z)
		}
	}
	// Lowered to 0 by the draft, the limit is taken as it stands: that is the
	// reading in which the draft has less air.
	fd := fc.Clone()
	setCell(t, fd, model.MAFLimit, 0, 0, 0)
	fs := LintDraft(model.Bind(fd), cur, cur)
	if f := finding(fs, "MAF calibration far from the reference", model.MAFScale); f == nil || f.Severity != Danger || !strings.Contains(f.Detail, "This comparison takes it as a limit of 0 g/s") || !strings.Contains(f.Detail, "-100 %") {
		t.Errorf("a draft that lowers the MAF limit to 0: %+v", f)
	}
	if z := finding(fs, "MAF limit of 0", model.MAFLimit); z == nil || z.Inherited || z.Severity != Warn {
		t.Errorf("a draft that lowers the MAF limit to 0: the finding by value is %+v", z)
	}
	// Raised from 0, by a draft of a tune that holds 0: the draft reads more
	// air than the reference with the limit as it stands, and the same with
	// 0 read as "no limit" (the curve does not reach 350 g/s). Not serious,
	// and the note at the bottom of the curve says why it covers all of it.
	fr := f0.Clone()
	setCell(t, fr, model.MAFLimit, 0, 0, 350)
	fs = LintDraft(model.Bind(fr), cur0, cur0)
	for _, f := range fs {
		if f.Severity == Danger && f.Title != "Demonstration data" {
			t.Errorf("a draft that raises the MAF limit from 0 to 350 g/s: %s: %s", f.Title, f.Detail)
		}
	}
	if f := finding(fs, "MAF calibration changed at the bottom of the curve", model.MAFScale); f == nil || !strings.Contains(f.Detail, "Here that is the whole curve") {
		t.Errorf("a draft that raises the MAF limit from 0 to 350 g/s: %+v", f)
	}
}

// A finding that is carried over speaks about what the current tune already
// holds. A change the draft makes beside it, in a way the checks do not
// warn about, is still named: in the note "Changes the checks do not warn
// about", with the cells the draft changed.
func TestLintChangesBesideWhatTheCurrentTuneCarriesAreNamed(t *testing.T) {
	_, ref := synth(t)
	for _, tc := range []struct {
		what    string
		main    string
		carried float64 // what the current tune holds beyond the reference, in cell 2,2
		change  float64 // what the draft does to nine other cells
	}{
		{"2 degrees less advance in nine cells", model.SparkBase, +2, -2},
		{"20 kPa less boost target in nine cells", model.BoostTarget, +10, -20},
		{"4 % more fuel in nine cells", model.FuelBase, -3, +4},
	} {
		fc, _ := synth(t)
		ids := append([]string{tc.main}, ref.Defs.Map(tc.main).Mirror...)
		for _, id := range ids {
			bump(t, fc, id, 1, 1, tc.carried)
		}
		cur := model.Bind(fc)
		fd := fc.Clone()
		for _, id := range ids {
			m := fd.Map(id)
			for r := m.Rows() - 3; r < m.Rows(); r++ {
				for c := m.Cols() - 3; c < m.Cols(); c++ {
					bump(t, fd, id, r, c, tc.change)
				}
			}
		}
		fs := LintDraft(model.Bind(fd), cur, ref)
		for _, id := range ids {
			name := ref.Defs.Map(id).Name
			if _, ok := namedFor(fs, id, name); !ok {
				t.Errorf("%s of %s, made from a current tune that differs from the reference in one other cell: no finding that counts for the draft names %s. The findings: %q", tc.what, tc.main, id, newFindings(fs))
			}
		}
		q := finding(fs, "Changes the checks do not warn about", "")
		if q == nil || q.Inherited || q.Severity != Info || !strings.Contains(q.Detail, ref.Defs.Map(tc.main).Name+" (9 cell(s) changed by the draft, by up to ") {
			t.Errorf("%s: the note does not give the cells the draft changed: %+v", tc.what, q)
		}
	}

	// Every map, from a current tune that carries a difference from the
	// reference in its last cell, one way and the other, with copies kept
	// in step. The draft changes the first cell as the test of every map
	// does. A draft that has come back to the reference has nothing to be
	// named for.
	fc, _ := synth(t)
	tried := 0
	how := map[string]int{}
	for _, m := range fc.Maps {
		d := ref.Defs.Describe(m)
		r0, c0, r1, c1, ok := numberCells(m)
		if !ok {
			continue
		}
		ids := []string{m.ID}
		if dm := ref.Defs.Map(m.ID); dm != nil {
			ids = append(ids, dm.Mirror...)
		}
		carries := changesFor(d, m.Value(r1, c1))
		if !d.Flag {
			carries = carries[2:4] // the large steps, up and down
		}
		for _, carry := range carries {
			base := fc.Clone()
			if !setAll(base, ids, r1, c1, carry) {
				continue
			}
			cur := model.Bind(base)
			for _, to := range changesFor(d, base.Map(m.ID).Value(r0, c0)) {
				fd := base.Clone()
				if !setAll(fd, ids, r0, c0, to) {
					continue
				}
				dc := model.Bind(fd)
				fs := LintDraft(dc, cur, ref)
				for _, id := range ids {
					a, r := fd.Map(id), ref.Tune.Map(id)
					if n, _, _ := valueDiff(a.Values(), r.Values()); n == 0 {
						continue // back at the reference
					}
					tried++
					by, ok := namedFor(fs, id, ref.Defs.Describe(a).Name)
					if !ok {
						t.Errorf("%s (%s): the current tune carries %s in cell %d,%d where the reference has %s; the draft sets cell %d,%d to %s: no finding that counts for the draft names the map. The findings: %q", id, ref.Defs.Describe(a).Name, base.Map(id).Text(r1, c1), r1+1, c1+1, r.Text(r1, c1), r0+1, c0+1, a.Text(r0, c0), newFindings(fs))
						continue
					}
					how[by]++
				}
			}
		}
	}
	if tried < 3*len(fc.Maps) {
		t.Errorf("only %d changes were tried on %d maps", tried, len(fc.Maps))
	}
	t.Logf("%d changes beside a carried difference, each named: %v", tried, how)
}
