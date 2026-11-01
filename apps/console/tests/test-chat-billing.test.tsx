import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ChatBillingNoticeBanner } from '@/components/test-chat/chat-billing-banner';
import {
  billingNoticeFromChatEvent,
  billingNoticeFromErrorPayload,
  formatBillingAmount,
  formatBillingReset,
  sanitizeBillingNotice,
  type ChatBillingNotice,
} from '@/lib/test-chat/billing';
import { parseChatEvent } from '@/lib/test-chat/events';
import { messages } from '@/i18n/messages';
import { renderWithProviders } from './helpers';

const copy = messages.testChat.billing;
const chatId = 'cht_00000000000000000000000001';
const turnId = 'cmpl_00000000000000000000000001';

function notice(overrides: Partial<ChatBillingNotice> = {}): ChatBillingNotice {
  return {
    id: 'evt_00000000000000000000000090',
    type: 'billing.credit_exhausted',
    reason: 'credit_exhausted',
    scope: 'company',
    currency: 'EUR',
    resetAt: null,
    amount: null,
    remaining: null,
    turnId: null,
    ...overrides,
  };
}

describe('billing money and reset formatting', () => {
  it('formats exact decimal amounts without floats and keeps tiny sub-cents', () => {
    expect(formatBillingAmount('0')).toBe('0 €');
    expect(formatBillingAmount('0.003')).toBe('0,003 €');
    expect(formatBillingAmount('12.500000000000')).toBe('12,5 €');
    expect(formatBillingAmount('0.000000000001')).toBe('0,000000000001 €');
    expect(formatBillingAmount('1234.5')).toBe('1.234,5 €');
    expect(formatBillingAmount('100')).toBe('100 €');
    expect(formatBillingAmount('NaN')).toBeNull();
    expect(formatBillingAmount('-1')).toBeNull();
    expect(formatBillingAmount('1e3')).toBeNull();
    expect(formatBillingAmount('01.5')).toBeNull();
    expect(formatBillingAmount('1'.repeat(32))).toBeNull();
  });

  it('formats a valid reset date in UTC and rejects meaningless values', () => {
    expect(formatBillingReset('2026-11-01T00:00:00Z')).toBe('1 nov 2026, 00:00');
    expect(formatBillingReset('tomorrow')).toBeNull();
  });
});

describe('billing notice sanitization', () => {
  it('keeps the bounded domain notice and drops unknown metadata', () => {
    expect(
      sanitizeBillingNotice({
        id: 'evt_00000000000000000000000090',
        type: 'billing.credit_exhausted',
        reason: 'financial_review_required',
        scope: 'company',
        currency: 'EUR',
        internal_id: 'secret-internal-reference',
      }),
    ).toEqual(notice({ reason: 'financial_review_required' }));
    expect(
      billingNoticeFromErrorPayload({
        error: {
          type: 'billing_error',
          code: 'billing_wallet_insufficient',
          details: { notice: { id: 'evt_00000000000000000000000091', type: 'nonsense' } },
        },
      }),
    ).toBeNull();
    expect(billingNoticeFromErrorPayload(null)).toBeNull();
    expect(
      billingNoticeFromErrorPayload({
        error: { details: null },
      }),
    ).toBeNull();
  });

  it('never keeps company amounts and rejects scope mismatches', () => {
    const company = sanitizeBillingNotice({
      id: 'evt_00000000000000000000000090',
      type: 'billing.credit_exhausted',
      reason: 'credit_exhausted',
      scope: 'company',
      currency: 'EUR',
      amount: '5.000000000000',
      remaining: '4',
      reset_at: '2026-11-01T00:00:00Z',
    });
    expect(company).toMatchObject({ scope: 'company', amount: null, remaining: null });
    expect(
      sanitizeBillingNotice({
        id: 'evt_00000000000000000000000090',
        type: 'billing.limit_reached',
        reason: 'limit_reached',
        scope: 'company',
        currency: 'EUR',
      }),
    ).toBeNull();
    expect(
      sanitizeBillingNotice({
        id: 'evt_00000000000000000000000090',
        type: 'billing.credit_exhausted',
        reason: 'credit_exhausted',
        scope: 'project',
        currency: 'EUR',
      }),
    ).toBeNull();
  });

  it('builds the notice from a stream event with the durable event id and turn binding', () => {
    const streamNotice = billingNoticeFromChatEvent(
      parseChatEvent({
        v: 3,
        id: 'evt_00000000000000000000000092',
        seq: 3,
        ts: '2026-10-30T06:00:00Z',
        chat_id: chatId,
        turn_id: turnId,
        agent: null,
        type: 'billing.limit_reached',
        data: {
          reason: 'limit_insufficient',
          scope: 'api_key',
          currency: 'EUR',
          reset_at: null,
          amount: '10',
          remaining: '0.003',
        },
      }),
    );
    expect(streamNotice).toEqual(
      notice({
        id: 'evt_00000000000000000000000092',
        type: 'billing.limit_reached',
        reason: 'limit_insufficient',
        scope: 'api_key',
        amount: '10',
        remaining: '0.003',
        turnId,
      }),
    );
    expect(
      billingNoticeFromChatEvent(
        parseChatEvent({
          v: 3,
          id: 'evt_00000000000000000000000001',
          seq: 0,
          ts: '2026-10-30T06:00:00Z',
          chat_id: chatId,
          turn_id: null,
          agent: null,
          type: 'ping',
          data: {},
        }),
      ),
    ).toBeNull();
  });
});

describe('chat billing notice banner', () => {
  it('distinguishes company credit exhaustion from a project cap with amounts and reset', () => {
    renderWithProviders(
      <ChatBillingNoticeBanner
        notice={notice({
          type: 'billing.limit_reached',
          reason: 'limit_reached',
          scope: 'project',
          amount: '12.500000000000',
          remaining: '0',
          resetAt: '2026-11-01T00:00:00Z',
        })}
      />,
    );
    const banner = screen.getByRole('status');
    expect(banner).toHaveTextContent(copy.reasons.limit_reached.title);
    expect(banner).toHaveTextContent(
      copy.reasons.limit_reached.body.replace('{scope}', copy.scope.project),
    );
    expect(banner).toHaveTextContent(copy.limitAmount.replace('{amount}', '12,5 €'));
    expect(banner).toHaveTextContent(copy.limitRemaining.replace('{remaining}', '0 €'));
    expect(banner).toHaveTextContent(copy.resetAt.replace('{reset}', '1 nov 2026, 00:00'));
    expect(banner).toHaveTextContent(copy.action.project);
    expect(banner).toHaveTextContent(copy.manualResend);
  });

  it('never claims a zero balance for reserved or insufficient funds and hides amounts for company notices', () => {
    renderWithProviders(<ChatBillingNoticeBanner notice={notice({ reason: 'credit_reserved' })} />);
    const banner = screen.getByRole('status');
    expect(banner).toHaveTextContent(copy.reasons.credit_reserved.title);
    expect(banner).toHaveTextContent(
      copy.reasons.credit_reserved.body.replace('{scope}', copy.scope.company),
    );
    expect(banner).toHaveTextContent(copy.action.company);
    expect(banner.textContent).not.toContain('€');
  });

  it('treats a missing reset date as no automatic reset and never implies tomorrow', () => {
    renderWithProviders(
      <ChatBillingNoticeBanner
        notice={notice({
          type: 'billing.limit_reached',
          reason: 'limit_reached',
          scope: 'project',
        })}
      />,
    );
    const banner = screen.getByRole('status');
    expect(banner).toHaveTextContent(copy.resetNone);
    expect(banner.textContent).not.toContain('domani');
  });

  it('renders unknown reasons through the fallback copy without exposing the raw reason code', () => {
    renderWithProviders(
      <ChatBillingNoticeBanner notice={notice({ reason: 'unannounced_internal_state' })} />,
    );
    const banner = screen.getByRole('status');
    expect(banner).toHaveTextContent(copy.reasons.unknown.title);
    expect(banner.textContent).not.toContain('unannounced_internal_state');
    expect(banner).toHaveAttribute('aria-live', 'polite');
  });

  it('requires an administrative action for financial review without asking for bank data', () => {
    renderWithProviders(
      <ChatBillingNoticeBanner notice={notice({ reason: 'financial_review_required' })} />,
    );
    const banner = screen.getByRole('status');
    expect(banner).toHaveTextContent(copy.reasons.financial_review_required.title);
    expect(banner.textContent).not.toContain('IBAN');
    expect(banner.querySelector('input')).toBeNull();
  });
});
