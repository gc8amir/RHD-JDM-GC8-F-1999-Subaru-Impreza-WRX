package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Line 23br of WORKLOG.md: on a link that reads every standard value the
// ECU offered when it started, the button that reads them all is switched
// off and says so only while the ECU offers nothing the link does not
// read. Where it offers more since the link came back (notRead in the
// status), the button reads them all, in a new connection, and says that
// it ends a running recording first. (Needs node; skipped without it.)
func TestReadAllIsOfferedOnceTheECUOffersAValueTheLinkDoesNotRead(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	view, err := filepath.Abs(filepath.Join("web", "js", "views", "live.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "read_all_check.mjs")
	if err := os.WriteFile(script, []byte(pageReadAllCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, view).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pageReadAllCheck = `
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

// mount opens the page while the link is up with the status live.
async function mount(live) {
  const calls = [];
  const api = {
    get: async (path) => {
      calls.push(['GET', path]);
      if (path.startsWith('/api/live/ports')) return { ports: [{ name: 'COM7', detail: '' }], last: 'COM7' };
      if (path.startsWith('/api/live/profiles')) return { profiles: [] };
      return {};
    },
    post: async (path, body) => {
      calls.push(['POST', path, body]);
      return { ...live, notRead: [] };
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
    memory: {}, state: { live, current: null },
    liveSample: null, onLive() { return () => {}; },
    toast() {}, run: async (f) => { try { return await f(); } catch (e) { return null; } },
    refresh: async () => {}, setState() {}, go() {},
  };
  const root = el('root');
  mod.namespace.default.mount(root, app);
  await tick();
  return { root, calls };
}

const rpm = { id: 'rpm', name: 'Engine speed', units: 'rpm' };
const volts = { id: 'maf_v', name: 'MAF sensor voltage', units: 'V' };
const up = (over) => ({ state: 'on', port: 'COM7', profile: 'all-supported', params: [rpm], available: [rpm, volts], polls: 3, rate: 2, ...over });
const readAll = (root) => nodes(root).find((n) => n.tag === 'button' && /ECU-advertised standard channels$/.test(n.attrs.text || ''));
const hint = 'Includes every standard channel this app defines and the ECU advertised when the link started. Tuning analyses still require verified measurements.';

for (const [what, live, text, disabled] of [
  ['every value offered is read', up({}), 'Reading all ECU-advertised standard channels', true],
  ['the ECU offers the voltage since the link came back', up({ notRead: ['maf_v'] }), 'Read all ECU-advertised standard channels', false],
  ['the same, while a recording runs', up({ notRead: ['maf_v'], recording: true }), 'End recording and read all ECU-advertised standard channels', false],
  ['another profile', up({ profile: '' }), 'Read all ECU-advertised standard channels', false],
]) {
  const { root, calls } = await mount(live);
  const b = readAll(root);
  check(b && b.attrs.text === text, what + ': the button says ' + (b && b.attrs.text) + ', want ' + text);
  check(b && !!b.attrs.disabled === disabled, what + ': the button is ' + (b && b.attrs.disabled ? 'off' : 'on'));
  check(texts(root).includes(hint) === (live.profile === 'all-supported'), what + ': the note on the profile');
  if (b && !b.attrs.disabled) {
    await b.attrs.on.click();
    await tick();
    const sent = calls.filter((c) => c[0] === 'POST' && c[1] === '/api/live/connect').map((c) => c[2]);
    check(sent.length === 1 && sent[0].port === 'COM7' && sent[0].profile === 'all-supported', what + ': sent ' + JSON.stringify(sent));
  }
}

if (bad) console.log(bad + ' wrong');
// The page keeps a timer for the age of the last scan while the link is up.
process.exit(bad ? 1 : 0);
`
