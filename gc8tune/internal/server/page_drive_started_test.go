package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Drive details shows when a recording started, first, by the clock of the
// computer that made it and with that clock's offset from UTC (line 19h of
// WORKLOG.md): the file name has the local time without the zone. A
// recording made before the start was kept shows no such line. The values
// of the standard set the ECU did not offer are listed under Requested but
// unavailable. (Needs node; skipped without it.)
func TestDriveDetailsShowWhenTheRecordingStarted(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir, err := filepath.Abs(filepath.Join("web", "js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "drive_started_check.mjs")
	if err := os.WriteFile(script, []byte(pageDriveStartedCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, dir).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pageDriveStartedCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const dir = process.argv[2];
let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

// A small stand-in for the document, as much of it as the module uses.
function el(tag, attrs, ...kids) {
  const e = {
    tag, attrs: {}, kids: [], text: '',
    get textContent() { return this.text + this.kids.map((k) => (typeof k === 'object' ? k.textContent : String(k))).join(''); },
  };
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k === 'text') e.text = String(v);
    else e.attrs[k] = v;
  }
  for (const k of kids.flat(Infinity)) if (k !== null && k !== undefined && k !== false) e.kids.push(k);
  return e;
}
const mocks = { './util.js': { h: el } };
const mod = new vm.SourceTextModule(readFileSync(join(dir, 'drive-details.js'), 'utf8'), { identifier: 'drive-details.js' });
await mod.link(async (spec) => {
  const obj = mocks[spec];
  if (!obj) throw new Error('unmocked import ' + spec);
  const keys = Object.keys(obj);
  return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
});
await mod.evaluate();
const { driveDetailsView, startedText } = mod.namespace;

// rows gives the pairs of a Drive details list in their order.
const rows = (dl) => {
  const out = [];
  let key = null;
  for (const k of dl.kids) {
    if (k.tag === 'dt') key = k.textContent;
    else if (k.tag === 'dd') out.push([key, k.textContent]);
  }
  return out;
};

const base = { romId: '1604680405', ssmId: 'A2 10 0F', selection: 'explicit', requested: ['rpm'], recorded: ['rpm'] };
for (const [at, want] of [
  ['2026-12-08T07:34:56.123-05:00', '2026-12-08 07:34:56.123 (UTC-05:00)'],
  ['2026-12-08T21:34:56.000+09:00', '2026-12-08 21:34:56.000 (UTC+09:00)'],
  ['2026-12-08T12:34:56.999Z', '2026-12-08 12:34:56.999 (UTC)'],
  ['2026-12-08t12:34:56z', '2026-12-08 12:34:56 (UTC)'],
  ['2026-12-08T12:34:56+00:00', '2026-12-08 12:34:56 (UTC+00:00)'],
]) {
  const got = rows(driveDetailsView({ ...base, startedAt: at }));
  check(got.length && got[0][0] === 'Started (computer clock)' && got[0][1] === want,
    at + ': the first line is ' + JSON.stringify(got[0]) + ', want Started (computer clock) ' + want);
  const times = got.filter(([k]) => k === 'Started (computer clock)').length;
  check(times === 1, at + ': Started shown ' + times + ' times');
}
// A start the page cannot take apart is shown as the file has it.
for (const at of ['2026-12-08T12:34:56,5Z', 'yesterday', '2026-12-08T12:34Z', '2026-12-08T12:34:56Z+01:00']) {
  check(startedText(at) === at, at + ': shown as ' + JSON.stringify(startedText(at)));
}

// A recording made before the start was kept has no such line.
const old = rows(driveDetailsView(base));
check(!old.some(([k]) => k === 'Started (computer clock)'), 'a recording without a start shows ' + JSON.stringify(old));
check(old.length && old[0][0] === 'ECU firmware ID', 'a recording without a start begins with ' + JSON.stringify(old[0]));

// The standard set asked for whole, and read in part.
const standard = rows(driveDetailsView({ ...base, selection: 'standard', startedAt: '2026-12-08T07:34:56.123-05:00',
  requested: ['rpm', 'maf', 'ect'], recorded: ['rpm'] }));
const get = (name) => (standard.find(([k]) => k === name) || [])[1];
check(get('Selection') === 'Standard channels', 'standard: selection ' + JSON.stringify(get('Selection')));
check(get('Requested parameters') === 'rpm, maf, ect', 'standard: requested ' + JSON.stringify(get('Requested parameters')));
check(get('Recorded parameters') === 'rpm', 'standard: recorded ' + JSON.stringify(get('Recorded parameters')));
check(get('Requested but unavailable') === 'maf, ect', 'standard: unavailable ' + JSON.stringify(get('Requested but unavailable')));

process.exit(bad ? 1 : 0);
`
