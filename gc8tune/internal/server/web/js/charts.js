// Charts drawn on canvas. The rules they follow:
//   - one y-axis per chart; quantities with different units get their own panel
//   - thin marks (2 px lines, 8 px markers with a surface-coloured ring, bars at most 24 px)
//   - hairline solid grid, recessive axes, text in text colours (never in a series colour)
//   - a legend whenever there are two or more series; hover shows every series at that position
//   - every value shown on hover is also available without hovering (table view or readout)
import { h, clear, add, cssVar, resolveColor, seriesKey, showTip, hideTip, tipRows, fmtSig, fmtTime } from './util.js';

const FONT = '11.5px system-ui, -apple-system, "Segoe UI", sans-serif';

export function niceTicks(lo, hi, target = 5) {
  if (!Number.isFinite(lo) || !Number.isFinite(hi)) return { ticks: [], step: 1 };
  if (lo === hi) { const d = Math.abs(lo) || 1; lo -= d * 0.5; hi += d * 0.5; }
  const raw = (hi - lo) / Math.max(1, target);
  const mag = 10 ** Math.floor(Math.log10(raw));
  const norm = raw / mag;
  const step = (norm < 1.5 ? 1 : norm < 3 ? 2 : norm < 7 ? 5 : 10) * mag;
  const ticks = [];
  for (let v = Math.ceil(lo / step - 1e-9) * step; v <= hi + step * 1e-9; v += step) ticks.push(Math.abs(v) < step * 1e-9 ? 0 : v);
  return { ticks, step };
}

export function tickFormat(step) {
  const dec = Math.max(0, Math.min(4, -Math.floor(Math.log10(step) + 1e-9)));
  return (v) => (Math.abs(v) >= 10000 ? Math.round(v).toLocaleString('en-US') : v.toFixed(dec));
}

function setup(canvas, w, hgt) {
  const dpr = window.devicePixelRatio || 1;
  canvas.width = Math.max(1, Math.round(w * dpr));
  canvas.height = Math.max(1, Math.round(hgt * dpr));
  canvas.style.height = hgt + 'px';
  const ctx = canvas.getContext('2d');
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.clearRect(0, 0, w, hgt);
  ctx.font = FONT;
  return ctx;
}

function tokens() {
  return { surface: cssVar('--surface'), text: cssVar('--text'), text2: cssVar('--text-2'), grid: cssVar('--grid'), axis: cssVar('--axis') };
}

function markerPath(ctx, shape, x, y, r) {
  ctx.beginPath();
  if (shape === 'diamond') { const q = r * 1.25; ctx.moveTo(x, y - q); ctx.lineTo(x + q, y); ctx.lineTo(x, y + q); ctx.lineTo(x - q, y); ctx.closePath(); }
  else if (shape === 'square') { const q = r * 0.9; ctx.rect(x - q, y - q, 2 * q, 2 * q); }
  else if (shape === 'triangle') { const q = r * 1.2; ctx.moveTo(x, y - q); ctx.lineTo(x + q, y + q * 0.8); ctx.lineTo(x - q, y + q * 0.8); ctx.closePath(); }
  else ctx.arc(x, y, r, 0, Math.PI * 2);
}

// A marker with a ring in the surface colour, so it stays readable where it
// crosses a line or another marker.
function drawMarker(ctx, shape, x, y, r, fill, surface, hollow) {
  markerPath(ctx, shape, x, y, r + 2);
  ctx.fillStyle = surface;
  ctx.fill();
  markerPath(ctx, shape, x, y, r);
  if (hollow) { ctx.lineWidth = 2; ctx.strokeStyle = fill; ctx.stroke(); }
  else { ctx.fillStyle = fill; ctx.fill(); }
}

function hairline(ctx, x0, y0, x1, y1, color) {
  ctx.beginPath();
  ctx.moveTo(Math.round(x0) + 0.5, Math.round(y0) + 0.5);
  ctx.lineTo(Math.round(x1) + 0.5, Math.round(y1) + 0.5);
  ctx.lineWidth = 1;
  ctx.strokeStyle = color;
  ctx.stroke();
}

const finite = (v) => v !== null && v !== undefined && Number.isFinite(v);

// XYChart: a few dozen positions along x (map breakpoints, speed bands) with
// lines, markers or bars. Options:
//   title, subtitle, height, xLabel, yLabel, x (numbers) or labels (text),
//   xFormat, yFormat, zero (include 0), baseline (value of a stronger rule),
//   series: [{ name, color, shape, type: 'line' | 'bars' | 'points', y, hollow }],
//   directLabels, table (default true), onPick(index), mark (index to highlight)
export class XYChart {
  constructor(host, opts) {
    this.host = host;
    host.classList.add('chart');
    this.head = h('div', { class: 'chart-head' });
    this.canvas = h('canvas', { tabindex: 0 });
    this.tableWrap = h('div', { hidden: true, style: { maxHeight: '260px', overflow: 'auto', marginTop: '6px' } });
    add(host, [this.head, this.canvas, this.tableWrap]);
    this.hover = -1;
    this.showTable = false;
    this.geom = null;
    this.canvas.addEventListener('pointermove', (e) => this.onMove(e));
    this.canvas.addEventListener('pointerleave', () => { this.hover = -1; hideTip(); this.draw(); });
    this.canvas.addEventListener('click', () => { if (this.hover >= 0 && this.o.onPick) this.o.onPick(this.hover); });
    this.canvas.addEventListener('keydown', (e) => this.onKey(e));
    this.canvas.addEventListener('blur', () => { this.hover = -1; hideTip(); this.draw(); });
    this.ro = new ResizeObserver(() => this.draw());
    this.ro.observe(host);
    this.set(opts || {});
  }

  destroy() { this.ro.disconnect(); hideTip(); }

  set(opts) {
    this.o = { height: 230, table: true, series: [], ...opts };
    this.n = this.o.x ? this.o.x.length : (this.o.labels ? this.o.labels.length : 0);
    this.renderHead();
    this.renderTable();
    this.draw();
  }

  xText(i) {
    if (this.o.labels) return String(this.o.labels[i]);
    return this.o.xFormat ? this.o.xFormat(this.o.x[i]) : fmtSig(this.o.x[i], 4);
  }

  yText(v) {
    if (!finite(v)) return '–';
    return this.o.yFormat ? this.o.yFormat(v) : fmtSig(v, 4);
  }

  renderHead() {
    const o = this.o;
    clear(this.head);
    if (o.title) this.head.append(h('span', { class: 'chart-title', text: o.title }));
    if (o.subtitle) this.head.append(h('span', { class: 'chart-sub', text: o.subtitle }));
    if (o.series.length >= 2) {
      this.head.append(h('span', { class: 'legend' }, o.series.map((s) => h('span', { class: 'key' }, seriesKey(s.color, s.shape || 'circle', s.type !== 'points' && s.type !== 'bars'), s.name))));
    }
    if (o.table) {
      add(this.head, [h('span', { class: 'spacer' }), h('button', { class: 'quiet small', text: this.showTable ? 'Hide table' : 'Table', on: { click: () => { this.showTable = !this.showTable; this.renderHead(); this.renderTable(); } } })]);
    }
    const names = o.series.map((s) => s.name).join(', ');
    this.canvas.setAttribute('role', 'img');
    this.canvas.setAttribute('aria-label', `${o.title || 'Chart'}: ${names}. Use the arrow keys to read values${o.table ? ', or open the table' : ''}.`);
  }

  renderTable() {
    const o = this.o;
    this.tableWrap.hidden = !this.showTable;
    clear(this.tableWrap);
    if (!this.showTable) return;
    const t = h('table', { class: 'data' });
    t.append(h('thead', null, h('tr', null, h('th', { text: o.xLabel || '' }), o.series.map((s) => h('th', { text: s.name })))));
    const tb = h('tbody');
    for (let i = 0; i < this.n; i++) tb.append(h('tr', null, h('td', { text: this.xText(i) }), o.series.map((s) => h('td', { text: this.yText(s.y[i]) }))));
    t.append(tb);
    this.tableWrap.append(t);
  }

  draw() {
    const o = this.o;
    // The heading is a block inside the host, so its width is the room the
    // canvas really has; the host's own width would include its padding.
    const w = this.head.clientWidth || this.host.clientWidth;
    if (!w) return;
    const H = o.height;
    const ctx = setup(this.canvas, w, H);
    const tk = tokens();
    const n = this.n;
    let lo = Infinity;
    let hi = -Infinity;
    for (const s of o.series) for (const v of s.y) if (finite(v)) { lo = Math.min(lo, v); hi = Math.max(hi, v); }
    if (o.zero || o.series.some((s) => s.type === 'bars')) { lo = Math.min(lo, 0); hi = Math.max(hi, 0); }
    if (finite(o.baseline)) { lo = Math.min(lo, o.baseline); hi = Math.max(hi, o.baseline); }
    if (!Number.isFinite(lo)) { lo = 0; hi = 1; }
    if (finite(o.minSpan) && hi - lo < o.minSpan) { const mid = (hi + lo) / 2; lo = mid - o.minSpan / 2; hi = mid + o.minSpan / 2; }
    if (lo === hi) { lo -= 1; hi += 1; }
    const pad = (hi - lo) * 0.08;
    lo -= pad; hi += pad;
    const { ticks, step } = niceTicks(lo, hi, Math.max(3, Math.round(H / 55)));
    const tf = o.yTickFormat || tickFormat(step);

    ctx.font = FONT;
    let padL = 0;
    for (const t of ticks) padL = Math.max(padL, ctx.measureText(tf(t)).width);
    padL += 12 + (o.yLabel ? 16 : 0);
    const lineSeries = o.series.filter((s) => s.type !== 'bars' && s.type !== 'points');
    const padT = 10;
    const padB = 24 + (o.xLabel ? 16 : 0);
    const ph = Math.max(10, H - padT - padB);
    const yp = (v) => padT + (1 - (v - lo) / (hi - lo)) * ph;
    // Names at the line ends are only drawn when the ends are far enough
    // apart to tell which name belongs to which line; the legend above the
    // chart always carries them. Room on the right is kept only when the
    // names will be there.
    let ends = [];
    if (o.directLabels && lineSeries.length <= 4) {
      for (const s of lineSeries) {
        for (let i = n - 1; i >= 0; i--) if (finite(s.y[i])) { ends.push({ s, y: yp(s.y[i]), i }); break; }
      }
      ends.sort((a, b) => a.y - b.y);
      for (let i = 1; i < ends.length; i++) if (ends[i].y - ends[i - 1].y < 14) { ends = []; break; }
    }
    let padR = 14;
    if (ends.length) {
      let m = 0;
      for (const e of ends) m = Math.max(m, ctx.measureText(e.s.name).width);
      padR += m + 12;
    }
    const pw = Math.max(10, w - padL - padR);
    const band = pw / Math.max(1, n);
    const numeric = !!o.x && n > 1 && o.x.every(finite) && (o.x[n - 1] - o.x[0]) !== 0 && !o.series.some((s) => s.type === 'bars');
    const xp = (i) => {
      if (numeric) return padL + ((o.x[i] - o.x[0]) / (o.x[n - 1] - o.x[0])) * pw;
      return padL + band * (i + 0.5);
    };
    this.geom = { xp, n, padL, pw, padT, ph };

    // grid and y ticks
    ctx.textAlign = 'right';
    ctx.textBaseline = 'middle';
    ctx.fillStyle = tk.text2;
    for (const t of ticks) {
      const y = yp(t);
      hairline(ctx, padL, y, padL + pw, y, tk.grid);
      ctx.fillText(tf(t), padL - 8, y);
    }
    const base = finite(o.baseline) ? o.baseline : (lo <= 0 && hi >= 0 && (o.zero || o.series.some((s) => s.type === 'bars')) ? 0 : null);
    hairline(ctx, padL, padT + ph, padL + pw, padT + ph, base === null ? tk.axis : tk.grid);
    if (base !== null) hairline(ctx, padL, yp(base), padL + pw, yp(base), tk.axis);

    // x ticks: skip labels that would collide
    ctx.textBaseline = 'top';
    ctx.textAlign = 'center';
    let maxW = 0;
    for (let i = 0; i < n; i++) maxW = Math.max(maxW, ctx.measureText(this.xText(i)).width);
    let lastRight = -Infinity;
    for (let i = 0; i < n; i++) {
      const x = xp(i);
      const tw = ctx.measureText(this.xText(i)).width;
      if (x - tw / 2 < lastRight + 8 || x + tw / 2 > w - 2) continue;
      ctx.fillText(this.xText(i), x, padT + ph + 6);
      lastRight = x + tw / 2;
    }
    if (o.xLabel) ctx.fillText(o.xLabel, padL + pw / 2, H - 15);
    if (o.yLabel) {
      ctx.save();
      ctx.translate(11, padT + ph / 2);
      ctx.rotate(-Math.PI / 2);
      ctx.textBaseline = 'middle';
      ctx.fillText(o.yLabel, 0, 0);
      ctx.restore();
    }

    // bars: capped width, rounded at the data end, square at the baseline
    const y0 = yp(base === null ? lo : base);
    for (const s of o.series) {
      if (s.type !== 'bars') continue;
      const color = resolveColor(s.color);
      const bw = Math.max(2, Math.min(24, band - 2));
      for (let i = 0; i < n; i++) {
        const v = s.y[i];
        if (!finite(v) || v === 0) continue;
        const x = xp(i) - bw / 2;
        const y = yp(v);
        const r = Math.min(4, bw / 2, Math.abs(y - y0));
        ctx.beginPath();
        if (y < y0) ctx.roundRect(x, y, bw, y0 - y, [r, r, 0, 0]);
        else ctx.roundRect(x, y0, bw, y - y0, [0, 0, r, r]);
        ctx.fillStyle = color;
        ctx.globalAlpha = this.hover === i || this.hover < 0 ? 1 : 0.55;
        ctx.fill();
        ctx.globalAlpha = 1;
      }
    }

    // lines
    const showMarkers = n <= 80 && (numeric ? pw / n : band) >= 9;
    for (const s of o.series) {
      if (s.type === 'bars') continue;
      const color = resolveColor(s.color);
      if (s.type !== 'points') {
        ctx.beginPath();
        let pen = false;
        for (let i = 0; i < n; i++) {
          const v = s.y[i];
          if (!finite(v)) { pen = false; continue; }
          if (pen) ctx.lineTo(xp(i), yp(v)); else ctx.moveTo(xp(i), yp(v));
          pen = true;
        }
        ctx.lineWidth = 2;
        ctx.lineJoin = 'round';
        ctx.lineCap = 'round';
        ctx.strokeStyle = color;
        ctx.stroke();
      }
    }
    for (const s of o.series) {
      if (s.type === 'bars') continue;
      const color = resolveColor(s.color);
      if (!(showMarkers || s.type === 'points')) continue;
      for (let i = 0; i < n; i++) {
        const v = s.y[i];
        if (finite(v)) drawMarker(ctx, s.shape || 'circle', xp(i), yp(v), 3.5, color, tk.surface, s.hollow);
      }
    }

    // a position singled out by the caller (the selected cell)
    if (finite(o.mark) && o.mark >= 0 && o.mark < n) {
      const x = xp(o.mark);
      ctx.fillStyle = tk.text;
      ctx.beginPath();
      ctx.moveTo(x - 5, padT + ph + 1); ctx.lineTo(x + 5, padT + ph + 1); ctx.lineTo(x, padT + ph - 5);
      ctx.closePath();
      ctx.fill();
    }

    // names at the line ends (see above for when)
    if (ends.length) {
      ctx.textAlign = 'left';
      ctx.textBaseline = 'middle';
      ctx.fillStyle = tk.text2;
      for (const e of ends) ctx.fillText(e.s.name, xp(e.i) + 10, e.y);
    }

    // hover: a hairline at the nearest position, markers lifted
    if (this.hover >= 0 && this.hover < n) {
      const x = xp(this.hover);
      hairline(ctx, x, padT, x, padT + ph, tk.axis);
      for (const s of o.series) {
        if (s.type === 'bars') continue;
        const v = s.y[this.hover];
        if (finite(v)) drawMarker(ctx, s.shape || 'circle', x, yp(v), 5, resolveColor(s.color), tk.surface, s.hollow);
      }
    }
  }

  nearest(clientX) {
    const g = this.geom;
    if (!g || !g.n) return -1;
    const x = clientX - this.canvas.getBoundingClientRect().left;
    let best = -1;
    let bd = Infinity;
    for (let i = 0; i < g.n; i++) { const d = Math.abs(g.xp(i) - x); if (d < bd) { bd = d; best = i; } }
    return best;
  }

  tipFor(i, cx, cy) {
    const o = this.o;
    const rows = o.series.map((s) => ({ key: seriesKey(s.color, s.shape || 'circle', s.type !== 'points' && s.type !== 'bars'), value: this.yText(s.y[i]) + (o.unit ? ' ' + o.unit : ''), name: s.name }));
    const head = (o.xLabel ? o.xLabel + ' ' : '') + this.xText(i);
    showTip(cx, cy, tipRows(head, rows));
  }

  onMove(e) {
    const i = this.nearest(e.clientX);
    if (i < 0) return;
    if (i !== this.hover) { this.hover = i; this.draw(); }
    this.tipFor(i, e.clientX, e.clientY);
  }

  onKey(e) {
    if (!this.n) return;
    if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') {
      e.preventDefault();
      const d = e.key === 'ArrowRight' ? 1 : -1;
      this.hover = Math.min(this.n - 1, Math.max(0, (this.hover < 0 ? (d > 0 ? -1 : this.n) : this.hover) + d));
      this.draw();
      const r = this.canvas.getBoundingClientRect();
      this.tipFor(this.hover, r.left + this.geom.xp(this.hover), r.top + this.geom.padT + 20);
    } else if (e.key === 'Escape') {
      this.hover = -1; hideTip(); this.draw();
    } else if (e.key === 'Enter' && this.hover >= 0 && this.o.onPick) {
      this.o.onPick(this.hover);
    }
  }
}

// TimePanels: a stack of small charts over one shared time axis, one panel
// per quantity (never two scales in one panel). Drag to zoom, double-click
// to reset, arrow keys move the cursor. The value of every series at the
// cursor is printed in the panel's heading, so nothing depends on hovering.
export class TimePanels {
  constructor(host, opts) {
    this.host = host;
    this.o = { panelHeight: 92, ...(opts || {}) };
    this.bar = h('div', { class: 'row small muted', style: { marginBottom: '4px' } });
    this.body = h('div', { tabindex: 0, style: { outline: 'none' } });
    add(host, [this.bar, this.body]);
    this.time = [];
    this.gap = [];
    this.panels = [];
    this.view = null;
    this.range = null;
    this.cursor = -1;
    this.drag = null;
    this.body.addEventListener('keydown', (e) => this.onKey(e));
    this.ro = new ResizeObserver(() => this.draw());
    this.ro.observe(host);
  }

  destroy() { this.ro.disconnect(); }

  setData(time, gap, panels, keepRange) {
    this.time = time || [];
    this.gap = gap || [];
    this.panels = panels;
    if (!keepRange || !this.range) this.range = this.time.length ? [this.time[0], this.time[this.time.length - 1]] : [0, 1];
    if (this.cursor >= this.time.length) this.cursor = -1;
    clear(this.body);
    this.view = panels.map((p, idx) => {
      const rd = h('span', { class: 'rd' });
      const head = h('div', { class: 'panel-head' },
        h('span', { class: 'nm', text: p.title }),
        p.units ? h('span', { class: 'muted small', text: p.units }) : null,
        p.series.length >= 2 ? h('span', { class: 'legend' }, p.series.map((s) => h('span', { class: 'key' }, seriesKey(s.color, s.shape || 'none'), s.name))) : null,
        p.note ? h('span', { class: 'muted small', text: p.note }) : null,
        rd);
      const base = h('canvas');
      const over = h('canvas', { style: { position: 'absolute', left: 0, top: 0, cursor: 'crosshair' } });
      const wrap = h('div', { class: 'chart' }, base, over);
      over.addEventListener('pointerdown', (e) => this.onDown(e, over));
      over.addEventListener('pointermove', (e) => this.onMove(e, over));
      over.addEventListener('pointerup', (e) => this.onUp(e, over));
      over.addEventListener('dblclick', () => this.reset());
      this.body.append(h('div', { class: 'panel' }, head, wrap));
      return { p, rd, base, over, last: idx === panels.length - 1 };
    });
    this.draw();
  }

  reset() {
    if (!this.time.length) return;
    this.range = [this.time[0], this.time[this.time.length - 1]];
    this.draw();
  }

  // focusAt zooms to a moment of the log and puts the cursor on it.
  focusAt(t, half = 10) {
    if (!this.time.length) return;
    const first = this.time[0];
    const last = this.time[this.time.length - 1];
    this.range = [Math.max(first, t - half), Math.min(last, t + half)];
    this.cursor = this.indexAt(t);
    this.draw();
  }

  indexAt(t) {
    const a = this.time;
    let lo = 0;
    let hi = a.length - 1;
    if (hi < 0) return -1;
    while (hi - lo > 1) { const m = (lo + hi) >> 1; if (a[m] <= t) lo = m; else hi = m; }
    return Math.abs(a[hi] - t) < Math.abs(a[lo] - t) ? hi : lo;
  }

  layout(w) {
    const padL = 54;
    const padR = 10;
    return { padL, padR, pw: Math.max(10, w - padL - padR) };
  }

  draw() {
    // Measured on the inner block: the host may be a padded card, and a
    // width that includes the padding would stretch the cursor layer past
    // the plot underneath it.
    const w = this.body.clientWidth || this.host.clientWidth;
    if (!w || !this.view) return;
    const full = this.time.length ? [this.time[0], this.time[this.time.length - 1]] : [0, 1];
    const zoomed = this.range[0] > full[0] + 1e-9 || this.range[1] < full[1] - 1e-9;
    clear(this.bar);
    add(this.bar, [
      h('span', { text: this.time.length ? `Showing ${fmtTime(this.range[0])} to ${fmtTime(this.range[1])} of ${fmtTime(full[1])}.` : 'No samples.' }),
      h('span', { text: 'Drag across a chart to zoom in; double-click to see everything.' }),
      zoomed ? h('button', { class: 'small', text: 'Show everything', on: { click: () => this.reset() } }) : null,
    ]);
    for (const v of this.view) this.drawPanel(v, w);
    this.drawOverlay();
  }

  drawPanel(v, w) {
    const tk = tokens();
    const H = this.o.panelHeight + (v.last ? 18 : 4);
    const ctx = setup(v.base, w, H);
    setup(v.over, w, H);
    v.over.style.width = w + 'px';
    const { padL, pw } = this.layout(w);
    const padT = 6;
    const ph = this.o.panelHeight - padT;
    const [t0, t1] = this.range;
    const i0 = Math.max(0, this.indexAt(t0) - 1);
    const i1 = Math.min(this.time.length - 1, this.indexAt(t1) + 1);
    let lo = Infinity;
    let hi = -Infinity;
    for (const s of v.p.series) {
      for (let i = i0; i <= i1; i++) { const y = s.y[i]; if (finite(y)) { if (y < lo) lo = y; if (y > hi) hi = y; } }
    }
    if (!Number.isFinite(lo)) { lo = 0; hi = 1; }
    if (finite(v.p.minSpan) && hi - lo < v.p.minSpan) { const mid = (hi + lo) / 2; lo = mid - v.p.minSpan / 2; hi = mid + v.p.minSpan / 2; }
    if (lo === hi) { lo -= 1; hi += 1; }
    const pad = (hi - lo) * 0.1;
    lo -= pad; hi += pad;
    const { ticks, step } = niceTicks(lo, hi, 3);
    const tf = tickFormat(step);
    const xp = (t) => padL + ((t - t0) / (t1 - t0 || 1)) * pw;
    const yp = (y) => padT + (1 - (y - lo) / (hi - lo)) * ph;
    v.geom = { xp, yp, padL, pw, padT, ph, t0, t1 };
    // readouts carry one more decimal than the axis ticks
    const rdDec = Math.min(4, Math.max(0, -Math.floor(Math.log10(step) + 1e-9)) + 1);
    v.readFmt = (y) => y.toFixed(rdDec);

    ctx.textAlign = 'right';
    ctx.textBaseline = 'middle';
    ctx.fillStyle = tk.text2;
    for (const t of ticks) {
      const y = yp(t);
      hairline(ctx, padL, y, padL + pw, y, tk.grid);
      ctx.fillText(tf(t), padL - 8, y);
    }
    if (lo < 0 && hi > 0) hairline(ctx, padL, yp(0), padL + pw, yp(0), tk.axis);
    hairline(ctx, padL, padT + ph, padL + pw, padT + ph, tk.axis);
    if (v.last) {
      const xt = niceTicks(t0, t1, Math.max(3, Math.floor(pw / 110)));
      ctx.textAlign = 'center';
      ctx.textBaseline = 'top';
      for (const t of xt.ticks) ctx.fillText(fmtTime(t), xp(t), padT + ph + 5);
    }

    ctx.save();
    ctx.beginPath();
    ctx.rect(padL, 0, pw, H);
    ctx.clip();
    const count = i1 - i0 + 1;
    for (const s of v.p.series) {
      ctx.beginPath();
      ctx.lineWidth = s.width || 1.6;
      ctx.lineJoin = 'round';
      ctx.strokeStyle = resolveColor(s.color);
      if (count <= pw * 2.5) {
        let pen = false;
        for (let i = i0; i <= i1; i++) {
          const y = s.y[i];
          if (!finite(y) || (this.gap[i] && i > i0)) { pen = false; if (!finite(y)) continue; }
          if (pen) ctx.lineTo(xp(this.time[i]), yp(y)); else ctx.moveTo(xp(this.time[i]), yp(y));
          pen = true;
        }
      } else {
        // More samples than pixels: draw the range each pixel column covers.
        let i = i0;
        let pen = false;
        for (let px = 0; px < pw && i <= i1; px++) {
          const tEnd = t0 + ((px + 1) / pw) * (t1 - t0);
          let mn = Infinity;
          let mx = -Infinity;
          let first = NaN;
          let last = NaN;
          let broken = false;
          while (i <= i1 && this.time[i] <= tEnd) {
            const y = s.y[i];
            if (this.gap[i]) broken = true;
            if (finite(y)) { if (Number.isNaN(first)) first = y; last = y; if (y < mn) mn = y; if (y > mx) mx = y; }
            i++;
          }
          if (Number.isNaN(first)) { pen = false; continue; }
          const x = padL + px + 0.5;
          if (pen && !broken) ctx.lineTo(x, yp(first)); else ctx.moveTo(x, yp(first));
          ctx.lineTo(x, yp(mn));
          ctx.lineTo(x, yp(mx));
          ctx.lineTo(x, yp(last));
          pen = true;
        }
      }
      ctx.stroke();
    }
    ctx.restore();
  }

  drawOverlay() {
    if (!this.view) return;
    const tk = tokens();
    for (const v of this.view) {
      const g = v.geom;
      if (!g) continue;
      const w = v.over.clientWidth || this.body.clientWidth || this.host.clientWidth;
      const H = parseFloat(v.over.style.height) || this.o.panelHeight;
      const ctx = setup(v.over, w, H);
      if (this.drag && this.drag.x1 !== null) {
        const a = Math.min(this.drag.x0, this.drag.x1);
        const b = Math.max(this.drag.x0, this.drag.x1);
        ctx.fillStyle = cssVar('--accent-wash');
        ctx.fillRect(a, g.padT, b - a, g.ph);
      }
      clear(v.rd);
      if (this.cursor >= 0 && this.cursor < this.time.length) {
        const t = this.time[this.cursor];
        if (t >= g.t0 && t <= g.t1) {
          const x = g.xp(t);
          hairline(ctx, x, g.padT, x, g.padT + g.ph, tk.text2);
          for (const s of v.p.series) {
            const y = s.y[this.cursor];
            if (finite(y)) drawMarker(ctx, s.shape && s.shape !== 'none' ? s.shape : 'circle', x, g.yp(y), 3.5, resolveColor(s.color), tk.surface);
          }
        }
        for (const s of v.p.series) {
          const y = s.y[this.cursor];
          v.rd.append(h('span', null, v.p.series.length >= 2 ? seriesKey(s.color, s.shape || 'none') : null, ' ', h('b', { text: finite(y) ? (s.format ? s.format(y) : v.readFmt ? v.readFmt(y) : fmtSig(y, 4)) : '–' })));
        }
        if (v === this.view[0]) v.rd.prepend(h('span', { class: 'muted', text: 'at ' + fmtTime(t) }));
      }
    }
    if (this.o.onCursor) this.o.onCursor(this.cursor);
  }

  timeAtX(v, clientX) {
    const g = v.geom;
    const x = clientX - v.over.getBoundingClientRect().left;
    const f = Math.min(1, Math.max(0, (x - g.padL) / g.pw));
    return { t: g.t0 + f * (g.t1 - g.t0), x: Math.min(g.padL + g.pw, Math.max(g.padL, x)) };
  }

  viewOf(canvas) { return this.view.find((v) => v.over === canvas); }

  onDown(e, canvas) {
    const v = this.viewOf(canvas);
    if (!v || !v.geom) return;
    canvas.setPointerCapture(e.pointerId);
    this.drag = { x0: this.timeAtX(v, e.clientX).x, x1: null, t0: this.timeAtX(v, e.clientX).t };
  }

  onMove(e, canvas) {
    const v = this.viewOf(canvas);
    if (!v || !v.geom) return;
    const at = this.timeAtX(v, e.clientX);
    if (this.drag) this.drag.x1 = at.x;
    this.cursor = this.indexAt(at.t);
    this.drawOverlay();
  }

  onUp(e, canvas) {
    const v = this.viewOf(canvas);
    const d = this.drag;
    this.drag = null;
    if (!v || !d) return;
    const at = this.timeAtX(v, e.clientX);
    if (d.x1 !== null && Math.abs(at.x - d.x0) > 6) {
      const a = Math.min(d.t0, at.t);
      const b = Math.max(d.t0, at.t);
      if (b - a > 0) this.range = [a, b];
      this.draw();
    } else {
      this.drawOverlay();
    }
    this.body.focus({ preventScroll: true });
  }

  onKey(e) {
    if (!this.time.length) return;
    const stepBy = (d) => {
      this.cursor = Math.min(this.time.length - 1, Math.max(0, (this.cursor < 0 ? this.indexAt(this.range[0]) : this.cursor) + d));
      const t = this.time[this.cursor];
      if (t < this.range[0] || t > this.range[1]) {
        const span = this.range[1] - this.range[0];
        this.range = [t - span / 2, t + span / 2];
        this.draw();
      } else this.drawOverlay();
    };
    if (e.key === 'ArrowRight') { e.preventDefault(); stepBy(e.shiftKey ? 10 : 1); }
    else if (e.key === 'ArrowLeft') { e.preventDefault(); stepBy(e.shiftKey ? -10 : -1); }
    else if (e.key === 'Home' || e.key === 'Escape') { e.preventDefault(); this.reset(); }
  }
}

// A sparkline for a stat tile: recent history in the neutral ink.
export function sparkline(canvas, values, color) {
  const w = canvas.clientWidth;
  const hgt = canvas.clientHeight || 28;
  if (!w) return;
  const ctx = setup(canvas, w, hgt);
  let lo = Infinity;
  let hi = -Infinity;
  for (const v of values) if (finite(v)) { lo = Math.min(lo, v); hi = Math.max(hi, v); }
  if (!Number.isFinite(lo)) return;
  // A reading that only flickers by its last digit should look steady, so
  // the scale never zooms in further than a few percent of the value.
  const mid = (lo + hi) / 2;
  const span = Math.max(hi - lo, Math.abs(mid) * 0.08, 1e-6);
  if (span > hi - lo) { lo = mid - span / 2; hi = mid + span / 2; }
  ctx.beginPath();
  let pen = false;
  const n = values.length;
  for (let i = 0; i < n; i++) {
    const v = values[i];
    if (!finite(v)) { pen = false; continue; }
    const x = 2 + (i / Math.max(1, n - 1)) * (w - 8);
    const y = 3 + (1 - (v - lo) / (hi - lo)) * (hgt - 6);
    if (pen) ctx.lineTo(x, y); else ctx.moveTo(x, y);
    pen = true;
  }
  ctx.lineWidth = 1.5;
  ctx.lineJoin = 'round';
  ctx.strokeStyle = resolveColor(color || '--measured');
  ctx.stroke();
  for (let i = n - 1; i >= 0; i--) {
    if (finite(values[i])) {
      const x = 2 + (i / Math.max(1, n - 1)) * (w - 8);
      const y = 3 + (1 - (values[i] - lo) / (hi - lo)) * (hgt - 6);
      drawMarker(ctx, 'circle', x, y, 2.5, cssVar('--text'), cssVar('--surface'));
      break;
    }
  }
}
