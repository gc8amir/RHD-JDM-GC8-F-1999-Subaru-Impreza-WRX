// Logs: what was measured on a drive and, on the same time axis, what each
// tune would have looked up at every moment of it.
import * as api from '../api.js';
import { h, clear, add, icon, TUNES, tuneKey, fmtSig, signed, fmtTime, fmtDuration, plural } from '../util.js';
import { TimePanels } from '../charts.js';
import { oxygenPanel } from '../oxygen.js';
import { driveDetailsView } from '../drive-details.js';

const DEFAULT_MEASURED = ['rpm', 'tps', 'load', 'map', 'knock', 'stft'];
const DEFAULT_PROJECTED = ['spark', 'fuel', 'boostTarget'];
const SPAN = { lambda: 0.05, fuel: 2, spark: 2, stft: 4, ltft: 4, knock: 2, iam: 0.2 };

const chanId = (c) => (c.key ? c.key : 'col:' + c.column);

export const PROJECTION_NOTE = 'This replays the recorded engine speed, airflow and temperatures through each tune\'s tables. It shows where on the maps the drive went and how the looked-up numbers differ there. It is not an engine simulation: with different fuel, timing or boost the engine itself would have behaved differently, and the log cannot show that.';

// statsTable lists, per looked-up quantity, how the draft differs from the
// other tunes along one logged drive. onPick is called with a log time.
export function statsTable(proj, onPick, pickTitle) {
  const qn = Object.fromEntries(proj.quantities.map((q) => [q.key, q]));
  const stats = (proj.stats || []).filter((s) => qn[s.key]);
  if (!stats.length) return null;
  const dec = (s) => (qn[s.key].units === 'λ' ? 3 : 2);
  return h('table', { class: 'data' },
    h('thead', null, h('tr', null, h('th', { text: 'Looked-up value' }), h('th', { text: 'Draft compared with' }), h('th', { text: 'Mean difference' }), h('th', { text: 'Lowest' }), h('th', { text: 'Highest' }), h('th', { text: 'Largest difference at' }), h('th', { text: 'Share of the drive that differs' }))),
    h('tbody', null, stats.map((s) => {
      const at = Math.abs(s.max) >= Math.abs(s.min) ? s.maxAt : s.minAt;
      const quiet = !(s.changed > 0);
      const place = `${fmtTime(at)} · ${Math.round(s.maxRpm)} rpm, ${fmtSig(s.maxLoad, 3)} g/rev`;
      return h('tr', { class: quiet ? 'muted' : '' },
        h('td', null, qn[s.key].name, qn[s.key].units ? h('span', { class: 'muted', text: '\u00a0' + qn[s.key].units }) : null),
        h('td', null, tuneKey(s.against)),
        h('td', { text: quiet ? 'no difference' : signed(s.mean, dec(s)) }),
        h('td', { text: quiet ? '' : signed(s.min, dec(s)) }),
        h('td', { text: quiet ? '' : signed(s.max, dec(s)) }),
        h('td', null, quiet ? '' : onPick ? h('button', { class: 'small quiet', title: pickTitle || 'Show this moment in the charts', text: place, on: { click: () => onPick(at) } }) : place),
        h('td', { text: quiet ? '' : (100 * s.changed).toFixed(s.changed < 0.1 ? 1 : 0) + ' %' }));
    })));
}

export default {
  id: 'logs',
  title: 'Logs',
  mount(host, app, arg) {
    const mem = app.memory.logs || (app.memory.logs = { id: 0, measured: null, projected: new Set(DEFAULT_PROJECTED) });
    const root = h('div', { class: 'logs' });
    host.append(root);
    const side = h('div', { class: 'logs-side' });
    const main = h('div', { class: 'logs-main' });
    const head = h('div');
    const panelHost = h('div', { class: 'card' });
    const statsHost = h('div');
    let tp = null;
    let data = null;       // measured data of the open log
    let proj = null;       // projection of the open log
    let projKey = '';
    let dead = false;
    let requested = 0;
    let unavailable = false;
    const cache = app.memory.logCache || (app.memory.logCache = new Map());

    const tunesKey = () => { const s = app.state; return (s.current ? s.current.sha256 + '|' + s.draft.rev : '') + '|' + (s.reference ? s.reference.sha256 : ''); };

    function pickLog() {
      const logs = app.state.logs;
      const want = Number(arg) || mem.id;
      if (mem.focus && mem.focus.added && want === mem.focus.id) { mem.id = want; return; }
      const found = logs.find((l) => l.id === want) || logs[logs.length - 1];
      mem.id = found ? found.id : 0;
    }

    async function load() {
      const request = ++requested;
      const id = mem.id;
      const focus = mem.focus && mem.focus.id === id ? mem.focus : null;
      unavailable = false;
      data = null;
      proj = null;
      projKey = '';
      if (!mem.id) { draw(); return; }
      try {
        // A log file that grew is read again by the program and stays the
        // same entry, with a new time of reading: what was fetched of it
        // before is then out of date.
        const entry = app.state.logs.find((l) => l.id === id);
        let result = cache.get(id);
        if (focus?.added || !result || (entry && result.added !== entry.added)) {
          result = await api.get('/api/log?id=' + id);
          if (dead || request !== requested) return;
          cache.set(id, result);
          for (const k of [...cache.keys()]) if (!app.state.logs.some((l) => l.id === k)) cache.delete(k);
        }
        if (focus?.added && result.added !== focus.added) {
          unavailable = true;
          mem.focus = null;
          draw();
          return;
        }
        data = result;
        if (!mem.measured) mem.measured = new Set(DEFAULT_MEASURED);
        if (!data.data.some((c) => mem.measured.has(chanId(c)))) {
          // a log without the usual channels: start with its first few
          data.data.slice(0, 5).forEach((c) => mem.measured.add(chanId(c)));
        }
        if (mem.measured.has('map') && !data.data.some((c) => c.key === 'map') && data.data.some((c) => c.key === 'boost')) mem.measured.add('boost');
      } catch (e) {
        if (dead || request !== requested) return;
        if (focus?.added) unavailable = true;
        else app.toast('danger', e.message);
      }
      draw();
      if (focus && data && tp) tp.focusAt(focus.t, 8);
      mem.focus = null;
      loadProjection();
    }

    async function loadProjection() {
      if (!mem.id || !app.state.current) { proj = null; drawPanels(true); drawStats(); return; }
      const key = mem.id + '@' + (data ? data.added : '') + '|' + tunesKey();
      if (key === projKey) return;
      projKey = key;
      try {
        const p = await api.get('/api/project?log=' + mem.id);
        if (dead || key !== projKey) return;
        proj = p;
      } catch (e) {
        proj = { error: e.message };
      }
      drawSide();
      drawPanels(true);
      drawStats();
    }

    function drawSide() {
      clear(side);
      const logs = app.state.logs;
      side.append(h('div', null, h('div', { class: 'side-h', text: 'Open logs' }),
        logs.map((l) => h('button', { class: 'modcard', style: { width: '100%', marginBottom: '6px' }, 'aria-current': String(l.id === mem.id), on: { click: () => app.go('logs', String(l.id)) } },
          h('span', { class: 't', text: l.name }), h('span', { class: 's', text: `${fmtDuration(l.duration)} · ${l.samples.toLocaleString('en-US')} samples` }))),
        h('button', { class: 'small quiet', text: 'Open more logs…', on: { click: () => app.go('start') } })));
      if (!data) return;
      const toggle = (set, id, redraw) => (e) => { if (e.target.checked) set.add(id); else set.delete(id); redraw(); };
      const known = data.data.filter((c) => c.key);
      const other = data.data.filter((c) => !c.key);
      const item = (c) => h('label', { class: 'check small', style: { display: 'flex', margin: '2px 0' }, title: c.column !== c.name ? `Column "${c.column}" in the file` : '' },
        h('input', { type: 'checkbox', checked: mem.measured.has(chanId(c)), on: { change: toggle(mem.measured, chanId(c), () => drawPanels(true)) } }),
        h('span', null, c.name, c.units ? h('span', { class: 'muted', text: ' ' + c.units }) : null, c.derived ? h('span', { class: 'muted', text: ' (worked out)' }) : null));
      side.append(h('div', null, h('div', { class: 'side-h', text: 'Measured' }), known.map(item),
        other.length ? h('details', null, h('summary', { class: 'small muted', style: { cursor: 'pointer', margin: '6px 0 2px' }, text: `${plural(other.length, 'column')} this program does not recognise` }), other.map(item)) : null));
      if (proj && proj.quantities) {
        side.append(h('div', null, h('div', { class: 'side-h', text: 'From the tunes' }),
          h('div', { class: 'small muted', style: { marginBottom: '4px' }, text: 'What each tune looks up at the logged engine speed, airflow and temperatures.' }),
          proj.quantities.map((q) => h('label', { class: 'check small', style: { display: 'flex', margin: '2px 0' }, title: q.note || '' },
            h('input', { type: 'checkbox', checked: mem.projected.has(q.key), on: { change: toggle(mem.projected, q.key, () => drawPanels(true)) } }),
            h('span', null, q.name, q.units ? h('span', { class: 'muted', text: ' ' + q.units }) : null)))));
      }
    }

    function drawHead() {
      clear(head);
      if (!data) return;
      const rate = data.interval > 0 ? 1 / data.interval : 0;
      head.append(h('div', { class: 'row' }, h('h2', { text: data.name }),
        h('span', { class: 'chip', text: `${fmtDuration(data.duration)} · ${data.samples.toLocaleString('en-US')} samples${rate ? ' · ' + fmtSig(rate, 2) + ' per second' : ''}` }),
        h('span', { class: 'spacer' }),
        h('button', { class: 'small quiet', text: 'Close this log', on: { click: async () => { const n = await app.run(() => api.post('/api/logs/remove', { id: data.id })); if (n) { mem.id = 0; app.setState(n); } } } })));
      if (data.driveDetails) head.append(h('details', null,
        h('summary', { text: 'Drive details' }), driveDetailsView(data.driveDetails)));
      head.append(oxygenPanel(data, app.state.current, async (body) => {
        const state = await app.run(() => api.post('/api/logs/oxygen', body));
        if (state) app.setState(state);
      }));
      for (const w of data.warnings || []) head.append(h('div', { class: 'notice', style: { marginTop: '8px' } }, icon('warn'), h('div', { text: w })));
    }

    function drawPanels(keepRange) {
      if (!data) return;
      const panels = [];
      for (const c of data.data) {
        if (!mem.measured.has(chanId(c))) continue;
        panels.push({ title: c.name, units: c.units, minSpan: SPAN[c.key], series: [{ name: c.name, color: '--measured', y: c.values }] });
      }
      if (proj && proj.series) {
        for (const q of proj.quantities) {
          if (!mem.projected.has(q.key) || !proj.series[q.key]) continue;
          const series = [];
          for (const which of ['reference', 'current', 'draft']) {
            const y = proj.series[q.key][which];
            if (y) series.push({ name: TUNES[which].name, color: TUNES[which].color, shape: TUNES[which].shape, y, width: 1.8 });
          }
          if (series.length) panels.push({ title: q.name, units: q.units, note: q.note ? '— ' + q.note : '', minSpan: SPAN[q.key], series });
        }
      }
      clear(panelHost);
      if (tp) { tp.destroy(); }
      if (!panels.length) { panelHost.append(h('div', { class: 'empty', text: 'Tick a channel on the left to plot it.' })); tp = null; return; }
      const old = tp;
      tp = new TimePanels(panelHost, { panelHeight: 96 });
      if (old && keepRange) { tp.range = old.range; tp.cursor = old.cursor; }
      tp.setData(data.time, data.gap, panels, !!(old && keepRange));
    }

    function drawStats() {
      clear(statsHost);
      if (!data) return;
      if (!app.state.current) return;
      if (!proj) { statsHost.append(h('div', { class: 'card muted', text: 'Working out what each tune would look up along this drive…' })); return; }
      if (proj.error) { statsHost.append(h('div', { class: 'card' }, h('div', { class: 'notice' }, icon('warn'), h('div', { text: 'The tunes could not be replayed along this log: ' + proj.error })))); return; }
      const card = h('div', { class: 'card' }, h('h3', { text: 'What the draft changes along this drive' }));
      const table = statsTable(proj, (at) => { if (tp) { tp.focusAt(at, 8); main.scrollTop = 0; } });
      if (!app.state.draft.changes && !(proj.stats || []).some((s) => s.against === 'reference')) {
        card.append(h('p', { class: 'muted', text: 'The draft is still identical to the current tune, so it would have looked up the same values everywhere on this drive.' }));
      } else if (!table) {
        card.append(h('p', { class: 'muted', text: 'Nothing the draft changes was reached on this drive.' }));
      } else {
        card.append(table);
      }
      card.append(h('p', { class: 'small muted', style: { marginTop: '8px' }, text: PROJECTION_NOTE }));
      for (const n of proj.notes || []) card.append(h('p', { class: 'small muted', text: n }));
      statsHost.append(card);
    }

    function draw() {
      clear(root);
      if (unavailable) {
        root.append(h('div', { class: 'notice' }, icon('warn'), 'The original recording for this event was closed or changed. Return to the analysis and run it again on the available logs.'));
        return;
      }
      if (!app.state.logs.length) {
        root.style.display = 'block';
        root.append(h('div', { class: 'empty' }, h('h2', { text: 'No log is open' }), h('p', { text: 'Open data logs recorded by projectLAMBDA on the Start page, or record one from the Live page.' }), h('button', { class: 'primary', text: 'Go to Start', on: { click: () => app.go('start') } })));
        return;
      }
      root.style.display = '';
      add(root, [side, main]);
      clear(main);
      add(main, [head, panelHost, statsHost]);
      drawSide();
      drawHead();
      drawPanels(false);
      drawStats();
    }

    pickLog();
    load();

    return {
      navigate(a) { arg = a; pickLog(); load(); },
      update(st, prev) {
        const ids = st.logs.map((l) => l.id).join();
        if (!prev || (prev.logs || []).map((l) => l.id).join() !== ids) {
          if (!st.logs.some((l) => l.id === mem.id)) { arg = ''; pickLog(); load(); return; }
          drawSide();
        }
        // The log on the screen was read again: it is fetched and drawn
        // again, with what was added to it.
        const open = st.logs.find((l) => l.id === mem.id);
        if (data && open && open.added !== data.added) { load(); return; }
        if (data && st.current?.sha256 !== prev?.current?.sha256) drawHead();
        if (data) loadProjection();
      },
      retheme() { if (tp) tp.draw(); },
      destroy() { dead = true; if (tp) tp.destroy(); },
    };
  },
};
