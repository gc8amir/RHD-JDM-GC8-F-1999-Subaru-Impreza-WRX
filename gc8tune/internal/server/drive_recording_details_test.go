package server

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gc8tune/internal/ssm"
)

// Decode the public file and API independently of the recorder's own types.
type driveEvidence struct {
	ROMID, SSMID, Selection string
	Requested, Recorded     []string
}

func downloadedDrive(t *testing.T, a *app, path string) (driveEvidence, [][]string) {
	t.Helper()
	name := filepath.Base(path)
	res, err := a.ts.Client().Get(a.ts.URL + "/api/live/history/download?t=test-token&name=" + url.QueryEscape(name))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("download %s: status %d, %v", name, res.StatusCode, err)
	}
	disk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, disk) {
		t.Fatalf("downloaded CSV differs from disk: %v", err)
	}
	var details driveEvidence
	found := false
	for _, line := range bytes.Split(data, []byte("\n")) {
		value, ok := bytes.CutPrefix(line, []byte("# gc8tune drive: "))
		if !ok {
			continue
		}
		if found || json.Unmarshal(value, &details) != nil {
			t.Fatal("duplicate or unreadable drive metadata")
		}
		found = true
	}
	if !found {
		t.Fatal("downloaded original has no drive metadata")
	}
	var metadata struct{ Details *driveEvidence }
	a.must("GET", "/api/live/history/details?name="+url.QueryEscape(name), nil, &metadata)
	if metadata.Details == nil || !reflect.DeepEqual(details, *metadata.Details) {
		t.Fatalf("details on disk and in history differ: %+v, %+v", details, metadata.Details)
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.Comment = '#'
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 3 {
		t.Fatalf("expected at least two full readings: %v", err)
	}
	return details, rows
}

func endDetailDrive(t *testing.T, a *app) string {
	t.Helper()
	waitForPolls(t, a, 3)
	var saved recordResult
	a.must("POST", "/api/live/record", map[string]any{"on": false}, &saved)
	a.must("POST", "/api/live/disconnect", nil, nil)
	if saved.Saved == "" {
		t.Fatal("recording was not saved")
	}
	return saved.Saved
}

func TestDriveDetailsRecordIntentAndSurviveRestart(t *testing.T) {
	dir := t.TempDir()
	rom := [5]byte{0x12, 0x34, 0x56, 0x78, 0x90}
	open := func(caps []byte, firmware [5]byte) *app {
		return newAppWith(t, func(cfg *Config) {
			cfg.DataDir = dir
			cfg.OpenPort = func(string) (ssm.Port, error) {
				port := ssm.NewSimECU()
				port.SSMID = [3]byte{0x45, 0x67, 0x89}
				port.ROMID, port.Caps = firmware, caps
				port.Mem[0x0e], port.Mem[0x0f] = 0x1f, 0x40 // 2,000 RPM
				port.Mem[0x1c], port.Mem[0x1d] = 150, 100   // 12 V battery, 2 V MAF
				return port, nil
			}
		})
	}
	// The owner's order differs from CSV order. One supported-by-definition
	// input is absent on the first connection and the unknown ID occurs twice.
	a := open([]byte{1, 0, 0x80}, rom)
	explicit := []string{"batt", "maf_v", "rpm", "future_sensor", "future_sensor"}
	connectFor(t, a, map[string]any{"port": testCarPort, "params": explicit})
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	first := endDetailDrive(t, a)
	a.sv.Close()

	b := open([]byte{0, 0, 0x40}, rom) // same firmware now offers just MAF voltage
	connectFor(t, b, map[string]any{"port": testCarPort, "recordOnConnect": true})
	second := endDetailDrive(t, b)
	b.sv.Close()

	c := open([]byte{0x40}, rom) // none of the saved choices, just Core coolant
	connectFor(t, c, map[string]any{"port": testCarPort, "recordOnConnect": true})
	third := endDetailDrive(t, c)
	c.sv.Close()

	// A different ECU has no saved preference; its recorded file must carry
	// its own firmware, even when it shares the same SSM system identifier.
	d := open([]byte{1, 0, 0x80}, [5]byte{1, 2, 3, 4, 5})
	connectFor(t, d, map[string]any{"port": testCarPort, "recordOnConnect": true, "profile": "all-supported"})
	fourth := endDetailDrive(t, d)
	connectFor(t, d, map[string]any{"port": testCarPort, "recordOnConnect": true, "standard": true})
	fifth := endDetailDrive(t, d)
	d.sv.Close()
	fresh := newAppWith(t, func(cfg *Config) { cfg.DataDir = dir })

	tests := []struct {
		file, firmware, mode                string
		requested, recorded, header, values []string
	}{
		{first, "1234567890", "explicit", []string{"batt", "maf_v", "rpm", "future_sensor"}, []string{"rpm", "batt"}, []string{"Time (s)", "Engine speed (rpm)", "Battery voltage (V)"}, []string{"2000", "12"}},
		{second, "1234567890", "saved", []string{"rpm", "maf_v", "batt"}, []string{"maf_v"}, []string{"Time (s)", "MAF sensor voltage (V)"}, []string{"2"}},
		{third, "1234567890", "saved-fallback-standard", []string{"rpm", "maf_v", "batt"}, []string{"ect"}, []string{"Time (s)", "Coolant temperature (°C)"}, []string{"-40"}},
		{fourth, "0102030405", "all-supported", []string{"rpm", "batt"}, []string{"rpm", "batt"}, []string{"Time (s)", "Engine speed (rpm)", "Battery voltage (V)"}, []string{"2000", "12"}},
		// The standard set is what was asked for: the values of it that
		// the ECU did not offer are named as asked for and not recorded.
		{fifth, "0102030405", "standard", strings.Split(coreIDs(), ","), []string{"rpm"}, []string{"Time (s)", "Engine speed (rpm)"}, []string{"2000"}},
	}
	for _, tc := range tests {
		t.Run(tc.mode, func(t *testing.T) {
			detail, rows := downloadedDrive(t, fresh, tc.file)
			if detail.ROMID != tc.firmware || detail.SSMID != "456789" || detail.Selection != tc.mode || !slices.Equal(detail.Requested, tc.requested) || !slices.Equal(detail.Recorded, tc.recorded) {
				t.Fatalf("incorrect drive context: %+v, expected mode %s, requested %v and recorded %v", detail, tc.mode, tc.requested, tc.recorded)
			}
			header := append(tc.header, "Scan missed before this row")
			if !slices.Equal(rows[0], header) {
				t.Fatalf("CSV header %q, want %q", rows[0], header)
			}
			for _, r := range rows[1:] {
				if !slices.Equal(r[1:len(r)-1], tc.values) || r[len(r)-1] != "0" {
					t.Fatalf("clean row %q, expected signals %q and a zero missed-scan flag", r, tc.values)
				}
			}
		})
	}

	const legacy = "live_20000101-120000.csv"
	if err := os.WriteFile(filepath.Join(dir, "logs", legacy), []byte("# gc8tune recording source: SSM2\r\nTime (s),Engine speed (rpm)\r\n0,1000\r\n.1,1100\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var old map[string]json.RawMessage
	fresh.must("GET", "/api/live/history/details?name="+legacy, nil, &old)
	if string(old["details"]) != "null" {
		t.Fatalf("legacy drive received an inferred identity: %s", old["details"])
	}

	empty := open([]byte{1}, rom)
	empty.must("POST", "/api/live/connect", map[string]any{"port": testCarPort, "params": []string{"maf_v"}, "recordOnConnect": true}, nil)
	waitLink(t, empty, "unsupported profile", func(st linkStatus) bool { return st.State == "off" && st.Error != "" })
	paths, err := filepath.Glob(filepath.Join(dir, "logs", "*.csv"))
	if err != nil || len(paths) != len(tests)+1 {
		t.Fatalf("unsupported request changed history, %d CSV files: %v", len(paths), err)
	}
}

func TestDriveDetailsRejectChangedSSMIDAfterSuccessfulReconnect(t *testing.T) {
	var ports bluetoothPorts
	var changed atomic.Bool
	a := newAppWith(t, func(cfg *Config) {
		cfg.HoldFor, cfg.LinkWait = 5*time.Second, 100*time.Millisecond
		cfg.RetryDelays = []time.Duration{15 * time.Millisecond}
		cfg.OpenPort = func(name string) (ssm.Port, error) {
			port, err := ports.open(name)
			if err != nil {
				return nil, err
			}
			ecu := port.(*failingPort)
			ecu.Caps = []byte{1}
			ecu.Mem[0x0e], ecu.Mem[0x0f] = 0x0f, 0xa0 // 1,000 RPM
			if changed.Load() {
				ecu.SSMID = [3]byte{0x91, 0x82, 0x73}
				ecu.Mem[0x0e], ecu.Mem[0x0f] = 0x1f, 0x40 // replacement instrument
			}
			return ecu, nil
		}
	})
	connectFor(t, a, map[string]any{"port": testCarPort, "params": []string{"maf_v", "rpm"}, "reconnect": true})
	dropAndReturn := func() {
		ports.loseLink()
		waitHold(t, a, 4*time.Second, "link down", func(s holdStatus) bool { return s.State == "reconnecting" && s.Retry != nil && s.Retry.Tries >= 1 })
		ports.down.Store(false)
	}
	dropAndReturn()
	waitHold(t, a, 4*time.Second, "same ECU", func(s holdStatus) bool { return s.State == "on" && s.Restored == 1 })
	// Starting a fresh recording after a reconnect must retain the original
	// requested profile (the reconnect itself negotiates only delivered IDs).
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 2)
	dropAndReturn()
	waitHold(t, a, 4*time.Second, "restored recording", func(s holdStatus) bool { return s.State == "on" && s.Restored == 2 && s.Polls >= 2 })
	changed.Store(true)
	dropAndReturn()
	ended := waitHold(t, a, 4*time.Second, "different system id", func(s holdStatus) bool {
		return s.State == "off" && s.LastRecording != nil && s.LastRecording.Saved != ""
	})
	// The status says why the link ended: the SSM system id that came back.
	if !strings.Contains(ended.Error, "reports SSM system id 918273, not A01000 as before") {
		t.Errorf("the status does not name the SSM system id that came back: %q", ended.Error)
	}
	details, rows := downloadedDrive(t, a, ended.LastRecording.Saved)
	if details.SSMID != "A01000" || details.ROMID != "1604680405" || !slices.Equal(details.Requested, []string{"maf_v", "rpm"}) || !slices.Equal(details.Recorded, []string{"rpm"}) {
		t.Fatalf("reconnect changed drive attribution: %+v", details)
	}
	marks := 0
	if !slices.Equal(rows[0], []string{"Time (s)", "Engine speed (rpm)", "Scan missed before this row", "Link lost before this row"}) {
		t.Fatalf("unexpected columns: %q", rows[0])
	}
	for _, row := range rows[1:] {
		if row[1] != "1000" {
			t.Fatalf("drive contains a reading from replacement ECU: %v", row)
		}
		if row[3] == "1" {
			marks++
		}
	}
	if marks != 1 {
		t.Fatalf("got %d resumed segments inside the recording, want one", marks)
	}
}
