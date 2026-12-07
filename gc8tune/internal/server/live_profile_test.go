package server

import (
	"bytes"
	"encoding/csv"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// This port identifies a different ECU on each connection. The plan and the
// file must follow this reply even when the user reconnects to the same COM port.
func TestAllSupportedUsesThisECUAndRecordsItsChannels(t *testing.T) {
	next := make(chan *ssm.SimECU, 1)
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) { return <-next, nil }
	})
	for _, tc := range []struct {
		profile string
		thin    bool
	}{{"all-supported", false}, {"all-supported", true}, {"", false}} {
		ecu := ssm.NewSimECU()
		if tc.thin {
			ecu.Caps = make([]byte, 32)
			ecu.Caps[0], ecu.Caps[2] = 1, 0x80 // RPM, battery voltage
		}
		readings := map[string]float64{
			"rpm": 3200, "batt": 12, "lambda": .875, "knock": -2, "sw_o2_rich": 1,
			"idle_steps": 77, "radiator_fan_1": 1, "radiator_fan_2": 0,
			"ignition_switch": 1, "blower_fan_switch": 0, "camshaft_signal": 0,
			"crankshaft_signal": 1, "intercooler_washer_relay": 0, "fuel_pump_relay": 1,
		}
		for id, value := range readings {
			p, ok := ssm.ParamByID(id)
			if !ok {
				t.Fatalf("missing fixture channel %s", id)
			}
			ssm.Encode(ecu.Mem, p, value)
		}
		var wantIDs, wantHeader []string
		var wantParams []ssm.Param
		wantHeader = append(wantHeader, "Time (s)")
		info := ssm.ECUInfo{Caps: ecu.Caps}
		for _, p := range ssm.Params {
			if !info.Supports(p.CapByte, p.CapBit) || (tc.profile == "" && !p.Core) {
				continue
			}
			wantIDs = append(wantIDs, p.ID)
			wantParams = append(wantParams, p)
			name := p.Name
			if channel, ok := logdata.InfoFor(p.Key); ok {
				name = channel.Name
			}
			if p.Units != "" {
				name += " (" + p.Units + ")"
			}
			wantHeader = append(wantHeader, name)
		}
		wantHeader = append(wantHeader, logdata.MissedScanColumn)
		next <- ecu
		request := map[string]any{"port": "COM7"}
		if tc.profile != "" {
			request["profile"] = tc.profile
			request["recordOnConnect"] = true
		}
		a.must("POST", "/api/live/connect", request, nil)
		waitForPolls(t, a, 2)
		var status liveStatus
		a.must("GET", "/api/live/status", nil, &status)
		var ids []string
		for _, p := range status.Params {
			ids = append(ids, p.ID)
		}
		if !slices.Equal(ids, wantIDs) || status.Profile != tc.profile || len(status.Omitted) > 0 {
			t.Fatalf("profile %q, thin %v: status profile %q, channels %v, omitted %v; want %v", tc.profile, tc.thin, status.Profile, ids, status.Omitted, wantIDs)
		}
		plan, err := ssm.NewPlan(wantParams)
		if err != nil {
			t.Fatal(err)
		}
		if status.RequestsPerPoll != plan.Requests() || status.LastPollMS <= 0 {
			t.Fatalf("profile %q, thin %v: got %d requests per poll and %.3f ms; want %d requests and measured time", tc.profile, tc.thin, status.RequestsPerPoll, status.LastPollMS, plan.Requests())
		}
		if tc.profile == "" {
			if status.Recording {
				t.Fatal("reconnecting without recordOnConnect started a recording")
			}
			a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
		} else if !status.Recording || status.RecSamples != status.Polls || status.LastRecording != nil {
			t.Fatalf("record-on-connect missed a scan or carried an earlier outcome: %+v", status)
		}
		waitForPolls(t, a, 3)
		var recording recordResult
		a.must("POST", "/api/live/record", map[string]any{"on": false}, &recording)
		if tc.profile != "" {
			waitForPolls(t, a, 1)
			var monitor liveStatus
			a.must("GET", "/api/live/status", nil, &monitor)
			if monitor.Recording || monitor.LastRecording == nil || monitor.LastRecording.Saved != recording.Saved {
				t.Fatalf("manual Stop did not leave the link monitoring: %+v", monitor)
			}
		}
		data, err := os.ReadFile(recording.Saved)
		if err != nil {
			t.Fatal(err)
		}
		reader := csv.NewReader(bytes.NewReader(data))
		reader.Comment = '#'
		rows, err := reader.ReadAll()
		if err != nil || len(rows) < 4 || !slices.Equal(rows[0], wantHeader) {
			t.Fatalf("profile %q, thin %v: expected %v and at least 3 readings, got %v (%v)", tc.profile, tc.thin, wantHeader, rows, err)
		}
		for id, value := range readings {
			if col := slices.Index(ids, id); col >= 0 {
				for _, row := range rows[1:] {
					v, err := strconv.ParseFloat(row[col+1], 64)
					if err != nil || v != value {
						t.Fatalf("%s: recorded %q; want %g", id, row[col+1], value)
					}
				}
			}
		}
		l, err := logdata.ParseCSV("recorded.csv", data, logdata.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !l.SSMRecording || l.Len() != len(rows)-1 || l.Has(logdata.Knock) || l.Has(logdata.Lambda) || l.Has(logdata.IAM) || l.Has(logdata.DiagnosticLambda) != slices.Contains(ids, "lambda") {
			t.Fatalf("profile %q, thin %v: diagnostic provenance or readings changed on reimport", tc.profile, tc.thin)
		}
		t.Logf("profile %q, thin %v: %d columns, %d requests per poll, %d rows reimported", tc.profile, tc.thin, len(ids), status.RequestsPerPoll, l.Len())
	}
	// Identifying a fourth ECU that announces no supported channels must
	// clear the previous plan and finish without polling any addresses.
	empty := ssm.NewSimECU()
	empty.Caps = nil
	next <- empty
	previous := a.sv.live.status().LastRecording
	a.must("POST", "/api/live/connect", map[string]any{"port": "COM7", "profile": "all-supported", "recordOnConnect": true}, nil)
	st := waitLink(t, a, "empty ECU capability reply", func(st linkStatus) bool { return st.State == "off" && st.Error != "" })
	if len(st.Params) != 0 || st.Polls != 0 || !strings.Contains(st.Error, "did not advertise") {
		t.Fatalf("empty capability reply: %+v", st)
	}
	var failed liveStatus
	a.must("GET", "/api/live/status", nil, &failed)
	if failed.Recording || previous == nil || failed.LastRecording == nil || *failed.LastRecording != *previous {
		t.Fatalf("an unusable plan changed the recording outcome: %+v", failed)
	}
	// Manual selection can still opt into the separate display-only IAM
	// definition. The Live status retains its unverified label and empty key.
	next <- ssm.NewSimECU()
	a.must("POST", "/api/live/connect", map[string]any{
		"port": "COM7", "params": []string{"rpm", "iam"}, "unverified": true,
	}, nil)
	waitForPolls(t, a, 2)
	var manual liveStatus
	a.must("GET", "/api/live/status", nil, &manual)
	if manual.Profile != "" || len(manual.Params) != 2 || manual.Params[0].ID != "rpm" ||
		manual.Params[1].ID != "iam" || !manual.Params[1].Unverified || manual.Params[1].Key != "" {
		t.Fatalf("custom selection lost its separate optional diagnostic channel: %+v", manual)
	}
}

func TestInvalidLiveProfilesPreserveTheRunningRecording(t *testing.T) {
	a := newAppWithCar(t)
	connectAndWait(t, a, testCarPort)
	a.must("POST", "/api/live/record", map[string]any{"on": true}, nil)
	waitForPolls(t, a, 2)
	for _, tc := range []struct {
		body   map[string]any
		reason string
	}{
		{map[string]any{"profile": "typo"}, "unknown"},
		{map[string]any{"profile": "all-supported", "params": []string{"rpm"}}, "params"},
		{map[string]any{"profile": "all-supported", "params": []string{}}, "params"},
		{map[string]any{"profile": "all-supported", "unverified": true}, "unverified"},
	} {
		tc.body["port"] = "COM8"
		code, msg := a.errorOf("POST", "/api/live/connect", tc.body)
		if code != 422 || !strings.Contains(strings.ToLower(msg), tc.reason) {
			t.Fatalf("%v: got HTTP %d %q, want rejection naming %q", tc.body, code, msg, tc.reason)
		}
		var status liveStatus
		a.must("GET", "/api/live/status", nil, &status)
		if status.State != "on" || status.Port != testCarPort || !status.Recording || status.RecSamples < 2 {
			t.Fatalf("invalid request disturbed running recording: %+v", status)
		}
	}
}

func TestExplicitSwitchRecordingKeepsOnlyAdvertisedBits(t *testing.T) {
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) {
			ecu := ssm.NewSimECU()
			ecu.Caps = make([]byte, 16)
			ecu.Caps[12], ecu.Caps[14], ecu.Caps[15] = 0x08, 0x50, 0x08
			// The unadvertised crank and washer bits are both set in the bytes returned.
			ecu.Mem[0x62], ecu.Mem[0x64], ecu.Mem[0x65] = 0x08, 0x90, 0x04
			return ecu, nil
		}
	})
	requested := []string{"fuel_pump_relay", "intercooler_washer_relay", "ignition_switch", "crankshaft_signal", "camshaft_signal", "blower_fan_switch"}
	connectFor(t, a, map[string]any{"port": testCarPort, "params": requested, "recordOnConnect": true})
	var status liveStatus
	a.must("GET", "/api/live/status", nil, &status)
	wantRecorded := []string{"ignition_switch", "blower_fan_switch", "camshaft_signal", "fuel_pump_relay"}
	var ids, omitted []string
	for _, p := range status.Params {
		if !p.Switch || p.Key != "" || p.Units != "" || p.Core || p.Unverified {
			t.Fatalf("expected an optional binary diagnostic: %+v", p)
		}
		ids = append(ids, p.ID)
	}
	for _, p := range status.Omitted {
		omitted = append(omitted, p.ID)
	}
	if !slices.Equal(ids, wantRecorded) || !slices.Equal(omitted, []string{"intercooler_washer_relay", "crankshaft_signal"}) {
		t.Fatalf("active %v, omitted %v", ids, omitted)
	}
	details, rows := downloadedDrive(t, a, endDetailDrive(t, a))
	if !slices.Equal(details.Requested, requested) || !slices.Equal(details.Recorded, wantRecorded) {
		t.Fatalf("requested %v, recorded %v", details.Requested, details.Recorded)
	}
	wantHeaders := []string{"Time (s)", "Ignition switch", "Blower fan switch", "Camshaft position signal", "Fuel pump relay", logdata.MissedScanColumn}
	if !slices.Equal(rows[0], wantHeaders) {
		t.Fatalf("saved headings %v, want %v", rows[0], wantHeaders)
	}
	for _, row := range rows[1:] {
		if !slices.Equal(row[1:], []string{"1", "1", "0", "0", "0"}) {
			t.Fatalf("incorrect switch states or scan marker: %q", row)
		}
	}
}
