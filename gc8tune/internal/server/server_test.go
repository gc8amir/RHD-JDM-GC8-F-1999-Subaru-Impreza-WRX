package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
	"gc8tune/internal/ssm"
	"gc8tune/internal/tune"
)

type app struct {
	t   *testing.T
	sv  *Server
	ts  *httptest.Server
	dir string
}

func newApp(t *testing.T) *app {
	t.Helper()
	return newAppWith(t, nil)
}

func newAppWith(t *testing.T, mod func(*Config)) *app {
	t.Helper()
	dir := t.TempDir()
	watch := filepath.Join(dir, "vendor-logs")
	os.MkdirAll(watch, 0o755)
	cfg := Config{DataDir: filepath.Join(dir, "data"), WatchDir: watch, Token: "test-token", WatchInterval: 30 * time.Millisecond}
	if mod != nil {
		mod(&cfg)
	}
	sv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(sv.Handler())
	t.Cleanup(func() { sv.Close(); ts.Close() })
	return &app{t, sv, ts, dir}
}

// testCarPort is a port name that stands for the owner's adapter in tests.
// Opening it gives a simulated ECU, but the program is not told so: to the
// program it is a serial port like any other, with a car behind it.
const testCarPort = "COM7"

// newAppWithCar is newApp with a car on testCarPort.
func newAppWithCar(t *testing.T) *app {
	t.Helper()
	return newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			if name != testCarPort {
				return nil, fmt.Errorf("no such port: %s", name)
			}
			f, err := tune.Parse(plainTune())
			if err != nil {
				return nil, err
			}
			return ssm.NewSimCar(model.Bind(f), 1), nil
		}
	})
}

// call sends a request and decodes the JSON answer. It returns the status.
// guarded are the requests that change or write the draft. The program
// takes them only from a screen that shows the draft as it is: each has to
// carry the revision of the draft it was made from, and a request to accept
// suggestions the number of the result as well. The tests stand for such a
// screen: where a body does not name them, the current ones are put in. A
// test about a screen that is out of date names them itself.
var guarded = map[string]bool{
	"/api/edit": true, "/api/undo": true, "/api/redo": true, "/api/revert": true,
	"/api/autotune/apply": true, "/api/draft/write": true,
}

// rev is the revision of the draft as the program holds it.
func (a *app) rev() int {
	a.t.Helper()
	var st struct {
		Draft *struct {
			Rev int `json:"rev"`
		} `json:"draft"`
	}
	a.must("GET", "/api/state", nil, &st)
	if st.Draft == nil {
		return 0
	}
	return st.Draft.Rev
}

// upToDate adds what a screen that shows the latest state would send.
func (a *app) upToDate(path string, body any) any {
	a.t.Helper()
	b, ok := body.(map[string]any)
	if body != nil && !ok {
		return body
	}
	out := map[string]any{}
	for k, v := range b {
		out[k] = v
	}
	if _, named := out["rev"]; !named {
		out["rev"] = a.rev()
	}
	if _, named := out["run"]; !named && path == "/api/autotune/apply" {
		module, _ := out["module"].(string)
		var pv struct {
			View *struct {
				Run int `json:"run"`
			} `json:"view"`
		}
		a.must("GET", "/api/autotune/proposal?module="+module, nil, &pv)
		if pv.View != nil {
			out["run"] = pv.View.Run
		}
	}
	return out
}

func (a *app) call(method, path string, body any, out any) int {
	a.t.Helper()
	if method == "POST" && guarded[path] {
		body = a.upToDate(path, body)
	}
	var rd io.Reader
	hdr := map[string]string{"X-GC8-Token": "test-token"}
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
		hdr["X-Filename"] = "upload.bin"
	default:
		j, err := json.Marshal(b)
		if err != nil {
			a.t.Fatal(err)
		}
		rd = bytes.NewReader(j)
	}
	req, err := http.NewRequest(method, a.ts.URL+path, rd)
	if err != nil {
		a.t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.t.Fatalf("%s %s: %v\n%s", method, path, err, raw)
		}
	}
	return resp.StatusCode
}

// Most integration tests use a current Start page that agrees to replace the
// session. Tests of stale or cancelled replacements call the raw path.
func (a *app) replacementPath(method, path string) string {
	if method == "POST" {
		switch path {
		case "/api/demo":
			return fmt.Sprintf("%s?rev=%d&discard=true", path, a.rev())
		case "/api/tune?slot=current":
			return fmt.Sprintf("%s&rev=%d&discard=true", path, a.rev())
		}
	}
	return path
}

func (a *app) must(method, path string, body any, out any) {
	a.t.Helper()
	var raw json.RawMessage
	if code := a.call(method, a.replacementPath(method, path), body, &raw); code != 200 {
		a.t.Fatalf("%s %s: status %d: %s", method, path, code, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// ackKey is the key the checks give out with the serious warnings of the
// draft; a confirmation has to carry it.
func (a *app) ackKey() string {
	a.t.Helper()
	var l struct {
		AckKey string `json:"ackKey"`
	}
	a.must("GET", "/api/lint", nil, &l)
	return l.AckKey
}

func (a *app) errorOf(method, path string, body any) (int, string) {
	a.t.Helper()
	var e struct {
		Error string `json:"error"`
	}
	code := a.call(method, a.replacementPath(method, path), body, &e)
	return code, e.Error
}

// plainTune is a synthetic tune without the demonstration marker, standing in
// for a real file in tests of the writer.
func plainTune() []byte {
	return bytes.Replace(sim.Tune(sim.TuneOptions{}), []byte(sim.Marker), []byte("test tune"), 1)
}

func TestGuard(t *testing.T) {
	a := newApp(t)
	do := func(mod func(r *http.Request)) int {
		req, _ := http.NewRequest("GET", a.ts.URL+"/api/state", nil)
		req.Header.Set("X-GC8-Token", "test-token")
		mod(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := do(func(r *http.Request) {}); c != 200 {
		t.Errorf("good request: %d", c)
	}
	if c := do(func(r *http.Request) { r.Header.Del("X-GC8-Token") }); c != 401 {
		t.Errorf("no token: %d", c)
	}
	if c := do(func(r *http.Request) { r.Header.Set("X-GC8-Token", "wrong") }); c != 401 {
		t.Errorf("wrong token: %d", c)
	}
	if c := do(func(r *http.Request) { r.Host = "evil.example:1234" }); c != 403 {
		t.Errorf("foreign host: %d", c)
	}
	if c := do(func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }); c != 403 {
		t.Errorf("foreign origin: %d", c)
	}
	if c := do(func(r *http.Request) { r.Header.Set("Origin", a.ts.URL) }); c != 200 {
		t.Errorf("own origin: %d", c)
	}
	// The token in the query string is accepted for GET only (the event
	// stream cannot send headers).
	req, _ := http.NewRequest("POST", a.ts.URL+"/api/undo?t=test-token", nil)
	resp, _ := http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("POST with the token in the address: %d", resp.StatusCode)
	}
	// The page itself needs no token, but still needs the right Host.
	resp, _ = http.Get(a.ts.URL + "/")
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("page: %d", resp.StatusCode)
	}
	if resp.Header.Get("Content-Security-Policy") == "" {
		t.Errorf("no content security policy")
	}
}

func TestPlainJSON(t *testing.T) {
	type inner struct {
		A float64   `json:"a"`
		B []float64 `json:"b"`
		C *float64  `json:"c,omitempty"`
		d int
	}
	v := map[string]any{"x": math.NaN(), "in": inner{A: math.Inf(1), B: []float64{1, math.NaN()}}, "m": Matrix{{1, math.NaN()}}, "t": time.Unix(0, 0).UTC()}
	b, err := json.Marshal(plain(reflectValue(v)))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"in":{"a":null,"b":[1,null]},"m":[[1,null]],"t":"1970-01-01T00:00:00Z","x":null}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}

	// Embedded structs contribute their fields to the outer object, as
	// encoding/json does, and an outer field of the same name wins.
	type base struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	type outer struct {
		base
		Name string  `json:"name"`
		V    float64 `json:"v"`
	}
	o := outer{base: base{ID: 7, Name: "inner"}, Name: "outer", V: math.NaN()}
	b, err = json.Marshal(plain(reflectValue(o)))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":7,"name":"outer","v":null}`; string(b) != want {
		t.Errorf("embedded: got %s, want %s", b, want)
	}
	std, err := json.Marshal(outer{base: base{ID: 7, Name: "inner"}, Name: "outer", V: 1})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"id":7,"name":"outer","v":1}`; string(std) != want {
		t.Errorf("encoding/json disagrees with the assumption of this test: %s", std)
	}
}

type testState struct {
	Current *struct {
		Name string `json:"name"`
		Demo bool   `json:"demo"`
	} `json:"current"`
	Reference *struct {
		Name string `json:"name"`
	} `json:"reference"`
	Draft *struct {
		Changes int  `json:"changes"`
		Maps    int  `json:"maps"`
		CanUndo bool `json:"canUndo"`
		CanRedo bool `json:"canRedo"`
	} `json:"draft"`
	Logs []struct {
		ID      int    `json:"id"`
		Name    string `json:"name"`
		Samples int    `json:"samples"`
	} `json:"logs"`
}

type testMap struct {
	Info struct {
		Changed int `json:"changed"`
	} `json:"info"`
	Draft struct {
		Text  [][]string   `json:"text"`
		Value [][]*float64 `json:"value"`
	} `json:"draft"`
	Current struct {
		Text [][]string `json:"text"`
	} `json:"current"`
	Reference *struct {
		Text [][]string `json:"text"`
	} `json:"reference"`
	X *struct {
		Labels []string `json:"labels"`
	} `json:"x"`
	Peers []struct {
		ID      string `json:"id"`
		Differs int    `json:"differs"`
	} `json:"peers"`
}

type testEdit struct {
	Result struct {
		Changes []struct {
			Map string `json:"map"`
			New string `json:"new"`
		} `json:"changes"`
		Warnings  []string `json:"warnings"`
		Snapped   int      `json:"snapped"`
		Unchanged int      `json:"unchanged"`
		Mirrored  int      `json:"mirrored"`
	} `json:"result"`
	State testState `json:"state"`
}

// The demonstration's reference tune and its drives are made up. When the
// owner's tune is opened they must go: left open, the made-up reference would
// be what the owner's tune is compared with, and the made-up drives what it is
// analysed against. What the owner opened in the meantime stays.
func TestDemonstrationClosesWithARealTune(t *testing.T) {
	a := newApp(t)
	var st testState
	a.must("POST", "/api/demo", nil, &st)
	if st.Reference == nil || len(st.Logs) != 2 {
		t.Fatalf("demonstration: %+v", st)
	}
	st = testState{}
	a.must("POST", "/api/tune?slot=current", plainTune(), &st)
	if st.Current == nil || st.Current.Demo {
		t.Fatalf("current after opening a tune: %+v", st.Current)
	}
	if st.Reference != nil {
		t.Errorf("the demonstration's reference %q is still open beside a real tune", st.Reference.Name)
	}
	if len(st.Logs) != 0 {
		t.Errorf("%d of the demonstration's drives are still open beside a real tune", len(st.Logs))
	}
	var p testProposal
	if code := a.call("POST", "/api/autotune/run", map[string]any{"module": "maf"}, &p); code == 200 && p.View.Pending > 0 {
		t.Errorf("the airflow analysis still suggests %d cells without any log of the owner's", p.View.Pending)
	}

	// A reference and a log the owner opened during the demonstration stay.
	a.must("POST", "/api/demo", nil, nil)
	a.must("POST", "/api/tune?slot=reference", plainTune(), nil)
	l := sim.NewEngine(a.sv.s.current.Cal, sim.DefaultTruth(), 3).Drive("own drive", sim.MixedDrive(1))
	var buf bytes.Buffer
	if err := logdata.WriteCSV(&buf, l); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/logs", buf.Bytes(), nil)
	st = testState{}
	a.must("POST", "/api/tune?slot=current", plainTune(), &st)
	if st.Reference == nil {
		t.Error("the reference the owner opened was closed with the demonstration")
	}
	if len(st.Logs) != 1 {
		t.Errorf("%d logs open, want the one the owner opened", len(st.Logs))
	}
}

// No map takes a number that only a slip of the hand produces, and a copy of a
// map never receives a value its main map would refuse.
func TestRangeHoldsForEveryMap(t *testing.T) {
	a := newApp(t)
	f, err := tune.Parse(plainTune())
	if err != nil {
		t.Fatal(err)
	}
	// The three base spark maps and the two fuel maps hold the same values,
	// as they do in the published base maps.
	for _, pair := range [][2]string{{"base_spark_mt", "base_spark_at"}, {"base_spark_mt", "base_spark_aet"}, {"fuel_base", "fuel_base_traction"}} {
		src, dst := f.Map(pair[0]), f.Map(pair[1])
		for r := 0; r < src.Rows(); r++ {
			for c := 0; c < src.Cols(); c++ {
				if err := dst.SetText(r, c, src.Text(r, c)); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	a.must("POST", "/api/tune?slot=current", withMaps(t, f.Bytes(), mapBlock("zz_unknown", "", "0, 0, 0, 0"), mapBlock("zz_torque", "widgets", "12.5, 250.0")), nil)
	edit := func(id string, v float64, expert bool) (int, string) {
		t.Helper()
		return a.errorOf("POST", "/api/edit", map[string]any{"mapId": id, "expert": expert, "cells": []map[string]any{{"r": 0, "c": 1, "v": v}}})
	}
	text := func(id string, r, c int) string {
		t.Helper()
		var mv testMap
		a.must("GET", "/api/map?id="+id, nil, &mv)
		return mv.Draft.Text[r][c]
	}

	// A value the main maps refuse cannot get into them through a copy.
	for _, tc := range []struct {
		id    string
		v     float64
		peers []string
	}{
		{"base_spark_aet", 75, []string{"base_spark_mt", "base_spark_at"}},
		{"base_spark_mt", 75, []string{"base_spark_at", "base_spark_aet"}},
		{"fuel_base_traction", -98, []string{"fuel_base"}},
		{"fuel_base_traction", 250, []string{"fuel_base"}},
	} {
		before := text(tc.peers[0], 0, 1)
		if code, msg := edit(tc.id, tc.v, false); code != 422 || !strings.Contains(msg, "outside the range") {
			t.Errorf("%s := %v: %d %q, want a refusal for the range", tc.id, tc.v, code, msg)
		}
		for _, p := range append([]string{tc.id}, tc.peers...) {
			if got := text(p, 0, 1); got != before {
				t.Errorf("%s := %v left %s in %s (was %s)", tc.id, tc.v, got, p, before)
			}
		}
	}

	// Maps in a unit without a range of its own, and maps without a
	// description: a few digits too many are refused.
	for _, tc := range []struct {
		id     string
		v      float64
		expert bool
	}{
		{"knock_sensitivity", -5, false},
		{"knock_sensitivity", 1e20, false},
		{"wg_freq", 1e300, false},
		{"wg_freq", 2000, false},
		{"engine_disp", -1, false},
		{"engine_disp", 19980, false},
		{"pe_delay_index", 99999999, true}, // an axis: locked without expert mode
		{"gear_ratios_mt", -3, false},
		{"gear_ratios_mt", 300, false},
		{"dfco_delay_neutral", 1e9, false},
		{"zz_unknown", 1e9, true},
		{"zz_unknown", -1e9, true},
		{"zz_torque", 1e6, true},
	} {
		c := 1
		if tc.id == "engine_disp" || tc.id == "wg_freq" {
			c = 0
		}
		code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": tc.id, "expert": tc.expert, "cells": []map[string]any{{"r": 0, "c": c, "v": tc.v}}})
		if code != 422 || !strings.Contains(msg, "outside the range") {
			t.Errorf("%s := %v: %d %q, want a refusal for the range", tc.id, tc.v, code, msg)
		}
	}
	// Ordinary values still go in.
	for _, tc := range []struct {
		id     string
		c      int
		v      float64
		expert bool
	}{{"knock_sensitivity", 1, 30, false}, {"zz_unknown", 1, 40000, true}, {"zz_unknown", 2, -12, true}, {"zz_torque", 1, 900, true}} {
		if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": tc.id, "expert": tc.expert, "cells": []map[string]any{{"r": 0, "c": tc.c, "v": tc.v}}}); code != 200 {
			t.Errorf("%s := %v: %d %q, want it accepted", tc.id, tc.v, code, msg)
		}
	}
	// Every map of the tune has a range that ends on both sides.
	var list struct {
		Maps []struct {
			ID string `json:"id"`
		} `json:"maps"`
	}
	a.must("GET", "/api/maps", nil, &list)
	for _, m := range list.Maps {
		var mv struct {
			Lo, Hi *float64
		}
		a.must("GET", "/api/map?id="+m.ID, nil, &mv)
		if mv.Lo == nil || mv.Hi == nil || math.IsInf(*mv.Lo, 0) || math.IsInf(*mv.Hi, 0) || !(*mv.Lo < *mv.Hi) {
			t.Errorf("%s has no closed range", m.ID)
		}
	}

	// A cell sent without a value is refused, not read as 0.
	before := text("maf_scale", 0, 30)
	var raw map[string]any
	if err := json.Unmarshal([]byte(`{"mapId":"maf_scale","cells":[{"r":0,"c":30,"v":null},{"r":0,"c":31}]}`), &raw); err != nil {
		t.Fatal(err)
	}
	if code, msg := a.errorOf("POST", "/api/edit", raw); code != 422 || !strings.Contains(msg, "without a value") {
		t.Errorf("a cell without a value: %d %q", code, msg)
	}
	if got := text("maf_scale", 0, 30); got != before {
		t.Errorf("a cell sent without a value went from %s to %s", before, got)
	}
}

// With no reference open the checks compare the draft with the current tune,
// so a draft that adds a lot of timing is still stopped until the owner has
// confirmed the warning.
func TestSeriousChangeIsStoppedWithoutAReference(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	var mv struct {
		X, Y  struct{ Values []float64 }
		Draft struct{ Value [][]float64 }
	}
	a.must("GET", "/api/map?id=base_spark_mt", nil, &mv)
	r, c := len(mv.Y.Values)-6, len(mv.X.Values)-3
	if mv.X.Values[c] < 1.0 {
		t.Fatalf("test cell is at %.2f g/rev, expected a high-load cell", mv.X.Values[c])
	}
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": r, "c": c, "v": mv.Draft.Value[r][c] + 6}}}, nil)
	var lint testFindings
	a.must("GET", "/api/lint", nil, &lint)
	if sev, detail, ok := lint.find("More ignition advance than the current tune"); !ok || sev != "danger" {
		t.Fatalf("six degrees more at high load without a reference: found %v, %s: %s", ok, sev, detail)
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "noref"}); code != 422 || !strings.Contains(msg, "serious warning") {
		t.Errorf("writing without confirming: %d %q", code, msg)
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "noref", "ack": true, "ackKey": a.ackKey()}); code != 200 {
		t.Errorf("writing after confirming: %d %q", code, msg)
	}
}

// The tools on the page send every cell of the selection, also the ones they
// leave as they are: the two ends of an interpolation, a pasted block that
// repeats what is there. Such a cell must stay exactly as it is. It is not
// moved to another of the ECU's value steps, it is not counted as moved, and
// it does not get the edit refused for a range it was outside of before.
func TestEditLeavesAnUnchangedCellAlone(t *testing.T) {
	a := newApp(t)
	f, err := tune.Parse(plainTune())
	if err != nil {
		t.Fatal(err)
	}
	set := func(id string, r, c int, tok string) {
		t.Helper()
		if err := f.Map(id).SetText(r, c, tok); err != nil {
			t.Fatal(err)
		}
	}
	// Wastegate duty is stored in steps of 100/256 %: 30.3 lies between two
	// of them (30.1 and 30.5 as the file prints them), 39.8 is one.
	set("wg_base", 2, 2, "30.3")
	set("wg_base", 2, 3, "20.0")
	set("wg_base", 2, 4, "39.8")
	// A spark value outside the range this program accepts in an edit.
	set("base_spark_mt", 4, 4, "95.0")
	set("base_spark_mt", 4, 5, "10.0")
	a.must("POST", "/api/tune?slot=current", f.Bytes(), nil)
	text := func(id string, r, c int) string {
		t.Helper()
		var mv testMap
		a.must("GET", "/api/map?id="+id, nil, &mv)
		return mv.Draft.Text[r][c]
	}
	cells := func(list ...[3]float64) []map[string]any {
		var out []map[string]any
		for _, c := range list {
			out = append(out, map[string]any{"r": int(c[0]), "c": int(c[1]), "v": c[2]})
		}
		return out
	}

	// What "interpolate" sends for three cells in a row: both ends as they
	// are, and a new value between them.
	var ed testEdit
	a.must("POST", "/api/edit", map[string]any{"mapId": "wg_base", "mirror": false, "cells": cells([3]float64{2, 2, 30.3}, [3]float64{2, 3, 33.0}, [3]float64{2, 4, 39.8})}, &ed)
	if len(ed.Result.Changes) != 1 || ed.Result.Unchanged != 2 || ed.Result.Snapped != 1 {
		t.Errorf("ends of an interpolation: %d changes, %d unchanged, %d moved to a step; want 1, 2, 1", len(ed.Result.Changes), ed.Result.Unchanged, ed.Result.Snapped)
	}
	if got := text("wg_base", 2, 2); got != "30.3" {
		t.Errorf("the first end held 30.3 and was sent unchanged; it now holds %s", got)
	}
	if got := text("wg_base", 2, 4); got != "39.8" {
		t.Errorf("the last end held 39.8 and was sent unchanged; it now holds %s", got)
	}
	if got := text("wg_base", 2, 3); got != "32.8" {
		t.Errorf("33.0 %% duty is stored as %s, want 32.8 (84 steps of 100/256)", got)
	}
	// The same values again change nothing at all.
	a.must("POST", "/api/edit", map[string]any{"mapId": "wg_base", "mirror": false, "cells": cells([3]float64{2, 2, 30.3}, [3]float64{2, 3, 32.8}, [3]float64{2, 4, 39.8})}, &ed)
	if len(ed.Result.Changes) != 0 || ed.Result.Unchanged != 3 || ed.Result.Snapped != 0 {
		t.Errorf("the same values again: %d changes, %d unchanged, %d moved to a step; want 0, 3, 0", len(ed.Result.Changes), ed.Result.Unchanged, ed.Result.Snapped)
	}
	// A typed value that the file prints exactly as typed was not moved.
	a.must("POST", "/api/edit", map[string]any{"mapId": "wg_base", "mirror": false, "cells": cells([3]float64{2, 3, 35.2})}, &ed)
	if len(ed.Result.Changes) != 1 || ed.Result.Snapped != 0 || text("wg_base", 2, 3) != "35.2" {
		t.Errorf("35.2 %% duty: %d changes, %d moved to a step, stored as %s; want 1, 0, 35.2", len(ed.Result.Changes), ed.Result.Snapped, text("wg_base", 2, 3))
	}
	// A value between two steps that is really asked for still moves.
	a.must("POST", "/api/edit", map[string]any{"mapId": "wg_base", "mirror": false, "cells": cells([3]float64{2, 4, 30.3})}, &ed)
	if got := text("wg_base", 2, 4); len(ed.Result.Changes) != 1 || ed.Result.Snapped != 1 || (got != "30.1" && got != "30.5") {
		t.Errorf("30.3 %% duty typed into another cell: %d changes, %d moved to a step, stored as %s", len(ed.Result.Changes), ed.Result.Snapped, got)
	}

	// A cell outside the accepted range that is sent as it is does not stop
	// the edit of its neighbour, and stays as it is.
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "mirror": false, "cells": cells([3]float64{4, 4, 95.0}, [3]float64{4, 5, 12.0})}, &ed)
	if len(ed.Result.Changes) != 1 || ed.Result.Unchanged != 1 || text("base_spark_mt", 4, 4) != "95.0" || text("base_spark_mt", 4, 5) != "12.0" {
		t.Errorf("beside a cell outside the range: %d changes, %d unchanged, cells now %s and %s", len(ed.Result.Changes), ed.Result.Unchanged, text("base_spark_mt", 4, 4), text("base_spark_mt", 4, 5))
	}
	// Another value outside the range is still refused, whole.
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "mirror": false, "cells": cells([3]float64{4, 4, 95.5}, [3]float64{4, 5, 14.0})}); code != 422 || !strings.Contains(msg, "outside the range") {
		t.Errorf("a new value outside the range: %d %q", code, msg)
	}
	if got := text("base_spark_mt", 4, 5); got != "12.0" {
		t.Errorf("a refused edit changed the neighbour to %s", got)
	}
}

// One step up or down moves a cell to the next value the ECU can store, goes
// through the same rules as a typed value, and is one undoable edit.
func TestStepEdit(t *testing.T) {
	a := newApp(t)
	var st testState
	a.must("POST", "/api/demo", nil, &st)
	num := func(mapID string, r, c int) float64 {
		t.Helper()
		var mv testMap
		a.must("GET", "/api/map?id="+mapID, nil, &mv)
		v, err := strconv.ParseFloat(mv.Draft.Text[r][c], 64)
		if err != nil {
			t.Fatalf("%s[%d][%d] = %q", mapID, r, c, mv.Draft.Text[r][c])
		}
		return v
	}
	step := func(mapID string, n int, cells ...[2]int) testEdit {
		t.Helper()
		var list []map[string]any
		for _, c := range cells {
			// The values sent along are ignored for a step.
			list = append(list, map[string]any{"r": c[0], "c": c[1], "v": 999.0})
		}
		var ed testEdit
		a.must("POST", "/api/edit", map[string]any{"mapId": mapID, "cells": list, "nudge": n, "mirror": false}, &ed)
		return ed
	}

	// Wastegate duty is stored in steps of 100/256 %. The first step also
	// moves a value that sat between two steps onto the grid.
	before := num("wg_base", 1, 1)
	ed := step("wg_base", 1, [2]int{1, 1})
	if len(ed.Result.Changes) != 1 {
		t.Fatalf("one step up: %+v", ed.Result)
	}
	on := num("wg_base", 1, 1)
	if d := on - before; d <= 0 || d > 0.6 {
		t.Errorf("wg_base stepped from %v to %v, want the next step up (0.39 apart)", before, on)
	}
	step("wg_base", 1, [2]int{1, 1})
	if up := num("wg_base", 1, 1); up-on < 0.3 || up-on > 0.5 {
		t.Errorf("wg_base stepped from %v to %v, want one step of about 0.39", on, up)
	}
	step("wg_base", -1, [2]int{1, 1})
	if back := num("wg_base", 1, 1); back != on {
		t.Errorf("a step up and a step down gave %v, started at %v", back, on)
	}
	steps := 3

	// The power-mode target is stored as 256/(256+n): a step up is one count
	// less, and the result is the exact stored value, not a rounded one.
	var pm testMap
	a.must("GET", "/api/map?id=pe_initial", nil, &pm)
	pr, pc := -1, -1
	for r := range pm.Draft.Text {
		for c := range pm.Draft.Text[r] {
			if v, _ := strconv.ParseFloat(pm.Draft.Text[r][c], 64); v > 0.7 && v < 0.95 && pr < 0 {
				pr, pc = r, c
			}
		}
	}
	if pr < 0 {
		t.Fatal("the demonstration tune has no enriched power-mode cell")
	}
	lam := num("pe_initial", pr, pc)
	k := math.Round(256/lam - 256)
	step("pe_initial", 1, [2]int{pr, pc})
	steps++
	if got, want := num("pe_initial", pr, pc), 256/(256+k-1); math.Abs(got-want) > 0.0006 {
		t.Errorf("pe_initial stepped up from %v to %v, want %v", lam, got, want)
	}

	// A map without a known grid moves by the last decimal the file shows.
	var mv testMap
	a.must("GET", "/api/map?id=maf_scale", nil, &mv)
	tok := mv.Draft.Text[0][20]
	dec := 0
	if i := strings.IndexByte(tok, '.'); i >= 0 {
		dec = len(tok) - i - 1
	}
	mb := num("maf_scale", 0, 20)
	step("maf_scale", 3, [2]int{0, 20})
	steps++
	if got, want := num("maf_scale", 0, 20), mb+3*math.Pow(10, -float64(dec)); math.Abs(got-want) > 1e-9 {
		t.Errorf("maf_scale stepped three times from %v (%q) to %v, want %v", mb, tok, got, want)
	}

	// The rules of a typed edit still apply: range, axis lock, cell bounds.
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "wg_base", "nudge": 1, "cells": []map[string]any{{"r": 99, "c": 0}}}); code != 422 || !strings.Contains(msg, "outside the map") {
		t.Errorf("step outside the map: %d %s", code, msg)
	}
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "wg_base", "nudge": 1000, "cells": []map[string]any{{"r": 0, "c": 0}}}); code != 422 || !strings.Contains(msg, "at most 100") {
		t.Errorf("too many steps: %d %s", code, msg)
	}
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "wg_tps_index", "nudge": 1, "cells": []map[string]any{{"r": 0, "c": 1}}}); code != 422 || !strings.Contains(msg, "expert") {
		t.Errorf("stepping an axis without expert mode: %d %s", code, msg)
	}

	// Each step is one edit that undo takes back.
	var un struct {
		State testState `json:"state"`
	}
	for i := 0; i < steps; i++ {
		a.must("POST", "/api/undo", nil, &un)
	}
	if un.State.Draft.Changes != 0 {
		t.Errorf("after undoing every step the draft still has %d changes", un.State.Draft.Changes)
	}
}

func TestEditingRules(t *testing.T) {
	a := newApp(t)
	var st testState
	a.must("POST", "/api/demo", nil, &st)
	if st.Current == nil || !st.Current.Demo || st.Reference == nil || len(st.Logs) != 2 {
		t.Fatalf("demo state: %+v", st)
	}

	// A spark edit is repeated in the variant map that held the same value.
	// (In the made-up tune the traction-control map differs, so it is left
	// alone and the user is told; in the published base maps all three are
	// identical.)
	var ed testEdit
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 2, "c": 3, "v": 21.0}}}, &ed)
	if len(ed.Result.Changes) != 2 || ed.Result.Mirrored != 1 || len(ed.Result.Warnings) != 1 {
		t.Fatalf("mirrored edit: %+v", ed.Result)
	}
	if ed.State.Draft.Changes != 2 || ed.State.Draft.Maps != 2 {
		t.Errorf("draft after edit: %+v", ed.State.Draft)
	}
	var mv testMap
	a.must("GET", "/api/map?id=base_spark_at", nil, &mv)
	if mv.Draft.Text[2][3] != "21.0" || mv.Info.Changed != 1 || mv.Reference == nil {
		t.Errorf("variant map: %q changed=%d", mv.Draft.Text[2][3], mv.Info.Changed)
	}

	// Without mirroring only the one map changes, and the user is told.
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "mirror": false, "cells": []map[string]any{{"r": 2, "c": 4, "v": 19.0}}}, &ed)
	if len(ed.Result.Changes) != 1 || len(ed.Result.Warnings) == 0 {
		t.Errorf("unmirrored edit: %+v", ed.Result)
	}
	// Mirroring an edit to a cell where the variant already differs leaves
	// the variant alone.
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 2, "c": 4, "v": 18.0}}}, &ed)
	if len(ed.Result.Changes) != 1 || len(ed.Result.Warnings) == 0 {
		t.Errorf("edit over a differing variant: %+v", ed.Result)
	}

	// Undo and redo walk the steps exactly.
	a.must("POST", "/api/undo", nil, nil)
	a.must("POST", "/api/undo", nil, nil)
	a.must("POST", "/api/undo", nil, nil)
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != 0 || st.Draft.CanUndo || !st.Draft.CanRedo {
		t.Errorf("after undoing everything: %+v", st.Draft)
	}
	a.must("POST", "/api/redo", nil, nil)
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != 2 {
		t.Errorf("after redo: %+v", st.Draft)
	}
	if code, _ := a.errorOf("POST", "/api/undo", nil); code != 200 {
		t.Errorf("undo: %d", code)
	}
	if code, msg := a.errorOf("POST", "/api/undo", nil); code != 422 || msg == "" {
		t.Errorf("undo with nothing to undo: %d %q", code, msg)
	}

	// Values outside the accepted range, or not numbers, are refused whole.
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 0, "c": 0, "v": 20.0}, {"r": 0, "c": 1, "v": 95.0}}}); code != 422 || !strings.Contains(msg, "outside the range") {
		t.Errorf("out of range: %d %q", code, msg)
	}
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != 0 {
		t.Errorf("a refused edit changed %d cells", st.Draft.Changes)
	}
	if code, _ := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 99, "c": 0, "v": 1.0}}}); code != 422 {
		t.Errorf("cell outside the map: %d", code)
	}
	if code, _ := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "nope", "cells": []map[string]any{{"r": 0, "c": 0, "v": 1.0}}}); code != 422 {
		t.Errorf("unknown map: %d", code)
	}

	// Boost targets land on the ECU's pressure steps.
	a.must("POST", "/api/edit", map[string]any{"mapId": "boost_target", "cells": []map[string]any{{"r": 1, "c": 1, "v": 150.0}}}, &ed)
	if ed.Result.Snapped != 1 || len(ed.Result.Changes) != 1 {
		t.Fatalf("snap: %+v", ed.Result)
	}
	got := ed.Result.Changes[0].New
	var gv float64
	fmt.Sscan(got, &gv)
	k := gv / (272.0 / 255.0)
	if math.Abs(k-math.Round(k)) > 0.06 {
		t.Errorf("boost target stored as %s, which is not on the pressure grid", got)
	}

	// Axis breakpoints need expert editing, and must stay in order.
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "base_spark_rpm_index", "cells": []map[string]any{{"r": 0, "c": 1, "v": 1300.0}}}); code != 422 || !strings.Contains(msg, "expert") {
		t.Errorf("axis edit without expert mode: %d %q", code, msg)
	}
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "base_spark_rpm_index", "expert": true, "cells": []map[string]any{{"r": 0, "c": 1, "v": 99.0}}}); code != 422 || !strings.Contains(msg, "order") {
		t.Errorf("axis out of order: %d %q", code, msg)
	}

	// Revert puts a map back, including its variants.
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 5, "c": 5, "v": 30.0}}}, &ed)
	a.must("POST", "/api/revert", map[string]any{"mapId": "base_spark_mt"}, nil)
	a.must("GET", "/api/map?id=base_spark_at", nil, &mv)
	if mv.Info.Changed != 0 {
		t.Errorf("variant still changed after revert")
	}
	a.must("POST", "/api/revert", map[string]any{}, nil)
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != 0 {
		t.Errorf("revert all left %d changes", st.Draft.Changes)
	}
}

type testProposal struct {
	View struct {
		Proposal struct {
			Title string `json:"title"`
			Maps  []struct {
				MapID string `json:"mapId"`
				Cells []struct {
					Row int     `json:"row"`
					Col int     `json:"col"`
					Old float64 `json:"old"`
					New float64 `json:"new"`
				} `json:"cells"`
			} `json:"maps"`
			Findings []struct {
				Severity string `json:"severity"`
				Title    string `json:"title"`
			} `json:"findings"`
		} `json:"proposal"`
		Pending  int               `json:"pending"`
		Applied  int               `json:"applied"`
		Conflict int               `json:"conflict"`
		Primary  []string          `json:"primary"`
		Blocked  map[string]string `json:"blocked"`
	} `json:"view"`
	Result struct {
		Changes   []json.RawMessage `json:"changes"`
		Already   int               `json:"already"`
		Conflicts int               `json:"conflicts"`
	} `json:"result"`
	State testState `json:"state"`
}

func TestAutoTuneFlow(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)

	// Every module runs on the demonstration data and returns JSON even
	// where its evidence tables hold "no data".
	for _, mod := range []string{"maf", "knock", "boost", "fuel"} {
		var p testProposal
		a.must("POST", "/api/autotune/run", map[string]any{"module": mod}, &p)
		if p.View.Proposal.Title == "" {
			t.Errorf("%s: no title", mod)
		}
		t.Logf("%s: %d pending in %d maps, %d findings", mod, p.View.Pending, len(p.View.Proposal.Maps), len(p.View.Proposal.Findings))
	}
	if code, _ := a.errorOf("POST", "/api/autotune/run", map[string]any{"module": "nope"}); code != 422 {
		t.Errorf("unknown module: %d", code)
	}
	if code, _ := a.errorOf("POST", "/api/autotune/run", map[string]any{"module": "maf", "options": "x"}); code != 422 {
		t.Errorf("bad options: %d", code)
	}

	var p testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "maf"}, &p)
	if p.View.Pending < 5 {
		t.Fatalf("the MAF analysis found only %d cells on data with a planted error", p.View.Pending)
	}
	cells := p.View.Proposal.Maps[0].Cells
	mapID := p.View.Proposal.Maps[0].MapID

	// Accept two cells only.
	sel := []map[string]any{{"mapId": mapID, "row": cells[0].Row, "col": cells[0].Col}, {"mapId": mapID, "row": cells[1].Row, "col": cells[1].Col}}
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "maf", "cells": sel}, &p)
	if len(p.Result.Changes) != 2 || p.View.Applied != 2 {
		t.Fatalf("selected apply: %d changes, %d applied", len(p.Result.Changes), p.View.Applied)
	}
	// A manual edit on a third suggested cell makes it a conflict.
	a.must("POST", "/api/edit", map[string]any{"mapId": mapID, "cells": []map[string]any{{"r": cells[2].Row, "c": cells[2].Col, "v": cells[2].Old + 1.5}}}, nil)
	total := len(cells)
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "maf"}, &p)
	if p.Result.Already != 2 || p.Result.Conflicts != 1 || len(p.Result.Changes) != total-3 {
		t.Errorf("apply all: %d changes, %d already, %d conflicts (of %d)", len(p.Result.Changes), p.Result.Already, p.Result.Conflicts, total)
	}
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "maf", "force": true}, &p)
	if len(p.Result.Changes) != 1 || p.View.Conflict != 0 || p.View.Pending != 0 {
		t.Errorf("forced apply: %d changes, %d conflicts, %d pending", len(p.Result.Changes), p.View.Conflict, p.View.Pending)
	}
	// Running the same analysis again must not stack a second correction
	// on top: it works from the current tune, not the draft.
	var again testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "maf"}, &again)
	if again.View.Pending != 0 || again.View.Applied != total {
		t.Errorf("second run: %d pending, %d applied (of %d)", again.View.Pending, again.View.Applied, total)
	}

	// The knock analysis mirrors its changes into the variant spark maps
	// and lists only the first as a map to review.
	a.must("POST", "/api/autotune/run", map[string]any{"module": "knock"}, &p)
	if len(p.View.Proposal.Maps) > 1 && len(p.View.Primary) >= len(p.View.Proposal.Maps) {
		t.Errorf("knock: %d maps, %d primary", len(p.View.Proposal.Maps), len(p.View.Primary))
	}

	// Checks, projection, diff and trace all answer.
	var lint struct {
		Findings []struct {
			Severity string `json:"severity"`
			Title    string `json:"title"`
		} `json:"findings"`
	}
	a.must("GET", "/api/lint", nil, &lint)
	demo := false
	for _, f := range lint.Findings {
		if strings.Contains(strings.ToLower(f.Title), "demonstration") || strings.Contains(strings.ToLower(f.Title), "synthetic") || strings.Contains(strings.ToLower(f.Title), "demo") {
			demo = true
		}
	}
	if !demo {
		t.Errorf("the checks do not flag the demonstration tune: %+v", lint.Findings)
	}
	var st testState
	a.must("GET", "/api/state", nil, &st)
	var proj struct {
		Time   []float64                        `json:"time"`
		Tunes  []string                         `json:"tunes"`
		Series map[string]map[string][]*float64 `json:"series"`
		Stats  []struct {
			Key     string  `json:"key"`
			Against string  `json:"against"`
			Mean    float64 `json:"mean"`
		} `json:"stats"`
	}
	a.must("GET", fmt.Sprintf("/api/project?log=%d", st.Logs[0].ID), nil, &proj)
	if len(proj.Tunes) != 3 || len(proj.Time) == 0 || len(proj.Series["airflow"]["draft"]) != len(proj.Time) {
		t.Errorf("projection: tunes %v, %d samples", proj.Tunes, len(proj.Time))
	}
	changed := false
	for _, s := range proj.Stats {
		if s.Key == "airflow" && s.Against == "current" && s.Mean != 0 {
			changed = true
		}
	}
	if !changed {
		t.Errorf("the projection shows no airflow change after a MAF correction: %+v", proj.Stats)
	}
	var diff struct {
		Maps []struct {
			ID    string `json:"id"`
			Cells []struct {
				ColLabel string `json:"colLabel"`
				Old      string `json:"old"`
				New      string `json:"new"`
			} `json:"cells"`
		} `json:"maps"`
		VsReference []json.RawMessage `json:"vsReference"`
	}
	a.must("GET", "/api/diff", nil, &diff)
	if len(diff.Maps) != 1 || diff.Maps[0].ID != mapID || len(diff.Maps[0].Cells) != total || diff.Maps[0].Cells[0].ColLabel == "" || len(diff.VsReference) < 2 {
		t.Errorf("diff: %d maps, vs reference %d", len(diff.Maps), len(diff.VsReference))
	}
	var tr struct {
		Seconds [][]*float64 `json:"seconds"`
		Total   float64      `json:"total"`
		Note    string       `json:"note"`
	}
	a.must("GET", "/api/trace?map=base_spark_mt", nil, &tr)
	if tr.Total < 100 || len(tr.Seconds) != 16 {
		t.Errorf("trace: total %v, %d rows, note %q", tr.Total, len(tr.Seconds), tr.Note)
	}
	sum := 0.0
	for _, row := range tr.Seconds {
		for _, v := range row {
			sum += *v
		}
	}
	if math.Abs(sum-tr.Total) > 1e-6*tr.Total {
		t.Errorf("trace cells add up to %v, total %v", sum, tr.Total)
	}
	a.must("GET", "/api/trace?map=maf_scale", nil, &tr)
	if tr.Total < 100 {
		t.Errorf("MAF trace: %v (%s)", tr.Total, tr.Note)
	}
	a.must("GET", "/api/trace?map=rev_limit", nil, &tr)
	if tr.Note == "" && tr.Total > 0 {
		t.Errorf("a scalar has a trace")
	}
	var lg struct {
		ID      int       `json:"id"`
		Name    string    `json:"name"`
		Samples int       `json:"samples"`
		Time    []float64 `json:"time"`
		Data    []struct {
			Key    string     `json:"key"`
			Name   string     `json:"name"`
			Column string     `json:"column"`
			Values []*float64 `json:"values"`
		} `json:"data"`
	}
	a.must("GET", fmt.Sprintf("/api/log?id=%d", st.Logs[0].ID), nil, &lg)
	if len(lg.Time) != st.Logs[0].Samples || len(lg.Data) < 10 || len(lg.Data[0].Values) != len(lg.Time) {
		t.Errorf("log view: %d samples, %d channels", len(lg.Time), len(lg.Data))
	}
	// The summary and the channel descriptions are part of the same object.
	if lg.ID != st.Logs[0].ID || lg.Name != st.Logs[0].Name || lg.Samples != st.Logs[0].Samples {
		t.Errorf("log view lost its summary: id %d, name %q, samples %d", lg.ID, lg.Name, lg.Samples)
	}
	if lg.Data[0].Key == "" || lg.Data[0].Name == "" || lg.Data[0].Column == "" {
		t.Errorf("log view lost its channel descriptions: %+v", lg.Data[0])
	}
}

func TestWriteDraft(t *testing.T) {
	a := newApp(t)
	// The demonstration tune is never written.
	a.must("POST", "/api/demo", nil, nil)
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 2, "c": 3, "v": 21.0}}}, nil)
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"ack": true, "ackKey": a.ackKey()}); code != 422 || !strings.Contains(msg, "demonstration") {
		t.Fatalf("writing the demo: %d %q", code, msg)
	}
	if ents, _ := os.ReadDir(filepath.Join(a.dir, "data", "drafts")); len(ents) != 0 {
		t.Fatalf("the demo left files behind")
	}

	src := plainTune()
	var st testState
	a.must("POST", "/api/tune?slot=current", src, &st)
	if st.Current.Demo || st.Draft.Changes != 0 {
		t.Fatalf("state: %+v", st.Current)
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{}); code != 422 || !strings.Contains(msg, "nothing to write") {
		t.Errorf("writing with no changes: %d %q", code, msg)
	}
	a.must("POST", "/api/tune?slot=reference", src, nil)
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 2, "c": 3, "v": 21.0}, {"r": 2, "c": 4, "v": 20.0}}}, nil)
	a.must("POST", "/api/edit", map[string]any{"mapId": "rev_limit", "cells": []map[string]any{{"r": 0, "c": 0, "v": 7100.0}}}, nil)

	for _, bad := range []string{"../x.tune", "a/b.tune", `c:\x.tune`, ".hidden.tune", "con\x00.tune",
		"con", "CON.tune", "nul.tune", "Com1.tune", "lpt9.old.tune", "aux .tune"} {
		if code, _ := a.errorOf("POST", "/api/draft/write", map[string]any{"name": bad, "ack": true, "ackKey": a.ackKey()}); code != 422 {
			t.Errorf("name %q accepted", bad)
		}
	}
	var wr struct {
		Result struct {
			Draft struct {
				Path   string `json:"path"`
				Report string `json:"report"`
				SHA    string `json:"sha256"`
				Cells  int    `json:"cells"`
			} `json:"draft"`
			Verified  []string `json:"verified"`
			Checklist []string `json:"checklist"`
		} `json:"result"`
	}
	a.must("POST", "/api/draft/write", map[string]any{"name": "rev-b", "note": "test | note", "ack": true, "ackKey": a.ackKey()}, &wr)
	d := wr.Result.Draft
	if filepath.Base(d.Path) != "rev-b.tune" || d.Cells != 5 || len(wr.Result.Verified) < 3 || len(wr.Result.Checklist) < 4 {
		t.Fatalf("write result: %+v", wr.Result)
	}
	onDisk, err := os.ReadFile(d.Path)
	if err != nil {
		t.Fatal(err)
	}
	if sha(onDisk) != d.SHA {
		t.Errorf("hash mismatch")
	}
	// The file is the source with exactly the edited cells replaced.
	orig, _ := tune.Parse(src)
	back, err := tune.Parse(onDisk)
	if err != nil {
		t.Fatal(err)
	}
	cells, structural := tune.Diff(orig, back)
	if len(structural) != 0 || len(cells) != 5 {
		t.Errorf("diff of written file: %d cells, %v", len(cells), structural)
	}
	if !bytes.Contains(onDisk, []byte("\r\n")) || bytes.HasSuffix(onDisk, []byte("\n")) {
		t.Errorf("line ends or end of file changed")
	}
	rep, err := os.ReadFile(d.Report)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"rev-b.tune", "5 cells in 3 maps", "Base spark advance A", "test \\| note", d.SHA, "Before this goes in the car"} {
		if !strings.Contains(string(rep), want) {
			t.Errorf("report lacks %q", want)
		}
	}
	// Never overwritten.
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "rev-b", "ack": true, "ackKey": a.ackKey()}); code != 422 || !strings.Contains(msg, "already exists") {
		t.Errorf("overwrite: %d %q", code, msg)
	}
	// Download returns the same bytes.
	req, _ := http.NewRequest("GET", a.ts.URL+"/api/draft/download?sha="+d.SHA, nil)
	req.Header.Set("X-GC8-Token", "test-token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	dl, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(dl, onDisk) {
		t.Errorf("download differs from the file")
	}

	// Round trip: the same file comes back identical; a file with one more
	// change, or a map reset, is reported cell by cell.
	var rt struct {
		Identical bool `json:"identical"`
		Count     int  `json:"count"`
		Cells     []struct {
			ID string `json:"id"`
		} `json:"cells"`
		Notes []string `json:"notes"`
	}
	a.must("POST", "/api/roundtrip?sha="+d.SHA, onDisk, &rt)
	if !rt.Identical || rt.Count != 0 {
		t.Errorf("round trip of the same file: %+v", rt)
	}
	mod, _ := tune.Parse(onDisk)
	mod.Map("boost_limit").Set(0, 0, mod.Map("boost_limit").Value(0, 0)-10)
	a.must("POST", "/api/roundtrip?sha="+d.SHA, mod.Bytes(), &rt)
	if rt.Identical || rt.Count != 1 || len(rt.Cells) != 1 || rt.Cells[0].ID != "boost_limit" {
		t.Errorf("round trip of a changed file: %+v", rt)
	}
	if code, _ := a.errorOf("POST", "/api/roundtrip?sha="+d.SHA, []byte("not a tune")); code != 422 {
		t.Errorf("round trip of rubbish: %d", code)
	}

	// Comment text can be replaced on request; everything else stays.
	a.must("POST", "/api/draft/write", map[string]any{"name": "rev-c", "comments": "Revision C\r\nsecond line", "ack": true, "ackKey": a.ackKey()}, &wr)
	c, _ := tune.Load(wr.Result.Draft.Path)
	if c.Meta("Comments") != "Revision C\r\nsecond line" || c.Meta("Author") != orig.Meta("Author") {
		t.Errorf("comments: %q", c.Meta("Comments"))
	}
}

func TestRefusesOtherFiles(t *testing.T) {
	a := newApp(t)
	if code, _ := a.errorOf("POST", "/api/tune?slot=current", []byte("{}")); code != 422 {
		t.Errorf("empty object accepted: %d", code)
	}
	other := bytes.Replace(plainTune(), []byte(`".cal_id": "AE481"`), []byte(`".cal_id": "AE999"`), 1)
	if code, msg := a.errorOf("POST", "/api/tune?slot=current", other); code != 422 || !strings.Contains(msg, "AE481") {
		t.Errorf("other calibration: %d %q", code, msg)
	}
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	otherRom := bytes.Replace(plainTune(), []byte(`".rom_id": "1604680405"`), []byte(`".rom_id": "1604680305"`), 1)
	if code, msg := a.errorOf("POST", "/api/tune?slot=reference", otherRom); code != 422 || !strings.Contains(msg, "same ECU") {
		t.Errorf("reference for another firmware: %d %q", code, msg)
	}
	if code, _ := a.errorOf("POST", "/api/logs", []byte("this is not a log")); code != 422 {
		t.Errorf("rubbish log accepted")
	}
}

func TestLiveSimulatedCar(t *testing.T) {
	a := newAppWithCar(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	var ports struct {
		Ports []struct {
			Name string `json:"name"`
			Sim  bool   `json:"sim"`
		} `json:"ports"`
	}
	a.must("GET", "/api/live/ports", nil, &ports)
	if n := len(ports.Ports); n == 0 || !ports.Ports[n-1].Sim {
		t.Fatalf("ports: %+v", ports)
	}
	// The event stream.
	req, _ := http.NewRequest("GET", a.ts.URL+"/api/live/stream?t=test-token", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	events := make(chan string, 256)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if line := sc.Text(); strings.HasPrefix(line, "event: ") {
				select {
				case events <- strings.TrimPrefix(line, "event: "):
				default:
				}
			}
		}
		close(events)
	}()
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort}, nil)
	type status struct {
		State    string `json:"state"`
		ROMCheck string `json:"romCheck"`
		Polls    int    `json:"polls"`
		Params   []struct {
			ID string `json:"id"`
		} `json:"params"`
		Recording bool   `json:"recording"`
		Error     string `json:"error"`
	}
	var st status
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		a.must("GET", "/api/live/status", nil, &st)
		if st.State == "on" && st.Polls >= 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.State != "on" || st.ROMCheck != "match" || len(st.Params) < 8 {
		t.Fatalf("live status: %+v", st)
	}
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	start := st.Polls
	for time.Now().Before(deadline) {
		a.must("GET", "/api/live/status", nil, &st)
		if st.Polls >= start+4 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	var codes struct {
		Codes []json.RawMessage `json:"codes"`
	}
	a.must("GET", "/api/live/codes", nil, &codes)
	if len(codes.Codes) != 0 {
		t.Errorf("simulated car reports codes: %s", codes.Codes)
	}
	var rec struct {
		Log struct {
			ID       int `json:"id"`
			Samples  int `json:"samples"`
			Channels []struct {
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"channels"`
		} `json:"log"`
		Saved string `json:"saved"`
	}
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &rec)
	if rec.Log.Samples < 3 || rec.Saved == "" {
		t.Fatalf("recording: %+v", rec)
	}
	keys := map[string]bool{}
	sawComposite := false
	for _, c := range rec.Log.Channels {
		if c.Name == "Diagnostic knock signal (unverified)" && c.Key == "" {
			sawComposite = true
		}
		keys[c.Key] = true
	}
	for _, k := range []string{logdata.RPM, logdata.MAF, logdata.MAFVolts, logdata.STFT, logdata.LTFT, logdata.WGDuty} {
		if !keys[k] {
			t.Errorf("recorded log lacks %s", k)
		}
	}
	if keys[logdata.Knock] || !sawComposite {
		t.Errorf("diagnostic knock signal was lost or treated as feedback: %+v", rec.Log.Channels)
	}
	savedLog, err := logdata.LoadCSV(rec.Saved, logdata.Options{})
	if err != nil || !savedLog.SSMRecording || !strings.Contains(strings.Join(savedLog.Warnings, " "), "display-only") || savedLog.Has(logdata.Lambda) || savedLog.Has(logdata.Knock) {
		t.Fatalf("saved diagnostic recording lost provenance after reimport: %v, %v", savedLog, err)
	}
	if _, err := os.Stat(rec.Saved); err != nil {
		t.Errorf("recording not saved: %v", err)
	}
	a.must("POST", "/api/live/disconnect", nil, &st)
	if st.State != "off" {
		t.Errorf("after disconnect: %+v", st)
	}
	seen := map[string]int{}
	timeout := time.After(2 * time.Second)
drain:
	for {
		select {
		case e, ok := <-events:
			if !ok {
				break drain
			}
			seen[e]++
		case <-timeout:
			break drain
		default:
			break drain
		}
	}
	if seen["status"] < 2 || seen["sample"] < 3 {
		t.Errorf("stream events: %v", seen)
	}
	// A port that cannot be opened ends in a clear message, not a hang.
	a.must("POST", "/api/live/connect", map[string]any{"port": "/dev/does-not-exist"}, nil)
	for time.Now().Before(deadline) {
		a.must("GET", "/api/live/status", nil, &st)
		if st.State == "off" && st.Error != "" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if st.State != "off" || !strings.Contains(st.Error, "could not be opened") {
		t.Errorf("bad port: %+v", st)
	}
}

// A recording that is still running when the link is closed must be kept,
// and two recordings begun in the same second must not share a file.
func TestRecordingSurvivesDisconnect(t *testing.T) {
	a := newAppWithCar(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	a.must("POST", "/api/live/connect", map[string]any{"port": testCarPort}, nil)
	type status struct {
		State string `json:"state"`
		Polls int    `json:"polls"`
	}
	var st status
	deadline := time.Now().Add(15 * time.Second)
	waitPolls := func(n int) {
		t.Helper()
		for time.Now().Before(deadline) {
			a.must("GET", "/api/live/status", nil, &st)
			if st.State == "on" && st.Polls >= n {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("live status: %+v", st)
	}
	waitPolls(2)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitPolls(st.Polls + 4)
	a.must("POST", "/api/live/disconnect", nil, &st)
	if st.State != "off" {
		t.Fatalf("after disconnect: %+v", st)
	}
	var state testState
	a.must("GET", "/api/state", nil, &state)
	if len(state.Logs) != 1 || !strings.HasPrefix(state.Logs[0].Name, "live_") {
		t.Fatalf("the recording was not kept: %+v", state.Logs)
	}
	files, _ := filepath.Glob(filepath.Join(a.dir, "data", "logs", "live_*.csv"))
	if len(files) != 1 {
		t.Fatalf("recording files: %v", files)
	}
	first, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}

	// Two more recordings with the very same start time.
	when, err := time.ParseInLocation("live_20060102-150405.csv", filepath.Base(files[0]), time.Local)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		r := &recording{start: when, params: ssm.Params[:2], t: []float64{0, 0.2, 0.4}}
		r.cols = [][]float64{{float64(i), 1, 2}, {3, 4, 5}}
		a.sv.live.mu.Lock()
		a.sv.live.rec = r
		a.sv.live.mu.Unlock()
		if _, saved, note, err := a.sv.stopRecording(logdata.DriveEnd{Reason: logdata.EndStop}); err != nil || saved == "" || note != "" {
			t.Fatalf("recording %d: saved %q, note %q, %v", i, saved, note, err)
		}
	}
	files, _ = filepath.Glob(filepath.Join(a.dir, "data", "logs", "live_*.csv"))
	if len(files) != 3 {
		t.Errorf("recording files: %v", files)
	}
	if again, _ := os.ReadFile(filepath.Join(a.dir, "data", "logs", filepath.Base(when.Format("live_20060102-150405.csv")))); !bytes.Equal(again, first) {
		t.Error("the first recording was replaced by a later one")
	}
	a.must("GET", "/api/state", nil, &state)
	if len(state.Logs) != 3 {
		t.Errorf("%d logs open, want 3", len(state.Logs))
	}
}

func TestFolderWatch(t *testing.T) {
	a := newApp(t)
	watch := filepath.Join(a.dir, "vendor-logs")
	_, _, logs, err := demoData()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := logdata.WriteCSV(&buf, logs[0]); err != nil {
		t.Fatal(err)
	}
	// A file that was there before watching began is listed, not imported.
	os.WriteFile(filepath.Join(watch, "tuner_log_old.csv"), buf.Bytes(), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(watch, "tuner_log_old.csv"), old, old)
	a.must("POST", "/api/watch", map[string]any{"on": true}, nil)
	time.Sleep(150 * time.Millisecond)
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 0 {
		t.Fatalf("an old file was imported")
	}
	os.WriteFile(filepath.Join(watch, "tuner_log_new.csv"), buf.Bytes(), 0o644)
	os.WriteFile(filepath.Join(watch, "notes.txt"), []byte("x"), 0o644)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		a.must("GET", "/api/state", nil, &st)
		if len(st.Logs) == 1 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if len(st.Logs) != 1 || st.Logs[0].Name != "tuner_log_new.csv" {
		t.Fatalf("watch import: %+v", st.Logs)
	}
	time.Sleep(200 * time.Millisecond)
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 1 {
		t.Errorf("the same file was imported %d times", len(st.Logs))
	}
	var wf struct {
		Files []struct {
			Name string `json:"name"`
			Open bool   `json:"open"`
		} `json:"files"`
	}
	a.must("GET", "/api/watch", nil, &wf)
	if len(wf.Files) != 2 {
		t.Errorf("folder listing: %+v", wf.Files)
	}
	a.must("POST", "/api/watch/import", map[string]any{"name": "tuner_log_old.csv"}, nil)
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != 2 {
		t.Errorf("manual import: %d logs", len(st.Logs))
	}
	for _, bad := range []string{"../secret.csv", "/etc/passwd", `..\x.csv`, "", "notes.txt", "tuner_log_old", "nul.csv", "COM1.csv", "c:x.csv", "."} {
		if code, _ := a.errorOf("POST", "/api/watch/import", map[string]any{"name": bad}); code != 422 {
			t.Errorf("import of %q accepted", bad)
		}
	}
}

// A fault inside a request must come back as an error the page can show, and
// the program must go on answering afterwards.
func TestFaultInARequestIsReported(t *testing.T) {
	h := safely(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/boom" {
			var m map[string]int
			m["x"] = 1 // a nil map: the kind of fault a defect would cause
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	}))
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/boom?t=secret-token", nil))
	if rec.Code != 500 || !strings.Contains(rec.Body.String(), `"error"`) || !strings.Contains(rec.Body.String(), "internal error") {
		t.Errorf("fault: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logged.String(), "/boom") || strings.Contains(logged.String(), "secret-token") {
		t.Errorf("the program's own record of the fault: %q", logged.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/fine", nil))
	if rec.Code != 200 {
		t.Errorf("after a fault: %d %s", rec.Code, rec.Body.String())
	}
}

// Log files with something other than a units row under the header once made
// the importer fail outright. They must open, and a file the importer cannot
// make sense of must be refused with a message, through every way in.
func TestOddLogFilesDoNotStopTheProgram(t *testing.T) {
	a := newApp(t)
	var st testState
	a.must("POST", "/api/demo", nil, &st)
	before := len(st.Logs)
	for i, src := range []string{
		"Time,Engine Speed,Engine Load\n\n0.0,1000,0.5\n0.1,1100,0.6\n0.2,1200,0.7\n",
		"Time,Engine Speed,Engine Load\n# a remark\n0.0,1000,0.5\n0.1,1100,0.6\n0.2,1200,0.7\n",
		"Time,Engine Speed,Engine Load\ns,rpm\n0.0,1000,0.5\n0.1,1100,0.6\n0.2,1200,0.7\n",
		"Time,Engine Speed,Engine Load,\n0.0,1000,0.5,\n0.1,1100,0.6,\n0.2,1200,0.7,\n",
	} {
		if code := a.call("POST", "/api/logs", []byte(src), nil); code != 200 {
			t.Errorf("odd file %d refused with %d", i, code)
		}
	}
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != before+4 {
		t.Fatalf("%d logs open, want %d", len(st.Logs), before+4)
	}
	for _, bad := range []string{"", "\n\n\n", "just words\nand more words\n", "Time,RPM\n", "\x00\x01\x02,\x03\n\xff\xfe"} {
		if code, msg := a.errorOf("POST", "/api/logs", []byte(bad)); code != 422 || msg == "" {
			t.Errorf("%q: %d %q", bad, code, msg)
		}
	}
	// The same files through the watched folder.
	dir := t.TempDir()
	a.must("POST", "/api/watch", map[string]any{"dir": dir, "on": false}, nil)
	if err := os.WriteFile(filepath.Join(dir, "gap.csv"), []byte("Time,Engine Speed,Engine Load\n\n0.0,1000,0.5\n0.1,1100,0.6\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "words.csv"), []byte("just words\nand more words\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/watch/import", map[string]any{"name": "gap.csv"}, nil)
	if code, msg := a.errorOf("POST", "/api/watch/import", map[string]any{"name": "words.csv"}); code != 422 || msg == "" {
		t.Errorf("words.csv: %d %q", code, msg)
	}
	a.must("GET", "/api/state", nil, &st)
	if len(st.Logs) != before+5 {
		t.Errorf("%d logs open, want %d", len(st.Logs), before+5)
	}
}

// A value recorded over the diagnostic link must come back from the log
// importer under the same channel and with the same numbers, and a value the
// program has no channel for must not be adopted as one because of its name.
func TestRecordingKeepsChannelMeaning(t *testing.T) {
	r := &recording{start: time.Now(), params: ssm.Params, t: []float64{0, 0.2, 0.4, 0.6}}
	r.cols = make([][]float64, len(r.params))
	for i, p := range r.params {
		switch {
		case p.Key == logdata.Knock:
			r.cols[i] = []float64{0, -2, -1, 0}
		case p.Bit > 0:
			r.cols[i] = []float64{0, 1, 1, 0}
		default:
			r.cols[i] = []float64{1, 2, 1.5, 1.25}
		}
	}
	data, err := recordingLog(r, "live_test.csv")
	if err != nil {
		t.Fatal(err)
	}
	l, err := logdata.ParseCSV("live_test.csv", data, logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// Reopening a recording preserves the diagnostic source warning and
	// leaves its two unverified signals out of action-qualified channels.
	if !l.SSMRecording || l.Has(logdata.Knock) || l.Has(logdata.Lambda) {
		t.Fatalf("diagnostic source or channel eligibility changed after reimport")
	}
	// The intake temperature it holds gets the note every log with one gets
	// (logdata/intake.go): kept as written, not taken as the air's.
	if len(l.Warnings) != 2 || !strings.Contains(l.Warnings[0], "0x22") ||
		!strings.Contains(l.Warnings[0], "0x46") || !strings.Contains(l.Warnings[0], "display-only") ||
		!strings.Contains(l.Warnings[1], `column "Intake air temperature"`) ||
		!strings.Contains(l.Warnings[1], "(readings from 1 to 2 °C)") ||
		!strings.Contains(l.Warnings[1], "not taken as the temperature of the air") {
		t.Errorf("expected the two diagnostic signals' provenance warning and the intake temperature note, got %v", l.Warnings)
	}
	byName := map[string]*logdata.Channel{}
	for _, c := range l.Channels {
		byName[c.Name] = c
	}
	seen := map[string]string{}
	for i, p := range r.params {
		if p.Unverified && p.Key != "" {
			t.Errorf("%s: a value from an unconfirmed address is given the channel %q", p.ID, p.Key)
		}
		if p.Key == "" {
			if k := logdata.KeyFor(p.Name); k != "" {
				t.Errorf("%s: the name %q is taken for channel %q on import", p.ID, p.Name, k)
			}
			c := byName[p.Name]
			if c == nil {
				t.Errorf("%s: column %q is missing from the recording", p.ID, p.Name)
			} else if c.Key != "" {
				t.Errorf("%s: imported as channel %q", p.ID, c.Key)
			}
			continue
		}
		if other, dup := seen[p.Key]; dup {
			t.Errorf("%s and %s both claim channel %q", p.ID, other, p.Key)
		}
		seen[p.Key] = p.ID
		info, ok := logdata.InfoFor(p.Key)
		if !ok {
			t.Errorf("%s: unknown channel %q", p.ID, p.Key)
			continue
		}
		got := l.Get(p.Key)
		if got == nil {
			t.Errorf("%s: channel %q (%s) did not survive the import", p.ID, p.Key, info.Name)
			continue
		}
		for j, v := range r.cols[i] {
			if got[j] != v {
				t.Errorf("%s: sample %d came back as %v, recorded %v (units %q against %q)", p.ID, j, got[j], v, p.Units, info.Units)
				break
			}
		}
	}
	// Load is not read from the ECU; it is worked out from airflow and
	// engine speed, in g/rev.
	if ld := l.Get(logdata.Load); ld == nil || ld[0] != 60 {
		t.Errorf("load should be derived as airflow × 60 / engine speed, got %v", ld)
	}
}

// mapBlock renders one map in the layout of a tune file.
func mapBlock(id, units string, rows ...string) string {
	var b strings.Builder
	b.WriteString("  {\r\n   \"data\": [\r\n")
	for i, r := range rows {
		b.WriteString("    \"" + r + "\"")
		if i < len(rows)-1 {
			b.WriteString(",")
		}
		b.WriteString("\r\n")
	}
	b.WriteString("   ],\r\n   \"id\": \"" + id + "\",\r\n   \"units\": \"" + units + "\"\r\n  },\r\n")
	return b.String()
}

// withMaps returns src with further maps at the head of its map list.
func withMaps(t *testing.T, src []byte, blocks ...string) []byte {
	t.Helper()
	head := []byte(" \"maps\": [\r\n")
	i := bytes.Index(src, head)
	if i < 0 {
		t.Fatal("no map list in the test tune")
	}
	out := append([]byte{}, src[:i+len(head)]...)
	for _, b := range blocks {
		out = append(out, b...)
	}
	return append(out, src[i+len(head):]...)
}

// withoutMap returns src with one map taken out of its map list.
func withoutMap(t *testing.T, src []byte, id string) []byte {
	t.Helper()
	at := bytes.Index(src, []byte("   \"id\": \""+id+"\",\r\n"))
	if at < 0 {
		t.Fatalf("no map %s in the test tune", id)
	}
	start := bytes.LastIndex(src[:at], []byte("  {\r\n"))
	end := bytes.Index(src[at:], []byte("  },\r\n"))
	if start < 0 || end < 0 {
		t.Fatalf("map %s is not a block that can be cut out", id)
	}
	end += at + len("  },\r\n")
	return append(append([]byte{}, src[:start]...), src[end:]...)
}

type testFindings struct {
	Findings []struct {
		Severity  string `json:"severity"`
		Title     string `json:"title"`
		Detail    string `json:"detail"`
		Inherited bool   `json:"inherited"`
	} `json:"findings"`
}

func (f testFindings) find(title string) (sev, detail string, ok bool) {
	for _, x := range f.Findings {
		if x.Title == title {
			return x.Severity, x.Detail, true
		}
	}
	return "", "", false
}

// An axis map this program has no description for (one row, id ending in
// "_index") still gets the order check when it is edited in expert mode.
func TestUndescribedAxisKeepsItsOrder(t *testing.T) {
	a := newApp(t)
	src := withMaps(t, plainTune(),
		mapBlock("zz_new_index", "rpm", "1000, 2000, 3000"),
		mapBlock("zz_other_index", "rpm", "1000, 2000", "3000, 4000"), // two rows: not an axis
		mapBlock("zz_plain", "rpm", "1000, 2000, 3000"))
	a.must("POST", "/api/tune?slot=current", src, nil)
	edit := func(id string, c int, v float64, expert bool) (int, string) {
		return a.errorOf("POST", "/api/edit", map[string]any{"mapId": id, "expert": expert, "cells": []map[string]any{{"r": 0, "c": c, "v": v}}})
	}
	if code, msg := edit("zz_new_index", 1, 2500, false); code != 422 || !strings.Contains(msg, "expert") {
		t.Errorf("without expert mode: %d %q", code, msg)
	}
	if code, msg := edit("zz_new_index", 1, 3500, true); code != 422 || !strings.Contains(msg, "out of order") {
		t.Errorf("an edit that breaks the order: %d %q", code, msg)
	}
	if code, msg := edit("zz_new_index", 1, 2500, true); code != 200 {
		t.Errorf("an edit that keeps the order: %d %q", code, msg)
	}
	// Maps that only look similar are not held to an order.
	if code, msg := edit("zz_plain", 1, 3500, true); code != 200 {
		t.Errorf("a map that is not named like an axis: %d %q", code, msg)
	}
	if code, msg := edit("zz_other_index", 1, 500, true); code != 200 {
		t.Errorf("a map with two rows: %d %q", code, msg)
	}
}

// A tune saved by a newer version of the vendor program can hold maps this
// program has no description for, while the reference (an older file) lacks
// them. Such a tune opens, the unknown maps are kept byte for byte, stay
// locked without expert mode, and every comparison says what it could not
// compare instead of passing in silence.
func TestTuneWithMapsFromANewerVersion(t *testing.T) {
	a := newApp(t)
	older := plainTune()
	newer := withMaps(t, older,
		mapBlock("zz_new_switch", "", "0"),
		mapBlock("zz_new_table", "%", "1.00, 2.00, 3.00", "4.00, 5.00, 6.00"),
		mapBlock("zz_new_index", "rpm", "1000, 2000, 3000"))
	if _, err := tune.Parse(newer); err != nil {
		t.Fatalf("the test tune with further maps does not parse: %v", err)
	}

	var st testState
	a.must("POST", "/api/tune?slot=current", newer, &st)
	a.must("POST", "/api/tune?slot=reference", older, &st)
	if st.Reference == nil {
		t.Fatal("an older file of the same ECU was not accepted as the reference")
	}

	var ml struct {
		Maps []struct {
			ID    string `json:"id"`
			Known bool   `json:"known"`
			VsRef int    `json:"vsRef"`
		} `json:"maps"`
	}
	a.must("GET", "/api/maps", nil, &ml)
	orig, _ := tune.Parse(older)
	if len(ml.Maps) != len(orig.Maps)+3 {
		t.Fatalf("%d maps listed, want %d", len(ml.Maps), len(orig.Maps)+3)
	}
	unknown := 0
	for _, m := range ml.Maps {
		if strings.HasPrefix(m.ID, "zz_new_") {
			if m.Known {
				t.Errorf("%s is listed as a known map", m.ID)
			}
			unknown++
		}
	}
	if unknown != 3 {
		t.Fatalf("%d of the 3 further maps are listed", unknown)
	}

	// The reference has no such map: the view shows none, and does not fail.
	var mv testMap
	a.must("GET", "/api/map?id=zz_new_table", nil, &mv)
	if mv.Reference != nil {
		t.Errorf("a reference layer is shown for a map the reference does not hold")
	}
	a.must("GET", "/api/map?id=base_spark_mt", nil, &mv)
	if mv.Reference == nil {
		t.Errorf("no reference layer for a map both files hold")
	}

	// Locked without expert mode, editable with it, in the cell's own format.
	cell := []map[string]any{{"r": 1, "c": 2, "v": 6.5}}
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": "zz_new_table", "cells": cell}); code != 422 || !strings.Contains(msg, "no description") {
		t.Errorf("edit of an unknown map without expert mode: %d %q", code, msg)
	}
	var ed testEdit
	a.must("POST", "/api/edit", map[string]any{"mapId": "zz_new_table", "cells": cell, "expert": true}, &ed)
	if len(ed.Result.Changes) != 1 || ed.Result.Changes[0].New != "6.50" {
		t.Fatalf("expert edit of an unknown map: %+v", ed.Result)
	}
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_mt", "cells": []map[string]any{{"r": 2, "c": 3, "v": 21.0}}}, nil)

	var lf testFindings
	a.must("GET", "/api/lint", nil, &lf)
	if sev, detail, ok := lf.find("Maps without a description"); !ok || sev != "info" ||
		!strings.Contains(detail, "zz_new_table") || !strings.Contains(detail, "zz_new_switch") || !strings.Contains(detail, "zz_new_index") {
		t.Errorf("unknown maps are not named in one note: %q %q %v", sev, detail, ok)
	}
	if sev, detail, ok := lf.find("Reference lacks maps of this tune"); !ok || sev != "info" || !strings.Contains(detail, "zz_new_table") {
		t.Errorf("maps the reference lacks are not reported: %q %q %v", sev, detail, ok)
	}
	if _, _, ok := lf.find("Reference cannot be compared in every map"); ok {
		t.Errorf("a warning about known maps although the reference holds all of them")
	}
	for _, f := range lf.Findings {
		if f.Title == "File check" {
			t.Errorf("unknown maps are still listed one by one: %s", f.Detail)
		}
	}

	// The comparisons and the analyses run with such a tune.
	var df struct {
		Maps        []struct{ ID string } `json:"maps"`
		VsReference []struct{ ID string } `json:"vsReference"`
	}
	a.must("GET", "/api/diff", nil, &df)
	changed := map[string]bool{}
	for _, m := range df.Maps {
		changed[m.ID] = true
	}
	if !changed["zz_new_table"] || !changed["base_spark_mt"] || changed["zz_new_switch"] || changed["zz_new_index"] {
		t.Errorf("changed maps: %v", changed)
	}
	_, _, logs, err := demoData()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := logdata.WriteCSV(&buf, logs[0]); err != nil {
		t.Fatal(err)
	}
	var up struct {
		State testState `json:"state"`
	}
	a.must("POST", "/api/logs", buf.Bytes(), &up)
	st = up.State
	if len(st.Logs) != 1 {
		t.Fatalf("log not opened: %+v", st.Logs)
	}
	for _, mod := range []string{"maf", "knock", "boost", "fuel"} {
		a.must("POST", "/api/autotune/run", map[string]any{"module": mod}, nil)
	}
	a.must("GET", fmt.Sprintf("/api/project?log=%d&stats=1", st.Logs[0].ID), nil, nil)

	// The written draft still holds every map, and only the edits differ.
	var wr struct {
		Result struct {
			Draft struct {
				Path  string `json:"path"`
				Cells int    `json:"cells"`
			} `json:"draft"`
		} `json:"result"`
	}
	a.must("POST", "/api/draft/write", map[string]any{"name": "newer", "ack": true, "ackKey": a.ackKey()}, &wr)
	onDisk, err := os.ReadFile(wr.Result.Draft.Path)
	if err != nil {
		t.Fatal(err)
	}
	src, _ := tune.Parse(newer)
	back, err := tune.Parse(onDisk)
	if err != nil {
		t.Fatal(err)
	}
	cells, structural := tune.Diff(src, back)
	if len(structural) != 0 || len(cells) != wr.Result.Draft.Cells || len(back.Maps) != len(src.Maps) {
		t.Errorf("written draft: %d cells (reported %d), %d maps (source %d), %v", len(cells), wr.Result.Draft.Cells, len(back.Maps), len(src.Maps), structural)
	}
	for _, c := range cells {
		if c.MapID == "zz_new_switch" || c.MapID == "zz_new_index" {
			t.Errorf("an untouched unknown map changed: %+v", c)
		}
	}

	// The other way round: the reference is the newer file.
	b := newApp(t)
	b.must("POST", "/api/tune?slot=current", older, nil)
	b.must("POST", "/api/tune?slot=reference", newer, nil)
	b.must("GET", "/api/lint", nil, &lf)
	if sev, detail, ok := lf.find("Reference holds maps this tune lacks"); !ok || sev != "info" || !strings.Contains(detail, "zz_new_table") {
		t.Errorf("maps only the reference holds are not reported: %q %q %v", sev, detail, ok)
	}

	// A reference without a map this program compares: the skipped check is
	// a warning, not silence.
	c := newApp(t)
	c.must("POST", "/api/tune?slot=current", older, nil)
	c.must("POST", "/api/tune?slot=reference", withoutMap(t, older, "boost_limit"), nil)
	c.must("GET", "/api/lint", nil, &lf)
	if sev, detail, ok := lf.find("Reference cannot be compared in every map"); !ok || sev != "warn" || !strings.Contains(detail, "boost_limit") {
		t.Errorf("a known map missing from the reference is not a warning: %q %q %v", sev, detail, ok)
	}
	// The same file as the current tune: the missing map is a note.
	d := newApp(t)
	d.must("POST", "/api/tune?slot=current", withoutMap(t, older, "boost_limit"), nil)
	d.must("GET", "/api/lint", nil, &lf)
	if sev, detail, ok := lf.find("Maps missing from this file"); !ok || sev != "info" || !strings.Contains(detail, "boost_limit") {
		t.Errorf("a map missing from the tune is not reported: %q %q %v", sev, detail, ok)
	}
}

// An accepted suggestion passes the same absolute limits as a typed value:
// one value outside the map's range refuses the whole step and leaves the
// draft as it was.
func TestSuggestionsPassTheRangeCheck(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	var p testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "maf"}, &p)
	if p.View.Pending < 2 {
		t.Fatalf("the analysis suggests only %d cells", p.View.Pending)
	}
	a.sv.mu.Lock()
	prop := a.sv.s.proposals["maf"]
	good := prop.Maps[0].Cells[1].New
	prop.Maps[0].Cells[1].New = 99999
	a.sv.mu.Unlock()

	if code, msg := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "maf"}); code != 422 || !strings.Contains(msg, "outside the range") {
		t.Fatalf("a suggestion outside the range: %d %q", code, msg)
	}
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != 0 || st.Draft.CanUndo {
		t.Errorf("a refused step left changes behind: %+v", st.Draft)
	}
	// The other cells can still be accepted one by one.
	c := prop.Maps[0].Cells[0]
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "maf", "cells": []map[string]any{{"mapId": prop.Maps[0].MapID, "row": c.Row, "col": c.Col}}}, &p)
	if len(p.Result.Changes) != 1 {
		t.Errorf("accepting a sound cell beside a refused one: %d changes", len(p.Result.Changes))
	}
	// Not a number at all.
	a.sv.mu.Lock()
	prop.Maps[0].Cells[1].New = math.NaN()
	a.sv.mu.Unlock()
	if code, _ := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "maf"}); code != 422 {
		t.Errorf("a suggestion that is not a number: %d", code)
	}
	a.sv.mu.Lock()
	prop.Maps[0].Cells[1].New = good
	a.sv.mu.Unlock()
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "maf"}, &p)
	if p.View.Pending != 0 {
		t.Errorf("after restoring the suggestion %d cells are still pending", p.View.Pending)
	}
}

// Suggestions are worked out on the cells of the tune that was in the car.
// A draft that has moved an axis of the map gives those cells another
// meaning, so the suggestions must not go into it, and the views must say
// why.
func TestSuggestionsStopAtAMovedAxis(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	var p testProposal
	a.must("POST", "/api/autotune/run", map[string]any{"module": "knock"}, &p)
	if p.View.Pending == 0 {
		t.Fatal("the knock analysis suggests nothing on the demonstration data")
	}
	if len(p.View.Blocked) != 0 {
		t.Fatalf("nothing was moved, but the suggestions are blocked: %v", p.View.Blocked)
	}
	maps := p.View.Proposal.Maps
	pending := p.View.Pending

	// Move one breakpoint of the load axis of the spark maps.
	var ax testMap
	a.must("GET", "/api/map?id=base_spark_map_index", nil, &ax)
	old := ax.Draft.Value[0][5]
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_map_index", "expert": true, "cells": []map[string]any{{"r": 0, "c": 5, "v": *old + 0.03}}}, nil)

	var st testState
	a.must("GET", "/api/state", nil, &st)
	before := st.Draft.Changes
	code, msg := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "knock"})
	if code != 422 || !strings.Contains(msg, "other breakpoints") || !strings.Contains(msg, "Nothing was changed") {
		t.Fatalf("suggestions for a map whose axis the draft moved: %d %q", code, msg)
	}
	// Forcing does not get past it either, and neither does a single cell.
	if code, _ := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "knock", "force": true}); code != 422 {
		t.Errorf("forced: %d", code)
	}
	one := false
	for _, mc := range maps {
		if len(mc.Cells) == 0 || one {
			continue
		}
		one = true
		c := mc.Cells[0]
		if code, _ := a.errorOf("POST", "/api/autotune/apply", map[string]any{"module": "knock", "cells": []map[string]any{{"mapId": mc.MapID, "row": c.Row, "col": c.Col}}}); code != 422 {
			t.Errorf("one cell: %d", code)
		}
	}
	if !one {
		t.Fatal("no map of the proposal holds a cell")
	}
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != before {
		t.Errorf("a refused step changed the draft: %d changes before, %d after", before, st.Draft.Changes)
	}
	// The suggestion view names every map of the proposal as blocked, and
	// the map view says that the current tune no longer lines up.
	// (Each answer is read into a fresh value: decoding into a used one
	// keeps what the new answer leaves out.)
	var blocked testProposal
	a.must("GET", "/api/autotune/proposal?module=knock", nil, &blocked)
	for _, mc := range maps {
		if !strings.Contains(blocked.View.Blocked[mc.MapID], "other breakpoints") {
			t.Errorf("%s is not shown as blocked: %q", mc.MapID, blocked.View.Blocked[mc.MapID])
		}
	}
	type noted struct {
		CurNote string `json:"curNote"`
	}
	var mv, fixed noted
	a.must("GET", "/api/map?id="+maps[0].MapID, nil, &mv)
	if !strings.Contains(mv.CurNote, "do not line up") {
		t.Errorf("the map view does not say that the current tune's cells mean something else: %q", mv.CurNote)
	}
	a.must("GET", "/api/map?id=maf_scale", nil, &fixed)
	if fixed.CurNote != "" {
		t.Errorf("a map on a fixed axis got the note: %q", fixed.CurNote)
	}
	// The checks name the moved axis.
	var lint testFindings
	a.must("GET", "/api/lint", nil, &lint)
	if _, _, ok := lint.find("Axis breakpoints differ from the reference"); !ok && st.Reference != nil {
		t.Errorf("the checks do not name the moved axis: %+v", lint.Findings)
	}

	// With the axis back where it was the suggestions go in.
	a.must("POST", "/api/undo", nil, nil)
	var done testProposal
	a.must("POST", "/api/autotune/apply", map[string]any{"module": "knock"}, &done)
	if len(done.View.Blocked) != 0 || done.View.Applied != pending {
		t.Errorf("after undoing the axis change: %d of %d applied, blocked %v", done.View.Applied, pending, done.View.Blocked)
	}
}

// The page builds its screens with a helper, add(), that takes lists apart
// and leaves out parts that are missing. The browser's own append() does
// neither: handed a list it prints "[object HTMLDivElement]", handed a
// missing part it prints the word "null". Both have happened (the notices
// above a map, the write box on the Review screen). So the page's code may
// call append() only with one thing that is certainly an element.
func TestPageNeverPrintsAListOrNothing(t *testing.T) {
	var files []string
	err := filepath.WalkDir(filepath.Join("web", "js"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".js") {
			files = append(files, p)
		}
		return err
	})
	if err != nil || len(files) < 8 {
		t.Fatalf("the page's scripts were not found: %v (%d files)", err, len(files))
	}
	calls := 0
	for _, p := range files {
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		s := string(src)
		for at := 0; ; {
			i := strings.Index(s[at:], ".append(")
			if i < 0 {
				break
			}
			start := at + i + len(".append(")
			at = start
			arg, commas, cond, ok := jsArgument(s[start:])
			line := 1 + strings.Count(s[:start], "\n")
			if !ok {
				t.Errorf("%s:%d: the end of this append() call was not found", p, line)
				continue
			}
			calls++
			arg = strings.TrimSpace(arg)
			if arg == "k instanceof Node ? k : document.createTextNode(String(k))" {
				continue // add() itself: the one place that sorts the parts out
			}
			switch {
			case commas > 0:
				t.Errorf("%s:%d: append() with several parts; use add(el, [...]) so that a missing part or a list is not printed as text", p, line)
			case cond:
				t.Errorf("%s:%d: append() with a part that may be missing (%s); use add(el, [...])", p, line, short(arg))
			case strings.HasSuffix(arg, "s()") || strings.HasPrefix(arg, "[") || strings.Contains(arg, ".map("):
				// h(...) may hold lists inside; only a list handed to
				// append() itself is the problem.
				if !strings.HasPrefix(arg, "h(") && !strings.HasPrefix(arg, "svg(") {
					t.Errorf("%s:%d: append() of what looks like a list (%s); use add(el, [...])", p, line, short(arg))
				}
			}
		}
	}
	if calls < 40 {
		t.Errorf("only %d append() calls were examined; the scan no longer sees the page's code", calls)
	}
	// The scan itself, on the two shapes that went wrong and on sound ones.
	for src, want := range map[string][3]any{
		"h('p', { text: `a${b ? ')' : \"(\"}` }), notices(), x)": {2, false, true},
		"a, ok ? h('div') : null)":                               {1, true, true},
		"h('i', null, c ? 'x' : null))":                          {0, false, true},
		"t || h('p', { text: 'a, b' }))":                         {0, false, true},
		"'unfinished":                                            {0, false, false},
	} {
		_, commas, cond, ok := jsArgument(src)
		if commas != want[0] || cond != want[1] || ok != want[2] {
			t.Errorf("scan of %q: %d commas, conditional %v, ok %v; want %v", src, commas, cond, ok, want)
		}
	}
}

func short(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

// jsArgument reads the arguments of a JavaScript call from just after its
// opening bracket to the bracket that closes it. It returns the text, the
// number of commas and whether there is a "?" that are not inside brackets,
// strings or comments, and whether the closing bracket was found.
func jsArgument(s string) (arg string, commas int, cond, ok bool) {
	depth := 0
	// tmpl holds, for each template string that is open, the bracket depth
	// at which its current ${ ... } part began (-1 while in its text).
	var tmpl []int
	for i := 0; i < len(s); i++ {
		c := s[i]
		if n := len(tmpl); n > 0 && tmpl[n-1] < 0 {
			switch {
			case c == '\\':
				i++
			case c == '`':
				tmpl = tmpl[:n-1]
			case c == '$' && i+1 < len(s) && s[i+1] == '{':
				tmpl[n-1] = depth
				depth++
				i++
			}
			continue
		}
		switch c {
		case '\'', '"':
			j := i + 1
			for j < len(s) && s[j] != c && s[j] != '\n' {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(s) || s[j] != c {
				return "", 0, false, false
			}
			i = j
		case '`':
			tmpl = append(tmpl, -1)
		case '/':
			if i+1 < len(s) && s[i+1] == '/' {
				for i < len(s) && s[i] != '\n' {
					i++
				}
			} else if i+1 < len(s) && s[i+1] == '*' {
				j := strings.Index(s[i+2:], "*/")
				if j < 0 {
					return "", 0, false, false
				}
				i += j + 3
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				if c != ')' {
					return "", 0, false, false
				}
				return s[:i], commas, cond, true
			}
			depth--
			if n := len(tmpl); n > 0 && c == '}' && tmpl[n-1] == depth {
				tmpl[n-1] = -1
			}
		case ',':
			if depth == 0 {
				commas++
			}
		case '?':
			if depth == 0 && !(i+1 < len(s) && (s[i+1] == '.' || s[i+1] == '?')) {
				cond = true
			}
		}
	}
	return "", 0, false, false
}

// The shading "where the logs ran" is drawn on the table the map view shows,
// which has the draft's axes. After a breakpoint is moved the driving must be
// placed on the moved axis, and back again after an undo.
func TestTraceFollowsTheDraftAxes(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/demo", nil, nil)
	type trace struct {
		Seconds [][]float64 `json:"seconds"`
		Total   float64     `json:"total"`
	}
	get := func() trace {
		var tv trace
		a.must("GET", "/api/trace?map=base_spark_mt", nil, &tv)
		return tv
	}
	column := func(tv trace, c int) float64 {
		sum := 0.0
		for _, row := range tv.Seconds {
			sum += row[c]
		}
		return sum
	}
	before := get()
	if before.Total <= 0 {
		t.Fatal("the demonstration drives were not placed on the spark map")
	}
	// Find a load breakpoint with driving on both sides and pull it down
	// almost onto its lower neighbour: less driving then falls between the
	// two, so the lower column loses time.
	var ax testMap
	a.must("GET", "/api/map?id=base_spark_map_index", nil, &ax)
	c := -1
	for i := 1; i+1 < len(ax.Draft.Value[0]); i++ {
		if column(before, i-1) > 5 && column(before, i) > 5 && column(before, i+1) > 5 {
			c = i
			break
		}
	}
	if c < 0 {
		t.Fatal("no load breakpoint with driving around it")
	}
	lower, old := *ax.Draft.Value[0][c-1], *ax.Draft.Value[0][c]
	a.must("POST", "/api/edit", map[string]any{"mapId": "base_spark_map_index", "expert": true, "cells": []map[string]any{{"r": 0, "c": c, "v": lower + 0.01}}}, nil)
	after := get()
	if math.Abs(after.Total-before.Total) > 1e-6 {
		t.Errorf("the amount of driving placed changed: %.1f s before, %.1f s after", before.Total, after.Total)
	}
	if !(column(after, c-1) < column(before, c-1)-1) {
		t.Errorf("breakpoint %d moved from %.2f down to %.2f, but the column below it still holds %.1f s (before: %.1f s): the driving was not placed on the draft's axis", c+1, old, lower+0.01, column(after, c-1), column(before, c-1))
	}
	a.must("POST", "/api/undo", nil, nil)
	back := get()
	for r := range before.Seconds {
		for cc := range before.Seconds[r] {
			if math.Abs(back.Seconds[r][cc]-before.Seconds[r][cc]) > 1e-9 {
				t.Fatalf("after the undo cell %d,%d holds %.3f s, before the edit %.3f s", r, cc, back.Seconds[r][cc], before.Seconds[r][cc])
			}
		}
	}
}

// Putting single breakpoints of an axis back to the current tune's values is
// held to the same order rule as typing them.
func TestRevertKeepsAxisBreakpointsInOrder(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	const id = "base_spark_rpm_index"
	axis := func() []string {
		var mv struct {
			Draft struct {
				Text [][]string `json:"text"`
			} `json:"draft"`
		}
		a.must("GET", "/api/map?id="+id, nil, &mv)
		return mv.Draft.Text[0][:5]
	}
	start := axis()
	// One expert edit that keeps the order: position 2 and 3 move up.
	p2, p3, p4 := parseFloat(start[1]), parseFloat(start[2]), parseFloat(start[3])
	up2, up3 := p3+(p4-p3)*0.25, p3+(p4-p3)*0.75
	a.must("POST", "/api/edit", map[string]any{"mapId": id, "expert": true, "cells": []map[string]any{
		{"r": 0, "c": 1, "v": up2}, {"r": 0, "c": 2, "v": up3}}}, nil)
	edited := axis()
	if parseFloat(edited[1]) <= p3 {
		t.Fatalf("the test needs position 2 above the old position 3: %v (was %v)", edited, start)
	}
	_ = p2
	// Typing the old value into position 3 is refused...
	if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": id, "expert": true, "cells": []map[string]any{{"r": 0, "c": 2, "v": p3}}}); code != 422 || !strings.Contains(msg, "out of order") {
		t.Fatalf("typed value: %d %q", code, msg)
	}
	// ...and so is putting it back with Revert.
	if code, msg := a.errorOf("POST", "/api/revert", map[string]any{"mapId": id, "cells": [][2]int{{0, 2}}}); code != 422 || !strings.Contains(msg, "out of order") {
		t.Errorf("revert of one breakpoint: %d %q", code, msg)
	}
	if got := axis(); strings.Join(got, ",") != strings.Join(edited, ",") {
		t.Errorf("a refused revert changed the axis: %v, was %v", got, edited)
	}
	// Both breakpoints together go back.
	a.must("POST", "/api/revert", map[string]any{"mapId": id, "cells": [][2]int{{0, 1}, {0, 2}}}, nil)
	if got := axis(); strings.Join(got, ",") != strings.Join(start, ",") {
		t.Errorf("after reverting both: %v, want %v", got, start)
	}
}

// An axis out of order can only come with a file or from a fault in this
// program. Either way it is a serious finding, and a draft that has it where
// the current tune does not is not written, confirmed or not.
func TestAxisOutOfOrderIsNeverWritten(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	const id = "base_spark_rpm_index"
	// Behind the program's back: swap two breakpoints in the draft.
	a.sv.mu.Lock()
	m := a.sv.s.draft.Map(id)
	x, y := m.Text(0, 1), m.Text(0, 2)
	err1, err2 := m.SetText(0, 1, y), m.SetText(0, 2, x)
	a.sv.s.touched()
	a.sv.mu.Unlock()
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	var lint testFindings
	a.must("GET", "/api/lint", nil, &lint)
	if sev, _, ok := lint.find("Axis breakpoints out of order"); !ok || sev != "danger" {
		t.Errorf("no serious finding for an axis out of order: %+v", lint.Findings)
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "axis", "ack": true, "ackKey": a.ackKey()}); code != 422 || !strings.Contains(msg, "out of order") {
		t.Errorf("write with the confirmation: %d %q", code, msg)
	}
	if list, _ := filepath.Glob(filepath.Join(a.dir, "data", "drafts", "*")); len(list) != 0 {
		t.Errorf("files left behind: %v", list)
	}
}

// A revert request that names a cell twice is one change, and it can be
// undone like any other step.
func TestRevertNamingACellTwice(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	text := func() string {
		var mv struct {
			Draft struct {
				Text [][]string `json:"text"`
			} `json:"draft"`
		}
		a.must("GET", "/api/map?id=wg_base", nil, &mv)
		return mv.Draft.Text[3][3]
	}
	orig := text()
	a.must("POST", "/api/edit", map[string]any{"mapId": "wg_base", "cells": []map[string]any{{"r": 3, "c": 3, "v": parseFloat(orig) + 10}}}, nil)
	edited := text()
	var rv struct {
		Changes []tune.Change `json:"changes"`
	}
	a.must("POST", "/api/revert", map[string]any{"mapId": "wg_base", "cells": [][2]int{{3, 3}, {3, 3}}}, &rv)
	if len(rv.Changes) != 1 || text() != orig {
		t.Fatalf("revert: %d changes, cell holds %s (want %s)", len(rv.Changes), text(), orig)
	}
	a.must("POST", "/api/undo", nil, nil)
	if text() != edited {
		t.Errorf("after one undo the cell holds %s, want %s", text(), edited)
	}
	a.must("POST", "/api/undo", nil, nil)
	if text() != orig {
		t.Errorf("after two undos the cell holds %s, want %s", text(), orig)
	}
}

// The change report beside a draft never replaces a file.
func TestChangeReportNeverReplacesAFile(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	var mv struct {
		Draft struct {
			Value [][]float64 `json:"value"`
		} `json:"draft"`
	}
	a.must("GET", "/api/map?id=fuel_base", nil, &mv)
	a.must("POST", "/api/edit", map[string]any{"mapId": "fuel_base", "cells": []map[string]any{{"r": 2, "c": 2, "v": mv.Draft.Value[2][2] + 1}}}, nil)
	dir := filepath.Join(a.dir, "data", "drafts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "stage1.changes.md")
	if err := os.WriteFile(old, []byte("the record of an earlier draft"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "stage1", "ack": true, "ackKey": a.ackKey()})
	if code != 422 || !strings.Contains(msg, "stage1.changes.md") {
		t.Errorf("write beside an existing report: %d %q", code, msg)
	}
	if data, _ := os.ReadFile(old); string(data) != "the record of an earlier draft" {
		t.Errorf("the existing file now holds %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "stage1.tune")); err == nil {
		t.Error("a draft was written although its report could not be")
	}
	// Under a free name the draft and its report are written.
	a.must("POST", "/api/draft/write", map[string]any{"name": "stage2", "ack": true, "ackKey": a.ackKey()}, nil)
	for _, n := range []string{"stage2.tune", "stage2.changes.md"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s is missing: %v", n, err)
		}
	}
}

// A confirmation counts for the serious warnings it was given for and for no
// others.
func TestConfirmationCountsOnlyForTheWarningsShown(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	bump := func(id string, r0, r1, c0, c1 int, by float64) {
		t.Helper()
		var mv struct {
			Draft struct {
				Value [][]float64 `json:"value"`
			} `json:"draft"`
		}
		a.must("GET", "/api/map?id="+id, nil, &mv)
		var cells []map[string]any
		for r := r0; r <= r1; r++ {
			for c := c0; c <= c1; c++ {
				cells = append(cells, map[string]any{"r": r, "c": c, "v": mv.Draft.Value[r][c] + by})
			}
		}
		a.must("POST", "/api/edit", map[string]any{"mapId": id, "cells": cells}, nil)
	}
	serious := func() int {
		var lint testFindings
		a.must("GET", "/api/lint", nil, &lint)
		n := 0
		for _, f := range lint.Findings {
			if f.Severity == "danger" {
				n++
			}
		}
		return n
	}
	bump("boost_target", 4, 5, 5, 6, 26)
	if serious() == 0 {
		t.Fatal("the test needs a serious finding for 26 kPa more boost target")
	}
	first := a.ackKey()
	if first == "" {
		t.Fatal("no key came with the serious warnings")
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "a"}); code != 422 || !strings.Contains(msg, "confirm") {
		t.Errorf("no confirmation: %d %q", code, msg)
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "a", "ack": true}); code != 422 || !strings.Contains(msg, "not the ones") {
		t.Errorf("a confirmation that names no warnings: %d %q", code, msg)
	}
	// More timing at high load: a second serious warning, which the first
	// confirmation was not given for.
	before := serious()
	bump("base_spark_mt", 9, 13, 11, 15, 12)
	if serious() <= before {
		t.Fatal("the test needs a second serious finding for 12 degrees more timing")
	}
	second := a.ackKey()
	if second == first {
		t.Fatal("the key did not change with the serious warnings")
	}
	if code, msg := a.errorOf("POST", "/api/draft/write", map[string]any{"name": "a", "ack": true, "ackKey": first}); code != 422 || !strings.Contains(msg, "not the ones") {
		t.Errorf("a confirmation given for other warnings: %d %q", code, msg)
	}
	if list, _ := filepath.Glob(filepath.Join(a.dir, "data", "drafts", "*")); len(list) != 0 {
		t.Errorf("files left behind by refused writes: %v", list)
	}
	a.must("POST", "/api/draft/write", map[string]any{"name": "a", "ack": true, "ackKey": second}, nil)
}

// The page reads a number the same way wherever one is typed or pasted, and
// refuses what is not plainly one. (Needs node; skipped without it.)
func TestPageReadsNumbersStrictly(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script := `
import { readNumber, readBlock } from './web/js/number.js';
const cases = [
  ['12.5', 12.5], ['-0,35', -0.35], [' 7 ', 7], ['.5', 0.5], ['3.', 3], ['+2', 2], ['\u22121.5', -1.5], ['0,780', 0.78], ['1234,5', 1234.5],
  ['', null], ['   ', null], ['7,300', null], ['-1,250', null], ['0x10', null], ['1e3', null], ['1,234.5', null], ['1.234,5', null],
  ['12 5', null], ['abc', null], ['Infinity', null], ['NaN', null], ['--1', null], ['1..2', null],
];
let bad = 0;
for (const [text, want] of cases) {
  const got = readNumber(text);
  const ok = want === null ? got.v === undefined : got.v === want;
  if (!ok) { bad++; console.log('WRONG', JSON.stringify(text), '->', JSON.stringify(got), 'want', want); }
}
if (readNumber('').why !== '') { bad++; console.log('WRONG: empty text must give an empty reason'); }
if (!readNumber('7,300').why.includes('7300')) { bad++; console.log('WRONG: the reason for 7,300 does not name both readings'); }
// A pasted block: rows end with a line feed, a carriage return or both, and
// a row end is never dropped, whichever of the three a program writes.
const blocks = [
  ['20\t21\r\n22\t23\r\n', [[20, 21], [22, 23]]], ['20\t21\n22\t23\n', [[20, 21], [22, 23]]], ['20\t21\r22\t23\r', [[20, 21], [22, 23]]],
  ['5\r6\r7', [[5], [6], [7]]], ['3\r4', [[3], [4]]], ['3\n4\r5\r\n6', [[3], [4], [5], [6]]], ['7', [[7]]], ['7\r', [[7]]], ['1,5\t2,5', [[1.5, 2.5]]],
  ['', []], ['\r\n', []],
  ['1\t2\t\r\n', null], ['1\t\t3', null], ['1\r\r2', null], ['1\n\n2', null], ['7,300', null], ['1\tx', null], ['\t', null],
];
for (const [text, want] of blocks) {
  const got = readBlock(text);
  const ok = want === null ? got.block === undefined : JSON.stringify(got.block) === JSON.stringify(want);
  if (!ok) { bad++; console.log('WRONG block', JSON.stringify(text), '->', JSON.stringify(got), 'want', JSON.stringify(want)); }
}
const at = readBlock('1\t2\r3\tx');
if (at.row !== 1 || at.col !== 1 || !at.many || !at.why) { bad++; console.log('WRONG: the cell that is not a number is not named', JSON.stringify(at)); }
if (readBlock('1\t\t3').why !== '') { bad++; console.log('WRONG: an empty cell must give an empty reason'); }
process.exit(bad ? 1 : 0);
`
	f := filepath.Join(".", "zz_number_check.mjs")
	if err := os.WriteFile(f, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f)
	out, err := exec.Command(node, f).CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	// And the page uses that reader wherever it turns text into a value.
	src, err := os.ReadFile("web/js/views/maps.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), ".replace(',', '.')") {
		t.Error("maps.js still turns a comma into a point by itself somewhere")
	}
	if n := strings.Count(string(src), "readNumber("); n < 2 {
		t.Errorf("maps.js calls readNumber %d times; the amount box and the cell editor both need it", n)
	}
	if n := strings.Count(string(src), "readBlock("); n != 1 || strings.Contains(string(src), "split('\t')") && strings.Contains(string(src), "clipboardData.getData('text/plain') || ''") {
		t.Errorf("maps.js must read a pasted block with readBlock and nothing else (%d calls)", n)
	}
}

// Axis breakpoints are locked unless expert mode is on and must stay in
// order (safety-and-limits.md); every map whose id ends in _index is such a
// row (tune-file-format.md). The boundaries of the power-mode delay bands
// were not described as one: they could be typed over without expert mode,
// put out of order, and written.
func TestEveryBoundaryRowIsLockedAndKeptInOrder(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	var list struct {
		Maps []struct {
			ID     string `json:"id"`
			IsAxis bool   `json:"isAxis"`
		} `json:"maps"`
	}
	a.must("GET", "/api/maps", nil, &list)
	n := 0
	for _, m := range list.Maps {
		if !m.IsAxis && !strings.HasSuffix(m.ID, "_index") {
			continue
		}
		n++
		var mv testMap
		a.must("GET", "/api/map?id="+m.ID, nil, &mv)
		row := mv.Draft.Value[0]
		if len(row) < 2 || row[0] == nil || row[1] == nil {
			t.Errorf("%s: not a row of numbers", m.ID)
			continue
		}
		// The second breakpoint made equal to the first: the row no longer
		// rises (or falls) from one position to the next.
		cell := map[string]any{"r": 0, "c": 1, "v": *row[0]}
		if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": m.ID, "cells": []map[string]any{cell}}); code != 422 || !strings.Contains(msg, "expert") {
			t.Errorf("%s: the second breakpoint set equal to the first without expert mode: status %d %q; a refusal that asks for expert mode was expected", m.ID, code, msg)
		}
		if code, msg := a.errorOf("POST", "/api/edit", map[string]any{"mapId": m.ID, "expert": true, "cells": []map[string]any{cell}}); code != 422 || !strings.Contains(msg, "order") {
			t.Errorf("%s: the second breakpoint set equal to the first in expert mode: status %d %q; a refusal for the order was expected", m.ID, code, msg)
		}
	}
	if n < 19 {
		t.Errorf("%d axis maps; the nineteen maps whose id ends in _index alone are more", n)
	}
	var st testState
	a.must("GET", "/api/state", nil, &st)
	if st.Draft.Changes != 0 {
		t.Errorf("the draft holds %d change(s) after edits that were all to be refused", st.Draft.Changes)
	}
}
