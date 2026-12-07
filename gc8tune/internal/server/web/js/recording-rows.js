import * as api from './api.js';
import { h } from './util.js';

const pageSize = 50;

// portsNote is what a line of the file before a row says of the ports of
// a lost link; it is no row of its own.
function portsNote(p) {
  return 'The file says here: the link was lost on ' + p.lostOn + ' and came back on ' + p.backOn + '.';
}

function rowsTable(page) {
  const heading = h('tr', null, ['Row', ...page.headers].map((text) => h('th', { scope: 'col', text })));
  const ports = new Map((page.ports || []).map((p) => [p.row, p]));
  const body = page.rows.flatMap((cells, index) => {
    const number = page.first + index;
    const row = h('tr', null,
      h('th', { scope: 'row', text: number, style: { position: 'static' } }),
      cells.map((text) => h('td', { text })));
    const p = ports.get(number);
    return p ? [h('tr', null, h('td', { colSpan: page.headers.length + 1, class: 'small', text: portsNote(p) })), row] : [row];
  });
  return h('div', { class: 'gridwrap', role: 'region', tabIndex: 0, 'aria-label': 'Scroll recorded rows',
    style: { maxHeight: '24rem', contain: 'inline-size' } },
    h('table', { class: 'data', 'aria-label': 'Recorded CSV rows', style: { whiteSpace: 'pre' } },
      h('thead', null, heading), h('tbody', null, body)));
}

// Only the disclosure button exists until the owner asks to inspect a file.
export function viewRowsButton(name, historySignal) {
  const id = 'saved-rows-' + name;
  const button = h('button', { class: 'small quiet', text: 'View rows', 'aria-expanded': 'false',
    on: { click: () => row ? close() : open() } });
  let row, request;

  function close() {
    request?.abort();
    row?.remove();
    row = null;
    button.textContent = 'View rows';
    button.setAttribute('aria-expanded', 'false');
    button.removeAttribute('aria-controls');
    historySignal.removeEventListener('abort', close);
  }

  function open() {
    if (historySignal.aborted) return;
    let page, start;
    const nav = (text, action) => h('button', { type: 'button', class: 'small', text, on: { click: action } });
    const first = nav('First', () => load(1));
    const prev = nav('Previous', () => load(Math.max(1, page.first - pageSize)));
    const next = nav('Next', () => load(page.first + page.rows.length));
    const last = nav('Last', () => load('last'));
    const retry = nav('Retry', () => load(start));
    const jump = h('input', { type: 'number', min: 1, step: 1, required: true, style: { width: '9em' } });
    const status = h('p', { class: 'small', role: 'status' });
    const table = h('div');
    const controls = h('form', { class: 'row', on: { submit: (event) => {
      event.preventDefault();
      const value = jump.valueAsNumber;
      if (Number.isSafeInteger(value) && value >= 1) {
        load(value);
      } else {
        status.textContent = 'Enter a positive whole row number.';
      }
    } } }, first, prev, next, last,
    h('label', { class: 'row' }, 'Go to row', jump), h('button', { type: 'submit', class: 'small', text: 'Go' }), retry);
    const region = h('section', { id, 'aria-label': 'Saved rows for ' + name, style: { textAlign: 'left' } },
      h('h3', { text: name }), h('p', { class: 'small muted', text: 'Read-only view of the saved CSV.' }),
      controls, status, table);
    row = h('tr', null, h('td', { colSpan: 4 }, region));
    button.closest('tr').after(row);
    button.textContent = 'Hide rows';
    button.setAttribute('aria-expanded', 'true');
    button.setAttribute('aria-controls', id);
    historySignal.addEventListener('abort', close, { once: true });
    load(1);

    async function load(target) {
      request?.abort();
      request = new AbortController();
      const { signal } = request;
      start = target;
      retry.hidden = true;
      prev.disabled = next.disabled = true;
      first.disabled = last.disabled = false;
      table.replaceChildren();
      table.setAttribute('aria-busy', 'true');
      status.textContent = 'Reading recorded rows…';
      try {
        const query = new URLSearchParams({ name, start: String(target) });
        const result = await api.get('/api/live/history/rows?' + query, signal);
        if (signal.aborted) return;
        page = result;
        if (!page.rows.length) {
          status.textContent = target === 1 || target === 'last' ? 'No recorded rows.' : 'No rows at that position. Choose First or Last.';
          return;
        }
        const end = page.first + page.rows.length - 1;
        status.textContent = 'Rows ' + page.first + '–' + end;
        first.disabled = prev.disabled = page.first === 1;
        next.disabled = !page.hasMore;
        last.disabled = !page.hasMore && (page.first === 1 || page.rows.length === pageSize);
        table.replaceChildren(rowsTable(page));
      } catch (err) {
        if (signal.aborted) return;
        status.textContent = err.message;
        retry.hidden = false;
      } finally {
        if (!signal.aborted) table.removeAttribute('aria-busy');
      }
    }
  }
  return button;
}
