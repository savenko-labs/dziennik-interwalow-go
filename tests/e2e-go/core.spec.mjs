import {expect, test} from '@playwright/test';

// Specyfikacje tego pliku działają tylko w projekcie phone.
test.beforeEach(async ({}, testInfo) => {
  test.skip(testInfo.project.name !== 'phone', 'Ten spec działa tylko w projekcie phone.');
});

async function openApp(page) {
  await page.goto('/');
  await expect(page.locator('#measure')).toBeVisible();
  await expect(page.locator('#measure')).toBeEnabled();
}

async function openHistoryDetails(page) {
  await page.locator('#entries details').evaluateAll(els => els.forEach(el => { el.open = true; }));
}

// Zakończony interwał z notatką: Start -> Koniec -> edytor -> Gotowe.
async function createEntry(page, note) {
  await page.locator('#measure').click();
  await expect(page.locator('#measure')).toHaveText('Koniec interwału');
  await page.locator('#measure').click();
  await expect(page.locator('#editor')).toBeVisible();
  await expect(page.locator('#note')).toBeVisible();
  await page.locator('#note').fill(note);
  await page.getByRole('button', {name: 'Gotowe', exact: true}).click();
  await expect(page.locator('#editor')).toBeHidden();
}

async function waitControlled(page) {
  await page.evaluate(() => navigator.serviceWorker.ready.then(() => true));
  if (!await page.evaluate(() => !!navigator.serviceWorker.controller)) await page.reload();
  await page.waitForFunction(() => navigator.serviceWorker.controller?.state === 'activated');
}

test('pusty interfejs: brak #stop, Start widoczny i aktywny', async ({page}) => {
  await openApp(page);
  await expect(page.locator('#stop')).toHaveCount(0);
  await expect(page.locator('#measure')).toBeVisible();
  await expect(page.locator('#measure')).toBeEnabled();
  await expect(page.locator('#measure')).toHaveText('Start');
  await expect(page.locator('#runState')).toBeHidden();
  await expect(page.locator('#editor')).toBeHidden();
});

test('pomiar: Start uruchamia licznik, Koniec otwiera edytor, notatka zostaje po przeładowaniu', async ({page}) => {
  await openApp(page);
  await page.locator('#measure').click();
  await expect(page.locator('#runState')).toBeVisible();
  await expect(page.locator('#measure')).toHaveText('Koniec interwału');

  const initialTimer = (await page.locator('#timer').innerText()).trim();
  await expect.poll(async () => (await page.locator('#timer').innerText()).trim()).not.toBe(initialTimer);

  await page.locator('#measure').click();
  await expect(page.locator('#editor')).toBeVisible();
  await expect(page.locator('#note')).toBeVisible();
  await page.locator('#note').fill('Notatka e2e Go');
  await page.waitForTimeout(300);
  await page.getByRole('button', {name: 'Gotowe', exact: true}).click();
  await expect(page.locator('#editor')).toBeHidden();
  await expect(page.locator('#measure')).toBeFocused();

  await page.reload();
  await openHistoryDetails(page);
  await expect(page.locator('#entries')).toContainText('Notatka e2e Go');
});

test('offline: po aktywacji service workera przeładowanie bez sieci pokazuje zapisany wpis', async ({page, context}) => {
  await openApp(page);
  await createEntry(page, 'Notatka offline e2e');
  await waitControlled(page);

  await context.setOffline(true);
  try {
    await page.reload();
    await expect(page.locator('#measure')).toBeVisible();
    await expect(page.locator('#measure')).toBeEnabled();
    await openHistoryDetails(page);
    await expect(page.locator('#entries')).toContainText('Notatka offline e2e');
  } finally {
    await context.setOffline(false);
  }
});
