import { expect, test } from '@playwright/test';
import { observationReport } from '../tests/observability-fixtures';
import { demoLogEntry, demoProject, demoUsageDay, demoUser, mockAuthApi } from './support';

for (const width of [320, 1440]) {
  test(`activity drilldown, refresh and theme at ${width}px`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.setViewportSize({ width, height: 900 });
    await mockAuthApi(page, { requests: [], user: demoUser });
    let usageRequests = 0;
    await page.route(/\/api\/v1\/projects\/[^/]+\/usage(\?.*)?$/, async (route) => {
      usageRequests += 1;
      const params = new URL(route.request().url()).searchParams;
      expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
      const from = Date.parse(`${params.get('from')}T00:00:00Z`);
      const to = Date.parse(`${params.get('to')}T00:00:00Z`);
      const days = Array.from({ length: (to - from) / 86400000 + 1 }, (_, index) =>
        demoUsageDay({ date: new Date(from + index * 86400000).toISOString().slice(0, 10) }),
      );
      await route.fulfill({
        json: {
          data: days,
          meta: { current_page: 1, last_page: 1, per_page: 90, total: days.length },
        },
      });
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) => {
      const params = new URL(route.request().url()).searchParams;
      if (params.get('view') === 'filters') {
        expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
        await route.fulfill({ json: { data: { types: ['turn.completed', 'agent.done'] } } });
        return;
      }
      if (params.get('view') === 'analytics') {
        expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
        await route.fulfill({
          json: {
            data: observationReport(
              { from: params.get('from')!, to: params.get('to')! },
              params.get('api_key_id') ?? '',
            ),
          },
        });
        return;
      }
      const current = Number(params.get('page') ?? 1);
      const selectedTypes = [...params.entries()]
        .filter(([key]) => key === 'type' || key.startsWith('types['))
        .map(([, value]) => value);
      const rows =
        selectedTypes.length > 0 && !selectedTypes.includes('turn.completed')
          ? []
          : [
              demoLogEntry({
                id: `event-page-${current}`,
                ts: `${params.get('from')}T12:00:00Z`,
                data: { status: 'completed', usage: { input_tokens: 17, output_tokens: 8 } },
              }),
            ];
      await route.fulfill({
        json: {
          data: rows,
          meta: {
            current_page: current,
            last_page: rows.length ? 2 : 1,
            per_page: 20,
            total: rows.length ? 21 : 0,
          },
        },
      });
    });
    await page.goto('/console/activity/');
    await expect(page.getByRole('heading', { name: 'Attività e utilizzo' })).toBeVisible();
    await page.getByRole('button', { name: /^Periodo:/ }).click();
    const periodPanel = await page
      .getByRole('dialog', { name: 'Periodo', exact: true })
      .boundingBox();
    expect(periodPanel).not.toBeNull();
    expect(periodPanel!.x).toBeGreaterThanOrEqual(0);
    expect(periodPanel!.x + periodPanel!.width).toBeLessThanOrEqual(width);
    await page.getByRole('button', { name: 'Ultimi 7 giorni' }).click();
    await expect(page).toHaveURL(/from=\d{4}-\d{2}-\d{2}&to=\d{4}-\d{2}-\d{2}/);
    const period = new URL(page.url()).searchParams;
    await expect(page.getByRole('heading', { name: 'Flusso degli eventi' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Distribuzione delle durate' })).toBeVisible();
    await page
      .getByRole('group', { name: 'Flusso degli eventi', exact: true })
      .getByRole('button')
      .first()
      .click();
    await expect(page.getByRole('heading', { name: /Grafici di dettaglio del/ })).toBeVisible();
    await page.getByRole('link', { name: /^agent.tool.start:/ }).click();
    await expect(page).toHaveURL(/type=agent.tool.start/);
    await page.goBack();
    await expect(page.getByRole('heading', { name: /Grafici di dettaglio del/ })).toBeVisible();
    await page.getByRole('button', { name: 'Mostra tutto il periodo' }).click();
    await page.getByLabel('Raggruppa grafici per').selectOption('week');
    await expect(page).toHaveURL(/group=week/);
    await expect(
      page
        .getByRole('group', { name: 'Flusso degli eventi', exact: true })
        .getByRole('button', { name: / – / })
        .first(),
    ).toBeVisible();
    await expect(page.getByRole('link', { name: 'Analizza Spesa osservata' })).toHaveAttribute(
      'href',
      /metric=spend.*group=week/,
    );
    await page.getByRole('link', { name: 'Analizza Invocazioni' }).click();
    await expect(page).toHaveURL(/\/activity\/explore/);
    await expect(page.getByRole('heading', { name: 'Analisi consumi' })).toBeVisible();
    expect(new URL(page.url()).searchParams.get('from')).toBe(period.get('from'));
    expect(new URL(page.url()).searchParams.get('to')).toBe(period.get('to'));
    await expect(
      page.getByRole('group', { name: 'Andamento nel periodo · Invocazioni' }),
    ).toBeVisible();
    await page.getByLabel('Raggruppa grafici per').selectOption('day');
    await expect(
      page.getByRole('group', { name: 'Andamento giornaliero · Invocazioni' }),
    ).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    );
    const beforeRefresh = usageRequests;
    const urlBeforeRefresh = page.url();
    const refresh = page.getByRole('button', { name: 'Aggiorna' });
    await expect(refresh).toHaveText('');
    await expect(refresh).toHaveAttribute('title', 'Aggiorna');
    const refreshSize = width < 640 ? '44px' : '32px';
    await expect(refresh).toHaveCSS('width', refreshSize);
    await expect(refresh).toHaveCSS('height', refreshSize);
    await expect(refresh).toHaveCSS('border-top-left-radius', '6px');
    await expect(refresh).toHaveCSS('border-top-width', '0px');
    await expect(refresh.locator('svg')).toHaveCSS('width', '16px');
    await refresh.focus();
    await refresh.press('Enter');
    await expect.poll(() => usageRequests).toBeGreaterThan(beforeRefresh);
    await expect(page).toHaveURL(urlBeforeRefresh);
    await page.getByRole('switch', { name: 'Tema scuro' }).click();
    await expect(page.locator('[data-console-theme]')).toHaveAttribute(
      'data-console-theme',
      'light',
    );
    await expect(page.locator('[data-console-theme]')).toHaveCSS(
      'background-color',
      'rgb(255, 255, 255)',
    );
    await page.getByLabel('Misura del grafico').selectOption('turns');
    await page
      .getByRole('group', { name: 'Andamento giornaliero · Turni registrati' })
      .getByRole('button')
      .first()
      .click();
    await expect(page.getByRole('heading', { name: /Riepilogo del 20/ })).toBeVisible();
    await page.getByRole('link', { name: 'Apri eventi correlati' }).click();
    await expect(page.getByRole('heading', { name: 'Eventi', exact: true })).toBeVisible();
    await expect(page.getByText('turn.completed', { exact: true })).toBeVisible();
    const eventRow = page.getByRole('row', { name: /^Apri dettagli/ }).first();
    await eventRow.click();
    const sheet = page.getByRole('dialog', { name: 'Dettagli evento', exact: true });
    await expect(sheet).toBeVisible();
    await expect(sheet.getByText('Token input', { exact: true })).toBeVisible();
    const sheetBounds = await sheet.boundingBox();
    expect(sheetBounds).not.toBeNull();
    expect(sheetBounds!.x).toBeGreaterThanOrEqual(0);
    expect(sheetBounds!.x + sheetBounds!.width).toBeLessThanOrEqual(width);
    await page.keyboard.press('Escape');
    await expect(sheet).toHaveCount(0);
    await expect(eventRow).toBeFocused();
    await page.getByRole('button', { name: 'Successiva' }).click();
    await expect(page.getByText('Pagina 2 di 2 · 21 eventi')).toBeVisible();
    await page.locator('#activity-filter-types').click();
    const tipoPanel = page.getByRole('dialog', { name: 'Tipo' });
    await tipoPanel.getByRole('checkbox', { name: /Agente completato/ }).check();
    await expect(tipoPanel).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.locator('#activity-filter-types')).toBeFocused();
    await page.getByRole('button', { name: 'Applica filtri' }).click();
    await expect(page.getByText('Nessun evento corrisponde ai filtri e al periodo.')).toBeVisible();
    await page.getByRole('button', { name: 'Azzera filtri' }).click();
    await expect(page.getByText('Pagina 1 di 2 · 21 eventi')).toBeVisible();
    await page.goBack();
    await expect(page.locator('#activity-filter-types')).toHaveText(
      'Agente completato · agent.done',
    );
    await page.goForward();
    await expect(page.locator('#activity-filter-types')).toHaveText('Nessun filtro');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    );
  });
}

test('events table keeps page reflow and local horizontal scroll at 320px', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await mockAuthApi(page, { requests: [], user: demoUser });
  await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) =>
    route.fulfill({
      json: {
        data: [
          demoLogEntry({
            id: 'event-reflow-regression',
            ts: '2026-01-15T12:00:00Z',
            data: { status: 'completed', usage: { input_tokens: 17, output_tokens: 8 } },
          }),
        ],
        meta: { current_page: 1, last_page: 1, per_page: 20, total: 1 },
      },
    }),
  );
  await page.goto('/console/events/?from=2026-01-01&to=2026-01-31');
  const table = page.getByRole('table', { name: 'Eventi del progetto' });
  await expect(table).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
  const scroller = await table.evaluate((element) => {
    const container = element.parentElement;
    return container === null
      ? null
      : { scrollWidth: container.scrollWidth, clientWidth: container.clientWidth };
  });
  expect(scroller).not.toBeNull();
  expect(scroller!.scrollWidth).toBeGreaterThan(scroller!.clientWidth);
});

test('activity keeps the existing authentication gate', async ({ page }) => {
  await mockAuthApi(page, { requests: [], session: 'anonymous' });
  await page.goto('/console/activity/');
  await expect(page).toHaveURL(/\/console\/login/);
  await expect(page.getByRole('heading', { name: 'Attività e utilizzo' })).toHaveCount(0);
});
