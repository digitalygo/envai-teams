'use client';

import { useTranslations } from 'next-intl';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Badge } from '@/components/ui/badge';
import type { ApiError } from '@/lib/api/errors';

export function ProjectSkillNotice({ editor = false }: { editor?: boolean }) {
  const t = useTranslations('skills');
  return (
    <aside className="flex flex-col gap-2 rounded-lg border border-border bg-surface-muted p-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="text-sm font-semibold text-ink">{t('notice.title')}</h2>
        <Badge variant="accent">{t('notice.badge')}</Badge>
      </div>
      <p className="text-sm leading-relaxed text-ink-muted">{t('notice.body')}</p>
      {editor && <p className="text-sm leading-relaxed text-ink-muted">{t('notice.editor')}</p>}
    </aside>
  );
}

export function DismissibleSkillError({
  error,
  dismissLabel,
  onDismiss,
}: {
  error: ApiError;
  dismissLabel: string;
  onDismiss: () => void;
}) {
  const copy = useApiErrorCopy(error);
  return (
    <ResourceState
      compact
      variant="error"
      title={copy.title}
      description={copy.description}
      action={{ label: dismissLabel, onClick: onDismiss }}
    />
  );
}
