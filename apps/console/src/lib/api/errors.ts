import axios from 'axios';

export type ApiErrorKind =
  'unauthenticated' | 'csrf' | 'validation' | 'rateLimit' | 'server' | 'network';

export type ApiFieldErrors = Record<string, string[]>;

export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  readonly status: number | null;
  readonly fields: ApiFieldErrors;

  constructor(kind: ApiErrorKind, status: number | null = null, fields: ApiFieldErrors = {}) {
    super(kind);
    this.name = 'ApiError';
    this.kind = kind;
    this.status = status;
    this.fields = fields;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function extractDetails(data: unknown): unknown {
  if (!isRecord(data)) {
    return undefined;
  }
  const envelope = data.error;
  if (!isRecord(envelope)) {
    return undefined;
  }
  return envelope.details;
}

function normalizeFields(details: unknown): ApiFieldErrors {
  if (!isRecord(details)) {
    return {};
  }
  const fields: ApiFieldErrors = {};
  for (const [key, value] of Object.entries(details)) {
    if (typeof value === 'string') {
      fields[key] = [value];
    } else if (Array.isArray(value)) {
      fields[key] = value.filter((item): item is string => typeof item === 'string');
    }
  }
  return fields;
}

function kindForStatus(status: number): ApiErrorKind {
  if (status === 401) {
    return 'unauthenticated';
  }
  if (status === 419) {
    return 'csrf';
  }
  if (status === 422) {
    return 'validation';
  }
  if (status === 429) {
    return 'rateLimit';
  }
  return 'server';
}

export function toApiError(error: unknown): ApiError {
  if (error instanceof ApiError) {
    return error;
  }
  if (!axios.isAxiosError(error)) {
    return new ApiError('server');
  }
  if (error.response === undefined) {
    return new ApiError('network');
  }
  const kind = kindForStatus(error.response.status);
  const fields = kind === 'validation' ? normalizeFields(extractDetails(error.response.data)) : {};
  return new ApiError(kind, error.response.status, fields);
}
