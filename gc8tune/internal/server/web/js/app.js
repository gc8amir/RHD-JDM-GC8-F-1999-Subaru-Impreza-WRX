// The application shell: one state object that mirrors the program, a row of
// sections, and the controls that are always in reach (undo, redo, theme).
import * as api from './api.js';
import { h, clear, add, icon, plural } from './util.js';
import start from './views/start.js';
import maps from './views/maps.js';
import logs from './views/logs.js';
import auto from './views/auto.js';
import cruise from './views/cruise.js';
import review from './views/review.js';
import live, { newerWideband } from './views/live.js';

const VIEWS = [start, maps, logs, auto, cruise, review, live];

export const app = {
  state: null,
  view: null,          // the mounted view object
  viewId: '',
  arg: '',
  liveSample: null,    // the latest live reading: { t, v, n, rate, rec }
  // wideband is the latest status of the wideband controller on its own
  // port (see newerWideband in views/live.js); null until one is started.
  wideband: null,
  liveHandlers: new Set(),
  memory: {},          // what each view wants to remember between visits

  // setState takes a fresh state from the program and redraws what depends on it.
  setState(st) {
    if (!st) return;
    const prev = this.state;
    this.state = st;
    if (st.live) this.wideband = newerWideband(this.wideband, st.live.wideband);
    renderTop();
    if (this.view && this.view.update) this.view.update(st, prev);
  },

  async refresh() {
    this.setState(await api.get('/api/state'));
  },

  // run performs an action and reports a failure where the user will see it.
  async run(fn, okMessage) {
    try {
      const out = await fn();
      if (okMessage) this.toast('ok', okMessage);
      return out;
    } catch (e) {
      // The program refused a step because this screen no longer showed
      // what it holds (the draft was changed in another window, or an
      // analysis was run again there). Draw what it holds now, then say so.
      if (e.stale) {
        if (e.state) this.setState(e.state);
        if (this.view && this.view.stale) this.view.stale();
        this.toast('warn', e.message || String(e));
        return undefined;
      }
      this.toast('danger', e.message || String(e));
      return undefined;
    }
  },

  // rev is the revision of the draft this page last drew. It goes with
  // every request that changes the draft, so that the program can refuse a
  // step made from a screen that is out of date.
  rev() { return this.state && this.state.draft ? this.state.draft.rev : null; },

  go(id, arg = '') {
    const target = '#' + id + (arg ? '/' + encodeURIComponent(arg) : '');
    if (window.location.hash === target) route();
    else window.location.hash = target;
  },

  toast(kind, message, action) {
    const box = document.getElementById('toasts');
    const el = h('div', { class: 'toast', role: kind === 'danger' ? 'alert' : 'status' },
      icon(kind === 'ok' ? 'ok' : kind),
      h('div', null, message, action ? h('div', { style: { marginTop: '6px' } }, h('button', { class: 'small', text: action.label, on: { click: () => { action.run(); el.remove(); } } })) : null),
      h('button', { 'aria-label': 'Dismiss', text: '×', on: { click: () => el.remove() } }));
    box.append(el);
    while (box.children.length > 5) box.firstChild.remove();
    setTimeout(() => el.remove(), kind === 'danger' ? 20000 : kind === 'warn' ? 12000 : 6000);
  },

  async undo() {
    const r = await this.run(() => api.post('/api/undo', { rev: this.rev() }));
    if (r) { this.setState(r.state); this.toast('info', `Undone: ${r.group.label}`); }
  },

  async redo() {
    const r = await this.run(() => api.post('/api/redo', { rev: this.rev() }));
    if (r) { this.setState(r.state); this.toast('info', `Redone: ${r.group.label}`); }
  },

  onLive(fn) { this.liveHandlers.add(fn); return () => this.liveHandlers.delete(fn); },
};

// ---- theme ----
const THEMES = ['auto', 'light', 'dark'];
function applyTheme(t) {
  if (t === 'auto') delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = t;
  localStorage.setItem('gc8tune-theme', t);
  window.dispatchEvent(new Event('resize'));
  if (app.view && app.view.retheme) app.view.retheme();
}
function currentTheme() { return localStorage.getItem('gc8tune-theme') || 'auto'; }

// ---- top bar ----
function renderTop() {
  const st = app.state;
  const nav = document.getElementById('nav');
  clear(nav);
  for (const v of VIEWS) {
    let count = null;
    if (st) {
      if (v.id === 'logs' && st.logs.length) count = st.logs.length;
      if (v.id === 'review' && st.draft && st.draft.changes) count = st.draft.changes;
      if (v.id === 'auto') {
        // Suggestions that can still be accepted: not those of a result
        // made before one of its logs was read again.
        const pending = Object.values(st.proposals || {}).reduce((a, p) => a + (p.outdated ? 0 : p.pending), 0);
        if (pending) count = pending;
      }
    }
    nav.append(h('button', { 'aria-current': app.viewId === v.id ? 'page' : null, on: { click: () => app.go(v.id, v.id === 'maps' ? (app.memory.mapId || '') : '') } },
      v.title, count !== null ? h('span', { class: 'count', text: String(count) }) : null));
  }

  const right = document.getElementById('top-right');
  clear(right);
  if (st && st.live && st.live.state !== 'off') {
    const on = st.live.state === 'on';
    right.append(h('button', { class: 'quiet', title: 'Live link to the ECU', on: { click: () => app.go('live') } },
      h('span', { class: 'dot ' + (st.live.recording ? 'rec' : on ? 'on' : 'wait') }), ' ',
      st.live.recording ? 'Recording' : on ? 'Live' : st.live.state === 'connecting' ? 'Connecting' : 'No answer'));
  }
  if (st && st.draft) {
    const d = st.draft;
    add(right, [
      h('button', { class: 'quiet', title: d.canUndo ? `Undo: ${d.undoLabel} (Ctrl+Z)` : 'Nothing to undo', disabled: !d.canUndo, text: 'Undo', on: { click: () => app.undo() } }),
      h('button', { class: 'quiet', title: d.canRedo ? `Redo: ${d.redoLabel} (Ctrl+Y)` : 'Nothing to redo', disabled: !d.canRedo, text: 'Redo', on: { click: () => app.redo() } }),
      h('button', { class: d.changes ? '' : 'quiet', title: 'Review the draft and write it to a new file', on: { click: () => app.go('review') } },
        d.changes ? `Draft: ${plural(d.changes, 'cell')} changed in ${plural(d.maps, 'map')}` : 'Draft: no changes')]);
  }
  const theme = currentTheme();
  right.append(h('button', { class: 'quiet', title: 'Colour theme: follow the system, light or dark', text: 'Theme: ' + theme[0].toUpperCase() + theme.slice(1), on: { click: () => { applyTheme(THEMES[(THEMES.indexOf(currentTheme()) + 1) % THEMES.length]); renderTop(); } } }));

  const banner = document.getElementById('banner');
  clear(banner);
  if (st && st.current && st.current.demo) {
    banner.hidden = false;
    add(banner, [icon('info'), h('span', null, h('b', { text: 'Demonstration data. ' }), 'A made-up tune and simulated drives are loaded so you can try every screen. None of the numbers come from a real ECU, and a draft cannot be written from them.'),
      h('span', { class: 'spacer' }), h('button', { class: 'small', text: 'Open my own tune', on: { click: () => app.go('start') } })]);
  } else {
    banner.hidden = true;
  }
}

// ---- routing ----
function route() {
  const raw = window.location.hash.replace(/^#/, '');
  const slash = raw.indexOf('/');
  let id = slash < 0 ? raw : raw.slice(0, slash);
  let arg = '';
  if (slash >= 0) { try { arg = decodeURIComponent(raw.slice(slash + 1)); } catch (e) { arg = ''; } }
  let def = VIEWS.find((v) => v.id === id);
  if (!def) { def = start; id = 'start'; arg = ''; }
  const main = document.getElementById('main');
  if (app.viewId === id && app.view && app.view.navigate) {
    app.arg = arg;
    app.view.navigate(arg);
    renderTop();
    return;
  }
  if (app.view && app.view.destroy) app.view.destroy();
  clear(main);
  main.scrollTop = 0;
  app.viewId = id;
  app.arg = arg;
  app.view = def.mount(main, app, arg) || {};
  renderTop();
  document.title = `${def.title} · gc8tune`;
}

// ---- live stream ----
function openStream() {
  const es = new EventSource(api.streamURL());
  // The first status a stream brings is what the program holds then: once
  // the stream has been opened again (the program may have been started
  // again meanwhile), the status of the wideband controller in it is taken
  // as it is. After it, an older status of the controller is not taken.
  let opened = true;
  es.addEventListener('open', () => { opened = true; });
  es.addEventListener('status', (e) => {
    let s;
    try { s = JSON.parse(e.data); } catch (err) { return; }
    if (!app.state) return;
    const before = app.state.live;
    if (s.state === 'connecting' || s.state === 'off') app.liveSample = null;
    app.state.live = s;
    app.wideband = opened ? s.wideband || null : newerWideband(app.wideband, s.wideband);
    opened = false;
    if (!before || before.state !== s.state || before.recording !== s.recording) renderTop();
    for (const fn of app.liveHandlers) fn('status', s);
    // A link that was up and ended by itself (its port failed, or a fault)
    // says why on whatever screen is showing. The Live screen has it in
    // the link's card.
    if (before && (before.state === 'on' || before.state === 'silent') && s.state === 'off' && s.error && app.viewId !== 'live') {
      app.toast('danger', s.error, { label: 'Open the Live screen', run: () => app.go('live') });
    }
    // A recording that ended without this page asking for it (the link
    // failed, or was closed from another window) has become a log.
    if (before && before.recording && !s.recording) app.refresh().catch(() => {});
  });
  es.addEventListener('sample', (e) => {
    try { app.liveSample = JSON.parse(e.data); } catch (err) { return; }
    for (const fn of app.liveHandlers) fn('sample', app.liveSample);
  });
  // The status of the wideband controller, sent on every change of its
  // state and at most ten times a second for a new reading.
  es.addEventListener('wideband', (e) => {
    let w;
    try { w = JSON.parse(e.data); } catch (err) { return; }
    if (!app.state) return;
    const before = app.wideband;
    app.wideband = newerWideband(before, w);
    if (app.wideband !== before) for (const fn of app.liveHandlers) fn('wideband', app.wideband);
  });
  // What the folder watcher says. It opened a log by itself, it did not
  // open a new file, the folder cannot be read, or the folder or the switch
  // was changed in another window: this page asked for none of that, so it
  // asks the program for its state and draws it, as it does when a
  // recording ends by itself. The program sends this when something has
  // changed and once when the stream opens; what the page shows already is
  // left as it is.
  es.addEventListener('watch', (e) => {
    let w;
    try { w = JSON.parse(e.data); } catch (err) { return; }
    if (!app.state || JSON.stringify(w) === JSON.stringify(app.state.watch)) return;
    app.refresh().catch(() => {});
    if (app.view && app.view.folderChanged) app.view.folderChanged();
  });
}

// ---- keys ----
function typingTarget(el) {
  if (!el) return false;
  const tag = el.tagName;
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable;
}

window.addEventListener('keydown', (e) => {
  if (!(e.ctrlKey || e.metaKey) || typingTarget(e.target)) return;
  const k = e.key.toLowerCase();
  if (k === 'z' && !e.shiftKey) { e.preventDefault(); if (app.state && app.state.draft && app.state.draft.canUndo) app.undo(); }
  else if (k === 'y' || (k === 'z' && e.shiftKey)) { e.preventDefault(); if (app.state && app.state.draft && app.state.draft.canRedo) app.redo(); }
});

// An address change that arrives while the page is still asking the program
// for its state is left alone: boot() routes to the address that is current
// once the state is there, and no screen can be drawn without it.
window.addEventListener('hashchange', () => { if (app.state) route(); });

// Dropping a file outside a drop zone must not make the browser leave the page.
window.addEventListener('dragover', (e) => e.preventDefault());
window.addEventListener('drop', (e) => e.preventDefault());

async function boot() {
  applyTheme(currentTheme());
  if (!api.token) {
    add(clear(document.getElementById('main')), [h('div', { class: 'empty' },
      h('h2', { text: 'This page was opened without its access key' }),
      h('p', { text: 'Start gc8tune again and use the address it prints, or the browser window it opens. The key in that address keeps other programs and web pages on this computer away from your tune.' }))]);
    return;
  }
  try {
    app.state = await api.get('/api/state');
    app.wideband = (app.state.live && app.state.live.wideband) || null;
  } catch (e) {
    add(clear(document.getElementById('main')), [h('div', { class: 'empty' }, h('h2', { text: 'The program is not answering' }), h('p', { text: e.message }))]);
    return;
  }
  route();
  openStream();
}

boot();
