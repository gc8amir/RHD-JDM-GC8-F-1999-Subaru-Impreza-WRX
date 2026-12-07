package server

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gc8tune/internal/logdata"
	"gc8tune/internal/tune"
)

// Real 188-map files have five PE delay cells where the known table has four.
// Test the dimensions, independent of map count, filename or expert mode.
func TestUnverifiedTableLayoutIsViewOnly(t *testing.T) {
	original := plainTune()
	data := withMaps(t, withoutMap(t, original, "pe_delay"), mapBlock("pe_delay", "", "8, 7, 6, 5, 9"))
	sv, err := New(Config{DataDir: t.TempDir(), WatchDir: t.TempDir(), Token: "unit"})
	if err != nil {
		t.Fatal(err)
	}
	defer sv.Close()
	s := sv.s
	if err := s.loadTune("current", "same-shape.tune", data); err != nil {
		t.Fatal(err)
	}
	assertUnknownLayout(t, s, data)
	if err := s.loadTune("current", "known.tune", original); err != nil {
		t.Fatal(err)
	}
	if result, err := s.edit("pe_delay", []cellValue{{R: 0, C: 3, V: 3}}, false, false, "known shape"); err != nil || len(result.Changes) != 1 {
		t.Fatalf("could not edit the known layout: %+v, %v", result, err)
	}
	if err := s.loadTune("reference", "other.tune", data); err != nil {
		t.Fatal(err)
	}
	if _, err := s.runModule("knock", []*logdata.Log{{}}, json.RawMessage(`{"advance":true}`)); err == nil || !strings.Contains(err.Error(), "this reference") {
		t.Fatalf("unverified reference used for timing restoration: %v", err)
	}
}

func assertUnknownLayout(t *testing.T, s *session, original []byte) {
	t.Helper()
	why := s.current.ViewOnly
	if !strings.Contains(why, "pe_delay") || !strings.Contains(why, "1×5") || !strings.Contains(why, "1×4") {
		t.Fatalf("missing specific table-layout warning: %q", why)
	}
	for _, m := range s.mapList() {
		if m.ReadOnly == "" {
			t.Fatalf("map %q marked editable", m.ID)
		}
	}
	for _, expert := range []bool{false, true} {
		if _, err := s.edit("pe_delay", []cellValue{{R: 0, C: 4, V: 3}}, false, expert, "unqualified"); err == nil || err.Error() != why {
			t.Fatalf("expert %v could reach fifth PE delay cell: %v", expert, err)
		}
	}
	if _, err := s.runModule("fuel", []*logdata.Log{{}}, nil); err == nil || err.Error() != why {
		t.Fatalf("analysis on unknown layout: %v", err)
	}
	if _, err := (&Server{s: s}).writeDraft(writeRequest{Name: "unsupported"}); err == nil || err.Error() != why {
		t.Fatalf("unqualified layout was not refused at the write boundary: %v", err)
	}
	if len(s.netChanges()) != 0 || !bytes.Equal(original, s.draft.Bytes()) {
		t.Fatal("modified unqualified tune")
	}
}

// Run against owner-provided original files locally. No original bytes are
// included in the repository.
func TestArchivedTableLayoutAccess(t *testing.T) {
	dir := os.Getenv("GC8TUNE_REAL_TUNES")
	if dir == "" {
		t.Skip("set GC8TUNE_REAL_TUNES to exercise private tune and readback files")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.tune"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no files under %s: %v", dir, err)
	}
	large, stable := 0, 0
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := tune.Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		if f.CalID() != "AE481" || defSet.Unexpected(f) != "" {
			continue
		}
		s := &session{}
		if err := s.loadTune("current", filepath.Base(p), b); err != nil {
			t.Fatal(err)
		}
		switch len(f.Maps) {
		case 188:
			large++
			assertUnknownLayout(t, s, b)
		case 183:
			stable++
			if s.current.ViewOnly != "" {
				t.Errorf("183-map file %s: %s", filepath.Base(p), s.current.ViewOnly)
			}
		}
	}
	if large+stable == 0 {
		t.Fatal("no 183-map or 188-map AE481 tune with the supported identity")
	}
	t.Logf("checked access on %d larger layouts and %d 183-map layouts", large, stable)
}
