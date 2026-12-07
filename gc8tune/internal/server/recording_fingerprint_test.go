package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

const fingerprintURL = "/api/live/history/sha256?name="

func checkHistoryFingerprint(t *testing.T, a *app, name string, size int64, digest string) {
	t.Helper()
	var got struct {
		Name   string
		Bytes  int64
		SHA256 string
	}
	a.must("GET", fingerprintURL+url.QueryEscape(name), nil, &got)
	if got.Name != name || got.Bytes != size || got.SHA256 != digest {
		t.Fatalf("got %+v, want %s (%d bytes, SHA-256 %s)", got, name, size, digest)
	}
}

func TestRecordingFingerprintUsesExactBytesAfterRestart(t *testing.T) {
	root := t.TempDir()
	open := func() *app { return newAppWith(t, func(cfg *Config) { cfg.DataDir = root }) }
	a := open()
	dir := filepath.Join(root, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_20261203-045501-recovered-2.csv"
	path := filepath.Join(dir, name)
	source := []byte("\xef\xbb\xbfTime (s),RPM\r\n0,1500\r\n\xff\x00")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(app *app) {
		t.Helper()
		checkHistoryFingerprint(t, app, name, int64(len(source)), fmt.Sprintf("%x", sha256.Sum256(source)))
	}
	verify(a)
	a.sv.Close()
	b := open()
	verify(b)

	// A same-length replacement with its timestamp preserved must get a new digest.
	source[len(source)-1] = 1
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	verify(b)
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, source) {
		t.Fatalf("recording changed during fingerprinting: read error %v", err)
	}
}

func TestRecordingFingerprintIncludesTailBeyondImportLimit(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_20261203-045501-interrupted.csv"
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	// The reference digest is for 128 MiB of zero bytes followed by ASCII "tail".
	// Seek to the tail so creating the fixture needs only one data block on sparse filesystems.
	const offset = 128 << 20
	if _, err := f.WriteAt([]byte("tail"), offset); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	checkHistoryFingerprint(t, a, name, offset+4, "851ebd68d7e72d288373aa2bb7c3627449b0880ba337ecefd3c5e21a80fc2917")
}

func TestRecordingFingerprintAcceptsOnlySavedRecordings(t *testing.T) {
	a := newApp(t)
	const name = "live_20261203-045501.csv"
	resp, err := a.ts.Client().Get(a.ts.URL + fingerprintURL + name)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request returned HTTP %d", resp.StatusCode)
	}
	if got := a.call("GET", fingerprintURL+name, nil, nil); got != http.StatusNotFound {
		t.Fatalf("missing file returned HTTP %d", got)
	}
	for _, invalid := range []string{"", "owner.csv", name + ".part", "../" + name} {
		if got := a.call("GET", fingerprintURL+url.QueryEscape(invalid), nil, nil); got != http.StatusBadRequest {
			t.Errorf("invalid history selection %q returned HTTP %d", invalid, got)
		}
	}

	t.Run("linked file", func(t *testing.T) {
		dir := filepath.Join(a.sv.cfg.DataDir, "logs")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(other, []byte("different file"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, filepath.Join(dir, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if got := a.call("GET", fingerprintURL+name, nil, nil); got != http.StatusNotFound {
			t.Fatalf("linked file returned HTTP %d", got)
		}
	})
}

// Invoke a test action at the second cancellation check. This can interrupt a
// real file read at a reproducible point without sleeps or a production hook.
type fingerprintReadContext struct {
	context.Context
	checks int
	action func()
}

func (c *fingerprintReadContext) Err() error {
	c.checks++
	if c.checks == 2 {
		c.action()
	}
	return c.Context.Err()
}

func TestRecordingFingerprintRejectsInterruptedReads(t *testing.T) {
	a := newApp(t)
	dir := filepath.Join(a.sv.cfg.DataDir, "logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "live_20261203-045501.csv"
	path := filepath.Join(dir, name)
	source := bytes.Repeat([]byte("synthetic sample row\r\n"), 16_384)
	for _, tc := range []struct {
		name   string
		status int
	}{{"canceled", 408}, {"shortened", 409}, {"grew", 409}, {"range header", 200}} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, source, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			probe := &fingerprintReadContext{Context: ctx, action: func() {
				switch tc.name {
				case "canceled":
					cancel()
				case "shortened":
					if err := os.Truncate(path, 0); err != nil {
						t.Fatal(err)
					}
				case "grew":
					if err := os.Truncate(path, int64(len(source)+1)); err != nil {
						t.Fatal(err)
					}
				}
			}}
			req := httptest.NewRequestWithContext(probe, "GET", a.ts.URL+fingerprintURL+name, nil)
			req.Header.Set("X-GC8-Token", "test-token")
			if tc.name == "range header" {
				req.Header.Set("Range", "bytes=-4")
			}
			w := httptest.NewRecorder()
			a.sv.Handler().ServeHTTP(w, req)
			if probe.checks < 2 || w.Code != tc.status {
				t.Fatalf("after %d cancellation checks got HTTP %d, want %d: %s", probe.checks, w.Code, tc.status, w.Body)
			}
			var result struct{ SHA256 string }
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if tc.status == http.StatusOK {
				if result.SHA256 != fmt.Sprintf("%x", sha256.Sum256(source)) {
					t.Fatal("Range header truncated the fingerprint")
				}
			} else if result.SHA256 != "" {
				t.Fatal("returned a digest for an interrupted read")
			}
		})
	}
}
