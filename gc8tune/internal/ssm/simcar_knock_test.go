package ssm

import (
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// The two ignition values that have no log key (what they report on the
// real ECU is not verified) are still filled by the simulated car. Left
// at a raw 0 they read (0 - 128) / 2 = -64 degrees on the Live screen for
// as long as the simulated car runs.
func TestTheSimulatedCarShowsIgnitionValuesACarCouldShow(t *testing.T) {
	f, err := tune.Parse(sim.Tune(sim.TuneOptions{}))
	if err != nil {
		t.Fatal(err)
	}
	e := NewSimCar(model.Bind(f), 1)
	e.RealTime = false
	c := client(e)
	if _, err := c.Init(); err != nil {
		t.Fatal(err)
	}
	var chosen []Param
	for _, id := range []string{"knock", "ign_learned"} {
		p, ok := ParamByID(id)
		if !ok {
			t.Fatalf("no parameter %q", id)
		}
		if p.Key != "" {
			t.Fatalf("%q has the log key %q: this test is about values without one", id, p.Key)
		}
		chosen = append(chosen, p)
	}
	pl, err := NewPlan(chosen)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		v, err := c.Poll(pl)
		if err != nil {
			t.Fatal(err)
		}
		for j, p := range chosen {
			// Both are retard in the simulated engine: zero or
			// below, and nowhere near -64.
			if v[j] < -20 || v[j] > 0.5 {
				t.Fatalf("reading %d: %s reads %v degrees", i, p.Name, v[j])
			}
		}
	}
}
