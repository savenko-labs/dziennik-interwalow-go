import {readFile} from 'node:fs/promises';
import {expect, test} from '@playwright/test';

// Specyfikacje tego pliku działają tylko w projekcie desktop.
test.beforeEach(async ({}, testInfo) => {
  test.skip(testInfo.project.name !== 'desktop', 'Ten spec działa tylko w projekcie desktop.');
});

const T = text => Date.parse(text);
const packet = {
  schemaVersion: 3,
  session: null, current: null, editor: null, wake: false, filter: 'today', lastBackupAt: null,
  entries: [{
    id: 'e2e-desktop-1',
    start: T('2026-01-15T10:00:00+01:00'), end: T('2026-01-15T10:02:00+01:00'),
    note: 'Desktop e2e', tag: '', blocked: false,
  }],
};

async function openPanel(page, panelSelector, summaryText) {
  const open = await page.locator(panelSelector).evaluate(el => el.open);
  if (!open) await page.getByText(summaryText, {exact: true}).click();
}

async function seedDesktop(page) {
  await page.goto('/');
  await expect(page.locator('#atlas')).toBeVisible();
  await openPanel(page, '#backupPanel', 'Ustawienia i dane');
  await openPanel(page, '#advancedPanel', 'Przywracanie i usuwanie danych');
  await page.locator('#importFile').setInputFiles({
    name: 'desktop.json', mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(packet), 'utf8'),
  });
  await expect(page.locator('#review')).toBeVisible();
  await page.locator('#persistImport').click();
  await expect(page.locator('#atlasCount')).toContainText('Zapisane interwały: 1');
}

async function waitDialogOpen(page, selector, expectedOpen) {
  await expect.poll(() => page.locator(selector).evaluate(el => el.open)).toBe(expectedOpen);
}

async function downloadJsonText(page, trigger) {
  const [download] = await Promise.all([page.waitForEvent('download'), trigger.click()]);
  return (await readFile(await download.path())).toString('utf8');
}

test('atlas desktopa pokazuje licznik, oś dnia ma pokrycie, klaster da się dodać', async ({page}) => {
  await seedDesktop(page);
  await expect(page.locator('#atlas')).toBeVisible();
  await expect(page.locator('#atlasCount')).toContainText('Zapisane interwały: 1');

  await page.locator('#openAnalysis').click();
  await waitDialogOpen(page, '#analysis', true);
  await expect(page.locator('#analysis')).toBeVisible();
  await expect(page.locator('#atlasTab-day')).toBeVisible();
  await expect(page.locator('#atlasTab-trends')).toBeVisible();
  await expect(page.locator('.atlas-tabs button')).toHaveCount(4);
  await page.locator('#atlasTab-activities').click();
  await expect(page.locator('#activitySearch')).toBeVisible();
  await expect(page.locator('#activityPeriod-all')).toHaveCount(0);
  await page.locator('#atlasTab-day').click();

  await page.locator('#axisDate').evaluate((el, value) => {
    el.value = value;
    el.dispatchEvent(new Event('change', {bubbles: true}));
    el.dispatchEvent(new Event('input', {bubbles: true}));
  }, '2026-01-15');
  await expect(page.locator('#axisSummary')).toContainText(/pokrycie/i);

  const clustersDetails = page.locator('#clusterName').evaluateHandle(el => el.closest('details'));
  if (!(await (await clustersDetails).evaluate(el => el.open))) {
    await page.getByText('Klastry i źródła', {exact: true}).click();
  }
  await page.locator('#clusterName').fill('E2E klaster');
  await page.locator('#addCluster').click();
  await expect(page.locator('#clusterList')).toContainText('E2E klaster');

  await page.locator('#closeAnalysis').click();
  await waitDialogOpen(page, '#analysis', false);
});

test('AI: przygotowanie żądania pobiera JSON, a eksport decyzji też pobiera JSON', async ({page}) => {
  await seedDesktop(page);
  await page.locator('#openAnalysis').click();
  await waitDialogOpen(page, '#analysis', true);

  const aiDetails = page.locator('#aiPrepare').evaluateHandle(el => el.closest('details'));
  if (!(await (await aiDetails).evaluate(el => el.open))) {
    await page.getByText('Klasyfikacja z własnym modelem', {exact: true}).click();
  }

  await page.locator('#aiPrepare').click();
  await expect(page.locator('#requestPanel')).toBeVisible();

  const requestText = await downloadJsonText(page, page.locator('#aiDownload'));
  const request = JSON.parse(requestText);
  expect(typeof request).toBe('object');
  expect(request).not.toBeNull();

  const decisionsText = await downloadJsonText(page, page.locator('#decisionsExport'));
  const decisions = JSON.parse(decisionsText);
  expect(typeof decisions).toBe('object');
  expect(decisions).not.toBeNull();
});
