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

type TeamFixture = {
  id: string;
  project_id: string;
  created_by_user_id: string;
  name: string;
  description: string | null;
  orchestrator_id: string;
  members: {
    agent_definition_id: string;
    name: string;
    position: number;
    role: string | null;
  }[];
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
  tools_enabled: [],
  external_tools_enabled: [],
  permissions: {},
  can_write_knowledge: false,
  can_write_skills: false,
  config: {},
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
  updated_at: '2026-03-03T09:00:00.000000Z',
};

const translatorAgent: AgentFixture = {
  ...writerAgent,
  id: 'agt_01j5e2etranslator000000000c',
  name: 'traduzione-en',
  description: 'Traduzione dei contenuti.',
  updated_at: '2026-03-04T09:00:00.000000Z',
};

const researchTeam: TeamFixture = {
  id: 'team_01j5e2eteam0000000000000a',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'team-ricerca',
  description: 'Ricerca e redazione.',
  orchestrator_id: orchestratorAgent.id,
  members: [
    { agent_definition_id: writerAgent.id, name: writerAgent.name, position: 0, role: 'scrittore' },
  ],
  created_at: '2026-03-05T09:00:00.000000Z',
  updated_at: '2026-03-06T09:00:00.000000Z',
};

const agentList = [orchestratorAgent, writerAgent, translatorAgent];

function jsonEnvelope(body: unknown, status = 200) {
  return { status, contentType: 'application/json', body: JSON.stringify(body) };
}

async function mockTeamApi(
  page: import('@playwright/test').Page,
  requests: LoggedRequest[],
): Promise<void> {
  await page.route(/\/api\/v1\/agents(\?.*)?$/, async (route) => {
    await route.fulfill(jsonEnvelope({ data: agentList }));
  });

  await page.route(/\/api\/v1\/teams(\?.*)?$/, async (route) => {
    requests.push({
      method: route.request().method(),
      url: route.request().url(),
      headers: route.request().headers(),
      body: route.request().postDataJSON(),
    });
    if (route.request().method() === 'POST') {
      await route.fulfill(jsonEnvelope({ data: researchTeam }, 201));
      return;
    }
    await route.fulfill(jsonEnvelope({ data: [researchTeam] }));
  });

  await page.route(/\/api\/v1\/teams\/team_[a-z0-9]+$/, async (route) => {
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
    await route.fulfill(jsonEnvelope({ data: researchTeam }));
  });
}

test.describe('teams management', () => {
  test('lists teams with orchestrator and composition', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockTeamApi(page, requests);

    await page.goto('/console/team/');

    await expect(page.getByRole('heading', { name: 'Team' })).toBeVisible();
    await expect(page.getByText('team-ricerca')).toBeVisible();
    await expect(page.getByText('ricerca-mercato').first()).toBeVisible();
    await expect(page.getByText('1 membro')).toBeVisible();
  });

  test('shows the diagram and reorders members with accessible buttons', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockTeamApi(page, requests);

    await page.goto(
      `/console/team/?company=${demoCompany.id}&project=${demoProject.id}&team=${researchTeam.id}`,
    );
    await expect(page.getByRole('heading', { name: 'Modifica team' })).toBeVisible();

    const diagram = page.getByRole('region', { name: 'Composizione del team' });
    await expect(diagram).toContainText('ricerca-mercato');
    await expect(diagram).toContainText('bozze-testo');

    await page.getByLabel('Aggiungi membro').selectOption(translatorAgent.id);
    await page.getByRole('button', { name: 'Sposta il membro traduzione-en su' }).click();
    await page.getByRole('button', { name: 'Salva modifiche' }).click();

    const teamDetailRequests = () => requestsToUrl(requests, `/teams/${researchTeam.id}`);
    await expect
      .poll(() => teamDetailRequests().find((request) => request.method === 'PUT')?.body)
      .toEqual({
        members: [
          { agent_definition_id: translatorAgent.id, role: null },
          { agent_definition_id: writerAgent.id, role: 'scrittore' },
        ],
      });
    const put = teamDetailRequests().find((request) => request.method === 'PUT');
    expect(JSON.stringify(put?.body)).not.toContain('position');
  });

  test('creates a team with orchestrator and members', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockTeamApi(page, requests);

    await page.goto('/console/team/');
    await page.getByRole('button', { name: 'Crea team' }).first().click();
    await expect(page).toHaveURL(/team=new/);

    const create = page.getByRole('button', { name: 'Crea team' }).last();
    await create.click();
    await expect(page.getByLabel('Nome', { exact: true })).toBeFocused();
    await page.getByLabel('Nome', { exact: true }).fill('team-nuovo');
    await create.click();
    await expect(page.getByLabel('Orchestratore')).toBeFocused();
    await page.getByLabel('Orchestratore').selectOption(orchestratorAgent.id);
    await page.getByLabel('Aggiungi membro').selectOption(writerAgent.id);
    await page.getByRole('button', { name: 'Crea team' }).last().click();

    await expect(page).toHaveURL((url) => !url.searchParams.has('team'));
    await expect(page.getByRole('status').filter({ hasText: 'Team creato' })).toBeVisible();
    await expect(page.getByRole('row').filter({ hasText: researchTeam.name })).toContainText(
      'Novità',
    );
    await expect
      .poll(
        () =>
          requestsToUrl(requests, '/api/v1/teams').find((request) => request.method === 'POST')
            ?.body,
      )
      .toEqual({
        name: 'team-nuovo',
        description: null,
        orchestrator_id: orchestratorAgent.id,
        members: [{ agent_definition_id: writerAgent.id, role: null }],
      });
  });

  test('shows a conflict alert when the team deletion conflicts', async ({ page }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, { requests, user: demoUser });
    await mockTeamApi(page, requests);
    await page.route(/\/api\/v1\/teams\/team_[a-z0-9]+$/, async (route) => {
      if (route.request().method() === 'DELETE') {
        await route.fulfill({
          status: 409,
          contentType: 'application/json',
          body: JSON.stringify({ error: { type: 'conflict', message: 'chats' } }),
        });
        return;
      }
      await route.fulfill(jsonEnvelope({ data: researchTeam }));
    });

    await page.goto('/console/team/');
    await page.getByRole('button', { name: 'Elimina il team team-ricerca' }).click();
    await page.getByRole('button', { name: 'Elimina team' }).click();

    await expect(appAlert(page)).toContainText('Conflitto di stato');
    await expect(page.getByText('team-ricerca')).toBeVisible();
  });
});
