// Jedna komenda kontrolna dla wersji Go: node tools/check.mjs [--ci]
// Kroki zatrzymują się na pierwszej porażce (exit 1).
// W trybie --ci dist buduje się w katalogu tymczasowym i jest usuwany po teście;
// lokalnie (bez --ci) buduje ./dist.
import {spawnSync} from 'node:child_process';
import {existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync} from 'node:fs';
import {homedir, tmpdir} from 'node:os';
import {join, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const root = resolve(fileURLToPath(new URL('../', import.meta.url)));
const ci = process.argv.includes('--ci');
const goBinDir = join(homedir(), '.local/go/bin');
const env = {
  ...process.env,
  PATH: existsSync(join(goBinDir, 'go')) || existsSync(join(goBinDir, 'go.exe'))
    ? `${goBinDir}:${process.env.PATH || ''}`
    : process.env.PATH,
};

let wasmSize = 0;
let distFileCount = 0;
let tempWasmDir = null;
let tempDistDir = null;

const cleanup = () => {
  if (tempWasmDir) rmSync(tempWasmDir, {recursive: true, force: true});
  if (tempDistDir) rmSync(tempDistDir, {recursive: true, force: true});
  tempWasmDir = null;
  tempDistDir = null;
};

function runCapture(cmd, args, extraEnv = {}) {
  const result = spawnSync(cmd, args, {cwd: root, env: {...env, ...extraEnv}, encoding: 'utf8'});
  if (result.error) throw new Error(`Nie można uruchomić ${cmd}: ${result.error.message}`);
  if (result.status !== 0) {
    throw new Error(`${cmd} ${args.join(' ')} zakończyło się kodem ${result.status}\n${result.stdout || ''}${result.stderr || ''}`.trim());
  }
  return result;
}

function runInherit(cmd, args, extraEnv = {}) {
  const result = spawnSync(cmd, args, {cwd: root, env: {...env, ...extraEnv}, stdio: 'inherit'});
  if (result.error) throw new Error(`Nie można uruchomić ${cmd}: ${result.error.message}`);
  if (result.status !== 0) throw new Error(`${cmd} ${args.join(' ')} zakończyło się kodem ${result.status}`);
  return result;
}

function step(name, fn) {
  try {
    const note = fn();
    console.log(`OK   ${name}${note ? ` (${note})` : ''}`);
  } catch (error) {
    console.log(`BŁĄD ${name}`);
    console.log(String(error.message || error).split('\n').map(line => `     ${line}`).join('\n'));
    cleanup();
    process.exit(1);
  }
}

const formatMiB = bytes => `${(bytes / 1024 / 1024).toFixed(1)} MiB`;

function walkFiles(dir) {
  const files = [];
  for (const entry of readdirSync(dir, {withFileTypes: true})) {
    const path = join(dir, entry.name);
    if (entry.isDirectory()) files.push(...walkFiles(path));
    else if (entry.isFile()) files.push(path);
  }
  return files;
}

step('gofmt (internal, cmd)', () => {
  const result = runCapture('gofmt', ['-l', 'internal', 'cmd']);
  if (result.stdout.trim()) throw new Error(`Pliki bez gofmt:\n${result.stdout.trim()}`);
});

step('go vet ./internal/...', () => {
  runInherit('go', ['vet', './internal/...']);
});

step('go test ./...', () => {
  runInherit('go', ['test', './...']);
});

step('build wasm do katalogu tymczasowego', () => {
  tempWasmDir = mkdtempSync(join(tmpdir(), 'dziennik-check-wasm-'));
  const out = join(tempWasmDir, 'app.wasm');
  runInherit('go', ['build', '-trimpath', '-ldflags=-s -w', '-o', out, './cmd/app'],
    {GOOS: 'js', GOARCH: 'wasm'});
  wasmSize = statSync(out).size;
  const limit = 25 * 1024 * 1024;
  if (wasmSize >= limit) throw new Error(`app.wasm ma ${formatMiB(wasmSize)}, limit to 25 MiB`);
  rmSync(tempWasmDir, {recursive: true, force: true});
  tempWasmDir = null;
  return formatMiB(wasmSize);
});

step('build dist (tools/build.sh)', () => {
  const distDir = ci
    ? (tempDistDir = mkdtempSync(join(tmpdir(), 'dziennik-check-dist-')))
    : join(root, 'dist');
  runInherit('bash', ['tools/build.sh'], {DIST_DIR: distDir});

  const required = [
    'index.html', 'app.js', 'app-worker.js', 'wasm_exec.js', 'web/app.wasm',
    'styles.css', 'manifest.webmanifest', '_headers', 'icons/icon-192.png',
  ];
  for (const name of required) {
    if (!existsSync(join(distDir, name))) throw new Error(`Brak pliku w dist: ${name}`);
  }

  const distFiles = walkFiles(distDir);
  distFileCount = distFiles.length;
  for (const file of distFiles) {
    const text = readFileSync(file).toString('utf8');
    if (text.includes('raw.githubusercontent') || text.includes('http://github')) {
      throw new Error(`Zakazany zdalny adres ikony w pliku: ${file.replace(distDir, 'dist')}`);
    }
  }

  const manifest = JSON.parse(readFileSync(join(distDir, 'manifest.webmanifest'), 'utf8'));
  if (manifest.id !== '/') throw new Error(`manifest id ma być "/", jest: ${JSON.stringify(manifest.id)}`);
  if (manifest.scope !== './') throw new Error(`manifest scope ma być "./", jest: ${JSON.stringify(manifest.scope)}`);
  if (manifest.name !== 'Dziennik interwałów 2') throw new Error(`manifest name ma być "Dziennik interwałów 2", jest: ${JSON.stringify(manifest.name)}`);
  if (manifest.short_name !== 'Dziennik interwałów 2') throw new Error(`manifest short_name ma być "Dziennik interwałów 2", jest: ${JSON.stringify(manifest.short_name)}`);

  const index = readFileSync(join(distDir, 'index.html'), 'utf8');
  if (!index.includes('Dziennik interwałów 2')) throw new Error('index.html nie zawiera tytułu "Dziennik interwałów 2"');

  // Loader wasm bez procentów: domyślne "{progress}%" go-app pokazuje NaN%,
  // gdy odpowiedź na web/app.wasm nie ma wiarygodnego Content-Length.
  const appJs = readFileSync(join(distDir, 'app.js'), 'utf8');
  if (!appJs.includes('const goappLoadingLabel = "Ładowanie aplikacji…"')) {
    throw new Error('app.js: brak neutralnej etykiety loadera "Ładowanie aplikacji…"');
  }
  if (appJs.includes('{progress}%')) {
    throw new Error('app.js: etykieta loadera nadal zawiera "{progress}%" (ryzyko NaN%)');
  }

  return `${distFileCount} plików`;
});

step('node --check (tools i konfiguracje)', () => {
  const files = ['tools/check.mjs', 'tools/serve_dist.mjs', 'playwright.go.config.mjs'];
  const specsDir = join(root, 'tests/e2e-go');
  if (existsSync(specsDir)) {
    for (const name of readdirSync(specsDir).filter(n => n.endsWith('.spec.mjs')).sort()) {
      files.push(join('tests/e2e-go', name));
    }
  }
  for (const file of files) {
    const result = spawnSync(process.execPath, ['--check', file], {cwd: root, encoding: 'utf8'});
    if (result.status !== 0) throw new Error(`${file}\n${result.stderr || ''}`.trim());
  }
  return `${files.length} plików`;
});

cleanup();
console.log('\nUwaga: stare testy JS (tests/*.test.mjs) zastępują testy Go i nie są uruchamiane.');
console.log(`check OK (Go): gofmt, vet, go test, wasm ${formatMiB(wasmSize)}, dist ${distFileCount} files`);
