// Small DOM and formatting helpers. Text from files (map names, channel
// names, comments) is always inserted as text, never as markup.

const SVGNS = 'http://www.w3.org/2000/svg';

export function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      if (v === null || v === undefined || v === false) continue;
      if (k === 'class') el.className = v;
      else if (k === 'text') el.textContent = v;
      else if (k === 'on') for (const [ev, fn] of Object.entries(v)) el.addEventListener(ev, fn);
      else if (k === 'style') Object.assign(el.style, v);
      else if (k === 'data') Object.assign(el.dataset, v);
      else if (k in el && k !== 'list' && typeof v !== 'string') el[k] = v;
      else el.setAttribute(k, v === true ? '' : v);
    }
  }
  add(el, kids);
  return el;
}

export function add(el, kids) {
  for (const k of kids.flat(Infinity)) {
    if (k === null || k === undefined || k === false) continue;
    el.append(k instanceof Node ? k : document.createTextNode(String(k)));
  }
  return el;
}

export function clear(el) {
  while (el.firstChild) el.removeChild(el.firstChild);
  return el;
}

export function svg(tag, attrs, ...kids) {
  const el = document.createElementNS(SVGNS, tag);
  for (const [k, v] of Object.entries(attrs || {})) el.setAttribute(k, v);
  add(el, kids);
  return el;
}

// ---- icons: status always comes as icon + label, never colour alone ----
const ICONS = {
  info: { color: 'var(--text-2)', d: 'M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm.75 9.75h-1.5V7h1.5v4.25Zm0-5.5h-1.5v-1.5h1.5v1.5Z' },
  warn: { color: 'var(--warning)', d: 'M8 1.2 15.2 14H.8L8 1.2Zm.75 9.8h-1.5v1.5h1.5V11Zm0-5h-1.5v4h1.5V6Z' },
  danger: { color: 'var(--critical)', d: 'M5 1h6l4 4v6l-4 4H5l-4-4V5l4-4Zm5.6 4.4-1-1L8 6 6.4 4.4l-1 1L7 7l-1.6 1.6 1 1L8 8l1.6 1.6 1-1L9 7l1.6-1.6Z' },
  ok: { color: 'var(--good)', d: 'M8 1.5a6.5 6.5 0 1 0 0 13 6.5 6.5 0 0 0 0-13Zm3.3 4.9-4 4.3L4.7 8.1l1-1 1.6 1.6 3-3.3 1 1Z' },
};

export function icon(kind) {
  const def = ICONS[kind] || ICONS.info;
  const s = svg('svg', { viewBox: '0 0 16 16', class: 'ico', 'aria-hidden': 'true' });
  s.append(svg('path', { d: def.d, fill: def.color, 'fill-rule': 'evenodd' }));
  return s;
}

export const SEVERITY = {
  info: { icon: 'info', label: 'Note' },
  warn: { icon: 'warn', label: 'Warning' },
  danger: { icon: 'danger', label: 'Serious' },
};

export function findingRow(f) {
  const sev = SEVERITY[f.severity] || SEVERITY.info;
  return h('div', { class: 'finding' },
    icon(sev.icon),
    h('div', null, h('span', { class: 'sev', text: sev.label }), h('span', { class: 'title', text: f.title }),
      f.inherited ? h('span', { class: 'chip', style: { marginLeft: '8px' }, text: 'already so in the current tune' }) : null),
    h('div', { class: 'detail', text: f.detail }));
}

// ---- the three tunes: one colour and one marker shape each, everywhere ----
export const TUNES = {
  current: { name: 'Current', color: '--s-current', shape: 'circle' },
  draft: { name: 'Draft', color: '--s-draft', shape: 'diamond' },
  reference: { name: 'Reference', color: '--s-reference', shape: 'square' },
};

export function shapePath(shape, cx, cy, r) {
  if (shape === 'diamond') { const q = r * 1.25; return `M${cx} ${cy - q}L${cx + q} ${cy}L${cx} ${cy + q}L${cx - q} ${cy}Z`; }
  if (shape === 'square') { const q = r * 0.9; return `M${cx - q} ${cy - q}H${cx + q}V${cy + q}H${cx - q}Z`; }
  if (shape === 'triangle') { const q = r * 1.2; return `M${cx} ${cy - q}L${cx + q} ${cy + q * 0.8}L${cx - q} ${cy + q * 0.8}Z`; }
  return `M${cx - r} ${cy}a${r} ${r} 0 1 0 ${2 * r} 0a${r} ${r} 0 1 0 ${-2 * r} 0Z`;
}

// A legend key: a short stroke of the series colour with its marker shape.
export function seriesKey(color, shape, line = true) {
  const s = svg('svg', { width: 22, height: 12, viewBox: '0 0 22 12', 'aria-hidden': 'true' });
  const c = color.startsWith('--') ? `var(${color})` : color;
  if (line) s.append(svg('path', { d: 'M1 6H21', stroke: c, 'stroke-width': 2, 'stroke-linecap': 'round' }));
  if (shape && shape !== 'none') s.append(svg('path', { d: shapePath(shape, 11, 6, 3.6), fill: c, stroke: 'var(--surface)', 'stroke-width': 1.5 }));
  return s;
}

export function tuneKey(which, label) {
  const t = TUNES[which];
  return h('span', { class: 'key' }, seriesKey(t.color, t.shape), label || t.name);
}

// ---- numbers ----
export function fmt(v, dec) {
  if (v === null || v === undefined || Number.isNaN(v)) return '–';
  if (!Number.isFinite(v)) return v > 0 ? 'inf' : '-inf';
  return v.toFixed(dec);
}

export function fmtSig(v, sig = 3) {
  if (v === null || v === undefined || Number.isNaN(v)) return '–';
  if (v === 0) return '0';
  const a = Math.abs(v);
  if (a >= 10000) return Math.round(v).toLocaleString('en-US');
  const dec = Math.max(0, sig - 1 - Math.floor(Math.log10(a)));
  return v.toFixed(Math.min(dec, 4));
}

export function signed(v, dec) {
  if (v === null || v === undefined || Number.isNaN(v)) return '–';
  const s = v.toFixed(dec);
  return v > 0 && Number(s) !== 0 ? '+' + s : (Number(s) === 0 ? (0).toFixed(dec) : s);
}

// fmtTime writes a time into a log: "4.2 s", "37 s", "2:05". From a minute
// on the time is rounded to whole seconds before it is split, so that
// 119.6 s reads 2:00 and not 1:60.
export function fmtTime(s) {
  if (!Number.isFinite(s)) return '–';
  if (s < 59.5) return `${s.toFixed(s < 10 ? 1 : 0)} s`;
  const t = Math.round(s);
  return `${Math.floor(t / 60)}:${String(t % 60).padStart(2, '0')}`;
}

// fmtDuration writes how long something lasted: "45 s", "2 min 5 s". It is
// rounded to whole seconds first, for the same reason.
export function fmtDuration(s) {
  if (!Number.isFinite(s)) return '–';
  const t = Math.round(s);
  if (t < 90) return `${t} s`;
  return `${Math.floor(t / 60)} min ${t % 60} s`;
}

export function fmtBytes(n) {
  if (n < 1024) return `${n} B`;
  if (n < 1048576) return `${(n / 1024).toFixed(0)} kB`;
  return `${(n / 1048576).toFixed(1)} MB`;
}

export function plural(n, one, many) {
  return `${n} ${n === 1 ? one : (many || one + 's')}`;
}

// ---- colour ----
export function cssVar(name) {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

export function resolveColor(c) {
  return c && c.startsWith('--') ? cssVar(c) : c;
}

function hexToRgb(hex) {
  let x = hex.replace('#', '').trim();
  if (x.length === 3) x = x.split('').map((ch) => ch + ch).join('');
  const n = parseInt(x, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

const toLin = (c) => { c /= 255; return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4; };
const toSrgb = (c) => { c = c <= 0.0031308 ? 12.92 * c : 1.055 * c ** (1 / 2.4) - 0.055; return Math.round(Math.min(1, Math.max(0, c)) * 255); };

function rgbToOklab([r, g, b]) {
  r = toLin(r); g = toLin(g); b = toLin(b);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s];
}

function oklabToRgb([L, a, b]) {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [toSrgb(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s), toSrgb(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s), toSrgb(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s)];
}

// mix interpolates two colours in OKLab, so lightness moves evenly.
export function mix(hexA, hexB, t) {
  const a = rgbToOklab(hexToRgb(hexA));
  const b = rgbToOklab(hexToRgb(hexB));
  const tt = Math.min(1, Math.max(0, t));
  return oklabToRgb([a[0] + (b[0] - a[0]) * tt, a[1] + (b[1] - a[1]) * tt, a[2] + (b[2] - a[2]) * tt]);
}

export function rgbCss(rgb) { return `rgb(${rgb[0]},${rgb[1]},${rgb[2]})`; }

// Text placed inside a fill is near-black or white, by the fill's luminance.
export function inkOn(rgb) {
  const lum = 0.2126 * toLin(rgb[0]) + 0.7152 * toLin(rgb[1]) + 0.0722 * toLin(rgb[2]);
  return lum > 0.36 ? '#0b0b0b' : '#ffffff';
}

// Sequential: one hue, more is darker (lighter on the dark theme).
export function seqColor(t) {
  return mix(cssVar('--seq-lo'), cssVar('--seq-hi'), t);
}

// Diverging: two hues around a neutral grey midpoint; t in -1..1.
export function divColor(t) {
  const mid = cssVar('--div-mid');
  return t < 0 ? mix(mid, cssVar('--div-neg'), -t) : mix(mid, cssVar('--div-pos'), t);
}

export function scaleLegend(kind, lo, hi) {
  const stops = [];
  for (let i = 0; i <= 8; i++) {
    const t = i / 8;
    stops.push(rgbCss(kind === 'div' ? divColor(t * 2 - 1) : seqColor(t)));
  }
  return h('span', { class: 'scale' }, lo, h('span', { class: 'bar', style: { background: `linear-gradient(90deg, ${stops.join(',')})` } }), hi);
}

// ---- hover tooltip (one for the whole page) ----
const tipEl = () => document.getElementById('tip');

export function showTip(x, y, content) {
  const el = tipEl();
  clear(el);
  add(el, [content]);
  el.hidden = false;
  const r = el.getBoundingClientRect();
  let left = x + 14;
  let top = y + 14;
  if (left + r.width > window.innerWidth - 8) left = x - r.width - 14;
  if (top + r.height > window.innerHeight - 8) top = y - r.height - 14;
  el.style.left = Math.max(8, left) + 'px';
  el.style.top = Math.max(8, top) + 'px';
}

export function hideTip() { tipEl().hidden = true; }

export function tipRows(head, rows) {
  return h('div', null,
    head ? h('div', { class: 't-head', text: head }) : null,
    rows.map((r) => h('div', { class: 't-row' },
      r.key || h('span'),
      h('span', { class: 't-val', text: r.value }),
      h('span', { class: 't-name', text: r.name }))));
}

export function debounce(fn, ms) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}

export function download(name, text, type = 'text/plain') {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = h('a', { href: url, download: name });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
