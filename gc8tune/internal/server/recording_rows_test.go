package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
)

const legacyRowHeading = "# gc8tune recording source: SSM2\r\nTime (s),Engine speed (rpm)\r\n"

func TestSavedRecordingRowWindows(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_19991231-235959.csv"
	path := filepath.Join(dir, name)
	const heading = "\ufeff# gc8tune recording source: SSM2\r\n" +
		"# gc8tune drive: {\"romId\":\"1604680405\",\"ssmId\":\"A01000\",\"selection\":\"explicit\",\"requested\":[\"rpm\",\"maf_v\"],\"recorded\":[\"rpm\",\"maf_v\"]}\r\n" +
		"Time (s),Engine speed (rpm),MAF sensor voltage (V),Scan missed before this row,Link lost before this row\r\n"
	var file strings.Builder
	file.WriteString(heading)
	for i := 1; i <= 123; i++ {
		fmt.Fprintf(&file, "%d.000,1200.0100,,%d,%d\r\n", i, i%2, (i+1)%2)
	}
	if err := os.WriteFile(path, []byte(file.String()), 0600); err != nil {
		t.Fatal(err)
	}
	headers := []string{"Time (s)", "Engine speed (rpm)", "MAF sensor voltage (V)", "Scan missed before this row", "Link lost before this row"}
	base := "/api/live/history/rows?name=" + name
	for _, tc := range []struct {
		query        string
		first, count int
		more         bool
	}{
		{"", 1, 50, true},
		{"&start=1", 1, 50, true},
		{"&start=51", 51, 50, true},
		{"&start=101", 101, 23, false},
		{"&start=123", 123, 1, false},
		{"&start=124", 0, 0, false},
		{"&start=9223372036854775807", 0, 0, false},
		{"&start=last", 74, 50, false},
	} {
		var page recordingRowsPage
		a.must("GET", base+tc.query, nil, &page)
		if !reflect.DeepEqual(page.Headers, headers) || page.Rows == nil || int(page.First) != tc.first || len(page.Rows) != tc.count || page.HasMore != tc.more {
			t.Fatalf("query %q: unexpected page first=%d rows=%d more=%v headers=%v", tc.query, page.First, len(page.Rows), page.HasMore, page.Headers)
		}
		for j, row := range page.Rows {
			i := tc.first + j
			want := []string{fmt.Sprintf("%d.000", i), "1200.0100", "", fmt.Sprint(i % 2), fmt.Sprint((i + 1) % 2)}
			if !reflect.DeepEqual(row, want) {
				t.Fatalf("query %q row %d: got %q want %q", tc.query, i, row, want)
			}
		}
	}
	unchanged, err := os.ReadFile(path)
	if err != nil || string(unchanged) != file.String() {
		t.Fatal("opening row windows changed the original")
	}
	for _, query := range []string{"", "0", "-1", "next", "1.0", "%2B1", "9223372036854775808", "1&start=2", "%ZZ"} {
		if code, _ := a.errorOf("GET", base+"&start="+query, nil); code != 400 {
			t.Errorf("invalid start %q gave HTTP %d", query, code)
		}
	}
	for _, path := range []string{"../" + name, name + ".part", "not-a-drive.csv"} {
		if code, _ := a.errorOf("GET", "/api/live/history/rows?name="+url.QueryEscape(path), nil); code != 400 {
			t.Errorf("invalid recording %q gave HTTP %d", path, code)
		}
	}
	resp, err := a.ts.Client().Get(a.ts.URL + base)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("unauthenticated read gave HTTP %d", resp.StatusCode)
	}
	link := "live_19991231-235958.csv"
	if err := os.Symlink(path, filepath.Join(dir, link)); err == nil {
		if code, _ := a.errorOf("GET", "/api/live/history/rows?name="+link, nil); code != 404 {
			t.Errorf("symlink gave HTTP %d", code)
		}
	}
}

func TestSavedRecordingRowLegacyAndMalformedData(t *testing.T) {
	for _, body := range []string{"", "0.0,1900\n", strings.Repeat("0.0,1900\n", 50)} {
		for _, start := range []int64{1, 0} {
			page, err := readRecordingPage(context.Background(), strings.NewReader(legacyRowHeading+body), start)
			n := strings.Count(body, "\n")
			if err != nil || len(page.Rows) != n || page.HasMore || page.First != int64(min(1, n)) {
				t.Fatalf("legacy %d records start=%d page=%+v err=%v", n, start, page, err)
			}
		}
	}
	for _, row := range []string{"1", "1,2000,extra", ",2000", "-1,2000", "1,NaN", "1,Inf", "1,oops", "1,\"2000", strings.Repeat("1", 150<<10)} {
		_, err := readRecordingPage(context.Background(), strings.NewReader(legacyRowHeading+"0,1900\n"+row+"\n"), 2)
		if err == nil || !strings.Contains(err.Error(), "row 2") {
			t.Errorf("malformed selected row without row-specific error: %v", err)
		}
	}
	badFlag := strings.TrimSuffix(legacyRowHeading, "\r\n") + ",Link lost before this row\n0,1900,2\n"
	if _, err := readRecordingPage(context.Background(), strings.NewReader(badFlag), 1); err == nil || !strings.Contains(err.Error(), "marker") {
		t.Fatalf("invalid flag: %v", err)
	}
	// A damaged earlier row is still counted. It cannot hide later original
	// rows or prevent opening clean data beyond the damaged part of the file.
	body := strings.Repeat("x", 1<<20) + "\n" + strings.Repeat("1,1900\n", 49) + "2.00,2000"
	for _, start := range []int64{2, 0} {
		page, err := readRecordingPage(context.Background(), strings.NewReader(legacyRowHeading+body), start)
		if err != nil || page.First != 2 || len(page.Rows) != 50 || page.HasMore || page.Rows[49][0] != "2.00" {
			t.Fatalf("later page start=%d err=%v first=%d count=%d", start, err, page.First, len(page.Rows))
		}
	}
	_, err := readRecordingPage(context.Background(), strings.NewReader("Seconds,RPM\n0,2000\n"), 1)
	if err == nil {
		t.Fatal("accepted a non-native history file")
	}
}

type cancelRowScan struct {
	cancel context.CancelFunc
}

func (c cancelRowScan) Read([]byte) (int, error) {
	c.cancel()
	return 0, io.EOF
}

func TestSavedRecordingRowReaderStopsAtPageOrCancellation(t *testing.T) {
	b := bytes.NewReader([]byte(legacyRowHeading + strings.Repeat("1,2000\n", 100_000)))
	page, err := readRecordingPage(context.Background(), b, 1)
	if err != nil || !page.HasMore || b.Len() < 500_000 {
		t.Fatalf("first page consumed too far: %d bytes remain, error %v", b.Len(), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readRecordingPage(ctx, b, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled row read: %v", err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	// Cancel in the middle of an overlong physical row. Discarding the
	// unwanted part must stop even though no next newline has arrived.
	tail := strings.NewReader(strings.Repeat("x", 1<<20) + "\n1,2000\n")
	reader := io.MultiReader(strings.NewReader(legacyRowHeading+strings.Repeat("x", 256<<10)), cancelRowScan{cancel}, tail)
	if _, err := readRecordingPage(ctx, reader, 0); !errors.Is(err, context.Canceled) || tail.Len() < 512<<10 {
		t.Fatalf("cancellation inside an oversized row: %v, %d bytes remain", err, tail.Len())
	}

}

func TestSavedRecordingRowsFromEarliestNativeCSV(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_19991231-235959.csv"
	// e8b7a07 used WriteCSV directly for finalized live files, without any
	// source or ECU metadata line. Keep the row values exactly as stored.
	const original = "Time (s),Engine speed (rpm),Airflow (V)\r\n0.000,1840,1.1360\r\n0.100,1850,\r\n"
	for _, prefix := range []string{"", "\ufeff"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(prefix+original), 0600); err != nil {
			t.Fatal(err)
		}
		var page recordingRowsPage
		a.must("GET", "/api/live/history/rows?name="+name+"&start=last", nil, &page)
		if page.First != 1 || page.HasMore || !reflect.DeepEqual(page.Rows, [][]string{{"0.000", "1840", "1.1360"}, {"0.100", "1850", ""}}) {
			t.Fatalf("earliest recorder: %+v", page)
		}
		var details struct {
			Details *logdata.DriveDetails `json:"details"`
		}
		a.must("GET", "/api/live/history/details?name="+name, nil, &details)
		if details.Details != nil {
			t.Fatalf("legacy CSV attributed to an ECU: %+v", details.Details)
		}
		if _, _, _, err := logdata.ReadRecordingHeading(bufio.NewReader(strings.NewReader(prefix + original))); err == nil {
			t.Fatal("journal recovery accepted missing source marker")
		}
	}
}

func TestSavedRecordingShowsPortsOnlyAtARecordedLinkLoss(t *testing.T) {
	const annotation = "# gc8tune link lost on \"COM7\", back on \"COM15\"\r\n"
	const elapsedAndRPM = "Time (s),Engine speed (rpm)"
	for _, tc := range []struct {
		name    string
		headers string
		body    string
		wantRow int64
	}{
		{"marked second row", ",Link lost before this row", "0,1000,0\r\n" + annotation + "1,1100,1\r\n", 2},
		{"first recorded sample", ",Link lost before this row", annotation + "0,1000,1\r\n1,1100,0\r\n", 0},
		{"link flag cleared", ",Link lost before this row", "0,1000,0\r\n" + annotation + "1,1100,0\r\n", 0},
		{"missed scan only", ",Scan missed before this row", "0,1000,0\r\n" + annotation + "1,1100,1\r\n", 0},
		{"no link column", "", "0,1000\r\n" + annotation + "1,1100\r\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := "# gc8tune recording source: SSM2\r\n" + elapsedAndRPM + tc.headers + "\r\n" + tc.body
			for _, start := range []int64{1, 0} {
				page, err := readRecordingPage(context.Background(), strings.NewReader(original), start)
				if err != nil || len(page.Rows) != 2 || page.Rows[0][1] != "1000" || page.Rows[1][1] != "1100" {
					t.Fatalf("start %d: readings %+v, err %v", start, page.Rows, err)
				}
				var want []rowPorts
				if tc.wantRow != 0 {
					want = []rowPorts{{Row: tc.wantRow, PortChange: logdata.PortChange{LostOn: "COM7", BackOn: "COM15"}}}
				}
				if !reflect.DeepEqual(page.Ports, want) {
					t.Errorf("start %d: got %+v, want %+v", start, page.Ports, want)
				}
			}
		})
	}
}
