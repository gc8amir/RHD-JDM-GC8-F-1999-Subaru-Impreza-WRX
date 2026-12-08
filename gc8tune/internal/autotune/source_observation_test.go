package autotune

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The controller records one group each tick. Most groups read the commanded
// mixture. During the event the caller supplies every row written at that
// timestamp, including duplicate rows and rows from the controller alone.
type observationCapture struct {
	hz, ecuEvery    int
	start, duration int // ticks on the controller clock
	event           []sharedRow
	gap             bool // the link comes back on the first row of the event
	closedLoop      bool
}

func (c observationCapture) parse(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	base := cal.Table(model.FuelBase)
	volts := cal.Table(model.MAFScale).X[40]
	load, throttle, target := base.X[11], 100.0, .8
	if c.closedLoop {
		load, throttle, target = .45, 15, 1
	}
	engine := fmt.Sprintf("%.0f,%.3f,%g,90,%.3f,%.2f,0,0,0.88", base.Y[8], load, throttle, volts, target)
	controllerOnly := strings.Repeat(",", 8)
	var csv strings.Builder
	fmt.Fprintln(&csv, "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda),"+logdata.GapColumn)
	for i := 0; i < 16*c.hz; i++ {
		rows := []sharedRow{{i%c.ecuEvery == 0, fmt.Sprintf("%.2f", target)}}
		if i >= c.start && i < c.start+c.duration {
			rows = c.event
		}
		for j, row := range rows {
			fields := controllerOnly
			if row.ecu {
				fields = engine
			}
			mark := 0
			if c.gap && i == c.start && j == 0 {
				mark = 1
			}
			fmt.Fprintf(&csv, "%.8f,%s,%s,%d\n", float64(i)/float64(c.hz), fields, row.lambda, mark)
		}
	}
	l, err := logdata.ParseCSV("controller-events.csv", []byte(csv.String()), logdata.Options{})
	if err != nil || l.TimeEstimated {
		t.Fatalf("expected measured source time: %v", err)
	}
	return nominalMixtureProtection(l)
}

func observationReports(t *testing.T, cal *model.Cal, l *logdata.Log) (string, string, string) {
	t.Helper()
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	fuel, err := Fuel(cal, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	maf, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	if fuel.Changes() != 0 || maf.Changes() != 0 {
		t.Errorf("an on-target drive with warning-only peaks proposed %d fuel and %d MAF changes", fuel.Changes(), maf.Changes())
	}
	const veryLean = "Wideband read very lean in power mode"
	return findingText(fuel, "Leaner than commanded under load"), findingText(fuel, veryLean), findingText(maf, veryLean)
}

var (
	oneObservation = regexp.MustCompile(`(?i)\b(1|one|single) ([[:alpha:]-]+ ){0,3}(sample|reading|observation|moment|instant)\b`)
	uncertainDwell = regexp.MustCompile(`(?i)unknown|uncertain|not known|cannot (tell|determine|measure)|how long[^.]{0,25}(not|unknown)|duration[^.]{0,25}not`)
	claimedDwell   = regexp.MustCompile(`(?i)\bfor [0-9]+(\.[0-9]+)? s\b`)
)

func checkOneObservation(t *testing.T, detail, peak string, needsDuration bool) {
	t.Helper()
	if !strings.Contains(detail, peak) || !oneObservation.MatchString(detail) {
		t.Errorf("expected one observation with measured peak %s, got %q", peak, detail)
	}
	if needsDuration && (!uncertainDwell.MatchString(detail) || claimedDwell.MatchString(detail)) {
		t.Errorf("expected unknown duration for the isolated reading, got %q", detail)
	}
}

func TestControllerObservationAtDifferentRates(t *testing.T) {
	_, cal := synth(t)
	for _, hz := range []int{4, 8, 20} {
		for _, tc := range []struct {
			name, peak string
			length     int
		}{
			{"on target", "0.80", 1},
			{"moderately lean", "0.96", 1},
			{"very lean", "1.20", 1},
			{"sustained", "1.20", 2 * hz},
		} {
			t.Run(fmt.Sprintf("%dHz/%s", hz, tc.name), func(t *testing.T) {
				c := observationCapture{hz: hz, ecuEvery: 1, start: 8 * hz, duration: tc.length, event: []sharedRow{{true, tc.peak}}}
				general, severe, maf := observationReports(t, cal, knownMixtureSource(cal, c.parse(t, cal), .25))
				switch {
				case tc.peak == "0.80":
					if general != "" || severe != "" || maf != "" {
						t.Errorf("on-target drive reported lean: %q / %q / %q", general, severe, maf)
					}
				case tc.length > 1:
					for _, detail := range []string{general, severe} {
						if !strings.Contains(detail, "2.0 s") || !strings.Contains(detail, tc.peak) {
							t.Errorf("expected two sustained seconds and the measured peak, got %q", detail)
						}
					}
					if !strings.Contains(maf, tc.peak) {
						t.Errorf("missing sustained MAF peak, got %q", maf)
					}
				default:
					checkOneObservation(t, general, tc.peak, true)
					if tc.peak == "1.20" {
						checkOneObservation(t, severe, tc.peak, true)
						checkOneObservation(t, maf, tc.peak, false)
					}
				}
			})
		}
	}
}

func TestControllerObservationSourceGroups(t *testing.T) {
	_, cal := synth(t)
	// The ECU supplies 8 rows/s while the controller writes 32 groups/s.
	// The gap case puts the delay-corrected event in the previous recording.
	for _, tc := range []struct {
		name       string
		tick       int
		rows       []sharedRow
		conflict   bool
		gap        bool
		closedLoop bool
		unverified bool
	}{
		{name: "zero on ECU row", tick: 256, rows: []sharedRow{{true, "0"}, {false, "1.20"}}, conflict: true},
		{name: "zero on controller row", tick: 256, rows: []sharedRow{{false, "0"}, {true, "1.20"}}, conflict: true},
		{name: "repeated on ECU and controller rows", tick: 256, rows: []sharedRow{{true, "1.20"}, {false, "1.20"}}},
		{name: "between ECU rows", tick: 258, rows: []sharedRow{{false, "1.20"}}},
		{name: "first reading after gap", tick: 256, rows: []sharedRow{{true, "1.20"}}, gap: true},
		{name: "closed-loop engine", tick: 258, rows: []sharedRow{{false, "1.20"}}, closedLoop: true},
		{name: "unverified controller", tick: 258, rows: []sharedRow{{false, "1.20"}}, unverified: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := observationCapture{hz: 32, ecuEvery: 4, start: tc.tick, duration: 1, event: tc.rows, gap: tc.gap, closedLoop: tc.closedLoop}
			l := c.parse(t, cal)
			if !tc.unverified {
				l = knownMixtureSource(cal, l, .25)
			}
			if tc.conflict {
				value, _, high, qualified := l.WidebandEvidence(.25)
				row := slices.Index(l.Time, 7.75)
				if row < 0 || high[row] != 1.20 || !math.IsNaN(value[row]) || !math.IsNaN(qualified[row]) {
					t.Fatal("the conflicting source group must preserve the peak but supply no measurement for sizing or qualification")
				}
			}
			general, severe, maf := observationReports(t, cal, l)
			if tc.gap || tc.closedLoop || tc.unverified {
				if general != "" || severe != "" || maf != "" {
					t.Errorf("no eligible source and engine context for a power-mode finding: %q / %q / %q", general, severe, maf)
				}
				return
			}
			checkOneObservation(t, general, "1.20", true)
			checkOneObservation(t, severe, "1.20", true)
			checkOneObservation(t, maf, "1.20", false)
			if tc.tick == 258 {
				// 8.0625 s is the controller time, 7.8125 s the delay-corrected
				// time, and 7.75 s the nearest ECU sample. Quote the source.
				for _, detail := range []string{general, severe, maf} {
					if !strings.Contains(detail, "8.0625") {
						t.Errorf("the off-grid peak lost its measured controller time: %q", detail)
					}
				}
			}
		})
	}
}

// Two real instants may also land on one ECU row. There is an on-target
// controller observation between them, so they count twice with no timed run.
func TestControllerObservationsSharingAnECUSample(t *testing.T) {
	_, cal := synth(t)
	c := observationCapture{hz: 64, ecuEvery: 8, start: 513, duration: 1, event: []sharedRow{{false, "1.20"}}}
	l := c.parse(t, cal)
	// At 8.015625 and 8.046875 s the controller saw two lean readings.
	// Both are nearest the 7.75 s engine sample after correcting the delay.
	second := slices.Index(l.Time, 8.046875)
	if second < 0 {
		t.Fatal("second controller time missing")
	}
	l.Get(logdata.ControllerLambda)[second] = 1.20
	general, severe, maf := observationReports(t, cal, knownMixtureSource(cal, l, .25))
	two := regexp.MustCompile(`(?i)\b(2|two) ([[:alpha:]-]+ ){0,3}(sample|reading|observation|moment|instant)`)
	for _, detail := range []string{general, severe, maf} {
		if !two.MatchString(detail) || !strings.Contains(detail, "1.20") {
			t.Errorf("expected both distinct readings despite their shared engine sample, got %q", detail)
		}
	}
	for _, detail := range []string{general, severe} {
		if !uncertainDwell.MatchString(detail) || claimedDwell.MatchString(detail) {
			t.Errorf("an on-target observation separates the readings; their dwell remains unknown: %q", detail)
		}
	}
}
