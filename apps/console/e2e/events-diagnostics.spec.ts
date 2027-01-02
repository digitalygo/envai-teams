import { expect, test } from '@playwright/test';
import { observationReport } from '../tests/observability-fixtures';
import { demoCompany, demoLogEntry, demoProject, demoUser, mockAuthApi } from './support';

for (const width of [320, 1440]) {
  test(`event diagnostics keeps the log available at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await mockAuthApi(page, { requests: [], user: demoUser });
    let analyticsRequests = 0;
    let logRequests = 0;
    await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) => {
      const params = new URL(route.request().url()).searchParams;
      if (params.get('view') === 'filters') {
        await route.fulfill({ json: { data: { types: ['turn.completed'] } } });
        return;
      }
      if (params.get('view') === 'analytics') {
        analyticsRequests += 1;
        expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
        await route.fulfill({
          json: {
            data: observationReport({ from: params.get('from')!, to: params.get('to')! }),
          },
        });
        return;
      }
      logRequests += 1;
      await route.fulfill({
        json: {
          data: [demoLogEntry({ id: 'events-diagnostics-demo' })],
          meta: { current_page: 1, last_page: 1, per_page: 20, total: 1 },
        },
      });
    });
    await page.goto(
      `/console/events/?company=${demoCompany.id}&project=${demoProject.id}&from=2026-10-22&to=2026-10-23`,
    );
    const table = page.getByRole('table', { name: 'Eventi del progetto' });
    await expect(table).toBeVisible();
    const summary = page.getByText('Diagnostica eventi', { exact: true });
    expect((await summary.boundingBox())!.y).toBeLessThan((await table.boundingBox())!.y);
    await expect(page.getByRole('heading', { name: 'Letture file e conoscenza' })).toHaveCount(0);
    expect(analyticsRequests).toBe(0);
    const refresh = page.getByRole('button', { name: 'Aggiorna' });
    const picker = page.getByRole('button', { name: /^Periodo:/ });
    await expect(refresh).toHaveText('');
    await expect(refresh).toHaveAttribute('title', 'Aggiorna');
    await expect(refresh).toHaveCSS('width', width < 640 ? '44px' : '32px');
    const refreshBox = (await refresh.boundingBox())!;
    const pickerBox = (await picker.boundingBox())!;
    expect(refreshBox.x + refreshBox.width).toBeLessThan(pickerBox.x);
    const beforeRefresh = logRequests;
    const beforeRefreshUrl = page.url();
    await refresh.click();
    await expect.poll(() => logRequests).toBeGreaterThan(beforeRefresh);
    await expect(page).toHaveURL(beforeRefreshUrl);
    expect(analyticsRequests).toBe(0);
    await page.getByText('Diagnostica eventi', { exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Letture file e conoscenza' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Flusso degli eventi' })).toBeVisible();
    await expect(page.getByRole('table', { name: 'Eventi del progetto' })).toBeVisible();
    expect(analyticsRequests).toBe(1);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    );
    await page.getByRole('button', { name: '2026-10-22 · Eventi osservati: 6' }).click();
    await expect(page).toHaveURL(/from=2026-10-22&to=2026-10-22/);
    await expect(page.getByRole('heading', { name: 'Letture file e conoscenza' })).toBeVisible();
    await expect(page.getByRole('table', { name: 'Eventi del progetto' })).toBeVisible();
    expect(analyticsRequests).toBe(2);
  });
}

test('automatically appends unique event rows and keeps diagnostics and details available', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mockAuthApi(page, { requests: [], user: demoUser });
  const first = Array.from({ length: 20 }, (_, i) =>
    demoLogEntry({
      id: `event-${i}`,
      ts: new Date(Date.UTC(2026, 9, 22, 12, 0, 20 - i)).toISOString(),
    }),
  );
  const last = demoLogEntry({ id: 'event-20', ts: '2026-10-22T11:59:59Z' });
  const requestedPages: number[] = [];
  await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) => {
    const params = new URL(route.request().url()).searchParams;
    if (params.get('view') === 'filters') {
      await route.fulfill({ json: { data: { types: ['turn.completed'] } } });
      return;
    }
    const currentPage = Number(params.get('page') ?? 1);
    requestedPages.push(currentPage);
    await route.fulfill({
      json: {
        data: currentPage === 1 ? first : [first.at(-1), last],
        meta: { current_page: currentPage, last_page: 2, per_page: 20, total: 21 },
      },
    });
  });
  await page.goto(
    `/console/events/?company=${demoCompany.id}&project=${demoProject.id}&from=2026-10-22&to=2026-10-23`,
  );
  const table = page.getByRole('table', { name: 'Eventi del progetto' });
  await expect(table.getByRole('row', { name: /^Apri dettagli/ })).toHaveCount(20);
  expect(requestedPages.length).toBeGreaterThan(0);
  expect(requestedPages.every((value) => value === 1)).toBe(true);
  const summary = page.getByText('Diagnostica eventi', { exact: true });
  expect((await summary.boundingBox())!.y).toBeLessThan((await table.boundingBox())!.y);
  await page.getByRole('button', { name: 'Carica altri eventi' }).scrollIntoViewIfNeeded();
  await expect(table.getByRole('row', { name: /^Apri dettagli/ })).toHaveCount(21);
  await expect(page.getByText('21 di 21 eventi caricati')).toBeVisible();
  expect(requestedPages.filter((value) => value !== 1)).toEqual([2]);
  expect(new URL(page.url()).searchParams.has('page')).toBe(false);
  await table.getByRole('row', { name: /event-20$/ }).click();
  const sheet = page.getByRole('dialog', { name: 'Dettagli evento' });
  await expect(sheet.getByText('Evento 21 di 21 caricati')).toBeVisible();
  await sheet.getByRole('button', { name: 'Evento precedente' }).click();
  await expect(sheet.getByText('Evento 20 di 21 caricati')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(sheet).toHaveCount(0);
});
