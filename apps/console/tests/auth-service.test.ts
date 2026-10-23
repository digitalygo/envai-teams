import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  fetchCsrfToken,
  fetchMe,
  login,
  logoutSession,
  sendEmailVerificationNotification,
} from '@/lib/auth/service';
import { testUser } from './helpers';
import { createMockApi, headerValue, type MockRoute, type RecordedRequest } from './mock-api';

const originalAdapter = apiClient.defaults.adapter;

const csrfEnvelope = (token: string) => ({ data: { csrf_token: token } });
const userEnvelope = (user: typeof testUser) => ({ data: user });

type Scenario = {
  requests: RecordedRequest[];
};

function useRoutes(routes: MockRoute[]): Scenario {
  const { adapter, requests } = createMockApi(routes);
  apiClient.defaults.adapter = adapter;
  return { requests };
}

function assertCommonHeaders(request: RecordedRequest) {
  expect(headerValue(request.headers, 'accept')).toBe('application/json');
  expect(headerValue(request.headers, 'cache-control')).toBe('no-store');
  expect(headerValue(request.headers, 'authorization')).toBeUndefined();
}

beforeEach(() => {
  window.localStorage.clear();
  window.sessionStorage.clear();
});

afterEach(() => {
  apiClient.defaults.adapter = originalAdapter;
});

describe('api client configuration', () => {
  it('uses same-origin api paths with cookie credentials and no bearer support', () => {
    expect(apiClient.defaults.baseURL).toBe('/api/v1');
    expect(apiClient.defaults.withCredentials).toBe(true);
  });
});

describe('fetchMe', () => {
  it('returns the parsed user and sends json, no-store and credential headers', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/me', status: 200, data: userEnvelope(testUser) },
    ]);

    await expect(fetchMe()).resolves.toEqual(testUser);
    expect(requests).toHaveLength(1);
    expect(requests[0]?.method).toBe('get');
    expect(requests[0]?.url).toBe('/auth/me');
    assertCommonHeaders(requests[0] as RecordedRequest);
  });

  it('maps an expired session to an unauthenticated error', async () => {
    useRoutes([
      {
        method: 'get',
        url: '/auth/me',
        status: 401,
        data: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
      },
    ]);

    await expect(fetchMe()).rejects.toMatchObject({ kind: 'unauthenticated', status: 401 });
  });

  it('rejects payloads that do not match the auth contract', async () => {
    useRoutes([{ method: 'get', url: '/auth/me', status: 200, data: { data: { id: 'usr_1' } } }]);

    await expect(fetchMe()).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps request cancellation to a network error', async () => {
    useRoutes([{ method: 'get', url: '/auth/me', status: 200, data: userEnvelope(testUser) }]);
    const controller = new AbortController();
    controller.abort();

    await expect(fetchMe(controller.signal)).rejects.toMatchObject({ kind: 'network' });
  });
});

describe('login', () => {
  it('fetches a fresh csrf token and posts trimmed credentials', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      { method: 'post', url: '/auth/login', status: 200, data: userEnvelope(testUser) },
    ]);

    await expect(
      login({ email: '  ada@example.com  ', password: 'secret-value' }),
    ).resolves.toEqual(testUser);

    expect(requests.map((request) => request.url)).toEqual(['/auth/csrf', '/auth/login']);
    assertCommonHeaders(requests[0] as RecordedRequest);
    assertCommonHeaders(requests[1] as RecordedRequest);
    expect(headerValue(requests[1]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-1');
    expect(requests[1]?.data).toEqual({ email: 'ada@example.com', password: 'secret-value' });
  });

  it('fetches a new csrf token for every login attempt', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      { method: 'post', url: '/auth/login', status: 200, data: userEnvelope(testUser) },
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-2') },
      { method: 'post', url: '/auth/login', status: 200, data: userEnvelope(testUser) },
    ]);

    await login({ email: 'ada@example.com', password: 'secret-value' });
    await login({ email: 'ada@example.com', password: 'secret-value' });

    expect(headerValue(requests[1]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-1');
    expect(headerValue(requests[3]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-2');
  });

  it('never persists the csrf token', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      { method: 'post', url: '/auth/login', status: 200, data: userEnvelope(testUser) },
    ]);

    await login({ email: 'ada@example.com', password: 'secret-value' });

    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
  });

  it('rejects invalid credentials payloads without touching the network', async () => {
    const { requests } = useRoutes([]);

    await expect(login({ email: '', password: '' })).rejects.toMatchObject({ kind: 'validation' });
    expect(requests).toHaveLength(0);
  });

  it('maps rejected credentials to an unauthenticated error', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      {
        method: 'post',
        url: '/auth/login',
        status: 401,
        data: { error: { type: 'unauthenticated', message: 'These credentials do not match.' } },
      },
    ]);

    await expect(login({ email: 'ada@example.com', password: 'wrong' })).rejects.toMatchObject({
      kind: 'unauthenticated',
    });
  });

  it('maps a csrf failure to a csrf error', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      {
        method: 'post',
        url: '/auth/login',
        status: 419,
        data: { error: { type: 'csrf_token_mismatch', message: 'CSRF token mismatch.' } },
      },
    ]);

    await expect(login({ email: 'ada@example.com', password: 'secret' })).rejects.toMatchObject({
      kind: 'csrf',
    });
  });

  it('maps throttling to a rate limit error', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      {
        method: 'post',
        url: '/auth/login',
        status: 429,
        data: { error: { type: 'too_many_requests' } },
      },
    ]);

    await expect(login({ email: 'ada@example.com', password: 'secret' })).rejects.toMatchObject({
      kind: 'rateLimit',
    });
  });

  it('maps malformed csrf and login payloads to server errors', async () => {
    useRoutes([{ method: 'get', url: '/auth/csrf', status: 200, data: { data: {} } }]);
    await expect(login({ email: 'ada@example.com', password: 'secret' })).rejects.toMatchObject({
      kind: 'server',
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      { method: 'post', url: '/auth/login', status: 200, data: { data: { name: 'Ada' } } },
    ]);
    await expect(login({ email: 'ada@example.com', password: 'secret' })).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('keeps the password out of normalized errors', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-1') },
      {
        method: 'post',
        url: '/auth/login',
        status: 500,
        data: { error: { type: 'server_error' } },
      },
    ]);

    const error = await login({ email: 'ada@example.com', password: 'secret-value' }).catch(
      (caught: unknown) => caught,
    );
    expect(JSON.stringify(error)).not.toContain('secret-value');
  });
});

describe('logoutSession', () => {
  it('fetches a fresh csrf token and closes the session', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-9') },
      { method: 'delete', url: '/auth/session', status: 204 },
    ]);

    await expect(logoutSession()).resolves.toBe('closed');
    expect(requests.map((request) => request.url)).toEqual(['/auth/csrf', '/auth/session']);
    expect(headerValue(requests[1]?.headers ?? {}, 'x-csrf-token')).toBe('csrf-9');
    assertCommonHeaders(requests[1] as RecordedRequest);
  });

  it('treats an already expired session as handled', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-9') },
      {
        method: 'delete',
        url: '/auth/session',
        status: 401,
        data: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
      },
    ]);

    await expect(logoutSession()).resolves.toBe('already-expired');
  });

  it('surfaces every other failure instead of claiming success', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-9') },
      {
        method: 'delete',
        url: '/auth/session',
        status: 500,
        data: { error: { type: 'server_error' } },
      },
    ]);

    await expect(logoutSession()).rejects.toMatchObject({ kind: 'server' });
  });
});

describe('fetchCsrfToken', () => {
  it('exposes the shared csrf helper used by every mutation', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-shared') },
    ]);

    await expect(fetchCsrfToken()).resolves.toBe('csrf-shared');
    expect(requests).toHaveLength(1);
  });
});

describe('sendEmailVerificationNotification', () => {
  it('posts with a fresh csrf token and accepts the 202 response', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-verify') },
      {
        method: 'post',
        url: '/auth/email/verification-notification',
        status: 202,
        data: { data: { message: 'A verification link has been sent.' } },
      },
    ]);

    await expect(sendEmailVerificationNotification()).resolves.toBeUndefined();
    expect(requests).toHaveLength(2);
    expect(requests[1]?.method).toBe('post');
    expect(headerValue((requests[1] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-verify',
    );
    assertCommonHeaders(requests[1] as RecordedRequest);
  });

  it('maps throttled verification requests to a rate limit error', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-verify') },
      {
        method: 'post',
        url: '/auth/email/verification-notification',
        status: 429,
        data: { error: { type: 'too_many_requests' } },
      },
    ]);

    await expect(sendEmailVerificationNotification()).rejects.toMatchObject({
      kind: 'rateLimit',
      status: 429,
    });
  });

  it('maps an unauthenticated verification request without leaking the token', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-verify') },
      {
        method: 'post',
        url: '/auth/email/verification-notification',
        status: 401,
        data: { error: { type: 'unauthenticated' } },
      },
    ]);

    const failure = await sendEmailVerificationNotification().catch((error: unknown) => error);
    expect(failure).toMatchObject({ kind: 'unauthenticated', status: 401 });
    expect(JSON.stringify(failure)).not.toContain('csrf-verify');
  });
});
