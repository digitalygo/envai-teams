import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { mutateResource, readResource } from '@/lib/api/request';
import { listCompanyMembers } from '@/lib/company-members/service';
import type { CompanyMember } from '@/lib/company-members/schemas';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  mergeProjectAccess,
  projectAccessCandidates,
  type AssignCandidate,
  type ProjectAccessRow,
} from './access';
import {
  projectAssignmentPageSchema,
  projectAssignmentSchema,
  type ProjectAssignment,
} from './schemas';

export type { ProjectAssignment, ProjectAssignmentPage } from './schemas';

export const projectMembersFetchPageSize = 100;
export const projectMembersMaxPages = 25;

export type ProjectMembersScope = {
  companyId: string;
  projectId: string;
  userId: string;
};

export type ProjectAccessSnapshot = {
  rows: ProjectAccessRow[];
  candidates: AssignCandidate[];
};

type TraversablePage<Item> = {
  data: Item[];
  meta: {
    current_page: number;
    last_page: number;
    per_page: number;
    total: number;
  };
};

function requireIdentifier(value: string): string {
  const identifier = value.trim();
  if (identifier === '') {
    throw new ApiError('notFound');
  }
  return identifier;
}

export function projectMembersQueryPrefix(scope: ProjectMembersScope) {
  return managementQueryKey(
    { companyId: scope.companyId, projectId: scope.projectId },
    'project-members',
    scope.userId,
  );
}

export function projectMembersQueryKey(scope: ProjectMembersScope) {
  return [...projectMembersQueryPrefix(scope), 'snapshot'];
}

async function collectAllPages<Item>(args: {
  fetchPage: (page: number) => Promise<TraversablePage<Item>>;
  userIdOf: (item: Item) => string;
}): Promise<Item[]> {
  const collected: Item[] = [];
  const seenUserIds = new Set<string>();
  let lastPage: number | null = null;
  let total: number | null = null;
  let page = 1;
  for (;;) {
    if (page > projectMembersMaxPages) {
      throw new ApiError('server');
    }
    const result = await args.fetchPage(page);
    if (result.meta.current_page !== page) {
      throw new ApiError('server');
    }
    if (lastPage === null) {
      lastPage = result.meta.last_page;
      total = result.meta.total;
    } else if (result.meta.last_page !== lastPage || result.meta.total !== total) {
      throw new ApiError('server');
    }
    for (const item of result.data) {
      const userId = args.userIdOf(item);
      if (seenUserIds.has(userId)) {
        throw new ApiError('server');
      }
      seenUserIds.add(userId);
      collected.push(item);
    }
    if (result.data.length === 0 && page < lastPage) {
      throw new ApiError('server');
    }
    if (page >= lastPage) {
      break;
    }
    page += 1;
  }
  if (total !== null && collected.length !== total) {
    throw new ApiError('server');
  }
  return collected;
}

export async function listAllCompanyMembers(args: {
  companyId: string;
  userId: string;
  signal?: AbortSignal;
}): Promise<CompanyMember[]> {
  const companyId = requireIdentifier(args.companyId);
  requireIdentifier(args.userId);
  return collectAllPages({
    fetchPage: (page) =>
      listCompanyMembers({
        companyId,
        page,
        perPage: projectMembersFetchPageSize,
        signal: args.signal,
      }),
    userIdOf: (member) => member.user_id,
  });
}

export async function listAllProjectAssignments(args: {
  companyId: string;
  projectId: string;
  userId: string;
  signal?: AbortSignal;
}): Promise<ProjectAssignment[]> {
  const companyId = requireIdentifier(args.companyId);
  const projectId = requireIdentifier(args.projectId);
  requireIdentifier(args.userId);
  return collectAllPages({
    fetchPage: async (page) => {
      const result = await readResource({
        path: `/projects/${encodeURIComponent(projectId)}/members`,
        params: { page, per_page: projectMembersFetchPageSize },
        signal: args.signal,
        schema: projectAssignmentPageSchema,
      });
      if (result.data.some((row) => row.company_id !== companyId || row.project_id !== projectId)) {
        throw new ApiError('server');
      }
      return result;
    },
    userIdOf: (assignment) => assignment.user_id,
  });
}

export async function loadProjectAccessSnapshot(
  scope: ProjectMembersScope & { signal?: AbortSignal },
): Promise<ProjectAccessSnapshot> {
  const [companyMembers, assignments] = await Promise.all([
    listAllCompanyMembers({
      companyId: scope.companyId,
      userId: scope.userId,
      signal: scope.signal,
    }),
    listAllProjectAssignments({
      companyId: scope.companyId,
      projectId: scope.projectId,
      userId: scope.userId,
      signal: scope.signal,
    }),
  ]);
  const rows = mergeProjectAccess({ companyMembers, assignments });
  return { rows, candidates: projectAccessCandidates({ companyMembers, rows }) };
}

export async function assignProjectMember(
  args: ProjectMembersScope & { targetUserId: string },
): Promise<ProjectAssignment> {
  const companyId = requireIdentifier(args.companyId);
  const projectId = requireIdentifier(args.projectId);
  requireIdentifier(args.userId);
  const targetUserId = requireIdentifier(args.targetUserId);
  const assignment = await mutateResource({
    method: 'put',
    path: `/projects/${encodeURIComponent(projectId)}/members/${encodeURIComponent(targetUserId)}`,
    schema: projectAssignmentSchema,
    expectedStatus: 200,
  });
  if (
    assignment.company_id !== companyId ||
    assignment.project_id !== projectId ||
    assignment.user_id !== targetUserId
  ) {
    throw new ApiError('server');
  }
  return assignment;
}

export async function removeProjectMember(
  args: ProjectMembersScope & { targetUserId: string },
): Promise<void> {
  requireIdentifier(args.companyId);
  const projectId = requireIdentifier(args.projectId);
  requireIdentifier(args.userId);
  const targetUserId = requireIdentifier(args.targetUserId);
  await mutateResource({
    method: 'delete',
    path: `/projects/${encodeURIComponent(projectId)}/members/${encodeURIComponent(targetUserId)}`,
    schema: z.undefined(),
    expectedStatus: 204,
  });
}
