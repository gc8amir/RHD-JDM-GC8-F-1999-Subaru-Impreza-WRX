package autotune

import (
	"crypto/sha256"
	"fmt"
	"math"

	"gc8tune/internal/grid"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// WidebandTuneFingerprint identifies the exact baseline used for this analysis.
func WidebandTuneFingerprint(cal *model.Cal) string {
	if cal == nil || cal.Tune == nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(cal.Tune.Bytes()))
}

// FrontWidebandFingerprint ties the operator's verification to the actual
// tune. A compatible ECU ID alone says nothing about the conversion curve.
func FrontWidebandFingerprint(cal *model.Cal) string {
	if cal == nil {
		return ""
	}
	if on, ok := cal.Scalar(model.WidebandOn); !ok || on != 1 {
		return ""
	}
	t := cal.Table("wideband_cal")
	if t == nil || len(t.Z) != 1 || len(t.X) < 2 || len(t.X) != len(t.Z[0]) {
		return ""
	}
	y := t.Z[0]
	sign := y[len(y)-1] - y[0]
	if sign == 0 {
		return ""
	}
	for i, v := range y {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || math.IsNaN(t.X[i]) || math.IsInf(t.X[i], 0) {
			return ""
		}
		if i > 0 && (t.X[i] <= t.X[i-1] || (v-y[i-1])*sign < 0) {
			return ""
		}
	}
	return WidebandTuneFingerprint(cal)
}

// A verified drive carries its own controller delay. Only synthetic in-memory
// measurements use the analysis setting when they have no installation record.
func mixtureDelay(l *logdata.Log, simulationDelay float64) float64 {
	if l.WidebandDelay != nil {
		return *l.WidebandDelay
	}
	return simulationDelay
}

// The feedback flag controls whether the front voltage is an independent
// switching sensor or a signal synthesized by the wideband conversion.
func stockFrontVoltage(cal *model.Cal, l *logdata.Log) []float64 {
	mode, known := cal.Scalar(model.WidebandOn)
	ch := l.Channel(logdata.O2Front)
	if !known || mode != 0 || ch == nil || ch.Derived || ch.ByHand {
		return nil
	}
	return ch.Data
}

// A hold applies to every visit to the same interpolation breakpoint, even
// when the conflicting observation belongs to a different recording.
type mixtureHold struct {
	fixed, reduction string
}

func (h *mixtureHold) add(other mixtureHold) {
	if h.fixed == "" {
		h.fixed = other.fixed
	}
	if h.reduction == "" {
		h.reduction = other.reduction
	}
}

func (h mixtureHold) reason() string {
	if h.fixed != "" {
		return h.fixed
	}
	return h.reduction
}

// The last engine rows in a recording may end before their delayed oxygen
// measurement could physically arrive. They supply no mixture vote. A hole
// inside the recorded interval, a conflicting sensor or an adverse observation
// on a trailing row still counts against a proposal.
func mixtureOpportunity(full *logdata.Log, rows []int, delay float64) []bool {
	out := make([]bool, full.Len())
	var segmentEnd float64
	for i := len(out) - 1; i >= 0; i-- {
		if i == len(out)-1 || (len(full.Gap) > i+1 && full.Gap[i+1]) {
			segmentEnd = full.Time[i]
		}
		out[i] = full.Time[i]+delay <= segmentEnd
	}
	if rows == nil {
		return out
	}
	engine := make([]bool, len(rows))
	for j, i := range rows {
		engine[j] = out[i]
	}
	return engine
}

func mixtureSafety(protect protectionSignals, i int, load, lambda float64, power, known, transition, opportunity bool, front []float64, richVolts float64) mixtureHold {
	mapv, baro := at(protect.mapKPA, i), at(protect.baro, i)
	boosted := inside(mapv, 1, 500) && inside(baro, 50, 110) && mapv > baro
	if !power && !boosted && (known || !(load >= 1)) {
		return mixtureHold{}
	}
	if protect.estimatedTime {
		return mixtureHold{fixed: "estimated timestamps cannot align an under-load mixture measurement"}
	}
	if !protect.wideband {
		return mixtureHold{fixed: "open-loop or under-load visit lacks a source-qualified wideband"}
	}
	// A delayed reading can span the switch between a lean cruise or fuel
	// cut and power enrichment. It cannot size or clear a revision here.
	// Sustained lean runs, including those spanning an edge, are handled
	// by the modules' existing duration checks.
	if transition && logdata.ValidLambda(lambda) {
		return mixtureHold{reduction: protect.adverse(i, math.NaN())}
	}
	if v := at(front, i); power && inside(v, 0, 1.2) && v < richVolts && logdata.ValidLambda(lambda) && lambda <= at(protect.targetLambda, i) {
		return mixtureHold{fixed: "independent stock oxygen sensor and wideband disagree in power mode"}
	}
	if why := protect.adverse(i, lambda); why != "" {
		return mixtureHold{reduction: why}
	}
	if opportunity {
		return mixtureHold{reduction: protect.clearance(i, lambda)}
	}
	return mixtureHold{}
}

// Missing coordinates can affect the whole axis. For a known coordinate,
// leave every breakpoint with zero interpolation weight unchanged.
func contributingRange(axis []float64, coord float64) (int, int) {
	p, err := grid.Locate(axis, coord)
	if err != nil {
		return 0, len(axis) - 1
	}
	switch p.Frac {
	case 0:
		return p.Index, p.Index
	case 1:
		return p.Index + 1, p.Index + 1
	default:
		return p.Index, p.Index + 1
	}
}

// Values computed as 100*(measured/commanded-1) carry binary roundoff.
func exceedsPercent(value, limit float64) bool {
	return value > limit+1e-9
}

// mixtureReference returns the commanded target, or the leanest possible target
// when the ECU did not log a command. The latter is diagnostic evidence only.
func mixtureReference(cal *model.Cal, target, rpm, load float64) (float64, bool) {
	if logdata.ValidLambda(target) {
		return target, false
	}
	if ref, ok := cal.LeanestCommanded(rpm, load); ok {
		return ref, true
	}
	return math.NaN(), false
}
