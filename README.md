# Dziennik interwałów 2 (Go + WASM)

Osobista PWA do śledzenia czasu, projektowana przede wszystkim pod Androida i obsługę jedną ręką.
To eksperymentalny wariant przepisany na Go + WASM (go-app) istniejącej aplikacji w JS; oryginał pozostaje niezależny.
Dane należą do originu, pod którym aplikacja jest serwowana, więc adres wdrożenia jest stały.
Licencja: all rights reserved (zob. `LICENSE`).

## Mapa repozytorium

- `cmd/app/` — UI i interop z przeglądarką; ten sam `main` generuje stronę statycznie albo działa jako aplikacja WASM. Pliki wg funkcji: `model.go` (rdzeń), `measurements.go`/`editing.go` (pomiary i edycja), `backup.go` (kopie/import), `atlas.go`/`ai_review.go` (Atlas i recenzja AI), `ui_*.go` (komponenty), pary `*_js.go`/`*_stub.go` (interop/storage).
- `internal/journal/` — domena: typy, pamięć, migracje i wymiana danych; bez importów `syscall/js` i go-app. Pliki wg funkcji: `entries.go`/`clusters.go`/`state.go`/`types.go`/`device.go` (typy i urządzenie), `backup_encode.go`/`backup_decode.go`/`import_*.go`/`selection.go`/`recovery.go` (wymiana i odzyskiwanie), `metrics_*.go` (metriki), `clusterai_*.go` (recenzja AI), `storage.go`/`collections.go`/`migration.go`, `dayaxis.go` (oś dnia), `time.go`/`pl.go`/`jsonx.go` (czas, polskie i JSON helpery w stylu JS), `doc.go` (mapa pakietu).
- `tools/` — `build.sh` (dist i stempel wersji), `check.mjs` (bramka kontrolna), `serve_dist.mjs` (lokalny serwer dist), skrypty ikon i metryk.
- `tests/e2e-go/` — specyfikacje Playwright dla zbudowanego dist.
- `.github/workflows/` — CI: kontrola kodu i testy e2e; bez etapu wdrożenia.
- `icons/` — ikony PWA 192/512 i maskable 512.
- `wrangler.toml` — konfiguracja wdrożenia statycznych zasobów.
- `manifest.webmanifest` — manifest PWA w roocie (nadpisuje wersję generowaną).
- `styles.css` — style aplikacji kopiowane do dist przy budowie.
- `backup-testowy.json` — syntetyczny fixture testowy w schemacie v2.
- `playwright.go.config.mjs` — konfiguracja e2e (projekty phone/desktop, bez `webServer`).
- `go.mod` / `package.json` — zależności Go i Node.

## Dokumentacja

- [Architektura](docs/architecture.md) — technologie, odpowiedzialności warstw, niezmienniki danych i wdrożenie w skrócie.
- [Testy](docs/testing.md) — mapa zaimplementowanych testów oraz polecenia kontroli i e2e.

Polecenia budowy i testów są tylko w `docs/testing.md`.
Zasady pracy agentów: `AGENTS.md`.
