import { describe, expect, it } from 'vitest';
import {
  canCreateCompanyProject,
  emptyProjectFormState,
  isProjectFormDirty,
  projectCreatePayload,
  projectFormIssues,
} from '@/lib/tenancy/project-creation';
import { secondaryCompany, testCompany } from './helpers';

const rolelessCompany = { ...testCompany, id: 'cmp_01j7abcdefghjkmnpqrstvwxyz', role: null };

describe('canCreateCompanyProject', () => {
  it('allows company admins of the selected company', () => {
    expect(
      canCreateCompanyProject({ company: testCompany, emailVerified: true, isSuperAdmin: false }),
    ).toBe(true);
    expect(
      canCreateCompanyProject({
        company: secondaryCompany,
        emailVerified: true,
        isSuperAdmin: false,
      }),
    ).toBe(false);
  });

  it('allows global super admins even without a company role', () => {
    expect(
      canCreateCompanyProject({
        company: rolelessCompany,
        emailVerified: true,
        isSuperAdmin: true,
      }),
    ).toBe(true);
    expect(
      canCreateCompanyProject({
        company: secondaryCompany,
        emailVerified: true,
        isSuperAdmin: true,
      }),
    ).toBe(true);
  });

  it('never grants permission on a missing company role alone', () => {
    expect(
      canCreateCompanyProject({
        company: rolelessCompany,
        emailVerified: true,
        isSuperAdmin: false,
      }),
    ).toBe(false);
    expect(
      canCreateCompanyProject({
        company: { ...testCompany, role: undefined },
        emailVerified: true,
        isSuperAdmin: false,
      }),
    ).toBe(false);
  });

  it('never grants permission without a company or without a verified email', () => {
    expect(
      canCreateCompanyProject({ company: null, emailVerified: true, isSuperAdmin: true }),
    ).toBe(false);
    expect(
      canCreateCompanyProject({ company: testCompany, emailVerified: false, isSuperAdmin: true }),
    ).toBe(false);
  });
});

describe('project form state', () => {
  it('starts clean and reports edits as dirty', () => {
    expect(emptyProjectFormState()).toEqual({ name: '', description: '' });
    expect(isProjectFormDirty(emptyProjectFormState())).toBe(false);
    expect(isProjectFormDirty({ name: 'Operativo', description: '' })).toBe(true);
    expect(isProjectFormDirty({ name: '', description: 'Note' })).toBe(true);
  });

  it('requires a name and enforces the server length limits', () => {
    expect(projectFormIssues({ name: '', description: '' })).toEqual(['nameRequired']);
    expect(projectFormIssues({ name: '   ', description: '' })).toEqual(['nameRequired']);
    expect(projectFormIssues({ name: 'a'.repeat(256), description: '' })).toEqual(['nameTooLong']);
    expect(projectFormIssues({ name: 'a'.repeat(255), description: '' })).toEqual([]);
    expect(projectFormIssues({ name: 'Operativo', description: 'd'.repeat(5001) })).toEqual([
      'descriptionTooLong',
    ]);
    expect(projectFormIssues({ name: 'Operativo', description: 'd'.repeat(5000) })).toEqual([]);
    expect(projectFormIssues({ name: ' '.repeat(256), description: 'e'.repeat(5001) })).toEqual([
      'nameRequired',
      'nameTooLong',
      'descriptionTooLong',
    ]);
  });

  it('counts unicode code points like the server length limits', () => {
    expect(projectFormIssues({ name: '🚀'.repeat(255), description: '' })).toEqual([]);
    expect(projectFormIssues({ name: 'a'.repeat(254) + '🚀', description: '' })).toEqual([]);
    expect(projectFormIssues({ name: '🚀'.repeat(256), description: '' })).toEqual(['nameTooLong']);
    expect(projectFormIssues({ name: 'a'.repeat(255) + '🚀', description: '' })).toEqual([
      'nameTooLong',
    ]);
    expect(projectFormIssues({ name: 'Operativo', description: '🚀'.repeat(5000) })).toEqual([]);
    expect(projectFormIssues({ name: 'Operativo', description: 'd'.repeat(4999) + '🚀' })).toEqual(
      [],
    );
    expect(projectFormIssues({ name: 'Operativo', description: '🚀'.repeat(5001) })).toEqual([
      'descriptionTooLong',
    ]);
  });

  it('sends only the name and the nullable description', () => {
    expect(projectCreatePayload({ name: 'Operativo', description: 'Ricerca' })).toEqual({
      name: 'Operativo',
      description: 'Ricerca',
    });
    expect(projectCreatePayload({ name: 'Operativo', description: '' })).toEqual({
      name: 'Operativo',
      description: null,
    });
    expect(Object.keys(projectCreatePayload(emptyProjectFormState())).sort()).toEqual([
      'description',
      'name',
    ]);
  });
});
