package logdata

import (
	"bytes"
	"math"
	"strings"
	"testing"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestNormalizeAndAliases(t *testing.T) {
	cases := map[string]string{
		"Engine Speed":                   RPM,
		"engine speed":                   RPM,
		"A/F Correction #1":              STFT,
		"A/F Learning #1":                LTFT,
		"Mass Airflow Sensor Voltage":    MAFVolts,
		"Feedback Knock Correction":      Knock,
		"Fine Learning Knock Correction": FineKnock,
		"IAM":                            IAM,
		"Primary Wastegate Duty Cycle":   WGDuty,
		"Something Unknown":              "",
		"A/F Correction #2":              "",
	}
	for name, want := range cases {
		if got := KeyFor(name); got != want {
			t.Errorf("KeyFor(%q) = %q, want %q", name, got, want)
		}
	}
	for _, k := range Known {
		if KeyFor(k.Name) != k.Key {
			t.Errorf("display name %q does not map back to %q", k.Name, k.Key)
		}
		if KeyFor(k.Key) != k.Key {
			t.Errorf("key %q does not map to itself", k.Key)
		}
	}
}

func TestSplitHeader(t *testing.T) {
	cases := []struct{ in, name, units string }{
		{"Engine Speed (rpm)", "Engine Speed", "rpm"},
		{"A/F Correction #1 (%)", "A/F Correction #1", "%"},
		{"Manifold Relative Pressure (Corrected) (psi)", "Manifold Relative Pressure (Corrected)", "psi"},
		{"Manifold Relative Pressure (Corrected)", "Manifold Relative Pressure (Corrected)", ""},
		{"Coolant Temp [°C]", "Coolant Temp", "°C"},
		{`"Throttle (%)"`, "Throttle", "%"},
		{"Lambda", "Lambda", ""},
	}
	for _, c := range cases {
		n, u := splitHeader(c.in)
		if n != c.name || u != c.units {
			t.Errorf("splitHeader(%q) = %q, %q; want %q, %q", c.in, n, u, c.name, c.units)
		}
	}
}

const sample = "Time (msec),Engine Speed (rpm),Mass Airflow (g/s),A/F Correction #1 (%),A/F Learning #1 (%),Manifold Relative Pressure (psi),Coolant Temperature (F),Wideband AFR,Knock Retard (deg),Mystery\r\n" +
	"0,2000,20.0,1.5,-2.0,0,194,14.7,0,7\r\n" +
	"100,2100,21.0,1.0,-2.0,1,194,14.7,0,8\r\n" +
	"200,2200,22.0,0.5,-2.0,2,194,11.76,2,9\r\n"

func TestParseCSVConversions(t *testing.T) {
	l, err := ParseCSV("x.csv", []byte(sample), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 3 {
		t.Fatalf("rows = %d", l.Len())
	}
	if !near(l.Time[2], 0.2, 1e-9) {
		t.Errorf("time not converted from ms: %v", l.Time)
	}
	if got := l.Get(RPM); got == nil || got[1] != 2100 {
		t.Errorf("rpm = %v", got)
	}
	if got := l.Get(Boost); got == nil || !near(got[2], 2*6.894757, 1e-6) {
		t.Errorf("boost psi→kPa = %v", got)
	}
	if got := l.Get(MAP); got == nil || !near(got[0], StandardBaro, 1e-9) || !l.Channel(MAP).Derived {
		t.Errorf("derived MAP = %v", got)
	}
	if got := l.Get(ECT); got == nil || !near(got[0], 90, 1e-9) {
		t.Errorf("ect °F→°C = %v", got)
	}
	if got := l.Get(Lambda); got == nil || !near(got[0], 1.0, 1e-9) || !near(got[2], 0.8, 1e-9) {
		t.Errorf("lambda from AFR = %v", got)
	}
	if got := l.Get(Knock); got == nil || got[2] != -2 {
		t.Errorf("knock retard sign = %v", got)
	}
	if got := l.Get(Load); got == nil || !near(got[0], 20.0*60/2000, 1e-9) {
		t.Errorf("derived load = %v", got)
	}
	// Unknown columns are kept unchanged.
	var mystery *Channel
	for _, c := range l.Channels {
		if c.Name == "Mystery" {
			mystery = c
		}
	}
	if mystery == nil || mystery.Key != "" || mystery.Data[2] != 9 {
		t.Errorf("unknown column not preserved: %+v", mystery)
	}
}

func TestParseCSVVariants(t *testing.T) {
	// Semicolon delimiter with decimal commas, a units row, comments, clock time.
	in := "# logger v1\n" +
		"Time;RPM;Throttle;Battery Voltage\n" +
		"hh:mm:ss;rpm;%;V\n" +
		"12:00:00,000;800;0,0;13,9\n" +
		"12:00:00,500;850;1,5;13,8\n" +
		"12:00:01,000;900;3,0;13,8\n"
	l, err := ParseCSV("y.csv", []byte(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 3 || !near(l.Time[2], 1.0, 1e-9) {
		t.Fatalf("time = %v", l.Time)
	}
	if got := l.Get(TPS); got == nil || !near(got[1], 1.5, 1e-9) {
		t.Errorf("tps = %v", got)
	}
	if got := l.Get(Battery); got == nil || !near(got[0], 13.9, 1e-9) {
		t.Errorf("battery = %v", got)
	}
}

func TestParseCSVTimeHandling(t *testing.T) {
	// No units on time: 100-unit steps must be milliseconds.
	in := "Time,RPM\n0,1000\n100,1000\n200,1000\n"
	l, err := ParseCSV("a.csv", []byte(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !near(l.Time[2], 0.2, 1e-9) {
		t.Errorf("time = %v", l.Time)
	}
	// Seconds stay seconds.
	in = "Time,RPM\n0.0,1000\n0.1,1000\n0.2,1000\n"
	l, _ = ParseCSV("b.csv", []byte(in), Options{})
	if !near(l.Time[2], 0.2, 1e-9) {
		t.Errorf("time = %v", l.Time)
	}
	// A restart is joined and marked as a gap.
	in = "Time (s),RPM\n0.0,1000\n0.1,1000\n0.2,1000\n0.0,2000\n0.1,2000\n"
	l, _ = ParseCSV("c.csv", []byte(in), Options{})
	for i := 1; i < l.Len(); i++ {
		if l.Time[i] < l.Time[i-1] {
			t.Fatalf("time decreases: %v", l.Time)
		}
	}
	if !l.Gap[3] || l.Gap[1] || l.Gap[4] {
		t.Errorf("gap = %v", l.Gap)
	}
	if len(l.Warnings) == 0 {
		t.Error("expected a warning about the restart")
	}
	// No time column at all.
	in = "RPM,Throttle\n1000,1\n1000,2\n"
	l, _ = ParseCSV("d.csv", []byte(in), Options{})
	if !near(l.Time[1], 0.1, 1e-9) || len(l.Warnings) == 0 {
		t.Errorf("synthetic time = %v, warnings = %v", l.Time, l.Warnings)
	}
}

func TestParseCSVRejectsAndWarns(t *testing.T) {
	if _, err := ParseCSV("e.csv", []byte("just some text\nmore text\n"), Options{}); err == nil {
		t.Error("expected an error for a file with no data")
	}
	if _, err := ParseCSV("f.csv", []byte("Time,RPM\n"), Options{}); err == nil {
		t.Error("expected an error for a header without rows")
	}
	// Unknown units for a known channel: kept but not used.
	l, err := ParseCSV("g.csv", []byte("Time (s),Engine Speed (furlongs)\n0,1\n1,2\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Has(RPM) {
		// "furlongs" is not a known unit, so the header is one name and does
		// not match the alias; either way it must not be used as rpm.
		t.Error("column with unknown units used as rpm")
	}
	l, err = ParseCSV("h.csv", []byte("Time (s),Engine Speed (V)\n0,1\n1,2\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Has(RPM) || len(l.Warnings) == 0 {
		t.Errorf("column with wrong units used as rpm; warnings = %v", l.Warnings)
	}
	// Ragged rows are skipped with a warning.
	l, _ = ParseCSV("i.csv", []byte("Time (s),RPM\n0,1000\n1\n2,1200\n"), Options{})
	if l.Len() != 2 || len(l.Warnings) == 0 {
		t.Errorf("rows = %d, warnings = %v", l.Len(), l.Warnings)
	}
	// Duplicate channels: first wins.
	l, _ = ParseCSV("j.csv", []byte("Time (s),RPM,Engine Speed\n0,1000,1\n1,1100,2\n"), Options{})
	if got := l.Get(RPM); got[0] != 1000 || len(l.Warnings) == 0 {
		t.Errorf("duplicate handling: %v, %v", got, l.Warnings)
	}
}

func TestMappingOverride(t *testing.T) {
	in := "Time (s),My Sensor,RPM\n0,0.9,1000\n1,0.8,1000\n"
	l, err := ParseCSV("k.csv", []byte(in), Options{Mapping: map[string]string{Normalize("My Sensor"): Lambda, Normalize("RPM"): "-"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Get(Lambda); got == nil || got[1] != 0.8 {
		t.Errorf("mapped lambda = %v", got)
	}
	if l.Has(RPM) {
		t.Error("rpm should have been unmapped")
	}
}

func TestIAMScale(t *testing.T) {
	l, _ := ParseCSV("m.csv", []byte("Time (s),IAM\n0,16\n1,8\n"), Options{})
	if got := l.Get(IAM); !near(got[0], 1, 1e-9) || !near(got[1], 0.5, 1e-9) {
		t.Errorf("iam = %v", got)
	}
	l, _ = ParseCSV("n.csv", []byte("Time (s),IAM\n0,1.0\n1,0.5\n"), Options{})
	if got := l.Get(IAM); !near(got[0], 1, 1e-9) || !near(got[1], 0.5, 1e-9) {
		t.Errorf("iam = %v", got)
	}
}

func TestRateAndShift(t *testing.T) {
	in := "Time (s),RPM\n0,1000\n1,1100\n2,1300\n3,1300\n100,5000\n101,5200\n"
	l, _ := ParseCSV("r.csv", []byte(in), Options{})
	if !l.Gap[4] {
		t.Fatalf("expected a gap at the long pause: %v", l.Gap)
	}
	r := l.Rate(RPM)
	if !near(r[0], 100, 1e-9) || !near(r[1], 150, 1e-9) || !near(r[3], 0, 1e-9) || !near(r[4], 200, 1e-9) {
		t.Errorf("rate = %v", r)
	}
	s := l.Shifted(RPM, 0.5)
	if !near(s[0], 1050, 1e-9) || !near(s[1], 1200, 1e-9) || !math.IsNaN(s[3]) || !near(s[4], 5100, 1e-9) || !math.IsNaN(s[5]) {
		t.Errorf("shifted = %v", s)
	}
	if got := l.Shifted(RPM, 0); got[2] != 1300 {
		t.Errorf("zero shift = %v", got)
	}
}

func TestWriteCSVRoundTrip(t *testing.T) {
	l, err := ParseCSV("x.csv", []byte(sample), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, l); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(buf.String(), "Time (s),Engine speed (rpm),") {
		t.Errorf("header = %q", strings.SplitN(buf.String(), "\r\n", 2)[0])
	}
	l2, err := ParseCSV("x2.csv", buf.Bytes(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range l.Keys() {
		a, b := l.Get(k), l2.Get(k)
		if b == nil {
			t.Errorf("channel %s lost in round trip", k)
			continue
		}
		for i := range a {
			if !near(a[i], b[i], 1e-9) {
				t.Errorf("channel %s sample %d: %v != %v", k, i, a[i], b[i])
			}
		}
	}
	if len(l2.Warnings) != 0 {
		t.Errorf("round trip warnings: %v", l2.Warnings)
	}
}
