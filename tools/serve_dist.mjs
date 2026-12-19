// Statyczny serwer lokalny dla zbudowanego dist/ (do testów e2e Go).
// Uruchomienie: node tools/serve_dist.mjs
// DIST_DIR (domyślnie ./dist), PORT (domyślnie 4173).
// Plik _headers jest ignorowany lokalnie: to konfiguracja hostingu, nie serwera.
import {createReadStream, existsSync} from 'node:fs';
import {stat} from 'node:fs/promises';
import {createServer} from 'node:http';
import {extname, join, normalize, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const root = resolve(fileURLToPath(new URL('../', import.meta.url)));
const distDir = process.env.DIST_DIR
  ? resolve(root, process.env.DIST_DIR)
  : join(root, 'dist');
const port = Number(process.env.PORT || 4173);

const types = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.webmanifest': 'application/manifest+json',
  '.wasm': 'application/wasm',
  '.png': 'image/png',
  '.json': 'application/json',
  '.svg': 'image/svg+xml',
  '.ico': 'image/x-icon',
};

if (!existsSync(join(distDir, 'index.html'))) {
  console.error(`Brak ${join(distDir, 'index.html')}. Zbuduj dist: bash tools/build.sh`);
  process.exit(1);
}

const server = createServer(async (request, response) => {
  if (!['GET', 'HEAD'].includes(request.method)) {
    response.writeHead(405).end();
    return;
  }

  let pathname;
  try {
    pathname = decodeURIComponent(new URL(request.url, 'http://127.0.0.1').pathname);
  } catch {
    response.writeHead(400).end();
    return;
  }

  // _headers to konfiguracja hostingu, lokalnie jej nie serwujemy.
  if (pathname.split('/').pop() === '_headers') {
    response.writeHead(404).end();
    return;
  }

  // SPA fallback: "/" i każda ścieżka bez rozszerzenia serwują index.html.
  const name = extname(pathname) === '' ? 'index.html' : normalize(pathname).replace(/^[/\\]+/, '');

  const filePath = join(distDir, name);
  if (!filePath.startsWith(distDir + '/') && resolve(filePath) !== join(distDir, 'index.html')) {
    response.writeHead(404).end();
    return;
  }

  let info;
  try {
    info = await stat(filePath);
  } catch {
    response.writeHead(404).end();
    return;
  }
  if (!info.isFile()) {
    response.writeHead(404).end();
    return;
  }

  response.writeHead(200, {
    'Content-Type': types[extname(filePath)] || 'application/octet-stream',
    'Cache-Control': 'no-store',
    'Content-Length': info.size,
  });
  if (request.method === 'HEAD') {
    response.end();
    return;
  }
  createReadStream(filePath).pipe(response);
});

server.listen(port, '127.0.0.1', () => {
  console.log(`serve_dist: http://127.0.0.1:${port}/  (dist: ${distDir})`);
});
