import type { Page, Route } from '@playwright/test';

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

export type AuthMockOptions = {
  requests: LoggedRequest[];
  csrfTokens?: string[];
  login?: EndpointStub;
  me?: EndpointStub;
  logout?: EndpointStub;
  user?: MockUser;
  session?: 'authed' | 'anonymous';
};

export function userBody(user: MockUser): unknown {
  return { data: user };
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

export async function mockAuthApi(page: Page, options: AuthMockOptions): Promise<void> {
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

export function requestsTo(requests: LoggedRequest[], fragment: string): LoggedRequest[] {
  return requests.filter((request) => request.url.includes(fragment));
}

export function appAlert(page: Page) {
  return page.locator('[role="alert"]:not([id="__next-route-announcer__"])');
}
