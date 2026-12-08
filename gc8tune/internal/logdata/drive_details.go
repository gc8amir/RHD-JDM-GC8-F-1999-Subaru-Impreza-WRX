package logdata

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

const driveDetailsPrefix = "# gc8tune drive:"
const maxCSVLine = 16 << 20 // also the line limit of the analysis importer

// DriveDetails describes the ECU identification and channel selection observed
// by the recorder. These are file claims for display, never sensor mappings.
type DriveDetails struct {
	ROMID     string   `json:"romId"`
	SSMID     string   `json:"ssmId"`
	Selection string   `json:"selection"`
	Requested []string `json:"requested"`
	Recorded  []string `json:"recorded"` // parameter IDs in physical CSV column order
	// StartedAt is when the recording started, by the clock of the
	// computer that made it, with the offset of its time zone from UTC
	// (RFC 3339): the moment its time column counts from. Recordings made
	// before it was kept have none.
	StartedAt string `json:"startedAt,omitempty"`
}

func (d *DriveDetails) validate(channelCount int) error {
	if len(d.ROMID) != 10 || len(d.SSMID) != 6 {
		return errors.New("invalid ECU identification in drive details")
	}
	_, romErr := hex.DecodeString(d.ROMID)
	_, ssmErr := hex.DecodeString(d.SSMID)
	if romErr != nil || ssmErr != nil {
		return errors.New("invalid ECU identification in drive details")
	}
	if d.Selection == "" || len(d.Requested) == 0 {
		return errors.New("missing parameter selection in drive details")
	}
	if d.StartedAt != "" {
		if _, err := time.Parse(time.RFC3339, d.StartedAt); err != nil {
			return errors.New("invalid start time in drive details")
		}
	}
	if len(d.Recorded) == 0 || len(d.Recorded) != channelCount {
		return errors.New("recorded parameter count disagrees with the CSV heading")
	}
	seen := make(map[string]bool, len(d.Recorded))
	for _, id := range d.Recorded {
		if id == "" || seen[id] {
			return errors.New("empty or repeated recorded parameter ID")
		}
		seen[id] = true
	}
	return nil
}

// ReadDriveDetails examines only the start of an original recording. Older
// recordings and CSVs from other loggers have no capture-time description.
func ReadDriveDetails(src io.Reader) (*DriveDetails, error) {
	r := bufio.NewReader(src)
	bom, err := r.Peek(3)
	if err != nil && err != io.EOF {
		return nil, err
	}
	if bytes.Equal(bom, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = r.Discard(3)
	}
	prefix, err := r.Peek(len(ssmMarker) + 2 + len(driveDetailsPrefix))
	if err != nil && err != io.EOF {
		return nil, err
	}
	if !bytes.HasPrefix(prefix, []byte(ssmMarker+"\r\n"+driveDetailsPrefix)) &&
		!bytes.HasPrefix(prefix, []byte(ssmMarker+"\n"+driveDetailsPrefix)) {
		return nil, nil
	}
	details, _, _, err := ReadRecordingHeading(r)
	return details, err
}

// ReadRecordingHeading consumes a native recording's complete preamble and
// CSV heading, returning the headings of its columns and the exact byte
// count for torn-tail recovery. The caller continues reading complete scan
// lines from the same buffered reader.
func ReadRecordingHeading(r *bufio.Reader) (*DriveDetails, []string, int64, error) {
	return readRecordingColumns(r, false)
}

// ReadSavedRecordingColumns reads the headings for browsing finalized drives.
// The earliest recorder began immediately with Time (s). Only this display
// path accepts those files; journal recovery and metadata keep their rules.
func ReadSavedRecordingColumns(r *bufio.Reader) ([]string, error) {
	if prefix, _ := r.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		_, _ = r.Discard(3)
	}
	_, fields, _, err := readRecordingColumns(r, true)
	return fields, err
}

func readRecordingColumns(r *bufio.Reader, allowLegacy bool) (*DriveDetails, []string, int64, error) {
	line, err := recordingHeaderLine(r)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("incomplete SSM source header: %w", err)
	}
	if allowLegacy && bytes.HasPrefix(line, []byte("Time (s),")) {
		fields, err := recordingFields(line)
		return nil, fields, int64(len(line)), err
	}
	if strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r") != ssmMarker {
		return nil, nil, 0, errors.New("unrecognized SSM source header")
	}
	size := int64(len(line))
	line, err = recordingHeaderLine(r)
	if err != nil {
		return nil, nil, 0, fmt.Errorf("incomplete recording header: %w", err)
	}
	size += int64(len(line))
	var details *DriveDetails
	if payload, ok := bytes.CutPrefix(line, []byte(driveDetailsPrefix)); ok {
		details = &DriveDetails{}
		if err := json.Unmarshal(payload, details); err != nil {
			return nil, nil, 0, fmt.Errorf("invalid drive details: %w", err)
		}
		line, err = recordingHeaderLine(r)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("incomplete channel header: %w", err)
		}
		size += int64(len(line))
	}
	fields, err := recordingFields(line)
	if err != nil {
		return nil, nil, 0, err
	}
	if details != nil {
		channels := len(fields) - 1
		// Optional flags follow the physical signal columns. An older
		// recorder wrote only the link flag, or neither.
		if fields[channels] == GapColumn {
			channels--
		}
		if fields[channels] == MissedScanColumn {
			channels--
		}
		for _, field := range fields[1 : channels+1] {
			if field == MissedScanColumn || field == GapColumn || field == BoundaryColumn {
				return nil, nil, 0, errors.New("misplaced or repeated recording marker column")
			}
		}
		if err := details.validate(channels); err != nil {
			return nil, nil, 0, err
		}
	}
	return details, fields, size, nil
}

func recordingFields(line []byte) ([]string, error) {
	// The original journal inspector used a 128 KiB buffer for this physical
	// channel heading. Its labels come from the recorder, never user input.
	if len(line) > 128<<10 {
		return nil, errors.New("recording channel header is too long")
	}
	fields, err := csv.NewReader(bytes.NewReader(line)).Read()
	if err != nil || len(fields) < 2 || fields[0] != "Time (s)" {
		return nil, errors.New("invalid recording channel header")
	}
	for _, h := range fields[1:] {
		if rowTimeHeading(h) {
			return nil, fmt.Errorf("normalized CSV metadata %q cannot be an original recording channel", rowTimeColumn)
		}
	}
	return fields, nil
}

func recordingHeaderLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) >= maxCSVLine {
			return nil, errors.New("recording header exceeds the CSV line limit")
		}
		if len(line) == 0 && err == nil {
			return part, nil
		}
		line = append(line, part...)
		if err != bufio.ErrBufferFull {
			return line, err
		}
	}
}

func (d *DriveDetails) comment(channelCount int) (string, error) {
	if err := d.validate(channelCount); err != nil {
		return "", err
	}
	var payload bytes.Buffer
	enc := json.NewEncoder(&payload)
	enc.SetEscapeHTML(false) // plain text, including any unrecognized requested IDs
	if err := enc.Encode(d); err != nil {
		return "", err
	}
	line := driveDetailsPrefix + " " + strings.TrimSuffix(payload.String(), "\n") + "\r\n"
	if len(line) >= maxCSVLine {
		return "", errors.New("drive details exceed the CSV line limit")
	}
	return line, nil
}
