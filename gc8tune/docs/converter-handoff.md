# Work in progress: AE481 converter review handoff

Status: **WIP, for later review by Codex and Claude.** The owner authorized
publishing the feature branch on 11 December 2026. Keep the pull request in
draft while the acceptance checks below remain open.

The packaged implementation was prepared in local commit
`e64162cb29908291284f73fc1e5b51ecee032a46`, based on
`8825e39d837095c5cb18ee49c490022d11ddb220`. Its source is included in this
feature branch. This handoff adds documentation only; the packaged gc8tune
0.2.0 / gc8convert 0.1.0 executables correspond to that implementation.

## Read first

- `AGENTS.md` and `AUDIT.md` in the gc8tune folder.
- [Converter guide](converter.md).
- [Independent verification and RomRaider probe](reviews/2026-12-10-converter/README.md).
- [11 December AE481 MSI and native-definition rescan](reviews/2026-12-11-ae481-msi/README.md). This updates the research state; the synthetic converter's behavior is unchanged.
- The converter section in [safety and limits](safety-and-limits.md).

## What exists

The current feature is an offline editor round trip:

1. Export a supported AE481 Lambda `.tune` to a synthetic editor image with
   generated RomRaider and EcuFlash definitions, the exact source, and a manifest.
2. Inspect an externally edited image against its unchanged original bundle.
3. Return only declared numeric-token edits to a new Lambda `.tune`, together
   with exact cell differences and existing static map findings.

The UI is a separate Converter screen. The CLI is `cmd/gc8convert`. Source
preservation, content-bound review, conservative locks and bounded inputs are
implemented. An unchanged return is byte-identical. The intermediate binary
is explicitly synthetic and must never be flashed. No native AE481 ROM
converter, checksum implementation or hardware programming path was added.

## Evidence already obtained

- `gofmt -l .`, `git diff --check`, `go vet ./...`, and
  `go test ./... -count=1` passed at the implementation commit.
- A private check of 32 distinct actual AE481 tunes returned every unchanged
  source byte-identically; repeated inspections produced identical reviews.
- The actual UI modules and local API passed 14 lifecycle checks with DOM
  doubles, including input changes, confirmation reset and stale responses.
- Official RomRaider 1.2.0 DEC09 loader/model code accepted all 177 editable
  stock-derived tables and passed no-edit save plus a synthetic one-cell
  edit/save/import test. Two display-only headless guards were documented.
- Windows ARM64 and x64 application and CLI builds compiled. No Windows
  execution or physical adapter/ECU operation was performed.

Private tunes, generated workspaces and upstream application binaries are
not committed. Reproducible tests use invented fixture values.

## Review and acceptance work

- [ ] Review `internal/convert`, `cmd/gc8convert`, and the new server/UI paths
  against the exact preservation and review-binding promises. Keep every
  concrete defect accompanied by a failing regression test.
- [ ] Run the real-browser workflow in
  `internal/server/checks/converter.cjs`. It was not completed here because
  the browser runtime was unavailable; DOM tests are not rendering tests.
- [ ] Test the Windows ARM64 build on the owner's Surface Pro X and the x64
  build on an x64 Windows machine. Include new-file publication on NTFS.
- [ ] Perform the full RomRaider desktop open/save round trip with the
  generated definition. Begin with an unchanged save; confirm all intended
  table names, dimensions, orientation and shared-axis behavior.
- [ ] Verify generated-definition acceptance in FastECU and EcuFlash. Their
  runtimes were not tested. Do not promote structural XML tests into a claim
  that either program accepts or can flash the workspace.
- [ ] Open and save a returned file in projectLAMBDA, then compare every map
  with the converter output. Record rounding, rejection or replacement.
- [ ] Complete validation of the later AE481 definitions before unlocking
  them. Their metadata has now been recovered externally from beta 1.7.3.6;
  the five newer entries still lack the necessary original-export comparison,
  and the 1x5 `pe_delay` variant still conflicts with the supported 1x4 export.
  Preserve them unchanged meanwhile. See the dated rescan for the exact scope.
- [ ] Keep native-image work separate. An external stock reference and a
  validated subset of native mappings now exist, but current patched-image
  identity, complete coverage, native GUI/save behavior and programming have
  not been established. Neither the 149-entry native research XML nor adapter
  compatibility converts this synthetic workspace into a native ROM.

The existing project rules prohibit ECU writes. A new hardware interface or
future programming feature needs its own scope and review; it must not be
introduced as a side effect of file conversion.

## Useful entry points

| Area | Files |
|---|---|
| Conversion and XML | `internal/convert/convert.go`, `xml.go`, `types.go` |
| Core tests | `internal/convert/convert_test.go`, `independent_test.go` |
| CLI and disk publication | `cmd/gc8convert/main.go`, `main_test.go` |
| Local API | `internal/server/convert.go`, `convert_test.go` |
| Page behavior | `internal/server/web/js/views/convert.js` |
| UI checks | `internal/server/checks/converter.cjs`, `converter-state.cjs` |
| External parser/model probe | `docs/reviews/2026-12-10-converter/checks/` |

Review reports should distinguish confirmed file-format behavior, behavior
observed in an actual external application, and untested hardware/native-ROM
assumptions. A successful conversion is not a calibration suitability judgment.

## 11 December research checkpoint

The external native-definition work accepted 149 visible entries in a pinned
FastECU C++ normalization/codec harness. That is a different definition from
the 177-table synthetic workspace tested with RomRaider above. The FastECU and
EcuFlash acceptance checkbox for this converter therefore remains open.

The rescan records two current map-description issues for the next coding
pass: PE delay inherits an unsupported engine-speed band label, and the
initial PE-target description asserts long-term-trim behavior that the
analysis documents explicitly leave unresolved. No runtime map definitions
or tuning behavior were changed during this review.
