package autotune

import (
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// A hold on a fuel cell keeps fuel from coming out of it. It must not keep
// fuel from going in. A qualified wideband reads 8 % leaner than commanded
// for 30 s of steady power mode on one cell, with corrections switched on:
// the cell gets more fuel when that log is ticked alone, when an older log
// of the same cell without a wideband is ticked with it, and when the row
// times of the wideband log count as estimated.
func TestFuelIsAddedUnderAHold(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col = 8, 11
	pull := func(name string, lambda float64) *logdata.Log {
		cols := map[string]func(int) float64{
			logdata.RPM:          konst(fb.Y[row]),
			logdata.Load:         konst(fb.X[col]),
			logdata.TPS:          konst(100),
			logdata.ECT:          konst(90),
			logdata.LambdaTarget: konst(0.80),
			logdata.STFT:         konst(0),
			logdata.LTFT:         konst(0),
			logdata.O2Front:      konst(0.85),
			logdata.MAP:          konst(160),
			logdata.BoostTarget:  konst(165),
			logdata.Baro:         konst(100),
			logdata.InjDuty:      konst(55),
			logdata.Knock:        konst(0),
			logdata.FineKnock:    konst(0),
			logdata.IAM:          konst(1),
		}
		if lambda > 0 {
			cols[logdata.Lambda] = konst(lambda)
		}
		return handLog(name, 300, cols)
	}
	lean := func(name string) *logdata.Log { return pull(name, 0.80*1.08) }
	estimated := lean("wideband pull, row times estimated")
	estimated.TimeEstimated = true
	for _, tc := range []struct {
		name string
		logs []*logdata.Log
		hold string // what the cell is said to be held by; "" for any
	}{
		{"wideband log alone", []*logdata.Log{lean("wideband pull")}, ""},
		{"wideband log and a log of the same cell without a wideband", []*logdata.Log{lean("wideband pull"), pull("older pull", 0)}, "lacks a source-qualified wideband"},
		{"wideband log, row times estimated", []*logdata.Log{estimated}, "estimated timestamps"},
	} {
		opt := DefaultFuelOptions()
		opt.Correct = true
		p, err := Fuel(cal, tc.logs, opt)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		added := false
		for _, c := range p.Maps[0].Cells {
			if c.New < c.Old {
				t.Errorf("%s: fuel comes out of row %d col %d", tc.name, c.Row, c.Col)
			}
			if c.Row == row && c.Col == col && c.New > c.Old {
				added = true
			}
		}
		hold := p.Maps[0].Evidence[row][col].Hold
		if !added {
			t.Errorf("%s: the cell that ran 8 %% lean gets no fuel; hold %q; summary %s", tc.name, hold, p.Summary)
		}
		if !strings.Contains(hold, tc.hold) {
			t.Errorf("%s: hold on the cell %q, want it to name %q", tc.name, hold, tc.hold)
		}
		if !hasFinding(p.Findings, "Leaner than commanded under load") {
			t.Errorf("%s: the lean run is not reported: %v", tc.name, findings(p, Danger))
		}
	}
}

// The other direction stays held. A qualified wideband reads 8 % richer than
// commanded on the cell, and taking fuel out is switched on. Alone, that log
// takes fuel out. With a log of the same cell without a wideband ticked as
// well, the cell keeps its fuel, and the result says how many cells did.
func TestFuelIsNotTakenOutUnderAHold(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	const row, col = 8, 11
	pull := func(name string, lambda float64) *logdata.Log {
		cols := map[string]func(int) float64{
			logdata.RPM:          konst(fb.Y[row]),
			logdata.Load:         konst(fb.X[col]),
			logdata.TPS:          konst(100),
			logdata.ECT:          konst(90),
			logdata.LambdaTarget: konst(0.80),
			logdata.STFT:         konst(0),
			logdata.LTFT:         konst(0),
			logdata.O2Front:      konst(0.85),
			logdata.MAP:          konst(160),
			logdata.BoostTarget:  konst(165),
			logdata.Baro:         konst(100),
			logdata.InjDuty:      konst(55),
			logdata.Knock:        konst(0),
			logdata.FineKnock:    konst(0),
			logdata.IAM:          konst(1),
		}
		if lambda > 0 {
			cols[logdata.Lambda] = konst(lambda)
		}
		return handLog(name, 300, cols)
	}
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	out := func(logs ...*logdata.Log) (int, *Proposal) {
		p, err := Fuel(cal, logs, opt)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, c := range p.Maps[0].Cells {
			if c.New < c.Old {
				n++
			}
		}
		return n, p
	}
	if n, p := out(pull("wideband pull", 0.80*0.92)); n == 0 {
		t.Fatalf("control: a cell that ran 8 %% rich on a complete log loses no fuel: %s; warn %v", p.Summary, findings(p, Warn))
	}
	n, p := out(pull("wideband pull", 0.80*0.92), pull("older pull", 0))
	if n != 0 {
		t.Errorf("fuel comes out of %d cell(s) that a log without a wideband ran on under load", n)
	}
	if d := findingText(p, "Fuel changes held under load"); !strings.Contains(d, "read rich enough to lose fuel in this result, and keep it") {
		t.Errorf("the result does not say that a reduction was held: %q; summary %s", d, p.Summary)
	}
	if !strings.Contains(p.Summary, "read rich enough to lose fuel and keep it") {
		t.Errorf("summary: %s", p.Summary)
	}
}
