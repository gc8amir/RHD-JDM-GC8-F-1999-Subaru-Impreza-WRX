// A real browser exercises the converter against the real local server.
// All fixtures are invented by the Go tests; no vendor data or adapter is used.
//
//   go build -o /tmp/gc8tune-check ./cmd/gc8tune
//   GC8_WRITE_CONVERTER_FIXTURE_DIR=/tmp/converter-fixtures go test ./internal/server -run '^TestWriteConverterBrowserFixtures$'
//   node internal/server/checks/converter.cjs /tmp/gc8tune-check /tmp/converter-fixtures
//
// Requires Node, Playwright and Chromium. CHROMIUM may name an existing browser.
const { chromium } = require('playwright');
const { spawn } = require('node:child_process');
const crypto = require('node:crypto');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const zlib = require('node:zlib');
const assert = require('node:assert/strict');

const [binary, fixtureDir] = process.argv.slice(2);
if (!binary || !fixtureDir) throw new Error('usage: converter.cjs <gc8tune binary> <fixture directory>');
const TOKEN = 'converter-browser-fixture';
const fixtures = (name) => path.resolve(fixtureDir, name);
const sha256 = (bytes) => crypto.createHash('sha256').update(bytes).digest('hex');
let checks = 0;
function check(condition, description) {
  assert.ok(condition, description);
  checks++;
  console.log(`PASS ${description}`);
}

// Read the ordinary non-ZIP64 archives emitted by this application. This is
// an independent test reader using Node's built-in inflater, not production
// conversion code or a system unzip command.
function zipFiles(bytes) {
  let end = bytes.length - 22;
  while (end >= 0 && bytes.readUInt32LE(end) !== 0x06054b50) end--;
  assert.ok(end >= 0, 'ZIP end record');
  const count = bytes.readUInt16LE(end + 10);
  let at = bytes.readUInt32LE(end + 16);
  const out = new Map();
  for (let i = 0; i < count; i++) {
    assert.equal(bytes.readUInt32LE(at), 0x02014b50, 'ZIP central entry');
    const method = bytes.readUInt16LE(at + 10);
    const size = bytes.readUInt32LE(at + 20);
    const nameLength = bytes.readUInt16LE(at + 28);
    const extraLength = bytes.readUInt16LE(at + 30);
    const commentLength = bytes.readUInt16LE(at + 32);
    const local = bytes.readUInt32LE(at + 42);
    const name = bytes.subarray(at + 46, at + 46 + nameLength).toString('utf8');
    assert.equal(bytes.readUInt32LE(local), 0x04034b50, 'ZIP local entry');
    const start = local + 30 + bytes.readUInt16LE(local + 26) + bytes.readUInt16LE(local + 28);
    const compressed = bytes.subarray(start, start + size);
    assert.ok(method === 0 || method === 8, 'supported test ZIP method');
    assert.ok(!out.has(name), 'unique ZIP entry');
    out.set(name, method === 8 ? zlib.inflateRawSync(compressed) : compressed);
    at += 46 + nameLength + extraLength + commentLength;
  }
  return out;
}

async function start() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gc8-converter-browser-'));
  const proc = spawn(path.resolve(binary), ['-addr', '127.0.0.1:0', '-data', path.join(dir, 'data'), '-logs', path.join(dir, 'logs'), '-token', TOKEN, '-no-browser'], { stdio: ['ignore', 'pipe', 'pipe'] });
  const base = await new Promise((resolve, reject) => {
    let text = '';
    const timeout = setTimeout(() => reject(new Error('server startup timed out')), 15000);
    const capture = (chunk) => {
      text += chunk.toString();
      const found = /http:\/\/127\.0\.0\.1:\d+/.exec(text);
      if (found) { clearTimeout(timeout); resolve(found[0]); }
    };
    proc.stdout.on('data', capture);
    proc.stderr.on('data', capture);
    proc.once('error', (e) => { clearTimeout(timeout); reject(e); });
    proc.once('exit', (code) => { clearTimeout(timeout); reject(new Error(`server exited ${code}: ${text}`)); });
  });
  return { base, stop: () => proc.kill(), dir };
}

(async () => {
  const server = await start();
  let browser;
  try {
    browser = await chromium.launch(process.env.CHROMIUM ? { executablePath: process.env.CHROMIUM } : {});
    const context = await browser.newContext({ viewport: { width: 1440, height: 1000 }, acceptDownloads: true });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', (e) => errors.push(e.message));
    const input = (name) => page.getByLabel(name, { exact: true });
    const preview = () => page.getByRole('button', { name: 'Preview changed cells', exact: true });
    const reviewHeading = () => page.getByRole('heading', { name: '4. Review and return to Lambda', exact: true });
    const ack = () => page.getByRole('checkbox', { name: 'I have reviewed the complete change list, static map findings, and conversion notes for these files.', exact: true });
    const importButton = () => page.getByRole('button', { name: 'Download tune + report ZIP', exact: true });
    const waitReview = () => reviewHeading().waitFor({ state: 'visible' });

    await page.goto(`${server.base}/?t=${TOKEN}#convert`);
    await page.getByRole('heading', { name: 'Converter', exact: true }).waitFor();
    check(await page.getByRole('button', { name: 'Converter', exact: true }).getAttribute('aria-current') === 'page', 'Converter is a real navigation tab');
    check((await page.locator('#main').textContent()).includes('not a native ECU ROM'), 'synthetic workspace label is visible');

    await input('Source Lambda .tune').setInputFiles(fixtures('source.tune'));
    const exporting = page.waitForEvent('download');
    await page.getByRole('button', { name: 'Export workspace ZIP', exact: true }).click();
    const workspaceDownload = await exporting;
    const exported = zipFiles(fs.readFileSync(await workspaceDownload.path()));
    check(workspaceDownload.suggestedFilename() === 'gc8tune-editor-workspace.zip', 'export downloads the workspace ZIP');
    check(exported.get('source.tune').equals(fs.readFileSync(fixtures('source.tune'))) && exported.has('romraider.xml') && exported.has('ecuflash.xml'), 'browser export retains the exact source and both XML definitions');

    await input('Original workspace ZIP').setInputFiles(fixtures('workspace.zip'));
    await input('Edited workspace BIN').setInputFiles(fixtures('workspace.bin'));
    await preview().click();
    await waitReview();
    check((await page.locator('#main').textContent()).includes('No values differ.'), 'unchanged BIN shows a zero-change review');
    check(await importButton().isDisabled(), 'download is disabled until review confirmation');
    await ack().check();
    const importing = page.waitForEvent('download');
    await importButton().click();
    const returned = await importing;
    const result = zipFiles(fs.readFileSync(await returned.path()));
    check(returned.suggestedFilename() === 'gc8tune-converted-tune.zip', 'return downloads the tune and report ZIP');
    check(result.get('converted.tune').equals(fs.readFileSync(fixtures('source.tune'))), 'no-edit browser round trip is byte-for-byte identical');
    const report = JSON.parse(result.get('conversion-review.json').toString('utf8'));
    check(report.changes.length === 0 && report.outputSHA256 === sha256(result.get('converted.tune')) && result.has('README.txt'), 'browser result includes a bound report and instructions');
    await page.getByText('Tune and report ZIP prepared for download.', { exact: false }).waitFor();
    check(!(await ack().isChecked()), 'confirmation clears after a download');

    await input('Edited workspace BIN').setInputFiles(fixtures('edited.bin'));
    check(await reviewHeading().count() === 0, 'changing a file clears the old preview');
    await preview().click();
    await waitReview();
    check(await page.getByRole('region', { name: 'Converted cell changes', exact: true }).locator('tbody tr').count() === 1, 'one edited cell appears in the full change table');
    check((await page.locator('#main').textContent()).includes('Static map checks'), 'static findings are shown beside the changes');
    await ack().check();
    await input('Edited workspace BIN').setInputFiles(fixtures('edited-other.bin'));
    check(await reviewHeading().count() === 0 && await ack().count() === 0 && await importButton().count() === 0, 'changed input invalidates preview, confirmation and download together');

    let release;
    let held;
    const started = new Promise((resolve) => { held = resolve; });
    const pending = new Promise((resolve) => { release = resolve; });
    await page.route('**/api/convert/inspect', async (route) => {
      const response = await route.fetch();
      held();
      await pending;
      try { await route.fulfill({ response }); } catch (e) { /* an intentionally cancelled request */ }
    });
    await preview().click();
    await started;
    await input('Edited workspace BIN').setInputFiles(fixtures('edited.bin'));
    release();
    await page.waitForTimeout(100);
    check(await reviewHeading().count() === 0 && await importButton().count() === 0, 'a late preview cannot restore the review for an older input');
    await page.unroute('**/api/convert/inspect');

    // A chosen filename is file data, never HTML. It stays visible as text.
    const trickyName = '<img src=x onerror=alert(1)>.zip';
    await input('Original workspace ZIP').setInputFiles({ name: trickyName, mimeType: 'application/zip', buffer: fs.readFileSync(fixtures('workspace.zip')) });
    check((await page.locator('#main').textContent()).includes(trickyName) && await page.locator('#main img').count() === 0, 'uploaded filenames render as text');
    await preview().click();
    await waitReview();
    await ack().check();
    await page.getByRole('button', { name: 'Start', exact: true }).click();
    await page.getByRole('button', { name: 'Converter', exact: true }).click();
    await waitReview();
    check(!(await ack().isChecked()) && await importButton().isDisabled(), 'leaving and returning to Converter requires fresh confirmation');
    check(errors.length === 0, `no JavaScript errors (${errors.join('; ')})`);
    console.log(`${checks}/${checks} converter browser checks passed`);
  } finally {
    if (browser) await browser.close();
    server.stop();
  }
})().catch((error) => { console.error(error); process.exitCode = 1; });
