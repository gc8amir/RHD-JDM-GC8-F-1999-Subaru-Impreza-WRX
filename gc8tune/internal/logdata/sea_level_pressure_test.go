package logdata

import (
	"math"
	"strings"
	"testing"
)

func TestSeaLevelPressureExportAndDerivation(t *testing.T) {
	const input = "Time (s),Manifold Relative Pressure (psi relative sea level),Atmospheric Pressure (kPa)\n" +
		"0,0,80\n1,-1,90\n2,1,\n3,2,120\n4,,88\n5,0,101.325\n"
	l := mustParse(t, input)
	check := func(l *Log) {
		t.Helper()
		for _, tc := range []struct {
			key     string
			derived bool
			values  []float64
		}{
			{SeaLevelBoost, false, []float64{0, -6.894757, 6.894757, 13.789514, math.NaN(), 0}},
			{MAP, true, []float64{101.325, 94.430243, 108.219757, 115.114514, math.NaN(), 101.325}},
			{Boost, true, []float64{21.325, 4.430243, math.NaN(), math.NaN(), math.NaN(), 0}},
		} {
			c := l.Channel(tc.key)
			if c == nil || c.Derived != tc.derived || c.Units != "kPa" || len(c.Data) != len(tc.values) {
				t.Fatalf("%s: channel or provenance changed: %+v", tc.key, c)
			}
			for i, want := range tc.values {
				got := c.Data[i]
				if math.IsNaN(got) != math.IsNaN(want) || math.Abs(got-want) > 1e-6 {
					t.Errorf("%s row %d = %g, want %g", tc.key, i, got, want)
				}
			}
		}
	}
	check(l)
	fixed := l.Channel(SeaLevelBoost)
	if fixed.Name != "Manifold Relative Pressure" || fixed.SrcUnits != "psi relative sea level" {
		t.Fatalf("original label or units lost: %+v", fixed)
	}
	var normalized strings.Builder
	if err := WriteCSV(&normalized, l); err != nil {
		t.Fatal(err)
	}
	header, _, _ := strings.Cut(normalized.String(), "\r\n")
	if header != "Time (s),Manifold pressure relative to sea level (kPa),Atmospheric pressure (kPa)" {
		t.Fatalf("normalized heading includes the wrong pressure source: %s", header)
	}
	check(mustParse(t, normalized.String()))

	const e21 = "Manifold Relative Sea Level Pressure (Direct)*"
	l = mustParse(t, strings.Replace(input, "Manifold Relative Pressure", e21, 1))
	check(l)
	if c := l.Channel(SeaLevelBoost); c.Name != e21 || c.SrcUnits != "psi relative sea level" {
		t.Fatalf("E21 source name or reference lost: %+v", c)
	}
	normalized.Reset()
	if err := WriteCSV(&normalized, l); err != nil {
		t.Fatal(err)
	}
	check(mustParse(t, normalized.String()))

	l = mustParse(t, "Time (s),Manifold Relative Pressure (bar relative sea level)\n0,0\n1,0.2\n")
	if l.Has(Baro) || !near(l.Get(MAP)[1], 121.325, 1e-6) || !near(l.Get(Boost)[1], 20, 1e-6) ||
		!l.Channel(Boost).Derived || !strings.Contains(l.Channel(Boost).Note, "no atmospheric pressure") {
		t.Fatal("missing atmosphere: fixed-datum MAP or estimated local gauge mislabeled")
	}
}

func TestSeaLevelPressureDirectPrecedenceAndConflicts(t *testing.T) {
	const fixed = "Manifold Relative Pressure (kPa relative sea level)"
	for _, measured := range []string{
		"Manifold Absolute Pressure (kPa),Manifold Relative Pressure (kPa)," + fixed,
		fixed + ",Manifold Absolute Pressure (kPa),Manifold Relative Pressure (kPa)",
	} {
		rows := "0,149,53,77\n1,,54,78\n"
		if strings.HasPrefix(measured, fixed) {
			rows = "0,77,149,53\n1,78,,54\n"
		}
		l := mustParse(t, "Time (s),"+measured+"\n"+rows)
		if l.Get(MAP)[0] != 149 || !math.IsNaN(l.Get(MAP)[1]) || l.Get(Boost)[0] != 53 ||
			l.Get(SeaLevelBoost)[0] != 77 || l.Channel(Boost).Derived || l.Channel(MAP).Derived {
			t.Fatalf("direct samples or missing data changed for %s", measured)
		}
	}
	for _, tc := range []struct{ name, units, mapping string }{
		{"Manifold Absolute Pressure", "psi relative sea level", ""},
		{"Atmospheric Pressure", "psi relative sea level", ""},
		{"Boost Target", "psi relative sea level", ""},
		{"Manifold Absolute Pressure (Direct)*", "psi relative sea level", ""},
		{"Manifold Relative Sea Level Pressure (Direct)*", "psi absolute", ""},
		{"Manifold pressure relative to sea level", "psig", ""},
		{"Manifold pressure relative to sea level", "kPa", MAP},
		{"Manifold Relative Pressure", "kPa", SeaLevelBoost},
		{"Signal", "kPa relative sea level", BoostTarget},
		{"Injector duty cycle", "kPa relative sea level", MAP},
	} {
		l, err := ParseCSV("held.csv", []byte("Time (s),"+tc.name+" ("+tc.units+")\n0,7\n1,8\n"),
			Options{Mapping: map[string]string{Normalize(tc.name): tc.mapping}})
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Channels) != 1 || l.Channels[0].Key != "" || l.Channels[0].Data[1] != 8 {
			t.Errorf("conflicting or unsupported input %q (%s) mapping %q was used", tc.name, tc.units, tc.mapping)
		}
	}
}
