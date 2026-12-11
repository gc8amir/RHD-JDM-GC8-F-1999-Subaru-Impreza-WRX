package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T) (string, []byte) {
	t.Helper()
	// Made-up test values only, not copied from an ECU or vendor tune.
	data, err := json.MarshalIndent(map[string]any{
		".cal_id": "AE481", ".rom_id": "1604680405", ".car_id": "subaru_gc8f_wrx",
		".version": "test", ".meta": map[string]any{"Comments": "CLI fixture", "unknown": "keep this"},
		"maps": []any{map[string]any{"id": "maf_bias", "units": "g/s", "data": []string{"1.25"}}},
	}, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "input.tune")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p, data
}

func cliWorkspace(t *testing.T) (source, bundle, edited string, original []byte) {
	t.Helper()
	source, original = writeFixture(t)
	dir := t.TempDir()
	bundle = filepath.Join(dir, "workspace.zip")
	if err := run([]string{"export", "-source", source, "-out", bundle}, io.Discard); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		if f.Name != "workspace.bin" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		edited = filepath.Join(dir, "edited.bin")
		if err := os.WriteFile(edited, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if edited == "" {
		t.Fatal("export did not contain workspace.bin")
	}
	return
}

func TestCLIUnchangedRoundTripAndReviewBinding(t *testing.T) {
	source, bundle, edited, original := cliWorkspace(t)
	var review bytes.Buffer
	if err := run([]string{"inspect", "-workspace", bundle, "-edited", edited}, &review); err != nil {
		t.Fatal(err)
	}
	var fields struct {
		ReviewSHA256 string `json:"reviewSHA256"`
		Changes      []any  `json:"changes"`
	}
	if err := json.Unmarshal(review.Bytes(), &fields); err != nil {
		t.Fatalf("inspect did not produce JSON: %v", err)
	}
	if len(fields.ReviewSHA256) != 64 || len(fields.Changes) != 0 {
		t.Fatal("unchanged inspection did not identify an empty, hashed review")
	}
	out := filepath.Join(t.TempDir(), "returned.tune")
	args := []string{"import", "-workspace", bundle, "-edited", edited, "-out", out, "-review-sha256"}
	if err := run(append(args, strings.Repeat("0", 64)), io.Discard); err == nil {
		t.Fatal("import accepted a different preview hash")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("wrong review hash still published an output")
	}
	if err := run(append(args, fields.ReviewSHA256), io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{source, out} {
		back, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(back, original) {
			t.Fatalf("%s is not byte-identical to the original: %v", p, err)
		}
	}
	report, err := os.ReadFile(out + ".conversion-review.json")
	if err != nil || !bytes.Equal(report, review.Bytes()) {
		t.Fatalf("saved review differs from inspected review: %v", err)
	}
	if err := run(append(args, fields.ReviewSHA256), io.Discard); err == nil {
		t.Fatal("import overwrote an existing output")
	}
}

func TestCLIExistingReportDoesNotPublishTune(t *testing.T) {
	_, bundle, edited, _ := cliWorkspace(t)
	out := filepath.Join(t.TempDir(), "returned.tune")
	report := out + ".conversion-review.json"
	if err := os.WriteFile(report, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"import", "-workspace", bundle, "-edited", edited, "-out", out}, io.Discard)
	if err == nil {
		t.Fatal("existing report was not refused")
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatal("returned tune was published despite report collision")
	}
	if b, _ := os.ReadFile(report); string(b) != "keep" {
		t.Fatal("existing report changed")
	}
}

func TestWriteNewChecksBeforePublishing(t *testing.T) {
	for _, mode := range []string{"read-error", "different-bytes", "invalid", "target-appears"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "returned.tune")
			oldRead := readBack
			t.Cleanup(func() { readBack = oldRead })
			readBack = func(p string) ([]byte, error) {
				if _, err := os.Lstat(dest); !os.IsNotExist(err) {
					t.Fatal("final .tune existed before read-back")
				}
				switch mode {
				case "read-error":
					return nil, errors.New("simulated read error")
				case "different-bytes":
					return []byte("different"), nil
				default:
					return oldRead(p)
				}
			}
			err := writeNew(dest, []byte("intended"), func([]byte) error {
				if mode == "target-appears" {
					return os.WriteFile(dest, []byte("other writer"), 0o600)
				}
				return errors.New("simulated validation failure")
			})
			if err == nil {
				t.Fatal("failed check or racing destination was not refused")
			}
			back, err := os.ReadFile(dest)
			if mode == "target-appears" {
				if err != nil || string(back) != "other writer" {
					t.Fatal("racing destination was overwritten")
				}
			} else if !os.IsNotExist(err) {
				t.Fatal("unverified output was left with a .tune name")
			}
			parts, _ := filepath.Glob(filepath.Join(dir, "*.part"))
			if len(parts) != 0 {
				t.Fatal("failed write left a staging file")
			}
		})
	}
}

func TestCLIRejectsInvalidArgumentsAndOversizedFile(t *testing.T) {
	for _, args := range [][]string{
		{"flash"}, {"export"}, {"export", "-source", "a", "-out", "a.bin"},
		{"import", "-workspace", "a", "-edited", "b", "-out", "a.bin"},
		{"inspect", "-workspace", "a", "-edited", "b", "-out", "a.tune"},
	} {
		if err := run(args, io.Discard); err == nil {
			t.Fatalf("accepted invalid arguments %v", args)
		}
	}
	p := filepath.Join(t.TempDir(), "large")
	if err := os.WriteFile(p, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readLimited(p, 4); err == nil {
		t.Fatal("oversized input was not refused")
	}
	if _, err := readLimited(filepath.Dir(p), 100); err == nil {
		t.Fatal("directory input was not refused")
	}
}
