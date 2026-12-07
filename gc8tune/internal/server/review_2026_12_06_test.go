package server

// The tests of the outside review of 2026-12-06, which was made against
// commit 26e6b0b (docs/reviews/2026-12-06-chatgpt/received/probes). Each one
// failed on that commit and passes now. They stand here as they were
// received, except where a comment that begins with "Changed here:" says
// what was changed and why. The tests the fixes were written with are in the
// files named beside each finding in docs/reviews/2026-12-06-chatgpt/README.md.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// Finding 1.3.
func TestAuditAdvanceCannotOutliveReference(t *testing.T) {
	for _, action := range []string{"replace", "close"} {
		t.Run(action, func(t *testing.T) {
			a := newApp(t)
			ref := plainTune()
			cur, err := tune.Parse(ref)
			if err != nil {
				t.Fatal(err)
			}
			const r, c = 9, 9
			m := cur.Map(model.SparkBase)
			if _, err := m.Set(r, c, m.Value(r, c)-2); err != nil {
				t.Fatal(err)
			}
			base := model.Bind(cur).Table(model.SparkBase)
			a.must("POST", "/api/tune?slot=current", cur.Bytes(), nil)
			a.must("POST", "/api/tune?slot=reference", ref, nil)
			// Changed here: the log holds the front oxygen sensor reading
			// rich, the manifold pressure and the boost target the ECU
			// logged. Since findings 2.1 to 2.3 timing is given back only on
			// a cell where every row of the logs holds the readings that
			// could speak against it (internal/autotune/against.go); the log
			// as received held none of them, and no advance was pending.
			var csv strings.Builder
			csv.WriteString("Time (s),Engine speed (rpm),Engine load (g/rev),Throttle position (%),Coolant temperature (°C),Knock correction (°),Fine learning knock correction (°),Ignition advance multiplier,Front O2 sensor (V),Manifold absolute pressure (kPa),Target boost (kPa)\n")
			for i := 0; i < 600; i++ {
				fmt.Fprintf(&csv, "%.1f,%g,%g,70,90,0,0,1,0.88,160,160\n", float64(i)/10, base.Y[r], base.X[c])
			}
			a.must("POST", "/api/logs", []byte(csv.String()), nil)
			var result struct{ View proposalView }
			a.must("POST", "/api/autotune/run", map[string]any{"module": "knock", "options": map[string]any{"advance": true}}, &result)
			if result.View.Pending == 0 {
				t.Fatalf("setup failure: no pending advance: %s", result.View.Proposal.Summary)
			}
			if action == "replace" {
				a.must("POST", "/api/tune?slot=reference", cur.Bytes(), nil)
			} else {
				a.must("POST", "/api/reference/close", nil, nil)
			}
			var applied struct{ Result applyResult }
			code := a.call("POST", "/api/autotune/apply", map[string]any{"module": "knock", "rev": result.View.Rev, "run": result.View.Run}, &applied)
			for _, ch := range applied.Result.Changes {
				if ch.MapID == model.SparkBase && ch.Row == r && ch.Col == c {
					t.Fatalf("after reference %s, HTTP %d applied old advance from %s to %s in cell [%d,%d]", action, code, ch.Old, ch.New, r, c)
				}
			}
		})
	}
}

// Finding 1.4.
func TestAuditUnknownFirmwareCannotPublishDraft(t *testing.T) {
	a := newApp(t)
	f, err := tune.Parse(plainTune())
	if err != nil {
		t.Fatal(err)
	}
	prior := []byte(fmt.Sprintf("%q: %q", ".rom_id", f.RomID()))
	unknown := bytes.Replace(plainTune(), prior, []byte(`".rom_id": "foreign-sdk-test"`), 1)
	if bytes.Equal(unknown, plainTune()) {
		t.Fatal("setup: could not change ROM identity")
	}
	if code := a.call("POST", "/api/tune?slot=current", unknown, nil); code != 200 {
		return
	}
	// Changed here: the test changed a cell with addTo, which fails the test
	// when the edit is refused. The file is opened for looking only now, so
	// the edit is refused; the test asks for it and goes on, to try the
	// write it is about.
	var mv testMap
	a.must("GET", "/api/map?id="+model.SparkBase, nil, &mv)
	edit := a.call("POST", "/api/edit", map[string]any{"mapId": model.SparkBase, "cells": []map[string]any{{"r": 9, "c": 9, "v": *mv.Draft.Value[9][9] - 1}}}, nil)
	if edit == 200 {
		t.Errorf("HTTP 200 changed a cell of an AE481 tune naming unqualified firmware")
	}
	code := a.call("POST", "/api/draft/write", map[string]any{"name": "unqualified", "ack": true, "ackKey": a.ackKey()}, nil)
	if code == 200 {
		data, err := os.ReadFile(filepath.Join(a.dir, "data", "drafts", "unqualified.tune"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := tune.Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("HTTP 200 published an edited AE481 draft naming unqualified firmware %q", got.RomID())
	}
}

// Finding 1.2.
func TestAuditOldDownloadCannotReturnAnotherDraft(t *testing.T) {
	a := newApp(t)
	writeFirst := func(name string, delta float64) writeResult {
		a.must("POST", "/api/tune?slot=current", plainTune(), nil)
		addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, delta)
		var response struct{ Result writeResult }
		a.must("POST", "/api/draft/write", map[string]any{"name": name, "ack": true, "ackKey": a.ackKey()}, &response)
		return response.Result
	}
	old := writeFirst("first", -1)
	// Changed here: the link was built from old.Index, the place of the
	// draft in the list, which the answer to a write no longer carries. The
	// first draft stood in place 0, so that is the link the page of the
	// reviewed commit had drawn for it.
	url := fmt.Sprintf("%s/api/draft/download?i=%d", a.ts.URL, 0)
	newer := writeFirst("second", -2)
	if old.Draft.SHA == newer.Draft.SHA {
		t.Fatal("setup produced identical drafts")
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-GC8-Token", "test-token")
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode == 200 && sha(data) != old.Draft.SHA {
		t.Fatalf("the first draft's saved download URL returned HTTP 200 containing second draft %v, with content disposition %q", sha(data) == newer.Draft.SHA, response.Header.Get("Content-Disposition"))
	}
	// Changed here: added. The link the page draws now names the draft by
	// its SHA-256; kept from before the tune was opened again, it must give
	// that draft or nothing.
	req, err = http.NewRequest("GET", a.ts.URL+"/api/draft/download?sha="+old.Draft.SHA, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-GC8-Token", "test-token")
	again, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Body.Close()
	data, err = io.ReadAll(again.Body)
	if err != nil {
		t.Fatal(err)
	}
	if again.StatusCode == 200 && sha(data) != old.Draft.SHA {
		t.Fatalf("the first draft's link by SHA-256 returned HTTP 200 with other bytes (the second draft: %v)", sha(data) == newer.Draft.SHA)
	}
}
