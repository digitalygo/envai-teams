import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import billingMessages from '../messages/it/billing.json';
import settingsMessages from '../messages/it/settings.json';
import { ProjectSettingsView } from '@/components/settings/project-settings-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { fetchMe } from '@/lib/auth/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { renderWithProviders, testCompany, testProject, testUser } from './helpers';
import { fixtureSpendLimit } from './billing-fixtures';
import {
  createProjectSettingsMockApi,
  memberRequests,
  walletOrKeyRequests,
  type ProjectSettingsMock,
  type ProjectSettingsMockOptions,
} from './project-settings/fixtures';

const membersState = vi.hoisted(() => ({ render: vi.fn() }));

vi.mock('@/components/settings/project-members/project-members-section', () => ({
  ProjectMembersSection: (props: { companyId: string; projectId: string; userId: string }) => {
    membersState.render(props);
    return (
      <section aria-label="membri-stub">
        <h2>membri-stub</h2>
      </section>
    );
  },
}));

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

function projectLimitReads(mock: ProjectSettingsMock) {
  return mock.requests.filter(
    (request) =>
      request.method === 'get' && request.url === `/projects/${testProject.id}/spend-limit`,
  );
}

function settingsMock(options: ProjectSettingsMockOptions = {}): ProjectSettingsMock {
  return createProjectSettingsMockApi({
    companies: [testCompany],
    projects: [testProject],
    ...options,
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/settings/project';
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
});

describe('project settings view', () => {
  it('loads only the selected project cap and keeps the project scope in the url', async () => {
    const mock = settingsMock({
      spendLimit: fixtureSpendLimit(),
    });

    renderProjectSettings();

    expect(
      await screen.findByRole('heading', { level: 1, name: settingsMessages.project.title }),
    ).toBeInTheDocument();
    expect(await screen.findByText('50,00 €')).toBeInTheDocument();
    const limitTitle = screen.getByRole('heading', {
      level: 2,
      name: settingsMessages.project.limitTitle,
    });
    const limitEdit = screen.getByRole('button', { name: billingMessages.limits.editAction });
    expect(limitTitle.parentElement).toContainElement(limitEdit);
    const deletion = settingsMessages.project.deletion;
    const deleteTitle = screen.getByRole('heading', { level: 2, name: deletion.title });
    expect(deleteTitle.parentElement).toContainElement(
      screen.getByRole('button', { name: deletion.action }),
    );
    expect(projectLimitReads(mock)).toHaveLength(1);
    expect(walletOrKeyRequests(mock.requests)).toHaveLength(0);
    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith(
        `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
      ),
    );
  });

  it('uses the server can_manage value for assigned users', async () => {
    const mock = settingsMock({
      companies: [{ ...testCompany, role: 'user' }],
      spendLimit: fixtureSpendLimit({ can_manage: false }),
    });

    renderProjectSettings();

    expect(await screen.findByText(billingMessages.limits.readOnlyNote)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: billingMessages.limits.editAction })).toBeNull();
    expect(projectLimitReads(mock)).toHaveLength(1);
    expect(walletOrKeyRequests(mock.requests)).toHaveLength(0);
  });

  it('protects a changed cap draft from navigation and restores it on cancel', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    settingsMock({ spendLimit: fixtureSpendLimit() });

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

  it('renders general data, project users, spending limit and deletion in the agreed order', async () => {
    settingsMock();

    renderProjectSettings();

    expect(
      await screen.findByRole('heading', { level: 1, name: settingsMessages.project.title }),
    ).toBeInTheDocument();
    await waitFor(() => expect(membersState.render).toHaveBeenCalled());
    expect(membersState.render).toHaveBeenCalledWith({
      companyId: testCompany.id,
      projectId: testProject.id,
      userId: testUser.id,
    });

    const headings = screen.getAllByRole('heading', { level: 2 }).map((node) => node.textContent);
    expect(headings).toEqual([
      settingsMessages.project.metadata.title,
      'membri-stub',
      settingsMessages.project.limitTitle,
      settingsMessages.project.deletion.title,
    ]);
    expect(
      screen.getByRole('button', { name: settingsMessages.project.deletion.action }),
    ).toBeInTheDocument();
  });

  it('keeps assigned users away from admin-only sections and member endpoints', async () => {
    const mock = settingsMock({
      companies: [{ ...testCompany, role: 'user' }],
      spendLimit: fixtureSpendLimit({ can_manage: false }),
    });

    renderProjectSettings();

    expect(
      await screen.findByText(settingsMessages.project.metadata.readOnlyNote),
    ).toBeInTheDocument();
    expect(membersState.render).not.toHaveBeenCalled();
    expect(memberRequests(mock.requests)).toHaveLength(0);
    expect(
      screen.queryByRole('heading', { level: 2, name: settingsMessages.project.deletion.title }),
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: settingsMessages.project.deletion.action }),
    ).toBeNull();
    const headings = screen.getAllByRole('heading', { level: 2 }).map((node) => node.textContent);
    expect(headings).toEqual([
      settingsMessages.project.metadata.title,
      settingsMessages.project.limitTitle,
    ]);
    expect(walletOrKeyRequests(mock.requests)).toHaveLength(0);
  });

  it('lets super admins manage the project without a company admin role', async () => {
    mockedFetchMe.mockResolvedValue({ ...testUser, is_super_admin: true });
    const mock = settingsMock({
      companies: [{ ...testCompany, role: 'user' }],
    });

    renderProjectSettings();

    expect(
      await screen.findByRole('button', { name: settingsMessages.project.deletion.action }),
    ).toBeInTheDocument();
    await waitFor(() => expect(membersState.render).toHaveBeenCalled());
    expect(memberRequests(mock.requests)).toHaveLength(0);
    expect(walletOrKeyRequests(mock.requests)).toHaveLength(0);
  });

  it('keys every section uniquely and never raises duplicate key warnings', async () => {
    const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      settingsMock();

      renderProjectSettings();

      expect(
        await screen.findByRole('heading', { level: 1, name: settingsMessages.project.title }),
      ).toBeInTheDocument();
      await waitFor(() => expect(membersState.render).toHaveBeenCalled());
      const duplicateKeyWarnings = consoleErrorSpy.mock.calls.filter((args) =>
        args.some((arg) => typeof arg === 'string' && arg.includes('same key')),
      );
      expect(duplicateKeyWarnings).toEqual([]);
    } finally {
      consoleErrorSpy.mockRestore();
    }
  });

  it('drops privileged controls when a revalidation shows an authoritative role loss', async () => {
    const company = { ...testCompany };
    settingsMock({
      companies: [company],
      updateProject: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });

    renderProjectSettings();

    const name = await screen.findByLabelText(settingsMessages.project.metadata.nameLabel);
    fireEvent.change(name, { target: { value: 'Progetto aggiornato' } });
    company.role = 'user';
    await userEvent.click(
      screen.getByRole('button', { name: settingsMessages.project.metadata.saveAction }),
    );

    await waitFor(() =>
      expect(screen.getByText(settingsMessages.project.metadata.readOnlyNote)).toBeInTheDocument(),
    );
    expect(screen.queryByLabelText(settingsMessages.project.metadata.nameLabel)).toBeNull();
    expect(
      screen.queryByRole('heading', { level: 2, name: settingsMessages.project.deletion.title }),
    ).toBeNull();
    expect(
      screen.queryByRole('button', { name: settingsMessages.project.deletion.action }),
    ).toBeNull();
  });
});
