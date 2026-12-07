package server

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gc8tune/internal/defs"
	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/tune"
)

// The definitions of the vendor's stable program give the power mode delay
// table four values and those of its beta five (docs/safety-and-limits.md).
// A file with five is a file of a layout that is known, not a file to doubt
// as a whole: it can be edited, analysed and written. The table itself is
// shown in file order, cannot be edited and is written back as it was read.
// A size nothing explains still makes the whole tune look-only
// (table_layout_test.go).

// betaLike returns the test tune the way the beta's definitions describe a
// file: the delay table with five values, and two maps this program has no
// description of. (No file the beta saved was seen here.)
func betaLike(t *testing.T) []byte {
	t.Helper()
	return withMaps(t, withoutMap(t, plainTune(), "pe_delay"),
		mapBlock("pe_delay", "", "8, 7, 6, 5, 9"),
		mapBlock("zz_added_table", "", "1.5, 2.5", "3.5, 4.5"),
		mapBlock("zz_added_value", "ms", "0.125"))
}

// mapBytes returns the bytes of one map of a tune file, braces included.
func mapBytes(t *testing.T, src []byte, id string) []byte {
	t.Helper()
	at := bytes.Index(src, []byte("   \"id\": \""+id+"\",\r\n"))
	if at < 0 {
		t.Fatalf("no map %s in the file", id)
	}
	start := bytes.LastIndex(src[:at], []byte("  {\r\n"))
	end := bytes.Index(src[at:], []byte("\r\n  }"))
	if start < 0 || end < 0 {
		t.Fatalf("map %s is not a block", id)
	}
	return src[start : at+end+len("\r\n  }")]
}

func TestAFileWithTheBetasDelayTableIsNotLookOnly(t *testing.T) {
	data := betaLike(t)
	f, err := tune.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	cal := model.Bind(f)
	var second, mismatch int
	for _, is := range cal.Report.Issues {
		switch is.Kind {
		case defs.SecondSize:
			second++
			if is.MapID != "pe_delay" || is.Severity != defs.Info || !strings.Contains(is.Message, "1×5") || !strings.Contains(is.Message, "1×4") {
				t.Errorf("the note on the delay table: %+v", is)
			}
		case defs.ShapeMismatch:
			mismatch++
		}
	}
	if second != 1 || mismatch != 0 {
		t.Fatalf("%d note(s) of a second size and %d of an unexplained size, want 1 and 0", second, mismatch)
	}
	if why := cal.Report.Kept["pe_delay"]; !strings.Contains(why, "1×5") || len(cal.Report.Kept) != 1 {
		t.Fatalf("kept as they are: %v", cal.Report.Kept)
	}
	if why := viewOnly(cal); why != "" {
		t.Fatalf("the tune is look-only: %s", why)
	}
}

func TestTheBetasDelayTableIsKeptAndTheRestCanBeWorkedOn(t *testing.T) {
	data := betaLike(t)
	a := newApp(t)
	a.mustUploadAs("/api/tune?slot=current", "beta-like.tune", data)
	s := a.sv.s
	if s.current.ViewOnly != "" {
		t.Fatalf("the tune is look-only: %s", s.current.ViewOnly)
	}
	// Only the delay table is closed to edits, and it says why.
	for _, m := range s.mapList() {
		if m.ID == "pe_delay" {
			if !strings.Contains(m.ReadOnly, "1×5") || !strings.Contains(m.ReadOnly, "cannot be edited") {
				t.Fatalf("the delay table says %q", m.ReadOnly)
			}
			continue
		}
		if m.ReadOnly != "" {
			t.Fatalf("map %s cannot be edited: %s", m.ID, m.ReadOnly)
		}
	}
	// The table is shown as the file holds it: five values in file order
	// under the numbers 1 to 5, not under the four band names of the
	// description, and with the reason on it.
	var mv struct {
		Info struct {
			ReadOnly string `json:"readOnly"`
		} `json:"info"`
		X struct {
			Labels []string `json:"labels"`
		} `json:"x"`
		Draft struct {
			Text [][]string `json:"text"`
		} `json:"draft"`
	}
	a.must("GET", "/api/map?id=pe_delay", nil, &mv)
	if got := strings.Join(mv.X.Labels, " "); got != "1 2 3 4 5" {
		t.Fatalf("the delay table is shown under %q", got)
	}
	if len(mv.Draft.Text) != 1 || strings.Join(mv.Draft.Text[0], " ") != "8 7 6 5 9" {
		t.Fatalf("the delay table is shown as %v", mv.Draft.Text)
	}
	if !strings.Contains(mv.Info.ReadOnly, "1×5") {
		t.Fatalf("the delay table is shown with the reason %q", mv.Info.ReadOnly)
	}
	// No way round it: every cell, with and without expert mode, through
	// the route the page uses.
	for _, expert := range []bool{false, true} {
		for c := 0; c < 5; c++ {
			code, text := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "pe_delay", "expert": expert, "cells": []map[string]any{{"r": 0, "c": c, "v": 3}}})
			if code == 200 || !strings.Contains(text, "cannot be edited") {
				t.Fatalf("expert %v, value %d of the delay table: %d %q", expert, c+1, code, text)
			}
		}
	}
	// Putting the table back finds nothing to put back: it never differs.
	var rv struct {
		Changes []tune.Change `json:"changes"`
	}
	a.must("POST", "/api/revert", map[string]any{"mapId": "pe_delay"}, &rv)
	if len(rv.Changes) != 0 {
		t.Fatalf("a revert of the delay table changed %d value(s)", len(rv.Changes))
	}
	if len(s.netChanges()) != 0 || !bytes.Equal(data, s.draft.Bytes()) {
		t.Fatal("a refused edit changed the draft")
	}
	// The analyses run, and the cruise steps are not held for the layout.
	if _, err := s.runModule("fuel", []*logdata.Log{{}}, nil); err != nil && strings.Contains(err.Error(), "looked at") {
		t.Fatalf("the fuelling analysis is refused: %v", err)
	}
	var cruise cruiseStatus
	a.must("GET", "/api/cruise/status", nil, &cruise)
	if cruise.AnalysisHold != "" {
		t.Fatalf("the cruise steps are held: %s", cruise.AnalysisHold)
	}
	// An edit elsewhere is taken, and the draft is written.
	addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, -1)
	var ans struct {
		Result writeResult `json:"result"`
	}
	a.must("POST", "/api/draft/write", map[string]any{"name": "beta-like-draft", "ack": true, "ackKey": a.ackKey()}, &ans)
	written, err := os.ReadFile(ans.Result.Draft.Path)
	if err != nil {
		t.Fatal(err)
	}
	// Every map but the edited one and its copies is in the written file
	// byte for byte: the delay table, the maps without a description, and
	// the rest. (An edit can go into the copies of a map as well.)
	f, err := tune.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	copies := map[string]bool{}
	for _, id := range defSet.Map(model.SparkBase).Mirror {
		copies[id] = true
	}
	same := 0
	for _, m := range f.Maps {
		was, is := mapBytes(t, data, m.ID), mapBytes(t, written, m.ID)
		switch {
		case m.ID == model.SparkBase:
			if bytes.Equal(was, is) {
				t.Fatal("the edit is not in the written file")
			}
		case copies[m.ID]:
		case !bytes.Equal(was, is):
			t.Fatalf("map %s changed on the way to the written file:\n%s\n--- became ---\n%s", m.ID, was, is)
		default:
			same++
		}
	}
	if same != len(f.Maps)-1-len(copies) || len(f.Maps) < 185 {
		t.Fatalf("%d of %d maps compared", same, len(f.Maps))
	}
	for _, id := range []string{"pe_delay", "zz_added_table", "zz_added_value"} {
		if copies[id] || !bytes.Equal(mapBytes(t, data, id), mapBytes(t, written, id)) {
			t.Fatalf("map %s is not in the written file as it was read", id)
		}
	}
	// The written file opens again as what it is.
	g, err := tune.Parse(written)
	if err != nil {
		t.Fatal(err)
	}
	if m := g.Map("pe_delay"); m == nil || m.Rows() != 1 || m.Cols() != 5 {
		t.Fatalf("the delay table of the written file: %+v", m)
	}
	if why := viewOnly(model.Bind(g)); why != "" {
		t.Fatalf("the written file is look-only: %s", why)
	}
}

// The case to expect on the owner's computer: his tune holds the five
// values and the reference is one of the vendor's published base maps, which
// hold four (and the other way round). The checks run, say in a note that
// the table is kept, name it as not comparable with the reference, and the
// draft is written.
func TestAFiveValueTuneAndAFourValueReferenceWorkTogether(t *testing.T) {
	for name, five := range map[string]bool{"the tune holds five": true, "the reference holds five": false} {
		t.Run(name, func(t *testing.T) {
			cur, ref := betaLike(t), plainTune()
			if !five {
				cur, ref = ref, cur
			}
			a := newApp(t)
			a.mustUploadAs("/api/tune?slot=current", "current.tune", cur)
			a.mustUploadAs("/api/tune?slot=reference", "reference.tune", ref)
			var mv struct {
				Reference *struct{} `json:"reference"`
			}
			a.must("GET", "/api/map?id=pe_delay", nil, &mv)
			if mv.Reference != nil {
				t.Error("the delay table is laid over a reference of another size")
			}
			var lf testFindings
			a.must("GET", "/api/lint", nil, &lf)
			sev, detail, kept := lf.find("Table kept as it is")
			if five && (!kept || sev != "info" || !strings.Contains(detail, "1×5") || !strings.Contains(detail, "cannot be edited")) {
				t.Errorf("the note on the kept table: %q %q %v", sev, detail, kept)
			}
			if !five && kept {
				t.Errorf("a table is called kept in a tune that holds it in its first size: %s", detail)
			}
			if sev, detail, ok := lf.find("Reference cannot be compared in every map"); !ok || sev != "warn" || !strings.Contains(detail, "pe_delay") {
				t.Errorf("the delay table is not named as not comparable: %q %q %v", sev, detail, ok)
			}
			for _, f := range lf.Findings {
				if f.Title == "File check" {
					t.Errorf("the known second size is reported as a fault of the file: %s", f.Detail)
				}
			}
			addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, -1)
			var ans struct {
				Result writeResult `json:"result"`
			}
			a.must("POST", "/api/draft/write", map[string]any{"name": "with-reference", "ack": true, "ackKey": a.ackKey()}, &ans)
			written, err := os.ReadFile(ans.Result.Draft.Path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(mapBytes(t, cur, "pe_delay"), mapBytes(t, written, "pe_delay")) {
				t.Error("the delay table of the written draft is not the one of the tune")
			}
		})
	}
}

// What the page is told about the table: the note travels with the tune's
// issues, as information and not as a warning.
func TestTheNoteOnTheSecondSizeReachesThePage(t *testing.T) {
	a := newApp(t)
	a.mustUploadAs("/api/tune?slot=current", "beta-like.tune", betaLike(t))
	var st struct {
		Current struct {
			ViewOnly string       `json:"viewOnly"`
			Issues   []defs.Issue `json:"issues"`
		} `json:"current"`
	}
	a.must("GET", "/api/state", nil, &st)
	if st.Current.ViewOnly != "" {
		t.Fatalf("look-only: %s", st.Current.ViewOnly)
	}
	found := false
	for _, is := range st.Current.Issues {
		if is.MapID == "pe_delay" {
			found = true
			if is.Severity != defs.Info || !strings.Contains(is.Message, "beta") {
				b, _ := json.Marshal(is)
				t.Fatalf("the note on the delay table: %s", b)
			}
		}
	}
	if !found {
		t.Fatalf("no note on the delay table among %d issue(s)", len(st.Current.Issues))
	}
}
