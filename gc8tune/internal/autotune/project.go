package autotune

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Names of the tunes a projection compares.
const (
	TuneCurrent   = "current"
	TuneDraft     = "draft"
	TuneReference = "reference"
)

// Quantity is one thing a projection works out along a log.
type Quantity struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Units string `json:"units"`
	Note  string `json:"note,omitempty"`
}

// Quantities lists what Project computes, in display order.
var Quantities = []Quantity{
	{"airflow", "Airflow the ECU calculates", "g/s", "MAF calibration applied to the logged sensor voltage"},
	{"load", "Engine load", "g/rev", "airflow per revolution, after the load limit"},
	{"spark", "Spark advance from the maps", "°", "base + learned × logged IAM, before temperature and knock corrections"},
	{"lambda", "Commanded lambda", "λ", "1.0 in closed loop, the power-mode target otherwise"},
	{"fuel", "Fuel delivered relative to the current tune", "%", "combined effect of airflow, fuel compensation and target changes; 0 = no change"},
	{"boostTarget", "Boost target", "kPa", "with atmospheric and intake temperature compensation"},
	{"wgBase", "Wastegate base duty", "%", ""},
}

// DeltaStat summarises how one quantity differs between two tunes over a log.
type DeltaStat struct {
	Key      string  `json:"key"`
	Against  string  `json:"against"` // the tune the draft is compared with
	Mean     float64 `json:"mean"`    // mean of (draft − other)
	Min      float64 `json:"min"`
	Max      float64 `json:"max"`
	MinAt    float64 `json:"minAt"` // log time of the minimum, s
	MaxAt    float64 `json:"maxAt"`
	Changed  float64 `json:"changed"`  // share of the log (0..1) where the two differ noticeably
	MaxRPM   float64 `json:"maxRpm"`   // operating point at the largest absolute difference
	MaxLoad  float64 `json:"maxLoad"`  // load there, from the other tune
	MaxValue float64 `json:"maxValue"` // the largest absolute difference, signed
}

// Projection is what each tune would have looked up, sample by sample, had
// it been in the ECU during a logged drive.
type Projection struct {
	Log        string                          `json:"log"`
	Time       []float64                       `json:"time"`
	Tunes      []string                        `json:"tunes"`
	Quantities []Quantity                      `json:"quantities"`
	Series     map[string]map[string][]float64 `json:"series"` // quantity → tune → values
	Stats      []DeltaStat                     `json:"stats"`
	Notes      []string                        `json:"notes"`
}

// Project replays a log through several tunes. It answers "what would the
// ECU have looked up at each moment of this drive" for each of them, so that
// a draft can be compared with the current tune and the reference before it
// is written.
//
// This is table lookup on recorded conditions, not an engine simulation: the
// engine would respond to different fuel, spark or boost, and the log cannot
// show that. What it does show reliably is where on the maps the drive went
// and how the looked-up values change there.
func Project(l *logdata.Log, tunes map[string]*model.Cal) (*Projection, error) {
	cur := tunes[TuneCurrent]
	if cur == nil || !cur.Supported() {
		return nil, fmt.Errorf("no current tune to project from")
	}
	rpm, tps := l.Get(logdata.RPM), l.Get(logdata.TPS)
	if rpm == nil {
		return nil, fmt.Errorf("%s has no engine speed channel", l.Name)
	}
	n := l.Len()
	p := &Projection{Log: l.Name, Time: l.Time, Quantities: Quantities, Series: map[string]map[string][]float64{}}
	for _, name := range []string{TuneCurrent, TuneDraft, TuneReference} {
		if c := tunes[name]; c != nil && c.Supported() {
			p.Tunes = append(p.Tunes, name)
		}
	}
	for _, q := range Quantities {
		p.Series[q.Key] = map[string][]float64{}
		for _, t := range p.Tunes {
			s := make([]float64, n)
			for i := range s {
				s[i] = math.NaN()
			}
			p.Series[q.Key][t] = s
		}
	}
	volts, air, loadLog := l.Get(logdata.MAFVolts), l.Get(logdata.MAF), l.Get(logdata.Load)
	iam, baro, iat, lamT := l.Get(logdata.IAM), l.Get(logdata.Baro), l.Get(logdata.IAT), l.Get(logdata.LambdaTarget)
	switch {
	case volts != nil:
	case air != nil:
		p.Notes = append(p.Notes, "MAF voltage was not logged. It was worked back from the logged airflow through the current tune's MAF curve, which assumes the log was recorded with the current tune.")
	case loadLog != nil:
		p.Notes = append(p.Notes, "Neither MAF voltage nor airflow was logged, so the effect of MAF calibration changes on load cannot be shown; the logged load is used for every tune.")
	default:
		p.Notes = append(p.Notes, "The log has no airflow or load channel; only quantities that depend on engine speed and throttle are projected.")
	}
	// A MAF limit of 0 is applied as it stands, as in the draft checks. A
	// tune that holds one is then shown with no air at all, and the note
	// says why.
	var zeroLimit []string
	for _, name := range p.Tunes {
		if lim, ok := tunes[name].Scalar(model.MAFLimit); ok && lim <= 0 {
			zeroLimit = append(zeroLimit, "the "+name+" tune")
		}
	}
	if len(zeroLimit) > 0 && (volts != nil || air != nil) {
		p.Notes = append(p.Notes, fmt.Sprintf("A MAF limit of 0 is held in %s. It is applied as it stands, as the largest airflow the sensor is taken to read, so such a tune is shown working with no air at all, with its load and its maps read at that. If the ECU reads 0 as \"no limit\" instead, its airflow is that of the MAF curve alone. This program does not know which.", andList(zeroLimit)))
	}
	if iam == nil {
		p.Notes = append(p.Notes, "The ignition advance multiplier was not logged; spark is shown at full multiplier (1.0).")
	}
	if tps == nil {
		p.Notes = append(p.Notes, "Throttle position was not logged; boost target, wastegate duty and power-mode entry are not projected.")
	}
	// Rows on which a boost target is projected with an intake temperature
	// reading at hand.
	iatRows := 0
	for i := 0; i < n; i++ {
		if nan(rpm[i]) || rpm[i] < 300 {
			continue
		}
		// Sensor voltage at this sample, the common input of every tune.
		v := at(volts, i)
		if nan(v) && air != nil && !nan(air[i]) {
			if pos, ok := cur.MAFPosition(air[i]); ok {
				if t := cur.Table(model.MAFScale); t != nil && pos.Index+1 < len(t.X) {
					v = t.X[pos.Index] + (t.X[pos.Index+1]-t.X[pos.Index])*pos.Frac
				}
			}
		}
		im := 1.0
		if iam != nil && !nan(iam[i]) {
			im = iam[i]
		}
		b, ia, tp := at(baro, i), at(iat, i), at(tps, i)
		if !nan(tp, ia) {
			iatRows++
		}
		loggedPE := lamT != nil && !nan(lamT[i]) && lamT[i] < 0.995
		type point struct{ air, load, lam, fc float64 }
		pts := map[string]point{}
		for _, name := range p.Tunes {
			c := tunes[name]
			pt := point{air: math.NaN(), load: math.NaN(), lam: math.NaN(), fc: math.NaN()}
			if !nan(v) {
				pt.air = c.Airflow(v)
				pt.load = c.Load(pt.air, rpm[i])
			} else if loadLog != nil && !nan(loadLog[i]) {
				pt.load = loadLog[i]
				if lim := c.LoadCap(rpm[i]); !nan(lim) && pt.load > lim {
					pt.load = lim
				}
			}
			p.Series["airflow"][name][i] = pt.air
			p.Series["load"][name][i] = pt.load
			if !nan(pt.load) {
				p.Series["spark"][name][i] = c.Spark(rpm[i], pt.load, im)
				pt.fc = c.FuelComp(rpm[i], pt.load)
				if !nan(tp) {
					switch c.PE(rpm[i], pt.load, tp) {
					case model.PEOn:
						pt.lam = c.PETarget(rpm[i], pt.load)
					case model.PEOff:
						pt.lam = 1
					case model.PEMaybe:
						// One threshold met: follow what the log shows the ECU
						// actually did, otherwise assume enrichment.
						if lamT != nil && !loggedPE {
							pt.lam = 1
						} else {
							pt.lam = c.PETarget(rpm[i], pt.load)
						}
					}
				}
				p.Series["lambda"][name][i] = pt.lam
			}
			if !nan(tp) {
				p.Series["boostTarget"][name][i] = c.BoostTargetComp(rpm[i], tp, b, ia)
				p.Series["wgBase"][name][i] = c.WGBaseDuty(rpm[i], tp)
			}
			pts[name] = pt
		}
		// Fuel delivered, relative to the current tune.
		c0 := pts[TuneCurrent]
		for _, name := range p.Tunes {
			pt := pts[name]
			if nan(pt.air, c0.air, pt.fc, c0.fc, pt.lam, c0.lam) || c0.air <= 0 || c0.fc <= 0 || pt.lam <= 0 {
				continue
			}
			p.Series["fuel"][name][i] = ((pt.air/c0.air)*(pt.fc/c0.fc)*(c0.lam/pt.lam) - 1) * 100
		}
	}
	// A tune that switches on the intake temperature compensation of the
	// boost target has it read at the intake temperature as logged, the
	// number the ECU reported. That number is not taken as the temperature
	// of the air (logdata/intake.go), and the note says so.
	var withIAT []string
	for _, name := range p.Tunes {
		if tunes[name].BoostIATCompOn() {
			withIAT = append(withIAT, "the "+name+" tune")
		}
	}
	if iatRows > 0 && len(withIAT) > 0 {
		who, verb, them := andList(withIAT), "switches", "it"
		if len(withIAT) > 1 {
			verb, them = "switch", "them"
		}
		p.Notes = append(p.Notes, fmt.Sprintf("%s%s %s on the intake temperature compensation of the boost target. The boost target shown for %s is read at the intake temperature as logged, on %d row(s). That reading is not taken as the temperature of the air: it stands for the number the ECU reported, and whether the ECU's compensation works from that same number is not known.", strings.ToUpper(who[:1]), who[1:], verb, them, iatRows))
	}
	// Statistics: draft against current and against reference.
	if has(p.Tunes, TuneDraft) {
		for _, other := range []string{TuneCurrent, TuneReference} {
			if !has(p.Tunes, other) {
				continue
			}
			for _, q := range Quantities {
				if q.Key == "fuel" && other == TuneCurrent {
					// already a difference against the current tune
					p.Stats = append(p.Stats, stat(q.Key, other, l, rpm, p.Series[q.Key][TuneDraft], nil, p.Series["load"][other]))
					continue
				}
				p.Stats = append(p.Stats, stat(q.Key, other, l, rpm, p.Series[q.Key][TuneDraft], p.Series[q.Key][other], p.Series["load"][other]))
			}
		}
	}
	sort.SliceStable(p.Stats, func(i, j int) bool { return p.Stats[i].Against < p.Stats[j].Against })
	return p, nil
}

func has(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// stat summarises a − b over the log (b nil = a is already a difference).
func stat(key, against string, l *logdata.Log, rpm, a, b, load []float64) DeltaStat {
	st := DeltaStat{Key: key, Against: against, Min: math.Inf(1), Max: math.Inf(-1)}
	tol := map[string]float64{"airflow": 0.05, "load": 0.005, "spark": 0.05, "lambda": 0.002, "fuel": 0.2, "boostTarget": 0.3, "wgBase": 0.1}[key]
	var sum, cnt, chg float64
	for i := range a {
		d := a[i]
		if b != nil {
			d = a[i] - b[i]
		}
		if nan(d) {
			continue
		}
		sum += d
		cnt++
		if math.Abs(d) > tol {
			chg++
		}
		if d < st.Min {
			st.Min, st.MinAt = d, l.Time[i]
		}
		if d > st.Max {
			st.Max, st.MaxAt = d, l.Time[i]
		}
		if math.Abs(d) > math.Abs(st.MaxValue) {
			st.MaxValue, st.MaxRPM, st.MaxLoad = d, rpm[i], at(load, i)
			if nan(st.MaxLoad) {
				st.MaxLoad = 0
			}
		}
	}
	if cnt == 0 {
		st.Min, st.Max = 0, 0
		return st
	}
	st.Mean, st.Changed = sum/cnt, chg/cnt
	return st
}
