import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import shellMessages from '../messages/it/shell.json';
import tenancyMessages from '../messages/it/tenancy.json';
import { ManagementShell } from '@/components/shell/management-shell';
import { ShellUserMenu, type ShellUserMenuItem } from '@/components/shell/shell-user-menu';
import { registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { fetchMe } from '@/lib/auth/service';
import {
  renderWithProviders,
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

const triggerName = shellMessages.userMenu.trigger;

const standaloneItems: ShellUserMenuItem[] = [
  {
    kind: 'link',
    id: 'account',
    label: shellMessages.nav.account,
    href: '/account?company=cmp_1&project=prj_1',
  },
  {
    kind: 'link',
    id: 'companySettings',
    label: shellMessages.nav.companySettings,
    href: '/settings/company?company=cmp_1',
  },
  { kind: 'button', id: 'logout', label: shellMessages.logout.action },
];

function renderShell(children: ReactNode, projectScoped = true) {
  return renderWithProviders(
    <ManagementShell projectScoped={projectScoped}>{children}</ManagementShell>,
  );
}

async function openUserMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: triggerName }));
  return screen.getByRole('menu', { name: triggerName });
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

describe('ShellUserMenu component behavior', () => {
  it('exposes the trigger and menu with the exact accessible name and native items', async () => {
    const user = userEvent.setup();
    render(
      <ShellUserMenu label={triggerName} resetKey="user:scope" items={standaloneItems}>
        <span>Profilo</span>
      </ShellUserMenu>,
    );

    const trigger = screen.getByRole('button', { name: triggerName });
    expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    expect(trigger).not.toHaveAttribute('aria-controls');

    await user.click(trigger);
    const menu = screen.getByRole('menu', { name: triggerName });
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    expect(trigger).toHaveAttribute('aria-controls', menu.id);
    expect(menu).toHaveAttribute('aria-orientation', 'vertical');

    const account = within(menu).getByRole('menuitem', { name: shellMessages.nav.account });
    expect(account.tagName).toBe('A');
    expect(account).toHaveAttribute('href', '/account?company=cmp_1&project=prj_1');
    const companySettings = within(menu).getByRole('menuitem', {
      name: shellMessages.nav.companySettings,
    });
    expect(companySettings.tagName).toBe('A');
    const logout = within(menu).getByRole('menuitem', { name: shellMessages.logout.action });
    expect(logout.tagName).toBe('BUTTON');
    expect(logout).toHaveAttribute('type', 'button');
    expect(account).toHaveFocus();
    expect(account).toHaveClass('min-h-11', 'focus-visible:ring-accent');
    expect(trigger).toHaveClass('min-h-11', 'focus-visible:ring-accent');
  });

  it('moves focus with arrow keys, Home and End, and restores the trigger on Escape', async () => {
    const user = userEvent.setup();
    render(
      <ShellUserMenu label={triggerName} resetKey="user:scope" items={standaloneItems}>
        <span>Profilo</span>
      </ShellUserMenu>,
    );

    const trigger = screen.getByRole('button', { name: triggerName });
    await user.click(trigger);
    const menu = screen.getByRole('menu', { name: triggerName });
    const items = within(menu).getAllByRole('menuitem');
    expect(items[0]).toHaveFocus();

    await user.keyboard('{ArrowDown}');
    expect(items[1]).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(items[2]).toHaveFocus();
    await user.keyboard('{ArrowDown}');
    expect(items[0]).toHaveFocus();
    await user.keyboard('{ArrowUp}');
    expect(items[2]).toHaveFocus();
    await user.keyboard('{End}');
    expect(items[2]).toHaveFocus();
    await user.keyboard('{Home}');
    expect(items[0]).toHaveFocus();

    await user.keyboard('{Escape}');
    expect(screen.queryByRole('menu', { name: triggerName })).toBeNull();
    expect(trigger).toHaveFocus();
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
  });

  it('exits with Tab to the focusable after the menu and returns with Shift+Tab to the trigger', async () => {
    const user = userEvent.setup();
    render(
      <>
        <ShellUserMenu label={triggerName} resetKey="user:scope" items={standaloneItems}>
          <span>Profilo</span>
        </ShellUserMenu>
        <button type="button">Widget successivo</button>
      </>,
    );

    const trigger = screen.getByRole('button', { name: triggerName });
    const outside = screen.getByRole('button', { name: 'Widget successivo' });

    await user.click(trigger);
    expect(
      within(screen.getByRole('menu', { name: triggerName })).getAllByRole('menuitem')[0],
    ).toHaveFocus();
    await user.keyboard('{Tab}');
    expect(screen.queryByRole('menu', { name: triggerName })).toBeNull();
    expect(outside).toHaveFocus();

    await user.click(trigger);
    expect(
      within(screen.getByRole('menu', { name: triggerName })).getAllByRole('menuitem')[0],
    ).toHaveFocus();
    await user.keyboard('{Shift>}{Tab}{/Shift}');
    expect(screen.queryByRole('menu', { name: triggerName })).toBeNull();
    expect(trigger).toHaveFocus();
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
  });

  it('closes on an outside pointer press without restoring the trigger focus', async () => {
    const user = userEvent.setup();
    render(
      <>
        <p>contenuto esterno</p>
        <ShellUserMenu label={triggerName} resetKey="user:scope" items={standaloneItems}>
          <span>Profilo</span>
        </ShellUserMenu>
      </>,
    );

    const trigger = screen.getByRole('button', { name: triggerName });
    await user.click(trigger);
    expect(screen.getByRole('menu', { name: triggerName })).toBeInTheDocument();

    await user.click(screen.getByText('contenuto esterno'));
    expect(screen.queryByRole('menu', { name: triggerName })).toBeNull();
    expect(trigger).not.toHaveFocus();
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
  });

  it('applies the navigation guard to link items and keeps the menu interactions guarded', async () => {
    const user = userEvent.setup();
    render(
      <ShellUserMenu label={triggerName} resetKey="user:scope" items={standaloneItems}>
        <span>Profilo</span>
      </ShellUserMenu>,
    );

    await user.click(screen.getByRole('button', { name: triggerName }));
    const menu = screen.getByRole('menu', { name: triggerName });
    const account = within(menu).getByRole('menuitem', { name: shellMessages.nav.account });
    expect(account).toHaveAttribute('href', '/account?company=cmp_1&project=prj_1');

    const blocking = registerNavigationGuard({ pending: false, confirmLeave: () => false });
    expect(clickNavLink(account)).toBe(true);
    blocking();

    const allowing = registerNavigationGuard({ pending: false, confirmLeave: () => true });
    expect(clickNavLink(account)).toBe(false);
    allowing();
  });

  it('activates button items and keeps disabled busy items inert', async () => {
    const user = userEvent.setup();
    const onActivate = vi.fn();
    const { rerender } = render(
      <ShellUserMenu
        label={triggerName}
        resetKey="user:scope"
        items={[
          {
            kind: 'button',
            id: 'logout',
            label: shellMessages.logout.action,
            disabled: true,
            busy: true,
            onActivate,
          },
        ]}
      >
        <span>Profilo</span>
      </ShellUserMenu>,
    );

    await user.click(screen.getByRole('button', { name: triggerName }));
    const logout = screen.getByRole('menuitem', { name: shellMessages.logout.action });
    expect(logout).toBeDisabled();
    expect(logout).toHaveAttribute('aria-busy', 'true');
    await user.click(logout);
    expect(onActivate).not.toHaveBeenCalled();

    rerender(
      <ShellUserMenu
        label={triggerName}
        resetKey="user:scope"
        items={[{ kind: 'button', id: 'logout', label: shellMessages.logout.action, onActivate }]}
      >
        <span>Profilo</span>
      </ShellUserMenu>,
    );
    const enabled = screen.getByRole('menuitem', { name: shellMessages.logout.action });
    await user.click(enabled);
    expect(onActivate).toHaveBeenCalledTimes(1);
  });

  it('closes a previously opened menu when the reset key changes', async () => {
    const user = userEvent.setup();
    const { rerender } = render(
      <ShellUserMenu label={triggerName} resetKey="user:company-1" items={standaloneItems}>
        <span>Profilo</span>
      </ShellUserMenu>,
    );

    await user.click(screen.getByRole('button', { name: triggerName }));
    expect(screen.getByRole('menu', { name: triggerName })).toBeInTheDocument();

    rerender(
      <ShellUserMenu label={triggerName} resetKey="user:company-2" items={standaloneItems}>
        <span>Profilo</span>
      </ShellUserMenu>,
    );
    expect(screen.queryByRole('menu', { name: triggerName })).toBeNull();
  });
});

describe('ShellUserMenu authorization and scoping', () => {
  it('shows company items to verified company admins in the menu and the primary nav', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<p>contenuto protetto</p>);
    await screen.findByText('contenuto protetto');

    const menu = await openUserMenu(user);
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: shellMessages.nav.fatturazione })).toHaveAttribute(
      'href',
      `/settings/company/billing?company=${testCompany.id}`,
    );
  });

  it('hides company items from company users in the menu and the primary nav', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
    });

    renderShell(<p>contenuto protetto</p>);
    await screen.findByText('contenuto protetto');

    const menu = await openUserMenu(user);
    expect(
      within(menu).queryByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toBeNull();
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.nav.account }),
    ).toBeInTheDocument();
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.logout.action }),
    ).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: shellMessages.nav.fatturazione })).toBeNull();
    const primaryNav = screen.getByRole('navigation', { name: shellMessages.nav.label });
    expect(within(primaryNav).queryByText(shellMessages.nav.companyLabel)).toBeNull();
  });

  it('shows company items to super admins regardless of the company role', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue({ ...testUser, is_super_admin: true });
    setTenancyMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
    });

    renderShell(<p>contenuto protetto</p>);
    await screen.findByText('contenuto protetto');

    const menu = await openUserMenu(user);
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: shellMessages.nav.fatturazione })).toBeInTheDocument();
  });

  it('hides company items from unverified accounts', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<p>contenuto account</p>, false);
    await screen.findByText(shellMessages.verification.title);

    const menu = await openUserMenu(user);
    expect(
      within(menu).queryByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toBeNull();
    expect(screen.queryByRole('link', { name: shellMessages.nav.fatturazione })).toBeNull();
  });

  it('hides company items when the requested company is unknown', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    navigation.searchParams = new URLSearchParams('company=cmp_scomparsa');
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });

    renderShell(<p>contenuto protetto</p>);
    await screen.findByText(tenancyMessages.states.companyNotFoundTitle);

    const menu = await openUserMenu(user);
    expect(
      within(menu).queryByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toBeNull();
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.logout.action }),
    ).toBeInTheDocument();
  });

  it('keeps the account and company settings links scoped without any project', async () => {
    const user = userEvent.setup();
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[]] });

    renderShell(<p>stato senza progetti</p>);
    await screen.findByText(tenancyMessages.states.noProjectsTitle);

    const menu = await openUserMenu(user);
    expect(within(menu).getByRole('menuitem', { name: shellMessages.nav.account })).toHaveAttribute(
      'href',
      `/account?company=${testCompany.id}`,
    );
    expect(
      within(menu).getByRole('menuitem', { name: shellMessages.nav.companySettings }),
    ).toHaveAttribute('href', `/settings/company?company=${testCompany.id}`);
    expect(screen.getByRole('link', { name: shellMessages.nav.fatturazione })).toHaveAttribute(
      'href',
      `/settings/company/billing?company=${testCompany.id}`,
    );
  });
});
