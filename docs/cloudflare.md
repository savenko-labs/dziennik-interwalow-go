# Wdrożenie na Cloudflare (Workers Builds)

Aplikacja Go/WASM buduje się do katalogu `dist/` (`bash tools/build.sh`) i jest
serwowana jako statyczne assets Workera. Adres produkcyjny ma postać:
`https://dziennik-interwalow-go.<konto>.workers.dev`

## Pola dashboardu (Workers Builds)

| Pole | Wartość |
|---|---|
| Repo | `savenko-labs/dziennik-interwalow-go` |
| Production branch | `main` |
| Build command | `bash tools/build.sh` |
| Deploy command | `npx wrangler deploy` |
| Root directory | `/` |

Katalog assets określa `wrangler.toml` (`[assets] directory = "./dist"`), więc
Workers Builds nie potrzebuje osobnego ustawienia outputu dla samego deployu.
Jeżeli dashboard przy pierwszym wdrożeniu poprosi o katalog wyjściowy builda,
podaj `./dist`. **Pola dashboardu potwierdź przy pierwszym wdrożeniu** —
Cloudflare może zmienić nazwy pól i sposób przekazywania katalogu assets.

## Kroki właściciela

1. W dashboardzie Cloudflare otwórz Workers & Pages i dodaj Worker z integracją git.
2. Podłącz repo `savenko-labs/dziennik-interwalow-go`.
3. Ustaw pola z tabeli powyżej (gałąź `main`, build `bash tools/build.sh`).
4. Zapisz i uruchom pierwsze wdrożenie.
5. Sprawdź, czy aplikacja otwiera się pod adresem `*.workers.dev`, czy nagłówki
   z `dist/_headers` są aktywne (m.in. `/web/app.wasm` z `no-cache`), a ikony
   i manifest ładują się z tego samego origina.

## Aktualizacje

Push na `main` uruchamia build (`bash tools/build.sh`) i deploy
(`npx wrangler deploy`). Każda zmiana źródeł zmienia stempel wersji
(`BuildVersion`, hash źródeł i assetów), więc service worker pobiera nowy
cache zamiast serwować starą wersję aplikacji.

Dane użytkownika są w pamięci przeglądarki (origin), więc zmiana wdrożenia
nie przenosi danych między adresami `workers.dev` a dawnym GitHub Pages —
przed migracją origina pobierz pełną kopię JSON z aplikacji.
