# AE481 editor-workspace converter

The Converter exports a projectLAMBDA `.tune` into an editor workspace, then
returns edits from that workspace to the original `.tune` format. It is for
calibration AE481, ROM id `1604680405`, with the existing F/G car ids supported
by gc8tune. It does not convert an arbitrary Subaru ROM into AE481.

The useful workflow is:

1. Export your own Lambda tune here.
2. Open the generated workspace binary with its generated XML definition in
   an external table editor.
3. Save an edited copy of that binary.
4. Preview every changed cell here, including rounding and static map findings.
5. Download a returned Lambda tune and its conversion report.
6. Open and save the returned tune in projectLAMBDA and compare what it saved
   with what the converter produced before considering any ECU operation.

**The intermediate binary is not an ECU ROM and must never be flashed.**
This feature does not create firmware, a full ECU backup, native calibration
addresses, native checksums, adapter support or a flashing implementation.

## Files and what each one means

| File | Purpose |
|---|---|
| `source.tune` | Exact original source bytes, including all metadata and maps |
| `workspace.bin` | Synthetic editor image holding engineering values as big-endian float32 |
| `romraider.xml` | RomRaider-style table definitions for that synthetic image |
| `ecuflash.xml` | EcuFlash-style table definitions for that synthetic image |
| `manifest.json` | Source identity and digest, workspace layout, map definitions and locks |
| README in the workspace | Instructions and the distinction between this workspace and a native ROM |

Keep the **original workspace ZIP unchanged**. Extract it into a new folder
and edit a copy of the binary. Return the original ZIP together with the
edited copy, not a ZIP repacked by the editor. The converter reconstructs the
expected workspace from the embedded source and this version's definitions;
editing its manifest or XML does not grant permission to change another cell.

Keep the application version with your workspace. A future converter version
with changed definitions can legitimately refuse an older workspace rather
than reinterpret its offsets. The source tune inside it remains usable for
making a fresh workspace with that future version.

## Through the gc8tune page

Start `gc8tune.exe` and choose **Converter**. You do not need to connect an
adapter or open the Live screen. These inputs are independent of the current
tune, reference, draft and logs on the other screens.

For the first external-editor trial, use the tested **RomRaider 1.2.0
DEC09 2026** release. Its loader, table model and save path were exercised
with these definitions. That release also fixes shared-address handling for
float cells and byte-order state leaking between loaded ROMs, which matter
for this workspace's float cells and shared axes. See the
[official release notes](https://github.com/RomRaider/RomRaider/releases/tag/1.2.0-DEC09-2026)
and [verification record](reviews/2026-12-10-converter/README.md). A full
Windows GUI run is a separate check.

### Export

Choose the Lambda `.tune` that you want to edit, then request the workspace
download. The source must be at most 4 MiB. Extract the ZIP into a dedicated
folder, retaining the unchanged ZIP for the return step.

Register the generated definition in the external editor and open
`workspace.bin`. Use the definition belonging to this particular ZIP. The
synthetic workspace identity deliberately differs from the ECU's native ROM
identity. Do not substitute an existing Subaru definition when recognition
fails.

In the tested RomRaider release the English menus are **Definitions →
Definition Manager ...**, then **Add ...** and **Save** in **Definition File
Manager**. Add the exported `romraider.xml`. Use **File → Open Image ...**
(or **Open Image(s) ...**) to open its `workspace.bin`. After editing, use
**Save Image As ...**; with an image selected, the menu may include that
image's filename in its label. Save an edited copy and retain the original.

The definitions use ordinary table entries and identity scaling. Values are
already in the engineering units stored by Lambda. This avoids inventing the
native integer representation or the ECU's storage addresses. Editable axes
that are maps in the source use the same workspace addresses wherever they
are referenced; they are not separate copies that can silently disagree.

The RomRaider XML is also the intended definition source for an external
editor that supports RomRaider definitions, including FastECU. The separate
EcuFlash XML uses that editor's definition dialect. Compatibility depends on
the editor version. Generating well-formed XML and checking its layout is
not proof that every released editor accepts it. The verification record
states which actual parser or application was exercised.

Save your edit as a new binary such as `edited.bin`. Keep its synthetic
header and exact length. Do not enable checksum correction, choose a native
flash method, or ask the editor to connect to the vehicle for this workflow.

### Inspect and return

Select the original ZIP and your edited binary on the Converter screen, then
preview the changes. The ZIP limit is 16 MiB. The edited file must have the
workspace's exact length of 1,048,833 bytes (1 MiB plus 257).

Read the cell changes and static findings. The table identifies each map,
row and column, its original value, the value requested in the binary, the
text that will be returned to Lambda, its units, whether it is an axis, and
whether it was rounded. The page labels rows and columns from 1; the JSON
report numbers them from 0. Filtering or paging the table does not omit any
change from the downloadable report.

The static findings use gc8tune's existing draft checks with the workspace's
source as both current tune and reference. They are not a drive-log analysis
and do not establish that a calibration suits the engine. They distinguish
findings already present in the source from findings introduced by the edit.

After reviewing, confirm the changes and findings on the page and download
the result. The server recomputes the review and requires its digest to match
the one displayed. Changing either input clears the preview and confirmation.

The result ZIP contains `converted.tune`, the JSON conversion review and
instructions. It does not replace a source file or change the open draft.
Your browser chooses where to save the download. Browser downloads are not
the same as the existing Review & write screen's server-side disk writer.

### Check the Lambda result

Open `converted.tune` in projectLAMBDA. Read its log window for unknown maps,
invalid values, defaults or other replacements. Save a copy under a new name.
Compare the saved map values with `converted.tune`, paying particular
attention to every map in the conversion report. Lambda can quantize or limit
values according to native encodings that this converter does not certify.

For an existing gc8tune draft, the Review & write screen's round-trip check
can check the Lambda-saved file against that draft. An external conversion
does not replace that draft automatically: do not compare against an
unrelated open draft. You can open the converted and Lambda-saved files as
current and reference to inspect their differences. Keep the actual tune
used for a recording associated with that recording when returning to log
analysis.

Once the file has been reviewed in the intended tuning workflow, Lambda is
still the application that would write it to the ECU. This converter does
not add an ECU operation to gc8tune.

## Command-line use

Build the small standalone command with Go 1.25 or newer:

```sh
go build -o gc8convert ./cmd/gc8convert
```

In PowerShell on Windows, use the supplied executable as follows:

```powershell
.\gc8convert.exe export -source ".\original.tune" -out ".\workspace.zip"
Expand-Archive -LiteralPath ".\workspace.zip" -DestinationPath ".\editor-workspace"

# Open editor-workspace\workspace.bin with its definition and save edited.bin.
.\gc8convert.exe inspect -workspace ".\workspace.zip" -edited ".\edited.bin" -out ".\review.json"

# Read review.json, including its findings and every changed cell, first.
$conversionReview = Get-Content -LiteralPath ".\review.json" -Raw | ConvertFrom-Json
.\gc8convert.exe import -workspace ".\workspace.zip" -edited ".\edited.bin" -out ".\returned.tune" -review-sha256 $conversionReview.reviewSHA256
```

`inspect` prints the JSON report if `-out` is omitted. `import` always writes
`<output>.conversion-review.json` beside the new tune. The optional
`-review-sha256` requires the exact earlier review; if the inputs changed,
import fails. It does not represent a judgment about the changes themselves.

The CLI refuses to replace any existing output or report. It stages each
output in the destination folder, flushes it, reads it back, checks the bytes,
and gives it its final name with an atomic hard link. A returned tune must
also re-parse. This needs a filesystem supporting hard links, such as a local
NTFS drive on Windows. On a filesystem without that capability, choose a local
output folder; the CLI does not fall back to an overwrite-prone rename.
If the review was published but publishing the tune fails, the error says
where the review remains and no unverified tune is published.

## Conversion rules

- No-edit return reproduces the entire original tune byte for byte.
- An edited value replaces only its original numeric token. Map order,
  dimensions, units, metadata, identity and other cells remain as received.
- Returned values use each original token's decimal precision. Requested and
  stored values are both reported. An edit that would disappear completely
  when rounded is refused.
- Native value steps are not silently applied. Existing map checks can warn
  about inferred steps; Lambda's handling still needs its own round-trip check.
- Unknown maps and maps with unsupported dimensions or units are locked.
  Security-related maps are preserved and locked. A map containing a
  non-finite sentinel is preserved and locked as a whole.
- When an otherwise supported map lacks a usable physical axis, the editor
  shows explicit ordinal positions and a warning. Fixed and ordinal axes
  cannot be changed on import. Stored editable axes must remain strictly
  ordered with distinct breakpoints; changed Boolean flags must be 0 or 1,
  and changed values must satisfy any explicit minimum or maximum in the
  existing definition.
- Immutable headers, padding and locked cells must remain unchanged. A raw
  ROM, truncated image, wrong workspace identity, non-finite edited value or
  mismatched source bundle is refused.
- ZIP entries are bounded and validated in memory. Duplicate names, unexpected
  entries and paths are refused; the converter never extracts supplied paths
  onto the filesystem.
- The built-in demonstration tune cannot be exported. Automated tests create
  their own synthetic fixtures; no vendor tune is committed to this repository.

The manifest names each locked map and its reason. It is more precise than a
claim that every table of every Lambda software version can be edited here.

## Reference maps and native ROMs

You can create separate workspaces for your stock tune and for compatible
Lambda revisions to inspect them in an external editor. Each source gets its
own definition and identity. RomRaider's comparison code matches table names,
so it does not inherently require the same ROM identity. Add both generated
definitions when opening separate source workspaces; a desktop comparison
session was not part of the headless verification. Other editors' native-ROM
comparison features may require the same identity and layout.

Maps from another Subaru calibration remain reference material. A similar
name, engine or file size does not establish that its units, axes, control
strategy, fueling conventions or native representation match AE481. This
converter does not resample or transplant an arbitrary internet tune.

Producing a native AE481 image requires a complete, identified ECU ROM and
validated native table mappings, encodings, byte order and checksum rules.
The Lambda JSON tune holds calibration values but does not contain all of
that firmware. The workspace deliberately supplies no substitute firmware
and no native flash metadata. Acquiring those missing inputs is a separate
project from this implemented file round trip. The [11 December evidence
review](reviews/2026-12-11-ae481-msi/README.md) records newly recovered native
metadata and external stock-reference validation. Those results do not change
this converter's accepted input, synthetic layout, preservation rules or
returned Lambda file format.

## External format references

- [RomRaider source](https://github.com/RomRaider/RomRaider)
- [FastECU source and supported ECU families](https://github.com/miikasyvanen/FastECU)
- [projectLAMBDA tuning guide](https://lambdatuning.com/support/guide/software/tuning.html)

These references explain the surrounding applications. The converter's
authoritative implementation is `internal/convert`, its independent tests,
the HTTP integration in `internal/server/convert.go`, and the standalone
command in `cmd/gc8convert`.
