import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { focusManager } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import dashboardMessages from '../messages/it/dashboard.json';
import loginMessages from '../messages/it/login.json';
import RootRedirectPage from '@/app/page';
import { DashboardGate } from '@/components/dashboard/dashboard-gate';
import { ManagementShell } from '@/components/shell/management-shell';
import { LoginView } from '@/components/login/login-view';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
import { fetchMe, login } from '@/lib/auth/service';
import { createTestQueryClient, renderWithProviders, testUser, unverifiedUser } from './helpers';

const { replaceMock } = vi.hoisted(() => ({ replaceMock: vi.fn() }));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: replaceMock,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => '/account',
  useSearchParams: () => new URLSearchParams(''),
}));

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
  sendEmailVerificationNotification: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);
const mockedLogin = vi.mocked(login);

const cachedUser: AuthUser = {
  ...testUser,
  id: 'usr_cached_abcdefghjkmnpqrstvwxyz',
  name: 'Identità memorizzata',
  email: 'memorizzata@example.com',
};

const freshUser: AuthUser = {
  ...unverifiedUser,
  id: 'usr_fresh_abcdefghjkmnpqrstvwxyz',
  name: 'Identità aggiornata',
  email: 'aggiornata@example.com',
};

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
}

async function fillAndSubmit(user: ReturnType<typeof userEvent.setup>, email: string) {
  await user.type(screen.getByLabelText(loginMessages.email.label), email);
  await user.type(screen.getByLabelText(loginMessages.password.label), 'secret-value');
  await user.click(screen.getByRole('button', { name: loginMessages.submit }));
}

function AccountGate() {
  return (
    <ManagementShell projectScoped={false}>
      <DashboardGate />
    </ManagementShell>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  focusManager.setFocused(true);
});

describe('session transitions', () => {
  it('never renders the cached identity before a fresh me response', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    const pending = deferred<AuthUser>();
    mockedFetchMe.mockReturnValue(pending.promise);
    renderWithProviders(<AccountGate />, { queryClient });

    expect(screen.getByText(commonMessages.status.loading)).toBeInTheDocument();
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();

    pending.resolve(freshUser);
    expect((await screen.findAllByText(freshUser.name)).length).toBeGreaterThan(0);
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();
    expect(mockedFetchMe).toHaveBeenCalledTimes(1);
  });

  it('drops the cached identity when me reports 401', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    renderWithProviders(<AccountGate />, { queryClient });

    expect(await screen.findByText(dashboardMessages.errors.sessionExpired)).toBeInTheDocument();
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('revalidates the session on window focus and reports the expiry', async () => {
    const queryClient = createTestQueryClient();
    mockedFetchMe
      .mockResolvedValueOnce(cachedUser)
      .mockRejectedValue(new ApiError('unauthenticated', 401));
    renderWithProviders(<AccountGate />, { queryClient });

    expect((await screen.findAllByText(cachedUser.name)).length).toBeGreaterThan(0);

    focusManager.setFocused(false);
    focusManager.setFocused(true);

    expect(await screen.findByText(dashboardMessages.errors.sessionExpired)).toBeInTheDocument();
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();
    expect(mockedFetchMe).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('revalidates the session on every protected mount', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    mockedFetchMe.mockResolvedValue(cachedUser);
    renderWithProviders(<AccountGate />, { queryClient });

    expect((await screen.findAllByText(cachedUser.name)).length).toBeGreaterThan(0);
    expect(mockedFetchMe).toHaveBeenCalledTimes(1);
  });

  it('sends cached identities to the login page when me rejects them', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    renderWithProviders(<RootRedirectPage />, { queryClient });

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
    expect(replaceMock).not.toHaveBeenCalledWith('/dashboard');
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();
  });

  it('redirects already authenticated visitors only after a fresh me response', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    const pending = deferred<AuthUser>();
    mockedFetchMe.mockReturnValue(pending.promise);
    renderWithProviders(<LoginView />, { queryClient });

    expect(screen.getByLabelText(loginMessages.email.label)).toBeInTheDocument();
    expect(replaceMock).not.toHaveBeenCalled();

    pending.resolve(freshUser);
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
  });

  it('lets a login attempt win over the pending me probe', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    const pending = deferred<AuthUser>();
    mockedFetchMe.mockReturnValue(pending.promise);
    mockedLogin.mockResolvedValue(freshUser);
    renderWithProviders(<LoginView />, { queryClient });

    await fillAndSubmit(user, freshUser.email);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();

    pending.resolve(cachedUser);
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(replaceMock).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();
  });

  it('renders only the new account after a login over a cached identity', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(sessionQueryKey, cachedUser);
    mockedFetchMe.mockRejectedValueOnce(new ApiError('unauthenticated', 401));
    mockedLogin.mockResolvedValue(freshUser);
    const loginScreen = renderWithProviders(<LoginView />, { queryClient });

    await fillAndSubmit(user, freshUser.email);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
    expect(mockedLogin).toHaveBeenCalledWith({
      email: freshUser.email,
      password: 'secret-value',
    });
    expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined();

    loginScreen.unmount();
    mockedFetchMe.mockResolvedValue(freshUser);
    renderWithProviders(<AccountGate />, { queryClient });

    expect((await screen.findAllByText(freshUser.name)).length).toBeGreaterThan(0);
    expect(screen.queryByText(cachedUser.name)).not.toBeInTheDocument();
  });

  it('clears the password and the mutation variables after the auth transition', async () => {
    const user = userEvent.setup();
    const queryClient = createTestQueryClient();
    mockedLogin.mockResolvedValue(freshUser);
    renderWithProviders(<LoginView />, { queryClient });

    await fillAndSubmit(user, freshUser.email);

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/dashboard'));
    expect(screen.getByLabelText(loginMessages.password.label)).toHaveValue('');
    expect(screen.getByLabelText(loginMessages.email.label)).toHaveValue('');
    const mutationStates = queryClient
      .getMutationCache()
      .findAll()
      .map((entry) => entry.state);
    expect(mutationStates[0]?.variables).toBeUndefined();
    expect(JSON.stringify(mutationStates)).not.toContain('secret-value');
  });

  it('submits the email with its exact casing and keyboard hints', async () => {
    const user = userEvent.setup();
    mockedLogin.mockResolvedValue(freshUser);
    renderWithProviders(<LoginView />);

    const emailInput = screen.getByLabelText(loginMessages.email.label);
    const passwordInput = screen.getByLabelText(loginMessages.password.label);
    expect(emailInput).toHaveAttribute('autocapitalize', 'none');
    expect(emailInput).toHaveAttribute('autocorrect', 'off');
    expect(emailInput).toHaveAttribute('enterkeyhint', 'next');
    expect(passwordInput).toHaveAttribute('autocapitalize', 'none');
    expect(passwordInput).toHaveAttribute('enterkeyhint', 'go');

    await fillAndSubmit(user, 'ADA@Example.com');

    await waitFor(() =>
      expect(mockedLogin).toHaveBeenCalledWith({
        email: 'ADA@Example.com',
        password: 'secret-value',
      }),
    );
  });
});
