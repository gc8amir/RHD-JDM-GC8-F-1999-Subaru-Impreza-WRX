package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
)

// What the stock front oxygen sensor is asked to show on a row under boost
// (protection_evidence.go). It has to read rich where the ECU commanded a
// rich mixture. Where the ECU commanded the stoichiometric mixture, as it
// does under light boost in closed loop, the sensor switching about 0.45 V
// is no hazard: the row clears nothing, for want of a rich command, and that
// is the reason given. Before this was told apart, every row of closed-loop
// cruise above the barometer read as "front sensor not rich under boost".
func TestTheFrontSensorIsAskedToReadRichOnlyWhereARichMixtureWasCommanded(t *testing.T) {
	_, cal := synth(t)
	rs := make([]boostRow, 20)
	for i := range rs {
		rs[i] = boostRow{rpm: 3500, tps: 35, mapv: 125, target: 125, duty: 30}
	}
	row := func(more map[string]func(int) float64) (protectionSignals, float64) {
		l := driveWith("rows", rs, more)
		s := newProtectionSignals(cal, l)
		if s.frontVoltage == nil {
			t.Fatal("the made-up tune should read the front sensor input as the stock narrowband")
		}
		wide, _ := protectionReadings(cal, l, nil)
		return s, at(wide, 10)
	}

	// Closed loop under light boost, the sensor low on this row.
	s, lam := row(map[string]func(int) float64{
		logdata.LambdaTarget: konst(1), logdata.Lambda: konst(1), logdata.O2Front: konst(0.3)})
	if why := s.adverse(10, lam); why != "" {
		t.Errorf("closed loop under light boost with the front sensor at 0.3 V counts as a hazard: %q", why)
	}
	if why := s.clearance(10, lam); !strings.Contains(why, "does not establish enrichment under boost") {
		t.Errorf("closed loop under light boost: the row is held for %q, want the missing rich command", why)
	}

	// A rich command, the sensor low: that is the hazard.
	s, lam = row(map[string]func(int) float64{
		logdata.LambdaTarget: konst(0.8), logdata.Lambda: nil, logdata.O2Front: konst(0.3)})
	if why := s.adverse(10, lam); !strings.Contains(why, "does not show the commanded rich mixture under boost") {
		t.Errorf("0.80 commanded under boost with the front sensor at 0.3 V: adverse is %q", why)
	}

	// The front sensor standing in for a wideband, no commanded mixture in
	// the log: under boost the sensor itself has to read rich.
	for _, tc := range []struct {
		volts float64
		held  bool
	}{{0.3, true}, {0.85, false}} {
		s, lam = row(map[string]func(int) float64{
			logdata.LambdaTarget: nil, logdata.Lambda: nil, logdata.O2Front: konst(tc.volts)})
		why := s.clearanceWith(10, lam, true)
		if tc.held && !strings.Contains(why, "no commanded mixture, and the stock front oxygen sensor does not read rich under boost") {
			t.Errorf("no commanded mixture, front sensor at %.2f V under boost: held for %q", tc.volts, why)
		}
		if !tc.held && why != "" {
			t.Errorf("no commanded mixture, front sensor at %.2f V under boost: held for %q, want it to clear", tc.volts, why)
		}
		// Without the setting such a row clears nothing either way.
		if strict := s.clearance(10, lam); strict == "" {
			t.Errorf("no wideband and no commanded mixture at %.2f V: the row clears with only a wideband counting", tc.volts)
		}
	}
}

// A command a thousandth under the stoichiometric mixture is that mixture as
// a log rounds it, not enrichment. Under boost a row clears a change that
// asks more of the engine only where the ECU commanded a rich mixture: 0.999
// with the wideband on it is held like 1.00, and 0.99 with the wideband on
// it clears, with every other reading in place.
func TestACommandJustUnderStoichiometricIsNoEnrichment(t *testing.T) {
	_, cal := synth(t)
	rs := make([]boostRow, 20)
	for i := range rs {
		rs[i] = boostRow{rpm: 3500, tps: 100, mapv: 160, target: 160, duty: 30}
	}
	for _, tc := range []struct {
		command float64
		held    bool
	}{{1, true}, {0.999, true}, {0.995, true}, {0.99, false}, {0.8, false}} {
		l := driveWith("rows", rs, map[string]func(int) float64{
			logdata.LambdaTarget: konst(tc.command), logdata.Lambda: konst(tc.command), logdata.O2Front: konst(0.85)})
		s := newProtectionSignals(cal, l)
		wide, _ := protectionReadings(cal, l, nil)
		why := s.clearance(10, at(wide, 10))
		if tc.held && !strings.Contains(why, "does not establish enrichment under boost") {
			t.Errorf("commanded %.3f under boost: held for %q, want the missing rich command", tc.command, why)
		}
		if !tc.held && why != "" {
			t.Errorf("commanded %.3f under boost with every reading in place: held for %q", tc.command, why)
		}
	}
}
