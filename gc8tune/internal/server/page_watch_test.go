package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Line 23bq of WORKLOG.md (Codex's PR 29), on the Start screen: a change to
// the log folder or its switch that the program refuses because another
// request changed them meanwhile shows the folder in use in the folder
// field, in place of what was typed there, and asks for the folder's list
// again; an answer about the folder's list that comes back after a newer
// one is dropped; and the list of one folder is not shown under another.
// (Needs node; skipped without it.)
func TestStartScreenFollowsTheFolderInUse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	view, err := filepath.Abs(filepath.Join("web", "js", "views", "start.js"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "watch_check.mjs")
	if err := os.WriteFile(script, []byte(pageWatchCheck), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--experimental-vm-modules", "--no-warnings", script, view).CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

const pageWatchCheck = `
import vm from 'node:vm';
import { readFileSync } from 'node:fs';

const src = readFileSync(process.argv[2], 'utf8');
globalThis.document = { activeElement: null };
globalThis.window = { confirm: () => true };

const el = (tag, attrs, ...kids) => {
  const n = { tag, attrs: attrs || {}, kids: kids.flat(Infinity),
    append(...x) { this.kids.push(...x.flat(Infinity)); },
    addEventListener() {}, classList: { add() {}, remove() {} }, focus() {}, click() {} };
  if (n.attrs.value !== undefined) n.value = n.attrs.value;
  return n;
};
const nodes = (n) => (n && typeof n === 'object' ? [n, ...(n.kids || []).flatMap(nodes)] : []);
const texts = (root) => nodes(root).map((n) => n.attrs && n.attrs.text).filter(Boolean);
const tick = async () => { for (let i = 0; i < 20; i++) await new Promise((r) => setImmediate(r)); };
const later = () => { let resolve; const p = new Promise((r) => { resolve = r; }); return { p, resolve }; };

let bad = 0;
const check = (ok, what) => { if (!ok) { bad++; console.log('WRONG: ' + what); } };

const stateOf = (dir, on) => ({ current: null, reference: null, logs: [], dataDir: '/data', clockList: null, watch: { dir, on, exists: true } });
const listOf = (dir, ...names) => ({ watch: { dir }, files: names.map((name) => ({ name, size: 10, modified: '2026-12-07T00:00:00Z', open: false })) });

// mount opens the Start screen. Every GET of the folder's list waits until
// the test answers it; post is the answer to a change of the folder.
async function mount(state, post) {
  const calls = [];
  const gets = [];
  const api = {
    get: (path) => { calls.push(['GET', path]); const d = later(); gets.push(d); return d.p; },
    post: async (path, body) => { calls.push(['POST', path, body]); return post(body); },
    upload: async () => null,
  };
  const mocks = {
    '../api.js': api,
    '../util.js': {
      h: el, clear(n) { n.kids = []; }, add(n, k) { n.append(k); }, icon() { return null; }, tuneKey() { return el('span'); },
      fmtDuration: (s) => s + ' s', fmtBytes: (b) => b + ' B', plural: (n, one) => n + ' ' + one + (n === 1 ? '' : 's'),
    },
  };
  const mod = new vm.SourceTextModule(src, { identifier: 'start.js' });
  await mod.link(async (spec) => {
    const obj = mocks[spec];
    if (!obj) throw new Error('unmocked import ' + spec);
    const keys = Object.keys(obj);
    return new vm.SyntheticModule(keys, function () { for (const k of keys) this.setExport(k, obj[k]); });
  });
  await mod.evaluate();
  const app = {
    state, memory: {}, view: null, toasts: [],
    toast(kind, msg) { this.toasts.push([kind, msg]); },
    // As app.js does: a step refused because the screen is out of date
    // draws the state the answer carries, then says so.
    async run(fn) {
      try { return await fn(); } catch (e) {
        if (e.stale) {
          if (e.state) this.setState(e.state);
          if (this.view && this.view.stale) this.view.stale();
          this.toast('warn', e.message);
          return undefined;
        }
        this.toast('danger', e.message);
        return undefined;
      }
    },
    setState(st) { if (!st) return; this.state = st; if (this.view && this.view.update) this.view.update(); },
    go() {},
  };
  const root = el('root');
  app.view = mod.namespace.default.mount(root, app);
  await tick();
  return { root, app, calls, gets };
}

const field = (root) => nodes(root).find((n) => n.tag === 'input' && n.attrs['aria-label'] === 'Folder with data logs');
const useButton = (root) => nodes(root).find((n) => n.tag === 'button' && n.attrs.text === 'Use this folder');

// 1. A folder typed and chosen while another window chose another one.
{
  const refusal = 'The log folder or its switch was changed by another request.';
  const { root, app, calls, gets } = await mount(stateOf('/logs/a', false), () => {
    const e = new Error(refusal);
    e.stale = true;
    e.state = stateOf('/logs/b', true);
    throw e;
  });
  gets[0].resolve(listOf('/logs/a', 'a.csv'));
  await tick();
  const typed = field(root);
  typed.value = '/logs/typed';
  typed.attrs.on.input({ target: typed });
  await useButton(root).attrs.on.click();
  await tick();
  check(field(root).value === '/logs/b', 'after the refusal the folder field shows ' + field(root).value + ', want the folder in use, /logs/b');
  const post = calls.findIndex((c) => c[0] === 'POST');
  check(post >= 0 && calls.slice(post + 1).some((c) => c[0] === 'GET' && c[1] === '/api/watch'), 'the list of the folder is asked for again after the refusal: ' + JSON.stringify(calls));
  check(app.toasts.some(([kind, msg]) => kind === 'warn' && msg === refusal), 'the refusal is said: ' + JSON.stringify(app.toasts));
  check(!texts(root).includes('a.csv'), 'the list of the folder before is shown under the folder in use');
  gets[gets.length - 1].resolve(listOf('/logs/b', 'b.csv'));
  await tick();
  check(texts(root).includes('b.csv'), 'the list of the folder in use is shown once it comes');
}

// 2. Two looks at the folder's list, answered newest first.
{
  const { root, app, gets } = await mount(stateOf('/logs/a', true), () => stateOf('/logs/a', true));
  app.view.folderChanged();
  await tick();
  check(gets.length === 2, 'two looks at the list, got ' + gets.length);
  gets[1].resolve(listOf('/logs/a', 'new.csv'));
  await tick();
  gets[0].resolve(listOf('/logs/a', 'old.csv'));
  await tick();
  check(texts(root).includes('new.csv') && !texts(root).includes('old.csv'), 'the newer list is kept: ' + JSON.stringify(texts(root).filter((t) => t.endsWith('.csv'))));
}

// 3. The folder was changed in another window before the list came.
{
  const { root, gets } = await mount(stateOf('/logs/b', false), () => stateOf('/logs/b', false));
  gets[0].resolve(listOf('/logs/a', 'a.csv'));
  await tick();
  check(!texts(root).includes('a.csv'), 'the list of /logs/a is shown under /logs/b');
}

if (bad) console.log(bad + ' wrong');
process.exit(bad ? 1 : 0);
`
