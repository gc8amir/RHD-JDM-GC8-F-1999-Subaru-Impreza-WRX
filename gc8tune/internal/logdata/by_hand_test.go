package logdata

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// A logger may name a column in a way this program does not know. The owner
// can then say what the column is (Options.Mapping). The program believes
// that within limits, and these tests are about the limits.

func byHand(pairs ...string) Options {
	m := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		m[Normalize(pairs[i])] = pairs[i+1]
	}
	return Options{Mapping: m}
}

func channelNamed(l *Log, name string) *Channel {
	for _, c := range l.Channels {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func warned(l *Log, parts ...string) bool {
	for _, w := range l.Warnings {
		all := true
		for _, p := range parts {
			if !strings.Contains(w, p) {
				all = false
			}
		}
		if all {
			return true
		}
	}
	return false
}

// A column of an unknown name that is set by hand is used as the channel,
// converted from the unit in its header, and marked as set by hand. What the
// program works out from other channels uses it like any other.
func TestAColumnSetByHandIsUsedAsTheChannel(t *testing.T) {
	in := "Time (s),Drehzahl,Last (g/rev),Kuehlwasser (F)\n0,2000,1.0,194\n0.1,3000,1.2,203\n0.2,4000,1.4,212\n"
	plain, err := ParseCSV("a.csv", []byte(in), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Has(RPM) || plain.Has(Load) || plain.Has(ECT) {
		t.Fatalf("the columns were recognised without being set by hand: %v", plain.Channels)
	}
	if !warned(plain, "none of the columns were recognised") {
		t.Errorf("no warning that nothing was recognised: %v", plain.Warnings)
	}
	l, err := ParseCSV("a.csv", []byte(in), byHand("Drehzahl", RPM, "Last", Load, "Kuehlwasser", ECT))
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Get(RPM); got == nil || got[2] != 4000 {
		t.Errorf("engine speed = %v", got)
	}
	if got := l.Get(ECT); got == nil || math.Abs(got[0]-90) > 1e-9 || math.Abs(got[2]-100) > 1e-9 {
		t.Errorf("coolant temperature = %v, wanted 90 and 100 °C from 194 and 212 °F", got)
	}
	// Airflow is worked out from load and engine speed.
	if got := l.Get(MAF); got == nil || math.Abs(got[1]-1.2*3000/60) > 1e-9 {
		t.Errorf("airflow worked out from the columns set by hand = %v", got)
	}
	for _, name := range []string{"Drehzahl", "Last", "Kuehlwasser"} {
		c := channelNamed(l, name)
		if c == nil || !c.ByHand || !strings.Contains(c.Note, "set by hand") {
			t.Errorf("column %q: %+v", name, c)
		}
	}
	if c := l.Channel(MAF); c == nil || c.ByHand {
		t.Errorf("the airflow that was worked out is marked as set by hand: %+v", c)
	}
	if warned(l, "none of the columns were recognised") {
		t.Errorf("warnings: %v", l.Warnings)
	}
	// Nothing is marked in a log that was read without it.
	for _, c := range plain.Channels {
		if c.ByHand {
			t.Errorf("column %q is marked as set by hand in a log read without it", c.Name)
		}
	}
}

// Where two columns come out as the same channel, the one that was set by
// hand is the one that is used, wherever it stands in the file, and the
// other is named.
func TestAColumnSetByHandComesBeforeOneRecognisedByItsName(t *testing.T) {
	for _, in := range []string{
		"Time (s),Engine Speed,Wheel Sensor\n0,1000,2000\n0.1,1100,2100\n",
		"Time (s),Wheel Sensor,Engine Speed\n0,2000,1000\n0.1,2100,1100\n",
	} {
		l, err := ParseCSV("b.csv", []byte(in), byHand("Wheel Sensor", RPM))
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Get(RPM); got == nil || got[0] != 2000 {
			t.Errorf("%q: engine speed = %v, wanted the column set by hand", in, got)
		}
		if c := channelNamed(l, "Engine Speed"); c == nil || c.Key != "" || c.ByHand || c.Data[0] != 1000 {
			t.Errorf("%q: the column recognised by its name: %+v", in, c)
		}
		if !warned(l, `"Engine Speed"`, `"Wheel Sensor"`, "only") {
			t.Errorf("%q: no warning names both columns: %v", in, l.Warnings)
		}
	}
	// Two columns set by hand to the same channel: the first in the file.
	l, err := ParseCSV("c.csv", []byte("Time (s),A,B\n0,1000,2000\n0.1,1100,2100\n"), byHand("A", RPM, "B", RPM))
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Get(RPM); got == nil || got[0] != 1000 {
		t.Errorf("two columns set to engine speed: %v", got)
	}
	if c := channelNamed(l, "B"); c == nil || c.Key != "" || !c.ByHand || !warned(l, `"B"`, `"A"`) {
		t.Errorf("the second column: %+v, warnings %v", c, l.Warnings)
	}
}

// "Not used" by hand takes a column out that the program would recognise.
func TestAColumnCanBeSetToNotUsed(t *testing.T) {
	in := "Time (s),Engine Speed,Engine Load (g/rev)\n0,1000,1.0\n0.1,1100,1.1\n"
	l, err := ParseCSV("d.csv", []byte(in), byHand("Engine Speed", "-"))
	if err != nil {
		t.Fatal(err)
	}
	c := channelNamed(l, "Engine Speed")
	if l.Has(RPM) || c == nil || !c.ByHand || c.Key != "" || c.Data[1] != 1100 {
		t.Errorf("the column set to not used: %+v", c)
	}
	if !l.Has(Load) {
		t.Errorf("the other column is not used either")
	}
	if l.Has(MAF) {
		t.Errorf("airflow was worked out from an engine speed that is not used")
	}
}

// A column set by hand has to pass what every column of that channel has to
// pass, and its readings must be ones the channel can read on this engine.
// A column that fails is kept as the file holds it and is not used.
func TestAColumnSetByHandIsNotBelievedAgainstItsReadings(t *testing.T) {
	rows := func(vals ...string) string {
		var b strings.Builder
		b.WriteString("Time (s),Engine Speed,Thing\n")
		for i, v := range vals {
			b.WriteString(strings.Join([]string{strconv.FormatFloat(float64(i)*0.1, 'f', 3, 64), "3000", v}, ",") + "\n")
		}
		return b.String()
	}
	many := func(v string, n int, odd ...string) []string {
		out := make([]string, 0, n+len(odd))
		for i := 0; i < n; i++ {
			out = append(out, v)
		}
		return append(out, odd...)
	}
	for _, tc := range []struct {
		name string
		in   string
		key  string
		used bool
		says []string
	}{
		{"engine speeds as a coolant temperature", rows("2000", "3000", "4000"), ECT, false, []string{`"Thing"`, "set by hand", "Coolant temperature", "-50 to 160 °C", "2000 to 4000"}},
		{"a throttle of 0 to 100 as a load", rows("0", "50", "100"), Load, false, []string{`"Thing"`, "do not look like g/rev"}},
		{"an advance that is positive as the knock correction", rows("0", "3", "4", "5"), Knock, false, []string{`"Thing"`, "above zero"}},
		{"a temperature that fits", rows("80", "85", "90"), ECT, true, nil},
		{"one stray reading in three hundred", rows(many("85", 300, "900")...), ECT, true, nil},
		{"four stray readings in three hundred", rows(many("85", 300, "900", "900", "900", "900")...), ECT, false, []string{"4 of its 304 readings"}},
		{"a channel without a range (the knock signal level)", rows("0", "40000", "-3"), KnockLevel, true, nil},
	} {
		l, err := ParseCSV("e.csv", []byte(tc.in), byHand("Thing", tc.key))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		c := channelNamed(l, "Thing")
		if c == nil || !c.ByHand {
			t.Fatalf("%s: %+v", tc.name, c)
		}
		if tc.used != (c.Key == tc.key && l.Channel(tc.key) == c) {
			t.Errorf("%s: used as the channel: %v, wanted %v. Warnings: %v", tc.name, c.Key == tc.key, tc.used, l.Warnings)
		}
		if !tc.used {
			if c.Key != "" || c.Units != c.SrcUnits || c.Note != "" {
				t.Errorf("%s: the column is not kept as the file holds it: key %q, units %q, note %q", tc.name, c.Key, c.Units, c.Note)
			}
			if !warned(l, append(tc.says, "kept but not used for analysis")...) {
				t.Errorf("%s: no warning holds %q: %v", tc.name, tc.says, l.Warnings)
			}
		}
	}
	// The readings of a column that was turned down are the ones of the file.
	l, _ := ParseCSV("f.csv", []byte("Time (s),Engine Speed,Thing (F)\n0,3000,2000\n0.1,3000,3000\n0.2,3000,4000\n"), byHand("Thing", ECT))
	if c := channelNamed(l, "Thing"); c == nil || c.Data[0] != 2000 || c.Data[2] != 4000 || c.Units != "F" {
		t.Errorf("a column in °F that was turned down: %+v", c)
	}
	// A unit the channel cannot be converted from.
	l, _ = ParseCSV("g.csv", []byte("Time (s),Engine Speed,Thing (psi)\n0,3000,20\n0.1,3000,30\n"), byHand("Thing", ECT))
	if c := channelNamed(l, "Thing"); c == nil || c.Key != "" || !warned(l, `"Thing"`, "psi", "not understood") {
		t.Errorf("a pressure set to a temperature: %+v, %v", c, l.Warnings)
	}
}

// What a hand setting is keyed by: the name of the column as Normalize reads
// it. A value that is neither a channel nor "-" is ignored, and so is a
// setting for a name without a letter or digit, which would otherwise catch
// every such column.
func TestHandSettingsThatMeanNothingAreIgnored(t *testing.T) {
	in := "Time (s),Engine Speed,回転,温度\n0,1000,5,80\n0.1,1100,6,81\n"
	l, err := ParseCSV("h.csv", []byte(in), Options{Mapping: map[string]string{Normalize("Engine Speed"): "nonsense", "": ECT}})
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Get(RPM); got == nil || got[0] != 1000 {
		t.Errorf("engine speed with a setting that names no channel: %v", got)
	}
	if l.Has(ECT) {
		t.Errorf("a setting for the empty name caught a column: %+v", l.Channel(ECT))
	}
	for _, c := range l.Channels {
		if c.ByHand {
			t.Errorf("column %q is marked as set by hand", c.Name)
		}
	}
}
