// List finalized files independently of the analysis logs open in this session.
import * as api from './api.js';
import { add, clear, fmtBytes, h } from './util.js';

export function recordingHistory() {
  const panel = h('section', { class: 'card', 'aria-label': 'Saved recordings' });
  const content = h('div', { 'aria-live': 'polite' });
  const refresh = h('button', { class: 'small quiet', text: 'Refresh', on: { click: () => load() } });
  add(panel, [h('div', { class: 'row' }, h('h2', { text: 'Saved recordings' }), refresh), content]);
  let revision = 0;
  let firstPage = true;

  async function load(direction, name) {
    const current = ++revision;
    firstPage = !direction;
    const query = direction ? '?' + new URLSearchParams({ [direction]: name }).toString() : '';
    refresh.disabled = true;
    clear(content);
    add(content, [h('p', { class: 'small muted', text: 'Loading saved recordings…' })]);
    try {
      const page = await api.get('/api/live/history' + query);
      if (current !== revision) return;
      clear(content);
      if (!page.recordings.length) {
        add(content, [h('p', { class: 'small muted', text: direction ? 'This page has no saved recordings. Refresh to see the latest files.' : 'No recordings have been saved to disk.' })]);
        return;
      }
      add(content, [
        h('div', { style: { overflowX: 'auto' } }, h('table', { class: 'data' },
          h('thead', null, h('tr', null, ['Recording', 'Modified', 'Size', 'Download'].map((t) => h('th', { text: t })))),
          h('tbody', null, page.recordings.map((file) => h('tr', null,
            h('td', { text: file.name }), h('td', { text: new Date(file.modified).toLocaleString() }), h('td', { text: fmtBytes(file.bytes) }),
            h('td', null, h('a', { text: 'Download CSV', href: api.recordingDownloadURL(file.name), download: file.name, 'aria-label': 'Download ' + file.name }))))))),
        h('div', { class: 'row' },
          page.newer ? h('button', { class: 'small', text: 'Newer recordings', on: { click: () => load('after', page.newer) } }) : null,
          page.older ? h('button', { class: 'small', text: 'Older recordings', on: { click: () => load('before', page.older) } }) : null),
      ]);
      firstPage = !page.newer;
    } catch (err) {
      if (current !== revision) return;
      clear(content);
      add(content, [h('p', { class: 'notice', text: err.message })]);
    } finally {
      if (current === revision) refresh.disabled = false;
    }
  }

  load();
  return {
    panel,
    saved() { if (firstPage) load(); },
    destroy() { revision++; },
  };
}
