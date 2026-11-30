'use client';

import { useEffect, useMemo, useSyncExternalStore } from 'react';
import { ApiError } from '@/lib/api/errors';
import { billingNoticeFromChatEvent, type ChatBillingNotice } from './billing';
import {
  apiKeyCredentialProvider,
  type TestChatCredentialMetadata,
  type TestChatCredentialProvider,
} from './credentials';
import { ChatTransportError, type ChatTransportErrorKind } from './errors';
import {
  hasKnownPlaceholders,
  isTurnRevealExpansionWithinLimit,
  pickUsedDictionaryEntries,
  type ChatEvent,
} from './events';
import {
  applyQuarantinedTurnEvent,
  createChatState,
  isChatTurnActive,
  markChatStopping,
  markProtectedTurnUnconfirmed,
  reduceChatEvent,
  reduceProtectedChatEvent,
  resolveProtectedTurn,
  type ChatState,
  type ChatTurn,
} from './reducer';
import type { ChatCapabilities, TestChat } from './schemas';
import { createTestChat } from './service';
import {
  cancelChatTurn,
  checkChatCapabilities,
  getChatDictionary,
  sendChatMessage,
  streamChatEvents,
} from './transport';

export type TestChatTransport = {
  capabilities: typeof checkChatCapabilities;
  create: typeof createTestChat;
  send: typeof sendChatMessage;
  cancel: typeof cancelChatTurn;
  stream: typeof streamChatEvents;
  dictionary?: typeof getChatDictionary;
};

export const defaultTestChatTransport: TestChatTransport = {
  capabilities: checkChatCapabilities,
  create: createTestChat,
  send: sendChatMessage,
  cancel: cancelChatTurn,
  stream: streamChatEvents,
  dictionary: getChatDictionary,
};

export function canRevealTurnOriginals(turn: ChatTurn): boolean {
  if (turn.privacy?.mode !== 'protected' || turn.privacy.status !== 'processed') {
    return false;
  }
  if (isChatTurnActive(turn)) {
    return false;
  }
  if (turn.status === 'completed' && turn.assistantFinal === true) {
    return hasKnownPlaceholders(turn.input) || hasKnownPlaceholders(turn.assistant);
  }
  return hasKnownPlaceholders(turn.input);
}

export type TestChatPhase =
  'idle' | 'connecting' | 'ready' | 'sending' | 'running' | 'stopping' | 'disconnected' | 'error';

export type TestChatError = {
  kind: ChatTransportErrorKind;
  outcomeUnknown: boolean;
  notice?: ChatBillingNotice | null;
};

type Transcript = ReturnType<typeof createChatState>;

const maximumBillingNotices = 8;
const maximumQuarantineEvents = 512;
const maximumQuarantineChars = 1_048_576;
const quarantineEventOverheadChars = 128;

type TestChatSnapshot = {
  phase: TestChatPhase;
  chat: TestChat | null;
  transcript: Transcript | null;
  error: TestChatError | null;
  hasCredential: boolean;
  canAnonymize: boolean;
  pendingMessage: string | null;
  pendingProtectedTurn: boolean;
  outcomeUnknown: boolean;
  billingNotices: ChatBillingNotice[];
  isActive: boolean;
  canSend: boolean;
  canStop: boolean;
  canReconnect: boolean;
  canReveal: boolean;
  revealEpoch: number;
};

export type UseTestChatOptions = {
  projectId: string | null;
  teamId: string | null;
  workspaceId: string | null;
  sessionIdentity: string | null;
  transport?: TestChatTransport;
  credentials?: TestChatCredentialProvider;
};

type OwnedTestChatCredential = {
  keyId: string;
  projectId: string;
};

type PendingProtectedTurn = {
  chatId: string;
  turnId: string;
  startedSeq: number;
  input: string | null;
  deltaVerified: boolean;
  revision: number | null;
  acked: boolean;
  quarantinedTurn: ChatTurn | null;
  quarantinedEvents: number;
  quarantinedChars: number;
  streamGeneration: number;
  isNewAppend: boolean;
};

function isQuarantinableEvent(event: ChatEvent): boolean {
  switch (event.kind) {
    case 'agent.started':
    case 'agent.text.delta':
    case 'agent.text.done':
    case 'agent.done':
    case 'agent.failed':
    case 'agent.tool.start':
    case 'agent.tool.request':
    case 'agent.tool.complete':
    case 'agent.tool.result':
    case 'turn.completed':
    case 'turn.cancelled':
    case 'turn.failed':
      return true;
    default:
      return false;
  }
}

function retainedTextLength(value: string | null | undefined): number {
  return value === null || value === undefined ? 0 : value.length;
}

function retainedTurnChars(turn: ChatTurn): number {
  let total = 256;
  total += retainedTextLength(turn.id);
  total += retainedTextLength(turn.input);
  total += retainedTextLength(turn.source);
  total += retainedTextLength(turn.assistant);
  total += retainedTextLength(turn.failureCode);
  total += retainedTextLength(turn.status);
  if (turn.usage !== null) total += 128;
  if (turn.cost !== null) total += 32;
  if (turn.privacy !== undefined) {
    total += retainedTextLength(turn.privacy.mode) + retainedTextLength(turn.privacy.status) + 32;
  }
  for (const wakeup of turn.cronWakeups) {
    total +=
      retainedTextLength(wakeup.occurrenceId) +
      retainedTextLength(wakeup.prompt) +
      retainedTextLength(wakeup.dispatchMode) +
      64;
  }
  for (const agent of turn.agents) {
    total +=
      retainedTextLength(agent.id) +
      retainedTextLength(agent.name) +
      retainedTextLength(agent.role) +
      retainedTextLength(agent.parentId) +
      retainedTextLength(agent.model) +
      retainedTextLength(agent.text) +
      retainedTextLength(agent.status) +
      retainedTextLength(agent.outcome) +
      64;
  }
  for (const tool of turn.tools) {
    total +=
      retainedTextLength(tool.id) +
      retainedTextLength(tool.agentId) +
      retainedTextLength(tool.name) +
      retainedTextLength(tool.kind) +
      retainedTextLength(tool.status) +
      64;
  }
  return total;
}

function retainedPendingChars(pending: PendingProtectedTurn): number {
  if (pending.quarantinedTurn !== null) {
    return (
      retainedTurnChars(pending.quarantinedTurn) +
      pending.quarantinedEvents * quarantineEventOverheadChars
    );
  }
  return retainedTextLength(pending.input) + 256;
}

function newPendingProtected(
  chatId: string,
  turnId: string,
  startedSeq: number,
  input: string | null,
  acked: boolean,
  streamGeneration: number,
  isNewAppend: boolean,
): PendingProtectedTurn {
  const pending: PendingProtectedTurn = {
    chatId,
    turnId,
    startedSeq,
    input,
    deltaVerified: false,
    revision: null,
    acked,
    quarantinedTurn: null,
    quarantinedEvents: 0,
    quarantinedChars: 0,
    streamGeneration,
    isNewAppend,
  };
  pending.quarantinedChars = retainedPendingChars(pending);
  return pending;
}

function emptySnapshot(): TestChatSnapshot {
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
  };
}

function safeError(error: unknown, mutation = false): TestChatError {
  if (error instanceof ChatTransportError) {
    return { kind: error.kind, outcomeUnknown: error.outcomeUnknown, notice: error.notice };
  }
  if (error instanceof ApiError) {
    const kind =
      error.kind === 'csrf' || error.kind === 'emailNotVerified' ? 'forbidden' : error.kind;
    return { kind, outcomeUnknown: mutation && (kind === 'network' || kind === 'server') };
  }
  return { kind: 'network', outcomeUnknown: mutation };
}

function supportsPiiAnonymization(capabilities: ChatCapabilities): boolean {
  return (
    capabilities.features.includes('pii_anonymization') &&
    capabilities.event_types.includes('turn.dictionary.delta')
  );
}

class TestChatController {
  private snapshot = emptySnapshot();
  private listeners = new Set<() => void>();
  private credential: string | null = null;
  private credentialExpiresAtMs: number | null = null;
  private credentialExpired = false;
  private credentialExpiryTimer: ReturnType<typeof setTimeout> | null = null;
  private ownedCredential: OwnedTestChatCredential | null = null;
  private issuanceInFlight = false;
  private piiAnonymizationSupported = false;
  private revealEpoch = 0;
  private generation = 0;
  private streamGeneration = 0;
  private scopeRequest = new AbortController();
  private streamRequest: AbortController | null = null;
  private dictionaryRequests = new Set<AbortController>();
  private settleConnection: ((ready: boolean) => void) | null = null;
  private streamOpen = false;
  private submitting = false;
  private cancelling = false;
  private stopRequested = false;
  private acceptedTurnId: string | null = null;
  private acceptedProtectedTurnId: string | null = null;
  private disconnectedProtectedTurnId: string | null = null;
  private submittedCursor: number | null = null;
  private observedSubmittedTurnId: string | null = null;
  private submissionTerminal = false;
  private submittedMessage: string | null = null;
  private submittedProtected = false;
  private submittedStreamGeneration = 0;
  private protectedAckFailed = false;
  private preAckCancelled = false;
  private pendingProtected: PendingProtectedTurn | null = null;
  private submissionConflict = false;
  private observedTerminalSinceSubmission = false;
  private disposed = false;
  private billingNotices: ChatBillingNotice[] = [];

  constructor(
    private readonly scope: Omit<UseTestChatOptions, 'transport' | 'credentials'>,
    private readonly transport: TestChatTransport,
    private readonly credentials: TestChatCredentialProvider,
  ) {}

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  getSnapshot = (): TestChatSnapshot => this.snapshot;

  private update(patch: Partial<TestChatSnapshot>): void {
    this.snapshot = { ...this.snapshot, ...patch };
    const running = this.snapshot.transcript?.turns.some(
      (turn) => turn.status === 'running' || turn.status === 'stopping',
    );
    const isActive = Boolean(
      running ||
      this.submitting ||
      this.cancelling ||
      this.acceptedTurnId ||
      this.snapshot.outcomeUnknown,
    );
    const credentialValid = this.credential !== null && !this.isCredentialExpired();
    this.snapshot = {
      ...this.snapshot,
      hasCredential: credentialValid,
      isActive,
      canSend:
        this.streamOpen &&
        credentialValid &&
        !isActive &&
        this.snapshot.phase === 'ready' &&
        !this.snapshot.transcript?.historyIncomplete,
      canReconnect:
        credentialValid &&
        this.snapshot.chat !== null &&
        ((!this.streamOpen && this.snapshot.phase !== 'connecting') ||
          (this.streamOpen &&
            Boolean(this.snapshot.transcript?.historyIncomplete || this.snapshot.outcomeUnknown))),
      canStop:
        credentialValid &&
        this.snapshot.chat !== null &&
        isActive &&
        (!this.submitting || (this.pendingProtected !== null && !this.pendingProtected.acked)) &&
        !this.cancelling &&
        !this.stopRequested,
      canReveal:
        this.streamOpen &&
        credentialValid &&
        this.snapshot.chat !== null &&
        this.piiAnonymizationSupported,
    };
    this.listeners.forEach((listener) => listener());
  }

  private current(generation: number): boolean {
    return !this.disposed && generation === this.generation;
  }

  private addBillingNotice(notice: ChatBillingNotice | null | undefined): void {
    if (!notice || notice.id === '') return;
    if (this.billingNotices.some((item) => item.id === notice.id)) return;
    this.billingNotices = [...this.billingNotices, notice].slice(-maximumBillingNotices);
    this.update({ billingNotices: this.billingNotices });
  }

  private activityPhase(): TestChatPhase {
    if (!this.streamOpen) return 'disconnected';
    if (this.snapshot.transcript?.historyIncomplete) return 'connecting';
    if (this.submitting) return 'sending';
    if (this.stopRequested) return 'stopping';
    if (
      this.acceptedTurnId ||
      this.snapshot.outcomeUnknown ||
      this.snapshot.transcript?.turns.some(
        (turn) => turn.status === 'running' || turn.status === 'stopping',
      )
    ) {
      return 'running';
    }
    return 'ready';
  }

  private abortDictionaryRequests(): void {
    for (const controller of this.dictionaryRequests) {
      controller.abort();
    }
    this.dictionaryRequests.clear();
  }

  private clearCredentialExpiryTimer(): void {
    if (this.credentialExpiryTimer !== null) {
      clearTimeout(this.credentialExpiryTimer);
      this.credentialExpiryTimer = null;
    }
  }

  private isCredentialExpired(): boolean {
    return (
      this.credentialExpired ||
      (this.credentialExpiresAtMs !== null && Date.now() >= this.credentialExpiresAtMs)
    );
  }

  private scheduleCredentialExpiry(generation: number): void {
    this.clearCredentialExpiryTimer();
    if (this.credentialExpiresAtMs === null) return;
    const remainingMs = this.credentialExpiresAtMs - Date.now();
    if (remainingMs <= 0) {
      this.expireCredential();
      return;
    }
    const delayMs = Math.min(remainingMs, 2_147_483_647);
    this.credentialExpiryTimer = setTimeout(() => {
      this.credentialExpiryTimer = null;
      if (!this.current(generation) || this.credential === null) return;
      if (this.isCredentialExpired()) {
        this.expireCredential();
      } else {
        this.scheduleCredentialExpiry(generation);
      }
    }, delayMs);
  }

  private expireCredential(): void {
    if (this.disposed || this.credential === null) return;
    this.credentialExpired = true;
    const error: TestChatError = {
      kind: 'unauthenticated',
      outcomeUnknown: this.snapshot.outcomeUnknown || this.submitting,
    };
    const chatCreated = this.snapshot.chat !== null;
    this.revokeCredential(error);
    this.update({
      phase: chatCreated ? 'disconnected' : 'error',
      error,
      canAnonymize: false,
    });
  }

  private reset(): void {
    this.generation += 1;
    this.streamGeneration += 1;
    this.credential = null;
    this.credentialExpiresAtMs = null;
    this.credentialExpired = false;
    this.clearCredentialExpiryTimer();
    this.revealEpoch = 0;
    this.billingNotices = [];
    this.abortDictionaryRequests();
    this.scopeRequest.abort();
    this.streamRequest?.abort();
    this.scopeRequest = new AbortController();
    this.streamRequest = null;
    this.settleConnection?.(false);
    this.settleConnection = null;
    this.streamOpen = false;
    this.submitting = false;
    this.cancelling = false;
    this.stopRequested = false;
    this.acceptedTurnId = null;
    this.acceptedProtectedTurnId = null;
    this.disconnectedProtectedTurnId = null;
    this.submittedCursor = null;
    this.observedSubmittedTurnId = null;
    this.submissionTerminal = false;
    this.submittedMessage = null;
    this.submittedProtected = false;
    this.submittedStreamGeneration = 0;
    this.protectedAckFailed = false;
    this.preAckCancelled = false;
    this.piiAnonymizationSupported = false;
    this.pendingProtected = null;
    this.submissionConflict = false;
    this.observedTerminalSinceSubmission = false;
  }

  close = (): void => {
    const revoke = !this.hasActiveServerWork();
    this.reset();
    this.releaseOwnedCredential({ revoke });
    this.update(emptySnapshot());
  };

  activate = (): void => {
    this.disposed = false;
  };

  dispose = (): void => {
    this.disposed = true;
    const revoke = !this.hasActiveServerWork();
    this.reset();
    this.releaseOwnedCredential({ revoke });
    this.snapshot = emptySnapshot();
    this.listeners.clear();
  };

  private hasActiveServerWork(): boolean {
    return (
      this.submitting ||
      this.cancelling ||
      this.stopRequested ||
      this.acceptedTurnId !== null ||
      this.snapshot.outcomeUnknown ||
      Boolean(
        this.snapshot.transcript?.turns.some(
          (turn) => turn.status === 'running' || turn.status === 'stopping',
        ),
      )
    );
  }

  private revokeIssuedCredential(owned: OwnedTestChatCredential): void {
    if (owned.keyId === '') return;
    const attempt = () =>
      this.credentials.revoke({ projectId: owned.projectId, keyId: owned.keyId });
    void Promise.resolve()
      .then(attempt)
      .catch(() => undefined);
  }

  private releaseOwnedCredential(options: { revoke: boolean }): void {
    const owned = this.ownedCredential;
    if (owned === null) return;
    this.ownedCredential = null;
    if (options.revoke) this.revokeIssuedCredential(owned);
  }

  private revokeCredential(error: TestChatError): void {
    if (error.kind !== 'unauthenticated' && error.kind !== 'forbidden') return;
    const revoke = !this.hasActiveServerWork();
    this.credential = null;
    this.credentialExpiresAtMs = null;
    this.clearCredentialExpiryTimer();
    this.piiAnonymizationSupported = false;
    this.releaseOwnedCredential({ revoke });
    this.generation += 1;
    this.abortDictionaryRequests();
    this.scopeRequest.abort();
    this.scopeRequest = new AbortController();
    this.dropPendingProtected();
    this.snapshot = {
      ...this.snapshot,
      outcomeUnknown: this.snapshot.outcomeUnknown || this.submitting,
      pendingMessage: null,
      pendingProtectedTurn: false,
    };
    this.submitting = false;
    this.cancelling = false;
    this.streamOpen = false;
    this.streamGeneration += 1;
    this.streamRequest?.abort();
    this.settleConnection?.(false);
    this.settleConnection = null;
  }

  start = (apiKey?: string): Promise<boolean> => {
    if (apiKey !== undefined) return this.startWithCredential(apiKey);
    return this.startWithIssuedCredential();
  };

  private canStart(): boolean {
    return (
      !this.disposed &&
      !this.issuanceInFlight &&
      this.snapshot.phase !== 'connecting' &&
      this.snapshot.chat === null &&
      Boolean(this.scope.projectId) &&
      Boolean(this.scope.teamId) &&
      Boolean(this.scope.workspaceId) &&
      Boolean(this.scope.sessionIdentity)
    );
  }

  private startWithCredential(apiKey: string): Promise<boolean> {
    if (!this.canStart() || apiKey.trim() === '') return Promise.resolve(false);
    this.releaseOwnedCredential({ revoke: true });
    this.reset();
    this.credential = apiKey.trim();
    this.update({ ...emptySnapshot(), phase: 'connecting' });
    return this.initialize(this.generation);
  }

  private startWithIssuedCredential(): Promise<boolean> {
    if (!this.canStart()) return Promise.resolve(false);
    this.releaseOwnedCredential({ revoke: true });
    this.reset();
    const generation = this.generation;
    const projectId = this.scope.projectId!;
    this.issuanceInFlight = true;
    this.update({ ...emptySnapshot(), phase: 'connecting' });
    return this.issueAndInitialize(generation, projectId);
  }

  private async issueAndInitialize(generation: number, projectId: string): Promise<boolean> {
    const received: { token: string | null } = { token: null };
    let metadata: TestChatCredentialMetadata;
    try {
      metadata = await this.credentials.issue({
        projectId,
        onToken: (token) => {
          received.token = token;
        },
      });
    } catch (error) {
      this.issuanceInFlight = false;
      if (!this.current(generation)) return false;
      this.update({ phase: 'error', error: safeError(error) });
      return false;
    }
    this.issuanceInFlight = false;
    const stale = !this.current(generation);
    const token = received.token;
    if (
      token === null ||
      token.trim() === '' ||
      metadata.keyId === '' ||
      metadata.projectId !== projectId ||
      stale
    ) {
      this.revokeIssuedCredential({ keyId: metadata.keyId, projectId });
      if (!stale) {
        this.update({ phase: 'error', error: { kind: 'server', outcomeUnknown: false } });
      }
      return false;
    }
    let expiresAtMs: number | null = null;
    if (metadata.expiresAt !== null) {
      expiresAtMs = Date.parse(metadata.expiresAt);
      if (!Number.isFinite(expiresAtMs) || expiresAtMs <= Date.now()) {
        this.revokeIssuedCredential({ keyId: metadata.keyId, projectId });
        if (!stale) {
          this.update({
            phase: 'error',
            error: {
              kind: Number.isFinite(expiresAtMs) ? 'unauthenticated' : 'server',
              outcomeUnknown: false,
            },
          });
        }
        return false;
      }
    }
    this.credential = token;
    this.credentialExpiresAtMs = expiresAtMs;
    this.ownedCredential = { keyId: metadata.keyId, projectId };
    this.scheduleCredentialExpiry(generation);
    return this.initialize(generation);
  }

  private async initialize(generation: number): Promise<boolean> {
    if (this.isCredentialExpired()) {
      this.expireCredential();
      return false;
    }
    let creating = false;
    try {
      const capabilities = await this.transport.capabilities({
        apiKey: this.credential!,
        projectId: this.scope.projectId!,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      if (this.isCredentialExpired()) {
        this.expireCredential();
        return false;
      }
      this.piiAnonymizationSupported = supportsPiiAnonymization(capabilities);
      creating = true;
      const chat = await this.transport.create({
        projectId: this.scope.projectId!,
        workspaceId: this.scope.workspaceId!,
        teamId: this.scope.teamId!,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      if (this.isCredentialExpired()) {
        this.expireCredential();
        return false;
      }
      this.update({
        chat,
        transcript: createChatState(chat.id),
        canAnonymize: this.piiAnonymizationSupported,
      });
      return this.connect(generation);
    } catch (error) {
      if (!this.current(generation)) return false;
      this.credential = null;
      this.credentialExpiresAtMs = null;
      this.clearCredentialExpiryTimer();
      this.piiAnonymizationSupported = false;
      this.releaseOwnedCredential({ revoke: true });
      this.update({
        phase: 'error',
        error: safeError(error, creating),
        canAnonymize: false,
      });
      return false;
    }
  }

  private clearPendingProtected(): void {
    this.pendingProtected = null;
  }

  private isPendingFresh(pending: PendingProtectedTurn): boolean {
    return (
      pending.streamGeneration === this.streamGeneration &&
      this.streamOpen &&
      !this.isCredentialExpired() &&
      !this.preAckCancelled &&
      !this.cancelling &&
      !this.stopRequested
    );
  }

  private canRetainCandidateInput(input: string): boolean {
    return (
      input.trim() !== '' &&
      this.submittedStreamGeneration === this.streamGeneration &&
      this.streamOpen &&
      !this.isCredentialExpired() &&
      !this.preAckCancelled &&
      !this.cancelling &&
      !this.stopRequested
    );
  }

  private dropPendingProtected(): void {
    const pending = this.pendingProtected;
    if (pending === null) return;
    this.pendingProtected = null;
    const transcript = this.snapshot.transcript;
    if (transcript !== null && transcript.chatId === pending.chatId) {
      this.snapshot = {
        ...this.snapshot,
        transcript: markProtectedTurnUnconfirmed(transcript, pending.turnId),
      };
    }
  }

  private makePendingProtected(
    chatId: string,
    turnId: string,
    startedSeq: number,
    input: string | null,
    acked: boolean,
    isNewAppend: boolean,
  ): PendingProtectedTurn {
    return newPendingProtected(
      chatId,
      turnId,
      startedSeq,
      input,
      acked,
      this.submittedStreamGeneration,
      isNewAppend,
    );
  }

  private createQuarantinedTurn(
    transcript: ChatState,
    pending: PendingProtectedTurn,
  ): ChatTurn | null {
    const turn = transcript.turns.find((item) => item.id === pending.turnId);
    if (
      turn === undefined ||
      pending.input === null ||
      pending.revision === null ||
      transcript.chatId !== pending.chatId
    ) {
      return null;
    }
    return {
      ...turn,
      input: pending.input,
      status: 'running',
      assistant: '',
      assistantFinal: false,
      agents: [],
      tools: [],
      usage: null,
      cost: null,
      failureCode: null,
      privacy: { mode: 'protected', status: 'processed', revision: pending.revision },
    };
  }

  private quarantineProtectedEvent(
    transcript: ChatState,
    pending: PendingProtectedTurn,
    event: ChatEvent,
  ): ChatState {
    if (
      event.chat_id !== pending.chatId ||
      event.turn_id !== pending.turnId ||
      !isQuarantinableEvent(event) ||
      (event.kind === 'turn.failed' && event.data.code === 'pii_preflight_failed')
    ) {
      return transcript;
    }
    if (pending.quarantinedTurn === null) {
      return transcript;
    }
    if (!this.isPendingFresh(pending)) {
      this.clearPendingProtected();
      return markProtectedTurnUnconfirmed(transcript, pending.turnId);
    }
    if (pending.quarantinedEvents + 1 > maximumQuarantineEvents) {
      this.clearPendingProtected();
      return markProtectedTurnUnconfirmed(transcript, pending.turnId);
    }
    pending.quarantinedEvents += 1;
    pending.quarantinedTurn = applyQuarantinedTurnEvent(pending.quarantinedTurn, event);
    pending.quarantinedChars = retainedPendingChars(pending);
    if (pending.quarantinedChars > maximumQuarantineChars) {
      this.clearPendingProtected();
      return markProtectedTurnUnconfirmed(transcript, pending.turnId);
    }
    return transcript;
  }

  private promotePendingProtected(transcript: ChatState): ChatState {
    const pending = this.pendingProtected;
    if (pending === null || !pending.acked || !pending.deltaVerified) {
      return transcript;
    }
    if (
      pending.input === null ||
      pending.input.trim() === '' ||
      pending.revision === null ||
      pending.revision <= 0
    ) {
      this.clearPendingProtected();
      return transcript;
    }
    this.pendingProtected = null;
    if (transcript.chatId !== pending.chatId || !this.isPendingFresh(pending)) {
      return markProtectedTurnUnconfirmed(transcript, pending.turnId);
    }
    if (!pending.isNewAppend) {
      return markProtectedTurnUnconfirmed(transcript, pending.turnId);
    }
    if (
      this.submittedCursor !== null &&
      pending.startedSeq >= 0 &&
      pending.startedSeq <= this.submittedCursor
    ) {
      return markProtectedTurnUnconfirmed(transcript, pending.turnId);
    }
    const quarantined = pending.quarantinedTurn;
    if (quarantined === null || quarantined.id !== pending.turnId) {
      return resolveProtectedTurn(transcript, pending.turnId, pending.input, pending.revision);
    }
    const publicTurn = transcript.turns.find((item) => item.id === pending.turnId);
    if (publicTurn === undefined) {
      return transcript;
    }
    if (publicTurn.privacy?.mode !== 'protected' || publicTurn.privacy.status !== 'pending') {
      return transcript;
    }
    const revision = Math.max(pending.revision, publicTurn.privacy?.revision ?? pending.revision);
    return {
      ...transcript,
      turns: transcript.turns.map((item) =>
        item.id === pending.turnId
          ? {
              ...quarantined,
              input: pending.input!,
              privacy: { mode: 'protected' as const, status: 'processed' as const, revision },
            }
          : item,
      ),
    };
  }

  private receive(event: ChatEvent): void {
    if (!this.snapshot.transcript) return;
    if (event.kind === 'billing.limit_reached' || event.kind === 'billing.credit_exhausted') {
      this.addBillingNotice(billingNoticeFromChatEvent(event));
    }
    const previous = this.snapshot.transcript;
    const eventTurnId = event.kind === 'turn.started' ? event.data.turn_id : event.turn_id;
    const ackMatches =
      eventTurnId !== null &&
      this.acceptedProtectedTurnId !== null &&
      this.acceptedProtectedTurnId === eventTurnId;
    const disconnectedMatches =
      eventTurnId !== null &&
      this.disconnectedProtectedTurnId !== null &&
      this.disconnectedProtectedTurnId === eventTurnId;
    const protectTurn =
      this.submittedProtected &&
      this.submittedCursor !== null &&
      event.seq > this.submittedCursor &&
      (event.kind === 'turn.started' || event.kind === 'chat.cron.wakeup') &&
      (ackMatches ||
        disconnectedMatches ||
        (this.acceptedProtectedTurnId === null &&
          (this.submitting || this.snapshot.outcomeUnknown)));
    let transcript = protectTurn
      ? reduceProtectedChatEvent(previous, event)
      : reduceChatEvent(previous, event);
    if (transcript === previous) return;
    const newGap = transcript.cursor === previous.cursor && event.seq > previous.cursor + 1;
    if (transcript.historyIncomplete && (newGap || transcript.missingThrough === null)) {
      const gapPending = this.pendingProtected;
      if (gapPending !== null && transcript.chatId === gapPending.chatId) {
        transcript = markProtectedTurnUnconfirmed(transcript, gapPending.turnId);
      }
      this.clearPendingProtected();
      this.snapshot = { ...this.snapshot, transcript };
      this.streamOpen = false;
      this.streamGeneration += 1;
      this.streamRequest?.abort();
      this.settleConnection?.(false);
      this.settleConnection = null;
      this.update({ phase: 'disconnected', error: { kind: 'protocol', outcomeUnknown: false } });
      return;
    }
    if (protectTurn && event.kind === 'turn.started') {
      const alreadyExists = previous.turns.some((item) => item.id === event.data.turn_id);
      const isNewAppend =
        !alreadyExists && transcript.turns.some((item) => item.id === event.data.turn_id);
      const publicTurn = transcript.turns.find((item) => item.id === event.data.turn_id);
      const publicStillPending =
        publicTurn?.privacy?.mode === 'protected' && publicTurn.privacy.status === 'pending';
      if (isNewAppend && !publicStillPending) {
        transcript = {
          ...transcript,
          turns: transcript.turns.map((item) =>
            item.id === event.data.turn_id
              ? {
                  ...item,
                  input: '',
                  privacy: {
                    mode: 'protected' as const,
                    status: 'pending' as const,
                    revision: null,
                  },
                }
              : item,
          ),
        };
        transcript = markProtectedTurnUnconfirmed(transcript, event.data.turn_id);
      } else if (isNewAppend && this.acceptedProtectedTurnId === event.data.turn_id) {
        const candidate = this.makePendingProtected(
          previous.chatId,
          event.data.turn_id,
          event.seq,
          this.canRetainCandidateInput(event.data.input) ? event.data.input : null,
          true,
          isNewAppend,
        );
        if (candidate.quarantinedChars > maximumQuarantineChars) {
          transcript = markProtectedTurnUnconfirmed(transcript, event.data.turn_id);
        } else {
          this.pendingProtected = candidate;
          this.observedSubmittedTurnId = event.turn_id;
          this.snapshot = { ...this.snapshot, pendingMessage: null, pendingProtectedTurn: false };
        }
      } else if (isNewAppend && this.submitting && this.acceptedProtectedTurnId === null) {
        const candidate = this.makePendingProtected(
          previous.chatId,
          event.data.turn_id,
          event.seq,
          this.canRetainCandidateInput(event.data.input) ? event.data.input : null,
          false,
          isNewAppend,
        );
        if (candidate.quarantinedChars > maximumQuarantineChars) {
          transcript = markProtectedTurnUnconfirmed(transcript, event.data.turn_id);
        } else {
          this.pendingProtected = candidate;
          this.snapshot = { ...this.snapshot, pendingMessage: null, pendingProtectedTurn: false };
        }
      } else if (isNewAppend) {
        transcript = markProtectedTurnUnconfirmed(transcript, event.data.turn_id);
      }
    } else if (
      !this.submittedProtected &&
      this.submittedCursor !== null &&
      event.seq > this.submittedCursor &&
      event.kind === 'turn.started' &&
      event.data.input === this.submittedMessage &&
      (this.acceptedTurnId === null || this.acceptedTurnId === event.turn_id)
    ) {
      this.observedSubmittedTurnId = event.turn_id;
      this.snapshot = { ...this.snapshot, pendingMessage: null };
    } else if (
      this.pendingProtected !== null &&
      this.pendingProtected.startedSeq >= 0 &&
      event.seq > this.pendingProtected.startedSeq
    ) {
      const pending = this.pendingProtected;
      if (event.seq === pending.startedSeq + 1) {
        if (event.kind === 'turn.dictionary.delta' && event.turn_id === pending.turnId) {
          if (event.data.dictionary_revision > 0) {
            if (!this.isPendingFresh(pending)) {
              transcript = markProtectedTurnUnconfirmed(transcript, pending.turnId);
              this.clearPendingProtected();
            } else if (pending.input === null || pending.input.trim() === '') {
              this.clearPendingProtected();
            } else {
              pending.deltaVerified = true;
              pending.revision = event.data.dictionary_revision;
              if (!pending.acked) {
                pending.quarantinedTurn = this.createQuarantinedTurn(transcript, pending);
                pending.quarantinedEvents = 0;
                pending.quarantinedChars = retainedPendingChars(pending);
                if (pending.quarantinedChars > maximumQuarantineChars) {
                  this.clearPendingProtected();
                  transcript = markProtectedTurnUnconfirmed(transcript, pending.turnId);
                } else {
                  transcript = this.promotePendingProtected(transcript);
                }
              } else {
                transcript = this.promotePendingProtected(transcript);
              }
            }
          } else {
            this.clearPendingProtected();
          }
        } else {
          if (!(
            event.kind === 'turn.failed' &&
            event.data.code === 'pii_preflight_failed' &&
            event.turn_id === pending.turnId
          )) {
            transcript = markProtectedTurnUnconfirmed(transcript, pending.turnId);
          }
          this.clearPendingProtected();
        }
      } else if (!pending.deltaVerified) {
        if (!(
          event.kind === 'turn.failed' &&
          event.data.code === 'pii_preflight_failed' &&
          event.turn_id === pending.turnId
        )) {
          transcript = markProtectedTurnUnconfirmed(transcript, pending.turnId);
        }
        this.clearPendingProtected();
      } else if (!pending.acked) {
        transcript = this.quarantineProtectedEvent(transcript, pending, event);
      }
    }
    if (
      event.turn_id !== null &&
      event.kind === 'turn.failed' &&
      event.data.code === 'pii_preflight_failed'
    ) {
      if (this.pendingProtected?.turnId === event.turn_id) {
        this.clearPendingProtected();
      }
    } else if (
      event.turn_id !== null &&
      (event.kind === 'turn.completed' ||
        event.kind === 'turn.cancelled' ||
        event.kind === 'turn.failed')
    ) {
      const turn = transcript.turns.find((item) => item.id === event.turn_id);
      const isPreAckCancelled =
        event.kind === 'turn.cancelled' &&
        this.pendingProtected?.turnId === event.turn_id &&
        this.pendingProtected?.acked === false;
      if (isPreAckCancelled) {
        this.preAckCancelled = true;
      }
      if (
        isPreAckCancelled ||
        (turn?.privacy?.mode === 'protected' &&
          turn.privacy.status === 'pending' &&
          (!this.submitting || this.protectedAckFailed))
      ) {
        if (this.pendingProtected?.turnId === event.turn_id) {
          this.clearPendingProtected();
        }
        transcript = markProtectedTurnUnconfirmed(transcript, event.turn_id);
      } else if (
        this.pendingProtected?.turnId === event.turn_id &&
        !(this.submitting && this.pendingProtected.deltaVerified)
      ) {
        this.clearPendingProtected();
      }
    }
    this.snapshot = { ...this.snapshot, transcript };
    if (
      event.turn_id === this.observedSubmittedTurnId &&
      (event.kind === 'turn.completed' ||
        event.kind === 'turn.cancelled' ||
        event.kind === 'turn.failed')
    ) {
      this.submissionTerminal = true;
    }
    if (
      this.submittedCursor !== null &&
      event.seq > this.submittedCursor &&
      (event.kind === 'turn.completed' ||
        event.kind === 'turn.cancelled' ||
        event.kind === 'turn.failed')
    ) {
      this.observedTerminalSinceSubmission = true;
    }
    const terminal = transcript.turns.find(
      (turn) =>
        turn.id === this.acceptedTurnId && turn.status !== 'running' && turn.status !== 'stopping',
    );
    const reconciled =
      this.snapshot.outcomeUnknown &&
      this.submittedCursor !== null &&
      event.seq > this.submittedCursor &&
      (this.submittedProtected
        ? this.acceptedProtectedTurnId !== null && event.turn_id === this.acceptedProtectedTurnId
        : this.submissionConflict || event.turn_id === this.observedSubmittedTurnId) &&
      (event.type === 'turn.completed' ||
        event.type === 'turn.cancelled' ||
        event.type === 'turn.failed');
    if (
      this.acceptedProtectedTurnId !== null &&
      transcript.turns.some(
        (turn) => turn.id === this.acceptedProtectedTurnId && !isChatTurnActive(turn),
      )
    ) {
      this.acceptedProtectedTurnId = null;
    }
    if (
      this.disconnectedProtectedTurnId !== null &&
      transcript.turns.some(
        (turn) => turn.id === this.disconnectedProtectedTurnId && !isChatTurnActive(turn),
      )
    ) {
      this.disconnectedProtectedTurnId = null;
    }
    if (terminal || reconciled) {
      this.acceptedTurnId = null;
      this.stopRequested = false;
      this.snapshot = {
        ...this.snapshot,
        error: this.snapshot.outcomeUnknown ? null : this.snapshot.error,
        outcomeUnknown: false,
        pendingMessage: null,
      };
    }
    this.update({ phase: this.activityPhase() });
  }

  private connect(generation: number): Promise<boolean> {
    const chat = this.snapshot.chat;
    if (!chat || !this.credential || !this.current(generation)) return Promise.resolve(false);
    this.streamGeneration += 1;
    const streamGeneration = this.streamGeneration;
    this.streamRequest?.abort();
    this.streamRequest = new AbortController();
    this.streamOpen = false;
    const isCurrent = () => this.current(generation) && streamGeneration === this.streamGeneration;
    const opened = new Promise<boolean>((resolve) => {
      this.settleConnection = resolve;
    });
    const finish = (error: TestChatError): void => {
      if (!isCurrent()) return;
      this.streamOpen = false;
      this.abortDictionaryRequests();
      this.settleConnection?.(false);
      this.settleConnection = null;
      this.dropPendingProtected();
      this.revokeCredential(error);
      this.update({ phase: 'disconnected', error });
    };
    void this.transport
      .stream({
        apiKey: this.credential,
        projectId: this.scope.projectId!,
        chatId: chat.id,
        after: this.snapshot.transcript?.cursor ?? 0,
        signal: this.streamRequest.signal,
        onOpen: () => {
          if (!isCurrent()) return;
          this.streamOpen = true;
          this.update({
            phase: this.activityPhase(),
            error: this.snapshot.outcomeUnknown ? this.snapshot.error : null,
          });
          this.settleConnection?.(true);
          this.settleConnection = null;
        },
        onEvent: (event) => {
          if (isCurrent()) this.receive(event);
        },
      })
      .then(
        () => finish({ kind: 'network', outcomeUnknown: false }),
        (error: unknown) => finish(safeError(error)),
      );
    return opened;
  }

  send = async (message: string, options?: { anonymize?: boolean }): Promise<boolean> => {
    if (this.isCredentialExpired()) {
      this.expireCredential();
      return false;
    }
    const anonymize = options?.anonymize === true;
    if (
      !this.snapshot.canSend ||
      !message.trim() ||
      !this.credential ||
      !this.snapshot.chat ||
      (anonymize && !this.piiAnonymizationSupported)
    ) {
      return false;
    }
    const generation = this.generation;
    const submitStreamGeneration = this.streamGeneration;
    this.submitting = true;
    this.acceptedProtectedTurnId = null;
    this.disconnectedProtectedTurnId = null;
    this.submittedCursor = this.snapshot.transcript?.cursor ?? 0;
    this.observedSubmittedTurnId = null;
    this.submissionTerminal = false;
    this.submittedMessage = anonymize ? null : message;
    this.submittedProtected = anonymize;
    this.submittedStreamGeneration = anonymize ? submitStreamGeneration : 0;
    this.protectedAckFailed = false;
    this.preAckCancelled = false;
    this.submissionConflict = false;
    this.observedTerminalSinceSubmission = false;
    this.update({
      phase: 'sending',
      pendingMessage: anonymize ? null : message,
      pendingProtectedTurn: anonymize,
      error: null,
    });
    try {
      const accepted = await this.transport.send({
        apiKey: this.credential,
        projectId: this.scope.projectId!,
        chatId: this.snapshot.chat.id,
        message,
        ...(anonymize ? { anonymize: true } : {}),
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      this.submitting = false;
      if (
        anonymize &&
        (this.preAckCancelled ||
          submitStreamGeneration !== this.streamGeneration ||
          !this.streamOpen ||
          this.isCredentialExpired())
      ) {
        this.protectedAckFailed = true;
        const stalePendingTurnId = this.pendingProtected?.turnId ?? null;
        const stalePendingChatId = this.pendingProtected?.chatId ?? null;
        this.clearPendingProtected();
        let staleTranscript = this.snapshot.transcript;
        if (
          staleTranscript &&
          stalePendingTurnId !== null &&
          stalePendingChatId === staleTranscript.chatId
        ) {
          staleTranscript = markProtectedTurnUnconfirmed(staleTranscript, stalePendingTurnId);
        }
        if (staleTranscript && accepted.turn_id) {
          staleTranscript = markProtectedTurnUnconfirmed(staleTranscript, accepted.turn_id);
        }
        const staleTurn = staleTranscript?.turns.find((item) => item.id === accepted.turn_id);
        this.observedSubmittedTurnId = accepted.turn_id;
        this.acceptedTurnId = staleTurn && !isChatTurnActive(staleTurn) ? null : accepted.turn_id;
        if (
          accepted.anonymize === true &&
          accepted.turn_id &&
          !(staleTurn && !isChatTurnActive(staleTurn))
        ) {
          this.disconnectedProtectedTurnId = accepted.turn_id;
        }
        this.snapshot = { ...this.snapshot, transcript: staleTranscript };
        this.update({
          pendingMessage: null,
          pendingProtectedTurn: false,
          phase: this.activityPhase(),
        });
        return true;
      }
      if (anonymize && accepted.anonymize !== true) {
        this.protectedAckFailed = true;
        const discardedTurnId = this.pendingProtected?.turnId ?? null;
        const discardedChatId = this.pendingProtected?.chatId ?? null;
        this.clearPendingProtected();
        let nextTranscript = this.snapshot.transcript;
        if (
          nextTranscript &&
          discardedTurnId !== null &&
          discardedTurnId !== accepted.turn_id &&
          discardedChatId === nextTranscript.chatId
        ) {
          nextTranscript = markProtectedTurnUnconfirmed(nextTranscript, discardedTurnId);
        }
        if (nextTranscript && accepted.turn_id) {
          nextTranscript = markProtectedTurnUnconfirmed(nextTranscript, accepted.turn_id);
        }
        const terminalTurn = accepted.turn_id
          ? nextTranscript?.turns.find(
              (item) => item.id === accepted.turn_id && !isChatTurnActive(item),
            )
          : undefined;
        const unknown = terminalTurn === undefined;
        if (unknown && accepted.turn_id) {
          this.acceptedTurnId = accepted.turn_id;
        }
        const failure: TestChatError = { kind: 'protocol', outcomeUnknown: unknown };
        this.snapshot = {
          ...this.snapshot,
          transcript: nextTranscript,
          outcomeUnknown: unknown,
        };
        this.update({
          pendingMessage: null,
          pendingProtectedTurn: false,
          phase: this.activityPhase(),
          error: failure,
        });
        return false;
      }
      let nextTranscript = this.snapshot.transcript;
      if (anonymize) {
        if (this.pendingProtected !== null && this.pendingProtected.turnId === accepted.turn_id) {
          this.pendingProtected.acked = true;
          if (nextTranscript) {
            nextTranscript = this.promotePendingProtected(nextTranscript);
          }
        } else {
          const discardedTurnId = this.pendingProtected?.turnId ?? null;
          const discardedChatId = this.pendingProtected?.chatId ?? null;
          this.pendingProtected = this.makePendingProtected(
            this.snapshot.chat!.id,
            accepted.turn_id,
            -1,
            null,
            true,
            false,
          );
          if (
            nextTranscript &&
            discardedTurnId !== null &&
            discardedTurnId !== accepted.turn_id &&
            discardedChatId === nextTranscript.chatId
          ) {
            nextTranscript = markProtectedTurnUnconfirmed(nextTranscript, discardedTurnId);
          }
        }
        const promotedTurn = nextTranscript?.turns.find((item) => item.id === accepted.turn_id);
        if (
          nextTranscript &&
          promotedTurn &&
          !isChatTurnActive(promotedTurn) &&
          promotedTurn.privacy?.mode === 'protected' &&
          promotedTurn.privacy.status === 'pending'
        ) {
          this.clearPendingProtected();
          nextTranscript = markProtectedTurnUnconfirmed(nextTranscript, accepted.turn_id);
        }
      }
      const turn = nextTranscript?.turns.find((item) => item.id === accepted.turn_id);
      this.observedSubmittedTurnId = accepted.turn_id;
      this.acceptedTurnId = turn && !isChatTurnActive(turn) ? null : accepted.turn_id;
      if (anonymize) {
        this.acceptedProtectedTurnId = turn && !isChatTurnActive(turn) ? null : accepted.turn_id;
      }
      this.update({
        transcript: nextTranscript,
        pendingMessage: null,
        pendingProtectedTurn: anonymize && turn === undefined,
        phase: this.activityPhase(),
      });
      return true;
    } catch (error) {
      if (!this.current(generation)) return false;
      this.submitting = false;
      const failure = safeError(error, true);
      if (anonymize) {
        this.protectedAckFailed = true;
        const pendingTurnId = this.pendingProtected?.turnId ?? null;
        this.clearPendingProtected();
        if (this.snapshot.transcript && pendingTurnId !== null) {
          this.snapshot = {
            ...this.snapshot,
            transcript: markProtectedTurnUnconfirmed(this.snapshot.transcript, pendingTurnId),
          };
        }
      }
      this.addBillingNotice(failure.notice);
      this.revokeCredential(failure);
      this.submissionConflict = failure.kind === 'conflict';
      this.snapshot = {
        ...this.snapshot,
        outcomeUnknown: anonymize
          ? failure.outcomeUnknown || this.submissionConflict
          : this.submissionConflict
            ? !this.observedTerminalSinceSubmission
            : !this.submissionTerminal && failure.outcomeUnknown,
      };
      this.update({
        pendingMessage: null,
        pendingProtectedTurn: false,
        phase: this.activityPhase(),
        error: failure,
      });
      return false;
    }
  };

  stop = async (): Promise<boolean> => {
    if (this.isCredentialExpired()) {
      this.expireCredential();
      return false;
    }
    if (!this.snapshot.canStop || !this.credential || !this.snapshot.chat) return false;
    const generation = this.generation;
    if (this.pendingProtected !== null) {
      if (!this.pendingProtected.acked) {
        this.preAckCancelled = true;
      }
      this.dropPendingProtected();
    }
    this.cancelling = true;
    this.update({ error: null });
    try {
      const accepted = await this.transport.cancel({
        apiKey: this.credential,
        projectId: this.scope.projectId!,
        chatId: this.snapshot.chat.id,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      this.cancelling = false;
      const turn = this.snapshot.transcript?.turns.find((item) => item.id === accepted.turn_id);
      const terminal = turn && turn.status !== 'running' && turn.status !== 'stopping';
      this.stopRequested = !terminal;
      this.acceptedTurnId = terminal ? null : accepted.turn_id;
      this.update({
        transcript: this.snapshot.transcript
          ? markChatStopping(this.snapshot.transcript, accepted.turn_id)
          : null,
        phase: this.activityPhase(),
      });
      return true;
    } catch (error) {
      if (!this.current(generation)) return false;
      this.cancelling = false;
      const failure = safeError(error, true);
      this.addBillingNotice(failure.notice);
      this.stopRequested =
        failure.outcomeUnknown &&
        Boolean(
          this.acceptedTurnId ||
          this.snapshot.outcomeUnknown ||
          this.snapshot.transcript?.turns.some(
            (turn) => turn.status === 'running' || turn.status === 'stopping',
          ),
        );
      this.revokeCredential(failure);
      this.update({ phase: this.activityPhase(), error: failure });
      return false;
    }
  };

  fetchTurnDictionary = async (
    turnId: string,
    signal?: AbortSignal,
  ): Promise<Record<string, string>> => {
    if (signal?.aborted) {
      throw new ChatTransportError('aborted');
    }
    if (this.isCredentialExpired()) {
      this.expireCredential();
      throw new ChatTransportError('unauthenticated');
    }
    if (
      this.disposed ||
      !this.streamOpen ||
      this.credential === null ||
      this.snapshot.chat === null ||
      this.scope.projectId === null ||
      !this.piiAnonymizationSupported
    ) {
      throw new ChatTransportError(this.credential === null ? 'unauthenticated' : 'unavailable');
    }
    const turn = this.snapshot.transcript?.turns.find((item) => item.id === turnId);
    if (turn === undefined || !canRevealTurnOriginals(turn)) {
      throw new ChatTransportError('validation');
    }
    const dictionaryTransport = this.transport.dictionary;
    if (!dictionaryTransport) {
      throw new ChatTransportError('unavailable');
    }
    const generation = this.generation;
    const streamGeneration = this.streamGeneration;
    const revealEpoch = this.revealEpoch;
    const chatId = this.snapshot.chat.id;
    const minimumRevision = turn.privacy?.revision ?? null;
    const fetchController = new AbortController();
    this.dictionaryRequests.add(fetchController);
    const abortFetch = () => fetchController.abort();
    signal?.addEventListener('abort', abortFetch, { once: true });
    this.scopeRequest.signal.addEventListener('abort', abortFetch, { once: true });
    try {
      const result = await dictionaryTransport({
        apiKey: this.credential,
        projectId: this.scope.projectId,
        chatId,
        minimumRevision,
        signal: fetchController.signal,
      });
      if (this.isCredentialExpired()) {
        this.expireCredential();
        throw new ChatTransportError('unauthenticated');
      }
      if (
        !this.current(generation) ||
        streamGeneration !== this.streamGeneration ||
        revealEpoch !== this.revealEpoch ||
        !this.streamOpen ||
        this.credential === null ||
        this.snapshot.chat?.id !== chatId ||
        !this.piiAnonymizationSupported ||
        signal?.aborted ||
        fetchController.signal.aborted
      ) {
        throw new ChatTransportError('aborted');
      }
      const currentTurn = this.snapshot.transcript?.turns.find((item) => item.id === turnId);
      if (
        currentTurn === undefined ||
        !canRevealTurnOriginals(currentTurn) ||
        result.chatId !== chatId ||
        (currentTurn.privacy?.revision != null && result.revision < currentTurn.privacy.revision)
      ) {
        throw new ChatTransportError('protocol');
      }
      const assistantText =
        currentTurn.status === 'completed' && currentTurn.assistantFinal === true
          ? currentTurn.assistant
          : null;
      const minimized = pickUsedDictionaryEntries(
        assistantText === null ? [currentTurn.input] : [currentTurn.input, assistantText],
        result.dictionary,
      );
      if (!isTurnRevealExpansionWithinLimit(currentTurn.input, assistantText, minimized)) {
        throw new ChatTransportError('protocol');
      }
      return minimized;
    } catch (error) {
      if (
        this.current(generation) &&
        streamGeneration === this.streamGeneration &&
        (signal?.aborted || fetchController.signal.aborted || revealEpoch !== this.revealEpoch)
      ) {
        throw new ChatTransportError('aborted');
      }
      if (this.current(generation) && streamGeneration === this.streamGeneration) {
        const failure = safeError(error);
        if (failure.kind === 'unauthenticated' || failure.kind === 'forbidden') {
          this.revokeCredential(failure);
          this.update({ phase: 'disconnected', error: failure });
        } else if (
          error instanceof ChatTransportError &&
          (error.kind === 'notFound' || (error.kind === 'unavailable' && error.status === 503))
        ) {
          this.revealEpoch += 1;
          this.dictionaryRequests.delete(fetchController);
          this.abortDictionaryRequests();
          this.update({ revealEpoch: this.revealEpoch });
        }
      }
      throw error;
    } finally {
      this.dictionaryRequests.delete(fetchController);
      signal?.removeEventListener('abort', abortFetch);
      this.scopeRequest.signal.removeEventListener('abort', abortFetch);
    }
  };

  reconnect = async (): Promise<boolean> => {
    if (this.isCredentialExpired()) {
      this.expireCredential();
      return false;
    }
    if (this.disposed || !this.snapshot.canReconnect || !this.credential || !this.snapshot.chat) {
      return false;
    }
    const generation = this.generation;
    this.dropPendingProtected();
    this.streamGeneration += 1;
    this.abortDictionaryRequests();
    this.streamRequest?.abort();
    this.streamOpen = false;
    this.update({
      phase: 'connecting',
      error: this.snapshot.outcomeUnknown ? this.snapshot.error : null,
    });
    try {
      const capabilities = await this.transport.capabilities({
        apiKey: this.credential,
        projectId: this.scope.projectId!,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      if (this.isCredentialExpired()) {
        this.expireCredential();
        return false;
      }
      this.piiAnonymizationSupported = supportsPiiAnonymization(capabilities);
      this.update({ canAnonymize: this.piiAnonymizationSupported });
      return this.connect(generation);
    } catch (error) {
      if (!this.current(generation)) return false;
      const failure = safeError(error);
      this.revokeCredential(failure);
      this.update({ phase: 'disconnected', error: failure });
      return false;
    }
  };
}

export function useTestChat({
  projectId,
  teamId,
  workspaceId,
  sessionIdentity,
  transport = defaultTestChatTransport,
  credentials = apiKeyCredentialProvider,
}: UseTestChatOptions) {
  const controller = useMemo(
    () =>
      new TestChatController(
        { projectId, teamId, workspaceId, sessionIdentity },
        transport,
        credentials,
      ),
    [projectId, teamId, workspaceId, sessionIdentity, transport, credentials],
  );
  useEffect(() => {
    controller.activate();
    const handlePageHide = () => controller.close();
    window.addEventListener('pagehide', handlePageHide);
    return () => {
      window.removeEventListener('pagehide', handlePageHide);
      controller.dispose();
    };
  }, [controller]);
  const snapshot = useSyncExternalStore(
    controller.subscribe,
    controller.getSnapshot,
    controller.getSnapshot,
  );
  return {
    ...snapshot,
    start: controller.start,
    send: controller.send,
    stop: controller.stop,
    reconnect: controller.reconnect,
    close: controller.close,
    fetchTurnDictionary: controller.fetchTurnDictionary,
  };
}
