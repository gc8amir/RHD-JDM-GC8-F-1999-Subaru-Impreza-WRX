package defs

import (
	"encoding/json"
	"strings"
	"testing"
)

// A second size is an exception to the rule that a table of another size
// makes the whole tune look-only, so the definitions name it in one place
// and for one reason. This pins which map has one, and what the loader
// refuses: a second size that is the first, one without its reason, and one
// on an axis map (an axis of another length moves every table that uses it).
func TestTheDefinitionsNameOneSecondSize(t *testing.T) {
	for _, m := range AE481().Maps {
		if m.Alt == nil {
			continue
		}
		if m.ID != "pe_delay" {
			t.Errorf("%s names a second size; only the power mode delay table is known to have one", m.ID)
			continue
		}
		if m.Rows() != 1 || m.Cols() != 4 || m.Alt.Rows != 1 || m.Alt.Cols != 5 || !strings.Contains(m.Alt.Note, "cannot be edited") {
			t.Errorf("pe_delay: %d×%d, second size %+v", m.Rows(), m.Cols(), *m.Alt)
		}
	}
	if m := AE481().Map("pe_delay"); m == nil || m.Alt == nil {
		t.Fatal("the power mode delay table names no second size")
	}

	with := func(id string, alt any) error {
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range doc["maps"].([]any) {
			if m := e.(map[string]any); m["id"] == id {
				m["alt"] = alt
				found = true
			}
		}
		if !found {
			t.Fatalf("no map %s in the definitions", id)
		}
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		_, err = parse(b)
		return err
	}
	if err := with("pe_delay", map[string]any{"rows": 1, "cols": 5, "note": "why"}); err != nil {
		t.Fatalf("a second size with a reason is refused: %v", err)
	}
	for name, bad := range map[string]struct {
		id  string
		alt map[string]any
	}{
		"the first size again": {"pe_delay", map[string]any{"rows": 1, "cols": 4, "note": "why"}},
		"no reason":            {"pe_delay", map[string]any{"rows": 1, "cols": 5}},
		"no columns":           {"pe_delay", map[string]any{"rows": 1, "cols": 0, "note": "why"}},
		"no rows":              {"pe_delay", map[string]any{"rows": 0, "cols": 5, "note": "why"}},
		"on an axis map":       {"pe_delay_index", map[string]any{"rows": 1, "cols": 5, "note": "why"}},
	} {
		if err := with(bad.id, bad.alt); err == nil || !strings.Contains(err.Error(), "second size") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
