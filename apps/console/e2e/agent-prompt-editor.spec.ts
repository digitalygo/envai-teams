import { expect, test, type Locator, type Page, type Route } from '@playwright/test';
import {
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

const promptedAgent: AgentFixture = {
  id: 'agt_01j5e2eprompted00000000a',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'analista-dati',
  description: 'Agente di analisi con prompt Markdown.',
  system_prompt: 'Sei l assistente di analisi.\n\nRispondi sempre in italiano.',
  model: 'openai/gpt-5',
  mode: 'primary',
  tools_enabled: [{ name: 'read' }],
  external_tools_enabled: [],
  permissions: {},
  can_write_knowledge: true,
  can_write_skills: false,
  config: { tono: 'conciso' },
  created_at: '2026-03-01T09:00:00.000000Z',
  updated_at: '2026-03-02T09:00:00.000000Z',
};

const modelCatalog = {
  object: 'list',
  data: [
    { id: 'openai/gpt-5', object: 'model', type: 'llm', display_name: 'GPT-5', deprecated: false },
  ],
  defaults: { orchestrator: 'openai/gpt-5', subagent: null },
};

const clientTools = { data: [] };

const toolbarLabels = [
  'Titolo di sezione',
  'Grassetto',
  'Corsivo',
  'Elenco puntato',
  'Elenco numerato',
  'Citazione',
  'Codice inline',
  'Blocco di codice',
  'Collegamento',
];

const editorUrl = `/console/agents/?company=${demoCompany.id}&project=${demoProject.id}&agent=${promptedAgent.id}`;

function jsonEnvelope(body: unknown, status = 200) {
  return { status, contentType: 'application/json', body: JSON.stringify(body) };
}

function logRouteRequest(requests: LoggedRequest[], route: Route) {
  requests.push({
    method: route.request().method(),
    url: route.request().url(),
    headers: route.request().headers(),
    body: route.request().postDataJSON(),
  });
}

async function mockAgentPromptApi(page: Page, requests: LoggedRequest[]): Promise<void> {
  await page.route(/\/api\/v1\/agents(\?.*)?$/, async (route) => {
    logRouteRequest(requests, route);
    await route.fulfill(jsonEnvelope({ data: [promptedAgent] }));
  });

  await page.route(/\/api\/v1\/agents\/agt_[a-z0-9]+$/, async (route) => {
    logRouteRequest(requests, route);
    await route.fulfill(jsonEnvelope({ data: promptedAgent }));
  });

  await page.route('**/api/v1/models', async (route) => {
    await route.fulfill(jsonEnvelope(modelCatalog));
  });

  await page.route('**/api/v1/tools', async (route) => {
    await route.fulfill(jsonEnvelope(clientTools));
  });
}

function trackExternalRequests(page: Page): string[] {
  const external: string[] = [];
  page.on('request', (request) => {
    const url = request.url();
    if (
      url.startsWith('http://127.0.0.1:4173') ||
      url.startsWith('data:') ||
      url.startsWith('blob:')
    ) {
      return;
    }
    external.push(url);
  });
  return external;
}

async function selectFirstLine(prompt: Locator) {
  await prompt.evaluate((element: HTMLTextAreaElement) => {
    element.focus();
    element.setSelectionRange(0, element.value.indexOf('\n'));
  });
}

async function selectNeedle(prompt: Locator, needle: string) {
  await prompt.evaluate((element: HTMLTextAreaElement, target: string) => {
    const start = element.value.indexOf(target);
    element.focus();
    element.setSelectionRange(start, start + target.length);
  }, needle);
}

async function selectEnd(prompt: Locator) {
  await prompt.evaluate((element: HTMLTextAreaElement) => {
    element.focus();
    element.setSelectionRange(element.value.length, element.value.length);
  });
}

test.describe('agent prompt markdown editor at 1440x900', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('edits the prompt with the toolbar and saves the exact raw payload', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    const external = trackExternalRequests(page);
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentPromptApi(page, requests);

    await page.goto(editorUrl);
    await expect(page.getByRole('heading', { name: 'Modifica agente' })).toBeVisible();

    await page.getByRole('tab', { name: 'Istruzioni' }).click();
    const prompt = page.getByLabel('Prompt di sistema');
    await expect(prompt).toHaveValue(promptedAgent.system_prompt);

    await selectFirstLine(prompt);
    await page.getByRole('button', { name: 'Titolo di sezione' }).click();
    await expect(prompt).toHaveValue(
      '## Sei l assistente di analisi.\n\nRispondi sempre in italiano.',
    );

    await selectNeedle(prompt, 'italiano');
    await page.getByRole('button', { name: 'Grassetto' }).click();
    await expect(prompt).toHaveValue(
      '## Sei l assistente di analisi.\n\nRispondi sempre in **italiano**.',
    );

    await selectEnd(prompt);
    await prompt.pressSequentially('\n\n[Guida operativa](https://example.com/guida)');
    const editedPrompt =
      '## Sei l assistente di analisi.\n\nRispondi sempre in **italiano**.\n\n[Guida operativa](https://example.com/guida)';
    await expect(prompt).toHaveValue(editedPrompt);

    await page.getByRole('button', { name: 'Anteprima' }).click();
    const preview = page.getByRole('region', { name: 'Anteprima del prompt' });
    await expect(preview).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Sei l assistente di analisi.' })).toBeVisible();
    await expect(preview.getByText('Rispondi sempre in')).toBeVisible();
    const guide = preview.getByRole('link', { name: 'Guida operativa' });
    await expect(guide).toHaveAttribute('href', 'https://example.com/guida');
    await expect(guide).toHaveAttribute('target', '_blank');
    await expect(guide).toHaveAttribute('rel', 'noopener noreferrer');
    await expect(guide).toHaveAttribute('referrerpolicy', 'no-referrer');
    await expect(preview.locator('img, svg, iframe, script, style')).toHaveCount(0);
    await expect(prompt).toHaveCount(0);

    await page.getByRole('button', { name: 'Scrivi' }).click();
    await expect(prompt).toHaveValue(editedPrompt);
    await expect(page.getByRole('region', { name: 'Anteprima del prompt' })).toHaveCount(0);

    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    const agentRequests = () => requestsToUrl(requests, `/agents/${promptedAgent.id}`);
    await expect
      .poll(() => agentRequests().find((request) => request.method === 'PUT')?.body)
      .toEqual({ system_prompt: editedPrompt });
    const put = agentRequests().find((request) => request.method === 'PUT');
    expect(put?.headers['x-envai-project-id']).toBe(demoProject.id);
    await expect(page.getByRole('button', { name: 'Salva modifiche' })).toBeEnabled();
    expect(external).toEqual([]);
  });

  test('keeps the saved prompt untouched when only previewing', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentPromptApi(page, requests);

    await page.goto(editorUrl);
    await expect(page.getByRole('heading', { name: 'Modifica agente' })).toBeVisible();
    await page.getByRole('tab', { name: 'Istruzioni' }).click();

    await page.getByRole('button', { name: 'Anteprima' }).click();
    const preview = page.getByRole('region', { name: 'Anteprima del prompt' });
    await expect(preview).toBeVisible();
    await expect(preview.locator('p').first()).toHaveText('Sei l assistente di analisi.');

    await page.getByRole('button', { name: 'Scrivi' }).click();
    await expect(page.getByLabel('Prompt di sistema')).toHaveValue(promptedAgent.system_prompt);

    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    await expect(page.getByText('Nessuna modifica da salvare.')).toBeVisible();
    const putRequests = requestsToUrl(requests, `/agents/${promptedAgent.id}`).filter(
      (request) => request.method === 'PUT',
    );
    expect(putRequests).toEqual([]);
  });
});

test.describe('agent prompt markdown editor at 320x700', () => {
  test.use({ viewport: { width: 320, height: 700 } });

  test('wraps the toolbar, keeps the editor usable, and confines the layout', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    const external = trackExternalRequests(page);
    await mockAuthApi(page, { requests, user: demoUser });
    await mockAgentPromptApi(page, requests);

    await page.goto(editorUrl);
    await page.getByRole('tab', { name: 'Istruzioni' }).click();

    const prompt = page.getByLabel('Prompt di sistema');
    await expect(prompt).toBeVisible();
    for (const name of toolbarLabels) {
      await expect(page.getByRole('button', { name })).toBeVisible();
    }
    const pageWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(pageWidth).toBeLessThanOrEqual(320);

    await selectNeedle(prompt, 'Rispondi');
    await page.getByRole('button', { name: 'Grassetto' }).click();
    await expect(prompt).toHaveValue(
      'Sei l assistente di analisi.\n\n**Rispondi** sempre in italiano.',
    );

    await page.getByRole('button', { name: 'Anteprima' }).click();
    const preview = page.getByRole('region', { name: 'Anteprima del prompt' });
    await expect(preview).toBeVisible();
    await expect(preview.locator('p').first()).toHaveText('Sei l assistente di analisi.');
    const previewWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(previewWidth).toBeLessThanOrEqual(320);
    expect(external).toEqual([]);
  });
});
