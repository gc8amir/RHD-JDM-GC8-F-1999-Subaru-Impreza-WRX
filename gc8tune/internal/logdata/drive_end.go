package logdata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// driveEndPrefix begins the last line of a recording of the live link
// saved by this version: the line that says why the recording ended.
const driveEndPrefix = "# gc8tune drive ended:"

// MaxDriveEndLine is the longest that line can be, with its line end. The
// end of a file of any size is found by reading this much of it and one
// byte more.
const MaxDriveEndLine = 8 << 10

// The reasons a recording of the live link ends (DriveEnd.Reason).
const (
	EndStop       = "stop"       // Stop recording was chosen
	EndDisconnect = "disconnect" // Disconnect was chosen
	EndConnect    = "connect"    // a new connection replaced the link (Connect, or a choice of values to read)
	EndClose      = "close"      // the program was closed
	EndLink       = "link"       // the link ended by itself; Detail says why
	EndGivenUp    = "given-up"   // a lost link was not back in time; Detail says so
)

// DriveEnd says why a recording of the live link ended and how many
// readings had failed after its last row. The recorder writes it as the
// last line of the file once the recording has ended (DriveEndLine), so a
// downloaded copy holds it and a restart reads it again. Recordings saved
// by earlier versions have no such line, nor has a recording that was
// still running when the program stopped unexpectedly: why they ended is
// not known.
type DriveEnd struct {
	Reason string `json:"reason"`
	// Detail is what the link ended with, as the status of the link said
	// it, where the link ended by itself or was given up.
	Detail string `json:"detail,omitempty"`
	// FailedAfterLastRow counts the readings that failed after the last
	// row of the file, as the Live screen counts failed readings. A row
	// already says whether a reading failed before it ("Scan missed before
	// this row"); these are the ones no row came after.
	FailedAfterLastRow int `json:"failedAfterLastRow"`
	// Fault is why the file stopped taking rows before the recording
	// ended, where it did (a write to disk that failed).
	Fault string `json:"fault,omitempty"`
}

func (e *DriveEnd) validate() error {
	switch e.Reason {
	case EndStop, EndDisconnect, EndConnect, EndClose:
	case EndLink, EndGivenUp:
		if e.Detail == "" {
			return fmt.Errorf("the end of the recording (%s) says nothing of why", e.Reason)
		}
	default:
		return fmt.Errorf("unknown reason %q for the end of the recording", e.Reason)
	}
	if e.FailedAfterLastRow < 0 {
		return errors.New("a negative count of failed readings at the end of the recording")
	}
	return nil
}

// encodeDriveEnd writes the line for e exactly as the recorder writes it.
func encodeDriveEnd(e *DriveEnd) ([]byte, error) {
	var payload bytes.Buffer
	enc := json.NewEncoder(&payload)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return nil, err
	}
	line := append([]byte(driveEndPrefix+" "), bytes.TrimSuffix(payload.Bytes(), []byte("\n"))...)
	return append(line, '\r', '\n'), nil
}

// DriveEndLine is the line a recording ends with. A Detail or Fault too
// long for MaxDriveEndLine is shortened (marked with "…"); nothing else
// is changed, but that bytes that are not UTF-8 are written as U+FFFD.
func DriveEndLine(e DriveEnd) ([]byte, error) {
	// JSON would write such bytes as the escape \ufffd, which reads back
	// as U+FFFD and is written as that character the next time: the line
	// would not read back in the recorder's own form.
	e.Detail, e.Fault = strings.ToValidUTF8(e.Detail, "\ufffd"), strings.ToValidUTF8(e.Fault, "\ufffd")
	if err := e.validate(); err != nil {
		return nil, err
	}
	// A line too long holds a detail or a fault of thousands of bytes,
	// and every round halves both: the loop ends.
	for {
		line, err := encodeDriveEnd(&e)
		if err != nil {
			return nil, err
		}
		if len(line) <= MaxDriveEndLine {
			return line, nil
		}
		// A reason that needs a detail keeps at least the mark of the cut.
		detail := shorten(e.Detail)
		if detail == "" && e.Detail != "" {
			detail = "…"
		}
		e.Detail, e.Fault = detail, shorten(e.Fault)
	}
}

// shorten keeps about half of s, cut at a character, and marks the cut.
// What is left of a short text is nothing.
func shorten(s string) string {
	keep := len(s) / 2
	for keep > 0 && !utf8.RuneStart(s[keep]) {
		keep--
	}
	if keep == 0 {
		return ""
	}
	return s[:keep] + "…"
}

// DriveEndOf reads a line that says why a recording ended. ok is false
// for any other line. A line that begins as such a line and is not one
// exactly as the recorder writes it is an error.
func DriveEndOf(line []byte) (end *DriveEnd, ok bool, err error) {
	payload, found := bytes.CutPrefix(line, []byte(driveEndPrefix+" "))
	if !found {
		if bytes.HasPrefix(line, []byte(driveEndPrefix)) {
			return nil, true, errors.New("a line on the end of the recording that is not in the recorder's form")
		}
		return nil, false, nil
	}
	end = &DriveEnd{}
	if err := json.NewDecoder(bytes.NewReader(payload)).Decode(end); err != nil {
		return nil, true, fmt.Errorf("a line on the end of the recording that cannot be read: %w", err)
	}
	if err := end.validate(); err != nil {
		return nil, true, err
	}
	// Only the recorder's own form counts: no other spelling of a name,
	// no other or second value for one, nothing around the values, and
	// the line end the recorder writes.
	again, err := encodeDriveEnd(end)
	if err != nil || !bytes.Equal(again, line) {
		return nil, true, errors.New("a line on the end of the recording that is not in the recorder's form")
	}
	return end, true, nil
}

// ReadDriveEnd reads why a saved recording of size bytes ended, from its
// last line. It returns nil without an error where the last line does not
// say (older recordings, one that was still running when the program
// stopped, a file that is not a recording of this program). A last line
// that begins as the line does and is not one is an error.
func ReadDriveEnd(r io.ReaderAt, size int64) (*DriveEnd, error) {
	n := min(size, MaxDriveEndLine+1)
	if n <= 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	if _, err := r.ReadAt(buf, size-n); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file became shorter while its end was read")
		}
		return nil, err
	}
	start := bytes.LastIndexByte(buf[:len(buf)-1], '\n') + 1
	if start == 0 && size > n {
		return nil, nil // a last line longer than any end line
	}
	end, _, err := DriveEndOf(buf[start:])
	return end, err
}
