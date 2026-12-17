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
    routing_only: ['deepseek'],
    catalog_pricing: { prompt: 0.25, completion: 1 },
  }));
  await page.route(/\/api\/v1\/models\/?(?:\?.*)?$/, async (route) => {
    expect(route.request().headers()['x-envai-project-id']).toBe(demoProject.id);
    await route.fulfill({
      json: { object: 'list', data: models, defaults: { orchestrator: null, subagent: null } },
    });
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

  const table = page.getByRole('table');
  await expect(table.getByRole('row')).toHaveCount(13);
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
  await expect(page.getByRole('dialog').getByText('DeepSeek')).toHaveCount(2);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);

  await page.setViewportSize({ width: 390, height: 844 });
  await expect(
    page
      .getByRole('list', { name: 'Modelli disponibili' })
      .getByRole('button', { name: 'Modello prova 0', exact: true }),
  ).toBeVisible();
  await expect
    .poll(() => page.evaluate(() => document.documentElement.scrollWidth))
    .toBeLessThanOrEqual(390);
});
