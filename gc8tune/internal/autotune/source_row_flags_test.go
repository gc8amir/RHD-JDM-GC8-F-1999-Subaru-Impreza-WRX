package autotune

import (
	"fmt"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// What a verified wideband controller's reading does to the ECU polls it can
// belong to (fuelSourceRow in fuel_observations.go), as the fuelling check's
// result shows it: the cells that lose fuel or keep it, the findings and the
// reasons why samples were left out.

// rowFlagLine is one line of a log merged from the ECU's logger and a
// wideband controller: the controller's reading (empty for none) and, in a
// log with that column, the row time provenance (0 where empty). The ECU's
// fields go on the first line of a tick with a poll.
type rowFlagLine struct{ lambda, provenance string }

// rowFlagDrive is a drive logged at 32 lines a second for 30 s: cruise in
// closed loop, a pull at full throttle and 2.19 g/rev (fuel map column 11)
// from 5 s to 25 s, and cruise again. The ECU is polled every `every` ticks.
// poll gives the engine speed and the logged command of a poll in the pull
// (4000 rpm, fuel map row 8, and lambda 0.80 where it is nil); lines gives
// the controller's lines of a tick in the pull, which read 0.76 where it is
// nil. Outside the pull the controller reads 1.00.
type rowFlagDrive struct {
	every      int
	provenance bool
	poll       func(tick int) (rpm float64, command string)
	lines      func(tick int) []rowFlagLine
}

// rowFlagRich is the controller's line in the pull where nothing else is
// asked for: lambda 0.76, 5 % richer than the command of 0.80.
var rowFlagRich = []rowFlagLine{{lambda: "0.760"}}

func (d rowFlagDrive) log(t *testing.T, cal *model.Cal) *logdata.Log {
	t.Helper()
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	header := "Time (s),Engine speed (rpm),Engine load (g/rev),Throttle opening (%),Coolant temperature (C),MAF voltage (V),Lambda target (lambda),Long-term fuel trim (%),Short-term fuel trim (%),Front O2 sensor (V),AEM Lambda Ratio (lambda)"
	if d.provenance {
		header += ",Row time provenance"
	}
	var csv strings.Builder
	fmt.Fprintln(&csv, header)
	const hz = 32
	for tick := 0; tick < 30*hz; tick++ {
		at := float64(tick) / hz
		inPull := at >= 5 && at < 25
		ecu := ""
		if tick%d.every == 0 {
			if inPull {
				rpm, command := fb.Y[8], "0.800"
				if d.poll != nil {
					rpm, command = d.poll(tick)
				}
				ecu = fmt.Sprintf("%.0f,%.5f,100,90,%.5f,%s,0,0,0.88", rpm, fb.X[11], scale.X[40], command)
			} else {
				ecu = fmt.Sprintf("2500,0.80000,15,90,%.5f,1.000,0,%.2f,0.45", scale.X[20], 0.5*float64(tick%7-3)/3)
			}
		}
		lines := []rowFlagLine{{lambda: "1.000"}}
		if inPull {
			lines = rowFlagRich
			if d.lines != nil {
				lines = d.lines(tick)
			}
		}
		if len(lines) == 0 {
			if ecu == "" {
				continue
			}
			lines = []rowFlagLine{{}}
		}
		for n, line := range lines {
			fields := strings.Repeat(",", 8)
			if n == 0 && ecu != "" {
				fields = ecu
			}
			text := fmt.Sprintf("%.5f,%s,%s", at, fields, line.lambda)
			if d.provenance {
				p := line.provenance
				if p == "" {
					p = "0"
				}
				text += "," + p
			}
			fmt.Fprintln(&csv, text)
		}
	}
	l, err := logdata.ParseCSV("row-flags.csv", []byte(csv.String()), logdata.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return knownMixtureSource(cal, nominalMixtureProtection(l), 0)
}

// rowFlagFuel runs the fuelling check on one drive, with suggestions switched
// on and allowed to take fuel out.
func rowFlagFuel(t *testing.T, cal *model.Cal, d rowFlagDrive) *Proposal {
	t.Helper()
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	p, err := Fuel(cal, []*logdata.Log{d.log(t, cal)}, opt)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// rowFlagCommand is the command of the polls of rowFlagDrive: lambda 0.95 on
// the poll at the given tick, 0.80 on the others, all at 4000 rpm.
func rowFlagCommand(cal *model.Cal, at int) func(tick int) (float64, string) {
	return func(tick int) (float64, string) {
		if tick == at {
			return cal.Table(model.FuelBase).Y[8], "0.950"
		}
		return cal.Table(model.FuelBase).Y[8], "0.800"
	}
}

// Polls at 4 Hz command 0.80, but the poll at 20.25 s commands 0.95; the
// controller reads 0.76 at 32 Hz, but from the poll at 20 s to the one at
// 20.25 s it reads only lambda 1.20, at 20.094 s. Each of the two polls is
// judged by that reading: it is the nearest after the first and the nearest
// before the second. Against the nearer poll it is 50 % lean, against 0.95 only 26 %.
// User guide, "Fuelling check": "A reading more than 30 % leaner than
// commanded is not used to size a suggestion", and "Whether it is more than
// 30 % leaner need not agree: that, too, is judged against the nearer poll."
// So neither poll sizes anything; both are left out as leaner than can be
// used, and the reading is a serious finding.
func TestAReadingBeyondTheOutlierLimitAgainstTheNearerPollSizesNeitherPollJudgedByIt(t *testing.T) {
	_, cal := synth(t)
	f := rowFlagFuel(t, cal, rowFlagDrive{every: 8, poll: rowFlagCommand(cal, 648), lines: func(tick int) []rowFlagLine {
		switch {
		case tick == 643:
			return []rowFlagLine{{lambda: "1.200"}}
		case tick >= 640 && tick <= 648:
			return nil
		}
		return rowFlagRich
	}})
	if got := f.Samples.Rejected["power mode, leaner than can be used"]; got != 2 {
		t.Errorf("want both polls judged by lambda 1.20 left out as leaner than can be used, got %d (left out: %v)", got, f.Samples.Rejected)
	}
	if got := findingText(f, "Wideband read very lean in power mode"); !strings.Contains(got, "lambda 1.20 against 0.80 commanded") {
		t.Errorf("want lambda 1.20 against the nearer poll's 0.80 named in a serious finding, got %q", got)
	}
	if c := changed(f, 8, 11); c < 0 {
		t.Errorf("fuel taken out of the cell lambda 1.20 falls on: %+.2f %%", c)
	}
}

// Polls at 4 Hz command 0.80, but the poll at 20.25 s commands 0.95; from the
// poll at 20 s to that one the controller reads only lambda 0.90, at 20.19 s,
// which both polls are judged by. It is 12.5 % leaner than 0.80 and
// richer than 0.95: it says something different against each command. User
// guide, "Fuelling check": "Any other such reading is judged against neither
// poll. Where it is more than 4 % leaner than the command of a poll at 400
// rpm or more that is in power mode ... the report counts it under 'Wideband
// reading at a change of operating state'"; safety and limits, "What the
// analyses assume": "Any other such reading sizes nothing". So the warning
// counts it, and neither poll sizes anything from it: both are left out
// because the reading spans different operating states.
func TestAReadingThatSaysDifferentThingsAgainstTwoCommandsSizesNeitherPollJudgedByIt(t *testing.T) {
	_, cal := synth(t)
	f := rowFlagFuel(t, cal, rowFlagDrive{every: 8, poll: rowFlagCommand(cal, 648), lines: func(tick int) []rowFlagLine {
		switch {
		case tick == 646:
			return []rowFlagLine{{lambda: "0.900"}}
		case tick >= 640 && tick <= 648:
			return nil
		}
		return rowFlagRich
	}})
	if got := findingText(f, "Wideband reading at a change of operating state"); !strings.HasPrefix(got, "1 controller reading(s) ") || !strings.Contains(got, "lambda 0.90") {
		t.Errorf("want lambda 0.90 counted as a reading at a change of operating state, got %q", got)
	}
	if got := f.Samples.Rejected["controller reading spans different ECU operating states"]; got != 2 {
		t.Errorf("want both polls judged by lambda 0.90 left out, got %d (left out: %v)", got, f.Samples.Rejected)
	}
}

// Polls at 4 Hz: up to 20 s at 4400 rpm (fuel map row 9) commanding 0.80,
// from 20.25 s at 4000 rpm (row 8) commanding 0.95. The controller reads 0.76
// up to 20 s and 0.90 from 20.19 s on, nothing in between: every reading is
// richer than the command of its own stretch, but the two at 20.19 s and
// 20.22 s, nearer the 0.95 poll, are 12.5 % leaner than the 0.80 poll before
// them. User guide, "Fuelling check": such a reading "is judged against
// neither poll ... the report counts it under 'Wideband reading at a change
// of operating state' ... and no fuel is taken out of the cells of either
// poll"; safety and limits, "What the analyses assume": "It holds the cells or
// points of both polls against a reduction where it is lean against a poll in
// power mode outside the first and last 0.3 s of power mode". Without those
// two readings both cells lose fuel.
func TestAReadingLeanOnlyAgainstTheFartherPollKeepsTheFuelOfBothPollsCells(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	drive := func(between bool) rowFlagDrive {
		return rowFlagDrive{every: 8,
			poll: func(tick int) (float64, string) {
				if tick <= 640 {
					return fb.Y[9], "0.800"
				}
				return fb.Y[8], "0.950"
			},
			lines: func(tick int) []rowFlagLine {
				switch {
				case tick <= 640:
					return rowFlagRich
				case tick < 646, tick < 648 && !between:
					return nil
				}
				return []rowFlagLine{{lambda: "0.900"}}
			}}
	}
	if control := rowFlagFuel(t, cal, drive(false)); changed(control, 8, 11) >= 0 || changed(control, 9, 11) >= 0 {
		t.Fatalf("without the readings between the polls both cells should lose fuel: %+.2f %%, %+.2f %%", changed(control, 8, 11), changed(control, 9, 11))
	}
	f := rowFlagFuel(t, cal, drive(true))
	if got := findingText(f, "Wideband reading at a change of operating state"); !strings.HasPrefix(got, "2 controller reading(s) ") {
		t.Errorf("want the two readings counted at a change of operating state, got %q", got)
	}
	for _, cell := range [][2]int{{9, 11}, {8, 11}} {
		if c := changed(f, cell[0], cell[1]); c != 0 {
			t.Errorf("cell %v of a poll the reading can belong to changed by %+.2f %%", cell, c)
		}
	}
}

// The ECU is polled once a second, at 4000 rpm (fuel map row 8) except at
// 23 s, where it is at 4400 rpm (row 9). The poll at 24 s is the last of the
// pull, in the last 0.3 s of power mode. The controller reads lambda 1.00,
// 25 % leaner than commanded, at every one of its 31 readings between the
// polls at 23 s and 24 s, and 0.76 everywhere else, also at both polls'
// moments. User guide, "Fuelling check": "A sample taken ... in the first or
// last 0.3 s of power mode, counts where the lean readings last half a second
// or more at a stretch", and "Fuel is taken out of a cell only where the
// wideband data on it is complete. A cell keeps its fuel where ... the
// wideband read lean under load for half a second or more at a stretch ... A
// note counts those cells." The cell of the last poll keeps its fuel and the
// note counts it; without the lean stretch it loses fuel.
func TestALeanStretchBetweenPollsKeepsTheFuelOfTheLastPollsCell(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	drive := func(lean bool) rowFlagDrive {
		return rowFlagDrive{every: 32,
			poll: func(tick int) (float64, string) {
				if tick == 736 {
					return fb.Y[9], "0.800"
				}
				return fb.Y[8], "0.800"
			},
			lines: func(tick int) []rowFlagLine {
				if lean && tick > 736 && tick < 768 {
					return []rowFlagLine{{lambda: "1.000"}}
				}
				return rowFlagRich
			}}
	}
	if c := changed(rowFlagFuel(t, cal, drive(false)), 8, 11); c >= 0 {
		t.Fatalf("without the lean stretch the cell should lose fuel, changed by %+.2f %%", c)
	}
	f := rowFlagFuel(t, cal, drive(true))
	if got := findingText(f, "Leaner than commanded under load"); !strings.HasPrefix(got, "For 1.0 s under load") {
		t.Errorf("want the lean stretch of about a second reported, got %q", got)
	}
	if c := changed(f, 8, 11); c != 0 {
		t.Errorf("fuel taken out of the cell of the last poll after a lean stretch of a second: %+.2f %%", c)
	}
	if got := findingText(f, "Fuel left in where the wideband data is incomplete"); !strings.Contains(got, "on 1 the wideband read lean under load for 0.5 s or more at a stretch") {
		t.Errorf("want the note to count the cell kept for the lean stretch, got %q", got)
	}
}

// Polls at 4 Hz at 4000 rpm (fuel map row 8), but the one at 24.25 s at 4400
// rpm (row 9); the polls at 24.5 s and 24.75 s are the last 0.3 s of power
// mode. The controller reads 0.76 everywhere but at 24.34 s, between the
// poll at 24.25 s and the one at 24.5 s and nearer the first, where it reads
// lambda 1.20: 50 % leaner than commanded. User guide, "Fuelling check": "A
// reading more than 30 % leaner than commanded is not used to size a
// suggestion. No fuel is taken out of a cell it falls on, whatever the rest
// of that cell's readings average, and a serious warning gives the reading
// and where it was"; safety and limits, "What the analyses assume": "A
// verified reading under load that lies between two ECU polls (rows with the
// ECU's readings) can hold a reduction even where neither poll holds that
// reading." Where the engine ran at 24.34 s, between the poll at 4400 rpm and
// the one at 4000 rpm, is not in the log, so the reading can fall on the cells
// of both polls: the cell of the poll at 24.5 s, the farther one, keeps its
// fuel too, and the serious warning says so; without that reading the cell
// loses fuel.
func TestAVeryLeanReadingBetweenPollsKeepsTheFuelOfTheFartherPollsCellToo(t *testing.T) {
	_, cal := synth(t)
	fb := cal.Table(model.FuelBase)
	drive := func(lean bool) rowFlagDrive {
		return rowFlagDrive{every: 8,
			poll: func(tick int) (float64, string) {
				if tick == 776 {
					return fb.Y[9], "0.800"
				}
				return fb.Y[8], "0.800"
			},
			lines: func(tick int) []rowFlagLine {
				if lean && tick == 779 {
					return []rowFlagLine{{lambda: "1.200"}}
				}
				return rowFlagRich
			}}
	}
	if c := changed(rowFlagFuel(t, cal, drive(false)), 8, 11); c >= 0 {
		t.Fatalf("without the very lean reading the cell should lose fuel, changed by %+.2f %%", c)
	}
	f := rowFlagFuel(t, cal, drive(true))
	if c := changed(f, 8, 11); c != 0 {
		t.Errorf("fuel taken out of a cell lambda 1.20 falls on: %+.2f %%", c)
	}
	if got := findingText(f, "Wideband read very lean in power mode"); !strings.Contains(got, " 1 cell(s) that otherwise read rich keep their fuel because of this.") {
		t.Errorf("want the serious warning to count the cell that keeps its fuel because of lambda 1.20, got %q", got)
	}
}

// Polls at 4 Hz commanding 0.80; at the moment of the poll at 20 s two lines
// with its time read 0.76 and 0.78. Safety and limits, "What the analyses
// assume": "Rows written with the same time are one moment ...: a wideband
// reading on one of them counts for every sample that reads that moment, and
// where they read differently, none of them sizes anything." The poll is left
// out as an implausible reading, not as one without a second reading close
// by: it has two. (The user guide gives that reason, under "MAF sensor
// calibration", for a moment whose readings size nothing because one of them
// is 0 or below; for readings that differ it names none.)
func TestReadingsThatDifferAtAPollsMomentLeaveItOutAsImplausible(t *testing.T) {
	_, cal := synth(t)
	f := rowFlagFuel(t, cal, rowFlagDrive{every: 8, lines: func(tick int) []rowFlagLine {
		if tick == 640 {
			return []rowFlagLine{{lambda: "0.760"}, {lambda: "0.780"}}
		}
		return rowFlagRich
	}})
	if got := f.Samples.Rejected["implausible reading"]; got != 1 {
		t.Errorf("want the poll with two different readings left out as an implausible reading, got %d (left out: %v)", got, f.Samples.Rejected)
	}
	if got := f.Samples.Rejected["power mode, no second wideband reading close by"]; got != 0 {
		t.Errorf("a poll with two readings at its moment left out for want of a second reading: %d", got)
	}
}

// Polls at 4 Hz commanding 0.80, in a log with a Row time provenance column.
// The poll at 20 s holds no reading; the only reading at its moment is 0.76
// on a controller line written with its time and marked I: the source
// timestamp was missing and the importer placed the line. User guide, "Which
// logs work", Row time provenance: "The wideband peak can count as an
// observation, but the controller time and its duration remain uncertain";
// "Fuelling check" counts such an interpolated controller time with an
// assumed one ("An assumed or interpolated controller time can count toward
// a warning and contributes zero measured seconds"); for a reading whose time
// is an assumption: "The airflow and fuelling analyses size nothing from it
// and count the sample as above; to the rules that hold a change ('The
// readings on a row') the row lacks a wideband reading"; safety and limits,
// "What the analyses assume": "Only the existing qualified, time-aligned
// samples can size changes." The poll is left out as a row whose time is
// assumed and the cell keeps its fuel for want of a reading; with the line
// marked 0 the cell loses fuel.
func TestAPollReadOnlyByAReadingWithAnUncertainTimeSizesNothing(t *testing.T) {
	_, cal := synth(t)
	drive := func(flag string) rowFlagDrive {
		return rowFlagDrive{every: 8, provenance: true, lines: func(tick int) []rowFlagLine {
			if tick == 640 {
				return []rowFlagLine{{}, {lambda: "0.760", provenance: flag}}
			}
			return rowFlagRich
		}}
	}
	if c := changed(rowFlagFuel(t, cal, drive("0")), 8, 11); c >= 0 {
		t.Fatalf("with the line's time read from the log the cell should lose fuel, changed by %+.2f %%", c)
	}
	f := rowFlagFuel(t, cal, drive("I"))
	if got := f.Samples.Rejected[timeAssumed]; got != 1 {
		t.Errorf("want the poll read only by the reading marked I left out as %q, got %d (left out: %v)", timeAssumed, got, f.Samples.Rejected)
	}
	if c := changed(f, 8, 11); c != 0 {
		t.Errorf("fuel taken out of a cell whose poll is read only by a reading of uncertain time: %+.2f %%", c)
	}
	if got := f.Maps[0].Evidence[8][11].Hold; !strings.HasPrefix(got, "qualified wideband or logged commanded lambda is missing") {
		t.Errorf("want the cell held for want of a qualified reading, got %q", got)
	}
}
