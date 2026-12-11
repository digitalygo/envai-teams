import { screen, waitFor } from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../../messages/it/settings.json';
import { CompanySettingsView } from '@/components/settings/company-settings/company-settings-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { fetchMe } from '@/lib/auth/service';
import { renderWithProviders, testCompany, testUser } from '../helpers';
import {
  fixtureInvitation,
  setCompanyInvitationMock,
  type CompanyInvitationMock,
} from '../company-invitations/fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/settings/company',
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

vi.mock('@/lib/auth/service', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/lib/auth/service')>();
  return { ...actual, fetchMe: vi.fn() };
});

const mockedFetchMe = vi.mocked(fetchMe);

const members = settingsMessages.company.members;

function companySettingsTree() {
  return (
    <ManagementShell projectScoped={false}>
      {(user) => <CompanySettingsView user={user} />}
    </ManagementShell>
  );
}

function warmQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
        staleTime: 30_000,
      },
      mutations: { retry: false },
    },
  });
}

function companiesGets(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method === 'get' && request.url === '/companies',
  );
}

function managementReads(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) =>
      request.method === 'get' &&
      (request.url.includes('/members') || request.url.includes('/invitations')),
  );
}

type DeferredGate = {
  enable: () => void;
  wait: () => Promise<void>;
  release: () => void;
};

function deferredGate(): DeferredGate {
  let release!: () => void;
  let enabled = false;
  const promise = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    enable: () => {
      enabled = true;
    },
    wait: () => (enabled ? promise : Promise.resolve()),
    release,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/settings/company';
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
});

describe('company settings warm cache navigation', () => {
  it('renders again from a warm stale cache after SPA navigation instead of loading forever', async () => {
    const companyRole: 'admin' | 'user' = 'admin';
    const mock = setCompanyInvitationMock({
      companies: () => [{ ...testCompany, role: companyRole }],
    });
    const queryClient = warmQueryClient();

    const first = renderWithProviders(companySettingsTree(), { queryClient });
    expect(await screen.findByRole('table', { name: members.listLabel })).toBeInTheDocument();
    first.unmount();
    const fetchesBefore = companiesGets(mock).length;

    renderWithProviders(companySettingsTree(), { queryClient });

    expect(await screen.findByRole('table', { name: members.listLabel })).toBeInTheDocument();
    expect(screen.getByText(members.selfBadge)).toBeInTheDocument();
    expect(screen.getByText(fixtureInvitation.email)).toBeInTheDocument();
    expect(companiesGets(mock).length).toBeGreaterThan(fetchesBefore);
  });

  it('denies protected requests on warm navigation when the cached admin role was downgraded', async () => {
    const gate = deferredGate();
    let companyRole: 'admin' | 'user' = 'admin';
    const mock = setCompanyInvitationMock({
      companies: () => [{ ...testCompany, role: companyRole }],
      companiesGate: gate.wait,
    });
    const queryClient = warmQueryClient();

    const first = renderWithProviders(companySettingsTree(), { queryClient });
    expect(await screen.findByRole('table', { name: members.listLabel })).toBeInTheDocument();
    first.unmount();
    const readsBefore = managementReads(mock).length;
    const companiesBefore = companiesGets(mock).length;

    gate.enable();
    companyRole = 'user';
    renderWithProviders(companySettingsTree(), { queryClient });

    expect(await screen.findByText(settingsMessages.company.loading)).toBeInTheDocument();
    expect(managementReads(mock)).toHaveLength(readsBefore);

    gate.release();
    expect(await screen.findByText(settingsMessages.company.accessDeniedTitle)).toBeInTheDocument();
    expect(managementReads(mock)).toHaveLength(readsBefore);
    expect(screen.queryByRole('table', { name: members.listLabel })).toBeNull();
    await waitFor(() => expect(companiesGets(mock).length).toBeGreaterThan(companiesBefore));
  });
});
