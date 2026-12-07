package autotune

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// The owner's list of stretches whose clock is disturbed (Codex's issue 13 of
// the companion repository): the airflow analysis takes no sample from a
// stretch the list names. Codex found that the analysis took 328 samples
// from such stretches of the owner's logs and that seven proposed cells
// changed when they were taken out by hand. The drive here is made up: 400
// rows of closed-loop cruising, ten to the second, whose rows 151 to 250 (as
// the list counts them) lie at another point of the curve with other trims
// and carry a clock that jumped a quarter of an hour ahead.
//
// With the list, the result is the result on the file with the stretch
// taken out and a pause marked in its place: the same samples used, the
// same cells changed to the same values. Without the list the stretch's
// trims count. A file the list does not name, in the same layout, comes out
// as it does without the list.
func TestClockExclusionListGivesTheAirflowAnalysisNothingFromItsStretch(t *testing.T) {
	_, cal := synth(t)
	x := cal.Table(model.MAFScale).X
	inStretch := func(i int) bool { return i >= 150 && i < 250 }
	drive := func(trim float64) string {
		l := handLog("drive", 400, map[string]func(int) float64{
			logdata.MAFVolts: func(i int) float64 {
				if inStretch(i) {
					return x[34]
				}
				return x[30]
			},
			logdata.STFT: func(i int) float64 {
				if inStretch(i) {
					return -9 + math.Sin(float64(i))
				}
				return trim + 2*math.Sin(float64(i)*0.5)
			},
			logdata.LTFT: konst(0), logdata.ECT: konst(90),
			logdata.RPM: konst(2500), logdata.TPS: konst(12), logdata.LambdaTarget: konst(1),
		})
		var b bytes.Buffer
		if err := logdata.WriteCSV(&b, l); err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSuffix(b.String(), "\r\n"), "\r\n")
		for d := 151; d <= 250; d++ {
			ln := lines[d]
			lines[d] = strconv.FormatFloat(900+float64(d-1)*0.1, 'f', 3, 64) + ln[strings.IndexByte(ln, ','):]
		}
		return strings.Join(lines, "\r\n") + "\r\n"
	}
	file := drive(6)
	list, err := logdata.ReadClockExclusions([]byte(fmt.Sprintf(`{"formatVersion":1,"files":{"%x":{"dataRowCount":400,"exclude":[{"firstDataRow":151,"lastDataRow":250}]}}}`, sha256.Sum256([]byte(file)))))
	if err != nil {
		t.Fatal(err)
	}
	read := func(name, f string, list *logdata.ClockExclusions) *logdata.Log {
		t.Helper()
		l, err := logdata.ParseCSV(name, []byte(f), logdata.Options{ClockExclusions: list})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	run := func(l *logdata.Log) *Proposal {
		t.Helper()
		p, err := MAF(cal, []*logdata.Log{l}, DefaultMAFOptions())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	cells := func(p *Proposal) []CellChange {
		var out []CellChange
		for _, m := range p.Maps {
			out = append(out, m.Cells...)
		}
		return out
	}

	// The file with the stretch taken out and a pause in its place.
	lines := strings.Split(strings.TrimSuffix(file, "\r\n"), "\r\n")
	var cut strings.Builder
	cut.WriteString(lines[0] + "," + logdata.BoundaryColumn + "\r\n")
	for d := 1; d < len(lines); d++ {
		switch {
		case d >= 151 && d <= 250:
		case d == 251:
			cut.WriteString(lines[d] + ",1\r\n")
		default:
			cut.WriteString(lines[d] + ",0\r\n")
		}
	}

	with, taken, without := run(read("drive.csv", file, list)), run(read("cut.csv", cut.String(), nil)), run(read("drive.csv", file, nil))
	t.Logf("samples used: %d with the list, %d with the stretch taken out, %d without the list; cells changed: %d, %d, %d", with.Samples.Used, taken.Samples.Used, without.Samples.Used, with.Changes(), taken.Changes(), without.Changes())
	if with.Samples.Used == 0 || with.Changes() == 0 {
		t.Fatalf("the rows outside the stretch should propose: %d used, %d cell(s)", with.Samples.Used, with.Changes())
	}
	if with.Samples.Used != taken.Samples.Used || !reflect.DeepEqual(cells(with), cells(taken)) {
		t.Errorf("with the list: %d samples used, cells %+v; with the stretch taken out: %d, %+v", with.Samples.Used, cells(with), taken.Samples.Used, cells(taken))
	}
	if without.Samples.Used <= with.Samples.Used || reflect.DeepEqual(cells(without), cells(with)) {
		t.Errorf("without the list the stretch should count: %d samples used against %d, cells %+v", without.Samples.Used, with.Samples.Used, cells(without))
	}

	// A file the list does not name, in the same layout.
	other := drive(4)
	if a, b := run(read("drive.csv", other, list)), run(read("drive.csv", other, nil)); a.Samples.Used != b.Samples.Used || !reflect.DeepEqual(cells(a), cells(b)) || a.Summary != b.Summary {
		t.Errorf("a file the list does not name: %d samples, cells %+v with the list; %d, %+v without", a.Samples.Used, cells(a), b.Samples.Used, cells(b))
	}
}
