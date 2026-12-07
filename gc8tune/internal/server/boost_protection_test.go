package server

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// A single adverse observation in a steady pull must survive import, oxygen
// qualification, proposal generation and acceptance. A clean copy must still
// produce a nonzero, applicable wastegate correction through the same routes.
func TestBoostProposalRequiresProtectedMeasurements(t *testing.T) {
	for _, condition := range []string{"clean", "lean row", "unknown duty headroom"} {
		t.Run(condition, func(t *testing.T) {
			a := newApp(t)
			raw := plainTune()
			f, err := tune.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			a.must("POST", "/api/tune?slot=current", raw, nil)
			duty := model.Bind(f).WGBaseDuty(4000, 100) + 5
			var csv strings.Builder
			fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle position (%),Feedback knock correction (deg),Fine learning knock correction (deg),Ignition advance multiplier (fraction),Wideband lambda (lambda),Lambda target (lambda),Manifold absolute pressure (kPa),Barometric pressure (kPa),Boost target absolute (kPa),Injector duty cycle (%),Wastegate duty cycle (%)")
			for i := 0; i < 300; i++ {
				lambda, idc := 0.8, "55"
				if i == 150 {
					switch condition {
					case "lean row":
						lambda = 0.95
					case "unknown duty headroom":
						idc = ""
					}
				}
				fmt.Fprintf(&csv, "%.1f,4000,1.6,100,0,0,1,%.2f,.80,170,100,170,%s,%g\n", float64(i)/10, lambda, idc, duty)
			}
			uploadSynchronousController(a, raw, []byte(csv.String()))
			var run resultAnswer
			a.must("POST", "/api/autotune/run", map[string]any{"module": "boost"}, &run)
			if run.View == nil {
				t.Fatal("missing boost report")
			}
			if condition == "clean" {
				if run.View.Pending == 0 {
					t.Fatal("clean, qualified drive gave no correction")
				}
				code, ans := (resultApp{app: a}).accept("boost", run)
				if code != 200 || len(ans.Result.Changes) == 0 {
					t.Fatalf("clean proposal acceptance HTTP %d with %d changes", code, len(ans.Result.Changes))
				}
				return
			}
			if run.View.Pending != 0 {
				t.Fatalf("%s authorized %d editable cells", condition, run.View.Pending)
			}
			code, ans := (resultApp{app: a}).accept("boost", run)
			if len(ans.Result.Changes) > 0 {
				t.Fatalf("%s accepted %d changes (HTTP %d)", condition, len(ans.Result.Changes), code)
			}
		})
	}
}
