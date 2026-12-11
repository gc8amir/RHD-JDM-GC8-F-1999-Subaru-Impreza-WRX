#!/usr/bin/env python3
"""Reproduce the offline RomRaider parser/model check; downloads nothing."""

import argparse
import difflib
import hashlib
import json
import os
from pathlib import Path
import subprocess
import zipfile


COMMIT = "275f5ef0e15236b062f9c0732350aedbb00746f4"
HASHES = {
    "RomRaider.jar": "e3f7deec8c24113b5807f68db942db94fb63eeff88146a1872dbe523957b6a75",
    "Settings.java": "569031a1b24ae3926cbdc722c10f9481323d9b1215e52c1cc2ed71cd522ca2ba",
    "Rom.java": "e7756e07b1dcea0735efac369a62fcf623171259981dec28b07e2eedff04a515",
}


def sha(data):
    return hashlib.sha256(data).hexdigest()


def fixture():
    """All numeric values are invented and are not a tune for a vehicle."""
    def row(n, start, step, dec):
        return ", ".join(f"{start+i*step:.{dec}f}" for i in range(n))

    def entry(mid, units, data):
        return {"id": mid, "units": units, "data": data}

    maps = [
        entry("maf_bias", "g/s", ["11.25"]),
        entry("wideband_enable", "", ["0"]),
        entry("learning_enable", "", ["1"]),
        entry("base_spark_rpm_index", "rpm", [row(16, 917, 300, 0)]),
        entry("base_spark_map_index", "g/rev", [row(16, 0.23, 0.13, 2)]),
        entry("base_spark_mt", "°", [row(16, 0.25+r, 0.01, 2) for r in range(16)]),
        entry("learned_spark_mt", "°", [row(16, 0.125+r/10, 0.01, 3) for r in range(16)]),
        entry("wg_rpm_index", "rpm", [row(8, 1217, 400, 0)]),
        entry("wg_tps_index", "%", [row(8, 0, 12.5, 1)]),
        entry("wg_base", "%", [row(8, 10+r, 0.1, 1) for r in range(8)]),
        entry("immo_enable", "", ["1"]),
        entry("independent_unknown", "fixture units", ["13.75, 17.25"]),
    ]
    doc = {
        ".cal_id": "AE481", ".car_id": "subaru_gc8g_wrx", ".rom_id": "1604680405",
        ".version": "fixture-rr-1",
        ".meta": {"Author": "independent synthetic runtime test",
                  "Comments": "INVENTED TEST NUMBERS, NOT FOR A VEHICLE"},
        "maps": maps,
    }
    return json.dumps(doc, ensure_ascii=False, indent=1, sort_keys=True).replace("\n", "\r\n").encode()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--app", type=Path, required=True, help="extracted official RomRaider application directory")
    parser.add_argument("--sources", type=Path, required=True, help="directory containing the pinned Settings.java and Rom.java")
    parser.add_argument("--out", type=Path, required=True, help="new directory outside the repository")
    parser.add_argument("--go", default="go")
    parser.add_argument("--java", default="java", help="Java 21 with jdk.compiler module")
    parser.add_argument("--workspace", type=Path, help="optional private real-source workspace; only loaded and saved without edits")
    args = parser.parse_args()
    app, sources, out = args.app.resolve(), args.sources.resolve(), args.out.resolve()
    checks = Path(__file__).resolve().parent
    repo = checks.parents[3]
    if out == repo or repo in out.parents:
        raise SystemExit("Use an output directory outside the repository.")
    for file in [app / "RomRaider.jar", sources / "Settings.java", sources / "Rom.java"]:
        if sha(file.read_bytes()) != HASHES[file.name]:
            raise SystemExit(f"Pinned official file hash mismatch: {file}")
    out.mkdir(parents=True, exist_ok=False)
    shim = out / "headless_shim"
    shim.mkdir()
    events = []

    def run(name, command, cwd):
        command = [str(x) for x in command]
        result = subprocess.run(command, cwd=cwd, text=True, stdout=subprocess.PIPE,
                                stderr=subprocess.STDOUT, timeout=45)
        events.append({"name": name, "command": command, "cwd": str(cwd),
                       "returncode": result.returncode, "output": result.stdout})
        print(name, "exit", result.returncode)
        print(result.stdout, end="")
        if result.returncode:
            raise RuntimeError(name + " failed")

    patches = {}
    originals = {
        "Settings.java": (
            "    public Settings() {\n        //center window by default",
            "    public Settings() {\n        // Test-only: skip window centering without a display.\n"
            "        if (java.awt.GraphicsEnvironment.isHeadless()) return;\n        //center window by default"),
        "Rom.java": (
            "        ECUEditorManager.getECUEditor().getStatusPanel().setStatus(\n"
            "                String.format(rb.getString(\"CHECKSUMFIXED\"), updatedCs, getTotalAmountOfChecksums()));",
            "        // Test-only: skip the status notification without a display.\n"
            "        if (!java.awt.GraphicsEnvironment.isHeadless()) {\n"
            "        ECUEditorManager.getECUEditor().getStatusPanel().setStatus(\n"
            "                String.format(rb.getString(\"CHECKSUMFIXED\"), updatedCs, getTotalAmountOfChecksums()));\n"
            "        }"),
    }
    for name, (old, replacement) in originals.items():
        original = (sources / name).read_text()
        if original.count(old) != 1:
            raise RuntimeError("Headless guard location mismatch: " + name)
        modified = original.replace(old, replacement)
        (shim / name).write_text(modified)
        patches[name] = "".join(difflib.unified_diff(original.splitlines(True), modified.splitlines(True),
                                                   fromfile="official/"+name, tofile="test-headless/"+name))
    cp = os.pathsep.join(str(x) for x in [shim, app / "RomRaider.jar", app / "lib/common/*", app / "i18n", app])
    run("compile_headless_UI_guards", [args.java, "com.sun.tools.javac.Main", "-cp", cp,
                                      "-d", shim, shim / "Settings.java", shim / "Rom.java"], app)
    original = fixture()
    source, archive = out / "synthetic_source.tune", out / "synthetic_workspace.zip"
    source.write_bytes(original)
    run("export_invented_fixture", [args.go, "run", "./cmd/gc8convert", "export", "-source", source,
                                    "-out", archive], repo)
    work = out / "workspace"
    work.mkdir()
    with zipfile.ZipFile(archive) as z:
        for name in ["workspace.bin", "romraider.xml", "manifest.json"]:
            (work / name).write_bytes(z.read(name))
    java = [args.java, "-Djava.awt.headless=true", "-cp", cp, checks / "RomRaiderConverterProbe.java"]
    edited = out / "romraider_edited.bin"
    run("release_load_edit_save", java + [work / "romraider.xml", work / "workspace.bin", edited], app)
    returned = out / "romraider_returned.tune"
    run("converter_reimport", [args.go, "run", "./cmd/gc8convert", "import", "-workspace", archive,
                               "-edited", edited, "-out", returned], repo)
    if returned.read_bytes() != original.replace(b'"11.25"', b'"12.35"', 1):
        raise AssertionError("Returned tune differs outside the single intended original token")
    review = json.loads(Path(str(returned)+".conversion-review.json").read_text())
    if len(review["changes"]) != 1 or review["changes"][0]["mapID"] != "maf_bias":
        raise AssertionError("Import review does not report the single intended map")
    if args.workspace:
        private = out / "private_workspace"
        private.mkdir()
        with zipfile.ZipFile(args.workspace) as z:
            for name in ["workspace.bin", "romraider.xml", "manifest.json"]:
                (private / name).write_bytes(z.read(name))
        count = json.loads((private / "manifest.json").read_text())["summary"]["editableMaps"]
        run("private_source_read_only", java + [private / "romraider.xml", private / "workspace.bin",
                                               out / "unused.bin", count], app)
    evidence = {"release": "1.2.0-DEC09-2026", "commit": COMMIT, "verified_inputs": HASHES,
                "scope": "Parser/model verification with two headless UI guards; no desktop, EcuFlash, native ROM, hardware, or vendor acceptance test.",
                "patches": patches, "results": events,
                "returned_exactly_one_declared_token": True}
    (out / "evidence.json").write_text(json.dumps(evidence, indent=2)+"\n")
    print("PASS: returned source differs only in the single declared scalar token")
    print("Evidence:", out / "evidence.json")


if __name__ == "__main__":
    main()
