// Pictures of a page in several widths and languages, plus what the browser
// complained about.  node tools/shoot.mjs <url> <folder> [widths] [languages] [script run in the page first]
// Needs @sparticuz/chromium and puppeteer-core in $SHOT_MODULES. Never packed.
import {createRequire} from 'node:module';
import fs from 'node:fs';
const need = createRequire((process.env.SHOT_MODULES || '.') + '/x.js');
const load = async n => { const m = await import(need.resolve(n)); return m.default ?? m; };
const [chromium, puppeteer] = [await load('@sparticuz/chromium'), await load('puppeteer-core')];
const [url, out, widths = '1180,820,390', langs = 'en', script] = process.argv.slice(2);
fs.mkdirSync(out, {recursive: true});
const b = await puppeteer.launch({executablePath: await chromium.executablePath(), headless: 'shell', args: [...chromium.args, '--no-proxy-server', '--no-sandbox']});
for (const lang of langs.split(',')) for (const w of widths.split(',').map(Number)) {
  const p = await b.newPage(), said = [];
  await p.setExtraHTTPHeaders({'Accept-Language': lang});
  await p.evaluateOnNewDocument(l => Object.defineProperty(navigator, 'languages', {get: () => [l]}), lang);
  p.on('console', m => /error|warn/.test(m.type()) && said.push(m.text()));
  p.on('pageerror', e => said.push(String(e)));
  p.on('requestfailed', r => said.push('failed ' + r.url()));
  await p.setViewport({width: w, height: w < 600 ? 844 : 800, deviceScaleFactor: w < 600 ? 2 : 1});
  await p.goto(url, {waitUntil: 'networkidle0'}).catch(e => said.push(String(e)));
  if (script) { await p.evaluate(script).catch(e => said.push(String(e))); await new Promise(r => setTimeout(r, 700)); }
  const wide = await p.evaluate(() => document.documentElement.scrollWidth - innerWidth);
  const f = `${out}/${lang}-${w}.png`;
  await p.screenshot({path: f, fullPage: true});
  console.log(f, wide > 0 ? `${wide}px too wide` : '', said.join(' | '));
  await p.close();
}
await b.close();
