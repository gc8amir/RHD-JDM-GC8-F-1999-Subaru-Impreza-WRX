// Start: open the files for a session and see what the program made of them.
import * as api from '../api.js';
import { h, clear, add, icon, tuneKey, fmtDuration, fmtBytes, plural } from '../util.js';

function dropZone(text, accept, multiple, onFiles) {
  const input = h('input', { type: 'file', accept, multiple, hidden: true, on: { change: () => { if (input.files.length) onFiles([...input.files]); input.value = ''; } } });
  const zone = h('div', { class: 'drop' }, h('button', { text, on: { click: () => input.click() } }), h('div', { class: 'small', style: { marginTop: '6px' }, text: 'or drop the file here' }), input);
  zone.addEventListener('dragover', (e) => { e.preventDefault(); zone.classList.add('over'); });
  zone.addEventListener('dragleave', () => zone.classList.remove('over'));
  zone.addEventListener('drop', (e) => {
    e.preventDefault();
    e.stopPropagation();
    zone.classList.remove('over');
    const files = [...(e.dataTransfer ? e.dataTransfer.files : [])];
    if (files.length) onFiles(multiple ? files : files.slice(0, 1));
  });
  return zone;
}

function issueList(issues) {
  if (!issues || !issues.length) return null;
  const order = { error: 0, danger: 0, warn: 1, info: 2 };
  const sorted = [...issues].sort((a, b) => (order[a.severity] ?? 3) - (order[b.severity] ?? 3));
  const shown = sorted.slice(0, 8);
  const serious = (i) => i.severity === 'danger' || i.severity === 'error';
  return h('details', { class: 'acc', open: sorted.some(serious) },
    h('summary', null, icon(serious(sorted[0]) ? 'danger' : sorted[0].severity === 'warn' ? 'warn' : 'info'), ' ', plural(issues.length, 'note') + ' from checking this file'),
    h('ul', { class: 'plain small' }, shown.map((i) => h('li', { style: { margin: '4px 0' } }, i.mapId ? h('code', { text: i.mapId + ' ' }) : null, i.message))),
    sorted.length > shown.length ? h('div', { class: 'small muted', text: `…and ${sorted.length - shown.length} more.` }) : null);
}

function slotDetails(sl) {
  const meta = (sl.meta || []).filter((m) => m.value);
  return h('div', null,
    h('dl', { class: 'kv small' },
      h('dt', { text: 'ECU' }), h('dd', null, `${sl.calId} · ROM id ${sl.romId}` + (sl.carId ? ` · car ${sl.carId}` : '')),
      h('dt', { text: 'Contents' }), h('dd', { text: `${plural(sl.maps, 'map')}, ${sl.cells.toLocaleString('en-US')} values, file format ${sl.version || 'not stated'}` }),
      meta.map((m) => [h('dt', { text: m.key }), h('dd', { text: m.value })]),
      h('dt', { text: 'SHA-256' }), h('dd', null, h('code', { title: sl.sha256, text: sl.sha256.slice(0, 16) + '…' }))),
    issueList(sl.issues),
    // A tune that names a ROM or a car the program was not made for can be
    // looked at and compared, and nothing more. The program says why.
    sl.viewOnly ? h('div', { class: 'notice', style: { marginTop: '8px' } }, icon('warn'), h('div', null, h('b', { text: 'This tune can only be looked at. ' }), sl.viewOnly)) : null);
}

export default {
  id: 'start',
  title: 'Start',
  mount(host, app) {
    const page = h('div', { class: 'page' });
    host.append(page);
    let watchInfo = null;
    let watchRequest = 0;
    // The folder field, and what was typed into it and not used yet. The
    // screen is drawn again whenever the program says something new, which
    // can be while a folder is being typed.
    let dirField = null;
    let dirTyped = null;

    function replacementQuery(st, action) {
      const changes = st.draft ? st.draft.changes : 0;
      if (changes && !window.confirm(`${action} discards ${plural(changes, 'changed cell')} and the undo history. Continue?`)) return null;
      return new URLSearchParams({ rev: String(st.draft ? st.draft.rev : 0), discard: String(changes > 0) });
    }

    async function loadDemo(shown) {
      const query = replacementQuery(shown, 'Loading the demonstration');
      if (!query) return;
      const state = await app.run(() => api.post(`/api/demo?${query}`));
      if (state) {
        app.setState(state);
        app.toast('info', 'Demonstration data loaded: a made-up tune, a reference and two simulated drives.');
      }
    }

    const openTune = async (slot, file) => {
      const st = app.state;
      const query = slot === 'current' ? replacementQuery(st, `Opening ${file.name}`) : new URLSearchParams();
      if (!query) return;
      query.set('slot', slot);
      const wasDemo = slot === 'current' && !!(st.current && st.current.demo);
      const next = await app.run(() => api.upload(`/api/tune?${query}`, file));
      if (!next) return;
      app.setState(next);
      app.toast('ok', `${file.name} is open as the ${slot} tune.`);
      if (wasDemo && !(next.current && next.current.demo)) app.toast('info', 'The demonstration is closed: its made-up reference tune and drives were removed.');
    };

    const openLogs = async (files) => {
      for (const f of files) {
        const r = await app.run(() => api.upload('/api/logs', f));
        if (r) {
          app.setState(r.state);
          const w = r.log.warnings || [];
          app.toast(w.length ? 'warn' : 'ok', `${f.name}: ${r.log.samples.toLocaleString('en-US')} samples, ${fmtDuration(r.log.duration)}.` + (w.length ? ` ${w[0]}` : ''));
        }
      }
    };

    const loadWatch = async () => {
      const request = ++watchRequest;
      let info = null;
      try { info = await api.get('/api/watch'); } catch (e) { /* The folder list is unavailable. */ }
      if (request !== watchRequest) return;
      watchInfo = info;
      draw();
    };

    function tuneCard() {
      const st = app.state;
      const cur = st.current;
      const ref = st.reference;
      return h('div', { class: 'card' },
        h('h2', { text: 'Tunes' }),
        h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))' } },
          h('div', null,
            h('div', { class: 'row' }, tuneKey('current', 'Current tune'), h('span', { class: 'muted small', text: 'the file that is in the ECU now' })),
            cur ? h('div', null, h('div', { style: { fontWeight: 600, margin: '6px 0 2px', overflowWrap: 'anywhere' }, text: cur.name }), slotDetails(cur)) : null,
            h('div', { style: { marginTop: '10px' } }, dropZone(cur ? 'Open a different tune…' : 'Open the current tune…', '.tune,.json', false, (f) => openTune('current', f[0])))),
          h('div', null,
            h('div', { class: 'row' }, tuneKey('reference', 'Reference tune'), h('span', { class: 'muted small', text: 'optional: the base map you started from, or the stock map' })),
            ref ? h('div', null,
              h('div', { class: 'row', style: { margin: '6px 0 2px' } }, h('span', { style: { fontWeight: 600, overflowWrap: 'anywhere' }, text: ref.name }),
                h('button', { class: 'small quiet', text: 'Close', on: { click: async () => { const n = await app.run(() => api.post('/api/reference/close')); if (n) app.setState(n); } } })),
              slotDetails(ref)) : h('p', { class: 'muted small', style: { marginTop: '6px' }, text: 'With a reference open, every map and chart shows three layers: what is in the car, what the draft would change, and where both stand against the reference.' }),
            h('div', { style: { marginTop: '10px' } }, cur ? dropZone(ref ? 'Open a different reference…' : 'Open a reference tune…', '.tune,.json', false, (f) => openTune('reference', f[0])) : h('div', { class: 'muted small', text: 'Open the current tune first.' })))),
        cur ? h('div', { class: 'row', style: { marginTop: '12px' } },
          tuneKey('draft', 'Draft'),
          h('span', { class: 'small', text: cur.viewOnly ? 'An exact copy of the current tune. It takes no edits and no suggestions, and nothing is written from it: the tune can only be looked at (see above).' : st.draft.changes ? `${plural(st.draft.changes, 'cell')} changed in ${plural(st.draft.maps, 'map')}. Nothing is written until you ask for it under Review & write.` : 'Starts as an exact copy of the current tune. Edits and accepted suggestions go here, never into the file you opened.' }),
          h('span', { class: 'spacer' }),
          h('button', { class: 'primary', text: 'Go to the maps', on: { click: () => app.go('maps', app.memory.mapId || '') } })) : null);
    }

    function logCard() {
      const st = app.state;
      const w = st.watch || {};
      const dirInput = h('input', { type: 'text', value: dirTyped !== null ? dirTyped : (w.dir || ''), style: { flex: 1, minWidth: '240px' }, 'aria-label': 'Folder with data logs', on: { input: (e) => { dirTyped = e.target.value; } } });
      dirField = dirInput;
      const setWatch = async (body) => {
        const n = await app.run(async () => {
          try { return await api.post('/api/watch', body); }
          catch (e) {
            if (e.stale) {
              dirTyped = null;
              loadWatch();
            }
            throw e;
          }
        });
        if (n) { if ('dir' in body) dirTyped = null; app.setState(n); loadWatch(); }
      };
      const notOpened = w.notOpened || [];
      const files = watchInfo && watchInfo.watch.dir === w.dir ? (watchInfo.files || []) : [];
      return h('div', { class: 'card' },
        h('h2', { text: 'Data logs' }),
        h('p', { class: 'muted small', text: 'Logs recorded by projectLAMBDA (CSV) are what the automatic tuning works from. Record them with the current tune in the car; a log made with a different tune describes a different engine setup.' }),
        st.logs.length ? h('table', { class: 'data left', style: { marginBottom: '10px' } },
          h('thead', null, h('tr', null, h('th', { text: 'Log' }), h('th', { text: 'Length' }), h('th', { text: 'Samples' }), h('th', { text: 'Channels' }), h('th', { text: 'From' }), h('th'))),
          h('tbody', null, st.logs.map((l) => h('tr', null,
            h('td', null, h('a', { href: '#logs/' + l.id, text: l.name }), (l.warnings || []).length ? h('div', { class: 'small muted' }, icon('warn'), ' ', l.warnings[0], l.warnings.length > 1 ? ` (+${l.warnings.length - 1} more)` : '') : null),
            h('td', { text: fmtDuration(l.duration) }),
            h('td', { text: l.samples.toLocaleString('en-US') }),
            h('td', { text: String(l.channels.filter((c) => c.key).length) + ' recognised of ' + l.channels.length }),
            h('td', { text: { file: 'file', folder: 'log folder', live: 'live recording', demo: 'demonstration' }[l.source] || l.source }),
            h('td', null, h('button', { class: 'small quiet', text: 'Close', on: { click: async () => { const n = await app.run(() => api.post('/api/logs/remove', { id: l.id })); if (n) app.setState(n); } } })))))) : null,
        dropZone('Open data logs…', '.csv,.txt,.log', true, openLogs),
        h('h3', { text: 'Log folder', style: { marginTop: '14px' } }),
        h('div', { class: 'row' }, dirInput,
          h('button', { text: 'Use this folder', on: { click: () => setWatch({ dir: dirInput.value }) } }),
          h('label', { class: 'check' }, h('input', { type: 'checkbox', checked: !!w.on, disabled: !w.dir, on: { change: (e) => setWatch({ on: e.target.checked }) } }), 'Open new logs as they appear')),
        h('div', { class: 'small muted', style: { marginTop: '4px' } },
          !w.dir ? 'No folder chosen.' : !w.exists ? [icon('warn'), ' This folder does not exist (yet). projectLAMBDA creates it the first time it saves a log.'] :
            w.on ? `Watching. ${plural(w.imported || 0, 'log')} opened automatically so far. A file is opened once it has stopped growing.` : 'Not watching. You can still open single files from the list.',
          w.error ? [' ', icon('warn'), ' ', w.error] : null),
        // The owner's list of stretches whose clock is disturbed, where the
        // data folder holds one (read when the program starts).
        st.clockList ? h('div', { class: 'small muted', style: { marginTop: '4px' } },
          st.clockList.note ? [icon('warn'), ' ', st.clockList.note] :
            `Clock exclusion list ${st.clockList.path}: ${plural(st.clockList.rows, 'row')} in ${plural(st.clockList.files, 'file')}, named by the SHA-256 of each file, are held when such a file is opened: they are shown, and nothing that needs time as evidence is drawn from them.`) : null,
        // New files the program did not open by itself, each with the
        // reason. A file stays here for as long as it stays as it is.
        notOpened.length ? h('ul', { class: 'plain small', style: { marginTop: '4px' } },
          notOpened.map((f) => h('li', { style: { margin: '2px 0' } }, icon('warn'), ' Not opened: ', f.reason)),
          w.notOpenedMore ? h('li', { class: 'muted', style: { margin: '2px 0' }, text: `…and ${plural(w.notOpenedMore, 'more new file')} that ${w.notOpenedMore === 1 ? 'was' : 'were'} not opened.` }) : null) : null,
        files.length ? h('div', { style: { maxHeight: '220px', overflow: 'auto', marginTop: '8px' } }, h('table', { class: 'data left' },
          h('tbody', null, files.slice(0, 60).map((f) => h('tr', null,
            h('td', { text: f.name }), h('td', { text: fmtBytes(f.size) }), h('td', { text: new Date(f.modified).toLocaleString() }),
            h('td', null, f.open ? h('span', { class: 'muted', text: 'open' }) : h('button', { class: 'small', text: 'Open', on: { click: async () => { const r = await app.run(() => api.post('/api/watch/import', { name: f.name })); if (r) { app.setState(r.state); loadWatch(); } } } }))))))) : null);
    }

    function guideCard() {
      const st = app.state;
      return h('div', { class: 'card' },
        h('h2', { text: 'How a session goes' }),
        h('ol', { class: 'steps' },
          h('li', null, h('b', { text: 'Open the tune that is in the car' }), ' and, if you have it, the base or stock map as the reference.'),
          h('li', null, h('b', { text: 'Open logs recorded with that tune.' }), ' Steady cruising and a few clean pulls give the analyses something to work with.'),
          h('li', null, h('b', { text: 'Run the analyses under Auto-tune.' }), ' Each suggestion comes with the log evidence behind it; you accept all, some or none.'),
          h('li', null, h('b', { text: 'Look at every change on the maps' }), ' with the current tune, the draft and the reference laid over each other, and at what each tune would have looked up along your logged drives.'),
          h('li', null, h('b', { text: 'Write the draft' }), ' to a new file. The program reads the file back and checks that it differs from the current tune in exactly the cells you changed.'),
          h('li', null, h('b', { text: 'Load the draft in projectLAMBDA' }), ', check its log window for warnings, and flash it from there.')),
        h('p', { class: 'small muted', style: { marginTop: '10px' }, text: 'This program never writes to the ECU. Reading and flashing the ECU, live tuning, clearing trouble codes, the licence and the adapter firmware stay in projectLAMBDA. Over Bluetooth this program only reads live values and trouble codes.' }),
        !st.current || st.current.demo ? h('div', { class: 'row', style: { marginTop: '8px' } },
          h('button', { text: st.current ? 'Reload the demonstration data' : 'Try it with demonstration data', on: { click: () => loadDemo(st) } }),
          h('span', { class: 'small muted', text: 'A made-up tune and simulated drives, clearly marked, to try the screens without your own files.' })) : null,
        h('p', { class: 'small muted', style: { marginTop: '10px' } }, 'Drafts, change reports and live recordings are saved in ', h('code', { text: st.dataDir }), '.'));
    }

    function draw() {
      // A folder that is being typed keeps the keyboard and the caret.
      const typing = dirField && document.activeElement === dirField ? [dirField.selectionStart, dirField.selectionEnd] : null;
      clear(page);
      add(page, [tuneCard(), logCard(), guideCard()]);
      if (typing) {
        dirField.focus();
        try { dirField.setSelectionRange(typing[0], typing[1]); } catch (e) { /* the caret goes to the end */ }
      }
    }

    draw();
    loadWatch();
    return {
      update: () => draw(),
      // The watcher opened a log or has something new to say: the list of
      // the folder (which files there are, which are open) is asked for again.
      folderChanged: () => loadWatch(),
    };
  },
};
