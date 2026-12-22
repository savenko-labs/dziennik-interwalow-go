import {readFile} from 'node:fs/promises';
import {devices, expect, test} from '@playwright/test';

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

test('running timer export starts the timer in a fresh context', async ({page, browser}) => {
  await openApp(page);
  await startMeasurement(page);

  const outboundA = await exportFull(page);
  const parsedA = JSON.parse(outboundA.buffer.toString('utf8'));
  expect(typeof parsedA.current?.start).toBe('number');
  const startA = parsedA.current.start;
  expect(typeof parsedA.exportedAt).toBe('number');
  expect(parsedA.exportedAt).toBeGreaterThan(0);

  const ctxB = await browser.newContext({...devices['Pixel 7']});
  try {
    const pageB = await ctxB.newPage();
    await openApp(pageB);
    await previewFile(pageB, {
      name: 'a.json', mimeType: 'application/json', buffer: outboundA.buffer,
    });
    await expect(pageB.locator('#persistImport')).toBeEnabled();
    await pageB.locator('#persistImport').click();
    await expect(pageB.locator('#measure')).toHaveText('Koniec interwału');
    await expect(pageB.locator('#runState')).toBeVisible();

    await pageB.locator('#measure').click();
    await expect(pageB.locator('#editor')).toBeVisible();
    await pageB.locator('#note').fill('Z drugiej kopii');
    await pageB.waitForTimeout(300);
    await pageB.getByRole('button', {name: 'Gotowe', exact: true}).click();
    await expect(pageB.locator('#editor')).toBeHidden();

    const outboundB = await exportFull(pageB);
    const parsedB = JSON.parse(outboundB.buffer.toString('utf8'));
    expect(Array.isArray(parsedB.entries)).toBe(true);
    expect(parsedB.entries.some(entry => entry.start === startA)).toBe(true);
  } finally {
    await ctxB.close();
  }
});

test('AI-edited export renames, splits and merges entries and keeps the local timer', async ({page, browser}) => {
  await openApp(page);
  await createEntry(page, 'Alfa');
  await createEntry(page, 'Beta');
  await createEntry(page, 'Gamma');
  await createEntry(page, 'Delta');

  const outboundA = await exportFull(page);
  const parsedA = JSON.parse(outboundA.buffer.toString('utf8'));
  const alfa = parsedA.entries.find(entry => entry.note === 'Alfa');
  const beta = parsedA.entries.find(entry => entry.note === 'Beta');
  const gamma = parsedA.entries.find(entry => entry.note === 'Gamma');
  const delta = parsedA.entries.find(entry => entry.note === 'Delta');
  expect(alfa).toBeTruthy();
  expect(beta).toBeTruthy();
  expect(gamma).toBeTruthy();
  expect(delta).toBeTruthy();

  const mutated = JSON.parse(outboundA.buffer.toString('utf8'));
  // Dropping the auto-created empty gap entries as well: the AI file
  // keeps only the four named entries, so the window rule removes the
  // empty ones from B too.
  mutated.entries = mutated.entries.filter(
    entry => ['Alfa', 'Beta', 'Gamma', 'Delta'].includes(entry.note));
  const mAlfa = mutated.entries.find(entry => entry.note === 'Alfa');
  mAlfa.note = 'Alfa po poprawce AI';

  const mBeta = mutated.entries.find(entry => entry.note === 'Beta');
  const mid = Math.round((mBeta.start + mBeta.end) / 2);
  const split1 = {...mBeta, id: crypto.randomUUID(), start: mBeta.start, end: mid, note: 'Beta cz. 1'};
  const split2 = {...mBeta, id: crypto.randomUUID(), start: mid, end: mBeta.end, note: 'Beta cz. 2'};
  if ('revisionId' in mBeta) {
    split1.revisionId = crypto.randomUUID();
    split2.revisionId = crypto.randomUUID();
  }
  if ('previousRevisionId' in mBeta) {
    split1.previousRevisionId = null;
    split2.previousRevisionId = null;
  }

  const mGamma = mutated.entries.find(entry => entry.note === 'Gamma');
  mGamma.end = delta.end;
  mGamma.note = 'Gamma i Delta po połączeniu';

  mutated.entries = mutated.entries
    .filter(entry => entry.note !== 'Delta')
    .flatMap(entry => entry.note === 'Beta' ? [split1, split2] : [entry]);
  const bufferB = Buffer.from(JSON.stringify(mutated), 'utf8');

  const ctxB = await browser.newContext({...devices['Pixel 7']});
  try {
    const pageB = await ctxB.newPage();
    await openApp(pageB);
    await previewFile(pageB, {
      name: 'a.json', mimeType: 'application/json', buffer: outboundA.buffer,
    });
    await persistImport(pageB);
    const outboundBaseline = await exportFull(pageB);
    const baselineNotes = JSON.parse(outboundBaseline.buffer.toString('utf8')).entries
      .map(entry => entry.note);
    expect(baselineNotes).toEqual(expect.arrayContaining(['Alfa', 'Beta', 'Gamma', 'Delta']));

    // The baseline import may already have adopted the running timer
    // from A's export (A auto-starts the next measurement); only start
    // B's own timer when none is running.
    if (!(await pageB.locator('#measure').innerText()).includes('Koniec interwału')) {
      await pageB.locator('#measure').click();
      await expect(pageB.locator('#measure')).toHaveText('Koniec interwału');
    }

    const outboundRunning = await exportFull(pageB);
    const parsedRunning = JSON.parse(outboundRunning.buffer.toString('utf8'));
    expect(typeof parsedRunning.current?.start).toBe('number');
    const startB = parsedRunning.current.start;

    await previewFile(pageB, {
      name: 'b.json', mimeType: 'application/json', buffer: bufferB,
    });
    await expect(pageB.locator('#review')).toBeVisible();
    await expect(pageB.getByRole('radio', {name: /Z pliku/})).toHaveCount(0);
    await expect(pageB.locator('#persistImport')).toBeEnabled();
    await persistImport(pageB);
    await expect(pageB.locator('#entries')).toContainText('Gamma i Delta po połączeniu');

    await expect(pageB.locator('#measure')).toHaveText('Koniec interwału');
    const outboundFinal = await exportFull(pageB);
    const parsedFinal = JSON.parse(outboundFinal.buffer.toString('utf8'));
    expect(parsedFinal.current?.start).toBe(startB);
    expect(parsedFinal.entries).toHaveLength(4);

    const notes = parsedFinal.entries.map(entry => entry.note);
    expect(notes).toEqual(expect.arrayContaining([
      'Alfa po poprawce AI',
      'Beta cz. 1',
      'Beta cz. 2',
      'Gamma i Delta po połączeniu',
    ]));

    const ids = parsedFinal.entries.map(entry => entry.id);
    expect(ids).not.toContain(beta.id);
    expect(ids).not.toContain(delta.id);

    const merged = parsedFinal.entries.find(entry => entry.id === gamma.id);
    expect(merged).toBeTruthy();
    expect(merged.end).toBe(delta.end);
  } finally {
    await ctxB.close();
  }
});
