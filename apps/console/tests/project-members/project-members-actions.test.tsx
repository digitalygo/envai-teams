import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import commonMessages from '../../messages/it/common.json';
import projectMembersMessages from '../../messages/it/project-members.json';
import { ProjectMembersSection } from '@/components/settings/project-members/project-members-section';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { headerValue } from '../mock-api';
import { testCompany, testProject, testUser } from '../helpers';
import {
  adminSelf,
  assignedUser,
  assignmentFor,
  assignmentPage,
  assignmentsForMembers,
  clickEvent,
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

function puts(mock: ProjectMembersMock) {
  return mock.requests.filter((request) => request.method === 'put');
}

function deletes(mock: ProjectMembersMock) {
  return mock.requests.filter((request) => request.method === 'delete');
}

function removeActionName(email: string) {
  return copy.removeActionFor.replace('{email}', email);
}

function setMutableProjectMembersMock() {
  const members = defaultCompanyMembers();
  const assignments = defaultAssignments();
  const mock = setProjectMembersMock({
    companyMembers: members,
    assignments,
    companyMemberList: (page, perPage) => ({
      status: 200,
      body: memberPage(members, page, perPage),
    }),
    assignmentList: (page, perPage) => ({
      status: 200,
      body: assignmentPage(assignments, page, perPage),
    }),
  });
  return { mock, members, assignments };
}

beforeEach(() => {
  vi.clearAllMocks();
  setProjectMembersMock();
});

describe('project member assignment actions', () => {
  it('assigns the selected candidate through the project member endpoint only', async () => {
    const mock = setProjectMembersMock({ csrfTokens: ['csrf-assign-ui-1'] });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    const initialGets = gets(mock).length;
    await user.type(input, 'mario');
    await user.click(screen.getAllByRole('option')[0]!);
    await user.click(screen.getByRole('button', { name: copy.assign.submit }));

    expect(
      await screen.findByText(copy.assign.assigned.replace('{email}', homonymOne.email!)),
    ).toBeInTheDocument();
    const put = puts(mock)[0];
    expect(put?.url).toBe(`/projects/${testProject.id}/members/${homonymOne.user_id}`);
    expect(put?.data).toBeUndefined();
    expect(headerValue(put!.headers, 'X-CSRF-TOKEN')).toBe('csrf-assign-ui-1');
    expect(
      mock.requests.some(
        (request) => request.method === 'delete' && request.url.includes('/companies/'),
      ),
    ).toBe(false);
    expect(mock.requests.some((request) => request.url.includes('api-keys'))).toBe(false);

    await waitFor(() => expect(gets(mock).length).toBeGreaterThan(initialGets));
    const resetInput = screen.getByRole('combobox', { name: copy.assign.fieldLabel });
    expect(resetInput).toHaveValue('');
    await user.type(resetInput, 'mario');
    expect(screen.getAllByRole('option')).toHaveLength(1);
    expect(screen.getByText(homonymTwo.email!)).toBeInTheDocument();
  });

  it('supports a full keyboard selection and never submits unselected text', async () => {
    const mock = setProjectMembersMock();
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    await user.type(input, 'jose');
    await user.keyboard('{ArrowDown}{Enter}');
    expect(input).toHaveValue('José Álvarez');

    fireEvent.submit(input.closest('form')!);
    await waitFor(() => expect(puts(mock)).toHaveLength(1));
    expect(puts(mock)[0]?.url).toBe(`/projects/${testProject.id}/members/usr_pm_accent_user`);
    await screen.findByText(copy.assign.assigned.replace('{email}', 'jose.alvarez@example.com'));

    const resetInput = screen.getByRole('combobox', { name: copy.assign.fieldLabel });
    await user.type(resetInput, 'altro testo');
    fireEvent.submit(resetInput.closest('form')!);
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(puts(mock)).toHaveLength(1);
  });

  it('sends a single assignment when the submission fires twice in one tick', async () => {
    const mock = setProjectMembersMock({ csrfTokens: ['csrf-assign-double'] });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    await user.type(input, 'mario');
    await user.click(screen.getAllByRole('option')[1]!);
    const form = input.closest('form')!;
    act(() => {
      fireEvent.submit(form);
      fireEvent.submit(form);
    });

    expect(
      await screen.findByText(copy.assign.assigned.replace('{email}', homonymTwo.email!)),
    ).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(puts(mock)).toHaveLength(1);
    expect(puts(mock)[0]?.url).toBe(`/projects/${testProject.id}/members/${homonymTwo.user_id}`);
  });
  it('shows only the shared error banner and keeps the selection for retry after revalidation', async () => {
    const mock = setProjectMembersMock({
      assign: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    await user.type(input, 'jose');
    await user.keyboard('{ArrowDown}{Enter}');
    await user.click(screen.getByRole('button', { name: copy.assign.submit }));

    await waitFor(() => expect(gets(mock).length).toBeGreaterThan(2));
    expect(projectContextState.reload).toHaveBeenCalled();
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent(commonMessages.errors.forbidden);
    expect(alert.closest('[data-save-outcome="error"]')).toBeInTheDocument();
    expect(screen.queryByText(copy.assign.assigned)).toBeNull();
    expect(screen.getByRole('combobox', { name: copy.assign.fieldLabel })).toHaveValue(
      'José Álvarez',
    );
    expect(screen.getByRole('button', { name: copy.assign.submit })).toBeEnabled();
  });

  it('never assigns a candidate that a refreshed snapshot promotes out of the list', async () => {
    const { mock, members } = setMutableProjectMembersMock();
    const user = userEvent.setup();
    const { queryClient } = renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    await user.type(input, 'mario.rossi1@example.com');
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymOne.name);

    members.find((member) => member.user_id === homonymOne.user_id)!.role = 'admin';
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() => expect(screen.getAllByText(copy.badges.admin)).toHaveLength(3));

    expect(screen.getByRole('combobox', { name: copy.assign.fieldLabel })).toHaveValue('');
    fireEvent.submit(
      screen.getByRole('combobox', { name: copy.assign.fieldLabel }).closest('form')!,
    );
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(puts(mock)).toHaveLength(0);
    expect(
      screen.queryByText(copy.assign.assigned.replace('{email}', homonymOne.email!)),
    ).toBeNull();
  });

  it('never assigns a candidate that the refreshed snapshot shows as already assigned', async () => {
    const { mock, assignments } = setMutableProjectMembersMock();
    const user = userEvent.setup();
    const { queryClient } = renderProjectMembers(sectionTree());

    const input = await screen.findByRole('combobox', { name: copy.assign.fieldLabel });
    await waitFor(() => expect(input).toBeEnabled());
    await user.type(input, 'mario.rossi1@example.com');
    await user.keyboard('{Enter}');
    expect(input).toHaveValue(homonymOne.name);

    assignments.push(assignmentFor(homonymOne, 'pmx_pm_race'));
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: removeActionName(homonymOne.email!) }),
      ).toBeInTheDocument(),
    );

    fireEvent.submit(
      screen.getByRole('combobox', { name: copy.assign.fieldLabel }).closest('form')!,
    );
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(puts(mock)).toHaveLength(0);
    expect(
      screen.queryByText(copy.assign.assigned.replace('{email}', homonymOne.email!)),
    ).toBeNull();
  });
});

describe('project member removal actions', () => {
  it('removes only the project assignment and warns that keys stay valid', async () => {
    const mock = setProjectMembersMock({ csrfTokens: ['csrf-remove-ui-1'] });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText(copy.remove.title)).toBeInTheDocument();
    expect(
      within(dialog).getByText(copy.remove.description.replace('{email}', assignedUser.email!)),
    ).toBeInTheDocument();
    expect(within(dialog).getByText(copy.remove.keysWarning)).toBeInTheDocument();
    const keysLink = within(dialog).getByRole('link', { name: copy.remove.keysLink });
    expect(keysLink).toHaveAttribute(
      'href',
      `/api-keys?company=${testCompany.id}&project=${testProject.id}`,
    );

    await user.click(within(dialog).getByRole('button', { name: copy.remove.confirm }));

    expect(await screen.findByText(copy.remove.removed)).toBeInTheDocument();
    expect(deletes(mock)).toHaveLength(1);
    expect(deletes(mock)[0]?.url).toBe(
      `/projects/${testProject.id}/members/${assignedUser.user_id}`,
    );
    expect(headerValue(deletes(mock)[0]!.headers, 'X-CSRF-TOKEN')).toBe('csrf-remove-ui-1');
    expect(
      mock.requests.some(
        (request) => request.method === 'delete' && request.url.includes('/companies/'),
      ),
    ).toBe(false);
    expect(mock.requests.some((request) => request.url.includes('api-keys'))).toBe(false);
    await waitFor(() => expect(screen.queryByText(assignedUser.name!)).toBeNull());
  });

  it('cancels the confirmation without touching the assignment', async () => {
    const mock = setProjectMembersMock();
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.cancel }),
    );

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(deletes(mock)).toHaveLength(0);
    expect(screen.getByText(assignedUser.name!)).toBeInTheDocument();
  });

  it('renders the keys warning link for runtime basePath resolution and cancels safely', async () => {
    const mock = setProjectMembersMock();
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).getByText(copy.remove.keysWarning)).toBeInTheDocument();

    const keysLink = within(dialog).getByRole('link', { name: copy.remove.keysLink });
    expect(keysLink).toHaveAttribute(
      'href',
      `/api-keys?company=${testCompany.id}&project=${testProject.id}`,
    );

    await user.click(within(dialog).getByRole('button', { name: copy.remove.cancel }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(deletes(mock)).toHaveLength(0);
    expect(mock.requests.some((request) => request.url.includes('api-keys'))).toBe(false);
    expect(screen.getByText(assignedUser.name!)).toBeInTheDocument();
  });

  it('sends a single removal when the confirmation fires twice in one tick', async () => {
    const mock = setProjectMembersMock();
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    const confirm = within(screen.getByRole('dialog')).getByRole('button', {
      name: copy.remove.confirm,
    });
    act(() => {
      confirm.dispatchEvent(clickEvent());
      confirm.dispatchEvent(clickEvent());
    });

    expect(await screen.findByText(copy.remove.removed)).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(deletes(mock)).toHaveLength(1);
  });

  it('shows the permission error and revalidates the snapshot after a 403', async () => {
    const mock = setProjectMembersMock({
      remove: {
        status: 403,
        body: { error: { type: 'forbidden', message: 'Forbidden.' } },
      },
    });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.forbidden);
    expect(screen.queryByText(copy.remove.removed)).toBeNull();
    expect(projectContextState.reload).toHaveBeenCalled();
    await waitFor(() => expect(gets(mock).length).toBeGreaterThan(2));
  });

  it('ignores a completion that arrives after the scope changed', async () => {
    const mock = setProjectMembersMock({ remove: { status: 204, delayMs: 60 } });
    const user = userEvent.setup();
    const { rerender } = renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );
    rerender(sectionTree('prj_scope_b'));
    await new Promise((resolve) => setTimeout(resolve, 120));

    expect(deletes(mock)).toHaveLength(1);
    expect(deletes(mock)[0]?.url).toBe(
      `/projects/${testProject.id}/members/${assignedUser.user_id}`,
    );
    expect(screen.queryByText(copy.remove.removed)).toBeNull();
    expect(await screen.findByRole('table', { name: copy.listLabel })).toBeInTheDocument();
  });

  it('keeps a single request and stays silent when unmounted mid-write', async () => {
    const mock = setProjectMembersMock({ remove: { status: 204, delayMs: 60 } });
    const user = userEvent.setup();
    const { unmount } = renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );
    unmount();
    await new Promise((resolve) => setTimeout(resolve, 120));

    expect(deletes(mock)).toHaveLength(1);
    expect(screen.queryByText(copy.remove.removed)).toBeNull();
  });

  it('blocks navigation while a write is pending and releases it afterwards', async () => {
    setProjectMembersMock({ remove: { status: 204, delayMs: 60 } });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );

    expect(confirmNavigationLeave()).toBe(false);
    expect(screen.getAllByRole('button', { name: copy.removePending })).not.toHaveLength(0);
    expect(await screen.findByText(copy.remove.removed)).toBeInTheDocument();
    await waitFor(() => expect(confirmNavigationLeave()).toBe(true));
  });

  it('clamps the merged pagination when a removal shrinks the list', async () => {
    const extras = extraCompanyMembers(8);
    setProjectMembersMock({
      companyMembers: [...defaultCompanyMembers(), ...extras],
      assignments: [...defaultAssignments(), ...assignmentsForMembers(extras)],
    });
    const user = userEvent.setup();
    renderProjectMembers(sectionTree());

    await screen.findByRole('table', { name: copy.listLabel });
    const nav = screen.getByRole('navigation', { name: copy.pagination.label });
    expect(within(nav).getByText('Pagina 1 di 2')).toBeInTheDocument();
    fireEvent.click(within(nav).getByRole('button', { name: copy.pagination.next }));
    expect(await screen.findByText('Pagina 2 di 2')).toBeInTheDocument();

    const removeButtons = screen.getAllByRole('button', { name: /^Rimuovi/ });
    expect(removeButtons).toHaveLength(1);
    await user.click(removeButtons[0]!);
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );

    await waitFor(() =>
      expect(screen.queryByRole('navigation', { name: copy.pagination.label })).toBeNull(),
    );
    expect(screen.getByText(adminSelf.name!)).toBeInTheDocument();
  });

  it('never removes a target promoted to admin while the dialog is open', async () => {
    const { mock, members } = setMutableProjectMembersMock();
    const user = userEvent.setup();
    const { queryClient } = renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    members.find((member) => member.user_id === assignedUser.user_id)!.role = 'admin';
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: removeActionName(assignedUser.email!) }),
      ).toBeNull(),
    );

    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );

    expect(deletes(mock)).toHaveLength(0);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByText(copy.remove.accessChanged)).toBeInTheDocument();
    const row = screen.getByText(assignedUser.name!).closest('tr')!;
    expect(within(row).getByText(copy.badges.admin)).toBeInTheDocument();
    expect(within(row).queryByRole('button')).toBeNull();
  });

  it('never removes a target that vanished from the refreshed snapshot', async () => {
    const { mock, assignments } = setMutableProjectMembersMock();
    const user = userEvent.setup();
    const { queryClient } = renderProjectMembers(sectionTree());

    await user.click(
      await screen.findByRole('button', { name: removeActionName(assignedUser.email!) }),
    );
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    const index = assignments.findIndex((row) => row.user_id === assignedUser.user_id);
    assignments.splice(index, 1);
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: removeActionName(assignedUser.email!) }),
      ).toBeNull(),
    );

    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: copy.remove.confirm }),
    );

    expect(deletes(mock)).toHaveLength(0);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByText(copy.remove.accessChanged)).toBeInTheDocument();
    expect(screen.queryByText(assignedUser.name!)).toBeNull();
  });
});
