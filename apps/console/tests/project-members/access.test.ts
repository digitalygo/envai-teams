import { describe, expect, it } from 'vitest';
import {
  isImplicitAdminRow,
  isRemovableRow,
  matchCandidates,
  mergeProjectAccess,
  normalizeMatchText,
  projectAccessCandidates,
} from '@/lib/project-members/access';
import type { ProjectAssignment } from '@/lib/project-members/schemas';
import {
  accentUser,
  adminOther,
  adminSelf,
  assignedUser,
  assignmentAdminSelf,
  assignmentAssignedUser,
  assignmentFor,
  defaultCompanyMembers,
  homonymOne,
  homonymTwo,
} from './fixtures';

describe('project access merging', () => {
  it('unions explicit assignments with all company admins and dedupes redundant admin rows', () => {
    const rows = mergeProjectAccess({
      companyMembers: defaultCompanyMembers(),
      assignments: [assignmentAssignedUser, assignmentAdminSelf],
    });

    expect(rows.map((row) => row.userId)).toEqual([
      adminSelf.user_id,
      adminOther.user_id,
      assignedUser.user_id,
    ]);
    const selfRow = rows.find((row) => row.userId === adminSelf.user_id);
    expect(selfRow?.assignmentId).toBe(assignmentAdminSelf.id);
    expect(isImplicitAdminRow(selfRow!)).toBe(true);
    expect(isRemovableRow(selfRow!)).toBe(false);
    const assignedRow = rows.find((row) => row.userId === assignedUser.user_id);
    expect(isImplicitAdminRow(assignedRow!)).toBe(false);
    expect(isRemovableRow(assignedRow!)).toBe(true);
  });

  it('keeps every admin visible even when nobody is explicitly assigned', () => {
    const rows = mergeProjectAccess({
      companyMembers: defaultCompanyMembers(),
      assignments: [],
    });

    expect(rows.map((row) => row.userId)).toEqual([adminSelf.user_id, adminOther.user_id]);
    expect(rows.every((row) => isRemovableRow(row))).toBe(false);
  });

  it('does not treat an assignment without a current company member as access', () => {
    const orphan: ProjectAssignment = {
      ...assignmentFor(assignedUser, 'pmx_orphan'),
      user_id: 'usr_gone_from_company',
    };

    expect(() =>
      mergeProjectAccess({
        companyMembers: defaultCompanyMembers(),
        assignments: [orphan],
      }),
    ).toThrowError(expect.objectContaining({ kind: 'server' }));
  });

  it('orders rows deterministically with admins first', () => {
    const rows = mergeProjectAccess({
      companyMembers: [assignedUser, homonymTwo, homonymOne, adminOther, adminSelf],
      assignments: [
        assignmentFor(homonymTwo, 'pmx_two'),
        assignmentFor(assignedUser, 'pmx_one'),
        assignmentFor(homonymOne, 'pmx_three'),
      ],
    });

    expect(rows.map((row) => row.userId)).toEqual([
      adminSelf.user_id,
      adminOther.user_id,
      homonymOne.user_id,
      homonymTwo.user_id,
      assignedUser.user_id,
    ]);
  });

  it('prefers the admin label when duplicate company rows disagree on role', () => {
    const rows = mergeProjectAccess({
      companyMembers: [
        { ...adminSelf, id: 'cmb_dup_user', role: 'user' },
        { ...adminSelf, id: 'cmb_dup_admin', role: 'admin' },
      ],
      assignments: [],
    });

    expect(rows).toHaveLength(1);
    expect(rows[0]?.companyRole).toBe('admin');
    expect(isRemovableRow(rows[0]!)).toBe(false);

    const reversed = mergeProjectAccess({
      companyMembers: [
        { ...adminSelf, id: 'cmb_dup_admin', role: 'admin' },
        { ...adminSelf, id: 'cmb_dup_user', role: 'user' },
      ],
      assignments: [],
    });

    expect(reversed).toHaveLength(1);
    expect(reversed[0]?.companyRole).toBe('admin');
  });
});

describe('candidate matching', () => {
  const rows = mergeProjectAccess({
    companyMembers: defaultCompanyMembers(),
    assignments: [assignmentAssignedUser, assignmentAdminSelf],
  });
  const candidates = projectAccessCandidates({
    companyMembers: defaultCompanyMembers(),
    rows,
  });

  it('offers only unassigned ordinary members, never admins or assigned users', () => {
    expect(candidates.map((candidate) => candidate.userId)).toEqual([
      accentUser.user_id,
      homonymOne.user_id,
      homonymTwo.user_id,
    ]);
  });

  it('normalizes case and diacritics for matching', () => {
    expect(normalizeMatchText('  José ÁLVAREZ ')).toBe('jose alvarez');
    expect(matchCandidates(candidates, 'JOSE alvarez').map((c) => c.userId)).toEqual([
      accentUser.user_id,
    ]);
    expect(matchCandidates(candidates, 'jose.alvarez@example').map((c) => c.userId)).toEqual([
      accentUser.user_id,
    ]);
  });

  it('keeps homonyms as distinct candidates distinguished by email', () => {
    const matches = matchCandidates(candidates, 'mario rossi');

    expect(matches).toHaveLength(2);
    expect(matches.map((candidate) => candidate.email)).toEqual([
      homonymOne.email,
      homonymTwo.email,
    ]);
    expect(matches[0]?.userId).not.toBe(matches[1]?.userId);
  });

  it('returns nothing for blank or unmatched queries', () => {
    expect(matchCandidates(candidates, '')).toEqual([]);
    expect(matchCandidates(candidates, '   ')).toEqual([]);
    expect(matchCandidates(candidates, 'nessun-corrispondente')).toEqual([]);
  });
});
