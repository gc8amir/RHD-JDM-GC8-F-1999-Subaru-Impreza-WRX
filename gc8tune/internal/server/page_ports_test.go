package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// On the Live page the port that is chosen, the note shown with it and the
// port Connect sends always agree (Codex's issue 26). The page is mounted
// with the program's replies made up: "Look again" asks about the port
// chosen on the page by its Bluetooth device and takes the answer; a list
// asked for before a port was chosen by hand changes nothing; a note on
// the remembered port is not shown with another choice; Connect sends the
// device the list showed the port as the outgoing port of; the result of
// "Find the tuner" is shown while its port is the one chosen, with the
// device it answered through. A device chosen with a port is not
// forgotten when a list cannot say what the port is. (Needs node; skipped
// without it.)
func TestThePortChosenOnThePageIsTheOneConnectSends(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	view, err := filepath.Abs(filepath.Join("web", "js", "views", "live.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "ports_check.mjs")
	if err := os.WriteFile(script, []byte(pagePortsCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, view).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pagePortsCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const src = readFileSync(process.argv[2], 'utf8');
globalThis.document = { getElementById: () => null };
globalThis.window = { confirm: () => true };

const el = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity), append(...x) { this.kids.push(...x.flat(Infinity)); } });
const nodes = (n) => (n && typeof n === 'object' ? [n, ...(n.kids || []).flatMap(nodes)] : []);
const texts = (root) => nodes(root).map((n) => n.attrs && n.attrs.text).filter(Boolean);
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

// mount opens the page; lists answers the port lists asked for, in order
// (a function gets the path; a promise is an answer that comes late).
async function mount(lists, find) {
  const calls = [];
  const api = {
    get: async (path) => {
      calls.push(['GET', path]);
      if (path.startsWith('/api/live/ports')) {
        const next = lists.shift();
        if (!next) throw new Error('no list for ' + path);
        return typeof next === 'function' ? next(path) : next;
      }
      if (path.startsWith('/api/live/profiles')) return { profiles: [] };
      return {};
    },
    post: async (path, body) => {
      calls.push(['POST', path, body]);
      if (path === '/api/live/find') return find;
      return { state: 'off', params: [] };
    },
  };
  const mocks = {
    '../api.js': api,
    '../charts.js': { sparkline() { return el('svg'); } },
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
  const app = {
    memory: {}, state: { live: { state: 'off', params: [] }, current: null },
    liveSample: null, onLive() { return () => {}; },
    toast() {}, run: async (f) => { try { return await f(); } catch (e) { return null; } },
    refresh: async () => {}, setState() {}, go() {},
  };
  const root = el('root');
  mod.namespace.default.mount(root, app);
  await tick();
  return { root, calls };
}

const A = '00:11:22:33:AA:BB';
const B = '66:77:88:99:00:11';
const sim = { name: 'sim', detail: 'Simulated car', sim: true };
const out = (name, device) => ({ name, detail: 'Standard Serial over Bluetooth link (' + name + ')', bluetooth: 'outgoing', device, known: true });
const inc = (name) => ({ name, detail: 'Standard Serial over Bluetooth link (' + name + ')', bluetooth: 'incoming', known: true });
// plain is a port the list cannot say anything of; usb one it says is none
// of Windows' Bluetooth serial ports.
const plain = (name) => ({ name, detail: '' });
const usb = (name) => ({ name, detail: 'USB 0403:6001', known: true });

const select = (root) => nodes(root).find((n) => n.tag === 'select' && n.attrs['aria-label'] === 'Serial port');
const chosen = (root) => { const o = select(root).kids.find((k) => k.attrs && k.attrs.selected); return o ? o.attrs.value : ''; };
const button = (root, text) => nodes(root).find((n) => n.tag === 'button' && n.attrs.text === text);
// press clicks a button as a browser would: a disabled one does nothing.
const press = async (root, text) => {
  const b = button(root, text);
  if (!b || b.attrs.disabled) return false;
  await b.attrs.on.click();
  await tick();
  return true;
};
const choose = async (root, value) => { select(root).attrs.on.change({ target: { value } }); await tick(); };
const lists = (calls) => calls.filter((c) => c[0] === 'GET' && c[1].startsWith('/api/live/ports')).map((c) => c[1]);
const connects = (calls) => calls.filter((c) => c[0] === 'POST' && c[1] === '/api/live/connect').map((c) => c[2]);
const asked = (port, device) => '/api/live/ports?port=' + encodeURIComponent(port) + (device ? '&device=' + encodeURIComponent(device) : '');

const gone = 'COM5, chosen on this page, was listed as the outgoing port of a Bluetooth device. COM5 now belongs to another device, and Windows lists no outgoing port of that one, so no port is chosen.';
const incoming = 'COM5, chosen on this page, was listed as the outgoing port of a Bluetooth device. Windows now lists COM5 as an incoming Bluetooth port, and no outgoing port of that device, so no port is chosen.';
const moved = 'COM5 was chosen on this page. Windows now lists the outgoing port of the same Bluetooth device as COM9, so COM9 is chosen.';

// COM5 becomes another device's, or the incoming port, while the list is
// asked for again: no port is chosen, the note says why, and neither
// Connect button sends anything.
for (const [what, now, note] of [['another device', out('COM5', B), gone], ['the incoming port', inc('COM5'), incoming]]) {
  const { root, calls } = await mount([{ ports: [out('COM5', A), sim], last: '' }, { ports: [now, sim], last: '', lastNote: note }]);
  check(chosen(root) === 'COM5', what + ': the one outgoing port chosen first, not ' + chosen(root));
  await press(root, 'Look again');
  check(lists(calls)[1] === asked('COM5', A), what + ': Look again asked ' + lists(calls)[1]);
  check(chosen(root) === '', what + ': chosen after Look again: ' + chosen(root));
  check(texts(root).includes(note), what + ': the note is not shown');
  check(!(await press(root, 'Connect and record')) && !(await press(root, 'Connect')) && connects(calls).length === 0, what + ': sent ' + JSON.stringify(connects(calls)));
}

// A is on COM9 now and COM5 is B's: COM9 is chosen, the note says so, and
// Connect and record sends COM9 with A.
{
  const { root, calls } = await mount([{ ports: [out('COM5', A), sim], last: '' }, { ports: [out('COM5', B), out('COM9', A), sim], last: 'COM9', lastNote: moved }]);
  await press(root, 'Look again');
  check(chosen(root) === 'COM9' && texts(root).includes(moved), 'moved: chosen ' + chosen(root));
  await press(root, 'Connect and record');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM9' && c[0].device === A && c[0].recordOnConnect === true, 'moved: sent ' + JSON.stringify(c));
}

// A list asked for before a port was chosen by hand comes late: it changes
// nothing, and its note is not shown.
{
  let answer;
  const late = new Promise((r) => { answer = r; });
  const { root, calls } = await mount([{ ports: [out('COM5', A), out('COM9', B), sim], last: 'COM5' }, () => late]);
  check(chosen(root) === 'COM5', 'late: remembered port first, not ' + chosen(root));
  const pending = button(root, 'Look again').attrs.on.click();
  await tick();
  await choose(root, 'COM9');
  answer({ ports: [out('COM5', B), out('COM9', B), sim], last: '', lastNote: gone });
  await pending;
  await tick();
  check(chosen(root) === 'COM9' && !texts(root).includes(gone), 'late: chosen ' + chosen(root) + ', note shown: ' + texts(root).includes(gone));
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM9' && c[0].device === B, 'late: sent ' + JSON.stringify(c));
}

// The simulated car chosen by hand stays chosen, and a note on the port
// the ECU last answered on is not shown with it; nothing is asked about it.
{
  const note = 'The ECU last answered on COM5, the outgoing port of a Bluetooth device. COM5 now belongs to another device, and Windows lists no outgoing port of that one, so no port is chosen.';
  const { root, calls } = await mount([{ ports: [out('COM5', A), sim], last: 'COM5' }, { ports: [out('COM5', B), sim], last: '', lastNote: note }]);
  await choose(root, 'sim');
  await press(root, 'Look again');
  check(lists(calls)[1] === '/api/live/ports', 'sim: Look again asked ' + lists(calls)[1]);
  check(chosen(root) === 'sim' && !texts(root).includes(note), 'sim: chosen ' + chosen(root) + ', note shown: ' + texts(root).includes(note));
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'sim' && !('device' in c[0]), 'sim: sent ' + JSON.stringify(c));
}

// Find the tuner: the device of the port that answered goes with it, and
// the result is shown while that port is chosen.
{
  const found = { found: 'COM12', foundDevice: A, note: 'The ECU answered on COM12. It is chosen, and remembered for next time.', results: [] };
  const { root, calls } = await mount([{ ports: [out('COM5', B), sim], last: '' }, { ports: [out('COM5', B), out('COM12', A), sim], last: 'COM12' }], found);
  await press(root, 'Find the tuner');
  check(lists(calls)[1] === asked('COM12', A), 'find: then asked ' + lists(calls)[1]);
  check(chosen(root) === 'COM12' && texts(root).includes(found.note), 'find: chosen ' + chosen(root));
  await choose(root, 'COM5');
  check(!texts(root).includes(found.note), 'find: result still shown with another port chosen');
  await choose(root, 'COM12');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM12' && c[0].device === A, 'find: sent ' + JSON.stringify(c));
}

// A port the list shows without a device: Connect sends none. Chosen by
// hand and no longer listed, with nothing said of it: chosen afresh.
{
  const { root, calls } = await mount([{ ports: [plain('COM7'), plain('COM8'), sim], last: '' }, { ports: [plain('COM8'), sim], last: 'COM7' }, { ports: [plain('COM8'), sim], last: '' }]);
  check(chosen(root) === '', 'plain: two ports, none chosen first, not ' + chosen(root));
  await choose(root, 'COM7');
  await press(root, 'Connect');
  let c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM7' && !('device' in c[0]), 'plain: sent ' + JSON.stringify(c));
  await press(root, 'Look again');
  check(JSON.stringify(lists(calls).slice(1)) === JSON.stringify([asked('COM7', ''), '/api/live/ports']), 'plain: asked ' + JSON.stringify(lists(calls)));
  check(chosen(root) === 'COM8', 'plain: chosen afresh ' + chosen(root));
}

// Codex's review of line 23ay: A on COM5 is chosen, and a list comes that
// cannot say what COM5 is (Windows could not be asked). The page does not
// forget A: no port is chosen, the note says why, nothing can be sent, and
// the next Look again asks about COM5 with A. A is on COM9 by then and
// COM5 is B's: COM9 is chosen, and Connect and record sends COM9 with A.
const outage = 'COM5, chosen on this page, was listed as the outgoing port of a Bluetooth device. Windows could not be asked now which device each port belongs to, so whether COM5 is still that device\'s cannot be checked, and no port is chosen. Choose "Look again" or "Find the tuner".';
{
  const { root, calls } = await mount([
    { ports: [out('COM5', A), sim], last: '' },
    { ports: [plain('COM5'), plain('COM9'), sim], last: '', lastNote: outage },
    { ports: [out('COM5', B), out('COM9', A), sim], last: 'COM9', lastNote: moved },
  ]);
  check(chosen(root) === 'COM5', 'outage: A on COM5 chosen first, not ' + chosen(root));
  await press(root, 'Look again');
  check(lists(calls)[1] === asked('COM5', A), 'outage: asked ' + lists(calls)[1]);
  check(chosen(root) === '' && texts(root).includes(outage), 'outage: chosen ' + chosen(root) + ', note shown: ' + texts(root).includes(outage));
  check(!(await press(root, 'Connect')) && !(await press(root, 'Connect and record')) && connects(calls).length === 0, 'outage: sent ' + JSON.stringify(connects(calls)));
  await press(root, 'Look again');
  check(lists(calls)[2] === asked('COM5', A), 'outage: then asked ' + lists(calls)[2]);
  check(chosen(root) === 'COM9' && texts(root).includes(moved), 'outage: then chosen ' + chosen(root));
  await press(root, 'Connect and record');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM9' && c[0].device === A, 'outage: sent ' + JSON.stringify(c));
}

// During the outage COM5 is chosen again by hand: the list cannot say what
// COM5 is, so A goes with it, for the program to check when it opens the
// port. Another port chosen by hand goes without A, and ends it: COM5
// chosen after it goes without a device.
{
  const { root, calls } = await mount([
    { ports: [out('COM5', A), sim], last: '' },
    { ports: [plain('COM5'), plain('COM9'), sim], last: '', lastNote: outage },
  ]);
  await press(root, 'Look again');
  await choose(root, 'COM5');
  check(!texts(root).includes(outage), 'chosen again: the note is still shown');
  await press(root, 'Connect');
  let c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM5' && c[0].device === A, 'chosen again: sent ' + JSON.stringify(c));
  await choose(root, 'COM9');
  await press(root, 'Connect');
  c = connects(calls);
  check(c.length === 2 && c[1].port === 'COM9' && !('device' in c[1]), 'another port: sent ' + JSON.stringify(c[1]));
  await choose(root, 'COM5');
  await press(root, 'Connect');
  c = connects(calls);
  check(c.length === 3 && c[2].port === 'COM5' && !('device' in c[2]), 'another port in between: sent ' + JSON.stringify(c[2]));
}

// During the outage COM9 is the first port chosen by hand: the list
// cannot say what COM9 is either, and A, kept with COM5, does not go with
// it; COM5 chosen after it goes without A too.
{
  const { root, calls } = await mount([
    { ports: [out('COM5', A), sim], last: '' },
    { ports: [plain('COM5'), plain('COM9'), sim], last: '', lastNote: outage },
  ]);
  await press(root, 'Look again');
  await choose(root, 'COM9');
  await press(root, 'Connect');
  let c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM9' && !('device' in c[0]), 'another port first: sent ' + JSON.stringify(c));
  await choose(root, 'COM5');
  await press(root, 'Connect');
  c = connects(calls);
  check(c.length === 2 && c[1].port === 'COM5' && !('device' in c[1]), 'another port first, then COM5: sent ' + JSON.stringify(c[1]));
}

// A list that says COM5 is none of Windows' Bluetooth serial ports (a USB
// adapter has the number now): COM5 chosen again by hand goes without A.
{
  const { root, calls } = await mount([
    { ports: [out('COM5', A), sim], last: '' },
    { ports: [usb('COM5'), sim], last: '', lastNote: gone },
  ]);
  await press(root, 'Look again');
  await choose(root, 'COM5');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM5' && !('device' in c[0]), 'USB on the number: sent ' + JSON.stringify(c));
}

// Codex's review of line 23ay: the result of "Find the tuner" (the ECU
// answered on COM7, through A) is not shown once COM7 is chosen while the
// list shows it as B's.
{
  const found = { found: 'COM7', foundDevice: A, note: 'The ECU answered on COM7. It is chosen, and remembered for next time.', results: [] };
  const followed = 'COM7 was chosen on this page. Windows now lists the outgoing port of the same Bluetooth device as COM9, so COM9 is chosen.';
  const { root, calls } = await mount([
    { ports: [out('COM7', A), sim], last: '' },
    { ports: [out('COM7', A), sim], last: 'COM7' },
    { ports: [out('COM7', B), out('COM9', A), sim], last: 'COM9', lastNote: followed },
  ], found);
  await press(root, 'Find the tuner');
  check(chosen(root) === 'COM7' && texts(root).includes(found.note), 'find on A: chosen ' + chosen(root));
  await press(root, 'Look again');
  check(chosen(root) === 'COM9' && !texts(root).includes(found.note), 'find, then A followed: chosen ' + chosen(root));
  await choose(root, 'COM7');
  check(!texts(root).includes(found.note), 'find: its result is shown beside B on COM7');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM7' && c[0].device === B, 'find, then B chosen: sent ' + JSON.stringify(c));
}

// A is followed to COM9 after the outage, and the next list cannot read
// the records of COM5: COM5 chosen by hand then goes without A, which the
// list found on COM9.
{
  const { root, calls } = await mount([
    { ports: [out('COM5', A), sim], last: '' },
    { ports: [plain('COM5'), plain('COM9'), sim], last: '', lastNote: outage },
    { ports: [out('COM5', B), out('COM9', A), sim], last: 'COM9', lastNote: moved },
    { ports: [plain('COM5'), out('COM9', A), sim], last: 'COM9' },
  ]);
  await press(root, 'Look again');
  await press(root, 'Look again');
  await press(root, 'Look again');
  check(lists(calls)[3] === asked('COM9', A) && chosen(root) === 'COM9', 'followed, then partly read: asked ' + lists(calls)[3] + ', chosen ' + chosen(root));
  await choose(root, 'COM5');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM5' && !('device' in c[0]), 'followed, then COM5 by hand: sent ' + JSON.stringify(c));
}

// "Find the tuner" during the outage: the ECU answers on COM9 and Windows
// cannot say which device that is. COM9 is chosen, and that ends A, also
// when the list asked for after the search does not come: COM5 chosen by
// hand then goes without A.
{
  const found = { found: 'COM9', foundDevice: '', note: 'The ECU answered on COM9. It is chosen, and remembered for next time.', results: [] };
  const { root, calls } = await mount([
    { ports: [out('COM5', A), sim], last: '' },
    { ports: [plain('COM5'), plain('COM9'), sim], last: '', lastNote: outage },
  ], found);
  await press(root, 'Look again');
  await press(root, 'Find the tuner');
  check(chosen(root) === 'COM9' && lists(calls).length === 3, 'find in the outage: chosen ' + chosen(root) + ', lists asked ' + lists(calls).length);
  await choose(root, 'COM5');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM5' && !('device' in c[0]), 'find in the outage, then COM5 by hand: sent ' + JSON.stringify(c));
}

// Codex's review of 20:37 UTC on issue 26: a page opened afresh while
// Windows cannot be asked. The program remembers A on COM7, chooses no
// port, and says for which port and device it chose none (withheld). COM7
// chosen by hand, which the list cannot say anything of, goes with A.
const outageLast = 'The ECU last answered on COM7, the outgoing port of a Bluetooth device. Windows could not be asked now which device each port belongs to, so whether COM7 is still that device\'s cannot be checked, and no port is chosen. Choose "Look again" or "Find the tuner".';
const movedLast = 'The ECU last answered on COM7. Windows now lists the outgoing port of the same Bluetooth device as COM9, so COM9 is chosen.';
const withheld = { port: 'COM7', device: A };
{
  const { root, calls } = await mount([
    { ports: [plain('COM7'), plain('COM9'), sim], last: '', lastNote: outageLast, withheld },
    { ports: [out('COM7', B), out('COM9', A), sim], last: 'COM9', lastNote: 'COM7 was chosen on this page. Windows now lists the outgoing port of the same Bluetooth device as COM9, so COM9 is chosen.' },
  ]);
  check(chosen(root) === '' && texts(root).includes(outageLast), 'afresh in the outage: chosen ' + chosen(root));
  await choose(root, 'COM7');
  await press(root, 'Connect');
  let c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM7' && c[0].device === A, 'afresh in the outage, COM7 by hand: sent ' + JSON.stringify(c));
  await press(root, 'Look again');
  check(lists(calls)[1] === asked('COM7', A) && chosen(root) === 'COM9', 'afresh in the outage, COM7 by hand, then: asked ' + lists(calls)[1] + ', chosen ' + chosen(root));
}

// Look again on that page asks by what the program remembers, as the page
// did when it was opened: A is on COM9 by then, and COM9 is chosen and
// sent with A.
{
  const { root, calls } = await mount([
    { ports: [plain('COM7'), plain('COM9'), sim], last: '', lastNote: outageLast, withheld },
    { ports: [out('COM7', B), out('COM9', A), sim], last: 'COM9', lastNote: movedLast },
  ]);
  await press(root, 'Look again');
  check(lists(calls)[1] === '/api/live/ports' && chosen(root) === 'COM9' && texts(root).includes(movedLast), 'afresh, then Look again: asked ' + lists(calls)[1] + ', chosen ' + chosen(root));
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM9' && c[0].device === A, 'afresh, then Look again: sent ' + JSON.stringify(c));
}

// On that page COM9 is the first port chosen by hand: it goes without A,
// and so does COM7 chosen after it.
{
  const { root, calls } = await mount([
    { ports: [plain('COM7'), plain('COM9'), sim], last: '', lastNote: outageLast, withheld },
  ]);
  await choose(root, 'COM9');
  await choose(root, 'COM7');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM7' && !('device' in c[0]), 'afresh, another port first: sent ' + JSON.stringify(c));
}

// The list says COM7 is none of Windows' Bluetooth serial ports now (a USB
// adapter has the number): COM7 chosen by hand goes without A.
{
  const { root, calls } = await mount([
    { ports: [usb('COM7'), plain('COM9'), sim], last: '', lastNote: outageLast, withheld },
  ]);
  await choose(root, 'COM7');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM7' && !('device' in c[0]), 'afresh, USB on the number: sent ' + JSON.stringify(c));
}

// The next list finds A on COM9, while it cannot read the records of COM7:
// A goes with COM9, and COM7 chosen by hand then goes without A.
{
  const { root, calls } = await mount([
    { ports: [plain('COM7'), plain('COM9'), sim], last: '', lastNote: outageLast, withheld },
    { ports: [plain('COM7'), out('COM9', A), sim], last: 'COM9', lastNote: movedLast },
  ]);
  await press(root, 'Look again');
  await choose(root, 'COM7');
  await press(root, 'Connect');
  const c = connects(calls);
  check(c.length === 1 && c[0].port === 'COM7' && !('device' in c[0]), 'afresh, A found on COM9, then COM7 by hand: sent ' + JSON.stringify(c));
}

process.exit(bad ? 1 : 0);
`
