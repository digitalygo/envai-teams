import { screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../messages/it/common.json';
import { BillingBookmarkRedirect } from '@/components/settings/billing-bookmark-redirect';
import { fetchMe } from '@/lib/auth/service';
import { ProjectProvider } from '@/lib/tenancy/project-context';
import { renderWithProviders, testCompany, testProject, testUser, unverifiedUser } from './helpers';
import { billingRequests, setBillingMock } from './billing-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  pathname: '/billing',
  searchParams: new URLSearchParams(''),
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({
    replace: navigation.replace,
    push: vi.fn(),
    prefetch: vi.fn(),
    back: vi.fn(),
  }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => navigation.searchParams,
}));

vi.mock('@/lib/auth/service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/auth/service')>();
  return { ...actual, fetchMe: vi.fn() };
});

const mockedFetchMe = vi.mocked(fetchMe);

function renderRedirect(user = testUser) {
  return renderWithProviders(
    <ProjectProvider user={user} projectScoped={false}>
      <BillingBookmarkRedirect />
    </ProjectProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/billing';
  navigation.searchParams = new URLSearchParams(
    `company=${testCompany.id}&project=${testProject.id}`,
  );
  mockedFetchMe.mockResolvedValue(testUser);
});

describe('billing bookmark redirect view', () => {
  it('waits for the tenant context and redirects admins without project scope', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
    });

    renderRedirect();

    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/settings/company/billing?company=${testCompany.id}`,
      ),
    );
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(0);
  });

  it('redirects assigned users to the selected project after tenant confirmation', async () => {
    const mock = setBillingMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
    });

    renderRedirect();

    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
      ),
    );
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(0);
  });

  it('routes unverified accounts to company settings without loading tenancy', async () => {
    mockedFetchMe.mockResolvedValue(unverifiedUser);
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
    });

    renderRedirect(unverifiedUser);

    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/settings/company/billing?company=${testCompany.id}`,
      ),
    );
    expect(mock.requests.filter((request) => request.url === '/companies')).toHaveLength(0);
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(0);
  });

  it('keeps tenant read errors visible and waits for an explicit retry', async () => {
    const mock = setBillingMock({
      companies: { status: 503, data: { error: { type: 'server_error' } } },
    });

    renderRedirect();

    expect(await screen.findByRole('alert')).toHaveTextContent(
      commonMessages.errors.titles.unavailable,
    );
    expect(navigation.replace).not.toHaveBeenCalled();
    expect(billingRequests(mock.requests, '/companies')).toHaveLength(1);
  });
});
