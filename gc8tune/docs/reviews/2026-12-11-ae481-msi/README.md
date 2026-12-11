# AE481 MSI and native-definition rescan — 11 December 2026

**WIP review for Codex and Claude.** The synthetic editor converter remains
useful. The new native-definition evidence changes the research backlog and
some documentation, but does not establish a native-ROM export or a new ECU
programming route.

## Exact scope

Reviewed public main `8825e39d837095c5cb18ee49c490022d11ddb220` and converter
draft head `135c12068b2fc9ddfe0dc0be2475c6bba550cb35`. The associated
[draft PR is #3](https://github.com/gc8amir/RHD-JDM-GC8-F-1999-Subaru-Impreza-WRX/pull/3).
The source comparison covers the converter, shared AE481 map definitions,
their descriptions and the current capability/handoff documents. This is a
targeted review against newly recovered evidence, not a fresh proof of every
application path or a physical vehicle test.

The review follows `AGENTS.md` and the read/test-only scope in `AUDIT.md`.
Implementation and calibration behavior are unchanged. This commit adds
independently authored evidence summaries and updates documentation. Vendor
resources, native XML derived from them, calibration values, ROMs, installers
and executables remain outside the repository.

## What became known

Static inspection of projectLAMBDA beta **1.7.3.6** recovered the relevant
AE481 data resources. It did not fully decompile the packed application or
establish the entire runtime control algorithm. The target remains the
owner's 1999 GC8F48D, calibration **AE481**, ECU ID **1604680405**, system ID
**A1100D**. Related calibration labels are not interchangeable ROM identities.

| Quantity | Meaning |
|---|---|
| 183 | Existing project engineering-definition entries |
| 188 | Recovered native declarations: 170 non-axis entries and 18 axes |
| 130 | Declarations included in the external native conversion: 116 controls and 14 axes |
| 149 | Visible native editor entries after 17 source grids are split into 50 row curves |
| 58 | Deferred native declarations, including 32 masked fields |
| 177 | Editable synthetic stock-derived tables in the earlier RomRaider probe; a different representation |

All shared engineering units and compared fixed numeric axes agreed in the
183-entry project-definition cross-check. The two shape differences were the
known PE-delay four/five-cell conflict and inherited launch-speed geometry.
The existing scalar launch-speed shape agrees with the owner's original
export. A wholesale replacement of the project's engineering definitions
would discard that distinction.

The external native conversion passed a harness built from the public
[FastECU source at 355d614](https://github.com/miikasyvanen/FastECU/tree/355d614d99e1563cc312eed93db2511331611a64):
149 entries accepted by both normalizers, 4,425 unique stored values checked,
and 990,463 finite raw-pattern round trips. A separate exact-rational check
verified the selected native values and their inverse encodings. These are
recorded external results, not tests rerun by this repository's CI.

Full native GUI/save behavior, stock RomRaider/EcuFlash application acceptance
of that XML, current tuned or patched-image layout and physical ECU operation
remain unverified. The stock reference is not a current readback of the car.

## Findings and next changes

### 1. Keep native research separate from the synthetic converter

**Confirmed architecture decision; no new preservation failure demonstrated.**

`internal/convert` deliberately creates a non-native interchange image with
its own identity and checks. It preserves original JSON tokens for unchanged
cells and imports only reviewed declared edits. The new native evidence
does not change that contract.

Retain the existing locks for unsupported shapes and newer entries. Recovery
of an address or format descriptor is not a complete interpretation or
validation of the field. Native exclusions for MAF decoding, masks and other
unresolved encodings also do not automatically invalidate the existing
engineering-value interchange for those maps.

### 2. Correct PE delay's inherited display label

**Confirmed metadata wording issue; implementation change pending.**

At the reviewed head, `internal/defs/ae481.json` uses the shared `band4`
descriptor named “Engine speed band” for `pe_delay`. The available evidence
supports named delay/runtime bands, not an RPM axis for that table. The same
alias also serves a deceleration-fuel-cut table, so renaming it globally
would change an unrelated display.

The next implementation should give PE delay its own neutral band descriptor,
retain the supported four-cell export shape, and test both resulting labels.
Do not infer a new axis, time unit or fifth calibration value from the label
correction. These descriptions also reach generated external-editor XML.

### 3. Qualify the initial PE target's long-term-trim claim

**Confirmed contradiction in existing project documentation; change pending.**

The `pe_initial` description in `internal/defs/ae481.json` states that
long-term learning still applies in power mode. `docs/safety-and-limits.md`
explicitly treats that behavior as unknown and bounds both possibilities in
analysis. `internal/convert/xml.go` exports the map description.

Replace the assertion with qualified wording in the next metadata change,
and verify the generated XML retains that qualification. Recovering static
metadata and scaling does not settle dynamic trim application.

### 4. Preserve untouched native bytes in any future native editor

**Established future implementation requirement.**

The external exact-rational audit found 245 changed or out-of-range inverse
encodings when rounded export strings were treated as native truth under
nearest-even rounding. Of these, 229 did not depend on half-way tie policy.
The complete native image must therefore not be rebuilt from rounded display
strings. A future editor needs original-byte preservation, explicit edited
cells, bounds checks and complete before/after verification.

This finding does not show that projectLAMBDA corrupts a save or that the
synthetic converter is wrong. Its current source-token preservation remains
appropriate.

### 5. Keep three different capabilities distinct

**Documentation updated in this review.**

Definition parsing, a full native file round trip and physical ECU programming
are separate capabilities. A successful parser/codec test establishes only
the tested part of the first two. FastECU's
[newer desktop read/write documentation](https://www.fastecu.fi/docs/connecting/reading-and-writing-roms)
does not record real-ECU programming verification for Unisia JECS and keeps
those writes unavailable in Normal mode. That application must also be kept
distinct from the public Qt/C++ source used in the harness.

No Project Lambda Bluetooth interoperability with FastECU/RomRaider was
established. A supported cable, protocol family, Windows build or matching
XML ID alone does not complete that evidence.

## Documentation changed now

- Converter handoff: recovery of newer metadata is recorded; remaining
  interpretation, geometry and application checks are explicit.
- Capabilities: the blanket all-file-functions claim is narrowed to supported
  workflows; external native research is acknowledged without adding an app
  capability.
- Converter guide: links this dated native research checkpoint.
- Historical vendor software review: receives a dated addendum. Its older
  beta 1.7.2.1 signature/scanner observations are not transferred to 1.7.3.6.

## Evidence and reproduction

[evidence.json](evidence.json) contains independently authored counts,
identity and artifact hashes, validation scope and external primary-source
links. Ask the owner for the named external package when repeating the
native-reference work. The public repository does not contain the required
vendor inputs and cannot honestly claim to repeat that full validation by
itself.

Current source checks are recorded in [validation.json](validation.json).
The ordinary Go suite and vet passed with Go 1.25.14; gofmt reported no files.
No runtime source changed after that check. This does not substitute for the
remaining external editor and physical acceptance work in the handoff.

The next coding pass should implement the two metadata corrections with
regression tests, then address broader logging semantics in the appropriate
application review. Continue to keep #3 as WIP while the application checks
remain open.
