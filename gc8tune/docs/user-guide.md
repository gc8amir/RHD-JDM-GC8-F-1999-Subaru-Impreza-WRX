# User guide

All pictures show the built-in demonstration data: a made-up tune and simulated drives. None of the numbers in them come from a real ECU or from a projectLAMBDA base map.

- [How the work goes](#how-the-work-goes)
- [Starting the program](#starting-the-program)
- [Start](#start)
- [Maps](#maps)
- [Logs](#logs)
- [Auto-tune](#auto-tune)
- [Review & write](#review--write)
- [Live](#live)
- [Keyboard](#keyboard)

## How the work goes

The program sits beside projectLAMBDA. projectLAMBDA talks to the ECU; this program works on files.

1. **In projectLAMBDA:** save the tune that is in the car as a `.tune` file, and record a drive with its data logger.
2. **Here, Start:** open that tune as the *current* tune and the log beside it. Open the base map you started from, or the stock map, as the *reference*.
3. **Here, Auto-tune and Maps:** run the analyses, accept the suggestions you agree with, make your own edits. Everything goes into the *draft*, which exists only in this program until you write it.
4. **Here, Review & write:** read the checks, look at each changed cell and at the effect along the logged drive, then write the draft as a new file.
5. **In projectLAMBDA:** open the draft, read its log window, save it under a new name and give that file to the round-trip check here. Then flash it from projectLAMBDA.
6. Record a new drive with the new tune in the car and start again from step 2 with that tune as the current one.

One rule holds the whole loop together: **a log belongs to the tune it was recorded with.** The analyses read a log as evidence about the current tune. A log recorded with a different tune describes a different setup and leads to wrong corrections.

## Starting the program

Start `gc8tune.exe`. A console window opens and stays open; the page opens in your browser. Closing the console window ends the program. If the browser does not open, copy the address printed in the console window into it.

The draft is kept by the running program, not by the browser tab: you can close the tab and open the address again without losing anything. But a draft that has not been written to a file is gone when the program ends, so write it (Review & write) before you close the console window. A live recording that is still running is saved when you disconnect. Closing the console window is meant to save it too, in the few seconds Windows allows a program on the way out, but that path was not tested on Windows: stop a recording yourself before you close the window.

The page can be open in more than one window or tab. They all show the one draft the program keeps. A window that was not touched while the draft was changed in another one is out of date, and the first step in it that would change or write the draft is refused: nothing is changed, the window is drawn again with the draft as it is, and a message says so. Opening another current tune or loading the demonstration in one window counts as such a change. Look at what it shows, and repeat the step if it is still what you want.

Nothing on the page is saved until you write a draft or record a log. If you close the program, open tunes, logs and the unwritten draft are gone; written drafts and recordings stay in the data folder.

The bar at the top shows the six screens, **Undo** and **Redo**, a summary of the draft, and the theme switch (light, dark, or following the system).

## Start

![Start screen](img/start.png)

**Tunes.** Two slots:

- **Current tune**: the file that is in the ECU now. Opening it makes a fresh draft equal to it.
- **Reference tune** (optional): the base map you started from, or the stock map. The vendor publishes base maps for this car on its website; download the one you want to compare with from there. With a reference open, every map and chart shows three layers.

For each file the screen shows the calibration, ROM id and car id stored in it, the number of maps and values, the program version that saved it, author, comments and the SHA-256 of the file, so you can tell two similar files apart. A file for a calibration other than AE481 is refused. A reference that is not for the same ECU as the current tune is refused as well.

A file for AE481 that names another ROM id than `1604680405`, or another car id than `subaru_gc8g_wrx` or `subaru_gc8f_wrx`, is opened **for looking only**. The program's descriptions of the maps were made and checked for that ROM and that car; for another one nothing says that they hold. Such a file can be looked at on every screen and compared with a reference of the same kind. It takes no edit, no analysis is run on it and no draft is written from it. The Start screen says so under the file, with the ids the file names and the ones the program was made for.

**Data logs.** Open one or more CSV logs, or drop them on the page. For each log the list shows its length, the number of samples and how many of its columns were recognised. Click a log to look at it on the Logs screen.

**Log folder.** Enter the folder projectLAMBDA saves its logs in and choose **Use this folder**. The logs in it are listed and can be opened one by one. With **Open new logs as they appear** ticked, a log that appears there is opened by itself. New means: written after the box was ticked or the folder was chosen, whichever came last. Logs that already lie in a folder when you choose it are listed and are not opened by themselves, also when the box is ticked already. A log the program opened this way appears on the page without the page being loaded again: among the open logs, in the count in the line under the folder, and on the other screens. A file that grows after it was opened is read again once it has stopped growing, and is counted again. It stays the same entry among the open logs, and a screen that shows that log draws it again with what was added: its chart on the Logs screen (from the start, so a zoomed view is given up), the shading by time in the logs on the Maps screen, the effect along a drive on the Review screen. A result of an analysis that was worked out from that log before is not worked out again, and it does not cover what was added. The Auto-tune screen marks such a result and names the log, and its suggestions can no longer be accepted; run the analysis again for the log as it is now. A new file that was not opened is named under that line with the reason: it is not a log, it is empty, or it is larger than a log may be. It stays named until the file changes or is taken away, another folder is chosen or the box is unticked, and the reason is written once to the program's console window. Up to ten such files are named and any more are counted. Nothing in that folder is changed. Only plain `.csv` files count: a link or a shortcut to a file elsewhere is not listed and not opened. If the folder stops answering, the status under it says so and the rest of the program carries on. Another folder chosen in its place is read as usual.

**Demonstration data.** **Try it with demonstration data** loads a made-up tune, a made-up reference and two simulated drives. A banner stays on screen while they are loaded, and a draft made from them cannot be written. Opening a tune of your own as the current tune ends the demonstration: its reference and its drives are closed (a recording of the simulated car on the Live screen counts as one of them), so that your tune is never compared with made-up numbers or analysed against a drive that never happened.

## Maps

![Map editor showing the three layers](img/maps-overlay.png)

**The list on the left** groups the maps by subject. The search box filters by name. **Changed** shows the maps the draft has changed; **Differs** shows the maps where the draft differs from the reference. An orange mark with a number says how many cells of that map the draft changes.

**The heading** gives the map's name, its id in the file, its size and unit, and a short description of what the ECU does with it. Maps this program has no description for are shown as stored and stay locked unless **Expert mode** is on; so do maps that hold the breakpoints of an axis, because changing a breakpoint moves every cell of the tables that use it. When the draft has other breakpoints for a map than the current tune or the reference, a notice above the table says that the cells no longer line up one to one: a cell that shows no change can still give the engine another value.

**Show** chooses what the table displays: the draft, the current tune or the reference, or one of three differences (draft minus current, draft minus reference, current minus reference). Edits are made with the table showing the draft; the other views are for reading.

![The same map shown as draft minus current](img/maps-difference.png)

**Marks in the table.** An orange corner means the draft changed that cell; a green corner means it differs from the reference. **Shading** colours the cells by value (or by difference, in a difference view), or by how long the open logs spent on each cell, which shows which part of a table your driving has reached. The driving is placed on the axes the table shows, which are the draft's; they are the current tune's unless the draft has moved a breakpoint.

![Shading by time in the open logs, dark theme](img/maps-log-time-dark.png)

**Logged** lays one channel of the open logs over the table: the knock correction, a fuel correction, the boost, a wideband reading, or any other column of the logs. Columns this program does not know are offered too, under the name they have in the file. Every row of a log counts on one cell, the one nearest to where the engine ran on that row. The table then shows for each cell the **mean**, the **lowest** or the **highest** reading of its rows. The mean is weighted by how long each row stands, so a stretch that was logged at a faster rate does not count for more. A cell that no row lay nearest to stays empty.

![The lowest knock correction of the logged drives on each cell of the base ignition map](img/maps-logged.png)

- **What counts.** The rows of the open logs that can be placed on the map and hold a reading of the channel. The line under the toolbar says how much driving that is, how much driving on the map holds no reading of the channel, which logs do not hold the channel, and which logs were left out because their column of that name is in another unit: readings in different units are not averaged. With columns in different units, the log that was opened first decides which unit is shown.
- **Rows and time.** The tip on a cell and the panel beside the chart give the mean, the lowest and the highest reading together with the number of rows and their time. That time is not the time the shading by log time shows for the cell: the shading divides each row among the cells around it, as the ECU's lookup does, while a logged reading counts on its nearest cell only.
- **Colours.** Where some readings lie below zero (a correction, for example) the cells are shaded around zero, otherwise from the lowest to the highest reading. Shading by log time and no shading work as in the other views.
- **Worked out.** A channel marked *worked out* is not a column of the log: the program computed it from other columns when it read the file, and the choice says from which.
- **Reading only.** The readings cannot be edited. Ctrl+C copies them, for a spreadsheet for example, and **Draft** under Show brings the tune back. A map that is shown as a list gets a column for the readings beside the tune's values and stays editable.
- **Maps it does not work on.** Driving can be placed on a map only when everything the map is indexed by is something a log records. A single value, a switch, the breakpoints of an axis, and a table with an axis of stages or conditions (the rev limit and the idle speed targets, for example) have nothing to place the logs on; the choice of a channel is then switched off and says why.

This view shows what was logged and suggests nothing. A lowest knock correction of −2.4° on a cell says that the ECU held timing back there on at least one row; it does not say by how much the map should change. How the analyses under Auto-tune get from logs to suggestions is described with each of them below.

**The chart** under the table draws one row (**across**) or one column (**down**) through the selected cell for all three tunes. Where tunes hold the same value their lines lie on top of each other, with the draft uppermost.

**The panel beside the chart** gives the three values of the selected cell, the spread of the selection, the time the open logs spent there, what the logged channel read there when one is laid over the table, the range the program accepts for this map and, where it is known, the steps in which the ECU stores the value.

**Choosing another map.** The map you choose is fetched from the program. Until it is there, the map before stays on the screen, shaded, and takes no changes: its buttons and boxes are switched off, and typing on the table brings a message that the chosen map is still being loaded. Every edit names the map that is on the screen, together with the state of the draft it was drawn at, so a value can only go into the table you see. If the chosen map does not come, the screen says why and the map before can be worked on again.

### Editing

Select cells by clicking and dragging, or with Shift and the arrow keys. Then:

| Control | What it does |
|---|---|
| Typing a number, Enter | Sets every selected cell |
| **Set**, **Add**, **Multiply**, **Divide**, **± %** | Apply the number in the box to every selected cell. A negative number with **Add** subtracts |
| **Step −** / **+** | Moves every selected cell one step down or up: the next value the ECU can store where that is known, otherwise the last decimal shown |
| **Interpolate across / down / both** | Keeps the ends (or the four corners) of the selection and fills in the cells between along the axis values |
| **Smooth** | Averages each selected cell with its neighbours once |
| **Take reference** | Puts the reference's values into the selected cells. They are checked like typed values (range, the ECU's value steps): a reference value between two steps is stored as the nearest step, and the message says how many values were moved |
| **Revert** | Puts the current tune's values back into the selected cells, exactly as the file holds them. On an axis, the breakpoints must still be in order afterwards; select the neighbouring breakpoints as well if a single one is refused |
| Ctrl+C, Ctrl+V | Copy and paste blocks of numbers, also to and from a spreadsheet. **Paste** chooses whether pasted numbers replace the cells, are added to them, subtracted from them, multiply or divide them |

A typed or pasted value must be a plain number, with a decimal point or a decimal comma. If any cell of a pasted block is empty or is not plainly a number, nothing is pasted and the message names the cell: an empty cell is not taken as 0, and `7,300` is refused because it could mean 7.3 or 7300. The rows of a pasted block may end with a line feed, a carriage return, or both.

What the program does with a value before it enters the draft:

- A value outside the range accepted for that map is refused, and with it the whole edit. Every map has such a range; the panel beside the chart shows it and says when part of it is only a guard against a number with a few digits too many.
- A cell that already holds the value asked for is left as it is. The two ends of an interpolation, for example, stay exactly as they were.
- Where the steps in which the ECU stores a map are known with confidence, the value moves to the nearest step and the program says so. Where the steps are only an observation, it warns instead.
- A value with a meaning of its own (for example one that switches a limiter off) brings a warning.
- Several tables exist in more than one copy in this ECU (the base spark map has a second copy and a traction-control copy, for example). With **Keep in step** ticked, an edit is repeated in a copy wherever the copy held the same value before. Where a copy already differs it is left alone and the program tells you. A value the copy's own range does not allow is refused for all of them.
- Every edit is one step for **Undo**.

While the Live screen is connected, the cell the engine is on is outlined in the open table.

## Logs

![Log viewer](img/logs.png)

The list on the left holds the open logs, the measured channels and, under **From the tunes**, the values each tune would look up along the drive. Tick a channel to plot it. Drag across a chart to zoom into a stretch; all charts share the time axis and the cursor.

**Measured** channels are the columns of the log, converted to one set of units (kPa, °C, g/s, λ and so on). Columns the program does not recognise are listed separately and are not used by any analysis.

**From the tunes** replays the recorded engine speed, airflow and temperatures through the tables of the current tune, the draft and the reference: the airflow the ECU would calculate, engine load, spark advance from the maps, commanded lambda, fuel delivered relative to the current tune, boost target and wastegate base duty.

**What the draft changes along this drive** is the same comparison as a table: for each of those values the mean, lowest and highest difference, the moment and operating point of the largest one, and the share of the drive on which the tunes differ at all.

This is a replay through tables, not an engine simulation. It shows where on the maps the drive went and how the looked-up numbers differ there. With different fuel, timing or boost the engine itself would have behaved differently, and a log cannot show that.

### Which logs work

The importer accepts comma-, semicolon- or tab-separated files with a header row, with units either in the header (`Engine Speed (rpm)`) or in a row of their own. A log may be up to 128 MB and have up to 512 columns; one with more than 20 million values is cut at a whole row and says so in its notes. It recognises the channel names the projectLAMBDA logger uses for this car, and common names from other SSM loggers. Units are converted where they are stated; some are told apart by magnitude where they are not (AFR from lambda, millivolts from volts), and the log's notes say when that happened.

- **Time.** Declared numeric seconds, milliseconds and microseconds are supported. A numeric clock whose units have to be inferred is marked estimated. Clock times may be provided with or without a date in front, with a point, a comma or a colon before the fraction, with AM/PM, with a zone at the end. A clock that passes midnight runs on. Where a few rows hold no readable time and the rows around them show that the recording ran on, they are given times in step with their neighbours, and the log's notes count them. Where the time column cannot be read at all, the samples are taken to be 0.1 s apart and the notes say so; a pause in the recording cannot be seen then.
  - A time column coarser than the logging rate (a clock in whole seconds, written ten times a second) is spread out: the rows that share a time are laid evenly up to the next one. A recording here is a stretch of the file between pauses.
  - Rows that share the first or the last time of a recording have no next or no earlier time to frame them, and the column does not say how long they took. The clock may have stood still while they were written, it may count in coarser steps there, or the rows may have been written in a burst. They are laid out at the pace of the rows near them, which is the longest of those readings: the rows of a first time end where the next time begins, and those of a last time run on from it. A lean reading on such rows then lasts as long as its rows would at that pace, and is not dropped as a moment.
  - Rows that share a time in the middle of a recording are followed by a hole in the clock when the column then moves on by much more than they need at the pace of the rows near them. Where that is more than twice as much, they are laid out at that pace and the hole stays a hole. Otherwise they are spread over it.
  - The log is marked as having estimated times, and the notes say so, in three cases: more than one row in ten of a recording shares its time with the row before; three rows or more share its first or its last time; or three rows or more share a time in the middle and were laid out over more than one and a half usual steps of the column, because whether they took one step or all of that time is not known. This is judged for each recording, not for the file as a whole. Two rows that share a time now and then do not mark a log. Neither do a few coarse steps in the middle of a recording that each keep the length of a usual step: only how such a step is split between its rows is a guess.
  - What the import cannot see is a clock that stands still in the middle of a recording and then goes on from where it stopped, without catching up. The rows written meanwhile carry one time and the next row follows one usual step later, which is also what rows written in a burst look like. They are laid inside that one step, and whatever they show counts for that long only.
  - Where the times are estimates, or assumed because the column is missing or cannot be read, rates of change are approximate and the ignition analysis restores no timing from that log. How long the engine ran somewhere is not known from it.
  - Where the time starts again, a second recording follows in the same file. The two are joined end to end and the notes say so. How long lies between them is not known.
  - A row stands for the time up to the next row. The last row of a recording, and a row before a pause, has no next row to say how long that is. It is given the time of the row before it, and no more than the typical row of the file.
- **Pressure.** A unit that says gauge or absolute decides what the column is: `Manifold Pressure (psig)` is read as pressure relative to atmosphere, `Boost (psia)` as manifold absolute pressure. Where the name spells out the opposite of the unit (`Manifold Absolute Pressure (psig)`), or the channel has no gauge form (boost target, atmospheric pressure), the column is kept but not used.
- **Rows of a second source.** A wideband controller's own log merged into the ECU's log by time gives a file in which the rows of the two alternate: the ECU's rows hold no wideband reading, and the wideband's rows hold nothing else. The four analyses set aside every row that holds no reading of engine speed, load, airflow, MAF voltage or throttle, and go through the rest as the ECU's logger wrote it. A wideband reading on a row that was set aside is still used, at the time of its own row. A recorded pressure or knock hazard that cannot be assigned to a cell can block increases across the drive. The ignition analysis sets no row aside that holds a reading of knock retard, fine knock learning or the advance multiplier: retard on a row is retard the ECU held, whatever else the row lacks, and such a row counts as a row without engine speed or load (see "Ignition timing"). Each result has a note that counts the rows that were set aside. What is not handled is a file in which the engine channels themselves are written at different rates: a row with an empty field is left out by the analysis that needs that field.
- **A row of units.** A unit in it that the program does not know is not dropped: the column is kept but not used, and the notes name the unit. Reading it in the usual unit instead could be wrong by a large factor.
- **The ignition advance multiplier.** projectLAMBDA writes it under `Ignition Advance Multiplier` with no unit, as a fraction of 1. A column for the multiplier without a unit whose readings all lie from 0 to 1 is read that way, and the log's notes say so. Any other column for it without a unit, and one given as a count, a raw value or an estimate, is shown with a note that its scale is not known: it does not count as the multiplier at its maximum, so no timing is restored and no duty is raised from that log, and the ignition analysis names it under "Advance multiplier of unknown scale", as a serious finding when its readings are not all the same.

Things it deliberately refuses:

- A generic “Knock Correction” column is display-only. Explicit feedback knock correction or the projectLAMBDA “Knock Retard” channel can supply a retard observation, subject to the sign and unit checks. The diagnostic composite channel cannot establish an absence of knock.
- A load column in percent offered as load in g/rev. They are different quantities.

By the account of the program's second reviewer, the importer was replayed against 58 archived recordings of this car, outside this repository. All contained front oxygen voltage and a commanded mixture, and none a measured wideband lambda. No test in this repository reads one of those files. Other logger versions can use different headers and units.

### Confirming an oxygen source

Open a recording in **Logs** and expand **Oxygen evidence**. Front O₂ voltage is a switching signal. The command is the ECU's target. A generic A/F or lambda header and a controller name leave the actual source unverified. For an eligible original channel, record the physical controller and input, calibration and units, how you identified the tune installed for this drive, and how you verified the time offset. An ECU-converted front A/F channel also requires the correct front-wideband configuration and conversion table in the current tune. The simulated front voltage from that controller supplies no independent confirmation.

The verification applies to this recording's bytes and the current tune. A new analysis uses the recorded alignment. Withdrawing or changing verification invalidates the old result, including any accepted step based on it. Undo that step and rerun before exporting. An existing exported file must be reviewed separately. The local workbench clears its in-memory verifications on restart. Its export report records the evidence used for an accepted step.

## Auto-tune

Four analyses. Each works from the **current** tune and the logs you tick, so running one again does not stack a correction on top of an earlier one. Each has settings with the defaults shown; **Back to the defaults** restores them. Every setting has a fixed range: a value outside it is moved to the nearest end of the range, the result carries a note that says so, and the settings then show the value that was used.

After a run, the screen shows what was found, the evidence, and the suggested cells. Under the summary the **Result** card names the logs the result was worked out from, each with the number of samples it held at that moment, and says of each whether it was closed or read again since. The ticks beside **Logs to analyse** say what the next run would use; they can be changed without the result changing. Pick cells and choose **Accept the picked cells**, or **Accept all in this map**, or **Accept everything**. Accepting writes into the draft only. A suggestion for a cell that the draft has already changed to something else is a *conflict*; it is skipped, the other cells are written, and the message says how many were skipped. To replace such values with the suggestions, tick **Overwrite conflicting cells too, this once** before accepting. The tick counts for that one accept and is cleared after it, and the message says how many values were replaced; Undo puts them back. If another current tune is opened, the results of all analyses are dropped and the analyses have to be run again. If an analysis was run again in another window, accepting from a window that still shows the earlier result is refused, and that window is drawn again with the result the program holds. Suggestions for a map are also refused while the draft has other axis breakpoints for it than the current tune: they were worked out for the cells of the tune that was in the car, and with moved breakpoints the same cells stand for other operating points. The map's card says so and offers no accept buttons until the axis change is undone. And nothing of a result is accepted once a log it was worked out from has been read again from the log folder, because its file changed or because it was opened again from the list of the folder: the result was worked out from the log as it was, not as it is now. The **Result** card says which log, the accept buttons are gone, and **Run again** works out a new result. Closing the log does not bring the old result back. A result of the ignition analysis is tied to the reference tune as well, because it takes from the reference how far timing may be restored: if another reference is opened afterwards, the reference is closed, or one is opened where none was, nothing of that result is accepted, and the **Result** card says which reference it was worked out with and which one, if any, is open now. The same file opened again is the same reference, and the result stands again. The other three analyses do not read the reference.

### What holds a change

Two kinds of suggestion ask more of the engine: timing given back by the ignition analysis, and wastegate duty raised by the boost analysis. Data that asks for one of them is not enough. Where the logs show the engine at a limit, where they lack a reading that could show it, or where the tune has switched off what the change relies on, the change is *held*: it is worked out like any other, but listed apart and never suggested. Taking timing out and lowering duty are never held. Two sets of rules decide, and a change is suggested only where both let it. The first goes by what the logs show at an engine speed; it is described first. The second asks every row for the readings of that one moment; it is described under "The readings on a row" below. Both serve both analyses. Taking fuel or airflow out is not judged by the first set; the fuelling check and the MAF calibration have the rules described under each.

A row of a log shows the engine at a limit with:

- knock retard, or learned retard (fine knock learning), below zero;
- a mixture that the fuelling check, run with its default settings, counts as lean under load (see "Fuelling check"). That includes the front oxygen sensor reading lean in power mode where a wideband reads on target or rich at the same moment: one of the two is wrong, and it may be the wideband;
- boost more than **On target within** above its target, at a throttle of **Judge above throttle** or more, where the target is at least 8 kPa above the barometric pressure. The target is the logged one, or the one worked out from the tune where none was logged;
- boost closer to the fuel-cut limit than **Warn within this of fuel cut**, or at it, with the limit taken at the barometric pressure of the row.

The barometric pressure is the logged one, or 101.3 kPa where the log holds none. The ignition analysis has no boost settings and uses those of the boost analysis at their defaults: 6 kPa, 50 % and 12 kPa.

A row on which the engine ran lacks a reading that could show it when it holds:

- no knock retard reading, or one above zero, which is not understood;
- no reading of the mixture that counts on the cell. A wideband reading (lambda 0.5 or more) counts on every cell; in an imported log it is one only after its source has been confirmed (see "Confirming an oxygen source"). A reading of the front oxygen sensor (0 to 1.2 V) counts only with the setting **Count the front oxygen sensor below 5000 rpm** switched on, only on cells the ECU reads below 5000 rpm, and nowhere if the tune reads that input as a wideband signal. A cell counts as read from 5000 rpm when the next higher engine speed breakpoint of its map lies above 5000 rpm, or when its row is the highest: with breakpoints at 4400, 4800 and 5600 rpm, the ECU reads the cells on 4800 rpm up to 5600 rpm, so they need a wideband, and those on 4400 rpm do not;
- no usable manifold pressure: none, or a reading no engine gives (see "Boost control");
- boost (manifold pressure above the barometric pressure) at a throttle of **Judge above throttle** or more, or on a row without a throttle reading, and no boost target logged on the row. A target worked out from the tune is what the tune asks for, not what the ECU aimed at, and does not count here.

A narrowband sensor, such as the stock front sensor, only tells whether the mixture is richer or leaner than stoichiometric. In power mode, where the ECU commands a rich mixture, it reads rich at the commanded mixture and also at a mixture well leaner than that. So by default its reading lets no timing back and no duty up: only a wideband does, at every engine speed. **Count the front oxygen sensor below 5000 rpm** is a setting of the ignition analysis and of the boost analysis, off by default. Switched on, the program takes the front sensor's reading as enough on the cells the ECU reads below 5000 rpm; the reason printed for a suggested change then says for how many seconds of the cell's rows only the front sensor read the mixture. A mixture leaner than commanded but still richer than stoichiometric goes unseen on those cells then. From 5000 rpm on the program takes only a wideband, whatever the setting: log one before you look for timing or duty there.

Where a reading holds a change:

- On the wastegate duty map, a row that shows the engine at a limit holds the cells of every throttle at its engine speed (the one or two rows of the map it has a share in). A row that lacks a reading holds the cells it has a share in, or every cell of its engine speed if it holds no throttle reading.
- On the spark maps, a row of either kind holds the cells it has a share in.
- A row without engine speed is placed nowhere; what it holds is in the next list and under "Ignition timing".

These hold every cell:

- The tune has fuel and spark learning switched off. By the vendor's description of that switch it switches off knock protection too. The ignition analysis then restores nothing and says so; the boost analysis raises no duty.
- For duty, also: the ignition advance multiplier read below 1 on a row of a log on which the engine may have been running; knock retard on a row without engine speed; a wideband or front oxygen sensor column in a log without an engine speed or a load column, whose readings cannot be judged. The ignition analysis has rules of its own for these.

**The readings on a row.** The second set of rules looks at each row on which the engine ran (400 rpm or more, or no engine speed reading) by itself. The row holds the cells it has a share in when it shows one of these:

- feedback knock retard or fine knock learning below zero, or an advance multiplier below 0.999;
- a wideband reading more than 4 % leaner than the commanded mixture, at a load of 1.2 g/rev or more, on a row without a load reading, or where the ECU commanded a mixture richer than lambda 0.995;
- manifold pressure more than **On target within** above the logged boost target (6 kPa in the ignition analysis) while it is above the barometric pressure, at any throttle;
- less than 12 kPa between the fuel-cut pressure at the row's barometric pressure and the higher of its manifold pressure and its logged boost target;
- under boost: injector duty of 85 % or more, or the stock front sensor below 0.65 V where the ECU commanded a mixture richer than lambda 0.995.

And the row holds them when it lacks one of the readings that would rule those out:

- a feedback knock retard reading of exactly zero, fine knock learning from 0 to 45°, and an advance multiplier of 0.999 to 1 on a scale the program knows (see "Which logs work");
- a wideband reading and the commanded mixture. With **Count the front oxygen sensor below 5000 rpm** switched on, the voltage of the stock front sensor (0 to 1.2 V) stands in for them on cells the ECU reads below 5000 rpm, where the tune is known to read that input as the stock narrowband and the column is the sensor's own voltage as it was imported, not one worked out or set by hand;
- manifold pressure, the boost target the ECU logged and a barometric pressure between 50 and 110 kPa, on every row and not only under boost;
- under boost: a commanded mixture richer than lambda 0.995, a fuel-cut pressure in the tune for that barometric pressure, and an injector duty reading. Where the front sensor stands in and the log holds no commanded mixture, the sensor has to read 0.65 V or more.

Under boost means that the manifold pressure is above the barometric pressure, or the logged target where the row holds no manifold pressure. A row that shows or lacks one of these and cannot be placed on the map holds every cell; with the setting switched on, a row that lacks nothing but a wideband holds the cells the ECU reads from 5000 rpm. The second set also lets nothing through from a log whose row times are estimates, and nothing on a tune in which fuel and spark learning is not known to be switched on. For duty, the tune must show wastegate control switched on and proportional boost control switched off, and hold a maximum duty table with the breakpoints of the base duty table; with proportional control on, duty is still lowered. A cell held by this set alone is listed as a held change with the reason, and the findings "Duty increase held" and "Timing restoration held" count such cells by reason.

**Held changes.** A held change is not one of the suggestions, and none of the accept buttons writes it. Each map lists its held changes below its suggestions, in a section that is open when there are eight or fewer: the cell, its current value, the value it would have, the change, what asked for it and what holds it. Each reading that holds it names the log, the time of the row it quotes (the worst on the cell), the first and the last row of that log on the cell, how long it showed on the cell in all, and in how many logs. **Show in the log** opens the log at that row, as long as the log is open as it was when the analysis ran. In the heat map, with **Cells show** set to **suggested change**, a held cell reads "held" in a dashed frame, and its tooltip gives the value it would have and what holds it. How many changes are held is shown on the map's card, on the **Result** card, beside the analysis in the list at the side and in the message after a run. A cell whose timing would come back in both the base and the learned map is listed under both.

### MAF sensor calibration

![MAF calibration analysis](img/auto-maf.png)

In closed loop the ECU trims fuel until the mixture is right, so a steady trim at some sensor voltage means the airflow read at that voltage is off by about that much. The analysis collects short-term plus long-term trim per cell of the MAF curve, using only warm and steady running, and suggests a corrected curve.

- Transients are left out: samples count only after the throttle and the airflow have been steady for a short time.
- Cells with too little data are not changed, with two exceptions. A short run of such cells between two corrected cells is filled in from both sides. And an upward correction at either end of the logged range fades out over a few cells instead of ending in a step; a reduction is not faded into cells without data.
- If the corrected curve would no longer rise with voltage, the upper cell of each such pair is raised until it does. Cells are only ever raised by this, so a cell without data never loses airflow because of it; a warning says how many cells were raised.
- A cell never moves further than the limit per pass, and a total trim beyond a set size is treated as a fault, not as calibration error.
- With a wideband source verified for this recording and tune, power-mode running can contribute measured mixture data. Each of those samples is worked out twice: as the wideband measured it, and with the long-term trim of that moment taken out. The program does not know whether this ECU keeps applying that trim in power mode, so it uses the result that reads more air. Where the trim is large the top of the curve can come out a little rich on one pass, and the next log shows what is left.
- The same sensor voltage can be crossed both in closed loop and in power mode. A cell is not given less airflow than its own power-mode samples support, however many closed-loop samples it has: not at all where the wideband read on target or lean, and no further than the wideband shows where it read rich. A warning names the widest such disagreement, and the reason printed for a cell gives both figures.
- A wideband reading in power mode that is leaner than **Ignore trims beyond** allows is too far out to size a correction, but it is not dropped: the points of the curve it falls on lose no airflow, and a warning gives the reading (lambda measured against commanded, and where). From 15 % lean the warning is a serious one: if the reading is right, that is a fuel supply problem, not a calibration error. Whether the wideband read that lean is judged by the leaner of the two readings around a sample's moment, so one lean reading among rich ones is enough.
- A correction is sized only from samples taken on a warm engine in steady running, with power mode neither just entered nor about to end (0.3 s either way), and with a wideband reading on both sides of the sample's moment. Other power-mode samples size nothing, but a lean wideband on them still counts. More than 4 % leaner than commanded for half a second or more at a stretch, on samples of either kind: the points of the curve those samples fall on lose no airflow, whatever their other samples average. A stretch ends at a sample that shows otherwise (closed loop, or a reading that is not lean) and at a break in the recording; a row that says nothing, because a field is empty or the sample cannot be placed, does not end it unless half a second passes without a lean sample. The result names it, as a warning where that kept a point from losing airflow and as a note otherwise. A pull through first or second gear is a transient from end to end, and this is what covers it. A reading beyond **Ignore trims beyond** for less than half a second while the airflow is changing holds its points too and brings a plain warning, not a serious one. The one case that is left out without a word is such a moment in the first or last 0.3 s of power mode: there the wideband shows the mixture of the state next to it, the closed-loop mixture that has not been enriched yet, or the fuel cut after the throttle shuts. For the same reason the reading a warning quotes as the leanest is one from inside power mode: a reading from its first or last 0.3 s counts towards a lean run that lasted, but it is quoted only when the run holds no other, and the warning then says where it was taken.
- An engine that is not warm yet is the same case: its samples size nothing, in closed loop or in power mode, but a wideband that reads lean in power mode on it holds its points by the rules above, and a note says how many of the lean samples were taken before the engine was warm. A wideband controller does not measure the mixture while its sensor heats up after a cold start; what it puts out then can look like a lean reading, and the program cannot tell the two apart.
- The log has to hold the commanded mixture as well as the wideband reading, as for the fuelling check. A wideband reading in power mode without it cannot be judged, because the tune has several power-mode targets. Such a reading sizes nothing, but the points of the curve it falls on lose no airflow, since the wideband may have read lean there. A warning counts those samples and names the column to add. The same holds where the long-term trim is not in the log or its field is empty, and where the log does not show whether the ECU was in power mode at all (boost at part throttle without the commanded mixture is the usual case).
- A wideband column may have empty fields between its readings, as when the wideband is polled more slowly than the ECU or two logs were merged by time. Readings up to half a second apart are read across. Further apart, each reading stands for the samples within half a second of it: it can hold a point of the curve and be reported, but it sizes nothing. Power-mode samples with no reading that near are counted in a warning.
- A log without the fuel-trim columns is not skipped if it holds a wideband: its closed-loop samples say nothing, its wideband readings are looked at as above, and a warning says which log it is.
- **Use wideband data in power mode** controls whether wideband observations can size a MAF correction. Turning it off still protects a shared airflow point where an under-load observation is missing or conflicts with a reduction.
- A point of the curve that a row under load lies on is held, and the finding "Airflow changes held under load" counts such points. A row counts as under load in power mode, with the manifold pressure above the barometric pressure, or, where the log does not show whether the ECU was in power mode, at a load of 1 g/rev or more. The point then changes in neither direction if the log holds no wideband whose source has been confirmed, if its row times are estimates, or if the front oxygen sensor reads lean in power mode while the wideband reads on target or rich. It loses no airflow if the row shows one of the readings listed under "The readings on a row", or lacks one of those that would rule them out; the last rows of a recording, which end before a delayed wideband reading could arrive, are held only by what they show. A wideband reading taken as power mode starts or ends is not judged for this.
- A row with an engine speed below 400 rpm is a row of an engine that was not running: it sizes nothing and holds nothing. Where such rows lie on a point of the curve that stands for more than 5 g/s of air, the result says that the engine speed column is in doubt.
- Smoothing evens out noise between neighbouring cells. It moves a cell by no more than 1 % away from what the cell's own data shows, however much more data the cell next to it has. Where the data of two neighbouring cells is 5 % or more apart, a warning names them: a sensor curve does not jump like that, so one of the two is probably not a calibration error.
- The analysis refuses a tune that blends in speed-density airflow or has the MAF disabled, and one with short-term trim switched off: the trims would not isolate the MAF curve.

### Ignition timing

![Ignition timing analysis](img/auto-ignition.png)

Every time the ECU steps its knock correction, the operating point is noted. Where knock repeats on a cell, or a single event is deep, the analysis suggests taking that much timing out of the map so that the ECU does not have to.

- By default it only removes timing.
- **Restore timing towards the reference** is off by default. Switched on, it gives timing back only on cells with long knock-free warm running, in small steps, and never past the reference. It needs a reference tune with the same breakpoints on the spark map axes as the current tune; with other breakpoints nothing is restored and the result says why.
  - Knock-free running counts for the cell the engine ran nearest to, and only on rows that show all of it: a knock retard reading of zero, no learned retard, the advance multiplier at 1 and a warm engine. A reading that is missing counts as nothing, not as zero.
  - Nothing is restored unless every ticked log holds engine speed and load, the knock retard, the fine knock learning, the advance multiplier and the coolant temperature, holds a knock reading on at least nine rows in ten, and holds no knock reading above zero. That includes a log the analysis skips because it holds no engine speed, no load or no knock reading at all. The result names what is missing.
  - Nothing is restored while a ticked log has rows without engine speed or load, if more than one row in ten is such a row, or if one of them shows knock retard or learned retard. Such a row cannot be placed on the spark maps, so where the engine was on it is not known. The result warns about either and names the log. Rows on which the engine was not running do not count. Rows that were set aside as the rows of a second source do not count either; a row that holds a knock reading is never one of those, whatever other columns the log has.
  - Nothing is restored while the advance multiplier reads below 1 on any row of a ticked log on which the engine may have been running. That includes rows without engine speed or load: the multiplier is one value for the whole engine and needs no place on the map. The result then carries a serious finding with the lowest reading, and its summary gives that reading too: a result without a knock event does not read "No knock activity" then. Nothing is restored either while a ticked log holds the multiplier on a scale the program does not know (see "Which logs work"); the result names the log under "Advance multiplier of unknown scale".
  - Nothing is restored while a ticked log shows knock retard that was already in place when it was first read: at the start of a recording, after a pause, or after a reading too old to compare with (see "Where an event is placed"). Where that knock began is not in the log, so it may have been on a cell the logs show as quiet. The result names the log. Record again from before the pull, or untick that log.
  - Nothing is restored from a log whose row times are estimates (see "Which logs work"). Time without knock on a cell is the evidence, and such a log does not give it.
  - A cell next to one that knocked, shows retard or loses timing is left alone.
  - So are the cells between the two readings of a knock step that was placed where the retard was read (see "Where an event is placed"): every cell from the one the engine was nearest to at the reading before the step to the one at the reading with the retard, and the cells next to those. The knock happened between the two readings and may have begun on any of them. This also holds for an event that is ignored for its light load.
  - A cell that would get timing back and is left alone for one of the two reasons above is listed with the map as a held change; the finding "Timing not restored next to knock" counts them.
  - Nothing is restored on a tune that has fuel and spark learning switched off: by the vendor's description of that switch, knock protection is switched off with it, and the ECU would not answer knock on timing that was given back.
  - No timing is given back on a cell where a row with a share in it shows knock retard or learned retard, a lean mixture under load, boost above its target or boost close to the fuel-cut limit, nor on one where such a row lacks a knock retard reading, a reading of the mixture that counts there (a wideband; with **Count the front oxygen sensor below 5000 rpm** switched on, the front oxygen sensor as well on cells the ECU reads below 5000 rpm) or a usable manifold pressure, or shows boost at 50 % throttle or more without a logged boost target. See "What holds a change". Such a cell is listed with the map as a held change; the findings "Timing not restored where the engine was at a limit" and "Timing not restored where a reading was missing" count them. A cell is held as well where a row with a share in it fails the second set of rules ("The readings on a row"); the findings "Timing restoration held" count those by reason.
- A row without a knock reading is neither knock nor knock-free running. The same goes for a knock reading above zero: retard is zero or negative, so such a reading is not understood. The result counts these rows and warns about them; knock on such a row cannot be seen. A row without engine speed or load cannot be placed on the spark maps. Retard on such a row is reported, but no timing is taken out for it, since the log does not say on which cells. A result without a knock event does not read "No knock activity" then: its summary and the finding say that knock retard was read on rows that cannot be placed. With more than one such row in ten and no retard on them, they say that rows were left out. A log whose knock columns are missing, or there but empty on every row, is skipped with a warning, and nothing is restored while it is ticked. A result that finds no knock then says that it speaks for the other logs only, in its summary and in the finding. If none of the ticked logs can be used, the analysis is refused.
- **What counts as a knock event.** The feedback retard reading a quarter of a degree or more further back than the last reading that was understood. Rows without a reading, a reading above zero or a pause in between do not hide the step.
  - A reading stays the one to compare with for five seconds. Retard that is in place with nothing fresh before it is compared with zero and counts as an event. That covers retard already there at the start of a recording, and at the start of a second recording in the same file.
  - Retard that stays where it is counts once, not once for every pause or empty row it is seen across.
- **Where an event is placed.** Between two readings no more than 1.5 s apart, with no pause between them, the knock happened between the two. The event is placed midway if the two readings lie no more than one row and no more than one column of the spark map apart. A reading past the last row or column of the map counts as that far past it, in cells as wide as the last one. Placed midway, an event takes no timing out of a cell that neither of the two readings lay on. If the two lie further apart, as on a tip-in in a log written a few times a second, the event is placed where the retard was read: half way could be a load the engine passed in an instant, and the cells it was on when the retard was read would keep their timing. No timing is restored between the two readings then. An event after an older reading or a pause is placed where the retard was read too, and listed as "already in place": the retard was in effect there, but the log does not say where the knock began. No timing is restored while such an event is in the ticked logs. The result says how many events are of either kind.
  - **Ignore below load** is judged by the load at which the retard was read, wherever the event is placed.
- The timing is taken from the learned advance map first and from the base map after that, unless you choose otherwise. Where the advance multiplier was below 0.95 at the knock events, or was not read, it is taken from the base map: that timing is in effect whatever the multiplier is. With the learned map chosen as the only target, a cell gives up no more than that map holds there. The summary and the reason on each cell state what the cell gives up, and a warning counts the cells that needed more.
- Each change is repeated in the map copies where they held the same value. Restored timing is repeated in a copy no further than the reference holds in that copy.
- The event list under the result shows the knock events, deepest first, up to 40 of them; the line above it gives the number of all events. Events past the first 40 still count towards the result. Each listed event has engine speed, load, how it was seen, advance multiplier and intake temperature, and **Show in the log** jumps to it. "A step back" is a step between two readings close together on the map; the event is listed half way between them. "A step back, listed where it was read" is a step whose reading before lay more than one row or one column of the spark map away (a quick change of load or engine speed, or a slow log); the knock may have begun on a cell between the two, so no timing is restored there. "Already in place" is retard that was there when it was first read; where the knock began is not known, so no timing is restored while such an event is in the logs.

### Boost control

![Boost control analysis](img/auto-boost.png)

While holding boost on target, the ECU adds a correction to the base wastegate duty. A correction that keeps pointing the same way means the base table is off there. The analysis suggests moving the table by a share of that correction.

- Only running close to the target, at high throttle and with steady pressure is used.
- Reductions are allowed to be larger per pass than increases, because more duty means more boost.
- Overshoot above a set size and boost within a set distance of the fuel-cut limit are reported. The size of overshoot is for the report only; the distance to the fuel cut also keeps duty from being raised (see below).
- It needs engine speed, throttle and manifold pressure in the log, and the wastegate duty or the ECU's duty correction to learn from. The boost target is taken from the log when it was recorded and worked out from the tune's tables otherwise; logging it is more reliable. Without it, no duty is raised on a cell where the log shows boost at **Judge above throttle** or more (see below).
- Boost targets themselves are never changed by this analysis. No duty is added at an engine speed at which the logs show boost above its target by more than the on-target window. That goes for every moment of every pull, not only for its peak, and whatever size of overshoot is set for the report. The maximum duty table is treated as a deliberate ceiling.
- Nor is duty added at an engine speed at which the logs show knock retard, a lean mixture under load or boost closer to the fuel-cut limit than **Warn within this of fuel cut**; on a cell with a row that lacks a knock retard reading, a reading of the mixture that counts there (a wideband; with **Count the front oxygen sensor below 5000 rpm** switched on, the front oxygen sensor as well on cells the ECU reads below 5000 rpm) or a usable manifold pressure, or that shows boost at **Judge above throttle** or more without a logged boost target; or on any cell when the tune has fuel and spark learning switched off, when the advance multiplier read below 1 in a ticked log, or when a ticked log shows knock retard on rows without engine speed or holds a reading of the mixture without engine speed or load. See "What holds a change". Such cells are listed with the map as held changes, and the findings "Duty not raised where boost overshot", "Duty not raised where the engine was at a limit", "Duty not raised where a reading was missing" and "No duty raised" count them. A cell is held as well where a row with a share in it fails the second set of rules ("The readings on a row"), or where the tune does not show wastegate control on and proportional boost control off; the findings "Duty increase held" count those by reason. With proportional boost control switched on in the tune no duty is raised, because that controller's share of the duty is not in the logged correction; duty is still lowered.
- A sample with a reading no engine produces is left out of everything, counted and reported: engine speed above 10,000 rpm, throttle or duty outside 0 to 100 %, a duty correction beyond 50 % either way, a pressure outside 0 to 500 kPa. One such sample would otherwise decide a cell, and a column that is something else than its name says would be learned from. A row with an engine speed below 400 rpm is a row of an engine that was not running: it sizes nothing and holds nothing. Where such rows show manifold pressure more than 8 kPa above the barometric pressure, the result says that the engine speed column is in doubt.
- A row on which the logged duty differs by more than 3 % from this tune's base duty plus the logged correction sizes nothing and holds the cells it has a share in against more duty, unless the duty is at zero or at the maximum duty table: the log was then not recorded with this tune, or the controller ran in a mode this analysis does not model. Where more than 20 rows could be compared and more than a quarter of them are like that, the result warns "Logged duty does not match this tune".
- The limit per pass holds for the value as it is stored. Duty is stored in steps of about 0.4 %; a change that rounding would carry past the limit is taken back by one step, and a change smaller than one step is not made. Rounding never moves a cell against the correction.

### Fuelling check

With the stock narrow-band sensor the mixture in power mode cannot be measured, only checked for reading rich. The analysis reports lean readings under load, injectors near full duty, the MAF sensor near the end of its range and large fuel trims.

The narrow-band check is made in power mode under load once the engine has run steadily for a moment, or has been in power mode under load for half a second, so a quick pull is checked as well. It is made whether or not the log holds a wideband. Where the wideband reads on target or rich against the commanded mixture while the narrow band reads lean, the result says that the two sensors disagree instead of taking either one's word. The check is not made where the tune reads the front sensor input as a wideband signal; a note says so.

With a verified wideband source for the current recording and tune it compares measured and commanded lambda cell by cell. It suggests corrections only if you switch that on, and by default those suggestions only ever add fuel.

- The wideband decides whether a cell changes and which way. A cell that read leaner than commanded is never given less fuel, a cell that read richer never more, and a cell on target is left alone.
- The size also looks at the long-term trim in the log. Each cell has two figures: the error as measured, and the error with the long-term trim of that time taken out. The program does not know whether this ECU applies that trim in power mode, nor whether the trim will still be there once the MAF curve is corrected. So fuel is added by the larger of the two figures, and taken out only where both say rich, by the smaller. Where a trim that adds fuel is what keeps a cell rich, nothing is taken out and the result says so.
- A reading more than 30 % leaner than commanded is not used to size a suggestion. No fuel is taken out of a cell it falls on, whatever the rest of that cell's readings average, and a serious warning gives the reading and where it was.
- Lean readings are counted the same way as in the MAF analysis. A sample in steady running counts by itself. A sample taken while throttle or airflow was changing, or in the first or last 0.3 s of power mode, counts where the lean readings last half a second or more at a stretch. The wideband is judged by the leaner of the two readings around a sample's moment. More than 4 % lean under load for 0.3 s in all is a serious finding. The reading it quotes as the leanest is one from inside power mode, as in the MAF analysis: at the end of a pull the last samples show what the wideband read as the throttle closed, which is the fuel cut or the mixture going back to stoichiometric, not how lean the engine ran.
- The log has to hold the commanded mixture as well as the wideband reading. Without it the reading cannot be judged, because the tune has several power-mode targets; the result says so and names the column to add. What can still be said is whether the reading was more than 4 % leaner than stoichiometric (above lambda 1.04), or than a power-mode target of the tune where one is leaner still. That is leaner than anything the ECU can have commanded under load, and a serious finding of its own. A reading short of that, such as lambda 1.03, is only named as one that could not be judged.
- Fuel is taken out of a cell only where the wideband data on it is complete. A cell keeps its fuel where a reading could not be judged, where the wideband read lean under load for half a second or more at a stretch, and where the long-term trim of a sample is not in the log. A note counts those cells.
- Nor is fuel taken out of a cell that a row under load lies on, as the MAF calibration counts it, unless that row carries a confirmed wideband reading and the other readings listed under "The readings on a row". The finding "Fuel changes held under load" counts those cells and says how many of them read rich enough to lose fuel. Fuel that the wideband shows to be missing is still added to such a cell.
- Correct the MAF curve first and log again. An error in the MAF curve shows up here too, and this map is for what remains at particular engine speeds and loads.

## Review & write

![Review screen](img/review.png)

**Checks on the draft.** Rules applied to the whole draft: switches that disable a protection, shapes that do not look like a real map, map copies left behind, and distance from the reference in the direction of more risk (more advance, leaner targets, less fuel, less airflow read, more boost, limits moved). Each finding is a note, a warning or a serious warning, and most have a link to the map.

What counts is what the engine gets, as far as the maps show it. Ignition advance is base + learned × the ignition advance multiplier, so it is compared with the multiplier at 1 and at 0: advance moved out of the learned map into the base map is advance the engine keeps after knock. Boost targets count double where the boost scale switch is on. The airflow compared is the MAF curve with the MAF limit applied; a MAF limit of 0 is read both as a limit of 0 g/s and as "no limit", and the finding says which reading it shows. A lowered load limit is judged by what the maps give at the limit; a map read there that the reference lacks is compared with the current tune, and the finding names it. A draft that changes those maps at a limit the current tune already has lowered owns the finding. And "at 1.0 g/rev or more" includes the column just below 1.0 g/rev when the next breakpoint is above it, because the ECU reads between the two.

Two findings are about what the checks cannot settle by looking at cells. **Axis breakpoints differ from the reference** appears when an axis was moved: the maps on it keep their numbers but apply them elsewhere, so the checks compare those maps at matching engine speed and load instead of cell by cell and count "operating points". **Other maps differ from the reference** names every map that differs from the reference and has no check of its own, with the largest difference in each. Nothing judges those; look at each one yourself.

Most checks look one way only: for more advance, a leaner target, less fuel, more boost, a raised limit. A change in the other direction, such as timing taken out, is not judged, but it does not pass unmentioned either. **Changes the checks do not warn about** names each such map with the number of cells and the largest difference. That includes a map whose only finding is carried over from the current tune, when the draft changed it as well: it is listed with the cells the draft changed. It is always a note, and it means only that the map's own check found nothing of the kind it looks for. A switch is named whichever way it was turned: wastegate control switched on is a warning, for example, because boost is then driven towards the boost target map. A boost limit of 0 is a serious warning, since this program does not know whether the ECU would cut fuel at any boost or never. A MAF limit of 0 is a warning for the same reason.

With no reference open, the draft is compared with the current tune instead, by the same rules, and the findings read "than the current tune". That shows what the draft changes. It does not show what the current tune itself holds beyond a base map, so open the base map or the stock calibration as the reference whenever you have one; a warning says so while none is open.

If the reference holds a map in another size, or not at all, that map is compared with the current tune instead and the finding says so. This goes for single values such as the rev limit as well. Maps without a check of their own that had to be compared this way are listed apart, under **Other maps differ from the current tune**.

The checks tell the draft's own doing from what the current tune already had. Findings that were already true of the current tune, and that the draft does not make worse, are listed under **Already so in the current tune** and do not count as serious warnings of this draft. Any step the draft takes further in the risky direction is the draft's doing, however small: a cell leaned by one value step in each of twenty drafts is serious once it is far enough from the reference. Checks that describe the file as a whole (learning switched off, for example) keep their level whoever introduced the setting.

Passing the checks does not make a tune safe. They catch what can be caught without the engine.

**Changes from the current tune** lists every changed cell per map, with the axis values of the cell, the current value, the draft value and the change. **Revert** undoes the changes of one map. **Where the draft stands against the reference** does the same against the reference.

**Effect along a logged drive** is the comparison table from the Logs screen for the log you choose.

**Write the draft.** Give the file a name and, if you like, a note on what the draft is for. The program

1. refuses if the draft is identical to the current tune, if it is demonstration data, if the current tune can only be looked at (see Start), if a file of that name (or a change report of that name) exists, if the name cannot be used as a file name (the message gives the reason), or if the draft was changed in another window since this screen was drawn;
2. asks you to confirm that you have read the warnings when there is a serious one. The tick counts for the draft as it is at that moment, compared with the current tune and the reference that are open: if the draft changes afterwards, or another reference is opened or the reference is closed, it is cleared and has to be given again, even when the warnings read the same;
3. writes a new file into the `drafts` folder of the data folder, under the working name `<name>.tune.part`;
4. reads the file back and checks that it is byte for byte what was built, that exactly the intended cells differ from the current tune, that all maps are present in the original order with their sizes and units, and that the identification and description fields are unchanged;
5. gives the file its name, `<name>.tune`, when all of that holds. If any of it fails, the file never gets that name: it is set aside as `<name>.tune.REJECTED`, also when it cannot be read back at all (it is removed only if it cannot be given that name), and an error is reported;
6. saves a change report (`<name>.changes.md`) beside the file: the SHA-256 of the files involved, every changed cell, the steps that led there, what was verified, the findings of the checks and the checklist below.

The file name, the note, the replaced comment text and the tick are forgotten after each write and whenever another tune is opened, so nothing typed for one tune ends up in the draft of another.

**After writing**, the program shows this checklist, and it is worth following every time:

1. Open the draft in projectLAMBDA and read its log window. A line saying that a map could not be read and that factory values are used instead, or that a cell holds an invalid value, means the program rejected what the file holds there: do not put that tune in the car.
2. In projectLAMBDA, save the tune under a new name and run the **round-trip check** here with that file. Every cell should come back identical. A difference shows a value that projectLAMBDA rounded, limited or replaced.
3. Look at each changed map in projectLAMBDA and compare a few cells with the change report.
4. Keep the previous tune file, so that going back is a matter of writing it again.
5. On the first drive, log and watch knock correction, the ignition advance multiplier, fuel trims and boost before using full throttle.

**Links to a written draft.** **Save a copy…** and the round-trip check name the draft by the SHA-256 of its file. The list of written drafts starts again when another current tune is opened, or the same one again. A page that was drawn before that, in a second tab for example, then holds links to drafts that are no longer listed: such a link gives nothing and says so, and its round-trip check compares with nothing. It is never answered with another draft. The files themselves stay in the `drafts` folder.

## Live

![Live screen with the simulated car](img/live.png)

The Live screen reads values from the ECU through a serial port. With the projectLAMBDA Bluetooth tuner, that is the COM port Windows creates when the tuner is paired.

**Connecting through the Bluetooth tuner**

1. Pair the tuner in Windows as the vendor describes. Windows creates two COM ports for it; use the one listed as **Outgoing** (Bluetooth settings → More Bluetooth settings → COM Ports). If one port does not answer, try the other.
2. Close projectLAMBDA. Only one program can hold the port at a time.
3. Switch the ignition on, choose the port here and choose **Connect**.

The program asks the ECU to identify itself, compares the ROM id with the open tune and warns if they do not match, then reads the values you tick. A tune opened while the link is up is compared in the same way, and the Live screen shows the comparison with the tune that is open now. **Simulated car** in the port list is a built-in stand-in for trying the screen without a car. Every value it gives is made up; a label next to the link status says so while it is connected.

**What it reads.** Engine speed, airflow, MAF voltage, throttle, temperatures, fuel trims, manifold pressure, ignition timing, knock correction, oxygen sensor, injector pulse width, wastegate duty, battery voltage, vehicle speed and a few switches, as far as the ECU reports them as supported. Every extra value slows the readings down; at this link speed about four or five complete readings arrive per second.

**Recording.** **Record** saves the readings as a CSV file in the `logs` folder of the data folder and opens it under Logs. Record with the tune that is in the car open as the current tune. If the file cannot be written, the readings are still opened under Logs and the message says that no file holds them; they are then lost when the program ends. A recording that is still running when the link ends (**Disconnect**, connecting again, a serial port that stops working, or a fault in the program) is saved as if it had been stopped by hand. However it ended, the link's card then says what became of the last recording: the file it was saved to, or that no file holds it. The same line is written to the program's console window, which is where to look when the recording ended because the program was closed. Every window that shows the Live screen is told when a recording starts and when it ends, so a recording started in one window can be stopped in another. A Stop that comes before two readings have arrived ends the recording too; there is nothing to keep, and the message says so. If a request to start or stop fails, the screen asks the program what the link is doing and shows that. A file that could only be written in part is removed again, so a `live_` file in the folder is a whole recording.

There is one link at a time. Connecting again, from this page or from a second browser tab, first ends the link that was there and closes its port. A port that takes long to open and is given up with **Disconnect** is closed again when it does open; nothing is sent through it. A request to the ECU can also stop coming back, for example when the tuner loses its Bluetooth connection in the middle of it. **Disconnect** then waits 5 seconds, closes the port and shows the link as off. A link connected after that does not wait for the old request.

**When the readings stop.** Three things can be behind it, and the program treats them differently.

- *The ECU does not answer*, for example with the ignition off. The port still works, so the link stays up and the program keeps asking; the status reads "Connected, but the ECU is not answering". A recording keeps running and goes on when the answers come back, with a pause in it. If the readings do not come back with the ignition on, disconnect and connect again.
- *The serial port itself fails*: a read or a write returns an error, as it does when the tuner is unplugged or its Bluetooth connection is lost. Nothing sent to such a port comes back. After three readings in a row have failed that way the link is ended: a running recording is saved, the link's card says what the port reported, and the port is closed. A window that shows another screen gets the same message. Connect again once the tuner is back.
- *A request does not come back at all*: the port neither answers nor reports an error, and the program is left waiting inside the request. The loop that reads the values cannot say so itself, so a second one watches it. A reading that has been out for 15 seconds longer than a reading can take on a port that works (about 20 seconds in all with the standard set of values) ends the link the way **Disconnect** does: the port is closed, a running recording is saved, and the card says that a request did not come back. Time in which the whole program stood still, because the computer slept, is not counted. While the link is still connecting, nothing watches it: a port that does not respond then leaves the status at "Connecting" until you choose **Disconnect**.

Which of the three a Bluetooth port does when its connection drops was not checked on hardware. If the status stays at "not answering" after the tuner is back, disconnect and connect again.

A recording of the simulated car is demonstration data, like the two simulated drives. Its name and its first note say what it is, it is not saved to a file, and it is closed when you open a tune of your own. While a tune of your own is open, the simulated car is not recorded at all, so a made-up drive cannot end up among your logs or be read by an analysis of your tune.

**Trouble codes** are read and shown with their meaning where this ECU says it uses the code layout the program can decode. They are not cleared here. They are read between two readings of the values. If the reading before them has not come back after 5 seconds, the codes are not read, and the message says so.

**Limits of the live link**

- It only reads. It sends two kinds of request, "identify yourself" and "read these memory addresses". It has no code that writes to the ECU, clears codes or flashes.
- It was tested against a simulated ECU. With the real tuner and car it is untested until you try it.
- The SSM diagnostic knock channel is a composite observation. It remains visible in live readings and recordings. Ignition protection requires a separately identified feedback-retard channel.
- It reads the standard diagnostic values only. The projectLAMBDA logger offers more channels for this ECU, among them the boost target, the wastegate correction and the ignition advance multiplier, and it is faster. Prefer its logs for the analyses. (The multiplier can be ticked here as an unverified value for display; the analyses do not use it.)
- Do not accept an adapter firmware update in projectLAMBDA without reading [vendor-software-scan.md](vendor-software-scan.md#the-bluetooth-tuner): whether third-party serial access works the same after an update is not known.

## Keyboard

In the map table:

| Keys | Action |
|---|---|
| Arrow keys | Move; with Shift, extend the selection; with Ctrl, jump to the edge |
| Ctrl+A | Select the whole table |
| A digit, minus, point | Start typing a value for every selected cell |
| Enter or F2 | Edit the cell; Enter confirms and moves down, Esc cancels |
| Shift+Plus, Shift+Minus | One step up or down |
| Ctrl+C, Ctrl+V | Copy, paste |
| Ctrl+Z, Ctrl+Y | Undo, redo |
| Esc | Reduce the selection to one cell |

Charts can be read with the keyboard as well: focus a chart and use the arrow keys to move the cursor along it.
