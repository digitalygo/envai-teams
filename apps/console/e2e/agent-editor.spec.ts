import { expect, test } from '@playwright/test';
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

const editorAgent: AgentFixture = {
  id: 'agt_01j5editorprimary00000000000a',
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

const modelCatalog = {
  object: 'list',
  data: [
    { id: 'openai/gpt-5', object: 'model', type: 'llm', display_name: 'GPT-5', deprecated: false },
    {
      id: 'liquid/lfm-3-1.7b:free',
      object: 'model',
      type: 'llm',
      display_name: 'LFM-3',
      deprecated: false,
    },
    {
      id: 'anthropic/claude-4',
      object: 'model',
      type: 'llm',
      display_name: null,
      deprecated: true,
    },
    { id: 'team_crm', object: 'model', type: 'team', owned_by: 'envai' },
  ],
  defaults: { orchestrator: 'openai/gpt-5', subagent: null },
};

const clientTools = {
  data: [{ id: 'tool_01', name: 'send_email', kind: 'client', description: null }],
};

const manyModelsCatalog = {
  object: 'list',
  data: [
    { id: 'openai/gpt-5', object: 'model', type: 'llm', display_name: 'GPT-5', deprecated: false },
    {
      id: 'long-organization-name-01/super-long-model-identifier-that-wraps-across-lines-0001',
      object: 'model',
      type: 'llm',
      display_name: 'Modello lungo uno',
      deprecated: false,
    },
    {
      id: 'anthropic/claude-4',
      object: 'model',
      type: 'llm',
      display_name: null,
      deprecated: true,
    },
    {
      id: 'google/gemini-2.5-pro',
      object: 'model',
      type: 'llm',
      display_name: 'Gemini 2.5 Pro',
      deprecated: false,
    },
    {
      id: 'deepseek/deepseek-chat-v3.1',
      object: 'model',
      type: 'llm',
      display_name: 'DeepSeek V3.1',
      deprecated: false,
    },
    {
      id: 'meta-llama/llama-4-maverick',
      object: 'model',
      type: 'llm',
      display_name: 'Llama 4 Maverick',
      deprecated: false,
    },
    {
      id: 'mistralai/mistral-large-2411',
      object: 'model',
      type: 'llm',
      display_name: 'Mistral Large',
      deprecated: false,
    },
    {
      id: 'qwen/qwen3-235b-a22b',
      object: 'model',
      type: 'llm',
      display_name: 'Qwen3 235B',
      deprecated: false,
    },
    {
      id: 'liquid/lfm-3-1.7b:free',
      object: 'model',
      type: 'llm',
      display_name: 'Liquid LFM',
      deprecated: false,
    },
    {
      id: 'x-ai/grok-4',
      object: 'model',
      type: 'llm',
      display_name: 'Grok 4',
      deprecated: false,
    },
    {
      id: 'cohere/command-a-03-2025',
      object: 'model',
      type: 'llm',
      display_name: 'Command A',
      deprecated: false,
    },
    {
      id: 'another-very-long-organization-name/suffix-long-identifier-0002',
      object: 'model',
      type: 'llm',
      display_name: 'Modello lungo due',
      deprecated: false,
    },
    { id: 'team_crm', object: 'model', type: 'team', owned_by: 'envai' },
  ],
  defaults: { orchestrator: 'openai/gpt-5', subagent: null },
};

function agentEnvelope(body: unknown, status = 200) {
  return { status, contentType: 'application/json', body: JSON.stringify(body) };
}

async function mockAgentApi(
  page: import('@playwright/test').Page,
  requests: LoggedRequest[],
  options: {
    putDelayMs?: number;
    putGate?: Promise<void>;
    modelCatalog?: typeof modelCatalog;
  } = {},
): Promise<void> {
  let currentAgent: AgentFixture = structuredClone(editorAgent);

  await page.route(/\/api\/v1\/agents(\?.*)?$/, async (route) => {
    requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: route.request().postDataJSON(),
    });
    await route.fulfill(agentEnvelope({ data: [currentAgent] }));
  });

  await page.route(/\/api\/v1\/agents\/agt_[a-z0-9]+$/, async (route) => {
    requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: route.request().postDataJSON(),
    });
    const method = route.request().method();
    if (method === 'PUT') {
      if (options.putGate) {
        await options.putGate;
      }
      if (options.putDelayMs !== undefined) {
        await new Promise((resolve) => setTimeout(resolve, options.putDelayMs));
      }
      currentAgent = {
        ...currentAgent,
        ...(route.request().postDataJSON() as Partial<AgentFixture>),
      };
      await route.fulfill(agentEnvelope({ data: currentAgent }));
      return;
    }
    await route.fulfill(agentEnvelope({ data: currentAgent }));
  });

  await page.route('**/api/v1/models', async (route) => {
    await route.fulfill(agentEnvelope(options.modelCatalog ?? modelCatalog));
  });

  await page.route('**/api/v1/tools', async (route) => {
    await route.fulfill(agentEnvelope(clientTools));
  });
}

function editorUrl(): string {
  return `/console/agents/?company=${demoCompany.id}&project=${demoProject.id}&agent=${editorAgent.id}`;
}

function rowClickPoints(box: { width: number; height: number }) {
  const y = Math.round(box.height / 2);
  return [
    { x: 6, y },
    { x: 30, y },
    { x: Math.round(box.width * 0.6), y },
    { x: box.width - 20, y },
  ];
}

test.describe('agent editor general layout at 1440px', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('orders name, mode, model and description and hides the config tab', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    const params = new URL(page.url()).searchParams;
    expect(params.get('company')).toBe(demoCompany.id);
    expect(params.get('project')).toBe(demoProject.id);
    expect(params.get('agent')).toBe(editorAgent.id);

    await expect(page.getByRole('heading', { name: 'Modifica agente' })).toBeVisible();
    const nameBox = page.getByRole('textbox', { name: 'Nome' });
    const modeBox = page.getByRole('combobox', { name: 'Modalità' });
    const modelBox = page.getByRole('combobox', { name: 'Modello' });
    const descriptionBox = page.getByRole('textbox', { name: 'Descrizione' });
    await expect(nameBox).toBeVisible();
    await expect(modeBox).toHaveValue('primary');
    await expect(modelBox).toHaveValue('GPT-5 · openai/gpt-5');
    await expect(descriptionBox).toHaveValue(editorAgent.description ?? '');

    const boxes = await Promise.all(
      [nameBox, modeBox, modelBox, descriptionBox].map((locator) => locator.boundingBox()),
    );
    const tops = boxes.map((box) => box?.y ?? 0);
    expect(tops).toEqual([...tops].sort((left, right) => left - right));

    await expect(page.getByRole('tab', { name: 'Configurazione' })).toHaveCount(0);
    await expect(page.getByText('Obbligatorio. Nome univoco nel progetto')).toHaveCount(0);
  });

  test('toggles title inference with keyboard, saves only the permission and reloads at mobile width', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Permessi' }).click();
    const toggle = page.getByRole('switch', {
      name: 'Può impostare il titolo automatico della chat',
    });
    await expect(toggle).toBeVisible();
    await expect(toggle).toBeChecked();
    const bounds = await toggle.boundingBox();
    expect(bounds?.height).toBeGreaterThanOrEqual(44);
    await toggle.focus();
    await page.keyboard.press('Space');
    await expect(toggle).not.toBeChecked();
    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    await expect
      .poll(() =>
        requestsToUrl(requests, `/agents/${editorAgent.id}`)
          .filter((request) => request.method === 'PUT')
          .map((request) => request.body),
      )
      .toEqual([{ permissions: { web: true, set_chat_title: false } }]);
    await page.reload();
    await page.getByRole('tab', { name: 'Permessi' }).click();
    await expect(toggle).not.toBeChecked();
    await toggle.click();
    await expect(toggle).toBeChecked();
    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    await expect
      .poll(() =>
        requestsToUrl(requests, `/agents/${editorAgent.id}`)
          .filter((request) => request.method === 'PUT')
          .map((request) => request.body),
      )
      .toEqual([
        { permissions: { web: true, set_chat_title: false } },
        { permissions: { web: true, set_chat_title: true } },
      ]);
    await page.getByRole('tab', { name: 'Generale' }).click();
    await page.getByRole('combobox', { name: 'Modalità' }).selectOption('subagent');
    await page.getByRole('tab', { name: 'Permessi' }).click();
    await expect(toggle).toBeDisabled();
    await expect(toggle).not.toBeChecked();
    expect(
      requestsToUrl(requests, `/agents/${editorAgent.id}`).filter(
        (request) => request.method === 'PUT',
      ),
    ).toHaveLength(2);
  });

  test('searches the model catalog by name and id and commits only chosen options', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    const modelBox = page.getByRole('combobox', { name: 'Modello' });
    await modelBox.click();
    await expect(page.getByRole('option', { name: 'GPT-5 · openai/gpt-5' })).toBeVisible();
    await expect(
      page.getByRole('option', { name: 'LFM-3 · liquid/lfm-3-1.7b:free' }),
    ).toBeVisible();
    await expect(
      page.getByRole('option', { name: 'anthropic/claude-4 (deprecato)' }),
    ).toBeVisible();
    await expect(page.getByRole('option', { name: /team_crm/ })).toHaveCount(0);

    await modelBox.fill('liquid/lfm');
    await expect(
      page.getByRole('option', { name: 'LFM-3 · liquid/lfm-3-1.7b:free' }),
    ).toBeVisible();
    await modelBox.fill('zzz');
    await expect(page.getByText('Nessun modello corrisponde alla ricerca.')).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(modelBox).toHaveValue('GPT-5 · openai/gpt-5');

    await modelBox.fill('arbitrary-model-tag');
    await page.getByRole('heading', { name: 'Modifica agente' }).click();
    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    await expect(page.getByText('Nessuna modifica da salvare.')).toBeVisible();
    expect(
      requestsToUrl(requests, `/agents/${editorAgent.id}`).filter((r) => r.method === 'PUT'),
    ).toHaveLength(0);

    await modelBox.click();
    await page.getByRole('option', { name: 'LFM-3 · liquid/lfm-3-1.7b:free' }).click();
    await expect(modelBox).toHaveValue('LFM-3 · liquid/lfm-3-1.7b:free');
    await page.getByRole('button', { name: 'Salva modifiche' }).click();
    await expect
      .poll(
        () =>
          requestsToUrl(requests, `/agents/${editorAgent.id}`).find((r) => r.method === 'PUT')
            ?.body,
      )
      .toEqual({ model: 'liquid/lfm-3-1.7b:free' });
  });

  test('keeps the builtin tools dropdown open while toggling and closes it on Escape', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Strumenti' }).click();
    await expect(page.getByText('Strumenti server disponibili')).toHaveCount(0);

    const toolsTrigger = page.locator('#agent-tools');
    await toolsTrigger.click();
    const toolsPanel = page.getByRole('dialog', { name: 'Strumenti integrati' });
    await expect(toolsPanel).toBeVisible();
    const cronChoice = toolsPanel.getByRole('checkbox', { name: 'cron' });
    await cronChoice.check();
    await expect(toolsPanel).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(toolsPanel).toHaveCount(0);
    await expect(toolsTrigger).toBeFocused();
  });

  test('disables the fields while a save is pending', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests, { putDelayMs: 800 });

    await page.goto(editorUrl());
    const nameBox = page.getByRole('textbox', { name: 'Nome' });
    await nameBox.fill('nome-aggiornato');
    await page.getByRole('button', { name: 'Salva modifiche' }).click();

    await expect(nameBox).toBeDisabled();
    await expect(nameBox).toBeEnabled({ timeout: 5000 });
  });

  test('blocks row clicks from mutating tools while a save disables the fields', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    const { promise: putGate, resolve: releasePut } = Promise.withResolvers<void>();
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests, { putGate });

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Strumenti' }).click();
    await page.locator('#agent-tools').click();
    const toolsPanel = page.getByRole('dialog', { name: 'Strumenti integrati' });
    const cronRow = toolsPanel.getByRole('checkbox', { name: 'cron' }).locator('xpath=..');
    await cronRow.click({ position: { x: 30, y: 22 } });
    await expect(toolsPanel.getByRole('checkbox', { name: 'cron' })).toBeChecked();

    await page
      .getByRole('button', { name: 'Salva modifiche' })
      .evaluate((element) => (element as HTMLButtonElement).click());

    await expect(page.locator('#agent-tools')).toBeDisabled();
    const delegateCheckbox = toolsPanel.getByRole('checkbox', { name: 'delegate_task' });
    const delegateRow = delegateCheckbox.locator('xpath=..');
    try {
      await expect(toolsPanel).toBeVisible();
      await expect(delegateCheckbox).toBeDisabled();
      const box = await delegateRow.boundingBox();
      expect(box).not.toBeNull();
      await page.mouse.click(
        (box?.x ?? 0) + 30,
        (box?.y ?? 0) + Math.round((box?.height ?? 0) / 2),
      );
      await expect(delegateCheckbox).toBeDisabled();
      await expect(delegateCheckbox).not.toBeChecked();
      await expect(toolsPanel.getByRole('checkbox', { name: 'cron' })).toBeChecked();
      await expect
        .poll(
          () =>
            requestsToUrl(requests, `/agents/${editorAgent.id}`).find((r) => r.method === 'PUT')
              ?.body,
        )
        .toEqual({ tools_enabled: [{ name: 'read' }, { name: 'cron' }] });
    } finally {
      releasePut();
    }

    await expect(page.locator('#agent-tools')).toBeEnabled({ timeout: 5000 });
    await expect(delegateCheckbox).not.toBeChecked();
    await expect(toolsPanel.getByRole('checkbox', { name: 'cron' })).toBeChecked();
    expect(
      requestsToUrl(requests, `/agents/${editorAgent.id}`).filter((r) => r.method === 'PUT'),
    ).toHaveLength(1);
  });
});

test.describe('agent editor markdown prompt integration', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('keeps the raw markdown typed into the system prompt editor', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Istruzioni' }).click();
    const prompt = page.getByLabel('Prompt di sistema');
    await expect(prompt).toHaveValue(editorAgent.system_prompt);
    await prompt.fill('# Titolo\n\nTesto con **grassetto**.');
    await expect(prompt).toHaveValue('# Titolo\n\nTesto con **grassetto**.');
  });
});

test.describe('agent editor tools row click geometry at 440px', () => {
  test.use({ viewport: { width: 440, height: 860 } });

  test('toggles a tool exactly once from every row region and keeps the picker open', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Strumenti' }).click();
    await page.locator('#agent-tools').click();
    const toolsPanel = page.getByRole('dialog', { name: 'Strumenti integrati' });
    const cronCheckbox = toolsPanel.getByRole('checkbox', { name: 'cron' });
    const cronRow = cronCheckbox.locator('xpath=..');
    const box = await cronRow.boundingBox();
    expect(box).not.toBeNull();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
    expect(box?.width ?? 0).toBeGreaterThan(280);

    for (const point of rowClickPoints(box ?? { width: 0, height: 0 })) {
      await cronRow.click({ position: point });
      await expect(cronCheckbox).toBeChecked();
      await expect(cronCheckbox).toBeFocused();
      await expect(toolsPanel).toBeVisible();
      await cronRow.click({ position: point });
      await expect(cronCheckbox).not.toBeChecked();
      await expect(toolsPanel).toBeVisible();
    }

    await cronCheckbox.click();
    await expect(cronCheckbox).toBeChecked();
    await expect(toolsPanel).toBeVisible();

    await page.keyboard.press('Escape');
    await expect(toolsPanel).toHaveCount(0);
    await expect(page.locator('#agent-tools')).toBeFocused();
  });

  test('keeps two whole-row choices selected and open and toggles them with space', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Strumenti' }).click();
    await page.locator('#agent-tools').click();
    const toolsPanel = page.getByRole('dialog', { name: 'Strumenti integrati' });
    const cronCheckbox = toolsPanel.getByRole('checkbox', { name: 'cron' });
    const delegateCheckbox = toolsPanel.getByRole('checkbox', { name: 'delegate_task' });

    await cronCheckbox.locator('xpath=..').click({ position: { x: 30, y: 22 } });
    await delegateCheckbox.locator('xpath=..').click({ position: { x: 30, y: 22 } });
    await expect(cronCheckbox).toBeChecked();
    await expect(delegateCheckbox).toBeChecked();
    await expect(toolsPanel).toBeVisible();

    await cronCheckbox.press('Space');
    await expect(cronCheckbox).not.toBeChecked();
    await expect(delegateCheckbox).toBeChecked();
    await expect(toolsPanel).toBeVisible();
    await cronCheckbox.press('Space');
    await expect(cronCheckbox).toBeChecked();

    await cronCheckbox.locator('xpath=..').click({ position: { x: 30, y: 22 } });
    await expect(cronCheckbox).not.toBeChecked();
    await expect(delegateCheckbox).toBeChecked();
    await expect(toolsPanel).toBeVisible();
  });
});

test.describe('agent editor mobile at 320px', () => {
  test.use({ viewport: { width: 320, height: 720 } });

  test('reflows the general fields and the model dropdown without horizontal scrolling', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await expect(page.getByRole('textbox', { name: 'Nome' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );

    const modelBox = page.getByRole('combobox', { name: 'Modello' });
    await modelBox.click();
    await expect(
      page.getByRole('option', { name: 'LFM-3 · liquid/lfm-3-1.7b:free' }),
    ).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );
  });

  test('keeps the model dropdown fully inside the viewport on open and while filtering', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests, { modelCatalog: manyModelsCatalog });

    await page.goto(editorUrl());
    const modelBox = page.getByRole('combobox', { name: 'Modello' });
    const listbox = page.getByRole('listbox', { name: 'Modello' });

    const assertPopupInsideViewport = async () => {
      const box = await listbox.boundingBox();
      const innerSize = await page.evaluate(() => ({
        width: window.innerWidth,
        height: window.innerHeight,
      }));
      expect(box?.y ?? Infinity).toBeGreaterThanOrEqual(0);
      expect((box?.y ?? 0) + (box?.height ?? Infinity)).toBeLessThanOrEqual(innerSize.height);
      expect(box?.x ?? Infinity).toBeGreaterThanOrEqual(0);
      expect((box?.x ?? 0) + (box?.width ?? Infinity)).toBeLessThanOrEqual(innerSize.width);
    };

    await modelBox.click();
    await expect(listbox).toBeVisible();
    await expect(page.getByRole('option', { name: /Modello lungo uno/ })).toBeVisible();
    await assertPopupInsideViewport();

    for (let index = 0; index < 10; index += 1) {
      await modelBox.press('ArrowDown');
    }
    await expect(modelBox).toBeFocused();
    await expect(modelBox).toHaveAttribute('aria-activedescendant', /-option-11$/);
    await assertPopupInsideViewport();

    await modelBox.fill('gpt');
    await expect(page.getByRole('option', { name: 'GPT-5 · openai/gpt-5' })).toBeVisible();
    await assertPopupInsideViewport();

    await modelBox.fill('');
    await expect(page.getByRole('option', { name: /Modello lungo due/ })).toBeVisible();
    await assertPopupInsideViewport();

    await page.keyboard.press('Escape');
    await expect(listbox).toHaveCount(0);
    await expect(modelBox).toBeFocused();
    await expect(modelBox).toHaveValue('GPT-5 · openai/gpt-5');
  });

  test('keeps the tools dropdown inside the viewport', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Strumenti' }).click();
    await page.locator('#agent-tools').click();
    await expect(page.getByRole('dialog', { name: 'Strumenti integrati' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );
  });

  test('toggles a tool exactly once from every row region at 320px', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests });
    await mockAgentApi(page, requests);

    await page.goto(editorUrl());
    await page.getByRole('tab', { name: 'Strumenti' }).click();
    await page.locator('#agent-tools').click();
    const toolsPanel = page.getByRole('dialog', { name: 'Strumenti integrati' });
    const cronCheckbox = toolsPanel.getByRole('checkbox', { name: 'cron' });
    const cronRow = cronCheckbox.locator('xpath=..');
    const box = await cronRow.boundingBox();
    expect(box).not.toBeNull();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);

    for (const point of rowClickPoints(box ?? { width: 0, height: 0 })) {
      await cronRow.click({ position: point });
      await expect(cronCheckbox).toBeChecked();
      await expect(toolsPanel).toBeVisible();
      await cronRow.click({ position: point });
      await expect(cronCheckbox).not.toBeChecked();
      await expect(toolsPanel).toBeVisible();
    }

    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      320,
    );
  });
});
