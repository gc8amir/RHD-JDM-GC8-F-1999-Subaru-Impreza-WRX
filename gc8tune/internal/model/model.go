// Package model answers "what does the ECU look up here?" for a tune: it
// binds the tables of an AE481 tune to their axes and evaluates them the way
// the map descriptions say the ECU uses them.
//
// The model covers table lookups and the documented relations between maps
// (airflow = MAF curve − bias, spark = base + learned × IAM, and so on). It is
// not a simulation of the ECU firmware; where the exact firmware behaviour is
// not documented the function says what it assumes.
package model

import (
	"fmt"
	"math"

	"gc8tune/internal/defs"
	"gc8tune/internal/grid"
	"gc8tune/internal/tune"
)

// Map ids used by the model.
const (
	MAFScale      = "maf_scale"
	MAFBias       = "maf_bias"
	MAFLimit      = "maf_limit"
	LoadMax       = "load_max"
	FuelBase      = "fuel_base"
	PEInitial     = "pe_initial"
	PEFinal       = "pe_final"
	PESafe        = "pe_safe"
	PEEnableLoad  = "pe_enable_load"
	PEEnableTPS   = "pe_enable_tps"
	SparkBase     = "base_spark_mt"
	SparkLearned  = "learned_spark_mt"
	SparkBaseB    = "base_spark_at"
	SparkLearnedB = "learned_spark_at"
	SparkCoolant  = "base_spark_coolant"
	BoostTarget   = "boost_target"
	BoostBaroComp = "boost_target_baro_comp"
	BoostIATComp  = "boost_target_iat_comp"
	BoostIATOn    = "boost_iat_enable_mt"
	BoostLimit    = "boost_limit"
	BoostDoubler  = "boost_doubler"
	WGBase        = "wg_base"
	WGMax         = "wg_max"
	WGMaxBaroComp = "wg_max_baro_comp"
	WGMaxIATComp  = "wg_max_iat_comp"
	RevLimit      = "rev_limit"
	FuelECT       = "fuel_ect"
	KnockAttack   = "knock_retard_attack"
	KnockMax      = "knock_retard_max"
	IAMInit       = "iam_init"
	SDBlend       = "sd_blend_ratio"
	MAFDelete     = "maf_delete"
	WidebandOn    = "wideband_enable"
)

// Table is a map bound to its numeric axes.
type Table struct {
	ID string
	X  []float64 // column breakpoints; nil for label axes and scalars
	Y  []float64 // row breakpoints; nil for one-row tables and label axes
	Z  [][]float64
}

// At returns the table output for the given axis values using the same
// clamped linear interpolation an ECU table lookup performs. For a one-row
// table y is ignored.
func (t *Table) At(y, x float64) float64 {
	switch {
	case t.X != nil && t.Y != nil:
		v, err := grid.Interp2(t.Y, t.X, t.Z, y, x)
		if err != nil {
			return math.NaN()
		}
		return v
	case t.X != nil:
		v, err := grid.Interp1(t.X, t.Z[0], x)
		if err != nil {
			return math.NaN()
		}
		return v
	}
	return t.Z[0][0]
}

// Cal is a tune together with what this tool knows about its maps.
type Cal struct {
	Tune   *tune.File
	Defs   *defs.Set
	Report *defs.Report

	tables map[string]*Table
}

// Bind checks a tune against the AE481 definitions and prepares its tables.
// It always returns a Cal; Report says what can be relied on.
func Bind(t *tune.File) *Cal {
	d := defs.AE481()
	c := &Cal{Tune: t, Defs: d, Report: d.Check(t), tables: map[string]*Table{}}
	if !c.Report.Supported {
		return c
	}
	for _, tm := range t.Maps {
		if !c.Report.Usable[tm.ID] {
			continue
		}
		dm := d.Map(tm.ID)
		tb := &Table{ID: tm.ID, Z: tm.Values()}
		var err error
		if tb.X, err = d.AxisValues(t, dm.X); err != nil {
			continue
		}
		if tb.Y, err = d.AxisValues(t, dm.Y); err != nil {
			continue
		}
		c.tables[tm.ID] = tb
	}
	return c
}

// Supported reports whether the tune is for the calibration this tool
// handles.
func (c *Cal) Supported() bool { return c.Report.Supported }

// Table returns a usable table or nil.
func (c *Cal) Table(id string) *Table { return c.tables[id] }

// Has reports whether every listed map is present and usable.
func (c *Cal) Has(ids ...string) bool {
	for _, id := range ids {
		if c.tables[id] == nil {
			return false
		}
	}
	return true
}

// Need returns an error naming the listed maps that are missing or unusable.
func (c *Cal) Need(ids ...string) error {
	var miss []string
	for _, id := range ids {
		if c.tables[id] == nil {
			miss = append(miss, id)
		}
	}
	if len(miss) > 0 {
		return fmt.Errorf("the tune does not have usable map(s) %v", miss)
	}
	return nil
}

// Scalar returns a single-value map.
func (c *Cal) Scalar(id string) (float64, bool) {
	t := c.tables[id]
	if t == nil || len(t.Z) != 1 || len(t.Z[0]) != 1 {
		return 0, false
	}
	return t.Z[0][0], true
}

// Flag returns a switch map as a boolean; missing switches read as off.
func (c *Cal) Flag(id string) bool {
	v, ok := c.Scalar(id)
	return ok && v != 0
}

func (c *Cal) lookup(id string, y, x float64) float64 {
	t := c.tables[id]
	if t == nil {
		return math.NaN()
	}
	return t.At(y, x)
}

// MAFBiasValue returns the MAF bias (0 when the map is absent).
func (c *Cal) MAFBiasValue() float64 {
	v, _ := c.Scalar(MAFBias)
	return v
}

// Airflow converts a MAF sensor voltage to the airflow the ECU uses, g/s:
// the calibration curve minus the bias, never negative, capped at the MAF
// limit. A limit of 0 is applied like any other: by its description the
// limit is the largest airflow the sensor is taken to read, and nothing
// this program knows says whether the ECU takes 0 to mean "no limit". The
// projections that use this say so in a note; the draft checks read a
// limit of 0 both ways.
func (c *Cal) Airflow(mafVolts float64) float64 {
	v := c.lookup(MAFScale, 0, mafVolts)
	if math.IsNaN(v) {
		return v
	}
	v -= c.MAFBiasValue()
	if v < 0 {
		v = 0
	}
	if lim, ok := c.Scalar(MAFLimit); ok && v > lim {
		v = lim
	}
	return v
}

// AirflowCurve returns the final airflow (curve − bias, floored at zero) at
// every breakpoint of the MAF calibration.
func (c *Cal) AirflowCurve() (volts, gps []float64) {
	t := c.tables[MAFScale]
	if t == nil {
		return nil, nil
	}
	b := c.MAFBiasValue()
	gps = make([]float64, len(t.X))
	for i, v := range t.Z[0] {
		gps[i] = math.Max(0, v-b)
	}
	return t.X, gps
}

// MAFPosition places an airflow reading (g/s, as logged) on the MAF
// calibration curve when the sensor voltage itself was not logged.
func (c *Cal) MAFPosition(gps float64) (grid.Position, bool) {
	t := c.tables[MAFScale]
	if t == nil || math.IsNaN(gps) {
		return grid.Position{}, false
	}
	p, err := grid.InverseLocate(t.Z[0], gps+c.MAFBiasValue())
	return p, err == nil
}

// LoadCap returns the engine load limit at an engine speed, g/rev.
func (c *Cal) LoadCap(rpm float64) float64 { return c.lookup(LoadMax, 0, rpm) }

// Load converts airflow and engine speed to engine load, g/rev, applying the
// load limit when the tune has one.
func (c *Cal) Load(gps, rpm float64) float64 {
	if !(rpm > 0) {
		return math.NaN()
	}
	l := gps * 60 / rpm
	if lim := c.LoadCap(rpm); !math.IsNaN(lim) && l > lim {
		l = lim
	}
	return l
}

// Spark returns the open-throttle spark advance from map set A:
// base + learned × IAM. Temperature compensations and knock corrections are
// not included.
func (c *Cal) Spark(rpm, load, iam float64) float64 {
	return c.lookup(SparkBase, rpm, load) + c.lookup(SparkLearned, rpm, load)*iam
}

// SparkB is Spark for map set B.
func (c *Cal) SparkB(rpm, load, iam float64) float64 {
	return c.lookup(SparkBaseB, rpm, load) + c.lookup(SparkLearnedB, rpm, load)*iam
}

// FuelComp returns the fuel load compensation as a multiplier (1 = no
// change).
func (c *Cal) FuelComp(rpm, load float64) float64 {
	return c.lookup(FuelBase, rpm, load) / 100
}

// PETarget returns the power mode fuel target (lambda) from the map used on
// entry to power mode.
func (c *Cal) PETarget(rpm, load float64) float64 { return c.lookup(PEInitial, rpm, load) }

// LeanestCommanded returns the leanest (largest) lambda the ECU can have
// commanded at an engine speed and load when the log does not hold the
// commanded mixture: stoichiometric, which is what closed loop aims at (and
// the ECU may still be in closed loop for a moment after the conditions for
// power mode are met), or the leanest target the tune's power mode maps
// hold for that point, whichever is leaner. A reading leaner than this is
// lean whichever of them applied. ok is false where the maps cannot be
// looked up.
func (c *Cal) LeanestCommanded(rpm, load float64) (lambda float64, ok bool) {
	return c.leanest(func(t *Table) float64 { return t.At(rpm, load) })
}

// LeanestCommandedAny is LeanestCommanded for a point of which the engine
// speed, the load or both are not known: a value that is not a finite
// number stands for any value. It is the leanest the ECU can have commanded
// at any engine speed at that load, at any load at that engine speed, or
// anywhere in the maps.
func (c *Cal) LeanestCommandedAny(rpm, load float64) (lambda float64, ok bool) {
	return c.leanest(func(t *Table) float64 { return t.Highest(rpm, load) })
}

// leanest is stoichiometric or the largest of the power-mode targets look
// returns, whichever is leaner; ok is false without the first power-mode
// map, or where look returns NaN for a map of the tune.
func (c *Cal) leanest(look func(*Table) float64) (float64, bool) {
	if c.tables[PEInitial] == nil {
		return 0, false
	}
	out := 1.0
	for _, id := range []string{PEInitial, PEFinal, PESafe} {
		t := c.tables[id]
		if t == nil {
			continue
		}
		v := look(t)
		if math.IsNaN(v) {
			return 0, false
		}
		out = math.Max(out, v)
	}
	return out, true
}

// Highest is the largest value At gives at y and x, where a coordinate that
// is not a finite number stands for any value of its axis. At interpolates
// linearly between two breakpoints and holds the value of the last one
// beyond it, so along an axis it gives no value larger than those at its
// breakpoints: the largest is at one of them. NaN where a lookup fails or
// there is none to make.
func (t *Table) Highest(y, x float64) float64 {
	ys, xs := []float64{y}, []float64{x}
	if !finite(y) && t.Y != nil {
		ys = t.Y
	}
	if !finite(x) && t.X != nil {
		xs = t.X
	}
	out := math.NaN()
	for _, yv := range ys {
		for _, xv := range xs {
			v := t.At(yv, xv)
			if math.IsNaN(v) {
				return v
			}
			if math.IsNaN(out) || v > out {
				out = v
			}
		}
	}
	return out
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// PEState says how the power mode entry thresholds compare with an operating
// point. The map descriptions give a minimum throttle and a minimum load but
// not whether both are needed, so the result separates the cases instead of
// guessing.
type PEState int

const (
	PEUnknown PEState = iota // thresholds not available
	PEOff                    // below both thresholds: closed loop either way
	PEOn                     // above both thresholds: power mode either way
	PEMaybe                  // above one threshold only
)

// PE classifies an operating point against the power mode thresholds.
func (c *Cal) PE(rpm, load, tps float64) PEState {
	lt, tt := c.lookup(PEEnableLoad, 0, rpm), c.lookup(PEEnableTPS, 0, rpm)
	if math.IsNaN(lt) || math.IsNaN(tt) || math.IsNaN(load) || math.IsNaN(tps) {
		return PEUnknown
	}
	a, b := load >= lt, tps >= tt
	switch {
	case a && b:
		return PEOn
	case !a && !b:
		return PEOff
	}
	return PEMaybe
}

// BoostTargetBase returns the boost target table value (kPa absolute) before
// compensations.
func (c *Cal) BoostTargetBase(rpm, tps float64) float64 {
	v := c.lookup(BoostTarget, rpm, tps)
	if c.Flag(BoostDoubler) {
		v *= 2
	}
	return v
}

// BoostTargetComp returns the boost target with the atmospheric pressure and
// (when enabled) intake temperature compensations applied as percentages,
// which is how the compensation maps are expressed. Pass NaN for a value
// that is not known to leave that compensation out.
func (c *Cal) BoostTargetComp(rpm, tps, baro, iat float64) float64 {
	v := c.BoostTargetBase(rpm, tps)
	if !math.IsNaN(baro) {
		if k := c.lookup(BoostBaroComp, 0, baro); !math.IsNaN(k) {
			v *= 1 + k/100
		}
	}
	if !math.IsNaN(iat) && c.BoostIATCompOn() {
		if k := c.lookup(BoostIATComp, rpm, iat); !math.IsNaN(k) {
			v *= 1 + k/100
		}
	}
	return v
}

// BoostIATCompOn reports whether this tune switches on the intake
// temperature compensation of the boost target and holds its table: whether
// BoostTargetComp reads that table at an intake temperature it is given.
func (c *Cal) BoostIATCompOn() bool {
	return c.Flag(BoostIATOn) && c.tables[BoostIATComp] != nil
}

// BoostCut returns the boost limit (kPa absolute) at an atmospheric
// pressure.
func (c *Cal) BoostCut(baro float64) float64 {
	v := c.lookup(BoostLimit, 0, baro)
	if c.Flag(BoostDoubler) {
		v *= 2
	}
	return v
}

// WGBaseDuty and WGMaxDuty return the wastegate duty tables, %.
func (c *Cal) WGBaseDuty(rpm, tps float64) float64 { return c.lookup(WGBase, rpm, tps) }
func (c *Cal) WGMaxDuty(rpm, tps float64) float64  { return c.lookup(WGMax, rpm, tps) }

// WarmECT returns the coolant temperature above which the warm-up enrichment
// table adds no fuel, °C. It falls back to 80 °C when the table is missing or
// never reaches zero.
func (c *Cal) WarmECT() float64 {
	t := c.tables[FuelECT]
	if t == nil || t.X == nil {
		return 80
	}
	for i, v := range t.Z[0] {
		if v <= 0 {
			return t.X[i]
		}
	}
	return 80
}

// RevCut returns the lowest engine speed at which the rev limiter cuts fuel.
func (c *Cal) RevCut() (float64, bool) {
	t := c.tables[RevLimit]
	if t == nil || len(t.Z[0]) != 5 {
		return 0, false
	}
	// Positions: delayed full cut, resume, cut 1, cut 2, cut all.
	lo := math.Inf(1)
	for _, i := range []int{2, 3, 4} {
		if v := t.Z[0][i]; v > 0 && v < lo {
			lo = v
		}
	}
	return lo, !math.IsInf(lo, 1)
}

// UsesSpeedDensity reports whether any part of the airflow figure comes from
// the speed-density calculation instead of the MAF sensor.
func (c *Cal) UsesSpeedDensity() bool {
	if c.Flag(MAFDelete) {
		return true
	}
	t := c.tables[SDBlend]
	if t == nil {
		return false
	}
	for _, v := range t.Z[0] {
		if v > 0 {
			return true
		}
	}
	return false
}
