import type { QueryClient, QueryKey } from '@tanstack/react-query';

export const managementRootKey = ['management'] as const;

export type TenancyScope = {
  companyId: string;
  projectId: string;
};

export type ManagementQueryScope = Partial<TenancyScope> | null;

export function managementQueryKey(
  scope: ManagementQueryScope,
  ...path: readonly string[]
): QueryKey {
  return [managementRootKey[0], scope?.companyId ?? '*', scope?.projectId ?? '*', ...path];
}

export function isManagementQueryKey(key: QueryKey | undefined): boolean {
  return key !== undefined && key.length > 0 && key[0] === managementRootKey[0];
}

export function isManagementMutationKey(key: QueryKey | undefined): boolean {
  return key === undefined || key.length === 0 || isManagementQueryKey(key);
}

export function matchesQueryPrefix(key: QueryKey, prefix: QueryKey): boolean {
  if (prefix.length > key.length) {
    return false;
  }
  return prefix.every((segment, index) => key[index] === segment);
}

export function isCompanyScopedQueryKey(key: QueryKey, companyId: string): boolean {
  return key.length > 1 && key[0] === managementRootKey[0] && key[1] === companyId;
}

export function companyQueryKey(): QueryKey {
  return managementQueryKey(null, 'companies');
}

export function projectListQueryKey(companyId: string | null): QueryKey {
  return managementQueryKey({ companyId: companyId ?? undefined }, 'projects');
}

export type ClearManagementCacheOptions = {
  scope?: TenancyScope | null;
};

export async function clearCompanyManagementCache(
  queryClient: QueryClient,
  companyId: string,
): Promise<void> {
  const matchesTarget = (query: { queryKey: QueryKey }): boolean =>
    isCompanyScopedQueryKey(query.queryKey, companyId);
  await queryClient.cancelQueries({ queryKey: managementRootKey, predicate: matchesTarget });
  queryClient.removeQueries({ queryKey: managementRootKey, predicate: matchesTarget });
}

export async function clearManagementCache(
  queryClient: QueryClient,
  options: ClearManagementCacheOptions = {},
): Promise<void> {
  const target =
    options.scope === undefined || options.scope === null
      ? managementRootKey
      : managementQueryKey(options.scope);
  const matchesTarget = (query: { queryKey: QueryKey }): boolean =>
    matchesQueryPrefix(query.queryKey, target);
  await queryClient.cancelQueries({ queryKey: managementRootKey, predicate: matchesTarget });
  queryClient.removeQueries({ queryKey: managementRootKey, predicate: matchesTarget });
}
