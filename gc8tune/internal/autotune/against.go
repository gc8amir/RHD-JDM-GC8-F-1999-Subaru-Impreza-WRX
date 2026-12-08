package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// This file holds, in one place, what keeps an analysis from moving a cell
// in a direction that asks more of the engine or takes away from what
// protects it: more ignition timing, more wastegate duty, less fuel in power
// mode, less airflow on the MAF curve. Data that asks for such a change is
// not enough. The same logs must not speak against it, they must hold the
// readings that could speak against it, and the tune must not have switched
// off what the change relies on.
//
// The rule has two halves, and a change that asks more of the engine goes
// through only where both let it. This file is one: it notes what speaks
// against a change, cell by cell, and lists a held change with the readings
// that hold it. protection_evidence.go is the other: every row a cell has a
// share in must hold clean readings of knock, knock learning, the mixture
// and boost with their targets.
//
// The logs are gone through once (gather, and mixture for what the fuelling
// check counts as lean), every row that speaks against a change, or lacks a
// reading that could, is noted with where the engine was, and each analysis
// asks for its own map what was noted on a cell (onDuty, onCells) and
// whether that holds a change in its direction (held). A change that is held
// is not left out without a word: it is listed with the map as a HeldChange,
// with what asked for it and what speaks against it.

// direction is a way of changing a cell that needs more than data asking
// for it.
type direction int

const (
	moreTiming  direction = iota // ignition timing given back (ignition analysis)
	moreDuty                     // wastegate base duty raised (boost analysis)
	lessFuel                     // fuel taken out in power mode (fuelling check)
	lessAirflow                  // airflow taken out of the MAF curve (airflow analysis)
)

// sign is a kind of reading that speaks against such a change where the
// engine was when it was read.
type sign int

const (
	sKnock sign = iota // the ECU held timing back: knock retard or learned retard below zero
	sLean              // the mixture read lean under load
	sOver              // boost above its target by more than the on-target window
	sCut               // boost close to the fuel-cut limit, or at it
	// The signs below are readings that are missing: a row on which the
	// engine ran and which does not hold what would show one of the signs
	// above. Such a row cannot rule that sign out.
	sNoKnock // no knock retard reading, or one above zero, which is not understood
	sNoMix   // no reading of the mixture that counts on the cell (see wideOnlyRPM)
	sNoBoost // boost that cannot be judged against its target: no manifold pressure, or boost and no logged target
	// sNarrow holds nothing. It notes the rows on which only the front
	// oxygen sensor read the mixture, on a cell below wideOnlyRPM and with
	// the setting on that lets that sensor count there, so that the reason
	// of a change can say so.
	sNarrow
	nSigns
)

// missing reports whether s is a reading that is missing rather than one
// that shows the engine at a limit.
func (s sign) missing() bool { return s >= sNoKnock && s <= sNoBoost }

// wideOnlyRPM is the engine speed from which only a wideband counts as a
// reading of the mixture, whatever the settings: the owner's rule, that
// tuning at 5000 rpm and above needs a wideband. A cell counts as at 5000
// rpm or above when the ECU reads it at any engine speed from 5000 rpm on
// (see reachesHigh).
//
// Below it a wideband is asked for as well, unless the analysis is run with
// the setting that lets the front oxygen sensor (a narrowband) count there
// (BoostOptions.NarrowbandBelow5000, KnockOptions.NarrowbandBelow5000). A
// narrowband tells only whether the mixture is richer or leaner than
// stoichiometric: in power mode, where the ECU commands a rich mixture, it
// reads rich whether the engine runs at the commanded mixture or well
// leaner than it, and it reads lean only when the mixture has gone leaner
// than stoichiometric. That is why the setting is off unless it is asked
// for.
//
// The MAF calibration keeps the same line for closed-loop fuel trims, which
// are the ECU's answer to the front oxygen sensor: a closed-loop sample
// from wideOnlyRPM on, or on a row without an engine speed reading, sizes
// nothing. Its curve has no engine speed axis, so each row is judged by its
// own engine speed rather than by reachesHigh.
const wideOnlyRPM = 5000.0

// NarrowSetting is the name of that setting on the page. What holds a
// change names it, so the page must use the same words.
const NarrowSetting = "Count the front oxygen sensor below 5000 rpm"

// reachesHigh reports, for each breakpoint of an axis of engine speed,
// whether the ECU reads the cells on it at wideOnlyRPM or above. A cell is
// read from its own breakpoint to the next higher one, and the cell on the
// highest breakpoint at any engine speed above it, so a cell whose next
// higher breakpoint lies above wideOnlyRPM (or that has none) is read there.
func reachesHigh(ys []float64) []bool {
	out := make([]bool, len(ys))
	up := 1
	if grid.Monotonic(ys) == grid.Descending {
		up = -1
	}
	for r := range ys {
		k := r + up
		out[r] = k < 0 || k >= len(ys) || ys[k] > wideOnlyRPM
	}
	return out
}

// stops lists the signs that hold a change in a direction. This is the one
// place that says so.
//
// Timing and duty add to what the cylinder has to bear, so everything that
// shows the engine at a limit holds them, and so does every row on which the
// logs cannot rule out knock, a lean mixture or boost above its target: a
// row without a knock retard reading, without a reading of the mixture that
// counts on the cell (a wideband; below wideOnlyRPM the front oxygen sensor
// as well where the setting for it is on), or with boost and no logged
// boost target (or no manifold pressure at all).
//
// Fuel and airflow taken out lean the mixture, which an engine that knocks
// or already reads lean can do without. The fuelling check and the airflow
// analysis do not ask these rules yet (findings 2.4 to 2.7 of the review of
// 2026-12-06, docs/reviews/2026-12-06-chatgpt/README.md).
func stops(d direction) []sign {
	switch d {
	case moreTiming, moreDuty:
		return []sign{sKnock, sLean, sOver, sCut, sNoKnock, sNoMix, sNoBoost}
	}
	return []sign{sKnock, sLean}
}

// Against is one thing that speaks against a change.
type Against struct {
	What string `json:"what"`
	// Log is the log that shows it, and LogN its place among the logs the
	// analysis was run on. Log is empty for something the tune says, or
	// that holds for the logs as a whole.
	Log  string `json:"log,omitempty"`
	LogN int    `json:"logN"`
	// At is the time, in seconds into that log, of the row What quotes;
	// From and To are the first and the last row of that log that show the
	// same on this cell.
	At   float64 `json:"at"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
	// Secs is how long it showed on this cell in all, and Logs in how many
	// logs.
	Secs float64 `json:"secs"`
	Logs int     `json:"logs"`
}

// HeldChange is a change the data of a cell asks for that is not suggested,
// because something speaks against it. It is never applied: it is there to
// be read.
type HeldChange struct {
	Row    int       `json:"row"`
	Col    int       `json:"col"`
	Old    float64   `json:"old"`
	Wanted float64   `json:"wanted"` // the value the cell would have been given
	Reason string    `json:"reason"` // what asked for it
	Why    []Against `json:"why"`    // what speaks against it
}

// mark is one row of a log that speaks against a change.
type mark struct {
	sign     sign
	log      string
	logN     int
	time, dt float64 // s into the log, and how long the row stands for
	// Where the engine was. NaN where the row does not say.
	rpm, load, tps, volts, air float64
	// by is how far: degrees of retard, percent leaner than commanded,
	// kPa above the target, kPa left to the fuel-cut limit. For a lean
	// reading of the front oxygen sensor (front) it is the voltage. For boost
	// that has no logged target (noTarget) it is the manifold pressure; for
	// the other readings that are missing it is 0.
	by       float64
	front    bool
	noTarget bool
	// nb: on a row without a wideband reading (sNoMix), the front oxygen
	// sensor read the mixture as a narrowband. high: the cell the row is
	// counted on is one the ECU reads at wideOnlyRPM or above (forCell).
	nb, high bool
	// also: the other places the engine can have been at the moment of
	// the mark. A wideband reading between two ECU polls is quoted with
	// the poll it was judged against (rpm, load, tps) and holds as well
	// what it would hold at the other poll and at each row between the
	// two (fuel_observations.go): which of them the engine was nearer at
	// its moment is not known (line 23by).
	also []engineAt
	// unjudged: a lean wideband reading that the fuelling check counts but
	// cannot judge against one poll (one judged against no poll, or one at
	// a change of operating state): how lean it was, and for how long, is
	// not known, so by and dt are 0 (line 23cb).
	unjudged bool
}

// engineAt is a place the engine can have been at: engine speed, load and
// throttle, NaN where the row does not say.
type engineAt struct{ rpm, load, tps float64 }

// places returns where the engine can have been at the moment of the mark:
// where its row says, then the places in also.
func (m mark) places() []engineAt {
	return append([]engineAt{{m.rpm, m.load, m.tps}}, m.also...)
}

// worse reports whether m shows more of its sign than o.
func (m mark) worse(o mark) bool {
	switch m.sign {
	case sCut:
		return m.by < o.by
	case sLean:
		if m.front != o.front {
			return o.front // a wideband figure is quoted before a voltage
		}
		if m.front {
			return m.by < o.by
		}
		// Of two wideband readings, the leaner (below): one that the
		// fuelling check could not judge against one poll has no figure
		// (unjudged, by 0) and comes after one that has.
	case sNoMix:
		return !m.nb && o.nb // a row with no reading at all is quoted first
	}
	return m.by > o.by
}

// what words a mark.
func (m mark) what() string {
	switch m.sign {
	case sKnock:
		return fmt.Sprintf("knock retard, up to %.1f°", m.by)
	case sLean:
		if m.front {
			return fmt.Sprintf("the front oxygen sensor read lean in power mode (down to %.2f V)", m.by)
		}
		if m.unjudged {
			return "the mixture read more than 4 % leaner than the command of a poll nearest it, and cannot be judged against one poll"
		}
		return fmt.Sprintf("the mixture read up to %.0f %% leaner than commanded", m.by)
	case sOver:
		return fmt.Sprintf("boost up to %.0f kPa above its target", m.by)
	case sCut:
		if m.by <= 0 {
			return "boost at the fuel-cut limit"
		}
		return fmt.Sprintf("boost within %.0f kPa of the fuel-cut limit", math.Ceil(m.by))
	case sNoKnock:
		return "rows without a knock retard reading (or with one above zero, which is not understood): whether the ECU held timing back there is not known"
	case sNoMix:
		if m.nb && m.high {
			return "rows on which only the front oxygen sensor (a narrowband) read the mixture, on a cell the ECU reads at 5000 rpm or more: from 5000 rpm on only a wideband counts, so whether the mixture ran leaner than commanded there is not known"
		}
		if m.nb {
			return "rows on which only the front oxygen sensor (a narrowband) read the mixture: it shows whether the mixture was leaner than stoichiometric, not whether it was as rich as commanded, so a wideband is asked for. The setting \"" + NarrowSetting + "\" lets these rows count on cells the ECU reads below 5000 rpm"
		}
		return "rows without a reading of the mixture (neither a wideband nor the front oxygen sensor): whether the mixture ran lean there is not known"
	case sNarrow:
		return "rows on which only the front oxygen sensor (a narrowband) read the mixture"
	case sNoBoost:
		if m.noTarget {
			return fmt.Sprintf("boost up to %.0f kPa with no logged boost target: whether it was above its target is not known", m.by)
		}
		return "rows without a usable boost reading (no manifold pressure, or a reading no engine gives): whether boost was above its target there is not known"
	}
	return ""
}

// watchFor is what counts as boost above its target and as boost close to
// the fuel cut. The boost analysis passes its own settings; the others use
// its defaults.
type watchFor struct {
	minTPS     float64 // % throttle above which boost is judged against its target
	nearTarget float64 // kPa above the target from which boost counts as above it
	limitGap   float64 // kPa below the fuel-cut limit from which boost counts as close to it
	// narrowLow: the front oxygen sensor counts as a reading of the mixture
	// on cells the ECU reads below wideOnlyRPM.
	narrowLow bool
}

func (o BoostOptions) watch() watchFor {
	return watchFor{minTPS: o.MinTPS, nearTarget: o.NearTarget, limitGap: o.LimitGap, narrowLow: o.NarrowbandBelow5000}
}

// against is what the logs of one run, and the tune, hold against changes.
type against struct {
	marks []mark
	seen  map[markKey]int // a row is noted once for each sign
	// learningOff: the tune has fuel and spark learning switched off, which
	// by the vendor's description of that switch disables knock protection.
	learningOff bool
	// The lowest ignition advance multiplier in the logs, and where.
	minIAM  float64
	iamLog  string
	iamLogN int
	iamTime float64
	// blind lists the logs that show retard on a row without engine speed:
	// the ECU held timing back, and at which engine speed is not known.
	blind []string
	// unjudged lists the logs that hold a reading of the mixture (a
	// wideband or the front oxygen sensor) and no engine speed or load to
	// judge it by.
	unjudged []string
	logs     int
	// narrowLow: see watchFor.
	narrowLow bool
}

type markKey struct {
	sign sign
	logN int
	time float64
}

// add notes a row. A row that is noted twice for the same sign (the fuelling
// check can count one sample as lean and as very lean) is kept once, with
// the worse of the two figures.
func (a *against) add(m mark) {
	k := markKey{m.sign, m.logN, m.time}
	if i, ok := a.seen[k]; ok {
		if m.worse(a.marks[i]) {
			a.marks[i] = m
		}
		return
	}
	a.seen[k] = len(a.marks)
	a.marks = append(a.marks, m)
}

// widebandRead reports whether v is a wideband reading: a number, and no
// lower than lambda 0.5, which no mixture this engine burns gives. A higher
// figure is a reading, however lean, and the fuelling check judges it.
func widebandRead(v float64) bool { return !nan(v) && v >= 0.5 }

// narrowbandRead reports whether v is a reading of a narrowband oxygen
// sensor: a voltage between 0 and 1.2 V. A higher figure is not what such a
// sensor gives.
func narrowbandRead(v float64) bool { return !nan(v) && v >= 0 && v <= 1.2 }

// gather goes through the logs and notes the rows on which the ECU held
// timing back, on which boost was above its target, and on which it came
// close to the fuel-cut limit; the rows that lack a knock retard reading, a
// wideband reading or what it takes to judge boost against its target; and
// it reads what the tune and the logs as a whole hold against a change. What
// the mixture shows is added by mixture.
func gather(cal *model.Cal, logs []*logdata.Log, o watchFor) *against {
	a := &against{seen: map[markKey]int{}, minIAM: 1, logs: len(logs), narrowLow: o.narrowLow}
	a.learningOff = cal.Table("learning_enable") != nil && !cal.Flag("learning_enable")
	fingerprint := WidebandTuneFingerprint(cal)
	for n, full := range logs {
		// A column of an imported log counts as a wideband reading only
		// where its source was verified for this tune (logdata/oxygen.go).
		full = full.QualifiedWideband(fingerprint)
		// Rows without an engine channel are set aside, as the analyses do,
		// except those that hold a knock reading: retard on a row is retard
		// the ECU held.
		l, rows := full.EngineRows(logdata.Knock, logdata.FineKnock, logdata.IAM)
		rpm, load, tps := l.Get(logdata.RPM), l.Get(logdata.Load), l.Get(logdata.TPS)
		kn, fine, iam := l.Get(logdata.Knock), l.Get(logdata.FineKnock), l.Get(logdata.IAM)
		mapv, baro, iat := l.Get(logdata.MAP), l.Get(logdata.Baro), l.Get(logdata.IAT)
		tgt, duty, integ := l.Get(logdata.BoostTarget), l.Get(logdata.WGDuty), l.Get(logdata.WGIntegral)
		volts, air := l.Get(logdata.MAFVolts), l.Get(logdata.MAF)
		// The wideband is read from the whole log by time, as the fuelling
		// check reads it: in a log merged from two recordings its readings
		// lie on rows of their own, between the rows of the ECU. A row has
		// a reading when one was taken on it or next to it (ShiftedRange);
		// the richest of those around it is the one judged, so that a
		// reading no mixture gives next to a row is no reading for it.
		lam, _ := full.ShiftedRange(logdata.Lambda, mixtureDelay(full, 0))
		lam = logdata.Pick(lam, rows)
		// The front oxygen sensor reads the mixture as a narrowband where
		// the tune is known to read that input as one and the column is the
		// sensor's own voltage, as the fuelling check has it
		// (stockFrontVoltage): where the tune reads the input as a wideband
		// signal the voltage is no narrow-band voltage.
		o2 := stockFrontVoltage(cal, l)
		if (l.Has(logdata.Lambda) || l.Has(logdata.O2Front)) && (rpm == nil || load == nil) {
			a.unjudged = append(a.unjudged, full.Name)
		}
		pr := prepare(l, 1e9, 1e9)
		blind := false
		for i := 0; i < l.Len(); i++ {
			r := at(rpm, i)
			if !nan(r) && r < 400 {
				continue // the engine was not running
			}
			m := mark{log: full.Name, logN: n, time: l.Time[i], dt: pr.dt[i], rpm: r, load: at(load, i), tps: at(tps, i), volts: at(volts, i), air: at(air, i)}
			// Retard the ECU held: the feedback retard and the learned
			// retard, each where it reads below zero. A feedback reading
			// above zero is not understood (see knockAboveZero) and says
			// nothing.
			retard := 0.0
			if k := at(kn, i); !nan(k) && k <= knockAboveZero {
				retard += math.Min(0, k)
			}
			if f := at(fine, i); !nan(f) {
				retard += math.Min(0, f)
			}
			if retard < 0 {
				if nan(r) {
					blind = true
				} else {
					m.sign, m.by = sKnock, -retard
					a.add(m)
				}
			}
			if v := at(iam, i); !nan(v) && v < a.minIAM {
				a.minIAM, a.iamLog, a.iamLogN, a.iamTime = v, full.Name, n, l.Time[i]
			}
			// The rest needs to know where the engine was. A row without an
			// engine speed cannot be placed: retard on it is noted above
			// (blind), and the analyses have rules of their own for rows
			// they cannot place.
			if nan(r) {
				continue
			}
			// Readings that are missing. A row without a knock retard
			// reading, or without a wideband reading, cannot rule out knock
			// or a lean mixture where the engine was.
			if k := at(kn, i); nan(k) || k > knockAboveZero {
				m.sign, m.by = sNoKnock, 0
				a.add(m)
			}
			if !widebandRead(at(lam, i)) {
				m.sign, m.by, m.nb = sNoMix, 0, narrowbandRead(at(o2, i))
				a.add(m)
				m.nb = false
			}
			// Boost, read the way the boost analysis reads it. Boost that
			// cannot be read (no manifold pressure, or a reading no engine
			// gives) cannot be judged either.
			p, t := at(mapv, i), at(tps, i)
			if nan(p) || implausibleBoost(r, t, p, at(baro, i), at(iat, i), at(tgt, i), at(duty, i), at(integ, i)) != "" {
				m.sign, m.by, m.noTarget = sNoBoost, 0, false
				a.add(m)
				continue
			}
			b := 101.3
			if v := at(baro, i); !nan(v) {
				b = v
			}
			if cut := cal.BoostCut(b); !nan(cut) && cut > 0 && cut-p < o.limitGap {
				m.sign, m.by = sCut, cut-p
				a.add(m)
			}
			// Boost at a throttle at which the boost analysis judges it
			// against its target (or at a throttle that is not known) needs
			// the target in the log. One worked out from the tune is what the
			// tune asks for, if this is the tune the log was recorded with
			// and every correction to it is known; it is not a reading.
			if p > b && !(t < o.minTPS) && !(at(tgt, i) > 0) {
				m.sign, m.by, m.noTarget = sNoBoost, p, true
				a.add(m)
				m.noTarget = false
			}
			if nan(t) || t < o.minTPS {
				continue
			}
			target := at(tgt, i)
			if nan(target) {
				target = cal.BoostTargetComp(r, t, b, at(iat, i))
			}
			if nan(target) || target < b+8 {
				continue
			}
			if over := p - target; over > o.nearTarget {
				m.sign, m.by = sOver, over
				a.add(m)
			}
		}
		if blind {
			a.blind = append(a.blind, full.Name)
		}
	}
	return a
}

// mixture adds the rows the fuelling check counts as a lean mixture under
// load: a wideband reading leaner than commanded by more than leanMin (in
// steady running, or for spellMin seconds or more), one too lean to size
// anything from, and the front oxygen sensor not reading rich in power
// mode. The rule is the fuelling check's own, run with its default
// settings, so that the same row is lean for every analysis or for none.
func (a *against) mixture(cal *model.Cal, logs []*logdata.Log) {
	// An error means that no log could be judged (none holds engine speed
	// and load) or that the tune lacks the fuel map: nothing is added, and
	// the logs with a mixture reading that could not be judged are listed
	// in unjudged.
	fuel(cal, logs, DefaultFuelOptions(), a.add)
}

// ground is what was noted of one sign on one cell.
type ground struct {
	worst mark
	secs  float64            // in all
	span  map[int][2]float64 // the first and the last row that show it, by log
}

// grounds holds, for one cell, what was noted of each sign; nil where
// nothing was.
type grounds [nSigns]*ground

func (g *grounds) note(m mark, share float64) {
	if share <= 0 {
		return
	}
	x := g[m.sign]
	if x == nil {
		x = &ground{worst: m, span: map[int][2]float64{}}
		g[m.sign] = x
	} else if m.worse(x.worst) {
		x.worst = m
	}
	x.secs += m.dt * share
	sp, ok := x.span[m.logN]
	if !ok {
		sp = [2]float64{m.time, m.time}
	}
	sp[0], sp[1] = math.Min(sp[0], m.time), math.Max(sp[1], m.time)
	x.span[m.logN] = sp
}

// forCell returns the mark as it counts on a cell of an engine speed row
// that the ECU reads at wideOnlyRPM or above (high) or not. A row on which
// only the front oxygen sensor read the mixture lacks a reading on the
// first. On the second it lacks one as well, unless the front sensor counts
// there (narrowLow): then it is noted as such (sNarrow), holding nothing.
func (a *against) forCell(m mark, high bool) mark {
	if m.sign != sNoMix || !m.nb {
		return m
	}
	if !high && a.narrowLow {
		m.sign = sNarrow
		return m
	}
	m.high = high
	return m
}

// against words what was noted of a sign.
func (x *ground) against() Against {
	sp := x.span[x.worst.logN]
	return Against{What: x.worst.what(), Log: x.worst.log, LogN: x.worst.logN, At: x.worst.time, From: sp[0], To: sp[1], Secs: x.secs, Logs: len(x.span)}
}

// onDuty places what was noted on the wastegate duty map, of engine speed
// (rows) and throttle (columns). A reading that shows the engine at a limit
// holds every cell of the engine speed rows it has a share in, whatever the
// throttle: boost above its target, knock or a lean mixture at an engine
// speed holds the duty of that engine speed; one with places of its own
// (mark.also) holds those of the engine speed of each. A reading that is
// missing holds the cells the row has a share in, or the whole of its engine
// speed rows where the throttle is not known.
func (a *against) onDuty(ys, xs []float64) [][]grounds {
	out := make([][]grounds, len(ys))
	for r := range out {
		out[r] = make([]grounds, len(xs))
	}
	high := reachesHigh(ys)
	for _, m := range a.marks {
		if nan(m.rpm) {
			continue
		}
		if (m.sign.missing() || m.sign == sNarrow) && !nan(m.tps) {
			if cells, _, _, err := grid.Weights2(ys, xs, m.rpm, m.tps); err == nil {
				for _, c := range cells {
					out[c.Row][c.Col].note(a.forCell(m, high[c.Row]), c.Weight)
				}
				continue
			}
		}
		rows := make([]bool, len(ys))
		for _, at := range m.places() {
			if nan(at.rpm) {
				continue
			}
			pos, err := grid.Locate(ys, at.rpm)
			if err != nil {
				continue
			}
			if pos.Frac < 1-1e-9 || len(ys) == 1 {
				rows[pos.Index] = true
			}
			if pos.Frac > 1e-9 && pos.Index+1 < len(ys) {
				rows[pos.Index+1] = true
			}
		}
		for r, on := range rows {
			if !on {
				continue
			}
			for c := range xs {
				out[r][c].note(a.forCell(m, high[r]), 1)
			}
		}
	}
	return out
}

// onCells places what was noted on the cells of a map of engine speed (rows)
// and load (columns): a cell is told of every mark it has a share in. A mark
// with places of its own (mark.also) is shared out equally among the places
// that hold an engine speed and a load, and at each of them among the cells
// that place has a share in.
func (a *against) onCells(ys, xs []float64) [][]grounds {
	out := make([][]grounds, len(ys))
	for r := range out {
		out[r] = make([]grounds, len(xs))
	}
	high := reachesHigh(ys)
	for _, m := range a.marks {
		var places []engineAt
		for _, at := range m.places() {
			if !nan(at.rpm, at.load) {
				places = append(places, at)
			}
		}
		share := map[[2]int]float64{}
		var order [][2]int
		for _, at := range places {
			cells, _, _, err := grid.Weights2(ys, xs, at.rpm, at.load)
			if err != nil {
				continue
			}
			for _, c := range cells {
				k := [2]int{c.Row, c.Col}
				if _, ok := share[k]; !ok {
					order = append(order, k)
				}
				share[k] += c.Weight / float64(len(places))
			}
		}
		for _, k := range order {
			out[k[0]][k[1]].note(a.forCell(m, high[k[0]]), share[k])
		}
	}
	return out
}

// held returns what holds a change in direction d on a cell: what the tune
// and the logs as a whole hold against any such change, and what was noted
// on the cell. Nil means that nothing does.
func (a *against) held(d direction, g grounds) []Against {
	out := a.barred(d)
	for _, s := range stops(d) {
		if x := g[s]; x != nil {
			out = append(out, x.against())
		}
	}
	return out
}

// barred returns what keeps every cell from changing in direction d.
func (a *against) barred(d direction) []Against {
	var out []Against
	if d != moreTiming && d != moreDuty {
		return nil
	}
	if a.learningOff {
		out = append(out, Against{What: "the tune has fuel and spark learning switched off, and by the vendor's description of that switch knock protection with it"})
	}
	if d == moreDuty {
		// The ignition analysis has rules of its own for the multiplier and
		// for retard it cannot place, with findings that say more.
		if a.minIAM < 0.999 {
			out = append(out, Against{What: fmt.Sprintf("the ignition advance multiplier was down to %.2f: the ECU has taken timing out everywhere after knock", a.minIAM), Log: a.iamLog, LogN: a.iamLogN, At: a.iamTime, From: a.iamTime, To: a.iamTime, Logs: 1})
		}
		if len(a.blind) > 0 {
			out = append(out, Against{What: fmt.Sprintf("knock retard on rows that hold no engine speed (%s): at which engine speed the ECU held timing back is not known", nameList(a.blind, 4))})
		}
		if len(a.unjudged) > 0 {
			out = append(out, Against{What: fmt.Sprintf("a reading of the mixture that cannot be judged, because the log holds no engine speed or no load (%s): the engine may have run lean", nameList(a.unjudged, 4))})
		}
	}
	return out
}

// narrowNote is what the reason of a change adds when only the front oxygen
// sensor read the mixture on some of the rows of its cell, or "".
func narrowNote(g grounds) string {
	x := g[sNarrow]
	if x == nil {
		return ""
	}
	return fmt.Sprintf("; on %.1f s of the rows on this cell only the front oxygen sensor (a narrowband) read the mixture, which shows that it was not leaner than stoichiometric, not that it was as rich as commanded", x.secs)
}

// heldBy counts, for a finding, the held changes that each sign has a part
// in, and keeps the worst reading of each.
type heldBy struct {
	n       int // the changes counted
	limit   int // those held by knock, a lean mixture or the fuel cut
	adverse int // those held by any reading that shows the engine at a limit, boost above its target included
	missing int // those held by a reading that is missing
	sign    [nSigns]int
	worst   [nSigns]mark
}

func (h *heldBy) count(d direction, g grounds) {
	h.n++
	limit, over, missing := false, false, false
	for _, s := range stops(d) {
		if x := g[s]; x != nil {
			if h.sign[s] == 0 || x.worst.worse(h.worst[s]) {
				h.worst[s] = x.worst
			}
			h.sign[s]++
			switch {
			case s.missing():
				missing = true
			case s == sOver:
				over = true
			default:
				limit = true
			}
		}
	}
	if limit {
		h.limit++
	}
	if limit || over {
		h.adverse++
	}
	if missing {
		h.missing++
	}
}

// only returns a copy of h that counts the signs in keep and no others.
func (h heldBy) only(keep func(sign) bool) heldBy {
	for s := sign(0); s < nSigns; s++ {
		if !keep(s) {
			h.sign[s] = 0
		}
	}
	return h
}

// parts words the counts, each sign that shows the engine at a limit with
// where the engine was (for example "at their engine speed"): "on 3 the ECU
// held timing back at their engine speed (knock retard, up to 4.2°) and on
// 2 ...". A reading that is missing is missing on the cell itself.
func (h *heldBy) parts(where string) string {
	var out []string
	if n := h.sign[sKnock]; n > 0 {
		out = append(out, fmt.Sprintf("on %d the ECU held timing back %s (knock retard, up to %.1f°)", n, where, h.worst[sKnock].by))
	}
	if n := h.sign[sLean]; n > 0 {
		out = append(out, fmt.Sprintf("on %d the mixture read lean under load %s", n, where))
	}
	if n := h.sign[sOver]; n > 0 {
		out = append(out, fmt.Sprintf("on %d boost was above its target %s (by up to %.0f kPa)", n, where, h.worst[sOver].by))
	}
	if n := h.sign[sCut]; n > 0 {
		out = append(out, fmt.Sprintf("on %d boost came close to the fuel-cut limit %s", n, where))
	}
	if n := h.sign[sNoKnock]; n > 0 {
		out = append(out, fmt.Sprintf("on %d the logs hold rows without a knock retard reading (or with one above zero)", n))
	}
	if n := h.sign[sNoMix]; n > 0 {
		out = append(out, fmt.Sprintf("on %d the logs hold rows without a reading of the mixture that counts there (no wideband reading; the front oxygen sensor counts only below 5000 rpm, and only with the setting \"%s\")", n, NarrowSetting))
	}
	if n := h.sign[sNoBoost]; n > 0 {
		out = append(out, fmt.Sprintf("on %d the logs hold rows with boost and no logged boost target, or without a usable manifold pressure reading", n))
	}
	switch len(out) {
	case 0:
		return ""
	case 1:
		return out[0]
	}
	s := out[0]
	for i := 1; i < len(out)-1; i++ {
		s += ", " + out[i]
	}
	return s + " and " + out[len(out)-1]
}
