import { MutationObserver, type QueryKey } from '@tanstack/react-query';
import { waitFor } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  createTestQueryClient,
  secondaryCompany,
  secondaryProject,
  testCompany,
  testProject,
  testUser,
} from './helpers';

const scopeAKey = managementQueryKey(
  { companyId: testCompany.id, projectId: testProject.id },
  'teams',
);
const scopeBKey = managementQueryKey(
  { companyId: secondaryCompany.id, projectId: secondaryProject.id },
  'teams',
);

function seedTenantData(queryClient: ReturnType<typeof createTestQueryClient>): void {
  queryClient.setQueryData(scopeAKey, [{ id: 'team_1' }]);
  queryClient.setQueryData(scopeBKey, [{ id: 'team_2' }]);
  queryClient.setQueryData(sessionQueryKey, testUser);
}

function rejectOnce(error: ApiError): () => Promise<unknown> {
  return () => Promise.reject(error);
}

async function runMutation(
  queryClient: ReturnType<typeof createTestQueryClient>,
  options: { mutationKey?: QueryKey; error: ApiError },
): Promise<void> {
  const observer = new MutationObserver(queryClient, {
    mutationKey: options.mutationKey,
    mutationFn: rejectOnce(options.error),
    retry: false,
  });
  await observer.mutate(undefined).catch(() => undefined);
  await waitFor(() => expect(observer.getCurrentResult().isError).toBe(true));
}

describe('management unauthorized handling', () => {
  it('clears every management cache and invalidates the session on a management query 401', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await queryClient.prefetchQuery({
      queryKey: scopeAKey,
      queryFn: rejectOnce(new ApiError('unauthenticated', 401)),
    });

    await waitFor(() => expect(queryClient.getQueryData(scopeAKey)).toBeUndefined());
    expect(queryClient.getQueryData(scopeBKey)).toBeUndefined();
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(true);
  });

  it('clears every management cache and invalidates the session on a resource mutation 401', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await runMutation(queryClient, { error: new ApiError('unauthenticated', 401) });

    await waitFor(() => expect(queryClient.getQueryData(scopeAKey)).toBeUndefined());
    expect(queryClient.getQueryData(scopeBKey)).toBeUndefined();
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(true);
  });

  it('clears every management cache for a keyed management mutation 401', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await runMutation(queryClient, {
      mutationKey: managementQueryKey(
        { companyId: testCompany.id, projectId: testProject.id },
        'teams',
        'create',
      ),
      error: new ApiError('unauthenticated', 401),
    });

    await waitFor(() => expect(queryClient.getQueryData(scopeAKey)).toBeUndefined());
    expect(queryClient.getQueryData(scopeBKey)).toBeUndefined();
  });

  it('keeps every cache untouched for session mutation 401 such as invalid credentials', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await runMutation(queryClient, {
      mutationKey: ['auth', 'login'],
      error: new ApiError('unauthenticated', 401),
    });

    expect(queryClient.getQueryData(scopeAKey)).toEqual([{ id: 'team_1' }]);
    expect(queryClient.getQueryData(scopeBKey)).toEqual([{ id: 'team_2' }]);
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(false);
  });

  it('keeps every cache untouched for non management queries', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await queryClient.prefetchQuery({
      queryKey: ['misc', 'lookup'],
      queryFn: rejectOnce(new ApiError('unauthenticated', 401)),
    });

    expect(queryClient.getQueryData(scopeAKey)).toEqual([{ id: 'team_1' }]);
    expect(queryClient.getQueryData(scopeBKey)).toEqual([{ id: 'team_2' }]);
    expect(queryClient.getQueryData(sessionQueryKey)).toEqual(testUser);
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(false);
  });

  it('keeps every cache untouched for non 401 management failures', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await queryClient.prefetchQuery({
      queryKey: scopeAKey,
      queryFn: rejectOnce(new ApiError('unavailable', 503)),
    });

    expect(queryClient.getQueryData(scopeBKey)).toEqual([{ id: 'team_2' }]);
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(false);
  });

  it('keeps the typed email verification 403 out of the unauthorized handling', async () => {
    const queryClient = createTestQueryClient();
    seedTenantData(queryClient);

    await queryClient.prefetchQuery({
      queryKey: scopeAKey,
      queryFn: rejectOnce(new ApiError('emailNotVerified', 403, {}, 'email_not_verified')),
    });

    expect(queryClient.getQueryData(scopeBKey)).toEqual([{ id: 'team_2' }]);
    expect(queryClient.getQueryState(sessionQueryKey)?.isInvalidated).toBe(false);
  });
});
