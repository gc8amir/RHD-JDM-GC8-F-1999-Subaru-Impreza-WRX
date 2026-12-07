// Checks of findings 2.1 to 2.3 of the outside review of 2026-12-06 on the
// Auto-tune page, made in a real browser against the real program: a change
// the data asks for and the logs speak against is listed with its map as a
// held change, counted, marked on the heat map, offered by no accept button,
// and its reading is shown in the right log. No car, no adapter, no vendor
// file: the tune is the made-up one the Go tests work with, the logs are made
// up here.
//
//   go build -o /tmp/gc8tune-check ./cmd/gc8tune
//   GC8_WRITE_PLAIN_TUNE=/tmp/plain.tune go test ./internal/server -run TestWritePlainTune
//   node docs/reviews/2026-12-06-chatgpt/checks/work_item_2.cjs /tmp/gc8tune-check /tmp/plain.tune
//
// Needs Node with Playwright and a Chromium (CHROMIUM=/path/to/chromium names
// one that Playwright did not install itself). Ends with the number of
// checks that failed as its exit code.
const { chromium } = require('playwright');
const { spawn } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const [binary, plainPath] = process.argv.slice(2);
if (!binary || !plainPath) { console.error('usage: node work_item_2.cjs <gc8tune binary> <plain tune>'); process.exit(2); }
const TOKEN = 'fixture';
let failures = 0; let checks = 0;
const ok = (cond, what) => { checks++; if (cond) console.log('  ok  ', what); else { failures++; console.log('  FAIL', what); } return !!cond; };

function start() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'gc8-check-'));
  const proc = spawn(path.resolve(binary), ['-addr', '127.0.0.1:0', '-data', path.join(dir, 'data'), '-logs', path.join(dir, 'logs'), '-token', TOKEN, '-no-browser'], { stdio: ['ignore', 'pipe', 'inherit'] });
  return new Promise((resolve, reject) => {
    let seen = '';
    const t = setTimeout(() => reject(new Error('the program did not print its address')), 10000);
    proc.stdout.on('data', (d) => {
      seen += d;
      const m = /http:\/\/127\.0\.0\.1:\d+/.exec(seen);
      if (m) { clearTimeout(t); resolve({ base: m[0], stop: () => proc.kill() }); }
    });
    proc.on('exit', (code) => reject(new Error('the program ended with ' + code)));
  });
}

// call sends a request as the page would, with the token.
const caller = (base) => async (method, p, body, extra) => {
  const headers = { 'X-GC8-Token': TOKEN, ...(extra || {}) };
  let data;
  if (Buffer.isBuffer(body)) { data = body; headers['Content-Type'] = 'application/octet-stream'; } else if (body !== undefined) { data = JSON.stringify(body); headers['Content-Type'] = 'application/json'; }
  const r = await fetch(base + p, { method, headers, body: data });
  const text = await r.text();
  let json = null;
  try { json = JSON.parse(text); } catch (e) { /* not JSON */ }
  return [r.status, json];
};

(async () => {
  const prog = await start();
  const call = caller(prog.base);
  const browser = await chromium.launch(process.env.CHROMIUM ? { executablePath: process.env.CHROMIUM } : {});
  const page = await (await browser.newContext({ viewport: { width: 1500, height: 1100 } })).newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  // Every request of the page that would change something in the program.
  const sent = [];
  page.on('request', (rq) => { if (rq.method() === 'POST') sent.push(new URL(rq.url()).pathname); });
  try {
    let [code] = await call('POST', '/api/tune?slot=current', fs.readFileSync(plainPath), { 'X-Filename': 'plain.tune' });
    ok(code === 200, 'the plain tune opens as the current tune');
    // The base duty at 4000 rpm and full throttle, as the program shows it.
    const [, wg] = await call('GET', '/api/map?id=wg_base');
    const r = wg.y.values.indexOf(4000);
    const c = wg.x.values.length - 1;
    const base = Number(wg.current.text[r][c]);
    ok(r >= 0 && Number.isFinite(base), `the base duty at 4000 rpm and full throttle is ${base}`);
    // A steady pull at 4000 rpm, full throttle and on target, with the ECU
    // running 5 % duty above the table: the data asks for more duty there.
    const pull = (knock, lambda) => {
      let s = 'Time (s),Engine speed (rpm),Throttle position (%),Manifold absolute pressure (kPa),Wastegate duty (%),Wastegate duty integral (%),Atmospheric pressure (kPa),Coolant temperature (°C),Knock correction (°),Engine load (g/rev),Target lambda,Wideband lambda,Target boost (kPa)\n';
      for (let i = 0; i < 600; i++) s += `${(i / 10).toFixed(1)},4000,100,215,${(base + 5).toFixed(2)},5,100,90,${knock},2,0.8,${lambda},215\n`;
      return call('POST', '/api/logs', Buffer.from(s), { 'X-Filename': 'pull.csv' });
    };
    [code] = await pull(0, 0.8);
    ok(code === 200, 'a clean log opens');
    [code] = await pull(-4.2, 1.0);
    ok(code === 200, 'a second log of the same name with knock retard and a lean wideband opens');
    const [, st] = await call('GET', '/api/state');
    ok(st.logs.length === 2 && st.logs[0].name === st.logs[1].name, `two open logs share a name: ${st.logs.map((l) => l.name + '#' + l.id).join(', ')}`);

    await page.goto(`${prog.base}/?t=${TOKEN}#auto/boost`);
    await page.waitForSelector('button.primary');
    await page.click('button.primary:has-text("Run the analysis")');
    await page.waitForFunction(() => [...document.querySelectorAll('h3')].some((x) => /duty/i.test(x.textContent)) && !document.querySelector('button.primary[disabled]'), null, { timeout: 15000 });
    const seen = await page.evaluate(() => {
      const isHeld = (d) => { const s = d.querySelector('summary'); return s && /held change/.test(s.textContent); };
      const card = [...document.querySelectorAll('.card')].find((x) => x.querySelector('table.heat') && [...x.querySelectorAll('details')].some(isHeld));
      if (!card) return null;
      const chip = card.querySelector('.chip');
      const det = [...card.querySelectorAll('details')].find(isHeld);
      const rows = [...det.querySelectorAll('tbody tr')].map((tr) => [...tr.children].map((td) => td.textContent));
      const marks = [...card.querySelectorAll('table.heat td.held')].map((td) => ({ text: td.textContent, label: td.getAttribute('aria-label') }));
      const buttons = [...det.querySelectorAll('button')].map((b) => b.textContent);
      const accept = [...card.querySelectorAll('button')].filter((b) => /^Accept/.test(b.textContent)).map((b) => b.textContent);
      return { chip: chip ? chip.textContent : null, open: det.open, summary: det.querySelector('summary').textContent, rows, marks, buttons, accept };
    });
    ok(seen, 'the wastegate map card lists held changes');
    if (seen) {
      console.log('     chip:', seen.chip, '| summary:', seen.summary);
      for (const row of seen.rows) console.log('     row:', row.join(' | ').slice(0, 600));
      ok(/held/.test(seen.chip), `the card's header counts them: "${seen.chip}"`);
      ok(seen.open === true, 'the list is open (eight or fewer held changes)');
      ok(seen.rows.some((x) => /4000/.test(x[0])), 'the cell at 4000 rpm is listed');
      const held = seen.rows.find((x) => /4000/.test(x[0])) || [];
      ok(/knock retard, up to 4\.2°/.test(held[5] || '') && /25 % leaner than commanded/.test(held[5] || ''), 'it is held for the knock retard and the lean wideband');
      ok(/pull\.csv, at /.test(held[5] || ''), 'with the log and the time');
      ok(/on target the ECU ran/.test(held[4] || ''), 'and with what asked for it');
      ok(seen.marks.some((m) => m.text === 'held' && /held, would go from/.test(m.label || '')), `the heat map marks the held cell: ${JSON.stringify(seen.marks)}`);
      ok(seen.accept.length === 0, `no accept button offers the held cell: ${JSON.stringify(seen.accept)}`);
      ok(seen.buttons.some((b) => b === 'Show in the log'), 'a button opens the log at the reading');
    }
    // The tooltip of the held cell on the heat map.
    await page.hover('table.heat td.held');
    const tip = await page.evaluate(() => { const t = document.getElementById('tip'); return t && !t.hidden ? t.textContent : null; });
    ok(/Held, would be/.test(tip || '') && /Not suggested, held by: .*knock retard/.test(tip || ''), `its tooltip gives the value it would have and what holds it: ${JSON.stringify(tip)}`);
    const counts = await page.evaluate(() => ({
      result: [...document.querySelectorAll('.chip.strong')].map((x) => x.textContent),
      side: [...document.querySelectorAll('.modcard')].map((x) => x.textContent).find((t) => /Boost control/.test(t)),
      toasts: [...document.querySelectorAll('#toasts .toast')].map((t) => t.textContent),
    }));
    ok(counts.result.some((t) => /· 1 held$/.test(t)), `the Result card counts the held change: ${JSON.stringify(counts.result)}`);
    ok(/nothing to change, 1 held/.test(counts.side || ''), `the list of analyses says so: ${JSON.stringify(counts.side)}`);
    ok(counts.toasts.some((t) => /nothing to change; 1 change held/.test(t)), `and the message after the run: ${JSON.stringify(counts.toasts)}`);
    // "Show in the log" opens the second log (the one with the knock), not
    // the first log of the same name.
    const second = st.logs[1].id;
    await page.click('details:has-text("held change") button:has-text("Show in the log")');
    await page.waitForFunction(() => /#logs\//.test(window.location.hash), null, { timeout: 10000 });
    const hash = await page.evaluate(() => window.location.hash);
    ok(hash === `#logs/${second}`, `"Show in the log" opens the log the reading is in (${hash}, want #logs/${second})`);
    ok(!sent.some((p) => /autotune\/apply/.test(p)), 'nothing was accepted');
    ok(errors.length === 0, `no page errors: ${JSON.stringify(errors)}`);
  } catch (e) {
    ok(false, 'the check stopped: ' + (e && e.stack ? e.stack.split('\n').slice(0, 4).join(' | ') : e));
  } finally {
    await browser.close();
    prog.stop();
  }
  console.log(`${checks} checks, ${failures} failed`);
  process.exit(failures);
})();
