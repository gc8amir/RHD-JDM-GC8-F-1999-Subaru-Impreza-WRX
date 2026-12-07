// Command gc8tune starts the tuning workbench for the AE481 (1999 JDM
// Impreza WRX, EJ207) calibration and opens it in the default browser.
//
// The program is a small web server that only this computer can reach. It
// reads tune files and logs, suggests and previews changes, and writes draft
// tune files. It reads live data from the ECU and never writes to it.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"gc8tune/internal/server"
)

func main() {
	home, _ := os.UserHomeDir()
	oldDocs := filepath.Join(home, "Documents")
	docs := documentsFolder(oldDocs)
	var (
		continuousPort = flag.String("continuous-port", "", "exact serial port for a parked continuous-read test with BREAK, also requires opt-in on the Live page")
		addr           = flag.String("addr", "127.0.0.1:0", "address to listen on; must be a loopback address (port 0 picks a free port)")
		dataDir        = flag.String("data", defaultSubfolder(docs, oldDocs, "gc8tune"), "folder for draft tunes and recorded logs")
		watchDir       = flag.String("logs", defaultSubfolder(docs, oldDocs, filepath.Join("projectLAMBDA", "Data Logs")), "folder to look for projectLAMBDA data logs in")
		noBrowser      = flag.Bool("no-browser", false, "do not open the browser; print the address instead")
		token          = flag.String("token", "", "access token for the page (generated when empty)")
		version        = flag.Bool("version", false, "print the version and exit")
		webDir         = flag.String("web", "", "serve the page from this folder instead of the built-in copy (for working on the page itself)")
	)
	flag.Parse()
	if *version {
		fmt.Println("gc8tune", server.Version)
		return
	}
	if err := run(*addr, *dataDir, *watchDir, *token, *webDir, *noBrowser, *continuousPort); err != nil {
		fmt.Fprintln(os.Stderr, "gc8tune:", err)
		if runtime.GOOS == "windows" {
			fmt.Fprintln(os.Stderr, "Press Enter to close.")
			fmt.Scanln()
		}
		os.Exit(1)
	}
}

// Earlier versions used a literal Documents directory even if Windows had
// redirected it. Continue to use an existing collection in that location.
func defaultSubfolder(docs, oldDocs, subfolder string) string {
	current := filepath.Join(docs, subfolder)
	legacy := filepath.Join(oldDocs, subfolder)
	if current == legacy {
		return current
	}
	f, err := os.Open(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return current
	}
	if err != nil {
		return legacy // surface a permissions failure at the existing location
	}
	defer f.Close()
	if _, err := f.ReadDir(1); errors.Is(err, io.EOF) {
		return current
	}
	return legacy
}

func run(addr, dataDir, watchDir, token, webDir string, noBrowser bool, continuousPort string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("bad address %q: %w", addr, err)
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("this program only listens on the loopback address (127.0.0.1); it is not meant to be reached from other machines")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("cannot create the data folder: %w", err)
	}
	sv, err := server.New(server.Config{ContinuousPort: continuousPort, DataDir: dataDir, WatchDir: watchDir, Token: token, WebDir: webDir})
	if err != nil {
		return err
	}
	defer sv.Close()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://%s/?t=%s", ln.Addr().String(), sv.Token())
	srv := &http.Server{Handler: sv.Handler(), ReadHeaderTimeout: 10 * time.Second}

	fmt.Println("gc8tune", server.Version, "- AE481 / EJ207 tuning workbench")
	fmt.Println()
	fmt.Println("Open this address in a browser on this computer:")
	fmt.Println("  " + url)
	fmt.Println()
	fmt.Println("Drafts and recorded logs are saved in:", dataDir)
	fmt.Println("Leave this window open while you work. Close it (or press Ctrl+C) to quit.")
	fmt.Println("A draft that has not been written to a file is gone when the program ends.")
	if !noBrowser {
		if err := openBrowser(url); err != nil {
			fmt.Println("(The browser could not be opened automatically:", err.Error()+")")
		}
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	// Ctrl+C, and on Windows also closing the console window, logging off
	// and shutting down, which arrive as a termination signal with a few
	// seconds to finish in. Closing the link saves a recording that is
	// still running.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errc:
		return err
	case <-sig:
	}
	sv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	srv.Shutdown(ctx)
	return nil
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}
