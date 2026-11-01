'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { SpendLimitEditor } from '@/components/billing/spend-limit-editor';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import { ApiError } from '@/lib/api/errors';
import { apiKeysQueryKey, listApiKeys } from '@/lib/apikeys/service';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import type { Project } from '@/lib/tenancy/schemas';

export type LimitsSectionProps = {
  companyId: string;
  userId: string;
  projects: Project[];
  defaultOpen?: boolean;
};

export function LimitsSection({
  companyId,
  userId,
  projects,
  defaultOpen = false,
}: LimitsSectionProps) {
  const t = useTranslations('billing');
  const [selectedProjectId, setSelectedProjectId] = useState<string | null>(null);
  const [selectedKeyId, setSelectedKeyId] = useState<string | null>(null);

  const activeProjectId =
    selectedProjectId !== null && projects.some((project) => project.id === selectedProjectId)
      ? selectedProjectId
      : (projects[0]?.id ?? null);
  const projectScope = activeProjectId === null ? null : { companyId, projectId: activeProjectId };

  const keysQuery = useQuery<ApiKeyMetadata[], ApiError>({
    queryKey: apiKeysQueryKey(projectScope ?? { companyId, projectId: '' }),
    queryFn: ({ signal }) => listApiKeys({ projectId: activeProjectId ?? '', signal }),
    enabled: projectScope !== null,
  });

  const knownKeys = keysQuery.data ?? [];
  const knownKeyIds = knownKeys.map((key) => key.id);
  const activeKeyId =
    selectedKeyId !== null && knownKeyIds.includes(selectedKeyId) ? selectedKeyId : null;

  return (
    <details className="flex flex-col rounded-lg border border-border" open={defaultOpen}>
      <summary className="cursor-pointer px-6 py-5 text-lg font-semibold leading-snug text-ink">
        {t('limits.title')}
      </summary>
      <section className="flex flex-col gap-6 border-t border-border px-6 py-5">
        <p className="text-base leading-relaxed text-ink-muted">{t('limits.description')}</p>
        {activeProjectId === null ? (
          <ResourceState
            variant="empty"
            title={t('states.noProjectsTitle')}
            description={t('states.noProjectsBody')}
          />
        ) : (
          <div className="flex flex-col gap-6">
            <Field id="billing-limit-project" label={t('limits.projectSelectLabel')}>
              {(control) => (
                <Select
                  {...control}
                  value={activeProjectId}
                  onChange={(event) => {
                    setSelectedProjectId(event.target.value);
                    setSelectedKeyId(null);
                  }}
                >
                  {projects.map((project) => (
                    <option key={project.id} value={project.id}>
                      {project.name}
                    </option>
                  ))}
                </Select>
              )}
            </Field>
            <SpendLimitEditor
              key={`project:${activeProjectId}`}
              companyId={companyId}
              userId={userId}
              projectId={activeProjectId}
              scopeKind="project"
              scopeId={activeProjectId}
              allowedKeyIds={knownKeyIds}
              title={t('limits.projectScopeTitle')}
            />
            {keysQuery.isPending ? (
              <ResourceState variant="loading" title={t('limits.loading')} compact />
            ) : keysQuery.isError && keysQuery.error !== null ? (
              <ResourceErrorState
                error={keysQuery.error}
                onRetry={() => void keysQuery.refetch()}
              />
            ) : knownKeys.length === 0 ? (
              <ResourceState
                variant="empty"
                title={t('limits.keysEmptyTitle')}
                description={t('limits.keysEmptyBody')}
                compact
              />
            ) : (
              <>
                <Field id="billing-limit-key" label={t('limits.keySelectLabel')}>
                  {(control) => (
                    <Select
                      {...control}
                      value={activeKeyId ?? ''}
                      onChange={(event) => {
                        setSelectedKeyId(event.target.value === '' ? null : event.target.value);
                      }}
                    >
                      <option value="">{t('limits.keySelectPlaceholder')}</option>
                      {knownKeys.map((key) => (
                        <option key={key.id} value={key.id}>
                          {key.name}
                        </option>
                      ))}
                    </Select>
                  )}
                </Field>
                {activeKeyId !== null && (
                  <SpendLimitEditor
                    key={`api-key:${activeKeyId}`}
                    companyId={companyId}
                    userId={userId}
                    projectId={activeProjectId}
                    scopeKind="api_key"
                    scopeId={activeKeyId}
                    allowedKeyIds={knownKeyIds}
                    title={t('limits.keyScopeTitle')}
                  />
                )}
              </>
            )}
          </div>
        )}
      </section>
    </details>
  );
}
