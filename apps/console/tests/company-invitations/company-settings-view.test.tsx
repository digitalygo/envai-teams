import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../../messages/it/common.json';
import settingsMessages from '../../messages/it/settings.json';
import tenancyMessages from '../../messages/it/tenancy.json';
import { CompanySettingsView } from '@/components/settings/company-settings/company-settings-view';
import { ManagementShell } from '@/components/shell/management-shell';
import { fetchMe } from '@/lib/auth/service';
import { companyInvitationsQueryKey } from '@/lib/company-invitations/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { headerValue } from '../mock-api';
import { companyQueryKey } from '@/lib/tenancy/query-keys';
import {
  createTestQueryClient,
  renderWithProviders,
  secondaryCompany,
  testCompany,
  testUser,
  unverifiedUser,
} from '../helpers';
import {
  fixtureInvitation,
  setCompanyInvitationMock,
  type CompanyInvitationMock,
} from './fixtures';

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

function isolatedQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
}

function invitationRequests(mock: CompanyInvitationMock) {
  return mock.requests.filter((request) => request.url.includes('/invitations'));
}

function memberRequests(mock: CompanyInvitationMock) {
  return mock.requests.filter((request) => request.url.includes('/members'));
}

function postRequests(mock: CompanyInvitationMock) {
  return mock.requests.filter(
    (request) => request.method === 'post' && request.url.includes('/invitations'),
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.pathname = '/settings/company';
  navigation.searchParams = new URLSearchParams('');
  mockedFetchMe.mockResolvedValue(testUser);
  setCompanyInvitationMock();
});

describe('company settings view', () => {
  it('renders company invitations without requiring any projects', async () => {
    const mock = setCompanyInvitationMock({ projects: [[]] });

    renderCompanySettings();

    expect(
      await screen.findByRole('heading', {
        level: 1,
        name: settingsMessages.company.title,
      }),
    ).toBeInTheDocument();
    expect(await screen.findByText(fixtureInvitation.email)).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(1);
    expect(invitationRequests(mock)[0]?.params).toMatchObject({ page: 1, per_page: 10 });
    expect(screen.queryByText(/nessun progetto/i)).toBeNull();
  });

  it('shares the breadcrumb row with the create action outside the breadcrumb navigation before the heading', async () => {
    renderCompanySettings();

    const breadcrumb = await screen.findByRole('navigation', {
      name: settingsMessages.breadcrumb.label,
    });
    const createAction = screen.getByRole('button', {
      name: settingsMessages.company.invitations.createAction,
    });
    expect(createAction).toHaveAccessibleName('Invita');
    expect(createAction).toHaveTextContent(/^Invita$/);
    const headerRow = breadcrumb.parentElement;
    expect(headerRow).toContainElement(createAction);
    expect(breadcrumb.contains(createAction)).toBe(false);

    const heading = screen.getByRole('heading', {
      level: 1,
      name: settingsMessages.company.title,
    });
    expect(headerRow).not.toContainElement(heading);
    expect(
      createAction.compareDocumentPosition(heading) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(
      breadcrumb.compareDocumentPosition(createAction) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it('renders the invitations region and table before the members region and table', async () => {
    renderCompanySettings();

    const invitationsSection = await screen.findByRole('region', {
      name: settingsMessages.company.invitations.title,
    });
    const membersSection = screen.getByRole('region', {
      name: settingsMessages.company.members.title,
    });
    expect(
      invitationsSection.compareDocumentPosition(membersSection) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    const invitationsTable = within(invitationsSection).getByRole('table', {
      name: settingsMessages.company.invitations.listLabel,
    });
    const membersTable = within(membersSection).getByRole('table', {
      name: settingsMessages.company.members.listLabel,
    });
    expect(
      invitationsTable.compareDocumentPosition(membersTable) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it('does not fetch invitations for a verified company user', async () => {
    const mock = setCompanyInvitationMock({
      companies: [[{ ...testCompany, role: 'user' }]],
    });

    renderCompanySettings();

    expect(await screen.findByText(settingsMessages.company.accessDeniedTitle)).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(0);
    expect(memberRequests(mock)).toHaveLength(0);
    expect(screen.queryByText(fixtureInvitation.email)).toBeNull();
  });

  it('waits for refreshed company roles before requesting invitations', async () => {
    const mock = setCompanyInvitationMock({
      companies: [[{ ...testCompany, role: 'user' }]],
    });
    const queryClient = isolatedQueryClient();
    queryClient.setQueryData(companyQueryKey(), [testCompany]);
    queryClient.setQueryData(
      companyInvitationsQueryKey({ companyId: testCompany.id, userId: testUser.id }, 1, 'open'),
      {
        data: [fixtureInvitation],
        meta: { current_page: 1, last_page: 1, per_page: 10, total: 1 },
      },
    );

    renderWithProviders(companySettingsTree(), { queryClient });

    expect(await screen.findByText(settingsMessages.company.accessDeniedTitle)).toBeInTheDocument();
    expect(screen.queryByText(fixtureInvitation.email)).toBeNull();
    expect(invitationRequests(mock)).toHaveLength(0);
  });

  it('allows a verified global super admin in a company where they are a user', async () => {
    const mock = setCompanyInvitationMock({
      companies: [[{ ...testCompany, role: 'user' }]],
    });
    mockedFetchMe.mockResolvedValue({ ...testUser, is_super_admin: true });

    renderCompanySettings();

    expect(await screen.findByText(fixtureInvitation.email)).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(1);
  });

  it('does not fetch invitations for an unverified admin', async () => {
    const mock = setCompanyInvitationMock();
    mockedFetchMe.mockResolvedValue(unverifiedUser);

    renderCompanySettings();

    expect(await screen.findByText(commonMessages.errors.emailNotVerified)).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(0);
    expect(memberRequests(mock)).toHaveLength(0);
  });

  it('does not fetch invitations for an explicitly unknown company', async () => {
    const mock = setCompanyInvitationMock();
    navigation.searchParams = new URLSearchParams('company=cmp_unknown');

    renderCompanySettings();

    expect(
      await screen.findByText(tenancyMessages.states.companyNotFoundTitle),
    ).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(0);
    expect(memberRequests(mock)).toHaveLength(0);
  });

  it('does not fetch invitations when company authorization returns 401', async () => {
    const mock = setCompanyInvitationMock({
      companies: {
        status: 401,
        data: { error: { type: 'unauthenticated', message: 'Unauthenticated.' } },
      },
    });

    renderCompanySettings(isolatedQueryClient());

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(0);
  });

  it('paginates invitations using the response metadata', async () => {
    const invitations = Array.from({ length: 11 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_${String(index).padStart(2, '0')}`,
      email: `invitee${index}@example.com`,
    }));
    const mock = setCompanyInvitationMock({ invitations });

    renderCompanySettings();

    expect(await screen.findByText('invitee0@example.com')).toBeInTheDocument();
    expect(screen.queryByText('invitee10@example.com')).toBeNull();
    await userEvent.click(
      screen.getByRole('button', { name: settingsMessages.company.invitations.pagination.next }),
    );
    expect(await screen.findByText('invitee10@example.com')).toBeInTheDocument();
    expect(invitationRequests(mock)).toHaveLength(2);
    expect(invitationRequests(mock)[1]?.params).toMatchObject({ page: 2, per_page: 10 });
    expect(screen.getByText('Pagina 2 di 2')).toBeInTheDocument();
  });

  it('validates the email, creates once with an allowed role and never shows a token', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    const dialog = screen.getByRole('dialog');
    const email = within(dialog).getByLabelText(settingsMessages.company.invitations.emailLabel);
    await user.click(
      within(dialog).getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    expect(
      await within(dialog).findByText(settingsMessages.company.invitations.errors.emailRequired),
    ).toBeInTheDocument();
    expect(email).toHaveFocus();

    await user.type(email, 'nuovo@example.com');
    await user.selectOptions(
      within(dialog).getByLabelText(settingsMessages.company.invitations.roleLabel),
      'admin',
    );
    await user.click(
      within(dialog).getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );

    expect(
      await screen.findByText(settingsMessages.company.invitations.created),
    ).toBeInTheDocument();
    expect(postRequests(mock)).toHaveLength(1);
    expect(postRequests(mock)[0]?.data).toEqual({ email: 'nuovo@example.com', role: 'admin' });
    expect(headerValue(postRequests(mock)[0]?.headers ?? {}, 'X-CSRF-TOKEN')).toBe(
      'csrf-invitation-1',
    );
    expect(postRequests(mock)[0]?.headers).not.toHaveProperty('Authorization');
    expect(document.body.textContent).not.toContain('token');
  });

  it('deduplicates repeated create submissions while the request is pending', async () => {
    const mock = setCompanyInvitationMock({
      create: {
        status: 201,
        delayMs: 80,
        body: { data: { ...fixtureInvitation, id: 'cin_created', email: 'new@example.com' } },
      },
    });
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    const dialog = screen.getByRole('dialog');
    await user.type(
      within(dialog).getByLabelText(settingsMessages.company.invitations.emailLabel),
      'new@example.com',
    );
    const submit = within(dialog).getByRole('button', {
      name: settingsMessages.company.invitations.createAction,
    });
    fireEvent.click(submit);
    fireEvent.click(submit);

    await waitFor(() => expect(postRequests(mock)).toHaveLength(1));
    expect(submit).toBeDisabled();
    expect(
      await screen.findByText(settingsMessages.company.invitations.created),
    ).toBeInTheDocument();
    expect(postRequests(mock)).toHaveLength(1);
  });

  it('keeps a rejected create draft and reports server validation without retrying', async () => {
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

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    const dialog = screen.getByRole('dialog');
    const email = within(dialog).getByLabelText(settingsMessages.company.invitations.emailLabel);
    await user.type(email, 'bad@example.com');
    await user.click(
      within(dialog).getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );

    expect(await within(dialog).findByText('Email non valido.')).toBeInTheDocument();
    expect(email).toHaveValue('bad@example.com');
    expect(postRequests(mock)).toHaveLength(1);
  });

  it('protects a draft from dismissal and clears it only after confirmation', async () => {
    const mock = setCompanyInvitationMock();
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    const dialog = screen.getByRole('dialog');
    const email = within(dialog).getByLabelText(settingsMessages.company.invitations.emailLabel);
    await user.type(email, 'bozza@example.com');

    expect(confirmNavigationLeave()).toBe(false);
    expect(confirm).toHaveBeenCalledWith(settingsMessages.company.invitations.leaveWarning);
    await user.click(
      within(dialog).getByRole('button', { name: settingsMessages.company.invitations.cancel }),
    );
    expect(dialog).toBeInTheDocument();

    confirm.mockReturnValue(true);
    await user.click(
      within(dialog).getByRole('button', { name: settingsMessages.company.invitations.cancel }),
    );
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(postRequests(mock)).toHaveLength(0);
    confirm.mockRestore();
  });

  it('resends only a pending unexpired invitation and states that the old link is invalid', async () => {
    const mock = setCompanyInvitationMock();

    renderCompanySettings();

    await userEvent.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.actions.resendFor.replace(
          '{email}',
          fixtureInvitation.email,
        ),
      }),
    );

    expect(
      await screen.findByText(settingsMessages.company.invitations.resent),
    ).toBeInTheDocument();
    expect(postRequests(mock)).toHaveLength(1);
    expect(postRequests(mock)[0]?.url).toContain(`/${fixtureInvitation.id}/resend`);
    expect(headerValue(postRequests(mock)[0]?.headers ?? {}, 'X-CSRF-TOKEN')).toBe(
      'csrf-invitation-1',
    );
    expect(screen.queryByText(/email inviata/i)).toBeNull();
  });

  it('requires confirmation before revoke and accepts an empty 204 response', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.actions.revokeFor.replace(
          '{email}',
          fixtureInvitation.email,
        ),
      }),
    );
    const dialog = screen.getByRole('dialog');
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(0);
    await user.click(
      within(dialog).getByRole('button', { name: settingsMessages.company.invitations.cancel }),
    );
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(0);

    await user.click(
      screen.getByRole('button', {
        name: settingsMessages.company.invitations.actions.revokeFor.replace(
          '{email}',
          fixtureInvitation.email,
        ),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: settingsMessages.company.invitations.revokeConfirm,
      }),
    );

    expect(
      await screen.findByText(settingsMessages.company.invitations.revoked),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('table', { name: settingsMessages.company.invitations.listLabel }),
    ).toBeNull();
    expect(screen.queryByText(/nessun invito/i)).toBeNull();
    expect(
      screen.getByRole('button', { name: settingsMessages.company.invitations.createAction }),
    ).toBeEnabled();
    expect(mock.requests.filter((request) => request.method === 'delete')).toHaveLength(1);
    expect(mock.requests.find((request) => request.method === 'delete')?.data).toBeUndefined();
  });

  it('lists expired and revoked invitations with their actions disabled', async () => {
    const mock = setCompanyInvitationMock({
      invitations: [
        { ...fixtureInvitation, expires_at: '2026-01-01T00:00:00.000000Z' },
        {
          ...fixtureInvitation,
          id: 'cin_revoked',
          email: 'revoked@example.com',
          status: 'revoked',
        },
      ],
    });

    renderCompanySettings();

    expect(await screen.findByText('revoked@example.com')).toBeInTheDocument();
    expect(
      screen.getByText(settingsMessages.company.invitations.statuses.expired),
    ).toBeInTheDocument();
    expect(
      screen.getByText(settingsMessages.company.invitations.statuses.revoked),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', {
        name: settingsMessages.company.invitations.actions.resendFor.replace(
          '{email}',
          fixtureInvitation.email,
        ),
      }),
    ).toBeDisabled();
    expect(
      screen.getByRole('button', {
        name: settingsMessages.company.invitations.actions.revokeFor.replace(
          '{email}',
          fixtureInvitation.email,
        ),
      }),
    ).toBeDisabled();
    expect(
      screen.getByRole('button', {
        name: settingsMessages.company.invitations.actions.revokeFor.replace(
          '{email}',
          'revoked@example.com',
        ),
      }),
    ).toBeDisabled();
    expect(
      mock.requests.filter(
        (request) => request.method !== 'get' && request.url.includes('/invitations'),
      ),
    ).toHaveLength(0);
  });

  it('hides cached rows when the invitations endpoint returns 401', async () => {
    const mock = setCompanyInvitationMock({
      list: {
        status: 401,
        body: { error: { type: 'unauthenticated', message: 'Unauthenticated.' } },
      },
    });
    const queryClient = isolatedQueryClient();
    queryClient.setQueryData(
      companyInvitationsQueryKey({ companyId: testCompany.id, userId: testUser.id }, 1, 'open'),
      {
        data: [fixtureInvitation],
        meta: { current_page: 1, last_page: 1, per_page: 10, total: 1 },
      },
    );

    renderWithProviders(companySettingsTree(), { queryClient });

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText(fixtureInvitation.email)).toBeNull();
    expect(invitationRequests(mock)).toHaveLength(1);
  });

  it('discards a pending create response after the selected company changes', async () => {
    const secondInvitation = {
      ...fixtureInvitation,
      id: 'cin_secondary',
      company_id: secondaryCompany.id,
      email: 'secondary@example.com',
    };
    const mock = setCompanyInvitationMock({
      companies: [[testCompany, { ...secondaryCompany, role: 'admin' }]],
      invitations: [fixtureInvitation, secondInvitation],
      create: {
        status: 201,
        delayMs: 80,
        body: { data: { ...fixtureInvitation, email: 'stale@example.com' } },
      },
    });
    navigation.searchParams = new URLSearchParams(`company=${testCompany.id}`);
    const user = userEvent.setup();
    const view = renderWithProviders(companySettingsTree());

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    const dialog = screen.getByRole('dialog');
    await user.type(
      within(dialog).getByLabelText(settingsMessages.company.invitations.emailLabel),
      'stale@example.com',
    );
    await user.click(
      within(dialog).getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    await waitFor(() => expect(postRequests(mock)).toHaveLength(1));

    navigation.searchParams = new URLSearchParams(`company=${secondaryCompany.id}`);
    view.rerender(companySettingsTree());
    expect(await screen.findByText('secondary@example.com')).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 120));

    expect(screen.queryByText('stale@example.com')).toBeNull();
    expect(screen.queryByText(settingsMessages.company.invitations.created)).toBeNull();
  });

  it('resets the create dialog validation when the dialog reopens', async () => {
    const mock = setCompanyInvitationMock();
    const user = userEvent.setup();

    renderCompanySettings();

    await user.click(
      await screen.findByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    expect(
      await within(screen.getByRole('dialog')).findByText(
        settingsMessages.company.invitations.errors.emailRequired,
      ),
    ).toBeInTheDocument();

    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: settingsMessages.company.invitations.cancel,
      }),
    );
    expect(screen.queryByRole('dialog')).toBeNull();

    await user.click(
      screen.getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );
    const reopened = screen.getByRole('dialog');
    expect(
      within(reopened).queryByText(settingsMessages.company.invitations.errors.emailRequired),
    ).toBeNull();
    expect(
      within(reopened).getByLabelText(settingsMessages.company.invitations.emailLabel),
    ).toHaveValue('');
    expect(postRequests(mock)).toHaveLength(0);
  });

  it('disables the actions when the clock passes the expiry without any other render', async () => {
    const expiresAt = new Date(Date.now() + 2000).toISOString();
    const mock = setCompanyInvitationMock({
      invitations: [{ ...fixtureInvitation, expires_at: expiresAt }],
    });
    const resendLabel = settingsMessages.company.invitations.actions.resendFor.replace(
      '{email}',
      fixtureInvitation.email,
    );
    const revokeLabel = settingsMessages.company.invitations.actions.revokeFor.replace(
      '{email}',
      fixtureInvitation.email,
    );

    renderCompanySettings();

    expect(await screen.findByRole('button', { name: resendLabel })).toBeEnabled();
    expect(screen.getByRole('button', { name: revokeLabel })).toBeEnabled();
    expect(screen.queryByText(settingsMessages.company.invitations.statuses.expired)).toBeNull();

    await waitFor(() => expect(screen.getByRole('button', { name: resendLabel })).toBeDisabled(), {
      timeout: 6000,
    });
    expect(screen.getByRole('button', { name: revokeLabel })).toBeDisabled();
    expect(
      screen.getByText(settingsMessages.company.invitations.statuses.expired),
    ).toBeInTheDocument();
    expect(mock.requests.filter((request) => request.method !== 'get')).toHaveLength(0);
  });

  it('clamps the refreshed last page without showing a foreign page', async () => {
    const invitations = Array.from({ length: 21 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_${String(index).padStart(2, '0')}`,
      email: `invitee${index}@example.com`,
    }));
    const mock = setCompanyInvitationMock({ invitations, listDelayMs: 150 });
    const user = userEvent.setup();

    renderCompanySettings();

    expect(await screen.findByText('invitee0@example.com')).toBeInTheDocument();
    await user.click(
      screen.getByRole('button', { name: settingsMessages.company.invitations.pagination.next }),
    );
    expect(await screen.findByText('invitee10@example.com')).toBeInTheDocument();
    await user.click(
      screen.getByRole('button', { name: settingsMessages.company.invitations.pagination.next }),
    );
    expect(await screen.findByText('invitee20@example.com')).toBeInTheDocument();
    expect(screen.getByText('Pagina 3 di 3')).toBeInTheDocument();

    const foreignPageRenders: string[] = [];
    const observer = new MutationObserver(() => {
      const text = document.body.textContent ?? '';
      if (
        !text.includes(settingsMessages.company.invitations.title) ||
        text.includes('Pagina 3 di 2')
      ) {
        foreignPageRenders.push(text);
      }
    });
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });

    await user.click(
      screen.getByRole('button', {
        name: settingsMessages.company.invitations.actions.revokeFor.replace(
          '{email}',
          'invitee20@example.com',
        ),
      }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: settingsMessages.company.invitations.revokeConfirm,
      }),
    );

    expect(
      await screen.findByText(settingsMessages.company.invitations.revoked),
    ).toBeInTheDocument();
    await waitFor(() => expect(screen.getByText('Pagina 2 di 2')).toBeInTheDocument(), {
      timeout: 3000,
    });
    expect(screen.getByText('invitee10@example.com')).toBeInTheDocument();
    expect(screen.queryByText('invitee20@example.com')).toBeNull();
    expect(
      screen.queryByRole('table', { name: settingsMessages.company.invitations.listLabel }),
    ).not.toBeNull();

    observer.disconnect();
    expect(foreignPageRenders).toEqual([]);
    const listGets = invitationRequests(mock).filter((request) => request.method === 'get');
    expect(listGets.slice(-2).map((request) => request.params)).toEqual([
      { page: 3, per_page: 10, exclude_accepted: 1 },
      { page: 2, per_page: 10, exclude_accepted: 1 },
    ]);
  });

  it('excludes accepted invitations in server pagination instead of filtering locally', async () => {
    const accepted = Array.from({ length: 12 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_accepted_${index}`,
      email: `accettata${index}@example.com`,
      status: 'accepted' as const,
    }));
    const pending = Array.from({ length: 5 }, (_, index) => ({
      ...fixtureInvitation,
      id: `cin_pending_${index}`,
      email: `attesa${index}@example.com`,
    }));
    const mock = setCompanyInvitationMock({ invitations: [...accepted, ...pending] });

    renderCompanySettings();

    expect(await screen.findByText('attesa0@example.com')).toBeInTheDocument();
    expect(screen.getByText('attesa4@example.com')).toBeInTheDocument();
    expect(screen.queryByText('accettata0@example.com')).toBeNull();
    expect(screen.queryByText('accettata11@example.com')).toBeNull();
    expect(
      screen.queryByRole('navigation', {
        name: settingsMessages.company.invitations.pagination.label,
      }),
    ).toBeNull();
    expect(
      screen.queryByRole('table', { name: settingsMessages.company.invitations.listLabel }),
    ).not.toBeNull();
    const listGets = invitationRequests(mock).filter((request) => request.method === 'get');
    expect(listGets).toHaveLength(1);
    expect(listGets[0]?.params).toEqual({ page: 1, per_page: 10, exclude_accepted: 1 });
  });

  it('hides the invitation section when only accepted invitations exist but the create action still works', async () => {
    const mock = setCompanyInvitationMock({
      invitations: [
        {
          ...fixtureInvitation,
          id: 'cin_accepted_only',
          email: 'solo-accettata@example.com',
          status: 'accepted',
        },
      ],
    });
    const user = userEvent.setup();

    renderCompanySettings();

    expect(
      await screen.findByRole('table', {
        name: settingsMessages.company.members.listLabel,
      }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(invitationRequests(mock).filter((request) => request.method === 'get')).toHaveLength(
        1,
      ),
    );
    expect(
      screen.queryByRole('table', { name: settingsMessages.company.invitations.listLabel }),
    ).toBeNull();
    expect(screen.queryByText('solo-accettata@example.com')).toBeNull();
    expect(screen.queryByText(/nessun invito/i)).toBeNull();
    expect(
      screen.queryByRole('heading', {
        level: 2,
        name: settingsMessages.company.invitations.title,
      }),
    ).toBeNull();
    expect(
      screen.queryByRole('navigation', {
        name: settingsMessages.company.invitations.pagination.label,
      }),
    ).toBeNull();
    const breadcrumb = screen.getByRole('navigation', {
      name: settingsMessages.breadcrumb.label,
    });
    const createAction = screen.getByRole('button', {
      name: settingsMessages.company.invitations.createAction,
    });
    expect(breadcrumb.parentElement).toContainElement(createAction);
    expect(breadcrumb.contains(createAction)).toBe(false);
    expect(
      screen.getByRole('region', { name: settingsMessages.company.members.title }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('table', { name: settingsMessages.company.members.listLabel }),
    ).toBeInTheDocument();

    await user.click(
      screen.getByRole('button', { name: settingsMessages.company.invitations.createAction }),
    );
    const dialog = screen.getByRole('dialog');
    await user.type(
      within(dialog).getByLabelText(settingsMessages.company.invitations.emailLabel),
      'nuova@example.com',
    );
    await user.click(
      within(dialog).getByRole('button', {
        name: settingsMessages.company.invitations.createAction,
      }),
    );

    expect(
      await screen.findByText(settingsMessages.company.invitations.created),
    ).toBeInTheDocument();
    expect(postRequests(mock)).toHaveLength(1);
  });

  it('hides the pagination navigation for a single invitation page and shows it beyond one', async () => {
    setCompanyInvitationMock({
      invitations: Array.from({ length: 3 }, (_, index) => ({
        ...fixtureInvitation,
        id: `cin_single_${index}`,
        email: `singola${index}@example.com`,
      })),
    });

    const view = renderCompanySettings();

    expect(await screen.findByText('singola2@example.com')).toBeInTheDocument();
    expect(
      screen.queryByRole('navigation', {
        name: settingsMessages.company.invitations.pagination.label,
      }),
    ).toBeNull();

    view.unmount();
    setCompanyInvitationMock({
      invitations: Array.from({ length: 11 }, (_, index) => ({
        ...fixtureInvitation,
        id: `cin_multi_${index}`,
        email: `multipla${index}@example.com`,
      })),
    });
    renderCompanySettings();

    expect(await screen.findByText('multipla0@example.com')).toBeInTheDocument();
    expect(
      screen.getByRole('navigation', {
        name: settingsMessages.company.invitations.pagination.label,
      }),
    ).toBeInTheDocument();
  });
});
