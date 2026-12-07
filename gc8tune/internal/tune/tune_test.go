package tune

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// synthetic is a small tune in the exact layout the vendor application writes.
// The values are made up; only the conventions are real.
func synthetic() []byte {
	rows := func(r ...string) string {
		for i := range r {
			r[i] = "    \"" + r[i] + "\""
		}
		return strings.Join(r, ",\r\n")
	}
	m := func(id, units, data string) string {
		return "  {\r\n   \"data\": [\r\n" + data + "\r\n   ],\r\n   \"id\": \"" + id + "\",\r\n   \"units\": \"" + units + "\"\r\n  }"
	}
	maps := []string{
		m("base_spark_mt", "°", rows("25.0, 22.0, 18.0", "33.0, 29.0, -0.5")),
		m("gear_ratios_mt", ":1", rows("inf, 11.075, 7.166")),
		m("maf_limit", "g/s", rows("350.00")),
		m("rev_limit", "rpm", rows("6000, 7400")),
		m("wideband_enable", "", rows("0")),
	}
	return []byte("{\r\n \".cal_id\": \"AE481\",\r\n \".car_id\": \"subaru_gc8g_wrx\",\r\n \".meta\": {\r\n  \"Author\": \"test\",\r\n  \"Comments\": \"line1\\r\\r\\nline2\"\r\n },\r\n \".rom_id\": \"1604680405\",\r\n \".version\": \"1.6.13.2\",\r\n \"maps\": [\r\n" +
		strings.Join(maps, ",\r\n") + "\r\n ]\r\n}")
}

func TestParseAndRoundTrip(t *testing.T) {
	src := synthetic()
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.Bytes(), src) {
		t.Fatal("round trip changed bytes")
	}
	if f.CalID() != "AE481" || f.CarID() != "subaru_gc8g_wrx" || f.RomID() != "1604680405" || f.Version() != "1.6.13.2" {
		t.Fatalf("ids: %q %q %q %q", f.CalID(), f.CarID(), f.RomID(), f.Version())
	}
	if f.Meta("Author") != "test" || f.Meta("Comments") != "line1\r\r\nline2" {
		t.Fatalf("meta: %q %q", f.Meta("Author"), f.Meta("Comments"))
	}
	m := f.Map("base_spark_mt")
	if m.Rows() != 2 || m.Cols() != 3 || m.Units != "°" || m.Value(1, 2) != -0.5 || m.Decimals(0, 0) != 1 {
		t.Fatalf("map: %dx%d %q %v", m.Rows(), m.Cols(), m.Units, m.Value(1, 2))
	}
	if !f.Map("maf_limit").IsScalar() || f.Map("maf_limit").Decimals(0, 0) != 2 {
		t.Fatal("scalar/decimals")
	}
	if !math.IsInf(f.Map("gear_ratios_mt").Value(0, 0), 1) {
		t.Fatal("inf")
	}
}

func TestEditChangesOnlyOneToken(t *testing.T) {
	src := synthetic()
	f, _ := Parse(src)
	m := f.Map("base_spark_mt")
	tok, err := m.Set(1, 1, 30)
	if err != nil || tok != "30.0" {
		t.Fatalf("Set: %q %v", tok, err)
	}
	want := bytes.Replace(src, []byte("33.0, 29.0, -0.5"), []byte("33.0, 30.0, -0.5"), 1)
	if !bytes.Equal(f.Bytes(), want) {
		t.Fatal("edit touched more than one token")
	}
	if _, err := m.Set(1, 1, 29); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(f.Bytes(), src) {
		t.Fatal("reverting the edit did not restore the original bytes")
	}
}

func TestFormatRules(t *testing.T) {
	f, _ := Parse(synthetic())
	spark, rev, maf := f.Map("base_spark_mt"), f.Map("rev_limit"), f.Map("maf_limit")
	for _, tc := range []struct {
		m    *Map
		v    float64
		want string
	}{
		{spark, 12.34, "12.3"}, {spark, -0.04, "0.0"}, {spark, -0.05, "-0.1"}, {spark, 0, "0.0"},
		{rev, 7449.6, "7450"}, {rev, -0.4, "0"}, {maf, 349.999, "350.00"}, {maf, 0.005, "0.01"},
	} {
		got, err := tc.m.Format(0, 0, tc.v)
		if err != nil || got != tc.want {
			t.Errorf("%s Format(%v) = %q, %v; want %q", tc.m.ID, tc.v, got, err, tc.want)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := spark.Set(0, 0, v); err == nil {
			t.Errorf("Set(%v) accepted", v)
		}
	}
}

func TestEditGuards(t *testing.T) {
	f, _ := Parse(synthetic())
	g := f.Map("gear_ratios_mt")
	if _, err := g.Set(0, 0, 3.5); err == nil {
		t.Error("replacing the inf token with a number must be refused")
	}
	if _, err := g.Set(0, 1, 10); err != nil {
		t.Errorf("numeric cell next to inf should be editable: %v", err)
	}
	s := f.Map("base_spark_mt")
	if _, err := s.Set(2, 0, 1); err == nil {
		t.Error("out of range row accepted")
	}
	if _, err := s.Set(0, 3, 1); err == nil {
		t.Error("out of range column accepted")
	}
	if err := s.SetText(0, 0, "25"); err == nil {
		t.Error("token with the wrong number of decimals accepted")
	}
	if err := s.SetText(0, 0, "1e3"); err == nil {
		t.Error("exponent token accepted")
	}
	if err := s.SetText(0, 0, "26.5"); err != nil {
		t.Error(err)
	}
	if err := f.SetMeta("Nope", "x"); err == nil {
		t.Error("adding a meta field must be refused")
	}
	if err := f.SetMeta("Comments", "new\r\ntext"); err != nil {
		t.Error(err)
	}
	if _, err := Parse(f.Bytes()); err != nil {
		t.Errorf("edited file does not re-parse: %v", err)
	}
}

func TestParseRefusesNonCanonical(t *testing.T) {
	src := synthetic()
	cases := map[string][]byte{
		"LF line endings mixed in":   bytes.Replace(src, []byte("\r\n \".rom_id\""), []byte("\n \".rom_id\""), 1),
		"two-space indent somewhere": bytes.Replace(src, []byte("\r\n \".version\""), []byte("\r\n  \".version\""), 1),
		"ragged table":               bytes.Replace(src, []byte("33.0, 29.0, -0.5"), []byte("33.0, 29.0"), 1),
		"duplicate id":               bytes.Replace(src, []byte("\"id\": \"rev_limit\""), []byte("\"id\": \"maf_limit\""), 1),
		"numeric data row":           bytes.Replace(src, []byte("\"350.00\""), []byte("350.00"), 1),
		"no maps":                    []byte("{\r\n \".cal_id\": \"AE481\"\r\n}"),
		"truncated":                  src[:len(src)-40],
	}
	for name, data := range cases {
		if _, err := Parse(data); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestOddTokensMakeMapReadOnly(t *testing.T) {
	src := bytes.Replace(synthetic(), []byte("6000, 7400"), []byte("6000,7400"), 1) // no space after comma
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	m := f.Map("rev_limit")
	if m.ReadOnly == "" {
		t.Fatal("map with a non-canonical separator must be read-only")
	}
	if _, err := m.Set(0, 0, 1); err == nil {
		t.Fatal("edit of read-only map accepted")
	}
	if !bytes.Equal(f.Bytes(), src) {
		t.Fatal("read-only map must still round-trip")
	}
}

func TestDiffAndSameVehicle(t *testing.T) {
	a, _ := Parse(synthetic())
	b := a.Clone()
	b.Map("base_spark_mt").Set(0, 0, 24)
	b.Map("rev_limit").Set(0, 1, 7200)
	cells, structural := Diff(a, b)
	if len(structural) != 0 || len(cells) != 2 {
		t.Fatalf("cells=%v structural=%v", cells, structural)
	}
	if cells[0].MapID != "base_spark_mt" || cells[0].Old != "25.0" || cells[0].New != "24.0" || cells[0].Delta() != -1 {
		t.Fatalf("%+v", cells[0])
	}
	if c, _ := Diff(a, a.Clone()); len(c) != 0 {
		t.Fatal("clone differs")
	}
	other, _ := Parse(bytes.Replace(synthetic(), []byte("1604680405"), []byte("1700000000"), 1))
	if err := SameVehicle(a, other); err == nil {
		t.Fatal("different firmware build accepted as the same vehicle")
	}
	if _, s := Diff(a, other); len(s) != 1 {
		t.Fatalf("structural = %v", s)
	}
}

func TestWriteNewNeverOverwrites(t *testing.T) {
	f, _ := Parse(synthetic())
	p := filepath.Join(t.TempDir(), "draft.tune")
	if err := f.WriteNew(p); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, synthetic()) {
		t.Fatal("written bytes differ")
	}
	if err := f.WriteNew(p); err == nil {
		t.Fatal("WriteNew replaced an existing file")
	}
}

// A file that cannot be read back after writing, or that reads back as
// something else, was never shown to hold what was meant. WriteNew must not
// leave it behind under the name it was asked to write: the next person to
// open the folder would take it for a tune.
func TestWriteNewKeepsNothingItCouldNotReadBack(t *testing.T) {
	f, err := Parse(synthetic())
	if err != nil {
		t.Fatal(err)
	}
	defer func(was func(string) ([]byte, error)) { readFile = was }(readFile)

	cases := []struct {
		name string
		read func(string) ([]byte, error)
		want string
	}{
		{"the read fails", func(string) ([]byte, error) { return nil, os.ErrPermission }, "could not be read back"},
		{"other bytes come back", func(p string) ([]byte, error) {
			b, err := os.ReadFile(p)
			if err == nil && len(b) > 0 {
				b[len(b)/2] ^= 1
			}
			return b, err
		}, "not what was written"},
		{"a shorter file comes back", func(p string) ([]byte, error) {
			b, err := os.ReadFile(p)
			return b[:len(b)/2], err
		}, "not what was written"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			p := filepath.Join(dir, "draft.tune")
			readFile = c.read
			err := f.WriteNew(p)
			if err == nil {
				t.Fatal("WriteNew reported success for a file it could not read back")
			}
			if !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "not kept") {
				t.Errorf("the error does not say what happened and that the file was not kept: %v", err)
			}
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("WriteNew left %q behind after a failed read-back", left[0].Name())
			}
			// The name is free again: a second attempt with a working read succeeds.
			readFile = os.ReadFile
			if err := f.WriteNew(p); err != nil {
				t.Fatalf("the name was not free after the failed write: %v", err)
			}
			if got, _ := os.ReadFile(p); !bytes.Equal(got, synthetic()) {
				t.Error("the second write did not produce the tune")
			}
		})
	}
}

// TestRealTunes runs against real .tune files when GC8TUNE_REAL_TUNES names a
// directory containing some. Vendor files are not part of this repository.
func TestRealTunes(t *testing.T) {
	dir := os.Getenv("GC8TUNE_REAL_TUNES")
	if dir == "" {
		t.Skip("GC8TUNE_REAL_TUNES not set")
	}
	var paths []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".tune") {
			paths = append(paths, p)
		}
		return nil
	})
	if len(paths) == 0 {
		t.Fatalf("no .tune files under %s", dir)
	}
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(raw)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if !bytes.Equal(f.Bytes(), raw) {
			t.Errorf("%s: round trip changed bytes", p)
		}
		cells, ro := 0, 0
		for _, m := range f.Maps {
			if m.ReadOnly != "" {
				ro++
				t.Logf("%s: %s read-only: %s", filepath.Base(p), m.ID, m.ReadOnly)
			}
			for r := 0; r < m.Rows(); r++ {
				for c := 0; c < m.Cols(); c++ {
					cells++
					tok := m.Text(r, c)
					if !numberToken.MatchString(tok) {
						continue
					}
					// Re-formatting an existing value must reproduce its token.
					if got, err := m.Format(r, c, m.Value(r, c)); err != nil || got != tok {
						t.Errorf("%s %s[%d][%d]: %q re-formats as %q (%v)", filepath.Base(p), m.ID, r, c, tok, got, err)
					}
				}
			}
		}
		t.Logf("%s: cal=%s car=%s rom=%s ver=%s maps=%d cells=%d read-only=%d bytes=%d",
			filepath.Base(p), f.CalID(), f.CarID(), f.RomID(), f.Version(), len(f.Maps), cells, ro, len(raw))
	}
}
