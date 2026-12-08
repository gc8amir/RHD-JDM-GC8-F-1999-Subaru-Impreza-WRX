package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"gc8tune/internal/logdata"
)

const recordingPageRows = 50

type recordingRowsPage struct {
	Headers []string   `json:"headers"`
	Rows    [][]string `json:"rows"`
	// Ports holds, for a row of the page, what a line of its own before
	// the row says of the ports of a lost link (logdata.LinkPortsLine).
	// Such a line is no row.
	Ports   []rowPorts `json:"ports,omitempty"`
	First   int64      `json:"first"`
	HasMore bool       `json:"hasMore"`
}

type rowPorts struct {
	Row int64 `json:"row"`
	logdata.PortChange
}

func (sv *Server) hRecordingRows(w http.ResponseWriter, req *http.Request) {
	var start int64 = 1
	query, err := url.ParseQuery(req.URL.RawQuery)
	if err != nil {
		fail(w, http.StatusBadRequest, "Invalid recording row query.")
		return
	}
	if values, ok := query["start"]; ok {
		if len(values) == 1 && values[0] == "last" {
			start = 0
		} else {
			var n uint64
			var err error
			if len(values) == 1 {
				n, err = strconv.ParseUint(values[0], 10, 63)
			}
			if err != nil || n == 0 {
				fail(w, http.StatusBadRequest, "Choose a starting row of 1 or greater, or last.")
				return
			}
			start = int64(n)
		}
	}
	sv.withSavedRecording(w, req, func(_ *os.Root, _ string, f *os.File, _ fs.FileInfo) {
		page, err := readRecordingPage(req.Context(), f, start)
		if err != nil {
			if req.Context().Err() != nil {
				return
			}
			fail(w, http.StatusUnprocessableEntity, fmt.Sprintf("Cannot read recording rows: %v", err))
			return
		}
		writeJSON(w, http.StatusOK, page)
	})
}

// Recording rows contain one physical line each. For the last page the row
// numbers still start at the beginning of the file, so count lines and keep
// a ring of the most recent 50. A numbered page stops after its last row.
func readRecordingPage(ctx context.Context, src io.Reader, start int64) (recordingRowsPage, error) {
	if err := ctx.Err(); err != nil {
		return recordingRowsPage{}, err
	}
	r := bufio.NewReaderSize(src, 128<<10) // matches the native journal's maximum scan width
	headers, err := logdata.ReadSavedRecordingColumns(r)
	page := recordingRowsPage{Headers: headers, Rows: [][]string{}}
	if err != nil {
		return page, err
	}
	type rawRow struct {
		line    []byte
		tooLong bool
		ports   logdata.PortChange
	}
	var kept [recordingPageRows]rawRow
	var count int64
	var ports logdata.PortChange // what a line before the next row said
	for {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		line, err := r.ReadSlice('\n')
		if len(line) == 0 && err == io.EOF {
			break
		}
		tooLong := err == bufio.ErrBufferFull
		for err == bufio.ErrBufferFull {
			if err := ctx.Err(); err != nil {
				return page, err
			}
			_, err = r.ReadSlice('\n')
		}
		if err != nil && err != io.EOF {
			return page, err
		}
		if c, ok := logdata.LinkPorts(line); ok && !tooLong {
			ports = c
			continue
		}
		// The line that says why the recording ended is no row either.
		if _, ok, _ := logdata.DriveEndOf(line); ok && !tooLong {
			continue
		}
		count++
		if count >= start {
			slot := &kept[(count-1)%recordingPageRows]
			slot.tooLong = tooLong
			slot.ports = ports
			if !tooLong {
				slot.line = append(slot.line[:0], line...)
			}
		}
		ports = logdata.PortChange{}
		if start > 0 && count-start == recordingPageRows-1 {
			more, err := rowFollows(r)
			if err != nil {
				return page, err
			}
			page.HasMore = more
			break
		}
	}
	if count == 0 || count < start {
		return page, nil
	}
	page.First = start
	if start == 0 {
		page.First = max(1, count-recordingPageRows+1)
	}
	for i := page.First; i <= count; i++ {
		row := kept[(i-1)%recordingPageRows]
		if row.tooLong {
			return page, fmt.Errorf("row %d exceeds the native recording line limit", i)
		}
		fields, err := recordingRowFields(row.line, headers)
		if err != nil {
			return page, fmt.Errorf("row %d: %w", i, err)
		}
		if i > 1 && row.ports.Changed() && headers[len(headers)-1] == logdata.GapColumn && fields[len(fields)-1] == "1" {
			page.Ports = append(page.Ports, rowPorts{Row: i, PortChange: row.ports})
		}
		page.Rows = append(page.Rows, fields)
	}
	return page, nil
}

// rowFollows reports whether anything but the line that says why the
// recording ended (logdata.DriveEnd) follows in r.
func rowFollows(r *bufio.Reader) (bool, error) {
	for {
		line, err := r.ReadSlice('\n')
		if len(line) == 0 && err == io.EOF {
			return false, nil
		}
		if err == bufio.ErrBufferFull {
			return true, nil
		}
		if err != nil && err != io.EOF {
			return false, err
		}
		if _, ok, _ := logdata.DriveEndOf(line); !ok {
			return true, nil
		}
	}
}

func recordingRowFields(line []byte, headers []string) ([]string, error) {
	r := csv.NewReader(bytes.NewReader(line))
	r.FieldsPerRecord = len(headers)
	fields, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("invalid recording row: %w", err)
	}
	for i, field := range fields {
		if headers[i] == logdata.MissedScanColumn || headers[i] == logdata.GapColumn {
			if field != "0" && field != "1" {
				return nil, fmt.Errorf("invalid %q marker", headers[i])
			}
			continue
		}
		if i > 0 && field == "" {
			continue
		}
		v, err := strconv.ParseFloat(field, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("invalid numeric field in column %d", i+1)
		}
		if i == 0 && v < 0 {
			return nil, errors.New("negative elapsed time")
		}
	}
	return fields, nil
}
