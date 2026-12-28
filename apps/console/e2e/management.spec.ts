import { expect, test, type Page, type Route } from '@playwright/test';
import {
  appAlert,
  demoAgent,
  demoAgentSecond,
  demoCompany,
  demoLogEntry,
  demoProject,
  demoTeam,
  demoUsageDay,
  demoUser,
  demoWorkspace,
  mockAuthApi,
  requestsTo,
  unverifiedUser,
  type LoggedRequest,
  type MockAgent,
  type MockLogEntry,
  type MockTeam,
  type MockUsageDay,
  type MockWorkspace,
} from './support';

test.describe('management context states', () => {
  test('redirects unverified accounts to the account view with the resend action', async ({
    page,
  }) => {
    const requests: LoggedRequest[] = [];
    await mockAuthApi(page, {
      requests,
      csrfTokens: ['csrf-verify'],
      user: unverifiedUser,
      management: { companies: [], projects: [] },
    });

    await page.goto('/console/dashboard/');

    await expect(page).toHaveURL(/\/console\/account\/?(\?.*)?$/);
    await expect(page.getByText('Verifica il tuo indirizzo email')).toBeVisible();
    await page.getByRole('button', { name: "Invia di nuovo l'email di verifica" }).click();

    await expect(
      page.getByText('Email di verifica inviata. Controlla la posta in arrivo.'),
    ).toBeVisible();
    const resendRequest = requestsTo(requests, '/auth/email/verification-notification')[0];
    expect(resendRequest?.method).toBe('POST');
    expect(resendRequest?.headers['x-csrf-token']).toBe('csrf-verify');
    expect(requestsTo(requests, '/auth/csrf').length).toBeGreaterThan(0);
  });

  test('shows the empty companies state without inventing a project', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { companies: [], projects: [] },
    });

    await page.goto('/console/dashboard/');

    await expect(page.getByText('Nessuna azienda disponibile')).toBeVisible();
    await expect(page.getByText('Nessun progetto disponibile')).toHaveCount(0);
  });

  test('shows the missing project state for a company without assignments', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { companies: [demoCompany], projects: [] },
    });

    await page.goto('/console/dashboard/');

    await expect(page.getByText('Nessun progetto disponibile')).toBeVisible();
  });

  test('keeps project scoped content hidden while the context read fails', async ({ page }) => {
    await mockAuthApi(page, {
      requests: [],
      user: demoUser,
      management: { companies: [demoCompany], projects: [demoProject], failCompanies: 503 },
    });

    await page.goto('/console/dashboard/');

    await expect(appAlert(page)).toContainText('Servizio non disponibile');
    await expect(page.getByText(demoProject.name)).toHaveCount(0);
    await page.getByRole('button', { name: 'Riprova' }).click();
    await expect(appAlert(page)).toContainText('Servizio non disponibile');
  });
});

test.describe('project overview reports', () => {
  async function stubJson(route: Route, status: number, body: unknown) {
    await route.fulfill({
      status,
      contentType: 'application/json',
      body: status === 204 ? '' : JSON.stringify(body),
    });
  }

  function reportBody(items: unknown[]): unknown {
    return {
      data: items,
      links: { first: null, last: null, prev: null, next: null },
      meta: {
        current_page: 1,
        from: items.length === 0 ? null : 1,
        last_page: 1,
        per_page: 31,
        to: items.length === 0 ? null : items.length,
        total: items.length,
      },
    };
  }

  async function stubOverview(
    page: Page,
    fixtures: {
      agents?: MockAgent[];
      teams?: MockTeam[];
      workspaces?: MockWorkspace[];
      usage?: unknown[];
      logs?: MockLogEntry[];
      logsStatus?: number;
      recentStatus?: number;
      noRecent?: boolean;
    },
  ) {
    await page.route(/\/api\/v1\/agents(\?.*)?$/, async (route) => {
      await stubJson(route, 200, { data: fixtures.agents ?? [demoAgent, demoAgentSecond] });
    });
    await page.route(/\/api\/v1\/teams(\?.*)?$/, async (route) => {
      await stubJson(route, 200, { data: fixtures.teams ?? [demoTeam] });
    });
    await page.route(/\/api\/v1\/workspaces(\?.*)?$/, async (route) => {
      await stubJson(route, 200, { data: fixtures.workspaces ?? [demoWorkspace] });
    });
    await page.route(/\/api\/v1\/projects\/[^/]+\/usage(\?.*)?$/, async (route) => {
      await stubJson(route, 200, reportBody(fixtures.usage ?? [demoUsageDay()]));
    });
    if (fixtures.recentStatus || fixtures.noRecent) {
      await page.route(/\/api\/v1\/projects\/[^/]+\/recent-calls(\?.*)?$/, async (route) => {
        await stubJson(
          route,
          fixtures.recentStatus ?? 200,
          fixtures.noRecent
            ? { data: [] }
            : {
                error: { type: 'server_error', message: 'down' },
              },
        );
      });
    }
    await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) => {
      const status = fixtures.logsStatus ?? 200;
      await stubJson(
        route,
        status,
        status === 200
          ? reportBody(fixtures.logs ?? [demoLogEntry()])
          : { error: { type: 'server_error', message: 'down' } },
      );
    });
  }

  test('shows EUR spend, calls, turns, resource counts and recent calls', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });
    await stubOverview(page, {
      agents: [demoAgent, demoAgentSecond, { ...demoAgent, id: 'agt_01j5demoagent00000000000c' }],
      teams: [demoTeam, { ...demoTeam, id: 'team_01j5demoteam00000000000b' }],
      workspaces: [demoWorkspace],
      usage: [
        demoUsageDay({
          customer_cost: { currency: 'EUR', amount: '0.11' },
          totals: [
            { currency: 'EUR', amount: '0.100000000000' },
            { currency: 'USD', amount: '1.250000000000' },
          ],
          invocation_count: 8,
          unknown_invocations: 1,
          not_submitted_invocations: 1,
          completion_count: 4,
          media: {
            customer_cost: { currency: 'EUR', amount: '2.2' },
            totals: [{ currency: 'USD', amount: '2.500000000000' }],
            priced_observations: 2,
            unknown_observations: 1,
            unknown_currency_observations: 1,
            by_api_key: [],
          },
        }),
      ],
      logs: [
        demoLogEntry(),
        demoLogEntry({ id: 'evt_01j5demoevent0000000000b', type: 'turn.control', agent: {} }),
      ],
    });

    await page.goto('/console/dashboard/');

    await expect(page.getByText('Addebiti', { exact: true })).toBeVisible();
    await expect(page.getByText('Oggi · UTC', { exact: true })).toHaveCount(0);
    await expect(page.locator('.lucide-calendar-days')).toHaveCount(0);
    await expect(page.getByText('0,11', { exact: true })).toBeVisible();
    await expect(page.getByText('1.250000000000')).toHaveCount(0);
    await expect(page.getByText('2,2', { exact: true })).toBeVisible();
    await expect(page.getByText(/costo sconosciuto/)).toHaveCount(0);
    await expect(page.getByText('1 osservazione media senza costo')).toBeVisible();
    await expect(page.getByText('1 osservazione media con valuta sconosciuta')).toBeVisible();
    await expect(page.getByText('8', { exact: true })).toBeVisible();
    await expect(page.getByText('4', { exact: true })).toBeVisible();
    await expect(page.getByText('3', { exact: true })).toBeVisible();
    await expect(page.getByText('2', { exact: true })).toBeVisible();
    await expect(page.getByText('1', { exact: true })).toBeVisible();
    await expect(page.getByText('mistralai/mistral-5-flash')).toBeVisible();
    await expect(page.getByText('turn.control')).toHaveCount(0);
  });

  test('keeps the resource counts while usage and logs report an empty day', async ({ page }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });
    await stubOverview(page, {
      agents: [demoAgent, demoAgentSecond, { ...demoAgent, id: 'agt_01j5demoagent00000000000c' }],
      usage: [demoUsageDay({ date: '2020-01-01', invocation_count: 0, completion_count: 0 })],
      logs: [],
      noRecent: true,
    });

    await page.goto('/console/dashboard/');

    await expect(
      page.getByText('Nessuna attività registrata oggi.', { exact: true }),
    ).toBeVisible();
    await expect(page.getByText('Nessuna chiamata recente con costo registrato.')).toBeVisible();
    await expect(page.getByText('3', { exact: true })).toBeVisible();
  });

  test('keeps a failing recent calls read independent from the rest of the overview', async ({
    page,
  }) => {
    await mockAuthApi(page, { requests: [], user: demoUser });
    await stubOverview(page, { recentStatus: 503 });

    await page.goto('/console/dashboard/');

    await expect(page.getByText('1,15', { exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Riprova' })).toBeVisible();
    await expect(page.getByText('turn.completed')).toHaveCount(0);
  });
});
