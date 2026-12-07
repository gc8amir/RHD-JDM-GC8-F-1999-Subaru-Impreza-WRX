package autotune

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Random logs made of noise seldom hold what the analyses need before they
// add anything: minutes without knock on one cell, boost steady on its
// target, a wideband reading in power mode beside closed-loop data. The
// drives in this file do. Each is a string of steady stretches of a warm
// engine with every channel logged ten times a second, and its generator
// keeps a record of what the engine did in each stretch. The promises of the
// analyses are checked against that record, not against what the analyses
// report about themselves.

// A scene is what the drives of one round have in common: the engine speeds,
// loads and sensor voltages they keep returning to, so that cells collect
// data from several stretches and several logs, and what the engine does
// there.
type scene struct {
	rpms   []float64
	cruise []float64 // loads at part throttle, g/rev
	pull   []float64 // loads at full throttle, g/rev
	volts  []float64 // MAF sensor voltages
	trims  []float64 // closed loop: % of fuel the two trims add together at each of those voltages
	duty   []float64 // on target: % duty the ECU's wastegate correction stands at, at each engine speed
}

func newScene(rng *rand.Rand, cal *model.Cal) *scene {
	between := func(lo, hi float64) float64 { return lo + rng.Float64()*(hi-lo) }
	// on returns a point of the axis between its breakpoints lo and hi:
	// on one of them, or a known share of the way to the next, never half
	// way, so that the nearest breakpoint is never in doubt.
	on := func(axis []float64, lo, hi int) float64 {
		k := lo + rng.Intn(hi-lo)
		share := []float64{0, 0, 0.15, 0.25, 0.35, 0.65, 0.75, 0.85}[rng.Intn(8)]
		return axis[k] + share*(axis[k+1]-axis[k])
	}
	spark, curve := cal.Table(model.SparkBase), cal.Table(model.MAFScale)
	sc := &scene{}
	for n := 3 + rng.Intn(3); len(sc.rpms) < n; {
		sc.rpms = append(sc.rpms, on(spark.Y, 3, 14)) // 2000 to 6400 rpm
		// Half of the engine speeds see the ECU add duty on target, a
		// third see it take duty out.
		switch rng.Intn(6) {
		case 0, 1, 2:
			sc.duty = append(sc.duty, between(2, 12))
		case 3, 4:
			sc.duty = append(sc.duty, -between(2, 12))
		default:
			sc.duty = append(sc.duty, between(-0.5, 0.5))
		}
	}
	for n := 2 + rng.Intn(2); len(sc.cruise) < n; {
		sc.cruise = append(sc.cruise, on(spark.X, 0, 5)) // 0.5 to 1.3 g/rev
	}
	for n := 2 + rng.Intn(2); len(sc.pull) < n; {
		sc.pull = append(sc.pull, on(spark.X, 8, 14)) // 1.78 to 2.74 g/rev
	}
	// The voltages lie within ten points of the curve of each other, so
	// that closed-loop and power-mode data meet on the same points and on
	// neighbouring ones.
	first, common := 14+rng.Intn(30), between(-10, 10)
	for n := 4 + rng.Intn(4); len(sc.volts) < n; {
		k := first + rng.Intn(10)
		sc.volts = append(sc.volts, on(curve.X, k, k+1))
		if rng.Intn(5) == 0 {
			sc.trims = append(sc.trims, between(-12, 12))
		} else {
			sc.trims = append(sc.trims, common+between(-3, 3))
		}
	}
	return sc
}

// A stretch is a few seconds of a drive at one operating point.
type stretch struct {
	rows           int
	rpm, load, tps float64
	volts          float64 // MAF sensor voltage
	trims          float64 // closed loop: % of fuel the two trims add together
	power          bool    // power mode: the commanded mixture is richer than stoichiometric, and the throttle asks for boost
	lambda         float64 // power mode: the commanded mixture
	lean           float64 // power mode: % by which the wideband reads leaner than commanded
	blind          string  // power mode: what these rows lack, so that the wideband cannot be judged ("trim" or "target")
	mapv           float64 // closed loop: manifold pressure, kPa
	over           float64 // power mode: kPa of boost above its target
	duty           float64 // power mode: % duty the ECU's wastegate correction stands at
	knockAt        int     // row of the stretch at which the feedback retard steps back, -1 for never
	knockDeg       float64 // ° of feedback retard from that row on
	fine           float64 // ° of fine knock learning
	unread         string  // the channel that holds no reading on these rows, if any: logdata.IAM, FineKnock or ECT
}

// retard reports whether feedback retard or learned retard was read during
// the stretch.
func (s *stretch) retard() bool { return s.knockAt >= 0 || s.fine < 0 }

// A drive is a log and what its generator knows about it.
type drive struct {
	log      *logdata.Log
	ect      float64 // coolant temperature throughout, °C; NaN when it is not logged
	ltft     float64 // long-term fuel trim throughout, %
	wideband bool    // the log holds a wideband reading
	parts    []stretch
	defect   string // what rules out restoring timing from the logs this one is analysed with
}

// quietDrive builds a drive in the scene. A spoilt one has a single defect
// of the kind that rules out restoring timing.
func quietDrive(rng *rand.Rand, cal *model.Cal, sc *scene, name string, spoilt bool) *drive {
	between := func(lo, hi float64) float64 { return lo + rng.Float64()*(hi-lo) }
	d := &drive{ect: between(78, 93), ltft: between(-4, 4), wideband: rng.Intn(3) != 0}
	baro, iat := between(96, 101), between(20, 45)
	// Include genuinely measured, clean drives to exercise edits that
	// add timing or duty or reduce fueling. Other drives keep random
	// drop-outs and adverse observations as negative controls.
	clean := !spoilt && rng.Intn(2) == 0
	if clean {
		d.wideband = true
	}
	knocks := rng.Intn(3) == 0
	rows := 0
	for k, n := 0, 8+rng.Intn(9); k < n; k++ {
		ri, vi := rng.Intn(len(sc.rpms)), rng.Intn(len(sc.volts))
		s := stretch{rpm: sc.rpms[ri], volts: sc.volts[vi], knockAt: -1}
		// A stretch in power mode is always followed by one in closed
		// loop, and the drive ends in closed loop: a wideband that reads
		// late then shows the end of a pull against the leaner mixture
		// that follows it, never against a richer one.
		kind := rng.Intn(20)
		afterPull := k > 0 && d.parts[k-1].power
		switch {
		case kind < 8 && !afterPull && k < n-1: // full throttle
			s.power = true
			s.rows = 20 + rng.Intn(61)
			s.load = sc.pull[rng.Intn(len(sc.pull))]
			s.tps = 100
			if rng.Intn(3) == 0 {
				s.tps = between(82, 98)
			}
			s.lambda = []float64{0.78, 0.8, 0.85, 0.9}[rng.Intn(4)]
			switch rng.Intn(10) {
			case 0, 1, 2: // on target
				s.lean = between(-0.5, 0.5)
			case 3, 4, 5: // lean
				s.lean = between(2, 15)
			case 6, 7: // rich
				s.lean = -between(2, 12)
			case 8: // leaner than any limit for trims
				s.lean = between(45, 70)
			default: // cannot be judged
				s.lean = between(-10, 30)
				s.blind = "trim"
				if cal.PE(s.rpm, s.load, s.tps) == model.PEOn && rng.Intn(2) == 0 {
					s.blind = "target"
				}
			}
			switch rng.Intn(20) {
			case 0, 1, 2: // a short overshoot, further out than any on-target window
				s.rows = 5 + rng.Intn(11)
				s.over = between(25, 45)
				s.duty = -between(0, 5)
			case 3, 4, 5, 6, 7: // not there yet, further off than any on-target window
				s.over = -between(25, 60)
				s.duty = between(5, 12)
			default: // on target, inside every on-target window
				s.over = between(-0.9, 0.9)
				s.duty = sc.duty[ri] + between(-0.3, 0.3)
			}
		case kind >= 18: // idle
			s.rows = 30 + rng.Intn(31)
			s.rpm = between(800, 1100)
			s.load = between(0.3, 0.45)
			s.tps = between(0, 3)
			s.volts = between(1.0, 1.4)
			s.trims = between(-3, 3)
			s.mapv = between(30, 40)
		default: // part throttle
			s.rows = 30 + rng.Intn(91)
			s.load = sc.cruise[rng.Intn(len(sc.cruise))]
			s.tps = between(12, 40)
			s.trims = sc.trims[vi]
			s.mapv = between(30, 60)
		}
		if knocks {
			switch r := rng.Intn(10); {
			case r < 3 && s.rows >= 12:
				s.knockAt = 5 + rng.Intn(s.rows-10)
				s.knockDeg = 1.4 * float64(1+rng.Intn(4))
			case r == 3:
				s.fine = -between(1, 3)
			}
		}
		if !s.retard() && rng.Intn(5) == 0 {
			s.fine = 0.7 // learned advance is not retard
		}
		// Now and then a channel drops out for the length of a stretch.
		// Such rows say less: they are not knock-free running, and with
		// the coolant temperature missing they are not a warm engine.
		if rng.Intn(10) == 0 {
			s.unread = []string{logdata.IAM, logdata.FineKnock, logdata.ECT}[rng.Intn(3)]
			if s.unread == logdata.FineKnock {
				s.fine = 0 // what is not read is not retard that was read
			}
		}
		if clean {
			s.knockAt, s.fine, s.unread, s.blind = -1, 0, "", ""
			if s.power {
				s.lean = -between(4, 9)
				s.over = -between(.1, .8)
			}
		}
		d.parts = append(d.parts, s)
		rows += s.rows
	}

	keys := []string{logdata.RPM, logdata.Load, logdata.TPS, logdata.MAFVolts, logdata.MAF, logdata.MAP, logdata.Baro,
		logdata.ECT, logdata.IAT, logdata.Knock, logdata.FineKnock, logdata.IAM, logdata.STFT, logdata.LTFT,
		logdata.LambdaTarget, logdata.O2Front, logdata.InjPW, logdata.InjDuty, logdata.WGDuty}
	if d.wideband {
		keys = append(keys, logdata.Lambda)
	}
	if rng.Intn(4) != 0 || clean {
		keys = append(keys, logdata.BoostTarget)
	}
	if rng.Intn(4) != 0 {
		keys = append(keys, logdata.WGIntegral)
	}
	data := map[string][]float64{}
	for _, k := range keys {
		data[k] = make([]float64, rows)
	}
	set := func(key string, i int, v float64) {
		if col, ok := data[key]; ok {
			col[i] = v
		}
	}
	i := 0
	for _, s := range d.parts {
		target := cal.BoostTargetComp(s.rpm, s.tps, baro, iat)
		base, most := cal.WGBaseDuty(s.rpm, s.tps), cal.WGMaxDuty(s.rpm, s.tps)
		if nan(target, base, most) {
			panic("the tune gives no boost target or wastegate duty for a stretch of a quiet drive")
		}
		for j := 0; j < s.rows; j, i = j+1, i+1 {
			set(logdata.RPM, i, s.rpm)
			set(logdata.Load, i, s.load)
			set(logdata.TPS, i, s.tps)
			set(logdata.MAFVolts, i, s.volts)
			set(logdata.MAF, i, cal.Airflow(s.volts))
			set(logdata.Baro, i, baro)
			set(logdata.ECT, i, d.ect)
			set(logdata.IAT, i, iat)
			set(logdata.IAM, i, 1)
			set(logdata.FineKnock, i, s.fine)
			set(logdata.InjPW, i, 2+3*s.load)
			set(logdata.InjDuty, i, (2+3*s.load)*s.rpm/1200)
			set(logdata.BoostTarget, i, target)
			if s.knockAt >= 0 && j >= s.knockAt {
				set(logdata.Knock, i, -s.knockDeg)
			}
			if s.unread != "" {
				set(s.unread, i, math.NaN())
			}
			if !s.power {
				// Closed loop: the short-term trim swings, as it does
				// while the ECU is correcting, around what the two
				// trims add together.
				swing := math.Sin(float64(i) * 0.9)
				set(logdata.STFT, i, ((1+s.trims/100)/(1+d.ltft/100)-1)*100+1.5*swing)
				set(logdata.LTFT, i, d.ltft)
				set(logdata.LambdaTarget, i, 1)
				set(logdata.Lambda, i, 1+0.01*math.Sin(float64(i)*1.3))
				if clean {
					set(logdata.Lambda, i, 0.99)
					set(logdata.BoostTarget, i, baro)
				}
				set(logdata.O2Front, i, 0.45+0.4*swing)
				set(logdata.MAP, i, s.mapv)
				set(logdata.WGDuty, i, base)
				continue
			}
			set(logdata.LTFT, i, d.ltft)
			set(logdata.LambdaTarget, i, s.lambda)
			switch s.blind {
			case "trim":
				set(logdata.LTFT, i, math.NaN())
			case "target":
				set(logdata.LambdaTarget, i, math.NaN())
			}
			set(logdata.Lambda, i, s.lambda*(1+s.lean/100))
			set(logdata.O2Front, i, 0.85)
			set(logdata.MAP, i, target+s.over)
			set(logdata.WGDuty, i, math.Max(0, math.Min(most, base+s.duty)))
			set(logdata.WGIntegral, i, s.duty)
		}
	}

	l := &logdata.Log{Name: name, Time: make([]float64, rows), Gap: make([]bool, rows)}
	if clean {
		// This simulated independent controller samples on the ECU row's clock.
		zero := 0.0
		l.WidebandDelay = &zero
	}
	for i := range l.Time {
		l.Time[i] = float64(i) * 0.1
	}
	if spoilt {
		switch rng.Intn(8) {
		case 0:
			delete(data, logdata.IAM)
			d.defect = "the ignition advance multiplier is not logged"
		case 1:
			for j, k := 0, rng.Intn(rows); j < 10 && k+j < rows; j++ {
				data[logdata.IAM][k+j] = 0.95
			}
			d.defect = "the ignition advance multiplier dropped"
		case 2:
			delete(data, logdata.FineKnock)
			d.defect = "the fine knock learning is not logged"
		case 3:
			delete(data, logdata.Knock)
			d.defect = "the knock retard is not logged"
		case 4:
			delete(data, logdata.ECT)
			d.ect = math.NaN()
			d.defect = "the coolant temperature is not logged"
		case 5:
			for k := 0; k < rows; k += 4 {
				data[logdata.Knock][k] = math.NaN()
			}
			d.defect = "the knock retard is missing on one row in four"
		case 6:
			data[logdata.Knock][rng.Intn(rows)] = 1.5
			d.defect = "a knock reading is above zero"
		default:
			l.TimeEstimated = true
			d.defect = "the times of the rows are estimates"
		}
	}
	for _, info := range logdata.Known {
		if col, ok := data[info.Key]; ok {
			l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: col})
			delete(data, info.Key)
		}
	}
	if len(data) > 0 {
		panic(fmt.Sprintf("channels of a quiet drive that the program does not know: %v", data))
	}
	d.log = l
	return d
}

// truth is what the generator knows about the drives of one round.
type truth struct {
	cal    *model.Cal
	drives []*drive
}

// shares returns the points of an axis that have a share in a lookup at x:
// the one it lies on, or the two it lies between. Past either end it is the
// end point alone.
func shares(axis []float64, x float64) []int {
	n := len(axis)
	switch {
	case x <= axis[0]:
		return []int{0}
	case x >= axis[n-1]:
		return []int{n - 1}
	}
	for k := 0; k+1 < n; k++ {
		switch {
		case x == axis[k]:
			return []int{k}
		case x > axis[k] && x < axis[k+1]:
			return []int{k, k + 1}
		}
	}
	return nil
}

// nearest returns the point of an axis closest to x.
func nearest(axis []float64, x float64) int {
	best := 0
	for k := range axis {
		if math.Abs(axis[k]-x) < math.Abs(axis[best]-x) {
			best = k
		}
	}
	return best
}

// spoiled returns what rules out restoring timing from these drives, or "".
func (tr *truth) spoiled() string {
	for _, d := range tr.drives {
		if d.defect != "" {
			return d.defect
		}
	}
	return ""
}

// quietSeconds returns, for each cell of the spark map, how long these
// drives ran nearest to it on an engine at least as warm as warmFrom, in
// stretches without feedback retard or learned retard and with every
// channel read.
func (tr *truth) quietSeconds(warmFrom float64) [][]float64 {
	spark := tr.cal.Table(model.SparkBase)
	out := make([][]float64, len(spark.Y))
	for r := range out {
		out[r] = make([]float64, len(spark.X))
	}
	for _, d := range tr.drives {
		if !(d.ect >= warmFrom) {
			continue
		}
		for _, s := range d.parts {
			if !s.retard() && s.unread == "" {
				out[nearest(spark.Y, s.rpm)][nearest(spark.X, s.load)] += float64(s.rows) * 0.1
			}
		}
	}
	return out
}

// retardCells marks the cells of the spark map that had a share in the
// timing while feedback retard or learned retard was read.
func (tr *truth) retardCells() [][]bool {
	spark := tr.cal.Table(model.SparkBase)
	out := make([][]bool, len(spark.Y))
	for r := range out {
		out[r] = make([]bool, len(spark.X))
	}
	for _, d := range tr.drives {
		for _, s := range d.parts {
			if !s.retard() {
				continue
			}
			for _, r := range shares(spark.Y, s.rpm) {
				for _, c := range shares(spark.X, s.load) {
					out[r][c] = true
				}
			}
		}
	}
	return out
}

// overshot marks the engine speed rows of the wastegate table that have a
// share in an engine speed at which these drives show boost above its target
// by more than any on-target window, with the throttle at minTPS or more.
func (tr *truth) overshot(minTPS float64) []bool {
	rows := tr.cal.Table(model.WGBase).Y
	out := make([]bool, len(rows))
	for _, d := range tr.drives {
		for _, s := range d.parts {
			if s.power && s.over > 20 && s.tps >= minTPS {
				for _, r := range shares(rows, s.rpm) {
					out[r] = true
				}
			}
		}
	}
	return out
}

// retardRows marks the engine speed rows of a map that have a share in an
// engine speed at which these drives logged retard: the feedback retard, in
// a log that holds that column, or the fine knock learning below zero, in
// one that holds it.
func (tr *truth) retardRows(ys []float64) []bool {
	out := make([]bool, len(ys))
	for _, d := range tr.drives {
		for _, s := range d.parts {
			if s.knockAt >= 0 && d.log.Has(logdata.Knock) || s.fine < 0 && d.log.Has(logdata.FineKnock) {
				for _, r := range shares(ys, s.rpm) {
					out[r] = true
				}
			}
		}
	}
	return out
}

// unread marks the cells of a map of engine speed (ys) and, as col reads it
// off a stretch, throttle or load (xs) that have a share in a stretch which
// lacks a reading the rule holding more timing and more duty asks of every
// row (against.go), and says which: the knock retard (the column not
// logged, or empty on some of its rows), a reading of the mixture that
// counts on the cell (without a wideband, on a row the ECU reads from 5000
// rpm on), or, with boost at a throttle of minTPS or more, a logged boost
// target.
func (tr *truth) unread(ys, xs []float64, col func(s stretch) float64, minTPS float64) [][]string {
	out := make([][]string, len(ys))
	for r := range out {
		out[r] = make([]string, len(xs))
	}
	high := reachesHigh(ys)
	for _, d := range tr.drives {
		l := d.log
		noKnock := !l.Has(logdata.Knock) || d.defect == "the knock retard is missing on one row in four"
		noTarget := !l.Has(logdata.BoostTarget)
		mapv, baro := l.Get(logdata.MAP), l.Get(logdata.Baro)
		i0 := 0
		for _, s := range d.parts {
			boosted := false
			for i := i0; noTarget && s.tps >= minTPS && i < i0+s.rows; i++ {
				boosted = boosted || mapv[i] > baro[i]
			}
			i0 += s.rows
			for _, r := range shares(ys, s.rpm) {
				for _, c := range shares(xs, col(s)) {
					var why string
					switch {
					case noKnock:
						why = "no knock retard reading on some rows"
					case !d.wideband && high[r]:
						why = "only the front oxygen sensor read the mixture, on a row the ECU reads from 5000 rpm on"
					case boosted:
						why = "boost and no logged boost target"
					default:
						continue
					}
					out[r][c] = l.Name + ": " + why
				}
			}
		}
	}
	return out
}

// onTarget marks the cells of the wastegate table that have a share in a
// stretch with boost on its target and the throttle at minTPS or more. Only
// there do these drives say anything about the base duty.
func (tr *truth) onTarget(minTPS float64) [][]bool {
	wg := tr.cal.Table(model.WGBase)
	out := make([][]bool, len(wg.Y))
	for r := range out {
		out[r] = make([]bool, len(wg.X))
	}
	for _, d := range tr.drives {
		for _, s := range d.parts {
			if !s.power || math.Abs(s.over) > 1 || s.tps < minTPS {
				continue
			}
			for _, r := range shares(wg.Y, s.rpm) {
				for _, c := range shares(wg.X, s.tps) {
					out[r][c] = true
				}
			}
		}
	}
	return out
}

// mafFloor returns, for each point of the MAF curve, how much airflow (in
// percent, zero or negative) the power-mode data of these drives leaves room
// to take out, and whether the drives are certain to hold such data there.
//
// A stretch in power mode with a wideband reading says how far off the
// airflow is: the reading against the commanded mixture, worked out with and
// without the long-term trim, whichever reads more air. A point of the curve
// may lose no more airflow than the richest such stretch on it shows, and
// none at all where a reading was leaner than the limit for trims or could
// not be judged. Ten rows are enough for a stretch to be certain to count:
// the first rows after a change of throttle and airflow are transients.
// Nothing is claimed for a point that holds a stretch richer than the limit
// for trims, which the analysis reads as a faulty reading.
func (tr *truth) mafFloor(mo MAFOptions) (floor []float64, sure []bool) {
	volts := tr.cal.Table(model.MAFScale).X
	floor, sure = make([]float64, len(volts)), make([]bool, len(volts))
	if !mo.OpenLoop {
		return floor, sure // wideband data is not used at all
	}
	warmFrom := mo.MinECT
	if warmFrom <= 0 {
		warmFrom = math.Max(70, tr.cal.WarmECT())
	}
	held, doubt := make([]bool, len(volts)), make([]bool, len(volts))
	for _, d := range tr.drives {
		if !d.wideband || d.ect < warmFrom {
			continue
		}
		for _, s := range d.parts {
			if !s.power || s.unread == logdata.ECT {
				continue // without a coolant temperature the row is not a warm engine
			}
			e := math.Max(s.lean, ((1+s.lean/100)*(1+d.ltft/100)-1)*100)
			for _, k := range shares(volts, s.volts) {
				switch {
				case s.blind != "" || e > mo.MaxTrim:
					if s.rows >= 10 {
						held[k], sure[k] = true, true
					}
				case e < -mo.MaxTrim:
					doubt[k] = true
				default:
					floor[k] = math.Min(floor[k], e)
					if s.rows >= 10 {
						sure[k] = true
					}
				}
			}
		}
	}
	for k := range floor {
		if held[k] {
			floor[k] = 0
		}
		if doubt[k] {
			sure[k] = false
		}
	}
	return floor, sure
}

// usualSettings draws settings a person might choose: around the defaults,
// with the switches thrown either way.
func usualSettings(rng *rand.Rand) settings {
	between := func(lo, hi float64) float64 { return lo + rng.Float64()*(hi-lo) }
	var s settings
	s.maf = DefaultMAFOptions()
	s.maf.SettleTime = between(0, 1)
	s.maf.MinWeight = between(5, 30)
	s.maf.Deadband = between(0.5, 2)
	s.maf.MaxChange = between(4, 15)
	s.maf.Gain = between(0.5, 1)
	s.maf.Smooth = rng.Intn(2) == 0
	s.maf.Taper = rng.Intn(5)
	s.maf.FillGap = rng.Intn(5)
	s.maf.OpenLoop = rng.Intn(5) != 0
	s.maf.WidebandDelay = between(0, 0.5)
	s.maf.MaxTrim = between(15, 35)
	s.knock = DefaultKnockOptions()
	s.knock.MinEvents = 1 + rng.Intn(3)
	s.knock.DeepEvent = between(2, 5)
	s.knock.MinLoad = between(0, 1.2)
	s.knock.MaxChange = between(1, 5)
	s.knock.Step = []float64{0.5, 1}[rng.Intn(2)]
	s.knock.Margin = between(0, 1)
	s.knock.Target = []string{"auto", "base", "learned"}[rng.Intn(3)]
	s.knock.MirrorB = rng.Intn(2) == 0
	s.knock.Advance = rng.Intn(4) != 0
	s.knock.AdvanceStep = between(0.5, 2)
	s.knock.AdvanceTime = between(1, 12)
	s.knock.MinECT = between(60, 85)
	s.boost = DefaultBoostOptions()
	s.boost.MinTPS = between(40, 90)
	s.boost.NearTarget = between(3, 10)
	s.boost.MinWeight = between(2, 15)
	s.boost.Deadband = between(0.5, 3)
	s.boost.Gain = between(0.4, 1)
	s.boost.MaxLower = between(2, 10)
	s.boost.MaxRaise = between(1, 6)
	s.fuel = DefaultFuelOptions()
	s.fuel.Correct = true
	s.fuel.AllowLeaner = rng.Intn(2) == 0
	s.fuel.WidebandDelay = between(0, 0.5)
	s.fuel.MinWeight = between(2, 15)
	s.fuel.Deadband = between(0.5, 3)
	s.fuel.MaxChange = between(2, 8)
	s.fuel.Gain = between(0.4, 1)
	return s
}

// The promises of the four analyses on drives that give them something to
// work with: one to three quiet drives a round, one round in three with a
// single defect in one of the logs that rules out restoring timing, two
// rounds in three with settings a person might choose and the third with
// settings from anywhere in their ranges. Every suggestion is checked as in
// TestAnalysesKeepTheirPromisesOnRandomLogs, and against what the generator
// knows the engine did (see promises.check).
//
// A promise that is never put to the test proves nothing, so the test also
// fails when these drives stop reaching what the promises are about: timing
// restored, duty raised, duty held back by an overshoot, airflow taken out,
// and a point of the MAF curve kept by its power-mode data.
func TestAnalysesKeepTheirPromisesOnQuietDrives(t *testing.T) {
	pr := newPromises(t)
	rng := rand.New(rand.NewSource(20261205))
	rounds := 600
	if testing.Short() {
		rounds = 150
	}
	for round := 0; round < rounds; round++ {
		sc := newScene(rng, pr.cal)
		tr := &truth{cal: pr.cal}
		n, spoilt := 1+rng.Intn(3), -1
		if rng.Intn(3) == 0 {
			spoilt = rng.Intn(n)
		}
		var logs []*logdata.Log
		for k := 0; k < n; k++ {
			d := quietDrive(rng, pr.cal, sc, fmt.Sprintf("drive %d", k+1), k == spoilt)
			tr.drives = append(tr.drives, d)
			logs = append(logs, d.log)
		}
		s := usualSettings(rng)
		if rng.Intn(3) == 0 {
			s = wideSettings(rng)
		}
		pr.check(round, logs, s, tr)
	}
	pr.summary(rounds)
	// How often each thing has to happen in a round, at the least. The
	// figures are a fifth to a third of what this seed gives.
	for _, least := range []struct {
		what   string
		rounds float64 // times per round
	}{
		{"ignition: cells that gain timing", 0.5},
		{"ignition: cells that lose timing", 0.5},
		{"ignition: rounds in which a defect in a log ruled out restoring", 0.05},
		// Duty is raised only where no drive of the round shows knock or a
		// lean mixture at that engine speed, and every row on the cell holds
		// the readings that could (against.go): few cells qualify.
		{"boost: cells that gain duty", 0.03},
		{"boost: cells that lose duty", 0.15},
		{"boost: rounds in which an overshoot kept duty from being raised", 0.05},
		{"boost: rounds in which knock or a lean mixture kept duty from being raised", 0.15},
		{"boost: rounds in which a reading that is missing kept duty from being raised", 0.1},
		{"ignition: rounds in which a reading that is missing kept timing from being restored", 0.04},
		{"airflow: cells that gain airflow", 0.5},
		{"airflow: cells that lose airflow", 0.3},
		{"airflow: cells with power-mode data", 0.5},
		{"airflow: rounds in which closed loop asked for less than the power-mode data supports", 0.03},
		{"airflow: rounds in which a wideband reading that sizes nothing kept a cell", 0.03},
		{"fuelling: cells that get more fuel", 0.5},
		{"fuelling: cells that get less fuel", 0.15},
	} {
		if got, want := pr.reach[least.what], int(least.rounds*float64(rounds)); got < want {
			t.Errorf("%q happened %d time(s) in %d rounds, and at least %d are wanted: the drives no longer put that promise to the test", least.what, got, rounds, want)
		}
	}
}
