package logdata

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestOxygenSourceRequiresBoundCalibration(t *testing.T) {
	raw := []byte("\xef\xbb\xbfTime (s),AEM Lambda Ratio (lambda),AFR (AFR),Air/Fuel Sensor #1 (lambda),Power Mode - Fuel Ratio Target (lambda),Front O2 (V),Oxygen Sensor Voltage - Front #2 (V)\n0,0.83,14.7,0.91,0.80,0.90,2.5\n0.1,0.85,14.7,0.93,0.80,0.90,2.5\n")
	l, err := ParseCSV("sources.csv", raw, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.SourceSHA != fmt.Sprintf("%x", sha256.Sum256(raw)) || l.Has(Lambda) ||
		!l.Has(ControllerLambda, UnspecifiedLambda, FrontLambda, LambdaTarget, O2Front, FrontControllerVolts) {
		t.Fatalf("original bytes or channel identities lost: %s %v", l.SourceSHA, l.Keys())
	}
	delay := 0.15
	l.WidebandDelay = &delay
	for _, tc := range []struct {
		key      string
		external bool
		want     float64
	}{
		{ControllerLambda, true, .83}, {UnspecifiedLambda, true, 1}, {FrontLambda, false, .91},
		{FrontLambda, true, 0}, {ControllerLambda, false, 0}, {LambdaTarget, true, 0}, {O2Front, true, 0}, {FrontControllerVolts, true, 0},
	} {
		l.WidebandKey, l.ExternalWideband, l.WidebandTune = tc.key, tc.external, "flashed-file"
		q := l.QualifiedWideband("flashed-file")
		if tc.want == 0 {
			if q.Has(Lambda) {
				t.Errorf("ineligible source %s became a wideband", tc.key)
			}
			continue
		}
		if m := q.Get(Lambda); len(m) != 2 || math.Abs(m[0]-tc.want) > 1e-9 {
			t.Fatalf("expected %s sensor %.2f, got %v", tc.key, tc.want, m)
		}
		if q.Channel(O2Front).Derived != (tc.key == FrontLambda) || l.Channel(O2Front).Derived {
			t.Error("front voltage-source identity was lost or leaked back to imported data")
		}
		// Never change the original channel identity or carry a proof across tunes.
		if l.Has(Lambda) || q.QualifiedWideband("other").Has(Lambda) {
			t.Fatal("a qualified view contaminated the source or a different tune")
		}
	}
	l.WidebandKey, l.ExternalWideband = ControllerLambda, true
	for _, invalid := range []float64{math.NaN(), math.Inf(1), -.2, 3} {
		l.WidebandDelay = &invalid
		if l.QualifiedWideband("flashed-file").Has(Lambda) {
			t.Errorf("invalid delay %v qualified", invalid)
		}
	}
	l.WidebandDelay = nil
	if l.QualifiedWideband("flashed-file").Has(Lambda) {
		t.Fatal("missing calibration delay qualified")
	}
}

func TestMappingCannotConvertCommandsVoltagesOrDiagnosticRecordingsToWideband(t *testing.T) {
	d := 0.0
	for _, name := range []string{"Commanded lambda", "Oxygen Sensor Voltage - Front", "Oxygen Sensor Voltage - Front #2", "Diagnostic front A/F signal", "Lambda (wideband)"} {
		for _, key := range []string{Lambda, ControllerLambda, UnspecifiedLambda, FrontLambda} {
			l, err := ParseCSV("manual.csv", []byte("Time (s),"+name+" (lambda),RPM\n0,.8,2000\n.1,.8,2001\n"), Options{Mapping: map[string]string{Normalize(name): key}})
			if err != nil {
				t.Fatal(err)
			}
			l.WidebandTune, l.WidebandKey, l.ExternalWideband, l.WidebandDelay = "t", key, key != FrontLambda, &d
			if l.QualifiedWideband("t").Has(Lambda) {
				t.Fatalf("mapping %s to %s qualified it", name, key)
			}
		}
	}
	l := mustParse(t, ssmMarker+"\nTime (s),Air/Fuel Sensor #1 (lambda),Knock Correction (deg),Front O2 (V)\n0,.8,0,.9\n.1,.8,-2,.9\n")
	for i := 0; i < 2; i++ {
		if !l.SSMRecording || !strings.Contains(strings.Join(l.Warnings, " "), "display-only") || !l.Has(DiagnosticLambda, O2Front) || l.Has(Knock) {
			t.Fatalf("SSM original/reimported sources %v", l.Keys())
		}
		l.WidebandTune, l.WidebandKey, l.ExternalWideband, l.WidebandDelay = "t", FrontLambda, false, &d
		if l.QualifiedWideband("t").Has(Lambda) {
			t.Fatal("qualified a diagnostic front A/F value")
		}
		var buf bytes.Buffer
		if err := WriteCSV(&buf, l); err != nil {
			t.Fatal(err)
		}
		l = mustParse(t, buf.String())
	}
}

func TestWidebandDuplicateManualColumnAndUnits(t *testing.T) {
	d := 0.0
	const data = "Time (s),AEM Lambda Ratio (lambda),PLX Lambda Ratio (lambda),Ambient (lambda)\n0,.77,.88,.99\n.1,.77,.88,.99\n"
	l := mustParse(t, data)
	if l.Has(ControllerLambda) || l.Has(Lambda) {
		t.Fatalf("ambiguous duplicate adopted: %v", l.Keys())
	}
	l, err := ParseCSV("one.csv", []byte(data), Options{Mapping: map[string]string{Normalize("PLX Lambda Ratio"): "-", Normalize("Ambient"): Lambda}})
	if err != nil {
		t.Fatal(err)
	}
	l.WidebandKey, l.ExternalWideband, l.WidebandTune, l.WidebandDelay = UnspecifiedLambda, true, "t", &d
	if q := l.QualifiedWideband("t"); !q.Has(Lambda) || q.Get(Lambda)[0] != .99 {
		t.Fatal("confirmed manually identified controller did not qualify")
	}
	l = mustParse(t, "Time (s),AFR,RPM\n0,12,2200\n0.1,12,2200\n")
	l.WidebandKey, l.ExternalWideband, l.WidebandTune, l.WidebandDelay = UnspecifiedLambda, true, "t", &d
	if l.QualifiedWideband("t").Has(Lambda) {
		t.Fatal("guessed units qualified an uncalibrated scale")
	}
}

func TestConflictingOriginalTimestampSurvivesClockRepairFilteringAndExport(t *testing.T) {
	for _, tc := range []struct {
		second   string
		conflict bool
	}{{".89", true}, {".78", false}, {"", false}} {
		t.Run("second="+tc.second, func(t *testing.T) {
			var source bytes.Buffer
			source.WriteString("Time (s),AEM Lambda Ratio (lambda),RPM\n")
			for i := 0; i < 16; i++ {
				fmt.Fprintf(&source, "%.1f,.78,2000\n", float64(i)/10)
				if i == 4 {
					fmt.Fprintf(&source, ".4,%s,\n", tc.second)
				}
			}
			l := mustParse(t, source.String())
			if l.Time[4] == l.Time[5] {
				t.Fatal("expected the importer to spread these display timestamps")
			}
			for pass := 0; pass < 2; pass++ {
				delay := 0.0
				l.WidebandKey, l.WidebandTune, l.ExternalWideband, l.WidebandDelay = ControllerLambda, "t", true, &delay
				q := l.QualifiedWideband("t")
				filtered, _ := q.EngineRows()
				for _, v := range []*Log{q, filtered} {
					sized, _, _, margin := v.WidebandEvidence(0)
					if len(sized) == 0 || math.IsNaN(sized[4]) != tc.conflict || math.IsNaN(margin[4]) != tc.conflict {
						t.Fatalf("pass %d sized %v margin %v", pass, sized, margin)
					}
					if math.IsNaN(sized[0]) {
						t.Fatal("separate uncontested observation lost")
					}
				}
				var exported bytes.Buffer
				if err := WriteCSV(&exported, l); err != nil {
					t.Fatal(err)
				}
				l = mustParse(t, exported.String())
			}
		})
	}
}
