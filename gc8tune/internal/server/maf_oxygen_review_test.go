package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// At full throttle with inactive trims, neither a factory A/F ratio nor
// a raw stock oxygen-sensor voltage establishes a calibrated AFR measurement.
// MAF is run with the product defaults. All inputs are synthetic.
func TestReviewDefaultMAFHoldsAirflowWithoutQualifiedWideband(t *testing.T) {
	for _, tc := range []struct{ name, header, reading string }{
		{"factory_air_fuel_ratio", "Air/Fuel Sensor #1 (lambda)", "0.76"},
		{"stock_front_voltage_only", "Front O2 sensor (V)", "0.20"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const point = 40
			a := newApp(t)
			source := plainTune()
			original, err := tune.Parse(source)
			if err != nil {
				t.Fatal(err)
			}
			maf := model.Bind(original).Table(model.MAFScale)
			a.must("POST", "/api/tune?slot=current", source, nil)
			var csv strings.Builder
			fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF sensor voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),"+tc.header)
			for i := 0; i < 300; i++ {
				fmt.Fprintf(&csv, "%.1f,4000,2.0,100,90,%g,0.80,0,0,%s\n", float64(i)/10, maf.X[point], tc.reading)
			}
			a.must("POST", "/api/logs", []byte(csv.String()), nil)
			var run struct{ View proposalView }
			a.must("POST", "/api/autotune/run", map[string]any{"module": "maf"}, &run)
			for _, m := range run.View.Proposal.Maps {
				for _, c := range m.Cells {
					if c.New < c.Old {
						t.Errorf("default MAF proposed reducing %s[%d,%d] from %g to %g", m.MapID, c.Row, c.Col, c.Old, c.New)
					}
				}
			}
			if run.View.Pending == 0 {
				return
			}
			// If it produced a change, check what reaches the downloaded file.
			var applied struct{ Result applyResult }
			apply := map[string]any{"module": "maf", "run": run.View.Run, "rev": run.View.Rev}
			code := a.call("POST", "/api/autotune/apply", apply, &applied)
			if code == http.StatusConflict || code == http.StatusUnprocessableEntity {
				return
			}
			if code != http.StatusOK {
				t.Fatalf("unexpected apply HTTP %d", code)
			}
			for _, c := range applied.Result.Changes {
				if c.MapID == model.MAFScale && c.Row == 0 && c.Col == point {
					t.Logf("accepted MAF[%d] %s to %s", point, c.Old, c.New)
				}
			}
			var written struct{ Result writeResult }
			write := map[string]any{"name": "synthetic-maf", "ack": true, "ackKey": a.ackKey()}
			code = a.call("POST", "/api/draft/write", write, &written)
			if code == http.StatusConflict || code == http.StatusUnprocessableEntity {
				return
			}
			if code != http.StatusOK || written.Result.Draft.SHA == "" {
				t.Fatalf("unexpected write response HTTP %d", code)
			}
			code, body, _ := a.download("?sha=" + written.Result.Draft.SHA)
			if code != http.StatusOK || sha(body) != written.Result.Draft.SHA {
				t.Fatalf("draft download mismatch, HTTP %d", code)
			}
			out, err := tune.Parse(body)
			if err != nil {
				t.Fatal(err)
			}
			changes, _ := tune.Diff(original, out)
			for _, cell := range changes {
				if cell.MapID == model.MAFScale && cell.NewValue < cell.OldValue {
					t.Errorf("exported MAF[%d] reduction from %g to %g", cell.Col, cell.OldValue, cell.NewValue)
				}
			}
		})
	}
}
