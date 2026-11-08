import type { Page, Route } from '@playwright/test';
import {
  demoUser,
  mockManagementApi,
  userBody,
  type EndpointStub,
  type LoggedRequest,
  type ManagementMockOptions,
  type MockUser,
} from './support';

export type AuthOnboardingOptions = {
  requests: LoggedRequest[];
  csrfTokens?: string[];
  user?: MockUser;
  session?: 'authed' | 'anonymous';
  login?: EndpointStub;
  register?: EndpointStub;
  registerFromInvitation?: EndpointStub;
  resolveInvitation?: EndpointStub;
  acceptInvitation?: EndpointStub;
  management?: ManagementMockOptions;
};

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

function logRequest(request: ReturnType<Route['request']>, requests: LoggedRequest[]) {
  requests.push({
    method: request.method(),
    url: request.url(),
    headers: request.headers(),
    body: parseBody(request.postData()),
  });
}

async function fulfill(route: Route, stub: EndpointStub) {
  if (stub.delayMs !== undefined) {
    await new Promise((resolve) => setTimeout(resolve, stub.delayMs));
  }
  await route.fulfill({
    status: stub.status,
    contentType: 'application/json',
    body: stub.status === 204 ? '' : JSON.stringify(stub.body ?? null),
  });
}

export async function mockAuthOnboardingApi(
  page: Page,
  options: AuthOnboardingOptions,
): Promise<void> {
  await mockManagementApi(page, { requests: options.requests, ...(options.management ?? {}) });
  const csrfQueue = (options.csrfTokens ?? ['csrf-e2e-1']).slice();
  const user = options.user ?? demoUser;
  const loginStub = options.login ?? { status: 200, body: userBody(user) };
  const registerStub = options.register ?? { status: 201, body: userBody(user) };
  const inviteRegisterStub = options.registerFromInvitation ?? {
    status: 201,
    body: userBody(user),
  };
  const resolveStub = options.resolveInvitation ?? {
    status: 200,
    body: { data: { email: 'ada@example.com', account_exists: false } },
  };
  const acceptStub = options.acceptInvitation ?? { status: 200, body: userBody(user) };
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

  await page.route('**/api/v1/auth/register', async (route) => {
    logRequest(route.request(), options.requests);
    await fulfill(route, registerStub);
  });

  await page.route('**/api/v1/auth/register-from-invitation', async (route) => {
    logRequest(route.request(), options.requests);
    await fulfill(route, inviteRegisterStub);
  });

  await page.route('**/api/v1/invitations/resolve', async (route) => {
    logRequest(route.request(), options.requests);
    await fulfill(route, resolveStub);
  });

  await page.route('**/api/v1/invitations/accept', async (route) => {
    logRequest(route.request(), options.requests);
    await fulfill(route, acceptStub);
    if (acceptStub.status >= 200 && acceptStub.status < 300) {
      sessionActive = true;
    }
  });

  await page.route('**/api/v1/auth/me', async (route) => {
    logRequest(route.request(), options.requests);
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
    await fulfill(route, { status: 204 });
    sessionActive = false;
  });
}
