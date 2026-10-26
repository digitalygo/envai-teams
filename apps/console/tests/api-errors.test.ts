import { AxiosError, type AxiosResponse, type InternalAxiosRequestConfig } from 'axios';
import { describe, expect, it } from 'vitest';
import { ApiError, toApiError } from '@/lib/api/errors';

function axiosErrorWith(status: number, data: unknown): AxiosError {
  const config = { headers: { 'Content-Type': 'application/json' } } as InternalAxiosRequestConfig;
  const response = { status, data } as AxiosResponse;
  return new AxiosError('request failed', 'ERR_BAD_RESPONSE', config, null, response);
}

describe('toApiError', () => {
  it('returns the same ApiError instance unchanged', () => {
    const original = new ApiError('csrf', 419);
    expect(toApiError(original)).toBe(original);
  });

  it('maps non-axios failures to a server error', () => {
    expect(toApiError(new Error('boom')).kind).toBe('server');
  });

  it('maps missing responses to a network error', () => {
    const error = new AxiosError('network down', 'ERR_NETWORK', {} as InternalAxiosRequestConfig);
    const result = toApiError(error);
    expect(result.kind).toBe('network');
    expect(result.status).toBeNull();
  });

  it('maps 401 to unauthenticated', () => {
    const result = toApiError(
      axiosErrorWith(401, { error: { type: 'unauthenticated', message: 'nope' } }),
    );
    expect(result.kind).toBe('unauthenticated');
    expect(result.status).toBe(401);
  });

  it('maps 419 to csrf', () => {
    expect(toApiError(axiosErrorWith(419, { error: { type: 'csrf_token_mismatch' } })).kind).toBe(
      'csrf',
    );
  });

  it('maps 429 to rateLimit', () => {
    expect(toApiError(axiosErrorWith(429, { error: { type: 'too_many_requests' } })).kind).toBe(
      'rateLimit',
    );
  });

  it('maps 5xx and unexpected statuses to server', () => {
    expect(toApiError(axiosErrorWith(500, {})).kind).toBe('server');
    expect(toApiError(axiosErrorWith(402, {})).kind).toBe('server');
  });

  it('maps 403 to forbidden and email_not_verified to its own kind', () => {
    expect(toApiError(axiosErrorWith(403, {})).kind).toBe('forbidden');
    expect(
      toApiError(axiosErrorWith(403, { error: { type: 'email_not_verified', message: 'verify' } }))
        .kind,
    ).toBe('emailNotVerified');
  });

  it('maps 404 to notFound and 409 to conflict', () => {
    expect(toApiError(axiosErrorWith(404, { error: { type: 'not_found' } })).kind).toBe('notFound');
    expect(toApiError(axiosErrorWith(409, { error: { type: 'conflict' } })).kind).toBe('conflict');
  });

  it('maps 503 to unavailable and keeps the api error type', () => {
    const result = toApiError(
      axiosErrorWith(503, { error: { type: 'file_service_unavailable', message: 'down' } }),
    );
    expect(result.kind).toBe('unavailable');
    expect(result.apiType).toBe('file_service_unavailable');
    expect(result.status).toBe(503);
  });

  it('extracts 422 field details from the error envelope', () => {
    const result = toApiError(
      axiosErrorWith(422, {
        error: {
          type: 'validation_error',
          message: 'The given data was invalid.',
          details: { email: ['The email field is required.'], password: 'Too short.' },
        },
      }),
    );
    expect(result.kind).toBe('validation');
    expect(result.fields).toEqual({
      email: ['The email field is required.'],
      password: ['Too short.'],
    });
  });

  it('ignores malformed validation details', () => {
    expect(toApiError(axiosErrorWith(422, { error: { details: 'nope' } })).fields).toEqual({});
    expect(toApiError(axiosErrorWith(422, {})).fields).toEqual({});
    expect(toApiError(axiosErrorWith(422, 'plain body')).fields).toEqual({});
  });

  it('keeps non-string detail entries out of the field errors', () => {
    const result = toApiError(
      axiosErrorWith(422, {
        error: { details: { email: [1, 'invalid'], name: 42, nickname: ['ok'] } },
      }),
    );
    expect(result.fields).toEqual({ email: ['invalid'], nickname: ['ok'] });
  });

  it('never carries the axios config or the request payload', () => {
    const error = toApiError(
      axiosErrorWith(401, {
        error: { type: 'unauthenticated', message: 'You must be authenticated.' },
      }),
    );
    expect('config' in error).toBe(false);
    expect(JSON.stringify(error)).not.toContain('password');
    expect(error.message).toBe('unauthenticated');
    expect(error.apiType).toBe('unauthenticated');
  });
});
