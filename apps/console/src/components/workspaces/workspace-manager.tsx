'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter, useSearchParams } from 'next/navigation';
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { focusInvalidSaveField, useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import type { ApiError } from '@/lib/api/errors';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import {
  createWorkspace,
  getWorkspace,
  listWorkspaces,
  updateWorkspace,
  workspacesQueryKey,
} from '@/lib/workspaces/service';
import { workspaceDescription, type Workspace } from '@/lib/workspaces/schemas';
import {
  FilesystemExplorer,
  type FilesystemNavigationGuard,
} from '@/components/filesystem/filesystem-explorer';

function workspaceDetailsQueryKey(scope: TenancyScope, workspaceId: string) {
  return managementQueryKey(scope, 'workspace', workspaceId);
}

function descriptionMetadata(
  workspace: Workspace | null,
  description: string,
): Record<string, unknown> {
  const existingMetadata = workspace?.metadata;
  const metadata = Array.isArray(existingMetadata)
    ? Object.fromEntries(existingMetadata.map((value, index) => [String(index), value]))
    : { ...(existingMetadata ?? {}) };
  const trimmedDescription = description.trim();
  if (trimmedDescription === '') {
    delete metadata.description;
  } else {
    metadata.description = trimmedDescription;
  }
  return metadata;
}

type WorkspaceMutationVariables = {
  scope: TenancyScope;
  projectId: string;
  name: string;
  metadata?: Record<string, unknown>;
};

type WorkspaceUpdateVariables = WorkspaceMutationVariables & { workspaceId: string };

export function WorkspaceManager() {
  const context = useProjectContext();
  return <WorkspaceManagerScope key={context.scopeKey ?? 'none'} />;
}

function WorkspaceManagerScope() {
  const searchParams = useSearchParams();
  const workspaceKey = searchParams.get('workspace') ?? 'none';
  return <WorkspaceManagerContent key={workspaceKey} />;
}

function WorkspaceManagerContent() {
  const t = useTranslations('workspaces');
  const saveNotice = useSaveOutcome();
  const context = useProjectContext();
  const router = useRouter();
  const searchParams = useSearchParams();
  const queryClient = useQueryClient();
  const [createOpen, setCreateOpen] = useState(false);
  const [pendingNotice, setPendingNotice] = useState(false);
  const [workspaceFormDraft, setWorkspaceFormDraft] = useState<{
    key: string;
    name: string;
    description: string;
  } | null>(null);
  const activeRef = useRef(false);
  const fileGuardRef = useRef<FilesystemNavigationGuard>({
    dirty: false,
    pending: false,
    confirmLeave: () => true,
  });
  const requestedWorkspaceId = searchParams.get('workspace');
  const requestedPath = searchParams.get('path') ?? '/';
  const scope = context.scope;
  const workspacesQuery = useQuery<Workspace[], ApiError>({
    queryKey: scope === null ? ['management', '*', '*', 'workspaces'] : workspacesQueryKey(scope),
    queryFn: ({ signal }) => listWorkspaces({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });
  const workspaces = useMemo(() => workspacesQuery.data ?? [], [workspacesQuery.data]);
  const workspaceIsListed =
    requestedWorkspaceId === null ||
    workspaces.some((workspace) => workspace.id === requestedWorkspaceId);
  const workspaceId =
    requestedWorkspaceId === null
      ? (workspaces[0]?.id ?? null)
      : workspaceIsListed
        ? requestedWorkspaceId
        : null;
  const selectedWorkspace = workspaces.find((workspace) => workspace.id === workspaceId) ?? null;
  const detailsQuery = useQuery<Workspace, ApiError>({
    queryKey:
      scope === null || workspaceId === null
        ? ['management', '*', '*', 'workspace', 'none']
        : workspaceDetailsQueryKey(scope, workspaceId),
    queryFn: ({ signal }) =>
      scope === null || workspaceId === null
        ? Promise.reject(new Error('Workspace scope is unavailable.'))
        : getWorkspace({ projectId: scope.projectId, workspaceId, signal }),
    enabled: scope !== null && workspaceId !== null && workspaceIsListed,
  });
  const currentWorkspace = detailsQuery.data ?? selectedWorkspace;
  const savedName = currentWorkspace?.name ?? '';
  const savedDescription = currentWorkspace === null ? '' : workspaceDescription(currentWorkspace);
  const formKey = createOpen ? 'create' : (currentWorkspace?.id ?? 'none');
  const formDraft = workspaceFormDraft?.key === formKey ? workspaceFormDraft : null;
  const name = formDraft?.name ?? (createOpen ? '' : savedName);
  const description = formDraft?.description ?? (createOpen ? '' : savedDescription);
  const workspaceDirty = createOpen
    ? name.trim() !== '' || description.trim() !== ''
    : currentWorkspace !== null && (name !== savedName || description !== savedDescription);
  const createMutation = useMutation<Workspace, ApiError, WorkspaceMutationVariables>({
    mutationFn: (variables) =>
      createWorkspace({
        projectId: variables.projectId,
        name: variables.name,
        metadata: variables.metadata,
      }),
    onSuccess: (workspace, variables) => {
      if (!activeRef.current) {
        return;
      }
      queryClient.setQueryData<Workspace[]>(workspacesQueryKey(variables.scope), (existing) => [
        ...(existing ?? []).filter((item) => item.id !== workspace.id),
        workspace,
      ]);
      setCreateOpen(false);
      setWorkspaceFormDraft(null);

      if (
        activeRef.current &&
        context.scopeKey === `${variables.scope.companyId}:${variables.scope.projectId}`
      ) {
        const href = context.hrefFor('/workspace', { workspace: workspace.id, path: '/' });
        saveNotice.success(t('feedback.created'), href);
        router.push(href);
      }
    },
    onError: (error) => {
      if (!activeRef.current) return;
      saveNotice.failure(error, t(`errors.api.${error.kind}`));
      if (error.fields.name) focusInvalidSaveField('workspace-create-name');
      else if (error.fields.description || error.fields['metadata.description']) {
        focusInvalidSaveField('workspace-create-description');
      }
    },
  });

  const updateMutation = useMutation<Workspace, ApiError, WorkspaceUpdateVariables>({
    mutationFn: (variables) =>
      updateWorkspace({
        projectId: variables.projectId,
        workspaceId: variables.workspaceId,
        name: variables.name,
        metadata: variables.metadata,
      }),
    onSuccess: (workspace, variables) => {
      if (!activeRef.current) {
        return;
      }
      queryClient.setQueryData<Workspace[]>(workspacesQueryKey(variables.scope), (existing) =>
        existing?.map((item) => (item.id === workspace.id ? workspace : item)),
      );
      queryClient.setQueryData(workspaceDetailsQueryKey(variables.scope, workspace.id), workspace);
      setWorkspaceFormDraft(null);
      saveNotice.success(t('feedback.saved'));
    },
    onError: (error) => {
      if (!activeRef.current) return;
      saveNotice.failure(error, t(`errors.api.${error.kind}`));
      if (error.fields.name) focusInvalidSaveField('workspace-edit-name');
      else if (error.fields.description || error.fields['metadata.description']) {
        focusInvalidSaveField('workspace-edit-description');
      }
    },
  });
  const workspacePending = createMutation.isPending || updateMutation.isPending;
  const guardOptions = {
    dirty: workspaceDirty,
    message: t('leaveWarning'),
    pending: workspacePending,
  };
  const workspaceGuard = useDraftGuard(guardOptions);

  useEffect(() => {
    activeRef.current = true;
    return () => {
      activeRef.current = false;
    };
  }, []);

  useEffect(() => {
    const firstWorkspace = workspaces[0];
    if (requestedWorkspaceId !== null || firstWorkspace === undefined || scope === null) {
      return;
    }
    router.replace(context.hrefFor('/workspace', { workspace: firstWorkspace.id, path: '/' }));
  }, [requestedWorkspaceId, workspaces, scope, context, router]);

  const reportFilesystemGuard = useCallback((guard: FilesystemNavigationGuard) => {
    fileGuardRef.current = guard;
  }, []);

  const canLeaveWorkspace = useCallback(() => {
    if (workspacePending || fileGuardRef.current.pending) {
      setPendingNotice(true);
      return false;
    }
    if (!workspaceGuard.confirmLeave()) {
      return false;
    }
    return fileGuardRef.current.confirmLeave();
  }, [workspacePending, workspaceGuard]);

  const navigateToWorkspace = useCallback(
    (nextWorkspaceId: string) => {
      if (!canLeaveWorkspace()) {
        return;
      }
      saveNotice.clear?.();
      router.push(context.hrefFor('/workspace', { workspace: nextWorkspaceId, path: '/' }));
    },
    [canLeaveWorkspace, context, router, saveNotice.clear],
  );

  function toggleCreate() {
    if (workspacePending) {
      setPendingNotice(true);
      return;
    }
    if (!canLeaveWorkspace()) {
      return;
    }
    saveNotice.clear?.();
    setCreateOpen((open) => !open);
    setWorkspaceFormDraft(null);
    createMutation.reset();
  }

  function updateWorkspaceName(value: string) {
    setWorkspaceFormDraft({ key: formKey, name: value, description });
  }

  function updateWorkspaceDescription(value: string) {
    setWorkspaceFormDraft({ key: formKey, name, description: value });
  }

  function submitWorkspace(
    event: FormEvent<HTMLFormElement>,
    values: { name: string; description: string },
  ) {
    event.preventDefault();
    if (scope === null || values.name.trim() === '' || workspacePending) {
      return;
    }
    saveNotice.clear?.();
    setPendingNotice(false);
    if (createOpen) {
      createMutation.mutate({
        projectId: scope.projectId,
        name: values.name.trim(),
        ...(values.description.trim() === ''
          ? {}
          : { metadata: descriptionMetadata(null, values.description) }),
        scope,
      });
      return;
    }
    if (currentWorkspace === null) {
      return;
    }
    updateMutation.mutate({
      projectId: scope.projectId,
      workspaceId: currentWorkspace.id,
      name: values.name.trim(),
      ...(values.description === savedDescription
        ? {}
        : { metadata: descriptionMetadata(currentWorkspace, values.description) }),
      scope,
    });
  }

  if (workspacesQuery.isPending) {
    return <ResourceState variant="loading" title={t('states.loading')} />;
  }
  if (workspacesQuery.error !== null) {
    return (
      <ResourceErrorState
        error={workspacesQuery.error}
        onRetry={() => void workspacesQuery.refetch()}
      />
    );
  }

  return (
    <div className="flex flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-sm font-medium text-accent">{t('eyebrow')}</p>
          <h1 className="text-3xl font-semibold leading-tight text-ink">{t('title')}</h1>
          <p className="max-w-2xl text-base leading-relaxed text-ink-muted">{t('intro')}</p>
        </div>
        <Button onClick={toggleCreate}>
          {createOpen ? t('actions.cancelCreate') : t('actions.create')}
        </Button>
      </header>

      {pendingNotice && workspacePending && (
        <p role="status" className="text-sm text-ink-muted">
          {t('errors.pending')}
        </p>
      )}
      <div className="grid gap-6 lg:grid-cols-[minmax(15rem,0.8fr)_minmax(0,2fr)]">
        <Card className="h-fit">
          <CardHeader>
            <CardTitle>{t('list.title')}</CardTitle>
            <p className="text-sm leading-relaxed text-ink-muted">{t('list.description')}</p>
          </CardHeader>
          <CardContent className="flex flex-col gap-2">
            {workspaces.length === 0 ? (
              <div className="flex flex-col items-start gap-3 py-2">
                <p className="text-sm leading-relaxed text-ink-muted">{t('list.empty')}</p>
              </div>
            ) : (
              <ul className="flex flex-col gap-2">
                {workspaces.map((workspace) => {
                  const active = workspace.id === workspaceId;
                  return (
                    <li key={workspace.id}>
                      <button
                        type="button"
                        aria-current={active ? 'page' : undefined}
                        onClick={() => navigateToWorkspace(workspace.id)}
                        className={`flex min-h-14 w-full flex-col items-start gap-1 rounded-lg border px-3 py-2.5 text-start transition-[background-color,border-color] ${active ? 'border-accent bg-accent/5' : 'border-border bg-surface hover:bg-surface-muted'}`}
                      >
                        <span className="font-medium text-ink">{workspace.name}</span>
                        <span className="line-clamp-2 text-sm leading-relaxed text-ink-muted">
                          {workspaceDescription(workspace) || t('list.noDescription')}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
          </CardContent>
        </Card>

        <div className="flex min-w-0 flex-col gap-6">
          {createOpen ? (
            <WorkspaceForm
              mode="create"
              name={name}
              description={description}
              pending={createMutation.isPending}
              fieldErrors={createMutation.error?.fields}
              onNameChange={updateWorkspaceName}
              onDescriptionChange={updateWorkspaceDescription}
              onSubmit={submitWorkspace}
              onCancel={toggleCreate}
            />
          ) : workspaceId === null ? (
            requestedWorkspaceId !== null && !workspaceIsListed ? (
              <ResourceState
                variant="error"
                title={t('states.workspaceUnavailableTitle')}
                description={t('states.workspaceUnavailableBody')}
              />
            ) : (
              <ResourceState
                variant="empty"
                title={t('states.emptyTitle')}
                description={t('states.emptyBody')}
                action={{ label: t('actions.create'), onClick: toggleCreate }}
              />
            )
          ) : detailsQuery.isPending ? (
            <ResourceState variant="loading" title={t('states.workspaceLoading')} />
          ) : detailsQuery.error !== null ? (
            <ResourceErrorState
              error={detailsQuery.error}
              onRetry={() => void detailsQuery.refetch()}
            />
          ) : currentWorkspace !== null ? (
            <>
              <WorkspaceForm
                mode="edit"
                name={name}
                description={description}
                pending={updateMutation.isPending}
                fieldErrors={updateMutation.error?.fields}
                onNameChange={updateWorkspaceName}
                onDescriptionChange={updateWorkspaceDescription}
                onSubmit={submitWorkspace}
                onCancel={() => {
                  setWorkspaceFormDraft(null);
                  updateMutation.reset();
                }}
              />
              <FilesystemExplorer
                key={`${context.scopeKey ?? 'none'}:${currentWorkspace.id}:${requestedPath}`}
                scope={scope}
                workspaceId={currentWorkspace.id}
                path={requestedPath}
                onNavigatePath={(path) => {
                  router.push(
                    context.hrefFor('/workspace', { workspace: currentWorkspace.id, path }),
                  );
                }}
                onGuardChange={reportFilesystemGuard}
              />
            </>
          ) : null}
        </div>
      </div>
    </div>
  );
}

function WorkspaceForm({
  mode,
  name,
  description,
  pending,
  fieldErrors,
  onNameChange,
  onDescriptionChange,
  onSubmit,
  onCancel,
}: {
  mode: 'create' | 'edit';
  name: string;
  description: string;
  pending: boolean;
  fieldErrors?: ApiError['fields'];
  onNameChange: (value: string) => void;
  onDescriptionChange: (value: string) => void;
  onSubmit: (
    event: FormEvent<HTMLFormElement>,
    values: { name: string; description: string },
  ) => void;
  onCancel: () => void;
}) {
  const t = useTranslations('workspaces');
  const formId = `workspace-${mode}`;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t(`form.${mode}.title`)}</CardTitle>
        <p className="text-sm leading-relaxed text-ink-muted">{t(`form.${mode}.description`)}</p>
      </CardHeader>
      <CardContent>
        <form
          id={formId}
          className="flex flex-col gap-5"
          onSubmit={(event) => onSubmit(event, { name, description })}
        >
          <Field
            id={`${formId}-name`}
            label={t('form.name')}
            error={fieldErrors?.name ? t('errors.invalidName') : undefined}
          >
            {(control) => (
              <Input
                {...control}
                name="name"
                value={name}
                onChange={(event) => onNameChange(event.currentTarget.value)}
                maxLength={255}
                required
                autoComplete="off"
              />
            )}
          </Field>
          <Field
            id={`${formId}-description`}
            label={t('form.descriptionLabel')}
            error={
              fieldErrors?.description || fieldErrors?.['metadata.description']
                ? t('errors.invalidDescription')
                : undefined
            }
          >
            {(control) => (
              <Textarea
                {...control}
                name="description"
                value={description}
                onChange={(event) => onDescriptionChange(event.currentTarget.value)}
                rows={3}
                maxLength={1000}
              />
            )}
          </Field>
          <div className="flex flex-wrap gap-3">
            <Button type="submit" disabled={pending || name.trim() === ''}>
              {pending
                ? t('actions.saving')
                : t(`actions.save${mode === 'create' ? 'Create' : 'Edit'}`)}
            </Button>
            {mode === 'edit' && (
              <Button type="button" variant="secondary" onClick={onCancel} disabled={pending}>
                {t('actions.reset')}
              </Button>
            )}
          </div>
        </form>
      </CardContent>
    </Card>
  );
}
