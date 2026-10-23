import { useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import type { ApiError } from '@/lib/api/errors';
import type { AuthUser, LoginCredentials } from '@/lib/auth/schemas';
import {
  fetchMe,
  login,
  logoutSession,
  sendEmailVerificationNotification,
  type LogoutOutcome,
} from '@/lib/auth/service';
import { clearManagementCache } from '@/lib/tenancy/query-keys';

export const sessionQueryKey = ['auth', 'session'] as const;

const loginMutationKey = ['auth', 'login'] as const;
const logoutMutationKey = ['auth', 'logout'] as const;
const resendVerificationMutationKey = ['auth', 'resend-verification'] as const;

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
