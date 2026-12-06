// The reviewer's browser probe received/probes/browser/map_navigation.py,
// carried over step by step to Node Playwright (the machine the fixes were
// made on has no Python Playwright). Same steps, same assertion.
//
//   node map_navigation_port.cjs <gc8tune binary>
//
// On commit 26e6b0b it fails with the reviewer's message; on a build with
// the fix the Set button is switched off while the chosen map is on its way,
// so the probe finds nothing to press and passes.
const { chromium } = require('playwright');
const { spawn } = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

const binary = process.argv[2];
if (!binary) { console.error('usage: node map_navigation_port.cjs <gc8tune binary>'); process.exit(2); }

(async () => {
  const data = fs.mkdtempSync(path.join(os.tmpdir(), 'gc8-probe-'));
  const proc = spawn(path.resolve(binary), ['-addr', '127.0.0.1:0', '-data', data, '-logs', data, '-token', 'fixture', '-no-browser'], { stdio: ['ignore', 'pipe', 'inherit'] });
  const base = await new Promise((resolve, reject) => {
    let seen = '';
    proc.stdout.on('data', (d) => { seen += d; const m = /http:\/\/127\.0\.0\.1:\d+/.exec(seen); if (m) resolve(m[0]); });
    proc.on('exit', () => reject(new Error('the program ended')));
  });
  const browser = await chromium.launch(process.env.CHROMIUM ? { executablePath: process.env.CHROMIUM } : {});
  let failed = '';
  let release;
  const gate = new Promise((r) => { release = r; });
  try {
    const page = await browser.newPage();
    await page.goto(base + '/?t=fixture', { waitUntil: 'domcontentloaded' });
    const demo = await page.request.post(base + '/api/demo', { headers: { 'X-GC8-Token': 'fixture', Origin: base }, data: {} });
    if (!demo.ok()) throw new Error('Demo setup failed: ' + demo.status());
    await page.goto(base + '/?t=fixture#maps/base_spark_mt', { waitUntil: 'domcontentloaded' });
    await page.locator('.map-head code').filter({ hasText: 'base_spark_mt' }).waitFor();
    await page.route('**/api/map?*', async (route) => {
      if (route.request().url().includes('id=learned_spark_mt')) await gate;
      await route.continue();
    });
    await page.locator('button.item[title="learned_spark_mt"]').click();
    await page.waitForFunction(() => window.location.hash.endsWith('learned_spark_mt'));
    const heading = page.locator('.map-head code');
    const action = page.getByRole('button', { name: 'Set', exact: true });
    const field = page.getByLabel('Number for the edit buttons');
    if (await heading.count() && await heading.textContent() === 'base_spark_mt'
        && await action.count() && await action.isEnabled()
        && await field.count() && await field.isEditable()) {
      await field.fill('3');
      const [reply] = await Promise.all([page.waitForResponse((r) => r.url().includes('/api/edit')), action.click()]);
      if (reply.ok()) {
        const changes = ((await reply.json()).result || {}).changes || [];
        console.log('Visible map: base_spark_mt; committed edits:', JSON.stringify(changes));
        if (!changes.every((c) => ['base_spark_mt', 'base_spark_at'].includes(c.map))) failed = 'Editing the displayed base map changed a different map';
      }
    } else {
      console.log('Visible map: ' + (await heading.count() ? await heading.textContent() : 'none') + '; the Set button or the number field takes nothing, so no edit was tried');
    }
  } catch (e) {
    failed = 'the probe stopped: ' + e.message;
  } finally {
    release();
    await browser.close();
    proc.kill();
  }
  if (failed) { console.log('FAIL: ' + failed); process.exit(1); }
  console.log('PASS');
})();
