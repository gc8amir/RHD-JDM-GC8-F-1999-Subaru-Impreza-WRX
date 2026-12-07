package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type historyResponse struct {
	Recordings []struct {
		Name     string
		Bytes    int64
		Modified string
	}
	Newer string
	Older string
}

func TestRecordingHistoryPagesAllFinalFilesAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	open := func() *app {
		return newAppWith(t, func(cfg *Config) { cfg.DataDir = dir })
	}
	a := open()
	var empty historyResponse
	a.must("GET", "/api/live/history", nil, &empty)
	if empty.Recordings == nil || len(empty.Recordings) != 0 {
		t.Fatalf("empty history: %+v", empty)
	}
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0755); err != nil {
		t.Fatal(err)
	}
	var want []string
	for i := 63; i > 0; i-- {
		suffix := fmt.Sprintf("-%d", i)
		if i == 1 {
			suffix = ""
		}
		name := "live_20261203-045500" + suffix + ".csv"
		want = append(want, name)
		if err := os.WriteFile(filepath.Join(logs, name), []byte("persisted"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"live_20261203-045500-2.csv.part", "owner.csv", "draft.tune"} {
		if err := os.WriteFile(filepath.Join(logs, name), []byte("other"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(logs, "live_20261205-045500.csv"), 0700); err != nil {
		t.Fatal(err)
	}
	a.sv.Close()
	b := open()
	load := func(route string) historyResponse {
		t.Helper()
		var pg historyResponse
		b.must("GET", route, nil, &pg)
		return pg
	}
	var got []string
	first := load("/api/live/history")
	if first.Newer != "" || first.Older == "" {
		t.Fatalf("newest page: %+v", first)
	}
	page := first
	for {
		if len(page.Recordings) == 0 || len(page.Recordings) > 25 {
			t.Fatalf("wrong page size: %d", len(page.Recordings))
		}
		for _, item := range page.Recordings {
			if item.Bytes != 9 || item.Modified == "" {
				t.Fatalf("wrong metadata: %+v", item)
			}
			got = append(got, item.Name)
		}
		if page.Older == "" {
			break
		}
		page = load("/api/live/history?before=" + url.QueryEscape(page.Older))
		if len(got) > len(want) {
			t.Fatal("cursor did not advance")
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("history differs: got %v want %v", got, want)
	}
	for _, query := range []string{"before=../test", "before=" + want[0] + "&after=" + want[5]} {
		if code, _ := b.errorOf("GET", "/api/live/history?"+query, nil); code != 400 {
			t.Fatalf("invalid cursor %q: HTTP %d", query, code)
		}
	}
	middle := load("/api/live/history?after=" + url.QueryEscape(page.Newer))
	top := load("/api/live/history?after=" + url.QueryEscape(middle.Newer))
	if len(middle.Recordings) != 25 || top.Recordings[0].Name != want[0] || top.Newer != "" {
		t.Fatalf("reverse pagination: %+v, %+v", middle, top)
	}
}

func TestRecordingHistoryStreamsFullFileAndRejectsOtherPaths(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_20261203-045501.csv"
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	// A sparse capture larger than the importer's byte limit exercises the
	// final bytes by Range without allocating the complete capture.
	const size = int64(maxLogBytes) + 4096
	if _, err = f.WriteAt([]byte("tail"), size-4); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	get := func(path, token, byteRange string) (int, http.Header, string) {
		t.Helper()
		req, err := http.NewRequest("GET", a.ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("X-GC8-Token", token)
		}
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, resp.Header, string(data)
	}
	path := "/api/live/history/download?name="
	code, h, data := get(path+name, "test-token", "bytes=-4")
	if code != 206 || data != "tail" || h.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", size-4, size-1, size) || !strings.Contains(h.Get("Content-Disposition"), name) {
		t.Fatalf("range download %d %v %q", code, h, data)
	}
	for _, extra := range []string{"live_20261203-045501-recovered.csv", "live_20261203-045501-interrupted-2.csv"} {
		if err := os.WriteFile(filepath.Join(dir, extra), []byte("saved rows"), 0600); err != nil {
			t.Fatal(err)
		}
		if code, h, data := get(path+extra, "test-token", ""); code != 200 || data != "saved rows" || h.Get("Content-Length") != "10" {
			t.Fatalf("finalized recovery download: %s, HTTP %d, %q", extra, code, data)
		}
	}
	var page historyResponse
	a.must("GET", "/api/live/history", nil, &page)
	if len(page.Recordings) != 3 {
		t.Fatalf("history omitted a saved or recovered capture: %+v", page)
	}
	for _, path := range []string{"/api/live/history", path + name} {
		if code, _, _ := get(path, "", ""); code != 401 {
			t.Fatalf("unguarded route %s: %d", path, code)
		}
	}
	for _, other := range []string{"../" + name, `..\` + name, "/" + name, name + ".part", "owner.csv", "live_20261205-045500.csv"} {
		if code, _, _ := get(path+url.QueryEscape(other), "test-token", ""); code == 200 || code == 206 {
			t.Fatalf("%q unexpectedly served", other)
		}
	}
}

func TestRecordingHistoryRejectsSymlinkedFilesAndDirectory(t *testing.T) {
	a := newApp(t)
	outside := t.TempDir()
	const name = "live_20261203-045501.csv"
	const link = "live_20261203-045502.csv"
	if err := os.WriteFile(filepath.Join(outside, name), []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, name), filepath.Join(dir, link)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	var pg historyResponse
	a.must("GET", "/api/live/history", nil, &pg)
	if len(pg.Recordings) != 0 {
		t.Fatal("listed a symlink")
	}
	if code, _ := a.errorOf("GET", "/api/live/history/download?name="+link, nil); code != 404 {
		t.Fatalf("linked file: %d", code)
	}
	if err := os.Remove(filepath.Join(dir, link)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/api/live/history", "/api/live/history/download?name=" + name} {
		if code, _ := a.errorOf("GET", route, nil); code != 403 {
			t.Fatalf("linked folder %s: %d", route, code)
		}
	}
}

type pausedRecordingDownload struct {
	*httptest.ResponseRecorder
	started chan struct{}
	resume  chan struct{}
}

func (w *pausedRecordingDownload) Write(p []byte) (int, error) {
	select {
	case <-w.started:
	default:
		close(w.started)
	}
	<-w.resume
	return w.ResponseRecorder.Write(p)
}

func TestRecordingHistorySlowDownloadLeavesSessionResponsive(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_20261203-045501.csv"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("time,rpm\n0,1600\n"), 0600); err != nil {
		t.Fatal(err)
	}
	w := &pausedRecordingDownload{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	req := httptest.NewRequest("GET", a.ts.URL+"/api/live/history/download?name="+name, nil)
	req.Header.Set("X-GC8-Token", "test-token")
	done := make(chan struct{})
	go func() {
		defer close(done)
		a.sv.Handler().ServeHTTP(w, req)
	}()
	defer func() {
		close(w.resume)
		<-done
	}()
	select {
	case <-w.started:
	case <-time.After(2 * time.Second):
		t.Fatal("download did not begin")
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(a.ts.URL + "/api/state?t=test-token")
	if err != nil {
		t.Fatalf("session request during paused download: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("session request during paused download: HTTP %d", resp.StatusCode)
	}
}
