// Checks of work item 1 of the outside review of 2026-12-06, made in a real
// browser against the real program. No car, no adapter, no vendor file: the
// tune is the made-up one the Go tests work with.
//
//   go build -o /tmp/gc8tune-check ./cmd/gc8tune
//   GC8_WRITE_PLAIN_TUNE=/tmp/plain.tune go test ./internal/server -run TestWritePlainTune
//   node docs/reviews/2026-12-06-chatgpt/checks/work_item_1.cjs /tmp/gc8tune-check /tmp/plain.tune
//
// Needs Node with Playwright and a Chromium (CHROMIUM=/path/to/chromium names
// one that Playwright did not install itself). Ends with the number of
// checks that failed as its exit code.
const { chromium } = require('playwright');
const { spawn } = require('child_process');
const crypto = require('crypto');
const fs = require('fs');
const os = require('os');
const path = require('path');

const [binary, plainPath] = process.argv.slice(2);
if (!binary || !plainPath) { console.error('usage: node work_item_1.cjs <gc8tune binary> <plain tune>'); process.exit(2); }
const TOKEN = 'fixture';
const sha256 = (buf) => crypto.createHash('sha256').update(buf).digest('hex');
let failures = 0; let checks = 0;
const ok = (cond, what) => { checks++; if (cond) console.log('  ok  ', what); else { failures++; console.log('  FAIL', what); } };
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

function start() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gc8-check-'));
  const proc = spawn(path.resolve(binary), ['-addr', '127.0.0.1:0', '-data', path.join(dir, 'data'), '-logs', path.join(dir, 'logs'), '-token', TOKEN, '-no-browser'], { stdio: ['ignore', 'pipe', 'inherit'] });
  return new Promise((resolve, reject) => {
    let seen = '';
    const t = setTimeout(() => reject(new Error('the program did not print its address')), 10000);
    proc.stdout.on('data', (d) => {
      seen += d;
      const m = /http:\/\/127\.0\.0\.1:\d+/.exec(seen);
      if (m) { clearTimeout(t); resolve({ base: m[0], dir, stop: () => proc.kill() }); }
    });
    proc.on('exit', (code) => reject(new Error('the program ended with ' + code)));
  });
}

(async () => {
  const { base, stop } = await start();
  const call = async (method, p, body, extra) => {
    const headers = { 'X-GC8-Token': TOKEN, ...(extra || {}) };
    let data;
    if (Buffer.isBuffer(body)) { data = body; headers['Content-Type'] = 'application/octet-stream'; } else if (body !== undefined) { data = JSON.stringify(body); headers['Content-Type'] = 'application/json'; }
    const r = await fetch(base + p, { method, headers, body: data });
    const buf = Buffer.from(await r.arrayBuffer());
    let json = null;
    try { json = JSON.parse(buf.toString('utf8')); } catch (e) { /* not JSON */ }
    return [r.status, json, buf];
  };
  const rev = async () => (await call('GET', '/api/state'))[1].draft.rev;
  const openTune = (slot, name, bytes) => call('POST', `/api/tune?slot=${slot}`, bytes, { 'X-Filename': encodeURIComponent(name) });
  const editCell = async (mapId, r, c, by) => {
    const [, mv] = await call('GET', '/api/map?id=' + mapId);
    return call('POST', '/api/edit', { mapId, cells: [{ r, c, v: mv.draft.value[r][c] + by }], rev: mv.rev });
  };
  const writeDraft = async (name) => {
    const [, lint] = await call('GET', '/api/lint');
    return call('POST', '/api/draft/write', { name, ack: true, ackKey: lint.ackKey, rev: lint.rev });
  };

  const browser = await chromium.launch(process.env.CHROMIUM ? { executablePath: process.env.CHROMIUM } : {});
  const ctx = await browser.newContext({ viewport: { width: 1500, height: 1100 } });
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push('pageerror: ' + e.message));
  const heading = () => page.locator('.map-head code').first().textContent();
  const showMap = async (id) => {
    await page.goto('about:blank');
    await page.goto(`${base}/?t=${TOKEN}#maps/${id}`);
    await page.waitForFunction((x) => { const c = document.querySelector('.map-head code'); return c && c.textContent === x; }, id, { timeout: 15000 });
    await page.waitForSelector('td[data-r="0"][data-c="0"]');
  };
  const toasts = () => page.$$eval('#toasts .toast', (ts) => ts.map((t) => t.textContent));
  const clearToasts = () => page.evaluate(() => { document.querySelectorAll('#toasts .toast').forEach((t) => t.remove()); });
  const mainState = () => page.evaluate(() => {
    const m = document.querySelector('.maps-main');
    const set = [...m.querySelectorAll('button')].find((b) => b.textContent.trim() === 'Set');
    const field = m.querySelector('[aria-label="Number for the edit buttons"]');
    const cur = document.querySelector('.maps-list button.item[aria-current="true"]');
    return { switching: m.classList.contains('switching'), busy: m.getAttribute('aria-busy'), set: set ? !set.disabled : null, field: field ? !field.disabled : null, chosen: cur ? cur.getAttribute('title') : null };
  });
  // Every request of the page that would change the draft.
  const sent = [];
  page.on('request', (rq) => { if (rq.method() === 'POST' && /\/api\/(edit|revert)$/.test(new URL(rq.url()).pathname)) sent.push(JSON.parse(rq.postData() || '{}')); });

  try {
    // ---------------------------------------------------------------- 1.1
    console.log('1.1  a map that was chosen and is slow to come (the reviewed case)');
    await call('POST', '/api/demo');
    await showMap('base_spark_mt');
    let release;
    let gate = new Promise((r) => { release = r; });
    await page.route('**/api/map?*', async (route) => {
      if (route.request().url().includes('id=learned_spark_mt')) await gate;
      await route.continue();
    });
    await page.click('button.item[title="learned_spark_mt"]');
    await page.waitForFunction(() => window.location.hash.endsWith('learned_spark_mt'));
    await page.waitForFunction(() => document.querySelector('.maps-main').classList.contains('switching'));
    ok(await heading() === 'base_spark_mt', 'the map before stays on the screen while the chosen one is on its way');
    let ms = await mainState();
    ok(ms.switching && ms.busy === 'true', 'the screen marks it as being replaced (class and aria-busy): ' + JSON.stringify(ms));
    ok(ms.set === false && ms.field === false, 'the Set button and the number field are switched off');
    ok(ms.chosen === 'learned_spark_mt', 'the list marks the chosen map');
    // keys on the grid
    await page.evaluate(() => document.querySelector('.gridwrap').focus());
    await page.keyboard.type('3');
    await page.keyboard.press('Enter');
    await page.keyboard.press('+');
    await sleep(150);
    ok(await page.locator('input.cell').count() === 0, 'typing a number on the table opens no cell to type into');
    ok((await toasts()).some((t) => t.includes('still being loaded')), 'the screen says why: ' + JSON.stringify((await toasts()).slice(-1)));
    // the buttons switched on again by hand, and pressed by a script
    await clearToasts();
    await page.evaluate(() => {
      const m = document.querySelector('.maps-main');
      const field = m.querySelector('[aria-label="Number for the edit buttons"]');
      field.disabled = false; field.value = '3'; field.dispatchEvent(new Event('input', { bubbles: true }));
      for (const b of m.querySelectorAll('button')) { if (['Set', 'Add', '+', '−', 'Revert', 'Smooth'].includes(b.textContent.trim())) { b.disabled = false; b.click(); } }
    });
    await sleep(200);
    ok(sent.length === 0, `no request to change the draft left the page (${sent.length} sent)`);
    ok((await toasts()).some((t) => t.includes('still being loaded')), 'pressed all the same, the buttons say that the map is still being loaded');
    ok((await call('GET', '/api/state'))[1].draft.changes === 0, 'the draft holds no change');
    release();
    await page.waitForFunction(() => { const c = document.querySelector('.map-head code'); return c && c.textContent === 'learned_spark_mt'; }, null, { timeout: 8000 });
    ms = await mainState();
    ok(!ms.switching && ms.busy === null, 'with the answer in, the chosen map is drawn and the mark is gone');
    await page.unroute('**/api/map?*');

    // an edit after a change of map goes to the map that is drawn
    await showMap('base_spark_mt');
    await page.click('td[data-r="2"][data-c="2"]');
    await page.fill('[aria-label="Number for the edit buttons"]', '3');
    const [reply] = await Promise.all([page.waitForResponse((r) => r.url().includes('/api/edit')), page.getByRole('button', { name: 'Set', exact: true }).click()]);
    const done = await reply.json();
    ok(reply.ok() && sent.length === 1 && sent[0].mapId === 'base_spark_mt' && done.result.changes.every((c) => ['base_spark_mt', 'base_spark_at'].includes(c.map)),
      'an edit on the drawn map names that map and changes only it and its copy: ' + JSON.stringify(done.result.changes.map((c) => c.map)));
    await call('POST', '/api/undo', { rev: await rev() });
    sent.length = 0;

    console.log('1.1  two maps chosen one after the other, the first answer arriving last');
    await showMap('base_spark_mt');
    gate = new Promise((r) => { release = r; });
    await page.route('**/api/map?*', async (route) => {
      if (route.request().url().includes('id=learned_spark_mt')) await gate;
      await route.continue();
    });
    await page.click('button.item[title="learned_spark_mt"]');
    await page.waitForFunction(() => document.querySelector('.maps-main').classList.contains('switching'));
    await page.evaluate(() => { window.location.hash = '#maps/base_spark_at'; });
    await page.waitForFunction(() => { const c = document.querySelector('.map-head code'); return c && c.textContent === 'base_spark_at'; }, null, { timeout: 8000 });
    const late = page.waitForResponse((r) => r.url().includes('id=learned_spark_mt'));
    release();
    await late;
    await sleep(300);
    ms = await mainState();
    ok(await heading() === 'base_spark_at' && !ms.switching && ms.chosen === 'base_spark_at', 'the late answer for the map chosen first is dropped: the map chosen last stays drawn and chosen');
    await page.click('td[data-r="1"][data-c="1"]');
    await page.fill('[aria-label="Number for the edit buttons"]', '2');
    const [reply2] = await Promise.all([page.waitForResponse((r) => r.url().includes('/api/edit')), page.getByRole('button', { name: 'Set', exact: true }).click()]);
    const done2 = await reply2.json();
    ok(reply2.ok() && sent.length === 1 && sent[0].mapId === 'base_spark_at' && done2.result.changes.every((c) => c.map !== 'learned_spark_mt'), 'an edit then goes to the map that is drawn: ' + sent.map((s) => s.mapId).join());
    await call('POST', '/api/undo', { rev: await rev() });
    sent.length = 0;
    await page.unroute('**/api/map?*');

    console.log('1.1  a chosen map that does not come at all');
    await showMap('base_spark_mt');
    await page.route('**/api/map?*', async (route) => {
      if (route.request().url().includes('id=learned_spark_mt')) await route.abort(); else await route.continue();
    });
    await clearToasts();
    await page.click('button.item[title="learned_spark_mt"]');
    await page.waitForFunction(() => document.querySelectorAll('#toasts .toast').length > 0, null, { timeout: 8000 });
    await sleep(100);
    ms = await mainState();
    ok(await heading() === 'base_spark_mt' && !ms.switching && ms.chosen === 'base_spark_mt' && ms.set === true, 'the drawn map is the chosen one again and can be worked on: ' + JSON.stringify(ms));
    await page.unroute('**/api/map?*');
    await page.click('button.item[title="learned_spark_mt"]');
    await page.waitForFunction(() => { const c = document.querySelector('.map-head code'); return c && c.textContent === 'learned_spark_mt'; }, null, { timeout: 8000 });
    ok(true, 'chosen again, it is drawn');

    // ---------------------------------------------------------------- 1.2
    console.log('1.2  a link to a written draft, kept in a second tab');
    const plain = fs.readFileSync(plainPath);
    await openTune('current', 'plain.tune', plain);
    await editCell('base_spark_mt', 9, 9, -1);
    await page.goto('about:blank');
    await page.goto(`${base}/?t=${TOKEN}#review`);
    const writeBtn = page.getByRole('button', { name: 'Write and verify the draft' });
    await writeBtn.waitFor({ timeout: 15000 });
    const ack = page.locator('label.check input[type="checkbox"]');
    if (await writeBtn.isDisabled() && await ack.count()) await ack.first().check();
    await writeBtn.click();
    await page.getByText('Written and verified', { exact: true }).waitFor({ timeout: 15000 });
    const href = await page.getByRole('link', { name: 'Save a copy elsewhere…' }).getAttribute('href');
    const first = (/[?&]sha=([0-9a-f]{64})(&|$)/.exec(href) || [])[1];
    ok(!!first && !/[?&]i=/.test(href), 'the link names the draft by its SHA-256: ' + href.replace(/&t=.*/, ''));
    const tab = await ctx.newPage();
    await tab.goto(`${base}/?t=${TOKEN}#review`);
    await tab.getByText('Drafts written earlier in this session').click({ timeout: 15000 });
    const link2 = tab.getByRole('link', { name: 'Save a copy…' });
    await link2.first().waitFor({ timeout: 15000 });
    const href2 = await link2.first().getAttribute('href');
    ok(href2.includes('sha=' + first), 'a second tab draws the same link');
    let got = await tab.request.get(base + href2);
    ok(got.status() === 200 && sha256(await got.body()) === first, 'the link gives the file it names');
    // The current tune is opened again and another draft is written.
    await openTune('current', 'plain.tune', plain);
    await editCell('base_spark_mt', 9, 9, -3);
    const [wcode, wres] = await writeDraft('later');
    ok(wcode === 200 && wres.result.draft.sha256 !== first && wres.result.index === undefined, 'another draft is written after the tune was opened again; the answer carries no place in a list');
    got = await tab.request.get(base + href2);
    const text = (await got.body()).toString('utf8');
    ok(got.status() === 404 && text.includes('lists no written draft') && !text.includes('"maps"'), 'the link kept in the second tab gives nothing and says why (' + got.status() + ')');
    got = await tab.request.get(`${base}/api/draft/download?i=0&t=${TOKEN}`);
    ok(got.status() === 400 && !(await got.body()).toString('utf8').includes('"maps"'), 'a link of the old kind (a place in the list) gives nothing (' + got.status() + ')');
    got = await tab.request.get(`${base}/api/draft/download?sha=${wres.result.draft.sha256}&t=${TOKEN}`);
    ok(got.status() === 200 && sha256(await got.body()) === wres.result.draft.sha256, 'the link of the later draft gives the later draft');
    // The round-trip check of the page that was not reloaded.
    await tab.evaluate(() => { document.querySelectorAll('#toasts .toast').forEach((t) => t.remove()); });
    await tab.locator('input[type="file"][accept=".tune,.json"]').first().setInputFiles(plainPath);
    await tab.waitForFunction(() => document.querySelectorAll('#toasts .toast').length > 0, null, { timeout: 8000 });
    const said = await tab.$$eval('#toasts .toast', (ts) => ts.map((t) => t.textContent).join(' | '));
    ok(said.includes('lists no written draft') && said.includes('Nothing was compared'), 'its round-trip check compares with nothing and says why');
    await tab.close();

    // ---------------------------------------------------------------- 1.4
    console.log('1.4  a tune of the same calibration that names another ROM');
    const other = Buffer.from(plain.toString('latin1').replace('".rom_id": "1604680405"', '".rom_id": "1604680305"'), 'latin1');
    ok(!other.equals(plain), 'the fixture names another ROM');
    const [ocode] = await openTune('current', 'other-rom.tune', other);
    ok(ocode === 200, 'it is opened, to be looked at');
    await page.goto('about:blank');
    await page.goto(`${base}/?t=${TOKEN}#start`);
    await page.getByText('This tune can only be looked at.').first().waitFor({ timeout: 15000 });
    const notice = await page.locator('.notice', { hasText: 'This tune can only be looked at.' }).first().textContent();
    ok(notice.includes('ROM "1604680305"') && notice.includes('ROM "1604680405"') && notice.includes('cannot be edited'), 'the Start page says why: ' + notice.slice(0, 120) + '…');
    await showMap('base_spark_mt');
    ms = await mainState();
    ok(ms.set === false && (await page.locator('.maps-main').textContent()).includes('can only be looked at'), 'the map takes no edit and says why');
    sent.length = 0;
    await page.click('td[data-r="2"][data-c="2"]');
    await page.keyboard.type('5');
    await page.keyboard.press('Enter');
    await sleep(150);
    ok(sent.length === 0 && await page.locator('input.cell').count() === 0, 'typing on the table changes nothing');
    const csv = ['Time (s),Engine speed (rpm),Engine load (g/rev),Throttle position (%),Coolant temperature (°C)'];
    for (let i = 0; i < 100; i++) csv.push(`${(i / 10).toFixed(1)},3000,1.2,40,90`);
    await call('POST', '/api/logs', Buffer.from(csv.join('\n') + '\n'), { 'X-Filename': 'short.csv' });
    await page.goto('about:blank');
    await page.goto(`${base}/?t=${TOKEN}#auto`);
    await page.getByText('No analysis is run on this tune.').first().waitFor({ timeout: 15000 });
    ok(await page.getByRole('button', { name: 'Run the analysis' }).isDisabled(), 'the Auto-tune screen says so and its Run button is switched off');
    const [rcode, rres] = await call('POST', '/api/autotune/run', { module: 'maf', logs: (await call('GET', '/api/state'))[1].logs.map((l) => l.id) });
    ok(rcode === 422 && rres.error.includes('can be looked at'), 'asked all the same, the program runs no analysis (' + rcode + ')');
    await page.goto('about:blank');
    await page.goto(`${base}/?t=${TOKEN}#review`);
    await page.getByText('No draft is written from this tune.').first().waitFor({ timeout: 15000 });
    ok(await page.getByRole('button', { name: 'Write and verify the draft' }).count() === 0, 'the Review screen offers no write');
    const [ecode] = await editCell('base_spark_mt', 9, 9, -1);
    const [wcode2] = await writeDraft('unqualified');
    ok(ecode === 422 && wcode2 === 422, `asked all the same, the program takes no edit (${ecode}) and writes no draft (${wcode2})`);

    // ---------------------------------------------------------------- 1.3
    console.log('1.3  a result of the ignition analysis after its reference was replaced');
    // The current tune holds 2° less than the reference in one cell; the
    // log sits in that cell without knock.
    await openTune('current', 'plain.tune', plain);
    await editCell('base_spark_mt', 9, 9, -2);
    const [, lower] = await writeDraft('two-less');
    const lowered = (await call('GET', `/api/draft/download?sha=${lower.result.draft.sha256}`))[2];
    await openTune('current', 'two-less.tune', lowered);
    await openTune('reference', 'stock.tune', plain);
    const [, mv] = await call('GET', '/api/map?id=base_spark_mt');
    const rows = ['Time (s),Engine speed (rpm),Engine load (g/rev),Throttle position (%),Coolant temperature (°C),Knock correction (°),Fine learning knock correction (°),Ignition advance multiplier'];
    for (let i = 0; i < 600; i++) rows.push(`${(i / 10).toFixed(1)},${mv.y.values[9]},${mv.x.values[9]},70,90,0,0,1`);
    await call('POST', '/api/logs', Buffer.from(rows.join('\n') + '\n'), { 'X-Filename': 'quiet.csv' });
    const [, st] = await call('GET', '/api/state');
    const [kcode, kres] = await call('POST', '/api/autotune/run', { module: 'knock', logs: st.logs.filter((l) => l.name === 'quiet.csv').map((l) => l.id), options: { advance: true } });
    ok(kcode === 200 && kres.view.pending > 0, `the analysis suggests restoring timing (${kres.view && kres.view.pending} cell(s))`);
    await page.goto('about:blank');
    await page.goto(`${base}/?t=${TOKEN}#auto`);
    await page.locator('.auto-side button, .auto-side .item', { hasText: 'Ignition timing' }).first().click();
    const accept = page.getByRole('button', { name: 'Accept everything' });
    await accept.waitFor({ timeout: 15000 });
    // The reference is replaced from elsewhere; this screen still offers the result.
    await openTune('reference', 'as-it-is.tune', lowered);
    await accept.click();
    await page.getByText('The reference tune was replaced after this result was worked out').first().waitFor({ timeout: 15000 });
    ok(await page.getByRole('button', { name: 'Accept everything' }).count() === 0, 'the screen marks the result, says why, and offers nothing of it');
    ok((await call('GET', '/api/state'))[1].draft.changes === 0, 'the draft holds no change');
    ok((await page.locator('.auto-side').textContent()).includes('no longer accepted: run it again'), 'the list of analyses marks it too');

    ok(errors.length === 0, 'no script error on the page: ' + errors.join(' | '));
  } catch (e) {
    failures++;
    console.log('  FAIL the check stopped:', e.message);
  } finally {
    await browser.close();
    stop();
  }
  console.log(`${checks} checks, ${failures} failed`);
  process.exit(failures ? 1 : 0);
})();
