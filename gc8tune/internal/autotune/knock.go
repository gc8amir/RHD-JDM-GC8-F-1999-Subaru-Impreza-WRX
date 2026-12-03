package autotune

import (
	"fmt"
	"math"
	"sort"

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
}

// DefaultKnockOptions only ever removes timing. Changes are made in whole
// degrees: every value in the published base maps is a whole degree, so a
// whole-degree change is certain to survive the ECU's own resolution.
func DefaultKnockOptions() KnockOptions {
	return KnockOptions{MinEvents: 2, DeepEvent: 3.5, MaxChange: 3, Step: 1, Target: "auto", MirrorB: true, AdvanceStep: 1, AdvanceTime: 3, MinECT: 70}
}

// KnockEvent is one moment at which the ECU stepped its knock retard.
type KnockEvent struct {
	Log   string  `json:"log"`
	Time  float64 `json:"time"`
	RPM   float64 `json:"rpm"`
	Load  float64 `json:"load"`
	Depth float64 `json:"depth"` // ° of knock correction in effect after the step (positive number)
	IAM   float64 `json:"iam"`
	IAT   float64 `json:"iat"`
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
// the reference tune.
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
	corr := make([][]grid.Accumulator, rows)
	fineAcc := make([][]grid.Accumulator, rows)
	count := make([][]int, rows)
	for r := 0; r < rows; r++ {
		corr[r] = make([]grid.Accumulator, cols)
		fineAcc[r] = make([]grid.Accumulator, cols)
		count[r] = make([]int, cols)
	}
	var events []KnockEvent
	var usedLogs, noIAM, noFine int
	minIAM := 1.0
	hitLimit := 0
	lowLoadEvents := 0

	for _, l := range logs {
		rpm, load := l.Get(logdata.RPM), l.Get(logdata.Load)
		kn, fine, iam := l.Get(logdata.Knock), l.Get(logdata.FineKnock), l.Get(logdata.IAM)
		ect, iat := l.Get(logdata.ECT), l.Get(logdata.IAT)
		if rpm == nil || load == nil {
			p.find(Warn, "Log skipped", "%s lacks engine speed or load (or mass airflow to derive it), so its samples cannot be placed on the spark maps.", l.Name)
			continue
		}
		if kn == nil && fine == nil {
			p.find(Warn, "Log skipped", "%s has no knock retard or fine knock learning channel.", l.Name)
			continue
		}
		usedLogs++
		if iam == nil {
			noIAM++
		}
		if fine == nil {
			noFine++
		}
		pr := prepare(l, 1e9, 1e9)
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			if nan(rpm[i], load[i]) || rpm[i] < 400 {
				p.Samples.reject("engine not running or no reading")
				continue
			}
			k, f := 0.0, 0.0
			if kn != nil && !nan(kn[i]) {
				k = math.Min(0, kn[i])
			}
			if fine != nil && !nan(fine[i]) {
				f = fine[i]
			}
			im := 1.0
			if iam != nil && !nan(iam[i]) {
				im = iam[i]
				minIAM = math.Min(minIAM, im)
			}
			if hasMax && maxRet < 0 && k <= maxRet+0.05 {
				hitLimit++
			}
			cells, _, _, err := grid.Weights2(base.Y, base.X, rpm[i], load[i])
			if err != nil {
				p.Samples.reject("outside the spark map")
				continue
			}
			p.Samples.Used++
			warm := ect == nil || (!nan(ect[i]) && ect[i] >= opt.MinECT)
			total := k + math.Min(0, f)
			for _, c := range cells {
				secs[c.Row][c.Col] += pr.dt[i] * c.Weight
				corr[c.Row][c.Col].Add(total, c.Weight)
				if fine != nil {
					fineAcc[c.Row][c.Col].Add(f, c.Weight)
				}
				if total < minCorr[c.Row][c.Col] {
					minCorr[c.Row][c.Col] = total
				}
				if warm && k == 0 && f >= 0 && im >= 0.999 && kn != nil {
					clean[c.Row][c.Col] += pr.dt[i] * c.Weight
				}
			}
			// A knock event: the feedback retard stepped further back.
			if kn == nil || i == 0 || l.Gap[i] || nan(kn[i], kn[i-1]) {
				continue
			}
			if drop := kn[i-1] - kn[i]; drop >= 0.25 {
				// The knock happened between the two samples; place it midway.
				er, el := rpm[i], load[i]
				if !nan(rpm[i-1], load[i-1]) {
					er, el = (rpm[i]+rpm[i-1])/2, (load[i]+load[i-1])/2
				}
				depth := -(k + math.Min(0, f))
				ev := KnockEvent{Log: l.Name, Time: l.Time[i], RPM: er, Load: el, Depth: depth, IAM: im, IAT: at(iat, i)}
				events = append(events, ev)
				if el < opt.MinLoad {
					lowLoadEvents++
					continue
				}
				ecells, _, _, err := grid.Weights2(base.Y, base.X, er, el)
				if err != nil {
					continue
				}
				for _, c := range ecells {
					evW[c.Row][c.Col] += c.Weight
					iamAtEv[c.Row][c.Col] += im * c.Weight
					iamW[c.Row][c.Col] += c.Weight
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
	}
	if usedLogs == 0 {
		return nil, fmt.Errorf("none of the logs has the channels this module needs (engine speed, load and knock retard)")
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
			case !math.IsNaN(fm) && fm <= -0.5 && secs[r][c] >= 1:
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
	if opt.Advance {
		switch {
		case ref == nil || !ref.Has(model.SparkBase, model.SparkLearned):
			p.find(Warn, "Nothing restored", "Restoring timing needs a reference tune to restore towards; none is loaded.")
		case noIAM > 0 || minIAM < 0.999:
			p.find(Warn, "Nothing restored", "Timing is only restored when every log shows the ignition advance multiplier at its maximum throughout; that is not the case here.")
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
					quiet := true
					for dr := -1; dr <= 1 && quiet; dr++ {
						for dc := -1; dc <= 1; dc++ {
							rr, cc := r+dr, c+dc
							if rr < 0 || rr >= rows || cc < 0 || cc >= cols {
								continue
							}
							if evW[rr][cc] > 0 || minCorr[rr][cc] < 0 || delta[rr][cc] != 0 {
								quiet = false
								break
							}
						}
					}
					if !quiet {
						continue
					}
					room := (rb.Z[r][c] + rl.Z[r][c]) - (base.Z[r][c] + learned.Z[r][c])
					if room < 0.05 {
						continue
					}
					delta[r][c] = math.Min(opt.AdvanceStep, math.Floor(room*10+1e-9)/10)
					why[r][c] = fmt.Sprintf("%.0f s of knock-free running here and the current tune is %.1f° below the reference", clean[r][c], room)
					restored++
				}
			}
		}
	}

	// Turn the timing changes into map changes.
	bm := &MapChange{MapID: model.SparkBase, Quantity: "knock correction, ° (negative = retard)", Evidence: make([][]Evidence, rows)}
	lm := &MapChange{MapID: model.SparkLearned, Quantity: bm.Quantity, Evidence: bm.Evidence}
	for r := 0; r < rows; r++ {
		bm.Evidence[r] = make([]Evidence, cols)
		for c := 0; c < cols; c++ {
			ev := Evidence{Weight: secs[r][c] * 10, Seconds: secs[r][c], Events: evW[r][c]}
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
	retarded, shortfall := 0, 0
	worst := 0.0
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			d := delta[r][c]
			if d == 0 {
				continue
			}
			ob, ol := base.Z[r][c], learned.Z[r][c]
			nb, nl := ob, ol
			if d < 0 {
				target := opt.Target
				if target == "" || target == "auto" {
					// With the IAM down, only the base map still supplies the
					// timing that knocked.
					target = "learned"
					if iamW[r][c] > 0 && iamAtEv[r][c]/iamW[r][c] < 0.95 {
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
				retarded++
				worst = math.Max(worst, -d)
			} else {
				// Restore in the reverse order: base first, then learned,
				// each no further than the reference.
				left := d
				if refB != nil && refB.Z[r][c] > ob {
					give := math.Min(left, refB.Z[r][c]-ob)
					nb, left = roundStep(ob+give, 0.1), left-give
				}
				if left > 1e-9 && refL != nil && refL.Z[r][c] > ol {
					give := math.Min(left, refL.Z[r][c]-ol)
					nl = roundStep(ol+give, 0.1)
				}
			}
			if nb != ob {
				bm.Cells = append(bm.Cells, CellChange{Row: r, Col: c, Old: ob, New: nb, Reason: why[r][c]})
			}
			if nl != ol {
				lm.Cells = append(lm.Cells, CellChange{Row: r, Col: c, Old: ol, New: nl, Reason: why[r][c]})
			}
		}
	}
	p.Maps = []*MapChange{bm} // always present: it carries the evidence grid
	if len(lm.Cells) > 0 {
		p.Maps = append(p.Maps, lm)
	}

	// Keep the variant maps (map set B, traction control) in step where they
	// were identical.
	if opt.MirrorB {
		differs := mirror(p, cal, bm)
		if len(lm.Cells) > 0 {
			differs += mirror(p, cal, lm)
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
		p.find(sev, "Knock events", "%d knock event(s) in the logs. The deepest left %.1f° of correction at %.0f rpm and %.2f g/rev (%s, %.1f s).", len(events), w.Depth, w.RPM, w.Load, w.Log, w.Time)
		if hotN > 0 && hot/float64(hotN) >= 50 {
			p.find(Info, "Hot intake air during knock", "Intake air averaged %.0f °C at the knock events. Heat soak makes an engine knock on timing it is otherwise happy with.", hot/float64(hotN))
		}
	} else if usedLogs > 0 {
		p.find(Info, "No knock events", "The feedback retard never stepped back in these logs.")
	}
	if isolated > 0 {
		p.find(Info, "Isolated events left alone", "%d cell(s) saw a single shallow knock event. One-off events are common and are not acted on until they repeat (%d events on a cell, or one of %.1f° or more).", isolated, opt.MinEvents, opt.DeepEvent)
	}
	if lowLoadEvents > 0 {
		p.find(Info, "Light-load events ignored", "%d event(s) below %.2f g/rev were not acted on.", lowLoadEvents, opt.MinLoad)
	}
	if shortfall > 0 {
		p.find(Warn, "Not all timing could be removed", "%d cell(s) needed more retard than the learned-advance map holds. Choose the automatic or base-map target to remove the rest.", shortfall)
	}
	if noIAM > 0 {
		p.find(Warn, "IAM not logged", "%d log(s) lack the ignition advance multiplier. Without it there is no telling whether the ECU had already pulled timing globally. Log it.", noIAM)
	}
	if noFine > 0 {
		p.find(Info, "Fine knock learning not logged", "%d log(s) lack the fine learning channel, so retard the ECU has already memorised is not counted.", noFine)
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
		p.Summary = fmt.Sprintf("No knock to act on. Timing would be restored towards the reference in %d cell(s) by up to %.1f°.", restored, opt.AdvanceStep)
	case zeroed > 0:
		p.Summary = fmt.Sprintf("Knock calls for less timing on %d cell(s), but nothing is removed: the most timing removed per pass is set to zero.", zeroed)
	case len(events) > 0:
		p.Summary = "Knock events were logged but none repeated enough to act on."
	default:
		p.Summary = "No knock activity; no change suggested."
	}
	return p, nil
}
