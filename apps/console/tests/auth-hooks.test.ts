import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import {
  clearCachedSession,
  sessionQueryKey,
  useAcceptInvitation,
  useInvitationResolution,
  useLogin,
  useLogout,
  useRegisterAccount,
  useRegisterFromInvitation,
  useSession,
} from '@/lib/auth/hooks';
import type { InvitationResolution } from '@/lib/auth/schemas';
import {
  acceptInvitation,
  fetchMe,
  login,
  logoutSession,
  registerAccount,
  registerFromInvitation,
  resolveInvitation,
} from '@/lib/auth/service';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  createProvidersWrapper,
  createTestQueryClient,
  testCompany,
  testProject,
  testUser,
  unverifiedUser,
} from './helpers';

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
  sendEmailVerificationNotification: vi.fn(),
  registerAccount: vi.fn(),
  registerFromInvitation: vi.fn(),
  resolveInvitation: vi.fn(),
  acceptInvitation: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);
const mockedLogin = vi.mocked(login);
const mockedLogoutSession = vi.mocked(logoutSession);
const mockedRegisterAccount = vi.mocked(registerAccount);
const mockedRegisterFromInvitation = vi.mocked(registerFromInvitation);
const mockedResolveInvitation = vi.mocked(resolveInvitation);
const mockedAcceptInvitation = vi.mocked(acceptInvitation);

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe('useSession', () => {
  it('loads the authenticated user through the me service', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();

    const { result } = renderHook(() => useSession(), {
      wrapper: createProvidersWrapper(queryClient),
    });

    await waitFor(() => expect(result.current.data).toEqual(testUser));
    expect(mockedFetchMe).toHaveBeenCalledTimes(1);
  });

  it('exposes api errors to the view layer', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const queryClient = createTestQueryClient();

    const { result } = renderHook(() => useSession(), {
      wrapper: createProvidersWrapper(queryClient),
    });

    await waitFor(() => expect(result.current.error?.kind).toBe('unauthenticated'));
  });
});

describe('clearCachedSession', () => {
  it('cancels and removes the cached user', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, testUser);

    await clearCachedSession(queryClient);

    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
  });
});

describe('useLogin', () => {
  it('validates credentials through the login service', async () => {
    mockedLogin.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();

    const { result } = renderHook(() => useLogin(), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate({ email: 'ada@example.com', password: 'secret-value' });

    await waitFor(() => expect(result.current.data).toEqual(testUser));
    expect(mockedLogin).toHaveBeenCalledWith({
      email: 'ada@example.com',
      password: 'secret-value',
    });
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
  });

  it('keeps invalid credentials out of the management cache cleanup', async () => {
    mockedLogin.mockRejectedValue(new ApiError('unauthenticated', 401));
    const queryClient = createTestQueryClient();
    const teamsKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    queryClient.setQueryData(teamsKey, [{ id: 'team_1' }]);
    queryClient.setQueryData(sessionQueryKey, testUser);

    const { result } = renderHook(() => useLogin(), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate({ email: 'ada@example.com', password: 'wrong-value' });

    await waitFor(() => expect(result.current.error?.kind).toBe('unauthenticated'));
    expect(queryClient.getQueryData(teamsKey)).toEqual([{ id: 'team_1' }]);
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(false);
  });
});

describe('useLogout', () => {
  it('clears the cached session after a closed session', async () => {
    mockedLogoutSession.mockResolvedValue('closed');
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, testUser);

    const { result } = renderHook(() => useLogout(), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate();

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('clears the cached session when the session was already expired', async () => {
    mockedLogoutSession.mockResolvedValue('already-expired');
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, testUser);

    const { result } = renderHook(() => useLogout(), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate();

    await waitFor(() => expect(result.current.data).toBe('already-expired'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('keeps the cached session when closing fails', async () => {
    mockedLogoutSession.mockRejectedValue(new ApiError('server', 500));
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, testUser);

    const { result } = renderHook(() => useLogout(), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate();

    await waitFor(() => expect(result.current.error?.kind).toBe('server'));
    expect(queryClient.getQueryData(sessionQueryKey)).toEqual(testUser);
  });
});

describe('useRegisterAccount', () => {
  it('maps the draft to the public registration payload and clears cached identities', async () => {
    mockedRegisterAccount.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, unverifiedUser);
    const teamsKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    queryClient.setQueryData(teamsKey, [{ id: 'team_1' }]);

    const { result } = renderHook(
      () =>
        useRegisterAccount(() => ({
          name: 'Ada Lovelace',
          email: 'ada@example.com',
          companyName: 'Azienda Alpha',
          password: 'secret-value',
          passwordConfirmation: 'secret-value',
        })),
      { wrapper: createProvidersWrapper(queryClient) },
    );
    result.current.mutate();

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(mockedRegisterAccount).toHaveBeenCalledWith({
      name: 'Ada Lovelace',
      email: 'ada@example.com',
      company_name: 'Azienda Alpha',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
    expect(queryClient.getQueryData(teamsKey)).toBeUndefined();
    expect(result.current.variables).toBeUndefined();
  });

  it('keeps the cached session when the registration fails', async () => {
    mockedRegisterAccount.mockRejectedValue(new ApiError('validation', 422));
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, unverifiedUser);

    const { result } = renderHook(
      () =>
        useRegisterAccount(() => ({
          name: 'Ada Lovelace',
          email: 'ada@example.com',
          companyName: 'Azienda Alpha',
          password: 'secret-value',
          passwordConfirmation: 'secret-value',
        })),
      { wrapper: createProvidersWrapper(queryClient) },
    );
    result.current.mutate();

    await waitFor(() => expect(result.current.error?.kind).toBe('validation'));
    expect(queryClient.getQueryData(sessionQueryKey)).toEqual(unverifiedUser);
  });
});

describe('useRegisterFromInvitation', () => {
  it('sends the token with the profile and never keeps secrets in mutation state', async () => {
    mockedRegisterFromInvitation.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();

    const { result, unmount } = renderHook(
      () =>
        useRegisterFromInvitation(
          () => 'invite-token-value',
          () => ({
            name: 'Ada Lovelace',
            email: 'ada@example.com',
            password: 'secret-value',
            passwordConfirmation: 'secret-value',
          }),
        ),
      { wrapper: createProvidersWrapper(queryClient) },
    );
    result.current.mutate();

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(mockedRegisterFromInvitation).toHaveBeenCalledWith({
      token: 'invite-token-value',
      name: 'Ada Lovelace',
      email: 'ada@example.com',
      password: 'secret-value',
      password_confirmation: 'secret-value',
    });
    expect(result.current.variables).toBeUndefined();
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain(
      'invite-token-value',
    );
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain('secret-value');
    unmount();
  });

  it('refuses to build a request when the token is already cleared', async () => {
    const queryClient = createTestQueryClient();

    const { result } = renderHook(
      () =>
        useRegisterFromInvitation(
          () => null,
          () => ({
            name: 'Ada Lovelace',
            email: 'ada@example.com',
            password: 'secret-value',
            passwordConfirmation: 'secret-value',
          }),
        ),
      { wrapper: createProvidersWrapper(queryClient) },
    );
    result.current.mutate();

    await waitFor(() => expect(result.current.error?.kind).toBe('validation'));
    expect(mockedRegisterFromInvitation).not.toHaveBeenCalled();
  });
});

describe('useAcceptInvitation', () => {
  it('accepts with the private token and clears cached identities on success', async () => {
    mockedAcceptInvitation.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, testUser);
    const teamsKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    queryClient.setQueryData(teamsKey, [{ id: 'team_1' }]);

    const { result } = renderHook(() => useAcceptInvitation(() => 'invite-token-value'), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate();

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(mockedAcceptInvitation).toHaveBeenCalledWith('invite-token-value');
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
    expect(queryClient.getQueryData(teamsKey)).toBeUndefined();
    expect(result.current.variables).toBeUndefined();
    expect(JSON.stringify(queryClient.getMutationCache().getAll())).not.toContain(
      'invite-token-value',
    );
  });

  it('does not call the service when the token is gone', async () => {
    const queryClient = createTestQueryClient();

    const { result } = renderHook(() => useAcceptInvitation(() => null), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate();

    await waitFor(() => expect(result.current.error?.kind).toBe('validation'));
    expect(mockedAcceptInvitation).not.toHaveBeenCalled();
  });
});

describe('useInvitationResolution', () => {
  const freshResolution: InvitationResolution = {
    email: 'ada@example.com',
    account_exists: false,
  };

  it('resolves the invitation from the private token with an abort signal', async () => {
    mockedResolveInvitation.mockResolvedValue(freshResolution);

    const { result } = renderHook(() => useInvitationResolution(() => 'invite-token-value'), {
      wrapper: createProvidersWrapper(createTestQueryClient()),
    });

    await waitFor(() =>
      expect(result.current.state).toEqual({ status: 'resolved', resolution: freshResolution }),
    );
    expect(mockedResolveInvitation).toHaveBeenCalledTimes(1);
    const [token, signal] = mockedResolveInvitation.mock.calls[0] ?? [];
    expect(token).toBe('invite-token-value');
    expect(signal).toBeInstanceOf(AbortSignal);
  });

  it('stays idle and skips the service when the token is gone', async () => {
    const { result } = renderHook(() => useInvitationResolution(() => null), {
      wrapper: createProvidersWrapper(createTestQueryClient()),
    });

    await waitFor(() => expect(result.current.state).toEqual({ status: 'idle' }));
    expect(mockedResolveInvitation).not.toHaveBeenCalled();
  });

  it('exposes failures and resolves after an explicit retry', async () => {
    mockedResolveInvitation.mockRejectedValueOnce(new ApiError('rateLimit', 429));

    const { result } = renderHook(() => useInvitationResolution(() => 'invite-token-value'), {
      wrapper: createProvidersWrapper(createTestQueryClient()),
    });

    await waitFor(() =>
      expect(result.current.state).toMatchObject({
        status: 'failed',
        error: { kind: 'rateLimit' },
      }),
    );
    mockedResolveInvitation.mockResolvedValueOnce({ ...freshResolution, account_exists: true });
    act(() => {
      result.current.retry();
    });

    await waitFor(() =>
      expect(result.current.state).toEqual({
        status: 'resolved',
        resolution: { ...freshResolution, account_exists: true },
      }),
    );
    expect(mockedResolveInvitation).toHaveBeenCalledTimes(2);
  });

  it('ignores a stale reply from an aborted attempt after a retry', async () => {
    const firstAttempt = deferred<InvitationResolution>();
    const secondAttempt = deferred<InvitationResolution>();
    mockedResolveInvitation
      .mockReturnValueOnce(firstAttempt.promise)
      .mockReturnValueOnce(secondAttempt.promise);

    const { result } = renderHook(() => useInvitationResolution(() => 'invite-token-value'), {
      wrapper: createProvidersWrapper(createTestQueryClient()),
    });
    await waitFor(() => expect(mockedResolveInvitation).toHaveBeenCalledTimes(1));

    act(() => {
      result.current.retry();
    });
    await waitFor(() => expect(mockedResolveInvitation).toHaveBeenCalledTimes(2));
    const firstSignal = mockedResolveInvitation.mock.calls[0]?.[1];
    expect(firstSignal?.aborted).toBe(true);

    await act(async () => {
      firstAttempt.resolve({ email: 'late@example.com', account_exists: true });
    });
    expect(result.current.state).toEqual({ status: 'pending' });

    await act(async () => {
      secondAttempt.resolve(freshResolution);
    });
    expect(result.current.state).toEqual({ status: 'resolved', resolution: freshResolution });
  });

  it('aborts the in-flight request on unmount and ignores its late reply', async () => {
    const pending = deferred<InvitationResolution>();
    mockedResolveInvitation.mockReturnValueOnce(pending.promise);

    const { unmount } = renderHook(() => useInvitationResolution(() => 'invite-token-value'), {
      wrapper: createProvidersWrapper(createTestQueryClient()),
    });
    await waitFor(() => expect(mockedResolveInvitation).toHaveBeenCalledTimes(1));
    const signal = mockedResolveInvitation.mock.calls[0]?.[1];

    unmount();

    expect(signal?.aborted).toBe(true);
    await act(async () => {
      pending.resolve({ email: 'late@example.com', account_exists: false });
    });
  });
});

describe('useLogin identity transitions', () => {
  it('removes the previously cached identity when a login succeeds', async () => {
    mockedLogin.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, unverifiedUser);

    const { result } = renderHook(() => useLogin(), {
      wrapper: createProvidersWrapper(queryClient),
    });
    result.current.mutate({ email: 'ada@example.com', password: 'secret-value' });

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
  });

  it('aborts the in-flight session request when a login starts', async () => {
    const signals: (AbortSignal | undefined)[] = [];
    const sessionResponse = deferred<typeof testUser>();
    mockedFetchMe.mockImplementation((signal) => {
      signals.push(signal);
      return sessionResponse.promise;
    });
    mockedLogin.mockResolvedValue(testUser);
    const queryClient = createTestQueryClient();
    const { result } = renderHook(() => ({ session: useSession(), login: useLogin() }), {
      wrapper: createProvidersWrapper(queryClient),
    });
    await waitFor(() => expect(signals).toHaveLength(1));

    result.current.login.mutate({ email: 'ada@example.com', password: 'secret-value' });

    await waitFor(() => expect(signals[0]?.aborted).toBe(true));
    await waitFor(() => expect(result.current.login.isSuccess).toBe(true));
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();
  });
});
