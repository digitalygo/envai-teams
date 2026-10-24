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
  | 'aborted';

export class ChatTransportError extends Error {
  constructor(
    readonly kind: ChatTransportErrorKind,
    readonly status: number | null = null,
    readonly outcomeUnknown = false,
  ) {
    super(kind);
    this.name = 'ChatTransportError';
  }
}
