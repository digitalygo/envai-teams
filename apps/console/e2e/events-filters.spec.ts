import { expect, test, type Locator, type Page } from '@playwright/test';
import {
  appAlert,
  demoApiKey,
  demoCompany,
  demoLogEntry,
  demoProject,
  demoUser,
  demoWorkspace,
  mockAuthApi,
  syntheticE2eToken,
} from './support';

const scopeQuery = `company=${demoCompany.id}&project=${demoProject.id}`;
const windowQuery = 'from=2026-01-01&to=2026-01-31';
const chatId = 'cht_01j5demochat000000000a';

const secondWorkspace = {
  ...demoWorkspace,
  id: 'wsp_01j5demoworkspace00000z',
  name: 'workspace-report',
};

const secondKey = {
  ...demoApiKey,
  id: 'key_01j5demoapikey00000000z',
  name: 'chiave-mobile',
};

type CatalogStage = { delayMs?: number; fail?: boolean };

type StubOptions = {
  catalogStages?: CatalogStage[];
};

async function stubEventsPage(page: Page, options: StubOptions = {}) {
  await mockAuthApi(page, {
    requests: [],
    user: demoUser,
    management: { apiKeys: [demoApiKey, secondKey] },
  });
  await page.route(/\/api\/v1\/workspaces(\?.*)?$/, (route) =>
    route.fulfill({ json: { data: [demoWorkspace, secondWorkspace] } }),
  );
  const logRequests: URL[] = [];
  const catalogStages = [...(options.catalogStages ?? [])];
  await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) => {
    const url = new URL(route.request().url());
    logRequests.push(url);
    const params = url.searchParams;
    if (params.get('view') === 'filters') {
      const stage = catalogStages.shift() ?? {};
      if (stage.delayMs !== undefined && stage.delayMs > 0) {
        await new Promise((resolve) => setTimeout(resolve, stage.delayMs));
      }
      if (stage.fail === true) {
        await route.fulfill({ status: 500, json: { error: { type: 'server_error' } } });
        return;
      }
      await route.fulfill({
        json: { data: { types: ['turn.completed', 'agent.done', 'agent.tool.start'] } },
      });
      return;
    }
    const selectedTypes = [...params.entries()]
      .filter(([key]) => key === 'type' || key.startsWith('types['))
      .map(([, value]) => value);
    const rows =
      selectedTypes.length > 0 && !selectedTypes.includes('turn.completed')
        ? []
        : [
            demoLogEntry({
              ts: '2026-01-15T12:00:00Z',
              data: { status: 'completed', reasoning_effort: 'max' },
            }),
          ];
    await route.fulfill({
      json: {
        data: rows,
        meta: { current_page: 1, last_page: 1, per_page: 20, total: rows.length },
      },
    });
  });
  return logRequests;
}

function eventRequests(logRequests: URL[]) {
  return logRequests.filter((url) => url.searchParams.get('view') === null);
}

async function panelBounds(panel: Locator) {
  return panel.evaluate((element) => {
    const { top, bottom } = element.getBoundingClientRect();
    return { top, bottom, viewportHeight: window.innerHeight };
  });
}

async function expectPanelWithinViewport(panel: Locator, label: string) {
  await expect
    .poll(async () => {
      const bounds = await panelBounds(panel);
      return bounds.top >= 0 && bounds.bottom <= bounds.viewportHeight;
    })
    .toBe(true);
  const bounds = await panelBounds(panel);
  expect(bounds.top, `${label} popup top`).toBeGreaterThanOrEqual(0);
  expect(bounds.bottom, `${label} popup bottom`).toBeLessThanOrEqual(bounds.viewportHeight);
}

function optionCheckbox(panel: Locator, name: string) {
  return panel.getByRole('checkbox', { name, exact: true });
}

function optionRow(panel: Locator, name: string) {
  return optionCheckbox(panel, name).locator('xpath=..');
}

function urlParamIs(name: string, value: string) {
  return (url: URL) => url.searchParams.get(name) === value;
}

function urlParamAbsent(name: string) {
  return (url: URL) => !url.searchParams.has(name);
}

for (const width of [320, 1440]) {
  test(`events multiselect picks two names per dimension and applies them at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    const logRequests = await stubEventsPage(page);
    await page.goto(`/console/events/?${scopeQuery}&${windowQuery}`);

    await page.locator('#activity-filter-types').click();
    const tipoPanel = page.getByRole('dialog', { name: 'Tipo' });
    await expect(tipoPanel).toBeVisible();
    await expect(tipoPanel.getByRole('group', { name: 'Tipo' })).toBeVisible();
    await expect(optionCheckbox(tipoPanel, 'Turno completato · turn.completed')).toBeVisible();
    await expect(optionCheckbox(tipoPanel, 'Avvio strumento · agent.tool.start')).toBeVisible();
    const typeSearch = tipoPanel.getByRole('searchbox');
    await typeSearch.fill('turn.completed');
    await expect(tipoPanel.getByRole('checkbox')).toHaveCount(1);
    await expect(optionCheckbox(tipoPanel, 'Turno completato · turn.completed')).toBeVisible();
    await typeSearch.fill('avvio strumento');
    await expect(tipoPanel.getByRole('checkbox')).toHaveCount(1);
    await expect(optionCheckbox(tipoPanel, 'Avvio strumento · agent.tool.start')).toBeVisible();
    await typeSearch.fill('');
    await expect(tipoPanel.getByRole('checkbox')).toHaveCount(32);
    await optionRow(tipoPanel, 'Turno completato · turn.completed').click();
    await expect(tipoPanel).toBeVisible();
    await optionRow(tipoPanel, 'Agente completato · agent.done').click();
    await expect(tipoPanel).toBeVisible();
    await expect(optionCheckbox(tipoPanel, 'Turno completato · turn.completed')).toBeChecked();
    await expect(optionCheckbox(tipoPanel, 'Agente completato · agent.done')).toBeChecked();
    await page.keyboard.press('Escape');
    await expect(tipoPanel).toHaveCount(0);
    await expect(page.locator('#activity-filter-types')).toBeFocused();
    await expect(page.locator('#activity-filter-types')).toHaveText('2 selezionati');

    await page.locator('#activity-filter-workspaces').click();
    const workspacePanel = page.getByRole('dialog', { name: 'Workspace' });
    await workspacePanel.locator('label', { hasText: /workspace-demo/ }).click();
    await workspacePanel.locator('label', { hasText: /workspace-report/ }).click();
    await expect(workspacePanel).toBeVisible();
    expect(await workspacePanel.innerText()).not.toContain('wsp_01j5');
    await page.keyboard.press('Escape');

    await page.locator('#activity-filter-keys').click();
    const keyPanel = page.getByRole('dialog', { name: 'Chiave API' });
    await keyPanel.locator('label', { hasText: /chiave-demo/ }).click();
    await keyPanel.locator('label', { hasText: /chiave-mobile/ }).click();
    await expect(keyPanel).toBeVisible();
    expect(await keyPanel.innerText()).not.toContain('key_01j5');
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Applica filtri' }).click();
    await expect(page).toHaveURL(urlParamIs('types[0]', 'agent.done'));
    const applied = new URL(page.url()).searchParams;
    expect(applied.get('types[0]')).toBe('agent.done');
    expect(applied.get('types[1]')).toBe('turn.completed');
    expect(applied.get('workspace_ids[0]')).toBe(demoWorkspace.id);
    expect(applied.get('workspace_ids[1]')).toBe(secondWorkspace.id);
    expect(applied.get('api_key_ids[0]')).toBe(demoApiKey.id);
    expect(applied.get('api_key_ids[1]')).toBe(secondKey.id);
    await expect
      .poll(() => eventRequests(logRequests).at(-1)?.searchParams.get('types[0]') ?? null)
      .toBe('agent.done');
    const request = eventRequests(logRequests).at(-1)!;
    expect(request.searchParams.get('type')).toBeNull();
    expect(request.searchParams.get('api_key_id')).toBeNull();
    expect(request.searchParams.get('chat_id')).toBeNull();
    expect(request.searchParams.get('types[0]')).toBe('agent.done');
    expect(request.searchParams.get('types[1]')).toBe('turn.completed');
    expect(request.searchParams.get('workspace_ids[0]')).toBe(demoWorkspace.id);
    expect(request.searchParams.get('api_key_ids[0]')).toBe(demoApiKey.id);
    await expect(page.locator('#activity-filter-types')).toHaveText('2 selezionati');
    await expect(page.locator('#activity-filter-workspaces')).toHaveText('2 selezionati');
    await expect(page.locator('#activity-filter-keys')).toHaveText('2 selezionati');

    await page.locator('#activity-filter-types').click();
    await optionRow(tipoPanel, 'Agente completato · agent.done').click();
    await expect(tipoPanel).toBeVisible();
    await expect(optionCheckbox(tipoPanel, 'Agente completato · agent.done')).not.toBeChecked();
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Azzera filtri' }).click();
    await expect(page.locator('#activity-filter-types')).toHaveText('Nessun filtro');
    await expect(page.locator('#activity-filter-workspaces')).toHaveText('Nessun filtro');
    await expect(page.locator('#activity-filter-keys')).toHaveText('Nessun filtro');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      width,
    );
  });
}

test('all three filter popups stay within the mobile viewport on open and selection', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await stubEventsPage(page);
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}`);

  for (const filter of [
    { id: 'activity-filter-types', label: 'Tipo' },
    { id: 'activity-filter-workspaces', label: 'Workspace' },
    { id: 'activity-filter-keys', label: 'Chiave API' },
  ]) {
    await page.evaluate(() => window.scrollTo(0, 0));
    expect(await page.evaluate(() => window.scrollY)).toBe(0);
    await page.locator(`#${filter.id}`).evaluate((element) => {
      (element as HTMLButtonElement).click();
    });

    const panel = page.getByRole('dialog', { name: filter.label });
    await expect(panel).toBeVisible();
    await expectPanelWithinViewport(panel, filter.label);
    await panel.getByRole('checkbox').first().locator('xpath=..').click();
    await expect(panel).toBeVisible();
    await expectPanelWithinViewport(panel, filter.label);
    await page.keyboard.press('Escape');
    await expect(panel).toHaveCount(0);
  }
});

test('events type picker keyboard flow starts at search and toggles the first choice open', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await stubEventsPage(page);
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}`);
  const trigger = page.locator('#activity-filter-types');
  await trigger.focus();
  await page.keyboard.press('Enter');
  const tipoPanel = page.getByRole('dialog', { name: 'Tipo' });
  await expect(tipoPanel).toBeVisible();
  const search = tipoPanel.getByRole('searchbox');
  await expect(search).toBeFocused();
  await page.keyboard.press('Tab');
  const firstCheckbox = tipoPanel.getByRole('checkbox').first();
  await expect(firstCheckbox).toBeFocused();
  await page.keyboard.press('Space');
  await expect(firstCheckbox).toBeChecked();
  await expect(tipoPanel).toBeVisible();
  const rowBox = await firstCheckbox.evaluate((element) => {
    const row = element.closest('label');
    return row === null ? null : row.getBoundingClientRect().height;
  });
  expect(rowBox).not.toBeNull();
  expect(rowBox!).toBeGreaterThanOrEqual(44);
  const firstLabel = (
    (await firstCheckbox.evaluate((element) => element.closest('label')?.textContent)) ?? ''
  ).trim();
  expect(firstLabel).not.toBe('');
  await page.keyboard.press('Escape');
  await expect(tipoPanel).toHaveCount(0);
  await expect(trigger).toBeFocused();
  await expect(trigger).toHaveText(firstLabel);
});

test('events filter URLs fail closed on malformed, secret and conflicting values', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const logRequests = await stubEventsPage(page);
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}&types[0]=alpha&types[2]=gamma`);
  await expect(appAlert(page)).toContainText('I filtri nell’indirizzo non sono validi.');
  const resetButton = appAlert(page).getByRole('button', { name: 'Rimuovi i filtri non validi' });
  await expect(resetButton).toBeVisible();
  await resetButton.click();
  await expect(page.getByRole('table', { name: 'Eventi del progetto' })).toBeVisible();
  expect(new URL(page.url()).searchParams.has('types[0]')).toBe(false);

  await page.goto(
    `/console/events/?${scopeQuery}&${windowQuery}&api_key_ids[0]=${syntheticE2eToken}`,
  );
  await expect(appAlert(page)).toContainText('sembra un token segreto');
  await appAlert(page).getByRole('button', { name: 'Rimuovi i filtri non validi' }).click();
  await expect(page.getByRole('table', { name: 'Eventi del progetto' })).toBeVisible();

  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}&type=alpha&types[0]=beta`);
  await expect(appAlert(page)).toContainText('I filtri nell’indirizzo non sono validi.');
  await expect(
    appAlert(page).getByRole('button', { name: 'Rimuovi i filtri non validi' }),
  ).toBeVisible();
  expect(eventRequests(logRequests).every((url) => !url.searchParams.has('types[0]'))).toBe(true);
});

test('legacy singleton links filter by name and the chat context is removable', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const logRequests = await stubEventsPage(page);
  await page.goto(
    `/console/events/?${scopeQuery}&${windowQuery}&type=agent.done&api_key_id=${demoApiKey.id}`,
  );
  await expect(page.locator('#activity-filter-types')).toHaveText('Agente completato · agent.done');
  await expect(page.locator('#activity-filter-keys')).toHaveText('chiave-demo');
  const request = eventRequests(logRequests).at(-1)!;
  expect(request.searchParams.get('types[0]')).toBe('agent.done');
  expect(request.searchParams.get('api_key_ids[0]')).toBe(demoApiKey.id);

  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}&types[0]=turn.unknown`);
  await expect(page.locator('#activity-filter-types')).toHaveText('turn.unknown');

  await page.goto(
    `/console/events/?${scopeQuery}&${windowQuery}&types[0]=turn.completed&chat_id=${chatId}`,
  );
  const notice = page.getByText('Filtro chat dal collegamento attivo');
  await expect(notice).toBeVisible();
  expect(await notice.innerText()).not.toContain(chatId);
  await page.getByRole('button', { name: 'Rimuovi filtro chat' }).click();
  await expect(page).toHaveURL(urlParamAbsent('chat_id'));
  expect(new URL(page.url()).searchParams.get('types[0]')).toBe('turn.completed');

  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}&chat_id=${chatId}`);
  await page.getByRole('button', { name: 'Azzera filtri' }).click();
  await expect(page).toHaveURL(urlParamAbsent('chat_id'));
});

test('event type picker keeps known types selectable while additional types load or fail', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await stubEventsPage(page, { catalogStages: [{ delayMs: 3000 }, { fail: true }] });
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}`);
  await page.locator('#activity-filter-types').click();
  const tipoPanel = page.getByRole('dialog', { name: 'Tipo' });
  await expect(tipoPanel.getByText('Caricamento dei tipi aggiuntivi…')).toBeVisible();
  await expect(optionCheckbox(tipoPanel, 'Turno completato · turn.completed')).toBeVisible();
  await optionRow(tipoPanel, 'Turno completato · turn.completed').click();
  await expect(optionCheckbox(tipoPanel, 'Turno completato · turn.completed')).toBeChecked();
  await expect(tipoPanel).toBeVisible();
  await page.keyboard.press('Escape');

  await page.reload();
  await page.locator('#activity-filter-types').click();
  await expect(tipoPanel.getByRole('alert')).toHaveText('Impossibile caricare i tipi aggiuntivi.');
  await expect(optionCheckbox(tipoPanel, 'Agente completato · agent.done')).toBeVisible();
  await optionRow(tipoPanel, 'Agente completato · agent.done').click();
  await expect(optionCheckbox(tipoPanel, 'Agente completato · agent.done')).toBeChecked();
  await tipoPanel.getByRole('button', { name: 'Riprova' }).click();
  await expect(tipoPanel.getByRole('alert')).toHaveCount(0);
  await expect(optionCheckbox(tipoPanel, 'Turno completato · turn.completed')).toBeVisible();
  await page.keyboard.press('Escape');
});

test('period changes keep applied filters and isolate them from other windows', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const logRequests = await stubEventsPage(page);
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}&types[0]=turn.completed`);
  await expect(page.locator('#activity-filter-types')).toHaveText(
    'Turno completato · turn.completed',
  );
  await page.getByRole('button', { name: /^Periodo:/ }).click();
  await page.getByRole('button', { name: 'Ultimi 7 giorni' }).click();
  await expect(page).toHaveURL(urlParamIs('types[0]', 'turn.completed'));
  await expect(page).toHaveURL((url: URL) => {
    const from = url.searchParams.get('from');
    return from !== null && /^\d{4}-\d{2}-\d{2}$/.test(from);
  });
  await expect(page.locator('#activity-filter-types')).toHaveText(
    'Turno completato · turn.completed',
  );
  await expect
    .poll(
      () =>
        logRequests
          .filter((url) => url.searchParams.get('view') === 'filters')
          .at(-1)
          ?.searchParams.get('from') ?? null,
    )
    .not.toBe('2026-01-01');
  const catalogRequests = logRequests.filter((url) => url.searchParams.get('view') === 'filters');
  expect(catalogRequests.length).toBeGreaterThanOrEqual(2);
  expect(catalogRequests[0]!.searchParams.get('from')).toBe('2026-01-01');
  expect(catalogRequests.at(-1)!.searchParams.get('from')).not.toBe('2026-01-01');
  for (const request of logRequests) {
    expect(request.pathname).toContain(`/projects/${demoProject.id}/logs`);
  }
});

test('events header keeps one activity backlink inside the header without a UTC badge', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await stubEventsPage(page);
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}`);
  const title = page.getByRole('heading', { name: 'Eventi', level: 1 });
  await expect(title).toBeVisible();
  const header = page.locator('header').filter({ has: title });
  await expect(header).toHaveCount(1);
  const backlink = header.getByRole('link', { name: 'Torna all’attività' });
  await expect(backlink).toBeVisible();
  await expect(backlink).toHaveCount(1);
  await expect(page.getByRole('link', { name: 'Torna all’attività' })).toHaveCount(1);
  const backlinkBox = await backlink.boundingBox();
  const titleBox = await title.boundingBox();
  expect(backlinkBox).not.toBeNull();
  expect(titleBox).not.toBeNull();
  expect(backlinkBox!.x).toBeGreaterThan(titleBox!.x + titleBox!.width);
  expect(await header.innerText()).not.toContain('UTC');
  const href = new URL((await backlink.getAttribute('href')) ?? '', 'https://console.example.com');
  expect(href.pathname).toBe('/console/activity/');
  expect(href.searchParams.get('company')).toBe(demoCompany.id);
  expect(href.searchParams.get('project')).toBe(demoProject.id);
  expect(href.searchParams.get('from')).toBe('2026-01-01');
  expect(href.searchParams.get('to')).toBe('2026-01-31');
  expect(href.searchParams.has('api_key_id')).toBe(false);

  await page.setViewportSize({ width: 320, height: 900 });
  await expect(backlink).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
});

test('shows the recorded reasoning effort in event rows and details', async ({ page }) => {
  await stubEventsPage(page);
  await page.goto(`/console/events/?${scopeQuery}&${windowQuery}`);
  const table = page.getByRole('table', { name: 'Eventi del progetto' });
  await expect(table.getByText('Reasoning effort richiesto: max', { exact: true })).toBeVisible();
  await table.getByRole('button', { name: /Apri dettagli turn.completed/ }).click();
  const detail = page.getByRole('dialog', { name: 'Dettagli evento' });
  await expect(detail.getByText('Reasoning effort richiesto', { exact: true })).toBeVisible();
  await expect(detail.getByText('max', { exact: true })).toBeVisible();
});
