# Architektura

## Warstwy

```
przeglądarka (PWA, WASM)
  -> cmd/app          UI + interop z przeglądarką
  -> internal/journal domena: typy / pamięć / migracje / wymiana
tools/build.sh -> dist -> Cloudflare Workers Static Assets
```

Reguła zależności: `cmd/app` importuje `internal/journal`; pakiet domenowy nie importuje `syscall/js` ani go-app.
W `cmd/app` do `syscall/js` sięgają wyłącznie pliki JS (`interop_js.go`, `storage_js.go`); odpowiedniki stubów dla buildu natywnego to `interop_stub.go` i `storage_stub.go`.

## Mapa plików

Oba pakiety trzymają implementację w plikach nazwanych od funkcji, więc sam spis katalogu oddaje strukturę aplikacji; podpakietów nie ma, bo wspólny stan (`Model` w `cmd/app`, typy i helpery w `internal/journal`) przecina granice funkcji.

- `cmd/app`: `main.go` (bootstrap), `model.go` (rdzeń: `Model`, blokada zapisu, ładowanie), `measurements.go` i `editing.go` (akcje pomiaru i edycji wpisu), `backup.go` (eksport/import/sesja), `atlas.go` i `ai_review.go` (dzienne oś, klastry, recenzja AI), `ui_root.go`, `ui_measurements.go`, `ui_editing.go`, `ui_history.go`, `ui_backup.go`, `ui_atlas.go`, `ui_confirm.go`, `ui_welcome.go` (komponenty), `swtemplate.go`, pary `storage_*`/`interop_*` (granica przeglądarki, sygnatury identyczne w obu wariantach buildu).
- `internal/journal`: `types.go` (stałe, `KV`/`Deps`, helpery `Extra`), `entries.go`, `clusters.go`, `state.go` (typy z marshal/unmarshal i konwersjami), `backup_encode.go`, `backup_decode.go`, `import_plan.go`, `import_resolve.go`, `selection.go` (wymiana i wybór wpisów), `metrics_validate.go`, `metrics_pack.go`, `metrics_store.go` (metriki: walidacja, pakowanie, magazyn), `clusterai_request.go`, `clusterai_review.go`, `clusterai_apply.go`, oraz `storage.go`, `collections.go`, `migration.go`, `dayaxis.go`, `time.go`, `pl.go`, `device.go`, `recovery.go`, `jsonx.go` (kanoniczny JSON — zamrożony).

Ten sam `main` ma dwie role: w buildzie natywnym działa jako generator strony statycznej, zapisujący pliki do bieżącego katalogu roboczego, a w przeglądarce jako aplikacja WASM z trasą `/`.
W konsekwencji `go run ./cmd/app` nie jest serwerem deweloperskim — żeby zobaczyć aplikację, strona musi powstać przez generator i zostać zaserwowana statycznie (patrz [Testy](testing.md)).

## Technologie i odpowiedzialności

| Technologia | Gdzie | Odpowiada za | Nie odpowiada za |
|---|---|---|---|
| Go 1.27 + go-app v11.1.5 | `cmd/app`, `go.mod` | komponenty UI, routing `/`, generowanie statycznej strony, renderowanie szablonu service workera | trwałe przechowywanie danych |
| `syscall/js` (interop) | `cmd/app/interop_js.go`, `storage_js.go` (+ stuby `!js`) | localStorage jako KV, kolejka Web Locks, DOM, pobieranie i odczyt plików, wake lock, komunikaty do service workera | logikę domenową |
| localStorage | przeglądarka | jedyne utrwalanie: klucz główny `dziennik-interwalow-v1`, generacje `dziennik-interwalow-data:…` wskazywane przez manifest zapisywany na końcu commita, zdarzenia techniczne, rekord urządzenia; schemat v4 | synchronizację między urządzeniami |
| Service Worker | `cmd/app/swtemplate.go` | precache z wymuszeniem `cache: "reload"`; bez `skipWaiting` przy instalacji — aktualizacja tylko po komunikacie `SKIP_WAITING` wywołanym przez użytkownika; fetch cache-first dla precache'a i nawigacji | przechowywanie danych dziennika |
| Manifest PWA | `manifest.webmanifest` | `standalone`, `id: "/"`, zakres `./`, ikony | — |
| Łańcuch budowy | `tools/build.sh` | dist + 16-znakowy stempel z haszy źródeł i artefaktów | hashowanie finalnego wasm (po wbudowaniu wersji), `wasm_exec.js`, `_headers` i samego `build.sh` |
| GitHub Actions | `.github/workflows/check.yml` | kontrola kodu i testy e2e | wdrożeń nie wykonuje nigdy |
| Cloudflare Workers Static Assets | `wrangler.toml` | statyczne zasoby z `./dist`; ustawienia Workers Builds w dashboardzie: repo, gałąź `main`, budowanie `bash tools/build.sh`, wdrożenie `npx wrangler deploy`, katalog główny `/` | danych zapisywanych w przeglądarce |
| Playwright | `tests/e2e-go/` | testy przeglądarkowe zbudowanego dist | — |

Push do `main` wdraża aplikację tylko wtedy, gdy integracja Workers Builds jest skonfigurowana w tym kształcie; sam fakt istnienia `wrangler.toml` tego nie rozstrzyga.
Wdrożenie jest przypięte do roota originu: dane są związane z originem i nie przenoszą się wraz ze zmianą adresu ani ścieżki.

## Niezmienniki danych

- Zapisy są serializowane kolejką FIFO na Web Locks; gdy Web Locks są niedostępne, zapis nadal broni się porównaniem przechowywanego rekordu z wczytanym.
- Plan importu jest liczony w pamięci; pierwszy zapis następuje dopiero po potwierdzeniu i ponownym sprawdzeniu stanu bazowego, więc podgląd niczego nie zmienia.
- Rekord ze schematem nowszym niż v4 blokuje zapis, import i czyszczenie; surowy rekord zostaje zachowany, a eksport ratunkowy pozostaje możliwy.
- Migracja do v4 jest liczona przy wczytaniu i oznaczana do zapisu; punkt kontrolny sprzed v4 zapisuje się dopiero przy pierwszym zapisie, przed publikacją rekordu v4.
- Zdarzenia metryk to zużywalny dziennik techniczny, odrębny od wpisów: retencja 30-dniowa, a przy błędzie quota ponawiany jest zapis po usunięciu zdarzeń — wpisy mają pierwszeństwo.

## Ograniczenia architektury

- Przypięcie do originu i roota: zmiana adresu oznacza nową, pustą bazę danych po stronie przeglądarki.
- Strefy czasowe są podzielone: nowy i migrowany stan dostaje `Europe/Warsaw`; zwykły import zachowuje strefę bieżącego dziennika, a strefę źródła przejmuje tylko odzyskiwanie pomiaru (gałąź Recover); analiza (Atlas) liczy dni w strefie stanu, podczas gdy historia na telefonie prezentuje czas lokalny przeglądarki — poza Polską te widoki mogą się rozjechać.
- Luka w danych wejściowych stempla wersji (patrz tabela) oznacza, że stempel nie jest ścisłym haszem dostarczonego wasm.
- Rola phone/desktop jest zapisywana przy pierwszym wykryciu i nie jest ponownie wykrywana ani przełączana w UI — urządzenie zostaje przy raz ustalonej roli.
- Hipoteza do zweryfikowania: nagłe wyładowanie strony może zgubić ostatnią akcję, bo zapis przy Web Locks jest asynchroniczny, a `pagehide` domyka tylko metryki.

Aplikacja nie wywołuje żadnych zewnętrznych usług ani API (w `cmd/app` nie ma literałów adresów sieciowych); przy braku w cache service worker kieruje żądanie do originu hostingu, a wymiana z analizą AI odbywa się plikami poza aplikacją.
