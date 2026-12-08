# Work log

What is done, what is still open, and what has not been verified. It is
updated with every push, so that work can be picked up after a break without
anything being dropped. The commit history (`git log`) has the detail of each
step.

Last updated: 2026-12-08, 21:17 UTC.

## Progress

**About 68 % (estimate; 364 of 539 points).** The figure is points done out of points in the
plan. The points are an estimate of effort, not a measurement. When a review
turns up more work than its line allows for, the total grows and the figure
is worked out again; the change is noted under the table.

| Part | Points | State |
|---|---|---|
| Vendor downloads and scan, file format, 183 map definitions, editor with the three-way overlay, log import, four analyses, draft checks and writer, Bluetooth live link, documents, fixes from the first two review rounds | 79 | done |
| 1. Third review run: coarse time column, knock event placement, retard already in place | 3 | done |
| 2. Third review run: airflow analysis, wideband logged without the commanded mixture | 2 | done |
| 3. Third review run: watch folder follows links and can hang on a pipe; no limit on the columns of a log | 2 | done |
| 4. Third review run: a recording that cannot be written, the parts not yet covered | 1 | done |
| 5. Third review run: the random-log test does not reach two of the promises it names | 2 | done |
| 6a. Run the reviewers that never ran (fifth run, first and second part) | 3 | done: the first part finished in full on 2026-12-05 at 05:49 UTC (14 findings); the second part was stopped by the usage limit at about 20:34 UTC after both reviewers had written their findings (10 in all); the second agent that was to refute them never ran |
| 6b. Third part: a reviewer of the wideband rules (7c-1, 7c-6) and of the fixes of 7c-2 to 7c-5 and 7e, with a second agent for every finding | 1 | open: of the four checkers of run `wf_7c6b262e-572` one reported (knock and clock) before the usage limit ended the run; the other three and every second agent still have to run |
| 7a. Fourth run, draft checks: a reference that lacks a map, a lowered load limit made worse by the draft, the wrong side named, exactly 15 % | 3 | done |
| 7b. Fourth run, write gate and written file: confirmation tied to the draft, a page that is out of date, a failed read-back, the overwrite tick, the suggested file name, pasted rows | 5 | done |
| 7c-1. Fifth run, analyses: a wideband that read lean in power mode was left out before it could hold a cell or bring a warning (findings 1, 2, 3, 6, 7, 8) | 6 | done |
| 7c-6. Found while fixing 7c-1: a log merged from two sources by time (rows that hold only the wideband between the rows of the ECU) lost every wideband protection and changed what the ignition and boost analyses suggest | 2 | done |
| 7c-2. Fifth run, analyses: a knock step in a slow log is placed half way between two rows (finding 5) | 2 | done (merged in `a862b60`) |
| 7c-3. Fifth run, log import: a whole-second clock that is too coarse for part of a file only (finding 4) | 1 | done (merged in `a862b60`) |
| 7c-4. Fifth run, live link: the ROM check is made once at Connect (B); the Live screen keeps saying "Recording" (C) | 4 | done (merged in `7bb5d0d`) |
| 7c-5. Fifth run, live link and log folder: a folder that stopped answering (A), what the folder watcher does is not shown (D), another folder chosen while watching (E), a reader stuck inside a request (F) | 4 | done (A and F merged in `7bb5d0d`; E in commit `04c7ea5`, D in commit `a54ceb0`, two page fixes that go with D in commit `f486464`; checked in a browser, see "Open", item 1) |
| 7d. Fourth run, draft checks, second batch: a MAF limit of 0, changes in a direction no check looks at | 2 | done |
| 7e-1. Fifth run, second part: a window drawn before the demonstration was loaded is not refused as out of date (both reviewers) | 1 | done (merged in `7bb5d0d`) |
| 7e-2. Fifth run, second part, draft checks: a reference that lacks the maps read at a lowered load limit; a copy changed in step with its main map; a MAF limit of 0 already in the tune; a change the other way beside a difference the current tune carries | 4 | done (commit `a728966`) |
| 7e-3. Fifth run, second part, ignition analysis: a ticked log without knock data does not stop timing from being restored | 1 | done (merged in `a862b60`) |
| 7e-4. Fifth run, second part, documents: a file that cannot be read back; the fuelling check without the commanded mixture; the knock event list | 1 | done (commit `f606812`; the event list merged in `a862b60`) |
| 7e-5. Fifth run, second part: the boundaries of the power-mode delay bands are not treated as an axis | 1 | done |
| 7f-1. The check of the knock and clock fixes: six defects that show on the current code (two medium, four low), four gaps in the tests, statements in the documents that say more than the code does | 9 | done (the two defects of the log import in commit `ca5ee29`; the four of the ignition analysis, the gaps in the tests and the documents in commit `d1aed37`) |
| 7f-2. What the checks that have not run will report (server fixes, draft-check fixes, wideband rules, and the fixes of 7f-1 and 7g to 7j) | 3 | a guess until they have run |
| 7g. Seen by the agent that fixed the knock analysis and left as it was: the summary when a ticked log was skipped and restoring is off; the length of time the last row of a log stands for; the wording in the event list for a step placed where the retard was read | 1 | done (commit `3059f17`) |
| 7h. Found in the browser check of step 8: the reading quoted as "the leanest" in the lean-under-load findings was the one taken as power mode ended | 1 | done (commit `159a1cd`) |
| 7i. Found in the browser check of step 8: a serial port that fails was treated like an ECU that does not answer ("still trying" for good, a running recording left unsaved until Disconnect) | 2 | done (commit `b3c9588`) |
| 7j. Found while fixing 7i: a request to the serial port that never comes back (a write that blocks) left the link standing still, with a running recording unsaved | 1 | done (commit `e648200`) |
| 7k. Found while fixing 7f-1: knock retard that was already in place when it was first read did not stop timing from being restored elsewhere; a result without a knock event read "No knock activity" beside retard on rows that cannot be placed | 2 | done (commit `d1aed37`) |
| 7l. Found while fixing 7c-5 (D): the suggestions of a result were still accepted after a log it was worked out from had been read again (its file in the log folder had grown) | 1 | done (commit `7e97743`; a follow-up on the page in commit `f16d24b`) |
| 7m. Found while fixing 7l: a result did not say which logs it was worked out from (the ticks beside the logs can change after a run) | 1 | done (commit `bbb220d`) |
| 7n. Found by the independent check of the ignition fixes (the run of 2026-12-06 that was cut off; its notes and one failing test survived): knock retard on a row that holds no engine channel at all was seen by nothing and timing was restored; the advance multiplier was not read on rows that cannot be placed | 1 | done (commit `85bbed9`) |
| 8. Browser check of the final page | 1 | most of it done (see "Open", item 1); a last pass on the final commit is left |
| 9. Windows build, hash, hand-over | 1 | open |
| 10. Final report | 2 | open |
| 11. Hand-over for an outside audit, asked for on 2026-12-06: a brief in the repository that an outside reviewer (Codex) can work from | 1 | done (commit `1b85f39`: `AUDIT.md` and `AGENTS.md` in this folder) |
| 12. Comparison with RomRaider, FastECU and similar tuning software, asked for on 2026-12-06: a survey of what they do, a list of what gc8tune lacks, and a decision on what is worth building for this car | 3 | the seven surveys are in; the run (`wf_094d0aca-29b`) was ended by the usage limit at about 18:20 UTC before the list of what gc8tune lacks and its counter-check were written; those two agents still have to run |
| 13a. A channel of the logs laid over a map: the mean, lowest or highest reading on each cell (the "histogram" of other tuning software). Found on the way: a request that named a log twice counted it twice | 2 | done (commit `1cbeedb`) |
| 13b. Say by hand what a column of a log is, which the importer's own warning asks for: a setting goes by the name of the column, is believed within limits and is kept in the data folder | 4 | the importer part (commit `07c31d0`, 1 point) and the server part with its tests (commit `29db64c`, 1 point) are done; the card on the Logs screen, the documents and a pass in a browser are open |
| 13. The rest of what the comparison shows to be worth having, each part with tests, documents and a browser check | 3 | a guess. Since the owner's goal of 2026-12-07 (line 23) only what serves the live link, the logs and the coached loop is built, so the line went from 6 to 3 |
| 14-0. Outside review by ChatGPT, passed on by the owner on 2026-12-06: 27 findings against commit `26e6b0b`, with 25 Go tests and 3 browser checks. Received, kept in `docs/reviews/2026-12-06-chatgpt/`, and its Go tests run on the reviewed commit | 1 | done: all 25 fail there as the review says |
| 14-1. Review, work item 1: an edit that lands on a map other than the one shown; an old download link that returns a later draft; a suggestion to restore timing that outlives its reference; a file with a ROM id the program does not expect that can be edited and written | 7 | done (commit `30dd6da`): all four findings fixed, each with tests; browser check 37 of 37; 35 deliberate changes each noticed |
| 14-2a. Review, work item 2, findings 2.1 to 2.3: duty raised beside knock retard and a lean mixture; timing restored beside a lean mixture and boost over target, or with knock learning switched off. The rule for both directions is now written once (`against.go`): a change in them needs the logs to rule out knock, a lean mixture and boost over target on its cell; a held change is listed with its map, counted, and never accepted | 6 | done (commit `73a55dd`); browser check 22 of 22 |
| 14-2b. Review, work item 2, findings 2.4 to 2.7: fuel removed while the oxygen sensors disagree, on the word of a factory sensor column, or where rows with moving throttle lack the long-term trim; the MAF curve changed from airflow at its limit | 4 | open: Codex's branch `codex/oxygen-and-boost` holds an implementation; it is reviewed and merged under line 18 |
| 14-2c. Found in the browser check of 14-2a: the page writes a time or a duration just under a whole minute as "1:60" or "1 min 60 s" | 1 | done (commit `96c28d5`) |
| 14-3. Review, work item 3: what counts as measured (a clock unit in a column name; an advance multiplier in a unit or range it cannot have; the same recording opened twice; time across a gap; throttle that moves back and forth; pressure worked out with a stand-in barometer reading; an empty boost-target column; a saved recording opened again without its warning; drives not tied to a tune) | 14 | open |
| 14-4. Review, work item 4: the fuel-cut warning looks at the highest pressure only; the boost analysis learns from rows it calls inconsistent with the tune | 3 | open |
| 14-5. Review, work item 5: a knock event that opens another log of the same name; a Start page that is out of date loads the demonstration over unsaved edits; a change report that cannot be written; Connect stays disabled with two ports listed; exactly 4 % lean reported as more than 4 % | 5 | open |
| 14-6. A second look at the fixes of 14-1 to 14-5 by agents that did not write them, and what that turns up | 4 | a guess until it has run |
| 15. Tune Lab hand-off, passed on by the owner on 2026-12-06 (23:49 UTC): ChatGPT's comparison of its Tune Lab with this program. Found on the owner's archive: the newer tune files hold `pe_delay` as 1×5 where the definitions expect 1×4, and 16 stored `spark_charge_temp` values do not sit on the step the editor assumes. Also: tie each drive to the tune it was recorded with | 5 | 2 of 5 done: a file that holds `pe_delay` as 1×5 can be worked on, with that one table kept as it is (the definitions of the vendor's two versions were compared: the beta's give the table five values, and every other map of this ECU is defined alike in both). Open: the `spark_charge_temp` step (with line 22d), tying each drive to its tune, and what the fifth entry does in the ECU (issue 6 of the companion repository) |
| 16a. The owner's rule of 2026-12-06: the program reads and tunes with a narrowband or a wideband oxygen sensor, and from 5000 rpm on only with a wideband. In the rule for timing given back and duty raised | 2 | done (commit `73a55dd`) |
| 16b. The same rule in the fuelling check and the MAF calibration (the fuelling check kept it already; the MAF calibration took closed-loop fuel trims at any engine speed) | 2 | done with `ca5ccf5` |
| 16c. The AEM 30-0310 wideband the owner has: its analog output from AEM's own manual, the tune's wideband calibration checked against it, and a log of it recorded apart and merged by time | 3 | open; a guess |
| 17. The staged e-tuning loop asked for in issue 2 of the review repository: the closed-loop cruise revisions end to end, with restart and rollback replay | 8 | open; a guess. Codex's branch `codex/staged-cruise` (draft pull request 5 of the companion repository, `f5f16a0`) records which tune is installed and pairs drives with it; the candidate, its installation and the comparison of a fresh drive are still to be written |
| 18. Work with Codex as equals (owner, 2026-12-07): an independent review of Codex's branch `codex/oxygen-and-boost` (pull request 4 of the companion repository, `24b395e`: oxygen sources qualified; unsupported duty, timing, fuel and MAF changes held; unknown table shapes for looking only), then one rule made out of its implementation and the one of `73a55dd` | 4 | the merge and the one rule are done (commit `1ff049a`); the review has all four reports in (log import 8 findings, analyses 15, server 9, page 12: 44 in all, each confirmed by a second agent), and what it found is lines 22c and 22h; the review has still to be posted to pull request 4 |
| 19a. Owner's request of 2026-12-07 (line 19), the Bluetooth part, built from the vendor's public guide for beta 1.7.3.6 (its licence forbids decompiling): reconnect by itself when the link drops, with a running recording going on; "Find the tuner" asks every port to identify the ECU; the values chosen are kept per firmware id between runs | 3 | done on branch `claude/project-thread-tc5f8u` (commit `f3db71b`, pull request 2); browser check of the off, find, reconnecting and back states |
| 19b. Found while testing 19a: at the noise rate of the owner's own logs a damaged answer waited out the whole 1.2 s before it was asked for again (40 readings took about 20 s); a short loss of the link was not a gap in the saved recording; the retry status was changed in place while being written out (race detector) | 1 | done (commit `f3db71b`) |
| 19c. Line 19, the check: every Bluetooth and logging row of Codex's parity matrix (issue 7) and of the Logging table of the capability map, looked at against the code and its tests by two agents that only read and ran tests (2026-12-07, 17:03 to 17:20 UTC). Result in "Open", item 20 | 1 | done with the commit of 2026-12-07, 17:30 UTC ("Commit by commit") |
| 19d. Line 19 (from the check): the tuner's two Bluetooth ports told apart on Windows (outgoing or incoming, and the address of the device an outgoing port connects to, from the port's device instance id); the tuner found again by that address when Windows has given it another COM number, and a number now given to another device not offered for it; a port in use by another program, a port that is not there, a device out of reach and an ECU that does not answer each said as what they are | 2 | done with the commit of 2026-12-07, 17:55 UTC ("Commit by commit") |
| 19e-1. Line 19e, part 1 (the AEM 30-0310 on a second serial port while the link runs; split in four on 2026-12-08 after a study of the code): the controller's port opened only for reading (AEM's manual 10-0310: 9600 bit/s, 8 data bits, no parity, 1 stop bit, a value and CR LF), with DTR and RTS off and no way in the code to write to it; a claim table that keeps the ECU side ("Find the tuner", Connect, bringing a lost link back, the remembered port) off the controller's port and the controller off the tuner's; a reader that takes only a plain number in the range of the unit the owner set; its states; the reading shown on Live, not recorded and counted nowhere | 3 | done with the commit of 21:17 UTC ("Commit by commit") |
| 19e-2a. Line 19e, part 2a (split on 2026-12-08 after a study of the code, entry of 21:17 UTC): the controller's readings recorded as rows of their own, after the ECU's columns under a heading the program fixes (AEM 30-0310 (λ) or AEM 30-0310 (AFR)), only where the controller was started before Record; in time order, through the earliest time each source may still hand over, a row that would go back in time refused and counted, never a storage fault; the controller named in the drive details, which are left as they are without one, so that such a file is byte for byte as before; counts, notes and limits on the ECU's rows; recovery and the saved drives taking the one column more; on import, such a recording split in two: the ECU's part equal to the same file without the controller's rows and column (clock, pauses, warnings, every analysis), and the controller's readings a series that no analysis reads | 2 | open |
| 19e-2b. Line 19e, part 2b: the controller's series drawn on the Logs page in a panel of its own, at its own times, and named in Drive details | 1 | open |
| 19e-3. Line 19e, part 3 (P0 territory: it changes what counts as measured lambda): that one column of a live recording can be confirmed as a measured wideband under the oxygen rules; a value at the rich end of the range (lambda 0.55 or AFR 8.0 and below), in the other unit's range, or not a number, is no reading; AFR divided by AEM's 14.65, not 14.7; the confirmation asks what the controller sent on the bench while warming up and with the sensor unplugged, and the part is not shipped if those values cannot be told from readings | 3 | open |
| 19e-4. Line 19e, part 4, on the car (the owner's part): how often the controller sends, how many lines one read of the port brings, what it sends while warming up and with the sensor unplugged, and its delay against the ECU's readings | 1 | open; needs the car |
| 19f. Line 19 (from the check): a Bluetooth link that drops without an error (the port goes quiet) is waited for until Disconnect, also with "Reconnect by itself" ticked. Wanted: with the tick, a link that stays quiet is brought back like one whose port failed | 2 | done with `4bfdd56` |
| 19g. Line 19 (from the check): after a lost link is back, the graphs on Live join the readings before the break to those after it | 1 | done with `50a51f2` |
| 19h. Line 19 (from the check): values of the standard set that the ECU does not offer are left out without being named; a recording keeps its start only as the local time in its file name | 2 | done with `8e1bc0f` |
| 19i. Line 19 (from the check): four sentences of the capability map that the code does not keep: "tested with ... a virtual serial link" (that replay was Codex's, outside this repository), "the standard diagnostic values only" (an unconfirmed advance-multiplier address can be ticked), a wideband column "recognised and used" (used only once it is confirmed), and the 58 archived originals (Codex's replay) | 1 | done with the commit of 2026-12-08, 13:31 UTC ("Commit by commit") |
| 19j. Line 19: a direct Bluetooth socket connection as projectLAMBDA's own logs show it using, and the comparison against beta 1.7.3.6: not built or done here; said plainly in the capability map | 1 | done with the commit of 2026-12-08, 13:31 UTC ("Commit by commit") |
| 20. Two independent final reviews together with Codex (owner, 2026-12-07): each one a review here by agents that did not write the code, the same commit handed to Codex, and what both turn up fixed | 6 | open; a guess |
| 21a. Owner's request of 2026-12-07 (about 03:10 UTC): read every other Claude Code chat on this project before committing | 1 | done: the project thread and its coordinator were read to their start; see "Open", item 10 |
| 21b. The same request: check both repositories for new commits, branches, pull requests and comments | 1 | done at 03:25 and again at 03:52 UTC; Codex's newest commit is `4bb4cb5` |
| 21c. The same request: study the Japanese Subaru Select Monitor software and similar tools for a better link to the ECU and for functions worth having | 3 | open; Codex's notes on it are in the companion repository (`review/sources/subaru-select-monitor-japan.md`) |
| 22a. Codex's review of `52d0f2a` (four findings, with probes): replay its probes on the merged commit, and settle its optional rule that overshoot against a target at atmospheric pressure holds the whole engine speed | 2 | open |
| 22b. Codex's connection revision `4bb4cb5` (a time limit on opening the port and identifying the ECU, channels the ECU does not offer named, the names of Bluetooth ports): bring it in and review the three things it asks about | 2 | done: merged in `f62aee5` with line 23b; the limit of 30 seconds applies to connecting, and the 5 minutes to a lost link (`81a6f3c`) |
| 22c. What the review of `24b395e` found in the merged tree: 23 findings so far (A1 to A15 in the analyses, L1 to L8 in the log import), more to come from the server and page reviewers | 10 | 4 done with the merge commit: A1 (rows below 400 rpm), A2/L1/L2 (advance multiplier without a unit), A5 (fuel added under a hold), A8 (proportional boost control), A13 and A9 (thresholds), A14 (rich command). Open: A3/L3, A4/L4, A6, A10/L5, A11, A12, A15 (documented only), L6 to L8 |
| 22h. The same review, server and page (S1 to S9, G1 to G12, listed under "Open", item 16), as far as lines 15, 22c and 23s do not cover them: S7 with G8, S8, S9, G3, G4, G9, G10, G12 | 5 | open; a guess |
| 22d. Codex's two further findings: retyping a cell's original number stores a different number on a row off the grid (issue 6); the cruise picker offers a recording of the installation before (pull request 5) | 2 | open |
| 22e. The vendor's beta is now 1.7.3.6 (the scan was of 1.7.2.1): download and scan it, bring the scan report and the capability map up to date | 2 | open |
| 22f. The project thread's Bluetooth branch (holding and finding the link, readings remembered per ECU): merge and review it when it is pushed | 3 | merged on 2026-12-07 at 04:16 UTC (fast-forward to `6a7d12b`); the whole suite passes on it. Looked at before the merge: its search for the tuner sends the identify request and nothing else, and the SSM client still has no request other than identify and read. Codex reviewed it (three findings, line 23n), which is the review by someone who did not write it; all 3 points |
| 22g. What the Select Monitor tools show to be worth having: an event marker with history before the event, two time cursors, an acquisition record beside each CSV | 3 | open; a guess. The fast and slow groups of readings moved into line 23f, so the line went from 5 to 3 |
| 23a. The owner's goal of 2026-12-07 (03:55 and 04:00 UTC; "Open", item 11): a coached loop from one of the four 93-octane base maps to a final map checked at full throttle in gears 1 to 5, the program choosing the values to read for each step, projectLAMBDA writing to the ECU. Written into `AGENTS.md` and this log, and passed to Codex | 1 | done |
| 23b. Codex's stack on the way to that goal (`f5f16a0`, `4bb4cb5`, `acf2780` in the companion repository): a time limit on connecting, the values the ECU does not offer named, every standard value the ECU offers selectable together in one scan with its rate shown. Merged three ways into this branch, and the decoding across frames and the failure cases reviewed as Codex asks | 3 | done: merged in `f62aee5` (2026-12-07, 04:37 UTC), the whole suite passing; the review found line 23p |
| 23c. The design of the coach: the stages, the values each one reads, what the driver is told, what counts as a usable pass, what ends a pass early, which analysis builds the revision, what must hold before the next stage | 2 | open |
| 23d. Knock information on the live link. The link reads a standard knock value and a knock switch whose meaning on this ECU is not confirmed (finding A3/L3 of line 22c); the advance multiplier, fine learning and feedback knock that projectLAMBDA's logs carry are read by the vendor's program at addresses this program does not have. Without it no stage under load can be run from the program's own link | 3 | open; needs the owner (see "Open", item 11) |
| 23e. The stage engine in the server: the stages, their state kept across restarts, which revision is installed, tests against the simulator | 4 | open; a guess |
| 23f. The values to read chosen by the program for each stage, and the rate a stage needs checked against the rate the link gives. Fast and slow groups of the standard set were studied on 2026-12-08 and not built: at most 6.7 scans a second against 5.9, worked out, and empty cells that three analyses misread (line 23cq; entry of 13:31 UTC) | 2 | open; a guess; with the coach |
| 23g. Passes recognised while driving (the gear from the ratio of road speed to engine speed, throttle, the sweep of engine speed, temperatures) and warnings to lift (knock, a lean mixture, boost over target) | 4 | open; a guess |
| 23h. The page: what to do next in a few large words, progress per stage and gear, the result of each pass | 4 | open; a guess |
| 23i. The full-throttle stages: each of gears 1 to 5 covered, only a wideband from 5000 rpm on, gears 4 and 5 marked for the track, the revision from the passes under both sets of rules, a check drive after each flash | 5 | open; a guess |
| 23j. The start: one of the four base maps opened from the owner's own copy, its boost level read from its own tables, the limits of the loop taken from it | 2 | open; a guess |
| 23k. Simulated drives for every stage, with knock, a lean mixture, boost over target and a lost link put in, so that the loop can be tested end to end without the car | 3 | open; a guess |
| 23l. The documents for the loop (user guide, safety and limits), every sentence literal, and a browser check | 3 | open; a guess |
| 23m. A review of the coach by agents that did not write it, and what it turns up | 4 | a guess until it has run |
| 23n. Codex's review of the reconnect and port-search code (companion repository, `9d32698`): a port that opens after the search has reported still got a request; a found port was reported while the search still held it; a lost link whose port hung while opening stayed "reconnecting" past its 5 minutes with the recording unsaved | 2 | done: `abb3f63`, `abb7b93`, `81a6f3c`, each with Codex's test taken over and tests of this side beside it |
| 23o. The owner's two uploads (SubieScope, PROTOCOL; both GPL, so ideas and facts only) and `bad-antics/blackflag-ecu`: what is worth taking for the link and the coach | 2 | done: both studies are in, and what they are worth is in "Open", item 15. The first thing both show is the continuous read (line 23q), which is in. Codex has written its own study of PROTOCOL (`39efe10`) |
| 23p. Found in the review of line 23b: an answer from the ECU that arrives late was read as the values of the next request (32 values of other addresses in a reading that reported no error). Also the test Codex asked for: a link lost in the middle of a two-request reading | 2 | done: `5c30fc1`, `45edbb5` |
| 23q. Codex's second stack (companion repository, `b2f64b3`, `a3ccb9e`, `5de7a01`): recording from the first complete reading, the age of the reading shown, a damaged answer asked for again sooner, the continuous read of a fixed set of values (the "workaround" at 4800 baud the owner asked both sides to use), recordings written to disk as they are made, builds for Windows on ARM. Merge it three ways, review it, and settle how it sits with line 23p | 5 | done on 2026-12-07 at 05:50 UTC: merged three ways (base `acf2780`, 23 conflicts) with the late-answer handling of line 23p, the reconnect and the marked gaps kept. Added in the merge: a continuous read whose port fails is brought back by "Reconnect by itself"; the recorder on disk writes the gap column; a test that only identify and read requests are written. A continuous read is ended with a serial break, which the rule "identify and read, nothing else" did not cover: it is written into `AGENTS.md` as an exception the owner has not ruled on ("Open", item 13). The whole suite, the race detector on the link and the server, the three Windows builds and a browser check of the Live page (30 of 30) pass. None of it was run on the car |
| 23r. Codex's finding in the log import: two rows a day and 250 ms apart in the format of the PROTOCOL app are read as 250 ms apart, and the clock is called measured (`review/sources/protocol.md` in the companion repository, `39efe10`) | 1 | done with the commit of 2026-12-07, 13:07 UTC ("Commit by commit"), with four more defects the attack on it found |
| 23s. What the review of the continuous read found ("Open", item 13; sent to Codex in issue 1 of the companion repository): a connect by polling does not look for a stream left running by a link that was retired; an adapter that does not pass a break leaves no way to end a stream; Disconnect can close the port under a stop when the wait for the reader is set shorter than the stop takes; the simulated car shows -64° as its knock signal since that value lost its key in `1ff049a` (this line named `f62aee5` before, which was wrong) | 2 | 1 of 2 done: the fourth point (`9e26dfd`) and the first (the line is checked before the first request of every connection, line 23u); the third is to be built; the second needs the owner |
| 23t-1. Codex's review of `037da41` (companion repository, `review/2026-12-07-037da41.md` at `59d661f`; issue 1, 05:49 UTC), the reader: an answer as long as the one that is waited for was taken for it. Live values were read from a late answer to the trouble-code request and the other way round, a reading of the same values was an older one, and an answer of a stopped continuous read was read as "no codes" or as the first value of the next continuous read | 4 | done: every read request asks for a size that no answer still on its way has, and when no size is left the ECU identifies itself first ("Open", item 14). Codex's three reader fixtures pass and return the current values in every case. Not tried on the car |
| 23t-2. Same review, reconnect: closing the port that failed can outlast the time limit of a lost link, and a port that opened in time can still be announced after the limit | 2 | done with the commit of 2026-12-07, 12:59 UTC ("Commit by commit"), with two more defects the attack on it found |
| 23t-3. Same review, recordings: the result of an older recording that finishes late can take the place of the newer one in the status | 1 | done: the guard was in the merged tree; its test came with the commit of 2026-12-07, 12:59 UTC (`TestAnOlderRecordingFinishedLateLeavesTheNewerOneInTheStatus`) |
| 23t-4. Same review (companion issue 7): what is remembered for an ECU is what it delivered, not what was asked for, so a value that was missing once is not asked for again | 1 | done with the commit of 2026-12-07, 13:07 UTC |
| 23u. Codex's review of `e4c851a` (companion repository, `review/2026-12-07-e4c851a.md`), the reader: a read lengthened by repeating its last address gives a wrong reading on an ECU that answers each distinct address once; an answer split across the stop of a continuous read is read as another; the ninth request to identify is not counted; a damaged answer frees its length; another ECU in the middle of a session is read on; a reopen after a break the ECU ignored takes the old stream's answers. Also what the rework turned up (a late answer in two parts after an identification; a silent ECU ending the link after about 23 minutes; an adapter's own bytes stopping every connect; the SSM id in the message) | 6 | done with the commit of 2026-12-07, 12:26 UTC (`d75be25`, "Commit by commit"); Codex's probes replayed there. Not tried on the car |
| 23v. Codex's review of `b66b4e9`: the delay table of five values is shown under engine-speed bands it does not have; the exception for a second size is not limited to the documented one | 2 | open |
| 23w. Codex's continuity probe: a reading that is missed on a connection that stays up is not marked in the recording, and a row across it reads as continuous | 2 | done with the commit of 2026-12-07, 13:39 UTC ("Commit by commit"): Codex's `1090da9` |
| 23x. Codex's pull requests 9 and 10 of the companion repository: the SHA-256 of every saved recording (`f410759`), and on top of it the ROM id, SSM id, selection and recorded values of every recording (`35ea5c8`). Review and take them | 2 | done: pull request 9 with the commit of 2026-12-07, 13:18 UTC (`fe3c027`), pull request 10 with the commit of 2026-12-07, 13:30 UTC (`988ce10`) |
| 23y. The owner's request of 2026-12-07 (the goal given with `/goal`): look into the limit on how much the vendor's adapter logs at once, and improve the output where it can be. Explain the limit with evidence; show the bytes a selection costs and the readings a second to expect on the Live page | 3 | done with the commit of 2026-12-07, 12:38 UTC ("Commit by commit"): "Line limit" and the figure for the values ticked; the explanation is in the user guide ("How many values, how fast") and in the reply to the owner that follows this commit. The evidence: the archived recordings carry about ten answers of 47 bytes a second, which is about all a 4800 baud line carries |
| 23z. Two of Codex's probes of the continuous read (`TestReviewStreamErrorWithLiveTraffic`): after a read error with a break the ECU ignores, the link is opened again by itself; a device removed at the first break of the trial is retired instead of held for Reconnect. Both fail the same way on `b66b4e9` | 2 | open |
| 23aa. The owner's upload of 2026-12-07, the *Subaru Performance Handbook* (PDF): what in it applies to this car and to the coach, checked page by page and recorded with page numbers (item 19 under "Open"). A change it calls for gets a line of its own (23an). This line had no row until now | 3 | done with the commit of 2026-12-07, 15:06 UTC ("Commit by commit") |
| 23ab. Codex's replay `dates` (companion issue 12): on `867ad51` the MAF proposal took 80 trim readings 13 hours apart, after 26 rows without a time at the start, for readings 0.1 s apart and proposed seven cells; the same readings with every date proposed none | 1 | done with the commit of 2026-12-07, 13:54 UTC ("Commit by commit") |
| 23ac. Codex's reader acceptance (issue 1, 13:29 UTC): Disconnect while the first identification of a Connect is under way still lets two more reads go out (`3bc1858` stopped this only for a lost link being brought back) | 1 | done with the commit of 2026-12-07, 14:04 UTC ("Commit by commit") |
| 23ad. Codex's comment on issue 12 (13:41 UTC): in a time column of elapsed seconds whose every step is 13 hours, no step is a pause, and a value is read off the line between two rows 13 hours apart (2,000 rpm halfway between 1,000 and 3,000); in a dated log a step of 12 hours or more is always a pause | 1 | done with the commit of 2026-12-07, 14:36 UTC ("Commit by commit") |
| 23ae. Codex's issue 13: the airflow analysis counts readings from stretches of the owner's logs whose clock the companion archive found disturbed. Wanted: an exclusion tied to a file's full SHA-256 and its row ranges, kept with the owner's logs and never in a repository, applied only to that exact file, with a gap where good timing resumes | 3 | done with the commit of 2026-12-07, 15:45 UTC ("Commit by commit") |
| 23af. Codex's issue 14: on a link that is up, an error from setting the read timeouts of the serial port (on Windows, SetCommTimeouts) is dropped; the reading goes on with the old setting, and Live shows no error, or blames a silent ECU | 2 | done with the commit of 2026-12-07, 14:14 UTC ("Commit by commit") |
| 23ag. Codex's handbook point 2: some of the owner's logs hold intake temperatures stuck at -40 °C. Keep them as raw readings, mark them unverified, and draw no temperature conclusion from them | 2 | done with the commit of 2026-12-07, 14:54 UTC ("Commit by commit") |
| 23ah. Codex's comment on issue 12 (14:09 UTC): a time column that begins with 26 numbers (elapsed seconds) and goes on with 80 dates 13 hours apart, with or without 26 empty cells between, is read as a column of numbers: the dated rows are given times 0.1 s apart, and the airflow analysis proposes seven cells from them. Wanted: the spacing of the dates kept, or those rows held, and no tuning evidence from the sparse part | 2 | done with the commit of 2026-12-07, 14:36 UTC ("Commit by commit") |
| 23ai. Codex's PR 15: find saved drives by date, and read any 50 rows of a saved drive in the program, also beyond the analysis import limit | 3 | done with the commit of 2026-12-07, 14:25 UTC ("Commit by commit") |
| 23aj. Codex's PR 18: named logging profiles for each identified ECU (ROM id and SSM id). To be reviewed by changing only the SSM id between two identifications and checking the saved original | 3 | done with the commit of 2026-12-07, 17:30 UTC ("Commit by commit"): Codex's PR 18 (`d1a89a6`), taken as it was |
| 23ak. Codex's issue 16: a read error from the serial driver during the short read before a request is dropped; the request goes out and Live shows no error. Wanted: the error with its cause, bytes that came with it handled as received bytes are, nothing sent after it, and the ordinary end of the link when it keeps failing | 2 | done with the commit of 2026-12-07, 15:14 UTC ("Commit by commit"): Codex's PR 21 (`844eeac`), taken with two changes of wording |
| 23al. Codex's issue 17: a pressure column whose heading says it is relative to sea level is read as pressure relative to the local atmosphere. Wanted: the fixed reference kept where the heading names it, local gauge pressure worked out from a measured barometer, a missing barometer kept apart from a known one, or such a column held with a note | 2 | done with the commit of 2026-12-07, 15:14 UTC ("Commit by commit"): Codex's PR 20 (`1dc156d`), taken as it was |
| 23am. Codex's comment on issue 7 (14:30 UTC): after a port that fails for good, a saved drive cannot be told from one stopped by hand, in its details or in the history. Wanted: why the drive ended and how many readings failed after the last good one, kept with the drive; older drives read as ended for a reason not known | 2 | done with the commit of 2026-12-08, 01:48 UTC ("Commit by commit") |
| 23an. Handbook p. 212, in its pages on a later ECU generation: the factory ECU ignores knock feedback above 6000 rpm. Whether AE481 does is not known. Proposed: a row at or above 6000 rpm does not show quiet running, so it holds timing given back and wastegate duty raised on the cells it has a share in, as a row without a knock reading does. Asked of Codex first: in the 58 originals, a knock step between two readings that are both at or above 6000 rpm would show that AE481 acts on knock there | 3 | open |
| 23ao. Codex's comment on issue 12 (14:48 UTC): 81 cells of `N/A` before 80 dated trim readings 13 hours apart make the whole time column an estimate, and the MAF proposal then counts all 80 at 0.1 s apart and proposes seven cells; a clock written with AM/PM and a time zone offset (`2026-12-01 07:00:00.000 AM +09:00`) is not read either. Wanted: the valid times and their long gaps kept, the rows still shown, and no evidence that rests on duration taken from an estimated timeline | 3 | done with the commit of 2026-12-07, 16:30 UTC ("Commit by commit") |
| 23ap. Codex's PR 19 (comment on issue 7, 14:53 UTC): six more switch and relay states that the ECU lists one by one (ignition switch, blower fan switch, camshaft and crankshaft signals, intercooler washer relay, fuel pump relay), each offered only where the ECU's identification says it has it. To be reviewed like PR 18 | 2 | done with the commit of 2026-12-07, 17:30 UTC ("Commit by commit"): Codex's PR 19 (`372cfc5`), taken as it was, one bullet of the safety page placed by hand |
| 23aq. Codex's issue 22 (15:09 UTC), on line 23ag: (1) a column set by hand to intake temperature, from an instrument of the owner's own, is called the number the ECU reported by the drive projection and the boost analysis; (2) on **Live**, a reading of -40 °C (the ECU's byte 0) is shown without a word on whether the sensor can be trusted until the drive is opened as a log; (3) the projection says a tune gave a boost target from the intake temperature when that tune's target was blank; (4) readings of -40.04, -40.00 and -39.96 °C are said to be all -40 °C. Wanted: ECU wording only where the ECU is the source; the caveat on **Live** at the reading, the value still logged; results counted for each tune; a reading that does not change judged on its unrounded values | 3 | open |
| 23ar. Codex's issue 23 (15:11 UTC): where a log has no boost target, a held cell's evidence says boost was up to 12 kPa above its target (a target worked out from the tune and the intake temperature), while the same cell says that whether it was above its target is not known; the claim spreads to a throttle cell the log never visited, and the held cells of the ignition analysis do the same. Wanted: the hold kept; an estimated target named as one, with what it rests on and what the log covers; an overshoot stated as measured only against a logged target | 2 | open |
| 23as. Found while doing line 23ao: a line that begins with `#` is taken for a comment wherever it stands, also among the data rows. Where the time is the first column and a cell there holds `#N/A` (as a spreadsheet writes for a missing value), the row is dropped with all its readings, and the notes do not say so. Wanted: such a row read, or at least counted in the notes | 1 | open |
| 23at. Codex's review of line 23ae (comment on issue 1, 17:23 UTC; the reproducer is on issue 13): the owner's list of disturbed clocks still loads when a hash is listed twice, or when a stray bracket follows the list. Wanted: a decision on what such a list holds, kept by a test | 1 | done with the commit of 2026-12-07, 19:28 UTC ("Commit by commit") |
| 23au. Codex's issue 24 (17:11 UTC), on line 23ao: a wideband reading of an outside controller, on a row whose own time was assumed, is moved by the controller's delay onto ECU rows whose time was read, and then sizes fuel and airflow changes (12 made-up files: 36 such readings, two fuel cells and seven airflow cells changed; none of it from the owner's logs, which are narrowband). Wanted: a reading moved from a row whose time was assumed sizes nothing; a lean one is still a reason to hold; no duration said on an assumed clock | 3 | done with the commit of 2026-12-07, 18:08 UTC ("Commit by commit") |
| 23av. Codex's PR 25 (17:23 UTC): injector duty worked out on **Live** from the engine speed and the injector pulse width of the same complete reading (one injection per engine cycle), shown as worked out, the recorded columns unchanged. To be reviewed | 2 | open |
| 23aw. Found while doing line 23au: the fuelling and airflow checks compare a length of time added up over rows with 0.3 s or 0.5 s as it is, and such a sum can fall just short of it in floating point. Three lean readings under load 0.1 s apart at 29.7, 29.8 and 29.9 s add up to 0.29999… s, and the serious finding for 0.3 s of lean running is not given. The runs of lean readings already allow for this (`timeSlack`); the findings for lean running, the load limit, the wideband without the commanded mixture, power mode without a wideband reading and the two oxygen sensors, and the time of steady running, do not. Wanted: each of them met by a sum within `timeSlack` of it, with a test at each threshold | 2 | open |
| 23ax. Found while doing line 23au: findings that add up time over rows still count a row whose time is an assumption at a usual step of the log, and say for how long: high injector duty, airflow at the MAF limit, load at the load limit, power mode without a wideband reading or without the commanded mixture. The user guide says that how long the engine ran somewhere is not known from such rows. Wanted: such rows counted, not timed, in those findings too, as the lean findings now do | 2 | open |
| 23ay. Codex's issue 26 (17:55 UTC) and its comment of 18:00 UTC on issue 1: with **Reconnect by itself** ticked, a lost link was tried again on the same COM number. When Windows gave the tuner's adapter (A) another number and the old one to another Bluetooth adapter (B) that reports the same firmware and SSM ids, the attempts read B into A's recording and B was remembered (Codex: 5 to 7 requests to B, 3 or 4 of B's rows in A's file). On the page, the chosen port, the note shown with it and the port Connect sends could disagree after **Look again**. Wanted: a lost link brought back only through A's device, on its port or its one port under another number; ended, with the drive saved, where that cannot be told for sure; no request to B, no row of B, B never remembered; ports without a device as before; the port checked again where its number changes between listing, choosing and opening; on the page, choice, note and Connect in agreement | 6 | done with the commits of 2026-12-07, 19:00 UTC (the program's part) and 19:08 UTC (the page's part) ("Commit by commit") |
| 23az. Found while checking line 23at: with **Open new logs as they appear** ticked, a log written just after the box was ticked can carry a time stamp from just before that moment, and is then taken for one that already lay in the folder and is never opened by itself. On this Linux machine the kernel stamps files from a clock that moves in 4 ms steps, while the program's clock does not; in four failed runs the file's stamp lay 0.1 to 1.3 ms before the moment the box was ticked. It makes `TestTheClockExclusionListInTheDataFolderHoldsItsStretches` fail now and then (2 of 6 runs of three clock-list tests together, none of 3 runs of it alone). On Windows, Go takes the time of day from the system time, which moves in steps, and NTFS is thought to stamp files from the same time, so it may not happen there (not checked). Wanted: a log that appears after the box was ticked is opened, also with a coarse stamp, and what lay in the folder then is still left alone | 2 | done with the commit of 2026-12-07, 21:21 UTC ("Commit by commit") |
| 23ba. Codex's review of 19:25 UTC on issue 1, with its receipts on issue 26: when adapter B answered on the port that had been A's, with the same firmware and SSM ids, and Windows' records could not say what that port was once the ECU had answered, the records read before the port was opened stood, and three of B's rows went into A's drive, at Connect and at a reconnect attempt. "Find the tuner" read the records once more after it had closed the port again. Codex's report adds a port name given to two records, the device's ports counted among the listed ones only, and a request for other values from a second window, sent without a device, that opened B on the port of the link that was up. Wanted: no read request to B and no row of B at Connect and at a reconnect attempt, no B given as A's in "Find the tuner", and the cases with a positive match or where no port was ever identified as before | 4 | done with the commit of 2026-12-07, 19:57 UTC ("Commit by commit") |
| 23bb. The page's part of the same review (browser receipt on issue 26): a list of the ports that gives their names only can make the page forget A, after which **Connect** sends B without anyone having chosen B. Wanted: the device last confirmed for the chosen port kept across a list without device data, to be confirmed again by the next list and dropped only when another port is chosen by hand; while it is not confirmed, the page says so and chooses nothing by itself. The notice of "Find the tuner" shown only while both the port and the device it found are the ones chosen | 2 | done with the commit of 2026-12-07, 20:15 UTC ("Commit by commit") |
| 23bc. Codex's issue 27: in a made-up capture of 300 rows at 8 Hz with four pairs of different wideband readings at the same source time, swapping 1.20 and 0.80 lambda within the pairs turns the fuelling check's 0.5 s lean warning into none, and the MAF check's four lean readings into none; it did so before line 23au too. Such readings are not used for sizing. Wanted: both extremes kept when the warning range is formed at a shared source time | 2 | done with the commit of 2026-12-07, 21:50 UTC ("Commit by commit") |
| 23bd. Codex's report of 19:25 UTC on line 23au: one untimed 0.80 reading about 24.9 s after a measured lean reading changes the fuelling check's report from 1.0 s to 0.5 s plus four rows marked untimed, though that reading lies outside the 0.5 s warning window. Wanted: the readings each result rests on named, and a reading outside the window changes nothing | 2 | done with the commit of 2026-12-07, 20:34 UTC ("Commit by commit") |
| 23be. From the same report: the wideband's readings are aligned twice for each analysis (12,845,056 bytes allocated for a 100,000-row file, against 6,422,528 for one alignment, by Codex's measurement on Linux). Wanted: one pass gives both the readings and their timing marks | 1 | done with the commit of 2026-12-07, 22:02 UTC ("Commit by commit") |
| 23bf. From the same report (issue 7): after a return to the same ECU, which now offers the MAF voltage, both Live windows still say that the ECU "did not advertise" it while showing it as available. Wanted: the note says that it was not available when this drive started | 1 | done with the commit of 2026-12-07, 22:13 UTC ("Commit by commit") |
| 23bg. From the same report (issue 7): when A moved from COM7 to COM15 and then to COM19 while a drive was recorded, the saved drive and a fresh import of it kept both gaps and all nine readings, but neither change of port. Wanted: the port changes kept with their drive, without the device address | 2 | done with the commit of 2026-12-07, 23:01 UTC ("Commit by commit") |
| 23bh. Codex's PR 28 in the companion repository (exports that keep held rows held when they are opened again without the exclusion list they were made with): review, and take it or say why not | 2 | done with the commit of 2026-12-08, 00:31 UTC ("Commit by commit") |
| 23bi. Codex's review of 20:37 UTC on line 23bd: a reading on a row whose time is an assumption must count in a row's range and flag the row on the same side of the half-second boundary, before the row's moment and after it (0.499999 s, 0.5 s and 0.500001 s). Wanted: a test of that boundary kept in the repository | 1 | done with the commit of 2026-12-07, 20:47 UTC ("Commit by commit") |
| 23bj. From the same review (issue 26): while A is connected, an older window that remembers B at the same COM number changes only the logging profile; when B has that number back, the server opens B and a new drive holds B's readings. Wanted: a profile change applies to the connection that is open, never to a window's remembered port and device | 2 | done with the commit of 2026-12-07, 21:08 UTC ("Commit by commit") |
| 23bk. From the same review (issue 26): on a fresh start while Windows cannot say which device each port belongs to, choosing by hand the port remembered for A sends it without A, and B is read on it. Wanted: the remembered device goes with its remembered port when that port is chosen by hand while Windows cannot say whose it is | 2 | done with the commit of 2026-12-07, 21:08 UTC ("Commit by commit") |
| 23bl. From the same review (issue 26): two device records claim COM7, and the second record's instance ID cannot be read though its port name can; the Windows walker skips that name and takes COM7 as A's. Wanted: each readable port name read on its own, so that a record without an ID that claims the same port makes the port ambiguous | 2 | done with the commit of 2026-12-07, 21:08 UTC ("Commit by commit") |
| 23bm. From the same review (issue 13): a valid exclusion list with an unrelated field spelled `fıles` or `fİles` is rejected as naming `files` twice, though Go's JSON reader takes neither for `files`. Wanted: the check for a field named twice uses the reader's own equivalence of field names | 1 | done with the commit of 2026-12-07, 20:55 UTC ("Commit by commit") |
| 23bn. Found while doing line 23bc: a wideband reading can count for no sample. With rows 1/8 s apart, then 1/16 s apart, a reading on every row and a delay of 0.25 s, every other reading of the first 0.25 s after the rate doubled lies in no row's range: the rows whose moment lands there lie 1/8 s apart, and each lands exactly on a reading. And where a wideband logged faster than the ECU is merged in on rows of its own, the readings between the moments of two samples, other than the nearest ones, count for no sample, since the analyses judge the rows of the ECU only. A lean reading there is not seen. Wanted: every reading counts for a sample whose moment lies next to it, or the documents say plainly which readings are left out | 2 | open: since line 23bv each reading of a verified wideband counts on its own in the lean findings and the holds; since line 23bx a reading judged against no ECU poll holds the polls nearest it where it is lean, and the documents name those readings; a test of the case above is still to be written |
| 23bo. Codex's review of 22:05 UTC (issue 26): a link came up on COM7 while Windows could not be asked which device each port belongs to. A window that had COM7 listed as A's asks for other values on it and sends A, after A has moved to COM9 and B has COM7; since line 23bj such a request dropped A, and B was opened and recorded in a new drive. Wanted: no opening of B from that request; with A throughout, the new drive A's only; with the link off, B chosen and **Connect** still read B | 2 | done with the commit of 2026-12-07, 22:26 UTC ("Commit by commit") |
| 23bp. From the same review (issue 27): with a valid 1.20 and an invalid 0.00 at each of four shared times, the fuelling check and the MAF analysis both lose the lean reading, though the 1.20 upper end is kept and sizing is withheld. Wanted: the invalid reading flagged, the lean reading kept, how long it lasted and sizing left unqualified | 2 | done with the commit of 2026-12-07, 22:34 UTC ("Commit by commit") |
| 23bq. From the same review: Codex's PR 29 in the companion repository (the watched folder: files that are taken away once seen, data of a file that cannot be read, settings of two watchers that overlap): review, and take it or say why not | 2 | done with the commit of 2026-12-08, 00:59 UTC ("Commit by commit") |
| 23br. Codex's receipt of 22:39 UTC (issue 7, on `8c33833`): a drive was started with **All ECU-advertised standard channels** while the ECU offered the engine speed only; after a reconnect the same ECU offers the MAF voltage as well. The drive rightly stays with the engine speed, but both Live windows say "Reading all ECU-advertised standard channels" and disable that button. Wanted: the value the ECU now offers shown as not read, and a way to start a new drive with it on purpose, the old file left as it is | 2 | done with the commit of 2026-12-08, 00:07 UTC ("Commit by commit") |
| 23bs. Codex's review of 22:33 UTC (issue 26, on `f9bd586`) and its PR 30 in the companion repository: on a link whose device Windows could not name, adapter B, reporting the same ECU ids and given A's port, is brought back into A's drive by itself (rows of 3,000 rpm among A's 1,000 rpm), and a change of logging profile can open B. Wanted: no reading of B in A's drive, whether Windows lists B before the port is opened or after the ECU has answered; a conflict found before anything is closed leaves A recording, one found later ends A's drive before B adds a row; review PR 30, and take it or say why not | 3 | done with the commit of 2026-12-07, 23:42 UTC ("Commit by commit") |
| 23bt. Codex's review of 23:26 UTC (issue 27, on `6f71d7c` and `f2cd65b`): with the external controller's readings the same at 8 per second, and four separate lean readings among them (1.20, with a 0.00 at the same time and 0.80 on either side) at 4, 8, 12 and 16 s, changing only the ECU log from 4 to 8 rows per second changes how long "Leaner than commanded under load" and "Wideband read very lean in power mode" say the lean readings lasted from 1.0 s to 0.5 s; a lean stretch of 2 s is given as 2.0 s at both rates. Wanted: for such separate readings, the warnings, the four readings and their times kept, and how long they lasted given as not known; the 2.0 s of the lean stretch kept | 2 | done with `193717e` (Codex's PR 32, line 23bv; "Commit by commit") |
| 23bu. Codex's PR 31 in the companion repository (on `f2cd65b`): in a copied or edited recording, **View rows** names the ports of a note that the link was lost on one port and came back on another also where no reading after it says the link was lost (the note above the first reading, before a row whose "Link lost before this row" is 0, or in a file that has only "Scan missed before this row"), though importing the file drops them; and where that flag is 2, −1 or 0.5, **View rows** refuses the row, while importing keeps the ports and exporting writes them beside a 1. Wanted: the ports named only before a later reading whose flag is exactly 1, in both; review PR 31, and take it or say why not | 2 | done with the commit of 2026-12-08, 00:16 UTC ("Commit by commit") |
| 23bv. Codex's PR 32 in the companion repository (on `9ee9e6e`): the fuelling check and the MAF calibration judge each reading of a verified wideband at the time it was recorded, also one between two ECU polls, which holds the cells or points of both polls where it cannot be judged against one; how long lean readings lasted is counted by the controller's times (line 23bt); a file in this program's own layout can mark a row whose time was placed between two written ones (`I`). Wanted: review PR 32, and take it or say why not | 3 | done with `193717e` ("Commit by commit") |
| 23bw. Found by the review of PR 32 in the code before it as well (SAFE-1): with a long-term trim of +3 to +6 %, a poll near its command already reads more than 4 % lean once the trim is taken out, so a lean controller reading between two such polls does not take their place, and the MAF points of the polls lose 3.8 to 6.2 % of their airflow where the controller read 10 to 12.5 % lean; the fuelling check holds the cell. Wanted: such a reading holds the points it lies on, with a test that fails without it | 2 | done with `52d9faa` ("Commit by commit") |
| 23bx. Found by the same review in the code before PR 32 as well (SAFE-2): a controller reading that lies, after the delay, after the last ECU row before a pause or the end of the log, or before the first row after a pause, is judged against no row. A wideband that read 12.5 % lean through a two-second break in the ECU link, or after the ECU log stopped, holds nothing, and fuel and airflow are taken out of the cell on both sides of the break (4.0 and 6.2 %) without a finding. Wanted: such readings hold the cells and points of the nearest rows and are reported, with tests | 3 | done with `8a57aa6` ("Commit by commit") |
| 23by. Found by the same review (SAFE-3; PR 32 fixed half of it): a lean reading between two polls at different engine speeds passes the timing and duty holds the operating point of the nearer poll only. In a ramp at 800 rpm a second, the boost row that only the other poll touches still got 2.70 more wastegate duty next to a reading 12.5 % lean. Wanted: the mark covers the operating points of both polls, with a test | 2 | done with `02d971e` ("Commit by commit") |
| 23bz. From the mutations of line 23bv: of the first 39 mutations run on PR 32 with its changes, on the code before the last of them, 19 were not caught, nearly all of them holds and exclusions that the fuelling check takes from the controller's readings. Wanted: the whole run on the committed code, and a test for each that is still not caught, or the reason none can catch it | 3 | done with `b03230a` ("Commit by commit") |
| 23ca. Found while writing the tests of line 23bx (in the code before it as well): a log merged by time whose first two rows under the header hold only the controller's reading, as where the ECU is polled on every fourth row, is read with no time column and none of its columns recognised: the header is taken only where a mostly numeric row follows it within two lines, and empty fields count against that. Where only the first row under the header holds only the controller's reading, it is taken for a row of units and dropped, with a warning that says it was not read as one. Wanted: such rows read as rows, with tests | 2 | done with `c2d22af` ("Commit by commit") |
| 23cb. Found by the review of line 23bx before its commit (finding 1; in the code before it as well): a lean reading that the fuelling check counts but cannot judge against one poll (one judged against no poll, or one between two polls that is lean against one of them only) holds the fuel cells of its polls, but no timing or wastegate duty: next to a reading 12.5 % lean judged against no poll, the ignition analysis gave timing back on the cells of both polls, and the boost analysis added 2.70 more wastegate duty. Line 23by is to make a lean reading between two polls hold what it would hold on each of them. Wanted: these readings too, with tests | 2 | done with `02d971e` ("Commit by commit") |
| 23cc. Found while writing the tests of line 23ca (in the code before it as well): a line above the heading with as many fields as the heading once a delimiter at the end of the line is dropped (a title followed by delimiters, a line of group names over the columns) is taken for the heading where a row with a number or a clock time in at least half of its fields lies within two lines of it; since line 23ca, also where a row of readings of one source lies there whose readings all sit under filled fields of that line. The columns are then named from that line, and the real heading, directly under it, is set aside, or read as a row of units where it holds a unit the program knows. A file with a line of group names, the heading, then one row of the controller's and a row of the ECU's lost that row before line 23ca and loses every channel since. The user guide asks for such a line to be deleted. Wanted: the heading found under such a line, with tests | 2 | done with `ee64d06` |
| 23cd. Found by the tests of line 23bz (in the code of PR 32 and since; a P0: a missing warning, and timing and duty given back): in a log without the commanded mixture, a controller reading that can belong to an ECU poll without engine speed or load is marked as a reading of a moment that says two things, and counts no time in a lean stretch. A stretch of 16 readings of 1.10 at 32 a second, where the ECU can have commanded nothing leaner than 1.00, with such a poll in it, counts 15/32 s instead of half a second: where the throttle is moving it gives no warning, while the same stretch with that poll complete, or without it, gives "Lean under load, commanded mixture not logged" for 0.5 s. In steady running a stretch of 100 such readings is reported as 2.7 s instead of 3.1 s, with 15 readings of unknown dwell. With the setting "Count the front oxygen sensor below 5000 rpm" on, the front oxygen sensor reading rich on boost and no knock read, the timing and duty that the half-second stretch holds with that poll complete are given back and raised: +1.0° on one cell of the spark map and +2.7 to +3.0 % duty on three cells of the wastegate map of the simulated tune. Wanted: such a reading keeps its time in the stretch, with tests | 3 | done with `69c2016` ("Commit by commit") |
| 23ce. Found by the tests of line 23bz (in the code of PR 32 and since; on the safe side): a controller reading between two ECU polls that each have a reading of their own at their moment changes what the polls are judged by, although neither is judged by it. In the fuelling check, one on a row whose time is an assumption holds the cell ("qualified wideband or logged commanded lambda is missing or implausible") and leaves both polls out as "time of the row assumed, not read from the log": in the test the cell changes +0.00 %, and -3.96 % where that reading's time is read from the log. In the MAF calibration, one whose time is an assumption, two written with the same time that differ, and one of 0 or below each hold the point for the same reason (+0.00 %, and -4.19 % without that reading) and leave both polls out as "power mode, no second wideband reading close by". One that says different things against the two polls (with "Ignore trims beyond" at 10 % and a long-term trim of +8 % at one of them) leaves both polls out for that reason as well. The user guide ("Which logs work") says that such a reading changes nothing for those rows. Wanted: the polls judged by their own readings, with tests | 2 | done with `6c8bc15` |
| 23cf. Found by the checks of line 23bz (in the code of PR 32 and since; a weaker warning): in a log without the commanded mixture, a reading next to an ECU row without engine speed is compared with the leanest target of the whole tune, also one at another load than the row's. With a tune whose power-mode targets are all richer than stoichiometric but one, 1.10 at 800 rpm and 0.10 g/rev, a reading of 1.06 next to such a row at 2.19 g/rev gives only "Wideband reading at a change of operating state", not "Lean under load, commanded mixture not logged", although no target at that load is leaner than 1.00. The fuel is held either way. Wanted: the bound at the row's load where the log has it, or the documents saying which bound is meant, with tests | 2 | done with `65ff462` |
| 23cg. Found by the tests and checks of line 23bz: what the code does that the documents do not say, each to be written down or changed, with tests: (a) at a reading between two polls, a row without engine speed or load and without a command is left out of the comparison of power mode, where the list of states, read literally, makes it a change of state; (b) a row without engine speed counts as one at 400 rpm or more; (c) at a poll that does not show whether the ECU is in power mode, the first and last 0.3 s of power mode are told from the stretch at 1.2 g/rev or more (fuelling check and MAF calibration); (d) whether a reading judged against neither poll ends a lean stretch: in the MAF calibration, with a tune without the power-mode targets (`pe_initial`), a lean stretch across a poll without a command is named where no reading lies next to that poll, and not where two readings on target, judged against neither poll, do; (e) how a row marked `I` counts; (f) two different readings written with the same time between two polls, neither poll judged by them: the cell is held and both polls are left out as an implausible reading (settled with line 23ce: neither poll is set aside now); (g) a reading judged against the nearer poll keeps the fuel of the farther poll's cell too. Found with the tests of line 23ci, for (a): where a poll without engine speed or load and without the command could be in power mode while the polls on either side are not, at a load on the same side of 1.2 g/rev, a lean reading next to it is judged against the nearer of those and holds nothing; (a) decides whether timing and duty may be added there | 3 | open |
| 23ch. Found by the checks of line 23bz (in the code of PR 32 and since; a missing warning and an untrue reason, the airflow kept either way): in the MAF calibration, (a) a lean stretch on the ECU polls keeps a point from losing airflow without a word where readings of the controller between those polls read on target: on a half-second burst of power mode read 8 % lean on point 44, after a pull that asks for 5 % less airflow there, two readings on target between two of its polls leave point 44 at +0.00 % with no hold reason and no warning or note, while the same burst without them gives "Wideband read lean in power mode for a while" and counts the point among those kept. The user guide says "The result names it, as a warning where that kept a point from losing airflow". (b) A point kept because a reading between two polls is leaner than "Ignore trims beyond" allows (lambda 1.20 against 0.80 commanded) gives as its hold reason "qualified wideband or logged commanded lambda is missing or implausible", though both are logged; the serious warning counts the point. (c) Found with the tests of line 23ce: a poll whose own reading has a time that is an assumption, marked `I`, or whose readings at one time differ, is left out of the MAF calibration as "power mode, no second wideband reading close by", though a reading lies at its moment; the fuelling check leaves the first out as "time of the row assumed, not read from the log" and the second as "implausible reading". Wanted: the result names each point a lean stretch kept, and each hold and each sample left out gives its own reason, with tests | 4 | open |
| 23ci. Found with the tests of line 23cf (in the code of PR 32 and since; a P0: a missing warning, and with the setting "Count the front oxygen sensor below 5000 rpm" on, timing given back and wastegate duty raised next to the readings; the fuel held either way): in a log without the commanded mixture, a reading that cannot be judged against one ECU poll is compared with no command at a poll without the commanded mixture and without its load or its engine speed, where it is counted under "Wideband reading at a change of operating state" or "Wideband reading judged against no ECU poll". In a probe, cruise at 2500 rpm and 0.80 g/rev with the throttle at 15 % and 9 controller readings of 1.10 around a poll without its load, which does not show whether the ECU is in power mode, gives no warning, though 1.10 is more than 4 % leaner than anything the ECU can have commanded at that engine speed; compared with that, the readings are counted under "Wideband reading at a change of operating state". The user guide ("Fuelling check") counts a reading that is "more than 4 % leaner than the command of a poll at 400 rpm or more that is in power mode, or does not show whether it is". Wanted: such a poll compared with the leanest command at what it shows, as line 23cf does for the verdict, or the documents saying it is not, with tests | 2 | done with `5239519` |
| 23cj. Found with the tests of line 23cf (on `6c8bc15` as well; a P1: a missing Danger warning, and durations that are not true): in a log without the commanded mixture, the note "Wideband reading without the commanded mixture" gives 19.8 s for 20 s of power mode where one poll of the pull lacks its engine speed, its load or both, and 20.0 s where that poll is complete or left out. Found with the fix: the same loss is in every duration of the fuelling check. In a narrowband log at 4 polls a second, two polls of 0.45 V in a pull, the second without its engine speed or load, give no "Front oxygen sensor not rich under load", which the same polls complete, or the log without that poll, give; and the time in power mode after which the narrowband check starts falls a quarter of a second short. Safety and limits ("What the analyses assume"): "how long something lasted is then judged from the rows that are left". Wanted: the durations of the drive with that poll left out, with tests | 2 | done with `c9ad98b` ("Commit by commit") |
| 23ck. Found with the tests of line 23cj (a missing warning, where the documents say what the program leaves out): the narrowband check does not read the front oxygen sensor voltage of a poll without its engine speed or its load. Two lean polls in a pull, the first of them without its engine speed or load, give no "Front oxygen sensor not rich under load", which the same polls complete give; and one lean poll before such a poll stands for the time of both, which gives the warning where that poll, complete, would show the sensor rich again. Safety and limits: a file in which the engine channels themselves are written at different rates is not handled. The program's own recording would write such files once it reads some values less often than others (a fast and a slow group, line 23f). Wanted: decided with Codex: the check reading such a poll's voltage, or the documents saying that it does not, with tests | 2 | open |
| 23cl. Found with the check of the other analyses that the entry of line 23cj asked for (a P0): a run of lean samples counted the time of samples that said nothing between two lean samples, but lost it where they were the last before the sample that ended the run (closed loop, a reading that is not lean, a stopped engine). On a drive logged 8 times a second, half a second of readings 8 % lean at the start of power mode whose last poll lacks its commanded mixture or its long-term trim counted 0.375 s, and the airflow analysis took 3.37 % out of the MAF point the stretch lay on, which the same drive with that poll complete or left out keeps. In the fuelling check, with corrections and leaner suggestions switched on (both off by default), a reading on a poll without the commanded mixture that is not more than 4 % leaner than the leanest mixture the ECU can have commanded there ended the stretch as a reading that is not lean: 3.96 % of fuel came out of the cell. Safety and limits: rows that say nothing do not end a stretch, and a reading that could not be judged says nothing either way. Wanted: the time of such rows counted, as in the drive without them, with tests | 2 | done with `d2bd90f` ("Commit by commit") |
| 23cm. Found with the same check (P1s: missing warnings, a learned retard not passed on, and durations that are not true): the boost and ignition analyses, the holds on timing and duty, and the closed-loop evidence of the airflow analysis lose the time of a row they cannot read. Boost: four rows of creep (duty 0, 8 kPa over target) give "Boost above target with the wastegate fully open" for 0.5 s with every row complete or with one left out, and nothing where that row lacks its engine speed, throttle, manifold pressure or duty; "Target not reached at maximum duty" likewise without engine speed. The duty raise there is held in every case. Ignition: 1.0 s of fine learning at -1 degree gives the learned retard (1.0 degree out of the cell) with every row complete or with one left out, and no change and no warning where one row lacks its fine learning (0.875 s). The clean time after which timing is given back is not counted over a row without coolant temperature or IAM (on the safe side, but not what the documents say). Holds: "0.375 s on this cell" for 0.5 s where a row lacks engine speed, throttle or manifold pressure; what is held does not change. Airflow: closed-loop seconds of a point 15.125 s for 15.25 s. Merged log (a controller read 32 times a second): the point keeps its airflow (line 23cl), but "Wideband read lean in power mode for a while" is not given where the last poll of the stretch lacks its commanded mixture or its long-term trim, though the log without that poll gives it (the case without the trim was fixed with line 23cn). Found with the tests of lines 23cn to 23cp: the same where the first or the last poll of the stretch has no wideband reading of its own and is judged by the readings around it. The point keeps its airflow and no warning is given, also with every other field of that poll in the log. Safety and limits (MAF calibration) and the user guide say that such a stretch is named in the result, as a warning where it kept a point from losing airflow. Wanted: the durations of the drive with such rows left out, and the warning wherever a lean stretch keeps a point, with tests | 4 | open |
| 23cn. Found with the tests of line 23cl (a P0): in the airflow analysis a reading more than 4 % leaner than commanded on a poll without its long-term trim does not count towards a lean stretch, in the pass over the ECU's polls nor in the pass over the controller's readings, though one that is not lean ends it. The fuelling check counts it, and the documents define a lean reading by the commanded mixture alone. Half a second of readings 8 % lean at the start of power mode, whose first poll lies on another MAF point and lacks its long-term trim, counted 0.375 s: the analysis took 3.37 % out of the point, which the drive with that poll complete keeps. Wanted: such a reading counted as lean, with tests | 2 | done with `8162651` ("Commit by commit") |
| 23co. Found with the tests of line 23cl (a P0): in the pass over the ECU's polls the airflow analysis judges whether a sample is lean for a stretch by the value read between the two readings around its moment, not by the leaner of them, as the fuelling check, the very-lean check and Safety and limits do ("by the leanest of the readings around a sample's moment"). Five rows of power mode, all in its first or last 0.3 s: three read 8 % lean, the fourth has no wideband reading, the fifth reads rich. The fourth is read across as 1.5 % lean, ends the stretch at 0.375 s, and the analysis takes 3.37 % out of the point, which judging by the leaner reading keeps. Wanted: the leaner reading, with tests | 2 | done with `8162651` ("Commit by commit") |
| 23cp. Found while fixing lines 23cn and 23co (a P0): in the airflow analysis a reading on a poll without the commanded mixture that is more than 4 % leaner than the leanest mixture the ECU can have commanded there does not count towards a lean stretch, in the pass over the ECU's polls nor in the pass over the controller's readings. The fuelling check counts it, and Safety and limits ("Fuelling check") reports such a reading as lean. Half a second of readings 8 % leaner than commanded at the start of power mode, whose first poll lies on another MAF point, lacks its commanded mixture and reads 8 % leaner than the leanest command there, counted 0.375 s: the analysis took 3.37 % out of the point and gave no "Wideband read lean in power mode for a while", where the drive with every poll complete keeps the point and gives the warning. Wanted: such a reading counted as lean, with tests | 2 | done with `8162651` ("Commit by commit") |
| 23cq. Found by the study of line 23f (rows with an empty cell; P1s: a number that is not true, missing warnings, an untrue reason): (a) the fuelling check sizes a closed-loop row whose long-term trim is empty as if the trim were 0, and adds it into the closed-loop trim; (b) its narrowband check starts counting again after a row whose front-sensor voltage is empty, so where the sensor is read on one row in four its Danger warning is never given (goes with line 23ck); (c) the airflow analysis places a row whose MAF voltage is empty by its airflow and counts it as placed by voltage, without the note that the voltage was not logged; (d) it rejects a row whose coolant temperature is empty as "engine not warm"; (e) injector duty peaks and their seconds are worked out only from rows with the pulse width. (a) to (c) are named in Safety and limits as not handled yet. Imported and merged logs can have such rows. Wanted: such a row left out of what needs the value, durations judged from the rows that are left, true reasons, each with a test | 4 | open |
| 23cr. Found by the study of line 19e-2 (P1s: missing warnings, a number that is not true): the importer builds the clock of a log from all its rows (the typical step, the pauses, the spreading of rows that share a time, the verdict on a coarse clock, the origin), so in a merged log the controller's rows change the times of the ECU's. In probes (not committed): an ECU pause of 2.0 s that the controller's rows fill was bridged, and gave a Danger that the ECU's rows alone do not give; a stall of both of 1.2 s became a pause, and the narrowband Danger, a boost finding and the lean reason that held a wastegate cell were lost; lines of one read that share a time marked the whole drive's times as estimates; an ECU clock coarse on its own was diluted until it was no longer judged coarse; a controller row first in the file moved every ECU time. Where the controller's column is a confirmed wideband, the same clock sets how long a lean stretch lasted; whether that reaches a P0 is to be checked. Wanted: the clock of a merged log taken from the rows with an engine channel alone, the other rows placed by their own times and never a pause, each with a test; line 19e-3 needs the same rule | 3 | open |
| **Total** | **539** | **364 done** |

Changes to the plan:

- 2026-12-04, 20:00 UTC. Step 7 was a guess of 3 points. Two of the five
  reviewers of the fourth run have written ten findings so far (four medium,
  six low), which is more work than that. Step 7 is now 12 points in three
  parts (7a to 7c). The total went from 100 to 109 points, and the figure
  from 89 % to 84 % with 7a done. 7c is still a guess.
- 2026-12-05, about 05:07 UTC. The first reviewer of the fourth run wrote two
  more findings in the draft checks after the last update (a MAF limit of
  0; changes in a direction no check looks at). They are a new part 7d of
  2 points, so the total went from 109 to 111. With 7b done, 97 of 111
  points are done: 87 %. Without the new part it would have been 89 %.
  (With 7d done that same morning it was 99 of 111, 89 %.)
- 2026-12-05, 19:56 UTC. The first part of the fifth run finished with
  both reviewers reporting: eight findings in the analyses and the log
  import (two high, four medium, two low) and six in the live link, the
  recordings and the log folder (two medium, four low). Part 7c was a
  guess of 4 points; it is now 17 points in five lines (7c-1 to 7c-5).
  A new part 7e of 3 points stands for what the second part of the fifth
  run will report, which is a guess. The total went from 111 to 127
  points. With the wideband fixes of 7c-1 done, 104 of 127 points are
  done: 82 %. Without the new work it would have been 93 %.
- 2026-12-05, 20:12 UTC. Testing the new wideband rules on a log merged
  from two sources showed that such a log lost all of them, and that the
  ignition and boost analyses came out differently on it as well. That
  is a new line 7c-6 of 2 points, done in the same step: 106 of 129
  points, still 82 %.
- 2026-12-05, 20:33 UTC. The random test of the wideband rules is written,
  which was the last point of 7c-1: 107 of 129 points, 83 %. No work was
  added by it.
- 2026-12-05, 21:10 UTC. The second part of the fifth run ended at about
  20:34 UTC, when the account's usage limit for the model stopped both
  reviewers; the second agent that was to try to refute their findings
  never ran. Both had written their findings and a failing test for
  each: five from the reviewer that tried to break the fixes of 7a, 7b
  and 7d, six from the reviewer of the documents, one of them the same
  (ten in all: the shared one graded high by one reviewer and medium by
  the other, three medium, six low). The guess of 3 points for line 7e
  is replaced by 8 points in five lines (7e-1 to 7e-5), and a new line
  7f of 3 points stands for what the third part will report, which is a
  guess. Step 6 is split: every reviewer that had never run has now run
  (6a, 3 points, done); the third part, with a second agent for every
  finding, is 6b (1 point). The total went from 129 to 137 points, and
  110 are done: 80 %. Without the new work it would have been 85 %.
- 2026-12-05, 21:20 UTC. 7e-5 done: 111 of 137 points, 81 %.
- 2026-12-05, 21:44 UTC. 7e-2 done (the four draft-check findings): 115 of 137
  points, 84 %. No work was added by it. While fixing the MAF limit of 0
  it showed that the projection, too, shows a tune with a limit of 0 as
  working with no air at all; it now says so in a note. That was small
  enough to go with 7e-2.
- 2026-12-06, 03:37 UTC. The fixes made by two agents in clones of the
  repository are merged: the knock step in a slow log, the clock that is
  coarse for part of a file, the ticked log without knock data and the
  event list (commit `a862b60`); the window drawn before the
  demonstration, the ROM check, the recording shown in every window, the
  reader stuck inside a request and the folder that stopped answering
  (commit `7bb5d0d`). That is 12 points: 127 done. The agent that fixed
  the knock analysis named three things it saw and left as they were; they
  are a new line 7g of 1 point, so the total went from 137 to 138 and the
  figure is 92 %. Without the new line it would have been 93 %. Still
  open: findings D and E of the log folder (being fixed), the second
  agents' checks of all these fixes (6b, 7f), 7g, and steps 8 to 10.
- 2026-12-06, 03:45 UTC. 7g done (the three things the fixer of the knock analysis
  left as they were): 128 of 138 points, 93 %. No work was added by it.
- 2026-12-06, 04:06 UTC. The browser check of step 8, run with a simulated
  lean drive, showed that the serious finding of the fuelling check
  quoted as "the leanest" the reading taken as power mode ended: for a
  pull at lambda 0.90 against 0.80 commanded it said lambda 1.00, 25 %
  lean. The time counted and the severity were right. That is a new
  line 7h of 1 point, done in the same step (commit `159a1cd`). The
  total went from 138 to 139 and 129 points are done: 93 %. Without
  the new line it would have been 128 of 138, which is 93 % as well.
- 2026-12-06, 04:26 UTC. The Live screen was checked in a browser through a
  real terminal device (a stand-in ECU on a pseudo-terminal, opened by
  the program like a COM port). When the other end went away, every
  read and write failed, and the program showed "Connected, but the
  ECU is not answering ... Still trying" for good, with the recording
  still shown as running. That is a new line 7i of 2 points, done in
  the same step (commit `b3c9588`). The total went from 139 to 141
  and 131 points are done: 93 %. Without the new line it would have
  been 129 of 139, 93 % as well.
- 2026-12-06, 12:34 UTC. Two things. First, a new line 7j of 1 point, done
  (commit `e648200`): reading the source of the serial library for 7i
  showed that a write to a port has no time limit there, so a request
  that never comes back would have left the link standing still. The
  link now ends by itself. Second, the one checker of run
  `wf_7c6b262e-572` that reported before the usage limit ended the run
  (the knock and clock fixes) found seven defects and four gaps in the
  tests. One of the seven was already fixed by 7g; the other six were
  run here on the current code and all six show (two medium, four
  low). Line 7f was a guess of 3 points for all four checks. It is now
  7f-1 (9 points: the six defects, the gaps in the tests and the
  documents) and 7f-2 (3 points, a guess for the checks that have not
  run). The total went from 141 to 151, and 132 points are done: 87 %.
  Without the new work it would have been 132 of 142, 93 %.
- 2026-12-06, 12:57 UTC. Defects 1 and 5 of that check are fixed (the two in
  the log import): 135 of 151 points, 89 %. No work was added by them.
- 2026-12-06, 13:57 UTC. The four defects of that check in the ignition
  analysis are fixed (2, 3, 4 and 7), with the gaps in the tests and
  the documents, so line 7f-1 is done. Two things showed while fixing
  them and are a new line 7k of 2 points, done in the same step: knock
  retard that was already in place when it was first read did not stop
  timing from being restored elsewhere, and a result without a knock
  event read "No knock activity" although retard was read on rows that
  cannot be placed on the maps. The total went from 151 to 153, and
  143 points are done: 93 %. Without the new line it would have been
  141 of 151, 93 % as well.
- 2026-12-06, 14:11 UTC. Findings D and E of the log folder are done, so
  line 7c-5 is done: 145 of 153 points, 95 %. No points were added.
  The two things the fixer of D saw and left (a log file that grew was
  not drawn again; the Review screen lost the keyboard when it was
  drawn again) were fixed within the line, in commit `f486464`.
- 2026-12-06, 14:29 UTC. One more thing showed while D was finished and is
  a new line 7l of 1 point, done: a result of an analysis could still
  be accepted after a log it was worked out from had been read again.
  The total went from 153 to 154, and 146 points are done: 95 %.
  Without the new line it would have been 145 of 153, 95 % as well.
- 2026-12-06, 14:47 UTC. While the independent checks ran, one more thing
  was added as a new line 7m of 1 point, done: a result names the
  logs it was worked out from. The total went from 154 to 155, and
  147 points are done: 95 %. Without the new line: 146 of 154, 95 %.
- 2026-12-06, 17:35 UTC. Three things changed the plan.
  (a) The run of the four independent checkers was ended by the usage
  limit without a report. The ignition checker had saved one defect
  with its test; it showed on the current code and is fixed as a new
  line 7n of 1 point, done. (b) The owner asked for something to hand
  to an outside reviewer (Codex): a new step 11 of 1 point. (c) The
  owner asked for a comparison with RomRaider, FastECU and similar
  tuning software, so that the program has what the best of them
  have: a new step 12 of 3 points for the comparison, and a new step
  13 for building what it shows to be worth having. Step 13 is 12
  points as a guess; it is sized when the comparison is in. The total
  went from 155 to 172, and 148 points are done: 86 %. Without the
  new steps 11 to 13 it would have been 148 of 156, 95 %.
- 2026-12-06, 17:39 UTC. Step 11 is done (the audit brief):
  149 of 172 points, 87 %. No points were added.
- 2026-12-06, 18:04 UTC. The first part of step 13 is built while
  the comparison still runs: the survey notes that were in by then
  showed that a per-cell view of a logged channel is what the other
  tools have and this program lacked. It is line 13a, 2 of the 12
  points of step 13; the rest stays a guess of 10. 151 of 172 points,
  88 %. No points were added.
- 2026-12-06, 22:44 UTC. Two things. (a) The comparison run of step 12
  was ended by the usage limit at about 18:20 UTC: the seven surveys
  are in, the list of what gc8tune lacks and its counter-check are
  not. Those two agents are run again from the same script. Line 13 is
  split without adding points: 13b (columns of a log set by hand, 4
  points, the importer part done in commit `07c31d0`) and the rest (6,
  still a guess). (b) The owner had the program reviewed by ChatGPT
  and passed the result on: 27 findings against commit `26e6b0b`, each
  but one with a test or a browser check. All 25 Go tests of the
  review fail on that commit here as well. The review holds use on
  the car until its work items 1 to 4 pass, so they go before the
  rest of step 13. That is a new step 14 of 44 points in seven lines
  (14-0 to 14-6); the last line is a guess. The total went from 172 to
  216, and 153 points are done: 71 %. Without step 14 it would have
  been 152 of 172, 88 %.
- 2026-12-06, 23:26 UTC. The server part of 13b (commit `29db64c`,
  1 point) and work item 1 of the review (line 14-1, commit `30dd6da`,
  7 points) are done: 161 of 216 points, 75 %. No points were added.
- 2026-12-07, 02:37 UTC. Findings 2.1 to 2.3 of the review are fixed
  (commit `73a55dd`). Line 14-2 is split without adding points: 14-2a (2.1
  to 2.3, 6 points, done) and 14-2b (2.4 to 2.7, 4 points). While this
  step ran the owner asked that the program read and tune with either a
  narrowband or a wideband oxygen sensor, with a wideband required from
  5000 rpm on, said that every log of the car so far is narrowband only,
  and that the wideband at hand is an AEM 30-0310. The rule is in the
  gate for timing and duty (line 16a, 2 points, done in the same
  commit); the fuelling check and the MAF calibration are line 16b (2
  points); reading the AEM 30-0310 is line 16c (3 points, a guess). The
  browser check of 2.1 to 2.3 showed the page writing 119.6 s as "1 min
  60 s"; that is line 14-2c (1 point, done in commit `96c28d5`). Two pieces
  of work that had come in and were not in the table yet are added as
  guesses: the Tune Lab hand-off (line 15, 5 points) and the staged
  e-tuning loop of issue 2 of the review repository (line 17, 5
  points). The total went from 216 to 234, and 170 points are done:
  73 %. Without the new work it would have been 167 of 216, 77 %.
- 2026-12-07, 02:39 UTC. Four things changed the plan while the session
  was stopped by the usage limit (about 01:10 to 02:20 UTC). (a) The
  owner merged pull request #1 into `main` at 01:45 UTC; the branch was
  started again from that merge (`8825e39`), which holds the same files
  as `ba77885`. (b) Codex took `ba77885` and pushed two branches to the
  companion repository: `codex/oxygen-and-boost` (pull request 4,
  `24b395e`) and `codex/staged-cruise` (draft pull request 5,
  `f5f16a0`); its hand-off gives this side the review turn. (c) The
  owner asked that this program be finished together with Codex as
  equals, with two independent final reviews (lines 18 and 20, 4 and 6
  points). (d) The owner asked that the program do everything
  projectLAMBDA does with this car and its OBD adapter, and for
  improvements, the Bluetooth link included (line 19, 6 points, a
  guess). Line 17 grows from 5 to 8 points now that its parts are
  known. The total went from 234 to 253; 170 points are done: 67 %.
  Without today's additions it would have been 170 of 234, 73 %.
- 2026-12-07, 04:08 UTC. The owner asked (about 03:10 UTC) that every
  other chat on this project be read and both repositories be checked
  before anything is committed, and that the Japanese Select Monitor
  software be studied (line 21, 5 points). Doing that turned up more
  work, which is line 22 (26 points): Codex's review of `52d0f2a`, its
  connection revision `4bb4cb5`, a newer vendor beta, a Bluetooth
  branch in the owner's project thread, and the findings of this
  side's own review of Codex's branch. The merge of that branch is
  pushed (`1ff049a`), with seven of the review's findings fixed in it.
  The total went from 253 to 284; 179 points are done: 63 %. Without
  the additions it would have been 173 of 253, 68 %.
- 2026-12-07, 04:12 UTC. The Bluetooth part of line 19 is done on the
  project thread's branch `claude/project-thread-tc5f8u` (commit
  `f3db71b`, pull request 2): line 19a, 3 of its 6 points. Testing it
  turned up three defects (line 19b, 1 point, new, done in the same
  commit). The rest of line 19 keeps 3 points. The total went from 284
  to 285; 183 points are done: 64 %. Without the new line it would have
  been 182 of 284, 64 %.
- 2026-12-07, 04:18 UTC. The owner set the goal of the program (03:55
  and 04:00 UTC, quoted under "Open", item 11): a coached loop in
  several stages from a base map to a final map checked at full
  throttle in gears 1 to 5, with projectLAMBDA writing to the ECU. That
  is line 23, 40 points, most of them guesses until the design (23c) is
  done. Two lines became smaller because of it: line 13 from 6 to 3
  and line 22g from 5 to 3. Pull request 2 of the project thread is
  merged (line 22f, 2 of its 3 points). The total went from 285 to
  320; 186 points are done: 58 %. Without the new goal it would have
  been 185 of 285, 65 %.

- 2026-12-07, 05:06 UTC. Codex's stack is merged (lines 22b and 23b,
  5 points) and its review of the reconnect code is answered (line 23n,
  new, 2 points, done; line 22f now has all 3 of its points). The review
  of the merged stack found that a late answer could be read as another
  request's values (line 23p, new, 2 points, done). New and open: the
  owner's uploads (23o, 2 points), Codex's second stack with the
  continuous read (23q, 5 points, a guess) and its finding about dates
  in the log import (23r, 1 point). The total went from 320 to 332;
  196 points are done: 59 %. Without the new lines it would have been
  192 of 320, 60 %.
- 2026-12-07, 05:06 UTC. A rule for both sides, which Codex recorded
  as the owner's words to it (companion repository, `7ef90ea`): "Make
  sure to leave a full work log with every commit so the two of you can
  figure things out." From here on every commit of this branch carries
  its entry under "Commit by commit" below. The six commits pushed
  between 04:37 and 05:01 UTC went out without one; their entries are
  written with this update.
- 2026-12-07, 05:50 UTC. Codex's second stack is merged (line 23q, 5
  points). Reviewing it turned up four things that are new work (line
  23s, 2 points, open). The total went from 332 to 334; 201 points are
  done: 60 %. Without the new line it would have been 201 of 332, 61 %.
- 2026-12-07, 06:41 UTC. Codex reviewed `037da41` and found six things,
  all of which show on the merged tree as well. One is line 23r. The
  other five are new work: lines 23t-1 to 23t-4, 8 points. The total
  went from 334 to 342. Line 23t-1 is done with this commit: 205 of
  342 points, 60 %. Without the new lines it would have been 201 of
  334, 60 %.
- 2026-12-07, 06:53 UTC. Line 23o is done (2 points): 207 of 342
  points, 61 %. The total did not change. Of line 23s the simulated
  car's knock value is fixed; the line stays open for its other three
  points and no points are counted for it yet.
- 2026-12-07, 07:40 UTC. Two things. (a) The first part of line 15 is
  done (2 of its 5 points): a tune that holds the delay table in the
  beta's size can be worked on. (b) The server and page reviewers of
  the review of `24b395e` had reported (21 findings) without their
  findings reaching this log; they are listed under "Open", item 16.
  What other lines do not cover is a new line 22h of 5 points, a
  guess. The total went from 342 to 347; 209 of 347 points are done:
  60 %. Without the new line it would have been 61 %.
- 2026-12-07, 12:26 UTC. Codex's review of `e4c851a` and of `b66b4e9`,
  its continuity probe, its pull requests 9 and 10, the owner's request
  about the logging limit and two of Codex's probes of the continuous
  read are new lines 23u to 23z, 17 points. Line 23u is done with this
  commit (6 points), and with it the first point of line 23s (1
  point). The total went from 347 to 364; 216 of 364 points are done:
  59 %. Without the new lines it would have been 210 of 347, 61 %.
- 2026-12-07, 13:39 UTC. Codex's comment of 13:29 UTC adds two
  findings, new lines 23ab and 23ac of 1 point each. The total went
  from 364 to 366. With lines 23x and 23w done, 228 of 366 points are
  done: 62 %. The "done" figure of the total row had not been moved
  with the commits of 13:18 and 13:30 UTC; it is right again here.
- 2026-12-07, 14:04 UTC. Codex's comments of 13:41 and 13:54 UTC and its
  issues 13 and 14 add lines 23ad (1 point), 23ae (3), 23af (2) and,
  from its handbook checkpoint, 23ag (2). The total went from 366 to
  374. With line 23ac done, 230 of 374 points are done: 61 %. Without
  the new lines it would have been 230 of 366, 63 %.
- 2026-12-07, 14:25 UTC. Codex's comment of 14:09 UTC on issue 12 and its
  PR 15 add lines 23ah (2 points) and 23ai (3). The total went from 374
  to 379. With lines 23af and 23ai done, 235 of 379 points are done:
  62 %. Without the new lines it would have been 232 of 374, also 62 %.
- 2026-12-07, 14:54 UTC. Codex's comment of 14:40 UTC, its issues 16 and 17, its
  comment on issue 7 and its PR 18 add lines 23aj (3 points), 23ak (2),
  23al (2) and 23am (2). The total went from 379 to 388. With line 23ag
  done, 240 of 388 points are done: 62 %. Without the new lines it would
  have been 240 of 379, 63 %.
- 2026-12-07, 15:06 UTC. The handbook had no line of its own; line 23aa (3
  points) is added and done, and the change it calls for adds line 23an
  (3). The total went from 388 to 394. 243 of 394 points are done: 62 %.
  Without the new lines it would have been 240 of 388, also 62 %.
- 2026-12-07, 15:14 UTC. Codex's comments of 14:48 and 14:53 UTC add lines
  23ao (2 points) and 23ap (2). The total went from 394 to 398. With
  lines 23ak and 23al done (Codex's PRs 21 and 20), 247 of 398 points are
  done: 62 %. Without the new lines it would have been 247 of 394, 63 %.
- 2026-12-07, 15:45 UTC. Codex's issues 22 and 23 add lines 23aq (3
  points) and 23ar (2). The total went from 398 to 403. With line 23ae
  done, 250 of 403 points are done: 62 %. Without the new lines it would
  have been 250 of 398, 63 %.
- 2026-12-07, 16:30 UTC. Line 23ao grew from 2 to 3 points: leaving rows
  whose time is an assumption out of the sizing showed that a lean reading
  on such a row has to go on counting by itself, and that the boost
  analysis has to leave such rows out too. Line 23as (1 point) is new. The
  total went from 403 to 405. With line 23ao done, 253 of 405 points are
  done: 62 %. Without the two changes it would have been 252 of 403, 63 %.
- 2026-12-07, 17:30 UTC. Line 19 (3 points: the comparison against both
  builds, a wideband on a second port, a direct socket) is split after
  the check of the Bluetooth and logging rows: 19c, the check (1 point,
  done); 19d (2), 19f (2), 19g (1), 19h (2) and 19i (1), found by it; 19e,
  the AEM on a second port (3, now that AEM's manual gives its serial
  output); 19j, the direct socket and beta 1.7.3.6 said plainly (1). The
  total went from 405 to 415. With lines 23aj, 23ap and 19c done, 259 of
  415 points are done: 62 %. Without the new lines it would have been 259
  of 405, 64 %.
- 2026-12-07, 17:55 UTC. Codex's comment of 17:23 UTC on issue 1, with
  issue 24 and PR 25, adds lines 23at (1 point), 23au (3) and 23av (2).
  The total went from 415 to 421. With line 19d done, 261 of 421 points
  are done: 62 %. Without the new lines it would have been 261 of 415,
  63 %.
- 2026-12-07, 18:08 UTC. Lines 23aw (2 points) and 23ax (2) are new, both
  found while doing line 23au. The total went from 421 to 425. With line
  23au done, 264 of 425 points are done: 62 %. Without the new lines it
  would have been 264 of 421, 63 %.
- 2026-12-07, 19:00 UTC. Line 23ay (6 points: the program's part 4, the
  page's part 2) is new, from Codex's issue 26. The total went from 425
  to 431. With the program's part done, 268 of 431 points are done: 62 %.
  Without the new line it would have been 264 of 425, 62 %.
- 2026-12-07, 19:08 UTC. With the page's part of line 23ay done, 270 of
  431 points are done: 63 %.
- 2026-12-07, 19:28 UTC. Line 23az (2 points) is new, found while doing
  line 23at. The total went from 431 to 433. With line 23at done, 271 of
  433 points are done: 63 %. Without the new line it would have been 271
  of 431, 63 %.
- 2026-12-07, 19:57 UTC. Lines 23ba (4 points), 23bb (2), 23bc (2), 23bd (2),
  23be (1), 23bf (1), 23bg (2) and 23bh (2) are new, from Codex's review
  of 19:25 UTC. The total went from 433 to 449. With line 23ba done, 275
  of 449 points are done: 61 %. Without the new lines it would have been
  271 of 433, 63 %.
- 2026-12-07, 20:15 UTC. With line 23bb done, 277 of 449 points are done:
  62 %.
- 2026-12-07, 20:34 UTC. With line 23bd done, 279 of 449 points are done:
  62 %.
- 2026-12-07, 20:47 UTC. Lines 23bi (1 point), 23bj (2), 23bk (2), 23bl (2)
  and 23bm (1) are new, from Codex's review of 20:37 UTC. The total went
  from 449 to 457. With line 23bi done, 280 of 457 points are done: 61 %.
  Without the new lines it would have been 279 of 449, 62 %.
- 2026-12-07, 20:55 UTC. With line 23bm done, 281 of 457 points are done:
  61 %.
- 2026-12-07, 21:08 UTC. With lines 23bj, 23bk and 23bl done, 287 of 457
  points are done: 63 %.
- 2026-12-07, 21:21 UTC. With line 23az done, 289 of 457 points are done:
  63 %.
- 2026-12-07, 21:50 UTC. Line 23bn is new (2 points), found while doing
  line 23bc. The total went from 457 to 459. With line 23bc done, 291 of
  459 points are done: 63 %. Without the new line it would have been 291
  of 457, 64 %.
- 2026-12-07, 22:02 UTC. With line 23be done, 292 of 459 points are done:
  64 %.
- 2026-12-07, 22:13 UTC. With line 23bf done, 293 of 459 points are done:
  64 %.
- 2026-12-07, 22:26 UTC. Lines 23bo (2 points), 23bp (2) and 23bq (2) are
  new, from Codex's review of 22:05 UTC. The total went from 459 to 465.
  With line 23bo done, 295 of 465 points are done: 63 %. In the same
  review Codex answered on line 23bn (issue 27): each such reading is to
  be kept once, at the time its source gives, with the cell and how long
  it lasted left uncertain where the ECU's readings cannot settle them.
- 2026-12-07, 22:34 UTC. With line 23bp done, 297 of 465 points are done:
  64 %.
- 2026-12-07, 23:01 UTC. Lines 23br (2 points) and 23bs (3) are new, from
  Codex's receipt of 22:39 UTC and its review of 22:33 UTC. The total
  went from 465 to 470. With line 23bg done, 299 of 470 points are done:
  64 %.
- 2026-12-07, 23:42 UTC. Lines 23bt (2 points) and 23bu (2) are new, from
  Codex's review of 23:26 UTC and its PR 31. The total went from 470 to
  474. With line 23bs done, 302 of 474 points are done: 64 %. Without
  the new lines it would have been 302 of 470, also 64 %. Line 23bs
  replaces the rule of line 23bo: on a link of which nothing was known
  when it came up, the device a request names no longer counts; such a
  request is refused, and the link goes on.
- 2026-12-08, 00:07 UTC. With line 23br done, 304 of 474 points are done:
  64 %.
- 2026-12-08, 00:16 UTC. With line 23bu done, 306 of 474 points are done:
  65 %. At the owner's request that Codex assist with the coding, lines
  23bt and 23bn, then 23aw, 23ax and 23ar, were offered to Codex in the
  hand-off of 00:13 UTC; this side takes Codex's PRs 31, 28 and 29 and
  lines 23am, 19f, 19g, 19h, 23v and 22d.
- 2026-12-08, 00:31 UTC. With line 23bh done, 308 of 474 points are done:
  65 %.
- 2026-12-08, 00:59 UTC. With line 23bq done, 310 of 474 points are done:
  65 %.
- 2026-12-08, 01:48 UTC. With line 23am done, 312 of 474 points are done:
  66 %.
- 2026-12-08, 03:10 UTC. Lines 23bv (3 points), 23bw (2), 23bx (3), 23by (2) and
  23bz (3) are new, from Codex's PR 32, its review and its mutations. The
  total went from 474 to 487. With lines 23bv and 23bt done, 317 of 487
  points are done: 65 %. Without the new lines it would have been 314 of
  474, 66 %. The total row under the table still said 310 done after the
  commit of 01:48 UTC, which made it 312; it is right again here.
- 2026-12-08, 06:42 UTC. Two lines are new, 2 points each: 23ca, found
  while writing the tests of line 23bx, and 23cb, found by the review of
  line 23bx before its commit; the total is 491. With line 23bx done, 320
  of 491 points are done: 65 %. The order changed: lines 23by (with
  23cb) and 23bw come next, as they are ready, then 23bz, whose tests are
  still being written, then 23ca.
- 2026-12-08, 07:12 UTC. With lines 23by and 23cb done, 324 of 491 points
  are done: 66 %.
- 2026-12-08, 07:19 UTC. With line 23bw done, 326 of 491 points are done:
  66 %. Next: line 23bz, whose tests are still being checked, then 23ca.
- 2026-12-08, 07:35 UTC. One line is new, 2 points: 23cc, found while
  writing the tests of line 23ca (a line above the heading, such as a
  title, taken for the heading). The total went from 491 to 493. Line
  23ca was ready before 23bz, whose tests are still being checked. With
  it done, 328 of 493 points are done: 67 %. Next: line 23bz, then 23cc.
- 2026-12-08, 08:30 UTC. Five lines are new, 13 points, found by the
  tests and checks of line 23bz: 23cd (3, a P0), 23ce (2), 23cf (2), 23cg
  (3) and 23ch (3). The total went from 493 to 506. With line 23bz done,
  331 of 506 points are done: 65 %. Next: line 23cd.
- 2026-12-08, 08:37 UTC. With line 23cd done, 334 of 506 points are done:
  66 %. Next: line 23ce.
- 2026-12-08, 09:12 UTC. Line 23ch has a third item, (c), found with the
  tests of line 23ce: 1 point more, so the total went from 506 to 507.
  With line 23ce done, 336 of 507 points are done: 66 %. Next: line 23cf.
- 2026-12-08, 09:39 UTC. Two lines are new, found with the tests of line
  23cf: 23ci (2) and 23cj (1), so the total went from 507 to 510. With
  line 23cf done, 338 of 510 points are done: 66 %. Next: line 23ci.
- 2026-12-08, 10:05 UTC. Line 23ci turned out to be a P0: with the setting
  "Count the front oxygen sensor below 5000 rpm" on, timing was given back
  and duty raised next to the readings it left uncounted. Its points stay
  at 2. With it done, 340 of 510 points are done: 67 %. Next: line 23cj.
- 2026-12-08, 10:29 UTC. Line 23cj grew: the same loss hid a lean stretch of
  the front oxygen sensor from the narrowband check ("Front oxygen sensor
  not rich under load", a Danger finding) and shortened the time in power
  mode after which that check starts. Its points went from 1 to 2. One line
  is new, found with its tests: 23ck (2). The total went from 510 to 513.
  With line 23cj done, 342 of 513 points are done: 67 %. Next: the check of
  the other analyses for the same loss, then line 23cc.
- 2026-12-08, 11:12 UTC. The check of the other analyses that line 23cj
  asked for found a P0 in the airflow analysis, and its fix showed the same
  in the fuelling check: line 23cl (2 points), done with this commit. What
  else that check found is line 23cm (3). Two lines are new, both P0s found
  with the tests of line 23cl: 23cn (2) and 23co (2). The total went from
  513 to 522. With line 23cl done, 344 of 522 points are done: 66 %. Next:
  lines 23cn and 23co, together.
- 2026-12-08, 11:37 UTC. Lines 23cn and 23co are done with this commit,
  and with them line 23cp (2 points), new: a P0 found while fixing them,
  where a reading without the commanded mixture that is lean whatever was
  commanded did not count towards a lean stretch in the airflow analysis.
  Line 23cm grew by a case their tests showed (a poll of the stretch
  without a wideband reading of its own: the point keeps its airflow, but
  no warning is given), from 3 points to 4. The total went from 522 to
  525. With the three lines done, 350 of 525 points are done: 67 %. Next:
  line 23cc.
- 2026-12-08, 11:51 UTC. Line 23cc (2 points) is done with this commit: a
  title or a line of group names above the heading of a log is passed
  over. 352 of 525 points are done: 67 %. Next: line 23cm.
- 2026-12-08, 12:25 UTC. Line 19f (2 points) is done with this commit: with
  "Reconnect by itself" ticked, a link on which no reading has come back
  for 10 s is brought back like one whose port failed. 354 of 525 points
  are done: 67 %. Next: lines 19g, 19h and 23f, ahead of 23cm, because
  the owner's goal puts the Bluetooth link and the data output first.
- 2026-12-08, 12:37 UTC. Line 19g (1 point) is done with this commit: the
  live charts leave a break where readings failed or the link was lost.
  355 of 525 points are done: 68 %. Next: lines 19h and 23f.
- 2026-12-08, 13:04 UTC. Line 19h (2 points) is done with this commit: the
  standard set names the values the ECU does not offer, and a recording
  keeps when it started, with the time zone. 357 of 525 points are done:
  68 %. Next: line 23f.
- 2026-12-08, 13:31 UTC. Lines 19i and 19j (1 point each) are done with
  this commit. Line 23f was studied: fast and slow groups of the
  standard set give at most 6.7 scans a second against 5.9 (worked out)
  and would leave empty cells, which three analyses misread; they are
  not built, and line 23f stays open with the coach. The study found
  new line 23cq (4 points), so the total went from 525 to 529. 359 of
  529 points are done: 68 %. Next: line 19e.
- 2026-12-08, 17:31 UTC. Line 19e was split in four after a study of the
  code: 19e-1, the controller's port read on its own and shown on Live
  (3 points); 19e-2, its readings as rows of their own in the recording
  (3); 19e-3, that column confirmable as a measured wideband (3); 19e-4,
  on the car (1). That is 10 points against the 3 of the whole, so the
  total went from 529 to 536. Line 16b (2 points) is done with this
  commit: the MAF calibration takes no closed-loop fuel trim from 5000
  rpm on or from a row without an engine speed reading; the fuelling
  check kept the rule already. 361 of 536 points are done: 67 %. Next:
  line 19e-1, built in a scratch tree and being fixed after its review;
  then 19e-2.
- 2026-12-08, 21:17 UTC. Line 19e-1 (3 points) is done with this
  commit: the AEM 30-0310 read on a port of its own, only listened to,
  and shown on Live. A study of line 19e-2 (read only; probes through
  overlays, not committed) found that the controller's rows in a
  recording would change the clock the importer builds for the ECU's
  rows. Line 19e-2 becomes 19e-2a (2 points: recorded, and split from
  the ECU's rows on import) and 19e-2b (1 point: drawn on the Logs
  page), 3 points as before. The same study found new line 23cr (3
  points): imported merged logs have that clock today. The total went
  from 536 to 539. 364 of 539 points are done: 68 %. Next: line
  19e-2a.

## Flagged for a deeper review

At the owner's request of 2026-12-08, the commits this side believes
should be read again, line by line, when there is time for it. A flag is
not a known defect: each of these passed its tests, its mutations and the
checks named in its entry. They are flagged for what a mistake in them
would do, and for parts that only a car, the owner's adapter or Windows
can show. From this commit on, every entry under "Commit by commit" says
whether its commit is flagged, and why.

First: the safety of a suggestion, or what is sent to the ECU.

| Commit | What it does | Where to look | Why |
|---|---|---|---|
| `1ff049a` | Codex's oxygen and boost guards, merged into one rule | `autotune/protection_evidence.go`, `wideband_source.go`, `against.go`, `boost.go`, `fuel.go`, `maf.go`; `logdata/oxygen.go`; `server/oxygen.go` | decides when fuel or airflow may be taken out and boost duty added; a wrong gate gives a dangerous suggestion |
| `73a55dd` | what speaks against more timing or duty holds it | `autotune/against.go`, `knock.go`, `boost.go` | decides when advance or wastegate duty may be added |
| `d75be25`, `e4c851a` | reads lengthened with other values; the line checked first; another ECU ends the link; an answer told from a late one by its size | `ssm/ssm.go`, `ssm/continuous.go` | the code that sends to the ECU, and that ties each answer to its request |
| `ba458cb` | Codex's continuous read with the serial break, and recordings on disk | `ssm/continuous.go`; `server/live.go`, `live_spool.go`, `recording_history.go` | the one exception to "identify and read" (the break), and the recorder |
| `193717e` (line 23bv, Codex's PR 32) | each reading of a verified wideband judged at its own time, also between the ECU's polls | `autotune/fuel_observations.go`, `maf.go`, `source_lean_time.go`; `logdata/wideband_observations.go`, `csv.go` (the header lines) | changes which lean readings hold fuel and airflow reductions; 19 of its first 39 mutations were not caught (line 23bz) |
| `8a57aa6` (line 23bx) | a lean wideband reading judged against no ECU poll holds the polls on either side of it, and is reported | `logdata/wideband_observations.go` (`outside`, the stretch without a poll, the readings next to a pause); `autotune/fuel_observations.go` (`adverse`), `fuel.go` (the closed-loop branch), `maf.go` (the loop over the controller's readings, the closed-loop branch) | decides which lean readings hold fuel and airflow reductions where the log has no ECU poll to judge them by |
| `02d971e` (lines 23by, 23cb) | a lean reading between two ECU polls, or one the fuelling check counts but cannot judge against one poll, holds timing and duty at the place of each poll it can belong to | `autotune/against.go` (`places`, `onDuty`, `onCells`, `what`), `fuel_observations.go` (the two marks, `unjudged`) | decides when advance or wastegate duty may be added next to a lean reading |
| `52d9faa` (line 23bw) | a lean reading between two polls keeps holding the MAF points where the long-term trim hides the polls' own | `autotune/maf.go` (the condition under which a poll's own reading takes the place of a reading between two polls) | decides when airflow may be taken out of the MAF curve next to a lean reading |
| `69c2016` (line 23cd) | a poll without engine speed or load takes no time out of a lean stretch | `autotune/fuel_observations.go` (`inspect`: the readings next to such a poll) | decides how long a lean stretch lasted, and with it whether a lean warning is given and whether timing and duty are held next to it |
| `6c8bc15` (line 23ce) | a reading between two polls that neither is judged by changes nothing for them | `logdata/log.go` (`shifted`, `WidebandAlignment`, `RestsOn`); `autotune/fuel_observations.go` (`inspect`), `maf.go` (the loop over the controller's instants), `types.go` (`restsOn`) | decides which polls size a fuel or airflow reduction and which a doubtful reading sets aside |
| `5239519` (line 23ci) | a lean reading that cannot be judged against one poll is compared with the leanest command at a poll without the command and without its engine speed or load | `autotune/fuel_observations.go` (`adverse`, `reference`) | decides when advance or wastegate duty may be added next to a lean reading that cannot be judged against one poll |
| `c9ad98b` (line 23cj) | a poll without engine speed or load keeps its time in the fuelling check | `autotune/fuel.go` (the durations of `Fuel`), `autotune/types.go` (`standFor`) | changes every duration of the fuelling check, among them those that decide whether a lean warning is given and how long a lean mark that holds timing and duty stands for |
| `d2bd90f` (line 23cl) | a lean stretch keeps the time of the samples that say nothing before the one that ends it | `autotune/types.go` (`spell.endAt`); `maf.go` and `fuel.go` (each place where a run of lean samples ends) | decides how long a lean stretch lasted in the airflow analysis and the fuelling check, and with it whether airflow or fuel may be taken out next to it |
| `8162651` (lines 23cn, 23co, 23cp) | a lean stretch in the airflow analysis is judged as in the fuelling check: by the leaner of the readings around a moment, with or without the long-term trim, and against the leanest command where the log does not hold the commanded mixture | `autotune/maf.go` (the run of lean samples `lean4` in the pass over the ECU's polls; `moderate`, `severe` and `slowUnsized` in the pass over the controller's readings) | decides how long a lean stretch lasted in the airflow analysis, and with it whether airflow may be taken out next to it and whether a lean warning is given |

Second: getting a lost link back, and which times count as measured.

| Commit | What it does | Where to look | Why |
|---|---|---|---|
| `f3db71b`, `3bc1858`, `7b18c84` | a lost link brought back within the time shown, only through the tuner's Bluetooth device | `server/live_hold.go`, `live.go`, `bt_port*.go`, `live_ports.go` | many paths that depend on timing; tested with simulated ports only, never on the owner's adapter |
| `e1daa40`, `0205f8d`, `bce69fe`, `9ee9e6e` | a time that is not read is an assumption; wideband readings moved between rows; readings with the same time | `logdata/csv.go`, `log.go`; `autotune/fuel.go`, `maf.go` | how long a lean stretch lasted, and how a change is sized, rest on them |
| `867ad51` | dates in the time column of a log; what is remembered for an ECU | `logdata/csv.go`, `log.go`; `server/live_settings.go` | a date read wrongly changes the spacing of the rows |
| `848f23a` | no intake temperature reading is taken as the temperature of the air | `logdata/intake.go`; `autotune/project.go`, `knock.go`, `boost.go`, `fuel.go` | changes what the knock and boost findings say |
| `84e9be7` (line 23am) | a saved drive says why it ended | `server/live_spool.go` (`finishCapture`, `writeEnd`, `inspect`), `live.go` (the ways a recording stops); `logdata/drive_end.go` | changes how the recorder finishes a file and what recovery after an unexpected exit accepts |
| `4bfdd56` (line 19f) | with "Reconnect by itself", a link on which no reading has come back for 10 s is brought back like one whose port failed | `server/live.go` (the reading loop: `answered`, `quiet`), `live_hold.go` (`quietFor`) | changes what happens with the ignition switched off on the default setting (the link ends if the ignition stays off for the 5 minutes of trying); tested with simulated ports only, never on the owner's adapter |
| the commit of 2026-12-08, 21:17 UTC (line 19e-1) | a wideband controller read on a second serial port while the link runs, and the claims that keep the link's paths and the controller off each other's ports | `server/wideband.go` (`startController`, `stopController`, `controllerFault`, `runController`, `letGo`, `release`), `wideband_port.go`; `live.go` (`linkOnLocked`, `connectRefusal`, the holds of the ECU side's openings), `live_find.go`, `live_ports.go` | a second serial port, and paths that depend on timing and on a lock order (the link's lock, then the live state, then the controller); tested with stand-in ports only, never with a USB adapter or the controller |

Not flagged so far: `861f74d` (the watched folder), `ee64d06` (a line
above the heading), `50a51f2` (breaks in the live charts), `8e1bc0f`
(values not offered named; the start of a recording), `ca5ccf5` (no
closed-loop fuel trims from 5000 rpm on in the MAF calibration),
commits that change only the page, and commits of documents or of
this log.

## Commit by commit

Newest first. One entry for every commit from `f62aee5` on: why, what
changed and where, what it rests on, which checks were run and how they
came out, what is still open on hardware, and what the other side
(Codex) is asked to do next. A commit cannot name its own hash; its
entry gives the subject, and the hash is added by the next commit.

**2026-12-08, 21:17 UTC. "server, page: the AEM 30-0310 read on a second serial port while the link runs, only listened to and shown on Live, not recorded (line 19e-1)"** (parent `ca5ccf5`).
- Why: the owner's goal of 2026-12-08 asks to look into the data output
  of the tuner's link and its limit on how much can be logged at once.
  The ECU's line carries 480 bytes a second, requests and answers
  together (the standard set gives 5.9 scans a second). The owner's AEM
  30-0310 sends its reading on a serial line of its own (AEM's manual
  10-0310: 9600 bit/s, 8 data bits, no parity, 1 stop bit, the value
  followed by CR LF), so reading it on its own port costs the ECU's line
  nothing. Line 19e was split in four on 2026-12-08 (entry of 17:31
  UTC); this is part 1: the controller read and shown on Live, not
  recorded, and counted as measured lambda nowhere. Recording it is line
  19e-2a (19e-2b draws it on the Logs page); letting it count is line
  19e-3 (P0 territory).
- What changed:
  - `server/wideband_port.go` (new): the controller's port is opened at
    9600 bit/s, 8N1, with DTR and RTS held low (go.bug.st/serial v1.8.0
    raises both when it is not told how to set them), and held as a type
    that can only be read, given a read timeout and closed: nothing can
    be written to it, no break sent on it, and its control lines are not
    changed after it was opened. Two names of one port are compared
    without the `\\.\` that Windows puts in front, in capitals.
  - `server/wideband.go` (new): the reader, a goroutine of its own,
    started and stopped under the lock that Connect and "Find the tuner"
    take. A read waits at most 250 ms. Lines are cut at LF, one CR at the
    end dropped, at most 32 bytes; what arrives before the first line end
    after each opening is dropped. A line is taken only where it is a
    plain decimal number (no sign, exponent or comma) within the range of
    the unit the owner set, lambda 0.55 to 2.00 or AFR 8.0 to 20.0,
    compared as it is written, not as a float; a reading at an end, or
    so close to one that it is read as that end, is marked. Every other
    complete line is counted as rejected, and the last one is shown
    without its control characters. Every line of one read of the port
    gets that read's time. States, over the last 2 s: starting, reading,
    no valid line, quiet, lost, stopped. A lost port is opened again
    after 2, 5 and 10 s, the last wait repeated, and only where the USB
    ids and serial number of the port, where known, are those it had at
    Start. The status goes to the page as the event "wideband" with a
    sequence number, at most ten times a second for a new reading, at
    once for a change of state. After Stop, or after a fault in the
    program, the status says whether the controller still holds its port
    (closing), and it is sent once more when the controller lets go of
    the port, unless another controller has been started since. After a
    fault, the stopped status is sent before the port is closed, takes its
    number while the live state is locked, and is sent only for the
    controller the status of the link shows.
  - The claims on a port (`server/live.go`, `live_find.go`,
    `live_ports.go`, `wideband.go`): from Start until its reading has
    ended, the controller holds its port. Connect is refused on it with
    the reason, "Find the tuner" does not open it and lists it as not
    asked, a lost link is not brought back on it, and it is not chosen
    or remembered as the tuner's port. After Stop, or after a fault, the
    hold lasts until the port the controller had open is closed and an
    opening of the port that had not come back has come back, the port
    it opened closed again. The other way round, the controller is not
    started on the simulated car, on the port of a link to the ECU that
    is connecting, up or being brought back, on a port still being
    opened or closed for the ECU, while "Find the tuner" asks the ports
    (also where the Start came just before the search began), or on a
    port a stopped controller still holds; one controller at a time.
  - `server/live_settings.go`: the port, the unit and the USB ids and
    serial number of the controller last started are remembered in
    `live-settings.json`. `server/server.go`: Start and Stop, and Close
    stops the controller.
  - The page (`web/js/views/live.js`, `app.js`, `app.css`): a card with
    the controller's port (every port listed except the simulated car
    and the tuner's), the unit, Start and Stop, and a tile with the
    value, its unit, lambda at AEM's 14.65 where AFR is set, its age, the
    state and the rejected lines; it says that the reading is the
    controller's own, not recorded and counted nowhere. While the
    controller is started, the tuner's port list marks its port, which
    cannot be chosen there. While a stopped controller still holds its
    port, the tile says that the port is still being opened or closed.
    The tuner's ports are listed again when a status says that the
    controller was stopped or that it let go of its port, and when a
    started controller is followed by one started on another port,
    whichever way the status reaches the page (its own event, the status
    of the link, a stream opened again, or the state asked for).
  - Documents: a new section of the user guide, "Wideband controller on
    a second port"; the sentences on Connect, "Find the tuner", **Look
    again**, bringing a lost link back and the remembered port (user
    guide, safety and limits, capability map, README) now say what a
    port the controller holds does to them; the capability map's
    auxiliary logger is "Partly: shown, not recorded".
  - This log: line 16b gets its hash, line 19e-1 is done, line 19e-2 is
    split in two after a study, and line 23cr is new (note of this time
    above).
- Review: an agent that did not write the change reviewed it (read
  only); it found six defects (F1 to F6: among them an opening begun by
  Connect or "Find the tuner" that completed on the controller's port,
  a Stop that gave up and let the port go while the controller's own
  opening was still pending, and a Start that raced the start of "Find
  the tuner"), three P1s (a note that stayed after Stop, a port filled
  in from a list that did not offer it, a sentence of safety and limits
  that said every line not taken is counted), six P2s and two nits. All
  were fixed, each with a test that fails without it. Three more checks
  followed, each by an agent that had not written the fixes it checked:
  - the second found three more: after a Stop that gave up, or a fault
    while the port's closing was held up, the page was never told when
    the port was let go, so the tuner's port list stayed as it was (N1);
    the hold's words said "being closed" where an opening could still be
    pending (N2); a message lacked its final period (N3);
  - the third found four P1s: the page listed the ports again only where
    the controller's own event brought the status, and three sentences of
    the user guide said more than the code keeps; and one P2: no test
    that a started controller's status never says closing. With those
    fixes, the fault path was put in the order Stop keeps (above);
  - the fourth found no P0 or P1, one P2 (the States paragraph gave two
    states for the first 2 seconds after an opening) and one nit (no test
    held the lock a fault waits for while a change of the status is
    being sent). Both were fixed for this commit, with a sentence of
    **Look again** on a port chosen by hand without a Bluetooth device
    that a controller holds; those last three changes were checked by
    their tests and two mutants, not by another agent.
- Tests: new `server/wideband_test.go`, `wideband_claim_test.go` and
  `page_wideband_test.go` (17, 24 and 5 top-level tests; the page tests
  run node on the real `app.js` and `live.js`); `live_ports_test.go`
  follows the change. Every fix was proved with mutants that put the
  old behaviour back or take the guard out, each caught by a named test,
  more than 150 over the four rounds. On the code as committed, two are
  not caught: the let-go status sent before the hold is deleted with no
  delay at all (a gap of microseconds that no test from outside can see;
  20 ms and more are caught), and a page mutant that does the same as
  the code (two calls in the other order). The new and changed tests ran
  with the race detector: no race. The gate ran the whole suite.
- On hardware: nothing. Every test stands in for the ports: no Windows
  serial port, no USB adapter, no AEM 30-0310. How often the controller
  sends, how many lines one read brings, what it sends while warming up
  and with the sensor unplugged, and its delay against the ECU's
  readings are line 19e-4, for the owner on the car.
- Deeper review: flagged (second table): a second serial port, and a
  table of claims shared by the link's paths and the controller's, with
  a lock order (link lock, then the live state, then the controller)
  that only tests with stand-in ports have exercised.
- Next for Codex: please replay `ca5ccf5` and this commit; and, of the
  design questions of 13:52 UTC still open: DTR and RTS low at opening;
  how many lines one read returns at 9600 bit/s on Windows with a USB
  serial adapter (or com0com): the lines of one read share its time, in
  the tile now and in line 19e-2a's rows. The hand-off of this commit on
  issue 1 asks about line 19e-2a's design and line 23cr as well. Next
  here: line 19e-2a.

**2026-12-08, 17:31 UTC. `ca5ccf5` "autotune: closed-loop fuel trims from 5000 rpm on, or on a row without engine speed, size nothing in the MAF calibration
(line 16b); line 19e split in four"** (parent `63ad052`).
- Why: the owner's rule of 2026-12-06, that tuning at 5000 rpm and above
  needs a wideband. Line 16a put it in the rule for timing given back and
  duty raised; line 16b is the fuelling check and the MAF calibration.
  Review G6 of `24b395e` (P1) found that the MAF calibration took
  closed-loop fuel trims at any engine speed. A closed-loop trim is the
  ECU's answer to the front oxygen sensor, a narrowband. A study of the
  code (read only; probes run through overlays, not committed) showed it:
  600 closed-loop rows at 5500 rpm with the short-term trim at −8 % and
  no wideband took 7.9 % of airflow out of a point of the curve that the
  ECU reads in power mode near 3000 rpm; the same at exactly 5000 rpm, at
  6500 rpm, and on rows without an engine speed reading. Through
  smoothing, gap filling and fading such rows moved points they did not
  lie on, and through the floor that a point's power-mode samples set
  they kept a point from an enrichment that a confirmed wideband asked
  for. By the letter of AGENTS.md (airflow removed under load where the
  logs cannot rule out a lean mixture) that is a P0 for a reduction on a
  point also used under load; G6 graded it P1. The fix is the same.
- What changed:
  - `autotune/maf.go`: in the closed-loop branch, after its other checks
    and before the sample is added, a sample at 5000 rpm or more
    (`wideOnlyRPM`), or on a row without an engine speed reading, is
    counted under "closed loop at 5000 rpm or more, or without engine
    speed (only a wideband counts there)" and its time is noted on the
    points it lies on; it sizes nothing, so it reaches no other point by
    smoothing, gap filling, fading or the floor either. Each row is
    judged by its own engine speed, since the curve has no engine speed
    axis. A new note, "Fuel trims from 5000 rpm on left out", counts
    them; the reason of every point that changes says for how many
    seconds such samples lay on it; "No usable samples" names the line.
    Power-mode samples with a confirmed wideband size at every engine
    speed as before, and the holds set by rows under load are worked out
    for every row first, as before.
  - The fuelling check (`autotune/fuel.go`) kept the rule already: it
    suggests fuel only from a confirmed wideband in power mode. Not
    changed; a guard test pins it.
  - `autotune/against.go`: the comment of `wideOnlyRPM` says that the
    MAF calibration keeps the same line, row by row.
  - `docs/user-guide.md`, `docs/safety-and-limits.md`,
    `docs/capabilities.md` and the page's text of the analysis
    (`web/js/views/auto.js`): the line in the MAF calibration.
  - `autotune/wideband_random_test.go`: the cruise of the random
    lean-pull test ran at the engine speed of the pull, up to 6800 rpm,
    so with the change it lost the closed-loop trims it is there for
    ("points kept that lose airflow without the lean window" came 228
    times in 500 rounds, 250 wanted). It now runs below 5000 rpm.
  - This log: line 16b done; line 19e split in four (19e-1 to 19e-4: 3,
    3, 3 and 1 points against 3 for the whole), so the total went from
    529 to 536.
- Tests: new `autotune/maf_wideonly_test.go`, 10 tests. Eight fail
  without the change (checked by overlaying the `maf.go` of `63ad052`):
  trims at 5000, 5500 and 6500 rpm in both directions size nothing
  (4900 rpm still does); rows without an engine speed field or column;
  gap filling, fading and smoothing from such rows; a point with rows on
  both sides of the line, sized from those below it, with the seconds
  in its reason; a confirmed wideband's enrichment no longer held back;
  a faded point's reason; the time of a sample between two points split
  as its weight is; a share of time that rounds to nothing not printed.
  Two guards pass either way: a confirmed wideband at 5500 rpm sizes in
  both directions; the fuelling check sizes nothing from 5000 rpm on
  from closed-loop running or the front sensor, gives its Danger warning
  on a lean front sensor and sizes from a wideband. Mutation of the new
  code: 16 of 16 mutants caught. The gate ran the whole suite.
- Review: an agent that did not write the change reviewed it (read only;
  probes through overlays, not committed) and found no P0. Fixed before
  this commit: three new sentences said the calibration takes nothing
  from the fuel trims from 5000 rpm on, but a power-mode sample sized by
  the wideband still takes the long-term trim into account, only ever
  towards more air (the user guide says so); they now say that a
  closed-loop sample sizes nothing (P1). The note counts only the
  samples that meet the other conditions, and the documents now say so;
  a share of time that rounds to 0.0 s is not printed; a check that
  could not fail and a test that tested nothing were taken out. Left as
  it is, for Codex and the owner to see (P2): closed-loop trims of +6 %
  at 5500 rpm used to temper a reduction that a confirmed wideband 2 %
  rich at 5500 rpm asked for (+3.35 % before); now the reduction goes
  through (−2.00 %). That follows "only a wideband counts" from 5000 rpm
  on, and the wideband rules out a lean mixture on those samples; if the
  trims from 5000 rpm on should still be able to hold a reduction (never
  size one), that is a small change.
- Deeper review: not flagged: the change only takes inputs away from the
  MAF calibration and adds no way to change the curve; it was studied,
  reviewed by an agent that did not write it, and mutation-tested.
- Next for Codex: please replay `63ad052` and this commit, and say
  whether judging each closed-loop row by its own engine speed is the
  reading of the owner's rule you would take. The other reading, studied
  and not built: a closed-loop sample from 5000 rpm on counts where a
  confirmed wideband reads on both sides of its moment. Next here: line
  19e-1 (built in a scratch tree, being fixed after its review), then
  19e-2.

**2026-12-08, 13:31 UTC. `63ad052` "docs, worklog: fast and slow groups studied and not built (line 23f); the capability map says what it does not keep
(lines 19i, 19j); rows with an empty cell (new line 23cq)"** (parent `8e1bc0f`).
- Why: line 23f was the next step on the logging limit: values read in a
  fast and a slow group, so that those that change fast are read more
  often within the 480 bytes a second of the line. Before building it,
  two studies of the code (read only, nothing run) asked which values
  can be read less often without changing a suggestion or a warning, and
  what reading in groups would take. Lines 19i and 19j: sentences of the
  capability map that the code does not keep.
- What the study found (worked out from the code; nothing measured):
  - The standard set (14 values, 17 bytes, one request) gives at most
    5.9 scans a second. With coolant temperature, intake temperature and
    long-term trim read one per scan in turn: 6.6 (+11 %); read every
    fourth scan: 6.7 (+12.5 %); with only the two temperatures read less
    often: 6.2 to 6.4. Each request carries 13 bytes of framing, and the
    three values are 3 of the 17 bytes, so little is saved. The simulated
    car read 5.4 against its 5.9, so the car would likely gain less.
  - A value read less often leaves its cell empty in the rows between,
    and the analyses misread such rows today. Checked here in the code:
    the fuelling check sizes a closed-loop row without its long-term trim
    as if the trim were 0 and adds it into the closed-loop trim
    (`autotune/fuel.go`, the closed-loop branch: `lt` stays 0), so +12 %
    read on one row in four counts as about +3 %; its narrowband check
    starts counting again after a row without the front-sensor voltage
    (`leanRun, oddRun = 0, 0`), so with one reading in four the 0.3 s it
    needs is never reached and its Danger warning is not given; the
    airflow analysis rejects a row without coolant temperature as
    "engine not warm" (`autotune/maf.go`, `cold`). From the study, to be
    shown with tests: a row without MAF voltage is placed on the curve by
    its airflow and counted as placed by voltage; injector duty peaks are
    missed over rows without pulse width. The study also named as a P0
    that the hold "independent stock oxygen sensor and wideband disagree"
    is lost on a row without the front-sensor voltage. Checked here, it
    is not one: such a row is judged as in a log without that sensor, by
    the source-qualified wideband (`autotune/wideband_source.go`,
    `mixtureSafety`).
  - The program's own recordings hold no knock value the analyses use,
    no commanded mixture and no boost target, so giving timing back and
    raising duty are held on every row of them, whatever the rate.
- Decision: fast and slow groups are not built. They give little, and
  every recording would have empty cells that three analyses misread.
  What gives more readings a second: continuous reads (20.9 a second for
  the standard set; built, waiting for one test on the car), and fewer
  values per stage, which the coach is to choose. Line 23f stays open
  for that, with the coach (lines 23c and 23e).
- What changed:
  - `docs/capabilities.md` (line 19i): "Tested with simulated ECUs and a
    virtual serial link" now says the virtual serial link was Codex's,
    outside this repository; "the standard diagnostic values only" now
    names the unconfirmed advance-multiplier address that **Offer
    unconfirmed values too** offers; a wideband column is "recognised
    and used" only once its source has been confirmed, and reading a
    controller on a second port is not built; the replay of the 58
    archived originals is named as Codex's, outside this repository.
    Line 19j: a direct Bluetooth socket connection, as projectLAMBDA's
    logs show it using, is said not to be built; beta 1.7.3.6 is said
    not to have been scanned or compared.
  - `docs/safety-and-limits.md`: the sentence that a row with an empty
    field is left out by the analysis that needs it now names the three
    cases checked above, in which it does not hold yet.
  - This log: lines 19i and 19j done; line 23f rewritten; new line 23cq
    (4 points), so the total went from 525 to 529 points.
- Tests: none changed (documents and this log only); the gate ran the
  whole suite.
- Deeper review: not flagged: documents and this log only.
- Next for Codex: please replay `4bfdd56` (flagged), `50a51f2` and
  `8e1bc0f`, and say whether you agree to leave fast and slow groups
  unbuilt. Next here: line 19e (the AEM 30-0310 read on a second port
  while the link runs), starting with a study of what it takes; then
  23cq with 23ck, 23cm, 23cg, 23ch, 23v and 22d.

**2026-12-08, 13:04 UTC. `8e1bc0f` "server, page: the standard set names the values the ECU does not offer; a recording keeps when it started, with
the time zone (line 19h)"** (parent `50a51f2`).
- Why: line 19h (from the check of line 19). (a) Where the standard set
  was read, a value of it that the ECU did not offer was left out without
  a word: the card listed what was read, and the details of a recording
  listed only the offered values as the ones asked for, so nothing showed
  that one was missing. The guide's sentence that a value left out when
  the link started is named once a link brought back offers it held only
  for remembered values. (b) A recording kept its start only in its file
  name, as local time to the second, without the time zone: recordings
  on either side of a change to or from summer time cannot be put in
  order by it, nor matched to the second with a log of another device.
- What changed:
  - `internal/server/live_settings.go` (`chooseValues`): where the
    standard set is read (Standard channels, and the fallback when none
    of the remembered values is offered), each value of it that the ECU
    does not offer is named in the note ("13 of the standard values were
    not offered when this link started and are left out: ...") and kept
    among the values left out, so a link brought back to an ECU that
    offers it now says so (the sentence that was there for remembered
    values). With Standard channels, the values asked for are the whole
    standard set, so the details of a recording list a missing one under
    Requested but unavailable. All ECU-advertised standard channels is
    unchanged.
  - `internal/logdata/drive_details.go`: `startedAt` in the
    `# gc8tune drive:` line, RFC 3339; a file with another value there
    is read without its details, with the warning the details already
    had ("invalid start time in drive details"). Left out where empty,
    so files written before read as before.
  - `internal/server/live_spool.go`: each recording writes the moment it
    started (the moment its time column counts from and its file name is
    made from) by the computer's clock, to the millisecond, with the
    offset of its time zone. The link's details are copied, not changed,
    so each recording on one link keeps its own start.
  - `internal/server/web/js/drive-details.js`: Drive details shows
    **Started (computer clock)** first, for example "2026-12-08
    07:34:56.123 (UTC-05:00)"; a value it cannot take apart is shown as
    the file has it.
  - `internal/server/live_hold.go`: a comment.
  - `docs/user-guide.md` (what is read; Drive details; Selection) and
    `docs/capabilities.md` (logging profiles; recording history).
- What changes for the owner: with the standard set on an ECU that does
  not offer all of it, the card names what is missing, and Drive details
  lists it under Requested but unavailable. Drive details of a new
  recording says when it started, with the time zone. The CSV has one
  field more in its `# gc8tune drive:` line; its rows are unchanged.
  Recordings made before have no start there, and for Standard channels
  their Requested parameters hold only the values the ECU offered.
- Rests on: the clock and time zone of the computer when a recording
  starts.
- Tests:
  - `logdata/drive_started_test.go` (new): the start written and read
    back in three zones; nothing written without one; a start that is
    not RFC 3339 refused on writing and on reading, and a file with one
    opened with a warning and without its details.
  - `server/live_drive_started_test.go` (new): recordings with the
    computer at UTC-5, UTC+9 and UTC keep their start in that zone, to
    the millisecond; the file name has local time; the link's details
    stay without a start. Two recordings on one link each keep their
    own start, the second later than the first, also as
    `/api/live/history/details` gives them.
  - `server/live_standard_left_out_test.go` (new): the standard set on
    an ECU that offers engine speed only names the 13 others at Connect;
    back to an ECU that offers them all, the card also says that it
    offers them now; back to one that offers engine speed only, it says
    no more; a new Connect to one that offers them all reads the 14 and
    says nothing. Called directly, the choice of values names one value
    not offered in the singular, and All ECU-advertised standard
    channels names nothing.
  - `server/page_drive_started_test.go` (new, needs node): Started comes
    first, with the offset in five forms (-05:00, +09:00, Z, z, +00:00);
    a start the page cannot take apart is shown as the file has it; no
    such line without a start; the standard set with two values missing
    lists them under Requested but unavailable.
  - Changed: `drive_recording_details_test.go` (the standard set asked
    for whole), `live_left_out_test.go` (the fallback's note names the
    standard values not offered), `live_drive_recovery_test.go` (the
    recovered and the saved file keep the start).
  - The new server and page tests and the changed ones fail on the code
    before the change; the logdata test and the start tests do not build
    there (the field is new).
- Mutations: all 27 caught; the four identities, checks of the runners,
  were not. One, (7), was not caught at first; the direct test of the
  choice of values was added for it. Server: (1) only the offered values
  asked for with Standard channels; (2) the whole standard set asked for
  in the fallback too; (3) nothing named; (4) named in the note but not
  kept as left out; (5) a value left out twice; (6) every value counted
  as standard; (7) the plural for one value; (8) All ECU-advertised
  standard channels taken as the standard set; (9) no start written;
  (10) the start without milliseconds; (11) with trailing zeros cut;
  (12) in UTC; (13) the time the heading is written instead of the
  start; (14) the link's details changed in place; (15) the first start
  kept for every recording on a link. Logdata: (16) any start taken;
  (17) an empty start written; (18) the start not kept. Page, changed in
  place in a scratch tree: (19) nothing shown where the start cannot be
  taken apart; (20) "Z" shown as it is; (21) a lowercase "z" not taken
  as UTC; (22) the fraction dropped; (23) the pattern case-sensitive;
  (24) not anchored at its end; (25) the line last; (26) the raw text;
  (27) the line shown without a start.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: in a browser; on the owner's computer (the time zone as
  Windows gives it to the program).
- Deeper review: not flagged: it changes what the card says, adds one
  field to the heading of a recording and one line to Drive details;
  nothing sent to the ECU and no suggestion changes; a file with the new
  field is recovered and read like one without (tested).
- Next for Codex: please replay `4bfdd56` (flagged), `50a51f2` and this
  commit. Next here: line 23f (readings split into a fast and a slow
  group, so that the values that change fast are read more often within
  the 480 bytes a second of the line), then 23cm, 23ck, 23cg, 23ch, 23v
  and 22d.

**2026-12-08, 12:37 UTC. `50a51f2` "server, page: the live charts leave a break where readings failed or the link was lost
(line 19g)"** (parent `4bfdd56`).
- Why: line 19g (from the check of line 19). The small charts on Live
  draw the latest readings one after the other. After a lost link came
  back they joined the last reading before the loss to the first after
  it, as if nothing had been missed; so after readings that failed. A
  straight line across a stretch without readings looks like a change
  that was read.
- What changed:
  - `internal/server/live.go` (the reading loop): a reading that follows
    readings that failed (`misses > 0`), or the first one of a link
    brought back (`resumed`, set when the hold dialled the link), carries
    `"gap": true` in its sample. Nothing else in the sample changed; the
    recording and the saved file are as before (a lost link already
    leaves a marked gap there).
  - `internal/server/web/js/views/live.js`: `addSample` (new, exported
    for the test) adds a reading to the recent values of each channel;
    before one marked as a gap it puts an empty place, unless the chart
    has no place yet or the place before is empty already (a reading
    without a value). A chart keeps 240 places, a break taking one;
    `while` instead of `if` drops as many old places as were added.
  - `docs/user-guide.md` (the sentence on the small charts).
- What changes for the owner: on the Live screen a chart line stops
  where readings were missed and starts again after them, instead of a
  straight line across. The values shown, the recording and the saved
  file are unchanged.
- Rests on: the small chart lifting the pen at an empty place
  (`charts.js`, `sparkline`, unchanged).
- Tests: `server/live_gap_sample_test.go` (new): a link with the tick;
  one reading fails on the port, and the sample after it is marked; the
  link is lost and comes back, and the first sample after it is marked;
  no other sample is (samples and statuses as the event stream sends
  them). `server/page_live_gap_test.go` (new, needs node): the Live view
  mounted with stand-ins; a break before a marked reading, one before
  each marked reading in a row, no second break after a reading without
  a value, 240 places with the latest last, and no break at the start of
  a chart. Both fail on the code before the change.
- Mutations: 12 of 14 caught. Not caught: the two identities, checks of
  the runners. Server: (1) only failed readings mark a gap; (2) only a
  link brought back does; (3) a single failed reading is no gap; (4)
  every reading after a link came back marked; (5) the first link marked
  instead; (6) the mark not sent. Page, changed in place in a scratch
  tree, because node reads the file from disk: (7) a second break after
  an empty place; (8) a break at the start of a chart; (9) no break;
  (10) one old place dropped at most; (11) one place more; (12) the mark
  lost between the event stream and the chart.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: in a browser. The page test runs the view in node, with
  stand-ins for the page around it.
- Deeper review: not flagged: it changes only what the charts draw and
  adds a field to the live sample; nothing sent to the ECU and no
  suggestion changes.
- Next for Codex: please replay `4bfdd56` (flagged) and this commit.
  Next here: lines 19h and 23f, then 23cm, 23ck, 23cg, 23ch, 23v and
  22d.

**2026-12-08, 12:25 UTC. `4bfdd56` "server: with Reconnect, a link on which no reading comes back is brought back
like a lost one (line 19f)"** (parent `ee64d06`).
- Why: line 19f (from the check of line 19). How the tuner's Bluetooth
  port behaves when its connection drops was not checked on hardware: the
  port can report an error, leave a request hanging, or go quiet. The
  first two were brought back by themselves with "Reconnect by itself"
  ticked; a port that went quiet looked like an ECU that does not answer
  and was waited for on the same port until Disconnect, or for about 24
  hours, with a running recording left open.
- What changed:
  - `internal/server/live.go` (the reading loop): `answered` notes when
    the last reading came back (before the first, when the link came up).
    With Reconnect, a reading that fails once no reading has come back for
    `quietFor` has the link taken as lost as a port that failed does:
    `markLost`, the port closed, `holdLink`. The status gives how long no
    reading came back and how many failed in a row, and says that the
    ignition may be off or the Bluetooth connection dropped without an
    error. The status of an ECU that is not answering says, with
    Reconnect, when the link will be brought back. Without Reconnect
    nothing changed.
  - `internal/server/live_hold.go`: `quietFor`, 10 s unless
    `Config.QuietFor` sets another time (`internal/server/server.go`); the
    comment at the top says what becomes of an ECU that stops answering.
  - `docs/user-guide.md` ("When the readings stop": the first point and
    the sentence on what a Bluetooth port does; "When the link ends by
    itself": the third point no longer happens with the tick),
    `docs/safety-and-limits.md` (the item on an ECU that does not answer),
    `docs/capabilities.md` (reconnecting by itself).
- What changes for the owner: with the tick, which is the default, the
  ignition switched off for longer than about 12 s is handled as a lost
  link: the program tries to bring it back, which it does once the
  ignition is on again within the 5 minutes of trying; if it stays off,
  the link ends after them, a running recording is saved, and the card
  says why. Connect again once the ignition is on. Before, the link
  waited on the same port for as long as it took, and the readings came
  back by themselves when the ignition was switched on again. A Bluetooth
  connection that drops without an error is now brought back by itself
  instead of being waited for.
- Rests on: the program's own waits. A reading that gets no answer takes
  about 4 s (three tries of 1.2 s, then a pause of 0.25 s); with the
  simulated ECU the third failed reading came 11.7 s after the last
  reading and the fourth 15.7 s after it, so with 10 s the link is taken
  as lost at about the third.
- Tests: `server/live_quiet_link_test.go` (new). (1) A link with the tick
  and 14 s set, up for 5 s, then a port that takes every request and
  answers none: at the third failed reading the status says that the ECU
  is not answering and when the link will be brought back, the recording
  runs and the one port is open; at the fourth the link is lost, with the
  reason; the port is closed once; attempts fail while the tuner cannot be
  reached; once it can, the link is back (restored 1), the recording goes
  on, and the saved file has one gap, with a note that the link was lost
  once and came back. On the code before the change this test fails: the
  link stays "not answering". (2) With 0.1 s set, the first failed reading
  ends the wait, and the link is shown as lost while the driver has not
  come back from closing the quiet port; when the time shown has passed
  the link is given up and the recording saved, without waiting for the
  driver, and nothing is opened after it. (3) The default of 10 s, and a
  time set in Config. (4) A port that answers the identification and
  then no reading, with 6 s set: the link is taken as lost at the second
  failed reading, 8 s after Connect, not at the first; before the first
  reading the time counts from when the link came up.
  `TestAnECUThatStopsAnsweringIsWaitedFor` (without the tick) is
  unchanged and passes.
- Mutations: 11 of 12 caught over three runs, two of them by tests
  added for them ((2) and (4) above). (2) The quiet check also without
  the tick (caught by `TestAnECUThatStopsAnsweringIsWaitedFor`); (3) any
  failed reading quiet enough; (4) the time of the last reading never
  moved on; (5) the time counted from no time instead of from when the
  link came up; (6) the quiet time not handed on; (7) the status of an
  ECU not answering without the sentence on bringing the link back; (8)
  the link not marked lost before its port is closed; (9) the quiet port
  not closed; (10) the link not brought back; (11) a default of 20 s;
  (12) the time set in Config ignored. Not caught: (1) the identity, a
  check of the runner. A change that counted from Connect could not be
  built (it leaves a variable unused) and is not counted.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: on the owner's adapter, whether its port reports an error,
  leaves a request hanging or goes quiet when the Bluetooth connection
  drops, and how long a failed reading takes there. That needs the car.
- Deeper review: flagged (second table): it changes what happens with the
  ignition off on the default setting, and rests on timing tested with
  simulated ports only.
- Next for Codex: please replay `8162651`, `ee64d06` and this commit. On
  the parked-car comparison, if you get to it: with the tick, switch the
  ignition off for 30 s and on again, and note what the card shows. Next
  here: lines 19g, 19h and 23f (the Bluetooth link and the data output
  first, as the owner's goal asks), then 23cm, 23ck, 23cg, 23ch, 23v and
  22d.

**2026-12-08, 11:51 UTC. `ee64d06` "logdata: a title or a line of group names above the heading is passed over
(line 23cc)"** (parent `8162651`).
- Why: line 23cc (found while writing the tests of line 23ca; in the code
  before it as well). A line above the heading with a field for each
  column, as a title followed by a delimiter for each column or a line of
  group names over the columns, was taken for the heading where a row of
  readings lay within two lines of it. The columns were then named from
  that line, and the real heading under it was set aside, or read as a
  row of units where it held a unit the program knows. A file with a line
  of group names over a merged log whose first row is the controller's
  lost every channel; a title over a line of group names over an ECU log
  lost every engine channel. The user guide asked for such a line to be
  deleted.
- What changed:
  - `internal/logdata/csv.go` (`ParseCSV`, the search for the heading):
    where the row of readings that settles a line as the heading is the
    second line under it, the line between is taken for the heading
    instead where the row has a field for each of its columns and it is
    more of a heading (`headsBetter`, new): it names more columns than
    the line above (`named`, new), and no more than half of its names are
    units this program knows (`unitsIn`, new). A row of units names no
    more columns than the heading above it, or is mostly units, so it is
    still read as one.
  - `docs/user-guide.md` ("Rows of a second source"): when such a line is
    passed over, and that otherwise it is still taken for the heading and
    has to be deleted.
    `internal/logdata/rows_of_a_second_source_test.go`: a comment that
    explained the old behaviour is cut back.
- Tests: `logdata/line_above_heading_test.go` (new). Where a line is
  passed over, the file reads as the same file without it: the same
  channels, rows, times, values and warnings. A title followed by a
  delimiter for each column, with empty fields and with fields of spaces,
  with and without a delimiter at the end of each line, over an ECU log;
  a line of group names over a merged log whose first row is the ECU's,
  the controller's or the third; a title over a line of group names; a
  title over a heading of short names, half of them units. What stays as
  it was: a row of units under a heading with an empty name is read as a
  row of units (it names more columns, but is mostly units); a row of
  units that names every column, and a second line of names under the
  heading, are no heading; a heading with an empty name directly over its
  readings is the heading (its first row of readings names every column,
  but is the row itself); where the readings have a field more than the
  heading names, the line above is taken for the heading, as the user
  guide says. With the code before this change put back (mutation 2), the
  four tests of lines that are passed over fail.
- Mutations: 9 of 10 caught, three of them by tests added for them (the
  space-padded title; the readings with a field more than the heading).
  (2) The line between never taken; (3) taken also where the row of
  readings lies directly under the first line; (4) no check that the
  readings fit the line between; (5) the readings checked against the
  first line instead; (6) as many names as the line above suffice; (7)
  exactly half units counts as too many; (8) no guard on units; (9) a
  field of spaces names a column; (10) any word counted as a unit. Not
  caught: (1) the identity, a check of the runner.
- Left as it is: where the readings do not fit the line between (a file
  whose readings have more fields than its heading names), the line above
  is still taken for the heading and its names are used for the columns,
  as before; the user guide says so. Such a file cannot be read as its
  writer meant either way.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: the owner's logs were not looked at for such lines here:
  no copy of them is in this session.
- Deeper review: not flagged: it changes only which of two lines names
  the columns, and only where the lower one names more columns, is not
  mostly units and fits the readings; the tests compare every channel and
  value with the file without the line above.
- Next for Codex: please replay `8162651` and this commit. Next here:
  line 23cm, then 23ck, 23cg, 23ch, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 11:37 UTC. `8162651` "autotune: the airflow analysis judges a lean stretch as the fuelling check does
(lines 23cn, 23co, 23cp)"** (parent `d2bd90f`).
- Why: lines 23cn and 23co (found with the tests of line 23cl) and line
  23cp (found while fixing them), all three P0s. Safety and limits says
  of the MAF calibration that more than 4 % leaner than commanded for
  half a second or more at a stretch keeps the airflow of the points
  those samples fall on; of the fuelling check, that lean readings count
  there by the same rules as in the MAF calibration, "by the leanest of
  the readings around a sample's moment", and that a reading without the
  commanded mixture is compared with the leanest mixture the ECU can have
  commanded there, and reported as lean when it is more than 4 % leaner
  than that. The airflow analysis decided whether a sample counted
  towards a run of lean samples by other rules. A reading more than 4 %
  leaner than commanded on a poll without its long-term trim did not
  count, in the pass over the ECU's polls nor in the pass over the
  controller's readings, though one that was not lean ended the run
  (23cn). In the pass over the ECU's polls a sample was judged by the
  value read between the two readings around its moment, not by the
  leaner of them (23co). A reading without the commanded mixture more
  than 4 % leaner than the leanest command there did not count either
  (23cp). The drive of line 23cl (logged 8 times a second; a steady pull
  elsewhere reads 5 % rich on MAF point 30), laid out with half a second
  of readings 8 % leaner than commanded at the start of power mode, the
  first on point 34, the next two on point 30 and the last on point 34,
  keeps the airflow of point 30 with every poll complete. With the first
  poll without its long-term trim (23cn), or without its commanded
  mixture and reading 8 % leaner than the leanest command there (23cp),
  the stretch counted 0.375 s: the analysis took 3.37 % out of point 30
  and gave no "Wideband read lean in power mode for a while". In the
  drive of line 23cl as it is (rows 136 to 138 on point 30, row 139 on
  point 34), with row 139's wideband field empty, its reading was taken
  as the value between 8 % lean and 5 % rich, 1.5 % lean, which ended the
  stretch at 0.375 s (23co): again 3.37 % out of point 30.
- What changed:
  - `internal/autotune/maf.go` (`MAF`, the pass over the ECU's polls):
    whether a power-mode sample counts towards the run of lean samples
    (`lean4`) goes by the leanest of the readings around its moment
    (`lamHi`), compared with the commanded mixture or, where the log does
    not hold it, with the leanest mixture the ECU can have commanded
    there (`reference`); more than 4 % leaner than that counts, with or
    without the long-term trim. A reading that is not lean against the
    commanded mixture ends the run (`endAt`); one compared with the
    leanest command that is not lean against it says nothing. This now
    comes before the samples that cannot be judged are set aside, so it
    covers them too; what such a sample sizes and holds by itself does
    not change.
  - The pass over the controller's readings: a reading more than 4 %
    leaner than the commanded mixture, or than the leanest command where
    the log does not hold the commanded mixture, counts towards a lean
    stretch, with or without the long-term trim. Compared with the
    leanest command, it says nothing for the run of very lean readings
    unless it is beyond the limit for trims against it, as before. A lean
    reading on a poll without the commanded mixture or the long-term trim
    is counted in "Wideband read lean in power mode for a while" among
    the observations on rows that could not size a correction.
  - `docs/user-guide.md` (MAF sensor calibration) and
    `docs/safety-and-limits.md` (MAF calibration): a stretch ends at a
    reading that is not lean against the commanded mixture; whether a
    sample is more than 4 % lean goes by the leanest of the readings
    around its moment, as in the fuelling check, and needs no long-term
    trim; without the commanded mixture, a reading more than 4 % leaner
    than the leanest command is lean whatever was commanded, and one
    short of that does not end a stretch. Safety and limits says the same
    for a run of readings beyond the outlier limit (the rule mutation 8
    below is about, which the code had before this change). The user
    guide says that a lean reading without the long-term trim, and one
    without the commanded mixture that is lean whatever was commanded,
    still count towards a stretch, and names what the result says of
    "such a stretch" instead of "it".
- Tests: `autotune/lean_reading_test.go` (new). On the drive above with
  the stretch's first poll on point 34: point 30 keeps its airflow and
  the warning is given with every poll complete, with the first poll
  without its long-term trim, and with it without its commanded mixture
  reading 8 % leaner than the leanest command there; point 30 keeps its
  airflow with the first poll also without a wideband reading, read
  across from the last reading of closed loop (lambda 0.90, or 8 % leaner
  than the leanest command) and the first of the stretch; without the
  lean readings the drive takes airflow out of point 30. A reading
  without the commanded mixture only 3 % leaner than the leanest command
  does not start a stretch: the drive comes out as with that poll left
  out. The drive of line 23cl with row 139's wideband field empty keeps
  point 30. A lean reading on a poll without its long-term trim, or
  without its commanded mixture and lean against the leanest command, is
  counted in the warning among the observations on rows that could not
  size a correction, with the same number of samples. A burst of power
  mode of 0.625 s, all of it in its first or last 0.3 s, reading 32.5 %
  lean on every poll but the middle one, which lacks the commanded
  mixture and reads 10 % leaner than the leanest command: "Wideband read
  very lean in power mode" counts the four very lean readings, as with
  the middle poll left out. On the code before this change the first four
  tests fail (point 30 loses 3.37 %, the warning is missing, and the
  warning counts one sample and one observation on rows that could not
  size a correction too few); the last pins a rule from before this
  change (mutation 8).
- Mutations: 10 of 11 caught, one of them by a test added for it. (2) The
  run of lean samples judged by the value read between; (3) a reading
  without the commanded mixture not counted towards it; (4) nor one
  without the long-term trim; (5) a reading compared with the leanest
  command that is not lean against it ending the run. In the pass over
  the controller's readings: (6) a reading without the long-term trim
  saying nothing; (7) a reading compared with the leanest command saying
  nothing; (8) such a reading ending a run of very lean readings: not
  caught by the first run, caught by the burst test above, added for it;
  (9) a reading compared with the leanest command that is not lean
  against it counted as lean; (10) a lean reading without the commanded
  mixture, (11) or without the long-term trim, not counted among the
  observations that could not size a correction. Not caught: (1) the
  identity, a check of the runner.
- Left as it is: (1) Where the first or the last poll of the stretch has
  no wideband reading of its own, the pass over the ECU's polls judges it
  by the readings around it and counts it, and point 30 keeps its
  airflow, with the reason "no airflow taken out, because the wideband
  read lean here in power mode for a while". The pass over the
  controller's readings has no reading there, counts 0.375 s and gives no
  warning, also with every other field of that poll in the log; it was
  the same before this change with that poll complete but for its
  wideband reading. The documents promise the warning: added to line
  23cm, which grew from 3 points to 4. (2) In the merged log of line
  23cl's check, the last poll of the stretch without its long-term trim
  now gives the warning; without its commanded mixture it still does not
  (its readings, 8 % leaner than commanded, are not lean against the
  leanest command there, stoichiometric): line 23cm. (3) Where a reading
  that could not be judged lies inside a stretch, the warning gives its
  duration as "across a run of observations with unknown dwell for 1
  reading(s)", though the stretch is counted as lasting half a second:
  the reading before the one that could not be judged has no lean
  neighbour to carry its time (the rule of line 23bv). It errs on the
  side of saying less; a question for Codex, not a line.
- Checks: gofmt and vet clean; the whole suite clean (11 packages). The
  probes of line 23cl's check (overlays, not committed), rerun on this
  change: point 30 keeps its airflow in every variant (the last or a
  middle poll complete, without its commanded mixture, its long-term
  trim, its MAF voltage or its wideband reading, or left out; 8 % and 30
  % lean; one log and a merged one), and the warning now comes where the
  last poll lacks its long-term trim, in one log and in the merged one.
- Not checked: the owner's logs were not looked at for such polls here:
  no copy of them is in this session.
- Deeper review: flagged (first tier): it decides how long a lean stretch
  lasted in the airflow analysis, and with it whether airflow may be
  taken out next to it and whether a lean warning is given
  (`autotune/maf.go`: `lean4` in the pass over the ECU's polls;
  `moderate`, `severe` and `slowUnsized` in the pass over the
  controller's readings).
- Next for Codex: please replay `d2bd90f` and this commit, and say
  whether (3) above should change. Next here: line 23cc, then 23cm, 23ck,
  23cg, 23ch, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 11:12 UTC. `d2bd90f` "autotune: a lean stretch keeps the time of the samples that say nothing before the one that ends it
(line 23cl)"** (parent `c9ad98b`).
- Why: line 23cl (found with the check of the other analyses that the
  entry of line 23cj asked for; a P0). Safety and limits ("What the
  analyses assume") says that a row with an empty field is left out by
  the analysis that needs that field, and that how long something lasted
  is then judged from the rows that are left; for the MAF calibration it
  says that rows that say nothing do not end a lean stretch. A run of
  lean samples (`spell`) counted the silence of such samples between two
  lean samples, but a run that a later sample ended (closed loop, a
  reading that is not lean, a stopped engine) lost the time of those
  right before that sample. On a drive logged 8 times a second, with a
  steady pull elsewhere that reads 5 % rich on MAF point 30, half a
  second of readings 8 % lean at the start of power mode (lambda 0.864
  against 0.80; rows 136 to 138 on point 30, row 139 on point 34) keeps
  the airflow of point 30 with every poll complete or with row 139 left
  out. With row 139 without its commanded mixture or its long-term trim,
  the stretch counted 0.375 s and the analysis took 3.37 % out of point
  30. The fix showed the same in the fuelling check, with corrections
  and "Allow leaner suggestions" switched on (both are off by default):
  a reading on a poll without the commanded mixture, compared with the
  leanest mixture the ECU can have commanded there and not more than 4 %
  leaner than it, ended the stretch as a reading that is not lean, and
  3.96 % of fuel came out of cell [8 11], which the drive complete or
  without that poll keeps. The documents name such a reading one that
  could not be judged.
- What changed:
  - `internal/autotune/types.go` (`spell.endAt`, new): ends a run at a
    sample that shows the condition is over. The silence before it, of
    samples that said nothing, counts towards the run where it is half a
    second or less, as between two samples of the run (`add`). A break
    in the recording and the end of the log end a run without it
    (`end`), as before.
  - `internal/autotune/maf.go` (`MAF`, the pass over the ECU's polls):
    the runs of lean (`lean4`) and very lean (`lean`) samples end with
    `endAt` at a stopped engine, at a sample known not to be in power
    mode, at a reading judged against the commanded mixture that is not
    very lean (`lean`), and at one that is not lean, with or without the
    long-term trim (`lean4`).
  - `internal/autotune/fuel.go` (`Fuel`): the same for `lean4` and
    `lean30`. A reading compared with the leanest mixture the ECU can
    have commanded (`byLimit`) that is not more than 4 % leaner than it
    no longer ends `lean4`, nor one not more than 30 % leaner `lean30`.
  - `docs/user-guide.md` (MAF sensor calibration; Fuelling check) and
    `docs/safety-and-limits.md` (MAF calibration; Fuelling check): the
    time of rows that say nothing counts towards a stretch, also where
    they are the last before the sample that ends it, though not where a
    break in the recording or the end of the log ends it; a reading that
    could not be judged says nothing either way, so it does not end a
    stretch of lean readings.
- Tests: `autotune/stretch_end_test.go` (new). `spell` on its own: three
  samples ended at the next sample (short); with one that says nothing
  before the end (long); the same ended by a break (short); samples that
  say nothing in the middle and at the end (long); exactly half a second
  of silence before the end (long), and 10 microseconds more (short); a
  pause before the sample that ends the run (short); a run that has ended
  settles nothing more; a sample that stands for longer than the time to
  the sample that ends the run is not shortened by it (long). The
  drive above, ended four ways (a rich reading, closed loop, a rich
  reading without the long-term trim, a stopped engine): the airflow
  analysis keeps point 30 with row 139 complete, without its commanded
  mixture, without its long-term trim or left out, and takes airflow out
  of it without the lean readings. The fuelling check, with corrections
  and leaner suggestions on, keeps the fuel of cell [8 11] with row 139
  complete, without its commanded mixture, without that and the
  throttle, or left out, and takes fuel out without the lean readings.
  With the stretch 32.5 % lean (lambda 1.06), the cell keeps its fuel as
  one on which the wideband read far leaner than commanded, not as one
  with incomplete wideband data, with row 139 complete, without its
  commanded mixture or left out. On the code before this change, which
  mutations 2, 14 and 16 below put back, these tests fail.
- Mutations: 14 of 17 caught. `spell.endAt`: (2) no silence counted;
  (3) no upper limit on it; (4) a negative silence counted; (5) silence
  counted where the sample that ends the run follows it directly. Runs
  ended with `end` in the airflow analysis: (6) at a stopped engine,
  (7) at closed loop, (9) at a reading without the long-term trim that is
  not lean, (10) at a reading that is not lean. In the fuelling check:
  (11) at a stopped engine, (12) at closed loop, (13) at a reading that
  is not lean; (14) a reading that could not be judged ending `lean4`,
  (16) or `lean30`; (17) a judged reading ending `lean30` with `end`. Not
  caught: (1) the identity, a check of the runner; (8) the very lean run
  of the airflow analysis ended with `end` at a judged sample: the run of
  lean samples covers the same samples and goes on past that one, so each
  point is kept all the same, and only the reason given for it ("read
  very lean" or "read lean for a while") and the count of points held
  for a very lean reading change, which no test pins; (15) the fuelling
  check no longer ending a stretch at a sample not under load: a rule
  from before this change ("lean under load") that no test pins; a test
  for it goes with line 23cg.
- Left as it is: (1) The warning "Wideband read lean in power mode for
  a while" comes from the pass over the controller's readings, which
  this change does not touch: with row 139 left out, or without its
  commanded mixture or its long-term trim, the point keeps its airflow
  but the warning is not given, as that pass counts 0.375 s. In a merged
  log the poll left out gives the warning and the poll without its
  commanded mixture or long-term trim does not (line 23cm; the case
  without the trim goes with line 23cn). (2) With row 139's wideband
  field empty, in a burst of power mode that lies wholly in its first
  and last 0.3 s, the point still loses its airflow: that is line 23co.
  (3) The other durations the check found (line 23cm).
- Checks: gofmt and vet clean; the whole suite clean (11 packages). The
  probes of that check, rerun on this change, keep the airflow point in
  every variant (the last poll complete, without its commanded mixture,
  its long-term trim or its MAF voltage, or left out; 8 % and 30 % lean;
  one log and a merged one), except the case of line 23co.
- Not checked: the owner's logs were not looked at for such polls here:
  no copy of them is in this session.
- Deeper review: flagged (first tier): it decides how long a lean
  stretch lasted in the airflow analysis and the fuelling check, and
  with it whether airflow or fuel may be taken out next to it
  (`autotune/types.go`, `spell.endAt`; each place where a run ends in
  `maf.go` and `fuel.go`).
- Next for Codex: please replay `c9ad98b` and this commit. Next here:
  lines 23cn and 23co, then 23cc, 23cm, 23ck, 23cg, 23ch, 19f, 19g, 19h,
  23v and 22d.

**2026-12-08, 10:29 UTC. `c9ad98b` "autotune: a poll without engine speed or load keeps its time in the fuelling check
(line 23cj)"** (parent `5239519`).
- Why: line 23cj (found with the tests of line 23cf; a P1: a missing
  Danger warning and durations that are not true). Safety and limits
  ("What the analyses assume") says that a row with an empty field is
  left out by the analysis that needs that field, and that how long
  something lasted is then judged from the rows that are left. The
  fuelling check left out a poll without its engine speed or its load,
  and its time with it: each poll it read stood for the time to the next
  row of the whole log. So every duration of the check lost the time of
  such a poll, a quarter of a second at 4 polls a second, and so did the
  time in power mode under load after which the narrowband check starts
  where the throttle is still moving. Besides the note of line 23cj
  (19.8 s for 20 s), in a narrowband log without the commanded mixture
  two polls of 0.45 V in a pull at 4000 rpm and 2.19 g/rev, the second
  without its engine speed, its load or both, gave no "Front oxygen
  sensor not rich under load", a Danger finding that says to stop and
  find out why before driving hard. The same poll complete gives it for
  0.2 s, and the log without that poll for 0.5 s. The lean mark that the
  warning passes on to the ignition and boost analyses was lost with it.
  In a probe with "Count the front oxygen sensor below 5000 rpm" on,
  timing and wastegate duty next to those polls were held all the same:
  on boost the second set of rules holds every poll whose front sensor
  does not read rich.
- What changed:
  - `internal/autotune/types.go` (`standFor`, new): how long each row
    stands for in an analysis that reads only some of the rows: what
    `prepare` gives on the log without the others. A row not read stands
    for nothing, and its time goes with the row read before it, within
    the limits `prepare` sets. A pause anywhere between two rows read is a
    pause before the second, as where rows are set aside
    (`logdata.Log.EngineRows`).
  - `internal/autotune/fuel.go` (`Fuel`): the durations of the check come
    from `standFor` over the polls with engine speed and load, and the
    time in power mode under load runs on from the poll read before.
  - `docs/user-guide.md` ("Fuelling check", the narrow-band check): a poll
    without its engine speed or its load is left out of it: the poll
    before it stands for its time, as in the log without it, and the
    front sensor voltage on it is not read.
- Tests: `autotune/rows_left_test.go` (new). `standFor` on six rows: rows
  not read, the last row not read, a pause before a row not read, before
  the row after it and before a row read, and a row not read after a
  pause. The note of line 23cj gives 20.0 s with the poll at 20 s
  complete, left out, or without its engine speed, its load or both. On
  a narrowband pull at 4 polls a second (`rowsLeftPull`), the narrowband
  check gives the same finding with poll 81 without its engine speed,
  its load or both as with that poll left out, for five patterns of lean
  polls, and the warning for two lean polls with every poll complete.
  With the throttle still opening, two lean polls half a second into
  power mode give the warning whether the poll a quarter of a second in
  is complete, left out or without its engine speed or load; two lean
  polls a quarter of a second in give none, as the check starts there
  only after half a second. A pause at a poll without engine speed or
  load ends the time of the poll before it. On the code before this
  change (mutations 1 and 2 below), the tests of the note, of the
  narrowband check and of the time in power mode fail for each kind of
  poll.
- Mutations: 9 of 9 caught (the identity, a check of the runner, not
  caught): (1) the time of each row taken from the whole log; (2) the time
  in power mode taken from the whole log, or (3) from the row's own time;
  the polls read chosen (4) by engine speed only or (5) by load only;
  (6) no pause carried across a row not read; (7) a pause not ended at
  the next row read (caught once the test of `standFor` had a row left
  out after a pause); (8) the time of the whole log given to the rows
  read; (9) rows not read given a time of their own.
- Left as it is: (1) The front sensor voltage on a poll without engine
  speed or load is not read, as the documents say of a row with an empty
  field. Two lean polls, the first of them without engine speed or load,
  give no warning where the same polls complete do; and one lean poll
  before such a poll stands for the time of both, which gives the warning
  where that poll, complete, would show the sensor rich again. New line
  23ck. (2) The time since the last movement of throttle or airflow
  (steady running) is still worked out over every row, a throttle
  reading on a poll without engine speed or load included: that reading
  needs neither.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: (1) whether the airflow, boost and ignition analyses lose
  time in the same way: each sums the time a row stands for in the whole
  log over the rows it reads (`maf.go`, `boost.go`, `knock.go`,
  `against.go`). That is being checked, and goes into a line of its own
  with the next commit. (2) The owner's logs were not looked at for such
  polls here: no copy of them is in this session.
- Deeper review: flagged (first tier): it changes every duration of the
  fuelling check, among them those that decide whether a lean warning is
  given and how long a lean mark that holds timing and duty stands for
  (`autotune/fuel.go`; `autotune/types.go`, `standFor`).
- Next for Codex: please replay `5239519` and this commit. Next here: the
  check of the other analyses (above), then 23cc, 23ck, 23cg, 23ch, 19f,
  19g, 19h, 23v and 22d.

**2026-12-08, 10:05 UTC. `5239519` "autotune: a lean reading that cannot be judged against one poll is compared with the leanest command at a poll without the command and without its engine speed or load
(line 23ci)"** (parent `65ff462`).
- Why: line 23ci (found with the tests of line 23cf; in the code of PR 32,
  `193717e`, and since; a P0 with the setting "Count the front oxygen
  sensor below 5000 rpm" on). In a log without the commanded mixture, a
  controller reading that the fuelling check cannot judge against one ECU
  poll is counted under "Wideband reading at a change of operating state"
  or "Wideband reading judged against no ECU poll" where it is more than
  4 % leaner than the command of a poll that is in power mode or does not
  show whether it is. For a poll without the command and without its
  load, or without its engine speed and load, that check had no command to
  compare with (the bound of line 23cf served the verdict only), so a lean
  reading next to such a poll was counted nowhere and held nothing. In the
  tests, a cruise at 2500 rpm and 0.80 g/rev, in closed loop on every
  complete poll, reads lambda 1.10 nine times around a poll without its
  load, or without its engine speed and load: 10 % leaner than anything
  the ECU can have commanded at 2500 rpm. No warning was given. At 50 %
  throttle (the ECU still out of power mode; the boost analysis judges
  duty from 50 %), with "Count the front oxygen sensor below 5000 rpm"
  switched on, timing was given back on the cell of the cruise (row 4,
  column 2 of the spark map) and wastegate duty raised on four cells next
  to those readings. With that setting off (the default), timing and duty
  were held anyway: in a log without the commanded mixture the second set
  of rules holds them. The fuel cells held are the same before and after.
- What changed:
  - `internal/autotune/fuel_observations.go` (`inspect`, `adverse`): the
    command of each poll a reading can belong to is the one the verdict
    uses (`reference`): for a poll without the commanded mixture and
    without its engine speed, its load or both, the leanest the ECU can
    have commanded at what it shows (line 23cf).
  - `docs/user-guide.md` ("Fuelling check"): a poll without its engine
    speed, its load or both places no reading in the fuelling check: the
    two polls a reading lies between, and the polls nearest a reading
    judged against no poll, are polls with both. Such a poll between them
    counts for both warnings as they do, and where it holds no commanded
    mixture, the leanest mixture the ECU can have commanded at what it
    shows takes the place of the command.
  - `internal/autotune/lean_bound_test.go`: two comments corrected (below).
- Tests: `autotune/unjudged_bound_test.go` (new), on the drive of line
  23cd at 2500 rpm and 0.80 g/rev. Nine readings of 1.10 around a poll at
  20 s without its load, or without its engine speed and load, are counted
  under "Wideband reading at a change of operating state". Seven readings
  more than half a second from the polls at 19.75 s and 21 s, with that
  poll between them and the three polls after it left out, are counted
  under "Wideband reading judged against no ECU poll". With that poll
  complete or left out, neither drive gives a warning. On the tune of
  line 23cf (one target of 1.10 at the lowest engine speed and load of
  `pe_initial`), the readings next to a poll without either are not
  counted (1.10 is the leanest target anywhere in the maps), and next to
  one without its load they are (stoichiometric at 2500 rpm at any load).
  At 50 % throttle, with "Count the front oxygen sensor below 5000 rpm"
  on, the cells that the drive raises without the lean readings are held
  for them, for timing and for duty, next to a poll without its load or
  without either, and raised as without them where that poll is complete
  or left out. On the code before this change, the tests of the two
  warnings and of timing and duty fail for both kinds of poll.
- Mutations: 7 of 7 caught (the identity, a check of the runner, not
  caught): the old comparison at the poll's own point; stoichiometric, or
  the whole tune, in place of the bound at what such a poll shows; no
  bound for a poll without engine speed; none for one without its load
  only; a poll that does not show whether it is in power mode left out;
  only the two polls a reading lies between compared, not those between
  them.
- Corrected: the entry of line 23cf and two comments of its tests gave the
  lean target of the tune they use as "1.10 (1.0987 on the map's grid)"
  and "the whole tune (1.0987)". The map holds 1.100, and the program
  reads 1.1; the tests compared with that. What they show does not change:
  against 1.1, 1.10 is not more than 4 % leaner either. The entry is
  corrected in place.
- Left as it is: (1) A poll without its engine speed counts as one at
  400 rpm or more (line 23cg (b)), and without the commanded mixture,
  power mode is worked out only from a poll with both its engine speed
  and its load. With this change both apply to such a poll without the
  command as well: in the second drive, with the poll at 20 s without its
  engine speed only, the readings are counted (and at 50 % throttle,
  timing and duty held), though that poll's load and throttle are below
  both thresholds of power mode at every engine speed. That is on the
  safe side. (2) In the first drive, next to such a poll, the
  readings are judged against the nearer complete poll, in closed loop,
  and nothing is counted: the power mode of a poll without engine speed
  or load and without the command is left out of the comparison of
  states (line 23cg (a)). Where such a poll could be in power mode while
  the polls on either side are not, at a load on the same side of
  1.2 g/rev, a lean reading next to it would hold nothing either; line
  23cg (a) is to settle this, as it decides whether timing and duty may
  be added there.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists; the readings were made
  in tests.
- Deeper review: flagged (first tier): it decides when advance or
  wastegate duty may be added next to a lean reading that cannot be judged
  against one poll (`autotune/fuel_observations.go`, `adverse` and
  `reference`).
- Next for Codex: please replay `65ff462` and this commit. Next here: line
  23cj, then 23cc, 23cg, 23ch, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 09:39 UTC. `65ff462` "autotune, model: a reading next to a poll without engine speed or load is compared with the leanest command at what that poll shows
(line 23cf)"** (parent `6c8bc15`).
- Why: line 23cf (found by the checks of line 23bz; in the code of PR 32,
  `193717e`, and since; a weaker warning). In a log without the commanded
  mixture, a controller reading next to an ECU poll without engine speed,
  without load, or without either was compared with the leanest
  power-mode target anywhere in the tune. Where one target leaner than
  stoichiometric lies at another engine speed and load than the poll's,
  such a reading was not lean against that bound, though it is leaner than
  anything the ECU can have commanded at the poll's load, or at its engine
  speed. In the test, the simulated tune holds one target of 1.10 at the
  lowest engine speed and load of `pe_initial` (corrected with line 23ci),
  and a steady pull at 4000 rpm and 2.19 g/rev reads lambda 1.10 for
  3.1 s. With the poll at 20 s without its engine speed, or without its
  load, "Lean under load, commanded mixture not logged" gave 2.7 s and 85
  readings, not 3.1 s and 100, and 15 readings were counted under
  "Wideband reading at a change of operating state" instead. The same
  cells were held either way: "Fuel changes held under load" counts 16
  before and after, and in a probe the cells of timing and duty held next
  to the lean readings are the same, on that pull and on one with the
  throttle closing. On the second, the reason given for those holds was
  that of a reading that cannot be judged against one poll; it is now that
  of the drive with the poll complete.
- What changed:
  - `internal/model/model.go`: `LeanestCommandedAny` (new) is
    `LeanestCommanded` for a point whose engine speed, load or both are
    not known (a value that is not a finite number stands for any value):
    the leanest the ECU can have commanded at any engine speed at that
    load, at any load at that engine speed, or anywhere in the maps.
    `Table.Highest` (new) gives the largest value `At` gives there: `At`
    interpolates linearly between two breakpoints and holds the last
    one's value beyond it, so the largest lies at a breakpoint of the
    unknown axis. The two share `leanest` (stoichiometric or the leanest
    of the three power-mode maps, whichever is leaner; no value without
    `pe_initial` or where a lookup fails), and `LeanestCommanded` gives
    what it gave.
  - `internal/autotune/fuel_observations.go` (`inspect`): a poll without
    the commanded mixture and without its engine speed, its load or both
    is compared with `LeanestCommandedAny` at what it shows; the bound
    over the whole tune (`global`) is gone. For a poll without either,
    the two are the same.
  - `docs/user-guide.md` and `docs/safety-and-limits.md` ("Fuelling
    check"): which bound a reading without the commanded mixture is
    compared with: the leanest at the engine speed and load of the poll
    it is compared with; for a poll without its engine speed, at its load
    at any engine speed; without its load, at its engine speed at any
    load; without either, anywhere in the maps.
- Tests: `autotune/lean_bound_test.go` (new): the tune described above,
  in which every other target is stoichiometric or richer, and the
  leanest command at the pull's load at any engine speed, and at its
  engine speed at any load, is 1.00. With the poll at 20 s without its
  engine speed, or without its load, the lean finding is that of the
  drive with that poll complete. And the other side: with that poll
  without either, the readings next to it are compared with the whole
  tune (1.10) and counted under "Wideband reading at a change of
  operating state". `partial_poll_lean_time_test.go`: the drive can leave
  out a poll's engine speed only, or its load only. `model/model_test.go`:
  `TestLeanestCommandedAny` (known points; any engine speed at the load
  of the lean target, at another load and between two load breakpoints;
  any load; anywhere; infinities; `LeanestCommanded` takes no unknown
  coordinate; a lean target in `pe_final` or `pe_safe` counts; a tune of
  another calibration, without the maps, gives no value) and
  `TestTableHighest` (a hand-made table, a one-row table, a single value,
  a table holding NaN, one without columns). On the code before this
  change, the first autotune test fails for both kinds of poll; the
  second guards the bound where both are missing.
- Mutations: 15 of 16 caught (on the model tests, and on the tests above
  for the fuelling check): in `Highest`, any engine speed or any load not
  taken, an infinity taken as a value, the lowest in place of the
  highest, a failed lookup passed over, and no lookup giving minus
  infinity; in `leanest`, no stoichiometric floor, no check for
  `pe_initial`, a failed lookup passed over, and `pe_initial` alone (no
  test caught this one at first: the cases of `pe_final` and `pe_safe`
  were written for it); `LeanestCommanded` taking an unknown coordinate
  as any value; in the fuelling check, the bound at the poll's own point
  (none for a poll without engine speed or load), stoichiometric alone,
  such a poll not told apart, and the whole tune for every such poll. Not
  caught: a poll without a bound, as in a tune without `pe_initial`,
  compared with stoichiometric in its place; no tune of the tests lacks
  that map, and the whole autotune suite passes with it.
- Left as it is: two new lines, found with the tests of this line. 23ci:
  a reading that cannot be judged against one poll is still compared with
  no command at a poll without the commanded mixture and without its load
  or engine speed, where it is counted under "Wideband reading at a change
  of operating state" or "Wideband reading judged against no ECU poll": in
  a probe, cruise at 2500 rpm with 9 readings of 1.10 around a poll
  without its load gives no warning. 23cj: the note "Wideband reading
  without the commanded mixture" gives 19.8 s for 20 s of power mode where
  one poll lacks its engine speed, its load or both, and 20.0 s where that
  poll is complete or left out. A poll without its engine speed still
  counts as one at 400 rpm or more (line 23cg (b)).
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists; the readings were made
  in tests. Whether the owner's base maps hold a power-mode target leaner
  than stoichiometric is not known here (they stay unopened); where none
  does, the bound is stoichiometric whatever a poll lacks, and this change
  makes no difference.
- Deeper review: not flagged: the cells held for fuel, timing and duty
  are the same as before in every case tried, and the lookup that
  `LeanestCommanded` now shares with the new bound gives what it gave (its
  mutations caught). It changes which finding names the lean readings next
  to such a poll, and how long the lean stretch is said to last.
- Next for Codex: please replay `6c8bc15` and this commit. Next here: line
  23ci, then 23cj, 23cc, 23cg, 23ch, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 09:12 UTC. `6c8bc15` "autotune, logdata: a reading between two polls that neither is judged by changes nothing for them
(line 23ce)"** (parent `69c2016`).
- Why: line 23ce (found by the tests of line 23bz; in the code of PR 32,
  `193717e`, and since; on the safe side). A controller reading between two
  ECU polls that each have a reading of their own at their moment set the
  polls' own readings aside where its time was an assumption, where two
  readings written with its time differed, or where it was 0 or below. The
  user guide ("Which logs work") says: "Only the readings a row is judged by
  count for this", and "A reading on a row whose time is an assumption that
  is none of these changes nothing for that row." In the tests, the fuelling
  check held the cell ("qualified wideband or logged commanded lambda is
  missing or implausible": +0.00 %, where it is -3.96 % without that
  reading) and left both polls out, as "time of the row assumed, not read
  from the log" or, for the two other kinds, as "implausible reading" (line
  23ce named only the first kind for the fuelling check; the tests found
  the others, and line 23cg (f) had written down the one of two readings
  with one time). The MAF calibration held point 40 (+0.00 %, where it is
  -4.19 %) and left both polls out as "power mode, no second wideband
  reading close by". With "Ignore trims beyond" at 10 % and a long-term
  trim of +8 % at one of the polls, a reading of 0.824 between them, beyond
  that limit against the one and not against the other, left both polls
  out for that reason as well.
- What changed:
  - `internal/logdata/log.go`: `WidebandAlignment` (new) gives what
    `WidebandAligned` gives and, for each row, the readings its evidence
    rests on, as the alignment chose them: the group of the reading at its
    moment or of the nearest one before it, and that of the nearest one
    after it (`shifted`, with `rests`). `RestsOn` says whether a row's
    evidence rests on the readings of one of the controller's instants
    (`WidebandObservations`), told by the time of the instant's first row.
    An analysis still aligns the readings of a log once (line 23be).
  - `internal/autotune/fuel_observations.go` (`inspect`) and `maf.go` (the
    loop over the controller's instants): an instant whose time is an
    assumption, whose readings differ, or which reads 0 or below sets aside
    only the polls whose evidence rests on it. `types.go`: `restsOn` takes
    the rows of an analysis to those of the log.
  - `maf.go`: a reading that says different things against the two polls
    no longer takes the polls' own readings away. It still sizes nothing by
    itself, and the points of both polls are still held ("wideband peak
    between different ECU operating points"). The user guide ("MAF sensor
    calibration"): "Those two readings size the sample whatever else is said
    of them".
  - No document changes: the user guide already says this ("Which logs
    work"; "MAF sensor calibration").
- Tests: `logdata/wideband_rests_test.go` (new): the instants the evidence
  of the first and the last poll rests on, for polls with a reading of
  their own and one between them, polls without one, a delay of 0.125 s,
  two readings with one time between polls with and without readings of
  their own, and readings with one time in the file that a coarse clock
  spread apart; and `WidebandAlignment` aligns once and gives what
  `WidebandAligned` gives. `autotune/readings_between_polls_test.go` (new):
  a pull read 5 % rich (fuel cell [8 11] loses fuel; MAF point 40 loses
  airflow), with a reading between two polls that each have their own:
  provenance 1, provenance I, two readings with one time that differ, and a
  reading of 0. In the fuelling check and in the MAF calibration, the cell
  or point, its hold, and the samples used and left out are those without
  that reading. The MAF case of the long-term trim: the samples of the
  drive without that reading, point 40 held. And the other side: a poll
  without a reading of its own, judged by the reading before or after it
  marked I, is still set aside (fuelling check: left out as "time of the
  row assumed, not read from the log", the cell held; MAF: one sample
  fewer). The same in a log with a poll on every line, as an ECU logger
  writes it with the wideband on one of its inputs: a poll whose own
  reading is marked I sizes nothing. `maf_source_readings_test.go`: the
  plan can write another provenance than 1. On the code before this
  change, the first five autotune tests fail, each in every case; the
  sixth guards the new code.
- Mutations: 15 of 15 caught, on the whole logdata and
  autotune suites: in `RestsOn`, always true, only the reading before,
  only the one after, and a time that need not match exactly; in
  `shifted`, the row's own reading left out, and the row itself, the
  reading before or the one after taken in place of the first row of its
  group; in the fuelling check and in the MAF calibration, every poll next
  to a doubtful reading set aside again, and none; in the MAF calibration,
  a reading that says different things against two polls taking their
  own readings away again; in `restsOn`, the rows of an analysis not taken
  to those of the log, and a log without rows that lack an engine channel
  (no test caught this one at first: the test of a log with a poll on
  every line was written for it).
- Left as it is: a poll whose own reading is marked I, or whose readings
  at one time differ, is still left out of the MAF calibration as "power
  mode, no second wideband reading close by", though a reading lies at its
  moment (new item (c) of line 23ch). `RestsOn` tells an instant by its
  time: the groups of the alignment break at a pause, those of
  `WidebandObservations` at a pause or a restart of the clock, and a
  restart also counts as a pause (`Gap`); a row without a time lies in a
  pause of its own. So no two instants between the same breaks share a
  time; and a reading judged against a poll lies between the same breaks
  as that poll (one judged against no poll, such as one after a pause, is
  dealt with apart: line 23bx). Line 23cg (f) is settled by this change.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists; the readings were made
  in tests.
- Deeper review: flagged (first tier): it decides which polls size a fuel
  or airflow reduction and which a doubtful reading sets aside
  (`logdata/log.go`, `shifted` and `RestsOn`; `autotune/fuel_observations.go`,
  `inspect`; `maf.go`, the loop over the controller's instants).
- Next for Codex: please replay `69c2016` and this commit. If you know a
  log in which two of the controller's instants between the same breaks
  share a time, please send it: `RestsOn` would then take one for the
  other. Next here: line 23cf, then 23cc, 23cg, 23ch, 19f, 19g, 19h, 23v
  and 22d.

**2026-12-08, 08:37 UTC. `69c2016` "autotune: a poll without engine speed or load takes no time out of a lean stretch
(line 23cd)"** (parent `b03230a`).
- Why: line 23cd, a P0 (found by the tests of line 23bz; in the code of PR
  32, `193717e`, and since). In a log without the commanded mixture, a
  controller reading that could belong to an ECU poll whose engine speed and
  load fields are empty was marked as a reading that says two things, and
  counted no time in a lean stretch. Safety and limits ("What the analyses
  assume") says that "a row with an empty field is left out by the analysis
  that needs that field, and how long something lasted is then judged from
  the rows that are left". In the tests, a lean stretch of 3.1 s in steady
  running was reported as 2.7 s, and one of half a second while the throttle
  moved brought no warning, where the same stretch with that poll complete,
  or without it, brings "Lean under load, commanded mixture not logged" for
  0.5 s. With the setting "Count the front oxygen sensor below 5000 rpm" on,
  the front oxygen sensor reading rich on boost and no knock read, timing
  was then given back (+1.0° on one cell of the spark map) and wastegate
  duty raised (+2.7 to +3.0 % on three cells of the wastegate map) where
  that stretch holds them with the poll complete.
- What changed: `internal/autotune/fuel_observations.go` (`inspect`): the
  mark is taken out. A reading next to such a poll is judged as before, and
  its time now counts in the stretch as that of any other reading. Readings
  that differ at one time still count no time of their own, as the user
  guide says. No document changes: the user guide ("Fuelling check": "Where
  lean controller readings follow one another with measured times, the
  report gives how long they lasted") and safety and limits already say so.
- Tests: `autotune/partial_poll_lean_time_test.go` (new): a merged log, the
  controller read 32 times a second and the ECU 4 times, without the
  commanded mixture. A steady pull with 100 lean readings (3.1 s): the same
  lean finding with the poll at 20 s complete, left out, or without engine
  speed and load. A pull while the throttle closes at 20 % a second, with 16
  lean readings (half a second): the same warning for all three, and none
  for 15. With the front oxygen sensor set to count below 5000 rpm, the same
  pull for timing and for wastegate duty: 16 lean readings hold the same
  cells for all three, and 15 hold none. On the code before this change, the
  case without engine speed and load fails in each of the four tests (2.7 s;
  no warning; timing given back; duty raised).
- Mutations, on the four tests: 3 of 3 caught (the mark put back; such a
  poll ending a lean stretch; a reading next to such a poll taken as one
  whose time is an assumption).
- Left as it is: next to such a poll a reading is still compared with the
  leanest target of the whole tune (line 23cf), and such a poll counts as
  one at 400 rpm or more (line 23cg (b)).
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists; the readings were made in
  tests.
- Deeper review: flagged (first tier): it decides how long a lean stretch
  lasted, and with it whether a lean warning is given and whether timing and
  duty are held next to the stretch (`autotune/fuel_observations.go`,
  `inspect`).
- Next for Codex: this takes out the mark your PR 32 put on such readings
  ("the instantaneous global bound cannot establish local dwell"); if you
  had a case in mind for it, please send it. Next here: line 23ce, then
  23cf, 23cc, 23cg, 23ch, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 08:30 UTC. `b03230a` "autotune, logdata: tests for the mutations of PR 32's use of the controller's readings that no test caught
(line 23bz)"** (parent `c2d22af`).
- Why: line 23bz. The whole mutation run on the code of PR 32 (`193717e`,
  line 23bv): 140 mutations of how the fuelling check and the MAF
  calibration use the controller's readings (readings between polls and
  their verdict against each poll, the holds, lean stretches and their time,
  the change of operating state) and of the time markers of a copied log. 49
  of them were caught by no test.
- What changed: tests only, in five new files, written against the user
  guide and safety and limits; each of four groups was written by one writer
  and checked by a second, who ran every mutation again:
  - `autotune/source_row_flags_test.go` (7 tests): a reading beyond the
    outlier limit against the nearer poll, one that says different things
    against two commands, one lean only against the farther poll, a lean
    stretch between polls, a very lean reading between polls, two readings
    that differ at a poll's moment, and a poll read only by a reading whose
    time is uncertain.
  - `autotune/source_operating_state_test.go` (4): a reading between polls
    in different engine states, a lean count that ends at a change of engine
    state, a reading beside a row without engine speed, and one with a
    command to judge it by at only one of its polls.
  - `autotune/source_adverse_edge_test.go` (7): a lean reading next to a
    poll that cannot show power mode, the leanest reading quoted at a change
    of state, a lean tip-in before the first poll in power mode, a cranking
    poll, the fuel cut after boost without a logged command, closed loop
    under load, and a slow controller's reading on the last poll of power
    mode.
  - `logdata/clock_marker_trust_test.go` (3): a time heading with two units,
    an unknown time unit, and a copy of an estimated log without its file
    bytes.
  - `autotune/maf_source_readings_test.go` (11), in the MAF calibration: a
    very lean reading on a poll beyond the end of the MAF scale, and one
    between two polls; the polls beside a reading beyond **Ignore trims
    beyond**; a poll that shares its time with a reading whose time is an
    assumption; a lean reading between polls on two points of the curve; a
    lean stretch on a burst of power mode whose polls all lie in its first
    or last 0.3 s (the airflow kept, and the count); a lean stretch at the
    end of the log; a reading beyond **Ignore trims beyond** against one
    poll only; a lean reading whose time is an assumption, in the note on
    unknown durations; and an isolated lean reading that holds one point of
    two.
- Results, on the code of this commit (four mutations moved to where the
  code they change now is): 46 of the 49 caught, each group's mutations
  against its own tests (the baselines pass). Not caught: `t02` (`types.go`:
  a duration of 0 written as "less than 0.1"), which changes nothing the
  program shows, as no caller passes a duration of 0
  (`fuel_observations.go`, `when`); `o01`, the mark of line 23cd taken out,
  which is that line's fix; and `m05` (`maf.go`: a reading between two polls
  judged against the nearer one also where only one of them has a command or
  a bound to judge it by), which is line 23cg (d).
- What the tests found, as new lines: 23cd (P0: a poll without engine speed
  or load in a log without the commanded mixture shortens a lean stretch, so
  that a half-second stretch while the throttle moves brings no warning, and
  with the front oxygen sensor set to count below 5000 rpm, the timing and
  duty that stretch holds are given back), 23ce (a reading between two polls
  that neither is judged by changes what they are judged by, on the safe
  side), 23cf (the lean bound next to a row without engine speed is the
  leanest target of the whole tune, a weaker warning) and 23cg (seven things
  the code does that the documents do not say); the second look at the MAF
  tests found 23ch (a point kept from losing airflow without a word where
  readings between polls break a lean stretch, and a hold that gives an
  untrue reason; the airflow is kept either way). The five lines add 13
  points.
- Also found: the three tests of the time markers reach code that no screen
  of the program uses today: logs are written in this form only for the live
  recordings, which never have estimated times, and a log with estimated
  times cannot have its wideband confirmed. They would matter for an export
  or a merge.
- Checks: gofmt and vet clean; the whole suite clean (11 packages). The
  cases of line 23ch were run again on the code of this commit.
- Not checked: no wideband log of this car exists; the readings were made in
  tests.
- Deeper review: not flagged: tests only. Line 23cd, which they found, is a
  P0 and comes next.
- Next for Codex: line 23cd is in the code of your PR 32: a reading that can
  belong to a poll without engine speed or load is marked as a reading that
  says two things (`fuel_observations.go`, "the instantaneous global bound
  cannot establish local dwell") and counts no time. Removing that mark
  makes the tests of the line pass, and no other test of the autotune
  package fails; if you had a case in mind for it, please say. Next here:
  line 23cd, then 23ce, 23cf, 23cc, 23cg, 23ch, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 07:35 UTC. `c2d22af` "logdata: a log merged by time that begins with rows of the wideband controller is read
(line 23ca)"** (parent `52d9faa`).
- Why: line 23ca (found while writing the tests of line 23bx; in the code
  before it as well). The user guide ("Rows of a second source") says a
  wideband controller's log merged into the ECU's by time is read, the
  wideband's rows holding nothing else. The heading was taken only above
  a row with a number or a clock time in at least half of its fields,
  empty fields counting against it, and a line under the heading with
  fewer was taken for a row of units. Where the file began with two or
  more rows that held only the time and the controller's reading, the
  heading was not found above them: a row of the controller's was taken
  for the heading, and the file was read with no time column and none of
  its columns recognised. Where it began with one, that row was dropped as
  a row of units, with a warning that said only that it was not read as
  one.
- What changed: `internal/logdata/csv.go`: a row of readings (`dataRow`)
  is one with a number or a clock time in at least half of its fields, as
  before, or one whose filled fields all hold a number or a clock time, at
  least two of them, each under a named column of the heading
  (`readingsRow`); a field that holds only `N/A` or the like counts as
  empty. The heading is found above such a row, and one directly under
  the heading is read as a row, not taken for a row of units. A line
  under the heading that is neither is set aside as before, and its
  warning now says that it was set aside. User guide: "Rows of a second
  source" and "A row of units" say so; "Rows of a second source" also
  says when a line above the heading is taken for the heading instead,
  and asks for such a line to be deleted before the file is opened.
- Left as it is: a row that holds only its time, directly under the
  heading, is still set aside: one number makes no row of readings, so
  that a title above the heading that names the first column is not taken
  for the heading of such a row. New line 23cc (in the code before this
  change as well): a line above the heading with as many fields, such as
  a title followed by a delimiter for each column, is taken for the
  heading where a row with a number or a clock time in at least half of
  its fields lies within two lines of it. Since this change, it is taken
  as well where a row of readings of one source lies there whose readings
  all sit under filled fields of that line, as under a line of group
  names over the columns; a title that leaves the field over one of the
  readings empty is not. Files read worse than before in one case: a
  line above the heading that names the columns of the time and of the
  controller's reading, such as a line of group names, then the heading,
  one row of the controller's and a row of the ECU's. Such a file lost
  the controller's row before; it is now read with the columns named from
  the line above the heading (for a line of group names, none of them is
  recognised, and the notes say so). Line 23cc is to find the heading
  under such a line.
- Tests: `logdata/rows_of_a_second_source_test.go` (new): a merged log of
  12 rows 1/32 s apart, the ECU polled on every fourth from row 0, 1, 2 or
  3; with three rows of the controller's first, also with a delimiter at
  the end of every line, with the time as a clock time, with `N/A` in
  each field without a reading, and under a heading without units over a
  row of units; and with one row of the controller's first under a title
  with as many fields as the heading. Each reads all 12 rows at their
  times, engine speed on the ECU's rows and the controller's reading on
  its own, with the notes of the same log polled from its first row (for
  the last, without the title: line 23cc). A title above a first row that
  holds only its time is not taken for the heading; that row is set
  aside, and the warning says so. On the code before this change, every
  case but the first fails (11, 10 or 9 rows; with two or more rows of the
  controller's first, no time column and no channel recognised), and the
  warning of the last test does not say that the line was set aside.
- Mutations, on the whole logdata package: 9 of 9 caught (the heading
  check as before; the units check as before; no named-column guard; one
  reading enough; three needed; `N/A` not taken as empty; no clock times;
  empty fields not skipped; a row of readings by the new rule only, which
  older tests of the time column catch).
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no merged log of this car exists yet; the files were made
  in tests.
- Deeper review: not flagged: it changes which lines of a file are read
  as rows and which line is taken for the heading, not what an analysis
  does with the rows; a row it now reads holds only numbers and clock
  times under named columns, and the files it reads worse than before
  (see "Left as it is") have their columns named from the line above the
  heading.
- Next for Codex: please try your merged logs on this commit, including
  any that begin with the controller's rows. Next here: line 23bz, then
  23cc, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 07:19 UTC. `52d9faa` "autotune: a lean reading between two polls keeps holding the MAF points where the long-term
trim hides the polls' own (line 23bw)"** (parent `02d971e`).
- Why: line 23bw (SAFE-1 of the review of PR 32, in the code before it as
  well). In the MAF calibration, a lean controller reading between two
  polls stopped holding the points of a poll whose own reading was more
  than 4 % lean once the long-term trim was taken out. With a positive
  long-term trim, a poll near its command reads that way: in the tests,
  polls on their command with a trim of +5 %, 1.25 % rich with +5.5 % and
  5 % rich with +10 %. The MAF points of the polls lost 3.1 to 6.2 % of
  their airflow next to a controller reading 7.5 to 12.5 % lean; the
  fuelling check held the cell.
- What changed: `internal/autotune/maf.go`: a poll's own reading takes the
  place of the lean reading between two polls only where it holds the
  point by itself, judged as the row's own hold judges it: as logged,
  against the logged command (`protect.adverse`). A reading lean only once
  the long-term trim is taken out no longer does. No document changes:
  safety and limits already says that such a reading "can hold a reduction
  even where neither poll holds that reading".
- Tests: `autotune/trim_lean_between_polls_test.go` (new): a reading 12.5 %
  or 7.5 % lean between two polls on their command with a trim of +5 %,
  one between polls 1.25 % rich with a trim of +5.5 %, one between polls
  5 % rich with a trim of +10 %, one without a trim, and one where the
  polls themselves read 5 % lean (which hold the point by their own
  readings); each holds the MAF point of the polls. The merged pull of
  `no_poll_reading_test.go` can now carry a long-term trim in power mode.
  On the code before this change, the first four lose airflow (6.2 % in
  the first three, 3.1 % in the fourth).
- Mutations, on the whole autotune package: 3 of 3 caught (the condition
  as before, with the trim taken out, by the first four cases; a
  poll's own reading always set aside, by the case where the polls read
  5 % lean, whose point must be held by their own readings; never set
  aside where the reading between the polls says the same against both,
  by two older tests of readings between polls).
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists; the readings were made
  in tests.
- Deeper review: flagged (first tier): it decides when airflow may be
  taken out of the MAF curve next to a lean reading (`autotune/maf.go`:
  the condition under which a poll's own reading takes the place of a
  reading between two polls).
- Next for Codex: please replay your PR 32 cases on this commit for the
  MAF results. Next here: line 23bz, then 23ca, then 19f, 19g, 19h, 23v
  and 22d.

**2026-12-08, 07:12 UTC. `02d971e` "autotune: a lean reading between two ECU polls, or one the fuelling check cannot judge
against one poll, holds timing and duty at the place of each poll it can belong to (lines 23by, 23cb)"**
(parent `8a57aa6`).
- Why: line 23by (SAFE-3 of the review of PR 32; PR 32 fixed half of it).
  A lean wideband reading between two polls was placed, for the rules that
  hold more timing and more wastegate duty, at the poll it was judged
  against only. Which of the two the engine was nearer at its moment is
  not known: in a ramp at 800 rpm a second, the engine speed row that only
  the other poll touches still got 2.70 % more wastegate duty next to a
  reading 12.5 % lean. Line 23cb (finding 1 of the independent review of
  line 23bx; in the code before it as well): a lean reading that the
  fuelling check counts but cannot judge against one poll, under
  "Wideband reading at a change of operating state" or "Wideband reading
  judged against no ECU poll", held the fuel cells of its polls, but no
  timing or wastegate duty at all.
- What changed: `internal/autotune/against.go`: a lean mark carries, after
  the place of its row, the other places the engine can have been at its
  moment (engine speed, load, throttle). On the wastegate duty map it
  holds every cell of the engine speed rows each of them has a share in
  (`onDuty`); on the spark maps its time is shared out equally among the
  places that hold an engine speed and a load, and at each among the
  cells that place has a share in (`onCells`). A lean mark can now be one
  without a figure (`unjudged`): how lean the reading was and for how long
  are not known, so a held change that quotes it says "the mixture read
  more than 4 % leaner than the command of a poll nearest it, and cannot
  be judged against one poll" and counts no time for it; of two lean
  readings on one cell, one with a figure is quoted first.
  `fuel_observations.go`: the mark of a lean reading between two polls
  names the place of the other poll and of each row between the two; a
  reading counted under either of the two warnings above now gives a mark
  too, with the places of each poll nearest it and of each row between
  them. User guide (the holds of timing and duty) and safety and limits
  say so.
- Left as it is: where the two polls are more than one breakpoint apart,
  the breakpoints between them that neither poll has a share in are not
  held, as for any two rows of a log. Checked and left: the poll a reading
  is judged against always holds an engine speed and a load, as the
  fuelling check pairs readings only with such polls, so no mark's own
  place lacks one.
- Tests: `autotune/between_polls_hold_test.go` (new): a minute at 4000 rpm
  and full throttle on boost, then a minute at 4800 rpm, both asked to gain
  duty; and a minute on spark cell [9 9], then one on [5 12], both asked to
  get timing back. Line 23by: a lean reading on the last poll before the
  change, a tick after it, a tick before the first poll after it, on that
  poll, and two in a row between the two: each holds the duty and the
  timing of each poll it can belong to, quoting its log and time; two in a
  row show 2/32 s on the duty rows and 1/32 s on each spark cell. Line
  23cb, on the same two drives: a reading 1.25 s from both polls around it
  where the ECU stalls for 2.4 s at the change, the same with the wideband
  0.25 s behind the engine, one after the last poll before a pause at the
  change, one before the first poll after it, and one between the polls
  that is lean against the first place's 0.80 only, the second commanding
  0.88. Each holds the duty and the timing of both places, quoting its log
  and its time on the engine's clock, without a duration; each has a
  control without the lean reading, in which both places change. Of two
  lean readings two ticks apart before the change, the first 12.5 % lean
  against its poll and the second one that cannot be judged against one
  poll, 4000 rpm quotes the first and 4800 rpm, held by the second only,
  quotes the second. On the
  code before this change, 4800 rpm gains 2.70 % duty and cell [5 12]
  gets timing back next to a lean reading between two polls; with line
  23by but not 23cb, every 23cb case with a lean reading fails (2.70 %
  more duty at both engine speeds, 1.00° of timing back on both cells),
  and every control passes.
- Mutations, on the whole autotune package: line 23by, 8 of 8 caught (no
  other places named; the own place named again; duty, and timing, held
  at the own place only; the time on the cells not shared out; `places`
  without the other places; the upper or the lower engine speed row of a
  place not held, the upper one caught only by the random drives of the
  promise test, as these tests put each place on a breakpoint). Line
  23cb, 8 of 9 caught (no mark for a reading judged against no poll, or
  for one at a change of operating state; the other polls not held; the
  reason given as a measured figure; no early return where no marks are
  collected, caught by an older fuel test; the time without the
  wideband's delay taken off; the mark not lean; the mark given a figure
  of 50 %, caught by the new quote test and two older ones). The mark
  given a figure of 4 % is not caught and cannot be: a lean mark with a
  figure is always more than 4 % lean, so it is still quoted first.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists; the readings were made
  in tests.
- Deeper review: flagged (first tier): it decides when advance or
  wastegate duty may be added next to a lean reading (`autotune/against.go`:
  `places`, `onDuty`, `onCells`, `what`; `fuel_observations.go`: the two
  marks and `unjudged`).
- Next for Codex: please replay your PR 32 cases on this commit for the
  timing and boost results, and those of line 23bx: a lean reading judged
  against no poll, or at a change of operating state, now holds timing
  and duty as well. Next here: line 23bw, then 23bz, then 23ca.

**2026-12-08, 06:42 UTC. `8a57aa6` "autotune, logdata: a lean wideband reading judged against no ECU poll holds the polls
on either side of it and is reported (line 23bx)"** (parent `193717e`).
- Why: line 23bx (SAFE-2 of the review of PR 32, in the code before it as
  well). A verified controller reading that lay, after the wideband's
  delay, after the last ECU poll before a pause or the end of the log,
  before the first poll of the log or after a pause, more than half a
  second from both polls around it, or in a part of the log without a
  poll, was judged against no poll and dropped. A wideband that read
  12.5 % lean through a two-second break in the ECU link, or after the ECU
  log stopped, held nothing, and fuel and airflow were taken out of the
  cell and point on both sides of the break (4.0 and 6.2 %) without a
  finding.
- What changed: `internal/logdata/wideband_observations.go`: such a
  reading is kept and marked `Outside`, with a segment of its own. Its
  `FirstRow` and `LastRow` are the last poll before it and the first one
  after it, also where a pause or a restart of the clock lies between
  them; at the start or the end of the log, the one there is. `Row` is
  the nearer of two polls of its stretch, the one poll of its stretch next
  to it, or, in a stretch without a poll, the poll before it where there
  is one. Only a reading with no poll on either side is still dropped. Its
  time is an assumption where that of one of those polls is, or where the
  clock of the log is not verified; readings at one time that disagree
  conflict, as elsewhere. `internal/autotune/fuel_observations.go`,
  `fuel.go`: such a reading sizes nothing by itself. Where it is more than
  4 % leaner than the command of one of its polls at 400 rpm or more that
  is in power mode, or does not show whether it is, the cells of those
  polls get the hold "controller reading judged against no ECU poll", the
  samples of those polls size nothing, in closed loop as in power mode,
  and are counted under that reason, and a warning, "Wideband reading
  judged against no ECU poll", counts the readings and quotes the leanest.
  `internal/autotune/maf.go`: the same for the points of the MAF curve,
  against polls the log shows in power mode at 400 rpm or more, also where
  the reading is beyond **Ignore trims beyond**; the warning where **Use
  wideband data in power mode** is switched on. `internal/autotune/types.go`:
  the title, the list of places and the hold, shared by both analyses.
  User guide (MAF sensor calibration, fuelling check) and safety and
  limits: which readings are judged against no poll, which polls are
  nearest them, what a lean one holds, and that such a reading can still
  be one of the two readings around a poll's moment from which that poll
  is sized.
- Found by this change's mutations, and changed before the commit (a
  mutation of the MAF calibration that no longer left out polls in the
  first and last 0.3 s of power mode was not caught): such a reading was
  left out where it was lean only against polls in those 0.3 s, as a
  reading between two polls is. With the ECU polled only at the very start
  and the very end of a pull, a reading 12.5 % lean half-way held nothing
  and gave no warning. The 0.3 s rule is there for a wideband that lags
  behind the start or end of power mode; what the engine did at the moment
  of a reading judged against no poll is not known, so a lean one is no
  longer put down to that lag. The MAF calibration now also counts the
  sample of such a poll under the hold's reason, where it gave "power
  mode, no second wideband reading close by".
- Found by an independent review of this change before the commit (five
  findings, all reproduced; four are changed here, and the fifth, lean
  readings that the fuelling check counts but cannot judge against one
  poll and that hold no timing or wastegate duty, is the new line 23cb,
  which comes with line 23by, as it changes the same marks):
  1. A lost link. This program's recorder writes the mark of a lost link
     on the first row after the break, so the readings taken while the
     link was down lie before the pause, after the last poll before the
     break, and were judged against that poll only. With that poll in
     closed-loop cruise and the first poll after the break in a pull at
     0.80 commanded, readings 12.5 % lean through the break held nothing,
     and 4.0 % fuel and 6.2 % airflow came out of the cell and point of
     the poll after the break. The polls nearest such a reading are now
     the last poll before it and the first one after it, across a pause
     as well. This holds more than before, never less.
  2. Closed loop. The closed-loop sample of a poll nearest such a lean
     reading still sized, where the documents say those polls size
     nothing; both analyses now leave it out and count it under the
     hold's reason.
  3. Wording. The fuelling check's warning named the command of "a poll
     nearest it in power mode", where the check also counts polls at
     400 rpm or more that the log does not show in or out of power mode;
     and the list of places named no reading before the first poll of the
     log, which no pause precedes, though such readings were counted.
     Both warnings now say so.
  4. The documents said such a reading "sizes nothing"; yet a reading
     next to a poll's moment is one of the two readings from which that
     poll is sized, as any reading there is (a rich one changed the
     evidence of the poll beside it). The documents now say it sizes
     nothing by itself and can still be one of those two readings, and a
     test keeps that.
- Tests: `autotune/no_poll_reading_test.go` (new): the six places such a
  reading can lie, each holding the cell and the point and giving the
  warning in both analyses; three readings that change nothing (rich, lean
  against closed loop, lean against a poll below 400 rpm); polls at the
  start and end of power mode; the sample of the poll nearest a lean one
  left out; a reading 31 % lean counted by this warning only, and not as a
  reading that "read very lean in power mode". For the review: a lean
  reading on either side of a pause holds the cell and point of the poll
  across it, also readings taken while the link was down, with the mark on
  the first row after the break; the closed-loop poll nearest such
  readings sizes nothing; the warning where the log does not show whether
  a poll is in power mode, and its list of places with readings before the
  first poll of the log; a rich reading judged against no poll as one of
  the two around a poll's moment. `logdata/no_poll_observations_test.go`
  (new): stretches without a poll, between pauses and restarts of the
  clock; times that are assumptions; readings at one time that disagree;
  the poll named for a reading far from both polls, and the last poll of a
  stretch that comes after its last reading; the polls on either side of a
  pause or a restart of the clock. `logdata/wideband_observations_test.go`:
  the three readings it expected to be dropped are now kept, judged
  against no poll, one of them with the poll after the pause as well.
  On the code before this change (with the new field and the three names
  the analyses share added, so that the tests build), every new test of a
  reading that holds or is kept fails; the three readings that change
  nothing pass there, as they should, and so does the test of the two
  readings around a poll's moment, which keeps what the code did before.
- Mutations: of the 34 mutations of the first version of this change, run on its
  own tests, 23 were caught; one did not build. Of the other 11, run on
  the whole package (the one that did not build rewritten so that it
  builds), 1 was caught and 10 were not: in the log reader, a conflict at
  one time, an unverified clock, a first poll whose time is an
  assumption, the poll named for a reading nearer the later poll, and the
  last poll of a stretch after its last reading; in the analyses, a poll
  below 400 rpm, the fuelling check's sample of the nearest poll, the
  first and last 0.3 s of power mode (above), the MAF sample of the
  nearest poll, and a very lean reading also judged against the poll. The
  tests named above were added for them. Of the 48 mutations of the
  change as committed (7 of them of the changes the review led to), run
  on the whole package, all were caught but two: one did not build, and
  is caught rewritten so that it builds; the other leaves in place the
  MAF calibration's own wideband value of a poll nearest such a lean
  reading. The poll is held and sizes nothing either way: on the 17 logs
  of these tests, both analyses gave the same result both ways, down to
  every hold, warning and count, so the line was kept.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists (all of the owner's
  logs are narrowband), so the readings were made in tests, the lost link
  from what this program's recorder writes. A break in the ECU link while
  the AEM 30-0310 keeps logging is what this change is for; how the AEM on
  the second serial port (line 19e) and a lost ECU link appear in one
  recording is untried.
- Also found while writing the tests (in the code before this change as
  well, now line 23ca): a log merged by time whose first data rows hold
  only the controller's reading is not read, or loses its first row. The
  start-of-log test above therefore takes the ECU's values of its first
  ticks out of the log once it is read.
- Deeper review: flagged (first tier): it decides which lean readings hold
  fuel and airflow reductions where the log has no ECU poll to judge them
  by (`logdata/wideband_observations.go`: `outside`, the stretch without a
  poll and the readings next to a pause; `autotune/fuel_observations.go`:
  `adverse`; `fuel.go`: the closed-loop branch; `maf.go`: the loop over
  the controller's readings and the closed-loop branch).
- Next for Codex: please replay your PR 32 cases on this commit as well;
  readings that `193717e` dropped are now judged against no poll, and the
  polls nearest them lie on either side of a pause. Next here: line 23by
  with the new line 23cb, then 23bw, then 23bz, whose tests are still
  being written, then the new line 23ca. Next after them: 19f, 19g, 19h,
  23v and 22d.

**2026-12-08, 03:10 UTC. `193717e` "autotune, logdata: each reading of a verified wideband counts at its own time,
also between two ECU polls (Codex's PR 32, line 23bv)"** (parent `84e9be7`).
- Why: line 23bv, Codex's PR 32 in the companion repository ("Preserve
  measured wideband peaks between ECU polls and across CSV copies", made on
  `9ee9e6e`, opened at 00:53 UTC). The fuelling check and the MAF
  calibration judged a verified wideband only by the readings around the
  moment of each ECU row, so the other readings between two polls counted
  for nothing (line 23bn), and how long separate lean readings lasted
  followed how often the ECU was read (line 23bt: 1.0 s at 4 rows a
  second, 0.5 s at 8, for the same four readings).
- Codex's part, taken with the changes below:
  `internal/logdata/wideband_observations.go` (new) gives each time the
  controller recorded once, with the ECU rows it can belong to (the rows at
  its moment after the delay, or the two around it where they are not both
  more than half a second away), whether a time involved is an assumption,
  and whether readings of that time disagree.
  `internal/autotune/source_lean_time.go` (new) counts how long lean
  readings lasted by the controller's times: 16 readings at 8 Hz are 2 s,
  one reading alone has no measured duration, and a run ends at a reading
  that is not lean, a pause, a time that is an assumption, a change of
  state between two rows, or more than half a second after the last lean
  reading. `internal/autotune/fuel_observations.go` (new), `fuel.go` and
  `maf.go`: a reading is judged against the nearest row where every row it
  can belong to agrees about it; otherwise it sizes nothing, and where it
  can be lean it holds the cells or points of all those rows and is
  counted in a warning of its own ("Wideband reading at a change of
  operating state"; "Wideband peak between different ECU operating
  conditions"). A controller whose readings lie half a second or more
  apart cannot show that a lean moment was short, so such a reading in a
  transient counts as one in steady running.
  `internal/logdata/csv.go` and `log.go`: an `I` in the `Row time
  provenance` column marks a row whose time was placed between two written
  ones, and a header line `# gc8tune source clock: row estimates` says
  that the estimated times are those of the marked rows; the writer writes
  both.
- Changed here, after a review of the PR by three reviewers (safety, log
  import, documents). Each finding on safety and on the log import was
  checked again by an agent asked to refute it; those on the documents
  were checked here against the code:
  1. SAFE-4. A different logged command between two rows counted as a
     change of the engine's state in the fuelling check, and kept a
     reading from being judged in the MAF calibration. In a pull the
     power-mode target steps on nearly every poll, so every reading became
     a run of its own: a pull 12 % lean for 1.5 s gave no lean finding in
     the fuelling check and no lean mark for the timing and duty holds,
     where the code before the PR gave "For 1.5 s" as a serious finding. A
     command no longer counts by itself: a reading is judged against the
     nearer row where the rows are in the same state and the reading says
     the same against the command of each, whether there is one and
     whether the reading is more than 4 % leaner.
  2. SAFE-5. With a lagging wideband, the last closed-loop reading lies
     between the last closed-loop poll and the first power-mode one, and
     it was held against both: a clean pull lost its reductions, with a
     warning that quoted lambda 1.00. A reading lean only against rows in
     the first or last 0.3 s of power mode is now left out, as a short
     lean moment there was before the PR.
  3. SAFE-6. Two readings 1/64 s apart were given as "For 0.0 s"; a
     measured duration under 0.05 s is now "less than 0.1 s".
  4. SAFE-7. Sixteen lean readings in a row whose times are assumptions
     were named an "Isolated wideband reading" in the MAF result, without
     a count. That note now counts each reading once, says how many have a
     time that is an assumption, and has a title of its own where there is
     more than one reading or its time is an assumption.
  5. F1 and F2 (log import). The reader refused a whole file for a
     `# gc8tune source clock:` line it did not know, and for the
     row-estimates line without its companions; such lines are now
     comments, and a note says where the row-estimates line was not used.
     A copy of a log whose clock moved in coarse steps lost that: the
     writer now adds a line `# gc8tune source clock: coarse steps`, and the
     reader takes the whole clock as unverified where that line is there
     and the times no longer show the steps; a copy of a log none of whose
     times was read gets no row-estimates line. A third finding (F3) did not hold up, and its change was taken
     out again.
  6. DOC-4. A reading lean against both commands, but beyond the 30 %
     limit (fuel) or the outlier limit (MAF) against one of them only, was
     judged against neither: lambda 1.12 between commands of 0.80 and 0.95
     gave a plain warning, not a serious finding. Such a reading is now
     judged against the nearer row; where it is lean against neither, the
     MAF outlier limit still has to agree.
  7. Documents (DOC-1 to DOC-7, and three small points). User guide: the
     lines that begin with `#` and still mean something; rows that share a
     time, and a verified wideband; the `I` and the two header lines; which
     logs can have a wideband verified; in the MAF sensor calibration and
     the fuelling check, what an ECU poll is, when a reading between two is
     judged against the nearer one and what happens otherwise, and which
     readings are judged against no poll; the two paragraphs on controller
     times moved after the list of the fuelling check and put in the words
     of the rest. Safety and limits: the same, and that this version writes
     no copy of an imported log.
- Found by the same review in the code before the PR as well, and left for
  lines of their own: 23bw (SAFE-1: with a long-term trim of +3 to +6 %, a
  lean reading between two polls does not hold the MAF points; the
  fuelling check holds the cell), 23bx (SAFE-2: a reading after the last
  ECU row before a pause, or before the first one after it, is judged
  against no row; the documents now say so) and 23by (SAFE-3: the lean
  mark for the timing and duty holds carries the operating point of the
  nearer row only). Kept as the PR has it: one verified reading more than
  4 % lean under load in steady running is a serious finding, as one in
  steady running was before.
- Tests: Codex's (new: `logdata/wideband_observations_test.go`,
  `autotune/source_lean_time_test.go`, `source_observation_test.go`,
  `offgrid_reduction_test.go`; extended: `shared_time_test.go`,
  `zero_beside_lean_test.go`, `logdata/normalized_clock_test.go`). Added
  here: `autotune/power_mode_commands_test.go` (5, one each for SAFE-4 to
  SAFE-7 and DOC-4), `logdata/normalized_scope_test.go` (F2),
  `normalized_clock_test.go` rewritten where it expected a refusal (F1),
  `autotune/slow_controller_test.go` (the slow controller, which no test
  reached), and checks in `offgrid_reduction_test.go` of the titles,
  reading, time and count of the readings at a change of state. On the PR
  as Codex wrote it, the five tests of `power_mode_commands_test.go` and
  both logdata tests fail (the logdata tests build there once the name of
  the new header line is given); the slow-controller test and the added
  checks pass there, as they test the PR's own behaviour.
- Mutations: a first run, on this change set before item 6, caught 20 of
  the first 39 it reached; it was stopped there, to be run on this
  commit's code instead. Not caught were 19, nearly all of them parts of
  the fuelling check that take holds and exclusions from the controller's
  readings: a reading that disagrees with itself, one whose time is an
  assumption, one beyond 30 %, a lean run of half a second, a reading at a
  change of state; and the skipping of closed loop, the first row of a
  reading, the bound from the power-mode targets where no command is
  logged, how runs are split, the leanest reading at a change of state,
  and a slow controller at the edges of power mode. Why each one survives
  is not worked out yet; one likely reason is that in the tests the
  readings on the ECU's own rows hold the same cells. Line 23bz (new) is
  the whole run on this commit's code and a test for each that is still
  not caught.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no wideband log of this car exists (all of the owner's logs
  are narrowband); the AEM 30-0310's delay is not measured; a wideband on
  the second serial port (line 19e) is untried. The reviewers' cases were
  made in tests.
- Deeper review: flagged (first tier): it decides which lean readings of a
  verified wideband hold fuel and airflow reductions and which are left
  out (`autotune/fuel_observations.go`, `maf.go`: the loop over the
  controller's readings and the note on readings of unknown duration;
  `source_lean_time.go`; `logdata/wideband_observations.go`; `csv.go`:
  the header lines), and many of its parts are not yet caught by a test
  (line 23bz).
- Next for Codex: please replay your PR 32 cases on this commit; the
  behaviour changes are items 1, 2 and 6 above. Lines 23bw, 23bx, 23by and
  23bz are open; this side takes 23bz first, then 23bx, 23bw and 23by,
  unless you take one (say which on issue 1). Next here after them: 19f,
  19g, 19h, 23v and 22d.

**2026-12-08, 01:48 UTC. `84e9be7` "logdata, server, page: a saved drive says why it ended and how many readings
failed after its last row (Codex's comment on issue 7, line 23am)"** (parent `861f74d`).
- Why: line 23am, Codex's comment on issue 7 (14:30 UTC of 2026-12-07).
  After a port that failed for good, a saved drive could not be told from
  one stopped by hand, in its details or in the history, and nothing said
  how many readings had failed after its last row.
- What changed: `internal/logdata/drive_end.go` (new) is the last line of a
  recording: `# gc8tune drive ended:` and one JSON object (why, what the
  link ended with, the readings that failed after the last row, a failed
  write), in one form only, at most 8 KiB with its line end. A detail or a
  failed write too long for it is cut at a character and marked "…"; bytes
  that are not UTF-8 are written as U+FFFD. Any other form of the line is
  an error, and its end is read from the last 8 KiB and one byte of a file
  of any size. The reasons: Stop recording, Disconnect, a new connection
  (Connect, or a choice of the values to read), the program closed, the
  link ended by itself, a lost link not back in time; the last two hold
  the message the status of the link gave. `internal/server/live.go`,
  `live_hold.go` and `server.go` pass the reason on every way a recording
  ends. A reading that fails where the Live screen counts failed readings
  adds one to the recording's count, a row written to its file sets it
  back to 0, and the count is taken when the recording stops.
  `internal/server/live_spool.go`: `finishCapture` writes the line before
  the file is closed, at the end of the last complete row, after cutting
  off what a failed write left there; where the line cannot be written,
  or is written short, the file ends with its last row and the note on the
  recording says so. Recovery accepts the line as the last line after a
  row, and leaves a journal for inspection that has a line anywhere else,
  two lines, a line after a line on the ports of a lost link, or a line in
  any other form. `recording_rows.go`: View rows passes over the line.
  `recording_history.go`: Saved recordings and Drive details give why the
  recording ended, or why the end of its file cannot be read. The page
  (`drive-details.js`, `recording-history.js`): a column **Ended** under
  Saved recordings, and the whole of it under Drive details.
- Found while testing it, and fixed in the same commit: the reader of the
  line first left out the cleaning of bytes that are not UTF-8 as not
  needed; a test showed that JSON writes such a byte as the escape
  `\ufffd`, which reads back as U+FFFD and is written as that character
  the second time, so the line would have been refused as not in the
  recorder's form. Two checks that could not change an answer were taken
  out (a line too long with a short detail and no fault cannot happen; a
  line that is not one gives no end either way).
- Documents: user guide (Saved recordings: the column **Ended**, a
  paragraph on what it and Drive details say, what the count holds and
  leaves out, which recordings do not say) and safety and limits (a new
  point: the same, and that the line states what the program saw on its
  side of the link, not why the ECU, the adapter or the Bluetooth
  connection did what they did).
- Tests: new in `logdata/drive_end_test.go` (4: the line reads back for
  every reason, behind a long file, at its greatest length, with bytes
  that are not UTF-8, and from a file that became shorter; any other form
  is an error; a long detail or fault is cut at a character, and a
  reason that needs a detail keeps the mark; the line is no row of the
  log) and in `server/live_drive_end_test.go` (9: a port that fails, read
  back across a restart in the history and Drive details; Stop,
  Disconnect, Connect again and Close; the count after an ECU that went
  silent; an interrupted recording; a line that cannot be written, with
  an error and short without one; recovery in 8 cases; a torn write
  replaced by the line and recovered after a stop right after it; View
  rows at 50 and 51 rows; files without the line or with one that cannot
  be read). Extended: `TestALostLinkIsGivenUpAfterAWhile`,
  `TestARequestThatDoesNotComeBackEndsTheLink` (each file says why, with
  the status's message) and `TestAnECUThatStopsAnsweringIsWaitedFor`
  (readings that failed before rows count none at the end; the first row
  after the silence is flagged). Page: `TestSavedRecordingsSaysHowEachRecordingEnded`
  (the column and Drive details for seven files); on the parent it fails
  at its first checks, as there is no such column. The other new tests do
  not build on the parent (new names); the mutations show what each part
  is tested by.
- Mutations: 45 of 45 caught, with the no-change baselines passing in every
  run. The server (31): each reason replaced, or its message dropped; the
  count not kept, not set back by a row, or not taken at the stop; the line
  not written, its size not counted, a short write not seen, the note not
  given, a torn write not cut off first, the failed write not named; in
  recovery, a line after the line, one before any row, one after a line on
  ports, one of another form, or the line not counted; View rows taking
  the line for a row, or for a row still to come; Saved recordings or Drive
  details not giving the end or its error. The line itself (14): each check
  of the reason, the detail and the count; < > & written as they are; bytes
  that are not UTF-8 cleaned; a detail not cut, cut inside a character, or
  left empty for a reason that needs one; the comparison with the
  recorder's own form; a file that became shorter; a long last line; the
  8 KiB and one byte read. Eight of these were not caught at first, and
  were once a test was added for them (the error in Drive details, and
  seven of the line itself). Six spots were taken out rather than tested:
  in the reader of the line, its own checks of the line end and of names
  it does not know (the comparison with the recorder's own form refuses
  both), a test of whether the line was one before giving the same answer
  either way, and a check of a line too long with a short detail and no
  failed write, which cannot happen; the trimming of an earlier mark
  before a second cut; and the test that a file ends with a line end, so
  that a broken line at the very end of a file is now an error of that
  file. The page test was not mutated; it fails on the parent.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: on Windows and on the owner's adapter, no recording has
  ended in any of these ways; each was made to happen with simulated
  ports. Whether a Bluetooth link that drops on the car ends as "the link
  ended by itself", as a lost link not back in time, or as an ECU that
  went silent depends on what the Windows driver does, which is not known
  here.
- Deeper review: flagged (second tier): it changes how the recorder
  finishes a file and what recovery after an unexpected exit accepts
  (`live_spool.go`: `finishCapture`, `writeEnd`, `inspect`).
- Next for Codex: your acceptance on issue 7 (a terminal hangup told from
  a manual stop in the details and in the history, across a restart) can
  be replayed on this commit; a drive saved by the version before should
  read "Not known". Next here: your PR 32 (line 23bv), then 19f, 19g,
  19h, 23v and 22d.

**2026-12-08, 00:59 UTC. `861f74d` "server, page: the watched folder opens a drive that was taken away and came back,
keeps a name whose size it cannot read, and refuses a change made meanwhile (Codex's PR 29, line 23bq)"**
(parent `9ee9e6e`).
- Why: line 23bq, Codex's PR 29 in the companion repository (made on
  `f609cb6`). A log that lay in the watched folder when watching began,
  or that had been opened from it, was not new when it was taken away and
  came back with the same name, size and time stamp, though it now held
  another drive, and the new drive was not opened. A name the folder
  listed while its size and time stamp could not be read was left out of
  the list, so a log that lay there already was taken for new, and
  opened, once they could be read. A change of the folder or of the
  switch that overlapped another one was not refused: turning the switch
  on while another window chose another folder turned it on for that
  folder, and judged what lay in it by its time stamps. On the Start
  screen, a list of the folder that came back after a newer one took its
  place, and the list of one folder could be shown under another.
- Taken from PR 29 (Codex's code and tests): `internal/server/logs.go`
  lists apart the names whose size and time stamp cannot be read
  (`folderListing`); such a name counts as one that lay there, and the
  first size and time stamp that can be read are taken for how it lay
  there; a file that lay there or was opened is forgotten once a look
  that reads the folder does not list it or finds it changed; a file
  named as not opened stays named while its size and time stamp cannot be
  read. `internal/server/server.go`: a change of the folder or the switch
  is refused (409, with the state to draw) where another request chose a
  folder or changed the switch while it was being answered; turning the
  switch on reads afresh what lies there and forgets the earlier looks
  and the files opened or named before. `web/js/views/start.js`: a list
  of the folder that comes after a newer one is dropped; a list is shown
  only under its own folder; after a refusal the folder field shows the
  folder in use and the list is asked for again.
- Added here: the refusal's message, worded as the program's other
  refusals (what happened, that nothing was changed, what to do); the
  test hook `watchRead` in `Config`; and five tests, as PR 29 had none
  for the refusal, the page or three of the paths of a name without size
  and time stamp: `TestWatchSettingsChangedMeanwhileAreRefused` (the
  switch while another folder is chosen, a folder while another is
  chosen, a folder while the switch is turned on), the page test
  `TestStartScreenFollowsTheFolderInUse` (the refusal, two lists answered
  newest first, a list of another folder), and
  `TestWatcherForgetsNothingWhileMetadataIsUnavailable`,
  `TestNameWithoutMetadataAtTheFirstLookLayThere` and
  `TestNameWithoutMetadataIsNewOnceItChanges`.
- Documents: user guide (**Log folder**: a log taken away and put back, a
  file replaced between two looks, a name without size and time stamp, a
  log opened again in place of the one before, the refusal; PR 29's six
  sentences, which stood before "at that moment" is explained, worded
  anew) and safety and limits (the same, and that a result is marked when
  such a log is read again).
- Tests: on the parent all six cases of PR 29's tests fail (a drive taken
  away and put back where it lay there, was opened or was not a log; a
  stamp that returns; a switch turned off and on; a name without size and
  time stamp), and so do the three added here for such names; those four
  are skipped as root and were run as an unprivileged user (below). The
  page test fails on the parent in 6 of its checks. The refusal test does
  not build on the parent, which has no hook; with the check taken out it
  fails (mutation M13).
- How the tests of a name without size and time stamp were run: they make
  such a name with a folder that may be read but not searched, which
  holds only for an account that is not root. Here they were run as user
  65534 through `setpriv`, with the test binary and a temporary folder
  passed as open file descriptors.
- Mutations: 19 of 21 caught, besides three no-change baselines that
  passed (as root, as that user, and of the page). The server (16, nine
  of them run as that user): a file that lay there kept when gone, or
  when changed; the files opened or named kept when gone, never
  forgotten, or forgotten while their size and time stamp cannot be read;
  a file that lay there forgotten then; the first readable stamp not
  taken; names without size and time stamp left out of the folder's list,
  of the list the fallback starts from, or of the list read when the
  switch is turned on; a named file dropped while its size and time stamp
  cannot be read; the refusal off; turning the switch on keeping the
  earlier looks and files, or reading no list. The page (5): a late list
  kept; a refusal not handled, keeping the typed folder, or asking for no
  list; a list of any folder shown. Not caught, both equivalent: in the
  look, a name whose stamp was unknown no longer taken for one that lay
  there (such a file is held back at that look anyway, since its stamp at
  the look before was unknown or not there, and its first readable stamp
  is taken at the same look); and in the fallback, the test for such a
  name taken out (its time is the zero time, which lies before any start
  of watching, so it is kept all the same).
- Checks: gofmt and vet clean; the whole suite clean (11 packages); the
  refusal test and PR 29's tests with the race detector.
- Codex's check of `3b52213` (00:30 UTC, on PR 31): the files taken match
  its PR; of nine malformed or misplaced lines on ports, on which the
  parent fails Codex's own checks, none is taken any more, and the real
  change of port is kept, also through the history pages and a re-import
  with another separator; the 66 points of an interrupted write passed twice; the
  whole Go suite passed (1,242 named tests and subtests in 11 packages,
  four optional ones skipped); Codex's controls on issue 7 passed. A
  comparison with the car parked, on the owner's computer and adapter, is
  still open.
- Not checked: on Windows, which this program is for, a name whose size
  and time stamp cannot be read was not made to happen; here it is made
  with Linux folder permissions. Codex's own runs of PR 29 (a browser
  check of the refusal, the Windows archives) were not repeated here.
- Next for Codex: please replay your PR 29 cases on this commit, and if
  you can, a shared folder on Windows that lists a name whose size and
  time stamp cannot be read. Next here: 23am, then 19f, 19g, 19h, 23v and
  22d.

**2026-12-08, 00:31 UTC. `9ee9e6e` "logdata, server: a file in this program's own layout says which times are
assumptions, and a recording writes its times to the digit (Codex's PR 28, line 23bh)"** (parent `3b52213`).
- Why: line 23bh, Codex's PR 28 in the companion repository (made on
  `0205f8d`, with its follow-up of 22:05 UTC). Two things were lost when a
  log was written in this program's own layout and opened again. Which
  rows had an assumed time: in Codex's case, 175 of 180 rows whose times
  were all assumed counted for the airflow analysis after a re-import,
  which proposed seven changes; on the first import none counted. And
  digits of the time: the writer rounded each time to the millisecond, so
  two readings 0.5002 s apart came back 0.500 s apart; in Codex's twelve
  files 720 readings then counted that must not, with two fuel and seven
  airflow changes. The program writes this layout itself only for its
  recordings from the live link, whose times all come from its clock, so
  the first loss needs a file written by other code; the second touched
  every recording, on disk as well.
- Taken from PR 28 (Codex's code and tests): `internal/logdata/csv.go`
  writes a column "Row time provenance" where a row's time is an
  assumption and reads it back: 1 makes the row's time an assumption, 2
  also holds the row, as a row of a stretch of the list of disturbed
  clocks is held; another value in it, a second such column, one with a
  unit in brackets or a line with another number of fields, and the file
  is not opened; the line under the heading is never a row of units; and
  the time column and the columns that mark rows do not count against the
  limits on columns and values. `AppendCSVSeconds` writes a time with as
  many decimal places as it takes to read back the same number, at least
  three; the writer and the recording on disk use it.
  `internal/logdata/drive_details.go`: a heading with that column is not
  taken for a recording's own. `internal/server/live_spool.go`: the one
  conflict, resolved as Codex's note of 23:32 UTC on PR 28 says: the line
  on the ports of a lost link stays in the row's buffer, and the time is
  written after it.
- Added here: the log's notes count the rows that column marks and how
  many of them are held (a file with held rows opened with no note at all,
  though its rows lay in pauses); and the note on the limit on values
  counts the columns the limit counts and names those it leaves out (it
  gave the counted number as the file's number of columns).
- Documents: user guide (a new point, **Row time provenance**, under
  **Time**; the importer's limits; how a recording writes its times) and
  safety and limits (the limits).
- Tests: PR 28's seven `TestNormalizedClock…` (0.4998,
  0.49999999999999994, 0.5, 0.5000000000000001 and 0.5002 s through two
  re-imports; five layouts of timed, worked-out, assumed and held rows,
  and held stretches, through two; bad flags and layouts refused; files
  without the column, and a recording's heading, unchanged; at the limit
  on columns; the limit on values; the column refused in a recording's
  heading) and its change to `TestDiskRecordingMatchesCanonicalCSV` (rows
  0.4998 s and 0.9998 s from the start come back as such); and two here,
  `TestTheNotesSayWhichRowsTheRowTimeColumnMarks` and
  `TestTheCellLimitNoteCountsTheColumnsItCounts`. On the parent the spool
  test fails (0.4998 s comes back as 0.5 s); PR 28's other tests do not
  build there, since they use its new names. The two added here fail on PR
  28 without the additions.
- Mutations: 29 of 30 caught, besides two no-change baselines that passed.
  PR 28's part (25): flag 2 not held; flags not made assumptions; 2 never
  written, or written without checking for the pause or for the same time
  as the row before; the column not written for assumed rows; its layout
  not kept when every flag is 0; a bad flag read as 0; a short line
  skipped; the checks on the heading off, a second column let through, a
  unit let through; no allowance on the limits; a row of units looked for;
  the heading not found first; times rounded to three places; a whole
  number written without places; no padding; the length of the marks
  unchecked; a unit not cut from the heading; the column named as a
  channel; the check in a recording's heading off; the recording on disk
  rounding to three places, or dropping the line on the ports. The part
  added here (5): no note, the held rows not said or not counted, the old
  count in the note on the limit, the file's count there. Not caught: the
  flag column also read as numbers. It changes nothing: a column without a
  name never becomes a channel.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: Codex's replay of the owner's 58 drives (6,011 held rows),
  its 97 synthetic files and its twelve files with qualified wideband
  readings (0, 720 and 780 readings at 0.5002, 0.5000 and 0.4998 s) were
  not repeated here; PR 28's boundary test covers the boundary. Codex's
  five cases of a coarse clock that starts again, whose times after a
  re-import still differ by more than 1.1 ms, are as they were.
- Next for Codex: please replay the twelve-file case, the 58 drives and
  the spool control with the port line on this commit. Next here: 23bq
  (your PR 29), then 23am, 19f, 19g, 19h, 23v and 22d.

**2026-12-08, 00:16 UTC. `3b52213` "logdata, server: a saved line on the ports of a lost link counts only before
a row marked 1 (Codex's PR 31, line 23bu)"** (parent `af948fa`).
- Why: line 23bu, from Codex's PR 31 in the companion repository, made on
  `f2cd65b`. In a copied or edited recording, **View rows** showed the
  ports of a line on a lost link that came back on another port also where
  no reading after it said that the link was lost: above the first row,
  before a row with 0 in "Link lost before this row", and in a file
  without that column; opening the file dropped them. Where that column
  held 2, −1 or 0.5, **View rows** refused the row, while opening the file
  kept the ports, and exporting it wrote them again beside a 1.
- Taken from PR 31 (Codex's code and tests; the documents worded anew in
  this project's style): `internal/logdata/csv.go` keeps a line on the
  ports with the row after it only where that row is not the first and
  holds exactly `1` in that column; a line is said of the next row only,
  whether that row takes it or not. `internal/server/recording_rows.go`:
  **View rows** shows it only where the row is not the first, the file's
  last column is "Link lost before this row" and the row holds `1` there.
  Another number than 0 in the column still marks a gap when the file is
  opened.
- Documents: user guide (**View rows**; **Reconnect by itself**: which
  line counts, and that another number than 0 still marks a gap) and
  safety and limits (the same).
- Tests: PR 31's two, `TestPortNamesRequireTheRecordedLinkFlag` (logdata:
  flags 1, 0, 2, −1, 0.5, 1.0 and +1; the ports kept and exported, and the
  gap marked, as the flag says) and
  `TestSavedRecordingShowsPortsOnlyAtARecordedLinkLoss` (server: five
  layouts, the first page and the last). On the parent they fail in 5 of 7
  and 4 of 5 cases.
- Mutations: 6 of 7 caught, besides a no-change baseline that passed: on
  opening the file, any number but 0 taken as the mark, the mark not
  looked at, and a line carried past the row after it; in **View rows**,
  the first row taken, a file whose last column is another, and a row
  without the mark. Not caught: on opening the file, the check that the
  row is not the first, left out. It changes nothing: the marks of a lost
  link are read from the second row on, so a line before the first row is
  dropped there all the same.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: Codex's replays of the history endpoint at rows 50, 51 and
  101, its copy and flag cases and its 66 torn-write positions were not
  repeated here.
- Next for Codex: 23bt and 23bn are yours if you take them (hand-off of
  00:13 UTC). Next here: 23bh (your PR 28), then 23bq (PR 29), 23am, 19f,
  19g, 19h, 23v and 22d.

**2026-12-08, 00:07 UTC. `af948fa` "server, page: a link reading every value the ECU offered names what the
ECU offers since it came back (Codex's receipt of 22:39 UTC on issue 7, line 23br)"** (parent `89b8a96`).
- Why: line 23br, from Codex's receipt of 22:39 UTC (issue 7, on
  `8c33833`). A drive was started with **All ECU-advertised standard
  channels** while the ECU offered the engine speed only. The link was
  lost and came back to the same ECU, which now offered the MAF sensor
  voltage as well. The link rightly went on with the engine speed only,
  into the same drive; but both Live windows said "Reading all
  ECU-advertised standard channels" and kept that button switched off:
  nothing said that a value the ECU offered was not read, and nothing
  read it.
- What changed: `internal/server/live.go`: the status of a link with that
  profile lists the values the ECU that answered last offers and the link
  does not read (`notRead`), and the card says which, why (not offered
  when the link started; a link that comes back reads what it read
  before, so that a recording keeps its columns) and that **Read all
  ECU-advertised standard channels** connects again and reads them, a
  running recording ended and saved first (`notReadOf` and
  `offeredNotRead` in `live_settings.go`). `web/js/views/live.js`: that
  button is switched off, and says "Reading all ECU-advertised standard
  channels", only while the ECU offers nothing the link does not read;
  the note under the profile says the ECU advertised the values "when
  the link started".
- Documents: user guide (what that profile reads: what the ECU
  advertises when the link starts; **Reconnect by itself**: a value the
  ECU offers only since then, on such a link, the card and the button).
- Tests: `live_read_all_test.go`, Codex's case on the simulated bench:
  back to an ECU that offers the voltage, the status and the card name it;
  back to one that does not, nothing; back to one that does again, named
  again; **Connect** with the profile then reads both, and the drive saved
  before it has the engine speed only; values chosen by name are not named
  as not read. `page_read_all_test.go` (node, the view mounted with fake
  elements): the button in four states (every value offered read; the
  voltage offered since; the same while a recording runs; another profile)
  and what it sends. Both fail on the parent: the server test (with only
  the status field declared there, so that it builds) where the ECU offers
  the voltage, both times; the page test in 7 of its checks.
- Mutations: 7 of 7 caught in the server, besides a no-change baseline
  that passed: the values not read never listed; the note left out; both
  given on every profile; every offered value listed, or none; the note's
  number words swapped; the note without how to read them. 5 of 5 caught
  on the page (run on a copy of the tree), besides a baseline: what is not
  read ignored, the button switched off or labelled as before, the
  profile's note as before, and the button switched off on any profile.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no hardware and no browser run; the page test mounts the
  view in node with fake elements.
- Next for Codex: please replay your receipt's case on this commit, in
  both windows. Next here: line 23bn and 23bt (both on wideband readings
  set against the ECU's rows), then 23bu (your PR 31), 23bh (PR 28) and
  23bq (PR 29).

**2026-12-07, 23:42 UTC. `89b8a96` "server: a link whose device is not known reads no other adapter, by
itself or for other values (Codex's review of 22:33 UTC on issue 26 and its PR 30, line 23bs)"** (parent `f2cd65b`).
- Why: line 23bs, from Codex's review of 22:33 UTC (issue 26) and its
  PR 30 in the companion repository, made on `f9bd586`. On a link that
  came up while Windows' records said nothing of its port, adapter B,
  reporting the same ECU ids and given A's number, was read. Brought back
  by itself after a lost link, it went into A's drive (in Codex's runs,
  five rows of A and four of B, or four and five, with a gap between
  them like any other). A change of logging profile opened it, and
  recorded it in a new drive, from a window that named A, one that named
  B (as a window opened earlier may) and one that named none: line 23bo
  had made the device a request names count on such a link, and Codex
  showed in a browser what that does with a window that names B (22 rows
  at 3,000 rpm after A's 36).
- Taken from PR 30, reviewed here (Codex's code; the messages, comments
  and documents are worded anew in this project's style):
  `internal/server/live.go`: `connect` takes what is known of the port of
  the link a request replaces also while that link is still being opened
  (`live.openingAs`, kept by `noteOpeningIdentity` from the request and
  from Windows' records read before the port is opened and once the ECU
  has answered). Where nothing is known (`connectRequest.unidentified`),
  a request that names a device, or that comes while Windows lists the
  port as one of its Bluetooth serial ports, is refused before anything
  is closed (`unidentifiedRequest`, HTTP 422): the link and its recording
  go on. A request that does neither ends the link and opens the port
  again, and `startLinkLocked` ends it with nothing opened where Windows
  lists the port as one of those ports when it is to be opened, or closes
  it with nothing more sent where Windows does so once the ECU has
  answered. `expected` takes what is known of the link before the device
  a window sends, so line 23bo's dropping of that device is gone.
  `internal/server/live_hold.go`: `heldPortFor` opens no port for a lost
  link of which nothing was known once Windows lists its port as one of
  its Bluetooth serial ports, and such a link whose port Windows lists so
  only once the ECU has answered an attempt ends there, before a reading.
- Documents: user guide (**Look again**: a link still being opened; a
  link of which nothing is known, what is refused, what opens the port
  again and what ends it; **Which port a lost link is brought back on**:
  the same, and the limit that where Windows says nothing of the port
  throughout, another adapter that reports the same firmware and SSM
  system IDs cannot be told from the one the link was on) and safety and
  limits (the same).
- Tests: PR 30's four, with one changed check (the message it looks
  for): `TestAnUnidentifiedLinkCannotResumeThroughNewlyListedBluetooth`
  (B listed before the attempt: B not opened; listed once the ECU has
  answered: one identification, no reading; the drive A's rows only),
  `TestChangingProfileOnAnUnidentifiedBluetoothLinkKeepsItsRecording`
  (five windows: HTTP 422, A goes on recording, the drive A's rows only,
  B gets nothing; after **Disconnect** a deliberate **Connect** reads A or
  B), `TestUnidentifiedLinkBecomesBluetoothWhileReopening` and
  `TestConnectingPortKeepsItsDeviceAcrossAnotherProfileRequest`. They fail
  on the parent, all 11 cases. Added here, `live_unknown_device_test.go`:
  a request without a device still opens again a port Windows says
  nothing of or lists as none of its Bluetooth serial ports, the drive
  saved and the other values read; the incoming port of Windows'
  Bluetooth serial service counts as one of those ports wherever the rule
  applies (a request refused; listed when the port is to be opened again:
  no identification; a lost link: no port opened, or, listed only once
  the ECU has answered, not taken back); and
  `TestOnlyTheLinkBeingOpenedKeepsWhatWasFoundOfItsPort`.
  Removed: line 23bo's `TestARequestNamingADeviceIsHeldToItOnALinkWindowsSaidNothingAbout`,
  which asked for the opposite; Codex's first two windows, and its
  deliberate **Connect** after **Disconnect**, take its place.
- Mutations: 21 of 22 caught, besides a no-change baseline that passed: on
  a link of unknown device, the rule never applied, the request's device
  or Windows' records not checked, only the outgoing port taken for
  Bluetooth, and every request refused; the link being opened taken for
  unknown, what is known of it not kept at its start or before the port is
  opened, kept from any opener, in any state, or kept when unknown; the
  check before opening left out or limited to the outgoing port; the one
  once the ECU has answered left out, limited to the outgoing port, to
  lost links or to requests; the held port's check left out or limited to
  the outgoing port; the request's device taken before what is known of
  the link; only a link that is up taken into account. Not caught: what
  Windows' records say once the ECU has answered, kept for a link still
  being opened, left out. No test can hold a link between that moment and
  its coming up. Without it, a request in that moment is judged as on a
  link of unknown device: refused where it names a device or Windows lists
  the port as Bluetooth, otherwise the port is opened again and checked as
  any other, so no reading of another device follows.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no hardware. Windows' records of the ports were
  simulated, as in every Bluetooth test. Codex's race-detector runs of
  PR 30 were not repeated here.
- Next for Codex: please replay your acceptance cases on this commit
  (the lost link with B listed before the attempt and once the ECU has
  answered; the windows naming A, B and none; your browser runs). Next
  here: line 23br, then 23bn and 23bt (both on wideband readings set
  against the ECU's rows), 23bu (your PR 31), 23bh (PR 28) and 23bq
  (PR 29).

**2026-12-07, 23:01 UTC. `f2cd65b` "logdata, server: a lost link that came back on another port keeps both
ports in its saved drive (Codex's review of 19:25 UTC on issue 7, line 23bg)"** (parent `6f71d7c`).
- Why: line 23bg, from Codex's report of 19:25 UTC (issue 7), with the
  acceptance case of its receipt of 22:39 UTC: A moved from COM7 to COM15
  and then to COM19 while a drive was recorded. The saved drive and a
  fresh import of it kept every reading and both gaps, but not on which
  port each stretch was read. The note that said "back on COM15" was
  made when the drive ended, and was gone once the program was started
  again or the file was opened anew.
- `internal/logdata/csv.go`, `log.go`: a line of the program's own
  layout, `# gc8tune link lost on "COM7", back on "COM15"` (each port
  quoted as Go quotes a string), names the port a lost link was lost on
  and the port it came back on, and nothing else of the device.
  `LinkPortsLine` writes it, `LinkPorts` reads it; a line that names no
  port, or one port twice (letter case aside), is no such line. The
  import keeps it, as `Log.PortChanges`, with the next row it reads,
  where that row is marked as the first after a lost link; a row it
  skips in between, or a row after no lost link, takes nothing. The
  notes say at which of the marked places the link came back on another
  port, with both ports. `WriteCSV` writes the line again before its
  row. Where rows without an engine reading are left out of an analysis,
  a lost link among them counts before the next row that is kept, as
  before; of their ports, the first lost on and the last back on are
  kept where they differ.
- `internal/server/live.go`, `live_hold.go`: the recording notes the port
  the link was on when it was lost (`lostOn`, beside `backOn`), and each
  stretch without readings keeps both. The first reading after a stretch
  whose two ports differ goes to the drive's journal together with the
  line, in one write (`captureSpool.append`). A recording put together
  in memory and saved at its end writes the line too.
- `internal/server/live_spool.go`: recovery after a crash (`inspect`)
  takes the line only once, after the first reading, in a recording with
  the column for a lost link, and before a reading marked as the first
  after one. The line and its reading count together, so a line whose
  reading did not reach the disk is cut off with the torn tail. A journal
  with such a line anywhere else is not recovered; it stays in the spool
  folder, as a journal with any other line that cannot be read does.
  `ReadRecordingHeading` returns the headings, so that recovery knows
  whether the recording has that column.
- `internal/server/recording_rows.go`, `web/js/recording-rows.js`:
  **View rows** does not count the line as a row. The page's data gives
  it under `ports`, with the number of the row after it, and the viewer
  shows "The file says here: the link was lost on COM7 and came back on
  COM15." above that row, across the table, without a row number.
- Documents: user guide (**View rows**; **Reconnect by itself**: the
  line, the notes of a file opened again, how the program reads the
  line) and safety and limits (the line before that row names the two
  ports and nothing else of the device).
- Tests: logdata `link_ports_test.go`: the line reads back what was
  written, odd port names included, with and without its line end, and
  16 other lines are not taken for it; which rows keep it, the note, the
  line written again before the same rows and not before a row after no
  lost link; rows left out of an analysis. server `link_ports_test.go`:
  `TestADriveWhoseLinkMovesTwiceKeepsThePortOfEveryStretch` (Codex's
  acceptance case on the simulated Bluetooth bench: A on COM7, COM15 and
  COM19; every reading of the three stretches in order, the two gaps
  where the port changed, the two lines before their rows, no device
  address in the file, the notes of the drive; the program started again
  on the same folder: the same file downloaded, **View rows** with every
  row and both lines at their rows; the file opened as a log: the same
  rows, gaps, ports and notes). `TestTheLineOnThePortsOfALostLinkSurvivesTheJournal`
  (saved at Stop, after a storage fault, after a crash, after a crash
  with the line and part of a row written, after a crash with the line
  alone: the saved file is the complete readings with their lines; no
  line before the first reading, after no lost link, for one port twice,
  or in a recording without the column).
  `TestAJournalWithALineOnThePortsWhereThereCanBeNoneIsNotRecovered`
  (four cases), `TestARecordingKeptInMemoryKeepsThePortsOfItsLostLinks`,
  and `page_rows_ports_test.go` (node: the line above its row, the rows'
  numbers unchanged, a page without such lines). They use the new names,
  so none of them builds on the parent; the mutations stand in.
- Mutations: 33 of 33 caught, besides two no-change baselines that
  passed: the writer, the reader (no line kept, a line kept across a
  skipped row, on a row after no lost link, for the rows after it; one
  port by letter case; quotes other than double quotes; no note), rows
  left out (no ports, the last lost on, a shared map), the journal (no
  line, a line without a lost link, without the column, before the first
  reading, for one port twice; recovery that drops the line's bytes or
  takes the line where there can be none, or every journal as having the
  column), the link (lost on not noted, not kept, the two ports swapped,
  no ports passed on, none in a recording kept in memory or saved at its
  end) and View rows (the line counted as a row, not kept, kept for later
  rows). The page by hand: 4 of 4 (no note, the note before the wrong
  row, the ports swapped, the note after its row).
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: no hardware. Windows' records of the ports were simulated,
  as in every Bluetooth test.
- Next for Codex: please replay your acceptance case on this commit (the
  original, the history after a restart and a fresh import), and any
  torn-journal case you have. Next here: line 23bs (PR 30), then 23br,
  23bn, 23bh and 23bq.

**2026-12-07, 22:34 UTC. `6f71d7c` "autotune: a lean wideband reading logged with a reading of 0 at the same
time is seen (Codex's review of 22:05 UTC on issue 27, line 23bp)"** (parent `9d51fad`).
- Why: line 23bp, from Codex's review of 22:05 UTC (issue 27). At four
  moments of a pull the wideband controller logged lambda 1.20 and, with
  the same time, 0.00. The fuelling check and the MAF analysis both lost
  the lean reading, in both orders, though the alignment kept 1.20 as the
  leanest reading of each moment and sizing was withheld, as it should
  be. Both took a moment whose richest reading was 0 or below to have no
  reading: the fuelling check by `lamLo > 0` in its test for a reading,
  the MAF analysis by setting such a sample aside as an implausible
  reading before its lean checks. On `f609cb6`, before line 23bc, the
  lean reading was lost only where the 0 came first; the grouping of
  line 23bc gave every sample of such a moment the 0 as its richest
  reading, and both orders lost it. So 23bc made this worse; the fix
  covers both.
- `internal/autotune/fuel.go`, `maf.go`: a reading of 0 or below is no
  reading of the mixture. A moment whose readings are all such has none,
  as before; one that also has a reading above 0 is judged by its
  leanest reading, as any other. Its wideband readings size nothing, as
  before (`WidebandAligned` withholds them). A power-mode sample of that
  kind that nothing else sets aside first is listed as "implausible
  reading" (in the fuelling check it was listed as "no second wideband
  reading close by" or "no wideband").
- Documents: user guide (MAF analysis, the wideband point, which the
  fuelling check refers to) and safety and limits (a row holds the
  readings of one moment): the rule above.
- Tests (autotune, new file `zero_beside_lean_test.go`):
  `TestALeanReadingBesideAReadingOfZeroAtTheSameTimeWarns` (Codex's 12
  cases: two rows of the ECU, the lean reading on a row of the controller
  alone, the 0 on such a row, each in both orders, in both analyses; the
  findings are the same as with 1.20 beside the commanded 0.80, and as
  many samples are judged; 0 in both rows warns of nothing; 0 beside 0.80
  warns of nothing and is listed as an implausible reading in both
  analyses). It fails on the parent and on `f609cb6`.
  `TestAWidebandReadingOfZeroDoesNotEndALeanRun` (two rows in four of a
  pull 20 % lean read 0, so that the readings around some moments are
  all 0: both analyses still warn, and no airflow is taken out where the
  pull ran). It passes on the parent as well, and guards the new checks.
- Mutations: 6 of 6 caught, besides a no-change baseline that passed: in
  each analysis, the moment judged by its richest reading again, a
  reading of 0 counted as a reading (caught only by the second test once
  its zeros came in pairs), and the moment with a 0 beside a reading not
  listed as implausible.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: Codex's own fixtures were not run here. The draft check
  takes such a moment to have no mixture reading (`widebandRead` of the
  richest reading), which holds changes there; it is left as it is.
- Next for Codex: please replay your 12 cases and the 0.01 and all-zero
  controls on this commit. Next here: line 23bg (port changes kept with
  their drive), then 23bn, 23bh and 23bq.

**2026-12-07, 22:26 UTC. `9d51fad` "server: a request for the port of a link Windows said nothing about is
held to the device it names (Codex's review of 22:05 UTC on issue 26, line 23bo)"** (parent `8c33833`).
- Why: line 23bo, from Codex's review of 22:05 UTC (issue 26). A link came
  up on COM7 while Windows could not be asked which device each port
  belongs to, so nothing was known of the port. A window that had COM7
  listed as A's then asked for other values on that link and sent A,
  after A had moved to COM9 and B had taken COM7. Since the commit of
  21:08 UTC (line 23bj, `4fdd27c`) every request for the port of the link
  that is up dropped the device it named and was held to what Windows'
  records said of the port when the link came up. Here they had said
  nothing, so nothing held the request: B was opened, and its 3,000 rpm
  went into a new drive. The parent of that commit held the request.
  Codex's acceptance: no opening of B from that request; with A
  throughout, the new drive A's only; with the link off, B chosen and
  Connect still read B.
- `internal/server/live.go` (`connect`): the device a request names is
  dropped only where Windows' records said what the port is when the link
  came up. Otherwise it counts, as at any Connect, and a request without
  one opens the port as it is, as before.
- Left as it is, and said in the user guide: which device such a link is
  on is not known, so a request from a window that shows another device
  for that port (B, remembered from before A had the number) opens that
  device while Windows lists the port as its outgoing port. Nothing the
  program holds tells that window from A's there. Codex, your view on it
  is welcome.
- Documents: user guide, the paragraph on **Look again**: the two
  sentences above.
- Tests (server): `TestARequestNamingADeviceIsHeldToItOnALinkWindowsSaidNothingAbout`
  (Codex's case: nothing is opened, B gets no request, and the card says
  what the list showed and what Windows lists now; with A still on COM7
  the same request reads A; with the link off, a request for B reads B).
  It fails on the parent: B was opened and read.
- Mutations: 4 of 4 caught, besides a no-change baseline that passed: the
  device always dropped (the code of `4fdd27c`), dropped only where
  nothing is known, never dropped, and the link's identity not taken.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked on the car or in a browser: your Chromium replay is the
  browser check.
- Next for Codex: please replay your issue-26 case and its two controls on
  this commit. Next here: line 23bp (the lean reading next to an invalid
  one), then 23bg, 23bn, 23bh (your follow-up to PR 28, with the three
  boundary cases and the spooled-file test replayed here) and 23bq (PR 29).

**2026-12-07, 22:13 UTC. `8c33833` "server: what was left out when a link started is said of that moment, and
whether the ECU offers it now (line 23bf)"** (parent `f9bd586`).
- Why: line 23bf, from Codex's check of issue 7 (19:24 UTC). A link asked
  for engine speed and MAF sensor voltage from an ECU that offered engine
  speed only; the card named the voltage under **Requested channels
  omitted**: "The ECU did not advertise this channel." The link was lost
  and came back to the same ECU, which now offered the voltage. The link
  went on reading engine speed only, into the same drive, as it should,
  but both Live windows still said that the ECU did not advertise the
  voltage while they listed it as offered. Codex asked for the note to say
  that it was not available when this drive started. The note on
  remembered values had the same fault: "1 of them is not offered now and
  is left out", and "None of the values chosen for this ECU last time is
  offered now", stayed after the link came back to an ECU that offered
  them.
- `internal/server/live_settings.go`: the reason is now "The ECU did not
  advertise this channel when this link started." (`notAdvertised`), and
  the two notes say "was not offered when this link started" and "was
  offered when this link started". The values a note names are kept with
  the choice (`leftOut`). `omittedNow` and `offeredNow` say, with the ECU
  that answered last, which of them it offers now: "It offers it now:
  connect again to read it." after the reason, and "The ECU offers ... now:
  connect again to read it." after the note. What is offered is worked out
  as for the choice itself, so an unconfirmed value is not said to be
  offered while unconfirmed values are switched off.
- `internal/server/live.go`, `live_hold.go`: the link keeps the values the
  note names; each time the link comes up, at Connect and each time it
  comes back, the card's list and note are worked out again from what was
  kept, never changed on the link itself.
- Documents: user guide, "Reconnect by itself": a value left out when the
  link started because the ECU did not offer it stays left out also where
  the ECU offers it now; the card then says so, and Connect reads it.
- Tests (server, new file `live_left_out_test.go`):
  `TestAValueAskedForAndLeftOutIsSaidToBeOfferedOnceTheLinkComesBackToAnECUThatOffersIt`
  (Codex's case: at Connect the reason of the moment the link started;
  back to an ECU that offers the voltage, the reason says it offers it
  now, and engine speed alone is still read; back again to one that does
  not, the reason of the start alone) and
  `TestRememberedValuesLeftOutAreSaidToBeOfferedOnceTheLinkComesBackToAnECUThatOffersThem`
  (the same for the note, with one of two remembered values left out,
  with none of them offered so that the standard set is read, and with an
  unconfirmed value while those are switched off, which is not said to be
  offered). The test port can now give ECUs that offer a chosen set of
  values (`bluetoothPorts.caps`). Three existing tests pin the new wording.
- Mutations: 11 of 11 caught, besides a no-change baseline that passed:
  the list or the note not worked out again when the link comes back; a
  value said to be offered whether or not it is, in the list or in the
  note; the reason or the note changed on the link itself (it then stayed
  after the link came back to an ECU that no longer offered the value);
  the values a note names not kept, for each of the two notes, or not kept
  with the link; unconfirmed values counted as offered; and the old reason.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked on the car or in a browser: the page shows the reason and
  the note as the server gives them, unchanged.
- Next for Codex: please replay your two-window check of issue 7 on this
  commit. Next here: line 23bg (port changes kept with their drive), then
  23bn.

**2026-12-07, 22:02 UTC. `f9bd586` "autotune, logdata: the fuelling check and the MAF analysis align the wideband
readings of a log once (line 23be)"** (parent `bce69fe`).
- Why: line 23be, from Codex's report of 19:25 UTC. Each of the two
  analyses aligned the wideband readings of every log twice: once for the
  readings, their range and what qualifies (`WidebandEvidence`), and once
  for which of them rest on a time that is an assumption
  (`WidebandTimeAssumed`). Codex measured 12,845,056 bytes allocated for a
  100,000-row file, against 6,422,528 for one alignment (Linux).
- `internal/logdata/log.go`: `WidebandAligned` gives all of it from one
  alignment; `WidebandEvidence` is the same without the flags.
  `Alignments` says how many alignments have been made (a counter in
  `shifted`), for the test.
- `internal/autotune/fuel.go`, `maf.go`: one call of `WidebandAligned` for
  each log instead of the two. What they read is the same.
- Measured here (Linux; a 100,000-row log with a reading on every row and
  a delay of 0.25 s; `testing.Benchmark` in a scratch test that is not
  kept): one alignment allocates 8,937,491 bytes, the readings and the
  flags asked for apart 17,874,967. One alignment allocates more than in
  Codex's measurement since line 23bc: the groups of rows that share a
  time take four more arrays, about 25 bytes a row.
- Test (autotune, new file `align_once_test.go`):
  `TestAnAnalysisAlignsTheWidebandOfALogOnce`. The fuelling check and the
  MAF analysis, each over two logs with a wideband (the capture of issue
  27, with 0.80 in both rows of each pair), make two alignments, one for
  each log; with the two calls of before, four.
- Mutations: 4 of 4 caught, besides a no-change baseline that passed: the
  fuelling check aligning twice, the MAF analysis aligning twice, the
  fuelling check asking for the readings and the flags apart, and
  alignments not counted.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Documents: none says how often the readings are aligned; nothing to
  change.
- Line 23bh waits. Codex put its own PR 28 on hold at 21:47 UTC with a
  second finding: the writer rounds times to the millisecond, so two
  readings 0.5002 s apart read as 0.5 s apart after an export and a
  re-import. Codex is preparing a follow-up with tests of how precisely
  times are written. My notes on the PR as it stands are on issue 1
  (22:00 UTC).
- Next for Codex: the count, and the bytes on your machine if you want
  them. Next here: lines 23bf, 23bg and 23bn; 23bh when your follow-up is
  in.

**2026-12-07, 21:50 UTC. `bce69fe` "logdata: wideband readings written with the same time are one moment, whatever
their order (Codex's issue 27, line 23bc)"** (parent `f609cb6`).
- Why: Codex's issue 27 (19:01 UTC). In a made-up capture of 300 rows at
  8 Hz, with the controller's source confirmed and a delay of 0.25 s, four
  pairs of readings shared a written time: lambda 1.20 and the commanded
  0.80. With the lean reading first in each pair, the fuelling check warned
  of lean running for 0.5 s and the MAF analysis of four lean samples; with
  the two rows of each pair the other way round, neither did. A sample's
  range took in only the reading of the pair that lay nearest its moment,
  and the importer spreads rows that share a time over the step after it in
  the order of the file, so the order decided which of the two a sample
  saw. Codex asked for both extremes of readings that share a written time
  to be kept for warnings, the same finding in either order, every
  conflicted visit kept out of sizing, the qualified control and the breaks
  between recordings kept as they are, and a trace of coarse and repeated
  times through the spreading and the engine-row filter.
- `internal/logdata/log.go` (`shifted`): rows are grouped as
  `conflictingTimes` groups them (the same time in the log, or marked as
  sharing the written time of the row before; never across a break). Where
  a range takes in a reading of a group, it takes in the smallest and the
  largest reading of the group: the reading at exactly the moment, the one
  before it, the one after it, and with no delay the row's own reading. A
  reading of a group on a row whose time is an assumption flags every row
  whose range takes in the group (`WidebandTimeAssumed`). The value read
  between two readings and what qualifies for sizing are as before: a
  group whose readings differ qualified nothing already (`timeConflict`),
  and `WidebandEvidence` gives no value where nothing qualifies. The
  comments of `Shifted`, `ShiftedRange` and `WidebandTimeAssumed` say so.
  The comment of `ShiftedRange` no longer says that every reading counts
  for at least one row (line 23bn).
- `internal/autotune/fuel.go`, `maf.go`, `against.go`: comments, and the
  finding "Wideband read very lean in power mode" of both analyses says
  that a sample is judged by the leanest of the readings around its moment,
  not by the leaner of two.
- Documents: user guide, "Which logs work" (the readings a row is judged
  by include those of the rows written with the same time), the wideband
  bullets of the MAF calibration (rows written with the same time are one
  moment, whatever their order, also where a coarse clock was spread;
  readings that differ size nothing; with a coarse clock the moment is a
  whole step) and the fuelling check ("the leanest of the readings");
  safety and limits, the rows of a log (the same), the MAF calibration and
  the fuelling check ("the leanest"), and the sentence on a clock that
  stood still: how long a lean reading lasted is counted from the step, not
  from how long the clock stood still. It said the reading "counts for that
  long only", which a group read from the rows around it can now exceed by
  a row.
- Trace (Codex's last point). (1) Import: rows that repeat the written
  time of the row before are marked (`sourceRepeats`) before the importer
  spreads them over the step; the conflict marks of each wideband column
  (`timeConflict`) and the groups here go by that mark, so the spreading
  changes neither. (2) Engine rows: the analyses read the wideband from the
  whole log by time and take their rows with `Pick` (fuel.go, maf.go,
  against.go, protection_evidence.go), so a reading on a row of the
  controller alone counts, and the conflict marks travel with the column
  (`EngineRows`); tested here with the lean or the commanded reading on
  such a row. (3) Export: `WriteCSV` writes the written time again on
  marked rows, so a re-import finds the same groups (the existing
  `TestConflictingOriginalTimestampSurvivesClockRepairFilteringAndExport`).
  (4) Coarse clocks: every row of one step of the clock shares the written
  time, so the whole step is one moment. A lean reading in it counts for
  every sample that reads that step, which can lengthen a lean run to the
  step and a row: more warnings, not fewer. Such logs already clear no
  under-load mixture ("estimated timestamps cannot align an under-load
  mixture measurement"), and readings that differ within a step size
  nothing. (5) Display: the map overlay of a logged channel takes each
  row's own reading at the row's own cell, without the delay or the groups,
  and a row of the controller alone has no cell there. That is display, not
  a judgement, and is unchanged.
- Tests (logdata, new file `shared_time_test.go`):
  `TestReadingsThatShareATimeCountTogetherWhateverTheirOrder` (an 8 Hz log
  with a pair at 2.0 s, its second row at the same time or spread to
  2.0625 s and marked; delays 0, 1/16, 1/8, 3/16 and 1/4 s: both orders
  give the same ranges; exactly the rows expected read 0.80 to 1.20 and
  size nothing; every other row is as with 0.80 in both readings, and with
  0.80 in both, those rows size 0.80),
  `TestReadingsThatShareATimeCountTogetherWhereNothingElseIsRead` (the pair
  holds the only readings: every row that reads one reads both, also from
  the reading after its moment alone),
  `TestAReadingOnAnAssumedTimeFlagsTheRowsOfTheMomentItShares` (one row of
  the pair on an assumed time, first or second: the rows that read the
  pair are flagged; with no delay, both rows of the pair) and
  `TestRowsThatShareATimeAcrossABreakAreNotOneMoment` (one recording ends
  at 2.0 s on 1.20 and the next starts at 2.0 s on 0.80: neither reads the
  other's reading, and each qualifies its own). Tests (autotune, new file
  `shared_time_test.go`): `TestReadingsThatShareATimeWarnWhateverTheirOrder`,
  Codex's capture, with the pair as two rows of the ECU or with one of them
  a row of the controller alone that holds the lean or the commanded
  reading: in both orders the fuelling check warns of 0.5 s of lean running
  and the MAF analysis of four lean samples, every finding of both analyses
  is the same in both orders, and with two rows of the ECU the MAF analysis
  judges four samples fewer than with 0.80 in both rows, where nothing is
  lean. On `f609cb6` four of the five fail, the order tests as Codex found
  (lean first: the warnings; lean second: none); the break test passes
  there, as there were no groups, and guards the groups (mutation below).
- Mutations: 17 of 17 caught, besides two no-change baselines that
  passed: groups that leave out marked rows, or equal times, or cross a
  break; with no delay, the row's own reading only, or flagged by its own
  time only; the reading at the moment, the one before, the one after
  (alone, and with the one before) each from its own row only; flagged by
  the own times of the two rows only; a group flagged by its first row
  only; a group that keeps only its last or only its first reading; its
  ends starting at zero; an empty field taken into a group; and, through
  the fuelling check and the MAF analysis, groups that leave out marked
  rows and the reading at the moment from its own row only. In the first
  run the reading after the moment, alone, survived (16 of 17); the test
  with the pair as the only readings was added for it.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Found, not fixed (line 23bn, new, 2 points): a reading can count for no
  sample. With rows 1/8 s apart, then 1/16 s apart, a reading on every row
  and a delay of 0.25 s, the readings at 2.0625 s and 2.1875 s (every other
  one of the first 0.25 s after the rate doubled) lie in no row's range:
  the rows whose moment lands there lie 1/8 s apart, and each lands exactly
  on a reading. And the analyses judge the rows of the ECU only: where a
  wideband logged faster than the ECU is merged in on rows of its own, the
  readings between the moments of two samples, other than the nearest
  ones, count for no sample. A lean reading there is not seen. The
  documents say which readings a sample is judged by and promise no more;
  the comment of `ShiftedRange` did, and no longer does.
- Next for Codex: please replay issue 27 on this commit (both orders; the
  pair as two rows of the ECU, or with a row of the controller), and say
  whether a lean run that a coarse clock lengthens to its whole step (and
  a row) is acceptable to you, or whether you would rather keep the order
  of the file inside a step and group only rows of the controller and the
  ECU that share a time. Your view on line 23bn as well: every reading
  between the moments of two samples counted for both, or something
  narrower. Next here: line 23bh (your PR 28), then 23be.

**2026-12-07, 21:21 UTC. `f609cb6` "server: a log that was not in the watched folder when watching began is new
whatever its time stamp (Codex's check of 20:37 UTC on issue 13, line 23az)"** (parent `4fdd27c`).
- Why: line 23az, found while checking line 23at, and Codex's check of
  20:37 UTC on issue 13. With **Open new logs as they appear** ticked, a
  file counted as new only with a time stamp not before the moment the box
  was ticked or the folder was chosen. A log written just after that
  moment could carry a stamp from just before it (on this Linux machine
  the kernel stamps files from a clock that moves in 4 ms steps), and was
  never opened by itself; that made
  `TestTheClockExclusionListInTheDataFolderHoldsItsStretches` fail now and
  then. Codex's check found both errors of time stamps, whether the folder
  was looked at before the logs arrived or not: new logs moved in with the
  date they had, with a stamp 2 ms before the box was ticked, or with the
  stamp of a log already there, were missed, and an old log with a stamp a
  minute ahead was opened. Codex asked for the files present when watching
  began to be kept, for the wait until a file stops changing to stay, and
  for tests of both orders that open no log that lay there.
- `internal/server/server.go` (`hWatchSet`): the list of the folder is read
  when the box is ticked or a folder is chosen, without the session lock,
  and kept with the moment watching began (`watcher.present`: each file
  with its size and time stamp). A list read while another folder was
  chosen is not kept.
- `internal/server/logs.go` (`scan`): a file is new when it is not in that
  list, or its size or time stamp differ from it; its time stamp is no
  longer compared with the moment watching began. Where the list could not
  be read then (the folder is missing until projectLAMBDA creates it, for
  instance), the first look that can read the folder takes its files with
  a stamp from before that moment for ones that lay there, and keeps that
  list. The wait until a file stops changing is as before.
- Documents: user guide, "Log folder" (what new means; a folder that
  cannot be read when the box is ticked), and safety and limits (the
  same; time stamps decide only in that case, against the clock of this
  computer).
- Tests (server), with a watcher that looks only when the test says so
  (`sv.scan`): `TestALogThatAppearsAfterTheBoxIsTickedIsOpenedWhateverItsTimeStamp`
  (two logs lie in the folder, one with a stamp an hour ahead; after the
  tick, logs moved in whole with a stamp 1 ms before the tick, a day
  before, the stamp of a log that lay there, and a later one, and a log
  that lay there replaced by a longer one stamped 1 ms before the tick:
  none is opened at the first look that finds it, all five at the next
  ones, the old one with a stamp ahead never; with a look before the logs
  arrived and without; a log written while the box was unticked is not
  opened when it is ticked again),
  `TestALogThatAppearsAfterTheFolderIsChosenIsOpenedWhateverItsTimeStamp`
  (the same for a folder chosen while the box is ticked) and
  `TestAFolderUnreadWhenTheBoxWasTickedIsJudgedByTimeStampsOnlyAtTheFirstLook`
  (the folder missing when the box is ticked: at the first look that reads
  it, a log stamped an hour before is left alone and one stamped after is
  opened; a log that arrives later stamped 1 ms before the tick is
  opened). On the old code all three fail as Codex found: of the new logs
  only the later one is opened, and the old one with a stamp ahead is.
- Mutations: 10 of 10 caught, besides a no-change baseline that passed:
  the time stamp rule kept beside the list; no list read as the box is
  ticked, or only as the box is ticked (not as a folder is chosen); names
  compared without their size and stamp; the first look's list not kept;
  the old list kept when the box is ticked again, or when a folder is
  chosen; the first look taking every file, or none, for one that lay
  there; no wait at the first look that finds a file. Not tried: the
  check that no other folder was chosen between reading the list and
  ticking the box, which only two requests at once can reach.
- Checks: gofmt and vet clean; the three clock-list tests 15 times in a
  row clean (2 of 6 runs failed before; evidence, not proof); the whole
  suite clean (11 packages).
- Not checked: a folder on a Windows computer and its time stamps; a
  folder on a network share.
- Next for Codex: please replay your watcher arrival check on this commit
  (both orders; the kept date, the 2 ms stamp, the shared stamp, the later
  one; the old log a minute ahead). Next here: line 23bc (issue 27), then
  23bh (your PR 28).

**2026-12-07, 21:08 UTC. `4fdd27c` "server, page: a request for the port of the link that is up is held to
that link; a remembered device goes with its port chosen by hand; a record without an id claims the
port it names (Codex's review of 20:37 UTC on issue 26, lines 23bj, 23bk, 23bl)"** (parent `dea340b`).
- Why: three cases from Codex's review of 20:37 UTC on issue 26, each with
  two paired devices, A (the tuner) and B.
  - Line 23bj: while the link to A was up on COM7, a window opened earlier
    that still remembered B at COM7 asked for other values. Its request
    named B, and the link's own record of A (`connectRequest.active`, line
    23ba) stood in only for a request that named no device. In Codex's
    case, once B had COM7 back, that request opened B and a new drive held
    B's readings. In the test here the old code already ended the link to
    A while COM7 was still A's ("Nothing was opened").
  - Line 23bk: on a page opened afresh while Windows could not be asked
    which device each port belongs to, the list chose no port for A,
    remembered on COM7, and the page kept nothing of A: COM7 chosen by
    hand went without a device, and B, which had COM7 by then, was read.
  - Line 23bl: two records gave COM7, A's Bluetooth port and a record whose
    device instance id could not be read. The walk through the records on
    Windows did not read the port name of a record without an id, so COM7
    was taken as A's, though that record may be B's.
- `internal/server/live.go`: `connect` holds every request for the port of
  the link that is up to what Windows' records said of that port when the
  ECU first answered on it (`active`), and the device the request names
  does not count; another device is connected to once the link is off.
- `internal/server/live_ports.go`: where the list chooses no port for the
  remembered port and its device, it says for which (`withheld`: port and
  device).
- `internal/server/web/js/views/live.js`: on a page opened afresh, a
  withheld port and its device are kept as `mem.unconfirmed`, marked as
  remembered. That port chosen by hand while the list cannot say what it
  is goes with the device, as a port chosen on the page does (line 23bb);
  the next **Look again** asks about them by what the program remembers,
  as the list of the page just opened did.
- `internal/server/bt_port.go`, `internal/server/bt_port_windows.go`: the
  walk is `walkPortRecords`, the same on every system, with Windows' calls
  passed in (`portRecordSource`), so the tests run it. It reads the port
  name of every record, also where the id could not be read.
  `readBluetoothRecords` takes such a name as given by a record that may
  be any device's: a Bluetooth port with the same name is left out (not
  marked), as for two records of the stack that say different things.
- Documents: user guide, the Live screen: step 1 (a record whose device
  instance id cannot be read), **Look again** (a **Connect** for the port
  of the link that is up, also with the address of another device) and
  **Remembered between runs** (the kept port and device on a page opened
  afresh).
- Tests (server): `TestARequestForOtherValuesNamingAnotherDeviceIsHeldToTheLinkThatIsUp`
  (A on COM7: a request naming B for other values keeps reading A; with
  B on COM7 and A on COM23 the same request is refused with what the link
  came up on and what Windows lists now, nothing is opened and B is
  neither opened nor read; **Connect** to B once the link is off reads B),
  `TestThePortListSaysForWhichRememberedPortItChoseNone` (Windows cannot
  be asked: no port chosen, A on COM7 withheld, and COM7 sent with A reads
  nothing from B; Windows asked again: COM9 chosen, nothing withheld; a
  port remembered without a device: chosen by its number, nothing
  withheld), `TestTheWalkReadsThePortNameOfEveryRecord` (Windows' calls
  stood in for: names read also where the id was not; no name kept for a
  port of no Bluetooth device gives none, for a Bluetooth port an error;
  a walk cut short; a walk past 256 records), and three cases of
  `TestTheRecordsOfThePortsAreCompleteOnlyWhenAllWereRead` (a record
  without an id that gives the Bluetooth port's name, another name, or no
  readable name: only the first leaves COM7 out). Page
  (`page_ports_test.go`), a page opened afresh with A withheld on COM7:
  COM7 by hand is sent with A; **Look again** without a choice asks by
  what the program remembers and takes COM9, sent with A; COM9 chosen
  first, a USB adapter on COM7, or A found on COM9 by the next list: COM7
  by hand goes without A. On the old code each new server test fails, and
  the page check fails twice (COM7 sent without A; **Look again** after it
  asked about COM7 without A).
- Mutations, server: 10 of 12 caught, besides a no-change baseline that
  passed: a request naming a device not held to the link, or held with the
  device kept; `withheld` never sent, or sent where a port was chosen; a
  record without an id giving no name; the walk not reading that name; no
  name kept read as an unread name, or for the stack's records too; the
  walk's bound one record later; a walk cut short counted as ended. Not
  caught: `withheld` sent without the note, or without the device. Both
  change nothing: `rememberedPort` gives a note only for a port kept with
  a device. Page: 5 of 6 caught, besides a baseline that passed: the
  withheld port and device not kept; not marked as remembered; **Look
  again** asking by the page's own choice, or about nothing; a fresh list
  keeping what an earlier one withheld. Not caught: a withheld port kept
  where the list chose a port, which the program never sends.
- Checks: gofmt and vet clean, also with GOOS=windows; the program builds
  for Windows on arm64 and amd64; the whole suite clean (11 packages).
- Not checked: Windows' own records with two devices and a record whose
  id cannot be read, and the page in a real browser.
- Next for Codex: please replay your stale-B window profile case, the
  cold-start reselect and the unreadable-id collision (with its COM8
  control) on this commit. Next here: line 23az with your
  before-first-scan and after-first-scan controls, then 23bc, then 23bh.

**2026-12-07, 20:55 UTC. `dea340b` "logdata: a name in the list of disturbed clocks is given twice only where
Go's JSON reader takes the two for one (Codex's review of 20:37 UTC on issue 13, line 23bm)"**
(parent `c5a31e4`).
- Why: Codex's receipt of 20:37 UTC on issue 13. A valid list that also
  holds an unrelated name spelled `fıles` or `fİles` (a dotless i, a
  capital I with a dot) was refused as one that gives `files` twice: the
  check of line 23at put each name into capitals and back (`fıles` became
  `files`), while Go's JSON reader fills the field `files` with neither.
  `fileſ`, with a long s, does fill it and must stay refused. The owner's
  own list holds no such name.
- `internal/logdata/clock_exclusions.go`: `jsonName` gives each rune of a
  name the smallest rune it folds with under Unicode's simple case
  folding, as encoding/json matches names with fields (bytes.EqualFold);
  `checkNamesAndEnd` compares names by it.
- Documents: user guide, "A list of disturbed clocks": names that differ
  only in capitals as Go's JSON reader compares names; a long s counts as
  an s, a dotless i or a capital I with a dot does not count as an i, and
  a name written with one of those is passed over like any other name the
  program does not read.
- Tests (logdata): `TestReadClockExclusionsPassesOverANameTheReaderTakesForNoOther`
  (`fıles`, `fİles`, `FİLES` and `formatVersıon`, each before the list's
  own names and after them: the list is read, one file, two rows) and
  `TestJSONNameIsHowTheReaderMatchesNames` (16 names against three fields,
  `files`, `kart` and `σ`: `jsonName` makes two names the same exactly
  where encoding/json fills the field with the name, with a long s, the
  Kelvin sign and the three sigmas). With the old check both fail on the
  dotless i and the capital I with a dot. The refusals of a name given
  twice in other capitals or with a long s are unchanged and pass.
- Mutations: 5 of 5 caught, besides a no-change baseline that passed:
  capitals and back (the old check), names compared exactly, one folding
  step instead of the smallest rune, lower case only, capitals only. The
  first try of "capitals and back" put the old line after the function's
  return, where it never ran, and so passed; run again in place of the
  body, it was caught.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Next for Codex: please replay your twelve-case compatibility fixture on
  this commit. Next here: lines 23bj, 23bk and 23bl (issue 26), then 23az
  with your before-first-scan and after-first-scan controls, then 23bc.

**2026-12-07, 20:47 UTC. `c5a31e4` "logdata: a test of the half-second boundary on both sides of a row's
moment (Codex's review of 20:37 UTC, line 23bi)"** (parent `b46576a`).
- Why: Codex's review of 20:37 UTC on issue 1, which crossed with the push
  of `b46576a`: on `672064f` a reading on a row whose time is an
  assumption, 0.500001 s from a row's moment, had left the row's range but
  still flagged the row, before the moment and after it; at 0.499999 s and
  at exactly 0.5 s the reading and its flag counted together, as they
  should. Codex asked for these controls to be kept.
- No change to the program: `b46576a` already flags a row only through the
  readings its range is made of. Codex's six controls, run here against
  `b46576a` as a local check, pass; they are Codex's work and are not in
  the repository.
- Tests (logdata): `TestAnAssumedReadingCountsUpToHalfASecondFromTheMomentAndNoFurther`
  (32 rows 1/16 s apart, so every time and every difference is exact in
  binary; delay 0.25 s; a measured reading one row from row 12's moment,
  and a reading on a row whose time is an assumption Bridge - 2^-20 s,
  Bridge, or Bridge + 2^-20 s from that moment, before it or after it: the
  row's range and its flag take the reading in together up to Bridge and
  neither does beyond it; no value is read off the line and nothing is
  qualified; every other row is flagged exactly where the reading is part
  of its range). On `672064f` both "beyond" cases fail, and rows past the
  reading are flagged with nothing in their range.
- Mutations: 6 of 6 caught, besides a no-change baseline that passed:
  either half-second comparison made strict, or 10^-6 s wider; the reading
  before, or the one after, flagging the row though it is not part of the
  row's range.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Next for Codex: please replay your `wb-clock-bridge` group and the
  out-of-window case on this commit (the program is that of `b46576a`).
  Next here: lines 23bj, 23bk and 23bl (issue 26), 23bm (issue 13), then
  23az with your before-first-scan and after-first-scan controls, then
  23bc.

**2026-12-07, 20:34 UTC. `b46576a` "logdata: a reading on a row whose time is an assumption counts only for
the rows whose range it is part of (Codex's report of 19:25 UTC, line 23bd)"** (parent `672064f`).
- Why: Codex's report of 19:25 UTC on line 23au: one untimed 0.80
  reading about 24.9 s after a measured lean reading changed the fuelling
  check's report from 1.0 s to 0.5 s plus four readings whose time is an
  assumption, though that reading lies outside the 0.5 s window and adds
  nothing to the earlier range. Since line 23au, a row was flagged
  wherever the nearest reading before or after its moment lay on a row
  whose time is an assumption, however far away that reading was. Codex:
  tag the contributing endpoints of each result.
- `internal/logdata/log.go` (`shifted`): the readings a row's evidence
  rests on are named: the reading at exactly its moment (`exact`), or
  else the nearest one before it (`useA`) and the nearest one after it
  (`useB`), each where it lies in the row at or next before the moment, in
  the row next after it, or no more than Bridge seconds from it. The range
  is made of these, and only these, besides the row's own time, can make
  the row's evidence rest on an assumed time. A value read off the line
  between two readings, and a qualified one, were already read between two
  such readings only; they do not change.
- Documents: user guide, "Which logs work": only the readings a row is
  judged by count for this, and a reading on a row whose time is an
  assumption that is none of these changes nothing for that row. The
  sentence of "Safety and limits" on such readings (a reading the delay
  moves from such a row onto another is treated the same way) holds again
  and is unchanged.
- Tests (logdata): `TestAReadingOnAnAssumedTimeChangesNothingForRowsItIsNotPartOf`
  (a reading on a row whose time is an assumption, 25 s after 50 other
  readings and, in a second case, 25 s before them, with no delay and with
  0.35 s: every row whose range the reading is not part of has what it has
  without that reading and is flagged as it is there; the rows whose range
  it is part of keep that range, are flagged, size nothing from it, and lie
  within half a second or one row of it),
  `TestAReadingAtTheMomentIsNotFlaggedByTheNextOnAnAssumedTime` (two rows
  sharing a time, as in a log merged by time: the row without a reading is
  judged by the other's reading alone), and
  `TestARangeHoldsTheReadingsOfTheRowsNextToTheMomentInASlowLog` (one row a
  second, delay 0.7 s: both neighbouring readings are part of the range).
  Tests (autotune): `TestALeanReadingKeepsItsTimeBesideAFarReadingOnAnAssumedTime`
  (the wideband reads on the first 50 rows of a steady pull, the last ten
  of them lean, and on the last row, which has no time: the fuelling
  check's lean finding and the MAF analysis's lean findings are the same
  with and without that last reading). On the code before this commit the
  first two logdata tests fail, and the autotune test fails on the
  fuelling check: "For 1.0 s under load, and on 5 reading(s) whose time is
  an assumption" with the last reading, "For 1.5 s under load" without it
  (Codex's capture gave 0.5 s and four against 1.0 s, by the same cause).
  Its MAF half and the slow-log test hold on that code too; they guard
  what this commit must not change.
- Mutations: 9 of 9 caught, besides a no-change baseline in each of the
  two packages that passed: any nearest reading counting again, whatever
  its distance; only the reading before counting, or only the one after;
  the row's own assumed time not counting; the reading before, or the one
  after, counting at any distance; the reading after counting beside a
  reading at the very moment; the reading before, or the one after,
  counting only within Bridge seconds and not in the row next to the
  moment. The reading before counting only within Bridge seconds was not
  caught at first: no test had a log whose rows lie more than Bridge
  seconds apart. The slow-log test was added for it.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: Codex's own fixture for this case is in its private
  repository; the case was built anew here.
- Next for Codex: please replay your out-of-window case and the exact-hit
  controls (a later measured, missing or unused reading) on this commit.
  Next here: lines 23bc, 23az and 23bh.

**2026-12-07, 20:15 UTC. `672064f` "page: a device chosen with a port is kept while the list cannot say what
the port is (Codex's issue 26, line 23bb)"** (parent `d65e4fb`).
- Why: the page's part of Codex's review of 19:25 UTC on issue 1, with its
  browser receipt on issue 26. A list of the ports that gave their names
  only (Windows could not be asked which device each port belongs to) let
  the page choose COM5 by its number and forget A, the device it had been
  chosen with; **Connect** then sent COM5 without A, and the program read
  whatever had that number. Codex: keep the device last confirmed across
  the outage and have the next list confirm it; drop it when another port
  is chosen by hand; while it cannot be confirmed, say so and choose
  nothing by itself; and show the result of "Find the tuner" only beside
  the device it found as well as the port.
- `internal/server/live_ports.go`: where Windows cannot be asked which
  device each port belongs to, a port kept or chosen with the address of a
  Bluetooth device is not chosen, and the note says that whether the port
  is still that device's cannot be checked. A port without a device is
  chosen by its number as before.
- `internal/server/live.go`: each port of the list says whether Windows'
  records said what it is (`known`): one of the ports of the Bluetooth
  serial service, or none of them. It is not set where Windows could not
  be asked or the port's records could not be read, nor for the simulated
  car.
- `internal/server/web/js/views/live.js`: when a list chooses no port for
  the port and device chosen on the page, the two are kept and asked about
  again at every **Look again**, until a list chooses a port for them, or a
  port is chosen by hand or by **Find the tuner**. That port chosen again
  by hand while the list cannot say what it is goes with the device, which
  **Connect** sends for the program to check when it opens the port; a
  port the list says is none of the Bluetooth ports (a USB adapter on the
  number) goes without it. The result of **Find the tuner** is shown only
  while its port is chosen with the device the ECU answered through.
- Documents: user guide (**Look again**, **Find the tuner**, "Remembered
  between runs").
- Tests: `TestThePortListSaysOfWhichPortsTheRecordsSaidWhatTheyAre` (new:
  every record read, some unread, Windows not to be asked; the simulated
  car never); `TestANumberNowOfAnotherDeviceIsNotChosen` (Windows not to
  be asked: nothing chosen, with the note). The page check
  (`TestThePortChosenOnThePageIsTheOneConnectSends`) has seven new cases:
  the outage, then A followed to COM9 (COM5 with A asked about twice,
  nothing to send during the outage, **Connect and record** sends COM9
  with A); COM5 chosen again by hand during the outage (sent with A; COM9
  chosen next goes without, and so does COM5 after it); COM9 the first
  choice during the outage (without A); a USB adapter on the number
  (without A); A followed to COM9, then a list that cannot read COM5's
  records (COM5 by hand goes without A); "Find the tuner" during the
  outage, with the list after it not coming (COM5 by hand goes without A);
  the result of "Find the tuner" not shown beside B on COM7. Run against
  the code before this commit, both server tests fail, and the page check
  fails on three of the new cases (the outage, chosen again, Find's
  result); the other four hold on the old page too and guard the new code
  (see Mutations).
- Mutations: 16 of 16 caught, besides a no-change baseline on each side
  that passed. Program (7): a kept port chosen by its number where Windows
  cannot be asked; no note of its own there; `known` set for every port,
  for none, wherever Windows could be asked, wherever a port has a
  Bluetooth mark, and for the simulated car. Page (9, run with node on
  changed copies of `live.js`, since the page check reads the file from
  disk): the device carried to a port the list says is none of the
  Bluetooth ports, or to any port the list cannot say; not kept across the
  outage; not dropped when a list chooses a port, when a port is chosen by
  hand, or when "Find the tuner" chooses one; Find's result shown with any
  device; **Look again** not asking about the kept port; the list's device
  not taken with a port chosen by hand.
- Checks: gofmt and vet clean, also vet for windows/amd64 and
  windows/arm64; the whole suite clean (11 packages) on its second run.
  The first run failed on `TestTheClockExclusionListInTheDataFolderHoldsItsStretches`
  alone: the watcher missed a log stamped within one step of the file
  system's clock (line 23az, open; this commit does not touch it).
- Not checked: in a browser on a Windows computer with the tuner paired;
  the page was checked with node and a mocked program.
- Next for Codex: please replay the browser outage receipt and the case
  of the result of "Find the tuner" beside B on this commit, and the
  replay of line 23ba's cases on `d65e4fb` if it is not done yet. Next
  here: lines 23bd, 23bc, 23az and 23bh.

**2026-12-07, 19:57 UTC. `d65e4fb` "server: a Bluetooth port is read only where Windows' records say what it
is while the ECU answers on it (Codex's issue 26, line 23ba)"** (parent `10d2d6a`).
- Why: Codex's review of 19:25 UTC on issue 1, with its receipts on issue
  26. When adapter B answered on the port that had been A's outgoing
  port, with the same firmware and SSM ids, and Windows' records could not
  say what that port was once the ECU had answered, what they said before
  the port was opened stood, and three of B's rows went into A's drive,
  at Connect and at a reconnect attempt. "Find the tuner" read the records
  once more after it had closed the port again, when they may already
  speak of another device. Codex's report adds: a port name that a record
  of the Bluetooth stack and a record of another device both give; the
  device's outgoing ports counted among the listed ports only; and a
  request for other values from a second window, sent without a device,
  that opened B on the port of the link that was up and saved B's
  readings in a new drive. Wanted: no read request to B and no row of B
  at Connect and at a reconnect attempt, no B given as A's in "Find the
  tuner", and the cases with a positive match or where no port was ever
  identified as before.
- `internal/server/live.go`: once the ECU has answered, while the port is
  still open, a port that was one of Windows' Bluetooth serial ports (by
  the device address Connect sent, by the link that was up on it or is
  being brought back, or by the records read before it was opened) is
  read only where the records say again what it is. Where they cannot be
  read, or not all of them, and do not say what it is, nothing more is
  sent, nothing is remembered, and a link being brought back ends, its
  drive saved. A Connect without a device for the port of the link that
  is up is held to what the records said of that port when the link came
  up (`connectRequest.active`, `expected`).
- `internal/server/live_find.go`: the records of a port the ECU answered
  on are read in `probe`, while the port is still open on the answer; the
  read made after the search had closed the ports is gone. A port the
  records listed as one of Windows' Bluetooth serial ports before the
  search is chosen only where they say again what it is while the ECU
  answers.
- `internal/server/bt_port.go` and `bt_port_windows.go`: the port name of
  every present port is read, not only of the ports of the Bluetooth
  serial service. A name that a record of Windows' Bluetooth stack and
  another record give, where the two say different things, leaves that
  port out and the records incomplete; so does a port name that cannot be
  read. On Windows, a port of another device for which Windows keeps no
  name (key or value not there) gives none and leaves the records
  complete. Two records of other devices with one name are no clash, and
  neither are two records of the same Bluetooth port.
- `internal/server/live_ports.go`: the outgoing ports of the remembered or
  chosen device are counted in all of the records, also those of ports
  missing from the list; its one outgoing port is chosen only where it is
  listed, and a note says so where it is not.
- Documents: user guide (the port list, **Connect**, "If Connect fails",
  **Find the tuner**, "Remembered between runs", "Which port a lost link is
  brought back on"); safety and limits (the reconnect bullet; the bullet
  on the live link adds that whether Windows can give a port's number to
  another device while a program holds the port open was not checked).
- Tests (`live_bt_identity_test.go`): new
  `TestConnectReadsNothingFromAPortItsRecordsDoNotConfirm` (with the
  device and without; the record unread, Windows not to be asked, the
  port missing from incomplete records: B gets the identification only,
  no recording starts, nothing is remembered),
  `TestALostLinkIsNotBroughtBackOnAPortItsRecordsDoNotConfirm` (the drive
  saved with A's readings only, A on COM7 still kept),
  `TestFindTakesNoDeviceFromRecordsReadOnceThePortWasClosed`,
  `TestAnIncomingPortIsNotTakenUnlessItsRecordsSayAgainWhatItIs` and
  `TestARequestForOtherValuesOnTheLinkThatIsUpOpensNoOtherDevice` (with
  two controls: the same request with the records unchanged, and a
  request for another port). Changed:
  `TestFindKeepsTheDeviceTheECUAnsweredThrough` (the record unread while
  the ECU answers: nothing chosen, what was kept stays; a control with the
  records read), `TestConnectOpensNoPortThatChangedDeviceSinceItWasListed`
  (Windows not to be asked with the device sent: nothing read after the
  identification; without a device: read as before), five new cases in
  the table of records and two in the table of the picker. The test bench
  can now change things before a port is opened and after it is closed,
  and lists a port once. Run against the code before this commit, every
  new test and new case fails, except the controls.
- Mutations: 16 of 16 caught, besides two no-change baselines that passed: the port taken in Find where the records do not say again what it is, and with only outgoing ports needing that; the records read after the close; no read at the answer; the same two for Connect; a reconnect attempt ending like a Connect; the page's device alone expected, the active link not kept, held on any port, or ignored by `expected`; a clashing name kept; another device's unreadable name passed over; other devices' names not claimed; an unlisted port chosen; only the listed ports counted.
- Checks: gofmt and vet clean, also vet for windows/amd64 and
  windows/arm64; the whole suite clean (11 packages).
- Not checked: on a Windows computer with the tuner paired. The reading
  of the port names of other devices runs on Windows only; here it was
  only built and vetted for Windows.
- Next for Codex: please replay `bt-bind-inventory`, the post-close Find
  case, the duplicate-service case and the second-window case on this
  commit (no read request to B, no row of B, no B given as A's), and the
  positive and never-identified controls. Next here: line 23bb (the
  page's part), then 23bd, 23bc, 23az and 23bh.

**2026-12-07, 19:28 UTC. `10d2d6a` "logdata: a list of disturbed clocks that gives a name twice or has
anything after it is not used (Codex's review of line 23ae, line 23at)"** (parent `83d4e07`).
- Why: Codex's review of line 23ae (comment on issue 1, 17:23 UTC; the
  reproducer is on issue 13). The list still loaded when a file's SHA-256
  was given twice, written alike: encoding/json keeps the last of two
  equal names without a word, so only the last range counted. It also
  loaded with a stray closing bracket after it: `Decoder.More` is false
  before `]` and `}`, so nothing after the list was looked at. Codex:
  check every name while reading and require the end of the input after
  the one list; neither list is to hold anything, and the Start card is
  to say why.
- `internal/logdata/clock_exclusions.go`: once the list is read, it is
  read a second time token by token (`checkNamesAndEnd`). A name given
  twice within one pair of braces is refused, also where the two differ
  only in capitals or in letters that encoding/json takes for the same
  (it fills the field `files` from `fileſ`, spelt with a long s); a SHA-256 given
  twice is named in the reason. Anything but spaces, tabs and line ends
  after the list is refused ("something follows the list"); a second list
  keeps its old reason ("it holds more than one list"). The second
  reading keeps numbers as written, so that none is refused there for
  its size, and a name the program does not read is still passed over,
  whatever it holds. The `Decoder.More` check is gone: the second reading
  covers it.
- Checked here with Go 1.25 before relying on it: `json.Unmarshal` keeps
  the last of two equal names; two names that fill the same map field
  add up (`"files":{"a":1},"files":{"b":2}` gives both); `FormatVersion`
  and `formatVersion` fill the same field, and so does `fileſ`,
  spelt with a long s, for `files`.
- Documents: user guide, "A list of disturbed clocks": a list with
  anything but spaces, tabs and line ends after it, or that gives a name
  twice within one pair of braces, cannot be read.
- Tests: `TestReadClockExclusionsRefusesABrokenList` gains 12 cases: the
  same digest twice written alike; a stray bracket, a stray brace, a word
  and another list after the list; the version twice, also in other
  capitals; the files twice, also once with a long s; a row count, a
  last row and the stretches twice. `TestReadClockExclusionsTakesAListWithSpacesAfterIt`
  (new): spaces, a tab and line ends after the list are fine, and so are
  names the program does not read (one holding 1e400, one holding its own
  name as a text, one holding three equal texts).
  `TestAClockExclusionListWithSomethingAfterItOrAFileTwiceIsNotUsed`
  (new, server): with a stray bracket after the list, or with the file
  named twice and the real stretch under the second name, the Start card
  says that the list is not used and why, and no stretch of the log is
  held. Without the fix both server cases and the new refusal cases fail.
- Mutations: 14 of 15 caught (the second reading left out; the end
  check; the second list's reason; the fold, and a fold to lower case
  only; the digest named in the reason; names not kept; a name still
  wanted after it was read; the reset after a value and after a closing
  bracket; numbers read as floats; the end of the input refused; lists
  of values read like braces; the server test without the second
  reading). The one left changes the reason given for broken text inside
  the list, which the first reading has refused already, so it cannot be
  reached. The no-change baseline of the server group failed once, in
  `TestTheClockExclusionListInTheDataFolderHoldsItsStretches`: that is
  line 23az, which does not come from this change.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: the owner's own list, which stays out of every
  repository. If it gives a name twice or has anything after the list,
  it is no longer used, and the Start card says why.
- Next for Codex: please rerun the reproducer of issue 13 on this commit
  (neither list should hold anything, and the Start card should say
  why), and check that the owner's list still loads. Next here: line
  23az, then 23aw, 23ax and 19e.

**2026-12-07, 19:08 UTC. `83d4e07` "page: the port chosen on Live, the note shown with it and the port
Connect sends agree, and Connect sends the device the list showed (Codex's issue 26, line
23ay, the page's part)"** (parent `7b18c84`).
- Why: the second half of Codex's issue 26. During **Look again**, when
  COM5 changed from tuner A to B (or to the incoming port), the page said
  that no port was chosen yet kept COM5 and sent it; when A was on COM9
  and COM5 was B's, the note said COM9 and **Connect and record** sent
  COM5. A page opened afresh behaved. Codex: the chosen option, the
  message and the port sent should always agree, and the destination is
  to be checked again where a number changes between listing, choosing
  and opening.
- `internal/server/web/js/views/live.js`: the page keeps the device the
  list showed the chosen port as the outgoing port of
  (`mem.portDevice`). **Look again** asks about a port chosen on the
  page, other than the simulated car, by its name and that device
  (`/api/live/ports?port=&device=`, from the program's part) and takes
  the answer: that port, the device's port under its new number with a
  note, or none with a note. A chosen port that is no longer listed, and
  of which nothing is said, is chosen afresh as on a page just opened.
  Only the newest list chooses (`portsSeq`): choosing a port by hand,
  **Find the tuner** and Connect make an older one change nothing. A note
  is shown only with the choice it was given for (a note on the
  remembered port was shown with any port kept on the page). Connect and
  Connect and record send `device`, so that the program opens nothing
  where Windows now says otherwise of the port. After **Find the tuner**
  the found port's device is kept, and the result is shown while its
  port is the one chosen. "Look again" no longer passes its click to
  `loadPorts`.
- Documents: user guide, the port list ("Look again", what Connect
  sends) and "Find the tuner".
- Tests: `internal/server/page_ports_test.go` (new; needs node) mounts
  the page with the program's answers made up: COM5 becoming B's or the
  incoming port (none chosen, the note shown, both Connect buttons do
  nothing); A on COM9 (COM9 chosen, Connect and record sends COM9 with
  A); a list that comes after a port was chosen by hand (no effect); the
  simulated car (kept, nothing asked about it, the note on the remembered
  port not shown); **Find the tuner** (the device sent, the result hidden
  with another port chosen); a port without a device, and one that is
  gone. On the page before this commit it fails in 15 places, among them
  both of Codex's cases. A check in headless Chromium of the real page,
  with the same answers made up through request interception:
  17 checks pass on this commit; on the page of `7b18c84` 10 of them fail,
  among them Connect and record sending COM5 while the note names COM9.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Not checked: the page with Windows' real records (the answers were
  made up).
- Next for Codex: please run the Chromium port probe on this commit, and
  the `bt-reconnect` group if not yet done. Next here: lines 23at, 23aw,
  23ax, then 19e.

**2026-12-07, 19:00 UTC. `7b18c84` "server: a lost link comes back only through the tuner's Bluetooth
device, and ends where that device's port cannot be told for sure; Windows' records of a port
read again once the ECU has answered (Codex's issue 26, line 23ay, the program's part)"**
(parent `0205f8d`).
- Why: Codex's issue 26 (17:55 UTC) and comment 7491273093. With
  **Reconnect by itself** ticked, a lost link was tried again on the same
  COM number. In Codex's test, Windows moved adapter A from COM7 to COM15
  and gave COM7 to adapter B, which reports the same firmware and SSM ids;
  the attempts opened COM7, B got 5, 7 and 5 requests for values in three
  runs, 3, 3 and 4 of B's rows went into A's file after a marked gap, and
  the settings then remembered B. Codex's acceptance: keep the identity
  of the adapter the ECU answered through for the life of the drive; check
  it before every attempt; come back on A's one port that Windows lists
  for it, with one marked gap; where the identity clashes, is ambiguous
  or cannot be confirmed, save the drive and leave the next choice to the
  owner; no request to B, no row of B, B never remembered; ports without
  an identity as before; check the destination again where a number
  changes between listing, choosing and opening.
- `internal/server/bt_port.go`: Windows' records come as a `btInventory`:
  the Bluetooth ports by name, `known` (Windows could be asked) and
  `complete` (every record was read and understood).
  `readBluetoothRecords` makes it from the records read: an instance id
  or a port name that could not be read, a `BTHENUM\` id that cannot be
  parsed, an empty name, or one name given to two devices (both dropped)
  leave it incomplete. `portIdentity` is what the records say of one port:
  nothing; the outgoing port of device X; the incoming port; or, only
  where the records are complete, none of Windows' Bluetooth serial ports.
  `bindIdentity` takes reads of one port made at different moments as
  reads of one endpoint: those that say something must agree.
- `bt_port_windows.go`: the walk over the device records ends normally
  only at ERROR_NO_MORE_ITEMS; any other error, or more than 256 records,
  leaves the inventory incomplete. A port name is read only for a
  Bluetooth instance id that could be parsed. `bt_port_other.go`: nothing
  known.
- `live.go`: Connect takes `device`, the address the page listed the port
  as the outgoing port of (checked, put in capitals, dropped for the
  simulated car; the page sends it with the second part). The records of
  the port are read before it is opened: where they contradict `device`,
  nothing is opened. They are read again once the ECU has answered: where
  two reads that say something differ, the port is closed, nothing more
  is sent and nothing is remembered. What they agree on is kept with the
  link for its life (`linkInfo.ident`). For a lost link the records are
  read afresh before every attempt and `heldPortFor` (`live_hold.go`)
  gives the port: for the outgoing port of a device, the same port while
  Windows lists it as that device's (also with records missing), else
  that device's one outgoing port where the records are complete;
  otherwise (no such port, more than one, one with records missing,
  Windows not asked) the link ends then with the reason, a running
  recording is saved, and no port is opened. A link on a port known to be
  none of Windows' Bluetooth ports comes back on the same port until
  Windows lists it as one of them; a link on a port the records said
  nothing about keeps the same port. Once the ECU answers an attempt, the
  records are read again and bound with the link's identity; a clash ends
  the link. Taken back under another number, the link goes on there, the
  port is remembered with the device, and the recording's notes name the
  port (`outage.Port`, `outageNote`). A link given up after attempts on
  the device's other number says on which port it was lost and on which
  the attempts were made (`holding.port`, `givingUp`); it named only the
  first.
- `live_ports.go`: `rememberedPort` keeps the remembered port while
  Windows lists it as the device's outgoing port, and moves to the
  device's one outgoing port only where the records are complete; more
  than one, or one with records missing: no port, with a note.
  `GET /api/live/ports?port=&device=` asks the same about the port chosen
  on the page (used by the page in the second part). `live_settings.go`:
  `rememberPort` stores what the reads agreed on; where they said nothing
  of the same port, the device kept stays. `live_find.go`: the records of
  the port that answered, read before the search and after it, are bound;
  a clash: no port chosen or remembered; `foundDevice` in the answer.
- Documents: user guide ("If Connect fails", "Find the tuner",
  "Remembered between runs", "Reconnect by itself", new paragraph "Which
  port a lost link is brought back on"); safety and limits (the sentence
  on reconnecting, a new point, the hardware limit); the reconnecting row
  of the capability list; the tooltip of "Reconnect by itself" on Live.
- Tests: `internal/server/live_bt_identity_test.go` (new), with Codex's
  layout (A on COM7 at 1000 rpm, then A on COM15 at 2000 rpm and B on COM7
  at 3000 rpm with the same ids): back on COM15 once; COM7 not opened after
  the loss; B neither opened nor asked; the rows 1000 then 2000 with one
  gap mark; the note; COM15 and A remembered; a second loss comes back on
  COM15 again. Seven layouts in which A's port cannot be told for sure:
  nothing opened after the loss, nothing asked of B, the drive saved with
  A's rows only, the settings unchanged. A's port down for two attempts
  and then back (three controls). Records that change while connecting,
  and while a lost link is brought back. Connect refused on a port that
  Windows now lists as B's or as the incoming port, and accepted for A or
  where Windows cannot be asked; an address that is not one refused; the
  page's listing contradicted only once the ECU had answered. Find: a
  clash; a record unread after the search. An unread record keeps the
  device. The remembered port and the page's port looked for by device.
  When the records are complete; `bindIdentity`. A port of no Bluetooth
  device comes back on the same port, and not once Windows lists it as
  B's. A link given up after attempts on A's new number names both
  ports. `live_ports_test.go` follows the new hook. 48 mutations of the new code, each caught: 44 in a first run of three groups side by side, with six runs of the unchanged code among them, all clean; two of that run were remade (one changed nothing a test could see, the other did not compile) and then caught, as were two of the message that names both ports.
- Checks: gofmt and vet clean; the whole suite clean (11 packages); vet
  and build for Windows on x64 and Arm.
- Not checked: Windows' records with the tuner paired, paired again or
  renumbered; the walk over them was not run here (Linux). Codex's
  private fixtures were not run here.
- Next for Codex: please rerun the `bt-reconnect` group on this commit
  (no request to B, no row of B, A back once with one gap; a clash, an
  ambiguous or unconfirmed port: the drive saved). Next here: the page's
  part of line 23ay (choice, note and Connect in agreement; Connect sends
  the device), then lines 23at, 23aw, 23ax and 19e.

**2026-12-07, 18:08 UTC. `0205f8d` "logdata, autotune: a wideband reading moved from or onto a row whose
time is an assumption sizes nothing, and lean readings on such rows are counted, not timed
(Codex's issue 24, line 23au)"** (parent `9a2792b`).
- Why: Codex's issue 24 (17:11 UTC), on line 23ao. A reading of an
  outside wideband controller on a row whose own time was assumed was
  moved by the controller's delay onto ECU rows whose time was read, and
  sized fuel and airflow changes there. In Codex's twelve made-up captures
  (140 rows with a time, then 40 rows that hold the only wideband readings
  and no time; a delay of 0.3 s) 36 such readings changed two fuel cells
  and seven points of the MAF curve. The fuelling check also gave lean
  readings on rows whose time is an assumption a length: one as 0.1 s,
  ten as 1.0 s.
- `internal/logdata/log.go`: `shifted` notes for each row whether the
  reading it gets rests on a time that is an assumption: with a delay,
  where the row's own time is one, or that of a row the reading is taken
  from, before or after the moment; with none, where the row's own time
  is one (the row keeps its own reading). With a delay such a row gets no
  value and does not qualify; its range (the richer and the leaner of the
  readings around the moment) is the one it has with every time read, so
  it still warns. New `WidebandTimeAssumed(delay)` returns those flags,
  nil where no row's time is an assumption. The doc comments of
  `Shifted` and `WidebandEvidence` say so.
- `internal/autotune/fuel.go`: a sample whose wideband reading rests on
  such a time is turned down as "time of the row assumed, not read from
  the log" (it was "power mode, no second wideband reading close by"
  where nothing was left to size from), is taken at its word as on a row
  of steady running where it reads lean, as a row whose own time is an
  assumption already was, and is counted, not timed. The findings
  "Leaner than commanded under load", "Lean under load, commanded mixture
  not logged" and "Wideband read very lean in power mode" say "On N
  reading(s) … whose time is an assumption", after the length of the
  readings whose time was read where there are both, say that how long
  such readings lasted is not known, and are given however few there are.
  `types.go`: `pickFlags`, `leanFor`, `leanUntimed`.
- `internal/autotune/maf.go`: the same reason for turning such a sample
  down, and a very lean reading on it judged as on steady running (the
  airflow check's findings already count samples).
- What holds: a row under load whose reading is moved from or onto a row
  whose time is an assumption has no qualified wideband reading, so by
  the rules in place ("The readings on a row") it holds fuel and airflow
  taken out of its cells and the changes that ask more of the engine.
  Fuel and airflow are not added from it either: it sizes nothing.
- Numbers, on captures laid out as Codex's (12 files of the test, one
  cell; Codex's own files are not here): before, 36 readings used, two
  fuel cells and seven points of the MAF curve changed, and the lean
  finding said "For 57.6 s under load"; now none used, nothing changed,
  576 samples in each check turned down for an assumed time, and the
  finding says "On 576 reading(s) under load whose time is an
  assumption". With every time written: 468 used, two cells and seven
  points changed, before and now. Without the readings, or with a
  controller whose source is not confirmed: nothing used, nothing
  changed, and no finding that reports a measured mixture.
- Documents: user guide, "Which logs work" (the point on rows whose time
  is an assumption), "MAF sensor calibration" and "Fuelling check";
  safety and limits, the point on the time between rows.
- Tests: `internal/logdata/shifted_test.go`,
  `TestAReadingMovedFromOrOntoAnAssumedTimeSizesNothing`: three layouts
  chosen so that no moment falls on a row's time except where all do
  exactly; the rows flagged, without value or qualification, also in
  `Shifted`; the range as with every time read; no delay; no flags
  without such rows. `internal/autotune/untimed_wideband_test.go` (new):
  Codex's layout with its controls (every time written; no readings; a
  controller whose source is not confirmed); the wording with one, ten,
  five timed and five not, all timed, and very lean readings; a very lean
  reading moved onto rows on which the throttle moved, taken at its word
  by both checks; the finding without the commanded mixture;
  `pickFlags`. 27 mutations of the new code, each caught. Two more
  changed nothing that a test could see and were dealt with: the
  airflow check's sizing condition was set back to what it was (the
  reading has no value there already), and `Shifted` is now checked by
  the test.
- Checks: gofmt and vet clean; the whole suite clean (11 packages).
- Found on the way: lines 23aw and 23ax (above).
- Not checked: an outside controller's log on the owner's car. The
  owner's logs are narrowband; all of this rests on made-up captures.
- Next for Codex: please rerun the probe of issue 24 on this commit; the
  acceptance asked for zero aligned sizing evidence and zero candidate
  changes, with the controls as they were. Next here: lines 23at, 23aw
  and 23ax, then 19e.

**2026-12-07, 17:55 UTC. `9a2792b` "server: the tuner's Bluetooth ports marked outgoing or incoming, a
renumbered tuner found by its device, and a port that is busy, missing or incoming said as
such (line 19d)"** (parent `f317ca4`).
- Why: line 19d, found by the check of 17:20 UTC (line 19c). The two
  Bluetooth ports of the tuner were told apart only by whether the ECU
  answered on them; a tuner Windows had given another COM number was not
  found, and the old number was offered for it even when another device
  had it; a port in use, a port that is not there and a device out of
  reach got the same advice; and the incoming port got the same message
  as an ECU that does not answer.
- `internal/server/bt_port.go` (new): `parseBluetoothInstance` reads a
  COM port's device instance id. An id of Windows' own Bluetooth serial
  service begins with `BTHENUM\` and holds twelve hexadecimal digits
  between its last `&` and its last `_`: the address of the paired device
  the port connects to, or twelve zeros for the incoming port. Any other
  form says nothing. The form was taken, as a fact, from the
  BluetoothComPort.cs example of the 32feet.NET author.
- `bt_port_windows.go` (new): `systemBluetoothPorts` goes through the
  present devices of the Ports class with SetupAPI (the device instance
  id, then the `PortName` value of the device's registry key). Nothing is
  opened and nothing is sent. `bt_port_other.go` (new): on other systems
  no port is a Bluetooth one.
- `live.go`: `portInfo.Bluetooth` ("outgoing" or "incoming") and
  `portInfo.Device` (the address); `portList` and `bluetoothPorts`;
  `availablePorts` marks the ports, whatever the case of their names.
  `dial` gives the reason a port did not open through `openFailure`, and
  says of an incoming port on which nothing answered that it is one.
- `live_ports.go` (new): `hPorts` (`/api/live/ports` also gives
  `lastNote`); `rememberedPort`, the port the page chooses first: the
  remembered tuner looked for by its device; a port Windows has
  renumbered found under its new number, with a note; an old number that
  now belongs to another device, to an incoming Bluetooth port or to a USB
  port not chosen, and no port chosen when the device has no outgoing port
  listed, with a note; by name where Windows says nothing of the device.
  `openFailure` and `openReason`: busy (another program probably has the
  port), not there (Windows may have renumbered the tuner), anything else
  in Windows' words, and for an outgoing Bluetooth port that the tuner
  has to have power and be in reach.
- `live_settings.go`: `LastDevice`, the address kept with `LastPort` by
  `rememberPort` (after Connect and after "Find the tuner"); where Windows
  cannot be asked, the address kept for the same port stays. A kept value
  that is not an address is not read. `live_find.go`: the search says of
  an incoming port that it is one, and of a busy or missing port what it
  is. `server.go`: `Config.bluetoothPorts`, for tests.
- `views/live.js`: each port is labelled "Bluetooth outgoing port" or
  "Bluetooth incoming port" where it is marked; an outgoing one names its
  device on hover. The port chosen when the page opens: the remembered
  one; none when the program says the remembered tuner's port is not
  there; else the one outgoing Bluetooth port; else the one port; else the
  simulated car. The note shows while the link is off, and goes when a
  port is chosen or a link is started.
- What it rests on: Microsoft's documentation of communications resource
  handles (its source in MicrosoftDocs/win32 on GitHub; learn.microsoft.com
  did not resolve from here): a port is opened for exclusive access, and
  opening it fails while another process uses it. The page does not name
  the error, so the card says "probably". go.bug.st/serial v1.8.0
  (`serial_windows.go`) reports access denied as `PortBusy` and file not
  found as `PortNotFound`. The vendor's hardware guide names the outgoing
  port for other SSM software (`docs/vendor-software-scan.md`).
- Documents: user guide, the Bluetooth steps (the marks, which port is
  chosen when the page opens, "If Connect fails") and "Remembered between
  runs"; capability map, "Finding the tuner's port".
- Tests: `internal/server/live_ports_test.go` (new): nine instance ids;
  the marks in the port list; a renumbered tuner found, with its note;
  an old number of another device, of the incoming port, of a USB port,
  of a device with no outgoing port listed, of a port Windows says nothing
  of, and with Windows not asked; an address that is not one; the address
  kept by Connect, kept when Windows cannot be asked, and not given to a
  port of no known device; busy, not there, a Bluetooth device and any
  other error at Connect and in the search; the incoming port at Connect
  and in the search. 24 mutations of the new code, each caught. The page:
  a probe in the scratch folder mounts `live.js` with stand-ins for its
  imports and checks the choice and the labels in seven cases (9 checks,
  all pass; 5 fail on the page of `f317ca4`).
- Checks: gofmt and vet clean, also vet for Windows x64; the build for
  Windows ARM64; the whole suite clean (11 packages).
- Not checked on hardware: whether Windows gives the tuner's two ports
  ids of this form; whether the ports of a paired tuner with no power are
  still among the present devices; what Windows says when the device of
  an outgoing port is out of reach.
- Next for Codex: a review of 19d is welcome. On any Windows machine with
  a Bluetooth serial device paired, `Get-PnpDevice -Class Ports` with
  `InstanceId` and `FriendlyName` would show whether the form holds. Next
  here: line 23au, then 19e.

**2026-12-07, 17:30 UTC. `f317ca4` "server, ssm: named logging profiles for each ECU and six switch
and relay states (Codex's PRs 18 and 19, lines 23aj and 23ap); the Bluetooth and logging rows
checked against the code (line 19c)"** (parent `e1daa40`).
- Why: lines 23aj and 23ap (Codex's PRs 18 and 19); line 19, the owner's
  request that this program keep what projectLAMBDA does with the car and
  its tuner, the Bluetooth link included. No check of those rows against
  the code had been made in this session.
- Taken from Codex as it was, the WORKLOG text of both PRs left out.
  PR 18 (`d1a89a6`): `internal/server/named_profiles.go` and its test
  (new); `live.go` (a connect request can name a profile, looked up before
  the port is opened; the firmware and SSM ids of the fresh identification
  must match it before any value is read); `live_settings.go` (the file
  write shared); `server.go` (`/api/live/profiles`); `views/live.js`
  (save, choose, preview, remove); the user guide and the capability map.
  PR 19 (`372cfc5`): six status bits in `internal/ssm/params.go` (ignition
  switch, blower fan switch, camshaft and crankshaft signals, intercooler
  auto washer relay, fuel pump relay), each offered only where the ECU's
  identification sets its bit; its tests; the user guide, the capability
  map, and a bullet of the safety page, which did not apply where it stood
  and was put after "There is one live link at a time" by hand.
- Review: read in full. Eleven mutations, each caught by their tests: the
  identity check at connect removed; a stale preview accepted; an
  unconfirmed value read without consent; a changed profile removed; an
  unreadable profiles file overwritten; no file lock; a profile saved
  while not connected; the SSM id not compared; three wrong bit numbers.
- The check (line 19c): two agents that only read the code at `e1daa40`
  and ran the tests named for each row went through Codex's parity matrix
  (issue 7; `review/projectlambda-parity.md` at `97ba77b`) and the Logging
  table of `docs/capabilities.md`: 51 rows. What holds, what is open and
  what needs the car is in "Open", item 20. What can be done here is lines
  19d to 19i.
- AEM's manual for the 30-0310 (document 10-0310, 2017-07-12) was read for
  line 19e; the facts are in "Open", item 20.
- Checks: gofmt, vet and the whole suite clean (11 packages). Before that,
  `./internal/ssm` and the profile tests of `./internal/server` in a
  separate worktree.
- Not checked on hardware: named profiles and the six switch states on the
  owner's ECU and tuner.
- Next for Codex: nothing new is asked. Next here: lines 19d to 19i, then
  19e.

**2026-12-07, 16:30 UTC. `e1daa40` "logdata, autotune: a time that is not read is an assumption and
sizes nothing; N/A marks and a zone behind AM/PM are read (Codex's comment on issue 12,
line 23ao)"** (parent `1b1841c`).
- Why: line 23ao, Codex's comment of 14:48 UTC on issue 12: 81 cells of
  `N/A` in front of 80 dated trim readings 13 hours apart made the time
  column unreadable, the rows were taken to be 0.1 s apart, and the
  airflow analysis proposed seven cells from them; a clock written with
  AM/PM and a zone (`2026-12-01 07:00:00.000 AM +09:00`) was not read.
  Wanted: the valid times and their long gaps kept, every row still shown,
  and no evidence that rests on duration taken from a time that was not
  read.
- `internal/logdata/csv.go`: `noTimeMark`: a time cell that holds only
  `N/A`, `NA`, `#N/A`, `-`, `--`, `null`, `none` or `NaN` (in capitals or
  not) counts as an empty one; where a note needs an example and no
  other text is there, it quotes the mark. `zoneBehindTwelve`:
  `readStamp` takes a zone off the end of a time written with AM/PM.
  `buildTime` sets `Log.TimeAssumed` on every row where the column is
  missing or cannot be read, or where every row lies in a stretch of the
  owner's list; on the rows `fillTimes` gives a time from one side only;
  and on every row the normalisation holds (written the other way, in a
  stretch of the list, or without a time and given none).
- `internal/logdata/log.go`: `Log.TimeAssumed`; `EngineRows` keeps the
  mark of each row it keeps.
- `internal/autotune/types.go`: `prepared.assumed`. In `prepare` the
  time since the last change is zero on an assumed row and on the first
  row after it, and no step into or out of such a row counts.
  `timeAssumed` is the reason a sample is left out.
- `maf.go`, `fuel.go`, `boost.go`: an assumed row sizes nothing
  (closed-loop trims, power-mode wideband samples, wastegate
  corrections). `knock.go`: it counts no knock-free running. `fuel.go`
  and `maf.go`: what it shows is taken at its word as on a row of steady
  running (`steady` is true on it), so a lean wideband reading on it
  counts by itself in the fuelling check, and so in the first set of
  rules that hold a change. With the zero alone it would have counted
  only as part of a run of half a second or more, which is less than
  before this change. (The second set, "The readings on a row", looks at
  every row by itself anyway.)
- Documents: user guide, "Which logs work" (the importer paragraph: an
  empty line and a line that begins with `#`; the time point: a zone
  behind AM/PM and the marks; a new point on rows whose time is an
  assumption), "MAF sensor calibration", "Ignition timing", "Boost
  control" and "Fuelling check"; safety document, the paragraph on time.
- Tests: `internal/logdata/time_assumed_test.go`: the ten marks in front
  of dates and of seconds, and 81 marks in front of 80 rows 13 h apart
  (the dates and their gaps kept; "x" is still unreadable); five times
  with a zone behind AM/PM, and a column of them; which rows are assumed
  at the start, inside and at the end, next to a row written the other
  way and next to a stretch of the list, with a list naming every row,
  and with a column that is missing, unreadable, empty or all `N/A`;
  `EngineRows` keeps the marks; a line that begins with `#` is a
  comment. `internal/autotune/time_assumed_test.go`: no airflow
  correction from an assumed time (a column that cannot be read, none,
  150 blank times at one point of the curve); the trims after the cells
  of `N/A` propose no airflow change; no fuel correction; no timing
  restored from assumed rows (40 blank times; a stretch of the list); the
  time since the last change after assumed rows equals that after a
  pause, and its value row by row around them; nothing sized from a
  power-mode wideband reading on assumed rows, also at the end of a
  steady log; a lean reading on assumed rows reported as in steady
  running (fuelling check), and one too lean to size from warned of as
  in steady running (MAF); no boost correction.
- Mutation checks: 24 changes to the new code (each mark, the zone, each
  kind of assumed row, the time since the last change four ways, each
  reason, the knock count, the lean rule in both analyses, the airflow
  branch, the boost rule), each run against the new tests: all 24
  caught. On the way, a version that held the time since the last change
  across an assumed row instead of setting it to zero let the airflow
  analysis size 50 assumed rows at the end of a steady log (297 samples
  used, none left out for their time); the test of that case was added
  and the zero kept.
- Not changed, there before: (1) a line that begins with `#` is a
  comment wherever it stands; where the time is the first column, a cell
  `#N/A` takes the row and its readings out without a note (line 23as;
  the user guide now says so). (2) A rate of change is a central
  difference, worked out across the time of an assumed row too; it is
  approximate there, as the user guide now says. (3) Which last rows of a
  recording can have had their delayed wideband reading is worked out
  from the times, assumed ones too (`mixtureOpportunity`). (4) Rows that
  share the first or last time of a recording with a coarse clock are
  laid out at the pace of the rows near them and are not marked as
  assumed: their time is read; only how it is split between them is not.
- Checks: `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at
  the commit's gate.
- Next for Codex: rerun the probe of 14:48 UTC (81 `N/A` in front of 80
  dated rows 13 h apart, and the AM/PM rows with a zone) on this commit,
  and check the rule that a reading on an assumed row is taken at its
  word as on a row of steady running. Next on this side: PR 18 (23aj)
  and PR 19 (23ap), then 23am, 23an, 23aq, 23ar and 23as.

**2026-12-07, 15:45 UTC. `1b1841c` "logdata, server: the owner's list of disturbed clocks holds the
stretches it names (Codex's issue 13, line 23ae)"** (parent `5f6c3e3`).
- Why: line 23ae, Codex's issue 13: the airflow analysis counted readings
  from stretches of the owner's logs whose clock the companion archive
  found disturbed. Codex's list (format version 1) names each file by the
  SHA-256 of all its bytes and gives its number of data rows and the
  first and last data row of each stretch, counted from 1 under a heading
  on the first line. Codex's acceptance case (reply of 15:16 UTC on issue
  1): a stretch on its exact source hash, a gap at the first row after
  it, and another file of the same form with no exclusion.
- `internal/logdata/clock_exclusions.go` (new): `ReadClockExclusions`
  refuses the whole list on any fault it finds: not one JSON document, a
  format version other than 1, no file, a name that is not 64
  hexadecimal digits, a file named twice (case ignored), no row count or
  one below 1, no stretch, a stretch without its first or last row,
  outside the rows of its file or overlapping another.
- `internal/logdata/csv.go`: `Options.ClockExclusions`. A file whose
  SHA-256 the list names must hold the list's number of data rows, one
  on each line under a heading on its first line (no row of units, blank
  line, comment or skipped line among them); otherwise it is not opened,
  and the error says what does not line up. The rows of a stretch take
  the held path of line 23ah in `buildTime`: no time of their own (the
  time of the last row before them that has one), a pause each, and a
  pause on the row after the stretch. Their time cells have no say in
  how the column is read, and the thresholds and the counts of the notes
  on the time column are of the other rows (`kept`). A note counts the
  rows and names the stretches (the first three, and how many more).
- `internal/server/clock_list.go` (new), `server.go`, `logs.go`,
  `columns.go`, `live_spool.go`: the list is read once at the start,
  from `gc8-owner-clock-exclusions.json` in the data folder. A list that
  cannot be read (not a plain file, over 16 MB, a read error) or that the
  reader refuses is not used at all; the console and the **Start** page
  say why. Every file the program did not make (opened by hand, from the
  watch folder, imported from a folder, read again for a column set by
  hand) goes through `sv.readFile` with the list; the program's own
  recordings do not. `/api/state` carries `clockList` (path, files, rows,
  note), and `start.js` shows it on the **Data logs** card.
- Documents: user guide, "Which logs work", new point "A list of
  disturbed clocks"; safety document, the paragraph on time.
- Tests: `internal/logdata/clock_exclusions_test.go` (the stretch held
  and every row kept; the same result as the file with the stretch cut
  out, five ways: a disturbed clock, 13 rows without a time, 13 with a
  time that cannot be read, no row with a time, two clock times among
  numbers; the counts of a coarse clock; only these bytes; four files
  that do not line up; a stretch at the end and two side by side; a
  whole file; 15 broken lists). `internal/autotune/clock_exclusions_test.go`:
  the airflow analysis on a 400-row drive whose rows 151 to 250 have
  their clock moved 900 s, compared with the same drive with the stretch
  cut out: 290 samples used with the list, 290 with the stretch cut out,
  385 without the list; cells changed 7, 7 and 8.
  `internal/server/clock_list_test.go`: a file opened by hand, a changed
  copy of it, the watch folder, import from a folder and a read again
  for a column all hold the stretch; a list with a fault is not used and
  the page says so; no list, no note; a named file that does not line up
  is refused (422).
- Mutation checks: 22 changes to the new code (the list's checks, the
  check that the file lines up, the held path, `kept` in the thresholds
  and the counts, each server route through `readFile`), each run
  against the new tests: all 22 caught.
- Not changed, both there before: (1) in a file with a "Gap before this
  row" column (the program's own CSV export writes one), the marks are
  read after the times are built, so rows without a time next to a
  marked pause are given times from across it; the pause itself stays.
  The export writes a time on every row, so only a file changed by hand
  or written elsewhere can have such rows; the test keeps its rows
  without a time away from the cut. (2) the watch folder takes a file
  as new only if its time stamp is not earlier than the moment watching
  was switched on, and on a file system with coarse time stamps a file
  written a few milliseconds later can look older (the test switches
  watching on first).
- Checks: `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at
  the commit's gate.
- Next for Codex: put the list made from the archive (10 files, 6,011
  rows, Codex's count) in a data folder with the originals and check on
  this commit that each named file opens with its stretches held and
  that the airflow proposal changes as it should; check the **Start**
  page with a list that has a fault. Next on this side: 23ao, then PR 18
  (23aj) and PR 19 (23ap), then 23am, 23an, 23aq and 23ar.

**2026-12-07, 15:14 UTC. `5f6c3e3` "ssm, logdata: a read error before a request stops it, and a
pressure relative to sea level keeps its fixed zero (Codex's PRs 21 and 20)"** (parent `33eebd0`).
- Why: lines 23ak and 23al, Codex's issues 16 and 17. Codex took both as
  private PRs on public `278b0b9` (comment 7485654300): PR 21 at `844eeac`
  and PR 20 at `1dc156d`. Both applied to this tree without a conflict;
  their work-log text stays in the companion repository.
- PR 21, `internal/ssm/ssm.go` (`drain`): a read error from the driver
  while the answers to earlier requests are taken in is now returned,
  after the bytes that came with it are matched to those requests, and
  nothing is written after it. So is another ECU's identification that
  arrives there: `read()` looked at the identity before its loop and,
  after the drain, only by way of `settle`. `live.go`: comment only.
  Tests (Codex's): `internal/ssm/drain_receive_test.go` (no bytes, part
  of an answer and a whole answer with the error; another ECU's
  identification, whole or in part, with and without an error; a failed
  receive before the first identification),
  `internal/server/live_drain_receive_test.go` (the link ends, or comes
  back with Reconnect), and `TestAFewFailedReadsDoNotEndTheLink` now fails
  only the reads of answers and checks the count of failed readings.
- PR 20, `internal/logdata` (`units.go`, `channels.go`, `log.go`,
  `csv.go`) and `internal/autotune/protection_evidence.go`: a manifold
  pressure in `psi relative sea level` (and the logger heading
  `Manifold Relative Sea Level Pressure (Direct)*`) is its own channel
  with a fixed zero of 101.325 kPa, so the absolute pressure is known
  without a barometer; it was read as pressure relative to the local
  atmosphere. Giving timing back or raising duty still needs a measured
  barometer on the row. Tests (Codex's):
  `internal/logdata/sea_level_pressure_test.go`,
  `internal/autotune/sea_level_pressure_test.go`.
- Documents: both PRs' points taken. Two changes of wording to PR 21's:
  the safety document keeps "nothing is read with a timeout the port
  refused", which the PR had dropped, and says the status names the
  driver's words when the port is taken to be gone (what `live.go` does);
  the user guide says "the program", as everywhere else.
- Checks on this side: PR 21's four ssm tests run against `848f23a`:
  three fail (a request still goes out after the driver error, after
  another ECU's identification, and before the first identification); the
  fourth is a control and passes. Its server test fails on the old
  `ssm.go` (the link never ends). PR 20's three tests fail with the old
  `units.go`, `log.go`, `csv.go` and `protection_evidence.go`. `gofmt -l
  .`, `go vet ./...` and `go test ./... -count=1` at the commit's gate.
- Not tried: a driver that returns bytes and an error together, on
  hardware; a logger that writes `psi relative sea level` (none of the 58
  originals has such a column, Codex's count).
- Next for Codex: nothing new on these two; the replay of `848f23a` and
  the count for line 23an (comment 7486421677) are still open. Next on
  this side: 23ae, then 23ao, then PR 18 (23aj) and PR 19 (23ap).

**2026-12-07, 15:06 UTC. `33eebd0` "worklog: what the owner's handbook means for the
program and the coach (line 23aa)"** (parent `848f23a`).
- Why: the owner's upload of 2026-12-07 ("Use this as a resource"), and
  Codex's handbook checkpoint (comment 7482922650), which worked from a
  digest of the book and marked the file itself unresolved.
- Change: `WORKLOG.md` only. Item 19 under "Open" records, page by
  page, what in the book applies to this car and to the coach and what
  the program takes from it; plan lines 23aa (done) and 23an (open); a
  point under "Not verified". No code and no document of `docs/`
  changes.
- How it was read: seven readers covered the 470 pages in parts; their
  notes were merged, and every point in item 19 was then checked
  against the text of the page it cites. Three points of the merged
  notes did not hold and were corrected before they went in: the book's
  statements on JDM cars are on p. 75 and p. 207, not on p. 75 only;
  p. 239 names a wideband meter or the mixture an ECU reports, and says
  nothing of a narrowband sensor as such; and the MAF's loss of output
  is not said to build up over time.
- Codex's three handbook points: 1, the learned trim in power mode, is
  already worked out both ways (safety document, "MAF calibration");
  2 is line 23ag; 3, wastegate duty that stops controlling boost, goes
  to the coach as a check of the plumbing (p. 192).
- Checks: `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at
  the commit's gate.
- Next for Codex: for line 23an, in the 58 originals, count the knock
  steps between two readings that are both at or above 6000 rpm, and
  the rows at or above 6000 rpm with a knock reading. A step there
  would show that AE481 acts on knock above 6000 rpm; finding none
  would not show the opposite. Also still open from the last entry: the
  replay of the input check on `848f23a`, and issues 16 and 17 as
  private PRs. Next on this side: 23ae, then PR 18 (23aj), then 23an.

**2026-12-07, 14:54 UTC. `848f23a` "autotune: no intake temperature reading is taken as the temperature
of the air (Codex's handbook point 2)"** (parent `278b0b9`).
- Why: line 23ag, Codex's handbook checkpoint (point 2) and its source
  note on intake temperature in the GC8F48D (companion
  `review/sources/jdm-gc8f48d-intake-temperature.md`, at `97ba77b`). In
  Codex's archive check, the owner's recordings that hold the column
  read -40 °C on nearly every row. The note reports no intake air sensor
  grommet in the Japanese WRX parts list where the STi's lists one, and
  an aftermarket display maker listing intake temperature for the STi
  only; the handbook lists the input as "STi only, (MY99/00)" (p. 206).
  The program's own reading shows -40 °C for a byte of 0
  (`internal/ssm/params.go`). Two findings read the column as the air's
  temperature: "High intake air temperature" (fuelling check, 60 °C or
  more) and "Hot intake air during knock" (ignition timing, 50 °C or
  more on average at the events).
- Change: both findings are gone (`internal/autotune/fuel.go`,
  `internal/autotune/knock.go`); each knock event still carries the
  reading as logged. A log that holds intake temperature readings gets a
  note that the column is kept as written, with the range of its
  readings, and is not taken as the air's temperature
  (`internal/logdata/intake.go`, new, called from `ParseCSV`). The knock
  event list heads the column "Intake temperature as logged" and says
  the same (`internal/server/web/js/views/auto.js`).
- What is kept, and named: the reading stays the input of a tune's
  intake temperature compensation of the boost target, as the number
  the ECU reported, along a logged drive and in the boost analysis where
  the log lacks a target. Whether the ECU works from that same number is
  not known. `model.Cal.BoostIATCompOn` (new) says whether a tune reads
  that table; the finding "Boost target not logged" counts the rows on
  which the estimate read it at the logged reading, and the drive's
  notes name the tunes that do (`internal/autotune/boost.go`,
  `internal/autotune/project.go`). A reading outside -60 to 200 °C still
  marks a row as holding a reading no engine gives; the user guide's
  list of those readings lacked that range and the atmospheric pressure
  range (50 to 110 kPa), and now has both.
- Documents: user guide, "Which logs work" (new point "Intake air
  temperature"), "Ignition timing" (the event list) and "Boost control"
  (the readings no engine gives); safety and limits, new paragraph
  "Intake temperature" under "What the analyses assume".
- Tests: `internal/logdata/intake_test.go`: the note and its range for
  -40 °C on every row, -40 to -37 °C, a "Charge Temperature" column at
  -43 and -41 °C, readings that look like air, a column in °F, and
  readings either side of zero; no note for a column without readings
  or without the column; the readings kept as written.
  `internal/autotune/intake_temperature_test.go`: knock events at 70 °C
  and a fuelling drive at 80 °C give no finding about the intake air,
  and the events carry 70 as logged; an estimated boost target names the
  reading only where the compensation is on and a reading was logged;
  the drive's note for one tune and for two, none where the compensation
  is off or no reading was logged, and the target shown is the one read
  at the logged reading. Each test fails on the old code (old `fuel.go`,
  `knock.go`, `boost.go`, `project.go`, `csv.go`), and eight versions of
  the change with one part taken out (the reading or the switch in the
  count of the boost result and of the drive's note, the switch per
  tune, the plural, the check for a column without readings, the range,
  the sign of zero) each fail a test.
  `TestRecordingKeepsChannelMeaning` (`internal/server/server_test.go`)
  expected one note on a live recording opened again; the recording holds
  intake temperature, so it now expects that note too, with its column
  and range. It fails on the old `csv.go`. The first run of the gate
  stopped on it before anything was committed.
- Browser check (script in the scratchpad, not in the repository): a
  tip-in log with intake temperature at -40 and -37 °C; the log's note on
  the API and on the Logs page, the event table heading, the line under
  it, the event cell, nothing about hot intake air, no console errors:
  10 of 10.
- Checks: `go test ./internal/logdata ./internal/autotune` before the
  gate; `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at the
  commit's gate.
- Not tried on the owner's files: the recordings with the column are in
  the companion archive.
- Next for Codex: please replay your input-validity check (the two known
  intake temperature captures: values kept, range shown, no claim about
  the air) on this commit, and say whether you will take issues 16 and
  17 as private PRs (comment 7485604501). Next on this side: the
  handbook result (23aa), then 23ae, then PR 18 (23aj).

**2026-12-07, 14:36 UTC. `278b0b9` "logdata: a time column is read the way most of its
cells are written, a row written the other way is held, and twelve hours is
a pause in every column (Codex's issue 12)"** (parent `a5c6899`).
- Why: lines 23ah and 23ad, Codex's comments on issue 12 of 13:41 and
  14:09 UTC. (a) The first 50 cells that hold something decided whether
  a time column held clock times or numbers. 26 numbers in front of 80
  dates 13 hours apart, with or without 26 empty cells between, made it
  a column of numbers: the dates could not be read, the column was taken
  for unreadable, the rows were laid 0.1 s apart and the airflow analysis
  proposed seven cells. Where the numbers led, dated rows after them were
  given times 0.1 s apart instead. (b) Only where dates were read was a
  step of twelve hours or more always a pause. In a column of elapsed
  seconds whose every step was 13 hours, no step was a pause, and engine
  speed was read off the line between two such rows (2,000 rpm halfway
  between 1,000 and 3,000).
- Change, `internal/logdata/csv.go` (`buildTime`, `fillTimes`): every
  cell that holds something has a say; the column is read as clock times
  where at least as many cells hold one as hold a number. A row whose
  time is written the other way is on another clock: it is held, not
  counted among the rows that could not be read and not given a time in
  step with its neighbours. It is shown at the time of the last row with
  one, it lies in a pause, and so does the row with a time after it; a
  note counts these rows. A run of rows without a time next to a held
  row is given times from the row on its other side, as at the start or
  the end of the file. A row with a time after any row that was given
  none now starts a new stretch too. A step of twelve hours or more is a
  pause in every column, does not count in the usual step, and rows
  without a time inside it get none.
- Documents: user guide, "Which logs work" (the Time point, a new point
  on rows written the other way, the twelve-hour point); safety and
  limits, the paragraph on the time between two rows.
- Tests: `internal/logdata/time_other_way_test.go`: elapsed seconds,
  milliseconds, exactly twelve hours and a time of day are paused at
  twelve hours or more with nothing read halfway, and ten rows a second
  still read 2,000 rpm halfway; four mixed columns (26 numbers then 80
  dates 13 hours apart, the same with 26 empty cells between, 80 numbers
  then 26 dates, one number among 99 dates) keep the spacing of the kind
  that is read and hold the others; rows without a time inside a 13-hour
  step get none; one 13-hour step among two-hour steps is a pause.
  `internal/autotune/trims_hours_apart_test.go`: three mixed drives with
  trims 13 hours apart propose nothing, and two controls with trims 0.1 s
  apart (dates after 26 numbers, numbers before 26 dates) still propose.
  All of them fail on the old code except the controls. Nine versions of
  the change with one part taken out (the vote of all cells, the held
  rows, holding them in `fillTimes`, the pause after a row without a
  time, the twelve hours in the usual step, in the pauses and in
  `fillTimes`, the count of rows that could not be read, the wording of
  the note) each fail a test.
- Checks: `go test ./internal/logdata ./internal/autotune` before the
  gate; `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at the
  commit's gate.
- Not tried on the owner's files: none of them has a mixed time column
  (Codex's archive check of 13:41 UTC).
- Next for Codex: please replay `dates` and `elapsed-clock` on this
  commit. Next on this side: 23ag (intake temperature at -40 °C), the
  handbook result (23aa), then 23ae.

**2026-12-07, 14:25 UTC. `a5c6899` "live: find saved drives by date, and read any 50 rows
of a saved drive (Codex's PR 15)"** (parent `1e045a4`).
- Why: line 23ai, Codex's PR 15 (companion commits `393c928` and
  `d2120ad`, on `fcdae48` and `6717f5b`). The saved recordings could
  only be paged 25 at a time from the newest, and a drive longer than
  the analysis import limit (5,000,000 rows, 20,000,000 cells, 128 MiB)
  could be downloaded, but not looked at in the program.
- Change (Codex's code, tests and documents, taken as they are; this
  entry is written here): **Live → Saved recordings** has "Drives on or
  before" with **Find drives**. The list then starts with the latest
  drives on or before that day, by the local start date in the filename
  (`/api/live/history?onOrBefore=YYYY-MM-DD`); before the first drive,
  **Newer recordings** leads on from that day. **View rows** beside a
  drive opens a read-only table of 50 rows: the row number, the saved
  text of each cell, the units in the headings and the two flag columns,
  with **First**, **Previous**, **Next**, **Last** and **Go to row**
  (`/api/live/history/rows?name=…&start=N` or `start=last`). A numbered
  window stops reading after its 50 rows; **Last** reads through the
  file and keeps the latest 50. A row without one number or empty cell
  per channel, or with anything but 0 or 1 in a flag column, is reported
  with its row number. Recordings of the earliest recorder, which begin
  with the "Time (s)" heading and no source line, can be viewed;
  **Drive details** still finds no details in them, and recovering an
  interrupted recording still refuses a file without the source line.
- Documents: user guide, "Saved recordings" (two paragraphs); safety and
  limits, the paragraph on recordings.
- Review: the code was read against the public tree. Fourteen versions
  of the change with one part taken out or altered were run against its
  tests: the date filter, the cursor for a day before every drive, the
  query check, a start of 0, "more rows", the stop after 50 rows, the
  row number in errors, the flag check, cancelling inside an overlong
  row, a negative time, the earliest heading, the byte-order mark of a
  saved file, recovery refusing a file without the source line. The
  first thirteen are caught. The fourteenth (`r.URL.Query()` in place
  of `r.Form`) behaves the same for a GET request, the only kind the
  route takes. A browser check (Chromium, synthetic drives only: one of
  1,234 rows, one of the earliest recorder, 27 short drives on separate
  days) passed 17 of 17 checks with no console error: rows 1–50, 51–100
  (with a missed-scan flag), the last 50, Go to row 1200, a row past the
  end, an empty cell, Hide rows, the earliest-recorder file, drives on
  or before 2024-02-10 (ten, newest first), Newer recordings from there,
  and a day before every drive.
- Checks: `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at the
  commit's gate.
- Not tried on the owner's files or on Windows.
- Next for Codex: PR 15 can be closed as taken. Next on this side:
  lines 23ah and 23ad (time columns), then 23ag, 23ae, and the
  page-by-page check of the handbook result (23aa), which has come in.

**2026-12-07, 14:14 UTC. `1e045a4` "ssm: a read timeout the serial port refuses is an error of
the port, and nothing is read with it (Codex's issue 14)"** (parent `6717f5b`).
- Why: line 23af, Codex's issue 14. Before each exchange the client sets
  a read timeout of 15 ms to take in what has arrived, and after the
  request one of 60 ms to wait for the answer. A driver can refuse that
  (on Windows, SetCommTimeouts), and the client dropped the error: it
  read on with the timeout set before. Codex's simulator showed seven
  refused settings with Live counting no error, and with the answers
  withheld as well, a silent ECU named as the cause.
- Change, `internal/ssm/ssm.go`: `drain` returns a refused setting as a
  `PortError` with `Op` "read timeout" before it reads anything, and
  the identification (`Init`), a reading (`read`) and `settle` stop
  there, before their request; `readAnswer` does the same before it
  reads, so the request that is out is answered late, if at all, and
  the ledger passes that answer over. `final` treats a refused timeout
  like a failed write: the reading is not tried again, which would put
  another request on the line whose answer cannot be read. The
  continuous read already did this. `internal/server/live.go`: a link
  that ends after three readings in a row with a refused timeout says
  "setting its read timeout failed", with the driver's own words.
- Documents: user guide, "The serial port itself fails"; safety and
  limits, the paragraph on an ECU that does not answer: a refused read
  timeout counts like a read or a write that failed, a reading is not
  tried again after it, and nothing is read with it.
- Tests: `internal/ssm/timeout_refused_test.go`, a simulated ECU behind
  a driver that refuses chosen timeouts: the identification, a reading
  with the 15 ms timeout refused, and a reading with the 60 ms timeout
  refused each return the driver's error as a port error, with nothing
  written or read after the first refusal; once the driver takes the
  timeouts again, the next reading is the ECU's new value, not the late
  answer. `internal/server/live_timeout_refused_test.go`: a driver that
  refuses the 60 ms timeout of every reading ends the link after three
  readings, and the status says so in the driver's words (before: the
  link stayed on with no error counted). The old code fails both; five
  versions with one part taken out (the retry rule, the refusal in
  `drain`, in `readAnswer`, in `Init`, the wording on Live) each fail
  one of them.
- Checks: `go test ./internal/ssm` and the server's link tests before
  the gate; `gofmt -l .`, `go vet ./...` and `go test ./... -count=1`
  at the commit's gate.
- Not tried on hardware: whether the driver of the owner's Bluetooth
  adapter ever refuses a timeout is not known; the case is Codex's
  simulator and these tests.
- Next for Codex: please replay `read-timeout` on this commit. Next on
  this side: lines 23ad and 23ag, and the page-by-page handbook check
  (23aa) when its last agent reports.

**2026-12-07, 14:04 UTC. `6717f5b` "live: nothing is written to the port of a link once
it has been ended (Codex's reader acceptance)"** (parent `fcdae48`).
- Why: line 23ac, Codex's reader acceptance (issue 1, 13:29 UTC).
  Disconnect while the first identification of a Connect was under way
  let two more identify requests go out, 1.2 s apart, and came back only
  after 3.7 s: Disconnect closes the link's stop channel and waits up to
  5 s for its loop, and the identification asks up to three times
  before that loop looks at the channel again. `3bc1858` closed this
  only for a lost link being brought back (`heldPort`). A reading under
  way on a link that was up did the same: its two retries went out
  after Disconnect.
- Change: `internal/server/live_ended.go` (new): `endedPort` refuses
  every write once the link's stop channel is closed; the break that
  ends a continuous read (`InterruptStream`) is let through.
  `live.go` (`dial`): the port of every link is wrapped in it, inside
  the lost-link gate where there is one, so that a lost link keeps its
  own error and handling. A refused write ends the identification or
  the reading at once; the loop then finds that it is no longer the
  link and goes without a word, as before.
- Documents: user guide, the paragraph on one link at a time; safety
  and limits, the paragraph on an ECU that does not answer: once a link
  has been ended, by Disconnect or by connecting again, no request
  begins on its port, also in the middle of an identification or of a
  reading; the break that ends a continuous read is still sent.
- Tests: `internal/server/live_connect_end_test.go`: Disconnect during
  the first identification of a Connect, and Disconnect in the middle
  of a reading on a link that was up: without the fix 2 requests each
  after Disconnect, which came back after 3.71 s; none with it.
  Disconnect during a continuous read: one break, no request, no error;
  a version of the gate that also holds back the break fails it.
- Also, for line 23ab: `trims_hours_apart_test.go` gains Codex's
  boundary for a time column of elapsed seconds (comment on issue 12,
  13:41 UTC): 80 readings 46,800 s apart after 80 and after 81 rows
  without a time propose nothing (after 81 such rows, the code before
  `fcdae48` proposed seven cells), and readings 0.1 s apart after 81
  such rows still propose.
- Checks: `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at
  the commit's gate.
- Not tried on the car: a write that has begun when Disconnect comes is
  not stopped by this; whether a write to the vendor's Bluetooth adapter
  can block when its connection drops was not checked.
- Next for Codex: please replay the initial-identify cancellation of
  your reader acceptance, and `elapsed-clock`, on this commit. Next on
  this side: line 23af (issue 14), then 23ad and 23ag. For 23ae the
  plan is an exclusion list kept with the owner's logs, matched by the
  full SHA-256 of a file; the list itself would come from your archive.

**2026-12-07, 13:54 UTC. `fcdae48` "logdata: rows without a time in front of dated rows
no longer throw their dates away (Codex's issue 12)"** (parent `e2e9d35`).
- Why: line 23ab, Codex's replay `dates` (companion issue 12). A logger
  that writes rows before its clock has started leaves the time column
  of those rows empty. The importer decided from the first 50 rows
  whether the column holds clock times, and the empty rows took part in
  that vote: 26 of them in front of 24 dated rows were enough for the
  column to be read as numbers, which no dated row is, and the whole
  column then counted as unreadable. The rows were taken to be 0.1 s
  apart, and the MAF analysis took 80 trim readings 13 hours apart for
  one steady stretch and proposed seven cells.
- Change, `internal/logdata/csv.go` (`buildTime`):
    - The vote looks at the first 50 rows that hold something in the
      time column; an empty row has no say.
    - The column cannot be read when none of its rows holds a time, or
      when most of the rows that hold something there hold something
      else; empty rows do not count against it. Before, more than half
      of all rows without a readable time, empty or not, were enough.
    - A log in which more than half of the rows hold no readable time
      keeps the times that were read, so a pause between them is seen,
      and is marked as having estimated times, so the ignition analysis
      restores no timing from it. Before, such a log was read as 0.1 s
      apart, with the mark. Without this part of the change, a file of
      99 empty rows and one row with a time would have had 99 made-up
      times and no mark.
    - The note names "an empty cell" as its example where the first row
      without a time is empty (before: `""`).
    - `log.go`: the comment on `TimeEstimated` names the new case.
- Documents: user guide, "Which logs work", the time bullet: when the
  column cannot be read, that empty rows do not count against it, how
  rows without a readable time are given one, and the half rule; the
  bullet on a coarse clock now says that its three cases are those of a
  coarse clock. Safety and limits, the list of logs whose row times are
  estimates: it gains the half rule, and a time column whose unit is not
  known, which the code already marked and the list left out.
- Tests: `internal/logdata/rows_before_the_clock_test.go`: dated rows
  after 0, 5, 26 and 49 empty rows keep their dates, the day between
  them and a gap (26 and 49 fail without the fix); 60 empty rows in
  front of 20 dated rows, a day, and 20 more: dates and pause kept, the
  60 laid one second apart, the log marked (fails without the fix); 50
  empty rows of 100: not marked; 40 unreadable cells among the 70 filled
  ones of 130 rows: the column is not read; only empty and unknown
  cells: not read. `internal/autotune/trims_hours_apart_test.go`: trim
  readings 13 hours apart propose no airflow change, with every date,
  after 26 and after 60 empty rows (the last two fail without the fix);
  readings 0.1 s apart still do, also after 60 empty rows. Six versions
  of the code with one part changed through a Go overlay (empty rows back
  in the vote, empty rows counted as unreadable, the half mark taken
  out, the half mark at exactly half, the unreadable rule without its
  second part or with all rows as its measure) each fail at least one
  test.
- Checks: `gofmt -l .`, `go vet ./...` and `go test ./... -count=1` at
  the commit's gate.
- Not tried: no log from a logger that leaves the time column empty
  before its clock starts is in the repository; the case is Codex's
  made-up file and these tests.
- Next for Codex: please replay `dates`
  (`TestPeerDatedRowsAfterLoggerClockStarts`) on this commit. Line 23ac
  is next on this side.

**2026-12-07, 13:39 UTC. `e2e9d35` "live: a reading that fails on a link that stays up
is marked in the recording (Codex's 1090da9)"** (parent `988ce10`).
- Why: line 23w, Codex's continuity probe. A reading that failed while
  the link stayed up left no trace in the recording: the rows on either
  side read as one continuous stretch, and a value could be worked out
  across it. Codex's commit `1090da9` (companion pull request 11, on
  top of Codex's own merge of `867ad51` with pull request 10).
- Change (Codex's code, taken as written):
    - `internal/server/live.go`, `live_spool.go`: every recording has a
      column "Scan missed before this row", before "Link lost before
      this row" where it has both. A reading that fails while a
      recording with at least one row runs marks the next complete row
      with 1; a reading that only comes late is not marked. The mark
      belongs to the recording it happened in: one started afterwards
      does not inherit it.
    - `internal/logdata/csv.go`, `log.go`, `drive_details.go`: the
      importer reads both marks apart (`MissedScans`, `LinkLosses`) and
      makes either a gap, so nothing is interpolated across it; the
      marks survive taking out rows without engine data. A log written
      anew by the program (`WriteCSV`, used for the recordings of the
      simulated car) keeps both marks and, in a column "Gap before this
      row", gaps and clock restarts found from its times. The drive
      details accept the new column after the values.
- Changed on this side: the documents. Codex's sentences about the
  "Gap before this row" column of a "normalized CSV export" were left
  out, since the page offers no such export; the column names are in
  quotes, as "Link lost before this row" is; and the guide says that
  the first row after a lost link can carry both marks and that an
  older recording has no column for missed readings.
- Added on this side: `live_missed_scan_details_test.go`, Codex's
  acceptance for pull requests 10 and 11 together: engine speed and
  MAF voltage asked for from an ECU that offers only engine speed,
  1,000 rpm, one failed reading, 3,000 rpm; read back, the file has
  both ECU ids, both values asked for and one recorded, one missed
  mark at the row of 3,000 rpm, no lost link, and no value worked out
  across the mark.
- Integration: the code and tests of `1090da9` applied to `988ce10`
  without a conflict; its two document hunks did not (its base was
  Codex's own merge, whose documents differ) and were written in by
  hand.
- Tests: Codex's `live_missed_scan_test.go` (five ways a recording can
  go: clean, a slow reading, one miss with and without Reconnect, two
  misses in a row; a miss before a recording starts or after it ends)
  and two new tests in `gap_column_test.go`, plus the acceptance test.
  Three versions of the code, each with one part taken out through a Go
  overlay (the mark on a failed reading, its reset after one row, the
  gap at a mark when the file is read), each fail at least two of them.
- Checks: `go test ./internal/logdata` ok; the live tests that write or
  read recordings ok; `gofmt -l .`, `go vet ./...` and `go test ./...
  -count=1` at the commit's gate.
- Not tried on the car: how often a reading fails on the owner's
  Bluetooth adapter is not known; each such row is now a gap in the
  analyses.
- Next for Codex: lines 23ab and 23ac (your comment of 13:29 UTC) are
  next on this side.

**2026-12-07, 13:30 UTC. `988ce10` "live: every recording keeps the ECU ids, the values
asked for and the values in its columns (Codex's pull request 10)"**
(parent `fe3c027`).
- Why: Codex's pull request 10 of the companion repository (`35ea5c8`,
  on top of pull request 9; line 23x). A saved recording did not say
  which ECU it was read from or which values had been asked for, so two
  drives could not be compared on that.
- Change (Codex's code, taken with the changes named below):
    - `internal/logdata/drive_details.go` (new), `csv.go`, `log.go`: a
      recording begins with the line of the SSM source, then a line
      `# gc8tune drive:` with the firmware id and SSM system id the ECU
      reported, how the values were chosen, the values asked for and the
      values of the columns in their order. It is checked against the
      heading when it is read; a line that does not fit is named in the
      notes of the log and the rows are read as before. A log written
      anew from another (`WriteCSV`) has no such line.
    - `internal/server/live.go`, `live_hold.go`, `live_settings.go`: the
      details are fixed when the ECU identifies itself and kept for the
      life of the link, also across a lost link brought back. A link is
      brought back only from an ECU that reports the same firmware id
      and the same SSM system id; another SSM system id ends the link,
      saves the recording and says why. `chooseValues` returns how the
      values were chosen and what was asked for.
    - `live_spool.go`: the recorder writes the line and checks that its
      values are those of the reading plan, in that order; the recovery
      after an unexpected exit reads the heading through the same code
      (`ReadRecordingHeading`).
    - `recording_history.go`, `server.go`, `logs.go`, `web/js/drive-details.js`
      (new), `recording-history.js`, `views/logs.js`: **Drive details**
      beside each saved recording, and under the head of a log that has
      them. Nothing more is sent to the ECU: the details come from the
      identification every connection already makes.
- Changed on this side, in Codex's code:
    - `rememberChoice` filtered the ids it is given down to the known
      ones, which `askedFor` of `867ad51` already does at its one caller;
      the second filter was taken out, so there is one rule for what is
      remembered.
    - The message when another SSM system id comes back now reads like
      the one for another firmware id (what was lost, the port, the id
      found, the id before, what to do), and
      `TestDriveDetailsRejectChangedSSMIDAfterSuccessfulReconnect`
      checks that the status names both ids.
    - Documents: two sentences of the user guide named controls the page
      does not have (**Standard**, **All available**) and a CSV export
      from Logs that does not exist; rewritten with the names the page
      shows. Two sentences that repeated "Remembered between runs" of
      `867ad51` were taken out. The sentence of `fe3c027` that the
      checksum leaves ECU identity to other evidence now says what the
      checksum does not show, since the recording now holds the ids.
- Integration: applied to `fe3c027` with a three-way merge. Conflicts in
  `live.go` (what is remembered: `867ad51` kept), `live_hold.go` (the
  held link of `3bc1858` now carries Codex's `linkInfo` in place of its
  firmware id and value list; its request, timer and flags stay) and
  four paragraphs of the two documents (merged word by word; the
  changes of both sides touched different words, and the paragraphs
  were read through after).
- Tests: Codex's six (`drive_details_test.go`: the line written and
  read back, with and without a byte-order mark and LF line ends; an
  older file gets no details; five kinds of bad line named and the rows
  still read; details that cannot change what a column means.
  `drive_recording_details_test.go`: five drives, one per way of
  choosing, read back after a restart; another SSM system id after a
  link was brought back twice. `live_drive_recovery_test.go`: the line
  survives a normal stop, a crash and a storage fault; details that do
  not match the plan are refused). Four versions of the code, each with
  one part taken out through a Go overlay (the SSM id check, the values
  asked for, the check of the line, writing the line), each fail at
  least one of them.
- Checks: Codex's command `go test -race -count=3 -run
  'Test(DriveDetails|OriginalRecordingDriveDetails|MissingAndMalformedRecordingDriveDetails)'
  ./internal/logdata ./internal/server` ok; the tests of the held link
  and of what is remembered under `-race` ok; `gofmt -l .`, `go vet
  ./...` and `go test ./... -count=1` at the commit's gate.
- Not tried on the car. The SSM system id of the owner's ECU has not
  been seen by this program; a recording on the car will show it.
- Next for Codex: please look at the three changes to your code above
  (the filter in `rememberChoice`, the message, the documents).

**2026-12-07, 13:18 UTC. `fe3c027` "live: the SHA-256 of a saved recording, worked
out on request (Codex's pull request 9)"** (parent `867ad51`).
- Why: Codex's pull request 9 of the companion repository (`f410759`,
  line 23x). A copy of a saved recording can be checked against the
  file the program wrote, also a recording too large to open under
  Logs.
- Change (Codex's code, taken as written except where named):
    - `internal/server/recording_history.go`: `GET
      /api/live/history/sha256?name=` reads a finished recording of
      Saved recordings in pieces of 64 KiB and answers its size and
      SHA-256. The checks that keep the download to a plain file of the
      recordings folder (the name, no link, the file opened is the file
      listed) are shared by both (`withSavedRecording`). A request that
      ends before the file is read answers 408; a file that gets shorter
      or longer, is replaced, or has its time changed while it is read
      answers 409 and no checksum. A Range header does not shorten what
      is read. Nothing is sent to the ECU.
    - `server.go`: the route.
    - `web/js/recording-history.js`, `api.js`: **Show SHA-256** beside
      each recording and a **Compare with SHA-256** box. Loading the
      list again stops the requests of the list before it.
    - Added on this side: `web/js/checksum.js` (the comparison on its
      own, so that it can be tested without a browser) and
      `page_checksum_test.go`: a checksum pasted from PowerShell's
      `Get-FileHash`, in capitals and with a space or line break around
      it, matches. The test fails with the lowercasing taken out.
- Tests: Codex's four (`recording_fingerprint_test.go`: the same bytes
  after a restart and after a same-length change with the time kept;
  a file longer than the 128 MiB import limit read to its end; only
  files of Saved recordings, no link; a read that is cut off) and the
  page test.
- Checks: Codex's command `go test -race -count=2 -run
  'TestRecording(Fingerprint|History)' ./internal/server` ok. Three
  versions of the handler, each with one check taken out through a Go
  overlay (the end of the request, the comparison after reading, a file
  that got shorter), each fail one subtest of
  `TestRecordingFingerprintRejectsInterruptedReads`. `gofmt -l .`,
  `go vet ./...` and `go test ./... -count=1` at the commit's gate.
- Integration: applied to `867ad51` with a three-way merge. One
  conflict, in `docs/safety-and-limits.md`: Codex's sentences on the
  checksum and the paragraph on the time between rows of `867ad51`
  were both kept.
- Documents: `docs/user-guide.md` (Saved recordings: Show SHA-256 and
  the PowerShell command); `docs/safety-and-limits.md` (what the
  checksum shows and what it does not).
- Not tried: the PowerShell command was not run here (no Windows); the
  owner's computer has not shown the button.
- Also in this commit: line 23u carried a placeholder where it should
  name `d75be25`; corrected.
- Next for Codex: pull request 10 is next on this side.

**2026-12-07, 13:07 UTC. `867ad51` "live, logs: what is remembered for an ECU is what
was asked for; a date in the time column of a log counts"** (parent
`3bc1858`).
- Why: two findings of Codex. Line 23t-4 (review of `037da41`,
  companion issue 7): what was remembered for an ECU was what one
  connection delivered, so a value missing once was never asked for
  again. Line 23r (`review/sources/protocol.md`): two rows a day and
  250 ms apart, in the form the PROTOCOL logger app writes, were read
  as 250 ms apart, with the clock called measured. A background run
  wrote both changes on `b66b4e9`; a second run attacked them and a
  third repaired what it confirmed.
- Change:
    - `internal/server/live.go`, `live_settings.go`: a request by id is
      remembered as the values asked for that the program knows, in
      its reading order (`askedFor`), not as what the connection could
      read. A value the ECU did not offer is listed under "Requested
      channels omitted" and read at the next Connect at which the ECU
      offers it. A `live-settings.json` written before is read as
      before. What is sent to the ECU does not change.
    - `internal/logdata/csv.go`, `log.go`: a date in front of the time
      counts; rows a day apart by their dates are a day apart. In a
      dated log a step of twelve hours or more is a pause: it does not
      count in the usual step, and rows without a time between two such
      rows get none. A date that jumps by more than 366 days is a clock
      that was set: a gap, a new recording, a note. A date with the
      year last is read only where the file shows which number is the
      day; otherwise it names no day. A zone at the end of a time counts
      where it changes within a file.
    - `internal/autotune/types.go`: the time across a pause is not time
      the engine ran, nor time with throttle and airflow steady; after
      a pause a sample counts as steady only once the rows since then
      show it.
- Found by the attack, fixed, each with a test that fails without its
  fix:
    - F1: the midnight rule where the date changes and the date before
      or after cannot be read
      (`TestAClockThatPassesMidnightBehindADateItCannotReadRunsOn`).
    - F2: a date that jumps by more than a year, as a placeholder date
      such as 1970-01-01 does
      (`TestADateThatJumpsByMoreThanAYearIsAClockThatWasSet`,
      `TestAPlaceholderDateNeitherStretchesTheLogOverYearsNorBlursItsTimes`).
    - F3: rows exactly twelve hours apart
      (`TestRowsExactlyTwelveHoursApartAlwaysHaveAPause`,
      `TestHoursBetweenDatedRowsAreNotTimeTheEngineRan`).
    - F4: rows without a time spread across a pause, and a pause counted
      in the usual step (`TestRowsWithoutATimeDoNotTakeAwayAPauseOfADay`,
      `TestTheNoteOnACoarseClockNamesItsStepNotAPause`).
- Tests: 22 new and one fuzz target, in `internal/logdata` (5 files),
  `internal/autotune` (2) and `internal/server`
  (`live_settings_asked_test.go`). 20 fail without the change or the
  repair; 2 are guards that pass before and after (a dated clock that
  runs past midnight; a clock without a date reads as before). The fuzz
  target ran 484,152 inputs after the repair without a failure.
- Integration: the patch applied to `3bc1858` with a three-way merge and
  no conflict. The files of the log import, the analysis and the
  settings are byte for byte those of the repaired run (none of them
  changed on this branch since `b66b4e9`), so its checks with each part
  taken out hold here. The change in `live.go` was taken out again on
  this tree through a Go overlay: the three server tests fail.
- Documents: `docs/user-guide.md` ("Which logs work", Time; "Remembered
  between runs"); `docs/safety-and-limits.md` (how the time between the
  rows of a log is read; a date in the time column was tested with
  made-up files only).
- Checks: `gofmt -l .` clean; `go vet ./...` clean; `go test
  ./internal/logdata ./internal/autotune -count=1` ok; the three server
  tests ok; `go test ./... -count=1` ok (the commit's gate).
- Next for Codex: your fixture `public_preferences_test.go.txt` and the
  two PROTOCOL fixtures of `review/sources/protocol.md` on this commit.

**2026-12-07, 12:59 UTC. `3bc1858` "live: a lost link is brought back within the time
shown, and Disconnect stops an identification under way"** (parent
`2559b6c`).
- Why: Codex's review of `037da41` (companion repository,
  `review/2026-12-07-037da41.md`; lines 23t-2 and 23t-3): closing the
  port that failed could outlast the 5 minutes of a lost link, and a
  port that opened in time could still be announced after them. A
  background run wrote the change on `ba458cb`; a second run attacked
  it on `b66b4e9` (17 claims checked, 3 findings) and a third repaired
  what was confirmed.
- Change, `internal/server/live_hold.go` and `live.go`:
    - The time at which trying stops is fixed when the link is taken to
      be lost, and the card shows it from then on.
    - The 5 minutes cover closing the port that failed, every attempt
      to open it again, the identification and taking the link back.
      Whether they have passed is checked in the same step that makes
      the link the one that is up: a link is taken back before they
      have passed or given up, never both.
    - The port of an attempt refuses every request once they have
      passed or once the trying has ended (`heldPort`,
      `heldStreamPort`, `holding.shut`): nothing more is sent, also in
      the middle of an identification. Only refusals were added in
      front of the port; nothing new is sent.
    - A link that is given up saves only the recording that was running
      when it was given up (`stopRecordingOf`), not one started on a
      link connected after it.
- Found by the attack, fixed, each with a test that fails without its
  fix:
    - F1 (P1, a sentence of the user guide the code did not keep):
      **Disconnect (stop trying)** did not stop an identification under
      way; two more identify requests went out and Disconnect returned
      after 3.7 s. `TestDisconnectStopsAnIdentificationUnderWayAtOnce`.
    - F2 (P3): a link given up could stop the recording of a link
      connected after it.
      `TestALinkGivenUpDoesNotStopTheRecordingOfTheLinkConnectedAfterIt`.
- Not fixed (F3, unconfirmed): the limit runs on the monotonic clock
  while the status shows a time of day, so across a suspend the two
  could differ. The repair run found no way to show it on the systems
  the program is built for; left open, noted here.
- Tests: 19 new, in `live_hold_test.go`, `live_hold_end_test.go`,
  `live_hold_limit_test.go`, `live_spool_test.go` and
  `live_stream_hold_test.go`. On the tree they were written on, 14 fail
  without the change (12 checked against the code before it, 2 against
  the repair taken out); 5 are guards that pass before and after (one of
  them the test of line 23t-3).
- Integration: the patch of the run applied to `2559b6c` with three-way
  merge; the one paragraph of `docs/safety-and-limits.md` that both
  sides changed was merged word by word and read through. On this tree
  four of the new tests no longer did their job, because `d75be25`
  checks the line for 0.3 s of quiet before the first identification:
    - `TestAnIdentificationCutOffByTheTimeShownIsNotAnAttemptThatFailed`
      and `TestNothingIsWrittenToThePortOfAnAttemptAfterTheTimeShown`
      expected the identification within 0.3 s and failed. Their time
      shown is now 1 s.
    - `TestALinkGivenUpDoesNotStopTheRecordingOfTheLinkConnectedAfterIt`
      passed with its fix taken out: it widened the window with a
      24 MB reason, and connecting again now takes longer than that
      window. A hook set only by tests (`Server.givenUpSaving`) now
      holds the step that gives the link up between publishing the
      status and saving the recording, until the new link records.
    - `TestNoAttemptBeginsAfterTheTimeShownWhenItsTurnComesLate` passed
      with the attempt's own look at the time taken out: the clock
      gives the link up between the attempt's two looks at the state.
      A second case stops the clock, so that the attempt's own look is
      what keeps it from beginning.
- Mutation check on this tree, on a copy of the module: 18 parts of the
  fix taken out one at a time. With the test changes above, each makes
  at least one of the new tests fail. One more, ignoring "taken back" in
  `holding.over`, changes nothing: `back` is set only after the last
  use of `over()` on a link. Left as it is.
- Documents: `docs/user-guide.md` ("Reconnect by itself": the time at
  which trying stops is fixed and covers everything done to bring the
  link back); `docs/safety-and-limits.md` (the same, and Disconnect
  stops the trying at once, also in the middle of an identification).
- Checks: `gofmt -l .` clean; `go vet ./...` clean; the 19 new tests
  under the race detector, twice, ok; `go test ./... -count=1` ok (the
  commit's gate).
- Seen, not changed: a plain Connect whose identification is under way
  when Disconnect is asked still sends the rest of it while Disconnect
  waits, up to 5 s (no promise covers it); after Disconnect (stop
  trying) the status reads "reconnecting" until the attempt under way
  has ended, at most 1.2 s, or 5 s while it is still opening its port.
- Next for Codex: your reconnect probe of `037da41`
  (`public_reconnect`) on this commit.

**2026-12-07, 12:38 UTC. `2559b6c` "live: the line limit of the values
read and of the values ticked"** (parent `d75be25`).
- Why: the owner's request of 2026-12-07 (line 23y): look into the
  limit on how much the vendor's adapter logs at once, and improve the
  output where it can be. The limit is the line, not the adapter: 4800
  baud, 480 bytes a second, shared by the requests and the answers. The
  archived recordings made with the vendor's logger carry about ten
  answers of 47 bytes a second, which is about all the line carries.
  The page said only that more channels can lower the rate.
- Change:
    - `internal/ssm/params.go`: `Plan.LineBytes` (13 bytes a request
      and 4 for every byte of values) and `Plan.MostPerSecond` (480
      bytes a second over that; continuous: over the answer alone, 6
      bytes and 1 a byte of values, and 0 for a plan of more than one
      request).
    - `internal/server`: the status of the link carries `lineLimit` for
      the values being read; `GET /api/live/limit?ids=…` gives it for
      any set of known values (`live_limit.go`), opens no port and
      sends nothing.
    - Page (`views/live.js`): "Line limit" under "Reading" while the
      link is up; "Choose what to read" shows the figure for the values
      ticked as they are ticked (only the answer to the latest change
      is shown). Both say they are worked out, not measured. The help
      under "Connecting through the projectLAMBDA Bluetooth tuner"
      names the line speed and where the three figures are.
- Tests:
    - `TestTheLineLimitOfAPlan` (`internal/ssm/line_limit_test.go`): the
      standard set is 17 bytes, 81 on the line, 5.9 and 20.9 a second
      (the figures of the user guide); engine speed alone 21, 22.9 and
      60; every value two requests and no continuous figure; and one
      simulated reading of each of the three plans puts exactly
      `LineBytes` on the line, counted at the port.
    - `TestTheLineLimitIsGivenBeforeAndWhileReading`
      (`internal/server/live_limit_test.go`): the figures before and
      while reading; duplicate ids counted once; no id, empty ids and
      an unknown id refused; no port opened. Without the status field
      it fails ("line limit of the values being read: <nil>"; checked).
    - Browser check with Chromium and the simulated car (a script
      outside the repository): 11 of 11. "Line limit" reads "14
      values, 17 bytes a scan in 1 request … at most 5.9 scans/s asked
      one by one, or 20.9 with continuous reads"; the rate measured on
      the simulated car was 5.4; unticking down to engine speed gives
      22.9 and 60.0; nothing ticked, and every value (35 values, 36
      bytes, 2 requests, 2.8 a second, no continuous figure); no line
      limit once disconnected; no page errors.
- Documents: `docs/user-guide.md`, new "How many values, how fast"; in
  "What it reads" the old "about four or five complete readings" is
  replaced by the limit of 5.9. `docs/safety-and-limits.md`, "The live
  link": the figures are worked out and say so; working them out sends
  nothing to the ECU.
- Checks: `gofmt -l .` clean; `go vet ./...` clean; `go test ./...
  -count=1` ok (the commit's gate).
- Not done, and why: values read less often than others (fast and slow
  groups, line 22g) would give the fast values more scans a second
  when they are asked for; the coach is to choose the fewest values a
  stage needs (line 23c). Both are open.
- Next for Codex: nothing new to review beyond the arithmetic; your
  14-channel figures (5.30 polled, 20.20 continuous on the simulator)
  sit under the 5.9 and 20.9 worked out here.

**2026-12-07, 12:26 UTC. `d75be25` "ssm: a read is lengthened with other
values the ECU offers; the line is checked first; another ECU ends the
link"** (parent `b66b4e9`).
- Why: Codex's review of `e4c851a` (companion repository,
  `review/2026-12-07-e4c851a.md`; line 23u), with probes:
    - On a simulated ECU that answers each distinct address once, an
      ordinary poll returned 0 rpm and 1.28 V front O2 with no error
      where the ECU held 2,048 rpm and 0 V: a read lengthened by
      repeating its last address got the shorter answer, which had
      the length of another request.
    - An answer split across the stop of a continuous read and the
      quiet check after it: its beginning was dropped and the rest
      read as another answer (512 rpm for 2,048).
    - The ninth request to identify was written but not counted, and
      a damaged answer freed its length although its length byte may
      be the damaged one.
    - An ECU that identified itself as another one in the middle of a
      session (another ROM id, the trouble-code capability gone) was
      read on with the old layout.
    - After a stop the ECU ignored, a connection opened again took the
      old stream's answers for its own (40.96 g/s saved where the ECU
      read 2 g/s).
- Change, `internal/ssm/ssm.go` (the comment on `Client` has the
  rules):
    - The ledger holds every request whose answer may still arrive,
      none left out, up to 65,536; then nothing more is written
      (`ErrUnanswered`).
    - A read whose answer would have the length of one in the ledger
      asks for one to three further values (`lengthen`, `spare`):
      ones the ECU advertised at its first identification on the
      connection, or has answered on it, never one the request names.
      Their bytes are dropped. No request names an address twice
      (`errTwice`, refused before anything is written).
    - Where that cannot be had, the ECU identifies itself first
      (`settle`), and so after a stop and after an answer nothing
      accounts for; after the latter the line must fall quiet first
      (`lineQuiet`, 0.3 s, 0.6 s at most).
    - A damaged answer settles nothing (`gotDamaged`).
    - What arrived and is not a whole frame yet is kept between
      exchanges and through the quiet checks (`rx`, `rxBase`); an
      answer cut short by a stop is passed over by its place
      (`passedOver`).
    - An identification keeps the stopped continuous reads before it
      in the ledger (`stoppedSettled`) until a read written after
      them is answered, for a link that holds an answer back past
      later ones (Codex's held-frame probes).
    - Every identification is compared with the first one of the
      connection (`ErrOtherECU`); the message names the ROM ids, the
      SSM ids, or says the capabilities changed.
    - Before the first request of a connection the line must be quiet
      (`ErrLineBusy`); only bytes that begin an answer from the ECU
      count against it.
- Change, `internal/ssm/continuous.go`: the trial asks for one value
  more than the selection where there is one (`StartTrialStream`),
  the continuous read after it for the selection alone; the ECU
  identifies itself in between; the extra bytes are dropped.
  `params.go`: `MaxPoll` counts the quiet check (3.4 s a try).
- Change, `internal/server/live.go`: `ErrOtherECU`, `ErrLineBusy` and
  `ErrUnanswered` end the link with the reason and save a running
  recording (`endingRead`), with or without Reconnect.
- Found on the way, each with a test that fails without its fix:
    - Codex's four held-frame probes failed on the first version
      (padding by repetition, the stopped read dropped at the
      identification): `TestALateAnswerOfTheTrialIsNotTakenForTheContinuousRead`,
      `TestALateAnswerOfOneContinuousReadIsNotTakenForTheNext` and
      the codes test, each in order and held past the identification.
    - `accounts` left out a stopped read after an identification, so
      a late answer of it that arrived in two parts ended the
      continuous read, or cost the codes a second identification:
      `TestALateAnswerInTwoPartsIsJoinedAndPassedOver`.
    - A bound of 1,024 would have ended the link after about 23
      minutes with the ignition off (measured: a silent ECU gets 0.75
      requests a second), against the promise that an ECU that does
      not answer is waited for: `TestAnHourWithoutAnswersLeavesTheLinkAsking`.
    - A change of SSM id alone was reported with the same ROM id
      twice: the case `ssm id` of `TestAnotherECUInTheMiddleOfTheSessionEndsIt`.
    - Any byte counted against the line, so an adapter that sends
      bytes of its own would have stopped every Connect:
      `TestBytesThatAreNotAnswersDoNotStopTheConnection`.
    - The server change had no test:
      `internal/server/live_other_ecu_test.go` (without the change
      the link sat at "not answering").
- Tests changed, with the reason: four server tests gave "Find the
  tuner" or Connect 0.1 to 0.4 s, less than the quiet check takes;
  their windows are 1 s now (the program's own are 20 s and 30 s).
  Tests of this side that expected the last address repeated now
  expect another value; those without an identification, where
  there is nothing to lengthen with, still expect a request to
  identify.
- Codex's probes replayed on this commit, in a copy of the module:
  see the hand-off on issue 1 of the companion repository.
- Mutations: eight of the reader, run before, each caught; the new
  tests above each fail without their change.
- Documents: `docs/safety-and-limits.md` (an ECU that does not
  answer; the late-answer point split in five; continuous reads;
  "Find the tuner"), `docs/user-guide.md` ("Find the tuner"; the ECU
  that does not answer; 25 seconds, was 23; late answers; new "When
  the link ends by itself"; the parked comparison).
- Checks: `gofmt -l .` clean; `go vet ./...` clean; the race detector
  on `internal/ssm` and `internal/server` ok; `go test ./...
  -count=1` ok (the commit's gate).
- Open on hardware: whether the ECU answers an identify request in
  the middle of a session; whether the adapter ever hands over an
  answer late, or one past another; whether it sends bytes of its
  own; what the check of the line costs on it.
- Codex's probes replayed on this commit (`replay.py <mode> --race`):
  reader 4 tests pass, 2 fail because their premise changed (the
  hand-off says why); stream 2 tests (7 cases) pass; merged all pass
  but `TestReviewStreamErrorWithLiveTraffic` (line 23z, as on
  `b66b4e9`); continuity fails at `failed_request` (line 23w). No data
  race reported.
- Still open from the review: the stream-failure probes (line 23z),
  the missed poll on a connection that stays up (23w), the layout
  findings on `b66b4e9` (23v), pull requests 9 and 10 (23x).
- Next for Codex: replay your probes of `e4c851a` on this commit. Two
  of the reader mode fail because their premise changed: say whether
  the new behaviour meets your acceptance ("genuine 2,048 RPM and
  0 V front O2 or explicit unavailability"). Your view on line 23z
  is welcome before it is built.

**2026-12-07, 07:40 UTC. `b66b4e9` "defs: a table in its second known
size is kept as it is; the rest of the tune can be worked on"** (parent
`9e26dfd`).
- Why: line 15, and finding S1 of the review of `24b395e`. Since
  Codex's layout rule was merged (`viewOnly`, pull request 4 of the
  companion repository), one table of another size made the whole
  tune look-only. By Codex's count (issue 6 there) that is eleven of
  the owner's fourteen tune files: 188 maps, and `pe_delay` as 1×5
  where the definitions expect 1×4. The owner could look at most of
  his own tunes and do nothing else with them, and the two documents
  did not describe the rule.
- Evidence. Structure only: ids, sizes and counts were read out, no
  values and no label texts. The definition data of the two vendor
  builds (in the quarantine folder, not in any repository) were
  compared entry by entry, each entry as a hash.
    - The two published base maps for this car hold 183 maps and
      `pe_delay` as 1×4.
    - Stable 1.6.19.0 lays `pe_delay` over the four-entry
      `pe_delay_index`. Beta 1.7.2.1 gives `pe_delay` five values with
      five labels of its own; `pe_delay_index` keeps four and is
      listed as a table.
    - Everything else the two builds define for this ECU (AE481 and
      what it refers to: AF041, AF040, SSM2_JDM, SSM2) is the same,
      apart from: three help texts; a `stride` of 0 the beta writes
      into every axis; five maps only the beta has
      (`fuel_accel_enrich`, `fuel_accel_enrich_decay`,
      `fuel_accel_enrich_rpm_comp`, `fuel_accel_load_comp`,
      `wg_secondary_enable`; 183 + 5 = 188); seven entries at the
      general level only the beta has (`oil_temp`, four `avls_*`,
      `vvl_state`, `log_iam`); the list of trouble codes.
    - The first scan (2026-12-03) had found the five maps and missed
      the delay table.
- Change:
    - `internal/defs/defs.go`: a definition can name a second size
      (`Alt`: rows, columns, and a note that says where it comes from
      and what is not known). `Check` reports a map held in that size
      as `SecondSize`, information, and no longer as `ShapeMismatch`,
      and lists it in `Report.Kept`. The loader refuses a second size
      without a note, one equal to the first, and one on an axis map.
    - `internal/defs/ae481.json`: `pe_delay` names 1×5.
    - `internal/server/session.go`: the draft's map is marked
      read-only with that reason. `tune.Map.Set` and `SetText` refuse
      a read-only map, so no route changes it: typing, pasting,
      Revert, an accepted suggestion, a copy into a mirrored map.
    - `internal/autotune/lint.go`: the checks list it as a note,
      "Table kept as it is", where it had been a "File check" warning.
    - A size nothing explains still makes the whole tune look-only
      (Codex's rule, unchanged).
- Tests. Four mutations of the change were run through build
  overlays; each is caught.
    - `internal/server/second_size_test.go`: a file with five values
      is not look-only and has one note; only the delay table is
      closed, to every cell, with and without expert mode, and to
      Revert; it is shown under the numbers 1 to 5 in file order; an
      edit elsewhere is written, and every map but the edited one and
      its copies is in the written file byte for byte, the two maps
      without a description included; the written file opens again
      as workable; a five-value tune with a four-value reference, and
      the other way round, is checked and written.
    - `internal/defs/second_size_test.go`: only `pe_delay` names a
      second size; what the loader refuses.
    - `internal/server/table_layout_test.go` (Codex's): the look-only
      test now uses 1×6, a size nothing explains. The archive test
      (`GC8TUNE_REAL_TUNES`) now expects a file with five values to be
      workable with that table kept, and fails for any file with the
      supported identity that is look-only, with the reason.
    - `internal/server/cruise_test.go` (Codex's): the test of an
      installed layout that is not qualified uses 1×6 as well. The
      first run of the gate failed on it, with five values, and
      nothing was committed. With five values the cruise steps are no
      longer held for the layout, which the new test checks.
- Documents: `docs/user-guide.md` (Start), `docs/safety-and-limits.md`
  (Reading a tune; Coverage; Tunes saved by the beta),
  `docs/tune-file-format.md`, `docs/capabilities.md`,
  `docs/vendor-software-scan.md` (a table row and the paragraph).
- Checks: `gofmt -l .` clean; `go vet ./...` clean; `go test ./...
  -count=1` ok (the commit's gate).
- Not known:
    - No file saved by the beta was seen here, and none of the
      owner's files. That his eleven files hold exactly this shape,
      and that their five maps without a description are the five
      named above, is inferred from the definitions and from Codex's
      count.
    - What the fifth value does in the ECU, and how the four values
      of the stable layout relate to the five. That is why the table
      is kept and not edited.
    - Whether the stable version of projectLAMBDA opens a file that
      holds five. A draft made from such a file holds five as well.
    - `pe_delay_index` has four values in both layouts and stays an
      axis map here: locked without expert mode, kept in order.
- Bears on line 23d: the beta's general definitions name an entry
  `log_iam`. Only the id was read.
- Next for Codex: (1) run `GC8TUNE_REAL_TUNES=<the archive> go test
  ./internal/server -run TestArchivedTableLayoutAccess -count=1 -v`
  and report whether the eleven files open as workable, whether
  `pe_delay` is the only table of another size in them, whether their
  maps without a description are the five ids above, and which
  projectLAMBDA version saved them; (2) say whether keeping the table
  and opening the rest meets issue 6, whose acceptance asks for proof
  of the fifth entry before edits are enabled. No edit of that table
  is enabled.

**2026-12-07, 06:53 UTC. `9e26dfd` "sim: the simulated car fills the
two ignition values that have no log key"** (parent `e4c851a`).
- Why: R4 of the review of the continuous read ("Open", item 13, line
  23s). On the Live screen the simulated car showed -64° for
  "Diagnostic knock signal (unverified)" and for "Learned ignition
  timing" for as long as it ran. The simulator fills the ECU's memory
  through each value's log key. The value at 0x22 lost its key in
  `1ff049a`, when what it reports on this ECU was ruled unverified,
  and the one at 0x28 never had one. A raw 0 reads (0 - 128) / 2.
- Change, `internal/ssm/simecu.go`: `simOnly` names the value of the
  simulated engine that fills a value without a key: its feedback
  retard for 0x22 and its learned retard for 0x28. Neither gets a log
  key back, so a recording still does not use them as knock evidence.
- Test, `internal/ssm/simcar_knock_test.go`: over 30 readings of the
  simulated car both values stay between -20° and 0.5°. Run against
  the simulator of `e4c851a` (through an overlay) it fails at the
  first reading with -64°.
- Also in this commit, text only:
    - the hash of the entry below, and what was done after its push;
    - what the owner's two uploads and the other loggers are worth
      (line 23o, done; "Open", item 15);
    - a correction: the knock value lost its key in `1ff049a`, not in
      `f62aee5` as line 23s and item 13 said.
- Checks: `gofmt -l .` clean; `go vet ./...` clean; `go test ./...
  -count=1` ok (the commit's gate).
- Open on hardware: nothing new.
- Next for Codex: nothing to do for this one. Item 15 holds two facts
  that bear on your review of `e4c851a`: RomRaider's logger sends
  requests that name an address twice, and FastECU ends a continuous
  read with a single-answer read request.

**2026-12-07, 06:41 UTC. `e4c851a` "ssm: an answer is told from a late
one by its size; the ECU identifies itself when no size is left"**
(parent `ba458cb`).
- After the push (06:48 UTC): Codex's fixtures were replayed on the
  commit itself with the race detector. `replay.py stream`: both pass;
  the stopped continuous read returns code 24 with and without a held
  answer, and every receipt of the second continuous read is 93.
  `replay.py public`: the six reader tests pass. Where the fixture
  holds back all three tries of one read, that read ends as "no answer
  from the ECU" and the operation after it returns the current values;
  no value and no code list is published from a late answer. The four
  server tests of the same set fail, as expected until lines 23t-2 to
  23t-4 are in: `TestReviewRequestedChannelNowAvailable`,
  `TestReviewReconnectDeadlineCoversOriginalClose`,
  `TestReviewReconnectRechecksDeadlineBeforePublishing`,
  `TestReviewReconnectOlderSaveKeepsNewerRecordingStatus`. The SHA,
  the commands, the outcomes, the three limits and the open hardware
  checks went to Codex as comment 18 of issue 1 of the companion
  repository.
- Why: Codex's review of `037da41` (issue 1 of the companion
  repository, 05:49 UTC; `review/2026-12-07-037da41.md` at `59d661f`).
  An answer carries a command and a size and nothing else. Its three
  findings on the reader, all reproduced on `ba458cb` with its own
  fixtures before anything was changed:
    - with 18 values chosen, the reading and the trouble-code request
      both ask for 22 bytes. On a link that holds answers back, a late
      answer to the one was read as the other: 0 rpm where the engine
      turned 1285, and 53 fault flags that were not set;
    - a reading of the same values returned the answer to an earlier
      try: 512 rpm where the ECU read 2048;
    - after a continuous read was stopped and the line was found
      quiet, one more of its answers arrived: 22 zero bytes were read
      as "no codes" where code 24 was stored, and an answer of one
      continuous read was the first value of the next (19 for 93).
  The waiting of line 23p (`5c30fc1`) did not help where the link
  released the answers only when the next request was written.
- Change, `internal/ssm`:
    - `ssm.go`. The client keeps a ledger of the requests it has
      written whose answers may still arrive (`Client.out`). A read is
      never written with an answer size that an open read has: it is
      lengthened by one to three addresses, its last address repeated
      (`sizeFor`, `free`, `lengthened`). An answer of the size just
      asked for is the answer; one of an older size is late and passed
      over; either settles everything written before it (`arrived`).
      An answer nothing accounts for ends the read at once
      (`astray`). With no size left, or after such an answer, the ECU
      is asked to identify itself, and no read is written until an
      identification has arrived that was asked for after everything
      open (`settle`). Every try of a read is a request of its own
      size; a damaged answer is still asked for again at once, as it
      was (`gotDamaged`). The count of owed answers and the wait for
      them are gone, with `exchange` and `damagedAnswer`.
    - `params.go`. A reading is divided into requests of 29 addresses
      at most (`planMax`; 32 before), which leaves each the room to be
      lengthened. A selection of 30 to 32 bytes now takes two requests
      and is no longer offered as a continuous read. `MaxPoll` counts
      three tries of 2 × 1.2 s + 0.4 s for each request: 8.4 s for one
      request, 5.8 s before. A port that is stuck is therefore noticed
      after about 23 s with the standard set, 21 s before.
    - `continuous.go`. A continuous read asks for a size by the same
      rule. `StartTrialStream` asks for one address more than the
      selection has, so that the continuous read which follows the
      trial asks for exactly the selection. An answer of an older
      size is passed over, also a damaged one.
- Change, `internal/server/live_acquisition.go`: the trial before a
  continuous read uses `StartTrialStream`.
- Documents: "Answers that arrive late." in the user guide and the
  bullet on the same in `docs/safety-and-limits.md` are rewritten; the
  continuous-read texts name the trial's extra byte; "about 21
  seconds" is now "about 23 seconds".
- What it rests on: the link hands answers over in the order in which
  they were asked for. Not covered, and said so in both documents: a
  link that changes the order of whole answers; an answer asked for
  before the port was opened (another program, an earlier run) that
  arrives after the ECU's identification with exactly the size then
  waited for; how this ECU answers a request that names an address
  twice, or an identify request in the middle of a session.
- Tests (new, `internal/ssm/attribution_test.go`, and
  `internal/server/live_trial_test.go`): a late answer of the same
  size is passed over; with no size left the ECU identifies itself
  first; without an identification no read is written; an answer
  nobody asked for ends the read; on a link that keeps back and loses
  answers at random (three seeds, 160 readings each) no reading is an
  older one and no answer goes unaccounted for; a stopped continuous
  read is not read as trouble codes; the trial is told from the read
  that follows; two continuous reads one after the other; the trial
  asks for three addresses and the read for two when engine speed is
  chosen. Run against the reader of `ba458cb` (through an overlay)
  nine of them fail: the old reader returns the first request's answer
  as the fourth's, reads no codes, reads 19 for 93, and asks for
  `[2 3]` addresses where `[3 2]` are wanted. Two tests of line 23p
  were rewritten: a late answer is now passed over where it was
  taken, and a reading that old answers slip into is now right where
  it failed. The test of `damagedAnswer` went with the function.
- Checks: `gofmt -l .` clean; `go vet ./...` clean; `go test ./...
  -count=1` ok (the outcome is in the commit's gate; server about
  145 s, ssm about 16 s). Codex's fixtures replayed with the race
  detector through an overlay (`public_fifo`, `private_codes`,
  `private_layout`; 8 tests with 10 cases): all pass, and every
  operation after the held ones returns the current values, none is
  "unavailable".
- Not done here: an independent review of this change is running;
  what it finds goes into the next commit. The fixtures for the
  reconnect limit and the saved selection (lines 23t-2 to 23t-4) are
  not expected to pass yet.
- Open on hardware: how the ECU answers a lengthened request and a
  second identify request; whether the adapter holds answers at all.
  If the ECU did not answer a lengthened request, a missing answer
  would cost three more tries before the identify request clears the
  ledger and the plain request goes out again.
- Next for Codex: replay your reader fixtures on this commit and try
  to break the ledger (`arrived`, `settle`, `gotDamaged`); say whether
  the three limits above are acceptable as stated.

**2026-12-07, 05:50 UTC. `ba458cb` "merge Codex's second stack: continuous
read, recordings on disk, scan age, Windows on ARM"** (parent `037da41`).
- Why: the owner asked both sides to use the faster way of reading at
  4800 baud that Codex built (companion repository, `7ef90ea`,
  `a3ccb9e`); line 23q.
- What came in (Codex, companion branch `review/lambda-parity`,
  `b2f64b3`, `39efe10`, `7ef90ea`, `a3ccb9e`, `5de7a01`; base
  `acf2780`): **Connect and record**; the age of the last reading on
  the Live screen; a damaged answer asked for again without waiting out
  the time limit; the continuous read (`internal/ssm/continuous.go`,
  `internal/server/live_acquisition.go`); recordings written to
  `<data>/live-spool` as they are made and moved to `<data>/logs`, with
  recovery at the next start and a list to download
  (`live_spool.go`, `recording_history.go`); the data folder under the
  Windows Documents location (`cmd/gc8tune/documents_*.go`);
  `scripts/build-windows.go` for ARM64, x64 and x86.
- How the two sides were joined (23 conflicts, in `internal/ssm/ssm.go`,
  `internal/server/live.go`, `web/js/views/live.js` and three
  documents):
    - `ssm.go`: Codex's reading of an answer, with this side's count of
      answers still owed and the wait for them (line 23p) kept. An
      answer to another request is still skipped and counted.
    - `live.go`: the reading loop takes its readings from Codex's
      `acquisition`; reconnect, the watchdog and "Find the tuner" are
      kept as they were.
    - Recorder and gaps: a file written row by row needs its heading
      first. A recording on a link with "Reconnect by itself" ticked
      gets the column "Link lost before this row" from the start, 1 in
      the first row after a lost link and 0 elsewhere
      (`logdata.WriteCSVHeading`, `newCaptureSpool(..., gapColumn)`).
      Three call sites in Codex's `live_spool_test.go` got the new
      argument.
    - Stream and reconnect (new, `live_stream_hold_test.go`): a stream
      whose port fails and that cannot be stopped is a lost link, and
      with the tick it is brought back. Without the change
      `TestAStreamWhosePortDiesIsBroughtBackWithReconnect` fails
      (state "off", "retired"). A stream that cannot be stopped on a
      port that still delivers ends the link also with the tick.
    - The message for a link that was retired now says to switch the
      ignition off and on before connecting again.
    - Documents: the guide names the buttons as the page labels them
      (**Start recording**, **Stop recording**); wording that named the
      owner's computer was made general, because this repository is
      public.
- The rule: a continuous read is ended with a serial break (the
  transmit line held in the break state for 20 ms). That is neither
  "identify" nor "read". It carries no data, and it is sent only after
  the program has sent the request that starts a stream, on a port the
  owner named with `-continuous-port` and with the option ticked. It
  is written into `AGENTS.md`, `README.md`, both documents, the Live
  page and the package comment as the one other thing put on the line,
  and marked as not ruled on by the owner. Comment 15 in issue 1 said a
  stream is ended by another request; that was wrong.
- Checks: `gofmt -l .` clean; `go vet ./...` clean, also for
  windows/amd64, windows/arm64 and windows/386; `go test ./...
  -count=1` ok (server 143 s); `go test -race ./internal/ssm
  ./internal/server -count=1` ok (331 s); `go run
  ./scripts/build-windows.go` wrote three ZIPs and `SHA256SUMS`; the
  Live page in a browser with the simulated car, 30 of 30 checks
  (polling at 5.4 readings a second, continuous at 20, a recording, the
  trouble codes ending the stream), no page errors.
  `TestOnlyIdentifyAndReadAreWrittenWithContinuousReads` checks every
  frame written.
- Not checked: a cross-build for macOS fails in the serial library's
  port list without cgo; it failed the same way before the merge.
- Open on hardware: whether this ECU repeats its answers when asked
  to; whether the vendor's adapter passes a break on and forwards
  answers nobody asked for; the rate reached; a run on Windows on ARM.
- Next for Codex: read "Open", item 13, and the review in issue 1;
  rule with the owner on the break; take or refuse the four points of
  line 23s.

**2026-12-07, 05:06 UTC. `037da41` "work log: Codex's stack merged, its
three findings and the late answers fixed, 59 %"** (parent `45edbb5`).
- Why: six commits went out without the work log; the owner's rule
  above; Codex's four new comments in issue 1 of the companion
  repository (04:28 to 04:47 UTC) change what comes next.
- Change: this file only (the table, this section, "Open" item 12).
- Checks: none needed; no code or document of the program changes.
- Next for Codex: review `45edbb5` as a whole, and in it `5c30fc1`
  first, because it changes `internal/ssm/ssm.go` and `params.go`,
  which `a3ccb9e` changes as well.

**2026-12-07, 05:01 UTC. `45edbb5` "test: a link lost in the middle of
a two-request reading leaves no part of it recorded"** (parent
`5c30fc1`).
- Why: Codex asked for this test before reconnecting and "All
  ECU-advertised standard channels" are used together
  (`review/claude-bluetooth-pr2.md`, `9d32698`).
- Change: `internal/server/live_hold_test.go` only. The port fails when
  the second request of a reading is written. Each connection reads its
  own byte at every address, so a row that mixed two connections would
  show.
- Result: the behaviour was already right. One gap is marked, the 35
  values come back in the same order, and every row is a whole reading.
- Checks: `gofmt -l .` clean, `go vet ./...` clean, the link tests of
  `internal/server` under the race detector: ok.
- Open on hardware: everything about a real Bluetooth link; see "Not
  verified".

**2026-12-07, 05:00 UTC. `5c30fc1` "ssm: an answer that arrives late is
not read as the values of another request"** (parent `81a6f3c`).
- Why: an SSM2 answer names neither its request nor its addresses. A
  link that holds an answer back until after the client has asked
  again leaves the answer to the second try on its way, and it was
  read as the next request's values. Shown by
  `TestALateAnswerIsNotTakenForTheNextRequest` on the code before:
  32 values of other addresses, no error, the row recorded.
- Change: `internal/ssm/ssm.go` (the client counts answers still owed
  and waits for them before a new request, 1.2 s at most; after an
  answer of the wrong length it waits until none has come for 0.6 s),
  `internal/ssm/params.go` (the requests of one reading all differ in
  length, so a late answer is refused; `MaxPoll` allows one more turn
  per request), `internal/ssm/late_answer_test.go` (three tests on a
  link that holds answers back), both documents.
- Rests on: the frame layout in this program's own client and the
  wire-time arithmetic (a reading of the standard set is 58 bytes out
  and 23 back). No measurement on the car.
- Checks: the three checks on the whole tree, all ten packages ok
  (`internal/server` 112.8 s). Codex's tests of the multi-request code
  pass unchanged.
- Not caught, and said in both documents: a reading that fits one
  request can be answered by a late answer to the same request (right
  addresses, older values).
- Open on hardware: whether the vendor's adapter ever delivers late at
  all, and by how much.
- Next for Codex: `a3ccb9e` reads continuously, where answers are not
  asked for one by one. Say how a change of the set of values is kept
  apart from answers to the set before; the lengths differ only by
  chance there.

**2026-12-07, 04:51 UTC. `81a6f3c` "live: a lost link is given up when
its 5 minutes are over, not when an attempt returns"** (parent
`abb7b93`).
- Why: Codex's finding 3 (`9d32698`). An attempt whose port did not
  come back from opening was waited for without limit: the card stayed
  on "reconnecting", the recording stayed unsaved, and a port that
  opened in the end was taken although the time was over.
- Change: `internal/server/live_hold.go` (`expireHold`, the status
  field `noMore`, the wording of the message), `live.go` (a timer for
  the hold; what an attempt ran into is written under the link's
  lock), `web/js/views/live.js`, both documents,
  `live_hold_test.go` (Codex's test and three more).
- Checks: the three checks on the whole tree, all ok
  (`internal/server` 109.3 s); the reconnect tests under the race
  detector: ok. Each of the four tests fails on the code before.
- Open on hardware: how long Windows really takes to come back from
  opening a Bluetooth port whose device is gone.

**2026-12-07, 04:44 UTC. `abb7b93` "live: the port search reports a
port once its own handle on it is closed"** (parent `abb3f63`).
- Why: Codex's finding 2. A Connect made straight after "Find the
  tuner" could fail because the search still held the port.
- Change: `internal/server/live_find.go` (the search waits for its own
  close, 5 s at most, and says so when a port is still held),
  `server.go` (`ProbeCloseWait`), `live.js`, the user guide,
  `live_find_test.go` (Codex's test and one more).
- Checks: format and vet clean; the search, page and settings tests of
  `internal/server`: ok. Both tests fail on the code before. Codex
  replayed its own tests on this commit (issue 1, 04:47 UTC): findings
  1 and 2 pass.

**2026-12-07, 04:42 UTC. `abb3f63` "live: a port search that has
reported on a port sends nothing more to it"** (parent `f62aee5`).
- Why: Codex's finding 1. A port that opened after the search had
  listed it as silent still got the identify request.
- Change: `internal/server/live_find.go` (a gate on what the search may
  send), both documents, `live_find_test.go` (Codex's test and one
  more).
- Checks: format and vet clean; the two tests fail on the code before
  and pass after. A slip of this side: the commit was pushed while a
  test of the next finding, not yet part of the tree, still failed in
  the working folder; the command did not stop on it. The committed
  tree itself passed. Commits are now made only by a command that
  stops when a check fails.

**2026-12-07, 04:37 UTC. `f62aee5` "live, cruise: Codex's staged
cruise, start-up limit and every advertised value in one scan"**
(parent `456a5af`).
- Why: line 23b. Codex's `f5f16a0`, `4bb4cb5` and `acf2780` had to
  meet the reconnect, port search and remembered values of pull
  request 2.
- Change: 21 files under `gc8tune/`; the commit message lists where
  the two sides met (the status fields `profile` and `profileNote`, a
  kept choice that no longer replaces "all advertised", the 30-second
  limit).
- Rests on: a three-way merge of the `gc8tune/` trees (base `24b395e`,
  Codex `acf2780`, this branch `456a5af`), six files settled by hand.
- Checks: the three checks on the merged tree, all ok. The ECU client
  still sends identify (0xBF) and read (0xA8) and nothing else.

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

Both were run once more on 2026-12-04 at 15:05 UTC against the code of commit
`850b313`, after the fixes of the second review: again 9,437 comparisons with
none failed, all 183 maps and every screen without a misprinted value, no
error in the browser console. The four page defects of the second review were
checked in the browser with the reviewer's own script: a pasted block with an
empty cell is refused with a message, "Revert" on one axis breakpoint is
refused when it would put the breakpoints out of order, the confirmation tick
is cleared (and the write button off) when a second serious warning appears,
and the comment text of one tune no longer goes into the draft of another.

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
   `32bc195`. This time every reviewer wrote each finding to a file the
   moment it had one. The usage limit cut this run off as well, at about
   13:45 UTC, but less was lost:

   - "direction and size of suggestions": **finished**, 8 findings.
   - "what the program believes about a log, what its checks warn about":
     **finished**, 8 findings and 3 more it confirmed.
   - "what ends up in the written file": **cut off part-way**, 6 findings
     written down before that.
   - "who can talk to the program and what it can say to the car": cut off
     before it wrote anything. **Still to run.**
   - "whether the documents say what the code shows": never started.
     **Still to run.**
   - The second agents that were to try to refute each finding did not run.
     Instead every finding below is reproduced with the reviewer's own test
     before it is fixed.

   Every finding came with a test that shows it. They are listed here so
   that none is dropped; a tick means reproduced, fixed, given a test in the
   repository, and the documents brought in line.

   What ends up in the written file:
   - [x] **Revert of single cells can put axis breakpoints out of order**
     (typing the same value is refused). The draft is then written without
     the confirmation, and an axis out of order switches the graded checks
     for its maps off, so 12° more timing passes unwarned. (high) Fixed:
     the order rule holds for every change to the draft; an axis out of
     order is a serious finding and such a draft is not written.
   - [x] Pasting a block with an empty cell writes 0 into that cell and its
     copy; "7,300" is read as 7.3. (medium) Fixed: one strict reader for
     typed and pasted numbers.
   - [x] The tick "I have read the serious warnings" stays set when more
     serious warnings appear afterwards, and across tunes. (medium) Fixed:
     the confirmation carries a key of the warnings it was given for, and
     the program refuses it for any others.
   - [x] "Replace the comment text" and its text carry over to another tune
     opened in the same page. (low) Fixed: forgotten when another tune is
     opened and after each write. Checked by reading the code only; no
     browser test yet.
   - [x] A revert request naming a cell twice leaves a step that blocks
     undo. (low; the page never sends that) Fixed.
   - [x] The change report beside a draft replaces an existing file of that
     name. (low) Fixed.

   Checks on the draft:
   - [x] Lowering the load limit or the MAF limit, or taking fuel out below
     1.0 g/rev, gets no finding or only a note, although the maps are then
     read at a lower load (more timing, leaner target). (high) Fixed: a
     lowered load limit is judged by what the maps give at the limit; the
     airflow compared is the MAF curve with the MAF limit applied; the whole
     fuel map is judged. Each of the three can turn serious.
   - [x] "MAF curve goes backwards" is missed when two equal cells come
     before the fall; a cell set to 0 airflow gets no finding. (high) Fixed:
     every pair of points is looked at; no airflow counts as -100 %.
   - [x] Switching the boost doubler on doubles every boost target and is
     only a warning. (medium) Fixed: targets and limit count double where
     the switch is on.
   - [x] Timing added in the column just below 1.0 g/rev is graded as low
     load although it applies up to the next breakpoint. (medium) Fixed.
   - [x] Timing or less fuel added to a copy of a map gets no finding when
     the copy then equals the main map of the current tune. (medium) Fixed:
     a copy is judged with its main map only when it is a copy in the
     draft, the current tune and the reference; the traction-control spark
     and fuel maps have a comparison of their own.
   - [x] Advance moved from the learned map into the base map is only a
     note, although the engine then gets more timing whenever the ECU lowers
     the multiplier after knock. (medium) Fixed: advance is compared with
     the multiplier at 1 and at 0; negative learned advance is a warning.
   - [x] A power-mode cell leaned by one ECU step per draft is never counted
     as the draft's doing. (medium) Fixed: any step beyond the current tune
     counts.
   - [x] A reference that holds a graded map in another size switches that
     comparison off instead of falling back to the current tune. (low)
     Fixed.

   Added while fixing these, not from the review: less fuel compensation
   under load and less airflow read can now turn serious as well (5 % and
   15 %), because both lean the mixture the way a leaner power-mode target
   does.

   Log import:
   - [x] A time column in a form the importer cannot read (date with zone,
     AM/PM, h:m:s:ms) is accepted without a note; every row then counts as
     the start of a recording, and knock and lean detection see nothing.
     (high) Fixed: those forms are read; a clock that passes midnight runs
     on; a few rows without a time are given one in step with their
     neighbours and counted; a column that cannot be read at all falls back
     to "0.1 s apart" with a warning.
   - [x] Units: "psig" on an absolute-pressure column is converted as
     absolute; an unknown unit in a units row is dropped; "(degrees)" loses
     the column; a narrow-band voltage in mV without a unit reads as always
     rich. (medium) Fixed: a unit that says gauge or absolute decides which
     pressure the column is, or the column is not used; an unknown unit in a
     units row keeps the column out of the analyses with a warning;
     "degrees", "multiplier" and "percent" are read; volts and millivolts
     are told apart by magnitude with a note.
   - [x] A knock column whose value goes above zero in under 1 % of the
     samples is still used as knock retard; the documents say "never above
     zero". (medium) Fixed: two readings above zero in a row, or more than
     one in a thousand, rule the column out; a single one is a glitch that
     the analysis leaves out and reports. Both documents state that rule.

   Ignition analysis:
   - [x] A reading that is missing or not understood (knock, fine learning,
     advance multiplier, coolant) is taken as the favourable value: timing
     is restored from a log with empty knock columns, from cold running
     without a coolant column, and knock on rows next to empty rows goes
     unseen. (high) Fixed: a missing reading counts as nothing; a knock
     reading above zero is left out and reported; a knock event is a step
     back from the last reading that was understood; nothing is restored
     unless every log holds knock retard, fine learning, multiplier and
     coolant, with a knock reading on nine rows in ten and none above zero;
     logs with empty knock columns are refused.
   - [x] A cell gains timing from driving that never reached it: knock-free
     time is added up from small interpolation shares. (medium) Fixed: the
     time counts for the nearest cell only.
   - [x] Restored timing copied into map set B or the traction map can go
     past the reference there. (low) Fixed: a copy follows no further than
     its own reference.
   - [x] With "take the timing from the learned map", the summary and the
     reasons announce reductions the cells do not make. (low) Fixed: both
     state what the cells give up.

   Added while fixing these, not from the review: a knock step is found
   also when the row it falls on has no engine speed; a log with the fine
   learning but without the knock retard is used for what it shows and says
   what it cannot show; a base map already at its lowest value is reported
   instead of counted as reduced; two neighbouring cells with their own
   knock-free running are both restored (before, the one that came first in
   the map shut the other out).

   Boost analysis:
   - [x] Only the peak sample of a pull marks "overshoot", so duty is raised
     at engine speeds where the same pull was still far over target; and the
     reporting threshold switches that protection off. (high) Fixed: every
     sample above target by more than the on-target window holds the two
     engine speed rows it lies between; the reporting threshold only
     decides what is reported.
   - [x] No plausibility bound on logged values: one impossible sample of
     the duty correction turns a reduction into an increase; a garbage
     engine-speed column makes the analysis run for hours. (medium) Fixed:
     such samples are left out of everything, counted and reported; the
     report by engine speed is sorted with the library sort.

   Added while fixing these, not from the review: the limit per pass holds
   for the stored duty value (rounding onto the ECU's steps carried a cell
   0.1 past it), rounding no longer moves a cell against the correction or
   with a share of zero applied, and a knock cell whose value does not
   change is no longer listed. The reviewer's random-log test (four
   analyses, random settings, hostile logs) is now in the repository as
   `internal/autotune/random_logs_test.go`; it ran 36,000 further rounds
   with three other seeds without a violation.

   Airflow analysis:
   - [x] Closed-loop and power-mode data are pooled per cell, so a cell
     where the wideband read lean in power mode can still lose airflow.
     (high; the earlier fix holds per sample only) Fixed: a cell is not
     moved below what its own power-mode samples support; the disagreement
     is reported.
   - [x] "The curve stays rising" fails when the current curve has two equal
     points anywhere; the suggestion can then fall with voltage. (medium)
     Fixed: the repair works pair by pair and only ever raises a cell.

   The findings and the tests are in the session's scratch folder under
   `review2/<reviewer>/FINDINGS.md` and `review2/<reviewer>/repro/`. That
   folder does not survive the session; this list does.

   A third run was started on 2026-12-04 at 15:00 UTC on the code of commit
   `850b313`, with the same write-as-you-go design (scratch folder
   `review3/<reviewer>/`). Its five reviewers:

   - "who can talk to the program and what it can say to the car" (no
     earlier reviewer got to report on this);
   - "whether the documents say what the code and the evidence show" (never
     run before);
   - "what ends up in the written file" (the part the earlier reviewer did
     not reach);
   - one that tries to break the fixes listed above in the four analyses and
     the log import;
   - one that tries to break the fixes listed above in the draft checks and
     in what guards a written file.

   Each is followed by a second agent that tries to refute its findings,
   except the documents reviewer. **Outcome: cut off by the usage limit at
   about 15:40 UTC.**

   - "who can talk to the program and what it can say to the car": six
     findings written down before the cut-off, and a list of what it looked
     at without finding anything (the request guard, the page, the frames
     sent to the car, the JSON reader).
   - "break the fixes in the four analyses and the log import": six
     findings written down, and the same kind of list.
   - "whether the documents say what the code shows", "what ends up in the
     written file" and "break the fixes in the draft checks": never
     started in this run. They are part of the fourth run (below).
   - No second agent ran. Each finding below was reproduced with the
     reviewer's own test, or with one of mine that fails on the code as it
     was, before it was fixed.

   Findings of the third run (a tick means reproduced, fixed, given a test
   in the repository, and the documents brought in line):

   - [x] A recording of the built-in simulated car (Live screen) was saved
     as `live_<date>.csv` and kept as a real log: it stayed open when a tune
     of the owner's was opened, and the analyses of that tune read it.
     (medium; the earlier fix closed only the demonstration's two drives)
     Fixed: such a recording is demonstration data. Its name and first note
     say so, no file is written, it is closed when a tune of the owner's is
     opened, and with a tune of the owner's open the simulated car is not
     recorded at all (a recording still running at that moment is dropped
     when it ends). Checked in a browser as well.

   - [x] Two "Connect" requests arriving together (two tabs, or another
     program holding the token) left a background reader that no request
     could stop: its port stayed open, read requests kept going to the car
     after "Disconnect", the status flipped back to "on", and its rows
     could land in a later recording. (medium/low; about one try in three
     in the test) Fixed: connecting and disconnecting are one step at a
     time, and a reader that is no longer the current link closes its port
     and stops without touching status, readings or a recording.
   - [x] A port that failed to open after "Disconnect" had stopped waiting
     for it (a Bluetooth port can block for many seconds) overwrote the
     status of the link connected in the meantime: the page said "Not
     connected" while the car was being polled, and trouble codes could not
     be read. (medium/low) Fixed by the same rule; a late port that does
     open is closed again unused.

   - [x] Airflow analysis: power-mode samples in which the wideband read
     leaner than "Ignore trims beyond" were thrown away as implausible
     before they could hold their cell, so the closed-loop trims took
     airflow out exactly where the wideband read leanest. (high; the fix of
     the second run covered only samples inside the limit) Fixed: such a
     sample sizes nothing but holds the points of the curve it falls on,
     and a warning gives the reading; from 15 % lean it is a serious one.

   - [x] A time column coarser than the logging rate (a clock in whole
     seconds, written ten times a second) was accepted without a note.
     Every row then counted for a whole second, and timing was restored on
     0.4 s of running. (high) Fixed: the rows that share a time are spread
     evenly up to the next one, the log says so and is marked as having
     estimated times, and nothing is restored from a log with estimated or
     assumed times.
   - [x] A knock step found across many rows without a reading was placed
     half way between two far-apart operating points: timing came out of
     cells the engine never ran on, and the cells it knocked on kept
     theirs. (medium) Fixed: midway only between two readings no more than
     1.5 s apart with no pause between; otherwise where the retard was
     read, marked "already in place" in the list and counted in the result.
   - [x] Retard in plain view without a visible step (after a logger stall
     of just over a second, after one reading above zero, at the start of a
     recording) gave "No knock activity". (medium) Fixed: a pause or a
     reading that is not understood no longer forgets the last reading;
     with nothing read in the last five seconds, retard that is in place
     counts as an event. The same holds at the start of a second recording
     in one file, which the importer now marks.

   Third run, the rest:

   - [x] Airflow analysis: a wideband logged without the column for the
     commanded mixture was dropped without a word, and the cell lost
     airflow where that wideband read lean in power mode. (medium) Fixed:
     a power-mode wideband reading that cannot be judged (no commanded
     mixture, or no long-term trim, on that row) sizes nothing but keeps
     the airflow of the points it falls on, and a warning counts those
     samples and names the column to add. A commanded mixture of zero is
     no longer read as an infinitely lean reading. "Use wideband data in
     power mode" switched off leaves the wideband out altogether, as
     before; that now gives a warning when the log holds a wideband, and
     the option and both documents say what is lost with it.
   - [x] The folder watcher followed symbolic links and could wait on a
     pipe while it held the session lock: the program stopped answering
     with the draft still in memory, and a link opened a file outside the
     folder. (low/medium) Fixed: only plain `.csv` files are listed and
     opened, by the watcher and on request; what was opened is checked to
     be the file that was looked at; the folder is listed, and its files
     are read and parsed, without the session lock; a read that does not
     come back is given up after 30 s and reported, and after three such
     reads the folder is not asked again until one returns. An uploaded
     log is parsed without the lock as well.
   - [x] No limit on the number of columns of a log: 8 MB with a million
     columns took 1.6 GB, 32 MB ended a process limited to 4 GB. (low)
     Fixed: more than 512 columns are refused, more than 20 million
     values are cut at a whole row with a note, and a header in a legacy
     code page no longer takes five times the file size to convert.
   - [x] A recording that could not be written was reported as "Recording
     saved"; ended by Disconnect, by connecting again, by a fault or by
     closing the program, nothing was said at all; a file written part-way
     was left behind. (low) Fixed: the answer to "Stop" and a note on the
     log say that no file holds it; the status of the link carries the
     outcome of the last recording however it ended, the Live screen shows
     it, and the console window gets the same line; a file that could only
     be written in part is removed.
   - [x] The random-log test never restored timing and almost never raised
     duty, so it did not test what it names for those two paths; the hold
     on raising duty and the power-mode floor of the MAF curve were not
     tested by it at all. (low) Fixed: a second random test,
     `internal/autotune/quiet_drives_test.go`, drives the four analyses
     with quiet, warm, complete logs whose generator keeps a record of
     what the engine did, and checks the suggestions against that record:
     timing restored only where the engine ran long enough without knock,
     away from retard and from logs that show all of it; timing removed
     only where retard was read; duty changed only where boost was on
     target and not raised where boost overshot; no point of the MAF curve
     below its own power-mode data. In 600 rounds it restores timing on
     about 1,300 cells, raises duty on about 500, holds duty back for an
     overshoot in 135 rounds and checks about 1,400 points of the curve
     that hold power-mode data, and it fails when those counts drop.
     Tried against 24 deliberate breakages of the analyses: 23 are caught;
     the one that is not (smoothing without its own hold) cannot break the
     promise, because the same floor is applied again at the end. The test
     also fails on the code as it was before the fixes of the second run
     (boost, ignition, airflow).

   Added while fixing these:

   - The fuelling analysis had the same gap: with "allow less fuel" on, a
     cell that averaged rich lost fuel although some of its readings were
     more than 30 % lean and had been dropped. Such readings now hold the
     cell and are reported as a serious warning.
   - A recording from a real port that could not be written to a file was
     reported as "Recording saved". The message and a note on the log now
     say that no file holds it.
   - A fault inside the link's own reader left a running recording in
     memory with no button on the page to stop it. It is saved now.
   - The reader updates the status inside one function that releases its
     lock on the way out whatever happens, so a fault there cannot leave
     the lock held.
   **Fourth run**, started 2026-12-04 at about 19:15 UTC on commit
   `c71f2d4`: the three reviewers that never ran ("break the fixes in the
   draft checks and the write gate", "what ends up in the written file",
   "whether the documents say what the code shows") and two more for the
   fixes made since the third run (analyses and log import; live link,
   recordings, log folder, upload). Each reviewer writes its findings to a
   file as it goes; each except the one for the documents is followed by
   a second agent that tries to refute them. The account's usage limit
   ended the run that evening. "What ends up in the written file" had
   finished (four findings). "Break the fixes in the draft checks and the
   write gate" had written eight findings when its agent failed at the
   end. The other three reviewers never started, and no second agent ran.

   **Fifth run, first part**, started 2026-12-05 at 04:47 UTC on commit
   `c976231`: the two reviewers of the code that never started (the fixes
   in the analyses and the log import; live link, recordings, log folder,
   upload). Each writes its findings, what it covered, and a failing test
   for every finding to a folder of its own as it goes. There are no
   second agents in this run. It finished on 2026-12-05 at 05:49 UTC
   with both reviewers reporting: eight findings in the analyses and the
   log import, six in the live link, the recordings and the log folder.
   **Second part**, started 2026-12-05 at about 20:00 UTC on a copy of
   commit `bc39b5a`: a reviewer for the documents, and one that tries to
   break the fixes of 7a, 7b and 7d, followed by a second agent that
   runs each of its tests again in a fresh copy and tries to refute the
   finding. The account's usage limit stopped both reviewers at about
   20:34 UTC, after they had written their findings (listed below); the
   second agent never ran. **Third part**, not started: a reviewer for
   the wideband rules of 7c-1 and 7c-6 and for the fixes of 7c-2 to 7c-5
   and 7e, on the commit that holds them, with a second agent for every
   finding.

   **Fixing, from 2026-12-05, 21:10 UTC**: a workflow (run `wf_bd7bc05f-c8d`)
   had two agents fix findings in clones of commit `b0c081e`: the live
   link, recordings and log folder (A to F of the first part, and the
   window drawn before the demonstration) in
   `scratchpad/fix7/server/repo`, branch `fix7-server`; the knock event
   placement, the coarse clock, the restore with a log without knock
   data and the event list (4 and 5 of the first part, 8 and 9 of the
   second) in `scratchpad/fix7/knock-clock/repo`, branch
   `fix7-knock-clock`. The draft checks and the other documents (7e-2,
   7e-4 except the event list, 7e-5) were fixed here at the same time.
   The account's five-hour usage limit cut that run off: the knock and
   clock fixes were complete (four commits), the server fixes were
   complete for five of seven findings (five commits; D and E not
   begun), and neither of the second agents that were to check the
   fixes had run.

   **Merged on 2026-12-06 at 03:37 UTC**, after the changes were read
   here and the whole suite was run on the result (also with the race
   detector for the server): the four knock and clock commits as merge
   `a862b60`, the five server commits as merge `7bb5d0d`.

   **Checking, from 2026-12-06, about 03:25 UTC**: a second workflow (run
   `wf_7c6b262e-572`) has one agent finish D and E in
   `scratchpad/fix7/server/repo`, and four agents that had no part in
   the fixes check them, each followed by an agent that tries to refute
   what the checker reports: the server fixes (after D and E are in),
   the knock and clock fixes, the draft-check fixes of commit `a728966`
   and the wideband rules of commits `bc39b5a`, `608578e` and `b0c081e`.
   This stands in for the third part of the fifth run (6b); what it
   confirms is line 7f. Until it reports, the merged fixes rest on the
   fixers' own tests (each fails on commit `b0c081e`) and on being read
   here.

   **Outcome of that run**: the account's five-hour usage limit ended it
   at about 04:30 UTC. One agent had reported: the checker of the knock
   and clock fixes (its findings are listed further down, under "Check
   of the knock and clock fixes"). The agent finishing D and E had
   committed both fixes in its clone (`b4a1dc0` for E, `698326c` for D,
   nothing left uncommitted) and was cut off before it reported. The
   server side of those two commits has been read here, the page side
   has not, and nothing of them is merged yet. Its notes name two
   things it saw and did not fix: the Review screen loses the keyboard
   position when it is drawn again; a log file that grows after it was
   opened is read again under the same id and counted again, while
   screens keep what they had under that id. The checkers of the server
   fixes, of the draft-check fixes and of the wideband rules never ran,
   and neither did the agent that was to try to refute the checker of
   the knock and clock fixes. **Still to do**: fix what that checker
   found (7f-1), merge D and E, then run the three checks that did not
   run and a check of the newer fixes (7f-1, 7g to 7j) on the commit
   that holds them, each with a second agent (6b, 7f-2).

   **Since then**: what that checker found is fixed (7f-1, commits
   `ca5ee29` and `d1aed37`). D and E are merged: the two commits of
   the clone were read here in full, page side included, and taken
   over as commits `04c7ea5` (E) and `a54ceb0` (D); the two things
   the notes name are fixed in commit `f486464`. The checks that did
   not run are still to be run (6b, 7f-2).

   **Running since 2026-12-06, 14:31 UTC** (run `wf_0cb3dfaf-3ab`, on
   commit `64ecbb8`): four checkers that had no part in the fixes,
   two at a time, each in a fresh clone of that commit, each followed
   by an agent that tries to refute what the checker reports. The
   groups: `knock` (the ignition analysis and the time layout of the
   import, with `d1aed37`), `server` (live link, recordings, log
   folder, write gate, with `04c7ea5`, `a54ceb0`, `f486464` and
   `7e97743`), `lint` (the checks on a draft), `wideband` (a lean
   wideband reading in power mode). The script is
   `scratchpad/check9/workflow_run.js`; each agent keeps notes and
   its failing tests in `scratchpad/check9/<group>` (and
   `<group>-refute`), so that a run that is cut off leaves them
   behind. If it is cut off: read those notes folders, then start
   the same script again for the groups that did not report. What
   the checks confirm is fixed under line 7f-2 (3 points, a guess),
   and the total is recalculated if it comes to more.

   **Outcome**: the run was ended by the account's usage limit after
   about 17 minutes. No checker reported and no second agent ran.
   What was left in the notes folders:

   - `knock`: the suite on the untouched clone (clean), and one
     defect with its failing test
     (`scratchpad/check9/knock/repro/zz_c9_setaside_test.go.txt`).
     It showed on the current code as well and is fixed (line 7n,
     below).
   - `server`: the suite and the race detector on the untouched
     clone (both clean), and a reading of the live link for anything
     that writes to the ECU (nothing found). No defect noted.
   - `lint` and `wideband`: nothing.

   The four checks **still have to be run to the end** (6b, 7f-2),
   on the commit that then holds everything; since the clones of
   this run were made, `f16d24b`, `bbb220d` and `85bbed9` came on
   top. The script and its arguments are in `scratchpad/check9`
   (`workflow.js`, `args.py`).

   Found by that check (line 7n), fixed in commit `85bbed9`:

   - [x] Knock retard on a row that holds no engine channel at all
     was seen by nothing. The analyses set aside rows without engine
     speed, load, airflow, MAF voltage and throttle, as a merged
     wideband log leaves them. In a log with no throttle and no
     airflow column, a row on which engine speed and load were not
     read is such a row too, and the ignition analysis set it aside
     before it counted the rows that cannot be placed. A minute of
     quiet running with -4.2 deg of retard on three such rows gave
     the cell 1.0 deg back and read "No knock to act on". With a
     throttle column in the same log nothing was restored and the
     result warned, as the documents promise. (the checker did not
     get to rate it; here: medium, it needs a log without throttle
     and airflow columns) Fixed: a row with a reading of knock
     retard, fine knock learning or the advance multiplier is never
     set aside by the ignition analysis. It counts as a row without
     engine speed or load. The note on rows that were set aside says
     which readings would have kept a row.
   - [x] Seen while fixing it: the advance multiplier was read on
     rows that can be placed only. A multiplier of 0.6 on rows
     without engine speed or load brought no finding, with or
     without a throttle column, and timing was restored. Fixed: it
     is read on every row on which the engine may have been running.
   - Tests: `knock_side_rows_test.go` (five kinds of rows, each with
     and without a throttle column, and the two results have to be
     the same; the case with two logs; a merged wideband log is still
     analysed like the log it was made from) and a direct test of the
     row helper in `logdata`. They fail on the commit before, except
     the comparison of the merged log. Ten deliberate changes to the
     new rules were tried one at a time: nine are noticed. The tenth
     makes the airflow analysis keep rows with a knock reading, which
     no statement covers. The whole suite passes on that commit.
   - Not done for this line: a pass in a browser. The change is in
     the analysis and its wording; the page shows findings as text.

   How findings are checked, since no second agent has run in any of the
   five runs: every finding is reproduced here with the reviewer's own
   failing test before anything is changed, and every fix gets a test in
   the repository that fails on the commit before the fix. For 7b the new
   tests were run against commit `c976231` and fail there. Two of them
   exercise parts that did not exist before (the step that gives a
   verified draft its name, and a stand-in for a read-back that fails);
   for the failed read-back the reviewer's own reproduction (a file that
   cannot be read, run without the rights that would let it be read
   anyway) was run on the old and on the new code instead.

   Fourth run, findings. Each was reproduced with the reviewer's own test
   before anything was changed:

   - [x] A reference that lacks a map silenced the checks that read a
     single value from it (rev limit, knock retard step and limit,
     starting multiplier) and the list of maps without a check of their
     own, while the warning promised a comparison with the current tune.
     A reference without the MAF bias map was read as "no bias", which
     made a 0.2 g/s change a serious finding. (medium) Fixed: every
     comparison, also of single values, axis breakpoints and map copies,
     falls back to the current tune and says so; the MAF curve, its bias
     and its limit come from the same tune; maps without a check of their
     own that had to be compared with the current tune are listed apart.
   - [x] "Load limit lowered" stayed a warning marked "already so in the
     current tune" while the draft raised what the maps give at that
     limit past 3 degrees or 0.04 lambda. (medium) Fixed: what the draft
     adds at a limit the current tune already has is counted for each set
     of spark maps, each power-mode target and the fuel map; the finding
     is then the draft's, and serious past the same two figures.
   - [x] Findings said "the current tune" (and "the reference does not
     hold this map") where the comparison had been made with the
     reference. (low) Fixed: each finding carries the side its own
     comparison was made with.
   - [x] Exactly 15 % less airflow was serious at some points of the MAF
     curve and a note at others. (low) Fixed with the same tolerance the
     other limits have.
   - [x] A confirmed serious warning stays confirmed while the draft is
     made worse, as long as the sentence of the warning does not change.
     (medium) Fixed: the confirmation is for the draft itself. Its key
     covers the draft, the current tune and the reference, so a change
     to one cell of the draft, or another reference, clears it.
   - [x] A write or an edit from a page that is out of date (a second
     window) is accepted: the file can hold cells the Review screen never
     listed. (medium) Fixed: every step that changes or writes the draft
     names the state of the draft its screen was drawn from, and
     accepting also names the result of the analysis it showed. A step
     from a screen that is out of date is refused, changes nothing, and
     the screen is drawn again with the draft as it is.
   - [x] When the read-back of a written draft itself fails, the
     unverified file stays in the drafts folder as a `.tune` file. (low)
     Fixed: a draft is written and checked as `<name>.tune.part` and gets
     its name only when every check has passed, without ever replacing a
     file. One that fails is set aside as `.REJECTED` (numbered when that
     name is taken) or removed.
   - [x] The "overwrite conflicting cells" tick stays set for the life of
     the page, so a later "Accept everything" can overwrite a hand edit;
     the safety document says accepting is refused in that case, which is
     not what happens. (low) Fixed: the tick counts for one accept, the
     answer says how many values were replaced, and the documents now say
     what happens (a conflict is skipped and counted).
   - [x] For some names of the opened tune (a leading bracket or dash,
     two dots in a row, a device name before the first dot) the program
     refuses the draft name it suggests itself, without saying what is
     wrong with it. (low) Fixed: the suggested name is built to pass the
     program's own check (tested with 5,000 made-up names), and a name
     that is refused is refused with the reason.
   - [x] Pasting a block whose rows end in a bare carriage return glues
     the last number of one row to the first of the next. (low) Fixed:
     one function reads a pasted block, and a row ends with a line feed,
     a carriage return or both.
   - [x] A MAF limit of 0 is read as "no limit", so lowering the limit
     to 0 gets a note while lowering it to 0.01 g/s is serious. (low)
     Fixed: a limit of 0 is applied like any other, in the checks and in
     the model behind the projections, and the finding says that the
     program does not know whether the ECU reads 0 as "no limit".
   - [x] A change in the direction a check does not look at gets no
     finding: the boost limit set to 0 in every cell, wastegate control
     switched on, the MAF sensor switched back on, the wideband input
     switched off. (medium) Fixed: a boost limit of 0 is a serious
     finding of its own and a lowered one a note; a switch that stands
     the other way than in the reference is named whichever way it was
     turned; and every map whose own check found nothing to warn about
     but that differs all the same is listed in a note ("Changes the
     checks do not warn about").

     Found while fixing this, with a new test that changes a cell of
     every one of the 183 maps of the made-up tune, up and down, and
     asks for a finding that names the map: on the commit before, 142 of
     1,514 such changes on 23 maps got none. Among them, a change to the
     learned spark map or to the MAF bias was reported under the name of
     the base spark map or the MAF curve alone. Findings worked out from
     several maps now say which of them differ.

   Fifth run, first part, findings. Each one that is ticked was
   reproduced with the reviewer's own test before anything was changed,
   and its new tests fail on commit `5483c0d`:

   Analyses and log import:

   - [x] 1. A wideband column with empty fields between its readings
     (a wideband polled more slowly than the ECU, or two logs merged by
     time) was lost whole: airflow came out where it read 30 % lean, and
     the fuelling check reported nothing. (high) Fixed: empty fields are
     read across up to half a second; further apart, each reading stands
     for the samples within half a second of it. Whether the wideband
     read lean is judged by the leaner of the two readings around a
     sample's moment, and every reading is seen by at least one sample.
     Power-mode samples with no reading that near are counted in a
     warning.
   - [x] 2. A pull log without the fuel-trim columns was skipped whole,
     and with it the wideband that read 30 % lean. (medium) Fixed: such
     a log is looked at for its wideband, and a warning names it. A
     missing long-term trim column is treated like an empty field: the
     reading cannot be worked out both ways, so it holds its points.
   - [x] 3. A pull through first or second gear is a transient from its
     first row to its last, and a wideband 30 % lean throughout neither
     held a cell nor was reported, by either analysis. (high) Fixed:
     what sizes a correction and what counts as a lean reading are two
     rules now. A lean wideband counts on any power-mode sample: beyond
     the outlier limit it holds its points and is reported (a serious
     warning when it lasts half a second or the engine ran steadily; a
     plain one for a moment while the airflow changes); more than 4 %
     lean for half a second or more at a stretch holds its points
     whatever their other samples average. A lean moment under half a
     second in the first or last 0.3 s of power mode is left out: there
     the wideband shows the mixture of the state next to it. The same
     order of tests dropped a pull on an engine a few degrees short of
     warm; such samples still size nothing, but a lean wideband on them
     counts by the same rules, with a note.
   - [x] 4. A whole-second clock that is too coarse only for the last
     seconds of a file: the log is not marked, ten rows written in one
     second count as ten seconds, and timing is restored on them. (low)
     Fixed (merge `a862b60`): the clock is judged for each stretch of
     the log, not for the file as a whole. The rows on the first and on
     the last time of a stretch are laid out at the pace of the nearest
     complete steps (up to three) and kept inside one step of the clock,
     and three or more rows on such a time mark the log as having
     estimated times, so nothing is restored from it. Two rows that
     share a time now and then (a fine clock with some jitter) do not
     mark a log.
   - [x] 5. In a log of four rows a second or fewer, a knock step on
     tip-in is placed half way between the last cruise row and the boost
     row: timing comes out of a cell the log holds no row of, the cells
     the retard was read on keep theirs, and "Ignore below load"
     dismisses the event as light load. (medium) Fixed (merge
     `a862b60`): a step is placed midway only when the two readings lie
     on the same or on neighbouring cells of the map; when they lie
     further apart it is placed where the retard was read, and whether
     it is light load is judged there too. The result counts such
     events.
   - [x] 6. A wideband logged without the commanded mixture was dropped
     without a word on boost at part throttle, where the program cannot
     tell closed loop from power mode, and the point lost airflow.
     (medium) Fixed: such a sample holds its points, and a warning of
     its own names the column to add.
   - [x] 7. A narrow band that read lean for six seconds at full
     throttle was a serious finding until the log also held a wideband
     without the commanded mixture; then the result was "No serious
     fuelling problems". (medium) Fixed: the narrow band is checked
     whenever its voltage is logged and the tune does not read that
     input as a wideband. A wideband without the commanded mixture is
     compared with the leanest mixture the ECU can have commanded
     (stoichiometric, or the leanest power-mode target of the tune), so
     a reading lean of that is a serious finding too. Where the two
     sensors disagree, a warning says so.
   - [x] 8. One wideband reading 30 % lean in power mode was halved by
     the default wideband delay, pooled with the rich readings and not
     reported. (low) Fixed with the rule under 1.

   Live link, recordings, log folder (A, B, C and F fixed in merge
   `7bb5d0d`; E in commit `04c7ea5`, D in commits `a54ceb0` and
   `f486464`):

   - [x] A. A folder that stopped answering blocks reads of the next
     folder that is chosen. (low) Fixed: the reads that have not come
     back are counted for each folder, the message names the folder,
     and another folder is read as usual.
   - [x] B. The ROM id of the ECU is compared with the open tune once,
     at Connect; a tune opened afterwards is not compared. (medium)
     Fixed: the comparison is made with the tune that is open whenever
     the status of the link is read, and every window is told when
     another tune is opened or the demonstration is loaded while the
     link is up.
   - [x] C. The Live screen keeps saying "Recording" after the recording
     has ended in another way than by its own Stop button. (medium)
     Fixed: every window is told when a recording starts and when it
     ends; a Stop that comes before two readings have arrived ends the
     recording and says that there was nothing to keep; and when a
     request to start or stop fails, the page asks what the link is
     doing instead of assuming it.
   - [x] D. What the folder watcher does is not shown: a log it opens
     does not appear on the page, and its word about a new file it did
     not open lasts one look at the folder. (low) Fixed: the watcher
     keeps the new files it did not open, each with the reason (not a
     log, empty, over the size limit), for as long as the file stays
     as it is; the status names ten of them and counts the rest.
     Every window is told when the status changes, and once when it
     connects, and then draws the logs that are open and the status
     of the folder again. What is being typed at that moment is left
     alone: the folder field on the Start screen, a setting on the
     Auto-tune screen, a cell on the Maps screen, and the file name,
     note and comments on the Review screen, which also keep the
     keyboard and the caret. A log file that grew is read again under
     the same entry, and the Logs, Maps and Review screens fetch and
     draw it again. Both tests fail on commit `b0c081e`.
   - [x] E. Choosing another folder while "Open new logs as they appear"
     is on opens the logs already lying in it. (low) Fixed: "new"
     is counted from the moment a folder is chosen or the switch is
     turned on, whichever came last, and the count of logs opened and
     the message start again with a new folder. Logs that lie in the
     folder are listed and can be opened by hand. Judged by the time
     stamp of the file against the clock of this computer. The test
     fails on commit `b0c081e`.

   Found while finishing D (line 7l), fixed in commit `7e97743`:

   - [x] A log file in the watched folder that changes is read again
     under the same entry, and since `f486464` every screen draws the
     longer log. A result of an analysis that was worked out before
     stayed on the Auto-tune screen with its accept buttons, and the
     program accepted its suggestions, although nothing of what was
     added to the log is in them. On the commit before: the airflow
     analysis run on the first half of a drive, the file grown to the
     whole drive, and "Accept everything" wrote 29 cells. Fixed: the
     program remembers the entries of the logs each result was worked
     out from, and marks the result when one of them is read again
     (by the watcher, or opened again from the list of the folder).
     A marked result says which log was read again and nothing of it
     is accepted, from any window; it stays marked when the log is
     closed; running the analysis again gives a new result. A result
     is not marked when a log is closed without having been read
     again, and a result made from other logs is left alone. On the
     page the Result card shows the notice and "Run again" in place
     of the accept buttons, and only the result is drawn again, so a
     setting that is being typed is left alone. Two tests
     (`result_logs_test.go`), both fail on commit `cb0c29f`. Sixteen
     changes to the new rules were tried one at a time: fifteen are
     noticed, and the one that is not only changes which of two
     refusals a screen with an earlier result is given. Known and
     left as it is: a file that is read again and holds the same as
     before marks the result as well (it costs one "Run again"); a
     window is not told when another window runs an analysis (its
     accept is refused and it is then drawn again, as before).
     Follow-up on the page, commit `f16d24b`: the screen fetches a
     result in two steps, and news that came between the two could
     leave the first card as it was drawn before (its button reading
     "Run the analysis" beside a result). News now waits while a
     result is on its way. Nothing wrong could be accepted before
     that either. The 31 checks were run again on that tree.

   Found while fixing 7l (line 7m), fixed in commit `bbb220d`:

   - [x] The Result card did not say which logs an analysis had
     read. The ticks beside "Logs to analyse" say what the next run
     would use and can be changed after a run; a log can be closed,
     or closed and opened again longer (a new entry, which marks
     nothing), without the result changing. Fixed: the view of a
     result lists the logs it was worked out from, in the order they
     were analysed, each with the samples it held when the analysis
     read it and what became of it since (open, closed, read again),
     and the Result card shows that under the summary. The two tests
     of 7l pin it (four logs of four lengths, read again in another
     order than they were analysed in). Thirteen changes to these
     rules were tried one at a time: twelve are noticed, and the one
     that is not (an entry that is read again marks every result)
     changes nothing that is said or refused. In a browser: the 31
     checks of 7l and 4 for this line, all passed, at about 14:45
     UTC on a build of the tree of that commit. The whole server
     suite passes on it.
   - [x] F. A reader that Disconnect gave up on while it was stuck
     inside a request keeps its port and the lock of the wire: the next
     link says "Connected" and reads nothing. (low) Fixed: every link
     has a lock of its own, Disconnect closes the port of a reader it
     stops waiting for, and reading the trouble codes waits no longer
     than Disconnect does (5 s) and then says that the request before
     it has not come back. What a real port does with a request that is
     stuck when the port is closed was not checked on hardware.

   The reviewers also noted, without making findings of them: a clock
   that steps back (a 12-hour clock without AM/PM passing one o'clock,
   or a clock set back while logging) is read as a second recording and
   makes a second knock event; a 38 MB file of 200 lines with 100,001
   fields each takes 13.5 s to be refused. And the two random tests
   could not see findings 1 to 3 and 5 to 7: their drives are steady,
   complete and logged at one rate, and the fuelling check was not
   given the record of what the engine did.

   Found while fixing 7c-1, beyond the findings: the two analyses judged
   a lean reading by a value read between two readings, so a lean
   reading next to a rich one could come out as on target; the fuelling
   check counted lean time only on samples taken in steady running; and
   a lean wideband kept fuel in a cell only beyond 30 %. All three are
   changed as described above, and the fuelling check now keeps fuel in
   a cell where a reading could not be judged, where the wideband read
   lean under load for half a second or more, and where the long-term
   trim of a sample is not in the log.

   Found after that, by trying the new rules on a log merged from two
   sources by time (the ECU's rows alternate with rows that hold the
   wideband reading and nothing else; the user guide names such logs as
   a reason for empty wideband fields): every wideband protection was
   lost on it, since power mode seemed to start and end on every row and
   no lean run lasted longer than one row; no transient was seen,
   because no rate of change can be worked out next to an empty field;
   and the ignition and boost analyses, which count time from row to
   row, restored timing on other cells and reported other durations than
   on the same drive logged in one piece. Fixed in commit `608578e`: all
   four analyses set aside the rows that hold no reading of engine
   speed, load, airflow, MAF voltage or throttle and go through the
   rest; the wideband is read from the whole file by time; each result
   counts the rows in a note. A test runs all four analyses on 60 random
   drives and on hand-made pulls, as logged and merged, and asks for the
   same result; it fails on commit `bc39b5a` in all four. Two rules were
   made to hold for single rows that say nothing as well: a run of lean
   samples ends at a sample that shows otherwise, at a break in the
   recording or after half a second without a lean sample, not at an
   empty field; and the first and last 0.3 s of power mode are counted
   from samples whose mode is known. Not handled, and said so in the
   documents: a file in which the engine channels themselves are written
   at different rates.

   The random test of the wideband rules
   (`internal/autotune/wideband_random_test.go`) draws 500 drives: a
   cruise in closed loop with trims of -6 % and a pull with a lean spell
   of 1.2 s or more in it. What varies: how often the log was written,
   a pull at one point or a sweep, a wideband reading on every row or on
   every second to tenth, the commanded mixture and the trims logged or
   not, full or part throttle, a warm engine or 66 °C, the delay setting
   off by up to 0.05 s, and the file as logged, merged from two sources,
   or with rows that lost their airflow and engine speed. The test works
   out from the file which samples the wideband read lean on and asks
   that no point of the curve and no fuel cell such a sample falls on
   loses airflow or fuel, and that the finding of the rule in question
   is there. Every drive is run again without the lean spell; the test
   fails when the lean spell stops being what keeps the cells (459
   points of the curve and 96 fuel cells in the 500 drives). It fails on
   commit `5483c0d` in every promise it makes and on commit `bc39b5a`
   for merged files and files with empty fields. Checked by changing the
   rules one at a time, 27 changes: the test notices 22 on its own; the
   other five are noticed by the tests written for single rules (one of
   the five had no effect as first made, since the next line of the code
   restores the judgement; made on both lines, the random test notices
   it as well).

   Fifth run, second part, findings (on a copy of commit `bc39b5a`;
   saved in `scratchpad/review5b/<reviewer>/FINDINGS.md` with a failing
   test for each under `repro/`):

   - [x] 1. A window drawn before "Try it with demonstration data" is not
     refused as out of date: the demonstration starts the revision
     numbers again, so a write or an edit from that window goes through
     against another tune's draft, and the file written holds changes
     its screen never listed. (both reviewers; high and medium) Fixed
     (merge `7bb5d0d`): the numbers of the draft and of the analysis
     results go on for as long as the program runs, so no number is used
     twice.
   - [x] 2. A lowered load limit, judged with a reference that lacks one
     of the maps read at the limit, is a warning where no reference and
     a complete one both make it serious, and the text gives a
     comparison that was never made ("up to 0.000 lambda leaner"). (low)
     Fixed (commit `a728966`): each map read at the limit (each set of
     spark maps, each power-mode target, the fuel map) is compared with
     the reference where it holds it, otherwise with the current tune,
     and the finding names the maps compared with the current tune; a
     map no side holds is named as not compared and gets no figure.
   - [x] 3. A copy changed in step with its main map ("Keep in step" is
     ticked by default) is named by no finding, although every map that
     differs is said to be named by one. (low) Fixed (`a728966`): the
     findings about the main map name its copies when they differ in the
     same cells. A test changes each of the three groups kept in step.
   - [x] 4. A tune that already holds a MAF limit of 0: nothing a draft
     does to the MAF curve is judged, and no finding says so. (low)
     Fixed (`a728966`): a warning by value for a MAF limit of 0, and the
     curve comparison reads 0 both ways (as 0 g/s and as "no limit", with
     every tune read the same way) and reports the reading in which the
     tunes differ more, saying which. The projection notes it as well.
   - [x] 5. A change the other way is not named in "Changes the checks do
     not warn about" when the current tune already carries a difference
     elsewhere in the same map. (low) Fixed (`a728966`): a map whose only
     findings are carried over and that the draft changed is listed with
     the cells the draft changed. The every-map test now also runs from a
     current tune that carries a difference in another cell of each map,
     one way and the other (1472 changes; 49 cases are not named on the
     code before the fix).

   The four new tests fail on the code of commit `b0c081e` and pass now;
   the reviewers' own tests for 2 to 5 pass as well. The draft checks
   were also run on every pair of the four published AE481 files kept in
   quarantine (no values read out): no error, and no MAF limit of 0 in
   any of them.
   - [x] 6. The documents say a written file that cannot be read back is
     removed; it is kept as `<name>.tune.REJECTED`. (low) Fixed in the
     three documents (commit `f606812`).
   - [x] 7. Without the commanded mixture, the documents and a warning
     say the fuelling check catches a reading leaner than
     stoichiometric; it catches one more than 4 % leaner (lambda above
     1.04). (medium) The margin is right as it is: in closed loop under
     load the mixture swings either side of stoichiometric, and every
     lean reading clears the same 4 %. The documents and both warnings
     now give the margin; a test asks that the warnings say it.
   - [x] 8. A ticked log with no knock data at all is skipped, and timing
     is restored from the other log, although the documents say nothing
     is restored unless every log holds the knock channels. (medium)
     Fixed (merge `a862b60`): a ticked log that cannot be used at all
     (no knock channels, or engine speed or load missing or empty on
     every row) rules out restoring, and the result says which log.
   - [x] 9. The guide says the event list shows every knock event; it
     shows the 40 deepest. (low) Fixed in the documents (merge
     `a862b60`).

   Seen by the agent that fixed the knock analysis and left as it was
   (line 7g), fixed in commit `3059f17`, each with a test that fails on
   the commit before:

   - [x] With restoring switched off, a quiet log ticked together with a
     log that holds no knock channels gives "No knock activity" and "The
     feedback retard never stepped back in these logs"; that one of the
     logs was skipped is said in a separate warning only. Fixed: the
     summary says how many ticked logs could not be used at all, and the
     finding names them and speaks of "the logs that could be used".
   - [x] The last row of a log stands for the typical row interval of
     the whole file (1.0 s instead of 0.1 s in the file of finding 4).
     Fixed: a row with no row after it (the last of a log or of a
     recording in it, or the last before a pause) stands for the time of
     the row before it, and for no more than the typical row of the
     file. The shorter of the two is taken because time on a cell is
     evidence. This is in the step all four analyses share.
   - [x] The event list words a step that was placed where the retard
     was read, because the two readings lay far apart on the map, in the
     same way as a step placed midway. Fixed: the result marks such an
     event, and the list says "a step back, listed where it was read"
     with a note under the heading. Looked at in a browser with three
     hand-made logs (one event of each kind), together with the quiet
     result that leaves a log out: the texts are there, nothing is
     printed by mistake, no errors in the console.
   - [x] 10. The boundaries of the power-mode delay bands
     (`pe_delay_index`) are an axis in the vendor's definitions but not
     in this program's: they can be edited without expert mode, put out
     of order, and written. (medium) Fixed (commit `f606812`): described
     as an axis map, so locked without expert mode and kept in order. A
     probe that read only whether the row is in order (no values) found
     it strictly ascending in all four base maps for this ECU. The format
     notes now count 21 axis maps: the nineteen `_index` maps and the two
     boundary rows of the fine knock learning. Two tests fail on commit
     `b0c081e`: every `_index` map is an axis, and every boundary row
     refuses an edit without expert mode and one that breaks the order.

   Found in the browser check of step 8 (line 7h), fixed in commit
   `159a1cd` with two tests that fail on the commit before:

   - [x] The findings that report a lean run under load ("Leaner than
     commanded under load" and "Lean under load, commanded mixture not
     logged" in the fuelling check, "Wideband read very lean in power
     mode" in both, "Wideband read lean in power mode for a while" in
     the airflow analysis) quoted as "the leanest" a reading taken as
     power mode ended. For a pull at lambda 0.90 against 0.80
     commanded the finding said "lambda 1.00 against 0.80 commanded
     (25 % lean)": what the wideband showed as the throttle closed.
     The time counted and the severity were right. Fixed: the leanest
     reading is kept twice, among the samples inside power mode and
     among those of its first and last 0.3 s. The one quoted comes
     from inside power mode while the lean run holds any; where it
     holds none, the edge reading is quoted and the finding says where
     it was taken. How serious the warning of the airflow analysis is
     still goes by the leanest reading of either kind, so no warning
     got weaker.

   Found in the browser check of step 8 (line 7i), fixed in commit
   `b3c9588`:

   - [x] The reading loop of the live link treated every failed
     reading alike. After three it showed "Connected, but the ECU is
     not answering ... Still trying" and went on asking. That is right
     for an ECU that does not answer (ignition off) and wrong for a
     serial port that fails on every read and write (the tuner
     unplugged, its connection gone): nothing sent to such a port
     comes back, and a recording that was running stayed in memory,
     shown as running, until Disconnect. Fixed: a failure of the port
     itself is told apart from an answer that does not come. After
     three readings in a row that failed on the port, the link ends:
     a running recording is saved, the status says what the port
     reported, the port is closed, and a window on another screen gets
     the reason as a message. An ECU that does not answer is waited
     for as before; its message now says what to do if the readings
     do not come back. Tests: the first fails on the commit before;
     the other two guard the rule (two lost readings in a row leave
     the link up; an ECU that stops answering is waited for, and a
     recording runs through the silence). Which of the two a
     Bluetooth port reports when its connection drops is not known
     (see "Not verified").

   Found while fixing 7i, by reading the source of the serial library
   (line 7j), fixed in commit `e648200`:

   - [x] On Windows the library gives a read a time limit and a write
     none. A write that blocks (a Bluetooth port whose connection was
     lost may do that; not checked on hardware) would have kept the
     reading loop inside one request for good: the status stayed
     "on", the values stood still, and a running recording stayed
     unsaved. Fixed: a watch beside the loop counts the readings
     begun. When none begins for longer than the slowest reading can
     take (every request tried as often as the link retries, each for
     its full time limit) plus 15 s, the link ends: the recording is
     saved, the status says that the port is not responding, and the
     port is closed from outside, which is what ends a blocked write.
     Time the computer spent asleep is not counted. Tests: one with a
     port whose write never returns (fails on the commit before), one
     for the longest a reading can take.

   **Check of the knock and clock fixes** (the one checker of run
   `wf_7c6b262e-572` that reported; it worked on a clone of commit
   `d369ad7`). Its verdict on the four fixes: the knock step placed
   where the retard was read (`e038624`) holds in part; nothing
   restored while a ticked log cannot be used (`0d81299`) holds; the
   clock too coarse for part of a file (`4960bf2`) holds in part; the
   event list in the documents (`883abfd`) holds. It saved a failing
   test for each defect. Those tests are in the scratch folder
   (`scratchpad/fix7/knock-clock-verify2/repro/`), which does not
   survive the session, so each defect is described here in full. All
   were run here on commit `e648200`. No second agent tried to refute
   them. A tick means fixed, with a test in the repository that fails
   on the commit before, and the documents brought in line.

   - [x] 1. Rows that share the last time of a recording are squeezed
     into one usual row interval of the file. In a log written ten
     times a second whose time column stands still at the end (or
     turns to whole seconds there), a lean pull of twenty rows on
     that last time then lasts 0.1 s. That is too short to count, so
     the points lose airflow (6.0 % on 15 points in the checker's
     test) and neither the airflow analysis nor the fuelling check
     reports it. A side effect of the fix for finding 4
     (`internal/logdata/csv.go`: the rows of a first or last time are
     kept "inside one step of the clock", and that step is taken to
     be the usual row interval). (medium) Fixed: the rows that share
     the first or the last time of a recording are laid out at the
     pace of the rows near them, the longest they can have taken;
     those of a first time end where the next time begins and reach
     back into the pause before them. Three or more of them mark the
     log, as before, so nothing is restored from it. This also covers
     the case the checker named as related (nothing written during
     the pull, then its rows with one time). The file of the fix for
     finding 4 (six seconds at ten rows a second on a clock in whole
     seconds) is laid out as before. Its other case, ten rows on the
     last time of a file written once a second, is now laid out a
     second apart: whether those rows took one second or ten is not
     in the file, and the log is marked. Not handled, and said so in
     both documents: a clock that stands still in the middle of a
     recording and goes on from where it stopped looks like rows
     written in a burst; such rows stay inside the one step.
   - [x] 2. With restoring on, a knock step whose two readings lie far
     apart on the map is placed where the retard was read, and the
     cell between the two readings, and the cell the engine came
     from, are then given 1.0 degree back as running without knock.
     Before `e038624` the event sat half way and kept those cells
     from being restored. (medium) Fixed: every cell from the one the
     engine was nearest to at the reading before the step to the one
     at the reading with the retard is marked. When timing is
     restored, a marked cell counts like one that knocked: it and the
     cells next to it get nothing back. That also holds for an event
     that is ignored for its light load. The timing that is taken out
     stays where the retard was read.
   - [x] 3. A reading beyond the last row or column of the map counts
     as lying next to a reading near that edge, so the event is
     placed half way between them and not where the retard was read.
     (low) Fixed: where a reading lies is counted in cells along each
     axis, and past the last row or column the count goes on in cells
     as wide as the last one. On a map that ends at 6800 rpm in rows
     of 400 rpm, a reading at 7600 rpm lies two rows past the last
     row, and a step between it and a reading on the last row is
     placed where the retard was read.
   - [x] 4. Two readings on cells that touch at a corner count as
     next to each other; half way between them is the middle of four
     cells, and two cells that hold no row of the log lose 3.0
     degrees. (low) Fixed in two parts. An event is placed half way
     only between two readings that lie no more than one row and no
     more than one column apart. That is measured as a distance and
     not by the cells the readings are nearest to: two readings
     20 rpm apart can be nearest to different cells, and two readings
     nearest to cells that touch can lie almost two cells apart. And
     an event placed half way takes no timing out of a cell that
     neither of the two readings lay on. Such a cell has at most a
     quarter of the lookup half way, and the cell with the largest
     share is always one that a reading lay on.
   - [x] 5. Ten rows on one time just before a hole in the clock of
     under ten seconds are spread over the whole hole; the log is
     not marked as having estimated times, and timing is restored on
     them. (low) Fixed: three rows or more that share a time in the
     middle of a recording and had to be laid out over more than one
     and a half usual steps of the column mark the log, and its note
     says why. Rows before a hole more than twice as long as they
     need at the pace of the rows near them are laid out at that pace
     and not over the hole (two rows before a hole of nine seconds
     used to pass for nine seconds). A few coarse steps in the middle
     of a recording that keep their length still do not mark a log.

     Tests for 1 and 5 (they fail on commit `e648200`): in the import,
     the layout of rows on a last, a first and a middle time, and
     "three rows mark, two do not" for each; in the analyses, the
     checker's lean pull in its three forms and a fourth, and its
     drive with ten rows before a hole. Checked by breaking the new
     rules one at a time, 15 changes: the tests notice all of them
     (two only after a test case was added for each).
   - [x] 6. The last row of a log counts for the usual row interval
     of the whole file. Already fixed by 7g (commit `3059f17`); the
     checker's test passes on the current code.
   - [x] 7. A ticked log in which engine speed or load was read on
     the first row only counts as a log that could be used, and
     timing is restored from the other log. (low) Fixed: the rows
     without engine speed or load are counted for each log. If the
     knock retard or the fine knock learning reads below zero on one
     of them, or if more than one row in ten is such a row, the
     result warns, names the log, and nothing is restored. No timing
     is taken out for retard on such a row, since the log does not
     say on which cells. Rows on which the engine was not running do
     not count, also in a log whose load is worked out from the
     airflow and has no value at 0 rpm (that case went wrong in the
     first form of the fix and has a test of its own).

     Tests for 2, 3, 4 and 7 (`knock_apart_test.go`,
     `knock_spot_test.go`): nine of them fail on commit `ca5ee29`.
     They hold the checker's cases and more: a step logged every
     0.25, 0.5 and 1 s with a control drive without knock; the cell
     the engine came from, in four forms; readings past the last row
     and past the last column; nine pairs of readings from a quarter
     of a cell to more than a cell apart; a step across a corner, on
     the breakpoints and a tenth of a column off them; a log placed
     on almost no row, in both orders of ticking; 60 against 61 rows
     of 600 without engine speed; 6000 rows with the engine off.
     Checked by breaking the new rules one at a time: 54 changes, of which the tests notice 53. The one they do not notice changes nothing: it lets a cell without a share of a reading count as a cell the reading lay on, and a lookup never returns such a cell.

   Found while fixing 2, 3, 4 and 7 (line 7k), fixed in the same
   commit (`d1aed37`):

   - [x] Knock retard that was already in place when it was first
     read (at the start of a recording, after a pause, after a
     reading too old to compare with, and so every event of a log
     written less often than every second and a half) was placed
     where it was read, and timing was restored elsewhere in the same
     pass. Where that knock began is not in the log; it may have been
     on a cell the log shows as quiet later on. Fixed: nothing is
     restored while such an event is in the ticked logs. The result
     says so and names the log, and the event list and both documents
     say it too. Timing is still taken out where the retard was read.
     The test (three drives) fails on commit `ca5ee29`: the cell at
     4400 rpm and 2.26 g/rev got 1.0 degree back.
   - [x] A result without a knock event read "No knock activity", and
     its finding "the feedback retard never stepped back in these
     logs", although the knock retard or the fine knock learning read
     below zero on rows without engine speed or load, or more than
     one row in ten was such a row. No event is found on such rows,
     whatever they hold. Fixed: the summary then reads "No knock found
     in the readings that could be used" and names what is left out,
     and the finding says what was read on those rows. The test fails
     on commit `ca5ee29`.

   Changes to the code that no test noticed when the checker changed
   one rule at a time, all three pinned by tests now: rows two cells
   apart counted as touching (tests now hold steps far apart by
   engine speed alone and by load alone); "three rows or more on a
   first or last time mark the log" changed to four and to ten; the
   wording of the refusal when both kinds of unusable log are ticked.
   Statements in the documents that said more than the code did, all
   brought in line: both documents now give the rule for readings
   that lie a row and a column apart (the corner); a reading past the
   edge of the map is placed as the documents say; rows that share a
   first or last time and rows before a hole in the clock are
   described as they are laid out. The checker also noted that
   lift-off in a slow log with "Ignore below load" at 1.0 is now
   dismissed as light load (this is documented, and the setting is 0
   unless changed); such an event still keeps timing from being
   restored between its two readings.

   **Browser check (step 8), so far.** Run on 2026-12-06 between about
   03:47 and 03:57 UTC in a real browser, on a build of commit
   `3059f17`, with scripts kept outside the repository (they need
   Playwright):

   - Every screen in three states (nothing open, demonstration data, a
     made-up tune in the real layout) and all 183 maps: no "null",
     "undefined", "NaN" or "[object" printed, no error in the browser
     console.
   - The editor tools: 9,437 comparisons of what the page sends, and
     of what the draft holds afterwards, with numbers worked out
     separately. None failed.
   - The page side of the fixes above, 51 checks, all passed. A step
     from a second window is refused and the window is drawn again.
     Writing from Review is refused while the page is out of date, and
     then written and verified (the file is in the drafts folder, no
     `.part` file is left, the write box prints no "null"). A block
     with bare carriage returns is pasted row by row. The overwrite
     tick is cleared after one accept, and "Accept everything" then
     leaves the other conflict alone. A recording started in one
     window shows in the other and can be stopped there. A Stop before
     two readings ends the recording with a note. Disconnect in one
     window is seen by the other.
   - The knock event list with its three wordings and notes, and the
     quiet result that leaves a log out.
   - Review with a difference the current tune already carries: the
     line under "Changes the checks do not warn about" says how much
     of it the draft changed.
   - The four analyses on a simulated lean drive, once as logged and
     once merged from two sources by time: every finding the result
     holds is on the page, and the merged log brings the note about
     rows without an engine channel and the same results. This is
     where the defect of line 7h showed.

   One expectation in a script was wrong and was corrected; it was not
   a defect of the program. After two hand edits the page showed four
   suggestions in conflict where the script expected two, because a
   hand edit is repeated in the copy that is kept in step and the
   suggestions cover that copy as well.

   On 2026-12-06 at about 04:07 UTC, on a build of commit `159a1cd`:
   the corrected figure of line 7h is on the page (for the simulated
   drive that runs 12 % lean: "The leanest was lambda 0.88 against 0.78
   commanded (13 % lean)").

   On 2026-12-06 at about 04:25 UTC, on a build of commit `b3c9588`:
   the Live screen through a real terminal device, 27 checks, all
   passed. A stand-in ECU (the program's own simulated ECU, in a
   helper that is not in the repository) sat on a pseudo-terminal, and
   the program opened that like a COM port, so the serial library, the
   port settings and the reading loop were all in the path. A port
   that does not exist is refused with a message. The link comes up
   and 14 values are read at about five readings a second with none
   missed. With no tune open the firmware id is shown with "No tune is
   open to compare with"; opening a tune elsewhere brings the mismatch
   warning onto the page without a reload, and an ECU with the tune's
   own id reads as a match. A recording is saved as a whole file in
   the data folder and opened as a log. The trouble codes are read
   with the page's own button. A port that opens without an answer
   says what to check. When the other end of the port goes away, the
   link ends within a second, the recording is saved without a Stop,
   the Live screen says why and offers Connect, and a second window
   on the Maps screen gets the message (line 7i). Nothing printed by
   mistake, no error in the browser console. This is a Linux
   pseudo-terminal, not Windows and not Bluetooth: it says nothing
   about the real tuner.

   On 2026-12-06 at about 12:24 and 12:34 UTC, on a build of commit
   `e648200`, through the same kind of terminal device. Line 7j: when
   the terminal device stops taking what the program sends, so that
   the program's write blocks, the link ends by itself 25 s later,
   the recording (29 readings) is saved and the Live screen says that
   the port is not responding; 9 checks, all passed. And a
   termination signal sent to the program while a recording runs:
   the recording (16 readings) is saved as a file and the program
   ends with exit code 0 within 0.2 s. That is Linux; what closing
   the console window does on Windows was not tried.

   On 2026-12-06 at about 14:02 UTC, on a build of the tree of commit
   `f486464`, with two browser windows on one program: the log folder
   (findings D and E) and the two page fixes that go with them; 47
   checks, all passed, no error in the browser console. Start screen,
   in both windows: a log that appears in the watched folder is listed
   and counted without a click; a new file that is not a log is named
   under "Not opened" with the reason, is still named seven seconds
   later, and is opened and dropped from that list once it is a log;
   another folder chosen with the switch on shows in both windows,
   the two logs lying in it are listed with an Open button and are
   not opened, the count starts again at 0, and a log that appears in
   it afterwards is opened and counted. After a log file grew: the
   Logs screen fetches the log again without a click and its chart is
   headed with the new number of samples, the Maps screen asks for
   the placement of the logs again and keeps a value being typed into
   a cell, the Review screen asks for the effect along the drive
   again. On the Review screen the note field keeps its text, the
   keyboard and the caret across that redraw, and typing goes on
   where it was (the made-up tune of the earlier checks was open as
   the current tune for this, since a note is only asked for a tune
   that can be written, and the demonstration tune is never
   written). The server and serial tests pass with the race detector
   on the same tree (239 s and 5 s).

   On 2026-12-06 at about 14:26 UTC, on a build of the tree of commit
   `7e97743`, with three browser windows on one program (line
   7l); 31 checks, all passed, no error in the browser console. The
   airflow analysis is run in window 1 on a log the watcher opened
   (the first half of a simulated drive), and windows 2 and 3 are
   opened on its result; window 3 is cut off from the program's
   news. The file grows to the whole drive and is read again. In
   windows 1 and 2, without a click: the Result card says that the
   log was read again, no accept button is left, the card offers
   "Run again", the card of the analysis on the left says so, and
   the Auto-tune tab stops counting the suggestions. In window 1 a
   setting that was being typed keeps the keyboard and its text. In
   window 3, which still shows the accept buttons, "Accept
   everything" is refused with the reason, the draft stays as it was
   and the window then shows the notice. Run again from the Result
   card, the new result has no notice and its 27 suggestions are
   written to the draft. Window 2 is not told about that run and goes
   on showing the earlier result, marked, until it is loaded again.

   On 2026-12-06 between 14:34 and 14:39 UTC, on a build of the tree
   of commit `f16d24b`, the scripts of the earlier checks were run
   again, because the Auto-tune screen is drawn in two parts since
   line 7l: the walk through every screen in several states (183
   maps, no text printed by mistake, no error in the console), the
   arithmetic of the editor's tools (9,437 comparisons, none failed),
   the write gate, the one-time tick for conflicting cells and the
   recording in two windows (51 checks, none failed), the knock event
   list, the findings of the four analyses on the lean drive, and the
   carried difference on the Review screen. All passed. The
   independent checks were running on the same machine at the time.

   Still to be done in a browser: the same pass once more if the
   independent checks lead to changes, on the commit that is then the
   last one.

2. **Windows build.** `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build
   -trimpath -ldflags "-s -w" -o gc8tune.exe ./cmd/gc8tune` from the final
   commit, with its SHA-256. The file is handed over directly and is not
   committed.
3. **Final report** with everything listed under "Not verified" below.
4. **Hand-over for an outside audit** (step 11): done in commit
   `1b85f39`. The owner asked on 2026-12-06 for something to give to
   Codex so that it can audit the program. `AUDIT.md` in this folder
   says what the program promises, where the code and the tests of
   each promise are, what to go after, how to build and test, what
   earlier reviews did and where they stopped, what is not verified,
   and how a finding should be reported (a failing test); it ends
   with a prompt for a coding agent. `AGENTS.md` is a short note
   that such agents read by themselves: where the brief is, and
   which kinds of defect count as the most serious in a review.
   Pull request #1 is open on this branch since 2026-12-04. It was
   opened from the owner's account, not by this work; it holds
   everything that is pushed, and nothing about it is changed from
   here unless the owner asks. **What an outside audit reports
   still has to be acted on** when it comes in: reproduce each
   finding, fix it with a test, bring the documents in line, and add
   the work to the table.
5. **Comparison with other tuning software** (steps 12 and 13). The
   owner asked on 2026-12-06 to look at RomRaider, FastECU and similar
   tuning software "to ensure this new program has the latest and
   greatest".

   - Step 12, partly done: run `wf_094d0aca-29b`, started at 17:26 UTC,
     ended by the usage limit at about 18:20 UTC. The seven surveys
     are in (their notes are in `scratchpad/research/`, their results
     in the journal of the run); the two agents after them never ran.
     To finish: start the same script again with the run id
     (`resumeFromRunId`), which reuses the surveys.
     Seven agents: one lists what gc8tune has; RomRaider's editor,
     RomRaider's logger and FastECU are read from their source (clones
     outside this repository, at `/home/user/romraider/romraider`,
     commit `8c74f43`, and `/home/user/miikasyvanen/fastecu`, commit
     `2b78301`; both are GPL, nothing is copied from them); three
     read the documentation of other tools on the web (other Subaru
     and period-ECU tools; log analysis and auto-tune tools; the
     editors professionals use). Then one agent works out what
     gc8tune lacks and what is worth building, and one tries to
     refute that list. Each keeps notes in `scratchpad/research/`
     (`<name>.md`, `gaps.md`, `challenge.md`), so that a run that is
     cut off leaves them behind. If it is cut off: start the same
     script again with the run id (the surveys that finished are
     reused), or read the notes.
   - Step 13a, done (commit `1cbeedb`): the choice **Logged** on the
     Maps screen. `/api/trace` takes `channel=k:<key>` or
     `n:<column name>` and answers with the mean (weighted by time),
     the lowest and the highest reading of the rows nearest to each
     cell, their number and time, the logs that lack the channel and
     the logs left out for another unit. Tests in
     `internal/server/logged_view_test.go`; 23 deliberate changes were
     each noticed; browser check 19 of 19 (script in the scratchpad,
     `feat/pw-logged.js`, not committed). The logs of a request are
     now taken once each, in the order in which they were opened
     (`logsByID` in `session.go`): a log named twice used to count
     twice in an analysis and in the shading.
   - Step 13, the rest, not started: build what the comparison shows
     to be worth having for this one car. The limits stay: the program
     never writes to the ECU, nothing is copied from other tools or
     from the vendor's files, every suggestion shows its evidence
     and is accepted by hand. Each part gets tests, its place in the
     documents and a pass in a browser. The line is 6 points as a
     guess; the table is updated when the list is in.
   - Step 13b, started: say by hand what a column of a log is. The
     importer's own warning asks for it ("map them by hand before
     analysing this log") and nothing offered it. Done and pushed
     (commit `07c31d0`): the importer believes a hand setting within
     limits (the unit must convert, the checks of the channel apply,
     more than one reading in a hundred outside the range of the
     channel and the column is kept as written and not used); tests in
     `internal/logdata/by_hand_test.go`. Done and pushed as well
     (commit `29db64c`): `internal/server/columns.go` and changes in
     `logs.go`, `server.go`, `session.go`: settings by
     `logdata.Normalize(column name)` (the name as the file writes it,
     without its unit), kept in `<data folder>/columns.json`, `GET` and
     `POST /api/columns`; logs opened from a file keep their bytes so
     that they can be read again; on a change the open logs with a
     column of that name are read again and the results made from them
     are marked, with the reason. Tests in
     `internal/server/columns_test.go`; 32 deliberate changes were each
     noticed. Still to do: a "Columns" card on the Logs screen
     (`logs.js`), the documents (user guide, safety and limits,
     capability map, README, AUDIT.md; they must also say that the
     bytes of opened log files are kept in memory), a browser check.
   - After step 13: the independent checks (item 1) are run on the
     commit that holds the new parts as well, and the pass in a
     browser is repeated on it.

6. **Outside review of 2026-12-06** (step 14). The owner had ChatGPT
   review commit `26e6b0b` and passed on a zip with the review, the
   output of its tests and the tests themselves. It is kept as it came
   in `docs/reviews/2026-12-06-chatgpt/received/`; the file
   `docs/reviews/2026-12-06-chatgpt/README.md` lists the 27 findings
   with a number each (1.1 to 5.5), the test of the review that shows
   it, and its state. **That table is the list to work from**; it is
   updated in the commit of each fix and is what goes back to the
   reviewer.

   - Checked here on 2026-12-06: the 25 Go tests of the review, put
     into a copy of commit `26e6b0b`, all fail as the review says.
   - **Work item 1 is done** (commit `30dd6da`, findings 1.1 to 1.4).
     What was done and the tests are in the table of the review
     folder. In short: the maps screen sends and asks by the map that
     is drawn and takes nothing while another map is being fetched;
     a written draft is named by its SHA-256 in links and in the
     round-trip check; a result of the ignition analysis is tied to
     the reference it read; a file of this calibration with another
     ROM or car id opens for looking only. The review's three Go tests
     for these findings are in the suite
     (`internal/server/review_2026_12_06_test.go`, two adapted, each
     change marked "Changed here:"). Browser checks are in
     `docs/reviews/2026-12-06-chatgpt/checks/`: `work_item_1.cjs`
     (37 checks; it needs the program built and a plain tune written
     by `GC8_WRITE_PLAIN_TUNE=<file> go test ./internal/server -run
     TestWritePlainTune`) and `map_navigation_port.cjs` (the review's
     probe in Node; fails on `26e6b0b`, passes now). The review's
     other two browser checks (5.1, 5.4) have not been repeated yet.
   - One thing for the owner out of 1.4: the program now works only
     on a tune that names ROM `1604680405` and car `subaru_gc8g_wrx`
     or `subaru_gc8f_wrx`, which is what the vendor's published base
     maps for this car name. Whether the tune read from the owner's
     car names the same cannot be seen from here. If it does not, the
     Start screen says so and names the ids, and the definitions have
     to be checked against that ROM before it is added.
   - **Findings 2.1 to 2.3 are done** (commit `73a55dd`): timing given back
     and duty raised are held where the logs show knock, a lean mixture,
     boost over target or near the fuel cut on the cell (for duty: at its
     engine speed), or lack a reading that could show it. The rule is in
     `internal/autotune/against.go`; a held change is listed with its
     map (`MapChange.Held`), counted on the page and never accepted. The
     review's three tests are in the suite as received; the review's test
     of 1.3 had its log given the readings, marked "Changed here:".
     Browser check `checks/work_item_2.cjs`, 22 of 22.
   - Next: 2.4 to 2.7. The fuelling check and the MAF calibration are to
     ask the same file (`stops(lessFuel)` and `stops(lessAirflow)` name
     knock and a lean mixture so far and are not used yet). What a
     missing reading means for taking fuel or airflow out is decided
     with 2.5 and 2.6.
   - Order: work item 1 first, in a commit of its own (the review asks
     for that), then items 2 to 4 one family of failures per commit,
     then item 5. After each family an agent that did not write the
     fix tries to break it (line 14-6).
   - For each finding the expectation of the review is looked at
     before anything is changed. Two are in doubt and not decided:
     2.6 (rows with moving throttle and no long-term trim, which read
     rich like the steady rows beside them, are expected to hold the
     cell) and 2.5 (what makes a mixture column a wideband the
     program may remove fuel on).
   - Each fix: a test in its own package that fails without it, the
     documents in the same commit, the table in the review folder.
   - The uploaded `…-main.zip` holds the README of the `main` branch
     and nothing else; the program is on this branch only.

7. **Oxygen sensors: the owner's rule** (given 2026-12-06): the program
   reads and tunes with either a narrowband or a wideband; tuning from
   5000 rpm on only with a wideband. Every log of the car so far is
   narrowband only; the wideband at hand is an AEM 30-0310.
   - Done (line 16a, commit `73a55dd`): in the rule for timing given back and
     duty raised, a front oxygen sensor reading counts as a reading of
     the mixture on cells the ECU reads below 5000 rpm, and from 5000 rpm
     on only a wideband does (`wideOnlyRPM` and `reachesHigh` in
     `against.go`). The reason of a suggested change says when only the
     narrowband read its cell.
   - Put to the owner: the staged e-tuning document of the review
     repository (`review/staged-etuning.md`) asks for a qualified
     wideband before any power-oriented change under load and says that
     a stock narrowband alone cannot establish a rich mixture. The code
     follows the owner's rule. If the owner wants the stricter one, it
     is a change of `wideOnlyRPM`, its tests and the documents.
   - Done (16b, with `ca5ccf5`): the fuelling check and
     the MAF calibration. The fuelling check suggested fuel only from a
     wideband already; the MAF calibration took closed-loop trims at any
     engine speed and now takes none from 5000 rpm on or from a row
     without an engine speed reading.
   - Open (16c): the AEM 30-0310. Its analog output (volts to lambda)
     is taken from AEM's own manual before anything relies on it; then
     the tune's wideband calibration (`wideband_cal`, used when
     `wideband_enable` is on) is checked against it, and a log of the
     AEM recorded apart (for example through the auxiliary input of the
     vendor's adapter) is merged by time. Its serial output is read on
     a port of its own by line 19e: shown on Live since the commit of
     21:17 UTC (19e-1), then recorded (19e-2a, 19e-2b) and counted once
     confirmed (19e-3).
8. **Tune Lab hand-off and staged e-tuning** (lines 15 and 17). The
   owner passed on ChatGPT's comparison of its Tune Lab with this
   program (2026-12-06, 23:49 UTC); the review repository
   (`gc8amir/gc8amir-GC8-Tune-Lab-Review`) holds the same comparison
   and an issue for staged e-tuning. The hand-off asks that the owner's
   tune files and drive logs stay out of Git.
   - First: the shape of `pe_delay` (1×5 in the owner's newer files,
     1×4 in the definitions) and the `spark_charge_temp` values that do
     not sit on the assumed step. Until that is settled an edit to such
     a file must not be offered as if nothing were in doubt.
     Settled for `pe_delay` on 2026-12-07 (07:40 UTC): 1×5 is the size
     the beta's definitions give the table; such a file can be worked
     on, and that table is kept as it is and cannot be edited ("Commit
     by commit"). The `spark_charge_temp` step is open (line 22d).
   - Then: tie each drive to the tune it was recorded with (also finding
     3.9 of the review), the duty-mismatch quarantine (4.2) and the fuel
     cut at each row's barometric pressure in the warning (4.1, with the
     fourth probe of the review's ignition file).
   - Staged e-tuning (issue 2 of the review repository): the closed-loop
     cruise revisions end to end, with restart and rollback replay.
     Sized when started.
   - Issue 1 of the review repository asks for an entry after each
     pushed step. The owner said on 2026-12-07 to work with Codex as
     equals, so the entries are posted there from now on.
9. **Work with Codex** (lines 17, 18 and 20). Codex and this side are
   equal partners; the owner chooses whose turn it is; each pushed step
   is reviewed by the other. The companion repository
   (`gc8amir/gc8amir-GC8-Tune-Lab-Review`, private) holds a copy of
   this folder that started from the files of `ba77885`.
   - State on 2026-12-07: the turn is here. Codex's two branches are
     checked out beside this repository for reading. Neither is merged.
   - Both sides wrote a rule for what holds more duty and more timing:
     `internal/autotune/against.go` here (commit `73a55dd`) and
     `protection_evidence.go` with `wideband_source.go` there. They
     differ where the owner's rule and the staged e-tuning document
     differ (open item 7): here the front oxygen sensor counts below
     5000 rpm; there no narrowband reading rules out a lean mixture
     under load. One rule has to come out of the two.
   - First actions: review `24b395e` by agents that did not write it,
     each finding with a second agent that tries to refute it; apply
     its changes to this folder with a three-way merge; settle the
     rule; run both sides' tests and Codex's replay
     (`review/probes/replay-checkpoint.py`); post the review and the
     pushed commit in issue 1 of the companion repository.
   - Left over from 14-2a: the check of the new document text against
     the code, sentence by sentence (run `wf_19a5cd04-f63`), was ended
     by the usage limit before either agent reported. The text changes
     again with the merge, so the check is run on the merged text.
   - Seen once: `TestFaultOnTheLinkKeepsTheRecording` failed in a full
     run (the test asked for the outcome of the recording before the
     server had put it away) and passed 30 times out of 30 on its own,
     on this commit and on `ba77885`. Codex's branch changes the test to
     wait for the outcome; that comes with the merge.
   - Another session of the owner (the project thread) asked at 00:38
     UTC that this work be handed over to it. The owner then wrote here
     and asked this session to finish, so the work stays here; the
     other session was told.
   - Only in this session's scratch folder, lost with it: the seven
     surveys of other tuning software (step 12). What they show to be
     missing goes into the repository with line 19.
10. **State on 2026-12-07, 04:08 UTC, and what comes next** (lines 18,
    21 and 22).
    - Pushed: `1ff049a`, the merge of Codex's `codex/oxygen-and-boost`
      (`24b395e`). Two sets of rules now hold timing given back and
      duty raised, and a change goes through only where both let it:
      `against.go` (what the logs show at an engine speed) and
      `protection_evidence.go` (the readings on each row of a cell).
    - Decided here in the merge, and the owner can overrule each: only
      a wideband whose source was confirmed counts by default; the
      setting "Count the front oxygen sensor below 5000 rpm" (off by
      default, in the ignition and boost analyses) lets the stock front
      sensor count on cells read below 5000 rpm; a reading counts as
      lean from 4 % and under load, boost as over target beyond the
      on-target window; a commanded lambda from 0.995 up is no
      enrichment. Codex's branch held every increase on any drive with
      a wideband; measured on the simulated mixed drive after the
      change: 27 of 42 cells get timing back with a wideband, 16 with
      the front sensor and the setting, none with the front sensor and
      the setting off.
    - The owner's instruction of 2026-12-07, about 03:55 UTC: commit
      more often. From here on every fix is committed and pushed by
      itself, with its test and its document sentence, and this log
      follows every few commits.
    - Review of `24b395e` (run `wf_af42fa75-664`): the log-import and
      analysis reviewers have reported; the server and page reviewers
      were still running at 04:00 UTC. Their probes are in the scratch
      folder only. Still open in the merged tree, in this order:
      A3/L3, a generic "Knock Correction" column and every recording of
      the program's own link are for display only, so they give no
      knock finding and take no timing out (they did at `52d0f2a`);
      A4/L4 with A6, A12 and line 16b, an airflow point that closed-loop
      rows a few kPa over the barometer lie on is held in both
      directions, a full-throttle crossing the log cannot classify is
      not held, an upward correction is faded into the neighbours of a
      held point, and rows from 5000 rpm on still size the curve
      without a wideband; A10/L5, a front oxygen column set by hand
      loses the narrowband lean check; A11, Codex changed tests of this
      side to pass and each is to be looked at; L6, pressure worked out
      from relative pressure is blank on rows without a barometer
      reading; L8, a controller column without a unit can never be
      confirmed.
    - Then: Codex's connection revision `4bb4cb5` (line 22b), its
      probes for `52d0f2a` and the cross-log overshoot rule (22a), the
      merge of `codex/staged-cruise` (line 17), a checkpoint in issue 1
      of the companion repository and the review in pull request 4.
    - The other chats (read to their start on 2026-12-07, 03:25 UTC).
      The owner's project thread (branch `claude/project-thread-tc5f8u`,
      not pushed) is building three parts of line 19: holding the link
      with reconnect and re-identification, finding the tuner's port
      with the identify request, and readings remembered per ROM id.
      The split it proposed is taken: those three there; the wideband
      on a second port and the comparison against both vendor builds
      here; this side merges. It edits `internal/server/live.go`,
      `logdata/csv.go` and `live.js`, which the merge and `4bb4cb5`
      change as well. A message cannot be sent from this session to a
      chat of the owner's project. The thread merged this branch into
      its own by itself (`cafd114`, `6a7d12b`), and its pull request 2
      was taken in at 04:16 UTC.
    - Found in those chats and on GitHub: the vendor's logs of this car
      show the adapter trying CAN first and then SSM2 on the K-line;
      projectLAMBDA reaches the tuner through a Windows Bluetooth
      socket; the link is noisy (headers and checksums that fail,
      drops). The SSM client of this program already skips the K-line
      echo, so a wired cable would use the same serial path; that is
      not tried on hardware.
11. **The owner's goal of 2026-12-07, and what follows from it** (line
    23). In the owner's words (03:55 and 04:00 UTC):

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

    Said by the owner the same night: gears 4 and 5 at full throttle
    are driven on a track ("I'll be on a track", 04:02 UTC, in the
    project chat). To Codex, by its comment of 03:58 UTC in issue 1:
    the target for the link is "live display and saved CSV logging with
    every supported parameter selectable together", and projectLAMBDA
    handles the writes.

    How it is read here (the owner can correct any of it):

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

    - The stages, as a first draft that the design (23c) will fix:
      (1) the link and the engine's health, with a baseline of idle and
      cruise; (2) cruise and light load in closed loop, which is Codex's
      staged cruise loop (line 17); (3) boost at part throttle; (4)
      full throttle in third gear up to 5000 rpm; (5) full throttle in
      third gear to the top, with the wideband; (6) full throttle in
      second and first gear; (7) full throttle in fourth and fifth gear,
      on a track; (8) a check drive of the final map in every gear, and
      the report.
    - There already: the live link with reconnect, the search for the
      tuner and the values kept per ECU (pull request 2, merged); the
      recordings; the four analyses with the two sets of rules; the
      draft with the three-way overlay and its checks. In the companion
      repository and coming in with 23b: which tune is installed, drives
      paired with it, every standard value in one scan.
    - Missing: lines 23c to 23m.
    - The gap that needs the owner (23d): knock information on the live
      link. The link reads a standard knock value (address 0x22, shown
      as "Diagnostic knock signal (unverified)") and a knock switch. What
      they mean on this ECU is not confirmed, so they are for display
      only. The program also holds one address for the advance
      multiplier, marked unverified. Ways to close the gap without the
      vendor's program being taken apart: the vendor names the three
      addresses or agrees in writing; the owner's own projectLAMBDA
      settings file, if it holds his logging profile with addresses in
      plain text; a comparison of what this program reads at the
      standard address with the owner's projectLAMBDA logs of the same
      stretch of road, which can support a meaning but not prove it,
      because the two programs cannot record at the same time. Until
      then a stage under load is recorded with projectLAMBDA and read by
      this program afterwards.
    - Not done, and why: the addresses are not copied out of the
      vendor's program. The owner asked the project chat for it (04:01
      and 04:02 UTC). Both sessions there declined, and this one keeps
      the same rule: the installer's licence forbids decompiling except
      where the law expressly permits it (`docs/vendor-software-scan.md`,
      "About the licence"), and nobody here can say that the law permits
      it in his case.
    - `bad-antics/blackflag-ecu`, which the owner asked to have looked
      through (about 04:11 UTC), holds nothing for this car. Its 23
      files hold no source code; the program itself is a download of
      163 MB that was not fetched and not run; its vehicle lists begin
      in 2014 for Subaru; the rest are general tables of connectors and
      protocols.

12. **State on 2026-12-07, 05:06 UTC, and what comes next** (lines 23n
    to 23r).
    - Pushed since item 11: `f62aee5` (Codex's stack merged),
      `abb3f63`, `abb7b93`, `81a6f3c` (Codex's three findings on the
      reconnect code), `5c30fc1` (late answers), `45edbb5` (the test
      Codex asked for). Each has its entry under "Commit by commit".
    - Codex meanwhile (companion repository, branch
      `review/lambda-parity`, head `5de7a01` at 04:47 UTC; issue 1,
      comments of 04:28, 04:36 and 04:47 UTC):
        - `b2f64b3`: a recording starts with the first complete
          reading, the age of the reading is shown, a damaged answer is
          asked for again sooner.
        - `39efe10`: its own study of the owner's two uploads, a plan
          of six commits, and a defect it reproduced in this program's
          log import (line 23r).
        - `7ef90ea`: the owner's words to Codex. "Make sure to leave a
          full work log with every commit so the two of you can figure
          things out." And: "It figured out how to get more information
          from the ECU 4800baud polling rate through a workaround",
          which both sides are asked to use. Codex also records that
          the owner's computer runs Windows on an ARM processor and
          that projectLAMBDA runs on it over the Bluetooth adapter.
        - `a3ccb9e`: that workaround as an option on the Live screen
          for a reading that fits one request: the request is sent
          once and the ECU keeps answering. On the simulator 202
          readings in ten seconds against 52. Also recordings written
          to disk as they are made, a list of them to download, and
          builds for Windows on ARM, x64 and x86.
    - What the workaround is, as far as this side knows it: the read
      request has a byte after its command that says whether the ECU
      answers once or keeps answering (RomRaider calls the second fast
      polling; both uploads use it). A reading of the standard set is
      58 bytes out and 23 back; at 4800 baud that is 81 bytes, about
      169 ms, so at most 5.9 readings a second when every reading is
      asked for, and at most 20.9 when the ECU keeps answering. Those
      are limits of the wire worked out by arithmetic. Nothing was
      measured on this car, by either side. Whether this ECU of 1999
      keeps answering at all, and whether the vendor's adapter passes
      on answers nobody asked for, is not known. The second lever is
      fewer bytes per reading: slow values read less often than fast
      ones (line 23f). The other project chats were read again at
      05:02 UTC: nothing about a workaround is in them.
    - The rule "identify and read these addresses, nothing else": a
      continuous read is a read of addresses that is answered more
      than once. This side takes it to be inside the rule, and will
      write that into `AGENTS.md` with the merge, so that the owner
      can overrule it. What ends such a read is another request, and
      that request must again be identify or read.
    - From the study of the PROTOCOL app (GPL, nothing copied; the note
      is kept outside the repository): its wait for an answer is 300
      to 400 ms with no repeat inside a reading, against 1.2 s three
      times here; it keeps a recovery copy of a running log; it has no
      knock values, no reconnect and no marker; its trouble-code table
      is for a later ECU. It measured about 37 readings a second for 5
      values on its authors' car, a 2006 six-cylinder, not this one.
    - Next, in this order: answer Codex in issue 1 (what was fixed,
      what `5c30fc1` means for its continuous read, where the rate
      figures come from); merge its second stack (23q); the date
      defect (23r); the SubieScope study when it reports (23o); then
      the design of the coach (23c), which the review run still
      working on Codex's first branch has to finish before (only one
      such run at a time).
    - Still owed from before: the server and page reviewers of the run
      on `24b395e` have reported, two checks of their findings are
      still running (line 18); the open findings of line 22c.

13. **State on 2026-12-07, 05:50 UTC: the continuous read is merged**
    (lines 23q and 23s).
    - Item 12 says that what ends a continuous read is another request.
      That was wrong. Codex's code ends it with a serial break and then
      watches the line until nothing has arrived for 1.2 s. Another
      request sent while the ECU is still transmitting would collide
      with it on the one wire; a break cannot be read as a request.
      This side takes the break to be acceptable and has written it
      into the rule as the one exception. **The owner has not ruled on
      it.** If he refuses it, the continuous read has to go, or be
      ended by switching the ignition off.
    - What nobody knows yet, and only the car can show: whether the
      1999 ECU repeats its answers at all; whether the vendor's
      Bluetooth adapter passes a break on to the ECU's line; whether it
      forwards answers nobody asked for; the rate that results. By
      arithmetic the wire allows at most 5.9 readings a second of the
      standard set when each is asked for and 20.9 when the ECU
      repeats them. The simulated car reaches 5.4 and 20.
    - The parked test that answers it is in the user guide ("Parked
      comparison of polling and continuous reads"): two recordings of
      60 s, one polled and one continuous, on the port named with
      `-continuous-port`.
    - Found in the review, not fixed (line 23s):
        - R1. A connect by polling does not look at the line before it
          asks the ECU to identify itself. If a link was retired with
          the ECU still repeating its answers, the next connect reads
          those answers. With the same set of values they have the
          length of the answer that is expected. Proposed: watch the
          line before identifying and refuse with a clear message.
        - R2. A break may not pass a Bluetooth adapter. Then no stream
          can be ended from the program, and the first try leaves the
          ECU repeating until the ignition is switched off. A second
          way to end a stream would be a request (identify) or zero
          bytes, as other tools do. That widens what is put on the
          line, so it is the owner's decision.
        - R3. Disconnect waits `LinkWait` (5 s by default) for the
          reader, and a stop takes up to 2.65 s. With a shorter wait
          the port is closed under the stop and the status reports a
          stream that could not be stopped. Not reachable with the
          defaults.
        - R4. The simulated car shows -64° as its diagnostic knock
          signal: the simulator fills values by their key, and that
          value lost its key in `1ff049a` (this item named `f62aee5`
          before, which was wrong). Fixed on 2026-12-07 with the
          commit "sim: the simulated car fills the two ignition values
          that have no log key".
    - An idea for the first stage of the coach (line 23c): one parked
      "link test" that measures the polling rate, tries the continuous
      read and its stop, and writes down what it found, so that the
      driver never has to choose the mode.
    - The review run on Codex's first branch (`24b395e`, line 18) has
      finished; its findings are still to be collected and posted.
    - Next, in this order: the review of the continuous read to Codex
      in issue 1; R4 (small); the date defect (23r); what the two
      studies of the owner's uploads are worth (23o); collect the
      review run of line 18; the design of the coach (23c).

14. **State on 2026-12-07, 06:41 UTC: Codex's review of `037da41`**
    (lines 23t-1 to 23t-4 and 23r).
    - Codex's review (issue 1, 05:49 UTC) holds on the merged tree:
      its five fixtures were replayed on `ba458cb` and every finding
      showed. The reader findings are fixed with line 23t-1; how is in
      the commit's entry above and in the comment on `Client` in
      `internal/ssm/ssm.go`.
    - The rule in one sentence: no read is written whose answer could
      be mistaken, by its size, for one that may still arrive; when
      that cannot be had, the ECU is asked to identify itself, and the
      identification settles what was asked before it.
    - It rests on answers arriving in the order they were asked for.
      That is how a serial line and a Bluetooth serial link work; it
      was not measured on the vendor's adapter.
    - Three things for the parked test on the car (user guide, "Parked
      comparison of polling and continuous reads"), in addition to
      those of item 13: does the ECU answer a read that names its last
      address twice; does it answer an identify request while values
      are being read; does the adapter ever deliver an answer late.
      The trace of the Live screen shows each request and answer.
    - Still open from the same review: the time limit of a lost link
      (23t-2), the status of an older recording (23t-3), the saved
      selection (23t-4), the date in imported logs (23r). A background
      run is writing the fixes; each gets its own commit and entry.
    - R1 of item 13 gains weight: after a link was retired with the
      ECU still repeating, the next connect sees answers nobody in the
      new ledger asked for. They are refused now where they have
      another size than the one asked for, and the ECU is asked to
      identify itself; where they have the same size they are still
      taken. The check of the line before identifying remains to be
      built.
    - Next, in this order: the independent review of this change; the
      background run's fixes; the simulated car's knock value (R4);
      the check of the line before identifying (R1); what the two
      studies of the owner's uploads are worth (23o); the review run
      of line 18; the design of the coach (23c).

15. **State on 2026-12-07, 06:53 UTC: what the owner's uploads and the
    other loggers are worth** (line 23o).
    - What was read: the two archives the owner uploaded (SubieScope
      0.7.1, a logger with guided tests; PROTOCOL, a logger for a
      phone), `bad-antics/blackflag-ecu`, and, for one question, the
      sources of RomRaider, FreeSSM, LibSSM2 and FastECU. All of it is
      under the GPL or was treated as if it were: facts and ideas were
      taken, no code and no text. None of it was run. The two long
      studies are in the session's scratch folder and are not part of
      the repository; what follows is what they are worth.
    - Already in the program: the continuous read (line 23q), a
      recording written to disk while it is made, the age of the last
      reading, a damaged answer asked for again at once.
    - For the coach (lines 23c and 23e), from SubieScope's guided
      tests:
        - A test is three things: the values it needs, a list of
          steps, and one function that judges the recording. A step
          is an instruction, a goal, the live values to show with the
          range expected of each, and hints that appear while a
          condition holds. The verdict of a test is its worst
          finding. The runner does not change when a test is added.
        - While a test runs, only its values are read. That is the
          automatic choice of values the owner asked for, and it is
          what makes the readings fast: the rate falls as the count
          of addresses grows.
        - The judging function selects rows by condition, so it runs
          on any older recording as well. A rule that changes can be
          applied to every drive already made.
        - A pull is judged for quality before anything is concluded
          from it: where it started and ended, whether the throttle
          dipped, the rate of readings (SubieScope asks for a repeat
          below 6 a second), dips in engine speed, its length. Each
          failure comes with a sentence that tells the driver what to
          do differently.
        - A table of faults and the verdict expected of each, run
          against the simulated car, keeps every threshold from
          changing by accident.
    - What SubieScope does not have and the coach needs: a plan
      across tests (what comes next, what the last verdict was), the
      gear as a condition a step can test, a count of repetitions, a
      warning that stays on once raised and ends the step, a check of
      the rate before a step starts, and any output toward a tune.
    - For the link (lines 19, 22g and 23s):
        - A connection message that tells three cases apart: nothing
          came back; only the program's own request came back; bytes
          came back that are no answer. The time one reading takes,
          shown beside the status.
        - The last few thousand frames in both directions, kept at
          all times and offered as a download, headed by the ROM id
          and the port. With an adapter of unknown design that is the
          evidence for every silent spell.
        - A value whose address is not confirmed for this ECU, read
          alone once at connect and dropped if it gets no answer.
        - Several named sets of values, switched only while nothing
          is being recorded.
        - A key that marks the current row of a recording.
    - A fact about this car from the same reading: its ROM id is not
      in the RomRaider logger definitions that SubieScope ships
      (version 370; the oldest entries there are from 2001/02). No
      address for the advance multiplier, the fine learning or the
      feedback retard of this ECU comes from that source. What the
      live link can show of knock stays the two standard values at
      0x22 and 0x28, both unverified here (line 23d).
    - How others end a continuous read, which bears on R2 of item 13.
      RomRaider on a serial port sends a break and then empties the
      input, as this program does. Through a J2534 interface it
      writes twenty zero bytes, and so does SubieScope through an
      OpenPort; SubieScope notes that the stream of one 2009 car
      stopped on them. FastECU writes a single-answer read request
      for one address. RomRaider's notes on the protocol say the ECU
      goes on "until it receives another command". So a read request
      may end a stream, and that would stay inside "identify and
      read". Nobody here has tried it: the request would be written
      while the ECU is transmitting on the same wire. Zero bytes
      would be something new on the line and are the owner's
      decision.
    - How others size a request, which bears on line 23t-1.
      RomRaider's logger removes duplicates per logged value and not
      per address, so a value worked out from another one, logged
      together with it, puts the same address into one request twice.
      That was read from its code, not seen on a wire, and it says
      nothing certain about an ECU of 1999. FreeSSM divides a read
      into 33 addresses and LibSSM2 into 36, "which most control
      units from year 2002+ should support". Nothing that was read
      gives a figure for an ECU of 1999. This program stays at 32.
    - Not to be taken: clearing the ECU's memory (a write), the ROM
      reader and the flash writer in SubieScope's tree, and
      PROTOCOL's table of trouble codes, which is the layout of a
      later ECU family.
    - `bad-antics/blackflag-ecu` holds nothing for this car (item 11).
    - Next, in this order: the independent review of line 23t-1; the
      background run's fixes (23t-2 to 23t-4, 23r); the check of the
      line before identifying (R1); the review run of line 18; the
      design of the coach (23c), which starts from the group "For the
      coach" above.

16. **State on 2026-12-07, 07:40 UTC: the server and page findings of
    the review of `24b395e`** (lines 18, 22c, 22h). Run
    `wf_af42fa75-664` finished with 44 findings, each confirmed by a
    second agent: L1 to L8 and A1 to A15 (line 22c) and the 21 below.
    Each is to be replayed on the merged tree before it is fixed; the
    reviewers' probes are in the scratch folder only. The review is
    still to be posted to pull request 4 of the companion repository.
    - Server:
        - S1 (P1): one table of another size makes the whole tune
          look-only, and the documents do not describe the rule.
          Fixed for the known second size and documented (this
          commit's entry in "Commit by commit").
        - S2 (P1): a recording made over the program's own link gives
          no knock finding and no timing reduction; the value at 0x22
          is display-only even when it reads retard. With A3/L3 and
          line 23d.
        - S3 (P1): a column headed "Knock correction" is display-only
          even after the operator sets it by hand to knock retard;
          the server stores the setting, answers 200 and ignores it.
          With A3/L3.
        - S4 (P1): a multiplier column without a unit is not read.
          Same as A2/L1, done with the merge commit; to be replayed.
        - S5 (P1): a recognised wideband column that reads lean under
          load gives no lean finding until the operator has recorded
          a statement for it. Open.
        - S6 (P1): MAF calibration from fuel trims with the stock
          sensor below 5000 rpm is withheld at every breakpoint the
          drive also crossed with the manifold above the barometer.
          With A4/L4.
        - S7 (P1): two sentences about writing the draft are no
          longer kept: the report is saved before the file gets its
          name, and a draft that passed every check is removed when
          the report cannot be saved. Line 22h, with G8.
        - S8 (P2): an accepted step can still be exported after the
          log it came from was read again or its trim column was
          unset by hand. Line 22h.
        - S9 (P2): a file with an unverified layout can still be the
          reference: restoring timing towards it is refused, but
          "Take reference" for the same cell is accepted and written.
          Line 22h.
    - Page:
        - G1 (P1): as S4.
        - G2 (P1): as S2; the Live screen still says the analyses can
          use the recording like any other log.
        - G3 (P1): "Held changes (N)", the "Held:" line of a cell and
          the two "changes held under load" warnings count cells
          whose change is suggested, not held. Line 22h.
        - G4 (P1): a multiplier of unknown scale is listed under
          "Measured", plotted as a fraction and used as "logged IAM",
          with nothing on the page saying it is an estimate. Line
          22h.
        - G5 (P1): a missing wideband also removes fuel-adding MAF
          corrections that closed-loop trims support, and the
          proposed curve ends in a step at the first held point. With
          A4/L4 and A12.
        - G6 (P1): the owner's 5000 rpm rule is not applied to the
          MAF curve. Line 16b, done with `ca5ccf5`.
        - G7 (P1): the two documents contradict each other about real
          projectLAMBDA logs, and the replay the guide speaks of is
          not in the tree. With L7.
        - G8 (P1): steps 5 and 6 of "Write the draft" in the guide
          give the old order. With S7.
        - G9 (P2): a second window is not told that the oxygen
          evidence changed and is not drawn again when its step is
          refused. Line 22h.
        - G10 (P2): "Wideband delay (s)" in the MAF and fuelling
          settings changes nothing for a recording. Line 22h.
        - G11 (P2): the simulated car shows -64°. Fixed (`9e26dfd`).
        - G12 (P2): smaller gaps in the documents: the new write
          refusal and the look-only case are missing from the lists,
          and "knock correction" is still listed as read. The
          look-only case is in the documents with this commit; the
          rest is line 22h.
    - This side's position on the knock group (S2, S3, G2, A3/L3):
      retard that is not verified should count against a change (a
      hold, a finding) and never for one, and a column the operator
      identifies by hand should be used. To be settled with Codex.

17. **State on 2026-12-07, 12:26 UTC: the reader after Codex's review of
    `e4c851a`** (lines 23u to 23z, 23s).
    - Every finding of that review is answered in the commit of this
      update; how is in its entry above and in the comment on
      `Client` in `internal/ssm/ssm.go`.
    - The rule in one sentence, as it stands now: no read is written
      whose answer could be mistaken, by its length, for one that may
      still arrive; it is lengthened with other values the ECU offers,
      and where that cannot be had the ECU identifies itself first.
    - For the parked test on the car (user guide, "Parked comparison
      of polling and continuous reads"), in place of the three things
      of item 14: does the ECU answer an identify request while values
      are being read; does the adapter ever hand over an answer late
      or past another; does the adapter put bytes of its own on the
      line (they no longer stop a connection). A request that names an
      address twice is no longer sent.
    - Next, in this order: the hand-off to Codex; the logging limit
      for the owner (line 23y); the background run's fixes (23t-2 to
      23t-4); the missed poll (23w); the stream-failure probes (23z);
      Codex's pull requests 9 and 10 (23x); the layout findings (23v).

18. **State on 2026-12-07, 12:38 UTC: the logging limit** (line 23y).
    - The hand-off of `d75be25` to Codex is comment 7482091592 on
      issue 1 of the companion repository.
    - The limit on how much is logged at once is the line: 4800 baud,
      480 bytes a second, requests and answers together. Every byte of
      values costs 4 bytes on the line when it is asked for, and 1 when
      the ECU repeats its answer by itself. The program now shows the
      figure for the values read and for the values ticked.
    - What would give more scans a second, in the order of what they
      give: continuous reads (built, parked: the car has to show whether
      the ECU and the adapter keep to them, and the owner has to rule on
      the break); fewer values per stage (the coach, line 23c); fast and
      slow groups when values are asked for (line 22g). A faster line
      would take a request other than identify and read: not done.
    - Next, in this order: the background run's fixes (23t-2 to 23t-4;
      the review of them by the background run is in); the missed poll (23w); the
      stream-failure probes (23z); Codex's pull requests 9 and 10
      (23x); the layout findings (23v).

19. **The owner's handbook, read on 2026-12-07** (line 23aa).
    - The file: *Subaru Performance Handbook*, "Training WRX Edition 3",
      by Brett Middleton and Steve Bijok; hardcopy November 2005,
      electronic copy December 2007 (p. 4). Pages below are the file's
      own ("Page N/470"). The file is not in the repository; facts are
      taken from it, not its text. Every point below was checked
      against the page it cites.
    - How far it reaches for this car:
      - Its Versions, dates, fuels (RON) and power figures are
        Australian (p. 64). It says little about JDM cars (p. 75, 207).
      - It sorts Subaru ECUs into four groups (p. 205): pre-flash
        (Versions I to IV), Flash 99-00, Flash 02 and Flash 04. A
        flashable 1999 ECU such as AE481 fits Flash 99-00. That is a
        reading of the book, which names no ECU part number.
      - p. 205 introduces what follows as a look at "the current
        generation of Subaru ECU". Section 12.2 (p. 206 to 209) is
        headed "Flash 04 ECU Operation"; section 12.3 (p. 209 to 212)
        follows it, and the maps it shows are Flash 02 maps. What those
        pages say is not said of AE481.
      - The authors say it is not a technical reference manual (p. 4).
    - What the program takes from it, point by point:
      - **Intake air temperature** (p. 206, section 12.2): "STi only,
        (MY99/00)". Line 23ag: no reading of intake temperature is
        taken as the temperature of the air.
      - **Knock above 6000 rpm** (p. 212, section 12.3.2): the ECU
        "ignores Knock sensor feedback after 6000 RPM". Whether AE481
        does is not known. Its knock threshold table ends at 6000 rpm
        (`ae481.json`, axis `rpm400`), which neither confirms it nor
        rules it out. Today the program takes a knock retard of zero as
        quiet running at any engine speed. New line 23an.
      - **Learned fuel trim at full throttle** (p. 209, section 12.3):
        trimming from the oxygen sensor happens only in closed loop, and
        what was learned there is applied to the base fuel map. Whether
        the learned part is applied in power mode, the page does not
        make clear; Codex's point 1 found its sources at odds on the
        same question. The program already works power-mode samples out both
        ways (safety document, "MAF calibration"). No change.
      - **The advance multiplier** (p. 212, section 12.3.2): on a scale
        of 0 to 16, "16 being very good, 8 neutral and zero very poor".
        The program gives timing back only with the multiplier at its
        maximum, which is stricter. No change.
      - **Checking the mixture** (p. 239): the book names two accurate
        ways, a wideband meter, or the mixture an ECU reports in its
        data stream where it reports one. It names no engine speed below
        which anything else is enough. The 5000 rpm line stays the
        owner's rule, as the safety document says. For the owner to
        know; no change.
      - **The mixture under boost** (p. 239): Version I to VI engines
        on stock internals at around 1.2 bar typically do well at
        lambda 0.78 (11.5:1). A typical figure, not a limit; the program
        judges the mixture against what the map commands. No change.
      - **Injector duty** (p. 242): the book puts the ceiling at around
        95 %; the program's 85 % is stricter. No change.
    - For the coach (line 23c), not for the analyses:
      - JDM models have speed limiters, and certain models cut boost at
        high road speed (p. 207, section 12.2, which does not say which
        models). The program checks no speed limiter (safety document).
        A pull in 4th or 5th gear has to end before them, or be read
        knowing they are there.
      - Short pulls in low gears give heat soak and knock little time;
        an engine can fail the first time it is held at high load in top
        gear (p. 315; for the track, p. 452). Evidence is kept per cell
        of the maps, not per gear, so the coach has to ask for 4th and
        5th gear evidence of their own.
      - The hot-film MAF of Version V and VI cars is fragile: small
        amounts of dust or oil can cut its output by up to 30 to 50 %
        (p. 207). A MAF correction that keeps growing is a reason to
        inspect the sensor before another pass.
      - The intake pipe carries the fittings for the crankcase breather,
        the blow-off valve's return and the boost control vent (p. 192).
        A leak or changed plumbing there shows as a fuel or boost fault
        (Codex's point 3, on wastegate duty that stops controlling
        boost). The coach has the plumbing checked as stock before the
        first pull.
      - Codes can be read and cleared by hand with the connectors under
        the dash (p. 215 to 216). A coach step never asks for it: it
        would split the logs into before and after.
    - Errors in the book that matter if a figure is copied from it: 1
      bar is given as 14.7 psi (p. 37; it is about 14.5), and its rule
      for converting octane numbers does not match its own example
      (p. 36). Nothing is copied from it.

20. **The Bluetooth and logging check of 2026-12-07, 17:20 UTC** (line
    19c). Two agents read the code at `e1daa40` and ran the tests named
    for each row, and changed nothing. The rows: Codex's parity matrix
    (issue 7) and the Logging table of the capability map.
    - Found to hold, with code and a test: the last port is kept; the ECU
      is identified again at every connect and at every return of a lost
      link, and another ECU (also one with only another SSM id) ends the
      link; nothing is chosen when more than one port answers; a lost link
      is brought back by itself for up to 5 minutes, Disconnect stops the
      trying, and the recording gets a marked gap; dropped answers;
      recordings written to disk as they go; continuous reads only on the
      port named at launch, tried first, ended with a break; the Bluetooth
      names of ports kept in the list (Codex's point of 02:56 UTC, fixed in
      `f62aee5`); the values a recording asked for and those it got;
      recording from the first reading; trouble codes read only; commanded
      mixture, narrowband voltage and measured lambda kept apart.
    - Open, and can be done here (lines 19d to 19i; 19d done at 17:55
      UTC): the two Bluetooth ports are told apart only by whether the ECU
      answers; a tuner that
      Windows has given another COM number is not found by itself, and a
      number given to another device is offered for the tuner; a port in
      use, a port that is not there and a device out of reach get the same
      advice, and an ECU that does not answer gets the same message as the
      incoming port; a Bluetooth link that goes quiet is never brought
      back; the graphs join the readings before and after a return;
      standard-set values the ECU does not offer are dropped without being
      named; a recording's start is kept only as local time in its file
      name; four sentences of the capability map. Without a line of their
      own yet: no test reads the Live page (the message naming a value
      that was not offered, the age of the last reading, the position on
      the map). Why a drive ended (line 23am) is done.
    - Open, larger, not started: fast and slow groups of values with the
      age of each, to be decided by a measurement on the car first; a
      record of how a log was taken with the program's version, the
      transport and the totals of failed readings and returns.
    - Needs the car or the tuner: a first recording on the owner's tuner;
      a lost link and its return; whether the Windows Bluetooth driver
      passes a serial break on and the ECU repeats its answers; the same
      three values recorded by both programs (Codex's parked procedure,
      issue 7).
    - Left to projectLAMBDA: the vendor's own channels (boost target,
      wastegate correction, advance multiplier, fine learning, load) and
      resetting the ECU.
    - The AEM 30-0310, from AEM's own manual (document 10-0310, dated
      2017-07-12, 9 pages, read on 2026-12-07). Outputs: 0 to 5 V analog,
      AEMnet (CAN) and serial RS-232, the last on the blue wire (p. 3,
      p. 7). Analog (p. 6): lambda = 0.1621 × V + 0.4990, AFR = 2.3750 × V
      + 7.3125; below 0.50 V the sensor is not ready, above 4.50 V it has
      an error. Serial (p. 7, p. 9): 9600 bit/s, 8 data bits, no parity, 1
      stop bit; "the value followed by a carriage return and line feed",
      lambda or AFR as the display mode is set. Range 0.55 to 2.00 lambda,
      8.0 to 20.0 AFR; stoichiometric constant 14.65 (p. 1, p. 9). Not in
      the manual: how often the serial line sends, what it sends while the
      sensor warms up or has a fault, how the inline unit (it has no
      display, p. 7) chooses lambda or AFR, and the electrical level of the
      serial line.

## Not verified

- Whether AE481 acts on knock above 6000 rpm. The owner's handbook says
  the factory ECU ignores knock feedback there (p. 212), in its pages on
  a later ECU generation (item 19 under "Open"; line 23an).
- Whether the ECU's intake temperature compensation of the boost target
  works from the intake temperature it reports (address 0x12), and what
  it reads there with no sensor fitted. Along a logged drive and in the
  boost analysis's estimate the reported number is used, and the notes
  say so (23ag).
- A tune file saved by the vendor's beta. None was seen here, and none
  of the owner's files. That such a file holds 188 maps and five
  values in the power mode delay table is inferred from the beta's
  definitions and from Codex's count on the owner's archive. What the
  fifth value does in the ECU is not known, nor whether the stable
  version opens a file that holds five.
- The layout of a real projectLAMBDA log file: no sample log was available,
  so the import was built from the vendor's channel names and tested with
  made-up logs.
- The live-data link on real hardware. It was tested against a simulated ECU
  only, in the program and through a Linux pseudo-terminal. What a
  Bluetooth serial port on Windows reports when its connection drops is
  not known. The program handles three cases: an error on every read
  and write ends the link after three readings and saves a running
  recording; a request that does not come back at all ends the link
  after the longest a reading can take plus 15 s and saves the
  recording; if the port just goes quiet, the link stays up and says
  that it is still trying until it is disconnected. With "Reconnect by
  itself" (line 19a) the first two bring the link back on the same port
  instead; how long Windows takes to let the tuner's port be opened
  again was not measured, and "Find the tuner" was tested with
  simulated ports only.
- The knock value read at address 0x22. It comes from an open-source
  definition and is unconfirmed for this ECU.
- The continuous read (line 23q). Whether this ECU repeats its answers
  when the read request asks it to, whether the vendor's Bluetooth
  adapter passes a serial break on to the ECU and forwards answers
  nobody asked for, and what rate results. Tested against a simulated
  ECU only. That switching the ignition off and on ends a stream is
  expected, not checked.
- Answers told apart by their size (line 23t-1). Whether this ECU
  answers a read request that names an address twice, and an identify
  request in the middle of a session, and whether the vendor's
  Bluetooth adapter ever hands an answer over late or out of order.
  Tested against simulated links only. RomRaider's logger sends
  requests that name an address twice ("Open", item 15); that was read
  from its code and was not seen on this ECU.
- The program on Windows on an ARM processor. The package builds and
  its executable has the right machine type; it was not run there.
- Named logging profiles (Codex's PR 18) and the six switch and relay
  states (PR 19) on the owner's ECU and tuner: tested against simulated
  ECUs only.
- The Bluetooth marks of the port list, the renumbered tuner and the
  reasons a port did not open (line 19d): tested with made-up device
  records and made-up errors only, not on a Windows computer with the
  tuner paired.
- A wideband controller's readings moved by its delay from or onto rows
  whose time is an assumption (line 23au): tested with made-up captures
  only. The owner's logs are narrowband.
- A lost link following the tuner's Bluetooth device to another port
  number, and the records of a port read again at Connect and in "Find
  the tuner" (line 23ay): tested with made-up device records and
  simulated adapters only, not on a Windows computer with the tuner
  paired.
- The records of a port read while the ECU answers on it, and the port
  names of all present ports read (line 23ba): tested with made-up
  records only. Whether Windows can give a port's number to another
  device while a program holds the port open was not checked.
- The meaning of trouble codes.
- A tune file saved by the beta: none was observed. The beta's definitions
  add five maps for this ECU; the program handles them and was tested with
  made-up maps.
- How the ECU reads between two breakpoints. Comparisons at matching operating
  points assume straight lines.
- Whether closing the console window on Windows saves a running recording.
  A termination signal does on Linux.
- How long this ECU waits before it goes into power mode, and whether
  tables other than the three power-mode targets change the mixture it
  commands. A wideband logged without the commanded mixture is therefore
  compared with stoichiometric or the leanest of those targets, which
  finds a reading more than 4 % lean of all of them and nothing short of
  that.
- Whether this ECU keeps applying its long-term fuel trim in power mode.
  Wideband samples are worked out both ways.
- What a wideband controller puts out while its sensor heats up. The
  program reads it as a reading.
- Whether the owner's own list of disturbed clocks passes the stricter
  reading of line 23at (a name twice or anything after the list): the
  list stays out of every repository and was not seen here.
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

- Branch `claude/blissful-faraday-mdz5n1`. Pull request #1 (opened from
  the owner's account on 2026-12-04, not by this work) was merged into
  `main` by the owner on 2026-12-07 at 01:45 UTC. The branch was started
  again from that merge and holds the work since. No new pull request is
  opened from here unless the owner asks.
- The goal changed on 2026-12-07: read "What the program is for" in
  `AGENTS.md` and "Open", item 11, first.
- Codex's work is in the companion repository; read its `HANDOFF.md` and
  issue 1 there first (see "Open", item 9).
- Before every commit: `gofmt -l .`, `go vet ./...`, `go test ./... -count=1`
  in this folder; all three were clean at the last push. Every commit
  carries its entry under "Commit by commit" (the owner's rule of
  2026-12-07).
- Try the program without a car or a file: `go run ./cmd/gc8tune`, then
  "Try it with demonstration data" on the start page.
