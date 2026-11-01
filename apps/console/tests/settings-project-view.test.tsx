import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import settingsMessages from '../messages/it/settings.json';
import { ProjectSettingsView } from '@/components/settings/project-settings-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { fetchMe } from '@/lib/auth/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { renderWithProviders, testCompany, testProject, testUser } from './helpers';
import {
  billingRequests,
  fixtureSpendLimit,
  setBillingMock,
  type BillingMockApi,
} from './billing-fixtures';

const navigation = vi.hoisted(() => ({
  replace: vi.fn(),
  push: vi.fn(),
  pathname: '/settings/project',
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

function renderProjectSettings() {
  return renderWithProviders(
    <ManagementShell>
      <ProjectSettingsView />
    </ManagementShell>,
  );
}

function projectLimitReads(mock: BillingMockApi) {
  return billingRequests(mock.requests, `/projects/${testProject.id}/spend-limit`).filter(
    (request) => request.method === 'get',
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/settings/project';
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
});

describe('project settings view', () => {
  it('loads only the selected project cap and keeps the project scope in the url', async () => {
    const mock = setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      projectLimits: { [testProject.id]: fixtureSpendLimit() },
    });

    renderProjectSettings();

    expect(
      await screen.findByRole('heading', { level: 1, name: settingsMessages.project.title }),
    ).toBeInTheDocument();
    expect(await screen.findByText('50,00 €')).toBeInTheDocument();
    expect(
      screen.getByRole('heading', { level: 2, name: settingsMessages.project.limitTitle }),
    ).toBeInTheDocument();
    expect(projectLimitReads(mock)).toHaveLength(1);
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(0);
    expect(billingRequests(mock.requests, '/api-keys')).toHaveLength(0);
    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
      ),
    );
  });

  it('uses the server can_manage value for assigned users', async () => {
    const mock = setBillingMock({
      companies: [[{ ...testCompany, role: 'user' }]],
      projects: [[testProject]],
      projectLimits: {
        [testProject.id]: fixtureSpendLimit({ can_manage: false }),
      },
    });

    renderProjectSettings();

    expect(await screen.findByText(billingMessages.limits.readOnlyNote)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: billingMessages.limits.editAction })).toBeNull();
    expect(projectLimitReads(mock)).toHaveLength(1);
    expect(billingRequests(mock.requests, '/billing/wallet')).toHaveLength(0);
  });

  it('protects a changed cap draft from navigation and restores it on cancel', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    setBillingMock({
      companies: [[testCompany]],
      projects: [[testProject]],
      projectLimits: { [testProject.id]: fixtureSpendLimit() },
    });

    renderProjectSettings();

    await userEvent.click(
      await screen.findByRole('button', { name: billingMessages.limits.editAction }),
    );
    const amount = screen.getByLabelText(billingMessages.limits.amountLabel);
    await userEvent.clear(amount);
    await userEvent.type(amount, '99');

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirmSpy).toHaveBeenCalledWith(billingMessages.limits.leaveWarning);
    expect(amount).toHaveValue('99');

    await userEvent.click(
      screen.getByRole('button', { name: billingMessages.limits.cancelAction }),
    );
    expect(await screen.findByText('50,00 €')).toBeInTheDocument();
    expect(confirmNavigationLeave()).toBe(true);
    confirmSpy.mockRestore();
  });
});
