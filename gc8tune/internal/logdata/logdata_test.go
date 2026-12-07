package logdata

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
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
		if k.Key == Lambda {
			if KeyFor(k.Key) != UnspecifiedLambda || KeyFor(k.Name) != DiagnosticLambda {
				t.Fatal("reading an exported or generic lambda heading must not certify a physical sensor")
			}
			continue
		}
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
	if got := l.Get(ControllerLambda); got == nil || !near(got[0], 1.0, 1e-9) || !near(got[2], 0.8, 1e-9) {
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
	if got := l.Get(UnspecifiedLambda); got == nil || got[1] != 0.8 {
		t.Errorf("mapped lambda = %v", got)
	}
	if l.Has(Lambda) {
		t.Error("manual mapping promoted an unverified reading")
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

// Columns whose name sounds like a channel but whose content is a different
// quantity must not reach the analysis under that channel.
func TestLookalikeColumnsAreNotAdopted(t *testing.T) {
	for _, name := range []string{
		"Engine Load (Calculated)", // a percentage in the standard diagnostic list, not g/rev
		"Calculated Load",
		"Knock Correction Advance", // the whole knock-controlled advance
		"Learned Ignition Timing",
		"Ignition Learning",
		"Knock signal switch",
		"Ignition advance multiplier (unverified address)",
	} {
		if got := KeyFor(name); got != "" {
			t.Errorf("KeyFor(%q) = %q; this name must not be taken for a channel", name, got)
		}
	}

	parse := func(csv string) *Log {
		t.Helper()
		l, err := ParseCSV("x.csv", []byte(csv), Options{})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	warned := func(l *Log, part string) bool {
		for _, w := range l.Warnings {
			if strings.Contains(w, part) {
				return true
			}
		}
		return false
	}

	// "Knock correction" as standard loggers report it: positive while the
	// engine is quiet, falling when it knocks. Read as retard it would hide
	// the knock, so it is kept but not used.
	l := parse("Time (s),Engine Speed (rpm),Mass Airflow (g/s),Knock Correction (deg)\r\n" +
		"0,3000,60,8\r\n0.1,3100,62,8\r\n0.2,3200,64,6\r\n0.3,3300,66,4\r\n0.4,3400,68,-1\r\n")
	if l.Get(Knock) != nil {
		t.Error("a knock correction column with positive values was adopted as knock retard")
	}
	if !warned(l, "composite SSM") {
		t.Errorf("no warning explains why the column is not used: %v", l.Warnings)
	}
	kept := false
	for _, c := range l.Channels {
		if c.Name == "Knock Correction" && c.Key == "" && c.Data[0] == 8 {
			kept = true
		}
	}
	if !kept {
		t.Error("the column should stay available under its own name, unchanged")
	}

	// Nonpositive values still cannot identify the signal as feedback retard.
	l = parse("Time (s),Engine Speed (rpm),Knock Correction (deg)\r\n0,3000,0\r\n0.1,3100,-2\r\n0.2,3200,-4\r\n0.3,3300,0\r\n")
	if k := l.Get(Knock); k != nil {
		t.Errorf("an unidentified composite knock signal was adopted as feedback retard: %v", k)
	}
	// A "retard" column written with positive numbers is turned round, not rejected.
	l = parse("Time (s),Engine Speed (rpm),Knock Retard (deg)\r\n0,3000,0\r\n0.1,3100,2\r\n0.2,3200,4\r\n0.3,3300,0\r\n")
	if k := l.Get(Knock); k == nil || k[2] != -4 {
		t.Errorf("positive retard values should become negative, got %v", k)
	}
	// A single stray positive reading in a long log is tolerated.
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm),Feedback Knock Correction (deg)\r\n")
	for i := 0; i < 400; i++ {
		v := "0"
		if i == 200 {
			v = "0.5"
		}
		fmt.Fprintf(&b, "%.1f,3000,%s\r\n", float64(i)*0.1, v)
	}
	if l = parse(b.String()); l.Get(Knock) == nil {
		t.Errorf("one positive reading in 400 should not disqualify the column: %v", l.Warnings)
	}

	// A load column without units that runs to 100 is a percentage.
	l = parse("Time (s),Engine Speed (rpm),Engine Load\r\n0,3000,20\r\n0.1,3100,60\r\n0.2,3200,95\r\n")
	if l.Get(Load) != nil {
		t.Error("a load column with values up to 95 was adopted as g/rev")
	}
	if !warned(l, "do not look like g/rev") {
		t.Errorf("no warning about the load column: %v", l.Warnings)
	}
	// With units it is checked by the units, and plausible g/rev is used.
	l = parse("Time (s),Engine Speed (rpm),Engine Load (%)\r\n0,3000,20\r\n0.1,3100,60\r\n")
	if l.Get(Load) != nil {
		t.Error("a load column in % was adopted as g/rev")
	}
	l = parse("Time (s),Engine Speed (rpm),Engine Load\r\n0,3000,0.6\r\n0.1,3100,1.8\r\n")
	if ld := l.Get(Load); ld == nil || ld[1] != 1.8 {
		t.Errorf("a plausible g/rev column should be used, got %v", ld)
	}
}

// The names the projectLAMBDA logger uses for this car's channels must all be
// recognised without the user mapping anything: its logs are the main input of
// every analysis. The file layout is tested both ways this importer accepts
// (units in the header, units in a row of their own), because no log written
// by that program was available to check the layout against.
func TestVendorLoggerNames(t *testing.T) {
	cols := []struct {
		name, units, key string
		in, want         float64
	}{
		{"Time Stamp", "s", "", 0, 0},
		{"Engine Speed", "rpm", RPM, 3000, 3000},
		{"Engine Load", "g/rev", Load, 1.25, 1.25},
		{"Mass Air Flow", "g/s", MAF, 62.5, 62.5},
		{"Mass Air Flow Voltage", "V", MAFVolts, 2.5, 2.5},
		{"Manifold Absolute Pressure", "kPa", MAP, 150, 150},
		{"Manifold Relative Pressure", "kPa", Boost, 50, 50},
		{"Atmospheric Pressure", "kPa", Baro, 100, 100},
		{"Throttle Position", "%", TPS, 80, 80},
		{"Coolant Temperature", "°C", ECT, 88, 88},
		{"Intake Air Temperature", "°C", IAT, 30, 30},
		{"System Voltage", "V", Battery, 13.9, 13.9},
		{"Vehicle Speed", "km/h", Speed, 90, 90},
		{"Ignition Advance", "°", Ignition, 21, 21},
		{"Ignition Advance - Base", "°BTDC", IgnBase, 23, 23},
		{"Knock Retard", "°", Knock, 2, -2},
		{"Ignition Advance - Fine Learn", "°", FineKnock, -1, -1},
		{"Ignition Advance Multiplier", "", IAM, 1, 1},
		{"Fuel Trim - Short Term", "%", STFT, 3, 3},
		{"Fuel Trim - Long Term", "%", LTFT, -2, -2},
		{"Oxygen Sensor Voltage - Front", "mV", O2Front, 800, 0.8},
		{"Injector Pulse Width", "ms", InjPW, 9.5, 9.5},
		{"Wastegate Duty Cycle", "%", WGDuty, 45, 45},
		{"Wastegate Duty Cycle - Max", "%", WGMaxDuty, 60, 60},
		{"Wastegate Duty Integral", "%", WGIntegral, 5, 5},
		{"Boost Target", "kPa", BoostTarget, 180, 180},
		{"Power Mode - Fuel Ratio Target", "λ", LambdaTarget, 0.78, 0.78},
		{"Innovate Lambda Ratio 1", "λ", ControllerLambda, 0.8, 0.8},
		{"Idle Duty Cycle", "%", IdleDuty, 30, 30},
		{"Idle Switch", "", IdleSwitch, 0, 0},
		{"Neutral Switch", "", NeutralSw, 0, 0},
		{"Knock Cumulative Noise - Bank 1", "", KnockLevel, 12, 12},
	}
	build := func(unitRow bool) string {
		var head, units, row []string
		for _, c := range cols {
			h := c.name
			if !unitRow && c.units != "" {
				h += " (" + c.units + ")"
			}
			head = append(head, h)
			units = append(units, c.units)
			row = append(row, strconv.FormatFloat(c.in, 'f', -1, 64))
		}
		var b strings.Builder
		b.WriteString(strings.Join(head, ",") + "\n")
		if unitRow {
			b.WriteString(strings.Join(units, ",") + "\n")
		}
		for i := 0; i < 4; i++ {
			row[0] = strconv.FormatFloat(float64(i)*0.05, 'f', 2, 64)
			b.WriteString(strings.Join(row, ",") + "\n")
		}
		return b.String()
	}
	for _, unitRow := range []bool{false, true} {
		l, err := ParseCSV("tuner_log_26-07-04_1530.csv", []byte(build(unitRow)), Options{})
		if err != nil {
			t.Fatalf("units in a row of their own = %v: %v", unitRow, err)
		}
		if l.Len() != 4 || !near(l.Time[3], 0.15, 1e-9) {
			t.Errorf("units row %v: time = %v", unitRow, l.Time)
		}
		for _, c := range cols[1:] {
			got := l.Get(c.key)
			if got == nil {
				t.Errorf("units row %v: %q was not recognised as %s", unitRow, c.name, c.key)
				continue
			}
			if !near(got[1], c.want, 1e-9) {
				t.Errorf("units row %v: %q = %v, want %v", unitRow, c.name, got[1], c.want)
			}
			if ch := l.Channel(c.key); ch == nil || ch.Name != c.name {
				t.Errorf("units row %v: %s was taken from %q, want %q", unitRow, c.key, ch.Name, c.name)
			}
		}
		for _, w := range l.Warnings {
			t.Logf("units row %v: note: %s", unitRow, w)
		}
	}
	// The wideband names of the other supported controllers.
	for _, n := range []string{"AEM Lambda Ratio", "AEM Lambda Ratio (Lambda Mode)", "PLX Lambda Ratio", "ZT-2 Lambda Ratio"} {
		if KeyFor(n) != ControllerLambda {
			t.Errorf("%q is not recognised as a wideband reading", n)
		}
	}
	if KeyFor("Air/Fuel Sensor #1") != FrontLambda {
		t.Error("front sensor lost its distinct attribution")
	}
	// Further sensors of one controller are not silently taken as the first.
	if k := KeyFor("Innovate Lambda Ratio 2"); k != "" {
		t.Errorf("a second wideband sensor was adopted as %s", k)
	}
}

// A line directly under the header that is not a units row (blank, a
// comment, a stray word, a units row that is too short) must not be read as
// one; such files once made the importer fail outright.
func TestLinesUnderTheHeader(t *testing.T) {
	cases := []struct {
		name, src string
		rows      int
		warn      bool
		rpmUnits  string
	}{
		{"blank line", "Time (s),RPM,Load\n\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, false, ""},
		{"comment", "Time (s),RPM,Load\n# recorded today\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, false, ""},
		{"stray word", "Time (s),RPM,Load\nx\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, true, ""},
		{"short units row", "Time (s),RPM,Load\ns,rpm\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, true, ""},
		{"units row", "Time (s),RPM,Load\ns,rpm,g/rev\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, false, "rpm"},
		{"units row with a trailing comma", "Time (s),RPM,Load\ns,rpm,g/rev,\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, false, "rpm"},
		{"trailing comma in the header only", "Time (s),RPM,Load,\n0.0,1000,0.5\n0.1,1100,0.6\n", 2, false, ""},
		{"trailing comma in the rows only", "Time (s),RPM,Load\n0.0,1000,0.5,\n0.1,1100,0.6,\n", 2, false, ""},
		{"trailing comma everywhere", "Time (s),RPM,Load,\n0.0,1000,0.5,\n0.1,1100,0.6,\n", 2, false, ""},
		{"last value empty", "Time (s),RPM,Load\n0.0,1000,\n0.1,1100,0.6\n", 2, false, ""},
		{"header is the last line but one", "Time (s),RPM,Load\n0.0,1000,0.5\n", 1, false, ""},
	}
	for _, c := range cases {
		l, err := ParseCSV("x.csv", []byte(c.src), Options{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if l.Len() != c.rows {
			t.Errorf("%s: %d rows, want %d", c.name, l.Len(), c.rows)
		}
		if (len(l.Warnings) > 0) != c.warn {
			t.Errorf("%s: warnings = %v, want warning: %v", c.name, l.Warnings, c.warn)
		}
		rpm := l.Get(RPM)
		if len(rpm) != c.rows || rpm[0] != 1000 {
			t.Errorf("%s: rpm = %v", c.name, rpm)
		}
		if len(l.Channels) < 2 {
			t.Errorf("%s: %d channels", c.name, len(l.Channels))
			continue
		}
		for _, ch := range l.Channels {
			if ch.Key == RPM && ch.SrcUnits != c.rpmUnits {
				t.Errorf("%s: rpm units read as %q, want %q", c.name, ch.SrcUnits, c.rpmUnits)
			}
			if ch.Name == "" {
				t.Errorf("%s: a column without a name was kept", c.name)
			}
		}
	}
	// The time column is still found, and clock times still read, when only
	// that column is kept as text.
	l, err := ParseCSV("c.csv", []byte("Time (s),RPM\n\n12:00:00.0,1000\n12:00:00.5,1100\n12:00:01.0,1200\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 3 || !near(l.Time[2], 1.0, 1e-9) {
		t.Errorf("clock times: %v", l.Time)
	}
}

// Whatever bytes a file holds, reading it must end in a log or an error.
func FuzzParseCSV(f *testing.F) {
	for _, s := range []string{
		"Time (s),RPM,Load\n0.0,1000,0.5\n0.1,1100,0.6\n",
		"Time (s),RPM,Load\n\n0.0,1000,0.5\n",
		"Time (ms);Engine Speed (rpm)\n0;1000\n100;1100\n",
		"a\tb\n1\t2\n",
		"Time (s),\"Knock, Feedback\"\ns,°\n0,0\n1,-1.4\n",
		"Time (s),RPM\n12:00:00,1\n11:59:59,2\n",
		",,\n,,\n1,2,3\n",
		"\"\n\"\"\n1,2\n",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := ParseCSV("f.csv", data, Options{})
		if err != nil {
			return
		}
		n := l.Len()
		if len(l.Gap) != n {
			t.Fatalf("gap flags %d, samples %d", len(l.Gap), n)
		}
		for _, c := range l.Channels {
			if len(c.Data) != n {
				t.Fatalf("channel %q has %d values, log has %d samples", c.Name, len(c.Data), n)
			}
		}
		for i := 1; i < n; i++ {
			if l.Time[i] < l.Time[i-1] {
				t.Fatalf("time goes backwards at sample %d", i)
			}
		}
	})
}
