import { expect, test } from '@playwright/test';
import { demoCompany, demoProject, demoUser, mockAuthApi, type LoggedRequest } from './support';

test('opens the call history, fills a second page, shares filters and shows a scoped detail', async ({
  page,
}) => {
  const logged: LoggedRequest[] = [];
  await mockAuthApi(page, { requests: logged, user: demoUser });
  const calls = Array.from({ length: 31 }, (_, index) => ({
    id: `ainv_${index}`,
    started_at: '2026-12-19T10:15:00Z',
    model: index === 30 ? 'lab/next' : index === 0 ? 'lab/unknown' : `lab/demo-${index}`,
    provider: index === 1 ? 'mistral' : 'openrouter',
    input_tokens: 1200,
    output_tokens: 42,
    cached_input_tokens: index === 0 ? null : index === 1 ? 0 : 800,
    reasoning_effort:
      index === 0 ? 'max' : index === 1 ? 'none' : index === 2 ? 'invalid' : undefined,
    customer_cost: index === 0 ? null : { currency: 'EUR', amount: index === 1 ? '0' : '0.0007' },
    cost:
      index === 0
        ? { currency: 'USD', amount: '0.000123000000' }
        : { currency: 'USD', amount: index === 1 ? '0.000000000000' : '0.000768150000' },
    cost_provenance: index === 2 ? 'tariff_calculated' : 'provider_reported',
    duration_ms: 128,
    status: 'completed',
    error_code: null,
    api_key_label: 'Chiave prova',
  }));
  let pages = 0;
  let filterURL: URL | null = null;
  await page.route(/\/api\/v1\/projects\/[^/]+\/calls(?:\?.*)?$/, async (route) => {
    const url = new URL(route.request().url());
    expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
    if (url.searchParams.get('view') === 'filters') {
      await route.fulfill({
        json: {
          data: { models: ['lab/unknown', 'lab/demo-1'], providers: ['mistral', 'openrouter'] },
        },
      });
    } else if (url.searchParams.has('models[0]')) {
      filterURL = url;
      await route.fulfill({ json: { data: calls.slice(0, 2), next_cursor: null } });
    } else {
      pages += 1;
      const after = url.searchParams.has('cursor');
      await route.fulfill({
        json: {
          data: after ? calls.slice(30) : calls.slice(0, 30),
          next_cursor: after ? null : 'next',
        },
      });
    }
  });
  await page.setViewportSize({ width: 1142, height: 849 });
  await page.goto(`/console/dashboard/?company=${demoCompany.id}&project=${demoProject.id}`);
  await page.getByRole('link', { name: 'Vedi tutte le chiamate' }).click();
  await expect(page.getByRole('heading', { name: 'Chiamate', exact: true })).toBeVisible();
  const table = page.getByRole('table', { name: 'Storico delle chiamate del progetto' });
  await expect(table.getByRole('row')).toHaveCount(31);
  await expect(table.getByText('0 €', { exact: true })).toHaveCount(2);
  await expect(table.getByText('0,000123 €', { exact: true })).toBeVisible();
  await expect(table.getByText('0,00076815 € (stima)', { exact: true })).toBeVisible();
  await expect(table.getByText(/USD/)).toHaveCount(0);
  await expect(table.getByText('Cache in: 0', { exact: true })).toBeVisible();
  await expect(table.getByText('Cache in: 800', { exact: true }).first()).toBeVisible();
  await expect(table.getByText('Cache in: –', { exact: true })).toBeVisible();
  await expect(table.getByText('Reasoning effort: max', { exact: true })).toBeVisible();
  await expect(table.getByText('Reasoning effort: none', { exact: true })).toBeVisible();
  await expect(table.getByText(/Reasoning effort: invalid/)).toHaveCount(0);
  await expect(
    table.getByRole('row').filter({ hasText: 'lab/unknown' }).getByText('–', { exact: true }),
  ).toBeVisible();
  await table.getByRole('button', { name: /lab\/demo-29,/ }).scrollIntoViewIfNeeded();
  await expect(table.getByRole('button', { name: /lab\/next,/ })).toBeVisible();
  expect(pages).toBe(2);
  const refresh = page.getByRole('button', { name: 'Aggiorna dati', exact: true });
  const date = page.getByRole('button', { name: /Ultimi 30 giorni/ });
  await expect(refresh).toHaveText('');
  const refreshBounds = await refresh.boundingBox();
  const dateBounds = await date.boundingBox();
  expect(refreshBounds?.width).toBe(32);
  expect((refreshBounds?.x ?? Infinity) + (refreshBounds?.width ?? Infinity)).toBeLessThan(
    dateBounds?.x ?? 0,
  );

  const filters = page.getByRole('form', { name: 'Filtra le chiamate' });
  await filters.getByRole('button', { name: /Modello/ }).click();
  await filters.getByRole('checkbox', { name: 'lab/unknown' }).check();
  await filters.getByRole('checkbox', { name: 'lab/demo-1' }).check();
  await page.keyboard.press('Escape');
  await filters.getByRole('button', { name: /Provider/ }).click();
  await filters.getByRole('checkbox', { name: 'OpenRouter' }).check();
  await page.keyboard.press('Escape');
  await filters.getByRole('button', { name: 'Applica filtri' }).click();
  await expect(table.getByRole('row')).toHaveCount(3);
  const applied = filterURL as URL | null;
  expect(applied?.searchParams.get('models[0]')).toBe('lab/demo-1');
  expect(applied?.searchParams.get('models[1]')).toBe('lab/unknown');
  expect(applied?.searchParams.get('providers[0]')).toBe('openrouter');
  await expect(page).toHaveURL(/models%5B0%5D/);

  await page.setViewportSize({ width: 390, height: 844 });
  await table.getByRole('button', { name: /lab\/unknown,/ }).click();
  const detail = page.getByRole('dialog', { name: 'lab/unknown' });
  await expect(detail.getByText('128 ms')).toBeVisible();
  await expect(detail.getByText('Chiave prova')).toBeVisible();
  await expect(detail.getByText('Reasoning effort', { exact: true })).toBeVisible();
  await expect(detail.getByText('max', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(detail).toHaveCount(0);
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
});
