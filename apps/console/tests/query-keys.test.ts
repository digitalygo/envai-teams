import { describe, expect, it } from 'vitest';
import {
  companyQueryKey,
  isManagementMutationKey,
  isManagementQueryKey,
  managementQueryKey,
  matchesQueryPrefix,
  projectListQueryKey,
} from '@/lib/tenancy/query-keys';
import { secondaryCompany, testCompany } from './helpers';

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
