import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../../messages/it/settings.json';
import { CompanyMembersManager } from '@/components/settings/company-settings/company-members-manager';
import { renderWithProviders, secondaryCompany, testCompany, testUser } from '../helpers';
import {
  fixtureMember,
  fixtureOtherMember,
  setCompanyInvitationMock,
  type CompanyInvitationMock,
} from '../company-invitations/fixtures';

const members = settingsMessages.company.members;

const secondaryMembers = [
  {
    ...fixtureMember,
    id: 'cmb_secondary_self',
    company_id: secondaryCompany.id,
  },
  {
    ...fixtureOtherMember,
    id: 'cmb_secondary_other',
    company_id: secondaryCompany.id,
    user_id: 'usr_secondary_member',
    name: 'Seconda Persona',
    email: 'seconda@example.com',
  },
];

function managerTree(companyId: string, onSelfMembershipChange = vi.fn()) {
  return (
    <CompanyMembersManager
      companyId={companyId}
      userId={testUser.id}
      onSelfMembershipChange={onSelfMembershipChange}
    />
  );
}

function memberGets(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method === 'get' && request.url.includes('/members'),
  );
}

function memberWrites(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method !== 'get' && request.url.includes('/members'),
  );
}

function clickEvent() {
  return new MouseEvent('click', { bubbles: true, cancelable: true });
}

beforeEach(() => {
  vi.clearAllMocks();
  setCompanyInvitationMock();
});

describe('company members manager actions', () => {
  it('sends a single role update when the confirmation fires twice in one tick', async () => {
    const mock = setCompanyInvitationMock({ csrfTokens: ['csrf-role-double'] });
    const user = userEvent.setup();

    renderWithProviders(managerTree(testCompany.id));

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    const confirm = within(screen.getByRole('dialog')).getByRole('button', {
      name: members.roleConfirm,
    });
    act(() => {
      confirm.dispatchEvent(clickEvent());
      confirm.dispatchEvent(clickEvent());
    });

    expect(await screen.findByText(members.roleUpdated)).toBeInTheDocument();
    await waitFor(() => expect(memberWrites(mock)).toHaveLength(1));
    const put = memberWrites(mock)[0];
    expect(put?.method).toBe('put');
    expect(put?.url).toBe(`/companies/${testCompany.id}/members/${fixtureOtherMember.user_id}`);
    expect(put?.data).toEqual({ role: 'admin' });
  });

  it('sends a single removal when the confirmation fires twice in one tick', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderWithProviders(managerTree(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    const confirm = within(screen.getByRole('dialog')).getByRole('button', {
      name: members.removeConfirm,
    });
    act(() => {
      confirm.dispatchEvent(clickEvent());
      confirm.dispatchEvent(clickEvent());
    });

    expect(await screen.findByText(members.removed)).toBeInTheDocument();
    await waitFor(() => expect(memberWrites(mock)).toHaveLength(1));
    expect(memberWrites(mock)[0]?.method).toBe('delete');
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(memberWrites(mock)).toHaveLength(1);
  });

  it('refetches the members list from the failed write retry', async () => {
    const mock = setCompanyInvitationMock({
      updateRole: {
        status: 503,
        body: { error: { type: 'server_error', message: 'Server error.' } },
      },
    });
    const user = userEvent.setup();

    renderWithProviders(managerTree(testCompany.id));

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );
    const alert = await screen.findByRole('alert');
    expect(alert).not.toHaveTextContent(members.lastAdminError);

    await user.click(screen.getByRole('button', { name: 'Riprova' }));

    await waitFor(() => expect(memberGets(mock).length).toBeGreaterThanOrEqual(2));
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('returns to the previous members page from the pagination navigation', async () => {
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

    renderWithProviders(managerTree(testCompany.id));

    expect(await screen.findByText('persona0@example.com')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: members.pagination.next }));
    expect(await screen.findByText('persona9@example.com')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: members.pagination.previous }));
    expect(await screen.findByText('persona0@example.com')).toBeInTheDocument();
    expect(screen.getByText('Pagina 1 di 2')).toBeInTheDocument();
    expect(memberGets(mock).map((request) => request.params)).toEqual([
      { page: 1, per_page: 10 },
      { page: 2, per_page: 10 },
      { page: 1, per_page: 10 },
    ]);
  });

  it('ignores a late role update success after the company changed mid-flight', async () => {
    const mock = setCompanyInvitationMock({
      members: [fixtureMember, fixtureOtherMember, ...secondaryMembers],
      updateRole: {
        status: 200,
        delayMs: 120,
        body: {
          data: { ...fixtureOtherMember, role: 'admin', updated_at: '2026-11-01T10:15:00.000000Z' },
        },
      },
    });
    const user = userEvent.setup();

    const view = renderWithProviders(managerTree(testCompany.id));

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );
    await waitFor(() => expect(memberWrites(mock)).toHaveLength(1));
    view.rerender(managerTree(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 250));
    });

    expect(screen.queryByText(members.roleUpdated)).toBeNull();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(memberWrites(mock)).toHaveLength(1);
  });

  it('ignores a late removal success after the company changed mid-flight', async () => {
    const mock = setCompanyInvitationMock({
      members: [fixtureMember, fixtureOtherMember, ...secondaryMembers],
      removeMember: { status: 204, delayMs: 120 },
    });
    const user = userEvent.setup();

    const view = renderWithProviders(managerTree(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );
    await waitFor(() => expect(memberWrites(mock)).toHaveLength(1));
    view.rerender(managerTree(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 250));
    });

    expect(screen.queryByText(members.removed)).toBeNull();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(memberWrites(mock)).toHaveLength(1);
  });

  it('labels unknown member identity and shows the removal pending state', async () => {
    setCompanyInvitationMock({
      members: [
        fixtureMember,
        {
          ...fixtureOtherMember,
          id: 'cmb_unknown_identity',
          user_id: 'usr_unknown_identity',
          name: null,
          email: null,
        },
      ],
      removeMember: { status: 204, delayMs: 150 },
    });
    const user = userEvent.setup();

    renderWithProviders(managerTree(testCompany.id));

    expect(await screen.findByText(members.nameUnknown)).toBeInTheDocument();
    expect(screen.getByText(members.emailUnknown)).toBeInTheDocument();
    expect(
      screen.getByLabelText(members.roleSelectLabel.replace('{email}', members.nameUnknown)),
    ).toBeInTheDocument();
    await user.click(
      screen.getByRole('button', {
        name: members.removeActionFor.replace('{email}', members.nameUnknown),
      }),
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );

    const pendingButton = await screen.findByRole('button', {
      name: members.removeActionFor.replace('{email}', members.nameUnknown),
    });
    expect(pendingButton).toBeDisabled();
    expect(
      within(screen.getByRole('table', { name: members.listLabel })).getByText(
        members.removePending,
      ),
    ).toBeInTheDocument();
    expect(await screen.findByText(members.removed)).toBeInTheDocument();
  });

  it('blocks a role write when the company changed before the request started', async () => {
    const mock = setCompanyInvitationMock({
      members: [fixtureMember, fixtureOtherMember, ...secondaryMembers],
    });
    const user = userEvent.setup();

    const view = renderWithProviders(managerTree(testCompany.id));

    await user.selectOptions(
      await screen.findByLabelText(members.roleSelectLabel.replace('{email}', 'paolo@example.com')),
      'admin',
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.roleConfirm }),
    );
    view.rerender(managerTree(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    expect(memberWrites(mock)).toHaveLength(0);
    expect(screen.queryByText(members.roleUpdated)).toBeNull();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('blocks a removal when the company changed before the request started', async () => {
    const mock = setCompanyInvitationMock({
      members: [fixtureMember, fixtureOtherMember, ...secondaryMembers],
    });
    const user = userEvent.setup();

    const view = renderWithProviders(managerTree(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: members.removeActionFor.replace('{email}', 'paolo@example.com'),
      }),
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: members.removeConfirm }),
    );
    view.rerender(managerTree(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    expect(memberWrites(mock)).toHaveLength(0);
    expect(screen.queryByText(members.removed)).toBeNull();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });
});
