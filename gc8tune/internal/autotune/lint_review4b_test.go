package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// Tests for the second batch of findings of the fourth review run in the
// checks on a draft: a limit of 0, and changes in the direction that the
// check of a map does not look at.

// newFindings returns the findings of a draft that the current tune does
// not already carry, as "severity: title".
func newFindings(fs []Finding) (out []string) {
	for _, f := range fs {
		if !f.Inherited {
			out = append(out, f.Severity+": "+f.Title)
		}
	}
	return out
}

// A MAF limit is the largest airflow the sensor is taken to read. Lowered
// to 0 it must not weigh less than lowered to 0.01 g/s, and the finding has
// to say that the program does not know how the ECU reads a 0.
func TestLintMAFLimitOfZeroIsALimit(t *testing.T) {
	fc, cur := synth(t)
	if lim, ok := cur.Scalar(model.MAFLimit); !ok || lim < 100 {
		t.Fatalf("the test tune has a MAF limit of %v", lim)
	}
	for _, v := range []float64{0.01, 0} {
		fd := fc.Clone()
		setCell(t, fd, model.MAFLimit, 0, 0, v)
		fs := LintDraft(model.Bind(fd), cur, cur)
		f := finding(fs, "MAF calibration far from the reference", model.MAFScale)
		if f == nil || f.Severity != Danger || f.Inherited {
			t.Errorf("MAF limit %v: no serious finding about the airflow; the draft's findings are %q", v, newFindings(fs))
			continue
		}
		if !strings.Contains(f.Detail, "-100 %") || !strings.Contains(f.Detail, "caps the reading") {
			t.Errorf("MAF limit %v: the finding does not show the airflow that is left: %s", v, f.Detail)
		}
		unknown := strings.Contains(f.Detail, "this program does not know which")
		if v == 0 && !unknown {
			t.Errorf("MAF limit 0: the finding does not say that the program does not know how the ECU reads a limit of 0: %s", f.Detail)
		}
		if v != 0 && unknown {
			t.Errorf("MAF limit %v: the sentence about a limit of 0 is on a limit that is not 0", v)
		}
		if finding(fs, "MAF limit changed", model.MAFLimit) == nil {
			t.Errorf("MAF limit %v: the note that the limit itself changed is gone", v)
		}
	}
	// The model the projections use reads the limit the same way.
	fd := fc.Clone()
	setCell(t, fd, model.MAFLimit, 0, 0, 0)
	if got := model.Bind(fd).Airflow(3.5); got != 0 {
		t.Errorf("with a MAF limit of 0 the model works with %v g/s at 3.5 V; the checks say 0", got)
	}
	if got := cur.Airflow(3.5); !(got > 20) {
		t.Errorf("with the limit of the test tune the model works with %v g/s at 3.5 V", got)
	}
	// A tune without the limit map has no limit.
	if got := refWithout(t, model.MAFLimit).Airflow(3.5); got != cur.Airflow(3.5) {
		t.Errorf("without a limit map the model works with %v g/s at 3.5 V, with it %v", got, cur.Airflow(3.5))
	}
}

// The boost limit is the fuel cut on overboost. Raised, it is a warning.
// Lowered below the target, the target check says so. Lowered anywhere it
// is at least named, and a limit of 0 is a serious finding of its own:
// nothing here knows whether the ECU reads it as "always cut" or "no cut".
func TestLintBoostLimitLoweredAndZero(t *testing.T) {
	fc, cur := synth(t)
	cols := fc.Map(model.BoostLimit).Cols()
	// The limit of the test tune rises with the barometric pressure; its
	// last point is the one for sea level and the highest.
	was := fc.Map(model.BoostLimit).Value(0, cols-1)
	all := func(v float64) *tune.File {
		fd := fc.Clone()
		for c := 0; c < cols; c++ {
			setCell(t, fd, model.BoostLimit, 0, c, v)
		}
		return fd
	}
	each := func(by float64) *tune.File {
		fd := fc.Clone()
		for c := 0; c < cols; c++ {
			bump(t, fd, model.BoostLimit, 0, c, by)
		}
		return fd
	}
	lint := func(fd *tune.File) []Finding { return LintDraft(model.Bind(fd), cur, cur) }

	// Every cell at 0.
	fs := lint(all(0))
	z := finding(fs, "Boost limit of 0", model.BoostLimit)
	if z == nil || z.Severity != Danger || z.Inherited {
		t.Fatalf("boost limit 0 in every cell: no serious finding of its own; the draft's findings are %q", newFindings(fs))
	}
	if want := fmt.Sprintf("at %d of its %d point(s)", cols, cols); !strings.Contains(z.Detail, want) || !strings.Contains(z.Detail, "does not know") {
		t.Errorf("boost limit 0: %s", z.Detail)
	}
	if l := finding(fs, "Boost limit lowered", model.BoostLimit); l == nil || l.Inherited || !strings.Contains(l.Detail, fmt.Sprintf("up to %.0f kPa lower", was)) {
		t.Errorf("boost limit 0: the lowering itself is not named: %q", newFindings(fs))
	}

	// One cell at 0: still serious, and it says how many.
	fd := fc.Clone()
	setCell(t, fd, model.BoostLimit, 0, cols-1, 0)
	fs = lint(fd)
	if z := finding(fs, "Boost limit of 0", model.BoostLimit); z == nil || z.Severity != Danger || !strings.Contains(z.Detail, fmt.Sprintf("at 1 of its %d point(s)", cols)) {
		t.Errorf("boost limit 0 in one cell: %q", newFindings(fs))
	}

	// Lowered a little, still well above the target: a note, nothing more.
	fs = lint(each(-5))
	l := finding(fs, "Boost limit lowered", model.BoostLimit)
	if l == nil || l.Severity != Info || l.Inherited || !strings.Contains(l.Detail, "up to 5 kPa lower") {
		t.Errorf("boost limit 5 kPa lower: %q", newFindings(fs))
	}
	if finding(fs, "Boost limit of 0", "") != nil || finding(fs, "Boost limit raised", "") != nil {
		t.Errorf("boost limit 5 kPa lower: %q", newFindings(fs))
	}
	if serious(fs) != serious(lint(fc.Clone())) {
		t.Errorf("a boost limit 5 kPa lower is serious: %q", newFindings(fs))
	}

	// Lowered to a value under the target: the target check and the note.
	fs = lint(all(100))
	if finding(fs, "Boost target at or above the boost limit", model.BoostTarget) == nil || finding(fs, "Boost limit lowered", model.BoostLimit) == nil {
		t.Errorf("boost limit 100 kPa: %q", newFindings(fs))
	}

	// Raised: as before, and no "lowered".
	fs = lint(each(20))
	if r := finding(fs, "Boost limit raised", model.BoostLimit); r == nil || r.Severity != Warn || finding(fs, "Boost limit lowered", "") != nil {
		t.Errorf("boost limit 20 kPa higher: %q", newFindings(fs))
	}

	// Raised at one end and lowered at the other: both are said.
	fd = fc.Clone()
	bump(t, fd, model.BoostLimit, 0, 0, 20)
	bump(t, fd, model.BoostLimit, 0, cols-1, -20)
	fs = lint(fd)
	if finding(fs, "Boost limit raised", model.BoostLimit) == nil || finding(fs, "Boost limit lowered", model.BoostLimit) == nil {
		t.Errorf("boost limit raised and lowered: %q", newFindings(fs))
	}

	// A current tune that already holds the 0: the finding stays serious,
	// and is marked as carried over when the draft leaves the map alone.
	f0 := all(0)
	cur0 := model.Bind(f0)
	fd = f0.Clone()
	bump(t, fd, "spark_charge_temp", 0, 12, 1)
	fs = LintDraft(model.Bind(fd), cur0, cur)
	if z := finding(fs, "Boost limit of 0", model.BoostLimit); z == nil || z.Severity != Danger || !z.Inherited {
		t.Errorf("a boost limit of 0 the current tune already holds: %+v", z)
	}
}

// A switch is judged by the position it is in, and that check speaks for
// one position only. Turned the other way against the comparison side, it
// must still get a finding of its own, whichever way it is turned.
func TestLintSwitchTurnedEitherWayIsNamed(t *testing.T) {
	base, _ := synth(t)
	cases := []struct {
		id         string
		on, off    string // the title of the finding when the draft switches it on, and off
		onS, offS  string
		viaCompare bool // true: the finding for "on" comes from the comparison, false: for "off"
	}{
		{"learning_enable", "Learning switched on", "Learning switched off", Info, Danger, true},
		{"stft_enable", "Short-term fuel trim switched on", "Short-term fuel trim switched off", Info, Warn, true},
		{model.WidebandOn, "Wideband input enabled", "Wideband input switched off", Warn, Warn, false},
		{model.MAFDelete, "MAF sensor disabled", "MAF sensor switched back on", Warn, Warn, false},
		{model.BoostDoubler, "Boost scale doubled", "Boost scale no longer doubled", Warn, Warn, false},
		{"launch_enable", "Launch mode enabled", "Launch mode switched off", Info, Info, false},
		{"wastegate_enable", "Wastegate control switched on", "Wastegate control switched off", Warn, Info, true},
	}
	for _, c := range cases {
		if base.Map(c.id) == nil {
			t.Fatalf("the test tune has no switch %s", c.id)
		}
		for _, to := range []float64{1, 0} {
			fc := base.Clone()
			setCell(t, fc, c.id, 0, 0, 1-to)
			cur := model.Bind(fc)
			fd := fc.Clone()
			setCell(t, fd, c.id, 0, 0, to)
			title, sev := c.on, c.onS
			compared := c.viaCompare
			if to == 0 {
				title, sev, compared = c.off, c.offS, !c.viaCompare
			}
			// Against a reference, against the current tune when there is no
			// reference, and against the current tune when the reference
			// lacks the switch.
			sides := []struct {
				name string
				ref  *model.Cal
				says string
			}{
				{"reference", cur, "the reference"},
				{"no reference", nil, "the current tune"},
				{"reference without the switch", refWithout(t, c.id), "the current tune"},
			}
			for _, s := range sides {
				fs := LintDraft(model.Bind(fd), cur, s.ref)
				f := finding(fs, title, c.id)
				label := fmt.Sprintf("%s switched to %v (%s)", c.id, to, s.name)
				if f == nil || f.Inherited || f.Severity != sev {
					t.Errorf("%s: want %s %q; the draft's findings are %q", label, sev, title, newFindings(fs))
					continue
				}
				if !compared {
					continue // judged by its position; the text names no side
				}
				if !strings.Contains(f.Detail, s.says) || (s.says != "the reference" && strings.Contains(f.Detail, "the reference has")) {
					t.Errorf("%s: the finding does not name the side it was compared with (%s): %s", label, s.says, f.Detail)
				}
				if got := strings.Contains(f.Detail, stoodInNote); got != (s.name == "reference without the switch") {
					t.Errorf("%s: the note that the current tune took the reference's place is %v: %s", label, got, f.Detail)
				}
			}
			// A switch the draft leaves alone gets no finding from the
			// comparison, and none that counts as the draft's.
			fs := LintDraft(model.Bind(fc.Clone()), cur, cur)
			for _, f := range fs {
				if f.MapID == c.id && !f.Inherited {
					t.Errorf("%s left at %v: a finding that is not marked as carried over: %s", c.id, 1-to, f.Title)
				}
				if f.MapID == c.id && (f.Title == c.on && c.viaCompare || f.Title == c.off && !c.viaCompare) {
					t.Errorf("%s left at %v: the comparison reports a change: %s", c.id, 1-to, f.Title)
				}
			}
		}
	}

	// The speed-density blend is judged like a switch.
	fc := base.Clone()
	m := fc.Map(model.SDBlend)
	if m == nil {
		t.Fatal("the test tune has no speed-density blend")
	}
	setCell(t, fc, model.SDBlend, 0, 0, 50)
	cur := model.Bind(fc)
	fd := fc.Clone()
	for c := 0; c < m.Cols(); c++ {
		setCell(t, fd, model.SDBlend, 0, c, 0)
	}
	fs := LintDraft(model.Bind(fd), cur, cur)
	if f := finding(fs, "Speed density no longer blended in", model.SDBlend); f == nil || f.Severity != Warn || f.Inherited {
		t.Errorf("blend taken out: %q", newFindings(fs))
	}
	// A blend of another size is a change no check judges: it is named in
	// the list of maps without a check, not passed over.
	fd = fc.Clone()
	setCell(t, fd, model.SDBlend, 0, 0, 80)
	fs = LintDraft(model.Bind(fd), cur, cur)
	name := cur.Defs.Map(model.SDBlend).Name
	if f := finding(fs, "Other maps differ from the reference", ""); f == nil || f.Inherited || !strings.Contains(f.Detail, name+" (") {
		t.Errorf("blend of another size: %q", newFindings(fs))
	}
}

// The promise behind all of the above: no map of the tune can be changed,
// in either direction, by a little or by a lot, without a finding that
// names it. Either a check of its own speaks, or one of the lists at the
// end does.
func TestLintNoMapChangesWithoutAFinding(t *testing.T) {
	fc, cur := synth(t)
	lists := []string{"Other maps differ from", "Changes the checks do not warn about"}
	named := func(fs []Finding, id, name string) (string, bool) {
		for _, f := range fs {
			if f.Inherited {
				continue
			}
			if f.MapID == id {
				return f.Severity + ": " + f.Title, true
			}
			// A finding that is worked out from several maps and carries
			// the name of another one has to say that this map differs.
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
	tried, untested := 0, []string{}
	how := map[string]int{}
	for _, m := range fc.Maps {
		d := cur.Defs.Describe(m)
		// The first cell that holds a number.
		r0, c0, ok := 0, 0, false
		for r := 0; r < m.Rows() && !ok; r++ {
			for c := 0; c < m.Cols() && !ok; c++ {
				if v := m.Value(r, c); !math.IsNaN(v) && !math.IsInf(v, 0) {
					r0, c0, ok = r, c, true
				}
			}
		}
		if !ok {
			untested = append(untested, m.ID+" (no number)")
			continue
		}
		v := m.Value(r0, c0)
		step := math.Pow(10, -float64(d.Dec))
		big := math.Max(5*step, math.Abs(v)*0.2)
		targets := []float64{v + step, v - step, v + big, v - big, 0}
		if d.Flag {
			targets = []float64{1 - v}
		}
		done := 0
		for _, to := range targets {
			for _, ref := range []*model.Cal{cur, nil} {
				fd := fc.Clone()
				dm := fd.Map(m.ID)
				before := dm.Text(r0, c0)
				if _, err := dm.Set(r0, c0, to); err != nil || dm.Text(r0, c0) == before {
					continue
				}
				done++
				tried++
				by, ok := named(LintDraft(model.Bind(fd), cur, ref), m.ID, d.Name)
				if !ok {
					side := "the reference"
					if ref == nil {
						side = "no reference"
					}
					t.Errorf("%s (%s): cell %d,%d changed from %s to %s with %s: no finding names the map", m.ID, d.Name, r0+1, c0+1, before, dm.Text(r0, c0), side)
					continue
				}
				how[by]++
			}
		}
		if done == 0 {
			untested = append(untested, m.ID)
		}
	}
	if len(untested) > 0 {
		t.Errorf("%d map(s) of the test tune could not be changed by this test: %v", len(untested), untested)
	}
	if tried < 2*len(fc.Maps) {
		t.Errorf("only %d changes were tried on %d maps", tried, len(fc.Maps))
	}
	t.Logf("%d changes on %d maps, each named by a finding: %v", tried, len(fc.Maps), how)
}

// Less ignition advance is the most common change this program suggests.
// It has to be named, since the spark check looks for more advance only,
// but as a note: it must not ask for a confirmation or read as a warning.
func TestLintLessAdvanceIsNamedAsANote(t *testing.T) {
	fc, cur := synth(t)
	fd := fc.Clone()
	// The copies of the base spark map are kept in step, as the editor
	// does: a copy left behind is a finding of its own.
	copies := []string{model.SparkBase}
	for _, id := range []string{model.SparkBaseB, "base_spark_aet"} {
		if fc.Map(id) != nil {
			copies = append(copies, id)
		}
	}
	for _, id := range copies {
		for r := 9; r <= 11; r++ {
			for c := 11; c <= 13; c++ {
				bump(t, fd, id, r, c, -2)
			}
		}
	}
	fs := LintDraft(model.Bind(fd), cur, cur)
	name := cur.Defs.Map(model.SparkBase).Name
	var mine []Finding
	for _, f := range fs {
		if !f.Inherited {
			mine = append(mine, f)
		}
	}
	q := finding(mine, "Changes the checks do not warn about", "")
	if q == nil || q.Severity != Info || !strings.Contains(q.Detail, name+" (9 cell(s), by up to -2.0") || !strings.Contains(q.Detail, fmt.Sprintf("The draft itself changes %d of them", len(copies))) {
		t.Fatalf("nine cells with 2 degrees less advance: %q", newFindings(fs))
	}
	if !strings.Contains(q.Detail, "the checks have no opinion on them") {
		t.Errorf("the note reads as approval: %s", q.Detail)
	}
	for _, f := range mine {
		if f.Severity != Info && f.Title != "Demonstration data" {
			t.Errorf("less advance gives a finding above a note: %s: %s", f.Severity, f.Title)
		}
		if strings.HasPrefix(f.Title, "Other maps differ") {
			t.Errorf("the spark map, which has a check of its own, is listed among the maps without one: %s", f.Detail)
		}
	}
	// The same against the current tune alone.
	fs = LintDraft(model.Bind(fd), cur, nil)
	if q := finding(fs, "Changes the checks do not warn about", ""); q == nil || q.Inherited || !strings.Contains(q.Detail, "differ from the current tune") || strings.Contains(q.Detail, "the reference") {
		t.Errorf("without a reference: %q", newFindings(fs))
	}
	// The copies that were kept in step are named with it.
	for _, id := range copies[1:] {
		if !strings.Contains(q.Detail, cur.Defs.Map(id).Name+" (9 cell(s)") {
			t.Errorf("the copy %s of the spark map is not named: %s", id, q.Detail)
		}
	}
	// A copy that is left behind is a warning of its own, as before.
	if len(copies) > 1 {
		fd2 := fc.Clone()
		bump(t, fd2, model.SparkBase, 10, 12, -2)
		if fs := LintDraft(model.Bind(fd2), cur, cur); finding(fs, "Variant map left behind", "") == nil {
			t.Errorf("a copy left behind: %q", newFindings(fs))
		}
	}
	// A tune that differs from the reference this way before the draft
	// touches it: the list is marked as carried over.
	cur2 := model.Bind(fd)
	fd3 := fd.Clone()
	bump(t, fd3, "spark_charge_temp", 0, 12, 1)
	fs = LintDraft(model.Bind(fd3), cur2, cur)
	if q := finding(fs, "Changes the checks do not warn about", ""); q == nil || !q.Inherited || !strings.Contains(q.Detail, "the draft changes none of these maps") {
		t.Errorf("a difference the current tune already holds: %+v", q)
	}
}
