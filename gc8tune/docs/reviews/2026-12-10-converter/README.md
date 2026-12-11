# Converter verification — 10 December 2026

The converter was checked independently through its public Go API and through
RomRaider's actual definition loader and editing model. This establishes an
offline editing path for the generated synthetic workspace. It does not make
the intermediate binary a native ECU ROM.

## What passed

The eight independent test groups in
[`internal/convert/independent_test.go`](../../../internal/convert/independent_test.go)
use invented fixture values. They cover exact source-byte preservation with no
edit; a single declared token change; original-token precision and exact flags;
serious review findings and hashes bound to the edited binary; locked and
non-finite values; shared, monotone axes; corrupt or mismatched packages and
identities; and independent XML decoding of the generated layout.

The additional Java probe used **RomRaider 1.2.0, 9 December 2026**. On the
invented fixture it successfully:

- Matched the source-specific synthetic identity and loaded all 10 editable
  tables without a faulty or dropped table.
- Decoded scalar, flag, vector and 3D values; checked dimensions, row-major
  orientation and the shared load/RPM axis addresses.
- Returned byte-identical binary data through `Rom.saveFile()` before editing.
- Changed one scalar through RomRaider's `DataCell.setRealValue()` and saved
  through `Rom.saveFile()`. Only that float32 cell's bytes changed.
- Reimported that edited binary through `gc8convert`. The returned `.tune`
  changed exactly one declared original token, at its original two-decimal
  precision. Every other source byte remained identical.

A separate private, read-only run loaded **177 of 177 editable tables** from the
stock-derived workspace. It made **5,583 engineering-value and axis-cell reads**
and compared their decoded values with their big-endian backing bytes. This
count includes repeated reads through shared axis references; it is not a count
of distinct source values. The no-edit save was byte-identical. No actual
calibration values or source files are included here.

## What the RomRaider check did and did not exercise

The host provided headless Java 21. RomRaider's default settings constructor
queries the screen size, and its save path creates an editor window solely to
show checksum status even when no checksum definition is present. Two small,
test-only guards were applied to source files from the pinned official commit:

1. In `Settings`, skip default window centering when Java is headless.
2. In `Rom.updateChecksum`, skip the status-panel notification when Java is
   headless. Keep its checksum iteration and return value unchanged.

The runner records the exact patches and verifies the original source hashes
before applying them. The loader, definition interpretation, table population,
float storage, cell edit and save logic were exercised; neither guard changes
their behavior. The downloaded classes and modified copies stay outside this
repository.

This is a **parser/model compatibility test**, not a complete desktop test.
Opening, graphing, menu interaction and saving in the full RomRaider GUI still
need desktop confirmation. EcuFlash XML was checked structurally, but no
EcuFlash runtime was exercised. Windows on ARM, projectLAMBDA acceptance of a
returned file, native ROM encoding, native checksums and hardware operations
were not tested by this probe.

## Exact upstream inputs

The tested upstream source commit is
[`275f5ef0e15236b062f9c0732350aedbb00746f4`](https://github.com/RomRaider/RomRaider/tree/275f5ef0e15236b062f9c0732350aedbb00746f4).
The release tag is
[`1.2.0-DEC09-2026`](https://github.com/RomRaider/RomRaider/releases/tag/1.2.0-DEC09-2026).
The release notes list fixes involving floating-point data at shared addresses
and memory-model byte order, both relevant to this workspace layout. The
verification claim is therefore tied to this build rather than an unspecified
older version.

Download these official inputs outside the repository:

- [Linux release ZIP](https://github.com/RomRaider/RomRaider/releases/download/1.2.0-DEC09-2026/RomRaider1.2.0DEC092026-linux.zip).
- [Settings.java](https://raw.githubusercontent.com/RomRaider/RomRaider/275f5ef0e15236b062f9c0732350aedbb00746f4/src/main/java/com/romraider/Settings.java).
- [Rom.java](https://raw.githubusercontent.com/RomRaider/RomRaider/275f5ef0e15236b062f9c0732350aedbb00746f4/src/main/java/com/romraider/maps/Rom.java).

These SHA-256 values identify the exact downloaded bytes used in the check:

| Input | SHA-256 |
| --- | --- |
| Release ZIP | `ba7f8b2cc036606637783e0c9e732ebd4980f6c2065af656398e0b5d820829ba` |
| RomRaider.jar | `e3f7deec8c24113b5807f68db942db94fb63eeff88146a1872dbe523957b6a75` |
| Settings.java | `569031a1b24ae3926cbdc722c10f9481323d9b1215e52c1cc2ed71cd522ca2ba` |
| Rom.java | `e7756e07b1dcea0735efac369a62fcf623171259981dec28b07e2eedff04a515` |

## Reproduce the check

Requirements are Python 3, the repository's supported Go toolchain, and Java 21
with the `jdk.compiler` module. The runner downloads nothing. Unpack the release
ZIP, place the two original Java source files in a separate directory, and run
the following from the `gc8tune` folder. Use a new output directory outside the
repository:

```sh
python3 docs/reviews/2026-12-10-converter/checks/run_romraider_probe.py \
  --app /absolute/path/to/extracted/RomRaider \
  --sources /absolute/path/to/pinned-java-source-files \
  --go /absolute/path/to/go \
  --out /absolute/path/to/new-probe-output
```

The runner creates its invented fixture, exports it with the current converter,
compiles the two headless guards, runs
[`RomRaiderConverterProbe.java`](checks/RomRaiderConverterProbe.java), imports
the resulting edited binary and independently checks exact source preservation
outside the one intended token. `evidence.json` records commands, outputs, pinned
input hashes and the applied patches. The fixture values are test data, not
recommended engine settings.

To add the private read-only check, supply `--workspace` with an unchanged
converter workspace ZIP. Its original binary is loaded and saved without edits;
the probe checks the manifest's editable-table count and binary decoding. Keep
that output outside the repository because it includes private source-derived
workspace content.

The Go-only independent suite needs no external editor installation:

```sh
go test ./internal/convert -run TestIndependent -count=1 -v
```

## Definition registration and comparison references

The tested release's English resources name the menu path **Definitions →
Definition Manager ...**. The dialog is **Definition File Manager**, with
**Add ...** and **Save** controls. Its file actions are **Open Image ...** /
**Open Image(s) ...** and **Save Image As ...**; with an image selected the save
label can include that filename. These names were checked in the official
[menu resources](https://github.com/RomRaider/RomRaider/blob/275f5ef0e15236b062f9c0732350aedbb00746f4/i18n/com/romraider/swing/ECUEditorMenuBar.properties)
and [definition-manager resources](https://github.com/RomRaider/RomRaider/blob/275f5ef0e15236b062f9c0732350aedbb00746f4/i18n/com/romraider/swing/DefinitionManager.properties),
not by an interactive GUI test.

Each exact `.tune` source produces its own synthetic workspace identity. Load
the matching generated definition for each image you want to compare. The
official
[`CompareImagesForm.compareTables`](https://github.com/RomRaider/RomRaider/blob/275f5ef0e15236b062f9c0732350aedbb00746f4/src/main/java/com/romraider/swing/CompareImagesForm.java)
matches tables by name, rather than requiring equal ROM IDs. This supports
comparison of separately loaded generated workspaces in principle. Full GUI
comparison was not exercised. The converter does not turn other native ROMs
into AE481 `.tune` sources or establish that their values suit this engine.
