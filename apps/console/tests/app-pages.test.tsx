import { screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import apikeysMessages from '../messages/it/apikeys.json';
import commonMessages from '../messages/it/common.json';
import loginMessages from '../messages/it/login.json';
import overviewMessages from '../messages/it/overview.json';
import shellMessages from '../messages/it/shell.json';
import tenancyMessages from '../messages/it/tenancy.json';
import RootLayout, { metadata } from '@/app/layout';
import { Providers } from '@/app/providers';
import ActivityPage from '@/app/activity/page';
import ActivityExplorePage from '@/app/activity/explore/page';
import EventsPage from '@/app/events/page';
import AccountPage from '@/app/account/page';
import ApiKeysPage from '@/app/api-keys/page';
import DashboardPage from '@/app/dashboard/page';
import LoginPage from '@/app/login/page';
import ProjectCreatePage from '@/app/projects/new/page';
import { messages } from '@/i18n/messages';
import { fetchMe } from '@/lib/auth/service';
import { renderWithProviders, setTenancyMock, testCompany, testProject, testUser } from './helpers';
import { demoApiKey, setApiKeysMock } from './apikeys-fixtures';
import { setOverviewMock } from './overview-fixtures';

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: vi.fn(),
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

beforeEach(() => {
  vi.clearAllMocks();
  setTenancyMock();
});

describe('app pages', () => {
  it('renders the separate events route inside the authenticated project shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderWithProviders(<EventsPage />);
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
    renderWithProviders(<ActivityPage />);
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
    renderWithProviders(<ActivityExplorePage />);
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
    renderWithProviders(<AccountPage />);

    expect(await screen.findByText(testUser.id)).toBeInTheDocument();
  });

  it('renders the project overview page gate inside the management shell', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setOverviewMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderWithProviders(<DashboardPage />);

    expect(
      await screen.findByRole('heading', { level: 1, name: overviewMessages.title }),
    ).toBeInTheDocument();
    expect((await screen.findAllByText(testProject.name)).length).toBeGreaterThan(0);
  });

  it('renders the project creation page form for a verified admin', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    setTenancyMock({ companies: [[testCompany]], projects: [[testProject]] });
    renderWithProviders(<ProjectCreatePage />);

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
    renderWithProviders(<ApiKeysPage />);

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

  it('renders the italian document shell around the app providers', () => {
    const tree = RootLayout({
      children: <p data-testid="child">child</p>,
    }) as unknown as { type: string; props: Record<string, unknown> };

    expect(tree.type).toBe('html');
    expect(tree.props.lang).toBe('it');
    const body = tree.props.children as { type: string; props: Record<string, unknown> };
    expect(body.type).toBe('body');
    expect(String(body.props.className)).toContain('bg-page');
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
