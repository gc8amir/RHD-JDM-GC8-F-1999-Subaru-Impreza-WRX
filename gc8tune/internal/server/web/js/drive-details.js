import { h } from './util.js';

const selectionNames = {
  explicit: 'Selected channels',
  saved: 'Saved ECU profile',
  'saved-fallback-standard': 'Saved ECU profile, standard channels used as fallback',
  standard: 'Standard channels',
  'all-supported': 'All available channels',
};

// startedText writes the start of a recording (RFC 3339, as its drive
// details keep it) as the date and time by the clock of the computer that
// made it, with that clock's offset from UTC.
export function startedText(at) {
  const m = /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2}(?:\.\d+)?)(Z|[+-]\d{2}:\d{2})$/i.exec(at);
  if (!m) return at;
  return `${m[1]} ${m[2]} (UTC${m[3].toUpperCase() === 'Z' ? '' : m[3]})`;
}

export function driveDetailsView(details) {
  if (!details) {
    return h('p', { class: 'small muted', text: 'This recording has no saved ECU or parameter-selection details.' });
  }
  const recorded = new Set(details.recorded);
  const omitted = details.requested.filter((id) => !recorded.has(id));
  const ids = (values) => h('dd', null, values.map((id, i) =>
    [i ? ', ' : '', h('code', { text: id || '(empty ID)' })]));
  return h('dl', { class: 'kv small' },
    details.startedAt ? [h('dt', { text: 'Started (computer clock)' }), h('dd', { text: startedText(details.startedAt) })] : null,
    h('dt', { text: 'ECU firmware ID' }), h('dd', null, h('code', { text: details.romId })),
    h('dt', { text: 'SSM system ID' }), h('dd', null, h('code', { text: details.ssmId })),
    h('dt', { text: 'Selection' }), h('dd', { text: Object.hasOwn(selectionNames, details.selection) ? selectionNames[details.selection] : details.selection }),
    h('dt', { text: 'Requested parameters' }), ids(details.requested),
    h('dt', { text: 'Recorded parameters' }), ids(details.recorded),
    omitted.length ? [h('dt', { text: 'Requested but unavailable' }), ids(omitted)] : null);
}

// Why a recording ended (the last line of its file; logdata.DriveEnd): a
// short name for the list of saved recordings and what Drive details says.
const endReasons = {
  stop: ['Stop recording', 'Stop recording was chosen.'],
  disconnect: ['Disconnect', 'Disconnect was chosen.'],
  connect: ['New connection', 'A new connection ended the link the recording was made on (Connect, or a choice of the values to read).'],
  close: ['Program closed', 'The program was closed.'],
  link: ['Link ended', 'The link ended by itself.'],
  'given-up': ['Lost link not back', 'The link was lost and did not come back in time.'],
};

function endReason(end, long) {
  return Object.hasOwn(endReasons, end.reason) ? endReasons[end.reason][long ? 1 : 0] : end.reason;
}

function failedReadings(n) {
  return n === 1 ? '1 reading failed after the last row' : n + ' readings failed after the last row';
}

// driveEndSummary is the text of the Ended column of Saved recordings.
export function driveEndSummary(file) {
  if (file.endError) return 'Not known: the end of the file cannot be read';
  const end = file.ended;
  if (!end) return 'Not known';
  const parts = [endReason(end, false)];
  if (end.failedAfterLastRow > 0) parts.push(failedReadings(end.failedAfterLastRow));
  if (end.fault) parts.push('the file took no rows after a write to it failed');
  return parts.join('; ');
}

// driveEndView says why a saved recording ended, under Drive details.
export function driveEndView(ended, endError) {
  if (endError) {
    return h('p', { class: 'small', text: 'Why this recording ended could not be read from the end of its file: ' + endError });
  }
  if (!ended) {
    return h('p', { class: 'small muted', text: 'Why this recording ended is not known: its file does not say. ' +
      'Recordings saved by earlier versions do not, nor does a recording that was still running when the program stopped unexpectedly ' +
      '(it is saved under a name marked -recovered), nor one whose last line could not be written.' });
  }
  return h('dl', { class: 'kv small' },
    h('dt', { text: 'Ended' }), h('dd', { text: endReason(ended, true) }),
    ended.detail ? [h('dt', { text: 'What the link ended with' }), h('dd', { text: ended.detail })] : null,
    h('dt', { text: 'Readings that failed after the last row' }), h('dd', { text: String(ended.failedAfterLastRow) }),
    ended.fault ? [h('dt', { text: 'The file took no rows after' }), h('dd', { text: ended.fault })] : null);
}
