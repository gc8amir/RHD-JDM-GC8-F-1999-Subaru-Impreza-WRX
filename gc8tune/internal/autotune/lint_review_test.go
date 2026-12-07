package autotune

import (
	"bytes"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// Tests for the gaps an independent review found in the checks on a draft.
// Each one is a draft that gave the engine materially more timing, a leaner
// mixture or more boost and passed with no finding, or with a note.

func setCell(t *testing.T, f *tune.File, id string, r, c int, v float64) {
	t.Helper()
	m := f.Map(id)
	if m == nil {
		t.Fatalf("no map %s", id)
	}
	if _, err := m.Set(r, c, v); err != nil {
		t.Fatalf("%s[%d][%d]: %v", id, r, c, err)
	}
}

func serious(fs []Finding) (n int) {
	for _, f := range fs {
		if f.Severity == Danger && f.Title != "Demonstration data" {
			n++
		}
	}
	return n
}

// A fall in the MAF curve must be found wherever it is. Two equal points
// before it used to end the search.
func TestLintFindsAFallBehindAFlatPair(t *testing.T) {
	const title = "MAF curve goes backwards"
	fc, cur := synth(t)
	_, ref := synth(t)
	ms := ref.Table(model.MAFScale)

	// One edit: three neighbouring cells set to one value above the cell
	// that follows them. Flat inside the block, falling after it.
	fd := fc.Clone()
	for c := 48; c <= 50; c++ {
		setCell(t, fd, model.MAFScale, 0, c, 300)
	}
	if ms.Z[0][51] >= 300 {
		t.Fatalf("test curve holds %.2f after the block", ms.Z[0][51])
	}
	if f := finding(LintDraft(model.Bind(fd), cur, ref), title, ""); f == nil || f.Severity != Danger {
		t.Errorf("block set to 300 with %.2f after it: %+v", ms.Z[0][51], f)
	}

	// The current tune holds two equal points low on the curve; the draft
	// drops one cell far up to a tenth of its value.
	setCell(t, fc, model.MAFScale, 0, 11, ms.Z[0][10])
	cur = model.Bind(fc)
	if f := finding(Lint(cur, ref), title, ""); f != nil {
		t.Fatalf("two equal points are not a fall: %s", f.Detail)
	}
	fd = fc.Clone()
	setCell(t, fd, model.MAFScale, 0, 55, ms.Z[0][55]/10)
	if f := finding(LintDraft(model.Bind(fd), cur, ref), title, ""); f == nil || f.Severity != Danger {
		t.Errorf("a cell at a tenth of its value behind a flat pair: %+v", f)
	}

	// Two falls are both counted.
	setCell(t, fd, model.MAFScale, 0, 40, ms.Z[0][40]/10)
	if f := finding(LintDraft(model.Bind(fd), cur, ref), title, ""); f == nil || !strings.Contains(f.Detail, "1 more place") {
		t.Errorf("two falls: %+v", f)
	}
}

// A point of the curve that reads no air at all is the largest reduction
// there is. It used to be left out of the comparison.
func TestLintCountsAirflowSetToZero(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	fd := fc.Clone()
	setCell(t, fd, model.MAFScale, 0, 55, 0)
	fs := LintDraft(model.Bind(fd), cur, ref)
	f := finding(fs, "MAF calibration far from the reference", "")
	if f == nil || f.Severity != Danger || !strings.Contains(f.Detail, "-100 %") || f.Inherited {
		t.Fatalf("airflow set to zero at a point of the curve: %+v", f)
	}
	// The same file as the current tune: the draft adds nothing to it.
	cur2 := model.Bind(fd)
	fd2 := fd.Clone()
	bump(t, fd2, model.WGBase, 3, 3, -1)
	f = finding(LintDraft(model.Bind(fd2), cur2, ref), "MAF calibration far from the reference", "")
	if f == nil || f.Severity != Warn || !f.Inherited {
		t.Errorf("carried over from the current tune: %+v", f)
	}
}

// A reduction the draft makes to the airflow the ECU reads is serious from
// 15 % at 30 g/s or more; a small one is not, and neither is an increase.
func TestLintGradesAirflowTakenOut(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	ms := ref.Table(model.MAFScale)
	bias := ref.MAFBiasValue()
	col := -1
	for j := range ms.X {
		if ms.Z[0][j]-bias >= 60 {
			col = j
			break
		}
	}
	if col < 2 {
		t.Fatal("no point of the test curve at 60 g/s")
	}
	scaleTo := func(k float64) []Finding {
		fd := fc.Clone()
		// Three neighbouring points, so that the curve keeps rising.
		for j := col; j <= col+2; j++ {
			setCell(t, fd, model.MAFScale, 0, j, (ms.Z[0][j]-bias)*k+bias)
		}
		return LintDraft(model.Bind(fd), cur, ref)
	}
	if f := finding(scaleTo(0.94), "MAF calibration changed", ""); f == nil || f.Severity != Info {
		t.Errorf("6 %% less: %+v", f)
	}
	if n := serious(scaleTo(0.94)); n != 0 {
		t.Errorf("6 %% less is serious")
	}
	if f := finding(scaleTo(0.93), "MAF calibration far from the reference", ""); f != nil {
		t.Errorf("7 %% less: %+v", f)
	}
	if f := finding(scaleTo(1.20), "MAF calibration far from the reference", ""); f == nil || f.Severity != Warn {
		t.Errorf("20 %% more is a warning, not serious: %+v", f)
	}
}

// The MAF limit caps the airflow the ECU works with. Lowered into the curve
// it used to get one note.
func TestLintGradesALoweredMAFLimit(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	lim, ok := cur.Scalar(model.MAFLimit)
	if !ok || lim < 200 {
		t.Fatalf("test tune has MAF limit %v", lim)
	}
	fd := fc.Clone()
	setCell(t, fd, model.MAFLimit, 0, 0, 80)
	draft := model.Bind(fd)
	if a := draft.Airflow(4.4); a != 80 {
		t.Fatalf("the model reads %.1f g/s at 4.4 V with a limit of 80", a)
	}
	for _, r := range []*model.Cal{ref, nil} {
		fs := LintDraft(draft, cur, r)
		title := "MAF calibration far from the reference"
		if r == nil {
			title = "MAF calibration far from the current tune"
		}
		f := finding(fs, title, "")
		if f == nil || f.Severity != Danger || !strings.Contains(f.Detail, "MAF limit of 80 g/s") {
			t.Errorf("limit lowered to 80 g/s (reference %v): %+v", r != nil, f)
		}
	}
	// Raised, nothing is capped that was not before.
	fd = fc.Clone()
	setCell(t, fd, model.MAFLimit, 0, 0, lim+50)
	if n := serious(LintDraft(model.Bind(fd), cur, ref)); n != 0 {
		t.Errorf("a raised MAF limit is serious")
	}
}

// A lowered load limit: the ECU works with less load than the engine has.
func TestLintGradesALoweredLoadLimit(t *testing.T) {
	const title = "Load limit lowered"
	fc, cur := synth(t)
	_, ref := synth(t)
	lm := cur.Table(model.LoadMax)
	all := func(f *tune.File, v func(old float64) float64) {
		for c := range lm.Z[0] {
			setCell(t, f, model.LoadMax, 0, c, v(lm.Z[0][c]))
		}
	}
	fd := fc.Clone()
	all(fd, func(float64) float64 { return 1.0 })
	draft := model.Bind(fd)
	// What the model says the engine gets: the maps read at 1.0 g/rev.
	if a, b := cur.Load(230, 5200), draft.Load(230, 5200); !(a > 2 && b == 1.0) {
		t.Fatalf("load at 5200 rpm and 230 g/s: %.2f before, %.2f after", a, b)
	}
	for _, r := range []*model.Cal{ref, nil} {
		fs := LintDraft(draft, cur, r)
		f := finding(fs, title, "")
		if f == nil || f.Severity != Danger || f.Inherited {
			t.Fatalf("limit lowered to 1.0 g/rev (reference %v): %+v", r != nil, f)
		}
		if !strings.Contains(f.Detail, "more ignition advance") || !strings.Contains(f.Detail, "lambda leaner") {
			t.Errorf("the finding does not say what the maps give at the limit: %s", f.Detail)
		}
	}
	// The same limit already in the current tune: not the draft's doing.
	cur2 := model.Bind(fd)
	fd2 := fd.Clone()
	bump(t, fd2, model.WGBase, 3, 3, -1)
	if f := finding(LintDraft(model.Bind(fd2), cur2, ref), title, ""); f == nil || f.Severity != Warn || !f.Inherited {
		t.Errorf("carried over from the current tune: %+v", f)
	}
	// A small step down is a warning.
	fd = fc.Clone()
	all(fd, func(old float64) float64 { return old - 0.05 })
	if f := finding(LintDraft(model.Bind(fd), cur, ref), title, ""); f == nil || f.Severity != Warn {
		t.Errorf("limit lowered by 0.05 g/rev: %+v", f)
	}
	// Ten per cent down is serious whatever the maps hold there.
	fd = fc.Clone()
	all(fd, func(old float64) float64 { return old * 0.88 })
	if f := finding(LintDraft(model.Bind(fd), cur, ref), title, ""); f == nil || f.Severity != Danger {
		t.Errorf("limit lowered by 12 %%: %+v", f)
	}
	// Raised is the other finding and not this one.
	fd = fc.Clone()
	all(fd, func(old float64) float64 { return old + 0.3 })
	fs := LintDraft(model.Bind(fd), cur, ref)
	if finding(fs, title, "") != nil || finding(fs, "Load limit raised", "") == nil {
		t.Errorf("limit raised: %+v", fs)
	}
}

// The whole fuel compensation map is judged, not only the part at 1.0 g/rev
// and above.
func TestLintJudgesFuelAtLightLoad(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	fb := ref.Table(model.FuelBase)
	light := []int{}
	for c := range fb.X {
		if !reachesHighLoad(fb.X, c) {
			light = append(light, c)
		}
	}
	if len(light) < 2 {
		t.Fatalf("fuel load axis %v", fb.X)
	}
	cut := func(k float64, cols []int) []Finding {
		fd := fc.Clone()
		for _, id := range []string{model.FuelBase, "fuel_base_traction"} {
			for r := range fb.Z {
				for _, c := range cols {
					setCell(t, fd, id, r, c, fb.Z[r][c]*k)
				}
			}
		}
		return LintDraft(model.Bind(fd), cur, ref)
	}
	const lightTitle, loadTitle = "Less fuel at light load than the reference", "Less fuel under load than the reference"
	fs := cut(0.70, light)
	if f := finding(fs, lightTitle, model.FuelBase); f == nil || f.Severity != Warn {
		t.Errorf("30 %% less fuel at light load: %+v", f)
	}
	if f := finding(fs, loadTitle, ""); f != nil {
		t.Errorf("nothing was changed under load: %+v", f)
	}
	if f := finding(cut(0.97, light), lightTitle, model.FuelBase); f == nil || f.Severity != Info {
		t.Errorf("3 %% less fuel at light load: %+v", f)
	}
	// Under load, 5 % that the draft takes out is serious, 3 % a warning.
	top := []int{len(fb.X) - 2}
	if f := finding(cut(0.94, top), loadTitle, model.FuelBase); f == nil || f.Severity != Danger {
		t.Errorf("6 %% less fuel under load: %+v", f)
	}
	if f := finding(cut(0.97, top), loadTitle, model.FuelBase); f == nil || f.Severity != Warn {
		t.Errorf("3 %% less fuel under load: %+v", f)
	}
}

// The boost scale switch doubles every target. Switched on by the draft it
// used to be a warning about the switch and nothing about the targets.
func TestLintBoostDoublerCountsDouble(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	fd := fc.Clone()
	setCell(t, fd, model.BoostDoubler, 0, 0, 1)
	draft := model.Bind(fd)
	if a, b := cur.BoostTargetBase(4800, 90), draft.BoostTargetBase(4800, 90); b != 2*a {
		t.Fatalf("the model gives %.0f kPa before and %.0f kPa after", a, b)
	}
	for _, r := range []*model.Cal{ref, nil} {
		title := "Higher boost target than the reference"
		if r == nil {
			title = "Higher boost target than the current tune"
		}
		fs := LintDraft(draft, cur, r)
		f := finding(fs, title, "")
		if f == nil || f.Severity != Danger || f.Inherited || !strings.Contains(f.Detail, "counts double") {
			t.Errorf("doubler switched on (reference %v): %+v", r != nil, f)
		}
		if f := finding(fs, "Boost limit raised", ""); f == nil {
			t.Errorf("the doubled boost limit is not reported (reference %v)", r != nil)
		}
	}
	// On in the current tune already: carried over.
	cur2 := model.Bind(fd)
	fd2 := fd.Clone()
	bump(t, fd2, model.WGBase, 3, 3, -1)
	if f := finding(LintDraft(model.Bind(fd2), cur2, ref), "Higher boost target than the reference", ""); f == nil || !f.Inherited || f.Severity == Danger {
		t.Errorf("carried over from the current tune: %+v", f)
	}
}

// The column just below 1.0 g/rev reaches the engine at 1.0 g/rev and above,
// because the ECU reads between two breakpoints.
func TestLintColumnBelowOneIsHighLoad(t *testing.T) {
	for _, tc := range []struct {
		xs   []float64
		want []bool
	}{
		{[]float64{0.5, 0.82, 0.98, 1.14, 1.3}, []bool{false, false, true, true, true}},
		{[]float64{0.5, 0.8, 1.0, 1.2}, []bool{false, false, true, true}},
		{[]float64{0.2, 0.4, 0.6}, []bool{false, false, true}},
		{[]float64{1.3, 1.14, 0.98, 0.82}, []bool{true, true, true, false}},
		{nil, nil},
	} {
		for c := range tc.xs {
			if got := reachesHighLoad(tc.xs, c); got != tc.want[c] {
				t.Errorf("axis %v, column %d: %v", tc.xs, c, got)
			}
		}
	}
	if reachesHighLoad(nil, 0) {
		t.Error("a map without a load axis has no high-load part")
	}

	fc, cur := synth(t)
	_, ref := synth(t)
	sb := ref.Table(model.SparkBase)
	col := -1
	for c := 0; c+1 < len(sb.X); c++ {
		if sb.X[c] < 1.0 && sb.X[c+1] > 1.0 {
			col = c
		}
	}
	if col < 0 {
		t.Fatalf("spark load axis %v has no column just below 1.0 g/rev", sb.X)
	}
	fd := fc.Clone()
	for _, id := range []string{model.SparkBase, model.SparkBaseB} {
		for r := range sb.Z {
			bump(t, fd, id, r, col, 6)
		}
	}
	draft := model.Bind(fd)
	// What the engine gets at exactly 1.0 g/rev.
	if d := draft.Spark(3200, 1.0, 1) - cur.Spark(3200, 1.0, 1); d < 3 {
		t.Fatalf("the model gives %.2f° more at 1.0 g/rev", d)
	}
	f := finding(LintDraft(draft, cur, ref), "More ignition advance than the reference", model.SparkBase)
	if f == nil || f.Severity != Danger {
		t.Errorf("6° more in the column at %.2f g/rev: %+v", sb.X[col], f)
	}
}

// Advance that the draft adds to a copy of a map, up to what the main map of
// the current tune already holds, is the draft's doing.
func TestLintCopiesBroughtInLine(t *testing.T) {
	_, ref := synth(t)
	sb := ref.Table(model.SparkBase)
	hr, hc := len(sb.Y)-6, len(sb.X)-3

	fc, _ := synth(t)
	bump(t, fc, model.SparkBase, hr, hc, 4) // set A only
	cur := model.Bind(fc)
	fd := fc.Clone()
	bump(t, fd, model.SparkBaseB, hr, hc, 4) // the draft: set B up to set A
	fs := LintDraft(model.Bind(fd), cur, ref)
	f := finding(fs, "More ignition advance than the reference, map set B", "")
	if f == nil || f.Severity != Danger || f.Inherited {
		t.Errorf("set B raised to match set A: %+v", f)
	}
	if f := finding(fs, "More ignition advance than the reference", model.SparkBase); f == nil || !f.Inherited {
		t.Errorf("set A was not touched by the draft: %+v", f)
	}

	// The traction-control copies. In the reference they are copies of the
	// main maps.
	fr, _ := synth(t)
	mt, aet := fr.Map(model.SparkBase), fr.Map("base_spark_aet")
	for r := 0; r < mt.Rows(); r++ {
		for c := 0; c < mt.Cols(); c++ {
			if err := aet.SetText(r, c, mt.Text(r, c)); err != nil {
				t.Fatal(err)
			}
		}
	}
	ref = model.Bind(fr)
	fc = fr.Clone()
	bump(t, fc, model.SparkBase, hr, hc, 4)
	setCell(t, fc, model.FuelBase, hr, hc, fc.Map(model.FuelBase).Value(hr, hc)*0.85)
	cur = model.Bind(fc)
	fd = fc.Clone()
	bump(t, fd, "base_spark_aet", hr, hc, 4)
	setCell(t, fd, "fuel_base_traction", hr, hc, fd.Map("fuel_base_traction").Value(hr, hc)*0.85)
	fs = LintDraft(model.Bind(fd), cur, ref)
	for _, id := range []string{"base_spark_aet", "fuel_base_traction"} {
		named := false
		for _, f := range fs {
			named = named || (f.MapID == id && f.Severity == Danger && !f.Inherited)
		}
		if !named {
			t.Errorf("no serious finding names %s although the draft changed it", id)
		}
	}

	// Copies in every tune involved: one statement, not two.
	fc, cur = synth(t)
	_, ref = synth(t)
	fd = fc.Clone()
	for _, id := range []string{model.SparkBase, model.SparkBaseB, "base_spark_aet"} {
		bump(t, fd, id, hr, hc, 4)
	}
	fs = LintDraft(model.Bind(fd), cur, ref)
	if a, b := ref.Table(model.SparkBase), ref.Table(model.SparkBaseB); diffCells(a.Z, b.Z, 0) == 0 {
		if f := finding(fs, "More ignition advance than the reference, map set B", ""); f != nil {
			t.Errorf("set B is a copy of set A everywhere and is reported a second time")
		}
	}
	if finding(fs, "Other maps differ from the reference", "") != nil {
		t.Errorf("a copy that was judged with its main map is named as not judged")
	}
}

// Advance moved out of the learned map into the base map is advance the
// engine keeps when the ECU lowers the multiplier after knock.
func TestLintAdvanceMovedIntoTheBaseMap(t *testing.T) {
	fc, cur := synth(t)
	_, ref := synth(t)
	sb := ref.Table(model.SparkBase)
	fd := fc.Clone()
	for r := range sb.Z {
		for c := range sb.X {
			if sb.X[c] < 1.0 {
				continue
			}
			for _, id := range []string{model.SparkBase, model.SparkBaseB} {
				bump(t, fd, id, r, c, 8)
			}
			for _, id := range []string{model.SparkLearned, model.SparkLearnedB} {
				bump(t, fd, id, r, c, -8)
			}
		}
	}
	draft := model.Bind(fd)
	rpm, load := sb.Y[len(sb.Y)-6], sb.X[len(sb.X)-3]
	if d1, d0 := draft.Spark(rpm, load, 1)-cur.Spark(rpm, load, 1), draft.Spark(rpm, load, 0)-cur.Spark(rpm, load, 0); d1 > 0.01 || d0 < 7.9 {
		t.Fatalf("the model gives %+.1f° at a multiplier of 1 and %+.1f° at 0", d1, d0)
	}
	fs := LintDraft(draft, cur, ref)
	f := finding(fs, "More ignition advance than the reference", model.SparkBase)
	if f == nil || f.Severity != Danger || !strings.Contains(f.Detail, "with the multiplier at 0") {
		t.Errorf("8° moved from the learned map into the base map: %+v", f)
	}
	if f := finding(fs, "Learned advance below zero", model.SparkLearned); f == nil || f.Severity != Warn {
		t.Errorf("negative learned advance: %+v", f)
	}
	if f := finding(Lint(ref, ref), "Learned advance below zero", ""); f != nil {
		t.Errorf("the test tune itself: %s", f.Detail)
	}
}

// A power-mode cell leaned by one step of the stored value in every draft
// is each draft's doing, and serious once it is 0.04 from the reference.
func TestLintOneStepPerDraft(t *testing.T) {
	const title = "Leaner power-mode target than the reference"
	_, ref := synth(t)
	pe := ref.Table(model.PEInitial)
	pr, pc := len(pe.Y)-5, len(pe.X)-2
	d := ref.Defs.Map(model.PEInitial)
	f, _ := synth(t)
	sawSerious := false
	for step := 1; step <= 22; step++ {
		cur := model.Bind(f)
		fd := f.Clone()
		nv, ok := d.StepFrom(fd.Map(model.PEInitial).Value(pr, pc), 1)
		if !ok {
			t.Fatal("the power-mode target has no value steps")
		}
		setCell(t, fd, model.PEInitial, pr, pc, nv)
		draft := model.Bind(fd)
		total := draft.Table(model.PEInitial).Z[pr][pc] - pe.Z[pr][pc]
		x := finding(LintDraft(draft, cur, ref), title, model.PEInitial)
		if x != nil && x.Inherited {
			t.Fatalf("draft %d leaned the cell and the finding calls it carried over", step)
		}
		if total > 0.0041 && x == nil {
			t.Fatalf("draft %d: %.4f leaner than the reference and no finding", step, total)
		}
		if total >= 0.04 {
			if x == nil || x.Severity != Danger {
				t.Fatalf("draft %d: %.3f leaner than the reference: %+v", step, total, x)
			}
			sawSerious = true
		}
		f = fd // the draft is flashed and becomes the current tune
	}
	if !sawSerious {
		t.Fatal("the test never reached 0.04 lambda")
	}
}

// refWithoutLastRow is the test tune with one row less in one map.
func refWithoutLastRow(t *testing.T, id string) *model.Cal {
	t.Helper()
	raw := sim.Tune(sim.TuneOptions{})
	i := bytes.Index(raw, []byte(`"id": "`+id+`"`))
	if i < 0 {
		t.Fatal("no " + id)
	}
	// The data of a map comes before its id. Cut the last row out of it.
	head := raw[:i]
	closeBr := bytes.LastIndex(head, []byte("]"))
	lastQuoteComma := bytes.LastIndex(head[:closeBr], []byte("\","))
	lastRowEnd := bytes.LastIndex(head[:closeBr], []byte("\""))
	mod := append([]byte{}, raw[:lastQuoteComma+1]...)
	mod = append(mod, raw[lastRowEnd+1:]...)
	fr, err := tune.Parse(mod)
	if err != nil {
		t.Fatalf("the shortened reference does not parse: %v", err)
	}
	if fr.Map(id) == nil {
		t.Fatal("map lost")
	}
	return model.Bind(fr)
}

// A reference that holds a map in another size must not be worse than no
// reference: the draft is then compared with the current tune in that map.
func TestLintReferenceOfAnotherSize(t *testing.T) {
	for _, tc := range []struct {
		id    string
		delta float64
		title string
	}{
		{model.SparkBase, 10, "More ignition advance than the current tune"},
		{model.PEInitial, 0.10, "Leaner power-mode target than the current tune"},
	} {
		ref := refWithoutLastRow(t, tc.id)
		fc, cur := synth(t)
		if got, want := len(ref.Tune.Map(tc.id).Values()), len(fc.Map(tc.id).Values())-1; got != want {
			t.Fatalf("%s: the shortened reference has %d rows, want %d", tc.id, got, want)
		}
		fd := fc.Clone()
		tb := cur.Table(tc.id)
		bump(t, fd, tc.id, len(tb.Y)-6, len(tb.X)-3, tc.delta)
		fs := LintDraft(model.Bind(fd), cur, ref)
		f := finding(fs, tc.title, tc.id)
		if f == nil || f.Severity != Danger || !strings.Contains(f.Detail, "the current tune took its place") {
			t.Errorf("%s: %+v", tc.id, f)
		}
		if w := finding(fs, "Reference cannot be compared in every map", ""); w == nil || !strings.Contains(w.Detail, "compare them with the current tune instead") {
			t.Errorf("%s: the warning about the reference: %+v", tc.id, w)
		}
		// Without the tune the draft came from there is nothing to fall
		// back on, and the warning says the check was skipped.
		if w := finding(Lint(model.Bind(fd), ref), "Reference cannot be compared in every map", ""); w == nil || !strings.Contains(w.Detail, "were skipped") {
			t.Errorf("%s, no current tune: %+v", tc.id, w)
		}
	}
}
