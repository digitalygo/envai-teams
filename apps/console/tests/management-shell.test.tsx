import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import commonMessages from '../messages/it/common.json';
import shellMessages from '../messages/it/shell.json';
import tenancyMessages from '../messages/it/tenancy.json';
import { ResourceState } from '@/components/resource-state';
import { ManagementShell } from '@/components/shell/management-shell';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import { fetchMe, logoutSession, sendEmailVerificationNotification } from '@/lib/auth/service';
import { useDraftGuard } from '@/lib/tenancy/project-context';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  createTestQueryClient,
  renderWithProviders,
  secondaryCompany,
  secondaryProject,
  setTenancyMock,
  testCompany,
  testProject,
  testUser,
  unverifiedUser,
} from './helpers';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/dashboard',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: navigation.push,
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
  sendEmailVerificationNotification: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);
const mockedLogoutSession = vi.mocked(logoutSession);
const mockedSendVerification = vi.mocked(sendEmailVerificationNotification);

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function renderShell(children: ReactNode = <p>contenuto protetto</p>, projectScoped = true) {
  return renderWithProviders(
    <ManagementShell projectScoped={projectScoped}>{children}</ManagementShell>,
  );
}

function DraftGuardedContent({ pending = false }: { pending?: boolean }) {
  useDraftGuard({ dirty: true, message: 'Perdere?', pending });
  return <p>contenuto protetto</p>;
}

function clickNavLink(link: HTMLElement, init: MouseEventInit = {}): boolean {
  const click = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0, ...init });
  let preventedByHandler: boolean | undefined;
  const record = () => {
    preventedByHandler = click.defaultPrevented;
  };
  const swallow = (event: Event) => {
    event.preventDefault();
  };
  document.addEventListener('click', record);
  document.addEventListener('click', swallow);
  fireEvent(link, click);
  document.removeEventListener('click', record);
  document.removeEventListener('click', swallow);
  return preventedByHandler === true;
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/dashboard';
  navigation.searchParams = new URLSearchParams('');
  setTenancyMock();
});

describe('ManagementShell session gate', () => {
  it('renders no protected content before the fresh me response', async () => {
    const pending = deferred<typeof testUser>();
    mockedFetchMe.mockReturnValue(pending.promise);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    expect(screen.getByText(commonMessages.status.loading)).toBeInTheDocument();
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();

    pending.resolve(testUser);
    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
  });

  it('sends anonymous visitors to the login page and clears the cache', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));
    const { queryClient } = renderShell();
    queryClient.setQueryData(sessionQueryKey, testUser);

    expect(await screen.findByText(shellMessages.sessionExpired)).toBeInTheDocument();
    await waitFor(() => expect(navigation.replace).toHaveBeenCalledWith('/login'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
  });

  it('reports retriable session failures and retries the check', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockRejectedValueOnce(new ApiError('network')).mockResolvedValue(testUser);

    renderShell(<p>contenuto protetto</p>, false);

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.network);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));

    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
    expect(navigation.replace).not.toHaveBeenCalled();
  });
});

describe('ManagementShell project scope', () => {
  it('renders project scoped children only after the scope is confirmed', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    expect(await screen.findByText('contenuto protetto')).toBeInTheDocument();
    expect(screen.getAllByText(testProject.name).length).toBeGreaterThan(0);
  });

  it('keeps the empty companies state distinct from errors', async () => {
    mockedFetchMe.mockResolvedValue(testUser);

    renderShell();

    expect(await screen.findByText(tenancyMessages.states.emptyCompaniesTitle)).toBeInTheDocument();
    expect(screen.getByText(tenancyMessages.states.emptyCompaniesBody)).toBeInTheDocument();
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();
  });

  it('keeps the no assigned project state distinct', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[]] });

    renderShell();

    expect(await screen.findByText(tenancyMessages.states.noProjectsTitle)).toBeInTheDocument();
    expect(screen.getByText(tenancyMessages.states.noProjectsBody)).toBeInTheDocument();
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();
  });

  it('offers the creation action in the empty state to admins only', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[]] });

    const admin = renderShell();

    const action = await screen.findByRole('button', {
      name: tenancyMessages.createProject.action,
    });
    fireEvent.click(action);

    expect(navigation.push).toHaveBeenCalledWith(`/projects/new?company=${testCompany.id}`);
    admin.unmount();

    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[secondaryCompany]], projects: [[]] });

    renderShell();

    await screen.findByText(tenancyMessages.states.noProjectsTitle);
    expect(
      screen.queryByRole('button', { name: tenancyMessages.createProject.action }),
    ).not.toBeInTheDocument();
  });

  it('shows the creation link beside the scope selectors for admins only', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const admin = renderShell();
    await screen.findByText('contenuto protetto');

    expect(
      screen.getByRole('link', { name: tenancyMessages.createProject.action }),
    ).toHaveAttribute('href', `/projects/new?company=${testCompany.id}`);
    admin.unmount();

    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[secondaryCompany]], projects: [[secondaryProject]] });

    renderShell();
    await screen.findByText('contenuto protetto');

    expect(
      screen.queryByRole('link', { name: tenancyMessages.createProject.action }),
    ).not.toBeInTheDocument();
  });

  it('keeps an unknown company in the url without touching other scopes', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    navigation.searchParams = new URLSearchParams('company=cmp_scomparsa');
    const tenancyMock = setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    expect(
      await screen.findByText(tenancyMessages.states.companyNotFoundTitle),
    ).toBeInTheDocument();
    expect(screen.getByText(tenancyMessages.states.companyNotFoundBody)).toBeInTheDocument();
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(tenancyMock.requests.filter((request) => request.url.includes('/projects'))).toEqual([]);
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();
  });

  it('keeps an unknown project in the url without touching other scopes', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    navigation.searchParams = new URLSearchParams(
      `company=${testCompany.id}&project=prj_scomparsa`,
    );
    const tenancyMock = setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    expect(
      await screen.findByText(tenancyMessages.states.projectNotFoundTitle),
    ).toBeInTheDocument();
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(tenancyMock.requests.map((request) => request.url)).toEqual([
      '/companies',
      `/companies/${testCompany.id}/projects`,
    ]);
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();
  });

  it('skips the companies read for unverified accounts and keeps the banner', async () => {
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    const tenancyMock = setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<p>contenuto account</p>, false);

    expect(await screen.findByText(shellMessages.verification.title)).toBeInTheDocument();
    expect(tenancyMock.requests.filter((request) => request.url === '/companies')).toEqual([]);
    expect(screen.getByText('contenuto account')).toBeInTheDocument();
  });

  it('maps read failures to typed states and retries on demand', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    const tenancyMock = setTenancyMock({
      companies: { status: 503, data: { error: { type: 'server_error' } } },
    });

    renderShell();

    expect(await screen.findByRole('alert')).toHaveTextContent(
      commonMessages.errors.titles.unavailable,
    );
    expect(screen.getByText(commonMessages.errors.unavailable)).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));
    await waitFor(() => expect(tenancyMock.requests.length).toBeGreaterThan(1));
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();
  });

  it('renders account children without any project scope', async () => {
    mockedFetchMe.mockResolvedValue(testUser);

    renderShell(<p>contenuto account</p>, false);

    expect(await screen.findByText('contenuto account')).toBeInTheDocument();
  });

  it('redirects unverified accounts to the account view', async () => {
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    expect(await screen.findByText(commonMessages.status.redirecting)).toBeInTheDocument();
    await waitFor(() => expect(navigation.replace).toHaveBeenCalledWith('/account'));
    expect(screen.queryByText('contenuto protetto')).not.toBeInTheDocument();
  });

  it('offers the verification resend from the account scope', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    mockedSendVerification.mockResolvedValue(undefined);

    renderShell(<p>contenuto account</p>, false);

    expect(await screen.findByText(shellMessages.verification.title)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: shellMessages.verification.action }));

    await waitFor(() => expect(mockedSendVerification).toHaveBeenCalledTimes(1));
    expect(await screen.findByText(shellMessages.verification.sent)).toBeInTheDocument();
  });

  it('reports a throttled verification resend without losing the account', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    mockedSendVerification.mockRejectedValue(new ApiError('rateLimit', 429));

    renderShell(<p>contenuto account</p>, false);

    await user.click(
      await screen.findByRole('button', { name: shellMessages.verification.action }),
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(
      shellMessages.verification.rateLimited,
    );
    expect(screen.getByText('contenuto account')).toBeInTheDocument();
  });

  it('reports a generic verification failure and announces the pending send', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    const pendingSend = deferred<void>();
    mockedSendVerification.mockReturnValue(pendingSend.promise);

    renderShell(<p>contenuto account</p>, false);

    await user.click(
      await screen.findByRole('button', { name: shellMessages.verification.action }),
    );
    expect(await screen.findByText(shellMessages.verification.pending)).toBeInTheDocument();

    pendingSend.reject(new ApiError('server', 500));
    expect(await screen.findByRole('alert')).toHaveTextContent(shellMessages.verification.failed);
  });
});

describe('ManagementShell chrome', () => {
  it('links every management section with the active project scope', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    await screen.findByText('contenuto protetto');
    const expectedSections = [
      [shellMessages.nav.panoramica, '/dashboard'],
      [shellMessages.nav.team, '/team'],
      [shellMessages.nav.agenti, '/agents'],
      [shellMessages.nav.workspace, '/workspace'],
      [shellMessages.nav.account, '/account'],
    ] as const;
    for (const [label, path] of expectedSections) {
      expect(screen.getByRole('link', { name: label })).toHaveAttribute(
        'href',
        `${path}?company=${testCompany.id}&project=${testProject.id}`,
      );
    }
  });

  it('logs out with the shared session cleanup', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    mockedLogoutSession.mockResolvedValue('closed');
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    await screen.findByText('contenuto protetto');
    await user.click(screen.getByRole('button', { name: shellMessages.logout.action }));

    await waitFor(() => expect(mockedLogoutSession).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(navigation.replace).toHaveBeenCalledWith('/login'));
  });

  it('blocks sidebar navigation with the draft guard and releases it on confirm', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<DraftGuardedContent />);

    await screen.findByText('contenuto protetto');
    const panoramica = screen.getByRole('link', { name: shellMessages.nav.panoramica });
    expect(clickNavLink(panoramica)).toBe(true);
    expect(confirmSpy).toHaveBeenCalledWith('Perdere?');

    confirmSpy.mockReturnValue(true);
    expect(clickNavLink(panoramica)).toBe(false);
    confirmSpy.mockRestore();
  });

  it('keeps modified clicks outside the draft guard and preserves the account link', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<DraftGuardedContent />);

    await screen.findByText('contenuto protetto');
    const panoramica = screen.getByRole('link', { name: shellMessages.nav.panoramica });
    expect(clickNavLink(panoramica, { ctrlKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { metaKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { shiftKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { altKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { button: 1 })).toBe(false);
    expect(confirmSpy).not.toHaveBeenCalled();

    const account = screen.getByRole('link', { name: shellMessages.nav.account });
    expect(account).toHaveAttribute(
      'href',
      `/account?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(clickNavLink(account)).toBe(true);
    expect(confirmSpy).toHaveBeenCalledWith('Perdere?');
    confirmSpy.mockRestore();
  });

  it('blocks sidebar navigation while a mutation is pending without asking', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<DraftGuardedContent pending />);

    await screen.findByText('contenuto protetto');
    const panoramica = screen.getByRole('link', { name: shellMessages.nav.panoramica });
    expect(clickNavLink(panoramica)).toBe(true);
    expect(confirmSpy).not.toHaveBeenCalled();
    confirmSpy.mockRestore();
  });

  it('switches company and project through the scope selectors', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projectsByCompany: {
        [testCompany.id]: [[testProject, secondaryProject]],
        [secondaryCompany.id]: [[secondaryProject]],
      },
    });

    renderShell();
    await screen.findByText('contenuto protetto');

    fireEvent.change(screen.getByRole('combobox', { name: tenancyMessages.selectors.company }), {
      target: { value: secondaryCompany.id },
    });
    expect(navigation.replace).toHaveBeenCalledWith(`/dashboard?company=${secondaryCompany.id}`);

    fireEvent.change(screen.getByRole('combobox', { name: tenancyMessages.selectors.project }), {
      target: { value: secondaryProject.id },
    });
    expect(navigation.replace).toHaveBeenCalledWith(
      `/dashboard?company=${testCompany.id}&project=${secondaryProject.id}`,
    );
  });
});

describe('ManagementShell management unauthorized', () => {
  it('clears cached tenant data and sends the session to login on a management read 401', async () => {
    mockedFetchMe
      .mockResolvedValueOnce(testUser)
      .mockRejectedValue(new ApiError('unauthenticated', 401));
    setTenancyMock({ companies: { status: 401, data: { error: { type: 'unauthenticated' } } } });
    const queryClient = createTestQueryClient();
    const teamsKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    queryClient.setQueryData(teamsKey, [{ id: 'team_1' }]);

    renderWithProviders(
      <ManagementShell projectScoped={false}>
        <p>contenuto protetto</p>
      </ManagementShell>,
      { queryClient },
    );

    expect(await screen.findByText(shellMessages.sessionExpired)).toBeInTheDocument();
    await waitFor(() => expect(queryClient.getQueryData(teamsKey)).toBeUndefined());
    await waitFor(() => expect(navigation.replace).toHaveBeenCalledWith('/login'));
  });

  it('keeps the typed email verification 403 visible without clearing or redirecting', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({
      companies: { status: 403, data: { error: { type: 'email_not_verified' } } },
    });
    const queryClient = createTestQueryClient();
    const teamsKey = managementQueryKey(
      { companyId: testCompany.id, projectId: testProject.id },
      'teams',
    );
    queryClient.setQueryData(teamsKey, [{ id: 'team_1' }]);

    renderWithProviders(
      <ManagementShell>
        <p>contenuto protetto</p>
      </ManagementShell>,
      { queryClient },
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(
      commonMessages.errors.titles.emailNotVerified,
    );
    expect(queryClient.getQueryData(teamsKey)).toEqual([{ id: 'team_1' }]);
    expect(navigation.replace).not.toHaveBeenCalledWith('/login');
  });
});

describe('ResourceState', () => {
  it('renders a compact state with icon text and action', async () => {
    const user = userEvent.setup();
    const onClick = vi.fn();

    renderWithProviders(
      <ResourceState
        variant="empty"
        title="Nessun elemento"
        description="Crea il primo elemento."
        action={{ label: 'Crea', onClick }}
        compact
      />,
    );

    expect(screen.getByRole('status')).toHaveTextContent('Nessun elemento');
    await user.click(screen.getByRole('button', { name: 'Crea' }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it('announces errors as alerts while keeping the loading state polite', () => {
    const { rerender } = renderWithProviders(
      <ResourceState variant="error" title="Errore" description="Riprova." />,
    );

    expect(screen.getByRole('alert')).toHaveTextContent('Errore');

    rerender(<ResourceState variant="loading" title="Caricamento" />);
    expect(screen.getByRole('status')).toHaveAttribute('aria-busy', 'true');
    expect(screen.getByRole('status')).toHaveTextContent('Caricamento');
  });
});
