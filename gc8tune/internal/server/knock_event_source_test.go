package server

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/autotune"
)

// Sorting events by depth must preserve the identity of each original
// recording even when the files have the same name and are closed later.
func TestKnockEventsNameTheirExactSource(t *testing.T) {
	a := resultApp{app: newApp(t)}
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	for _, depth := range []int{2, 4} {
		var csv strings.Builder
		fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Feedback knock correction (deg)")
		for i := 0; i < 25; i++ {
			v := 0
			if i >= 8 {
				v = -depth
			}
			fmt.Fprintf(&csv, "%.1f,3200,1.8,%d\n", float64(i)/10, v)
		}
		a.mustUploadAs("/api/logs", "pull.csv", []byte(csv.String()))
	}
	logs := a.state().Logs
	if len(logs) != 2 || logs[0].ID == logs[1].ID {
		t.Fatalf("wrong sources: %+v", logs)
	}
	type answer struct {
		View struct {
			From     []resultLog
			Proposal struct {
				Extra struct{ Events []autotune.KnockEvent }
			}
		}
	}
	var run answer
	a.must("POST", "/api/autotune/run", map[string]any{"module": "knock", "logs": []int{logs[0].ID, logs[1].ID}}, &run)
	if len(run.View.From) != 2 || len(run.View.Proposal.Extra.Events) != 2 {
		t.Fatalf("missing sources or events: %+v", run)
	}
	for _, ev := range run.View.Proposal.Extra.Events {
		want := 0
		if ev.Depth == 4 {
			want = 1
		}
		if ev.SourceIndex != want {
			t.Fatalf("depth %.1f came from source %d", ev.Depth, ev.SourceIndex)
		}
		from := run.View.From[ev.SourceIndex]
		if from.ID != logs[want].ID || !from.Added.Equal(logs[want].Added) || from.Now != "open" {
			t.Errorf("recording identity mismatch: %+v", from)
		}
	}
	a.must("POST", "/api/logs/remove", map[string]int{"id": logs[1].ID}, nil)
	var after answer
	a.must("GET", "/api/autotune/proposal?module=knock", nil, &after)
	if after.View.From[1].ID != logs[1].ID || after.View.From[1].Now != "closed" || after.View.From[0].Now != "open" {
		t.Errorf("closed source substituted or lost: %+v", after.View.From)
	}
}
