package autotune

import (
	"bytes"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// refWithout is the test tune with some maps taken out of the file.
func refWithout(t *testing.T, ids ...string) *model.Cal {
	t.Helper()
	raw := sim.Tune(sim.TuneOptions{})
	for _, id := range ids {
		i := bytes.Index(raw, []byte(`"id": "`+id+`"`))
		if i < 0 {
			t.Fatalf("no map %s", id)
		}
		start := bytes.LastIndex(raw[:i], []byte("  {\r\n   \"data\""))
		end := i + bytes.Index(raw[i:], []byte("\r\n  }")) + len("\r\n  }")
		if start < 0 || !bytes.HasPrefix(raw[end:], []byte(",\r\n")) {
			t.Fatalf("map %s cannot be cut out of the test tune", id)
		}
		raw = append(append([]byte{}, raw[:start]...), raw[end+3:]...)
	}
	f, err := tune.Parse(raw)
	if err != nil {
		t.Fatalf("the reference without %v does not parse: %v", ids, err)
	}
	for _, id := range ids {
		if f.Map(id) != nil {
			t.Fatalf("map %s is still there", id)
		}
	}
	return model.Bind(f)
}

const stoodInNote = "so the current tune took its place in this comparison"

// A reference that lacks a map must not be worse than no reference. That
// has to hold for every check, also for the ones that read a single value:
// the rev limit, the knock retard step, the starting multiplier, and the
// list of maps without a check of their own.
func TestLintReferenceLackingAMapStillChecksIt(t *testing.T) {
	fc, cur := synth(t)
	fd := fc.Clone()
	for c := 2; c <= 4; c++ {
		bump(t, fd, model.RevLimit, 0, c, 1000)
	}
	setCell(t, fd, model.KnockAttack, 0, 0, -0.5)
	setCell(t, fd, model.IAMInit, 0, 0, 1.0)
	bump(t, fd, "spark_charge_temp", 0, 12, 10)
	draft := model.Bind(fd)

	checks := []struct{ id, title string }{
		{model.RevLimit, "Rev limit raised"},
		{model.KnockAttack, "Smaller knock retard step"},
		{model.IAMInit, "Higher starting IAM"},
	}
	// With a complete reference the three are found, and compared with it.
	full := LintDraft(draft, cur, cur)
	for _, c := range checks {
		f := finding(full, c.title, c.id)
		if f == nil || strings.Contains(f.Detail, stoodInNote) || !strings.Contains(f.Detail, "the reference") {
			t.Fatalf("complete reference, %s: %+v", c.id, f)
		}
	}
	// With a reference that lacks the four maps they are found all the
	// same, and each says what it was compared with.
	ref := refWithout(t, model.RevLimit, model.KnockAttack, model.IAMInit, "spark_charge_temp")
	fs := LintDraft(draft, cur, ref)
	for _, c := range checks {
		f := finding(fs, c.title, c.id)
		if f == nil {
			t.Errorf("%s: changed by the draft, missing in the reference, and no finding", c.id)
			continue
		}
		if !strings.Contains(f.Detail, stoodInNote) {
			t.Errorf("%s: the finding does not say that the current tune took the place of the reference: %s", c.id, f.Detail)
		}
		if strings.Contains(strings.Replace(f.Detail, "The reference does not hold this map", "", 1), "the reference") {
			t.Errorf("%s: the finding still speaks of the reference: %s", c.id, f.Detail)
		}
	}
	// The map without a check of its own is listed, in a list that says
	// what it was compared with.
	other := finding(fs, "Other maps differ from the current tune", "")
	if other == nil || !strings.Contains(other.Detail, "Spark charge temperature compensation") || !strings.Contains(other.Detail, "which took the place of the reference for them") {
		t.Errorf("spark_charge_temp: +10 degrees by the draft, missing in the reference: %+v", other)
	}
	if other != nil && (other.Inherited || other.Severity != Warn) {
		t.Errorf("the list of other maps: %s, inherited=%v; the draft changed a spark compensation", other.Severity, other.Inherited)
	}
	if f := finding(fs, "Other maps differ from the reference", ""); f != nil {
		t.Errorf("nothing else differs from the reference, yet: %s", f.Detail)
	}
	// A map that the reference lacks and the draft leaves alone is no
	// finding: there is nothing to tell.
	quiet := fc.Clone()
	bump(t, quiet, model.WGBase, 3, 3, -1)
	for _, f := range LintDraft(model.Bind(quiet), cur, ref) {
		for _, c := range checks {
			if f.MapID == c.id {
				t.Errorf("untouched %s: %s: %s", c.id, f.Title, f.Detail)
			}
		}
		if strings.HasPrefix(f.Title, "Other maps differ") && strings.Contains(f.Detail, "Spark charge temperature") {
			t.Errorf("untouched spark_charge_temp is listed: %s", f.Detail)
		}
	}
}

// The MAF curve means nothing without its bias and its limit. A reference
// that lacks one of them is not a reference without a bias or without a
// limit: the whole airflow comparison is then made with the current tune.
func TestLintAirflowTakesCurveBiasAndLimitFromOneSide(t *testing.T) {
	fc, cur := synth(t)
	ms := cur.Table(model.MAFScale)
	col := -1
	for j, v := range ms.Z[0] {
		if v-cur.MAFBiasValue() >= 40 {
			col = j
			break
		}
	}
	if col < 0 {
		t.Fatal("no MAF point from 40 g/s up")
	}
	// A limit that cuts into the top of the curve, in the current tune
	// already.
	top := ms.Z[0][len(ms.Z[0])-1] - cur.MAFBiasValue()
	fl := fc.Clone()
	setCell(t, fl, model.MAFLimit, 0, 0, float64(int(top*0.8)))
	curLimited := model.Bind(fl)

	for _, tc := range []struct {
		name    string
		from    *tune.File
		cur     *model.Cal
		without string
	}{
		{"reference without the bias map", fc, cur, model.MAFBias},
		{"reference without the limit map", fl, curLimited, model.MAFLimit},
	} {
		fd := tc.from.Clone()
		bump(t, fd, model.MAFScale, 0, col, -0.2)
		draft := model.Bind(fd)
		for _, f := range LintDraft(draft, tc.cur, tc.cur) {
			if f.MapID == model.MAFScale {
				t.Fatalf("%s: with a complete reference the draft has a finding: %s", tc.name, f.Title)
			}
		}
		fs := LintDraft(draft, tc.cur, refWithout(t, tc.without))
		for _, f := range fs {
			if f.MapID == model.MAFScale {
				t.Errorf("%s, one MAF point 0.2 g/s lower: %s (%s): %s", tc.name, f.Title, f.Severity, f.Detail)
			}
		}
		if w := finding(fs, "Reference cannot be compared in every map", ""); w == nil || !strings.Contains(w.Detail, tc.without) {
			t.Errorf("%s: the warning about the reference does not name the map: %+v", tc.name, w)
		}
		// A real reduction is still found, and says what it was compared
		// with.
		fe := tc.from.Clone()
		bump(t, fe, model.MAFScale, 0, col, -0.2*(ms.Z[0][col]-cur.MAFBiasValue()))
		f := finding(LintDraft(model.Bind(fe), tc.cur, refWithout(t, tc.without)), "MAF calibration far from the current tune", model.MAFScale)
		if f == nil || f.Severity != Danger || !strings.Contains(f.Detail, stoodInNote) {
			t.Errorf("%s, one MAF point 20 %% lower: %+v", tc.name, f)
		}
	}
}

// loweredLimit is the test tune with the load limit lowered from 3.2 to
// 2.6 g/rev wherever it is above 3 g/rev.
func loweredLimit(t *testing.T) (*tune.File, *model.Cal) {
	t.Helper()
	fc, _ := synth(t)
	lm := fc.Map(model.LoadMax)
	n := 0
	for c := 0; c < lm.Cols(); c++ {
		if lm.Value(0, c) > 3 {
			setCell(t, fc, model.LoadMax, 0, c, 2.6)
			n++
		}
	}
	if n == 0 {
		t.Fatal("the test tune has no load limit above 3 g/rev")
	}
	return fc, model.Bind(fc)
}

// A load limit that the current tune already has lowered is a warning that
// the draft did not add to. That is only true while the draft leaves alone
// what the maps give at the limit: more advance or a leaner target there is
// the draft's doing, and is judged like a limit the draft lowered itself.
func TestLintLoadLimitMadeWorseByTheDraft(t *testing.T) {
	_, ref := synth(t)
	fc, cur := loweredLimit(t)
	load := func(fs []Finding) *Finding {
		f := finding(fs, "Load limit lowered", model.LoadMax)
		if f == nil {
			t.Fatal("no finding about the load limit")
		}
		return f
	}
	// The columns of the spark maps on either side of the limit.
	x := cur.Table(model.SparkBase).X
	var around []int
	for c := 1; c < len(x); c++ {
		if x[c-1] <= 2.6 && x[c] >= 2.6 {
			around = []int{c - 1, c}
		}
	}
	if around == nil {
		t.Fatalf("no spark columns around 2.6 g/rev in %v", x)
	}
	spark := func(delta float64, ids ...string) *tune.File {
		fd := fc.Clone()
		for _, id := range ids {
			for r := 0; r < fd.Map(id).Rows(); r++ {
				for _, c := range around {
					bump(t, fd, id, r, c, delta)
				}
			}
		}
		return fd
	}

	// Nothing changed at the limit: a warning, already so in the current
	// tune. A change far below the limit does not alter that.
	far := fc.Clone()
	bump(t, far, model.SparkBase, 4, 3, 1)
	bump(t, far, model.WGBase, 3, 3, -1)
	for name, fd := range map[string]*tune.File{"untouched draft": fc.Clone(), "changes away from the limit": far} {
		f := load(LintDraft(model.Bind(fd), cur, ref))
		if f.Severity != Warn || !f.Inherited || !strings.Contains(f.Detail, "The current tune already has it that low; the draft lowers it nowhere.") {
			t.Errorf("%s: %s, inherited=%v: %s", name, f.Severity, f.Inherited, f.Detail)
		}
	}

	const grown = "with the draft's changes the maps give more at the limit than they do in the current tune"
	// 2.9 degrees more in the columns around the limit, both sets: with the
	// 2 degrees the lowered limit gives already, that is past 3 degrees.
	a := load(LintDraft(model.Bind(spark(2.9, model.SparkBase, model.SparkBaseB)), cur, ref))
	if a.Severity != Danger || a.Inherited || !strings.Contains(a.Detail, grown) {
		t.Errorf("2.9 degrees more at the limit: %s, inherited=%v: %s", a.Severity, a.Inherited, a.Detail)
	}
	// Power-mode targets 0.039 leaner around the limit: past 0.04 lambda
	// together with what the lowered limit gives already.
	fb := fc.Clone()
	px := cur.Table(model.PEInitial).X
	for _, id := range []string{model.PEInitial, model.PEFinal, model.PESafe} {
		for r := 0; r < fb.Map(id).Rows(); r++ {
			for c := range px {
				if px[c] > 2.3 && px[c] < 2.9 {
					bump(t, fb, id, r, c, 0.039)
				}
			}
		}
	}
	b := load(LintDraft(model.Bind(fb), cur, ref))
	if b.Severity != Danger || b.Inherited || !strings.Contains(b.Detail, grown) {
		t.Errorf("0.039 lambda leaner at the limit: %s, inherited=%v: %s", b.Severity, b.Inherited, b.Detail)
	}
	// Half a degree more in map set B alone stays below what set A gives at
	// the limit already, so the figure in the finding does not move. It is
	// more than set B gave before all the same: the finding is the draft's,
	// and stays a warning.
	c := load(LintDraft(model.Bind(spark(0.5, model.SparkBaseB)), cur, ref))
	if c.Severity != Warn || c.Inherited || !strings.Contains(c.Detail, grown) {
		t.Errorf("0.5 degrees more in map set B at the limit: %s, inherited=%v: %s", c.Severity, c.Inherited, c.Detail)
	}
	// Less advance at the limit takes away from the effect: nothing added.
	d := load(LintDraft(model.Bind(spark(-1, model.SparkBase, model.SparkBaseB)), cur, ref))
	if d.Severity != Warn || !d.Inherited {
		t.Errorf("1 degree less at the limit: %s, inherited=%v: %s", d.Severity, d.Inherited, d.Detail)
	}
}

// A finding names the side its own comparison was made with. That another
// map it draws on had to be taken from the current tune does not turn "the
// reference" into "the current tune" in a comparison made with the
// reference.
func TestLintNamesTheSideItComparedWith(t *testing.T) {
	// The reference holds the load limit, and one of the power-mode maps
	// in another size. The current tune has a lower load limit than the
	// reference; the draft changes one wastegate cell.
	ref := refWithoutLastRow(t, model.PESafe)
	fc, cur := loweredLimit(t)
	fd := fc.Clone()
	bump(t, fd, model.WGBase, 3, 3, -1)
	f := finding(LintDraft(model.Bind(fd), cur, ref), "Load limit lowered", model.LoadMax)
	if f == nil {
		t.Fatal("no finding about the load limit")
	}
	if !strings.Contains(f.Detail, "The engine load limit is lower than the reference at") || strings.Contains(f.Detail, "took its place") || !f.Inherited {
		t.Errorf("load limit, compared with the reference: inherited=%v: %s", f.Inherited, f.Detail)
	}
	// What the maps read at the limit give is worked out map by map: the
	// power-mode map the reference holds in another size is compared with
	// the current tune, and named; the other two are compared with the
	// reference.
	safe := cur.Defs.Map(model.PESafe).Name
	if !strings.Contains(f.Detail, "those were compared with the current tune instead: "+safe+".") {
		t.Errorf("load limit: the power-mode map the reference holds in another size (%s) is not named as compared with the current tune: %s", safe, f.Detail)
	}
	for _, id := range []string{model.PEInitial, model.PEFinal} {
		if n := cur.Defs.Map(id).Name; strings.Contains(f.Detail, n+";") || strings.Contains(f.Detail, ": "+n) {
			t.Errorf("load limit: %s, which the reference holds in the same size, is named as compared with the current tune: %s", n, f.Detail)
		}
	}

	// The reference lacks the learned spark map A. In the reference base
	// spark B is a copy of base spark A; in the current tune it holds two
	// degrees more in one cell already. The draft changes neither.
	ref2 := refWithout(t, model.SparkLearned)
	fc2, _ := synth(t)
	bump(t, fc2, model.SparkBaseB, 10, 12, 2)
	cur2 := model.Bind(fc2)
	fd2 := fc2.Clone()
	bump(t, fd2, model.WGBase, 3, 3, -1)
	g := finding(LintDraft(model.Bind(fd2), cur2, ref2), "Variant map left behind", model.SparkBaseB)
	if g == nil {
		t.Fatal("no finding about the variant map")
	}
	if !strings.Contains(g.Detail, "was identical to Base spark advance A in the reference") || strings.Contains(g.Detail, "took its place") || !g.Inherited {
		t.Errorf("variant map, compared with the reference: inherited=%v: %s", g.Inherited, g.Detail)
	}

	// The other way round: a reference that lacks base spark B cannot say
	// whether the two were copies. The current tune takes its place, where
	// they are, and the finding says so.
	ref3 := refWithout(t, model.SparkBaseB)
	fc3, cur3 := synth(t)
	fd3 := fc3.Clone()
	bump(t, fd3, model.SparkBaseB, 10, 12, 2)
	h := finding(LintDraft(model.Bind(fd3), cur3, ref3), "Variant map left behind", model.SparkBaseB)
	if h == nil {
		t.Fatal("no finding about the variant map when the reference lacks it")
	}
	if !strings.Contains(h.Detail, "was identical to Base spark advance A in the current tune") || !strings.Contains(h.Detail, stoodInNote) || h.Inherited {
		t.Errorf("variant map, reference lacks it: inherited=%v: %s", h.Inherited, h.Detail)
	}
}

// 15 % less airflow at a point that reads 30 g/s or more is where the
// finding turns serious. Exactly 15 % must be serious at every point, not
// only where the division happens to round the right way.
func TestLintExactly15PercentLessAirflow(t *testing.T) {
	base, cal0 := synth(t)
	if b := cal0.MAFBiasValue(); b != 16.5 {
		t.Fatalf("the bias of the test tune is %v; the figures below assume 16.5", b)
	}
	col := -1
	for j, v := range cal0.Table(model.MAFScale).Z[0] {
		if v >= 70 {
			col = j
			break
		}
	}
	if col < 0 {
		t.Fatal("no MAF point from 70 g/s up")
	}
	// Stored values; with the bias taken off the draft is 0.85 times the
	// reference in each pair.
	for _, tc := range []struct{ ref, draft float64 }{{76.50, 67.50}, {83.50, 73.45}, {63.30, 56.28}} {
		fc := base.Clone()
		setCell(t, fc, model.MAFScale, 0, col, tc.ref)
		cur := model.Bind(fc)
		fd := fc.Clone()
		setCell(t, fd, model.MAFScale, 0, col, tc.draft)
		f := finding(LintDraft(model.Bind(fd), cur, cur), "MAF calibration far from the reference", model.MAFScale)
		if f == nil || f.Severity != Danger {
			t.Errorf("reference %.2f, draft %.2f g/s stored: exactly 15 %% less airflow is not serious: %+v", tc.ref, tc.draft, f)
		}
		// One step of the stored value less than 15 % is not.
		setCell(t, fd, model.MAFScale, 0, col, tc.draft+0.05)
		if f := finding(LintDraft(model.Bind(fd), cur, cur), "MAF calibration far from the reference", model.MAFScale); f != nil && f.Severity == Danger {
			t.Errorf("reference %.2f, draft %.2f g/s stored: less than 15 %% is serious: %s", tc.ref, tc.draft+0.05, f.Detail)
		}
	}
}
