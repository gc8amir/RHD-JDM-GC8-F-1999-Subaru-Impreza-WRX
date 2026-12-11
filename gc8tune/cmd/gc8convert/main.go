// Command gc8convert creates non-flashable editor workspaces from AE481
// projectLAMBDA tune files and returns reviewed editor changes to that same
// source format. It has no hardware connection or native-ROM writer.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gc8tune/internal/convert"
	"gc8tune/internal/tune"
)

const version = "0.1.0"

const usage = `gc8convert — AE481 editor-workspace converter

  gc8convert export  -source original.tune -out workspace.zip
  gc8convert inspect -workspace workspace.zip -edited edited.bin [-out review.json]
  gc8convert import  -workspace workspace.zip -edited edited.bin -out returned.tune
                     [-review-sha256 HASH]
  gc8convert version

The ZIP contains an editor-only binary, RomRaider and EcuFlash definitions,
the exact original tune, and a manifest. Keep the ZIP unchanged. After editing
a COPY of workspace.bin in an external editor, inspect it and import it here.
Import also creates <output>.conversion-review.json. Existing files are never
replaced. Choose an output directory on a local filesystem supporting hard links.

workspace.bin is synthetic. Never flash it or use it as an ECU backup.
Native ROM images from other calibrations cannot be converted by this tool.
The returned .tune needs review and a projectLAMBDA open/save round-trip check.
`

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gc8convert:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		_, err := io.WriteString(out, usage)
		return err
	}
	switch args[0] {
	case "help", "-h", "--help":
		_, err := io.WriteString(out, usage)
		return err
	case "version", "-version", "--version":
		_, err := fmt.Fprintln(out, "gc8convert", version)
		return err
	case "export":
		return exportCommand(args[1:], out)
	case "inspect", "import":
		return returnCommand(args[0], args[1:], out)
	default:
		return fmt.Errorf("unknown command %q; run gc8convert help", args[0])
	}
}

func flags(name string, out io.Writer) *flag.FlagSet {
	f := flag.NewFlagSet(name, flag.ContinueOnError)
	f.SetOutput(out)
	return f
}

func exportCommand(args []string, out io.Writer) error {
	f := flags("export", out)
	source := f.String("source", "", "original AE481 projectLAMBDA .tune")
	dest := f.String("out", "", "new editor-workspace ZIP")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *source == "" || *dest == "" || f.NArg() != 0 {
		return errors.New("export requires -source and -out, with no positional arguments")
	}
	if !strings.EqualFold(filepath.Ext(*dest), ".zip") {
		return errors.New("export output must end in .zip")
	}
	data, err := readLimited(*source, convert.MaxSourceSize)
	if err != nil {
		return err
	}
	bundle, summary, err := convert.Export(data)
	if err != nil {
		return err
	}
	if err := writeNew(*dest, bundle, nil); err != nil {
		return err
	}
	fmt.Fprintln(out, "Created editor workspace:", *dest)
	fmt.Fprintln(out, "The intermediate binary is not flashable. Keep the original ZIP unchanged.")
	return printJSON(out, summary)
}

func returnCommand(command string, args []string, out io.Writer) error {
	f := flags(command, out)
	workspace := f.String("workspace", "", "original, unchanged editor-workspace ZIP")
	edited := f.String("edited", "", "edited copy of the workspace binary")
	dest := f.String("out", "", "new output file (JSON for inspect; .tune for import)")
	var expected *string
	if command == "import" {
		expected = f.String("review-sha256", "", "require the exact review hash from an earlier inspect")
	}
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *workspace == "" || *edited == "" || f.NArg() != 0 {
		return fmt.Errorf("%s requires -workspace and -edited, with no positional arguments", command)
	}
	if command == "import" && (*dest == "" || !strings.EqualFold(filepath.Ext(*dest), ".tune")) {
		return errors.New("import requires -out with a new .tune filename")
	}
	if command == "inspect" && *dest != "" && !strings.EqualFold(filepath.Ext(*dest), ".json") {
		return errors.New("inspect output must end in .json, or omit -out to print JSON")
	}
	bundle, err := readLimited(*workspace, convert.MaxZIPSize)
	if err != nil {
		return err
	}
	image, err := readLimited(*edited, convert.MaxEditedSize)
	if err != nil {
		return err
	}
	if command == "inspect" {
		review, err := convert.Inspect(bundle, image)
		if err != nil {
			return err
		}
		if *dest == "" {
			return printJSON(out, review)
		}
		data, err := jsonBytes(review)
		if err != nil {
			return err
		}
		if err := writeNew(*dest, data, nil); err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, "Created complete conversion review:", *dest)
		return err
	}
	converted, review, err := convert.Import(bundle, image)
	if err != nil {
		return err
	}
	if *expected != "" && *expected != review.ReviewSHA256 {
		return errors.New("review SHA-256 does not match these inputs; inspect them again before importing")
	}
	reportPath := *dest + ".conversion-review.json"
	// Check both names before publishing either. writeNew checks again when
	// it publishes, so a file appearing during conversion is not overwritten.
	for _, p := range []string{*dest, reportPath} {
		if err := requireAbsent(p); err != nil {
			return err
		}
	}
	report, err := jsonBytes(review)
	if err != nil {
		return err
	}
	if err := writeNew(reportPath, report, nil); err != nil {
		return err
	}
	if err := writeNew(*dest, converted, func(back []byte) error {
		_, err := tune.Parse(back)
		return err
	}); err != nil {
		return fmt.Errorf("no returned tune was published: %w; the review remains at %s", err, reportPath)
	}
	fmt.Fprintf(out, "Created %s with %d changed cells.\n", *dest, len(review.Changes))
	fmt.Fprintln(out, "Review:", reportPath)
	fmt.Fprintln(out, "Output SHA-256:", review.OutputSHA256)
	fmt.Fprintln(out, "Review the findings and check the file after opening and saving it in projectLAMBDA. No ECU operation was performed.")
	return nil
}

func jsonBytes(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func printJSON(out io.Writer, v any) error {
	b, err := jsonBytes(v)
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return err
}

func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s exceeds the %d-byte limit", path, limit)
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s exceeds the %d-byte limit", path, limit)
	}
	return b, nil
}

func requireAbsent(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists; choose a new name", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// readBack is replaceable by tests to exercise a failed disk read-back.
var readBack = os.ReadFile

// writeNew stages on the destination filesystem, flushes and verifies the
// bytes, then publishes atomically without replacing an existing file.
// There is deliberately no check-then-rename fallback: it could overwrite a
// file created between the check and rename on Unix. Unsupported filesystems
// fail with instructions instead of weakening the promise.
func writeNew(path string, data []byte, validate func([]byte) error) error {
	if err := requireAbsent(path); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "gc8convert-*.part")
	if err != nil {
		return err
	}
	part := f.Name()
	defer os.Remove(part)
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	back, err := readBack(part)
	if err != nil {
		return fmt.Errorf("staged output could not be read back: %w", err)
	}
	if !bytes.Equal(back, data) {
		return errors.New("staged output differs from the intended bytes; no output was published")
	}
	if validate != nil {
		if err := validate(back); err != nil {
			return fmt.Errorf("staged output failed validation: %w", err)
		}
	}
	if err := os.Link(part, path); err != nil {
		if os.IsExist(err) {
			return fmt.Errorf("%s already exists; choose a new name", path)
		}
		return fmt.Errorf("cannot publish without overwriting: %w; choose a local output folder that supports hard links (for example NTFS on Windows)", err)
	}
	return nil
}
