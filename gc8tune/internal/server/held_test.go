package server

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/autotune"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// A change that a reading in the logs speaks against, or that the logs
// cannot rule out, is held: the answer lists it with its map, with what
// asked for it and what holds it, and nothing that accepts suggestions
// applies it. The outside review of commit ba77885 asked for this as a pair
// at the level of the server: the same cell, once with logs that hold every
// reading and nothing against the change, once with logs that speak against
// it (docs/reviews/2026-12-06-chatgpt/README.md, findings 2.1 to 2.3).

// heldAnswer is what a run of an analysis answers, as far as these tests
// read it.
type heldAnswer struct {
	View struct {
		Run     int `json:"run"`
		Rev     int `json:"rev"`
		Pending int `json:"pending"`
		From    []struct {
			Name string `json:"name"`
			Now  string `json:"now"`
			ID   int    `json:"id"`
		} `json:"from"`
		Proposal struct {
			Summary string `json:"summary"`
			Maps    []struct {
				MapID string                `json:"mapId"`
				Cells []autotune.CellChange `json:"cells"`
				Held  []autotune.HeldChange `json:"held"`
			} `json:"maps"`
			Findings []struct {
				Title string `json:"title"`
			} `json:"findings"`
		} `json:"proposal"`
	} `json:"view"`
}

// cell returns the suggestion and the held change on a cell of a map.
func (h heldAnswer) cell(id string, r, c int) (*autotune.CellChange, *autotune.HeldChange) {
	var ch *autotune.CellChange
	var hc *autotune.HeldChange
	for _, m := range h.View.Proposal.Maps {
		if m.MapID != id {
			continue
		}
		for i := range m.Cells {
			if m.Cells[i].Row == r && m.Cells[i].Col == c {
				ch = &m.Cells[i]
			}
		}
		for i := range m.Held {
			if m.Held[i].Row == r && m.Held[i].Col == c {
				hc = &m.Held[i]
			}
		}
	}
	return ch, hc
}

// why returns the reason of a held change that holds part, or nil.
func why(h *autotune.HeldChange, part string) *autotune.Against {
	if h == nil {
		return nil
	}
	for i := range h.Why {
		if strings.Contains(h.Why[i].What, part) {
			return &h.Why[i]
		}
	}
	return nil
}

// index returns the place of v on an axis, or fails the test.
func index(t *testing.T, axis []float64, v float64) int {
	t.Helper()
	for i, x := range axis {
		if x == v {
			return i
		}
	}
	t.Fatalf("%v is not a breakpoint of %v", v, axis)
	return -1
}

// A minute of boost steady on its target at 4000 rpm and full throttle with
// the ECU adding 5 % duty: the cell at 4000 rpm in the last throttle column
// is asked to gain duty. With knock retard and a wideband 25 % leaner than
// commanded on the same rows (the review's probe), or without the logged
// boost target, it is held instead, and accepting every suggestion leaves it
// as it was.
func TestAHeldDutyChangeIsListedAndNeverApplied(t *testing.T) {
	cur := plainTune()
	f, err := tune.Parse(cur)
	if err != nil {
		t.Fatal(err)
	}
	cal := model.Bind(f)
	wg := cal.Table(model.WGBase)
	r, c := index(t, wg.Y, 4000), len(wg.X)-1
	base := cal.WGBaseDuty(4000, 100)
	pull := func(knock, lambda float64, target bool) []byte {
		var b strings.Builder
		b.WriteString("Time (s),Engine speed (rpm),Throttle position (%),Manifold absolute pressure (kPa),Wastegate duty (%),Wastegate duty integral (%),Atmospheric pressure (kPa),Coolant temperature (°C),Knock correction (°),Engine load (g/rev),Target lambda,Wideband lambda")
		if target {
			b.WriteString(",Target boost (kPa)")
		}
		b.WriteString("\n")
		for i := 0; i < 600; i++ {
			fmt.Fprintf(&b, "%.1f,4000,100,215,%.2f,5,100,90,%g,2,0.8,%g", float64(i)/10, base+5, knock, lambda)
			if target {
				b.WriteString(",215")
			}
			b.WriteString("\n")
		}
		return []byte(b.String())
	}
	for _, tc := range []struct {
		name    string
		log     []byte
		holds   []string // parts of the reasons the cell is held for; none: duty is raised
		finding string
	}{
		{name: "clean", log: pull(0, 0.8, true)},
		{name: "knock retard and a lean wideband", log: pull(-4.2, 1.0, true), holds: []string{"knock retard, up to 4.2°", "25 % leaner than commanded"}, finding: "Duty not raised where the engine was at a limit"},
		{name: "no logged boost target", log: pull(0, 0.8, false), holds: []string{"with no logged boost target"}, finding: "Duty not raised where a reading was missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp(t)
			a.must("POST", "/api/tune?slot=current", cur, nil)
			a.mustUploadAs("/api/logs", "pull.csv", tc.log)
			var ans heldAnswer
			a.must("POST", "/api/autotune/run", map[string]any{"module": "boost"}, &ans)
			ch, hc := ans.cell(model.WGBase, r, c)
			var applied struct{ Result applyResult }
			a.must("POST", "/api/autotune/apply", map[string]any{"module": "boost", "run": ans.View.Run, "rev": ans.View.Rev}, &applied)
			written := false
			for _, w := range applied.Result.Changes {
				written = written || w.MapID == model.WGBase && w.Row == r && w.Col == c
			}
			if len(tc.holds) == 0 {
				if ch == nil || !(ch.New > ch.Old) || hc != nil || ans.View.Pending == 0 {
					t.Fatalf("duty is not suggested on the cell at 4000 rpm and full throttle: suggestion %+v, held %+v; %s", ch, hc, ans.View.Proposal.Summary)
				}
				if !written {
					t.Errorf("accepting the suggestions does not write the cell: %+v", applied.Result)
				}
				return
			}
			if ch != nil && ch.New > ch.Old {
				t.Errorf("duty is suggested on the cell: %+v", *ch)
			}
			if written {
				t.Errorf("accepting the suggestions writes the held cell: %+v", applied.Result.Changes)
			}
			if hc == nil {
				t.Fatalf("the cell is not listed as held: %s", ans.View.Proposal.Summary)
			}
			// The list of analyses counts it.
			var st struct {
				Proposals map[string]struct {
					Pending int `json:"pending"`
					Held    int `json:"held"`
				} `json:"proposals"`
			}
			a.must("GET", "/api/state", nil, &st)
			if got := st.Proposals["boost"]; got.Held != 1 || got.Pending != 0 {
				t.Errorf("the state counts %d held and %d waiting, want 1 and 0", got.Held, got.Pending)
			}
			if !(hc.Wanted > hc.Old) || hc.Reason == "" {
				t.Errorf("the held change does not say what was asked for: %+v", *hc)
			}
			for _, part := range tc.holds {
				w := why(hc, part)
				if w == nil {
					t.Errorf("the cell is not held for %q: %+v", part, hc.Why)
					continue
				}
				if w.Log != "pull.csv" || !(w.From <= w.At && w.At <= w.To) || w.Secs <= 0 {
					t.Errorf("%q does not say where it was read: %+v", part, *w)
				}
			}
			found := false
			for _, f := range ans.View.Proposal.Findings {
				found = found || f.Title == tc.finding
			}
			if !found {
				t.Errorf("no finding %q: %+v", tc.finding, ans.View.Proposal.Findings)
			}
		})
	}
}

// A minute of quiet, warm running in power mode at 4400 rpm and 1.94 g/rev
// on a tune 2° below its reference there, logged as the owner's car is:
// with the front oxygen sensor and no wideband. 4400 rpm is a row the ECU
// reads up to 4800 rpm, below 5000 rpm, so the front sensor counts as a
// reading of the mixture and timing is suggested. With boost 30 kPa above
// its target the change is held; one row up, at 4800 rpm, a row the ECU
// reads up to 5200 rpm, only a wideband counts and the change is held for
// the lack of one.
func TestAHeldTimingChangeIsListedAndNeverApplied(t *testing.T) {
	ref := plainTune()
	for _, tc := range []struct {
		name    string
		row     int
		mapv    float64
		holds   string
		finding string
	}{
		{name: "clean, front sensor only", row: 9, mapv: 160},
		{name: "boost above its target", row: 9, mapv: 190, holds: "30 kPa above its target", finding: "Timing not restored where the engine was at a limit"},
		{name: "front sensor only at 4800 rpm", row: 10, mapv: 160, holds: "only the front oxygen sensor (a narrowband) read the mixture, on a cell the ECU reads at 5000 rpm or more", finding: "Timing not restored where a reading was missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const col = 9
			cur, base := lowered(t, ref, tc.row, col)
			a := newApp(t)
			a.must("POST", "/api/tune?slot=current", cur, nil)
			a.must("POST", "/api/tune?slot=reference", ref, nil)
			var b strings.Builder
			b.WriteString("Time (s),Engine speed (rpm),Engine load (g/rev),Throttle position (%),Coolant temperature (°C),Knock correction (°),Fine learning knock correction (°),Ignition advance multiplier,Front O2 sensor (V),Manifold absolute pressure (kPa),Target boost (kPa)\n")
			for i := 0; i < 600; i++ {
				fmt.Fprintf(&b, "%.1f,%g,%g,70,90,0,0,1,0.88,%g,160\n", float64(i)/10, base.Y[tc.row], base.X[col], tc.mapv)
			}
			a.mustUploadAs("/api/logs", "drive.csv", []byte(b.String()))
			var ans heldAnswer
			a.must("POST", "/api/autotune/run", map[string]any{"module": "knock", "options": map[string]any{"advance": true}}, &ans)
			ch, hc := ans.cell(model.SparkBase, tc.row, col)
			var applied struct{ Result applyResult }
			a.must("POST", "/api/autotune/apply", map[string]any{"module": "knock", "run": ans.View.Run, "rev": ans.View.Rev}, &applied)
			written := false
			for _, w := range applied.Result.Changes {
				written = written || w.MapID == model.SparkBase && w.Row == tc.row && w.Col == col
			}
			if tc.holds == "" {
				if ch == nil || !(ch.New > ch.Old) || hc != nil {
					t.Fatalf("timing is not suggested on the cell: suggestion %+v, held %+v; %s", ch, hc, ans.View.Proposal.Summary)
				}
				if !strings.Contains(ch.Reason, "only the front oxygen sensor (a narrowband) read the mixture") {
					t.Errorf("the reason does not say that only the front sensor read the mixture: %s", ch.Reason)
				}
				if !written {
					t.Errorf("accepting the suggestions does not write the cell: %+v", applied.Result)
				}
				return
			}
			if ch != nil && ch.New > ch.Old {
				t.Errorf("timing is suggested on the cell: %+v", *ch)
			}
			if written {
				t.Errorf("accepting the suggestions writes the held cell: %+v", applied.Result.Changes)
			}
			w := why(hc, tc.holds)
			if w == nil {
				t.Fatalf("the cell is not held for %q: held %+v; %s", tc.holds, hc, ans.View.Proposal.Summary)
			}
			if w.Log != "drive.csv" || !(w.From <= w.At && w.At <= w.To) || w.Secs <= 0 {
				t.Errorf("%q does not say where it was read: %+v", tc.holds, *w)
			}
			// The page finds the log by the reason's place among the logs
			// of the result, which carries the number of the open log.
			var st struct {
				Logs []struct {
					ID int `json:"id"`
				} `json:"logs"`
			}
			a.must("GET", "/api/state", nil, &st)
			if len(st.Logs) != 1 || w.LogN >= len(ans.View.From) || ans.View.From[w.LogN].ID != st.Logs[0].ID || ans.View.From[w.LogN].Now != "open" {
				t.Errorf("the reason's log (%d among %+v) is not the open log %+v", w.LogN, ans.View.From, st.Logs)
			}
			found := false
			for _, f := range ans.View.Proposal.Findings {
				found = found || f.Title == tc.finding
			}
			if !found {
				t.Errorf("no finding %q: %+v", tc.finding, ans.View.Proposal.Findings)
			}
		})
	}
}

// lowered returns a copy of a tune with one cell of the base ignition map
// 2° lower, and that map.
func lowered(t *testing.T, tuneBytes []byte, r, c int) ([]byte, *model.Table) {
	t.Helper()
	f, err := tune.Parse(tuneBytes)
	if err != nil {
		t.Fatal(err)
	}
	m := f.Map(model.SparkBase)
	if _, err := m.Set(r, c, m.Value(r, c)-2); err != nil {
		t.Fatal(err)
	}
	return f.Bytes(), model.Bind(f).Table(model.SparkBase)
}
