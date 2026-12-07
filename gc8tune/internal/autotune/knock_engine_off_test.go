package autotune

import (
	"bytes"
	"fmt"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// A row with the ignition on and the engine not running holds an engine
// speed of zero. In a log without a load column the load is worked out from
// the airflow and the engine speed, and has no value on such a row. That is
// an engine that is not running, not a row whose engine speed or load is
// missing: it must not be counted among the rows that cannot be placed,
// whatever the fine knock learning reads while the engine is off.
//
// The log: thirty seconds with the ignition on, then a minute of quiet,
// warm running at 4400 rpm and 1.94 g/rev, on a tune 2° below its reference.
func TestRowsWithTheEngineNotRunningAreNotRowsWithoutAReading(t *testing.T) {
	f, _ := synth(t)
	_, ref := synth(t)
	lowerAll(t, f, 2, model.SparkBase)
	cal := model.Bind(f)
	base := cal.Table(model.SparkBase)
	rpm, load := base.Y[9], base.X[9]
	for _, tc := range []struct {
		name    string
		fineOff float64 // the fine knock learning as read with the engine off
	}{
		{"the fine knock learning reads zero while the engine is off", 0},
		{"the fine knock learning reads -1.4° while the engine is off", -1.4},
	} {
		var b bytes.Buffer
		b.WriteString("Time (s),Engine Speed (rpm),Mass Airflow (g/s),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg),Ignition advance multiplier (fraction),Wideband Lambda (lambda),Lambda target (lambda),Manifold Absolute Pressure (kPa),Boost target (kPa),Atmospheric Pressure (kPa),Injector duty (%)\r\n")
		for i := 0; i < 900; i++ {
			if i < 300 {
				fmt.Fprintf(&b, "%.1f,0,0.00,0,90,0,%.1f,1,0.8,0.8,100,100,100,55\r\n", float64(i)*0.1, tc.fineOff)
				continue
			}
			fmt.Fprintf(&b, "%.1f,%.0f,%.2f,70,90,0,0,1,0.8,0.8,190,190,100,55\r\n", float64(i)*0.1, rpm, load*rpm/60)
		}
		l, err := logdata.ParseCSV("drive.csv", b.Bytes(), logdata.Options{})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if c := l.Channel(logdata.Load); c == nil || !c.Derived {
			t.Fatalf("%s: the load of this log should be worked out from the airflow: %+v", tc.name, c)
		}
		p, err := Knock(cal, ref, []*logdata.Log{qualifiedKnockFixture(cal, l)}, restoring())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for _, title := range []string{"Engine speed or load missing on many rows", "Knock retard on rows that cannot be placed", "Nothing restored"} {
			if w := findingText(p, title); w != "" {
				t.Errorf("%s: %q: %s", tc.name, title, w)
			}
		}
		if g := gainedAt(p)[[2]int{9, 9}]; g <= 0 {
			t.Errorf("%s: the cell at %.0f rpm and %.2f g/rev should be given timing back: %v; warnings: %v", tc.name, rpm, load, cellNames(base, gainedAt(p)), findings(p, Warn))
		}
		if n := p.Samples.Rejected["engine not running or no reading"]; n != 300 || p.Samples.Used != 600 {
			t.Errorf("%s: %d row(s) left out as \"engine not running or no reading\" and %d used, want 300 and 600: %+v", tc.name, n, p.Samples.Used, p.Samples)
		}
	}
}
