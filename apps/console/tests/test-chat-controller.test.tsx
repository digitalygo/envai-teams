import { StrictMode, type ReactNode } from 'react';
import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { ChatTransportError } from '@/lib/test-chat/errors';
import { parseChatEvent } from '@/lib/test-chat/events';
import type { ChatCapabilities, TestChat } from '@/lib/test-chat/schemas';
import {
  useTestChat,
  type TestChatTransport,
  type UseTestChatOptions,
} from '@/lib/test-chat/use-test-chat';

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

function started(seq = 1, turn = turnId) {
  return event(seq, 'turn.started', { turn_id: turn, input: 'Hello team' }, { turn });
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
