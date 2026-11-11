import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../../messages/it/settings.json';
import commonMessages from '../../messages/it/common.json';
import tenancyMessages from '../../messages/it/tenancy.json';
import { CompanySettingsView } from '@/components/settings/company-settings/company-settings-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { fetchMe } from '@/lib/auth/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { headerValue } from '../mock-api';
import {
  createTestQueryClient,
  renderWithProviders,
  secondaryCompany,
  testCompany,
  testUser,
} from '../helpers';
import {
  fixtureInvitation,
  fixtureMember,
  fixtureOtherMember,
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

function renderCompanySettings(queryClient = createTestQueryClient()) {
  return renderWithProviders(companySettingsTree(), { queryClient });
}

function memberRequests(mock: CompanyInvitationMock) {
  return mock.requests.filter((request) => request.url.includes('/members'));
}

function memberGets(mock: CompanyInvitationMock) {
  return memberRequests(mock).filter((request) => request.method === 'get');
}

function invitationGets(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method === 'get' && request.url.includes('/invitations'),
  );
}

function writes(mock: CompanyInvitationMock) {
  return mock.requests.filter((request) => request.method !== 'get');
}

function companiesGets(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method === 'get' && request.url === '/companies',
  );
}

function projectsGets(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method === 'get' && request.url.includes('/projects'),
  );
}

function roleSelectFor(email: string) {
  return screen.getByLabelText(members.roleSelectLabel.replace('{email}', email));
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/settings/company';
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
  setCompanyInvitationMock();
});

describe('company members table', () => {
  it('renders accessible column headers and marks the session member with Tu', async () => {
    setCompanyInvitationMock();

    renderCompanySettings();

    const table = await screen.findByRole('table', { name: members.listLabel });
    expect(
      within(table).getByRole('columnheader', { name: members.columns.name }),
    ).toBeInTheDocument();
    expect(
      within(table).getByRole('columnheader', { name: members.columns.email }),
    ).toBeInTheDocument();
    expect(
      within(table).getByRole('columnheader', { name: members.columns.role }),
    ).toBeInTheDocument();
    expect(
      within(table).getByRole('columnheader', { name: members.columns.actions }),
    ).toBeInTheDocument();
    const selfRow = within(table).getByRole('row', { name: new RegExp(testUser.name) });
    expect(within(selfRow).getByText(members.selfBadge)).toBeInTheDocument();
    const otherRow = within(table).getByRole('row', { name: /Paolo Bianchi/ });
    expect(within(otherRow).queryByText(members.selfBadge)).toBeNull();
    expect(within(otherRow).getByText('paolo@example.com')).toBeInTheDocument();
  });

  it('hides the pagination navigation for one member page and shows it beyond one', async () => {
    const manyMembers = Array.from({ length: 11 }, (_, index) => ({
      ...fixtureOtherMember,
      id: `cmb_${String(index).padStart(2, '0')}`,
      user_id: `usr_${String(index).padStart(2, '0')}`,
      name: `Persona ${index}`,
      email: `persona${index}@example.com`,
      role: 'user' as const,
    }));
    setCompanyInvitationMock({ members: [fixtureMember, ...manyMembers] });

    const first = renderCompanySettings();

    expect(await screen.findByText('persona0@example.com')).toBeInTheDocument();
    expect(screen.getByText('persona8@example.com')).toBeInTheDocument();
    expect(screen.queryByText('persona10@example.com')).toBeNull();
    expect(screen.getByRole('navigation', { name: members.pagination.label })).toBeInTheDocument();
    expect(screen.getByText('Pagina 1 di 2')).toBeInTheDocument();
    first.unmount();

    const singlePage = setCompanyInvitationMock({ members: [fixtureMember, fixtureOtherMember] });
    renderCompanySettings();

    await waitFor(() => expect(memberGets(singlePage)).toHaveLength(1));
    expect(screen.queryAllByRole('navigation', { name: members.pagination.label })).toHaveLength(0);
  });

  it('changes a member role through the user id path with CSRF and no bearer token', async () => {
    const mock = setCompanyInvitationMock({ csrfTokens: ['csrf-member-1'] });
    const user = userEvent.setup();

    renderCompanySettings();

    expect(await screen.findByText('paolo@example.com')).toBeInTheDocument();
    await user.selectOptions(roleSelectFor('paolo@example.com'), 'admin');

    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText(/paolo@example.com/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: members.roleConfirm }));

    expect(await screen.findByText(members.roleUpdated)).toBeInTheDocument();
    const put = mock.requests.find((request) => request.method === 'put');
    expect(put?.url).toBe(`/companies/${testCompany.id}/members/${fixtureOtherMember.user_id}`);
    expect(put?.url).not.toContain(fixtureOtherMember.id);
    expect(put?.data).toEqual({ role: 'admin' });
    expect(headerValue(put?.headers ?? {}, 'X-CSRF-TOKEN')).toBe('csrf-member-1');
    expect(put?.headers).not.toHaveProperty('Authorization');
    await waitFor(() => expect(memberGets(mock).length).toBeGreaterThanOrEqual(2));
    await waitFor(() => expect(invitationGets(mock).length).toBeGreaterThanOrEqual(2));
    expect(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
    ).toHaveValue('admin');
  });

  it('keeps the current role when the role change dialog is cancelled', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.cancel }),
    );

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(0);
    expect(roleSelectFor('paolo@example.com')).toHaveValue('user');
  });

  it('reports the last admin conflict truthfully without removing the row', async () => {
    const mock = setCompanyInvitationMock({
      updateRole: {
        status: 409,
        body: { error: { type: 'conflict', message: 'A company must retain at least one admin.' } },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(members.lastAdminError);
    expect(screen.getByText('paolo@example.com')).toBeInTheDocument();
    expect(roleSelectFor('paolo@example.com')).toHaveValue('user');
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(1);
  });

  it('removes a member only after confirmation and refreshes invitations and projects', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    const dialog = screen.getByRole('dialog');
    const dialogText = within(dialog).getByText(/paolo@example.com/);
    expect(dialogText).toHaveTextContent('perderà le assegnazioni ai progetti');
    expect(dialogText).toHaveTextContent('non verrà eliminato');
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(0);
    await user.click(within(dialog).getByRole('button', { name: members.cancel }));
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(0);

    await user.click(
      screen.getByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );

    expect(await screen.findByText(members.removed)).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText('paolo@example.com')).toBeNull());
    const deleteRequest = mock.requests.find((request) => request.method === 'delete');
    expect(deleteRequest?.url).toBe(
      `/companies/${testCompany.id}/members/${fixtureOtherMember.user_id}`,
    );
    expect(deleteRequest?.url).not.toContain(fixtureOtherMember.id);
    expect(headerValue(deleteRequest?.headers ?? {}, 'X-CSRF-TOKEN')).toBeTruthy();
    expect(deleteRequest?.headers).not.toHaveProperty('Authorization');
    await waitFor(() => expect(invitationGets(mock).length).toBeGreaterThanOrEqual(2));
    await waitFor(() => expect(projectsGets(mock).length).toBeGreaterThanOrEqual(2));
  });

  it('keeps the member row after a removal conflict and states the admin requirement', async () => {
    const mock = setCompanyInvitationMock({
      removeMember: {
        status: 409,
        body: { error: { type: 'conflict', message: 'A company must retain at least one admin.' } },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(members.lastAdminError);
    expect(screen.getByText('paolo@example.com')).toBeInTheDocument();
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(1);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(1);
  });

  it('reports a refused role update without applying the change', async () => {
    const mock = setCompanyInvitationMock({
      updateRole: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.forbidden);
    expect(roleSelectFor('paolo@example.com')).toHaveValue('user');
    expect(screen.getByText('paolo@example.com')).toBeInTheDocument();
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(1);
  });

  it('reports a refused removal without removing the row', async () => {
    const mock = setCompanyInvitationMock({
      removeMember: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.forbidden);
    expect(screen.getByText('paolo@example.com')).toBeInTheDocument();
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(1);
  });

  it('keeps member and invitation errors independent with section local retry', async () => {
    const mock = setCompanyInvitationMock({
      memberList: {
        status: 503,
        body: { error: { type: 'server_error', message: 'Server error.' } },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    const membersSection = await screen.findByRole('region', { name: members.title });
    expect(await within(membersSection).findByRole('alert')).toBeInTheDocument();
    expect(
      await within(membersSection).findByRole('button', { name: 'Riprova' }),
    ).toBeInTheDocument();
    expect(screen.getByText(fixtureInvitation.email)).toBeInTheDocument();

    await user.click(within(membersSection).getByRole('button', { name: 'Riprova' }));
    await waitFor(() => expect(memberGets(mock).length).toBeGreaterThanOrEqual(2));
    expect(screen.getByText(fixtureInvitation.email)).toBeInTheDocument();
  });

  it('keeps the members table when the invitation list fails with its own retry', async () => {
    const mock = setCompanyInvitationMock({
      list: {
        status: 500,
        body: { error: { type: 'server_error', message: 'Server error.' } },
      },
    });

    renderCompanySettings();

    expect(await screen.findByText('paolo@example.com')).toBeInTheDocument();
    const alerts = await screen.findAllByRole('alert');
    expect(alerts).toHaveLength(1);
    expect(screen.queryByText(fixtureInvitation.email)).toBeNull();
    expect(screen.getByRole('button', { name: 'Riprova' })).toBeInTheDocument();
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(0);
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(0);
  });

  it('guards double submissions and blocks navigation while a write is pending', async () => {
    const mock = setCompanyInvitationMock({
      updateRole: {
        status: 200,
        delayMs: 150,
        body: {
          data: { ...fixtureOtherMember, role: 'admin', updated_at: '2026-11-01T10:15:00.000000Z' },
        },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    const dialog = screen.getByRole('dialog');
    const confirm = within(dialog).getByRole('button', { name: members.roleConfirm });
    fireEvent.click(confirm);
    fireEvent.click(confirm);

    await waitFor(() =>
      expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(1),
    );
    expect(confirm).toBeDisabled();
    expect(confirmNavigationLeave()).toBe(false);

    await waitFor(() => expect(screen.getByText(members.roleUpdated)).toBeInTheDocument(), {
      timeout: 2000,
    });
    expect(confirmNavigationLeave()).toBe(true);
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(1);
  });

  it('clamps the member list to the shrunk last page after a removal', async () => {
    const manyMembers = Array.from({ length: 10 }, (_, index) => ({
      ...fixtureOtherMember,
      id: `cmb_${String(index).padStart(2, '0')}`,
      user_id: `usr_${String(index).padStart(2, '0')}`,
      name: `Persona ${index}`,
      email: `persona${index}@example.com`,
      role: 'user' as const,
    }));
    const mock = setCompanyInvitationMock({ members: [fixtureMember, ...manyMembers] });
    const user = userEvent.setup();

    renderCompanySettings();

    expect(await screen.findByText('persona0@example.com')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: members.pagination.next }));
    expect(await screen.findByText('persona9@example.com')).toBeInTheDocument();
    expect(screen.getByText('Pagina 2 di 2')).toBeInTheDocument();

    await user.click(
      screen.getByRole('button', {
        name: members.removeActionFor.replace('{email}', 'persona9@example.com'),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );

    await waitFor(() => expect(screen.getByText('persona0@example.com')).toBeInTheDocument(), {
      timeout: 3000,
    });
    expect(screen.queryByText('persona9@example.com')).toBeNull();
    expect(screen.getByRole('table', { name: members.listLabel })).toBeInTheDocument();
    expect(screen.queryAllByRole('navigation', { name: members.pagination.label })).toHaveLength(0);
    expect(
      memberGets(mock)
        .slice(-2)
        .map((request) => request.params),
    ).toEqual([
      { page: 2, per_page: 10 },
      { page: 1, per_page: 10 },
    ]);
  });
});

describe('company membership self changes', () => {
  it('warns on self demotion, clears private data and denies access after revalidation', async () => {
    const gate = deferredGate();
    let companyRole: 'admin' | 'user' = 'admin';
    const mock = setCompanyInvitationMock({
      companies: () => [{ ...testCompany, role: companyRole }],
      companiesGate: gate.wait,
    });
    const user = userEvent.setup();

    const view = renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', testUser.email)),
      'user',
    );
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText(members.roleSelfWarning)).toBeInTheDocument();
    gate.enable();
    await user.click(within(dialog).getByRole('button', { name: members.roleConfirm }));

    await screen.findByText(settingsMessages.company.accessRevalidating);
    expect(screen.queryByRole('table', { name: members.listLabel })).toBeNull();
    await waitFor(() => {
      const cachedKeys = mockCacheKeys(view.queryClient);
      expect(cachedKeys.some((key) => key.includes('company-members'))).toBe(false);
      expect(cachedKeys.some((key) => key.includes('company-invitations'))).toBe(false);
    });

    companyRole = 'user';
    gate.release();
    expect(await screen.findByText(settingsMessages.company.accessDeniedTitle)).toBeInTheDocument();
    expect(screen.queryByText(members.selfBadge)).toBeNull();
    expect(companiesGets(mock).length).toBeGreaterThanOrEqual(2);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(1);
  });

  it('lets a super admin keep managing after demoting themselves', async () => {
    mockedFetchMe.mockResolvedValue({ ...testUser, is_super_admin: true });
    const gate = deferredGate();
    let companyRole: 'admin' | 'user' = 'admin';
    setCompanyInvitationMock({
      companies: () => [{ ...testCompany, role: companyRole }],
      companiesGate: gate.wait,
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', testUser.email)),
      'user',
    );
    gate.enable();
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );

    await screen.findByText(settingsMessages.company.accessRevalidating);
    expect(screen.queryByRole('table', { name: members.listLabel })).toBeNull();

    companyRole = 'user';
    gate.release();
    await waitFor(() =>
      expect(screen.getByRole('table', { name: members.listLabel })).toBeInTheDocument(),
    );
    expect(screen.queryByText(settingsMessages.company.accessDeniedTitle)).toBeNull();
    expect(screen.getByText(members.selfBadge)).toBeInTheDocument();
  });

  it('clears private data and stops writes after self removal', async () => {
    const gate = deferredGate();
    let membershipRemoved = false;
    const mock = setCompanyInvitationMock({
      companies: () => (membershipRemoved ? [] : [testCompany]),
      companiesGate: gate.wait,
    });
    const user = userEvent.setup();

    const view = renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', testUser.email),
      }),
    );
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText(members.removeSelfWarning)).toBeInTheDocument();
    gate.enable();
    await user.click(within(dialog).getByRole('button', { name: members.removeConfirm }));

    await screen.findByText(settingsMessages.company.accessRevalidating);
    await waitFor(() => {
      const cachedKeys = mockCacheKeys(view.queryClient);
      expect(cachedKeys.some((key) => key.includes('company-members'))).toBe(false);
      expect(cachedKeys.some((key) => key.includes('company-invitations'))).toBe(false);
    });

    membershipRemoved = true;
    gate.release();
    expect(await screen.findByText(tenancyMessages.states.emptyCompaniesTitle)).toBeInTheDocument();
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(1);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(1);
    expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(0);
  });

  it('ignores a late role response after the selected company changed', async () => {
    const mock = setCompanyInvitationMock({
      companies: [[testCompany, { ...secondaryCompany, role: 'admin' }]],
      members: [
        fixtureMember,
        fixtureOtherMember,
        {
          ...fixtureOtherMember,
          id: 'cmb_secondary',
          company_id: secondaryCompany.id,
          user_id: 'usr_secondary',
          name: 'Seconda Persona',
          email: 'seconda@example.com',
        },
      ],
      updateRole: {
        status: 200,
        delayMs: 120,
        body: {
          data: { ...fixtureOtherMember, role: 'admin', updated_at: '2026-11-01T10:15:00.000000Z' },
        },
      },
    });
    navigation.searchParams = new URLSearchParams(`company=${testCompany.id}`);
    const user = userEvent.setup();
    const view = renderWithProviders(companySettingsTree());

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );
    await waitFor(() =>
      expect(mock.requests.filter((request) => request.method === 'put')).toHaveLength(1),
    );

    navigation.searchParams = new URLSearchParams(`company=${secondaryCompany.id}`);
    view.rerender(companySettingsTree());
    expect(await screen.findByText('seconda@example.com')).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 160));

    expect(screen.queryByText(members.roleUpdated)).toBeNull();
    expect(screen.getByText('seconda@example.com')).toBeInTheDocument();
  });

  it('rejects stale self writes after access was revoked', async () => {
    const gate = deferredGate();
    let companyRole: 'admin' | 'user' = 'admin';
    const mock = setCompanyInvitationMock({
      companies: () => [{ ...testCompany, role: companyRole }],
      companiesGate: gate.wait,
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', testUser.email)),
      'user',
    );
    gate.enable();
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );
    await screen.findByText(settingsMessages.company.accessRevalidating);
    companyRole = 'user';
    gate.release();
    expect(await screen.findByText(settingsMessages.company.accessDeniedTitle)).toBeInTheDocument();

    const writeCount = writes(mock).length;
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(writes(mock)).toHaveLength(writeCount);
    expect(memberGets(mock)).toHaveLength(1);
  });
});

function mockCacheKeys(queryClient: ReturnType<typeof createTestQueryClient>): string[][] {
  return queryClient
    .getQueryCache()
    .getAll()
    .map((query) => query.queryKey as string[]);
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
