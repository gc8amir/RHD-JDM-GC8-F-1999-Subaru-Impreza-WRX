package autotune

import (
	"math"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// "No knock activity" is said of a drive that was read in full. A log with
// rows that hold no engine speed or no load is not read in full: those rows
// cannot be placed on the spark maps, so no knock event is found on them,
// whatever the knock retard reads there. The summary and the finding used
// to say "No knock activity" and "the feedback retard never stepped back in
// these logs" all the same, beside a warning that says the opposite.
func TestAQuietKnockResultSaysWhatItLeavesOutWhenRowsCannotBePlaced(t *testing.T) {
	_, cal := synth(t)
	base := cal.Table(model.SparkBase)
	// Sixty seconds at 4400 rpm and 1.94 g/rev with every reading in place,
	// except where a case says otherwise.
	drive := func(name string, cols map[string]func(i int) float64) *logdata.Log {
		c := map[string]func(i int) float64{
			logdata.RPM:       konst(base.Y[9]),
			logdata.Load:      konst(base.X[9]),
			logdata.TPS:       konst(70),
			logdata.ECT:       konst(90),
			logdata.Knock:     konst(0),
			logdata.FineKnock: konst(0),
			logdata.IAM:       konst(1),
		}
		for k, f := range cols {
			if f == nil {
				delete(c, k)
				continue
			}
			c[k] = f
		}
		return handLog(name, 600, c)
	}
	at := func(from, to int, v, otherwise float64) func(i int) float64 {
		return func(i int) float64 {
			if i >= from && i < to {
				return v
			}
			return otherwise
		}
	}
	nan := math.NaN()
	complete := drive("complete", nil)

	// The control: a quiet drive read in full.
	p, err := Knock(cal, nil, []*logdata.Log{complete}, DefaultKnockOptions())
	if err != nil {
		t.Fatal(err)
	}
	if p.Summary != "No knock activity; no change suggested." || !strings.Contains(findingText(p, "No knock events"), "never stepped back in these logs") {
		t.Fatalf("a quiet drive read in full: summary %q, finding %q", p.Summary, findingText(p, "No knock events"))
	}

	for _, tc := range []struct {
		name    string
		logs    []*logdata.Log
		summary string   // the whole summary
		finding []string // each is part of the "No knock events" finding
	}{
		{
			"the knock retard reads -2.1° on three rows without engine speed",
			[]*logdata.Log{drive("drive", map[string]func(i int) float64{
				logdata.RPM:   at(100, 103, nan, base.Y[9]),
				logdata.Knock: at(100, 103, -2.1, 0),
			})},
			"No knock found in the readings that could be used; knock retard was read on rows that cannot be placed, see the warnings. No change suggested.",
			[]string{"on the rows that can be placed on the spark maps", "the ECU was holding timing back there", "see \"Knock retard on rows that cannot be placed\""},
		},
		{
			"the fine knock learning reads -1.4° on one row without load",
			[]*logdata.Log{drive("drive", map[string]func(i int) float64{
				logdata.Load:      at(300, 301, nan, base.X[9]),
				logdata.FineKnock: at(300, 301, -1.4, 0),
			})},
			"No knock found in the readings that could be used; knock retard was read on rows that cannot be placed, see the warnings. No change suggested.",
			[]string{"on the rows that can be placed on the spark maps", "the ECU was holding timing back there"},
		},
		{
			"engine speed is missing on one row in five, with no retard anywhere",
			[]*logdata.Log{drive("drive", map[string]func(i int) float64{
				logdata.RPM: func(i int) float64 {
					if i%5 == 0 {
						return nan
					}
					return base.Y[9]
				},
			})},
			"No knock found in the readings that could be used; rows were left out, see the warnings. No change suggested.",
			[]string{"on the rows that can be placed on the spark maps", "More than one row in ten holds no engine speed or no load and was left out", "see \"Engine speed or load missing on many rows\""},
		},
		{
			"retard on rows without engine speed, a knock reading on two rows in three, and a second log without knock columns",
			[]*logdata.Log{
				drive("drive", map[string]func(i int) float64{
					logdata.RPM: at(100, 103, nan, base.Y[9]),
					logdata.Knock: func(i int) float64 {
						switch {
						case i >= 100 && i < 103:
							return -2.1
						case i%3 == 0:
							return nan
						}
						return 0
					},
				}),
				drive("other drive", map[string]func(i int) float64{logdata.Knock: nil, logdata.FineKnock: nil}),
			},
			"No knock found in the readings that could be used; rows were left out, knock retard was read on rows that cannot be placed and 1 ticked log(s) could not be used at all, see the warnings. No change suggested.",
			[]string{"Rows without a knock reading, or with one above zero, were left out", "the ECU was holding timing back there", "Nothing is known about the drive in other drive"},
		},
	} {
		p, err := Knock(cal, nil, tc.logs, DefaultKnockOptions())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if ev := knockEvents(p); len(ev) != 0 || len(p.Maps[0].Cells) != 0 {
			t.Fatalf("%s: this drive should bring no event and no change: %d event(s), %d cell(s) changed", tc.name, len(ev), len(p.Maps[0].Cells))
		}
		if p.Summary != tc.summary {
			t.Errorf("%s:\n the summary is %q\n         want %q", tc.name, p.Summary, tc.summary)
		}
		d := findingText(p, "No knock events")
		if strings.Contains(d, "never stepped back") {
			t.Errorf("%s: \"never\" is more than the log shows: %s", tc.name, d)
		}
		for _, want := range tc.finding {
			if !strings.Contains(d, want) {
				t.Errorf("%s: the finding \"No knock events\" does not say %q: %s", tc.name, want, d)
			}
		}
	}
}
