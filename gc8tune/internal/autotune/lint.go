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
	add := func(sev, mapID, title, format string, a ...any) {
		out = append(out, Finding{Severity: sev, Title: title, Detail: fmt.Sprintf(format, a...), MapID: mapID})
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
	// looked holds the maps that a check of their own has judged. Whatever
	// else differs from the reference is named at the end, so that a change
	// these checks have no opinion on does not pass in silence.
	looked := map[string]bool{}
	look := func(ids ...string) {
		for _, id := range ids {
			looked[id] = true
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
	// reference holds.
	look("learning_enable", "stft_enable", model.WidebandOn, model.MAFDelete, model.SDBlend, model.BoostDoubler, "launch_enable", "wastegate_enable")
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
		if grid.Monotonic(t.Z[0]) != grid.Ascending {
			at := -1
			for i := 1; i < len(t.Z[0]); i++ {
				if t.Z[0][i] <= t.Z[0][i-1] {
					at = i
					break
				}
			}
			if at >= 0 && t.Z[0][at] < t.Z[0][at-1] {
				add(Danger, model.MAFScale, "MAF curve goes backwards", "Airflow falls between %.2f V and %.2f V. More voltage must never mean less air.", t.X[at-1], t.X[at])
			}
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
	defer func() {
		if !noRef {
			return
		}
		// The sentences below are written for a reference. Here the current
		// tune stands in for it, and they must say so.
		for i := compareFrom; i < len(out); i++ {
			out[i].Title = strings.ReplaceAll(out[i].Title, "the reference", "the current tune")
			out[i].Detail = strings.ReplaceAll(out[i].Detail, "the reference", "the current tune")
		}
	}()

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
			add(Warn, "", "Reference cannot be compared in every map", "%d map(s) are missing from the reference or have another size there: %s. The checks that compare those maps with the reference were skipped.", len(known), idList(known))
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
	// Axis breakpoints first. A map keeps its numbers when its axis is moved,
	// but every one of them then applies at another engine speed, load or
	// throttle opening, so the map changes without one of its cells changing.
	for _, dm := range cal.Defs.Maps {
		if !dm.IsAxis {
			continue
		}
		a, r := cal.Table(dm.ID), ref.Table(dm.ID)
		if a == nil || r == nil || !sameShape(a.Z, r.Z) {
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
	// Ignition: total advance at full IAM, for one set of spark maps.
	sparkSet := func(baseID, learnedID, set string) {
		if !cal.Has(baseID, learnedID) || !ref.Has(baseID, learnedID) {
			return
		}
		cb, cl, rb, rl := cal.Table(baseID), cal.Table(learnedID), ref.Table(baseID), ref.Table(learnedID)
		if sameShape(cb.Z, rb.Z) && sameShape(cl.Z, rl.Z) && sameShape(cb.Z, cl.Z) {
			ub, ul := was(baseID, cb), was(learnedID, cl)
			al, moved := onCommonAxes(cb, cl, rb, rl, ub, ul)
			cb, cl, rb, rl, ub, ul = al[0], al[1], al[2], al[3], al[4], al[5]
			look(baseID, learnedID)
			what, how := counted(moved)
			known := ub != nil && ul != nil
			n, nHigh := 0, 0
			worst, wr, wc := 0.0, 0, 0
			// What decides the serious level: the largest excess over the
			// reference at high load, among the cells the draft itself raised
			// (every cell when the tune the draft came from is not known).
			worstHigh := 0.0
			raised, raisedHigh, raisedBy := 0, 0, 0.0
			baseUp, baseUpMine := 0, 0
			for r := range cb.Z {
				for c := range cb.Z[r] {
					tot := cb.Z[r][c] + cl.Z[r][c]
					d := tot - (rb.Z[r][c] + rl.Z[r][c])
					if cb.Z[r][c] > rb.Z[r][c]+0.05 {
						baseUp++
						if ub != nil && cb.Z[r][c] > ub.Z[r][c]+0.05 {
							baseUpMine++
						}
					}
					if d <= 0.05 {
						continue
					}
					n++
					high := cb.X != nil && cb.X[c] >= 1.0
					if high {
						nHigh++
					}
					if d > worst {
						worst, wr, wc = d, r, c
					}
					mine := true
					if known {
						by := tot - (ub.Z[r][c] + ul.Z[r][c])
						mine = by > 0.05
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
				part := ""
				if known && raised == 0 {
					part = " The current tune already carries all of it; the draft adds no advance to these cells."
				} else if known {
					part = fmt.Sprintf(" The draft itself raises %d of them (%d at 1.0 g/rev or more), by up to %.1f° over the current tune.", raised, raisedHigh, raisedBy)
				}
				add(sev, baseID, "More ignition advance than the reference"+set, "%d %s carry more total advance (base + learned) than the reference, %d of them at 1.0 g/rev or more. The largest increase is %.1f°%s.%s%s Added timing is only as safe as the fuel and the knock logs behind it.", n, what, nHigh, worst, where, part, how)
				alsoFrom(learnedID)
				out[len(out)-1].Inherited = known && raised == 0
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
			}
		}
	}
	sparkSet(model.SparkBase, model.SparkLearned, "")
	// Map set B is judged the same way, unless that would be the same
	// statement a second time: B a copy of A in this tune and in the
	// reference.
	{
		copyOf := func(c *model.Cal) bool {
			a, b, la, lb := c.Table(model.SparkBase), c.Table(model.SparkBaseB), c.Table(model.SparkLearned), c.Table(model.SparkLearnedB)
			return a != nil && b != nil && la != nil && lb != nil && sameAxes(a, b) && sameAxes(la, lb) && diffCells(a.Z, b.Z, 0) == 0 && diffCells(la.Z, lb.Z, 0) == 0
		}
		if !(copyOf(cal) && copyOf(ref)) {
			sparkSet(model.SparkBaseB, model.SparkLearnedB, ", map set B")
		}
	}
	// Map set B and other variants left behind.
	for _, pair := range [][2]string{{model.SparkBase, model.SparkBaseB}, {model.SparkLearned, model.SparkLearnedB}, {model.SparkBase, "base_spark_aet"}, {model.FuelBase, "fuel_base_traction"}} {
		a, b, ra, rb := cal.Table(pair[0]), cal.Table(pair[1]), ref.Table(pair[0]), ref.Table(pair[1])
		if a == nil || b == nil || ra == nil || rb == nil || !sameShape(a.Z, b.Z) || !sameShape(ra.Z, rb.Z) || !sameShape(a.Z, ra.Z) {
			continue
		}
		if diffCells(ra.Z, rb.Z, 0) > 0 {
			continue // they were not twins in the reference either
		}
		look(pair[1])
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
		a, r := cal.Table(id), ref.Table(id)
		if a == nil || r == nil || !sameShape(a.Z, r.Z) {
			continue
		}
		u := was(id, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		look(id)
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
					by := a.Z[i][j] - u.Z[i][j]
					mine = by > 0.004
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
		}
	}
	// Power mode entered later.
	for _, id := range []string{model.PEEnableLoad, model.PEEnableTPS} {
		a, r := cal.Table(id), ref.Table(id)
		if a == nil || r == nil || !sameShape(a.Z, r.Z) {
			continue
		}
		look(id)
		n := 0
		for j := range a.Z[0] {
			if a.Z[0][j] > r.Z[0][j]+1e-9 {
				n++
			}
		}
		if n > 0 {
			add(Warn, id, "Power mode starts later than the reference", "%s is higher than the reference at %d engine speed(s), so the engine stays at a stoichiometric mixture up to a higher load or throttle before enrichment starts.", name(cal, id), n)
		}
	}
	// Fuel compensation reduced under load.
	if a, r := cal.Table(model.FuelBase), ref.Table(model.FuelBase); a != nil && r != nil && sameShape(a.Z, r.Z) {
		al, moved := onCommonAxes(a, r)
		a, r = al[0], al[1]
		what, how := counted(moved)
		look(model.FuelBase)
		n, worst := 0, 0.0
		for i := range a.Z {
			for j := range a.Z[i] {
				if a.X != nil && a.X[j] < 1.0 {
					continue
				}
				if d := r.Z[i][j] - a.Z[i][j]; d > 0.5 {
					n++
					worst = math.Max(worst, d)
				}
			}
		}
		if n > 0 {
			add(Warn, model.FuelBase, "Less fuel under load than the reference", "%d %s of the fuel load compensation at 1.0 g/rev or more are lower than the reference, by up to %.1f %%.%s", n, what, worst, how)
		}
	}
	// MAF curve moved a long way.
	if a, r := cal.Table(model.MAFScale), ref.Table(model.MAFScale); a != nil && r != nil && sameShape(a.Z, r.Z) {
		look(model.MAFScale, model.MAFBias)
		ba, br := cal.MAFBiasValue(), ref.MAFBiasValue()
		lo, hi := 0.0, 0.0
		for j := range a.Z[0] {
			fa, fr := a.Z[0][j]-ba, r.Z[0][j]-br
			if fr < 3 || fa <= 0 {
				continue
			}
			pc := (fa/fr - 1) * 100
			lo, hi = math.Min(lo, pc), math.Max(hi, pc)
		}
		if lo <= -15 || hi >= 15 {
			why := "A stock sensor in a stock intake should not need that much; look for an intake leak, a dirty sensor or a fuel delivery problem before trusting it."
			if noRef {
				why = "A change that large moves fuelling and the load the ECU works with across the whole range. Make sure the logs behind it are sound, and look for an intake leak, a dirty sensor or a fuel delivery problem before trusting it."
			}
			add(Warn, model.MAFScale, "MAF calibration far from the reference", "Airflow differs from the reference by %+.0f %% to %+.0f %%. %s", lo, hi, why)
			alsoFrom(model.MAFBias)
		} else if lo <= -1 || hi >= 1 {
			add(Info, model.MAFScale, "MAF calibration changed", "Airflow differs from the reference by %+.1f %% to %+.1f %%.", lo, hi)
			alsoFrom(model.MAFBias)
		}
		if lo <= -5 {
			add(Info, model.MAFScale, "Lower airflow reading shifts load", "Where the MAF curve reads less air than the reference, fuel is reduced and the ECU also looks up spark at a lower load, which usually means more advance. Check the projection before accepting.")
			alsoFrom(model.MAFBias)
		}
	}
	// Boost.
	if a, r := cal.Table(model.BoostTarget), ref.Table(model.BoostTarget); a != nil && r != nil && sameShape(a.Z, r.Z) {
		u := was(model.BoostTarget, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		look(model.BoostTarget)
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
					mine = by > 0.6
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
			add(sev, model.BoostTarget, "Higher boost target than the reference", "%d %s of the boost target are higher than the reference, by up to %.0f kPa.%s%s More boost needs matching fuel and less timing.", n, what, worst, part, how)
			out[len(out)-1].Inherited = u != nil && lifted == 0
		}
	}
	if a, r := cal.Table(model.BoostLimit), ref.Table(model.BoostLimit); a != nil && r != nil && sameShape(a.Z, r.Z) {
		look(model.BoostLimit)
		worst := 0.0
		for j := range a.Z[0] {
			worst = math.Max(worst, a.Z[0][j]-r.Z[0][j])
		}
		if worst > 0.6 {
			add(Warn, model.BoostLimit, "Boost limit raised", "The fuel-cut boost limit is up to %.0f kPa higher than the reference. It is the last line of defence against an overboost.", worst)
		}
	}
	if a, r := cal.Table(model.WGMax), ref.Table(model.WGMax); a != nil && r != nil && sameShape(a.Z, r.Z) {
		al, moved := onCommonAxes(a, r)
		a, r = al[0], al[1]
		what, how := counted(moved)
		look(model.WGMax)
		if n := diffCellsUp(a.Z, r.Z, 0.5); n > 0 {
			add(Info, model.WGMax, "Maximum wastegate duty raised", "%d %s of the maximum wastegate duty are higher than the reference.%s The table caps how hard the ECU may drive boost up.", n, what, how)
		}
	}
	if a, r := cal.Table(model.WGBase), ref.Table(model.WGBase); a != nil && r != nil && sameShape(a.Z, r.Z) {
		u := was(model.WGBase, a)
		al, moved := onCommonAxes(a, r, u)
		a, r, u = al[0], al[1], al[2]
		what, how := counted(moved)
		look(model.WGBase)
		n, mine, worst := 0, 0, 0.0
		for i := range a.Z {
			for j := range a.Z[i] {
				d := a.Z[i][j] - r.Z[i][j]
				if d <= 0.5 {
					continue
				}
				n++
				worst = math.Max(worst, d)
				if u != nil && a.Z[i][j]-u.Z[i][j] > 0.5 {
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
		}
	}
	// Limiters and knock control.
	if a, okA := cal.RevCut(); okA {
		if r, okR := ref.RevCut(); okR && a > r+1 {
			add(Warn, model.RevLimit, "Rev limit raised", "Fuel cut starts at %.0f rpm; the reference cuts at %.0f rpm.", a, r)
			// Only the start of the fuel cut is judged here. When that is
			// not raised, any other difference in the map is named below.
			look(model.RevLimit)
		}
	}
	scalarCmp := func(id, title, detail string, worse func(a, r float64) bool, sev string) {
		a, okA := cal.Scalar(id)
		r, okR := ref.Scalar(id)
		if okA && okR {
			look(id)
		}
		if okA && okR && worse(a, r) {
			add(sev, id, title, detail, a, r)
		}
	}
	scalarCmp(model.KnockAttack, "Smaller knock retard step", "The knock retard step is %.1f° per event; the reference uses %.1f°.", func(a, r float64) bool { return a > r+0.05 }, Warn)
	scalarCmp(model.KnockMax, "Smaller knock retard limit", "The knock retard limit is %.1f°; the reference allows %.1f°.", func(a, r float64) bool { return a > r+0.05 }, Warn)
	scalarCmp(model.IAMInit, "Higher starting IAM", "After a reset the ignition advance multiplier starts at %.2f; the reference starts at %.2f. A higher start applies more of the learned advance before the ECU has listened for knock.", func(a, r float64) bool { return a > r+0.005 }, Warn)
	scalarCmp("knock_retard_decay", "Faster knock retard recovery", "Knock retard is given back %.1f° at a time; the reference gives back %.1f°.", func(a, r float64) bool { return a > r+0.05 }, Info)
	scalarCmp(model.MAFLimit, "MAF limit changed", "The airflow limit is %.0f g/s; the reference has %.0f g/s.", func(a, r float64) bool { return math.Abs(a-r) > 0.5 }, Info)
	for _, id := range []string{"knock_sensitivity", "knock_sensitivity_low_load", "knock_sensitivity_low_load_factor", "knock_average_tolerance", "knock_rpm_min", "knock_sampling_start", "knock_sampling_duration"} {
		a, r := cal.Table(id), ref.Table(id)
		if a != nil && r != nil && sameShape(a.Z, r.Z) {
			look(id)
		}
		if a != nil && r != nil && sameShape(a.Z, r.Z) && diffCells(a.Z, r.Z, 1e-9) > 0 {
			add(Warn, id, "Knock detection changed", "%s differs from the reference. These settings decide what the ECU hears as knock; change them only with a way to verify knock independently.", name(cal, id))
		}
	}
	for _, id := range []string{"inj_latency_offset", "inj_latency_slope", "engine_disp", "map_offset", "map_slope", "baro_offset", "baro_slope", "ect_scale", "iat_scale"} {
		a, r := cal.Table(id), ref.Table(id)
		if a != nil && r != nil && sameShape(a.Z, r.Z) {
			look(id)
		}
		if a != nil && r != nil && sameShape(a.Z, r.Z) && diffCells(a.Z, r.Z, 1e-9) > 0 {
			add(Info, id, "Hardware constant changed", "%s differs from the reference. It describes the hardware fitted to the car and normally only changes when the part does.", name(cal, id))
		}
	}
	if a, r := cal.Table(model.LoadMax), ref.Table(model.LoadMax); a != nil && r != nil && sameShape(a.Z, r.Z) {
		look(model.LoadMax)
		if n := diffCellsUp(a.Z, r.Z, 0.005); n > 0 {
			add(Info, model.LoadMax, "Load limit raised", "The engine load limit is higher than the reference at %d engine speed(s). Above the old limit the fuel and spark maps are now read at loads they were never read at before; check the cells at the right-hand edge of those maps.", n)
		}
	}

	// Everything else. A map that differs from the reference and that none
	// of the checks above has judged is named here. The checks have no
	// opinion on it, and saying so is better than a silence that reads as
	// "nothing found".
	var names, mineNames []string
	weighty, mineWeighty := false, false
	for _, m := range cal.Tune.Maps {
		if looked[m.ID] {
			continue
		}
		rm := ref.Tune.Map(m.ID)
		if rm == nil || rm.Rows() != m.Rows() || rm.Cols() != m.Cols() {
			continue // named above: the reference cannot be compared here
		}
		n, most, odd := valueDiff(m.Values(), rm.Values())
		if n == 0 {
			continue
		}
		dm := cal.Defs.Describe(m)
		size := fmt.Sprintf("%+.*f", dm.Dec, most)
		if !dm.Known {
			// No description, so no number of decimals to go by.
			size = fmt.Sprintf("%+g", most)
		}
		entry := fmt.Sprintf("%s (%d cell(s), by up to %s)", dm.Name, n, strings.TrimSpace(size+" "+dm.Units))
		switch {
		case odd:
			entry = fmt.Sprintf("%s (%d cell(s), a number on one side and none on the other)", dm.Name, n)
		case dm.Flag && m.Rows() == 1 && m.Cols() == 1 && m.Value(0, 0) != 0:
			entry = fmt.Sprintf("%s (now on)", dm.Name)
		case dm.Flag && m.Rows() == 1 && m.Cols() == 1:
			entry = fmt.Sprintf("%s (now off)", dm.Name)
		}
		heavy := weightyMap(dm)
		names = append(names, entry)
		weighty = weighty || heavy
		if cur != nil && cur.Tune != nil {
			cm := cur.Tune.Map(m.ID)
			if cm != nil && cm.Rows() == m.Rows() && cm.Cols() == m.Cols() {
				if k, _, _ := valueDiff(m.Values(), cm.Values()); k == 0 {
					continue // the current tune holds the same values
				}
			}
			mineNames = append(mineNames, dm.Name)
			mineWeighty = mineWeighty || heavy
		}
	}
	if len(names) > 0 {
		known := cur != nil && cur.Tune != nil
		sev := Info
		if (known && mineWeighty) || (!known && weighty) || (known && len(mineNames) == 0 && weighty) {
			sev = Warn
		}
		part := ""
		if known && len(mineNames) == 0 {
			part = " The current tune already holds all of these differences; the draft changes none of these maps."
		} else if known {
			part = fmt.Sprintf(" The draft itself changes %d of them: %s.", len(mineNames), nameList(mineNames, 12))
		}
		add(sev, "", "Other maps differ from the reference", "%d map(s) differ from the reference without a check of their own: %s.%s Nothing here says whether these changes are sound. Open each one in the map view with the reference shown and make sure the change is one you intend.", len(names), nameList(names, 12), part)
		out[len(out)-1].Inherited = known && len(mineNames) == 0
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
