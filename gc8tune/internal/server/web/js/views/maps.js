// Maps: every table of the tune with the current tune, the draft and the
// reference laid over each other, the tools to edit the draft, and what a
// channel of the open logs read where the engine ran on the table.
import * as api from '../api.js';
import { h, clear, add, icon, tuneKey, TUNES, fmtSig, signed, plural, cssVar, mix, rgbCss, inkOn, showTip, hideTip, tipRows, seriesKey, fmtDuration } from '../util.js';
import { readNumber, readBlock } from '../number.js';
import { XYChart } from '../charts.js';

const VIEWS = {
  draft: { layer: 'draft', name: 'Draft' },
  current: { layer: 'current', name: 'Current' },
  reference: { layer: 'reference', name: 'Reference', needsRef: true },
  'd-c': { a: 'draft', b: 'current', name: 'Draft minus current' },
  'd-r': { a: 'draft', b: 'reference', name: 'Draft minus reference', needsRef: true },
  'c-r': { a: 'current', b: 'reference', name: 'Current minus reference', needsRef: true },
  // What a channel of the open logs read on the rows nearest to each cell.
  logged: { logged: true, name: 'Logged' },
};

// What a cell of the logged view shows of the readings of its rows.
const STATS = { mean: 'mean', min: 'lowest', max: 'highest' };

const num = (v) => (v === null || v === undefined ? NaN : v);

// What a pasted number does to the value already in the cell.
const PASTE = {
  set: { name: 'replaces', fn: (cur, v) => v },
  add: { name: 'is added', fn: (cur, v) => cur + v },
  sub: { name: 'is subtracted', fn: (cur, v) => cur - v },
  mul: { name: 'multiplies', fn: (cur, v) => cur * v },
  div: { name: 'divides', fn: (cur, v) => cur / v },
};

function dims(m) {
  if (m.flag) return 'switch';
  if (m.rows === 1 && m.cols === 1) return 'value';
  return `${m.rows}×${m.cols}`;
}

export default {
  id: 'maps',
  title: 'Maps',
  mount(host, app, arg) {
    const mem = app.memory.maps || (app.memory.maps = { filter: 'all', search: '', show: 'draft', shade: 'auto', mirror: true, expert: false, dir: 'x', amount: '' });
    const root = h('div', { class: 'maps' });
    host.append(root);

    let list = null;
    let mv = null;
    let trace = null;
    let traceKey = '';
    let loggedSel = null;
    let loggedDec = 2;
    let mapId = arg || app.memory.mapId || '';
    // The map that is drawn (mv) is not always the map that is chosen
    // (mapId): after another map is chosen, the one before stays on the
    // screen until the answer for the new one is in. Everything this screen
    // sends or asks for goes by the map that is drawn, and while the two
    // differ the screen takes no changes (see switching and editable).
    // mapAsk counts the requests for a map: only the answer to the last one
    // is drawn, whatever order the answers come in.
    let mapAsk = 0;
    let anchor = { r: 0, c: 0 };
    let focus = { r: 0, c: 0 };
    let cells = [];
    let editor = null;
    // The shading by where the logs ran has new numbers, and the table has
    // not been drawn with them because a cell was being typed (see loadTrace).
    let shadeDue = false;
    let dragging = false;
    let chart = null;
    let liveTd = null;
    let loadedFor = '';
    let dead = false;

    const side = h('div', { class: 'maps-side' });
    const main = h('div', { class: 'maps-main' });
    const listBox = h('div', { class: 'maps-list' });
    const gridWrap = h('div', { class: 'gridwrap', tabindex: 0, role: 'grid', 'aria-label': 'Map values' });
    const chartHost = h('div');
    const details = h('div', { class: 'card' });

    // ---------- data ----------
    const tunesKey = () => { const s = app.state; return (s.current ? s.current.sha256 : '') + '|' + (s.reference ? s.reference.sha256 : ''); };

    async function loadList() {
      list = await api.get('/api/maps');
      if (!mapId || !list.maps.some((m) => m.id === mapId)) {
        // start on the first full table of the first category that has one
        let first = null;
        for (const cat of list.categories) {
          first = list.maps.find((m) => m.cat === cat.id && m.known && !m.isAxis && m.rows > 1 && m.cols > 1);
          if (first) break;
        }
        first = first || list.maps[0];
        mapId = first ? first.id : '';
      }
      app.memory.mapId = mapId;
      drawSide();
    }

    const switching = () => !!mv && mv.info.id !== mapId;
    // While the drawn map is not the chosen one, its controls are switched
    // off for real and not only shaded: a key reaches a button the pointer
    // cannot. They come back when the screen is drawn again, which the
    // answer for the chosen map does (and so does going back to the drawn
    // one when that answer does not come).
    function markSwitching() {
      const on = switching();
      main.classList.toggle('switching', on);
      if (on) main.setAttribute('aria-busy', 'true'); else main.removeAttribute('aria-busy');
      if (!on) return;
      for (const el of main.querySelectorAll('button, input, select, textarea')) {
        if (!el.disabled) { el.disabled = true; el.dataset.held = '1'; }
      }
    }

    async function loadMap(keepSelection) {
      const ask = ++mapAsk;
      if (!mapId) { mv = null; drawMain(); return; }
      markSwitching();
      let got;
      try {
        got = await api.get('/api/map?id=' + encodeURIComponent(mapId));
      } catch (e) {
        // The map that was chosen did not come. The one on the screen is
        // the chosen one again, so that it can be worked on.
        if (!dead && ask === mapAsk && switching()) {
          mapId = mv.info.id;
          app.memory.mapId = mapId;
          if (list) drawList();
          drawMain();
        }
        throw e;
      }
      // An answer that is not for the last request is dropped: another map
      // was chosen since, or the same one was asked for again after a change.
      if (dead || ask !== mapAsk) return;
      const sameShape = mv && mv.info.id === got.info.id && keepSelection;
      mv = got;
      if (!sameShape) { anchor = { r: 0, c: 0 }; focus = { r: 0, c: 0 }; }
      focus.r = Math.min(focus.r, mv.info.rows - 1); focus.c = Math.min(focus.c, mv.info.cols - 1);
      anchor.r = Math.min(anchor.r, mv.info.rows - 1); anchor.c = Math.min(anchor.c, mv.info.cols - 1);
      drawMain();
      loadTrace();
    }

    async function loadTrace() {
      // The driving is placed on the map that is drawn, not on one that was
      // chosen and is still on its way.
      if (!mv) return;
      const shown = mv.info.id;
      const ids = app.state.logs.map((l) => l.id);
      // The driving is placed on the axes the table shows, so a moved
      // breakpoint (or its undo) must fetch the placement again.
      const axes = [mv.x, mv.y].map((a) => (a && a.values ? a.values.join(',') : '')).join('/');
      // A log that was read again (its file grew) is the same entry with a
      // new time of reading, and is placed again.
      // The channel that is laid over the table is worked out along with it.
      const ch = loggedOn() ? mem.logged : '';
      const key = shown + '|' + app.state.logs.map((l) => l.id + '@' + l.added).join(',') + '|' + tunesKey() + '|' + axes + '|' + ch;
      if (!ids.length) {
        // The last log was closed: nothing is left to shade by or to show.
        const had = !!trace;
        trace = null; traceKey = '';
        if (had) traceArrived();
        return;
      }
      if (key === traceKey) return;
      traceKey = key;
      try {
        const t = await api.get(`/api/trace?map=${encodeURIComponent(shown)}&logs=${ids.join(',')}` + (ch ? '&channel=' + encodeURIComponent(ch) : ''));
        if (dead || key !== traceKey) return;
        trace = t;
        if (t.logged) loggedDec = decimalsFor(t.logged);
      } catch (e) {
        if (dead || key !== traceKey) return;
        trace = null;
        if (ch) app.toast('danger', e.message);
      }
      traceArrived();
    }

    // A log can be opened without this screen asking (the folder watcher, a
    // recording that ends). Drawing the table again would throw away a
    // value that is being typed into a cell, so the table waits for it.
    function traceArrived() {
      fillLogged();
      if (mem.shade === 'logs' || loggedOn()) { if (editor) shadeDue = true; else drawTable(); }
      drawDetails();
    }

    // Decimals for the readings of a logged channel: four significant
    // digits of the largest reading, and no more than four decimals.
    function decimalsFor(lv) {
      let top = 0;
      for (const which of ['min', 'max']) for (const row of lv[which] || []) for (const x of row) { const y = Math.abs(num(x)); if (Number.isFinite(y)) top = Math.max(top, y); }
      return top > 0 ? Math.max(0, Math.min(4, 3 - Math.floor(Math.log10(top)))) : 2;
    }

    async function reloadAll(keepSelection) {
      try {
        await loadList();
        await loadMap(keepSelection);
        loadedFor = tunesKey() + '|' + app.state.draft.rev;
      } catch (e) {
        app.toast('danger', e.message);
      }
    }

    // ---------- side list ----------
    function drawSide() {
      clear(side);
      const search = h('input', { type: 'search', placeholder: 'Find a map…', value: mem.search, 'aria-label': 'Find a map', on: { input: (e) => { mem.search = e.target.value; drawList(); } } });
      const changed = list.maps.filter((m) => m.changed > 0).length;
      const ref = list.maps.filter((m) => m.vsRef > 0).length;
      const hasRef = !!app.state.reference;
      if (mem.filter === 'ref' && !hasRef) mem.filter = 'all';
      const fb = (id, label, title, disabled) => h('button', { 'aria-pressed': String(mem.filter === id), title, disabled, text: label, on: { click: () => { mem.filter = id; drawSide(); } } });
      add(side, [h('div', { class: 'tools' }, search,
        h('div', { class: 'seg' }, fb('all', 'All', 'Every map in the tune'), fb('changed', `Changed ${changed}`, 'Maps the draft changes'), fb('ref', `Differs ${hasRef ? ref : ''}`, hasRef ? 'Maps in which the draft differs from the reference' : 'Open a reference tune to use this', !hasRef))), listBox]);
      drawList();
    }

    function drawList() {
      clear(listBox);
      const q = mem.search.trim().toLowerCase();
      const pass = (m) => {
        if (mem.filter === 'changed' && !(m.changed > 0)) return false;
        if (mem.filter === 'ref' && !(m.vsRef > 0)) return false;
        if (q && !(m.name.toLowerCase().includes(q) || m.id.toLowerCase().includes(q))) return false;
        return true;
      };
      const cats = [...list.categories];
      const known = new Set(cats.map((c) => c.id));
      if (list.maps.some((m) => !known.has(m.cat))) cats.push({ id: '', name: 'Other' });
      let shown = 0;
      for (const cat of cats) {
        const items = list.maps.filter((m) => (known.has(m.cat) ? m.cat === cat.id : cat.id === '') && pass(m));
        if (!items.length) continue;
        listBox.append(h('div', { class: 'cat', text: cat.name }));
        for (const m of items) {
          shown++;
          listBox.append(h('button', { class: 'item', 'aria-current': String(m.id === mapId), title: m.id, on: { click: () => app.go('maps', m.id) } },
            h('span', { class: 'nm', text: m.name }),
            m.changed > 0 ? h('span', { class: 'key', title: `${plural(m.changed, 'cell')} changed in the draft` }, seriesKey(TUNES.draft.color, TUNES.draft.shape, false), String(m.changed)) : null,
            mem.filter === 'ref' && m.vsRef > 0 ? h('span', { class: 'key', title: `${plural(m.vsRef, 'cell')} differ from the reference` }, seriesKey(TUNES.reference.color, TUNES.reference.shape, false), String(m.vsRef)) : null,
            h('span', { class: 'dim', text: dims(m) })));
        }
      }
      if (!shown) listBox.append(h('div', { class: 'empty small', text: mem.filter === 'changed' ? 'The draft does not change any map yet.' : 'No map matches.' }));
    }

    // ---------- helpers on the open map ----------
    const isList = () => mv.info.rows === 1 || mv.info.cols === 1;
    // The logged view is on when a channel was chosen for it. A table then
    // shows the readings instead of a tune; a list gets a column for them.
    const loggedOn = () => mem.show === 'logged' && !!mem.logged;
    const logged = () => (loggedOn() && trace && trace.logged && trace.logged.id === mem.logged ? trace.logged : null);
    const stat = () => (STATS[mem.stat] ? mem.stat : 'mean');
    const loggedVal = (r, c, which) => { const lv = logged(); const mx = lv && lv[which || stat()]; return mx && mx[r] ? num(mx[r][c]) : NaN; };
    const loggedText = (r, c, which) => { const v = loggedVal(r, c, which); return Number.isFinite(v) ? v.toFixed(loggedDec) : ''; };
    const loggedUnits = () => { const lv = logged(); return lv && lv.units ? ' ' + lv.units : ''; };
    const viewMode = () => {
      if (loggedOn()) return 'logged';
      let v = VIEWS[mem.show] && mem.show !== 'logged' ? mem.show : 'draft';
      if (VIEWS[v].needsRef && !mv.reference) v = 'draft';
      return v;
    };
    const val = (layer, r, c) => (mv[layer] ? num(mv[layer].value[r][c]) : NaN);
    const txt = (layer, r, c) => (mv[layer] ? mv[layer].text[r][c] : '');
    const changedCell = (r, c) => txt('draft', r, c) !== txt('current', r, c);
    const refDiffers = (r, c) => !!mv.reference && txt('draft', r, c) !== txt('reference', r, c);
    const rect = () => ({ r0: Math.min(anchor.r, focus.r), r1: Math.max(anchor.r, focus.r), c0: Math.min(anchor.c, focus.c), c1: Math.max(anchor.c, focus.c) });
    const selected = () => { const q = rect(); const out = []; for (let r = q.r0; r <= q.r1; r++) for (let c = q.c0; c <= q.c1; c++) out.push({ r, c }); return out; };
    const stillLoading = 'The map you chose is still being loaded. The one on the screen takes no changes until then. Nothing was changed.';
    const editable = () => {
      if (switching()) return stillLoading;
      if (mv.info.readOnly) return 'This map cannot be edited: ' + mv.info.readOnly;
      if ((mv.info.isAxis || !mv.info.known) && !mem.expert) return mv.info.isAxis ? 'Axis breakpoints can only be edited in expert mode.' : 'This map is not described by the program, so it can only be edited in expert mode.';
      if (!isList() && viewMode() !== 'draft') return 'Switch the table to Draft to edit.';
      return '';
    };
    const axisLabel = (axis, i) => (axis && axis.labels && axis.labels[i] !== undefined ? axis.labels[i] : String(i + 1));
    const axisTitle = (axis) => (axis ? axis.name + (axis.units ? ` (${axis.units})` : '') : '');
    const axisPositions = (axis, n) => (axis && axis.values && axis.values.length === n && axis.values.every((v) => v !== null && Number.isFinite(v)) ? axis.values : Array.from({ length: n }, (_, i) => i));
    function where(r, c) {
      const parts = [];
      if (mv.y && mv.info.rows > 1) parts.push(`${mv.y.name} ${axisLabel(mv.y, r)}${mv.y.units ? ' ' + mv.y.units : ''}`);
      if (mv.x && mv.info.cols > 1) parts.push(`${mv.x.name} ${axisLabel(mv.x, c)}${mv.x.units ? ' ' + mv.x.units : ''}`);
      if (!parts.length) parts.push(mv.info.name);
      return parts.join(' · ');
    }

    // ---------- edits ----------
    function report(res) {
      const n = res.changes.length;
      if (!n) app.toast('info', 'Nothing changed' + (res.unchanged ? `: ${plural(res.unchanged, 'cell')} already held that value.` : '.'));
      else {
        let msg = `${plural(n, 'cell')} changed`;
        if (res.mirrored) msg += `, ${res.mirrored} of them in the maps kept in step`;
        if (res.snapped) msg += `. ${plural(res.snapped, 'value')} moved to the nearest step the ECU stores`;
        app.toast('ok', msg + '.');
      }
      const w = res.warnings || [];
      w.slice(0, 3).forEach((m) => app.toast('warn', m));
      if (w.length > 3) app.toast('warn', `…and ${w.length - 3} more warnings of the same kind.`);
    }

    async function send(cellValues, label) {
      const why = editable();
      if (why) { app.toast('info', why); return; }
      if (!cellValues.length) return;
      if (cellValues.some((x) => !Number.isFinite(x.v))) { app.toast('danger', 'That would not give a number in every selected cell.'); return; }
      const res = await app.run(() => api.post('/api/edit', { mapId: mv.info.id, cells: cellValues, mirror: mem.mirror, expert: mem.expert, label, rev: mv.rev }));
      if (!res) return;
      report(res.result);
      app.setState(res.state);
      gridWrap.focus({ preventScroll: true });
    }

    function amount() {
      const n = readNumber(mem.amount);
      if (n.v === undefined) { app.toast(n.why ? 'danger' : 'info', n.why ? `${n.why}. Nothing was changed.` : 'Type a number in the box first.'); return null; }
      return n.v;
    }

    const ops = {
      set: (v) => send(selected().map(({ r, c }) => ({ r, c, v })), `Set ${mv.info.name} to ${v}`),
      add: (v) => send(selected().map(({ r, c }) => ({ r, c, v: val('draft', r, c) + v })), `Add ${v} in ${mv.info.name}`),
      mul: (v) => send(selected().map(({ r, c }) => ({ r, c, v: val('draft', r, c) * v })), `Multiply ${mv.info.name} by ${v}`),
      div: (v) => (v === 0 ? app.toast('info', 'Dividing by zero gives no number.') : send(selected().map(({ r, c }) => ({ r, c, v: val('draft', r, c) / v })), `Divide ${mv.info.name} by ${v}`)),
      pct: (v) => send(selected().map(({ r, c }) => ({ r, c, v: val('draft', r, c) * (1 + v / 100) })), `Change ${mv.info.name} by ${v} %`),
    };

    // One of the smallest steps up or down. The program works the step out
    // (the ECU's value grid where it is known), so no values are sent.
    async function nudge(n) {
      const why = editable();
      if (why) { app.toast('info', why); return; }
      const sel = selected();
      if (!sel.length) return;
      const res = await app.run(() => api.post('/api/edit', { mapId: mv.info.id, cells: sel.map(({ r, c }) => ({ r, c, v: 0 })), nudge: n, mirror: mem.mirror, expert: mem.expert, label: `${n > 0 ? 'Step up' : 'Step down'} in ${mv.info.name}`, rev: mv.rev }));
      if (!res) return;
      report(res.result);
      app.setState(res.state);
      gridWrap.focus({ preventScroll: true });
    }

    function interpolate(mode) {
      const q = rect();
      const xs = axisPositions(mv.x, mv.info.cols);
      const ys = axisPositions(mv.y, mv.info.rows);
      const fx = (c) => (q.c1 === q.c0 || xs[q.c1] === xs[q.c0] ? 0 : (xs[c] - xs[q.c0]) / (xs[q.c1] - xs[q.c0]));
      const fy = (r) => (q.r1 === q.r0 || ys[q.r1] === ys[q.r0] ? 0 : (ys[r] - ys[q.r0]) / (ys[q.r1] - ys[q.r0]));
      const out = [];
      for (let r = q.r0; r <= q.r1; r++) {
        for (let c = q.c0; c <= q.c1; c++) {
          let v;
          if (mode === 'x') v = val('draft', r, q.c0) + (val('draft', r, q.c1) - val('draft', r, q.c0)) * fx(c);
          else if (mode === 'y') v = val('draft', q.r0, c) + (val('draft', q.r1, c) - val('draft', q.r0, c)) * fy(r);
          else {
            const top = val('draft', q.r0, q.c0) + (val('draft', q.r0, q.c1) - val('draft', q.r0, q.c0)) * fx(c);
            const bot = val('draft', q.r1, q.c0) + (val('draft', q.r1, q.c1) - val('draft', q.r1, q.c0)) * fx(c);
            v = top + (bot - top) * fy(r);
          }
          out.push({ r, c, v });
        }
      }
      if (out.length < 3) { app.toast('info', 'Select at least three cells in a line: the ends stay, the cells between are filled in.'); return; }
      send(out, `Interpolate in ${mv.info.name}`);
    }

    function smooth() {
      const out = [];
      for (const { r, c } of selected()) {
        let sum = 0;
        let wsum = 0;
        for (let dr = -1; dr <= 1; dr++) {
          for (let dc = -1; dc <= 1; dc++) {
            const rr = r + dr;
            const cc = c + dc;
            if (rr < 0 || cc < 0 || rr >= mv.info.rows || cc >= mv.info.cols) continue;
            const w = (dr === 0 ? 2 : 1) * (dc === 0 ? 2 : 1);
            const v = val('draft', rr, cc);
            if (!Number.isFinite(v)) continue;
            sum += w * v; wsum += w;
          }
        }
        out.push({ r, c, v: wsum ? sum / wsum : NaN });
      }
      send(out, `Smooth ${mv.info.name}`);
    }

    function takeReference() {
      if (!mv.reference) return;
      send(selected().map(({ r, c }) => ({ r, c, v: val('reference', r, c) })), `Take reference values in ${mv.info.name}`);
    }

    async function revert() {
      if (switching()) { app.toast('info', stillLoading); return; }
      const sel = selected().filter(({ r, c }) => changedCell(r, c));
      if (!sel.length) { app.toast('info', 'The selected cells already hold the current tune\'s values.'); return; }
      const res = await app.run(() => api.post('/api/revert', { mapId: mv.info.id, cells: sel.map(({ r, c }) => [r, c]), mirror: mem.mirror, rev: mv.rev }));
      if (!res) return;
      app.toast('ok', `${plural(res.changes.length, 'cell')} put back to the current tune's value.`);
      app.setState(res.state);
    }

    // ---------- cell editor ----------
    function beginEdit(initial) {
      const why = editable();
      if (why) { app.toast('info', why); return; }
      endEdit(false);
      const td = cells[focus.r] && cells[focus.r][focus.c];
      if (!td) return;
      const input = h('input', { class: 'cell', type: 'text', inputmode: 'decimal', 'aria-label': 'New value', value: initial !== undefined ? initial : txt('draft', focus.r, focus.c) });
      editor = input;
      td.append(input);
      input.focus();
      if (initial === undefined) input.select(); else input.setSelectionRange(input.value.length, input.value.length);
      input.addEventListener('keydown', (e) => {
        e.stopPropagation();
        if (e.key === 'Enter') { e.preventDefault(); endEdit(true, true); }
        else if (e.key === 'Escape') { e.preventDefault(); endEdit(false); gridWrap.focus({ preventScroll: true }); }
      });
      input.addEventListener('blur', () => { if (editor === input) endEdit(true); });
      input.addEventListener('pointerdown', (e) => e.stopPropagation());
    }

    function endEdit(commit, advance) {
      const input = editor;
      if (!input) return;
      editor = null;
      const text = input.value.trim();
      input.remove();
      if (shadeDue && (mem.shade === 'logs' || loggedOn())) drawTable();
      shadeDue = false;
      if (!commit || text === '') return;
      const n = readNumber(text);
      if (n.v === undefined) { app.toast('danger', `${n.why}. Nothing was changed.`); return; }
      const v = n.v;
      const sel = selected();
      if (advance && sel.length === 1) move(isList() && mv.info.rows === 1 ? 0 : 1, isList() && mv.info.rows === 1 ? 1 : 0, false, true);
      send(sel.map(({ r, c }) => ({ r, c, v })), sel.length > 1 ? `Set ${plural(sel.length, 'cell')} of ${mv.info.name} to ${text}` : `Set ${where(sel[0].r, sel[0].c)} to ${text}`);
    }

    // ---------- selection ----------
    function paintSelection() {
      const q = rect();
      for (let r = 0; r < cells.length; r++) {
        for (let c = 0; c < cells[r].length; c++) {
          const td = cells[r][c];
          if (!td) continue;
          const inSel = r >= q.r0 && r <= q.r1 && c >= q.c0 && c <= q.c1;
          td.classList.toggle('sel', inSel);
          td.classList.toggle('focus', r === focus.r && c === focus.c);
          td.setAttribute('aria-selected', String(inSel));
        }
      }
    }

    function selectionChanged(scroll) {
      paintSelection();
      if (scroll) { const td = cells[focus.r] && cells[focus.r][focus.c]; if (td) td.scrollIntoView({ block: 'nearest', inline: 'nearest' }); }
      drawChart();
      drawDetails();
    }

    function move(dr, dc, extend, quiet) {
      focus = { r: Math.min(mv.info.rows - 1, Math.max(0, focus.r + dr)), c: Math.min(mv.info.cols - 1, Math.max(0, focus.c + dc)) };
      if (!extend) anchor = { ...focus };
      if (!quiet) selectionChanged(true);
    }

    function cellFromEvent(e) {
      const td = e.target.closest ? e.target.closest('td[data-r]') : null;
      return td ? { r: Number(td.dataset.r), c: Number(td.dataset.c), td } : null;
    }

    gridWrap.addEventListener('pointerdown', (e) => {
      const hit = cellFromEvent(e);
      if (!hit || e.button !== 0) return;
      if (editor) endEdit(true);
      focus = { r: hit.r, c: hit.c };
      if (!e.shiftKey) anchor = { ...focus };
      dragging = true;
      selectionChanged(false);
      gridWrap.focus({ preventScroll: true });
      e.preventDefault();
    });
    gridWrap.addEventListener('pointermove', (e) => {
      const hit = cellFromEvent(e);
      if (!hit) { hideTip(); return; }
      if (dragging && (hit.r !== focus.r || hit.c !== focus.c)) { focus = { r: hit.r, c: hit.c }; selectionChanged(false); }
      if (!editor) showCellTip(hit.r, hit.c, e.clientX, e.clientY);
    });
    gridWrap.addEventListener('pointerleave', hideTip);
    const stopDrag = () => { dragging = false; };
    window.addEventListener('pointerup', stopDrag);
    gridWrap.addEventListener('dblclick', (e) => { if (cellFromEvent(e)) beginEdit(); });

    gridWrap.addEventListener('keydown', (e) => {
      if (!mv || editor) return;
      const listRow = isList() && mv.info.rows === 1; // a 1×N map is listed downwards
      const arrows = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] };
      if (arrows[e.key]) {
        e.preventDefault();
        let [dr, dc] = arrows[e.key];
        if (listRow) { [dr, dc] = [0, dr]; }
        else if (isList() && dc) return;
        const big = e.ctrlKey || e.metaKey ? 1000 : 1;
        move(dr * big, dc * big, e.shiftKey);
      } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'a') {
        e.preventDefault();
        anchor = { r: 0, c: 0 }; focus = { r: mv.info.rows - 1, c: mv.info.cols - 1 };
        selectionChanged(false);
      } else if (e.key === 'Enter' || e.key === 'F2') {
        e.preventDefault(); beginEdit();
      } else if (e.key === 'Escape') {
        anchor = { ...focus }; selectionChanged(false);
      } else if (!e.ctrlKey && !e.metaKey && !e.altKey && (e.key === '+' || e.key === '_' || (e.shiftKey && e.key === '-'))) {
        // Shift with plus or minus: one of the smallest steps up or down
        e.preventDefault(); nudge(e.key === '+' ? 1 : -1);
      } else if (!e.ctrlKey && !e.metaKey && !e.altKey && /^[0-9.,-]$/.test(e.key)) {
        e.preventDefault(); beginEdit(e.key);
      }
    });

    gridWrap.addEventListener('copy', (e) => {
      if (!mv || editor) return;
      const q = rect();
      const mode = viewMode();
      const lines = [];
      for (let r = q.r0; r <= q.r1; r++) {
        const row = [];
        for (let c = q.c0; c <= q.c1; c++) row.push(isList() ? txt('draft', r, c) : cellText(mode, r, c));
        lines.push(row.join('\t'));
      }
      // a 1×N map is shown as a column, so copy it as one
      const text = isList() && mv.info.rows === 1 ? lines[0].split('\t').join('\n') : lines.join('\n');
      e.clipboardData.setData('text/plain', text);
      e.preventDefault();
      app.toast('info', `${plural(selected().length, 'value')} copied.`);
    });

    gridWrap.addEventListener('paste', (e) => {
      if (!mv || editor) return;
      e.preventDefault();
      // Every pasted cell must be a number. An empty cell is not a zero.
      const got = readBlock(e.clipboardData.getData('text/plain'));
      if (!got.block) {
        const at = got.many ? ` (row ${got.row + 1}, column ${got.col + 1} of what was copied)` : '';
        app.toast('danger', got.why ? `${got.why}${at}. Nothing was pasted.` : `The clipboard has an empty cell${at}. It is not taken as 0; nothing was pasted.`);
        return;
      }
      let block = got.block;
      if (!block.length) return;
      const sel = selected();
      // What a pasted number does to the cell it lands on.
      const how = PASTE[mem.paste] ? mem.paste : 'set';
      const mix = (r, c, v) => PASTE[how].fn(val('draft', r, c), v);
      const label = how === 'set' ? `Paste into ${mv.info.name}` : `Paste into ${mv.info.name} (${PASTE[how].name})`;
      if (how === 'div' && block.some((row) => row.some((v) => v === 0))) { app.toast('danger', 'The clipboard holds a zero, and dividing by it gives no number. Nothing was pasted.'); return; }
      if (block.length === 1 && block[0].length === 1) { send(sel.map(({ r, c }) => ({ r, c, v: mix(r, c, block[0][0]) })), label); return; }
      if (isList() && mv.info.rows === 1 && block.every((row) => row.length === 1)) block = [block.map((row) => row[0])];
      const q = rect();
      const out = [];
      let clipped = 0;
      block.forEach((row, i) => row.forEach((v, j) => {
        const r = q.r0 + i;
        const c = q.c0 + j;
        if (r < mv.info.rows && c < mv.info.cols) out.push({ r, c, v: mix(r, c, v) }); else clipped++;
      }));
      if (clipped) app.toast('warn', `${plural(clipped, 'pasted value')} fell outside the map and were left out.`);
      send(out, label);
    });

    // ---------- drawing ----------
    function cellText(mode, r, c) {
      const v = VIEWS[mode];
      if (v.logged) return loggedText(r, c);
      if (v.layer) return txt(v.layer, r, c);
      const d = val(v.a, r, c) - val(v.b, r, c);
      return Number.isFinite(d) ? signed(d, mv.dec) : '–';
    }

    function showCellTip(r, c, x, y) {
      const rows = [];
      for (const which of ['current', 'draft', 'reference']) {
        if (!mv[which]) continue;
        let value = txt(which, r, c) + (mv.info.units ? ' ' + mv.info.units : '');
        if (which === 'draft' && changedCell(r, c)) value += `  (${signed(val('draft', r, c) - val('current', r, c), mv.dec)})`;
        rows.push({ key: seriesKey(TUNES[which].color, TUNES[which].shape, false), value, name: TUNES[which].name });
      }
      if (trace && trace.seconds && trace.seconds[r]) rows.push({ value: fmtDuration(num(trace.seconds[r][c])), name: 'in the open logs' });
      const lv = logged();
      if (lv && lv.rows && lv.rows[r]) {
        const n = lv.rows[r][c];
        if (n > 0) {
          rows.push({ value: loggedText(r, c, 'mean') + loggedUnits(), name: `${lv.name}: mean of the ${plural(n, 'row')} nearest to this cell (${fmtDuration(num(lv.seconds[r][c]))})` });
          rows.push({ value: `${loggedText(r, c, 'min')} to ${loggedText(r, c, 'max')}${loggedUnits()}`, name: 'lowest to highest' });
        } else rows.push({ value: '–', name: `${lv.name}: no row of the logs lay nearest to this cell` });
      }
      showTip(x, y, tipRows(where(r, c), rows));
    }

    // How the readings of the logged channel are shaded: around zero when
    // some lie below it (a correction), from the lowest to the highest
    // otherwise.
    function loggedShade(div) {
      const lv = logged();
      if (!lv) return null;
      let mn = Infinity;
      let mx = -Infinity;
      for (let r = 0; r < mv.info.rows; r++) for (let c = 0; c < mv.info.cols; c++) { const y = loggedVal(r, c); if (Number.isFinite(y)) { mn = Math.min(mn, y); mx = Math.max(mx, y); } }
      if (!(mx >= mn)) return null;
      if (mn < 0) {
        const amax = Math.max(-mn, mx);
        return { div: true, min: -amax, max: amax, fn: (r, c) => { const y = loggedVal(r, c); return Number.isFinite(y) ? div(y / amax) : null; } };
      }
      const lo = cssVar('--seq-lo');
      const hi = cssVar('--seq-hi');
      return { div: false, min: mn, max: mx, fn: (r, c) => { const y = loggedVal(r, c); return Number.isFinite(y) ? mix(lo, hi, mx > mn ? (y - mn) / (mx - mn) : 0.5) : null; } };
    }

    function shader() {
      const mode = isList() ? 'draft' : viewMode();
      const lo = cssVar('--seq-lo');
      const hi = cssVar('--seq-hi');
      const neg = cssVar('--div-neg');
      const pos = cssVar('--div-pos');
      const mid = cssVar('--div-mid');
      const div = (t) => (t < 0 ? mix(mid, neg, -t) : mix(mid, pos, t));
      if (mem.shade === 'none') return { kind: 'none', fn: () => null, delta: () => null, logged: () => null };
      // the change column of a list is always shaded as a difference
      let dmax = 0;
      for (let r = 0; r < mv.info.rows; r++) for (let c = 0; c < mv.info.cols; c++) { const d = Math.abs(val('draft', r, c) - val('current', r, c)); if (Number.isFinite(d)) dmax = Math.max(dmax, d); }
      const delta = (r, c) => { const d = val('draft', r, c) - val('current', r, c); return Number.isFinite(d) && dmax > 0 ? div(d / dmax) : null; };
      // the column of logged readings of a list has a scale of its own
      const ls = loggedShade(div);
      const base = { delta, logged: ls ? ls.fn : () => null };
      if (mem.shade === 'logs') {
        if (!trace || !trace.seconds || !trace.seconds.length) return { ...base, kind: 'logs-none', fn: () => null };
        let max = 0;
        for (const row of trace.seconds) for (const s of row) max = Math.max(max, num(s) || 0);
        return { ...base, kind: 'logs', max, fn: (r, c) => { const s = num(trace.seconds[r][c]); return s > 0 && max > 0 ? mix(lo, hi, Math.sqrt(s / max)) : null; } };
      }
      if (mode === 'logged') return ls ? { ...base, kind: 'logged', div: ls.div, min: ls.min, max: ls.max, fn: ls.fn } : { ...base, kind: 'logged-none', fn: () => null };
      const v = VIEWS[mode];
      if (v.layer) {
        let mn = Infinity;
        let mx = -Infinity;
        for (const which of ['current', 'draft', 'reference']) {
          if (!mv[which]) continue;
          for (const row of mv[which].value) for (const x of row) { const y = num(x); if (Number.isFinite(y)) { mn = Math.min(mn, y); mx = Math.max(mx, y); } }
        }
        if (!(mx > mn) || mv.info.flag) return { ...base, kind: 'flat', fn: () => null };
        return { ...base, kind: 'seq', min: mn, max: mx, fn: (r, c) => { const y = val(v.layer, r, c); return Number.isFinite(y) ? mix(lo, hi, (y - mn) / (mx - mn)) : null; } };
      }
      let amax = 0;
      for (let r = 0; r < mv.info.rows; r++) for (let c = 0; c < mv.info.cols; c++) { const d = Math.abs(val(v.a, r, c) - val(v.b, r, c)); if (Number.isFinite(d)) amax = Math.max(amax, d); }
      return { ...base, kind: 'div', max: amax, fn: (r, c) => { const d = val(v.a, r, c) - val(v.b, r, c); return Number.isFinite(d) ? div(amax > 0 ? d / amax : 0) : null; } };
    }

    // Why the logged view shows what it shows, or nothing: said under the
    // toolbar whenever the view is on.
    function loggedNote() {
      if (!loggedOn()) return null;
      const lv = logged();
      let text;
      if (!app.state.logs.length) text = 'Logged: no log is open.';
      else if (trace && trace.note && !trace.logged) text = 'Logged: ' + trace.note;
      else if (!lv) text = 'Logged: working out what the logs read on this map…';
      else {
        const parts = [`Logged: ${lv.name}${lv.units ? ' (' + lv.units + ')' : ''}, the ${STATS[stat()]} reading of the rows nearest to each cell`];
        if (!(lv.total > 0)) parts.push('no row of the open logs that can be placed on this map holds a reading of it');
        else parts.push(`${fmtDuration(lv.total)} of readings`);
        if (lv.without > 0.05) parts.push(`${fmtDuration(lv.without)} of driving on this map without a reading`);
        if ((lv.lacking || []).length) parts.push(`not in ${lv.lacking.join(', ')}`);
        if ((lv.other || []).length) parts.push(`left out because the column is in another unit: ${lv.other.join(', ')}`);
        text = parts.join('; ') + '.';
      }
      return h('span', { class: 'key', id: 'logged-note', text });
    }

    function paint(td, rgb) {
      if (rgb) { td.style.background = rgbCss(rgb); td.style.color = inkOn(rgb); }
    }

    function legendFor(sh) {
      const u = mv.info.units ? ' ' + mv.info.units : '';
      const bar = (stops) => h('span', { class: 'bar', style: { background: `linear-gradient(90deg, ${stops.join(',')})` } });
      const lo = cssVar('--seq-lo');
      const hi = cssVar('--seq-hi');
      const seqStops = [0, 0.25, 0.5, 0.75, 1].map((t) => rgbCss(mix(lo, hi, t)));
      const mid = cssVar('--div-mid');
      const divStops = [rgbCss(mix(mid, cssVar('--div-neg'), 1)), rgbCss(mix(mid, cssVar('--div-neg'), 0.5)), mid, rgbCss(mix(mid, cssVar('--div-pos'), 0.5)), rgbCss(mix(mid, cssVar('--div-pos'), 1))];
      if (sh.kind === 'seq') return h('span', { class: 'scale' }, sh.min.toFixed(mv.dec) + u, bar(seqStops), sh.max.toFixed(mv.dec) + u);
      if (sh.kind === 'div') return h('span', { class: 'scale' }, sh.max > 0 ? `−${sh.max.toFixed(mv.dec)}` : 'lower', bar(divStops), sh.max > 0 ? `+${sh.max.toFixed(mv.dec)}${u}` : 'higher', sh.max > 0 ? null : ' (no differences)');
      if (sh.kind === 'logs') return h('span', { class: 'scale' }, 'time in the open logs: little', bar(seqStops), `${fmtDuration(sh.max)} (square-root scale)`);
      if (sh.kind === 'logs-none') return h('span', { class: 'scale', text: app.state.logs.length ? (trace && trace.note ? trace.note : 'Working out where the logs ran on this map…') : 'Open a log to shade by time spent in each cell.' });
      if (sh.kind === 'logged') return h('span', { class: 'scale' }, sh.min.toFixed(loggedDec), bar(sh.div ? divStops : seqStops), sh.max.toFixed(loggedDec) + loggedUnits());
      return null;
    }

    function drawTable() {
      if (!mv) return;
      hideTip();
      editor = null;
      shadeDue = false;
      liveTd = null;
      const sh = shader();
      const keepScroll = { x: gridWrap.scrollLeft, y: gridWrap.scrollTop };
      clear(gridWrap);
      cells = Array.from({ length: mv.info.rows }, () => new Array(mv.info.cols).fill(null));
      const legendSlot = document.getElementById('map-legend');
      if (legendSlot) {
        clear(legendSlot);
        add(legendSlot, [legendFor(sh), loggedNote(),
          h('span', { class: 'key' }, h('span', { style: { display: 'inline-block', width: '10px', height: '10px', background: `linear-gradient(135deg, var(--s-draft) 50%, transparent 50%)` } }), 'changed in the draft'),
          mv.reference ? h('span', { class: 'key' }, h('span', { style: { display: 'inline-block', width: '10px', height: '10px', background: `linear-gradient(225deg, var(--s-reference) 50%, transparent 50%)` } }), 'differs from the reference') : null]);
      }
      if (isList()) drawListTable(sh); else drawGridTable(sh);
      gridWrap.scrollLeft = keepScroll.x;
      gridWrap.scrollTop = keepScroll.y;
      paintSelection();
      paintLive();
    }

    function drawGridTable(sh) {
      const mode = viewMode();
      const t = h('table', { class: 'map' });
      const head = h('tr', null, h('th', { class: 'corner' }, mv.y ? h('div', { text: axisTitle(mv.y) + ' ↓' }) : null, mv.x ? h('div', { text: axisTitle(mv.x) + ' →' }) : null));
      for (let c = 0; c < mv.info.cols; c++) head.append(h('th', { scope: 'col', text: axisLabel(mv.x, c) }));
      t.append(h('thead', null, head));
      const body = h('tbody');
      for (let r = 0; r < mv.info.rows; r++) {
        const tr = h('tr', null, h('th', { scope: 'row', text: axisLabel(mv.y, r) }));
        for (let c = 0; c < mv.info.cols; c++) {
          const td = h('td', { data: { r, c }, role: 'gridcell', text: cellText(mode, r, c) });
          if (changedCell(r, c)) td.classList.add('chg');
          if (refDiffers(r, c)) td.classList.add('dref');
          paint(td, sh.fn(r, c));
          if (VIEWS[mode].a && !(Math.abs(val(VIEWS[mode].a, r, c) - val(VIEWS[mode].b, r, c)) > 0)) td.classList.add('zero');
          cells[r][c] = td;
          tr.append(td);
        }
        body.append(tr);
      }
      t.append(body);
      gridWrap.append(t);
    }

    function drawListTable(sh) {
      const down = mv.info.rows === 1; // 1×N: one line per column
      const n = down ? mv.info.cols : mv.info.rows;
      const axis = down ? mv.x : mv.y;
      const t = h('table', { class: 'map list' });
      const lv = logged();
      t.append(h('thead', null, h('tr', null,
        h('th', { class: 'corner', text: n > 1 ? axisTitle(axis) || 'Position' : '' }),
        h('th', null, tuneKey('current')),
        h('th', null, tuneKey('draft')),
        mv.reference ? h('th', null, tuneKey('reference')) : null,
        h('th', { text: 'Draft minus current' }),
        lv ? h('th', { text: `Logged: ${lv.name}${lv.units ? ' (' + lv.units + ')' : ''}, ${STATS[stat()]}` }) : null)));
      const body = h('tbody');
      for (let i = 0; i < n; i++) {
        const r = down ? 0 : i;
        const c = down ? i : 0;
        const td = h('td', { data: { r, c }, role: 'gridcell', text: txt('draft', r, c) + (mv.info.flag ? (val('draft', r, c) ? '  on' : '  off') : '') });
        if (changedCell(r, c)) td.classList.add('chg');
        if (refDiffers(r, c)) td.classList.add('dref');
        paint(td, sh.fn(r, c));
        cells[r][c] = td;
        const d = val('draft', r, c) - val('current', r, c);
        const dTd = h('td', { class: 'ro', text: changedCell(r, c) && Number.isFinite(d) ? signed(d, mv.dec) : '' });
        if (changedCell(r, c)) paint(dTd, sh.delta(r, c));
        let lTd = null;
        if (lv) {
          lTd = h('td', { class: 'ro logged', text: loggedText(r, c) });
          paint(lTd, sh.logged(r, c));
        }
        body.append(h('tr', null,
          h('th', { scope: 'row', text: n > 1 ? axisLabel(axis, i) : mv.info.name }),
          h('td', { class: 'ro', text: txt('current', r, c) }),
          td,
          mv.reference ? h('td', { class: 'ro', text: txt('reference', r, c) }) : null,
          dTd, lTd));
      }
      t.append(body);
      gridWrap.append(t);
    }

    function drawChart() {
      if (!mv) return;
      const single = mv.info.rows === 1 && mv.info.cols === 1;
      chartHost.hidden = single;
      if (single) return;
      let alongX;
      if (isList()) alongX = mv.info.rows === 1;
      else alongX = mem.dir !== 'y';
      const n = alongX ? mv.info.cols : mv.info.rows;
      const axis = alongX ? mv.x : mv.y;
      const other = alongX ? mv.y : mv.x;
      const fixed = alongX ? focus.r : focus.c;
      const pick = (layer) => Array.from({ length: n }, (_, i) => (alongX ? val(layer, fixed, i) : val(layer, i, fixed)));
      const series = [];
      for (const which of ['reference', 'current', 'draft']) {
        if (mv[which]) series.push({ name: TUNES[which].name, color: TUNES[which].color, shape: TUNES[which].shape, y: pick(which) });
      }
      const numeric = axis && axis.values && axis.values.length === n && axis.values.every((v) => v !== null && Number.isFinite(v));
      const opts = {
        title: isList() ? mv.info.name : (alongX ? 'Across' : 'Down') + ' the table',
        subtitle: isList() ? '' : `at ${other ? other.name + ' ' + axisLabel(other, fixed) + (other.units ? ' ' + other.units : '') : 'position ' + (fixed + 1)}`,
        xLabel: axisTitle(axis),
        yLabel: mv.info.units || '',
        unit: mv.info.units || '',
        series,
        height: 250,
        directLabels: true,
        mark: alongX ? focus.c : focus.r,
        yFormat: (v) => v.toFixed(Math.min(4, mv.dec)),
        onPick: (i) => { focus = alongX ? { r: focus.r, c: i } : { r: i, c: focus.c }; anchor = { ...focus }; selectionChanged(true); },
      };
      if (numeric) { opts.x = axis.values; opts.xFormat = (v) => axisLabel(axis, axis.values.indexOf(v)); } else opts.labels = Array.from({ length: n }, (_, i) => axisLabel(axis, i));
      if (!chart) chart = new XYChart(chartHost, opts); else chart.set(opts);
    }

    function drawDetails() {
      if (!mv) return;
      clear(details);
      const { r, c } = focus;
      const sel = selected();
      const u = mv.info.units ? ' ' + mv.info.units : '';
      const line = (which) => {
        if (!mv[which]) return null;
        const d = which === 'draft' ? val('draft', r, c) - val('current', r, c) : NaN;
        return h('tr', null, h('td', null, tuneKey(which)), h('td', { class: 'num', style: { fontWeight: 600 }, text: txt(which, r, c) + u }),
          h('td', { class: 'num muted', text: which === 'draft' ? (changedCell(r, c) && Number.isFinite(d) ? signed(d, mv.dec) + ' from current' : 'unchanged') : which === 'reference' && mv.reference ? (refDiffers(r, c) ? `draft is ${signed(val('draft', r, c) - val('reference', r, c), mv.dec)} from it` : 'same as the draft') : '' }));
      };
      add(details, [h('h3', { text: where(r, c) }),
        h('table', { class: 'data left' }, h('tbody', null, line('current'), line('draft'), line('reference')))]);
      if (sel.length > 1) {
        const vs = sel.map((s) => val('draft', s.r, s.c)).filter(Number.isFinite);
        const changedN = sel.filter((s) => changedCell(s.r, s.c)).length;
        if (vs.length) details.append(h('p', { class: 'small', style: { marginTop: '8px' }, text: `${sel.length} cells selected: draft from ${Math.min(...vs).toFixed(mv.dec)} to ${Math.max(...vs).toFixed(mv.dec)}, mean ${(vs.reduce((a, b) => a + b, 0) / vs.length).toFixed(Math.min(4, mv.dec + 1))}${u}; ${changedN} changed from current.` }));
      }
      if (trace && trace.seconds && trace.seconds[r] && trace.total > 0) {
        const s = num(trace.seconds[r][c]);
        details.append(h('p', { class: 'small muted', style: { marginTop: '8px' }, text: `The open logs spent ${fmtDuration(s)} on this cell (${(100 * s / trace.total).toFixed(1)} % of ${fmtDuration(trace.total)})` + (trace.outside > 0.5 ? `; ${fmtDuration(trace.outside)} ran beyond the table's edges and count on the edge cells.` : '.') }));
      } else if (trace && trace.note) {
        details.append(h('p', { class: 'small muted', style: { marginTop: '8px' }, text: trace.note }));
      }
      const lv = logged();
      if (lv && lv.rows && lv.rows[r]) {
        const n = lv.rows[r][c];
        const lu = loggedUnits();
        details.append(h('p', { class: 'small', id: 'logged-cell', style: { marginTop: '8px' }, text: n > 0
          ? `${lv.name} on the ${plural(n, 'row')} of the open logs nearest to this cell (${fmtDuration(num(lv.seconds[r][c]))}): mean ${loggedText(r, c, 'mean')}${lu}, lowest ${loggedText(r, c, 'min')}${lu}, highest ${loggedText(r, c, 'max')}${lu}.`
          : `${lv.name}: no row of the open logs with a reading of it lay nearest to this cell.` }));
      }
      const facts = [];
      if (mv.lo !== null && mv.hi !== null) facts.push(`Accepted range: ${mv.lo} to ${mv.hi}${u}.` + (mv.backstop ? ' The program has no range of its own for this map on every side; where it has none, the limit only guards against a number with a few digits too many (ten times the largest value in the current tune, or what sixteen bits hold).' : ''));
      if (mv.step) facts.push(mv.snap ? `The ECU stores this in steps of ${mv.step}; typed values move to the nearest step.` : `Values in the published maps sit on steps of ${mv.step}; the program warns when a value does not.`);
      if (mv.grid === 'recip256') facts.push(mv.snap ? 'The ECU stores this as 256 ÷ (256 + n) for a whole number n from 0 to 255, so only those values exist; typed values move to the nearest one.' : 'Values in the published maps all have the form 256 ÷ (256 + n) for a whole number n from 0 to 255; the program warns when a value does not.');
      for (const sp of mv.special || []) facts.push(`${sp.v} has a meaning of its own: ${sp.note}`);
      if (facts.length) details.append(h('ul', { class: 'plain small muted', style: { marginTop: '8px' } }, facts.map((f) => h('li', { style: { margin: '3px 0' }, text: f }))));
    }

    function toolbar() {
      const list1 = isList();
      const mode = viewMode();
      const why = editable();
      const stepNote = () => (mv.step ? `: ${mv.step}${mv.info.units ? ' ' + mv.info.units : ''}, the step the ECU stores` : mv.grid ? ': the next value the ECU can store' : ': the last decimal shown');
      const off = !!why;
      const showBtn = (id) => h('button', { 'aria-pressed': String(mode === id), disabled: VIEWS[id].needsRef && !mv.reference, title: VIEWS[id].needsRef && !mv.reference ? 'Open a reference tune on the Start page' : `Show the ${VIEWS[id].name.toLowerCase()} values`, on: { click: () => { mem.show = id; drawMain(); } } }, seriesKey(TUNES[id].color, TUNES[id].shape, false), VIEWS[id].name);
      const compare = h('select', { 'aria-label': 'Show differences', on: { change: (e) => { mem.show = e.target.value || 'draft'; drawMain(); } } },
        h('option', { value: '', text: 'Differences…', selected: !VIEWS[mode].a }),
        ['d-c', 'd-r', 'c-r'].map((id) => h('option', { value: id, text: VIEWS[id].name, disabled: VIEWS[id].needsRef && !mv.reference, selected: mode === id })));
      const shade = h('select', { 'aria-label': 'Shading', on: { change: (e) => { mem.shade = e.target.value; drawTable(); } } },
        [['auto', 'by value or difference'], ['logs', 'by time in the open logs'], ['none', 'none']].map(([id, label]) => h('option', { value: id, text: label, selected: mem.shade === id })));
      // What a channel of the open logs read on the table: choosing one
      // shows its readings in place of a tune (a list gets a column).
      loggedSel = h('select', { id: 'logged-channel', 'aria-label': 'Lay a logged channel over the map', on: { change: (e) => {
        if (e.target.value) { mem.logged = e.target.value; mem.show = 'logged'; } else if (mem.show === 'logged') mem.show = 'draft';
        drawMain();
        loadTrace();
      } } });
      fillLogged();
      const statBtn = (id) => h('button', { 'aria-pressed': String(stat() === id), text: STATS[id], title: `Show the ${STATS[id]} reading of the rows nearest to each cell`, on: { click: () => { mem.stat = id; drawMain(); } } });
      const amountBox = h('input', { type: 'text', inputmode: 'decimal', value: mem.amount, placeholder: 'number', style: { width: '84px' }, 'aria-label': 'Number for the edit buttons', on: { input: (e) => { mem.amount = e.target.value; }, keydown: (e) => { if (e.key === 'Enter') { const v = amount(); if (v !== null) ops.set(v); } } } });
      const op = (label, title, fn) => h('button', { text: label, title: off ? why : title, disabled: off, on: { click: fn } });
      const withAmount = (fn) => () => { const v = amount(); if (v !== null) fn(v); };
      return h('div', { class: 'toolbar' },
        list1 ? null : h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Show' }), h('span', { class: 'seg' }, showBtn('draft'), showBtn('current'), showBtn('reference')), compare),
        h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Shading' }), shade),
        h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Logged' }), loggedSel,
          loggedOn() ? h('span', { class: 'seg' }, statBtn('mean'), statBtn('min'), statBtn('max')) : null),
        list1 || mv.info.rows < 2 ? null : h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Chart' }),
          h('span', { class: 'seg' },
            h('button', { 'aria-pressed': String(mem.dir !== 'y'), text: 'across', on: { click: () => { mem.dir = 'x'; drawMain(); } } }),
            h('button', { 'aria-pressed': String(mem.dir === 'y'), text: 'down', on: { click: () => { mem.dir = 'y'; drawMain(); } } }))),
        h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Selected cells' }), amountBox,
          op('Set', 'Set every selected cell to the number', withAmount(ops.set)),
          op('Add', 'Add the number (negative to subtract)', withAmount(ops.add)),
          op('Multiply', 'Multiply by the number', withAmount(ops.mul)),
          op('Divide', 'Divide by the number', withAmount(ops.div)),
          op('± %', 'Change by this many percent', withAmount(ops.pct))),
        h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Paste' }),
          h('select', { 'aria-label': 'What pasted numbers do', title: 'What Ctrl+V does with the numbers on the clipboard', disabled: off, on: { change: (e) => { mem.paste = e.target.value; } } },
            Object.entries(PASTE).map(([id, p]) => h('option', { value: id, text: p.name, selected: (mem.paste || 'set') === id })))),
        h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Step' }),
          op('−', `One step down${stepNote()} (Shift+Minus)`, () => nudge(-1)),
          op('+', `One step up${stepNote()} (Shift+Plus)`, () => nudge(1))),
        mv.info.rows * mv.info.cols < 3 ? null : h('span', { class: 'grp' }, h('span', { class: 'lbl', text: 'Interpolate' }),
          list1 ? op('between the ends', 'Keep the first and last selected values and fill in the cells between', () => interpolate(mv.info.rows === 1 ? 'x' : 'y')) : [
            op('across', 'Along each selected row, between its first and last cell', () => interpolate('x')),
            op('down', 'Along each selected column, between its first and last cell', () => interpolate('y')),
            op('both', 'From the four corners of the selection', () => interpolate('xy'))],
          op('Smooth', 'Average each selected cell with its neighbours once', smooth)),
        h('span', { class: 'grp' },
          mv.reference ? op('Take reference', 'Put the reference tune\'s values into the selected cells', takeReference) : null,
          h('button', { text: 'Revert', title: mv.info.readOnly ? why : 'Put the current tune\'s values back into the selected cells', disabled: !!mv.info.readOnly, on: { click: revert } })),
        h('span', { class: 'grp' },
          (mv.peers || []).length ? h('label', { class: 'check', title: 'The ECU holds several copies of this table. A copy is changed along with this one wherever it held the same value before the edit.' },
            h('input', { type: 'checkbox', checked: mem.mirror, on: { change: (e) => { mem.mirror = e.target.checked; } } }),
            'Keep in step: ' + mv.peers.map((p) => p.name + (p.differs ? ` (differs in ${p.differs})` : '')).join(', ')) : null,
          h('label', { class: 'check', title: 'Allows editing axis breakpoints and maps this program has no description for.' },
            h('input', { type: 'checkbox', checked: mem.expert, on: { change: (e) => { mem.expert = e.target.checked; drawMain(); } } }), 'Expert mode')));
    }

    // The channels the open logs hold, for the choice of one to lay over
    // the table. The list comes with the placement of the logs on the map,
    // so it is filled in again when that arrives.
    function fillLogged() {
      if (!loggedSel) return;
      const on = loggedOn();
      const offer = (trace && trace.offer) || [];
      const logs = app.state.logs.length;
      clear(loggedSel);
      loggedSel.append(h('option', { value: '', text: on ? 'off' : 'a channel of the logs…', selected: !on }));
      for (const o of offer) {
        const notes = [];
        if (o.logs < logs) notes.push(`in ${o.logs} of ${logs} logs`);
        if (o.derived) notes.push('worked out');
        loggedSel.append(h('option', { value: o.id, selected: on && mem.logged === o.id, title: o.derived ? `Not a column of the log: worked out from ${o.derived}` : null,
          text: o.name + (o.units ? ` (${o.units})` : '') + (notes.length ? ' · ' + notes.join(', ') : '') }));
      }
      if (on && !offer.some((o) => o.id === mem.logged)) loggedSel.append(h('option', { value: mem.logged, selected: true, text: mem.logged.slice(2) + (trace ? ' · not in the open logs' : '') }));
      const none = !on && !offer.length;
      loggedSel.disabled = none;
      loggedSel.title = none
        ? (logs ? (trace && trace.note ? trace.note : 'Working out where the logs ran on this map…') : 'Open a log to see what it read on each cell of this map.')
        : 'What a channel of the open logs read on the rows nearest to each cell: its mean, lowest or highest reading. Read only; switch back to Draft to edit.';
    }

    function notices() {
      const out = [];
      const note = (kind, text) => out.push(h('div', { class: 'notice' + (kind === 'info' ? ' info' : '') }, icon(kind), h('div', { text })));
      if (mv.info.readOnly) note('info', 'This map cannot be edited: ' + mv.info.readOnly);
      if (mv.info.isAxis) note('warn', `These are the breakpoints of an axis${(mv.usedBy || []).length ? ', used by: ' + mv.usedBy.join(', ') : ''}. Changing a breakpoint moves every cell of those tables to a different operating point, so it is locked unless expert mode is on.`);
      else if (!mv.info.known) note('warn', 'The program has no description of this map: its meaning, limits and units are unknown here. It is shown as stored and locked unless expert mode is on.');
      for (const a of [mv.x, mv.y]) if (a && a.problem) note('warn', `${a.name} axis: ${a.problem}`);
      if (mv.curNote) note('warn', mv.curNote);
      if (mv.refNote) note('warn', mv.refNote);
      return out;
    }

    function drawMain() {
      // Redrawing takes the grid out of the page and puts it back, which
      // drops the keyboard focus; an edit made from the keyboard must leave
      // the keys working for the next one.
      const hadFocus = gridWrap.contains(document.activeElement);
      clear(main);
      if (!mv) { markSwitching(); main.append(h('div', { class: 'empty', text: 'Choose a map on the left.' })); return; }
      const info = mv.info;
      // add(), not append(): the notices are a list, and the browser's own
      // append() would print a list as text.
      add(main, [
        h('div', { class: 'map-head' },
          h('div', { class: 'row' }, h('h2', { text: info.name }), h('code', { class: 'muted', text: info.id }),
            h('span', { class: 'chip', text: dims(info) + (info.units ? ' · ' + info.units : '') }),
            info.changed ? h('span', { class: 'chip strong' }, seriesKey(TUNES.draft.color, TUNES.draft.shape, false), `${plural(info.changed, 'cell')} changed`) : null,
            info.vsRef > 0 ? h('span', { class: 'chip' }, seriesKey(TUNES.reference.color, TUNES.reference.shape, false), `${plural(info.vsRef, 'cell')} differ from the reference`) : null),
          mv.desc ? h('div', { class: 'desc', text: mv.desc }) : null),
        notices(),
        toolbar(),
        h('div', { class: 'row small', id: 'map-legend' })]);
      const single = info.rows * info.cols === 1;
      const hint = h('div', { class: 'small muted', text: 'Click or drag to select, Shift+arrows to extend. Typing a number sets every selected cell; Enter confirms. Shift+Plus and Shift+Minus move the selection one step. Ctrl+C and Ctrl+V copy and paste, Ctrl+Z undoes.' + (!isList() && viewMode() === 'logged' ? ' The table shows readings of the logs, which cannot be edited: Ctrl+C copies them, and Draft under Show brings the tune back.' : '') });
      const chartCard = single ? null : h('div', { class: 'card' }, chartHost, h('div', { class: 'small muted', style: { marginTop: '4px' }, text: 'Where tunes hold the same value their lines lie on top of each other, the draft uppermost. Hover or use the arrow keys on the chart to read all of them.' }));
      if (isList()) {
        // a curve reads best with its values beside its chart
        main.append(h('div', { class: 'map-split' }, h('div', null, gridWrap), h('div', { class: 'map-split-side' }, chartCard, details, hint)));
      } else {
        add(main, [gridWrap, hint, h('div', { class: 'map-foot' }, chartCard, details)]);
      }
      drawTable();
      drawChart();
      drawDetails();
      markSwitching();
      if (hadFocus) gridWrap.focus({ preventScroll: true });
    }

    // ---------- live position ----------
    function paintLive() {
      if (liveTd) { liveTd.classList.remove('live'); liveTd = null; }
      const st = app.state.live;
      const s = app.liveSample;
      if (!mv || !st || st.state !== 'on' || !s || !s.v) return;
      const byKey = {};
      st.params.forEach((p, i) => { if (p.key) byKey[p.key] = s.v[i]; });
      if (byKey.load === undefined && Number.isFinite(byKey.maf) && byKey.rpm > 0) byKey.load = byKey.maf * 60 / byKey.rpm;
      const nearest = (axis, n) => {
        if (n === 1) return 0;
        if (!axis || !axis.channel || !axis.values || axis.values.length !== n) return -1;
        const v = byKey[axis.channel];
        if (!Number.isFinite(v)) return -1;
        let best = 0;
        for (let i = 1; i < n; i++) if (Math.abs(axis.values[i] - v) < Math.abs(axis.values[best] - v)) best = i;
        return best;
      };
      const r = nearest(mv.y, mv.info.rows);
      const c = nearest(mv.x, mv.info.cols);
      if (r < 0 || c < 0 || (mv.info.rows === 1 && mv.info.cols === 1)) return;
      liveTd = cells[r] && cells[r][c];
      if (liveTd) liveTd.classList.add('live');
    }
    const offLive = app.onLive((kind) => { if (kind === 'sample' || kind === 'status') paintLive(); });

    // ---------- start ----------
    function build() {
      clear(root);
      if (!app.state.current) {
        root.style.display = 'block';
        root.append(h('div', { class: 'empty' }, h('h2', { text: 'No tune is open' }), h('p', { text: 'Open the tune that is in the car on the Start page, or load the demonstration data there.' }), h('button', { class: 'primary', text: 'Go to Start', on: { click: () => app.go('start') } })));
        return;
      }
      root.style.display = '';
      add(root, [side, main]);
      reloadAll(false);
    }
    build();

    return {
      navigate(a) {
        if (!app.state.current) return;
        if (a && a !== mapId) {
          mapId = a;
          app.memory.mapId = a;
          if (list) drawList();
          loadMap(false).catch((e) => app.toast('danger', e.message));
          main.scrollTop = 0;
        }
      },
      update(st, prev) {
        if (!st.current) { build(); return; }
        if (!prev || !prev.current) { build(); return; }
        const key = tunesKey() + '|' + st.draft.rev;
        if (key !== loadedFor) {
          const sameTunes = loadedFor.startsWith(tunesKey() + '|');
          loadedFor = key;
          reloadAll(sameTunes);
        } else if ((prev.logs || []).map((l) => l.id + '@' + l.added).join() !== st.logs.map((l) => l.id + '@' + l.added).join()) {
          loadTrace();
        }
      },
      retheme() { if (mv) { drawTable(); drawChart(); } },
      destroy() {
        dead = true;
        offLive();
        window.removeEventListener('pointerup', stopDrag);
        if (chart) chart.destroy();
        hideTip();
      },
    };
  },
};
