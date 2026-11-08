import { z } from 'zod';
import type { ChatEvent } from './events';
import { formatUtcDateTime } from '@/lib/format-date';

export const billingEventTypes = ['billing.limit_reached', 'billing.credit_exhausted'] as const;

export type BillingEventType = (typeof billingEventTypes)[number];

export type BillingNoticeScope = 'company' | 'project' | 'api_key';

export type ChatBillingNotice = {
  id: string;
  type: BillingEventType;
  reason: string;
  scope: BillingNoticeScope;
  currency: string;
  resetAt: string | null;
  amount: string | null;
  remaining: string | null;
  turnId: string | null;
};

export const billingReasonSchema = z
  .string()
  .min(1)
  .max(64)
  .refine((value) => value.trim().length > 0);

export const billingCurrencySchema = z.string().regex(/^[A-Z]{3}$/);

const billingMoneySchema = z
  .string()
  .max(31)
  .regex(/^(0|[1-9][0-9]*)(\.[0-9]+)?$/);

const billingResetAtSchema = z.iso.datetime({ offset: true }).max(64);

const billingEventIdSchema = z
  .string()
  .min(1)
  .max(64)
  .regex(/^[a-z]+_[0-7][0-9a-hjkmnp-tv-zA-HJKMNP-TV-Z]{25}$/);

const billingHttpNoticeSchema = z.object({
  id: billingEventIdSchema,
  type: z.enum(billingEventTypes),
  reason: billingReasonSchema,
  scope: z.enum(['company', 'project', 'api_key']),
  currency: billingCurrencySchema,
  reset_at: billingResetAtSchema.optional(),
  amount: billingMoneySchema.optional(),
  remaining: billingMoneySchema.optional(),
});

const billingCreditHttpNoticeSchema = billingHttpNoticeSchema.refine(
  (notice) => notice.scope === 'company',
);

const billingLimitHttpNoticeSchema = billingHttpNoticeSchema.refine(
  (notice) => notice.scope !== 'company',
);

function noticeWithoutAmounts(
  notice: Omit<ChatBillingNotice, 'resetAt' | 'amount' | 'remaining' | 'scope'> & {
    scope: 'company';
  },
): ChatBillingNotice {
  return { ...notice, resetAt: null, amount: null, remaining: null };
}

export function sanitizeBillingNotice(value: unknown): ChatBillingNotice | null {
  const parsed = billingHttpNoticeSchema.safeParse(value);
  if (!parsed.success) {
    return null;
  }
  const notice = parsed.data;
  if (notice.type === 'billing.credit_exhausted') {
    if (!billingCreditHttpNoticeSchema.safeParse(notice).success) {
      return null;
    }
    return noticeWithoutAmounts({
      id: notice.id,
      type: notice.type,
      reason: notice.reason,
      scope: 'company',
      currency: notice.currency,
      turnId: null,
    });
  }
  if (!billingLimitHttpNoticeSchema.safeParse(notice).success) {
    return null;
  }
  return {
    id: notice.id,
    type: notice.type,
    reason: notice.reason,
    scope: notice.scope,
    currency: notice.currency,
    resetAt: notice.reset_at ?? null,
    amount: notice.amount ?? null,
    remaining: notice.remaining ?? null,
    turnId: null,
  };
}

export function billingNoticeFromErrorPayload(value: unknown): ChatBillingNotice | null {
  if (typeof value !== 'object' || value === null) {
    return null;
  }
  const error = (value as { error?: unknown }).error;
  if (typeof error !== 'object' || error === null) {
    return null;
  }
  const details = (error as { details?: unknown }).details;
  if (typeof details !== 'object' || details === null) {
    return null;
  }
  return sanitizeBillingNotice((details as { notice?: unknown }).notice);
}

export function billingNoticeFromChatEvent(event: ChatEvent): ChatBillingNotice | null {
  if (event.kind !== 'billing.limit_reached' && event.kind !== 'billing.credit_exhausted') {
    return null;
  }
  if (event.kind === 'billing.credit_exhausted') {
    return noticeWithoutAmounts({
      id: event.id,
      type: event.kind,
      reason: event.data.reason,
      scope: 'company',
      currency: event.data.currency,
      turnId: event.turn_id,
    });
  }
  return {
    id: event.id,
    type: event.kind,
    reason: event.data.reason,
    scope: event.data.scope,
    currency: event.data.currency,
    resetAt: event.data.reset_at ?? null,
    amount: event.data.amount ?? null,
    remaining: event.data.remaining ?? null,
    turnId: event.turn_id,
  };
}

export function formatBillingAmount(amount: string): string | null {
  if (!billingMoneySchema.safeParse(amount).success) {
    return null;
  }
  const [integerPart = '', fractionPart = ''] = amount.split('.');
  const grouped = integerPart.replace(/\B(?=(\d{3})+(?!\d))/g, '.');
  const fraction = fractionPart.replace(/0+$/, '');
  return fraction === '' ? `${grouped} €` : `${grouped},${fraction} €`;
}

export function formatBillingReset(resetAt: string): string | null {
  if (!billingResetAtSchema.safeParse(resetAt).success) {
    return null;
  }
  return formatUtcDateTime(resetAt);
}
