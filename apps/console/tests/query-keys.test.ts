import { describe, expect, it } from 'vitest';
import {
  clearCompanyManagementCache,
  companyQueryKey,
  isManagementMutationKey,
  isManagementQueryKey,
  managementQueryKey,
  matchesQueryPrefix,
  projectListQueryKey,
} from '@/lib/tenancy/query-keys';
import { createTestQueryClient, secondaryCompany, testCompany, testUser } from './helpers';

describe('management query keys', () => {
  it('builds scoped keys with wildcards for the missing scope halves', () => {
    expect(managementQueryKey(null, 'companies')).toEqual(['management', '*', '*', 'companies']);
    expect(managementQueryKey({ companyId: testCompany.id }, 'projects')).toEqual([
      'management',
      testCompany.id,
      '*',
      'projects',
    ]);
    expect(
      managementQueryKey({ companyId: testCompany.id, projectId: 'prj_1' }, 'teams', 'team_1'),
    ).toEqual(['management', testCompany.id, 'prj_1', 'teams', 'team_1']);
  });

  it('recognizes only management keys as management queries', () => {
    expect(isManagementQueryKey(managementQueryKey(null, 'companies'))).toBe(true);
    expect(isManagementQueryKey(['auth', 'session'])).toBe(false);
    expect(isManagementQueryKey([])).toBe(false);
    expect(isManagementQueryKey(undefined)).toBe(false);
  });

  it('treats unkeyed and management keyed mutations as management mutations', () => {
    expect(isManagementMutationKey(undefined)).toBe(true);
    expect(isManagementMutationKey([])).toBe(true);
    expect(isManagementMutationKey(managementQueryKey(null, 'teams'))).toBe(true);
    expect(isManagementMutationKey(['auth', 'login'])).toBe(false);
  });

  it('matches prefixes segment by segment and never the other way around', () => {
    const prefix = managementQueryKey({ companyId: testCompany.id });

    expect(
      matchesQueryPrefix(managementQueryKey({ companyId: testCompany.id }, 'teams'), prefix),
    ).toBe(true);
    expect(
      matchesQueryPrefix(managementQueryKey({ companyId: secondaryCompany.id }, 'teams'), prefix),
    ).toBe(false);
    expect(
      matchesQueryPrefix(prefix, managementQueryKey({ companyId: testCompany.id }, 'teams')),
    ).toBe(false);
  });

  it('exposes the shared company and project list keys', () => {
    expect(companyQueryKey()).toEqual(['management', '*', '*', 'companies']);
    expect(projectListQueryKey(testCompany.id)).toEqual([
      'management',
      testCompany.id,
      '*',
      'projects',
    ]);
    expect(projectListQueryKey(null)).toEqual(['management', '*', '*', 'projects']);
  });
});

describe('company management cache clearing', () => {
  it('clears every company scoped key while keeping the global companies key for revalidation', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(companyQueryKey(), [testCompany]);
    queryClient.setQueryData(projectListQueryKey(testCompany.id), []);
    queryClient.setQueryData(
      managementQueryKey({ companyId: testCompany.id }, 'company-members', testUser.id, '1'),
      { data: [] },
    );
    queryClient.setQueryData(
      managementQueryKey({ companyId: testCompany.id, projectId: 'prj_1' }, 'teams', 'team_1'),
      [],
    );
    queryClient.setQueryData(
      managementQueryKey({ companyId: secondaryCompany.id }, 'company-members', testUser.id, '1'),
      { data: [] },
    );

    await clearCompanyManagementCache(queryClient, testCompany.id);

    const keys = queryClient
      .getQueryCache()
      .getAll()
      .map((query) => query.queryKey);
    expect(keys.some((key) => key[1] === testCompany.id)).toBe(false);
    expect(keys).toContainEqual(companyQueryKey());
    expect(keys).toContainEqual(
      managementQueryKey({ companyId: secondaryCompany.id }, 'company-members', testUser.id, '1'),
    );
  });

  it('leaves other companies and non management keys untouched', async () => {
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(['auth', 'session'], { user: null });
    queryClient.setQueryData(
      managementQueryKey({ companyId: secondaryCompany.id, projectId: 'prj_2' }, 'teams'),
      [],
    );

    await clearCompanyManagementCache(queryClient, testCompany.id);

    const keys = queryClient
      .getQueryCache()
      .getAll()
      .map((query) => query.queryKey);
    expect(keys).toContainEqual(['auth', 'session']);
    expect(keys).toContainEqual(
      managementQueryKey({ companyId: secondaryCompany.id, projectId: 'prj_2' }, 'teams'),
    );
  });
});
