package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// FuelOptions controls the fuelling check.
type FuelOptions struct {
	WidebandDelay float64 `json:"widebandDelay"` // s the wideband reads late
	MinWeight     float64 `json:"minWeight"`     // samples needed on a cell before it is judged
	Correct       bool    `json:"correct"`       // suggest changes to the fuel load compensation from wideband data
	AllowLeaner   bool    `json:"allowLeaner"`   // let a suggestion remove fuel (off: suggestions only add fuel)
	Deadband      float64 `json:"deadband"`      // % error below which a cell is left alone
	MaxChange     float64 `json:"maxChange"`     // % largest change to a cell in one pass
	Gain          float64 `json:"gain"`          // share of the measured error applied
	HighLoad      float64 `json:"highLoad"`      // g/rev above which the lean-under-load check applies
	RichVolts     float64 `json:"richVolts"`     // V the narrowband sensor should exceed in power mode
	DutyWarn      float64 `json:"dutyWarn"`      // % injector duty that is reported
}

// DefaultFuelOptions only reports; it suggests nothing unless asked.
func DefaultFuelOptions() FuelOptions {
	return FuelOptions{WidebandDelay: 0.15, MinWeight: 5, Deadband: 2, MaxChange: 4, Gain: 0.8, HighLoad: 1.2, RichVolts: 0.65, DutyWarn: 85}
}

// Fuel checks fuelling across engine speed and load and reports conditions
// that matter for engine safety: a lean mixture under load, injectors or the
// MAF sensor at their limit, trims that have run away.
//
// With the stock narrowband sensor the open-loop mixture cannot be measured,
// only checked for the sensor reading rich. With a wideband channel in the
// log, measured lambda is compared with the commanded target cell by cell,
// and (only when asked) a correction to the fuel load compensation map is
// suggested.
func Fuel(cal *model.Cal, logs []*logdata.Log, opt FuelOptions) (*Proposal, error) {
	lim := opt.limit()
	p := &Proposal{Module: "fuel", Title: "Fuelling check", Options: opt}
	lim.report(p)
	if err := cal.Need(model.FuelBase); err != nil {
		return nil, err
	}
	fb := cal.Table(model.FuelBase)
	if fb.X == nil || fb.Y == nil {
		return nil, fmt.Errorf("the fuel map axes are not usable")
	}
	rows, cols := len(fb.Y), len(fb.X)
	closed := make([][]grid.Accumulator, rows)
	open := make([][]grid.Accumulator, rows)
	secs := make([][]float64, rows)
	for r := 0; r < rows; r++ {
		closed[r] = make([]grid.Accumulator, cols)
		open[r] = make([]grid.Accumulator, cols)
		secs[r] = make([]float64, cols)
	}
	var usedLogs, wbLogs, nbLogs int
	var leanSecs, leanWorstV, leanRPM, leanLoad float64
	leanWorstV = math.Inf(1)
	var leanLog string
	var leanTime float64
	var dutyMax, dutyRPM, dutySecs float64
	var mafVMax, mafMaxSecs, capSecs, capRPM float64
	var trim grid.Accumulator
	var ectMax, iatMax, rpmMax float64
	var wbLean, wbLeanErr, wbLeanRPM, wbLeanLoad float64
	mafLimit, hasLimit := cal.Scalar(model.MAFLimit)

	for _, l := range logs {
		rpm, load, tps := l.Get(logdata.RPM), l.Get(logdata.Load), l.Get(logdata.TPS)
		if rpm == nil || load == nil {
			p.find(Warn, "Log skipped", "%s lacks engine speed or load.", l.Name)
			continue
		}
		usedLogs++
		stft, ltft := l.Get(logdata.STFT), l.Get(logdata.LTFT)
		lamT, o2 := l.Get(logdata.LambdaTarget), l.Get(logdata.O2Front)
		duty, volts, air := l.Get(logdata.InjDuty), l.Get(logdata.MAFVolts), l.Get(logdata.MAF)
		ect, iat := l.Get(logdata.ECT), l.Get(logdata.IAT)
		var lamM []float64
		if l.Has(logdata.Lambda) {
			lamM = l.Shifted(logdata.Lambda, opt.WidebandDelay)
			wbLogs++
		} else if o2 != nil {
			nbLogs++
		}
		pr := prepare(l, 15, 0.25)
		var act []bool
		if stft != nil {
			act = active(l, stft, 1.0, 0.2)
		}
		leanRun := 0.0
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			if l.Gap[i] {
				leanRun = 0
			}
			if nan(rpm[i], load[i]) || rpm[i] < 400 {
				p.Samples.reject("engine not running or no reading")
				continue
			}
			dt := pr.dt[i]
			rpmMax = math.Max(rpmMax, rpm[i])
			if v := at(ect, i); !nan(v) {
				ectMax = math.Max(ectMax, v)
			}
			if v := at(iat, i); !nan(v) {
				iatMax = math.Max(iatMax, v)
			}
			if v := at(duty, i); !nan(v) {
				if v > dutyMax {
					dutyMax, dutyRPM = v, rpm[i]
				}
				if v >= opt.DutyWarn {
					dutySecs += dt
				}
			}
			if v := at(volts, i); !nan(v) {
				mafVMax = math.Max(mafVMax, v)
			}
			if a := at(air, i); !nan(a) && hasLimit && mafLimit > 0 && a >= mafLimit-0.5 {
				mafMaxSecs += dt
			}
			if lim := cal.LoadCap(rpm[i]); !nan(lim) && load[i] >= lim-0.005 {
				capSecs += dt
				capRPM += rpm[i] * dt
			}
			// Open loop or closed loop?
			inPE, known := false, false
			if lamT != nil && !nan(lamT[i]) {
				inPE, known = lamT[i] < 0.995, true
			} else if tps != nil {
				switch cal.PE(rpm[i], load[i], tps[i]) {
				case model.PEOff:
					known = true
				case model.PEOn:
					inPE, known = true, true
				}
			}
			// Narrowband: in power mode under load the sensor must read rich.
			if lamM == nil && o2 != nil && !nan(o2[i]) && known && inPE && load[i] >= opt.HighLoad && pr.quiet[i] >= 0.3 {
				if o2[i] < opt.RichVolts {
					leanRun += dt
					if leanRun >= 0.3 {
						leanSecs += dt
						if o2[i] < leanWorstV {
							leanWorstV, leanRPM, leanLoad, leanLog, leanTime = o2[i], rpm[i], load[i], l.Name, l.Time[i]
						}
					}
				} else {
					leanRun = 0
				}
			} else {
				leanRun = 0
			}
			if !known {
				p.Samples.reject("cannot tell closed loop from power mode")
				continue
			}
			cells, _, _, err := grid.Weights2(fb.Y, fb.X, rpm[i], load[i])
			if err != nil {
				p.Samples.reject("outside the fuel map")
				continue
			}
			lt := 0.0
			if ltft != nil && !nan(ltft[i]) {
				lt = ltft[i]
			}
			var e float64
			var dst [][]grid.Accumulator
			switch {
			case inPE && lamM != nil && !nan(lamM[i], lamT[i]):
				if pr.quiet[i] < 0.3 {
					p.Samples.reject("transient")
					continue
				}
				e = ((lamM[i]/lamT[i])*(1+lt/100) - 1) * 100
				dst = open
				if raw := (lamM[i]/lamT[i] - 1) * 100; raw > 4 && load[i] >= opt.HighLoad {
					wbLean += dt
					if raw > wbLeanErr {
						wbLeanErr, wbLeanRPM, wbLeanLoad = raw, rpm[i], load[i]
					}
				}
			case inPE:
				p.Samples.reject("power mode (open loop), no wideband")
				continue
			case stft != nil && !nan(stft[i]) && act != nil && act[i] && pr.quiet[i] >= 0.5:
				e = ((1+stft[i]/100)*(1+lt/100) - 1) * 100
				dst = closed
				trim.Add(e, dt)
			default:
				p.Samples.reject("closed loop not settled")
				continue
			}
			if math.Abs(e) > 30 {
				p.Samples.reject("implausible reading")
				continue
			}
			p.Samples.Used++
			for _, c := range cells {
				dst[c.Row][c.Col].Add(e, c.Weight)
				secs[c.Row][c.Col] += dt * c.Weight
			}
		}
	}
	if usedLogs == 0 {
		return nil, fmt.Errorf("none of the logs has engine speed and load")
	}

	mc := &MapChange{MapID: model.FuelBase, Quantity: "fuelling error, % (positive = more fuel was needed)", Evidence: make([][]Evidence, rows)}
	lo, hi := cal.Defs.Map(model.FuelBase).Bounds()
	richer, leaner, skippedLean, wanted := 0, 0, 0, 0
	for r := 0; r < rows; r++ {
		mc.Evidence[r] = make([]Evidence, cols)
		for c := 0; c < cols; c++ {
			a, b := closed[r][c], open[r][c]
			w := a.W + b.W
			ev := Evidence{Weight: w, Seconds: secs[r][c]}
			if w > 0 {
				ev.Mean = (a.WX + b.WX) / w
				ev.Min, ev.Max = math.Inf(1), math.Inf(-1)
				var s2 float64
				for _, x := range []grid.Accumulator{a, b} {
					if x.W > 0 {
						ev.Min, ev.Max = math.Min(ev.Min, x.Min), math.Max(ev.Max, x.Max)
						d := x.Mean() - ev.Mean
						s2 += x.W * (x.Std()*x.Std() + d*d)
					}
				}
				ev.Std = math.Sqrt(s2 / w)
			}
			mc.Evidence[r][c] = ev
			// Suggestions come from wideband data in power mode only.
			if !opt.Correct || b.W < opt.MinWeight {
				continue
			}
			e := b.Mean()
			if math.Abs(e) < opt.Deadband {
				continue
			}
			if e < 0 && !opt.AllowLeaner {
				skippedLean++
				continue
			}
			wanted++
			d := e * opt.Gain
			reason := fmt.Sprintf("measured lambda was %+.1f %% away from the target over %.0f samples", e, b.W)
			if math.Abs(d) > opt.MaxChange {
				d = math.Copysign(opt.MaxChange, d)
				reason += fmt.Sprintf("; limited to %.0f %% per pass", opt.MaxChange)
			}
			old := fb.Z[r][c]
			nv := storable(cal.Defs.Map(model.FuelBase), grid.Clamp(old*(1+d/100), lo, hi))
			if nv == old {
				continue
			}
			if nv > old {
				richer++
			} else {
				leaner++
			}
			mc.Cells = append(mc.Cells, CellChange{Row: r, Col: c, Old: old, New: nv, Reason: reason})
		}
	}
	p.Maps = []*MapChange{mc}
	if n := mirror(p, cal, mc); n > 0 {
		p.find(Info, "Variant map differs", "%d of the changed cells hold a different value in the traction-control fuel map, so they were not repeated there.", n)
	}

	// Findings.
	if leanSecs > 0 {
		p.find(Danger, "Front oxygen sensor not rich under load", "For %.1f s in power mode above %.1f g/rev the front sensor read below %.2f V (lowest %.2f V at %.0f rpm, %.2f g/rev; %s, %.1f s). A narrowband sensor should sit rich the whole time the engine is on boost. Stop and find out why before driving it hard: fuel delivery, a MAF reading low, or a sensor fault.", leanSecs, opt.HighLoad, opt.RichVolts, leanWorstV, leanRPM, leanLoad, leanLog, leanTime)
	}
	if wbLean >= 0.3 {
		p.find(Danger, "Leaner than commanded under load", "For %.1f s under load the wideband read more than 4 %% leaner than the commanded target (worst %+.0f %% at %.0f rpm, %.2f g/rev).", wbLean, wbLeanErr, wbLeanRPM, wbLeanLoad)
	}
	switch {
	case dutyMax >= 95:
		p.find(Danger, "Injectors at their limit", "Injector duty reached %.0f %% at %.0f rpm. Above about 90 %% an injector can no longer be relied on to deliver what is asked of it.", dutyMax, dutyRPM)
	case dutyMax >= opt.DutyWarn:
		p.find(Warn, "High injector duty", "Injector duty reached %.0f %% at %.0f rpm (%.1f s at or above %.0f %%). There is little headroom left for more airflow.", dutyMax, dutyRPM, dutySecs, opt.DutyWarn)
	}
	if mafMaxSecs > 0 {
		p.find(Warn, "Airflow at the MAF limit", "For %.1f s the airflow reading sat at the tune's MAF limit of %.0f g/s. Beyond that point the ECU no longer adds fuel for extra air.", mafMaxSecs, mafLimit)
	}
	if mafVMax >= 4.9 {
		p.find(Warn, "MAF sensor near the top of its range", "MAF voltage reached %.2f V. The sensor cannot report more air than its range allows.", mafVMax)
	}
	if capSecs >= 0.3 {
		p.find(Info, "Load at the tune's load limit", "For %.1f s (around %.0f rpm) engine load sat at the load limit table. Fuel and spark are looked up at the limited value there, not the real one.", capSecs, capRPM/capSecs)
	}
	if trim.W > 5 {
		m := trim.Mean()
		switch {
		case math.Abs(m) >= 10:
			p.find(Warn, "Large fuel trims", "Closed-loop trims average %+.0f %% (range %+.0f to %+.0f %%). The ECU is correcting a sizeable error; run the MAF calibration module, and look for a mechanical cause if the error is uneven.", m, trim.Min, trim.Max)
		case math.Abs(m) >= 4:
			p.find(Info, "Fuel trims off centre", "Closed-loop trims average %+.1f %% (range %+.0f to %+.0f %%).", m, trim.Min, trim.Max)
		default:
			p.find(Info, "Fuel trims centred", "Closed-loop trims average %+.1f %% (range %+.0f to %+.0f %%).", m, trim.Min, trim.Max)
		}
	}
	if ectMax >= 105 {
		p.find(Warn, "High coolant temperature", "Coolant reached %.0f °C.", ectMax)
	}
	if iatMax >= 60 {
		p.find(Info, "High intake air temperature", "Intake air reached %.0f °C. Hot charge air costs knock margin.", iatMax)
	}
	if cut, ok := cal.RevCut(); ok && rpmMax >= cut-150 {
		p.find(Info, "Rev limiter reached", "Engine speed reached %.0f rpm; the limiter starts cutting at %.0f rpm.", rpmMax, cut)
	}
	if wbLogs == 0 {
		msg := "None of the logs has a wideband channel, so the open-loop mixture itself was not measured."
		if nbLogs > 0 {
			msg += " The narrowband sensor was checked for reading rich under load, which catches a gross lean condition but says nothing about how rich the mixture is."
		}
		p.find(Info, "No wideband data", "%s", msg)
	}
	if opt.Correct && wbLogs == 0 {
		p.find(Warn, "No suggestions without a wideband", "Changes to open-loop fuelling are only suggested from measured lambda.")
	}
	if skippedLean > 0 {
		p.find(Info, "Richer-than-target cells left alone", "%d cell(s) ran richer than commanded. Suggestions that remove fuel are off by default; switch them on only if you trust the wideband and its placement.", skippedLean)
	}
	if richer+leaner > 0 {
		p.find(Info, "Run the MAF module first", "An error in the MAF calibration shows up here as well. Correct the MAF curve first and use this map only for what remains at particular engine speeds and loads.")
		p.Summary = fmt.Sprintf("Fuel load compensation would change in %d cell(s): %d with more fuel, %d with less.", richer+leaner, richer, leaner)
	} else {
		danger := 0
		for _, f := range p.Findings {
			if f.Severity == Danger {
				danger++
			}
		}
		switch {
		case danger > 0:
			p.Summary = fmt.Sprintf("%d serious finding(s). Read them before driving the car hard.", danger)
		case wanted > 0:
			p.Summary = fmt.Sprintf("Measured lambda is off target beyond the deadband on %d cell(s), but no stored value changes with these settings (share applied, limit per pass).", wanted)
		case p.Samples.Used == 0:
			p.Summary = "No usable samples."
		default:
			p.Summary = "No serious fuelling problems in these logs. Nothing is changed by this check."
		}
	}
	return p, nil
}
