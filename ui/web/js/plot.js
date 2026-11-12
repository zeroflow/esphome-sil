// The scope screens: one uPlot per port panel, drawn from the samples the server sent. Instances and
// rings live in this module's scope, never in the store state (uPlot would be wrapped, copied or
// compared by anything that watches the state; Research Pitfall 9). Samples are appended in the
// caller's message handler, so a hidden tab loses nothing; drawing happens in requestAnimationFrame,
// at most 20 times a second, and once when the tab becomes visible.
//
// The screen shows what the API reported and nothing else: the x range is the last 60 s of sim time
// ending at the newest sample, the RPM axis is 0..max_rpm of the plugged fan and the duty axis
// 0..100 (nothing autoscales), a null value is a gap, and no point is resampled, smoothed or
// interpolated. Each scope draws three traces: the shaft RPM (solid), the duty (dashed, stepped)
// and the tach RPM, what the firmware's tach counting reads, as a stepped dimmer line in the port
// colour on the RPM scale. A tach value above max_rpm (quantisation, ripple) is clipped by the plot
// area, never rescaled (Research Pitfall 7). This module derives no gap from sample timing.
//
// Fault marks (D-18, D-19): each scope also shows when a fault was active, as a translucent wash, one
// lane strip per fault group and flags on the top edge. The marks are server data only: they come from
// `fault` events and from the history's faults and faults_at_start, never from rpm, key presses,
// replies or page-side timing. Like the rings they live in module scope, not in any reactive state.
import { Ring } from "./ring.js";

export const WINDOW_S = 60;
export const SAMPLE_S = 0.1;
export const RING_CAP = 620;
export const RING_SLACK = 64;

const DRAW_MIN_MS = 50;
const GRID = "#20252b";
const CENTER = "#2e343b";
const FALLBACK_COLOR = "#9aa1a9";
const FAULT_FALLBACK = "#b48cff";
// The fault marks: the history window of the join (62 s, like app.js), the wash alpha per active group,
// the lane strip alpha, and the sizes in CSS px (scaled by devicePixelRatio when drawn).
const MARK_KEEP_S = 62;
const WASH_ALPHA = 0.06;
const LANE_ALPHA = 0.6;
const LANE_H = 6;
const LANE_GAP = 2;
const FLAG_W = 8;
const FLAG_H = 6;
const FLAG_ROW_H = 16;
const MIN_SPAN = 2;
const FLAG_FONT_FAMILY = "system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif";
const AXIS_FONT = "12px system-ui, -apple-system, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif";

const WAITING_BODY = (port) =>
  "The simulator has not reported port " + port + " yet. The trace starts with the first sample; nothing to do.";
const CONNECTING_BODY = "Connecting to the simulator. This screen fills when the first snapshot arrives.";

// rings: port -> Ring. A ring exists as soon as a sample for the port arrives, whether or not the
// panel is on the page yet.
const rings = new Map();
// fanMax: port -> max_rpm of the plugged fan, or null while unknown.
const fanMax = new Map();
// scopes: panel element -> scope {panel, port, u, observer, maxRpm}.
const scopes = new Map();

// marks: port -> {intervals: [{group, kind, t0, t1 | null}], flags: [{t, kind, group, action}]}, in sim
// seconds; t1 null is an interval still open. Flags are in arrival (seq) order. Labels are not stored:
// they are looked up in the catalog when read or drawn, so a catalog that arrives late relabels them.
const marks = new Map();
// catalog: kind -> {label, group} of the fault catalog, or null while it is unknown or failed to load.
let catalog = null;
// catalogGroups: the catalog's groups in order of first appearance (the lane order).
let catalogGroups = [];
// seenGroups: the groups seen in fault events in order of first appearance (the lane order when there is no
// catalog, and after the catalog's groups for a group it does not know).
let seenGroups = [];
// marksLoading is true between a (re)connect's snapshot and its history reply: the scopes draw no marks.
let marksLoading = false;

let linkState = "connecting";
let scheduled = false;
let lastDraw = -Infinity;
let listening = false;

function ringOf(port) {
  let r = rings.get(port);
  if (r === undefined) {
    r = new Ring(RING_CAP, RING_SLACK);
    rings.set(port, r);
  }
  return r;
}

// ringFor is the ring of a port (created empty when there is none); tests read it.
export function ringFor(port) {
  return ringOf(port);
}

function scopeOfPort(port) {
  for (const sc of scopes.values()) {
    if (sc.port === port) {
      return sc;
    }
  }
  return null;
}

// scopeFor is the uPlot instance of a port's scope, or null before the panel exists. Tests read it.
export function scopeFor(port) {
  const sc = scopeOfPort(port);
  return sc === null ? null : sc.u;
}

function portOf(panel) {
  const n = Number(panel.dataset.port);
  return Number.isInteger(n) ? n : 0;
}

function channelColor(panel) {
  const v = getComputedStyle(panel).getPropertyValue("--ch").trim();
  return v === "" ? FALLBACK_COLOR : v;
}

// withAlpha is "#rrggbb" as rgba(r, g, b, a); any other text is returned unchanged.
function withAlpha(color, alpha) {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(color);
  if (m === null) {
    return color;
  }
  return "rgba(" + parseInt(m[1], 16) + ", " + parseInt(m[2], 16) + ", " + parseInt(m[3], 16) + ", " + alpha + ")";
}

// tmaxOf is the newest sample's sim time in seconds (the right edge of the screen).
function tmaxOf(ring) {
  return ring.xs.length === 0 ? 0 : ring.xs[ring.xs.length - 1];
}

// emptyBody is the dim line under the heading of an empty screen.
function emptyBody(port) {
  return linkState === "connecting" ? CONNECTING_BODY : WAITING_BODY(port);
}

// paintEmpty shows or hides the empty-state text of one scope: visible until the port's first
// non-null sample; the body says "connecting" while LINK is CONNECTING.
function paintEmpty(sc) {
  const box = sc.panel.querySelector(".scope .empty");
  if (box === null) {
    return;
  }
  const body = box.querySelector(".empty-body");
  const text = emptyBody(sc.port);
  if (body !== null && body.textContent !== text) {
    body.textContent = text;
  }
  box.hidden = ringOf(sc.port).seen;
}

// ---- fault marks -------------------------------------------------------------------------------

function marksOf(port) {
  let m = marks.get(port);
  if (m === undefined) {
    m = { intervals: [], flags: [] };
    marks.set(port, m);
  }
  return m;
}

// setFaultCatalog gives the scopes the fault catalog (the `kinds` of GET /api/v1/faults), or null when it
// could not be loaded: flag labels then fall back to the kind uppercased and the lanes to one per group
// seen in the events.
export function setFaultCatalog(kinds) {
  if (Array.isArray(kinds)) {
    catalog = new Map();
    catalogGroups = [];
    for (const k of kinds) {
      catalog.set(k.kind, { label: typeof k.label === "string" && k.label !== "" ? k.label : String(k.kind).toUpperCase(), group: k.group });
      if (!catalogGroups.includes(k.group)) {
        catalogGroups.push(k.group);
      }
    }
  } else {
    catalog = null;
    catalogGroups = [];
  }
  for (const sc of scopes.values()) {
    sc.dirty = true;
  }
  schedule(false);
}

function labelOf(kind) {
  const k = catalog === null ? undefined : catalog.get(kind);
  return k === undefined ? String(kind).toUpperCase() : k.label;
}

// laneOrder is the groups top to bottom: the catalog's, then any group only the events named.
function laneOrder() {
  const out = catalogGroups.slice();
  for (const g of seenGroups) {
    if (!out.includes(g)) {
      out.push(g);
    }
  }
  return out;
}

function noteGroup(group) {
  if (typeof group === "string" && group !== "" && !seenGroups.includes(group)) {
    seenGroups.push(group);
  }
}

// foldFault applies one fault event to the marks of its port: a set opens an interval and a flag, an
// update a flag, a clear closes the open interval of that kind and adds a flag.
function foldFault(frame) {
  if (!Number.isInteger(frame.port) || typeof frame.id !== "string") {
    return;
  }
  const k = catalog === null ? undefined : catalog.get(frame.id);
  const group = typeof frame.group === "string" && frame.group !== "" ? frame.group : k === undefined ? "" : k.group;
  const t = frame.t / 1e6;
  const m = marksOf(frame.port);
  noteGroup(group);
  if (frame.action === "set") {
    if (!m.intervals.some((iv) => iv.kind === frame.id && iv.t1 === null)) {
      m.intervals.push({ group, kind: frame.id, t0: t, t1: null });
    }
  } else if (frame.action === "clear") {
    const open = m.intervals.find((iv) => iv.kind === frame.id && iv.t1 === null);
    if (open !== undefined) {
      open.t1 = t;
    }
  } else if (frame.action !== "update") {
    return;
  }
  m.flags.push({ t, kind: frame.id, group, action: frame.action });
}

// pruneMarks drops what left the window of a port (its newest sample minus 62 s): closed intervals and flags
// older than that, and the start of an interval that began earlier is clipped to it.
function pruneMarks(port) {
  const m = marks.get(port);
  if (m === undefined) {
    return;
  }
  const ring = ringOf(port);
  if (ring.xs.length === 0) {
    return;
  }
  const bound = tmaxOf(ring) - MARK_KEEP_S;
  m.intervals = m.intervals.filter((iv) => iv.t1 === null || iv.t1 >= bound);
  for (const iv of m.intervals) {
    if (iv.t0 < bound) {
      iv.t0 = bound;
    }
  }
  m.flags = m.flags.filter((f) => f.t >= bound);
}

// pushFault adds one `fault` frame ({t, k, seq, port, id, group, action}) to the marks. It is called
// from the WebSocket message handler.
export function pushFault(frame) {
  foldFault(frame);
  if (Number.isInteger(frame.port)) {
    pruneMarks(frame.port);
    markDirty(frame.port);
  }
  schedule(false);
}

// setMarksLoading hides (true) or shows (false) the marks while a connection's history is on its way.
export function setMarksLoading(on) {
  if (on === marksLoading) {
    return;
  }
  marksLoading = on;
  for (const sc of scopes.values()) {
    sc.dirty = true;
  }
  schedule(false);
}

// marksFor is a deep copy of the marks of a port, for tests: intervals in time order, flags in seq
// order, with the labels of the catalog, and exactly what the window of the port still holds.
export function marksFor(port) {
  pruneMarks(port);
  const m = marksOf(port);
  const byTime = (a, b) => a.t0 - b.t0 || (a.group < b.group ? -1 : a.group > b.group ? 1 : a.kind < b.kind ? -1 : a.kind > b.kind ? 1 : 0);
  return {
    intervals: m.intervals
      .map((iv) => ({ group: iv.group, kind: iv.kind, label: labelOf(iv.kind), t0: iv.t0, t1: iv.t1 }))
      .sort(byTime),
    flags: m.flags.map((f) => ({ t: f.t, kind: f.kind, group: f.group, action: f.action, label: labelOf(f.kind) })),
  };
}

// markSizes is the number of intervals and flags the scopes hold over all ports, as stored (nothing is pruned
// by reading it), for the soak test.
export function markSizes() {
  let intervals = 0;
  let flags = 0;
  for (const m of marks.values()) {
    intervals += m.intervals.length;
    flags += m.flags.length;
  }
  return { intervals, flags };
}

// faultMarkBoxes is a copy of the boxes the last draw of a port's scope used, in CSS px on the canvas:
// lanes {group, kind, x0, x1, y, h} and flags {x, label, labelDrawn, action, kind}, flags in seq order.
export function faultMarkBoxes(port) {
  const sc = scopeOfPort(port);
  return sc === null ? { lanes: [], flags: [] } : JSON.parse(JSON.stringify(sc.boxes));
}

function faultColor() {
  const v = getComputedStyle(document.documentElement).getPropertyValue("--fault").trim();
  return v === "" ? FAULT_FALLBACK : v;
}

// span is the canvas-px extent of an interval, clipped to the plot area and at least 2 CSS px wide;
// null when it lies wholly before the window.
function span(u, t0, t1, dpr) {
  const { left, width } = u.bbox;
  const right = left + width;
  const xmin = u.scales.x.min;
  if (t1 < xmin) {
    return null;
  }
  const clamp = (x) => Math.min(Math.max(x, left), right);
  let x0 = clamp(u.valToPos(Math.max(t0, xmin), "x", true));
  let x1 = clamp(u.valToPos(t1, "x", true));
  const minw = MIN_SPAN * dpr;
  if (x1 - x0 < minw) {
    x1 = x0 + minw;
    if (x1 > right) {
      x1 = right;
      x0 = right - minw;
    }
  }
  return { x0, x1 };
}

// drawLanes draws the wash and the lane strips under the traces (drawAxes hook) and records the lane boxes.
function drawLanes(sc, u) {
  sc.boxes.lanes = [];
  if (marksLoading) {
    return;
  }
  const m = marks.get(sc.port);
  if (m === undefined || m.intervals.length === 0) {
    return;
  }
  const dpr = globalThis.devicePixelRatio || 1;
  const { left, top, width, height } = u.bbox;
  const color = faultColor();
  const tmax = tmaxOf(ringOf(sc.port));
  const order = laneOrder();
  const laneH = LANE_H * dpr;
  const gap = LANE_GAP * dpr;
  const ctx = u.ctx;
  ctx.save();
  ctx.beginPath();
  ctx.rect(left, top, width, height);
  ctx.clip();
  const spans = [];
  for (const iv of m.intervals) {
    const sp = span(u, iv.t0, iv.t1 === null ? tmax : iv.t1, dpr);
    if (sp !== null) {
      spans.push({ iv, sp });
    }
  }
  ctx.fillStyle = withAlpha(color, WASH_ALPHA);
  for (const { sp } of spans) {
    ctx.fillRect(sp.x0, top, sp.x1 - sp.x0, height);
  }
  ctx.fillStyle = withAlpha(color, LANE_ALPHA);
  for (const { iv, sp } of spans) {
    const idx = order.indexOf(iv.group);
    if (idx < 0) {
      continue;
    }
    const y = top + height - (order.length - idx) * laneH - (order.length - idx - 1) * gap;
    ctx.fillRect(sp.x0, y, sp.x1 - sp.x0, laneH);
    sc.boxes.lanes.push({ group: iv.group, kind: iv.kind, x0: sp.x0 / dpr, x1: sp.x1 / dpr, y: y / dpr, h: laneH / dpr });
  }
  ctx.restore();
}

// drawFlags draws the triangles on the top edge and their labels over the traces (draw hook) and records the
// flag boxes. Labels are placed newest first; one that would overlap a placed label is dropped, its
// triangle stays. A flag older than the window (the marks keep MARK_KEEP_S, the scope shows WINDOW_S) is an
// event that is off screen: it is neither drawn nor boxed, unlike an interval's start, which is clipped.
function drawFlags(sc, u) {
  sc.boxes.flags = [];
  if (marksLoading) {
    return;
  }
  const m = marks.get(sc.port);
  if (m === undefined || m.flags.length === 0) {
    return;
  }
  const dpr = globalThis.devicePixelRatio || 1;
  const { left, top, width, height } = u.bbox;
  const color = faultColor();
  const ctx = u.ctx;
  const xmin = u.scales.x.min;
  ctx.save();
  ctx.beginPath();
  ctx.rect(left, top, width, height);
  ctx.clip();
  ctx.fillStyle = color;
  ctx.strokeStyle = color;
  ctx.lineWidth = Math.max(1, Math.round(dpr));
  ctx.font = "600 " + 12 * dpr + "px " + FLAG_FONT_FAMILY;
  ctx.textBaseline = "middle";
  const boxes = [];
  const placed = [];
  for (let i = m.flags.length - 1; i >= 0; i--) {
    const f = m.flags[i];
    if (f.t < xmin) {
      continue;
    }
    const x = u.valToPos(f.t, "x", true);
    const label = labelOf(f.kind) + (f.action === "clear" ? "×" : "");
    const lx = x + (FLAG_W / 2 + 4) * dpr;
    const lw = ctx.measureText(label).width;
    const drawn = !placed.some((p) => lx < p.x1 && p.x0 < lx + lw);
    const y0 = top + dpr;
    ctx.beginPath();
    ctx.moveTo(x - (FLAG_W / 2) * dpr, y0);
    ctx.lineTo(x + (FLAG_W / 2) * dpr, y0);
    ctx.lineTo(x, y0 + FLAG_H * dpr);
    ctx.closePath();
    if (f.action === "update") {
      ctx.stroke();
    } else {
      ctx.fill();
    }
    if (drawn) {
      placed.push({ x0: lx, x1: lx + lw });
      ctx.fillText(label, lx, top + (FLAG_ROW_H / 2) * dpr);
    }
    boxes.push({ x: x / dpr, label, labelDrawn: drawn, action: f.action, kind: f.kind });
  }
  ctx.restore();
  // Walked newest first, the boxes are in seq order the way the tests and the doc of faultMarkBoxes read them.
  sc.boxes.flags = boxes.reverse();
}

function makeScope(panel, port) {
  const host = panel.querySelector(".scope .plot");
  const wrap = panel.querySelector(".scope");
  const sc = {
    panel,
    port,
    u: null,
    observer: null,
    maxRpm: fanMax.has(port) ? fanMax.get(port) : null,
    boxes: { lanes: [], flags: [] },
  };
  const ring = ringOf(port);
  const color = () => channelColor(panel);
  const dutyColor = () => withAlpha(color(), 0.7);
  const size = () => ({ width: Math.max(10, wrap.clientWidth - 2), height: Math.max(10, wrap.clientHeight - 2) });
  const known = () => typeof sc.maxRpm === "number" && sc.maxRpm > 0;
  const opts = {
    ...size(),
    padding: [6, 4, 6, 4],
    legend: { show: false },
    cursor: { show: false },
    scales: {
      x: { time: false, auto: false, range: () => [tmaxOf(ring) - WINDOW_S, tmaxOf(ring)] },
      rpm: { auto: false, range: () => [0, known() ? sc.maxRpm : 1] },
      duty: { auto: false, range: [0, 100] },
    },
    axes: [
      {
        scale: "x",
        size: 0,
        gap: 0,
        values: () => [],
        ticks: { show: false },
        border: { show: false },
        grid: { stroke: GRID, width: 1 },
        splits: (u, i, min, max) => Array.from({ length: 11 }, (_, k) => min + (k * (max - min)) / 10),
      },
      {
        scale: "rpm",
        size: 48,
        gap: 4,
        font: AXIS_FONT,
        stroke: color,
        ticks: { show: false },
        border: { show: false },
        grid: { stroke: GRID, width: 1 },
        splits: () => (known() ? [0, sc.maxRpm / 4, sc.maxRpm / 2, (sc.maxRpm * 3) / 4, sc.maxRpm] : []),
        values: (u, s) => s.map((v, i) => (i % 2 === 0 ? String(Math.round(v)) : "")),
      },
      {
        scale: "duty",
        side: 1,
        size: 36,
        gap: 4,
        font: AXIS_FONT,
        stroke: dutyColor,
        ticks: { show: false },
        border: { show: false },
        grid: { show: false },
        splits: () => [0, 25, 50, 75, 100],
        values: (u, s) => s.map((v, i) => (i % 2 === 0 ? String(v) : "")),
      },
    ],
    series: [
      {},
      { label: "RPM", scale: "rpm", show: known(), stroke: color, width: 2, spanGaps: false, points: { show: false } },
      {
        label: "DUTY",
        scale: "duty",
        stroke: color,
        width: 1,
        dash: [4, 4],
        spanGaps: false,
        points: { show: false },
        paths: globalThis.uPlot.paths.stepped({ align: 1 }),
      },
      {
        label: "TACH",
        scale: "rpm",
        show: known(),
        stroke: () => withAlpha(color(), 0.5),
        width: 1,
        spanGaps: false,
        points: { show: false },
        paths: globalThis.uPlot.paths.stepped({ align: 1 }),
      },
    ],
    hooks: {
      // The centre lines of the graticule, over the grid and under the traces.
      drawAxes: [
        (u) => {
          const { left, top, width, height } = u.bbox;
          const ctx = u.ctx;
          const lw = Math.max(1, Math.round(globalThis.devicePixelRatio || 1));
          ctx.save();
          ctx.strokeStyle = CENTER;
          ctx.lineWidth = lw;
          ctx.beginPath();
          const x = Math.round(left + width / 2) + 0.5;
          const y = Math.round(top + height / 2) + 0.5;
          ctx.moveTo(x, top);
          ctx.lineTo(x, top + height);
          ctx.moveTo(left, y);
          ctx.lineTo(left + width, y);
          ctx.stroke();
          ctx.restore();
        },
        (u) => drawLanes(sc, u),
      ],
      draw: [(u) => drawFlags(sc, u)],
    },
  };
  sc.u = new globalThis.uPlot(opts, [ring.xs, ring.rpm, ring.duty, ring.tach], host);
  sc.observer = new ResizeObserver(() => {
    const s = size();
    if (sc.u.width !== s.width || sc.u.height !== s.height) {
      sc.u.setSize(s);
    }
  });
  sc.observer.observe(wrap);
  return sc;
}

function destroyScope(sc) {
  sc.observer.disconnect();
  sc.u.destroy();
}

// initScopes makes a uPlot for every panel of `panels` (an iterable of .port elements carrying
// data-port) that has none, and drops the scopes of panels that left the page. It is idempotent.
export function initScopes(panels) {
  ensureListeners();
  const live = new Set(panels);
  for (const [panel, sc] of scopes) {
    if (!live.has(panel)) {
      destroyScope(sc);
      scopes.delete(panel);
    }
  }
  for (const panel of live) {
    const port = portOf(panel);
    const have = scopes.get(panel);
    if (have === undefined) {
      const sc = makeScope(panel, port);
      scopes.set(panel, sc);
      paintEmpty(sc);
      sc.dirty = true;
    } else if (have.port !== port) {
      have.port = port;
      paintEmpty(have);
      have.dirty = true;
    }
  }
  if ([...scopes.values()].some((sc) => sc.dirty)) {
    schedule(false);
  }
}

// setLink tells the scopes the link state (connecting, live or retrying): the empty-state body of
// a screen without a sample says "connecting" while the page has no snapshot yet.
export function setLink(next) {
  if (next === linkState) {
    return;
  }
  linkState = next;
  for (const sc of scopes.values()) {
    paintEmpty(sc);
  }
}

// setFanMax fixes the RPM axis of a port at 0..max (the plugged fan's max_rpm); null when the fan
// is unknown, which hides the RPM and TACH traces and the labels rather than guess a scale. The scale is set
// only when the value changed.
export function setFanMax(port, max) {
  const next = typeof max === "number" && max > 0 ? max : null;
  if (fanMax.has(port) && fanMax.get(port) === next) {
    return;
  }
  fanMax.set(port, next);
  const sc = scopeOfPort(port);
  if (sc === null) {
    return;
  }
  const was = sc.maxRpm;
  sc.maxRpm = next;
  if (next === null) {
    sc.u.setSeries(1, { show: false });
    sc.u.setSeries(3, { show: false });
    return;
  }
  sc.u.setScale("rpm", { min: 0, max: next });
  if (was === null) {
    sc.u.setSeries(1, { show: true });
    sc.u.setSeries(3, { show: true });
  }
}

// markDirty asks for a redraw of every scope whose port has new points.
function markDirty(port) {
  const sc = scopeOfPort(port);
  if (sc !== null) {
    sc.dirty = true;
  }
}

function appendSample(frame) {
  const gap = frame.gap === true;
  for (const e of Array.isArray(frame.v) ? frame.v : []) {
    if (!Number.isInteger(e.port)) {
      continue;
    }
    const ring = ringOf(e.port);
    const was = ring.seen;
    ring.push(frame.t, e.rpm, e.duty, gap, e.tach);
    if (!was && ring.seen) {
      const sc = scopeOfPort(e.port);
      if (sc !== null) {
        paintEmpty(sc);
      }
    }
    markDirty(e.port);
  }
}

// pushSample adds one `sample` frame ({t, k, seq, v: [{port, duty, rpm, tach}], gap?}) to the rings. It
// is called from the WebSocket message handler.
export function pushSample(frame) {
  appendSample(frame);
  schedule(false);
}

// loadHistory replaces the rings and the marks with a GET /api/v1/history result (a reconnect never
// merges two epochs): the samples, one open interval per fault active at the window start (from its own
// time, clipped to the window when drawn) and then the fault events of the window folded in order.
export function loadHistory(result) {
  resetScopes();
  for (const s of Array.isArray(result.samples) ? result.samples : []) {
    appendSample(s);
  }
  for (const e of Array.isArray(result.faults_at_start) ? result.faults_at_start : []) {
    if (Number.isInteger(e.port) && typeof e.id === "string") {
      noteGroup(e.group);
      marksOf(e.port).intervals.push({ group: e.group, kind: e.id, t0: e.t / 1e6, t1: null });
    }
  }
  for (const e of Array.isArray(result.faults) ? result.faults : []) {
    foldFault(e);
  }
  for (const port of marks.keys()) {
    pruneMarks(port);
    markDirty(port);
  }
  marksLoading = false;
  schedule(false);
}

// resetScopes forgets every point and every mark of every port; the screens show their empty state again.
export function resetScopes() {
  for (const ring of rings.values()) {
    ring.clear();
  }
  marks.clear();
  seenGroups = [];
  marksLoading = false;
  for (const sc of scopes.values()) {
    paintEmpty(sc);
    sc.dirty = true;
  }
  schedule(false);
}

function drawDirty() {
  for (const sc of scopes.values()) {
    if (sc.dirty) {
      sc.dirty = false;
      pruneMarks(sc.port);
      const ring = ringOf(sc.port);
      sc.u.setData([ring.xs, ring.rpm, ring.duty, ring.tach]);
    }
  }
}

// stale is true while the link is lost after having been live: the scopes keep their last picture
// and draw nothing until the link is back.
let stale = false;

// setStale freezes (true) or thaws (false) the scopes. Thawing redraws what is pending.
export function setStale(next) {
  if (next === stale) {
    return;
  }
  stale = next;
  if (!stale) {
    schedule(true);
  }
}

function onFrame(ts) {
  scheduled = false;
  if (stale) {
    return;
  }
  if (ts - lastDraw < DRAW_MIN_MS) {
    schedule(false);
    return;
  }
  lastDraw = ts;
  drawDirty();
}

function schedule(force) {
  if (force) {
    lastDraw = -Infinity;
  }
  if (scheduled) {
    return;
  }
  scheduled = true;
  requestAnimationFrame(onFrame);
}

function ensureListeners() {
  if (listening) {
    return;
  }
  listening = true;
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") {
      for (const sc of scopes.values()) {
        sc.dirty = true;
      }
      schedule(true);
    }
  });
}
