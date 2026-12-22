import { ApiError } from '@/lib/api/errors';
import type { MoneyLine, UsageReportDay } from '@/lib/overview/schemas';

export const activityMaxWindowDays = 365;

const millisecondsPerDay = 24 * 60 * 60 * 1000;
const maximumDecimalDigits = 4096;

export type ActivityTotals = {
  spend: MoneyLine[];
  invocations: number;
  unknownInvocations: number;
  notSubmittedInvocations: number;
  turns: number;
  mediaSpend: MoneyLine[];
  mediaPricedObservations: number;
  mediaUnknownObservations: number;
  mediaUnknownCurrencyObservations: number;
};

export type ActivityKeySummary = Pick<
  ActivityTotals,
  | 'spend'
  | 'invocations'
  | 'unknownInvocations'
  | 'notSubmittedInvocations'
  | 'turns'
  | 'mediaSpend'
  | 'mediaUnknownCurrencyObservations'
> & {
  apiKeyId: string;
};

export type ActivitySummary = ActivityTotals & {
  byApiKey: ActivityKeySummary[];
};

type Decimal = {
  units: bigint;
  scale: number;
};

type MoneyAccumulator = Map<string, Decimal>;

type TotalsAccumulator = Omit<ActivityTotals, 'spend' | 'mediaSpend'> & {
  spend: MoneyAccumulator;
  mediaSpend: MoneyAccumulator;
};

function calendarDate(value: string): number | null {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) {
    return null;
  }
  const date = new Date(`${value}T00:00:00.000Z`);
  const timestamp = date.getTime();
  return Number.isFinite(timestamp) && date.toISOString().slice(0, 10) === value ? timestamp : null;
}

export function validateActivityWindow(from: string, to: string): boolean {
  const start = calendarDate(from);
  const end = calendarDate(to);
  return (
    start !== null &&
    end !== null &&
    end >= start &&
    (end - start) / millisecondsPerDay < activityMaxWindowDays
  );
}

function decimalAmount(amount: string): Decimal {
  if (amount.length > maximumDecimalDigits || !/^-?\d+(?:\.\d+)?$/.test(amount)) {
    throw new ApiError('server');
  }
  const [whole = '', fractional = ''] = amount.split('.');
  return { units: BigInt(`${whole}${fractional}`), scale: fractional.length };
}

function addMoney(target: MoneyAccumulator, lines: readonly MoneyLine[]): void {
  for (const line of lines) {
    if (line.currency.trim() === '' || line.currency !== line.currency.trim()) {
      throw new ApiError('server');
    }
    const incoming = decimalAmount(line.amount);
    const current = target.get(line.currency);
    if (current === undefined) {
      target.set(line.currency, incoming);
      continue;
    }
    const scale = Math.max(current.scale, incoming.scale);
    target.set(line.currency, {
      units:
        current.units * 10n ** BigInt(scale - current.scale) +
        incoming.units * 10n ** BigInt(scale - incoming.scale),
      scale,
    });
  }
}

function moneyLines(target: MoneyAccumulator): MoneyLine[] {
  return [...target.entries()]
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([currency, decimal]) => {
      const negative = decimal.units < 0n;
      const digits = (negative ? -decimal.units : decimal.units)
        .toString()
        .padStart(decimal.scale + 1, '0');
      const unsigned =
        decimal.scale === 0
          ? digits
          : `${digits.slice(0, -decimal.scale)}.${digits.slice(-decimal.scale)}`;
      return { currency, amount: `${negative ? '-' : ''}${unsigned}` };
    });
}

export function sumActivityMoney(lines: readonly MoneyLine[]): MoneyLine[] {
  const totals: MoneyAccumulator = new Map();
  addMoney(totals, lines);
  return moneyLines(totals);
}

function addCount(current: number, incoming: number): number {
  const total = current + incoming;
  if (incoming < 0 || !Number.isSafeInteger(incoming) || !Number.isSafeInteger(total)) {
    throw new ApiError('server');
  }
  return total;
}

function emptyTotals(): TotalsAccumulator {
  return {
    spend: new Map(),
    invocations: 0,
    unknownInvocations: 0,
    notSubmittedInvocations: 0,
    turns: 0,
    mediaSpend: new Map(),
    mediaPricedObservations: 0,
    mediaUnknownObservations: 0,
    mediaUnknownCurrencyObservations: 0,
  };
}

function finishTotals(totals: TotalsAccumulator): ActivityTotals {
  return {
    ...totals,
    spend: moneyLines(totals.spend),
    mediaSpend: moneyLines(totals.mediaSpend),
  };
}

function keyTotals(keys: Map<string, TotalsAccumulator>, apiKeyId: string): TotalsAccumulator {
  if (apiKeyId.trim() === '') {
    throw new ApiError('server');
  }
  const existing = keys.get(apiKeyId);
  if (existing !== undefined) {
    return existing;
  }
  const created = emptyTotals();
  keys.set(apiKeyId, created);
  return created;
}

export function summarizeActivity(days: readonly UsageReportDay[]): ActivitySummary {
  const totals = emptyTotals();
  const keys = new Map<string, TotalsAccumulator>();

  for (const day of days) {
    addMoney(totals.spend, day.totals);
    totals.invocations = addCount(totals.invocations, day.invocation_count);
    totals.unknownInvocations = addCount(totals.unknownInvocations, day.unknown_invocations);
    totals.notSubmittedInvocations = addCount(
      totals.notSubmittedInvocations,
      day.not_submitted_invocations,
    );
    totals.turns = addCount(totals.turns, day.completion_count);
    addMoney(totals.mediaSpend, day.media.totals);
    totals.mediaPricedObservations = addCount(
      totals.mediaPricedObservations,
      day.media.priced_observations,
    );
    totals.mediaUnknownObservations = addCount(
      totals.mediaUnknownObservations,
      day.media.unknown_observations,
    );
    totals.mediaUnknownCurrencyObservations = addCount(
      totals.mediaUnknownCurrencyObservations,
      day.media.unknown_currency_observations,
    );

    for (const key of day.by_api_key) {
      const target = keyTotals(keys, key.api_key_id);
      addMoney(target.spend, key.totals);
      target.invocations = addCount(target.invocations, key.invocation_count);
      target.unknownInvocations = addCount(target.unknownInvocations, key.unknown_invocations);
      target.notSubmittedInvocations = addCount(
        target.notSubmittedInvocations,
        key.not_submitted_invocations,
      );
      target.turns = addCount(target.turns, key.completion_count);
    }

    for (const key of day.media.by_api_key) {
      const target = keyTotals(keys, key.api_key_id);
      addMoney(target.mediaSpend, key.totals);
      target.mediaUnknownCurrencyObservations = addCount(
        target.mediaUnknownCurrencyObservations,
        key.unknown_currency_observations,
      );
    }
  }

  return {
    ...finishTotals(totals),
    byApiKey: [...keys.entries()]
      .map(([apiKeyId, values]) => ({
        apiKeyId,
        spend: moneyLines(values.spend),
        invocations: values.invocations,
        unknownInvocations: values.unknownInvocations,
        notSubmittedInvocations: values.notSubmittedInvocations,
        turns: values.turns,
        mediaSpend: moneyLines(values.mediaSpend),
        mediaUnknownCurrencyObservations: values.mediaUnknownCurrencyObservations,
      }))
      .sort((left, right) =>
        left.invocations === right.invocations
          ? left.apiKeyId.localeCompare(right.apiKeyId)
          : right.invocations - left.invocations,
      ),
  };
}
