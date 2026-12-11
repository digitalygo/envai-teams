import { ApiError } from '@/lib/api/errors';
import type { CompanyMember, CompanyMemberRole } from '@/lib/company-members/schemas';
import type { ProjectAssignment } from './schemas';

export type ProjectAccessRow = {
  userId: string;
  name: string | null;
  email: string | null;
  companyRole: CompanyMemberRole;
  assignmentId: string | null;
};

export type AssignCandidate = {
  userId: string;
  name: string | null;
  email: string | null;
  searchText: string;
};

export function normalizeMatchText(value: string): string {
  return value
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase()
    .trim();
}

export function isImplicitAdminRow(row: ProjectAccessRow): boolean {
  return row.companyRole === 'admin';
}

export function isRemovableRow(row: ProjectAccessRow): boolean {
  return row.assignmentId !== null && row.companyRole !== 'admin';
}

function compareTexts(a: string, b: string): number {
  if (a === b) {
    return 0;
  }
  return a < b ? -1 : 1;
}

function compareRows(a: ProjectAccessRow, b: ProjectAccessRow): number {
  const roleRank = (row: ProjectAccessRow): number => (row.companyRole === 'admin' ? 0 : 1);
  return (
    roleRank(a) - roleRank(b) ||
    compareTexts(normalizeMatchText(a.name ?? ''), normalizeMatchText(b.name ?? '')) ||
    compareTexts(normalizeMatchText(a.email ?? ''), normalizeMatchText(b.email ?? '')) ||
    compareTexts(a.userId, b.userId)
  );
}

function compareCandidates(a: AssignCandidate, b: AssignCandidate): number {
  return (
    compareTexts(normalizeMatchText(a.name ?? ''), normalizeMatchText(b.name ?? '')) ||
    compareTexts(normalizeMatchText(a.email ?? ''), normalizeMatchText(b.email ?? '')) ||
    compareTexts(a.userId, b.userId)
  );
}

function preferredMember(a: CompanyMember, b: CompanyMember): CompanyMember {
  if (a.role !== 'admin' && b.role === 'admin') {
    return b;
  }
  return a;
}

export function mergeProjectAccess(args: {
  companyMembers: readonly CompanyMember[];
  assignments: readonly ProjectAssignment[];
}): ProjectAccessRow[] {
  const membersByUserId = new Map<string, CompanyMember>();
  for (const member of args.companyMembers) {
    const existing = membersByUserId.get(member.user_id);
    membersByUserId.set(
      member.user_id,
      existing === undefined ? member : preferredMember(existing, member),
    );
  }
  const assignmentByUserId = new Map<string, ProjectAssignment>();
  for (const assignment of args.assignments) {
    if (!membersByUserId.has(assignment.user_id)) {
      throw new ApiError('server');
    }
    assignmentByUserId.set(assignment.user_id, assignment);
  }
  const rows: ProjectAccessRow[] = [];
  for (const [userId, member] of membersByUserId) {
    const assignment = assignmentByUserId.get(userId);
    if (member.role === 'user' && assignment === undefined) {
      continue;
    }
    rows.push({
      userId,
      name: member.name ?? assignment?.name ?? null,
      email: member.email ?? assignment?.email ?? null,
      companyRole: member.role,
      assignmentId: assignment?.id ?? null,
    });
  }
  return rows.sort(compareRows);
}

export function projectAccessCandidates(args: {
  companyMembers: readonly CompanyMember[];
  rows: readonly ProjectAccessRow[];
}): AssignCandidate[] {
  const rowUserIds = new Set(args.rows.map((row) => row.userId));
  const seenUserIds = new Set<string>();
  const candidates: AssignCandidate[] = [];
  for (const member of args.companyMembers) {
    if (
      member.role !== 'user' ||
      rowUserIds.has(member.user_id) ||
      seenUserIds.has(member.user_id)
    ) {
      continue;
    }
    seenUserIds.add(member.user_id);
    candidates.push({
      userId: member.user_id,
      name: member.name,
      email: member.email,
      searchText: normalizeMatchText(`${member.name ?? ''} ${member.email ?? ''}`),
    });
  }
  return candidates.sort(compareCandidates);
}

export function matchCandidates(
  candidates: readonly AssignCandidate[],
  query: string,
): AssignCandidate[] {
  const needle = normalizeMatchText(query);
  if (needle === '') {
    return [];
  }
  return candidates
    .filter((candidate) => candidate.searchText.includes(needle))
    .sort(compareCandidates);
}
