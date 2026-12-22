# Testy

Mapa pokrycia jest jakościowa, bez ręcznej inwentaryzacji liczbowej: aktualne liczby definicji testów i wyniki pokazuje uruchomienie bramki (`node tools/check.mjs`) oraz Playwrighta. Dokument celowo nie przechowuje datowanych wyników ani liczby testów per plik, bo taka lista rozjeżdża się z kodem przy każdej nowej funkcji.

## Testy Go (`internal/journal/*_test.go`)

| Plik | Pokrywa w jednej linii |
|---|---|
| `selection_test.go` | Wybór wpisów do eksportu: dzień z całymi wpisami i poprzednim wpisem, późna noc, wpisy zmienione od znacznika, brak znacznika = wszystko, pusty wybór. |
| `clusterai_test.go` | Kształt żądania AI, decyzje i cofanie oraz chronione operacje ręczne, walidacja recenzji i powody blokady, przepływ importu decyzji, tryb tylko-słownik, oś dnia i DST, mieszane segmenty liczone raz, błędy walidacji kolekcji. |
| `exchange_test.go` | Konflikty importu po obu stronach i nierozstrzygnięte, powtórzony import jako no-op, stabilność skrótu przy przeformatowaniu, pomijanie grobowców i migawka desktopa, reguły odzyskiwania, starsze wersje kopii i pierwszeństwo schematu, komunikaty błędów, kodowanie kopii z rezerwą dla usuniętych wpisów, sortowanie po rozwiązaniu konfliktu. |
| `extra_test.go` | Round-trip nieznanych pól `Extra` dla wszystkich typów, pierwszeństwo pól znanych przy marshalu, puste tablice zamiast `null` przy zerowych slice'ach, stabilność digestu kopii po round-tripie encode/decode. |
| `helpers_test.go` | Tylko funkcje pomocnicze testów, bez własnych definicji. |
| `jsonx_test.go` | Formatowanie liczb i escapowanie stringów w stylu JS, kanoniczne stringify i kolejność kluczy UTF-16, legacy stringify, zachowanie dodatkowych pól w obie strony, polskie lowercase i porównania, formatowanie czasów trwania i etykiet, granice czasu, grupowanie dni i wpis bieżący. |
| `metrics_test.go` | Zwinięcie legacy, łączenie maksimów użycia, retencja i limity, cutoff i dzień ze zdarzenia, akcje store trafiające do usage, zwinięcie legacy przy flushu po imporcie, suspend i czyszczenie, cykl życia notatki. |
| `migration_test.go` | Fixture `backup-testowy.json` v2 migruje do v4, kształt świeżego stanu, migracja v1 dodaje tag i legacy revision, v3 usuwa zdarzenia i aktualizuje się, odrzucenie złej strefy i nieobsługiwanego schematu, komunikaty walidacji bazowej, deterministyczne ulepszenie wpisu i blokada, kształt round-trip legacy, wymóg taga wersjonowanego. |
| `partial_test.go` | Eksporty częściowe: okno dnia z całymi wpisami, reguły `since`, dokładność pól, klucz zapasowy manifestu, odrzucenie klasyfikacji bez klastra, puste wybory i tylko-bieżący, włączanie logów, brak pól partial lokalnie po round-trip, import częściowy zachowuje wpisy spoza zakresu, migawka desktopa używa `exportedAt`, lokalna sesja bez odzyskiwania, odrzucanie nieprawidłowych pól partial, scenariusze zatrucia grobowcami. |
| `import_window_test.go` | Okno importu po eksporcie: eksport z działającym timerem i równość `exportedAt`/`lastBackupAt`, odrzucenie pakietu logów technicznych, rename/split/merge wpisów po eksporcie, ochrona wpisu dodanego po eksporcie, konflikt lokalnej edycji po eksporcie, adopcja otwartego timera tylko na pusty dziennik (przy obu działających zostaje lokalny), odrzucenie nieprawidłowej adoptowanej pary, fallback legacy dla chwili eksportu, porzucanie klasyfikacji usuniętych wpisów, no-op powtórnego importu i recepta przejęcia timera. |
| `storage_test.go` | Migracja-kopia łączy zdarzenia i nieudana kopia zostawia główny rekord nietknięty, skrót zgodny z niezależnym kanonicznym, round-trip generacji commit/hydrate, czyszczenie przy błędzie drugiej kolekcji, wykrycie zmiany konkurencyjnej karty przy publikacji, checkpoint migracji i ponowienie, quota i ponowienie po zdarzeniach, wczytanie pustego i przyszłego stanu, pierwszeństwa wersji efektywnej, blokada resetu przy samej przyszłej wersji, alias wersji 2 nadal migrujący, schemat wygrywa z aliasem, odrzucenie nieświeżego oczekiwanego stanu. |

## Testy e2e (`tests/e2e-go/`)

Bramkowanie projektami: scenariusze telefonowe wykonuje projekt `phone`, desktopowe projekt `desktop`, a pozostałe są pomijane (`test.skip` per specyfikacja). W pełnym biegu każdy test jest więc liczony raz jako wykonany i raz jako pominięty.

| Specyfikacja | Scenariusze (nazwy testów, skrócone) |
|---|---|
| `core.spec.mjs` (tylko phone) | Pusty interfejs: ekran powitalny zamiast licznika i przycisku Start; pomiar z notatką przetrwałą po przeładowaniu; przeładowanie offline pod kontrolą service workera pokazuje zapisany wpis. |
| `welcome.spec.mjs` (tylko phone) | Świeży kontekst: ekran powitalny z obiema opcjami, start usuwa go i uruchamia licznik; import z ekranu powitalnego zapisuje wpisy i usuwa ekran; anulowanie podglądu importu zostawia ekran powitalny; błędny plik z ekranu powitalnego pokazuje komunikat importu, a poprawny wybór go czyści. |
| `transfer.spec.mjs` (tylko phone) | Import fixture: podgląd niczego nie zapisuje, zapis daje wpisy w historii; pełny eksport v4 wraca do czystego kontekstu z tą samą liczbą wpisów; konflikt tego samego id rozstrzygany wyborem wersji z pliku; usunięcie wpisu wymaga dialogu; czyszczenie wszystkiego w dwóch krokach dialogu. |
| `import-window.spec.mjs` (tylko phone) | Eksport z działającym timerem startuje timer w świeżym kontekście; eksport po edycji AI (rename/split/merge) zachowuje lokalny timer. |
| `partial.spec.mjs` (tylko phone) | Eksport zakresu dnia jest częściowy (`partial: true`) i zawiera wpis. |
| `desktop.spec.mjs` (tylko desktop) | Atlas desktopa: licznik, pokrycie osi dnia, dodawanie klastra; przygotowanie żądania AI i eksportu decyzji jako pobierane pliki JSON. |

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
- Aktualny wynik bramki nie jest zapisywany w tym dokumencie — pokazuje go uruchomienie `node tools/check.mjs` oraz CI dla bieżącego kodu.
- [Architektura](architecture.md), [Mapa repozytorium](../README.md).
