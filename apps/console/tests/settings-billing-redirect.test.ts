import { describe, expect, it } from 'vitest';
import { legacyBillingTarget } from '@/components/settings/billing-bookmark-redirect';
import { testCompany, testProject } from './helpers';

function target(overrides: Partial<Parameters<typeof legacyBillingTarget>[0]> = {}) {
  return legacyBillingTarget({
    emailVerified: true,
    isSuperAdmin: false,
    companyRole: 'admin',
    selectedCompanyId: testCompany.id,
    projects: [testProject],
    projectId: testProject.id,
    requestedCompanyId: testCompany.id,
    requestedProjectId: testProject.id,
    searchParams: new URLSearchParams(
      `company=${testCompany.id}&project=${testProject.id}&draft=discard`,
    ),
    ...overrides,
  });
}

describe('legacy billing bookmark target', () => {
  it('sends wallet managers to company settings with company scope only', () => {
    expect(target()).toBe(`/settings/company/billing?company=${testCompany.id}`);
  });

  it('sends assigned users to the selected project settings', () => {
    expect(target({ companyRole: 'user' })).toBe(
      `/settings/project?company=${testCompany.id}&project=${testProject.id}`,
    );
  });

  it('preserves an explicitly requested project for the project not found state', () => {
    expect(target({ companyRole: 'user', requestedProjectId: 'prj_missing' })).toBe(
      `/settings/project?company=${testCompany.id}&project=prj_missing`,
    );
  });

  it('uses the first assigned project when the legacy bookmark has no project', () => {
    expect(
      target({
        companyRole: 'user',
        projectId: null,
        requestedProjectId: null,
        searchParams: new URLSearchParams(`company=${testCompany.id}`),
      }),
    ).toBe(`/settings/project?company=${testCompany.id}&project=${testProject.id}`);
  });

  it('keeps unknown companies on the company error route', () => {
    expect(
      target({
        companyRole: null,
        selectedCompanyId: null,
        requestedCompanyId: 'cmp_missing',
        requestedProjectId: 'prj_missing',
      }),
    ).toBe('/settings/company/billing?company=cmp_missing');
  });

  it('keeps unverified accounts on the company page without project scope', () => {
    expect(target({ emailVerified: false })).toBe(
      `/settings/company/billing?company=${testCompany.id}`,
    );
  });

  it('allows a super admin to manage any company wallet', () => {
    expect(target({ isSuperAdmin: true, companyRole: 'user' })).toBe(
      `/settings/company/billing?company=${testCompany.id}`,
    );
  });
});
