import { apiClient } from '@/lib/api/client';
import { ApiError, toApiError } from '@/lib/api/errors';
import {
  authUserEnvelopeSchema,
  csrfEnvelopeSchema,
  loginCredentialsSchema,
  type AuthUser,
  type LoginCredentials,
} from '@/lib/auth/schemas';

export type LogoutOutcome = 'closed' | 'already-expired';

export async function fetchCsrfToken(): Promise<string> {
  try {
    const response = await apiClient.get('/auth/csrf');
    const parsed = csrfEnvelopeSchema.safeParse(response.data);
    if (!parsed.success) {
      throw new ApiError('server');
    }
    return parsed.data.data.csrf_token;
  } catch (error) {
    throw toApiError(error);
  }
}

export async function fetchMe(signal?: AbortSignal): Promise<AuthUser> {
  try {
    const response = await apiClient.get('/auth/me', { signal });
    const parsed = authUserEnvelopeSchema.safeParse(response.data);
    if (!parsed.success) {
      throw new ApiError('server');
    }
    return parsed.data.data;
  } catch (error) {
    throw toApiError(error);
  }
}

export async function login(credentials: LoginCredentials): Promise<AuthUser> {
  const validated = loginCredentialsSchema.safeParse(credentials);
  if (!validated.success) {
    throw new ApiError('validation');
  }
  try {
    const csrfToken = await fetchCsrfToken();
    const response = await apiClient.post('/auth/login', validated.data, {
      headers: { 'X-CSRF-TOKEN': csrfToken },
    });
    const parsed = authUserEnvelopeSchema.safeParse(response.data);
    if (!parsed.success) {
      throw new ApiError('server');
    }
    return parsed.data.data;
  } catch (error) {
    throw toApiError(error);
  }
}

export async function logoutSession(): Promise<LogoutOutcome> {
  try {
    const csrfToken = await fetchCsrfToken();
    await apiClient.delete('/auth/session', { headers: { 'X-CSRF-TOKEN': csrfToken } });
    return 'closed';
  } catch (error) {
    const apiError = toApiError(error);
    if (apiError.kind === 'unauthenticated') {
      return 'already-expired';
    }
    throw apiError;
  }
}

export async function sendEmailVerificationNotification(): Promise<void> {
  try {
    const csrfToken = await fetchCsrfToken();
    await apiClient.post('/auth/email/verification-notification', undefined, {
      headers: { 'X-CSRF-TOKEN': csrfToken },
    });
  } catch (error) {
    throw toApiError(error);
  }
}
