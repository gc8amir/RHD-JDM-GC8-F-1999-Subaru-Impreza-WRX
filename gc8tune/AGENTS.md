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

## Code Review Rules

Treat as P0:

- any code path that can send the ECU anything other than "identify" and
  "read these addresses";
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
