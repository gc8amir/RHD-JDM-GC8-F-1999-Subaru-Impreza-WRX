package autotune

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// KnockOptions controls the ignition timing module.
type KnockOptions struct {
	MinEvents   int     `json:"minEvents"`   // knock events needed on a cell before timing is removed
	DeepEvent   float64 `json:"deepEvent"`   // ° of correction at which a single event is enough
	MinLoad     float64 `json:"minLoad"`     // g/rev; events below this load are reported but not acted on
	MaxChange   float64 `json:"maxChange"`   // ° most timing removed from a cell in one pass
	Step        float64 `json:"step"`        // ° granularity of a change
	Margin      float64 `json:"margin"`      // ° removed on top of what the ECU needed
	Target      string  `json:"target"`      // "auto", "base" or "learned": which map gives up the timing
	MirrorB     bool    `json:"mirrorB"`     // keep the variant spark maps identical where they were identical before
	Advance     bool    `json:"advance"`     // restore timing towards the reference where there is no knock
	AdvanceStep float64 `json:"advanceStep"` // ° restored per pass
	AdvanceTime float64 `json:"advanceTime"` // s of knock-free running needed on a cell before restoring
	MinECT      float64 `json:"minEct"`      // °C; running colder than this does not count as knock-free evidence
	// NarrowbandBelow5000 lets the stock front oxygen sensor count as the
	// reading of the mixture on cells the ECU reads below 5000 rpm, where
	// timing is to be restored. Off, only a qualified wideband counts. From
	// 5000 rpm on only a wideband counts whatever this is set to.
	NarrowbandBelow5000 bool `json:"narrowbandBelow5000"`
}

// DefaultKnockOptions only ever removes timing. Changes are made in whole
// degrees: every value in the published base maps is a whole degree, so a
// whole-degree change is certain to survive the ECU's own resolution.
func DefaultKnockOptions() KnockOptions {
	return KnockOptions{MinEvents: 2, DeepEvent: 3.5, MaxChange: 3, Step: 1, Target: "auto", MirrorB: true, AdvanceStep: 1, AdvanceTime: 3, MinECT: 70}
}

// KnockEvent is one moment at which the ECU stepped its knock retard.
type KnockEvent struct {
	SourceIndex int     `json:"sourceIndex"` // position in the proposal's ordered input list
	Log         string  `json:"log"`
	Time        float64 `json:"time"`
	RPM         float64 `json:"rpm"`
	Load        float64 `json:"load"`
	Depth       float64 `json:"depth"` // ° of knock correction in effect after the step (positive number)
	IAM         float64 `json:"iam"`
	IAT         float64 `json:"iat"`
	// InPlace is set when the retard was already there when it was first
	// read: at the start of a recording, after a pause, or after a stretch
	// of rows without a reading. The event is placed where the retard was
	// read; where the knock began is not known.
	InPlace bool `json:"inPlace,omitempty"`
	// Apart is set when the step was seen between two fresh readings that
	// lay more than one row or one column of the spark map apart. The event
	// is placed where the retard was read; the knock may have begun on a
	// cell between the two, and no timing is restored there.
	Apart bool `json:"apart,omitempty"`
}

// knockMemory is how long, in seconds, a knock reading stays the one the
// next reading is compared with. Feedback retard is taken to be zero while
// the ECU is not correcting, so a reading with nothing fresh before it is
// compared with zero: retard that is in place then counts as knock.
const knockMemory = 5.0

// knockNear is the longest time, in seconds, between two knock readings for
// which a step between them is placed midway between the two. It leaves
// room for a log written once a second. A step found against an older
// reading is placed where the retard was read and marked as such. So is a
// step between two readings that lie more than one row or one column of the
// spark map apart: see nextTo.
const knockNear = 1.5

// nearestCell returns the cell of a lookup with the largest share: the cell
// the engine ran nearest to.
func nearestCell(cells []grid.Cell) grid.Cell {
	n := cells[0]
	for _, c := range cells {
		if c.Weight > n.Weight {
			n = c
		}
	}
	return n
}

// spot is where a reading lies on a map, counted in cells along each axis:
// row 7.25 is a quarter of the way from the eighth breakpoint of the row
// axis to the ninth. Past the ends of an axis the count goes on, a cell
// there taken to be as wide as the cell at that end: on a map that ends at
// 6800 rpm in rows of 400 rpm, a reading at 7600 rpm lies two rows past the
// last row. Its nearest cell is in the last row all the same, which says
// nothing of how far away it is.
type spot struct{ row, col float64 }

// spotOf returns the spot of a reading at engine speed rpm and load, which
// was located on the axes of the map at pr and pc.
func spotOf(t *model.Table, pr, pc grid.Position, rpm, load float64) spot {
	return spot{along(t.Y, pr, rpm), along(t.X, pc, load)}
}

// along returns how far along an axis, in cells, the value v lies, which was
// located on that axis at p. The axis may run upwards or downwards.
func along(axis []float64, p grid.Position, v float64) float64 {
	at := float64(p.Index) + p.Frac
	n := len(axis)
	if n < 2 || p.Clamped == 0 {
		return at
	}
	end, next := axis[0], axis[1]
	if p.Clamped > 0 {
		end, next = axis[n-1], axis[n-2]
	}
	w := math.Abs(end - next)
	if w <= 0 {
		return at
	}
	return at + float64(p.Clamped)*math.Abs(v-end)/w
}

// nextTo reports whether two readings lie no more than one row and no more
// than one column of a map apart. A knock step between two readings is
// placed midway only then: half way is at most half a cell from both.
// Further apart, the midpoint can lie on cells the engine passed in an
// instant or not at all (a tip-in logged four times a second goes from
// cruise to boost between two rows), and the cells on which the retard was
// read would keep their timing. The event is then placed where the retard
// was read.
//
// The distance is what counts, not the cells the two readings are nearest
// to: two readings 20 rpm apart can be nearest to different cells, and two
// readings nearest to cells that touch can lie almost two cells apart.
func nextTo(a, b spot) bool {
	const one = 1 + 1e-6 // from one breakpoint to the next is one cell, whatever the rounding
	return math.Abs(a.row-b.row) <= one && math.Abs(a.col-b.col) <= one
}

// onCell reports whether a lookup, given as its cells, has a share on the
// cell c.
func onCell(cells []grid.Cell, c grid.Cell) bool {
	for _, x := range cells {
		if x.Row == c.Row && x.Col == c.Col && x.Weight > 0 {
			return true
		}
	}
	return false
}

// Knock suggests ignition timing changes from the knock corrections the ECU
// logged.
//
// What it reads: the knock feedback retard (stepped back each time the sensor
// hears knock), the fine knock learning (retard the ECU has memorised for a
// zone of the map) and the ignition advance multiplier (IAM). Where the ECU
// had to pull timing repeatedly, the same amount is taken out of the map so
// that it no longer has to. Timing is only ever added back when the option is
// switched on, only where the logs show knock-free running, and never beyond
// the reference tune. Nor is it added back on a cell on which the logs show
// a lean mixture under load, boost above its target or boost close to the
// fuel-cut limit, on a cell on which the logs cannot rule these out (a row
// on it without a knock retard reading, without a wideband reading, or with
// boost and no logged boost target), or on a tune that has knock protection
// switched off: see against.go, which holds these rules for all the
// analyses. A cell that is held is listed with the map, with what asked for
// the change and what speaks against it.
func Knock(cal, ref *model.Cal, logs []*logdata.Log, opt KnockOptions) (*Proposal, error) {
	lim := opt.limit()
	p := &Proposal{Module: "knock", Title: "Ignition timing from knock activity", Options: opt}
	lim.report(p)
	if err := cal.Need(model.SparkBase, model.SparkLearned); err != nil {
		return nil, err
	}
	base, learned := cal.Table(model.SparkBase), cal.Table(model.SparkLearned)
	if base.X == nil || base.Y == nil {
		return nil, fmt.Errorf("the spark map axes are not usable")
	}
	rows, cols := len(base.Y), len(base.X)
	attack, _ := cal.Scalar(model.KnockAttack)
	if attack >= 0 {
		attack = -2
	}
	maxRet, hasMax := cal.Scalar(model.KnockMax)

	mk := func() [][]float64 {
		g := make([][]float64, rows)
		for r := range g {
			g[r] = make([]float64, cols)
		}
		return g
	}
	secs, clean, evW, need, minCorr, iamAtEv, iamW := mk(), mk(), mk(), mk(), mk(), mk(), mk()
	fineSecs := mk() // time on a cell for which the fine knock learning was read
	corr := make([][]grid.Accumulator, rows)
	fineAcc := make([][]grid.Accumulator, rows)
	count := make([][]int, rows)
	for r := 0; r < rows; r++ {
		corr[r] = make([]grid.Accumulator, cols)
		fineAcc[r] = make([]grid.Accumulator, cols)
		count[r] = make([]int, cols)
	}
	var events []KnockEvent
	inPlace := 0 // events whose retard was already there when first read
	apart := 0   // steps between two fresh readings that lay too far apart on the map to place the event midway
	var usedLogs, noIAM, noFine, noECT, noKnock, emptyCol int
	// A multiplier column whose scale is not known (logdata.Channel
	// UnverifiedScale) proves nothing about the multiplier being at its
	// maximum, but a reading below the column's own highest is a drop on
	// any scale. unscaled names the logs that hold one; estLow and estHigh
	// are the lowest and the highest reading of such columns, as shown.
	var unscaled []string
	estLow, estHigh := math.Inf(1), math.Inf(-1)
	minIAM := 1.0
	hitLimit := 0
	lowLoadEvents := 0
	// Logs whose knock column is thin or holds values this module does not
	// understand. Either one rules out restoring timing.
	var sparse, above []string
	// Logs whose row times are estimates. How long the engine ran on a cell
	// is the evidence for restoring timing, so they rule it out as well.
	var estimated []string
	// Ticked logs that could not be used at all. Nothing in them says whether
	// the engine knocked on a cell another log shows as quiet, so they rule
	// out restoring timing too.
	var skipped []string
	// Logs in which engine speed or load is missing on more than one row in
	// ten, and logs that show knock retard on a row that cannot be placed for
	// lack of them. Where the engine was on those rows is not known, so
	// neither is where it knocked or ran quietly: both rule out restoring.
	var thin, blind []string
	// Logs with knock retard that was already in place when it was first
	// read: at the start of a recording, after a pause, after a reading too
	// old to compare with. Where that knock began is not in the log. It may
	// have been a cell the logs show as quiet, so it rules out restoring
	// too.
	var adrift []string
	iamUnknown := mk() // weight of knock events on a cell for which the multiplier is not known
	// between marks the cells that lie between the two readings of a knock
	// step placed where the retard was read, the cells of the two readings
	// included. The knock may have begun on any of them, so none of them, and
	// no cell beside one, is given timing back.
	between := make([][]bool, rows)
	for r := range between {
		between[r] = make([]bool, cols)
	}

	// filled returns a channel that holds at least one reading. A column that
	// is in the file but empty says as little as a column that is not there.
	filled := func(v []float64) []float64 {
		for _, x := range v {
			if !nan(x) {
				return v
			}
		}
		return nil
	}
	side := sideRows{kept: "knock retard, fine knock learning or the ignition advance multiplier"}
	defer func() { side.report(p, opt.Advance) }()
	hold := make(map[[2]int]string)
	blocked := make(map[[2]int]string)
	heldReasons := make(map[string]int)
	var unplaced string
	// high and unplacedHigh: see Boost. From wideOnlyRPM on only a wideband
	// counts whatever the settings.
	high := reachesHigh(base.Y)
	var unplacedHigh string
	fingerprint := WidebandTuneFingerprint(cal)
	for sourceIndex, full := range logs {
		if opt.Advance {
			full = full.QualifiedWideband(fingerprint)
		}
		// Rows that hold no engine channel are set aside, unless they hold
		// a knock reading. Retard on a row is retard the ECU held, whatever
		// else the row lacks: such a row goes through the loop below, where
		// it counts as a row that cannot be placed.
		l, sourceRows := side.engine(p, full, logdata.Knock, logdata.FineKnock, logdata.IAM)
		signals := newProtectionSignals(cal, l)
		var wide []float64
		if opt.Advance {
			var why string
			wide, why = protectionReadings(cal, full, sourceRows)
			if why != "" {
				unplaced = why
			}
		}
		rpm, load := filled(l.Get(logdata.RPM)), filled(l.Get(logdata.Load))
		kn, fine, iam := filled(l.Get(logdata.Knock)), filled(l.Get(logdata.FineKnock)), filled(l.EvidenceIAM())
		ect, iat := filled(l.Get(logdata.ECT)), l.Get(logdata.IAT)
		if rpm == nil || load == nil {
			skipped = append(skipped, l.Name)
			p.find(Warn, "Log skipped", "%s holds no reading of engine speed or load (or of mass airflow to derive it), so its samples cannot be placed on the spark maps.", l.Name)
			continue
		}
		if kn == nil && fine == nil {
			skipped = append(skipped, l.Name)
			if l.Get(logdata.Knock) != nil || l.Get(logdata.FineKnock) != nil {
				emptyCol++
				p.find(Warn, "Log skipped", "%s has a column for knock retard or fine knock learning, but it holds no reading on any row.", l.Name)
			} else {
				p.find(Warn, "Log skipped", "%s holds no reading of knock retard or of fine knock learning.", l.Name)
			}
			continue
		}
		usedLogs++
		if kn == nil {
			noKnock++
		}
		if iam == nil {
			if est := filled(l.Get(logdata.IAM)); est != nil {
				unscaled = append(unscaled, l.Name)
				for _, v := range est {
					if !nan(v) {
						estLow, estHigh = math.Min(estLow, v), math.Max(estHigh, v)
					}
				}
			} else {
				noIAM++
			}
		}
		if fine == nil {
			noFine++
		}
		if ect == nil {
			noECT++
		}
		if l.TimeEstimated {
			estimated = append(estimated, l.Name)
		}
		pr := prepare(l, 1e9, 1e9)
		// rowsPlaced counts the rows that can be placed on the spark map,
		// rowsKnock those of them with a knock retard reading (understood or
		// not), rowsAbove those whose reading is above zero.
		rowsPlaced, rowsKnock, rowsAbove, maxAbove := 0, 0, 0, 0.0
		// rowsNoPlace counts the rows without a reading of engine speed or
		// load, rowsBlind those of them on which the knock retard or the
		// fine knock learning reads below zero.
		rowsNoPlace, rowsBlind, deepestBlind := 0, 0, 0.0
		lateHere := false // an event of this log whose retard was already in place
		// The last knock reading that was understood, its row, the cell the
		// engine ran nearest to there, and whether the recording paused
		// since. A knock event is a step back from that reading, also when
		// rows without a reading, rows that cannot be placed, a reading that
		// is not understood or a pause lie in between. A reading with nothing
		// fresh before it is compared with zero, and so is the first reading
		// of a new recording in the same file: how long lies between the two
		// is not known.
		lastK, lastAt, paused := math.NaN(), -1, false
		var lastNear grid.Cell
		var lastSpot spot
		var lastCells []grid.Cell
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			if l.Gap[i] {
				paused = true
			}
			if l.Restarts(i) {
				lastK, lastAt = math.NaN(), -1
			}
			if !nan(rpm[i]) && rpm[i] < 400 {
				// The engine was not running. A load worked out from the
				// airflow and the engine speed has no value on such a row;
				// nothing is missing on it.
				p.Samples.reject("engine not running or no reading")
				continue
			}
			// The multiplier is one value for the whole engine and needs no
			// place on the map: it is read on every row on which the engine
			// may have been running.
			im := math.NaN()
			if iam != nil && !nan(iam[i]) {
				im = iam[i]
				minIAM = math.Min(minIAM, im)
			}
			if nan(rpm[i], load[i]) {
				// The engine may have been running, and knocking: where is
				// not known. Retard on such a row is retard on a cell that
				// cannot be named.
				rowsNoPlace++
				if opt.Advance {
					if strict, low := signals.rowHold(i, at(wide, i), opt.NarrowbandBelow5000); low != "" {
						unplaced = low
					} else if strict != "" {
						unplacedHigh = strict
					}
				}
				held := 0.0
				if kn != nil && !nan(kn[i]) {
					held += math.Min(0, kn[i])
				}
				if fine != nil && !nan(fine[i]) {
					held += math.Min(0, fine[i])
				}
				if held < 0 {
					rowsBlind++
					deepestBlind = math.Min(deepestBlind, held)
				}
				p.Samples.reject("engine not running or no reading")
				continue
			}
			cells, posR, posC, err := grid.Weights2(base.Y, base.X, rpm[i], load[i])
			if err != nil {
				p.Samples.reject("outside the spark map")
				continue
			}
			rowsPlaced++
			if opt.Advance {
				if strict, low := signals.rowHold(i, at(wide, i), opt.NarrowbandBelow5000); strict != "" {
					for _, cell := range cells {
						why := low
						if high[cell.Row] {
							why = strict
						}
						if cell.Weight > 0 && why != "" {
							hold[[2]int{cell.Row, cell.Col}] = why
						}
					}
				}
			}
			near := nearestCell(cells)
			here := spotOf(base, posR, posC, rpm[i], load[i])
			// A reading above zero is not knock retard as this module
			// understands it: retard is zero or negative. It is neither
			// knock nor knock-free running.
			kOK := kn != nil && !nan(kn[i])
			up := kOK && kn[i] > knockAboveZero
			prevK, prevAt, prevNear, prevSpot, prevCells, prevPaused := lastK, lastAt, lastNear, lastSpot, lastCells, paused
			switch {
			case up:
				rowsKnock++
				rowsAbove++
				maxAbove = math.Max(maxAbove, kn[i])
				kOK = false
			case kOK:
				rowsKnock++
				lastK, lastAt, lastNear, lastSpot, lastCells, paused = math.Min(0, kn[i]), i, near, here, cells, false
			}
			k := 0.0
			if kOK {
				k = math.Min(0, kn[i])
			}
			fOK := fine != nil && !nan(fine[i])
			f := 0.0
			if fOK {
				f = fine[i]
			}
			// A multiplier that was not read (im is then no number) is not
			// a multiplier of 1.
			if !kOK && !fOK {
				// Nothing on this row says anything about knock.
				if up {
					p.Samples.reject("knock reading above zero")
				} else {
					p.Samples.reject("no knock reading on the row")
				}
				continue
			}
			p.Samples.Used++
			if hasMax && maxRet < 0 && kOK && k <= maxRet+0.05 {
				hitLimit++
			}
			warm := ect != nil && !nan(ect[i]) && ect[i] >= opt.MinECT
			total := k + math.Min(0, f)
			for _, c := range cells {
				secs[c.Row][c.Col] += pr.dt[i] * c.Weight
				corr[c.Row][c.Col].Add(total, c.Weight)
				if total < minCorr[c.Row][c.Col] {
					minCorr[c.Row][c.Col] = total
				}
				if fOK {
					fineAcc[c.Row][c.Col].Add(f, c.Weight)
					fineSecs[c.Row][c.Col] += pr.dt[i] * c.Weight
				}
			}
			// Knock-free running counts for the cell the engine ran nearest
			// to, and only on a row that shows all of it: no feedback
			// retard, no learned retard, the multiplier at its maximum and
			// a warm engine. A reading that is missing shows nothing.
			if warm && kOK && k == 0 && fOK && f >= 0 && im >= 0.999 {
				clean[near.Row][near.Col] += pr.dt[i]
			}
			// A knock event: the feedback retard stepped further back than
			// the reading before it, or is in place with no fresh reading
			// before it.
			if !kOK {
				continue
			}
			before, age := 0.0, math.Inf(1)
			if prevAt >= 0 {
				age = l.Time[i] - l.Time[prevAt]
			}
			if age <= knockMemory {
				before = prevK
			}
			if drop := before - k; drop >= 0.25 {
				// The reading before this one is fresh when it is at most
				// knockNear old and the recording did not pause in between.
				// The knock then happened between the two readings, and the
				// event is placed midway between them, as long as the two
				// lie no more than one row and one column of the spark map
				// apart. Otherwise it is placed where the retard was read.
				// It was in effect there; where it began the log does not
				// say. It may have been any cell between the two readings:
				// those are marked, so that none of them is given timing
				// back, whatever the event itself is used for.
				late := prevPaused || age > knockNear
				far, midway := false, false
				er, el := rpm[i], load[i]
				switch {
				case late:
				case nextTo(prevSpot, here):
					midway = true
					er, el = (rpm[i]+rpm[prevAt])/2, (load[i]+load[prevAt])/2
				default:
					far = true
					apart++
					for r := min(prevNear.Row, near.Row); r <= max(prevNear.Row, near.Row); r++ {
						for c := min(prevNear.Col, near.Col); c <= max(prevNear.Col, near.Col); c++ {
							between[r][c] = true
						}
					}
				}
				depth := math.Abs(k + math.Min(0, f))
				ev := KnockEvent{SourceIndex: sourceIndex, Log: l.Name, Time: l.Time[i], RPM: er, Load: el, Depth: depth, IAM: im, IAT: at(iat, i), InPlace: late, Apart: far}
				if late {
					inPlace++
					lateHere = true
				}
				events = append(events, ev)
				// Light load is judged by the load at which the retard
				// was read, wherever the event is placed.
				if load[i] < opt.MinLoad {
					lowLoadEvents++
					continue
				}
				ecells, _, _, err := grid.Weights2(base.Y, base.X, er, el)
				if err != nil {
					continue
				}
				for _, c := range ecells {
					// Half way between two readings can lie, with a share
					// of up to a quarter, on a cell that neither of the two
					// lay on: from one breakpoint to the next one up and
					// across, half way is the middle of four cells. No
					// timing is taken out of a cell on such grounds, since
					// the log holds no row that says the engine ran there.
					// The cell with the largest share half way is always
					// one that a reading lay on.
					if midway && !onCell(cells, c) && !onCell(prevCells, c) {
						continue
					}
					evW[c.Row][c.Col] += c.Weight
					if nan(im) {
						iamUnknown[c.Row][c.Col] += c.Weight
					} else {
						iamAtEv[c.Row][c.Col] += im * c.Weight
						iamW[c.Row][c.Col] += c.Weight
					}
					if c.Weight < 0.15 {
						continue
					}
					count[c.Row][c.Col]++
					// A cell that contributes only part of the looked-up
					// timing gets a proportionate share of the correction.
					if n := depth * math.Min(1, c.Weight/0.25); n > need[c.Row][c.Col] {
						need[c.Row][c.Col] = n
					}
				}
			}
		}
		if rowsAbove > 0 {
			above = append(above, l.Name)
			p.find(Warn, "Knock readings above zero", "In %s the knock retard column is above zero in %d of %d rows, up to %+.1f°. Knock retard is zero or negative, so either this column is something else or it counts the other way. Those readings were left out: they do not count as knock, and they do not count as knock-free running either. If the engine knocked on those rows, this analysis cannot see it.", l.Name, rowsAbove, rowsPlaced, maxAbove)
		}
		if kn != nil && rowsPlaced > 0 && float64(rowsKnock) < 0.9*float64(rowsPlaced) {
			sparse = append(sparse, l.Name)
			p.find(Warn, "Knock retard missing on many rows", "In %s only %d of %d rows hold a knock retard reading. Knock between two readings can go unseen, and a row without a reading does not count as knock-free running.", l.Name, rowsKnock, rowsPlaced)
		}
		// Rows on which the engine was not running do not count here: they
		// hold a reading, and nothing is missing on them.
		if rowsNoPlace*10 > rowsNoPlace+rowsPlaced {
			thin = append(thin, l.Name)
			p.find(Warn, "Engine speed or load missing on many rows", "In %s %d row(s) hold no reading of engine speed or of load, against %d that hold both. A row without them cannot be placed on the spark maps: knock on it cannot be acted on, and it does not count as knock-free running.", l.Name, rowsNoPlace, rowsPlaced)
		}
		if lateHere {
			adrift = append(adrift, l.Name)
		}
		if rowsBlind > 0 {
			blind = append(blind, l.Name)
			p.find(Warn, "Knock retard on rows that cannot be placed", "In %s the knock retard or the fine knock learning reads below zero, down to %.1f°, on %d row(s) that hold no engine speed or no load. The ECU was holding timing back there, and the log does not say on which cells: no timing is taken out for it.", l.Name, deepestBlind, rowsBlind)
		}
	}
	if usedLogs == 0 {
		if emptyCol > 0 && emptyCol == len(skipped) {
			return nil, fmt.Errorf("none of the logs holds a single reading of knock retard or of fine knock learning; in %d of them the column is there but empty. Without a reading there is no telling knock from quiet running, so nothing is suggested", emptyCol)
		}
		return nil, fmt.Errorf("none of the logs has the channels this module needs (engine speed, load, and knock retard or fine knock learning)")
	}

	// Decide the change for each cell.
	delta := mk() // ° change to total timing (negative = retard)
	why := make([][]string, rows)
	for r := range why {
		why[r] = make([]string, cols)
	}
	isolated, zeroed := 0, 0
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			n := need[r][c]
			fm := fineAcc[r][c].Mean()
			switch {
			case count[r][c] >= opt.MinEvents && n > 0:
				why[r][c] = fmt.Sprintf("%d knock events here; the ECU pulled up to %.1f°", count[r][c], n)
			case count[r][c] >= 1 && n >= opt.DeepEvent:
				why[r][c] = fmt.Sprintf("one knock event with %.1f° of correction", n)
			case !math.IsNaN(fm) && fm <= -0.5 && fineSecs[r][c] >= 1:
				n = -fm
				why[r][c] = fmt.Sprintf("the ECU has learned %.1f° of retard for this zone", n)
			default:
				if count[r][c] > 0 {
					isolated++
				}
				continue
			}
			ret := math.Ceil(n/opt.Step-1e-9)*opt.Step + opt.Margin
			if ret > opt.MaxChange {
				ret = opt.MaxChange
				why[r][c] += fmt.Sprintf("; limited to %.1f° per pass", opt.MaxChange)
			}
			if ret <= 0 {
				zeroed++ // a limit of zero per pass: knock here, nothing removed
				continue
			}
			delta[r][c] = -ret
		}
	}

	// Optional: restore timing towards the reference where nothing knocked.
	restored := 0
	// Cells that would get timing back and are held: how much they would
	// get, what asked for it and what speaks against it. heldLimit counts
	// those held by a reading that shows the engine at a limit on the cell,
	// or by one that is missing there, heldKnock those held by knock on the
	// cell or next to it, and heldOnly those that only the readings on the
	// rows of the cell hold (protection_evidence.go); the findings "Timing
	// restoration held" name their reasons.
	heldAdv := mk()
	heldWhy := make([][][]Against, rows)
	for r := range heldWhy {
		heldWhy[r] = make([][]Against, cols)
	}
	var heldLimit heldBy
	heldKnock, heldOnly := 0, 0
	if opt.Advance {
		// What the logs and the tune hold against more timing, cell by
		// cell: the same rows, read the same way, as for the other
		// analyses.
		watch := DefaultBoostOptions().watch()
		watch.narrowLow = opt.NarrowbandBelow5000
		ag := gather(cal, logs, watch)
		ag.mixture(cal, logs)
		speaks := ag.onCells(base.Y, base.X)
		switch {
		case ref == nil || !ref.Has(model.SparkBase, model.SparkLearned):
			p.find(Warn, "Nothing restored", "Restoring timing needs a reference tune to restore towards; none is loaded.")
		case ag.learningOff:
			p.find(Warn, "Nothing restored", "Timing is not restored on a tune that has fuel and spark learning switched off. By the vendor's description of that switch it disables knock protection as well, so the ECU would not answer knock on the timing that was given back; see \"Knock learning is switched off\".")
		case noIAM > 0 || len(unscaled) > 0 || minIAM < 0.999:
			p.find(Warn, "Nothing restored", "Timing is only restored when every log shows the ignition advance multiplier at its maximum throughout; that is not the case here.")
		case len(skipped) > 0:
			p.find(Warn, "Nothing restored", "Timing is not restored while a ticked log could not be used at all (%s; see \"Log skipped\"). A log without engine speed or load cannot be placed on the spark maps, and one without a knock reading does not say whether the engine knocked. Either way, that drive may have knocked on a cell the other logs show as quiet.", nameList(skipped, 4))
		case len(blind) > 0:
			p.find(Warn, "Nothing restored", "Timing is not restored while a log shows retard on rows that cannot be placed on the spark maps (%s; see \"Knock retard on rows that cannot be placed\"): the ECU was holding timing back, and it may have been on a cell the logs show as quiet elsewhere.", nameList(blind, 4))
		case len(adrift) > 0:
			p.find(Warn, "Nothing restored", "Timing is not restored while a log shows knock retard that was already in place when it was first read (%s; see \"Knock events\"). Where that knock began is not in the log, so it may have been on a cell the logs show as quiet.", nameList(adrift, 4))
		case len(thin) > 0:
			p.find(Warn, "Nothing restored", "Timing is not restored while more than one row in ten of a log holds no engine speed or no load (%s; see \"Engine speed or load missing on many rows\"): where the engine was on those rows is not known, and it may have knocked on a cell the logs show as quiet elsewhere.", nameList(thin, 4))
		case noKnock > 0:
			p.find(Warn, "Nothing restored", "Timing is only restored when every log holds the knock retard channel; %d log(s) hold the fine knock learning only. Knock that the ECU answered with feedback retard cannot be seen in those.", noKnock)
		case noFine > 0:
			p.find(Warn, "Nothing restored", "Timing is only restored when every log holds the fine knock learning channel. Without it, a zone for which the ECU has already memorised retard looks like knock-free running, because the feedback retard stays at zero there. %d log(s) lack it.", noFine)
		case noECT > 0:
			p.find(Warn, "Nothing restored", "Timing is only restored from running on a warm engine, and %d log(s) hold no coolant temperature to tell. A cold engine knocks less, so quiet running on it says little.", noECT)
		case len(above) > 0:
			p.find(Warn, "Nothing restored", "Timing is not restored while a log holds knock readings above zero (%s): what that column means there is not understood.", nameList(above, 4))
		case len(sparse) > 0:
			p.find(Warn, "Nothing restored", "Timing is not restored while a log holds a knock reading on fewer than nine rows in ten (%s): knock between two readings can go unseen.", nameList(sparse, 4))
		case len(estimated) > 0:
			p.find(Warn, "Nothing restored", "Timing is only restored on the strength of how long the engine ran on a cell without knock, and in %s the times of the rows are estimates: the time column is missing, its units are uncertain, the clock cannot be read, or its resolution is coarser than the logging rate (see the notes on the log). Record the clock units and a timestamp that changes on every row.", nameList(estimated, 4))
		case !sameAxes(ref.Table(model.SparkBase), base) || !sameAxes(ref.Table(model.SparkLearned), learned):
			// "No further than the reference" is a cell-by-cell limit. With
			// other breakpoints a cell of the reference is another engine
			// speed and load than the same cell of this tune.
			p.find(Warn, "Nothing restored", "The reference has other breakpoints on the spark map axes than the current tune, so a cell of the reference does not stand for the same engine speed and load as the same cell of this tune. Timing is only restored towards a reference with the same axes.")
		default:
			rb, rl := ref.Table(model.SparkBase), ref.Table(model.SparkLearned)
			for r := 0; r < rows; r++ {
				for c := 0; c < cols; c++ {
					if delta[r][c] != 0 || clean[r][c] < opt.AdvanceTime {
						continue
					}
					room := (rb.Z[r][c] + rl.Z[r][c]) - (base.Z[r][c] + learned.Z[r][c])
					if room < 0.05 {
						continue
					}
					give := math.Min(opt.AdvanceStep, math.Floor(room*10+1e-9)/10)
					reason := fmt.Sprintf("%.0f s of knock-free running nearest to this cell and the current tune is %.1f° below the reference", clean[r][c], room)
					quiet := true
					for dr := -1; dr <= 1 && quiet; dr++ {
						for dc := -1; dc <= 1; dc++ {
							rr, cc := r+dr, c+dc
							if rr < 0 || rr >= rows || cc < 0 || cc >= cols {
								continue
							}
							// A neighbour that knocked, shows retard or loses
							// timing rules the cell out, and so does one on
							// which a knock step may have begun. A neighbour
							// that is restored on its own evidence does not:
							// counting it would let the cell that comes first
							// in the map shut out the one beside it.
							if evW[rr][cc] > 0 || minCorr[rr][cc] < 0 || delta[rr][cc] < 0 || between[rr][cc] {
								quiet = false
								break
							}
						}
					}
					if !quiet {
						heldAdv[r][c], why[r][c] = give, reason
						heldWhy[r][c] = []Against{{What: "knock, knock retard or timing that is taken out, on this cell or on one next to it (see the knock events and the evidence of the cells around it)"}}
						heldKnock++
						continue
					}
					// More timing is more cylinder pressure. A lean mixture
					// under load, boost above its target or close to the
					// fuel cut on this cell holds it, and so does a row on
					// it that cannot rule these out.
					against := ag.held(moreTiming, speaks[r][c])
					bySigns := len(against) > 0
					// The second half of the rule (protection_evidence.go):
					// every row the cell has a share in must hold clean
					// readings of knock, learning, mixture and pressure with
					// their targets. A cell is held when either half holds
					// it.
					cell := [2]int{r, c}
					veto := hold[cell]
					if unplaced != "" {
						veto = "a running row with unplaced protection evidence (" + unplaced + ")"
					} else if veto == "" && high[r] && unplacedHigh != "" {
						veto = "a running row with unplaced protection evidence (" + unplacedHigh + ")"
					}
					if veto != "" {
						blocked[cell] = veto
						heldReasons[veto]++
						against = append(against, Against{What: veto})
					}
					if len(against) > 0 {
						heldAdv[r][c], why[r][c] = give, reason
						heldWhy[r][c] = against
						if bySigns {
							heldLimit.count(moreTiming, speaks[r][c])
						} else {
							heldOnly++
						}
						continue
					}
					delta[r][c] = give
					why[r][c] = reason + narrowNote(speaks[r][c])
					restored++
				}
			}
		}
	}

	for _, reason := range sortedKeys(heldReasons) {
		p.find(Warn, "Timing restoration held", "The analysis withheld restoration on %d cell(s) (%s).", heldReasons[reason], reason)
	}

	// Turn the timing changes into map changes.
	bm := &MapChange{MapID: model.SparkBase, Quantity: "knock correction, ° (negative = retard)", Evidence: make([][]Evidence, rows)}
	lm := &MapChange{MapID: model.SparkLearned, Quantity: bm.Quantity, Evidence: bm.Evidence}
	for r := 0; r < rows; r++ {
		bm.Evidence[r] = make([]Evidence, cols)
		for c := 0; c < cols; c++ {
			ev := Evidence{Weight: secs[r][c] * 10, Seconds: secs[r][c], Events: evW[r][c], Hold: blocked[[2]int{r, c}]}
			if corr[r][c].W > 0 {
				ev.Mean, ev.Std, ev.Min, ev.Max = corr[r][c].Mean(), corr[r][c].Std(), corr[r][c].Min, corr[r][c].Max
			}
			bm.Evidence[r][c] = ev
		}
	}
	bMin, _ := cal.Defs.Map(model.SparkBase).Bounds()
	var refB, refL *model.Table
	if ref != nil {
		refB, refL = ref.Table(model.SparkBase), ref.Table(model.SparkLearned)
	}
	// retarded and worst count what the cells do, not what was wanted: with
	// the learned map as the only target, a cell can give up less than the
	// knock called for, or nothing. unmet counts the cells that give up
	// nothing because the learned map holds none, atFloor those whose base
	// map is already at the lowest value it can hold.
	retarded, shortfall, unmet, atFloor := 0, 0, 0, 0
	worst, mostRestored := 0.0, 0.0
	// giveBack restores d degrees on a cell: the base map first, then the
	// learned map, each no further than the reference.
	giveBack := func(r, c int, d float64) (nb, nl float64) {
		ob, ol := base.Z[r][c], learned.Z[r][c]
		nb, nl = ob, ol
		left := d
		if refB != nil && refB.Z[r][c] > ob {
			give := math.Min(left, refB.Z[r][c]-ob)
			nb, left = roundStep(ob+give, 0.1), left-give
		}
		if left > 1e-9 && refL != nil && refL.Z[r][c] > ol {
			give := math.Min(left, refL.Z[r][c]-ol)
			nl = roundStep(ol+give, 0.1)
		}
		return nb, nl
	}
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			d := delta[r][c]
			ob, ol := base.Z[r][c], learned.Z[r][c]
			if d == 0 {
				// A cell that would have got timing back and is held: what
				// it would have been given, for the list of held changes.
				if h := heldAdv[r][c]; h > 0 {
					nb, nl := giveBack(r, c, h)
					if math.Abs(nb-ob) > 1e-6 {
						bm.Held = append(bm.Held, HeldChange{Row: r, Col: c, Old: ob, Wanted: nb, Reason: why[r][c], Why: heldWhy[r][c]})
					}
					if math.Abs(nl-ol) > 1e-6 {
						lm.Held = append(lm.Held, HeldChange{Row: r, Col: c, Old: ol, Wanted: nl, Reason: why[r][c], Why: heldWhy[r][c]})
					}
				}
				continue
			}
			nb, nl := ob, ol
			if d < 0 {
				target := opt.Target
				if target == "" || target == "auto" {
					// With the IAM down, only the base map still supplies the
					// timing that knocked.
					target = "learned"
					if (iamW[r][c] > 0 && iamAtEv[r][c]/iamW[r][c] < 0.95) || iamUnknown[r][c] > 0 {
						// Also when the multiplier was not read at an
						// event: timing taken from the base map is gone
						// whatever the multiplier was.
						target = "base"
					}
				}
				left := -d
				if target == "learned" {
					take := math.Min(left, math.Max(0, ol))
					nl, left = roundStep(ol-take, 0.1), left-take
					if opt.Target == "learned" && left > 1e-9 {
						shortfall++
						left = 0
					}
				}
				if left > 1e-9 {
					nb = roundStep(math.Max(bMin, ob-left), 0.1)
				}
				done := (ob - nb) + (ol - nl)
				learnedOnly := opt.Target == "learned"
				switch {
				case done < 0.05 && learnedOnly:
					unmet++
				case done < 0.05:
					atFloor++
				case done < -d-0.05:
					retarded++
					worst = math.Max(worst, done)
					if learnedOnly {
						why[r][c] += fmt.Sprintf("; %.1f° is all the learned-advance map holds to give here", done)
					} else {
						why[r][c] += fmt.Sprintf("; %.1f° is all that can be taken out here, the base map is then at the lowest value it can hold", done)
					}
				default:
					retarded++
					worst = math.Max(worst, done)
				}
			} else {
				// Restore in the reverse order: base first, then learned,
				// each no further than the reference.
				nb, nl = giveBack(r, c, d)
				mostRestored = math.Max(mostRestored, (nb-ob)+(nl-ol))
			}
			// Rounding to a tenth can leave a value a hair away from the old
			// one; that is no change.
			if math.Abs(nb-ob) > 1e-6 {
				bm.Cells = append(bm.Cells, CellChange{Row: r, Col: c, Old: ob, New: nb, Reason: why[r][c]})
			}
			if math.Abs(nl-ol) > 1e-6 {
				lm.Cells = append(lm.Cells, CellChange{Row: r, Col: c, Old: ol, New: nl, Reason: why[r][c]})
			}
		}
	}
	p.Maps = []*MapChange{bm} // always present: it carries the evidence grid
	if len(lm.Cells) > 0 || len(lm.Held) > 0 {
		p.Maps = append(p.Maps, lm)
	}

	// Keep the variant maps (map set B, traction control) in step where they
	// were identical.
	if opt.MirrorB {
		// Timing taken out is repeated as it is. Timing restored is
		// repeated no further than the reference holds in the variant map
		// itself: "never past the reference" holds for every map.
		noFurther := func(id string, r, c int, old, nv float64) float64 {
			if nv <= old {
				return nv
			}
			var rt *model.Table
			if ref != nil {
				rt = ref.Table(id)
			}
			if rt == nil || !sameAxes(rt, cal.Table(id)) {
				return old
			}
			return math.Min(nv, math.Max(old, rt.Z[r][c]))
		}
		differs, held := mirror(p, cal, bm, noFurther)
		if len(lm.Cells) > 0 {
			d, h := mirror(p, cal, lm, noFurther)
			differs, held = differs+d, held+h
		}
		if held > 0 {
			p.find(Info, "Restored timing not repeated in full", "%d restored cell(s) were not repeated, or not in full, in a variant map (map set B or the traction-control spark map), because the reference holds less timing there than in the main map.", held)
		}
		if differs > 0 {
			p.find(Info, "Variant maps differ", "%d of the changed cells hold a different value in a variant map (map set B or the traction-control spark map), so they were not repeated there. Those variants are only used when the calibration is configured to use them; review them separately.", differs)
		}
	}

	// Findings.
	sort.Slice(events, func(i, j int) bool { return events[i].Depth > events[j].Depth })
	if cal.Table("learning_enable") != nil && !cal.Flag("learning_enable") {
		p.find(Danger, "Knock learning is switched off", "The tune has fuel and spark learning disabled. The vendor's description of that switch says it also disables knock protection. Do not run boost like this.")
	}
	if heldLimit.adverse > 0 {
		limits := heldLimit.only(func(s sign) bool { return !s.missing() })
		p.find(Warn, "Timing not restored where the engine was at a limit", "%d cell(s) ran without knock for long enough and are below the reference, and get no timing back: %s. More timing is more cylinder pressure, which an engine that runs lean or is over its boost target can do without. The cells are listed with the map as held changes, each with the log and the time of the reading that holds it. Find the cause first.", heldLimit.adverse, limits.parts("on the cell"))
	}
	if heldLimit.missing > 0 {
		missing := heldLimit.only(sign.missing)
		p.find(Warn, "Timing not restored where a reading was missing", "%d cell(s) ran without knock for long enough and are below the reference, and get no timing back: %s. Timing is given back only on a cell where every row of the logs can rule out knock, a lean mixture and boost above its target: a knock retard reading, a reading of the mixture (a wideband; on a cell the ECU reads below 5000 rpm the front oxygen sensor as well) and, with boost, the boost target the ECU logged. The cells are listed with the map as held changes.", heldLimit.missing, missing.parts(""))
	}
	if heldKnock > 0 {
		p.find(Info, "Timing not restored next to knock", "%d cell(s) ran without knock for long enough and are below the reference, and get no timing back, because the logs show knock, knock retard or timing that is taken out on the cell itself or on one next to it. They are listed with the map as held changes.", heldKnock)
	}
	if minIAM < 0.999 {
		p.find(Danger, "Ignition advance multiplier dropped", "The IAM was as low as %.2f in these logs. The ECU lowers it after sustained knock and then runs less timing everywhere. Find the cause (fuel quality, heat, boost, a mechanical noise) before adding timing or boost anywhere.", minIAM)
	}
	if hitLimit > 0 {
		p.find(Danger, "Knock retard reached its limit", "The feedback retard sat at its limit of %.1f° in %d samples. The ECU had no further correction available there.", maxRet, hitLimit)
	}
	if len(events) > 0 {
		hot, hotN := 0.0, 0
		for _, e := range events {
			if !math.IsNaN(e.IAT) {
				hot += e.IAT
				hotN++
			}
		}
		w := events[0]
		sev := Warn
		if w.Depth >= 2*math.Abs(attack) && w.Load >= 1.2 {
			sev = Danger
		}
		late := ""
		if inPlace > 0 {
			late = fmt.Sprintf(" In %d of them the retard was already in place when it was first read (the start of a recording, a pause, or rows without a reading before it). Those are placed where the retard was read; where the knock began is not known, so no timing is restored while such an event is in the logs.", inPlace)
		}
		if apart > 0 {
			late += fmt.Sprintf(" In %d of them the reading before the step lay more than one row or one column of the spark map away (a quick change of load or engine speed, or a slow log). Those are placed where the retard was read. The knock may have begun on a cell between the two readings, so no timing is restored on those cells or on the ones next to them.", apart)
		}
		p.find(sev, "Knock events", "%d knock event(s) in the logs. The deepest left %.1f° of correction at %.0f rpm and %.2f g/rev (%s, %.1f s).%s", len(events), math.Abs(w.Depth), w.RPM, w.Load, w.Log, w.Time, late)
		if hotN > 0 && hot/float64(hotN) >= 50 {
			p.find(Info, "Hot intake air during knock", "Intake air averaged %.0f °C at the knock events. Heat soak makes an engine knock on timing it is otherwise happy with.", hot/float64(hotN))
		}
	} else if usedLogs > 0 {
		seen := "The feedback retard never stepped back in these logs, and none was in place where a recording begins."
		switch {
		case noKnock == usedLogs:
			seen = "None of these logs holds the knock retard channel, so knock events cannot be found in them. Only the fine knock learning was read."
		case len(above) > 0 || len(sparse) > 0 || noKnock > 0:
			seen = "No step back of the feedback retard was found in these logs. Rows without a knock reading, or with one above zero, were left out, so this covers less than the whole drive; see the warnings."
		case len(thin) > 0 || len(blind) > 0:
			seen = "No step back of the feedback retard was found in these logs on the rows that can be placed on the spark maps."
		}
		// Rows without engine speed or load are no part of "no knock":
		// they may hold a drive, and with retard on them they do.
		switch {
		case len(blind) > 0:
			seen += " On rows that hold no engine speed or no load the knock retard or the fine knock learning reads below zero: the ECU was holding timing back there, and where is not known; see \"Knock retard on rows that cannot be placed\"."
		case len(thin) > 0:
			seen += " More than one row in ten holds no engine speed or no load and was left out, so this covers less than the whole drive; see \"Engine speed or load missing on many rows\"."
		}
		if len(skipped) > 0 {
			// "These logs" are the ones that were read. A ticked log that
			// could not be used is no part of this, and the finding says so.
			seen = strings.Replace(seen, "in these logs", "in the logs that could be used", 1)
			seen = strings.Replace(seen, "None of these logs holds", "None of the logs that could be used holds", 1)
			seen += fmt.Sprintf(" That is said of %d log(s). Nothing is known about the drive in %s, which could not be used at all; see \"Log skipped\".", usedLogs, nameList(skipped, 4))
		}
		p.find(Info, "No knock events", "%s", seen)
	}
	if noKnock > 0 {
		p.find(Warn, "Knock retard not logged", "%d log(s) hold no knock retard reading; only the fine knock learning was read from them. Knock that the ECU answered with feedback retard cannot be seen in those logs. Log the knock retard.", noKnock)
	}
	if atFloor > 0 {
		p.find(Warn, "Base spark map at its lowest value", "%d cell(s) call for less timing, but the base spark map already holds the lowest value it can there, so nothing more is taken out.", atFloor)
	}
	if isolated > 0 {
		p.find(Info, "Isolated events left alone", "%d cell(s) saw a single shallow knock event. One-off events are common and are not acted on until they repeat (%d events on a cell, or one of %.1f° or more).", isolated, opt.MinEvents, opt.DeepEvent)
	}
	if lowLoadEvents > 0 {
		p.find(Info, "Light-load events ignored", "%d event(s) below %.2f g/rev were not acted on.", lowLoadEvents, opt.MinLoad)
	}
	if shortfall > 0 {
		p.find(Warn, "Not all timing could be removed", "%d cell(s) needed more retard than the learned-advance map holds; %d of them hold none at all there and stay as they are. Choose the automatic or base-map target to remove the rest.", shortfall, unmet)
	}
	if len(unscaled) > 0 {
		sev, drop := Warn, "It read the same on every row."
		if estLow < estHigh {
			sev, drop = Danger, fmt.Sprintf("Its readings are not all the same: shown as a fraction they run from %.2f to %.2f, so the ECU lowered the multiplier in these logs or was raising it again, whatever the scale. Find the cause before adding timing or boost.", estLow, estHigh)
		}
		p.find(sev, "Advance multiplier of unknown scale", "%s: the column for the ignition advance multiplier gives no unit the program knows (none with readings above 1, a count, or a raw value), so what its maximum is cannot be told. It is shown, it is not taken as proof that the multiplier was at its maximum, and nothing is restored. %s Log it as a fraction of 1, as projectLAMBDA does, or name the unit in the header.", nameList(unscaled, 4), drop)
	}
	if noIAM > 0 {
		p.find(Warn, "IAM not logged", "%d log(s) lack the ignition advance multiplier. Without it there is no telling whether the ECU had already pulled timing globally. Log it.", noIAM)
	}
	if noFine > 0 {
		p.find(Info, "Fine knock learning not logged", "%d log(s) lack the fine learning channel, so retard the ECU has already memorised is not counted, and no running in them counts as knock-free.", noFine)
	}
	if noECT > 0 {
		p.find(Info, "Coolant temperature not logged", "%d log(s) hold no coolant temperature, so no running in them counts as knock-free: a cold engine knocks less than a warm one.", noECT)
	}
	const maxList = 40
	if len(events) > maxList {
		p.Extra = map[string]any{"events": events[:maxList], "eventsTotal": len(events)}
	} else {
		p.Extra = map[string]any{"events": events, "eventsTotal": len(events)}
	}
	switch {
	case retarded > 0 && restored > 0:
		p.Summary = fmt.Sprintf("Timing would be reduced in %d cell(s) by up to %.1f° and restored towards the reference in %d cell(s).", retarded, worst, restored)
	case retarded > 0:
		p.Summary = fmt.Sprintf("Timing would be reduced in %d cell(s) by up to %.1f°.", retarded, worst)
	case restored > 0:
		p.Summary = fmt.Sprintf("No knock to act on. Timing would be restored towards the reference in %d cell(s) by up to %.1f°.", restored, mostRestored)
	case zeroed > 0:
		p.Summary = fmt.Sprintf("Knock calls for less timing on %d cell(s), but nothing is removed: the most timing removed per pass is set to zero.", zeroed)
	case unmet > 0:
		p.Summary = fmt.Sprintf("Knock calls for less timing on %d cell(s), but nothing is removed: the learned-advance map, which was chosen to give up the timing, holds none there.", unmet)
	case atFloor > 0:
		p.Summary = fmt.Sprintf("Knock calls for less timing on %d cell(s), but nothing is removed: the base spark map already holds the lowest value it can there.", atFloor)
	case len(events) > 0:
		p.Summary = "Knock events were logged but none repeated enough to act on."
	case len(above) > 0 || len(sparse) > 0 || noKnock > 0 || len(skipped) > 0 || len(thin) > 0 || len(blind) > 0:
		// Not "no knock activity": part of the drive could not be judged,
		// retard was read on rows that cannot be placed, or a ticked log
		// could not be used at all.
		var out []string
		if len(above) > 0 || len(sparse) > 0 || noKnock > 0 || len(thin) > 0 {
			out = append(out, "rows were left out")
		}
		if len(blind) > 0 {
			out = append(out, "knock retard was read on rows that cannot be placed")
		}
		if len(skipped) > 0 {
			out = append(out, fmt.Sprintf("%d ticked log(s) could not be used at all", len(skipped)))
		}
		gaps := out[0]
		if n := len(out); n > 1 {
			gaps = strings.Join(out[:n-1], ", ") + " and " + out[n-1]
		}
		p.Summary = "No knock found in the readings that could be used; " + gaps + ", see the warnings. No change suggested."
	case len(blocked) > 0:
		p.Summary = "No knock to act on, and no timing is restored."
	case minIAM < 0.999:
		// Not "no knock activity": a multiplier below its maximum is the
		// ECU's own record of knock before these rows.
		p.Summary = fmt.Sprintf("No knock event in these logs; no change suggested. The ignition advance multiplier read as low as %.2f: see \"Ignition advance multiplier dropped\".", minIAM)
	case len(unscaled) > 0 && estLow < estHigh:
		p.Summary = "No knock event in these logs; no change suggested. The ignition advance multiplier, whose scale is not known, did not read the same on every row: see \"Advance multiplier of unknown scale\"."
	default:
		p.Summary = "No knock activity; no change suggested."
	}
	if n := heldLimit.n + heldKnock + heldOnly; n > 0 {
		p.Summary += fmt.Sprintf(" %d cell(s) would have got timing back and are held: see the warnings and the held changes listed with the map.", n)
	}
	return p, nil
}

// knockAboveZero is the knock retard reading, in degrees, above which a
// sample is taken to be something other than knock retard. Retard is zero or
// negative; a little above zero is rounding.
const knockAboveZero = 0.25
