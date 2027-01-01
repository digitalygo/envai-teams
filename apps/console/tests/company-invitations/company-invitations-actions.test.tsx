import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useState } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import settingsMessages from '../../messages/it/settings.json';
import { CompanyInvitationCreateAction } from '@/components/settings/company-settings/company-invitation-create-action';
import { CompanyInvitationsManager } from '@/components/settings/company-settings/company-invitations-manager';
import { renderWithProviders, secondaryCompany, testCompany, testUser } from '../helpers';
import {
  fixtureInvitation,
  fixtureRenewedInvitationExpiresAt,
  setCompanyInvitationMock,
  type CompanyInvitationMock,
} from './fixtures';

const invitations = settingsMessages.company.invitations;

function invitationsHarness(companyId: string, onPageChange = vi.fn()) {
  return <InvitationsHarness companyId={companyId} onPageChange={onPageChange} />;
}

function InvitationsHarness({
  companyId,
  onPageChange,
}: {
  companyId: string;
  onPageChange: (page: number) => void;
}) {
  const [page, setPage] = useState(1);
  return (
    <CompanyInvitationsManager
      companyId={companyId}
      userId={testUser.id}
      page={page}
      onPageChange={(nextPage) => {
        setPage(nextPage);
        onPageChange(nextPage);
      }}
    />
  );
}

function createActionTree(companyId: string, onCreated = vi.fn()) {
  return (
    <CompanyInvitationCreateAction
      companyId={companyId}
      userId={testUser.id}
      onCreated={onCreated}
    />
  );
}

function invitationGets(mock: CompanyInvitationMock, companyId = testCompany.id) {
  return mock.requests.filter(
    (request) =>
      request.method === 'get' && request.url.includes(`/companies/${companyId}/invitations`),
  );
}

function invitationWrites(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method !== 'get' && request.url.includes('/invitations'),
  );
}

function clickEvent() {
  return new MouseEvent('click', { bubbles: true, cancelable: true });
}

beforeEach(() => {
  vi.clearAllMocks();
  setCompanyInvitationMock();
});

describe('company invitations manager actions', () => {
  it('sends a single resend when the action fires twice in one tick', async () => {
    const mock = setCompanyInvitationMock();

    renderWithProviders(invitationsHarness(testCompany.id));

    const resend = await screen.findByRole('button', {
      name: invitations.actions.resendFor.replace('{email}', fixtureInvitation.email),
    });
    act(() => {
      resend.dispatchEvent(clickEvent());
      resend.dispatchEvent(clickEvent());
    });

    expect(await screen.findByText(invitations.resent)).toBeInTheDocument();
    await waitFor(() => expect(invitationWrites(mock)).toHaveLength(1));
    expect(invitationWrites(mock)[0]?.method).toBe('post');
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(invitationWrites(mock)).toHaveLength(1);
  });

  it('sends a single revocation when the confirmation fires twice in one tick', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderWithProviders(invitationsHarness(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: invitations.actions.revokeFor.replace('{email}', fixtureInvitation.email),
      }),
    );
    const confirm = within(screen.getByRole('dialog')).getByRole('button', {
      name: invitations.revokeConfirm,
    });
    act(() => {
      confirm.dispatchEvent(clickEvent());
      confirm.dispatchEvent(clickEvent());
    });

    expect(await screen.findByText(invitations.revoked)).toBeInTheDocument();
    await waitFor(() => expect(invitationWrites(mock)).toHaveLength(1));
    expect(invitationWrites(mock)[0]?.method).toBe('delete');
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(invitationWrites(mock)).toHaveLength(1);
  });

  it('refetches the invitations from the failed action retry', async () => {
    const mock = setCompanyInvitationMock({
      revoke: {
        status: 503,
        body: { error: { type: 'server_error', message: 'Server error.' } },
      },
    });
    const user = userEvent.setup();

    renderWithProviders(invitationsHarness(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: invitations.actions.revokeFor.replace('{email}', fixtureInvitation.email),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: invitations.revokeConfirm,
      }),
    );
    expect(await screen.findByRole('alert')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Riprova' }));

    await waitFor(() => expect(invitationGets(mock).length).toBeGreaterThanOrEqual(2));
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('refetches the invitations from the failed list retry', async () => {
    const mock = setCompanyInvitationMock({
      list: {
        status: 500,
        body: { error: { type: 'server_error', message: 'Server error.' } },
      },
    });
    const user = userEvent.setup();

    renderWithProviders(invitationsHarness(testCompany.id));

    expect(await screen.findByRole('alert')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Riprova' }));

    await waitFor(() => expect(invitationGets(mock).length).toBeGreaterThanOrEqual(2));
  });

  it('returns to the previous invitations page from the pagination navigation', async () => {
    const manyInvitations = Array.from({ length: 10 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_${String(index).padStart(2, '0')}`,
      email: `invitee${index}@example.com`,
    }));
    const mock = setCompanyInvitationMock({ invitations: [fixtureInvitation, ...manyInvitations] });
    const user = userEvent.setup();

    renderWithProviders(invitationsHarness(testCompany.id));

    expect(await screen.findByText('invitee0@example.com')).toBeInTheDocument();
    expect(screen.queryByText('invitee9@example.com')).toBeNull();
    await user.click(screen.getByRole('button', { name: invitations.pagination.next }));
    expect(await screen.findByText('invitee9@example.com')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: invitations.pagination.previous }));
    expect(await screen.findByText('invitee0@example.com')).toBeInTheDocument();
    expect(screen.getByText('Pagina 1 di 2')).toBeInTheDocument();
    expect(invitationGets(mock).map((request) => request.params)).toEqual([
      { page: 1, per_page: 10, exclude_accepted: 1 },
      { page: 2, per_page: 10, exclude_accepted: 1 },
      { page: 1, per_page: 10, exclude_accepted: 1 },
    ]);
  });

  it('shows the resend pending state while the request is in flight', async () => {
    setCompanyInvitationMock({
      resend: {
        status: 200,
        delayMs: 150,
        body: {
          data: {
            ...fixtureInvitation,
            expires_at: fixtureRenewedInvitationExpiresAt,
            updated_at: '2026-10-30T10:15:00.000000Z',
          },
        },
      },
    });

    renderWithProviders(invitationsHarness(testCompany.id));

    fireEvent.click(
      await screen.findByRole('button', {
        name: invitations.actions.resendFor.replace('{email}', fixtureInvitation.email),
      }),
    );

    const pendingButton = await screen.findByRole('button', {
      name: invitations.actions.resendPending,
    });
    expect(pendingButton).toBeDisabled();
    expect(await screen.findByText(invitations.resent)).toBeInTheDocument();
  });

  it('ignores a late resend success after the company changed mid-flight', async () => {
    const mock = setCompanyInvitationMock({
      resend: {
        status: 200,
        delayMs: 120,
        body: {
          data: {
            ...fixtureInvitation,
            expires_at: fixtureRenewedInvitationExpiresAt,
            updated_at: '2026-10-30T10:15:00.000000Z',
          },
        },
      },
    });

    const view = renderWithProviders(invitationsHarness(testCompany.id));

    fireEvent.click(
      await screen.findByRole('button', {
        name: invitations.actions.resendFor.replace('{email}', fixtureInvitation.email),
      }),
    );
    await waitFor(() => expect(invitationWrites(mock)).toHaveLength(1));
    view.rerender(invitationsHarness(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 250));
    });

    expect(screen.queryByText(invitations.resent)).toBeNull();
    expect(invitationWrites(mock)).toHaveLength(1);
  });

  it('ignores a late revocation success after the company changed mid-flight', async () => {
    const mock = setCompanyInvitationMock({
      revoke: { status: 204, delayMs: 120 },
    });
    const user = userEvent.setup();

    const view = renderWithProviders(invitationsHarness(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: invitations.actions.revokeFor.replace('{email}', fixtureInvitation.email),
      }),
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: invitations.revokeConfirm,
      }),
    );
    await waitFor(() => expect(invitationWrites(mock)).toHaveLength(1));
    view.rerender(invitationsHarness(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 250));
    });

    expect(screen.queryByText(invitations.revoked)).toBeNull();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(invitationWrites(mock)).toHaveLength(1);
  });

  it('blocks a resend when the company changed before the request started', async () => {
    const mock = setCompanyInvitationMock();

    const view = renderWithProviders(invitationsHarness(testCompany.id));

    fireEvent.click(
      await screen.findByRole('button', {
        name: invitations.actions.resendFor.replace('{email}', fixtureInvitation.email),
      }),
    );
    view.rerender(invitationsHarness(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    expect(invitationWrites(mock)).toHaveLength(0);
    expect(screen.queryByText(invitations.resent)).toBeNull();
  });

  it('blocks a revocation when the company changed before the request started', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    const view = renderWithProviders(invitationsHarness(testCompany.id));

    await user.click(
      await screen.findByRole('button', {
        name: invitations.actions.revokeFor.replace('{email}', fixtureInvitation.email),
      }),
    );
    fireEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: invitations.revokeConfirm,
      }),
    );
    view.rerender(invitationsHarness(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    expect(invitationWrites(mock)).toHaveLength(0);
    expect(screen.queryByText(invitations.revoked)).toBeNull();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });
});

describe('company invitation create action', () => {
  it('sends one invitation when the form submits twice in one tick', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderWithProviders(createActionTree(testCompany.id));

    await user.click(await screen.findByRole('button', { name: invitations.createAction }));
    const dialog = screen.getByRole('dialog');
    await user.type(within(dialog).getByLabelText(invitations.emailLabel), 'doppio@example.com');
    const form = dialog.querySelector('form');
    expect(form).not.toBeNull();
    act(() => {
      form?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      form?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    });

    expect(await screen.findByText(invitations.created)).toBeInTheDocument();
    await waitFor(() => expect(invitationWrites(mock)).toHaveLength(1));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(invitationWrites(mock)).toHaveLength(1);
  });

  it('blocks a pending invitation create when the company changed before the request started', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    const view = renderWithProviders(createActionTree(testCompany.id));

    await user.click(await screen.findByRole('button', { name: invitations.createAction }));
    const dialog = screen.getByRole('dialog');
    await user.type(within(dialog).getByLabelText(invitations.emailLabel), 'tardivo@example.com');
    fireEvent.click(within(dialog).getByRole('button', { name: invitations.createAction }));
    view.rerender(createActionTree(secondaryCompany.id));

    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    expect(invitationWrites(mock)).toHaveLength(0);
    expect(screen.queryByText(invitations.created)).toBeNull();
  });

  it('clears the server validation error when the draft changes', async () => {
    const mock = setCompanyInvitationMock({
      create: {
        status: 422,
        body: {
          error: {
            type: 'validation',
            message: 'Invalid input.',
            details: { email: ['Email non valido.'] },
          },
        },
      },
    });
    const user = userEvent.setup();

    renderWithProviders(createActionTree(testCompany.id));

    await user.click(await screen.findByRole('button', { name: invitations.createAction }));
    const dialog = screen.getByRole('dialog');
    const email = within(dialog).getByLabelText(invitations.emailLabel);
    await user.type(email, 'bad@example.com');
    await user.click(within(dialog).getByRole('button', { name: invitations.createAction }));
    expect(await within(dialog).findByText(invitations.serverValidation)).toBeInTheDocument();

    await user.type(email, '.it');

    expect(within(dialog).queryByText(invitations.serverValidation)).toBeNull();
    expect(email).toHaveValue('bad@example.com.it');
    expect(invitationWrites(mock)).toHaveLength(1);
  });
});
