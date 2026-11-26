import { ApiError } from '@/lib/api/errors';
import {
  companyInvitationCreateSchema,
  type CompanyInvitation,
  type CompanyInvitationCreate,
  type CompanyInvitationRole,
} from './schemas';

export type CompanyInvitationFormState = {
  email: string;
  role: CompanyInvitationRole;
};

export type CompanyInvitationFormIssue = 'emailRequired' | 'emailInvalid';

export const emptyCompanyInvitationFormState: CompanyInvitationFormState = {
  email: '',
  role: 'user',
};

export function companyInvitationFormIssues(
  state: CompanyInvitationFormState,
): CompanyInvitationFormIssue[] {
  if (state.email.trim() === '') {
    return ['emailRequired'];
  }
  return companyInvitationCreateSchema.safeParse(state).success ? [] : ['emailInvalid'];
}

export function companyInvitationCreatePayload(
  state: CompanyInvitationFormState,
): CompanyInvitationCreate {
  const result = companyInvitationCreateSchema.safeParse(state);
  if (!result.success) {
    throw new ApiError('validation', 422);
  }
  return result.data;
}

export function isCompanyInvitationActionable(
  invitation: CompanyInvitation,
  now: number = Date.now(),
): boolean {
  if (invitation.status !== 'pending') {
    return false;
  }
  const expiry = Date.parse(invitation.expires_at);
  return Number.isFinite(expiry) && expiry > now;
}

export function companyInvitationDisplayStatus(
  invitation: CompanyInvitation,
  now: number = Date.now(),
): CompanyInvitation['status'] {
  const expiry = Date.parse(invitation.expires_at);
  if (invitation.status === 'pending' && Number.isFinite(expiry) && expiry <= now) {
    return 'expired';
  }
  return invitation.status;
}
