# gc8tune

A tuning workbench for one engine: the EJ207 of a 1999 JDM Impreza WRX (GC8) with the stock ECU, calibration **AE481**, tuned with projectLAMBDA.

It opens the `.tune` files projectLAMBDA saves and the logs it records, suggests changes from those logs, shows the tune in the car, the draft and a base or stock map on top of each other, and writes the draft as a new `.tune` file that you then load and flash with projectLAMBDA.

![The map editor with the draft, the current tune and the reference overlaid](docs/img/maps-overlay.png)

## What it does

- **Maps.** Every table and switch of an AE481 tune, with plain descriptions, axis labels and units. Editing is by typing, set / add / multiply / divide / percent, one step up or down, interpolation, smoothing, copy and paste. Each edit can be undone.
- **Three layers.** The *current* tune (what is in the car), the *draft* (current plus your changes) and an optional *reference* (the base map you started from, or the stock map). Tables, charts and difference views show all three, so a change can be judged before anything is written.
- **Logs.** Opens CSV data logs, recognises the channel names the projectLAMBDA logger uses, and shows the drive together with what each of the three tunes would have looked up along it. Any channel of the logs can be laid over a map: the mean, lowest or highest reading on each cell.
- **Auto-tune.** Four analyses that work from logs: MAF sensor calibration from fuel trims, ignition timing from knock events, wastegate duty from the boost control's corrections, and a fuelling check. Each shows its evidence cell by cell; nothing enters the draft until you accept it.
- **Review & write.** Lists every changed cell, runs checks on the draft, shows the effect along a logged drive, then writes a new file and reads it back to prove that exactly the intended cells differ. A change report is saved beside each draft.
- **Converter.** Exports an AE481 Lambda tune as a synthetic editor workspace with RomRaider and EcuFlash XML definitions. Previews edits to that workspace, runs static map checks, and returns just those edits to a new Lambda tune. The workspace binary is not an ECU ROM and must never be flashed. [Converter guide](docs/converter.md).
- **Live.** Reads live values and trouble codes from the ECU through the projectLAMBDA Bluetooth tuner's serial port, shows where the engine is on the open map, and records a log.

The converter is a **work in progress awaiting Codex/Claude review and desktop
acceptance checks**. Its completed evidence and remaining tasks are recorded
in the [converter handoff](docs/converter-handoff.md).

## What it does not do

- **It never writes to the ECU.** Reading, flashing and verifying the ECU, live tuning, test writes, recovery, clearing trouble codes, the licence, the adapter's settings and firmware all stay in projectLAMBDA. The live link has no code for anything but "identify" and "read these addresses".
- **It does not convert arbitrary native ROMs.** The Converter creates an editor-only workspace from a Lambda file and returns edits to that same source format. Native AE481 ROM conversion requires a complete ROM and validated native mappings; the generated XML addresses refer only to the synthetic workspace.
- **It handles AE481 only.** A tune file for any other calibration is refused when you try to open it. A file of this calibration that names another ROM id or car id than the ones the program was made for is opened for looking only: it takes no edit, no analysis is run on it and no draft is written from it.
- **It does not make a tune safe.** The checks catch what can be caught from the file and the logs. Knock, fuelling and boost on the real engine remain yours to watch. Read [docs/safety-and-limits.md](docs/safety-and-limits.md) before flashing a draft.

[docs/capabilities.md](docs/capabilities.md) compares the program feature by feature with projectLAMBDA and says why each omitted feature was left out.

## Quick start

1. Build the program (below) or use a build you made earlier, and start it. A console window stays open and your browser shows the page. The page is served only to this computer.
2. Choose **Try it with demonstration data** on the Start screen to look around. The demonstration tune is made up and can never be written as a file.
3. For real work: save the tune that is in the car from projectLAMBDA, record a drive with projectLAMBDA's logger, then open both on the Start screen. Open the base or stock map as the reference.
4. Run the analyses under **Auto-tune**, accept what you agree with, and look at the result under **Maps** and **Review & write**.
5. Write the draft, open it in projectLAMBDA, follow the checklist the program shows, and flash from there.

The full walk-through with pictures is in [docs/user-guide.md](docs/user-guide.md).

## Building

Go 1.25 or newer. There is no other toolchain: the page is plain JavaScript embedded in the executable.

```sh
cd gc8tune

# for the machine you are on
go build ./cmd/gc8tune

# Windows x64, from any system
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o gc8tune.exe ./cmd/gc8tune

# Windows ARM64, including Surface Pro X
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o gc8tune-arm64.exe ./cmd/gc8tune

# Standalone file converter (no server or hardware connection)
go build -o gc8convert ./cmd/gc8convert
```

The executable is not code-signed, so Windows may show a SmartScreen warning the first time it is started.

Tests: `go test ./...`

## Options

| Flag | Default | Meaning |
|---|---|---|
| `-data <folder>` | `Documents/gc8tune` | Where drafts (`drafts/`) and recorded logs (`logs/`) are saved |
| `-logs <folder>` | `Documents/projectLAMBDA/Data Logs` | Folder offered for watching new projectLAMBDA logs; it can be changed on the Start screen |
| `-addr <host:port>` | `127.0.0.1:0` | Address to listen on. Only loopback addresses are accepted; port 0 picks a free port |
| `-no-browser` | off | Print the address instead of opening the browser |
| `-token <text>` | random | Access token for the page |
| `-web <folder>` | built-in page | Serve the page from a folder, for working on the page itself |
| `-version` | | Print the version and exit |

If your Documents folder is somewhere else (for example redirected to a cloud drive), pass `-data` and `-logs` explicitly.

## Where things are saved

- Drafts: `<data>/drafts/<name>.tune`, each with `<name>.changes.md` beside it. A draft never replaces a file; an existing name is refused.
- A draft is written and checked as `<name>.tune.part` and gets its name only when the read-back check has passed. A file that fails the check is set aside as `<name>.tune.REJECTED` (`-2`, `-3` and so on when that name is taken); it never has a name that ends in `.tune`.
- Live recordings: `<data>/logs/live_<date>-<time>.csv`. (A recording of the simulated car is not saved.)
- The tune and logs you open are read and never modified.
- Converter workspaces and returned-tune ZIPs are browser downloads. They do not change the current tune, draft or reference. The standalone converter creates new files at the paths you specify and refuses existing names; see the [converter guide](docs/converter.md#command-line-use).

## Privacy and network

The program listens on the loopback address only and makes no connections to the internet. The page loads nothing from outside. Requests are accepted only from the page itself, with the access token. The one outside link is the serial port you choose on the Live screen.

## Documentation

| | |
|---|---|
| [docs/user-guide.md](docs/user-guide.md) | Every screen, with pictures |
| [docs/safety-and-limits.md](docs/safety-and-limits.md) | What is checked mechanically, what is assumed, what is untested, and what to do before flashing |
| [docs/capabilities.md](docs/capabilities.md) | projectLAMBDA's features against this program's |
| [docs/vendor-software-scan.md](docs/vendor-software-scan.md) | The security review of the projectLAMBDA stable and beta downloads |
| [docs/tune-file-format.md](docs/tune-file-format.md) | How this program reads and writes `.tune` files |
| [docs/converter.md](docs/converter.md) | External-editor round trip, command-line use, and limits of synthetic workspaces |

## Source layout

```
cmd/gc8tune        start-up, flags, opening the browser
cmd/gc8convert     standalone editor-workspace converter
internal/convert   bounded workspace packages, external XML, reviewed .tune reconstruction
internal/tune      .tune files: exact reading, cell edits, writing, comparing
internal/jsonx     JSON that writes back byte for byte
internal/defs      what each AE481 map is: name, axes, units, limits, value steps
internal/model     what the ECU looks up from a tune at an operating point
internal/grid      table lookup and binning
internal/logdata   CSV logs: channel names, units, time
internal/autotune  the four analyses, the draft checks, projections along a log
internal/ssm       read-only SSM2 link, parameters, trouble codes, simulated ECU
internal/sim       the demonstration tune and simulated drives
internal/server    local web server, session, drafts, the page (web/)
```

## Material from the vendor

No projectLAMBDA program files, base maps or values taken from them are in this repository: the vendor's licence does not allow redistributing them. The demonstration tune is synthetic. Map ids, sizes and units come from the `.tune` files themselves; descriptions are written in this project's own words. Two things follow what projectLAMBDA shows on screen for this calibration and were read from the definition data inside the program during the review: which axis belongs to which table (with the breakpoints of axes that are not stored in the tune file), and the names of its logger's channels. [docs/tune-file-format.md](docs/tune-file-format.md#where-the-facts-come-from) lists every source and says how to do without those two; [docs/vendor-software-scan.md](docs/vendor-software-scan.md) describes the review.
