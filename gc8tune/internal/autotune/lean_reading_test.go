package autotune

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/model"
)

// Lines 23cn, 23co and 23cp. Whether a sample counted towards a run of lean
// samples in the airflow analysis went by other rules than in the fuelling
// check and the documents. A reading more than 4 % leaner than commanded on
// a poll without the long-term trim did not count (23cn). On the ECU's
// polls a sample was judged by the value read between the readings around
// its moment, not by the leaner of them (23co). And without the commanded
// mixture, a reading more than 4 % leaner than the leanest mixture the ECU
// can have commanded did not count either (23cp). Each cut half a second of
// lean readings at the start of power mode to 0.375 s, and airflow came out
// of the MAF point those readings lay on.

const leanWarning = "Wideband read lean in power mode for a while"

func copyRow(r stretchRow) stretchRow {
	c := stretchRow{}
	for k, v := range r {
		c[k] = v
	}
	return c
}

// leanStart is stretchDrive with the lean stretch laid out so that its first
// row lies on another point than the rows after it: row 136 on point 34,
// rows 137 and 138 on point 30 and row 139 on point 34 again, all reading
// lambda, row 136 first where first is above 0. Rows 136 to 138 lie in the
// first 0.3 s of power mode, where only a stretch of half a second keeps the
// airflow of point 30.
func leanStart(cal *model.Cal, lambda, first float64) []stretchRow {
	rows := stretchDrive(cal)
	on34, on30 := copyRow(rows[139]), copyRow(rows[136])
	rows[136], rows[137], rows[138] = on34, on30, copyRow(on30)
	for i := 136; i < 140; i++ {
		rows[i][logdata.Lambda] = lambda
	}
	if first > 0 {
		rows[136][logdata.Lambda] = first
	}
	return rows
}

func mafOf(t *testing.T, cal *model.Cal, rows []stretchRow, blank map[int][]string, leave map[int]bool) *Proposal {
	t.Helper()
	p, err := MAF(cal, []*logdata.Log{stretchLog(cal, rows, blank, leave)}, DefaultMAFOptions())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// boundAt is the leanest mixture the ECU can have commanded on row i.
func boundAt(t *testing.T, cal *model.Cal, rows []stretchRow, i int) float64 {
	t.Helper()
	ref, byLimit := mixtureReference(cal, math.NaN(), rows[i][logdata.RPM], rows[i][logdata.Load])
	if !byLimit || !(ref > 0) {
		t.Fatalf("no leanest command on row %d: %v %v", i, ref, byLimit)
	}
	return ref
}

func TestALeanStretchStartsAtTheFirstLeanReading(t *testing.T) {
	_, cal := synth(t)
	// Without the lean readings the drive takes airflow out of point 30.
	if c := changed(mafOf(t, cal, leanStart(cal, .80, 0), nil, nil), 0, 30); c > -1 {
		t.Fatalf("no lean readings: point 30 changed by %+.2f %%, want airflow taken out", c)
	}
	bound := boundAt(t, cal, leanStart(cal, .864, 0), 136)
	for _, tc := range []struct {
		name  string
		rows  []stretchRow
		blank map[int][]string
		// warn: the pass over the controller's readings counts the
		// stretch as well, which it can only where row 136 has a reading
		// of its own.
		warn bool
	}{
		{"every row complete", leanStart(cal, .864, 0), nil, true},
		// 23cn: 8 % leaner than commanded is lean, with or without the
		// long-term trim.
		{"row 136 without the long-term trim", leanStart(cal, .864, 0), map[int][]string{136: {logdata.LTFT}}, true},
		// 23cp: 8 % leaner than the leanest mixture the ECU can have
		// commanded is lean whatever it commanded.
		{"row 136 without the commanded mixture, 8 % leaner than the leanest command", leanStart(cal, .864, bound*1.08), map[int][]string{136: {logdata.LambdaTarget}}, true},
		// The same with row 136's own reading missing: it is read across
		// from row 135 (closed loop, lambda 0.90, or 8 % leaner than the
		// leanest command) and row 137, and judged by the leaner of them.
		{"row 136 without the long-term trim, read across", readAcross(leanStart(cal, .864, 0), .90), map[int][]string{136: {logdata.LTFT, logdata.Lambda}}, false},
		{"row 136 without the commanded mixture, read across", readAcross(leanStart(cal, .864, 0), bound*1.08), map[int][]string{136: {logdata.LambdaTarget, logdata.Lambda}}, false},
	} {
		p := mafOf(t, cal, tc.rows, tc.blank, nil)
		if c := changed(p, 0, 30); c != 0 {
			t.Errorf("%s: point 30 changed by %+.2f %%, want it kept", tc.name, c)
		}
		if tc.warn && findingText(p, leanWarning) == "" {
			t.Errorf("%s: no warning %q", tc.name, leanWarning)
		}
	}
}

// readAcross gives row 135, the last of closed loop, a reading of lambda.
func readAcross(rows []stretchRow, lambda float64) []stretchRow {
	rows[135][logdata.Lambda] = lambda
	return rows
}

// A reading compared with the leanest mixture the ECU can have commanded
// and not more than 4 % leaner than it could not be judged: it says nothing,
// and the drive comes out as without it. Lambda 1.03 against stoichiometric
// may have been 29 % lean of a power-mode command or on target in closed
// loop.
func TestAReadingThatCannotBeJudgedDoesNotStartAStretch(t *testing.T) {
	_, cal := synth(t)
	rows := leanStart(cal, .864, boundAt(t, cal, stretchDrive(cal), 139)*1.03)
	without := changed(mafOf(t, cal, rows, nil, map[int]bool{136: true}), 0, 30)
	p := mafOf(t, cal, rows, map[int][]string{136: {logdata.LambdaTarget}}, nil)
	if c := changed(p, 0, 30); c != without {
		t.Errorf("row 136 at 3 %% leaner than the leanest command, without the commanded mixture: point 30 changed by %+.2f %%, want %+.2f %% as without that row", c, without)
	}
}

// 23co: a row whose own wideband field is empty is judged by the leaner of
// the readings around its moment. Row 139 lies between 8 % lean (row 138)
// and 5 % rich (row 140): read between, it is 1.5 % lean and ended the
// stretch at 0.375 s.
func TestARowReadAcrossIsJudgedByTheLeanerReading(t *testing.T) {
	_, cal := synth(t)
	control := stretchDrive(cal)
	for i := 136; i < 140; i++ {
		control[i][logdata.Lambda] = .80
	}
	blank := map[int][]string{139: {logdata.Lambda}}
	if c := changed(mafOf(t, cal, control, blank, nil), 0, 30); c > -1 {
		t.Fatalf("no lean readings: point 30 changed by %+.2f %%, want airflow taken out", c)
	}
	if c := changed(mafOf(t, cal, stretchDrive(cal), blank, nil), 0, 30); c != 0 {
		t.Errorf("row 139 without a wideband reading: point 30 changed by %+.2f %%, want it kept", c)
	}
}

// A lean reading on a poll without the commanded mixture or the long-term
// trim sizes nothing: the warning counts it among the observations on rows
// that could not size a correction.
func TestALeanReadingThatSizesNothingIsCountedSo(t *testing.T) {
	_, cal := synth(t)
	drive := func() []stretchRow {
		rows := stretchDrive(cal)
		for i := 80; i < 120; i++ {
			rows[i][logdata.Lambda] = .864
		}
		return rows
	}
	counts := regexp.MustCompile(`^On (\d+) power-mode sample\(s\) .* (\d+) observations were associated with rows that could not size a correction\.`)
	unsized := func(name string, rows []stretchRow, blank map[int][]string) (samples, n int) {
		t.Helper()
		text := findingText(mafOf(t, cal, rows, blank, nil), leanWarning)
		m := counts.FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("%s: no %q warning with its counts: %q", name, leanWarning, text)
		}
		samples, _ = strconv.Atoi(m[1])
		n, _ = strconv.Atoi(m[2])
		return samples, n
	}
	samples, n := unsized("every row complete", drive(), nil)
	noTrim := map[int][]string{100: {logdata.LTFT}}
	if s, m := unsized("row 100 without the long-term trim", drive(), noTrim); s != samples || m != n+1 {
		t.Errorf("row 100 without the long-term trim: %d samples, %d that could not size, want %d and %d", s, m, samples, n+1)
	}
	rows := drive()
	rows[100][logdata.Lambda] = boundAt(t, cal, rows, 100) * 1.08
	noTarget := map[int][]string{100: {logdata.LambdaTarget}}
	if s, m := unsized("row 100 without the commanded mixture", rows, noTarget); s != samples || m != n+1 {
		t.Errorf("row 100 without the commanded mixture, 8 %% leaner than the leanest command: %d samples, %d that could not size, want %d and %d", s, m, samples, n+1)
	}
}

// A reading without the commanded mixture that is lean against the leanest
// command, but not by more than the limit for trims, does not show whether
// it was that far leaner than commanded: it says nothing for a run of very
// lean readings, and does not end one. A burst of power mode of 0.625 s,
// all of it in its first or last 0.3 s, reads 32.5 % leaner than commanded
// on every poll but the middle one, which lacks the commanded mixture and
// reads 10 % leaner than the leanest command there. The four very lean
// readings are one run of half a second or more, as with the middle poll
// left out.
func TestAReadingWithoutTheCommandDoesNotEndAVeryLeanStretch(t *testing.T) {
	_, cal := synth(t)
	burst := func(middle float64) []stretchRow {
		rows := stretchDrive(cal)
		pull, cruise := copyRow(rows[136]), copyRow(rows[170])
		for i := 136; i <= 140; i++ {
			rows[i] = copyRow(pull)
			rows[i][logdata.Lambda] = 1.06
		}
		for i := 141; i < 160; i++ {
			rows[i] = copyRow(cruise)
		}
		if middle > 0 {
			rows[138][logdata.Lambda] = middle
		}
		return rows
	}
	const veryLean, four = "Wideband read very lean in power mode", "leaner than commanded on 4 sample(s)"
	if text := findingText(mafOf(t, cal, burst(0), nil, map[int]bool{138: true}), veryLean); !strings.Contains(text, four) {
		t.Fatalf("the middle poll left out: %q, want the four very lean readings counted", text)
	}
	middle := boundAt(t, cal, burst(0), 138) * 1.10
	p := mafOf(t, cal, burst(middle), map[int][]string{138: {logdata.LambdaTarget}}, nil)
	if text := findingText(p, veryLean); !strings.Contains(text, four) {
		t.Errorf("the middle poll without the commanded mixture, 10 %% leaner than the leanest command: %q, want the four very lean readings counted", text)
	}
}
