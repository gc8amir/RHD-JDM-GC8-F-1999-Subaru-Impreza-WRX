package autotune

import (
	"math"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Line 23cl. A run of lean samples that ended at a sample showing the
// condition was over lost the time of the samples before it that said
// nothing. A lean stretch of half a second at the start of power mode whose
// last poll lacked its commanded mixture or its long-term trim counted
// 0.375 s, so the MAF analysis took airflow out of the point the stretch lay
// on. In the fuelling check such a poll's reading, compared with the leanest
// mixture the ECU can have commanded and not that far lean of it, ended the
// stretch: with corrections and leaner suggestions switched on, fuel came out
// of the cell the stretch lay on. The same drive with the poll complete, or
// left out of the log, keeps both.

func TestARunEndedAtASampleCountsTheTimeOfTheSamplesBeforeIt(t *testing.T) {
	const dt = 0.125
	at := func(i int) float64 { return float64(i) * dt }
	for _, tc := range []struct {
		name string
		rows []int   // the samples of the run, dt apart
		end  float64 // the time of the sample that ends it; NaN: a break in the recording
		next int     // that sample
		long bool
	}{
		{"three samples, ended at the next", []int{0, 1, 2}, at(3), 3, false},
		{"three samples and one that says nothing", []int{0, 1, 2}, at(4), 4, true},
		{"three samples and one that says nothing, ended by a break", []int{0, 1, 2}, math.NaN(), 4, false},
		{"one sample in the middle and one at the end say nothing", []int{0, 2}, at(4), 4, true},
		{"half a second of silence before the end", []int{0, 1}, 0.75, 6, true},
		{"more than half a second of silence before the end", []int{0, 1}, 0.75 + 1e-5, 6, false},
		// The sample after the last one of the run stands for itself: a
		// pause before it is no silence of samples that said nothing.
		{"a pause before the next sample", []int{0, 1, 2}, at(3) + 0.2, 3, false},
	} {
		var s spell
		var got []bool
		for _, i := range tc.rows {
			s.add(i, at(i), dt, func(long bool) { got = append(got, long) })
		}
		if math.IsNaN(tc.end) {
			s.end()
		} else {
			s.endAt(tc.next, tc.end)
		}
		if len(got) != len(tc.rows) {
			t.Fatalf("%s: %d of %d samples settled", tc.name, len(got), len(tc.rows))
		}
		for _, long := range got {
			if long != tc.long {
				t.Errorf("%s: settled as long %v, want %v", tc.name, long, tc.long)
				break
			}
		}
		// A run that has ended settles nothing more.
		s.endAt(tc.next+1, at(tc.next+1))
		if len(got) != len(tc.rows) {
			t.Errorf("%s: settled again after it ended", tc.name)
		}
	}
	// A sample that stands for longer than the time to the sample that
	// ends the run, as one does that shares its time with the row after
	// it (prepare): the run is not shortened by that sample.
	var s spell
	long := false
	s.add(0, 0, 0.5, func(l bool) { long = l })
	s.endAt(2, 0.25)
	if !long {
		t.Error("a run of one sample standing for half a second was shortened by the sample that ends it")
	}
}

type stretchRow map[string]float64

// stretchDrive is a drive logged 8 times a second: cruise until row 80; a
// steady pull from row 80 to 119 that reads 5 % rich, which asks for less
// airflow at MAF point 30 and for less fuel in cell [8 11]; cruise; then a
// second pull from row 136 whose first four rows read 8 % lean (lambda 0.864
// against 0.80): half a second of lean readings at the start of power mode,
// rows 136 to 138 on point 30 and cell [8 11], row 139 on point 34 and cell
// [9 11]. From row 140 the pull reads rich on point 34 for 2.5 s; cruise
// from row 160.
func stretchDrive(cal *model.Cal) []stretchRow {
	fb, scale := cal.Table(model.FuelBase), cal.Table(model.MAFScale)
	cruise := func(i int) stretchRow {
		return stretchRow{logdata.RPM: 2500, logdata.Load: 0.8, logdata.TPS: 15, logdata.ECT: 90, logdata.MAFVolts: scale.X[20],
			logdata.LambdaTarget: 1, logdata.LTFT: 0, logdata.STFT: .5 * math.Sin(float64(i)), logdata.Lambda: 1, logdata.O2Front: 0.45,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.MAP: 60, logdata.BoostTarget: 99, logdata.Baro: 100, logdata.InjDuty: 20}
	}
	pull := func(rpm float64, point int, lambda float64) stretchRow {
		return stretchRow{logdata.RPM: rpm, logdata.Load: fb.X[11], logdata.TPS: 100, logdata.ECT: 90, logdata.MAFVolts: scale.X[point],
			logdata.LambdaTarget: .8, logdata.LTFT: 0, logdata.STFT: 0, logdata.Lambda: lambda, logdata.O2Front: 0.88,
			logdata.Knock: 0, logdata.FineKnock: 0, logdata.IAM: 1, logdata.MAP: 140, logdata.BoostTarget: 145, logdata.Baro: 100, logdata.InjDuty: 45}
	}
	var rows []stretchRow
	for i := 0; i < 200; i++ {
		switch {
		case i >= 80 && i < 120:
			rows = append(rows, pull(fb.Y[8], 30, .76))
		case i >= 136 && i < 139:
			rows = append(rows, pull(fb.Y[8], 30, .864))
		case i == 139:
			rows = append(rows, pull(fb.Y[9], 34, .864))
		case i >= 140 && i < 160:
			rows = append(rows, pull(fb.Y[8], 34, .76))
		default:
			rows = append(rows, cruise(i))
		}
	}
	return rows
}

// stretchLog makes a log of rows with the fields named in blank emptied on
// the rows given, and with the rows in leave left out.
func stretchLog(cal *model.Cal, rows []stretchRow, blank map[int][]string, leave map[int]bool) *logdata.Log {
	l := &logdata.Log{Name: "stretch"}
	var keep []stretchRow
	for i, r := range rows {
		if leave[i] {
			continue
		}
		c := stretchRow{}
		for k, v := range r {
			c[k] = v
		}
		for _, k := range blank[i] {
			c[k] = math.NaN()
		}
		keep = append(keep, c)
		l.Time = append(l.Time, float64(i)*0.125)
	}
	l.Gap = make([]bool, len(keep))
	for _, info := range logdata.Known {
		if _, ok := rows[0][info.Key]; !ok {
			continue
		}
		d := make([]float64, len(keep))
		for i, r := range keep {
			d[i] = r[info.Key]
		}
		l.Add(&logdata.Channel{Name: info.Name, Key: info.Key, Units: info.Units, SrcUnits: info.Units, Data: d})
	}
	return knownMixtureSource(cal, l, 0)
}

// stretchCase is a variant of the drive: what is changed on it, and the
// fields emptied or the rows left out.
type stretchCase struct {
	name  string
	edit  func(rows []stretchRow)
	blank map[int][]string
	leave map[int]bool
}

// ended are the ways the stretch can end after row 139: at a reading that
// is not lean (the drive as it is), at a sample of closed loop, at one that
// is not lean whose long-term trim is not in the log, and at a stopped
// engine.
func stretchEnds(cal *model.Cal) []stretchCase {
	scale := cal.Table(model.MAFScale)
	return []stretchCase{
		{name: "ended by a rich reading"},
		{name: "ended by closed loop", edit: func(rows []stretchRow) {
			for i := 140; i < 160; i++ {
				rows[i] = rows[160]
			}
		}},
		{name: "ended by a rich reading without the long-term trim", blank: map[int][]string{140: {logdata.LTFT}}},
		{name: "ended by a stopped engine", edit: func(rows []stretchRow) {
			c := stretchRow{}
			for k, v := range rows[140] {
				c[k] = v
			}
			c[logdata.RPM], c[logdata.MAFVolts] = 0, scale.X[0]
			rows[140] = c
		}},
	}
}

// partial are the ways row 139, the last of the stretch, can say nothing
// about it, with the row complete and left out of the log as controls.
var partial = []stretchCase{
	{name: "complete"},
	{name: "without the commanded mixture", blank: map[int][]string{139: {logdata.LambdaTarget}}},
	{name: "without the long-term trim", blank: map[int][]string{139: {logdata.LTFT}}},
	{name: "left out", leave: map[int]bool{139: true}},
}

// build gives the drive with an end and a row 139 as given.
func build(cal *model.Cal, end, row stretchCase) *logdata.Log {
	rows := stretchDrive(cal)
	if end.edit != nil {
		end.edit(rows)
	}
	blank := map[int][]string{}
	for i, k := range end.blank {
		blank[i] = append(blank[i], k...)
	}
	for i, k := range row.blank {
		blank[i] = append(blank[i], k...)
	}
	return stretchLog(cal, rows, blank, row.leave)
}

func TestAMAFPointKeepsItsAirflowWhereTheLastPollOfALeanStretchSaysNothing(t *testing.T) {
	_, cal := synth(t)
	for _, end := range stretchEnds(cal) {
		// The same drive without the lean readings takes airflow out of
		// point 30.
		rows := stretchDrive(cal)
		if end.edit != nil {
			end.edit(rows)
		}
		for i := 136; i < 140; i++ {
			rows[i][logdata.Lambda] = .80
		}
		p, err := MAF(cal, []*logdata.Log{stretchLog(cal, rows, end.blank, nil)}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		if c := changed(p, 0, 30); c > -1 {
			t.Fatalf("%s, no lean readings: point 30 changed by %+.2f %%, want airflow taken out", end.name, c)
		}
		for _, row := range partial {
			p, err := MAF(cal, []*logdata.Log{build(cal, end, row)}, DefaultMAFOptions())
			if err != nil {
				t.Fatal(err)
			}
			if c := changed(p, 0, 30); c != 0 {
				t.Errorf("%s, row 139 %s: point 30 changed by %+.2f %%, want it kept", end.name, row.name, c)
			}
		}
	}
}

func TestTheFuellingCheckKeepsFuelWhereTheLastPollOfALeanStretchCannotBeJudged(t *testing.T) {
	_, cal := synth(t)
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	rows := []stretchCase{
		partial[0],
		partial[1],
		{name: "without the commanded mixture and the throttle", blank: map[int][]string{139: {logdata.LambdaTarget, logdata.TPS}}},
		partial[3],
	}
	for _, end := range stretchEnds(cal) {
		if end.name == "ended by a rich reading without the long-term trim" {
			continue // the fuelling check judges that reading as any other
		}
		drive := stretchDrive(cal)
		if end.edit != nil {
			end.edit(drive)
		}
		for i := 136; i < 140; i++ {
			drive[i][logdata.Lambda] = .80
		}
		p, err := Fuel(cal, []*logdata.Log{stretchLog(cal, drive, nil, nil)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if c := changed(p, 8, 11); c > -1 {
			t.Fatalf("%s, no lean readings: cell [8 11] changed by %+.2f %%, want fuel taken out", end.name, c)
		}
		for _, row := range rows {
			p, err := Fuel(cal, []*logdata.Log{build(cal, end, row)}, opt)
			if err != nil {
				t.Fatal(err)
			}
			if c := changed(p, 8, 11); c != 0 {
				t.Errorf("%s, row 139 %s: cell [8 11] changed by %+.2f %%, want it kept", end.name, row.name, c)
			}
		}
	}
}

// The same with the stretch 32.5 % lean (lambda 1.06 against 0.80), leaner
// than a correction can be sized from. Compared with stoichiometric, the
// leanest mixture the ECU can have commanded there, row 139 without its
// commanded mixture reads 6 % lean: lean, but not far leaner than commanded
// as far as can be told. It does not end the stretch of far leaner readings
// either: the cell keeps its fuel as one on which the wideband read far
// leaner than commanded, as with row 139 complete or left out, and not only
// as one on which it read lean for a while (which the finding on cells that
// keep their fuel for incomplete wideband data would count).
func TestAVeryLeanStretchKeepsItsCellsWhereItsLastPollCannotBeJudged(t *testing.T) {
	_, cal := synth(t)
	opt := DefaultFuelOptions()
	opt.Correct, opt.AllowLeaner = true, true
	for _, row := range []stretchCase{partial[0], partial[1], partial[3]} {
		rows := stretchDrive(cal)
		for i := 136; i < 140; i++ {
			rows[i][logdata.Lambda] = 1.06
		}
		p, err := Fuel(cal, []*logdata.Log{stretchLog(cal, rows, row.blank, row.leave)}, opt)
		if err != nil {
			t.Fatal(err)
		}
		if c := changed(p, 8, 11); c != 0 {
			t.Errorf("row 139 %s: cell [8 11] changed by %+.2f %%, want it kept", row.name, c)
		}
		for _, f := range p.Findings {
			if f.Title == "Fuel left in where the wideband data is incomplete" {
				t.Errorf("row 139 %s: the cell is counted as one that keeps its fuel for incomplete wideband data: %s", row.name, f.Detail)
			}
		}
	}
}
