import {readFile} from 'node:fs/promises';
import {fileURLToPath} from 'node:url';
import {expect, test} from '@playwright/test';

test.beforeEach(async ({}, testInfo) => {
  test.skip(testInfo.project.name !== 'phone', 'Ten spec działa tylko w projekcie phone.');
});

const backupPath = fileURLToPath(new URL('../../backup-testowy.json', import.meta.url));
const button = (page, name) => page.getByRole('button', {name, exact: true});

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

async function openDetails(page, panelSelector, summaryText) {
  const open = await page.locator(panelSelector).evaluate(el => el.open);
  if (!open) await page.getByText(summaryText, {exact: true}).click();
}

async function openSettings(page) {
  await openDetails(page, '#backupPanel', 'Ustawienia i dane');
}

async function openRestore(page) {
  await openSettings(page);
  await openDetails(page, '#advancedPanel', 'Przywracanie i usuwanie danych');
}

async function openHistoryDetails(page) {
  await page.locator('#entries details').evaluateAll(els => els.forEach(el => { el.open = true; }));
}

async function previewFile(page, file) {
  // Na ekranie powitalnym panel kopii nie jest renderowany; ten sam
  // #importFile (i ten sam przepływ podglądu) jest częścią widoku
  // powitalnego, więc plik można wybrać bez otwierania panelu.
  if (await page.locator('#welcome').isVisible()) {
    await page.locator('#importFile').setInputFiles(file);
  } else {
    await openRestore(page);
    await page.locator('#importFile').setInputFiles(file);
  }
  await expect(page.locator('#review')).toBeVisible();
}

async function persistImport(page) {
  await page.locator('#persistImport').click();
  await expect.poll(async () => page.locator('#entries details').count())
    .toBeGreaterThan(0);
}

async function downloadJson(page, trigger) {
  const [download] = await Promise.all([page.waitForEvent('download'), trigger.click()]);
  return {name: download.suggestedFilename(), buffer: await readFile(await download.path())};
}

async function exportFull(page) {
  await openSettings(page);
  await page.locator('#exportRange').selectOption('all');
  return downloadJson(page, page.locator('#downloadFile'));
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

async function waitDialog(page, expectedOpen) {
  await expect.poll(() => page.locator('#dialog').evaluate(el => el.open)).toBe(expectedOpen);
}

test('import backup-testowy.json: podgląd nic nie zapisuje, zapis daje wpisy w historii', async ({page}) => {
  await openApp(page);
  await previewFile(page, backupPath);
  await expect(page.locator('#reviewSummary')).not.toBeEmpty();
  await expect(page.locator('#entries details')).toHaveCount(0);

  await persistImport(page);
  await openHistoryDetails(page);
  await expect(page.locator('#entries')).toContainText('przerwa');
});

test('eksport pełny (schemaVersion 4) wraca do czystego kontekstu z tą samą liczbą wpisów', async ({page, browser}) => {
  await openApp(page);
  await createEntry(page, 'Eksport e2e');
  const outbound = await exportFull(page);
  const parsed = JSON.parse(outbound.buffer.toString('utf8'));
  expect(parsed.schemaVersion).toBe(4);
  expect(Array.isArray(parsed.entries)).toBe(true);
  expect(parsed.entries).toHaveLength(1);
  expect(parsed.entries[0].note).toBe('Eksport e2e');

  const clean = await browser.newContext();
  try {
    const restored = await clean.newPage();
    await openApp(restored);
    await previewFile(restored, {
      name: 'kopia-eksport.json', mimeType: 'application/json', buffer: outbound.buffer,
    });
    await persistImport(restored);
    const again = JSON.parse((await exportFull(restored)).buffer.toString('utf8'));
    expect(again.entries).toHaveLength(parsed.entries.length);
    expect(again.entries[0].note).toBe('Eksport e2e');
  } finally {
    await clean.close();
  }
});

test('konflikt tego samego id: wybór wersji z pliku aktualizuje notatkę', async ({page}) => {
  await openApp(page);
  await createEntry(page, 'Wersja lokalna');
  const outbound = await exportFull(page);
  const mutated = JSON.parse(outbound.buffer.toString('utf8'));
  mutated.entries[0].note = 'Wersja z pliku';
  // Snapshot predates the local entry, so the entry is protected and the
  // same-ID difference stays a real conflict instead of a window replace.
  mutated.exportedAt = mutated.entries[0].start - 1;

  await previewFile(page, {
    name: 'konflikt.json', mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(mutated), 'utf8'),
  });
  const incoming = page.getByRole('radio', {name: /Z pliku/});
  await expect(incoming).toBeVisible();
  await expect(page.locator('#persistImport')).toBeDisabled();
  await incoming.check();
  await page.locator('#persistImport').click();

  await openHistoryDetails(page);
  await expect(page.locator('#entries')).toContainText('Wersja z pliku');
});

test('usunięcie wpisu z edytora wymaga potwierdzenia w dialogu', async ({page}) => {
  await openApp(page);
  await startMeasurement(page);
  await page.locator('#measure').click();
  await expect(page.locator('#editor')).toBeVisible();
  await page.locator('#note').fill('Do usunięcia');
  await page.waitForTimeout(300);

  await page.locator('#delete').click();
  await waitDialog(page, true);
  await page.locator('#confirmDialog').click();
  await waitDialog(page, false);
  await expect(page.locator('#editor')).toBeHidden();

  await openHistoryDetails(page);
  await expect(page.locator('#entries')).not.toContainText('Do usunięcia');
});

test('wyczyść wszystko w dwóch krokach dialogu', async ({page}) => {
  await openApp(page);
  await createEntry(page, 'Do wyczyszczenia');
  await openSettings(page);
  await openDetails(page, '#advancedPanel', 'Przywracanie i usuwanie danych');

  await page.locator('#clear').click();
  await waitDialog(page, true);
  await page.locator('#confirmDialog').click();
  await waitDialog(page, true);
  await page.locator('#confirmDialog').click();
  await waitDialog(page, false);

  await expect(page.locator('#entries details')).toHaveCount(0);
  // Po wyczyszczeniu dziennik jest znów pusty, więc na telefonie wraca
  // ekran powitalny zamiast pustej historii.
  await expect(page.locator('#welcome')).toBeVisible();
});

test('panel kopii: kontrolki mają jednakowy rozmiar', async ({page}) => {
  await openApp(page);
  await createEntry(page, 'Rozmiary panelu e2e');
  await openRestore(page);

  const ids = ['#exportRange', '#downloadFile', '#downloadLogs', '#importBackup', '#clear'];
  // Jedno położenie scrolla dla wszystkich pomiarów: boundingBox liczy
  // pozycję względem viewportu, więc scroll między elementami
  // zepsułby porównanie odstępu.
  await page.locator('#backupPanel > summary').scrollIntoViewIfNeeded();
  const boxes = {};
  for (const id of ids) {
    const locator = page.locator(id);
    await expect(locator).toBeVisible();
    boxes[id] = await locator.boundingBox();
    expect(boxes[id], `${id} boundingBox`).not.toBeNull();
  }

  const widths = ids.map(id => boxes[id].width);
  const heights = ids.map(id => boxes[id].height);
  for (const id of ids) {
    expect(Math.abs(boxes[id].width - widths[0]), `${id} width vs #exportRange`).toBeLessThanOrEqual(1);
    expect(Math.abs(boxes[id].height - heights[0]), `${id} height vs #exportRange`).toBeLessThanOrEqual(1);
    expect(boxes[id].height, `${id} height >= 52`).toBeGreaterThanOrEqual(52);
  }
  expect(boxes['#downloadLogs'].y,
    '#downloadLogs starts below #downloadFile with a gap')
    .toBeGreaterThanOrEqual(boxes['#downloadFile'].y + boxes['#downloadFile'].height + 4);
});
