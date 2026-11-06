import axios from 'axios';

export type ApiErrorKind =
  | 'unauthenticated'
  | 'forbidden'
  | 'emailNotVerified'
  | 'notFound'
  | 'conflict'
  | 'csrf'
  | 'validation'
  | 'rateLimit'
  | 'unavailable'
  | 'server'
  | 'network';

export type ApiFieldErrors = Record<string, string[]>;

export const billingDisabledCode = 'billing_disabled';

export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  readonly status: number | null;
  readonly fields: ApiFieldErrors;
  readonly apiType: string | null;
  readonly code: string | null;

  constructor(
    kind: ApiErrorKind,
    status: number | null = null,
    fields: ApiFieldErrors = {},
    apiType: string | null = null,
    code: string | null = null,
  ) {
    super(kind);
    this.name = 'ApiError';
    this.kind = kind;
    this.status = status;
    this.fields = fields;
    this.apiType = apiType;
    this.code = code;
  }
}

export function isBillingDisabledError(error: ApiError): boolean {
  return (
    error.status === 402 && error.apiType === 'billing_error' && error.code === billingDisabledCode
  );
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function errorEnvelope(data: unknown): Record<string, unknown> | null {
  if (!isRecord(data)) {
    return null;
  }
  const envelope = data.error;
  if (!isRecord(envelope)) {
    return null;
  }
  return envelope;
}

function extractApiType(data: unknown): string | null {
  const envelope = errorEnvelope(data);
  const type = envelope?.type;
  return typeof type === 'string' ? type : null;
}

const serverCodePattern = /^[a-zA-Z0-9_-]{1,64}$/;

function extractCode(data: unknown): string | null {
  const code = errorEnvelope(data)?.code;
  return typeof code === 'string' && serverCodePattern.test(code) ? code : null;
}

function extractDetails(data: unknown): unknown {
  return errorEnvelope(data)?.details;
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

function kindForStatus(status: number, apiType: string | null): ApiErrorKind {
  if (status === 401) {
    return 'unauthenticated';
  }
  if (status === 403) {
    return apiType === 'email_not_verified' ? 'emailNotVerified' : 'forbidden';
  }
  if (status === 404) {
    return 'notFound';
  }
  if (status === 409) {
    return 'conflict';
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
  if (status === 503) {
    return 'unavailable';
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
  const apiType = extractApiType(error.response.data);
  const code = extractCode(error.response.data);
  const kind = kindForStatus(error.response.status, apiType);
  const fields = kind === 'validation' ? normalizeFields(extractDetails(error.response.data)) : {};
  return new ApiError(kind, error.response.status, fields, apiType, code);
}
