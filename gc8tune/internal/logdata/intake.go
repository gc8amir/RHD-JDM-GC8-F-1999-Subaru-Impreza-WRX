package logdata

import (
	"fmt"
	"math"
	"strconv"
)

// intakeTemperatureNote says, for a log that holds intake temperature
// readings, that they are kept as written and are not taken as the
// temperature of the air, with the range they cover. It returns "" for a
// log without such readings.
//
// Nothing in a log shows that an intake temperature sensor is fitted, or
// where it sits: a column of that name does not, and neither does an ECU
// that lists the reading among those it can give. This program's own
// reading of the ECU shows -40 °C for a byte of 0, the lowest it can show
// (ssm/params.go). So no analysis draws a finding about the air's
// temperature from these readings. The one use left is as the number the
// ECU reported, where a tune switches on the intake temperature
// compensation of its boost target (model.Cal.BoostTargetComp); the
// results that use it say so.
func intakeTemperatureNote(l *Log) string {
	c := l.Channel(IAT)
	if c == nil || c.Derived {
		return ""
	}
	lo, hi, n := math.Inf(1), math.Inf(-1), 0
	for _, v := range c.Data {
		if math.IsNaN(v) {
			continue
		}
		lo, hi, n = math.Min(lo, v), math.Max(hi, v), n+1
	}
	if n == 0 {
		return ""
	}
	span := "every reading " + tenths(lo) + " °C"
	if tenths(lo) != tenths(hi) {
		span = "readings from " + tenths(lo) + " to " + tenths(hi) + " °C"
	}
	return fmt.Sprintf("column %q (intake air temperature) is kept as written (%s), but it is not taken as the temperature of the air: nothing in a log shows that a sensor for it is fitted, so no finding about the air's temperature is drawn from it", c.Name, span)
}

// tenths writes a number to a tenth, without a trailing zero.
func tenths(v float64) string {
	r := math.Round(v*10) / 10
	if r == 0 {
		r = 0 // not "-0"
	}
	return strconv.FormatFloat(r, 'f', -1, 64)
}
