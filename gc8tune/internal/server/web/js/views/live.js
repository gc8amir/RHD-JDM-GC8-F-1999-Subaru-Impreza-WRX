// Live: read-only link to the ECU through the tuner's Bluetooth serial port.
// Shows live values, records them as a log, and reads trouble codes.
import * as api from '../api.js';
import { h, clear, add, icon, fmtSig, fmtDuration, plural } from '../util.js';
import { sparkline } from '../charts.js';
import { recordingHistory } from '../recording-history.js';

const HISTORY = 240;
const hist = new Map();   // parameter id → recent values; kept while the page is open
let histFor = '';
let collecting = false;

function collect(app) {
  if (collecting) return;
  collecting = true;
  app.onLive((kind, msg) => {
    const st = app.state && app.state.live;
    if (kind === 'status' && (st?.state === 'connecting' || st?.state === 'off')) {
      hist.clear();
      histFor = '';
      return;
    }
    if (kind !== 'sample' || !st || !st.params) return;
    const sig = st.params.map((p) => p.id).join();
    if (sig !== histFor) { hist.clear(); histFor = sig; }
    addSample(hist, st.params, msg, HISTORY);
  });
}

// addSample adds the values of a live reading to the recent values of each
// channel (hist), keeping limit places. A reading marked as following a
// stretch without readings (gap: readings failed before it, or it is the
// first after a lost link came back) gets an empty place before it, so that
// a chart does not join the readings on either side; not where the chart
// has no place yet, or the place before is empty already.
export function addSample(hist, params, msg, limit) {
  params.forEach((p, i) => {
    let a = hist.get(p.id);
    if (!a) { a = []; hist.set(p.id, a); }
    if (msg.gap && a.length && !Number.isNaN(a[a.length - 1])) a.push(NaN);
    const v = msg.v[i];
    a.push(v === null || v === undefined ? NaN : v);
    while (a.length > limit) a.shift();
  });
}

function show(p, v) {
  if (v === null || v === undefined || Number.isNaN(v)) return '–';
  if (p.switch) return v ? 'on' : 'off';
  const a = Math.abs(v);
  if (a >= 1000) return Math.round(v).toLocaleString('en-US');
  if (a >= 100) return v.toFixed(0);
  if (a >= 10) return v.toFixed(1);
  return v.toFixed(2);
}

// ---- the wideband controller on a port of its own (wideband.go) ----

// newerWideband is the later of two statuses of the wideband controller: the
// one with the larger seq, which the program counts up with every change. A
// status of the link worked out before a change of the controller can
// arrive after the controller's own status for that change; the older one
// is not shown. A status that is absent changes nothing.
export function newerWideband(held, got) {
  if (!got || typeof got !== 'object') return held || null;
  if (!held || got.seq > held.seq) return got;
  return held;
}

// portKey is what two names of one serial port have in common, as the
// program compares them (portKey in wideband_port.go): the name without the
// \\.\ that Windows may put in front of it, in capitals.
function portKey(name) {
  return String(name || '').trim().replace(/^\\\\\.\\/, '').toUpperCase();
}

// The states of the controller as the tile names them: the program's own
// names (wideband.go), with a capital letter.
const WB_WORDS = {
  starting: 'Starting',
  reading: 'Reading',
  'no valid line': 'No valid line',
  quiet: 'Quiet',
  lost: 'Lost',
  stopped: 'Stopped',
};
const WB_ICONS = { reading: 'ok', 'no valid line': 'warn', quiet: 'warn', lost: 'warn' };

// wbValue writes a value of the controller as the shortest number that reads
// back as it, with at least as many decimals as the ends of its range have
// in AEM's manual: 0.55 to 2.00 lambda, 8.0 to 20.0 AFR.
function wbValue(v, unit) {
  const least = unit === 'afr' ? 1 : 2;
  const s = String(v);
  const dot = s.indexOf('.');
  return dot >= 0 && s.length - dot - 1 >= least ? s : v.toFixed(least);
}

export default {
  id: 'live',
  title: 'Live',
  mount(host, app) {
    collect(app);
    const mem = app.memory.live || (app.memory.live = { port: '', unverified: false, reconnect: true, params: null, codes: null, find: null });
    if (mem.reconnect === undefined) mem.reconnect = true;
    mem.profile ??= mem.params?.length ? 'selected' : 'standard';
    // The port and the unit chosen for the wideband controller on this page.
    mem.wbPort ??= '';
    mem.wbUnit ??= '';
    const page = h('div', { class: 'page' });
    host.append(page);
    const connectCard = h('div', { class: 'card' });
    const wbCard = h('div', { class: 'card' });
    const wbTileHost = h('div');
    // wbAge is the line of the tile that says how long ago the value was
    // taken; a timer paints it again twice a second, as the age of the last
    // scan is painted.
    let wbAge = null;
    let wbAgeTimer = null;
    // wbBusy is 'start' or 'stop' while that request is under way.
    let wbBusy = '';
    // wbDrawnFor is what the controls of the controller's card were drawn
    // for: a status of the controller that changes none of it only paints
    // the tile.
    let wbDrawnFor = null;
    // wbListedFor is what the tuner's list of ports was last brought up to
    // date with in the status of the controller (listFor; see
    // followController). It is set when the screen is opened.
    let wbListedFor = '';
    const scanAge = h('p', { id: 'live-scan-age', class: 'small' });
    const tilesHost = h('div');
    const recordCard = h('div', { class: 'card' });
    const savedHistory = recordingHistory();
    let lastSaved = app.state.live?.lastRecording?.saved || '';
    const codesCard = h('div', { class: 'card' });
    let ports = [];
    let channelDefinitions = [];
    let namedProfiles = [];
    let profilesError = '';
    const namedValue = (p) => 'named:' + JSON.stringify([p.romId, p.ssmId, p.name]);
    const selectedName = (value) => namedProfiles.find((p) => namedValue(p) === value);
    let tiles = [];
    let tilesFor = '';
    let dead = false;
    let busy = false;
    let finding = false;
    let settingsNote = '';
    // lastNote is the program's word on the port that is chosen, when that
    // port is not where it was (see rememberedPort). It is shown only with
    // the choice it was given for.
    let lastNote = '';
    // portsSeq numbers the lists of ports asked for: only the newest one
    // chooses a port. Choosing a port by hand, "Find the tuner" and Connect
    // count as well, so that a list asked for before them changes nothing.
    let portsSeq = 0;
    let ageTimer = null;

    const st = () => app.state.live || { state: 'off', params: [] };

    function updateSavedHistory() {
      const saved = st().lastRecording?.saved || '';
      if (saved && saved !== lastSaved) savedHistory.saved();
      lastSaved = saved;
    }

    function paintScanAge() {
      const completed = app.liveSample?.completedAtMs;
      let text = 'Waiting for first scan';
      if ((st().state === 'on' || st().state === 'silent') && Number.isFinite(completed)) {
        const seconds = Math.floor(Math.max(0, Date.now() - completed) / 1000);
        text = `Last scan completed ${seconds === 0 ? 'less than 1 s' : fmtDuration(seconds)} ago`;
      }
      if (scanAge.textContent !== text) scanAge.textContent = text;
    }

    // deviceOf is the Bluetooth device the list shows port as the outgoing
    // port of, or ''.
    function deviceOf(port) {
      const p = ports.find((q) => q.name === port);
      return p && p.bluetooth === 'outgoing' && p.device ? p.device : '';
    }

    // loadPorts lists the serial ports and chooses one. A port chosen on
    // this page, other than the simulated car, is asked about by its name
    // and by the Bluetooth device the list showed it as the outgoing port
    // of: Windows may since have given that device another number, or that
    // number to another device (see rememberedPort). The program's answer
    // chooses that port, the device's port under its new number, or none
    // with a note. Where it chooses none, the port and its device are kept
    // as mem.unconfirmed and asked about again by the next list, until a
    // list chooses a port for them, or a port is chosen by hand or by
    // "Find the tuner" (Codex's review of line 23ay). So are the port the
    // ECU last answered on and its device, which the program remembers,
    // where a list chooses no port for them on a page just opened
    // (r.withheld; Codex's review of 20:37 UTC on issue 26), marked as
    // remembered: the next list asks about them by what the program
    // remembers, as this one did. A chosen port that is no longer listed,
    // and of which nothing is said, is chosen afresh, as on a page just
    // opened (own false).
    async function loadPorts(own = true) {
      const seq = ++portsSeq;
      const pick = !own ? null
        : mem.port ? (mem.port !== 'sim' ? { port: mem.port, device: mem.portDevice || '' } : null)
        : mem.unconfirmed && !mem.unconfirmed.remembered ? mem.unconfirmed : null;
      const kept = pick ? pick.port : '';
      const device = pick ? pick.device : '';
      const query = kept ? '?port=' + encodeURIComponent(kept) + (device ? '&device=' + encodeURIComponent(device) : '') : '';
      try {
        const r = await api.get('/api/live/ports' + query);
        if (dead || seq !== portsSeq) return;
        ports = r.ports || [];
        channelDefinitions = r.params || [];
        settingsNote = r.note || '';
        lastNote = '';
        // The wideband controller last started: its port and unit fill in
        // the choice for it where none was made on this page, the port only
        // where this list offers it to the controller. It is not started by
        // itself.
        const wbKept = r.wideband;
        if (wbKept) {
          if (!mem.wbPort && typeof wbKept.port === 'string' && wbChoices().some((p) => p.name === wbKept.port)) mem.wbPort = wbKept.port;
          if (!mem.wbUnit && (wbKept.unit === 'lambda' || wbKept.unit === 'afr')) mem.wbUnit = wbKept.unit;
        }
        if (kept) {
          const real = ports.filter((p) => !p.sim);
          if (r.last && real.some((p) => p.name === r.last)) { mem.port = r.last; lastNote = r.lastNote || ''; mem.unconfirmed = null; }
          else if (r.lastNote) { mem.port = ''; lastNote = r.lastNote; mem.unconfirmed = device ? { port: kept, device } : null; }
          else { mem.port = ''; mem.portDevice = ''; mem.unconfirmed = null; return loadPorts(false); }
        } else if (!mem.port || !ports.some((p) => p.name === mem.port)) {
          // The port the tuner last answered on comes first; it is
          // remembered by the program between runs, and looked for by its
          // Bluetooth device where Windows says which device a port
          // belongs to. When that device has no port listed, the program
          // says so and no port is chosen. Otherwise the one outgoing
          // Bluetooth port comes next, then the one port there is. A port
          // a wideband controller holds, by this list or by the latest
          // status of the controller, does not count: it is never chosen
          // for the tuner.
          const real = ports.filter((p) => !p.sim && !p.wideband && !heldByController(p.name));
          const outgoing = real.filter((p) => p.bluetooth === 'outgoing');
          const w = r.withheld;
          mem.unconfirmed = null;
          if (r.last && real.some((p) => p.name === r.last)) { mem.port = r.last; lastNote = r.lastNote || ''; }
          else if (r.lastNote) {
            mem.port = ''; lastNote = r.lastNote;
            if (w && w.port && w.device) mem.unconfirmed = { port: w.port, device: w.device, remembered: true };
          }
          else if (outgoing.length === 1) mem.port = outgoing[0].name;
          else {
            const sim = ports.find((p) => p.sim);
            mem.port = real.length === 1 ? real[0].name : (real.length || !sim ? '' : sim.name);
          }
        }
        mem.portDevice = deviceOf(mem.port);
      } catch (e) {
        if (dead || seq !== portsSeq) return;
        app.toast('danger', e.message);
      }
      drawConnect();
      drawWideband();
    }

    // choosePort is a port chosen by hand. The Bluetooth device the list
    // shows it as the outgoing port of goes with it. Where the list cannot
    // say what the port is (Windows could not be asked, or its records
    // could not be read) and it is the port kept as mem.unconfirmed, the
    // device kept with it goes with it, for the program to check when the
    // port is opened. Any choice by hand ends mem.unconfirmed.
    function choosePort(port) {
      portsSeq++;
      const p = ports.find((q) => q.name === port);
      const carried = mem.unconfirmed && mem.unconfirmed.port === port && p && !p.sim && !p.known ? mem.unconfirmed.device : '';
      mem.port = port;
      mem.portDevice = deviceOf(port) || carried;
      mem.unconfirmed = null;
      lastNote = '';
      drawConnect();
    }

    async function loadNamedProfiles() {
      try {
        const r = await api.get('/api/live/profiles');
        if (dead) return;
        namedProfiles = r.profiles;
        profilesError = '';
      } catch (e) {
        if (dead) return;
        profilesError = e.message;
      }
      if (st().state === 'off') drawConnect();
    }

    async function removeNamedProfile(p) {
      if (!window.confirm(`Remove logging profile "${p.name}" for ROM ${p.romId}, SSM ${p.ssmId}?`)) return;
      const r = await app.run(() => api.post('/api/live/profiles', { ...p, remove: true }));
      if (dead) return;
      if (!r) { await loadNamedProfiles(); return; }
      namedProfiles = r.profiles;
      mem.profile = 'standard';
      drawConnect();
    }

    // connect starts the link. The profile 'standard' reads what was chosen
    // for this ECU last time, or the standard set; with forget it asks for
    // the standard set and forgets that choice. 'selected' reads the values
    // ticked on this page, 'all-supported' every standard value the ECU
    // advertises. With record, a recording starts with the first complete
    // reading.
    async function connect(profile = mem.profile, { forget = false, record: recordOnConnect = false } = {}) {
      const current = st();
      const port = current.state === 'on' || current.state === 'silent' ? current.port : mem.port;
      if (!port) { app.toast('info', 'Choose a port first.'); return; }
      lastNote = '';
      portsSeq++;
      // The Bluetooth device the list showed the port as the outgoing port
      // of goes with it: where Windows says otherwise of the port when it
      // is to be opened, nothing is opened.
      const device = port === mem.port ? mem.portDevice || '' : '';
      const named = selectedName(profile);
      if (profile.startsWith('named:') && !named) { app.toast('danger', 'This named logging profile is unavailable. Choose a profile again.'); return; }
      const params = profile === 'selected' ? mem.params || [] : [];
      // Another tab may have enabled an unconfirmed channel that is still checked here.
      // Keep it only when this tab explicitly applies the checked manual selection.
      const retainUnconfirmed = (current.params || []).some((p) => p.unverified && params.includes(p.id));
      const request = named
        ? { port, namedProfile: { name: named.name, romId: named.romId, ssmId: named.ssmId, expectedParams: named.params }, unverified: !!mem.unverified, reconnect: mem.reconnect }
        : profile === 'all-supported'
        ? { port, profile, reconnect: mem.reconnect }
        : { port, params, unverified: mem.unverified || retainUnconfirmed, reconnect: mem.reconnect, standard: !!forget };
      if (device) request.device = device;
      if (recordOnConnect) request.recordOnConnect = true;
      if (mem.continuous) request.continuous = true;
      busy = true;
      drawConnect();
      const s = await app.run(() => api.post('/api/live/connect', request));
      busy = false;
      if (s) { mem.port = port; mem.profile = profile; app.state.live = s; }
      else if (named) { mem.unverified = false; await loadNamedProfiles(); }
      drawAll();
    }

    async function disconnect() {
      // Finish an active recording before releasing the connection.
      if (st().recording) await record(false);
      const s = await app.run(() => api.post('/api/live/disconnect'));
      if (s) app.state.live = s;
      drawAll();
    }

    async function record(on) {
      const r = await app.run(() => api.post('/api/live/record', { on }));
      if (!r) {
        // The request was refused or failed, and the message says why. What
        // the link is doing now is asked for, not assumed: a recording may
        // have been started or stopped in another window, or have ended
        // with the request that failed.
        await app.refresh().catch(() => {});
        if (!dead) drawAll();
        return;
      }
      if (on) { app.state.live = r.live; drawRecord(); return; }
      app.setState(r.state);
      updateSavedHistory();
      if (r.saved && !r.log) {
        app.toast('info', r.note || 'Recording saved. Download the CSV from Saved recordings.');
      } else if (!r.log) {
        app.toast('info', r.note || 'The recording was not kept.');
      } else {
        const size = `${r.log.samples.toLocaleString('en-US')} samples, ${fmtDuration(r.log.duration)}`;
        const open = { label: 'Open the log', run: () => app.go('logs', String(r.log.id)) };
        if (r.saved) app.toast('ok', `Recording saved: ${size}. File: ${r.saved}`, open);
        else app.toast(st().sim ? 'info' : 'danger', `Recording opened as a log: ${size}. ${r.note || 'It was not saved to a file.'}`, open);
      }
      drawRecord();
    }

    // What became of the recording that ended last. It is shown here, not
    // only in the message after "Stop", because a recording can also end
    // with the link: a fault on it, or "Disconnect" from another window.
    function lastRecording(s) {
      const r = s.lastRecording;
      if (!r || s.recording) return null;
      const size = `${(r.samples || 0).toLocaleString('en-US')} readings`;
      let kind = 'ok';
      let text;
      if (r.saved) {
        kind = r.note ? 'info' : 'ok';
        text = `The last recording (${size}) was saved to ${r.saved}. ${r.note || ''}`;
      }
      else if (!r.name) { kind = 'info'; text = `The last recording (${size}) was not kept. ${r.note || ''}`; }
      else if (r.sim) { kind = 'info'; text = `The last recording (${size}) is open under Logs as ${r.name}. ${r.note || ''}`; }
      else { kind = 'danger'; text = `The last recording (${size}) is open under Logs as ${r.name}, but no file holds it. ${r.note || ''}`; }
      return h('div', { class: 'notice ' + kind, style: { marginTop: '10px' } }, icon(kind), h('div', { text: text.trim() }));
    }

    // findTuner asks every serial port to identify the ECU and chooses the
    // one that answers.
    async function findTuner() {
      finding = true;
      portsSeq++;
      mem.find = null;
      drawConnect();
      drawWideband();
      const r = await app.run(() => api.post('/api/live/find'));
      finding = false;
      if (dead) return;
      if (r) {
        mem.find = r;
        if (r.found) { mem.port = r.found; mem.portDevice = r.foundDevice || ''; mem.unconfirmed = null; }
      }
      await loadPorts();
    }

    // portLabel names a port in the list: its name, the description Windows
    // gives it, and which of the two ports of a Bluetooth serial device it
    // is, where Windows' device records say so.
    function portLabel(p) {
      if (p.sim) return 'Simulated car (no hardware needed)';
      const side = { outgoing: ' (Bluetooth outgoing port)', incoming: ' (Bluetooth incoming port)' }[p.bluetooth] || '';
      return p.name + (p.detail ? ' — ' + p.detail : '') + side;
    }

    // wbNow is the latest status of the wideband controller the page has
    // (app.js keeps it with newerWideband); null before one was started.
    const wbNow = () => app.wideband || null;
    const wbStarted = (w) => !!w && w.state !== 'stopped';
    // heldByController says whether port is the one a wideband controller
    // that is started holds, by the latest status of the controller.
    function heldByController(port) {
      const w = wbNow();
      return wbStarted(w) && !!port && portKey(port) === portKey(w.port);
    }
    // linkUp says whether the link to the ECU holds its port or wants it:
    // connecting, up or being brought back.
    const linkUp = (s) => ['connecting', 'on', 'silent', 'reconnecting'].includes(s.state);
    // linkPortKey is the port of the link to the ECU while that link holds
    // it or wants it; '' otherwise. The controller is not started there.
    const linkPortKey = (s) => (linkUp(s) ? portKey(s.port) : '');
    // wbChoices is what the controller is offered: every port listed but
    // the simulated car and the port of the link to the ECU while that
    // link holds or wants it.
    const wbChoices = () => {
      const link = linkPortKey(st());
      return ports.filter((p) => !p.sim && portKey(p.name) !== link);
    };

    function findResult() {
      const r = mem.find;
      if (finding) {
        return h('div', { class: 'notice info', style: { marginTop: '10px' } }, icon('info'),
          h('div', { text: 'Asking every serial port the wideband controller does not hold to identify the ECU, all at the same time. A Bluetooth port whose device is out of reach can take up to 20 s to answer.' }));
      }
      // The result says which port it chose, and the Bluetooth device the
      // ECU answered through there: it is shown while that port is the one
      // chosen, with that device (Codex's review of line 23ay).
      if (!r || (r.found && (r.found !== mem.port || (r.foundDevice || '') !== (mem.portDevice || '')))) return null;
      const kind = r.found ? 'ok' : 'warn';
      return h('div', { class: 'notice ' + kind, style: { marginTop: '10px' } }, icon(kind), h('div', null,
        h('div', { text: r.note }),
        r.results && r.results.length ? h('ul', { class: 'small', style: { margin: '6px 0 0' } }, r.results.map((x) => h('li', null,
          h('b', { text: x.port }), ': ', x.answered ? `the ECU answered (firmware id ${x.romId})${x.note ? '; ' + x.note : ''}` : x.note))) : null));
    }

    function retryText(s) {
      const r = s.retry;
      if (!r) return '';
      const at = (ms) => new Date(ms).toLocaleTimeString();
      let t = `${plural(r.tries || 0, 'attempt')} so far. `;
      if (r.noMore) {
        t += `No further attempt begins: trying stops at ${at(r.until)}.`;
      } else {
        t += r.nextAt ? `The next one at ${at(r.nextAt)}. ` : 'Trying now. ';
        t += `It keeps trying until ${at(r.until)}.`;
      }
      if (r.last) t += ` The last attempt: ${r.last}`;
      return t;
    }

    async function readCodes() {
      const r = await app.run(() => api.get('/api/live/codes'));
      if (r) { mem.codes = r; drawCodes(); }
    }

    function drawConnect() {
      const s = st();
      const on = s.state === 'on' || s.state === 'silent';
      // up is any state in which the link holds or wants its port.
      const up = on || s.state === 'connecting' || s.state === 'reconnecting';
      paintScanAge();
      if (on && ageTimer === null && !dead) ageTimer = setInterval(paintScanAge, 500);
      if (!on && ageTimer !== null) { clearInterval(ageTimer); ageTimer = null; }
      clear(connectCard);
      // The port a wideband controller that is started holds is not the
      // tuner's: where it is the port chosen, no port is shown as chosen,
      // and Connect cannot be chosen.
      const controller = wbStarted(wbNow()) ? wbNow().port : '';
      const heldChoice = !up && heldByController(mem.port);
      const displayPort = up ? s.port : heldChoice ? '' : mem.port;
      const named = selectedName(mem.profile);
      const isNamed = mem.profile.startsWith('named:');
      const selectedSim = ports.some((p) => p.name === displayPort && p.sim);
      const namedBlocked = isNamed && (!named || selectedSim);
      const ownTune = app.state.current && !app.state.current.demo;
      const simBlocked = ownTune && ports.some((p) => p.name === displayPort && p.sim);
      const select = h('select', { 'aria-label': 'Serial port', disabled: up || finding, on: { change: (e) => choosePort(e.target.value) } },
        h('option', { value: '', text: 'Choose a port…', selected: !displayPort }),
        ports.map((p) => {
          const held = !p.sim && heldByController(p.name);
          return h('option', { value: p.name, text: portLabel(p) + (held ? ' (port of the wideband controller)' : ''),
            title: held ? 'The wideband controller is started on this port, so it is not chosen for the tuner.' : p.device ? 'Bluetooth device ' + p.device : null,
            disabled: held, selected: p.name === displayPort && !held });
        }));
      const dot = h('span', { class: 'dot ' + (s.state === 'on' ? 'on' : s.state === 'off' ? '' : 'wait') });
      const label = { off: 'Not connected', connecting: 'Connecting…', on: 'Connected', silent: 'Connected, but the ECU is not answering', reconnecting: 'Link lost, reconnecting by itself…' }[s.state] || s.state;
      add(connectCard, [
        h('div', { class: 'row' }, h('h2', { text: 'Live link to the ECU' }), h('span', { class: 'status' }, dot, label), s.sim && on ? h('span', { class: 'chip', text: 'simulated car: made-up values' }) : null),
        h('div', { class: 'row', style: { marginTop: '10px' } }, select,
          !up ? h('label', null, 'Channels ',
            h('select', { 'aria-label': 'Logging profile', disabled: finding, on: { change: (e) => { mem.profile = e.target.value; if (mem.profile.startsWith('named:')) mem.unverified = false; drawConnect(); } } },
              h('option', { value: 'standard', selected: mem.profile === 'standard', text: 'Standard set, or the values kept for this ECU' }),
              h('option', { value: 'all-supported', selected: mem.profile === 'all-supported', text: 'All ECU-advertised standard channels' }),
              mem.params?.length ? h('option', { value: 'selected', selected: mem.profile === 'selected', text: 'My selected channels' }) : null,
              isNamed && !named ? h('option', { value: mem.profile, selected: true, disabled: true, text: 'Saved profile unavailable — choose another profile' }) : null,
              namedProfiles.map((p) => h('option', { value: namedValue(p), selected: mem.profile === namedValue(p),
                text: `${p.name} (ROM ${p.romId}, SSM ${p.ssmId})` })))) : null,
          h('button', { class: 'quiet small', text: 'Look again', disabled: up || finding, title: 'List the serial ports again', on: { click: () => loadPorts() } }),
          h('button', { class: 'quiet small', text: finding ? 'Looking…' : 'Find the tuner', disabled: up || finding,
            title: 'Ask every serial port the wideband controller does not hold to identify the ECU, and choose the one that answers. Nothing else is sent.' + (controller ? ` ${controller}, the port of the wideband controller, is skipped: it is not opened.` : ''),
            on: { click: findTuner } }),
          up ? h('button', { text: s.state === 'reconnecting' ? 'Disconnect (stop trying)' : 'Disconnect', on: { click: disconnect } }) : [
            h('button', { disabled: busy || finding || !displayPort || namedBlocked, text: 'Connect', title: 'Monitor without starting a recording.', on: { click: () => connect() } }),
            h('button', { class: 'primary', disabled: busy || finding || !displayPort || simBlocked || namedBlocked, text: 'Connect and record',
              title: simBlocked ? 'Simulated recordings are disabled while your own tune is open.' : 'Start recording the selected channels as soon as the ECU is identified.',
              on: { click: () => connect(mem.profile, { record: true }) } })]),
        h('div', { class: 'row', style: { marginTop: '6px' } },
          h('label', { class: 'check small', title: 'If the Bluetooth link drops, the program keeps trying for up to 5 minutes, waiting longer between attempts, and goes on with a recording that was running, with a gap where there are no readings. It tries only the port Windows lists for the same Bluetooth device: the same port, or the one port of that device under another number. Where that port cannot be told for sure, the link ends and the recording is saved. After the tuner has lost power, Windows can take about 20 s before it lets it connect again.' },
            h('input', { type: 'checkbox', checked: mem.reconnect, disabled: up, on: { change: (e) => { mem.reconnect = e.target.checked; } } }), 'Reconnect by itself if the link drops'),
          h('label', { class: 'check small', title: 'A few values are read from addresses taken from open-source definitions for related ECUs that could not be confirmed for this one. They may show nonsense.' },
            h('input', { type: 'checkbox', checked: mem.unverified, disabled: up, on: { change: (e) => { mem.unverified = e.target.checked; } } }), 'Offer unconfirmed values too'),
          h('label', { class: 'check small', title: 'The ECU is asked once and then keeps answering by itself, which can give more readings a second. Only for a set of values that fits one request, only on the port named with -continuous-port when the program was started, and with the car parked.' },
            h('input', { type: 'checkbox', checked: !!mem.continuous, disabled: up, on: { change: (e) => { mem.continuous = e.target.checked; drawConnect(); } } }), 'Try continuous reads (parked)')),
        !up && named ? h('button', { class: 'quiet small', text: 'Remove named profile', on: { click: () => removeNamedProfile(named) } }) : null,
        !up && named ? h('p', { class: 'small', role: 'status', text: 'Requested channels: ' + named.params.map((id) => {
          const p = channelDefinitions.find((item) => item.id === id);
          return p ? p.name + (p.units ? ' (' + p.units + ')' : '') + (p.unverified ? ' [unconfirmed]' : '') : id;
        }).join(', ') + (selectedSim ? '. Choose the hardware port for this ECU.' : '.') }) : null,
        profilesError ? h('p', { class: 'notice', role: 'alert', text: 'Named logging profiles: ' + profilesError }) : null,
        !up && mem.continuous ? h('p', { class: 'small muted',
          text: 'The simulated car supports this test. For a parked physical check, start gc8tune with -continuous-port followed by the exact port name. Choose channels that fit in one request.' }) : null,
        (up ? s.profile : mem.profile) === 'all-supported' ? h('p', { class: 'small muted',
          text: 'Includes every standard channel this app defines and the ECU advertised when the link started. Tuning analyses still require verified measurements.' }) : null,
        !up && lastNote && !heldChoice ? h('div', { class: 'notice', role: 'status', style: { marginTop: '10px' } }, icon('info'), h('div', { text: lastNote })) : null,
        heldChoice ? h('div', { class: 'notice', role: 'status', style: { marginTop: '10px' } }, icon('info'),
          h('div', { text: `${mem.port} is the port of the wideband controller, which is started on it, so it is not chosen for the tuner.` })) : null,
        settingsNote ? h('div', { class: 'notice', style: { marginTop: '10px' } }, icon('warn'), h('div', { text: settingsNote })) : null,
        up ? null : findResult(),
        s.error ? h('div', { class: 'notice', style: { marginTop: '10px' } }, icon('warn'), h('div', null, h('div', { text: s.error }), s.state === 'reconnecting' ? h('div', { class: 'small', style: { marginTop: '4px' }, text: retryText(s) }) : null)) : null,
        on && s.profileNote ? h('div', { class: 'notice info', style: { marginTop: '10px' } }, icon('info'), h('div', { text: s.profileNote })) : null,
        s.omitted?.length ? h('div', { class: 'notice', role: 'status' }, icon('warn'), h('div', null,
          h('strong', { text: 'Requested channels omitted' }),
          h('ul', null, s.omitted.map((p) => h('li', { text: p.name + ' — ' + p.reason }))),
          !up ? h('button', { class: 'quiet small', disabled: busy || finding || !displayPort,
            text: 'Connect using standard channels', on: { click: () => { mem.params = null; connect('standard', { forget: true }); } } }) : null)) : null,
        lastRecording(s),
        on ? h('dl', { class: 'kv small' },
          h('dt', { text: 'ECU firmware id' }), h('dd', null, h('code', { text: s.romId || '–' }), ' ', s.romCheck === 'match' ? h('span', { class: 'status' }, icon('ok'), s.romNote) : s.romCheck === 'mismatch' ? h('span', { class: 'status' }, icon('danger'), s.romNote) : h('span', { class: 'muted', text: s.romNote || '' })),
          h('dt', { text: 'Reading' }), h('dd', { id: 'live-rate', text: rateText(s) }),
          s.lineLimit ? [h('dt', { text: 'Line limit' }), h('dd', { id: 'live-limit', text: limitText(s.lineLimit) })] : null,
          s.restored ? [h('dt', { text: 'Link lost and back' }), h('dd', { text: `${plural(s.restored, 'time')} since Connect` })] : null) : null,
        on || s.state === 'connecting' ? scanAge : null,
        on && s.acquisitionMode ? h('p', { class: 'small', text: ({ polling: 'Polling.', qualifying: 'Qualifying continuous reads.', continuous: 'Continuous reads.' }[s.acquisitionMode] || '') + (s.acquisitionNote ? ' ' + s.acquisitionNote : '') }) : null,
        on ? chooser(s) : null,
        h('details', { class: 'acc', open: !on, style: { marginTop: '10px' } },
          h('summary', null, h('b', { text: 'Connecting through the projectLAMBDA Bluetooth tuner' })),
          h('ol', { class: 'steps small' },
            h('li', { text: 'Plug the tuner into the car\'s diagnostic connector, switch the ignition on, and pair the tuner in the Windows Bluetooth settings.' }),
            h('li', { text: 'Windows creates two COM ports for it. Use the one listed as "Outgoing" (Bluetooth settings → More Bluetooth settings → COM Ports), or press "Find the tuner": it asks every port the wideband controller does not hold to identify the ECU and chooses the one that answers. The port that answered is remembered for next time.' }),
            h('li', { text: 'Close projectLAMBDA first. Only one program can hold the port at a time; flashing and live tuning stay in projectLAMBDA.' }),
            h('li', { text: 'Choose the port above and connect.' })),
          h('p', { class: 'small muted', text: 'This program only reads. It sends two kinds of request to the ECU: "identify yourself" and "read these memory addresses", at 4800 baud, in the diagnostic protocol the vendor says its tuner passes through. It has no code that writes to the ECU, clears codes or flashes. With "Try continuous reads" on, the read request asks the ECU to repeat its answer, and a serial break, a signal on the line that carries no data, ends that. The link has been tested against a simulated ECU; with the real tuner it is untested until you try it.' }),
          h('p', { class: 'small muted', text: 'The reading rate depends on the values you choose. The line to the ECU runs at 4800 baud, about 480 bytes a second, shared by the requests and the answers. After connecting, "Line limit" above shows the most it allows for the values being read, "Choose what to read" shows it for the values you tick, and "Reading" shows the measured rate.' }),
          h('p', { class: 'small muted', text: 'The diagnostic knock signal and front A/F reading are displayed for inspection. Their interpretation on this ECU is unverified, so recordings cannot supply feedback knock retard or calibrated wideband lambda. A vendor log can supply identified feedback retard and a separately verified controller can supply measured lambda.' }))]);
    }

    function rateText(s, sample) {
      const ms = sample?.lastPollMs ?? s.lastPollMs;
      const receivingFrames = s.acquisitionMode === 'continuous' || s.acquisitionMode === 'qualifying';
      const elapsed = ms > 0 ? ` · ${receivingFrames ? 'host read' : 'last scan'} ${Math.round(ms)} ms` : '';
      const requests = s.acquisitionMode === 'continuous' ? ' · streamed frames' : s.acquisitionMode === 'qualifying' ? ' · qualification frames' : s.requestsPerPoll ? ` · ${plural(s.requestsPerPoll, 'request')} per scan` : '';
      return `${plural((s.params || []).length, 'value')} at ${fmtSig(sample?.rate ?? s.rate ?? 0, 2)} scans/s${requests}${elapsed} · ${(sample?.n ?? s.polls ?? 0).toLocaleString('en-US')} scans, ${plural(s.errors || 0, 'missed scan')}`;
    }

    // limitText says what the 4800-baud line allows for a set of values. The
    // program works it out from the bytes a reading puts on the line
    // (ssm.Plan.MostPerSecond); it is not measured.
    function limitText(l) {
      const continuous = l.mostContinuous > 0 ? `, or ${l.mostContinuous.toFixed(1)} with continuous reads` : '; continuous reads need values that fit one request';
      return `${plural(l.values, 'value')}, ${plural(l.bytes, 'byte')} a scan in ${plural(l.requests, 'request')}. The 4800-baud line allows at most ${l.mostPolled.toFixed(1)} scans/s asked one by one${continuous}. Worked out from the bytes on the line, not measured: the ECU, the tuner and the computer take time too.`;
    }

    function chooser(s) {
      const reading = new Set((s.params || []).map((p) => p.id));
      // A link that reads every value the ECU offered when it started does
      // not read what the ECU offers only since it came back (s.notRead):
      // then "Read all" connects again to read it.
      const readsAll = s.profile === 'all-supported' && !(s.notRead || []).length;
      const chosen = new Set(reading);
      const avail = (s.available || []).filter((p) => mem.unverified || !p.unverified || reading.has(p.id));
      // The line limit of the values ticked, asked for as the ticks change;
      // only the answer to the latest change is shown.
      const limitLine = h('p', { class: 'small muted', id: 'live-limit-ticked', role: 'status', style: { marginTop: '8px' }, text: s.lineLimit ? 'Ticked: ' + limitText(s.lineLimit) : '' });
      let limitAsk = 0;
      const showLimit = async () => {
        const ask = ++limitAsk;
        if (!chosen.size) { limitLine.textContent = 'Ticked: nothing.'; return; }
        try {
          const l = await api.get('/api/live/limit?ids=' + encodeURIComponent([...chosen].join(',')));
          if (ask === limitAsk) limitLine.textContent = 'Ticked: ' + limitText(l);
        } catch (e) {
          if (ask === limitAsk) limitLine.textContent = '';
        }
      };
      const name = h('input', { type: 'text', maxlength: 64, 'aria-label': 'Profile name', placeholder: 'Profile name' });
      async function saveProfile() {
        if (!name.value.trim() || !chosen.size) { app.toast('info', 'Enter a profile name and tick at least one channel.'); return; }
        const r = await app.run(() => api.post('/api/live/profiles', {
          name: name.value.trim(), romId: s.romId, ssmId: s.ssmId, params: [...chosen],
        }));
        if (r && !dead) {
          namedProfiles = r.profiles;
          profilesError = '';
          name.value = '';
          app.toast('ok', 'Logging profile saved. Choose it under Channels after disconnecting.');
        }
      }
      return h('details', { class: 'acc', style: { marginTop: '10px' } },
        h('summary', null, h('b', { text: 'Choose what to read' }), h('span', { class: 'muted small', text: `${reading.size} of ${avail.length} shown. More channels can lower the reading rate.${s.sim ? '' : ' The choice is remembered for this ECU (by its firmware id).'}` })),
        h('div', { class: 'opts' }, avail.map((p) => h('label', { class: 'check small' },
          h('input', { type: 'checkbox', checked: reading.has(p.id), on: { change: (e) => { if (e.target.checked) chosen.add(p.id); else chosen.delete(p.id); showLimit(); } } }),
          h('span', null, p.name, p.units ? h('span', { class: 'muted', text: ' ' + p.units }) : null, p.unverified ? h('span', { class: 'muted', text: ' (unconfirmed)' }) : null)))),
        !s.sim ? h('div', { class: 'row', style: { marginTop: '8px' } }, name,
          h('button', { class: 'quiet', text: 'Save ticked channels as profile', on: { click: saveProfile } })) : null,
        limitLine,
        h('div', { class: 'row', style: { marginTop: '8px' } },
          h('button', { text: 'Read these', on: { click: () => { if (!chosen.size) { app.toast('info', 'Tick at least one value.'); return; } mem.params = [...chosen]; connect('selected'); } } }),
          h('button', { class: 'quiet', disabled: busy || readsAll,
            text: readsAll ? 'Reading all ECU-advertised standard channels' :
              s.recording ? 'End recording and read all ECU-advertised standard channels' : 'Read all ECU-advertised standard channels',
            on: { click: () => connect('all-supported') } }),
          h('button', { class: 'quiet', text: 'Back to the standard set', on: { click: () => { mem.params = null; connect('standard', { forget: true }); } } })));
    }

    function drawTiles() {
      const s = st();
      const on = s.state === 'on' || s.state === 'silent';
      const sig = on ? (s.params || []).map((p) => p.id).join() : '';
      if (sig === tilesFor && tiles.length) return;
      tilesFor = sig;
      clear(tilesHost);
      tiles = [];
      if (!on) return;
      const grid = h('div', { class: 'tiles' });
      for (const p of s.params) {
        const val = h('span', { text: '–' });
        const canvas = p.switch ? null : h('canvas', { 'aria-hidden': 'true' });
        grid.append(h('div', { class: 'tile' }, h('div', { class: 'lab', text: p.name + (p.unverified ? ' (unconfirmed)' : '') }),
          h('div', { class: 'val num' }, val, p.units && !p.switch ? h('span', { class: 'u', text: p.units }) : null), canvas));
        tiles.push({ p, val, canvas });
      }
      tilesHost.append(grid);
      paintTiles();
    }

    function paintTiles() {
      paintScanAge();
      const sample = app.liveSample;
      const s = st();
      if (!sample || !tiles.length || !s.params) return;
      tiles.forEach((t, i) => {
        t.val.textContent = show(t.p, sample.v[i]);
        if (t.canvas) sparkline(t.canvas, hist.get(t.p.id) || []);
      });
      const rate = document.getElementById('live-rate');
      if (rate) rate.textContent = rateText(s, sample);
      const rec = document.getElementById('live-rec');
      if (rec && sample.rec) rec.textContent = `${sample.rec.toLocaleString('en-US')} samples`;
    }

    function drawRecord() {
      const s = st();
      const on = s.state === 'on' || s.state === 'silent';
      // A recording goes on while a lost link is brought back, and can be
      // stopped then; a new one starts only on a link that is up.
      const holding = s.state === 'reconnecting' && s.recording;
      clear(recordCard);
      recordCard.hidden = !on && !holding;
      if (!on && !holding) return;
      // The simulated car gives made-up values. A recording of it belongs to
      // the demonstration and is not made next to a tune of the owner's.
      const cur = app.state.current;
      const ownTune = !!cur && !cur.demo;
      const blocked = (s.sim && ownTune && !s.recording) || !on;
      const about = !s.sim
        ? 'Find the complete CSV under Saved recordings. Open the tune currently in the car before recording for analysis.'
        : (ownTune
          ? 'The simulated car is not recorded while a tune of your own is open: its values are made up, and a recording would sit among your logs like a drive that happened. To try recording, choose "Try it with demonstration data" on the start page.'
          : 'A recording of the simulated car is demonstration data: it is opened under Logs, it is not saved to a file, and it is closed when you open a tune of your own.');
      add(recordCard, [
        h('div', { class: 'row' }, h('h3', { text: 'Record a log' }),
          s.recording ? [h('span', { class: 'status' }, h('span', { class: 'dot rec' }), 'Recording'), h('span', { id: 'live-rec', class: 'num', text: `${(s.recSamples || 0).toLocaleString('en-US')} samples` })] : null,
          h('span', { class: 'spacer' }),
          s.recording ? h('button', { class: 'primary', text: 'Stop recording', on: { click: () => record(false) } }) : h('button', { text: 'Start recording', disabled: blocked, on: { click: () => record(true) } })),
        s.recError ? h('div', { class: 'notice danger', text: s.recError }) : null,
        h('p', { class: 'small muted', text: about })]);
    }

    function drawCodes() {
      const s = st();
      const on = s.state === 'on' || s.state === 'silent';
      clear(codesCard);
      codesCard.hidden = !on;
      if (!on) return;
      const r = mem.codes;
      add(codesCard, [
        h('div', { class: 'row' }, h('h3', { text: 'Trouble codes' }), h('span', { class: 'spacer' }), h('button', { text: r ? 'Read again' : 'Read the trouble codes', disabled: !s.codeFormat, on: { click: readCodes } })),
        !s.codeFormat ? h('div', { class: 'notice' }, icon('warn'), h('div', { text: 'This ECU does not say it uses the two-digit Subaru code layout this program can decode, so the codes are not read. Use projectLAMBDA for them.' })) : null,
        r ? (r.codes.length ? h('table', { class: 'data left' },
          h('thead', null, h('tr', null, h('th', { text: 'Code' }), h('th', { text: 'Meaning' }), h('th', { text: 'Present now' }), h('th', { text: 'Stored' }))),
          h('tbody', null, r.codes.map((c) => h('tr', null, h('td', { style: { fontWeight: 600 }, text: c.code }), h('td', { text: c.text || 'not described in this program' }),
            h('td', null, c.current ? h('span', { class: 'status' }, icon('warn'), 'yes') : 'no'), h('td', { text: c.stored ? 'yes' : 'no' }))))) : h('div', { class: 'status' }, icon('ok'), 'No trouble codes, present or stored.')) : null,
        r ? h('div', { class: 'small muted', style: { marginTop: '6px' }, text: `Read at ${new Date(r.read).toLocaleTimeString()}.` }) : null,
        h('p', { class: 'small muted', style: { marginTop: '6px' }, text: 'The meanings are this program\'s own wording for the usual two-digit Subaru codes of this generation and may not match the vendor\'s list word for word; check anything unexpected in projectLAMBDA. Clearing codes resets what the ECU has learned and is a write, so it stays in projectLAMBDA.' })]);
    }

    // ---- the wideband controller on a port of its own ----

    // controlsFor is what the controls of the controller's card, and the
    // tuner's list of ports as the page draws it, depend on in its status:
    // whether it is started, and on which port and unit; once it is
    // stopped, whether it still holds its port (closing).
    const controlsFor = (w) => (wbStarted(w) ? JSON.stringify([w.port, w.unit]) : w && w.closing ? 'closing' : '');
    // listFor is what the ports the program lists for the tuner, and the
    // note it gives on them, depend on in the status of the controller:
    // whether it is started, stopped and still holding its port (closing),
    // or stopped and no longer holding it, and on which port; '' while
    // the page has no status of a controller.
    const listFor = (w) => (w ? (wbStarted(w) ? 'started ' : w.closing ? 'closing ' : 'stopped ') + portKey(w.port) : '');

    // drawWideband draws the card of the wideband controller: the choice of
    // its port and of the unit it is set to send, Start and Stop, and the
    // tile with its reading.
    function drawWideband() {
      const w = wbNow();
      const started = wbStarted(w);
      wbDrawnFor = controlsFor(w);
      clear(wbCard);
      const choices = wbChoices();
      const port = started ? w.port : choices.some((p) => p.name === mem.wbPort) ? mem.wbPort : '';
      const unit = started ? w.unit : mem.wbUnit;
      const unitSet = unit === 'lambda' || unit === 'afr';
      // The port of a controller that is started stays in the list, also
      // while the list of ports does not have it.
      const listed = started && !choices.some((p) => p.name === port) ? [{ name: port }, ...choices] : choices;
      const portSelect = h('select', { 'aria-label': 'Port of the wideband controller', disabled: started || !!wbBusy,
        on: { change: (e) => { mem.wbPort = e.target.value; drawWideband(); } } },
        h('option', { value: '', text: 'Choose its port…', selected: !port }),
        listed.map((p) => h('option', { value: p.name, text: portLabel(p), selected: p.name === port })));
      const unitSelect = h('select', { 'aria-label': 'What the controller is set to send', disabled: started || !!wbBusy,
        on: { change: (e) => { mem.wbUnit = e.target.value; drawWideband(); } } },
        h('option', { value: '', text: 'It sends…', selected: !unitSet }),
        h('option', { value: 'lambda', text: 'lambda', selected: unit === 'lambda' }),
        h('option', { value: 'afr', text: 'AFR', selected: unit === 'afr' }));
      add(wbCard, [
        h('div', { class: 'row' }, h('h2', { text: 'Wideband controller (AEM 30-0310, serial)' })),
        h('div', { class: 'row', style: { marginTop: '10px' } }, portSelect, unitSelect,
          h('button', { text: wbBusy === 'start' ? 'Starting…' : 'Start', disabled: started || !!wbBusy || finding || !port || !unitSet,
            title: 'Open the port and read what the controller sends. Nothing is sent to it.', on: { click: () => startController(port, unit) } }),
          h('button', { text: wbBusy === 'stop' ? 'Stopping…' : 'Stop', disabled: !started || !!wbBusy,
            title: 'Stop reading the controller and close its port.', on: { click: stopController } })),
        h('p', { class: 'small muted', style: { marginTop: '6px' },
          text: 'The unit must match how the controller is set: a value in the other unit is rejected, not converted. The program only reads this port: it sends nothing to it.' }),
        wbTileHost]);
      paintWideband();
    }

    // paintWideband paints the tile of the controller from its latest
    // status. Everything the program says in it is shown as text.
    function paintWideband() {
      const w = wbNow();
      clear(wbTileHost);
      wbAge = null;
      if (!w) { ageOfWideband(false); return; }
      const has = typeof w.value === 'number' && Number.isFinite(w.value);
      const afr = w.unit === 'afr';
      const count = (n) => (Number(n) || 0).toLocaleString('en-US');
      wbAge = h('div', { class: 'small muted' });
      add(wbTileHost, [
        h('div', { class: 'tile wb-tile' },
          h('div', { class: 'lab' }, h('span', { class: 'status' }, icon(WB_ICONS[w.state] || 'info'),
            h('span', { text: WB_WORDS[w.state] || String(w.state || '') })), h('span', { text: ' · ' + (w.port || '') })),
          h('div', { class: 'val num' }, h('span', { text: has ? wbValue(w.value, w.unit) : '–' }), h('span', { class: 'u', text: afr ? 'AFR' : 'lambda' })),
          has && afr && Number.isFinite(w.lambda) ? h('div', { class: 'small num', text: `λ ${w.lambda.toFixed(3)} at 14.65` }) : null,
          has && w.atEnd ? h('div', { class: 'small status' }, icon('warn'),
            h('span', { text: 'The value is at the end of its range: the controller may not be reading.' })) : null,
          wbAge,
          h('div', { class: 'small muted', text: `Lines taken: ${count(w.accepted)}. Lines rejected: ${count(w.rejected)}.` }),
          w.rejected > 0 ? h('div', { class: 'small muted' }, h('span', { text: 'Last line rejected: ' }),
            w.lastRejected ? h('code', { text: w.lastRejected }) : h('span', { text: 'empty, or only control characters' })) : null,
          w.note ? h('div', { class: 'small wb-note', text: w.note }) : null,
          // A controller that was stopped and still holds its port; not one
          // that is started, whatever its status says.
          controlsFor(w) === 'closing' ? h('div', { class: 'small wb-note', text: `${w.port || ''} is still being opened or closed. Until that has ended, it is not opened for the ECU, and the controller is not started on it again.` }) : null),
        h('p', { class: 'small muted', style: { marginTop: '6px' },
          text: 'The controller\'s own reading. This version shows it only: it is not recorded, and it counts as measured lambda nowhere.' })]);
      paintWidebandAge();
      ageOfWideband(has);
    }

    // paintWidebandAge says how long ago the value shown was taken, by the
    // time the program gave it, painted as the age of the last scan is.
    function paintWidebandAge() {
      if (!wbAge) return;
      const w = wbNow();
      const at = w && typeof w.at === 'string' ? Date.parse(w.at) : NaN;
      let text = 'No value taken yet';
      if (Number.isFinite(at)) {
        const seconds = Math.floor(Math.max(0, Date.now() - at) / 1000);
        text = `Value taken ${seconds === 0 ? 'less than 1 s' : fmtDuration(seconds)} ago`;
      }
      if (wbAge.textContent !== text) wbAge.textContent = text;
    }

    // ageOfWideband keeps the age of the value ticking while one is shown.
    function ageOfWideband(on) {
      if (on && wbAgeTimer === null && !dead) wbAgeTimer = setInterval(paintWidebandAge, 500);
      if (!on && wbAgeTimer !== null) { clearInterval(wbAgeTimer); wbAgeTimer = null; }
    }

    // controllerChanged follows a newer status of the controller, in its own
    // event or in the answer to Start or Stop. Where it was started or
    // stopped, is started on another port or unit, or has let go of its
    // port since it was stopped, the card is drawn again, and so is the
    // tuner's port list while the link is off; otherwise only the tile is
    // painted. Whether the ports are listed again is decided apart from
    // that, as for a status that comes another way (followController).
    function controllerChanged(redraw = false) {
      if (redraw || controlsFor(wbNow()) !== wbDrawnFor) {
        if (!linkUp(st())) drawConnect();
        drawWideband();
      } else {
        paintWideband();
      }
      followController();
    }

    // followController lists the ports again, as "Look again" lists them,
    // where the status of the controller the page has now differs from the
    // one the list was last brought up to date with (listFor), in whichever
    // way that status came: in the controller's own event, in the answer to
    // Start or Stop, in a status of the link (the first one of a stream
    // opened again among them), or in a state asked for (setState). Not
    // where all it says is that a controller was started since, when none
    // was started before: the page marks that port itself. So the ports are
    // listed again once a controller that was started is stopped, and again
    // once one that was stopped lets go of its port (its status no longer
    // says closing): a note that it held the tuner's port goes, and the
    // list can choose that port again. A status that changes none of this
    // (a reading, a Start that was refused) does not list them.
    function followController() {
      const was = wbListedFor;
      const now = listFor(wbNow());
      wbListedFor = now;
      if (now !== was && !(wbStarted(wbNow()) && !was.startsWith('started '))) loadPorts();
    }

    async function startController(port, unit) {
      wbBusy = 'start';
      drawWideband();
      const r = await app.run(() => api.post('/api/live/wideband/start', { port, unit }));
      wbBusy = '';
      if (dead) return;
      if (r) app.wideband = newerWideband(app.wideband, r.wideband);
      controllerChanged(true);
    }

    async function stopController() {
      wbBusy = 'stop';
      drawWideband();
      const r = await app.run(() => api.post('/api/live/wideband/stop'));
      wbBusy = '';
      if (dead) return;
      if (r) app.wideband = newerWideband(app.wideband, r.wideband);
      controllerChanged(true);
    }

    function drawAll() {
      drawConnect();
      drawWideband();
      drawTiles();
      drawRecord();
      drawCodes();
    }

    add(page, [connectCard, wbCard, tilesHost, recordCard, savedHistory.panel, codesCard]);
    // The ports are listed now, with the status of the controller the page
    // has (see followController).
    wbListedFor = listFor(wbNow());
    drawAll();
    loadPorts();
    loadNamedProfiles();

    const off = app.onLive((kind) => {
      if (kind === 'sample') paintTiles();
      else if (kind === 'wideband') controllerChanged();
      else {
        if (st().state === 'off') mem.codes = null;
        updateSavedHistory();
        drawAll();
        // A status of the link carries the status of the controller.
        followController();
      }
    });

    return {
      // A state asked for (setState) carries the status of the controller.
      update() { updateSavedHistory(); if (st().state === 'off') drawConnect(); drawWideband(); drawRecord(); followController(); },
      retheme() { paintTiles(); },
      destroy() { dead = true; clearInterval(ageTimer); clearInterval(wbAgeTimer); off(); savedHistory.destroy(); },
    };
  },
};
