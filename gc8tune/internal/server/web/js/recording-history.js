// List finalized files independently of the analysis logs open in this session.
import * as api from './api.js';
import { compareSHA256 } from './checksum.js';
import { add, clear, fmtBytes, h } from './util.js';
import { driveDetailsView, driveEndSummary, driveEndView } from './drive-details.js';
import { viewRowsButton } from './recording-rows.js';

function recordingRow(file, signal) {
  const result = h('div', { 'aria-live': 'polite' });
  const detailsPanel = h('div', { hidden: true, 'aria-live': 'polite' });
  const detailsButton = h('button', { class: 'small quiet', text: 'Drive details', 'aria-expanded': 'false',
    on: { click: async () => {
      detailsPanel.hidden = !detailsPanel.hidden;
      detailsButton.setAttribute('aria-expanded', String(!detailsPanel.hidden));
      if (detailsPanel.hidden || detailsPanel.firstElementChild) return;
      detailsButton.disabled = true;
      detailsPanel.textContent = 'Reading drive details…';
      try {
        const query = new URLSearchParams({ name: file.name });
        const { details, ended, endError } = await api.get('/api/live/history/details?' + query, signal);
        if (!signal.aborted) detailsPanel.replaceChildren(driveDetailsView(details), driveEndView(ended, endError));
      } catch (err) {
        if (!signal.aborted) detailsPanel.textContent = err.message;
      } finally {
        if (!signal.aborted) detailsButton.disabled = false;
      }
    } } });
  const button = h('button', { class: 'small quiet', text: 'Show SHA-256', on: { click: showHash } });
  async function showHash() {
    button.disabled = true;
    result.textContent = 'Reading the complete CSV…';
    try {
      const query = new URLSearchParams({ name: file.name });
      const { sha256 } = await api.get('/api/live/history/sha256?' + query, signal);
      if (signal.aborted) return;
      const status = h('span', { role: 'status' });
      const reference = h('input', { type: 'text', spellcheck: false, autocomplete: 'off',
        on: { input: () => { status.textContent = compareSHA256(reference.value, sha256); } } });
      clear(result);
      add(result, [
        h('code', { style: { overflowWrap: 'anywhere' }, text: sha256 }),
        h('label', { class: 'row' }, 'Compare with SHA-256', reference), status,
      ]);
      button.hidden = true;
    } catch (err) {
      if (signal.aborted) return;
      result.textContent = err.message;
      button.disabled = false;
    }
  }
  const download = h('a', { text: 'Download CSV', href: api.recordingDownloadURL(file.name),
    download: file.name, 'aria-label': 'Download ' + file.name });
  return h('tr', null,
    h('td', { text: file.name }), h('td', { text: new Date(file.modified).toLocaleString() }),
    h('td', { text: fmtBytes(file.bytes) }), h('td', { text: driveEndSummary(file) }), h('td', null,
      h('div', { class: 'row' }, download, viewRowsButton(file.name, signal), detailsButton, button), detailsPanel, result));
}

export function recordingHistory() {
  const panel = h('section', { class: 'card', 'aria-label': 'Saved recordings' });
  const content = h('div');
  const refresh = h('button', { class: 'small quiet', text: 'Refresh', on: { click: () => load() } });
  const day = h('input', { type: 'date', required: true, max: '9999-12-31' });
  const find = h('form', { class: 'row', on: { submit: (event) => {
    event.preventDefault();
    load('onOrBefore', day.value);
  } } }, h('label', null, 'Drives on or before ', day),
  h('button', { type: 'submit', class: 'small', text: 'Find drives' }));
  add(panel, [h('div', { class: 'row' }, h('h2', { text: 'Saved recordings' }), refresh), find, content]);
  let requests;
  let firstPage = true;

  async function load(direction, name) {
    requests?.abort();
    requests = new AbortController();
    const { signal } = requests;
    firstPage = !direction;
    const query = direction ? '?' + new URLSearchParams({ [direction]: name }).toString() : '';
    refresh.disabled = true;
    clear(content);
    add(content, [h('p', { class: 'small muted', role: 'status', text: 'Loading saved recordings…' })]);
    try {
      const page = await api.get('/api/live/history' + query, signal);
      if (signal.aborted) return;
      clear(content);
      if (!page.recordings.length) {
        const message = direction === 'onOrBefore' ? 'No saved drives on or before ' + name + '.'
          : direction ? 'This page has no saved recordings. Refresh to see the latest files.' : 'No recordings have been saved to disk.';
        add(content, [h('p', { class: 'small muted', role: 'status', text: message })]);
        if (page.newer) add(content, [h('button', { class: 'small', text: 'Newer recordings',
          on: { click: () => load('after', page.newer) } })]);
        return;
      }
      add(content, [
        h('div', { style: { overflowX: 'auto' } }, h('table', { class: 'data' },
          h('thead', null, h('tr', null, ['Recording', 'Modified', 'Size', 'Ended', 'Actions'].map((t) => h('th', { text: t })))),
          h('tbody', null, page.recordings.map((file) => recordingRow(file, signal))))),
        h('div', { class: 'row' },
          page.newer ? h('button', { class: 'small', text: 'Newer recordings', on: { click: () => load('after', page.newer) } }) : null,
          page.older ? h('button', { class: 'small', text: 'Older recordings', on: { click: () => load('before', page.older) } }) : null),
      ]);
      firstPage = direction !== 'onOrBefore' && !page.newer;
    } catch (err) {
      if (signal.aborted) return;
      clear(content);
      add(content, [h('p', { class: 'notice', role: 'alert', text: err.message })]);
    } finally {
      if (!signal.aborted) refresh.disabled = false;
    }
  }

  load();
  return {
    panel,
    saved() { if (firstPage) load(); },
    destroy() { requests?.abort(); },
  };
}
