import {
  isCentsPrecision,
  isMoneyInput,
  moneyCompare,
  moneyInputFromAmount,
  parseMoneyInput,
} from './money';
import type { AutoRecharge, SpendLimit } from './schemas';

export const autoRechargeConsentVersion = '2026-10-30';
export const paymentMethodConsentVersion = '2026-10-30';

export function resolveConsentVersion(advertised: string | null | undefined): string {
  const candidate = typeof advertised === 'string' ? advertised.trim() : '';
  return candidate === '' ? autoRechargeConsentVersion : candidate;
}

export const autoRechargeMinimumAmount = '10.000000000000';
export const autoRechargeMinimumThreshold = '5.000000000000';

export const billingTimezoneOptions: readonly string[] = [
  'UTC',
  'Europe/Rome',
  'Europe/London',
  'Europe/Berlin',
  'Europe/Madrid',
  'Europe/Paris',
  'America/New_York',
  'America/Los_Angeles',
  'Asia/Tokyo',
  'Australia/Sydney',
];

export type TopupFormState = {
  creditAmount: string;
};

export type TopupFormIssue =
  | 'creditAmountRequired'
  | 'creditAmountInvalid'
  | 'creditAmountTooPrecise'
  | 'creditAmountNegative';

export function emptyTopupFormState(): TopupFormState {
  return { creditAmount: '' };
}

export function topupFormIssues(state: TopupFormState): TopupFormIssue[] {
  const raw = state.creditAmount.trim();
  if (raw === '') {
    return ['creditAmountRequired'];
  }
  const normalizedInput = raw.replace(',', '.');
  if (!isMoneyInput(normalizedInput)) {
    return ['creditAmountInvalid'];
  }
  if (!isCentsPrecision(normalizedInput)) {
    return ['creditAmountTooPrecise'];
  }
  const normalized = parseMoneyInput(raw);
  if (normalized === null) {
    return ['creditAmountInvalid'];
  }
  if (moneyCompare(normalized, '0.000000000000') < 0) {
    return ['creditAmountNegative'];
  }
  return [];
}

export function topupCreditAmount(state: TopupFormState): string | null {
  if (topupFormIssues(state).length > 0) {
    return null;
  }
  return parseMoneyInput(state.creditAmount);
}

export type AutoRechargeFormState = {
  enabled: boolean;
  amount: string;
  threshold: string;
  consent: boolean;
};

export type AutoRechargeFormIssue =
  | 'autoAmountRequired'
  | 'autoAmountInvalid'
  | 'autoAmountTooPrecise'
  | 'autoAmountBelowMinimum'
  | 'autoThresholdRequired'
  | 'autoThresholdInvalid'
  | 'autoThresholdBelowMinimum'
  | 'consentRequired';

export function autoRechargeFormStateFromSettings(settings: AutoRecharge): AutoRechargeFormState {
  return {
    enabled: settings.enabled,
    amount: moneyInputFromAmount(settings.amount),
    threshold: moneyInputFromAmount(settings.threshold),
    consent: false,
  };
}

export function isAutoRechargeFormDirty(
  state: AutoRechargeFormState,
  initial: AutoRechargeFormState,
): boolean {
  return (
    state.enabled !== initial.enabled ||
    state.amount !== initial.amount ||
    state.threshold !== initial.threshold ||
    state.consent !== initial.consent
  );
}

export function autoRechargeFormIssues(state: AutoRechargeFormState): AutoRechargeFormIssue[] {
  if (!state.enabled) {
    return [];
  }
  const issues: AutoRechargeFormIssue[] = [];
  const rawAmount = state.amount.trim().replace(',', '.');
  if (rawAmount === '') {
    issues.push('autoAmountRequired');
  } else if (!isMoneyInput(rawAmount)) {
    issues.push('autoAmountInvalid');
  } else if (!isCentsPrecision(rawAmount)) {
    issues.push('autoAmountTooPrecise');
  } else {
    const normalizedAmount = parseMoneyInput(state.amount);
    if (normalizedAmount === null) {
      issues.push('autoAmountInvalid');
    } else if (moneyCompare(normalizedAmount, autoRechargeMinimumAmount) < 0) {
      issues.push('autoAmountBelowMinimum');
    }
  }
  const rawThreshold = state.threshold.trim().replace(',', '.');
  if (rawThreshold === '') {
    issues.push('autoThresholdRequired');
  } else if (!isMoneyInput(rawThreshold)) {
    issues.push('autoThresholdInvalid');
  } else {
    const normalizedThreshold = parseMoneyInput(state.threshold);
    if (normalizedThreshold === null) {
      issues.push('autoThresholdInvalid');
    } else if (moneyCompare(normalizedThreshold, autoRechargeMinimumThreshold) < 0) {
      issues.push('autoThresholdBelowMinimum');
    }
  }
  if (!state.consent) {
    issues.push('consentRequired');
  }
  return issues;
}

export type AutoRechargeUpdateBody = {
  enabled: boolean;
  amount: string | null;
  threshold: string | null;
  consentVersion: string;
};

export function autoRechargeUpdateBody(
  state: AutoRechargeFormState,
  advertisedConsentVersion?: string | null,
): AutoRechargeUpdateBody | null {
  const consentVersion = resolveConsentVersion(advertisedConsentVersion);
  if (autoRechargeFormIssues(state).length > 0) {
    return null;
  }
  if (!state.enabled) {
    return {
      enabled: false,
      amount: null,
      threshold: null,
      consentVersion,
    };
  }
  return {
    enabled: true,
    amount: parseMoneyInput(state.amount),
    threshold: parseMoneyInput(state.threshold),
    consentVersion,
  };
}

export function autoRechargeDisableUpdate(
  advertisedConsentVersion?: string | null,
): AutoRechargeUpdateBody {
  return {
    enabled: false,
    amount: null,
    threshold: null,
    consentVersion: resolveConsentVersion(advertisedConsentVersion),
  };
}

export type SpendLimitResetMode = 'none' | 'calendar';

export type SpendLimitFormState = {
  amount: string;
  resetMode: SpendLimitResetMode;
  unit: 'hour' | 'day' | 'week' | 'month';
  every: string;
  anchorAt: string;
  timezone: string;
};

export type SpendLimitFormIssue =
  | 'limitAmountInvalid'
  | 'limitAmountNegative'
  | 'limitEveryInvalid'
  | 'limitAnchorRequired'
  | 'limitTimezoneInvalid';

export function emptySpendLimitFormState(): SpendLimitFormState {
  return {
    amount: '',
    resetMode: 'none',
    unit: 'day',
    every: '1',
    anchorAt: '',
    timezone: 'UTC',
  };
}

export function spendLimitFormStateFromSnapshot(limit: SpendLimit): SpendLimitFormState {
  const reset = limit.reset;
  return {
    amount: limit.amount === null ? '' : moneyInputFromAmount(limit.amount),
    resetMode: reset === null ? 'none' : 'calendar',
    unit: reset?.unit ?? 'day',
    every: reset === null ? '1' : String(reset.every),
    anchorAt: reset === null ? '' : reset.anchor_at.slice(0, 16),
    timezone: reset === null ? 'UTC' : reset.timezone,
  };
}

export function timezoneOptionsWith(current: string): string[] {
  return billingTimezoneOptions.includes(current)
    ? [...billingTimezoneOptions]
    : [current, ...billingTimezoneOptions];
}

export function isSpendLimitFormDirty(
  state: SpendLimitFormState,
  initial: SpendLimitFormState,
): boolean {
  return (
    state.amount !== initial.amount ||
    state.resetMode !== initial.resetMode ||
    state.unit !== initial.unit ||
    state.every !== initial.every ||
    state.anchorAt !== initial.anchorAt ||
    state.timezone !== initial.timezone
  );
}

export function spendLimitFormIssues(state: SpendLimitFormState): SpendLimitFormIssue[] {
  const issues: SpendLimitFormIssue[] = [];
  const rawAmount = state.amount.trim().replace(',', '.');
  if (rawAmount !== '') {
    if (!isMoneyInput(rawAmount)) {
      issues.push('limitAmountInvalid');
    } else {
      const normalizedAmount = parseMoneyInput(state.amount);
      if (normalizedAmount === null) {
        issues.push('limitAmountInvalid');
      } else if (moneyCompare(normalizedAmount, '0.000000000000') < 0) {
        issues.push('limitAmountNegative');
      }
    }
  }
  if (state.resetMode === 'calendar') {
    const every = Number(state.every);
    if (!Number.isInteger(every) || every < 1) {
      issues.push('limitEveryInvalid');
    }
    if (state.anchorAt.trim() === '') {
      issues.push('limitAnchorRequired');
    }
    if (!billingTimezoneOptions.includes(state.timezone)) {
      issues.push('limitTimezoneInvalid');
    }
  }
  return issues;
}

export type SpendLimitUpdateBody = {
  amount: string | null;
  reset: {
    unit: 'hour' | 'day' | 'week' | 'month';
    every: number;
    anchor_at: string;
    timezone: string;
  } | null;
};

export function spendLimitUpdateBody(state: SpendLimitFormState): SpendLimitUpdateBody | null {
  if (spendLimitFormIssues(state).length > 0) {
    return null;
  }
  const amount = state.amount.trim() === '' ? null : parseMoneyInput(state.amount);
  if (state.resetMode === 'none') {
    return { amount, reset: null };
  }
  return {
    amount,
    reset: {
      unit: state.unit,
      every: Number(state.every),
      anchor_at: `${state.anchorAt.trim()}:00Z`,
      timezone: state.timezone,
    },
  };
}
