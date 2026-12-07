package server

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gc8tune/internal/ssm"
)

func TestNamedProfilesSurviveRestartAndKeepTheRequestedSelection(t *testing.T) {
	dir := t.TempDir()
	otherSSM := atomic.Bool{}
	limited := atomic.Bool{}
	open := func() *app {
		return newAppWith(t, func(c *Config) {
			c.DataDir = dir
			c.OpenPort = func(string) (ssm.Port, error) {
				ecu := ssm.NewSimECU()
				if otherSSM.Load() {
					ecu.SSMID[0] = 0xAB
				}
				if limited.Load() {
					ecu.Caps = []byte{0x41} // RPM and coolant, without MAF voltage
				}
				return ecu, nil
			}
		})
	}
	a := open()
	connectFor(t, a, map[string]any{"port": testCarPort, "params": []string{"batt"}})
	readLegacy := func() []byte {
		b, err := os.ReadFile(filepath.Join(dir, "live-settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	legacy := readLegacy()
	asked := []string{"maf_v", "ect", "rpm"}
	profile := map[string]any{"name": "Parked", "romId": "1604680405", "ssmId": "A01000", "params": asked}
	a.must("POST", "/api/live/profiles", profile, nil)
	a.must("POST", "/api/live/profiles", map[string]any{"name": "アイドル / 冷却", "romId": "1604680405", "ssmId": "A01000", "params": []string{"rpm"}}, nil)
	if !bytes.Equal(readLegacy(), legacy) {
		t.Fatal("saving a name replaced the last manual selection")
	}
	if status, _ := a.errorOf("POST", "/api/live/profiles", profile); status != 409 {
		t.Fatalf("overwrote an existing name with status %d", status)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	otherSSM.Store(true)
	connectFor(t, a, map[string]any{"port": testCarPort})
	if status, _ := a.errorOf("POST", "/api/live/profiles", profile); status != 409 {
		t.Fatalf("saved a stale screen against a different SSM ID: %d", status)
	}
	profile["ssmId"] = "AB1000"
	profile["params"] = []string{"batt"}
	a.must("POST", "/api/live/profiles", profile, nil)
	a.sv.Close()

	b := open()
	var list struct {
		Profiles []struct {
			Name, ROMID, SSMID string
			Params             []string
		}
	}
	b.must("GET", "/api/live/profiles", nil, &list)
	if len(list.Profiles) != 3 || list.Profiles[0].Name != "Parked" || !slices.Equal(list.Profiles[0].Params, asked) || list.Profiles[1].Name != "アイドル / 冷却" || list.Profiles[2].SSMID != "AB1000" {
		t.Fatalf("restart lost a named request: %+v", list)
	}
	otherSSM.Store(false)
	limited.Store(true)
	ref := map[string]string{"name": "Parked", "romId": "1604680405", "ssmId": "A01000"}
	request := map[string]any{"port": testCarPort, "namedProfile": ref, "recordOnConnect": true}
	if st := connectFor(t, b, request); !strings.Contains(st.ProfileNote, "Parked") {
		t.Fatalf("missing selected profile on the live screen: %q", st.ProfileNote)
	}
	var live struct {
		Recording bool
		Omitted   []struct{ ID string }
	}
	b.must("GET", "/api/live/status", nil, &live)
	if !live.Recording || len(live.Omitted) != 1 || live.Omitted[0].ID != "maf_v" {
		t.Fatalf("partial named choice did not report the missing channel: %+v", live)
	}
	if status, _ := b.errorOf("POST", "/api/live/connect", request); status != 422 {
		t.Fatalf("replaced a running recording: HTTP %d", status)
	}
	file := endDetailDrive(t, b)
	details, rows := downloadedDrive(t, b, file)
	if details.ROMID != ref["romId"] || details.SSMID != ref["ssmId"] || details.Selection != "explicit" ||
		!slices.Equal(details.Requested, asked) || !slices.Equal(details.Recorded, []string{"rpm", "ect"}) ||
		!slices.Equal(rows[0], []string{"Time (s)", "Engine speed (rpm)", "Coolant temperature (°C)", "Scan missed before this row"}) {
		t.Fatalf("recorded provenance or columns changed: %+v %v", details, rows[0])
	}
}

func TestNamedProfilesRecheckIdentityAndUnconfirmedConsent(t *testing.T) {
	var wrongROM, wrongSSM atomic.Bool
	var opens, valueReads atomic.Int32
	a := newAppWith(t, func(c *Config) {
		c.OpenPort = func(string) (ssm.Port, error) {
			opens.Add(1)
			ecu := ssm.NewSimECU()
			if wrongROM.Load() {
				ecu.ROMID[0]++
			}
			if wrongSSM.Load() {
				ecu.SSMID[0]++
			}
			ecu.Refresh = func(map[uint32]byte) { valueReads.Add(1) }
			return ecu, nil
		}
	})
	connectFor(t, a, map[string]any{"port": testCarPort})
	ref := map[string]string{"name": "Unconfirmed", "romId": "1604680405", "ssmId": "A01000"}
	a.must("POST", "/api/live/profiles", map[string]any{"name": ref["name"], "romId": ref["romId"], "ssmId": ref["ssmId"], "params": []string{"iam", "rpm"}}, nil)
	a.must("POST", "/api/live/disconnect", nil, nil)
	request := map[string]any{"port": testCarPort, "namedProfile": ref, "recordOnConnect": true}
	beforeOpen, beforeRead := opens.Load(), valueReads.Load()
	if status, msg := a.errorOf("POST", "/api/live/connect", request); status != 422 || !strings.Contains(msg, "unconfirmed") || opens.Load() != beforeOpen {
		t.Fatalf("consent guard: %d %q; opened %d", status, msg, opens.Load())
	}
	request["unverified"] = true
	for _, flag := range []*atomic.Bool{&wrongROM, &wrongSSM} {
		flag.Store(true)
		a.must("POST", "/api/live/connect", request, nil)
		waitLink(t, a, "wrong identified ECU", func(s linkStatus) bool { return s.State == "off" && strings.Contains(s.Error, "ECU reported") })
		if valueReads.Load() != beforeRead {
			t.Fatal("profile read a value from another ECU")
		}
		files, err := filepath.Glob(filepath.Join(a.sv.cfg.DataDir, "logs", "*.csv"))
		if err != nil || len(files) != 0 {
			t.Fatalf("capture on another ECU: %v %v", files, err)
		}
		flag.Store(false)
	}
	request["recordOnConnect"] = false
	if st := connectFor(t, a, request); !strings.Contains(st.ids(), "iam") {
		t.Fatalf("fresh opt-in lost a requested channel: %+v", st)
	}
}

func TestNamedProfilesLeaveInvalidStorageAndLegacySettingsIntact(t *testing.T) {
	a := newAppWith(t, func(c *Config) {
		c.OpenPort = func(string) (ssm.Port, error) { return ssm.NewSimECU(), nil }
	})
	connectFor(t, a, map[string]any{"port": SimPort})
	path := filepath.Join(a.sv.cfg.DataDir, "logging-profiles.json")
	p := map[string]any{"name": "test", "romId": "1604680405", "ssmId": "A01000", "params": []string{"rpm"}}
	if status, _ := a.errorOf("POST", "/api/live/profiles", p); status != 409 {
		t.Fatalf("saved simulated identity with HTTP %d", status)
	}
	a.must("POST", "/api/live/disconnect", nil, nil)
	if err := os.MkdirAll(a.sv.cfg.DataDir, 0700); err != nil {
		t.Fatal(err)
	}
	bad := []byte("an incomplete JSON document")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	if status, _ := a.errorOf("GET", "/api/live/profiles", nil); status != 500 {
		t.Fatalf("invalid file accepted: %d", status)
	}
	if _, err := os.Stat(filepath.Join(a.sv.cfg.DataDir, "live-settings.json")); !os.IsNotExist(err) {
		t.Fatalf("the simulated car changed legacy settings: %v", err)
	}
	connectFor(t, a, map[string]any{"port": testCarPort})
	if status, _ := a.errorOf("POST", "/api/live/profiles", p); status != 500 {
		t.Fatalf("save over unreadable storage: %d", status)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, bad) {
		t.Fatal("invalid input file was overwritten")
	}

	invalidName := bytes.Replace([]byte(`[{"name":"?","romId":"1604680405","ssmId":"A01000","params":["rpm"]}]`), []byte("?"), []byte{0xff}, 1)
	if err := os.WriteFile(path, invalidName, 0600); err != nil {
		t.Fatal(err)
	}
	if code, msg := a.errorOf("POST", "/api/live/profiles", p); code != 500 || !strings.Contains(msg, "UTF-8") {
		t.Fatalf("invalid name bytes accepted: %d %q", code, msg)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, invalidName) {
		t.Fatal("damaged name bytes were replaced")
	}

}

func TestNamedProfilesRefuseBusyFileAndRemoveOnlyTheReviewedSelection(t *testing.T) {
	a := newAppWith(t, func(c *Config) {
		c.OpenPort = func(string) (ssm.Port, error) { return ssm.NewSimECU(), nil }
	})
	connectFor(t, a, map[string]any{"port": testCarPort})
	p := map[string]any{"name": "Parking", "romId": "1604680405", "ssmId": "A01000", "params": []string{"rpm"}}
	for _, ids := range [][]string{nil, {"rpm", "rpm"}, {"unknown"}} {
		p["params"] = ids
		if code, _ := a.errorOf("POST", "/api/live/profiles", p); code != 422 {
			t.Fatalf("invalid channels %v: HTTP %d", ids, code)
		}
	}
	p["params"] = []string{"rpm"}
	a.must("POST", "/api/live/profiles", p, nil)
	// A separate app instance could hold this handle between read and rename.
	f, err := os.OpenFile(filepath.Join(a.sv.cfg.DataDir, "logging-profiles.json.lock"), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := lockCapture(f); err != nil {
		t.Fatal(err)
	}
	p["name"] = "Idle"
	if code, _ := a.errorOf("POST", "/api/live/profiles", p); code != 409 {
		t.Fatalf("concurrent edit falsely accepted: %d", code)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/live/profiles", p, nil)
	a.must("POST", "/api/live/disconnect", nil, nil)
	stale := map[string]any{"name": p["name"], "romId": p["romId"], "ssmId": p["ssmId"], "expectedParams": []string{"ect"}}
	if code, msg := a.errorOf("POST", "/api/live/connect", map[string]any{"port": testCarPort, "namedProfile": stale}); code != 422 || !strings.Contains(msg, "changed") {
		t.Fatalf("applied a changed selection from a stale window: %d %q", code, msg)
	}
	p["remove"], p["params"] = true, []string{"ect"}
	if code, _ := a.errorOf("POST", "/api/live/profiles", p); code != 409 {
		t.Fatalf("removed changed profile: %d", code)
	}
	p["params"] = []string{"rpm"}
	var result struct{ Profiles []struct{ Name string } }
	a.must("POST", "/api/live/profiles", p, &result)
	if len(result.Profiles) != 1 || result.Profiles[0].Name != "Parking" {
		t.Fatalf("wrong saved profile removed: %+v", result)
	}
	if code, _ := a.errorOf("POST", "/api/live/profiles", p); code != 409 {
		t.Fatalf("reported removing absent profile: %d", code)
	}
}
