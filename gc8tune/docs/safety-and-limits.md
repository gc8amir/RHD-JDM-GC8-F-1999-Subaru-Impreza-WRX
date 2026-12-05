# Safety and limits

A tune file decides how much fuel, timing and boost an engine gets. A wrong value can damage the engine. This page says what the program checks by itself, what it assumes, what nobody has tested yet, and what remains for you to do before a draft goes into the car.

Short version:

- The program never writes to the ECU. A draft is a file; it reaches the car only when you flash it with projectLAMBDA.
- It proves that a written draft differs from the tune you opened in exactly the cells you changed. It cannot prove that those changes are good for the engine.
- Its analyses read logs. A log recorded with a different tune, or a channel that means something other than its name suggests, leads to wrong suggestions.
- Several things are untested on a real car. They are listed below.

## What the program verifies by itself

**Reading a tune**

- A `.tune` file is accepted only if the program can write it back byte for byte. A file it cannot reproduce exactly is refused, not repaired.
- A file for a calibration other than AE481 is refused. A reference tune that is not for the same ECU as the current tune is refused.
- A cell that holds the text `inf` in place of a number is kept as it is and cannot be changed. A map with any other text in a cell is shown and cannot be edited at all.

**Editing**

- A cell is replaced by a number written with the same number of decimals as the one it replaces. The size of a table never changes.
- Every value is checked against a range for its map. Where the program has no specific range, a wide one by unit applies (for example −60 to 90 for timing in degrees, 0.5 to 1.5 for lambda). Where it has neither, which is the case for a map without a description and for a few maps in units of their own, a backstop applies: ten times the largest number the map holds in the current tune, and never less than what sixteen bits hold at the map's number of decimals. These ranges catch typing mistakes; they are not tuning advice, and the backstop least of all.
- A value repeated in a copy of the map (see "Keep in step" in the user guide) must also be within the range of the copy. If it is not, the whole edit is refused.
- A cell that is asked to hold the value it already holds is left exactly as it is: it is not moved to another value step and it is not checked against the range.
- Axis breakpoints and maps without a description are locked unless expert mode is on. Breakpoints must stay in order. That holds for every way of changing the draft: typing, pasting, and putting single breakpoints back with **Revert**. A step that would break the order is refused as a whole.
- A typed or pasted value must be a plain number: an optional sign, digits, and at most one decimal point or decimal comma. An empty pasted cell is not taken as 0, and text such as `7,300`, which could mean 7.3 or 7300, is refused. Nothing is pasted when any cell of the block fails this.
- The rows of a pasted block may end with a line feed, a carriage return, or both. A row end is never dropped, so two rows of a copied block cannot run together into one number or one row.
- A moved breakpoint changes what every map on that axis gives the engine without changing one cell of those maps. The map view says so when the draft has other breakpoints than the current tune or the reference, and the checks on the draft then compare at matching operating points (see below).
- An edit is applied completely or not at all.

**Steps count only from a screen that shows the draft as it is**

- Every step that changes the draft or writes it (an edit, a paste, a step up or down, undo, redo, revert, accepting suggestions, writing the draft) names the state of the draft the screen was drawn from. If the draft has changed since, for example in a second window or tab of the program, the step is refused: nothing is changed, nothing is written, a message says so, and the screen is drawn again with the draft as it is. A request that does not name a state at all is refused in the same way.
- Accepting suggestions also names the result of the analysis that the screen showed. Accepting sends the positions of cells, not their values, so if the analysis was run again since (in another window, or over other logs), the values that would go into those cells are not the ones on that screen. Such an accept is refused, and the screen is drawn again with the result the program holds.

**Suggestions from the analyses**

- A suggestion goes into a cell only while the cell still holds the value the analysis started from. A cell that holds something else by then, because it was edited by hand or by another step, is a *conflict*: it is skipped and counted, and the other accepted cells are still written. A conflict is replaced by the suggestion only when you tick **Overwrite conflicting cells too, this once**. The tick counts for one accept and is cleared after it; the answer says how many values were replaced, and Undo puts them back.
- When another current tune is opened, the results of all analyses are dropped. They have to be run again for that tune.
- A suggested value passes the same range check as a typed one before it goes into the draft.
- A suggestion is refused for a map whose axis breakpoints the draft has moved away from those of the current tune. The analysis placed the logged driving on the cells of the tune that was in the car; in such a draft the same cells stand for other operating points.
- Timing is restored towards the reference only when the reference has the same breakpoints on the spark map axes as the current tune. "Never past the reference" is a cell-by-cell limit and means nothing otherwise.
- Timing is restored only from rows that show quiet running in full: a knock retard reading of zero, no learned retard, the ignition advance multiplier at its maximum and a warm engine. A reading that is missing counts as nothing, not as zero. The time counts for the cell the engine ran nearest to, not for every cell that has a share in the lookup.
- Nothing is restored unless every log holds the knock retard, the fine knock learning, the advance multiplier and the coolant temperature, holds a knock reading on at least nine rows in ten, and holds no knock reading above zero.
- Nothing is restored from a log whose row times are estimates: one without a time column, with one that cannot be read, or with one coarser than the logging rate (a clock in whole seconds, written ten times a second). Time without knock on a cell is the evidence for restoring, and such a log does not give it.
- Restored timing is repeated in a map copy no further than the reference holds in that copy.
- An accept is checked as a whole before anything is written. If one of the accepted cells fails a check (a value outside the range of its map, a map that cannot be edited, axis breakpoints the draft has moved), nothing is written. A conflict is not a failed check: it is skipped as described above.
- Every setting of an analysis has a fixed range. A value outside it is moved to the nearest end of the range, and the result says so. A minus sign typed in front of a per-pass limit or of the share that is applied can therefore not turn a correction around, and no setting lets one pass move a cell without limit. The ranges are wider than the defaults: up to 25 % per pass on the MAF curve, 10 degrees of timing removed, 2 degrees restored, 6 % more or 20 % less wastegate duty, 10 % on the fuel table.
- The analyses always work from the current tune, so a second run does not add a correction on top of the first.

**Writing a draft**

- A draft is always a new file. An existing file is never replaced. That includes the change report written beside the draft: if a file of that name exists, the draft is refused under that name.
- The draft is written under a working name, `<name>.tune.part`, then read back and compared: it must be byte for byte what was built; exactly the intended cells must differ from the current tune; all maps must be present in their original order with their sizes and units; the calibration, car, ROM and program-version fields and the description fields must be unchanged (the comment text may differ only if you asked to replace it).
- Only when every one of these checks has passed does the file get its name, `<name>.tune`. Giving it the name never replaces a file that appeared under that name in the meantime.
- If a check fails, the file never gets a name that ends in `.tune`. It is set aside as `<name>.tune.REJECTED` (`.REJECTED-2`, `.REJECTED-3` and so on when that name is taken) and an error is shown. A file that cannot be read back at all is removed. If it can be neither set aside nor removed, the message names the file and says that it must not be used.
- A `.part` file found in the drafts folder was left by a write that did not finish, for example because the program was closed or the computer lost power in between. It is not a verified draft. The program does not touch it and refuses to write a draft of that name until it is removed.
- The file name of a draft must begin with a letter (a to z) or a digit, hold only such letters, digits, spaces, dots, dashes, underscores and round brackets, have no two dots in a row and at most 120 characters, and the part before its first dot must not be a name Windows keeps for a device (CON, NUL, COM1 and the like). A name that is refused is refused with the reason. The name the program suggests is always one it accepts, whatever the opened tune was called.
- The demonstration tune can never be written.
- When a tune of your own is opened as the current tune, the demonstration's made-up reference and its simulated drives are closed with it. A reference or a log you opened yourself stays.
- A recording of the simulated car (the stand-in on the Live screen) is treated as one of the demonstration's drives: its name and first note say that it is made up, it is never saved to a file, it is closed when a tune of your own is opened, and while a tune of your own is open the simulated car is not recorded at all. A recording from a real port that cannot be saved is still opened, with a message and a note that no file holds it.
- There is one live link at a time. Connecting and disconnecting are done one after the other, and a background reader that has been disconnected or replaced closes its port and stops: it cannot change the status shown, add rows to a recording or keep sending read requests. A recording that is running when the link ends, including by a fault on the link, is saved.
- What became of a recording is stated however it ended: in the answer to "Stop", and in the status of the link (and the program's console window) when it ended with the link or with the program. A recording that could not be written to a file is opened from memory and marked as lost when the program ends; a file that could only be written in part is removed.
- A draft with a serious warning from the checks is written only after you confirm that you have read the warnings. The confirmation counts for the draft it was given for, compared with the current tune and the reference that were open at that moment. If one cell of the draft changes afterwards, or another reference is opened, or the reference is closed, the tick is cleared and the write is refused until you confirm again. That holds even when the warnings read exactly as before: a draft can be made worse without one sentence of its warnings changing.
- A draft whose axis breakpoints are out of order, where the current tune has them in order, is not written at all. The program refuses every edit that would cause this, so it should not arise; the writer checks it all the same.

**The live link**

- The program sends two kinds of request: identify, and read addresses. The code has no request that writes memory, clears codes or starts a flash.
- The ROM id the ECU reports is compared with the open tune, and a mismatch is shown.

**The local web page**

- The program listens on the loopback address only and refuses any other. Requests need the access token and must come from the page itself. The page loads nothing from the internet.

**Files it reads**

- A log may be up to 128 MB, have up to 512 columns and hold up to 20 million values. A log with more columns is refused. One with more values is cut at a whole row, and its notes say how many rows were read; what follows is in no analysis.
- From the log folder only plain files ending in `.csv` are listed and opened. A link, a pipe or a device with such a name is left alone, so a name in that folder cannot lead to a file somewhere else.
- The folder is read without holding up the rest of the program. If it does not answer (a network share that is gone), the wait for a file ends after 30 seconds, the Start screen says so, and after three reads that have not come back the folder is not asked again until one does. Nothing in the folder is changed.

## The checks on the draft

The Review screen runs these on the whole draft. They are rules of thumb.

| Group | What is looked at |
|---|---|
| The file | Demonstration data; not an AE481 tune; an unexpected car or ROM id; maps whose size, units or axes are not the expected ones |
| Switches | By the position each is in: learning off; short-term trim off; wideband input on; MAF sensor disabled; speed density blended in; boost scale doubled; launch mode on; wastegate control off. Against the reference, when a switch stands the other way than there: learning on; short-term trim on; wideband input off; MAF sensor back on; speed density no longer blended in; boost scale no longer doubled; launch mode off; wastegate control on |
| Shape | MAF curve that goes backwards anywhere; learned advance below zero; base wastegate duty above the maximum duty; boost target at or close to the boost limit; a boost limit of 0 |
| Against the reference | Axis breakpoints that differ; more ignition advance, for each of the two sets of spark maps and for the traction-control spark map; base spark raised; leaner power-mode target; power mode starting later; less fuel under load and at light load, in the fuel map and in its traction-control copy; airflow read changed or far away (MAF calibration and MAF limit together); higher boost target; boost limit raised or lowered; rev limit, base or maximum wastegate duty raised; load limit raised or lowered; knock detection settings changed; hardware constants changed |
| Consistency | A map copy left behind when its twin was changed |
| Coverage | Maps in the file that this program has no description for; maps it expects that are missing; maps that could not be compared because the reference does not hold them in the same size; every other map that differs from the reference without a check of its own, by name; every map whose own check found nothing to warn about and that differs all the same, by name |

Six of them turn serious at a fixed distance from the reference, when the draft itself moves that way:

- 3 degrees more ignition advance in the part of a spark map that is read at 1.0 g/rev or more (either set of spark maps, or the traction-control spark map);
- 0.04 leaner in lambda in a power-mode target;
- 20 kPa more boost target;
- 5 % less fuel compensation in the part of the map that is read at 1.0 g/rev or more;
- 15 % less airflow read at a point of the MAF curve where the reference reads 30 g/s or more;
- a load limit lowered by 10 % or more, or lowered so far that the maps, read at the limit, give 3 degrees more advance or a power-mode target 0.04 leaner than the reference gives between the two limits. A draft that leaves a lowered limit alone and changes the maps so that they give that much at the limit is judged the same way.

Those numbers are this program's choice of where to ask for a second look. They are not limits of the engine.

**What is compared is what the engine gets, as far as the maps show it.**

- Ignition advance is base + learned × the ignition advance multiplier. It is compared with the multiplier at 1 and at 0, and the larger increase counts. The advance is a straight line in the multiplier, so nothing in between can be larger. Advance moved from the learned map into the base map therefore counts in full: it is what the engine keeps when the ECU has lowered the multiplier after knock.
- "Read at 1.0 g/rev or more" includes the last column below 1.0 g/rev when the next breakpoint lies above it. Between two breakpoints the ECU reads a mix of both columns, so a value in that column reaches the engine at 1.0 g/rev and above.
- Boost targets and the boost limit count double where the boost scale switch of that tune is on.
- The airflow compared is the stored MAF curve minus the bias, never below zero and never above the MAF limit. A MAF limit lowered into the curve shows as the reduction in airflow that it is. A limit of 0 is applied like any other, in the checks and in the projections: the limit is described as the largest airflow the sensor is taken to read. Whether the ECU reads a 0 as "no limit" instead is not known to this program, and the finding says so. Curve, bias and limit are taken from the same tune: if the reference lacks one of the three, all three come from the current tune, so a missing bias is never read as a bias of zero.
- A lowered load limit is judged through the maps: where the limit is lower than in the reference, the spark, power-mode and fuel maps are read at the limit and compared with what the reference gives at the loads between the two limits. The vendor's description says the calculated load is capped at the limit. This program takes from that that everything the ECU works out from load stops rising there, fuel included; that has not been confirmed on the car. Where the current tune already has the limit that low, the finding is the draft's doing as soon as either set of spark maps, one of the three power-mode targets or the fuel map gives more at the limit than it does in the current tune.
- Any step the draft takes beyond the current tune in the risky direction makes a cell the draft's doing, however small the step.

**Copies of a map.** Map set B, the traction-control spark map and the traction-control fuel map are judged with their main map only when they are copies of it in the draft, in the current tune and in the reference. Otherwise each is compared with the reference on its own. A copy that a draft raises to what the main map of the current tune already holds is the draft's doing.

**A reference that cannot be compared in a map.** If the reference lacks a map or holds it in another size, the draft is compared with the current tune in that map, and the finding says so. That holds for every comparison: the tables, the single values (rev limit, knock retard step and limit, starting ignition advance multiplier, MAF limit), axis breakpoints, map copies, and the maps without a check of their own, which are then listed apart under "Other maps differ from the current tune". A finding names the side its own comparison was made with: one that was compared with the reference says "the reference" even when another map it draws on is missing there. A map the current tune does not hold in that size either is skipped, and a warning names it.

**When axis breakpoints differ.** The spark, fuel, boost target and wastegate maps have their axes in the tune file. If the draft, the current tune and the reference do not all hold the same breakpoints for a map, cell 5,7 of one is not the same engine speed and load as cell 5,7 of another. The comparisons of ignition advance, power-mode mixture, fuel under load, boost target and wastegate duty are then made at matching operating points: each tune's map is read at every breakpoint of any of them, with straight lines between its own breakpoints. That is how this program models a table lookup; how the ECU interpolates has not been confirmed, and the comparison is off by whatever the difference is. The other maps on a moved axis are not compared with the reference; the finding about the axis names them.

**Maps without a check of their own.** More than half of the 183 maps have none: idle, warm-up, deceleration fuel cut, the temperature compensations of spark and boost, the boost control steps, coil dwell, the speed limiters, the radiator fan temperatures and others. When one of them differs from the reference, the checks name it, give the size of the largest difference and say that nothing judges it. That is a warning for the maps that decide air, fuel, spark, boost, the limiters and the sensor readings, for the radiator fan temperatures and for maps without a description. It is a note for the rest. Either way the judgement is yours.

**No map changes without a finding.** Most checks look one way: for more advance, a leaner target, less fuel, more boost, a raised limit. A change the other way, or one smaller than a check counts, is not judged. It is still named: under **Changes the checks do not warn about**, with the map, the number of cells and the largest difference. That finding is always a note, and it says that the checks have no opinion on those changes, not that they are sound. A finding that is worked out from several maps (ignition advance from the base and the learned map; airflow from the MAF curve, its bias and its limit) says which of them differ. Together with the list of maps without a check of their own, this means that every map that differs from the side it is compared with is named by at least one finding. A test changes a cell of every one of the 183 maps of a made-up tune, up and down where the map allows it, and checks exactly that.

**A limit of 0.** None of the vendor's published base maps that were looked at for this work (29 files) holds a boost limit or a MAF limit of 0, and this program does not know what the ECU does with one. A boost limit of 0 at any of its points is a serious warning: taken as it stands the engine does not run, and taken as "no limit" the fuel cut on overboost is gone. A MAF limit of 0 is compared as a limit of 0, which is the case with less air.

**Without a reference tune** the draft is compared with the current tune instead, with the same thresholds, and the findings say "than the current tune". The checks then see what the draft changes and nothing else: whatever the current tune itself holds beyond the base map or the stock calibration goes unseen. The program says so in a warning of its own. A tune looked at on its own, with no draft and no reference, has nothing to be compared with.

## What the analyses assume

All four share these assumptions:

- The logs were recorded with the current tune in the ECU.
- Each recognised channel means what the program takes it to mean, in the unit it was converted from.
- The engine is mechanically healthy. A boost leak, a tired fuel pump, a failing sensor or bad fuel shows up in a log as something a table could "fix". The program reports some of these patterns (very large trims, boost under target at full duty, boost creep) but cannot tell them apart reliably.

**MAF calibration.** Assumes that fuel trim in steady, warm, closed-loop running is caused by the airflow reading. Injector scaling, fuel pressure, intake or exhaust leaks and sensor ageing produce trims too. A correction therefore makes the trims disappear; it does not prove that the airflow number is now true. Without a long-term trim channel the correction understates what the ECU has already learned, and the program says so. Whether this ECU keeps applying its long-term trim in power mode is not known to the program. Power-mode samples from a wideband are therefore worked out both ways and the result that reads more air is used: the curve can come out slightly rich at the top on one pass rather than lean. Closed-loop and power-mode samples of one cell are pooled, but the cell is not moved below what its power-mode samples support, because less airflow there is a leaner mixture where nothing corrects it. That includes power-mode samples that read leaner than the outlier limit ("Ignore trims beyond"): they size nothing, but one of them is enough to keep the airflow of the points it falls on, and it is reported. It also includes a wideband reading that cannot be judged because the log holds no commanded mixture, or no long-term trim, on that row: the reading may have been lean, so the points it falls on keep their airflow, and a warning says how many samples that was. All of this depends on "Use wideband data in power mode", which is on unless you switch it off. Switched off, the wideband is left out altogether and nothing checks whether a point that loses airflow is one where the wideband read lean in power mode; the result warns when a log holds a wideband that was left out this way. Smoothing moves a cell by no more than 1 % away from its own data. Keeping the curve rising only ever raises a cell.

**Ignition timing.** Works from the ECU's own knock correction. It reacts to knock that happened in the logs; it does not predict knock. A cell that was never driven under load carries no evidence either way. Fuel quality, intake temperature and heat soak change knock behaviour from day to day. Restoring timing is off by default for that reason. A row without a knock reading, or with a reading above zero, is left out and counted; knock on such a row cannot be seen. Knock is found as retard that reads further back than the reading before it, so what happens between two rows of a slow log and is gone by the next row is not seen either. A reading is trusted as the one to compare with for five seconds. Retard that is in place with nothing fresh before it (the start of a recording, a second recording in the same file, a long stretch without a reading) counts as knock: the program takes feedback retard to be zero while the ECU is not correcting, which is how this kind of knock control is described, but was not checked on this ECU. Such an event, and one seen across a pause, is placed where the retard was read and marked "already in place": the retard was in effect there, but the knock may have begun somewhere else, and the timing that is removed may then sit on a neighbouring cell of the one that knocked. Read those events in the log before accepting what they lead to.

**Boost control.** Assumes that base duty plus the ECU's running correction, while boost is steady and on target, is the duty the turbo needs there. It never changes boost targets. More duty means more boost, so increases are limited more tightly than reductions. Duty is not raised at an engine speed at which the logs show boost above its target by more than the on-target window; that covers every sample of every pull, not only the peak, and does not depend on the size from which overshoot is reported. Readings no engine produces are left out and reported, so that one of them cannot decide a cell. The limit per pass holds for the value as it is stored.

**Fuelling check.** With the stock narrow-band sensor, the mixture under load can only be checked for "reads rich", not measured. A narrow-band sensor reading rich does not show how rich. Corrections to open-loop fuelling are suggested only from a wideband channel, only when switched on, and by default only towards more fuel. They assume that the wideband reads correctly, that it sits where it sees the mixture of all cylinders, and that the logged commanded mixture is the one the ECU was aiming for at that moment. The direction of a change always follows the wideband. Its size allows for the long-term trim both being applied in power mode and not being applied, and takes whichever figure leaves more fuel in; the program does not know which of the two this ECU does. A wideband reading more than 30 % leaner than commanded is beyond what a map correction is for: it sizes nothing, it keeps fuel from being taken out of the cells it falls on, and it is reported as a serious warning.

**Projections along a log.** The "effect along a logged drive" replays recorded engine speed, airflow and temperatures through each tune's tables. It answers "which cells would have been used and what do they hold", not "how would the engine have responded". Spark advance in the projection is base plus learned advance times the logged multiplier, before temperature and knock corrections.

## What is inferred, and what is untested

**Inferred from the published base maps, not confirmed by the vendor**

- *The steps in which the ECU stores values.* For 32 of the 183 maps the values in the published base maps all sit on a regular grid (for example wastegate duty in steps of 100/256 %). For 23 of them the pattern is firm enough that the program moves typed values to the nearest step; for the other 9 it only warns. If an inferred step is wrong, the round-trip check after writing is where it would show.
- *What each map means.* Descriptions were written for this program from the map ids, units and shapes in the tune files and from general knowledge of this ECU family, and checked against what projectLAMBDA shows on screen for this calibration (see [tune-file-format.md](tune-file-format.md#where-the-facts-come-from)). The model of how maps combine (airflow = MAF curve minus bias, spark = base + learned × multiplier, and so on) covers documented relations only and is not a copy of the ECU's firmware.
- *Whether power mode needs both its throttle and its load condition.* The program does not guess; it reports the cases separately.

**Not tested against the real thing**

- *projectLAMBDA log files.* No log recorded by projectLAMBDA was available. The importer recognises the channel names that program uses for this car (checked against the names in the program's own definitions) in the two layouts it accepts, but the exact layout of a real file, its time column and its units have not been seen. Open your first log and look at the list of recognised channels and at the notes before trusting an analysis.
- *The live link on hardware.* The link was developed against a simulated ECU using facts from open-source projects (FreeSSM, RomRaider). It has not been run against the projectLAMBDA Bluetooth tuner or this ECU. The vendor states that the tuner works with other SSM2 logging software through its serial port; that statement is the basis for expecting it to work.
- *The knock value on the live link.* The standard address the program reads is described by RomRaider as the advance the knock control adds, which is positive while the engine is quiet. What this ECU reports there is not confirmed. A live recording is used for knock analysis only if the value does not stay above zero: two readings above zero in a row, or more than one in a thousand readings, rule the column out, however small their share of the recording is. A single reading above zero between two that are not is taken for a glitch, left out by the analysis and reported.
- *Trouble code meanings.* The code table comes from open-source definitions for this ECU family and has not been checked against this ECU.
- *Acceptance of drafts by projectLAMBDA.* Drafts keep the layout, map order and number formats of the file they were made from. This program reproduces 28 base maps from the vendor's site byte for byte (saved by versions 1.6.13.2 to 1.6.29.0, the current stable 1.6.19.0 among them), and tests confirm exact round trips within this program. That projectLAMBDA loads a given draft without replacing anything is for the round-trip check to show, each time. A file saved by the current beta, 1.7.2.1, has not been seen.
- *Tunes saved by the beta.* The beta's definitions for this ECU contain five maps the stable version's do not (four for acceleration enrichment, one switch for a secondary wastegate output pin). A tune saved by the beta will therefore probably hold maps this program has no description for. They are kept exactly as they are, shown as plain numbers, locked unless expert mode is on, and left out of the analyses. The checks cannot judge them; they only say when one differs from the reference. This case was tested with made-up extra maps, not with a file from the beta.

**Outside the program's reach**

- Whether the tune in the open file is the tune in the ECU. Only you know which file you flashed.
- Everything about flashing: battery voltage, the connection, an interrupted write, recovery. That is projectLAMBDA's side.
- The law where you drive. Changing an engine calibration can affect emissions compliance and roadworthiness.

## Before a draft goes into the car

1. Read every warning on the Review screen and understand why it is there. Open the map behind it.
2. Go through the list of changed cells. A change you do not recognise does not belong in the draft.
3. Write the draft and keep the change report with it.
4. Open the draft in projectLAMBDA and read its log window. If it says that a map could not be read and factory values are used, or that a cell holds an invalid value, stop: do not flash that file.
5. Save the tune from projectLAMBDA under a new name and run the round-trip check with that file. Every cell should come back identical.
6. Compare a few changed cells in projectLAMBDA with the change report.
7. Keep the file that is in the car now. Going back is then a matter of flashing it again.

## The first drive on a new draft

- Log from the start, with at least knock correction, the ignition advance multiplier, both fuel trims, manifold pressure, boost target, wastegate duty, the oxygen sensor and intake temperature.
- Build load up in steps. Look at the log before going further.
- Treat a falling advance multiplier, knock at light load, trims that run away, boost over target or a lean reading under load as a reason to stop and go back to the previous file.
- Change one thing at a time where you can. A draft that touches fuel, timing and boost together makes it hard to tell what a new log is showing.

## If something looks wrong in the program

- A channel missing from the recognised list: the analyses that need it will say so. Do not rename columns to force a match unless you know the column holds that quantity in a unit the importer understands.
- A suggestion that looks too large: open the evidence. Few samples, one unusual pull or a log from another tune are the usual causes.
- A draft that fails verification after writing: the file is set aside as `<name>.tune.REJECTED` (or with a number after it) and never gets a name that ends in `.tune`. Do not use it. It points to a defect in this program, or to a fault of the drive or folder it was written to.
- A message that the draft was changed since the screen was drawn: the page is open in more than one window or tab, and the draft was changed in another one. Nothing was changed or written by the step that was refused. The screen now shows the draft as it is.
