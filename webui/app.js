import {ask, toLogin, h, svg, languages, pickLanguage, remember, speaker, download, csv} from './base.js?v=@VERSION@';
import {words, colors, kinds} from './words.js?v=@VERSION@';
import {vessel, blot, shape} from './draw.js?v=@VERSION@';

// A short date may end in a full stop of its own; the sentence then needs no second one.
const talk = () => { const say = speaker(words, lang); return (k, v) => say(k, v).replace(/\.\.(?=\s|$)/g, '.'); };
const $ = id => document.getElementById(id), DAY = 864e5;
let lang = pickLanguage(), t = talk(), S = null, view = 'shelf', chosen = remember('printer'), book = null, scan = null, levels = {}, timer, stamp = '';

/* ---- numbers, dates, names ---- */
const fmt = {}, make = (k, f) => fmt[k + lang] ??= f();
const num = (n, most = 0) => make('n' + most, () => new Intl.NumberFormat(lang, {maximumFractionDigits: most})).format(n);
const pct = n => make('p', () => new Intl.NumberFormat(lang, {style: 'percent', maximumFractionDigits: 0})).format(n / 100);
// A day without a clock is read at noon, so that no time zone moves it.
const today = () => new Date(S.today + 'T12:00:00'), inDays = n => new Date(today().getTime() + n * DAY);
const day = d => make('d', () => new Intl.DateTimeFormat(lang, {day: 'numeric', month: 'short'})).format(d);
const dayYear = d => d.getFullYear() === today().getFullYear() ? day(d) : make('dy', () => new Intl.DateTimeFormat(lang, {day: 'numeric', month: 'short', year: 'numeric'})).format(d);
const near = d => Math.abs(d - today()) < 300 * DAY ? day(d) : dayYear(d);
const monthOf = (d, style = 'short') => make('m' + style, () => new Intl.DateTimeFormat(lang, {month: style})).format(d);
const moment = d => new Date(d).toDateString() === new Date(S.now).toDateString() ? make('t', () => new Intl.DateTimeFormat(lang, {hour: '2-digit', minute: '2-digit'})).format(new Date(d))
  : make('dt', () => new Intl.DateTimeFormat(lang, {day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit'})).format(new Date(d));
const iso = d => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
const coin = () => S.sample ? 'USD' : ownCoin(), ownCoin = () => S.settings.currency || ({ko: 'KRW', ja: 'JPY', de: 'EUR', fr: 'EUR', es: 'EUR', 'zh-CN': 'CNY', 'zh-HK': 'HKD'})[lang] || 'USD';
const money = (n, page) => {
  const base = make('c' + coin(), () => new Intl.NumberFormat(lang, {style: 'currency', currencyDisplay: 'narrowSymbol', currency: coin()}));
  const usual = base.resolvedOptions().maximumFractionDigits;
  return page ? make('cp' + coin(), () => new Intl.NumberFormat(lang, {style: 'currency', currencyDisplay: 'narrowSymbol', currency: coin(), minimumFractionDigits: usual, maximumFractionDigits: usual ? 3 : 1})).format(n) : base.format(n);
};
const long = ms => {
  const m = Math.max(1, Math.round(ms / 6e4));
  const u = (n, unit) => new Intl.NumberFormat(lang, {style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: 0}).format(n);
  return m < 60 ? u(m, 'minute') : m < 1440 ? u(Math.floor(m / 60), 'hour') + (m % 60 ? ' ' + u(m % 60, 'minute') : '') : u(Math.floor(m / 1440), 'day') + (Math.round(m % 1440 / 60) ? ' ' + u(Math.round(m % 1440 / 60), 'hour') : '');
};
const span = (n, unit) => new Intl.NumberFormat(lang, {style: 'unit', unit, unitDisplay: 'long', maximumFractionDigits: n < 10 ? 1 : 0}).format(n);
const pick = table => table[lang] ?? table.en;
const color = s => pick(colors)[s.color] ?? '';
const inkful = s => s.kind === 'ink' || s.kind === 'toner';
const capital = s => s && s[0].toLocaleUpperCase(lang) + s.slice(1);
const short = s => capital(label(s)), label = s => s.kind === 'paper' ? s.name || kindName(s) : inkful(s) && s.color ? color(s) : kindName(s);
const kindName = s => pick(kinds)[s.kind] + (s.color && !inkful(s) ? ` ${color(s)}` : '');
const full = s => s.kind === 'paper' ? s.name || kindName(s) : s.color ? t('ofColor', {color: color(s), kind: pick(kinds)[s.kind]}) : s.kind === 'other' && s.name ? s.name : kindName(s);
// Letters and digits of the big face; other scripts take the body face.
const big = text => String(text).split(/([0-9A-Za-zÀ-ÿ .,%'’€$£¥+>-]+)/).filter(Boolean).map((p, i) => /[0-9A-Za-z]/.test(p) ? p : h('span', {className: 'plain'}, p));

/* ---- talking ---- */
const say = text => { $('said').textContent = text; clearTimeout(say.t); say.t = setTimeout(() => { $('said').textContent = ''; }, 6000); };
function failed(e) {
  if (e.kind === 'signIn') return toLogin();
  say(e.kind === 'refused' ? t('e_' + (words.en['e_' + e.message] ? e.message : 'value')) : t(e.kind === 'noSave' ? 'noSave' : e.kind));
}
const act = f => async ev => { const b = ev?.currentTarget; ev?.preventDefault?.(); if (b?.tagName === 'BUTTON') b.disabled = true; try { await f(ev); } catch (e) { failed(e); } finally { if (b) b.disabled = false; } };
async function load(quiet) {
  clearTimeout(timer);
  timer = setTimeout(() => load(true), 30000);
  try {
    const next = await ask('state');
    S = next;
    const p = here();
    if (view === 'ledger' && p) book = await ask('ledger/' + p.id);
  } catch (e) {
    if (e.kind === 'signIn') return toLogin();
    if (quiet) return say(t(e.kind));
    $('main').replaceChildren(h('p', {className: 'stop'}, t(e.kind)));
    return;
  }
  const now = JSON.stringify([S, book, view, lang, chosen], (k, v) => k === 'now' && typeof v === 'string' ? 0 : v);
  if (quiet && (now === stamp || busy())) return; // nothing new, or somebody is typing
  stamp = now;
  // A redraw must not take the keyboard away from where it is.
  const all = () => [...document.querySelectorAll('#top button, main button')], at = quiet ? all().indexOf(document.activeElement) : -1;
  draw();
  if (at >= 0) all()[at]?.focus({preventScroll: true});
}
const busy = () => $('sheet').open || ['INPUT', 'SELECT', 'TEXTAREA'].includes(document.activeElement?.tagName);
const here = () => S.printers.find(p => p.id === chosen) ?? soonest()?.p ?? S.printers[0];
const go = async (to, id) => { if (id) remember('printer', chosen = id); view = to; await load(); scrollTo(0, 0); };

/* ---- what runs out when ---- */
// The day of each supply of each printer, the first one on top.
const dated = (list = S.printers) => list.flatMap(p => [...p.supplies, ...p.trays].filter(s => s.look.state === 'days').map(s => ({p, s, mid: s.look.mid, low: s.look.low})));
const soonest = p => dated(p ? [p] : undefined).filter(x => x.s.kind !== 'paper').sort((a, b) => a.mid - b.mid)[0];
const range = o => o.high ? t('between', {a: near(inDays(o.low)), b: near(inDays(o.high))}) : t('after', {a: near(inDays(o.low))});

function shopping() {
  const out = [];
  for (const p of S.printers) for (const s of p.supplies) {
    const o = s.total ?? s.look;
    if (o.state === 'days') out.push({p, s, o, by: Math.max(0, o.low - S.settings.lead)});
    else if ((s.low || s.empty) && !s.spares) out.push({p, s, by: 0});
  }
  return out.sort((a, b) => a.by - b.by);
}

/* ---- the shelf ---- */
const marksFor = (s) => {
  const o = s.look;
  if (o.state !== 'days' || s.level < 0) return [];
  const rate = s.level / Math.max(1, o.mid), out = [];
  if (o.mid < 40) for (let d = 7; d < o.mid; d += 7) out.push({level: s.level - rate * d, text: day(inDays(d)).replace(/\.$/, '')});
  else for (let i = 1; i < 36; i++) {
    const first = new Date(today().getFullYear(), today().getMonth() + i, 1, 12), d = Math.round((first - today()) / DAY);
    if (d >= o.mid) break;
    out.push({level: s.level - rate * d, text: day(first).replace(/\.$/, '')});
  }
  return out;
};
const amount = s => s.empty ? t('empty') : s.level === -3 ? t('someLeft') : s.level < 0 ? t('notSaid') : (s.guess ? '≈ ' : '') + (s.kind === 'waste' ? t('roomLeft', {n: pct(s.level)}) : pct(s.level));
function when(s) {
  const o = s.look;
  if (s.empty) return t(s.kind === 'waste' ? 'now' : 'empty');
  if (o.state === 'days') return o.mid < 1 ? t('today') : near(inDays(o.mid));
  if (o.state === 'long') return t('overYear');
  return '';
}
const hint = s => s.empty ? '' : s.look.state === 'early' ? t('daysMore', {n: span(s.look.need, 'day')}) : s.low ? t('saysLow') : s.look.state === 'idle' ? t('hardlyUsed') : '';

function item(p, s, tall) {
  const key = p.id + s.key, where = when(s), b = h('button', {className: 'item', type: 'button', onclick: () => sheet(p, s)},
    h('span', {className: 'stand'}, vessel(s, tall, marksFor(s), levels[s.key])),
    h('span', {className: 'label'}, h('span', {className: 'name'}, short(s)), where ? h('span', {className: 'when'}, big(where)) : h('span', {className: 'when none'}, hint(s) || '–'), s.empty && s.kind !== 'waste' ? null : h('span', {className: 'much'}, where && hint(s) || amount(s))));
  b.setAttribute('aria-label', `${full(s)}, ${amount(s)}${where ? ', ' + where : ''}`);
  if (s.level >= 0) levels[s.key] = s.level;
  b.dataset.key = key;
  return b;
}

function shelf() {
  if (!S.printers.length) return welcome();
  const p = here(), first = soonest(p), all = [...p.supplies, ...p.trays], wide = innerWidth > 900, tall = wide ? 330 : 230;
  const room = wide ? Math.floor((Math.min(innerWidth, 1312) - 96 - 380) / 94) : Math.max(3, Math.floor((innerWidth - 32) / 86)), rows = [];
  // Rows of the same length, so that no glass stands alone.
  const each = Math.ceil(all.length / Math.max(1, Math.ceil(all.length / room)));
  for (let i = 0; i < all.length; i += each) rows.push(all.slice(i, i + each));
  const answer = h('div', {className: 'answer'}, p.now.length ? h('div', {className: 'faults-now'}, p.now.map(f => h('p', {className: 'fault'}, t('f_' + f.code), ' ', h('span', {}, t('since', {when: moment(f.from)}))))) : null);
  const gone = p.supplies.find(s => s.empty) ?? p.supplies.find(s => s.low && s.look.state !== 'days');
  if (gone) {
    answer.append(h('h1', {}, big(t('now'))), h('p', {className: 'lead'}, `${full(gone)}: ${gone.empty ? (gone.kind === 'waste' ? t('f_waste') : t('empty')) : t('saysLow')}`), h('p', {}, gone.spares ? t('spareReady', {n: num(gone.spares)}) : t('orderNow')));
  } else if (first) {
    const o = first.s.look, by = Math.max(0, (first.s.total ?? o).low - S.settings.lead);
    answer.append(h('h1', {}, big(near(inDays(o.mid)))), h('p', {className: 'lead'}, t('runsOut', {what: full(first.s)})),
      h('p', {}, range(o) + ' ' + t(first.s.guess ? 'fromPages' : 'fromUse', {n: num(Math.min(120, p.watched))})),
      h('p', {}, first.s.spares ? t('spareReady', {n: num(first.s.spares)}) : by ? t('orderBy', {day: near(inDays(by))}) : t('orderNow')));
  } else if (all.some(s => s.look.state === 'early')) {
    const need = Math.max(...all.map(s => s.look.need || 0));
    answer.append(h('h1', {}, big(t('days', {n: span(need, 'day')}))), h('p', {className: 'lead'}, t('tooEarly')), h('p', {}, t('tooEarlyWhy')));
  } else {
    const least = p.supplies.filter(s => s.level >= 0).sort((a, b) => a.level - b.level)[0];
    answer.append(h('h1', {}, big(least ? pct(least.level) : p.pages >= 0 ? num(p.pages) : '–')), h('p', {className: 'lead'}, least ? t('lowest', {what: full(least)}) : p.pages >= 0 ? t('pagesEver') : t('nothingSaid')),
      h('p', {}, t(least ? 'noDate' : 'noNumbers')));
  }
  const picker = h('div', {className: 'picker'}, S.printers.map(q => {
    const f = soonest(q), b = h('button', {type: 'button', onclick: () => { remember('printer', chosen = q.id); draw(); document.querySelector('.picker [aria-pressed=true]')?.focus(); }},
      h('strong', {}, q.name), h('span', {}, q.now.length ? t('f_' + q.now[0].code) : q.silent > 1 ? t('quiet') : f ? near(inDays(f.mid)) : t('noDateShort')));
    b.setAttribute('aria-pressed', q === p);
    return b;
  }));
  const state = h('p', {className: 'asked'}, line(p));
  const out = h('section', {className: 'shelf'});
  rows.forEach((r, i) => {
    const g = h('div', {className: 'row'}, r.map((s, j) => { const b = item(p, s, i ? tall * .72 : tall); b.style.gridColumn = j + 1; return b; }));
    g.style.setProperty('--n', Math.max(Math.min(room, 5), wide ? each : room));
    out.append(i ? h('div', {className: 'band more'}, g) : h('div', {className: 'band'}, answer, g, h('div', {className: 'under'}, picker, state)));
  });
  if (!rows.length) out.append(h('div', {className: 'band'}, answer, h('p', {className: 'row bare'}, p.seen ? t('nothingSaid') : t('firstWait')), h('div', {className: 'under'}, picker, state)));
  return [out, list()];
}
const line = p => p.stranger ? t('stranger', {model: p.stranger}) : p.trouble && p.silent > 1 ? t(p.seen ? 'silentSince' : 'never', {when: p.seen ? moment(p.seen) : ''}) : p.seen ? t('heard', {when: moment(p.seen)}) : t('never');

function list() {
  const all = shopping(), soon = all.filter(x => x.by <= 100), next = all.find(x => x.by > 100);
  const out = h('section', {className: 'buy'}, h('h2', {}, t('toBuy')));
  if (!soon.length) out.append(h('p', {}, next ? t('nothingBefore', {day: near(inDays(next.by)), what: full(next.s), printer: next.p.name}) : t('nothingYet')));
  else out.append(h('ol', {}, soon.map(({p, s, o, by}) => {
    const c = s.choices?.find(c => c.best) ?? s.choices?.[0];
    return h('li', {}, h('span', {className: 'by'}, big(by ? near(inDays(by)) : t('now'))),
      h('span', {className: 'thing'}, h('strong', {}, full(s)), ' ', p.name), h('span', {className: 'why'}, o ? (s.spares ? t('withSpare') + ' ' : '') + range(o) : t(s.empty ? 'empty' : 'saysLow')),
      h('span', {className: 'offer'}, c?.price ? [[c.name, money(c.price)].filter(Boolean).join(', '), c.page ? h('span', {}, t('aPage', {price: money(c.page, true)})) : null] : h('button', {type: 'button', className: 'link', onclick: () => sheet(p, s)}, t('addPrice'))),
      h('button', {type: 'button', className: 'quiet', disabled: S.sample, onclick: act(async () => { await ask(`printers/${p.id}/supply`, 'PUT', {key: s.key, spares: s.spares + 1, offers: s.offers ?? []}); await load(); say(t('gotIt', {what: full(s)})); })}, t('bought')));
  })));
  return out;
}

/* ---- one supply ---- */
function sheet(p, s) {
  const d = $('sheet'), paper = s.kind === 'paper', facts = [];
  const close = h('button', {type: 'button', className: 'shut', onclick: () => d.close()}, t('close'));
  if (s.look.state === 'days') facts.push(t('runsOutOn', {day: near(inDays(s.look.mid))}) + ' ' + range(s.look));
  else if (s.look.state === 'early') facts.push(t('daysMoreLong', {n: span(s.look.need, 'day')}));
  else if (s.look.state === 'long') facts.push(t('longLong'));
  else if (s.look.state === 'idle') facts.push(t('idleLong'));
  if (s.guess) facts.push(t('guessLong', {n: num(s.life)}));
  else if (s.level < 0 && !paper) facts.push(t(s.life ? 'needsStart' : 'needsBox'));
  if (s.began && !paper) facts.push(t('sinceChange', {day: dayYear(new Date(s.began))}));
  if (s.each) facts.push(t('eachPage', {price: money(s.each, true)}));
  if (s.media) facts.push(t('holds', {media: s.media}));
  if (paper && s.sheets > 0) facts.push(t('sheetsFit', {n: num(s.sheets)}));
  const head = h('div', {className: 'face'}, h('p', {className: 'huge'}, big(s.level >= 0 ? amount(s).replace(/^≈ /, '') : amount(s))), h('h2', {}, full(s)), h('p', {}, `${p.name}${s.name && s.name !== full(s) ? `, ${t('calls', {name: s.name})}` : ''}`), facts.map(f => h('p', {}, f)));
  d.replaceChildren(head);
  if (!paper) {
    const offers = Array.from({length: Math.min(4, Math.max(2, (s.offers?.length ?? 0) + 1))}, (_, i) => s.offers?.[i] ?? {name: '', price: 0, pages: 0});
    const field = (label, props) => h('label', {}, h('span', {}, label), h('input', props));
    const lines = offers.map((o, i) => {
      const c = s.choices?.[i];
      return h('fieldset', {}, h('legend', {}, i ? t('other') : t('inside')), field(t('product'), {name: 'n', value: o.name, maxLength: 60}), field(t('price', {coin: coin()}), {name: 'c', type: 'number', min: 0, step: 'any', inputMode: 'decimal', value: o.price || ''}),
        field(t('boxPages'), {name: 'p', type: 'number', min: 0, step: 1, inputMode: 'numeric', value: o.pages || ''}),
        c?.page ? h('p', {className: c.best ? 'best' : ''}, [t('aPage', {price: money(c.page, true)}) + (/^(ja|zh)/.test(lang) ? '。' : '.'), c.months ? t('lastsHere', {n: span(c.months, 'month')}) : '', c.best ? t('bestChoice') : c.months > 24 ? t('tooLong') : ''].filter(Boolean).join(' ')) : null);
    });
    const spares = h('input', {type: 'number', min: 0, max: 50, step: 1, value: s.spares, inputMode: 'numeric'});
    d.append(h('form', {className: 'prices', onsubmit: act(async ev => {
      const own = lines.map(f => ({name: f.querySelector('[name=n]').value.trim(), price: +f.querySelector('[name=c]').value || 0, pages: Math.round(+f.querySelector('[name=p]').value) || 0})).filter(o => o.name || o.price || o.pages);
      await ask(`printers/${p.id}/supply`, 'PUT', {key: s.key, spares: Math.round(+spares.value) || 0, offers: own});
      await load();
      const q = S.printers.find(x => x.id === p.id), again = q?.supplies.find(x => x.key === s.key);
      if (again) sheet(q, again);
      say(t('saved'));
    })}, h('h3', {}, t('prices')), h('p', {}, t('pricesWhy')), h('div', {className: 'offers'}, lines), h('label', {className: 'spare'}, h('span', {}, t('spares')), spares), h('button', {className: 'key', disabled: S.sample}, t('save'))));
    const on = h('input', {type: 'date', value: S.today, max: S.today, required: true});
    d.append(h('form', {className: 'changed', onsubmit: act(async () => { await ask(`printers/${p.id}/changed`, 'POST', {key: s.key, on: on.value}); d.close(); await load(); say(t('saved')); })},
      h('h3', {}, t('changedTitle')), h('p', {}, t(s.level >= 0 && !s.guess ? 'changedSees' : 'changedTell')), h('label', {}, h('span', {}, t('changedOn')), on), h('button', {className: 'quiet', disabled: S.sample}, t('changedSave'))));
  }
  if (S.sample) d.append(h('p', {className: 'only'}, t('sampleOnly')));
  d.append(close);
  if (!d.open) d.showModal();
  d.scrollTop = 0;
}

/* ---- the ledger ---- */
function ledger() {
  const p = here();
  if (!p || !book) return welcome();
  const m = book.months.slice(-12), most = Math.max(1, ...m.map(x => x.pages)), cost = book.cost;
  const tabs = S.printers.length > 1 ? h('label', {className: 'which'}, h('span', {}, t('printer')), h('select', {onchange: ev => go('ledger', ev.target.value)}, S.printers.map(q => h('option', {value: q.id, selected: q === p}, q.name)))) : h('p', {className: 'which'}, p.name);
  const priced = cost.page > 0, answer = priced ? money(cost.page, true) : book.hasPages ? num(book.perDay >= 0 ? book.perDay : p.pages, 0) : '–';
  const h1 = h('h1', {}, big(answer));
  h1.style.setProperty('--fit', Math.min(1, 6.5 / answer.length));
  const head = h('div', {className: 'price'}, tabs,
    h1, h('p', {className: 'lead'}, t(priced ? 'perPage' : !book.hasPages ? 'noCounter' : book.perDay >= 0 ? 'perDay' : 'pagesEver')),
    priced ? h('p', {}, t('counted', {n: num(cost.counted)}) + (cost.missing ? ' ' + t('missing', {n: num(cost.missing)}) : '')) : h('p', {}, t('noPrices')));
  const biggest = innerWidth > 900 ? 52 : 46;
  const blots = h('ol', {className: 'blots'}, m.map((x, i) => {
    const r = Math.max(2.5, biggest * Math.sqrt(x.pages / most)), g = svg('svg', {viewBox: '-70 -70 140 140', 'aria-hidden': 'true'}, blot(r, i * 31 + x.pages, x.part || i === m.length - 1 ? {fill: '#1c2340', 'fill-opacity': .18, stroke: '#1c2340', 'stroke-width': 1.6, 'stroke-dasharray': '3 3'} : {fill: '#1c2340'}));
    if (x.color > 0) g.append(blot(r * Math.sqrt(Math.min(1, x.color / Math.max(1, x.pages))), i * 17 + 3, {fill: '#dc2a7f', 'fill-opacity': .85}));
    const d = new Date(x.m + '-01T12:00:00');
    return h('li', {}, g, h('strong', {}, num(x.pages)), h('span', {}, d.getMonth() === 0 || !i ? make('my', () => new Intl.DateTimeFormat(lang, {month: 'short', year: 'numeric'})).format(d) : monthOf(d)));
  }));
  const facts = [];
  if (priced && book.perDay >= 0) facts.push(t('factDay', {n: num(book.perDay, 0)}));
  for (const u of book.pace) { const s = p.supplies.find(s => s.key === u.key); if (s && s.kind !== 'waste') facts.push(t('factYear', {what: full(s), n: num(u.year, 1)})); }
  if (cost.wasted > 0) facts.push(t('factLeft', {price: money(cost.wasted)}));
  const other = book.changes.filter(c => c.left > 0);
  if (other.length) facts.push(t('factLeftShare', {n: pct(other.reduce((a, c) => a + c.left, 0) / other.length)}));
  const paper = h('section', {className: 'blotter'}, head, book.hasPages && m.length ? h('div', {className: 'year'}, h('h2', {}, t('pagesByMonth')), blots, book.hasColor ? h('p', {className: 'key-line'}, h('span', {className: 'dot'}), t('ofThemColour')) : null) : null);

  const what = key => { const s = p.supplies.find(s => s.key === key); return s ? full(s) : ''; };
  const lines = h('section', {className: 'columns'},
    facts.length ? h('div', {className: 'facts'}, facts.map(f => h('p', {}, f))) : null,
    h('div', {}, h('h2', {}, t('changes')), book.changes.length ? h('ul', {className: 'log'}, book.changes.map(c => h('li', {}, h('time', {}, near(new Date(c.when))), h('strong', {}, what(c.key) || c.name),
      h('span', {}, [c.left >= 0 ? t('hadLeft', {n: pct(c.left)}) : '', c.pages ? t('gavePages', {n: num(c.pages)}) : '', c.manual ? t('byHand') : ''].filter(Boolean).join(', ')),
      c.manual && !S.sample ? h('button', {type: 'button', className: 'quiet', onclick: act(async () => { await ask(`printers/${p.id}/unchange`, 'POST', {key: c.key, when: c.when}); await load(); })}, t('takeBack')) : null))) : h('p', {}, t('noChanges')), book.moreChanges ? h('p', {}, t('moreInFile', {n: num(book.moreChanges)})) : null),
    h('div', {}, h('h2', {}, t('faults')), book.faults.length ? h('ul', {className: 'log faults'}, book.faults.map(f => h('li', {}, h('time', {}, moment(f.from)), h('strong', {}, t('f_' + f.code)), h('span', {className: f.to ? '' : 'open'}, f.to ? (f.loose ? t('atLeast', {long: long(new Date(f.to) - new Date(f.from))}) : long(new Date(f.to) - new Date(f.from))) : t('still')), f.detail ? h('span', {className: 'detail'}, f.detail) : null))) : h('p', {}, t('noFaults')), book.moreFaults ? h('p', {}, t('moreInFile', {n: num(book.moreFaults)})) : null),
    h('div', {className: 'files'}, h('button', {type: 'button', className: 'key', onclick: act(() => save(p, 'days'))}, t('csvDays')), h('button', {type: 'button', className: 'quiet', onclick: act(() => save(p, 'events'))}, t('csvEvents'))));
  return [paper, lines];
}
async function save(p, which) {
  const all = await ask(`ledger/${p.id}?all=1`), named = key => { const s = [...p.supplies, ...p.trays].find(s => s.key === key); return s ? full(s) : key; };
  const file = `ink-ledger-${p.name.replace(/[^\p{L}\p{N}]+/gu, '-')}-${which}-${S.today}.csv`;
  if (which === 'events') return download(file, csv([[t('colWhen'), t('colEnd'), t('colWhat'), t('colDetail'), t('colLeft'), t('colPages')],
    ...[...all.changes.map(c => [c.when, '', t('newOne') + ': ' + (named(c.key) || c.name), c.manual ? t('byHand') : '', c.left >= 0 ? c.left : '', c.pages || '']), ...all.faults.map(f => [f.from, f.to ?? '', t('f_' + f.code), f.detail ?? '', '', ''])].sort((a, b) => a[0] < b[0] ? 1 : -1)]));
  const keys = [...new Set((all.days ?? []).flatMap(d => Object.keys(d.l ?? {})))].sort();
  download(file, csv([[t('colDay'), t('colPagesDay'), t('colColourDay'), ...keys.map(k => named(k) + ' %')], ...(all.days ?? []).map((d, i, a) => [d.d, i ? d.p - a[i - 1].p : '', i ? (d.c ?? 0) - (a[i - 1].c ?? 0) : '', ...keys.map(k => d.l?.[k] ?? '')])]));
}

/* ---- printers and settings ---- */
function adding(first) {
  const where = h('input', {name: 'address', placeholder: '192.168.1.20', autocomplete: 'off', autocapitalize: 'none', spellcheck: false, required: true, maxLength: 200}), secret = h('input', {name: 'community', placeholder: 'public', autocomplete: 'off', maxLength: 64});
  const note = h('p', {className: 'answer-line', role: 'status'});
  const send = async anyway => {
    note.textContent = t('asking');
    try {
      const {id} = await ask('printers', 'POST', {address: where.value, community: secret.value.trim(), anyway});
      await go('shelf', id);
    } catch (e) {
      if (e.kind === 'signIn') return toLogin();
      const why = e.kind === 'refused' ? t('e_' + (words.en['e_' + e.message] ? e.message : 'value')) : t(e.kind);
      note.replaceChildren(why, ...(e.message === 'silent' ? [' ', h('button', {type: 'button', className: 'quiet', onclick: act(() => send(true))}, t('keepAnyway'))] : []));
    }
  };
  return h('form', {className: 'add', onsubmit: ev => { ev.preventDefault(); const b = ev.target.querySelector('.key'); b.disabled = true; send(false).finally(() => { b.disabled = false; }); }},
    h('label', {}, h('span', {}, t('address')), where), h('button', {className: 'key'}, t('addPrinter')), note, h('p', {className: 'how'}, t('addressHow')),
    h('details', {}, h('summary', {}, t('community')), h('label', {}, h('span', {}, t('communityLabel')), secret), h('p', {}, t('communityHow'))));
}
function searching() {
  const out = h('div', {className: 'search'});
  if (!S.nets.length) return h('p', {className: 'search'}, t('noNet'));
  const show = r => {
    if (r?.running || r?.found) out.replaceChildren(h('p', {}, r.running ? t('searching', {n: num(r.asked), all: num(r.all), net: r.net}) : r.found.length ? t('foundSome') : t('foundNone')),
      r.found.length ? h('ul', {className: 'found'}, r.found.map(f => h('li', {}, h('strong', {}, f.model || f.address), h('span', {}, f.address), f.known && !f.moved ? h('span', {}, t('known', {name: f.known})) : h('button', {type: 'button', className: 'quiet', onclick: act(async () => {
        const old = f.moved && S.printers.find(p => p.name === f.known);
        if (old) await ask('printers/' + old.id, 'PUT', {name: old.name, address: f.address, community: ''}); else await ask('printers', 'POST', {address: f.address});
        await load();
      })}, f.moved ? t('moved', {name: f.known}) : t('watchThis'))))) : null, r.running ? h('button', {type: 'button', className: 'quiet', onclick: act(() => ask('scan', 'DELETE'))}, t('stop')) : null);
    if (!r?.running) out.append(...S.nets.map(net => h('button', {type: 'button', className: r ? 'quiet' : 'quiet', onclick: act(async () => { await ask('scan', 'POST', {net}); follow(); })}, t('search', {net}))), h('p', {}, t('searchHow')));
  };
  const follow = async () => { try { scan = await ask('scan'); } catch { return; } if (!out.isConnected) return; show(scan); if (scan.running) setTimeout(follow, 1200); };
  show(scan?.found ? scan : null);
  if (scan?.running) setTimeout(follow, 300);
  return out;
}
function welcome() {
  const empty = ['cyan', 'magenta', 'yellow', 'black'].map(color => ({kind: 'ink', color, level: -1, look: {}}));
  const tall = innerWidth > 900 ? 330 : 190, n = innerWidth > 900 ? 4 : 0;
  return h('section', {className: 'welcome'}, h('div', {className: 'ask'}, h('h1', {}, t('welcome')), adding(true), searching()),
    n ? h('div', {className: 'row empty'}, empty.map(s => h('div', {className: 'stand'}, vessel({...s, level: 0}, tall, [])))) : null,
    h('div', {className: 'try'}, h('p', {}, t('tryWhy')), h('button', {type: 'button', className: 'quiet', onclick: act(async () => { await ask('sample', 'POST', {}); view = 'shelf'; await load(); })}, t('trySample'))));
}
function printers() {
  const own = S.sample ? [] : S.printers;
  const one = p => {
    const name = h('input', {value: p.name, required: true, maxLength: 60}), address = h('input', {value: p.address, required: true, maxLength: 200, autocapitalize: 'none', spellcheck: false}),
      secret = h('input', {placeholder: p.custom ? '•••••' : 'public', maxLength: 64, autocomplete: 'off', spellcheck: false});
    const out = h('form', {className: 'one', onsubmit: act(async () => { await ask('printers/' + p.id, 'PUT', {name: name.value, address: address.value, community: secret.value.trim()}); document.activeElement.blur(); await load(); say(t('saved')); })},
      h('div', {}, h('h3', {}, p.name), h('p', {}, [p.model, line(p)].filter(Boolean).join('. '))), h('label', {}, h('span', {}, t('name')), name), h('label', {}, h('span', {}, t('address')), address), h('label', {}, h('span', {}, t('communityLabel')), secret),
      h('div', {className: 'do'}, h('button', {className: 'quiet'}, t('save')), h('button', {type: 'button', className: 'quiet', onclick: act(async () => { const r = await ask(`printers/${p.id}/ask`, 'POST', {}); await load(); say(t(r.answered ? 'answered' : 'e_silent')); })}, t('askNow')),
        p.stranger ? h('button', {type: 'button', className: 'quiet', onclick: act(async () => { await ask(`printers/${p.id}/accept`, 'POST', {}); await load(); })}, t('accept')) : null,
        h('button', {type: 'button', className: 'quiet gone', onclick: act(async ev => { const b = ev.currentTarget; if (!b.dataset.sure) { b.dataset.sure = 1; b.textContent = t('removeSure'); return; } await ask('printers/' + p.id, 'DELETE'); await load(); })}, t('remove'))));
    return out;
  };
  const every = h('select', {}, [5, 15, 60, 240].map(n => h('option', {value: n, selected: n === S.settings.every}, long(n * 6e4)))), lead = h('input', {type: 'number', min: 0, max: 60, step: 1, value: S.settings.lead, inputMode: 'numeric'}),
    currency = h('input', {value: ownCoin(), maxLength: 3, pattern: '[A-Za-z]{3}', autocapitalize: 'characters'});
  return [h('section', {className: 'house'}, h('h1', {}, t('printers')), S.sample ? h('div', {className: 'try'}, h('p', {}, t('sampleNow')), h('button', {type: 'button', className: 'key', onclick: act(async () => { await ask('sample', 'DELETE'); chosen = remember('printer', ''); view = 'shelf'; await load(); })}, t('sampleEnd'))) : null, own.map(one)),
    h('section', {className: 'new'}, h('h2', {}, t('another')), S.full ? h('p', {}, t('e_full')) : [adding(), searching()]),
    h('form', {className: 'set', onsubmit: act(async () => { await ask('settings', 'PUT', {every: +every.value, lead: Math.round(+lead.value) || 0, currency: currency.value.toUpperCase()}); document.activeElement.blur(); await load(); say(t('saved')); })},
      h('h2', {}, t('settings')), h('label', {}, h('span', {}, t('every')), every), h('p', {}, t('everyWhy')), h('label', {}, h('span', {}, t('leadDays')), lead), h('label', {}, h('span', {}, t('currency')), currency), h('button', {className: 'key'}, t('save')),
      h('label', {className: 'tongue'}, h('span', {}, t('language')), h('select', {onchange: ev => { lang = remember('lang', ev.target.value); t = talk(); draw(); }}, Object.entries(languages).map(([k, v]) => h('option', {value: k, selected: k === lang}, v)))))];
}

/* ---- the page ---- */
function draw() {
  document.documentElement.lang = lang;
  document.body.className = view;
  const nav = h('nav', {}, ['shelf', 'ledger', 'printers'].map(v => { const b = h('button', {type: 'button', onclick: act(() => go(v))}, t(v)); if (v === view) b.setAttribute('aria-current', 'page'); return b; }));
  nav.setAttribute('aria-label', 'Ink Ledger');
  $('top').replaceChildren(h('strong', {}, 'Ink Ledger'), nav);
  const notes = [S.sample && t('sampleBar'), S.noSave && t('noSave'), S.damaged?.length && t('damaged', {files: S.damaged.join(', ')})].filter(Boolean);
  $('main').replaceChildren(...notes.map(n => h('p', {className: 'note'}, n)), ...[view === 'ledger' ? ledger() : view === 'printers' ? printers() : shelf()].flat());
}
let wide = innerWidth;
addEventListener('resize', () => { if (S && innerWidth !== wide && !busy()) { wide = innerWidth; draw(); } });
$('sheet').addEventListener('click', ev => { if (ev.target === $('sheet')) $('sheet').close(); });
addEventListener('visibilitychange', () => { if (!document.hidden && S) load(true); });
load();
