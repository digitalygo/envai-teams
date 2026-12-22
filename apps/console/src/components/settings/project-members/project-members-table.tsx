'use client';

import { useTranslations } from 'next-intl';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import {
  isImplicitAdminRow,
  isRemovableRow,
  type ProjectAccessRow,
} from '@/lib/project-members/access';

export type ProjectMembersTableProps = {
  rows: readonly ProjectAccessRow[];
  busy: boolean;
  pendingUserId: string | null;
  onRemove: (row: ProjectAccessRow) => void;
};

export function ProjectMembersTable({
  rows,
  busy,
  pendingUserId,
  onRemove,
}: ProjectMembersTableProps) {
  const t = useTranslations('projectMembers');

  return (
    <div className="overflow-hidden rounded-xl border border-border bg-surface">
      <div className="relative overflow-x-auto">
        <table
          aria-label={t('listLabel')}
          className="w-full min-w-[52rem] table-fixed border-collapse text-left text-sm"
        >
          <thead className="border-b border-border bg-surface-muted/40 text-xs text-ink-muted">
            <tr>
              <th scope="col" className="w-[28%] px-4 py-3 font-medium">
                {t('columns.name')}
              </th>
              <th scope="col" className="w-[28%] px-4 py-3 font-medium">
                {t('columns.email')}
              </th>
              <th scope="col" className="w-[30%] px-4 py-3 font-medium">
                {t('columns.access')}
              </th>
              <th scope="col" className="w-[14%] px-4 py-3">
                <span className="sr-only">{t('columns.actions')}</span>
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {rows.map((row) => {
              const displayName = row.name ?? t('nameUnknown');
              const displayEmail = row.email ?? t('emailUnknown');
              const removable = isRemovableRow(row);
              const rowPending = pendingUserId === row.userId;

              return (
                <tr key={row.userId} className="align-middle">
                  <th scope="row" className="break-words px-4 py-3 text-left font-medium text-ink">
                    {displayName}
                  </th>
                  <td className="break-all px-4 py-3 text-ink-muted">{displayEmail}</td>
                  <td className="px-4 py-3">
                    <span className="flex flex-wrap items-center gap-2">
                      {isImplicitAdminRow(row) ? (
                        <>
                          <Badge variant="accent" className="px-2 text-xs">
                            {t('badges.admin')}
                          </Badge>
                          <Badge variant="neutral" className="px-2 text-xs">
                            {t('badges.companyAccess')}
                          </Badge>
                        </>
                      ) : (
                        <Badge variant="neutral">{t('badges.assigned')}</Badge>
                      )}
                    </span>
                  </td>
                  <td className="px-4 py-3">
                    {removable && (
                      <Button
                        variant="secondary"
                        size="sm"
                        aria-label={t('removeActionFor', { email: row.email ?? displayName })}
                        disabled={busy || rowPending}
                        onClick={() => onRemove(row)}
                      >
                        {rowPending ? t('removePending') : t('removeAction')}
                      </Button>
                    )}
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
