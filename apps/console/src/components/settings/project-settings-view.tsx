'use client';

import { useTranslations } from 'next-intl';
import { SpendLimitEditor } from '@/components/billing/spend-limit-editor';
import { SettingsBreadcrumb } from '@/components/settings/settings-breadcrumb';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';
import { useProjectContext } from '@/lib/tenancy/project-context';

export function ProjectSettingsView() {
  const t = useTranslations('settings.project');
  const sessionView = sessionViewFor(useSession());
  const context = useProjectContext();

  if (
    sessionView.status !== 'authenticated' ||
    context.companyId === null ||
    context.projectId === null ||
    context.project === null
  ) {
    return null;
  }

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-3">
        <SettingsBreadcrumb section="project" />
        <div className="flex flex-col gap-1">
          <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
            {t('title')}
          </h1>
          <p className="text-base leading-relaxed text-ink-muted">
            {t('description', { name: context.project.name })}
          </p>
        </div>
      </header>
      <SpendLimitEditor
        key={`project:${sessionView.user.id}:${context.companyId}:${context.projectId}`}
        companyId={context.companyId}
        userId={sessionView.user.id}
        projectId={context.projectId}
        scopeKind="project"
        scopeId={context.projectId}
        allowedKeyIds={[]}
        title={t('limitTitle')}
      />
    </div>
  );
}
