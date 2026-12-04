# Work log

What is done, what is still open, and what has not been verified. It is
updated with every push, so that work can be picked up after a break without
anything being dropped. The commit history (`git log`) has the detail of each
step.

Last updated: 2026-12-04, 12:46 UTC.

## Done

**Vendor software.** Both Windows builds of projectLAMBDA were downloaded and
scanned before any work started: stable 1.6.19.0 and beta 1.7.2.1. Both are
32-bit programs; the vendor publishes no 64-bit build. The findings are in
[docs/vendor-software-scan.md](docs/vendor-software-scan.md). Nothing from the
vendor (installers, programs, base maps, anything taken out of them) is in
this repository.

**The program.** `gc8tune` for the AE481 calibration only (1999 JDM Impreza
WRX, EJ207): reads and writes the vendor's `.tune` files, map editor with the
current tune, the draft and a reference (base or stock map) side by side or
overlaid, log import, automatic tuning suggestions (airflow, knock, boost,
fuelling), checks on the draft before it is written, a draft writer that
verifies what it wrote, and a read-only live-data link through the vendor's
Bluetooth adapter. It never writes to the ECU.

**Documents.** [README.md](README.md), [docs/user-guide.md](docs/user-guide.md),
[docs/safety-and-limits.md](docs/safety-and-limits.md),
[docs/capabilities.md](docs/capabilities.md) (what the vendor program does and
where this program stands on each point),
[docs/tune-file-format.md](docs/tune-file-format.md).

**Own review, several rounds.** Defects found and fixed, each with a test:

- a draft could be given a file name Windows reserves
- suggestions could be accepted past the range check for typed values
- an undo that failed half way left part of its changes in place
- moving a value to the ECU's nearest step could leave the accepted range
- one malformed log file could stop the program
- a fault in one request could take the whole program down
- a slow path in the analysis grew with the square of the log length
- analysis settings were accepted without limits
- a live recording was lost when the adapter disconnected
- summaries were untrue when a limit was set to zero
- the order of breakpoints was not checked for axes without a description
- the draft checks did not see moved axis breakpoints
- suggestions could be applied to a draft whose axes had been moved
- knock "restore towards the reference" compared cells of maps with different axes
- the second set of spark maps was not graded
- maps without a check of their own could differ from the reference unnoticed
- notices above a map were printed as `[object HTMLDivElement]`
- the write box printed the word `null`
- shading by logged driving used the wrong axes after an axis move
- an edit moved cells it was asked to leave as they were (the two ends of an
  interpolation, a pasted block repeating what was there) to the ECU's nearest
  value step when they sat between two steps, and counted values as moved that
  the file holds exactly as typed

**Leads from the independent review that was cut off** (see "Open", item 1).
Two of its five reviewers had begun and left tests behind. All eight leads
were reproduced, fixed and given a test:

- after the demonstration, opening a real tune kept the demonstration's
  made-up reference and drives open; they are now closed
- a value typed into a copy of a map was repeated in the main maps without
  their range check; the copies now have the range of their main map and a
  repeated value is checked against the range of the map it lands in
- with no reference open, 12° more timing, a much leaner power-mode target
  and 40 kPa more boost passed without a warning; the draft is now compared
  with the current tune by the same rules
- maps without a range accepted any number; every map now has a closed range
- a cell sent without a value was set to 0; it is now refused
- the fuelling analysis stopped with an internal error on a log that has a
  wideband reading but not the commanded mixture; it now says what is missing
- the fuelling analysis could suggest less fuel where the wideband measured
  lean, when the log held a negative long-term trim; the wideband now decides
  the direction, and the size is taken from whichever figure (as measured, or
  with the trim taken out) leaves more fuel in. The airflow analysis had the
  same fault in its power-mode samples and was fixed the same way
- airflow smoothing could overrule a cell's own data (a cell showing +4 % was
  given -8 % because of its neighbour); smoothing now moves a cell by no more
  than 1 %, the printed reason says when it did, and neighbouring cells 5 %
  or more apart are reported

**Editor arithmetic checked in a browser.** Set, add, multiply, divide,
percent, interpolate (across, down, both), smooth and paste (all five modes,
block at the edge of a map, column into a list) were run in a real browser on
demonstration data, and the numbers the page sends were compared with numbers
worked out separately. They agreed to within 3e-14 in every cell. Run again
on 2026-12-04 against the code of commit `32bc195`, now also comparing what
the draft holds afterwards (unchanged cells keep their text, the others hold
the nearest value step): 9,437 comparisons, none failed, no error in the
browser console. A second script opened every screen and all 183 maps with
demonstration data and with a tune in the real layout and found no misprinted
value ("null", "undefined", "NaN") and no console error. Both scripts are
outside the repository; they need Playwright.

**"Take reference" stays on the common path.** It sends the reference's
values through the same checks as typed values (range, value steps), so no
value from another file reaches the draft unchecked. The user guide says what
that means for a reference value between two steps. "Revert" copies the
current tune's text exactly.

## Open

1. **Independent review.** Five reviewers, each attacking one guarantee (what
   ends up in the written file; direction and size of suggestions; who can
   talk to the program and what it can say to the car; what the program
   believes about a log and what its checks warn about; whether the documents
   say what the code and the evidence show), each followed by a second agent
   that tries to refute every finding. It was started on 2026-12-03 and cut
   off by the account's usage limit before any reviewer reported. The leads
   of the two reviewers that had begun are fixed (see "Done"). Three reviewers
   never started. **It still has to be run to the end**; every confirmed
   finding then needs to be reproduced, fixed with a test, and the documents
   brought in line.

   A second run was started on 2026-12-04 at 12:38 UTC on the code of commit
   `32bc195`. This time every reviewer writes each finding to a file the
   moment it has one, so a cut-off loses nothing. Those files are not in the
   repository; they are in the session's scratch folder under `review2/`
   (one folder per reviewer, `FINDINGS.md` and `COVERED.md` in each). If this
   log still says "started" and nothing below says what came of it, the run
   was cut off again: read those files first, then start the reviewers that
   left no `COVERED.md`.
2. **Windows build.** `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build
   -trimpath -ldflags "-s -w" -o gc8tune.exe ./cmd/gc8tune` from the final
   commit, with its SHA-256. The file is handed over directly and is not
   committed.
3. **Final report** with everything listed under "Not verified" below.

## Not verified

- The layout of a real projectLAMBDA log file: no sample log was available,
  so the import was built from the vendor's channel names and tested with
  made-up logs.
- The live-data link on real hardware. It was tested against a simulated ECU
  only. The knock value read at address 0x22 comes from an open-source
  definition and is unconfirmed for this ECU.
- The meaning of trouble codes.
- A tune file saved by the beta: none was observed. The beta's definitions
  add five maps for this ECU; the program handles them and was tested with
  made-up maps.
- How the ECU reads between two breakpoints. Comparisons at matching operating
  points assume straight lines.
- Whether closing the console window on Windows saves a running recording.
- The scan found no sign of malware in the vendor programs. That is not proof
  that they are safe: the publisher's certificate is self-signed, the programs
  are packed, they were not run, and one antivirus engine was used.

## What this program leaves to the vendor's

Flashing, reading and verifying the ECU, live tuning, test write, write OEM,
recover, read RAM, reset ECU and clearing codes, licence and adapter
configuration and firmware, a new calibration from the vendor's built-in
collection, encrypted `.tunex` files, ROM images, the auxiliary (wideband)
logger input and program updates. See [docs/capabilities.md](docs/capabilities.md).

## Picking the work up again

- Branch `claude/blissful-faraday-mdz5n1`. No pull request has been opened.
- Before every commit: `gofmt -l .`, `go vet ./...`, `go test ./... -count=1`
  in this folder; all three were clean at the last push.
- Try the program without a car or a file: `go run ./cmd/gc8tune`, then
  "Try it with demonstration data" on the start page.
