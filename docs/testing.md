# Testy — mapa zaimplementowanych testów

Liczby poniżej są policzone statycznie z kodu (definicje testów). Końcowa bramka refaktoru z 2026-12-20 jest zweryfikowana: `node tools/check.mjs` zielona (w tym 81 testów Go), świeży `tools/build.sh` ze zgodną wersją `VERSION` w `dist/app-worker.js` oraz Playwright e2e 11 passed / 11 skipped (bramkowanie projektami) na świeżo zbudowanym dist. Prawdziwe urządzenie z Androidem pozostaje niezweryfikowane.

## Testy Go (`internal/journal/*_test.go`)

81 definicji `func Test` na poziomie pakietu (77 pierwotnych + 4 testy charakterystyczne `Extra`/digestu). `helpers_test.go` nie ma żadnej definicji — zawiera tylko pomocnicze funkcje testowe.

| Plik (liczba) | Pokrywa w jednej linii |
|---|---|
| `selection_test.go` (4) | Wybór wpisów do eksportu: dzień z całymi wpisami i poprzednim wpisem, późna noc, wpisy zmienione od znacznika, brak znacznika = wszystko, pusty wybór. |
| `clusterai_test.go` (8) | Kształt żądania AI, decyzje i cofanie oraz chronione operacje ręczne, walidacja recenzji i powody blokady, przepływ importu decyzji, tryb tylko-słownik, oś dnia i DST, mieszane segmenty liczone raz, błędy walidacji kolekcji. |
| `exchange_test.go` (10) | Konflikty importu po obu stronach i nierozstrzygnięte, powtórzony import jako no-op, stabilność skrótu przy przeformatowaniu, pomijanie grobowców i migawka desktopa, reguły odzyskiwania, starsze wersje kopii i pierwszeństwo schematu, komunikaty błędów, kodowanie kopii z rezerwą dla usuniętych wpisów, sortowanie po rozwiązaniu konfliktu. |
| `extra_test.go` (4) | Round-trip nieznanych pól `Extra` dla wszystkich 10 typów, pierwszeństwo pól znanych przy marshalu, puste tablice zamiast `null` przy zerowych slice'ach, stabilność digestu kopii po round-tripie encode/decode. |
| `helpers_test.go` (0) | Brak definicji testów; tylko funkcje pomocnicze. |
| `jsonx_test.go` (11) | Formatowanie liczb i escapowanie stringów w stylu JS, kanoniczne stringify i kolejność kluczy UTF-16, legacy stringify, zachowanie dodatkowych pól w obie strony, polskie lowercase i porównania, formatowanie czasów trwania i etykiet, granice czasu, grupowanie dni i wpis bieżący. |
| `metrics_test.go` (8) | Zwinięcie legacy, łączenie maksimów użycia, retencja i limity, cutoff i dzień ze zdarzenia, akcje store trafiające do usage, zwinięcie legacy przy flushu po imporcie, suspend i czyszczenie, cykl życia notatki. |
| `migration_test.go` (9) | Fixture `backup-testowy.json` v2 migruje do v4, kształt świeżego stanu, migracja v1 dodaje tag i legacy revision, v3 usuwa zdarzenia i aktualizuje się, odrzucenie złej strefy i nieobsługiwanego schematu, komunikaty walidacji bazowej, deterministyczne ulepszenie wpisu i blokada, kształt round-trip legacy, wymóg taga wersjonowanego. |
| `partial_test.go` (13) | Eksporty częściowe: okno dnia z całymi wpisami, reguły `since`, dokładność pól, klucz zapasowy manifestu, odrzucenie klasyfikacji bez klastra, puste wybory i tylko-bieżący, włączanie logów, brak pól partial lokalnie po round-trip, import częściowy zachowuje wpisy spoza zakresu, migawka desktopa używa `exportedAt`, lokalna sesja bez odzyskiwania, odrzucanie nieprawidłowych pól partial, scenariusze zatrucia grobowcami. |
| `storage_test.go` (14) | Migracja-kopia łączy zdarzenia i nieudana kopia zostawia główny rekord nietknięty, skrót zgodny z niezależnym kanonicznym, round-trip generacji commit/hydrate, czyszczenie przy błędzie drugiej kolekcji, wykrycie zmiany konkurencyjnej karty przy publikacji, checkpoint migracji i ponowienie, quota i ponowienie po zdarzeniach, wczytanie pustego i przyszłego stanu, pierwszeństwa wersji efektywnej, blokada resetu przy samej przyszłej wersji, alias wersji 2 nadal migrujący, schemat wygrywa z aliasem, odrzucenie nieświeżego oczekiwanego stanu. |

## Testy e2e (`tests/e2e-go/`)

11 definicji `test()` policzonych statycznie. Bramkowanie projektami jest asymetryczne: phone wykonuje 9 testów i pomija 2, desktop wykonuje 2 i pomija 9 (razem w pełnym biegu: 11 wykonanych i 11 pominiętych).

| Specyfikacja | Scenariusze (nazwy testów, skrócone) |
|---|---|
| `core.spec.mjs` (3, tylko phone) | Pusty interfejs bez przycisku stop; pomiar z notatką przetrwałą po przeładowaniu; przeładowanie offline pod kontrolą service workera pokazuje zapisany wpis. |
| `transfer.spec.mjs` (5, tylko phone) | Import fixture: podgląd niczego nie zapisuje, zapis daje wpisy w historii; pełny eksport v4 wraca do czystego kontekstu z tą samą liczbą wpisów; konflikt tego samego id rozstrzygany wyborem wersji z pliku; usunięcie wpisu wymaga dialogu; czyszczenie wszystkiego w dwóch krokach dialogu. |
| `desktop.spec.mjs` (2, tylko desktop) | Atlas desktopa: licznik, pokrycie osi dnia, dodawanie klastra; przygotowanie żądania AI i eksportu decyzji jako pobierane pliki JSON. |
| `partial.spec.mjs` (1, tylko phone) | Eksport zakresu dnia jest częściowy (`partial: true`) i zawiera wpis. |

## Bramka `node tools/check.mjs`

Sześć etapów po kolei, zatrzymanie na pierwszej porażce:

1. `gofmt -l internal cmd` — wykrywa pliki bez formatowania Go.
2. `go vet ./internal/...` — tylko pakiet domenowy.
3. `go test ./...` — wszystkie testy Go.
4. Budowa wasm do katalogu tymczasowego z limitem 25 MiB.
5. `tools/build.sh` do dist (w CI do katalogu tymczasowego) plus treściowe sprawdzenia dist.
6. `node --check` narzędzi i konfiguracji.

Bramka celowo nie uruchamia testów e2e.

## Jak uruchomić

Założenia: Go 1.27 (`go.mod` i CI), Node 22 (CI), bash z coreutils.

```bash
npm ci
npx playwright install --with-deps chromium   # czysta maszyna, jak w CI
node tools/check.mjs
bash tools/build.sh                            # wymagany świeży dist; stary unieważnia e2e
node tools/serve_dist.mjs                      # osobny terminal; adres 127.0.0.1:4173
npm run test:e2e
```

Po budowie zweryfikuj, czy wypisana wartość `VERSION` zgadza się z wersją w `dist/app-worker.js`; konfiguracja Playwright celowo nie ma `webServer`, więc serwer dist musi działać osobno.

## Czego tu nie ma / niezweryfikowane

- Prawdziwe urządzenie z Androidem: instalacja PWA i zimny start w trybie samolotu. Test e2e offline to wyłącznie przeładowanie pod kontrolą service workera w przeglądarce testowej.
- Usuwanie danych przez przeglądarkę (eviction storage) i stan wdrożenia na żywo.
- Status przejścia zestawów: zweryfikowany dla bramki refaktoru z 2026-12-20 (`check.mjs` zielona, w tym 81 testów Go; e2e 11 passed / 11 skipped na świeżo zbudowanym dist); liczby powyżej nadal opisują definicje testów.
- [Architektura](architecture.md), [Mapa repozytorium](../README.md).
