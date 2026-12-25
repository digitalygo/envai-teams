'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useMemo, useRef, useState } from 'react';
import { ResourceState } from '@/components/resource-state';
import { Badge } from '@/components/ui/badge';
import {
  prioritizeCreated,
  ResourceFeedback,
  useResourceFeedback,
  publishResourceDeletion,
} from '@/components/resource-feedback';
import { cn } from '@/lib/cn';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import {
  DismissibleSkillError,
  ProjectSkillNotice,
} from '@/components/skills/project-skill-support';
import type { ApiError } from '@/lib/api/errors';
import {
  deleteProjectSkill,
  projectSkillQueryKey,
  projectSkillsQueryKey,
} from '@/lib/skills/service';
import type { ProjectSkill } from '@/lib/skills/schemas';
import { formatDate } from '@/lib/format-date';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';

export function ProjectSkillsList({ skills }: { skills: readonly ProjectSkill[] }) {
  const t = useTranslations('skills');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const feedback = useResourceFeedback(context.scope, 'skills');
  const createdId = feedback?.kind === 'created' ? feedback.id : undefined;
  const [search, setSearch] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<ProjectSkill | null>(null);
  const deleteRequestedRef = useRef(false);

  const filtered = useMemo(() => {
    const query = search.trim().toLowerCase();
    return skills.filter((skill) => {
      if (query === '') {
        return true;
      }
      return [skill.name, skill.description ?? '', skill.content].some((value) =>
        value.toLowerCase().includes(query),
      );
    });
  }, [search, skills]);

  const deleteMutation = useMutation<
    { target: ProjectSkill; scope: TenancyScope },
    ApiError,
    { target: ProjectSkill; scope: TenancyScope }
  >({
    mutationFn: async ({ target, scope }) => {
      await deleteProjectSkill({ projectId: scope.projectId, skillId: target.id });
      return { target, scope };
    },
    onSuccess: ({ target, scope }) => {
      queryClient.removeQueries({ queryKey: projectSkillQueryKey(scope, target.id) });
      queryClient.setQueryData<ProjectSkill[]>(projectSkillsQueryKey(scope), (current) =>
        current === undefined ? current : current.filter((skill) => skill.id !== target.id),
      );
      publishResourceDeletion(queryClient, scope, 'skills');
      setDeleteTarget(null);
      deleteRequestedRef.current = false;
    },
    onError: () => {
      setDeleteTarget(null);
      deleteRequestedRef.current = false;
    },
  });

  useDraftGuard({
    dirty: false,
    message: t('editor.pendingLeave'),
    pending: deleteMutation.isPending,
  });

  const openCreateEditor = () => router.push(context.hrefFor('/skills', { skill: 'new' }));
  const confirmDelete = () => {
    const target = deleteTarget;
    const scope = context.scope;
    if (
      target === null ||
      scope === null ||
      deleteMutation.isPending ||
      deleteRequestedRef.current
    ) {
      return;
    }
    deleteRequestedRef.current = true;
    deleteMutation.mutate({ target, scope });
  };

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-2">
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {t('title')}
        </h1>
        <p className="text-base leading-relaxed text-ink-muted">{t('intro')}</p>
      </header>
      {feedback?.kind === 'deleted' && (
        <ResourceFeedback focus>{t('list.deleted')}</ResourceFeedback>
      )}

      <ProjectSkillNotice />

      <div className="flex flex-wrap items-end justify-between gap-4">
        <Field id="project-skills-filter" label={t('list.filterLabel')} labelHidden>
          {(control) => (
            <Input
              {...control}
              type="search"
              className="w-full sm:w-80"
              placeholder={t('list.filterPlaceholder')}
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          )}
        </Field>
        <div className="flex items-center gap-4">
          <p role="status" className="text-sm text-ink-muted">
            {t('list.count', { count: filtered.length })}
          </p>
          <Button onClick={openCreateEditor}>{t('actions.create')}</Button>
        </div>
      </div>

      {deleteMutation.isError && deleteMutation.error !== null && (
        <DismissibleSkillError
          error={deleteMutation.error}
          dismissLabel={t('actions.dismiss')}
          onDismiss={() => deleteMutation.reset()}
        />
      )}

      {filtered.length === 0 ? (
        skills.length === 0 ? (
          <ResourceState
            variant="empty"
            title={t('list.emptyTitle')}
            description={t('list.emptyBody')}
            action={{ label: t('actions.create'), onClick: openCreateEditor }}
          />
        ) : (
          <ResourceState
            variant="empty"
            title={t('list.filteredEmptyTitle')}
            description={t('list.filteredEmptyBody')}
            action={{ label: t('list.clearSearch'), onClick: () => setSearch('') }}
          />
        )
      ) : (
        <Card className="overflow-x-auto">
          <table className="w-full min-w-[40rem] text-sm">
            <caption className="sr-only">{t('list.tableLabel')}</caption>
            <thead>
              <tr className="border-b border-border text-left text-ink-muted">
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.nameColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.descriptionColumn')}
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  {t('list.updatedColumn')}
                </th>
                <th scope="col" className="px-4 py-3 text-right font-medium">
                  {t('list.actionsColumn')}
                </th>
              </tr>
            </thead>
            <tbody>
              {prioritizeCreated(filtered, createdId).map((skill) => (
                <tr
                  key={skill.id}
                  className={cn(
                    'border-b border-border last:border-b-0',
                    skill.id === createdId && 'bg-accent-soft',
                  )}
                >
                  <td className="px-4 py-3 font-medium">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link
                        href={context.hrefFor('/skills', { skill: skill.id })}
                        className="rounded focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                      >
                        {skill.name}
                      </Link>
                      {skill.id === createdId && (
                        <Badge variant="accent">{t('list.newBadge')}</Badge>
                      )}
                      <Badge variant="neutral">{t('list.projectBadge')}</Badge>
                    </div>
                  </td>
                  <td className="max-w-64 px-4 py-3">
                    <span className="block truncate text-ink-muted" title={skill.description ?? ''}>
                      {skill.description ?? t('list.noDescription')}
                    </span>
                  </td>
                  <td className="px-4 py-3 text-ink-muted">
                    {formatDate(skill.updated_at) ?? skill.updated_at}
                  </td>
                  <td className="px-4 py-3">
                    <div className="flex items-center justify-end gap-1">
                      <Link
                        href={context.hrefFor('/skills', { skill: skill.id })}
                        aria-label={t('list.openSkill', { name: skill.name })}
                        className="inline-flex h-9 items-center rounded-lg px-3 text-sm font-medium text-ink transition-colors duration-150 hover:bg-surface-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface"
                      >
                        {t('list.open')}
                      </Link>
                      <Button
                        variant="ghost"
                        size="sm"
                        aria-label={t('list.deleteSkill', { name: skill.name })}
                        onClick={() => setDeleteTarget(skill)}
                        disabled={deleteMutation.isPending}
                      >
                        {t('list.delete')}
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
      )}

      <ConfirmDialog
        open={deleteTarget !== null}
        title={t('list.deleteTitle')}
        description={
          deleteTarget === null ? undefined : t('list.deleteBody', { name: deleteTarget.name })
        }
        confirmLabel={t('actions.deleteConfirm')}
        cancelLabel={t('actions.cancel')}
        onConfirm={confirmDelete}
        onCancel={() => {
          if (!deleteMutation.isPending) {
            setDeleteTarget(null);
            deleteRequestedRef.current = false;
          }
        }}
      />
    </div>
  );
}
