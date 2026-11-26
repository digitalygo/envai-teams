import { MutationCache, QueryCache, QueryClient, type DefaultOptions } from '@tanstack/react-query';
import { toApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import {
  clearManagementCache,
  isManagementMutationKey,
  isManagementQueryKey,
} from '@/lib/tenancy/query-keys';

function isUnauthenticated(error: unknown): boolean {
  return toApiError(error).kind === 'unauthenticated';
}

async function handleManagementUnauthorized(queryClient: QueryClient): Promise<void> {
  await clearManagementCache(queryClient);
  await queryClient.invalidateQueries({ queryKey: sessionQueryKey });
}

export function createQueryClient(defaultOptions: DefaultOptions = {}): QueryClient {
  const queryClient = new QueryClient({
    defaultOptions,
    queryCache: new QueryCache({
      onError: (error, query) => {
        if (isManagementQueryKey(query.queryKey) && isUnauthenticated(error)) {
          void handleManagementUnauthorized(queryClient);
        }
      },
    }),
    mutationCache: new MutationCache({
      onError: (error, variables, context, mutation) => {
        if (isManagementMutationKey(mutation.options.mutationKey) && isUnauthenticated(error)) {
          void handleManagementUnauthorized(queryClient);
        }
      },
    }),
  });
  return queryClient;
}
