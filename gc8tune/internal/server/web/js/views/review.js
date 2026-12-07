// Review & write: everything the draft changes in one place, the checks,
// and the only button in the program that writes a tune file.
import * as api from '../api.js';
import { h, clear, add, icon, findingRow, TUNES, tuneKey, seriesKey, signed, plural, fmtSig } from '../util.js';
import { statsTable, PROJECTION_NOTE } from './logs.js';

function changeTable(m) {
  const dec = Math.max(...m.cells.map((c) => (String(c.new).split('.')[1] || '').length), 0);
  return h('div', { style: { maxHeight: '320px', overflow: 'auto' } }, h('table', { class: 'data' },
    h('thead', null, h('tr', null, h('th', { text: 'Cell' }), h('th', null, tuneKey('current')), h('th', null, tuneKey('draft')), h('th', { text: 'Change' }))),
    h('tbody', null, m.cells.map((c) => h('tr', null,
      h('td', { text: [c.rowLabel, c.colLabel].filter(Boolean).join(' · ') || m.name }),
      h('td', { text: c.old }), h('td', { style: { fontWeight: 600 }, text: c.new }),
      h('td', { text: Number.isFinite(c.delta) ? signed(c.delta, dec) : '–' }))))));
}

export default {
  id: 'review',
  title: 'Review & write',
  mount(host, app) {
    const mem = app.memory.review || (app.memory.review = { name: '', note: '', editComments: false, comments: null, ack: false, ackKey: '', tune: '', last: null, round: null, log: 0 });
    // What was typed and ticked for one tune must not carry over to another
    // tune opened in the same page: not the file name, not the note, not the
    // replaced comment text, and not the confirmation of serious warnings.
    const forget = () => { mem.name = ''; mem.note = ''; mem.editComments = false; mem.comments = null; mem.ack = false; mem.ackKey = ''; };
    const sameTune = () => {
      const sha = app.state.current ? app.state.current.sha256 : '';
      if (mem.tune !== sha) { forget(); mem.tune = sha; }
    };
    // The confirmation counts only for the serious warnings it was given
    // for. The checks come with a key for them; a tick made for another key
    // is dropped.
    const acked = () => {
      if (!lint) return false; // the checks have not arrived yet
      const key = lint.ackKey || '';
      if (mem.ack && mem.ackKey !== key) { mem.ack = false; mem.ackKey = ''; }
      return mem.ack;
    };
    const page = h('div', { class: 'page' });
    host.append(page);
    let lint = null;
    let diff = null;
    let proj = null;
    let projFor = '';
    let dead = false;
    let loadedRev = '';
    let writing = false;

    async function load() {
      const st = app.state;
      sameTune();
      if (!st.current) { draw(); return; }
      loadedRev = st.current.sha256 + '|' + (st.reference ? st.reference.sha256 : '') + '|' + st.draft.rev;
      try {
        [lint, diff] = await Promise.all([api.get('/api/lint'), api.get('/api/diff')]);
        // The checks and the list of changes must describe the same draft.
        // If it was changed between the two answers, ask again.
        for (let i = 0; i < 3 && !dead && lint.rev !== diff.rev; i++) {
          [lint, diff] = await Promise.all([api.get('/api/lint'), api.get('/api/diff')]);
        }
      } catch (e) { app.toast('danger', e.message); }
      if (dead) return;
      draw();
      loadProjection();
    }

    async function loadProjection() {
      const st = app.state;
      if (!st.current || !st.logs.length) { proj = null; return; }
      if (!st.logs.some((l) => l.id === mem.log)) mem.log = st.logs.reduce((a, b) => (b.duration > a.duration ? b : a)).id;
      // A log that was read again (its file grew) is the same entry with a
      // new time of reading.
      const read = st.logs.find((l) => l.id === mem.log);
      const key = mem.log + '@' + (read ? read.added : '') + '|' + st.draft.rev + '|' + st.current.sha256 + '|' + (st.reference ? st.reference.sha256 : '');
      if (key === projFor) return;
      projFor = key;
      try {
        const p = await api.get(`/api/project?log=${mem.log}&stats=1`);
        if (dead || key !== projFor) return;
        proj = p;
      } catch (e) { proj = { error: e.message }; }
      draw();
    }

    async function revertMap(m) {
      if (!window.confirm(`Put all ${plural(m.cells.length, 'changed cell')} of "${m.name}" back to the current tune's values?`)) return;
      const r = await app.run(() => api.post('/api/revert', { mapId: m.id, cells: m.cells.map((c) => [c.row, c.col]), mirror: false, rev: diff ? diff.rev : null }));
      if (r) { app.toast('ok', `${m.name} is back to the current tune.`); app.setState(r.state); }
    }

    async function write() {
      const st = app.state;
      writing = true;
      draw();
      // rev says which draft the checks and the list of changes on this
      // screen describe. The program writes only that draft.
      const body = { name: mem.name || st.draft.suggestedName, note: mem.note, ack: acked(), ackKey: mem.ackKey, rev: lint && diff && lint.rev === diff.rev ? lint.rev : null };
      if (mem.editComments && mem.comments !== null) body.comments = mem.comments;
      const r = await app.run(() => api.post('/api/draft/write', body));
      writing = false;
      if (r) {
        mem.last = r.result;
        mem.round = null;
        forget();
        app.toast('ok', `Draft written and verified: ${r.result.draft.path}`);
        app.setState(r.state);
      }
      draw();
    }

    // A written draft is named by the SHA-256 of its file wherever this
    // screen refers to one.
    async function roundTrip(file, sha256) {
      const r = await app.run(async () => {
        const resp = await fetch(`/api/roundtrip?sha=${encodeURIComponent(sha256)}`, { method: 'POST', body: file, headers: { 'X-GC8-Token': api.token, 'Content-Type': 'application/octet-stream', 'X-Filename': encodeURIComponent(file.name) } });
        const data = await resp.json();
        if (!resp.ok) throw new Error(data.error || 'The check failed.');
        return data;
      });
      if (r) { mem.round = { ...r, file: file.name, sha256 }; draw(); }
    }

    // ---------- sections ----------
    function summaryCard() {
      const st = app.state;
      const d = st.draft;
      return h('div', { class: 'card' },
        h('div', { class: 'row' }, h('h2', { text: d.changes ? `The draft changes ${plural(d.changes, 'cell')} in ${plural(d.maps, 'map')}` : 'The draft is identical to the current tune' }),
          h('span', { class: 'spacer' }),
          h('button', { disabled: !d.canUndo, title: d.canUndo ? 'Undo: ' + d.undoLabel : '', text: 'Undo', on: { click: () => app.undo() } }),
          h('button', { disabled: !d.canRedo, title: d.canRedo ? 'Redo: ' + d.redoLabel : '', text: 'Redo', on: { click: () => app.redo() } })),
        h('div', { class: 'row small', style: { marginTop: '6px' } },
          tuneKey('current'), h('span', { text: st.current.name }),
          st.reference ? [tuneKey('reference'), h('span', { text: st.reference.name + (d.vsRef >= 0 ? ` — the draft differs from it in ${plural(d.vsRef, 'cell')}` : '') })] : h('span', { class: 'muted', text: 'No reference tune is open.' })));
    }

    function lintCard() {
      const f = (lint && lint.findings) || [];
      const order = { danger: 0, warn: 1, info: 2 };
      const bySeverity = (a, b) => (order[a.severity] ?? 3) - (order[b.severity] ?? 3);
      // What the current tune already had and the draft does not add to is listed
      // apart. Serious findings stay in the main list either way: they describe
      // the file that would be flashed.
      const apart = (x) => x.inherited && x.severity !== 'danger';
      const carried = f.filter(apart).sort(bySeverity);
      const own = f.filter((x) => !apart(x)).sort(bySeverity);
      const serious = own.filter((x) => x.severity === 'danger').length;
      const warn = own.filter((x) => x.severity === 'warn').length;
      const row = (x) => {
        const el = findingRow(x);
        if (x.mapId) el.append(h('div', { style: { gridColumn: 2 } }, h('button', { class: 'small quiet', text: 'Open the map', on: { click: () => app.go('maps', x.mapId) } })));
        return el;
      };
      return h('div', { class: 'card' },
        h('div', { class: 'row' }, h('h3', { text: 'Checks on the draft' }),
          own.length ? h('span', { class: 'chip strong' }, serious ? [icon('danger'), `${serious} serious`] : null, warn ? [icon('warn'), `${plural(warn, 'warning')}`] : null, !serious && !warn ? [icon('info'), `${plural(own.length, 'note')}`] : null)
            : h('span', { class: 'status' }, icon('ok'), carried.length ? 'nothing the draft adds to' : 'nothing to report'),
          carried.length ? h('span', { class: 'chip', text: `${carried.length} already in the current tune` }) : null),
        h('p', { class: 'small muted', text: 'These are rules of thumb applied to the whole draft (limits, shapes that do not look like a real map, differences between map copies' + (lint && lint.hasReference ? ', distance from the reference' : '') + '). Passing them does not make a tune safe; they only catch what can be caught without the engine.' }),
        own.map(row),
        carried.length ? h('details', { class: 'acc', open: true },
          h('summary', null, h('b', { text: 'Already so in the current tune' }), h('span', { class: 'muted small', text: `${plural(carried.length, 'finding')} this draft does not add to` })),
          h('p', { class: 'small muted', text: 'The current tune differs from the reference in these ways and the draft leaves them as they are, or makes them smaller. They are listed so the whole picture is in one place; they do not count towards the serious warnings of this draft.' }),
          carried.map(row)) : null);
    }

    function changesCard() {
      const maps = (diff && diff.maps) || [];
      const card = h('div', { class: 'card' }, h('h3', { text: 'Changes from the current tune' }));
      if (!maps.length) { card.append(h('p', { class: 'muted', text: 'None yet. Edit a map or accept suggestions under Auto-tune.' })); return card; }
      for (const m of maps) {
        const u = m.units ? ' ' + m.units : '';
        const dec = Math.max(...m.cells.map((c) => (String(c.new).split('.')[1] || '').length), 0);
        card.append(h('details', { class: 'acc', open: maps.length <= 3 },
          h('summary', null, h('b', { text: m.name }),
            h('span', { class: 'key' }, seriesKey(TUNES.draft.color, TUNES.draft.shape, false), `${m.cells.length} of ${plural(m.size, 'cell')}`),
            h('span', { class: 'muted small', text: Number.isFinite(m.min) ? (m.min === m.max ? `all by ${signed(m.min, dec)}${u}` : `from ${signed(m.min, dec)} to ${signed(m.max, dec)}${u}, mean ${signed(m.mean, dec + 1)}`) : '' }),
            h('span', { class: 'spacer' }),
            h('button', { class: 'small', text: 'Open the map', on: { click: (e) => { e.preventDefault(); app.go('maps', m.id); } } }),
            h('button', { class: 'small quiet', text: 'Revert', on: { click: (e) => { e.preventDefault(); revertMap(m); } } })),
          changeTable(m)));
      }
      return card;
    }

    function referenceCard() {
      const maps = (diff && diff.vsReference) || null;
      if (!maps) return null;
      const total = maps.reduce((a, m) => a + m.cells.length, 0);
      return h('div', { class: 'card' },
        h('details', { class: 'acc' },
          h('summary', null, h('b', { text: 'Where the draft stands against the reference' }), h('span', { class: 'key' }, seriesKey(TUNES.reference.color, TUNES.reference.shape, false), `${plural(total, 'cell')} in ${plural(maps.length, 'map')} differ`)),
          maps.length ? h('table', { class: 'data left' },
            h('thead', null, h('tr', null, h('th', { text: 'Map' }), h('th', { text: 'Cells that differ' }), h('th', { text: 'Draft minus reference' }), h('th'))),
            h('tbody', null, maps.map((m) => {
              const dec = Math.max(...m.cells.map((c) => (String(c.new).split('.')[1] || '').length), 0);
              return h('tr', null, h('td', { text: m.name }), h('td', { text: `${m.cells.length} of ${m.size}` }),
                h('td', { text: Number.isFinite(m.min) ? `${signed(m.min, dec)} to ${signed(m.max, dec)}${m.units ? ' ' + m.units : ''}` : '' }),
                h('td', null, h('button', { class: 'small quiet', text: 'Open the map', on: { click: () => app.go('maps', m.id) } })));
            }))) : h('p', { class: 'muted', text: 'The draft is identical to the reference.' })));
    }

    function projectionCard() {
      const st = app.state;
      if (!st.logs.length) return h('div', { class: 'card' }, h('h3', { text: 'Effect along your logged drives' }), h('p', { class: 'muted', text: 'Open a log to see what the draft would have looked up differently on a real drive.' }));
      const card = h('div', { class: 'card' },
        h('div', { class: 'row' }, h('h3', { text: 'Effect along a logged drive' }),
          h('select', { 'aria-label': 'Log', on: { change: (e) => { mem.log = Number(e.target.value); proj = null; draw(); loadProjection(); } } }, st.logs.map((l) => h('option', { value: String(l.id), text: l.name, selected: l.id === mem.log }))),
          h('span', { class: 'spacer' }),
          h('button', { class: 'small', text: 'Open the charts', on: { click: () => app.go('logs', String(mem.log)) } })));
      if (!proj) card.append(h('p', { class: 'muted', text: 'Working it out…' }));
      else if (proj.error) card.append(h('div', { class: 'notice' }, icon('warn'), h('div', { text: proj.error })));
      else {
        const t = statsTable(proj, (at) => { (app.memory.logs || (app.memory.logs = { id: 0, measured: null, projected: new Set(['spark', 'fuel', 'boostTarget']) })).focus = { id: mem.log, t: at }; app.go('logs', String(mem.log)); }, 'Show this moment in the log charts');
        card.append(t || h('p', { class: 'muted', text: 'Nothing the draft changes was reached on this drive.' }));
      }
      card.append(h('p', { class: 'small muted', style: { marginTop: '8px' }, text: PROJECTION_NOTE }));
      return card;
    }

    function historyCard() {
      const hist = app.state.draft.history || [];
      if (!hist.length) return null;
      const src = { edit: 'typed or tool', revert: 'revert', maf: 'auto-tune: MAF', knock: 'auto-tune: timing', boost: 'auto-tune: boost', fuel: 'auto-tune: fuel' };
      return h('div', { class: 'card' },
        h('details', { class: 'acc' }, h('summary', null, h('b', { text: 'Steps taken' }), h('span', { class: 'muted small', text: `${plural(hist.length, 'step')}; Undo takes back the last one` })),
          h('table', { class: 'data left' }, h('tbody', null, [...hist].reverse().map((g) => h('tr', null,
            h('td', { text: new Date(g.time).toLocaleTimeString() }), h('td', { text: g.label }), h('td', { class: 'muted', text: src[g.source] || g.source }), h('td', { text: plural(g.cells, 'cell') })))))));
    }

    function okList(items) {
      return h('ul', { class: 'ok-list' }, items.map((t) => h('li', null, icon('ok'), h('span', { text: t }))));
    }

    function roundTripBox(sha256) {
      const input = h('input', { type: 'file', accept: '.tune,.json', hidden: true, on: { change: () => { if (input.files.length) roundTrip(input.files[0], sha256); input.value = ''; } } });
      const box = h('div', { style: { marginTop: '10px' } },
        h('div', { class: 'row' }, h('b', { text: 'Round-trip check' }), h('button', { class: 'small', text: 'Choose the file projectLAMBDA saved…', on: { click: () => input.click() } }), input),
        h('p', { class: 'small muted', text: 'Load the draft in projectLAMBDA, save it there under a new name, and give that file to this check. Every cell should come back as written.' }));
      const r = mem.round;
      if (r && r.sha256 === sha256) {
        box.append(h('div', { class: 'notice' + (r.identical ? ' info' : '') }, icon(r.identical ? 'ok' : 'warn'),
          h('div', null, h('b', { text: r.identical ? `${r.file}: every cell came back as written.` : `${r.file}: ${plural(r.count, 'cell')} came back different` + ((r.structural || []).length ? ', and the structure differs' : '') + '.' }),
            (r.structural || []).map((t) => h('div', { text: t })),
            (r.notes || []).map((t) => h('div', { class: 'small muted', text: t })))));
        for (const m of r.cells || []) {
          box.append(h('details', { class: 'acc' }, h('summary', null, h('b', { text: m.name }), h('span', { class: 'muted small', text: `${m.cells.length} of ${plural(m.size, 'cell')} differ` })),
            h('div', { style: { maxHeight: '260px', overflow: 'auto' } }, h('table', { class: 'data' },
              h('thead', null, h('tr', null, h('th', { text: 'Cell' }), h('th', { text: 'Written' }), h('th', { text: 'Came back' }))),
              h('tbody', null, m.cells.map((c) => h('tr', null, h('td', { text: [c.rowLabel, c.colLabel].filter(Boolean).join(' · ') || m.name }), h('td', { text: c.old }), h('td', { text: c.new }))))))));
        }
      }
      return box;
    }

    function writeCard() {
      const st = app.state;
      const d = st.draft;
      const serious = ((lint && lint.findings) || []).filter((x) => x.severity === 'danger').length;
      const card = h('div', { class: 'card' }, h('h3', { text: 'Write the draft to a new file' }));
      if (st.current.demo) {
        card.append(h('div', { class: 'notice info' }, icon('info'), h('div', { text: 'The demonstration tune is made-up data and is never written as a tune file. Open your own tune on the Start page to write a draft.' })));
      } else if (st.current.viewOnly) {
        card.append(h('div', { class: 'notice' }, icon('warn'), h('div', null, h('b', { text: 'No draft is written from this tune. ' }), st.current.viewOnly)));
      } else if (d.evidenceHold) {
        card.append(h('div', { class: 'notice' }, icon('warn'), h('div', { text: d.evidenceHold })));
      } else if (!d.changes) {
        card.append(h('p', { class: 'muted', text: 'There is nothing to write: the draft is identical to the current tune.' }));
      } else {
        const name = h('input', { type: 'text', value: mem.name || d.suggestedName, style: { width: '100%' }, data: { keep: 'name' }, on: { input: (e) => { mem.name = e.target.value; } } });
        const note = h('textarea', { rows: 2, placeholder: 'What this draft is for (kept in the change report next to the file)', data: { keep: 'note' }, on: { input: (e) => { mem.note = e.target.value; } } });
        note.value = mem.note;
        const comments = h('textarea', { rows: 3, disabled: !mem.editComments, data: { keep: 'comments' }, on: { input: (e) => { mem.comments = e.target.value; } } });
        comments.value = mem.comments !== null ? mem.comments : d.comments;
        // add(), not append(): the browser's own append() prints a missing
        // part as the word "null".
        add(card, [
          h('p', { class: 'small muted', text: `The file goes to ${st.dataDir}${st.dataDir.includes('\\') ? '\\' : '/'}drafts. Nothing is overwritten: the tune you opened stays as it is, and an existing draft of the same name is refused.` }),
          h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))' } },
            h('label', { class: 'field' }, h('span', { text: 'File name' }), name),
            h('label', { class: 'field' }, h('span', { text: 'Note for the change report' }), note)),
          h('div', { style: { marginTop: '10px' } },
            h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: mem.editComments, on: { change: (e) => { mem.editComments = e.target.checked; if (mem.comments === null) mem.comments = d.comments; draw(); } } }), 'Replace the comment text stored inside the tune'),
            h('div', { class: 'small muted', text: 'Left unticked, the description fields of the tune are carried over exactly as they are.' }),
            mem.editComments ? h('div', { style: { marginTop: '6px' } }, comments) : null),
          serious ? h('div', { class: 'notice', style: { marginTop: '10px' } }, icon('danger'), h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: acked(), on: { change: (e) => { mem.ack = e.target.checked; mem.ackKey = e.target.checked ? ((lint && lint.ackKey) || '') : ''; draw(); } } }), `I have read the ${serious === 1 ? 'serious warning' : serious + ' serious warnings'} in the checks above and want to write this draft anyway.`)) : null,
          h('div', { class: 'row', style: { marginTop: '12px' } },
            h('button', { class: 'primary', disabled: writing || (serious > 0 && !acked()), text: writing ? 'Writing…' : 'Write and verify the draft', on: { click: write } }),
            h('span', { class: 'small muted', text: 'The program then reads the file back and checks that it differs from the current tune in exactly the changed cells.' }))]);
      }
      const last = mem.last;
      const listed = (sha256) => st.written.some((w) => w.sha256 === sha256);
      const superseded = (w) => w?.oxygenSuperseded ? h('div', { class: 'notice' }, icon('warn'),
        h('span', { text: 'Historical export. Its oxygen-source evidence changed after writing. Reassess this file before use.' })) : null;
      if (last && listed(last.draft.sha256)) {
        card.append(h('div', { style: { marginTop: '14px', borderTop: '1px solid var(--border)', paddingTop: '12px' } },
          superseded(st.written.find((w) => w.path === last.draft.path)),
          h('div', { class: 'status' }, icon('ok'), 'File readback verified'),
          h('dl', { class: 'kv small' },
            h('dt', { text: 'Draft' }), h('dd', null, h('code', { text: last.draft.path })),
            last.draft.report ? [h('dt', { text: 'Change report' }), h('dd', null, h('code', { text: last.draft.report }))] : null,
            h('dt', { text: 'SHA-256' }), h('dd', null, h('code', { text: last.draft.sha256 })),
            h('dt', { text: 'Changed cells' }), h('dd', { text: String(last.draft.cells) })),
          okList(last.verified || []),
          h('div', { class: 'row' }, h('a', { class: 'btn', href: api.downloadURL(last.draft.sha256), download: '', text: 'Save a copy elsewhere…' })),
          h('h3', { text: 'Before this goes in the car', style: { marginTop: '14px' } }),
          h('ol', { class: 'steps check-list' }, (last.checklist || []).map((t) => h('li', { text: t }))),
          roundTripBox(last.draft.sha256)));
      }
      const others = st.written.filter((w) => !(last && w.sha256 === last.draft.sha256 && w.path === last.draft.path));
      if (others.length) {
        card.append(h('details', { class: 'acc', style: { marginTop: '10px' } }, h('summary', null, h('b', { text: 'Drafts written earlier in this session' }), h('span', { class: 'muted small', text: String(others.length) })),
          others.map((w) => h('div', { style: { margin: '8px 0' } }, superseded(w),
            h('div', { class: 'row small' }, h('code', { text: w.path }), h('span', { class: 'muted', text: `${plural(w.cells, 'cell')} · ${new Date(w.time).toLocaleString()}` }), h('a', { class: 'btn', href: api.downloadURL(w.sha256), download: '', text: 'Save a copy…' })),
            roundTripBox(w.sha256)))));
      }
      return card;
    }

    function draw() {
      const keep = host.scrollTop;
      // The screen is drawn again whenever the program says something new
      // (a log was opened by the folder watcher, a recording ended), which
      // can be while the file name or a note is being typed. The text is
      // kept as it is typed; the field keeps the keyboard and the caret too.
      const at = document.activeElement;
      const typing = at && page.contains(at) && at.dataset && at.dataset.keep ? { field: at.dataset.keep, from: at.selectionStart, to: at.selectionEnd } : null;
      clear(page);
      if (!app.state.current) {
        page.append(h('div', { class: 'empty' }, h('h2', { text: 'No tune is open' }), h('p', { text: 'Open the tune that is in the car on the Start page first.' }), h('button', { class: 'primary', text: 'Go to Start', on: { click: () => app.go('start') } })));
        return;
      }
      add(page, [summaryCard(), lintCard(), changesCard(), referenceCard(), projectionCard(), historyCard(), writeCard()]);
      host.scrollTop = keep;
      if (typing) {
        const field = page.querySelector(`[data-keep="${typing.field}"]`);
        if (field && !field.disabled) {
          field.focus({ preventScroll: true });
          try { field.setSelectionRange(typing.from, typing.to); } catch (e) { /* the caret goes to the end */ }
        }
      }
    }

    load();
    return {
      update(st) {
        if (!st.current) { draw(); return; }
        if (st.current.sha256 + '|' + (st.reference ? st.reference.sha256 : '') + '|' + st.draft.rev !== loadedRev) load(); else { draw(); loadProjection(); }
      },
      destroy() { dead = true; },
    };
  },
};
