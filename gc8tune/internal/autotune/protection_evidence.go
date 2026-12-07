package autotune

import (
	"fmt"
	"math"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// protectionSignals describes the evidence for one recording. Callers qualify
// its oxygen source against the current tune before selecting its engine rows.
type protectionSignals struct {
	cal                                                    *model.Cal
	load                                                   []float64
	feedback, fine, iam                                    []float64
	targetLambda, mapKPA, baro, targetKPA                  []float64
	injectorDuty, frontVoltage                             []float64
	wideband, estimatedTime, learningEnabled, gaugeDerived bool
	// nearTarget is how far above its logged target, in kPa, manifold
	// pressure may read before it speaks against a change: the on-target
	// window of the boost analysis, which is also what against.go counts
	// as boost above its target.
	nearTarget float64
}

func newProtectionSignals(cal *model.Cal, l *logdata.Log) protectionSignals {
	direct := func(key string) []float64 {
		if c := l.Channel(key); c != nil && !c.Derived {
			return c.Data
		}
		return nil
	}
	learning, ok := cal.Scalar("learning_enable")
	s := protectionSignals{cal: cal, feedback: direct(logdata.Knock), fine: direct(logdata.FineKnock), iam: l.EvidenceIAM(),
		targetLambda: direct(logdata.LambdaTarget), wideband: direct(logdata.Lambda) != nil,
		mapKPA: direct(logdata.MAP), targetKPA: direct(logdata.BoostTarget), baro: direct(logdata.Baro),
		injectorDuty: l.Get(logdata.InjDuty), estimatedTime: l.TimeEstimated, learningEnabled: ok && learning == 1,
		nearTarget: DefaultBoostOptions().NearTarget, load: l.Get(logdata.Load)}
	// Mirror the importer's source precedence. A fixed sea-level datum
	// establishes absolute pressure by definition. Reconstructing it from
	// local gauge pressure requires a valid measured atmosphere on that row.
	if c := l.Channel(logdata.MAP); c != nil && c.Derived {
		if direct(logdata.SeaLevelBoost) != nil {
			s.mapKPA = c.Data
		} else if direct(logdata.Boost) != nil && s.baro != nil {
			s.mapKPA, s.gaugeDerived = c.Data, true
		}
	}
	s.frontVoltage = stockFrontVoltage(cal, l)
	return s
}

func inside(v, low, high float64) bool { return v >= low && v <= high }

// richCommand is the commanded lambda below which the ECU is taken to have
// asked for enrichment. A command between it and 1 is the stoichiometric
// mixture as a log rounds it, not a rich one.
const richCommand = 0.995

func (s protectionSignals) pressure(i int) (actual, target, baro float64, ok bool) {
	actual, target, baro = at(s.mapKPA, i), at(s.targetKPA, i), at(s.baro, i)
	return actual, target, baro, inside(actual, 1, 500) && inside(target, 1, 500) && baro > 50 && baro < 110
}

// adverse only reports a measured hazard. An unplaceable row with a known
// hazard can still contradict otherwise clean evidence from the same drive.
//
// A wideband and a pressure sensor do not read to the last digit, and
// neither the mixture nor the boost control holds its target exactly. A
// reading counts as leaner than commanded from leanMin percent, the figure
// from which the fuelling check counts a mixture as lean, and as boost above
// its target beyond the on-target window (nearTarget).
//
// A reading also has to be one of the engine under load. With the throttle
// closed the ECU cuts the fuel and a wideband reads far leaner than the
// stoichiometric mixture the log holds as commanded; the manifold, in
// vacuum, reads above a boost target the wastegate control is not aiming
// at; and at part throttle the logged boost target reads at or above the
// barometer while the manifold does not. So a lean reading counts at a load
// of the fuelling check's HighLoad or more, where the load is not known, or
// where the ECU commanded enrichment; pressure above its target counts
// where the manifold is above the barometer (or the barometer is not
// known); and what is asked of the engine under boost is asked where the
// measured pressure is above the barometer, or the target where the row
// holds no measured pressure. The margin to the fuel cut is still taken
// from the higher of the two.
//
// Without these a change that asks more of the engine was held wherever an
// engine with a wideband was driven. On the simulated drive of the tests
// (TestTheIgnitionSummaryCountsEveryHeldCell), with a wideband on the
// commanded mixture and its noise, cruise in closed loop counted as boost
// without a rich front sensor, the fuel cut with the throttle closed as a
// lean mixture, and not one of the cells that asked for timing back got it.
func (s protectionSignals) adverse(i int, lambda float64) string {
	kn, fine, iam := at(s.feedback, i), at(s.fine, i), at(s.iam, i)
	target := at(s.targetLambda, i)
	underLoad := !(at(s.load, i) < DefaultFuelOptions().HighLoad) || (logdata.ValidLambda(target) && target < richCommand)
	switch {
	case kn < 0 || fine < 0:
		return "recorded feedback knock retard or learned retard"
	case inside(iam, 0, 1) && iam < .999:
		return "ignition advance multiplier below its maximum"
	case underLoad && s.wideband && logdata.ValidLambda(lambda) && logdata.ValidLambda(target) && exceedsPercent((lambda/target-1)*100, leanMin):
		return fmt.Sprintf("measured mixture more than %g %% leaner than commanded under load", leanMin)
	}
	mapv, requested, b, _ := s.pressure(i)
	localAtmosphere := b > 50 && b < 110
	measuredMAP := inside(mapv, 1, 500) && (!s.gaugeDerived || localAtmosphere)
	observedTarget := inside(requested, 1, 500)
	// Comparing two absolute measurements needs no barometer. Reconstructing
	// absolute pressure from gauge boost requires an actual, local reading.
	if measuredMAP && observedTarget && mapv > requested+s.nearTarget+1e-9 && !(localAtmosphere && mapv <= b) {
		return fmt.Sprintf("manifold pressure exceeded the logged boost target by more than %g kPa", s.nearTarget)
	}
	// Either recorded pressure can establish inadequate headroom even when
	// the other is absent. Missing data cannot erase a known hazard.
	peak := 0.0
	if measuredMAP {
		peak = mapv
	}
	if observedTarget {
		peak = math.Max(peak, requested)
	}
	if !localAtmosphere || peak <= b {
		return ""
	}
	if cut := s.cal.BoostCut(b); inside(cut, 1, 1000) && cut-peak < DefaultBoostOptions().LimitGap {
		return "inadequate margin to the fuel-cut pressure at the local barometer reading"
	}
	if !s.boosted(i) {
		return ""
	}
	if idc := at(s.injectorDuty, i); idc >= DefaultFuelOptions().DutyWarn {
		return "insufficient injector duty headroom"
	}
	// The front sensor is asked to read rich only where the ECU commanded a
	// rich mixture. Under light boost in closed loop it commands the
	// stoichiometric one, and the sensor then switches about 0.45 V as it
	// should; a row of that kind clears nothing (clearanceWith asks for a
	// rich command under boost), and it is no hazard either.
	if v := at(s.frontVoltage, i); logdata.ValidLambda(target) && target < richCommand && inside(v, 0, 1.2) && v < DefaultFuelOptions().RichVolts {
		return "stock front oxygen sensor does not show the commanded rich mixture under boost"
	}
	return ""
}

// boosted reports whether the engine was under boost on a row whose
// barometer is known: by the measured manifold pressure, or by the logged
// target where the row holds no measured pressure.
func (s protectionSignals) boosted(i int) bool {
	mapv, requested, b, _ := s.pressure(i)
	if !(b > 50 && b < 110) {
		return false
	}
	if inside(mapv, 1, 500) {
		return mapv > b
	}
	return inside(requested, 1, 500) && requested > b
}

// clearance reports what keeps a row from clearing a change that asks more
// of the engine, or "". Only a qualified wideband counts as the reading of
// the mixture.
func (s protectionSignals) clearance(i int, lambda float64) string {
	return s.clearanceWith(i, lambda, false)
}

// rowHold is clearance for a row whose cells may be read by the ECU below
// wideOnlyRPM: strict is what holds the row where only a wideband counts,
// and low what holds it where the front oxygen sensor counts as well
// (narrowLow, the setting NarrowbandBelow5000). Without the setting the
// two are the same.
func (s protectionSignals) rowHold(i int, lambda float64, narrowLow bool) (strict, low string) {
	strict = s.clearance(i, lambda)
	if strict == "" || !narrowLow {
		return strict, strict
	}
	return strict, s.clearanceWith(i, lambda, true)
}

// clearanceWith is clearance where, with narrow, the stock front oxygen
// sensor stands in for a wideband that is missing: a row then needs that
// sensor's own voltage. Under boost the voltage must read rich where the
// ECU commanded a rich mixture (adverse) and where the log holds no
// command (below); in power mode the fuelling check's rule holds the cell
// where it does not (against.go, mixture).
func (s protectionSignals) clearanceWith(i int, lambda float64, narrow bool) string {
	if reason := s.adverse(i, lambda); reason != "" {
		return reason
	}
	if !s.learningEnabled {
		return "knock learning is disabled or unconfirmed in the current tune"
	}
	if s.estimatedTime {
		return "estimated timestamps cannot establish simultaneous protection readings"
	}
	if at(s.feedback, i) != 0 || !inside(at(s.fine, i), 0, 45) || !inside(at(s.iam, i), .999, 1) {
		return "knock or full-scale ignition multiplier evidence is missing or unqualified"
	}
	targetLambda := at(s.targetLambda, i)
	if !s.wideband || !logdata.ValidLambda(lambda) || !logdata.ValidLambda(targetLambda) {
		if !narrow {
			return "qualified wideband or logged commanded lambda is missing or implausible"
		}
		if !inside(at(s.frontVoltage, i), 0, 1.2) {
			return "qualified wideband or logged commanded lambda is missing or implausible, and the row holds no stock front oxygen sensor voltage"
		}
	}
	pressure, _, baro, ok := s.pressure(i)
	if !ok {
		return "measured absolute pressure, local barometer or logged boost target is missing or implausible"
	}
	if pressure > baro {
		if targetLambda >= richCommand {
			return "the logged command does not establish enrichment under boost"
		}
		// With the front sensor standing in, a row may hold no logged
		// command at all. Nothing then says that the ECU asked for a rich
		// mixture under boost, so the sensor itself has to read rich.
		if !logdata.ValidLambda(targetLambda) && !(at(s.frontVoltage, i) >= DefaultFuelOptions().RichVolts) {
			return "the log holds no commanded mixture, and the stock front oxygen sensor does not read rich under boost"
		}
		if !inside(s.cal.BoostCut(baro), 1, 1000) {
			return "local fuel-cut pressure is unconfirmed"
		}
		if !inside(at(s.injectorDuty, i), 0.01, 100) {
			return "injector duty headroom is unconfirmed"
		}
	}
	return ""
}

// protectionReadings keeps asynchronous wideband samples aligned to engine
// rows. A side row can also carry an observed hazard, e.g. both measured
// pressures above the local cut without RPM or throttle. Its cell is unknown.
func protectionReadings(cal *model.Cal, full *logdata.Log, rows []int) ([]float64, string) {
	delay := 0.0
	if full.WidebandDelay != nil {
		delay = *full.WidebandDelay
	}
	_, _, _, qualified := full.WidebandEvidence(delay)
	if rows == nil {
		return qualified, ""
	}
	signals := newProtectionSignals(cal, full)
	next := 0
	for i := range full.Time {
		if next < len(rows) && rows[next] == i {
			next++
			continue
		}
		if reason := signals.adverse(i, at(qualified, i)); reason != "" {
			return logdata.Pick(qualified, rows), reason
		}
	}
	return logdata.Pick(qualified, rows), ""
}
