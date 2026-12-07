package logdata

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestClockSuffixScale(t *testing.T) {
	for _, tc := range []struct {
		header   string
		end      float64
		duration float64
	}{
		{"TimeMS", 2, 0.002}, {"timestampMs", 2, 0.002}, {"TimeMsec", 2, 0.002}, {"TimeSec", 10, 10}, {"TimeS", 10, 10}, {"Time (ms)", 20, 0.02},
	} {
		l := mustParse(t, fmt.Sprintf("%s,RPM\n0,3000\n%g,3000\n%g,3000\n", tc.header, tc.end/2, tc.end))
		if math.Abs(l.Duration()-tc.duration) > 1e-9 || l.TimeEstimated {
			t.Errorf("%s: duration %g, estimated %t; expected measured %g", tc.header, l.Duration(), l.TimeEstimated, tc.duration)
		}
	}
	l := mustParse(t, "TimeMS (s),RPM\n0,3000\n1,3000\n2,3000\n")
	if !l.TimeEstimated {
		t.Fatal("conflicting clock scales treated as measured")
	}
}

func TestIAMScaleMustSurviveCSVAndEngineRowFiltering(t *testing.T) {
	for _, tc := range []struct {
		header, a, b      string
		first, second     float64
		evidence, display bool
	}{
		{"IAM (fraction)", "1", ".5", 1, .5, true, true},
		{"IAM (0..1)", ".75", "1", .75, 1, true, true},
		{"IAM (0..16)", "1", "16", 1.0 / 16, 1, true, true},
		{"Ignition Advance Multiplier (%)", "100", "50", 1, .5, true, true},
		{"IAM", "16", "8", 1, .5, false, true},
		// The header projectLAMBDA writes: no unit, a fraction of 1.
		{"Ignition Advance Multiplier", "1", ".5", 1, .5, true, true},
		{"Ignition Advance Multiplier", "1", "1", 1, 1, true, true},
		{"Ignition Advance Multiplier", "1", "1.2", 1.0 / 16, 1.2 / 16, false, false},
		{"IAM (raw)", "1", "1", 1, 1, false, true},
		{"IAM (V)", "1", "1", 0, 0, false, false},
		{"IAM (fraction)", "1.5", "1", 0, 0, false, false},
		{"IAM (%)", "150", "100", 0, 0, false, false},
		{"IAM (0..16)", "-1", "16", 0, 0, false, false},
		{"IAM", "255", "255", 0, 0, false, false},
	} {
		t.Run(tc.header+"="+tc.a, func(t *testing.T) {
			l := mustParse(t, fmt.Sprintf("Time (s),RPM,%s\n0,3000,%s\n0.1,,\n0.2,3000,%s\n", tc.header, tc.a, tc.b))
			var serialised bytes.Buffer
			if err := WriteCSV(&serialised, l); err != nil {
				t.Fatal(err)
			}
			for _, input := range []*Log{l, mustParse(t, serialised.String())} {
				filtered, _ := input.EngineRows()
				evidence := filtered.EvidenceIAM()
				if (evidence != nil) != tc.evidence {
					t.Fatalf("wrong evidence status %v", evidence)
				}
				show := filtered.Get(IAM)
				if (show != nil) != tc.display {
					t.Fatalf("wrong display status %v", show)
				}
				if tc.display && (math.Abs(show[0]-tc.first) > 1e-8 || math.Abs(show[len(show)-1]-tc.second) > 1e-8) {
					t.Fatalf("wrong normalized values %v", show)
				}
			}
		})
	}
}

func TestGaugePressureMissingBarometerIsUnplaced(t *testing.T) {
	l := mustParse(t, "Time (s),Boost (kPa),Baro (kPa)\n0,100,80\n0.1,100,\n0.2,100,120\n0.3,100,90\n")
	v := l.Get(MAP)
	if len(v) != 4 || v[0] != 180 || !math.IsNaN(v[1]) || !math.IsNaN(v[2]) || v[3] != 190 {
		t.Fatalf("derived MAP does not follow the valid per-row barometer: %v", v)
	}
	if !strings.Contains(l.Channel(MAP).Note, "blank") {
		t.Fatalf("the channel does not explain missing pressure conversions: %s", l.Channel(MAP).Note)
	}
	est := mustParse(t, "Time (s),Boost (kPa)\n0,100\n0.1,100\n")
	if !est.Channel(MAP).Derived || !strings.Contains(est.Channel(MAP).Note, "101.3") || est.Get(MAP)[0] != 100+StandardBaro {
		t.Fatal("display estimate lost its atmospheric assumption")
	}
}

func TestDirectIAMReadingsStayInCanonicalRange(t *testing.T) {
	l := &Log{}
	c := &Channel{Key: IAM, Data: []float64{0, math.NaN(), 1}}
	l.Add(c)
	if got := l.EvidenceIAM(); len(got) != 3 {
		t.Fatal("canonical source lost a valid reading")
	}
	c.Data[1] = 1.01
	if got := l.EvidenceIAM(); got != nil {
		t.Fatalf("out-of-range direct IAM authorized evidence %v", got)
	}
}

func TestUnitlessEstimatedClockStaysEstimatedAfterExport(t *testing.T) {
	l := mustParse(t, "Time,RPM\n0,3000\n1,3000\n2,3000\n")
	if !l.TimeEstimated || l.Duration() != 2 {
		t.Fatal("legacy display estimate should remain available and marked")
	}
	var buf bytes.Buffer
	if err := WriteCSV(&buf, l); err != nil {
		t.Fatal(err)
	}
	if re := mustParse(t, buf.String()); !re.TimeEstimated || re.Duration() != l.Duration() {
		t.Fatal("resaving an inferred clock promoted it to a measured one")
	}
}
