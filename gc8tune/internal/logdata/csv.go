package logdata

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Options adjusts how a CSV log is imported.
type Options struct {
	// Mapping overrides the automatic choice of canonical channel for a
	// column. Keys are column names (compared after Normalize); a value of
	// "-" leaves the column unmapped.
	Mapping map[string]string
	// MaxBytes limits the size of the file read; 0 means 256 MiB.
	MaxBytes int64
}

// maxRows bounds the number of samples kept from one file.
const maxRows = 5_000_000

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
	} {
		knownUnits[u] = true
	}
}

// splitHeader separates "Name (unit)" into its parts.
func splitHeader(h string) (name, units string) {
	h = strings.TrimSpace(strings.Trim(strings.TrimSpace(h), `"`))
	if m := unitSuffix.FindStringSubmatch(h); m != nil {
		if knownUnits[normUnit(m[2])] {
			return strings.TrimSpace(m[1]), strings.TrimSpace(m[2])
		}
	}
	return h, ""
}

var timeNames = map[string]bool{
	"time": true, "timestamp": true, "elapsed": true, "elapsedtime": true, "logtime": true,
	"timems": true, "timemsec": true, "times": true, "timesec": true, "t": true, "timestampms": true,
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
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == 0xFE && data[1] == 0xFF) {
		return nil, errors.New("the file is UTF-16 encoded; save it as UTF-8 or plain CSV first")
	}
	if !utf8.Valid(data) {
		// Loggers on Windows often write the degree sign in a legacy code
		// page. Interpret the bytes as Latin-1 so that such headers survive.
		r := make([]rune, len(data))
		for i, b := range data {
			r[i] = rune(b)
		}
		data = []byte(string(r))
	}
	var lines []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		lines = append(lines, strings.TrimRight(sc.Text(), "\r"))
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading %s: %w", name, err)
	}

	l := &Log{Name: name}
	// Locate the header: the first line that splits into at least two fields
	// and is followed, within two lines, by a mostly numeric row with the
	// same number of fields.
	hdr, delim := -1, byte(',')
	for i := 0; i < len(lines) && i < 200 && hdr < 0; i++ {
		ln := lines[i]
		if strings.TrimSpace(ln) == "" || strings.HasPrefix(strings.TrimSpace(ln), "#") {
			continue
		}
		for _, d := range []byte{',', ';', '\t'} {
			f := headerFields(ln, d)
			if len(f) < 2 || numericShare(f, d) > 0.5 {
				continue
			}
			for k := i + 1; k < len(lines) && k <= i+2; k++ {
				if g, ok := rowFields(lines[k], d, len(f)); ok && numericShare(g, d) >= 0.5 {
					hdr, delim = i, d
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
	first := hdr + 1
	// A units row, where there is one, sits directly under the header and
	// has one field per column. Any other line there (blank, a comment, a
	// stray word) is left to the row loop below, which skips it.
	var unitRow []string
	if first < len(lines) {
		if g, ok := rowFields(lines[first], delim, ncol); ok && numericShare(g, delim) < 0.5 {
			unitRow = g
			first++
		}
	}

	// Names, units and the time column come from the header alone, so they
	// are settled before the rows are read.
	tcol := -1
	names := make([]string, ncol)
	units := make([]string, ncol)
	for c, h := range heads {
		names[c], units[c] = splitHeader(h)
		if unitRow != nil && units[c] == "" {
			u := strings.TrimSpace(strings.Trim(strings.TrimSpace(unitRow[c]), `"`))
			if knownUnits[normUnit(u)] {
				units[c] = u
			}
		}
		if tcol < 0 && timeNames[Normalize(names[c])] {
			tcol = c
		}
	}

	cols := make([][]float64, ncol)
	var timeText []string // the time column as written, for clock times
	skipped := 0
	rows := 0
	for i := first; i < len(lines); i++ {
		ln := lines[i]
		if strings.TrimSpace(ln) == "" || strings.HasPrefix(strings.TrimSpace(ln), "#") {
			continue
		}
		f, ok := rowFields(ln, delim, ncol)
		if !ok {
			skipped++
			continue
		}
		if rows >= maxRows {
			l.Warnings = append(l.Warnings, fmt.Sprintf("only the first %d rows were read", maxRows))
			break
		}
		for c := 0; c < ncol; c++ {
			cols[c] = append(cols[c], parseNumber(f[c], delim))
		}
		if tcol >= 0 {
			timeText = append(timeText, f[tcol])
		}
		rows++
	}
	if rows == 0 {
		return nil, errors.New("the file has a header but no data rows")
	}
	if skipped > 0 {
		l.Warnings = append(l.Warnings, fmt.Sprintf("%d row(s) with a different number of fields were skipped", skipped))
	}

	l.Time, l.Gap = buildTime(l, tcol, cols, timeText, units, rows)
	timeText = nil

	// Channels.
	taken := map[string]string{}
	for c := 0; c < ncol; c++ {
		if c == tcol {
			continue
		}
		if names[c] == "" {
			continue
		}
		ch := &Channel{Name: names[c], SrcUnits: units[c], Units: units[c], Data: cols[c]}
		key := KeyFor(names[c])
		if key == "" {
			key = KeyFor(strings.TrimSpace(strings.Trim(strings.TrimSpace(heads[c]), `"`)))
		}
		if m, ok := opt.Mapping[Normalize(names[c])]; ok {
			if m == "-" {
				key = ""
			} else if _, known := InfoFor(m); known {
				key = m
			}
		}
		if key != "" {
			if prev, dup := taken[key]; dup {
				l.Warnings = append(l.Warnings, fmt.Sprintf("column %q looks like the same channel as %q; only %q is used", names[c], prev, prev))
				key = ""
			}
		}
		if key != "" {
			if err := canonicalise(ch, key); err != nil {
				l.Warnings = append(l.Warnings, fmt.Sprintf("column %q: %v; it is kept but not used for analysis", names[c], err))
			} else {
				taken[key] = names[c]
			}
		}
		l.Channels = append(l.Channels, ch)
	}
	l.reindex()
	l.derive()
	if len(l.byKey) == 0 {
		l.Warnings = append(l.Warnings, "none of the columns were recognised; map them by hand before analysing this log")
	}
	return l, nil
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
	case Lambda, LambdaTarget:
		// Without units, tell lambda from AFR by magnitude.
		if normUnit(ch.SrcUnits) == "" && med > 5 {
			conv, note = scale(1/StoichAFR), fmt.Sprintf("values look like AFR; converted to λ (÷%.1f)", StoichAFR)
		}
	case IAM:
		// Some ECUs report the multiplier on a 0..16 scale.
		if normUnit(ch.SrcUnits) != "%" {
			if mx := maxOf(ch.Data); mx > 1.5 && mx <= 16 {
				conv, note = scale(1.0/16), "values look like a 0..16 scale; converted to 0..1"
			} else if mx > 16 && mx <= 100 {
				conv, note = scale(0.01), "values look like a percentage; converted to 0..1"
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
		if key == Knock {
			n, pos := 0, 0
			for _, v := range ch.Data {
				if math.IsNaN(v) {
					continue
				}
				n++
				if conv(v) > 0.25 {
					pos++
				}
			}
			if n > 0 && float64(pos) > 0.01*float64(n) {
				return fmt.Errorf("it is above zero in %.0f %% of the samples, which feedback knock retard never is; it looks like the total knock-controlled advance, which is a different quantity", 100*float64(pos)/float64(n))
			}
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

func buildTime(l *Log, tcol int, cols [][]float64, timeText []string, units []string, rows int) ([]float64, []bool) {
	t := make([]float64, rows)
	gap := make([]bool, rows)
	if tcol < 0 {
		l.Warnings = append(l.Warnings, "no time column was found; samples are assumed to be 0.1 s apart, so anything that depends on rates of change is approximate")
		for i := range t {
			t[i] = float64(i) * 0.1
		}
		return t, gap
	}
	raw := cols[tcol]
	// Clock times such as 12:34:56.789.
	clock := 0
	for i := 0; i < rows && i < 50; i++ {
		if _, ok := parseClock(timeText[i]); ok {
			clock++
		}
	}
	k := 1.0
	if clock > 0 && clock >= min(rows, 50)/2 {
		for i := 0; i < rows; i++ {
			if v, ok := parseClock(timeText[i]); ok {
				raw[i] = v
			} else {
				raw[i] = math.NaN()
			}
		}
	} else {
		switch normUnit(units[tcol]) {
		case "ms", "msec":
			k = 0.001
		case "us", "µs", "usec":
			k = 1e-6
		case "s", "sec":
			k = 1
		default:
			// No units: decide from the typical step between rows. Loggers
			// sample faster than once every five seconds, so a step of five
			// or more must be milliseconds.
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
					l.Warnings = append(l.Warnings, "the time column has no units; it was read as milliseconds")
				}
			}
		}
	}
	// Normalise: start at zero, never decrease, mark discontinuities.
	var steps []float64
	for i := 1; i < rows; i++ {
		if dv := (raw[i] - raw[i-1]) * k; dv > 0 {
			steps = append(steps, dv)
		}
	}
	typical := 0.1
	if len(steps) > 0 {
		sort.Float64s(steps)
		typical = steps[len(steps)/2]
	}
	var offset, prev float64
	started := false
	back := 0
	for i := 0; i < rows; i++ {
		v := raw[i] * k
		if math.IsNaN(v) {
			if started {
				t[i] = prev
			}
			gap[i] = true
			continue
		}
		if !started {
			offset = -v
			prev = 0
			t[i] = 0
			started = true
			continue
		}
		cur := v + offset
		switch {
		case cur < prev:
			// Time went backwards: a new recording appended to the file.
			offset += prev - cur + typical
			cur = prev + typical
			gap[i] = true
			back++
		case cur-prev > 10*typical && cur-prev > 1.0:
			gap[i] = true
		}
		t[i] = cur
		prev = cur
	}
	if back > 0 {
		l.Warnings = append(l.Warnings, fmt.Sprintf("time restarts %d time(s) in this file; the recordings were joined end to end", back))
	}
	return t, gap
}

func parseClock(s string) (float64, bool) {
	s = strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"`))
	// Drop a leading date ("2026-06-01 12:34:56.7" or "2026-06-01T12:34:56").
	if i := strings.LastIndexAny(s, " T"); i >= 0 {
		s = s[i+1:]
	}
	p := strings.Split(s, ":")
	if len(p) < 2 || len(p) > 3 {
		return 0, false
	}
	var total float64
	for i, part := range p {
		part = strings.Replace(part, ",", ".", 1)
		v, err := strconv.ParseFloat(part, 64)
		if err != nil || v < 0 {
			return 0, false
		}
		if i < len(p)-1 && v != math.Trunc(v) {
			return 0, false
		}
		total = total*60 + v
	}
	return total, true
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

// WriteCSV writes a log in this tool's own CSV layout: a "Time (s)" column
// followed by one column per channel named "Name (units)".
func WriteCSV(w io.Writer, l *Log) error {
	bw := bufio.NewWriter(w)
	bw.WriteString("Time (s)")
	var chans []*Channel
	for _, c := range l.Channels {
		if c.Derived {
			continue
		}
		chans = append(chans, c)
		bw.WriteByte(',')
		bw.WriteString(csvField(headerFor(c)))
	}
	bw.WriteString("\r\n")
	for i := range l.Time {
		bw.WriteString(strconv.FormatFloat(l.Time[i], 'f', 3, 64))
		for _, c := range chans {
			bw.WriteByte(',')
			if v := c.Data[i]; !math.IsNaN(v) {
				bw.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
			}
		}
		bw.WriteString("\r\n")
	}
	return bw.Flush()
}

func headerFor(c *Channel) string {
	name := c.Name
	if c.Key != "" {
		if info, ok := InfoFor(c.Key); ok {
			name = info.Name
		}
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
