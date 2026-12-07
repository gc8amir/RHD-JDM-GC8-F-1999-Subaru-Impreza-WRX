# Review of the projectLAMBDA downloads (stable and beta)

Both Windows installers of projectLAMBDA Tuner were downloaded from the vendor's site on 2026-12-03 and examined before any work on this program began. This page is the record of that review: what was looked at, what was found, and what such a review cannot tell.

**Result: no signs of malicious content were found in either installer or in either program file.** That is not the same as "proven safe". The limits are listed under [What this review cannot tell](#what-this-review-cannot-tell); the three that matter most:

- Nothing was run. Every statement about behaviour is read from the files, not observed.
- The publisher's signature is self-signed. It shows the files are unchanged since signing; it does not show who signed them.
- One antivirus engine was available. It found nothing. Other engines may judge differently, and the vendor's own downloads page says antivirus programs have flagged its installers in the past and calls those false alarms.

Where it matters, statements below are marked **verified** (read from the file or computed in this review) or **inferred** (follows from documented Windows behaviour or from circumstantial evidence).

## What was reviewed

| | Stable | Beta |
|---|---|---|
| Download | `https://lambdatuning.com/downloads/tuner_setup.msi` | `https://lambdatuning.com/downloads/tuner_beta_setup.msi` |
| Product | projectLAMBDA Tuner 1.6.19.0 | projectLAMBDA Tuner (Beta) 1.7.2.1 |
| Built and signed | 2024-12-26 | 2026-11-30 (two days before this review) |
| Installer size | 32,083,968 bytes | 47,165,440 bytes |
| Installer SHA-256 | `dceec72fd2443326d9caec20705ca3933e9898ea17e61a3f5bb4cd37aaceb579` | `1fe2dc03373a3a4f72250f4754ebd09757cc34e772411c4e12bbf9cd11383d26` |
| `tuner.exe` size | 31,636,256 bytes | 47,006,576 bytes |
| `tuner.exe` SHA-256 | `cf4b1f8c246bf3ba14ba2ad80782b3d64d5853ef0660fe7b5e49ec9e9531dc10` | `2feb9a8d7b82a0d90631302343be05c53e87a1e27726a8c3510442d05bf1d795` |

If you download the installers yourself, compare the SHA-256 of your files with these (`certutil -hashfile tuner_setup.msi SHA256` in a Windows command prompt). A different hash means a different file: possibly just a newer release, but then this review does not cover it.

**There is no 64-bit build.** The request was for the Windows x64 software. The vendor offers one installer per release line, and the program inside is a 32-bit (x86) executable in both (verified from the file headers). It runs on 64-bit Windows; the installer places it in the 32-bit program folder, normally `C:\Program Files (x86)\projectLAMBDA\Tuner` and `...\Tuner Beta` (inferred from the installer's tables).

## How the review was done

Everything was done on a Linux machine, with the files kept in a quarantine folder outside this repository.

**Done**

- Hashes, file type identification, antivirus scan (ClamAV 1.5.4 with current signatures, including its "potentially unwanted" set) of the installers and of every part taken out of them.
- The installer databases were read table by table (msitools 0.103, 7-Zip 23.01) and every stream inside was extracted and identified.
- The signatures were checked with osslsigncode 2.8 and independently with OpenSSL 3.0.13: digests, certificates, timestamps.
- The download's HTTP headers were compared with the build and signing times inside the files.
- The program file is compressed with UPX, a common open-source executable packer. It was decompressed with UPX's own decompression function (UPX 4.2.2) so that its headers, import table, text strings and embedded data could be read. The embedded data files, which the program stores compressed, were decompressed and identified by type.
- A set of byte-pattern rules written for this review (packers, cryptographic constants, injection and anti-analysis markers, URLs) was run over both program files and all embedded data with YARA.
- From the definition data embedded in the program, the facts the program displays for this car's calibration (AE481) were read: map names and categories, which axis belongs to which table and the axis labels, the on-screen help texts, and the names and units of the logger's channels.

**Not done**

- No program code was disassembled or decompiled. The review of the executable rests on its headers, import table, readable strings and embedded data.
- Nothing from the vendor was executed, on Windows or otherwise.
- Memory addresses, storage formats, checksum methods, flash routines, ROM images, adapter firmware and licence handling were not studied and are not used by this program.
- No file from the vendor, and nothing extracted from one, was put into this repository.

**About the licence.** The installers show an End-User License Agreement. In short quotes: the user may not "distribute" the product without consent, may not "modify" it or "integrate any other computer programs with" it, and may not "decompile, disassemble, reverse engineer" it except where "expressly permitted" under "applicable law". This review was shaped by that text: no disassembly, no redistribution. Decompressing the program file and reading its embedded definition data goes further than looking at the installer from outside, and I am not in a position to say where a court would draw the line between inspection for security or interoperability and reverse engineering. Nor can I say whether a separate program that reads and writes `.tune` files counts as "integrating", or whether the agreement reaches the base maps published on the website. Those are legal questions. If you would rather this project did not rely on anything read from inside the program, the affected items are listed in [tune-file-format.md](tune-file-format.md#where-the-facts-come-from) and can be replaced.

## The installers

Both are ordinary single-file packages built with WiX Toolset 3.11.2 (verified).

- **What they install:** one file, `tuner.exe`, and two shortcuts (Start menu and desktop). The install is for all users and needs administrator rights. The last page offers to start the program.
- **What they do not contain:** no drivers, services, registry values, file associations, scheduled tasks, firewall rules or autostart entries. The tables that would hold such things are absent from both packages. The only code besides `tuner.exe` is the standard WiX dialog helper, which carries a valid signature of the WiX project.
- **Hidden data:** none found. Every byte of the container is accounted for by a named stream or by leftover fragments of those streams.
- **Stable and beta side by side:** they are separate products with separate folders and shortcuts. Installing one does not remove the other.
- **Upgrades:** installing a newer package of the same line removes the older version first. Windows will offer to close the program if it is running.

Apart from names, versions and identifiers, the two packages are the same. That fits one build setup producing both; it is not proof of origin.

### Signatures

- All four files (two installers, two programs) carry a signature whose digests match the file contents: the files are unchanged since they were signed (verified with two independent tools).
- The signing certificate is **self-signed**, named "Lambda Tuning". No certificate authority vouches for that name; anyone can create a certificate with it. Windows will therefore report an unknown publisher, and SmartScreen or Smart App Control may warn or block (inferred).
- Stable and beta are signed with **different** keys (certificates valid 2024-05-09 to 2025-05-09 and 2026-05-12 to 2027-05-12). The pattern suggests a new self-signed certificate about once a year. A changed certificate on a future download is therefore not an alarm by itself, and an unchanged one is no guarantee.
- Each signature has a timestamp from DigiCert, a public timestamp service. This is the one third-party fact: the stable files existed in their present form on 2024-12-26 and the beta files on 2026-11-30.
- Build time, signing time and the web server's "last modified" time lie within three minutes of each other for both releases. The files being served look like the ones that were built and signed in one automated run.

The vendor publishes no checksums. Authenticity therefore rests on the HTTPS download from the vendor's own site, plus the content review described here.

## The program file

Verified, for both versions unless noted:

- A native 32-bit Windows program written in C++ with a standard Microsoft toolchain, compressed with UPX 3.96. The compressed file's checksum fields are consistent and decompression reproduces all resources byte for byte, so the packing is the ordinary kind and not a disguise.
- No exported functions and no unusual section layout. The stable build has no thread-start hooks. The beta has one, pointing into the normal code section; newer Microsoft runtimes add such a hook, and it was not examined further.
- Nothing follows the last section of the file except the signature.

**What is inside.** Most of the file is data, which is why it is 31 MB (stable) and 47 MB (beta):

| Embedded data | Stable | Beta |
|---|---|---|
| ECU ROM images (factory software for the supported cars) | 149 | 219 |
| Definition files (cars, maps, logger channels) | 3 | 3 |
| Firmware for the Bluetooth tuner | 2 (revision 7) | 2 (revision 10) |
| ECU software patches | 33 | 48 |
| Flash helper routines for the ECUs | 9 | 11 |
| Trouble code list | 1 | 1 |

Every item decompressed cleanly with a matching checksum. None contains a Windows executable, an archive, a script or a web address.

**Which Windows functions it uses** (from the import table):

- Serial ports and Bluetooth device discovery: expected for a program that talks to the tuner.
- HTTP client functions and sockets: see the next section.
- Registry read and write, file dialogs, clipboard, drawing: ordinary for a desktop program.
- Hash functions, and AES tables in the program's data. Both versions have texts about encrypted tune files (`.tunex`) and about decrypting a full ECU read; the beta also names a routine that encrypts flash data. Those uses would explain the tables. Which code uses them was not traced.
- Starting other programs or opening links through the Windows shell.
- A window-message hook function. Desktop frameworks use it for menus and dialogs; what it is used for here was not established.
- Loading further Windows libraries by name at run time. This is common, and it also means an import list is never the complete picture.
- **Absent:** functions for writing into other processes, creating remote threads, installing services, changing privileges, or the legacy Windows encryption calls typical of ransomware.

**Pattern rules.** The hits were cryptographic constants (matching the hash and AES use above) and a few chance matches of three- and four-byte patterns inside the compressed ROM images. No rule for injection, known protectors or anti-analysis tricks matched program code.

## What the program appears to do on the network and on disk

Read from the program's text and its import table. None of this was observed.

- **Update check.** Each version has the address of a small release feed on `lambdatuning.com` (one for stable, one for beta). The texts describe checking for updates, offering to download a new installer, downloading it in the background and starting it when the program is closed. **Not established:** whether the downloaded installer is checked against a hash or signature before it is started, and whether the check runs by itself at start-up or only from Help → Updates.
- **Other contact.** No other web addresses were found in the program's own text, apart from the vendor's home page in the About box. (The signature block at the end of the file contains DigiCert's addresses, as every timestamped signature does.) Whether licence handling contacts a server was not established; the texts describe pasting a licence code into the program.
- **Files.** Settings are kept in a settings file of the program's own (`tuner_settings.json` or `.xml`). Logs are CSV files named `tuner_log_<date>_<time>.csv`; according to the vendor's guide they go to `Documents\projectLAMBDA\Data Logs`.
- **Your Windows user name.** The program has an emissions liability disclaimer, and a text that records which user accepted it. The import table includes the function that reads the Windows user name. The texts read like a local log line. Whether this is sent anywhere was not established.
- **Third-party wideband support.** For Innovate widebands it looks up and loads Innovate's own library from that product's installation, if present.

## Stable against beta

| | Stable 1.6.19.0 | Beta 1.7.2.1 |
|---|---|---|
| Age at review | about 23 months | 2 days |
| Cars in the definitions | 135 | 206 |
| This car (AE481) | supported | supported |
| Menus and dialogs | | identical to stable |
| Tuner firmware carried | revision 7 | revision 10 |
| Extra maps for this car's ECU | | five: four for acceleration enrichment and a switch for a secondary wastegate output pin |
| Power mode entry delay of this car's ECU | four values, laid over a four-value index map | five values with labels of their own; the four-value map is listed as a table |
| Extra logger channels | | oil temperature and variable-valve-lift channels (for hardware this engine does not have, as far as I can tell), and one with the id `log_iam` |
| Other | | contains a unit-test framework with its command-line options; additional Bluetooth radio queries; texts naming more ECU protocol families |

For this car the commands are the same in both. The difference is in the definitions: the beta lists five maps for this ECU's software that stable does not, and it gives the power mode entry delay five values where stable gives it four. Every other map of this ECU is defined alike in both, apart from three help texts. (The two sets of definitions were compared entry by entry on 2026-12-07, each entry as a whole; what was read out were ids, sizes and counts, no values. The first review had missed the delay table.) A tune for this car saved by the beta will therefore probably hold 188 maps where stable saves 183, and five values in that table (inferred from the definitions; not observed). This program keeps the five maps and that table exactly as they are and reports them; see [safety-and-limits.md](safety-and-limits.md).

Otherwise the beta is newer by two years, supports more cars and carries newer tuner firmware. A unit-test framework left in a release is untidy, not a threat. A two-day-old build has had little time for problems to surface.

## The Bluetooth tuner

This program's Live screen depends on the tuner showing up in Windows as a serial port. What the review found on that:

- **The installers do not touch it** (verified). Neither package contains a driver or anything that could change the Bluetooth pairing or the COM ports. Installing, upgrading or removing projectLAMBDA should leave the pairing and the ports as they are (inferred).
- **The vendor documents third-party use.** Its hardware guide says the device needs no drivers, that pairing creates two serial ports, that "The correct port to use is the 'Outgoing' port" for "SSM software other than projectLAMBDA Tuner", and it lists "Compatible with SSM2 datalogging software through serial port" among the device's features. That statement is the basis for this program's live link. The link itself has not been tried on the device.
- **The firmware update is the risk.** Both versions can update the tuner's firmware and will offer to ("A firmware update is available for this device. The process takes about 2 minutes. Update now?"). The beta carries newer firmware than stable. The vendor's troubleshooting page says: "Older versions may not be able to detect devices with newer firmware." So after an update from the beta, the 2024 stable program may no longer find the device. Whether other SSM2 software still works the same after an update, and whether an update can be undone, is **not known**.
- **One program at a time.** A Bluetooth serial link normally accepts one connection. Close projectLAMBDA before connecting here, and disconnect here before using projectLAMBDA (inferred; not tested on this device).

What follows from that:

1. If the present setup works, decline the firmware update until you have a reason to take it, and ask the vendor first whether serial-port access for other SSM2 software is unaffected and whether the stable program will still detect the device.
2. Do not remove the device from Windows' Bluetooth settings and do not delete its 'Outgoing' port.
3. Install the beta beside stable, not instead of it.
4. Never start an installer, an update or this program's live link while projectLAMBDA is reading, writing or updating anything.

## What this review cannot tell

1. **Who built the files.** A self-signed certificate cannot answer that. A certificate from a public authority, or checksums published by the vendor through a second channel, would.
2. **What the program does when it runs.** A program can load libraries and assemble addresses at run time in ways a reading of its tables and texts does not show. Observing it in a disposable Windows machine with network monitoring would answer this; that was not possible here.
3. **How the update function verifies what it downloads.**
4. **What other antivirus engines say.** No multi-engine service was reachable.
5. **Whether the embedded tuner firmware and ECU routines do what their names say.** They were identified by type, not analysed.
6. **Whether a firmware update of the tuner keeps third-party serial access.**
7. **The exact Windows prompts** (UAC, SmartScreen, Smart App Control) on your machine.
8. **The reach of the licence agreement.**

## Handling advice

- Keep both installers, with the hashes above, somewhere outside this repository. Within one release line an older installer will not install over a newer one, so the archived file is your way back to a version known to work with your tuner.
- Download only from the vendor's site over HTTPS, and compare the hash before installing a copy from anywhere else.
- Expect the "unknown publisher" prompt. Treat it as a reminder to check the hash.
- Prefer stable for flashing unless you need something only the beta has. For this car that would be the five extra maps (acceleration enrichment, secondary wastegate output).
- Do not let an update start while the program is connected to the car.

## Tools

ClamAV 1.5.4, msitools 0.103, 7-Zip 23.01, osslsigncode 2.8, OpenSSL 3.0.13, UPX 4.2.2 (decompression only), YARA 4.5.0 with rules written for this review, GNU binutils 2.42 for reading headers, and small read-only Python scripts. Python that read vendor files ran in isolated mode with paths passed as arguments.
