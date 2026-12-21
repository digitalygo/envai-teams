import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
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
import { appearancePreferenceValues, appearanceStorageKey } from '@/lib/theme/appearance';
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
  window.localStorage.clear();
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

describe('ManagementShell appearance', () => {
  it('switches both ways with pointer and keyboard without resetting content and persists the manual theme', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    const user = userEvent.setup();
    const { container } = renderShell(
      <>
        <input aria-label="Bozza da conservare" defaultValue="" />
        <dialog open>Dialogo nel tema</dialog>
      </>,
      false,
    );
    const toggle = await screen.findByRole('switch', { name: shellMessages.theme.darkLabel });
    const root = container.querySelector('[data-console-theme]');
    const storage = vi.spyOn(Storage.prototype, 'setItem');

    expect(root).toHaveAttribute('data-console-theme', 'dark');
    expect(toggle).toBeChecked();
    expect(toggle).toHaveAttribute('title', shellMessages.theme.switchToLight);
    expect(toggle).toHaveAttribute('type', 'button');
    expect(toggle).toHaveClass('size-11', 'focus-visible:ring-accent');
    await user.type(screen.getByLabelText('Bozza da conservare'), 'Non perdere questa bozza');
    await user.click(toggle);

    expect(root).toHaveAttribute('data-console-theme', 'light');
    expect(toggle).not.toBeChecked();
    expect(toggle).toHaveAttribute('title', shellMessages.theme.switchToDark);
    expect(screen.getByRole('dialog').closest('[data-console-theme]')).toBe(root);
    expect(screen.getByLabelText('Bozza da conservare')).toHaveValue('Non perdere questa bozza');

    await user.keyboard('{Enter}');
    expect(root).toHaveAttribute('data-console-theme', 'dark');
    await user.keyboard(' ');
    expect(root).toHaveAttribute('data-console-theme', 'light');
    expect(toggle).toHaveFocus();
    expect(screen.getByLabelText('Bozza da conservare')).toHaveValue('Non perdere questa bozza');
    expect(navigation.push).not.toHaveBeenCalled();
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(storage.mock.calls.length).toBeGreaterThan(0);
    for (const [key, value] of storage.mock.calls) {
      expect(key).toBe(appearanceStorageKey);
      expect(appearancePreferenceValues).toContain(value);
    }
    expect(window.localStorage.getItem(appearanceStorageKey)).toBe('light');
    storage.mockRestore();
  });

  it('retains the manual appearance on ordinary rerenders and restores it on a fresh shell mount', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    const user = userEvent.setup();
    const { rerender, unmount } = renderShell(<p>Prima schermata</p>, false);
    await user.click(await screen.findByRole('switch', { name: shellMessages.theme.darkLabel }));
    rerender(
      <ManagementShell projectScoped={false}>
        <p>Schermata aggiornata</p>
      </ManagementShell>,
    );
    expect(screen.getByRole('switch', { name: shellMessages.theme.darkLabel })).not.toBeChecked();
    expect(
      screen.getByText('Schermata aggiornata').closest('[data-console-theme]'),
    ).toHaveAttribute('data-console-theme', 'light');
    unmount();
    renderShell(<p>Nuova sessione locale</p>, false);
    expect(
      await screen.findByRole('switch', { name: shellMessages.theme.darkLabel }),
    ).not.toBeChecked();
    expect(
      screen.getByText('Nuova sessione locale').closest('[data-console-theme]'),
    ).toHaveAttribute('data-console-theme', 'light');
    await user.click(screen.getByRole('button', { name: shellMessages.theme.systemLabel }));
    expect(
      screen.getByText('Nuova sessione locale').closest('[data-console-theme]'),
    ).toHaveAttribute('data-console-theme', 'dark');
  });
});

describe('ManagementShell system appearance', () => {
  it('follows light and dark system changes, allows a local override, and restores automatic mode', async () => {
    let dark = false;
    const listeners = new Set<() => void>();
    const remove = vi.fn((_event: string, callback: () => void) => listeners.delete(callback));
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        matches: dark,
        addEventListener: (_event: string, callback: () => void) => listeners.add(callback),
        removeEventListener: remove,
      })),
    );
    try {
      mockedFetchMe.mockResolvedValue(testUser);
      const { container, unmount } = renderShell(
        <input aria-label="Bozza tema" defaultValue="salva" />,
        false,
      );
      const toggle = await screen.findByRole('switch', { name: shellMessages.theme.darkLabel });
      const automatic = screen.getByRole('button', { name: shellMessages.theme.systemLabel });
      const root = container.querySelector('[data-console-theme]');
      const storage = vi.spyOn(Storage.prototype, 'setItem');
      expect(root).toHaveAttribute('data-console-theme', 'light');
      expect(automatic).toHaveAttribute('aria-pressed', 'true');
      act(() => {
        dark = true;
        listeners.forEach((listener) => listener());
      });
      expect(root).toHaveAttribute('data-console-theme', 'dark');
      expect(storage).not.toHaveBeenCalled();
      await userEvent.click(toggle);
      expect(automatic).toHaveAttribute('aria-pressed', 'false');
      expect(storage).toHaveBeenCalledWith(appearanceStorageKey, 'light');
      expect(window.localStorage.getItem(appearanceStorageKey)).toBe('light');
      act(() => {
        dark = false;
        listeners.forEach((listener) => listener());
        dark = true;
        listeners.forEach((listener) => listener());
      });
      expect(root).toHaveAttribute('data-console-theme', 'light');
      await userEvent.click(automatic);
      expect(root).toHaveAttribute('data-console-theme', 'dark');
      expect(window.localStorage.getItem(appearanceStorageKey)).toBe('system');
      expect(screen.getByLabelText('Bozza tema')).toHaveValue('salva');
      act(() => {
        dark = false;
        listeners.forEach((listener) => listener());
      });
      expect(root).toHaveAttribute('data-console-theme', 'light');
      storage.mockRestore();
      unmount();
      expect(remove).toHaveBeenCalled();
      expect(listeners.size).toBe(0);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});

describe('ManagementShell navigation revalidation', () => {
  it('revalidates the session in the background on pathname navigation and keeps the shell mounted', async () => {
    mockedFetchMe.mockResolvedValueOnce(testUser);
    const second = deferred<typeof testUser>();
    mockedFetchMe.mockReturnValueOnce(second.promise);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { rerender } = renderShell(<p>contenuto protetto</p>, false);
    await screen.findByText('contenuto protetto');
    const sidebar = screen.getByRole('complementary');
    const root = sidebar.parentElement;

    navigation.pathname = '/agents';
    rerender(
      <ManagementShell projectScoped={false}>
        <p>contenuto aggiornato</p>
      </ManagementShell>,
    );

    await waitFor(() => expect(mockedFetchMe).toHaveBeenCalledTimes(2));
    expect(screen.getByText('contenuto aggiornato')).toBeInTheDocument();
    expect(screen.queryByText(commonMessages.status.loading)).not.toBeInTheDocument();
    expect(screen.getByRole('complementary')).toBe(sidebar);
    expect(screen.getByRole('complementary').parentElement).toBe(root);

    second.resolve(testUser);
    expect(await screen.findByText('contenuto aggiornato')).toBeInTheDocument();
    expect(screen.getByRole('complementary')).toBe(sidebar);
  });

  it('clears the session and sends the visitor to login when navigation revalidation rejects it', async () => {
    mockedFetchMe
      .mockResolvedValueOnce(testUser)
      .mockRejectedValueOnce(new ApiError('unauthenticated', 401));
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    const { queryClient, rerender } = renderShell(<p>contenuto protetto</p>, false);
    await screen.findByText('contenuto protetto');

    navigation.pathname = '/agents';
    rerender(
      <ManagementShell projectScoped={false}>
        <p>contenuto aggiornato</p>
      </ManagementShell>,
    );

    expect(await screen.findByText(shellMessages.sessionExpired)).toBeInTheDocument();
    await waitFor(() => expect(navigation.replace).toHaveBeenCalledWith('/login'));
    await waitFor(() => expect(queryClient.getQueryData(sessionQueryKey)).toBeUndefined());
    expect(mockedFetchMe).toHaveBeenCalledTimes(2);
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
  it('scopes project settings to both ids and billing to the company only', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    await screen.findByText('contenuto protetto');
    const expectedProjectSections = [
      [shellMessages.nav.panoramica, '/dashboard'],
      [shellMessages.nav.attivita, '/activity'],
      [shellMessages.nav.eventi, '/events'],
      [shellMessages.nav.team, '/team'],
      [shellMessages.nav.agenti, '/agents'],
      [shellMessages.nav.modelli, '/models'],
      [shellMessages.nav.skills, '/skills'],
      [shellMessages.nav.workspace, '/workspace'],
      [shellMessages.nav.apikeys, '/api-keys'],
      [shellMessages.nav.projectSettings, '/settings/project'],
    ] as const;
    for (const [label, path] of expectedProjectSections) {
      expect(screen.getByRole('link', { name: label })).toHaveAttribute(
        'href',
        `${path}?company=${testCompany.id}&project=${testProject.id}`,
      );
    }
    expect(screen.getByRole('link', { name: shellMessages.nav.fatturazione })).toHaveAttribute(
      'href',
      `/settings/company/billing?company=${testCompany.id}`,
    );
    const nav = screen.getByRole('navigation', { name: shellMessages.nav.label });
    expect(within(nav).queryByRole('link', { name: shellMessages.nav.account })).toBeNull();
    expect(within(nav).queryByRole('link', { name: shellMessages.nav.companySettings })).toBeNull();

    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    const menu = screen.getByRole('menu', { name: shellMessages.userMenu.trigger });
    expect(within(menu).getByRole('menuitem', { name: shellMessages.nav.account })).toHaveAttribute(
      'href',
      `/account?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toHaveAttribute('href', `/settings/company?company=${testCompany.id}`);
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.logout.action }),
    ).toHaveAttribute('type', 'button');
  });

  it('places the user card with its menu trigger after navigation at the bottom of the scoped dark sidebar', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderShell();
    await screen.findByText('contenuto protetto');

    const sidebar = screen.getByRole('complementary');
    const card = within(sidebar).getByRole('region', { name: shellMessages.userCardLabel });
    expect(sidebar.lastElementChild).toBe(card);
    expect(card).toHaveClass('lg:mt-auto');
    expect(within(card).getByText(testUser.name)).toHaveAttribute('title', testUser.name);
    expect(within(card).getByText(testUser.email)).toHaveClass('truncate');
    const trigger = within(card).getByRole('button', { name: shellMessages.userMenu.trigger });
    expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    expect(trigger).toHaveClass('min-h-11', 'focus-visible:ring-accent');
    expect(screen.queryByRole('menuitem', { name: shellMessages.logout.action })).toBeNull();
    await user.click(trigger);
    const menu = screen.getByRole('menu', { name: shellMessages.userMenu.trigger });
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    expect(trigger).toHaveAttribute('aria-controls', menu.id);
    expect(within(menu).getByRole('menuitem', { name: shellMessages.logout.action })).toHaveClass(
      'min-h-11',
    );
    const header = screen.getByRole('banner');
    expect(within(header).queryByText(testUser.name)).toBeNull();
    expect(
      within(header).queryByRole('button', { name: shellMessages.userMenu.trigger }),
    ).toBeNull();
    expect(within(header).getAllByRole('combobox')).toHaveLength(2);
    expect(sidebar.parentElement).toHaveAttribute('data-console-theme', 'dark');
  });

  it('announces pending and failed sidebar logout and supports a safe retry', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    const pending = deferred<'closed'>();
    mockedLogoutSession.mockReturnValueOnce(pending.promise).mockResolvedValue('closed');
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderShell();
    await screen.findByText('contenuto protetto');
    navigation.replace.mockClear();

    const card = screen.getByRole('region', { name: shellMessages.userCardLabel });
    await user.click(within(card).getByRole('button', { name: shellMessages.userMenu.trigger }));
    const logout = within(card).getByRole('menuitem', { name: shellMessages.logout.action });
    await user.click(logout);
    await user.click(logout);
    expect(mockedLogoutSession).toHaveBeenCalledTimes(1);
    expect(logout).toBeDisabled();
    expect(logout).toHaveAttribute('aria-busy', 'true');
    expect(within(card).getByRole('status')).toHaveTextContent(shellMessages.logout.pending);

    pending.reject(new ApiError('server', 500));
    expect(await within(card).findByRole('alert')).toHaveTextContent(shellMessages.logout.failed);
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(logout).toBeEnabled();
    expect(within(card).getByText(testUser.name)).toBeInTheDocument();
    await user.click(logout);
    await waitFor(() => expect(mockedLogoutSession).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(navigation.replace).toHaveBeenCalledWith('/login'));
  });

  it('logs out with the shared session cleanup', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    mockedLogoutSession.mockResolvedValue('closed');
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell();

    await screen.findByText('contenuto protetto');
    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    await user.click(screen.getByRole('menuitem', { name: shellMessages.logout.action }));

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

  it('keeps modified clicks outside the draft guard and preserves the account menu link', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    const user = userEvent.setup();

    renderShell(<DraftGuardedContent />);

    await screen.findByText('contenuto protetto');
    const panoramica = screen.getByRole('link', { name: shellMessages.nav.panoramica });
    expect(clickNavLink(panoramica, { ctrlKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { metaKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { shiftKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { altKey: true })).toBe(false);
    expect(clickNavLink(panoramica, { button: 1 })).toBe(false);
    expect(confirmSpy).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: shellMessages.userMenu.trigger }));
    const menu = screen.getByRole('menu', { name: shellMessages.userMenu.trigger });
    const account = within(menu).getByRole('menuitem', { name: shellMessages.nav.account });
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

describe('ManagementShell navigation accessibility', () => {
  it('keeps the native context controls in the header without duplicate sidebar controls', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderShell();
    await screen.findByText('contenuto protetto');

    const header = screen.getByRole('banner');
    const company = within(header).getByRole('combobox', {
      name: tenancyMessages.selectors.company,
    });
    const project = within(header).getByRole('combobox', {
      name: tenancyMessages.selectors.project,
    });
    expect(screen.getAllByRole('combobox')).toHaveLength(2);
    expect(within(screen.getByRole('complementary')).queryByRole('combobox')).toBeNull();
    expect(company).toHaveValue(testCompany.id);
    expect(project).toHaveValue(testProject.id);
    expect(company).toHaveAttribute('title', testCompany.name);
    expect(project).toHaveAttribute('title', testProject.name);
    expect(company.closest('label')).toHaveClass('h-11', 'focus-within:ring-2');
    expect(project.closest('label')).toHaveClass('h-11', 'focus-within:ring-2');

    company.focus();
    await user.tab();
    expect(project).toHaveFocus();
    await user.tab({ shift: true });
    expect(company).toHaveFocus();
    expect(company).toHaveValue(testCompany.id);
    expect(project).toHaveValue(testProject.id);
  });

  it('keeps the selected header labels when a dirty context change is canceled', async () => {
    const user = userEvent.setup();
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projects: [[testProject, secondaryProject]],
    });
    renderShell(<DraftGuardedContent />);
    await screen.findByText('contenuto protetto');
    navigation.replace.mockClear();

    const company = screen.getByRole('combobox', { name: tenancyMessages.selectors.company });
    const project = screen.getByRole('combobox', { name: tenancyMessages.selectors.project });
    await user.selectOptions(company, secondaryCompany.id);
    await user.selectOptions(project, secondaryProject.id);

    expect(confirmSpy).toHaveBeenCalledTimes(2);
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(company).toHaveValue(testCompany.id);
    expect(project).toHaveValue(testProject.id);
    expect(company).toHaveAttribute('title', testCompany.name);
    expect(project).toHaveAttribute('title', testProject.name);

    confirmSpy.mockReturnValue(true);
    await user.selectOptions(project, secondaryProject.id);
    expect(navigation.replace).toHaveBeenCalledWith(
      `/dashboard?company=${testCompany.id}&project=${secondaryProject.id}`,
    );
    confirmSpy.mockRestore();
  });

  it('blocks header selectors and project creation while a mutation is pending', async () => {
    const user = userEvent.setup();
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true);
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({
      companies: [[testCompany, secondaryCompany]],
      projects: [[testProject, secondaryProject]],
    });
    renderShell(<DraftGuardedContent pending />);
    await screen.findByText('contenuto protetto');
    navigation.replace.mockClear();

    await user.selectOptions(
      screen.getByRole('combobox', { name: tenancyMessages.selectors.company }),
      secondaryCompany.id,
    );
    await user.selectOptions(
      screen.getByRole('combobox', { name: tenancyMessages.selectors.project }),
      secondaryProject.id,
    );
    const create = within(screen.getByRole('banner')).getByRole('link', {
      name: tenancyMessages.createProject.action,
    });
    expect(clickNavLink(create)).toBe(true);
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(confirmSpy).not.toHaveBeenCalled();
    confirmSpy.mockRestore();
  });

  it('keeps missing context placeholders distinct and disables empty native selectors', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    renderShell(<p>contenuto account</p>, false);
    await screen.findByText('contenuto account');

    const company = screen.getByRole('combobox', { name: tenancyMessages.selectors.company });
    const project = screen.getByRole('combobox', { name: tenancyMessages.selectors.project });
    expect(company).toBeDisabled();
    expect(project).toBeDisabled();
    expect(company).toHaveValue('');
    expect(project).toHaveValue('');
    expect(company).toHaveAttribute('title', tenancyMessages.selectors.companyPlaceholder);
    expect(project).toHaveAttribute('title', tenancyMessages.selectors.projectPlaceholder);
  });

  it('marks the dedicated events menu item active and preserves confirmed project scope', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    navigation.pathname = '/console/events/';
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderShell();
    await screen.findByText('contenuto protetto');

    const menu = await screen.findByRole('navigation', { name: shellMessages.nav.label });
    const events = within(menu).getByRole('link', { name: shellMessages.nav.eventi });
    expect(events).toHaveAttribute('aria-current', 'page');
    expect(events).toHaveAttribute(
      'href',
      `/events?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(
      within(menu).getByRole('link', { name: shellMessages.nav.attivita }),
    ).not.toHaveAttribute('aria-current');
  });

  it('keeps Activity active inside the dedicated exploration route', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    navigation.pathname = '/console/activity/explore/';
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderShell();
    await screen.findByText('contenuto protetto');
    const menu = await screen.findByRole('navigation', { name: shellMessages.nav.label });
    expect(within(menu).getByRole('link', { name: shellMessages.nav.attivita })).toHaveAttribute(
      'aria-current',
      'page',
    );
    expect(within(menu).getByRole('link', { name: shellMessages.nav.eventi })).not.toHaveAttribute(
      'aria-current',
    );
  });

  it('provides an active navigation target and a keyboard destination beyond the shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderShell();

    const navigation = await screen.findByRole('navigation', { name: shellMessages.nav.label });
    await within(navigation).findByRole('link', { name: shellMessages.nav.fatturazione });
    const links = within(navigation).getAllByRole('link');
    expect(links).toHaveLength(13);
    expect(
      within(navigation).getByRole('link', { name: shellMessages.nav.chiamate }),
    ).toBeVisible();
    expect(within(navigation).queryByText('Progetto', { exact: true })).toBeNull();
    expect(
      within(navigation).getByRole('link', { name: shellMessages.nav.immagini }),
    ).toBeInTheDocument();
    expect(
      within(navigation).getByRole('link', { name: shellMessages.nav.panoramica }),
    ).toHaveAttribute('aria-current', 'page');
    for (const link of links) {
      expect(link).toHaveClass('min-h-11');
      expect(link.querySelector('svg')).toHaveAttribute('aria-hidden', 'true');
      expect(link.querySelector('svg')).toHaveAttribute('stroke-width', '1.5');
      expect(link).toHaveClass('font-normal');
    }
    const skip = screen.getByRole('link', { name: shellMessages.skipToContent });
    expect(skip).toHaveAttribute('href', '#console-content');
    expect(screen.getByRole('main')).toHaveAttribute('id', 'console-content');
    expect(screen.getByRole('main')).toHaveAttribute('tabindex', '-1');
  });
});
