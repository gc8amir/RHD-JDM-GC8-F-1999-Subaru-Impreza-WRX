# Notes for coding agents

This folder holds gc8tune, a tuning workbench for the engine ECU of one car.
A wrong suggestion, a missed warning or a file that differs from what the
page showed can cost an engine.

- For an audit or a review, read `AUDIT.md` in this folder first.
- Build and test from this folder: `gofmt -l .` (prints nothing),
  `go vet ./...`, `go test ./... -count=1`.
- Never add code that writes to an ECU. Never add vendor files (tune files,
  installers, anything taken out of them) or their values.
- Every sentence in `docs/user-guide.md` and `docs/safety-and-limits.md` is
  meant literally. Code and documents change together.
- Every fix comes with a test that fails without it.

## What the program is for

The owner set the goal on 2026-12-07, in these words:

> I'll leave the actual tuning to project lambda, I just want to be able to
> have a software that can live read logs and switch log parameters as
> needed to be able to build a revision based on live feedback from the ECU.
> Ex: 3rd gear pull needs revision, so you give me instructions on how to
> get the info you need while driving and autoenable the log parameters you
> need to be successful in the revision

> The software should be able to autotune the adjustments needed and
> essentially be able to coach the user from 93 octane base map to fully
> tuned and refined final ECU map that safely covers WOT in gears 1, 2, 3,
> 4, and 5. The user should be able to select from 1.0, 1.1, 1.2, and 1.3
> bar base maps to start, and the software essentially does the tuning
> automatically based on the learning it gets from the driving inputs it
> provides to the user. A multi stage feedback loop that results in a tune
> with more power than stock while still within reasonable limits of the
> stock motor.

How the work reads it (the owner can correct any of it):

- projectLAMBDA writes to the ECU. gc8tune reads the ECU live, records,
  tells the driver what to drive next, turns on the values that step needs
  by itself, works out the revision, and writes it as a draft `.tune` file
  that the owner flashes with projectLAMBDA.
- The loop starts from the owner's own copy of one of the vendor's four
  93-octane base maps (1.0, 1.1, 1.2 or 1.3 bar). They are vendor files:
  the program opens them, and they are never added to a repository.
- The loop ends with a map that was checked at full throttle in each of the
  five gears. The owner drives gears 4 and 5 on a track.
- The chosen base map sets how far the tune goes. A revision takes away
  what the logs show the engine does not tolerate and gives back what they
  clear. It does not add boost or ignition advance beyond the chosen map.
- The rules below hold for every revision of the loop.

## Code Review Rules

Treat as P0:

- any code path that can send the ECU anything other than "identify" and
  "read these addresses". One thing besides the two requests is put on the
  line: the serial break that ends a continuous read the program started
  itself (`internal/ssm/continuous.go`; a signal without data, sent only
  where the owner named the port at launch and ticked the option). The
  owner has not ruled on that exception. It was read into the rule on
  2026-12-07, when the continuous read was merged, and the owner can
  overrule it. Anything further put on the line is P0;
- any way for a written `.tune` file to differ from the current tune in a
  cell the draft did not change, or to get its name without the read-back
  having passed;
- any suggestion that adds ignition advance, removes fuel or airflow under
  load, or adds wastegate duty, where the logs show knock, a lean mixture or
  boost over target, or cannot rule it out (from 5000 rpm on only a wideband
  rules out a lean mixture; below that the front oxygen sensor does too, as
  `internal/autotune/against.go` has it).

Treat as P1:

- a change to a draft that no draft check names, or a dangerous change
  graded below "serious";
- a warning or finding that is not given, names the wrong side, or quotes a
  wrong number;
- a statement in the two documents under `docs/` that the code does not keep;
- an estimate shown as a measurement;
- a request the server accepts from anything but its own page on this
  machine.
