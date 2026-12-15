import type { ChatEvent, ChatUsage } from './events';

export type ChatAgentActivity = {
  id: string;
  name: string;
  role: string;
  parentId: string | null;
  model: string | null;
  text: string;
  status: 'running' | 'done' | 'failed';
  outcome: string | null;
};

export type ChatToolActivity = {
  id: string;
  agentId: string;
  name: string;
  kind: string;
  status: 'running' | 'waiting' | 'completed' | 'failed';
};

export type ChatCronWakeup = {
  occurrenceId: string;
  prompt: string;
  dispatchMode: 'turn_started' | 'turn_injected';
};

type PendingChatCronWakeup = ChatCronWakeup & {
  turnId: string;
  seq: number;
};

export type ChatTurnPrivacy = {
  mode: 'protected';
  status: 'pending' | 'processed' | 'preflight_failed' | 'unconfirmed';
  revision: number | null;
};

export type ChatTurn = {
  id: string;
  input: string;
  source: 'user' | 'cron';
  cronWakeups: ChatCronWakeup[];
  status: 'running' | 'stopping' | 'completed' | 'cancelled' | 'failed';
  assistant: string;
  assistantFinal?: boolean;
  agents: ChatAgentActivity[];
  tools: ChatToolActivity[];
  usage: ChatUsage | null;
  cost: number | null;
  failureCode: string | null;
  privacy?: ChatTurnPrivacy;
};

export type ChatState = {
  chatId: string;
  cursor: number;
  title: string | null;
  turns: ChatTurn[];
  historyIncomplete: boolean;
  missingThrough: number | null;
  recentEvents: { id: string; seq: number }[];
  pendingCronWakeups: PendingChatCronWakeup[];
};

const maximumRecentEvents = 512;

export const protectedUnconfirmedFailureCode = 'protected_unconfirmed';

export function createChatState(chatId: string): ChatState {
  return {
    chatId,
    cursor: 0,
    title: null,
    turns: [],
    historyIncomplete: false,
    missingThrough: null,
    recentEvents: [],
    pendingCronWakeups: [],
  };
}

export function isChatTurnActive(turn: ChatTurn): boolean {
  return turn.status === 'running' || turn.status === 'stopping';
}

export function markChatStopping(state: ChatState, turnId?: string): ChatState {
  return {
    ...state,
    turns: state.turns.map((turn) =>
      isChatTurnActive(turn) && (turnId === undefined || turn.id === turnId)
        ? { ...turn, status: 'stopping' }
        : turn,
    ),
  };
}

function updateAgent(
  turn: ChatTurn,
  agentId: string,
  update: Partial<ChatAgentActivity>,
): ChatTurn {
  return {
    ...turn,
    agents: turn.agents.map((agent) => (agent.id === agentId ? { ...agent, ...update } : agent)),
  };
}

function applyTurnEvent(turn: ChatTurn, event: ChatEvent): ChatTurn {
  if (!isChatTurnActive(turn)) {
    return turn;
  }
  if (
    event.kind === 'turn.completed' ||
    event.kind === 'turn.cancelled' ||
    event.kind === 'turn.failed'
  ) {
    const preflightFailed =
      event.kind === 'turn.failed' && event.data.code === 'pii_preflight_failed';
    const privacy = preflightFailed
      ? ({
          mode: 'protected',
          status: 'preflight_failed',
          revision: turn.privacy?.revision ?? null,
        } satisfies ChatTurnPrivacy)
      : turn.privacy;
    return {
      ...turn,
      ...(preflightFailed
        ? {
            input: '',
            assistant: '',
            assistantFinal: false,
            agents: [],
            tools: [],
            cronWakeups: [],
          }
        : {}),
      status:
        event.kind === 'turn.completed'
          ? 'completed'
          : event.kind === 'turn.cancelled'
            ? 'cancelled'
            : 'failed',
      usage: event.data.usage,
      cost: event.data.cost,
      failureCode:
        event.kind === 'turn.failed'
          ? turn.privacy?.mode === 'protected' && turn.privacy.status !== 'processed'
            ? protectedUnconfirmedFailureCode
            : event.data.code
          : null,
      ...(privacy === undefined ? {} : { privacy }),
    };
  }
  if (event.kind === 'turn.dictionary.delta') {
    if (turn.privacy !== undefined && turn.privacy.status !== 'pending') {
      return turn;
    }
    const revision = event.data.dictionary_revision;
    const existing = turn.privacy;
    return {
      ...turn,
      privacy:
        existing === undefined
          ? { mode: 'protected', status: 'pending', revision }
          : { ...existing, revision },
    };
  }
  if (turn.privacy?.mode === 'protected' && turn.privacy.status !== 'processed') {
    return turn;
  }
  const source = event.agent;
  if (source === null) {
    return turn;
  }
  const agent = turn.agents.find((item) => item.id === source.instance_id);
  switch (event.kind) {
    case 'agent.started':
      if (agent !== undefined) {
        return turn;
      }
      return {
        ...turn,
        agents: [
          ...turn.agents,
          {
            id: source.instance_id,
            name: event.data.name,
            role: event.data.role,
            parentId: event.data.parent_id,
            model: event.data.model,
            text: '',
            status: 'running',
            outcome: null,
          },
        ],
      };
    case 'agent.text.delta':
    case 'agent.text.done': {
      if (agent === undefined || agent.status !== 'running') {
        return turn;
      }
      const text =
        event.kind === 'agent.text.done' ? event.data.text : agent.text + event.data.delta;
      const updated = updateAgent(turn, agent.id, { text });
      return agent.role === 'orchestrator' && agent.parentId === null
        ? { ...updated, assistant: text, assistantFinal: event.kind === 'agent.text.done' }
        : updated;
    }
    case 'agent.done':
      return updateAgent(turn, source.instance_id, {
        status: event.data.status === 'failed' ? 'failed' : 'done',
        outcome: event.data.status,
      });
    case 'agent.failed':
      return updateAgent(turn, source.instance_id, { status: 'failed', outcome: event.data.code });
    case 'agent.tool.start':
    case 'agent.tool.request': {
      const tool: ChatToolActivity = {
        id: event.data.call_id,
        agentId: source.instance_id,
        name: event.data.tool_name,
        kind: event.data.kind,
        status: event.kind === 'agent.tool.request' ? 'waiting' : 'running',
      };
      const exists = turn.tools.some(
        (item) => item.id === tool.id && item.agentId === tool.agentId,
      );
      return {
        ...turn,
        tools: exists
          ? turn.tools.map((item) =>
              item.id === tool.id && item.agentId === tool.agentId ? tool : item,
            )
          : [...turn.tools, tool],
      };
    }
    case 'agent.tool.complete':
    case 'agent.tool.result':
      return {
        ...turn,
        tools: turn.tools.map((tool) =>
          tool.id === event.data.call_id && tool.agentId === source.instance_id
            ? { ...tool, status: event.data.is_error ? 'failed' : 'completed' }
            : tool,
        ),
      };
    default:
      return turn;
  }
}

export function applyQuarantinedTurnEvent(turn: ChatTurn, event: ChatEvent): ChatTurn {
  return applyTurnEvent(turn, event);
}

export function resolveProtectedTurn(
  state: ChatState,
  turnId: string,
  input: string,
  revision: number,
): ChatState {
  return {
    ...state,
    turns: state.turns.map((turn) =>
      turn.id === turnId && turn.privacy?.mode === 'protected' && turn.privacy.status === 'pending'
        ? {
            ...turn,
            input,
            privacy: { mode: 'protected', status: 'processed', revision },
          }
        : turn,
    ),
  };
}

export function markProtectedTurnUnconfirmed(state: ChatState, turnId: string): ChatState {
  return {
    ...state,
    turns: state.turns.map((turn) =>
      turn.id === turnId &&
      turn.privacy?.mode === 'protected' &&
      turn.privacy.status !== 'preflight_failed'
        ? {
            ...turn,
            input: '',
            assistant: '',
            assistantFinal: false,
            agents: [],
            tools: [],
            cronWakeups: [],
            failureCode:
              turn.status === 'failed' ? protectedUnconfirmedFailureCode : turn.failureCode,
            privacy: { ...turn.privacy, status: 'unconfirmed' },
          }
        : turn,
    ),
  };
}

export function reduceChatEvent(state: ChatState, event: ChatEvent): ChatState {
  return applyChatEvent(state, event, false);
}

export function reduceProtectedChatEvent(state: ChatState, event: ChatEvent): ChatState {
  return applyChatEvent(state, event, true);
}

function applyChatEvent(state: ChatState, event: ChatEvent, protectUserTurn: boolean): ChatState {
  if (event.chat_id !== state.chatId || event.kind === 'ping') {
    return state;
  }
  if (event.seq <= state.cursor) {
    const previous = state.recentEvents.find((item) => item.seq === event.seq);
    return (previous !== undefined || event.seq === 1) && previous?.id !== event.id
      ? { ...state, historyIncomplete: true, missingThrough: null }
      : state;
  }
  if (state.recentEvents.some((item) => item.id === event.id)) {
    return { ...state, historyIncomplete: true, missingThrough: null };
  }
  if (event.seq !== state.cursor + 1) {
    return {
      ...state,
      historyIncomplete: true,
      missingThrough:
        state.historyIncomplete && state.missingThrough === null
          ? null
          : Math.max(state.missingThrough ?? 0, event.seq),
    };
  }
  const next = {
    ...state,
    cursor: event.seq,
    historyIncomplete:
      state.historyIncomplete &&
      (state.missingThrough === null || event.seq < state.missingThrough),
    missingThrough:
      state.missingThrough !== null && event.seq >= state.missingThrough
        ? null
        : state.missingThrough,
    recentEvents: [...state.recentEvents, { id: event.id, seq: event.seq }].slice(
      -maximumRecentEvents,
    ),
    pendingCronWakeups: state.pendingCronWakeups.filter(
      (wakeup) => event.seq - wakeup.seq < maximumRecentEvents,
    ),
  };
  if (event.kind === 'unknown') {
    return next;
  }
  if (event.kind === 'billing.limit_reached' || event.kind === 'billing.credit_exhausted') {
    return next;
  }
  if (event.kind === 'chat.title.updated') {
    const latestTurn = state.turns[state.turns.length - 1];
    const suppressTitle =
      (latestTurn?.privacy?.mode === 'protected' && latestTurn.privacy.status !== 'processed') ||
      state.turns.some(
        (turn) =>
          isChatTurnActive(turn) &&
          turn.privacy?.mode === 'protected' &&
          turn.privacy.status !== 'processed',
      );
    return suppressTitle ? next : { ...next, title: event.data.title };
  }
  if (event.kind === 'chat.cron.wakeup') {
    const turnId = event.turn_id;
    if (turnId === null) {
      return next;
    }
    const occurrenceExists =
      state.pendingCronWakeups.some((wakeup) => wakeup.occurrenceId === event.data.occurrence_id) ||
      state.turns.some((turn) =>
        turn.cronWakeups.some((wakeup) => wakeup.occurrenceId === event.data.occurrence_id),
      );
    if (occurrenceExists) {
      return next;
    }
    const wakeup = {
      occurrenceId: event.data.occurrence_id,
      prompt: event.data.prompt,
      dispatchMode: event.data.dispatch_mode,
    };
    const turn = next.turns.find((item) => item.id === turnId);
    if (turn !== undefined) {
      if (turn.privacy?.mode === 'protected' && turn.privacy.status !== 'processed') {
        return next;
      }
      return {
        ...next,
        turns: next.turns.map((item) =>
          item === turn
            ? {
                ...item,
                cronWakeups: [...item.cronWakeups, wakeup].slice(-maximumRecentEvents),
              }
            : item,
        ),
      };
    }
    if (protectUserTurn) {
      return next;
    }
    return {
      ...next,
      pendingCronWakeups: [...next.pendingCronWakeups, { ...wakeup, turnId, seq: event.seq }].slice(
        -maximumRecentEvents,
      ),
    };
  }
  if (event.kind === 'turn.started') {
    if (state.turns.some((turn) => turn.id === event.turn_id)) {
      return next;
    }
    if (state.turns.some(isChatTurnActive)) {
      return { ...next, historyIncomplete: true, missingThrough: null };
    }
    const pendingCronWakeups = next.pendingCronWakeups.filter(
      (wakeup) => wakeup.turnId === event.data.turn_id,
    );
    const protectTurn = protectUserTurn;
    return {
      ...next,
      pendingCronWakeups: next.pendingCronWakeups.filter(
        (wakeup) => wakeup.turnId !== event.data.turn_id,
      ),
      turns: [
        ...state.turns,
        {
          id: event.data.turn_id,
          input: protectTurn ? '' : event.data.input,
          source: event.data.source ?? 'user',
          cronWakeups: protectTurn
            ? []
            : pendingCronWakeups.map(({ occurrenceId, prompt, dispatchMode }) => ({
                occurrenceId,
                prompt,
                dispatchMode,
              })),
          status: 'running',
          assistant: '',
          assistantFinal: false,
          agents: [],
          tools: [],
          usage: null,
          cost: null,
          failureCode: null,
          ...(protectTurn
            ? { privacy: { mode: 'protected', status: 'pending', revision: null } }
            : {}),
        },
      ],
    };
  }
  const turn = state.turns.find((item) => item.id === event.turn_id);
  if (turn === undefined) {
    return { ...next, historyIncomplete: true, missingThrough: null };
  }
  if (
    isChatTurnActive(turn) &&
    !(turn.privacy?.mode === 'protected' && turn.privacy.status !== 'processed') &&
    event.agent !== null &&
    event.kind !== 'agent.started' &&
    !turn.agents.some((agent) => agent.id === event.agent?.instance_id)
  ) {
    return { ...next, historyIncomplete: true, missingThrough: null };
  }
  return {
    ...next,
    turns: state.turns.map((item) => (item === turn ? applyTurnEvent(item, event) : item)),
  };
}
