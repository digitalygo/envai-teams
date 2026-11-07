import { screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import registrationMessages from '../messages/it/registration.json';
import settingsMessages from '../messages/it/settings.json';
import InvitationAcceptPage from '@/app/invitations/accept/page';
import RegisterPage from '@/app/register/page';
import CompanySettingsPage from '@/app/(management)/settings/company/page';
import { ManagementLayout } from '@/components/shell/management-layout';
import { ApiError } from '@/lib/api/errors';
import { fetchMe } from '@/lib/auth/service';
import { renderWithProviders, testUser } from './helpers';
import { fixtureInvitation, setCompanyInvitationMock } from './company-invitations/fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/register',
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: navigation.push,
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => new URLSearchParams(''),
}));

vi.mock('@/lib/auth/service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/auth/service')>();
  return { ...actual, fetchMe: vi.fn() };
});

const mockedFetchMe = vi.mocked(fetchMe);

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/register';
  window.history.replaceState(null, '', '/console');
});

describe('page route wrappers', () => {
  it('invokes the registration route wrapper with the company registration form', async () => {
    mockedFetchMe.mockRejectedValue(new ApiError('unauthenticated', 401));

    renderWithProviders(<RegisterPage />);

    expect(
      await screen.findByRole('heading', { level: 1, name: registrationMessages.title }),
    ).toBeInTheDocument();
    expect(
      screen.getByLabelText(registrationMessages.fields.companyName.label),
    ).toBeInTheDocument();
  });

  it('invokes the invitation acceptance route wrapper with the missing invite state', async () => {
    navigation.pathname = '/invitations/accept';
    window.history.replaceState(null, '', '/console/invitations/accept/');

    renderWithProviders(<InvitationAcceptPage />);

    expect(await screen.findByRole('alert')).toHaveTextContent(
      registrationMessages.invite.missing.body,
    );
    expect(
      screen.getByRole('link', { name: registrationMessages.invite.missing.login }),
    ).toHaveAttribute('href', '/login');
  });

  it('invokes the company settings route wrapper for an admin company without projects', async () => {
    navigation.pathname = '/settings/company';
    mockedFetchMe.mockResolvedValue(testUser);
    setCompanyInvitationMock({ projects: [[]] });

    renderWithProviders(
      <ManagementLayout>
        <CompanySettingsPage />
      </ManagementLayout>,
    );

    expect(
      await screen.findByRole('heading', { level: 1, name: settingsMessages.company.title }),
    ).toBeInTheDocument();
    expect(await screen.findByText(fixtureInvitation.email)).toBeInTheDocument();
    expect(screen.queryByText(/nessun progetto/i)).toBeNull();
  });
});
