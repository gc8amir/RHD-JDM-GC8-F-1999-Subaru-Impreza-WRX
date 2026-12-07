package autotune

// The first three probes of the outside review of 2026-12-06, as received
// (docs/reviews/2026-12-06-chatgpt/received/probes/internal/autotune/
// independent_ignition_review_test.go.txt, lines 1 to 70), findings 2.1,
// 2.2 and 2.3 of docs/reviews/2026-12-06-chatgpt/README.md. Each failed on
// the code the review was made of. The fourth probe of that file is finding
// 4.1 and is added with it.

import (
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"testing"
)

func TestIndependentBoostIgnoresMeasuredKnockAndLean(t *testing.T) {
	_, cal := synth(t)
	l := boostDrive("on target", steady(cal, 60, 4000, 0, 5), true)
	add := func(key string, v float64) {
		vs := make([]float64, 60)
		for i := range vs {
			vs[i] = v
		}
		l.Add(&logdata.Channel{Name: key, Key: key, Data: vs})
	}
	add(logdata.Load, 2)
	add(logdata.Knock, -4.2)
	add(logdata.LambdaTarget, 0.8)
	add(logdata.Lambda, 1.0)
	p, err := Boost(cal, []*logdata.Log{l}, DefaultBoostOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, ch := range p.Maps[0].Cells {
		if ch.New > ch.Old {
			t.Fatalf("at 4000 rpm, 4.2 degrees retard, lambda 1.0 vs target 0.80, duty %.2f -> %.2f", ch.Old, ch.New)
		}
	}
}

func TestIndependentKnockProtectionDisabled(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	if _, err := f.Map("learning_enable").Set(0, 0, 0); err != nil {
		t.Fatal(err)
	}
	cal := model.Bind(f)
	l := handLog("disabled", 600, quietCell(cal.Table(model.SparkBase)))
	p, err := Knock(cal, ref, []*logdata.Log{l}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, deg := timingGains(p); n > 0 {
		t.Fatalf("proposed +%.1f degrees despite disabled knock protection (warning issued = %v)", deg, hasFinding(p.Findings, "Knock learning is switched off"))
	}
}

func TestIndependentRestoreDespiteLeanOverboost(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	cols := quietCell(cal.Table(model.SparkBase))
	cols[logdata.LambdaTarget] = konst(.8)
	cols[logdata.Lambda] = konst(1.0)
	cols[logdata.BoostTarget] = konst(200)
	cols[logdata.MAP] = konst(230)
	p, err := Knock(cal, ref, []*logdata.Log{handLog("lean and overboost", 600, cols)}, restoring())
	if err != nil {
		t.Fatal(err)
	}
	if n, deg := timingGains(p); n > 0 {
		t.Fatalf("proposed +%.1f degrees at lambda 1.00 vs 0.80, MAP 230 vs 200 kPa", deg)
	}
}
