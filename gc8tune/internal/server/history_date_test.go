package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestRecordingHistoryDateJump(t *testing.T) {
	a := newApp(t)
	history := func(query string) historyResponse {
		t.Helper()
		var page historyResponse
		a.must("GET", "/api/live/history?"+query, nil, &page)
		return page
	}
	names := func(page historyResponse) []string {
		var result []string
		for _, recording := range page.Recordings {
			result = append(result, recording.Name)
		}
		return result
	}
	if page := history("onOrBefore=2024-02-29"); page.Recordings == nil || len(page.Recordings) != 0 || page.Newer != "" || page.Older != "" {
		t.Fatalf("empty archive: %+v", page)
	}
	logs := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	// Newest first. Every file's mtime falls a month after the target day.
	want := []string{
		"live_20240302-120000.csv", "live_20240301-000000.csv",
		"live_20240229-235959-recovered-2.csv", "live_20240229-000000.csv",
	}
	for i := 28; i > 0; i-- {
		want = append(want, fmt.Sprintf("live_20240228-1200%02d.csv", i))
	}
	modified := time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC)
	for _, name := range want {
		path := filepath.Join(logs, name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, modified, modified); err != nil {
			t.Fatal(err)
		}
	}
	page := history("onOrBefore=2024-02-29")
	if got := names(page); !slices.Equal(got, want[2:27]) || page.Newer != want[2] || page.Older != want[26] {
		t.Fatalf("inclusive leap-day jump: names %v newer %q older %q", got, page.Newer, page.Older)
	}
	newer := history("after=" + page.Newer)
	older := history("before=" + page.Older)
	if !slices.Equal(names(newer), want[:2]) || newer.Newer != "" || !slices.Equal(names(older), want[27:]) || older.Older != "" {
		t.Fatalf("newer %v older %v", names(newer), names(older))
	}
	empty := history("onOrBefore=2024-02-01")
	if empty.Recordings == nil || len(empty.Recordings) != 0 || empty.Newer == "" || empty.Older != "" {
		t.Fatalf("before the first drive: %+v", empty)
	}
	if first := history("after=" + empty.Newer); !slices.Equal(names(first), want[len(want)-25:]) || first.Older != "" || first.Newer == "" {
		t.Fatalf("newer from a day before recording began: %+v", first)
	}
	if future := history("onOrBefore=2024-04-01"); !slices.Equal(names(future), want[:25]) || future.Newer != "" || future.Older != want[24] {
		t.Fatalf("day after all recordings: %+v", future)
	}
}

func TestRecordingHistoryDateValidation(t *testing.T) {
	a := newApp(t)
	for _, query := range []string{
		"onOrBefore=", "onOrBefore=2023-02-29", "onOrBefore=2024-2-9", "onOrBefore=2024-02-29T00:00:00Z",
		"onOrBefore=%XX", "onOrBefore=0000-01-01",
		"onOrBefore=2024-02-29&before=live_20240229-120000.csv", "onOrBefore=2024-02-29&after=live_20240229-120000.csv",
		"onOrBefore=2024-02-29&onOrBefore=2024-03-01", "onOrBefore=2024-02-29&after=",
	} {
		t.Run(query, func(t *testing.T) {
			if code, _ := a.errorOf("GET", "/api/live/history?"+query, nil); code != 400 {
				t.Fatalf("HTTP %d, want 400", code)
			}
		})
	}
}
