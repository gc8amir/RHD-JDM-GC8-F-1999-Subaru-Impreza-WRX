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
