'use client';

import { useTranslations } from 'next-intl';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Select } from '@/components/ui/select';
import type { CompanyMember, CompanyMemberRole } from '@/lib/company-members/schemas';

export type CompanyMembersListProps = {
  members: readonly CompanyMember[];
  sessionUserId: string;
  busy: boolean;
  pendingUserId: string | null;
  pendingKind: 'role' | 'remove' | null;
  onRoleChange: (member: CompanyMember, role: CompanyMemberRole) => void;
  onRemove: (member: CompanyMember) => void;
};

export function CompanyMembersList({
  members,
  sessionUserId,
  busy,
  pendingUserId,
  pendingKind,
  onRoleChange,
  onRemove,
}: CompanyMembersListProps) {
  const t = useTranslations('settings.company.members');
  const roleLabels: Record<CompanyMemberRole, string> = {
    user: t('roles.user'),
    admin: t('roles.admin'),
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
                {t('columns.name')}
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                {t('columns.email')}
              </th>
              <th scope="col" className="px-4 py-3 font-medium">
                {t('columns.role')}
              </th>
              <th scope="col" className="px-4 py-3">
                <span className="sr-only">{t('columns.actions')}</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {members.map((member) => {
              const isSelf = member.user_id === sessionUserId;
              const rowPending = pendingUserId === member.user_id;
              const displayName = member.name ?? t('nameUnknown');

              return (
                <tr key={member.id} className="align-middle">
                  <th scope="row" className="px-4 py-3 text-left font-medium text-ink">
                    <span className="flex flex-wrap items-center gap-2">
                      <span className="min-w-0 break-all">{displayName}</span>
                      {isSelf && <Badge variant="accent">{t('selfBadge')}</Badge>}
                    </span>
                  </th>
                  <td className="max-w-64 px-4 py-3 break-all text-ink-muted">
                    {member.email ?? t('emailUnknown')}
                  </td>
                  <td className="whitespace-nowrap px-4 py-3">
                    <label className="flex flex-col gap-1">
                      <span className="sr-only">
                        {t('roleSelectLabel', { email: member.email ?? displayName })}
                      </span>
                      <Select
                        className="h-9 w-40 text-sm"
                        value={member.role}
                        disabled={busy || rowPending}
                        onChange={(event) => {
                          const nextRole = event.target.value;
                          if (nextRole === 'user' || nextRole === 'admin') {
                            onRoleChange(member, nextRole);
                          }
                        }}
                      >
                        <option value="user">{roleLabels.user}</option>
                        <option value="admin">{roleLabels.admin}</option>
                      </Select>
                    </label>
                  </td>
                  <td className="px-4 py-3">
                    <Button
                      variant="secondary"
                      size="sm"
                      aria-label={t('removeActionFor', {
                        email: member.email ?? displayName,
                      })}
                      disabled={busy || rowPending}
                      onClick={() => onRemove(member)}
                    >
                      {rowPending && pendingKind === 'remove'
                        ? t('removePending')
                        : t('removeAction')}
                    </Button>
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
