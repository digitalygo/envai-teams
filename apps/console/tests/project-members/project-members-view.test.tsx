import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../../messages/it/common.json';
import projectMembersMessages from '../../messages/it/project-members.json';
import { ProjectMembersSection } from '@/components/settings/project-members/project-members-section';
import { testCompany, testProject, testUser } from '../helpers';
import {
  adminOther,
  adminSelf,
  assignedUser,
  assignmentPage,
  assignmentsForMembers,
  defaultAssignments,
  defaultCompanyMembers,
  extraCompanyMembers,
  homonymOne,
  homonymTwo,
  memberPage,
  renderProjectMembers,
  setProjectMembersMock,
  type ProjectMembersMock,
} from './fixtures';

const projectContextState = vi.hoisted(() => ({ reload: vi.fn() }));

vi.mock('@/lib/tenancy/project-context', async () => {
  const actual = await vi.importActual<typeof import('@/lib/tenancy/project-context')>(
    '@/lib/tenancy/project-context',
  );
  return {
    ...actual,
    useProjectContext: () =>
      ({ reload: projectContextState.reload }) as unknown as ReturnType<
        typeof actual.useProjectContext
      >,
  };
});

const copy = projectMembersMessages;

function sectionTree(projectId = testProject.id) {
  return (
    <ProjectMembersSection companyId={testCompany.id} projectId={projectId} userId={testUser.id} />
  );
}

function gets(mock: ProjectMembersMock) {
  return mock.requests.filter((request) => request.method === 'get');
}

beforeEach(() => {
  vi.clearAllMocks();
  setProjectMembersMock();
});

describe('project members table', () => {
  it('shows assigned users and every admin with labelled implicit access and no admin removal', async () => {
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
    expect(screen.getByText(adminSelf.name!)).toBeInTheDocument();
    expect(screen.getByText(adminOther.name!)).toBeInTheDocument();
    expect(screen.getByText(assignedUser.name!)).toBeInTheDocument();
    expect(screen.getAllByText(copy.badges.admin)).toHaveLength(2);
    expect(screen.getAllByText(copy.badges.companyAccess)).toHaveLength(2);
    expect(screen.getAllByText(copy.badges.assigned)).toHaveLength(1);
    expect(
      screen.getByRole('button', {
        name: copy.removeActionFor.replace('{email}', assignedUser.email!),
      }),
    ).toBeInTheDocument();
    for (const name of [adminSelf.name!, adminOther.name!]) {
      const row = screen.getByText(name).closest('tr')!;
      expect(within(row).queryByRole('button')).toBeNull();
    }
  });

  it('keeps the table inside a horizontally scrollable wrapper with a bounded min width', async () => {
    renderProjectMembers(sectionTree());

    const table = await screen.findByRole('table', { name: copy.listLabel });
    const wrapper = table.closest('div');
    expect(wrapper).not.toBeNull();
    expect(wrapper).toHaveClass('overflow-x-auto');
    expect(table).toHaveClass('min-w-[52rem]');
  });

  it('keeps admins visible with no explicit assignment and never renders an empty state for them', async () => {
    setProjectMembersMock({ assignments: [] });
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
    expect(screen.getByText(adminSelf.name!)).toBeInTheDocument();
    expect(screen.getByText(adminOther.name!)).toBeInTheDocument();
    expect(screen.queryByText(copy.emptyTitle)).toBeNull();
    expect(screen.queryByRole('button', { name: /^Rimuovi/ })).toBeNull();
  });

  it('renders a loading state before the table appears', async () => {
    setProjectMembersMock({
      companyMemberList: (page, perPage) => ({
        status: 200,
        body: memberPage(defaultCompanyMembers(), page, perPage),
        delayMs: 40,
      }),
    });
    renderProjectMembers(sectionTree());

    expect(screen.getByText(copy.loading)).toBeInTheDocument();
    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
  });

  it('explains that global super admins and project keys are outside the table', async () => {
    renderProjectMembers(sectionTree());

    await screen.findByRole('table', { name: copy.listLabel });
    expect(screen.getByText(copy.description)).toHaveTextContent('super amministratori');
    expect(screen.getByText(copy.description)).toHaveTextContent('chiavi API');
  });

  it('renders unknown identity fallbacks for rows without name or email', async () => {
    const anonymous = { ...assignedUser, name: null, email: null };
    setProjectMembersMock({
      companyMembers: [adminSelf, anonymous],
      assignments: [
        {
          id: 'pmx_anonymous',
          company_id: testCompany.id,
          project_id: testProject.id,
          user_id: anonymous.user_id,
          name: null,
          email: null,
          created_at: '2026-10-20T09:00:00.000000Z',
          updated_at: '2026-10-20T09:00:00.000000Z',
        },
      ],
    });
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
    expect(screen.getByText(copy.nameUnknown)).toBeInTheDocument();
    expect(screen.getByText(copy.emailUnknown)).toBeInTheDocument();
    expect(
      screen.getByRole('button', {
        name: copy.removeActionFor.replace('{email}', copy.nameUnknown),
      }),
    ).toBeInTheDocument();
  });

  it('shows an empty state only when nobody has access at all', async () => {
    setProjectMembersMock({
      companyMembers: [homonymOne, homonymTwo],
      assignments: [],
    });
    renderProjectMembers(sectionTree());

    expect(await screen.findByText(copy.emptyTitle)).toBeInTheDocument();
    expect(screen.getByText(copy.emptyDescription)).toBeInTheDocument();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.getByRole('combobox', { name: copy.assign.fieldLabel })).toBeInTheDocument();
  });

  it('paginates the merged list deterministically with admins first', async () => {
    const extras = extraCompanyMembers(9);
    setProjectMembersMock({
      companyMembers: [...defaultCompanyMembers(), ...extras],
      assignments: [...defaultAssignments(), ...assignmentsForMembers(extras)],
    });
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
    const nav = screen.getByRole('navigation', { name: copy.pagination.label });
    expect(within(nav).getByText('Pagina 1 di 2')).toBeInTheDocument();
    expect(screen.getByText(adminSelf.name!)).toBeInTheDocument();
    expect(screen.getByText(adminOther.name!)).toBeInTheDocument();

    fireEvent.click(within(nav).getByRole('button', { name: copy.pagination.next }));
    expect(await screen.findByText('Pagina 2 di 2')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: copy.pagination.previous }));
    expect(await screen.findByText('Pagina 1 di 2')).toBeInTheDocument();
  });
});

describe('project members failure states', () => {
  it('renders an error state instead of an empty table and refetches on retry', async () => {
    setProjectMembersMock({
      assignmentList: {
        status: 500,
        body: { error: { type: 'server_error', message: 'Server error.' } },
      },
    });
    renderProjectMembers(sectionTree());

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent(commonMessages.errors.titles.server);
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByText(assignedUser.name!)).toBeNull();
    expect(screen.queryByText(assignedUser.email!)).toBeNull();

    setProjectMembersMock();
    const retry = within(alert).getByRole('button', { name: commonMessages.actions.retry });
    fireEvent.click(retry);
    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
  });

  it('shows the forbidden error copy on 403 and the network copy on transport failures', async () => {
    setProjectMembersMock({
      assignmentList: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const forbidden = renderProjectMembers(sectionTree());

    expect(await forbidden.findByRole('alert')).toHaveTextContent(commonMessages.errors.forbidden);
    expect(forbidden.queryByText(assignedUser.email!)).toBeNull();
    expect(screen.getByText(copy.assign.error)).toBeInTheDocument();
    forbidden.unmount();

    setProjectMembersMock({ assignmentList: { status: 0 } });
    renderProjectMembers(sectionTree());
    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.network);
    expect(screen.getByText(copy.assign.error)).toBeInTheDocument();
  });

  it('revalidates parent rights and drops stale PII when the snapshot loses authorization', async () => {
    const members = defaultCompanyMembers();
    const assignments = defaultAssignments();
    let listsAllowed = true;
    const mock = setProjectMembersMock({
      companyMembers: members,
      assignments,
      companyMemberList: (page, perPage) =>
        listsAllowed
          ? { status: 200, body: memberPage(members, page, perPage) }
          : { status: 403, body: { error: { type: 'forbidden', message: 'Forbidden.' } } },
      assignmentList: (page, perPage) =>
        listsAllowed
          ? { status: 200, body: assignmentPage(assignments, page, perPage) }
          : { status: 403, body: { error: { type: 'forbidden', message: 'Forbidden.' } } },
    });
    const user = userEvent.setup();
    const { queryClient } = renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    await user.type(input, 'mario.rossi1@example.com');
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymOne.name);

    listsAllowed = false;
    await act(async () => {
      await queryClient.invalidateQueries();
    });

    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent(commonMessages.errors.forbidden);
    expect(projectContextState.reload).toHaveBeenCalled();
    expect(screen.queryByText(copy.emptyTitle)).toBeNull();
    expect(screen.getByRole('combobox', { name: copy.assign.fieldLabel })).toHaveValue('');
    expect(screen.getByText(copy.assign.error)).toBeInTheDocument();

    await waitFor(() => expect(gets(mock).length).toBeGreaterThan(2));
    const settledGets = gets(mock).length;
    await new Promise((resolve) => setTimeout(resolve, 80));
    expect(gets(mock)).toHaveLength(settledGets);
  });

  it('treats a failed later page as an error rather than a truncated table', async () => {
    setProjectMembersMock({
      assignmentList: (page) =>
        page === 1
          ? {
              status: 200,
              body: {
                data: [
                  {
                    id: 'pmx_partial',
                    company_id: testCompany.id,
                    project_id: testProject.id,
                    user_id: 'usr_pm_partial',
                    name: 'Utente Parziale',
                    email: 'parziale@example.com',
                    created_at: '2026-10-20T09:00:00.000000Z',
                    updated_at: '2026-10-20T09:00:00.000000Z',
                  },
                ],
                meta: { current_page: 1, last_page: 2, per_page: 10, total: 12 },
              },
            }
          : {
              status: 500,
              body: { error: { type: 'server_error', message: 'Server error.' } },
            },
    });
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByRole('table')).toBeNull();
    expect(screen.queryByText('Utente Parziale')).toBeNull();
  });

  it('rejects foreign tenant rows instead of listing them as access', async () => {
    setProjectMembersMock({
      assignmentList: {
        status: 200,
        body: {
          data: [
            {
              id: 'pmx_foreign',
              company_id: 'cmp_other',
              project_id: 'prj_other',
              user_id: 'usr_pm_foreign',
              name: 'Persona Estranea',
              email: 'estranea@example.com',
              created_at: '2026-10-20T09:00:00.000000Z',
              updated_at: '2026-10-20T09:00:00.000000Z',
            },
          ],
          meta: { current_page: 1, last_page: 1, per_page: 10, total: 1 },
        },
      },
    });
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText('Persona Estranea')).toBeNull();
  });

  it('errors when an assignment no longer matches the company snapshot', async () => {
    setProjectMembersMock({
      assignments: [
        {
          ...defaultAssignments()[0]!,
          user_id: 'usr_pm_gone',
          name: 'Utente Scomparso',
          email: 'scomparso@example.com',
        },
      ],
    });
    renderProjectMembers(sectionTree());

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.queryByText('Utente Scomparso')).toBeNull();
  });
});

describe('project members combobox integration', () => {
  it('offers only assignable members and reports no results for assigned people', async () => {
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await screen.findByRole('table', { name: copy.listLabel });
    const input = screen.getByRole('combobox', { name: copy.assign.fieldLabel });
    await user.type(input, 'paolo');
    expect(screen.queryAllByRole('option')).toHaveLength(0);
    expect(screen.getByText(copy.assign.noResults)).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, 'mario');
    expect(screen.getAllByRole('option')).toHaveLength(2);
  });
});
