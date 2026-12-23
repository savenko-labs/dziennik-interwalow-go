import {readFile} from 'node:fs/promises';
import {expect, test} from '@playwright/test';

// Specyfikacje tego pliku działają tylko w projekcie phone.
test.beforeEach(async ({}, testInfo) => {
  test.skip(testInfo.project.name !== 'phone', 'Ten spec działa tylko w projekcie phone.');
});

const T = text => Date.parse(text);

// Pakiet zalążkowy (starszy kształt v3, migrowany przy imporcie): dwa wpisy
// jednego dnia, bez danych AI i bez klastrów.
const seedPacket = {
  schemaVersion: 3,
  session: null, current: null, editor: null, wake: false, filter: 'today', lastBackupAt: null,
  entries: [
    {
      id: 'e2e-a1',
      start: T('2026-01-15T08:00:00+01:00'), end: T('2026-01-15T09:00:00+01:00'),
      note: 'poranne szkicowanie', tag: '', blocked: false,
    },
    {
      id: 'e2e-a2',
      start: T('2026-01-15T09:00:00+01:00'), end: T('2026-01-15T09:30:00+01:00'),
      note: 'przerwa', tag: '', blocked: false,
    },
    {
      id: 'e2e-overlap',
      start: T('2026-01-15T08:30:00+01:00'), end: T('2026-01-15T10:00:00+01:00'),
      note: 'równoległy wpis', tag: '', blocked: false,
    },
  ],
};

const jsonFile = (name, obj) => ({
  name, mimeType: 'application/json',
  buffer: Buffer.from(JSON.stringify(obj), 'utf8'),
});

async function openApp(page) {
  await page.goto('/');
  await expect(page.locator('#welcome')).toBeVisible();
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
  return JSON.parse((await readFile(await download.path())).toString('utf8'));
}

async function exportFull(page) {
  await openSettings(page);
  await page.locator('#exportRange').selectOption('all');
  return downloadJson(page, page.locator('#downloadFile'));
}

async function openHistoryDetails(page) {
  await page.locator('#entries details').evaluateAll(els => els.forEach(el => { el.open = true; }));
}

async function waitAnalysisOpen(page, expectedOpen) {
  await expect.poll(() => page.locator('#analysis').evaluate(el => el.open)).toBe(expectedOpen);
}

async function openSeedDay(page) {
  const today = await page.evaluate(() => new Intl.DateTimeFormat('sv-SE', {timeZone: 'Europe/Warsaw'}).format(new Date()));
  await page.locator('#trendMode-week').click();
  await page.locator(`.stack-col[aria-label^="${today}"]`).click();
  await expect(page.locator('#atlasDayDetail')).toBeVisible();
  await page.locator('#axisDate').evaluate((el, value) => {
    el.value = value;
    el.dispatchEvent(new Event('change', {bubbles: true}));
    el.dispatchEvent(new Event('input', {bubbles: true}));
  }, '2026-01-15');
  await expect(page.locator('#axisSummary')).toContainText(/pokrycie/i);
}

async function goToSeedMonth(page) {
  await page.locator('#trendMode-month').click();
  const months = ['styczeń', 'luty', 'marzec', 'kwiecień', 'maj', 'czerwiec',
    'lipiec', 'sierpień', 'wrzesień', 'październik', 'listopad', 'grudzień'];
  const target = 2026 * 12;
  const periodLabel = page.locator('.period-nav span').first();
  await expect.poll(async () => (await periodLabel.innerText()).trim()).toMatch(/^\S+ \d{4}$/);
  for (let i = 0; i < 36; i++) {
    const label = (await periodLabel.innerText()).trim();
    if (label === 'styczeń 2026') return;
    const match = label.match(/^(\S+) (\d{4})$/);
    const current = Number(match[2]) * 12 + months.indexOf(match[1]);
    await page.locator(current > target ? '#trendPrev' : '#trendNext').click();
    await expect.poll(() => periodLabel.innerText()).not.toBe(label);
  }
}

test('plik z oceną AI wzbogaca wpisy bez zmiany notatek, czasów i licznika; zakładki Atlasu działają', async ({page}) => {
  await openApp(page);
  await previewFile(page, jsonFile('seed.json', seedPacket));
  await expect(page.locator('#reviewSummary')).not.toBeEmpty();
  await expect(page.locator('#entries details')).toHaveCount(0);
  await persistImport(page);

  // Lokalny pomiar rusza przed uploadem pliku z AI.
  await page.locator('#measure').click();
  await expect(page.locator('#measure')).toHaveText('Koniec interwału');

  // Dzień bez oceny AI pokazuje stan „brak oceny”, nie zera.
  await page.evaluate(() => history.replaceState('foreign-state', '', location.href));
  await page.locator('#openAnalysis').click();
  await waitAnalysisOpen(page, true);
  await openSeedDay(page);
  await expect(page.locator('#atlasDayTab')).toContainText('brak oceny AI');
  await page.locator('#dayDetailBack').click();
  await expect(page.locator('#atlasOverviewTab')).toBeVisible();
  await page.locator('#atlasTab-activities').click();
  await page.locator('#activityPeriod-all').click();
  await expect(page.locator('#atlasActivitiesTab')).toContainText('poranne szkicowanie');
  await expect(page.locator('#atlasActivitiesTab')).not.toContainText('Bez notatki');
  await page.locator('#atlasTab-overview').click();
  await expect(page.locator('#trendMode-week')).toHaveAttribute('aria-pressed', 'true');
  await page.locator('#closeAnalysis').click();
  await waitAnalysisOpen(page, false);

  // Eksport jest samopisany: szablon ai i przewodnik dla zewnętrznego AI.
  const exported = await exportFull(page);
  expect(exported.aiGuide).toBeTruthy();
  const byID = obj => Object.fromEntries(obj.entries.map(e => [e.id, e]));
  const first = byID(exported);
  expect(first['e2e-a1'].ai).toBeTruthy();
  expect(first['e2e-a1'].ai.worth).toBeNull();
  const localCurrentStart = exported.current.start;

  // Zewnętrzne AI wypełnia ai — i dla testu psuje notatkę oraz koniec wpisu.
  const enriched = structuredClone(exported);
  const m = byID(enriched);
  m['e2e-a1'].ai = {
    title: 'Poranne pisanie',
    worth: 'development',
    tags: ['sport'],
    mixed: false,
    parts: [],
    points: {intensity: 3, novelty: 2, progress: 4},
    achievement: {text: 'Pierwszy szkic', kind: 'milestone', stars: 3},
  };
  m['e2e-a1'].note = 'ZŁA NOTATKA';
  m['e2e-a1'].end += 3600000;
  m['e2e-a2'].ai = {
    title: '', worth: 'bogus', tags: [], mixed: false, parts: [],
    points: {intensity: null, novelty: null, progress: null}, achievement: null,
  };

  // Podgląd: liczniki AI przed zapisem, nic jeszcze nie zapisane.
  await previewFile(page, jsonFile('enriched.json', enriched));
  const summary = await page.locator('#reviewSummary').innerText();
  expect(summary).toContain('ocena AI dopisze się do 1 wpisów');
  expect(summary).toContain('nieprawidłowa ocena AI pominięta: 1 wpisów');
  await openHistoryDetails(page);
  await expect(page.locator('#entries')).not.toContainText('Poranne pisanie');
  await expect(page.locator('#measure')).toHaveText('Koniec interwału');

  await persistImport(page);

  // Dziennik: czysty tytuł AI, oryginalna notatka przygaszona, bez złej notatki.
  await openHistoryDetails(page);
  await expect(page.locator('#entries')).toContainText('Poranne pisanie');
  await expect(page.locator('#entries')).toContainText('poranne szkicowanie');
  await expect(page.locator('#entries')).not.toContainText('ZŁA NOTATKA');

  // Re-eksport: notatka i czas lokalne, ai zachowane, licznik ten sam.
  const reexported = await exportFull(page);
  const again = byID(reexported);
  expect(again['e2e-a1'].note).toBe('poranne szkicowanie');
  expect(again['e2e-a1'].end).toBe(first['e2e-a1'].end);
  expect(again['e2e-a1'].ai.title).toBe('Poranne pisanie');
  expect(again['e2e-a1'].ai.worth).toBe('development');
  expect(again['e2e-a2'].ai.worth).toBeNull();
  expect(reexported.current.start).toBe(localCurrentStart);

  // Atlas: zakładka Dzień, wykres godzinowy i rozwijany wpis.
  await page.locator('#openAnalysis').click();
  await waitAnalysisOpen(page, true);
  await openSeedDay(page);
  await expect(page.locator('#weekStrip')).toBeVisible();
  await page.locator('.hour-bar[aria-label^="Godzina 8:00"]').first().click();
  await expect(page.locator('#hourSummary')).toContainText('Poranne pisanie');
  await page.locator('#day-entry-e2e-a1').click();
  await expect(page.locator('#atlasDayTab')).toContainText('Notatka: poranne szkicowanie');
  await expect(page.locator('#atlasDayTab')).toContainText('(3/4)');
  await expect(page.locator('#atlasDayTab')).toContainText('nakłada się na inny wpis');

  // Licznik działa dalej pod otwartym dialogiem.
  const t1 = await page.locator('#timer').innerText();
  await expect.poll(() => page.locator('#timer').innerText(), {timeout: 30000, intervals: [250]})
    .not.toBe(t1);

  // Postęp: osiągnięcie prowadzi z powrotem do wpisu w zakładce Dzień.
  await page.locator('#atlasTab-progress').click();
  await page.locator('#progressMode-all').click();
  await expect(page.locator('#atlasProgressTab')).toContainText('Kamień milowy: 1');
  await page.locator('.progress-item').first().click();
  await expect(page.locator('#atlasDayDetail')).toBeVisible();
  await expect(page.locator('#atlasDayTab')).toContainText('Pierwszy szkic');
  await page.locator('#dayDetailBack').click();
  await expect(page.locator('#atlasProgressTab')).toBeVisible();

  // Przegląd: kategorie linkują do źródłowych wpisów.
  await page.locator('#atlasTab-overview').click();
  await goToSeedMonth(page);
  await expect(page.locator('#trendProp')).toBeVisible();
  await expect(page.locator('#atlasOverviewTab')).toContainText('Sport:');
  const category = page.locator('.legend-row').filter({has: page.locator('summary', {hasText: 'Rozwój'})}).first();
  await category.locator('summary').click();
  await expect(category).toContainText('Poranne pisanie');
  await category.locator('.history-link').first().click();
  await expect(page.locator('#atlasDayDetail')).toBeVisible();
  await expect(page.locator('#atlasDayTab')).toContainText('Poranne pisanie');
  await page.locator('#dayDetailBack').click();

  // The running timer is a separate line in today's detail and stays outside
  // closed-entry totals.
  const today = await page.evaluate(() => new Intl.DateTimeFormat('sv-SE', {timeZone: 'Europe/Warsaw'}).format(new Date()));
  await page.locator('#trendMode-week').click();
  await page.locator(`.stack-col[aria-label^="${today}"]`).click();
  await expect(page.locator('#atlasDayTab')).toContainText('Trwa pomiar');
  await expect(page.locator('#atlasDayTab')).toContainText('nieujęty w zapisanych sumach');
  await page.locator('#dayDetailBack').click();

  // Aktywności: wyszukiwarka renderuje się na telefonie.
  await page.locator('#atlasTab-activities').click();
  await expect(page.locator('#activitySearch')).toBeVisible();
  await page.locator('#activityPeriod-all').click();
  await expect(page.locator('#atlasActivitiesTab')).toContainText('Poranne pisanie');

  // Browser Back from a source entry returns to the originating view; Escape
  // then leaves the full-screen analytics without stale history entries.
  const activityGroup = page.locator('.activity-group').filter({has: page.locator('summary', {hasText: 'Poranne pisanie'})});
  await activityGroup.locator('summary').click();
  await activityGroup.locator('.history-link').first().click();
  await expect(page.locator('#atlasDayDetail')).toBeVisible();
  await page.goBack();
  await expect(page.locator('#atlasActivitiesTab')).toBeVisible();
  await page.keyboard.press('Escape');
  await waitAnalysisOpen(page, false);

  await page.goForward();
  await waitAnalysisOpen(page, true);
  await expect(page.locator('#atlasOverviewTab')).toBeVisible();
  await page.goBack();
  await waitAnalysisOpen(page, false);

  // Malformed history depth must not create an unbounded history.go(-depth).
  await page.locator('#openAnalysis').click();
  await waitAnalysisOpen(page, true);
  await page.evaluate(() => history.replaceState({
    __dziennikAnalysis: true, tab: 'overview', depth: 999,
  }, '', location.href));
  await page.keyboard.press('Escape');
  await waitAnalysisOpen(page, false);
  await page.goForward();
  await waitAnalysisOpen(page, false);
});
