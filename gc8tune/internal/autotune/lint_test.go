package autotune

import (
	"fmt"
	"math"
	"math/rand"
	"sort"
	"strings"
	"testing"

	"gc8tune/internal/grid"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// finding returns the finding with exactly this title (and map, when given).
func finding(fs []Finding, title, mapID string) *Finding {
	for i := range fs {
		if fs[i].Title == title && (mapID == "" || fs[i].MapID == mapID) {
			return &fs[i]
		}
	}
	return nil
}

// bump adds delta to one cell of a map and fails the test when the file
// refuses the value.
func bump(t *testing.T, f *tune.File, id string, r, c int, delta float64) {
	t.Helper()
	m := f.Map(id)
	if m == nil {
		t.Fatalf("no map %s", id)
	}
	if _, err := m.Set(r, c, m.Value(r, c)+delta); err != nil {
		t.Fatalf("%s[%d][%d]: %v", id, r, c, err)
	}
}

// The checks must tell what a draft itself makes riskier from what the tune
// it was made from already carried. A current tune that is far from the
// reference must not turn every later draft into a serious warning, and a
// draft that pushes further must still get one.
func TestLintDraftSeparatesDraftFromCurrent(t *testing.T) {
	_, ref := synth(t)
	fc, _ := synth(t)
	sb := ref.Table(model.SparkBase)
	// High-load cells well inside the map.
	hr, hc := len(sb.Y)-6, len(sb.X)-3
	if sb.X[hc] < 1.0 {
		t.Fatalf("test cell is at %.2f g/rev, expected a high-load cell", sb.X[hc])
	}
	// The current tune: four degrees more than the reference in two cells,
	// a leaner power-mode cell, a much higher boost target in one cell and
	// a changed knock detection setting.
	for _, id := range []string{model.SparkBase, model.SparkBaseB, "base_spark_aet"} {
		if fc.Map(id) == nil {
			continue
		}
		bump(t, fc, id, hr, hc, 4)
		bump(t, fc, id, hr-1, hc, 4)
	}
	pe := ref.Table(model.PEInitial)
	pr, pc := len(pe.Y)-5, len(pe.X)-2
	bump(t, fc, model.PEInitial, pr, pc, 0.05)
	bt := ref.Table(model.BoostTarget)
	br, bc := len(bt.Y)-3, len(bt.X)-1
	bump(t, fc, model.BoostTarget, br, bc, 25)
	bump(t, fc, "knock_sensitivity", 0, 0, 1)
	cur := model.Bind(fc)

	const (
		ign   = "More ignition advance than the reference"
		lean  = "Leaner power-mode target than the reference"
		boost = "Higher boost target than the reference"
		knock = "Knock detection changed"
	)

	// On its own the current tune is a long way from the reference.
	alone := Lint(cur, ref)
	for _, title := range []string{ign, lean, boost} {
		f := finding(alone, title, "")
		if f == nil || f.Severity != Danger {
			t.Fatalf("%q without a known current tune: want danger, got %+v", title, f)
		}
		if f.Inherited {
			t.Errorf("%q marked as carried over although no current tune was given", title)
		}
	}

	// A draft that only takes timing out somewhere else adds to none of it.
	fd := fc.Clone()
	bump(t, fd, model.SparkBase, hr-3, hc, -2)
	got := LintDraft(model.Bind(fd), cur, ref)
	for _, title := range []string{ign, lean, boost} {
		f := finding(got, title, "")
		if f == nil {
			t.Fatalf("%q disappeared from the checks of a draft that still has it", title)
		}
		if f.Severity == Danger {
			t.Errorf("%q is serious although the draft adds nothing to it: %s", title, f.Detail)
		}
		if !f.Inherited {
			t.Errorf("%q is not marked as carried over from the current tune: %s", title, f.Detail)
		}
	}
	if f := finding(got, knock, "knock_sensitivity"); f == nil || !f.Inherited {
		t.Errorf("an untouched knock setting should be marked as carried over, got %+v", f)
	}
	if f := finding(got, ign, ""); f != nil && !strings.Contains(f.Detail, "draft adds no advance") {
		t.Errorf("the detail should say that the draft adds nothing: %s", f.Detail)
	}
	for _, f := range got {
		if f.Severity == Danger && f.Title != "Demonstration data" {
			t.Errorf("unexpected serious finding for a draft that only removes timing: %s: %s", f.Title, f.Detail)
		}
	}

	// A draft that removes timing from a cell that is over the reference:
	// the count changes, the draft still adds nothing.
	fd = fc.Clone()
	for _, id := range []string{model.SparkBase, model.SparkBaseB, "base_spark_aet"} {
		if fd.Map(id) != nil {
			bump(t, fd, id, hr, hc, -2)
		}
	}
	got = LintDraft(model.Bind(fd), cur, ref)
	if f := finding(got, ign, ""); f == nil || f.Severity == Danger || !f.Inherited {
		t.Errorf("removing timing from a cell above the reference: want a carried-over warning, got %+v", f)
	}

	// A draft that raises a cell that already sits four degrees over the
	// reference makes it worse: serious, and not carried over.
	fd = fc.Clone()
	bump(t, fd, model.SparkBase, hr, hc, 1)
	got = LintDraft(model.Bind(fd), cur, ref)
	f := finding(got, ign, "")
	if f == nil || f.Severity != Danger || f.Inherited {
		t.Fatalf("raising a cell that is already far over the reference: want danger from the draft, got %+v", f)
	}
	if !strings.Contains(f.Detail, "The draft itself raises 1 of them") {
		t.Errorf("the detail should name the draft's own part: %s", f.Detail)
	}
	// The other two were left alone and stay carried over.
	for _, title := range []string{lean, boost} {
		if f := finding(got, title, ""); f == nil || f.Severity == Danger || !f.Inherited {
			t.Errorf("%q should stay a carried-over warning, got %+v", title, f)
		}
	}

	// A small raise in a cell that was at the reference: a warning from the
	// draft, not a serious one, although other cells are far over.
	fd = fc.Clone()
	bump(t, fd, model.SparkBase, hr-3, hc, 1)
	got = LintDraft(model.Bind(fd), cur, ref)
	if f := finding(got, ign, ""); f == nil || f.Severity != Warn || f.Inherited {
		t.Errorf("one degree over the reference in a new cell: want a warning from the draft, got %+v", f)
	}

	// Leaning a cell that is already lean, and raising a boost cell that is
	// already high, are the draft's doing.
	fd = fc.Clone()
	bump(t, fd, model.PEInitial, pr, pc, 0.01)
	bump(t, fd, model.BoostTarget, br, bc, 2)
	got = LintDraft(model.Bind(fd), cur, ref)
	for _, title := range []string{lean, boost} {
		if f := finding(got, title, ""); f == nil || f.Severity != Danger || f.Inherited {
			t.Errorf("%q pushed further by the draft: want danger, got %+v", title, f)
		}
	}

	// Changing a knock setting again is the draft's doing even though the
	// sentence about it reads the same as before.
	fd = fc.Clone()
	bump(t, fd, "knock_sensitivity", 0, 0, 1)
	got = LintDraft(model.Bind(fd), cur, ref)
	if f := finding(got, knock, "knock_sensitivity"); f == nil || f.Inherited {
		t.Errorf("a knock setting the draft changed must not be marked as carried over, got %+v", f)
	}
}

// Checks that do not depend on the reference describe the file that would be
// flashed. They keep their level whoever introduced the setting.
func TestLintDraftKeepsAbsoluteChecksSerious(t *testing.T) {
	_, ref := synth(t)
	fc, _ := synth(t)
	if _, err := fc.Map("learning_enable").Set(0, 0, 0); err != nil {
		t.Fatal(err)
	}
	cur := model.Bind(fc)
	fd := fc.Clone()
	sb := ref.Table(model.SparkBase)
	bump(t, fd, model.SparkBase, len(sb.Y)-6, len(sb.X)-3, -1)
	got := LintDraft(model.Bind(fd), cur, ref)
	f := finding(got, "Learning switched off", "")
	if f == nil || f.Severity != Danger {
		t.Fatalf("learning switched off in the current tune and the draft: want danger, got %+v", f)
	}
	if !f.Inherited {
		t.Errorf("the switch was off before the draft; it should be marked as carried over")
	}
	// Findings that are not about a map are never marked.
	for _, f := range LintDraft(model.Bind(fd), cur, nil) {
		if f.MapID == "" && f.Inherited {
			t.Errorf("%q is not about a map and must not be marked as carried over", f.Title)
		}
	}
	// Without a current tune LintDraft is Lint.
	a, b := LintDraft(model.Bind(fd), nil, ref), Lint(model.Bind(fd), ref)
	if len(a) != len(b) {
		t.Fatalf("LintDraft without a current tune gave %d findings, Lint %d", len(a), len(b))
	}
	for i := range a {
		if a[i].Title != b[i].Title || a[i].Severity != b[i].Severity || a[i].Detail != b[i].Detail || a[i].Inherited {
			t.Errorf("finding %d differs: %+v vs %+v", i, a[i], b[i])
		}
	}
}

// scaleAxis multiplies every breakpoint of an axis map.
func scaleAxis(t *testing.T, f *tune.File, id string, by float64) {
	t.Helper()
	m := f.Map(id)
	if m == nil {
		t.Fatalf("no map %s", id)
	}
	for c := 0; c < m.Cols(); c++ {
		if _, err := m.Set(0, c, m.Value(0, c)*by); err != nil {
			t.Fatalf("%s[%d]: %v", id, c, err)
		}
	}
}

// Moving an axis changes what the engine gets without changing one cell of
// the maps on that axis. The checks must see that: they name the moved axis
// and they compare the maps at the same engine speed and load, not cell by
// cell.
func TestLintSeesAMovedAxis(t *testing.T) {
	const (
		axisTitle = "Axis breakpoints differ from the reference"
		ign       = "More ignition advance than the reference"
		loadAxis  = "base_spark_map_index"
	)
	_, ref := synth(t)
	fc, cur := synth(t)
	_ = fc
	fd, _ := synth(t)
	// Stretch the load axis of the spark maps: every column now applies at a
	// 40 % higher load, so at a given load the engine gets the timing of a
	// column that was written for less load.
	scaleAxis(t, fd, loadAxis, 1.4)
	draft := model.Bind(fd)
	for _, id := range []string{model.SparkBase, model.SparkLearned} {
		if n := diffCells(draft.Table(id).Z, ref.Table(id).Z, 0); n != 0 {
			t.Fatalf("%s: %d cells differ; the test wants a draft that only moves the axis", id, n)
		}
	}
	// What the comparison should find, worked out independently: the largest
	// excess of the draft over the reference on a fine raster of engine speed
	// and load at 1.0 g/rev or more.
	db, dl, rb, rl := draft.Table(model.SparkBase), draft.Table(model.SparkLearned), ref.Table(model.SparkBase), ref.Table(model.SparkLearned)
	want := 0.0
	for rpm := 500.0; rpm <= 8000; rpm += 25 {
		for load := 1.0; load <= 4.5; load += 0.005 {
			d := db.At(rpm, load) + dl.At(rpm, load) - rb.At(rpm, load) - rl.At(rpm, load)
			want = math.Max(want, d)
		}
	}
	if want < 3 {
		t.Fatalf("the stretched axis adds only %.2f° at high load; the test needs a serious case", want)
	}

	fs := LintDraft(draft, cur, ref)
	ax := finding(fs, axisTitle, loadAxis)
	if ax == nil || ax.Severity != Warn || ax.Inherited {
		t.Fatalf("moved axis: want a warning that is the draft's own, got %+v", ax)
	}
	for _, part := range []string{"The draft itself moves", cur.Defs.Map(model.SparkBase).Name, cur.Defs.Map(model.SparkLearned).Name} {
		if !strings.Contains(ax.Detail, part) {
			t.Errorf("moved axis: %q is missing from %q", part, ax.Detail)
		}
	}
	f := finding(fs, ign, "")
	if f == nil {
		t.Fatalf("no cell changed, but the engine gets up to %.1f° more: the checks say nothing", want)
	}
	if f.Severity != Danger || f.Inherited {
		t.Errorf("up to %.1f° more at high load by the draft's own doing: want danger, got %+v", want, f)
	}
	if !strings.Contains(f.Detail, "operating point(s)") || !strings.Contains(f.Detail, "instead of cell by cell") {
		t.Errorf("the finding does not say how it compared: %q", f.Detail)
	}
	// The largest increase it reports is at least what the raster found (the
	// raster is restricted to high load and cannot see more than exists).
	var got float64
	if i := strings.Index(f.Detail, "The largest increase is "); i < 0 {
		t.Fatalf("no largest increase in %q", f.Detail)
	} else if _, err := fmt.Sscanf(f.Detail[i:], "The largest increase is %f°", &got); err != nil {
		t.Fatalf("largest increase: %v in %q", err, f.Detail)
	}
	if got < want-0.06 {
		t.Errorf("largest increase reported %.1f°, a raster finds %.2f°", got, want)
	}

	// A current tune that already has the moved axis: the same findings,
	// marked as carried over, and nothing serious for a draft that adds
	// nothing.
	cur2 := model.Bind(fd)
	fd2, err := tune.Parse(fd.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	fs = LintDraft(model.Bind(fd2), cur2, ref)
	if ax = finding(fs, axisTitle, loadAxis); ax == nil || !ax.Inherited || !strings.Contains(ax.Detail, "does not move them") {
		t.Errorf("axis already moved in the current tune: want it marked as carried over, got %+v", ax)
	}
	if f = finding(fs, ign, ""); f == nil || !f.Inherited || f.Severity == Danger {
		t.Errorf("advance already carried by the current tune: want it carried over and not serious, got %+v", f)
	}

	// A draft that moves the axis back gets a finding that is its own for
	// neither: the axis equals the reference again.
	fd3, _ := synth(t)
	fs = LintDraft(model.Bind(fd3), cur2, ref)
	if ax = finding(fs, axisTitle, ""); ax != nil {
		t.Errorf("axis equal to the reference: unexpected %+v", ax)
	}
	if f = finding(fs, ign, ""); f != nil {
		t.Errorf("draft equal to the reference: unexpected %+v", f)
	}

	// A finding about a map counts as carried over only when the axis under
	// the map was left alone too. Here the current tune is 4° over the
	// reference in one cell and the draft only moves the axis.
	fc4, _ := synth(t)
	sb := ref.Table(model.SparkBase)
	hr, hc := len(sb.Y)-6, len(sb.X)-3
	bump(t, fc4, model.SparkBase, hr, hc, 4)
	fd4, err := tune.Parse(fc4.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	scaleAxis(t, fd4, loadAxis, 1.02)
	fs = LintDraft(model.Bind(fd4), model.Bind(fc4), ref)
	if f = finding(fs, "Base spark raised", ""); f == nil {
		t.Fatal("no finding about the raised base spark cell")
	} else if f.Inherited && !strings.Contains(f.Detail, "draft raises none") {
		t.Errorf("carried over without saying why: %+v", f)
	}
	for _, f := range fs {
		if f.MapID == model.SparkBase && f.Inherited && !strings.Contains(f.Detail, "The current tune already") {
			t.Errorf("%q is marked as carried over although the draft moved the axis under it: %s", f.Title, f.Detail)
		}
	}
}

// The comparison on shared breakpoints must not miss anything between them:
// the largest difference between two tables with different axes, found on a
// fine raster, is never larger than the largest difference at the shared
// breakpoints.
func TestCommonAxesMissNothing(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	axis := func(n int, lo, hi float64, down bool) []float64 {
		a := make([]float64, n)
		for i := range a {
			a[i] = lo + (hi-lo)*rng.Float64()
		}
		sort.Float64s(a)
		for i := 1; i < n; i++ {
			if a[i]-a[i-1] < 1e-3 {
				a[i] = a[i-1] + 1e-3
			}
		}
		if down {
			for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
				a[i], a[j] = a[j], a[i]
			}
		}
		return a
	}
	table := func(rows, cols int, down bool) *model.Table {
		tb := &model.Table{ID: "t", X: axis(cols, 0, 4, down), Z: make([][]float64, rows)}
		if rows > 1 {
			tb.Y = axis(rows, 500, 8000, false)
		}
		for r := range tb.Z {
			tb.Z[r] = make([]float64, cols)
			for c := range tb.Z[r] {
				tb.Z[r][c] = 40 * rng.Float64()
			}
		}
		return tb
	}
	for trial := 0; trial < 60; trial++ {
		rows, cols := 1+rng.Intn(6), 2+rng.Intn(6)
		if trial%5 == 0 {
			rows = 1
		}
		a, b, c := table(rows, cols, false), table(rows, cols, trial%7 == 3), table(rows, cols, false)
		al, moved := onCommonAxes(a, b, nil, c)
		if !moved || al[2] != nil || al[0] == nil || al[1] == nil || al[3] == nil {
			t.Fatalf("trial %d: moved=%v, %v", trial, moved, al)
		}
		if grid.Monotonic(al[0].X) != grid.Ascending || (rows > 1 && grid.Monotonic(al[0].Y) != grid.Ascending) {
			t.Fatalf("trial %d: shared axes are not rising", trial)
		}
		// Each table read on the shared grid is the table itself there.
		for k, src := range []*model.Table{a, b, nil, c} {
			if src == nil {
				continue
			}
			for r := range al[k].Z {
				for cc := range al[k].Z[r] {
					y := 0.0
					if al[k].Y != nil {
						y = al[k].Y[r]
					}
					if got, want := al[k].Z[r][cc], src.At(y, al[k].X[cc]); math.Abs(got-want) > 1e-9 {
						t.Fatalf("trial %d table %d: %v at the grid, %v from the table", trial, k, got, want)
					}
				}
			}
		}
		onGrid := math.Inf(-1)
		for r := range al[0].Z {
			for cc := range al[0].Z[r] {
				onGrid = math.Max(onGrid, al[0].Z[r][cc]-al[1].Z[r][cc])
			}
		}
		fine := math.Inf(-1)
		for i := 0; i <= 120; i++ {
			y := 300 + 8000*float64(i)/120
			for j := 0; j <= 240; j++ {
				x := -0.2 + 4.4*float64(j)/240
				fine = math.Max(fine, a.At(y, x)-b.At(y, x))
			}
		}
		if fine > onGrid+1e-9 {
			t.Fatalf("trial %d (%dx%d): a raster finds a difference of %.6f, the shared breakpoints only %.6f", trial, rows, cols, fine, onGrid)
		}
	}
	// Tables on the same axes come back untouched.
	a := table(3, 4, false)
	b := &model.Table{ID: "u", X: a.X, Y: a.Y, Z: a.Z}
	if al, moved := onCommonAxes(a, nil, b); moved || al[0] != a || al[2] != b {
		t.Error("tables on the same axes were not returned as they are")
	}
}

// A map that differs from the reference and that no check judges must be
// named: silence would read as "nothing found".
func TestLintNamesWhatItDoesNotJudge(t *testing.T) {
	const other = "Other maps differ from the reference"
	_, ref := synth(t)
	if f := finding(Lint(ref, ref), other, ""); f != nil {
		t.Fatalf("a tune compared with itself: %+v", f)
	}
	name := func(id string) string { return ref.Defs.Map(id).Name }

	// The current tune already idles 50 rpm higher. The draft adds a change
	// to a spark compensation, lowers the rev limiter's second value, takes
	// timing out of one spark cell and raises one cell of the base duty.
	fc, _ := synth(t)
	bump(t, fc, "idle_target_mt", 0, 0, 50)
	cur := model.Bind(fc)
	fd, err := tune.Parse(fc.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	bump(t, fd, "spark_charge_temp", 0, 12, 2)
	bump(t, fd, model.RevLimit, 0, 1, -100)
	bump(t, fd, model.SparkBase, 8, 10, -2)
	bump(t, fd, model.WGBase, 3, 3, 4)
	fs := LintDraft(model.Bind(fd), cur, ref)
	f := finding(fs, other, "")
	if f == nil || f.Severity != Warn || f.Inherited {
		t.Fatalf("a spark compensation changed by the draft: want a warning that is the draft's own, got %+v", f)
	}
	for _, id := range []string{"idle_target_mt", "spark_charge_temp", model.RevLimit} {
		if !strings.Contains(f.Detail, name(id)) {
			t.Errorf("%s is not named in %q", id, f.Detail)
		}
	}
	// Maps with a check of their own stay out of the list, also when that
	// check had nothing to report (timing taken out is the safe direction).
	for _, id := range []string{model.SparkBase, model.WGBase} {
		if strings.Contains(f.Detail, name(id)+" (") {
			t.Errorf("%s has a check of its own but is listed in %q", id, f.Detail)
		}
	}
	if !strings.Contains(f.Detail, "The draft itself changes 2 of them") {
		t.Errorf("the draft's own share is not stated: %q", f.Detail)
	}
	if w := finding(fs, "Base wastegate duty raised", model.WGBase); w == nil || w.Severity != Info || w.Inherited || !strings.Contains(w.Detail, "4.0 % duty") {
		t.Errorf("one cell of base duty raised by 4: got %+v", w)
	}

	// The same differences when the draft adds nothing: carried over.
	fs = LintDraft(model.Bind(fd), model.Bind(fd), ref)
	if f = finding(fs, other, ""); f == nil || !f.Inherited || !strings.Contains(f.Detail, "the draft changes none") {
		t.Errorf("differences the current tune already holds: want them carried over, got %+v", f)
	}
	if w := finding(fs, "Base wastegate duty raised", model.WGBase); w == nil || !w.Inherited {
		t.Errorf("base duty already raised in the current tune: want it carried over, got %+v", w)
	}

	// Only an idle setting: a note, not a warning.
	if f = finding(Lint(cur, ref), other, ""); f == nil || f.Severity != Info {
		t.Errorf("only the idle target differs: want a note, got %+v", f)
	}

	// A raised rev limit has its own finding and is then not listed twice.
	fr, _ := synth(t)
	bump(t, fr, model.RevLimit, 0, 0, 300)
	fs = Lint(model.Bind(fr), ref)
	if a, ok := model.Bind(fr).RevCut(); !ok {
		t.Fatal("no rev cut in the test tune")
	} else if b, _ := ref.RevCut(); a > b+1 {
		if finding(fs, "Rev limit raised", "") == nil {
			t.Error("rev cut raised without a finding")
		}
		if f = finding(fs, other, ""); f != nil {
			t.Errorf("rev limiter listed a second time: %+v", f)
		}
	} else if f = finding(fs, other, ""); f == nil || !strings.Contains(f.Detail, name(model.RevLimit)) {
		t.Errorf("a changed rev limiter value that is not the cut must be named: %+v", f)
	}

	// A map this program has no description of that differs from the
	// reference is named too, as a warning: nobody here knows what it does.
	src := string(ref.Tune.Bytes())
	const head = " \"maps\": [\r\n"
	i := strings.Index(src, head)
	if i < 0 {
		t.Fatal("no map list in the test tune")
	}
	i += len(head)
	extra := func(v string) *model.Cal {
		block := "  {\r\n   \"data\": [\r\n    \"" + v + "\"\r\n   ],\r\n   \"id\": \"zz_new_scalar\",\r\n   \"units\": \"\"\r\n  },\r\n"
		f, err := tune.Parse([]byte(src[:i] + block + src[i:]))
		if err != nil {
			t.Fatalf("the test tune does not take an extra map: %v", err)
		}
		return model.Bind(f)
	}
	a, b := extra("3"), extra("5")
	if f = finding(Lint(a, b), other, ""); f == nil || f.Severity != Warn || !strings.Contains(f.Detail, "zz_new_scalar") {
		t.Errorf("an undescribed map that differs from the reference: got %+v", f)
	}
	if f = finding(Lint(a, a), other, ""); f != nil {
		t.Errorf("an undescribed map equal to the reference: %+v", f)
	}
}

// The second set of spark maps is judged like the first. Advance added there
// alone must not pass at a lower level, and a change mirrored into both sets
// must not be reported twice.
func TestLintJudgesMapSetB(t *testing.T) {
	const (
		ign  = "More ignition advance than the reference"
		ignB = ign + ", map set B"
	)
	_, ref := synth(t)
	if ref.Table(model.SparkBaseB) == nil || ref.Table(model.SparkLearnedB) == nil {
		t.Skip("the test tune has no second set of spark maps")
	}
	sb := ref.Table(model.SparkBase)
	hr, hc := len(sb.Y)-6, len(sb.X)-3
	if sb.X[hc] < 1.0 {
		t.Fatalf("test cell is at %.2f g/rev, expected a high-load cell", sb.X[hc])
	}
	_, cur := synth(t)

	// Set B alone.
	fd, _ := synth(t)
	bump(t, fd, model.SparkBaseB, hr, hc, 4)
	fs := LintDraft(model.Bind(fd), cur, ref)
	if f := finding(fs, ignB, model.SparkBaseB); f == nil || f.Severity != Danger || f.Inherited {
		t.Errorf("4° added to set B alone at high load: want danger for set B, got %+v", f)
	}
	if f := finding(fs, ign, model.SparkBase); f != nil {
		t.Errorf("set A was not touched: %+v", f)
	}

	// Both sets, the same change: one statement, not two.
	fd, _ = synth(t)
	bump(t, fd, model.SparkBase, hr, hc, 4)
	bump(t, fd, model.SparkBaseB, hr, hc, 4)
	fs = LintDraft(model.Bind(fd), cur, ref)
	if f := finding(fs, ign, model.SparkBase); f == nil || f.Severity != Danger {
		t.Errorf("4° added to both sets: want danger for set A, got %+v", f)
	}
	if f := finding(fs, ignB, ""); f != nil && cur.Table(model.SparkBaseB) != nil && diffCells(ref.Table(model.SparkBase).Z, ref.Table(model.SparkBaseB).Z, 0) == 0 && diffCells(ref.Table(model.SparkLearned).Z, ref.Table(model.SparkLearnedB).Z, 0) == 0 {
		t.Errorf("the same change in both sets is reported twice: %+v", f)
	}

	// Set B already higher in the current tune: carried over, not serious.
	fc, _ := synth(t)
	bump(t, fc, model.SparkBaseB, hr, hc, 4)
	fd2, err := tune.Parse(fc.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	fs = LintDraft(model.Bind(fd2), model.Bind(fc), ref)
	if f := finding(fs, ignB, ""); f == nil || !f.Inherited || f.Severity == Danger {
		t.Errorf("set B already raised in the current tune: want it carried over and not serious, got %+v", f)
	}
}

// With no reference open the checks must not fall silent: the draft is then
// compared with the tune it was made from, with the same thresholds, and the
// sentences name the current tune as what was compared with.
func TestLintWithoutAReferenceComparesWithTheCurrentTune(t *testing.T) {
	f, cur := synth(t)
	sb := cur.Table(model.SparkBase)
	hr, hc := len(sb.Y)-6, len(sb.X)-3
	if sb.X[hc] < 1.0 {
		t.Fatalf("test cell is at %.2f g/rev, expected a high-load cell", sb.X[hc])
	}

	// An untouched draft: nothing to compare, and the note that no reference
	// is open is a warning in its own right.
	plain := LintDraft(model.Bind(f.Clone()), cur, nil)
	if n := finding(plain, "No reference tune", ""); n == nil || n.Severity != Warn || !strings.Contains(n.Detail, "compared with the current tune") {
		t.Errorf("untouched draft without a reference: %+v", n)
	}
	for _, x := range plain {
		if strings.Contains(x.Title, "than the current tune") || strings.Contains(x.Title, "differ from the current tune") {
			t.Errorf("an untouched draft got %q: %s", x.Title, x.Detail)
		}
	}

	d := f.Clone()
	bump(t, d, model.SparkBase, hr, hc, 5)
	bump(t, d, model.PEFinal, 12, 12, 0.06)
	bump(t, d, model.BoostTarget, 5, 6, 25)
	bump(t, d, "fan_temp", 0, 0, 5)
	fs := LintDraft(model.Bind(d), cur, nil)
	for _, want := range []string{"More ignition advance than the current tune", "Leaner power-mode target than the current tune", "Higher boost target than the current tune"} {
		x := finding(fs, want, "")
		if x == nil {
			t.Errorf("no finding %q without a reference", want)
			continue
		}
		if x.Severity != Danger || x.Inherited {
			t.Errorf("%q is %s (inherited %v), want a serious finding of the draft's own", want, x.Severity, x.Inherited)
		}
	}
	if x := finding(fs, "Other maps differ from the current tune", ""); x == nil || !strings.Contains(x.Detail, name(model.Bind(d), "fan_temp")) {
		t.Errorf("a changed map without a check of its own is not named: %+v", x)
	}
	seenNote := false
	for _, x := range fs {
		if x.Title == "No reference tune" {
			seenNote = true
			continue
		}
		if seenNote && (strings.Contains(x.Title, "the reference") || strings.Contains(x.Detail, "the reference")) {
			t.Errorf("a finding still speaks of a reference that is not open: %s: %s", x.Title, x.Detail)
		}
	}
	if !seenNote {
		t.Error("no note that no reference is open")
	}

	// Smaller steps stay below the serious level, as with a reference.
	d = f.Clone()
	bump(t, d, model.SparkBase, hr, hc, 2)
	if x := finding(LintDraft(model.Bind(d), cur, nil), "More ignition advance than the current tune", ""); x == nil || x.Severity != Warn {
		t.Errorf("two degrees more without a reference: %+v", x)
	}

	// Lint on a tune alone has nothing to compare with and says so.
	if x := finding(Lint(model.Bind(d), nil), "No reference tune", ""); x == nil || x.Severity != Info {
		t.Errorf("a tune on its own: %+v", x)
	}
}
