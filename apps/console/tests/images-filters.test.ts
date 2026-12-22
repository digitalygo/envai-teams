import { describe, expect, it } from 'vitest';
import {
  buildLiveResultJson,
  buildPersistentSummaryJson,
  computeElapsedMs,
  displayStatusForRow,
  emptyImageHistoryFilters,
  formatDurationMs,
  formatHistoryCost,
  imageFiltersToApiParams,
  imageFiltersToUrlParams,
  isExpiredWithoutResult,
  isMediaExpired,
  localDateEndExclusiveUtcIso,
  localDateStartUtcIso,
  parseImageFiltersFromSearchParams,
  parseRequestedImageModel,
  projectStatusToSummaryRow,
  stripLinksFromJson,
  validateImageDateRange,
} from '@/lib/images/filters';
import type {
  ImageGenerationAcceptedRecord,
  ImageGenerationStatusRecord,
  ImageHistoryRow,
} from '@/lib/images/schemas';
import { resolvePlatformWebhook } from '@/lib/images/webhook';

const sampleRow: ImageHistoryRow = {
  id: 'igr_01j5abcdefghjkmnpqrstvwxyz',
  project_id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  model: 'google/nano-banana-2',
  provider: 'replicate',
  status: 'succeeded',
  created_at: '2026-11-23T10:00:00+00:00',
  submitted_at: '2026-11-23T10:00:02+00:00',
  completed_at: '2026-11-23T10:00:10+00:00',
  expires_at: '2026-11-23T12:00:00+00:00',
  queue_ms: 2000,
  run_ms: 8000,
  total_ms: 10000,
  cost: { amount: '0.067000', currency: 'USD' },
};

describe('images filters and retention helpers', () => {
  it('converts local calendar days to inclusive start and exclusive next-day UTC ISO', () => {
    const start = localDateStartUtcIso('2026-03-29');
    const end = localDateEndExclusiveUtcIso('2026-03-29');
    expect(start).not.toBeNull();
    expect(end).not.toBeNull();
    const expectedStart = new Date(2026, 2, 29, 0, 0, 0, 0).toISOString();
    const expectedEnd = new Date(2026, 2, 30, 0, 0, 0, 0).toISOString();
    expect(start).toBe(expectedStart);
    expect(end).toBe(expectedEnd);
    expect(localDateStartUtcIso('2026-02-30')).toBeNull();
    expect(localDateEndExclusiveUtcIso('bad')).toBeNull();
  });

  it('validates date ranges and rejects inverted or malformed dates', () => {
    expect(validateImageDateRange('', '')).toBe(true);
    expect(validateImageDateRange('2026-11-01', '2026-11-01')).toBe(true);
    expect(validateImageDateRange('2026-11-01', '2026-11-02')).toBe(true);
    expect(validateImageDateRange('2026-11-03', '2026-11-02')).toBe(false);
    expect(validateImageDateRange('2026-02-30', '')).toBe(false);
    expect(validateImageDateRange('', 'invalid')).toBe(false);
  });

  it('parses and serializes non-sensitive URL filters', () => {
    const params = new URLSearchParams({
      status: 'in_progress',
      model: 'flux/flux-2-max',
      after: '2026-11-01',
      before: '2026-11-23',
    });
    const parsed = parseImageFiltersFromSearchParams(params);
    expect(parsed.ok).toBe(true);
    if (parsed.ok) {
      expect(parsed.filters).toEqual({
        status: 'in_progress',
        model: 'flux/flux-2-max',
        createdAfter: '2026-11-01',
        createdBefore: '2026-11-23',
      });
      expect(imageFiltersToUrlParams(parsed.filters)).toEqual({
        status: 'in_progress',
        model: 'flux/flux-2-max',
        after: '2026-11-01',
        before: '2026-11-23',
      });
      const apiParams = imageFiltersToApiParams(parsed.filters, 'cur_123', 20);
      expect(apiParams.status).toBe('in_progress');
      expect(apiParams.model).toBe('flux/flux-2-max');
      expect(apiParams.cursor).toBe('cur_123');
      expect(apiParams.per_page).toBe(20);
      expect(typeof apiParams.created_after).toBe('string');
      expect(typeof apiParams.created_before).toBe('string');
    }

    expect(parseImageFiltersFromSearchParams(new URLSearchParams({ status: 'bogus' })).ok).toBe(
      false,
    );
    expect(
      parseImageFiltersFromSearchParams(
        new URLSearchParams({ after: '2026-11-10', before: '2026-11-01' }),
      ).ok,
    ).toBe(false);
    expect(emptyImageHistoryFilters()).toEqual({
      status: '',
      model: '',
      createdAfter: '',
      createdBefore: '',
    });
  });

  it('computes media expiry, expired_without_result, cost, and durations', () => {
    const beforeExpiry = Date.parse('2026-11-23T11:59:59Z');
    const atExpiry = Date.parse('2026-11-23T12:00:00Z');

    expect(isMediaExpired(sampleRow.expires_at, beforeExpiry)).toBe(false);
    expect(isMediaExpired(sampleRow.expires_at, atExpiry)).toBe(true);
    expect(isMediaExpired('not-a-date', beforeExpiry)).toBe(true);

    expect(formatHistoryCost(sampleRow.cost, sampleRow.expires_at, beforeExpiry)).toBe('—');
    expect(
      formatHistoryCost(
        { amount: '0.067000', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('0.07 EUR');
    expect(
      formatHistoryCost({ amount: '0.064', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('0.06 EUR');
    expect(
      formatHistoryCost({ amount: '0.065', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('0.07 EUR');
    expect(
      formatHistoryCost({ amount: '0.994', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('0.99 EUR');
    expect(
      formatHistoryCost({ amount: '0.995', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('1 EUR');
    expect(
      formatHistoryCost({ amount: '9.999', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('10 EUR');
    expect(
      formatHistoryCost({ amount: '0.1000', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('0.1 EUR');
    expect(
      formatHistoryCost({ amount: '1234.50', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('1234.5 EUR');
    expect(
      formatHistoryCost({ amount: '12', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('12 EUR');
    expect(
      formatHistoryCost({ amount: '0', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('0 EUR');
    expect(
      formatHistoryCost(
        { amount: '0.000000', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('0 EUR');
    expect(
      formatHistoryCost(
        { amount: '0.000125', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('< 0.01 EUR');
    expect(
      formatHistoryCost(
        { amount: '0.004999', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('< 0.01 EUR');
    expect(
      formatHistoryCost({ amount: '0.005', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('0.01 EUR');
    expect(
      formatHistoryCost(
        { amount: '007.5000', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('7.5 EUR');
    expect(
      formatHistoryCost(
        { amount: '9007199254740993.123456', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('9007199254740993.12 EUR');
    expect(
      formatHistoryCost(
        { amount: '9007199254740993.995', currency: 'EUR' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('9007199254740994 EUR');
    expect(
      formatHistoryCost(
        { amount: '0.067000', currency: 'GBP' },
        sampleRow.expires_at,
        beforeExpiry,
      ),
    ).toBe('—');
    expect(
      formatHistoryCost({ amount: '1e-5', currency: 'EUR' }, sampleRow.expires_at, beforeExpiry),
    ).toBe('—');
    expect(
      formatHistoryCost({ amount: '0.067000', currency: 'EUR' }, sampleRow.expires_at, atExpiry),
    ).toBe('—');
    expect(formatHistoryCost(null, sampleRow.expires_at, beforeExpiry)).toBe('—');

    expect(formatDurationMs(null)).toBe('—');
    expect(formatDurationMs(450)).toBe('450 ms');
    expect(formatDurationMs(1542)).toBe('1.54 s');

    const processingRow: ImageHistoryRow = { ...sampleRow, status: 'processing' };
    expect(isExpiredWithoutResult(processingRow, beforeExpiry)).toBe(false);
    expect(isExpiredWithoutResult(processingRow, atExpiry)).toBe(true);
    expect(displayStatusForRow(processingRow, atExpiry)).toBe('expired_without_result');
    expect(displayStatusForRow(sampleRow, atExpiry)).toBe('succeeded');
  });

  it('strips links from live result JSON and omits cost from persistent summary JSON', () => {
    const statusRecord: ImageGenerationStatusRecord = {
      id: sampleRow.id,
      status: 'succeeded',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: sampleRow.model,
      created_at: sampleRow.created_at,
      submitted_at: sampleRow.submitted_at,
      completed_at: sampleRow.completed_at,
      expires_at: sampleRow.expires_at,
      result: {
        prompt: 'A mountain sunset',
        billing: { amount: '0.067000', currency: 'USD' },
        cost_usd: 0.067,
        images: [
          {
            provider_asset_id: 'ast_1',
            mime_type: 'image/png',
            source_url: 'https://cdn.example.com/secret.png',
            format: 'png',
            price: { amount: '0.067000' },
          },
        ],
      },
      error: {
        code: 'partial_warning',
        message: 'Retried once',
        meta: {
          billing_attempt: 1,
          cost_usd: 0.01,
          attempt: 2,
        },
      },
      files: [
        {
          artifact_id: 'art_01j5abcdefghjkmnpqrstvwxyz',
          mime_type: 'image/png',
          size: 12345,
          download_url: '/api/v1/artifacts/download?generation=1&artifact=2&signature=sig',
        },
      ],
      price: { amount: '0.067000', currency: 'USD', source: 'calculated' },
      usage: { schema_version: 1, attempts_total: 1, attempts_priced: 1 },
      cost_usd: 0.067,
      duration_ms: 8000,
    };

    const liveJson = buildLiveResultJson(statusRecord);
    const liveSerialized = JSON.stringify(liveJson);
    expect(liveSerialized).not.toContain('download_url');
    expect(liveSerialized).not.toContain('source_url');
    expect(liveSerialized).not.toContain('https://cdn.example.com');
    expect(liveSerialized).not.toContain('"price"');
    expect(liveSerialized).not.toContain('"cost_usd"');
    expect(liveSerialized).not.toContain('"billing"');
    expect(liveSerialized).not.toContain('billing_attempt');
    expect(liveJson).not.toHaveProperty('price');
    expect(liveJson).not.toHaveProperty('cost_usd');
    expect(liveJson.duration_ms).toBe(8000);
    expect(liveJson.usage).toEqual({
      schema_version: 1,
      attempts_total: 1,
      attempts_priced: 1,
    });
    expect(liveSerialized).toContain('A mountain sunset');
    expect(liveSerialized).toContain('"attempt":2');

    const summary = buildPersistentSummaryJson(sampleRow);
    expect(summary).not.toHaveProperty('cost');
    expect(summary).not.toHaveProperty('result');
    expect(summary).not.toHaveProperty('files');
    expect(summary.id).toBe(sampleRow.id);
    expect(summary.status).toBe('succeeded');

    expect(
      stripLinksFromJson({
        webhook_url: 'https://x.test',
        nested: ['/api/v1/artifacts/download?a=1', 'keep-me'],
      }),
    ).toEqual({
      nested: ['/api/v1/artifacts/download?a=1', 'keep-me'].filter(
        (x) => !x.startsWith('/api/v1/artifacts/download'),
      ),
    });
  });

  it('projects status records to summary rows without mapping duration_ms as total_ms', () => {
    expect(computeElapsedMs('2026-11-23T10:00:00Z', '2026-11-23T10:00:10Z')).toBe(10000);
    expect(computeElapsedMs('2026-11-23T10:00:10Z', '2026-11-23T10:00:00Z')).toBeNull();
    expect(computeElapsedMs(null, '2026-11-23T10:00:10Z')).toBeNull();
    expect(computeElapsedMs('bad', '2026-11-23T10:00:10Z')).toBeNull();

    const accepted: ImageGenerationAcceptedRecord = {
      id: sampleRow.id,
      status: 'accepted',
      provider: '',
      initial_provider: 'replicate',
      routed: false,
      model: sampleRow.model,
      webhook_url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
      status_url: `/api/v1/images/generations/${sampleRow.id}`,
      created_at: '2026-11-23T10:00:00+00:00',
      expires_at: '2026-11-23T12:00:00+00:00',
    };

    const acceptedProjection = projectStatusToSummaryRow('prj_1', accepted, null);
    expect(acceptedProjection.provider).toBeNull();
    expect(acceptedProjection.queue_ms).toBeNull();
    expect(acceptedProjection.run_ms).toBeNull();
    expect(acceptedProjection.total_ms).toBeNull();
    expect(acceptedProjection.cost).toBeNull();

    const statusRecord: ImageGenerationStatusRecord = {
      id: sampleRow.id,
      status: 'succeeded',
      provider: 'replicate',
      initial_provider: 'replicate',
      routed: false,
      model: sampleRow.model,
      created_at: '2026-11-23T10:00:00+00:00',
      submitted_at: '2026-11-23T10:00:02+00:00',
      completed_at: '2026-11-23T10:00:10+00:00',
      expires_at: '2026-11-23T12:00:00+00:00',
      duration_ms: 8000,
    };

    const completedProjection = projectStatusToSummaryRow('prj_1', accepted, statusRecord);
    expect(completedProjection.queue_ms).toBe(2000);
    expect(completedProjection.run_ms).toBe(8000);
    expect(completedProjection.total_ms).toBe(10000);
    expect(completedProjection.cost).toBeNull();

    const incompleteProjection = projectStatusToSummaryRow('prj_1', accepted, {
      ...statusRecord,
      completed_at: null,
    });
    expect(incompleteProjection.total_ms).toBeNull();
    expect(incompleteProjection.run_ms).toBe(8000);
  });

  it('fails closed for platform webhook unless HTTPS and explicitly enabled', () => {
    expect(
      resolvePlatformWebhook({
        notificationsEnabled: false,
        protocol: 'https:',
        origin: 'https://console.envai.test',
      }),
    ).toEqual({ enabled: false, reason: 'disabled' });

    expect(
      resolvePlatformWebhook({
        notificationsEnabled: true,
        protocol: 'http:',
        origin: 'http://localhost:8111',
      }),
    ).toEqual({ enabled: false, reason: 'http' });

    expect(
      resolvePlatformWebhook({
        notificationsEnabled: true,
        protocol: 'https:',
        origin: 'https://console.envai.test',
      }),
    ).toEqual({
      enabled: true,
      url: 'https://console.envai.test/api/v1/atp/v3/image-generations/notifications',
    });
  });

  it('parses dedicated model query param strictly and rejects empty, repeated, or invalid values', () => {
    expect(parseRequestedImageModel(new URLSearchParams())).toEqual({ kind: 'none' });
    expect(parseRequestedImageModel(new URLSearchParams('status=succeeded'))).toEqual({
      kind: 'none',
    });
    expect(parseRequestedImageModel(new URLSearchParams('model=google%2Fnano-banana-2'))).toEqual({
      kind: 'requested',
      model: 'google/nano-banana-2',
    });
    expect(parseRequestedImageModel(new URLSearchParams('model='))).toEqual({ kind: 'invalid' });
    expect(parseRequestedImageModel(new URLSearchParams('model=%20%20'))).toEqual({
      kind: 'invalid',
    });
    expect(
      parseRequestedImageModel(new URLSearchParams('model=%20google%2Fnano-banana-2')),
    ).toEqual({ kind: 'invalid' });
    expect(
      parseRequestedImageModel(new URLSearchParams('model=google/nano-banana-2&model=flux/max')),
    ).toEqual({ kind: 'invalid' });
    expect(
      parseRequestedImageModel(
        new URLSearchParams('model=google/nano-banana-2&model=google/nano-banana-2'),
      ),
    ).toEqual({ kind: 'invalid' });
    expect(parseRequestedImageModel(new URLSearchParams(`model=${'a'.repeat(256)}`))).toEqual({
      kind: 'invalid',
    });
  });
});
