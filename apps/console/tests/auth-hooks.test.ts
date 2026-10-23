import { renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import {
  clearCachedSession,
  sessionQueryKey,
  useLogin,
  useLogout,
  useSession,
} from '@/lib/auth/hooks';
import { fetchMe, login, logoutSession } from '@/lib/auth/service';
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
}));

const mockedFetchMe = vi.mocked(fetchMe);
const mockedLogin = vi.mocked(login);
const mockedLogoutSession = vi.mocked(logoutSession);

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
