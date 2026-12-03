package autotune

import (
	"strings"
	"testing"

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
