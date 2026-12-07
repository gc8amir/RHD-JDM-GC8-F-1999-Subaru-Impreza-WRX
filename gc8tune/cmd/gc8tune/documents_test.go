package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDocumentsPathKeepsExistingHistory(t *testing.T) {
	redirected, original := t.TempDir(), t.TempDir()
	legacy := filepath.Join(original, "gc8tune")
	current := filepath.Join(redirected, "gc8tune")
	if got := defaultSubfolder(redirected, original, "gc8tune"); got != current {
		t.Fatalf("new user folder = %q, want %q", got, current)
	}
	if err := os.MkdirAll(legacy, 0755); err != nil {
		t.Fatal(err)
	}
	if got := defaultSubfolder(redirected, original, "gc8tune"); got != current {
		t.Fatalf("empty legacy folder selected %q", got)
	}
	if err := os.Mkdir(filepath.Join(legacy, "logs"), 0755); err != nil {
		t.Fatal(err)
	}
	if got := defaultSubfolder(redirected, original, "gc8tune"); got != legacy {
		t.Fatalf("upgrade selected %q, want existing history at %q", got, legacy)
	}
	vendor := filepath.Join("projectLAMBDA", "Data Logs")
	if got := defaultSubfolder(redirected, original, vendor); got != filepath.Join(redirected, vendor) {
		t.Fatalf("vendor log folder selected %q", got)
	}
}
