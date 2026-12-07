package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// View rows shows what a line of the file before a row says of the ports
// of a lost link, above that row and without a row number of its own; the
// rows keep their numbers. A page that says nothing of ports shows rows
// only. (Needs node; skipped without it.)
func TestViewRowsShowsTheLineOnThePortsAboveItsRow(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	view, err := filepath.Abs(filepath.Join("web", "js", "recording-rows.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "rows_ports_check.mjs")
	if err := os.WriteFile(script, []byte(pageRowsPortsCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, view).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pageRowsPortsCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const src = readFileSync(process.argv[2], 'utf8');
const el = (tag, attrs, ...kids) => ({
  tag, attrs: attrs || {}, kids: kids.flat(Infinity).filter((k) => k !== null && k !== undefined),
  append(...x) { this.kids.push(...x.flat(Infinity)); },
  replaceChildren(...x) { this.kids = x.flat(Infinity); },
  setAttribute(k, v) { this.attrs[k] = v; },
  removeAttribute(k) { delete this.attrs[k]; },
  remove() { this.removed = true; },
});
const nodes = (n) => (n && typeof n === 'object' ? [n, ...(n.kids || []).flatMap(nodes)] : []);
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

const headers = ['Time (s)', 'Engine speed (rpm)', 'Scan missed before this row', 'Link lost before this row'];
const pages = [];
const mocks = {
  './api.js': { get: async () => pages.shift() },
  './util.js': { h: el },
};
const mod = new vm.SourceTextModule(src, { identifier: 'recording-rows.js' });
await mod.link(async (spec) => {
  const obj = mocks[spec];
  if (!obj) throw new Error('unmocked import ' + spec);
  const keys = Object.keys(obj);
  return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
});
await mod.evaluate();

// open shows one page and returns the rows of its table.
async function open(page) {
  pages.push(page);
  const button = mod.namespace.viewRowsButton('live_20261207-220000.csv', new AbortController().signal);
  const shown = [];
  button.closest = () => ({ after: (r) => shown.push(r) });
  await button.attrs.on.click();
  await tick();
  const body = nodes(shown[0]).find((n) => n.tag === 'tbody');
  if (!body) throw new Error('no table');
  return body.kids;
}

const note = 'The file says here: the link was lost on COM7 and came back on COM15.';
const later = 'The file says here: the link was lost on COM15 and came back on COM19.';
const trs = await open({ headers, first: 49, hasMore: false,
  rows: [['10.000', '1000', '0', '0'], ['12.500', '2000', '0', '1'], ['13.000', '2000', '0', '0'], ['15.000', '3000', '0', '1']],
  ports: [{ row: 50, lostOn: 'COM7', backOn: 'COM15' }, { row: 52, lostOn: 'COM15', backOn: 'COM19' }] });
const what = trs.map((tr) => {
  const th = tr.kids.find((k) => k.tag === 'th');
  if (th) return th.attrs.text;
  const td = tr.kids.length === 1 ? tr.kids[0] : null;
  return td && td.tag === 'td' ? 'note:' + td.attrs.text + ':' + td.attrs.colSpan : '?';
});
check(JSON.stringify(what) === JSON.stringify([49, 'note:' + note + ':5', 50, 51, 'note:' + later + ':5', 52]), 'rows and notes: ' + JSON.stringify(what));

const plain = await open({ headers, first: 1, hasMore: false, rows: [['0.000', '1000', '0', '0'], ['1.000', '1000', '0', '0']] });
check(plain.length === 2 && plain.every((tr) => tr.kids[0].tag === 'th'), 'a page without ports: ' + plain.length + ' rows');

if (bad) process.exit(1);
`
