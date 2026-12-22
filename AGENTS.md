# Instrukcje dla agentów

To repozytorium jest publiczne. Katalog `private/` zawiera prywatne dokumenty właściciela. Czytaj je jako kontekst dotyczący architektury i wizji produktu.

Główne repozytorium nigdy nie śledzi `private/`. Nie przenoś dokumentów poza ten katalog i nie kopiuj ich treści do plików śledzonych przez główne repozytorium, w tym do komentarzy w kodzie i README, ani do komunikatów commitów głównego repozytorium.

Po każdej zmianie plików w `private/` Lead robi commit w osobnym lokalnym repozytorium Git w `private/` (agent kodujący nie zapisuje do żadnego `.git`). Nie dodawaj do niego żadnego remote, chyba że właściciel wprost o to poprosi.

## Projekt i zasady pracy

„Dziennik interwałów” to osobista PWA do śledzenia czasu (Android, obsługa jedną ręką), też projekt portfolio. To eksperymentalny wariant Go + WASM (go-app), bez bibliotek JS i CDN; logika aplikacji jest w Go (`cmd/app`, `internal/journal`), JS tylko jako wygenerowany bootstrap. Wdrożenie: Cloudflare Workers Static Assets pod stałym adresem w roocie originu (dane są przypisane do origin, adres nie może się zmienić). Wizję docelową czytaj z `private/architecture.md` (oznaczoną jako wizję, nie opis bieżącego stanu) i `private/pomysly.md`; opis zaimplementowanego systemu jest w `docs/architecture.md`. Sprzeczności między wizją a kodem zgłaszaj w raporcie.

- **Dane użytkownika są najważniejsze.** Zmiany schematu tylko z migracją i zgodnością ze starymi kopiami JSON (w tym `backup-testowy.json`). Zapis nie może nadpisać danych nowszej wersji. Import niczego nie zapisuje przed podglądem i potwierdzeniem.
- **Offline-first.** Aplikacja ma działać w trybie samolotowym; wersję release stempluje `tools/build.sh` (hash źródeł i wasm).
- **Testy.** Logikę danych (import, migracje, konflikty) pokrywaj testami Go w `internal/journal/*_test.go` (natywny `go test`). Testy przeglądarkowe (Playwright) są w `tests/e2e-go/`.
- **Typy.** Typy domeny są w Go (`internal/journal/types.go`); pakiet domenowy nie importuje `syscall/js` ani go-app.
- **Kontrola.** Przed raportem uruchom `node tools/check.mjs` (gofmt, vet, testy Go, build wasm i dist). Raport bez przechodzącej kontroli to raport o blokadzie.
- **Git.** W trakcie developmentu commituj spójne przyrosty normalnie, a po zielonym `node tools/check.mjs` pushuj `main`, żeby telefon od razu dostał nową wersję; nigdy nie zostawiaj skończonej pracy tylko lokalnie w drzewie roboczym. Pracuj bezpośrednio na `main`, chyba że zmiana jest duża albo równoległa (wtedy gałąź zadania lub worktree).
- **Commity.** Przestrzegaj konwencji Conventional Commits: `<type>: <English summary>`, typy `feat`, `fix`, `refactor`, `test`, `docs`, `ci`, `chore`; opis po angielsku, małą literą, tryb rozkazujący, bez kropki, np. `feat: compact technical logs with 30-day retention`. Nie używaj polskich opisów w tematach commitów.
- **Zamknięcie pracy.** Gdy użytkownik zleci commit i push, po commicie lokalnie zmerguj zmiany do `main`, zsynchronizuj `main` z `origin/main` i wypchnij `main`. Nie zostawiaj zmian tylko na gałęzi feature, chyba że użytkownik wprost poprosi o branch/PR.
- **Blokady.** Gdy coś Cię blokuje (uprawnienia, sandbox, brak narzędzia), zatrzymaj się i opisz dokładnie co. Nie obchodź tego kopią repo ani innym obejściem i nie raportuj sukcesu kroku, którego nie wykonałeś w prawdziwym repo.
- **Właściciel** nie wykonuje ręcznych kroków w terminalu. Projektuj tak, żeby testował na telefonie (Android) i laptopie (Windows).
- **Raport na koniec:** co zrobiłeś, decyzje projektowe i powody, wynik `node tools/check.mjs`, czego nie dało się zweryfikować bez telefonu, kroki testu na urządzeniach.
- **Research przed kodem.** Gdy zadanie mówi „research” lub „propozycja”, nie zmieniaj kodu. Propozycję zapisz w `private/research/<temat>.md`: kontekst, warianty z kompromisami, rekomendacja, ryzyka dla danych, plan małych kroków. Implementacja dopiero po zatwierdzeniu przez właściciela.
- **Dane do testów.** Testy korzystają tylko z danych syntetycznych i `backup-testowy.json`. Prawdziwe dane właściciela nigdy nie trafiają do repozytorium.
- **CI.** Przed commitem i push na `main` uruchom lokalnie `node tools/check.mjs` oraz e2e; GitHub Actions na wypchniętym `main` musi zakończyć się zielono.
