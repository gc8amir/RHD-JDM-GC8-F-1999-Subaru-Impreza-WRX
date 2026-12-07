package server

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// This test uses the server package's fabricated AE481 fixture. The only
// operator actions are importing a CSV, running Fuel, accepting the result,
// and writing and downloading a local draft. No ECU or owner's files are used.
//
// Each case lacks an independently qualified and consistent measurement of a
// rich mixture. A request to allow a leaner proposal grants permission for
// that direction; it does not supply the evidence for it.
func TestReviewUnqualifiedOxygenCannotRemoveFuelThroughExport(t *testing.T) {
	const row, col = 8, 11
	for _, tc := range []struct {
		name    string
		header  string // one or more oxygen columns, in their original units
		values  string
		options map[string]bool
	}{
		{"factory_air_fuel_ratio", "Air/Fuel Sensor #1 (lambda)", "0.76", map[string]bool{"correct": true, "allowLeaner": true}},
		{"generic_lambda", "Lambda", "0.76", map[string]bool{"correct": true, "allowLeaner": true}},
		{"stock_front_voltage_only", "Front O2 sensor (V)", "0.20", map[string]bool{"correct": true, "allowLeaner": true}},
		{"disagreeing_oxygen_sensors", "Wideband lambda (lambda),Front O2 sensor (V)", "0.752,0.20", map[string]bool{"correct": true, "allowLeaner": true}},
		{"report_only_defaults", "Air/Fuel Sensor #1 (lambda)", "0.76", nil},
		{"fuel_removal_disabled", "Air/Fuel Sensor #1 (lambda)", "0.76", map[string]bool{"correct": true, "allowLeaner": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(t)
			original := plainTune()
			baseline, err := tune.Parse(original)
			if err != nil {
				t.Fatal(err)
			}
			table := model.Bind(baseline).Table(model.FuelBase)
			a.must("POST", "/api/tune?slot=current", original, nil)
			var csv strings.Builder
			fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),"+tc.header)
			for i := 0; i < 300; i++ {
				fmt.Fprintf(&csv, "%.1f,%g,%g,100,90,0.80,0,0,%s\n", float64(i)/10, table.Y[row], table.X[col], tc.values)
			}
			a.must("POST", "/api/logs", []byte(csv.String()), nil)

			run := map[string]any{"module": "fuel"}
			if tc.options != nil {
				run["options"] = tc.options
			}
			var p struct{ View proposalView }
			a.must("POST", "/api/autotune/run", run, &p)
			for _, m := range p.View.Proposal.Maps {
				for _, cell := range m.Cells {
					if cell.New < cell.Old {
						t.Errorf("proposed fuel reduction on %s[%d,%d] from %g to %g", m.MapID, cell.Row, cell.Col, cell.Old, cell.New)
					}
				}
			}

			// Keep probing after a bad proposal so an accepting or exporting
			// endpoint cannot escape coverage simply because Fuel failed first.
			apply := map[string]any{"module": "fuel", "run": p.View.Run, "rev": p.View.Rev}
			var applied struct{ Result applyResult }
			code := a.call("POST", "/api/autotune/apply", apply, &applied)
			if code != http.StatusOK && code != http.StatusConflict && code != http.StatusUnprocessableEntity {
				t.Fatalf("unexpected apply response HTTP %d", code)
			}
			for _, cell := range applied.Result.Changes {
				oldVal, errOld := strconv.ParseFloat(cell.Old, 64)
				newVal, errNew := strconv.ParseFloat(cell.New, 64)
				if errOld != nil || errNew != nil {
					t.Fatalf("unexpected nonnumeric Fuel change: %+v", cell)
				}
				if newVal < oldVal {
					t.Errorf("accepted fuel reduction on %s[%d,%d] from %g to %g", cell.MapID, cell.Row, cell.Col, oldVal, newVal)
				}
			}

			// Acknowledge ordinary draft lint, exactly as a human reviewer
			// can. A safe result may leave an empty draft that cannot be written.
			var written struct{ Result writeResult }
			write := map[string]any{"name": "synthetic-oxygen", "ack": true, "ackKey": a.ackKey()}
			code = a.call("POST", "/api/draft/write", write, &written)
			if code == http.StatusConflict || code == http.StatusUnprocessableEntity {
				return
			}
			if code != http.StatusOK || written.Result.Draft.SHA == "" {
				t.Fatalf("unexpected draft write response HTTP %d", code)
			}
			code, body, _ := a.download("?sha=" + written.Result.Draft.SHA)
			if code != http.StatusOK || sha(body) != written.Result.Draft.SHA {
				t.Fatalf("draft download mismatch, HTTP %d", code)
			}
			out, err := tune.Parse(body)
			if err != nil {
				t.Fatal(err)
			}
			changes, structural := tune.Diff(baseline, out)
			if len(structural) > 0 {
				t.Fatalf("emitted tune has unexpected structural changes: %v", structural)
			}
			for _, cell := range changes {
				if cell.NewValue < cell.OldValue {
					t.Errorf("exported fuel reduction on %s[%d,%d] from %g to %g", cell.MapID, cell.Row, cell.Col, cell.OldValue, cell.NewValue)
				}
			}
		})
	}
}
