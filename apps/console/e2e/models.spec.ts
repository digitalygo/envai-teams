import { expect, test } from '@playwright/test';
import { demoCompany, demoProject, demoUser, mockAuthApi, type LoggedRequest } from './support';

test('opens the project model directory from the sidebar and appends results as it scrolls', async ({
  page,
}) => {
  const requests: LoggedRequest[] = [];
  await mockAuthApi(page, { requests, user: demoUser });
  const models = Array.from({ length: 31 }, (_, index) => ({
    id: `lab/demo-${index}`,
    display_name: `Modello prova ${index}`,
    type: 'llm',
    owned_by: 'deepseek',
    created: 1_800_000_000 - index,
    context_length: 100_000,
    architecture: {
      input_modalities: index % 2 === 0 ? ['text', 'image'] : ['text'],
      output_modalities: ['text'],
    },
    supported_parameters: index === 0 ? ['tools', 'reasoning'] : [],
    routing_only: ['deepseek/private-tier'],
    observed_providers: index === 0 ? ['mistral'] : undefined,
    description: 'Descrizione di prova',
    observed_team_availability:
      index === 0
        ? { percentage: 75, successful_calls: 3, measured_calls: 4, window_days: 30 }
        : undefined,
    catalog_pricing: { prompt: 0.25, completion: 1 },
    observed_team_performance:
      index === 0
        ? { window_days: 30, measured_turns: 2, duration_p50_ms: 900, duration_p95_ms: 1900 }
        : undefined,
    cost_estimate:
      index === 0
        ? {
            currency: 'EUR',
            aggregate: {
              status: 'available',
              p25: '0.000102750000',
              p75: '0.000712710000',
              p95: '0.000768150000',
              band: 'low',
            },
            by_reasoning: {},
          }
        : undefined,
  }));
  await page.route(/\/api\/v1\/models\/?(?:\?.*)?$/, async (route) => {
    expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
    await route.fulfill({
      json: { object: 'list', data: models, defaults: { orchestrator: null, subagent: null } },
    });
  });

  const endpointRequests: string[] = [];
  page.on('request', (request) => {
    if (/\/api\/v1\/models\/.+\/endpoints/.test(request.url()))
      endpointRequests.push(request.url());
  });

  await page.setViewportSize({ width: 1440, height: 760 });
  await page.goto(`/console/account/?company=${demoCompany.id}&project=${demoProject.id}`);
  const navigation = page.getByRole('navigation', { name: 'Sezioni della console' });
  await navigation.getByRole('link', { name: 'Modelli' }).click();
  await expect(page).toHaveURL(/\/console\/models\//);
  await expect(navigation.getByRole('link', { name: 'Modelli' })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await expect(page.getByRole('heading', { name: 'Modelli' })).toBeVisible();

  const directory = page.getByRole('region', { name: 'Modelli disponibili' });
  const priceNote = directory.getByText(
    'I prezzi mostrati sono indicativi. Le tariffe dei provider possono variare in base alla fascia oraria, alla lunghezza del contesto o ad altri fattori. Cerchiamo di rispettare i prezzi mostrati per quanto possibile. Il costo effettivo può quindi essere superiore al prezzo indicato, che non costituisce un limite massimo. Tariffe del catalogo per 1 milione di token. Il trattino indica un dato non disponibile.',
    { exact: true },
  );
  const table = directory.getByRole('table');
  await expect(table.getByRole('row')).toHaveCount(13);
  await expect(priceNote).toBeVisible();
  await expect(table.getByRole('cell', { name: '0,25', exact: true }).first()).toBeVisible();
  for (const index of [11, 23]) {
    await table
      .getByRole('button', { name: `Modello prova ${index}`, exact: true })
      .scrollIntoViewIfNeeded();
  }
  await expect(table.getByRole('row')).toHaveCount(32);

  await page.getByRole('checkbox', { name: 'Immagini' }).check();
  await page.getByRole('checkbox', { name: 'Tool calling' }).check();
  await expect(page.getByText('1 modello', { exact: true })).toBeVisible();
  await table.getByRole('button', { name: 'Dettagli di Modello prova 0' }).click();
  const dialog = page.getByRole('dialog');
  const providers = dialog.getByRole('region', { name: 'Provider osservati' });
  await expect(providers.getByText('DeepSeek', { exact: true })).toBeVisible();
  await expect(providers.getByText('Mistral', { exact: true })).toBeVisible();
  await expect(providers.getByText('Provider configurati')).toHaveCount(0);
  await expect(dialog.getByText(/openrouter|private-tier/i)).toHaveCount(0);
  const providerBounds = await providers.boundingBox();
  const descriptionBounds = await dialog.getByText('Descrizione di prova').boundingBox();
  expect(providerBounds!.y).toBeLessThan(descriptionBounds!.y);
  const costs = page
    .getByRole('dialog')
    .getByRole('region', { name: 'Costo stimato per richiesta' });
  await expect(costs.getByText('0,00010275 €')).toBeVisible();
  await expect(costs.getByText('0,00071271 €')).toBeVisible();
  await expect(costs.getByText('0,00076815 €')).toBeVisible();
  const performance = page.getByRole('region', { name: 'Prestazioni' });
  await expect(performance.getByText('Misurate in Teams')).toBeVisible();
  await expect(performance.getByText('0,9 s')).toBeVisible();
  await expect(performance.getByText('Disponibilità osservata in Teams')).toBeVisible();
  await expect(performance.getByText('75%')).toBeVisible();
  await expect(performance.getByText(/3 chiamate riuscite su 4/)).toBeVisible();
  expect(endpointRequests).toEqual([]);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);

  await page.setViewportSize({ width: 390, height: 844 });
  const list = directory.getByRole('list', { name: 'Modelli disponibili' });
  await expect(list.getByRole('button', { name: 'Modello prova 0', exact: true })).toBeVisible();
  await expect(priceNote).toBeVisible();
  await expect(list.getByText('0,25', { exact: true })).toBeVisible();
  await list.getByRole('button', { name: 'Modello prova 0', exact: true }).click();
  await expect(costs.getByText('0,00076815 €')).toBeVisible();
  await expect(providers.getByText('Mistral', { exact: true })).toBeVisible();
  await expect(performance.getByText('75%')).toBeVisible();
  expect(endpointRequests).toEqual([]);
  await page.keyboard.press('Escape');
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
});
