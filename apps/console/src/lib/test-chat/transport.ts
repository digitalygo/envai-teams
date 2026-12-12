import { z } from 'zod';
import { billingNoticeFromErrorPayload, type ChatBillingNotice } from './billing';
import { ChatTransportError, type ChatTransportErrorKind } from './errors';
import { dictionarySchema, type ChatEvent } from './events';
import { chatCapabilitiesSchema, type ChatCapabilities } from './schemas';
import { createChatEventParser } from './sse';

export { ChatTransportError } from './errors';

export type ChatExecutionScope = {
  apiKey: string;
  projectId: string;
  signal?: AbortSignal;
};

export type ChatRequestScope = ChatExecutionScope & { chatId: string };

const acceptedTurnSchema = z.object({
  turn_id: z.string().regex(/^cmpl_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$/),
});
const acceptedMessageSchema = acceptedTurnSchema.extend({
  status: z.literal('accepted'),
  anonymize: z.boolean().optional(),
});
const chatDictionaryResponseSchema = z.object({
  chat_id: z.string(),
  dictionary: dictionarySchema,
  dictionary_revision: z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER),
});

export type ChatDictionarySnapshot = {
  chatId: string;
  dictionary: Record<string, string>;
  revision: number;
};

function errorKind(status: number): ChatTransportErrorKind {
  switch (status) {
    case 401:
      return 'unauthenticated';
    case 403:
      return 'forbidden';
    case 404:
      return 'notFound';
    case 409:
      return 'conflict';
    case 422:
      return 'validation';
    case 429:
      return 'rateLimit';
    case 503:
      return 'unavailable';
    default:
      return 'server';
  }
}

export const maximumBillingErrorBodyBytes = 8192;
export const maximumDictionaryResponseBytes = 16 * 1024 * 1024;

async function billingRefusal(response: Response): Promise<ChatTransportError> {
  let notice: ChatBillingNotice | null = null;
  try {
    const reader = response.body?.getReader() ?? null;
    if (reader !== null) {
      const chunks: Uint8Array[] = [];
      let total = 0;
      while (total < maximumBillingErrorBodyBytes) {
        const { done, value } = await reader.read();
        if (done || value === undefined) break;
        chunks.push(value);
        total += value.byteLength;
      }
      await reader.cancel().catch(() => undefined);
      reader.releaseLock();
      const bytes = new Uint8Array(Math.min(total, maximumBillingErrorBodyBytes));
      let offset = 0;
      for (const chunk of chunks) {
        const length = Math.min(chunk.length, bytes.length - offset);
        bytes.set(chunk.subarray(0, length), offset);
        offset += length;
      }
      const payload: unknown = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes));
      notice = billingNoticeFromErrorPayload(payload);
    }
  } catch {
    notice = null;
  }
  return new ChatTransportError('billing', response.status, false, notice);
}

async function request(
  args: ChatExecutionScope & {
    path: string;
    accept: string;
    method?: 'GET' | 'POST';
    body?: { message: string; anonymize?: true };
    expectedStatus: number;
  },
): Promise<Response> {
  const mutation = args.method === 'POST';
  if (args.apiKey.trim() === '' || /[\r\n]/.test(args.apiKey) || args.projectId.trim() === '') {
    throw new ChatTransportError('validation');
  }
  if (args.signal?.aborted) {
    throw new ChatTransportError('aborted');
  }
  let response: Response;
  try {
    response = await fetch(`/api/v1/atp/v3/${args.path}`, {
      method: args.method ?? 'GET',
      credentials: 'omit',
      cache: 'no-store',
      redirect: 'error',
      referrerPolicy: 'no-referrer',
      signal: args.signal,
      headers: {
        Authorization: `Bearer ${args.apiKey}`,
        'X-Envai-Project-Id': args.projectId,
        'X-Envai-Contract-Version': '3',
        Accept: args.accept,
        ...(args.body === undefined ? {} : { 'Content-Type': 'application/json' }),
      },
      ...(args.body === undefined ? {} : { body: JSON.stringify(args.body) }),
    });
  } catch {
    throw new ChatTransportError(args.signal?.aborted ? 'aborted' : 'network', null, mutation);
  }
  if (!response.ok) {
    if (response.status === 402) {
      throw await billingRefusal(response);
    }
    await response.body?.cancel().catch(() => undefined);
    throw new ChatTransportError(
      errorKind(response.status),
      response.status,
      mutation && response.status >= 500,
    );
  }
  if (
    response.status !== args.expectedStatus ||
    response.headers.get('X-Envai-Contract-Version') !== '3' ||
    response.headers.get('content-type')?.split(';')[0]?.trim().toLowerCase() !== args.accept
  ) {
    await response.body?.cancel().catch(() => undefined);
    throw new ChatTransportError('protocol', response.status, mutation);
  }
  return response;
}

async function parseResponse<Schema extends z.ZodType>(
  response: Response,
  schema: Schema,
  mutation: boolean,
): Promise<z.infer<Schema>> {
  try {
    const value: unknown = await response.json();
    const parsed = schema.safeParse(value);
    if (parsed.success) {
      return parsed.data;
    }
  } catch {
    throw new ChatTransportError('protocol', response.status, mutation);
  }
  throw new ChatTransportError('protocol', response.status, mutation);
}

async function parseBoundedResponse<Schema extends z.ZodType>(
  response: Response,
  schema: Schema,
  maximumBytes: number,
  mutation: boolean,
): Promise<z.infer<Schema>> {
  const reader = response.body?.getReader() ?? null;
  if (reader === null) {
    throw new ChatTransportError('protocol', response.status, mutation);
  }
  const contentLength = response.headers.get('content-length');
  if (
    contentLength !== null &&
    /^\d+$/.test(contentLength.trim()) &&
    Number(contentLength.trim()) > maximumBytes
  ) {
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
    throw new ChatTransportError('protocol', response.status, mutation);
  }
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) {
        break;
      }
      if (value === undefined) {
        continue;
      }
      total += value.byteLength;
      if (total > maximumBytes) {
        await reader.cancel().catch(() => undefined);
        throw new ChatTransportError('protocol', response.status, mutation);
      }
      chunks.push(value);
    }
  } catch (error) {
    await reader.cancel().catch(() => undefined);
    if (error instanceof ChatTransportError) {
      throw error;
    }
    throw new ChatTransportError('network', response.status, mutation);
  } finally {
    reader.releaseLock();
  }
  const bytes = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    bytes.set(chunk, offset);
    offset += chunk.byteLength;
  }
  try {
    const value: unknown = JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes));
    const parsed = schema.safeParse(value);
    if (parsed.success) {
      return parsed.data;
    }
  } catch {
    throw new ChatTransportError('protocol', response.status, mutation);
  }
  throw new ChatTransportError('protocol', response.status, mutation);
}

export async function checkChatCapabilities(args: ChatExecutionScope): Promise<ChatCapabilities> {
  const response = await request({
    ...args,
    path: 'capabilities',
    accept: 'application/json',
    expectedStatus: 200,
  });
  return parseResponse(response, chatCapabilitiesSchema, false);
}

export async function getChatDictionary(
  args: ChatRequestScope & { minimumRevision?: number | null },
): Promise<ChatDictionarySnapshot> {
  if (args.chatId.trim() === '') {
    throw new ChatTransportError('validation');
  }
  if (
    args.minimumRevision !== undefined &&
    args.minimumRevision !== null &&
    (!Number.isSafeInteger(args.minimumRevision) || args.minimumRevision < 0)
  ) {
    throw new ChatTransportError('validation');
  }
  const response = await request({
    ...args,
    path: `chats/${encodeURIComponent(args.chatId)}/dictionary`,
    accept: 'application/json',
    expectedStatus: 200,
  });
  const parsed = await parseBoundedResponse(
    response,
    chatDictionaryResponseSchema,
    maximumDictionaryResponseBytes,
    false,
  );
  if (parsed.chat_id !== args.chatId) {
    throw new ChatTransportError('protocol', response.status);
  }
  if (
    args.minimumRevision !== undefined &&
    args.minimumRevision !== null &&
    parsed.dictionary_revision < args.minimumRevision
  ) {
    throw new ChatTransportError('protocol', response.status);
  }
  return {
    chatId: parsed.chat_id,
    dictionary: parsed.dictionary,
    revision: parsed.dictionary_revision,
  };
}

export async function sendChatMessage(
  args: ChatRequestScope & { message: string; anonymize?: boolean },
) {
  if (args.message.trim() === '') {
    throw new ChatTransportError('validation');
  }
  const body: { message: string; anonymize?: true } =
    args.anonymize === true
      ? { message: args.message, anonymize: true }
      : { message: args.message };
  const response = await request({
    ...args,
    path: `chats/${encodeURIComponent(args.chatId)}/messages`,
    method: 'POST',
    accept: 'application/json',
    expectedStatus: 202,
    body,
  });
  const accepted = await parseResponse(response, acceptedMessageSchema, true);
  if (args.anonymize === true && accepted.anonymize !== true) {
    throw new ChatTransportError('protocol', response.status, true);
  }
  return accepted;
}

export async function cancelChatTurn(args: ChatRequestScope) {
  const response = await request({
    ...args,
    path: `chats/${encodeURIComponent(args.chatId)}/cancel`,
    method: 'POST',
    accept: 'application/json',
    expectedStatus: 202,
  });
  return parseResponse(response, acceptedTurnSchema, true);
}

export async function streamChatEvents(
  args: ChatRequestScope & {
    after: number;
    onOpen: () => void;
    onEvent: (event: ChatEvent) => void;
  },
): Promise<void> {
  if (!Number.isSafeInteger(args.after) || args.after < 0) {
    throw new ChatTransportError('validation');
  }
  const response = await request({
    ...args,
    path: `chats/${encodeURIComponent(args.chatId)}/events?after=${args.after}`,
    accept: 'text/event-stream',
    expectedStatus: 200,
  });
  if (response.body === null) {
    throw new ChatTransportError('protocol', response.status);
  }
  const reader = response.body.getReader();
  const decoder = new TextDecoder('utf-8', { fatal: true });
  const parser = createChatEventParser(args.onEvent);
  const abortStream = () => {
    void reader.cancel().catch(() => undefined);
  };
  args.signal?.addEventListener('abort', abortStream, { once: true });
  try {
    if (args.signal?.aborted) {
      throw new ChatTransportError('aborted');
    }
    args.onOpen();
    while (true) {
      const chunk = await reader.read();
      if (args.signal?.aborted) {
        throw new ChatTransportError('aborted');
      }
      try {
        parser.push(decoder.decode(chunk.value, { stream: !chunk.done }));
      } catch {
        throw new ChatTransportError('protocol');
      }
      if (chunk.done) {
        parser.finish();
        return;
      }
    }
  } catch (error) {
    if (error instanceof ChatTransportError) {
      throw error;
    }
    throw new ChatTransportError(args.signal?.aborted ? 'aborted' : 'network');
  } finally {
    args.signal?.removeEventListener('abort', abortStream);
    await reader.cancel().catch(() => undefined);
    reader.releaseLock();
  }
}
