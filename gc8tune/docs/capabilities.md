# projectLAMBDA's functions and this program's

The aim was a program with the capabilities of projectLAMBDA, plus automatic tuning and a three-way overlay, built around one car. This page sets the two side by side and is plain about where the aim was **not** met.

The short version:

- **Tune files and logs** can be opened, compared and analyzed. Supported AE481 layouts can be edited and exported with draft readback. Some owner files remain view-only until their layout is verified.
- **Everything that changes the ECU is left to projectLAMBDA**: reading and writing the ECU's memory, live tuning, resetting the ECU, the licence and the tuner's own settings and firmware. This program never writes to the ECU. That is a deliberate departure from "all capabilities"; the reasons are under [Why the ECU functions were left out](#why-the-ecu-functions-were-left-out).
- **Live data is here in a reduced form**: standard diagnostic values through the tuner's serial port, read-only, untested on the real device.

The list of projectLAMBDA's functions comes from its menus and dialogs, which are identical in stable 1.6.19.0 and beta 1.7.2.1, and from the vendor's online guide. The program was not run, so a function that appears in neither place would be missing here. The vendor's beta has since reached 1.7.3.6; that version has not been scanned or compared here.

## Tune files

| projectLAMBDA | Here | Notes |
|---|---|---|
| File → Open (`.tune`) | Yes | AE481 files only. Any other calibration is refused. A file of this calibration that names another ROM or car id than the ones the program was made for is opened for looking only |
| File → New (a stock calibration from the built-in collection) | No | The collection is the vendor's data and is not in this program. Create the stock tune in projectLAMBDA, save it, and open it here as the reference |
| File → Save, Save As | Different on purpose | A draft is always written as a new file, then read back and verified. Nothing is overwritten |
| Encrypted tunes (`.tunex`) | No | |
| ROM images (`.bin`) | No | |
| Several tunes open in tabs | Two slots (current, reference) and the draft | |
| Tune made by reading the ECU | Through projectLAMBDA | Read the ECU there, save the file, open it here |

## Editing maps

| projectLAMBDA | Here | Notes |
|---|---|---|
| Maps listed by category | Yes | Own grouping and wording. The id of each map in the file is shown, which is the same id projectLAMBDA uses |
| Type a value into the selected cells | Yes | |
| Undo, Redo | Yes | Also for accepted suggestions |
| Copy, Paste | Yes | Also to and from a spreadsheet |
| Paste Special: Add, Subtract, Multiply, Divide | Yes | The **Paste** mode next to the editing tools |
| Select All | Yes | Ctrl+A |
| Increment, Decrement (Shift+Plus, Shift+Minus; "by smallest amount possible") | Yes | **Step +/−**, same keys. Moves to the next value the ECU can store where that step is known, otherwise by the last decimal shown |
| Add, Subtract, Multiply, Divide | Yes | Buttons, plus **Set** and **± %**. The Ctrl+Plus / Ctrl+Minus shortcuts are not used because a browser zooms on them |
| Blend (described there as a 3×3 Gaussian blur) | Yes | **Smooth**: the same kind of weighted 3×3 average. Results at table edges may differ |
| Interpolate (four corners, or two ends) | Yes | **Interpolate across / down / both**. Here the fill follows the axis values; whether projectLAMBDA does the same on unevenly spaced axes was not checked |
| Editing axis (index) values | Yes | Behind **Expert mode**, with an order check |
| | Extra | **Take reference**, **Revert**, keeping map copies in step, range checks, storage-step rounding, warnings on special values |

## Comparing and understanding

No compare command was found in projectLAMBDA's menus. These exist only here:

| Function | What it gives |
|---|---|
| Three layers | Current tune, draft and reference in every table and chart |
| Difference views | Draft minus current, draft minus reference, current minus reference |
| Row and column charts | One slice of a table for all three tunes |
| Shading by log time | Which cells your driving has reached |
| A logged channel on a map | What any channel of the open logs read on each cell of a table: the mean, lowest or highest reading of the rows nearest to the cell, with the number of rows and their time |
| Effect along a logged drive | What each tune looks up along a recorded drive: airflow, load, spark, lambda target, fuel, boost target, wastegate duty |

## Automatic tuning

Not in projectLAMBDA. Here:

| Analysis | Evidence | Changes |
|---|---|---|
| MAF calibration | Fuel trims in steady closed-loop running below 5000 rpm (and wideband in power mode, if logged) | MAF curve |
| Ignition timing | The ECU's knock corrections | Learned and base spark maps, and their copies |
| Boost control | The ECU's wastegate duty corrections near target | Base wastegate duty |
| Fuelling check | Narrow-band or wideband readings under load | Reports; with a wideband and on request, the fuel load compensation table |

Every suggestion shows its evidence and is applied only when you accept it.

## Checking and writing a draft

| Function | In projectLAMBDA | Here |
|---|---|---|
| Rule checks on a tune (switches, shapes, distance from a reference) | Not found in its menus | Yes |
| List of every changed cell | Not found | Yes, with a saved change report |
| Verification of the written file | Not known | Read back and compared cell by cell |
| Round-trip check | | Compares a file saved by projectLAMBDA with the draft it was loaded from |
| Verify against the ECU (Tuning → Verify) | Yes | No: use projectLAMBDA |

## Logging and live data

| projectLAMBDA | Here | Notes |
|---|---|---|
| Logging → Start / Stop: live values and a CSV log | Reduced | **Connect and record** starts the selected profile after identification. The Live screen shows the achieved rate over the tuner's outgoing serial port. Tested with simulated ECUs in this repository's tests; Codex also ran it over a virtual serial link, outside this repository. A first recording on the owner’s hardware is still needed. |
| Channels that need the vendor's knowledge of this ECU's memory (boost target, wastegate correction, advance multiplier, fine learning, load and others) | From its log files | The live link here reads the standard diagnostic values, and one address that is not confirmed for this ECU: the advance multiplier, offered only with **Offer unconfirmed values too**. Record with projectLAMBDA when an analysis needs the others; this program opens those logs |
| Switch and relay status in a recording | Native advertised SSM channels | Includes the ignition and blower switches, camshaft and crankshaft position signals, intercooler auto washer relay and fuel pump relay when the ECU advertises them. Saved as individual 0/1 columns. Tested on a simulated ECU. |
| Logging profiles | Native named channel sets | Save several named selections for one ECU and choose one after a restart. The firmware and SSM IDs must both match the new identification. Missing channels appear on Live and each original recording keeps the requested and recorded IDs. Values of the standard set that the ECU does not offer are named on Live too. The automatic last choice by firmware, standard and all-advertised choices are also available. Larger sets use multiple serial requests. [Live logging guide](user-guide.md#live) |
| Reconnecting by itself when logging is interrupted | Yes | A Bluetooth link that drops, or on which no reading has come back for 10 seconds (the port may go quiet without an error; the ignition switched off looks the same), is tried again for up to 5 minutes, only through the same Bluetooth device: on its port, or on the one port Windows now lists for it; where that cannot be told for sure, the link ends and the recording is saved. A running recording goes on, with a marked gap. Untested on the real tuner |
| Finding the tuner's port | Extra | "Find the tuner" asks every serial port that no wideband controller holds to identify the ECU and remembers the one that answered (projectLAMBDA's own logs show it reaching the tuner through a Windows Bluetooth socket, not a COM port). The port list marks each port of Windows' own Bluetooth serial service as outgoing or incoming, from the record Windows keeps of the port's device. The address of the tuner's Bluetooth device is remembered with its port, so a port Windows has renumbered is found again. Connect says whether a port is busy, not there, or the incoming one. A direct Bluetooth socket connection, as projectLAMBDA's logs show it using, is not built here: the program reaches the tuner only through a COM port. None of this has been checked on a Windows computer with the tuner paired. |
| Continuous reads | Optional parked test | A fixed selection fitting one read can repeat after the program verifies the stream and can interrupt it. The operator names the port at launch and selects the option on the Live screen. Multi-request profiles use ordinary polling. A serial break ends the stream. Not run on the ECU or the tuner. [Parked comparison](user-guide.md#parked-comparison-of-polling-and-continuous-reads) |
| Recording history | Persistent on disk | **Live → Saved recordings** lists completed local captures across restarts. Each full CSV can be downloaded. Each keeps the moment it started, by the computer's clock with its offset from UTC. History has no application cutoff by recording age or count. Available disk space sets the storage limit. |
| Auxiliary logger (wideband controllers on a second port) | Partly: shown, not recorded | A wideband column in a log file is recognised; the analyses use it only once its source has been confirmed ([Confirming an oxygen source](user-guide.md#confirming-an-oxygen-source)). An AEM 30-0310 wideband controller on a serial port of its own is read, while the link runs or while it is off, and only listened to: the Live screen shows its reading in a tile ([Wideband controller on a second port](user-guide.md#wideband-controller-on-a-second-port)). Recorded: no. Counted as measured lambda: no. Not run with the controller. |
| Trouble codes: view | Yes | Decoded where the ECU reports a code layout the program knows; meanings unverified for this ECU |
| Logging → Reset ECU (clears codes and learned values) | No | Left to projectLAMBDA |
| Logging → Open Log Folder | Yes | The log folder on the Start screen, with optional opening of new logs as they appear |
| Viewing a log | Yes | Built-in viewer with the three tunes overlaid. Codex replayed the import against the owner's 58 archived projectLAMBDA CSVs, outside this repository; those files are not in it. |
| | Extra | Position of the engine on the open map while connected |

The Windows ARM64 package is native code for Windows computers with an Arm processor. Recording uses the local Bluetooth COM port and local storage. It has not been checked on such a computer with the paired tuner. [Setup](user-guide.md#starting-the-program)

## ECU and device functions

All of these are left to projectLAMBDA:

| projectLAMBDA | Purpose |
|---|---|
| Tuning → Read, Read RAM | Read the tune or the working memory from the ECU |
| Tuning → Test Write, Write, Write OEM | Write a tune to the ECU, or rehearse it |
| Tuning → Verify | Compare the open tune with the ECU |
| Tuning → Recover | Try to get back into flash mode when the ECU does not connect after a write |
| Tuning → Live Read, Live Write | Change maps in the running ECU. For this ECU twelve maps are offered, among them the MAF calibration, the spark maps, the power-mode fuel ratio, the boost target and the wastegate tables |
| Tuning → Device Info | The tuner: scan, voltage calibration, licence code, firmware |
| Communications test | Low-level link test |
| Read Full, Decrypt | Named in the program's command texts but not in its menus; not examined |
| Help → Updates | Program updates |
| Emissions liability disclaimer | The vendor's own terms |

## Why the ECU functions were left out

1. **Risk.** An interrupted or wrong write can leave an ECU unusable. The vendor's guide says so about its own, purpose-built write function ("Some ECUs cannot be recovered after the ignition is turned off while in a partially programmed state"). A second, independent implementation written without the car, the ECU or the tuner at hand would add risk for no gain: the working one is already installed.
2. **The licence.** Writing needs the vendor's flash routines and its knowledge of this ECU's memory. The licence agreement forbids reverse engineering and redistribution of exactly that, and this project did not study it.
3. **The licence system.** Flashing is tied to a licence held in the tuner and the ECU. Working around it was never an option.
4. **The goal of the car.** A reversible, close-to-original car is served by a tool that cannot change the ECU by accident.

The division of work that follows: this program prepares and checks a file; projectLAMBDA remains the only thing that touches the ECU.

## Where the aim was not met

Stated once more in one place, so nothing is hidden in a table:

- No reading, writing, verifying or recovering of the ECU. No live tuning. No ECU reset or clearing of codes.
- No licence, tuner configuration or tuner firmware functions.
- No stock calibrations built in; no new tune from a model list.
- No encrypted tunes, no ROM images.
- A wideband controller on a second port is read, while the live link runs or while it is off, and shown on the Live screen, but it is not recorded, and it counts as measured lambda nowhere.
- GC8tune's live channel set is narrower than the set in the owner's archived projectLAMBDA recordings. The physical Bluetooth scan rate still needs a same-profile comparison.
- One calibration only: AE481. That part was asked for.

## Stable or beta

The commands are the same in both. The beta's definitions list five maps for this car's ECU software that stable's do not: four for acceleration enrichment and a switch for a secondary wastegate output pin. A tune saved by the beta will therefore probably hold them (inferred from the definitions; not observed). Here they appear as maps without a description: kept exactly as they are, shown as plain numbers, locked unless expert mode is on, left out of the analyses, and named in a note on the Review screen. A reference saved by the other version is accepted; the Review screen says which maps could not be compared. The beta's definitions also give one table, the power mode entry delay, five values where stable's give it four. A tune that holds five is worked on like any other; that one table is shown in file order, cannot be edited and is written back as it was read. See [vendor-software-scan.md](vendor-software-scan.md#stable-against-beta).
