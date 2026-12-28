import { expect, test } from '@playwright/test';
import {
  appAlert,
  demoCompany,
  demoProject,
  demoUser,
  mockAuthApi,
  requestsToUrl,
  type LoggedRequest,
} from './support';

type AgentFixture = {
  id: string;
  project_id: string;
  created_by_user_id: string;
  name: string;
  description: string | null;
  system_prompt: string;
  model: string | null;
  mode: 'primary' | 'subagent';
  tools_enabled: { name: string }[];
  external_tools_enabled: { name: string }[];
  permissions: Record<string, unknown>;
  can_write_knowledge: boolean;
  can_write_skills: boolean;
  config: Record<string, unknown>;
  created_at: string;
  updated_at: string;
};

const orchestratorAgent: AgentFixture = {
  id: 'agt_01j5e2eprimary00000000000a',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'ricerca-mercato',
  description: 'Agente orchestratore della ricerca.',
  system_prompt: 'Sei l orchestratore della ricerca.',
  model: 'openai/gpt-5',
  mode: 'primary',
  tools_enabled: [{ name: 'read' }],
  external_tools_enabled: [],
  permissions: { web: true },
  can_write_knowledge: true,
  can_write_skills: false,
  config: { style: 'conciso' },
  created_at: '2026-03-01T09:00:00.000000Z',
  updated_at: '2026-03-02T09:00:00.000000Z',
};

const writerAgent: AgentFixture = {
  ...orchestratorAgent,
  id: 'agt_01j5e2ewriter000000000000b',
  name: 'bozze-testo',
  description: null,
  system_prompt: 'Scrivi bozze di testo.',
  model: null,
  mode: 'subagent',
  tools_enabled: [],
  permissions: {},
  config: {},
  updated_at: '2026-03-03T09:00:00.000000Z',
};

const agentList = [orchestratorAgent, writerAgent];

const modelCatalog = {
  object: 'list',
  data: [
    { id: 'openai/gpt-5', object: 'model', type: 'llm', display_name: 'GPT-5', deprecated: false },
  ],
  defaults: { orchestrator: 'openai/gpt-5', subagent: null },
};

const clientTools = {
  data: [{ id: 'tool_01', name: 'send_email', kind: 'client', description: null }],
};

function agentEnvelope(body: unknown, status = 200) {
  return { status, contentType: 'application/json', body: JSON.stringify(body) };
}

async function mockAgentApi(
  page: import('@playwright/test').Page,
  requests: LoggedRequest[],
): Promise<void> {
  await page.route(/\/api\/v1\/agents(\?.*)?$/, async (route) => {
    requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: route.request().postDataJSON(),
    });
    if (route.request().method() === 'POST') {
      await route.fulfill(agentEnvelope({ data: orchestratorAgent }, 201));
      return;
    }
    await route.fulfill(agentEnvelope({ data: agentList }));
  });

  await page.route(/\/api\/v1\/agents\/agt_[a-z0-9]+$/, async (route) => {
    requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: route.request().postDataJSON(),
    });
    const method = route.request().method();
    if (method === 'DELETE') {
      await route.fulfill({ status: 204, contentType: 'application/json', body: '' });
      return;
    }
    if (method === 'PUT') {
      await route.fulfill(agentEnvelope({ data: orchestratorAgent }));
      return;
    }
    await route.fulfill(agentEnvelope({ data: orchestratorAgent }));
  });

  await page.route('**/api/v1/models', async (route) => {
    await route.fulfill(agentEnvelope(modelCatalog));
  });

  await page.route('**/api/v1/tools', async (route) => {
    await route.fulfill(agentEnvelope(clientTools));
  });
}

test.describe('agents management', () => {
  test('lists agents and opens the editor from the row link', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentApi(page, requests);

    await page.goto('/console/agents/');

    await expect(page.getByRole('heading', { name: 'Agenti' })).toBeVisible();
    await expect(page.getByText('ricerca-mercato')).toBeVisible();
    await expect(page.getByText('Predefinito')).toBeVisible();

    await page.getByRole('link', { name: "Apri l'agente ricerca-mercato" }).click();
    await expect(page).toHaveURL(/agent=agt_01j5e2eprimary00000000000a/);
    await expect(page.getByRole('heading', { name: 'Modifica agente' })).toBeVisible();
    await expect(page.getByLabel('Prompt di sistema')).toHaveValue(orchestratorAgent.system_prompt);
  });

  test('saves only the changed prompt on update', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentApi(page, requests);

    await page.goto(
      `/console/agents/?company=${demoCompany.id}&project=${demoProject.id}&agent=${orchestratorAgent.id}`,
    );
    await expect(page.getByRole('heading', { name: 'Modifica agente' })).toBeVisible();

    const prompt = page.getByLabel('Prompt di sistema');
    await page.getByRole('tab', { name: 'Istruzioni' }).click();
    await prompt.fill('Prompt aggiornato dall editor.');
    await page.getByRole('button', { name: 'Salva modifiche' }).click();

    await expect(page.getByText('Nessuna modifica da salvare.')).toHaveCount(0);
    const agentDetailRequests = () => requestsToUrl(requests, `/agents/${orchestratorAgent.id}`);
    await expect
      .poll(() => agentDetailRequests().find((request) => request.method === 'PUT')?.body)
      .toEqual({ system_prompt: 'Prompt aggiornato dall editor.' });
    const put = agentDetailRequests().find((request) => request.method === 'PUT');
    expect(put?.headers['x-envai-project-id']).toBe(demoProject.id);
  });

  test('creates an agent and highlights it in the list', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentApi(page, requests);

    await page.goto('/console/agents/');
    await page.getByRole('button', { name: 'Crea agente' }).first().click();
    await expect(page).toHaveURL(/agent=new/);

    const create = page.getByRole('button', { name: 'Crea agente' }).last();
    await create.click();
    await expect(page.getByLabel('Nome', { exact: true })).toBeFocused();
    await page.getByLabel('Nome', { exact: true }).fill('nuovo-agente');
    await create.click();
    await expect(page.getByRole('tab', { name: 'Istruzioni' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(page.getByLabel('Prompt di sistema')).toBeFocused();
    await page.getByLabel('Prompt di sistema').fill('Prompt del nuovo agente.');
    await page.getByRole('button', { name: 'Crea agente' }).last().click();

    await expect(page).toHaveURL((url) => !url.searchParams.has('agent'));
    await expect(page.getByRole('status').filter({ hasText: 'Agente creato' })).toBeVisible();
    await expect(page.getByRole('row').filter({ hasText: orchestratorAgent.name })).toContainText(
      'Novità',
    );
    await expect
      .poll(
        () =>
          requestsToUrl(requests, '/api/v1/agents').find((request) => request.method === 'POST')
            ?.body,
      )
      .toMatchObject({
        name: 'nuovo-agente',
        system_prompt: 'Prompt del nuovo agente.',
        mode: 'primary',
      });
  });

  test('keeps the row and shows a conflict alert when deletion conflicts', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentApi(page, requests);
    await page.route(`**/api/v1/agents/${orchestratorAgent.id}`, async (route) => {
      if (route.request().method() === 'DELETE') {
        await route.fulfill({
          status: 409,
          contentType: 'application/json',
          body: JSON.stringify({ error: { type: 'conflict', message: 'orchestrator' } }),
        });
        return;
      }
      await route.fulfill(agentEnvelope({ data: orchestratorAgent }));
    });

    await page.goto('/console/agents/');
    await page.getByRole('button', { name: "Elimina l'agente ricerca-mercato" }).click();
    await page.getByRole('button', { name: 'Elimina agente' }).click();

    await expect(appAlert(page)).toContainText('Conflitto di stato');
    await expect(page.getByText('ricerca-mercato')).toBeVisible();
  });
});

for (const viewport of [
  { width: 1440, height: 900 },
  { width: 320, height: 568 },
]) {
  test(`opens the correct agent tab and clears the fixed bars for invalid input at ${viewport.width}px`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentApi(page, requests);
    await page.goto('/console/agents/');
    await page.getByRole('button', { name: 'Crea agente' }).first().click();
    await page.getByLabel('Nome', { exact: true }).fill('agente-di-test');
    await page.getByRole('tab', { name: 'Permessi' }).click();
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const footer = page.locator('[data-editor-action-bar]');
    await footer.getByRole('button', { name: 'Crea agente' }).click();
    const banner = page.locator('[data-save-outcome=error]');
    const prompt = page.getByLabel('Prompt di sistema');
    await expect(banner).toBeInViewport({ ratio: 1 });
    await expect(page.getByRole('tab', { name: 'Istruzioni' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    await expect(prompt).toBeFocused();
    await expect(prompt).toHaveAttribute('aria-invalid', 'true');
    const [field, top, bottom] = await Promise.all([
      prompt.boundingBox(),
      banner.boundingBox(),
      footer.boundingBox(),
    ]);
    expect(field!.y).toBeGreaterThanOrEqual(top!.y + top!.height);
    expect(field!.y + Math.min(field!.height, 44)).toBeLessThanOrEqual(bottom!.y);
    expect(
      requests.some((request) => request.method === 'POST' && request.url.endsWith('/agents')),
    ).toBe(false);
  });
}
