package autotune

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// These synthetic logs exercise one mixture variable at a time. Populate
// independent nominal protection measurements unless the fixture supplied
// its own. The application must never infer these from an oxygen reading.
func nominalMixtureProtection(l *logdata.Log) *logdata.Log {
	for _, spec := range []struct {
		key   string
		value float64
	}{
		{logdata.Knock, 0}, {logdata.FineKnock, 0}, {logdata.IAM, 1},
		{logdata.MAP, 90}, {logdata.BoostTarget, 145}, {logdata.Baro, 100}, {logdata.InjDuty, 45},
	} {
		if l.Has(spec.key) {
			continue
		}
		values := make([]float64, l.Len())
		for i := range values {
			values[i] = spec.value
			if spec.key == logdata.MAP && at(l.Get(logdata.LambdaTarget), i) < 0.995 {
				values[i] = 140
			}
			if spec.key == logdata.BoostTarget && !(at(l.Get(logdata.LambdaTarget), i) < 0.995) {
				values[i] = 99
			}
		}
		info, _ := logdata.InfoFor(spec.key)
		l.Add(&logdata.Channel{Name: info.Name, SrcUnits: info.Units, Units: info.Units, Key: spec.key, Data: values})
	}
	return l
}

func nominalMixtureLog(name string, n int, cols map[string]func(int) float64) *logdata.Log {
	return nominalMixtureProtection(handLog(name, n, cols))
}

// This fixture explicitly models a calibrated auxiliary controller with
// lambda units and measured delay. An unconfirmed CSV keeps its original key.
func knownMixtureSource(cal *model.Cal, l *logdata.Log, delay float64) *logdata.Log {
	l.WidebandKey, l.WidebandTune = logdata.ControllerLambda, WidebandTuneFingerprint(cal)
	l.ExternalWideband, l.WidebandDelay = true, &delay
	return l.QualifiedWideband(l.WidebandTune)
}

func TestMixtureSourceQualifiedPerDriveAndSharedCell(t *testing.T) {
	f, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col, point = 8, 11, 40
	volts := cal.Table(model.MAFScale).X[point]
	log := func(header string, raw, measured, target float64) *logdata.Log {
		t.Helper()
		var csv strings.Builder
		fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),"+header)
		for i := 0; i < 300; i++ {
			tps, stft := 100.0, 0.0
			if target == 1 {
				tps, stft = 15, -5+.5*math.Sin(float64(i))
			}
			fmt.Fprintf(&csv, "%.2f,%.0f,%.3f,%g,90,%.3f,%.2f,0,%.2f,%.2f,%.3f\n", float64(i)*.1, fb.Y[row], fb.X[col], tps, volts, target, stft, raw, measured)
		}
		l, err := logdata.ParseCSV("capture.csv", []byte(csv.String()), logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		return nominalMixtureProtection(l)
	}
	check := func(name string, base *model.Cal, logs []*logdata.Log, wantFuel, wantMAF bool) {
		t.Helper()
		opts := DefaultFuelOptions()
		opts.Correct, opts.AllowLeaner = true, true
		p, err := Fuel(base, logs, opts)
		if err != nil {
			t.Fatal(err)
		}
		m, err := MAF(base, logs, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		cut := false
		for _, c := range p.Maps[0].Cells {
			if c.Row == row && c.Col == col && c.New < c.Old {
				cut = true
			}
		}
		air := false
		for _, c := range m.Maps[0].Cells {
			if c.Col == point && c.New < c.Old {
				air = true
			}
		}
		if cut != wantFuel || air != wantMAF {
			t.Errorf("%s: fuel cut=%v, airflow cut=%v; holds %q / %q", name, cut, air, p.Maps[0].Evidence[row][col].Hold, m.Maps[0].Evidence[0][point].Hold)
		}
	}
	base := log("AEM Lambda Ratio (lambda)", .88, .76, .80)
	check("named but unqualified", cal, []*logdata.Log{base}, false, false)
	check("qualified and matched", cal, []*logdata.Log{knownMixtureSource(cal, base, 0)}, true, true)
	other := log("Air/Fuel Sensor #1 (lambda)", .88, .76, .80)
	cruise := log("Unknown channel", .48, 0, 1)
	check("qualified closed-loop trims alone", cal, []*logdata.Log{cruise}, false, true)
	t.Run("missing cruise temperature cannot size airflow", func(t *testing.T) {
		missing := handLog("missing coolant", 300, map[string]func(int) float64{
			logdata.RPM: konst(2500), logdata.TPS: konst(18), logdata.Load: konst(.55), logdata.MAFVolts: konst(volts),
			logdata.LambdaTarget: konst(1), logdata.STFT: func(i int) float64 { return -5 + .5*math.Sin(float64(i)) }, logdata.LTFT: konst(0),
		})
		p, err := MAF(cal, []*logdata.Log{missing}, DefaultMAFOptions())
		if err != nil || p.Changes() != 0 || !hasFinding(p.Findings, "Coolant temperature not logged") {
			t.Fatalf("missing temperature contributed an airflow change: %v, %v", p, err)
		}
	})
	check("shared cruise and unqualified power visit", cal, []*logdata.Log{cruise, other}, false, false)
	check("qualified drive and unqualified power visit", cal, []*logdata.Log{base, other}, false, false)
	check("conflicting independent front voltage", cal, []*logdata.Log{knownMixtureSource(cal, log("AEM Lambda Ratio (lambda)", .20, .76, .8), 0)}, false, false)
	if _, err := f.Map(model.WidebandOn).Set(0, 0, 1); err != nil {
		t.Fatal(err)
	}
	next := model.Bind(f)
	check("new tune invalidates external source", next, []*logdata.Log{base}, false, false)
	check("simulated narrowband is not independent", next, []*logdata.Log{knownMixtureSource(next, log("AEM Lambda Ratio (lambda)", .20, .76, .8), 0)}, true, true)
}

func TestQualifiedWidebandLeanThreshold(t *testing.T) {
	_, cal := synth(t)
	for _, tc := range []struct {
		name     string
		measured float64
		warn     bool
	}{
		{"below", .77999, false}, {"exactly four percent", .78, false}, {"above", .78001, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var csv strings.Builder
			fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),Lambda target (lambda),AEM Lambda Ratio (lambda)")
			for i := 0; i < 70; i++ {
				fmt.Fprintf(&csv, "%.1f,4000,2,100,90,.75,%.5f\n", float64(i)*.1, tc.measured)
			}
			l, err := logdata.ParseCSV("threshold.csv", []byte(csv.String()), logdata.Options{})
			if err != nil {
				t.Fatal(err)
			}
			l = knownMixtureSource(cal, l, 0)
			p, err := Fuel(cal, []*logdata.Log{l}, DefaultFuelOptions())
			if err != nil {
				t.Fatal(err)
			}
			if !l.Has(logdata.Lambda) || hasFinding(p.Findings, "Leaner than commanded under load") != tc.warn {
				t.Errorf("measured %.5f, command .75, expected threshold warning %v: %+v", tc.measured, tc.warn, p.Findings)
			}
		})
	}
}
