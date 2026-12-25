'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import {
  publishResourceCreation,
  useClearResourceFeedback,
  publishResourceDeletion,
} from '@/components/resource-feedback';
import { EditorActionBar } from '@/components/editor-action-bar';
import { focusInvalidSaveField, useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import {
  DismissibleSkillError,
  ProjectSkillNotice,
} from '@/components/skills/project-skill-support';
import {
  emptyProjectSkillFormState,
  isProjectSkillFormDirty,
  projectSkillCreatePayload,
  projectSkillFormIssues,
  projectSkillFormStateFromSkill,
  projectSkillUpdatePayload,
  type ProjectSkillFormIssue,
  type ProjectSkillFormState,
} from '@/lib/skills/form-state';
import {
  createProjectSkill,
  deleteProjectSkill,
  getProjectSkill,
  projectSkillQueryKey,
  projectSkillsQueryKey,
  updateProjectSkill,
} from '@/lib/skills/service';
import { containsSkillDescriptionText } from '@/lib/skills/description';
import type { ProjectSkill } from '@/lib/skills/schemas';
import { ApiError } from '@/lib/api/errors';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

export type ProjectSkillEditorPageProps = {
  mode: 'create' | 'edit';
  skillId?: string;
};

export function ProjectSkillEditorPage({ mode, skillId }: ProjectSkillEditorPageProps) {
  const t = useTranslations('skills');
  const context = useProjectContext();
  const scope = context.scope;
  const detailQuery = useQuery<ProjectSkill, ApiError>({
    queryKey:
      scope !== null && skillId !== undefined
        ? projectSkillQueryKey(scope, skillId)
        : ['management', 'skill-editor-idle'],
    queryFn: ({ signal }) =>
      getProjectSkill({ projectId: scope?.projectId ?? '', skillId: skillId ?? '', signal }),
    enabled: mode === 'edit' && scope !== null && skillId !== undefined,
  });

  if (scope === null) {
    return null;
  }

  if (mode === 'edit' && detailQuery.isPending) {
    return <ResourceState variant="loading" title={t('editor.loading')} />;
  }

  if (mode === 'edit' && detailQuery.isError && detailQuery.error !== null) {
    return (
      <div className="flex flex-col gap-6">
        <SkillBackLink />
        <ResourceErrorState error={detailQuery.error} onRetry={() => void detailQuery.refetch()} />
      </div>
    );
  }

  const skill = mode === 'edit' ? detailQuery.data : undefined;
  return (
    <ProjectSkillEditorForm
      key={[context.scopeKey ?? 'none', mode, skillId ?? 'create'].join(':')}
      mode={mode}
      skill={skill}
    />
  );
}

function SkillBackLink() {
  const t = useTranslations('skills');
  const context = useProjectContext();
  return (
    <Link
      href={context.hrefFor('/skills')}
      onClick={guardNavigationClick}
      className="w-fit rounded text-sm font-medium text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
    >
      {t('actions.back')}
    </Link>
  );
}

type SaveVariables =
  | {
      scope: TenancyScope;
      creating: true;
      body: ReturnType<typeof projectSkillCreatePayload>;
    }
  | {
      scope: TenancyScope;
      creating: false;
      skillId: string;
      body: NonNullable<ReturnType<typeof projectSkillUpdatePayload>>;
    };

type SaveResult = {
  skill: ProjectSkill;
  scope: TenancyScope;
  creating: boolean;
};

function ProjectSkillEditorForm({
  mode,
  skill,
}: {
  mode: 'create' | 'edit';
  skill: ProjectSkill | undefined;
}) {
  const t = useTranslations('skills');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const scope = context.scope;
  useClearResourceFeedback(queryClient, scope, 'skills');
  const saveNotice = useSaveOutcome();
  const [initialState, setInitialState] = useState<ProjectSkillFormState>(() =>
    skill === undefined ? emptyProjectSkillFormState() : projectSkillFormStateFromSkill(skill),
  );
  const [state, setState] = useState<ProjectSkillFormState>(initialState);
  const [submitted, setSubmitted] = useState(false);
  const [noChangesNotice, setNoChangesNotice] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const saveRequestedRef = useRef(false);
  const deleteRequestedRef = useRef(false);
  const nameRef = useRef<HTMLInputElement>(null);
  const descriptionRef = useRef<HTMLTextAreaElement>(null);
  const contentRef = useRef<HTMLTextAreaElement>(null);
  const isCreate = mode === 'create' || skill === undefined;
  const dirty = isProjectSkillFormDirty(state, initialState);
  const issues = projectSkillFormIssues(state);

  const saveMutation = useMutation<SaveResult, ApiError, SaveVariables>({
    mutationFn: async (variables) => {
      const saved = variables.creating
        ? await createProjectSkill({
            projectId: variables.scope.projectId,
            body: variables.body,
          })
        : await updateProjectSkill({
            projectId: variables.scope.projectId,
            skillId: variables.skillId,
            body: variables.body,
          });
      if (
        variables.body.description !== undefined &&
        saved.description !== variables.body.description
      ) {
        throw new ApiError('server');
      }
      return { skill: saved, scope: variables.scope, creating: variables.creating };
    },
    onSuccess: ({ skill: saved, scope: scopeSnapshot, creating }) => {
      const savedState = projectSkillFormStateFromSkill(saved);
      setInitialState(savedState);
      setState(savedState);
      setSubmitted(false);
      setNoChangesNotice(false);
      queryClient.setQueryData(projectSkillQueryKey(scopeSnapshot, saved.id), saved);
      if (creating) {
        publishResourceCreation(
          queryClient,
          scopeSnapshot,
          'skills',
          projectSkillsQueryKey(scopeSnapshot),
          saved,
        );
        const href = context.hrefFor('/skills');
        saveNotice.success(t('list.created'), href);
        router.replace(href);
        return;
      }
      queryClient.setQueryData<ProjectSkill[]>(projectSkillsQueryKey(scopeSnapshot), (current) =>
        current === undefined
          ? current
          : current.map((item) => (item.id === saved.id ? saved : item)),
      );
      saveNotice.success(t('editor.saved'));
    },
    onError: (error) => {
      saveNotice.failure(error);
    },
    onSettled: () => {
      saveRequestedRef.current = false;
    },
  });

  useEffect(() => {
    const error = saveMutation.error;
    if (error?.kind !== 'validation') return;
    const field = ['name', 'description', 'content'].find((key) => error.fields[key]);
    if (!field) return;
    const frame = requestAnimationFrame(() => focusInvalidSaveField(`project-skill-${field}`));
    return () => cancelAnimationFrame(frame);
  }, [saveMutation.error]);

  const deleteMutation = useMutation<
    { scope: TenancyScope; skillId: string },
    ApiError,
    { scope: TenancyScope; skillId: string }
  >({
    mutationFn: async ({ scope: scopeSnapshot, skillId }) => {
      await deleteProjectSkill({ projectId: scopeSnapshot.projectId, skillId });
      return { scope: scopeSnapshot, skillId };
    },
    onSuccess: ({ scope: scopeSnapshot, skillId }) => {
      queryClient.removeQueries({ queryKey: projectSkillQueryKey(scopeSnapshot, skillId) });
      queryClient.setQueryData<ProjectSkill[]>(projectSkillsQueryKey(scopeSnapshot), (current) =>
        current === undefined ? current : current.filter((item) => item.id !== skillId),
      );
      setDeleteOpen(false);
      deleteRequestedRef.current = false;
      publishResourceDeletion(queryClient, scopeSnapshot, 'skills');
      router.replace(context.hrefFor('/skills'));
    },
    onSettled: () => {
      deleteRequestedRef.current = false;
    },
  });

  const busy = saveMutation.isPending || deleteMutation.isPending;
  const draftGuard = useDraftGuard({
    dirty,
    message: t('editor.leaveWarning'),
    pending: busy,
  });

  const issueMessage = (issue: ProjectSkillFormIssue): string => {
    switch (issue) {
      case 'nameInvalid':
        return t('editor.errors.nameInvalid');
      case 'nameReserved':
        return t('editor.errors.nameReserved');
      case 'descriptionRequired':
        return t('editor.errors.descriptionRequired');
      case 'descriptionContainsNull':
        return t('editor.errors.descriptionContainsNull');
      case 'descriptionTooLong':
        return t('editor.errors.descriptionTooLong');
      case 'contentRequired':
        return t('editor.errors.contentRequired');
      case 'contentContainsNull':
        return t('editor.errors.contentContainsNull');
      case 'contentTooLong':
        return t('editor.errors.contentTooLong');
    }
  };

  const localError = (issue: ProjectSkillFormIssue): string | undefined => {
    if (!submitted || !issues.includes(issue)) {
      return undefined;
    }
    return issueMessage(issue);
  };

  const serverError = (field: string): string | undefined => {
    if (saveMutation.error?.kind !== 'validation') {
      return undefined;
    }
    return saveMutation.error.fields[field]?.[0];
  };

  const fieldError = (field: 'name' | 'description' | 'content', issue?: ProjectSkillFormIssue) =>
    (issue === undefined ? undefined : localError(issue)) ?? serverError(field);

  const leaveEditor = () => {
    if (draftGuard.confirmLeave()) {
      router.push(context.hrefFor('/skills'));
    }
  };

  const patch = (changes: Partial<ProjectSkillFormState>) => {
    if (busy) {
      return;
    }
    saveMutation.reset();
    setNoChangesNotice(false);
    setState((current) => ({ ...current, ...changes }));
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (busy || saveRequestedRef.current) {
      return;
    }
    const [firstIssue] = issues;
    const body = isCreate || firstIssue ? null : projectSkillUpdatePayload(skill, state);
    saveNotice.clear?.({
      reserveSpace: scope !== null && !firstIssue && (isCreate || body !== null),
    });
    setNoChangesNotice(false);
    setSubmitted(true);
    if (firstIssue) {
      saveNotice.invalid(t('editor.errors.summary'));
      const field = firstIssue.startsWith('name')
        ? nameRef.current
        : firstIssue.startsWith('description')
          ? descriptionRef.current
          : contentRef.current;
      if (field) {
        field.focus({ preventScroll: true });
        focusInvalidSaveField(field.id);
      }
      return;
    }
    const scopeSnapshot = scope;
    if (scopeSnapshot === null) {
      return;
    }
    if (mode === 'create' || skill === undefined) {
      saveRequestedRef.current = true;
      saveMutation.mutate({
        scope: scopeSnapshot,
        creating: true,
        body: projectSkillCreatePayload(state),
      });
      return;
    }
    if (body === null) {
      setNoChangesNotice(true);
      return;
    }
    saveRequestedRef.current = true;
    saveMutation.mutate({ scope: scopeSnapshot, creating: false, skillId: skill.id, body });
  };

  const confirmDelete = () => {
    const scopeSnapshot = scope;
    if (busy || scopeSnapshot === null || skill === undefined || deleteRequestedRef.current) {
      return;
    }
    deleteRequestedRef.current = true;
    deleteMutation.mutate({ scope: scopeSnapshot, skillId: skill.id });
  };

  const deleteSkill = () => {
    deleteRequestedRef.current = false;
    deleteMutation.reset();
    setDeleteOpen(true);
  };

  return (
    <div
      data-resource-editor=""
      className="flex flex-col gap-8 [&_input]:scroll-my-44 [&_select]:scroll-my-44 [&_textarea]:scroll-my-44"
    >
      <header className="flex flex-col gap-2">
        <SkillBackLink />
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {isCreate ? t('editor.createTitle') : t('editor.editTitle')}
        </h1>
        {!isCreate && skill !== undefined && (
          <p className="break-all font-mono text-sm text-ink-muted">{skill.id}</p>
        )}
      </header>

      <ProjectSkillNotice editor />

      <form id="project-skill-form" onSubmit={handleSubmit}>
        <fieldset disabled={busy} className="flex flex-col gap-6">
          <Field
            id="project-skill-name"
            label={t('editor.name')}
            hint={t('editor.nameHint')}
            error={fieldError('name', 'nameInvalid') ?? localError('nameReserved')}
          >
            {(control) => (
              <Input
                {...control}
                ref={nameRef}
                value={state.name}
                spellCheck={false}
                autoCapitalize="none"
                onChange={(event) => patch({ name: event.target.value })}
              />
            )}
          </Field>
          <Field
            id="project-skill-description"
            label={t('editor.description')}
            hint={t('editor.descriptionHint')}
            error={
              localError('descriptionRequired') ??
              localError('descriptionContainsNull') ??
              fieldError('description', 'descriptionTooLong') ??
              (skill !== undefined &&
              !containsSkillDescriptionText(skill.description ?? '') &&
              !containsSkillDescriptionText(state.description)
                ? t('editor.errors.descriptionRequired')
                : undefined)
            }
          >
            {(control) => (
              <Textarea
                {...control}
                ref={descriptionRef}
                aria-required="true"
                rows={3}
                value={state.description}
                onChange={(event) => patch({ description: event.target.value })}
              />
            )}
          </Field>
          <Field
            id="project-skill-content"
            label={t('editor.content')}
            hint={t('editor.contentHint')}
            error={
              fieldError('content', 'contentRequired') ??
              fieldError('content', 'contentContainsNull') ??
              fieldError('content', 'contentTooLong')
            }
          >
            {(control) => (
              <Textarea
                {...control}
                ref={contentRef}
                rows={18}
                spellCheck={false}
                className="min-h-80 resize-y font-mono text-base leading-relaxed sm:text-sm"
                value={state.content}
                onChange={(event) => patch({ content: event.target.value })}
              />
            )}
          </Field>
        </fieldset>
      </form>

      <EditorActionBar
        busy={busy}
        feedback={
          (saveMutation.isPending ||
            deleteMutation.isError ||
            (submitted && issues.length > 0) ||
            noChangesNotice) && (
            <>
              {deleteMutation.isError && deleteMutation.error !== null && (
                <DismissibleSkillError
                  error={deleteMutation.error}
                  dismissLabel={t('actions.dismiss')}
                  onDismiss={() => deleteMutation.reset()}
                />
              )}

              {submitted && issues.length > 0 && (
                <p className="text-sm font-medium text-danger">{t('editor.errors.summary')}</p>
              )}

              {noChangesNotice && (
                <p role="status" className="text-sm text-ink-muted">
                  {t('editor.noChanges')}
                </p>
              )}
              {saveMutation.isPending && (
                <p role="status" className="text-sm text-ink-muted">
                  {t('actions.saving')}
                </p>
              )}
            </>
          )
        }
      >
        <Button data-editor-save="" type="submit" form="project-skill-form" disabled={busy}>
          {busy
            ? isCreate
              ? t('actions.creating')
              : t('actions.saving')
            : isCreate
              ? t('actions.saveCreate')
              : t('actions.saveEdit')}
        </Button>
        <Button variant="secondary" onClick={leaveEditor} disabled={busy}>
          {t(!isCreate && !dirty ? 'actions.backToList' : 'actions.cancel')}
        </Button>
        {!isCreate && (
          <Button variant="ghost" className="text-danger" onClick={deleteSkill} disabled={busy}>
            {t('actions.delete')}
          </Button>
        )}
      </EditorActionBar>

      <ConfirmDialog
        open={deleteOpen}
        title={t('editor.deleteTitle')}
        description={skill === undefined ? undefined : t('editor.deleteBody', { name: skill.name })}
        confirmLabel={t('actions.deleteConfirm')}
        cancelLabel={t('actions.cancel')}
        onConfirm={confirmDelete}
        onCancel={() => {
          if (!deleteMutation.isPending) {
            setDeleteOpen(false);
            deleteRequestedRef.current = false;
          }
        }}
      />
    </div>
  );
}
