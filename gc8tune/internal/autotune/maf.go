package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// MAFOptions controls the MAF calibration module.
type MAFOptions struct {
	MinECT        float64 `json:"minEct"`        // °C; 0 = taken from the tune's warm-up table, at least 70
	MaxTPSRate    float64 `json:"maxTpsRate"`    // %/s; faster throttle movement counts as a transient
	MaxAirRate    float64 `json:"maxAirRate"`    // fraction/s; faster airflow change counts as a transient
	SettleTime    float64 `json:"settleTime"`    // s of steady running required before a sample counts
	MinWeight     float64 `json:"minWeight"`     // samples needed on a cell before it is changed
	Deadband      float64 `json:"deadband"`      // % error below which a cell is left alone
	MaxChange     float64 `json:"maxChange"`     // % largest change to a cell in one pass
	Gain          float64 `json:"gain"`          // share of the measured error applied (0..1)
	Smooth        bool    `json:"smooth"`        // smooth the correction between neighbouring cells
	Taper         int     `json:"taper"`         // cells over which an upward correction fades out past the logged range
	FillGap       int     `json:"fillGap"`       // longest run of cells without data that is bridged by interpolation
	OpenLoop      bool    `json:"openLoop"`      // also use wideband data in power mode
	WidebandDelay float64 `json:"widebandDelay"` // s the wideband reads late
	MaxTrim       float64 `json:"maxTrim"`       // % total trim beyond which a sample is treated as an outlier
}

// DefaultMAFOptions are deliberately cautious.
func DefaultMAFOptions() MAFOptions {
	return MAFOptions{MaxTPSRate: 15, MaxAirRate: 0.25, SettleTime: 0.5, MinWeight: 20, Deadband: 1.0, MaxChange: 8, Gain: 1.0, Smooth: true, Taper: 3, FillGap: 3, OpenLoop: true, WidebandDelay: 0.15, MaxTrim: 25}
}

// MAF suggests changes to the MAF sensor calibration from fuel trims logged
// in closed loop and, when a wideband channel exists, from measured versus
// commanded lambda in power mode.
//
// The reasoning: in closed loop the ECU trims fuel until the mixture is
// stoichiometric, so a total trim of +5 % at some sensor voltage means the
// airflow read at that voltage is about 5 % low. The correction is applied
// to the final airflow (curve minus bias), which is what the ECU uses.
func MAF(cal *model.Cal, logs []*logdata.Log, opt MAFOptions) (*Proposal, error) {
	lim := opt.limit()
	p := &Proposal{Module: "maf", Title: "MAF sensor calibration", Options: opt}
	lim.report(p)
	if err := cal.Need(model.MAFScale); err != nil {
		return nil, err
	}
	if cal.UsesSpeedDensity() {
		return nil, fmt.Errorf("this tune blends in speed-density airflow (or has the MAF disabled), so fuel trims do not isolate the MAF calibration; this module only handles a pure MAF setup")
	}
	if cal.Table("stft_enable") != nil && !cal.Flag("stft_enable") {
		return nil, fmt.Errorf("short-term fuel trim is switched off in this tune, so there is no closed-loop correction to learn from")
	}
	tbl := cal.Table(model.MAFScale)
	n := len(tbl.X)
	bias := cal.MAFBiasValue()
	minECT := opt.MinECT
	if minECT <= 0 {
		minECT = math.Max(70, cal.WarmECT())
	}
	closed := make([]grid.Accumulator, n)
	open := make([]grid.Accumulator, n)
	secs := make([]float64, n)
	var missingLTFT, noECT, usedVolts, usedAir, openUsed int
	var maxAbsTrim float64
	var openTrim grid.Accumulator // long-term trim during the power-mode samples

	for _, l := range logs {
		rpm, tps, ect := l.Get(logdata.RPM), l.Get(logdata.TPS), l.Get(logdata.ECT)
		volts, air, load := l.Get(logdata.MAFVolts), l.Get(logdata.MAF), l.Get(logdata.Load)
		stft, ltft := l.Get(logdata.STFT), l.Get(logdata.LTFT)
		lamT, pw := l.Get(logdata.LambdaTarget), l.Get(logdata.InjPW)
		if volts == nil && air == nil {
			p.find(Warn, "Log skipped", "%s has neither MAF voltage nor mass airflow, so its samples cannot be placed on the MAF curve.", l.Name)
			continue
		}
		if stft == nil {
			p.find(Warn, "Log skipped", "%s has no short-term fuel trim channel.", l.Name)
			continue
		}
		if ltft == nil {
			missingLTFT++
		}
		if ect == nil {
			noECT++
		}
		pr := prepare(l, opt.MaxTPSRate, opt.MaxAirRate)
		act := active(l, stft, 1.0, 0.2)
		var lamM []float64
		if opt.OpenLoop && l.Has(logdata.Lambda) && lamT != nil {
			lamM = l.Shifted(logdata.Lambda, opt.WidebandDelay)
		}
		place := func(i int) (grid.Position, bool) {
			if volts != nil && !nan(volts[i]) {
				pos, err := grid.Locate(tbl.X, volts[i])
				return pos, err == nil
			}
			if air != nil && !nan(air[i]) {
				return cal.MAFPosition(air[i])
			}
			return grid.Position{}, false
		}
		add := func(acc []grid.Accumulator, pos grid.Position, e, w float64, dt float64) {
			if pos.Clamped != 0 {
				return
			}
			acc[pos.Index].Add(e, w*(1-pos.Frac))
			secs[pos.Index] += dt * (1 - pos.Frac)
			if pos.Index+1 < n && pos.Frac > 0 {
				acc[pos.Index+1].Add(e, w*pos.Frac)
				secs[pos.Index+1] += dt * pos.Frac
			}
		}
		for i := 0; i < l.Len(); i++ {
			p.Samples.Total++
			if l.Gap[i] {
				p.Samples.reject("start of a recording")
				continue
			}
			if ect != nil && (nan(ect[i]) || ect[i] < minECT) {
				p.Samples.reject("engine not warm")
				continue
			}
			pos, ok := place(i)
			if !ok {
				p.Samples.reject("no airflow reading")
				continue
			}
			if pos.Clamped != 0 {
				p.Samples.reject("outside the MAF curve")
				continue
			}
			// Is the ECU in power mode (open loop)?
			inPE, known := false, false
			if lamT != nil && !nan(lamT[i]) {
				inPE, known = lamT[i] < 0.995, true
			} else if rpm != nil && tps != nil {
				ld := at(load, i)
				if nan(ld) && air != nil && rpm[i] > 0 {
					ld = air[i] * 60 / rpm[i]
				}
				switch cal.PE(at(rpm, i), ld, at(tps, i)) {
				case model.PEOff:
					known = true
				case model.PEOn:
					inPE, known = true, true
				}
			}
			if !known {
				p.Samples.reject("cannot tell closed loop from power mode")
				continue
			}
			lt := 0.0
			if ltft != nil {
				lt = ltft[i]
			}
			if inPE {
				// Open loop: only usable with a wideband.
				if lamM == nil || nan(lamM[i], lamT[i], lt) {
					p.Samples.reject("power mode (open loop)")
					continue
				}
				if pr.quiet[i] < 0.3 {
					p.Samples.reject("transient")
					continue
				}
				// lambda measured / target = real air / air the ECU fuelled
				// for. If the ECU kept applying its long-term trim, the
				// airflow error is that ratio with the trim taken out; if
				// it did not, the ratio alone. Which of the two this ECU
				// does is not known here, so both are worked out and the
				// one that reads more air is used. The other one would
				// mean less fuel on the strength of an assumption.
				ratio := lamM[i] / lamT[i]
				e := math.Max((ratio-1)*100, (ratio*(1+lt/100)-1)*100)
				if math.Abs(e) > opt.MaxTrim || math.IsNaN(e) {
					p.Samples.reject("implausible reading")
					continue
				}
				add(open, pos, e, 1, pr.dt[i])
				openTrim.Add(lt, 1)
				p.Samples.Used++
				openUsed++
				continue
			}
			if nan(stft[i], lt) {
				p.Samples.reject("no fuel trim reading")
				continue
			}
			if pw != nil && !nan(pw[i]) && pw[i] < 0.3 {
				p.Samples.reject("fuel cut")
				continue
			}
			if !act[i] {
				p.Samples.reject("fuel trim not active (open loop or fuel cut)")
				continue
			}
			if pr.quiet[i] < opt.SettleTime {
				p.Samples.reject("transient")
				continue
			}
			e := ((1+stft[i]/100)*(1+lt/100) - 1) * 100
			if math.Abs(e) > maxAbsTrim {
				maxAbsTrim = math.Abs(e)
			}
			if math.Abs(e) > opt.MaxTrim {
				p.Samples.reject("fuel trim at its limit")
				continue
			}
			add(closed, pos, e, 1, pr.dt[i])
			p.Samples.Used++
			if volts != nil {
				usedVolts++
			} else {
				usedAir++
			}
		}
	}

	// Per-cell estimate: closed- and open-loop evidence combined by weight.
	mc := &MapChange{MapID: model.MAFScale, Quantity: "fuelling error, % (positive = airflow reads low)", Evidence: [][]Evidence{make([]Evidence, n)}}
	corr := make([]float64, n)   // % correction to apply
	have := make([]bool, n)      // cell has enough data
	weight := make([]float64, n) // evidence weight
	for i := 0; i < n; i++ {
		w := closed[i].W + open[i].W
		ev := Evidence{Weight: w, Seconds: secs[i]}
		if w > 0 {
			// Pool the closed- and open-loop evidence by weight.
			var sx, s2 float64
			ev.Min, ev.Max = math.Inf(1), math.Inf(-1)
			parts := []grid.Accumulator{closed[i], open[i]}
			for _, a := range parts {
				if a.W > 0 {
					sx += a.WX
					ev.Min, ev.Max = math.Min(ev.Min, a.Min), math.Max(ev.Max, a.Max)
				}
			}
			mean := sx / w
			for _, a := range parts {
				if a.W > 0 {
					d := a.Mean() - mean
					s2 += a.W * (a.Std()*a.Std() + d*d)
				}
			}
			ev.Mean, ev.Std = mean, math.Sqrt(s2/w)
			weight[i] = w
			if w >= opt.MinWeight {
				have[i] = true
				corr[i] = mean
			}
		}
		mc.Evidence[0][i] = ev
	}
	raw := append([]float64(nil), corr...)

	// Smooth between neighbouring cells that both have data. Smoothing is
	// there to even out noise, not to overrule a cell: a cell with enough
	// data of its own stays within smoothReach of what that data shows,
	// however much more data the cell next to it has.
	if opt.Smooth {
		sm := append([]float64(nil), corr...)
		for i := 0; i < n; i++ {
			if !have[i] {
				continue
			}
			sw, sx := 2*weight[i], 2*weight[i]*corr[i]
			for _, j := range []int{i - 1, i + 1} {
				if j >= 0 && j < n && have[j] {
					sw += weight[j]
					sx += weight[j] * corr[j]
				}
			}
			sm[i] = grid.Clamp(sx/sw, corr[i]-smoothReach, corr[i]+smoothReach)
		}
		corr = sm
	}
	// Neighbouring cells whose own data is far apart.
	jumps, worst, worstAt := 0, 0.0, -1
	for i := 0; i+1 < n; i++ {
		if !have[i] || !have[i+1] {
			continue
		}
		if d := math.Abs(raw[i] - raw[i+1]); d >= neighbourJump {
			jumps++
			if d > worst {
				worst, worstAt = d, i
			}
		}
	}
	reason := make([]string, n)
	beyond := 0 // cells with data whose error is outside the deadband
	for i := 0; i < n; i++ {
		if !have[i] {
			continue
		}
		if math.Abs(corr[i]) < opt.Deadband {
			corr[i] = 0
			continue
		}
		beyond++
		evened := ""
		if math.Abs(corr[i]-raw[i]) >= 0.05 {
			evened = fmt.Sprintf("; evened out with the neighbouring cells to %+.1f %%", corr[i])
		}
		c := corr[i] * opt.Gain
		lim := ""
		if math.Abs(c) > opt.MaxChange {
			c = math.Copysign(opt.MaxChange, c)
			lim = fmt.Sprintf("; limited to %.0f %% per pass", opt.MaxChange)
		}
		corr[i] = c
		reason[i] = fmt.Sprintf("measured error %+.1f %% over %.0f samples%s%s", raw[i], weight[i], evened, lim)
	}
	// Fill short gaps between corrected cells by interpolation, and fade the
	// correction out into longer gaps and past the ends of the logged range,
	// so the curve keeps its shape instead of getting a step.
	first, last := -1, -1
	for i := 0; i < n; i++ {
		if have[i] {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	type span struct{ from, to int } // cells from..to (inclusive) have no data
	var gaps []span
	// Only corrections that add airflow are faded into cells without data.
	// Reading less air means less fuel and, through the lower load, more
	// ignition advance; a cell is never leaned out on the strength of one
	// neighbour alone. (A short run of empty cells between two corrected
	// cells is a different case: it is filled from both sides, below.)
	fade := func(edge, dir, room int) {
		if corr[edge] <= 0 {
			return
		}
		for k := 1; k <= opt.Taper && k <= room; k++ {
			j := edge + dir*k
			if j < 0 || j >= n {
				break
			}
			corr[j] = corr[edge] * (1 - float64(k)/float64(opt.Taper+1))
			reason[j] = "no data here; correction faded out from the nearest logged cell"
		}
	}
	if first >= 0 {
		prev := first
		for i := first + 1; i <= last; i++ {
			if !have[i] {
				continue
			}
			empty := i - prev - 1
			switch {
			case empty > 0 && empty <= opt.FillGap:
				for j := prev + 1; j < i; j++ {
					f := float64(j-prev) / float64(empty+1)
					corr[j] = corr[prev]*(1-f) + corr[i]*f
					if corr[j] != 0 {
						reason[j] = "interpolated between neighbouring cells that have data"
					}
				}
			case empty > opt.FillGap:
				gaps = append(gaps, span{prev + 1, i - 1})
				fade(prev, +1, empty/2)
				fade(i, -1, empty/2)
			}
			prev = i
		}
		fade(first, -1, n)
		fade(last, +1, n)
	}

	// New stored values.
	old := tbl.Z[0]
	newV := append([]float64(nil), old...)
	for i := 0; i < n; i++ {
		flow := old[i] - bias
		if corr[i] == 0 || flow <= 0 {
			if flow <= 0 {
				corr[i] = 0
			}
			continue
		}
		newV[i] = math.Round(((flow*(1+corr[i]/100))+bias)*100) / 100
	}
	// The curve must keep rising with voltage.
	fixed := 0
	if grid.Monotonic(old) == grid.Ascending && grid.Monotonic(newV) != grid.Ascending {
		w := make([]float64, n)
		for i := range w {
			w[i] = 1 + weight[i]
		}
		iso := grid.Isotonic(newV, w)
		for i := 0; i < n; i++ {
			v := math.Round(iso[i]*100) / 100
			if i > 0 && v <= iso[i-1] {
				v = math.Round((iso[i-1]+0.01)*100) / 100
			}
			iso[i] = v
			if v != newV[i] {
				fixed++
				if reason[i] == "" {
					reason[i] = "adjusted to keep the curve rising"
				} else {
					reason[i] += "; adjusted to keep the curve rising"
				}
			}
		}
		newV = iso
	}
	changed, limited := 0, 0
	lo, hi := math.Inf(1), math.Inf(-1)
	for i := 0; i < n; i++ {
		if newV[i] == old[i] {
			continue
		}
		mc.Cells = append(mc.Cells, CellChange{Row: 0, Col: i, Old: old[i], New: newV[i], Reason: reason[i]})
		changed++
		if flow := old[i] - bias; flow > 0 {
			pc := ((newV[i]-bias)/flow - 1) * 100
			lo, hi = math.Min(lo, pc), math.Max(hi, pc)
		}
		if have[i] && math.Abs(raw[i])*opt.Gain > opt.MaxChange {
			limited++
		}
	}
	p.Maps = []*MapChange{mc}

	// Findings.
	if p.Samples.Used == 0 {
		p.find(Warn, "No usable samples", "None of the %d log samples met the conditions for judging the MAF curve (warm engine, steady running, closed loop with active fuel trim). See the rejection counts.", p.Samples.Total)
	}
	if first >= 0 {
		p.find(Info, "Coverage", "Cells with enough data span %.2f V to %.2f V (%d of %d cells). Outside that range the curve is unchanged, except that a correction which adds airflow is faded out over up to %d cells; a reduction ends at the last cell with data. Inside the range, up to %d cells in a row without data are filled in from the corrected cells on both sides of them.", tbl.X[first], tbl.X[last], count(have), n, opt.Taper, opt.FillGap)
	}
	for _, g := range gaps {
		p.find(Info, "Gap in the logged range", "No usable data between %.2f V and %.2f V (%d cells), so those cells keep their current values (apart from the fade-out of an upward correction next to them). This band is usually crossed only briefly on the way into boost; a steady part-throttle climb in a high gear fills it.", tbl.X[g.from], tbl.X[g.to], g.to-g.from+1)
	}
	if missingLTFT > 0 {
		p.find(Warn, "Long-term trim not logged", "%d log(s) have no long-term fuel trim channel. Whatever the ECU has already learned is invisible, so the corrections may understate the error. Log both trims.", missingLTFT)
	}
	if noECT > 0 {
		p.find(Warn, "Coolant temperature not logged", "%d log(s) have no coolant temperature channel; their samples were used as if the engine were warm.", noECT)
	}
	if usedAir > 0 {
		p.find(Info, "MAF voltage not logged", "%d samples were placed on the curve from the airflow reading because MAF voltage was not logged. That works, but logging the voltage is more direct.", usedAir)
	}
	if limited > 0 {
		p.find(Info, "Per-pass limit reached", "%d cell(s) show an error larger than the %.0f %% per-pass limit. Flash the draft, log again and run another pass rather than raising the limit.", limited, opt.MaxChange)
	}
	if fixed > 0 {
		p.find(Warn, "Curve adjusted to stay monotonic", "%d cell(s) were moved so that airflow still rises with voltage. This usually means noisy or sparse data near those cells; look at them before accepting.", fixed)
	}
	if maxAbsTrim > opt.MaxTrim {
		p.find(Warn, "Fuel trim reached its limit", "Total trim reached %.0f %%. Samples beyond ±%.0f %% were ignored. Trims that large point to a fault (intake leak, fuel delivery, sensor) rather than a calibration error.", maxAbsTrim, opt.MaxTrim)
	}
	if openUsed > 0 {
		p.find(Info, "Wideband data used", "%d power-mode samples were judged from measured versus commanded lambda (wideband delayed by %.2f s). The long-term trim averaged %+.1f %% while they were taken. This program does not know whether this ECU keeps applying that trim in power mode, so each sample was worked out both ways and the result that reads more air was used. Where the trim is large, the top of the curve can come out a little rich on this pass, never lean; the next log shows what is left.", openUsed, opt.WidebandDelay, openTrim.Mean())
	}
	if jumps > 0 {
		p.find(Warn, "Neighbouring cells disagree", "At %.2f V the data shows %+.1f %% and at %.2f V, the next point of the curve, %+.1f %% (%d such pair(s) in all). A sensor curve does not jump like that from one point to the next, so at least one of the two is probably not a calibration error: too little data, a transient, or a leak that shows at one airflow only. Each cell follows its own data here; smoothing moves a cell by no more than %.0f %%. Look at both cells before accepting.", tbl.X[worstAt], raw[worstAt], tbl.X[worstAt+1], raw[worstAt+1], jumps, smoothReach)
	}
	patterns(p, tbl.X, raw, have, bias, old)
	switch {
	case changed == 0 && beyond > 0:
		p.Summary = fmt.Sprintf("The fuel trims are beyond the deadband on %d cell(s), but no stored value changes with these settings (share applied, limit per pass).", beyond)
	case changed == 0 && p.Samples.Used > 0:
		p.Summary = "The logged fuel trims are within the deadband everywhere there is enough data; no change suggested."
	case changed > 0:
		p.Summary = fmt.Sprintf("%d cell(s) of the MAF curve would change by %+.1f %% to %+.1f %% of airflow.", changed, lo, hi)
	default:
		p.Summary = "Not enough usable data to suggest anything."
	}
	return p, nil
}

// smoothReach is how far, in percentage points, smoothing may move a cell
// away from what its own data shows.
const smoothReach = 1.0

// neighbourJump is the difference, in percentage points, between the data of
// two neighbouring cells of the MAF curve that is reported.
const neighbourJump = 5.0

func count(b []bool) int {
	n := 0
	for _, x := range b {
		if x {
			n++
		}
	}
	return n
}

// patterns adds notes about error shapes that usually have a mechanical
// cause. They are hints for the person, not conclusions.
func patterns(p *Proposal, volts, err []float64, have []bool, bias float64, stored []float64) {
	var lowS, lowN, highS, highN, allS, allN float64
	mn, mx := math.Inf(1), math.Inf(-1)
	for i := range err {
		if !have[i] {
			continue
		}
		flow := stored[i] - bias
		allS += err[i]
		allN++
		mn, mx = math.Min(mn, err[i]), math.Max(mx, err[i])
		if flow < 12 {
			lowS += err[i]
			lowN++
		} else if flow > 30 {
			highS += err[i]
			highN++
		}
	}
	if allN < 4 {
		return
	}
	mean := allS / allN
	if math.Abs(mean) >= 5 && mx-mn <= 4 {
		p.find(Info, "Uniform error across the curve", "The error is about %+.0f %% at every airflow that was logged. A sensor curve rarely drifts evenly; an even offset is also what fuel pressure, injector flow or fuel quality differences look like. Worth ruling those out before reshaping the curve.", mean)
	}
	if lowN >= 2 && highN >= 2 {
		l, h := lowS/lowN, highS/highN
		if l-h >= 6 && l >= 6 {
			p.find(Info, "Error concentrated at low airflow", "Trims average %+.0f %% at idle and light load but %+.0f %% at higher airflow. Extra fuel needed only at low airflow is also the signature of unmetered air (an intake or vacuum leak). Check for leaks before accepting large low-airflow corrections.", l, h)
		}
	}
}
