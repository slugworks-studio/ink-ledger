// The glassware. Every height in these drawings is a true level.
import {svg} from './base.js?v=@VERSION@';

// What the ink looks like in the glass, and a darker line for its surface.
export const inks = {black: ['#22242c', '#000'], photoblack: ['#2d2a38', '#000'], matteblack: ['#3a3a3d', '#111'], gray: ['#8b8e95', '#5c5f66'], lightgray: ['#b9bcc2', '#7f838a'],
  cyan: ['#00a3da', '#006f9b'], lightcyan: ['#86d3ee', '#3a9cc0'], magenta: ['#dc2a7f', '#9b0d52'], lightmagenta: ['#f29ac4', '#c0558a'], yellow: ['#ffd400', '#b48f00'],
  red: ['#d8322b', '#8f1511'], blue: ['#2f56b5', '#17336f'], green: ['#2f9a55', '#14602f'], orange: ['#f47b20', '#ab4b05'], white: ['#f4f4f0', '#a9a9a2'], clear: ['#e6eef0', '#93a4a9'],
  waste: ['#7a6a5c', '#4a3e34'], none: ['#6f7f8f', '#434f5b']};
const line = '#1c2340', glass = {fill: 'none', stroke: line, 'stroke-width': 2, 'stroke-linejoin': 'round', 'stroke-linecap': 'round'};
let nth = 0;

export const shape = s => s.kind === 'paper' ? 'tray' : s.kind === 'waste' ? 'jar' : ['ink', 'toner', 'developer', 'ribbon', 'other', 'staples'].includes(s.kind) ? 'glass' : 'roll';

// W and H are the drawing, x0 to x1 the inside of the vessel, top and foot the
// heights of a full and an empty one.
export const box = tall => ({W: 100, H: tall, top: 30, foot: tall - 16});
const inside = {glass: [8, 46], jar: [4, 50], roll: [10, 44], tray: [3, 53]};

/* vessel draws one supply.
   s      the supply
   from   the level it was drawn at before, so that it can move from there
   marks  [{level, text}] where today's use will have the surface on a date */
export function vessel(s, tall, marks, from) {
  const {W, H, top, foot} = box(tall), kind = shape(s), [x0, x1] = inside[kind], id = 'v' + ++nth;
  const fills = kind === 'jar'; // the only one that gets fuller
  const y = level => foot - (foot - top) * (fills ? 100 - level : level) / 100;
  const known = s.level >= 0, shown = known ? s.level : s.level === -3 ? 100 : 0;
  const [fill, edge] = inks[kind === 'jar' ? 'waste' : s.color] ?? inks.none;
  const out = svg('svg', {viewBox: `0 0 ${W} ${H}`, width: W, height: H, 'aria-hidden': 'true', class: 'vessel ' + kind});
  const defs = svg('defs', {}, svg('clipPath', {id}, vesselInside(kind, x0, x1, top, foot)));
  if (!known) defs.append(svg('pattern', {id: id + 'h', width: 7, height: 7, patternUnits: 'userSpaceOnUse', patternTransform: 'rotate(45)'}, svg('path', {d: 'M0 0V7', stroke: s.level === -3 ? edge : '#8b90a3', 'stroke-width': 2.4})));
  out.append(defs);

  const body = svg('g', {class: 'fill'});
  if (kind === 'tray' && known) {
    // A pile of sheets: one line for each, as far as lines can be told apart.
    const n = Math.round((foot - top) / 5 * shown / 100);
    for (let i = 0; i < n; i++) body.append(svg('path', {d: `M${x0 + 3 + (i * 7 % 3)} ${foot - 3 - i * 5}H${x1 - 3 - (i * 5 % 3)}`, stroke: '#c9ccd6', 'stroke-width': 3.6}), svg('path', {d: `M${x0 + 3 + (i * 7 % 3)} ${foot - 1 - i * 5}H${x1 - 3 - (i * 5 % 3)}`, stroke: '#7c8197', 'stroke-width': .8}));
  } else if (!known) {
    body.append(svg('rect', {x: x0, y: s.level === -3 ? top + 8 : top, width: x1 - x0, height: foot - top, fill: `url(#${id}h)`, opacity: s.level === -3 ? .75 : .3}));
  } else if (kind === 'roll') {
    // The coating that is left on the roller; above it the bare metal.
    out.append(svg('rect', {x: x0, y: top, width: x1 - x0, height: foot - top, fill: '#dfe1e7'}));
    body.append(svg('rect', {x: x0, y: 0, width: x1 - x0, height: foot - top + 4, fill: s.color && s.color !== 'black' ? fill : '#4f8f86'}));
  } else if (shown > 0 || (from ?? 0) > 0 && !fills || fills && shown < 100) {
    // A liquid stands a little higher where it touches the glass.
    const m = (x0 + x1) / 2, bands = s.color === 'tricolor' ? ['cyan', 'magenta', 'yellow'].map(c => inks[c][0]) : [fill];
    const w = (x1 - x0) / bands.length;
    bands.forEach((c, i) => body.append(svg('path', {d: `M${x0 + i * w} ${i ? 3 : -3}Q${i ? x0 + i * w + w / 2 : m} ${bands.length > 1 ? 3 : 5} ${x0 + (i + 1) * w} ${i === bands.length - 1 ? -3 : 3}V${foot - top + 8}H${x0 + i * w}Z`, fill: c})));
    body.append(svg('path', {class: 'skin', d: `M${x0} -3Q${m} 5 ${x1} -3`, fill: 'none', stroke: edge, 'stroke-width': 2.4, ...(s.guess && {'stroke-dasharray': '4 4'})}));
  }
  const moving = known && kind !== 'tray';
  if (moving) {
    body.style.transform = `translateY(${y(from ?? shown)}px)`;
    if (from != null && from !== shown) requestAnimationFrame(() => requestAnimationFrame(() => { body.style.transform = `translateY(${y(shown)}px)`; }));
  }
  out.append(svg('g', {'clip-path': `url(#${id})`}, svg('g', {class: 'sway'}, body)));
  outline(out, kind, x0, x1, top, foot, H);

  // A scale of tens, then the dates written on the glass.
  if (kind === 'glass' || kind === 'roll') for (let i = 1; i < 10; i++) out.append(svg('path', {d: `M${x1} ${y(i * 10)}h${i === 5 ? -11 : -6}`, stroke: line, 'stroke-width': 1.2, opacity: .55}));
  let last = Infinity;
  for (const k of marks) {
    const at = y(k.level);
    if (Math.abs(last - at) < 19 || at < 12 || at > H - 4) continue;
    last = at;
    out.append(svg('path', {d: `M${x1 - 3} ${at}h9`, stroke: line, 'stroke-width': 2.4}), svg('text', {x: x1 + 9, y: at + 5, class: 'date'}, k.text));
  }
  return out;
}

function vesselInside(kind, x0, x1, top, foot) {
  if (kind === 'jar') return svg('path', {d: `M${x0} ${foot - 6}V${top + 14}Q${x0} ${top - 2} ${x0 + 10} ${top - 4}H${x1 - 10}Q${x1} ${top - 2} ${x1} ${top + 14}V${foot - 6}Q${x1} ${foot} ${x1 - 7} ${foot}H${x0 + 7}Q${x0} ${foot} ${x0} ${foot - 6}Z`});
  if (kind === 'glass') return svg('path', {d: `M${x0} ${top - 12}H${x1}V${foot - 7}Q${x1} ${foot} ${x1 - 8} ${foot}H${x0 + 8}Q${x0} ${foot} ${x0} ${foot - 7}Z`});
  return svg('path', {d: `M${x0} ${top - 6}H${x1}V${foot}H${x0}Z`});
}

function outline(out, kind, x0, x1, top, foot, H) {
  const m = (x0 + x1) / 2;
  if (kind === 'glass') {
    // tube with lip and spout, neck, six-sided foot
    out.append(svg('path', {...glass, d: `M${x0 - 5} ${top - 19}L${x0} ${top - 11}V${foot - 7}Q${x0} ${foot} ${x0 + 8} ${foot}H${x1 - 8}Q${x1} ${foot} ${x1} ${foot - 7}V${top - 15}L${x1 + 3} ${top - 19}Z`}),
      svg('path', {d: `M${m - 6} ${foot}v5M${m + 6} ${foot}v5`, ...glass}), svg('path', {d: `M${x0 + 1} ${H - 1}L${x0 + 5} ${foot + 5}H${x1 - 5}L${x1 - 1} ${H - 1}Z`, fill: '#fff', stroke: line, 'stroke-width': 2, 'stroke-linejoin': 'round'}),
      svg('path', {d: `M${x0 + 6} ${top - 2}V${foot - 16}`, stroke: '#fff', 'stroke-width': 3, 'stroke-linecap': 'round', opacity: .55}));
  } else if (kind === 'jar') {
    // wide jar with a hose going in
    out.append(svg('path', {...glass, d: `M${x0} ${foot - 6}V${top + 14}Q${x0} ${top - 2} ${x0 + 10} ${top - 4}V${top - 12}H${x1 - 10}V${top - 4}Q${x1} ${top - 2} ${x1} ${top + 14}V${H - 7}Q${x1} ${H - 1} ${x1 - 7} ${H - 1}H${x0 + 7}Q${x0} ${H - 1} ${x0} ${H - 7}Z`}),
      svg('path', {...glass, 'stroke-width': 4, d: `M${m} ${top + 6}V${top - 16}Q${m} ${top - 25} ${m + 9} ${top - 25}H${x1 + 4}`}), svg('path', {d: `M${x0 + 8} ${top - 12}H${x1 - 8}`, ...glass, 'stroke-width': 5}));
  } else if (kind === 'roll') {
    out.append(svg('rect', {...glass, x: x0, y: top, width: x1 - x0, height: foot - top}), svg('path', {...glass, fill: '#fff', d: `M${x0 - 4} ${top}V${top - 7}H${x1 + 4}V${top}ZM${x0 - 4} ${foot}V${foot + 7}H${x1 + 4}V${foot}Z`}),
      svg('path', {d: `M${m} ${top - 7}v-11M${m} ${foot + 7}v8`, stroke: line, 'stroke-width': 8}), svg('path', {d: `M${x0 + 7} ${top + 6}V${foot - 6}`, stroke: '#fff', 'stroke-width': 3, opacity: .45}));
  } else {
    out.append(svg('path', {...glass, d: `M${x0} ${top - 4}V${H - 1}H${x1}V${top - 4}`, 'stroke-linejoin': 'miter', 'stroke-width': 3}));
  }
}

// blot is a drop of ink on blotting paper. Its area is the number of pages.
export function blot(radius, seed, attrs) {
  let r = (seed * 7919 + 13) % 233280;
  const rnd = () => (r = (r * 9301 + 49297) % 233280) / 233280;
  const n = 18, pts = [];
  let area = 0;
  for (let i = 0; i < n; i++) pts.push(1 + (rnd() - .5) * .26 + (rnd() > .84 ? .2 : 0));
  for (let i = 0; i < n; i++) area += pts[i] * pts[(i + 1) % n] * Math.sin(2 * Math.PI / n) / 2;
  const fit = radius * Math.sqrt(Math.PI / area), at = i => { const a = 2 * Math.PI * (i % n) / n; return [Math.cos(a) * pts[i % n] * fit, Math.sin(a) * pts[i % n] * fit]; };
  const mid = (p, q) => [(p[0] + q[0]) / 2, (p[1] + q[1]) / 2], f = p => p.map(v => v.toFixed(1)).join(' ');
  let d = 'M' + f(mid(at(0), at(1)));
  for (let i = 1; i <= n; i++) d += `Q${f(at(i))} ${f(mid(at(i), at(i + 1)))}`;
  const g = svg('g', {}, svg('path', {d: d + 'Z', ...attrs}));
  if (radius > 16) for (let i = 0; i < 2; i++) { const a = rnd() * 6.28, far = fit * (1.28 + rnd() * .22); g.append(svg('circle', {cx: (Math.cos(a) * far).toFixed(1), cy: (Math.sin(a) * far).toFixed(1), r: (1 + rnd() * 1.6).toFixed(1), ...attrs})); }
  return g;
}
