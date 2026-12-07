package sim

import (
	"math"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

func bound(t *testing.T) *model.Cal {
	t.Helper()
	f, err := tune.Parse(Tune(TuneOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	return model.Bind(f)
}

func stats(v []float64) (lo, hi, mean float64) {
	lo, hi = math.Inf(1), math.Inf(-1)
	n := 0
	for _, x := range v {
		if math.IsNaN(x) {
			continue
		}
		lo, hi = math.Min(lo, x), math.Max(hi, x)
		mean += x
		n++
	}
	return lo, hi, mean / float64(n)
}

func TestEngineBaseline(t *testing.T) {
	e := NewEngine(bound(t), DefaultTruth(), 1)
	l := e.Drive("baseline", MixedDrive(2))
	if l.Len() < 3000 {
		t.Fatalf("only %d samples", l.Len())
	}
	for _, k := range []string{logdata.RPM, logdata.MAFVolts, logdata.MAF, logdata.Load, logdata.MAP, logdata.STFT, logdata.LTFT, logdata.Ignition, logdata.Knock, logdata.WGDuty, logdata.BoostTarget, logdata.LambdaTarget, logdata.InjPW, logdata.O2Front, logdata.IAM, logdata.WGIntegral} {
		lo, hi, mean := stats(l.Get(k))
		t.Logf("%-14s min %8.2f  max %8.2f  mean %8.2f", k, lo, hi, mean)
	}
	chk := func(key string, wantLo, wantHi float64, which int) {
		lo, hi, mean := stats(l.Get(key))
		v := []float64{lo, hi, mean}[which]
		if v < wantLo || v > wantHi {
			t.Errorf("%s %s = %.2f, want %.2f..%.2f", key, []string{"min", "max", "mean"}[which], v, wantLo, wantHi)
		}
	}
	chk(logdata.MAF, 1.5, 4.5, 0)   // idle airflow
	chk(logdata.MAF, 150, 300, 1)   // full-throttle airflow
	chk(logdata.Load, 1.9, 3.2, 1)  // boosted load
	chk(logdata.MAP, 25, 40, 0)     // idle vacuum
	chk(logdata.MAP, 190, 235, 1)   // peak boost near target
	chk(logdata.STFT, -1.5, 1.5, 2) // trims centred when the tune is right
	chk(logdata.LTFT, -1.5, 1.5, 2)
	chk(logdata.Knock, 0, 0, 0)              // no knock in the baseline
	chk(logdata.LambdaTarget, 0.72, 0.80, 0) // power mode reached
	chk(logdata.InjPW, 0, 19, 1)
	chk(logdata.MAFVolts, 1.0, 1.6, 0)
	chk(logdata.MAFVolts, 4.0, 5.0, 1)
	if e.Events != 0 {
		t.Errorf("%d knock events in the baseline", e.Events)
	}
	// Boost should settle near the target during the pulls.
	tgt, mp, tps, rpm := l.Get(logdata.BoostTarget), l.Get(logdata.MAP), l.Get(logdata.TPS), l.Get(logdata.RPM)
	var errSum float64
	var n int
	for i := range tgt {
		if tps[i] > 95 && rpm[i] > 4000 && rpm[i] < 6000 {
			errSum += math.Abs(tgt[i] - mp[i])
			n++
		}
	}
	if n == 0 || errSum/float64(n) > 8 {
		t.Errorf("mean boost error in the pulls = %.1f kPa over %d samples", errSum/float64(n), n)
	}
}

func TestEngineReactsToTruth(t *testing.T) {
	// A MAF curve that reads 8 % low everywhere must drive the trims to +8 %.
	tr := DefaultTruth()
	c0 := bound(t)
	tr.Airflow = func(v float64) float64 { return c0.Airflow(v) * 1.08 }
	e := NewEngine(bound(t), tr, 2)
	l := e.Drive("maf", MixedDrive(3))
	st, lt, lam := l.Get(logdata.STFT), l.Get(logdata.LTFT), l.Get(logdata.LambdaTarget)
	var sum float64
	var n int
	for i := l.Len() / 2; i < l.Len(); i++ {
		if lam[i] == 1 && st[i] != 0 {
			sum += (1+st[i]/100)*(1+lt[i]/100) - 1
			n++
		}
	}
	if got := sum / float64(n) * 100; got < 6.5 || got > 9.5 {
		t.Errorf("mean total trim = %.2f %%, want about 8", got)
	}

	// A knock limit below the commanded timing must produce knock retard.
	tr = DefaultTruth()
	tr.KnockLimit = func(rpm, load float64) float64 {
		if load > 2.0 && rpm > 4000 && rpm < 5600 {
			return synthSparkBase(rpm, load) + synthSparkLearned(rpm, load) - 2
		}
		return 90
	}
	e = NewEngine(bound(t), tr, 3)
	l = e.Drive("knock", MixedDrive(2))
	lo, _, _ := stats(l.Get(logdata.Knock))
	if e.Events == 0 || lo > -2 {
		t.Errorf("events = %d, deepest retard = %.1f", e.Events, lo)
	}

	// A turbo that needs more duty than the base map must show a positive
	// wastegate correction.
	tr = DefaultTruth()
	tr.WGGain = 1.5
	e = NewEngine(bound(t), tr, 4)
	l = e.Drive("boost", MixedDrive(2))
	wi, tps, rpm := l.Get(logdata.WGIntegral), l.Get(logdata.TPS), l.Get(logdata.RPM)
	sum, n = 0, 0
	for i := range wi {
		if tps[i] > 95 && rpm[i] > 4000 && rpm[i] < 6000 {
			sum += wi[i]
			n++
		}
	}
	if n == 0 || sum/float64(n) < 3 {
		t.Errorf("mean wastegate correction = %.1f %% over %d samples, want clearly positive", sum/float64(n), n)
	}
}
