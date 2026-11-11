'use client';

import { useTranslations } from 'next-intl';
import { SpendLimitEditor } from '@/components/billing/spend-limit-editor';
import { ProjectMembersSection } from '@/components/settings/project-members/project-members-section';
import { ProjectDeleteSection } from '@/components/settings/project-settings/project-delete-section';
import { ProjectMetadataSection } from '@/components/settings/project-settings/project-metadata-section';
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

  const user = sessionView.user;
  const companyId = context.companyId;
  const projectId = context.projectId;
  const canManage = user.is_super_admin || context.company?.role === 'admin';
  const identity = `${user.id}:${companyId}:${projectId}`;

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
      <ProjectMetadataSection
        key={`project-metadata:${identity}`}
        companyId={companyId}
        projectId={projectId}
        userId={user.id}
        canManage={canManage}
      />
      {canManage && (
        <ProjectMembersSection
          key={`project-members:${identity}`}
          companyId={companyId}
          projectId={projectId}
          userId={user.id}
        />
      )}
      <SpendLimitEditor
        key={`project-spend-limit:${identity}`}
        companyId={companyId}
        userId={user.id}
        projectId={projectId}
        scopeKind="project"
        scopeId={projectId}
        allowedKeyIds={[]}
        title={t('limitTitle')}
      />
      {canManage && (
        <ProjectDeleteSection
          key={`project-delete:${identity}`}
          companyId={companyId}
          projectId={projectId}
          projectName={context.project.name}
          userId={user.id}
        />
      )}
    </div>
  );
}
