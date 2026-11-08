import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { apiClient } from '@/lib/api/client';
import {
  acceptInvitation,
  fetchCsrfToken,
  fetchMe,
  login,
  logoutSession,
  registerAccount,
  registerFromInvitation,
  resolveInvitation,
  sendEmailVerificationNotification,
  verifyEmailFromSignedUrl,
} from '@/lib/auth/service';
import { testUser } from './helpers';
import { createMockApi, headerValue, type MockRoute, type RecordedRequest } from './mock-api';
import {
  signedVerificationUrl,
  unsignedVerificationUrl,
  verificationSignatureFor,
} from './email-verification-fixtures';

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

const validPublicRegistration = {
  name: 'Ada Lovelace',
  email: 'ada@example.com',
  company_name: 'Azienda Alpha',
  password: 'secret-value',
  password_confirmation: 'secret-value',
};

describe('verifyEmailFromSignedUrl', () => {
  const verificationOrigin = 'http://localhost:3000';
  const signature = verificationSignatureFor(unsignedVerificationUrl(verificationOrigin));
  const signedUrl = signedVerificationUrl(verificationOrigin);

  it('gets the exact signed url bytes and resolves on the minimal envelope', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: signedUrl, status: 200, data: { data: { email_verified: true } } },
    ]);

    await expect(verifyEmailFromSignedUrl(signedUrl)).resolves.toBeUndefined();
    expect(requests).toHaveLength(1);
    expect(requests[0]?.method).toBe('get');
    expect(requests[0]?.url).toBe(signedUrl);
    assertCommonHeaders(requests[0] as RecordedRequest);
  });

  it('rejects wrong statuses and malformed verification payloads as server errors', async () => {
    useRoutes([
      { method: 'get', url: signedUrl, status: 201, data: { data: { email_verified: true } } },
    ]);
    await expect(verifyEmailFromSignedUrl(signedUrl)).rejects.toMatchObject({ kind: 'server' });

    useRoutes([
      { method: 'get', url: signedUrl, status: 200, data: { data: { email_verified: false } } },
    ]);
    await expect(verifyEmailFromSignedUrl(signedUrl)).rejects.toMatchObject({ kind: 'server' });

    useRoutes([{ method: 'get', url: signedUrl, status: 200, data: { data: {} } }]);
    await expect(verifyEmailFromSignedUrl(signedUrl)).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps rejected links to forbidden and failures to server errors without leaking the signature', async () => {
    useRoutes([
      {
        method: 'get',
        url: signedUrl,
        status: 403,
        data: { error: { type: 'invalid_signature' } },
      },
    ]);

    const forbidden = await verifyEmailFromSignedUrl(signedUrl).catch((error: unknown) => error);
    expect(forbidden).toMatchObject({ kind: 'forbidden', status: 403 });
    expect(JSON.stringify(forbidden)).not.toContain(signature);

    useRoutes([
      { method: 'get', url: signedUrl, status: 500, data: { error: { type: 'server_error' } } },
    ]);
    await expect(verifyEmailFromSignedUrl(signedUrl)).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps unreachable verification endpoints to network errors', async () => {
    useRoutes([]);

    await expect(verifyEmailFromSignedUrl(signedUrl)).rejects.toMatchObject({ kind: 'network' });
  });
});

describe('registerAccount', () => {
  it('fetches a fresh csrf token and posts the registration payload', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-register') },
      { method: 'post', url: '/auth/register', status: 201, data: userEnvelope(testUser) },
    ]);

    await expect(registerAccount(validPublicRegistration)).resolves.toEqual(testUser);

    expect(requests.map((request) => request.url)).toEqual(['/auth/csrf', '/auth/register']);
    assertCommonHeaders(requests[0] as RecordedRequest);
    assertCommonHeaders(requests[1] as RecordedRequest);
    expect(headerValue((requests[1] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-register',
    );
    expect(requests[1]?.data).toEqual(validPublicRegistration);
  });

  it('rejects invalid payloads without touching the network', async () => {
    const { requests } = useRoutes([]);

    await expect(
      registerAccount({ ...validPublicRegistration, name: '   ' }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      registerAccount({ ...validPublicRegistration, name: 'x'.repeat(256) }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      registerAccount({ ...validPublicRegistration, email: 'not-an-email' }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      registerAccount({
        ...validPublicRegistration,
        password: 'short',
        password_confirmation: 'short',
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      registerAccount({ ...validPublicRegistration, password_confirmation: 'different' }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(requests).toHaveLength(0);
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
  });

  it('maps a duplicate email to field validation errors', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-register') },
      {
        method: 'post',
        url: '/auth/register',
        status: 422,
        data: {
          error: {
            type: 'validation_failed',
            details: { email: ['The email has already been taken.'] },
          },
        },
      },
    ]);

    await expect(registerAccount(validPublicRegistration)).rejects.toMatchObject({
      kind: 'validation',
      fields: { email: ['The email has already been taken.'] },
    });
  });

  it('maps throttling to a rate limit error and malformed payloads to server errors', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-register') },
      {
        method: 'post',
        url: '/auth/register',
        status: 429,
        data: { error: { type: 'too_many_requests' } },
      },
    ]);
    await expect(registerAccount(validPublicRegistration)).rejects.toMatchObject({
      kind: 'rateLimit',
      status: 429,
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-register') },
      { method: 'post', url: '/auth/register', status: 201, data: { data: { name: 'Ada' } } },
    ]);
    await expect(registerAccount(validPublicRegistration)).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('rejects fulfillment on a wrong status code', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-register') },
      { method: 'post', url: '/auth/register', status: 200, data: userEnvelope(testUser) },
    ]);

    await expect(registerAccount(validPublicRegistration)).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('keeps passwords out of normalized errors', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-register') },
      {
        method: 'post',
        url: '/auth/register',
        status: 500,
        data: { error: { type: 'server_error' } },
      },
    ]);

    const error = await registerAccount(validPublicRegistration).catch((caught: unknown) => caught);
    expect(JSON.stringify(error)).not.toContain('secret-value');
  });
});

describe('registerFromInvitation', () => {
  const validInvitationRegistration = {
    token: 'invite-token-value',
    name: 'Ada Lovelace',
    email: 'ada@example.com',
    password: 'secret-value',
    password_confirmation: 'secret-value',
  };

  it('posts the token and the profile with a fresh csrf token', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-invite') },
      {
        method: 'post',
        url: '/auth/register-from-invitation',
        status: 201,
        data: userEnvelope(testUser),
      },
    ]);

    await expect(registerFromInvitation(validInvitationRegistration)).resolves.toEqual(testUser);

    expect(requests.map((request) => request.url)).toEqual([
      '/auth/csrf',
      '/auth/register-from-invitation',
    ]);
    assertCommonHeaders(requests[1] as RecordedRequest);
    expect(headerValue((requests[1] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-invite',
    );
    expect(requests[1]?.data).toEqual(validInvitationRegistration);
  });

  it('maps an existing account to a conflict error', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-invite') },
      {
        method: 'post',
        url: '/auth/register-from-invitation',
        status: 409,
        data: { error: { type: 'conflict', message: 'Account exists.' } },
      },
    ]);

    await expect(registerFromInvitation(validInvitationRegistration)).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
    });
  });

  it('keeps wrong email and invalid token failures apart as field errors', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-invite') },
      {
        method: 'post',
        url: '/auth/register-from-invitation',
        status: 422,
        data: {
          error: {
            type: 'validation_failed',
            details: { email: ['The email address does not match the invitation.'] },
          },
        },
      },
    ]);
    await expect(registerFromInvitation(validInvitationRegistration)).rejects.toMatchObject({
      kind: 'validation',
      fields: { email: ['The email address does not match the invitation.'] },
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-invite') },
      {
        method: 'post',
        url: '/auth/register-from-invitation',
        status: 422,
        data: {
          error: {
            type: 'validation_failed',
            details: { token: ['The invitation is invalid or has expired.'] },
          },
        },
      },
    ]);
    await expect(registerFromInvitation(validInvitationRegistration)).rejects.toMatchObject({
      kind: 'validation',
      fields: { token: ['The invitation is invalid or has expired.'] },
    });
  });

  it('rejects invalid payloads and missing tokens without touching the network', async () => {
    const { requests } = useRoutes([]);

    await expect(
      registerFromInvitation({ ...validInvitationRegistration, token: '' }),
    ).rejects.toMatchObject({ kind: 'validation' });
    await expect(
      registerFromInvitation({
        ...validInvitationRegistration,
        password: 'short',
        password_confirmation: 'short',
      }),
    ).rejects.toMatchObject({ kind: 'validation' });
    expect(requests).toHaveLength(0);
  });

  it('rejects fulfillment on a wrong status code', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-invite') },
      {
        method: 'post',
        url: '/auth/register-from-invitation',
        status: 200,
        data: userEnvelope(testUser),
      },
    ]);

    await expect(registerFromInvitation(validInvitationRegistration)).rejects.toMatchObject({
      kind: 'server',
    });
  });

  it('never leaks the token through errors or storage', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-invite') },
      {
        method: 'post',
        url: '/auth/register-from-invitation',
        status: 500,
        data: { error: { type: 'server_error' } },
      },
    ]);

    const error = await registerFromInvitation(validInvitationRegistration).catch(
      (caught: unknown) => caught,
    );
    expect(JSON.stringify(error)).not.toContain('invite-token-value');
    expect(JSON.stringify(error)).not.toContain('secret-value');
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
  });
});

describe('acceptInvitation', () => {
  it('posts the token with a fresh csrf token and parses the user envelope', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept') },
      { method: 'post', url: '/invitations/accept', status: 200, data: userEnvelope(testUser) },
    ]);

    await expect(acceptInvitation('invite-token-value')).resolves.toEqual(testUser);

    expect(requests.map((request) => request.url)).toEqual(['/auth/csrf', '/invitations/accept']);
    assertCommonHeaders(requests[1] as RecordedRequest);
    expect(headerValue((requests[1] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-accept',
    );
    expect(requests[1]?.data).toEqual({ token: 'invite-token-value' });
  });

  it('rejects empty or oversized tokens without touching the network', async () => {
    const { requests } = useRoutes([]);

    await expect(acceptInvitation('')).rejects.toMatchObject({ kind: 'validation' });
    await expect(acceptInvitation('x'.repeat(256))).rejects.toMatchObject({ kind: 'validation' });
    expect(requests).toHaveLength(0);
  });

  it('fetches a new csrf token for every acceptance attempt', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept-1') },
      { method: 'post', url: '/invitations/accept', status: 200, data: userEnvelope(testUser) },
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept-2') },
      { method: 'post', url: '/invitations/accept', status: 200, data: userEnvelope(testUser) },
    ]);

    await acceptInvitation('invite-token-value');
    await acceptInvitation('invite-token-value');

    expect(headerValue((requests[1] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-accept-1',
    );
    expect(headerValue((requests[3] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-accept-2',
    );
  });

  it('maps invalid or expired invitations to validation errors without echoing the token', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept') },
      {
        method: 'post',
        url: '/invitations/accept',
        status: 422,
        data: {
          error: {
            type: 'validation_failed',
            details: { token: ['The invitation is invalid or has expired.'] },
          },
        },
      },
    ]);

    const error = await acceptInvitation('invite-token-value').catch((caught: unknown) => caught);
    expect(error).toMatchObject({
      kind: 'validation',
      fields: { token: ['The invitation is invalid or has expired.'] },
    });
    expect(JSON.stringify(error)).not.toContain('invite-token-value');
  });

  it('rejects fulfillment on a wrong status code or a malformed envelope', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept') },
      { method: 'post', url: '/invitations/accept', status: 201, data: userEnvelope(testUser) },
    ]);
    await expect(acceptInvitation('invite-token-value')).rejects.toMatchObject({ kind: 'server' });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept') },
      { method: 'post', url: '/invitations/accept', status: 200, data: { data: { name: 'Ada' } } },
    ]);
    await expect(acceptInvitation('invite-token-value')).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps already accepted invitations to conflicts and expired sessions to unauthenticated', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept') },
      {
        method: 'post',
        url: '/invitations/accept',
        status: 409,
        data: { error: { type: 'conflict', message: 'Already a member.' } },
      },
    ]);
    await expect(acceptInvitation('invite-token-value')).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-accept') },
      {
        method: 'post',
        url: '/invitations/accept',
        status: 401,
        data: { error: { type: 'unauthenticated', message: 'You must be authenticated.' } },
      },
    ]);
    await expect(acceptInvitation('invite-token-value')).rejects.toMatchObject({
      kind: 'unauthenticated',
      status: 401,
    });
  });
});

describe('resolveInvitation', () => {
  const resolutionEnvelope = { data: { email: 'ada@example.com', account_exists: false } };

  it('fetches a fresh csrf token and posts only the token', async () => {
    const { requests } = useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      { method: 'post', url: '/invitations/resolve', status: 200, data: resolutionEnvelope },
    ]);

    await expect(resolveInvitation('invite-token-value')).resolves.toEqual({
      email: 'ada@example.com',
      account_exists: false,
    });

    expect(requests.map((request) => request.url)).toEqual(['/auth/csrf', '/invitations/resolve']);
    assertCommonHeaders(requests[1] as RecordedRequest);
    expect(headerValue((requests[1] as RecordedRequest).headers, 'x-csrf-token')).toBe(
      'csrf-resolve',
    );
    expect(requests[1]?.data).toEqual({ token: 'invite-token-value' });
  });

  it('returns existing account flags unchanged', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      {
        method: 'post',
        url: '/invitations/resolve',
        status: 200,
        data: { data: { email: 'ada@example.com', account_exists: true } },
      },
    ]);

    await expect(resolveInvitation('invite-token-value')).resolves.toEqual({
      email: 'ada@example.com',
      account_exists: true,
    });
  });

  it('passes the abort signal to the resolution request', async () => {
    let seenSignal: unknown;
    apiClient.defaults.adapter = async (config) => {
      seenSignal = config.signal ?? undefined;
      const url = config.url ?? '';
      return {
        data: url.includes('/auth/csrf')
          ? csrfEnvelope('csrf-resolve')
          : { data: { email: 'ada@example.com', account_exists: true } },
        status: 200,
        statusText: 'OK',
        headers: {},
        config: config as never,
      };
    };
    const controller = new AbortController();

    await expect(resolveInvitation('invite-token-value', controller.signal)).resolves.toEqual({
      email: 'ada@example.com',
      account_exists: true,
    });
    expect(seenSignal).toBe(controller.signal);
  });

  it('maps an aborted resolution to a network error', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      { method: 'post', url: '/invitations/resolve', status: 200, data: resolutionEnvelope },
    ]);
    const controller = new AbortController();
    controller.abort();

    await expect(resolveInvitation('invite-token-value', controller.signal)).rejects.toMatchObject({
      kind: 'network',
    });
  });

  it('rejects empty or oversized tokens without touching the network', async () => {
    const { requests } = useRoutes([]);

    await expect(resolveInvitation('')).rejects.toMatchObject({ kind: 'validation' });
    await expect(resolveInvitation('x'.repeat(256))).rejects.toMatchObject({ kind: 'validation' });
    expect(requests).toHaveLength(0);
  });

  it.each([
    { data: { email: 'not-an-email', account_exists: false } },
    { data: { email: 'ada@example.com', account_exists: 'yes' } },
    { data: { email: 'ada@example.com', account_exists: 1 } },
    { data: { email: 'ada@example.com', account_exists: false, user_id: 'usr_1' } },
    { data: {} },
    {},
  ])('rejects the non-conforming envelope %j as a server error', async (envelope) => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      { method: 'post', url: '/invitations/resolve', status: 200, data: envelope },
    ]);

    await expect(resolveInvitation('invite-token-value')).rejects.toMatchObject({ kind: 'server' });
  });

  it('rejects fulfillment on a wrong status code', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      { method: 'post', url: '/invitations/resolve', status: 201, data: resolutionEnvelope },
    ]);

    await expect(resolveInvitation('invite-token-value')).rejects.toMatchObject({ kind: 'server' });
  });

  it('maps invalid invitations to validation errors without echoing the token', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      {
        method: 'post',
        url: '/invitations/resolve',
        status: 422,
        data: {
          error: {
            type: 'validation_failed',
            details: { token: ['The invitation is invalid or has expired.'] },
          },
        },
      },
    ]);

    const error = await resolveInvitation('invite-token-value').catch((caught: unknown) => caught);
    expect(error).toMatchObject({
      kind: 'validation',
      fields: { token: ['The invitation is invalid or has expired.'] },
    });
    expect(JSON.stringify(error)).not.toContain('invite-token-value');
  });

  it('maps throttling, csrf failures and outages without leaking the token', async () => {
    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      {
        method: 'post',
        url: '/invitations/resolve',
        status: 429,
        data: { error: { type: 'too_many_requests' } },
      },
    ]);
    await expect(resolveInvitation('invite-token-value')).rejects.toMatchObject({
      kind: 'rateLimit',
      status: 429,
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      {
        method: 'post',
        url: '/invitations/resolve',
        status: 419,
        data: { error: { type: 'csrf_token_mismatch' } },
      },
    ]);
    await expect(resolveInvitation('invite-token-value')).rejects.toMatchObject({ kind: 'csrf' });

    useRoutes([]);
    await expect(resolveInvitation('invite-token-value')).rejects.toMatchObject({
      kind: 'network',
    });

    useRoutes([
      { method: 'get', url: '/auth/csrf', status: 200, data: csrfEnvelope('csrf-resolve') },
      {
        method: 'post',
        url: '/invitations/resolve',
        status: 500,
        data: { error: { type: 'server_error' } },
      },
    ]);
    const error = await resolveInvitation('invite-token-value').catch((caught: unknown) => caught);
    expect(JSON.stringify(error)).not.toContain('invite-token-value');
    expect(window.localStorage).toHaveLength(0);
    expect(window.sessionStorage).toHaveLength(0);
  });
});
