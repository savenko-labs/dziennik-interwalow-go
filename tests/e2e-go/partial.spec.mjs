import {readFile} from 'node:fs/promises';
import {expect, test} from '@playwright/test';

test.beforeEach(async ({}, testInfo) => {
  test.skip(testInfo.project.name !== 'phone', 'Ten spec działa tylko w projekcie phone.');
});

async function openApp(page) {
  await page.goto('/');
  // Świeży, pusty dziennik na telefonie pokazuje ekran powitalny zamiast
  // głównego ekranu; pomiar zaczyna przycisk #welcomeStart.
  await expect(page.locator('#welcome')).toBeVisible();
}

async function startMeasurement(page) {
  const welcomeStart = page.locator('#welcomeStart');
  if (await welcomeStart.isVisible()) {
    await welcomeStart.click();
  } else {
    await page.locator('#measure').click();
  }
  await expect(page.locator('#measure')).toHaveText('Koniec interwału');
}

async function createEntry(page, note) {
  await startMeasurement(page);
  await page.locator('#measure').click();
  await expect(page.locator('#editor')).toBeVisible();
  await page.locator('#note').fill(note);
  await page.waitForTimeout(300);
  await page.getByRole('button', {name: 'Gotowe', exact: true}).click();
  await expect(page.locator('#editor')).toBeHidden();
}

test('eksport zakresu dnia jest częściowy (partial: true) i zawiera wpis', async ({page}) => {
  await openApp(page);
  await createEntry(page, 'Częściowy e2e');

  const opened = await page.locator('#backupPanel').evaluate(el => el.open);
  if (!opened) await page.getByText('Ustawienia i dane', {exact: true}).click();
  await page.locator('#exportRange').selectOption('day');

  const [download] = await Promise.all([
    page.waitForEvent('download'),
    page.locator('#downloadFile').click(),
  ]);
  const parsed = JSON.parse((await readFile(await download.path())).toString('utf8'));
  expect(parsed.partial).toBe(true);
  expect(Array.isArray(parsed.entries)).toBe(true);
  expect(parsed.entries.length).toBeGreaterThan(0);
  expect(parsed.entries.map(entry => entry.note)).toContain('Częściowy e2e');
});
