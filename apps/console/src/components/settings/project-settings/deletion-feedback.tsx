'use client';

import { useEffect, useSyncExternalStore } from 'react';
import { useTranslations } from 'next-intl';
import { Button } from '@/components/ui/button';
import {
  clearDeletionFeedback,
  readDeletionFeedback,
  subscribeDeletionFeedback,
} from '@/lib/project-settings/deletion-feedback';
import { useProjectContext } from '@/lib/tenancy/project-context';

export type ProjectDeletionFeedbackProps = {
  userId: string;
};

export function ProjectDeletionFeedback({ userId }: ProjectDeletionFeedbackProps) {
  const t = useTranslations('settings.project.feedback');
  const context = useProjectContext();
  const feedback = useSyncExternalStore(
    subscribeDeletionFeedback,
    readDeletionFeedback,
    readDeletionFeedback,
  );

  useEffect(() => {
    const stored = readDeletionFeedback();
    if (stored !== null && stored.userId !== userId) {
      clearDeletionFeedback();
    }
  }, [userId]);

  if (feedback === null || feedback.userId !== userId || feedback.companyId !== context.companyId) {
    return null;
  }

  return (
    <section
      role="status"
      aria-label={t('label')}
      className="flex flex-wrap items-start justify-between gap-3 rounded-lg border border-border bg-surface px-4 py-3"
    >
      <div className="flex flex-col gap-1">
        <p className="text-sm font-medium text-ink">{t('title')}</p>
        <p className="text-sm leading-relaxed text-ink-muted">
          {feedback.outcome === 'completed'
            ? t('completedBody', { name: feedback.projectName })
            : t('pendingBody', { name: feedback.projectName })}
        </p>
      </div>
      <Button variant="ghost" size="sm" onClick={clearDeletionFeedback}>
        {t('dismiss')}
      </Button>
    </section>
  );
}
