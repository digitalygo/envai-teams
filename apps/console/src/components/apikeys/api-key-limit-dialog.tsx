'use client';

import { useTranslations } from 'next-intl';
import { SpendLimitEditor } from '@/components/billing/spend-limit-editor';
import { Dialog } from '@/components/ui/dialog';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';

export type ApiKeyLimitDialogProps = {
  companyId: string;
  userId: string;
  projectId: string;
  target: ApiKeyMetadata | null;
  onClose: () => void;
};

export function ApiKeyLimitDialog({
  companyId,
  userId,
  projectId,
  target,
  onClose,
}: ApiKeyLimitDialogProps) {
  const t = useTranslations('apikeys.list');
  return (
    <Dialog open={target !== null} title={t('limitDialogTitle')} onClose={onClose}>
      {target !== null && (
        <SpendLimitEditor
          companyId={companyId}
          userId={userId}
          projectId={projectId}
          scopeKind="api_key"
          scopeId={target.id}
          allowedKeyIds={[target.id]}
          title={target.name}
        />
      )}
    </Dialog>
  );
}
