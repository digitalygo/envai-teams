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
import type { ChatEvent } from './events';
import { createChatState, markChatStopping, reduceChatEvent } from './reducer';
import type { TestChat } from './schemas';
import { createTestChat } from './service';
import {
  cancelChatTurn,
  checkChatCapabilities,
  sendChatMessage,
  streamChatEvents,
} from './transport';

export type TestChatTransport = {
  capabilities: typeof checkChatCapabilities;
  create: typeof createTestChat;
  send: typeof sendChatMessage;
  cancel: typeof cancelChatTurn;
  stream: typeof streamChatEvents;
};

export const defaultTestChatTransport: TestChatTransport = {
  capabilities: checkChatCapabilities,
  create: createTestChat,
  send: sendChatMessage,
  cancel: cancelChatTurn,
  stream: streamChatEvents,
};

export type TestChatPhase =
  'idle' | 'connecting' | 'ready' | 'sending' | 'running' | 'stopping' | 'disconnected' | 'error';

export type TestChatError = {
  kind: ChatTransportErrorKind;
  outcomeUnknown: boolean;
  notice?: ChatBillingNotice | null;
};

type Transcript = ReturnType<typeof createChatState>;

const maximumBillingNotices = 8;

type TestChatSnapshot = {
  phase: TestChatPhase;
  chat: TestChat | null;
  transcript: Transcript | null;
  error: TestChatError | null;
  hasCredential: boolean;
  pendingMessage: string | null;
  outcomeUnknown: boolean;
  billingNotices: ChatBillingNotice[];
  isActive: boolean;
  canSend: boolean;
  canStop: boolean;
  canReconnect: boolean;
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

function emptySnapshot(): TestChatSnapshot {
  return {
    phase: 'idle',
    chat: null,
    transcript: null,
    error: null,
    hasCredential: false,
    pendingMessage: null,
    outcomeUnknown: false,
    billingNotices: [],
    isActive: false,
    canSend: false,
    canStop: false,
    canReconnect: false,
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

class TestChatController {
  private snapshot = emptySnapshot();
  private listeners = new Set<() => void>();
  private credential: string | null = null;
  private ownedCredential: OwnedTestChatCredential | null = null;
  private issuanceInFlight = false;
  private generation = 0;
  private streamGeneration = 0;
  private scopeRequest = new AbortController();
  private streamRequest: AbortController | null = null;
  private settleConnection: ((ready: boolean) => void) | null = null;
  private streamOpen = false;
  private submitting = false;
  private cancelling = false;
  private stopRequested = false;
  private acceptedTurnId: string | null = null;
  private submittedCursor: number | null = null;
  private observedSubmittedTurnId: string | null = null;
  private submissionTerminal = false;
  private submittedMessage: string | null = null;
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
    this.snapshot = {
      ...this.snapshot,
      hasCredential: this.credential !== null,
      isActive,
      canSend:
        this.streamOpen &&
        this.credential !== null &&
        !isActive &&
        this.snapshot.phase === 'ready' &&
        !this.snapshot.transcript?.historyIncomplete,
      canReconnect:
        this.credential !== null &&
        this.snapshot.chat !== null &&
        ((!this.streamOpen && this.snapshot.phase !== 'connecting') ||
          (this.streamOpen &&
            Boolean(this.snapshot.transcript?.historyIncomplete || this.snapshot.outcomeUnknown))),
      canStop:
        this.credential !== null &&
        this.snapshot.chat !== null &&
        isActive &&
        !this.submitting &&
        !this.cancelling &&
        !this.stopRequested,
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

  private reset(): void {
    this.generation += 1;
    this.streamGeneration += 1;
    this.credential = null;
    this.billingNotices = [];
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
    this.submittedCursor = null;
    this.observedSubmittedTurnId = null;
    this.submissionTerminal = false;
    this.submittedMessage = null;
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
    this.releaseOwnedCredential({ revoke });
    this.generation += 1;
    this.scopeRequest.abort();
    this.scopeRequest = new AbortController();
    this.snapshot = {
      ...this.snapshot,
      outcomeUnknown: this.snapshot.outcomeUnknown || this.submitting,
      pendingMessage: null,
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
    this.credential = token;
    this.ownedCredential = { keyId: metadata.keyId, projectId };
    return this.initialize(generation);
  }

  private async initialize(generation: number): Promise<boolean> {
    let creating = false;
    try {
      await this.transport.capabilities({
        apiKey: this.credential!,
        projectId: this.scope.projectId!,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      creating = true;
      const chat = await this.transport.create({
        projectId: this.scope.projectId!,
        workspaceId: this.scope.workspaceId!,
        teamId: this.scope.teamId!,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      this.update({ chat, transcript: createChatState(chat.id) });
      return this.connect(generation);
    } catch (error) {
      if (!this.current(generation)) return false;
      this.credential = null;
      this.releaseOwnedCredential({ revoke: true });
      this.update({ phase: 'error', error: safeError(error, creating) });
      return false;
    }
  }

  private receive(event: ChatEvent): void {
    if (!this.snapshot.transcript) return;
    if (event.kind === 'billing.limit_reached' || event.kind === 'billing.credit_exhausted') {
      this.addBillingNotice(billingNoticeFromChatEvent(event));
    }
    const previous = this.snapshot.transcript;
    const transcript = reduceChatEvent(previous, event);
    if (transcript === previous) return;
    this.snapshot = { ...this.snapshot, transcript };
    const newGap = transcript.cursor === previous.cursor && event.seq > previous.cursor + 1;
    if (transcript.historyIncomplete && (newGap || transcript.missingThrough === null)) {
      this.streamOpen = false;
      this.streamGeneration += 1;
      this.streamRequest?.abort();
      this.settleConnection?.(false);
      this.settleConnection = null;
      this.update({ phase: 'disconnected', error: { kind: 'protocol', outcomeUnknown: false } });
      return;
    }
    if (
      this.submittedCursor !== null &&
      event.seq > this.submittedCursor &&
      event.kind === 'turn.started' &&
      event.data.input === this.submittedMessage &&
      (this.acceptedTurnId === null || this.acceptedTurnId === event.turn_id)
    ) {
      this.observedSubmittedTurnId = event.turn_id;
      this.snapshot = { ...this.snapshot, pendingMessage: null };
    }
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
      (this.submissionConflict || event.turn_id === this.observedSubmittedTurnId) &&
      (event.type === 'turn.completed' ||
        event.type === 'turn.cancelled' ||
        event.type === 'turn.failed');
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
      this.settleConnection?.(false);
      this.settleConnection = null;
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

  send = async (message: string): Promise<boolean> => {
    if (!this.snapshot.canSend || !message.trim() || !this.credential || !this.snapshot.chat) {
      return false;
    }
    const generation = this.generation;
    this.submitting = true;
    this.submittedCursor = this.snapshot.transcript?.cursor ?? 0;
    this.observedSubmittedTurnId = null;
    this.submissionTerminal = false;
    this.submittedMessage = message;
    this.submissionConflict = false;
    this.observedTerminalSinceSubmission = false;
    this.update({ phase: 'sending', pendingMessage: message, error: null });
    try {
      const accepted = await this.transport.send({
        apiKey: this.credential,
        projectId: this.scope.projectId!,
        chatId: this.snapshot.chat.id,
        message,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
      this.submitting = false;
      const turn = this.snapshot.transcript?.turns.find((item) => item.id === accepted.turn_id);
      this.observedSubmittedTurnId = accepted.turn_id;
      this.acceptedTurnId =
        turn && turn.status !== 'running' && turn.status !== 'stopping' ? null : accepted.turn_id;
      this.update({ pendingMessage: null, phase: this.activityPhase() });
      return true;
    } catch (error) {
      if (!this.current(generation)) return false;
      this.submitting = false;
      const failure = safeError(error, true);
      this.addBillingNotice(failure.notice);
      this.revokeCredential(failure);
      this.submissionConflict = failure.kind === 'conflict';
      this.snapshot = {
        ...this.snapshot,
        outcomeUnknown: this.submissionConflict
          ? !this.observedTerminalSinceSubmission
          : !this.submissionTerminal && failure.outcomeUnknown,
      };
      this.update({
        pendingMessage: null,
        phase: this.activityPhase(),
        error: failure,
      });
      return false;
    }
  };

  stop = async (): Promise<boolean> => {
    if (!this.snapshot.canStop || !this.credential || !this.snapshot.chat) return false;
    const generation = this.generation;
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

  reconnect = async (): Promise<boolean> => {
    if (this.disposed || !this.snapshot.canReconnect || !this.credential || !this.snapshot.chat) {
      return false;
    }
    const generation = this.generation;
    this.streamGeneration += 1;
    this.streamRequest?.abort();
    this.streamOpen = false;
    this.update({
      phase: 'connecting',
      error: this.snapshot.outcomeUnknown ? this.snapshot.error : null,
    });
    try {
      await this.transport.capabilities({
        apiKey: this.credential,
        projectId: this.scope.projectId!,
        signal: this.scopeRequest.signal,
      });
      if (!this.current(generation)) return false;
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
  };
}
