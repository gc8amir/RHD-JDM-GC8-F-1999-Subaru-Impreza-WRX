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
	First   int64      `json:"first"`
	HasMore bool       `json:"hasMore"`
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
	}
	var kept [recordingPageRows]rawRow
	var count int64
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
		count++
		if count >= start {
			slot := &kept[(count-1)%recordingPageRows]
			slot.tooLong = tooLong
			if !tooLong {
				slot.line = append(slot.line[:0], line...)
			}
		}
		if start > 0 && count-start == recordingPageRows-1 {
			_, err := r.Peek(1)
			if err != nil && err != io.EOF {
				return page, err
			}
			page.HasMore = err == nil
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
		page.Rows = append(page.Rows, fields)
	}
	return page, nil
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
