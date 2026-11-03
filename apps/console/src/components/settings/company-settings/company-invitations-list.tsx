'use client';

import { useTranslations } from 'next-intl';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { formatDate } from '@/lib/format-date';
import {
  companyInvitationDisplayStatus,
  isCompanyInvitationActionable,
} from '@/lib/company-invitations/form-state';
import type {
  CompanyInvitation,
  CompanyInvitationRole,
  CompanyInvitationStatus,
} from '@/lib/company-invitations/schemas';

export type CompanyInvitationsListProps = {
  invitations: readonly CompanyInvitation[];
  now: number;
  busy: boolean;
  pendingResendId: string | null;
  onResend: (invitation: CompanyInvitation) => void;
  onRevoke: (invitation: CompanyInvitation) => void;
};

export function CompanyInvitationsList({
  invitations,
  now,
  busy,
  pendingResendId,
  onResend,
  onRevoke,
}: CompanyInvitationsListProps) {
  const t = useTranslations('settings.company.invitations');
  const roleLabels: Record<CompanyInvitationRole, string> = {
    user: t('roles.user'),
    admin: t('roles.admin'),
  };
  const statusLabels: Record<CompanyInvitationStatus, string> = {
    pending: t('statuses.pending'),
    accepted: t('statuses.accepted'),
    expired: t('statuses.expired'),
    revoked: t('statuses.revoked'),
  };

  return (
    <ul aria-label={t('listLabel')} className="flex flex-col gap-3">
      {invitations.map((invitation) => {
        const status = companyInvitationDisplayStatus(invitation, now);
        const actionable = isCompanyInvitationActionable(invitation, now);
        const badgeVariant =
          status === 'accepted' ? 'success' : status === 'pending' ? 'accent' : 'neutral';
        const expiration = formatDate(invitation.expires_at) ?? t('expiresUnknown');

        return (
          <li key={invitation.id}>
            <article className="flex flex-col gap-4 rounded-lg border border-border bg-surface p-4 sm:p-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <p className="min-w-0 break-all font-medium text-ink">{invitation.email}</p>
                <Badge variant={badgeVariant}>{statusLabels[status]}</Badge>
              </div>
              <dl className="grid grid-cols-1 gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
                <div className="flex flex-col gap-1">
                  <dt className="text-ink-muted">{t('roleLabel')}</dt>
                  <dd className="font-medium text-ink">{roleLabels[invitation.role]}</dd>
                </div>
                <div className="flex flex-col gap-1">
                  <dt className="text-ink-muted">{t('expiresLabel')}</dt>
                  <dd className="font-medium text-ink">{expiration}</dd>
                </div>
              </dl>
              <div className="flex flex-wrap gap-3">
                <Button
                  variant="secondary"
                  size="sm"
                  aria-label={
                    pendingResendId === invitation.id
                      ? undefined
                      : t('actions.resendFor', { email: invitation.email })
                  }
                  aria-busy={pendingResendId === invitation.id}
                  disabled={!actionable || busy}
                  onClick={() => onResend(invitation)}
                >
                  {pendingResendId === invitation.id
                    ? t('actions.resendPending')
                    : t('actions.resend')}
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  aria-label={t('actions.revokeFor', { email: invitation.email })}
                  disabled={!actionable || busy}
                  onClick={() => onRevoke(invitation)}
                >
                  {t('actions.revoke')}
                </Button>
              </div>
            </article>
          </li>
        );
      })}
    </ul>
  );
}
