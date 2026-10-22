import { screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import loginMessages from '../messages/it/login.json';
import RootLayout, { metadata } from '@/app/layout';
import { Providers } from '@/app/providers';
import DashboardPage from '@/app/dashboard/page';
import LoginPage from '@/app/login/page';
import { messages } from '@/i18n/messages';
import { fetchMe } from '@/lib/auth/service';
import { renderWithProviders, testUser } from './helpers';

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: vi.fn(),
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
}));

vi.mock('@/lib/auth/service', () => ({
  fetchMe: vi.fn(),
  login: vi.fn(),
  logoutSession: vi.fn(),
}));

const mockedFetchMe = vi.mocked(fetchMe);

beforeEach(() => {
  vi.clearAllMocks();
});

describe('app pages', () => {
  it('renders the login page view', () => {
    renderWithProviders(<LoginPage />);

    expect(
      screen.getByRole('heading', { level: 1, name: loginMessages.title }),
    ).toBeInTheDocument();
  });

  it('renders the dashboard page gate', async () => {
    mockedFetchMe.mockResolvedValue(testUser);
    renderWithProviders(<DashboardPage />);

    expect(await screen.findByText(testUser.id)).toBeInTheDocument();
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
