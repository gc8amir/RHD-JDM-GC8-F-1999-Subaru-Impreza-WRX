package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/model"
)

func TestReportMustBeAvailableBeforeDraftPublication(t *testing.T) {
	a := newApp(t)
	a.must("POST", "/api/tune?slot=current", plainTune(), nil)
	addTo(t, a, model.SparkBase, [][2]int{{9, 9}}, -1)

	dir := filepath.Join(a.dir, "data", "drafts")
	report := filepath.Join(dir, "review.changes.md")
	read := readDraftBack
	t.Cleanup(func() { readDraftBack = read })
	readDraftBack = func(path string) ([]byte, error) {
		if err := os.Mkdir(report, 0755); err != nil {
			return nil, err
		}
		return read(path)
	}
	req := map[string]any{"name": "review", "ack": true, "ackKey": a.ackKey()}
	var response struct{ Error string }
	if code := a.call("POST", "/api/draft/write", req, &response); code == 200 || !strings.Contains(response.Error, "change report") {
		t.Fatalf("report collision returned %d: %s", code, response.Error)
	}
	for _, name := range []string{"review.tune", "review.tune.part"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s unexpectedly present: %v", name, err)
		}
	}
	readDraftBack = read
	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/draft/write", req, nil)
	for _, name := range []string{"review.tune", "review.changes.md"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
}
