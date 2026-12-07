package ssm

import (
	"bytes"
	"slices"
	"testing"

	"gc8tune/internal/logdata"
)

func TestOptionalAccessoryCapabilities(t *testing.T) {
	cases := []struct {
		id      string
		capByte int
		mask    byte
	}{
		{"idle_steps", 6, 0x08},
		{"purge_duty", 5, 0x02},
		{"alternator_duty", 6, 0x02},
		{"fuel_pump_duty", 6, 0x01},
		{"radiator_fan_1", 16, 0x20},
		{"radiator_fan_2", 16, 0x10},
		{"ignition_switch", 13, 0x08},
		{"blower_fan_switch", 15, 0x10},
		{"camshaft_signal", 15, 0x40},
		{"crankshaft_signal", 15, 0x80},
		{"intercooler_washer_relay", 16, 0x04},
		{"fuel_pump_relay", 16, 0x08},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			p, ok := ParamByID(tc.id)
			if !ok || p.Key != "" || p.Core || p.Unverified {
				t.Fatalf("expected an optional standard display channel, got %+v, found %v", p, ok)
			}
			caps := make([]byte, 16)
			info := &ECUInfo{Caps: caps}
			caps[tc.capByte-1] = tc.mask
			hasID := func(p Param) bool { return p.ID == tc.id }
			if !slices.ContainsFunc(Available(info, false), hasID) {
				t.Fatal("channel missing with its capability set")
			}
			caps[tc.capByte-1] = ^tc.mask
			if slices.ContainsFunc(Available(info, true), hasID) {
				t.Fatal("an unrelated capability or the unverified option enabled the channel")
			}
			if slices.ContainsFunc(Available(&ECUInfo{}, false), hasID) {
				t.Fatal("short identification advertised this channel")
			}
		})
	}
}

func TestOptionalAccessoryPollAndSharedRelayBits(t *testing.T) {
	ids := []string{"idle_steps", "purge_duty", "alternator_duty", "fuel_pump_duty", "radiator_fan_1", "radiator_fan_2"}
	var ps []Param
	for _, id := range ids {
		p, ok := ParamByID(id)
		if !ok {
			t.Fatalf("missing %s", id)
		}
		ps = append(ps, p)
	}
	plan, err := NewPlan(ps)
	if err != nil || plan.Bytes() != 5 {
		t.Fatalf("expected four analog bytes and one shared relay byte, got plan %+v, err %v", plan, err)
	}
	device := NewSimECU()
	client := client(device)
	for _, tc := range []struct {
		name string
		raw  [5]byte
		want []float64
	}{
		{"zero", [5]byte{0, 0, 0, 0, 0}, []float64{0, 0, 0, 0, 0, 0}},
		{"first relay and unrelated bits", [5]byte{44, 51, 50, 204, 0xef}, []float64{44, 20, 50, 80, 1, 0}},
		{"second relay", [5]byte{0, 0, 0, 0, 0x10}, []float64{0, 0, 0, 0, 0, 1}},
		{"full scale", [5]byte{255, 255, 100, 255, 0x30}, []float64{255, 100, 100, 100, 1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, addr := range []uint32{0x38, 0x32, 0x3a, 0x3b, 0x65} {
				device.Mem[addr] = tc.raw[i]
			}
			got, err := client.Poll(plan)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("Poll = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestSampledStatusFlagsReadIndependentBits(t *testing.T) {
	// Include neighboring, already supported switches at 0x62 and 0x65.
	cases := []struct {
		id   string
		addr uint32
		mask byte
	}{
		{"ignition_switch", 0x62, 0x08}, {"sw_idle", 0x62, 0x40},
		{"blower_fan_switch", 0x64, 0x10}, {"camshaft_signal", 0x64, 0x40}, {"crankshaft_signal", 0x64, 0x80},
		{"intercooler_washer_relay", 0x65, 0x04}, {"fuel_pump_relay", 0x65, 0x08}, {"radiator_fan_2", 0x65, 0x10},
	}
	var params []Param
	for _, tc := range cases {
		p, ok := ParamByID(tc.id)
		if !ok {
			t.Fatal(tc.id)
		}
		params = append(params, p)
	}
	plan, err := NewPlan(params)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Bytes() != 3 || plan.Requests() != 1 {
		t.Fatalf("shared switch bytes need one three-address request: %+v", plan)
	}
	device := NewSimECU()
	c := client(device)
	for i, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			device.Mem[tc.addr] = tc.mask
			defer delete(device.Mem, tc.addr)
			got, err := c.Poll(plan)
			want := make([]float64, len(cases))
			want[i] = 1
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("poll with %s alone set = %v, %v; want %v", tc.id, got, err, want)
			}
		})
	}
}

func TestOptionalAccessoryCSVStaysDiagnostic(t *testing.T) {
	recording := &logdata.Log{SSMRecording: true, Time: []float64{0, 0.1}, Gap: []bool{false, false}}
	channels := []struct{ id, name string }{
		{"idle_steps", "Idle speed control valve step count"}, {"purge_duty", "Canister purge valve duty"},
		{"alternator_duty", "Alternator duty"}, {"fuel_pump_duty", "Fuel pump duty"},
		{"radiator_fan_1", "Radiator fan relay #1"}, {"radiator_fan_2", "Radiator fan relay #2"},
		{"ignition_switch", "Ignition switch"}, {"blower_fan_switch", "Blower fan switch"},
		{"camshaft_signal", "Camshaft position signal"}, {"crankshaft_signal", "Crankshaft position signal"},
		{"intercooler_washer_relay", "Intercooler auto washer relay"}, {"fuel_pump_relay", "Fuel pump relay"},
	}
	for _, tc := range channels {
		p, ok := ParamByID(tc.id)
		if !ok || p.Name != tc.name || (p.Bit != 0 && p.Units != "") {
			t.Fatalf("wrong physical column for %s: %+v", tc.id, p)
		}
		recording.Add(&logdata.Channel{Name: p.Name, Units: p.Units, SrcUnits: p.Units, Data: []float64{0, 1}})
	}
	var out bytes.Buffer
	if err := logdata.WriteCSV(&out, recording); err != nil {
		t.Fatal(err)
	}
	got, err := logdata.ParseCSV("diagnostics.csv", out.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Channels) != len(channels) || len(got.Keys()) != 0 {
		t.Fatalf("reimported %d diagnostic channels, canonical keys %v", len(got.Channels), got.Keys())
	}
	for i, ch := range got.Channels {
		original := recording.Channels[i]
		if ch.Name != original.Name || ch.Units != original.Units || !slices.Equal(ch.Data, original.Data) {
			t.Errorf("diagnostic channel %s changed on CSV reimport: %+v", original.Name, ch)
		}
	}
}
