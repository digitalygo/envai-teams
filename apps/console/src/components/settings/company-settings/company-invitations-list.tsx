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
    <div className="overflow-hidden rounded-xl border border-border bg-surface">
      <div className="relative overflow-x-auto">
        <table
          aria-label={t('listLabel')}
          className="w-full min-w-[52rem] border-collapse text-left text-sm"
        >
          <thead className="border-b border-border bg-surface-muted/40 text-xs text-ink-muted">
            <tr>
              <th scope="col" className="px-4 py-3 font-medium">
                {t('columns.email')}
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                {t('columns.role')}
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                {t('columns.status')}
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                {t('columns.expires')}
              </th>
              <th scope="col" className="px-4 py-3">
                <span className="sr-only">{t('columns.actions')}</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {invitations.map((invitation) => {
              const status = companyInvitationDisplayStatus(invitation, now);
              const actionable = isCompanyInvitationActionable(invitation, now);
              const badgeVariant =
                status === 'accepted' ? 'success' : status === 'pending' ? 'accent' : 'neutral';
              const expiration = formatDate(invitation.expires_at) ?? t('expiresUnknown');

              return (
                <tr key={invitation.id} className="align-middle">
                  <th
                    scope="row"
                    className="max-w-64 px-4 py-3 text-left font-medium break-all text-ink"
                  >
                    {invitation.email}
                  </th>
                  <td className="whitespace-nowrap px-4 py-3">{roleLabels[invitation.role]}</td>
                  <td className="whitespace-nowrap px-4 py-3">
                    <Badge variant={badgeVariant}>{statusLabels[status]}</Badge>
                  </td>
                  <td className="whitespace-nowrap px-4 py-3 text-ink-muted">{expiration}</td>
                  <td className="px-4 py-3">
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
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
    </div>
  );
}
