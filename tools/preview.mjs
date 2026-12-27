// Runs the built app here and stands in for the TOS proxy.
//   node tools/preview.mjs <binary> <data folder> [port]
// The page is at http://127.0.0.1:<port>/<app>/ as on a NAS. Never packed.
import {spawn} from 'node:child_process';
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
const [bin, dir, port = '8787'] = process.argv.slice(2);
fs.mkdirSync(dir, {recursive: true});
const sock = path.resolve(dir, '..', path.basename(dir) + '.sock');
const app = spawn(path.resolve(bin), ['-socket', sock, '-data', path.resolve(dir)], {stdio: 'inherit'});
const end = () => { app.kill(); process.exit(); };
process.on('SIGTERM', end); process.on('SIGINT', end);
app.on('exit', c => process.exit(c ?? 1));
http.createServer((req, res) => {
  const up = http.request({socketPath: sock, path: req.url, method: req.method, headers: req.headers}, r => {
    res.writeHead(r.statusCode, {...r.headers, 'set-cookie': ['TMSESSNAME=preview; Path=/', 'X-Csrf-Token=preview; Path=/']}); r.pipe(res);
  });
  up.on('error', () => { res.writeHead(502); res.end(); });
  req.pipe(up);
}).listen(+port, '127.0.0.1');
