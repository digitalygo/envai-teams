import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  hasKnownPlaceholders,
  isTurnRevealExpansionWithinLimit,
  maximumRevealRenderedChars,
  parseChatEvent,
  pickUsedDictionaryEntries,
  restorePlaceholders,
  type ChatEvent,
} from '@/lib/test-chat/events';
import {
  createChatState,
  markChatStopping,
  markProtectedTurnUnconfirmed,
  reduceChatEvent,
  reduceProtectedChatEvent,
  resolveProtectedTurn,
} from '@/lib/test-chat/reducer';
import { createChatEventParser, maximumSseFrameBytes } from '@/lib/test-chat/sse';
import {
  cancelChatTurn,
  ChatTransportError,
  checkChatCapabilities,
  getChatDictionary,
  maximumDictionaryResponseBytes,
  sendChatMessage,
  streamChatEvents,
} from '@/lib/test-chat/transport';

const id = (prefix: string, value = 1) => `${prefix}_${String(value).padStart(26, '0')}`;
const chatId = id('cht');
const turnId = id('cmpl');
const root = { instance_id: id('ag'), name: 'Coordinator', role: 'orchestrator', parent_id: null };
const member = {
  instance_id: id('ag', 2),
  name: 'Researcher',
  role: 'member',
  parent_id: root.instance_id,
};
const usage = { input_tokens: 12, output_tokens: 5, cost_usd: null, duration_ms: 42 };
const terminal = { turn_id: turnId, usage, cost: null, chat_usage: usage, chat_cost: null };
const scope = { apiKey: 'ephemeral-test-credential', projectId: 'project-test', chatId };
const capabilities = {
  protocol_version: 3,
  contract_version: 3,
  supported_contract_versions: [2, 3],
  legacy_v2_mode: 'historical_reads_replay_only',
  families: ['turn', 'agent', 'chat'],
  event_types: ['turn.started'],
  tool_kinds: ['client', 'server'],
  features: ['replay'],
};

function wire(
  type: string,
  seq: number,
  data: Record<string, unknown>,
  options: Record<string, unknown> = {},
) {
  return {
    v: 3,
    id: id('evt', seq),
    seq,
    ts: '2026-10-24T10:00:00Z',
    chat_id: chatId,
    turn_id: turnId,
    agent: type.startsWith('agent.') ? root : null,
    type,
    data,
    ...options,
  };
}

function event(
  type: string,
  seq: number,
  data: Record<string, unknown>,
  options: Record<string, unknown> = {},
): ChatEvent {
  return parseChatEvent(wire(type, seq, data, options));
}

function start(seq = 1, selectedTurnId = turnId, source?: 'user' | 'cron') {
  return event(
    'turn.started',
    seq,
    { turn_id: selectedTurnId, input: 'Hello', ...(source === undefined ? {} : { source }) },
    { turn_id: selectedTurnId },
  );
}

function cronWakeup(
  seq: number,
  selectedTurnId: string,
  occurrenceId: string,
  dispatchMode: 'turn_started' | 'turn_injected',
) {
  return event(
    'chat.cron.wakeup',
    seq,
    {
      cron_id: id('cron'),
      occurrence_id: occurrenceId,
      scheduled_at: '2026-10-24T10:00:00Z',
      delivered_at: '2026-10-24T10:00:01Z',
      prompt: 'Review the scheduled update',
      target_mode: 'same_chat',
      dispatch_mode: dispatchMode,
    },
    { turn_id: selectedTurnId },
  );
}

function agentStarted(seq = 2, agent: typeof root | typeof member = root) {
  return event(
    'agent.started',
    seq,
    { name: agent.name, role: agent.role, parent_id: agent.parent_id, model: 'model-test' },
    { agent },
  );
}

function streamResponse(
  chunks: Uint8Array[],
  options: { headers?: Record<string, string>; status?: number } = {},
) {
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        chunks.forEach((chunk) => controller.enqueue(chunk));
        controller.close();
      },
    }),
    {
      status: options.status ?? 200,
      headers: {
        'content-type': 'text/event-stream; charset=utf-8',
        'X-Envai-Contract-Version': '3',
        ...options.headers,
      },
    },
  );
}

function jsonResponse(data: unknown, status = 200, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { 'content-type': 'application/json', 'X-Envai-Contract-Version': '3', ...headers },
  });
}

function encoded(...events: ReturnType<typeof wire>[]) {
  return new TextEncoder().encode(
    events.map((item) => `data: ${JSON.stringify(item)}\n\n`).join(''),
  );
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ATP v3 validation', () => {
  it('validates the envelope and safely retains additive unknown event types', () => {
    const future = parseChatEvent(wire('agent.future.metric', 1, { nested: { safe: true } }));
    expect(future.kind).toBe('unknown');
    expect(future.data).toEqual({ nested: { safe: true } });
    expect(() => parseChatEvent(wire('future.event', 0, {}))).toThrow(ChatTransportError);
  });

  it.each([
    { v: 2 },
    { v: 4 },
    { seq: -1 },
    { seq: 1.5 },
    { seq: Number.MAX_SAFE_INTEGER + 1 },
    { id: 'bad' },
    { chat_id: 'bad' },
    { turn_id: 'bad' },
    { ts: 'yesterday' },
    { type: 'bad type' },
    { data: [] },
    { data: null },
    { agent: { name: 'unidentified' } },
  ])('rejects malformed envelope %j without exposing its payload', (change) => {
    try {
      parseChatEvent(wire('turn.started', 1, { turn_id: turnId, input: scope.apiKey }, change));
      expect.unreachable();
    } catch (error) {
      expect(error).toBeInstanceOf(ChatTransportError);
      expect(String(error)).not.toContain(scope.apiKey);
    }
  });

  it('requires known payload fields, consistent turn IDs and correct agent/null semantics', () => {
    for (const item of [
      wire('turn.started', 1, { turn_id: turnId }),
      wire('turn.started', 1, { turn_id: id('cmpl', 2), input: 'x' }),
      wire('turn.started', 1, { turn_id: turnId, input: 'x' }, { agent: root }),
      wire('agent.text.delta', 1, { delta: 'x' }, { agent: null }),
      wire('turn.started', 0, { turn_id: turnId, input: 'x' }),
      wire('turn.completed', 1, { ...terminal, finish_reason: 'done', usage: { input_tokens: 0 } }),
      wire('ping', 1, {}, { turn_id: null }),
      wire('ping', 0, {}),
      wire('agent.text.done', 1, { text: 'x' }, { turn_id: null }),
    ]) {
      expect(() => parseChatEvent(item)).toThrow(ChatTransportError);
    }
    expect(parseChatEvent(wire('ping', 0, {}, { turn_id: null })).kind).toBe('ping');
  });

  it('accepts nullable costs, unknown usage metrics and additive payload fields', () => {
    const parsed = event('turn.completed', 1, {
      ...terminal,
      finish_reason: 'completed',
      future_field: true,
      usage: { ...usage, future_metric: 12 },
    });
    expect(parsed.data).toMatchObject({ cost: null, usage: { cost_usd: null } });
  });

  it('validates all declared reserved payloads without treating capabilities as a parser allowlist', () => {
    const payloads: [string, Record<string, unknown>][] = [
      ['turn.steered', { turn_id: turnId, text: 'Steer' }],
      ['agent.plan', { plan: 'Plan' }],
      ['agent.reasoning.delta', { delta: 'a' }],
      ['agent.reasoning.done', { text: 'a' }],
      [
        'agent.delegated',
        {
          child_instance_id: member.instance_id,
          child_name: member.name,
          mode: 'background',
          title: 'Research it',
          task: 'Task',
        },
      ],
      ['agent.tool.delta', { call_id: 'tool-a', delta: 'a' }],
      [
        'agent.escalate',
        {
          escalation_id: 'a',
          agent_id: member.instance_id,
          reason: 'Check',
          tool_name: 'tool',
          args: {},
        },
      ],
      ['agent.escalation.result', { escalation_id: 'a', approve: false, reason: 'No' }],
      [
        'agent.artifact',
        { artifact_id: 'artifact', name: 'name', media_type: 'text/plain', size: 0 },
      ],
      ['agent.context.compacting', {}],
      ['agent.context.compacted', { new_context: 'Context' }],
      [
        'approval.request',
        {
          approval_id: 'approval',
          origin_agent_id: root.instance_id,
          tool_name: 'tool',
          args: {},
          reason: 'Check',
          deadline: '2026-10-25T10:00:00Z',
        },
      ],
      ['approval.response', { approval_id: 'approval', approve: false, reason: 'No' }],
      ['approval.expire', { approval_id: 'approval' }],
    ];
    for (const [type, data] of payloads) {
      const agent =
        type.startsWith('agent.') || type === 'approval.request' || type === 'approval.expire'
          ? root
          : null;
      expect(event(type, 1, data, { agent }).kind).toBe(type);
    }
  });

  it('validates cron wakeups and the optional cron turn source', () => {
    expect(cronWakeup(1, turnId, id('occ'), 'turn_started').kind).toBe('chat.cron.wakeup');
    expect(
      event(
        'turn.started',
        2,
        { turn_id: turnId, input: 'Scheduled prompt', source: 'cron' },
        { turn_id: turnId },
      ).data,
    ).toMatchObject({ source: 'cron' });
    expect(
      event('turn.started', 3, { turn_id: turnId, input: 'User prompt' }, { turn_id: turnId }).data,
    ).not.toHaveProperty('source');
    for (const data of [
      { ...cronWakeup(4, turnId, id('occ'), 'turn_started').data, prompt: '  ' },
      { ...cronWakeup(5, turnId, id('occ'), 'turn_started').data, dispatch_mode: 'unknown' },
      { ...cronWakeup(6, turnId, id('occ'), 'turn_started').data, occurrence_id: 'bad' },
    ]) {
      expect(() => event('chat.cron.wakeup', 7, data, { turn_id: turnId })).toThrow(
        ChatTransportError,
      );
    }
    expect(() =>
      event(
        'turn.started',
        8,
        { turn_id: turnId, input: 'Input', source: 'system' },
        { turn_id: turnId },
      ),
    ).toThrow(ChatTransportError);
  });

  it('rejects blank, multiline and overlong chat titles', () => {
    for (const title of [' ', 'one\ntwo', 'a'.repeat(256)]) {
      expect(() => event('chat.title.updated', 1, { title })).toThrow(ChatTransportError);
    }
    expect(event('chat.title.updated', 1, { title: '🌱'.repeat(255) }).kind).toBe(
      'chat.title.updated',
    );
  });
});

describe('chat event reducer', () => {
  it('attaches a start wakeup regardless of whether it arrives before or after turn.started', () => {
    const scheduledTurnId = id('cmpl', 2);
    let state = createChatState(chatId);
    state = reduceChatEvent(state, cronWakeup(1, scheduledTurnId, id('occ'), 'turn_started'));
    expect(state.pendingCronWakeups).toHaveLength(1);
    state = reduceChatEvent(state, start(2, scheduledTurnId, 'cron'));
    expect(state.pendingCronWakeups).toHaveLength(0);
    expect(state.turns[0]).toMatchObject({
      id: scheduledTurnId,
      input: 'Hello',
      source: 'cron',
      cronWakeups: [{ occurrenceId: id('occ'), dispatchMode: 'turn_started' }],
    });

    state = reduceChatEvent(state, cronWakeup(3, scheduledTurnId, id('occ', 2), 'turn_started'));
    expect(state.turns[0]?.cronWakeups).toHaveLength(2);
  });

  it('keeps an injected wakeup separate from the original turn input and source, deduplicating occurrences', () => {
    let state = reduceChatEvent(createChatState(chatId), start());
    state = reduceChatEvent(state, cronWakeup(2, turnId, id('occ'), 'turn_injected'));
    state = reduceChatEvent(state, cronWakeup(3, turnId, id('occ'), 'turn_injected'));
    expect(state).toMatchObject({
      cursor: 3,
      turns: [
        {
          input: 'Hello',
          source: 'user',
          cronWakeups: [
            {
              occurrenceId: id('occ'),
              prompt: 'Review the scheduled update',
              dispatchMode: 'turn_injected',
            },
          ],
        },
      ],
    });
  });

  it('bounds unmatched cron wakeups without changing unknown-event retention', () => {
    let state = createChatState(chatId);
    for (let seq = 1; seq <= 513; seq += 1) {
      state = reduceChatEvent(state, cronWakeup(seq, turnId, id('occ', seq), 'turn_started'));
    }
    expect(state.pendingCronWakeups).toHaveLength(512);
    for (let seq = 514; seq <= 520; seq += 1) {
      state = reduceChatEvent(state, event('future.event', seq, {}));
    }
    expect(state.pendingCronWakeups).toHaveLength(505);
    expect(state.recentEvents).toHaveLength(512);

    let activeState = reduceChatEvent(createChatState(chatId), start());
    for (let seq = 2; seq <= 514; seq += 1) {
      activeState = reduceChatEvent(
        activeState,
        cronWakeup(seq, turnId, id('occ', seq), 'turn_injected'),
      );
    }
    expect(activeState.turns[0]).toMatchObject({ input: 'Hello', source: 'user' });
    expect(activeState.turns[0]?.cronWakeups).toHaveLength(512);
  });

  it('drops cron wakeups that cannot be attributed to a turn', () => {
    const unattributable: ChatEvent = {
      ...cronWakeup(1, turnId, id('occ'), 'turn_started'),
      turn_id: null,
    };
    const state = reduceChatEvent(createChatState(chatId), unattributable);
    expect(state.pendingCronWakeups).toHaveLength(0);
    expect(state.cursor).toBe(1);
    expect(state.historyIncomplete).toBe(false);
  });

  it('keeps user input, final root text and member activity separate across multiple turns', () => {
    let state = createChatState(chatId);
    const original = state;
    for (const item of [
      start(),
      agentStarted(),
      agentStarted(3, member),
      event('agent.text.delta', 4, { delta: 'provisional ' }),
      event('agent.text.delta', 5, { delta: 'answer' }),
      event('agent.text.delta', 6, { delta: 'Member detail' }, { agent: member }),
      event('agent.text.done', 7, { text: 'Final answer' }),
      event('agent.done', 8, { status: 'completed', summary: 'Done', usage, duration_ms: 42 }),
    ])
      state = reduceChatEvent(state, item);
    expect(state.turns[0]).toMatchObject({
      input: 'Hello',
      assistant: 'Final answer',
      status: 'running',
    });
    expect(state.turns[0]?.agents[1]?.text).toBe('Member detail');
    expect(state.turns[0]?.agents[0]?.status).toBe('done');
    state = reduceChatEvent(
      state,
      event('turn.completed', 9, { ...terminal, finish_reason: 'completed' }),
    );
    state = reduceChatEvent(state, start(10, id('cmpl', 2)));
    expect(state.turns.map((turn) => turn.status)).toEqual(['completed', 'running']);
    expect(state.cursor).toBe(10);
    expect(original.turns).toEqual([]);
  });

  it.each(['cancelled', 'failed'] as const)(
    'preserves partial root output when a turn is %s',
    (status) => {
      let state = [
        start(),
        agentStarted(),
        event('agent.text.delta', 3, { delta: 'Partial answer' }),
      ].reduce(reduceChatEvent, createChatState(chatId));
      state = markChatStopping(state, turnId);
      expect(state.turns[0]?.status).toBe('stopping');
      state = reduceChatEvent(
        state,
        event(`turn.${status}`, 4, {
          ...terminal,
          ...(status === 'failed'
            ? { code: 'provider_failed', message: 'Failed' }
            : { reason: 'user_cancelled' }),
        }),
      );
      expect(state.turns[0]).toMatchObject({
        status,
        assistant: 'Partial answer',
        usage,
        cost: null,
      });
      expect(markChatStopping(state).turns[0]?.status).toBe(status);
      expect(state.turns[0]?.failureCode).toBe(status === 'failed' ? 'provider_failed' : null);
    },
  );

  it('ignores heartbeat, stale chat, duplicate and out-of-order events without changing the cursor', () => {
    const state = [start(), agentStarted()].reduce(reduceChatEvent, createChatState(chatId));
    expect(reduceChatEvent(state, event('ping', 0, {}, { turn_id: null }))).toBe(state);
    expect(reduceChatEvent(state, start())).toBe(state);
    expect(reduceChatEvent(state, agentStarted())).toBe(state);
    expect(
      reduceChatEvent(
        state,
        event('agent.text.delta', 3, { delta: 'stale' }, { chat_id: id('cht', 2) }),
      ),
    ).toBe(state);
  });

  it('keeps the last contiguous cursor on gaps and only clears the warning after full explicit replay', () => {
    let state = [start(), agentStarted()].reduce(reduceChatEvent, createChatState(chatId));
    const terminalEvent = event('turn.completed', 5, { ...terminal, finish_reason: 'completed' });
    state = reduceChatEvent(state, terminalEvent);
    expect(state).toMatchObject({ cursor: 2, historyIncomplete: true, missingThrough: 5 });
    expect(state.turns[0]?.status).toBe('running');
    state = reduceChatEvent(state, event('agent.text.delta', 3, { delta: 'Partial' }));
    expect(state).toMatchObject({ cursor: 3, historyIncomplete: true });
    state = reduceChatEvent(state, event('agent.text.done', 4, { text: 'Restored' }));
    expect(state.historyIncomplete).toBe(true);
    state = reduceChatEvent(state, terminalEvent);
    expect(state).toMatchObject({ cursor: 5, historyIncomplete: false, missingThrough: null });
    expect(state.turns[0]).toMatchObject({ assistant: 'Restored', status: 'completed' });
  });

  it('never silently resets sequence history after restart or reused event IDs', () => {
    const state = [start(), agentStarted()].reduce(reduceChatEvent, createChatState(chatId));
    const reset = reduceChatEvent(
      state,
      event(
        'turn.started',
        1,
        { turn_id: id('cmpl', 3), input: 'Restarted' },
        { turn_id: id('cmpl', 3), id: id('evt', 30) },
      ),
    );
    expect(reset).toMatchObject({ cursor: 2, historyIncomplete: true, missingThrough: null });
    const duplicate = reduceChatEvent(
      state,
      event('agent.text.delta', 3, { delta: 'repeat' }, { id: id('evt') }),
    );
    expect(duplicate).toMatchObject({ cursor: 2, historyIncomplete: true });
    expect(
      reduceChatEvent(state, event('future.event', 2, {}, { id: id('evt', 99) })),
    ).toMatchObject({ cursor: 2, historyIncomplete: true, missingThrough: null });
    const next = reduceChatEvent(reset, event('future.event', 3, {}));
    expect(next.historyIncomplete).toBe(true);
    expect(reduceChatEvent(next, event('future.event', 5, {})).missingThrough).toBeNull();
  });

  it('advances unknown events, updates titles, bounds dedup memory and leaves unsupported activity untouched', () => {
    let state = reduceChatEvent(createChatState(chatId), start());
    state = reduceChatEvent(state, event('chat.title.updated', 2, { title: 'Test title' }));
    state = reduceChatEvent(state, event('turn.steered', 3, { turn_id: turnId, text: 'Guidance' }));
    for (let seq = 4; seq <= 520; seq += 1)
      state = reduceChatEvent(state, event('future.event', seq, {}));
    expect(state).toMatchObject({ title: 'Test title', cursor: 520, historyIncomplete: false });
    expect(state.recentEvents).toHaveLength(512);
    expect(state.turns[0]?.assistant).toBe('');
  });

  it('does not invent missing turns, missing agents or overlapping active turns', () => {
    expect(reduceChatEvent(createChatState(chatId), agentStarted(1))).toMatchObject({
      historyIncomplete: true,
    });
    const state = reduceChatEvent(createChatState(chatId), start());
    expect(reduceChatEvent(state, start(2, id('cmpl', 2)))).toMatchObject({
      historyIncomplete: true,
    });
    expect(
      reduceChatEvent(state, event('agent.text.delta', 2, { delta: 'Missing agent' })),
    ).toMatchObject({ historyIncomplete: true });
    expect(reduceChatEvent(state, start(2)).turns).toHaveLength(1);
    expect(markChatStopping(state, 'other').turns[0]?.status).toBe('running');
  });

  it('ignores late events for terminal turns and does not reactivate done agents', () => {
    let state = [
      start(),
      agentStarted(),
      agentStarted(3),
      event('agent.done', 4, { status: 'completed', summary: 'Done', usage, duration_ms: 42 }),
    ].reduce(reduceChatEvent, createChatState(chatId));
    state = reduceChatEvent(state, event('agent.text.delta', 5, { delta: 'late' }));
    expect(state.turns[0]?.assistant).toBe('');
    state = reduceChatEvent(
      state,
      event('turn.completed', 6, { ...terminal, finish_reason: 'completed' }),
    );
    state = reduceChatEvent(state, start(7, id('cmpl', 2)));
    state = reduceChatEvent(
      state,
      event('turn.failed', 8, { ...terminal, code: 'late', message: 'Late' }),
    );
    expect(state.turns.map((turn) => turn.status)).toEqual(['completed', 'running']);
  });

  it('shows client tools waiting without executing them and isolates same-named calls by agent instance', () => {
    const callId = id('tc');
    const tool = {
      call_id: callId,
      tool_name: 'external_action',
      kind: 'client',
      args: { secret: 'not retained' },
    };
    let state = [start(), agentStarted(), agentStarted(3, member)].reduce(
      reduceChatEvent,
      createChatState(chatId),
    );
    state = reduceChatEvent(state, event('agent.tool.start', 4, tool));
    state = reduceChatEvent(
      state,
      event('agent.tool.request', 5, {
        ...tool,
        signature: { alg: 'EdDSA', kid: 'public', sig: 'signature' },
      }),
    );
    state = reduceChatEvent(state, event('agent.tool.start', 6, tool, { agent: member }));
    expect(state.turns[0]?.tools.map((item) => item.status)).toEqual(['waiting', 'running']);
    expect(JSON.stringify(state)).not.toContain('not retained');
    state = reduceChatEvent(
      state,
      event('agent.tool.result', 7, { call_id: callId, output: 'done', is_error: false }),
    );
    state = reduceChatEvent(
      state,
      event(
        'agent.tool.complete',
        8,
        { call_id: callId, result: { failed: true }, is_error: true, usage },
        { agent: member },
      ),
    );
    state = reduceChatEvent(
      state,
      event('agent.failed', 9, { code: 'tool_failed', message: 'Tool failed' }, { agent: member }),
    );
    state = reduceChatEvent(state, event('agent.plan', 10, { plan: 'Ignored detail' }));
    expect(state.turns[0]?.tools.map((item) => item.status)).toEqual(['completed', 'failed']);
    expect(state.turns[0]?.agents[1]).toMatchObject({ status: 'failed', outcome: 'tool_failed' });
    state = reduceChatEvent(
      state,
      event('agent.done', 11, { status: 'failed', summary: 'Failed', usage, duration_ms: 42 }),
    );
    expect(state.turns[0]?.agents[0]).toMatchObject({ status: 'failed', outcome: 'failed' });
  });
});

describe('bounded SSE parser and ephemeral authenticated transport', () => {
  it('reassembles UTF-8 byte fragments, CRLF boundaries and multiline SSE data', async () => {
    const source = `: keepalive\r\nevent: ignored\r\nid: ignored\r\ndata: ${JSON.stringify(wire('turn.started', 1, { turn_id: turnId, input: 'Ciao 🌱 café' })).replace(',"data":', ',\r\ndata: "data":')}\r\n\r\n`;
    const bytes = new TextEncoder().encode(source);
    const fetchMock = vi
      .fn()
      .mockResolvedValue(streamResponse(Array.from(bytes, (byte) => new Uint8Array([byte]))));
    vi.stubGlobal('fetch', fetchMock);
    const events: ChatEvent[] = [];
    let opened = false;
    await streamChatEvents({
      ...scope,
      after: 0,
      onOpen: () => {
        opened = true;
      },
      onEvent: (item) => {
        expect(opened).toBe(true);
        events.push(item);
      },
    });
    expect(events).toHaveLength(1);
    expect(events[0]?.data).toEqual({ turn_id: turnId, input: 'Ciao 🌱 café' });
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`/api/v1/atp/v3/chats/${chatId}/events?after=0`);
    expect(new Headers(init.headers).get('Authorization')).toBe(`Bearer ${scope.apiKey}`);
    expect(new Headers(init.headers).get('X-Envai-Project-Id')).toBe(scope.projectId);
    expect(new Headers(init.headers).get('X-Envai-Contract-Version')).toBe('3');
    expect(init).toMatchObject({
      credentials: 'omit',
      cache: 'no-store',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
    });
    expect(url).not.toContain(scope.apiKey);
  });

  it('resumes only the explicit cursor and does not post or reconnect on stream EOF', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(
        streamResponse([encoded(wire('turn.started', 8, { turn_id: turnId, input: 'Resume' }))]),
      );
    vi.stubGlobal('fetch', fetchMock);
    const onOpen = vi.fn();
    const onEvent = vi.fn();
    await streamChatEvents({ ...scope, after: 7, onOpen, onEvent });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(fetchMock.mock.calls[0]?.[0]).toContain('?after=7');
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(onEvent).toHaveBeenCalledTimes(1);
  });

  it.each<{ headers?: Record<string, string>; status?: number }>([
    { headers: { 'X-Envai-Contract-Version': '2' } },
    { headers: { 'X-Envai-Contract-Version': '' } },
    { headers: { 'content-type': 'application/json' } },
    { status: 201 },
  ])('never reports connected before validating stream HTTP metadata %j', async (options) => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(streamResponse([], options)));
    const onOpen = vi.fn();
    await expect(
      streamChatEvents({ ...scope, after: 0, onOpen, onEvent: vi.fn() }),
    ).rejects.toMatchObject({ kind: 'protocol' });
    expect(onOpen).not.toHaveBeenCalled();
  });

  it('rejects a missing body, invalid cursor and truncated or malformed SSE rather than claiming completion', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(null, {
        headers: { 'content-type': 'text/event-stream', 'X-Envai-Contract-Version': '3' },
      }),
    );
    vi.stubGlobal('fetch', fetchMock);
    await expect(
      streamChatEvents({ ...scope, after: 0, onOpen: vi.fn(), onEvent: vi.fn() }),
    ).rejects.toMatchObject({ kind: 'protocol' });
    for (const after of [-1, 1.5, Infinity]) {
      await expect(
        streamChatEvents({ ...scope, after, onOpen: vi.fn(), onEvent: vi.fn() }),
      ).rejects.toMatchObject({ kind: 'validation' });
    }
    for (const content of [
      'data: invalid\n\n',
      `data: ${JSON.stringify(wire('turn.started', 1, { turn_id: turnId, input: 'partial' }))}\n`,
    ]) {
      fetchMock.mockResolvedValue(streamResponse([new TextEncoder().encode(content)]));
      await expect(
        streamChatEvents({ ...scope, after: 0, onOpen: vi.fn(), onEvent: vi.fn() }),
      ).rejects.toMatchObject({ kind: 'protocol' });
    }
    fetchMock.mockResolvedValue(streamResponse([new Uint8Array([0xff])]));
    await expect(
      streamChatEvents({ ...scope, after: 0, onOpen: vi.fn(), onEvent: vi.fn() }),
    ).rejects.toMatchObject({ kind: 'protocol' });
  });

  it('accepts SSE LF, CR and empty/comment frames while bounding frame memory', () => {
    const onEvent = vi.fn();
    const parser = createChatEventParser(onEvent);
    parser.push('data\n\n: comment\r\r');
    parser.push(
      `data: ${JSON.stringify(wire('turn.started', 1, { turn_id: turnId, input: 'x' }))}\r\r`,
    );
    parser.finish();
    expect(onEvent).toHaveBeenCalledTimes(1);
    const noTerminator = createChatEventParser(vi.fn());
    noTerminator.push(': incomplete');
    expect(() => noTerminator.finish()).toThrow(ChatTransportError);
    expect(() => createChatEventParser(vi.fn()).push('x'.repeat(maximumSseFrameBytes + 1))).toThrow(
      ChatTransportError,
    );
    expect(() =>
      createChatEventParser(vi.fn()).push(`data: ${'x'.repeat(maximumSseFrameBytes)}\n`),
    ).toThrow(ChatTransportError);
  });

  it('aborts only the subscription, releases its reader and never calls server cancellation', async () => {
    const controller = new AbortController();
    const cancel = vi.fn();
    const response = new Response(new ReadableStream<Uint8Array>({ cancel }), {
      headers: { 'content-type': 'text/event-stream', 'X-Envai-Contract-Version': '3' },
    });
    const fetchMock = vi.fn().mockResolvedValue(response);
    vi.stubGlobal('fetch', fetchMock);
    await expect(
      streamChatEvents({
        ...scope,
        signal: controller.signal,
        after: 0,
        onOpen: () => controller.abort(),
        onEvent: vi.fn(),
      }),
    ).rejects.toMatchObject({ kind: 'aborted' });
    expect(cancel).toHaveBeenCalledTimes(1);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(response.body?.locked).toBe(false);
  });

  it('reports stream failures without retrying or leaking original network error messages', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          new ReadableStream({
            start(controller) {
              controller.error(new Error(scope.apiKey));
            },
          }),
          { headers: { 'content-type': 'text/event-stream', 'X-Envai-Contract-Version': '3' } },
        ),
      ),
    );
    await expect(
      streamChatEvents({ ...scope, after: 0, onOpen: vi.fn(), onEvent: vi.fn() }),
    ).rejects.toMatchObject({ kind: 'network', message: 'network' });
  });

  it('does not open an already aborted handshake and suppresses reader cleanup failures', async () => {
    const controller = new AbortController();
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(async () => {
        controller.abort();
        return streamResponse([]);
      }),
    );
    const onOpen = vi.fn();
    await expect(
      streamChatEvents({ ...scope, signal: controller.signal, after: 0, onOpen, onEvent: vi.fn() }),
    ).rejects.toMatchObject({ kind: 'aborted' });
    expect(onOpen).not.toHaveBeenCalled();
    const cleanupController = new AbortController();
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          new ReadableStream<Uint8Array>({
            cancel() {
              throw new Error(scope.apiKey);
            },
          }),
          { headers: { 'content-type': 'text/event-stream', 'X-Envai-Contract-Version': '3' } },
        ),
      ),
    );
    await expect(
      streamChatEvents({
        ...scope,
        signal: cleanupController.signal,
        after: 0,
        onOpen: () => cleanupController.abort(),
        onEvent: vi.fn(),
      }),
    ).rejects.toMatchObject({ kind: 'aborted', message: 'aborted' });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          new ReadableStream<Uint8Array>({
            cancel() {
              throw new Error(scope.apiKey);
            },
          }),
          { headers: { 'content-type': 'text/event-stream', 'X-Envai-Contract-Version': '2' } },
        ),
      ),
    );
    await expect(
      streamChatEvents({ ...scope, after: 0, onOpen, onEvent: vi.fn() }),
    ).rejects.toMatchObject({ kind: 'protocol', message: 'protocol' });
  });

  it('checks protocol capabilities with the key only in ephemeral request headers', async () => {
    const fetchMock = vi.fn().mockResolvedValue(jsonResponse(capabilities));
    vi.stubGlobal('fetch', fetchMock);
    await expect(checkChatCapabilities(scope)).resolves.toEqual(capabilities);
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/api/v1/atp/v3/capabilities');
    fetchMock.mockResolvedValue(jsonResponse({ ...capabilities, protocol_version: 2 }));
    await expect(checkChatCapabilities(scope)).rejects.toMatchObject({
      kind: 'protocol',
      outcomeUnknown: false,
    });
  });

  it('sends a single explicit paid submission and a separate server cancel acknowledgment', async () => {
    const fetchMock = vi
      .fn()
      .mockImplementation(async () => jsonResponse({ status: 'accepted', turn_id: turnId }, 202));
    vi.stubGlobal('fetch', fetchMock);
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).resolves.toEqual({
      status: 'accepted',
      turn_id: turnId,
    });
    await expect(cancelChatTurn(scope)).resolves.toEqual({ turn_id: turnId });
    const [sendUrl, sendInit] = fetchMock.mock.calls[0] as [string, RequestInit];
    const [cancelUrl, cancelInit] = fetchMock.mock.calls[1] as [string, RequestInit];
    expect(sendUrl).toBe(`/api/v1/atp/v3/chats/${chatId}/messages`);
    expect(sendInit.body).toBe(JSON.stringify({ message: 'Hello' }));
    expect(sendInit.method).toBe('POST');
    expect(new Headers(sendInit.headers).has('Idempotency-Key')).toBe(false);
    expect(cancelUrl).toBe(`/api/v1/atp/v3/chats/${chatId}/cancel`);
    expect(cancelInit.body).toBeUndefined();
    expect(cancelInit.method).toBe('POST');
  });

  it.each([
    [401, 'unauthenticated'],
    [403, 'forbidden'],
    [404, 'notFound'],
    [409, 'conflict'],
    [422, 'validation'],
    [429, 'rateLimit'],
    [503, 'unavailable'],
    [500, 'server'],
  ])(
    'maps HTTP %s safely to %s without exposing server diagnostics or retrying',
    async (status, kind) => {
      const fetchMock = vi
        .fn()
        .mockResolvedValue(jsonResponse({ error: { message: scope.apiKey } }, Number(status)));
      vi.stubGlobal('fetch', fetchMock);
      await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
        kind,
        message: kind,
        outcomeUnknown: Number(status) >= 500,
      });
      expect(fetchMock).toHaveBeenCalledTimes(1);
    },
  );

  it('marks ambiguous accepted mutation responses and network failures without paid automatic retries', async () => {
    const fetchMock = vi.fn().mockRejectedValue(new Error(scope.apiKey));
    vi.stubGlobal('fetch', fetchMock);
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'network',
      outcomeUnknown: true,
      message: 'network',
    });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    fetchMock.mockResolvedValue(
      jsonResponse({ status: 'accepted', turn_id: turnId }, 202, {
        'X-Envai-Contract-Version': '2',
      }),
    );
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'protocol',
      outcomeUnknown: true,
    });
    fetchMock.mockResolvedValue(jsonResponse({ status: 'accepted', turn_id: 'bad' }, 202));
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'protocol',
      outcomeUnknown: true,
    });
    fetchMock.mockResolvedValue(
      new Response('malformed', {
        status: 202,
        headers: { 'content-type': 'application/json', 'X-Envai-Contract-Version': '3' },
      }),
    );
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'protocol',
      outcomeUnknown: true,
    });
  });

  it('validates empty inputs and pre-aborted requests locally and distinguishes in-flight mutation aborts', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    for (const change of [{ apiKey: '' }, { apiKey: 'bad\r\nvalue' }, { projectId: ' ' }]) {
      await expect(checkChatCapabilities({ ...scope, ...change })).rejects.toMatchObject({
        kind: 'validation',
      });
    }
    await expect(sendChatMessage({ ...scope, message: ' ' })).rejects.toMatchObject({
      kind: 'validation',
    });
    const controller = new AbortController();
    controller.abort();
    await expect(
      checkChatCapabilities({ ...scope, signal: controller.signal }),
    ).rejects.toMatchObject({ kind: 'aborted', outcomeUnknown: false });
    expect(fetchMock).not.toHaveBeenCalled();
    const inFlight = new AbortController();
    fetchMock.mockImplementation(() => {
      inFlight.abort();
      throw new Error('aborted');
    });
    await expect(
      sendChatMessage({ ...scope, message: 'Hello', signal: inFlight.signal }),
    ).rejects.toMatchObject({ kind: 'aborted', outcomeUnknown: true });
  });
});

describe('billing refusal events', () => {
  const limitNotice = {
    reason: 'limit_reached',
    scope: 'project',
    currency: 'EUR',
    reset_at: null,
    amount: '12.500000000000',
    remaining: '0.000000000001',
  };
  const creditData = { reason: 'credit_exhausted', scope: 'company', currency: 'EUR' };

  it('accepts pre-admission billing notices with a null turn id and no agent', () => {
    const parsed = event('billing.limit_reached', 1, limitNotice, { turn_id: null });
    expect(parsed.kind).toBe('billing.limit_reached');
    expect(parsed.turn_id).toBeNull();
    expect(parsed.agent).toBeNull();
    expect(parsed.data).toEqual(limitNotice);
  });

  it('accepts mid-turn billing notices bound to the real accepted turn', () => {
    const parsed = event('billing.credit_exhausted', 2, creditData, { turn_id: turnId });
    expect(parsed.kind).toBe('billing.credit_exhausted');
    expect(parsed.turn_id).toBe(turnId);
  });

  it('keeps unknown billing reasons and additive metadata forward compatible without leaking them into known fields', () => {
    const parsed = event(
      'billing.credit_exhausted',
      1,
      { ...creditData, reason: 'financial_review_required', future_field: 'future' },
      { turn_id: null },
    );
    expect(parsed.kind).toBe('billing.credit_exhausted');
    expect(parsed.data).toEqual({
      reason: 'financial_review_required',
      scope: 'company',
      currency: 'EUR',
    });
    const reserved = event(
      'billing.limit_reached',
      2,
      { ...limitNotice, reason: 'limit_reserved' },
      { turn_id: null },
    );
    expect(reserved.data).toMatchObject({ reason: 'limit_reserved' });
  });

  it('never exposes company amounts on credit exhaustion and rejects forbidden billing fields', () => {
    const leaked = parseChatEvent(
      wire(
        'billing.credit_exhausted',
        1,
        { ...creditData, amount: '5.000000000000', remaining: '4', internal_id: scope.apiKey },
        { turn_id: null },
      ),
    );
    expect(leaked.data).not.toHaveProperty('amount');
    expect(leaked.data).not.toHaveProperty('remaining');
    expect(JSON.stringify(leaked.data)).not.toContain(scope.apiKey);
    for (const item of [
      wire('billing.limit_reached', 1, { ...limitNotice, scope: 'company' }, { turn_id: null }),
      wire(
        'billing.credit_exhausted',
        1,
        { reason: 'credit_exhausted', scope: 'project', currency: 'EUR' },
        { turn_id: null },
      ),
      wire('billing.limit_reached', 1, limitNotice, { agent: root }),
      wire('billing.limit_reached', 1, limitNotice, { turn_id: 'bad' }),
      wire('billing.limit_reached', 0, limitNotice, { turn_id: null }),
      wire(
        'billing.credit_exhausted',
        1,
        { reason: 'credit_exhausted', scope: 'company' },
        { turn_id: null },
      ),
      wire('billing.limit_reached', 1, { ...limitNotice, amount: 'NaN' }, { turn_id: null }),
      wire('billing.limit_reached', 1, { ...limitNotice, amount: '-1' }, { turn_id: null }),
      wire('billing.limit_reached', 1, { ...limitNotice, amount: '01.5' }, { turn_id: null }),
      wire('billing.limit_reached', 1, { ...limitNotice, amount: '1e3' }, { turn_id: null }),
      wire(
        'billing.limit_reached',
        1,
        { ...limitNotice, amount: '1'.repeat(32) },
        { turn_id: null },
      ),
      wire('billing.limit_reached', 1, { ...limitNotice, reset_at: 'tomorrow' }, { turn_id: null }),
      wire('billing.limit_reached', 1, { ...limitNotice, currency: 'eur' }, { turn_id: null }),
      wire('billing.limit_reached', 1, { ...limitNotice, reason: '   ' }, { turn_id: null }),
      wire(
        'billing.credit_exhausted',
        1,
        { reason: '', scope: 'company', currency: 'EUR' },
        { turn_id: null },
      ),
    ]) {
      expect(() => parseChatEvent(item)).toThrow(ChatTransportError);
    }
  });

  it('keeps a valid reset date and a valid tiny sub-cent amount on limit notices', () => {
    const parsed = event(
      'billing.limit_reached',
      1,
      {
        ...limitNotice,
        reset_at: '2026-11-01T00:00:00Z',
        amount: '0.000000000001',
        remaining: '0',
      },
      { turn_id: null },
    );
    expect(parsed.data).toEqual({
      reason: 'limit_reached',
      scope: 'project',
      currency: 'EUR',
      reset_at: '2026-11-01T00:00:00Z',
      amount: '0.000000000001',
      remaining: '0',
    });
  });

  it('advances the cursor without inventing turns or lifecycle changes for billing notices', () => {
    let state = createChatState(chatId);
    state = reduceChatEvent(
      state,
      event('billing.credit_exhausted', 1, creditData, { turn_id: null }),
    );
    expect(state.cursor).toBe(1);
    expect(state.turns).toEqual([]);
    expect(state.historyIncomplete).toBe(false);
    state = reduceChatEvent(state, event('turn.started', 2, { turn_id: turnId, input: 'Hello' }));
    state = reduceChatEvent(
      state,
      event('billing.credit_exhausted', 3, creditData, { turn_id: turnId }),
    );
    const running = state.turns.find((turn) => turn.id === turnId);
    expect(running?.status).toBe('running');
    expect(running?.usage).toBeNull();
    state = reduceChatEvent(
      state,
      event(
        'billing.limit_reached',
        4,
        { reason: 'limit_reached', scope: 'api_key', currency: 'EUR' },
        { turn_id: id('cmpl', 9) },
      ),
    );
    expect(state.historyIncomplete).toBe(false);
    expect(state.turns.find((turn) => turn.id === turnId)?.status).toBe('running');
  });

  it('ends the turn only on the authoritative terminal event after a mid-turn billing notice', () => {
    let state = createChatState(chatId);
    state = reduceChatEvent(state, event('turn.started', 1, { turn_id: turnId, input: 'Hello' }));
    state = reduceChatEvent(
      state,
      event('billing.credit_exhausted', 2, creditData, { turn_id: turnId }),
    );
    state = reduceChatEvent(
      state,
      event('turn.cancelled', 3, {
        turn_id: turnId,
        usage,
        cost: null,
        chat_usage: usage,
        chat_cost: null,
        reason: 'user_request',
      }),
    );
    expect(state.turns[0]?.status).toBe('cancelled');
    expect(state.turns[0]?.cost).toBeNull();
  });

  it('ignores duplicated billing deliveries of the same event id and keeps the cursor stable', () => {
    let state = createChatState(chatId);
    state = reduceChatEvent(
      state,
      event('billing.credit_exhausted', 1, creditData, { turn_id: null, id: id('evt', 50) }),
    );
    const afterFirst = state;
    state = reduceChatEvent(
      state,
      event('billing.credit_exhausted', 1, creditData, { turn_id: null, id: id('evt', 50) }),
    );
    expect(state).toBe(afterFirst);
  });
});

describe('typed HTTP 402 billing refusal', () => {
  const notice402 = {
    id: id('evt', 90),
    type: 'billing.credit_exhausted',
    reason: 'credit_exhausted',
    scope: 'company',
    currency: 'EUR',
  };

  function refusal(body: string, status = 402) {
    return new Response(body, { status, headers: { 'content-type': 'application/json' } });
  }

  it('parses the bounded sanitized notice into a billing transport error with a known outcome', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      refusal(
        JSON.stringify({
          error: {
            type: 'billing_error',
            code: 'billing_wallet_insufficient',
            details: { notice: { ...notice402, internal_note: scope.apiKey } },
          },
        }),
      ),
    );
    vi.stubGlobal('fetch', fetchMock);
    const error = await sendChatMessage({ ...scope, message: 'Hello' }).then(
      () => null,
      (value: unknown) => value as ChatTransportError,
    );
    expect(error).toBeInstanceOf(ChatTransportError);
    expect(error).toMatchObject({ kind: 'billing', status: 402, outcomeUnknown: false });
    expect(error?.notice).toEqual({
      id: notice402.id,
      type: notice402.type,
      reason: notice402.reason,
      scope: 'company',
      currency: 'EUR',
      resetAt: null,
      amount: null,
      remaining: null,
      turnId: null,
    });
    expect(JSON.stringify(error?.notice)).not.toContain(scope.apiKey);
  });

  it('keeps own-scope amounts and a valid reset date for project limit refusals', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        refusal(
          JSON.stringify({
            error: {
              type: 'billing_error',
              code: 'billing_project_limit_reached',
              details: {
                notice: {
                  id: id('evt', 91),
                  type: 'billing.limit_reached',
                  reason: 'limit_insufficient',
                  scope: 'api_key',
                  currency: 'EUR',
                  reset_at: '2026-11-01T00:00:00Z',
                  amount: '12.5',
                  remaining: '0.003',
                },
              },
            },
          }),
        ),
      ),
    );
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'billing',
      status: 402,
      outcomeUnknown: false,
      notice: {
        type: 'billing.limit_reached',
        scope: 'api_key',
        resetAt: '2026-11-01T00:00:00Z',
        amount: '12.5',
        remaining: '0.003',
      },
    });
  });

  it('drops company amounts and unknown fields from the HTTP notice without failing the refusal', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        refusal(
          JSON.stringify({
            error: {
              type: 'billing_error',
              code: 'billing_wallet_insufficient',
              details: {
                notice: { ...notice402, amount: '5.000000000000', internal_id: scope.apiKey },
              },
            },
          }),
        ),
      ),
    );
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'billing',
      notice: { scope: 'company', amount: null, remaining: null, resetAt: null },
    });
  });

  it('falls back to a noticeless billing error for malformed or oversized refusal bodies', async () => {
    const malformed = [refusal('not json'), refusal('[]'), refusal(JSON.stringify({ error: 5 }))];
    for (const response of malformed) {
      vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response));
      await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
        kind: 'billing',
        status: 402,
        outcomeUnknown: false,
        notice: null,
      });
    }
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        refusal(
          JSON.stringify({
            error: { type: 'billing_error', details: { notice: notice402 } },
            padding: 'x'.repeat(16384),
          }),
        ),
      ),
    );
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'billing',
      notice: null,
    });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        refusal(
          JSON.stringify({
            error: { type: 'billing_error', details: { notice: { ...notice402, id: 'bad' } } },
          }),
        ),
      ),
    );
    await expect(sendChatMessage({ ...scope, message: 'Hello' })).rejects.toMatchObject({
      kind: 'billing',
      notice: null,
    });
  });
});

describe('PII anonymization protocol contract and delta stripping', () => {
  it('parses turn.dictionary.delta and strips dictionary_delta from delta, terminal, and unknown events', () => {
    const deltaEvent = parseChatEvent({
      v: 3,
      id: id('evt', 100),
      seq: 2,
      ts: '2026-10-24T06:30:00Z',
      chat_id: chatId,
      turn_id: turnId,
      agent: null,
      type: 'turn.dictionary.delta',
      data: {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
      },
    });
    expect(deltaEvent.kind).toBe('turn.dictionary.delta');
    expect(deltaEvent.data).toEqual({ turn_id: turnId, dictionary_revision: 1 });
    expect('dictionary_delta' in deltaEvent.data).toBe(false);

    for (const terminalType of ['turn.completed', 'turn.cancelled', 'turn.failed'] as const) {
      const parsed = parseChatEvent(
        event(terminalType, 3, {
          turn_id: turnId,
          usage,
          cost: null,
          chat_usage: usage,
          chat_cost: null,
          finish_reason: 'stop',
          reason: 'user_request',
          code: 'provider_failure',
          message: 'model failed',
          anonymize: true,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        }),
      );
      expect('dictionary_delta' in parsed.data).toBe(false);
    }

    const unknown = parseChatEvent({
      v: 3,
      id: id('evt', 101),
      seq: 4,
      ts: '2026-10-24T06:30:00Z',
      chat_id: chatId,
      turn_id: turnId,
      agent: null,
      type: 'future.privacy.event',
      data: {
        dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        safe_flag: true,
      },
    });
    expect(unknown.kind).toBe('unknown');
    expect(unknown.data).toEqual({ safe_flag: true });
    expect('dictionary_delta' in unknown.data).toBe(false);
  });

  it('rejects malformed turn.dictionary.delta events', () => {
    expect(() =>
      parseChatEvent({
        v: 3,
        id: id('evt', 102),
        seq: 0,
        ts: '2026-10-24T06:30:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: null,
        type: 'turn.dictionary.delta',
        data: {
          turn_id: turnId,
          dictionary_revision: 1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        },
      }),
    ).toThrow(ChatTransportError);

    expect(() =>
      parseChatEvent({
        v: 3,
        id: id('evt', 103),
        seq: 2,
        ts: '2026-10-24T06:30:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: null,
        type: 'turn.dictionary.delta',
        data: {
          turn_id: turnId,
          dictionary_revision: -1,
          dictionary_delta: { '[EMAIL_1]': 'alice@example.test' },
        },
      }),
    ).toThrow(ChatTransportError);

    for (const badData of [
      { turn_id: turnId, dictionary_revision: 1 },
      { turn_id: turnId, dictionary_revision: 1, dictionary_delta: null },
      { turn_id: turnId, dictionary_revision: 1, dictionary_delta: ['bad'] },
      { turn_id: turnId, dictionary_revision: 1, dictionary_delta: 'bad' },
      { turn_id: turnId, dictionary_revision: 1, dictionary_delta: { '[EMAIL_1]': 123 } },
      { turn_id: turnId, dictionary_revision: 1, dictionary_delta: { '[EMAIL_1]': null } },
      { turn_id: turnId, dictionary_revision: 1, dictionary_delta: {}, extra: true },
    ]) {
      expect(() =>
        parseChatEvent({
          v: 3,
          id: id('evt', 104),
          seq: 2,
          ts: '2026-10-24T06:30:00Z',
          chat_id: chatId,
          turn_id: turnId,
          agent: null,
          type: 'turn.dictionary.delta',
          data: badData,
        }),
      ).toThrow(ChatTransportError);
    }
  });

  it('enforces Dictionary schema boundaries before dropping dictionary_delta without exposing contents', () => {
    const allowedLabels = [
      'AGE',
      'AMOUNT',
      'BUILDINGNUM',
      'CATASTO',
      'CF',
      'CITY',
      'CREDITCARDNUMBER',
      'DATE',
      'DOCID',
      'EMAIL',
      'FULLNAME',
      'GENDER',
      'IBAN',
      'ID_DOC',
      'IPADDR',
      'ORG',
      'PIVA',
      'PROVINCE',
      'STREET',
      'TARGA',
      'TELEPHONENUM',
      'TIME',
      'URL',
      'ZIPCODE',
    ] as const;

    const makeDeltaEvent = (dictionaryDelta: unknown) => ({
      v: 3,
      id: id('evt', 105),
      seq: 2,
      ts: '2026-10-24T06:30:00Z',
      chat_id: chatId,
      turn_id: turnId,
      agent: null,
      type: 'turn.dictionary.delta',
      data: {
        turn_id: turnId,
        dictionary_revision: 1,
        dictionary_delta: dictionaryDelta,
      },
    });

    const emptyDelta = parseChatEvent(makeDeltaEvent({}));
    expect(emptyDelta.kind).toBe('turn.dictionary.delta');
    expect(emptyDelta.data).toEqual({ turn_id: turnId, dictionary_revision: 1 });
    expect('dictionary_delta' in emptyDelta.data).toBe(false);

    const allLabelsDelta: Record<string, string> = {};
    for (const [index, label] of allowedLabels.entries()) {
      allLabelsDelta[`[${label}_${index + 1}]`] = 'v';
    }
    allLabelsDelta['[EMAIL_999999999]'] = 'alice@example.test';
    allLabelsDelta['[FULLNAME_1]'] = 'a'.repeat(4096);
    allLabelsDelta['[ORG_1]'] = '😀'.repeat(4096);
    allLabelsDelta['[CITY_1]'] = `${'a'.repeat(4095)}😀`;

    const validBoundary = parseChatEvent(makeDeltaEvent(allLabelsDelta));
    expect(validBoundary.kind).toBe('turn.dictionary.delta');
    expect(validBoundary.data).toEqual({ turn_id: turnId, dictionary_revision: 1 });
    expect(JSON.stringify(validBoundary)).not.toContain('alice@example.test');
    expect(JSON.stringify(validBoundary)).not.toContain('EMAIL_999999999');

    const maxEntriesDelta: Record<string, string> = {};
    for (let index = 1; index <= 10_000; index += 1) {
      maxEntriesDelta[`[EMAIL_${index}]`] = 'x';
    }
    const parsedMax = parseChatEvent(makeDeltaEvent(maxEntriesDelta));
    expect(parsedMax.kind).toBe('turn.dictionary.delta');
    expect('dictionary_delta' in parsedMax.data).toBe(false);

    const overMaxEntriesDelta: Record<string, string> = {
      ...maxEntriesDelta,
      '[EMAIL_10001]': 'x',
    };
    expect(() => parseChatEvent(makeDeltaEvent(overMaxEntriesDelta))).toThrow(ChatTransportError);

    const invalidDictionaries: unknown[] = [
      new Date(),
      { '[EMAIL_1]': '' },
      { '[EMAIL_1]': 'a'.repeat(4097) },
      { '[EMAIL_1]': '😀'.repeat(4097) },
      { '[EMAIL_1]': `${'a'.repeat(4096)}😀` },
      { '[EMAIL_0]': 'alice@example.test' },
      { '[EMAIL_01]': 'alice@example.test' },
      { '[EMAIL_1000000000]': 'alice@example.test' },
      { '[EMAIL_-1]': 'alice@example.test' },
      { '[EMAIL_abc]': 'alice@example.test' },
      { '[email_1]': 'alice@example.test' },
      { '[UNKNOWN_1]': 'alice@example.test' },
      { EMAIL_1: 'alice@example.test' },
      { '[EMAIL_1] ': 'alice@example.test' },
      JSON.parse('{"__proto__":"alice@example.test"}'),
    ];

    for (const invalidDelta of invalidDictionaries) {
      let caught: unknown;
      try {
        parseChatEvent(makeDeltaEvent(invalidDelta));
      } catch (error) {
        caught = error;
      }
      expect(caught).toBeInstanceOf(ChatTransportError);
      expect((caught as ChatTransportError).message).toBe('protocol');
      expect(JSON.stringify(caught)).not.toContain('alice@example.test');
    }
  });

  it('suppresses all cron wakeups on unconfirmed/non-processed protected turns and clears them if status is revoked, without changing standalone/legacy cron', () => {
    let preTurnState = createChatState(chatId);
    preTurnState = reduceProtectedChatEvent(
      preTurnState,
      cronWakeup(1, turnId, id('occ', 1), 'turn_injected'),
    );
    preTurnState = reduceProtectedChatEvent(preTurnState, start(2, turnId));
    expect(preTurnState.turns[0]?.privacy?.status).toBe('pending');
    expect(preTurnState.turns[0]?.cronWakeups).toEqual([]);
    expect(preTurnState.pendingCronWakeups).toEqual([]);
    expect(JSON.stringify(preTurnState)).not.toContain('Review the scheduled update');

    let postTurnState = reduceProtectedChatEvent(createChatState(chatId), start(1, turnId));
    postTurnState = reduceProtectedChatEvent(
      postTurnState,
      cronWakeup(2, turnId, id('occ', 2), 'turn_injected'),
    );
    postTurnState = reduceProtectedChatEvent(
      postTurnState,
      cronWakeup(3, turnId, id('occ', 11), 'turn_started'),
    );
    expect(postTurnState.turns[0]?.cronWakeups).toEqual([]);
    expect(JSON.stringify(postTurnState)).not.toContain('Review the scheduled update');

    let precedenceState = reduceChatEvent(
      createChatState(chatId),
      cronWakeup(1, turnId, id('occ', 12), 'turn_started'),
    );
    expect(precedenceState.pendingCronWakeups).toHaveLength(1);
    precedenceState = reduceProtectedChatEvent(precedenceState, start(2, turnId, 'cron'));
    expect(precedenceState.turns[0]).toMatchObject({
      input: '',
      source: 'cron',
      privacy: { mode: 'protected', status: 'pending' },
      cronWakeups: [],
    });
    expect(precedenceState.pendingCronWakeups).toEqual([]);
    expect(JSON.stringify(precedenceState)).not.toContain('Review the scheduled update');

    let processedState = reduceProtectedChatEvent(createChatState(chatId), start(1, turnId));
    processedState = resolveProtectedTurn(processedState, turnId, '[EMAIL_1]', 1);
    processedState = reduceProtectedChatEvent(
      processedState,
      cronWakeup(2, turnId, id('occ', 3), 'turn_injected'),
    );
    expect(processedState.turns[0]?.cronWakeups).toHaveLength(1);

    const revokedState = markProtectedTurnUnconfirmed(processedState, turnId);
    expect(revokedState.turns[0]?.privacy?.status).toBe('unconfirmed');
    expect(revokedState.turns[0]?.cronWakeups).toEqual([]);

    const preflightFailedState = reduceProtectedChatEvent(
      processedState,
      event('turn.failed', 3, {
        turn_id: turnId,
        usage,
        cost: null,
        chat_usage: usage,
        chat_cost: null,
        code: 'pii_preflight_failed',
        message: 'preflight failed',
      }),
    );
    expect(preflightFailedState.turns[0]?.privacy?.status).toBe('preflight_failed');
    expect(preflightFailedState.turns[0]?.cronWakeups).toEqual([]);

    const standaloneTurnId = id('cmpl', 9);
    let standaloneState = reduceChatEvent(
      createChatState(chatId),
      cronWakeup(1, standaloneTurnId, id('occ', 4), 'turn_started'),
    );
    standaloneState = reduceChatEvent(standaloneState, start(2, standaloneTurnId, 'cron'));
    expect(standaloneState.turns[0]?.source).toBe('cron');
    expect(standaloneState.turns[0]?.privacy).toBeUndefined();
    expect(standaloneState.turns[0]?.cronWakeups).toHaveLength(1);

    const legacyTurnId = id('cmpl', 10);
    let legacyState = reduceChatEvent(createChatState(chatId), start(1, legacyTurnId));
    legacyState = reduceChatEvent(
      legacyState,
      cronWakeup(2, legacyTurnId, id('occ', 5), 'turn_injected'),
    );
    expect(legacyState.turns[0]?.privacy).toBeUndefined();
    expect(legacyState.turns[0]?.cronWakeups).toHaveLength(1);
  });

  it('omits anonymize when off, sends anonymize: true when opted in, and treats missing/malformed ack as unknown outcome', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(
      new Response(JSON.stringify({ status: 'accepted', turn_id: turnId }), {
        status: 202,
        headers: {
          'content-type': 'application/json',
          'X-Envai-Contract-Version': '3',
        },
      }),
    );
    vi.stubGlobal('fetch', fetchMock);
    await sendChatMessage({ ...scope, message: 'Hello' });
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1]?.body as string)).toEqual({ message: 'Hello' });

    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ status: 'accepted', turn_id: turnId, anonymize: true }), {
        status: 202,
        headers: {
          'content-type': 'application/json',
          'X-Envai-Contract-Version': '3',
        },
      }),
    );
    const accepted = await sendChatMessage({
      ...scope,
      message: 'alice@example.test',
      anonymize: true,
    });
    expect(accepted.anonymize).toBe(true);
    expect(JSON.parse(fetchMock.mock.calls[1]?.[1]?.body as string)).toEqual({
      message: 'alice@example.test',
      anonymize: true,
    });

    for (const badBody of [
      { status: 'accepted', turn_id: turnId },
      { status: 'accepted', turn_id: turnId, anonymize: false },
      { status: 'accepted', turn_id: turnId, anonymize: 'yes' },
    ]) {
      fetchMock.mockResolvedValueOnce(
        new Response(JSON.stringify(badBody), {
          status: 202,
          headers: {
            'content-type': 'application/json',
            'X-Envai-Contract-Version': '3',
          },
        }),
      );
      await expect(
        sendChatMessage({ ...scope, message: 'alice@example.test', anonymize: true }),
      ).rejects.toMatchObject({
        kind: 'protocol',
        outcomeUnknown: true,
      });
    }
    expect(fetchMock).toHaveBeenCalledTimes(5);
  });

  it('fetches the authoritative full chat dictionary and validates identity, minimum revision, and bounds', async () => {
    const fetchMock = vi.fn().mockResolvedValueOnce(
      jsonResponse({
        chat_id: chatId,
        dictionary: { '[EMAIL_1]': 'alice@example.test', '[FULLNAME_1]': 'Alice' },
        dictionary_revision: 3,
      }),
    );
    vi.stubGlobal('fetch', fetchMock);

    await expect(getChatDictionary({ ...scope, minimumRevision: 2 })).resolves.toEqual({
      chatId,
      dictionary: { '[EMAIL_1]': 'alice@example.test', '[FULLNAME_1]': 'Alice' },
      revision: 3,
    });

    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe(`/api/v1/atp/v3/chats/${chatId}/dictionary`);
    expect(url).not.toContain('turn_id');
    expect(init.method).toBe('GET');
    expect(init.credentials).toBe('omit');
    expect(init.cache).toBe('no-store');
    expect(init.redirect).toBe('error');
    expect(init.referrerPolicy).toBe('no-referrer');
    expect(new Headers(init.headers).get('Authorization')).toBe(`Bearer ${scope.apiKey}`);
    expect(new Headers(init.headers).get('X-Envai-Project-Id')).toBe(scope.projectId);
    expect(new Headers(init.headers).get('X-Envai-Contract-Version')).toBe('3');

    fetchMock.mockResolvedValueOnce(
      jsonResponse({
        chat_id: id('cht', 99),
        dictionary: { '[EMAIL_1]': 'alice@example.test' },
        dictionary_revision: 3,
      }),
    );
    await expect(getChatDictionary({ ...scope, minimumRevision: 2 })).rejects.toMatchObject({
      kind: 'protocol',
    });

    fetchMock.mockResolvedValueOnce(
      jsonResponse({
        chat_id: chatId,
        dictionary: { '[EMAIL_1]': 'alice@example.test' },
        dictionary_revision: 1,
      }),
    );
    await expect(getChatDictionary({ ...scope, minimumRevision: 2 })).rejects.toMatchObject({
      kind: 'protocol',
    });

    fetchMock.mockResolvedValueOnce(
      jsonResponse({
        chat_id: chatId,
        dictionary: { '[UNKNOWN_1]': 'alice@example.test' },
        dictionary_revision: 3,
      }),
    );
    await expect(getChatDictionary({ ...scope, minimumRevision: 2 })).rejects.toMatchObject({
      kind: 'protocol',
    });

    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ error: { type: 'not_found', message: scope.apiKey } }), {
        status: 404,
        headers: { 'content-type': 'application/json', 'X-Envai-Contract-Version': '3' },
      }),
    );
    const notFound = await getChatDictionary(scope).catch((err: unknown) => err);
    expect(notFound).toMatchObject({ kind: 'notFound', status: 404 });
    expect(String(notFound)).not.toContain(scope.apiKey);
  });

  it('restores known placeholders in exactly one pass while leaving unknown placeholders unchanged', () => {
    expect(hasKnownPlaceholders('Hello [EMAIL_1]')).toBe(true);
    expect(hasKnownPlaceholders('Hello [UNKNOWN_1] and [EMAIL_0]')).toBe(false);
    expect(
      restorePlaceholders('Contact [EMAIL_1] or [EMAIL_99] and [UNKNOWN_1]', {
        '[EMAIL_1]': 'see [FULLNAME_1]',
        '[FULLNAME_1]': 'Mario Rossi',
      }),
    ).toBe('Contact see [FULLNAME_1] or [EMAIL_99] and [UNKNOWN_1]');
  });

  it('bounds getChatDictionary decoded response bytes before parse via streamed reader with cancellation and allows valid escaped wire cap', async () => {
    const fetchMock = vi.fn<typeof fetch>();
    vi.stubGlobal('fetch', fetchMock);

    const escapedChunk = '\\u0041'.repeat(4096);
    const entries: string[] = [];
    for (let i = 1; i <= 256; i += 1) {
      entries.push(`"[ORG_${i}]":"${escapedChunk}"`);
    }
    const validEscapedPayload = `{"chat_id":"${chatId}","dictionary":{${entries.join(',')}},"dictionary_revision":1}`;
    expect(validEscapedPayload.length).toBeGreaterThan(4 * 1024 * 1024);
    expect(validEscapedPayload.length).toBeLessThan(maximumDictionaryResponseBytes);

    fetchMock.mockResolvedValueOnce(
      new Response(validEscapedPayload, {
        status: 200,
        headers: { 'content-type': 'application/json', 'X-Envai-Contract-Version': '3' },
      }),
    );
    const validResult = await getChatDictionary(scope);
    expect(validResult.dictionary['[ORG_1]']).toBe('A'.repeat(4096));

    let cancelled = false;
    let reads = 0;
    const oversizeStream = new ReadableStream<Uint8Array>({
      pull(controller) {
        reads += 1;
        if (reads === 1) {
          controller.enqueue(new Uint8Array(maximumDictionaryResponseBytes));
        } else {
          controller.enqueue(new Uint8Array(1));
        }
      },
      cancel() {
        cancelled = true;
      },
    });
    const parseSpy = vi.spyOn(JSON, 'parse');
    fetchMock.mockResolvedValueOnce(
      new Response(oversizeStream, {
        status: 200,
        headers: { 'content-type': 'application/json', 'X-Envai-Contract-Version': '3' },
      }),
    );
    await expect(getChatDictionary(scope)).rejects.toMatchObject({ kind: 'protocol' });
    expect(cancelled).toBe(true);
    expect(parseSpy).not.toHaveBeenCalled();

    let headerCancelled = false;
    const headerOversizeStream = new ReadableStream<Uint8Array>({
      pull(controller) {
        controller.enqueue(new Uint8Array(1));
      },
      cancel() {
        headerCancelled = true;
      },
    });
    fetchMock.mockResolvedValueOnce(
      new Response(headerOversizeStream, {
        status: 200,
        headers: {
          'content-type': 'application/json',
          'content-length': String(maximumDictionaryResponseBytes + 1),
          'X-Envai-Contract-Version': '3',
        },
      }),
    );
    await expect(getChatDictionary(scope)).rejects.toMatchObject({ kind: 'protocol' });
    expect(headerCancelled).toBe(true);
    expect(parseSpy).not.toHaveBeenCalled();
    parseSpy.mockRestore();
  });

  it('minimizes retained dictionary keys and bounds combined rendered text expansion without truncation', () => {
    const minimized = pickUsedDictionaryEntries(['Mail [EMAIL_1]'], {
      '[EMAIL_1]': 'alice@example.test',
      '[IBAN_1]': 'IT60X0542811101000000123456',
    });
    expect(minimized).toEqual({ '[EMAIL_1]': 'alice@example.test' });

    const halfLimit = Math.floor(maximumRevealRenderedChars / 2);
    const bigDict = {
      '[EMAIL_1]': 'a'.repeat(4000),
    };
    const withinInput = '[EMAIL_1]'.repeat(130);
    const withinAssistant = '[EMAIL_1]'.repeat(130);
    expect(isTurnRevealExpansionWithinLimit(withinInput, withinAssistant, bigDict)).toBe(true);

    const halfText = 'x'.repeat(halfLimit + 100);
    expect(isTurnRevealExpansionWithinLimit(halfText, null, {})).toBe(true);
    expect(isTurnRevealExpansionWithinLimit(halfText, halfText, {})).toBe(false);

    const repeatedPlaceholders = '[EMAIL_1]'.repeat(300);
    expect(isTurnRevealExpansionWithinLimit(repeatedPlaceholders, null, bigDict)).toBe(false);
  });

  it('tracks explicit canonical root agent.text.done final text separately from partial deltas and subagents', () => {
    let state = createChatState(chatId);
    state = reduceChatEvent(state, start(1, turnId));
    state = reduceChatEvent(
      state,
      event(
        'agent.started',
        2,
        { name: root.name, role: root.role, model: 'gpt-4o', parent_id: null },
        { agent: root },
      ),
    );
    state = reduceChatEvent(
      state,
      event(
        'agent.started',
        3,
        { name: member.name, role: member.role, model: 'gpt-4o', parent_id: root.instance_id },
        { agent: member },
      ),
    );
    state = reduceChatEvent(
      state,
      event('agent.text.delta', 4, { delta: 'Partial [EMAIL_1]' }, { agent: root }),
    );
    expect(state.turns[0]?.assistant).toBe('Partial [EMAIL_1]');
    expect(state.turns[0]?.assistantFinal).toBe(false);

    state = reduceChatEvent(
      state,
      event('agent.text.done', 5, { text: 'Subagent done' }, { agent: member }),
    );
    expect(state.turns[0]?.assistant).toBe('Partial [EMAIL_1]');
    expect(state.turns[0]?.assistantFinal).toBe(false);

    state = reduceChatEvent(
      state,
      event('agent.text.done', 6, { text: 'Final [EMAIL_1]' }, { agent: root }),
    );
    expect(state.turns[0]?.assistant).toBe('Final [EMAIL_1]');
    expect(state.turns[0]?.assistantFinal).toBe(true);
  });
});
