'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { focusInvalidSaveField, saveOutcomeHref, useSaveOutcome } from '@/components/save-outcome';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import type { ApiError } from '@/lib/api/errors';
import { useDraftGuard } from '@/lib/tenancy/project-context';
import { managementQueryKey, type TenancyScope } from '@/lib/tenancy/query-keys';
import {
  createWorkspaceFile,
  deleteWorkspaceFile,
  downloadWorkspaceFile,
  readWorkspaceFile,
  updateWorkspaceFile,
  workspaceFileQueryKey,
  workspaceFilesQueryKey,
} from '@/lib/filesystem/service';
import {
  fileContentError,
  filePathBreadcrumbs,
  isPlainTextFile,
  memoryFileTemplate,
  parentFilePath,
  skillFilePath,
  skillFileTemplate,
  validateFilePath,
  validateWorkspaceCreatePath,
  workspaceEntryLabel,
  type FileContentError,
  type FilePathError,
} from '@/lib/filesystem/paths';
import type { WorkspaceFile } from '@/lib/filesystem/schemas';
import { isWorkspaceSkillDefinition } from '@/lib/filesystem/skill-frontmatter';
import { CreateFileForm, type CreateFileMode } from './create-file-form';
import { DirectoryListing } from './directory-listing';
import { FileViewer } from './file-viewer';

export type FilesystemNavigationGuard = {
  dirty: boolean;
  pending: boolean;
  confirmLeave: () => boolean;
};

type FilesystemExplorerProps = {
  scope: TenancyScope | null;
  workspaceId: string;
  path: string;
  onNavigatePath: (path: string) => void;
  onGuardChange: (guard: FilesystemNavigationGuard) => void;
};

type FileMutationVariables = {
  scope: TenancyScope;
  projectId: string;
  workspaceId: string;
  path: string;
  content: string;
};

type CreateFileVariables = FileMutationVariables & { returnPath: string };
type DeleteFileVariables = Omit<FileMutationVariables, 'content'> & { recursive: boolean };
type DownloadFileVariables = {
  scope: TenancyScope;
  projectId: string;
  workspaceId: string;
  path: string;
  fileName: string;
};

type CachedDocument = { key: string; saved: string; draft: string };

function apiErrorDescription(error: ApiError, t: ReturnType<typeof useTranslations>): string {
  switch (error.kind) {
    case 'unauthenticated':
      return t('errors.api.unauthenticated');
    case 'emailNotVerified':
      return t('errors.api.emailNotVerified');
    case 'forbidden':
      return t('errors.api.forbidden');
    case 'notFound':
      return t('errors.api.notFound');
    case 'conflict':
      return t('errors.api.conflict');
    case 'csrf':
      return t('errors.api.csrf');
    case 'validation':
      return t('errors.api.validation');
    case 'unavailable':
      return t('errors.api.unavailable');
    case 'rateLimit':
      return t('errors.api.rateLimit');
    case 'network':
      return t('errors.api.network');
    default:
      return t('errors.api.server');
  }
}

function isProtectedDirectory(path: string): boolean {
  return path === '/' || path === '/wiki' || path === '/skills';
}

function sortEntries(entries: WorkspaceFile['entries']): NonNullable<WorkspaceFile['entries']> {
  return [...(entries ?? [])].sort((left, right) => {
    if (left.type !== right.type) {
      return left.type === 'directory' ? -1 : 1;
    }
    return left.name.localeCompare(right.name, 'it');
  });
}

function documentKey(scope: TenancyScope | null, workspaceId: string, path: string): string {
  return `${scope?.companyId ?? ''}:${scope?.projectId ?? ''}:${workspaceId}:${path}`;
}

function safeFilename(name: string): string {
  const cleanName = name.replace(/[\u0000-\u001f\u007f/\\]/gu, '').trim();
  return cleanName === '' || cleanName === '.' || cleanName === '..' ? 'download' : cleanName;
}

function pathErrorMessage(error: FilePathError, t: ReturnType<typeof useTranslations>): string {
  return t(`errors.path.${error}`);
}

function contentErrorMessage(
  error: FileContentError,
  t: ReturnType<typeof useTranslations>,
): string {
  return t(`errors.content.${error}`);
}

export function FilesystemExplorer({
  scope,
  workspaceId,
  path,
  onNavigatePath,
  onGuardChange,
}: FilesystemExplorerProps) {
  const t = useTranslations('filesystem');
  const saveNotice = useSaveOutcome();
  const queryClient = useQueryClient();
  const [search, setSearch] = useState('');
  const [editor, setEditor] = useState<CachedDocument | null>(null);
  const [actionError, setActionError] = useState<ApiError | null>(null);
  const [createMode, setCreateMode] = useState<CreateFileMode | null>(null);
  const [createPath, setCreatePath] = useState('');
  const [createContentDraft, setCreateContentDraft] = useState('');
  const [skillName, setSkillName] = useState('');
  const [skillDescription, setSkillDescription] = useState('');
  const [deleteOpen, setDeleteOpen] = useState(false);
  const currentKey = documentKey(scope, workspaceId, path);
  const activeRef = useRef(false);
  const pathError = validateFilePath(path, true);
  const queryKey = useMemo(
    () =>
      scope === null
        ? ['management', '*', '*', 'workspace', workspaceId, 'files', path]
        : workspaceFileQueryKey(scope, workspaceId, path),
    [scope, workspaceId, path],
  );
  const fileQuery = useQuery<WorkspaceFile, ApiError>({
    queryKey,
    queryFn: ({ signal }) => {
      if (scope === null) {
        return Promise.reject(new Error('Project scope is unavailable.'));
      }
      return readWorkspaceFile({ projectId: scope.projectId, workspaceId, path, signal });
    },
    enabled: scope !== null && pathError === null,
  });
  const file = fileQuery.data;
  const isTextFile = file?.type === 'file' && isPlainTextFile(file);
  const documentContent = isTextFile && typeof file.content === 'string' ? file.content : null;
  const dirtyEditor = editor?.key === currentKey && editor.draft !== editor.saved ? editor : null;
  const currentEditor =
    dirtyEditor ??
    (documentContent === null
      ? null
      : { key: currentKey, saved: documentContent, draft: documentContent });
  const editorDirty = dirtyEditor !== null;
  const creationDirty =
    createMode !== null &&
    (createPath.trim() !== '' ||
      createContentDraft !== '' ||
      skillName.trim() !== '' ||
      skillDescription !== '');
  const dirty = editorDirty || creationDirty;
  const createMutation = useMutation<WorkspaceFile, ApiError, CreateFileVariables>({
    mutationFn: (variables) =>
      createWorkspaceFile({
        projectId: variables.projectId,
        workspaceId: variables.workspaceId,
        path: variables.path,
        content: variables.content,
      }),
    onSuccess: async (_created, variables) => {
      if (!activeRef.current) {
        return;
      }
      await queryClient.invalidateQueries({
        queryKey: workspaceFilesQueryKey(variables.scope, variables.workspaceId),
      });
      if (activeRef.current && path === variables.returnPath) {
        setEditor(null);
        const message =
          variables.path === '/MEMORY.md'
            ? t('feedback.memoryCreated')
            : isWorkspaceSkillDefinition(variables.path)
              ? t('feedback.skillCreated')
              : t('feedback.fileCreated');
        saveNotice.success(message, saveOutcomeHref({ path: variables.path }));
        onNavigatePath(variables.path);
      }
      setCreateMode(null);
      setCreatePath('');
      setCreateContentDraft('');
      setSkillName('');
      setSkillDescription('');
      setActionError(null);
    },
    onError: (error) => {
      if (!activeRef.current) return;
      saveNotice.failure(error, apiErrorDescription(error, t));
      if (error.fields.path && createMode === 'file') focusInvalidSaveField('new-file-path');
      else if (error.fields.path && createMode === 'skill') focusInvalidSaveField('new-skill-name');
      else if (error.fields.content && createMode === 'file')
        focusInvalidSaveField('new-file-content');
      else if (error.fields.content && createMode === 'skill')
        focusInvalidSaveField('new-skill-description');
    },
  });
  const saveMutation = useMutation<WorkspaceFile, ApiError, FileMutationVariables>({
    mutationFn: (variables) =>
      updateWorkspaceFile({
        projectId: variables.projectId,
        workspaceId: variables.workspaceId,
        path: variables.path,
        content: variables.content,
      }),
    onSuccess: (saved, variables) => {
      if (!activeRef.current) {
        return;
      }
      queryClient.setQueryData<WorkspaceFile>(
        workspaceFileQueryKey(variables.scope, variables.workspaceId, variables.path),
        (existing) => ({ ...(existing ?? saved), ...saved, content: variables.content }),
      );
      const savedKey = documentKey(variables.scope, variables.workspaceId, variables.path);
      setEditor({ key: savedKey, saved: variables.content, draft: variables.content });
      setActionError(null);
      saveNotice.success(t('feedback.fileSaved'));
    },
    onError: (error) => {
      if (!activeRef.current) return;
      saveNotice.failure(error, apiErrorDescription(error, t));
      if (error.fields.content) focusInvalidSaveField('filesystem-editor');
    },
  });
  const deleteMutation = useMutation<void, ApiError, DeleteFileVariables>({
    mutationFn: (variables) =>
      deleteWorkspaceFile({
        projectId: variables.projectId,
        workspaceId: variables.workspaceId,
        path: variables.path,
        recursive: variables.recursive,
      }),
    onSuccess: async (_deleted, variables) => {
      if (!activeRef.current) {
        return;
      }
      const listingPath = parentFilePath(variables.path);
      await queryClient.invalidateQueries({
        queryKey: workspaceFilesQueryKey(variables.scope, variables.workspaceId),
      });
      setDeleteOpen(false);
      setEditor(null);
      if (activeRef.current) {
        onNavigatePath(listingPath);
      }
      setActionError(null);
    },
  });
  const downloadMutation = useMutation<Blob, ApiError, DownloadFileVariables>({
    mutationKey: managementQueryKey(scope, 'workspace', workspaceId, 'files', 'download'),
    mutationFn: (variables) =>
      downloadWorkspaceFile({
        projectId: variables.projectId,
        workspaceId: variables.workspaceId,
        path: variables.path,
      }),
    onError: (error) => {
      if (activeRef.current) {
        setActionError(error);
      }
    },
    onSuccess: (blob, variables) => {
      if (!activeRef.current) {
        return;
      }
      setActionError(null);
      const objectUrl = URL.createObjectURL(blob);
      try {
        const link = document.createElement('a');
        link.href = objectUrl;
        link.download = safeFilename(variables.fileName);
        link.rel = 'noopener';
        document.body.append(link);
        link.click();
        link.remove();
      } finally {
        window.setTimeout(() => URL.revokeObjectURL(objectUrl), 0);
      }
    },
  });
  const pending =
    createMutation.isPending ||
    saveMutation.isPending ||
    deleteMutation.isPending ||
    downloadMutation.isPending;
  const guardOptions = { dirty, message: t('leaveWarning'), pending };
  const draftGuard = useDraftGuard(guardOptions);
  const guard = useMemo<FilesystemNavigationGuard>(
    () => ({ dirty, pending, confirmLeave: draftGuard.confirmLeave }),
    [dirty, pending, draftGuard],
  );
  const wikiPagesLabel = t('wikiPages');
  const entries = useMemo(() => sortEntries(file?.entries), [file?.entries]);
  const visibleEntries = useMemo(() => {
    const query = search.trim().toLocaleLowerCase('it');
    return query === ''
      ? entries
      : entries.filter(
          (entry) =>
            entry.name.toLocaleLowerCase('it').includes(query) ||
            workspaceEntryLabel(entry.path, entry.name, wikiPagesLabel)
              .toLocaleLowerCase('it')
              .includes(query),
        );
  }, [entries, search, wikiPagesLabel]);
  const contentError =
    currentEditor === null || pathError !== null
      ? null
      : fileContentError(path, currentEditor.draft);
  const createFilePathError =
    createMode === 'file' ? validateWorkspaceCreatePath(createPath) : null;
  const skillPath = skillFilePath(skillName);
  const createTemplate =
    createMode === 'skill'
      ? skillFileTemplate(skillName, skillDescription)
      : createMode === 'memory'
        ? memoryFileTemplate()
        : createContentDraft;
  const createTargetPath =
    createMode === 'skill' ? skillPath : createMode === 'memory' ? '/MEMORY.md' : createPath;
  const createContentError =
    createMode === null || createTargetPath === null || createTargetPath === ''
      ? null
      : fileContentError(createTargetPath, createTemplate);

  useEffect(() => {
    activeRef.current = true;
    return () => {
      activeRef.current = false;
      void queryClient.cancelQueries({ queryKey, exact: true });
      queryClient.removeQueries({ queryKey, exact: true });
    };
  }, [queryClient, queryKey]);

  useEffect(() => {
    onGuardChange(guard);
    return () => {
      onGuardChange({ dirty: false, pending: false, confirmLeave: () => true });
    };
  }, [guard, onGuardChange]);

  function leaveCurrentFile(): boolean {
    return !pending && draftGuard.confirmLeave();
  }

  function navigateTo(nextPath: string) {
    if (!leaveCurrentFile()) {
      return;
    }
    void queryClient.cancelQueries({ queryKey, exact: true });
    queryClient.removeQueries({ queryKey, exact: true });
    setEditor(null);
    onNavigatePath(nextPath);
  }

  function openCreate(mode: CreateFileMode) {
    if (pending || (dirty && !draftGuard.confirmLeave())) {
      return;
    }
    createMutation.reset();
    setActionError(null);
    setCreateMode(mode);
    setCreatePath('');
    setCreateContentDraft('');
    setSkillName('');
    setSkillDescription('');
  }

  function closeCreate() {
    if (pending || !draftGuard.confirmLeave()) {
      return;
    }
    saveNotice.clear?.();
    setCreateMode(null);
    setCreatePath('');
    setCreateContentDraft('');
    setSkillName('');
    setSkillDescription('');
  }

  function submitCreate(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (
      scope === null ||
      pending ||
      createTargetPath === null ||
      createTargetPath === '' ||
      validateWorkspaceCreatePath(createTargetPath) !== null ||
      createContentError !== null
    ) {
      return;
    }
    saveNotice.clear?.();
    createMutation.mutate({
      scope,
      projectId: scope.projectId,
      workspaceId,
      path: createTargetPath,
      content: createTemplate,
      returnPath: path,
    });
  }

  function saveCurrentFile() {
    if (scope === null || currentEditor === null || contentError !== null || pending) {
      return;
    }
    saveNotice.clear?.();
    saveMutation.reset();
    saveMutation.mutate({
      scope,
      projectId: scope.projectId,
      workspaceId,
      path,
      content: currentEditor.draft,
    });
  }

  function downloadCurrentFile() {
    if (scope === null || file === undefined || file.type !== 'file' || pending) {
      return;
    }
    setActionError(null);
    downloadMutation.mutate({
      scope,
      projectId: scope.projectId,
      workspaceId,
      path: file.path,
      fileName: file.name,
    });
  }

  function requestDelete() {
    if (file === undefined || isProtectedDirectory(file.path) || !leaveCurrentFile()) {
      return;
    }
    deleteMutation.reset();
    setDeleteOpen(true);
  }

  function confirmDelete() {
    if (scope === null || file === undefined || isProtectedDirectory(file.path)) {
      return;
    }
    deleteMutation.mutate({
      scope,
      projectId: scope.projectId,
      workspaceId,
      path: file.path,
      recursive: file.type === 'directory',
    });
  }

  function retryFile() {
    void fileQuery.refetch();
  }

  const actionErrorMessage = actionError === null ? null : apiErrorDescription(actionError, t);
  const mutationError = deleteMutation.error;
  const mutationErrorMessage =
    mutationError === null ? null : apiErrorDescription(mutationError, t);

  return (
    <Card className="min-w-0">
      <CardHeader>
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex flex-col gap-1.5">
            <CardTitle>{t('title')}</CardTitle>
            <p className="max-w-2xl text-sm leading-relaxed text-ink-muted">{t('description')}</p>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="secondary"
              onClick={() => navigateTo('/wiki')}
              disabled={pending}
            >
              {t('shortcuts.wiki')}
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => navigateTo('/skills')}
              disabled={pending}
            >
              {t('shortcuts.skills')}
            </Button>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => navigateTo('/MEMORY.md')}
              disabled={pending}
            >
              {t('shortcuts.memory')}
            </Button>
          </div>
        </div>
      </CardHeader>
      <CardContent className="flex min-w-0 flex-col gap-5">
        {mutationErrorMessage !== null && (
          <p
            role="alert"
            className="rounded-lg border border-danger/30 bg-surface px-4 py-3 text-sm text-danger"
          >
            {mutationErrorMessage}
          </p>
        )}
        {actionErrorMessage !== null && (
          <p
            role="alert"
            className="rounded-lg border border-danger/30 bg-surface px-4 py-3 text-sm text-danger"
          >
            {actionErrorMessage}
          </p>
        )}
        <nav
          aria-label={t('breadcrumbs.label')}
          className="flex flex-wrap items-center gap-2 text-sm"
        >
          {filePathBreadcrumbs(path).map((crumb, index, breadcrumbs) => (
            <span key={crumb.path} className="inline-flex items-center gap-2">
              {index > 0 && (
                <span aria-hidden="true" className="text-ink-muted">
                  /
                </span>
              )}
              <button
                type="button"
                aria-current={index === breadcrumbs.length - 1 ? 'location' : undefined}
                onClick={() => navigateTo(crumb.path)}
                className="rounded-sm text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                disabled={pending || index === breadcrumbs.length - 1}
              >
                {workspaceEntryLabel(crumb.path, crumb.label, wikiPagesLabel)}
              </button>
            </span>
          ))}
        </nav>
        {pathError !== null ? (
          <ResourceState
            variant="error"
            title={t('errors.invalidPathTitle')}
            description={pathErrorMessage(pathError, t)}
          />
        ) : fileQuery.isPending ? (
          <ResourceState variant="loading" title={t('states.loading')} />
        ) : fileQuery.error?.kind === 'unavailable' ? (
          <ResourceState
            variant="error"
            title={t('errors.serviceUnavailableTitle')}
            description={t('errors.serviceUnavailableBody')}
            action={{ label: t('actions.retryFiles'), onClick: retryFile }}
          />
        ) : fileQuery.error !== null &&
          !(path === '/MEMORY.md' && fileQuery.error.kind === 'notFound') ? (
          <ResourceErrorState error={fileQuery.error} onRetry={retryFile} />
        ) : fileQuery.error?.kind === 'notFound' && path === '/MEMORY.md' ? (
          <ResourceState
            variant="empty"
            title={t('states.memoryMissingTitle')}
            description={t('states.memoryMissingBody')}
            action={{ label: t('actions.createMemory'), onClick: () => openCreate('memory') }}
          />
        ) : file?.type === 'directory' ? (
          <DirectoryListing
            entries={visibleEntries}
            search={search}
            onSearchChange={setSearch}
            onOpen={(entry) => navigateTo(entry.path)}
            onCreateFile={() => openCreate('file')}
            onCreateSkill={() => openCreate('skill')}
            disabled={pending}
            searchLabel={t('search.label')}
            searchPlaceholder={t('search.placeholder')}
            emptyText={search.trim() === '' ? t('states.folderEmpty') : t('states.searchEmpty')}
            addFileLabel={t('actions.createFile')}
            addSkillLabel={t('actions.createSkill')}
            folderTitle={t('folder.title')}
            currentOnly={t('folder.currentOnly')}
          />
        ) : file?.type === 'file' ? (
          <FileViewer
            file={file}
            textFile={isTextFile}
            content={currentEditor?.draft ?? documentContent ?? ''}
            dirty={editorDirty}
            pending={pending}
            contentError={contentError}
            serverContentError={
              saveMutation.error?.fields.content ? t('errors.api.validation') : undefined
            }
            onContentChange={(draft) => {
              if (currentEditor !== null) {
                setEditor({ ...currentEditor, draft });
              }
            }}
            onSave={saveCurrentFile}
            onDownload={() => void downloadCurrentFile()}
            onDelete={requestDelete}
            canDelete={!isProtectedDirectory(file.path)}
            labels={{
              editor: t('editor.label'),
              editorHint: isWorkspaceSkillDefinition(path) ? t('editor.skillHint') : undefined,
              readOnly: t('editor.readOnly'),
              save: t('actions.saveFile'),
              saving: t('actions.saving'),
              download: t('actions.download'),
              delete: t('actions.deleteFile'),
              dirty: t('editor.unsaved'),
              saved: t('editor.saved'),
              errors: {
                empty: t('errors.content.empty'),
                invalidUtf8: t('errors.content.invalidUtf8'),
                tooManyBytes: t('errors.content.tooManyBytes'),
                tooManyLines: t('errors.content.tooManyLines'),
                memoryTooLong: t('errors.content.memoryTooLong'),
                skillDescriptionRequired: t('errors.content.skillDescriptionRequired'),
              },
            }}
          />
        ) : null}
        {createMode !== null && (
          <CreateFileForm
            mode={createMode}
            serverPathError={
              createMutation.error?.fields.path ? t('errors.invalidCreatePath') : undefined
            }
            serverContentError={
              createMutation.error?.fields.content ? t('errors.api.validation') : undefined
            }
            path={createPath}
            content={createTemplate}
            skillName={skillName}
            skillDescription={skillDescription}
            skillDescriptionError={
              createMode === 'skill' &&
              (createContentError === 'skillDescriptionRequired' ||
                createMutation.error?.fields.content)
                ? t('errors.invalidSkillDescription')
                : undefined
            }
            skillFileHint={
              createMode === 'file' && isWorkspaceSkillDefinition(createPath)
                ? t('editor.skillHint')
                : undefined
            }
            skillPath={skillPath}
            pathError={createFilePathError}
            contentError={createContentError}
            pending={createMutation.isPending}
            onPathChange={setCreatePath}
            onContentChange={setCreateContentDraft}
            onSkillNameChange={setSkillName}
            onSkillDescriptionChange={setSkillDescription}
            onSubmit={submitCreate}
            onCancel={closeCreate}
            labels={{
              title: t(`create.${createMode}.title`),
              description: t(`create.${createMode}.description`),
              path: t('create.path'),
              skillName: t('create.skillName'),
              skillDescription: t('create.skillDescription'),
              skillDescriptionHint: t('create.skillDescriptionHint'),
              content: t('create.content'),
              template: t('create.template'),
              submit: t(
                `actions.create${createMode === 'skill' ? 'Skill' : createMode === 'memory' ? 'Memory' : 'File'}`,
              ),
              cancel: t('actions.cancel'),
              invalidPath: t(
                createFilePathError === 'managedWiki'
                  ? 'errors.managedWikiCreatePath'
                  : 'errors.invalidCreatePath',
              ),
              invalidSkillName: t('errors.invalidSkillName'),
              invalidContent:
                createContentError === null ? '' : contentErrorMessage(createContentError, t),
              pending: t('actions.saving'),
            }}
          />
        )}
        {file?.type === 'directory' && !isProtectedDirectory(file.path) && (
          <div className="flex justify-end">
            <Button variant="danger" size="sm" onClick={requestDelete} disabled={pending}>
              {t('actions.deleteFolder')}
            </Button>
          </div>
        )}
        <ConfirmDialog
          open={deleteOpen}
          title={file?.type === 'directory' ? t('delete.folderTitle') : t('delete.fileTitle')}
          description={t(file?.type === 'directory' ? 'delete.folderBody' : 'delete.fileBody', {
            path: file?.path ?? path,
          })}
          confirmLabel={
            file?.type === 'directory' ? t('actions.deleteFolder') : t('actions.deleteFile')
          }
          cancelLabel={t('actions.cancel')}
          onConfirm={confirmDelete}
          onCancel={() => setDeleteOpen(false)}
        />
      </CardContent>
    </Card>
  );
}
