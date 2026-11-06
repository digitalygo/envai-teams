import { screen } from '@testing-library/react';
import type { ReactElement } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import apikeysMessages from '../messages/it/apikeys.json';
import commonMessages from '../messages/it/common.json';
import loginMessages from '../messages/it/login.json';
import overviewMessages from '../messages/it/overview.json';
import shellMessages from '../messages/it/shell.json';
import tenancyMessages from '../messages/it/tenancy.json';
import RootLayout, { metadata } from '@/app/layout';
import { Providers } from '@/app/providers';
import ActivityPage from '@/app/(management)/activity/page';
import ActivityExplorePage from '@/app/(management)/activity/explore/page';
import EventsPage from '@/app/(management)/events/page';
import AccountPage from '@/app/(management)/account/page';
import ApiKeysPage from '@/app/(management)/api-keys/page';
import DashboardPage from '@/app/(management)/dashboard/page';
import LoginPage from '@/app/login/page';
import ProjectCreatePage from '@/app/(management)/projects/new/page';
import { ManagementLayout } from '@/components/shell/management-layout';
import { messages } from '@/i18n/messages';
import { fetchMe } from '@/lib/auth/service';
import { appearanceBootScript } from '@/lib/theme/appearance';
import { renderWithProviders, setTenancyMock, testCompany, testProject, testUser } from './helpers';
import { demoApiKey, setApiKeysMock } from './apikeys-fixtures';
import { setOverviewMock } from './overview-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/account',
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

function renderManagementPage(pathname: string, page: ReactElement) {
  navigation.pathname = pathname;
  return renderWithProviders(<ManagementLayout>{page}</ManagementLayout>);
}

beforeEach(() => {
  vi.clearAllMocks();
  window.localStorage.clear();
  navigation.pathname = '/account';
  navigation.searchParams = new URLSearchParams('');
  setTenancyMock();
});

describe('app pages', () => {
  it('renders the separate events route inside the authenticated project shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderManagementPage('/events', <EventsPage />);
    expect(
      await screen.findByRole('heading', { level: 1, name: messages.events.title }),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: messages.shell.nav.eventi })).toHaveAttribute(
      'href',
      `/events?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(screen.queryByRole('heading', { name: messages.activity.title })).toBeNull();
  });

  it('renders the activity route inside the existing authenticated project shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderManagementPage('/activity', <ActivityPage />);
    expect(
      await screen.findByRole('heading', { level: 1, name: messages.activity.title }),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: messages.shell.nav.attivita })).toHaveAttribute(
      'href',
      expect.stringContaining('/activity'),
    );
  });

  it('renders the dedicated analysis route within the authenticated project shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderManagementPage('/activity/explore', <ActivityExplorePage />);
    expect(
      await screen.findByRole('heading', { level: 1, name: messages.activity.exploreTitle }),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: messages.activity.backToOverview })).toHaveAttribute(
      'href',
      expect.stringContaining('/activity?'),
    );
  });

  it('renders the login page view', () => {
    renderWithProviders(<LoginPage />);

    expect(
      screen.getByRole('heading', { level: 1, name: loginMessages.title }),
    ).toBeInTheDocument();
  });

  it('renders the account page gate with the authenticated identity', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    renderManagementPage('/account', <AccountPage />);

    expect(await screen.findByText(testUser.id)).toBeInTheDocument();
  });

  it('renders the project overview page gate inside the management shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderManagementPage('/dashboard', <DashboardPage />);

    expect(
      await screen.findByRole('heading', { level: 1, name: overviewMessages.title }),
    ).toBeInTheDocument();
    expect((await screen.findAllByText(testProject.name)).length).toBeGreaterThan(0);
  });

  it('renders the project creation page form for a verified admin', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderManagementPage('/projects/new', <ProjectCreatePage />);

    expect(
      await screen.findByRole('heading', { name: tenancyMessages.createProject.title }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(tenancyMessages.createProject.name)).toBeEnabled();
    expect(screen.getByLabelText(tenancyMessages.createProject.description)).toBeEnabled();
    expect(
      screen.getByRole('button', { name: tenancyMessages.createProject.submit }),
    ).toBeEnabled();
  });

  it('renders the api keys page inside the management shell with the nav entry', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setApiKeysMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      apiKeys: [demoApiKey],
    });
    renderManagementPage('/api-keys', <ApiKeysPage />);

    expect(
      await screen.findByRole('heading', { level: 1, name: apikeysMessages.title }),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: shellMessages.nav.apikeys })).toHaveAttribute(
      'href',
      `/api-keys?company=${testCompany.id}&project=${testProject.id}`,
    );
    expect(screen.getByText(demoApiKey.name)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: apikeysMessages.create.submit })).toBeEnabled();
  });

  it('exposes the italian document metadata', () => {
    expect(metadata.title).toBe(commonMessages.meta.title);
    expect(metadata.description).toBe(commonMessages.meta.description);
  });

  it('renders the italian document shell with the appearance boot script around the app providers', () => {
    const tree = RootLayout({
      children: <p data-testid="child">child</p>,
    }) as unknown as { type: string; props: Record<string, unknown> };

    expect(tree.type).toBe('html');
    expect(tree.props.lang).toBe('it');
    const children = tree.props.children as { type: string; props: Record<string, unknown> }[];
    const head = children.find((child) => child.type === 'head');
    const body = children.find((child) => child.type === 'body');
    expect(head).toBeDefined();
    expect(body).toBeDefined();
    expect(String(body?.props.className)).toContain('bg-page');
    const script = head?.props.children as { props: Record<string, unknown> };
    const inline = script.props.dangerouslySetInnerHTML as { __html: string };
    expect(inline.__html).toBe(appearanceBootScript);
    expect(inline.__html).toContain('data-page-appearance');
  });

  it('wraps children in the intl and query providers', () => {
    renderWithProviders(
      <Providers messages={messages}>
        <p data-testid="provided">provided</p>
      </Providers>,
    );

    expect(screen.getByTestId('provided')).toBeInTheDocument();
  });
});
