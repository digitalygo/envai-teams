import { z } from 'zod';
import { ApiError } from '@/lib/api/errors';
import { mutateResource, readResource } from '@/lib/api/request';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import {
  companyInvitationCreateSchema,
  companyInvitationPageSchema,
  companyInvitationSchema,
  type CompanyInvitation,
  type CompanyInvitationCreate,
  type CompanyInvitationPage,
} from './schemas';

export const companyInvitationPageSize = 10;

export type CompanyInvitationScope = {
  companyId: string;
  userId: string;
};

export type CompanyInvitationView = 'all' | 'open';

function requireIdentifier(value: string): string {
  const identifier = value.trim();
  if (identifier === '') {
    throw new ApiError('notFound');
  }
  return identifier;
}

function ensurePendingCompanyInvitation(
  invitation: CompanyInvitation,
  companyId: string,
): CompanyInvitation {
  if (invitation.company_id !== companyId || invitation.status !== 'pending') {
    throw new ApiError('server');
  }
  return invitation;
}

export function companyInvitationsQueryKey(
  scope: CompanyInvitationScope,
  page: number,
  view: CompanyInvitationView = 'all',
) {
  return managementQueryKey(
    { companyId: scope.companyId },
    'company-invitations',
    scope.userId,
    view,
    String(page),
  );
}

export function companyInvitationsQueryPrefix(scope: CompanyInvitationScope) {
  return managementQueryKey({ companyId: scope.companyId }, 'company-invitations', scope.userId);
}

const invitationResponseSchema = companyInvitationSchema;
const emptyResponseSchema = z.undefined();

export async function listCompanyInvitations(args: {
  companyId: string;
  page: number;
  perPage?: number;
  excludeAccepted?: boolean;
  signal?: AbortSignal;
}): Promise<CompanyInvitationPage> {
  const companyId = requireIdentifier(args.companyId);
  const perPage = args.perPage ?? companyInvitationPageSize;
  if (
    !Number.isSafeInteger(args.page) ||
    args.page < 1 ||
    !Number.isSafeInteger(perPage) ||
    perPage < 1
  ) {
    throw new ApiError('validation', 422);
  }
  const result = await readResource({
    path: `/companies/${encodeURIComponent(companyId)}/invitations`,
    params: {
      page: args.page,
      per_page: perPage,
      ...(args.excludeAccepted === true ? { exclude_accepted: 1 } : {}),
    },
    signal: args.signal,
    schema: companyInvitationPageSchema,
  });
  if (result.data.some((invitation) => invitation.company_id !== companyId)) {
    throw new ApiError('server');
  }
  return result;
}

export async function createCompanyInvitation(args: {
  companyId: string;
  body: CompanyInvitationCreate;
}): Promise<CompanyInvitation> {
  const companyId = requireIdentifier(args.companyId);
  const parsedBody = companyInvitationCreateSchema.safeParse(args.body);
  if (!parsedBody.success) {
    throw new ApiError('validation', 422);
  }
  const invitation = await mutateResource({
    method: 'post',
    path: `/companies/${encodeURIComponent(companyId)}/invitations`,
    body: parsedBody.data,
    schema: invitationResponseSchema,
    envelope: 'wrapped',
    expectedStatus: 201,
  });
  return ensurePendingCompanyInvitation(invitation, companyId);
}

export async function resendCompanyInvitation(args: {
  companyId: string;
  invitationId: string;
}): Promise<CompanyInvitation> {
  const companyId = requireIdentifier(args.companyId);
  const invitationId = requireIdentifier(args.invitationId);
  const invitation = await mutateResource({
    method: 'post',
    path: `/companies/${encodeURIComponent(companyId)}/invitations/${encodeURIComponent(invitationId)}/resend`,
    schema: invitationResponseSchema,
    envelope: 'wrapped',
    expectedStatus: 200,
  });
  if (invitation.id !== invitationId) {
    throw new ApiError('server');
  }
  return ensurePendingCompanyInvitation(invitation, companyId);
}

export async function revokeCompanyInvitation(args: {
  companyId: string;
  invitationId: string;
}): Promise<void> {
  const companyId = requireIdentifier(args.companyId);
  const invitationId = requireIdentifier(args.invitationId);
  await mutateResource({
    method: 'delete',
    path: `/companies/${encodeURIComponent(companyId)}/invitations/${encodeURIComponent(invitationId)}`,
    schema: emptyResponseSchema,
    expectedStatus: 204,
  });
}
