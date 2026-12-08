// Auto-tune: run an analysis over the open logs, see the evidence behind
// every suggestion, and accept all, some or none of them into the draft.
import * as api from '../api.js';
import { h, clear, add, icon, findingRow, TUNES, tuneKey, seriesKey, fmtSig, signed, fmtTime, fmtDuration, plural, cssVar, mix, rgbCss, inkOn, showTip, hideTip, tipRows } from '../util.js';
import { XYChart } from '../charts.js';

const MODULES = [
  { id: 'maf', title: 'MAF sensor calibration', short: 'Fuel trims show where the airflow reading is off.',
    about: 'In closed loop the ECU trims fuel until the mixture is right, so a steady trim at some sensor voltage means the airflow read at that voltage is off by about that much. This analysis collects the trims per cell of the MAF calibration, using only warm, steady running below 5000 rpm, and suggests a corrected curve. Power-mode mixture evidence requires a verified, calibrated wideband for this recording and tune.' },
  { id: 'knock', title: 'Ignition timing', short: 'Takes timing out where the ECU had to pull it for knock.',
    about: 'Every time the ECU steps its knock correction, the operating point is noted. Where knock repeats, or is deep, the analysis suggests removing that timing from the map so the ECU does not have to. It only removes timing unless you switch on restoring towards the reference, which needs long knock-free running on a cell. Timing is not given back where the logs show a lean mixture or boost over target on the cell, or lack a reading that could; such cells are listed as held.' },
  { id: 'boost', title: 'Boost control', short: 'Moves the wastegate base duty to where the ECU ended up.',
    about: 'While holding boost on target the ECU adds a correction to the base wastegate duty. A correction that keeps pointing the same way means the base table is off there. The analysis suggests moving the table by a share of that correction, lowering more readily than raising, and reports overshoot and boost close to the fuel-cut limit. Duty is not raised where the logs show knock, a lean mixture, overshoot or boost close to the fuel cut at that engine speed, or lack a reading that could; such cells are listed as held.' },
  { id: 'fuel', title: 'Fuelling check', short: 'Looks for lean running under load and parts at their limit.',
    about: 'With the stock narrow-band sensor the mixture in power mode cannot be measured, only checked for reading rich. The analysis reports lean readings under load, injectors near full duty, the MAF sensor near the end of its range and trims at their limits. With a verified wideband it compares measured with commanded lambda cell by cell, and suggests corrections only if you switch that on.' },
];

const N = (label, help, step) => ({ label, help, step });
const B = (label, help) => ({ label, help, bool: true });
const OPTIONS = {
  maf: {
    minWeight: N('Samples needed on a cell', 'Cells with less steady data than this are not changed.', 1),
    deadband: N('Leave alone below (%)', 'An error smaller than this is treated as noise.', 0.1),
    maxChange: N('Largest change per pass (%)', 'A cell never moves further than this in one run.', 0.5),
    gain: N('Share of the error applied', '1 corrects the whole measured error, 0.5 half of it.', 0.05),
    smooth: B('Smooth between neighbouring cells', 'Evens out noise between neighbouring cells. A cell is never moved more than 1 % away from what its own data shows.'),
    fillGap: N('Bridge gaps up to (cells)', 'Short runs of cells without data are filled in from their neighbours.', 1),
    taper: N('Fade out beyond the data (cells)', 'An upward correction at the top of the logged range fades out over this many cells.', 1),
    settleTime: N('Steady running required (s)', 'Time after a throttle or airflow change before samples count.', 0.1),
    maxTpsRate: N('Throttle transient above (%/s)', 'Faster throttle movement is treated as a transient.', 1),
    maxAirRate: N('Airflow transient above (share/s)', 'Faster airflow change is treated as a transient.', 0.05),
    minEct: N('Coolant temperature needed (°C)', '0 takes it from the tune\'s warm-up table, at least 70 °C.', 1),
    maxTrim: N('Ignore trims beyond (%)', 'A total trim larger than this is treated as a fault, not as calibration error.', 1),
    openLoop: B('Use wideband data in power mode', 'Use verified wideband measurements to size corrections. Under-load protection still applies when this is off.'),
    widebandDelay: N('Wideband delay (s)', 'How late the wideband reads compared with the engine.', 0.05),
  },
  knock: {
    minEvents: N('Knock events needed on a cell', 'Fewer events than this are reported but not acted on.', 1),
    deepEvent: N('A single event is enough from (°)', 'One event this deep is acted on without waiting for a second.', 0.5),
    minLoad: N('Ignore below load (g/rev)', 'Events at light load are reported but do not change the map.', 0.1),
    maxChange: N('Most timing removed per pass (°)', '', 0.5),
    margin: N('Extra margin (°)', 'Removed on top of what the ECU needed.', 0.5),
    step: N('Step of a change (°)', 'The published maps only hold whole degrees.', 0.5),
    target: { label: 'Take the timing from', help: 'Automatic takes it from the learned advance first, then from the base map.', choices: [['auto', 'automatic'], ['learned', 'learned advance map'], ['base', 'base map']] },
    mirrorB: B('Keep the map copies identical', 'Repeats each change in the B and traction-control copies where they held the same value.'),
    advance: B('Restore timing towards the reference', 'Only where long knock-free running was logged, and never past the reference. Needs a reference tune. Not on a cell where the logs show a lean mixture or boost over target, or lack a reading that could.'),
    narrowbandBelow5000: B('Count the front oxygen sensor below 5000 rpm', 'For restoring timing. Off: only a verified wideband counts as the reading of the mixture. On: on cells the ECU reads below 5000 rpm the stock front oxygen sensor counts as well. It shows that the mixture was not leaner than stoichiometric, not that it was as rich as commanded. From 5000 rpm on only a wideband counts either way.'),
    advanceStep: N('Timing restored per pass (°)', '', 0.5),
    advanceTime: N('Knock-free running needed (s)', 'On the cell, warm, before any timing is restored.', 0.5),
    minEct: N('Counts as warm from (°C)', 'Colder running is not evidence of a knock-free cell.', 1),
  },
  boost: {
    minTps: N('Judge above throttle (%)', 'Boost at this throttle or more is judged against its target. Duty is not raised on a cell where such boost was logged without the boost target.', 1),
    nearTarget: N('On target within (kPa)', 'Only running this close to the target is used for the duty table. Boost further above the target than this, at any moment, keeps duty from being raised at that engine speed.', 0.5),
    maxRate: N('Pressure transient above (kPa/s)', '', 1),
    minWeight: N('Samples needed on a cell', '', 1),
    deadband: N('Leave alone below (% duty)', '', 0.1),
    gain: N('Share of the correction applied', '', 0.05),
    maxLower: N('Largest reduction per pass (% duty)', '', 0.5),
    maxRaise: N('Largest increase per pass (% duty)', 'Smaller than the reduction on purpose: more duty means more boost.', 0.5),
    overshoot: N('Report overshoot above (kPa)', 'For the report only. Whether duty may be raised does not depend on it.', 1),
    limitGap: N('Warn within this of fuel cut (kPa)', 'Boost this close to the fuel-cut limit is reported and keeps duty from being raised at that engine speed.', 1),
    narrowbandBelow5000: B('Count the front oxygen sensor below 5000 rpm', 'For raising duty. Off: only a verified wideband counts as the reading of the mixture. On: on cells the ECU reads below 5000 rpm the stock front oxygen sensor counts as well. It shows that the mixture was not leaner than stoichiometric, not that it was as rich as commanded. From 5000 rpm on only a wideband counts either way.'),
  },
  fuel: {
    correct: B('Suggest corrections from wideband data', 'Off: the analysis only reports. Requires a verified wideband source for this recording and tune.'),
    allowLeaner: B('Allow suggestions that remove fuel', 'Off: suggestions only ever add fuel.'),
    minWeight: N('Samples needed on a cell', '', 1),
    deadband: N('Leave alone below (%)', '', 0.1),
    maxChange: N('Largest change per pass (%)', '', 0.5),
    gain: N('Share of the error applied', '', 0.05),
    widebandDelay: N('Wideband delay (s)', '', 0.05),
    highLoad: N('High load from (g/rev)', 'Above this the lean-under-load check applies.', 0.1),
    richVolts: N('Narrow-band should read above (V)', 'In power mode, on the stock sensor.', 0.05),
    dutyWarn: N('Report injector duty above (%)', '', 1),
  },
};

const num = (v) => (v === null || v === undefined ? NaN : v);
const cellKey = (id, r, c) => `${id}|${r}|${c}`;

export default {
  id: 'auto',
  title: 'Auto-tune',
  mount(host, app, arg) {
    const mem = app.memory.auto || (app.memory.auto = { module: 'maf', options: {}, logs: null, picked: {}, heat: {} });
    if (arg && MODULES.some((m) => m.id === arg)) mem.module = arg;
    const root = h('div', { class: 'auto' });
    host.append(root);
    const side = h('div', { class: 'auto-side' });
    const main = h('div', { class: 'auto-main' });
    let defaults = null;
    let view = null;          // proposal view of the selected module
    let mapViews = {};        // map id → map view (axes and layers)
    let charts = [];
    let busy = false;
    let dead = false;
    let shownRev = -1;
    let logRow = null;        // the row "Logs to analyse" as it is on the screen
    let head = null;          // the card with the logs, the settings and the Run button
    let asked = 0;            // counts the times the result was asked for
    let loading = 0;          // requests for the whole result that are on their way
    // "Overwrite conflicting cells too" is asked for one accept at a time. It
    // counts for the result on screen only: it is dropped after every accept,
    // when the result is drawn again, when the analysis is run again, and
    // with another analysis or another tune. A tick left standing would let
    // a later "Accept everything" write over a cell changed by hand.
    let force = false;

    const picked = () => (mem.picked[mem.module] || (mem.picked[mem.module] = new Set()));
    const opts = () => {
      if (!mem.options[mem.module]) mem.options[mem.module] = { ...(defaults ? defaults[mem.module] : {}) };
      return mem.options[mem.module];
    };
    const logIds = () => {
      const all = app.state.logs.map((l) => l.id);
      if (!mem.logs) return all;
      const chosen = all.filter((id) => mem.logs.has(id));
      return chosen;
    };

    async function loadProposal() {
      // The answer to a request counts only while no later one was sent:
      // of two answers, the one asked for last is the one that is drawn.
      const mine = ++asked;
      loading++;
      view = null;
      mapViews = {};
      force = false;
      try {
        const r = await api.get('/api/autotune/proposal?module=' + mem.module);
        if (dead || mine !== asked) return;
        view = r.view;
        if (view) await loadMaps();
        if (dead || mine !== asked) return;
      } catch (e) { app.toast('danger', e.message); } finally { loading--; }
      shownRev = app.state.draft ? app.state.draft.rev : -1;
      drawMain();
      // News that came while this was on its way was left for this moment
      // (see update): the state says something else about the result than
      // the answer does, so the result is asked for once more.
      const p = (app.state.proposals || {})[mem.module];
      if (view && p && !!p.outdated !== !!view.outdated) refreshResult();
    }

    // The program marked the result on this screen: a log it was worked out
    // from was read again, and its suggestions are no longer accepted. The
    // result is fetched and drawn again with that said. The card above it is
    // left as it is, so a setting that is being typed stays.
    async function refreshResult() {
      const mine = ++asked;
      const module = mem.module;
      const was = view;
      let r;
      try { r = await api.get('/api/autotune/proposal?module=' + module); } catch (e) { return; } // the next news asks again
      // This screen went on meanwhile (another analysis was chosen, the
      // analysis was run or suggestions were accepted here): what it shows
      // now is newer than this answer.
      if (dead || mine !== asked || module !== mem.module || !was || view !== was) return;
      // Another result than the one on the screen (the analysis was run
      // again in another window) is drawn the long way.
      if (!r.view || r.view.run !== was.run) { loadProposal(); return; }
      view = r.view;
      force = false;
      drawResult();
    }

    async function loadMaps() {
      mapViews = {};
      for (const mc of view.proposal.maps) {
        try { mapViews[mc.mapId] = await api.get('/api/map?id=' + encodeURIComponent(mc.mapId)); } catch (e) { /* shown without axes */ }
      }
    }

    async function run() {
      const ids = logIds();
      if (!ids.length) { app.toast('info', 'Tick at least one log to analyse.'); return; }
      busy = true;
      force = false;
      drawMain();
      const r = await app.run(() => api.post('/api/autotune/run', { module: mem.module, logs: ids, options: opts() }));
      busy = false;
      if (dead) return;
      if (r) {
        view = r.view;
        // Show the settings the analysis worked with: one outside its limits
        // was moved, and the result has a note that says so.
        if (view.proposal.options) mem.options[mem.module] = { ...opts(), ...view.proposal.options };
        picked().clear();
        await loadMaps();
        shownRev = r.state.draft.rev;
        app.setState(r.state);
        const n = view.pending;
        const held = heldCount();
        app.toast(n ? 'ok' : 'info', (n ? `${view.proposal.title}: ${plural(n, 'suggestion')}` : `${view.proposal.title}: nothing to change`) + (held ? `; ${plural(held, 'change')} held (listed with the map).` : '.'));
      }
      drawSide();
      drawMain();
    }

    async function accept(cells) {
      // rev and run say which draft and which result this screen shows. The
      // program accepts suggestions only for those.
      const body = { module: mem.module, cells: cells || [], force, rev: view ? view.rev : null, run: view ? view.run : null };
      force = false;
      const r = await app.run(() => api.post('/api/autotune/apply', body));
      if (!r) { drawMain(); return; }
      view = r.view;
      picked().clear();
      const res = r.result;
      let msg = `${plural(res.changes.length, 'cell')} written to the draft`;
      if (res.overwritten) msg += ` (${res.overwritten} of them over a value the draft already held there, as you asked)`;
      if (res.already) msg += `, ${res.already} already held the suggested value`;
      if (res.conflicts) msg += `, ${res.conflicts} skipped because the draft holds something else there`;
      app.toast(res.changes.length ? 'ok' : 'info', msg + '.', res.changes.length ? { label: 'Look at the changes', run: () => app.go('review') } : null);
      (res.notes || []).slice(0, 3).forEach((n) => app.toast('warn', n));
      await loadMaps();
      shownRev = r.state.draft.rev;
      app.setState(r.state);
      drawSide();
      drawMain();
    }

    // ---------- side ----------
    function drawSide() {
      clear(side);
      const ps = app.state.proposals || {};
      for (const m of MODULES) {
        const p = ps[m.id];
        let status = h('span', { class: 's muted', text: 'Not run yet.' });
        if (p) {
          const bits = [];
          if (p.pending) bits.push(`${plural(p.pending, 'suggestion')} waiting`);
          if (p.applied) bits.push(`${p.applied} accepted`);
          if (p.conflict) bits.push(`${p.conflict} in conflict`);
          if (!bits.length) bits.push('nothing to change');
          if (p.held) bits.push(`${p.held} held`);
          status = h('span', { class: 's' }, p.danger ? [icon('danger'), ' '] : p.warn ? [icon('warn'), ' '] : null, bits.join(', '));
          // A log this result was worked out from was read again since, or
          // the reference it read is not the one that is open now. The
          // result itself says which.
          if (p.outdated) status = h('span', { class: 's' }, icon('warn'), ' no longer accepted: run it again');
        }
        side.append(h('button', { class: 'modcard', 'aria-current': String(m.id === mem.module), on: { click: () => app.go('auto', m.id) } },
          h('span', { class: 't', text: m.title }), h('span', { class: 's', text: m.short }), status));
      }
      side.append(h('p', { class: 'small muted', style: { padding: '6px 4px' }, text: 'Every analysis works from the current tune, the one the logs were recorded with, so running it again does not stack corrections. Accepting writes into the draft only.' }));
    }

    // ---------- settings ----------
    function settings() {
      const o = opts();
      const meta = OPTIONS[mem.module];
      const def = defaults ? defaults[mem.module] : {};
      const fields = [];
      for (const [key, m] of Object.entries(meta)) {
        if (!(key in o)) continue;
        const changed = def[key] !== undefined && def[key] !== o[key];
        let control;
        if (m.bool) control = h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: !!o[key], on: { change: (e) => { o[key] = e.target.checked; drawMain(); } } }), m.label);
        else if (m.choices) control = [h('span', { text: m.label }), h('select', { on: { change: (e) => { o[key] = e.target.value; } } }, m.choices.map(([v, label]) => h('option', { value: v, text: label, selected: o[key] === v })))];
        else control = [h('span', { text: m.label }), h('input', { type: 'number', step: m.step || 'any', value: String(o[key]), on: { change: (e) => { const v = Number(e.target.value); if (Number.isFinite(v)) o[key] = v; else e.target.value = String(o[key]); } } })];
        fields.push(h('div', { class: 'field' }, control, m.help || changed ? h('span', { class: 'help' }, m.help || '', changed ? h('b', { text: ` Default: ${def[key]}.` }) : null) : null));
      }
      const anyChanged = Object.keys(meta).some((k) => def[k] !== undefined && def[k] !== o[k]);
      return h('details', { class: 'acc', open: anyChanged },
        h('summary', null, h('b', { text: 'Settings' }), h('span', { class: 'muted small', text: anyChanged ? 'changed from the defaults' : 'cautious defaults' })),
        h('div', { class: 'opts' }, fields),
        anyChanged ? h('div', { style: { marginTop: '8px' } }, h('button', { class: 'small', text: 'Back to the defaults', on: { click: () => { mem.options[mem.module] = { ...def }; drawMain(); } } })) : null);
    }

    // ---------- results ----------
    function sampleLine(s) {
      if (!s || !s.total) return null;
      const rej = Object.entries(s.rejected || {}).sort((a, b) => b[1] - a[1]);
      return h('details', { class: 'acc' },
        h('summary', null, h('span', null, `${s.used.toLocaleString('en-US')} of ${s.total.toLocaleString('en-US')} log samples were used`), h('span', { class: 'muted small', text: rej.length ? 'why the rest were left out' : '' })),
        rej.length ? h('table', { class: 'data left', style: { maxWidth: '520px' } }, h('tbody', null, rej.map(([reason, n]) => h('tr', null, h('td', { text: reason }), h('td', { class: 'num', text: n.toLocaleString('en-US') }), h('td', { class: 'num muted', text: (100 * n / s.total).toFixed(1) + ' %' }))))) : null);
    }

    // The logs the result was worked out from, as they were then. The ticks
    // in the first card say what the next run would use.
    function fromLine(from) {
      if (!from || !from.length) return null;
      const since = { closed: '; closed since', 'read again': '; read again since' };
      const one = (f) => `${f.name} (${f.samples.toLocaleString('en-US')} ${f.samples === 1 ? 'sample' : 'samples'}${since[f.now] || ''})`;
      return h('p', { class: 'small muted', text: `Worked out from ${from.length === 1 ? '' : `${from.length} logs: `}${from.map(one).join(', ')}.` });
    }

    const axisLabel = (axis, i) => (axis && axis.labels && axis.labels[i] !== undefined ? axis.labels[i] : String(i + 1));
    const axisTitle = (axis) => (axis ? axis.name + (axis.units ? ` (${axis.units})` : '') : '');
    function where(mv, r, c) {
      if (!mv) return `row ${r + 1}, column ${c + 1}`;
      const parts = [];
      if (mv.y && mv.info.rows > 1) parts.push(`${mv.y.name} ${axisLabel(mv.y, r)}${mv.y.units ? ' ' + mv.y.units : ''}`);
      if (mv.x && mv.info.cols > 1) parts.push(`${mv.x.name} ${axisLabel(mv.x, c)}${mv.x.units ? ' ' + mv.x.units : ''}`);
      return parts.join(' · ') || mv.info.name;
    }

    function stateOf(mc, r, c) { return (view.state[mc.mapId] || {})[`${r},${c}`] || 'pending'; }

    function mirrorsOf(mc) {
      const mv = mapViews[mc.mapId];
      const peers = new Set(((mv && mv.peers) || []).map((p) => p.id));
      return view.proposal.maps.filter((o) => o !== mc && peers.has(o.mapId) && !view.primary.includes(o.mapId) && o.cells.length);
    }

    // cellsWithMirrors turns picked cells of a primary map into the request
    // list, adding the same cells of the map copies that follow it.
    function withMirrors(mc, cells) {
      const out = cells.map((c) => ({ mapId: mc.mapId, row: c.row, col: c.col }));
      for (const m of mirrorsOf(mc)) {
        for (const c of cells) if (m.cells.some((x) => x.row === c.row && x.col === c.col)) out.push({ mapId: m.mapId, row: c.row, col: c.col });
      }
      return out;
    }

    function evidenceTip(mc, mv, r, c, cell, held) {
      const ev = mc.evidence && mc.evidence[r] ? mc.evidence[r][c] : null;
      const rows = [];
      const u = mv && mv.info.units ? ' ' + mv.info.units : '';
      if (cell) {
        rows.push({ key: seriesKey(TUNES.current.color, TUNES.current.shape, false), value: fmtSig(cell.old, 5) + u, name: 'Current' });
        rows.push({ key: seriesKey(TUNES.draft.color, TUNES.draft.shape, false), value: fmtSig(cell.new, 5) + u, name: `Suggested (${signed(cell.new - cell.old, mv ? mv.dec : 2)})` });
      } else if (held) {
        rows.push({ key: seriesKey(TUNES.current.color, TUNES.current.shape, false), value: fmtSig(held.old, 5) + u, name: 'Current' });
        rows.push({ value: fmtSig(held.wanted, 5) + u, name: `Held, would be (${signed(held.wanted - held.old, mv ? mv.dec : 2)})` });
      }
      if (ev && ev.weight > 0) {
        rows.push({ value: fmtSig(ev.mean, 3), name: 'mean ' + mc.quantity.split(',')[0] });
        rows.push({ value: `${fmtSig(ev.min, 3)} to ${fmtSig(ev.max, 3)}`, name: 'range' });
        rows.push({ value: fmtDuration(ev.seconds), name: 'of data on this cell' });
        if (ev.events) rows.push({ value: String(Math.round(ev.events)), name: 'events' });
      } else rows.push({ value: 'none', name: 'log data on this cell' });
      const box = tipRows(where(mv, r, c), rows);
      if (ev?.hold) box.append(h('div', { class: 't-head', text: 'Held: ' + ev.hold }));
      if (cell) box.append(h('div', { class: 't-head', style: { marginTop: '4px' }, text: cell.reason + (stateOf(mc, r, c) === 'applied' ? ' — accepted' : stateOf(mc, r, c) === 'conflict' ? ' — the draft already holds a different value here' : '') }));
      else if (held) box.append(h('div', { class: 't-head', style: { marginTop: '4px' }, text: 'Not suggested, held by: ' + held.why.map((w) => w.what).join('; ') + '. Listed under the map.' }));
      return box;
    }

    function heat(mc, mv) {
      const mode = mem.heat[mc.mapId] || (mc.cells.length || (mc.held || []).length ? 'change' : 'mean');
      const rows = mc.evidence.length;
      const cols = rows ? mc.evidence[0].length : 0;
      const byPos = new Map(mc.cells.map((c) => [`${c.row},${c.col}`, c]));
      const heldPos = new Map((mc.held || []).map((x) => [`${x.row},${x.col}`, x]));
      const lo = cssVar('--seq-lo');
      const hi = cssVar('--seq-hi');
      const mid = cssVar('--div-mid');
      const div = (t) => (t < 0 ? mix(mid, cssVar('--div-neg'), -t) : mix(mid, cssVar('--div-pos'), t));
      let scale = 0;
      for (let r = 0; r < rows; r++) for (let c = 0; c < cols; c++) {
        const ev = mc.evidence[r][c];
        const cell = byPos.get(`${r},${c}`);
        if (mode === 'change' && cell) scale = Math.max(scale, Math.abs(cell.new - cell.old));
        if (mode === 'mean' && ev.weight > 0) scale = Math.max(scale, Math.abs(ev.mean));
        if (mode === 'seconds') scale = Math.max(scale, ev.seconds);
        if (mode === 'events') scale = Math.max(scale, ev.events || 0);
      }
      const t = h('table', { class: 'heat' });
      const head = h('tr', null, h('th', { text: mv ? `${mv.y ? mv.y.name : ''} ↓  ${mv.x ? mv.x.name : ''} →` : '' }));
      for (let c = 0; c < cols; c++) head.append(h('th', { text: axisLabel(mv && mv.x, c) }));
      t.append(h('thead', null, head));
      const body = h('tbody');
      const pk = picked();
      for (let r = 0; r < rows; r++) {
        const tr = h('tr', null, h('th', { text: axisLabel(mv && mv.y, r) }));
        for (let c = 0; c < cols; c++) {
          const ev = mc.evidence[r][c];
          const cell = byPos.get(`${r},${c}`);
          const st = cell ? stateOf(mc, r, c) : '';
          let text = '';
          let rgb = null;
          const held = cell ? null : heldPos.get(`${r},${c}`);
          if (mode === 'change') {
            if (cell) { const d = cell.new - cell.old; text = signed(d, mv ? mv.dec : 1); rgb = div(scale ? d / scale : 0); }
            else if (held) text = 'held';
          } else if (mode === 'mean') {
            if (ev.weight > 0) { text = fmtSig(ev.mean, 2); rgb = div(scale ? ev.mean / scale : 0); }
          } else if (mode === 'seconds') {
            if (ev.seconds >= 0.05) { text = ev.seconds >= 10 ? String(Math.round(ev.seconds)) : ev.seconds.toFixed(1); rgb = mix(lo, hi, scale ? Math.sqrt(ev.seconds / scale) : 0); }
          } else if (ev.events) { text = String(Math.round(ev.events)); rgb = mix(lo, hi, scale ? ev.events / scale : 0); }
          const td = h('td', { data: { r, c }, text: (st === 'applied' ? '✓ ' : st === 'conflict' ? '! ' : '') + text });
          if (rgb) { td.style.background = rgbCss(rgb); td.style.color = inkOn(rgb); }
          if (held) {
            td.classList.add('held');
            td.setAttribute('aria-label', `${where(mv, r, c)}: held, would go from ${held.old} to ${held.wanted}`);
          }
          if (cell) {
            td.classList.add('pick');
            if (st === 'applied') td.classList.add('applied');
            if (pk.has(cellKey(mc.mapId, r, c))) td.classList.add('on');
            td.tabIndex = 0;
            td.setAttribute('role', 'checkbox');
            td.setAttribute('aria-checked', String(pk.has(cellKey(mc.mapId, r, c))));
            td.setAttribute('aria-label', `${where(mv, r, c)}: ${cell.old} to ${cell.new}`);
          }
          tr.append(td);
        }
        body.append(tr);
      }
      t.append(body);
      const toggle = (td) => {
        const r = Number(td.dataset.r);
        const c = Number(td.dataset.c);
        if (!byPos.has(`${r},${c}`) || stateOf(mc, r, c) === 'applied') return;
        const k = cellKey(mc.mapId, r, c);
        if (pk.has(k)) pk.delete(k); else pk.add(k);
        drawMain();
      };
      t.addEventListener('click', (e) => { const td = e.target.closest('td.pick'); if (td) toggle(td); });
      t.addEventListener('keydown', (e) => { const td = e.target.closest('td.pick'); if (td && (e.key === ' ' || e.key === 'Enter')) { e.preventDefault(); toggle(td); } });
      t.addEventListener('pointermove', (e) => {
        const td = e.target.closest('td[data-r]');
        if (!td) { hideTip(); return; }
        const r = Number(td.dataset.r);
        const c = Number(td.dataset.c);
        showTip(e.clientX, e.clientY, evidenceTip(mc, mv, r, c, byPos.get(`${r},${c}`), heldPos.get(`${r},${c}`)));
      });
      t.addEventListener('pointerleave', hideTip);
      const modes = [['change', 'suggested change'], ['mean', 'measured mean'], ['seconds', 'seconds of data']];
      if (mc.evidence.some((row) => row.some((e) => e.events))) modes.push(['events', 'events']);
      const legend = mode === 'change' || mode === 'mean'
        ? h('span', { class: 'scale' }, scale ? `−${fmtSig(scale, 2)}` : '', h('span', { class: 'bar', style: { background: `linear-gradient(90deg, ${[-1, -0.5, 0, 0.5, 1].map((x) => rgbCss(div(x))).join(',')})` } }), scale ? `+${fmtSig(scale, 2)}` : '')
        : h('span', { class: 'scale' }, '0', h('span', { class: 'bar', style: { background: `linear-gradient(90deg, ${[0, 0.25, 0.5, 0.75, 1].map((x) => rgbCss(mix(lo, hi, x))).join(',')})` } }), fmtSig(scale, 3) + (mode === 'seconds' ? ' s (square-root scale)' : ''));
      return h('div', null,
        h('div', { class: 'row small', style: { margin: '6px 0' } }, h('span', { class: 'muted', text: 'Cells show' }),
          h('span', { class: 'seg' }, modes.map(([id, label]) => h('button', { 'aria-pressed': String(mode === id), text: label, on: { click: () => { mem.heat[mc.mapId] = id; drawMain(); } } }))),
          legend,
          h('span', { class: 'muted', text: mode === 'change' ? 'Click a cell to pick it. ✓ accepted, ! the draft holds another value' + (heldPos.size ? ', “held”: the data asks for a change that the logs speak against or cannot rule out (listed under the map).' : '.') : mc.quantity })),
        h('div', { class: 'gridwrap' }, t));
    }

    function curve(mc, mv, hostEl) {
      // a 1×N or N×1 map: the whole curve with the suggestion laid over it
      const down = mv.info.rows === 1;
      const n = down ? mv.info.cols : mv.info.rows;
      const axis = down ? mv.x : mv.y;
      const at = (layer, i) => (mv[layer] ? num(down ? mv[layer].value[0][i] : mv[layer].value[i][0]) : NaN);
      const cur = Array.from({ length: n }, (_, i) => at('current', i));
      const sug = cur.slice();
      for (const c of mc.cells) sug[down ? c.col : c.row] = c.new;
      const evAt = (i) => (down ? mc.evidence[0][i] : mc.evidence[i][0]);
      const numeric = axis && axis.values && axis.values.length === n && axis.values.every((v) => v !== null && Number.isFinite(v));
      const xOpts = numeric ? { x: axis.values, xFormat: (v) => axisLabel(axis, axis.values.indexOf(v)) } : { labels: Array.from({ length: n }, (_, i) => axisLabel(axis, i)) };
      const labels = { labels: Array.from({ length: n }, (_, i) => axisLabel(axis, i)) };
      const series = [];
      if (mv.reference) series.push({ name: 'Reference', color: TUNES.reference.color, shape: TUNES.reference.shape, y: Array.from({ length: n }, (_, i) => at('reference', i)) });
      series.push({ name: 'Current', color: TUNES.current.color, shape: TUNES.current.shape, y: cur });
      series.push({ name: 'Draft if accepted', color: TUNES.draft.color, shape: TUNES.draft.shape, y: sug });
      const a = h('div');
      const b = h('div');
      const c = h('div');
      add(hostEl, [a, h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))', marginTop: '10px' } }, b, c)]);
      charts.push(new XYChart(a, { title: 'The whole curve', xLabel: axisTitle(axis), yLabel: mv.info.units, unit: mv.info.units, series, height: 260, directLabels: true, yFormat: (v) => v.toFixed(Math.min(4, mv.dec)), ...xOpts }));
      const rel = cur.map((v, i) => (Number.isFinite(v) && v !== 0 && sug[i] !== v ? 100 * (sug[i] - v) / Math.abs(v) : (sug[i] !== v ? NaN : 0)));
      charts.push(new XYChart(b, { title: 'Suggested change', subtitle: 'per cell, % of the current value', xLabel: axisTitle(axis), unit: '%', height: 200, zero: true,
        series: [{ name: 'Suggested change', color: TUNES.draft.color, type: 'bars', y: rel }], yFormat: (v) => signed(v, 2), ...labels }));
      charts.push(new XYChart(c, { title: 'Evidence', subtitle: mc.quantity, xLabel: axisTitle(axis), height: 200, zero: true,
        series: [{ name: 'Measured mean', color: '--measured', type: 'bars', y: Array.from({ length: n }, (_, i) => (evAt(i).weight > 0 ? evAt(i).mean : NaN)) }], yFormat: (v) => signed(v, 2), ...labels }));
    }

    function cellTable(mc, mv) {
      const pk = picked();
      const dec = mv ? mv.dec : 2;
      const rows = mc.cells.map((cell) => {
        const st = stateOf(mc, cell.row, cell.col);
        const ev = mc.evidence[cell.row] ? mc.evidence[cell.row][cell.col] : null;
        const k = cellKey(mc.mapId, cell.row, cell.col);
        return h('tr', null,
          h('td', null, st === 'applied' ? h('span', { class: 'status' }, icon('ok'), 'accepted') : h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: pk.has(k), on: { change: (e) => { if (e.target.checked) pk.add(k); else pk.delete(k); drawMain(); } } }), st === 'conflict' ? h('span', { class: 'status' }, icon('warn'), 'conflict') : 'pick')),
          h('td', { text: where(mv, cell.row, cell.col) }),
          h('td', { class: 'num', text: cell.old.toFixed(dec) }),
          h('td', { class: 'num', style: { fontWeight: 600 }, text: cell.new.toFixed(dec) }),
          h('td', { class: 'num', text: signed(cell.new - cell.old, dec) }),
          h('td', { class: 'num', text: ev && ev.weight > 0 ? fmtSig(ev.mean, 3) : '–' }),
          h('td', { class: 'num', text: ev ? fmtDuration(ev.seconds) : '–' }),
          h('td', { text: cell.reason }));
      });
      return h('details', { class: 'acc' },
        h('summary', null, h('span', { text: `All ${plural(mc.cells.length, 'suggested cell')} as a list` })),
        h('div', { style: { maxHeight: '360px', overflow: 'auto' } }, h('table', { class: 'data left' },
          h('thead', null, h('tr', null, h('th'), h('th', { text: 'Cell' }), h('th', { text: 'Current' }), h('th', { text: 'Suggested' }), h('th', { text: 'Change' }), h('th', { text: 'Measured mean' }), h('th', { text: 'Data' }), h('th', { text: 'Why' }))),
          h('tbody', null, rows))));
    }

    // heldCount is the number of changes of the result on the screen that
    // are held.
    function heldCount() {
      return view ? view.proposal.maps.reduce((n, mc) => n + (mc.held || []).length, 0) : 0;
    }

    // sourceLog returns the log a result names by its place among the logs
    // it was worked out from, while that log is open as it was then: not
    // closed, and not read again since. Null otherwise.
    function sourceLog(n) {
      const s = (view.from || [])[n];
      return s && s.now === 'open' && app.state.logs.some((l) => l.id === s.id && l.added === s.added) ? s : null;
    }

    // showInLog opens the log viewer on such a log at a time. The viewer
    // checks once more that the log it loads is the one read at that time.
    function showInLog(source, t) {
      (app.memory.logs || (app.memory.logs = { id: 0, measured: null, projected: new Set(['spark', 'fuel', 'boostTarget']) })).focus = { id: source.id, added: source.added, t };
      app.go('logs', String(source.id));
    }

    // The changes the data of a cell asks for that are held, because the
    // logs speak against them or cannot rule out what would. They are there
    // to be read: the program does not apply them, and nothing here accepts
    // them.
    function heldTable(mc, mv) {
      const dec = mv ? mv.dec : 2;
      const secs = (s) => (s < 10 ? s.toFixed(1) + ' s' : fmtDuration(s));
      const source = (w) => {
        if (!w.log) return null;
        // The log is named by its place among the logs of this result, not
        // by its name, which two open logs can share.
        const l = sourceLog(w.logN);
        const span = w.to > w.from ? `, the rows from ${fmtTime(w.from)} to ${fmtTime(w.to)}` : '';
        const much = w.secs > 0 ? ` (${secs(w.secs)} on this cell${w.logs > 1 ? ` in ${w.logs} logs` : ''})` : '';
        return h('div', { class: 'small muted' }, `${w.log}, at ${fmtTime(w.at)}${span}${much} `,
          l ? h('button', { class: 'small quiet', text: 'Show in the log', on: { click: () => showInLog(l, w.at) } }) : null);
      };
      const rows = mc.held.map((x) => h('tr', null,
        h('td', { text: where(mv, x.row, x.col) }),
        h('td', { class: 'num', text: x.old.toFixed(dec) }),
        h('td', { class: 'num', text: x.wanted.toFixed(dec) }),
        h('td', { class: 'num', text: signed(x.wanted - x.old, dec) }),
        h('td', { text: x.reason }),
        h('td', null, x.why.map((w) => h('div', { style: { marginBottom: '4px' } }, h('div', { text: w.what }), source(w))))));
      return h('details', { class: 'acc', open: mc.held.length <= 8 },
        h('summary', null, h('span', { text: `${plural(mc.held.length, 'held change')}: asked for by the data, not suggested because of what the logs show or lack` })),
        h('div', { style: { maxHeight: '360px', overflow: 'auto' } }, h('table', { class: 'data left' },
          h('thead', null, h('tr', null, h('th', { text: 'Cell' }), h('th', { text: 'Current' }), h('th', { text: 'Would be' }), h('th', { text: 'Change' }), h('th', { text: 'Asked for by' }), h('th', { text: 'Held by' }))),
          h('tbody', null, rows))));
    }

    function mapSection(mc) {
      const mv = mapViews[mc.mapId];
      const name = view.names[mc.mapId] || mc.mapId;
      const states = mc.cells.map((c) => stateOf(mc, c.row, c.col));
      const pending = mc.cells.filter((c, i) => states[i] === 'pending');
      const applied = states.filter((s) => s === 'applied').length;
      const conflict = states.filter((s) => s === 'conflict').length;
      const pk = picked();
      const mine = mc.cells.filter((c) => pk.has(cellKey(mc.mapId, c.row, c.col)));
      const mirrors = mirrorsOf(mc);
      // The draft moved an axis of this map: the suggestions were worked out
      // for the old breakpoints and the program will not apply them.
      const blocked = (view.blocked || {})[mc.mapId];
      // A log this result was worked out from was read again since: nothing
      // of it is accepted. The Result card says why.
      const old = !!view.outdated;
      const held = (mc.held || []).length;
      const card = h('div', { class: 'card' },
        h('div', { class: 'row' }, h('h3', { text: name }),
          h('span', { class: 'chip', text: [[pending.length ? `${pending.length} waiting` : '', applied ? `${applied} accepted` : '', conflict ? `${conflict} in conflict` : ''].filter(Boolean).join(' · ') || 'no suggestions', held ? `${held} held` : ''].filter(Boolean).join(' · ') }),
          h('span', { class: 'spacer' }),
          mine.length && !blocked && !old ? h('button', { class: 'primary', text: `Accept the ${plural(mine.length, 'picked cell')}`, on: { click: () => accept(withMirrors(mc, mine)) } }) : null,
          pending.length && !blocked && !old ? h('button', { text: `Accept all ${pending.length} in this map`, on: { click: () => accept(withMirrors(mc, pending)) } }) : null,
          h('button', { class: 'quiet', text: 'Open the map', on: { click: () => app.go('maps', mc.mapId) } })),
        blocked ? h('div', { class: 'notice' }, icon('warn'), h('div', { text: blocked })) : null,
        mirrors.length && !blocked && !old ? h('p', { class: 'small muted', text: `Accepting a cell here also changes the same cell in ${mirrors.map((m) => view.names[m.mapId] || m.mapId).join(' and ')}, where the copy held the same value.` }) : null);
      // Cells the protection readings hold that are not among the held
      // changes listed further down: the fuelling check and the airflow
      // analysis name a hold with the evidence of its cell.
      const listed = new Set((mc.held || []).map((x) => x.row + ',' + x.col));
      const holds = [];
      mc.evidence.forEach((row, r) => row.forEach((ev, c) => {
        if (ev.hold && !listed.has(r + ',' + c)) holds.push(h('li', null, h('b', { text: where(mv, r, c) }), ' · ' + ev.hold));
      }));
      if (holds.length) {
        card.append(h('details', null,
          h('summary', { text: `${plural(holds.length, 'cell')} held by the protection readings` }), h('ul', null, holds)));
      }
      if (!mc.cells.length && !held && !holds.length) {
        // Nothing suggested here: show the evidence once, not again for a
        // map that shares it with one that does have suggestions.
        if (!mc.evidence.some((row) => row.some((e) => e.weight > 0))) return null;
        if (view.proposal.maps.some((o) => o !== mc && o.cells.length && o.quantity === mc.quantity && view.primary.includes(o.mapId))) return null;
      }
      if (mv && (mv.info.rows === 1 || mv.info.cols === 1) && mv.info.rows * mv.info.cols > 1) curve(mc, mv, card);
      else if (mc.evidence.length) card.append(heat(mc, mv));
      if (mc.cells.length) card.append(cellTable(mc, mv));
      if (held) card.append(heldTable(mc, mv));
      return card;
    }

    function extras(p) {
      const out = [];
      const ex = p.extra || {};
      if (Array.isArray(ex.byRpm) && ex.byRpm.length) {
        const bins = ex.byRpm;
        const labels = bins.map((b) => String(Math.round(b.rpm)));
        const card = h('div', { class: 'card' }, h('h3', { text: 'Boost against its target, by engine speed' }));
        const a = h('div');
        const b = h('div');
        card.append(h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(340px, 1fr))' } }, a, b));
        charts.push(new XYChart(a, { title: 'Manifold pressure', subtitle: 'absolute', xLabel: 'Engine speed (rpm)', unit: 'kPa', yLabel: 'kPa', height: 230, labels, directLabels: true,
          series: [
            { name: 'Target', color: TUNES.current.color, shape: 'circle', y: bins.map((x) => num(x.target)) },
            { name: 'Measured, mean', color: '--measured', shape: 'square', y: bins.map((x) => num(x.actual)) },
            { name: 'Measured, peak', color: '--measured', shape: 'triangle', type: 'points', y: bins.map((x) => num(x.peak)) }] }));
        charts.push(new XYChart(b, { title: 'Correction the ECU added', subtitle: 'to the base wastegate duty', xLabel: 'Engine speed (rpm)', unit: '% duty', height: 230, labels, zero: true,
          series: [{ name: 'Mean correction', color: '--measured', type: 'bars', y: bins.map((x) => num(x.trim)) }], yFormat: (v) => signed(v, 1) }));
        out.push(card);
      }
      if (Array.isArray(ex.events) && ex.events.length) {
        // Retard that was already there when it was first read: the log shows
        // that it was in effect, not where the knock began.
        const inPlace = ex.events.some((e) => e.inPlace);
        // A step seen between two readings that lay more than one row or one
        // column of the spark map apart: listed where the retard was read as
        // well, for another reason.
        const apart = ex.events.some((e) => e.apart && !e.inPlace);
        // An intake temperature is listed as it was logged; it is not taken
        // as the temperature of the air (logdata/intake.go).
        const intake = ex.events.some((e) => Number.isFinite(num(e.iat)));
        out.push(h('div', { class: 'card' }, h('h3', { text: 'Knock events' }),
          h('p', { class: 'small muted', text: `${plural(ex.eventsTotal || ex.events.length, 'event')} in the analysed logs` + ((ex.eventsTotal || 0) > ex.events.length ? `; the ${ex.events.length} deepest are listed.` : ', deepest first.') }),
          inPlace ? h('p', { class: 'small muted', text: '“Already in place” means the retard was there when it was first read: at the start of a recording, after a pause, or after rows without a reading. Such an event is listed where the retard was read. Where the knock began is not known, so no timing is restored while such an event is in the logs.' }) : null,
          apart ? h('p', { class: 'small muted', text: '“A step back, listed where it was read” means the reading before the step lay more than one row or one column of the spark map away: a quick change of load or engine speed, or a slow log. Such an event is not placed between the two readings but where the retard was read. The knock may have begun on a cell between the two, so no timing is restored on those cells or on the ones next to them.' }) : null,
          intake ? h('p', { class: 'small muted', text: 'The intake temperature is shown as it was logged. It is not taken as the temperature of the air, and nothing is said about the air from it: nothing in a log shows that a sensor for it is fitted.' }) : null,
          h('div', { style: { maxHeight: '300px', overflow: 'auto' } }, h('table', { class: 'data' },
            h('thead', null, h('tr', null, h('th', { text: 'Log' }), h('th', { text: 'Time' }), h('th', { text: 'Engine speed' }), h('th', { text: 'Load' }), h('th', { text: 'Correction' }), h('th', { text: 'Seen as' }), h('th', { text: 'Advance multiplier' }), h('th', { text: 'Intake temperature as logged' }), h('th'))),
            h('tbody', null, ex.events.map((e) => {
              const log = sourceLog(e.sourceIndex);
              return h('tr', null, h('td', { text: e.log }), h('td', { text: fmtTime(e.time) }), h('td', { text: Math.round(e.rpm) + ' rpm' }), h('td', { text: fmtSig(e.load, 3) + ' g/rev' }),
                h('td', { text: '−' + num(e.depth).toFixed(1) + '°' }), h('td', { text: e.inPlace ? 'already in place' : e.apart ? 'a step back, listed where it was read' : 'a step back' }), h('td', { text: Number.isFinite(num(e.iam)) ? num(e.iam).toFixed(2) : '–' }), h('td', { text: Number.isFinite(num(e.iat)) ? Math.round(e.iat) + ' °C' : '–' }),
                h('td', null, log ? h('button', { class: 'small quiet', text: 'Show in the log', on: { click: () => showInLog(log, e.time) } }) : 'Original recording unavailable'));
            }))))));
      }
      return out;
    }

    // The logs a run works from, each with its tick.
    function logChoice() {
      const logs = app.state.logs;
      const chosen = new Set(logIds());
      logRow = h('div', { class: 'row', style: { margin: '8px 0' } }, h('span', { class: 'muted small', text: 'Logs to analyse:' }),
        logs.map((l) => h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: chosen.has(l.id), on: { change: (e) => { if (!mem.logs) mem.logs = new Set(logs.map((x) => x.id)); if (e.target.checked) mem.logs.add(l.id); else mem.logs.delete(l.id); } } }), l.name)));
      return logRow;
    }

    function drawMain() {
      const keepScroll = main.scrollTop;
      for (const c of charts) c.destroy();
      charts = [];
      hideTip();
      clear(main);
      const mod = MODULES.find((m) => m.id === mem.module);
      // A tune that can only be looked at is not analysed: the program
      // refuses, and the screen says so before it is asked.
      const lookOnly = app.state.current.viewOnly || '';
      head = h('div', { class: 'card' },
        h('h2', { text: mod.title }),
        h('p', { class: 'muted', style: { maxWidth: '900px' }, text: mod.about }),
        lookOnly ? h('div', { class: 'notice', style: { margin: '8px 0' } }, icon('warn'), h('div', null, h('b', { text: 'No analysis is run on this tune. ' }), lookOnly)) : null,
        logChoice(),
        settings(),
        h('div', { class: 'row', style: { marginTop: '10px' } },
          h('button', { class: 'primary', disabled: busy || !!lookOnly, title: lookOnly ? 'The tune that is open can only be looked at.' : '', text: busy ? 'Analysing…' : view ? 'Run again' : 'Run the analysis', on: { click: run } }),
          view ? h('span', { class: 'small muted', text: 'Results below are from the last run. Change a setting or the logs and run again to replace them.' }) : null));
      main.append(head);
      drawResult();
      main.scrollTop = keepScroll;
    }

    // Everything below the first card: the result, its maps and its charts.
    function drawResult() {
      const keepScroll = main.scrollTop;
      for (const c of charts) c.destroy();
      charts = [];
      hideTip();
      while (head && head.nextSibling) head.nextSibling.remove();
      if (view) {
        const p = view.proposal;
        const pk = picked();
        // A log this result was worked out from was read again since, or
        // the reference tune it read is not the one that is open now. The
        // program accepts nothing of it any more, so nothing is offered.
        const old = !!view.outdated;
        const result = h('div', { class: 'card' },
          h('div', { class: 'row' }, h('h3', { text: 'Result' }),
            h('span', { class: 'chip strong', text: `${view.pending} waiting · ${view.applied} accepted · ${view.conflict} in conflict` + (heldCount() ? ` · ${heldCount()} held` : '') }),
            h('span', { class: 'spacer' }),
            view.conflict && !old ? h('label', { class: 'check small', title: 'A conflict is a cell the draft has already changed to something other than the suggestion.' }, h('input', { type: 'checkbox', checked: force, on: { change: (e) => { force = e.target.checked; drawMain(); } } }), 'Overwrite conflicting cells too, this once') : null,
            pk.size ? h('button', { class: 'quiet', text: `Clear the ${plural(pk.size, 'pick')}`, on: { click: () => { pk.clear(); drawMain(); } } }) : null,
            (view.pending || (view.conflict && force)) && !old && !Object.keys(view.blocked || {}).length ? h('button', { class: 'primary', text: force ? 'Accept everything, conflicts too' : 'Accept everything', on: { click: () => accept(null) } }) : null,
            old ? h('button', { class: 'primary', disabled: busy, text: 'Run again', on: { click: run } }) : null),
          old ? h('div', { class: 'notice', style: { margin: '8px 0' } }, icon('warn'), h('div', { text: view.outdated })) : null,
          h('p', { text: p.summary || '' }),
          fromLine(view.from),
          sampleLine(p.samples),
          (p.findings || []).length ? h('div', { style: { marginTop: '6px' } }, p.findings.map(findingRow)) : null);
        main.append(result);
        for (const mc of p.maps) {
          if (!view.primary.includes(mc.mapId)) continue;
          const sec = mapSection(mc);
          if (sec) main.append(sec);
        }
        add(main, extras(p));
      }
      main.scrollTop = keepScroll;
    }

    function build() {
      clear(root);
      if (!app.state.current || !app.state.logs.length) {
        root.style.display = 'block';
        root.append(h('div', { class: 'empty' }, h('h2', { text: !app.state.current ? 'No tune is open' : 'No log is open' }),
          h('p', { text: 'The analyses need the tune that is in the car and at least one log recorded with it. Open both on the Start page.' }),
          h('button', { class: 'primary', text: 'Go to Start', on: { click: () => app.go('start') } })));
        return false;
      }
      root.style.display = '';
      add(root, [side, main]);
      drawSide();
      drawMain();
      return true;
    }

    (async () => {
      try { defaults = await api.get('/api/autotune/options'); } catch (e) { defaults = {}; }
      if (dead) return;
      if (build()) loadProposal();
    })();

    return {
      navigate(a) {
        if (a && MODULES.some((m) => m.id === a) && a !== mem.module) { mem.module = a; main.scrollTop = 0; drawSide(); drawMain(); loadProposal(); }
      },
      update(st, prev) {
        const had = prev && prev.current && prev.logs.length;
        const has = st.current && st.logs.length;
        if (!!had !== !!has || (prev && prev.current && st.current && prev.current.sha256 !== st.current.sha256)) { if (build()) loadProposal(); return; }
        if (!has) return;
        drawSide();
        // A log that was opened or closed without this screen asking (the
        // folder watcher opened it, a recording ended): the logs a run would
        // work from are listed again, with their ticks. Only that row is
        // drawn again, so a setting that is being typed stays as it is.
        const ids = (s) => s.logs.map((l) => l.id).join();
        if (st.draft.rev !== shownRev) { loadProposal(); return; }
        if (prev && ids(prev) !== ids(st) && logRow && logRow.isConnected) logRow.replaceWith(logChoice());
        // The program marked the result that is on this screen, without this
        // screen asking: a log it was worked out from was read again. Only
        // the result is drawn again, for the same reason as above.
        const p = (st.proposals || {})[mem.module];
        if (!loading && view && p && !!p.outdated !== !!view.outdated) refreshResult();
      },
      // The program refused a step because this screen was out of date. The
      // result may be another one although the draft is the same (the
      // analysis was run again elsewhere), so it is fetched again.
      stale() { loadProposal(); },
      retheme() { drawMain(); },
      destroy() { dead = true; for (const c of charts) c.destroy(); hideTip(); },
    };
  },
};
