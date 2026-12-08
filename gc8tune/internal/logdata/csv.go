package logdata

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Options adjusts how a CSV log is imported.
type Options struct {
	// Mapping overrides the automatic choice of canonical channel for a
	// column: what the owner said a column is. Keys are column names
	// (compared after Normalize); a value of "-" leaves the column unmapped.
	//
	// A column that is set by hand is believed, within limits: the unit in
	// its header must be one the channel can be converted from, the checks
	// every column of that channel has to pass apply, and its readings must
	// lie in the range the channel can read on this engine (see plausible).
	// Where two columns come out as the same channel, the one set by hand
	// is used.
	Mapping map[string]string
	// MaxBytes limits the size of the file read; 0 means 256 MiB.
	MaxBytes int64
	// ClockExclusions is the owner's list of stretches whose clock is
	// disturbed, by the SHA-256 of the files they lie in; nil for none.
	// A file it names must hold exactly the data rows it counts, under a
	// heading on its first line, or it is not read at all: which rows the
	// list means could not be told.
	ClockExclusions *ClockExclusions
}

// maxRows bounds the number of samples kept from one file.
const maxRows = 5_000_000

// MaxColumns is the largest number of columns a log may have. Loggers for
// this car write a few dozen; the limit keeps a file of a few megabytes with
// a million columns from taking gigabytes of memory.
const MaxColumns = 512

// maxCells bounds rows times columns: the number of values kept from one
// file. Eight hours at ten rows a second with sixty channels is below it.
// A variable so that a test can lower it.
var maxCells = 20_000_000

var unitSuffix = regexp.MustCompile(`^(.*\S)\s*[(\[]\s*([^()\[\]]*?)\s*[)\]]\s*$`)

// knownUnits lists unit spellings (after normUnit) recognised in a column
// header. A trailing parenthesis that is not in this list is treated as part
// of the name, e.g. "Manifold Relative Pressure (Corrected)".
var knownUnits = map[string]bool{}

func init() {
	for _, u := range []string{
		"%", "v", "volts", "volt", "mv", "ms", "msec", "us", "µs", "usec", "s", "sec", "rpm", "r/min", "1/min",
		"kpa", "psi", "psig", "psia", "bar", "mbar", "hpa", "mmhg", "inhg", "kg/cm2", "kgf/cm2", "kg/cm^2",
		"°c", "c", "°f", "f", "g/s", "gps", "grams/s", "g/sec", "lb/min", "lbs/min", "kg/h", "kg/hr", "g/rev", "g/r",
		"km/h", "kph", "kmh", "mph", "λ", "lambda", "la", "afr", "a/f", ":1", "afr(gasoline)",
		"°", "°btdc", "°atdc", "°ca", "steps", "hz", "a", "ma", "n·m", "nm", "cc", "raw", "count", "counts",
		"gear", "on/off", "mm", "km", "mi", "l/h", "cc/min", "mpg", "l/100km", "ohm", "ohms", "bit", "hex",
		"fraction", "0..1", "0-1", "0–1", "0to1", "0..16", "0-16", "0–16", "0to16", "second", "seconds", "millisecond", "milliseconds", "microsecond", "microseconds", "multiplier", "estimate", "grams/sec", "%duty",
	} {
		knownUnits[u] = true
	}
}

// splitHeader separates "Name (unit)" into its parts.
func splitHeader(h string) (name, units string) {
	h = strings.TrimSpace(strings.Trim(strings.TrimSpace(h), `"`))
	if m := unitSuffix.FindStringSubmatch(h); m != nil {
		if isUnit(normUnit(m[2])) {
			return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		}
	}
	return h, ""
}

var clockUnits = map[string]string{
	"time": "", "timestamp": "", "elapsed": "", "elapsedtime": "", "logtime": "", "t": "",
	"timems": "ms", "timemsec": "ms", "timestampms": "ms", "times": "s", "timesec": "s",
}

const estimatedTimeMarker = "# gc8tune time: estimated"

// A normalized recording can have a verified clock unit even when part of
// its display clock is estimated. Older readers still see estimatedTimeMarker.
const rowEstimatedSourceMarker = "# gc8tune source clock: row estimates"

// coarseSourceMarker follows rowEstimatedSourceMarker where the clock of the
// log moved in coarse steps (spreadStamps). The rows keep their repeated
// times, so the steps show again when the copy is read; where they do not,
// nothing says which times were spread, and the clock is unverified.
const coarseSourceMarker = "# gc8tune source clock: coarse steps"

func canonicalClockUnit(unit string) string {
	switch normUnit(unit) {
	case "s", "sec", "second", "seconds":
		return "s"
	case "ms", "msec", "millisecond", "milliseconds":
		return "ms"
	case "us", "µs", "usec", "microsecond", "microseconds":
		return "us"
	}
	return ""
}

// LoadCSV reads a log file from disk.
func LoadCSV(path string, opt Options) (*Log, error) {
	limit := opt.MaxBytes
	if limit <= 0 {
		limit = 256 << 20
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() > limit {
		return nil, fmt.Errorf("%s is %d bytes; larger than the %d byte limit", filepath.Base(path), st.Size(), limit)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	return ParseCSV(filepath.Base(path), data, opt)
}

// ParseCSV reads a delimited text log. It accepts comma, semicolon or tab
// separated files, an optional units row under the header, comment lines
// starting with '#', and time given in seconds, milliseconds or as a clock
// time. Columns it recognises are converted to canonical units; all other
// columns are kept unchanged under their own names.
func ParseCSV(name string, data []byte, opt Options) (*Log, error) {
	sourceSHA := fmt.Sprintf("%x", sha256.Sum256(data))
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == 0xFE && data[1] == 0xFF) {
		return nil, errors.New("the file is UTF-16 encoded; save it as UTF-8 or plain CSV first")
	}
	if !utf8.Valid(data) {
		// Loggers on Windows often write the degree sign in a legacy code
		// page. Interpret the bytes as Latin-1 so that such headers survive.
		var b bytes.Buffer
		b.Grow(len(data) + len(data)/8)
		for _, c := range data {
			if c < utf8.RuneSelf {
				b.WriteByte(c)
			} else {
				b.WriteRune(rune(c))
			}
		}
		data = b.Bytes()
	}
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<20), maxCSVLine)
	for sc.Scan() {
		lines = append(lines, strings.TrimRight(sc.Text(), "\r"))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}

	details, detailsErr := ReadDriveDetails(bytes.NewReader(data))
	l := &Log{Name: name, SourceSHA: sourceSHA, DriveDetails: details}
	if detailsErr != nil {
		l.Warnings = append(l.Warnings, "The saved drive details could not be read: "+detailsErr.Error())
	}
	// Locate the header: the first line that splits into at least two fields
	// and is followed, within two lines, by a row of readings (dataRow) with
	// the same number of fields. Where that row is the second line under it,
	// the line between is the heading instead where the row has a field for
	// each of its columns and it is more of a heading (headsBetter): the
	// first line is then a title or a line of group names above the heading
	// (line 23cc).
	hdr, delim := -1, byte(',')
	estimatedMarkers, rowEstimatedMarkers, coarseMarkers := 0, 0, 0
	for i := 0; i < len(lines) && i < 200 && hdr < 0; i++ {
		ln := lines[i]
		switch strings.TrimSpace(ln) {
		case estimatedTimeMarker:
			estimatedMarkers++
			l.TimeEstimated, l.unverifiedClock = true, true
		case rowEstimatedSourceMarker:
			rowEstimatedMarkers++
		case coarseSourceMarker:
			coarseMarkers++
		}
		if strings.TrimSpace(ln) == ssmMarker && !l.SSMRecording {
			l.SSMRecording = true
			l.Warnings = append(l.Warnings, ssmRecordingNote)
		}
		if strings.TrimSpace(ln) == "" || strings.HasPrefix(strings.TrimSpace(ln), "#") {
			continue
		}
		for _, d := range []byte{',', ';', '\t'} {
			f := headerFields(ln, d)
			if len(f) >= 2 && slices.ContainsFunc(f, rowTimeHeading) {
				// This normalized format identifies its own heading, even where
				// most signals are blank on its first rows.
				hdr, delim = i, d
				break
			}
			if len(f) < 2 || numericShare(f, d) > 0.5 {
				continue
			}
			for k := i + 1; k < len(lines) && k <= i+2; k++ {
				if g, ok := rowFields(lines[k], d, len(f)); ok && dataRow(f, g, d) {
					hdr, delim = i, d
					if k == i+2 {
						h := headerFields(lines[i+1], d)
						if _, ok := rowFields(lines[k], d, len(h)); ok && headsBetter(f, h) {
							hdr = i + 1
						}
					}
					break
				}
			}
			if hdr >= 0 {
				break
			}
		}
	}
	if hdr < 0 {
		return nil, errors.New("no header row followed by numeric data was found; is this a CSV data log?")
	}
	heads := headerFields(lines[hdr], delim)
	ncol := len(heads)
	rowTimeCol := -1
	for c, h := range heads {
		if rowTimeHeading(h) {
			if !strings.EqualFold(strings.TrimSpace(h), rowTimeColumn) || rowTimeCol >= 0 {
				return nil, fmt.Errorf("invalid or duplicate %q column in the CSV header", rowTimeColumn)
			}
			rowTimeCol = c
		}
	}
	scopedClock := false
	if rowEstimatedMarkers > 0 {
		if rowEstimatedMarkers != 1 || estimatedMarkers != 1 || coarseMarkers > 1 || rowTimeCol < 0 {
			// Like any other line that begins with #, it is then a comment:
			// the file is read as it would be without it.
			l.Warnings = append(l.Warnings, fmt.Sprintf("The line %q was not used: it counts only once, with one line %q and a column %q.", rowEstimatedSourceMarker, estimatedTimeMarker, rowTimeColumn))
		} else {
			// Only interpret the scope of the saved marker. Header units and
			// the actual time column below still establish independent limits.
			l.unverifiedClock, scopedClock = false, true
		}
	}
	budgetColumns := ncol
	var uncounted []string
	if rowTimeCol >= 0 {
		l.hasRowTimeColumn = true
		// The generated display clock and fixed marker columns must not
		// displace data rows or signals from a full-width original. Their
		// arrays are separately bounded by maxRows.
		uncounted = normalizedMetadata(heads)
		budgetColumns = max(1, ncol-len(uncounted))
	}
	if budgetColumns > MaxColumns {
		return nil, fmt.Errorf("the header has %d columns; this program reads logs with up to %d", ncol, MaxColumns)
	}
	first := hdr + 1
	// A units row, where there is one, sits directly under the header and
	// has one field per column. Any other line there is left to the row
	// loop below: a blank line, a comment or a stray word, which it skips,
	// and a row of readings (dataRow), which it reads, such as the first
	// row of a log merged by time that holds only the wideband
	// controller's reading.
	var unitRow []string
	// The row-provenance format writes units in the heading and has a
	// required flag on the first data row, even when its readings are blank.
	if rowTimeCol < 0 && first < len(lines) {
		if g, ok := rowFields(lines[first], delim, ncol); ok && !dataRow(heads, g, delim) {
			unitRow = g
			first++
		}
	}

	// Names, units and the time column come from the header alone, so they
	// are settled before the rows are read.
	tcol := -1
	names := make([]string, ncol)
	units := make([]string, ncol)
	// strange holds, per column, what the units row says where that is not a
	// unit this program knows. Such a column must not be read as if no unit
	// were stated: "psi abs" under a pressure is not kPa.
	strange := make([]string, ncol)
	knownInRow := 0
	gcol, mcol, plainGapCol := -1, -1, -1
	for c, h := range heads {
		if c == rowTimeCol {
			continue
		}
		heading := strings.TrimSpace(strings.Trim(strings.TrimSpace(h), `"`))
		if gcol < 0 && strings.EqualFold(heading, GapColumn) {
			// Not a channel: where the log has gaps (see WriteCSV).
			gcol = c
			continue
		}
		if plainGapCol < 0 && strings.EqualFold(heading, BoundaryColumn) {
			plainGapCol = c
			continue
		}
		if mcol < 0 && strings.EqualFold(heading, MissedScanColumn) {
			mcol = c
			continue
		}
		names[c], units[c] = splitHeader(h)
		if unitRow != nil && units[c] == "" {
			u := strings.TrimSpace(strings.Trim(strings.TrimSpace(unitRow[c]), `"`))
			switch nu := normUnit(u); {
			case nu == "":
			case isUnit(nu):
				units[c] = u
				knownInRow++
			default:
				strange[c] = u
			}
		}
		if suffix, isClock := clockUnits[Normalize(names[c])]; tcol < 0 && isClock {
			tcol = c
			if suffix != "" {
				explicit := normUnit(units[c])
				if explicit != "" && canonicalClockUnit(explicit) != suffix {
					l.TimeEstimated, l.unverifiedClock = true, true
					l.Warnings = append(l.Warnings, fmt.Sprintf("The time header %q has conflicting units; elapsed time is unverified.", heads[c]))
				} else {
					units[c] = suffix
				}
			}
			if strange[c] != "" {
				l.TimeEstimated, l.unverifiedClock = true, true
				l.Warnings = append(l.Warnings, fmt.Sprintf("The time column unit %q is unknown; elapsed time is unverified.", strange[c]))
			}
		}
	}
	if unitRow != nil && knownInRow == 0 {
		// Not one unit in it: some other line, not a row of units, and not a
		// row of readings either (dataRow): it is set aside.
		for c := range strange {
			strange[c] = ""
		}
		l.Warnings = append(l.Warnings, "the line under the header holds no unit this program knows and is not a row of readings; it was set aside, not read as a row of units, and every column is taken to be in its usual unit")
	}

	cols := make([][]float64, ncol)
	var savedTime []byte
	var timeText []string // the time column as written, for clock times
	skipped := 0
	rows := 0
	// aligned says whether data row r of the file, counted under a heading
	// on its first line, is line r of it: the way the clock exclusion list
	// counts rows.
	aligned := hdr == 0
	// ports holds, by row, what a line of this tool's own layout before the
	// row says of the ports of a lost link (LinkPortsLine); pending is what
	// such a line said of the row that comes next.
	var ports map[int]PortChange
	var pending PortChange
	for i := first; i < len(lines); i++ {
		ln := lines[i]
		if c, ok := linkPortsOf(ln); ok {
			pending = c
			continue
		}
		if strings.TrimSpace(ln) == "" || strings.HasPrefix(strings.TrimSpace(ln), "#") {
			continue
		}
		f, ok := rowFields(ln, delim, ncol)
		if !ok {
			if rowTimeCol >= 0 {
				return nil, fmt.Errorf("line %d has the wrong field count for %q", i+1, rowTimeColumn)
			}
			skipped++
			pending = PortChange{}
			continue
		}
		if rows >= maxRows {
			l.Warnings = append(l.Warnings, fmt.Sprintf("only the first %d rows were read", maxRows))
			break
		}
		if (rows+1)*budgetColumns > maxCells {
			// The note counts the columns the limit counts, and names the
			// ones it leaves out.
			counted := fmt.Sprintf("%d columns", ncol)
			if len(uncounted) > 0 {
				counted = fmt.Sprintf("%d columns besides these %d: %q", budgetColumns, len(uncounted), uncounted[0])
				for _, name := range uncounted[1:] {
					counted += fmt.Sprintf(", %q", name)
				}
				counted += ","
			}
			l.Warnings = append(l.Warnings, fmt.Sprintf("only the first %d rows were read: with %s the file holds more values than this program keeps from one log (%d). What happened after that is not in any analysis; split the file to use the rest", rows, counted, maxCells))
			break
		}
		if rowTimeCol >= 0 {
			flag := strings.TrimSpace(f[rowTimeCol])
			switch flag {
			case "0", "1", "2":
				savedTime = append(savedTime, flag[0]-'0')
			case "I":
				savedTime = append(savedTime, 'I')
			default:
				return nil, fmt.Errorf("line %d: %q must contain 0, 1, 2 or I", i+1, rowTimeColumn)
			}
		}
		for c := 0; c < ncol; c++ {
			if c != rowTimeCol {
				cols[c] = append(cols[c], parseNumber(f[c], delim))
			}
		}
		if tcol >= 0 {
			timeText = append(timeText, f[tcol])
		}
		if i != rows+1 {
			aligned = false
		}
		// Only a recorded link marker can support the attached port names.
		if pending.Changed() && rows > 0 && gcol >= 0 && f[gcol] == "1" {
			if ports == nil {
				ports = make(map[int]PortChange)
			}
			ports[rows] = pending
		}
		pending = PortChange{}
		rows++
	}
	if rows == 0 {
		return nil, errors.New("the file has a header but no data rows")
	}
	if skipped > 0 {
		l.Warnings = append(l.Warnings, fmt.Sprintf("%d row(s) with a different number of fields were skipped", skipped))
	}

	// The stretches of this very file whose clock is disturbed, by the
	// owner's list. They are held when the time is built.
	var excluded []bool
	if e, listed := opt.ClockExclusions.entry(sourceSHA); listed {
		if !aligned || rows != e.rows {
			how := fmt.Sprintf("%d data rows", rows)
			switch {
			case hdr != 0:
				how = fmt.Sprintf("the heading on line %d", hdr+1)
			case unitRow != nil:
				how = "a row of units under the heading"
			case !aligned:
				how += ", with lines among them that are not data rows"
			}
			return nil, fmt.Errorf("the clock exclusion list names this file by its SHA-256, but the file does not line up with the list: the list counts %d data rows under a heading on the first line, and this program reads %s. Which rows the list means cannot be told, so the file was not opened; make the list again from the original files", e.rows, how)
		}
		excluded = make([]bool, rows)
		held := 0
		for _, s := range e.spans {
			for d := s[0]; d <= s[1]; d++ {
				excluded[d-1] = true
				held++
			}
		}
		l.Warnings = append(l.Warnings, fmt.Sprintf("The clock exclusion list names %d of the %d data rows of this file, where its clock is disturbed (%s, counted under the heading). They are kept and shown. They keep no time of their own and lie in a pause each, as does the row after each stretch, so no rate of change is worked out across them and nothing that needs time as evidence is drawn from them", held, rows, clockStretches(e.spans)))
	}

	for i, flag := range savedTime {
		if flag == 2 {
			if excluded == nil {
				excluded = make([]bool, rows)
			}
			excluded[i] = true
		}
	}
	l.Time, l.Gap = buildTime(l, tcol, cols, timeText, units, rows, excluded)
	marked, held, interpolated := 0, 0, 0
	for i, flag := range savedTime {
		switch flag {
		case 'I':
			if l.missingStamps == nil {
				l.missingStamps = make(missingClockStamps)
			}
			l.missingStamps.mark(i)
			interpolated++
		case 1, 2:
			if l.TimeAssumed == nil {
				l.TimeAssumed = make([]bool, rows)
			}
			l.TimeAssumed[i] = true
			marked++
			if flag == 2 {
				held++
			}
		}
	}
	// A scoped marker with no corresponding row evidence cannot clear a
	// filewide estimate. This also covers a truncated import whose flags
	// were all outside the imported portion.
	switch {
	case scopedClock && coarseMarkers == 1 && !l.coarseClock:
		l.unverifiedClock = true
		l.Warnings = append(l.Warnings, "The source clock marker says the clock moved in coarse steps, but the imported times no longer show them. Their source timing remains unverified.")
	case scopedClock && marked == 0 && interpolated == 0 && !l.coarseClock:
		l.unverifiedClock = true
		l.Warnings = append(l.Warnings, "The source clock marker names row estimates, but the imported rows contain none. Their source timing remains unverified.")
	}
	if interpolated > 0 {
		l.Warnings = append(l.Warnings, fmt.Sprintf("The column %q marks %d interpolated source timestamp(s). Wideband readings on those rows have unknown dwell.", rowTimeColumn, interpolated))
	}
	if marked > 0 {
		// Without this the rows would lie in pauses, or count as assumed,
		// with nothing in the notes to say why.
		note := fmt.Sprintf("The column %q marks %d of the %d rows of this file as rows whose time is an assumption: the time the file shows for them was not read from a clock", rowTimeColumn, marked, rows)
		if held > 0 {
			note += fmt.Sprintf(". %d of them are held: each is shown at the time of the last row before it that has one (at the start of the log where none has) and lies in a pause, and so does the row after each stretch of them", held)
		}
		l.Warnings = append(l.Warnings, note)
	}
	timeText = nil
	// A marked row starts a new interpolation segment. Keep the reason
	// separately so exporting a missed scan cannot turn it into a lost link.
	readMarks := func(column int, name string) map[int]bool {
		if column < 0 {
			return nil
		}
		marks := make(map[int]bool)
		for i := 1; i < rows; i++ {
			if v := cols[column][i]; v != 0 && !math.IsNaN(v) {
				marks[i] = true
				l.Gap[i] = true
			}
		}
		if len(marks) > 0 {
			l.Warnings = append(l.Warnings, fmt.Sprintf("the column %q marks %d place(s) where readings stop; the log has a gap at each, and nothing is drawn across it", name, len(marks)))
		}
		cols[column] = nil
		return marks
	}
	l.LinkLosses = readMarks(gcol, GapColumn)
	// What the file says of the ports of a lost link is kept with the row
	// after it where the column marks that row, and said. Before any other
	// row it says nothing.
	var changed []int
	for row := range ports {
		if l.LinkLosses[row] {
			changed = append(changed, row)
		}
	}
	if len(changed) > 0 {
		sort.Ints(changed)
		l.PortChanges = make(map[int]PortChange, len(changed))
		parts := make([]string, len(changed))
		for k, row := range changed {
			c := ports[row]
			l.PortChanges[row] = c
			parts[k] = fmt.Sprintf("lost on %s and back on %s before the reading at %.1f s", c.LostOn, c.BackOn, l.Time[row])
		}
		l.Warnings = append(l.Warnings, fmt.Sprintf("at %d of the places the column %q marks, the file says that the link came back on another port than the one it was lost on: %s", len(changed), GapColumn, strings.Join(parts, "; ")))
	}
	l.MissedScans = readMarks(mcol, MissedScanColumn)
	if plainGapCol >= 0 {
		for i := 1; i < rows; i++ {
			if cols[plainGapCol][i] == 2 {
				if l.Restart == nil {
					l.Restart = make([]bool, rows)
				}
				l.Restart[i] = true
			}
		}
		readMarks(plainGapCol, BoundaryColumn)
	}

	// Channels. The columns that were set by hand are settled first, so
	// that such a column is the one that is used where another column comes
	// out as the same channel by its name. Without a column set by hand the
	// columns are settled in the order of the file.
	taken := map[string]string{}
	ambiguous := map[string]bool{}
	chans := make([]*Channel, ncol)
	byHand := make([]string, ncol)
	for c := 0; c < ncol; c++ {
		if n := Normalize(names[c]); n != "" {
			if m, ok := opt.Mapping[n]; ok {
				if _, known := InfoFor(m); known || m == "-" {
					byHand[c] = m
				}
			}
		}
	}
	settle := func(c int) {
		ch := &Channel{Name: names[c], SrcUnits: units[c], Units: units[c], Data: cols[c]}
		chans[c] = ch
		key := KeyFor(names[c])
		if key == "" {
			key = KeyFor(strings.TrimSpace(strings.Trim(strings.TrimSpace(heads[c]), `"`)))
		}
		original := key
		if m := byHand[c]; m != "" {
			ch.ByHand = true
			key = m
			if m == "-" {
				key = ""
			}
		}
		if key == Lambda || isWidebandCandidate(key) {
			// A semantic mapping labels a column. A separate confirmation
			// identifies the physical sensor and its calibration.
			if ch.ByHand {
				switch {
				case isWidebandCandidate(original):
					key = original
				case original == "":
					key = UnspecifiedLambda
				default:
					key = ""
					l.Warnings = append(l.Warnings, fmt.Sprintf("Column %q is identified as %s and cannot be used as measured wideband lambda.", names[c], original))
				}
			}
			if l.SSMRecording && key != "" {
				key = DiagnosticLambda
			}

		}
		if Normalize(names[c]) == "knockcorrection" || (l.SSMRecording && key == Knock) || (Normalize(names[c]) == "diagnosticknocksignalunverified" && key == Knock) {
			key = ""
			l.Warnings = append(l.Warnings, fmt.Sprintf("Column %q may be a composite SSM correction. Feedback retard is unverified; available for display only.", names[c]))
		}
		if key != "" && c < len(strange) && strange[c] != "" {
			l.Warnings = append(l.Warnings, fmt.Sprintf("column %q: the units row says %q, which is not a unit this program knows; the column is kept but not used for analysis", names[c], strange[c]))
			ch.SrcUnits, ch.Units = strange[c], strange[c]
			key = ""
		}
		kindNote := ""
		if key != "" {
			k2, note, err := pressureKey(key, original, names[c], units[c])
			if err != nil {
				l.Warnings = append(l.Warnings, fmt.Sprintf("column %q: %v; it is kept but not used for analysis", names[c], err))
			}
			key, kindNote = k2, note
		}
		if key != "" {
			if prev, dup := taken[key]; dup {
				if isWidebandCandidate(key) {
					ambiguous[key] = true
					l.Warnings = append(l.Warnings, fmt.Sprintf("Wideband candidates %q and %q have the same type. Neither can be verified while both are mapped.", prev, names[c]))
				} else {
					l.Warnings = append(l.Warnings, fmt.Sprintf("column %q looks like the same channel as %q; only %q is used", names[c], prev, prev))
				}
				key = ""
			}
		}
		if key != "" {
			asWritten := ch.Data
			err := canonicalise(ch, key)
			if err == nil && ch.ByHand {
				if err = implausible(key, ch.Data); err != nil {
					// Not this channel after all: the column is kept
					// as the file holds it.
					ch.Data, ch.Key, ch.Units, ch.Note = asWritten, "", ch.SrcUnits, ""
				}
			}
			if err != nil {
				l.Warnings = append(l.Warnings, fmt.Sprintf("column %q: %v; it is kept but not used for analysis", names[c], err))
			} else {
				taken[key] = names[c]
				if isWidebandCandidate(key) {
					if ch.Note != "" {
						ch.Note += "; "
					}
					ch.Note += "sensor and calibration require confirmation before wideband analysis"
				}
				if kindNote != "" {
					if ch.Note != "" {
						ch.Note += "; "
					}
					ch.Note += kindNote
				}
				if ch.ByHand {
					if ch.Note != "" {
						ch.Note += "; "
					}
					ch.Note += "what this column is was set by hand"
				}
			}
		}
	}
	use := func(c int) bool { return c != tcol && names[c] != "" }
	for c := 0; c < ncol; c++ {
		if use(c) && byHand[c] != "" {
			settle(c)
		}
	}
	for c := 0; c < ncol; c++ {
		if use(c) && byHand[c] == "" {
			settle(c)
		}
	}
	for c := 0; c < ncol; c++ {
		if chans[c] != nil {
			l.Channels = append(l.Channels, chans[c])
		}
	}
	for _, ch := range l.Channels {
		if l.sourceRepeats != nil && isWidebandCandidate(ch.Key) {
			ch.timeConflict = l.conflictingTimes(ch.Data)
			if ch.timeConflict != nil {
				l.Warnings = append(l.Warnings, fmt.Sprintf("Column %q has different readings at the same recorded time. These samples cannot establish measured lambda for a correction.", ch.Name))
			}
		}
		if ambiguous[ch.Key] {
			l.Warnings = append(l.Warnings, "Multiple candidate wideband columns have the same type. Leave exactly one mapped before verifying this input.")
			ch.Key = ""
		}
	}
	l.reindex()
	l.derive()
	if note := intakeTemperatureNote(l); note != "" {
		l.Warnings = append(l.Warnings, note)
	}
	if len(l.byKey) == 0 {
		l.Warnings = append(l.Warnings, "none of the columns were recognised; map them by hand before analysing this log")
	}
	return l, nil
}

// plausible gives the range, in canonical units, that the readings of a
// channel do not leave on this engine. The ranges are wide on purpose: they
// are not limits for the engine but a test of whether a column can be the
// channel at all. A channel that is not listed can read anything.
var plausible = map[string][2]float64{
	RPM: {0, 12000}, Load: {0, 8}, MAF: {0, 700}, MAFVolts: {0, 5.5}, MAP: {0, 450}, Boost: {-110, 350}, SeaLevelBoost: {-StandardBaro, 450 - StandardBaro}, Baro: {40, 115},
	TPS: {-5, 105}, ECT: {-50, 160}, IAT: {-50, 160}, Battery: {0, 20}, Speed: {0, 400}, Gear: {0, 6},
	Ignition: {-60, 80}, Knock: {-30, knockRounding}, FineKnock: {-30, 30}, IAM: {0, 1.001}, STFT: {-60, 60}, LTFT: {-60, 60},
	Lambda: {0.4, 30}, ControllerLambda: {0.4, 30}, UnspecifiedLambda: {0.4, 30}, FrontLambda: {0.4, 30}, DiagnosticLambda: {0.4, 30}, LambdaTarget: {0.4, 30}, O2Front: {0, 5.5}, FrontControllerVolts: {0, 5.5}, InjPW: {0, 150}, InjDuty: {0, 200}, WGDuty: {0, 100.5},
	BoostTarget: {0, 450}, WGIntegral: {-100.5, 100.5}, WGMaxDuty: {0, 100.5}, IgnBase: {-60, 80}, IdleDuty: {0, 100.5},
	IdleSwitch: {0, 1}, NeutralSw: {0, 1},
}

// implausible says why a column that was set by hand cannot be the channel:
// more than one in a hundred of its readings, after conversion, lie outside
// what the channel can read on this engine. A single stray reading (a
// sensor that dropped out for a row) does not rule a long column out. A
// column that was recognised by its name is not tested this way; what a
// logger writes under a name this program knows has been looked at, what
// stands in a column of any other name has not.
func implausible(key string, data []float64) error {
	lim, ok := plausible[key]
	if !ok {
		return nil
	}
	n, out := 0, 0
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, v := range data {
		if math.IsNaN(v) {
			continue
		}
		n++
		lo, hi = math.Min(lo, v), math.Max(hi, v)
		if v < lim[0] || v > lim[1] {
			out++
		}
	}
	if out*100 <= n {
		return nil
	}
	info, _ := InfoFor(key)
	unit := ""
	if info.Units != "" {
		unit = " " + info.Units
	}
	return fmt.Errorf("it was set by hand to %q, but %d of its %d readings lie outside what that channel can read on this engine (%g to %g%s); the column runs from %g to %g", info.Name, out, n, lim[0], lim[1], unit, lo, hi)
}

// withinUnit reports whether a column holds a reading and every reading it
// holds lies from 0 to 1.
func withinUnit(data []float64) bool {
	any := false
	for _, v := range data {
		if math.IsNaN(v) {
			continue
		}
		if v < 0 || v > 1 {
			return false
		}
		any = true
	}
	return any
}

// canonicalise converts a channel in place to the canonical units of key.
func canonicalise(ch *Channel, key string) error {
	conv, note, ok := converter(key, ch.SrcUnits)
	if !ok {
		return fmt.Errorf("units %q are not understood for %s", ch.SrcUnits, key)
	}
	info, _ := InfoFor(key)
	med := medianAbs(ch.Data)
	switch key {
	case Lambda, ControllerLambda, UnspecifiedLambda, FrontLambda, DiagnosticLambda, LambdaTarget:
		// Without units, tell lambda from AFR by magnitude.
		if normUnit(ch.SrcUnits) == "" && med > 5 {
			conv, note = scale(1/StoichAFR), fmt.Sprintf("values look like AFR; converted to λ (÷%.1f)", StoichAFR)
		}
	case IAM:
		switch unit := normUnit(ch.SrcUnits); {
		case unit == "" && withinUnit(ch.Data):
			// projectLAMBDA writes this channel without a unit, as a
			// fraction of 1: every recording of the car this program is
			// for has it so. A column in sixteenths or in percent would
			// have to read 1 or less on every row to be taken for it.
			note = "no unit in the header; read as a fraction of 1, the way projectLAMBDA writes this channel"
		case unit == "" || unit == "raw" || unit == "count" || unit == "counts" || unit == "estimate":
			ch.UnverifiedScale = true
			// Retain the legacy display estimate, without using it for ignition decisions.
			if mx := maxOf(ch.Data); mx > 1.5 && mx <= 16 {
				conv = scale(1.0 / 16)
			} else if mx > 16 && mx <= 100 {
				conv = scale(0.01)
			}
			note = "IAM scale is unspecified; the displayed fraction is an estimate and cannot establish full IAM"
		}
		for _, v := range ch.Data {
			if n := conv(v); !math.IsNaN(n) && (n < 0 || n > 1) {
				return fmt.Errorf("IAM reading %g is outside the supported multiplier range for %q", v, ch.SrcUnits)
			}
		}
	case Knock, FineKnock:
		// Canonical sign: negative is retard. A column named "... retard"
		// that holds positive numbers uses the opposite convention.
		if strings.Contains(strings.ToLower(ch.Name), "retard") && maxOf(ch.Data) > 0 && minOf(ch.Data) >= 0 {
			conv, note = scale(-1), "positive retard values; sign flipped so that negative means retard"
		}
		// Feedback knock retard is never positive. A "knock correction"
		// column that is, holds the whole advance the knock control adds
		// (base map advance included, positive while there is no knock).
		// Read as retard it would make a knocking engine look quiet, so it
		// is not accepted as this channel.
		//
		// Such a column stays above zero for as long as the engine is under
		// load, so two readings above zero in a row settle it, however short
		// that stretch is against the whole log: the seconds of one pull in
		// a long drive are the ones that matter. A single reading above zero
		// between two that are not is taken for a glitch; the knock analysis
		// leaves such a row out and reports it. More than one of those in a
		// thousand readings is no glitch either.
		if key == Knock {
			n, pos, run, longest, first, worst := 0, 0, 0, 0, -1, 0.0
			for i, v := range ch.Data {
				if math.IsNaN(v) {
					continue
				}
				n++
				cv := conv(v)
				if cv <= knockRounding {
					run = 0
					continue
				}
				pos++
				run++
				longest = max(longest, run)
				if first < 0 {
					first = i
				}
				worst = math.Max(worst, cv)
			}
			if longest >= 2 || pos > max(1, n/1000) {
				return fmt.Errorf("it is above zero in %d of %d samples (first in data row %d, up to %+.1f°, %d in a row), which feedback knock retard never is; it looks like the advance the knock control adds, which is a different quantity", pos, n, first+1, worst, longest)
			}
		}
	case O2Front, MAFVolts, Battery:
		// Without units, tell volts from millivolts by magnitude: none of
		// these sensors reads tens of volts (the battery: hundreds).
		limit := 10.0
		if key == O2Front {
			limit = 5
		}
		if key == Battery {
			limit = 100
		}
		if normUnit(ch.SrcUnits) == "" && maxOf(ch.Data) > limit {
			conv, note = scale(0.001), "values look like millivolts; converted to volts"
		}
	case Load:
		// Load in g/rev stays in single digits on this engine. Larger
		// numbers without a unit are a percentage load.
		if normUnit(ch.SrcUnits) == "" {
			if mx := maxOf(ch.Data); mx > 8 {
				return fmt.Errorf("values up to %.0f do not look like g/rev (a calculated load in %% is a different quantity)", mx)
			}
		}
	}
	out := make([]float64, len(ch.Data))
	for i, v := range ch.Data {
		out[i] = conv(v)
	}
	ch.Data = out
	ch.Key = key
	ch.Units = info.Units
	ch.Note = note
	return nil
}

// knockRounding is how far above zero a knock retard reading may lie and
// still be zero: half a degree is the smallest step these ECUs report.
const knockRounding = 0.25

// buildTime works out the time of each row. excluded marks the rows of the
// stretches the owner's clock exclusion list names (nil for none): they are
// held, as rows on another clock are, and have no say in how the time column
// is read, so that the other rows come out as they would with those rows
// taken out of the file and a pause in their place.
func buildTime(l *Log, tcol int, cols [][]float64, timeText []string, units []string, rows int, excluded []bool) ([]float64, []bool) {
	t := make([]float64, rows)
	gap := make([]bool, rows)
	kept := rows
	for _, x := range excluded {
		if x {
			kept--
		}
	}
	// holdExcluded gives each excluded row the time of the row before it and
	// a pause, and the row after a stretch of them a pause as well.
	holdExcluded := func() {
		for i := range excluded {
			switch {
			case excluded[i]:
				if i > 0 {
					t[i] = t[i-1]
				}
				gap[i] = true
			case i > 0 && excluded[i-1]:
				gap[i] = true
			}
		}
	}
	// assumeAll marks the time of every row as an assumption.
	assumeAll := func() {
		l.TimeAssumed = make([]bool, rows)
		for i := range l.TimeAssumed {
			l.TimeAssumed[i] = true
		}
	}
	evenly := func() ([]float64, []bool) {
		for i := range t {
			t[i] = float64(i) * 0.1
		}
		holdExcluded()
		l.TimeEstimated = true
		assumeAll()
		return t, gap
	}
	if tcol < 0 {
		l.Warnings = append(l.Warnings, "no time column was found; samples are assumed to be 0.1 s apart, so anything that depends on rates of change is approximate")
		return evenly()
	}
	if kept == 0 {
		// Every row lies in an excluded stretch: no row has a time.
		holdExcluded()
		assumeAll()
		return t, gap
	}
	raw := cols[tcol]
	for i, x := range excluded {
		if x {
			// What the row holds in the time column has no say.
			raw[i], timeText[i] = math.NaN(), ""
		}
	}
	// Clock times such as 12:34:56.789, or numbers. Every cell that holds
	// something has a say: the column is read as clock times where at least
	// as many of its cells hold a clock time as hold a number. A cell that
	// holds nothing, as a logger writes before its clock has started, has no
	// say: 26 of them in front of 24 dated rows once threw every date of a
	// file away. While only the first 50 cells were asked, so did 26 numbers
	// in front of 80 dated rows (Codex's comment on issue 12, 14:09 UTC).
	// A cell that holds a number is never a clock time, so only the others
	// are read as one, and only until the clock times draw level.
	numbers := 0
	for i := 0; i < rows; i++ {
		if !math.IsNaN(raw[i]) {
			numbers++
		}
	}
	clock := 0
	var clockRows []int // the rows that hold a clock time, while the numbers lead
	for i := 0; i < rows && (clock == 0 || clock < numbers); i++ {
		if !math.IsNaN(raw[i]) || strings.TrimSpace(timeText[i]) == "" {
			continue
		}
		if _, ok := parseClock(timeText[i]); ok {
			clock++
			clockRows = append(clockRows, i)
		}
	}
	// other marks the rows whose time is written the other way: a number in
	// a column read as clock times, or a clock time in one read as numbers.
	// Such a row is on another clock, and how long lies between it and the
	// rows around it is not known. It keeps no time of its own and is not
	// given one in step with its neighbours: it is held, as a row in a pause
	// is (below). Given times 0.1 s apart, 80 rows written 13 hours apart
	// made seven airflow proposals.
	var other []bool
	held, heldText := 0, ""
	k := 1.0
	// dates is what the dates in front of the clock times gave (see
	// clockTimes); it stays empty for a column of numbers.
	var dates datesRead
	asClock := clock > 0 && clock >= numbers
	if asClock {
		if numbers > 0 {
			other = make([]bool, rows)
			for i := 0; i < rows; i++ {
				if !math.IsNaN(raw[i]) {
					other[i] = true
					if held == 0 {
						heldText = strings.TrimSpace(timeText[i])
					}
					held++
				}
			}
		}
		dates = clockTimes(raw, timeText)
	} else {
		if clock > 0 {
			other = make([]bool, rows)
			for _, i := range clockRows {
				other[i] = true
			}
			held, heldText = clock, strings.TrimSpace(timeText[clockRows[0]])
		}
		switch canonicalClockUnit(units[tcol]) {
		case "ms":
			k = 0.001
		case "us":
			k = 1e-6
		case "s":
			k = 1
		default:
			// Estimate the unit from cadence for plotting only. An observed
			// increment of one can mean either one second or one millisecond.
			l.TimeEstimated, l.unverifiedClock = true, true
			guess := "seconds"
			var d []float64
			for i := 1; i < rows; i++ {
				if dv := raw[i] - raw[i-1]; dv > 0 {
					d = append(d, dv)
				}
			}
			if len(d) > 0 {
				sort.Float64s(d)
				if d[len(d)/2] >= 5 {
					k = 0.001
					guess = "milliseconds"
				}
			}
			l.Warnings = append(l.Warnings, "The numeric time column has no verified unit; "+guess+" were assumed for display.")
		}
	}
	if excluded != nil {
		// The excluded rows are held, as the rows of the other kind are.
		if other == nil {
			other = make([]bool, rows)
		}
		for i, x := range excluded {
			if x {
				other[i] = true
			}
		}
	}
	for i := 1; i < rows; i++ {
		if raw[i] == raw[i-1] {
			if l.sourceRepeats == nil {
				l.sourceRepeats = make([]bool, rows)
			}
			l.sourceRepeats[i] = true
		}
	}
	// Rows whose time could not be read. A row without a time is still a
	// row of the recording: to treat each as the start of a new recording
	// would hide every knock event and every lean stretch next to it. The
	// column cannot be read when no row has a time that can be, or when
	// most of the rows that hold something in it hold neither a number nor
	// a clock time. Rows that hold nothing there do not count against it,
	// and rows whose time is written the other way are held (other), not
	// counted here; nor are the rows of an excluded stretch, which are not
	// counted among the rows either.
	bad, empty, example, mark := 0, 0, "", ""
	for i := 0; i < rows; i++ {
		if !math.IsNaN(raw[i]) || (other != nil && other[i]) {
			continue
		}
		text := strings.TrimSpace(timeText[i])
		switch {
		case text == "":
			empty++
		case noTimeMark(text):
			// "N/A" and the like say that the row holds no time, as an
			// empty cell does: 81 of them in front of 80 dated rows 13
			// hours apart threw every date away, and the rows were taken
			// to be 0.1 s apart (Codex's comment on issue 12, 14:48 UTC).
			empty++
			if mark == "" {
				mark = text
			}
		case example == "":
			example = text
		}
		bad++
	}
	if unread := bad - empty; bad == kept || unread > (kept-empty)/2 {
		if example == "" {
			l.Warnings = append(l.Warnings, fmt.Sprintf("the time column could not be read: none of its %d rows holds a time. Samples are assumed to be 0.1 s apart, so anything that depends on rates of change is approximate and a pause in the recording cannot be seen", kept))
		} else {
			l.Warnings = append(l.Warnings, fmt.Sprintf("the time column could not be read: %d of %d rows hold neither a number nor a clock time this program knows (for example %q). Samples are assumed to be 0.1 s apart, so anything that depends on rates of change is approximate and a pause in the recording cannot be seen", bad, kept, example))
		}
		return evenly()
	}
	switch {
	case example != "":
		example = strconv.Quote(example)
	case mark != "":
		example = strconv.Quote(mark)
	default:
		example = "an empty cell"
	}
	// Normalise: start at zero, never decrease, mark discontinuities.
	var steps []float64
	for i := 1; i < rows; i++ {
		dv := (raw[i] - raw[i-1]) * k
		if (dates.unread != nil && dates.unread[i]) || longStep(dv) {
			// Not a step of the logging rate: two rows twelve hours or more
			// apart have a pause between them, whatever the column holds,
			// and how long lies between two rows where the date changed in
			// a way that could not be read is not known.
			continue
		}
		if dv > 0 {
			steps = append(steps, dv)
		}
	}
	typical := 0.1
	if len(steps) > 0 {
		sort.Float64s(steps)
		typical = steps[len(steps)/2]
	}
	if held > 0 {
		kind, column := "a number", "clock times"
		if !asClock {
			kind, column = "a clock time", "numbers"
		}
		l.Warnings = append(l.Warnings, fmt.Sprintf("%d of %d rows hold %s in a time column read as %s (for example %q). How long lies between them and the other rows is not known: they keep no time of their own and lie in a pause each, as does the row with a time after them, so no rate of change is worked out across them and nothing that needs time as evidence is drawn from them", held, kept, kind, column, heldText))
	}
	// assumed marks the rows whose time is not read from the file, nor
	// worked out between two rows whose time is (Log.TimeAssumed).
	var assumed []bool
	if bad > 0 {
		// Preserve source-clock provenance before fillTimes interpolates
		// blanks. A measured controller value can still lack a measured time.
		l.missingStamps = make(missingClockStamps)
		for i, stamp := range raw {
			if math.IsNaN(stamp) {
				l.missingStamps.mark(i)
			}
		}
		var filled int
		filled, assumed = fillTimes(raw, typical/k, other)
		note := "they were given times in step with the rows around them"
		if filled < bad {
			note = fmt.Sprintf("%d of them were given times in step with the rows around them; the others lie where the recording pauses and start a new stretch", filled)
		}
		if bad > kept/2 {
			// More rows without a time than with one: what the rows took is
			// mostly a guess. The times that were read are kept all the
			// same, so that a pause between them is still seen; one row
			// with a time in front of 99 without one is not a measurement
			// of how long the 99 took.
			l.TimeEstimated = true
			note += ". That is more than half of the rows, so the times of this log are marked as estimates: rates of change are approximate, and the ignition analysis restores no timing from it. The times that could be read are kept, so a pause between them can still be seen"
		}
		l.Warnings = append(l.Warnings, fmt.Sprintf("the time could not be read on %d of %d rows (for example %s); %s", bad, kept, example, note))
	}
	var offset, prev float64
	started := false
	back := 0
	for i := 0; i < rows; i++ {
		v := raw[i] * k
		if math.IsNaN(v) {
			// A row that was given no time, or is held (other): it lies in
			// a pause, and so does the row with a time after it, so that
			// nothing is read across it from either side.
			if started {
				t[i] = prev
			}
			gap[i] = true
			if assumed == nil {
				assumed = make([]bool, rows)
			}
			assumed[i] = true
			continue
		}
		if i > 0 && math.IsNaN(raw[i-1]) {
			gap[i] = true
		}
		if !started {
			offset = -v
			prev = 0
			t[i] = 0
			started = true
			continue
		}
		cur := v + offset
		unread := dates.unread != nil && dates.unread[i]
		switch {
		case cur < prev, unread:
			// Time went backwards: a new recording appended to the file.
			// Or the date in front of the time changed in a way that could
			// not be read, or jumped by more than farDays. Either way, how
			// long lies between this row and the row before is not known.
			offset += prev - cur + typical
			cur = prev + typical
			gap[i] = true
			if l.Restart == nil {
				l.Restart = make([]bool, rows)
			}
			l.Restart[i] = true
			if !unread {
				back++
			}
		case cur-prev > 10*typical && cur-prev > 1.0:
			gap[i] = true
		case longStep(cur - prev):
			// Two rows twelve hours or more apart, by their dates, by the
			// time of day or by a column of elapsed seconds. That is a
			// pause whatever the usual step of the file is: in a file whose
			// rows are written two hours apart it would not stand out by
			// itself, and in one whose rows are all 13 hours apart a value
			// was read off the line between two of them (Codex's comment
			// on issue 12, 13:41 UTC).
			gap[i] = true
		}
		t[i] = cur
		prev = cur
	}
	l.TimeAssumed = assumed
	if back > 0 {
		l.Warnings = append(l.Warnings, fmt.Sprintf("time restarts %d time(s) in this file; the recordings were joined end to end", back))
	}
	l.Warnings = append(l.Warnings, dates.notes...)
	// A time column coarser than the logging rate: a clock that counts
	// whole seconds, written ten times a second, in the whole file or in a
	// part of it. The step of the clock is only known where it moves.
	step := 0.0
	if len(steps) > 0 {
		step = typical
	}
	if s := spreadStamps(t, gap, step); s.coarse {
		l.TimeEstimated, l.coarseClock = true, true
		note := fmt.Sprintf("the time column is coarser than the logging rate: %d of %d rows carry the same time as the row before, and the column moves in steps of about %s. The rows of one step were spread over that step (about %s apart), so times within a step are estimates", s.shared, kept, seconds(typical), seconds(s.pace))
		if s.ends > 0 {
			note += fmt.Sprintf(". %d rows share the first or the last time of a recording. The column does not say how long they took, so they were laid out at the pace of the rows near them", s.ends)
		}
		if s.holes > 0 {
			note += fmt.Sprintf(". %d rows share a time after which the column moves on by more than its usual step. Whether they took one step or all of that time is not known; they were laid out over it at about the pace of the rows near them", s.holes)
		}
		note += ". Rates of change are approximate, and timing is not restored from this log"
		if s.guessed > 0 {
			note += fmt.Sprintf(". %d rows lie where the column changes too rarely to tell how far apart they are; they were laid out at that pace as a guess", s.guessed)
		}
		l.Warnings = append(l.Warnings, note)
	}
	return t, gap
}

// seconds prints a length of time for a note.
func seconds(v float64) string {
	switch {
	case v >= 10:
		return fmt.Sprintf("%.0f s", v)
	case v >= 1:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", v), ".0") + " s"
	default:
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", v), "0"), ".") + " s"
	}
}

// spread is what spreadStamps found and did.
type spread struct {
	shared  int     // rows that carry the same time as the row before
	guessed int     // rows in a stretch without a complete stamp: their pace is a guess
	pace    float64 // the time between two rows that shared a time, as they were laid out
	coarse  bool    // the times of the rows are estimates
	ends    int     // rows on a first or last time of a stretch that three rows or more share
	holes   int     // rows on a time in the middle of a stretch that three rows or more share, laid out over more than a usual step of the column
}

// spreadStamps deals with rows that carry the same time as the row before.
// Left alone, each of them would count for a whole step of the clock. A
// stretch is the part of the file between two pauses, and a stamp one time
// of the column with the rows that carry it. step is the usual step of the
// column from one row to the next (0 where it is not known).
//
// The rows of a stamp in the middle of a stretch are spread evenly up to the
// next stamp: the clock shows where they begin and where they end. Where the
// column then moves on by more than twice what those rows need at the pace
// of the rows near them, there is a hole in the clock after them; they are
// laid out at that pace, and the hole stays a hole.
//
// The rows of the first and of the last stamp of a stretch have no such
// frame. Those of a first stamp are laid out so that they end where the next
// stamp begins, those of a last stamp run on from it, both at the pace of
// the nearest complete stamps of the stretch (the stamps of the whole file
// where the stretch has none). How long such rows took is not in the column:
// the clock may have stood still while they were written, it may count in
// coarser steps there, or they may have been written in a burst. They are
// given the longest of these readings. A run of lean readings on them is
// then not cut short, and where three rows or more share such a time the
// times count as estimates, so nothing that needs time as evidence is drawn
// from the log.
//
// The times are estimates (coarse) when more than one row in ten of a
// stretch shares its time, when three rows or more share the first or the
// last time of a stretch, or when three rows or more share a time in the
// middle and had to be laid out over more than one and a half usual steps of
// the column (a hole in the clock after them: whether they took one step or
// all of it is not known). Two rows that share a time now and then, a fine
// clock with some jitter, do not count as such by themselves, and neither do
// the rows of a few steps in the middle of a stretch that each keep the
// length of a usual step.
func spreadStamps(t []float64, gap []bool, step float64) spread {
	var s spread
	n := len(t)
	type run struct{ at, count int }
	var stretches [][]run
	for a := 0; a < n; {
		b := a + 1
		for b < n && !gap[b] {
			b++
		}
		var runs []run
		repeated := 0
		for i := a; i < b; {
			j := i + 1
			for j < b && t[j] == t[i] {
				j++
			}
			runs = append(runs, run{i, j - i})
			repeated += j - i - 1
			i = j
		}
		// A clock coarser than the logging rate in this stretch, whatever
		// the rest of the file does.
		if repeated > (b-a)/10 {
			s.coarse = true
		}
		s.shared += repeated
		stretches = append(stretches, runs)
		a = b
	}
	if s.shared == 0 {
		return spread{}
	}
	// complete is the time per row of stamp k of a stretch, which has a stamp
	// before and after it.
	complete := func(runs []run, k int) float64 {
		return (t[runs[k+1].at] - t[runs[k].at]) / float64(runs[k].count)
	}
	// The pace of the file: time per row in the stamps that have a stamp
	// before and after them. Where there is none, the fuller of two stamps
	// that are both cut short is the better guide; failing that, a tenth of
	// a second.
	var paces, rough []float64
	for _, runs := range stretches {
		for k := 1; k+1 < len(runs); k++ {
			paces = append(paces, complete(runs, k))
		}
		if len(runs) == 2 {
			rough = append(rough, (t[runs[1].at]-t[runs[0].at])/float64(max(runs[0].count, runs[1].count)))
		}
	}
	known := len(paces) > 0
	filePace := 0.1
	switch {
	case known:
		sort.Float64s(paces)
		filePace = paces[len(paces)/2]
	case len(rough) > 0:
		sort.Float64s(rough)
		filePace = rough[len(rough)/2]
	}
	// used holds the time between two rows of each stamp of more than one
	// row, as it was laid out.
	var used []float64
	for _, runs := range stretches {
		rows, repeats := 0, false
		stamps := make([]float64, len(runs))
		for k, r := range runs {
			stamps[k] = t[r.at]
			rows += r.count
			repeats = repeats || r.count > 1
		}
		if !repeats {
			continue
		}
		if !known || len(runs) < 3 {
			s.guessed += rows
		}
		// near is the pace at stamp k of the stretch: that of the (up to
		// three) complete stamps nearest to it. A file whose logging rate
		// changes keeps the rate of the part the stamp is in. It reads the
		// stamps as the file gave them, not the rows as laid out so far.
		near := func(k int) float64 {
			var ps []float64
			for d := 1; d < len(runs) && len(ps) < 3; d++ {
				for _, j := range [2]int{k - d, k + d} {
					if j >= 1 && j+1 < len(runs) && len(ps) < 3 {
						ps = append(ps, (stamps[j+1]-stamps[j])/float64(runs[j].count))
					}
				}
			}
			if len(ps) == 0 {
				return filePace
			}
			sort.Float64s(ps)
			return ps[len(ps)/2]
		}
		for k, r := range runs {
			var each float64
			switch {
			case k > 0 && k+1 < len(runs):
				// A stamp in the middle of the stretch.
				each = (stamps[k+1] - stamps[k]) / float64(r.count)
				if r.count > 1 {
					if p := near(k); each > 2*p*(1+1e-9) {
						// A hole in the clock after these rows.
						each = p
					}
					if r.count > 2 && step > 0 && float64(r.count)*each > 1.5*step {
						s.coarse = true
						s.holes += r.count
					}
				}
				for j := 0; j < r.count; j++ {
					t[r.at+j] = stamps[k] + float64(j)*each
				}
			case r.count == 1:
				// One row on the first or the last time of the stretch. A
				// first row that the next stamp follows later than the rows
				// near it follow each other is moved up to it: with a coarse
				// clock it is the last row of its step.
				if k+1 < len(runs) {
					each = math.Min(near(k), stamps[k+1]-stamps[k])
					if step > 0 {
						each = math.Min(each, step)
					}
					t[r.at] = stamps[k+1] - each
				}
			default:
				// Several rows on the first or the last time of the stretch.
				if r.count > 2 {
					s.coarse = true
					s.ends += r.count
				}
				each = near(k)
				if k+1 < len(runs) {
					for j := 0; j < r.count; j++ {
						t[r.at+j] = stamps[k+1] - float64(r.count-j)*each
					}
				} else {
					for j := 0; j < r.count; j++ {
						t[r.at+j] = stamps[k] + float64(j)*each
					}
				}
			}
			if r.count > 1 {
				used = append(used, each)
			}
		}
	}
	s.pace = filePace
	if len(used) > 0 {
		sort.Float64s(used)
		s.pace = used[len(used)/2]
	}
	// Time starts at zero and never runs backwards, across stretches too.
	// The rows of a first stamp can reach back past the end of the stretch
	// before, and those of a last stamp past the start of the next: how long
	// the pause between the two was is then not known, and a usual step of
	// the column is left between them, as it is where the time starts again.
	if n > 0 && t[0] != 0 {
		first := t[0]
		for i := range t {
			t[i] -= first
		}
	}
	shift := 0.0
	for i := 1; i < n; i++ {
		t[i] += shift
		if t[i] < t[i-1] {
			least := t[i-1]
			if gap[i] {
				least += step
			}
			shift += least - t[i]
			t[i] = least
		}
	}
	return s
}

// noTimeMark reports whether a cell of the time column says that the row
// holds no time, as a logger may write before its clock has started: "N/A",
// "NA", "#N/A", one or two dashes, "null", "none" or "NaN", in capitals or
// not. Such a cell counts as an empty one.
func noTimeMark(s string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"`))) {
	case "n/a", "na", "#n/a", "-", "--", "null", "none", "nan":
		return true
	}
	return false
}

// fillTimes gives the rows of raw that hold no time (NaN) one, where the
// rows around them show that the recording ran on: a run of such rows
// between two rows that are no further apart than three typical steps per
// row is spread evenly between them, and a run at the start or the end of
// the file continues at the typical step. Runs that lie in a pause stay
// without a time, and so does a run between two rows twelve hours or more
// apart, whatever the typical step. The rows marked in held (nil for none)
// are on another clock: they are not filled, and a run next to one goes by
// the row on its other side only, as at the start or the end of the file.
// It returns the number of rows filled, and marks those that were given a
// time from one side only (nil for none): their time is an assumption.
func fillTimes(raw []float64, typical float64, held []bool) (int, []bool) {
	n, filled := len(raw), 0
	var assumed []bool
	if !(typical > 0) {
		return 0, nil
	}
	assume := func(m int) {
		if assumed == nil {
			assumed = make([]bool, n)
		}
		assumed[m] = true
	}
	other := func(i int) bool { return held != nil && held[i] }
	for i := 0; i < n; {
		if !math.IsNaN(raw[i]) || other(i) {
			i++
			continue
		}
		j := i
		for j < n && math.IsNaN(raw[j]) && !other(j) {
			j++
		}
		// Rows i..j-1 hold no time; a is the row before, j the row after.
		// A held row is no row to go by.
		a := i - 1
		before, after := a >= 0 && !other(a), j < n && !other(j)
		switch {
		case !before && !after:
			// Nothing to go by.
		case !before:
			for m := j - 1; m >= i; m-- {
				raw[m] = raw[m+1] - typical
				filled++
				assume(m)
			}
		case !after:
			for m := i; m < j; m++ {
				raw[m] = raw[m-1] + typical
				filled++
				assume(m)
			}
		default:
			span, parts := raw[j]-raw[a], float64(j-a)
			if span > 0 && span <= 3*typical*parts && !longStep(span) {
				for m := i; m < j; m++ {
					raw[m] = raw[a] + span*float64(m-a)/parts
					filled++
				}
			}
		}
		i = j
	}
	return filled, assumed
}

// zoneBehindTwelve takes a zone ("Z", "+09:00") off the end of s where
// "AM" or "PM" stands in front of it, behind a time written with colons. It
// returns what stands in front of the zone, and the zone as an offset in
// seconds east of UTC.
func zoneBehindTwelve(s string) (head string, zone bool, offset float64, ok bool) {
	switch m := zoneSuffix.FindStringIndex(s); {
	case m != nil:
		head, offset = strings.TrimSpace(s[:m[0]]), zoneOffset(s[m[0]:])
	case strings.HasSuffix(s, "Z") || strings.HasSuffix(s, "z"):
		head = strings.TrimSpace(s[:len(s)-1])
	default:
		return "", false, 0, false
	}
	up := strings.ToUpper(head)
	for _, suf := range []string{"A.M.", "P.M.", "AM", "PM"} {
		if strings.HasSuffix(up, suf) && strings.Contains(head, ":") {
			return head, true, offset, true
		}
	}
	return "", false, 0, false
}

// A zone at the end of a time: "+02:00", "-0500", "+02".
var zoneSuffix = regexp.MustCompile(`[+-]\d{2}(:?\d{2})?$`)

// halfDay is twelve hours, in seconds. A time of day without a date that
// falls by more than this from one row to the next is read as midnight
// passed. Two rows this far apart, or further, have a pause between them,
// whatever the time column holds.
const halfDay = 43200

// longStep reports whether a step from one row to the next is twelve hours
// or more. The times of the rows are sums of decimal fractions, which do
// not come out exact: two rows written exactly twelve hours apart can come
// out a few trillionths of a second short of it. A step short of twelve
// hours by no more than a microsecond counts as twelve hours.
func longStep(d float64) bool {
	return d >= halfDay-1e-6
}

// farDays is how many days the date in front of a clock time may move by
// from one row to the next and still be taken as written. A larger jump,
// forward or back, is a clock that was set: a device that does not know the
// date yet may write one such as 1970-01-01 until it is set, and how long
// lies between the two rows is then not known.
const farDays = 366

// clockStamp is one field of a column of clock times.
type clockStamp struct {
	tod    float64 // the time of day, or an elapsed time written with colons, in seconds
	date   string  // what stands in front of the time, as written; "" when nothing does
	zone   bool    // a zone stands at the end
	offset float64 // that zone, in seconds east of UTC
}

// parseClock reads a time of day or an elapsed time written with colons and
// returns it in seconds, without what stands around it (see readStamp).
func parseClock(s string) (float64, bool) {
	st, ok := readStamp(s)
	return st.tod, ok
}

// readStamp reads a time of day or an elapsed time written with colons. It
// accepts minutes:seconds and hours:minutes:seconds, a fraction after a
// point, a comma or a third colon ("15:30:20:100"), a date in front,
// "AM"/"PM" behind, and a zone ("Z", "+02:00") at the end, also behind
// "AM"/"PM" ("07:00:00.000 AM +09:00"). Two parts are
// minutes and seconds, except with "AM"/"PM" or behind a date written in
// numbers, where they are hours and minutes. The date is returned as it is
// written and the zone as an offset; what they do to the time of a row is
// for clockTimes to say.
func readStamp(s string) (st clockStamp, ok bool) {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"`))
	// A zone behind "AM"/"PM": the time in front of it is read as a
	// twelve-hour clock below (Codex's comment on issue 12, 14:48 UTC).
	if head, zone, offset, ok := zoneBehindTwelve(s); ok {
		s, st.zone, st.offset = head, zone, offset
	}
	// A twelve-hour clock.
	twelve, pm := false, false
	up := strings.ToUpper(s)
	for _, suf := range []string{"A.M.", "P.M.", "AM", "PM"} {
		if strings.HasSuffix(up, suf) {
			twelve, pm = true, suf[0] == 'P'
			s = strings.TrimSpace(s[:len(s)-len(suf)])
			break
		}
	}
	if !twelve {
		if strings.HasSuffix(s, "Z") || strings.HasSuffix(s, "z") {
			s = strings.TrimSpace(s[:len(s)-1])
			st.zone = true
		} else if strings.Contains(s, ":") {
			if m := zoneSuffix.FindStringIndex(s); m != nil && strings.Contains(s[:m[0]], ":") {
				st.zone, st.offset = true, zoneOffset(s[m[0]:])
				s = strings.TrimSpace(s[:m[0]])
			}
		}
	}
	// A date in front ("2026-06-01 12:34:56.7" or "2026-06-01T12:34:56").
	if i := strings.LastIndexAny(s, " T"); i >= 0 {
		st.date = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(s[:i]), ","))
		s = s[i+1:]
	}
	p := strings.Split(s, ":")
	if len(p) < 2 || len(p) > 4 {
		return st, false
	}
	frac := 0.0
	if len(p) == 4 {
		// The last field is a fraction of a second: three digits are
		// milliseconds, and any other width is read the same way, as the
		// digits behind the point.
		d := p[3]
		if d == "" || len(d) > 9 || strings.Trim(d, "0123456789") != "" {
			return st, false
		}
		v, err := strconv.ParseFloat("0."+d, 64)
		if err != nil {
			return st, false
		}
		frac, p = v, p[:3]
	}
	var total float64
	for i, part := range p {
		part = strings.Replace(part, ",", ".", 1)
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
			return st, false
		}
		if i < len(p)-1 && v != math.Trunc(v) {
			return st, false
		}
		if twelve && i == 0 {
			if v < 1 || v > 12 {
				return st, false
			}
			if v == 12 {
				v = 0
			}
			if pm {
				v += 12
			}
		}
		total = total*60 + v
	}
	if len(p) == 2 && (twelve || dateNumbers.MatchString(st.date)) {
		// "3:30 PM" is hours and minutes, not minutes and seconds. So is
		// "23:58" behind a date: what follows a date is a time of day,
		// not an elapsed time.
		total *= 60
	}
	st.tod = total + frac
	return st, true
}

// zoneOffset turns a zone as zoneSuffix finds it ("+02:00", "-0500", "+02")
// into seconds east of UTC.
func zoneOffset(z string) float64 {
	digits := strings.Replace(z[1:], ":", "", 1)
	hours, _ := strconv.Atoi(digits[:2])
	minutes := 0
	if len(digits) == 4 {
		minutes, _ = strconv.Atoi(digits[2:])
	}
	offset := float64(hours*3600 + minutes*60)
	if z[0] == '-' {
		return -offset
	}
	return offset
}

// A date in front of a clock time, as three numbers with "-", "/" or "."
// between them.
var dateNumbers = regexp.MustCompile(`^(\d{1,4})([-/.])(\d{1,2})([-/.])(\d{1,4})$`)

// Whether a date could be read.
const (
	dateRead  = iota // it names a day
	dateForm         // not a date this program reads, or not a day of the calendar
	dateOrder        // the year stands last, and which of the two numbers before it is the day cannot be told
)

// dateBook reads the dates of one clock column.
//
// A date with a four-digit year first is year, month, day ("2026-12-05",
// "2026/12/05"): nobody writes the day before the month behind the year.
// A date with the year last is written day first in most of the world and
// month first in the United States, and "05/12/2026" does not say which.
// A number above 12 does: it can only be the day. Where the dates of the
// file hold such a number in one of the two places, and never in the other,
// every date of the file is read that way. Where they do not, the order is
// not guessed: such a date names no day.
type dateBook struct {
	looked                bool // the dates of the file were looked through
	firstOver, secondOver bool // a date with the year last holds a number above 12 in its first, its second place
}

// yearLast returns the numbers of a date that is written with the year
// last: the two in front of the year, in the order written, and the year.
func yearLast(text string) (first, second, year int, ok bool) {
	m := dateNumbers.FindStringSubmatch(text)
	if m == nil || m[2] != m[4] || len(m[5]) != 4 || len(m[1]) > 2 {
		return 0, 0, 0, false
	}
	first, _ = strconv.Atoi(m[1])
	second, _ = strconv.Atoi(m[3])
	year, _ = strconv.Atoi(m[5])
	return first, second, year, true
}

// day returns the number of the day a date names (see dayNumber), or why
// it names none. column is the clock column the date stands in.
func (b *dateBook) day(text string, column []string) (int, int) {
	m := dateNumbers.FindStringSubmatch(text)
	if m == nil || m[2] != m[4] {
		return 0, dateForm
	}
	if len(m[1]) == 4 && len(m[5]) <= 2 {
		year, _ := strconv.Atoi(m[1])
		month, _ := strconv.Atoi(m[3])
		day, _ := strconv.Atoi(m[5])
		return dayNumber(year, month, day)
	}
	first, second, year, ok := yearLast(text)
	if !ok {
		return 0, dateForm
	}
	if !b.looked {
		b.looked = true
		last := ""
		for _, s := range column {
			st, ok := readStamp(s)
			if !ok || st.date == last {
				continue
			}
			last = st.date
			if f, s, _, ok := yearLast(st.date); ok {
				b.firstOver = b.firstOver || f > 12
				b.secondOver = b.secondOver || s > 12
			}
		}
	}
	switch {
	case b.firstOver && !b.secondOver:
		return dayNumber(year, second, first)
	case b.secondOver && !b.firstOver:
		return dayNumber(year, first, second)
	}
	return 0, dateOrder
}

// dayNumber counts the days from 1 January 1970 to a day of the calendar,
// or says that the calendar has no such day.
func dayNumber(year, month, day int) (int, int) {
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return 0, dateForm
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day {
		return 0, dateForm // the month has no such day
	}
	return int(t.Unix() / 86400), dateRead
}

// datesRead is what the dates in front of the clock times of a file gave.
type datesRead struct {
	read   bool     // a date was read, and counts in the times of the rows
	unread []bool   // the rows before which the date changes in a way that could not be read, or jumps by more than farDays; nil when there is none
	notes  []string // what the log's notes say about those rows
}

// clockTimes reads a column of clock times into raw, in seconds: the time
// of day of each row plus a day for each midnight since the first row. A
// row that holds no clock time is NaN.
//
// A date in front of the time counts. The day a row lies on is then the day
// its date names, so two rows a day apart are a day apart, and a clock that
// is set back shows as time that goes backwards. Without a date, only the
// time of day is known: a fall of more than twelve hours is read as
// midnight passed, a smaller one is left as time that goes backwards, and a
// whole day between two rows cannot be seen.
//
// Where the date changes from one row to the next and one of the two dates
// names no day (dateBook), only the time of day tells how far apart the two
// rows are, as without a date: a fall of more than twelve hours is midnight
// passed, and the day is carried over. Where the time of day does not fall
// that far, the change of date shows that a day or more lies between the
// rows that the time of day does not show, and how long is not known. The
// row is marked, and buildTime starts a new recording there. So it is where
// the date jumps by more than farDays, forward or back: the days of the
// rows that follow are then counted from the date after the jump.
//
// A zone at the end counts where it changes: a time is moved by what its
// zone differs from the first zone of the file, so that a moment written
// with two offsets is one time. The time of day that passes midnight is
// then the moved one, the time of day in the first zone. Rows that all carry
// the same zone, or none, are left as they are written.
func clockTimes(raw []float64, timeText []string) datesRead {
	var out datesRead
	var book dateBook
	var (
		day      int          // days from the day of the first row to the day of this one, both in the first zone of the file
		written  int          // the same by the calendar of the zone each row is written in
		base     int          // the number of the day the first row was written on, once a date was read
		last     = math.NaN() // the time of day of the row read last, in the first zone
		prevDate string       // the date in front of it, "" for none
		prevDay  int          // the number of the day it names
		prevWhy  = dateForm   // or why it names none
		lastRead string       // the last date that named a day, as written
		zoned    bool         // a row carried a zone
		zone     float64      // the first zone of the file
		shift    float64      // the zone that applies now, less that first zone
	)
	// lost counts the rows marked because a date names no day, for each
	// reason; example holds the dates of the first of them. jumps and jumped
	// do the same for the rows marked because the date jumps by more than
	// farDays.
	var lost [dateOrder + 1]int
	var example [dateOrder + 1][2]string
	var jumps int
	var jumped [2]string
	for i := range raw {
		st, ok := readStamp(timeText[i])
		if !ok {
			raw[i] = math.NaN()
			continue
		}
		if st.zone {
			if !zoned {
				zoned, zone = true, st.offset
			}
			shift = st.offset - zone
		}
		// tod is the time of day in the first zone of the file, and ahead
		// how many days the calendar of that zone is ahead of the calendar
		// of the zone the time is written in: 23:00 in a zone nine hours
		// behind the first is 08:00 there, on the next day.
		tod, ahead := st.tod, 0
		if shift != 0 {
			tod -= shift
			if st.tod < 86400 { // a time of day, not an elapsed time
				days := math.Floor(tod / 86400)
				tod -= 86400 * days
				ahead = int(days)
			}
		}
		num, why := 0, dateForm
		switch {
		case st.date == "":
		case st.date == prevDate:
			num, why = prevDay, prevWhy
		default:
			num, why = book.day(st.date, timeText)
		}
		// midnight is set where the time of day falls by more than twelve
		// hours: by the time of day alone, this row lies on the day after
		// the row before.
		midnight := !math.IsNaN(last) && tod < last-halfDay
		// unknown is set where how long lies between this row and the row
		// before is not known: the date changes, this one or the one before
		// names no day, and the time of day shows no midnight; or the date
		// jumps by more than farDays (jump).
		unknown, jump := false, false
		switch {
		case st.date != "" && st.date == prevDate:
			// The date of the row before: written on the same day,
			// whatever the time of day does.
			day = written + ahead
		case why == dateRead && out.read && (prevDate == "" || prevWhy == dateRead):
			// A date that names a day, after a row whose date names one or
			// that has none.
			if w := num - base; w-written > farDays || written-w > farDays {
				// A clock that was set. The row keeps the day of the row
				// before, and the days of the rows that follow are counted
				// from its date.
				unknown, jump = true, true
				base = num - written
			} else {
				written = w
			}
			day = written + ahead
		case st.date != "" && prevDate != "" && !midnight:
			// The date changes, this one or the one before names no day,
			// and the time of day shows no midnight: the change of date
			// shows a day or more between the two rows that the time of day
			// does not show. The days of the rows that follow are counted
			// from this one.
			unknown = true
			day = written + ahead
			if why == dateRead {
				base, out.read = num-written, true
			}
		default:
			// No date on this row, or none on the row before, or a change
			// of date that only the time of day can tell: a time of day
			// starts again at midnight, and the day is carried over.
			if midnight {
				day++
			}
			written = day - ahead
			if why == dateRead {
				base, out.read = num-written, true
			}
		}
		if unknown {
			if out.unread == nil {
				out.unread = make([]bool, len(raw))
			}
			out.unread[i] = true
			if jump {
				if jumps == 0 {
					jumped = [2]string{lastRead, st.date}
				}
				jumps++
			} else {
				// The reason is that of the date that names no day.
				reason := why
				if reason == dateRead {
					reason = prevWhy
				}
				if lost[reason] == 0 {
					example[reason] = [2]string{prevDate, st.date}
				}
				lost[reason]++
			}
		}
		if why == dateRead {
			lastRead = st.date
		}
		last, prevDate, prevDay, prevWhy = tod, st.date, num, why
		raw[i] = tod + 86400*float64(day)
	}
	const joined = "How long lies between the rows there is not known, so the log has a gap at each such place and the recordings were joined end to end"
	const noMidnight = "and the time of day does not fall there by more than twelve hours, as it does at midnight. The change of date shows that a day or more lies between the rows, which the time of day does not show"
	if n := lost[dateOrder]; n > 0 {
		out.notes = append(out.notes, fmt.Sprintf("the date in the time column changes %d time(s) where its day cannot be told from its month (for example from %q to %q), %s. The year stands last, and only a number above 12 that always stands in the same one of the two places before it would show which of them is the day. %s", n, example[dateOrder][0], example[dateOrder][1], noMidnight, joined))
	}
	if n := lost[dateForm]; n > 0 {
		out.notes = append(out.notes, fmt.Sprintf("the date in the time column changes %d time(s) to or from a date this program cannot read (for example from %q to %q), %s. %s", n, example[dateForm][0], example[dateForm][1], noMidnight, joined))
	}
	if jumps > 0 {
		out.notes = append(out.notes, fmt.Sprintf("the date in the time column jumps by more than %d days %d time(s) (for example from %q to %q), as where the clock of the device was set: one that does not know the date yet may write a date such as 1970-01-01 until it is set. %s", farDays, jumps, jumped[0], jumped[1], joined))
	}
	return out
}

// headerFields splits a header line. A delimiter at the end of the line
// leaves an empty last field, which is not a column.
func headerFields(ln string, delim byte) []string {
	f := splitLine(ln, delim)
	if n := len(f); n > 1 && strings.TrimSpace(f[n-1]) == "" {
		f = f[:n-1]
	}
	return f
}

// rowFields splits a line under the header and reports whether it has one
// field per column. One extra empty field from a trailing delimiter is
// accepted and dropped.
func rowFields(ln string, delim byte, ncol int) ([]string, bool) {
	f := splitLine(ln, delim)
	if len(f) == ncol+1 && strings.TrimSpace(f[ncol]) == "" {
		f = f[:ncol]
	}
	return f, len(f) == ncol
}

// splitLine splits one CSV line, honouring double quotes.
func splitLine(ln string, delim byte) []string {
	if !strings.Contains(ln, `"`) {
		return strings.Split(ln, string(delim))
	}
	var out []string
	var b strings.Builder
	quoted := false
	for i := 0; i < len(ln); i++ {
		ch := ln[i]
		switch {
		case ch == '"':
			if quoted && i+1 < len(ln) && ln[i+1] == '"' {
				b.WriteByte('"')
				i++
			} else {
				quoted = !quoted
			}
		case ch == delim && !quoted:
			out = append(out, b.String())
			b.Reset()
		default:
			b.WriteByte(ch)
		}
	}
	return append(out, b.String())
}

// parseNumber reads one field. Text that is not a number becomes NaN, except
// for on/off style flags.
func parseNumber(s string, delim byte) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return math.NaN()
	}
	if delim != ',' && strings.Count(s, ",") == 1 && !strings.Contains(s, ".") {
		s = strings.Replace(s, ",", ".", 1) // decimal comma
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		if math.IsInf(v, 0) {
			return math.NaN()
		}
		return v
	}
	switch strings.ToLower(s) {
	case "on", "true", "yes":
		return 1
	case "off", "false", "no":
		return 0
	}
	return math.NaN()
}

// headsBetter says whether h, the line between a line f taken for the
// heading and a row of readings under both, is the heading instead: it
// names more columns than f, and no more than half of the names in it are
// units this program knows. f is then a title or a line of group names
// above the heading (line 23cc). A row of units names no more columns than
// the heading above it, or is mostly units.
func headsBetter(f, h []string) bool {
	return named(h) > named(f) && 2*unitsIn(h) <= named(h)
}

// named counts the fields of f that hold a name.
func named(f []string) int {
	n := 0
	for _, s := range f {
		if strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"`)) != "" {
			n++
		}
	}
	return n
}

// unitsIn counts the fields of f that hold a unit this program knows.
func unitsIn(f []string) int {
	n := 0
	for _, s := range f {
		if u := normUnit(strings.Trim(strings.TrimSpace(s), `"`)); u != "" && isUnit(u) {
			n++
		}
	}
	return n
}

// dataRow says whether f, a line under the heading heads, is a row of
// readings: at least half of its fields hold a number or a clock time, or
// it is a row of one source of a log merged by time (readingsRow).
func dataRow(heads, f []string, delim byte) bool {
	return numericShare(f, delim) >= 0.5 || readingsRow(heads, f, delim)
}

// readingsRow says whether f, a line under the heading heads, holds the
// readings of one source of a log merged by time, as a row of a wideband
// controller does that holds only the time and the controller's reading
// (line 23ca): at least two of its fields are filled, every filled one
// holds a number or a clock time, and each sits under a named column. A
// field that holds only "N/A" or the like (noTimeMark) counts as empty. A
// row of units is never all numbers, and a title above the heading is not
// taken for the heading of such a row where one of its readings has no
// name over it.
func readingsRow(heads, f []string, delim byte) bool {
	n := 0
	for c, s := range f {
		if strings.TrimSpace(s) == "" || noTimeMark(s) {
			continue
		}
		if c >= len(heads) || strings.TrimSpace(strings.Trim(strings.TrimSpace(heads[c]), `"`)) == "" {
			return false
		}
		if math.IsNaN(parseNumber(s, delim)) {
			if _, ok := parseClock(strings.TrimSpace(s)); !ok {
				return false
			}
		}
		n++
	}
	return n >= 2
}

func numericShare(f []string, delim byte) float64 {
	if len(f) == 0 {
		return 0
	}
	n := 0
	for _, s := range f {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !math.IsNaN(parseNumber(s, delim)) {
			n++
		} else if _, ok := parseClock(s); ok {
			n++
		}
	}
	return float64(n) / float64(len(f))
}

func medianAbs(v []float64) float64 {
	var a []float64
	for _, x := range v {
		if !math.IsNaN(x) {
			a = append(a, math.Abs(x))
		}
	}
	if len(a) == 0 {
		return 0
	}
	sort.Float64s(a)
	return a[len(a)/2]
}

func maxOf(v []float64) float64 {
	m := math.Inf(-1)
	for _, x := range v {
		if !math.IsNaN(x) && x > m {
			m = x
		}
	}
	return m
}

func minOf(v []float64) float64 {
	m := math.Inf(1)
	for _, x := range v {
		if !math.IsNaN(x) && x < m {
			m = x
		}
	}
	return m
}

// GapColumn is the header of the column in which this tool's own CSV
// layout marks the rows that follow a stretch without readings, such as
// when the link to the logger was lost: 1 on such a row, 0 elsewhere. The
// reader turns it back into gaps and keeps no channel for it, so that no
// analysis bridges a stretch the log holds nothing about, however short it
// is next to the logging rate.
const GapColumn = "Link lost before this row"

// PortChange is what this tool's own CSV layout says of a stretch without
// readings where the link to the logger was lost on one port and came
// back on another: the line LinkPortsLine, before the first row after it.
// Nothing else of the device is written.
type PortChange struct {
	LostOn string `json:"lostOn"`
	BackOn string `json:"backOn"`
}

// Changed reports whether c names two ports, and two different ones: only
// then is the line written, or read.
func (c PortChange) Changed() bool {
	return c.LostOn != "" && c.BackOn != "" && !strings.EqualFold(c.LostOn, c.BackOn)
}

const (
	linkPortsPrefix = "# gc8tune link lost on "
	linkPortsBack   = ", back on "
)

// LinkPortsLine is the line that says c, with its line end. Each port is
// quoted as Go quotes a string.
func LinkPortsLine(c PortChange) string {
	return linkPortsPrefix + strconv.Quote(c.LostOn) + linkPortsBack + strconv.Quote(c.BackOn) + "\r\n"
}

// LinkPorts reads such a line, with or without its line end. ok is false
// for any other line, and for one whose ports Changed does not take.
func LinkPorts(line []byte) (PortChange, bool) {
	if len(line) < len(linkPortsPrefix) || string(line[:len(linkPortsPrefix)]) != linkPortsPrefix {
		return PortChange{}, false
	}
	return linkPortsOf(string(line))
}

func linkPortsOf(line string) (PortChange, bool) {
	rest, found := strings.CutPrefix(line, linkPortsPrefix)
	if !found {
		return PortChange{}, false
	}
	rest = strings.TrimSuffix(strings.TrimSuffix(rest, "\n"), "\r")
	lost, err := strconv.QuotedPrefix(rest)
	if err != nil || lost[0] != '"' {
		return PortChange{}, false
	}
	back, found := strings.CutPrefix(rest[len(lost):], linkPortsBack)
	if !found || !strings.HasPrefix(back, `"`) {
		return PortChange{}, false
	}
	var c PortChange
	if c.LostOn, err = strconv.Unquote(lost); err != nil {
		return PortChange{}, false
	}
	if c.BackOn, err = strconv.Unquote(back); err != nil || !c.Changed() {
		return PortChange{}, false
	}
	return c, true
}

// MissedScanColumn marks the first complete row after one or more failed
// scans. A later success on the same open link can carry this marker.
const MissedScanColumn = "Scan missed before this row"

// BoundaryColumn preserves breaks in normalized exports: 1 is a gap
// without a recorded cause, 2 starts a new clock with unknown elapsed time.
// A clock restart may coincide with a missed scan or a link loss.
const BoundaryColumn = "Gap before this row"

// rowTimeColumn is optional metadata in normalized CSVs. 0 adds no
// restriction, 1 marks an assumed display time, and 2 marks an assumed row
// held at a clock boundary. I preserves a missing source timestamp that was
// interpolated between recorded times, without changing the display clock
// or existing aligned sizing. A 2 uses the same reconstruction as a held
// original row, so repeated display times never become a coarse clock.
const rowTimeColumn = "Row time provenance"

func rowTimeHeading(h string) bool {
	if end := strings.IndexAny(h, "(["); end >= 0 {
		h = h[:end]
	}
	return strings.EqualFold(strings.TrimSpace(h), rowTimeColumn)
}

// A full-width input can acquire a display clock and boundary metadata on
// export. Allow one of each metadata column in addition to the signal limit.
// normalizedMetadata names those of them the heading has, in this order.
func normalizedMetadata(heads []string) []string {
	var found []string
	for _, name := range []string{"Time (s)", rowTimeColumn, BoundaryColumn, GapColumn, MissedScanColumn} {
		if slices.ContainsFunc(heads, func(h string) bool { return strings.EqualFold(strings.TrimSpace(h), name) }) {
			found = append(found, name)
		}
	}
	return found
}

// AppendCSVSeconds appends an elapsed time with at least three decimal places
// and enough precision to read back the same float64 from that field.
func AppendCSVSeconds(dst []byte, seconds float64) []byte {
	start := len(dst)
	dst = strconv.AppendFloat(dst, seconds, 'f', -1, 64)
	point := bytes.IndexByte(dst[start:], '.')
	if point < 0 {
		return strconv.AppendFloat(dst[:start], seconds, 'f', 3, 64)
	}
	if digits := len(dst) - start - point - 1; digits < 3 {
		return append(dst, "000"[digits:]...)
	}
	return dst
}

// WriteCSV writes a log in this tool's own CSV layout: a "Time (s)" column
// followed by one column per channel and any saved scan or link markers.
// Before a row of LinkLosses with a PortChanges entry goes the line that
// says on which ports that link was lost and came back (LinkPortsLine).
func WriteCSV(w io.Writer, l *Log) error {
	if l.TimeAssumed != nil && len(l.TimeAssumed) != len(l.Time) {
		return errors.New("row time provenance does not match the number of timestamps")
	}
	saveTime := l.hasRowTimeColumn || len(l.missingStamps) > 0 || slices.Contains(l.TimeAssumed, true) || l.rowScopedSourceClock()
	bw := bufio.NewWriter(w)
	otherGaps := false
	for i := 1; i < len(l.Gap) && i < len(l.Time); i++ {
		if l.Restarts(i) || (l.Gap[i] && !l.LinkLosses[i] && !l.MissedScans[i]) {
			otherGaps = true
			break
		}
	}
	chans := writeCSVHeading(bw, l, l.LinkLosses != nil, otherGaps, saveTime, "") // normalized exports may have different signal columns
	var stamp float64
	var timeField []byte
	for i := range l.Time {
		if c := l.PortChanges[i]; l.LinkLosses[i] && c.Changed() {
			bw.WriteString(LinkPortsLine(c))
		}
		if l.sourceRepeats == nil || !l.sourceRepeats[i] {
			stamp = l.Time[i]
		}
		timeField = AppendCSVSeconds(timeField[:0], stamp)
		bw.Write(timeField)
		for _, c := range chans {
			bw.WriteByte(',')
			if v := c.Data[i]; !math.IsNaN(v) {
				bw.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
			}
		}
		if saveTime {
			assumed := l.TimeAssumed != nil && l.TimeAssumed[i]
			if assumed && i < len(l.Gap) && l.Gap[i] && (i == 0 || l.Time[i] == l.Time[i-1]) {
				bw.WriteString(",2")
			} else if !assumed && l.missingStamps.has(i) {
				bw.WriteString(",I")
			} else {
				writeCSVFlag(bw, assumed)
			}
		}
		if otherGaps {
			if l.Restarts(i) {
				bw.WriteString(",2")
			} else {
				writeCSVFlag(bw, i > 0 && i < len(l.Gap) && l.Gap[i] && !l.LinkLosses[i] && !l.MissedScans[i])
			}
		}
		if l.MissedScans != nil {
			writeCSVFlag(bw, l.MissedScans[i])
		}
		if l.LinkLosses != nil {
			writeCSVFlag(bw, l.LinkLosses[i])
		}
		bw.WriteString("\r\n")
	}
	return bw.Flush()
}

func writeCSVFlag(bw *bufio.Writer, set bool) {
	if set {
		bw.WriteString(",1")
	} else {
		bw.WriteString(",0")
	}
}

// WriteCSVHeading begins the recorder's original file, including any
// capture-time drive details. Rows contain the signal columns, then a
// missed-scan flag when enabled, then the optional lost-link flag.
func WriteCSVHeading(w io.Writer, l *Log, gaps bool) error {
	bw := bufio.NewWriter(w)
	var comment string
	if l.DriveDetails != nil {
		var err error
		comment, err = l.DriveDetails.comment(len(l.Channels))
		if err != nil {
			return err
		}
	}
	writeCSVHeading(bw, l, gaps, false, false, comment)
	return bw.Flush()
}

// rowScopedSourceClock distinguishes a partial clock estimate from an
// unverified global clock or a synthetic log with no recorded bytes. At
// least one row must have a time that was read. What makes the clock an
// estimate is in the rows (I, 1 and 2) or in coarse steps that the rows
// show again (coarseSourceMarker).
func (l *Log) rowScopedSourceClock() bool {
	if !l.TimeEstimated || l.unverifiedClock || l.SourceSHA == "" {
		return false
	}
	for i := range l.Time {
		if !l.missingStamps.has(i) && !(i < len(l.TimeAssumed) && l.TimeAssumed[i]) {
			return true
		}
	}
	return false
}

// writeCSVHeading writes the marker lines and the heading, and returns the
// channels that have a column, in the order of their columns.
func writeCSVHeading(bw *bufio.Writer, l *Log, gaps, otherGaps, saveTime bool, driveComment string) []*Channel {
	if l.TimeEstimated {
		bw.WriteString(estimatedTimeMarker + "\r\n")
		if saveTime && l.rowScopedSourceClock() {
			bw.WriteString(rowEstimatedSourceMarker + "\r\n")
			if l.coarseClock {
				bw.WriteString(coarseSourceMarker + "\r\n")
			}
		}
	}
	if l.SSMRecording {
		bw.WriteString(ssmMarker + "\r\n")
		bw.WriteString(driveComment)
	}
	bw.WriteString("Time (s)")
	var chans []*Channel
	for _, c := range l.Channels {
		if c.Derived || (l.SourceSHA != "" && c.Key == Lambda) {
			continue
		}
		chans = append(chans, c)
		bw.WriteByte(',')
		bw.WriteString(csvField(headerFor(c)))
	}
	if saveTime {
		bw.WriteByte(',')
		bw.WriteString(rowTimeColumn)
	}
	if otherGaps {
		bw.WriteByte(',')
		bw.WriteString(csvField(BoundaryColumn))
	}
	if l.MissedScans != nil {
		bw.WriteByte(',')
		bw.WriteString(csvField(MissedScanColumn))
	}
	if gaps {
		bw.WriteByte(',')
		bw.WriteString(csvField(GapColumn))
	}
	bw.WriteString("\r\n")
	return chans
}

func headerFor(c *Channel) string {
	name := c.Name
	if c.Key != "" {
		if info, ok := InfoFor(c.Key); ok {
			name = info.Name
		}
	}
	if c.Key == Lambda {
		name = "Wideband lambda"
	}
	if c.Key == Knock {
		name = "Feedback knock correction"
	}
	if c.Key == IAM && !c.UnverifiedScale {
		return name + " (fraction)"
	}
	if c.Key == IAM {
		// What is written is the estimate that is shown. Without a unit it
		// would be read back as a fraction of 1 and taken as evidence.
		return name + " (estimate)"
	}
	if c.Units != "" {
		return name + " (" + c.Units + ")"
	}
	return name
}

func csvField(s string) string {
	if strings.ContainsAny(s, ",\"\r\n") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
