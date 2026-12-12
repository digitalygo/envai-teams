import { act } from '@testing-library/react';
import { vi } from 'vitest';
import {
  type IssueTestChatCredentialArgs,
  type RevokeTestChatCredentialArgs,
  type TestChatCredentialMetadata,
  type TestChatCredentialProvider,
} from '@/lib/test-chat/credentials';
import { ChatTransportError } from '@/lib/test-chat/errors';
import { parseChatEvent, type ChatEvent } from '@/lib/test-chat/events';
import type { ChatCapabilities, TestChat } from '@/lib/test-chat/schemas';
import type { TestChatTransport } from '@/lib/test-chat/use-test-chat';

export const testChatScope = {
  projectId: 'prj_test',
  workspaceId: 'wsp_test',
  teamId: 'team_test',
  sessionIdentity: 'user_test',
};

export const testChatId = 'cht_00000000000000000000000001';
export const testTurnId = 'cmpl_00000000000000000000000001';
export const testSecondTurnId = 'cmpl_00000000000000000000000002';
export const testAgentId = 'ag_00000000000000000000000001';
export const testChatUsage = {
  input_tokens: 1,
  output_tokens: 2,
  cost_usd: null,
  duration_ms: 10,
};

export const testChatWireChat: TestChat = {
  id: testChatId,
  project_id: testChatScope.projectId,
  workspace_id: testChatScope.workspaceId,
  team_id: testChatScope.teamId,
  title: null,
  created_at: '2026-10-28T06:00:00Z',
  updated_at: '2026-10-28T06:00:00Z',
};

export const testChatWireCapabilities: ChatCapabilities = {
  protocol_version: 3,
  contract_version: 3,
  supported_contract_versions: [2, 3],
  legacy_v2_mode: 'historical_reads_replay_only',
  families: ['turn', 'agent', 'chat'],
  event_types: ['turn.started', 'turn.completed'],
  tool_kinds: ['server', 'client'],
  features: ['replay'],
};

export function deferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

export function chatEvent(
  seq: number,
  type: string,
  data: Record<string, unknown>,
  options: { turn?: string; chat?: string; id?: string } = {},
): ChatEvent {
  return parseChatEvent({
    v: 3,
    id: options.id ?? `evt_${String(seq).padStart(26, '0')}`,
    seq,
    ts: '2026-10-28T06:00:00Z',
    chat_id: options.chat ?? testChatId,
    turn_id: options.turn ?? testTurnId,
    agent: null,
    type,
    data,
  });
}

export function turnStarted(seq = 1, turn = testTurnId, input = 'Hello team'): ChatEvent {
  return chatEvent(seq, 'turn.started', { turn_id: turn, input }, { turn });
}

export function turnTerminal(seq: number, kind = 'turn.completed', turn = testTurnId): ChatEvent {
  return chatEvent(
    seq,
    kind,
    {
      turn_id: turn,
      usage: testChatUsage,
      cost: null,
      chat_usage: testChatUsage,
      chat_cost: null,
      finish_reason: 'stop',
      reason: 'user_request',
      code: 'provider_failure',
      message: 'Raw backend detail that must not become a controller error',
    },
    { turn },
  );
}

export function fakeChatTransport(options: { autoOpen?: boolean } = {}) {
  const autoOpen = options.autoOpen ?? true;
  const streams: {
    args: Parameters<TestChatTransport['stream']>[0];
    completion: ReturnType<typeof deferred<void>>;
  }[] = [];
  const transport = {
    capabilities: vi
      .fn<TestChatTransport['capabilities']>()
      .mockResolvedValue(testChatWireCapabilities),
    create: vi.fn<TestChatTransport['create']>().mockResolvedValue(testChatWireChat),
    send: vi
      .fn<TestChatTransport['send']>()
      .mockResolvedValue({ status: 'accepted', turn_id: testTurnId }),
    cancel: vi.fn<TestChatTransport['cancel']>().mockResolvedValue({ turn_id: testTurnId }),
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
  const emit = (value: ChatEvent, streamIndex = streams.length - 1) => {
    act(() => streams[streamIndex]!.args.onEvent(value));
  };
  return { transport, streams, emit };
}

export type FakeIssuedCredential = {
  keyId: string;
  token: string;
  projectId: string;
  resolve: (metadata?: Partial<TestChatCredentialMetadata>, deliverToken?: boolean) => void;
  reject: (error: unknown) => void;
};

export function fakeCredentialProvider(options: { manual?: boolean; revokeFails?: boolean } = {}) {
  const issued: FakeIssuedCredential[] = [];
  const issueCalls: IssueTestChatCredentialArgs[] = [];
  const revokeCalls: RevokeTestChatCredentialArgs[] = [];
  let counter = 0;
  const provider: TestChatCredentialProvider = {
    issue(args) {
      counter += 1;
      const suffix = String(counter).padStart(4, '0');
      const keyId = `key_fake_${suffix}`;
      const token = `secret-token-${suffix}`;
      const settlement = deferred<TestChatCredentialMetadata>();
      issueCalls.push({ projectId: args.projectId, onToken: args.onToken });
      const record: FakeIssuedCredential = {
        keyId,
        token,
        projectId: args.projectId,
        resolve(metadata = {}, deliverToken = true) {
          if (deliverToken) args.onToken(token);
          settlement.resolve({
            keyId,
            projectId: args.projectId,
            expiresAt: new Date(Date.now() + 3_600_000).toISOString(),
            ...metadata,
          });
        },
        reject(error) {
          settlement.reject(error);
        },
      };
      issued.push(record);
      if (options.manual === true) return settlement.promise;
      record.resolve();
      return settlement.promise;
    },
    revoke(args) {
      revokeCalls.push({ projectId: args.projectId, keyId: args.keyId });
      if (options.revokeFails === true) return Promise.reject(new Error('revoke failed'));
      return Promise.resolve();
    },
  };
  return { provider, issued, issueCalls, revokeCalls };
}
