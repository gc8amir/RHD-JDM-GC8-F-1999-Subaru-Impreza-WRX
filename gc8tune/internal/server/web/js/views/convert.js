// A file-only round trip through an external table editor. Its inputs and
// review are separate from the current tune, reference, draft and live link.
import * as api from '../api.js';
import { h, clear, add, icon, plural, fmtBytes, download, findingRow } from '../util.js';

const LIMITS = { source: 4 * 1024 * 1024, workspace: 16 * 1024 * 1024, edited: 1024 * 1024 + 257 };
const PAGE_SIZE = 100;

export default {
  id: 'convert',
  title: 'Converter',
  mount(host, app) {
    const mem = app.memory.convert || (app.memory.convert = { source: null, workspace: null, edited: null, review: null, ack: false, exported: null });
    const page = h('div', { class: 'page' });
    host.append(page);
    let generation = 0;
    let controller = null;
    let busy = '';
    let dead = false;
    let error = '';
    let message = '';
    let filter = '';
    let pageNumber = 0;

    function forgetReview() {
      mem.review = null;
      mem.ack = false;
      filter = '';
      pageNumber = 0;
    }

    function choose(key, file) {
      // Late answers must not repopulate a review after an input changes.
      generation++;
      if (controller) controller.abort();
      controller = null;
      busy = '';
      error = '';
      message = '';
      forgetReview();
      if (key === 'source') mem.exported = null;
      mem[key] = null;
      if (file && file.size > LIMITS[key]) error = `${file.name} is too large. This input accepts at most ${LIMITS[key].toLocaleString('en-US')} bytes.`;
      else if (file && file.size === 0) error = `${file.name} is empty.`;
      else mem[key] = file;
      draw();
    }

    function picker(key, title, accept, help) {
      const file = mem[key];
      const input = h('input', { type: 'file', accept, 'aria-label': title, on: { change: () => { if (input.files.length) choose(key, input.files[0]); } } });
      return h('div', { class: 'field' },
        h('label', { style: { fontWeight: 600 }, text: title }), input,
        file ? h('div', { class: 'row small', style: { overflowWrap: 'anywhere' } },
          h('span', { text: `${file.name} · ${fmtBytes(file.size)}` }),
          h('button', { class: 'small quiet', text: 'Clear', 'aria-label': `Clear ${title}`, on: { click: () => choose(key, null) } })) : null,
        h('div', { class: 'muted small', text: help }));
    }

    function returnForm(review = null) {
      const form = new FormData();
      form.set('workspace', mem.workspace, mem.workspace.name);
      form.set('edited', mem.edited, mem.edited.name);
      if (review) {
        form.set('reviewSHA256', review.reviewSHA256);
        form.set('confirmed', 'true');
      }
      return form;
    }

    async function request(path, body, signal, binary = false) {
      const headers = { 'X-GC8-Token': api.token };
      if (body instanceof File) headers['Content-Type'] = 'application/octet-stream';
      let response;
      try { response = await fetch(path, { method: 'POST', headers, body, signal, cache: 'no-store' }); }
      catch (e) {
        if (e.name === 'AbortError') throw e;
        throw new Error('The program is not answering. Is the gc8tune window still open?');
      }
      if (!response.ok) {
        let detail;
        try { detail = await response.json(); } catch (e) { detail = null; }
        throw new Error((detail && detail.error) || `The conversion request failed (${response.status}).`);
      }
      if (!binary) return response.json();
      if (!(response.headers.get('Content-Type') || '').startsWith('application/zip')) throw new Error('The program did not return a workspace ZIP. Nothing was downloaded.');
      return { blob: await response.blob(), headers: response.headers };
    }

    async function perform(kind) {
      if (busy || dead) return;
      if (kind === 'export' && !mem.source) return;
      if (kind !== 'export' && (!mem.workspace || !mem.edited)) return;
      if (kind === 'import' && (!mem.review || !mem.ack)) return;
      const reviewed = kind === 'import' ? mem.review : null;
      const body = kind === 'export' ? mem.source : returnForm(reviewed);
      const mine = ++generation;
      controller = new AbortController();
      const signal = controller.signal;
      busy = kind;
      error = '';
      message = '';
      if (kind === 'inspect') forgetReview();
      draw();
      try {
        const result = await request(`/api/convert/${kind}`, body, signal, kind !== 'inspect');
        if (dead || mine !== generation) return;
        if (kind === 'inspect') {
          if (!result || !result.summary || !Array.isArray(result.changes) || !/^[0-9a-f]{64}$/.test(result.reviewSHA256 || '')) throw new Error('The program returned an incomplete review. Preview these files again.');
          mem.review = result;
          mem.ack = false;
        } else if (kind === 'export') {
          mem.exported = { sourceSHA256: result.headers.get('X-GC8-Source-SHA256') || '', workspaceID: result.headers.get('X-GC8-Workspace-ID') || '' };
          download('gc8tune-editor-workspace.zip', result.blob, 'application/zip');
          message = 'Workspace ZIP prepared for download. Keep this original ZIP unchanged; edit an extracted copy of workspace.bin.';
        } else {
          if (result.headers.get('X-GC8-Review-SHA256') !== reviewed.reviewSHA256) throw new Error('The returned file does not match this review. Nothing was downloaded. Preview the files again.');
          download('gc8tune-converted-tune.zip', result.blob, 'application/zip');
          mem.ack = false;
          message = 'Tune and report ZIP prepared for download. Open converted.tune in projectLAMBDA, read its log window, and compare the changed cells before using it.';
        }
      } catch (e) {
        if (dead || mine !== generation || e.name === 'AbortError') return;
        error = e.message || String(e);
        if (kind !== 'export') forgetReview();
      } finally {
        if (!dead && mine === generation) {
          busy = '';
          controller = null;
          draw();
        }
      }
    }

    function warnings(review) {
      return [...new Set([...(review.summary.warnings || []), ...(review.warnings || [])])];
    }

    function reviewCard() {
      const review = mem.review;
      if (!review) return null;
      const summary = review.summary;
      const changes = review.changes;
      const notes = warnings(review);
      const findings = review.findings || [];
      const maps = [...new Set(changes.map((c) => c.mapID))].sort();
      const selected = filter ? changes.filter((c) => c.mapID === filter) : changes;
      const pages = Math.max(1, Math.ceil(selected.length / PAGE_SIZE));
      pageNumber = Math.min(pageNumber, pages - 1);
      const first = pageNumber * PAGE_SIZE;
      const shown = selected.slice(first, first + PAGE_SIZE);
      const table = shown.length ? h('div', { class: 'gridwrap', style: { maxHeight: '520px' }, tabindex: 0, role: 'region', 'aria-label': 'Converted cell changes' },
        h('table', { class: 'data' },
          h('thead', null, h('tr', null, ['Map', 'Cell (row, column)', 'Before', 'Requested in editor', 'Returned in tune', 'Units', 'Notes'].map((s) => h('th', { text: s })))),
          h('tbody', null, shown.map((c) => h('tr', null,
            h('td', { class: 'left', text: c.mapID }),
            h('td', { text: `${c.row + 1}, ${c.column + 1}` }),
            h('td', { text: c.before }), h('td', { text: c.requested }), h('td', { style: { fontWeight: 600 }, text: c.after }),
            h('td', { text: c.units || '—' }),
            h('td', { text: [c.isAxis ? 'Axis breakpoint' : '', c.rounded ? 'Rounded to source precision' : ''].filter(Boolean).join(' · ') || '—' })))))) : h('p', { class: 'muted', text: 'No values differ. The returned tune will preserve the source file.' });
      return h('div', { class: 'card' },
        h('h2', { text: '4. Review and return to Lambda' }),
        h('p', { text: `${summary.calibrationID} · ROM ${summary.romID} · ${plural(changes.length, 'changed cell')} in ${plural(maps.length, 'map')}` }),
        h('p', { class: 'small muted', text: `${plural(summary.maps, 'map')} in the source; ${summary.editableMaps} editable and ${summary.lockedMaps} locked. ${Number(summary.values).toLocaleString('en-US')} values. Row and column labels below start at 1.` }),
        h('div', { class: 'notice info', style: { margin: '12px 0' } }, icon('info'), h('div', { text: 'The conversion validates file structure and permitted cells, then runs static map checks against the embedded source tune. It does not analyse driving logs or establish that the changes suit the engine. In the findings, the current and reference tune both mean this workspace’s source.' })),
        notes.length ? h('div', { class: 'notice', style: { marginBottom: '12px' } }, icon('warn'), h('div', null,
          h('b', { text: 'Conversion notes' }), h('ul', null, notes.map((note) => h('li', { text: String(note) }))))) : null,
        findings.length ? h('div', { style: { marginBottom: '16px' } },
          h('h3', { text: 'Static map checks' }),
          findings.map((f) => h('div', null,
            f.mapId ? h('div', { class: 'small muted', style: { marginTop: '8px' } }, h('code', { text: f.mapId })) : null,
            findingRow(f)))) : null,
        changes.length ? h('div', { class: 'row', style: { marginBottom: '10px' } },
          h('label', { class: 'field' }, h('span', { text: 'Show map' }), h('select', { 'aria-label': 'Filter changed maps', value: filter, on: { change: (e) => { filter = e.target.value; pageNumber = 0; draw(); } } },
            h('option', { value: '', selected: filter === '', text: 'All changed maps' }), maps.map((id) => h('option', { value: id, selected: filter === id, text: id })))),
          h('span', { class: 'spacer' }),
          h('span', { class: 'small', text: `${first + 1}–${first + shown.length} of ${selected.length} changed cells` }),
          h('button', { class: 'small', text: 'Previous', disabled: pageNumber === 0, on: { click: () => { pageNumber--; draw(); } } }),
          h('button', { class: 'small', text: 'Next', disabled: pageNumber + 1 >= pages, on: { click: () => { pageNumber++; draw(); } } })) : null,
        table,
        h('details', { class: 'acc', style: { marginTop: '12px' } },
          h('summary', { text: 'File identity and review hashes' }),
          h('dl', { class: 'kv small' },
            h('dt', { text: 'Workspace' }), h('dd', null, h('code', { text: summary.workspaceID })),
            h('dt', { text: 'Source SHA-256' }), h('dd', null, h('code', { text: summary.sourceSHA256 })),
            h('dt', { text: 'Edited SHA-256' }), h('dd', null, h('code', { text: review.editedSHA256 })),
            h('dt', { text: 'Output SHA-256' }), h('dd', null, h('code', { text: review.outputSHA256 })),
            h('dt', { text: 'Review SHA-256' }), h('dd', null, h('code', { text: review.reviewSHA256 })))),
        h('label', { class: 'row', style: { marginTop: '16px' } },
          h('input', { type: 'checkbox', checked: mem.ack, disabled: !!busy, on: { change: (e) => { mem.ack = e.target.checked; draw(); } } }),
          h('span', { text: 'I have reviewed the complete change list, static map findings, and conversion notes for these files.' })),
        h('div', { class: 'row', style: { marginTop: '12px' } },
          h('button', { class: 'primary', disabled: !!busy || !mem.ack, text: busy === 'import' ? 'Building verified download…' : 'Download tune + report ZIP', on: { click: () => perform('import') } }),
          h('span', { class: 'small muted', text: 'Contains converted.tune, the JSON review, and instructions for checking it in Lambda.' })));
    }

    function draw() {
      if (dead) return;
      clear(page);
      add(page, [
        h('div', null, h('h1', { text: 'Converter' }), h('p', { class: 'muted', text: 'Edit a Lambda tune in RomRaider or EcuFlash, then bring the edited workspace back here.' })),
        h('div', { class: 'notice' }, icon('warn'), h('div', null,
          h('b', { text: 'Synthetic editor workspace — not a native ECU ROM. ' }),
          'Use the workspace BIN only for table editing. The final .tune is for import into projectLAMBDA. This workflow does not change the current tune, reference, draft, or live connection.')),
        error ? h('div', { class: 'notice danger', role: 'alert' }, icon('danger'), h('div', { text: error })) : null,
        message ? h('div', { class: 'notice info', role: 'status' }, icon('info'), h('div', { text: message })) : null,
        h('div', { class: 'card' },
          h('h2', { text: '1. Export an editor workspace' }),
          picker('source', 'Source Lambda .tune', '.tune', 'Choose the saved tune to edit. Limit: 4 MiB. Keep a separate copy of this source file.'),
          h('div', { class: 'row', style: { marginTop: '12px' } },
            h('button', { disabled: !!busy || !mem.source, text: busy === 'export' ? 'Building workspace…' : 'Export workspace ZIP', on: { click: () => perform('export') } })),
          mem.exported ? h('dl', { class: 'kv small' },
            h('dt', { text: 'Workspace' }), h('dd', null, h('code', { text: mem.exported.workspaceID })),
            h('dt', { text: 'Source SHA-256' }), h('dd', null, h('code', { text: mem.exported.sourceSHA256 }))) : null),
        h('div', { class: 'card' },
          h('h2', { text: '2. Edit the extracted workspace' }),
          h('p', { text: 'Read the README in the ZIP. Extract a working copy, load its matching RomRaider or EcuFlash XML in that editor, and edit workspace.bin. Save the edited BIN under a new name. Keep the original ZIP unchanged for the return step.' }),
          h('p', { class: 'small muted', text: 'The XML files describe this synthetic workspace. They do not supply native ROM addresses or enable an ECU programming operation.' })),
        h('div', { class: 'card' },
          h('h2', { text: '3. Upload the workspace and edited BIN' }),
          h('div', { class: 'grid', style: { gridTemplateColumns: 'repeat(auto-fit, minmax(260px, 1fr))' } },
            picker('workspace', 'Original workspace ZIP', '.zip', 'Use the unchanged ZIP from step 1. Limit: 16 MiB.'),
            picker('edited', 'Edited workspace BIN', '.bin', `Use the BIN saved by the editor. It must keep the workspace size of ${LIMITS.edited.toLocaleString('en-US')} bytes.`)),
          h('div', { class: 'row', style: { marginTop: '12px' } },
            h('button', { disabled: !!busy || !mem.workspace || !mem.edited, text: busy === 'inspect' ? 'Checking changed cells…' : 'Preview changed cells', on: { click: () => perform('inspect') } }),
            h('span', { class: 'small muted', text: 'Changing either file clears the review and its confirmation.' }))),
        reviewCard(),
      ]);
    }

    draw();
    return {
      destroy() {
        dead = true;
        generation++;
        if (controller) controller.abort();
        // A confirmation is a deliberate action on the visible review, not a
        // permission that should be silently retained after leaving this tab.
        mem.ack = false;
      },
    };
  },
};
