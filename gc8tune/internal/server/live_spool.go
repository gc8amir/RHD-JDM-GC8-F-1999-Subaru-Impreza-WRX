package server

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gc8tune/internal/logdata"
	"gc8tune/internal/ssm"
)

// These limits apply only to opening a complete recording in the analysis
// session. The disk recorder and original download have no size/age/row cap.
const (
	captureOpenBytes = 8 << 20
	captureOpenCells = 500_000
)

var spoolName = regexp.MustCompile(`^(live_[0-9]{8}-[0-9]{6})-[0-9]+\.part$`)

type captureSpool struct {
	root, stem, path string
	lease, file      *os.File
	rows, columns    int
	gapColumn        bool  // the last column says whether the link was lost before the row
	size             int64 // end of the last completely written record (or header)
	lastSync         time.Time
	row              []byte // reused for every scan
	fault            error
	// end is why the recording ended; finishCapture writes it as the last
	// line of the file (logdata.DriveEnd). Without it the file does not
	// say.
	end *logdata.DriveEnd
}

func captureLayout(params []ssm.Param) *logdata.Log {
	lg := &logdata.Log{SSMRecording: true, MissedScans: make(map[int]bool)}
	for _, p := range params {
		ch := &logdata.Channel{Name: p.Name, Units: p.Units, SrcUnits: p.Units}
		if info, ok := logdata.InfoFor(p.Key); ok {
			ch.Name, ch.Key = info.Name, p.Key
		}
		lg.Add(ch)
	}
	return lg
}

func captureDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}

// startedAtLayout is how the start of a recording is written in its drive
// details: RFC 3339 to the millisecond, with the offset of the computer's
// time zone.
const startedAtLayout = "2006-01-02T15:04:05.000Z07:00"

// newCaptureSpool starts the file of a recording. With gapColumn its rows
// end in the column logdata.GapColumn: a recording of a link that
// reconnects by itself can lose readings in its middle, and the heading
// is written before anybody knows whether it will.
func newCaptureSpool(root string, start time.Time, params []ssm.Param, gapColumn bool) (*captureSpool, error) {
	return newCaptureSpoolWithDetails(root, start, params, gapColumn, nil)
}

func newCaptureSpoolWithDetails(root string, start time.Time, params []ssm.Param, gapColumn bool, details *logdata.DriveDetails) (*captureSpool, error) {
	if details != nil {
		if len(details.Recorded) != len(params) {
			return nil, errors.New("recorded parameters differ from the polling plan")
		}
		for i, p := range params {
			if details.Recorded[i] != p.ID {
				return nil, errors.New("recorded parameter order differs from the polling plan")
			}
		}
	}
	dir := filepath.Join(root, "live-spool")
	if err := captureDir(dir); err != nil {
		return nil, err
	}
	stem := start.Format("live_20060102-150405")
	// Only .part files are recoverable. Acquire the lease before exposing
	// its corresponding journal. It remains held across closing and moving
	// the CSV, including on Windows, where open files cannot be renamed.
	lease, err := os.CreateTemp(dir, stem+"-*.lock")
	if err != nil {
		return nil, err
	}
	s := &captureSpool{root: root, stem: stem, lease: lease, columns: len(params) + 2, gapColumn: gapColumn, lastSync: time.Now(),
		path: strings.TrimSuffix(lease.Name(), ".lock") + ".part"}
	if gapColumn {
		s.columns++
	}
	if err := lockCapture(lease); err != nil {
		s.release(true)
		return nil, err
	}
	s.file, err = os.OpenFile(s.path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		s.release(true)
		return nil, err
	}
	var header bytes.Buffer
	layout := captureLayout(params)
	if details != nil {
		// The details of the link, with the moment this recording started
		// by the computer's clock: the file name has it only as local
		// time, without the time zone.
		d := *details
		d.StartedAt = start.Format(startedAtLayout)
		layout.DriveDetails = &d
	}
	if err = logdata.WriteCSVHeading(&header, layout, gapColumn); err == nil {
		_, err = s.file.Write(header.Bytes())
	}
	if err == nil {
		err = s.file.Sync()
	}
	if err != nil {
		_ = s.discard()
		return nil, err
	}
	s.size = int64(header.Len())
	return s, nil
}

// append writes one complete reading, including separate scan and link markers.
// Where it is the first reading after a lost link that came back on another
// port than the one it was lost on (ports), the line that says so
// (logdata.LinkPortsLine) goes before it, in the same write.
func (s *captureSpool) append(stamp float64, vals []float64, missed, linkLost bool, ports logdata.PortChange) error {
	width := len(vals) + 2
	if s.gapColumn {
		width++
	}
	if width != s.columns {
		return errors.New("scan has a different channel count")
	}
	b := s.row[:0]
	if linkLost && s.gapColumn && s.rows > 0 && ports.Changed() {
		b = append(b, logdata.LinkPortsLine(ports)...)
	}
	b = logdata.AppendCSVSeconds(b, stamp)
	for _, v := range vals {
		b = append(b, ',')
		if !math.IsNaN(v) {
			b = strconv.AppendFloat(b, v, 'f', -1, 64)
		}
	}
	b = appendFlag(b, missed && s.rows > 0)
	if s.gapColumn {
		b = appendFlag(b, linkLost && s.rows > 0)
	}
	b = append(b, '\r', '\n')
	s.row = b
	n, err := s.file.Write(b)
	if err != nil {
		return err
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	s.rows++
	s.size += int64(n)
	if time.Since(s.lastSync) >= 2*time.Second {
		s.lastSync = time.Now()
		return s.file.Sync()
	}
	return nil
}

func appendFlag(row []byte, set bool) []byte {
	if set {
		return append(row, ',', '1')
	}
	return append(row, ',', '0')
}

func (s *captureSpool) release(remove bool) {
	if s.lease != nil {
		name := s.lease.Name()
		_ = s.lease.Close() // releases OS ownership even if this process exits
		if remove {
			_ = os.Remove(name)
		}
		s.lease = nil
	}
}
func (s *captureSpool) discard() error {
	if s.file != nil {
		_ = s.file.Close()
		s.file = nil
	}
	err := os.Remove(s.path)
	s.release(err == nil)
	return err
}

// closeRows flushes a successfully written prefix. A failed write can leave
// half of its final row; that fragment must never gain a .csv filename.
func (s *captureSpool) closeRows() error {
	err := s.file.Truncate(s.size)
	if err == nil {
		err = s.file.Sync()
	}
	closeErr := s.file.Close()
	s.file = nil
	return errors.Join(err, closeErr)
}

// publish moves an already closed journal without replacing any existing
// entry. Retry a name collision, including races with another app instance.
func (s *captureSpool) publish(suffix string) (string, error) {
	dir := filepath.Join(s.root, "logs")
	if err := captureDir(dir); err != nil {
		return "", err
	}
	base := s.stem + suffix
	for i := 1; ; i++ {
		name := base + ".csv"
		if i > 1 {
			name = fmt.Sprintf("%s-%d.csv", base, i)
		}
		path := filepath.Join(dir, name)
		err := moveCapture(s.path, path)
		if err == nil {
			return path, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		// Link-based Unix fallback: if the process stopped between link
		// and unlink, the existing final is this very same recording.
		a, aerr := os.Lstat(path)
		b, berr := os.Lstat(s.path)
		if aerr == nil && berr == nil && os.SameFile(a, b) {
			return path, os.Remove(s.path)
		}
	}
}

func (s *captureSpool) canOpen() bool {
	return s.rows >= 2 && s.size <= captureOpenBytes && s.columns > 0 && s.rows <= captureOpenCells/s.columns
}

// finishCapture closes the file of a recording, moves it to the logs and,
// where it is small enough, opens it under Logs. warn is a note for the
// opened log about the recording as a whole (the stretches in which the
// link was lost), or "".
func (sv *Server) finishCapture(s *captureSpool, warn string) (*logEntry, string, string, error) {
	// Receipt distinguishes a clean Stop from a crash, even if moving the
	// closed file into history fails and is retried by a later instance.
	suffix := ""
	if s.fault != nil {
		suffix = "-interrupted"
	}
	var endNote string
	if s.end != nil {
		end := *s.end
		if s.fault != nil {
			end.Fault = s.fault.Error()
		}
		if err := s.writeEnd(end); err != nil {
			endNote = fmt.Sprintf(" Why the recording ended could not be written to its file (%v), so the file does not say.", err)
		}
	}
	err := s.closeRows()
	if err == nil {
		receipt := fmt.Appendf(nil, "%d %d %s\n", s.size, s.rows, suffix)
		var n int
		n, err = writeTo(s.lease, receipt)
		if err == nil && n != len(receipt) {
			err = io.ErrShortWrite
		}
		if err == nil {
			err = s.lease.Sync()
		}
	}
	var saved, note string
	if err == nil {
		saved, err = s.publish(suffix)
	}
	source := saved
	if err != nil {
		source = s.path
		note = fmt.Sprintf("The recording could NOT be saved to history (%v). The recovery journal is %s.", err, s.path)
	}
	// Keep ownership until a bounded auto-open from an unpublished journal
	// has completed. Otherwise another app could recover/move it mid-read.
	defer s.release(saved != "" && err == nil)
	note = strings.TrimSpace(note + endNote)
	if s.fault != nil {
		note = strings.TrimSpace(note + fmt.Sprintf(" Recording stopped accepting scans after %d complete readings: %v.", s.rows, s.fault))
	}
	if s.fault != nil {
		return nil, saved, note, nil
	}
	if !s.canOpen() {
		if s.rows == 1 {
			note = strings.TrimSpace(note + " One complete reading is available; analysis needs two.")
		} else if saved != "" {
			note = strings.TrimSpace(note + " The complete CSV is available in recording history. Its size exceeds the automatic analysis window.")
		}
		return nil, saved, note, nil
	}
	name := filepath.Base(saved)
	if saved == "" {
		name = s.stem + suffix + ".csv"
	}
	// Limit journal reads to the exact known complete bytes even if a disk
	// fault prevented physically trimming a torn final row.
	f, openErr := os.Open(source)
	var data []byte
	if openErr == nil {
		data, openErr = io.ReadAll(io.LimitReader(f, s.size))
		_ = f.Close()
		if openErr == nil && int64(len(data)) != s.size {
			openErr = io.ErrUnexpectedEOF
		}
	}
	if openErr != nil {
		return nil, saved, strings.TrimSpace(note + " Automatic analysis could not open the recording: " + openErr.Error()), nil
	}
	parsed, importErr := readNamedLog(name, data, nil, nil)
	if importErr != nil {
		return nil, saved, strings.TrimSpace(note + " Automatic analysis could not open the recording: " + importErr.Error()), nil
	}
	sv.mu.Lock()
	defer sv.mu.Unlock()
	e := sv.s.putLog(name, "live", saved, parsed, nil)
	if warn != "" {
		e.Log.Warnings = append(e.Log.Warnings, warn)
	}
	if saved == "" {
		note += " The analysis copy is open under Logs and is lost when the program ends."
		e.Log.Warnings = append(e.Log.Warnings, fmt.Sprintf("This recording could not be saved to history. A recovery journal remains at %s.", s.path))
	} else if s.fault != nil {
		e.Log.Warnings = append(e.Log.Warnings, note)
	}
	return e, saved, note, nil
}

// writeEnd writes why the recording ended as the last line of its file,
// in place of anything a failed write left after the last complete row:
// that is cut off first, so that a journal left with the line by a
// program that stopped right after holds nothing after it. Where the line
// cannot be written, the file ends with its last row (closeRows cuts off
// what was written of the line).
func (s *captureSpool) writeEnd(end logdata.DriveEnd) error {
	line, err := logdata.DriveEndLine(end)
	if err != nil {
		return err
	}
	if err := s.file.Truncate(s.size); err != nil {
		return err
	}
	n, err := writeAt(s.file, line, s.size)
	if err == nil && n != len(line) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return err
	}
	s.size += int64(n)
	return nil
}

// writeAt writes the last line of a recording. Tests inject a storage fault.
var writeAt = func(f *os.File, b []byte, off int64) (int, error) { return f.WriteAt(b, off) }

// Only private, generated journal records are accepted. A complete invalid
// interior record is left for inspection rather than silently skipped. The
// only removable fragment is the unterminated tail of an interrupted write.
// The line that says why the recording ended (logdata.DriveEnd) is
// accepted as the last line, after a row.
func (s *captureSpool) inspect() error {
	r := bufio.NewReaderSize(s.file, 128<<10) // bounded by one native numeric scan
	_, headings, size, err := logdata.ReadRecordingHeading(r)
	if err != nil {
		return err
	}
	s.columns, s.size = len(headings), size
	s.gapColumn = headings[len(headings)-1] == logdata.GapColumn
	var previous float64
	// ports is the length of a line that says on which ports a lost link was
	// lost and came back (logdata.LinkPortsLine), until the reading after
	// it: the two were written together and count together.
	ports := 0
	ended := false
	for {
		line, err := r.ReadSlice('\n')
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if ended {
			return fmt.Errorf("a line after the end of the recording, after scan %d", s.rows)
		}
		if _, ok, err := logdata.DriveEndOf(line); ok {
			if err != nil {
				return fmt.Errorf("%w, after scan %d", err, s.rows)
			}
			if s.rows == 0 || ports > 0 {
				return fmt.Errorf("a line on the end of the recording where there can be none, after scan %d", s.rows)
			}
			ended = true
			s.size += int64(len(line))
			continue
		}
		if _, ok := logdata.LinkPorts(line); ok {
			if !s.gapColumn || s.rows == 0 || ports > 0 {
				return fmt.Errorf("a line on the ports of a lost link where there can be none, after scan %d", s.rows)
			}
			ports = len(line)
			continue
		}
		fields := bytes.Split(bytes.TrimSuffix(bytes.TrimSuffix(line, []byte("\n")), []byte("\r")), []byte(","))
		if len(fields) != s.columns || len(fields[0]) == 0 {
			return fmt.Errorf("invalid width or missing time on scan %d", s.rows+1)
		}
		if ports > 0 && string(fields[len(fields)-1]) != "1" {
			return fmt.Errorf("a line on the ports of a lost link before scan %d, which follows no lost link", s.rows+1)
		}
		for i, f := range fields {
			if len(f) == 0 {
				continue
			}
			v, err := strconv.ParseFloat(string(f), 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("invalid value on scan %d", s.rows+1)
			}
			if i == 0 {
				if v < previous {
					return fmt.Errorf("elapsed time goes backwards on scan %d", s.rows+1)
				}
				previous = v
			}
		}
		s.rows++
		s.size += int64(ports + len(line))
		ports = 0
	}
}

func openCaptureFile(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("journal entry is not a regular file")
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) {
		_ = f.Close()
		return nil, errors.New("journal entry changed while opening")
	}
	return f, nil
}

func recoverCapture(root, name, stem string) error {
	dir := filepath.Join(root, "live-spool")
	path := filepath.Join(dir, name)
	lease, err := openCaptureFile(strings.TrimSuffix(path, ".part") + ".lock")
	if os.IsNotExist(err) {
		return nil
	} // another recoverer has already finished
	if err != nil {
		return err
	}
	if err := lockCapture(lease); err != nil {
		_ = lease.Close()
		if captureBusy(err) {
			return nil
		}
		return err
	}
	s := &captureSpool{root: root, stem: stem, path: path, lease: lease}
	defer func() {
		if s.file != nil {
			_ = s.file.Close()
		}
		s.release(false)
	}()
	s.file, err = openCaptureFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.inspect(); err != nil {
		return err
	}
	if s.rows == 0 {
		return s.discard()
	}
	if err := s.closeRows(); err != nil {
		return err
	}
	suffix := "-recovered"
	receipt, err := io.ReadAll(io.LimitReader(lease, 128))
	if err != nil {
		return err
	}
	// A receipt only counts when it describes these complete rows.
	for _, v := range []string{"", "-interrupted"} {
		if string(receipt) == fmt.Sprintf("%d %d %s\n", s.size, s.rows, v) {
			suffix = v
			break
		}
	}
	final, err := s.publish(suffix)
	if err != nil {
		return err
	}
	s.release(true)
	log.Printf("recovered %d complete live readings in %s", s.rows, final)
	return nil
}

// An active writer owns its OS lease across processes. Released leases
// survive a process crash as regular files; no age or PID heuristic is used.
func recoverLiveCaptures(root string) {
	path := filepath.Join(root, "live-spool")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return
	}
	if err != nil {
		log.Printf("cannot inspect recording spool %s: %v", path, err)
		return
	}
	if !info.IsDir() {
		log.Printf("recording spool %s is not a directory", path)
		return
	}
	dir, err := os.Open(path)
	if err != nil {
		log.Printf("cannot inspect recording spool: %v", err)
		return
	}
	defer dir.Close()
	for {
		entries, readErr := dir.ReadDir(64)
		for _, e := range entries {
			m := spoolName.FindStringSubmatch(e.Name())
			if len(m) > 0 {
				if err := recoverCapture(root, e.Name(), m[1]); err != nil {
					log.Printf("could not recover %s: %v", e.Name(), err)
				}
			}
		}
		if readErr == io.EOF {
			return
		}
		if readErr != nil {
			log.Printf("cannot read recording spool: %v", readErr)
			return
		}
	}
}
