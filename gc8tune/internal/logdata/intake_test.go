package logdata

import (
	"fmt"
	"strings"
	"testing"
)

// intakeLog reads a small CSV whose intake temperature column, under the
// given heading, holds the given cells.
func intakeLog(t *testing.T, heading string, cells []string) *Log {
	t.Helper()
	var b strings.Builder
	b.WriteString("Time (sec),Engine Speed (rpm)")
	if heading != "" {
		b.WriteString("," + heading)
	}
	b.WriteString("\n")
	for i := range 20 {
		fmt.Fprintf(&b, "%.1f,%d", float64(i)/10, 2000+10*i)
		if heading != "" {
			b.WriteString("," + cells[i%len(cells)])
		}
		b.WriteString("\n")
	}
	l, err := ParseCSV("intake.csv", []byte(b.String()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func intakeNotes(l *Log) []string {
	var out []string
	for _, w := range l.Warnings {
		if strings.Contains(w, "intake air temperature") {
			out = append(out, w)
		}
	}
	return out
}

// An intake temperature column is kept as written, and the log's notes say
// that it is not taken as the temperature of the air, with the range of its
// readings. Nothing in a log shows that a sensor for it is fitted.
func TestIntakeTemperatureIsKeptAsWrittenAndNotTakenAsTheAir(t *testing.T) {
	cases := []struct {
		name, heading string
		cells         []string
		want          string // the range as the note gives it; "" for no note
		first         float64
	}{
		{"every row at the bottom of the reading", "Intake Air Temperature (C)", []string{"-40"}, "(every reading -40 °C)", -40},
		{"a few rows a step above it", "Intake Air Temperature (C)", []string{"-40", "-40", "-40", "-39", "-37"}, "(readings from -40 to -37 °C)", -40},
		{"below the bottom of the reading", "Charge Temperature (C)", []string{"-43", "-41"}, "(readings from -43 to -41 °C)", -43},
		{"a reading that looks like air", "Intake Air Temperature (C)", []string{"31", "35"}, "(readings from 31 to 35 °C)", 31},
		{"in Fahrenheit", "Intake Air Temperature (F)", []string{"-40"}, "(every reading -40 °C)", -40},
		{"a hair either side of zero", "Intake Air Temperature (C)", []string{"-0.04", "0.04"}, "(every reading 0 °C)", -0.04},
		{"no readings at all", "Intake Air Temperature (C)", []string{""}, "", 0},
		{"no such column", "", nil, "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l := intakeLog(t, c.heading, c.cells)
			notes := intakeNotes(l)
			if c.want == "" {
				if len(notes) > 0 {
					t.Fatalf("a note where there are no readings: %q", notes)
				}
				return
			}
			if len(notes) != 1 {
				t.Fatalf("want one note on the intake temperature, got %q (all notes: %q)", notes, l.Warnings)
			}
			n := notes[0]
			for _, part := range []string{
				"column \"" + strings.TrimSuffix(strings.TrimSuffix(c.heading, " (C)"), " (F)") + "\"",
				"is kept as written " + c.want,
				"not taken as the temperature of the air",
				"nothing in a log shows that a sensor for it is fitted",
				"no finding about the air's temperature is drawn from it",
			} {
				if !strings.Contains(n, part) {
					t.Errorf("the note lacks %q: %s", part, n)
				}
			}
			// The readings themselves are left as they were written.
			iat := l.Get(IAT)
			if iat == nil || iat[0] != c.first {
				t.Fatalf("the first reading is not kept as written: %v", iat)
			}
			if ch := l.Channel(IAT); ch == nil || ch.Derived {
				t.Fatal("the column is missing or marked as worked out")
			}
		})
	}
}
