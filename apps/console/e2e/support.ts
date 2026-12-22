import type { Page, Route } from '@playwright/test';

export type MockCompany = {
  id: string;
  name: string;
  created_by_user_id: string | null;
  role?: 'user' | 'admin' | null;
  created_at: string | null;
  updated_at: string | null;
};

export type MockProject = {
  id: string;
  company_id: string;
  name: string;
  description: string | null;
  created_at: string | null;
  updated_at: string | null;
};

export type MockAgent = {
  id: string;
  project_id: string;
  created_by_user_id: string | null;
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

export type MockTeam = {
  id: string;
  project_id: string;
  created_by_user_id: string | null;
  name: string;
  description: string | null;
  orchestrator_id: string;
  members: { agent_definition_id: string; name: string; position: number; role: string | null }[];
  created_at: string;
  updated_at: string;
};

export type MockWorkspace = {
  id: string;
  name: string;
  metadata: Record<string, unknown> | null;
  created_at: string | null;
  updated_at: string | null;
};

export type MockApiKey = {
  id: string;
  project_id: string;
  created_by_user_id: string | null;
  name: string;
  scopes: string[];
  expires_at: string | null;
  revoked_at: string | null;
  created_at: string;
};

export type MockMoney = { currency: string; amount: string };

export type MockUsageDay = {
  date: string;
  customer_cost?: MockMoney | null;
  totals: MockMoney[];
  invocation_count: number;
  unknown_invocations: number;
  not_submitted_invocations: number;
  completion_count: number;
  by_api_key: unknown[];
  media: {
    customer_cost?: MockMoney | null;
    totals: MockMoney[];
    priced_observations: number;
    unknown_observations: number;
    unknown_currency_observations: number;
    by_api_key: unknown[];
  };
  by_project: unknown[] | null;
};

export type MockLogEntry = {
  id: string;
  project_id: string;
  api_key_id: string | null;
  actor_api_key_id: string | null;
  chat_id: string;
  workspace_id: string;
  seq: number;
  turn_id: string | null;
  type: string;
  ts: string;
  agent: Record<string, unknown>;
  data: Record<string, unknown>;
};

export type MockUser = {
  id: string;
  name: string;
  email: string;
  email_verified: boolean;
  email_verified_at: string | null;
  is_super_admin: boolean;
};

export const demoUser: MockUser = {
  id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  name: 'Ada Lovelace',
  email: 'ada@example.com',
  email_verified: true,
  email_verified_at: '2026-03-04T10:15:00.000000Z',
  is_super_admin: false,
};

export const unverifiedUser: MockUser = {
  ...demoUser,
  id: 'usr_01j6abcdefghjkmnpqrstvwxyz',
  name: 'Grace Hopper',
  email: 'grace@example.com',
  email_verified: false,
  email_verified_at: null,
  is_super_admin: true,
};

export type LoggedRequest = {
  method: string;
  url: string;
  headers: Record<string, string>;
  body: unknown;
};

export type EndpointStub = {
  status: number;
  body?: unknown;
  delayMs?: number;
};

export type ManagementMockOptions = {
  requests?: LoggedRequest[];
  companies?: MockCompany[];
  projects?: MockProject[];
  apiKeys?: MockApiKey[];
  failCompanies?: number;
  failProjects?: number;
  createProject?: EndpointStub | ((args: { companyId: string; body: unknown }) => EndpointStub);
  createApiKey?: EndpointStub | ((args: { body: unknown }) => EndpointStub);
  revokeApiKey?: EndpointStub;
};

export type AuthMockOptions = {
  requests: LoggedRequest[];
  csrfTokens?: string[];
  login?: EndpointStub;
  me?: EndpointStub;
  logout?: EndpointStub;
  user?: MockUser;
  session?: 'authed' | 'anonymous';
  management?: ManagementMockOptions;
};

export function userBody(user: MockUser): unknown {
  return { data: user };
}

export const demoCompany: MockCompany = {
  id: 'cmp_01j5abcdefghjkmnpqrstvwxyz',
  name: 'Azienda Alpha',
  created_by_user_id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  role: 'admin',
  created_at: '2026-01-10T09:00:00.000000Z',
  updated_at: '2026-02-11T09:00:00.000000Z',
};

export const demoProject: MockProject = {
  id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  company_id: demoCompany.id,
  name: 'Progetto Demo',
  description: 'Progetto di collaudo per la console di gestione.',
  created_at: '2026-01-12T09:00:00.000000Z',
  updated_at: '2026-02-12T09:00:00.000000Z',
};

function pageEnvelope(items: unknown[]): unknown {
  return {
    data: items,
    meta: { current_page: 1, last_page: 1, per_page: 100, total: items.length },
  };
}

function reportEnvelope(items: unknown[]): unknown {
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

export function utcToday(): string {
  return new Date().toISOString().slice(0, 10);
}

export const demoAgent: MockAgent = {
  id: 'agt_01j5demoagent00000000000a',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'ricerca-mercato',
  description: 'Agente di collaudo della console.',
  system_prompt: 'Prompt di collaudo.',
  model: 'openai/gpt-5',
  mode: 'primary',
  tools_enabled: [],
  external_tools_enabled: [],
  permissions: {},
  can_write_knowledge: false,
  can_write_skills: false,
  config: {},
  created_at: '2026-03-01T09:00:00.000000Z',
  updated_at: '2026-03-01T09:00:00.000000Z',
};

export const demoAgentSecond: MockAgent = {
  ...demoAgent,
  id: 'agt_01j5demoagent00000000000b',
  name: 'bozze-testo',
  description: null,
  model: null,
  mode: 'subagent',
};

export const demoTeam: MockTeam = {
  id: 'team_01j5demoteam00000000000a',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'team-ricerca',
  description: null,
  orchestrator_id: demoAgent.id,
  members: [],
  created_at: '2026-03-05T09:00:00.000000Z',
  updated_at: '2026-03-06T09:00:00.000000Z',
};

export const demoWorkspace: MockWorkspace = {
  id: 'wsp_01j5demoworkspace00000a',
  name: 'workspace-demo',
  metadata: {},
  created_at: '2026-03-07T09:00:00.000000Z',
  updated_at: '2026-03-07T09:00:00.000000Z',
};

export const syntheticE2eToken = 'envai_sk_synthetic-e2e-token-not-real';

export const demoApiKey: MockApiKey = {
  id: 'key_01j5demoapikey00000000a',
  project_id: demoProject.id,
  created_by_user_id: demoUser.id,
  name: 'chiave-demo',
  scopes: ['completions:write'],
  expires_at: null,
  revoked_at: null,
  created_at: '2026-10-01T09:00:00.000000Z',
};

export function createdApiKeyPayload(
  projectId: string,
  body: unknown,
): MockApiKey & { token: string } {
  const input = typeof body === 'object' && body !== null ? (body as Record<string, unknown>) : {};
  return {
    id: 'key_01j5demoapikey00000000new',
    project_id: projectId,
    created_by_user_id: demoUser.id,
    name: typeof input.name === 'string' ? input.name : '',
    scopes: ['completions:write'],
    expires_at:
      input.expires_at === 'never'
        ? null
        : input.expires_at === '1h'
          ? new Date(Date.now() + 3_600_000).toISOString()
          : '2099-01-01T00:00:00.000000Z',
    revoked_at: null,
    created_at: '2026-10-23T08:00:00.000000Z',
    token: syntheticE2eToken,
  };
}

function apiKeyMetadata(created: MockApiKey & { token: string }): MockApiKey {
  return {
    id: created.id,
    project_id: created.project_id,
    created_by_user_id: created.created_by_user_id,
    name: created.name,
    scopes: created.scopes,
    expires_at: created.expires_at,
    revoked_at: created.revoked_at,
    created_at: created.created_at,
  };
}

export function demoUsageDay(overrides: Partial<MockUsageDay> = {}): MockUsageDay {
  return {
    date: utcToday(),
    customer_cost: { currency: 'EUR', amount: '1.15' },
    totals: [{ currency: 'USD', amount: '1.250000000000' }],
    invocation_count: 3,
    unknown_invocations: 1,
    not_submitted_invocations: 1,
    completion_count: 2,
    by_api_key: [],
    media: {
      totals: [{ currency: 'USD', amount: '2.500000000000' }],
      priced_observations: 2,
      unknown_observations: 1,
      unknown_currency_observations: 0,
      by_api_key: [],
    },
    by_project: null,
    ...overrides,
  };
}

export function demoLogEntry(overrides: Partial<MockLogEntry> = {}): MockLogEntry {
  return {
    id: 'evt_01j5demoevent0000000000a',
    project_id: demoProject.id,
    api_key_id: 'key_01j5demokey0000000000a',
    actor_api_key_id: null,
    chat_id: 'cht_01j5demochat000000000a',
    workspace_id: demoWorkspace.id,
    seq: 1,
    turn_id: 'cmpl_01j5demoturn000000000a',
    type: 'turn.completed',
    ts: '2026-03-08T10:15:00Z',
    agent: { id: demoAgent.id, role: 'primary' },
    data: { status: 'completed' },
    ...overrides,
  };
}

function parseBody(raw: string | null): unknown {
  if (raw === null) {
    return null;
  }
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

export function createdProjectPayload(companyId: string, body: unknown): MockProject {
  const input = typeof body === 'object' && body !== null ? (body as Record<string, unknown>) : {};
  return {
    id: 'prj_01j5demoproject00000000new',
    company_id: companyId,
    name: typeof input.name === 'string' ? input.name : '',
    description: typeof input.description === 'string' ? input.description : null,
    created_at: '2026-10-23T08:00:00.000000Z',
    updated_at: '2026-10-23T08:00:00.000000Z',
  };
}

function companyIdFromProjectUrl(url: string): string {
  const match = /\/api\/v1\/companies\/([^/]+)\/projects/.exec(url);
  return decodeURIComponent(match?.[1] ?? '');
}

function logRequest(
  request: {
    method: () => string;
    url: () => string;
    headers: () => Record<string, string>;
    postData: () => string | null;
  },
  requests: LoggedRequest[],
) {
  requests.push({
    method: request.method(),
    url: request.url(),
    headers: request.headers(),
    body: parseBody(request.postData()),
  });
}

export async function fulfill(route: Route, stub: EndpointStub) {
  if (stub.delayMs !== undefined) {
    await new Promise((resolve) => setTimeout(resolve, stub.delayMs));
  }
  await route.fulfill({
    status: stub.status,
    contentType: 'application/json',
    body: stub.status === 204 ? '' : JSON.stringify(stub.body ?? null),
  });
}

export async function mockManagementApi(
  page: Page,
  options: ManagementMockOptions = {},
): Promise<void> {
  const companies = options.companies ?? [demoCompany];
  const servedProjects = [...(options.projects ?? [demoProject])];
  const servedApiKeys = [...(options.apiKeys ?? [])];
  const requests = options.requests;

  await page.route(/\/api\/v1\/api-keys(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    const projectId = route.request().headers()['x-envai-project-id'] ?? '';
    if (route.request().method() === 'POST') {
      const body = parseBody(route.request().postData());
      const stub =
        typeof options.createApiKey === 'function'
          ? options.createApiKey({ body })
          : (options.createApiKey ?? {
              status: 201,
              body: { data: createdApiKeyPayload(projectId, body) },
            });
      if (stub.status >= 200 && stub.status < 400) {
        servedApiKeys.push(apiKeyMetadata(createdApiKeyPayload(projectId, body)));
      }
      await fulfill(route, stub);
      return;
    }
    await fulfill(route, {
      status: 200,
      body: {
        data: servedApiKeys.filter((key) => key.project_id === projectId),
      },
    });
  });

  await page.route(/\/api\/v1\/api-keys\/[^/]+$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    const stub = options.revokeApiKey ?? { status: 204 };
    await fulfill(route, stub);
    if (stub.status >= 200 && stub.status < 300) {
      const keyId = decodeURIComponent(
        /\/api\/v1\/api-keys\/([^/]+)$/.exec(route.request().url())?.[1] ?? '',
      );
      const key = servedApiKeys.find((candidate) => candidate.id === keyId);
      if (key !== undefined) {
        key.revoked_at = '2026-10-23T10:00:00.000000Z';
      }
    }
  });

  await page.route(/\/api\/v1\/companies(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    if (options.failCompanies !== undefined) {
      await fulfill(route, {
        status: options.failCompanies,
        body: { error: { type: 'server_error', message: 'down' } },
      });
      return;
    }
    await fulfill(route, { status: 200, body: pageEnvelope(companies) });
  });

  await page.route(/\/api\/v1\/companies\/[^/]+\/projects(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    if (route.request().method() === 'POST') {
      const companyId = companyIdFromProjectUrl(route.request().url());
      const body = parseBody(route.request().postData());
      const stub =
        typeof options.createProject === 'function'
          ? options.createProject({ companyId, body })
          : (options.createProject ?? {
              status: 201,
              body: { data: createdProjectPayload(companyId, body) },
            });
      if (stub.status >= 200 && stub.status < 400 && options.createProject === undefined) {
        servedProjects.push(createdProjectPayload(companyId, body));
      }
      await fulfill(route, stub);
      return;
    }
    if (options.failProjects !== undefined) {
      await fulfill(route, {
        status: options.failProjects,
        body: { error: { type: 'server_error', message: 'down' } },
      });
      return;
    }
    await fulfill(route, { status: 200, body: pageEnvelope(servedProjects) });
  });

  await page.route('**/api/v1/auth/email/verification-notification', async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    await fulfill(route, {
      status: 202,
      body: { data: { message: 'A verification link has been sent.' } },
    });
  });

  await page.route(/\/api\/v1\/agents(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    await fulfill(route, { status: 200, body: { data: [demoAgent, demoAgentSecond] } });
  });

  await page.route(/\/api\/v1\/teams(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    await fulfill(route, { status: 200, body: { data: [demoTeam] } });
  });

  await page.route(/\/api\/v1\/workspaces(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    await fulfill(route, { status: 200, body: { data: [demoWorkspace] } });
  });

  await page.route(/\/api\/v1\/projects\/[^/]+\/usage(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    await fulfill(route, { status: 200, body: reportEnvelope([demoUsageDay()]) });
  });

  await page.route(/\/api\/v1\/projects\/[^/]+\/recent-calls(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    await fulfill(route, {
      status: 200,
      body: {
        data: [
          {
            id: 'ainv_demo',
            started_at: '2026-03-08T10:15:00Z',
            model: 'mistralai/mistral-5-flash',
            provider: 'openrouter',
            input_tokens: 1200,
            output_tokens: 42,
            cost: { amount: '0.000768150000', currency: 'USD' },
            customer_cost: { amount: '0.0007', currency: 'EUR' },
          },
        ],
      },
    });
  });

  await page.route(/\/api\/v1\/projects\/[^/]+\/logs(\?.*)?$/, async (route) => {
    if (requests !== undefined) {
      logRequest(route.request(), requests);
    }
    const params = new URL(route.request().url()).searchParams;
    if (params.get('view') === 'filters') {
      await fulfill(route, {
        status: 200,
        body: { data: { types: ['turn.completed', 'turn.control'] } },
      });
      return;
    }
    await fulfill(route, {
      status: 200,
      body: reportEnvelope([
        demoLogEntry(),
        demoLogEntry({ id: 'evt_01j5demoevent0000000000b', type: 'turn.control', agent: {} }),
      ]),
    });
  });
}

export async function mockAuthApi(page: Page, options: AuthMockOptions): Promise<void> {
  await mockManagementApi(page, { requests: options.requests, ...(options.management ?? {}) });
  const csrfQueue = (options.csrfTokens ?? ['csrf-e2e-1']).slice();
  const user = options.user ?? demoUser;
  const loginStub = options.login ?? { status: 200, body: userBody(user) };
  const logoutStub = options.logout ?? { status: 204 };
  const staticMeStub = options.me;
  let sessionActive = options.session !== 'anonymous';

  await page.route('**/api/v1/auth/csrf', async (route) => {
    logRequest(route.request(), options.requests);
    const token = csrfQueue.length > 1 ? csrfQueue.shift() : csrfQueue[0];
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: { csrf_token: token ?? 'csrf-e2e-1' } }),
    });
  });

  await page.route('**/api/v1/auth/login', async (route) => {
    logRequest(route.request(), options.requests);
    await fulfill(route, loginStub);
    if (loginStub.status >= 200 && loginStub.status < 300) {
      sessionActive = true;
    }
  });

  await page.route('**/api/v1/auth/me', async (route) => {
    logRequest(route.request(), options.requests);
    if (staticMeStub !== undefined) {
      await fulfill(route, staticMeStub);
      return;
    }
    if (sessionActive) {
      await fulfill(route, { status: 200, body: userBody(user) });
      return;
    }
    await fulfill(route, {
      status: 401,
      body: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
    });
  });

  await page.route('**/api/v1/auth/session', async (route) => {
    logRequest(route.request(), options.requests);
    await fulfill(route, logoutStub);
    if (logoutStub.status < 500) {
      sessionActive = false;
    }
  });
}

export function requestsToUrl(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requests.filter((request) => request.url.includes(fragment));
}

export const requestsTo = requestsToUrl;

export function appAlert(page: Page) {
  return page.locator('[role="alert"]:not([id="__next-route-announcer__"])');
}
