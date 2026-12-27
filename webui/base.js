// Shared by our apps: talking to the TOS proxy, choosing a language, small
// helpers. It draws nothing, so every app keeps a look of its own.
const APP = '@APP@';
const base = location.pathname.startsWith('/' + APP) ? `/v2/proxy/${APP}/api/` : 'api/';
const cookie = name => decodeURIComponent(document.cookie.split('; ').find(c => c.startsWith(name + '='))?.slice(name.length + 1) || '');

// kind: noReply (app or NAS away), signIn (session over), denied (no right),
// refused (the request was wrong, why says it), noSave (the NAS could not write)
export class Trouble extends Error { constructor(kind, why) { super(why || kind); this.kind = kind; } }

export async function ask(path, method = 'GET', data) {
  let res;
  try {
    // The browser adds the Cookie header itself; scripts may not set it.
    res = await fetch(base + path, {method, credentials: 'include', signal: AbortSignal.timeout(20000),
      headers: {'X-Csrf-Token': cookie('X-Csrf-Token'), ...(data && {'Content-Type': 'application/json'})}, body: data && JSON.stringify(data)});
  } catch { throw new Trouble('noReply'); }
  if (res.status === 401) throw new Trouble('signIn');
  if (res.status === 403) throw new Trouble('denied');
  const type = res.headers.get('Content-Type') || '';
  if (res.ok && !type.includes('json')) return res;
  const out = await res.json().catch(() => null);
  if (out?.is_login === false) throw new Trouble('signIn'); // the proxy's own answer
  if (!out) throw new Trouble('noReply');
  if (!res.ok) throw new Trouble(res.status >= 500 ? 'noSave' : 'refused', out.error);
  return out;
}

// The TOS login page is the root of the address that the desktop is opened at.
export const toLogin = () => { (window.top ?? window).location.href = '/'; };

export const h = (name, props = {}, ...kids) => {
  const n = Object.assign(document.createElement(name), props);
  n.append(...kids.flat().filter(k => k != null && k !== '' && k !== false));
  return n;
};
export const svg = (name, attrs = {}, ...kids) => {
  const n = document.createElementNS('http://www.w3.org/2000/svg', name);
  for (const [k, v] of Object.entries(attrs)) if (v != null) n.setAttribute(k, v);
  n.append(...kids.flat().filter(k => k != null && k !== '' && k !== false));
  return n;
};

export const languages = {en: 'English', ko: '한국어', 'zh-CN': '简体中文', 'zh-HK': '繁體中文', ja: '日本語', de: 'Deutsch', fr: 'Français', es: 'Español'};
export function pickLanguage(wanted = navigator.languages) {
  for (const w of [remember('lang'), ...wanted].filter(Boolean)) {
    const l = w.toLowerCase();
    if (l.startsWith('zh')) return /hant|tw|hk|mo/.test(l) ? 'zh-HK' : 'zh-CN';
    const hit = Object.keys(languages).find(k => l === k || l.startsWith(k + '-'));
    if (hit) return hit;
  }
  return 'en';
}
// remember(key) reads, remember(key, value) writes, an empty value forgets.
export function remember(key, value) {
  try {
    if (value === undefined) return localStorage.getItem(`${APP}-${key}`) || '';
    value ? localStorage.setItem(`${APP}-${key}`, value) : localStorage.removeItem(`${APP}-${key}`);
  } catch {}
  return value || '';
}
// words = {en: {key: 'Text with {n}'}, ko: {...}}; a missing key falls back to English.
export const speaker = (words, lang) => (key, vars = {}) =>
  (words[lang]?.[key] ?? words.en[key] ?? key).replace(/\{(\w+)\}/g, (_, k) => vars[k] ?? '');

export function download(name, text, type = 'text/csv') {
  const a = h('a', {download: name, href: URL.createObjectURL(new Blob(['\ufeff' + text], {type: type + ';charset=utf-8'}))});
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}
export const csv = rows => rows.map(r => r.map(c => {
  c = String(c ?? '');
  if (/^[=+\-@\t\r]/.test(c) && isNaN(c)) c = "'" + c; // a spreadsheet must not run it
  return /[",\n]/.test(c) ? `"${c.replaceAll('"', '""')}"` : c;
}).join(',')).join('\r\n') + '\r\n';
