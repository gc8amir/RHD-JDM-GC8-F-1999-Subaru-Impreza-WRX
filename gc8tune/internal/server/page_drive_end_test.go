package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Saved recordings says in a column of its own how each recording ended,
// and Drive details says it in full: what ended it, what the link ended
// with, how many readings failed after the last row and the write that
// failed. A file that does not say is "Not known"; one whose end cannot
// be read says so, apart from one that does not say. (Needs node; skipped
// without it.)
func TestSavedRecordingsSaysHowEachRecordingEnded(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	dir, err := filepath.Abs(filepath.Join("web", "js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "drive_end_check.mjs")
	if err := os.WriteFile(script, []byte(pageDriveEndCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, dir).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pageDriveEndCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

const dir = process.argv[2];
let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

// A small stand-in for the document, as much of it as the two modules use.
function el(tag, attrs, ...kids) {
  const e = {
    tag, attrs: {}, kids: [], text: '', listeners: {},
    append(...x) { this.kids.push(...x.flat(Infinity)); },
    replaceChildren(...x) { this.kids = x.flat(Infinity); this.text = ''; },
    setAttribute(k, v) { this.attrs[k] = v; },
    get firstElementChild() { return this.kids.find((k) => k && typeof k === 'object') || null; },
    get textContent() { return this.text + this.kids.map((k) => (typeof k === 'object' ? k.textContent : String(k))).join(''); },
    set textContent(v) { this.kids = []; this.text = String(v); },
  };
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k === 'text') e.textContent = v;
    else if (k === 'on') e.listeners = v;
    else if (k === 'class') e.className = v;
    else if (typeof v !== 'string') e[k] = v;
    else e.attrs[k] = v;
  }
  add(e, kids);
  return e;
}
function add(e, kids) {
  for (const k of kids.flat(Infinity)) if (k !== null && k !== undefined && k !== false) e.kids.push(k);
  return e;
}
const clear = (e) => { e.kids = []; e.text = ''; return e; };
const nodes = (n) => (n && typeof n === 'object' ? [n, ...(n.kids || []).flatMap(nodes)] : []);
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

const answers = new Map();
const asked = [];
const util = { h: el, add, clear, fmtBytes: (n) => n + ' B' };
const mocks = {
  './api.js': {
    get: async (path) => {
      asked.push(path);
      if (!answers.has(path)) throw new Error('unexpected request ' + path);
      return answers.get(path);
    },
    recordingDownloadURL: (name) => '/download/' + name,
  },
  './checksum.js': { compareSHA256: () => '' },
  './util.js': util,
  './recording-rows.js': { viewRowsButton: () => el('button', { text: 'View rows' }) },
};
const modules = {};
async function load(name) {
  if (modules[name]) return modules[name];
  const mod = new vm.SourceTextModule(readFileSync(join(dir, name), 'utf8'), { identifier: name });
  modules[name] = mod;
  await mod.link(async (spec) => {
    if (spec === './drive-details.js') return load('drive-details.js');
    const obj = mocks[spec];
    if (!obj) throw new Error('unmocked import ' + spec);
    const keys = Object.keys(obj);
    return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
  });
  return mod;
}
const history = await load('recording-history.js');
await history.evaluate();

const link = 'The serial port COM5 failed: the device is not ready. The link has ended.';
const files = [
  { name: 'live_a.csv', modified: '2026-12-08T01:00:00Z', bytes: 10,
    ended: { reason: 'link', detail: link, failedAfterLastRow: 3 } },
  { name: 'live_b-interrupted.csv', modified: '2026-12-08T01:00:00Z', bytes: 10,
    ended: { reason: 'stop', failedAfterLastRow: 1, fault: 'made-up fault: the disk is full' } },
  { name: 'live_c.csv', modified: '2026-12-08T01:00:00Z', bytes: 10 },
  { name: 'live_d.csv', modified: '2026-12-08T01:00:00Z', bytes: 10, endError: 'unknown reason "stopped"' },
  { name: 'live_e.csv', modified: '2026-12-08T01:00:00Z', bytes: 10,
    ended: { reason: 'given-up', detail: 'The link was lost on COM5 and did not come back.', failedAfterLastRow: 0 } },
  { name: 'live_f.csv', modified: '2026-12-08T01:00:00Z', bytes: 10, ended: { reason: 'close', failedAfterLastRow: 0 } },
  { name: 'live_g.csv', modified: '2026-12-08T01:00:00Z', bytes: 10, ended: { reason: 'connect', failedAfterLastRow: 2 } },
];
answers.set('/api/live/history', { recordings: files });
const shown = history.namespace.recordingHistory();
await tick();

const heads = nodes(shown.panel).filter((n) => n.tag === 'th').map((n) => n.textContent);
check(JSON.stringify(heads) === JSON.stringify(['Recording', 'Modified', 'Size', 'Ended', 'Actions']), 'columns: ' + JSON.stringify(heads));
const rows = nodes(shown.panel).filter((n) => n.tag === 'tr' && n.kids.every((k) => k.tag === 'td'));
const ended = rows.map((tr) => tr.kids[3].textContent);
const want = [
  'Link ended; 3 readings failed after the last row',
  'Stop recording; 1 reading failed after the last row; the file took no rows after a write to it failed',
  'Not known',
  'Not known: the end of the file cannot be read',
  'Lost link not back',
  'Program closed',
  'New connection; 2 readings failed after the last row',
];
check(JSON.stringify(ended) === JSON.stringify(want), 'Ended column: ' + JSON.stringify(ended));

const details = { romId: '1604680405', ssmId: 'A2 10 0F', selection: 'standard', requested: ['P8'], recorded: ['P8'] };
// open clicks Drive details of row i and returns what the panel shows.
async function open(i, answer) {
  answers.set('/api/live/history/details?' + new URLSearchParams({ name: files[i].name }), answer);
  const button = nodes(rows[i]).find((n) => n.tag === 'button' && n.textContent === 'Drive details');
  await button.listeners.click();
  await tick();
  const panel = rows[i].kids[4].kids[1];
  check(panel.hidden === false, 'row ' + i + ': the panel stays hidden');
  return panel;
}
const pairs = (panel) => {
  const dl = panel.kids[1];
  if (!dl || dl.tag !== 'dl') return null;
  const out = {};
  let key = null;
  for (const k of dl.kids) {
    if (k.tag === 'dt') key = k.textContent;
    else if (k.tag === 'dd') out[key] = k.textContent;
  }
  return out;
};

let panel = await open(0, { details, ended: files[0].ended });
check(panel.kids.length === 2 && panel.kids[0].tag === 'dl', 'row 0: the drive details are not shown first');
let got = pairs(panel);
check(got && got['Ended'] === 'The link ended by itself.', 'row 0 Ended: ' + JSON.stringify(got));
check(got && got['What the link ended with'] === link, 'row 0 detail: ' + JSON.stringify(got));
check(got && got['Readings that failed after the last row'] === '3', 'row 0 count: ' + JSON.stringify(got));
check(got && !('The file took no rows after' in got), 'row 0 names a failed write: ' + JSON.stringify(got));

panel = await open(1, { details, ended: files[1].ended });
got = pairs(panel);
check(got && got['Ended'] === 'Stop recording was chosen.', 'row 1 Ended: ' + JSON.stringify(got));
check(got && !('What the link ended with' in got), 'row 1 names a link message: ' + JSON.stringify(got));
check(got && got['Readings that failed after the last row'] === '1', 'row 1 count: ' + JSON.stringify(got));
check(got && got['The file took no rows after'] === 'made-up fault: the disk is full', 'row 1 fault: ' + JSON.stringify(got));

panel = await open(2, { details, ended: null });
const unknown = panel.kids[1];
check(unknown && unknown.tag === 'p' && unknown.textContent.startsWith('Why this recording ended is not known: its file does not say.') &&
  unknown.textContent.includes('-recovered'), 'row 2: ' + (unknown && unknown.textContent));

panel = await open(3, { details, ended: null, endError: 'unknown reason "stopped"' });
const unread = panel.kids[1];
check(unread && unread.tag === 'p' &&
  unread.textContent === 'Why this recording ended could not be read from the end of its file: unknown reason "stopped"',
  'row 3: ' + (unread && unread.textContent));

panel = await open(4, { details, ended: files[4].ended });
got = pairs(panel);
check(got && got['Ended'] === 'The link was lost and did not come back in time.' &&
  got['What the link ended with'] === files[4].ended.detail && got['Readings that failed after the last row'] === '0',
  'row 4: ' + JSON.stringify(got));

panel = await open(6, { details, ended: files[6].ended });
got = pairs(panel);
check(got && got['Ended'] === 'A new connection ended the link the recording was made on (Connect, or a choice of the values to read).' &&
  !('What the link ended with' in got) && got['Readings that failed after the last row'] === '2', 'row 6: ' + JSON.stringify(got));

process.exit(bad ? 1 : 0);
`
