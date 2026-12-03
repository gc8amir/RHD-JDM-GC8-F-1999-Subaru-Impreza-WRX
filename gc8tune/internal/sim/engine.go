package sim

import (
	"math"
	"math/rand"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Truth describes how the simulated engine really behaves, as opposed to
// what the tune assumes. The differences are what automatic tuning should
// discover from the logs.
type Truth struct {
	// Airflow is the sensor's real transfer function: the airflow (g/s) that
	// produces a given voltage. Nil means the tune's own curve is exact.
	Airflow func(volts float64) float64
	// KnockLimit is the spark advance (°) above which the engine knocks.
	KnockLimit func(rpm, load float64) float64
	// WGGain and WGSpring describe the turbo: steady boost above atmosphere
	// (kPa) = spool × (WGSpring + WGGain × duty%).
	WGGain, WGSpring float64
	// FuelError is a constant fuel delivery error (0.03 = 3 % rich).
	FuelError float64
	// Wideband adds a wideband lambda channel to the log.
	Wideband bool
	// Baro and Ambient set the weather, kPa and °C.
	Baro, Ambient float64
}

// DefaultTruth is an engine that matches the tune it is given: no MAF
// error, no knock, and a turbo that needs roughly the synthetic tune's
// wastegate duty.
func DefaultTruth() Truth {
	return Truth{
		KnockLimit: func(rpm, load float64) float64 { return 90 },
		WGGain:     1.9,
		WGSpring:   25,
		Baro:       100,
		Ambient:    22,
	}
}

// Segment is one stretch of a drive: engine speed and throttle move linearly
// from the start to the end values over Dur seconds.
type Segment struct {
	Dur        float64
	RPM0, RPM1 float64
	TPS0, TPS1 float64
	Gear       int
}

// Engine simulates the car one time step at a time.
type Engine struct {
	Cal   *model.Cal
	Truth Truth
	Rate  float64 // log samples per second
	Rand  *rand.Rand
	Noise float64 // 1 = normal sensor noise, 0 = none

	// state
	t          float64
	ect        float64
	boost      float64 // kPa above atmosphere, after turbo lag
	stft       float64
	ltft       [4]float64
	o2Rich     bool
	wgInt      float64
	wgTimer    float64
	knockFB    float64
	knockTimer float64
	fine       [8][8]float64
	fineTimer  float64
	iam        float64
	peTimer    float64
	recent     float64 // knock events, decaying count
	quietTime  float64
	lamHist    []float64
	prevTPS    float64
	Events     int // knock events so far
}

// NewEngine prepares a simulation of the given tune.
func NewEngine(cal *model.Cal, truth Truth, seed int64) *Engine {
	iam := 1.0
	return &Engine{Cal: cal, Truth: truth, Rate: 10, Rand: rand.New(rand.NewSource(seed)), Noise: 1, ect: 88, iam: iam}
}

// SetCold starts the simulation with a cold engine.
func (e *Engine) SetCold(ect float64) { e.ect = ect }

// SetIAM sets the ignition advance multiplier.
func (e *Engine) SetIAM(v float64) { e.iam = v }

func (e *Engine) noise(sd float64) float64 {
	if e.Noise == 0 {
		return 0
	}
	return e.Rand.NormFloat64() * sd * e.Noise
}

// trueAirflow is the engine's real air consumption, g/s.
func trueAirflow(rpm, mapKPa, chargeC float64) float64 {
	ve := 0.80 + 0.09*math.Exp(-math.Pow((rpm-4300)/1800, 2)) - 0.05*clamp((rpm-6000)/1500, 0, 1)
	if rpm < 1200 {
		ve -= 0.08 * (1200 - rpm) / 600
	}
	rho := mapKPa * 1000 / (287.05 * (chargeC + 273.15)) // g per litre
	return ve * rho * 0.999 * rpm / 60
}

// voltsFor inverts the real MAF transfer function by bisection.
func (e *Engine) voltsFor(gps float64) float64 {
	lo, hi := 0.0, 5.04
	f := e.Truth.Airflow
	if f == nil {
		f = func(v float64) float64 {
			t := e.Cal.Table(model.MAFScale)
			a, _ := grid.Interp1(t.X, t.Z[0], v)
			return math.Max(0, a-e.Cal.MAFBiasValue())
		}
	}
	if gps >= f(hi) {
		return hi
	}
	for i := 0; i < 40; i++ {
		mid := (lo + hi) / 2
		if f(mid) < gps {
			lo = mid
		} else {
			hi = mid
		}
	}
	return (lo + hi) / 2
}

func ltftRange(gps float64) int {
	switch {
	case gps < 10:
		return 0
	case gps < 20:
		return 1
	case gps < 40:
		return 2
	}
	return 3
}

func fineCell(bounds []float64, v float64) int {
	i := 0
	for i < len(bounds)-1 && v >= bounds[i+1] {
		i++
	}
	return i
}

// Sample is one simulated log row in canonical units.
type Sample map[string]float64

// Step advances the simulation by dt seconds at the given engine speed,
// throttle and gear, and returns the values the ECU would report.
func (e *Engine) Step(dt, rpm, tps float64, gear int) Sample {
	c, tr := e.Cal, e.Truth
	e.t += dt
	if e.ect < 90 {
		e.ect = math.Min(90, e.ect+0.12*dt)
	}
	iat := tr.Ambient + 6 + 0.06*e.boost
	batt := 13.9

	// Wastegate control, as the map descriptions lay it out: start from the
	// base duty and step it towards the target at each update interval.
	target := c.BoostTargetComp(rpm, tps, tr.Baro, math.NaN())
	base, max := c.WGBaseDuty(rpm, tps), c.WGMaxDuty(rpm, tps)
	active := c.Flag("wastegate_enable") && tps > 30 && rpm > 2000 && target > tr.Baro+8
	thr := 1 - math.Exp(-tps/16)
	mapNow := tr.Baro*(0.29+0.71*thr) + e.boost
	if active {
		e.wgTimer += dt
		interval, _ := c.Scalar("wg_update_interval")
		if interval <= 0 {
			interval = 120
		}
		for e.wgTimer >= interval/1000 {
			e.wgTimer -= interval / 1000
			err := target - mapNow
			id := "wg_underboost_step"
			sign := 1.0
			if err < 0 {
				id, sign = "wg_overboost_step", -1
			}
			if st := c.Table(id); st != nil && st.X != nil {
				mag := math.Abs(err)
				// The error axis lists thresholds from large to small; use
				// the step of the first threshold the error reaches.
				step := 0.0
				for i, th := range st.X {
					if mag >= th {
						step = st.Z[0][i]
						break
					}
				}
				e.wgInt += sign * step
			}
		}
	} else {
		e.wgInt, e.wgTimer = 0, 0
	}
	duty := clamp(base+e.wgInt, 0, math.Max(max, 0))
	if active {
		// keep the integral from winding up beyond what the limits allow
		e.wgInt = duty - base
	}

	// Turbo: boost follows the wastegate duty with lag.
	spool := clamp((rpm-2000)/1500, 0, 1) * clamp((tps-20)/40, 0, 1)
	want := spool * (tr.WGSpring + tr.WGGain*duty)
	e.boost += (want - e.boost) * (1 - math.Exp(-dt/0.55))
	if e.boost < 0 {
		e.boost = 0
	}
	mapNow = tr.Baro*(0.29+0.71*thr) + e.boost

	// Air.
	air := trueAirflow(rpm, mapNow, iat+10)
	volts := e.voltsFor(air)
	voltsRead := clamp(volts+e.noise(0.004), 0, 5.04)
	ecuAir := c.Airflow(voltsRead)
	load := c.Load(ecuAir, rpm)

	// Fuel.
	pe := c.PE(rpm, load, tps) == model.PEOn
	if pe {
		e.peTimer += dt
	} else {
		e.peTimer = 0
	}
	inPE := e.peTimer > 0.3
	lamTarget := 1.0
	if inPE {
		lamTarget = c.PETarget(rpm, load)
	}
	rng := ltftRange(ecuAir)
	dfco := tps < 0.5 && rpm > 1800
	closed := !inPE && !dfco && e.ect > 60 && c.Flag("stft_enable")
	if !closed {
		e.stft = 0
	}
	trims := (1 + e.stft/100) * (1 + e.ltft[rng]/100)
	tipIn := (tps - e.prevTPS) / dt
	e.prevTPS = tps
	lam := math.Inf(1)
	if !dfco && ecuAir > 0 {
		lam = lamTarget * (air / ecuAir) / (trims * (1 + tr.FuelError))
		lam *= 1 + 0.05*math.Tanh(tipIn/150) // brief lean spike on tip-in
	}
	if closed {
		rich := lam < 1
		if rich != e.o2Rich {
			// proportional jump when the sensor switches
			if rich {
				e.stft -= 0.8
			} else {
				e.stft += 0.8
			}
			e.o2Rich = rich
		}
		if rich {
			e.stft -= 2.5 * dt
		} else {
			e.stft += 2.5 * dt
		}
		e.stft = clamp(e.stft, -25, 25)
		if c.Flag("learning_enable") {
			e.ltft[rng] = clamp(e.ltft[rng]+0.004*e.stft*dt, -15, 15)
		}
	}

	// Spark and knock.
	rpmB, loadB := c.Table("spark_fine_learn_rpm"), c.Table("spark_fine_learn_load")
	fr, fl := 0, 0
	if rpmB != nil && loadB != nil {
		fr, fl = fineCell(rpmB.Z[0], rpm), fineCell(loadB.Z[0], load)
	}
	spark := c.Spark(rpm, load, e.iam) + e.fine[fr][fl] + e.knockFB
	attack, _ := c.Scalar(model.KnockAttack)
	maxRet, _ := c.Scalar(model.KnockMax)
	decay, _ := c.Scalar("knock_retard_decay")
	excess := spark - tr.KnockLimit(rpm, load)
	knocked := false
	if excess > 0 && rpm > 1000 && !dfco {
		if e.Rand.Float64() < 1-math.Exp(-excess*2.5*dt) {
			knocked = true
		}
	}
	if knocked {
		e.Events++
		e.knockFB = math.Max(maxRet, e.knockFB+attack)
		e.knockTimer = 0
		e.recent++
		e.quietTime = 0
		if c.Flag("learning_enable") {
			e.fine[fr][fl] = math.Max(-6, e.fine[fr][fl]-0.35)
		}
	} else {
		e.knockTimer += dt
		e.quietTime += dt
		if e.knockTimer >= 0.4 && e.knockFB < 0 {
			e.knockFB = math.Min(0, e.knockFB+decay)
			e.knockTimer = 0
		}
	}
	e.recent *= math.Exp(-dt / 8)
	if e.recent > 5 {
		e.iam = math.Max(0, e.iam-1.0/16)
		e.recent = 0
	}
	if e.quietTime > 45 && e.iam < 1 && load > 1.0 {
		e.iam = math.Min(1, e.iam+1.0/16)
		e.quietTime = 0
	}
	e.fineTimer += dt
	if e.fineTimer > 6 && e.knockFB == 0 && e.fine[fr][fl] < 0 && !knocked {
		e.fine[fr][fl] = math.Min(0, e.fine[fr][fl]+0.35)
		e.fineTimer = 0
	}

	// Sensors.
	o2 := 0.45 + 0.4*math.Tanh((1-lam)*40)
	if math.IsInf(lam, 1) {
		o2 = 0.05
	}
	pw := 0.0
	if !dfco {
		lo, _ := c.Scalar("inj_latency_offset")
		ls, _ := c.Scalar("inj_latency_slope")
		pw = (lo - ls*batt) + 5.6*load*c.FuelComp(rpm, load)/lamTarget*trims
	}
	s := Sample{
		logdata.RPM:          rpm + e.noise(4),
		logdata.TPS:          tps,
		logdata.MAFVolts:     voltsRead,
		logdata.MAF:          ecuAir,
		logdata.Load:         load,
		logdata.MAP:          mapNow + e.noise(0.3),
		logdata.Baro:         tr.Baro,
		logdata.ECT:          math.Round(e.ect),
		logdata.IAT:          math.Round(iat),
		logdata.Battery:      batt + e.noise(0.02),
		logdata.Ignition:     spark,
		logdata.Knock:        e.knockFB,
		logdata.FineKnock:    e.fine[fr][fl],
		logdata.IAM:          e.iam,
		logdata.STFT:         e.stft,
		logdata.LTFT:         e.ltft[rng],
		logdata.LambdaTarget: lamTarget,
		logdata.O2Front:      clamp(o2+e.noise(0.01), 0, 1),
		logdata.InjPW:        pw,
		logdata.WGDuty:       duty,
		logdata.WGIntegral:   e.wgInt,
		logdata.BoostTarget:  target,
		logdata.Gear:         float64(gear),
		logdata.Speed:        speedFor(rpm, gear),
	}
	if tr.Wideband {
		// The wideband reports about 0.15 s late.
		e.lamHist = append(e.lamHist, lam)
		n := int(math.Round(0.15 / dt))
		if len(e.lamHist) > n+1 {
			e.lamHist = e.lamHist[len(e.lamHist)-n-1:]
		}
		v := e.lamHist[0]
		if math.IsInf(v, 1) {
			v = 1.5
		}
		s[logdata.Lambda] = clamp(v*(1+e.noise(0.004)), 0.6, 1.5)
	}
	return s
}

func speedFor(rpm float64, gear int) float64 {
	ratios := []float64{0, 13.4, 7.9, 5.6, 4.2, 3.2}
	if gear < 1 || gear >= len(ratios) {
		return 0
	}
	// 1.93 m tyre circumference
	return rpm / ratios[gear] * 1.93 * 60 / 1000
}

// Drive runs the segments in order and returns the log.
func (e *Engine) Drive(name string, segs []Segment) *logdata.Log {
	const inner = 0.02
	l := &logdata.Log{Name: name}
	cols := map[string][]float64{}
	every := int(math.Round(1 / (e.Rate * inner)))
	if every < 1 {
		every = 1
	}
	n := 0
	for _, sg := range segs {
		steps := int(math.Round(sg.Dur / inner))
		for i := 0; i < steps; i++ {
			f := float64(i) / float64(steps)
			rpm := sg.RPM0 + (sg.RPM1-sg.RPM0)*f
			tps := sg.TPS0 + (sg.TPS1-sg.TPS0)*f
			s := e.Step(inner, rpm, tps, sg.Gear)
			n++
			if n%every != 0 {
				continue
			}
			l.Time = append(l.Time, e.t)
			for k, v := range s {
				cols[k] = append(cols[k], v)
			}
		}
	}
	l.Gap = make([]bool, len(l.Time))
	for _, info := range logdata.Known {
		if v, ok := cols[info.Key]; ok {
			l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: v})
		}
	}
	if len(l.Time) > 0 {
		t0 := l.Time[0]
		for i := range l.Time {
			l.Time[i] -= t0
		}
	}
	return l
}

// MixedDrive is a varied drive: idle, part-throttle cruising across the
// rev range, and full-throttle pulls. laps repeats it.
func MixedDrive(laps int) []Segment {
	var s []Segment
	for i := 0; i < laps; i++ {
		s = append(s,
			Segment{Dur: 25, RPM0: 800, RPM1: 800, TPS0: 0.8, TPS1: 0.8, Gear: 0},
			Segment{Dur: 3, RPM0: 800, RPM1: 1800, TPS0: 0.8, TPS1: 9, Gear: 1},
			Segment{Dur: 20, RPM0: 1800, RPM1: 2100, TPS0: 9, TPS1: 10, Gear: 2},
			Segment{Dur: 20, RPM0: 2100, RPM1: 2600, TPS0: 10, TPS1: 13, Gear: 3},
			Segment{Dur: 25, RPM0: 2600, RPM1: 2800, TPS0: 13, TPS1: 16, Gear: 4},
			Segment{Dur: 20, RPM0: 2800, RPM1: 3300, TPS0: 16, TPS1: 21, Gear: 4},
			Segment{Dur: 20, RPM0: 3300, RPM1: 3400, TPS0: 21, TPS1: 27, Gear: 5},
			Segment{Dur: 15, RPM0: 3400, RPM1: 3900, TPS0: 27, TPS1: 34, Gear: 5},
			Segment{Dur: 15, RPM0: 3900, RPM1: 3000, TPS0: 34, TPS1: 40, Gear: 4},
			Segment{Dur: 12, RPM0: 3000, RPM1: 2500, TPS0: 40, TPS1: 12, Gear: 3},
			Segment{Dur: 1, RPM0: 2500, RPM1: 2500, TPS0: 12, TPS1: 100, Gear: 3},
			Segment{Dur: 9, RPM0: 2500, RPM1: 7000, TPS0: 100, TPS1: 100, Gear: 3},
			Segment{Dur: 6, RPM0: 7000, RPM1: 2800, TPS0: 0, TPS1: 0, Gear: 3},
			Segment{Dur: 15, RPM0: 2800, RPM1: 3000, TPS0: 18, TPS1: 22, Gear: 4},
			Segment{Dur: 1, RPM0: 3000, RPM1: 3000, TPS0: 22, TPS1: 100, Gear: 4},
			Segment{Dur: 12, RPM0: 3000, RPM1: 6800, TPS0: 100, TPS1: 100, Gear: 4},
			Segment{Dur: 8, RPM0: 6800, RPM1: 1500, TPS0: 0, TPS1: 0, Gear: 4},
			Segment{Dur: 20, RPM0: 1500, RPM1: 2300, TPS0: 6, TPS1: 11, Gear: 2},
			Segment{Dur: 10, RPM0: 2300, RPM1: 900, TPS0: 4, TPS1: 0.8, Gear: 2},
		)
	}
	return s
}
