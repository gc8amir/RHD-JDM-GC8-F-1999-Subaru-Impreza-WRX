// Exercise the actual converter view and DOM helpers against the real local
// API, with small DOM doubles. This is a state/lifecycle check, NOT a browser
// rendering or accessibility test. converter.cjs is the real-browser check.
//
// Use the same binary and invented fixtures documented in converter.cjs:
//   node --experimental-vm-modules internal/server/checks/converter-state.cjs <binary> <fixture directory>
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const vm = require('node:vm');
const { spawn } = require('node:child_process');
const { inflateRawSync } = require('node:zlib');

const [binary, fixtureDir] = process.argv.slice(2);
if (!binary || !fixtureDir) throw new Error('usage: converter-state.cjs <binary> <fixture directory>');
const TOKEN = 'converter-state-fixture';
let count = 0;
const check = (value, message) => { assert.ok(value, message); count++; console.log(`PASS ${message}`); };
const deferred = () => { let resolve; const promise = new Promise((r) => { resolve = r; }); return { promise, resolve }; };

class DOMNode {
  constructor(tag, text = '') {
    this.tagName = tag ? tag.toUpperCase() : '';
    this.children = [];
    this.parentNode = null;
    this.attributes = {};
    this.events = {};
    this.style = {};
    this.dataset = {};
    this.disabled = this.checked = this.hidden = this.selected = false;
    this.value = this.className = '';
    this.files = [];
    this.text = text;
  }
  get textContent() { return this.text + this.children.map((n) => n.textContent).join(''); }
  set textContent(text) { this.text = String(text); this.children = []; }
  get firstChild() { return this.children[0] || null; }
  set innerHTML(_) { throw new Error('Untrusted UI text must not be inserted as HTML'); }
  append(...nodes) {
    for (let node of nodes) {
      if (!(node instanceof DOMNode)) node = new DOMNode('', String(node));
      node.parentNode = this;
      this.children.push(node);
    }
  }
  removeChild(node) { this.children.splice(this.children.indexOf(node), 1); node.parentNode = null; }
  remove() { if (this.parentNode) this.parentNode.removeChild(this); }
  setAttribute(name, value) {
    this.attributes[name] = String(value);
    if (name === 'value') this.value = String(value);
  }
  addEventListener(name, fn) { (this.events[name] || (this.events[name] = [])).push(fn); }
  async fire(name) { for (const fn of this.events[name] || []) await fn({ target: this }); }
  async click() {
    if (this.disabled) return;
    if (this.tagName === 'A') downloads.push({ name: this.attributes.download, blob: objectURLs.get(this.attributes.href) });
    await this.fire('click');
  }
}
const downloads = [];
const objectURLs = new Map();
const document = {
  body: new DOMNode('body'),
  createElement: (name) => new DOMNode(name),
  createElementNS: (_, name) => new DOMNode(name),
  createTextNode: (text) => new DOMNode('', String(text)),
};
function* nodes(root) { yield root; for (const child of root.children) yield* nodes(child); }
const find = (host, predicate) => [...nodes(host)].find(predicate);
const button = (host, text) => find(host, (n) => n.tagName === 'BUTTON' && n.textContent === text);
const input = (host, label) => find(host, (n) => n.tagName === 'INPUT' && n.attributes['aria-label'] === label);
const checkbox = (host) => find(host, (n) => n.tagName === 'INPUT' && n.attributes.type === 'checkbox');

// Independent reader for the generated non-ZIP64 archives, using only Node.
function readZIP(bytes) {
  let end = bytes.length - 22;
  while (end >= 0 && bytes.readUInt32LE(end) !== 0x06054b50) end--;
  assert.ok(end >= 0);
  let at = bytes.readUInt32LE(end + 16);
  const out = new Map();
  for (let i = 0; i < bytes.readUInt16LE(end + 10); i++) {
    assert.equal(bytes.readUInt32LE(at), 0x02014b50);
    const nameSize = bytes.readUInt16LE(at + 28);
    const name = bytes.subarray(at + 46, at + 46 + nameSize).toString();
    const local = bytes.readUInt32LE(at + 42);
    const from = local + 30 + bytes.readUInt16LE(local + 26) + bytes.readUInt16LE(local + 28);
    const compressed = bytes.subarray(from, from + bytes.readUInt32LE(at + 20));
    const method = bytes.readUInt16LE(at + 10);
    assert.ok(method === 0 || method === 8);
    out.set(name, method === 8 ? inflateRawSync(compressed) : compressed);
    at += 46 + nameSize + bytes.readUInt16LE(at + 30) + bytes.readUInt16LE(at + 32);
  }
  return out;
}

async function run() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gc8-converter-state-'));
  const proc = spawn(path.resolve(binary), ['-addr', '127.0.0.1:0', '-data', path.join(dir, 'data'), '-logs', path.join(dir, 'logs'), '-token', TOKEN, '-no-browser'], { stdio: ['ignore', 'pipe', 'pipe'] });
  try {
    const base = await new Promise((resolve, reject) => {
      let text = '';
      const timeout = setTimeout(() => reject(new Error('server did not start')), 10000);
      const read = (chunk) => {
        text += chunk;
        const url = /http:\/\/127\.0\.0\.1:\d+/.exec(text);
        if (url) { clearTimeout(timeout); resolve(url[0]); }
      };
      proc.stdout.on('data', read);
      proc.stderr.on('data', read);
      proc.once('error', (e) => { clearTimeout(timeout); reject(e); });
      proc.once('exit', (code) => { clearTimeout(timeout); reject(new Error(`server exited ${code}: ${text}`)); });
    });
    let hold = null;
    const context = vm.createContext({
      document, Node: DOMNode, File, Blob, FormData, AbortController, console, setTimeout,
      URL: {
        createObjectURL(blob) { const key = `blob:test-${objectURLs.size}`; objectURLs.set(key, blob); return key; },
        revokeObjectURL(url) { objectURLs.delete(url); },
      },
      fetch: async (endpoint, options) => {
        const gate = hold && endpoint.endsWith('/inspect') ? hold : null;
        // Deliberately deliver a late response despite cancellation: the
        // generation check must protect the UI independently of AbortController.
        const response = await fetch(base + endpoint, gate ? { ...options, signal: undefined } : options);
        if (gate) { gate.started.resolve(); await gate.release.promise; }
        return response;
      },
    });
    const api = new vm.SyntheticModule(['token'], function () { this.setExport('token', TOKEN); }, { context });
    const util = new vm.SourceTextModule(fs.readFileSync(path.join(__dirname, '../web/js/util.js'), 'utf8'), { context });
    const view = new vm.SourceTextModule(fs.readFileSync(path.join(__dirname, '../web/js/views/convert.js'), 'utf8'), { context });
    await view.link((specifier) => specifier.endsWith('api.js') ? api : util);
    await view.evaluate();
    const host = document.createElement('main');
    const app = { memory: {} };
    let mounted = view.namespace.default.mount(host, app);
    const choose = async (label, name, shownName = name) => {
      const el = input(host, label);
      assert.ok(el, `input ${label}`);
      el.files = [new File([fs.readFileSync(path.join(fixtureDir, name))], shownName)];
      await el.fire('change');
    };
    const preview = async () => { await button(host, 'Preview changed cells').click(); assert.ok(app.memory.convert.review, host.textContent); };
    const confirm = async () => { const el = checkbox(host); el.checked = true; await el.fire('change'); };

    check(host.textContent.includes('not a native ECU ROM'), 'workspace label is rendered by the actual view');
    await choose('Source Lambda .tune', 'source.tune');
    await button(host, 'Export workspace ZIP').click();
    check(downloads.length === 1 && downloads[0].name === 'gc8tune-editor-workspace.zip', 'actual view exports through the real HTTP API');
    const exported = readZIP(Buffer.from(await downloads[0].blob.arrayBuffer()));
    check(exported.get('source.tune').equals(fs.readFileSync(path.join(fixtureDir, 'source.tune'))) && exported.has('romraider.xml') && exported.has('ecuflash.xml'), 'export download contains exact source and both editor definitions');

    await choose('Original workspace ZIP', 'workspace.zip');
    await choose('Edited workspace BIN', 'workspace.bin');
    await preview();
    check(app.memory.convert.review.changes.length === 0 && host.textContent.includes('No values differ.'), 'unchanged input has an explicit zero-change review');
    check(button(host, 'Download tune + report ZIP').disabled, 'confirmation is required before download');
    await confirm();
    await button(host, 'Download tune + report ZIP').click();
    check(downloads.length === 2 && downloads[1].name === 'gc8tune-converted-tune.zip', 'confirmed review produces a result download');
    const result = readZIP(Buffer.from(await downloads[1].blob.arrayBuffer()));
    check(result.get('converted.tune').equals(fs.readFileSync(path.join(fixtureDir, 'source.tune'))) && result.has('conversion-review.json'), 'no-edit UI/API round trip preserves every source byte');
    check(!app.memory.convert.ack && button(host, 'Download tune + report ZIP').disabled, 'successful download clears confirmation');

    await choose('Edited workspace BIN', 'edited.bin');
    check(!app.memory.convert.review && !checkbox(host), 'changing input clears review and confirmation');
    await preview();
    check(app.memory.convert.review.changes.length === 1 && host.textContent.includes('maf_bias') && host.textContent.includes('Static map checks'), 'changed-cell table and static findings render');
    await confirm();
    await choose('Edited workspace BIN', 'edited-other.bin');
    check(!app.memory.convert.review && !app.memory.convert.ack && !button(host, 'Download tune + report ZIP'), 'a different edited file cannot reuse approval or download');

    hold = { started: deferred(), release: deferred() };
    const pending = button(host, 'Preview changed cells').click();
    await hold.started.promise;
    await choose('Edited workspace BIN', 'edited.bin');
    hold.release.resolve();
    await pending;
    hold = null;
    check(!app.memory.convert.review && !button(host, 'Download tune + report ZIP'), 'late response cannot recreate a stale review even if cancellation is ignored');

    const trickyName = '<img src=x onerror=alert(1)>.zip';
    await choose('Original workspace ZIP', 'workspace.zip', trickyName);
    check(host.textContent.includes(trickyName) && !find(host, (n) => n.tagName === 'IMG'), 'filename is inserted as text through actual DOM helpers');
    await preview();
    await confirm();
    mounted.destroy();
    host.children = [];
    mounted = view.namespace.default.mount(host, app);
    check(!app.memory.convert.ack && button(host, 'Download tune + report ZIP').disabled, 'remounting retains files but requires new confirmation');
    mounted.destroy();
    console.log(`${count}/${count} UI state/API checks passed with DOM doubles; browser rendering was not tested`);
  } finally {
    proc.kill();
  }
}
run().catch((err) => { console.error(err); process.exitCode = 1; });
