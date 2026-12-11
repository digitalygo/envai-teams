import { describe, expect, it } from 'vitest';
import {
  autoRechargeBodySchema,
  autoRechargeSchema,
  moneyAmountSchema,
  spendLimitBodySchema,
  spendLimitSchema,
  topupBodySchema,
  topupQuoteBodySchema,
  transactionSchema,
  walletSchema,
} from '@/lib/billing/schemas';
import {
  fixtureSpendLimit,
  fixtureTopupTransaction,
  fixtureWallet,
  tinyWallet,
} from './billing-fixtures';

describe('money schemas', () => {
  it('keeps money as strings and rejects json floats', () => {
    expect(moneyAmountSchema.safeParse('0.003000000000').success).toBe(true);
    expect(moneyAmountSchema.safeParse(0.003).success).toBe(false);
    expect(moneyAmountSchema.safeParse('1e-3').success).toBe(false);
    expect(moneyAmountSchema.safeParse('100').success).toBe(false);
    expect(topupQuoteBodySchema.safeParse({ credit_amount: 100 }).success).toBe(false);
  });

  it('rejects absent or malformed amounts instead of coercing them', () => {
    expect(moneyAmountSchema.safeParse(null).success).toBe(false);
    expect(moneyAmountSchema.safeParse(undefined).success).toBe(false);
    expect(moneyAmountSchema.safeParse('').success).toBe(false);
  });
});

describe('wallet schema', () => {
  it('accepts the enabled wallet with twelve digit strings and tiny amounts', () => {
    expect(walletSchema.safeParse(fixtureWallet).success).toBe(true);
    expect(walletSchema.safeParse(tinyWallet).success).toBe(true);
  });

  it('accepts the disabled capability with null money fields', () => {
    const disabled = {
      ...fixtureWallet,
      balance: null,
      reserved: null,
      available: null,
      enabled: false,
      capability: { configured: false, reason: 'billing_disabled', version: 'billing-v1' },
    };
    expect(walletSchema.safeParse(disabled).success).toBe(true);
  });

  it('rejects float money and unknown currencies', () => {
    expect(walletSchema.safeParse({ ...fixtureWallet, balance: 1234.56 }).success).toBe(false);
    expect(walletSchema.safeParse({ ...fixtureWallet, currency: 'USD' }).success).toBe(false);
    expect(
      walletSchema.safeParse({
        ...fixtureWallet,
        auto_recharge: { ...fixtureWallet.auto_recharge, state: 'exploded' },
      }).success,
    ).toBe(false);
  });

  it('reads the financial review state as optional safe fields', () => {
    const normal = walletSchema.parse(fixtureWallet);
    expect(normal.financial_state).toBe('normal');
    expect(normal.financial_review_reason).toBeNull();

    const legacy = { ...fixtureWallet };
    delete legacy.financial_state;
    delete legacy.financial_review_reason;
    expect(walletSchema.safeParse(legacy).success).toBe(true);
    expect(walletSchema.parse(legacy).financial_state).toBeUndefined();

    const review = walletSchema.parse({
      ...fixtureWallet,
      financial_state: 'review_required',
      financial_review_reason: 'refund_partial',
    });
    expect(review.financial_state).toBe('review_required');
    expect(review.financial_review_reason).toBe('refund_partial');

    const unknownReason = walletSchema.parse({
      ...fixtureWallet,
      financial_state: 'review_required',
      financial_review_reason: 'motivo_sconosciuto_42',
    });
    expect(unknownReason.financial_review_reason).toBe('motivo_sconosciuto_42');

    const capabilityNulls = walletSchema.parse({
      ...fixtureWallet,
      financial_state: null,
      financial_review_reason: null,
    });
    expect(capabilityNulls.financial_state).toBeNull();
  });

  it('rejects unknown financial states and unsafe review reasons', () => {
    expect(walletSchema.safeParse({ ...fixtureWallet, financial_state: 'closed' }).success).toBe(
      false,
    );
    expect(walletSchema.safeParse({ ...fixtureWallet, financial_state: true }).success).toBe(false);
    expect(
      walletSchema.safeParse({
        ...fixtureWallet,
        financial_state: 'review_required',
        financial_review_reason: '',
      }).success,
    ).toBe(false);
    expect(
      walletSchema.safeParse({
        ...fixtureWallet,
        financial_state: 'review_required',
        financial_review_reason: 'x'.repeat(81),
      }).success,
    ).toBe(false);
    expect(
      walletSchema.safeParse({
        ...fixtureWallet,
        financial_state: 'review_required',
        financial_review_reason: 42,
      }).success,
    ).toBe(false);
  });
});

describe('spend limit schema', () => {
  it('distinguishes a zero cap from an absent cap', () => {
    const absent = fixtureSpendLimit({ amount: null });
    const zero = fixtureSpendLimit({ amount: '0.000000000000' });
    expect(spendLimitSchema.safeParse(absent).success).toBe(true);
    expect(spendLimitSchema.safeParse(zero).success).toBe(true);
    expect(spendLimitSchema.parse(absent).amount).toBeNull();
    expect(spendLimitSchema.parse(zero).amount).toBe('0.000000000000');
  });

  it('keeps null reset as lifetime and validates calendar resets', () => {
    const lifetime = fixtureSpendLimit({ reset: null });
    expect(spendLimitSchema.safeParse(lifetime).success).toBe(true);
    expect(spendLimitSchema.parse(lifetime).reset).toBeNull();
    expect(
      spendLimitSchema.safeParse(
        fixtureSpendLimit({
          reset: {
            unit: 'fortnight' as unknown as 'day',
            every: 1,
            anchor_at: '2026-10-29',
            timezone: 'UTC',
          },
        }),
      ).success,
    ).toBe(false);
    expect(
      spendLimitSchema.safeParse(
        fixtureSpendLimit({
          reset: { unit: 'day', every: 0, anchor_at: '2026-10-29', timezone: 'UTC' },
        }),
      ).success,
    ).toBe(false);
  });

  it('requires present amount and reset keys in update bodies', () => {
    expect(spendLimitBodySchema.safeParse({ amount: null, reset: null }).success).toBe(true);
    expect(spendLimitBodySchema.safeParse({ amount: '0.003', reset: null }).success).toBe(true);
    expect(spendLimitBodySchema.safeParse({ amount: '0.003' }).success).toBe(false);
    expect(spendLimitBodySchema.safeParse({ reset: null }).success).toBe(false);
  });
});

describe('top-up and auto recharge bodies', () => {
  it('validates quote and top-up bodies as string decimals', () => {
    expect(topupQuoteBodySchema.safeParse({ credit_amount: '100.00' }).success).toBe(true);
    expect(topupQuoteBodySchema.safeParse({ credit_amount: '100.005' }).success).toBe(true);
    expect(topupQuoteBodySchema.safeParse({ credit_amount: '100,00' }).success).toBe(false);
    expect(
      topupBodySchema.safeParse({ credit_amount: '100.00', quote_version: 'quote-v1' }).success,
    ).toBe(true);
    expect(topupBodySchema.safeParse({ credit_amount: '100.00' }).success).toBe(false);
  });

  it('validates the auto recharge update body strictly', () => {
    expect(
      autoRechargeBodySchema.safeParse({
        enabled: true,
        amount: '10.00',
        threshold: '5.00',
        consent_version: '2026-10-30',
      }).success,
    ).toBe(true);
    expect(
      autoRechargeBodySchema.safeParse({
        enabled: true,
        amount: '10.00',
        threshold: '5.00',
        consent_version: '2026-10-30',
        extra: true,
      }).success,
    ).toBe(false);
    expect(
      autoRechargeBodySchema.safeParse({
        enabled: true,
        amount: 10,
        threshold: '5.00',
        consent_version: '2026-10-30',
      }).success,
    ).toBe(false);
    expect(autoRechargeSchema.safeParse(fixtureWallet.auto_recharge).success).toBe(true);
  });
});

describe('transaction schema', () => {
  it('reads top-up rows with nominal credit and final amounts as strings', () => {
    const parsed = transactionSchema.safeParse(fixtureTopupTransaction);
    expect(parsed.success).toBe(true);
    expect(
      transactionSchema.safeParse({ ...fixtureTopupTransaction, amount: -0.003 }).success,
    ).toBe(false);
    expect(
      transactionSchema.safeParse({ ...fixtureTopupTransaction, kind: 'mystery' }).success,
    ).toBe(false);
  });
});
