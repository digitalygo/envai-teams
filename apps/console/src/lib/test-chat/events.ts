import { z } from 'zod';
import { billingCurrencySchema, billingReasonSchema } from './billing';
import { ChatTransportError } from './errors';

const identifier = (prefix: string) =>
  z.string().regex(new RegExp(`^${prefix}_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$`));
const turnId = identifier('cmpl');
const agentId = identifier('ag');
const nonnegativeInteger = z.number().int().nonnegative();
const cost = z.number().nonnegative().nullable();
const object = z.record(z.string(), z.unknown());

export const chatUsageSchema = z.object({
  input_tokens: nonnegativeInteger,
  output_tokens: nonnegativeInteger,
  cost_usd: cost,
  duration_ms: nonnegativeInteger,
});

export type ChatUsage = z.infer<typeof chatUsageSchema>;

const agentSchema = z.object({
  instance_id: agentId,
  name: z.string(),
  role: z.string(),
  parent_id: agentId.nullable(),
  model: z.string().optional(),
});

const envelopeSchema = z.object({
  v: z.literal(3),
  id: identifier('evt'),
  seq: z.number().int().nonnegative().max(Number.MAX_SAFE_INTEGER),
  ts: z.iso.datetime({ offset: true }),
  chat_id: identifier('cht'),
  turn_id: turnId.nullable(),
  agent: agentSchema.nullable(),
  type: z.string().regex(/^[a-z][a-z0-9_]*([.][a-z][a-z0-9_]*)*$/),
  data: object,
});

const terminalFields = {
  turn_id: turnId,
  usage: chatUsageSchema,
  cost,
  chat_usage: chatUsageSchema,
  chat_cost: cost,
};
const toolFields = {
  call_id: z.string().min(1),
  tool_name: z.string(),
  kind: z.enum(['server', 'client', 'knowledge', 'code']),
  args: object,
};
const billingMoneyField = z
  .string()
  .max(31)
  .regex(/^(0|[1-9][0-9]*)(\.[0-9]+)?$/);
const billingLimitFields = {
  reason: billingReasonSchema,
  scope: z.enum(['project', 'api_key']),
  currency: billingCurrencySchema,
  reset_at: z.iso.datetime({ offset: true }).max(64).nullable().optional(),
  amount: billingMoneyField.optional(),
  remaining: billingMoneyField.optional(),
};
const billingCreditFields = {
  reason: billingReasonSchema,
  scope: z.literal('company'),
  currency: billingCurrencySchema,
};

const DICTIONARY_MAX_PROPERTIES = 10_000;
const DICTIONARY_MAX_CODEPOINTS = 4096;
const DICTIONARY_MAX_AGGREGATE_CODEPOINTS = 1_048_576;
const DICTIONARY_PLACEHOLDER_SOURCE =
  '\\[(AGE|AMOUNT|BUILDINGNUM|CATASTO|CF|CITY|CREDITCARDNUMBER|DATE|DOCID|EMAIL|FULLNAME|GENDER|IBAN|ID_DOC|IPADDR|ORG|PIVA|PROVINCE|STREET|TARGA|TELEPHONENUM|TIME|URL|ZIPCODE)_[1-9][0-9]{0,8}\\]';
const DICTIONARY_KEY_REGEX = new RegExp(`^${DICTIONARY_PLACEHOLDER_SOURCE}$`);
const DICTIONARY_PLACEHOLDER_TEST_REGEX = new RegExp(DICTIONARY_PLACEHOLDER_SOURCE);
const DICTIONARY_PLACEHOLDER_GLOBAL_REGEX = new RegExp(DICTIONARY_PLACEHOLDER_SOURCE, 'g');

function codePointLength(value: string): number {
  let count = 0;
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code >= 0xd800 && code <= 0xdbff && i + 1 < value.length) {
      const next = value.charCodeAt(i + 1);
      if (next >= 0xdc00 && next <= 0xdfff) {
        i += 1;
      }
    }
    count += 1;
  }
  return count;
}

function isValidDictionaryOriginal(value: unknown): value is string {
  if (typeof value !== 'string') {
    return false;
  }
  if (value.length < 1 || value.length > DICTIONARY_MAX_CODEPOINTS * 2) {
    return false;
  }
  if (value.length <= DICTIONARY_MAX_CODEPOINTS) {
    return true;
  }
  return codePointLength(value) <= DICTIONARY_MAX_CODEPOINTS;
}

function isValidDictionary(value: unknown): value is Record<string, string> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return false;
  }
  const proto = Object.getPrototypeOf(value);
  if (proto !== Object.prototype && proto !== null) {
    return false;
  }
  const keys = Object.keys(value);
  if (keys.length > DICTIONARY_MAX_PROPERTIES) {
    return false;
  }
  const record = value as Record<string, unknown>;
  let aggregateCodepoints = 0;
  for (const key of keys) {
    const original = record[key];
    if (!DICTIONARY_KEY_REGEX.test(key) || !isValidDictionaryOriginal(original)) {
      return false;
    }
    aggregateCodepoints += codePointLength(original);
    if (aggregateCodepoints > DICTIONARY_MAX_AGGREGATE_CODEPOINTS) {
      return false;
    }
  }
  return true;
}

export const dictionarySchema = z.custom<Record<string, string>>(isValidDictionary);
const dictionaryDeltaSchema = dictionarySchema;

export const maximumRevealRenderedChars = 1_048_576;

export function hasKnownPlaceholders(text: string): boolean {
  return DICTIONARY_PLACEHOLDER_TEST_REGEX.test(text);
}

export function restorePlaceholders(text: string, dictionary: Record<string, string>): string {
  if (text === '' || !hasKnownPlaceholders(text)) {
    return text;
  }
  return text.replace(DICTIONARY_PLACEHOLDER_GLOBAL_REGEX, (placeholder) =>
    Object.hasOwn(dictionary, placeholder) ? (dictionary[placeholder] ?? placeholder) : placeholder,
  );
}

export function pickUsedDictionaryEntries(
  texts: readonly string[],
  dictionary: Record<string, string>,
): Record<string, string> {
  const minimized: Record<string, string> = {};
  for (const text of texts) {
    if (text === '' || !hasKnownPlaceholders(text)) {
      continue;
    }
    const regex = new RegExp(DICTIONARY_PLACEHOLDER_SOURCE, 'g');
    let match: RegExpExecArray | null;
    while ((match = regex.exec(text)) !== null) {
      const placeholder = match[0];
      if (Object.hasOwn(dictionary, placeholder) && !Object.hasOwn(minimized, placeholder)) {
        minimized[placeholder] = dictionary[placeholder]!;
      }
    }
  }
  return minimized;
}

export function measureRestoredLength(text: string, dictionary: Record<string, string>): number {
  if (text === '' || !hasKnownPlaceholders(text)) {
    return text.length;
  }
  let total = 0;
  let lastIndex = 0;
  const regex = new RegExp(DICTIONARY_PLACEHOLDER_SOURCE, 'g');
  let match: RegExpExecArray | null;
  while ((match = regex.exec(text)) !== null) {
    total += match.index - lastIndex;
    const placeholder = match[0];
    const replacement = Object.hasOwn(dictionary, placeholder)
      ? (dictionary[placeholder] ?? placeholder)
      : placeholder;
    total += replacement.length;
    if (total > maximumRevealRenderedChars) {
      return total;
    }
    lastIndex = regex.lastIndex;
  }
  total += text.length - lastIndex;
  return total;
}

export function isTurnRevealExpansionWithinLimit(
  input: string,
  assistant: string | null,
  dictionary: Record<string, string>,
): boolean {
  const inputLength = measureRestoredLength(input, dictionary);
  if (inputLength > maximumRevealRenderedChars) {
    return false;
  }
  if (assistant === null || assistant === '') {
    return true;
  }
  const assistantLength = measureRestoredLength(assistant, dictionary);
  return (
    assistantLength <= maximumRevealRenderedChars &&
    inputLength + assistantLength <= maximumRevealRenderedChars
  );
}

const compactingFields = {
  turn_id: turnId.optional(),
  reason: z.string().optional(),
  context_tokens: nonnegativeInteger.optional(),
  threshold_tokens: nonnegativeInteger.optional(),
  window_tokens: z.number().int().positive().optional(),
  threshold: z.number().positive().max(1).optional(),
};

const eventDataSchemas = {
  ping: z.object({}),
  'turn.started': z.object({
    turn_id: turnId,
    input: z.string(),
    source: z.enum(['user', 'cron']).optional(),
  }),
  'turn.completed': z.object({ ...terminalFields, finish_reason: z.string() }),
  'turn.cancelled': z.object({ ...terminalFields, reason: z.string() }),
  'turn.failed': z.object({ ...terminalFields, code: z.string(), message: z.string() }),
  'turn.dictionary.delta': z
    .strictObject({
      turn_id: turnId,
      dictionary_revision: nonnegativeInteger,
      dictionary_delta: dictionaryDeltaSchema,
    })
    .transform(({ turn_id, dictionary_revision }) => ({
      turn_id,
      dictionary_revision,
    })),
  'turn.steered': z.object({
    turn_id: turnId,
    text: z.string(),
    target_agent_id: agentId.optional(),
  }),
  'chat.title.updated': z.object({
    title: z
      .string()
      .refine(
        (value) => value.trim().length > 0 && !/[\r\n]/.test(value) && [...value].length <= 255,
      ),
  }),
  'chat.cron.wakeup': z.object({
    cron_id: identifier('cron'),
    occurrence_id: identifier('occ'),
    scheduled_at: z.iso.datetime({ offset: true }),
    delivered_at: z.iso.datetime({ offset: true }),
    prompt: z
      .string()
      .min(1)
      .max(16000)
      .refine((value) => /\S/.test(value)),
    target_mode: z.enum(['same_chat', 'new_chat']),
    dispatch_mode: z.enum(['turn_started', 'turn_injected']),
  }),
  'agent.started': z.object({
    name: z.string(),
    role: z.string(),
    model: z.string(),
    parent_id: agentId.nullable(),
  }),
  'agent.plan': z.object({ plan: z.string() }),
  'agent.text.delta': z.object({ delta: z.string() }),
  'agent.text.done': z.object({ text: z.string() }),
  'agent.reasoning.delta': z.object({ delta: z.string() }),
  'agent.reasoning.done': z.object({ text: z.string() }),
  'agent.delegated': z.object({
    child_instance_id: agentId,
    child_name: z.string(),
    mode: z.enum(['foreground', 'background']),
    title: z.string(),
    task: z.string(),
  }),
  'agent.tool.start': z.object(toolFields),
  'agent.tool.delta': z.object({ call_id: z.string(), delta: z.string() }),
  'agent.tool.complete': z.object({
    call_id: z.string(),
    result: z.json(),
    is_error: z.boolean(),
    usage: chatUsageSchema,
  }),
  'agent.tool.request': z.object({
    ...toolFields,
    call_id: identifier('tc'),
    kind: z.literal('client'),
    signature: z.object({ alg: z.literal('EdDSA'), kid: z.string(), sig: z.string() }),
  }),
  'agent.tool.result': z.object({
    call_id: identifier('tc'),
    output: z.string().max(131072),
    is_error: z.boolean(),
  }),
  'agent.escalate': z.object({
    escalation_id: z.string(),
    agent_id: z.string(),
    reason: z.string(),
    tool_name: z.string(),
    args: object,
  }),
  'agent.escalation.result': z.object({
    escalation_id: z.string(),
    approve: z.boolean(),
    reason: z.string(),
  }),
  'agent.artifact': z.object({
    artifact_id: z.string(),
    name: z.string(),
    media_type: z.string(),
    size: nonnegativeInteger,
  }),
  'agent.context.compacting': z.object(compactingFields),
  'agent.context.compacted': z.object({
    new_context: z.string(),
    turn_id: turnId.optional(),
    context_tokens: nonnegativeInteger.optional(),
  }),
  'agent.done': z.object({
    status: z.string(),
    summary: z.string(),
    usage: chatUsageSchema,
    duration_ms: nonnegativeInteger,
  }),
  'agent.failed': z.object({ code: z.string(), message: z.string() }),
  'approval.request': z.object({
    approval_id: z.string(),
    origin_agent_id: z.string(),
    tool_name: z.string(),
    args: object,
    reason: z.string(),
    deadline: z.iso.datetime({ offset: true }),
  }),
  'approval.response': z.object({
    approval_id: z.string(),
    approve: z.boolean(),
    reason: z.string(),
  }),
  'approval.expire': z.object({ approval_id: z.string() }),
  'billing.limit_reached': z.object(billingLimitFields),
  'billing.credit_exhausted': z.object(billingCreditFields),
};

type EventKind = keyof typeof eventDataSchemas;
type Envelope = Omit<z.infer<typeof envelopeSchema>, 'data'>;
type KnownChatEvent = {
  [Kind in EventKind]: Envelope & {
    kind: Kind;
    data: z.infer<(typeof eventDataSchemas)[Kind]>;
  };
}[EventKind];
export type ChatEvent =
  KnownChatEvent | (Envelope & { kind: 'unknown'; data: Record<string, unknown> });

export function parseChatEvent(value: unknown): ChatEvent {
  const result = envelopeSchema.safeParse(value);
  if (!result.success) {
    throw new ChatTransportError('protocol');
  }
  const event = result.data;
  if (!Object.hasOwn(eventDataSchemas, event.type)) {
    if (event.seq === 0) {
      throw new ChatTransportError('protocol');
    }
    const safeData = { ...event.data };
    delete safeData.dictionary_delta;
    return { ...event, kind: 'unknown', data: safeData };
  }
  const kind = event.type as EventKind;
  const data = eventDataSchemas[kind].safeParse(event.data);
  const ping = kind === 'ping';
  const billing = kind === 'billing.limit_reached' || kind === 'billing.credit_exhausted';
  const requiresAgent =
    kind.startsWith('agent.') || kind === 'approval.request' || kind === 'approval.expire';
  if (
    !data.success ||
    (ping
      ? event.seq !== 0 || event.turn_id !== null
      : event.seq === 0 || (!billing && event.turn_id === null)) ||
    (requiresAgent ? event.agent === null : event.agent !== null) ||
    ('turn_id' in event.data && event.data.turn_id !== event.turn_id)
  ) {
    throw new ChatTransportError('protocol');
  }
  return { ...event, kind, data: data.data } as KnownChatEvent;
}
