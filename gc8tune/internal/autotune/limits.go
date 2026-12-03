package autotune

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The settings of an analysis arrive as numbers somebody typed. Each one is
// held to a range here before the analysis runs, for two reasons.
//
// A slip of the keyboard must not turn a correction around. A minus sign in
// front of a per-pass limit or of the share that is applied would otherwise
// add wastegate duty where the ECU was taking it away, add timing where the
// engine knocked, or take fuel away where the mixture read lean.
//
// And one pass must stay a small step, whatever is typed. The upper ends are
// wider than the defaults but not open.
//
// A setting outside its range is moved to the nearest end of the range, and
// the analysis says so in a note, so the result on screen is never the
// product of a setting nobody can see.
type limiter struct{ notes []string }

func (l *limiter) num(label string, v *float64, lo, hi float64) {
	x, y := *v, *v
	switch {
	case math.IsNaN(x), x < lo:
		y = lo
	case x > hi:
		y = hi
	default:
		return
	}
	*v = y
	l.notes = append(l.notes, fmt.Sprintf("%s: %s is outside %s to %s, so %s was used", label, plainNum(x), plainNum(lo), plainNum(hi), plainNum(y)))
}

func (l *limiter) whole(label string, v *int, lo, hi int) {
	x, y := *v, *v
	switch {
	case x < lo:
		y = lo
	case x > hi:
		y = hi
	default:
		return
	}
	*v = y
	l.notes = append(l.notes, fmt.Sprintf("%s: %d is outside %d to %d, so %d was used", label, x, lo, hi, y))
}

func (l *limiter) choice(label string, v *string, fallback string, allowed ...string) {
	for _, a := range allowed {
		if *v == a {
			return
		}
	}
	if *v != "" {
		l.notes = append(l.notes, fmt.Sprintf("%s: %q is not one of the choices, so %q was used", label, *v, fallback))
	}
	*v = fallback
}

// report adds one note that lists every setting that was moved.
func (l *limiter) report(p *Proposal) {
	if len(l.notes) == 0 {
		return
	}
	p.find(Warn, "Settings outside their limits", "%s. The results below were worked out with the values named here.", strings.Join(l.notes, "; "))
}

func plainNum(x float64) string {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return "a value that is not a number"
	}
	return strconv.FormatFloat(x, 'f', -1, 64)
}

func (o *MAFOptions) limit() *limiter {
	l := &limiter{}
	l.num("Coolant temperature needed (°C)", &o.MinECT, 0, 110)
	l.num("Throttle transient above (%/s)", &o.MaxTPSRate, 1, 200)
	l.num("Airflow transient above (share/s)", &o.MaxAirRate, 0.01, 5)
	l.num("Steady running required (s)", &o.SettleTime, 0, 10)
	l.num("Samples needed on a cell", &o.MinWeight, 5, 1e6)
	l.num("Leave alone below (%)", &o.Deadband, 0, 20)
	l.num("Largest change per pass (%)", &o.MaxChange, 0, 25)
	l.num("Share of the error applied", &o.Gain, 0, 1)
	l.whole("Fade out beyond the data (cells)", &o.Taper, 0, 8)
	l.whole("Bridge gaps up to (cells)", &o.FillGap, 0, 8)
	l.num("Wideband delay (s)", &o.WidebandDelay, 0, 2)
	l.num("Ignore trims beyond (%)", &o.MaxTrim, 5, 40)
	return l
}

func (o *KnockOptions) limit() *limiter {
	l := &limiter{}
	l.whole("Knock events needed on a cell", &o.MinEvents, 1, 50)
	l.num("A single event is enough from (°)", &o.DeepEvent, 0.5, 20)
	l.num("Ignore below load (g/rev)", &o.MinLoad, 0, 2)
	l.num("Most timing removed per pass (°)", &o.MaxChange, 0, 10)
	l.num("Step of a change (°)", &o.Step, 0.1, 5)
	l.num("Extra margin (°)", &o.Margin, 0, 5)
	l.choice("Take the timing from", &o.Target, "auto", "auto", "base", "learned")
	l.num("Timing restored per pass (°)", &o.AdvanceStep, 0.1, 2)
	l.num("Knock-free running needed (s)", &o.AdvanceTime, 1, 600)
	l.num("Counts as warm from (°C)", &o.MinECT, 0, 110)
	return l
}

func (o *BoostOptions) limit() *limiter {
	l := &limiter{}
	l.num("Judge above throttle (%)", &o.MinTPS, 10, 100)
	l.num("On target within (kPa)", &o.NearTarget, 1, 20)
	l.num("Pressure transient above (kPa/s)", &o.MaxRate, 1, 200)
	l.num("Samples needed on a cell", &o.MinWeight, 2, 1e6)
	l.num("Leave alone below (% duty)", &o.Deadband, 0, 20)
	l.num("Share of the correction applied", &o.Gain, 0, 1)
	l.num("Largest reduction per pass (% duty)", &o.MaxLower, 0, 20)
	l.num("Largest increase per pass (% duty)", &o.MaxRaise, 0, 6)
	l.num("Report overshoot above (kPa)", &o.Overshoot, 2, 50)
	l.num("Warn within this of fuel cut (kPa)", &o.LimitGap, 0, 50)
	return l
}

func (o *FuelOptions) limit() *limiter {
	l := &limiter{}
	l.num("Wideband delay (s)", &o.WidebandDelay, 0, 2)
	l.num("Samples needed on a cell", &o.MinWeight, 2, 1e6)
	l.num("Leave alone below (%)", &o.Deadband, 0, 20)
	l.num("Largest change per pass (%)", &o.MaxChange, 0, 10)
	l.num("Share of the error applied", &o.Gain, 0, 1)
	l.num("High load from (g/rev)", &o.HighLoad, 0.3, 4)
	l.num("Narrow-band should read above (V)", &o.RichVolts, 0.3, 1)
	l.num("Report injector duty above (%)", &o.DutyWarn, 50, 100)
	return l
}
