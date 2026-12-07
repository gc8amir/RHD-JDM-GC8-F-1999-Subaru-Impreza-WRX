package server

import (
	"fmt"
	"net/http"
	"testing"
)

func TestDraftReplacementRequiresReviewedRevisionAndDiscard(t *testing.T) {
	for _, demo := range []bool{false, true} {
		name := "current"
		if demo {
			name = "demo"
		}
		t.Run(name, func(t *testing.T) {
			a := newApp(t)
			a.must("POST", "/api/tune?slot=current", plainTune(), nil)
			previous := a.rev()
			a.must("POST", "/api/edit", map[string]any{"mapId": "learned_spark_mt", "cells": []map[string]any{{"r": 0, "c": 0, "v": 3}}}, nil)
			var before stateView
			a.must("GET", "/api/state", nil, &before)
			if before.Draft.Changes != 2 || !before.Draft.CanUndo {
				t.Fatalf("fixture did not change two cells: %+v", before.Draft)
			}
			replace := func(query string) int {
				if demo {
					return a.call("POST", "/api/demo?"+query, nil, nil)
				}
				return a.call("POST", "/api/tune?slot=current&"+query, plainTune(), nil)
			}
			for _, query := range []string{"", fmt.Sprintf("rev=%d&discard=true", previous), fmt.Sprintf("rev=%d", before.Draft.Rev)} {
				if status := replace(query); status != http.StatusConflict {
					t.Fatalf("unreviewed replacement %q: HTTP %d", query, status)
				}
				var after stateView
				a.must("GET", "/api/state", nil, &after)
				if after.Current.SHA != before.Current.SHA || after.Draft.Rev != before.Draft.Rev || after.Draft.Changes != 2 || !after.Draft.CanUndo {
					t.Fatalf("rejected replacement changed current, edits or undo: %+v", after.Draft)
				}
			}
			if status := replace(fmt.Sprintf("rev=%d&discard=true", before.Draft.Rev)); status != 200 {
				t.Fatalf("reviewed replacement: HTTP %d", status)
			}
			var after stateView
			a.must("GET", "/api/state", nil, &after)
			if after.Current.Demo != demo || after.Draft.Rev <= before.Draft.Rev || after.Draft.Changes != 0 || after.Draft.CanUndo {
				t.Fatalf("confirmed replacement did not open expected clean draft: %+v", after.Draft)
			}
		})
	}
}
