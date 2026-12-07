// Record what was installed and which physical drive produced each CSV.
import * as api from '../api.js';
import { h, clear, add } from '../util.js';

function field(label, input) {
  return h('label', { class: 'cruise-field' }, label, input);
}

function fingerprint(label, value) {
  return h('p', { class: 'small' }, label + ' ', h('code', { text: value }));
}

export default {
  id: 'cruise',
  title: 'Cruise revisions',
  mount(host, app) {
    const page = h('section', { class: 'cruise-ledger' });
    host.append(page);
    let dead = false;
    let generation = 0;
    let saving = false;

    async function refresh() {
      const request = ++generation;
      try {
        const data = await api.get('/api/cruise/status');
        if (!dead && request === generation) draw(data);
      } catch (err) {
        if (!dead && request === generation) {
          clear(page);
          add(page, [h('p', { role: 'alert', text: err.message }),
            h('button', { text: 'Retry', on: { click: refresh } })]);
        }
      }
    }

    async function submit(event, endpoint, body) {
      event.preventDefault();
      if (saving) return;
      saving = true;
      ++generation;
      const button = event.currentTarget.querySelector('button[type=submit]');
      button.disabled = true;
      try {
        await api.post(endpoint, body);
        if (!dead) await refresh();
      } catch (err) {
        if (!dead) {
          app.toast('danger', err.message);
          await refresh();
        }
      } finally {
        saving = false;
        button.disabled = false;
      }
    }

    function installation(data) {
      const hardware = h('input', { type: 'text', required: true, maxLength: 2000, placeholder: 'Installed ECU and relevant hardware' });
      const fuel = h('input', { type: 'text', required: true, maxLength: 1000, placeholder: 'Fuel used for these drives' });
      const confirmed = h('input', { type: 'checkbox', required: true });
      return h('form', { class: 'card', on: { submit: (event) => submit(event, '/api/cruise/install', {
        tuneSHA: data.loadedTuneSHA, previousAssignment: data.active?.id || 0,
        hardware: hardware.value.trim(), fuel: fuel.value.trim(), confirmed: confirmed.checked,
      }) } },
      h('h2', { text: 'Record the installed revision' }),
      fingerprint('Opened file SHA-256', data.loadedTuneSHA),
      field('Hardware', hardware), field('Fuel', fuel),
      h('label', { class: 'check' }, confirmed, 'I confirm this exact calibration was installed on the car.'),
      h('button', { class: 'primary', type: 'submit', text: 'Record installation' }));
    }

    function pairForm(data) {
      const drives = data.active.drives || [];
      const logs = (data.logs || []).filter(log => !drives.some(drive => drive.logSHA === log.sha256));
      if (!logs.length) return h('div', { class: 'card' },
        h('h2', { text: 'Add a recording' }), h('a', { href: '#start', text: 'Open a fresh cruise log on the Start screen' }));
      const select = h('select', { required: true }, h('option', { value: '', text: 'Choose a recording' }),
        logs.map(log => h('option', { value: String(log.id), text: log.name + ' · ' + log.sha256.slice(0, 12) })));
      const drive = h('input', { type: 'text', required: true, maxLength: 160, placeholder: 'Example: Monday morning cruise' });
      const confirmed = h('input', { type: 'checkbox', required: true });
      return h('form', { class: 'card', on: { submit: (event) => {
        event.preventDefault();
        const log = logs.find(item => String(item.id) === select.value);
        if (log) submit(event, '/api/cruise/pair', {
          assignmentId: data.active.id, tuneSHA: data.loadedTuneSHA, logId: log.id,
          logSHA: log.sha256, driveId: drive.value.trim(), confirmed: confirmed.checked,
        });
      } } }, h('h2', { text: 'Pair a drive with this revision' }),
      field('Original CSV', select), field('Physical drive identifier', drive),
      h('label', { class: 'check' }, confirmed, 'I confirm this recording came from this drive with this revision installed.'),
      h('button', { class: 'primary', type: 'submit', text: 'Pair drive' }));
    }

    function draw(data) {
      clear(page);
      add(page, [h('div', { class: 'row' }, h('h1', { text: 'Cruise revisions' }), h('span', { class: 'spacer' }),
        h('button', { class: 'quiet', text: 'Refresh', on: { click: refresh } })),
      h('p', { role: 'status', text: data.nextStep })]);
      if (data.analysisHold) page.append(h('p', { class: 'card', text: data.analysisHold }));
      if (data.active) {
        const active = data.active;
        const drives = active.drives || [];
        page.append(h('div', { class: 'card' },
          h('h2', { text: 'Recorded installation' }), h('b', { text: active.tuneName }),
          fingerprint('Installed SHA-256', active.tuneSHA),
          h('p', { text: active.hardware + ' · ' + active.fuel }),
          data.baselineSHA && data.baselineSHA !== active.tuneSHA ? fingerprint('Baseline SHA-256', data.baselineSHA) : null,
          h('h3', { text: 'Paired drives (' + drives.length + ')' }),
          drives.length ? h('ul', null, drives.map(drive => h('li', null,
            h('b', { text: drive.driveId }), ' · ' + drive.logName, fingerprint('CSV SHA-256', drive.logSHA)))) :
            h('p', { class: 'small muted', text: 'Awaiting a recording from this installation.' })));
      }
      if (data.status === 'attest_install') page.append(installation(data));
      if (data.status === 'pair_drive' || data.status === 'review_cruise' || data.status === 'paired_read_only') {
        add(page, [pairForm(data), h('details', null,
          h('summary', { text: 'Record a reinstall or a change of hardware or fuel' }), installation(data))]);
      }
      if (data.status === 'open_tune' || data.status === 'unsupported_tune') {
        page.append(h('a', { href: '#start', text: 'Choose a current tune' }));
      }
    }

    refresh();
    return {
      update(st, prev) {
        if (!prev || st.current?.sha256 !== prev.current?.sha256 ||
            JSON.stringify(st.logs.map(log => [log.id, log.name])) !== JSON.stringify(prev.logs.map(log => [log.id, log.name]))) refresh();
      },
      destroy() { dead = true; },
    };
  },
};
