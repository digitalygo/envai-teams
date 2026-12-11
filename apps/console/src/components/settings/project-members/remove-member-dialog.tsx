'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import type { ProjectAccessRow } from '@/lib/project-members/access';
import { buildScopedHref } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

export type RemoveMemberDialogProps = {
  target: ProjectAccessRow | null;
  companyId: string;
  projectId: string;
  pending: boolean;
  onCancel: () => void;
  onConfirm: () => void;
};

export function RemoveMemberDialog({
  target,
  companyId,
  projectId,
  pending,
  onCancel,
  onConfirm,
}: RemoveMemberDialogProps) {
  const t = useTranslations('projectMembers');
  const keysHref = buildScopedHref({
    path: '/api-keys',
    searchParams: new URLSearchParams(),
    companyId,
    projectId,
  });

  return (
    <Dialog
      open={target !== null}
      title={t('remove.title')}
      description={t('remove.description', {
        email: target?.email ?? target?.name ?? '',
      })}
      onClose={onCancel}
      dismissible={!pending}
    >
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-sm leading-relaxed text-ink-muted">{t('remove.keysWarning')}</p>
          <Link
            href={keysHref}
            onClick={guardNavigationClick}
            className="self-start text-sm font-medium text-accent underline underline-offset-4"
          >
            {t('remove.keysLink')}
          </Link>
        </div>
        <div className="flex flex-wrap justify-end gap-3">
          <Button variant="secondary" onClick={onCancel} disabled={pending}>
            {t('remove.cancel')}
          </Button>
          <Button variant="danger" onClick={onConfirm} disabled={pending}>
            {pending ? t('remove.pending') : t('remove.confirm')}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
