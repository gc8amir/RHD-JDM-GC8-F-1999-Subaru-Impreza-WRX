package autotune

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// multiplierCSV writes a pull at 2.2 g/rev, ten rows a second, whose column
// for the ignition advance multiplier has the header given and holds the
// reading iam(i) on row i.
func multiplierCSV(t *testing.T, header string, rows int, iam func(i int) string) *logdata.Log {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("Time (s),Engine Speed (rpm),Engine Load (g/rev),Throttle Opening Angle (%),Coolant Temperature (C),Feedback Knock Correction (deg),Fine Learning Knock Correction (deg)," + header + "\r\n")
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&b, "%.1f,%.0f,%.2f,100,90,0,0,%s\r\n", float64(i)*0.1, 4000+5*float64(i), 2.2, iam(i))
	}
	l, err := logdata.ParseCSV("pull.csv", b.Bytes(), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// projectLAMBDA writes the multiplier under "Ignition Advance Multiplier"
// with no unit and as a fraction of 1. A drop in such a column is reported as
// a drop, and the log does not count as one that lacks the channel.
func TestTheLoggersMultiplierColumnWithoutAUnitIsRead(t *testing.T) {
	_, cal := synth(t)
	l := multiplierCSV(t, "Ignition Advance Multiplier", 120, func(i int) string {
		if i >= 60 {
			return "0.5"
		}
		return "1"
	})
	if got := l.EvidenceIAM(); got == nil {
		t.Fatal("the logger's own column does not count as a reading of the multiplier")
	}
	p, err := Knock(cal, nil, []*logdata.Log{l}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	if d := findingText(p, "Ignition advance multiplier dropped"); !strings.Contains(d, "0.50") {
		t.Errorf("a multiplier that fell to 0.5 is not reported: %q; findings %v %v", d, findings(p, Danger), findings(p, Warn))
	}
	if strings.Contains(p.Summary, "No knock activity") || !strings.Contains(p.Summary, "read as low as 0.50") {
		t.Errorf("the summary of a result with a dropped multiplier: %s", p.Summary)
	}
	for _, title := range []string{"IAM not logged", "Advance multiplier of unknown scale"} {
		if d := findingText(p, title); d != "" {
			t.Errorf("%q is said of a log that holds the multiplier as a fraction: %s", title, d)
		}
	}
}

// A column that names no scale the program knows and reads above 1, or that
// calls itself a count or a raw value, is shown and proves nothing: the
// result names it, says whether it moved, does not say the channel is
// missing, and restores no timing.
func TestAMultiplierOfUnknownScaleIsNamedAndClearsNothing(t *testing.T) {
	steady := func(v string) func(int) string { return func(int) string { return v } }
	falls := func(from, to string) func(int) string {
		return func(i int) string {
			if i >= 60 {
				return to
			}
			return from
		}
	}
	cases := []struct {
		name, header string
		iam          func(int) string
		severity     string
		says         string
	}{
		{"a raw value that stays", "IAM (raw)", steady("16"), Warn, "It read the same on every row."},
		{"a raw value that falls", "IAM (raw)", falls("16", "8"), Danger, "Its readings are not all the same"},
		{"no unit and above 1, steady", "Ignition Advance Multiplier", steady("16"), Warn, "It read the same on every row."},
		{"no unit and above 1, falling", "Ignition Advance Multiplier", falls("16", "8"), Danger, "Its readings are not all the same"},
		{"a count that stays at 1", "IAM (count)", steady("1"), Warn, "It read the same on every row."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Timing 2° below the reference, so that there is something to
			// give back if the log were taken as clean.
			_, ref := synth(t)
			_, cal := synth(t)
			sb := cal.Table(model.SparkBase)
			for r := range sb.Z {
				for col := range sb.Z[r] {
					sb.Z[r][col] -= 2
				}
			}
			l := multiplierCSV(t, c.header, 120, c.iam)
			if got := l.EvidenceIAM(); got != nil {
				t.Fatalf("a column of unknown scale counts as a reading of the multiplier: %v", got[:3])
			}
			opt := DefaultKnockOptions()
			opt.Advance = true
			p, err := Knock(cal, ref, []*logdata.Log{l}, opt)
			if err != nil {
				t.Fatal(err)
			}
			var found *Finding
			for i := range p.Findings {
				if p.Findings[i].Title == "Advance multiplier of unknown scale" {
					found = &p.Findings[i]
				}
			}
			if found == nil {
				t.Fatalf("the column is not named; findings %v %v %v", findings(p, Danger), findings(p, Warn), findings(p, Info))
			}
			if found.Severity != c.severity {
				t.Errorf("severity %s, want %s: %s", found.Severity, c.severity, found.Detail)
			}
			if !strings.Contains(found.Detail, c.says) || !strings.Contains(found.Detail, "pull.csv") {
				t.Errorf("the finding does not say %q of pull.csv: %s", c.says, found.Detail)
			}
			if d := findingText(p, "IAM not logged"); d != "" {
				t.Errorf("the log is said to lack the multiplier, and it holds a column for it: %s", d)
			}
			for _, m := range p.Maps {
				for _, cell := range m.Cells {
					if cell.New > cell.Old {
						t.Fatalf("timing went up on %s row %d col %d (%.2f to %.2f) with a multiplier of unknown scale", m.MapID, cell.Row, cell.Col, cell.Old, cell.New)
					}
				}
			}
			if d := findingText(p, "Nothing restored"); !strings.Contains(d, "ignition advance multiplier at its maximum") {
				t.Errorf("the result does not say that nothing is restored for want of the multiplier: %q", d)
			}
			moved := c.severity == Danger
			if got := strings.Contains(p.Summary, "did not read the same on every row"); got != moved {
				t.Errorf("the multiplier moved: %v; the summary says so: %v: %s", moved, got, p.Summary)
			}
			if got := strings.Contains(p.Summary, "No knock activity"); got == moved {
				t.Errorf("the multiplier moved: %v; the summary reads \"No knock activity\": %v: %s", moved, got, p.Summary)
			}
		})
	}
}
