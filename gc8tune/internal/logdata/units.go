package logdata

import (
	"fmt"
	"sort"
	"strings"
)

// conversion turns a value in a source unit into the canonical unit.
type conversion func(float64) float64

func scale(k float64) conversion       { return func(v float64) float64 { return v * k } }
func affine(k, off float64) conversion { return func(v float64) float64 { return v*k + off } }

var identity conversion = func(v float64) float64 { return v }

// StoichAFR is the gasoline stoichiometric air/fuel ratio used to convert an
// AFR reading into lambda. Wideband controllers that display "AFR" compute it
// as lambda x 14.7 regardless of the fuel in the tank, so dividing by the same
// constant recovers the lambda they measured.
const StoichAFR = 14.7

// normUnit brings a unit as written to one spelling. The longer words come
// first: the replacer takes the first that fits, and "deg" in front of
// "degrees" would leave "°rees".
func normUnit(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.NewReplacer(" ", "", "º", "°", "degrees", "°", "degree", "°", "deg", "°", "celsius", "c", "fahrenheit", "f",
		"percent", "%", "pct", "%", "²", "2").Replace(u)
	switch u {
	case "-", "--", "n/a", "na", "none", "unitless":
		return "" // a way of writing "no unit"
	}
	return u
}

// How a pressure unit says what the pressure is measured from.
const (
	pressUnstated = iota
	pressAbsolute
	pressGauge
	pressSeaLevel
)

var pressureBases = []struct {
	unit string
	kPa  float64
	name string
}{
	{"kpa", 1, "kPa"}, {"psi", 6.894757, "psi"}, {"bar", 100, "bar"}, {"mbar", 0.1, "mbar"}, {"hpa", 0.1, "hPa"},
	{"mmhg", 0.1333224, "mmHg"}, {"torr", 0.1333224, "Torr"}, {"inhg", 3.386389, "inHg"},
	{"kg/cm2", 98.0665, "kg/cm²"}, {"kgf/cm2", 98.0665, "kg/cm²"}, {"kg/cm^2", 98.0665, "kg/cm²"}, {"kgf/cm^2", 98.0665, "kg/cm²"},
	{"atm", 101.325, "atm"}, {"pa", 0.001, "Pa"},
}

func init() {
	// The longest spelling first, so that "mbar" is not read as "m" + "bar"
	// and "kpa" not as "k" + "pa".
	sort.SliceStable(pressureBases, func(i, j int) bool { return len(pressureBases[i].unit) > len(pressureBases[j].unit) })
}

// pressureUnit reads a pressure unit (after normUnit): its factor to kPa, its
// name for a note, and whether the unit itself says absolute ("psia", "psi
// absolute", "bar abs"), local gauge ("psig", "psi relative", "bar gauge")
// or fixed sea level ("psi relative sea level").
func pressureUnit(u string) (kPa float64, name string, kind int, ok bool) {
	for _, b := range pressureBases {
		if !strings.HasPrefix(u, b.unit) {
			continue
		}
		switch strings.Trim(u[len(b.unit):], "()") {
		case "":
			return b.kPa, b.name, pressUnstated, true
		case "a", "abs", "absolute":
			return b.kPa, b.name, pressAbsolute, true
		case "g", "gauge", "gage", "rel", "relative":
			return b.kPa, b.name, pressGauge, true
		case "relativesealevel":
			return b.kPa, b.name, pressSeaLevel, true
		}
	}
	return 0, "", pressUnstated, false
}

// isUnit reports whether u (after normUnit) is a unit this program knows.
func isUnit(u string) bool {
	if knownUnits[u] {
		return true
	}
	_, _, _, ok := pressureUnit(u)
	return ok
}

// pressureKey settles which pressure channel a column is when its unit says
// absolute or gauge. A gauge pressure under a name for the manifold pressure
// is the pressure relative to atmosphere, and the other way round; converting
// it as it stands would be wrong by a whole atmosphere. Where the name spells
// out the opposite of the unit, or the channel has no gauge form, the column
// is not used.
func pressureKey(key, original, name, units string) (string, string, error) {
	_, _, kind, ok := pressureUnit(normUnit(units))
	n := strings.ToLower(name)
	saysAbs := strings.Contains(n, "absolute") || strings.Contains(n, " abs")
	const fixedNote = "pressure relative to a fixed 101.325 kPa sea-level reference"
	if kind == pressSeaLevel {
		manifold := key == MAP || key == Boost || key == SeaLevelBoost
		manifoldSource := original == "" || original == MAP || original == Boost || original == SeaLevelBoost
		if manifold && manifoldSource && !saysAbs {
			return SeaLevelBoost, fixedNote, nil
		}
		return "", "", fmt.Errorf("the unit %q states a fixed sea-level reference inconsistent with this channel", units)
	}
	// Normalized exports state the datum in the channel name and use plain kPa.
	// A manual assignment cannot grant that datum to an ordinary gauge or
	// discard the stated reference from a normalized source.
	if key == SeaLevelBoost || original == SeaLevelBoost {
		if original == key && ok && kind == pressUnstated {
			return SeaLevelBoost, fixedNote, nil
		}
		return "", "", fmt.Errorf("the source name and unit %q must support the fixed sea-level pressure reference", units)
	}
	if !ok || kind == pressUnstated {
		return key, "", nil
	}
	saysRel := strings.Contains(n, "relative") || strings.Contains(n, "gauge") || strings.Contains(n, "gage")
	switch {
	case key == MAP && kind == pressGauge:
		if saysAbs {
			return "", "", fmt.Errorf("the name says absolute pressure and the unit %q says gauge pressure", units)
		}
		return Boost, "the unit says gauge pressure, so the column was read as pressure relative to atmosphere", nil
	case key == Boost && kind == pressAbsolute:
		if saysRel {
			return "", "", fmt.Errorf("the name says pressure relative to atmosphere and the unit %q says absolute pressure", units)
		}
		return MAP, "the unit says absolute pressure, so the column was read as manifold absolute pressure", nil
	case (key == BoostTarget || key == Baro) && kind == pressGauge:
		return "", "", fmt.Errorf("the unit %q says gauge pressure, and this channel is an absolute pressure", units)
	}
	return key, "", nil
}

// converter returns how to bring a column with the given units to the
// canonical units of key. ok is false when the units are recognised as
// something this tool does not know how to convert, in which case the column
// must not be used under that key.
func converter(key, units string) (conv conversion, note string, ok bool) {
	u := normUnit(units)
	any := func(list ...string) bool {
		for _, x := range list {
			if u == x {
				return true
			}
		}
		return false
	}
	pressure := func() (conversion, string, bool) {
		if u == "" {
			return identity, "", true
		}
		// Absolute or gauge is settled by pressureKey before this is called.
		k, name, _, ok := pressureUnit(u)
		switch {
		case !ok:
			return nil, "", false
		case k == 1:
			return identity, "", true
		}
		return scale(k), name + "→kPa", true
	}
	temperature := func() (conversion, string, bool) {
		switch {
		case any("°c", "c", ""):
			return identity, "", true
		case any("°f", "f"):
			return affine(5.0/9.0, -32*5.0/9.0), "°F→°C", true
		}
		return nil, "", false
	}
	switch key {
	case MAP, Boost, SeaLevelBoost, Baro, BoostTarget:
		return pressure()
	case ECT, IAT:
		return temperature()
	case Speed:
		switch {
		case any("km/h", "kph", "kmh", ""):
			return identity, "", true
		case any("mph"):
			return scale(1.609344), "mph→km/h", true
		}
		return nil, "", false
	case Lambda, ControllerLambda, UnspecifiedLambda, FrontLambda, DiagnosticLambda, LambdaTarget:
		switch {
		case any("λ", "lambda", "la", ""):
			return identity, "", true
		case any("afr", "a/f", ":1", "afr(gasoline)"):
			return scale(1 / StoichAFR), fmt.Sprintf("AFR→λ (÷%.1f)", StoichAFR), true
		}
		return nil, "", false
	case MAF:
		switch {
		case any("g/s", "gps", "grams/s", "g/sec", ""):
			return identity, "", true
		case any("lb/min", "lbs/min"):
			return scale(7.559873), "lb/min→g/s", true
		case any("kg/h", "kg/hr"):
			return scale(1000.0 / 3600.0), "kg/h→g/s", true
		}
		return nil, "", false
	case Load:
		if any("g/rev", "g/r", "") {
			return identity, "", true
		}
		return nil, "", false
	case IAM:
		switch {
		case any("%"):
			return scale(0.01), "%→fraction", true
		case any("0..16", "0-16", "0–16", "0to16"):
			return scale(1.0 / 16), "0..16→fraction", true
		case any("fraction", "multiplier", "0..1", "0-1", "0–1", "0to1", "", "raw", "count", "counts", "estimate"):
			return identity, "", true
		}
		return nil, "", false
	case InjPW:
		switch {
		case any("ms", "msec", ""):
			return identity, "", true
		case any("us", "µs", "usec"):
			return scale(0.001), "µs→ms", true
		}
		return nil, "", false
	case RPM:
		if any("rpm", "r/min", "1/min", "") {
			return identity, "", true
		}
		return nil, "", false
	case TPS, STFT, LTFT, InjDuty, WGDuty, WGIntegral, WGMaxDuty, IdleDuty:
		if any("%", "") {
			return identity, "", true
		}
		return nil, "", false
	case MAFVolts, O2Front, FrontControllerVolts, Battery:
		switch {
		case any("v", "volts", "volt", ""):
			return identity, "", true
		case any("mv"):
			return scale(0.001), "mV→V", true
		}
		return nil, "", false
	case Ignition, IgnBase, Knock, FineKnock:
		if any("°", "°btdc", "°ca", "°atdc", "") {
			if u == "°atdc" && (key == Ignition || key == IgnBase) {
				return scale(-1), "°ATDC→°BTDC", true
			}
			return identity, "", true
		}
		return nil, "", false
	}
	return identity, "", true
}
