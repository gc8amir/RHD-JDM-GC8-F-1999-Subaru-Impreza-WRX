// An operator records the origin of one mixture channel against one installed tune.
import { add, h } from './util.js';

export function oxygenPanel(log, current, save) {
  const panel = h('details', { class: 'card', style: { margin: '10px 0' } });
  const evidence = log.oxygen;
  const matches = evidence && current && evidence.tuneSHA === current.sha256;
  panel.append(h('summary', { text: matches ? 'Oxygen evidence · operator verified' : 'Oxygen evidence · delivered lambda unverified' }));
  if (evidence) {
    add(panel, [h('p', { text: `${evidence.column} (${evidence.units}) · ${evidence.controller}. ${evidence.calibration}. Alignment: ${evidence.timing} (${evidence.delay} s).` }),
      h('p', { text: `Installed tune ${evidence.tuneSHA} · ${evidence.installation}` })]);
  }
  if (!current || current.viewOnly || !log.sourceSHA) return panel;
  const identity = { id: log.id, sourceSHA: log.sourceSHA, tuneSHA: current.sha256, added: log.added };
  if (evidence) panel.append(h('button', { class: 'quiet', text: 'Withdraw verification', on: { click: () => save({ ...identity, clear: true }) } }));
  const choices = log.oxygenChoices || [];
  if (!choices.length) {
    panel.append(h('p', { text: 'No eligible measured-lambda input with explicit units and recorded timing. Front O₂ voltage and a fueling target alone cannot measure rich mixture under load.' }));
    return panel;
  }
  const select = h('select', {}, choices.map((c, i) => h('option', { value: String(i), text: `${c.column} (${c.units})` })));
  const fields = [
    ['controller', 'Controller, sensor and physical input'],
    ['calibration', 'How scaling and reported units were verified'],
    ['installation', 'How the tune installed on this drive was identified'],
    ['timing', 'How controller timing was aligned to this log'],
  ];
  const form = h('form', {}, h('p', { text: 'Record the physical evidence for this drive. Verification applies to matching recording bytes and the installed tune. Open the recorded tune as Current first. Reverify after restarting the app.' }),
    h('label', { class: 'field' }, 'Recorded channel ', select));
  const inputs = {};
  for (const [key, label] of fields) {
    inputs[key] = h('input', { type: 'text', required: true, maxLength: 500, value: matches ? evidence[key] : '' });
    form.append(h('label', { style: { display: 'block', marginTop: '6px' } }, label, ' ', inputs[key]));
  }
  const delay = h('input', { type: 'number', min: 0, max: 2, step: 'any', required: true, value: matches ? String(evidence.delay) : '' });
  if (matches) {
    const i = choices.findIndex((c) => c.key === evidence.key && c.column === evidence.column);
    if (i >= 0) select.value = String(i);
  }
  add(form, [h('label', { style: { display: 'block', marginTop: '6px' } }, 'Verified delay in seconds ', delay),
    h('button', { type: 'submit', text: 'Record verification', style: { marginTop: '8px' } })]);
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    const c = choices[Number(select.value)];
    const values = Object.fromEntries(fields.map(([key]) => [key, inputs[key].value]));
    save({ ...identity, ...values, key: c.key, column: c.column, delay: delay.valueAsNumber });
  });
  panel.append(form);
  return panel;
}
