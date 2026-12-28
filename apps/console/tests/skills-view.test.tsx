import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import skillsMessages from '../messages/it/skills.json';
import commonMessages from '../messages/it/common.json';
import { ProjectSkillsView } from '@/components/skills/project-skills-view';
import { ApiError } from '@/lib/api/errors';
import {
  createProjectSkill,
  deleteProjectSkill,
  getProjectSkill,
  listProjectSkills,
  projectSkillQueryKey,
  projectSkillsQueryKey,
  updateProjectSkill,
} from '@/lib/skills/service';
import type { ProjectSkill } from '@/lib/skills/schemas';
import { createTestQueryClient, renderWithProviders } from './helpers';

const navigation = vi.hoisted(() => ({
  search: 'company=cmp-a&project=prj-a',
  pathname: '/skills',
  push: vi.fn(),
  replace: vi.fn(),
  context: null as unknown,
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ push: navigation.push, replace: navigation.replace }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => new URLSearchParams(navigation.search),
}));

vi.mock('@/lib/tenancy/project-context', async () => {
  const actual = await vi.importActual<typeof import('@/lib/tenancy/project-context')>(
    '@/lib/tenancy/project-context',
  );
  return {
    ...actual,
    useProjectContext: () => navigation.context as ReturnType<typeof actual.useProjectContext>,
  };
});

vi.mock('@/lib/skills/service', async () => {
  const actual =
    await vi.importActual<typeof import('@/lib/skills/service')>('@/lib/skills/service');
  return {
    ...actual,
    createProjectSkill: vi.fn(),
    deleteProjectSkill: vi.fn(),
    getProjectSkill: vi.fn(),
    listProjectSkills: vi.fn(),
    updateProjectSkill: vi.fn(),
  };
});

const scope = { companyId: 'cmp-a', projectId: 'prj-a' };
const otherScope = { companyId: 'cmp-b', projectId: 'prj-b' };

const skill: ProjectSkill = {
  id: 'skl-a',
  project_id: scope.projectId,
  created_by_user_id: null,
  name: 'review-guide',
  description: 'Istruzioni di revisione',
  content: '# Istruzioni\n\nConserva il Markdown.  \n',
  created_at: '2026-10-27T09:00:00.000000Z',
  updated_at: '2026-10-27T09:00:00.000000Z',
};

const contentMatchSkill: ProjectSkill = {
  ...skill,
  id: 'skl-b',
  name: 'other-guide',
  description: null,
  content: '# Ricerca segreta',
};

const createdSkill: ProjectSkill = {
  ...skill,
  id: 'skl-created',
  name: 'new-guide',
  description: '  Descrizione  ',
  content: '# Nuova guida\n',
};

const mockedCreate = vi.mocked(createProjectSkill);
const mockedDelete = vi.mocked(deleteProjectSkill);
const mockedGet = vi.mocked(getProjectSkill);
const mockedList = vi.mocked(listProjectSkills);
const mockedUpdate = vi.mocked(updateProjectSkill);

function contextFor(projectScope: typeof scope) {
  return {
    scope: projectScope,
    scopeKey: `${projectScope.companyId}:${projectScope.projectId}`,
    hrefFor: (path: string, extra?: Record<string, string>) => {
      const params = new URLSearchParams({
        company: projectScope.companyId,
        project: projectScope.projectId,
      });
      for (const [key, value] of Object.entries(extra ?? {})) {
        params.set(key, value);
      }
      return `${path}?${params.toString()}`;
    },
  };
}

function renderSkills(search = 'company=cmp-a&project=prj-a') {
  navigation.search = search;
  const queryClient = createTestQueryClient();
  const result = renderWithProviders(<ProjectSkillsView />, { queryClient });
  return { ...result, queryClient };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function clickLink(link: HTMLElement): boolean {
  const click = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
  let preventedByHandler: boolean | undefined;
  const record = () => {
    preventedByHandler = click.defaultPrevented;
  };
  const swallow = (event: Event) => event.preventDefault();
  document.addEventListener('click', record);
  document.addEventListener('click', swallow);
  link.dispatchEvent(click);
  document.removeEventListener('click', record);
  document.removeEventListener('click', swallow);
  return preventedByHandler === true;
}

beforeEach(() => {
  vi.clearAllMocks();
  navigation.search = 'company=cmp-a&project=prj-a';
  navigation.pathname = '/skills';
  navigation.context = contextFor(scope);
  mockedList.mockResolvedValue([skill, contentMatchSkill]);
  mockedGet.mockResolvedValue(skill);
  mockedCreate.mockResolvedValue(createdSkill);
  mockedUpdate.mockImplementation(async ({ body }) => ({ ...skill, ...body }));
  mockedDelete.mockResolvedValue(undefined);
});

afterEach(() => {
  vi.restoreAllMocks();
});

describe('project skills list', () => {
  it('keeps the skills route empty until project scope is ready', () => {
    navigation.context = { ...contextFor(scope), scope: null, scopeKey: null };
    renderSkills();

    expect(mockedList).not.toHaveBeenCalled();
    expect(
      screen.queryByRole('heading', { level: 1, name: skillsMessages.title }),
    ).not.toBeInTheDocument();
  });

  it('loads project-scoped skills, explains runtime access and searches Markdown content as text', async () => {
    const user = userEvent.setup();
    renderSkills();

    expect(
      await screen.findByRole('heading', { level: 1, name: skillsMessages.title }),
    ).toBeInTheDocument();
    expect(screen.getByText(skillsMessages.notice.badge)).toBeInTheDocument();
    expect(screen.getByText(skillsMessages.notice.body)).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('2 skill');
    expect(screen.getByText('review-guide')).toBeInTheDocument();
    expect(mockedList).toHaveBeenCalledWith(
      expect.objectContaining({ projectId: scope.projectId }),
    );

    await user.type(screen.getByRole('searchbox'), 'Ricerca segreta');
    expect(screen.getByText('other-guide')).toBeInTheDocument();
    expect(screen.queryByText('review-guide')).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('1 skill');
    expect(screen.queryByRole('heading', { name: '# Ricerca segreta' })).not.toBeInTheDocument();
  });

  it('shows a filtered empty state with a clear-search action', async () => {
    const user = userEvent.setup();
    renderSkills();
    await screen.findByText('review-guide');

    await user.type(screen.getByRole('searchbox'), 'inesistente');
    expect(screen.getByText(skillsMessages.list.filteredEmptyTitle)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: skillsMessages.list.clearSearch }));
    expect(screen.getByText('review-guide')).toBeInTheDocument();
  });

  it('shows the empty state and routes create actions through the selected project context', async () => {
    mockedList.mockResolvedValue([]);
    const user = userEvent.setup();
    renderSkills();

    expect(await screen.findByText(skillsMessages.list.emptyTitle)).toBeInTheDocument();
    await user.click(
      screen.getAllByRole('button', {
        name: skillsMessages.actions.create,
      })[0] as HTMLButtonElement,
    );
    expect(navigation.push).toHaveBeenCalledWith('/skills?company=cmp-a&project=prj-a&skill=new');
  });

  it('announces loading and retries a failed project list read', async () => {
    const pending = deferred<ProjectSkill[]>();
    mockedList.mockReturnValueOnce(pending.promise).mockResolvedValue([skill]);
    const user = userEvent.setup();
    const rendered = renderSkills();

    expect(screen.getByRole('status')).toHaveTextContent(skillsMessages.list.loading);
    await act(async () => pending.resolve([skill]));
    expect(await screen.findByText('review-guide')).toBeInTheDocument();

    rendered.unmount();
    mockedList.mockRejectedValueOnce(new ApiError('unavailable', 503));
    const failed = renderSkills();
    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.unavailable);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));
    await waitFor(() => expect(mockedList).toHaveBeenCalledTimes(3));
    expect(await screen.findByText('review-guide')).toBeInTheDocument();
    failed.unmount();
  });

  it('confirms list deletion, updates only the captured scope cache, and handles API errors', async () => {
    const user = userEvent.setup();
    const rendered = renderSkills();
    await screen.findByText('review-guide');
    const secondaryListKey = projectSkillsQueryKey(otherScope);
    const secondarySkill = { ...skill, id: 'skl-other-project', project_id: otherScope.projectId };
    rendered.queryClient.setQueryData(secondaryListKey, [secondarySkill]);
    rendered.queryClient.setQueryData(projectSkillQueryKey(scope, skill.id), skill);

    await user.click(
      screen.getByRole('button', {
        name: skillsMessages.list.deleteSkill.replace('{name}', skill.name),
      }),
    );
    expect(screen.getByRole('dialog')).toHaveTextContent(skill.name);
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.cancel }));
    expect(mockedDelete).not.toHaveBeenCalled();

    mockedDelete.mockRejectedValueOnce(new ApiError('conflict', 409));
    await user.click(
      screen.getByRole('button', {
        name: skillsMessages.list.deleteSkill.replace('{name}', skill.name),
      }),
    );
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.deleteConfirm }));
    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.conflict);
    expect(screen.getByText('review-guide')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.dismiss }));
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();

    mockedDelete.mockResolvedValueOnce(undefined);
    await user.click(
      screen.getByRole('button', {
        name: skillsMessages.list.deleteSkill.replace('{name}', skill.name),
      }),
    );
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.deleteConfirm }));
    await waitFor(() => expect(screen.queryByText('review-guide')).not.toBeInTheDocument());
    expect(mockedDelete).toHaveBeenLastCalledWith({
      projectId: scope.projectId,
      skillId: skill.id,
    });
    expect(rendered.queryClient.getQueryData(secondaryListKey)).toEqual([secondarySkill]);
    expect(
      rendered.queryClient.getQueryData(projectSkillQueryKey(scope, skill.id)),
    ).toBeUndefined();
  });
});

describe('project skill editor', () => {
  it('loads Markdown into a plain textarea and keeps all human fields editable', async () => {
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    renderSkills(navigation.search);

    expect(
      await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle }),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(skillsMessages.editor.content)).toHaveValue(skill.content);
    expect(screen.getByLabelText(skillsMessages.editor.name)).toBeEnabled();
    expect(screen.getByLabelText(skillsMessages.editor.description)).toBeEnabled();
    expect(screen.getByText(skillsMessages.notice.badge)).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '# Istruzioni' })).not.toBeInTheDocument();
    expect(mockedGet).toHaveBeenCalledWith(
      expect.objectContaining({ projectId: scope.projectId, skillId: skill.id }),
    );
  });

  it('announces detail loading until the scoped resource is ready', async () => {
    const pending = deferred<ProjectSkill>();
    mockedGet.mockReturnValueOnce(pending.promise);
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    renderSkills(navigation.search);

    expect(screen.getByRole('status')).toHaveTextContent(skillsMessages.editor.loading);
    await act(async () => pending.resolve(skill));
    expect(
      await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle }),
    ).toBeInTheDocument();
  });

  it('shows the typed 404 state and retries a foreign or missing skill detail', async () => {
    mockedGet.mockRejectedValueOnce(new ApiError('notFound', 404)).mockResolvedValue(skill);
    navigation.search = 'company=cmp-a&project=prj-a&skill=skl-foreign';
    const user = userEvent.setup();
    renderSkills(navigation.search);

    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.notFound);
    await user.click(screen.getByRole('button', { name: commonMessages.actions.retry }));
    expect(
      await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle }),
    ).toBeInTheDocument();
  });

  it('focuses local validation errors and sends no request for invalid create data', async () => {
    navigation.search = 'company=cmp-a&project=prj-a&skill=new';
    const user = userEvent.setup();
    renderSkills(navigation.search);

    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.createTitle });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveCreate }));
    expect(screen.getByRole('alert')).toHaveTextContent(skillsMessages.editor.errors.summary);
    await waitFor(() => expect(screen.getByLabelText(skillsMessages.editor.name)).toHaveFocus());
    expect(screen.getByText(skillsMessages.editor.errors.nameInvalid)).toBeInTheDocument();
    expect(screen.getByText(skillsMessages.editor.errors.descriptionRequired)).toBeInTheDocument();
    expect(screen.getByText(skillsMessages.editor.errors.contentRequired)).toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('validates reserved names and Unicode character limits before submitting', async () => {
    navigation.search = 'company=cmp-a&project=prj-a&skill=new';
    const user = userEvent.setup();
    renderSkills(navigation.search);
    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.createTitle });

    fireEvent.change(screen.getByLabelText(skillsMessages.editor.name), {
      target: { value: 'read_skills' },
    });
    fireEvent.change(screen.getByLabelText(skillsMessages.editor.description), {
      target: { value: '💡'.repeat(65536) },
    });
    fireEvent.change(screen.getByLabelText(skillsMessages.editor.content), {
      target: { value: '💡'.repeat(65536) },
    });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveCreate }));

    expect(screen.getByText(skillsMessages.editor.errors.nameReserved)).toBeInTheDocument();
    expect(screen.getByText(skillsMessages.editor.errors.descriptionTooLong)).toBeInTheDocument();
    expect(screen.getByText(skillsMessages.editor.errors.contentTooLong)).toBeInTheDocument();
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('rejects NUL characters in Markdown without changing the draft', async () => {
    navigation.search = 'company=cmp-a&project=prj-a&skill=new';
    const user = userEvent.setup();
    renderSkills(navigation.search);
    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.createTitle });
    await user.type(screen.getByLabelText(skillsMessages.editor.name), 'safe-guide');
    fireEvent.change(screen.getByLabelText(skillsMessages.editor.content), {
      target: { value: 'test\0content' },
    });

    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveCreate }));

    expect(screen.getByText(skillsMessages.editor.errors.contentContainsNull)).toBeInTheDocument();
    expect(screen.getByLabelText(skillsMessages.editor.content)).toHaveValue('test\0content');
    expect(mockedCreate).not.toHaveBeenCalled();
  });

  it('creates a skill without owner fields and scopes the cache and next route', async () => {
    navigation.search = 'company=cmp-a&project=prj-a&skill=new';
    const user = userEvent.setup();
    const rendered = renderSkills(navigation.search);

    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.createTitle });
    await user.type(screen.getByLabelText(skillsMessages.editor.name), 'new-guide');
    fireEvent.change(screen.getByLabelText(skillsMessages.editor.description), {
      target: { value: '  Descrizione  ' },
    });
    fireEvent.change(screen.getByLabelText(skillsMessages.editor.content), {
      target: { value: '\n# Nuova guida\n  ' },
    });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveCreate }));

    await waitFor(() =>
      expect(mockedCreate).toHaveBeenCalledWith({
        projectId: scope.projectId,
        body: { name: 'new-guide', description: '  Descrizione  ', content: '\n# Nuova guida\n  ' },
      }),
    );
    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith('/skills?company=cmp-a&project=prj-a'),
    );
    expect(rendered.queryClient.getQueryData(projectSkillQueryKey(scope, createdSkill.id))).toEqual(
      createdSkill,
    );
  });

  it('keeps a legacy description empty and requires a real value before saving edits', async () => {
    const legacy = { ...skill, description: null };
    mockedGet.mockResolvedValueOnce(legacy);
    const user = userEvent.setup();
    renderSkills(`company=cmp-a&project=prj-a&skill=${legacy.id}`);
    const description = await screen.findByLabelText(skillsMessages.editor.description);
    expect(description).toHaveValue('');
    expect(description).toHaveAttribute('aria-required', 'true');
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));
    expect(description).toHaveFocus();
    expect(mockedUpdate).not.toHaveBeenCalled();
    mockedUpdate.mockResolvedValueOnce({ ...legacy, description: 'Quando rivedi un documento.' });
    await user.type(description, 'Quando rivedi un documento.');
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));
    await waitFor(() =>
      expect(mockedUpdate).toHaveBeenCalledWith({
        projectId: scope.projectId,
        skillId: legacy.id,
        body: { description: 'Quando rivedi un documento.' },
      }),
    );
  });

  it('does not mark the description saved if an OK response still contains the legacy value', async () => {
    const legacy = { ...skill, description: null };
    mockedGet.mockResolvedValueOnce(legacy);
    mockedUpdate.mockResolvedValueOnce(legacy);
    const user = userEvent.setup();
    renderSkills(`company=cmp-a&project=prj-a&skill=${legacy.id}`);
    const description = await screen.findByLabelText(skillsMessages.editor.description);
    await user.type(description, 'Quando rivedi un documento.');
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));
    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.server);
    expect(description).toHaveValue('Quando rivedi un documento.');
    expect(screen.queryByText(skillsMessages.editor.saved)).not.toBeInTheDocument();
  });

  it('shows no changes and sends only a changed field on edit', async () => {
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    const user = userEvent.setup();
    const rendered = renderSkills(navigation.search);
    rendered.queryClient.setQueryData(projectSkillsQueryKey(otherScope), [contentMatchSkill]);

    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));
    expect(await screen.findByText(skillsMessages.editor.noChanges)).toHaveAttribute(
      'role',
      'status',
    );
    expect(mockedUpdate).not.toHaveBeenCalled();

    const content = screen.getByLabelText(skillsMessages.editor.content);
    fireEvent.change(content, { target: { value: '\n# Modificato\n  ' } });
    mockedUpdate.mockResolvedValueOnce({ ...skill, content: '\n# Modificato\n  ' });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));

    await waitFor(() =>
      expect(mockedUpdate).toHaveBeenCalledWith({
        projectId: scope.projectId,
        skillId: skill.id,
        body: { content: '\n# Modificato\n  ' },
      }),
    );
    expect(rendered.queryClient.getQueryData(projectSkillQueryKey(scope, skill.id))).toMatchObject({
      content: '\n# Modificato\n  ',
    });
    expect(rendered.queryClient.getQueryData(projectSkillsQueryKey(otherScope))).toEqual([
      contentMatchSkill,
    ]);
  });

  it('keeps a rejected 422 draft and exposes server field errors', async () => {
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    mockedUpdate.mockRejectedValueOnce(
      new ApiError('validation', 422, { name: ['Il nome è già usato.'] }),
    );
    const user = userEvent.setup();
    renderSkills(navigation.search);
    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle });

    const name = screen.getByLabelText(skillsMessages.editor.name);
    await user.clear(name);
    await user.type(name, 'other-guide');
    const focusOrder: string[] = [];
    const observer = new MutationObserver(() => {
      requestAnimationFrame(() => focusOrder.push('description rendered'));
    });
    observer.observe(name, { attributeFilter: ['aria-describedby'] });
    name.addEventListener('focus', () => focusOrder.push('focus'), { once: true });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));
    await waitFor(() => expect(name).toHaveFocus());
    observer.disconnect();
    expect(focusOrder).toEqual(['description rendered', 'focus']);
    expect(name).toHaveAttribute('aria-invalid', 'true');
    expect(name).toHaveAccessibleDescription(
      `${skillsMessages.editor.nameHint} Il nome è già usato.`,
    );

    expect(await screen.findByRole('alert')).toHaveTextContent(
      commonMessages.errors.saveValidation,
    );
    expect(screen.getByText('Il nome è già usato.')).toBeInTheDocument();
    expect(name).toHaveValue('other-guide');
  });

  it('clears the previous error while a keyboard retry is pending', async () => {
    const pending = deferred<ProjectSkill>();
    mockedUpdate
      .mockRejectedValueOnce(new ApiError('unavailable', 503))
      .mockReturnValueOnce(pending.promise);
    const user = userEvent.setup();
    renderSkills(`company=cmp-a&project=prj-a&skill=${skill.id}`);
    const content = await screen.findByLabelText(skillsMessages.editor.content);
    const save = screen.getByRole('button', { name: skillsMessages.actions.saveEdit });
    await user.type(content, 'Bozza');
    await user.tab();
    expect(save).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.unavailable);
    await user.type(content, ' corretta');
    await user.tab();
    expect(save).toHaveFocus();
    await user.keyboard('{Enter}');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    expect(save).toBeDisabled();
    await act(async () => pending.resolve({ ...skill, content: `${skill.content}Bozza corretta` }));
    expect(await screen.findByText(skillsMessages.editor.saved)).toBeVisible();
    expect(mockedUpdate).toHaveBeenCalledTimes(2);
  });

  it('guards dirty navigation and blocks leaving during a pending save', async () => {
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    const pending = deferred<ProjectSkill>();
    mockedUpdate.mockReturnValueOnce(pending.promise);
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const user = userEvent.setup();
    renderSkills(navigation.search);
    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle });

    const content = screen.getByLabelText(skillsMessages.editor.content);
    fireEvent.change(content, { target: { value: `${skill.content}Bozza` } });
    const back = screen.getByRole('link', { name: skillsMessages.actions.back });
    expect(clickLink(back)).toBe(true);
    expect(confirmSpy).toHaveBeenCalledWith(skillsMessages.editor.leaveWarning);
    expect(navigation.push).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: skillsMessages.actions.saveEdit }));
    expect(screen.getByRole('button', { name: skillsMessages.actions.saving })).toBeDisabled();
    expect(screen.getByLabelText(skillsMessages.editor.name)).toBeDisabled();
    const form = content.closest('form') as HTMLFormElement;
    fireEvent.submit(form);
    fireEvent.submit(form);
    expect(mockedUpdate).toHaveBeenCalledTimes(1);
    confirmSpy.mockClear();
    expect(clickLink(back)).toBe(true);
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(navigation.push).not.toHaveBeenCalled();

    await act(async () => pending.resolve({ ...skill, content: `${skill.content}Bozza` }));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: skillsMessages.actions.saveEdit })).toBeEnabled(),
    );
    confirmSpy.mockRestore();
  });

  it('allows deletion cancellation and retry after a failed delete', async () => {
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    mockedDelete
      .mockRejectedValueOnce(new ApiError('server', 500))
      .mockResolvedValueOnce(undefined);
    const user = userEvent.setup();
    renderSkills(navigation.search);
    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle });

    await user.click(screen.getByRole('button', { name: skillsMessages.actions.delete }));
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: skillsMessages.actions.cancel,
      }),
    );
    expect(mockedDelete).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', { name: skillsMessages.actions.delete }));
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.deleteConfirm }));
    expect(await screen.findByRole('alert')).toHaveTextContent(commonMessages.errors.server);
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.dismiss }));
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.deleteConfirm }));

    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith('/skills?company=cmp-a&project=prj-a'),
    );
    expect(mockedDelete).toHaveBeenCalledTimes(2);
  });

  it('confirms deletion, prevents duplicate requests, and retains other project caches', async () => {
    navigation.search = `company=cmp-a&project=prj-a&skill=${skill.id}`;
    const pending = deferred<void>();
    let deleted = false;
    mockedGet.mockImplementation(async () => {
      if (deleted) {
        throw new ApiError('notFound', 404);
      }
      return skill;
    });
    mockedDelete.mockImplementationOnce(async () => {
      await pending.promise;
      deleted = true;
    });
    const rendered = renderSkills(navigation.search);
    const otherSkill = { ...skill, id: 'skl-other', project_id: otherScope.projectId };
    rendered.queryClient.setQueryData(projectSkillsQueryKey(otherScope), [otherSkill]);
    rendered.queryClient.setQueryData(projectSkillQueryKey(scope, skill.id), skill);
    const user = userEvent.setup();

    await screen.findByRole('heading', { level: 1, name: skillsMessages.editor.editTitle });
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.delete }));
    expect(screen.getByRole('dialog')).toHaveTextContent(skill.name);
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.deleteConfirm }));
    await user.click(screen.getByRole('button', { name: skillsMessages.actions.deleteConfirm }));
    expect(mockedDelete).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    await act(async () => pending.resolve());
    await waitFor(() =>
      expect(navigation.replace).toHaveBeenCalledWith('/skills?company=cmp-a&project=prj-a'),
    );
    navigation.search = 'company=cmp-a&project=prj-a';
    rendered.rerender(<ProjectSkillsView />);
    expect(await screen.findByText('other-guide')).toBeInTheDocument();
    expect(
      rendered.queryClient.getQueryData(projectSkillQueryKey(scope, skill.id)),
    ).toBeUndefined();
    expect(rendered.queryClient.getQueryData(projectSkillsQueryKey(otherScope))).toEqual([
      otherSkill,
    ]);
  });
});
