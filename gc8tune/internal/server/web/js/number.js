// One spelling of a number, the same wherever a value is typed or pasted:
// an optional sign, digits, and at most one decimal point or decimal comma.
// Anything else is refused and never guessed at. An empty cell is not zero,
// "0x10" is not sixteen, and "7,300" could be 7.3 or 7300, so it is neither.
//
// Returns { v } for a number and { why } otherwise; why is '' for empty text.
export function readNumber(text) {
  const s = String(text === null || text === undefined ? '' : text).trim().replace(/−/g, '-');
  if (s === '') return { why: '' };
  if (/^[+-]?[1-9]\d{0,2},\d{3}$/.test(s)) {
    return { why: `"${s}" can be read as ${s.replace(',', '.')} or as ${s.replace(',', '')}. Write it with a decimal point, or without the comma` };
  }
  if (!/^[+-]?(\d+([.,]\d*)?|[.,]\d+)$/.test(s)) return { why: `"${s}" is not a plain number` };
  const v = Number(s.replace(',', '.'));
  return Number.isFinite(v) ? { v } : { why: `"${s}" is not a plain number` };
}

// readBlock reads what was copied from a spreadsheet or from this page: rows
// on lines, cells separated by tabs. A row ends with a line feed, a carriage
// return or both. Some programs write a bare carriage return; dropping it
// would run the last number of one row into the first of the next.
//
// Every cell must be a number. Returns { block } (an array of rows; empty
// when there is no text), or for the first cell that is not a number
// { why, row, col, many }: why as readNumber gives it ('' for an empty
// cell), and many when the text holds more than that one cell.
export function readBlock(text) {
  const raw = String(text === null || text === undefined ? '' : text).replace(/\r\n|\r/g, '\n').replace(/\n+$/, '');
  if (!raw) return { block: [] };
  const block = [];
  const lines = raw.split('\n');
  for (let i = 0; i < lines.length; i++) {
    const row = [];
    const parts = lines[i].split('\t');
    for (let j = 0; j < parts.length; j++) {
      const n = readNumber(parts[j]);
      if (n.v === undefined) return { why: n.why, row: i, col: j, many: lines.length > 1 || parts.length > 1 };
      row.push(n.v);
    }
    block.push(row);
  }
  return { block };
}
