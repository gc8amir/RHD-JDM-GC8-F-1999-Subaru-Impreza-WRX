import { h } from './util.js';

const selectionNames = {
  explicit: 'Selected channels',
  saved: 'Saved ECU profile',
  'saved-fallback-standard': 'Saved ECU profile, standard channels used as fallback',
  standard: 'Standard channels',
  'all-supported': 'All available channels',
};

export function driveDetailsView(details) {
  if (!details) {
    return h('p', { class: 'small muted', text: 'This recording has no saved ECU or parameter-selection details.' });
  }
  const recorded = new Set(details.recorded);
  const omitted = details.requested.filter((id) => !recorded.has(id));
  const ids = (values) => h('dd', null, values.map((id, i) =>
    [i ? ', ' : '', h('code', { text: id || '(empty ID)' })]));
  return h('dl', { class: 'kv small' },
    h('dt', { text: 'ECU firmware ID' }), h('dd', null, h('code', { text: details.romId })),
    h('dt', { text: 'SSM system ID' }), h('dd', null, h('code', { text: details.ssmId })),
    h('dt', { text: 'Selection' }), h('dd', { text: Object.hasOwn(selectionNames, details.selection) ? selectionNames[details.selection] : details.selection }),
    h('dt', { text: 'Requested parameters' }), ids(details.requested),
    h('dt', { text: 'Recorded parameters' }), ids(details.recorded),
    omitted.length ? [h('dt', { text: 'Requested but unavailable' }), ids(omitted)] : null);
}
