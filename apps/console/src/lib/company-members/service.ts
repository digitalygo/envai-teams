import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  companyMemberPageSchema,
  companyMemberRoleUpdateSchema,
  companyMemberSchema,
  type CompanyMember,
  type CompanyMemberPage,
  type CompanyMemberRole,
} from './schemas';

export const companyMemberPageSize = 10;

export type CompanyMemberScope = {
  companyId: string;
  userId: string;
};

function requireIdentifier(value: string): string {
  const identifier = value.trim();
  if (identifier === '') {
    throw new ApiError('notFound');
  }
  return identifier;
}

function ensureCompanyMember(
  member: CompanyMember,
  companyId: string,
  userId: string,
): CompanyMember {
  if (member.company_id !== companyId || member.user_id !== userId) {
    throw new ApiError('server');
  }
  return member;
}

export function companyMembersQueryKey(scope: CompanyMemberScope, page: number) {
  return managementQueryKey(
    { companyId: scope.companyId },
    'company-members',
    scope.userId,
    String(page),
  );
}

export function companyMembersQueryPrefix(scope: CompanyMemberScope) {
  return managementQueryKey({ companyId: scope.companyId }, 'company-members', scope.userId);
}

const memberResponseSchema = companyMemberSchema;
const emptyResponseSchema = z.undefined();

export async function listCompanyMembers(args: {
  companyId: string;
  page: number;
  perPage?: number;
  signal?: AbortSignal;
}): Promise<CompanyMemberPage> {
  const companyId = requireIdentifier(args.companyId);
  const perPage = args.perPage ?? companyMemberPageSize;
  if (
    !Number.isSafeInteger(args.page) ||
    args.page < 1 ||
    !Number.isSafeInteger(perPage) ||
    perPage < 1
  ) {
    throw new ApiError('validation', 422);
  }
  const result = await readResource({
    path: `/companies/${encodeURIComponent(companyId)}/members`,
    params: { page: args.page, per_page: perPage },
    signal: args.signal,
    schema: companyMemberPageSchema,
  });
  if (result.data.some((member) => member.company_id !== companyId)) {
    throw new ApiError('server');
  }
  return result;
}

export async function updateCompanyMemberRole(args: {
  companyId: string;
  userId: string;
  role: CompanyMemberRole;
}): Promise<CompanyMember> {
  const companyId = requireIdentifier(args.companyId);
  const userId = requireIdentifier(args.userId);
  const parsedBody = companyMemberRoleUpdateSchema.safeParse({ role: args.role });
  if (!parsedBody.success) {
    throw new ApiError('validation', 422);
  }
  const member = await mutateResource({
    method: 'put',
    path: `/companies/${encodeURIComponent(companyId)}/members/${encodeURIComponent(userId)}`,
    body: parsedBody.data,
    schema: memberResponseSchema,
    envelope: 'wrapped',
    expectedStatus: 200,
  });
  return ensureCompanyMember(member, companyId, userId);
}

export async function removeCompanyMember(args: {
  companyId: string;
  userId: string;
}): Promise<void> {
  const companyId = requireIdentifier(args.companyId);
  const userId = requireIdentifier(args.userId);
  await mutateResource({
    method: 'delete',
    path: `/companies/${encodeURIComponent(companyId)}/members/${encodeURIComponent(userId)}`,
    schema: emptyResponseSchema,
    expectedStatus: 204,
  });
}
