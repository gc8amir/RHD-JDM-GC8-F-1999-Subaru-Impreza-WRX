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

// A table in a size nothing explains makes the whole tune look-only: here
// six PE delay cells, where the known table has four and its second known
// size five (second_size_test.go). Test the dimensions, independent of map
// count, filename or expert mode.
func TestUnverifiedTableLayoutIsViewOnly(t *testing.T) {
	original := plainTune()
	data := withMaps(t, withoutMap(t, original, "pe_delay"), mapBlock("pe_delay", "", "8, 7, 6, 5, 9, 4"))
	sv, err := New(Config{DataDir: t.TempDir(), WatchDir: t.TempDir(), Token: "unit"})
	if err != nil {
		t.Fatal(err)
	}
	defer sv.Close()
	s := sv.s
	if err := s.loadTune("current", "same-shape.tune", data); err != nil {
		t.Fatal(err)
	}
	assertUnknownLayout(t, s, data, "pe_delay", "1×6", "1×4")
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

func assertUnknownLayout(t *testing.T, s *session, original []byte, names ...string) {
	t.Helper()
	why := s.current.ViewOnly
	if !strings.Contains(why, "unverified") {
		t.Fatalf("missing table-layout warning: %q", why)
	}
	for _, n := range names {
		if !strings.Contains(why, n) {
			t.Fatalf("missing specific table-layout warning (%s): %q", n, why)
		}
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

// assertDelayTableKept checks a file that holds the PE delay table in its
// second known size: the tune can be worked on, and that table is closed to
// edits and is in the draft as it was read.
func assertDelayTableKept(t *testing.T, s *session, name string, original []byte) {
	t.Helper()
	if s.current.ViewOnly != "" {
		t.Errorf("%s is look-only: %s", name, s.current.ViewOnly)
		return
	}
	m := s.draft.Map("pe_delay")
	if m == nil || m.Rows() != 1 || m.Cols() != 5 || !strings.Contains(m.ReadOnly, "1×5") {
		t.Errorf("%s: the delay table of the draft: %+v", name, m)
		return
	}
	for _, expert := range []bool{false, true} {
		if _, err := s.edit("pe_delay", []cellValue{{R: 0, C: 4, V: 3}}, false, expert, "kept"); err == nil || !strings.Contains(err.Error(), "cannot be edited") {
			t.Errorf("%s: expert %v could reach the fifth PE delay cell: %v", name, expert, err)
		}
	}
	open := 0
	for _, mi := range s.mapList() {
		if mi.ReadOnly == "" {
			open++
		}
	}
	if open == 0 {
		t.Errorf("%s: no map of the tune can be edited", name)
	}
	if len(s.netChanges()) != 0 || !bytes.Equal(original, s.draft.Bytes()) {
		t.Errorf("%s: the draft is not the file", name)
	}
}

// Run against owner-provided original files locally. No original bytes are
// included in the repository. A file with the supported identity is expected
// to be workable: with the PE delay table kept as it is where the file holds
// five values, and as a whole where it holds four. A file that is look-only
// fails the test with the table and the sizes the program names.
func TestArchivedTableLayoutAccess(t *testing.T) {
	dir := os.Getenv("GC8TUNE_REAL_TUNES")
	if dir == "" {
		t.Skip("set GC8TUNE_REAL_TUNES to exercise private tune and readback files")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.tune"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no files under %s: %v", dir, err)
	}
	five, four := 0, 0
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
		pd := f.Map("pe_delay")
		switch {
		case pd != nil && pd.Rows() == 1 && pd.Cols() == 5:
			five++
			assertDelayTableKept(t, s, filepath.Base(p), b)
		case s.current.ViewOnly != "":
			t.Errorf("%s (%d maps): %s", filepath.Base(p), len(f.Maps), s.current.ViewOnly)
		default:
			four++
		}
		t.Logf("%s: %d maps", filepath.Base(p), len(f.Maps))
	}
	if five+four == 0 {
		t.Fatal("no AE481 tune with the supported identity")
	}
	t.Logf("checked access on %d file(s) with five PE delay values and %d without", five, four)
}
