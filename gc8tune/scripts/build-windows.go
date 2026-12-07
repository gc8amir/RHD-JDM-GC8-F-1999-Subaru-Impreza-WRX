//go:build ignore

// Run from gc8tune with: go run ./scripts/build-windows.go -out dist/windows
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type target struct {
	label, goarch string
	machine       uint16
}

var targets = []target{
	{"arm64", "arm64", pe.IMAGE_FILE_MACHINE_ARM64},
	{"x64", "amd64", pe.IMAGE_FILE_MACHINE_AMD64},
	{"x86", "386", pe.IMAGE_FILE_MACHINE_I386},
}

func main() {
	out := flag.String("out", filepath.Join("dist", "windows"), "new directory for ZIPs and SHA256SUMS")
	flag.Parse()
	if err := build(*out); err != nil {
		log.Fatal(err)
	}
}

func build(out string) error {
	// Publish the complete set together so a failed build cannot mix releases.
	out = filepath.Clean(out)
	if _, err := os.Lstat(out); err == nil {
		return fmt.Errorf("%s already exists; choose a new directory with -out", out)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".windows-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	var sums strings.Builder
	exe := filepath.Join(stage, "gc8tune.exe")
	for _, t := range targets {
		cmd := goCommand(t.goarch, "build", "-mod=readonly", "-buildvcs=false", "-trimpath",
			"-ldflags=-s -w", "-o", exe, "./cmd/gc8tune")
		cmd.Stdout = os.Stdout
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("building windows/%s: %w", t.goarch, err)
		}
		header, err := pe.Open(exe)
		if err != nil {
			return err
		}
		machine := header.Machine
		header.Close()
		if machine != t.machine {
			return fmt.Errorf("windows/%s: PE machine %#x, expected %#x", t.goarch, machine, t.machine)
		}
		archive, err := pack(exe, t.goarch)
		if err != nil {
			return err
		}
		name := "gc8tune-windows-" + t.label + ".zip"
		if err := os.WriteFile(filepath.Join(stage, name), archive, 0644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(archive), name)
	}
	if err := os.Remove(exe); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stage, "SHA256SUMS"), []byte(sums.String()), 0644); err != nil {
		return err
	}
	if err := os.Rename(stage, out); err != nil {
		return err
	}
	fmt.Println(sums.String() + "Saved in " + out)
	return nil
}

func goCommand(arch string, args ...string) *exec.Cmd {
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	cmd := exec.Command(filepath.Join(runtime.GOROOT(), "bin", name), args...)
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0",
		"GOAMD64=v1", "GOARM64=v8.0", "GO386=sse2", "GOFLAGS=", "GOEXPERIMENT=", "GOWORK=off", "GOTOOLCHAIN=local")
	return cmd
}

func pack(exe, arch string) ([]byte, error) {
	files := []struct{ name, path string }{
		{"gc8tune.exe", exe},
		{"licenses/Go.txt", filepath.Join(runtime.GOROOT(), "LICENSE")},
	}
	for _, module := range []string{"go.bug.st/serial", "golang.org/x/sys"} {
		dir, err := goCommand(arch, "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", module).Output()
		if err != nil {
			return nil, err
		}
		files = append(files, struct{ name, path string }{
			"licenses/" + filepath.Base(module) + ".txt", filepath.Join(strings.TrimSpace(string(dir)), "LICENSE")})
	}

	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for _, file := range files {
		content, err := os.ReadFile(file.path)
		if err != nil {
			return nil, err
		}
		// File timestamps on disk vary with checkout and module download time.
		entry, err := w.CreateHeader(&zip.FileHeader{Name: file.name, Method: zip.Deflate,
			Modified: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(content); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}
