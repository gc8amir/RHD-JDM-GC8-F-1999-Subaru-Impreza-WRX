package autotune

import (
	"math"
	"math/rand"
	"testing"
	"time"

	"gc8tune/internal/logdata"
)

// activeSlow is the plain definition of active: look at every sample within
// ±half seconds.
func activeSlow(l *logdata.Log, v []float64, half, minRange float64) []bool {
	n := len(v)
	out := make([]bool, n)
	for i := 0; i < n; i++ {
		mn, mx := math.Inf(1), math.Inf(-1)
		for j := 0; j < n; j++ {
			if j != i && math.Abs(l.Time[j]-l.Time[i]) > half {
				continue
			}
			if math.IsNaN(v[j]) {
				continue
			}
			mn, mx = math.Min(mn, v[j]), math.Max(mx, v[j])
		}
		out[i] = mx-mn > minRange
	}
	return out
}

func TestActiveMatchesItsDefinition(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for round := 0; round < 300; round++ {
		n := 1 + rng.Intn(120)
		l := &logdata.Log{Time: make([]float64, n), Gap: make([]bool, n)}
		v := make([]float64, n)
		tm := 0.0
		for i := 0; i < n; i++ {
			switch rng.Intn(6) {
			case 0: // the clock stands still
			case 1:
				tm += 5 * rng.Float64() // a pause
			default:
				tm += 0.05 + 0.1*rng.Float64()
			}
			l.Time[i] = tm
			switch rng.Intn(8) {
			case 0:
				v[i] = math.NaN()
			case 1:
				if i > 0 {
					v[i] = v[i-1] // a value that repeats
				}
			default:
				v[i] = math.Round(rng.NormFloat64()*40) / 100
			}
		}
		half := []float64{0, 0.2, 1, 3}[rng.Intn(4)]
		minRange := []float64{0, 0.2, 0.5}[rng.Intn(3)]
		got, want := active(l, v, half, minRange), activeSlow(l, v, half, minRange)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("round %d, sample %d of %d (window ±%v s, range %v): got %v, want %v\ntime %v\nvalues %v", round, i, n, half, minRange, got[i], want[i], l.Time, v)
			}
		}
	}
}

// A recording whose clock does not advance puts every sample into every
// window. That must still be quick.
func TestActiveWithAStoppedClock(t *testing.T) {
	const n = 400_000
	l := &logdata.Log{Time: make([]float64, n), Gap: make([]bool, n)}
	v := make([]float64, n)
	for i := range v {
		v[i] = float64(i%7) * 0.1
	}
	start := time.Now()
	out := active(l, v, 1.0, 0.2)
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
	if !out[0] || !out[n-1] {
		t.Error("a moving value was reported as still")
	}
}

// handLog builds a log sampled every 0.1 s from named columns.
func handLog(name string, n int, cols map[string]func(i int) float64) *logdata.Log {
	l := &logdata.Log{Name: name}
	l.Time = make([]float64, n)
	l.Gap = make([]bool, n)
	for i := range l.Time {
		l.Time[i] = float64(i) * 0.1
	}
	for _, info := range logdata.Known {
		f, ok := cols[info.Key]
		if !ok {
			continue
		}
		d := make([]float64, n)
		for i := range d {
			d[i] = f(i)
		}
		l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: d})
	}
	return l
}

func konst(v float64) func(int) float64 { return func(int) float64 { return v } }

// withReadings adds to a made-up log, where it does not hold them already,
// the readings that the rule holding more timing and more duty asks of every
// row (against.go, protection_evidence.go): a wideband on the commanded
// mixture, boost on the target the ECU logged, the barometer and the
// injector duty. Tests that are about something else use it, so that a
// change their drive asks for is not held for a reading the drive lacks.
func withReadings(l *logdata.Log) *logdata.Log {
	add := func(key string, v float64) {
		if l.Has(key) {
			return
		}
		info, _ := logdata.InfoFor(key)
		d := make([]float64, l.Len())
		for i := range d {
			d[i] = v
		}
		l.Add(&logdata.Channel{Name: info.Name, Key: key, Units: info.Units, SrcUnits: info.Units, Data: d})
	}
	add(logdata.LambdaTarget, 0.8)
	add(logdata.Lambda, 0.8)
	add(logdata.MAP, 150)
	add(logdata.BoostTarget, 150)
	add(logdata.Baro, 100)
	add(logdata.InjDuty, 55)
	return l
}
