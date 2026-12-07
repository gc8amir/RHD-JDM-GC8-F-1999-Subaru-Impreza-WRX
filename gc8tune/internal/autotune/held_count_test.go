package autotune

import (
	"regexp"
	"strconv"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
	"gc8tune/internal/sim"
)

// The summary of the ignition analysis says how many cells would have got
// timing back and are held. It has to count every such cell: those held by
// what the logs show at the cell's engine speed (against.go) and those held
// only by the readings on the rows of the cell (protection_evidence.go). On
// this drive, with a wideband, most held cells are of the second kind: the
// ECU commanded the stoichiometric mixture under light boost on them.
func TestTheIgnitionSummaryCountsEveryHeldCell(t *testing.T) {
	_, ref := synth(t)
	_, low := synth(t)
	sb := low.Table(model.SparkBase)
	for r := range sb.Z {
		for c := range sb.Z[r] {
			sb.Z[r][c] -= 2
		}
	}
	tr := sim.DefaultTruth()
	tr.Wideband = true
	l := sim.NewEngine(low, tr, 62).Drive("drive", sim.MixedDrive(4))
	info, _ := logdata.InfoFor(logdata.InjDuty)
	duty := make([]float64, l.Len())
	for i := range duty {
		duty[i] = 55
	}
	l.Add(&logdata.Channel{Name: info.Name, Key: logdata.InjDuty, Units: info.Units, SrcUnits: info.Units, Data: duty})
	opt := DefaultKnockOptions()
	opt.Advance = true
	p, err := Knock(low, ref, []*logdata.Log{l}, opt)
	if err != nil {
		t.Fatal(err)
	}
	cells := map[[2]int]bool{}
	onlyRows := 0
	for _, m := range p.Maps {
		for _, h := range m.Held {
			cell := [2]int{h.Row, h.Col}
			if cells[cell] {
				continue
			}
			cells[cell] = true
			if len(h.Why) == 1 && h.Why[0].Log == "" {
				onlyRows++
			}
		}
	}
	if onlyRows == 0 {
		t.Fatalf("the drive should hold cells by the readings on their rows alone; held: %d, summary: %s", len(cells), p.Summary)
	}
	m := regexp.MustCompile(`(\d+) cell\(s\) would have got timing back and are held`).FindStringSubmatch(p.Summary)
	if m == nil {
		t.Fatalf("the summary does not say how many cells are held: %s", p.Summary)
	}
	if n, _ := strconv.Atoi(m[1]); n != len(cells) {
		t.Errorf("the summary counts %d held cell(s), the maps list %d (%d of them held by the readings on their rows alone): %s", n, len(cells), onlyRows, p.Summary)
	}
}
