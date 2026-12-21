import userEvent from '@testing-library/user-event';
import { screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import dashboardMessages from '../messages/it/dashboard.json';
import shellMessages from '../messages/it/shell.json';
import commonMessages from '../messages/it/common.json';
import { DashboardGate } from '@/components/dashboard/dashboard-gate';
import { ManagementShell } from '@/components/shell/management-shell';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
import { fetchMe, logoutSession } from '@/lib/auth/service';
import { renderWithProviders, testUser, unverifiedUser } from './helpers';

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
const mockedLogoutSession = vi.mocked(logoutSession);

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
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
});

describe('DashboardGate', () => {
  it('never renders account data before the me request resolves', async () => {
    const pending = deferred<AuthUser>();
    mockedFetchMe.mockReturnValue(pending.promise);
    renderWithProviders(<AccountGate />);

    expect(screen.getByText(commonMessages.status.loading)).toBeInTheDocument();
    expect(screen.queryByText(testUser.name)).not.toBeInTheDocument();
    expect(screen.queryByText(testUser.email)).not.toBeInTheDocument();

    pending.resolve(testUser);
    expect((await screen.findAllByText(testUser.name)).length).toBeGreaterThan(0);
  });

  it('renders the account identity and real status cards', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    renderWithProviders(<AccountGate />);

    const main = within(await screen.findByRole('main'));
    expect(main.getByText(testUser.name)).toBeInTheDocument();
    expect(main.getByText(testUser.email)).toBeInTheDocument();
    expect(main.getByText(testUser.id)).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { level: 2, name: dashboardMessages.account.title }),
    ).toBeInTheDocument();
    expect(screen.getByText('Verificata il 4 marzo 2026')).toBeInTheDocument();
    expect(screen.getByText(dashboardMessages.status.session.active)).toBeInTheDocument();
    expect(screen.queryByText(dashboardMessages.status.globalAdmin.title)).not.toBeInTheDocument();
  });

  it('renders unverified accounts without inventing a company role', async () => {
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    renderWithProviders(<AccountGate />);

    expect((await screen.findAllByText(unverifiedUser.name)).length).toBeGreaterThan(0);
    expect(
      screen.getByText(dashboardMessages.status.emailVerification.unverified),
    ).toBeInTheDocument();
    expect(
      screen.getByText(dashboardMessages.status.emailVerification.unverifiedHint),
    ).toBeInTheDocument();
    const activeBadges = screen.getAllByText(dashboardMessages.status.session.active);
    expect(activeBadges).toHaveLength(2);
    for (const badge of activeBadges) expect(badge).toHaveClass('text-success', 'bg-success-soft');
    expect(screen.getByText(dashboardMessages.status.globalAdmin.hint)).toBeInTheDocument();
  });

  it('redirects to the login page and clears the cached user on 401', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const { queryClient } = renderWithProviders(<AccountGate />);

    expect(await screen.findByText(dashboardMessages.errors.sessionExpired)).toBeInTheDocument();
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('shows a retry path for network failures', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockRejectedValueOnce(new ApiError('network')).mockResolvedValue(testUser);
    renderWithProviders(<AccountGate />);

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.network);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));

    expect((await screen.findAllByText(testUser.name)).length).toBeGreaterThan(0);
    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('shows the server error message for 5xx failures', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('server', 500));
    renderWithProviders(<AccountGate />);

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.server);
    expect(replaceMock).not.toHaveBeenCalled();
  });

  it('closes the session, clears the cache and returns to login on logout', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    mockedLogoutSession.mockResolvedValue('closed');
    const { queryClient } = renderWithProviders(<AccountGate />);
    await screen.findAllByText(testUser.name);

    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    await user.click(screen.getByRole('menuitem', { name: dashboardMessages.logout.action }));

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
    expect(mockedLogoutSession).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('handles a logout on an already expired session without claiming failure', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    mockedLogoutSession.mockResolvedValue('already-expired');
    const { queryClient } = renderWithProviders(<AccountGate />);
    await screen.findAllByText(testUser.name);

    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    await user.click(screen.getByRole('menuitem', { name: dashboardMessages.logout.action }));

    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('never claims the session closed when logout fails', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    mockedLogoutSession.mockRejectedValue(new ApiError('server', 500));
    renderWithProviders(<AccountGate />);
    await screen.findAllByText(testUser.name);

    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    await user.click(screen.getByRole('menuitem', { name: dashboardMessages.logout.action }));

    expect(await screen.findByRole('alert')).toHaveTextContent(
      dashboardMessages.errors.logoutFailed,
    );
    expect(replaceMock).not.toHaveBeenCalled();
    expect(screen.getAllByText(testUser.name)).toHaveLength(2);
  });

  it('disables the logout button and announces progress while pending', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    const pending = deferred<'closed'>();
    mockedLogoutSession.mockReturnValue(pending.promise);
    renderWithProviders(<AccountGate />);
    await screen.findAllByText(testUser.name);

    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    await user.click(screen.getByRole('menuitem', { name: dashboardMessages.logout.action }));

    const logoutButton = screen.getByRole('menuitem', { name: dashboardMessages.logout.action });
    expect(logoutButton).toBeDisabled();
    expect(logoutButton).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByText(dashboardMessages.logout.pending)).toBeInTheDocument();
    pending.resolve('closed');
    await waitFor(() => expect(replaceMock).toHaveBeenCalledWith('/login'));
  });
});
