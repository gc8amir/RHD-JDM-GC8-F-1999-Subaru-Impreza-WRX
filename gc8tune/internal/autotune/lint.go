package autotune

import (
	"bytes"
	"fmt"
	"math"
	"sort"
	"strings"

	"gc8tune/internal/defs"
	"gc8tune/internal/grid"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// Lint looks at a tune on its own and against a reference tune (normally the
// base map or the stock calibration) and lists settings that deserve a second
// look before the tune goes into the car. It changes nothing.
//
// Most checks compare with the reference instead of judging a value in
// isolation, because what is safe for this engine is defined by a known-good
// calibration rather than by a number picked by this program.
func Lint(cal, ref *model.Cal) []Finding { return lint(cal, ref, nil) }

// LintDraft checks a draft the way Lint does and also uses the tune the draft
// was made from. That tells apart two things a comparison with the reference
// cannot: what the draft itself pushes further from the reference, and what
// the current tune already carried before the draft touched anything.
//
// The serious level of the three graded comparisons (ignition advance,
// power-mode mixture, boost target) is reserved for cells the draft itself
// moves in the risky direction. A finding the draft does not add to is
// marked Inherited. Checks that do not depend on the reference (a switched
// off safety function, a MAF curve that falls, a boost target at the fuel
// cut) keep their level either way: they describe the file that would be
// flashed, whoever put them there.
func LintDraft(draft, cur, ref *model.Cal) []Finding {
	if draft == nil || draft.Tune == nil || cur == nil || cur.Tune == nil || !cur.Supported() || !draft.Supported() {
		return lint(draft, ref, nil)
	}
	out := lint(draft, ref, cur)
	type key struct{ title, mapID, detail string }
	before := map[key]bool{}
	for _, f := range lint(cur, ref, nil) {
		before[key{f.Title, f.MapID, f.Detail}] = true
	}
	sameValues := func(id string) bool {
		a, b := draft.Table(id), cur.Table(id)
		if a == nil || b == nil {
			return a == nil && b == nil
		}
		return sameShape(a.Z, b.Z) && diffCells(a.Z, b.Z, 0) == 0
	}
	// A map was left alone only if the maps that hold its axis breakpoints
	// were left alone as well: with other breakpoints the same numbers apply
	// at other engine speeds and loads.
	same := func(id string) bool {
		if !sameValues(id) {
			return false
		}
		if dm := draft.Defs.Map(id); dm != nil {
			for _, a := range []*defs.Axis{dm.X, dm.Y} {
				if a != nil && a.Kind == defs.KindIndex && !sameValues(a.MapID) {
					return false
				}
			}
		}
		return true
	}
	for i := range out {
		f := &out[i]
		// A finding that is not about a map (no reference loaded, the
		// demonstration marker) is neither the draft's nor the tune's doing.
		if f.Inherited || f.MapID == "" || !before[key{f.Title, f.MapID, f.Detail}] {
			continue
		}
		// The same sentence holds for the current tune. It only counts as
		// carried over when the draft left every map behind it alone.
		ok := same(f.MapID)
		for _, id := range f.deps {
			ok = ok && same(id)
		}
		f.Inherited = ok
	}
	return out
}

// lint does the work of Lint and LintDraft. cur is the tune the draft was
// made from, or nil when that is not known.
func lint(cal, ref, cur *model.Cal) (out []Finding) {
	// standIn says which side the comparison in hand is made with: the
	// reference, or (true) the tune the draft was made from standing in for
	// it. rtAll sets it for the maps it is asked for, and every finding is
	// stamped with it as it is added.
	standIn := false
	add := func(sev, mapID, title, format string, a ...any) {
		out = append(out, Finding{Severity: sev, Title: title, Detail: fmt.Sprintf(format, a...), MapID: mapID, stoodIn: standIn})
	}
	// alsoFrom names further maps the finding just added was worked out from.
	alsoFrom := func(ids ...string) { out[len(out)-1].deps = ids }
	// was returns the same table of the tune the draft was made from, when
	// that tune is known and the table has the shape of like.
	was := func(id string, like *model.Table) *model.Table {
		if cur == nil || like == nil {
			return nil
		}
		t := cur.Table(id)
		if t == nil || !sameShape(t.Z, like.Z) {
			return nil
		}
		return t
	}
	// looked holds the maps that a finding of a check of their own speaks
	// about. Whatever else differs from the reference is named at the end,
	// so that a change these checks have no opinion on does not pass in
	// silence.
	looked := map[string]bool{}
	look := func(ids ...string) {
		for _, id := range ids {
			looked[id] = true
		}
	}
	// seen holds the maps that a check of their own has compared, whether
	// or not it found something to say. Most of those checks look one way
	// only: for more advance, a leaner target, more boost. A map that was
	// seen, differs, and is spoken about by no finding has changed in a way
	// its check does not warn about. It is named at the end as well, apart
	// from the maps that no check looks at.
	seen := map[string]bool{}
	see := func(ids ...string) {
		for _, id := range ids {
			seen[id] = true
		}
	}
	if cal == nil || cal.Tune == nil {
		return out
	}
	if bytes.Contains(cal.Tune.Bytes(), []byte(sim.Marker)) {
		add(Danger, "", "Demonstration data", "This tune is synthetic demonstration data. Its values are made up and it must never be flashed. Draft writing is disabled for it.")
	}
	if !cal.Supported() {
		add(Danger, "", "Not an AE481 tune", "This file is for calibration %q. This program only knows the AE481 calibration of the 1999 JDM Impreza WRX.", cal.Tune.CalID())
		return out
	}
	var noDef, absent []string
	for _, is := range cal.Report.Issues {
		switch {
		case is.Severity == defs.Error:
			add(Danger, is.MapID, "File check", "%s", is.Message)
		case is.Kind == defs.NoDefinition:
			noDef = append(noDef, is.MapID)
		case is.Kind == defs.NotInFile:
			absent = append(absent, is.MapID)
		case is.Kind == defs.SecondSize:
			// Not a fault of the file: the table has the second size its
			// definition names. A note, so that the review says what was
			// not looked at and why.
			add(Info, is.MapID, "Table kept as it is", "%s", is.Message)
		default:
			add(Warn, is.MapID, "File check", "%s", is.Message)
		}
	}
	// Axis breakpoints out of order. The program refuses every change that
	// would cause this, so it can only come with the file; it is checked
	// here all the same, because the maps on such an axis drop out of every
	// comparison below and a table lookup along it is not defined.
	for _, d := range cal.Defs.Maps {
		if !d.IsAxis {
			continue
		}
		m := cal.Tune.Map(d.ID)
		if m == nil || m.Rows() != 1 || m.Cols() < 2 {
			continue
		}
		v := m.Values()[0]
		bad := false
		for _, x := range v {
			bad = bad || math.IsNaN(x) || math.IsInf(x, 0)
		}
		if bad || grid.Monotonic(v) == 0 {
			add(Danger, d.ID, "Axis breakpoints out of order", "The breakpoints of %s do not rise (or fall) from one position to the next. How the ECU reads a table along such an axis is not defined, and the maps that use it are left out of every comparison in this list. Put the breakpoints in order before this tune is used.", d.Name)
		}
	}
	if len(noDef) > 0 {
		add(Info, "", "Maps without a description", "%d map(s) in this file are not known to this program: %s. They are kept exactly as they are, shown as plain numbers and left out of the analyses. These checks cannot judge them; they only say when one of them differs from the reference. A tune saved by a newer projectLAMBDA version can hold such maps.", len(noDef), idList(noDef))
	}
	if len(absent) > 0 {
		add(Info, "", "Maps missing from this file", "%d map(s) this program knows for this calibration are not in the file: %s. Analyses and checks that need them are skipped.", len(absent), idList(absent))
	}

	// Switches. Each of these is judged by the value it has, whatever the
	// reference holds. That speaks for one of the two positions only; a
	// switch that stands the other way than in the reference is compared
	// further down.
	if cal.Table("learning_enable") != nil && !cal.Flag("learning_enable") {
		add(Danger, "learning_enable", "Learning switched off", "Fuel and spark learning is disabled. The vendor's description of this switch says knock protection is disabled with it.")
	}
	if cal.Table("stft_enable") != nil && !cal.Flag("stft_enable") {
		add(Warn, "stft_enable", "Short-term fuel trim switched off", "Closed-loop fuel correction is disabled; the engine runs on the MAF calibration alone at all times.")
	}
	if cal.Flag(model.WidebandOn) {
		add(Warn, model.WidebandOn, "Wideband input enabled", "The front oxygen sensor input is treated as a wideband signal. With the stock narrowband sensor fitted this must be off, or closed-loop fuelling will be wrong.")
	}
	if cal.Flag(model.MAFDelete) {
		add(Warn, model.MAFDelete, "MAF sensor disabled", "Airflow comes from the speed-density calculation. The MAF and fuelling modules of this program do not apply.")
	} else if cal.UsesSpeedDensity() {
		add(Warn, model.SDBlend, "Speed density blended in", "Part of the airflow figure comes from the speed-density calculation. The MAF module of this program does not apply.")
	}
	if cal.Flag(model.BoostDoubler) {
		add(Warn, model.BoostDoubler, "Boost scale doubled", "Boost targets and the boost limit are doubled. That is meant for a different pressure sensor; with the stock sensor it must be off.")
	}
	if cal.Flag("launch_enable") {
		add(Info, "launch_enable", "Launch mode enabled", "Launch mode holds the engine on a rev limiter at a standstill, which is hard on the driveline and the exhaust.")
	}
	if cal.Table("wastegate_enable") != nil && !cal.Flag("wastegate_enable") {
		add(Info, "wastegate_enable", "Wastegate control switched off", "The ECU does not drive the boost solenoid; boost is whatever the wastegate spring gives.")
	}

	// Self-consistency.
	if t := cal.Table(model.MAFScale); t != nil {
		// Every pair of neighbouring points is looked at: two equal points
		// low on the curve must not hide a fall further up.
		at, falls := -1, 0
		for i := 1; i < len(t.Z[0]); i++ {
			if t.Z[0][i] < t.Z[0][i-1] {
				falls++
				if at < 0 {
					at = i
				}
			}
		}
		if falls > 0 {
			more := ""
			if falls > 1 {
				more = fmt.Sprintf(" It falls at %d more place(s) further up the curve.", falls-1)
			}
			add(Danger, model.MAFScale, "MAF curve goes backwards", "Airflow falls between %.2f V and %.2f V.%s More voltage must never mean less air.", t.X[at-1], t.X[at], more)
		}
	}
	// Learned advance below zero. The ECU adds learned × multiplier to the
	// base map and lowers the multiplier after knock. With a negative value
	// that works backwards: less multiplier, more advance.
	for _, id := range []string{model.SparkLearned, model.SparkLearnedB} {
		t := cal.Table(id)
		if t == nil {
			continue
		}
		n, low := 0, 0.0
		for _, row := range t.Z {
			for _, v := range row {
				if v < -0.05 {
					n++
					low = math.Min(low, v)
				}
			}
		}
		if n > 0 {
			add(Warn, id, "Learned advance below zero", "%d cell(s) of %s are negative, down to %.1f°. The engine gets base + learned × the ignition advance multiplier, and the ECU lowers the multiplier after knock. Where the learned value is negative, a lower multiplier means more advance, the opposite of what the multiplier is for.", n, name(cal, id), low)
		}
	}
	if b, m := cal.Table(model.WGBase), cal.Table(model.WGMax); b != nil && m != nil && len(b.Z) == len(m.Z) {
		n := 0
		for r := range b.Z {
			for c := range b.Z[r] {
				if c < len(m.Z[r]) && b.Z[r][c] > m.Z[r][c]+0.05 {
					n++
				}
			}
		}
		if n > 0 {
			add(Info, model.WGBase, "Base duty above maximum duty", "%d cell(s) of the base wastegate duty are higher than the maximum duty table at the same point. The maximum wins, so those base values have no effect.", n)
		}
	}
	// A boost limit of 0. The check of the target against the limit below
	// cannot use it, and what the ECU does with it is not known here.
	if bl := cal.Table(model.BoostLimit); bl != nil {
		zero, cells := 0, 0
		for _, row := range bl.Z {
			for _, v := range row {
				cells++
				if v <= 0 {
					zero++
				}
			}
		}
		if zero > 0 {
			add(Danger, model.BoostLimit, "Boost limit of 0", "The boost limit is 0 kPa at %d of its %d point(s). This program does not know what the ECU does with a limit of 0. Taken as it stands, fuel is cut at any manifold pressure and the engine does not run. Taken as \"no limit\", the fuel cut that is the last line of defence against an overboost is gone. Find out which before a file with this value is used.", zero, cells)
		}
	}
	// A MAF limit of 0, for the same reason. The comparison of the MAF
	// calibration further down reads it both ways.
	if lim, ok := cal.Scalar(model.MAFLimit); ok && lim <= 0 {
		add(Warn, model.MAFLimit, "MAF limit of 0", "The MAF limit is 0 g/s. This program does not know what the ECU does with a limit of 0. Taken as it stands, as the largest airflow the sensor is taken to read, the ECU works with no air at all, whatever the engine takes in. Taken as \"no limit\", the airflow reading is not capped anywhere. The comparison of the MAF calibration with the reference reads the limit both ways and shows the reading in which the tunes differ more. Find out which the ECU does before a file with this value is used.")
	}
	// Boost target against the fuel-cut limit, at sea level pressure.
	if bt, bl := cal.Table(model.BoostTarget), cal.Table(model.BoostLimit); bt != nil && bl != nil {
		maxT := math.Inf(-1)
		for _, row := range bt.Z {
			for _, v := range row {
				maxT = math.Max(maxT, v)
			}
		}
		if cal.Flag(model.BoostDoubler) {
			maxT *= 2
		}
		cut := cal.BoostCut(101.3)
		if !math.IsNaN(cut) && cut > 0 {
			switch gap := cut - maxT; {
			case gap <= 0:
				add(Danger, model.BoostTarget, "Boost target at or above the boost limit", "The highest boost target is %.0f kPa and the boost limit at sea level is %.0f kPa. The engine would hit fuel cut on target.", maxT, cut)
			case gap < 10:
				add(Warn, model.BoostTarget, "Little room between boost target and boost limit", "The highest boost target is %.0f kPa, only %.0f kPa below the boost limit of %.0f kPa at sea level. Normal overshoot would reach the fuel cut.", maxT, gap, cut)
			}
		}
	}

	// Without a reference there is still something to compare a draft with:
	// the tune it was made from. The comparisons below then show what the
	// draft itself changes, with the same thresholds. What the current tune
	// carries beyond a base map stays unseen, and the finding says so.
	noRef := ref == nil || !ref.Supported()
	if noRef {
		if cur == nil || !cur.Supported() {
			add(Info, "", "No reference tune", "Load the base map or the stock calibration as a reference to have ignition, fuel, boost and limiter settings compared against it.")
			return out
		}
		add(Warn, "", "No reference tune", "No reference is open, so the draft is compared with the current tune instead. The checks below then see what this draft changes and nothing else: whatever the current tune itself holds beyond the base map or the stock calibration goes unseen. Open the base map or the stock calibration as the reference to have that compared as well.")
		ref = cur
	}
	compareFrom := len(out)
	// fellBack says, for each map that was last asked for, whether the
	// reference lacks it or holds it in another size, so that it was
	// compared with the tune the draft was made from instead. A reference
	// that cannot be compared in a map must not be worse than no reference
	// at all.
	fellBack := map[string]bool{}
	defer func() {
		// The sentences below are written for a reference. Where the current
		// tune stood in for it in the comparison a finding comes from, the
		// finding must say so; where the reference was used, it must not.
		for i := compareFrom; i < len(out); i++ {
			f := &out[i]
			if f.stoodIn && !noRef {
				f.Detail += " The reference does not hold this map in a size that can be compared, so the current tune took its place in this comparison."
			}
			if f.stoodIn || noRef {
				f.Title = strings.ReplaceAll(f.Title, "the reference", "the current tune")
				f.Detail = strings.ReplaceAll(f.Detail, "the reference", "the current tune")
			}
		}
	}()
	// rtAll returns the tables the listed maps are compared with: those of
	// the reference when it holds every one of them in the size this tune
	// has, otherwise those of the tune the draft was made from, otherwise
	// nil. The maps of one comparison all come from the same side.
	rtAll := func(ids ...string) []*model.Table {
		standIn = false
		pick := func(from func(id string, like *model.Table) *model.Table) []*model.Table {
			ts := make([]*model.Table, len(ids))
			for i, id := range ids {
				a := cal.Table(id)
				if a == nil {
					return nil
				}
				if ts[i] = from(id, a); ts[i] == nil {
					return nil
				}
			}
			return ts
		}
		if ts := pick(func(id string, like *model.Table) *model.Table {
			if r := ref.Table(id); r != nil && sameShape(r.Z, like.Z) {
				return r
			}
			return nil
		}); ts != nil {
			for _, id := range ids {
				fellBack[id] = false
			}
			return ts
		}
		if noRef {
			return nil
		}
		ts := pick(was)
		if ts != nil {
			standIn = true
			for _, id := range ids {
				fellBack[id] = true
			}
		}
		return ts
	}
	rt := func(id string) *model.Table {
		if ts := rtAll(id); ts != nil {
			return ts[0]
		}
		return nil
	}
	// side returns the tune that a map on the comparison side came from. It
	// is asked after rt or rtAll has been called for that map, within the
	// same check.
	side := func(id string) *model.Cal {
		if fellBack[id] {
			return cur
		}
		return ref
	}

	// differing names, in the finding just added, the maps among ids that
	// differ from the side they were compared with. It is for a finding
	// that is worked out from several maps and carries the name of one: a
	// change to the learned spark map or to the MAF bias must not be
	// reported under the name of another map alone. It is asked after
	// rtAll, within the same check.
	differing := func(ids ...string) {
		f := &out[len(out)-1]
		var names []string
		for _, id := range ids {
			a, c := cal.Table(id), side(id)
			if a == nil || c == nil {
				continue
			}
			if r := c.Table(id); r != nil && sameShape(a.Z, r.Z) && diffCells(a.Z, r.Z, 0) > 0 {
				names = append(names, name(cal, id))
				f.named = append(f.named, id)
			}
		}
		if len(names) > 0 {
			f.Detail += " Of the maps this is worked out from, these differ from the reference: " + strings.Join(names, "; ") + "."
		}
	}

	// A comparison needs the same map in the same size on both sides. Where
	// the reference lacks one, the checks below skip it; say so instead of
	// letting silence look like agreement.
	if cal.Tune != nil && ref.Tune != nil {
		var known, unknown []string
		for _, m := range cal.Tune.Maps {
			rm := ref.Tune.Map(m.ID)
			if rm != nil && rm.Rows() == m.Rows() && rm.Cols() == m.Cols() {
				continue
			}
			if cal.Defs.Map(m.ID) != nil {
				known = append(known, m.ID)
			} else {
				unknown = append(unknown, m.ID)
			}
		}
		if len(known) > 0 {
			instead := "The checks that compare those maps with the reference were skipped."
			if cur != nil && !noRef {
				instead = "The checks that compare those maps compare them with the current tune instead, and say so; a map the current tune does not hold in that size either is skipped."
			}
			add(Warn, "", "Reference cannot be compared in every map", "%d map(s) are missing from the reference or have another size there: %s. %s", len(known), idList(known), instead)
		}
		if len(unknown) > 0 {
			add(Info, "", "Reference lacks maps of this tune", "%d map(s) without a description are not in the reference in the same size: %s. They cannot be compared. That is expected when the two files were saved by different projectLAMBDA versions.", len(unknown), idList(unknown))
		}
		var extra []string
		for _, m := range ref.Tune.Maps {
			if cal.Tune.Map(m.ID) == nil {
				extra = append(extra, m.ID)
			}
		}
		if len(extra) > 0 {
			add(Info, "", "Reference holds maps this tune lacks", "%d map(s) of the reference are not in this tune: %s.", len(extra), idList(extra))
		}
	}

	// Comparisons with the reference.
	// Switches first. Each was judged above by the value it has, and that
	// check speaks for one of its two positions only. A switch that the
	// reference holds the other way, and that now stands in the position
	// the check above is silent about, is named here: no switch is turned
	// without a finding.
	for _, sw := range []struct {
		id            string
		quiet         bool // the position the check above says nothing about
		sev           string
		title, detail string
	}{
		{"learning_enable", true, Info, "Learning switched on", "Fuel and spark learning is enabled; the reference has it disabled. The vendor's description of this switch says knock protection is disabled while it is off."},
		{"stft_enable", true, Info, "Short-term fuel trim switched on", "Closed-loop fuel correction is enabled; the reference has it disabled."},
		{model.WidebandOn, false, Warn, "Wideband input switched off", "The front oxygen sensor input is treated as the stock narrowband signal; the reference treats it as a wideband signal. With a wideband sensor wired to that input this must be on, or closed-loop fuelling will be wrong."},
		{model.MAFDelete, false, Warn, "MAF sensor switched back on", "Airflow comes from the MAF sensor and its calibration; the reference has the MAF sensor disabled and takes airflow from the speed-density calculation. On a car without a working MAF sensor, or with an intake the MAF calibration in this file was not made for, fuelling and the load the ECU works with will be wrong."},
		{model.BoostDoubler, false, Warn, "Boost scale no longer doubled", "Boost targets and the boost limit count as they are stored; the reference doubles them, which is meant for a different pressure sensor. With that sensor fitted this must be on. The comparisons of the boost maps take the scale of each tune into account."},
		{"launch_enable", false, Info, "Launch mode switched off", "Launch mode is disabled; the reference has it enabled."},
		{"wastegate_enable", true, Warn, "Wastegate control switched on", "The ECU drives the boost solenoid; the reference has that switched off, so that boost is whatever the wastegate spring gives. With it on, boost is driven towards the boost target map through the wastegate duty maps: expect more boost than with it off. Look at the boost target, the boost limit and the wastegate duty maps of this file before it is used. The comparisons of those maps say what differs from the reference, not whether the values suit the car."},
	} {
		a, r := cal.Table(sw.id), rt(sw.id)
		if a == nil || r == nil {
			continue
		}
		see(sw.id)
		switch on := cal.Flag(sw.id); {
		case on == side(sw.id).Flag(sw.id):
		case on != sw.quiet:
			look(sw.id) // the finding about the position it is in speaks about it
		default:
			add(sw.sev, sw.id, sw.title, "%s", sw.detail)
			look(sw.id)
		}
	}
	// The speed-density blend is a table, not a switch, but it is judged
	// like one: by whether any of it is blended in. A blend of another size
	// is a change no check judges, and is named at the end.
	if a, r := cal.Table(model.SDBlend), rt(model.SDBlend); a != nil && r != nil && !cal.Flag(model.MAFDelete) {
		blended := func(t *model.Table) bool {
			for _, v := range t.Z[0] {
				if v > 0 {
					return true
				}
			}
			return false
		}
		switch now, before := blended(a), blended(r); {
		case now && !before:
			look(model.SDBlend) // "Speed density blended in" above is about this change
		case !now && before:
			add(Warn, model.SDBlend, "Speed density no longer blended in", "All of the airflow figure comes from the MAF sensor and its calibration; in the reference part of it comes from the speed-density calculation. Fuelling and the load the ECU works with then rest on the MAF calibration of this file alone.")
			look(model.SDBlend)
		}
	}
	// Axis breakpoints next. A map keeps its numbers when its axis is moved,
	// but every one of them then applies at another engine speed, load or
	// throttle opening, so the map changes without one of its cells changing.
	for _, dm := range cal.Defs.Maps {
		if !dm.IsAxis {
			continue
		}
		a, r := cal.Table(dm.ID), rt(dm.ID)
		if a == nil || r == nil {
			continue
		}
		look(dm.ID)
		n, most := 0, 0.0
		for j := range a.Z[0] {
			if d := math.Abs(a.Z[0][j] - r.Z[0][j]); d > 1e-9 {
				n++
				most = math.Max(most, d)
			}
		}
		if n == 0 {
			continue
		}
		// The maps read through this axis, and which of them the checks
		// further down compare with the reference at the same operating
		// point.
		var users, compared []string
		for _, om := range cal.Defs.Maps {
			if cal.Table(om.ID) == nil {
				continue
			}
			if (om.X != nil && om.X.Kind == defs.KindIndex && om.X.MapID == dm.ID) || (om.Y != nil && om.Y.Kind == defs.KindIndex && om.Y.MapID == dm.ID) {
				users = append(users, om.Name)
				switch om.ID {
				case model.SparkBase, model.SparkLearned, model.SparkBaseB, model.SparkLearnedB, model.PEInitial, model.PEFinal, model.PESafe, model.FuelBase, model.BoostTarget, model.WGBase, model.WGMax:
					compared = append(compared, om.Name)
				}
			}
		}
		part := ""
		u := was(dm.ID, a)
		mine := 0
		if u != nil {
			for j := range a.Z[0] {
				if math.Abs(a.Z[0][j]-u.Z[0][j]) > 1e-9 {
					mine++
				}
			}
			if mine == 0 {
				part = " The current tune already has these breakpoints; the draft does not move them."
			} else {
				part = fmt.Sprintf(" The draft itself moves %d of them.", mine)
			}
		}
		use := " This program describes no map that is read through it."
		if len(users) > 0 {
			use = fmt.Sprintf(" It is the axis of: %s. Those maps keep their numbers, but a cell on a moved breakpoint now applies at another point of the axis, so the engine can get other values although no cell of those maps changed, and a cell-by-cell look at them against the reference no longer compares the same operating point.", strings.Join(users, ", "))
			switch {
			case len(compared) == 0:
				use += " These checks do not compare those maps with the reference."
			case len(compared) == len(users):
				use += " The checks below compare them with the reference at the same operating point instead."
			default:
				use += fmt.Sprintf(" The checks below compare %s with the reference at the same operating point instead; the other maps on this axis are not compared with the reference.", strings.Join(compared, ", "))
			}
		}
		add(Warn, dm.ID, "Axis breakpoints differ from the reference", "%s differs from the reference at %d of its %d breakpoint(s), by up to %s %s.%s%s", dm.Name, n, len(a.Z[0]), fmt.Sprintf("%.*f", dm.Dec, most), dm.Units, part, use)
		out[len(out)-1].Inherited = u != nil && mine == 0
	}
	// Ignition, for one set of spark maps. The advance the engine gets is
	// base + learned × multiplier. That is a straight line in the multiplier,
	// so its largest excess over the reference lies at one of the two ends:
	// at a multiplier of 1 (base + learned) or of 0 (the base map alone).
	// Both are compared and the larger counts: advance moved from the learned
	// map into the base map is advance the engine keeps when the ECU has
	// lowered the multiplier after knock.
	sparkSet := func(baseID, learnedID, set string) {
		if !cal.Has(baseID, learnedID) {
			return
		}
		cb, cl := cal.Table(baseID), cal.Table(learnedID)
		rs := rtAll(baseID, learnedID)
		if rs == nil || !sameShape(cb.Z, cl.Z) {
			return
		}
		rb, rl := rs[0], rs[1]
		ub, ul := was(baseID, cb), was(learnedID, cl)
		al, moved := onCommonAxes(cb, cl, rb, rl, ub, ul)
		cb, cl, rb, rl, ub, ul = al[0], al[1], al[2], al[3], al[4], al[5]
		see(baseID, learnedID)
		what, how := counted(moved)
		known := ub != nil && ul != nil
		n, nHigh := 0, 0
		worst, wr, wc, worstAt0 := 0.0, 0, 0, false
		// What decides the serious level: the largest excess over the
		// reference at high load, among the cells the draft itself raised
		// (every cell when the tune the draft came from is not known).
		worstHigh := 0.0
		raised, raisedHigh, raisedBy := 0, 0, 0.0
		baseUp, baseUpMine := 0, 0
		for r := range cb.Z {
			for c := range cb.Z[r] {
				d1 := cb.Z[r][c] + cl.Z[r][c] - (rb.Z[r][c] + rl.Z[r][c])
				d0 := cb.Z[r][c] - rb.Z[r][c]
				d := math.Max(d1, d0)
				if d0 > 0.05 {
					baseUp++
					if ub != nil && cb.Z[r][c] > ub.Z[r][c]+1e-9 {
						baseUpMine++
					}
				}
				if d <= 0.05 {
					continue
				}
				n++
				high := reachesHighLoad(cb.X, c)
				if high {
					nHigh++
				}
				if d > worst {
					worst, wr, wc, worstAt0 = d, r, c, d0 > d1+0.05
				}
				mine := true
				if known {
					// Any increase over the current tune, at either end of
					// the multiplier, is the draft's doing.
					by := math.Max(cb.Z[r][c]+cl.Z[r][c]-(ub.Z[r][c]+ul.Z[r][c]), cb.Z[r][c]-ub.Z[r][c])
					mine = by > 1e-9
					if mine {
						raised++
						raisedBy = math.Max(raisedBy, by)
						if high {
							raisedHigh++
						}
					}
				}
				if mine && high {
					worstHigh = math.Max(worstHigh, d)
				}
			}
		}
		if n > 0 {
			sev := Info
			if nHigh > 0 {
				sev = Warn
			}
			if worstHigh >= 3-1e-6 {
				sev = Danger
			}
			where := ""
			if cb.X != nil && cb.Y != nil {
				where = fmt.Sprintf(" at %.0f rpm, %.2f g/rev", cb.Y[wr], cb.X[wc])
			}
			if worstAt0 {
				where += ", with the multiplier at 0"
			}
			part := ""
			if known && raised == 0 {
				part = " The current tune already carries all of it; the draft adds no advance to these cells."
			} else if known {
				part = fmt.Sprintf(" The draft itself raises %d of them (%d in the part read at 1.0 g/rev or more), by up to %.1f° over the current tune.", raised, raisedHigh, raisedBy)
			}
			add(sev, baseID, "More ignition advance than the reference"+set, "%d %s carry more ignition advance than the reference, %d of them in the part of the map that is read at 1.0 g/rev or more. The advance is base + learned × the ignition advance multiplier; it was compared with the multiplier at 1 and at 0, and the larger increase counts. The largest increase is %.1f°%s.%s%s Added timing is only as safe as the fuel and the knock logs behind it.", n, what, nHigh, worst, where, part, how)
			alsoFrom(learnedID)
			out[len(out)-1].Inherited = known && raised == 0
			differing(baseID, learnedID)
			look(baseID, learnedID)
		}
		if baseUp > 0 {
			part := ""
			if ub != nil && baseUpMine == 0 {
				part = " The current tune already has them that high; the draft raises none of them."
			} else if ub != nil {
				part = fmt.Sprintf(" The draft itself raises %d of them.", baseUpMine)
			}
			add(Info, baseID, "Base spark raised"+set, "%d %s of the base spark map are higher than the reference.%s%s The base map is what remains when the ECU has withdrawn the learned advance after knock, so raising it reduces that safety margin.", baseUp, what, part, how)
			out[len(out)-1].Inherited = ub != nil && baseUpMine == 0
			look(baseID)
		}
	}
	// twins reports whether map b is a copy of map a in every tune involved:
	// this one, the reference and, when it is known, the tune the draft was
	// made from. Only then is a finding about a also the whole truth about b.
	// (A copy that the draft has just brought in line with its main map is
	// not one: against the current tune it changed.)
	twins := func(a, b string) bool {
		one := func(c *model.Cal) bool {
			ta, tb := c.Table(a), c.Table(b)
			return ta != nil && tb != nil && sameAxes(ta, tb) && diffCells(ta.Z, tb.Z, 0) == 0
		}
		return one(cal) && one(ref) && (cur == nil || one(cur))
	}
	// copiesToo names, in the findings added since from about a main map,
	// the copies of it that are judged with it (twins in every tune
	// involved) and that differ from the side it was compared with. Such a
	// copy differs in the same cells as its main map, and it is named as
	// well: every map that differs is named by a finding.
	copiesToo := func(from int, pairs ...[2]string) {
		for i := from; i < len(out); i++ {
			f := &out[i]
			var ids, names []string
			for _, p := range pairs {
				about := f.MapID == p[0]
				for _, d := range f.deps {
					about = about || d == p[0]
				}
				a, c := cal.Table(p[1]), side(p[0])
				if !about || a == nil || c == nil {
					continue
				}
				if r := c.Table(p[1]); r == nil || !sameShape(a.Z, r.Z) || diffCells(a.Z, r.Z, 0) == 0 {
					continue
				}
				ids = append(ids, p[1])
				names = append(names, name(cal, p[1]))
			}
			if len(ids) == 0 {
				continue
			}
			f.deps = append(append([]string(nil), f.deps...), ids...)
			f.named = append(append([]string(nil), f.named...), ids...)
			f.Detail += " Copies kept in step hold the same values in every tune compared, so these differ from the reference in the same cells: " + strings.Join(names, "; ") + "."
		}
	}
	sparkFrom := len(out)
	sparkSet(model.SparkBase, model.SparkLearned, "")
	// Map set B is judged the same way, unless that would be the same
	// statement a second time.
	if twins(model.SparkBase, model.SparkBaseB) && twins(model.SparkLearned, model.SparkLearnedB) {
		// What was said about the main maps holds for their copies, and
		// the findings name them. Where nothing was said about a main map,
		// nothing is said about its copy: it is named at the end.
		see(model.SparkBaseB, model.SparkLearnedB)
		if looked[model.SparkBase] {
			look(model.SparkBaseB)
		}
		if looked[model.SparkLearned] {
			look(model.SparkLearnedB)
		}
		copiesToo(sparkFrom, [2]string{model.SparkBase, model.SparkBaseB}, [2]string{model.SparkLearned, model.SparkLearnedB})
	} else {
		sparkSet(model.SparkBaseB, model.SparkLearnedB, ", map set B")
	}
	// The spark map used during traction control has no learned map of its
	// own in the descriptions, so its cells are compared as they are.
	if id := "base_spark_aet"; twins(model.SparkBase, id) {
		see(id)
		if looked[model.SparkBase] {
			look(id)
		}
		copiesToo(sparkFrom, [2]string{model.SparkBase, id})
	} else if a, r := cal.Table(id), rt(id); a != nil && r != nil {
		u := was(id, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		see(id)
		n, nHigh, raised := 0, 0, 0
		worst, worstHigh := 0.0, 0.0
		for i := range a.Z {
			for j := range a.Z[i] {
				d := a.Z[i][j] - r.Z[i][j]
				if d <= 0.05 {
					continue
				}
				n++
				worst = math.Max(worst, d)
				high := reachesHighLoad(a.X, j)
				if high {
					nHigh++
				}
				mine := u == nil || a.Z[i][j] > u.Z[i][j]+1e-9
				if mine && u != nil {
					raised++
				}
				if mine && high {
					worstHigh = math.Max(worstHigh, d)
				}
			}
		}
		if n > 0 {
			sev := Info
			if nHigh > 0 {
				sev = Warn
			}
			if worstHigh >= 3-1e-6 {
				sev = Danger
			}
			part := ""
			if u != nil && raised == 0 {
				part = " The current tune already has all of it; the draft raises none of these cells."
			} else if u != nil {
				part = fmt.Sprintf(" The draft itself raises %d of them.", raised)
			}
			add(sev, id, "More ignition advance than the reference, traction-control map", "%d %s of %s are higher than the reference, %d of them in the part of the map that is read at 1.0 g/rev or more, by up to %.1f°.%s%s By its description the ECU uses this map while traction control is active.", n, what, name(cal, id), nHigh, worst, part, how)
			out[len(out)-1].Inherited = u != nil && raised == 0
			look(id)
		}
	}
	// Map set B and other variants left behind.
	for _, pair := range [][2]string{{model.SparkBase, model.SparkBaseB}, {model.SparkLearned, model.SparkLearnedB}, {model.SparkBase, "base_spark_aet"}, {model.FuelBase, "fuel_base_traction"}} {
		a, b, rs := cal.Table(pair[0]), cal.Table(pair[1]), rtAll(pair[0], pair[1])
		if a == nil || b == nil || rs == nil || !sameShape(a.Z, b.Z) {
			continue
		}
		ra, rb := rs[0], rs[1]
		if diffCells(ra.Z, rb.Z, 0) > 0 {
			continue // they were not twins in the reference either
		}
		more := 0
		for r := range a.Z {
			for c := range a.Z[r] {
				// "more" = the variant now asks for more timing (or less
				// fuel) than the main map.
				if pair[0] == model.FuelBase {
					if b.Z[r][c] < a.Z[r][c]-0.05 {
						more++
					}
				} else if b.Z[r][c] > a.Z[r][c]+0.05 {
					more++
				}
			}
		}
		if more > 0 {
			what := "more timing"
			if pair[0] == model.FuelBase {
				what = "less fuel"
			}
			add(Warn, pair[1], "Variant map left behind", "%s was identical to %s in the reference but now asks for %s in %d cell(s). Whichever of the two was changed, they no longer match; if the ECU ever uses that variant, the engine gets its values and not those of the main map.", name(cal, pair[1]), name(cal, pair[0]), what, more)
			alsoFrom(pair[0])
		}
	}
	// Power mode fuel targets.
	for _, id := range []string{model.PEInitial, model.PEFinal, model.PESafe} {
		a, r := cal.Table(id), rt(id)
		if a == nil || r == nil {
			continue
		}
		u := was(id, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		see(id)
		n, leaned := 0, 0
		worst, wr, wc := 0.0, 0, 0
		// The serious level looks only at cells the draft itself made
		// leaner (every cell when the tune it came from is not known).
		worstMine, leanedBy := 0.0, 0.0
		for i := range a.Z {
			for j := range a.Z[i] {
				d := a.Z[i][j] - r.Z[i][j]
				if d <= 0.004 {
					continue
				}
				n++
				if d > worst {
					worst, wr, wc = d, i, j
				}
				mine := true
				if u != nil {
					// Any step leaner than the current tune counts, however
					// small: a cell leaned one step of the stored value per
					// draft would otherwise never be the draft's doing.
					by := a.Z[i][j] - u.Z[i][j]
					mine = by > 1e-9
					if mine {
						leaned++
						leanedBy = math.Max(leanedBy, by)
					}
				}
				if mine {
					worstMine = math.Max(worstMine, d)
				}
			}
		}
		if n > 0 {
			sev := Warn
			if worstMine >= 0.04-1e-9 {
				sev = Danger
			}
			where := ""
			if a.X != nil && a.Y != nil {
				where = fmt.Sprintf(" at %.0f rpm, %.2f g/rev", a.Y[wr], a.X[wc])
			}
			part := ""
			if u != nil && leaned == 0 {
				part = " The current tune already has all of it; the draft makes none of these cells leaner."
			} else if u != nil {
				part = fmt.Sprintf(" The draft itself leans %d of them, by up to %.3f lambda against the current tune.", leaned, leanedBy)
			}
			add(sev, id, "Leaner power-mode target than the reference", "%d %s of %s are leaner than the reference, by up to %.3f lambda%s.%s%s A leaner mixture under boost runs hotter and knocks sooner.", n, what, name(cal, id), worst, where, part, how)
			out[len(out)-1].Inherited = u != nil && leaned == 0
			look(id)
		}
	}
	// Power mode entered later.
	for _, id := range []string{model.PEEnableLoad, model.PEEnableTPS} {
		a, r := cal.Table(id), rt(id)
		if a == nil || r == nil {
			continue
		}
		see(id)
		n := 0
		for j := range a.Z[0] {
			if a.Z[0][j] > r.Z[0][j]+1e-9 {
				n++
			}
		}
		if n > 0 {
			add(Warn, id, "Power mode starts later than the reference", "%s is higher than the reference at %d engine speed(s), so the engine stays at a stoichiometric mixture up to a higher load or throttle before enrichment starts.", name(cal, id), n)
			look(id)
		}
	}
	// Fuel compensation reduced. The whole map is judged: under load, where
	// less fuel is a leaner mixture in power mode, and at light load, where
	// the fuel trims have to make up for it.
	fuelSet := func(id, set string) {
		a, r := cal.Table(id), rt(id)
		if a == nil || r == nil {
			return
		}
		u := was(id, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		see(id)
		type tally struct {
			n, mine          int
			worst, mineWorst float64
		}
		var hi, lo tally
		for i := range a.Z {
			for j := range a.Z[i] {
				d := r.Z[i][j] - a.Z[i][j]
				if d <= 0.5 {
					continue
				}
				k := &lo
				if reachesHighLoad(a.X, j) {
					k = &hi
				}
				k.n++
				k.worst = math.Max(k.worst, d)
				if u == nil || a.Z[i][j] < u.Z[i][j]-1e-9 {
					k.mine++
					k.mineWorst = math.Max(k.mineWorst, d)
				}
			}
		}
		part := func(k tally) string {
			switch {
			case u == nil:
				return ""
			case k.mine == 0:
				return " The current tune already has all of it; the draft lowers none of these cells."
			}
			return fmt.Sprintf(" The draft itself lowers %d of them.", k.mine)
		}
		if hi.n > 0 {
			sev := Warn
			if hi.mineWorst >= 5-1e-9 {
				sev = Danger
			}
			add(sev, id, "Less fuel under load than the reference"+set, "%d %s of %s in the part of the map that is read at 1.0 g/rev or more are lower than the reference, by up to %.1f %%.%s%s In power mode nothing corrects the mixture, so less fuel here is a leaner mixture under boost.", hi.n, what, name(cal, id), hi.worst, part(hi), how)
			out[len(out)-1].Inherited = u != nil && hi.mine == 0
			look(id)
		}
		if lo.n > 0 {
			sev := Info
			if lo.worst >= 10-1e-9 {
				sev = Warn
			}
			add(sev, id, "Less fuel at light load than the reference"+set, "%d %s of %s below 1.0 g/rev are lower than the reference, by up to %.1f %%.%s%s In closed loop the fuel trims make up for a small difference; a large one takes them towards their limits.", lo.n, what, name(cal, id), lo.worst, part(lo), how)
			out[len(out)-1].Inherited = u != nil && lo.mine == 0
			look(id)
		}
	}
	fuelFrom := len(out)
	fuelSet(model.FuelBase, "")
	if id := "fuel_base_traction"; twins(model.FuelBase, id) {
		see(id)
		if looked[model.FuelBase] {
			look(id)
		}
		copiesToo(fuelFrom, [2]string{model.FuelBase, id})
	} else {
		fuelSet(id, ", traction-control map")
	}
	// MAF curve moved a long way. What is compared is the airflow the ECU
	// ends up with at each point of the curve: the stored value minus the
	// bias, never below zero and never above the MAF limit. A limit lowered
	// into the curve shows here as the reduction it is.
	//
	// The curve means nothing without its bias and its limit, so the three
	// are taken from the same side: a reference that lacks the bias map is
	// not read as a reference with no bias, and one that lacks the limit
	// not as a reference without a limit.
	mafIDs := []string{model.MAFScale}
	for _, id := range []string{model.MAFBias, model.MAFLimit} {
		if cal.Table(id) != nil {
			mafIDs = append(mafIDs, id)
		}
	}
	if a, rs := cal.Table(model.MAFScale), rtAll(mafIDs...); a != nil && rs != nil {
		r := rs[0]
		see(model.MAFScale, model.MAFBias, model.MAFLimit)
		rc := side(model.MAFScale)
		// A limit of 0: whether the ECU takes it as a limit of 0 g/s or as
		// "no limit" is not known here. Taken as it stands, a tune that holds
		// it works with no air at all, and two tunes that both hold it cannot
		// be told apart by their curves. So where a tune compared here holds
		// a limit of 0, the comparison is made both ways, with every tune read
		// the same way, and the reading in which they differ more is the one
		// reported. Taken as it stands is kept where both differ as much.
		type mafCmp struct {
			lo, hi, lowBy, mineWorst      float64
			lowN, mineN, capFrom, touched int
		}
		u := was(model.MAFScale, a)
		measure := func(open bool) (m mafCmp) {
			eff := func(c *model.Cal, stored float64) float64 {
				v := math.Max(0, stored-c.MAFBiasValue())
				if lim, ok := c.Scalar(model.MAFLimit); ok && v > lim && !(open && lim <= 0) {
					v = lim
				}
				return v
			}
			m.capFrom = -1
			for j := range a.Z[0] {
				fa, fr := eff(cal, a.Z[0][j]), eff(rc, r.Z[0][j])
				if u != nil && math.Abs(fa-eff(cur, u.Z[0][j])) > 1e-9 {
					m.touched++
				}
				if m.capFrom < 0 && math.Max(0, a.Z[0][j]-cal.MAFBiasValue()) > fa {
					m.capFrom = j
				}
				// Below 3 g/s a percentage says little (one step of the
				// stored value is a large share of it), so the bottom of
				// the curve is compared in g/s instead.
				if fr < 3 {
					if d := fa - fr; math.Abs(d) >= 0.3 {
						m.lowN++
						if math.Abs(d) > math.Abs(m.lowBy) {
							m.lowBy = d
						}
					}
					continue
				}
				// A point that now reads no air at all is the largest
				// reduction there is, not a point to leave out.
				pc := (fa/fr - 1) * 100
				m.lo, m.hi = math.Min(m.lo, pc), math.Max(m.hi, pc)
				// The serious level: points where the reference reads 30
				// g/s or more, the draft itself lowered the reading, and
				// the reading is 15 % or more below the reference.
				if fr >= 30 && pc < 0 && (u == nil || fa < eff(cur, u.Z[0][j])-1e-9) {
					m.mineN++
					m.mineWorst = math.Min(m.mineWorst, pc)
				}
			}
			return m
		}
		rank := func(m mafCmp) int {
			switch {
			case m.mineWorst <= -15+1e-9:
				return 3
			case m.lo <= -15+1e-9 || m.hi >= 15-1e-9:
				return 2
			case m.lo <= -1 || m.hi >= 1 || m.lowN > 0:
				return 1
			}
			return 0
		}
		zero := func(c *model.Cal) bool {
			lim, ok := c.Scalar(model.MAFLimit)
			return ok && lim <= 0
		}
		var holders []string
		if zero(cal) {
			holders = append(holders, "this tune")
		}
		if rc != cal && zero(rc) {
			holders = append(holders, "the reference")
		}
		if u != nil && cur != rc && cur != cal && zero(cur) {
			holders = append(holders, "the current tune")
		}
		m, open := measure(false), false
		if len(holders) > 0 {
			if o := measure(true); rank(o) > rank(m) || rank(o) == rank(m) && o.lo < m.lo-1e-9 {
				m, open = o, true
			}
		}
		zeroNote := ""
		switch {
		case len(holders) == 0:
		case open:
			zeroNote = fmt.Sprintf(" A MAF limit of 0 is held in %s. Taken as a limit of 0 g/s, it leaves a tune that holds it with no air at all at any point of the curve; this comparison reads 0 as \"no limit\" instead, in which the tunes differ more, and this program does not know which the ECU does.", andList(holders))
		default:
			zeroNote = fmt.Sprintf(" A MAF limit of 0 is held in %s. This comparison takes it as a limit of 0 g/s; with 0 read as \"no limit\" the tunes differ no more than this, and this program does not know which the ECU does.", andList(holders))
		}
		if m.lowN > 0 {
			where := " That part of the curve is used at idle and on the overrun."
			if !open && rc != cal && zero(rc) {
				where = " Here that is the whole curve: with its limit of 0 taken as it stands, the reference reads no air at any point."
			}
			add(Info, model.MAFScale, "MAF calibration changed at the bottom of the curve", "%d point(s) where the reference reads less than 3 g/s differ from it, by up to %+.2f g/s.%s%s", m.lowN, m.lowBy, where, zeroNote)
			alsoFrom(model.MAFBias, model.MAFLimit)
			differing(mafIDs...)
			look(model.MAFScale, model.MAFBias, model.MAFLimit)
		}
		capped := ""
		if la, okA := cal.Scalar(model.MAFLimit); okA && m.capFrom >= 0 {
			lr, okR := rc.Scalar(model.MAFLimit)
			switch {
			case open && okR && lr <= 0:
				capped = fmt.Sprintf(" The MAF limit of %.0f g/s caps the reading from %.2f V up: above that voltage the ECU works with %.0f g/s however much air the engine takes in. The reference, with its limit of 0 read as \"no limit\", does not cap it.", la, a.X[m.capFrom], la)
			case !okR || la < lr-0.5:
				capped = fmt.Sprintf(" The MAF limit of %.0f g/s is lower than in the reference and caps the reading from %.2f V up: above that voltage the ECU works with %.0f g/s however much air the engine takes in.", la, a.X[m.capFrom], la)
			}
		}
		lo, hi := m.lo, m.hi
		if lo <= -15+1e-9 || hi >= 15-1e-9 {
			why := "A stock sensor in a stock intake should not need that much; look for an intake leak, a dirty sensor or a fuel delivery problem before trusting it."
			if noRef {
				why = "A change that large moves fuelling and the load the ECU works with across the whole range. Make sure the logs behind it are sound, and look for an intake leak, a dirty sensor or a fuel delivery problem before trusting it."
			}
			sev, part := Warn, ""
			if m.mineWorst <= -15+1e-9 {
				sev = Danger
			}
			switch {
			case u == nil:
			case m.mineN == 0 && lo <= -15+1e-9:
				part = " The draft does not lower the reading anywhere from 30 g/s up; what is lower there, the current tune already holds."
			case m.mineN > 0:
				part = fmt.Sprintf(" The draft itself lowers the reading at %d point(s) where the reference reads 30 g/s or more; the lowest of them is %.0f %% below the reference. Less air read is less fuel injected and a lower load, so more ignition advance, for the same real airflow.", m.mineN, -m.mineWorst)
			}
			add(sev, model.MAFScale, "MAF calibration far from the reference", "Airflow differs from the reference by %+.0f %% to %+.0f %%.%s%s%s %s", lo, hi, capped, zeroNote, part, why)
			alsoFrom(model.MAFBias, model.MAFLimit)
			differing(mafIDs...)
			look(model.MAFScale, model.MAFBias, model.MAFLimit)
			out[len(out)-1].Inherited = u != nil && m.touched == 0
		} else if lo <= -1 || hi >= 1 {
			add(Info, model.MAFScale, "MAF calibration changed", "Airflow differs from the reference by %+.1f %% to %+.1f %%.%s%s", lo, hi, capped, zeroNote)
			alsoFrom(model.MAFBias, model.MAFLimit)
			differing(mafIDs...)
			look(model.MAFScale, model.MAFBias, model.MAFLimit)
		}
		if lo <= -5 {
			add(Info, model.MAFScale, "Lower airflow reading shifts load", "Where the MAF curve reads less air than the reference, fuel is reduced and the ECU also looks up spark at a lower load, which usually means more advance. Check the projection before accepting.")
			alsoFrom(model.MAFBias, model.MAFLimit)
			differing(mafIDs...)
			look(model.MAFScale, model.MAFBias, model.MAFLimit)
		}
	}
	// Boost. The targets and the limit are compared as the ECU uses them:
	// doubled where the boost scale switch of that tune is on.
	doubled := func(c *model.Cal, t *model.Table) *model.Table {
		if t == nil || c == nil || !c.Flag(model.BoostDoubler) {
			return t
		}
		nt := &model.Table{ID: t.ID, X: t.X, Y: t.Y, Z: make([][]float64, len(t.Z))}
		for i, row := range t.Z {
			nt.Z[i] = make([]float64, len(row))
			for j, v := range row {
				nt.Z[i][j] = 2 * v
			}
		}
		return nt
	}
	scaleNote := func(id string) string {
		if cal.Flag(model.BoostDoubler) && !side(id).Flag(model.BoostDoubler) {
			return " The boost scale switch is on in this tune and off in the reference, so every value of this map counts double here."
		}
		return ""
	}
	if a, r := cal.Table(model.BoostTarget), rt(model.BoostTarget); a != nil && r != nil {
		u := was(model.BoostTarget, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = doubled(cal, al[0]), doubled(side(model.BoostTarget), al[1]), doubled(cur, al[2])
		what, how := counted(moved)
		see(model.BoostTarget)
		n, worst := 0, 0.0
		// As above: only cells the draft itself raised can make this serious.
		lifted, worstMine, liftedBy := 0, 0.0, 0.0
		for i := range a.Z {
			for j := range a.Z[i] {
				d := a.Z[i][j] - r.Z[i][j]
				if d <= 0.6 {
					continue
				}
				n++
				worst = math.Max(worst, d)
				mine := true
				if u != nil {
					by := a.Z[i][j] - u.Z[i][j]
					mine = by > 1e-9
					if mine {
						lifted++
						liftedBy = math.Max(liftedBy, by)
					}
				}
				if mine {
					worstMine = math.Max(worstMine, d)
				}
			}
		}
		if n > 0 {
			sev := Warn
			if worstMine >= 20-1e-6 {
				sev = Danger
			}
			part := ""
			if u != nil && lifted == 0 {
				part = " The current tune already asks for all of it; the draft raises none of these cells."
			} else if u != nil {
				part = fmt.Sprintf(" The draft itself raises %d of them, by up to %.0f kPa over the current tune.", lifted, liftedBy)
			}
			add(sev, model.BoostTarget, "Higher boost target than the reference", "%d %s of the boost target are higher than the reference, by up to %.0f kPa.%s%s%s More boost needs matching fuel and less timing.", n, what, worst, scaleNote(model.BoostTarget), part, how)
			alsoFrom(model.BoostDoubler)
			out[len(out)-1].Inherited = u != nil && lifted == 0
			look(model.BoostTarget)
		}
	}
	if a, r := cal.Table(model.BoostLimit), rt(model.BoostLimit); a != nil && r != nil {
		see(model.BoostLimit)
		a, r = doubled(cal, a), doubled(side(model.BoostLimit), r)
		worst, least := 0.0, 0.0
		for j := range a.Z[0] {
			worst = math.Max(worst, a.Z[0][j]-r.Z[0][j])
			least = math.Min(least, a.Z[0][j]-r.Z[0][j])
		}
		if least < -0.6 {
			add(Info, model.BoostLimit, "Boost limit lowered", "The fuel-cut boost limit is up to %.0f kPa lower than the reference.%s Fuel is cut at less boost than in the reference. The check of the boost target against the boost limit says whether the target still fits under it.", -least, scaleNote(model.BoostLimit))
			alsoFrom(model.BoostDoubler)
			look(model.BoostLimit)
		}
		if worst > 0.6 {
			add(Warn, model.BoostLimit, "Boost limit raised", "The fuel-cut boost limit is up to %.0f kPa higher than the reference.%s It is the last line of defence against an overboost.", worst, scaleNote(model.BoostLimit))
			alsoFrom(model.BoostDoubler)
			look(model.BoostLimit)
		}
	}
	if a, r := cal.Table(model.WGMax), rt(model.WGMax); a != nil && r != nil {
		al, moved := onCommonAxes(a, r)
		a, r = al[0], al[1]
		what, how := counted(moved)
		see(model.WGMax)
		if n := diffCellsUp(a.Z, r.Z, 0.5); n > 0 {
			add(Info, model.WGMax, "Maximum wastegate duty raised", "%d %s of the maximum wastegate duty are higher than the reference.%s The table caps how hard the ECU may drive boost up.", n, what, how)
			look(model.WGMax)
		}
	}
	if a, r := cal.Table(model.WGBase), rt(model.WGBase); a != nil && r != nil {
		u := was(model.WGBase, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		see(model.WGBase)
		n, mine, worst := 0, 0, 0.0
		for i := range a.Z {
			for j := range a.Z[i] {
				d := a.Z[i][j] - r.Z[i][j]
				if d <= 0.5 {
					continue
				}
				n++
				worst = math.Max(worst, d)
				if u != nil && a.Z[i][j]-u.Z[i][j] > 1e-9 {
					mine++
				}
			}
		}
		if n > 0 {
			part := ""
			if u != nil && mine == 0 {
				part = " The current tune already has all of it; the draft raises none of them."
			} else if u != nil {
				part = fmt.Sprintf(" The draft itself raises %d of them.", mine)
			}
			add(Info, model.WGBase, "Base wastegate duty raised", "%d %s of the base wastegate duty are higher than the reference, by up to %.1f %% duty.%s%s More duty holds the wastegate shut harder, so boost builds faster and can overshoot before the ECU's own correction takes it back. Look at the boost trace of the next log.", n, what, worst, part, how)
			out[len(out)-1].Inherited = u != nil && mine == 0
			look(model.WGBase)
		}
	}
	// Limiters and knock control.
	if a, okA := cal.RevCut(); okA && rt(model.RevLimit) != nil {
		if r, okR := side(model.RevLimit).RevCut(); okR && a > r+1 {
			add(Warn, model.RevLimit, "Rev limit raised", "Fuel cut starts at %.0f rpm; the reference cuts at %.0f rpm.", a, r)
			// Only the start of the fuel cut is judged here. When that is
			// not raised, any other difference in the map is named below.
			look(model.RevLimit)
		}
	}
	scalarCmp := func(id, title, detail string, worse func(a, r float64) bool, sev string) {
		a, okA := cal.Scalar(id)
		r, okR := 0.0, false
		if rt(id) != nil {
			r, okR = side(id).Scalar(id)
		}
		if okA && okR {
			see(id)
		}
		if okA && okR && worse(a, r) {
			add(sev, id, title, detail, a, r)
			look(id)
		}
	}
	scalarCmp(model.KnockAttack, "Smaller knock retard step", "The knock retard step is %.1f° per event; the reference uses %.1f°.", func(a, r float64) bool { return a > r+0.05 }, Warn)
	scalarCmp(model.KnockMax, "Smaller knock retard limit", "The knock retard limit is %.1f°; the reference allows %.1f°.", func(a, r float64) bool { return a > r+0.05 }, Warn)
	scalarCmp(model.IAMInit, "Higher starting IAM", "After a reset the ignition advance multiplier starts at %.2f; the reference starts at %.2f. A higher start applies more of the learned advance before the ECU has listened for knock.", func(a, r float64) bool { return a > r+0.005 }, Warn)
	scalarCmp("knock_retard_decay", "Faster knock retard recovery", "Knock retard is given back %.1f° at a time; the reference gives back %.1f°.", func(a, r float64) bool { return a > r+0.05 }, Info)
	scalarCmp(model.MAFLimit, "MAF limit changed", "The airflow limit is %.0f g/s; the reference has %.0f g/s. What that does to the airflow the ECU works with is part of the comparison of the MAF calibration above.", func(a, r float64) bool { return math.Abs(a-r) > 0.5 }, Info)
	for _, id := range []string{"knock_sensitivity", "knock_sensitivity_low_load", "knock_sensitivity_low_load_factor", "knock_average_tolerance", "knock_rpm_min", "knock_sampling_start", "knock_sampling_duration"} {
		a, r := cal.Table(id), rt(id)
		if a != nil && r != nil {
			look(id)
		}
		if a != nil && r != nil && diffCells(a.Z, r.Z, 1e-9) > 0 {
			add(Warn, id, "Knock detection changed", "%s differs from the reference. These settings decide what the ECU hears as knock; change them only with a way to verify knock independently.", name(cal, id))
		}
	}
	for _, id := range []string{"inj_latency_offset", "inj_latency_slope", "engine_disp", "map_offset", "map_slope", "baro_offset", "baro_slope", "ect_scale", "iat_scale"} {
		a, r := cal.Table(id), rt(id)
		if a != nil && r != nil {
			look(id)
		}
		if a != nil && r != nil && diffCells(a.Z, r.Z, 1e-9) > 0 {
			add(Info, id, "Hardware constant changed", "%s differs from the reference. It describes the hardware fitted to the car and normally only changes when the part does.", name(cal, id))
		}
	}
	// The load limit, both ways. Raised, the maps are read further to the
	// right than before. Lowered, the ECU works with less load than the
	// engine has.
	if a, r := cal.Table(model.LoadMax), rt(model.LoadMax); a != nil && r != nil {
		see(model.LoadMax)
		if n := diffCellsUp(a.Z, r.Z, 0.005); n > 0 {
			add(Info, model.LoadMax, "Load limit raised", "The engine load limit is higher than the reference at %d engine speed(s). Above the old limit the fuel and spark maps are now read at loads they were never read at before; check the cells at the right-hand edge of those maps.", n)
			look(model.LoadMax)
		}
		u := was(model.LoadMax, a)
		rc := side(model.LoadMax)
		n, mineN := 0, 0
		by, pc, minePc := 0.0, 0.0, 0.0
		for j := range a.Z[0] {
			d := r.Z[0][j] - a.Z[0][j]
			if d <= 0.005 {
				continue
			}
			n++
			by = math.Max(by, d)
			share := 0.0
			if r.Z[0][j] > 0 {
				share = d / r.Z[0][j] * 100
			}
			pc = math.Max(pc, share)
			if u == nil || a.Z[0][j] < u.Z[0][j]-1e-9 {
				mineN++
				minePc = math.Max(minePc, share)
			}
		}
		if n > 0 {
			// The maps read at the limit are compared, like every other
			// comparison, with the side that holds the limit where it
			// holds them in this tune's size, and otherwise with the tune
			// the draft was made from. A group of them that neither holds
			// is not compared, and the finding says so.
			capSide := func(ids ...string) *model.Cal {
				for _, c := range []*model.Cal{rc, cur} {
					if c == nil {
						continue
					}
					ok := true
					for _, id := range ids {
						a, t := cal.Table(id), c.Table(id)
						ok = ok && a != nil && t != nil && sameShape(a.Z, t.Z)
					}
					if ok {
						return c
					}
				}
				return nil
			}
			src := map[string]*model.Cal{}
			var instead, unread []string
			for _, g := range capGroups {
				c := capSide(g...)
				for _, id := range g {
					src[id] = c
					switch {
					case c == nil:
						unread = append(unread, name(cal, id))
					case c != rc:
						instead = append(instead, name(cal, id))
					}
				}
			}
			// mine is the part of the effect that is the draft's doing:
			// where the draft lowered the limit, and where it changed the
			// maps that are read at a limit the current tune already has,
			// so that they give more there than before.
			all, mine := capEffect(cal, rc, cur, func(id string) *model.Cal { return src[id] })
			grew := u != nil && mineN == 0 && (mine.adv > 0 || mine.lam > 0 || mine.fuel > 0)
			sev := Warn
			if (mineN > 0 && minePc >= 10-1e-9) || mine.adv >= 3-1e-6 || mine.lam >= 0.04-1e-9 {
				sev = Danger
			}
			part := ""
			switch {
			case u == nil:
			case grew:
				part = " The current tune already has the limit that low and the draft lowers it nowhere, but with the draft's changes the maps give more at the limit than they do in the current tune: what the engine gets there is further from the reference than before."
			case mineN == 0:
				part = " The current tune already has it that low; the draft lowers it nowhere."
			default:
				part = fmt.Sprintf(" The draft itself lowers it at %d engine speed(s).", mineN)
			}
			// Only what was compared is spoken of: a group of maps that
			// could not be read on both sides gives no figure, not 0.
			var kinds, gives []string
			if src[model.SparkBase] != nil || src[model.SparkBaseB] != nil {
				kinds = append(kinds, "spark")
				gives = append(gives, fmt.Sprintf("up to %.1f° more ignition advance", all.adv))
			}
			if src[model.PEInitial] != nil || src[model.PEFinal] != nil || src[model.PESafe] != nil {
				kinds = append(kinds, "power-mode")
				gives = append(gives, fmt.Sprintf("a power-mode target up to %.3f lambda leaner", all.lam))
			}
			if src[model.FuelBase] != nil {
				kinds = append(kinds, "fuel")
				gives = append(gives, fmt.Sprintf("up to %.1f %% less fuel compensation", all.fuel))
			}
			effect := ""
			switch {
			case len(kinds) == 0:
			case all.adv > 0.05 || all.lam > 0.004 || all.fuel > 0.5:
				effect = fmt.Sprintf(" Read at the limit instead of at the load the engine has, the maps of this tune give %s than the reference gives between the two limits.", andList(gives))
			default:
				effect = fmt.Sprintf(" Between the two limits the %s maps of this tune hold nothing that differs from what the reference gives there; other maps read by load were not compared.", andList(kinds))
			}
			if len(instead) > 0 {
				effect += fmt.Sprintf(" The reference does not hold some of the maps read at the limit in a size that can be compared; those were compared with the current tune instead: %s.", strings.Join(instead, "; "))
			}
			if len(unread) > 0 {
				effect += fmt.Sprintf(" Not compared, because they cannot be read on both sides in the same size: %s. What the engine gets from them at the limit was not worked out.", strings.Join(unread, "; "))
			}
			add(sev, model.LoadMax, "Load limit lowered", "The engine load limit is lower than the reference at %d engine speed(s), by up to %.2f g/rev (%.0f %%).%s By its description the calculated load is capped at this value: once the engine takes in more air than that, the ECU still works with the limit. The maps are then read at the limit, and whatever the ECU meters from load, fuel included, stops rising there.%s Whether the engine reaches these loads is something the logs show, not the tune.", n, by, pc, part, effect)
			alsoFrom(model.SparkBase, model.SparkLearned, model.SparkBaseB, model.SparkLearnedB, model.PEInitial, model.PEFinal, model.PESafe, model.FuelBase)
			out[len(out)-1].Inherited = u != nil && mineN == 0 && !grew
			look(model.LoadMax)
		}
	}

	// Everything else. A map that differs from the reference and that no
	// finding above speaks about is named here. The checks have no opinion
	// on it, and saying so is better than a silence that reads as "nothing
	// found". There are two kinds: maps that no check looks at, and maps
	// whose own check looked and found nothing to warn about (less advance
	// where it looks for more, a limit lowered where it looks for a raise).
	// They are listed apart, because the first kind is unjudged altogether.
	//
	// A map that the reference lacks or holds in another size is compared
	// with the tune the draft was made from, as in the checks. Those maps
	// get lists of their own, so that each list says which side it was
	// compared with.
	type others struct {
		names, mineNames     []string
		weighty, mineWeighty bool
	}
	// A finding that is carried over speaks only about what the current
	// tune already holds. Where the draft changed a map all the same and no
	// finding that counts for the draft names it, the map is listed with
	// the cells the draft changed: a change the other way beside a
	// difference the current tune carries is named like any other.
	countsFor := map[string]bool{}
	for _, f := range out {
		if f.Inherited {
			continue
		}
		if f.MapID != "" {
			countsFor[f.MapID] = true
		}
		for _, id := range f.named {
			countsFor[id] = true
		}
	}
	changedByDraft := func(m *tune.Map) (n int, most float64, odd bool) {
		if cur == nil || cur.Tune == nil {
			return 0, 0, false
		}
		cm := cur.Tune.Map(m.ID)
		if cm == nil || cm.Rows() != m.Rows() || cm.Cols() != m.Cols() {
			return 0, 0, false
		}
		return valueDiff(m.Values(), cm.Values())
	}
	var withRef, withCur, quietRef, quietCur others
	for _, m := range cal.Tune.Maps {
		carried := false
		if looked[m.ID] {
			if k, _, _ := changedByDraft(m); k == 0 || countsFor[m.ID] {
				continue
			}
			carried = true
		}
		rm := ref.Tune.Map(m.ID)
		g := &withRef
		if seen[m.ID] || carried {
			g = &quietRef
		}
		if rm == nil || rm.Rows() != m.Rows() || rm.Cols() != m.Cols() {
			if noRef || cur == nil || cur.Tune == nil {
				continue // named above: the reference cannot be compared here
			}
			rm = cur.Tune.Map(m.ID)
			if rm == nil || rm.Rows() != m.Rows() || rm.Cols() != m.Cols() {
				continue
			}
			g = &withCur
			if seen[m.ID] || carried {
				g = &quietCur
			}
		}
		n, most, odd := valueDiff(m.Values(), rm.Values())
		if n == 0 {
			continue
		}
		if carried {
			// What the map differs by beyond the draft's own cells is the
			// subject of a finding that is carried over.
			n, most, odd = changedByDraft(m)
		}
		dm := cal.Defs.Describe(m)
		size := fmt.Sprintf("%+.*f", dm.Dec, most)
		if !dm.Known {
			// No description, so no number of decimals to go by.
			size = fmt.Sprintf("%+g", most)
		}
		entry := fmt.Sprintf("%s (%d cell(s), by up to %s)", dm.Name, n, strings.TrimSpace(size+" "+dm.Units))
		if carried {
			entry = fmt.Sprintf("%s (%d cell(s) changed by the draft, by up to %s against the current tune; what else differs in it the current tune already holds)", dm.Name, n, strings.TrimSpace(size+" "+dm.Units))
		}
		switch {
		case odd:
			entry = fmt.Sprintf("%s (%d cell(s), a number on one side and none on the other)", dm.Name, n)
		case dm.Flag && m.Rows() == 1 && m.Cols() == 1 && m.Value(0, 0) != 0:
			entry = fmt.Sprintf("%s (now on)", dm.Name)
		case dm.Flag && m.Rows() == 1 && m.Cols() == 1:
			entry = fmt.Sprintf("%s (now off)", dm.Name)
		}
		heavy := weightyMap(dm)
		g.names = append(g.names, entry)
		g.weighty = g.weighty || heavy
		if cur != nil && cur.Tune != nil {
			cm := cur.Tune.Map(m.ID)
			if cm != nil && cm.Rows() == m.Rows() && cm.Cols() == m.Cols() {
				if k, _, _ := valueDiff(m.Values(), cm.Values()); k == 0 {
					continue // the current tune holds the same values
				}
			}
			g.mineNames = append(g.mineNames, dm.Name)
			g.mineWeighty = g.mineWeighty || heavy
		}
	}
	// The texts name their side themselves, so neither is rewritten.
	standIn = false
	if g := withRef; len(g.names) > 0 {
		known := cur != nil && cur.Tune != nil
		sev := Info
		if (known && g.mineWeighty) || (!known && g.weighty) || (known && len(g.mineNames) == 0 && g.weighty) {
			sev = Warn
		}
		part := ""
		if known && len(g.mineNames) == 0 {
			part = " The current tune already holds all of these differences; the draft changes none of these maps."
		} else if known {
			part = fmt.Sprintf(" The draft itself changes %d of them: %s.", len(g.mineNames), nameList(g.mineNames, 12))
		}
		side := "the reference"
		if noRef {
			side = "the current tune"
		}
		add(sev, "", "Other maps differ from "+side, "%d map(s) differ from %s without a check of their own: %s.%s Nothing here says whether these changes are sound. Open each one in the map view with %s shown and make sure the change is one you intend.", len(g.names), side, nameList(g.names, 12), part, side)
		out[len(out)-1].Inherited = known && len(g.mineNames) == 0
	}
	// Maps whose own check found nothing to warn about. Always a note: the
	// check of each of them looks for the change that is known to be risky
	// in it, and did not find it.
	const quietWhy = " Each of these maps has a check of its own that looks for the kind of change known to be risky in it (more ignition advance, a leaner target, less fuel, more boost or wastegate duty, a raised limit, a weaker answer to knock), or that judges a switch by its position. It found nothing of that kind here, or less than it counts. That is not a statement that these changes are sound: the checks have no opinion on them."
	if g := quietRef; len(g.names) > 0 {
		known := cur != nil && cur.Tune != nil
		part := ""
		if known && len(g.mineNames) == 0 {
			part = " The current tune already holds all of these differences; the draft changes none of these maps."
		} else if known {
			part = fmt.Sprintf(" The draft itself changes %d of them: %s.", len(g.mineNames), nameList(g.mineNames, 12))
		}
		side := "the reference"
		if noRef {
			side = "the current tune"
		}
		add(Info, "", "Changes the checks do not warn about", "%d map(s) differ from %s in a way their own checks do not warn about: %s.%s%s Open each one in the map view with %s shown and make sure the change is one you intend.", len(g.names), side, nameList(g.names, 12), part, quietWhy, side)
		out[len(out)-1].Inherited = known && len(g.mineNames) == 0
	}
	if g := quietCur; len(g.names) > 0 {
		add(Info, "", "Changes the checks do not warn about, against the current tune", "%d map(s) that the reference lacks or holds in another size differ from the current tune, which took the place of the reference for them, in a way their own checks do not warn about: %s.%s Open each one in the map view and make sure the change is one you intend.", len(g.names), nameList(g.names, 12), quietWhy)
	}
	if g := withCur; len(g.names) > 0 {
		// Every one of these is a change of the draft: they differ from
		// the tune it was made from.
		sev := Info
		if g.weighty {
			sev = Warn
		}
		add(sev, "", "Other maps differ from the current tune", "%d map(s) that the reference lacks or holds in another size differ from the current tune, which took the place of the reference for them, without a check of their own: %s. Nothing here says whether these changes are sound. Open each one in the map view and make sure the change is one you intend.", len(g.names), nameList(g.names, 12))
	}
	return out
}

// valueDiff counts the cells in which two maps of the same size hold another
// value and returns the difference of largest size (a − b). odd reports a
// cell that holds a number on one side and "inf" or nothing usable on the
// other, for which a difference means nothing.
func valueDiff(a, b [][]float64) (n int, most float64, odd bool) {
	for i := range a {
		for j := range a[i] {
			x, y := a[i][j], b[i][j]
			if x == y || (math.IsNaN(x) && math.IsNaN(y)) {
				continue
			}
			d := x - y
			if math.IsNaN(d) || math.IsInf(d, 0) {
				n, odd = n+1, true
				continue
			}
			if math.Abs(d) <= 1e-9 {
				continue
			}
			n++
			if math.Abs(d) > math.Abs(most) {
				most = d
			}
		}
	}
	return n, most, odd
}

// weightyMap reports whether a change to a map that no check has judged is
// worth a warning rather than a note: the maps that decide air, fuel, spark,
// boost, the limiters and the sensor readings, the radiator fan
// temperatures, and every map this program has no description of.
func weightyMap(dm *defs.Map) bool {
	if !dm.Known || dm.ID == "fan_temp" {
		return true
	}
	switch dm.Cat {
	case "airflow", "fuel", "power", "spark", "knock", "boost", "limits", "sensors", "sd":
		return true
	}
	return false
}

// nameList writes names as a list, naming at most max of them.
func nameList(names []string, max int) string {
	if len(names) <= max {
		return strings.Join(names, "; ")
	}
	return fmt.Sprintf("%s; and %d more", strings.Join(names[:max], "; "), len(names)-max)
}

// sameAxes reports whether two tables have the same size and are read at the
// same breakpoints, which is what makes their cells comparable one to one.
func sameAxes(a, b *model.Table) bool {
	return a != nil && b != nil && sameShape(a.Z, b.Z) && sameBreaks(a.X, b.X) && sameBreaks(a.Y, b.Y)
}

// sameBreaks reports whether two axes hold the same breakpoints.
func sameBreaks(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-9 {
			return false
		}
	}
	return true
}

// allPoints merges the breakpoints of several axes into one rising list.
func allPoints(axes [][]float64) []float64 {
	var out []float64
	for _, a := range axes {
		out = append(out, a...)
	}
	sort.Float64s(out)
	k := 0
	for _, v := range out {
		if k == 0 || v-out[k-1] > 1e-9 {
			out[k] = v
			k++
		}
	}
	return out[:k]
}

// onCommonAxes prepares the same map of several tunes for a comparison.
//
// Maps with their axes in the file (the spark, fuel, boost target and
// wastegate maps) can have other breakpoints in one tune than in another.
// Cell 5,7 of one is then not the same engine speed and load as cell 5,7 of
// the other, and a cell-by-cell comparison says nothing about what the
// engine gets.
//
// When all the tables are read at the same breakpoints they come back as
// they are, with false. Otherwise each one is read, the way the model reads
// a table (straight lines between breakpoints, the end values beyond the
// ends), at every breakpoint of any of them, and the results come back as
// tables on that shared grid, with true. Between two neighbouring points of
// the shared grid every one of the tables is a straight line, so the largest
// difference between two of them lies on a grid point: comparing the grid
// points misses nothing in between.
//
// Entries that are nil stay nil.
func onCommonAxes(ts ...*model.Table) ([]*model.Table, bool) {
	var first *model.Table
	same := true
	for _, t := range ts {
		switch {
		case t == nil:
		case first == nil:
			first = t
		case (t.X == nil) != (first.X == nil) || (t.Y == nil) != (first.Y == nil):
			return ts, false // not the same kind of table
		case !sameBreaks(t.X, first.X) || !sameBreaks(t.Y, first.Y):
			same = false
		}
	}
	if first == nil || same || first.X == nil {
		return ts, false
	}
	var xa, ya [][]float64
	for _, t := range ts {
		if t != nil {
			xa, ya = append(xa, t.X), append(ya, t.Y)
		}
	}
	xs := allPoints(xa)
	var ys []float64
	if first.Y != nil {
		ys = allPoints(ya)
	}
	out := make([]*model.Table, len(ts))
	for i, t := range ts {
		if t == nil {
			continue
		}
		nt := &model.Table{ID: t.ID, X: xs, Y: ys, Z: make([][]float64, max(1, len(ys)))}
		for r := range nt.Z {
			nt.Z[r] = make([]float64, len(xs))
			y := 0.0
			if ys != nil {
				y = ys[r]
			}
			for c, x := range xs {
				nt.Z[r][c] = t.At(y, x)
			}
		}
		out[i] = nt
	}
	return out, true
}

// counted returns the noun for what a comparison counted and, when the
// comparison was made on shared operating points instead of cell by cell,
// the sentence that says so.
func counted(moved bool) (what, how string) {
	if !moved {
		return "cell(s)", ""
	}
	return "operating point(s)", " The axis breakpoints of this map are not the same in the tunes compared, so the comparison was made at matching operating points instead of cell by cell: at every breakpoint of any of the tunes, with each tune's map read with straight lines between its own breakpoints."
}

// idList writes map ids as a short list, naming at most eight.
func idList(ids []string) string {
	const max = 8
	if len(ids) <= max {
		return strings.Join(ids, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(ids[:max], ", "), len(ids)-max)
}

func name(c *model.Cal, id string) string {
	if m := c.Defs.Map(id); m != nil && m.Name != "" {
		return m.Name
	}
	return id
}

func sameShape(a, b [][]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return false
		}
	}
	return true
}

func diffCells(a, b [][]float64, tol float64) int {
	n := 0
	for i := range a {
		for j := range a[i] {
			if math.Abs(a[i][j]-b[i][j]) > tol {
				n++
			}
		}
	}
	return n
}

func diffCellsUp(a, b [][]float64, tol float64) int {
	n := 0
	for i := range a {
		for j := range a[i] {
			if a[i][j]-b[i][j] > tol {
				n++
			}
		}
	}
	return n
}

// reachesHighLoad reports whether column c of a map read by load has a say
// at 1.0 g/rev or more. A column at or above 1.0 g/rev has. So has the last
// column below it when the next breakpoint lies above 1.0 g/rev, because
// between two breakpoints the ECU reads a mix of both columns, and the
// column at the top end of the axis, whose values hold for every load beyond
// it.
func reachesHighLoad(xs []float64, c int) bool {
	if c < 0 || c >= len(xs) {
		return false
	}
	if xs[c] >= 1.0 {
		return true
	}
	top := true // no neighbour at a higher load
	for _, j := range []int{c - 1, c + 1} {
		if j < 0 || j >= len(xs) || xs[j] <= xs[c] {
			continue
		}
		top = false
		if xs[j] > 1.0+1e-9 {
			return true
		}
	}
	return top
}

// capGroups are the maps read at a lowered load limit that capEffect
// compares, in the groups that come from one side together: each set of
// spark maps (base and learned advance are added up), each power-mode
// target on its own, and the fuel map.
var capGroups = [][]string{
	{model.SparkBase, model.SparkLearned},
	{model.SparkBaseB, model.SparkLearnedB},
	{model.PEInitial},
	{model.PEFinal},
	{model.PESafe},
	{model.FuelBase},
}

// andList writes a list as "a, b and c".
func andList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// capShift is what a lowered load limit does to what the maps read by load
// give the engine.
type capShift struct {
	adv  float64 // ° more ignition advance
	lam  float64 // lambda leaner power-mode target
	fuel float64 // % less fuel compensation
}

// capEffect works out what the engine gets where the load limit of cal is
// lower than that of ref. At such an engine speed every load between the two
// limits is read at the limit of cal, where ref reads it at the load itself.
// The result is the largest difference between what the maps of cal give at
// its limit and what the maps of ref give at the loads in between: over all
// engine speeds (all), and the part of it that cal adds to cur (mine; all
// of it when cur is nil). At an engine speed where the limit of cal is
// lower than that of cur, everything is counted as added. Where cur has the
// limit that low already, a difference is counted as added when the maps of
// cal give more of it at the limit than those of cur do.
//
// ref gives the limit that cal is compared with; from gives, for each map of
// capGroups, the tune whose map the maps of cal are compared with (ref, or
// the tune the draft was made from where ref lacks it), or nil when the map
// cannot be compared. The maps are read the way the model reads them.
// Engine speeds are taken at every breakpoint involved and at three points
// between neighbours, loads at every breakpoint between the two limits and
// at the upper limit.
func capEffect(cal, ref, cur *model.Cal, from func(id string) *model.Cal) (all, mine capShift) {
	var rpmAxes, loadAxes [][]float64
	for _, c := range []*model.Cal{cal, ref} {
		if t := c.Table(model.LoadMax); t != nil && t.X != nil {
			rpmAxes = append(rpmAxes, t.X)
		}
	}
	for _, g := range capGroups {
		for _, id := range g {
			for _, c := range []*model.Cal{cal, from(id)} {
				if c == nil {
					continue
				}
				if t := c.Table(id); t != nil && t.X != nil && t.Y != nil {
					rpmAxes, loadAxes = append(rpmAxes, t.Y), append(loadAxes, t.X)
				}
			}
		}
	}
	pts := allPoints(rpmAxes)
	var rpms []float64
	for i, v := range pts {
		rpms = append(rpms, v)
		if i+1 < len(pts) {
			for k := 1; k <= 3; k++ {
				rpms = append(rpms, v+(pts[i+1]-v)*float64(k)/4)
			}
		}
	}
	loads := allPoints(loadAxes)
	at := func(c *model.Cal, id string, rpm, load float64) float64 {
		if c == nil {
			return math.NaN()
		}
		if t := c.Table(id); t != nil {
			return t.At(rpm, load)
		}
		return math.NaN()
	}
	up := func(dst *float64, v float64) {
		if !math.IsNaN(v) && v > *dst {
			*dst = v
		}
	}
	// shift returns what c gives at its limit beyond what ref gives between
	// the two limits at one engine speed, and whether its limit is lower
	// than that of ref there at all. The result is kept apart for the two
	// sets of spark maps, the three power-mode targets and the fuel map.
	type parts [6]float64
	shift := func(c *model.Cal, rpm float64) (p parts, lower bool) {
		la, lr := c.LoadCap(rpm), ref.LoadCap(rpm)
		if math.IsNaN(la) || math.IsNaN(lr) || !(la < lr-0.005) {
			return p, false
		}
		xs := []float64{lr}
		for _, x := range loads {
			if x > la && x < lr {
				xs = append(xs, x)
			}
		}
		for _, x := range xs {
			for i, set := range [][2]string{{model.SparkBase, model.SparkLearned}, {model.SparkBaseB, model.SparkLearnedB}} {
				b := at(c, set[0], rpm, la) - at(from(set[0]), set[0], rpm, x)
				up(&p[i], b)
				up(&p[i], b+at(c, set[1], rpm, la)-at(from(set[1]), set[1], rpm, x))
			}
			for i, id := range []string{model.PEInitial, model.PEFinal, model.PESafe} {
				up(&p[2+i], at(c, id, rpm, la)-at(from(id), id, rpm, x))
			}
			up(&p[5], at(from(model.FuelBase), model.FuelBase, rpm, x)-at(c, model.FuelBase, rpm, la))
		}
		return p, true
	}
	field := func(s *capShift, i int) *float64 {
		switch {
		case i < 2:
			return &s.adv
		case i < 5:
			return &s.lam
		}
		return &s.fuel
	}
	// A difference counts as added by cal when it is larger than in cur by
	// more than a tenth of what the text of the finding shows.
	margin := parts{0.005, 0.005, 0.00005, 0.00005, 0.00005, 0.005}
	for _, rpm := range rpms {
		p, lower := shift(cal, rpm)
		if !lower {
			continue
		}
		// What of it cal adds: everything where it lowered the limit (or
		// where cur is not known), otherwise what a group of its maps
		// gives at the limit beyond what the same maps of cur give there.
		var before parts
		lowered := cur == nil
		if cur != nil {
			if lu := cur.LoadCap(rpm); !math.IsNaN(lu) && cal.LoadCap(rpm) < lu-1e-9 {
				lowered = true
			} else {
				before, _ = shift(cur, rpm)
			}
		}
		for i, v := range p {
			up(field(&all, i), v)
			if lowered || v > before[i]+margin[i] {
				up(field(&mine, i), v)
			}
		}
	}
	return all, mine
}
