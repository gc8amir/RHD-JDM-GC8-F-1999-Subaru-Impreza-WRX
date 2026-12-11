# How this program reads and writes `.tune` files

These are working notes on the tune file format as this program handles it. They describe the two base maps the vendor publishes for this car (saved by projectLAMBDA 1.6.13.2) and what the code in `internal/tune` and `internal/jsonx` does with such files. They are not a specification from the vendor, and no values from the vendor's files appear here.

One thing to know first: the vendor's online guide describes tune files as XML. The published base maps are **JSON**, and JSON is the only form this program reads. A file in another form is refused when you try to open it.

The reader was checked against 28 base maps from the vendor's site: the two for this car and 26 for other cars, saved by projectLAMBDA 1.6.13.2, 1.6.19.0 (the current stable), 1.6.28.0 and 1.6.29.0. All 28 are JSON in the layout described below, and this program writes each of them back byte for byte. What the current beta, 1.7.2.1, writes was not observed, because the program was not run. If you use the beta, the first tune you save from it will show whether it opens here.

## Structure

A tune is one JSON object with six members:

```
{
 ".cal_id": "AE481",
 ".car_id": "...",
 ".meta": {
  "Author": "...",
  "Comments": "..."
 },
 ".rom_id": "...",
 ".version": "...",
 "maps": [
  {
   "data": [
    "0.0, 1.5, 3.0",
    "0.5, 2.0, 3.5"
   ],
   "id": "example_map",
   "units": "°"
  }
 ]
}
```

(The map shown is made up.)

| Member | Meaning |
|---|---|
| `.cal_id` | The ECU calibration the tune is for. This program accepts `AE481` only |
| `.car_id` | The vendor's name for the car definition |
| `.rom_id` | Identifies the ECU software the calibration belongs to |
| `.version` | The projectLAMBDA version that saved the file |
| `.meta` | Free-text description fields. `Author` and `Comments` in the published files; other files may have more |
| `maps` | The tables and single values, each with an `id`, its `units` and its `data` |

## Maps and values

- `data` is a list of rows. **Each row is one text string** holding the values of that row, separated by a comma and one space. A single value is a map with one row and one value.
- Values are written as plain decimals in engineering units (degrees, kPa, λ, % and so on), with a **fixed number of decimals** per map.
- All rows of a map have the same number of values.
- Two cells in each of the published files hold the text `inf` in place of a number.
- Axis breakpoints that can be changed are maps of their own: one-row maps, nineteen of them with ids ending in `_index` in the published files, and two more that hold the engine speed and load boundaries of the fine knock learning. This program treats all twenty-one as axes: locked unless expert mode is on, and kept in order. One of the nineteen, `pe_delay_index`, holds the boundaries of the bands of the power-mode entry delay rather than the breakpoints of a table; the stable vendor program reads it as the index of that map, and it is kept in order the same way. Other axes are not in the file at all: the engine-speed scale of many tables, for example, is fixed and exists only in the program's description of the ECU.
- The file holds no memory addresses, no checksums and no ECU software. Turning the values into what the ECU stores is entirely projectLAMBDA's job.

## Layout

The published files follow one fixed layout: every member and every list element on its own line, one space of indentation per level, `": "` between a name and its value, members in ascending order of their names, maps in ascending order of their ids, UTF-8 text without a byte-order mark, Windows line ends, and no line end after the closing brace.

This program does not depend on those details being exactly so. It detects indentation and line ends from the file it opens. What it insists on is stricter and simpler: **the file must come out byte for byte the same when it is written back unchanged.** That is tested when a file is opened. A file that fails is refused, because the program would not be able to change one value without disturbing something else.

## What is refused or locked

On opening:

- text that is not valid JSON, has a member name twice in one object, or is not valid UTF-8;
- a file that does not reproduce exactly (see above);
- no `maps` list, a map without an id, the same map id twice, a map without rows, a row that is not text, rows of different length;
- a calibration other than AE481.

Locked for editing:

- a cell that holds `inf`: it is kept as it is, the other cells of that map can still be edited;
- a whole map, if any cell holds text that is neither a plain decimal nor `inf`, or if its units are not text;
- maps this program has no description for, and axis breakpoints, unless expert mode is on.

## How an edit is written

- Only the text of the edited cell changes. Everything else in the file, including the other cells of the same row, is kept as it was read.
- The new value is written with the number of decimals the cell had. `-0.0` is written as `0.0`.
- The number of rows and values never changes. Maps are never added, removed or reordered.
- Of the description fields only `Comments` can be replaced, and only when you ask for it on the Review screen. Fields are never added. `.version` is left as it was, so a draft still names the projectLAMBDA version that saved the original.

## How a draft is verified

A draft is first written under a working name, `<name>.tune.part`. That file is read back from disk and compared with the current tune:

1. The bytes on disk equal the bytes that were built.
2. Exactly the cells in the change list differ, and each holds the intended text.
3. The same maps are present in the same order, with the same sizes and units.
4. `.cal_id`, `.car_id`, `.rom_id` and `.version` are unchanged.
5. The `.meta` members are the same, with the same contents apart from `Comments` if you replaced it.

Only when all of these hold does the file get the name `<name>.tune`, and it never replaces a file to get it. If one of them fails, also when the file cannot be read back at all, the file is set aside as `<name>.tune.REJECTED` (with `-2`, `-3` and so on when that name is taken); it is removed only if it cannot be given that name. No file that failed a check, or that was not checked, is left under a name that ends in `.tune`.

What this cannot show is how projectLAMBDA reads the file. Its message texts indicate that a map it cannot read is replaced by factory values and that an invalid cell is reported. That is why the checklist after writing asks you to read projectLAMBDA's log window, and why the **round-trip check** exists: save the draft again from projectLAMBDA and open that file here; every cell that comes back different was rounded, limited or replaced.

One thing to expect in a round trip: in the published base maps the comment lines end in runs of carriage returns of varying length, which suggests projectLAMBDA changes line ends in the comment when it saves. A difference in the comment text alone does not affect the engine.

## Where the facts come from

The [editor-workspace converter](converter.md) uses this same preserving
parser and serializer. It assigns synthetic offsets and stores engineering
values as float32 solely for external editing; these are not AE481 native
addresses or encodings. Returning an unchanged workspace reproduces the
original bytes, and returning an edit changes only the reviewed numeric
tokens. The workspace's definitions and manifest are validated against an
independent reconstruction from its embedded source before edits are used.

| What | Source |
|---|---|
| Structure, layout, map ids, sizes, units, decimals | The two published base maps for this car, read as text. The layout was checked against 26 published base maps for other cars as well |
| The steps in which the ECU appears to store each map's values | Worked out from the values in those two files. An inference, used for rounding only where the pattern is firm |
| Which axis belongs to which table; the labels and breakpoints of axes that are not stored in the file | What projectLAMBDA shows on screen for this calibration. Because the program was not run, these were read from the definition data embedded in it during the [review](vendor-software-scan.md#how-the-review-was-done) |
| What each map does | My own descriptions, written from the ids, units and shapes and from general knowledge of this ECU family. projectLAMBDA's on-screen help texts were read to check that understanding; none of their wording is reproduced |
| Channel names of the vendor's logger | The same definition data, used so that the log importer recognises them |
| Live data addresses and scaling, trouble code layout | The open-source projects RomRaider and FreeSSM |
| What projectLAMBDA does with a file it cannot read | Its message texts and the vendor's online guide |

**Not used and not looked at:** memory addresses of maps, storage formats and conversion formulas, checksums, flash routines, ROM images, tuner firmware, licence handling.

**If you want less reliance on the vendor program:** the items in the third and fifth rows are the only ones taken from inside it. The axis breakpoints could be replaced by plain position numbers (tables would then show "column 1, 2, 3" where they now show engine speeds for the fixed axes), and the logger channel names could be limited to those found in public sources. The analyses need the real axis values, so they would lose the tables with fixed axes until you supplied the breakpoints yourself. Say so if you prefer that.

## The car id

The vendor's definition for this calibration is named for the "G" revision of the GC8 (`subaru_gc8g_wrx` is the car id in the published base maps), while this car is an "F" (GC8F48D). The comment in the published base map says it is for revisions F and G. This program checks the calibration id, which is what identifies the ECU software, and refuses a file for another one. It accepts either spelling of the car id without comment. A file of this calibration with any other car id, or with another ROM id than the one in the published base maps (`1604680405`), is opened for looking only: it can be compared, and it takes no edit, no analysis and no draft (see "Reading a tune" in [safety-and-limits.md](safety-and-limits.md)).
