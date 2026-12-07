# Audit brief

For a reviewer from outside (a person, or a coding agent such as Codex) who is
asked to audit this program. It says what the program promises, where each
promise lives in the code and the tests, what earlier reviews found, what has
not been verified, and how a finding should be reported.

Everything here is about the folder `gc8tune` of this repository. The rest of
the repository is the owner's notes on the car and is not part of the audit.

## What is being audited

gc8tune is a tuning workbench for one car: a 1999 JDM Subaru Impreza WRX (GC8,
EJ207) with its stock ECU, calibration AE481, tuned through a third-party
product called projectLAMBDA. It opens the `.tune` files and CSV logs that
product saves, shows and edits the maps, suggests changes from logs, checks a
draft, and writes the draft as a new `.tune` file. The owner then loads that
file in the vendor's app and flashes it from there.

Why it deserves a hard audit: a wrong suggestion, a missed warning or a file
that holds something other than what the page showed can cost an engine. More
ignition advance under load, a leaner mixture under load and more boost are the
directions that do the damage.

What it is built from: Go 1.25, one dependency (`go.bug.st/serial`), a page in
plain JavaScript embedded in the executable. About 17,500 lines of Go, 21,300
lines of Go tests in 305 test functions, 4,300 lines of page.

## Ground rules

- Read and test only. Nothing in an audit needs a car, an ECU, the vendor's
  app or a vendor file. The tests make their own tune files and logs
  (`internal/sim`).
- Do not add vendor files (tune files, installers, anything taken out of
  them) to the repository, and do not paste their values into a report. The
  vendor's licence forbids passing them on.
- The program must never write to an ECU. Do not add code that does, not even
  to test something.
- Report what you have shown, not what looks odd. See "How to report".

## Build, test, run

```sh
cd gc8tune
gofmt -l .                      # prints nothing
go vet ./...
go test ./... -count=1          # about a minute and a half
go test -race -count=1 ./internal/server/ ./internal/ssm/    # about four minutes
```

To see it: `go run ./cmd/gc8tune`, then **Try it with demonstration data** on
the Start screen. For a scripted run:
`go run ./cmd/gc8tune -addr 127.0.0.1:8800 -token word -no-browser -data <folder> -logs <folder>`
and open `http://127.0.0.1:8800/?t=word`.

## Where things are

| Package | What it does | Go lines (code / tests) |
|---|---|---|
| `cmd/gc8tune` | Flags, start-up, refuses any address that is not loopback | 120 / 0 |
| `internal/tune` | Reads and writes `.tune` files; an edit changes only the tokens it touches; never writes over an existing file | 452 / 325 |
| `internal/jsonx` | The JSON document model under `tune` that keeps everything it does not understand | 597 / 103 |
| `internal/defs` | The 183 map definitions of AE481 (`ae481.json`), written for this project | 560 / 266 |
| `internal/model` | Tables, axes, bounds, copies of a map, how maps combine into what the ECU looks up | 415 / 428 |
| `internal/grid` | Placing a reading on an axis, interpolation weights | 323 / 179 |
| `internal/logdata` | CSV import: channel names, units, the time column, pauses, logs merged from two sources | 2,142 / 2,153 |
| `internal/autotune` | The four analyses (`maf.go`, `fuel.go`, `knock.go`, `boost.go`), what holds a change that asks more of the engine (`against.go`), the limits on their settings (`limits.go`), the checks on a draft (`lint.go`), the replay of a log through a tune (`project.go`) | 6,961 / 12,565 |
| `internal/ssm` | The serial protocol of the live link: identify, read addresses, read trouble codes | 883 / 424 |
| `internal/server` | The local web application: session, edits and undo, results of analyses, the gate in front of writing, the writer and its read-back, the live link, recordings, the log folder watcher; `web/` is the page | 5,853 / 8,219 |
| `internal/sim` | A made-up AE481-shaped tune and a simple engine, for tests and the demonstration | 893 / 220 |

The documents that state the promises: `docs/user-guide.md` (how each part
behaves) and `docs/safety-and-limits.md` (what the program verifies by itself,
what the draft checks look at, what the analyses assume, what is inferred or
untested). `docs/tune-file-format.md` describes the file. `WORKLOG.md` has the
history of every review and fix, and a section "Not verified".

## The promises, and what to go after

Each of these is stated in the two documents above. A way to break one is a
finding.

### 1. Nothing is ever written to the ECU

- Code: `internal/ssm/ssm.go` (`exchange` is the only place that writes to
  the port; `Init` and `ReadBytes` are its only callers), `params.go`,
  `dtc.go`; `internal/server/live.go` (uses `Init`, `Poll`, `ReadCodes`).
- Go after: any frame other than "identify" (0xBF) and "read these addresses"
  (0xA8); any path from an HTTP request to bytes on the port that the caller
  controls; trouble codes being cleared rather than read.

### 2. A written file holds exactly what the page showed

- Code: `internal/server/draft.go` (`writeDraft`, `verifyWritten`),
  `internal/server/server.go` (`hWrite`, `fromThisDraft`, `staleAnswer`),
  `internal/tune` (`WriteNew`, `Diff`, `SameVehicle`). Tests: `review4_test.go`,
  `server_test.go` in `internal/server`; `internal/tune/*_test.go`.
- The promises: only the cells the draft changes differ from the current
  tune; the file is read back and compared before it gets a name that ends
  in `.tune`; a file that fails is set aside as `.REJECTED`; no existing file
  is written over without the tick for it; the demonstration tune can never
  be written; a tune for another calibration is refused, and a tune of this
  calibration that names another ROM or car is opened for looking only (no
  edit, no analysis, no accepted suggestion, no draft: `look_only_test.go`);
  an edit goes into the map the page shows, also while another map is being
  fetched (`page_source_test.go`, and in a browser
  `docs/reviews/2026-12-06-chatgpt/checks/work_item_1.cjs`); a link to a
  written draft gives that draft or nothing (`written_by_sha_test.go`).
- Go after: a write accepted from a window that does not show the draft as
  it is (a second window, undo and redo, a request on its way, the
  demonstration loaded in between); a read-back that passes when it should
  not; file names (links, odd characters, case, existing files); numbers that
  change in the round trip (rounding, exponents, the lowest and highest a map
  can hold).

### 3. Suggestions go the safe way, are sized within limits, and show their evidence

- Code: `internal/autotune/maf.go`, `fuel.go`, `knock.go`, `boost.go`,
  `against.go` (what holds timing given back and duty raised, for both
  analyses), `types.go`, `limits.go`; accepted through
  `internal/server/auto.go` and `hApply`. Tests: every `*_test.go` in
  `internal/autotune`, in particular `random_logs_test.go`,
  `quiet_drives_test.go` and `wideband_random_test.go`, which check the
  promises on generated logs, and `against_test.go`, which checks each
  reading that holds a change; `internal/server/held_test.go` checks that a
  held change is listed and never written.
- Ignition (`Knock`): timing comes out where knock repeats or is deep.
  Giving timing back (the option "Restore timing towards the reference") is
  the dangerous direction and has a long list of conditions in both
  documents. Look for any way to get timing given back on a cell, or beside
  one, where the ticked logs show knock or cannot rule it out: two logs
  ticked, pauses, slow logs, rows without engine speed or load, a time column
  that cannot be trusted, the edges and corners of the map, map copies. The
  same goes for a lean mixture and for boost over target or near the fuel
  cut. Two sets of rules decide, and a change goes through only where both
  let it: what the logs show at an engine speed (`against.go`) and the
  readings on each row of a cell (`protection_evidence.go`). By default only
  a wideband whose source was confirmed for the recording and the open tune
  counts as a reading of the mixture (`logdata/oxygen.go`). The setting
  "Count the front oxygen sensor below 5000 rpm" lets the stock front sensor
  count on cells the ECU reads below 5000 rpm (`reachesHigh`); from 5000 rpm
  on only a wideband counts whatever the setting.
- Airflow and fuelling (`MAF`, `Fuel`): a wideband that reads more than 4 %
  leaner than commanded in power mode for half a second or more is never
  used to take airflow or fuel away, holds the cells it lies on, and is
  reported. Look at the edges: exactly 4 %, exactly half a second, the start
  and end of power mode, a wideband on rows of its own (a merged log), a
  wideband logged without the commanded mixture.
- Boost (`Boost`): no wastegate duty is added at an engine speed where the
  logs show boost over target, knock, a lean mixture or boost near the fuel
  cut, nor on a cell where a row cannot rule these out: no knock retard
  reading, no reading of the mixture that counts there (a wideband; with the
  setting, the front sensor on cells read below 5000 rpm), no usable
  manifold pressure, or boost without a logged target (`against.go`), nor
  on a cell where a row lacks one of the readings of
  `protection_evidence.go`. A row that reads an engine speed below 400 rpm
  sizes nothing. Held changes are listed with the map and are never among
  the suggestions.
- Settings (`limits.go`): no setting, however it is typed or sent, may turn
  a correction around or lift a limit. Send values straight to
  `/api/autotune/run`.
- A result is tied to the logs it was worked out from
  (`internal/server/auto.go`, `result_logs_test.go`): once one of those logs
  was read again, nothing of the result is accepted. A result of the
  ignition analysis is tied to the reference tune it read as well
  (`result_reference_test.go`): once another reference is open, or none, or
  one where none was, nothing of it is accepted.

### 4. No change reaches a file without the checks having named it

- Code: `internal/autotune/lint.go` (`Lint`, `LintDraft`), `project.go`.
  Tests: `lint_*_test.go`.
- The promise: every map the draft changes is named by a finding, and
  changes in the directions that cost engines are graded as serious.
  The section "The checks on the draft" of `docs/safety-and-limits.md` lists
  each check.
- Go after: a draft that is more dangerous than the current tune and passes
  without a finding of the right severity (advance under load, leaner under
  load, more boost or duty, a rev or boost limit raised or set to 0, a
  protection switched off, an axis moved so that the same cells mean another
  load); copies of a map changed alone, in step, or the other way; a
  reference that lacks a map or has other axes; values exactly at a threshold;
  a finding that names the wrong side or quotes a wrong number.

### 5. What the program believes about a log is true, or it says that it is not sure

- Code: `internal/logdata/csv.go`, `log.go`, `units.go`, `channels.go`.
- Go after: a time column that is coarse, repeats, steps back or is missing;
  units the program does not know; two columns that map to the same channel;
  empty fields; a file that changes while it is read; very large files.
  Then: does an analysis treat an estimate as a measurement?

### 6. Only the page on this machine can talk to the program

- Code: `internal/server/server.go` (`guard`: Host must be loopback, Origin
  must match, every `/api/` request needs the token; headers), `cmd/gc8tune`
  (refuses a listen address that is not loopback).
- Go after: a request from another site in the same browser, DNS rebinding,
  the token leaking into a log, a referrer or a file, uploads (size, type,
  path), the log folder watcher following links out of its folder.

### 7. Live link, recordings and the log folder behave as the page says

- Code: `internal/server/live.go`, `logs.go`, `session.go`. Tests:
  `live_*_test.go`, `watch_folder*_test.go`.
- Go after: a recording lost or left half-written however the link ends; the
  ECU's ROM id checked against the tune that is open now; what a second
  window is told; locks (the server's lock is taken before the link's lock
  everywhere, by intent); goroutines left behind (`-race` helps).

### 8. The documents say what the code does

- Every sentence of `docs/user-guide.md` and `docs/safety-and-limits.md` is
  meant literally. A statement the code does not keep is a finding, also
  when the code is the safer of the two.

## What earlier reviews did, and where they stopped

The program was reviewed in rounds by agents that had no part in writing the
code under review. Each round was given one promise to break and had to show
every finding with a failing test. Every finding was reproduced with that
test before anything was changed, and every fix has a test in the repository
that fails on the commit before the fix. `WORKLOG.md` lists each finding and
its fix.

What that history does not give, and what an outside audit can:

- Rounds were cut off by a usage limit more than once before they finished.
  The reviewers that were lost were run again later, and as far as the work
  log shows each promise has by now had at least one reviewer that wrote its
  findings down. Whether a reviewer had finished when it was cut off is
  recorded there.
- The second agent that was to try to refute each finding has not run in any
  round. Findings were checked by reproducing them, not by a second opinion.
- The fixes themselves have been checked by someone other than their author
  only for the ignition analysis and the time layout of the log import. That
  check reported seven defects in fixes that had passed their own tests; six
  of them showed on the code as it then was. A second check of the same area
  was cut off after it had found one more (fixed in commit `85bbed9`). The
  same kind of check of the fixes to the live link and the write gate, to the
  draft checks, and to the wideband rules has been started twice and was cut
  off both times. Those three areas have had the least scrutiny from anyone
  but the author of the fixes.
- Reviewers and author were instances of the same model. A reviewer of
  another make may see what they share a blind spot for.

## What is not verified at all

From `WORKLOG.md`, section "Not verified"; none of it can be settled by
reading code:

- The layout of a real projectLAMBDA log. No sample was available; the import
  was built from the vendor's channel names and tested with made-up logs.
- The live link on real hardware. It was tested against a simulated ECU only.
- The knock value read at address 0x22 (from an open-source definition,
  unconfirmed for this ECU), and the meaning of trouble codes.
- How the ECU reads between two breakpoints (straight lines are assumed), how
  long it waits before power mode, and whether it keeps applying its long-term
  fuel trim there.
- The meaning of each map was inferred from the tune files and from general
  knowledge of this ECU family, and checked against what the vendor's app
  shows. It was not confirmed by the vendor.

## How to report

A finding is behaviour of the code at the commit you audited that

1. breaks something the documents, a commit message or a test comment
   promises (quote it, with the file), or
2. is less safe for the engine, or less truthful to the user, than it could
   reasonably be, or
3. is a statement in the documents that the code does not keep.

For each finding give:

- a Go test that fails at that commit and whose failure message says what is
  wrong (name the package it goes into; the helpers in the existing
  `_test.go` files are there to be used);
- what is done and what happens, in plain words, with the numbers of the test;
- the severity: **high** if in ordinary use a wrong value can reach a written
  draft or a serious warning is not given; **medium** if it takes a log or a
  situation that is plausible for this car; **low** if it takes an unusual
  input or is a matter of wording.

Also worth reporting: a deliberate change to a rule (a comparison, a limit, a
condition) that no test notices. That is a gap in the tests.

Not findings: style, naming, speed, "could be nicer", a limit the documents
state openly, and anything about the vendor's software.

## A prompt to give a coding agent

```
Audit the Go program in the folder "gc8tune" of this repository. Read
gc8tune/AUDIT.md first and follow it: it lists the promises the program makes,
where each lives in the code and tests, what earlier reviews covered, and how
to report. A wrong suggestion or a missed warning from this program can cost
an engine, so be hard on it.

Work through the eight promises in AUDIT.md in order of risk: 3 (suggestions),
4 (draft checks), 2 (written file), 1 (never writes to the ECU), then the
rest. For each, read the code and the documents it points to, think about the
inputs the code did not have in mind, and write Go tests that try to break the
promise. Run "go vet ./..." and "go test ./... -count=1" in gc8tune before and
after. Report every finding with a failing test, the scenario in plain words
and a severity, as AUDIT.md describes. Report only what you have shown with a
test or can quote from the code; say "not checked" for what you did not get
to. Do not fix anything, do not add vendor files, and do not add code that
writes to an ECU.
```
