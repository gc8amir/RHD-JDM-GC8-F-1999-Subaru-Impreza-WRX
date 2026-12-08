package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Line 19g of WORKLOG.md: the small charts on Live leave a break before a
// sample marked as following a stretch without readings (gap), so that the
// readings on either side are not joined; a chart keeps 240 places, a break
// taking one. (Needs node; skipped without it.)
func TestTheLiveChartsLeaveABreakWhereReadingsWereMissed(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	view, err := filepath.Abs(filepath.Join("web", "js", "views", "live.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "live_gap_check.mjs")
	if err := os.WriteFile(script, []byte(pageLiveGapCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, view).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pageLiveGapCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const src = readFileSync(process.argv[2], 'utf8');
globalThis.document = { getElementById: () => null };
globalThis.window = { confirm: () => true };

const el = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity), append(...x) { this.kids.push(...x.flat(Infinity)); } });
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

// What the charts were last asked to draw, by the canvas of each tile.
const drawn = new Map();
const mocks = {
  '../api.js': { get: async (path) => (path.startsWith('/api/live/ports') ? { ports: [{ name: 'COM7', detail: '' }], last: 'COM7' } : path.startsWith('/api/live/profiles') ? { profiles: [] } : {}), post: async () => ({}) },
  '../charts.js': { sparkline(canvas, values) { drawn.set(canvas, values.slice()); } },
  '../util.js': {
    h: el, clear(n) { n.kids = []; }, add(n, k) { n.append(k); }, icon() { return null; },
    fmtSig: (v) => String(v), fmtDuration: (s) => s + ' s', plural: (n, one) => n + ' ' + one + (n === 1 ? '' : 's'),
  },
  '../recording-history.js': { recordingHistory: () => ({ panel: el('div'), saved() {}, destroy() {} }) },
};
const mod = new vm.SourceTextModule(src, { identifier: 'live.js' });
await mod.link(async (spec) => {
  const obj = mocks[spec];
  if (!obj) throw new Error('unmocked import ' + spec);
  const keys = Object.keys(obj);
  return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
});
await mod.evaluate();

const rpm = { id: 'rpm', name: 'Engine speed', units: 'rpm' };
const handlers = [];
const app = {
  memory: {}, state: { live: { state: 'on', port: 'COM7', profile: 'standard', params: [rpm], available: [rpm], polls: 1, rate: 2 }, current: null },
  liveSample: null, onLive(fn) { handlers.push(fn); return () => {}; },
  toast() {}, run: async (f) => { try { return await f(); } catch (e) { return null; } },
  refresh: async () => {}, setState() {}, go() {},
};
mod.namespace.default.mount(el('root'), app);
await tick();
const send = (msg) => { app.liveSample = msg; for (const fn of handlers) fn('sample', msg); };
const chart = () => { const all = [...drawn.values()]; return all[all.length - 1] || []; };
const same = (a, b) => a.length === b.length && a.every((v, i) => Object.is(v, b[i]));

send({ v: [1000], n: 1 });
send({ v: [1100], n: 2 });
send({ v: [1200], n: 3, gap: true });
send({ v: [1300], n: 4 });
check(same(chart(), [1000, 1100, NaN, 1200, 1300]), 'a break goes before the sample marked as a gap: ' + JSON.stringify(chart().map(String)));
send({ v: [1400], n: 5, gap: true });
send({ v: [1500], n: 6, gap: true });
check(same(chart().slice(-5), [1300, NaN, 1400, NaN, 1500]), 'each marked sample gets its break: ' + JSON.stringify(chart().map(String)));
send({ v: [null], n: 7 });
send({ v: [1700], n: 8, gap: true });
check(same(chart().slice(-3), [1500, NaN, 1700]), 'a value that is missing already breaks the line, and no second break is added: ' + JSON.stringify(chart().map(String)));
for (let i = 0; i < 300; i++) send({ v: [2000 + i], n: 9 + i, gap: i % 50 === 0 });
check(chart().length === 240, 'a chart keeps 240 places: ' + chart().length);
check(Object.is(chart()[239], 2299), 'the latest reading is last: ' + chart()[239]);
// A chart that starts with a reading marked as a gap (the page opened, or
// the channels changed, just after the link came back) has nothing before
// it to keep apart.
const fresh = new Map();
mod.namespace.addSample(fresh, [rpm], { v: [3000], n: 1, gap: true }, 240);
check(same(fresh.get('rpm'), [3000]), 'a first reading marked as a gap adds no empty place before it: ' + JSON.stringify(fresh.get('rpm').map(String)));

if (bad) console.log(bad + ' wrong');
process.exit(bad ? 1 : 0);
`
