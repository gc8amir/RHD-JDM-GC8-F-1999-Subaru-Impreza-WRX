package server

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/autotune"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/tune"
)

// The descriptions of the maps (what each one means, its axes, its limits)
// were made and checked for one calibration, one ROM and the two spellings
// of this car's id. A file of the same calibration that names another ROM
// or another car used to be opened with a warning, and could then be edited,
// analysed and written after the warning was confirmed. Nothing says that
// the descriptions hold for such a file. It is still opened, so that it can
// be looked at and compared; the program takes no edit, runs no analysis and
// writes no draft from it, and says why.

// naming returns the tune with one of its identification fields replaced.
func naming(t *testing.T, data []byte, key, value string) []byte {
	t.Helper()
	head := []byte(`"` + key + `": "`)
	at := bytes.Index(data, head)
	if at < 0 {
		t.Fatalf("the tune has no field %s", key)
	}
	at += len(head)
	end := bytes.IndexByte(data[at:], '"')
	if end < 0 {
		t.Fatalf("the field %s does not end", key)
	}
	out := append([]byte{}, data[:at]...)
	out = append(out, value...)
	out = append(out, data[at+end:]...)
	f, err := tune.Parse(out)
	if err != nil || f.Field(key) != value {
		t.Fatalf("the field %s was not replaced: %v", key, err)
	}
	return out
}

type lookState struct {
	Current *struct {
		Name     string `json:"name"`
		RomID    string `json:"romId"`
		CarID    string `json:"carId"`
		ViewOnly string `json:"viewOnly"`
	} `json:"current"`
	Reference *struct {
		ViewOnly string `json:"viewOnly"`
	} `json:"reference"`
	Draft *struct {
		Rev     int `json:"rev"`
		Changes int `json:"changes"`
	} `json:"draft"`
	Written []writtenDraft `json:"written"`
}

func TestATuneForAnotherROMOrCarCanOnlyBeLookedAt(t *testing.T) {
	plain := plainTune()
	for _, c := range []struct {
		name  string
		file  []byte
		names []string
	}{
		{"another ROM", naming(t, plain, ".rom_id", "1604680305"), []string{`ROM "1604680305"`}},
		{"another car", naming(t, plain, ".car_id", "subaru_gd_sti"), []string{`car "subaru_gd_sti"`}},
		{"another ROM and car", naming(t, naming(t, plain, ".rom_id", "foreign"), ".car_id", "other"), []string{`ROM "foreign" and car "other"`}},
		{"no ROM named", naming(t, plain, ".rom_id", ""), []string{`ROM ""`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := resultApp{app: newApp(t)}
			// It opens: looking is allowed.
			a.must("POST", "/api/tune?slot=current", c.file, nil)
			var st lookState
			a.must("GET", "/api/state", nil, &st)
			why := st.Current.ViewOnly
			for _, want := range append(c.names, "calibration AE481", `ROM "1604680405"`, `"subaru_gc8g_wrx"`, `"subaru_gc8f_wrx"`,
				"can be looked at and compared", "cannot be edited", "no analysis is run", "no draft is written") {
				if !strings.Contains(why, want) {
					t.Errorf("the tune does not say %q: %q", want, why)
				}
			}
			if why == "" {
				t.Fatal("the tune is not marked as one that can only be looked at")
			}

			// Every map can be read, and every map says that it takes no edit.
			var list struct {
				Maps []struct {
					ID       string `json:"id"`
					ReadOnly string `json:"readOnly"`
				} `json:"maps"`
			}
			a.must("GET", "/api/maps", nil, &list)
			if len(list.Maps) < 100 {
				t.Fatalf("%d maps listed", len(list.Maps))
			}
			for _, m := range list.Maps {
				if m.ReadOnly == "" {
					t.Errorf("map %s does not say that it cannot be edited", m.ID)
				}
			}
			var mv struct {
				Info struct {
					ReadOnly string `json:"readOnly"`
				} `json:"info"`
				Draft struct {
					Value [][]*float64 `json:"value"`
				} `json:"draft"`
			}
			a.must("GET", "/api/map?id="+model.SparkBase, nil, &mv)
			if !strings.Contains(mv.Info.ReadOnly, "can only be looked at") || len(mv.Draft.Value) == 0 {
				t.Errorf("the base ignition map: read-only %q, %d rows", mv.Info.ReadOnly, len(mv.Draft.Value))
			}
			a.must("GET", "/api/lint", nil, nil)

			// No edit of any kind.
			was := *mv.Draft.Value[9][9]
			refusedFor := func(what string, code int, msg string) {
				t.Helper()
				if code != 422 || msg != why {
					t.Errorf("%s answered %d %q, want 422 and the reason the tune gives", what, code, msg)
				}
			}
			code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": model.SparkBase, "cells": []map[string]any{{"r": 9, "c": 9, "v": was - 1}}})
			refusedFor("an edit", code, msg)
			code, msg = a.errorOf("POST", "/api/edit", map[string]any{"mapId": model.SparkBase, "cells": []map[string]any{{"r": 9, "c": 9, "v": 0}}, "nudge": -1})
			refusedFor("a step down", code, msg)
			code, msg = a.errorOf("POST", "/api/edit", map[string]any{"mapId": model.SparkBase, "expert": true, "cells": []map[string]any{{"r": 9, "c": 9, "v": was - 1}}})
			refusedFor("an edit in expert mode", code, msg)
			code, msg = a.errorOf("POST", "/api/revert", map[string]any{"mapId": model.SparkBase, "cells": [][2]int{{9, 9}}})
			refusedFor("putting a cell back", code, msg)

			// A drive can be opened and looked at. No analysis is run on it.
			whole, _ := csvOf(t, sim.NewEngine(a.sv.s.current.Cal, offAirflow(), 3).Drive("drive", sim.MixedDrive(1)), 1)
			a.must("POST", "/api/logs", []byte(whole), nil)
			id, _, ok := a.log("upload.bin")
			if !ok {
				t.Fatal("the drive is not open")
			}
			for _, module := range []string{"maf", "knock", "boost", "fuel"} {
				code, msg := a.errorOf("POST", "/api/autotune/run", map[string]any{"module": module, "logs": []int{id}})
				refusedFor("the "+module+" analysis", code, msg)
				var ans resultAnswer
				a.must("GET", "/api/autotune/proposal?module="+module, nil, &ans)
				if ans.View != nil {
					t.Errorf("there is a %s result", module)
				}
			}
			// A result cannot come to be; if one were there, nothing of it
			// would be accepted.
			a.sv.mu.Lock()
			_, err := a.sv.s.applyProposal("maf", nil, false)
			a.sv.s.proposals["maf"] = &autotune.Proposal{}
			_, err2 := a.sv.s.applyProposal("maf", nil, false)
			delete(a.sv.s.proposals, "maf")
			a.sv.mu.Unlock()
			if err == nil || err2 == nil || err2.Error() != why {
				t.Errorf("accepting suggestions: %v, and with a result: %v", err, err2)
			}

			// No draft is written, with or without a confirmation.
			for _, body := range []map[string]any{
				{"name": "unqualified"},
				{"name": "unqualified", "ack": true, "ackKey": a.ackKey()},
			} {
				code, msg := a.errorOf("POST", "/api/draft/write", body)
				refusedFor("writing a draft", code, msg)
			}
			if files, _ := os.ReadDir(filepath.Join(a.dir, "data", "drafts")); len(files) != 0 {
				t.Errorf("%d file(s) in the drafts folder", len(files))
			}
			a.must("GET", "/api/state", nil, &st)
			if st.Draft.Changes != 0 || len(st.Written) != 0 {
				t.Errorf("the draft holds %d change(s), %d draft(s) written", st.Draft.Changes, len(st.Written))
			}

			// It can be compared with a file of the same identity.
			other, err := tune.Parse(c.file)
			if err != nil {
				t.Fatal(err)
			}
			m := other.Map(model.SparkBase)
			if _, err := m.Set(3, 3, m.Value(3, 3)-1); err != nil {
				t.Fatal(err)
			}
			a.must("POST", "/api/tune?slot=reference", other.Bytes(), nil)
			var cmp testMap
			a.must("GET", "/api/map?id="+model.SparkBase, nil, &cmp)
			if cmp.Reference == nil || cmp.Reference.Text[3][3] == cmp.Draft.Text[3][3] {
				t.Errorf("the reference is not laid beside the tune")
			}
		})
	}
}

// A tune that names the ROM and either spelling of the car id the program
// was made for is worked on as before, and so is the demonstration.
func TestATuneOfTheKnownROMAndCarIsWorkedOn(t *testing.T) {
	plain := plainTune()
	for _, c := range []struct {
		name string
		file []byte
	}{
		{"as the base maps name the car", naming(t, plain, ".car_id", "subaru_gc8g_wrx")},
		{"named for the F revision", naming(t, plain, ".car_id", "subaru_gc8f_wrx")},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newApp(t)
			a.must("POST", "/api/tune?slot=current", c.file, nil)
			var st lookState
			a.must("GET", "/api/state", nil, &st)
			if st.Current.ViewOnly != "" {
				t.Fatalf("the tune can only be looked at: %q", st.Current.ViewOnly)
			}
			var raw map[string]json.RawMessage
			a.must("GET", "/api/state", nil, &raw)
			var cur map[string]json.RawMessage
			if err := json.Unmarshal(raw["current"], &cur); err != nil {
				t.Fatal(err)
			}
			if _, has := cur["viewOnly"]; has {
				t.Errorf("a tune that can be worked on carries the field viewOnly")
			}
			d := writeNamed(t, a, "worked-on", -1)
			if d.Cells == 0 {
				t.Errorf("nothing was written: %+v", d)
			}
		})
	}
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	var st lookState
	a.must("GET", "/api/state", nil, &st)
	if st.Current == nil || st.Current.ViewOnly != "" {
		t.Errorf("the demonstration can only be looked at: %+v", st.Current)
	}
	addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, -1)
}

// What the program was made for is what its definitions name, and nothing
// else: the test would notice a second ROM or a third car slipping in.
func TestWhatTheProgramWasMadeFor(t *testing.T) {
	if defSet.Calibration != "AE481" || defSet.Rom != "1604680405" || strings.Join(defSet.Cars, ",") != "subaru_gc8g_wrx,subaru_gc8f_wrx" {
		t.Errorf("the definitions name calibration %q, ROM %q, cars %v", defSet.Calibration, defSet.Rom, defSet.Cars)
	}
	f, err := tune.Parse(plainTune())
	if err != nil {
		t.Fatal(err)
	}
	if got := defSet.Unexpected(f); got != "" {
		t.Errorf("the test tune is unexpected: %s", got)
	}
}
