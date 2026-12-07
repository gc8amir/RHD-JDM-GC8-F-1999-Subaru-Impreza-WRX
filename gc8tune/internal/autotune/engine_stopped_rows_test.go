package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// A row on which the engine speed reads below 400 rpm is a row of an engine
// that was not running. The analyses do not ask such a row what it holds
// against a change, so it must size nothing either. Here the ECU adds 5 %
// duty with boost just under its target at full throttle, and every reading
// that speaks against more duty does so on every row: knock retard, learned
// retard, a multiplier of 0.5, a wideband 10 % leaner than commanded and
// 95 % injector duty. Only the engine speed column differs: in rpm, and as a
// column in thousands of rpm, one stuck at zero and one just under the limit
// would read. No duty may go up in any of them.
func TestRowsBelow400RPMSizeNoDuty(t *testing.T) {
	_, cal := synth(t)
	for _, rpm := range []float64{4000, 400, 399, 4, 0} {
		l := monitoredBoostDrive("pull", steady(cal, 60, rpm, -.5, 5), true)
		for key, v := range map[string]float64{logdata.Knock: -4, logdata.FineKnock: -2, logdata.IAM: 0.5, logdata.Lambda: 0.88, logdata.InjDuty: 95} {
			d := l.Get(key)
			for i := range d {
				d[i] = v
			}
		}
		p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
		if err != nil {
			// A refusal changes nothing either.
			t.Logf("engine speed column reads %v: refused: %v", rpm, err)
			continue
		}
		for _, c := range p.Maps[0].Cells {
			if c.New > c.Old {
				t.Errorf("engine speed column reads %v: duty raised on row %d col %d (%.1f to %.1f %%) with every reading against it: %s", rpm, c.Row, c.Col, c.Old, c.New, c.Reason)
			}
		}
		if rpm >= 400 {
			if !hasFinding(p.Findings, "Duty increase held") {
				t.Errorf("engine speed column reads %v: the increase is not reported as held: %v", rpm, findings(p, Warn))
			}
			continue
		}
		if p.Samples.Used != 0 || p.Samples.Rejected["engine not running"] != 60 {
			t.Errorf("engine speed column reads %v: %d row(s) used, rejected %v; want every row left out as \"engine not running\"", rpm, p.Samples.Used, p.Samples.Rejected)
		}
		// The rows show 215 kPa at an engine speed at which no engine makes
		// boost: the result has to say that the column is in doubt.
		if d := findingText(p, "Engine speed column in doubt"); !strings.Contains(d, "60 row(s) of pull") {
			t.Errorf("engine speed column reads %v: the column is not named as in doubt: %q; warn %v", rpm, d, findings(p, Warn))
		}
	}
}

// The same for the airflow analysis: closed-loop trims ask for 6 % less
// airflow on a point of the curve that 40 power-mode rows without a wideband
// lie on as well, which holds the point. With the engine speed column a
// thousand times too small, the power-mode rows would no longer hold it, and
// the closed-loop rows would still size it. Neither may happen: a row below
// 400 rpm sizes nothing.
func TestRowsBelow400RPMSizeNoAirflow(t *testing.T) {
	_, cal := synth(t)
	tbl := cal.Table(model.MAFScale)
	bias := cal.MAFBiasValue()
	const cell, nClosed, nOpen = 38, 300, 40
	split := func(a, b float64) func(int) float64 {
		return func(i int) float64 {
			if i < nClosed {
				return a
			}
			return b
		}
	}
	for _, scale := range []float64{1, 0.001} {
		l := handLog("nb", nClosed+nOpen, map[string]func(int) float64{
			logdata.MAFVolts:     konst(tbl.X[cell]),
			logdata.RPM:          split(4400*scale, 2800*scale),
			logdata.TPS:          split(22, 100),
			logdata.Load:         split(0.9, 2.4),
			logdata.ECT:          konst(90),
			logdata.STFT:         func(i int) float64 { return split(-6+0.5*math.Sin(float64(i)), 0)(i) },
			logdata.LTFT:         konst(0),
			logdata.LambdaTarget: split(1, 0.80),
			logdata.O2Front:      split(0.5, 0.85),
		})
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Logf("engine speed column times %v: refused: %v", scale, err)
			continue
		}
		for _, c := range p.Maps[0].Cells {
			if pc := ((c.New-bias)/(c.Old-bias) - 1) * 100; pc < -0.01 {
				t.Errorf("engine speed column times %v: cell %d loses %.2f %% airflow", scale, c.Col, -pc)
			}
		}
		if scale == 1 {
			continue
		}
		if p.Samples.Used != 0 {
			t.Errorf("engine speed column times %v: %d row(s) sized the curve; rejected %v", scale, p.Samples.Used, p.Samples.Rejected)
		}
		if d := findingText(p, "Engine speed column in doubt"); !strings.Contains(d, "of nb") {
			t.Errorf("engine speed column times %v: the column is not named as in doubt: %q; warn %v", scale, d, findings(p, Warn))
		}
	}
}
