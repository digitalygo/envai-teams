import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import TestChatPage from '@/app/(management)/team/test/page';
import { TestChatSession } from '@/components/test-chat/test-chat-session';
import { TestChatView } from '@/components/test-chat/test-chat-view';
import { ManagementUserProvider } from '@/components/shell/management-user';
import { messages } from '@/i18n/messages';
import { ApiError } from '@/lib/api/errors';
import { getTeam, teamQueryKey } from '@/lib/teams/service';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import type { TenancyScope } from '@/lib/tenancy/project-context';
import { createChatState } from '@/lib/test-chat/reducer';
import type { useTestChat } from '@/lib/test-chat/use-test-chat';
import { listWorkspaces, workspacesQueryKey } from '@/lib/workspaces/service';
import type { Workspace } from '@/lib/workspaces/schemas';
import {
  renderWithProviders,
  secondaryProject,
  testCompany,
  testProject,
  testUser,
} from './helpers';
import { testTeam } from './teams-fixtures';

const mocks = vi.hoisted(() => ({
  searchParams: new URLSearchParams(),
  useChat: vi.fn(),
  useProject: vi.fn(),
}));

vi.mock('next/navigation', () => ({
  useSearchParams: () => mocks.searchParams,
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), prefetch: vi.fn() }),
  usePathname: () => '/team/test',
}));
vi.mock('@/lib/test-chat/use-test-chat', () => ({ useTestChat: mocks.useChat }));
vi.mock('@/lib/tenancy/project-context', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/tenancy/project-context')>()),
  useProjectContext: mocks.useProject,
}));
vi.mock('@/lib/teams/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/teams/service')>()),
  getTeam: vi.fn(),
}));
vi.mock('@/lib/workspaces/service', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/lib/workspaces/service')>()),
  listWorkspaces: vi.fn(),
}));

const copy = messages.testChat;
const workspace: Workspace = { id: 'workspace-one', name: 'Sandbox di ricerca' };
const secondWorkspace: Workspace = { id: 'workspace-two', name: 'Sandbox separato' };
const originalScope: TenancyScope = { companyId: testCompany.id, projectId: testProject.id };
const context: {
  scope: TenancyScope | null;
  hrefFor: (path: string, extra?: Readonly<Record<string, string>>) => string;
} = {
  scope: originalScope,
  hrefFor: (path, extra) =>
    `${path}?${new URLSearchParams({ company: context.scope?.companyId ?? '', project: context.scope?.projectId ?? '', ...extra })}`,
};
let chat: ReturnType<typeof useTestChat>;

function emptyChat(): ReturnType<typeof useTestChat> {
  return {
    phase: 'idle',
    chat: null,
    transcript: null,
    error: null,
    hasCredential: false,
    canAnonymize: false,
    pendingMessage: null,
    pendingProtectedTurn: false,
    outcomeUnknown: false,
    billingNotices: [],
    isActive: false,
    canSend: false,
    canStop: false,
    canReconnect: false,
    canReveal: false,
    revealEpoch: 0,
    start: vi.fn().mockResolvedValue(true),
    send: vi.fn().mockResolvedValue(true),
    stop: vi.fn().mockResolvedValue(true),
    reconnect: vi.fn().mockResolvedValue(true),
    fetchTurnDictionary: vi.fn().mockResolvedValue({}),
    close: vi.fn(),
  };
}

function connectChat(patch: Partial<ReturnType<typeof useTestChat>> = {}) {
  chat = {
    ...chat,
    phase: 'ready',
    hasCredential: true,
    canSend: true,
    chat: {
      id: 'chat-test-session',
      project_id: testProject.id,
      team_id: testTeam.id,
      workspace_id: workspace.id,
      title: null,
      created_at: '',
      updated_at: '',
    },
    transcript: createChatState('chat-test-session'),
    ...patch,
  };
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((settle) => {
    resolve = settle;
  });
  return { promise, resolve };
}

function Session() {
  return (
    <TestChatSession
      projectId={testProject.id}
      teamId={testTeam.id}
      teamName={testTeam.name}
      workspaceId={workspace.id}
      sessionIdentity={testUser.id}
    />
  );
}

function navigationPrevented(link: HTMLElement): boolean {
  const event = new MouseEvent('click', { bubbles: true, cancelable: true, button: 0 });
  let prevented = false;
  const swallow = (click: Event) => {
    prevented = click.defaultPrevented;
    click.preventDefault();
  };
  document.addEventListener('click', swallow);
  fireEvent(link, event);
  document.removeEventListener('click', swallow);
  return prevented;
}

beforeEach(() => {
  vi.clearAllMocks();
  context.scope = originalScope;
  mocks.searchParams = new URLSearchParams({ team_id: testTeam.id });
  chat = emptyChat();
  mocks.useChat.mockImplementation(() => chat);
  mocks.useProject.mockImplementation(() => context);
  vi.mocked(getTeam).mockReset().mockResolvedValue(testTeam);
  vi.mocked(listWorkspaces).mockReset().mockResolvedValue([workspace, secondWorkspace]);
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('TestChatView route and scoped loading', () => {
  it('requires a project scope before querying or rendering', () => {
    context.scope = null;
    const { container } = renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    expect(container.querySelector(':scope > :not([data-save-outcome-region])')).toBeNull();
    expect(getTeam).not.toHaveBeenCalled();
    expect(listWorkspaces).not.toHaveBeenCalled();
    expect(mocks.useChat).not.toHaveBeenCalled();
  });

  it.each([null, '', '../outside', 'team/other', '<script>', 'a'.repeat(129)])(
    'rejects the missing or invalid URL team id %s before any request',
    (teamId) => {
      mocks.searchParams = new URLSearchParams(teamId === null ? '' : { team_id: teamId });
      renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
      expect(screen.getByRole('status')).toHaveTextContent(copy.selectTeam);
      expect(getTeam).not.toHaveBeenCalled();
      expect(listWorkspaces).not.toHaveBeenCalled();
      const href = screen.getByRole('link', { name: copy.back }).getAttribute('href')!;
      expect(new URL(href, 'https://console.test').searchParams.has('team')).toBe(false);
    },
  );

  it('loads the requested team and requires an explicit workspace before offering the automatic credential', async () => {
    const { queryClient } = renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    await screen.findByRole('combobox', { name: copy.workspace });
    expect(screen.getByRole('heading', { name: testTeam.name })).toBeInTheDocument();
    expect(screen.getByRole('combobox')).toHaveValue('');
    expect(screen.queryByRole('button', { name: copy.credential.connect })).not.toBeInTheDocument();
    expect(mocks.useChat).not.toHaveBeenCalled();
    expect(getTeam).toHaveBeenCalledWith({
      projectId: testProject.id,
      teamId: testTeam.id,
      signal: expect.any(AbortSignal),
    });
    expect(listWorkspaces).toHaveBeenCalledWith({
      projectId: testProject.id,
      signal: expect.any(AbortSignal),
    });
    expect(queryClient.getQueryData(teamQueryKey(originalScope, testTeam.id))).toEqual(testTeam);
    expect(queryClient.getQueryData(workspacesQueryKey(originalScope))).toEqual([
      workspace,
      secondWorkspace,
    ]);
    expect(screen.getByRole('link', { name: copy.back })).toHaveAttribute(
      'href',
      expect.stringContaining(`team=${testTeam.id}`),
    );
    await userEvent.selectOptions(screen.getByRole('combobox'), workspace.id);
    expect(screen.getByRole('button', { name: copy.credential.connect })).toBeEnabled();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(mocks.useChat).toHaveBeenLastCalledWith({
      projectId: testProject.id,
      teamId: testTeam.id,
      workspaceId: workspace.id,
      sessionIdentity: testUser.id,
    });
    expect(chat.start).not.toHaveBeenCalled();
    expect(chat.send).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: copy.credential.connect }));
    expect(chat.start).toHaveBeenCalledWith();
    expect(chat.start).toHaveBeenCalledTimes(1);
    expect(chat.send).not.toHaveBeenCalled();
  });

  it('keeps both team and workspace loading states free of the open action', async () => {
    const teamResult = deferred<typeof testTeam>();
    const workspaceResult = deferred<Workspace[]>();
    vi.mocked(getTeam).mockReturnValue(teamResult.promise);
    vi.mocked(listWorkspaces).mockReturnValue(workspaceResult.promise);
    renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    expect(screen.getByRole('status')).toHaveAttribute('aria-busy', 'true');
    expect(listWorkspaces).not.toHaveBeenCalled();
    await act(async () => teamResult.resolve(testTeam));
    await waitFor(() => expect(listWorkspaces).toHaveBeenCalled());
    expect(screen.getByRole('status')).toHaveTextContent(copy.loading);
    expect(screen.queryByRole('button', { name: copy.credential.connect })).not.toBeInTheDocument();
    await act(async () => workspaceResult.resolve([workspace]));
    await screen.findByRole('combobox');
  });

  it('shows an actionable team query error and retries without opening a chat', async () => {
    vi.mocked(getTeam).mockRejectedValueOnce(new ApiError('notFound', 404));
    renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      messages.common.errors.titles.notFound,
    );
    expect(listWorkspaces).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: messages.common.actions.retry }));
    await screen.findByRole('combobox');
    expect(getTeam).toHaveBeenCalledTimes(2);
    expect(mocks.useChat).not.toHaveBeenCalled();
  });

  it('rejects a team from a different project before loading workspace data', async () => {
    vi.mocked(getTeam).mockResolvedValue({ ...testTeam, project_id: secondaryProject.id });
    renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    expect(await screen.findByRole('alert')).toHaveTextContent(copy.errors.forbidden);
    expect(listWorkspaces).not.toHaveBeenCalled();
    expect(mocks.useChat).not.toHaveBeenCalled();
  });

  it('explains that a project without workspaces cannot start a chat', async () => {
    vi.mocked(listWorkspaces).mockResolvedValue([]);
    renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    expect(await screen.findByText(copy.noWorkspace)).toBeInTheDocument();
    expect(screen.getByText(copy.noWorkspaceBody)).toBeInTheDocument();
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
    expect(mocks.useChat).not.toHaveBeenCalled();
  });

  it('retries a workspace failure while retaining the validated team', async () => {
    vi.mocked(listWorkspaces).mockRejectedValueOnce(new ApiError('network'));
    renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    expect(await screen.findByRole('alert')).toHaveTextContent(
      messages.common.errors.titles.network,
    );
    await userEvent.click(screen.getByRole('button', { name: messages.common.actions.retry }));
    await screen.findByRole('combobox');
    expect(getTeam).toHaveBeenCalledTimes(1);
    expect(listWorkspaces).toHaveBeenCalledTimes(2);
  });

  it('guards workspace changes and back navigation, preserving declined state', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    const { rerender } = renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    await screen.findByRole('combobox');
    await userEvent.selectOptions(screen.getByRole('combobox'), workspace.id);
    connectChat();
    rerender(<TestChatView sessionIdentity={testUser.id} />);
    await userEvent.type(screen.getByRole('textbox'), 'Bozza privata');
    await userEvent.selectOptions(screen.getByRole('combobox'), secondWorkspace.id);
    expect(confirm).toHaveBeenCalledWith(copy.leaveWarning);
    expect(screen.getByRole('combobox')).toHaveValue(workspace.id);
    expect(screen.getByRole('textbox')).toHaveValue('Bozza privata');
    expect(navigationPrevented(screen.getByRole('link', { name: copy.back }))).toBe(true);
    confirm.mockReturnValue(true);
    chat = emptyChat();
    await userEvent.selectOptions(screen.getByRole('combobox'), secondWorkspace.id);
    expect(screen.getByRole('combobox')).toHaveValue(secondWorkspace.id);
    expect(screen.getByRole('button', { name: copy.credential.connect })).toBeVisible();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(mocks.useChat).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspaceId: secondWorkspace.id }),
    );
    expect(navigationPrevented(screen.getByRole('link', { name: copy.back }))).toBe(false);
  });

  it('resets workspace and the opened session when project scope changes', async () => {
    const { rerender } = renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
    await screen.findByRole('combobox');
    await userEvent.selectOptions(screen.getByRole('combobox'), workspace.id);
    connectChat();
    rerender(<TestChatView sessionIdentity={testUser.id} />);
    await userEvent.type(screen.getByRole('textbox'), 'Bozza del primo progetto');
    context.scope = { companyId: secondaryProject.company_id, projectId: secondaryProject.id };
    vi.mocked(getTeam).mockResolvedValue({
      ...testTeam,
      project_id: secondaryProject.id,
      name: 'Team progetto Beta',
    });
    rerender(<TestChatView sessionIdentity={testUser.id} />);
    await screen.findByRole('heading', { name: 'Team progetto Beta' });
    await screen.findByRole('combobox');
    expect(screen.getByRole('combobox')).toHaveValue('');
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(getTeam).toHaveBeenLastCalledWith(
      expect.objectContaining({ projectId: secondaryProject.id }),
    );
    expect(listWorkspaces).toHaveBeenLastCalledWith(
      expect.objectContaining({ projectId: secondaryProject.id }),
    );
    await userEvent.selectOptions(screen.getByRole('combobox'), workspace.id);
    expect(screen.getByRole('textbox')).toHaveValue('');
    expect(mocks.useChat).toHaveBeenLastCalledWith(
      expect.objectContaining({ projectId: secondaryProject.id }),
    );
  });

  it.each(['team', 'session'])(
    'resets workspace selection when the %s changes',
    async (changed) => {
      const { rerender } = renderWithProviders(<TestChatView sessionIdentity={testUser.id} />);
      await screen.findByRole('combobox');
      await userEvent.selectOptions(screen.getByRole('combobox'), workspace.id);
      if (changed === 'team') {
        mocks.searchParams = new URLSearchParams({ team_id: 'team-alternative' });
        vi.mocked(getTeam).mockResolvedValue({ ...testTeam, id: 'team-alternative' });
      }
      rerender(
        <TestChatView sessionIdentity={changed === 'session' ? 'next-session' : testUser.id} />,
      );
      await screen.findByRole('combobox');
      expect(screen.getByRole('combobox')).toHaveValue('');
      expect(
        screen.queryByRole('button', { name: copy.credential.connect }),
      ).not.toBeInTheDocument();
    },
  );

  it('passes the authenticated shell identity through the page route', async () => {
    renderWithProviders(
      <ManagementUserProvider user={{ ...testUser, id: 'session-from-shell' }}>
        <TestChatPage />
      </ManagementUserProvider>,
    );
    await screen.findByRole('combobox');
    await userEvent.selectOptions(screen.getByRole('combobox'), workspace.id);
    expect(mocks.useChat).toHaveBeenLastCalledWith(
      expect.objectContaining({ sessionIdentity: 'session-from-shell' }),
    );
  });
});

describe('TestChatSession connection and leave protection', () => {
  it('confirms closing a dirty session and clears the draft only after approval', async () => {
    const close = chat.close;
    vi.mocked(close).mockImplementation(() => {
      chat = { ...emptyChat(), close };
    });
    const { rerender } = renderWithProviders(<Session />);
    expect(screen.queryByRole('button', { name: copy.close })).not.toBeInTheDocument();
    connectChat();
    rerender(<Session />);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'test-only-draft' } });
    const beforeUnload = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(beforeUnload);
    expect(beforeUnload.defaultPrevented).toBe(true);
    await userEvent.click(screen.getByRole('button', { name: copy.close }));
    const dialog = screen.getByRole('dialog', { name: copy.closeTitle });
    expect(dialog).toHaveTextContent(copy.closeBody);
    await userEvent.click(within(dialog).getByRole('button', { name: copy.keepOpen }));
    expect(close).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox')).toHaveValue('test-only-draft');
    await userEvent.click(screen.getByRole('button', { name: copy.close }));
    await userEvent.click(screen.getByRole('button', { name: copy.closeConfirm }));
    expect(close).toHaveBeenCalledTimes(1);
    expect(screen.getByRole('button', { name: copy.credential.connect })).toBeVisible();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(confirmNavigationLeave()).toBe(true);
    const cleanBeforeUnload = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(cleanBeforeUnload);
    expect(cleanBeforeUnload.defaultPrevented).toBe(false);
  });

  it('opens the chat with an automatic temporary credential without creating any message', async () => {
    const { rerender } = renderWithProviders(<Session />);
    await userEvent.click(screen.getByRole('button', { name: copy.credential.connect }));
    expect(chat.start).toHaveBeenCalledWith();
    expect(chat.start).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
    expect(chat.send).not.toHaveBeenCalled();
    chat = { ...chat, phase: 'connecting' };
    rerender(<Session />);
    expect(screen.getByRole('button', { name: copy.connecting })).toBeDisabled();
    expect(screen.getByRole('status')).toHaveTextContent(copy.phase.connecting);
  });

  it('guards an established credential and draft, then closes without cancelling execution', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false);
    connectChat();
    const close = chat.close;
    const stop = chat.stop;
    vi.mocked(close).mockImplementation(() => {
      chat = { ...emptyChat(), close };
    });
    const { rerender } = renderWithProviders(<Session />);
    expect(screen.getByText(copy.liveWarning)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: copy.credential.connect })).not.toBeInTheDocument();
    expect(confirmNavigationLeave()).toBe(false);
    expect(confirm).toHaveBeenCalledWith(copy.leaveWarning);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Do not lose this draft' } });
    chat = { ...chat, hasCredential: false, phase: 'disconnected' };
    rerender(<Session />);
    expect(confirmNavigationLeave()).toBe(false);
    await userEvent.click(screen.getByRole('button', { name: copy.close }));
    await userEvent.click(screen.getByRole('button', { name: copy.closeConfirm }));
    expect(close).toHaveBeenCalledTimes(1);
    expect(stop).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: copy.credential.connect })).toBeVisible();
    expect(confirmNavigationLeave()).toBe(true);
    connectChat();
    rerender(<Session />);
    expect(screen.getByRole('textbox')).toHaveValue('');
  });

  it('shows safe errors, uncertain outcome and incomplete-history warnings, and reconnects explicitly', async () => {
    connectChat({
      phase: 'disconnected',
      canReconnect: true,
      error: { kind: 'network', outcomeUnknown: true },
      outcomeUnknown: true,
      transcript: { ...createChatState('chat-test-session'), historyIncomplete: true },
      canSend: false,
    });
    renderWithProviders(<Session />);
    expect(screen.getByText(copy.errors.network)).toBeInTheDocument();
    expect(screen.getByText(copy.unknownOutcome)).toBeInTheDocument();
    expect(screen.getByText(copy.partialHistory)).toBeInTheDocument();
    expect(screen.getAllByRole('alert')).toHaveLength(2);
    expect(screen.getByRole('button', { name: copy.send })).toBeDisabled();
    expect(chat.reconnect).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole('button', { name: copy.reconnect }));
    expect(chat.reconnect).toHaveBeenCalledTimes(1);
    expect(chat.send).not.toHaveBeenCalled();
  });

  it('does not offer reconnection after the credential was revoked', () => {
    connectChat({
      phase: 'disconnected',
      hasCredential: false,
      error: { kind: 'forbidden', outcomeUnknown: false },
      canSend: false,
    });
    renderWithProviders(<Session />);
    expect(screen.getByRole('alert')).toHaveTextContent(copy.errors.forbidden);
    expect(screen.queryByText(copy.unknownOutcome)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: copy.reconnect })).not.toBeInTheDocument();
  });
  it('offers explicit read-only reconnection for an uncertain send on an open stream', async () => {
    connectChat({ phase: 'running', outcomeUnknown: true, canReconnect: true, canSend: false });
    renderWithProviders(<Session />);
    await userEvent.click(screen.getByRole('button', { name: copy.reconnect }));
    expect(chat.reconnect).toHaveBeenCalledOnce();
    expect(chat.send).not.toHaveBeenCalled();
  });

  it('clears the draft and closes the local session on pagehide without cancelling server work', () => {
    connectChat();
    renderWithProviders(<Session />);
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'private draft' } });
    fireEvent(window, new Event('pagehide'));
    expect(chat.close).toHaveBeenCalledOnce();
    expect(chat.stop).not.toHaveBeenCalled();
    expect(screen.getByRole('textbox')).toHaveValue('');
  });

  it('keeps checked anonymize intention visible on reconnect capability loss and blocks sending until turned off or support returns', async () => {
    const sendSpy = vi.fn().mockResolvedValue(true);
    connectChat({ canAnonymize: true, send: sendSpy });
    const { rerender } = renderWithProviders(<Session />);

    const checkbox = screen.getByRole('checkbox', { name: copy.anonymizeLabel });
    await userEvent.click(checkbox);
    expect(checkbox).toBeChecked();
    const textbox = screen.getByRole('textbox');
    await userEvent.type(textbox, 'alice@example.test');

    connectChat({ canAnonymize: false, send: sendSpy });
    rerender(<Session />);

    const retainedCheckbox = screen.getByRole('checkbox', { name: copy.anonymizeLabel });
    expect(retainedCheckbox).toBeVisible();
    expect(retainedCheckbox).toBeChecked();
    expect(retainedCheckbox).toBeEnabled();
    expect(screen.getByText(copy.anonymizeUnavailable)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: copy.send })).toBeDisabled();

    await userEvent.type(screen.getByRole('textbox'), '{Enter}');
    expect(sendSpy).not.toHaveBeenCalled();

    connectChat({ canAnonymize: true, send: sendSpy });
    rerender(<Session />);
    expect(screen.getByRole('button', { name: copy.send })).toBeEnabled();
    await userEvent.click(screen.getByRole('button', { name: copy.send }));
    expect(sendSpy).toHaveBeenCalledTimes(1);
    expect(sendSpy).toHaveBeenCalledWith('alice@example.test', { anonymize: true });

    await userEvent.type(screen.getByRole('textbox'), 'plain draft');
    connectChat({ canAnonymize: false, send: sendSpy });
    rerender(<Session />);
    expect(screen.getByRole('button', { name: copy.send })).toBeDisabled();
    await userEvent.click(screen.getByRole('checkbox', { name: copy.anonymizeLabel }));
    expect(screen.queryByRole('checkbox', { name: copy.anonymizeLabel })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: copy.send })).toBeEnabled();
    await userEvent.click(screen.getByRole('button', { name: copy.send }));
    expect(sendSpy).toHaveBeenCalledTimes(2);
    expect(sendSpy).toHaveBeenLastCalledWith('plain draft');
  });
});
