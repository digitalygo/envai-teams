'use client';

import { useTranslations } from 'next-intl';
import { Badge } from '@/components/ui/badge';

export type TeamDiagramMember = {
  id: string;
  name: string;
  role: string | null;
};

export function TeamDiagram({
  orchestratorName,
  members,
}: {
  orchestratorName: string;
  members: readonly TeamDiagramMember[];
}) {
  const t = useTranslations('teams');
  return (
    <section
      aria-label={t('editor.diagramLabel')}
      className="rounded-lg border border-border bg-surface px-6 py-5"
    >
      <ol className="flex flex-col gap-1">
        <li className="flex flex-wrap items-center gap-3">
          <span className="font-medium text-ink">{orchestratorName}</span>
          <Badge variant="accent">{t('editor.diagramOrchestrator')}</Badge>
        </li>
        {members.map((member) => (
          <li key={member.id} className="relative ms-3 border-s-2 border-border py-2 ps-5">
            <span aria-hidden="true" className="absolute start-0 top-1/2 h-0.5 w-4 bg-border" />
            <span className="font-medium text-ink">{member.name}</span>
            {member.role !== null && member.role !== '' && (
              <span className="text-sm text-ink-muted"> · {member.role}</span>
            )}
          </li>
        ))}
      </ol>
    </section>
  );
}
