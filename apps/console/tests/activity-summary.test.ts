import { describe, expect, it } from 'vitest';
import {
  activityMaxWindowDays,
  summarizeActivity,
  validateActivityWindow,
} from '@/lib/activity/summary';
import { ApiError } from '@/lib/api/errors';
import type { UsageKeyBreakdown, UsageReportDay } from '@/lib/overview/schemas';
import { usageDay } from './overview-fixtures';

function usageKey(overrides: Partial<UsageKeyBreakdown> = {}): UsageKeyBreakdown {
  return {
    api_key_id: 'key-a',
    totals: [],
    invocation_count: 0,
    unknown_invocations: 0,
    not_submitted_invocations: 0,
    completion_count: 0,
    unknown_currency_observations: 0,
    ...overrides,
  };
}

describe('activity calendar windows', () => {
  it.each([
    ['2026-10-23', '2026-10-23'],
    ['2026-01-01', '2026-12-31'],
    ['2024-01-01', '2024-03-30'],
    ['2024-02-29', '2024-03-01'],
    ['2026-12-31', '2027-01-01'],
    ['2026-03-08', '2026-06-05'],
  ])('accepts inclusive UTC calendar dates %s through %s', (from, to) => {
    expect(validateActivityWindow(from, to)).toBe(true);
    expect(activityMaxWindowDays).toBe(365);
  });

  it.each([
    ['2026-01-01', '2027-01-01'],
    ['2024-01-01', '2024-12-31'],
    ['2026-10-24', '2026-10-23'],
    ['2026-02-29', '2026-03-01'],
    ['2026-02-28', '2026-02-29'],
    ['2026-04-31', '2026-05-01'],
    ['2026-13-01', '2026-13-02'],
    ['2026-00-01', '2026-01-01'],
    ['2026-01-00', '2026-01-01'],
    ['2026-1-01', '2026-01-02'],
    ['2026-01-01T00:00:00Z', '2026-01-02'],
    ['', '2026-01-02'],
    ['2026-01-01', ''],
    ['not a date', 'not a date'],
  ])('rejects invalid or overlong windows %s through %s', (from, to) => {
    expect(validateActivityWindow(from, to)).toBe(false);
  });
});

describe('exact activity aggregation', () => {
  it('returns zero counts without invented zero-priced money for an empty report', () => {
    expect(summarizeActivity([])).toEqual({
      spend: [],
      invocations: 0,
      unknownInvocations: 0,
      notSubmittedInvocations: 0,
      turns: 0,
      mediaSpend: [],
      mediaPricedObservations: 0,
      mediaUnknownObservations: 0,
      mediaUnknownCurrencyObservations: 0,
      byApiKey: [],
    });
    expect(summarizeActivity([usageDay(), usageDay()])).toEqual(summarizeActivity([]));
  });

  it('sums duplicate currencies and mixed scales without conversion or floating point', () => {
    const summary = summarizeActivity([
      usageDay({
        totals: [
          { currency: 'USD', amount: '9007199254740993.000000000001' },
          { currency: 'EUR', amount: '0.1' },
          { currency: 'EUR', amount: '0.20' },
          { currency: 'JPY', amount: '123' },
        ],
      }),
      usageDay({
        totals: [
          { currency: 'USD', amount: '0.000000000009' },
          { currency: 'EUR', amount: '1.234567890123456789' },
          { currency: 'JPY', amount: '4' },
          { currency: 'XXX', amount: '5.00' },
        ],
      }),
    ]);

    expect(summary.spend).toEqual([
      { currency: 'EUR', amount: '1.534567890123456789' },
      { currency: 'JPY', amount: '127' },
      { currency: 'USD', amount: '9007199254740993.000000000010' },
      { currency: 'XXX', amount: '5.00' },
    ]);
  });

  it('preserves fine precision, negative adjustments and canonical zero signs', () => {
    const tiny = `0.${'0'.repeat(100)}1`;
    const summary = summarizeActivity([
      usageDay({
        totals: [
          { currency: 'USD', amount: tiny },
          { currency: 'USD', amount: tiny },
          { currency: 'EUR', amount: '-1.3' },
          { currency: 'EUR', amount: '0.05' },
          { currency: 'JPY', amount: '-0.000' },
          { currency: 'GBP', amount: '-2.00' },
          { currency: 'GBP', amount: '2' },
        ],
      }),
    ]);
    expect(summary.spend).toEqual([
      { currency: 'EUR', amount: '-1.25' },
      { currency: 'GBP', amount: '0.00' },
      { currency: 'JPY', amount: '0.000' },
      { currency: 'USD', amount: `0.${'0'.repeat(100)}2` },
    ]);
  });

  it('accepts large exact amounts without numeric overflow', () => {
    const huge = '9'.repeat(1000);
    const summary = summarizeActivity([
      usageDay({
        totals: [
          { currency: 'USD', amount: huge },
          { currency: 'USD', amount: '1' },
        ],
      }),
    ]);
    expect(summary.spend).toEqual([{ currency: 'USD', amount: `1${'0'.repeat(1000)}` }]);
  });

  it('keeps LLM and media spend, unknown costs and missing submissions separate', () => {
    const day: UsageReportDay = usageDay({
      totals: [{ currency: 'USD', amount: '1.20' }],
      invocation_count: 7,
      unknown_invocations: 2,
      not_submitted_invocations: 3,
      completion_count: 4,
      media: {
        totals: [{ currency: 'USD', amount: '5.5000' }],
        priced_observations: 6,
        unknown_observations: 7,
        unknown_currency_observations: 8,
        by_api_key: [],
      },
    });
    const summary = summarizeActivity([day, day]);

    expect(summary).toEqual({
      spend: [{ currency: 'USD', amount: '2.40' }],
      invocations: 14,
      unknownInvocations: 4,
      notSubmittedInvocations: 6,
      turns: 8,
      mediaSpend: [{ currency: 'USD', amount: '11.0000' }],
      mediaPricedObservations: 12,
      mediaUnknownObservations: 14,
      mediaUnknownCurrencyObservations: 16,
      byApiKey: [],
    });
  });

  it('aggregates each key and ranks LLM invocations rather than incomparable currencies', () => {
    const first = usageDay({
      by_api_key: [
        usageKey({ api_key_id: 'key-b', invocation_count: 4 }),
        usageKey({
          invocation_count: 2,
          unknown_invocations: 1,
          not_submitted_invocations: 1,
          completion_count: 2,
          totals: [{ currency: 'EUR', amount: '0.10' }],
        }),
      ],
    });
    const second = usageDay({
      by_api_key: [
        usageKey({
          invocation_count: 3,
          unknown_invocations: 2,
          not_submitted_invocations: 3,
          completion_count: 4,
          totals: [
            { currency: 'EUR', amount: '0.2' },
            { currency: 'USD', amount: '0.000000000001' },
          ],
        }),
        usageKey({ api_key_id: 'key-c', invocation_count: 4 }),
      ],
      media: {
        totals: [{ currency: 'USD', amount: '3.2500' }],
        priced_observations: 2,
        unknown_observations: 1,
        unknown_currency_observations: 1,
        by_api_key: [
          usageKey({
            totals: [{ currency: 'USD', amount: '1.25' }],
            unknown_currency_observations: 1,
          }),
          usageKey({
            api_key_id: 'media-only',
            totals: [{ currency: 'USD', amount: '2.0000' }],
          }),
        ],
      },
    });
    const snapshot = structuredClone([first, second]);
    const summary = summarizeActivity([first, second]);

    expect(summary.byApiKey.map((key) => key.apiKeyId)).toEqual([
      'key-a',
      'key-b',
      'key-c',
      'media-only',
    ]);
    expect(summary.byApiKey[0]).toEqual({
      apiKeyId: 'key-a',
      spend: [
        { currency: 'EUR', amount: '0.30' },
        { currency: 'USD', amount: '0.000000000001' },
      ],
      invocations: 5,
      unknownInvocations: 3,
      notSubmittedInvocations: 4,
      turns: 6,
      mediaSpend: [{ currency: 'USD', amount: '1.25' }],
      mediaUnknownCurrencyObservations: 1,
    });
    expect(summary.byApiKey[3]).toMatchObject({
      invocations: 0,
      turns: 0,
      spend: [],
      mediaSpend: [{ currency: 'USD', amount: '2.0000' }],
    });
    expect(summary.byApiKey[0]).not.toHaveProperty('mediaPricedObservations');
    expect(summary.byApiKey[0]).not.toHaveProperty('mediaUnknownObservations');
    expect(summary).not.toHaveProperty('unknownCurrencyObservations');
    expect([first, second]).toEqual(snapshot);
  });

  it('accumulates media money and unknown currency metadata for a repeated key', () => {
    const day = usageDay({
      media: {
        totals: [],
        priced_observations: 0,
        unknown_observations: 0,
        unknown_currency_observations: 1,
        by_api_key: [
          usageKey({
            totals: [{ currency: 'XXX', amount: '0.1' }],
            unknown_currency_observations: 1,
          }),
        ],
      },
    });
    expect(summarizeActivity([day, day]).byApiKey[0]).toMatchObject({
      invocations: 0,
      mediaSpend: [{ currency: 'XXX', amount: '0.2' }],
      mediaUnknownCurrencyObservations: 2,
    });
  });

  it.each([
    '',
    ' ',
    'NaN',
    'Infinity',
    '1e3',
    '.1',
    '1.',
    '+1',
    '1,00',
    '--1',
    '1 0',
    '1\n',
    '9'.repeat(4097),
  ])('fails closed for malformed or unbounded decimal %s', (amount) => {
    expect(() => summarizeActivity([usageDay({ totals: [{ currency: 'USD', amount }] })])).toThrow(
      ApiError,
    );
  });

  it.each(['', ' ', ' USD', 'USD '])('rejects ambiguous currency %s', (currency) => {
    expect(() => summarizeActivity([usageDay({ totals: [{ currency, amount: '1' }] })])).toThrow(
      ApiError,
    );
  });

  it.each([-1, 0.1, Number.NaN, Infinity, Number.MAX_SAFE_INTEGER + 1])(
    'rejects invalid or imprecise counts %s',
    (invocation_count) => {
      expect(() => summarizeActivity([usageDay({ invocation_count })])).toThrow(ApiError);
    },
  );

  it('rejects count overflow instead of silently losing precision', () => {
    expect(() =>
      summarizeActivity([
        usageDay({ invocation_count: Number.MAX_SAFE_INTEGER }),
        usageDay({ invocation_count: 1 }),
      ]),
    ).toThrow(ApiError);
  });

  it('rejects missing key identifiers and invalid nested money', () => {
    expect(() =>
      summarizeActivity([usageDay({ by_api_key: [usageKey({ api_key_id: ' ' })] })]),
    ).toThrow(ApiError);
    expect(() =>
      summarizeActivity([
        usageDay({
          by_api_key: [usageKey({ totals: [{ currency: 'USD', amount: 'NaN' }] })],
        }),
      ]),
    ).toThrow(ApiError);
  });
});
