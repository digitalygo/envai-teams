import { StrictMode, type ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { ChatTransportError } from '@/lib/test-chat/errors';
import { parseChatEvent } from '@/lib/test-chat/events';
import { createChatEventParser } from '@/lib/test-chat/sse';
import type { ChatCapabilities, TestChat } from '@/lib/test-chat/schemas';
import {
  canRevealTurnOriginals,
  useTestChat,
  type TestChatTransport,
  type UseTestChatOptions,
} from '@/lib/test-chat/use-test-chat';
import { fakeCredentialProvider } from './test-chat-fixtures';

const scope = {
  projectId: 'prj_test',
  workspaceId: 'wsp_test',
  teamId: 'team_test',
  sessionIdentity: 'user_test',
};
const chatId = 'cht_00000000000000000000000001';
const turnId = 'cmpl_00000000000000000000000001';
const secondTurnId = 'cmpl_00000000000000000000000002';
const agentId = 'ag_00000000000000000000000001';
const credential = 'test-only-credential-never-persisted';
const chat: TestChat = {
  id: chatId,
  project_id: scope.projectId,
  workspace_id: scope.workspaceId,
  team_id: scope.teamId,
  title: null,
  created_at: '2026-10-24T06:00:00Z',
  updated_at: '2026-10-24T06:00:00Z',
};
const capabilities: ChatCapabilities = {
  protocol_version: 3,
  contract_version: 3,
  supported_contract_versions: [2, 3],
  legacy_v2_mode: 'historical_reads_replay_only',
  families: ['turn', 'agent', 'chat'],
  event_types: ['turn.started', 'turn.completed'],
  tool_kinds: ['server', 'client'],
  features: ['replay'],
};
const usage = { input_tokens: 1, output_tokens: 2, cost_usd: null, duration_ms: 10 };

function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function event(
  seq: number,
  type: string,
  data: Record<string, unknown>,
  options: { turn?: string; chat?: string; agent?: boolean; id?: string } = {},
) {
  return parseChatEvent({
    v: 3,
    id: options.id ?? `evt_${String(seq).padStart(26, '0')}`,
    seq,
    ts: '2026-10-24T06:00:00Z',
    chat_id: options.chat ?? chatId,
    turn_id: options.turn ?? turnId,
    agent: options.agent
      ? { instance_id: agentId, name: 'Guide', role: 'orchestrator', parent_id: null }
      : null,
    type,
    data,
  });
}

function started(seq = 1, turn = turnId, input = 'Hello team') {
  return event(seq, 'turn.started', { turn_id: turn, input }, { turn });
}

function terminal(seq: number, kind = 'turn.completed', turn = turnId) {
  return event(
    seq,
    kind,
    {
      turn_id: turn,
      usage,
      cost: null,
      chat_usage: usage,
      chat_cost: null,
      finish_reason: 'stop',
      reason: 'user_request',
      code: 'provider_failure',
      message: 'Raw backend detail that must not become a controller error',
    },
    { turn },
  );
}

function fakeTransport(autoOpen = true) {
  const streams: {
    args: Parameters<TestChatTransport['stream']>[0];
    completion: ReturnType<typeof deferred<void>>;
  }[] = [];
  const transport = {
    capabilities: vi.fn<TestChatTransport['capabilities']>().mockResolvedValue(capabilities),
    create: vi.fn<TestChatTransport['create']>().mockResolvedValue(chat),
    send: vi
      .fn<TestChatTransport['send']>()
      .mockResolvedValue({ status: 'accepted', turn_id: turnId }),
    cancel: vi.fn<TestChatTransport['cancel']>().mockResolvedValue({ turn_id: turnId }),
    dictionary: vi.fn<NonNullable<TestChatTransport['dictionary']>>().mockResolvedValue({
      chatId: chat.id,
      dictionary: {},
      revision: 1,
    }),
    stream: vi.fn<TestChatTransport['stream']>().mockImplementation((args) => {
      const completion = deferred<void>();
      streams.push({ args, completion });
      args.signal?.addEventListener('abort', () => {
        completion.reject(new ChatTransportError('aborted'));
      });
      if (autoOpen) args.onOpen();
      return completion.promise;
    }),
  } satisfies TestChatTransport;
  const emit = (value: ReturnType<typeof event>, streamIndex = streams.length - 1) => {
    act(() => streams[streamIndex]!.args.onEvent(value));
  };
  return { transport, streams, emit };
}

function renderChat(fake = fakeTransport(), options: Partial<UseTestChatOptions> = {}) {
  const hook = renderHook((props: UseTestChatOptions) => useTestChat(props), {
    initialProps: { ...scope, transport: fake.transport, ...options },
  });
  const start = async () => {
    let accepted = false;
    await act(async () => {
      accepted = await hook.result.current.start(credential);
    });
    return accepted;
  };
  const send = async (message = 'Hello team') => {
    let accepted = false;
    await act(async () => {
      accepted = await hook.result.current.send(message);
    });
    return accepted;
  };
  return { ...hook, ...fake, start, send };
}

afterEach(() => vi.restoreAllMocks());

describe('test chat setup and credentials', () => {
  it('requires explicit session, project, team, workspace and nonblank credentials', async () => {
    const view = renderChat();
    expect(view.result.current).toMatchObject({
      phase: 'idle',
      hasCredential: false,
      canSend: false,
      canStop: false,
    });
    expect(await view.result.current.start('  ')).toBe(false);
    expect(await view.result.current.send('Hello')).toBe(false);
    expect(await view.result.current.stop()).toBe(false);
    expect(await view.result.current.reconnect()).toBe(false);
    for (const field of ['projectId', 'teamId', 'workspaceId', 'sessionIdentity'] as const) {
      view.rerender({ ...scope, transport: view.transport, [field]: null });
      expect(await view.result.current.start(credential)).toBe(false);
    }
    expect(view.transport.capabilities).not.toHaveBeenCalled();
    expect(view.transport.create).not.toHaveBeenCalled();
  });

  it('checks capabilities before creating a chat and waits for stream acknowledgment before send', async () => {
    const fake = fakeTransport(false);
    const capability = deferred<ChatCapabilities>();
    fake.transport.capabilities.mockReturnValue(capability.promise);
    const view = renderChat(fake);
    let opening!: Promise<boolean>;
    act(() => {
      opening = view.result.current.start(credential);
    });
    expect(view.result.current.phase).toBe('connecting');
    expect(view.transport.create).not.toHaveBeenCalled();
    expect(await view.result.current.start(credential)).toBe(false);
    expect(await view.result.current.send('Hello')).toBe(false);
    await act(async () => capability.resolve(capabilities));
    await waitFor(() => expect(view.streams).toHaveLength(1));
    expect(view.transport.create).toHaveBeenCalledWith({
      projectId: scope.projectId,
      workspaceId: scope.workspaceId,
      teamId: scope.teamId,
      signal: expect.any(AbortSignal),
    });
    expect(view.result.current.canSend).toBe(false);
    await act(async () => {
      view.streams[0]!.args.onOpen();
      expect(await opening).toBe(true);
    });
    expect(view.result.current.phase).toBe('ready');
    expect(view.result.current.canSend).toBe(true);
    expect(view.transport.stream).toHaveBeenCalledWith(
      expect.objectContaining({ apiKey: credential, projectId: scope.projectId, after: 0 }),
    );
  });

  it('survives strict-mode effect cleanup without losing the ability to start', async () => {
    const fake = fakeTransport();
    const wrapper = ({ children }: { children: ReactNode }) => <StrictMode>{children}</StrictMode>;
    const { result } = renderHook(() => useTestChat({ ...scope, transport: fake.transport }), {
      wrapper,
    });
    await act(async () => expect(await result.current.start(credential)).toBe(true));
    expect(result.current.canSend).toBe(true);
    expect(fake.transport.create).toHaveBeenCalledTimes(1);
  });

  it.each(['unauthenticated', 'forbidden', 'protocol'] as const)(
    'erases credentials when setup fails with %s and never creates a chat',
    async (kind) => {
      const fake = fakeTransport();
      fake.transport.capabilities.mockRejectedValue(new ChatTransportError(kind));
      const view = renderChat(fake);
      expect(await view.start()).toBe(false);
      expect(view.result.current).toMatchObject({
        phase: 'error',
        hasCredential: false,
        error: { kind, outcomeUnknown: false },
      });
      expect(view.transport.create).not.toHaveBeenCalled();
    },
  );

  it('sanitizes unknown setup errors and never persists or exposes the credential', async () => {
    const storageWrite = vi.spyOn(Storage.prototype, 'setItem');
    const fake = fakeTransport();
    fake.transport.capabilities.mockRejectedValue(new Error(credential));
    const view = renderChat(fake);
    await view.start();
    expect(JSON.stringify(view.result.current)).not.toContain(credential);
    expect(view.result.current.error).toEqual({ kind: 'network', outcomeUnknown: false });
    expect(storageWrite).not.toHaveBeenCalled();
  });

  it('does not retry ambiguous chat creation and erases the temporary key', async () => {
    const fake = fakeTransport();
    fake.transport.create.mockRejectedValue(new ApiError('network'));
    const view = renderChat(fake);
    expect(await view.start()).toBe(false);
    expect(view.result.current.error).toEqual({ kind: 'network', outcomeUnknown: true });
    expect(view.result.current.hasCredential).toBe(false);
    expect(view.transport.create).toHaveBeenCalledTimes(1);
    expect(view.transport.stream).not.toHaveBeenCalled();
  });

  it.each(['csrf', 'emailNotVerified'] as const)(
    'maps session %s errors to safe forbidden state',
    async (kind) => {
      const fake = fakeTransport();
      fake.transport.create.mockRejectedValue(new ApiError(kind));
      const view = renderChat(fake);
      await view.start();
      expect(view.result.current.error).toEqual({ kind: 'forbidden', outcomeUnknown: false });
    },
  );
});

describe('test chat submission and terminal state', () => {
  it('deduplicates repeated submissions until accepted and blocks new turns until terminal', async () => {
    const view = renderChat();
    await view.start();
    expect(await view.send(' \n')).toBe(false);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    expect(view.result.current).toMatchObject({
      phase: 'sending',
      pendingMessage: 'Hello team',
      canSend: false,
      canStop: false,
    });
    expect(await view.result.current.send('Hello team')).toBe(false);
    expect(await view.result.current.stop()).toBe(false);
    view.emit(started());
    expect(view.result.current.pendingMessage).toBeNull();
    expect(view.result.current.phase).toBe('sending');
    expect(view.result.current.canSend).toBe(false);
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      expect(await pending).toBe(true);
    });
    expect(view.transport.send).toHaveBeenCalledTimes(1);
    expect(view.result.current).toMatchObject({
      phase: 'running',
      canStop: true,
      pendingMessage: null,
    });
    expect(view.result.current.transcript?.turns).toHaveLength(1);
    expect(await view.send()).toBe(false);
    view.emit(terminal(2));
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false, canSend: true });
  });

  it('does not get stuck when a terminal event arrives before send acceptance', async () => {
    const view = renderChat();
    await view.start();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    view.emit(started());
    view.emit(terminal(2));
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      await pending;
    });
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false, canSend: true });
  });

  it('returns false on rejected submission so the controlled draft remains available', async () => {
    const view = renderChat();
    await view.start();
    view.transport.send.mockRejectedValueOnce(new ChatTransportError('validation', 422));
    const draft = 'Keep this text';
    expect(await view.send(draft)).toBe(false);
    expect(view.result.current).toMatchObject({
      phase: 'ready',
      canSend: true,
      pendingMessage: null,
      error: { kind: 'validation', outcomeUnknown: false },
    });
    expect(view.result.current.transcript?.turns).toHaveLength(0);
    expect(await view.send(draft)).toBe(true);
    expect(view.transport.send).toHaveBeenCalledTimes(2);
  });

  it.each([new ChatTransportError('network', null, true), new ChatTransportError('conflict', 409)])(
    'does not replay unresolved submissions and allows explicit stop',
    async (error) => {
      const view = renderChat();
      await view.start();
      view.transport.send.mockRejectedValueOnce(error);
      expect(await view.send()).toBe(false);
      expect(view.result.current).toMatchObject({
        outcomeUnknown: true,
        canSend: false,
        canStop: true,
      });
      expect(await view.send()).toBe(false);
      expect(view.transport.send).toHaveBeenCalledTimes(1);
      view.emit(started());
      view.emit(terminal(2));
      expect(view.result.current).toMatchObject({ outcomeUnknown: false, canSend: true });
    },
  );

  it('reconciles an ambiguous response when the matching turn already terminated', async () => {
    const view = renderChat();
    await view.start();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    view.emit(started());
    view.emit(terminal(2));
    await act(async () => {
      submission.reject(new ChatTransportError('network', null, true));
      expect(await pending).toBe(false);
    });
    expect(view.result.current).toMatchObject({ outcomeUnknown: false, canSend: true });
  });

  it.each(['turn.failed', 'turn.cancelled'])(
    'retains partial assistant output after %s',
    async (kind) => {
      const view = renderChat();
      await view.start();
      await view.send();
      view.emit(started());
      view.emit(
        event(
          2,
          'agent.started',
          { name: 'Guide', role: 'orchestrator', model: 'test', parent_id: null },
          { agent: true },
        ),
      );
      view.emit(event(3, 'agent.text.delta', { delta: 'Partial answer' }, { agent: true }));
      view.emit(terminal(4, kind));
      expect(view.result.current.transcript?.turns[0]).toMatchObject({
        assistant: 'Partial answer',
        status: kind === 'turn.failed' ? 'failed' : 'cancelled',
      });
      expect(view.result.current.canSend).toBe(true);
      expect(view.result.current.error).toBeNull();
    },
  );

  it('ignores an old turn terminal while a later turn is running', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.emit(terminal(2));
    view.transport.send.mockResolvedValue({ status: 'accepted', turn_id: secondTurnId });
    await view.send('Another message');
    view.emit(started(3, secondTurnId));
    view.emit(terminal(4));
    expect(view.result.current).toMatchObject({ phase: 'running', isActive: true, canSend: false });
    view.emit(terminal(5, 'turn.completed', secondTurnId));
    expect(view.result.current.canSend).toBe(true);
  });
});

describe('test chat cancellation and reconnection', () => {
  it('sends one cancellation and remains stopping until a terminal event', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    const cancellation = deferred<Awaited<ReturnType<TestChatTransport['cancel']>>>();
    view.transport.cancel.mockReturnValue(cancellation.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.stop();
    });
    expect(await view.result.current.stop()).toBe(false);
    await act(async () => {
      cancellation.resolve({ turn_id: turnId });
      expect(await pending).toBe(true);
    });
    expect(view.result.current).toMatchObject({
      phase: 'stopping',
      canSend: false,
      canStop: false,
    });
    expect(view.result.current.transcript?.turns[0]?.status).toBe('stopping');
    expect(view.streams[0]!.args.signal?.aborted).toBe(false);
    expect(view.transport.cancel).toHaveBeenCalledTimes(1);
    view.emit(terminal(2, 'turn.cancelled'));
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false });
  });

  it('retains the active turn when cancel is rejected instead of claiming it stopped', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.transport.cancel.mockRejectedValue(new ChatTransportError('unavailable', 503));
    await act(async () => expect(await view.result.current.stop()).toBe(false));
    expect(view.result.current).toMatchObject({
      phase: 'running',
      canStop: true,
      canSend: false,
      error: { kind: 'unavailable', outcomeUnknown: false },
    });
    expect(view.result.current.transcript?.turns[0]?.status).toBe('running');
  });

  it('does not repeat an ambiguous cancel while awaiting the terminal', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.transport.cancel.mockRejectedValue(new ChatTransportError('network', null, true));
    await act(async () => expect(await view.result.current.stop()).toBe(false));
    expect(view.result.current).toMatchObject({
      phase: 'stopping',
      canStop: false,
      canSend: false,
    });
    expect(await view.result.current.stop()).toBe(false);
    view.emit(terminal(2, 'turn.cancelled'));
    expect(view.result.current.canSend).toBe(true);
  });

  it('keeps terminal state when cancellation acknowledgment arrives later', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    const cancellation = deferred<Awaited<ReturnType<TestChatTransport['cancel']>>>();
    view.transport.cancel.mockReturnValue(cancellation.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.stop();
    });
    view.emit(terminal(2));
    expect(view.result.current.canSend).toBe(false);
    expect(await view.send('Do not race cancellation')).toBe(false);
    await act(async () => {
      cancellation.resolve({ turn_id: turnId });
      await pending;
    });
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false });
  });

  it('rechecks capabilities and reconnects the exact cursor without resubmission', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    await act(async () => view.streams[0]!.completion.resolve());
    expect(view.result.current).toMatchObject({
      phase: 'disconnected',
      isActive: true,
      canSend: false,
    });
    await act(async () => expect(await view.result.current.reconnect()).toBe(true));
    expect(view.transport.capabilities).toHaveBeenCalledTimes(2);
    expect(view.streams[1]!.args.after).toBe(1);
    expect(view.transport.send).toHaveBeenCalledTimes(1);
    view.emit(terminal(2), 0);
    expect(view.result.current.phase).toBe('running');
    view.emit(started());
    expect(view.result.current.transcript?.turns).toHaveLength(1);
    view.emit(terminal(2));
    expect(view.result.current.canSend).toBe(true);
  });

  it('waits for full contiguous replay after a gap and refuses to treat missing events as complete', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.emit(terminal(4));
    expect(view.result.current).toMatchObject({ phase: 'disconnected', canSend: false });
    expect(view.result.current.transcript).toMatchObject({ cursor: 1, historyIncomplete: true });
    expect(view.streams[0]!.args.signal?.aborted).toBe(true);
    await act(async () => expect(await view.result.current.reconnect()).toBe(true));
    expect(view.streams[1]!.args.after).toBe(1);
    view.emit(event(2, 'future.notice', {}));
    expect(view.result.current.transcript).toMatchObject({ cursor: 2, historyIncomplete: true });
    expect(view.streams[1]!.args.signal?.aborted).toBe(false);
    expect(view.result.current.canSend).toBe(false);
    view.emit(event(3, 'future.notice', {}));
    view.emit(terminal(4));
    expect(view.result.current.transcript).toMatchObject({ cursor: 4, historyIncomplete: false });
    expect(view.result.current.canSend).toBe(true);
  });

  it('blocks after replay resets instead of claiming a successful recovery', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.emit(
      event(
        1,
        'turn.started',
        { turn_id: turnId, input: 'Reset' },
        { id: 'evt_00000000000000000000000999' },
      ),
    );
    expect(view.result.current).toMatchObject({ phase: 'disconnected', canSend: false });
    expect(view.result.current.transcript).toMatchObject({
      historyIncomplete: true,
      missingThrough: null,
    });
  });

  it('does not deduplicate reconnects by resending messages or overlapping stream attempts', async () => {
    const view = renderChat();
    await view.start();
    await act(async () => view.streams[0]!.completion.resolve());
    const capability = deferred<ChatCapabilities>();
    view.transport.capabilities.mockReturnValue(capability.promise);
    let reconnect!: Promise<boolean>;
    act(() => {
      reconnect = view.result.current.reconnect();
    });
    expect(await view.result.current.reconnect()).toBe(false);
    await act(async () => {
      capability.resolve(capabilities);
      expect(await reconnect).toBe(true);
    });
    expect(view.transport.stream).toHaveBeenCalledTimes(2);
    expect(await view.result.current.reconnect()).toBe(false);
    expect(view.transport.send).not.toHaveBeenCalled();
  });

  it('surfaces stream failure before open and can explicitly reconnect that same chat', async () => {
    const view = renderChat(fakeTransport(false));
    let opening!: Promise<boolean>;
    act(() => {
      opening = view.result.current.start(credential);
    });
    await waitFor(() => expect(view.streams).toHaveLength(1));
    await act(async () => {
      view.streams[0]!.completion.reject(new ChatTransportError('network'));
      expect(await opening).toBe(false);
    });
    expect(view.result.current).toMatchObject({ phase: 'disconnected', hasCredential: true });
    expect(await view.result.current.start(credential)).toBe(false);
    expect(view.transport.create).toHaveBeenCalledTimes(1);
  });

  it('erases a revoked key on reconnect and never silently falls back to the session', async () => {
    const view = renderChat();
    await view.start();
    await act(async () => view.streams[0]!.completion.resolve());
    view.transport.capabilities.mockRejectedValue(new ChatTransportError('unauthenticated', 401));
    await act(async () => expect(await view.result.current.reconnect()).toBe(false));
    expect(view.result.current).toMatchObject({ phase: 'disconnected', hasCredential: false });
    expect(await view.result.current.reconnect()).toBe(false);
    expect(view.transport.create).toHaveBeenCalledTimes(1);
    expect(view.transport.stream).toHaveBeenCalledTimes(1);
  });
});

describe('test chat scope and teardown races', () => {
  it.each(['projectId', 'teamId', 'workspaceId', 'sessionIdentity'] as const)(
    'aborts and erases credentials when %s changes and ignores stale stream callbacks',
    async (field) => {
      const view = renderChat();
      await view.start();
      await view.send();
      const previous = view.result.current;
      view.rerender({ ...scope, transport: view.transport, [field]: `${scope[field]}_other` });
      expect(view.result.current).toMatchObject({
        phase: 'idle',
        hasCredential: false,
        chat: null,
        transcript: null,
      });
      expect(view.streams[0]!.args.signal?.aborted).toBe(true);
      view.emit(started(), 0);
      act(() => view.streams[0]!.args.onOpen());
      expect(view.result.current.phase).toBe('idle');
      expect(await previous.send('stale')).toBe(false);
      expect(await previous.start(credential)).toBe(false);
      expect(view.transport.cancel).not.toHaveBeenCalled();
    },
  );

  it('ignores delayed capabilities and never creates a chat after the scope changed', async () => {
    const fake = fakeTransport();
    const capability = deferred<ChatCapabilities>();
    fake.transport.capabilities.mockReturnValue(capability.promise);
    const view = renderChat(fake);
    let opening!: Promise<boolean>;
    act(() => {
      opening = view.result.current.start(credential);
    });
    const signal = fake.transport.capabilities.mock.calls[0]![0].signal;
    view.rerender({ ...scope, transport: fake.transport, projectId: 'prj_new' });
    await act(async () => {
      capability.resolve(capabilities);
      expect(await opening).toBe(false);
    });
    expect(signal?.aborted).toBe(true);
    expect(fake.transport.create).not.toHaveBeenCalled();
  });

  it('ignores a late chat creation result after close and permits a clean new setup', async () => {
    const view = renderChat();
    const creation = deferred<TestChat>();
    view.transport.create.mockReturnValueOnce(creation.promise);
    let opening!: Promise<boolean>;
    act(() => {
      opening = view.result.current.start(credential);
    });
    await waitFor(() => expect(view.transport.create).toHaveBeenCalledTimes(1));
    act(() => view.result.current.close());
    await act(async () => {
      creation.resolve(chat);
      expect(await opening).toBe(false);
    });
    expect(view.result.current).toMatchObject({ phase: 'idle', hasCredential: false });
    expect(view.transport.stream).not.toHaveBeenCalled();
    expect(await view.start()).toBe(true);
    expect(view.transport.create).toHaveBeenCalledTimes(2);
  });

  it('settles pending stream setup on close and never treats stream abort as cancellation', async () => {
    const view = renderChat(fakeTransport(false));
    let opening!: Promise<boolean>;
    act(() => {
      opening = view.result.current.start(credential);
    });
    await waitFor(() => expect(view.streams).toHaveLength(1));
    await act(async () => {
      view.result.current.close();
      expect(await opening).toBe(false);
    });
    expect(view.result.current.hasCredential).toBe(false);
    expect(view.transport.cancel).not.toHaveBeenCalled();
    expect(view.streams[0]!.args.signal?.aborted).toBe(true);
  });

  it.each(['resolve', 'reject'] as const)(
    'ignores a late send %s after closing',
    async (outcome) => {
      const view = renderChat();
      await view.start();
      const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
      view.transport.send.mockReturnValue(submission.promise);
      let pending!: Promise<boolean>;
      act(() => {
        pending = view.result.current.send('Hello team');
      });
      act(() => view.result.current.close());
      await act(async () => {
        if (outcome === 'resolve') submission.resolve({ status: 'accepted', turn_id: turnId });
        else submission.reject(new Error(credential));
        expect(await pending).toBe(false);
      });
      expect(view.result.current).toMatchObject({
        phase: 'idle',
        hasCredential: false,
        error: null,
      });
    },
  );

  it('aborts pending work on unmount without cancelling the backend turn', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    const old = view.result.current;
    view.unmount();
    expect(view.streams[0]!.args.signal?.aborted).toBe(true);
    expect(view.transport.send.mock.calls[0]![0].signal?.aborted).toBe(true);
    expect(await old.start(credential)).toBe(false);
    expect(await old.reconnect()).toBe(false);
    expect(view.transport.cancel).not.toHaveBeenCalled();
  });
});

describe('test chat authentication and cancellation races', () => {
  it('aborts an in-flight submission and ignores its late result when the stream revokes access', async () => {
    const view = renderChat();
    await view.start();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    view.emit(started());
    await act(async () => {
      view.streams[0]!.completion.reject(new ChatTransportError('unauthenticated', 401));
    });
    expect(view.result.current).toMatchObject({
      phase: 'disconnected',
      hasCredential: false,
      outcomeUnknown: true,
      canStop: false,
      error: { kind: 'unauthenticated', outcomeUnknown: false },
    });
    expect(view.transport.send.mock.calls[0]![0].signal?.aborted).toBe(true);
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      expect(await pending).toBe(false);
    });
    expect(view.result.current.phase).toBe('disconnected');
  });

  it('erases the key on an unauthorized send without retaining raw backend text', async () => {
    const view = renderChat();
    await view.start();
    view.transport.send.mockRejectedValue(new ChatTransportError('unauthenticated', 401));
    expect(await view.send()).toBe(false);
    expect(view.result.current).toMatchObject({
      phase: 'disconnected',
      hasCredential: false,
      canSend: false,
    });
    expect(view.streams[0]!.args.signal?.aborted).toBe(true);
  });

  it('erases the key on forbidden cancellation while retaining the possibly running turn', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.transport.cancel.mockRejectedValue(new ChatTransportError('forbidden', 403));
    await act(async () => expect(await view.result.current.stop()).toBe(false));
    expect(view.result.current).toMatchObject({
      phase: 'disconnected',
      hasCredential: false,
      isActive: true,
    });
    expect(view.result.current.transcript?.turns[0]?.status).toBe('running');
  });

  it('does not regress a terminal turn when the cancellation response is lost', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    const cancellation = deferred<Awaited<ReturnType<TestChatTransport['cancel']>>>();
    view.transport.cancel.mockReturnValue(cancellation.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.stop();
    });
    view.emit(terminal(2));
    await act(async () => {
      cancellation.reject(new ChatTransportError('network', null, true));
      expect(await pending).toBe(false);
    });
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false, canSend: true });
  });

  it.each(['resolve', 'reject'] as const)(
    'ignores a stale cancel %s after a new session is opened',
    async (outcome) => {
      const view = renderChat();
      await view.start();
      await view.send();
      const cancellation = deferred<Awaited<ReturnType<TestChatTransport['cancel']>>>();
      view.transport.cancel.mockReturnValue(cancellation.promise);
      let pending!: Promise<boolean>;
      act(() => {
        pending = view.result.current.stop();
      });
      act(() => view.result.current.close());
      await view.start();
      await act(async () => {
        if (outcome === 'resolve') cancellation.resolve({ turn_id: turnId });
        else cancellation.reject(new Error(credential));
        expect(await pending).toBe(false);
      });
      expect(view.result.current).toMatchObject({
        phase: 'ready',
        hasCredential: true,
        error: null,
      });
    },
  );

  it.each(['resolve', 'reject'] as const)(
    'ignores stale reconnect capabilities that %s after close',
    async (outcome) => {
      const view = renderChat();
      await view.start();
      await act(async () => view.streams[0]!.completion.resolve());
      const capability = deferred<ChatCapabilities>();
      view.transport.capabilities.mockReturnValue(capability.promise);
      let pending!: Promise<boolean>;
      act(() => {
        pending = view.result.current.reconnect();
      });
      act(() => view.result.current.close());
      await act(async () => {
        if (outcome === 'resolve') capability.resolve(capabilities);
        else capability.reject(new Error(credential));
        expect(await pending).toBe(false);
      });
      expect(view.result.current).toMatchObject({
        phase: 'idle',
        hasCredential: false,
        error: null,
      });
      expect(view.transport.stream).toHaveBeenCalledTimes(1);
    },
  );
});

describe('test chat manual replay and optimistic reconciliation', () => {
  it.each([new ChatTransportError('network', null, true), new ChatTransportError('conflict', 409)])(
    'allows explicit live-stream replay for unresolved submission without resending',
    async (error) => {
      const view = renderChat();
      await view.start();
      view.transport.send.mockRejectedValueOnce(error);
      await view.send();
      expect(view.result.current).toMatchObject({
        phase: 'running',
        canReconnect: true,
        outcomeUnknown: true,
      });
      const capability = deferred<ChatCapabilities>();
      view.transport.capabilities.mockReturnValue(capability.promise);
      let reconnect!: Promise<boolean>;
      act(() => {
        reconnect = view.result.current.reconnect();
      });
      expect(view.streams[0]!.args.signal?.aborted).toBe(true);
      expect(view.result.current.canReconnect).toBe(false);
      expect(await view.result.current.reconnect()).toBe(false);
      await act(async () => {
        capability.resolve(capabilities);
        expect(await reconnect).toBe(true);
      });
      expect(view.streams[1]!.args.after).toBe(0);
      expect(view.result.current).toMatchObject({
        phase: 'running',
        canSend: false,
        canReconnect: true,
        outcomeUnknown: true,
        error: { kind: error.kind },
      });
      expect(view.transport.send).toHaveBeenCalledTimes(1);
      view.emit(started());
      view.emit(terminal(2));
      expect(view.result.current).toMatchObject({
        phase: 'ready',
        canSend: true,
        canReconnect: false,
        error: null,
      });
    },
  );

  it('permits a new explicit retry when an acknowledged recovery stream stalls partway through replay', async () => {
    const view = renderChat();
    await view.start();
    await view.send();
    view.emit(started());
    view.emit(terminal(4));
    expect(view.result.current.canReconnect).toBe(true);
    await act(async () => expect(await view.result.current.reconnect()).toBe(true));
    view.emit(event(2, 'future.notice', {}));
    expect(view.result.current).toMatchObject({
      phase: 'connecting',
      canReconnect: true,
      canSend: false,
    });
    await act(async () => expect(await view.result.current.reconnect()).toBe(true));
    expect(view.streams[1]!.args.signal?.aborted).toBe(true);
    expect(view.streams[2]!.args.after).toBe(2);
    view.emit(terminal(4), 1);
    expect(view.result.current.transcript?.cursor).toBe(2);
    view.emit(event(3, 'future.notice', {}));
    view.emit(terminal(4));
    expect(view.result.current).toMatchObject({
      phase: 'ready',
      canReconnect: false,
      canSend: true,
    });
    expect(view.transport.send).toHaveBeenCalledTimes(1);
  });

  it('does not hide the optimistic bubble or resolve an ambiguous send using an unrelated turn', async () => {
    const view = renderChat();
    await view.start();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    view.emit(
      event(
        1,
        'turn.started',
        { turn_id: secondTurnId, input: 'Another client request' },
        { turn: secondTurnId },
      ),
    );
    expect(view.result.current.pendingMessage).toBe('Hello team');
    view.emit(terminal(2, 'turn.completed', secondTurnId));
    await act(async () => {
      submission.reject(new ChatTransportError('network', null, true));
      expect(await pending).toBe(false);
    });
    expect(view.result.current).toMatchObject({
      outcomeUnknown: true,
      canSend: false,
      canReconnect: true,
    });
    await act(async () => expect(await view.result.current.reconnect()).toBe(true));
    view.emit(terminal(3, 'turn.completed', secondTurnId));
    expect(view.result.current.outcomeUnknown).toBe(true);
    view.emit(started(4));
    view.emit(terminal(5));
    expect(view.result.current).toMatchObject({ outcomeUnknown: false, canSend: true });
  });

  it('unblocks a known 409 rejection when the conflicting turn finishes without marking the draft sent', async () => {
    const view = renderChat();
    await view.start();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    view.transport.send.mockReturnValue(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    view.emit(
      event(
        1,
        'turn.started',
        { turn_id: secondTurnId, input: 'Another client request' },
        { turn: secondTurnId },
      ),
    );
    view.emit(terminal(2, 'turn.completed', secondTurnId));
    await act(async () => {
      submission.reject(new ChatTransportError('conflict', 409));
      expect(await pending).toBe(false);
    });
    expect(view.result.current).toMatchObject({
      outcomeUnknown: false,
      canSend: true,
      pendingMessage: null,
    });
    expect(view.result.current.transcript?.turns).toHaveLength(1);
    expect(view.result.current.transcript?.turns[0]?.input).toBe('Another client request');
  });
});

it('erases credentials and transcript on pagehide without treating BFCache navigation as cancellation', async () => {
  const view = renderChat();
  await view.start();
  await view.send();
  view.emit(started());
  act(() => window.dispatchEvent(new Event('pagehide')));
  expect(view.result.current).toMatchObject({
    phase: 'idle',
    hasCredential: false,
    transcript: null,
    chat: null,
    canReconnect: false,
  });
  expect(view.streams[0]!.args.signal?.aborted).toBe(true);
  expect(view.transport.send.mock.calls[0]![0].signal?.aborted).toBe(true);
  expect(view.transport.cancel).not.toHaveBeenCalled();
  act(() => window.dispatchEvent(new Event('pageshow')));
  expect(view.result.current.hasCredential).toBe(false);
  expect(await view.start()).toBe(true);
});

describe('billing refusals and notices', () => {
  const billingNotice = {
    id: 'evt_00000000000000000000000090',
    type: 'billing.credit_exhausted',
    reason: 'credit_exhausted',
    scope: 'company',
    currency: 'EUR',
    resetAt: null,
    amount: null,
    remaining: null,
    turnId: null,
  } as const;

  const billingEvent = (
    seq: number,
    type: 'billing.limit_reached' | 'billing.credit_exhausted',
    data: Record<string, unknown>,
    options: { turn?: string | null; id?: string } = {},
  ) =>
    parseChatEvent({
      v: 3,
      id: options.id ?? `evt_${String(seq).padStart(26, '0')}`,
      seq,
      ts: '2026-10-24T06:00:00Z',
      chat_id: chatId,
      turn_id: options.turn === undefined ? turnId : options.turn,
      agent: null,
      type,
      data,
    });

  it('keeps the stream ready, the notice and a known outcome after a definitive 402 refusal', async () => {
    const fake = fakeTransport();
    fake.transport.send.mockRejectedValue(
      new ChatTransportError('billing', 402, false, billingNotice),
    );
    const view = renderChat(fake);
    await view.start();
    expect(await view.send('Hello team')).toBe(false);
    expect(view.result.current).toMatchObject({
      phase: 'ready',
      outcomeUnknown: false,
      canSend: true,
      pendingMessage: null,
      error: { kind: 'billing', outcomeUnknown: false },
      billingNotices: [billingNotice],
    });
    expect(view.streams[0]!.args.signal?.aborted).toBe(false);
    await act(async () => {});
    expect(view.transport.send).toHaveBeenCalledTimes(1);
  });

  it('merges the HTTP refusal notice and the duplicate stream delivery by event id', async () => {
    const fake = fakeTransport();
    fake.transport.send.mockRejectedValueOnce(
      new ChatTransportError('billing', 402, false, billingNotice),
    );
    const view = renderChat(fake);
    await view.start();
    await view.send('Hello team');
    view.emit(
      billingEvent(
        1,
        'billing.credit_exhausted',
        {
          reason: 'credit_exhausted',
          scope: 'company',
          currency: 'EUR',
        },
        { turn: null, id: billingNotice.id },
      ),
    );
    expect(view.result.current.billingNotices).toEqual([billingNotice]);
  });

  it('never drops the pending message for a pre-admission notice with a null turn id', async () => {
    const fake = fakeTransport();
    fake.transport.send.mockResolvedValue({ status: 'accepted', turn_id: turnId });
    const view = renderChat(fake);
    await view.start();
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValueOnce(submission.promise);
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Hello team');
    });
    view.emit(
      billingEvent(
        1,
        'billing.credit_exhausted',
        {
          reason: 'credit_exhausted',
          scope: 'company',
          currency: 'EUR',
        },
        { turn: null, id: billingNotice.id },
      ),
    );
    expect(view.result.current.pendingMessage).toBe('Hello team');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.pendingMessage).toBeNull();
  });

  it('keeps stop available at zero credit and ends the turn only on the authoritative terminal', async () => {
    const fake = fakeTransport();
    fake.transport.send.mockResolvedValue({ status: 'accepted', turn_id: turnId });
    const view = renderChat(fake);
    await view.start();
    await view.send('Hello team');
    view.emit(started(1));
    view.emit(
      billingEvent(
        2,
        'billing.credit_exhausted',
        {
          reason: 'credit_exhausted',
          scope: 'company',
          currency: 'EUR',
        },
        { turn: turnId, id: 'evt_00000000000000000000000091' },
      ),
    );
    expect(view.result.current.canStop).toBe(true);
    expect(view.result.current.billingNotices).toHaveLength(1);
    await act(async () => {
      expect(await view.result.current.stop()).toBe(true);
    });
    view.emit(terminal(3, 'turn.cancelled'));
    expect(view.result.current).toMatchObject({
      phase: 'ready',
      outcomeUnknown: false,
      canSend: true,
    });
    expect(view.result.current.transcript?.turns[0]?.status).toBe('cancelled');
    expect(view.result.current.billingNotices).toHaveLength(1);
  });

  it('wipes notices on a scope switch and keeps the old chat untouched', async () => {
    const fake = fakeTransport();
    fake.transport.send.mockRejectedValue(
      new ChatTransportError('billing', 402, false, billingNotice),
    );
    const view = renderChat(fake);
    await view.start();
    await view.send('Hello team');
    expect(view.result.current.billingNotices).toHaveLength(1);
    view.rerender({ ...scope, workspaceId: 'wsp_other', transport: fake.transport });
    expect(view.result.current).toMatchObject({
      phase: 'idle',
      chat: null,
      billingNotices: [],
      outcomeUnknown: false,
    });
  });
});

describe('TestChatController opt-in PII anonymization', () => {
  const piiCapabilities = {
    ...capabilities,
    features: [...capabilities.features, 'pii_anonymization'],
    event_types: [...capabilities.event_types, 'turn.dictionary.delta'],
  };

  it('requires both pii_anonymization feature and turn.dictionary.delta event_type and guards send', async () => {
    const missingEvent = fakeTransport();
    missingEvent.transport.capabilities.mockResolvedValue({
      ...capabilities,
      features: ['replay', 'pii_anonymization'],
    });
    const view = renderChat(missingEvent);
    await view.start();
    expect(view.result.current.canAnonymize).toBe(false);
    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(false);
    });
    expect(missingEvent.transport.send).not.toHaveBeenCalled();

    missingEvent.transport.capabilities.mockResolvedValue(piiCapabilities);
    await act(async () => {
      missingEvent.streams[0]?.completion.reject(new ChatTransportError('network'));
    });
    await act(async () => {
      expect(await view.result.current.reconnect()).toBe(true);
    });
    expect(view.result.current.canAnonymize).toBe(true);
  });

  it('shows waiting without raw optimistic bubble, promotes sanitized input on delta, and preserves outcome if model fails', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();

    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Scrivi a alice@example.test', { anonymize: true });
    });
    expect(view.result.current.pendingMessage).toBeNull();
    expect(view.result.current.pendingProtectedTurn).toBe(true);

    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(fake.transport.send).toHaveBeenCalledWith(
      expect.objectContaining({ message: 'Scrivi a alice@example.test', anonymize: true }),
    );

    view.emit(started(1, turnId, 'Scrivi a [EMAIL_1]'));
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy).toEqual({
      mode: 'protected',
      status: 'pending',
      revision: null,
    });

    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    expect(view.result.current.transcript?.turns[0]?.input).toBe('Scrivi a [EMAIL_1]');
    expect(view.result.current.transcript?.turns[0]?.privacy).toEqual({
      mode: 'protected',
      status: 'processed',
      revision: 1,
    });

    view.emit(terminal(3, 'turn.failed', turnId));
    expect(view.result.current.transcript?.turns[0]?.status).toBe('failed');
    expect(view.result.current.transcript?.turns[0]?.privacy).toEqual({
      mode: 'protected',
      status: 'processed',
      revision: 1,
    });
  });

  it('handles pii_preflight_failed without restoring raw input', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(started(1, turnId, ''));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 0,
        dictionary_delta: {},
      }),
    );
    view.emit(
      event(3, 'turn.failed', {
        turn_id: turnId,
        usage,
        cost: null,
        chat_usage: usage,
        chat_cost: null,
        code: 'pii_preflight_failed',
        message: 'privacy preflight failed',
      }),
    );
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy).toEqual({
      mode: 'protected',
      status: 'preflight_failed',
      revision: 0,
    });
  });

  it('gates events-before-ack and prevents raw leakage from older/incompatible backend without anonymize ack', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();

    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });

    view.emit(started(1, turnId, 'alice@example.test'));
    view.emit(terminal(2, 'turn.completed', turnId));
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');

    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      expect(await pending).toBe(false);
    });
    expect(view.result.current.error).toMatchObject({ kind: 'protocol', outcomeUnknown: false });
    expect(view.result.current.outcomeUnknown).toBe(false);
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('unconfirmed');

    const secondSubmission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValueOnce(secondSubmission.promise);
    let pendingSecond!: Promise<boolean>;
    act(() => {
      pendingSecond = view.result.current.send('bob@example.test', { anonymize: true });
    });
    view.emit(started(3, secondTurnId, 'bob@example.test'));
    await act(async () => {
      secondSubmission.resolve({ status: 'accepted', turn_id: secondTurnId });
      expect(await pendingSecond).toBe(false);
    });
    expect(view.result.current.error).toMatchObject({ kind: 'protocol', outcomeUnknown: true });
    expect(view.result.current.outcomeUnknown).toBe(true);
    expect(view.result.current.transcript?.turns[1]?.input).toBe('');
    expect(view.result.current.transcript?.turns[1]?.privacy?.status).toBe('unconfirmed');
  });

  it('promotes events-before-ack only after both delta and anonymize ack arrive, and does not treat 202 alone as proof', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();

    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');

    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]?.input).toBe('[EMAIL_1]');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('processed');

    fake.transport.send.mockResolvedValueOnce({
      status: 'accepted',
      turn_id: secondTurnId,
      anonymize: true,
    });
    view.emit(terminal(3, 'turn.completed', turnId));
    await act(async () => {
      expect(await view.result.current.send('bob@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(started(4, secondTurnId, 'bob@example.test'));
    view.emit(terminal(5, 'turn.completed', secondTurnId));
    expect(view.result.current.transcript?.turns[1]?.input).toBe('');
    expect(view.result.current.transcript?.turns[1]?.privacy?.status).toBe('unconfirmed');
  });

  it('blocks protected send with no plain POST after reconnect capability loss until support returns', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const view = renderChat(fake);
    await view.start();
    expect(view.result.current.canAnonymize).toBe(true);

    fake.transport.capabilities.mockResolvedValue(capabilities);
    await act(async () => {
      fake.streams[0]?.completion.reject(new ChatTransportError('network'));
    });
    await act(async () => {
      expect(await view.result.current.reconnect()).toBe(true);
    });
    expect(view.result.current.canAnonymize).toBe(false);

    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(false);
    });
    expect(fake.transport.send).not.toHaveBeenCalled();

    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    await act(async () => {
      fake.streams[1]?.completion.reject(new ChatTransportError('network'));
    });
    await act(async () => {
      expect(await view.result.current.reconnect()).toBe(true);
    });
    expect(view.result.current.canAnonymize).toBe(true);
    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    expect(fake.transport.send).toHaveBeenCalledWith(
      expect.objectContaining({ message: 'alice@example.test', anonymize: true }),
    );
  });

  it('requires immediate next seq for initial delta, never verifies from later delta, and suppresses reply/agents/tools/title on mismatched or unconfirmed turns', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(started(1, turnId, 'alice@example.test'));
    view.emit(
      event(
        2,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        3,
        'agent.text.delta',
        { delta: 'Hello alice@example.test' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.tool.start',
        { call_id: 'tc_1', tool_name: 'search', kind: 'server', args: {} },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(event(5, 'chat.title.updated', { title: 'Chat with alice@example.test' }));
    view.emit(
      event(6, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(7, 'turn.completed', turnId));

    const turn = view.result.current.transcript?.turns[0];
    expect(view.result.current.transcript?.cursor).toBe(7);
    expect(view.result.current.transcript?.title).toBeNull();
    expect(turn?.status).toBe('completed');
    expect(turn?.input).toBe('');
    expect(turn?.assistant).toBe('');
    expect(turn?.agents).toEqual([]);
    expect(turn?.tools).toEqual([]);
    expect(turn?.privacy).toEqual({
      mode: 'protected',
      status: 'unconfirmed',
      revision: null,
    });
  });

  it('clears hidden input on pii_preflight_failed even if previously promoted in an inconsistent stream', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    expect(view.result.current.transcript?.turns[0]?.input).toBe('[EMAIL_1]');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('processed');

    view.emit(
      event(3, 'turn.failed', {
        turn_id: turnId,
        usage,
        cost: null,
        chat_usage: usage,
        chat_cost: null,
        code: 'pii_preflight_failed',
        message: 'privacy preflight failed',
      }),
    );
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy).toEqual({
      mode: 'protected',
      status: 'preflight_failed',
      revision: 1,
    });
  });

  it('does not unlock ambiguous protected send on arbitrary next input, unrelated terminal, or cron-labelled turn while ACK is unknown', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockRejectedValueOnce(new ChatTransportError('conflict', 409, false));
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(false);
    });
    expect(view.result.current.outcomeUnknown).toBe(true);

    view.emit(started(1, secondTurnId, 'unrelated input'));
    view.emit(terminal(2, 'turn.completed', secondTurnId));
    expect(view.result.current.outcomeUnknown).toBe(true);
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('unconfirmed');

    const thirdTurnId = 'cmpl_00000000000000000000000003';
    view.emit(
      event(
        3,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000003',
          occurrence_id: 'occ_00000000000000000000000003',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Scheduled prompt',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: thirdTurnId },
      ),
    );
    view.emit(
      event(
        4,
        'turn.started',
        { turn_id: thirdTurnId, input: 'cron job', source: 'cron' },
        { turn: thirdTurnId },
      ),
    );
    view.emit(terminal(5, 'turn.completed', thirdTurnId));
    expect(view.result.current.outcomeUnknown).toBe(true);
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '',
      source: 'cron',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Scheduled prompt');
    expect(JSON.stringify(view.result.current)).not.toContain('cron job');

    act(() => {
      view.result.current.close();
    });
    expect(view.result.current.outcomeUnknown).toBe(false);
  });

  it('never treats a stop() cancellation ack as a validated anonymize:true MESSAGE ack', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<{ status: 'accepted'; turn_id: string; anonymize?: boolean }>();
    fake.transport.send.mockReturnValueOnce(submission.promise);
    fake.transport.cancel.mockResolvedValueOnce({ turn_id: turnId });
    const view = renderChat(fake);
    await view.start();

    let sendPromise!: Promise<boolean>;
    act(() => {
      sendPromise = view.result.current.send('alice@example.test', { anonymize: true });
    });

    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      expect(await sendPromise).toBe(false);
    });
    expect(view.result.current.outcomeUnknown).toBe(true);
    expect(view.result.current.canStop).toBe(true);

    await act(async () => {
      expect(await view.result.current.stop()).toBe(true);
    });
    expect(fake.transport.cancel).toHaveBeenCalledTimes(1);

    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.cancelled', turnId));

    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('unconfirmed');
  });

  it('fetches authoritative full chat dictionary only for eligible processed terminal turns without mutating transcript', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    fake.transport.dictionary.mockResolvedValue({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'alice@example.test' },
      revision: 2,
    });
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(started(1, turnId, 'Scrivi a [EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 2,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );

    await expect(view.result.current.fetchTurnDictionary(turnId)).rejects.toMatchObject({
      kind: 'validation',
    });
    expect(fake.transport.dictionary).not.toHaveBeenCalled();

    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(4, 'agent.text.done', { text: 'Contatto [EMAIL_1]' }, { turn: turnId, agent: true }),
    );
    view.emit(terminal(5, 'turn.completed', turnId));

    const beforeTranscript = JSON.stringify(view.result.current.transcript);
    const dict = await view.result.current.fetchTurnDictionary(turnId);
    expect(dict).toEqual({ '[EMAIL_1]': 'alice@example.test' });
    expect(fake.transport.dictionary).toHaveBeenCalledWith(
      expect.objectContaining({
        apiKey: 'test-only-credential-never-persisted',
        projectId: scope.projectId,
        chatId: chat.id,
        minimumRevision: 2,
      }),
    );
    expect(JSON.stringify(view.result.current.transcript)).toBe(beforeTranscript);
    expect(JSON.stringify(view.result.current)).not.toContain('alice@example.test');
    expect(JSON.stringify(view.result.current)).not.toContain(
      'test-only-credential-never-persisted',
    );
  });

  it('aborts in-flight dictionary fetch on close, disconnect, 401 revocation, and scope change', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();
    await act(async () => {
      await view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.completed', turnId));

    const pending1 = deferred<{
      chatId: string;
      dictionary: Record<string, string>;
      revision: number;
    }>();
    let capturedSignal1: AbortSignal | undefined;
    fake.transport.dictionary.mockImplementationOnce((args) => {
      capturedSignal1 = args.signal;
      return pending1.promise;
    });
    const req1 = view.result.current.fetchTurnDictionary(turnId);
    await act(async () => {
      fake.streams[0]?.completion.reject(new ChatTransportError('network'));
    });
    expect(capturedSignal1?.aborted).toBe(true);
    pending1.resolve({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'alice@example.test' },
      revision: 1,
    });
    await expect(req1).rejects.toMatchObject({ kind: 'aborted' });

    await act(async () => {
      await view.result.current.reconnect();
    });
    const pending2 = deferred<{
      chatId: string;
      dictionary: Record<string, string>;
      revision: number;
    }>();
    let capturedSignal2: AbortSignal | undefined;
    fake.transport.dictionary.mockImplementationOnce((args) => {
      capturedSignal2 = args.signal;
      return pending2.promise;
    });
    const req2 = view.result.current.fetchTurnDictionary(turnId);
    act(() => {
      view.result.current.close();
    });
    expect(capturedSignal2?.aborted).toBe(true);
    pending2.resolve({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'alice@example.test' },
      revision: 1,
    });
    await expect(req2).rejects.toMatchObject({ kind: 'aborted' });

    await view.start();
    await act(async () => {
      await view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.completed', turnId));
    fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('unauthenticated', 401));
    await expect(
      act(async () => {
        await view.result.current.fetchTurnDictionary(turnId);
      }),
    ).rejects.toMatchObject({ kind: 'unauthenticated' });
    expect(view.result.current.hasCredential).toBe(false);
    expect(view.result.current.phase).toBe('disconnected');
  });

  it('tracks issued credential expiry with fake clocks, gates synchronously including late fetch paths, and rejects expired/invalid metadata', async () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date('2026-11-27T12:00:00Z'));

      const expiredProvider = fakeCredentialProvider({ manual: true });
      const fakeExpired = fakeTransport();
      const viewExpired = renderChat(fakeExpired, { credentials: expiredProvider.provider });
      let startExpired!: Promise<boolean>;
      act(() => {
        startExpired = viewExpired.result.current.start();
      });
      await act(async () => {
        expiredProvider.issued[0]!.resolve({ expiresAt: '2026-11-27T11:59:59Z' });
        expect(await startExpired).toBe(false);
      });
      expect(viewExpired.result.current.hasCredential).toBe(false);
      expect(viewExpired.result.current.phase).toBe('error');
      expect(viewExpired.result.current.error?.kind).toBe('unauthenticated');
      expect(expiredProvider.revokeCalls).toHaveLength(1);
      viewExpired.unmount();

      const invalidProvider = fakeCredentialProvider({ manual: true });
      const fakeInvalid = fakeTransport();
      const viewInvalid = renderChat(fakeInvalid, { credentials: invalidProvider.provider });
      let startInvalid!: Promise<boolean>;
      act(() => {
        startInvalid = viewInvalid.result.current.start();
      });
      await act(async () => {
        invalidProvider.issued[0]!.resolve({ expiresAt: 'not-a-date' });
        expect(await startInvalid).toBe(false);
      });
      expect(viewInvalid.result.current.hasCredential).toBe(false);
      expect(viewInvalid.result.current.error?.kind).toBe('server');
      expect(invalidProvider.revokeCalls).toHaveLength(1);
      viewInvalid.unmount();

      const creds = fakeCredentialProvider({ manual: true });
      const fake = fakeTransport();
      fake.transport.capabilities.mockResolvedValue(piiCapabilities);
      fake.transport.send.mockResolvedValue({
        status: 'accepted',
        turn_id: turnId,
        anonymize: true,
      });
      const view = renderChat(fake, { credentials: creds.provider });
      let startPromise!: Promise<boolean>;
      act(() => {
        startPromise = view.result.current.start();
      });
      await act(async () => {
        creds.issued[0]!.resolve({ expiresAt: '2026-11-27T12:05:00Z' });
        expect(await startPromise).toBe(true);
      });
      expect(view.result.current.canReveal).toBe(true);

      await act(async () => {
        await view.result.current.send('alice@example.test', { anonymize: true });
      });
      view.emit(started(1, turnId, '[EMAIL_1]'));
      view.emit(
        event(2, 'turn.dictionary.delta', {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        }),
      );
      view.emit(terminal(3, 'turn.completed', turnId));

      const lateFetch = deferred<{
        chatId: string;
        dictionary: Record<string, string>;
        revision: number;
      }>();
      fake.transport.dictionary.mockImplementationOnce(() => lateFetch.promise);
      const inFlight = view.result.current.fetchTurnDictionary(turnId);

      await act(async () => {
        vi.advanceTimersByTime(5 * 60 * 1000);
      });
      expect(view.result.current.hasCredential).toBe(false);
      expect(view.result.current.canReveal).toBe(false);
      expect(view.result.current.phase).toBe('disconnected');
      expect(view.result.current.error?.kind).toBe('unauthenticated');

      lateFetch.resolve({
        chatId: chat.id,
        dictionary: { '[EMAIL_1]': 'alice@example.test' },
        revision: 1,
      });
      await expect(inFlight).rejects.toMatchObject({ kind: 'unauthenticated' });

      const creds2 = fakeCredentialProvider({ manual: true });
      const fake2 = fakeTransport();
      fake2.transport.capabilities.mockResolvedValue(piiCapabilities);
      fake2.transport.send.mockResolvedValue({
        status: 'accepted',
        turn_id: turnId,
        anonymize: true,
      });
      const view2 = renderChat(fake2, { credentials: creds2.provider });
      let startPromise2!: Promise<boolean>;
      act(() => {
        startPromise2 = view2.result.current.start();
      });
      await act(async () => {
        creds2.issued[0]!.resolve({ expiresAt: '2026-11-27T12:10:00Z' });
        expect(await startPromise2).toBe(true);
      });
      await act(async () => {
        await view2.result.current.send('alice@example.test', { anonymize: true });
      });
      view2.emit(started(1, turnId, '[EMAIL_1]'));
      view2.emit(
        event(2, 'turn.dictionary.delta', {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        }),
      );
      view2.emit(terminal(3, 'turn.completed', turnId));

      vi.setSystemTime(new Date('2026-11-27T12:10:00Z'));
      await expect(
        act(async () => {
          await view2.result.current.fetchTurnDictionary(turnId);
        }),
      ).rejects.toMatchObject({ kind: 'unauthenticated' });
      expect(fake2.transport.dictionary).not.toHaveBeenCalled();
      expect(view2.result.current.canReveal).toBe(false);
      expect(view2.result.current.hasCredential).toBe(false);
    } finally {
      vi.useRealTimers();
    }
  });

  it('enforces current capability support at reveal boundary and UI across reconnect capability loss', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();
    await act(async () => {
      await view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.completed', turnId));
    expect(view.result.current.canReveal).toBe(true);

    await act(async () => {
      fake.streams[0]?.completion.reject(new ChatTransportError('network'));
    });
    expect(view.result.current.canReveal).toBe(false);

    fake.transport.capabilities.mockResolvedValueOnce(capabilities);
    await act(async () => {
      expect(await view.result.current.reconnect()).toBe(true);
    });
    expect(view.result.current.canAnonymize).toBe(false);
    expect(view.result.current.canReveal).toBe(false);
    await expect(view.result.current.fetchTurnDictionary(turnId)).rejects.toMatchObject({
      kind: 'unavailable',
    });
    expect(fake.transport.dictionary).not.toHaveBeenCalled();
  });

  it('increments revealEpoch on authoritative 404/503 dictionary failures and preserves it on temporary errors', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();
    await act(async () => {
      await view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.completed', turnId));
    expect(view.result.current.revealEpoch).toBe(0);

    fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('network'));
    await expect(view.result.current.fetchTurnDictionary(turnId)).rejects.toMatchObject({
      kind: 'network',
    });
    expect(view.result.current.revealEpoch).toBe(0);

    fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('rateLimit', 429));
    await expect(view.result.current.fetchTurnDictionary(turnId)).rejects.toMatchObject({
      kind: 'rateLimit',
    });
    expect(view.result.current.revealEpoch).toBe(0);

    fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('server', 500));
    await expect(view.result.current.fetchTurnDictionary(turnId)).rejects.toMatchObject({
      kind: 'server',
    });
    expect(view.result.current.revealEpoch).toBe(0);

    await expect(
      act(async () => {
        fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('unavailable', 503));
        await view.result.current.fetchTurnDictionary(turnId);
      }),
    ).rejects.toMatchObject({ kind: 'unavailable' });
    expect(view.result.current.revealEpoch).toBe(1);

    await expect(
      act(async () => {
        fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('notFound', 404));
        await view.result.current.fetchTurnDictionary(turnId);
      }),
    ).rejects.toMatchObject({ kind: 'notFound' });
    expect(view.result.current.revealEpoch).toBe(2);
  });

  it('minimizes retained dictionary to clicked turn used keys, enforces expansion limit, and ignores partial assistant text without agent.text.done', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      await view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, 'Scrivi a [EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(4, 'agent.text.delta', { delta: 'Parziale [IBAN_1]' }, { turn: turnId, agent: true }),
    );
    view.emit(terminal(5, 'turn.completed', turnId));

    fake.transport.dictionary.mockResolvedValueOnce({
      chatId: chat.id,
      dictionary: {
        '[EMAIL_1]': 'alice@example.test',
        '[IBAN_1]': 'IT60X0542811101000000123456',
        '[ORG_1]': 'Acme',
      },
      revision: 2,
    });
    const minimizedPartial = await view.result.current.fetchTurnDictionary(turnId);
    expect(minimizedPartial).toEqual({ '[EMAIL_1]': 'alice@example.test' });

    fake.transport.send.mockResolvedValueOnce({
      status: 'accepted',
      turn_id: secondTurnId,
      anonymize: true,
    });
    await act(async () => {
      await view.result.current.send('solo testo', { anonymize: true });
    });
    view.emit(started(6, secondTurnId, 'Richiesta senza segnaposti'));
    view.emit(
      event(
        7,
        'turn.dictionary.delta',
        {
          turn_id: secondTurnId,
          dictionary_revision: 2,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(
        8,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: secondTurnId, agent: true },
      ),
    );
    view.emit(
      event(
        9,
        'agent.text.delta',
        { delta: 'Parziale [EMAIL_1]' },
        { turn: secondTurnId, agent: true },
      ),
    );
    view.emit(terminal(10, 'turn.completed', secondTurnId));

    const secondTurn = view.result.current.transcript?.turns[1];
    expect(secondTurn).toBeDefined();
    expect(canRevealTurnOriginals(secondTurn!)).toBe(false);
    await expect(view.result.current.fetchTurnDictionary(secondTurnId)).rejects.toMatchObject({
      kind: 'validation',
    });

    const thirdTurnId = 'cmpl_00000000000000000000000003';
    fake.transport.send.mockResolvedValueOnce({
      status: 'accepted',
      turn_id: thirdTurnId,
      anonymize: true,
    });
    await act(async () => {
      await view.result.current.send('bomb', { anonymize: true });
    });
    view.emit(started(11, thirdTurnId, '[EMAIL_1]'.repeat(300)));
    view.emit(
      event(
        12,
        'turn.dictionary.delta',
        {
          turn_id: thirdTurnId,
          dictionary_revision: 3,
          dictionary_delta: { '[EMAIL_1]': 'a'.repeat(4000) },
        },
        { turn: thirdTurnId },
      ),
    );
    view.emit(terminal(13, 'turn.completed', thirdTurnId));
    fake.transport.dictionary.mockResolvedValueOnce({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'a'.repeat(4000) },
      revision: 3,
    });
    await expect(view.result.current.fetchTurnDictionary(thirdTurnId)).rejects.toMatchObject({
      kind: 'protocol',
    });
  });

  it('invalidates pending dictionary fetches across turns on authoritative 404/503 and allows a fresh reveal', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send
      .mockResolvedValueOnce({ status: 'accepted', turn_id: turnId, anonymize: true })
      .mockResolvedValueOnce({ status: 'accepted', turn_id: secondTurnId, anonymize: true });
    const view = renderChat(fake);
    await view.start();

    await act(async () => {
      await view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, 'Scrivi a [EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.completed', turnId));

    await act(async () => {
      await view.result.current.send('bob@example.test', { anonymize: true });
    });
    view.emit(started(4, secondTurnId, 'Scrivi a [EMAIL_2]'));
    view.emit(
      event(
        5,
        'turn.dictionary.delta',
        {
          turn_id: secondTurnId,
          dictionary_revision: 2,
          dictionary_delta: { '[EMAIL_2]': 'bob@example.test' },
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(terminal(6, 'turn.completed', secondTurnId));

    let resolveFirst!: (value: {
      chatId: string;
      dictionary: Record<string, string>;
      revision: number;
    }) => void;
    let firstSignal: AbortSignal | undefined;
    fake.transport.dictionary.mockImplementationOnce(({ signal }) => {
      firstSignal = signal;
      return new Promise((resolve) => {
        resolveFirst = resolve;
      });
    });

    const firstPending = view.result.current.fetchTurnDictionary(turnId);
    expect(firstSignal?.aborted).toBe(false);

    fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('notFound', 404));
    await expect(
      act(async () => {
        await view.result.current.fetchTurnDictionary(secondTurnId);
      }),
    ).rejects.toMatchObject({ kind: 'notFound' });

    expect(view.result.current.revealEpoch).toBe(1);
    expect(firstSignal?.aborted).toBe(true);

    resolveFirst({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'alice@example.test' },
      revision: 2,
    });
    await expect(firstPending).rejects.toMatchObject({ kind: 'aborted' });
    expect(fake.transport.dictionary).toHaveBeenCalledTimes(2);

    fake.transport.dictionary.mockResolvedValueOnce({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'alice@example.test' },
      revision: 2,
    });
    await expect(view.result.current.fetchTurnDictionary(turnId)).resolves.toEqual({
      '[EMAIL_1]': 'alice@example.test',
    });
    expect(fake.transport.dictionary).toHaveBeenCalledTimes(3);

    let resolveSecondPending!: (value: {
      chatId: string;
      dictionary: Record<string, string>;
      revision: number;
    }) => void;
    let secondSignal: AbortSignal | undefined;
    fake.transport.dictionary.mockImplementationOnce(({ signal }) => {
      secondSignal = signal;
      return new Promise((resolve) => {
        resolveSecondPending = resolve;
      });
    });

    const thirdPending = view.result.current.fetchTurnDictionary(turnId);
    fake.transport.dictionary.mockRejectedValueOnce(new ChatTransportError('unavailable', 503));
    await expect(
      act(async () => {
        await view.result.current.fetchTurnDictionary(secondTurnId);
      }),
    ).rejects.toMatchObject({ kind: 'unavailable', status: 503 });

    expect(view.result.current.revealEpoch).toBe(2);
    expect(secondSignal?.aborted).toBe(true);

    resolveSecondPending({
      chatId: chat.id,
      dictionary: { '[EMAIL_1]': 'alice@example.test' },
      revision: 2,
    });
    await expect(thirdPending).rejects.toMatchObject({ kind: 'aborted' });
    expect(fake.transport.dictionary).toHaveBeenCalledTimes(5);
  });

  it('preserves an early whole turn in private quarantine until the validated anonymize ack', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Scrivi a alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, 'Scrivi a [EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.tool.start',
        { call_id: 'tc_1', tool_name: 'search', kind: 'server', args: {} },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        5,
        'agent.text.delta',
        { delta: 'Risposta per [EMAIL_1].' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        6,
        'agent.text.done',
        { text: 'Risposta per [EMAIL_1].' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        7,
        'agent.tool.complete',
        { call_id: 'tc_1', result: { ok: true }, is_error: false, usage },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        8,
        'agent.done',
        { status: 'completed', summary: 'done', usage, duration_ms: 42 },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(event(9, 'chat.title.updated', { title: 'Titolo [EMAIL_1]' }));
    view.emit(terminal(10, 'turn.completed', turnId));
    const earlyTurn = view.result.current.transcript?.turns[0];
    expect(view.result.current.transcript?.cursor).toBe(10);
    expect(view.result.current.transcript?.title).toBeNull();
    expect(earlyTurn).toMatchObject({
      id: turnId,
      input: '',
      assistant: '',
      assistantFinal: false,
      agents: [],
      tools: [],
      status: 'completed',
      privacy: { mode: 'protected', status: 'pending', revision: 1 },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Risposta per');
    expect(JSON.stringify(view.result.current)).not.toContain('Planner');
    expect(JSON.stringify(view.result.current)).not.toContain('Titolo');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(fake.transport.send).toHaveBeenCalledTimes(1);
    const promoted = view.result.current.transcript?.turns[0];
    expect(promoted).toMatchObject({
      input: 'Scrivi a [EMAIL_1]',
      assistant: 'Risposta per [EMAIL_1].',
      assistantFinal: true,
      status: 'completed',
      privacy: { mode: 'protected', status: 'processed', revision: 1 },
    });
    expect(promoted?.agents).toHaveLength(1);
    expect(promoted?.agents[0]).toMatchObject({ name: 'Planner', status: 'done' });
    expect(promoted?.tools).toEqual([
      { id: 'tc_1', agentId, name: 'search', kind: 'server', status: 'completed' },
    ]);
    expect(view.result.current.transcript?.title).toBeNull();
    expect(canRevealTurnOriginals(promoted!)).toBe(true);
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false });
  });

  it('merges quarantined running text on ack and continues streaming without duplication', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('Scrivi a alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, 'Scrivi a [EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(event(4, 'agent.text.delta', { delta: 'Hel' }, { turn: turnId, agent: true }));
    expect(view.result.current.transcript?.turns[0]?.assistant).toBe('');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]?.assistant).toBe('Hel');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('processed');
    view.emit(event(5, 'agent.text.delta', { delta: 'lo' }, { turn: turnId, agent: true }));
    view.emit(
      event(6, 'agent.text.done', { text: 'Hello [EMAIL_1]' }, { turn: turnId, agent: true }),
    );
    view.emit(terminal(7, 'turn.completed', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      assistant: 'Hello [EMAIL_1]',
      assistantFinal: true,
      status: 'completed',
    });
    expect(view.result.current.transcript?.turns[0]?.agents).toHaveLength(1);
  });

  it('discards quarantined early content on missing or mismatched anonymize ack', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.text.done',
        { text: 'Secret reply [EMAIL_1]' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(terminal(5, 'turn.completed', turnId));
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId });
      expect(await pending).toBe(false);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      assistantFinal: false,
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed', revision: 1 },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Secret reply');
    expect(JSON.stringify(view.result.current)).not.toContain('Planner');
    const secondSubmission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValueOnce(secondSubmission.promise);
    let pendingSecond!: Promise<boolean>;
    act(() => {
      pendingSecond = view.result.current.send('bob@example.test', { anonymize: true });
    });
    view.emit(started(6, secondTurnId, '[EMAIL_2]'));
    view.emit(
      event(
        7,
        'turn.dictionary.delta',
        {
          turn_id: secondTurnId,
          dictionary_revision: 2,
          dictionary_delta: { '[EMAIL_2]': 'bob@example.test' },
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(
        8,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: secondTurnId, agent: true },
      ),
    );
    view.emit(
      event(9, 'agent.text.done', { text: 'Bob secret' }, { turn: secondTurnId, agent: true }),
    );
    view.emit(terminal(10, 'turn.completed', secondTurnId));
    await act(async () => {
      secondSubmission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pendingSecond).toBe(true);
    });
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed', revision: 2 },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Bob secret');
  });

  it('discards quarantined early content when the bounded quarantine overflows', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    for (let seq = 4; seq <= 520; seq += 1) {
      view.emit(event(seq, 'agent.text.delta', { delta: 'x' }, { turn: turnId, agent: true }));
    }
    view.emit(
      event(521, 'agent.text.done', { text: 'Overflow reply' }, { turn: turnId, agent: true }),
    );
    view.emit(terminal(522, 'turn.completed', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      assistantFinal: false,
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Overflow reply');
    expect(view.result.current.transcript?.cursor).toBe(522);
  });

  it('discards quarantined early content on gap, disconnect and cancellation boundaries', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(event(4, 'agent.text.delta', { delta: 'Gap secret' }, { turn: turnId, agent: true }));
    view.emit(terminal(6, 'turn.completed', turnId));
    expect(view.result.current.phase).toBe('disconnected');
    expect(JSON.stringify(view.result.current)).not.toContain('Gap secret');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      await pending;
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Gap secret');
    expect(view.result.current.transcript?.turns[0]?.assistant).toBe('');
  });

  it('reassembles split SSE frames into the same private quarantine before ack', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    const wireEvents = [
      {
        v: 3,
        id: `evt_${String(1).padStart(26, '0')}`,
        seq: 1,
        ts: '2026-10-24T06:00:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: null,
        type: 'turn.started',
        data: { turn_id: turnId, input: 'Scrivi a [EMAIL_1]' },
      },
      {
        v: 3,
        id: `evt_${String(2).padStart(26, '0')}`,
        seq: 2,
        ts: '2026-10-24T06:00:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: null,
        type: 'turn.dictionary.delta',
        data: {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        },
      },
      {
        v: 3,
        id: `evt_${String(3).padStart(26, '0')}`,
        seq: 3,
        ts: '2026-10-24T06:00:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: { instance_id: agentId, name: 'Guide', role: 'orchestrator', parent_id: null },
        type: 'agent.started',
        data: { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
      },
      {
        v: 3,
        id: `evt_${String(4).padStart(26, '0')}`,
        seq: 4,
        ts: '2026-10-24T06:00:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: { instance_id: agentId, name: 'Guide', role: 'orchestrator', parent_id: null },
        type: 'agent.text.done',
        data: { text: 'Split reply [EMAIL_1]' },
      },
      {
        v: 3,
        id: `evt_${String(5).padStart(26, '0')}`,
        seq: 5,
        ts: '2026-10-24T06:00:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: null,
        type: 'turn.completed',
        data: {
          turn_id: turnId,
          usage,
          cost: null,
          chat_usage: usage,
          chat_cost: null,
          finish_reason: 'stop',
        },
      },
    ];
    const frame = wireEvents.map((item) => `data: ${JSON.stringify(item)}\r\n\r\n`).join('');
    const parsed: ReturnType<typeof parseChatEvent>[] = [];
    const parser = createChatEventParser((item) => parsed.push(item));
    for (let offset = 0; offset < frame.length; offset += 3) {
      parser.push(frame.slice(offset, offset + 3));
    }
    parser.finish();
    expect(parsed).toHaveLength(5);
    for (const item of parsed) {
      view.emit(item);
    }
    expect(view.result.current.transcript?.turns[0]?.assistant).toBe('');
    expect(JSON.stringify(view.result.current)).not.toContain('Split reply');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      assistant: 'Split reply [EMAIL_1]',
      assistantFinal: true,
      status: 'completed',
    });
  });

  it('preserves explicit cancellation after an early running turn is promoted', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    fake.transport.cancel.mockResolvedValue({ turn_id: turnId });
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(4, 'agent.text.delta', { delta: 'Partial [EMAIL_1]' }, { turn: turnId, agent: true }),
    );
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]?.assistant).toBe('Partial [EMAIL_1]');
    await act(async () => {
      expect(await view.result.current.stop()).toBe(true);
    });
    expect(fake.transport.cancel).toHaveBeenCalledTimes(1);
    view.emit(terminal(5, 'turn.cancelled', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      status: 'cancelled',
      assistant: 'Partial [EMAIL_1]',
      privacy: { mode: 'protected', status: 'processed', revision: 1 },
    });
    expect(view.result.current).toMatchObject({ phase: 'ready', isActive: false });
  });

  it('bounds tentative input before retention and discards an oversized candidate', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    const oversizedInput = 'x'.repeat(1_100_000);
    view.emit(started(1, turnId, oversizedInput));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(terminal(3, 'turn.completed', turnId));
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('alice@example.test');
  });

  it('bounds non-text shadow fields including agent model and tool identity', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    const oversizedModel = 'm'.repeat(1_100_000);
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: oversizedModel, parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Planner');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Planner');
  });

  it('discards the early quarantine on stream disconnect before ack without publishing the late ack', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.text.done',
        { text: 'Disconnect secret [EMAIL_1]' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(terminal(5, 'turn.completed', turnId));
    await act(async () => view.streams[0]!.completion.resolve());
    expect(view.result.current.phase).toBe('disconnected');
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Disconnect secret');
    expect(JSON.stringify(view.result.current)).not.toContain('Planner');
    expect(view.result.current.phase).toBe('disconnected');
  });

  it('promotes ack-first protected turn on delayed SSE after ninety seconds when credential is still valid', async () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date('2026-11-27T12:00:00Z'));
      const creds = fakeCredentialProvider({ manual: true });
      const fake = fakeTransport();
      fake.transport.capabilities.mockResolvedValue(piiCapabilities);
      fake.transport.send.mockResolvedValue({
        status: 'accepted',
        turn_id: turnId,
        anonymize: true,
      });
      const view = renderChat(fake, { credentials: creds.provider });
      let startPromise!: Promise<boolean>;
      act(() => {
        startPromise = view.result.current.start();
      });
      await act(async () => {
        creds.issued[0]!.resolve({ expiresAt: '2026-11-27T13:00:00Z' });
        expect(await startPromise).toBe(true);
      });
      await act(async () => {
        expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(
          true,
        );
      });
      vi.setSystemTime(new Date('2026-11-27T12:03:34Z'));
      view.emit(started(1, turnId, '[EMAIL_1]'));
      view.emit(
        event(2, 'turn.dictionary.delta', {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        }),
      );
      view.emit(
        event(
          3,
          'agent.started',
          { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
          { turn: turnId, agent: true },
        ),
      );
      view.emit(
        event(
          4,
          'agent.text.done',
          { text: 'Delayed reply [EMAIL_1]' },
          { turn: turnId, agent: true },
        ),
      );
      view.emit(terminal(5, 'turn.completed', turnId));
      expect(view.result.current.transcript?.turns[0]).toMatchObject({
        input: '[EMAIL_1]',
        assistant: 'Delayed reply [EMAIL_1]',
        privacy: { mode: 'protected', status: 'processed' },
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it('blocks ack-first promotion on direct credential expiry without timer firing', async () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date('2026-11-27T12:00:00Z'));
      const creds = fakeCredentialProvider({ manual: true });
      const fake = fakeTransport();
      fake.transport.capabilities.mockResolvedValue(piiCapabilities);
      fake.transport.send.mockResolvedValue({
        status: 'accepted',
        turn_id: turnId,
        anonymize: true,
      });
      const view = renderChat(fake, { credentials: creds.provider });
      let startPromise!: Promise<boolean>;
      act(() => {
        startPromise = view.result.current.start();
      });
      await act(async () => {
        creds.issued[0]!.resolve({ expiresAt: '2026-11-27T12:01:00Z' });
        expect(await startPromise).toBe(true);
      });
      await act(async () => {
        expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(
          true,
        );
      });
      vi.setSystemTime(new Date('2026-11-27T12:02:00Z'));
      view.emit(started(1, turnId, '[EMAIL_1]'));
      view.emit(
        event(2, 'turn.dictionary.delta', {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        }),
      );
      expect(view.result.current.transcript?.turns[0]).toMatchObject({
        input: '',
        assistant: '',
        privacy: { mode: 'protected', status: 'unconfirmed' },
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it('blocks late ACK on direct credential expiry without timer firing and discards quarantine', async () => {
    vi.useFakeTimers();
    try {
      vi.setSystemTime(new Date('2026-11-27T12:00:00Z'));
      const creds = fakeCredentialProvider({ manual: true });
      const fake = fakeTransport();
      fake.transport.capabilities.mockResolvedValue(piiCapabilities);
      const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
      fake.transport.send.mockReturnValue(submission.promise);
      const view = renderChat(fake, { credentials: creds.provider });
      let startPromise!: Promise<boolean>;
      act(() => {
        startPromise = view.result.current.start();
      });
      await act(async () => {
        creds.issued[0]!.resolve({ expiresAt: '2026-11-27T12:01:00Z' });
        expect(await startPromise).toBe(true);
      });
      let pending!: Promise<boolean>;
      act(() => {
        pending = view.result.current.send('alice@example.test', { anonymize: true });
      });
      view.emit(started(1, turnId, '[EMAIL_1]'));
      view.emit(
        event(2, 'turn.dictionary.delta', {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        }),
      );
      view.emit(
        event(
          3,
          'agent.text.done',
          { text: 'Expired secret [EMAIL_1]' },
          { turn: turnId, agent: true },
        ),
      );
      vi.setSystemTime(new Date('2026-11-27T12:02:00Z'));
      await act(async () => {
        submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
        expect(await pending).toBe(true);
      });
      expect(view.result.current.transcript?.turns[0]).toMatchObject({
        input: '',
        assistant: '',
        privacy: { mode: 'protected', status: 'unconfirmed' },
      });
      expect(JSON.stringify(view.result.current)).not.toContain('Expired secret');
    } finally {
      vi.useRealTimers();
    }
  });

  it('discards quarantine on incoming pre-ack turn.cancelled and does not publish on late ACK', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.text.done',
        { text: 'Cancelled secret [EMAIL_1]' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(terminal(5, 'turn.cancelled', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Cancelled secret');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Cancelled secret');
  });

  it('keeps untrusted failure codes out of public pending state and requires wakeup provenance for scheduled bypass', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    const spoofTurnId = secondTurnId;
    view.emit(started(1, spoofTurnId, 'spoofed user input'));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'pending' },
    });
    view.emit(terminal(2, 'turn.failed', spoofTurnId));
    const failedTurn = view.result.current.transcript?.turns[0];
    expect(failedTurn?.failureCode).toBe('protected_unconfirmed');
    expect(JSON.stringify(view.result.current)).not.toContain('provider_failure');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    const afterAckFailure = view.result.current.transcript?.turns[0]?.failureCode;
    expect(afterAckFailure).toBe('protected_unconfirmed');
  });

  it('gates cron-labelled turns while ACK is unknown and preserves standalone cron outside the window', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(
      event(
        1,
        'turn.started',
        { turn_id: turnId, input: 'spoofed cron input', source: 'cron' },
        { turn: turnId },
      ),
    );
    expect(view.result.current.transcript?.turns[0]?.input).toBe('');
    expect(view.result.current.transcript?.turns[0]?.privacy?.status).toBe('pending');
    view.emit(terminal(2, 'turn.completed', turnId));
    const scheduledTurnId = secondTurnId;
    view.emit(
      event(
        3,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000002',
          occurrence_id: 'occ_00000000000000000000000002',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Scheduled prompt',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: scheduledTurnId },
      ),
    );
    view.emit(
      event(
        4,
        'turn.started',
        { turn_id: scheduledTurnId, input: 'cron job', source: 'cron' },
        { turn: scheduledTurnId },
      ),
    );
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '',
      source: 'cron',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'pending' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Scheduled prompt');
    expect(JSON.stringify(view.result.current)).not.toContain('cron job');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('cron job');
    view.emit(terminal(5, 'turn.completed', scheduledTurnId));
    const standaloneTurnId = 'cmpl_00000000000000000000000003';
    view.emit(
      event(
        6,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000003',
          occurrence_id: 'occ_00000000000000000000000003',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Standalone prompt',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: standaloneTurnId },
      ),
    );
    view.emit(
      event(
        7,
        'turn.started',
        { turn_id: standaloneTurnId, input: 'standalone cron job', source: 'cron' },
        { turn: standaloneTurnId },
      ),
    );
    expect(view.result.current.transcript?.turns[2]).toMatchObject({
      input: 'standalone cron job',
      source: 'cron',
    });
    expect(view.result.current.transcript?.turns[2]?.privacy).toBeUndefined();
    expect(view.result.current.transcript?.turns[2]?.cronWakeups).toHaveLength(1);
  });

  it('lets a matching ACK override cron labels for ack-first SSE with a wakeup', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();
    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(
      event(
        1,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000001',
          occurrence_id: 'occ_00000000000000000000000001',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Cron prompt must stay hidden',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: turnId },
      ),
    );
    view.emit(
      event(
        2,
        'turn.started',
        { turn_id: turnId, input: '[EMAIL_1]', source: 'cron' },
        { turn: turnId },
      ),
    );
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      source: 'cron',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'pending' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Cron prompt must stay hidden');
    expect(JSON.stringify(view.result.current)).not.toContain('[EMAIL_1]');
    view.emit(
      event(3, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '[EMAIL_1]',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'processed', revision: 1 },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Cron prompt must stay hidden');
  });

  it('quarantines cron-labelled SSE before ACK until the matching ACK and delta arrive', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(
      event(
        1,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000001',
          occurrence_id: 'occ_00000000000000000000000001',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Early cron prompt must stay hidden',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: turnId },
      ),
    );
    view.emit(
      event(
        2,
        'turn.started',
        { turn_id: turnId, input: 'Scrivi a [EMAIL_1]', source: 'cron' },
        { turn: turnId },
      ),
    );
    view.emit(
      event(3, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        4,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(5, 'agent.text.done', { text: 'Early reply [EMAIL_1]' }, { turn: turnId, agent: true }),
    );
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'pending' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Early cron prompt');
    expect(JSON.stringify(view.result.current)).not.toContain('Early reply');
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: 'Scrivi a [EMAIL_1]',
      assistant: 'Early reply [EMAIL_1]',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'processed', revision: 1 },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Early cron prompt');
  });

  it('does not reclassify or promote a cron-labelled turn on ACK mismatch', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(
      event(
        1,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000002',
          occurrence_id: 'occ_00000000000000000000000002',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Mismatch cron prompt',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(
        2,
        'turn.started',
        { turn_id: secondTurnId, input: 'mismatch input [EMAIL_1]', source: 'cron' },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(
        3,
        'turn.dictionary.delta',
        {
          turn_id: secondTurnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(4, 'agent.text.done', { text: 'mismatch secret' }, { turn: secondTurnId, agent: true }),
    );
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns).toHaveLength(1);
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      id: secondTurnId,
      input: '',
      assistant: '',
      source: 'cron',
      cronWakeups: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('mismatch input');
    expect(JSON.stringify(view.result.current)).not.toContain('mismatch secret');
    expect(JSON.stringify(view.result.current)).not.toContain('Mismatch cron prompt');
  });

  it('preserves an independent cron turn after ACK proves a different turn', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();
    await act(async () => {
      expect(await view.result.current.send('alice@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(
      event(
        1,
        'chat.cron.wakeup',
        {
          cron_id: 'cron_00000000000000000000000002',
          occurrence_id: 'occ_00000000000000000000000002',
          scheduled_at: '2026-10-24T06:00:00Z',
          delivered_at: '2026-10-24T06:00:01Z',
          prompt: 'Independent prompt',
          target_mode: 'same_chat',
          dispatch_mode: 'turn_started',
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(
        2,
        'turn.started',
        { turn_id: secondTurnId, input: 'independent cron job', source: 'cron' },
        { turn: secondTurnId },
      ),
    );
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: 'independent cron job',
      source: 'cron',
    });
    expect(view.result.current.transcript?.turns[0]?.privacy).toBeUndefined();
    expect(view.result.current.transcript?.turns[0]?.cronWakeups).toHaveLength(1);
    view.emit(terminal(3, 'turn.completed', secondTurnId));
    view.emit(started(4, turnId, '[EMAIL_1]'));
    view.emit(
      event(5, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '[EMAIL_1]',
      privacy: { mode: 'protected', status: 'processed' },
    });
  });

  it('rejects a blank candidate input without promoting it on matching ACK', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '   '));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'pending' },
    });
    view.emit(terminal(3, 'turn.completed', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('alice@example.test');
  });

  it('clears pending on zero dictionary revision without altering fail-closed terminal labels', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 0,
        dictionary_delta: {},
      }),
    );
    view.emit(terminal(3, 'turn.failed', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      status: 'failed',
      failureCode: 'protected_unconfirmed',
    });
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      status: 'failed',
      input: '',
      failureCode: 'protected_unconfirmed',
      privacy: { mode: 'protected', status: 'unconfirmed', revision: 0 },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('provider_failure');
    expect(JSON.stringify(view.result.current)).not.toContain('[EMAIL_1]');
  });

  it('does not retain candidate input on a stale stream generation or closed stream', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    await act(async () => {
      fake.streams[0]!.completion.reject(new ChatTransportError('network'));
    });
    expect(view.result.current.phase).toBe('disconnected');
    await act(async () => {
      expect(await view.result.current.reconnect()).toBe(true);
    });
    view.emit(started(1, turnId, '[EMAIL_1]'), 1);
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('alice@example.test');
  });

  it('masks the replayed protected turn when the matching ACK arrives while disconnected before any turn event', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    await act(async () => {
      fake.streams[0]!.completion.reject(new ChatTransportError('network'));
    });
    expect(view.result.current.phase).toBe('disconnected');
    expect(view.result.current.transcript?.turns).toHaveLength(0);
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.phase).toBe('disconnected');
    expect(view.result.current.transcript?.turns).toHaveLength(0);
    expect(JSON.stringify(view.result.current)).not.toContain('alice@example.test');
    await act(async () => {
      expect(await view.result.current.reconnect()).toBe(true);
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.text.done',
        { text: 'Replay secret [EMAIL_1]' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(terminal(5, 'turn.completed', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      status: 'completed',
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('alice@example.test');
    expect(JSON.stringify(view.result.current)).not.toContain('[EMAIL_1]');
    expect(JSON.stringify(view.result.current)).not.toContain('Replay secret');
    expect(JSON.stringify(view.result.current)).not.toContain('Planner');
    await expect(view.result.current.fetchTurnDictionary(turnId)).rejects.toMatchObject({
      kind: 'validation',
    });
    expect(fake.transport.dictionary).not.toHaveBeenCalled();
  });

  it('does not treat a repeated start for an existing turn as a fresh candidate', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    const submission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValue(submission.promise);
    const view = renderChat(fake);
    await view.start();
    let pending!: Promise<boolean>;
    act(() => {
      pending = view.result.current.send('alice@example.test', { anonymize: true });
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(
      event(
        4,
        'agent.text.done',
        { text: 'Original reply [EMAIL_1]' },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(started(5, turnId, 'duplicate input'));
    expect(view.result.current.transcript?.turns).toHaveLength(1);
    view.emit(terminal(6, 'turn.completed', turnId));
    await act(async () => {
      submission.resolve({ status: 'accepted', turn_id: turnId, anonymize: true });
      expect(await pending).toBe(true);
    });
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '[EMAIL_1]',
      assistant: 'Original reply [EMAIL_1]',
      privacy: { mode: 'protected', status: 'processed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('duplicate input');
  });

  it('clears quarantine on pre-ack cancellation with zero publish on late ack while preserving confirmed turns', async () => {
    const fake = fakeTransport();
    fake.transport.capabilities.mockResolvedValue(piiCapabilities);
    fake.transport.send.mockResolvedValue({
      status: 'accepted',
      turn_id: turnId,
      anonymize: true,
    });
    const view = renderChat(fake);
    await view.start();
    await act(async () => {
      expect(await view.result.current.send('first@example.test', { anonymize: true })).toBe(true);
    });
    view.emit(started(1, turnId, '[EMAIL_1]'));
    view.emit(
      event(2, 'turn.dictionary.delta', {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'first@example.test' },
      }),
    );
    view.emit(
      event(
        3,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: turnId, agent: true },
      ),
    );
    view.emit(event(4, 'agent.text.done', { text: 'First reply' }, { turn: turnId, agent: true }));
    view.emit(terminal(5, 'turn.completed', turnId));
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '[EMAIL_1]',
      assistant: 'First reply',
      privacy: { mode: 'protected', status: 'processed' },
    });
    const secondSubmission = deferred<Awaited<ReturnType<TestChatTransport['send']>>>();
    fake.transport.send.mockReturnValueOnce(secondSubmission.promise);
    fake.transport.cancel.mockResolvedValue({ turn_id: secondTurnId });
    let pendingSecond!: Promise<boolean>;
    act(() => {
      pendingSecond = view.result.current.send('second@example.test', { anonymize: true });
    });
    view.emit(started(6, secondTurnId, '[EMAIL_2]'));
    view.emit(
      event(
        7,
        'turn.dictionary.delta',
        {
          turn_id: secondTurnId,
          dictionary_revision: 2,
          dictionary_delta: { '[EMAIL_2]': 'second@example.test' },
        },
        { turn: secondTurnId },
      ),
    );
    view.emit(
      event(
        8,
        'agent.started',
        { name: 'Planner', role: 'orchestrator', model: 'gpt-4o', parent_id: null },
        { turn: secondTurnId, agent: true },
      ),
    );
    view.emit(
      event(9, 'agent.text.done', { text: 'Second secret' }, { turn: secondTurnId, agent: true }),
    );
    expect(view.result.current.canStop).toBe(true);
    await act(async () => {
      expect(await view.result.current.stop()).toBe(true);
    });
    expect(fake.transport.cancel).toHaveBeenCalledTimes(1);
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '',
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    await act(async () => {
      secondSubmission.resolve({ status: 'accepted', turn_id: secondTurnId, anonymize: true });
      expect(await pendingSecond).toBe(true);
    });
    expect(view.result.current.transcript?.turns[1]).toMatchObject({
      input: '',
      assistant: '',
      agents: [],
      privacy: { mode: 'protected', status: 'unconfirmed' },
    });
    expect(JSON.stringify(view.result.current)).not.toContain('Second secret');
    expect(view.result.current.transcript?.turns[0]).toMatchObject({
      input: '[EMAIL_1]',
      assistant: 'First reply',
      privacy: { mode: 'protected', status: 'processed' },
    });
  });
});
