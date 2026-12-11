import { apiClient } from '@/lib/api/client';
import { ApiError, toApiError } from '@/lib/api/errors';
import {
  authUserEnvelopeSchema,
  csrfEnvelopeSchema,
  emailVerificationEnvelopeSchema,
  invitationRegistrationSchema,
  invitationResolutionSchema,
  invitationTokenSchema,
  loginCredentialsSchema,
  publicRegistrationSchema,
  registrationEmailIsValid,
  registrationPasswordsMatch,
  type AuthUser,
  type InvitationRegistration,
  type InvitationResolution,
  type LoginCredentials,
  type PublicRegistration,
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

export async function verifyEmailFromSignedUrl(signedUrl: string): Promise<void> {
  try {
    const response = await apiClient.get(signedUrl);
    if (response.status !== 200) {
      throw new ApiError('server');
    }
    const parsed = emailVerificationEnvelopeSchema.safeParse(response.data);
    if (!parsed.success || parsed.data.data.email_verified !== true) {
      throw new ApiError('server');
    }
  } catch (error) {
    throw toApiError(error);
  }
}

type AuthMutationStatus = 200 | 201;

async function postForAuthUser(
  path: string,
  body: unknown,
  expectedStatus: AuthMutationStatus,
): Promise<AuthUser> {
  try {
    const csrfToken = await fetchCsrfToken();
    const response = await apiClient.post(path, body, {
      headers: { 'X-CSRF-TOKEN': csrfToken },
    });
    if (response.status !== expectedStatus) {
      throw new ApiError('server');
    }
    const parsed = authUserEnvelopeSchema.safeParse(response.data);
    if (!parsed.success) {
      throw new ApiError('server');
    }
    return parsed.data.data;
  } catch (error) {
    throw toApiError(error);
  }
}

export async function registerAccount(input: PublicRegistration): Promise<AuthUser> {
  const validated = publicRegistrationSchema.safeParse(input);
  if (
    !validated.success ||
    !registrationEmailIsValid(validated.data.email) ||
    !registrationPasswordsMatch(validated.data.password, validated.data.password_confirmation)
  ) {
    throw new ApiError('validation');
  }
  return postForAuthUser('/auth/register', validated.data, 201);
}

export async function registerFromInvitation(input: InvitationRegistration): Promise<AuthUser> {
  const validated = invitationRegistrationSchema.safeParse(input);
  if (
    !validated.success ||
    !registrationEmailIsValid(validated.data.email) ||
    !registrationPasswordsMatch(validated.data.password, validated.data.password_confirmation)
  ) {
    throw new ApiError('validation');
  }
  return postForAuthUser('/auth/register-from-invitation', validated.data, 201);
}

export async function acceptInvitation(token: string): Promise<AuthUser> {
  const validated = invitationTokenSchema.safeParse(token);
  if (!validated.success) {
    throw new ApiError('validation');
  }
  return postForAuthUser('/invitations/accept', { token: validated.data }, 200);
}

export async function resolveInvitation(
  token: string,
  signal?: AbortSignal,
): Promise<InvitationResolution> {
  const validated = invitationTokenSchema.safeParse(token);
  if (!validated.success) {
    throw new ApiError('validation');
  }
  try {
    const csrfToken = await fetchCsrfToken();
    const response = await apiClient.post(
      '/invitations/resolve',
      { token: validated.data },
      { headers: { 'X-CSRF-TOKEN': csrfToken }, signal },
    );
    if (response.status !== 200) {
      throw new ApiError('server');
    }
    const parsed = invitationResolutionSchema.safeParse(response.data);
    if (!parsed.success) {
      throw new ApiError('server');
    }
    return parsed.data.data;
  } catch (error) {
    throw toApiError(error);
  }
}
