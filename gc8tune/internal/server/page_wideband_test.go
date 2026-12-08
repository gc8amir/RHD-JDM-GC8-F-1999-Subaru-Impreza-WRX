package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The wideband controller on the Live screen (line 19e of WORKLOG.md).
// The page is mounted with the program's replies made up, as in
// page_ports_test.go. (Needs node; skipped without it.)

// runWidebandPageCheck runs script with node. It gets the files of the
// page named in files (under web/js) as its arguments.
func runWidebandPageCheck(t *testing.T, name, script string, files ...string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"--experimental-vm-modules", "--no-warnings", path}
	for _, f := range files {
		abs, err := filepath.Abs(filepath.Join("web", "js", f))
		if err != nil {
			t.Fatal(err)
		}
		args = append(args, abs)
	}
	if out, err := exec.Command(node, args...).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// The tile of the controller shows its value large with its unit, for AFR
// also as lambda at 14.65, how long ago the value was taken (ticking), the
// state in words, the lines taken and rejected, and the last line
// rejected; everything the program says in it is shown as text, also
// where it looks like HTML. A value at an end of its range says that the
// controller may not be reading. The sentence under the tile says that the
// reading is shown only. The line that says that the port is still being
// opened or closed is not shown under a controller that is started.
func TestTheWidebandTileShowsTheControllersReadingAsText(t *testing.T) {
	runWidebandPageCheck(t, "wideband_tile_check.mjs", pageWidebandHarness+pageWidebandTileCheck, filepath.Join("views", "live.js"))
}

// The controller's port is chosen from every listed port but the simulated
// car and the port of a link to the ECU that is connecting, up or being
// brought back on it. The port and the unit of the last Start are filled
// in, the port only where the list offers it to the controller, and Start
// and Stop send what is chosen; Stop lists the ports again, a Start that
// is refused does not, also while the status of a controller that was
// stopped says that it still holds its port. Start cannot be pressed while
// the page waits for "Find the tuner", and neither button while it waits
// for the answer to a Start or a Stop.
func TestTheWidebandControllerIsOfferedNeitherTheSimulatedCarNorTheTunersPortInUse(t *testing.T) {
	runWidebandPageCheck(t, "wideband_ports_check.mjs", pageWidebandHarness+pageWidebandPortsCheck, filepath.Join("views", "live.js"))
}

// In the tuner's list, the port of a controller that is started says so
// and cannot be chosen; it is not chosen for the tuner by the page either,
// nor a port the list marks as the controller's, and "Find the tuner" says
// that it skips it, and its answer why. A port chosen for the tuner on
// which the controller is then started is not shown as chosen, a note
// that came with it goes, and neither Connect button sends it. Once the
// controller is stopped, the note that it held the tuner's port goes.
// Where its status says that it still holds its port (closing), the tile
// says so; the ports are listed again when the program sends its status
// without that, and the port the tuner last answered on is chosen then.
func TestTheTunersPortListMarksThePortOfTheWidebandController(t *testing.T) {
	runWidebandPageCheck(t, "wideband_tuner_check.mjs", pageWidebandHarness+pageWidebandTunerCheck, filepath.Join("views", "live.js"))
}

// The page keeps the latest status of the controller, by the number the
// program gives each status: a status of the link worked out before a
// change of the controller, or a state asked for before it, does not bring
// back an older status. The first status of a stream opened again is
// taken as it is: the program may have been started again.
func TestThePageKeepsTheLatestStatusOfTheWidebandController(t *testing.T) {
	runWidebandPageCheck(t, "wideband_stream_check.mjs", pageWidebandStreamCheck, "app.js", filepath.Join("views", "live.js"))
}

// The Live screen lists the tuner's ports again once the controller is
// stopped, and again once it has let go of its port, whichever way the
// status that says so reaches the page: in the controller's own event,
// first in a status of the link (the controller's own event that follows
// then changes nothing), as the first status of a stream opened again, or
// in a state asked for. A status that changes none of this does not list
// them, nor one that says only that a controller was started since, where
// none was started before; one that says that a controller is started on
// another port than the one started before does: that one was stopped.
// The page is opened afresh for each, with app.js and the Live screen as
// they are.
func TestThePageListsThePortsAgainHoweverTheStatusOfTheControllerArrives(t *testing.T) {
	runWidebandPageCheck(t, "wideband_paths_check.mjs", pageWidebandPathsCheck, "app.js", filepath.Join("views", "live.js"))
}

const pageWidebandHarness = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const src = readFileSync(process.argv[2], 'utf8');
globalThis.document = { getElementById: () => null };
globalThis.window = { confirm: () => true };

// el stands in for an element. The text the page gives it, at once or
// later through textContent, is in attrs.text.
const el = (tag, attrs, ...kids) => ({
  tag, attrs: attrs || {}, kids: kids.flat(Infinity),
  append(...x) { this.kids.push(...x.flat(Infinity)); },
  get textContent() { return this.attrs.text || ''; },
  set textContent(v) { this.attrs.text = v; },
});
const nodes = (n) => (n && typeof n === 'object' ? [n, ...(n.kids || []).flatMap(nodes)] : []);
const texts = (root) => nodes(root).map((n) => n.attrs && n.attrs.text).filter(Boolean);
// words is every text in root: given as text, or added as a string.
const words = (root) => nodes(root).flatMap((n) => [n.attrs && n.attrs.text, ...(n.kids || []).filter((k) => typeof k === 'string')]).filter(Boolean);
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

// The clock of the page, and its timers: they run when runTimers is called.
let now = Date.parse('2026-12-08T10:15:33.650+01:00');
Date.now = () => now;
const timers = new Map();
let timerId = 0;
globalThis.setInterval = (fn) => { timers.set(++timerId, fn); return timerId; };
globalThis.clearInterval = (id) => { timers.delete(id); };
const runTimers = () => { for (const fn of [...timers.values()]) fn(); };

// mount opens the page. lists answers the port lists asked for, in order:
// the page asks for no more than those; post answers what the page posts;
// live is the status of the link to the ECU, wideband the status of the
// controller the page has.
async function mount({ lists = [], live = { state: 'off', params: [] }, wideband = null, post = null } = {}) {
  const calls = [];
  const handlers = [];
  const api = {
    get: async (path) => {
      calls.push(['GET', path]);
      if (path.startsWith('/api/live/ports')) {
        const next = lists.shift();
        if (!next) {
          check(false, 'the page asks for a list of ports the check does not expect: ' + path);
          throw new Error('no list for ' + path);
        }
        return next;
      }
      if (path.startsWith('/api/live/profiles')) return { profiles: [] };
      return {};
    },
    post: async (path, body) => {
      calls.push(['POST', path, body]);
      return post ? post(path, body) : { state: 'off', params: [] };
    },
  };
  const mocks = {
    '../api.js': api,
    '../charts.js': { sparkline() {} },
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
    memory: {}, state: { live, current: null }, wideband,
    liveSample: null, onLive(fn) { handlers.push(fn); return () => {}; },
    toast() {}, run: async (f) => { try { return await f(); } catch (e) { return null; } },
    refresh: async () => {}, setState() {}, go() {},
  };
  const root = el('root');
  const view = mod.namespace.default.mount(root, app);
  await tick();
  // send gives the page a newer status of the controller, as app.js does.
  const send = async (w) => { app.wideband = w; for (const fn of handlers) fn('wideband', w); await tick(); };
  // status gives the page a status of the link to the ECU, as app.js does.
  const status = async (s) => { app.state.live = s; for (const fn of handlers) fn('status', s); await tick(); };
  return { root, calls, view, send, status };
}

const A = '00:11:22:33:AA:BB';
const sim = { name: 'sim', detail: 'Simulated car', sim: true };
const usb = (name) => ({ name, detail: 'USB 0403:6001 FT232R USB UART', known: true });
const out = (name, device) => ({ name, detail: 'Standard Serial over Bluetooth link (' + name + ')', bluetooth: 'outgoing', device, known: true });

const selectOf = (root, label) => nodes(root).find((n) => n.tag === 'select' && n.attrs['aria-label'] === label);
const options = (sel) => (sel ? sel.kids.filter((k) => k && k.tag === 'option') : []);
const chosenIn = (sel) => { const o = options(sel).find((k) => k.attrs.selected); return o ? o.attrs.value : ''; };
const offered = (sel) => options(sel).map((o) => o.attrs.value).filter(Boolean);
const tunerList = (root) => selectOf(root, 'Serial port');
const wbPorts = (root) => selectOf(root, 'Port of the wideband controller');
const wbUnits = (root) => selectOf(root, 'What the controller is set to send');
const tile = (root) => nodes(root).find((n) => n.attrs && n.attrs.class === 'tile wb-tile');
const button = (root, text) => nodes(root).find((n) => n.tag === 'button' && n.attrs.text === text);
// press clicks a button as a browser would: a disabled one does nothing.
const press = async (root, text) => {
  const b = button(root, text);
  if (!b || b.attrs.disabled) return false;
  await b.attrs.on.click();
  await tick();
  return true;
};
const choose = async (sel, value) => { sel.attrs.on.change({ target: { value } }); await tick(); };
const posts = (calls, path) => calls.filter((c) => c[0] === 'POST' && c[1] === path).map((c) => c[2]);
const listings = (calls) => calls.filter((c) => c[0] === 'GET' && c[1].startsWith('/api/live/ports')).length;

const SENTENCE = "The controller's own reading. This version shows it only: it is not recorded, and it counts as measured lambda nowhere.";
const AT_END = 'The value is at the end of its range: the controller may not be reading.';
const HELD = 'The wideband controller is started on this port, so it is not chosen for the tuner.';
const at = '2026-12-08T10:15:30.250+01:00';
// status is a status of the controller as the program sends it.
const status = (extra) => ({ state: 'reading', port: 'COM7', unit: 'lambda', atEnd: false, accepted: 0, rejected: 0, seq: 1, ...extra });
`

const pageWidebandTileCheck = `
// Nothing is shown of a controller before one was started.
{
  const { root, view } = await mount({ lists: [{ ports: [sim, usb('COM7')], last: '' }] });
  check(texts(root).includes('Wideband controller (AEM 30-0310, serial)'), 'the card has no heading');
  check(!tile(root) && !texts(root).includes(SENTENCE), 'a tile before a controller was started');
  view.destroy();
}

// A reading in AFR, 3.4 s old, with lines rejected; the last one rejected
// and the note look like HTML.
{
  const w = status({ unit: 'afr', value: 11, lambda: 11 / 14.65, at, accepted: 1234, rejected: 3,
    lastRejected: '<img src=x onerror=alert(1)>', note: '<b>a note</b>', seq: 40 });
  // The second list is the one asked for once the controller is stopped.
  const { root, view, send } = await mount({ lists: [{ ports: [sim, usb('COM7')], last: '' }, { ports: [sim, usb('COM7')], last: '' }], wideband: w });
  const t = tile(root);
  check(!!t, 'afr: no tile');
  const val = nodes(t).find((n) => n.attrs && n.attrs.class === 'val num');
  check(val && JSON.stringify(texts(val)) === '["11.0","AFR"]', 'afr: the value large: ' + JSON.stringify(val && texts(val)));
  const tt = texts(t);
  for (const want of ['λ 0.751 at 14.65', 'Reading', ' · COM7', 'Value taken 3 s ago', 'Lines taken: 1,234. Lines rejected: 3.', 'Last line rejected: ', '<b>a note</b>']) {
    check(tt.includes(want), 'afr: the tile does not say ' + JSON.stringify(want) + ': ' + JSON.stringify(tt));
  }
  const code = nodes(t).find((n) => n.tag === 'code');
  check(code && code.attrs.text === w.lastRejected && code.kids.length === 0, 'afr: the last line rejected is not shown as text: ' + JSON.stringify(code));
  check(!nodes(root).some((n) => n.attrs && ('innerHTML' in n.attrs || 'outerHTML' in n.attrs || 'innerHTML' in n)), 'afr: HTML is put in the page');
  check(texts(root).includes(SENTENCE), 'afr: the sentence under the tile is missing');
  check(!words(root).some((x) => x.includes('end of its range')), 'afr: a value inside its range is said to be at its end');
  // The age of the value ticks.
  now += 2000;
  runTimers();
  check(texts(tile(root)).includes('Value taken 5 s ago'), 'afr: the age 2 s later: ' + JSON.stringify(texts(tile(root))));

  // A new reading paints the tile only: the lists of ports are not drawn
  // again, which would close a list open in the browser.
  const lists = [tunerList(root), wbPorts(root)];
  await send({ ...w, value: 11.5, lambda: 11.5 / 14.65, accepted: 1235, seq: 41 });
  check(texts(tile(root)).includes('11.5') && texts(tile(root)).includes('λ 0.785 at 14.65'), 'afr: the next reading: ' + JSON.stringify(texts(tile(root))));
  check(tunerList(root) === lists[0] && wbPorts(root) === lists[1], 'afr: a new reading draws the lists of ports again');

  // The same tile, now in lambda: no second line, and the value with two
  // decimals at least.
  await send(status({ value: 1, lambda: 1, at, accepted: 1300, rejected: 3, lastRejected: 'x', seq: 42 }));
  const lt = texts(tile(root));
  check(lt.includes('1.00') && lt.includes('lambda') && !lt.some((x) => x.startsWith('λ ')), 'lambda: ' + JSON.stringify(lt));
  check(lt.includes('Lines taken: 1,300. Lines rejected: 3.'), 'lambda: the counts: ' + JSON.stringify(lt));

  // A value at either end of its range.
  await send(status({ value: 0.55, lambda: 0.55, atEnd: true, at, accepted: 1301, seq: 43 }));
  check(texts(tile(root)).includes(AT_END) && texts(tile(root)).includes('0.55'), 'lambda at 0.55: ' + JSON.stringify(texts(tile(root))));
  await send(status({ unit: 'afr', value: 20, lambda: 20 / 14.65, atEnd: true, at, accepted: 1302, seq: 44 }));
  check(texts(tile(root)).includes(AT_END) && texts(tile(root)).includes('20.0'), 'AFR at 20.0: ' + JSON.stringify(texts(tile(root))));
  check(!texts(tile(root)).some((x) => x.startsWith('Last line rejected')), 'no line rejected, yet one is shown');

  // Each state in words, with what the program says of it.
  let seq = 50;
  for (const [state, word, note] of [
    ['starting', 'Starting', 'Opening COM7.'],
    ['no valid line', 'No valid line', 'Bytes arrive on COM7, but no line of the last 2 s was a number from 0.55 to 2.00 (lambda, as set here). Check that the controller is set to send lambda, and that this is its port.'],
    ['quiet', 'Quiet', 'Nothing has arrived on COM7 in the last 2 s. Check that the controller has power and that its serial output is wired to this port.'],
    ['lost', 'Lost', 'COM7 could not be opened (it is in use by another program). It is tried again in 2 s.'],
    ['stopped', 'Stopped', ''],
  ]) {
    await send(status({ state, note, value: 0.98, lambda: 0.98, at, accepted: 1400, seq: ++seq }));
    const st = texts(tile(root));
    check(st.includes(word) && (!note || st.includes(note)) && st.includes('0.98'), state + ': ' + JSON.stringify(st));
  }
  view.destroy();
}

// No value taken yet, and the line rejected had nothing to show.
{
  const { root, view } = await mount({ lists: [{ ports: [sim, usb('COM7')], last: '' }],
    wideband: status({ state: 'starting', note: 'Opening COM7.', rejected: 2, lastRejected: '' }) });
  const tt = texts(tile(root));
  for (const want of ['–', 'lambda', 'Starting', 'No value taken yet', 'Lines taken: 0. Lines rejected: 2.', 'empty, or only control characters', 'Opening COM7.']) {
    check(tt.includes(want), 'no value: the tile does not say ' + JSON.stringify(want) + ': ' + JSON.stringify(tt));
  }
  check(timers.size === 0, 'no value: a timer runs');
  view.destroy();
}

// The tile says that the port is still being opened or closed only of a
// controller that was stopped: not of one that is started, also where its
// status says closing, which the program does not send for one.
for (const state of ['starting', 'reading', 'no valid line', 'quiet', 'lost']) {
  const { root, view } = await mount({ lists: [{ ports: [sim, usb('COM7')], last: '' }], wideband: status({ state, closing: true, seq: 3 }) });
  check(tile(root) && !words(root).some((x) => x.includes('is still being opened or closed')), state + ', with closing: the tile says ' + JSON.stringify(texts(tile(root))));
  view.destroy();
}

process.exit(bad ? 1 : 0);
`

const pageWidebandPortsCheck = `
// The link to the ECU is off: the controller is offered every port but
// the simulated car; the port and the unit kept from the last Start are
// filled in, and Start sends them. Started, the choices are fixed and
// Stop can be pressed; stopped, Start can be pressed again.
{
  const started = status({ state: 'starting', port: 'COM7', unit: 'afr', note: 'Opening COM7.', seq: 3 });
  const stopped = status({ state: 'stopped', port: 'COM7', unit: 'afr', seq: 9 });
  const list = { ports: [sim, out('COM3', A), usb('COM7'), usb('COM9')], last: 'COM3', wideband: { port: 'COM7', unit: 'afr' } };
  const { root, calls, view } = await mount({
    lists: [list, list],
    post: (path) => ({ state: 'off', params: [], wideband: path.endsWith('/start') ? started : stopped }),
  });
  check(JSON.stringify(offered(wbPorts(root))) === '["COM3","COM7","COM9"]', 'off: the controller is offered ' + JSON.stringify(offered(wbPorts(root))));
  check(chosenIn(wbPorts(root)) === 'COM7' && chosenIn(wbUnits(root)) === 'afr', 'off: filled in ' + chosenIn(wbPorts(root)) + ' and ' + chosenIn(wbUnits(root)));
  check(JSON.stringify(offered(wbUnits(root))) === '["lambda","afr"]', 'off: the units ' + JSON.stringify(offered(wbUnits(root))));
  check(texts(root).includes('The unit must match how the controller is set: a value in the other unit is rejected, not converted. The program only reads this port: it sends nothing to it.'), 'off: the help text on the unit is missing');
  check(button(root, 'Stop') && button(root, 'Stop').attrs.disabled, 'off: Stop can be pressed before Start');
  check(chosenIn(tunerList(root)) === 'COM3', 'off: the tuner port chosen is ' + chosenIn(tunerList(root)));
  check(await press(root, 'Start'), 'off: Start cannot be pressed');
  check(JSON.stringify(posts(calls, '/api/live/wideband/start')) === '[{"port":"COM7","unit":"afr"}]', 'off: Start sent ' + JSON.stringify(posts(calls, '/api/live/wideband/start')));
  check(wbPorts(root).attrs.disabled && wbUnits(root).attrs.disabled && button(root, 'Start').attrs.disabled && !button(root, 'Stop').attrs.disabled,
    'started: the controls are not as they should be');
  check(texts(tile(root)).includes('Starting') && texts(tile(root)).includes('Opening COM7.'), 'started: ' + JSON.stringify(texts(tile(root))));
  const held = options(tunerList(root)).find((o) => o.attrs.value === 'COM7');
  check(held && held.attrs.disabled, 'started: COM7 can be chosen for the tuner');
  check(await press(root, 'Stop'), 'started: Stop cannot be pressed');
  check(posts(calls, '/api/live/wideband/stop').length === 1, 'Stop sent nothing');
  check(texts(tile(root)).includes('Stopped') && !button(root, 'Start').attrs.disabled && button(root, 'Stop').attrs.disabled, 'stopped: ' + JSON.stringify(texts(tile(root))));
  check(listings(calls) === 2, 'stopped: the ports were listed ' + listings(calls) + ' time(s)');
  const free = options(tunerList(root)).find((o) => o.attrs.value === 'COM7');
  check(free && !free.attrs.disabled, 'stopped: COM7 still cannot be chosen for the tuner');
  view.destroy();
}

// Chosen by hand: Start can be pressed once a port and a unit are chosen,
// and sends them.
{
  const { root, calls, view } = await mount({ lists: [{ ports: [sim, usb('COM7'), usb('COM9')], last: '' }],
    post: () => ({ state: 'off', params: [], wideband: status({ state: 'starting', port: 'COM9', seq: 2 }) }) });
  check(chosenIn(wbPorts(root)) === '' && chosenIn(wbUnits(root)) === '' && button(root, 'Start').attrs.disabled, 'by hand: something is chosen at first');
  await choose(wbPorts(root), 'COM9');
  check(button(root, 'Start').attrs.disabled, 'by hand: Start can be pressed without a unit');
  await choose(wbUnits(root), 'lambda');
  check(await press(root, 'Start'), 'by hand: Start cannot be pressed');
  check(JSON.stringify(posts(calls, '/api/live/wideband/start')) === '[{"port":"COM9","unit":"lambda"}]', 'by hand: Start sent ' + JSON.stringify(posts(calls, '/api/live/wideband/start')));
  view.destroy();
}

// A Start the program refuses leaves the choices as they were, and the
// ports are not listed again: that is done once a controller that was
// started is no longer.
{
  const { root, calls, view } = await mount({ lists: [{ ports: [sim, usb('COM7'), usb('COM9')], last: '' }],
    post: (path) => {
      if (path.endsWith('/start')) throw new Error('COM9 is still being opened or closed for the wideband controller, which was stopped. Start it there once that has ended.');
      return { state: 'off', params: [] };
    } });
  await choose(wbPorts(root), 'COM9');
  await choose(wbUnits(root), 'lambda');
  check(await press(root, 'Start'), 'refused: Start cannot be pressed');
  check(posts(calls, '/api/live/wideband/start').length === 1 && listings(calls) === 1,
    'refused: Start sent ' + posts(calls, '/api/live/wideband/start').length + ' time(s), the ports were listed ' + listings(calls) + ' time(s)');
  check(chosenIn(wbPorts(root)) === 'COM9' && chosenIn(wbUnits(root)) === 'lambda' && !button(root, 'Start').attrs.disabled && button(root, 'Stop').attrs.disabled,
    'refused: the controls are not as they were');
  view.destroy();
}

// Nor where the status of the controller, stopped, says that it still
// holds its port (closing): the ports are listed again once it says that
// no longer.
{
  const { root, calls, view } = await mount({ lists: [{ ports: [sim, usb('COM7'), usb('COM9')], last: '' }],
    wideband: status({ state: 'stopped', port: 'COM9', closing: true, seq: 6 }),
    post: (path) => {
      if (path.endsWith('/start')) throw new Error('COM9 is still being opened or closed for the wideband controller, which was stopped. Start it there once that has ended.');
      return { state: 'off', params: [] };
    } });
  await choose(wbPorts(root), 'COM9');
  await choose(wbUnits(root), 'lambda');
  check(await press(root, 'Start'), 'refused while closing: Start cannot be pressed');
  check(posts(calls, '/api/live/wideband/start').length === 1 && listings(calls) === 1,
    'refused while closing: Start sent ' + posts(calls, '/api/live/wideband/start').length + ' time(s), the ports were listed ' + listings(calls) + ' time(s)');
  view.destroy();
}

// The link to the ECU is connecting on COM3, up on it, or being brought
// back on it: the controller is offered neither COM3 nor the simulated
// car, and COM3, kept from the last Start, is not filled in; nor once the
// link is off again, when COM3 is offered: the list that gave it back did
// not offer it.
for (const state of ['connecting', 'on', 'silent', 'reconnecting']) {
  const { root, view, status: linkNow } = await mount({ live: { state, port: 'com3', params: [] },
    lists: [{ ports: [sim, out('COM3', A), usb('COM7')], last: 'COM3', wideband: { port: 'COM3', unit: 'lambda' } }] });
  check(JSON.stringify(offered(wbPorts(root))) === '["COM7"]', state + ': the controller is offered ' + JSON.stringify(offered(wbPorts(root))));
  check(chosenIn(wbPorts(root)) === '' && button(root, 'Start').attrs.disabled, state + ': COM3 is filled in for the controller');
  await linkNow({ state: 'off', port: 'COM3', params: [] });
  check(JSON.stringify(offered(wbPorts(root))) === '["COM3","COM7"]', state + ', then off: the controller is offered ' + JSON.stringify(offered(wbPorts(root))));
  check(chosenIn(wbPorts(root)) === '' && button(root, 'Start').attrs.disabled, state + ', then off: ' + chosenIn(wbPorts(root)) + ' is filled in for the controller');
  view.destroy();
}

// While the page waits for "Find the tuner", Start cannot be pressed.
// While it waits for the answer to its Start or its Stop, neither button
// can be pressed and the choices cannot be changed.
{
  let answer = null;
  const wait = () => new Promise((r) => { answer = r; });
  const list = { ports: [sim, usb('COM7'), usb('COM9')], last: '' };
  const { root, calls, view } = await mount({ lists: [list, list, list],
    post: (path) => (path === '/api/live/find' || path.startsWith('/api/live/wideband/') ? wait() : { state: 'off', params: [] }) });
  await choose(wbPorts(root), 'COM9');
  await choose(wbUnits(root), 'lambda');
  check(!button(root, 'Start').attrs.disabled, 'find: Start cannot be pressed before Find the tuner');
  const find = button(root, 'Find the tuner').attrs.on.click();
  await tick();
  check(button(root, 'Start').attrs.disabled, 'find: Start can be pressed while the page waits for Find the tuner');
  check(texts(root).includes('Asking every serial port the wideband controller does not hold to identify the ECU, all at the same time. A Bluetooth port whose device is out of reach can take up to 20 s to answer.'),
    'find: what the page says while it waits for Find the tuner');
  answer({ results: [], note: 'No port answered.' });
  await find;
  await tick();
  check(!button(root, 'Start').attrs.disabled, 'find: Start cannot be pressed once Find the tuner has answered');

  const start = button(root, 'Start').attrs.on.click();
  await tick();
  const starting = button(root, 'Starting…');
  check(starting && starting.attrs.disabled && button(root, 'Stop').attrs.disabled && wbPorts(root).attrs.disabled && wbUnits(root).attrs.disabled,
    'start: the controls while the page waits for the answer to Start');
  answer({ state: 'off', params: [], wideband: status({ state: 'starting', port: 'COM9', note: 'Opening COM9.', seq: 2 }) });
  await start;
  await tick();
  check(JSON.stringify(posts(calls, '/api/live/wideband/start')) === '[{"port":"COM9","unit":"lambda"}]' && !button(root, 'Stop').attrs.disabled,
    'start: Stop cannot be pressed once the controller is started');

  const stop = button(root, 'Stop').attrs.on.click();
  await tick();
  const stopping = button(root, 'Stopping…');
  check(stopping && stopping.attrs.disabled && button(root, 'Start').attrs.disabled && wbPorts(root).attrs.disabled && wbUnits(root).attrs.disabled,
    'stop: the controls while the page waits for the answer to Stop');
  answer({ state: 'off', params: [], wideband: status({ state: 'stopped', port: 'COM9', seq: 3 }) });
  await stop;
  await tick();
  check(posts(calls, '/api/live/wideband/stop').length === 1 && !button(root, 'Start').attrs.disabled && button(root, 'Stop').attrs.disabled,
    'stop: the controls once the controller is stopped');
  view.destroy();
}

// A controller started on a port the list does not have (a list made
// before its adapter was plugged in, say) is shown on its port.
{
  const { root, view } = await mount({ wideband: status({ port: 'COM12', seq: 4 }), lists: [{ ports: [sim, usb('COM7')], last: '' }] });
  check(chosenIn(wbPorts(root)) === 'COM12' && wbPorts(root).attrs.disabled, 'not listed: the port of the controller is shown as ' + JSON.stringify(chosenIn(wbPorts(root))));
  view.destroy();
}

process.exit(bad ? 1 : 0);
`

const pageWidebandTunerCheck = `
const connects = (calls) => posts(calls, '/api/live/connect');
const reading = status({ value: 0.98, lambda: 0.98, at, accepted: 10, seq: 5 });

// The controller is started on COM7: in the tuner's list COM7 says so and
// cannot be chosen, the other port is chosen, and "Find the tuner" says
// that COM7 is skipped.
{
  const { root, view } = await mount({ wideband: reading, lists: [{ ports: [sim, { ...usb('COM7'), wideband: true }, usb('COM8')], last: '' }] });
  const o = options(tunerList(root)).find((x) => x.attrs.value === 'COM7');
  check(o && o.attrs.disabled === true && !o.attrs.selected && o.attrs.text.endsWith(' (port of the wideband controller)') && o.attrs.title === HELD,
    'COM7 in the tuner list: ' + JSON.stringify(o && o.attrs));
  check(chosenIn(tunerList(root)) === 'COM8', 'chosen for the tuner: ' + chosenIn(tunerList(root)));
  const find = button(root, 'Find the tuner');
  check(find && find.attrs.title === 'Ask every serial port the wideband controller does not hold to identify the ECU, and choose the one that answers. Nothing else is sent. COM7, the port of the wideband controller, is skipped: it is not opened.', 'Find: ' + (find && find.attrs.title));
  check(texts(root).some((x) => x.includes('"Find the tuner": it asks every port the wideband controller does not hold to identify the ECU and chooses the one that answers.')), 'the help on the tuner\'s ports');
  view.destroy();
}

// A list that marks a port as the controller's while the page has no
// status of a controller started there (one that was stopped, whose port
// is still being opened or closed): that port is not chosen for the tuner either.
{
  const { root, view } = await mount({ lists: [{ ports: [sim, { ...usb('COM7'), wideband: true }], last: '' }] });
  check(chosenIn(tunerList(root)) === 'sim', 'marked by the list only: chosen ' + chosenIn(tunerList(root)));
  view.destroy();
}

// "Find the tuner" answers that it did not ask the controller's port: the
// page shows why.
{
  const skipped = 'not asked: it is the port of the wideband controller, which is started on it, so it was not opened and nothing was sent to it';
  const { root, view } = await mount({ wideband: status({ port: 'COM9', value: 0.98, lambda: 0.98, at, accepted: 10, seq: 5 }),
    lists: [{ ports: [sim, { ...usb('COM9'), wideband: true }, usb('COM7')], last: '' }, { ports: [sim, { ...usb('COM9'), wideband: true }, usb('COM7')], last: 'COM7' }],
    post: (path) => (path === '/api/live/find'
      ? { results: [{ port: 'COM7', answered: false, note: 'opened, but nothing answered' }, { port: 'COM9', answered: false, skipped: true, note: skipped }], note: 'No port answered.' }
      : { state: 'off', params: [] }) });
  check(await press(root, 'Find the tuner'), 'Find the tuner cannot be pressed');
  check(words(root).includes(skipped), 'the answer of Find the tuner does not say why COM9 was not asked: ' + JSON.stringify(words(root).filter((x) => x.includes('COM9') || x.includes('not asked'))));
  view.destroy();
}

// The program chose the tuner's port with a note, and then the controller
// is started on that port: the note goes, and the page says why no port is
// chosen.
{
  const moved = 'The ECU last answered on COM3. Windows now lists the outgoing port of the same Bluetooth device as COM7, so COM7 is chosen.';
  const { root, view, send } = await mount({ lists: [{ ports: [sim, out('COM7', A), usb('COM8')], last: 'COM7', lastNote: moved }] });
  check(chosenIn(tunerList(root)) === 'COM7' && words(root).includes(moved), 'before Start: chosen ' + chosenIn(tunerList(root)) + ' with the note ' + words(root).includes(moved));
  await send(status({ state: 'starting', note: 'Opening COM7.', seq: 1 }));
  check(!words(root).includes(moved), 'started: the note that COM7 is chosen is still shown');
  check(words(root).includes('COM7 is the port of the wideband controller, which is started on it, so it is not chosen for the tuner.'), 'started: the page does not say why no port is chosen');
  view.destroy();
}

// The program's list says that the port the tuner last answered on is the
// controller's, and chooses none: the page says so, and Connect cannot be
// pressed. Once the controller is stopped, the page lists the ports again:
// the note goes, the port is chosen, and Connect can be pressed.
{
  const note = 'COM9 is the port of the wideband controller, which is started on it, so it is not chosen for the tuner.';
  const { root, calls, view } = await mount({ wideband: status({ port: 'COM9', seq: 5 }),
    lists: [{ ports: [sim, { ...usb('COM9'), wideband: true }, usb('COM7')], last: '', lastNote: note }, { ports: [sim, usb('COM9'), usb('COM7')], last: 'COM9' }],
    post: () => ({ state: 'off', params: [], wideband: status({ state: 'stopped', port: 'COM9', seq: 6 }) }) });
  check(words(root).includes(note) && chosenIn(tunerList(root)) === '' && button(root, 'Connect').attrs.disabled, 'held: chosen ' + chosenIn(tunerList(root)) + ', the note shown ' + words(root).includes(note));
  check(await press(root, 'Stop'), 'held: Stop cannot be pressed');
  check(listings(calls) === 2 && !words(root).includes(note), 'stopped: the ports were listed ' + listings(calls) + ' time(s), the note shown ' + words(root).includes(note));
  check(chosenIn(tunerList(root)) === 'COM9' && !button(root, 'Connect').attrs.disabled, 'stopped: chosen ' + chosenIn(tunerList(root)) + ', Connect disabled ' + button(root, 'Connect').attrs.disabled);
  check(await press(root, 'Connect') && posts(calls, '/api/live/connect').length === 1 && posts(calls, '/api/live/connect')[0].port === 'COM9', 'stopped: sent ' + JSON.stringify(posts(calls, '/api/live/connect')));
  view.destroy();
}

// The controller on COM9, the port the tuner last answered on, is stopped
// before it has let go of COM9: its status says so (closing). The page
// lists the ports again; that list still marks COM9, chooses none and says
// why, and the tile says that COM9 is still being opened or closed. Once
// the program sends the status of the controller again without closing,
// the page lists the ports again: the note goes, COM9 is chosen, and
// Connect sends it.
{
  const started = 'COM9 is the port of the wideband controller, which is started on it, so it is not chosen for the tuner.';
  const held = 'COM9 is still being opened or closed for the wideband controller, which was stopped, so it is not chosen for the tuner.';
  const closing = 'COM9 is still being opened or closed. Until that has ended, it is not opened for the ECU, and the controller is not started on it again.';
  const note = 'The reading of COM9 had not ended 2 s after Stop: the port is closed as soon as the operating system lets go of it, and nothing more is read from it.';
  const marked = { ports: [sim, { ...usb('COM9'), wideband: true }, usb('COM7')], last: '' };
  const { root, calls, view, send } = await mount({ wideband: status({ port: 'COM9', seq: 5 }),
    lists: [{ ...marked, lastNote: started }, { ...marked, lastNote: held }, { ports: [sim, usb('COM9'), usb('COM7')], last: 'COM9' }] });
  await send(status({ state: 'stopped', port: 'COM9', note, closing: true, seq: 6 }));
  check(listings(calls) === 2 && words(root).includes(held) && !words(root).includes(started) && chosenIn(tunerList(root)) === '' && button(root, 'Connect').attrs.disabled,
    'closing: the ports were listed ' + listings(calls) + ' time(s), chosen ' + JSON.stringify(chosenIn(tunerList(root))) + ', the note shown ' + words(root).includes(held));
  check(texts(tile(root)).includes(closing) && texts(tile(root)).includes(note), 'closing: the tile says ' + JSON.stringify(texts(tile(root))));
  await send(status({ state: 'stopped', port: 'COM9', note, seq: 7 }));
  check(listings(calls) === 3 && !words(root).includes(held), 'let go: the ports were listed ' + listings(calls) + ' time(s), the note shown ' + words(root).includes(held));
  check(chosenIn(tunerList(root)) === 'COM9' && !button(root, 'Connect').attrs.disabled, 'let go: chosen ' + JSON.stringify(chosenIn(tunerList(root))) + ', Connect disabled ' + button(root, 'Connect').attrs.disabled);
  check(!texts(tile(root)).includes(closing) && texts(tile(root)).includes(note), 'let go: the tile says ' + JSON.stringify(texts(tile(root))));
  check(await press(root, 'Connect') && connects(calls).length === 1 && connects(calls)[0].port === 'COM9', 'let go: sent ' + JSON.stringify(connects(calls)));
  view.destroy();
}

// A list made before the controller was started, which does not mark its
// port: that port is not chosen for the tuner all the same. With only it
// and the simulated car listed, the simulated car is chosen.
{
  const { root, view } = await mount({ wideband: reading, lists: [{ ports: [sim, usb('COM7')], last: '' }] });
  check(chosenIn(tunerList(root)) === 'sim', 'only the controller port: chosen ' + chosenIn(tunerList(root)));
  const o = options(tunerList(root)).find((x) => x.attrs.value === 'COM7');
  check(o && o.attrs.disabled, 'only the controller port: COM7 can be chosen');
  view.destroy();
}

// COM7 is chosen for the tuner on this page, and then the controller is
// started on it: no port is shown as chosen, the page says why, and
// neither Connect button sends anything. Once the controller is stopped,
// COM7 is chosen again.
{
  const { root, calls, view, send } = await mount({ lists: [{ ports: [sim, usb('COM7'), usb('COM8')], last: '' }, { ports: [sim, usb('COM7'), usb('COM8')], last: 'COM7' }] });
  await choose(tunerList(root), 'COM7');
  check(chosenIn(tunerList(root)) === 'COM7', 'chosen by hand: ' + chosenIn(tunerList(root)));
  await send(status({ state: 'starting', note: 'Opening COM7.', seq: 1 }));
  check(chosenIn(tunerList(root)) === '', 'held: chosen ' + chosenIn(tunerList(root)));
  check(texts(root).includes('COM7 is the port of the wideband controller, which is started on it, so it is not chosen for the tuner.'), 'held: the page does not say why');
  check(!(await press(root, 'Connect')) && !(await press(root, 'Connect and record')) && connects(calls).length === 0, 'held: sent ' + JSON.stringify(connects(calls)));
  await send(status({ state: 'stopped', seq: 2 }));
  check(chosenIn(tunerList(root)) === 'COM7', 'stopped: chosen ' + chosenIn(tunerList(root)));
  check(await press(root, 'Connect') && connects(calls).length === 1 && connects(calls)[0].port === 'COM7', 'stopped: sent ' + JSON.stringify(connects(calls)));
  view.destroy();
}

process.exit(bad ? 1 : 0);
`

const pageWidebandStreamCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const [appPath, livePath] = process.argv.slice(2);
let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

const el = (tag, attrs, ...kids) => ({ tag, attrs: attrs || {}, kids: kids.flat(Infinity), append(...x) { this.kids.push(...x.flat(Infinity)); } });
const elements = {};
globalThis.document = { getElementById: (id) => (elements[id] ||= el('div', { id })), documentElement: { dataset: {} }, title: '' };
globalThis.window = { location: { hash: '' }, addEventListener() {}, dispatchEvent() {}, confirm: () => true };
globalThis.localStorage = { getItem: () => null, setItem() {} };
// The stream of the program: fire gives the page an event of the stream
// opened last.
const streams = [];
globalThis.EventSource = class {
  constructor(url) { this.url = url; this.listeners = {}; streams.push(this); }
  addEventListener(kind, fn) { (this.listeners[kind] ||= []).push(fn); }
};
const fire = (kind, data) => {
  const es = streams[streams.length - 1];
  for (const fn of es.listeners[kind] || []) fn(data === undefined ? { type: kind } : { type: kind, data: JSON.stringify(data) });
};

const wb = (seq, extra) => ({ state: 'reading', port: 'COM7', unit: 'lambda', value: 1, lambda: 1, atEnd: false, at: '2026-12-08T10:15:30.250+01:00', accepted: seq, rejected: 0, seq, ...extra });
const served = { live: { state: 'off', params: [], wideband: wb(5) }, logs: [], proposals: {}, draft: null, current: null };
const api = {
  token: 'key',
  get: async (path) => { if (path === '/api/state') return served; throw new Error('not asked for: ' + path); },
  post: async () => ({}),
  streamURL: () => '/api/live/stream?t=key',
};
const util = {
  h: el, clear(n) { n.kids = []; return n; }, add(n, k) { n.append(k); return n; }, icon() { return null; },
  fmtSig: (v) => String(v), fmtDuration: (s) => s + ' s', plural: (n, one) => n + ' ' + one + (n === 1 ? '' : 's'),
};
const view = (id) => ({ default: { id, title: id, mount() { return {}; } } });
const mocks = {
  './api.js': api, '../api.js': api, './util.js': util, '../util.js': util,
  './views/start.js': view('start'), './views/maps.js': view('maps'), './views/logs.js': view('logs'),
  './views/auto.js': view('auto'), './views/cruise.js': view('cruise'), './views/review.js': view('review'),
  '../charts.js': { sparkline() {} },
  '../recording-history.js': { recordingHistory: () => ({ panel: el('div'), saved() {}, destroy() {} }) },
};
// The Live screen itself is the page's own: it holds the rule.
const live = new vm.SourceTextModule(readFileSync(livePath, 'utf8'), { identifier: 'views/live.js' });
const mod = new vm.SourceTextModule(readFileSync(appPath, 'utf8'), { identifier: 'app.js' });
await mod.link(async (spec) => {
  if (spec === './views/live.js') return live;
  const obj = mocks[spec];
  if (!obj) throw new Error('unmocked import ' + spec);
  const keys = Object.keys(obj);
  return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
});
await mod.evaluate();
await tick();
const app = mod.namespace.app;
const seqOf = () => (app.wideband ? app.wideband.seq : null);

check(streams.length === 1, 'the stream is not opened');
check(seqOf() === 5, 'the state the page started with: ' + seqOf());
const passed = [];
app.onLive((kind, w) => { if (kind === 'wideband') passed.push(w.seq); });

// The first status of a stream is taken as it is, also with a smaller
// number: the program may have been started again.
fire('open');
fire('status', { state: 'off', params: [], wideband: wb(3) });
check(seqOf() === 3, 'the first status of the stream: ' + seqOf());

// A newer status of the controller is taken and passed on to the screen;
// an older one is not.
fire('wideband', wb(7));
fire('wideband', wb(6));
check(seqOf() === 7, 'after the statuses 7 and 6: ' + seqOf());
check(JSON.stringify(passed) === '[7]', 'passed on to the screen: ' + JSON.stringify(passed));

// A status of the link worked out before the latest change of the
// controller does not bring back its older status; a newer one is taken.
fire('status', { state: 'off', params: [], wideband: wb(4) });
check(seqOf() === 7, 'an older status of the link: ' + seqOf());
fire('status', { state: 'off', params: [], wideband: wb(9) });
check(seqOf() === 9, 'a newer status of the link: ' + seqOf());

// So does a state asked for before it.
app.setState({ ...served, live: { state: 'off', params: [], wideband: wb(8) } });
check(seqOf() === 9, 'an older state: ' + seqOf());
app.setState({ ...served, live: { state: 'off', params: [], wideband: wb(10, { state: 'stopped' }) } });
check(seqOf() === 10 && app.wideband.state === 'stopped', 'a newer state: ' + JSON.stringify(app.wideband));

// The stream is opened again, to a program that has started no controller
// since it was started again: none is shown, and the first status of a
// controller started then is taken.
fire('open');
fire('status', { state: 'off', params: [] });
check(app.wideband === null, 'after the stream was opened again: ' + JSON.stringify(app.wideband));
fire('wideband', wb(1));
check(seqOf() === 1, 'the first status of a controller after that: ' + seqOf());

process.exit(bad ? 1 : 0);
`

const pageWidebandPathsCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const [appPath, livePath] = process.argv.slice(2);
const appSrc = readFileSync(appPath, 'utf8');
const liveSrc = readFileSync(livePath, 'utf8');
let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };

// el stands in for an element. The text the page gives it, at once or
// later through textContent, is in attrs.text.
const el = (tag, attrs, ...kids) => ({
  tag, attrs: attrs || {}, kids: kids.flat(Infinity),
  append(...x) { this.kids.push(...x.flat(Infinity)); },
  get children() { return this.kids; }, remove() {},
  get textContent() { return this.attrs.text || ''; },
  set textContent(v) { this.attrs.text = v; },
});
const nodes = (n) => (n && typeof n === 'object' ? [n, ...(n.kids || []).flatMap(nodes)] : []);
// words is every text on the page: given as text, or added as a string.
const words = (root) => nodes(root).flatMap((n) => [n.attrs && n.attrs.text, ...(n.kids || []).filter((k) => typeof k === 'string')]).filter(Boolean);
globalThis.window = { location: { hash: '#live' }, addEventListener() {}, dispatchEvent() {}, confirm: () => true };
globalThis.localStorage = { getItem: () => null, setItem() {} };
globalThis.setInterval = () => 0;
globalThis.clearInterval = () => {};

// open opens the page afresh on the Live screen: app.js and the Live
// screen as they are, with the program's answers made up. served is the
// state the program gives; lists answers the lists of ports asked for, in
// order: the page asks for no more than those. The stream of the program
// is opened, and its first status is the one of the state.
async function open(served, lists) {
  const elements = {};
  const streams = [];
  const calls = [];
  globalThis.document = { getElementById: (id) => (elements[id] ||= el('div', { id })), documentElement: { dataset: {} }, title: '' };
  globalThis.EventSource = class {
    constructor(url) { this.url = url; this.listeners = {}; streams.push(this); }
    addEventListener(kind, fn) { (this.listeners[kind] ||= []).push(fn); }
  };
  const api = {
    token: 'key',
    get: async (path) => {
      calls.push(path);
      if (path === '/api/state') return served;
      if (path.startsWith('/api/live/ports')) {
        const next = lists.shift();
        if (!next) {
          check(false, 'the page asks for a list of ports the check does not expect: ' + path);
          throw new Error('no list for ' + path);
        }
        return next;
      }
      if (path.startsWith('/api/live/profiles')) return { profiles: [] };
      return {};
    },
    post: async () => ({}),
    streamURL: () => '/api/live/stream?t=key',
  };
  const util = {
    h: el, clear(n) { n.kids = []; return n; }, add(n, k) { n.append(k); return n; }, icon() { return null; },
    fmtSig: (v) => String(v), fmtDuration: (s) => s + ' s', plural: (n, one) => n + ' ' + one + (n === 1 ? '' : 's'),
  };
  const view = (id) => ({ default: { id, title: id, mount() { return {}; } } });
  const mocks = {
    './api.js': api, '../api.js': api, './util.js': util, '../util.js': util,
    './views/start.js': view('start'), './views/maps.js': view('maps'), './views/logs.js': view('logs'),
    './views/auto.js': view('auto'), './views/cruise.js': view('cruise'), './views/review.js': view('review'),
    '../charts.js': { sparkline() {} },
    '../recording-history.js': { recordingHistory: () => ({ panel: el('div'), saved() {}, destroy() {} }) },
  };
  const live = new vm.SourceTextModule(liveSrc, { identifier: 'views/live.js' });
  const mod = new vm.SourceTextModule(appSrc, { identifier: 'app.js' });
  await mod.link(async (spec) => {
    if (spec === './views/live.js') return live;
    const obj = mocks[spec];
    if (!obj) throw new Error('unmocked import ' + spec);
    const keys = Object.keys(obj);
    return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
  });
  await mod.evaluate();
  await tick();
  const app = mod.namespace.app;
  check(app.viewId === 'live', 'the Live screen is not shown');
  // fire gives the page an event of the stream opened last.
  const fire = async (kind, data) => {
    const es = streams[streams.length - 1];
    for (const fn of es.listeners[kind] || []) fn(data === undefined ? { type: kind } : { type: kind, data: JSON.stringify(data) });
    await tick();
  };
  await fire('open');
  await fire('status', served.live);
  const main = elements.main;
  const tunerList = () => nodes(main).find((n) => n.tag === 'select' && n.attrs['aria-label'] === 'Serial port');
  const chosen = () => {
    const o = (tunerList() ? tunerList().kids : []).find((k) => k && k.tag === 'option' && k.attrs.selected);
    return o ? o.attrs.value : '';
  };
  const listings = () => calls.filter((p) => p.startsWith('/api/live/ports')).length;
  const says = (text) => words(main).includes(text);
  // now describes the page, for a message.
  const now = () => 'listed ' + listings() + ' time(s), chosen ' + JSON.stringify(chosen()) + ', notes ' + JSON.stringify(words(main).filter((x) => x.includes('COM9')));
  return { app, fire, chosen, listings, says, now };
}

const usb = (name) => ({ name, detail: 'USB 0403:6001 FT232R USB UART', known: true });
const sim = { name: 'sim', detail: 'Simulated car', sim: true };
const wb = (seq, extra) => ({ state: 'reading', port: 'COM9', unit: 'lambda', atEnd: false, accepted: 0, rejected: 0, seq, ...extra });
const linkOff = (w) => ({ state: 'off', params: [], wideband: w });
const state = (w) => ({ live: linkOff(w), logs: [], proposals: {}, draft: null, current: null });
const startedNote = 'COM9 is the port of the wideband controller, which is started on it, so it is not chosen for the tuner.';
const heldNote = 'COM9 is still being opened or closed for the wideband controller, which was stopped, so it is not chosen for the tuner.';
const closingLine = 'COM9 is still being opened or closed. Until that has ended, it is not opened for the ECU, and the controller is not started on it again.';
const late = 'The reading of COM9 had not ended 5 s after Stop: the port is closed as soon as the operating system lets go of it, and nothing more is read from it.';
// The lists of the program: one that marks COM9 as the controller's, and
// one that chooses COM9, the port the tuner last answered on.
const marked = (lastNote) => ({ ports: [sim, { ...usb('COM9'), wideband: true }, usb('COM7')], last: '', lastNote });
const free = { ports: [sim, usb('COM9'), usb('COM7')], last: 'COM9' };

// The ways a newer status of the controller reaches the page.
const ways = {
  // in its own event;
  'its own event': async (p, w) => { await p.fire('wideband', w); },
  // first in a status of the link, before its own event, which then
  // changes nothing;
  'a status of the link': async (p, w) => { await p.fire('status', linkOff(w)); await p.fire('wideband', w); },
  // as the first status of a stream opened again, its own event missed;
  'a stream opened again': async (p, w) => { await p.fire('open'); await p.fire('status', linkOff(w)); },
  // in a state asked for (app.refresh), before its own event.
  'a state asked for': async (p, w) => { p.app.setState(state(w)); await tick(); await p.fire('wideband', w); },
};

for (const [way, give] of Object.entries(ways)) {
  // The controller on COM9, the port the tuner last answered on, is
  // started: no port is chosen, and the page says why.
  const p = await open(state(wb(5)), [marked(startedNote), marked(heldNote), free]);
  check(p.listings() === 1 && p.chosen() === '' && p.says(startedNote), way + ', started: ' + p.now());
  // It is stopped before it has let go of COM9 (closing): the ports are
  // listed again; that list chooses none, and says why.
  await give(p, wb(6, { state: 'stopped', note: late, closing: true }));
  check(p.listings() === 2 && p.chosen() === '' && p.says(heldNote) && !p.says(startedNote) && p.says(closingLine), way + ', stopped: ' + p.now());
  // It lets go of COM9: the ports are listed again, COM9 is chosen, and
  // the note and the line of the tile go.
  await give(p, wb(7, { state: 'stopped', note: late }));
  check(p.listings() === 3 && p.chosen() === 'COM9' && !p.says(heldNote) && !p.says(closingLine), way + ', let go: ' + p.now());
  // A status of the link that changes nothing of the controller does not
  // list them again.
  await p.fire('status', linkOff(wb(7, { state: 'stopped', note: late })));
  check(p.listings() === 3, way + ', the same status again: ' + p.now());
}

// The page has the controller on COM9 started, and the stream is opened
// again: its first status says that a controller is started on COM10. The
// one on COM9 was stopped meanwhile, and has let go of COM9: the ports are
// listed again, and COM9 is chosen. A newer status of the one on COM10,
// with a reading, does not list them again.
{
  const p = await open(state(wb(5)), [marked(startedNote), { ports: [sim, usb('COM9'), { ...usb('COM10'), wideband: true }, usb('COM7')], last: 'COM9' }]);
  await p.fire('open');
  await p.fire('status', linkOff(wb(9, { port: 'COM10' })));
  check(p.listings() === 2 && p.chosen() === 'COM9' && !p.says(startedNote), 'started on COM10 since: ' + p.now());
  await p.fire('wideband', wb(10, { port: 'COM10', value: 0.98, lambda: 0.98, accepted: 1 }));
  check(p.listings() === 2, 'a reading on COM10: ' + p.now());
}

// The controller on COM9 was stopped while it held COM9 (closing). A
// status of the link says that a controller was started since on COM10:
// that tells only that one was started, and nothing of COM9; the ports
// are not listed again, and the note stays. Once the one on COM10 is
// stopped, they are, and COM9 is chosen.
{
  const p = await open(state(wb(6, { state: 'stopped', note: late, closing: true })), [marked(heldNote), free]);
  check(p.listings() === 1 && p.chosen() === '' && p.says(heldNote) && p.says(closingLine), 'closing: ' + p.now());
  await p.fire('status', linkOff(wb(8, { port: 'COM10', state: 'starting', note: 'Opening COM10.' })));
  check(p.listings() === 1 && p.says(heldNote) && !p.says(closingLine), 'started on COM10: ' + p.now());
  await p.fire('status', linkOff(wb(9, { port: 'COM10', state: 'stopped' })));
  check(p.listings() === 2 && p.chosen() === 'COM9' && !p.says(heldNote), 'stopped on COM10: ' + p.now());
}

process.exit(bad ? 1 : 0);
`
