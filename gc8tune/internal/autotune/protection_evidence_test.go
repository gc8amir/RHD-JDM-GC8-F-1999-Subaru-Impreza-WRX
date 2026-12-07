package autotune

import (
	"math"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The clock/engine-off tests provide a synchronized, independent synthetic
// wideband in their CSV. Record that same source and timing confirmation
// used by the real log importer, without altering any imported values.
func qualifiedKnockFixture(cal *model.Cal, l *logdata.Log) *logdata.Log {
	if l.Has(logdata.ControllerLambda) {
		delay := 0.0
		l.WidebandKey, l.WidebandTune = logdata.ControllerLambda, WidebandTuneFingerprint(cal)
		l.ExternalWideband, l.WidebandDelay = true, &delay
	}
	return l
}

// Test each adverse or missing observation separately on the last row of
// a long otherwise safe visit, plus controls in both directions.
func TestProtectedDutyAndIgnitionNeedQualifiedEvidence(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	for _, tc := range []struct {
		name, key string
		v         float64
	}{
		{"clean observed", "", 0},
		{"single lean reading", logdata.Lambda, .95},
		{"missing wideband", logdata.Lambda, math.NaN()},
		{"feedback retard", logdata.Knock, -4.2},
		{"missing feedback", logdata.Knock, math.NaN()},
		{"learned retard", logdata.FineKnock, -1.4},
		{"IAM below full", logdata.IAM, .8},
		{"missing target lambda", logdata.LambdaTarget, math.NaN()},
		{"missing pressure target", logdata.BoostTarget, math.NaN()},
		{"pressure above target", logdata.BoostTarget, 170},
		{"one unsafe pressure command", logdata.BoostTarget, cal.BoostCut(100) - 1},
		{"unmeasured local atmosphere", logdata.Baro, math.NaN()},
		{"injector near saturation", logdata.InjDuty, 94},
		{"injector duty not logged", logdata.InjDuty, math.NaN()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := monitoredBoostDrive(tc.name, steady(cal, 60, 4000, 0, 5), true)
			k := knockFixtureLog(tc.name, 600, quietCell(cal.Table(model.SparkBase)))
			for _, l := range []*logdata.Log{b, k} {
				if tc.key != "" {
					l.Get(tc.key)[l.Len()-1] = tc.v
				}
			}
			p, err := Boost(cal, []*logdata.Log{b}, DefaultBoostOptions())
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for _, c := range p.Maps[0].Cells {
				if c.New > c.Old {
					n++
				}
			}
			if (n > 0) != (tc.key == "") {
				t.Errorf("duty increases %d (%+v)", n, p.Findings)
			}
			p, err = Knock(cal, ref, []*logdata.Log{k}, restoring())
			if err != nil {
				t.Fatal(err)
			}
			n, _ = timingGains(p)
			if (n > 0) != (tc.key == "") {
				t.Errorf("timing increases %d (%+v)", n, p.Findings)
			}
		})
	}
}

// These holds affect only pressure-increasing edits. An adverse sample must
// still permit an independently sized, downward wastegate correction.
func TestProtectionIsDirectionalWithDisabledLearning(t *testing.T) {
	file, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, file, 2, model.SparkBase)
	if _, err := file.Map("learning_enable").Set(0, 0, 0); err != nil {
		t.Fatal(err)
	}
	cal := model.Bind(file)
	for _, correction := range []float64{5, -5} {
		l := monitoredBoostDrive("complete", steady(cal, 60, 4000, 0, correction), true)
		if correction < 0 {
			l.Get(logdata.Lambda)[30] = .95
		}
		p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
		if err != nil {
			t.Fatal(err)
		}
		var down int
		for _, c := range p.Maps[0].Cells {
			if c.New > c.Old {
				t.Errorf("disabled knock learning authorized duty increase %+v", c)
			}
			if c.New < c.Old {
				down++
			}
		}
		if correction < 0 && down == 0 {
			t.Fatalf("measured downward correction missing: %+v", p.Findings)
		}
	}
	k := knockFixtureLog("quiet but learning disabled", 600, quietCell(cal.Table(model.SparkBase)))
	p, err := Knock(cal, ref, []*logdata.Log{k}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingGains(p); n > 0 {
		t.Fatalf("disabled learning authorized %d timing increases", n)
	}
}

// A pressure logger can continue while RPM, load, throttle and knock
// channels drop out. A measured breach on that row has no safe cell to
// assign to, even if all the other recorded engine rows look quiet.
func TestUnplacedPressureBreachHoldsBothIncreases(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	b := monitoredBoostDrive("unplaced pressure", steady(cal, 60, 4000, 0, 5), true)
	k := knockFixtureLog("unplaced pressure", 600, quietCell(cal.Table(model.SparkBase)))
	for _, l := range []*logdata.Log{b, k} {
		i := l.Len() / 2
		for _, key := range []string{logdata.RPM, logdata.Load, logdata.MAF, logdata.MAFVolts, logdata.TPS, logdata.Knock, logdata.FineKnock, logdata.IAM} {
			if ch := l.Get(key); ch != nil {
				ch[i] = math.NaN()
			}
		}
		l.Get(logdata.BoostTarget)[i] = math.NaN()
		l.Get(logdata.MAP)[i] = cal.BoostCut(l.Get(logdata.Baro)[i]) + 1
	}
	p, err := Boost(cal, []*logdata.Log{b}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Maps[0].Cells) != 0 || !hasFinding(p.Findings, "Boost reached the fuel-cut limit") {
		t.Fatalf("unplaced breach allowed duty or was invisible: %+v %+v", p.Maps[0].Cells, p.Findings)
	}
	p, err = Knock(cal, ref, []*logdata.Log{k}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := timingGains(p); n != 0 || !hasFinding(p.Findings, "Timing restoration held") {
		t.Fatalf("unplaced breach allowed timing or was invisible: %+v", p.Findings)
	}
}
