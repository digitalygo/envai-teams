import { describe, expect, it } from 'vitest';
import {
  autoRechargeConsentVersion,
  autoRechargeDisableUpdate,
  autoRechargeFormIssues,
  autoRechargeFormStateFromSettings,
  autoRechargeUpdateBody,
  billingTimezoneOptions,
  emptySpendLimitFormState,
  emptyTopupFormState,
  isAutoRechargeFormDirty,
  isSpendLimitFormDirty,
  paymentMethodConsentVersion,
  resolveConsentVersion,
  spendLimitFormIssues,
  spendLimitFormStateFromSnapshot,
  spendLimitUpdateBody,
  timezoneOptionsWith,
  topupCreditAmount,
  topupFormIssues,
} from '@/lib/billing/form-state';
import { fixtureSpendLimit, fixtureWallet } from './billing-fixtures';

describe('manual top-up form', () => {
  it('requires an amount and accepts cents without the auto minimum', () => {
    expect(topupFormIssues({ creditAmount: '' })).toEqual(['creditAmountRequired']);
    expect(topupFormIssues({ creditAmount: '0.00' })).toEqual([]);
    expect(topupFormIssues({ creditAmount: '0.01' })).toEqual([]);
    expect(topupFormIssues({ creditAmount: '9.99' })).toEqual([]);
    expect(topupFormIssues({ creditAmount: '100,00' })).toEqual([]);
  });

  it('rejects invalid, negative and sub-cent amounts', () => {
    expect(topupFormIssues({ creditAmount: 'abc' })).toEqual(['creditAmountInvalid']);
    expect(topupFormIssues({ creditAmount: '-5.00' })).toEqual(['creditAmountNegative']);
    expect(topupFormIssues({ creditAmount: '0.003' })).toEqual(['creditAmountTooPrecise']);
  });

  it('normalizes the credit amount for the quote request', () => {
    expect(topupCreditAmount({ creditAmount: '100,50' })).toBe('100.500000000000');
    expect(topupCreditAmount({ creditAmount: '0.00' })).toBe('0.000000000000');
    expect(topupCreditAmount({ creditAmount: '0.003' })).toBeNull();
    expect(emptyTopupFormState()).toEqual({ creditAmount: '' });
  });
});

describe('auto recharge form', () => {
  it('enforces the 10 and 5 minimums only when enabled', () => {
    const enabled = { enabled: true, amount: '9.99', threshold: '4.99', consent: true };
    expect(autoRechargeFormIssues(enabled)).toEqual([
      'autoAmountBelowMinimum',
      'autoThresholdBelowMinimum',
    ]);
    expect(
      autoRechargeFormIssues({ enabled: true, amount: '10.00', threshold: '5.00', consent: true }),
    ).toEqual([]);
    expect(
      autoRechargeFormIssues({ enabled: false, amount: '', threshold: '', consent: false }),
    ).toEqual([]);
  });

  it('keeps the explicit consent requirement and cents precision on the amount', () => {
    expect(
      autoRechargeFormIssues({ enabled: true, amount: '10.00', threshold: '5.00', consent: false }),
    ).toEqual(['consentRequired']);
    expect(
      autoRechargeFormIssues({ enabled: true, amount: '10.003', threshold: '5.00', consent: true }),
    ).toEqual(['autoAmountTooPrecise']);
    expect(
      autoRechargeFormIssues({ enabled: true, amount: '', threshold: '', consent: true }),
    ).toEqual(['autoAmountRequired', 'autoThresholdRequired']);
    expect(
      autoRechargeFormIssues({ enabled: true, amount: 'abc', threshold: 'abc', consent: true }),
    ).toEqual(['autoAmountInvalid', 'autoThresholdInvalid']);
  });

  it('builds the update body with normalized strings and the consent version', () => {
    const state = { enabled: true, amount: '25,50', threshold: '5.5', consent: true };
    expect(autoRechargeUpdateBody(state)).toEqual({
      enabled: true,
      amount: '25.500000000000',
      threshold: '5.500000000000',
      consentVersion: autoRechargeConsentVersion,
    });
    expect(
      autoRechargeUpdateBody({ enabled: true, amount: '5.00', threshold: '5.00', consent: true }),
    ).toBeNull();
    expect(
      autoRechargeUpdateBody({ enabled: false, amount: '', threshold: '', consent: false }),
    ).toEqual({
      enabled: false,
      amount: null,
      threshold: null,
      consentVersion: autoRechargeConsentVersion,
    });
  });

  it('uses the server advertised consent version and falls back to the verified constant', () => {
    expect(resolveConsentVersion('2026-09-01')).toBe('2026-09-01');
    expect(resolveConsentVersion(' 2026-09-01 ')).toBe('2026-09-01');
    expect(resolveConsentVersion(null)).toBe(autoRechargeConsentVersion);
    expect(resolveConsentVersion(undefined)).toBe(autoRechargeConsentVersion);
    expect(resolveConsentVersion('')).toBe(autoRechargeConsentVersion);
    expect(resolveConsentVersion('   ')).toBe(autoRechargeConsentVersion);
    expect(
      autoRechargeUpdateBody(
        { enabled: true, amount: '25.50', threshold: '5.5', consent: true },
        '2026-09-01',
      ),
    ).toEqual({
      enabled: true,
      amount: '25.500000000000',
      threshold: '5.500000000000',
      consentVersion: '2026-09-01',
    });
    expect(
      autoRechargeUpdateBody(
        { enabled: true, amount: '25.50', threshold: '5.5', consent: true },
        '   ',
      ),
    ).toEqual({
      enabled: true,
      amount: '25.500000000000',
      threshold: '5.500000000000',
      consentVersion: autoRechargeConsentVersion,
    });
  });

  it('builds the always-available disable update without consent or minimums', () => {
    expect(autoRechargeDisableUpdate('2026-09-01')).toEqual({
      enabled: false,
      amount: null,
      threshold: null,
      consentVersion: '2026-09-01',
    });
    expect(autoRechargeDisableUpdate(null)).toEqual({
      enabled: false,
      amount: null,
      threshold: null,
      consentVersion: autoRechargeConsentVersion,
    });
    expect(autoRechargeDisableUpdate()).toEqual({
      enabled: false,
      amount: null,
      threshold: null,
      consentVersion: autoRechargeConsentVersion,
    });
  });

  it('tracks drafts from the current settings', () => {
    const initial = autoRechargeFormStateFromSettings(fixtureWallet.auto_recharge);
    expect(initial).toEqual({
      enabled: false,
      amount: '10',
      threshold: '5',
      consent: false,
    });
    expect(isAutoRechargeFormDirty(initial, initial)).toBe(false);
    expect(isAutoRechargeFormDirty({ ...initial, amount: '11' }, initial)).toBe(true);
    expect(paymentMethodConsentVersion).toBe('2026-10-30');
  });
});

describe('spend limit form', () => {
  it('distinguishes an absent cap from an explicit zero cap', () => {
    expect(spendLimitUpdateBody(emptySpendLimitFormState())).toEqual({
      amount: null,
      reset: null,
    });
    expect(spendLimitUpdateBody({ ...emptySpendLimitFormState(), amount: '0' })).toEqual({
      amount: '0.000000000000',
      reset: null,
    });
  });

  it('supports exact twelve digit amounts including sub-cent values', () => {
    expect(spendLimitFormIssues({ ...emptySpendLimitFormState(), amount: '0.003' })).toEqual([]);
    expect(spendLimitUpdateBody({ ...emptySpendLimitFormState(), amount: '0.003' })).toEqual({
      amount: '0.003000000000',
      reset: null,
    });
    expect(spendLimitFormIssues({ ...emptySpendLimitFormState(), amount: '-1.00' })).toEqual([
      'limitAmountNegative',
    ]);
    expect(spendLimitFormIssues({ ...emptySpendLimitFormState(), amount: 'abc' })).toEqual([
      'limitAmountInvalid',
    ]);
    expect(
      spendLimitFormIssues({ ...emptySpendLimitFormState(), amount: '0.0000000000001' }),
    ).toEqual(['limitAmountInvalid']);
  });

  it('validates the calendar reset fields', () => {
    const calendar = {
      ...emptySpendLimitFormState(),
      resetMode: 'calendar' as const,
      every: '0',
      anchorAt: '',
      timezone: 'Mars/Olympus',
    };
    expect(spendLimitFormIssues(calendar)).toEqual([
      'limitEveryInvalid',
      'limitAnchorRequired',
      'limitTimezoneInvalid',
    ]);
    expect(
      spendLimitUpdateBody({
        ...calendar,
        every: '2',
        anchorAt: '2026-11-01T00:00',
        timezone: 'Europe/Rome',
      }),
    ).toEqual({
      amount: null,
      reset: {
        unit: 'day',
        every: 2,
        anchor_at: '2026-11-01T00:00:00Z',
        timezone: 'Europe/Rome',
      },
    });
  });

  it('keeps lifetime reset and builds state from the server snapshot', () => {
    const lifetime = fixtureSpendLimit({ amount: '0.003000000000', reset: null });
    const state = spendLimitFormStateFromSnapshot(lifetime);
    expect(state.amount).toBe('0.003');
    expect(state.resetMode).toBe('none');
    expect(spendLimitUpdateBody(state)).toEqual({ amount: '0.003000000000', reset: null });

    const scheduled = spendLimitFormStateFromSnapshot(fixtureSpendLimit());
    expect(scheduled.resetMode).toBe('calendar');
    expect(scheduled.unit).toBe('day');
    expect(scheduled.every).toBe('1');
    expect(scheduled.anchorAt).toBe('2026-10-29T00:00');
    expect(scheduled.timezone).toBe('Europe/Rome');
  });

  it('tracks dirty drafts and resets cleanly', () => {
    const initial = spendLimitFormStateFromSnapshot(fixtureSpendLimit());
    expect(isSpendLimitFormDirty(initial, initial)).toBe(false);
    expect(isSpendLimitFormDirty({ ...initial, amount: '60' }, initial)).toBe(true);
    expect(isSpendLimitFormDirty({ ...initial, resetMode: 'none' }, initial)).toBe(true);
    expect(isSpendLimitFormDirty(emptySpendLimitFormState(), emptySpendLimitFormState())).toBe(
      false,
    );
  });

  it('offers a stable timezone list with the current value preserved', () => {
    expect(billingTimezoneOptions).toContain('Europe/Rome');
    expect(timezoneOptionsWith('Europe/Rome')).toEqual([...billingTimezoneOptions]);
    expect(timezoneOptionsWith('Indian/Maldives')[0]).toBe('Indian/Maldives');
  });
});
