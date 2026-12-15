import {
  imageInProgressStatuses,
  imageStatusFilterValues,
  type ImageGenerationAcceptedRecord,
  type ImageGenerationStatusRecord,
  type ImageHistoryRow,
  type ImageStatusFilter,
} from '@/lib/images/schemas';

export type ImageDisplayStatus = ImageHistoryRow['status'] | 'expired_without_result';

export type ImageHistoryFilters = {
  status: ImageStatusFilter | '';
  model: string;
  createdAfter: string;
  createdBefore: string;
};

export type RequestedImageModel =
  { kind: 'none' } | { kind: 'invalid' } | { kind: 'requested'; model: string };

function hasControlCharacters(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code <= 0x1f || code === 0x7f) {
      return true;
    }
  }
  return false;
}

export function parseRequestedImageModel(
  params: Pick<URLSearchParams, 'getAll'>,
): RequestedImageModel {
  const values = params.getAll('model');
  if (values.length === 0) {
    return { kind: 'none' };
  }
  if (values.length > 1) {
    return { kind: 'invalid' };
  }
  const raw = values[0] ?? '';
  if (raw.trim() === '' || raw !== raw.trim() || raw.length > 255 || hasControlCharacters(raw)) {
    return { kind: 'invalid' };
  }
  return { kind: 'requested', model: raw };
}

export function emptyImageHistoryFilters(): ImageHistoryFilters {
  return {
    status: '',
    model: '',
    createdAfter: '',
    createdBefore: '',
  };
}

const localDatePattern = /^(\d{4})-(\d{2})-(\d{2})$/;

export function parseLocalDateParts(
  value: string,
): { year: number; month: number; day: number } | null {
  const match = localDatePattern.exec(value);
  if (match === null) {
    return null;
  }
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const probe = new Date(year, month - 1, day, 0, 0, 0, 0);
  if (probe.getFullYear() !== year || probe.getMonth() !== month - 1 || probe.getDate() !== day) {
    return null;
  }
  return { year, month, day };
}

export function localDateStartUtcIso(value: string): string | null {
  const parts = parseLocalDateParts(value);
  if (parts === null) {
    return null;
  }
  return new Date(parts.year, parts.month - 1, parts.day, 0, 0, 0, 0).toISOString();
}

export function localDateEndExclusiveUtcIso(value: string): string | null {
  const parts = parseLocalDateParts(value);
  if (parts === null) {
    return null;
  }
  return new Date(parts.year, parts.month - 1, parts.day + 1, 0, 0, 0, 0).toISOString();
}

export function validateImageDateRange(createdAfter: string, createdBefore: string): boolean {
  if (createdAfter !== '' && parseLocalDateParts(createdAfter) === null) {
    return false;
  }
  if (createdBefore !== '' && parseLocalDateParts(createdBefore) === null) {
    return false;
  }
  if (createdAfter !== '' && createdBefore !== '' && createdAfter > createdBefore) {
    return false;
  }
  return true;
}

export function parseImageFiltersFromSearchParams(
  params: Pick<URLSearchParams, 'get'>,
): { ok: true; filters: ImageHistoryFilters } | { ok: false } {
  const rawStatus = params.get('status') ?? '';
  const model = (params.get('model') ?? '').trim();
  const createdAfter = params.get('after') ?? '';
  const createdBefore = params.get('before') ?? '';

  if (rawStatus !== '' && !(imageStatusFilterValues as readonly string[]).includes(rawStatus)) {
    return { ok: false };
  }
  if (!validateImageDateRange(createdAfter, createdBefore)) {
    return { ok: false };
  }

  return {
    ok: true,
    filters: {
      status: rawStatus as ImageStatusFilter | '',
      model,
      createdAfter,
      createdBefore,
    },
  };
}

export function imageFiltersToUrlParams(filters: ImageHistoryFilters): Record<string, string> {
  const result: Record<string, string> = {};
  if (filters.status !== '') {
    result.status = filters.status;
  }
  if (filters.model !== '') {
    result.model = filters.model;
  }
  if (filters.createdAfter !== '') {
    result.after = filters.createdAfter;
  }
  if (filters.createdBefore !== '') {
    result.before = filters.createdBefore;
  }
  return result;
}

export function imageFiltersToApiParams(
  filters: ImageHistoryFilters,
  cursor: string | null,
  perPage = 20,
): Record<string, string | number> {
  const params: Record<string, string | number> = {
    per_page: perPage,
  };
  if (filters.status !== '') {
    params.status = filters.status;
  }
  if (filters.model !== '') {
    params.model = filters.model;
  }
  if (filters.createdAfter !== '') {
    const afterIso = localDateStartUtcIso(filters.createdAfter);
    if (afterIso !== null) {
      params.created_after = afterIso;
    }
  }
  if (filters.createdBefore !== '') {
    const beforeIso = localDateEndExclusiveUtcIso(filters.createdBefore);
    if (beforeIso !== null) {
      params.created_before = beforeIso;
    }
  }
  if (cursor !== null && cursor !== '') {
    params.cursor = cursor;
  }
  return params;
}

export function isMediaExpired(expiresAt: string, nowMs = Date.now()): boolean {
  const expiryMs = Date.parse(expiresAt);
  if (Number.isNaN(expiryMs)) {
    return true;
  }
  return nowMs >= expiryMs;
}

export function isExpiredWithoutResult(row: ImageHistoryRow, nowMs = Date.now()): boolean {
  return imageInProgressStatuses.includes(row.status) && isMediaExpired(row.expires_at, nowMs);
}

export function displayStatusForRow(row: ImageHistoryRow, nowMs = Date.now()): ImageDisplayStatus {
  return isExpiredWithoutResult(row, nowMs) ? 'expired_without_result' : row.status;
}

export function formatDurationMs(value: number | null | undefined): string {
  if (value === null || value === undefined) {
    return '—';
  }
  if (value < 1000) {
    return `${value} ms`;
  }
  return `${(value / 1000).toFixed(2)} s`;
}

const decimalAmountPattern = /^(-?)(\d+)(?:\.(\d+))?$/;

export function formatHistoryCost(
  cost: ImageHistoryRow['cost'],
  expiresAt: string,
  nowMs = Date.now(),
): string {
  if (cost === null || isMediaExpired(expiresAt, nowMs)) {
    return '—';
  }
  const currency = cost.currency.trim().toUpperCase();
  if (currency !== 'USD' && currency !== 'EUR') {
    return '—';
  }
  const amount = cost.amount.trim();
  const match = decimalAmountPattern.exec(amount);
  if (match === null) {
    return '—';
  }
  const sign = match[1] ?? '';
  const rawInt = match[2] ?? '0';
  const rawFrac = match[3] ?? '';

  if (/^0+$/.test(rawInt) && /^0*$/.test(rawFrac)) {
    return '0 EUR';
  }

  const normalizedInt = rawInt.replace(/^0+/, '') || '0';
  const paddedFrac = rawFrac.padEnd(3, '0');
  const scaledUnits = BigInt(`${normalizedInt}${paddedFrac.slice(0, 2)}`);
  const roundUp = (paddedFrac[2] ?? '0') >= '5';
  const roundedUnits = roundUp ? scaledUnits + 1n : scaledUnits;

  if (roundedUnits === 0n) {
    return sign === '-' ? '> -0.01 EUR' : '< 0.01 EUR';
  }

  const digits = roundedUnits.toString().padStart(3, '0');
  const roundedInt = digits.slice(0, -2);
  const trimmedFrac = digits.slice(-2).replace(/0+$/, '');
  const signPrefix = sign === '-' ? '-' : '';
  return trimmedFrac === ''
    ? `${signPrefix}${roundedInt} EUR`
    : `${signPrefix}${roundedInt}.${trimmedFrac} EUR`;
}

const strippedLinkKeys = new Set(['download_url', 'source_url', 'status_url', 'webhook_url']);
const strippedMonetaryKeys = new Set([
  'price',
  'cost',
  'cost_usd',
  'billing',
  'billing_cost',
  'billing_amount',
  'total_cost',
  'fee',
  'spend',
  'spend_limit',
]);

function isNonDisplayMonetaryKey(key: string): boolean {
  const normalized = key.trim().toLowerCase();
  return (
    strippedMonetaryKeys.has(normalized) ||
    normalized.startsWith('cost_') ||
    normalized.startsWith('price_') ||
    normalized.startsWith('billing_')
  );
}

function isUrlLikeString(value: unknown): boolean {
  if (typeof value !== 'string') {
    return false;
  }
  const trimmed = value.trim().toLowerCase();
  return (
    trimmed.startsWith('http://') ||
    trimmed.startsWith('https://') ||
    trimmed.startsWith('/api/v1/artifacts/download')
  );
}

export function stripLinksFromJson(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.filter((item) => !isUrlLikeString(item)).map((item) => stripLinksFromJson(item));
  }
  if (typeof value === 'object' && value !== null) {
    const out: Record<string, unknown> = {};
    for (const [key, entry] of Object.entries(value)) {
      if (strippedLinkKeys.has(key) || isUrlLikeString(entry)) {
        continue;
      }
      out[key] = stripLinksFromJson(entry);
    }
    return out;
  }
  return value;
}

export function stripNonDisplayJsonFields(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value
      .filter((item) => !isUrlLikeString(item))
      .map((item) => stripNonDisplayJsonFields(item));
  }
  if (typeof value === 'object' && value !== null) {
    const out: Record<string, unknown> = {};
    for (const [key, entry] of Object.entries(value)) {
      if (strippedLinkKeys.has(key) || isNonDisplayMonetaryKey(key) || isUrlLikeString(entry)) {
        continue;
      }
      out[key] = stripNonDisplayJsonFields(entry);
    }
    return out;
  }
  return value;
}

export function buildLiveResultJson(
  statusRecord: ImageGenerationStatusRecord,
): Record<string, unknown> {
  const normalized: Record<string, unknown> = {
    id: statusRecord.id,
    status: statusRecord.status,
    model: statusRecord.model,
    provider: statusRecord.provider,
    initial_provider: statusRecord.initial_provider,
    routed: statusRecord.routed,
    created_at: statusRecord.created_at,
    submitted_at: statusRecord.submitted_at,
    completed_at: statusRecord.completed_at,
    expires_at: statusRecord.expires_at,
  };
  if (statusRecord.result !== undefined) {
    normalized.result = stripNonDisplayJsonFields(statusRecord.result);
  }
  if (statusRecord.error !== undefined) {
    normalized.error = stripNonDisplayJsonFields(statusRecord.error);
  }
  if (statusRecord.files !== undefined) {
    normalized.files = statusRecord.files.map((file) => ({
      artifact_id: file.artifact_id,
      mime_type: file.mime_type,
      size: file.size,
    }));
  }
  if (statusRecord.usage !== undefined) {
    normalized.usage = {
      schema_version: statusRecord.usage.schema_version,
      attempts_total: statusRecord.usage.attempts_total,
      attempts_priced: statusRecord.usage.attempts_priced,
    };
  }
  if (statusRecord.duration_ms !== undefined) {
    normalized.duration_ms = statusRecord.duration_ms;
  }
  return normalized;
}

export function computeElapsedMs(startIso: string | null, endIso: string | null): number | null {
  if (startIso === null || endIso === null) {
    return null;
  }
  const startMs = Date.parse(startIso);
  const endMs = Date.parse(endIso);
  if (Number.isNaN(startMs) || Number.isNaN(endMs) || endMs < startMs) {
    return null;
  }
  return endMs - startMs;
}

export function projectStatusToSummaryRow(
  projectId: string,
  activeRecord: ImageGenerationAcceptedRecord | ImageGenerationStatusRecord,
  polledStatus: ImageGenerationStatusRecord | null,
): ImageHistoryRow {
  const submittedAt = polledStatus?.submitted_at ?? null;
  const completedAt = polledStatus?.completed_at ?? null;
  const durationMs = polledStatus?.duration_ms;
  return {
    id: activeRecord.id,
    project_id: projectId,
    model: activeRecord.model,
    provider: activeRecord.provider !== '' ? activeRecord.provider : null,
    status: activeRecord.status,
    created_at: activeRecord.created_at,
    submitted_at: submittedAt,
    completed_at: completedAt,
    expires_at: activeRecord.expires_at,
    queue_ms: computeElapsedMs(activeRecord.created_at, submittedAt),
    run_ms:
      durationMs !== undefined && durationMs >= 0
        ? durationMs
        : computeElapsedMs(submittedAt, completedAt),
    total_ms: computeElapsedMs(activeRecord.created_at, completedAt),
    cost: null,
  };
}

export function buildPersistentSummaryJson(row: ImageHistoryRow): Record<string, unknown> {
  return {
    id: row.id,
    project_id: row.project_id,
    model: row.model,
    provider: row.provider,
    status: row.status,
    created_at: row.created_at,
    submitted_at: row.submitted_at,
    completed_at: row.completed_at,
    expires_at: row.expires_at,
    queue_ms: row.queue_ms,
    run_ms: row.run_ms,
    total_ms: row.total_ms,
  };
}
