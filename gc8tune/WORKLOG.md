# Work log

What is done, what is still open, and what has not been verified. It is
updated with every push, so that work can be picked up after a break without
anything being dropped. The commit history (`git log`) has the detail of each
step.

Last updated: 2026-12-04, about 13:40 UTC.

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

**Editor arithmetic checked in a browser.** Set, add, multiply, divide,
percent, interpolate (across, down, both), smooth and paste (all five modes,
block at the edge of a map, column into a list) were run in a real browser on
demonstration data, and the numbers the page sends were compared with numbers
worked out separately. They agreed to within 3e-14 in every cell.

## Open

1. **Independent review.** Five reviewers, each attacking one guarantee (what
   ends up in the written file; direction and size of suggestions; who can
   talk to the program and what it can say to the car; what the program
   believes about a log and what its checks warn about; whether the documents
   say what the code and the evidence show), each followed by a second agent
   that tries to refute every finding. It was started on 2026-12-03 and cut
   off by the account's usage limit before any reviewer reported. Two of the
   five had begun and left tests behind; what those tests show is listed
   below. Three never started. It has to be run again after the fixes below;
   every confirmed finding then needs to be reproduced, fixed with a test, and
   the documents brought in line.

   Leads from the two reviewers that had begun, each reproduced by their
   tests, **not fixed yet** unless marked:

   - [x] **Demonstration left open.** Fixed: the demonstration's reference
     and drives are closed when a tune of the owner's is opened.
     What it was: After the demonstration, opening a real
     tune keeps the demonstration's reference tune and its two made-up logs
     open. The analyses then run on the made-up logs against the real tune,
     and the overlays and checks compare with the made-up reference.
   - [x] **Variant maps pass on values without the range check.** Fixed: the
     copies have the range of their main map, and a value repeated in a copy
     is checked against the copy's own range. What it was: A value
     typed into a copy of a map (for example the traction-control spark map)
     is repeated in the main maps without their own range check: 75° went
     into the main spark maps, which refuse 75° typed directly.
   - [x] **No finding without a reference.** Fixed: with no reference open
     the draft is compared with the current tune by the same rules. What it
     was: 12° more timing, a much leaner power-mode target and 40 kPa more
     boost target passed without a warning and were written without the
     confirmation that serious warnings need.
   - [ ] **Fuel analysis stops on a log with a wideband but without the
     commanded mixture** (an internal error instead of a result).
   - [ ] **Fuel analysis can go against the wideband.** With the wideband 5 %
     leaner than commanded and a long-term trim of -8 % in the log, it works
     out "richer than commanded" and, with removal of fuel allowed, suggests
     less fuel in that cell.
   - [ ] **Airflow analysis: smoothing can go against a cell's own data.** A
     cell with 60 samples showing +4 % next to a cell with 4,000 samples
     showing -10 % was given -8 %, and the reason printed for it still said
     +4 %.
   - [x] **Maps without a range accept anything.** Fixed: the twelve maps
     got a range, and a backstop closes every side that is still open (ten
     times the largest number in the map, at least what sixteen bits hold).
     What it was: Maps whose unit has no
     default range took 1e300 (written as a number with 303 digits), a
     negative engine displacement, a negative gear ratio.
   - [x] **A cell sent without a value is set to 0.** Fixed: refused. (It was
     not reachable from the page, which always sends numbers.)
2. **Browser check again** after the last fix (the check itself is a script
   outside the repository; it needs Playwright).
3. **"Take reference" in the map editor** sends the reference's numbers
   through the same path as typed values, so a reference value between two of
   the ECU's steps would be moved to a step. Decide whether it should copy the
   reference's text exactly, as "Revert" does with the current tune.
4. **Windows build.** `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build
   -trimpath -ldflags "-s -w" -o gc8tune.exe ./cmd/gc8tune` from the final
   commit, with its SHA-256. The file is handed over directly and is not
   committed.
5. **Final report** with everything listed under "Not verified" below.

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
