import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, toApiError } from '@/lib/api/errors';
import type {
  AuthUser,
  InvitationRegistration,
  InvitationResolution,
  LoginCredentials,
  PublicRegistration,
} from '@/lib/auth/schemas';
import {
  acceptInvitation,
  fetchMe,
  login,
  logoutSession,
  registerAccount,
  registerFromInvitation,
  resolveInvitation,
  sendEmailVerificationNotification,
  type LogoutOutcome,
} from '@/lib/auth/service';
import { clearManagementCache } from '@/lib/tenancy/query-keys';

export const sessionQueryKey = ['auth', 'session'] as const;

const loginMutationKey = ['auth', 'login'] as const;
const logoutMutationKey = ['auth', 'logout'] as const;
const resendVerificationMutationKey = ['auth', 'resend-verification'] as const;
const registerMutationKey = ['auth', 'register'] as const;
const registerFromInvitationMutationKey = ['auth', 'register-from-invitation'] as const;
const acceptInvitationMutationKey = ['auth', 'accept-invitation'] as const;

export type RegistrationDraft = {
  name: string;
  email: string;
  password: string;
  passwordConfirmation: string;
};

export type PublicRegistrationDraft = RegistrationDraft & { companyName: string };

export async function clearCachedSession(queryClient: QueryClient): Promise<void> {
  await queryClient.cancelQueries({ queryKey: sessionQueryKey });
  queryClient.removeQueries({ queryKey: sessionQueryKey });
  await clearManagementCache(queryClient);
}

export function useSession() {
  return useQuery<AuthUser, ApiError>({
    queryKey: sessionQueryKey,
    queryFn: ({ signal }) => fetchMe(signal),
    retry: false,
    staleTime: 0,
    refetchOnMount: 'always',
    refetchOnWindowFocus: true,
    refetchOnReconnect: true,
  });
}

export type SessionView =
  | { status: 'loading' }
  | { status: 'unauthenticated' }
  | { status: 'failed'; error: ApiError }
  | { status: 'authenticated'; user: AuthUser };

type SessionQueryState = {
  data: AuthUser | undefined;
  error: ApiError | null;
  isFetchedAfterMount: boolean;
};

export function sessionViewFor(session: SessionQueryState): SessionView {
  if (!session.isFetchedAfterMount) {
    return { status: 'loading' };
  }
  if (session.error?.kind === 'unauthenticated') {
    return { status: 'unauthenticated' };
  }
  if (session.error !== null) {
    return { status: 'failed', error: session.error };
  }
  if (session.data !== undefined) {
    return { status: 'authenticated', user: session.data };
  }
  return { status: 'loading' };
}

export function useLogin() {
  const queryClient = useQueryClient();
  return useMutation<AuthUser, ApiError, LoginCredentials>({
    mutationKey: loginMutationKey,
    mutationFn: (credentials) => login(credentials),
    gcTime: 0,
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: sessionQueryKey });
    },
    onSuccess: async () => {
      await clearCachedSession(queryClient);
    },
  });
}

export function useLogout() {
  const queryClient = useQueryClient();
  return useMutation<LogoutOutcome, ApiError, void>({
    mutationKey: logoutMutationKey,
    mutationFn: () => logoutSession(),
    onSuccess: async () => {
      await clearCachedSession(queryClient);
    },
  });
}

export function useResendVerification() {
  return useMutation<void, ApiError, void>({
    mutationKey: resendVerificationMutationKey,
    mutationFn: () => sendEmailVerificationNotification(),
  });
}

export function useRegisterAccount(getDraft: () => PublicRegistrationDraft) {
  const queryClient = useQueryClient();
  return useMutation<AuthUser, ApiError, void>({
    mutationKey: registerMutationKey,
    mutationFn: () => {
      const draft = getDraft();
      return registerAccount({
        name: draft.name,
        email: draft.email,
        company_name: draft.companyName,
        password: draft.password,
        password_confirmation: draft.passwordConfirmation,
      } satisfies PublicRegistration);
    },
    gcTime: 0,
    retry: false,
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: sessionQueryKey });
    },
    onSuccess: async () => {
      await clearCachedSession(queryClient);
    },
  });
}

export function useRegisterFromInvitation(
  getToken: () => string | null,
  getDraft: () => RegistrationDraft,
) {
  const queryClient = useQueryClient();
  return useMutation<AuthUser, ApiError, void>({
    mutationKey: registerFromInvitationMutationKey,
    mutationFn: () => {
      const token = getToken();
      if (token === null) {
        throw new ApiError('validation');
      }
      const draft = getDraft();
      return registerFromInvitation({
        token,
        name: draft.name,
        email: draft.email,
        password: draft.password,
        password_confirmation: draft.passwordConfirmation,
      } satisfies InvitationRegistration);
    },
    gcTime: 0,
    retry: false,
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: sessionQueryKey });
    },
    onSuccess: async () => {
      await clearCachedSession(queryClient);
    },
  });
}

export function useAcceptInvitation(getToken: () => string | null) {
  const queryClient = useQueryClient();
  return useMutation<AuthUser, ApiError, void>({
    mutationKey: acceptInvitationMutationKey,
    mutationFn: () => {
      const token = getToken();
      if (token === null) {
        throw new ApiError('validation');
      }
      return acceptInvitation(token);
    },
    gcTime: 0,
    retry: false,
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: sessionQueryKey });
    },
    onSuccess: async () => {
      await clearCachedSession(queryClient);
    },
  });
}

export type InvitationResolutionState =
  | { status: 'idle' }
  | { status: 'pending' }
  | { status: 'resolved'; resolution: InvitationResolution }
  | { status: 'failed'; error: ApiError };

export type InvitationResolutionHandle = {
  state: InvitationResolutionState;
  retry: () => void;
};

export function useInvitationResolution(getToken: () => string | null): InvitationResolutionHandle {
  const getTokenRef = useRef(getToken);
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<InvitationResolutionState>({ status: 'idle' });

  useEffect(() => {
    getTokenRef.current = getToken;
  });

  useEffect(() => {
    const token = getTokenRef.current();
    if (token === null) {
      setState({ status: 'idle' });
      return;
    }
    const controller = new AbortController();
    let active = true;
    setState({ status: 'pending' });
    resolveInvitation(token, controller.signal).then(
      (resolution) => {
        if (!active) {
          return;
        }
        setState({ status: 'resolved', resolution });
      },
      (error: unknown) => {
        if (!active) {
          return;
        }
        setState({ status: 'failed', error: toApiError(error) });
      },
    );
    return () => {
      active = false;
      controller.abort();
    };
  }, [attempt]);

  const retry = useCallback(() => {
    setAttempt((current) => current + 1);
  }, []);

  return { state, retry };
}
