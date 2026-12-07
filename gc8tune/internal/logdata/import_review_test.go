package logdata

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// Tests for what the second review found in the log import: a time column
// the importer could not read made every row the start of a recording,
// without a word; a unit could say gauge pressure and be converted as
// absolute; an unknown unit in a units row was dropped; "(degrees)" lost the
// column; millivolts without a unit were read as volts; and a knock column
// that is above zero for the seconds of one pull in a long drive passed as
// knock retard.

func mustParse(t *testing.T, csv string) *Log {
	t.Helper()
	l, err := ParseCSV("test.csv", []byte(csv), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func hasWarning(l *Log, part string) bool {
	for _, w := range l.Warnings {
		if strings.Contains(w, part) {
			return true
		}
	}
	return false
}

func gaps(l *Log) (n int) {
	for _, g := range l.Gap {
		if g {
			n++
		}
	}
	return
}

func TestParseClockForms(t *testing.T) {
	const at = 15*3600 + 30*60 + 20
	for _, tc := range []struct {
		in   string
		want float64
	}{
		{"15:30:20", at},
		{"15:30:20.1", at + 0.1},
		{"15:30:20,5", at + 0.5},
		{"2026-07-04 15:30:20.1", at + 0.1},
		{"2026-07-04T15:30:20.1", at + 0.1},
		{"2026-07-04T15:30:20.1Z", at + 0.1},
		{"2026-07-04T15:30:20.1+02:00", at + 0.1},
		{"2026-07-04T15:30:20-0500", at},
		{"15:30:20+02", at},
		{"7/4/2026 3:30:20.1 PM", at + 0.1},
		{"3:30:20 pm", at},
		{"3:30 PM", 15*3600 + 30*60},
		{"12:00:05 AM", 5},
		{"12:00:05 PM", 12*3600 + 5},
		{"3:30:20 a.m.", 3*3600 + 30*60 + 20},
		{"15:30:20:100", at + 0.1},
		{"15:30:20:05", at + 0.05},
		{"75:30.5", 75*60 + 30.5}, // minutes and seconds of an elapsed time
		{`"15:30:20"`, at},
	} {
		got, ok := parseClock(tc.in)
		if !ok || !near(got, tc.want, 1e-6) {
			t.Errorf("parseClock(%q) = %v, %v; want %v", tc.in, got, ok, tc.want)
		}
	}
	for _, in := range []string{"", "abc", "2026-07-04", "13:00:00 PM", "0:30 AM", "1:2:3:4:5", "15:30:20:1x", "15:30:20:", "1.5:30:20", "-1:30", "12", "12.5"} {
		if v, ok := parseClock(in); ok {
			t.Errorf("parseClock(%q) = %v, should not be read as a time", in, v)
		}
	}
}

// Each of these time columns used to leave all 600 rows marked as the start
// of a recording, with no warning.
func TestTimeColumnForms(t *testing.T) {
	forms := map[string]func(i int) string{
		"ISO 8601 with Z": func(i int) string {
			return fmt.Sprintf("2026-07-04T15:30:%04.1fZ", 20+float64(i%300)*0.1)
		},
		"ISO 8601 with a zone": func(i int) string {
			return fmt.Sprintf("2026-07-04T15:30:%04.1f+02:00", 20+float64(i%300)*0.1)
		},
		"twelve-hour clock": func(i int) string {
			return fmt.Sprintf("7/4/2026 3:30:%04.1f PM", 20+float64(i%300)*0.1)
		},
		"milliseconds behind a colon": func(i int) string {
			tenths := 200 + i%300
			return fmt.Sprintf("15:30:%02d:%03d", tenths/10, tenths%10*100)
		},
	}
	for name, form := range forms {
		var b strings.Builder
		b.WriteString("Time,Engine Speed (rpm),Feedback Knock Correction (deg)\r\n")
		for i := 0; i < 300; i++ {
			fmt.Fprintf(&b, "%s,%d,0\r\n", form(i), 3000+i)
		}
		l := mustParse(t, b.String())
		if n := gaps(l); n != 0 {
			t.Errorf("%s: %d of %d rows are marked as the start of a recording", name, n, l.Len())
		}
		if !near(l.Duration(), 29.9, 0.01) {
			t.Errorf("%s: the log lasts %.2f s, want 29.9 s", name, l.Duration())
		}
		if len(l.Warnings) != 0 {
			t.Errorf("%s: warnings %v", name, l.Warnings)
		}
	}
}

// A time column that is neither numbers nor clock times: the rows are still
// one recording, and the log says what was assumed.
func TestTimeColumnThatCannotBeRead(t *testing.T) {
	var b strings.Builder
	b.WriteString("Time,Engine Speed (rpm),Feedback Knock Correction (deg)\r\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "sample %d,%d,0\r\n", i, 3000+i)
	}
	l := mustParse(t, b.String())
	if n := gaps(l); n != 0 {
		t.Errorf("%d of %d rows are marked as the start of a recording", n, l.Len())
	}
	if !near(l.Time[199], 19.9, 1e-9) {
		t.Errorf("row 199 is at %.2f s, want 19.9 s (0.1 s apart)", l.Time[199])
	}
	if !hasWarning(l, "time column could not be read") || !hasWarning(l, `"sample 0"`) || !hasWarning(l, "0.1 s apart") {
		t.Errorf("the warning should say that the time was not read, show an example and say what was assumed: %v", l.Warnings)
	}
}

// A few rows without a readable time in a recording that runs on get a time
// in step with their neighbours. Rows without a time in a pause stay apart.
func TestRowsWithoutATime(t *testing.T) {
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm)\r\n")
	for i := 0; i < 100; i++ {
		tm := fmt.Sprintf("%.1f", float64(i)*0.1)
		switch i {
		case 0, 40, 41, 42, 99:
			tm = "?"
		}
		fmt.Fprintf(&b, "%s,%d\r\n", tm, 3000+i)
	}
	l := mustParse(t, b.String())
	if n := gaps(l); n != 0 {
		t.Errorf("%d rows are marked as the start of a recording; the recording runs on", n)
	}
	for i := 1; i < l.Len(); i++ {
		if d := l.Time[i] - l.Time[i-1]; !near(d, 0.1, 1e-6) {
			t.Errorf("row %d comes %.3f s after the row before, want 0.1 s", i, d)
		}
	}
	if !hasWarning(l, "could not be read on 5 of 100 rows") {
		t.Errorf("no warning counts the rows: %v", l.Warnings)
	}

	// Five rows without a time between 1.0 s and 60.0 s: a pause.
	b.Reset()
	b.WriteString("Time (s),Engine Speed (rpm)\r\n")
	for i := 0; i <= 10; i++ {
		fmt.Fprintf(&b, "%.1f,3000\r\n", float64(i)*0.1)
	}
	for i := 0; i < 5; i++ {
		b.WriteString("?,3000\r\n")
	}
	for i := 0; i <= 10; i++ {
		fmt.Fprintf(&b, "%.1f,3000\r\n", 60+float64(i)*0.1)
	}
	l = mustParse(t, b.String())
	if gaps(l) == 0 {
		t.Errorf("rows without a time across a pause of a minute were joined into one recording")
	}
	if !hasWarning(l, "pauses") {
		t.Errorf("the warning should say that some rows lie in a pause: %v", l.Warnings)
	}
}

func TestClockTimeAcrossMidnight(t *testing.T) {
	l := mustParse(t, "Time,Engine Speed (rpm)\r\n23:59:59.8,3000\r\n23:59:59.9,3000\r\n00:00:00.0,3000\r\n00:00:00.1,3000\r\n")
	if n := gaps(l); n != 0 {
		t.Errorf("%d rows are marked as the start of a recording at midnight", n)
	}
	if !near(l.Duration(), 0.3, 1e-6) {
		t.Errorf("the log lasts %.3f s, want 0.3 s", l.Duration())
	}
	if hasWarning(l, "restarts") {
		t.Errorf("midnight is reported as a restart of the time: %v", l.Warnings)
	}
}

// A unit that says gauge or absolute decides which pressure the column is.
func TestPressureUnitsThatSayGaugeOrAbsolute(t *testing.T) {
	const psi = 6.894757
	head := "Time (s),Engine Speed (rpm),"
	rows := "\r\n0,3000,-10\r\n0.1,3100,21.7\r\n"

	// Gauge pressure under a name for the manifold pressure.
	for _, h := range []string{"Manifold Pressure (psig)", "MAP (psig)", "Manifold Pressure (psi gauge)", "Manifold Pressure (psi relative)"} {
		l := mustParse(t, head+h+rows)
		b, m := l.Get(Boost), l.Get(MAP)
		if b == nil || !near(b[1], 21.7*psi, 0.01) {
			t.Errorf("%s: not read as pressure relative to atmosphere: %v", h, b)
			continue
		}
		if m == nil || !near(m[0], StandardBaro-10*psi, 0.01) || !near(m[1], StandardBaro+21.7*psi, 0.01) {
			t.Errorf("%s: manifold absolute pressure %v, want the gauge reading plus one atmosphere", h, m)
		}
		if c := l.Channel(Boost); !strings.Contains(c.Note, "gauge") {
			t.Errorf("%s: the note does not say how the column was read: %q", h, c.Note)
		}
	}
	// Absolute pressure under a name for boost.
	l := mustParse(t, head+"Boost (psia)"+"\r\n0,3000,4.7\r\n0.1,3100,36.4\r\n")
	if m := l.Get(MAP); m == nil || !near(m[1], 36.4*psi, 0.01) {
		t.Errorf("Boost (psia): not read as manifold absolute pressure: %v", m)
	}
	// The name decides where the unit says nothing.
	l = mustParse(t, head+"MAP (psi)"+"\r\n0,3000,4.7\r\n0.1,3100,36.4\r\n")
	if m := l.Get(MAP); m == nil || !near(m[1], 36.4*psi, 0.01) || l.Channel(Boost) == nil || !l.Channel(Boost).Derived {
		t.Errorf("MAP (psi): should stay absolute pressure: %v", m)
	}
	// Spellings with the word written out.
	for h, want := range map[string]string{
		"Manifold Absolute Pressure (psi absolute)":           MAP,
		"Manifold Absolute Pressure (bar abs)":                MAP,
		"Manifold Absolute Pressure (kPa abs)":                MAP,
		"Manifold Relative Pressure (psi relative sea level)": SeaLevelBoost,
		"Manifold Relative Pressure (bar gauge)":              Boost,
		"Atmospheric Pressure (psi absolute)":                 Baro,
	} {
		l := mustParse(t, head+h+"\r\n0,3000,1\r\n0.1,3100,1.01\r\n")
		c := l.Channel(want)
		if c == nil || c.Derived {
			t.Errorf("%s: not recognised as %s (warnings %v)", h, want, l.Warnings)
		}
	}
	// A name and a unit that contradict each other, and channels that have
	// no gauge form: kept, not used, and the log says why.
	for _, h := range []string{"Manifold Absolute Pressure (psig)", "Manifold Relative Pressure (psi absolute)", "Boost Target (psig)", "Atmospheric Pressure (psig)"} {
		l := mustParse(t, head+h+rows)
		for _, k := range []string{MAP, Boost, BoostTarget, Baro} {
			if l.Get(k) != nil {
				t.Errorf("%s: used as %s", h, k)
			}
		}
		if !hasWarning(l, "not used for analysis") {
			t.Errorf("%s: no warning: %v", h, l.Warnings)
		}
	}
	// Units that were not known before.
	l = mustParse(t, head+"Atmospheric Pressure (Pa)"+"\r\n0,3000,101325\r\n0.1,3100,101300\r\n")
	if b := l.Get(Baro); b == nil || !near(b[0], 101.325, 1e-6) {
		t.Errorf("Pa: %v", b)
	}
	l = mustParse(t, head+"Atmospheric Pressure (atm)"+"\r\n0,3000,1\r\n0.1,3100,0.99\r\n")
	if b := l.Get(Baro); b == nil || !near(b[0], 101.325, 1e-6) {
		t.Errorf("atm: %v", b)
	}
}

// A units row: a unit this program does not know must not be dropped, which
// would read the column in its usual unit.
func TestUnitsRowWithAnUnknownUnit(t *testing.T) {
	l := mustParse(t, "Time,Engine Speed,Manifold Absolute Pressure,Mass Airflow\r\ns,rpm,psi abs,g/s\r\n0,3000,5.1,10\r\n0.1,3100,36.3,60\r\n")
	if m := l.Get(MAP); m == nil || !near(m[1], 36.3*6.894757, 0.01) {
		t.Errorf("\"psi abs\" in a units row: manifold pressure %v, want 250.3 kPa", m)
	}

	l = mustParse(t, "Time,Engine Speed,Manifold Absolute Pressure,Mass Airflow\r\ns,rpm,furlongs,g/s\r\n0,3000,5.1,10\r\n0.1,3100,36.3,60\r\n")
	if l.Get(MAP) != nil {
		t.Errorf("a column whose units row says \"furlongs\" is used as kPa")
	}
	if !hasWarning(l, `"furlongs"`) || !hasWarning(l, "not used for analysis") {
		t.Errorf("no warning names the unit: %v", l.Warnings)
	}
	if l.Get(RPM) == nil || l.Get(MAF) == nil {
		t.Errorf("the columns with units that are known should still be used: %v", l.Keys())
	}
	kept := false
	for _, c := range l.Channels {
		if c.Name == "Manifold Absolute Pressure" && c.Key == "" && c.Data[1] == 36.3 {
			kept = true
		}
	}
	if !kept {
		t.Errorf("the column should stay available under its own name, unchanged")
	}

	// A way of writing "no unit" is not an unknown unit.
	l = mustParse(t, "Time,Engine Speed,IAM,Mass Airflow\r\ns,rpm,-,g/s\r\n0,3000,1,10\r\n0.1,3100,1,60\r\n")
	if l.Get(IAM) == nil || len(l.Warnings) != 0 {
		t.Errorf("\"-\" in a units row: IAM %v, warnings %v", l.Get(IAM), l.Warnings)
	}

	// A line of text that holds no unit at all is not a units row.
	l = mustParse(t, "Time,Engine Speed,Manifold Absolute Pressure\r\nclock,crank,sensor\r\n0,3000,40\r\n0.1,3100,180\r\n")
	if m := l.Get(MAP); m == nil || m[1] != 180 {
		t.Errorf("a text line under the header: manifold pressure %v, want it read in kPa", m)
	}
	if !hasWarning(l, "not read as a row of units") {
		t.Errorf("no warning about the line under the header: %v", l.Warnings)
	}
}

// The layout of the common open-source logger for this ECU family spells its
// units out.
func TestUnitsSpelledOut(t *testing.T) {
	if got := normUnit("degrees"); got != "°" {
		t.Errorf("normUnit(\"degrees\") = %q", got)
	}
	if got := normUnit("degree"); got != "°" {
		t.Errorf("normUnit(\"degree\") = %q", got)
	}
	l := mustParse(t, "Time (msec),Engine Speed (rpm),Feedback Knock Correction (degrees),Fine Learning Knock Correction (degrees),Ignition Total Timing (degrees),IAM (multiplier),Throttle Opening Angle (percent)\r\n"+
		"0,3000,0,0,20,1,40\r\n100,3100,-2,-1,18,1,45\r\n")
	for _, k := range []string{Knock, FineKnock, Ignition, IAM, TPS} {
		if l.Get(k) == nil {
			t.Errorf("%s is not recognised (keys %v, warnings %v)", k, l.Keys(), l.Warnings)
		}
	}
	if k := l.Get(Knock); k != nil && k[1] != -2 {
		t.Errorf("knock retard %v", k)
	}
}

// Volts or millivolts, where the column does not say.
func TestMillivoltsWithoutAUnit(t *testing.T) {
	l := mustParse(t, "Time (s),Engine Speed (rpm),Front O2 Sensor,Mass Airflow Sensor Voltage,Battery Voltage\r\n0,3000,100,1450,13800\r\n0.1,3100,850,3900,14100\r\n")
	for k, want := range map[string]float64{O2Front: 0.85, MAFVolts: 3.9, Battery: 14.1} {
		c := l.Channel(k)
		if c == nil || !near(c.Data[1], want, 1e-9) {
			t.Errorf("%s: %v, want %v V", k, c, want)
			continue
		}
		if !strings.Contains(c.Note, "millivolts") {
			t.Errorf("%s: the note does not say that the values were taken as millivolts: %q", k, c.Note)
		}
	}
	l = mustParse(t, "Time (s),Engine Speed (rpm),Front O2 Sensor,Mass Airflow Sensor Voltage,Battery Voltage\r\n0,3000,0.1,1.45,13.8\r\n0.1,3100,0.85,3.9,14.1\r\n")
	for k, want := range map[string]float64{O2Front: 0.85, MAFVolts: 3.9, Battery: 14.1} {
		if c := l.Channel(k); c == nil || c.Data[1] != want || c.Note != "" {
			t.Errorf("%s in volts: %+v", k, c)
		}
	}
}

// The knock column: one reading above zero between two that are not is a
// glitch. Two in a row, or more than one in a thousand, are a column that
// means something else, however small their share of the log is.
func TestKnockColumnAboveZero(t *testing.T) {
	build := func(n int, above func(i int) bool) *Log {
		var b strings.Builder
		b.WriteString("Time (s),Engine Speed (rpm),Feedback Knock Correction (deg)\r\n")
		for i := 0; i < n; i++ {
			v := "0"
			if above(i) {
				v = "8"
			}
			fmt.Fprintf(&b, "%.1f,3000,%s\r\n", float64(i)*0.1, v)
		}
		return mustParse(t, b.String())
	}
	for _, tc := range []struct {
		name  string
		n     int
		above func(i int) bool
		used  bool
	}{
		{"never above zero", 400, func(int) bool { return false }, true},
		{"one reading in 400", 400, func(i int) bool { return i == 200 }, true},
		{"two readings in a row in 400", 400, func(i int) bool { return i == 200 || i == 201 }, false},
		{"two single readings in 400", 400, func(i int) bool { return i == 100 || i == 300 }, false},
		{"one pull of 8 s in a 20-minute recording", 5400, func(i int) bool { return i >= 3000 && i < 3036 }, false},
		{"five single readings in 5400", 5400, func(i int) bool { return i%1000 == 500 }, true},
		{"six single readings in 5400", 5400, func(i int) bool { return i%900 == 450 }, false},
	} {
		l := build(tc.n, tc.above)
		if got := l.Get(Knock) != nil; got != tc.used {
			t.Errorf("%s: used as knock retard = %v, want %v (warnings %v)", tc.name, got, tc.used, l.Warnings)
		}
		if !tc.used && !hasWarning(l, "above zero") {
			t.Errorf("%s: no warning says why the column is not used: %v", tc.name, l.Warnings)
		}
	}
	// Rows without a reading between two readings above zero do not make
	// them single readings.
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm),Feedback Knock Correction (deg)\r\n")
	for i := 0; i < 400; i++ {
		v := "0"
		switch {
		case i == 200 || i == 202:
			v = "8"
		case i == 201:
			v = ""
		}
		fmt.Fprintf(&b, "%.1f,3000,%s\r\n", float64(i)*0.1, v)
	}
	if l := mustParse(t, b.String()); l.Get(Knock) != nil {
		t.Errorf("two readings above zero with an empty row between them were taken for single glitches")
	}
	if math.IsNaN(knockRounding) || knockRounding <= 0 {
		t.Fatal("knockRounding must be a small positive number")
	}
}

// wideLog writes a log with the given number of columns and rows.
func wideLog(cols, rows int) []byte {
	var b strings.Builder
	b.WriteString("Time (s),Engine Speed (rpm)")
	for i := 2; i < cols; i++ {
		fmt.Fprintf(&b, ",c%d", i)
	}
	for r := 0; r < rows; r++ {
		fmt.Fprintf(&b, "\n%.1f,%d", float64(r)*0.1, 2000+r%500)
		for i := 2; i < cols; i++ {
			b.WriteString(",1")
		}
	}
	b.WriteString("\n")
	return []byte(b.String())
}

// The number of columns has a limit: memory goes with rows times columns,
// and the size of the file bounds neither.
func TestColumnLimit(t *testing.T) {
	l, err := ParseCSV("wide.csv", wideLog(MaxColumns, 5), Options{})
	if err != nil || l.Len() != 5 || len(l.Channels) != MaxColumns-1 {
		t.Fatalf("a log with %d columns: %v", MaxColumns, err)
	}
	for _, cols := range []int{MaxColumns + 1, 50_000} {
		_, err := ParseCSV("wide.csv", wideLog(cols, 5), Options{})
		if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%d columns", cols)) || !strings.Contains(err.Error(), fmt.Sprintf("up to %d", MaxColumns)) {
			t.Errorf("a log with %d columns: %v", cols, err)
		}
	}
}

// A log with more values than the program keeps is cut at a whole row, and
// says so: what was cut off is in no analysis.
func TestValueLimit(t *testing.T) {
	old := maxCells
	maxCells = 1000
	defer func() { maxCells = old }()
	l, err := ParseCSV("long.csv", wideLog(10, 250), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Len() != 100 {
		t.Errorf("%d rows kept, want 100 (1000 values in 10 columns)", l.Len())
	}
	if !hasWarning(l, "only the first 100 rows were read") || !hasWarning(l, "split the file") {
		t.Errorf("notes: %q", l.Warnings)
	}
	// One that fits is left whole and says nothing.
	l, err = ParseCSV("short.csv", wideLog(10, 100), Options{})
	if err != nil || l.Len() != 100 || hasWarning(l, "only the first") {
		t.Errorf("a log of exactly the limit: %d rows, %v, notes %q", l.Len(), err, l.Warnings)
	}
}

// A header in a legacy code page (the degree sign as one byte) still reads.
func TestLegacyCodePageHeader(t *testing.T) {
	data := append([]byte("Time (s),Coolant Temperature (\xB0C),Engine Speed (rpm)\n"), []byte("0.0,85,2000\n0.1,86,2100\n0.2,87,2200\n")...)
	l, err := ParseCSV("legacy.csv", data, Options{})
	if err != nil {
		t.Fatal(err)
	}
	ect := l.Get(ECT)
	if ect == nil || ect[0] != 85 || ect[2] != 87 {
		t.Errorf("coolant temperature from a header with a one-byte degree sign: %v (channels %d, notes %q)", ect, len(l.Channels), l.Warnings)
	}
}
