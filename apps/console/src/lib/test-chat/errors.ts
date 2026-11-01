import type { ChatBillingNotice } from './billing';

export type ChatTransportErrorKind =
  | 'unauthenticated'
  | 'forbidden'
  | 'notFound'
  | 'conflict'
  | 'validation'
  | 'rateLimit'
  | 'unavailable'
  | 'server'
  | 'network'
  | 'protocol'
  | 'aborted'
  | 'billing';

export class ChatTransportError extends Error {
  constructor(
    readonly kind: ChatTransportErrorKind,
    readonly status: number | null = null,
    readonly outcomeUnknown = false,
    readonly notice: ChatBillingNotice | null = null,
  ) {
    super(kind);
    this.name = 'ChatTransportError';
  }
}
