package logdata

import (
	"fmt"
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

func normUnit(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	u = strings.NewReplacer(" ", "", "º", "°", "deg", "°", "degrees", "°", "celsius", "c", "fahrenheit", "f").Replace(u)
	return u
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
		switch {
		case any("kpa", ""):
			return identity, "", true
		case any("psi", "psig", "psia"):
			return scale(6.894757), "psi→kPa", true
		case any("bar"):
			return scale(100), "bar→kPa", true
		case any("mbar", "hpa"):
			return scale(0.1), "mbar→kPa", true
		case any("mmhg"):
			return scale(0.1333224), "mmHg→kPa", true
		case any("inhg"):
			return scale(3.386389), "inHg→kPa", true
		case any("kg/cm2", "kgf/cm2", "kg/cm^2"):
			return scale(98.0665), "kg/cm²→kPa", true
		}
		return nil, "", false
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
	case MAP, Boost, Baro, BoostTarget:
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
	case Lambda, LambdaTarget:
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
		// Reported either as a 0..1 multiplier or as a percentage.
		if any("%") {
			return scale(0.01), "%→fraction", true
		}
		return identity, "", true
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
	case MAFVolts, O2Front, Battery:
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
