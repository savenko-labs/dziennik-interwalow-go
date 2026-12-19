// Konfiguracja e2e dla wersji Go/WASM (katalog tests/e2e-go).
// Serwer dist stawia workflow CI (node tools/serve_dist.mjs), dlatego celowo
// nie ma tu webServer: lokalnie uruchom najpierw `bash tools/build.sh`
// i `node tools/serve_dist.mjs`, potem `npx playwright test -c playwright.go.config.mjs`.
import {defineConfig, devices} from '@playwright/test';

const baseURL = 'http://127.0.0.1:4173';

export default defineConfig({
  testDir: './tests/e2e-go',
  timeout: 60_000,
  expect: {timeout: 15_000},
  workers: 1,
  reporter: 'line',
  use: {
    baseURL,
    timezoneId: 'Europe/Warsaw',
    locale: 'pl-PL',
    trace: 'off',
  },
  projects: [
    {name: 'phone', use: {...devices['Pixel 7']}},
    {name: 'desktop', use: {...devices['Desktop Chrome'], viewport: {width: 1280, height: 800}}},
  ],
});
