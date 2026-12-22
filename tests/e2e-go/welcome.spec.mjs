import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {expect, test} from '@playwright/test';

test.beforeEach(async ({}, testInfo) => {
  test.skip(testInfo.project.name !== 'phone', 'Ten spec działa tylko w projekcie phone.');
});

const backupPath = fileURLToPath(new URL('../../backup-testowy.json', import.meta.url));

async function openWelcome(page) {
  await page.goto('/');
  await expect(page.locator('#welcome')).toBeVisible();
}

async function chooseWelcomeFile(page, file) {
  const [fileChooser] = await Promise.all([
    page.waitForEvent('filechooser'),
    page.locator('#welcomeImport').click(),
  ]);
  await fileChooser.setFiles(file);
  await expect(page.locator('#review')).toBeVisible();
}

async function persistImport(page) {
  await page.locator('#persistImport').click();
  await expect.poll(async () => page.locator('#entries details').count())
    .toBeGreaterThan(0);
}

async function openHistoryDetails(page) {
  await page.locator('#entries details').evaluateAll(els => els.forEach(el => { el.open = true; }));
}

async function waitDialog(page, expectedOpen) {
  await expect.poll(() => page.locator('#dialog').evaluate(el => el.open)).toBe(expectedOpen);
}

test('świeży kontekst: ekran powitalny z obiema opcjami, start usuwa go i uruchamia licznik', async ({page}) => {
  await openWelcome(page);
  await expect(page.locator('#welcomeStart')).toBeVisible();
  await expect(page.locator('#welcomeStart')).toBeEnabled();
  await expect(page.locator('#welcomeStart')).toContainText('Rozpocznij pomiar');
  await expect(page.locator('#welcomeImport')).toBeVisible();
  await expect(page.locator('#welcomeImport')).toContainText('Kontynuuj z pliku');
  await expect(page.locator('#importStatus')).toHaveCount(0);
  await expect(page.locator('#timer')).toHaveCount(0);
  await expect(page.locator('#openAnalysis')).toBeHidden();
  const startBg = await page.locator('#welcomeStart').evaluate(el => getComputedStyle(el).backgroundColor);
  const importBg = await page.locator('#welcomeImport').evaluate(el => getComputedStyle(el).backgroundColor);
  expect(startBg).toBe(importBg);
  expect(startBg).not.toBe('rgb(54, 107, 205)');

  await page.locator('#welcomeStart').click();
  await expect(page.locator('#welcome')).toHaveCount(0);
  await expect(page.locator('#timer')).toBeVisible();
  await expect(page.locator('#runState')).toBeVisible();
});

test('świeży kontekst: import z ekranu powitalnego zapisuje wpisy i usuwa ekran powitalny', async ({page}) => {
  await openWelcome(page);
  await chooseWelcomeFile(page, backupPath);
  await expect(page.locator('#reviewSummary')).not.toBeEmpty();
  await expect(page.locator('#entries details')).toHaveCount(0);

  await persistImport(page);
  await expect(page.locator('#welcome')).toHaveCount(0);
  await openHistoryDetails(page);
  await expect(page.locator('#entries')).toContainText('przerwa');
});

test('świeży kontekst: anulowanie podglądu importu zostawia ekran powitalny', async ({page}) => {
  await openWelcome(page);
  await chooseWelcomeFile(page, backupPath);

  await page.locator('#cancelReview').click();
  await expect(page.locator('#review')).toBeHidden();
  await expect(page.locator('#welcome')).toBeVisible();
  await expect(page.locator('#timer')).toHaveCount(0);
});

test('świeży kontekst: błędny plik z ekranu powitalnego pokazuje komunikat importu', async ({page}) => {
  await openWelcome(page);
  await page.locator('#importFile').setInputFiles({
    name: 'zepsuty.json', mimeType: 'application/json',
    buffer: Buffer.from('to nie jest JSON', 'utf8'),
  });

  await expect(page.locator('#importStatus')).toBeVisible();
  await expect(page.locator('#importStatus')).toContainText('Nie można otworzyć kopii');
  await expect(page.locator('#review')).toBeHidden();
  await expect(page.locator('#welcome')).toBeVisible();
  await expect(page.locator('#timer')).toHaveCount(0);

  // Kolejny, poprawny wybór czyści komunikat błędu (istniejący przepływ
  // zeruje importStatus przed otwarciem podglądu).
  await page.locator('#importFile').setInputFiles(backupPath);
  await expect(page.locator('#review')).toBeVisible();
  await expect(page.locator('#importStatus')).toHaveCount(0);
});

test('uszkodzony zapis: wariant powitalny pobiera surowe dane, a czyszczenie wraca do zwykłego ekranu', async ({page}) => {
  const raw = 'to nie jest JSON';
  await page.addInitScript(value => {
    localStorage.setItem('dziennik-interwalow-v1', value);
  }, raw);
  await page.goto('/');

  await expect(page.locator('#welcome')).toBeVisible();
  await expect(page.locator('#welcomeTitle')).toHaveText('Nie można odczytać zapisanych danych');
  await expect(page.locator('#welcomeStart')).toHaveCount(0);
  await expect(page.locator('#welcomeImport')).toHaveCount(0);
  await expect(page.locator('#importFile')).toHaveCount(0);
  await expect(page.locator('#downloadRaw')).toBeVisible();
  await expect(page.locator('#downloadRaw')).toContainText('Pobierz zapisane dane');
  await expect(page.locator('#storageError')).toBeHidden();

  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.locator('#downloadRaw').click(),
  ]);
  expect(download.suggestedFilename()).toMatch(/^nieczytelne-dane-.*\.txt$/);
  const content = (await readFile(await download.path())).toString('utf8');
  expect(content).toBe(raw);

  await page.locator('#clear').click();
  await waitDialog(page, true);
  await page.locator('#confirmDialog').click();
  await waitDialog(page, true);
  await page.locator('#confirmDialog').click();
  await waitDialog(page, false);

  await expect(page.locator('#welcomeStart')).toBeVisible();
  await expect(page.locator('#downloadRaw')).toHaveCount(0);
});
