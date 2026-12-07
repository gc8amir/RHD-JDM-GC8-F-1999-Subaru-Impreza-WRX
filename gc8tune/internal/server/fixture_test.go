package server

import (
	"os"
	"testing"
)

// The checks that are made in a browser (docs/reviews/2026-12-06-chatgpt/checks)
// need a tune that is not the demonstration, because the demonstration is
// never written as a draft. This writes the made-up tune the tests work with
// to the file named in GC8_WRITE_PLAIN_TUNE, and does nothing without it:
//
//	GC8_WRITE_PLAIN_TUNE=/tmp/plain.tune go test ./internal/server -run TestWritePlainTune
func TestWritePlainTune(t *testing.T) {
	path := os.Getenv("GC8_WRITE_PLAIN_TUNE")
	if path == "" {
		t.Skip("GC8_WRITE_PLAIN_TUNE names no file")
	}
	if err := os.WriteFile(path, plainTune(), 0o644); err != nil {
		t.Fatal(err)
	}
}
