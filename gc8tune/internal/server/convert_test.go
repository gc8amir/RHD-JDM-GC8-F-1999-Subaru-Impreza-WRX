package server

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"gc8tune/internal/convert"
	"gc8tune/internal/ssm"
	"gc8tune/internal/tune"
)

type conversionPart struct {
	name, filename string
	data           []byte
}

func conversionMultipart(t *testing.T, parts ...conversionPart) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, part := range parts {
		var field io.Writer
		var err error
		if part.filename != "" {
			field, err = w.CreateFormFile(part.name, part.filename)
		} else {
			field, err = w.CreateFormField(part.name)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := field.Write(part.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), w.FormDataContentType()
}

func conversionCall(t *testing.T, a *app, path string, data []byte, contentType string, change func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8800"+path, bytes.NewReader(data))
	r.Header.Set("X-GC8-Token", a.sv.Token())
	r.Header.Set("Content-Type", contentType)
	if change != nil {
		change(r)
	}
	w := httptest.NewRecorder()
	a.sv.Handler().ServeHTTP(w, r)
	return w
}

func conversionPOST(t *testing.T, a *app, path string, parts ...conversionPart) *httptest.ResponseRecorder {
	t.Helper()
	body, contentType := conversionMultipart(t, parts...)
	return conversionCall(t, a, path, body, contentType, nil)
}

func conversionZIPFiles(t *testing.T, raw []byte) map[string][]byte {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range r.File {
		if _, exists := files[entry.Name]; exists {
			t.Fatalf("duplicate ZIP member %q", entry.Name)
		}
		f, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name] = data
	}
	return files
}

type converterFixture struct {
	source, archive, bin []byte
	offset               int
}

func exportedConverterFixture(t *testing.T, a *app) converterFixture {
	t.Helper()
	source := plainTune() // invented values; never a vendor tune or a real ROM
	w := conversionCall(t, a, "/api/convert/export", source, "application/octet-stream", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Type") != "application/zip" || !strings.Contains(w.Header().Get("Content-Disposition"), "gc8tune-editor-workspace.zip") {
		t.Fatalf("export download headers: %v", w.Header())
	}
	if w.Header().Get("X-GC8-Source-SHA256") != sha(source) || w.Header().Get("X-GC8-Workspace-ID") == "" {
		t.Fatal("export identity headers do not describe the uploaded source")
	}
	archive := bytes.Clone(w.Body.Bytes())
	files := conversionZIPFiles(t, archive)
	if !bytes.Equal(files["source.tune"], source) || len(files["romraider.xml"]) == 0 || len(files["ecuflash.xml"]) == 0 {
		t.Fatal("workspace does not preserve its source and include both editor definitions")
	}
	var manifest struct {
		Maps []struct {
			MapID    string `json:"mapID"`
			Offset   int    `json:"offset"`
			Editable bool   `json:"editable"`
		} `json:"maps"`
	}
	if err := json.Unmarshal(files["manifest.json"], &manifest); err != nil {
		t.Fatal(err)
	}
	offset := -1
	for _, m := range manifest.Maps {
		if m.MapID == "maf_bias" && m.Editable {
			offset = m.Offset
		}
	}
	if offset < 0 || offset+4 > len(files["workspace.bin"]) {
		t.Fatal("the synthetic fixture has no editable MAF-bias workspace cell")
	}
	return converterFixture{source, archive, files["workspace.bin"], offset}
}

func conversionFiles(f converterFixture, edited []byte) []conversionPart {
	return []conversionPart{{"workspace", "original.zip", f.archive}, {"edited", "edited.bin", edited}}
}

func TestConverterReviewBindsDownloadAndKeepsDraftSeparate(t *testing.T) {
	var opened atomic.Int32
	a := newAppWith(t, func(cfg *Config) {
		cfg.OpenPort = func(string) (ssm.Port, error) {
			opened.Add(1)
			return nil, fmt.Errorf("converter must not open any port")
		}
	})
	current, err := tune.Parse(plainTune())
	if err != nil {
		t.Fatal(err)
	}
	if err := current.SetMeta("Comments", "A different current tune, separate from conversion"); err != nil {
		t.Fatal(err)
	}
	a.must("POST", "/api/tune?slot=current", current.Bytes(), nil)
	a.sv.mu.Lock()
	beforeCurrent := bytes.Clone(a.sv.s.current.File.Bytes())
	beforeDraft := bytes.Clone(a.sv.s.draft.Bytes())
	beforeRev := a.sv.s.rev
	a.sv.mu.Unlock()

	f := exportedConverterFixture(t, a)
	edited := bytes.Clone(f.bin)
	binary.BigEndian.PutUint32(edited[f.offset:f.offset+4], math.Float32bits(1.5))
	parts := conversionFiles(f, edited)
	w := conversionPOST(t, a, "/api/convert/inspect", parts...)
	if w.Code != http.StatusOK {
		t.Fatalf("inspect: %d %s", w.Code, w.Body.String())
	}
	var review convert.Review
	if err := json.Unmarshal(w.Body.Bytes(), &review); err != nil {
		t.Fatal(err)
	}
	if !conversionHash(review.ReviewSHA256) || review.Summary.SourceSHA256 != sha(f.source) || review.EditedSHA256 != sha(edited) || len(review.Changes) != 1 || review.Changes[0].MapID != "maf_bias" || len(review.Findings) == 0 {
		t.Fatalf("review does not describe the edited fixture and its findings: %+v", review)
	}

	for _, test := range []struct {
		name, hash, confirmation string
		bin                      []byte
	}{
		{"no review", "", "true", edited},
		{"unconfirmed review", review.ReviewSHA256, "false", edited},
		{"wrong review", strings.Repeat("0", 64), "true", edited},
		{"changed input", review.ReviewSHA256, "true", f.bin},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := append(conversionFiles(f, test.bin), conversionPart{"reviewSHA256", "", []byte(test.hash)}, conversionPart{"confirmed", "", []byte(test.confirmation)})
			out := conversionPOST(t, a, "/api/convert/import", input...)
			if out.Code != http.StatusConflict || out.Header().Get("Content-Type") == "application/zip" || out.Header().Get("Content-Disposition") != "" {
				t.Fatalf("unreviewed output was downloadable: %d %v %s", out.Code, out.Header(), out.Body.String())
			}
		})
	}

	input := append(parts, conversionPart{"reviewSHA256", "", []byte(review.ReviewSHA256)}, conversionPart{"confirmed", "", []byte("true")})
	w = conversionPOST(t, a, "/api/convert/import", input...)
	if w.Code != http.StatusOK {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-GC8-Review-SHA256") != review.ReviewSHA256 || w.Header().Get("X-GC8-Output-SHA256") != review.OutputSHA256 {
		t.Fatal("download headers do not bind the reviewed result")
	}
	files := conversionZIPFiles(t, w.Body.Bytes())
	if len(files) != 3 || len(files["README.txt"]) == 0 || sha(files["converted.tune"]) != review.OutputSHA256 {
		t.Fatal("returned ZIP does not contain the reviewed tune and instructions")
	}
	var reported convert.Review
	if err := json.Unmarshal(files["conversion-review.json"], &reported); err != nil || !reflect.DeepEqual(review, reported) {
		t.Fatalf("downloaded review differs from the preview: %v", err)
	}
	before, err := tune.Parse(f.source)
	if err != nil {
		t.Fatal(err)
	}
	after, err := tune.Parse(files["converted.tune"])
	if err != nil {
		t.Fatal(err)
	}
	changes, structural := tune.Diff(before, after)
	if len(structural) != 0 || len(changes) != 1 || changes[0].MapID != "maf_bias" || changes[0].NewValue != 1.5 {
		t.Fatalf("converted tune differs outside the reviewed cell: %+v %v", changes, structural)
	}
	a.sv.mu.Lock()
	unchanged := bytes.Equal(a.sv.s.current.File.Bytes(), beforeCurrent) && bytes.Equal(a.sv.s.draft.Bytes(), beforeDraft) && a.sv.s.rev == beforeRev && len(a.sv.s.written) == 0 && len(a.sv.s.undo) == 0 && len(a.sv.s.logs) == 0 && a.sv.s.reference == nil
	a.sv.mu.Unlock()
	if !unchanged || opened.Load() != 0 {
		t.Fatal("conversion changed the current session or opened a serial port")
	}
}

func TestConverterUnchangedWorkspaceReturnsExactSource(t *testing.T) {
	a := newApp(t)
	f := exportedConverterFixture(t, a)
	parts := conversionFiles(f, f.bin)
	w := conversionPOST(t, a, "/api/convert/inspect", parts...)
	var review convert.Review
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &review) != nil || len(review.Changes) != 0 {
		t.Fatalf("unchanged preview: %d %s", w.Code, w.Body.String())
	}
	parts = append(parts, conversionPart{"reviewSHA256", "", []byte(review.ReviewSHA256)}, conversionPart{"confirmed", "", []byte("true")})
	w = conversionPOST(t, a, "/api/convert/import", parts...)
	if w.Code != http.StatusOK {
		t.Fatalf("unchanged import: %d %s", w.Code, w.Body.String())
	}
	if !bytes.Equal(conversionZIPFiles(t, w.Body.Bytes())["converted.tune"], f.source) {
		t.Fatal("an unchanged editor workspace did not return the exact source bytes")
	}
}

func TestConverterRejectsInvalidAndAmbiguousUploads(t *testing.T) {
	a := newApp(t)
	f := exportedConverterFixture(t, a)
	corrupt := bytes.Clone(f.bin)
	corrupt[0] ^= 1
	for _, test := range []struct {
		name  string
		parts []conversionPart
		code  int
	}{
		{"missing files", nil, 400},
		{"missing edited", []conversionPart{{"workspace", "original.zip", f.archive}}, 400},
		{"empty edited", conversionFiles(f, nil), 400},
		{"duplicate file", append(conversionFiles(f, f.bin), conversionPart{"edited", "other.bin", f.bin}), 400},
		{"unexpected field", append(conversionFiles(f, f.bin), conversionPart{"other", "", []byte("ignored?")}), 400},
		{"invalid ZIP", []conversionPart{{"workspace", "original.zip", []byte("invalid ZIP")}, {"edited", "edited.bin", f.bin}}, 400},
		{"modified workspace header", conversionFiles(f, corrupt), 400},
		{"too large workspace", []conversionPart{{"workspace", "large.zip", bytes.Repeat([]byte("x"), convert.MaxZIPSize+1)}, {"edited", "edited.bin", f.bin}}, 413},
		{"too large edited", conversionFiles(f, bytes.Repeat([]byte("x"), convert.MaxEditedSize+1)), 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := conversionPOST(t, a, "/api/convert/inspect", test.parts...)
			if w.Code != test.code || w.Header().Get("Content-Disposition") != "" {
				t.Fatalf("invalid upload: %d %v %s", w.Code, w.Header(), w.Body.String())
			}
		})
	}
	for _, test := range []struct {
		name string
		data []byte
		code int
	}{
		{"empty source", nil, 400},
		{"wrong source format", []byte("native ROM bytes do not make a Lambda tune"), 400},
		{"source too large", bytes.Repeat([]byte("x"), convert.MaxSourceSize+1), 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			w := conversionCall(t, a, "/api/convert/export", test.data, "application/octet-stream", nil)
			if w.Code != test.code || w.Header().Get("Content-Disposition") != "" {
				t.Fatalf("invalid export: %d %s", w.Code, w.Body.String())
			}
		})
	}
	for _, contentType := range []string{"application/json", "multipart/form-data", ""} {
		w := conversionCall(t, a, "/api/convert/inspect", []byte("broken"), contentType, nil)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid multipart %q: %d", contentType, w.Code)
		}
	}
}

func TestConverterRoutesKeepLocalPageGuard(t *testing.T) {
	a := newApp(t)
	for _, path := range []string{"/api/convert/export", "/api/convert/inspect", "/api/convert/import"} {
		for _, test := range []struct {
			name   string
			change func(*http.Request)
			code   int
		}{
			{"missing token", func(r *http.Request) { r.Header.Del("X-GC8-Token") }, 401},
			{"wrong token", func(r *http.Request) { r.Header.Set("X-GC8-Token", "wrong") }, 401},
			{"foreign origin", func(r *http.Request) { r.Header.Set("Origin", "https://elsewhere.invalid") }, 403},
			{"foreign host", func(r *http.Request) { r.Host = "elsewhere.invalid" }, 403},
			// As with the other POST-only APIs, GET falls through to the
			// static-file handler and finds no file. It cannot convert.
			{"GET cannot convert", func(r *http.Request) { r.Method = http.MethodGet }, 404},
		} {
			t.Run(path+"/"+test.name, func(t *testing.T) {
				w := conversionCall(t, a, path, nil, "application/octet-stream", test.change)
				if w.Code != test.code || w.Header().Get("Content-Disposition") != "" {
					t.Fatalf("converter guard: %d %v", w.Code, w.Header())
				}
			})
		}
	}
}

// The browser check uses only these invented fixtures. Nothing is written
// during the normal test run; the explicitly supplied directory is scratch.
func TestWriteConverterBrowserFixtures(t *testing.T) {
	dir := os.Getenv("GC8_WRITE_CONVERTER_FIXTURE_DIR")
	if dir == "" {
		t.Skip("GC8_WRITE_CONVERTER_FIXTURE_DIR names no directory")
	}
	a := newApp(t)
	f := exportedConverterFixture(t, a)
	edited, other := bytes.Clone(f.bin), bytes.Clone(f.bin)
	binary.BigEndian.PutUint32(edited[f.offset:f.offset+4], math.Float32bits(1.5))
	binary.BigEndian.PutUint32(other[f.offset:f.offset+4], math.Float32bits(1.75))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"source.tune": f.source, "workspace.zip": f.archive, "workspace.bin": f.bin,
		"edited.bin": edited, "edited-other.bin": other,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
