# Outside review of 2026-12-06 (ChatGPT)

The owner had the program reviewed by ChatGPT and passed the result on the
same day. The review looked at commit `26e6b0b` of this branch and used
made-up data only: no car, no adapter, no vendor file. This folder holds what
was received and what was done about each finding.

- [`received/`](received/) is the review as it came:
  [`AE481-review.md`](received/AE481-review.md) (the findings, in the order
  in which the review wants them repaired),
  [`observed-regressions.txt`](received/observed-regressions.txt) (what its
  tests printed on the reviewed commit) and the tests themselves under
  `received/probes/`. The Go tests carry `.txt` at the end of their names so
  that the Go tools leave them alone. They were written for commit `26e6b0b`
  and are not part of the test suite.
- [`checks/`](checks/) holds the checks that need a browser. Each says at its
  top how it is run.
- This file has one line for each finding: whether it showed here, what was
  decided, and the commit and the test of the fix.

## How the findings were checked here

On 2026-12-06 the 25 Go tests of the review were run in a copy of commit
`26e6b0b`. All 25 fail there, with the behaviour the review describes. The
three browser checks are not run as they came (two need Playwright for
Python, which the machine the fixes are made on does not have); each is
repeated with a script under `checks/` when its finding is worked on, and
the table says what that showed.

From the commit that fixes a finding on, the review's Go test for it is part
of the test suite, in a file named `review_2026_12_06_test.go` in the package
it was written for. The tests stand there as they were received, except where
a comment that begins with "Changed here:" says what was changed and why (a
field the test used is gone, or a step of its set-up is refused now).

A test that fails shows what the program does. Whether the program should do
otherwise is looked at for each finding before anything is changed. Where the
review's expectation is not followed in full, the table says so and why.

Every fix comes with a test in the package it belongs to that fails without
the fix; the table names it. The documents that describe the behaviour
(`docs/user-guide.md`, `docs/safety-and-limits.md`, `README.md`, `AUDIT.md`)
change in the same commit.

## Findings

The numbers follow the five work items of the review. The review holds use on
the car until work items 1 to 4 pass.

State: **open** (not started), **fixed** (with the commit and the test), or
**decided otherwise** (with the reason).

### 1. The editor and every export act on what the owner saw

| # | Finding | Test of the review | State |
|---|---|---|---|
| 1.1 | With a slow answer for the map that was just chosen, the map shown before stays on the screen and can be edited; the edit lands on the map that was chosen | `probes/browser/map_navigation.py` | **fixed** in `30dd6da` |
| 1.2 | After the current tune is opened again, the download link of an earlier written draft returns a later one | `TestAuditOldDownloadCannotReturnAnotherDraft` | **fixed** in `30dd6da` |
| 1.3 | A suggestion to restore timing is still accepted after the reference it was bounded by was replaced or closed | `TestAuditAdvanceCannotOutliveReference` | **fixed** in `30dd6da` |
| 1.4 | A file with the calibration id of this ECU and a ROM id the program does not expect can be edited and written after the confirmation | `TestAuditUnknownFirmwareCannotPublishDraft` | **fixed** in `30dd6da`, further than asked |

**1.1, what was wrong and what was done.** The maps screen kept one id for
"the map that is chosen" and sent every edit under it, with the cells of the
map that was drawn. The two differ from the moment another map is chosen
until its answer is in. Now everything the screen sends or asks for goes by
the map that is drawn, together with the revision that came with it; while
the two differ the controls of the drawn map are switched off and every way
of changing the draft (buttons, keys, paste, revert) refuses with a message;
an answer that is not for the last request is dropped, so the order in which
answers arrive does not matter; and when the chosen map does not come at all,
the drawn one is the chosen one again.

- Test that reads the page's script: `TestTheMapsScreenSendsAndAsksByTheMapItShows`
  (`internal/server/page_source_test.go`).
- In a browser: [`checks/map_navigation_port.cjs`](checks/map_navigation_port.cjs)
  is the review's probe carried over step by step to Node Playwright. On
  `26e6b0b` it fails with the review's message (the learned ignition map
  changed from 0.0 to 3.0 in both copies while the base map was on the
  screen); with the fix it finds the Set button switched off and passes.
  [`checks/work_item_1.cjs`](checks/work_item_1.cjs) goes further: the
  delayed answer with keys and with buttons pressed by a script, two maps
  chosen one after the other with the first answer arriving last, and a
  chosen map that never comes. 37 checks over the four findings of this work
  item, all passing on the commit of the fix.

**1.2.** A written draft is named by the SHA-256 of its file in the link that
saves a copy and in the round-trip check, and the answer to a write no longer
carries a place in a list. A link kept from before the tune was opened again
answers 404 and says why; a link of the old kind answers 400; a round-trip
request that names no draft is not compared with the last one. None of them
is answered with another draft.

- Tests: `TestALinkToAWrittenDraftGivesThatDraftOrNothing`,
  `TestTheRoundTripCheckComparesWithTheDraftItNames`,
  `TestTheAnswerToAWriteCarriesNoPlaceInAList` (`written_by_sha_test.go`),
  `TestThePageNamesAWrittenDraftByItsSHA256` (`page_source_test.go`).
- The review's test is in the suite with one change: it built its link from
  the field `Index` of the answer, which is gone, so the link is built with
  place 0, where the first draft stood.

**1.3.** A result of the ignition analysis keeps the SHA-256 of the reference
it read. When another reference is open, or none, or one where none was, the
result is marked, says which reference it was worked out with and which is
open now, and accepting from it answers 409 with nothing changed. The same
file opened again is the same reference. The other three analyses do not
read the reference and are not marked.

- Tests: `TestAResultIsNotAcceptedAfterItsReferenceWasReplacedOrClosed`,
  `TestAnAdvanceDoesNotOutliveItsReference`,
  `TestAResultThatDoesNotReadTheReferenceStandsWhenItChanges`,
  `TestAResultSaysEveryReasonItIsNoLongerAccepted`
  (`result_reference_test.go`). The review's test is in the suite as
  received, except for its log: since the fix of 2.1 to 2.3 timing is given
  back only on a cell whose rows hold the readings that could speak against
  it, and the log was given them (the front oxygen sensor, the manifold
  pressure and the boost target), with a comment that begins "Changed here:".

**1.4.** The review asked that such a file may be inspected and that
proposals and export be disabled for it. That is what happens, and edits are
refused as well: a draft that can never be written is of no use, and an edit
that seems to work would say otherwise. A file of this calibration that names
another ROM id than `1604680405`, or another car id than `subaru_gc8g_wrx` or
`subaru_gc8f_wrx`, opens for looking only, and the Start screen says why with
the ids the file names. `AUDIT.md` said such a file "is refused"; it now says
what the code does.

- Tests: `TestATuneForAnotherROMOrCarCanOnlyBeLookedAt`,
  `TestATuneOfTheKnownROMAndCarIsWorkedOn`, `TestWhatTheProgramWasMadeFor`
  (`look_only_test.go`).
- The review's test is in the suite with one change: its set-up changed a
  cell with a helper that fails the test when the edit is refused. The edit
  is refused now, so the test asks for it without requiring it and goes on
  to the write it is about.
- For the owner: the ROM id the program expects is the one in the vendor's
  published base maps for this car. Whether the tune read from this very car
  names the same id cannot be seen from here. If it does not, the Start
  screen will say so and name the id; the definitions then have to be
  checked against that ROM before it is added.

### 2. Evidence against a change holds it

| # | Finding | Test of the review | State |
|---|---|---|---|
| 2.1 | The boost analysis raises wastegate duty where the same rows show knock retard and a mixture leaner than commanded | `TestIndependentBoostIgnoresMeasuredKnockAndLean` | **fixed** in `ITEM2HASH` |
| 2.2 | Timing is restored where the same rows show a mixture leaner than commanded and boost over its target | `TestIndependentRestoreDespiteLeanOverboost` | **fixed** in `ITEM2HASH` |
| 2.3 | Timing is restored although the tune has knock learning switched off (the same result warns about it) | `TestIndependentKnockProtectionDisabled` | **fixed** in `ITEM2HASH` |
| 2.4 | Fuel is removed from a cell while the same result reports that the two oxygen sensors disagree | `TestReviewFuelHoldsWhereOxygenSensorsDisagree` | open |
| 2.5 | A column named after a factory air/fuel sensor is taken for a wideband and supports removing fuel | `TestAuditFactoryAFSensorCannotAuthorizeOpenLoopFuelRemoval` | open |
| 2.6 | Rows of a cell with moving throttle and no long-term trim do not stop fuel from being removed there (the review lists it as a case to look at separately) | `TestReviewFuelMissingTrimOnTransientStillProtectsCell` | open |
| 2.7 | The airflow analysis changes one breakpoint of the MAF curve from airflow readings at the limit, which several voltages give | `TestReviewMAFDoesNotInvertAClippedAirflowReading` | open |

The review also asks that the rule for each direction (more timing, more
duty, less fuel, less airflow under load) be written once and used by all
four analyses, and that a change that is held stays visible with the reason.

**2.1 to 2.3, what was wrong and what was done.** The boost analysis held
duty back only where boost had overshot its target, and the ignition
analysis gave timing back on cells where the same rows read lean or over the
boost target, and on a tune with knock learning switched off. The rule for
the two directions that ask more of the engine is now written once, in
`internal/autotune/against.go`, and used by both analyses. More duty and
more timing are held where a row of the logs shows knock retard or learned
retard, a mixture the fuelling check counts as lean under load, boost more
than the on-target window above its target, or boost close to the fuel-cut
limit. They are held as well where a row on which the engine ran cannot rule
these out: it lacks a knock retard reading, a reading of the mixture, a
usable manifold pressure, or, with boost, a logged boost target. A target
worked out from the tune does not count for that, and a reading that is
missing counts as nothing, so a change in these directions needs the logs to
show that nothing speaks against it. Fuel and airflow taken out are named in
the same file and are not held by it yet: that is 2.4 to 2.7.

The owner gave a rule for oxygen sensors while this was worked on, and it is
part of the fix: from 5000 rpm on only a wideband counts as a reading of the
mixture; below that the front oxygen sensor counts as well, unless the tune
reads that input as a wideband signal. A cell counts as read from 5000 rpm
when the next higher engine speed breakpoint of its map lies above 5000 rpm,
or when its row is the highest. A narrowband that reads rich in power mode
shows that the mixture was richer than stoichiometric, not that it was as
rich as commanded, and the reason of a change whose cell was read that way
says so. The staged e-tuning document of the review repository
(`review/staged-etuning.md`) goes further: it asks for a qualified wideband
before any power-oriented change under load and says that a stock narrowband
alone cannot establish a rich mixture. The code follows the owner's rule;
the difference has been put to the owner.

A change that is held is worked out like any other and listed with its map
(`MapChange.Held`): the value it would have, what asked for it and each
reading that holds it, with the log, the time, the rows and the seconds. It
is not among the suggestions, so nothing that accepts suggestions can write
it. The page lists held changes below each map's suggestions, marks them on
the heat map, counts them on the cards, in the list of analyses and in the
message after a run, and opens each reading in its log. The log is named by
its place among the logs of the result, not by its name, which two open logs
can share.

- Tests: `against_test.go` (each reading that holds more duty and more
  timing; lowering duty is never held; the rows held for a lean mixture are
  the ones the fuelling check counts; a cell held for knock next to it is
  listed; the cells the ECU reads from 5000 rpm; a narrowband and a wideband
  from 5000 rpm), `TestBoostWithoutAWidebandRaisesNoDutyFrom5000RPM`
  (`modules_test.go`), new promises in `random_logs_test.go` and
  `quiet_drives_test.go`, and on the server
  `TestAHeldDutyChangeIsListedAndNeverApplied` and
  `TestAHeldTimingChangeIsListedAndNeverApplied` (`held_test.go`). Older
  tests whose made-up logs held no knock retard reading, no reading of the
  mixture or no boost target were given them: without them those logs now
  hold every change in these two directions.
- The review's three tests are in the suite as received
  (`internal/autotune/review_2026_12_06_test.go`) and pass. The fourth test
  of the same received file is finding 4.1 and comes with it. The review's
  test of 1.3 was changed for this fix; see 1.3 above.
- In a browser: [`checks/work_item_2.cjs`](checks/work_item_2.cjs) runs the
  boost analysis on a clean log and on a second log of the same name with
  knock retard and a lean wideband. 22 checks (the held change is listed,
  counted and marked, its tooltip says what holds it, no accept button
  offers it, "Show in the log" opens the second log, nothing is accepted, no
  page error), all passing on the commit of the fix.

### 3. What counts as measured

| # | Finding | Test of the review | State |
|---|---|---|---|
| 3.1 | A clock column that names its unit in its name (`TimeMS`, `TimeSec`) is read in the wrong unit | `TestExplicitTimeSuffix`, `TestRestorationWithInvalidImportedEvidence/short_observed_time` | open |
| 3.2 | An advance multiplier in a unit or range it cannot have (volts, 150 %, 255, a raw 1 of 16) counts as a full multiplier | `TestRestorationWithInvalidImportedEvidence` (two cases), `TestAuditInvalidOrUnscaledIAMCannotAuthorizeAdvance` | open |
| 3.3 | The same recording opened twice counts twice | `TestUploadingSameCSVDoesNotCreateNewTimingEvidence`, `TestReviewDuplicateUploadDoesNotIncreaseBoostEvidence` | open |
| 3.4 | Time across a gap in a log counts toward the time the engine has to have run steadily | `TestReviewGapTimeDoesNotCountAsObservedSteadyRunning` | open |
| 3.5 | Throttle that moves back and forth from row to row reads as steady | `TestReviewFuelDoesNotLearnFromContinuallyChangingThrottle` | open |
| 3.6 | Absolute pressure worked out from a gauge reading uses standard pressure on a row whose barometer reading is missing, and the note says the barometer was logged | `TestPerRowBaro` | open |
| 3.7 | With an empty boost-target column the target is worked out from the tune without the finding that says so | `TestIndependentMissingBoostTargetFieldsAreLabelled` | open |
| 3.8 | A recording of the live link that is saved and opened again has lost the warning that the knock value is unconfirmed for this ECU | `TestAuditLiveRecordingPreservesKnockWarningOnReopen` | open |
| 3.9 | Logs stay open when another current tune is opened, and nothing ties a drive to the tune it was made with (named as a gap, without a test) | none | open |

### 4. Boost limit and consistency

| # | Finding | Test of the review | State |
|---|---|---|---|
| 4.1 | The fuel-cut warning looks at the row with the highest pressure only; a row nearer to its own limit (lower barometer) is missed | `TestIndependentBoostMissesBaroDependentCut` | open |
| 4.2 | The boost analysis reports that the logged duty does not match the tune, and learns from those rows all the same | `TestIndependentBoostUsesObservationsItCallsWrongTune` | open |

### 5. Finding the evidence, half-written output, unsaved edits

| # | Finding | Test of the review | State |
|---|---|---|---|
| 5.1 | With two logs of the same name open, a knock event opens the other one | `probes/browser/knock_log_link.py` | open |
| 5.2 | A Start page that is out of date can load the demonstration over edits made in another window | `TestAuditStaleStartPageCannotDiscardOtherWindowsDraft` | open |
| 5.3 | When the change report cannot be written, writing the draft reports success without saying so | `TestAuditChangeReportFailureIsReported` | open |
| 5.4 | With two serial ports listed, choosing one leaves Connect disabled | `probes/browser/multiple_ports_test.mjs` | open |
| 5.5 | A mixture exactly 4 % leaner than commanded is reported as "more than 4 %" | `TestReviewExactLeanThresholdIsNotOverLimit` | open |

## What the review asks for before the program is used on the car

From its section "Acceptance for the first real AE481 evaluation": pass the
tests above; use a log captured by the installed projectLAMBDA and check
channel names, clock units, missing values, wideband alignment and fuel-control
mode against a viewer the owner trusts; try one cautious fuelling analysis
from end to end and read its evidence; open a written file in projectLAMBDA
and save it again; check the live link on the bench before relying on live
knock data. None of this can be done from here: it needs the car, the
adapter and the owner's files. `docs/safety-and-limits.md` and the section
"Not verified" of `WORKLOG.md` list the same things from this side.
