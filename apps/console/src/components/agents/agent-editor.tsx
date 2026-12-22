'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useLayoutEffect, useRef, useState } from 'react';
import {
  agentCreatePayload,
  agentFormIssues,
  agentFormStateFromAgent,
  agentUpdatePayload,
  emptyAgentFormState,
  isAgentFormDirty,
  parseJsonContainer,
  type AgentFormIssue,
  type AgentFormState,
} from '@/lib/agents/agent-form-state';
import { modelSelectOptions } from '@/lib/agents/model-catalog';
import {
  reconcileToolEntries,
  selectedToolNames,
  toolSelectOptions,
} from '@/lib/agents/tool-catalog';
import {
  agentModelsQueryKey,
  agentQueryKey,
  agentsQueryKey,
  clientToolsQueryKey,
  createAgent,
  deleteAgent,
  getAgent,
  listClientTools,
  listLlmModels,
  updateAgent,
} from '@/lib/agents/service';
import {
  clientToolNames,
  llmModelOptions,
  type Agent,
  type ModelCatalog,
  type ModelCatalogEntry,
  type ProjectTool,
} from '@/lib/agents/schemas';
import { ApiError } from '@/lib/api/errors';
import { JsonField } from '@/components/agents/json-field';
import { AgentSwitch } from '@/components/agents/agent-switch';
import { AgentToolList } from '@/components/agents/agent-tool-list';
import { FeatureTabs } from '@/components/agents/feature-tabs';
import { ModelCostCard } from '@/components/agents/model-cost-card';
import { ModelSelect } from '@/components/agents/model-select';
import { MarkdownEditor } from '@/components/markdown-editor';
import { MultiSelect } from '@/components/multi-select';
import { ResourceErrorState, ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { publishResourceCreation, useClearResourceFeedback } from '@/components/resource-feedback';
import { EditorActionBar } from '@/components/editor-action-bar';
import { focusInvalidSaveField, useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { useProjectContext, useDraftGuard } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

type AgentEditorTab = 'general' | 'instructions' | 'tools' | 'permissions';

function issueTab(issue: AgentFormIssue): AgentEditorTab {
  switch (issue) {
    case 'nameRequired':
      return 'general';
    case 'promptRequired':
      return 'instructions';
    case 'permissionsInvalid':
      return 'permissions';
    case 'configInvalid':
    case 'configForbiddenKey':
      return 'general';
  }
}

function DismissibleError({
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

export type AgentEditorPageProps = {
  mode: 'create' | 'edit';
  agentId?: string;
};

export function AgentEditorPage({ mode, agentId }: AgentEditorPageProps) {
  const t = useTranslations('agents');
  const context = useProjectContext();
  const scope = context.scope;

  const detailQuery = useQuery<Agent, ApiError>({
    queryKey:
      scope !== null && agentId !== undefined
        ? agentQueryKey(scope, agentId)
        : ['agents', 'editor-idle'],
    queryFn: ({ signal }) =>
      getAgent({ projectId: scope?.projectId ?? '', agentId: agentId ?? '', signal }),
    enabled: mode === 'edit' && scope !== null && agentId !== undefined,
  });

  const modelsQuery = useQuery<ModelCatalog, ApiError>({
    queryKey: scope !== null ? agentModelsQueryKey(scope) : ['agents', 'models-idle'],
    queryFn: ({ signal }) => listLlmModels({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  const toolsQuery = useQuery<ProjectTool[], ApiError>({
    queryKey: scope !== null ? clientToolsQueryKey(scope) : ['agents', 'tools-idle'],
    queryFn: ({ signal }) => listClientTools({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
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
        <BackLink />
        <ResourceErrorState error={detailQuery.error} onRetry={() => void detailQuery.refetch()} />
      </div>
    );
  }

  const agent = mode === 'edit' ? detailQuery.data : undefined;

  return (
    <AgentEditorForm
      key={[context.scopeKey ?? 'none', mode, agentId ?? 'create'].join(':')}
      mode={mode}
      agent={agent}
      models={modelsQuery.data === undefined ? [] : modelsQuery.data.data}
      modelCatalogUnavailable={modelsQuery.isError}
      projectTools={toolsQuery.data ?? []}
    />
  );
}

function BackLink() {
  const t = useTranslations('agents');
  const context = useProjectContext();
  return (
    <Link
      href={context.hrefFor('/agents')}
      onClick={guardNavigationClick}
      className="w-fit rounded text-sm font-medium text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
    >
      {t('editor.backToList')}
    </Link>
  );
}

type AgentEditorFormProps = {
  mode: 'create' | 'edit';
  agent: Agent | undefined;
  models: readonly ModelCatalogEntry[];
  modelCatalogUnavailable: boolean;
  projectTools: readonly ProjectTool[];
};

function AgentEditorForm({
  mode,
  agent,
  models,
  modelCatalogUnavailable,
  projectTools,
}: AgentEditorFormProps) {
  const t = useTranslations('agents');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const scope = context.scope;
  useClearResourceFeedback(queryClient, scope, 'agents');
  const saveNotice = useSaveOutcome();
  const [initialState, setInitialState] = useState<AgentFormState>(() =>
    agent === undefined ? emptyAgentFormState() : agentFormStateFromAgent(agent),
  );
  const [state, setState] = useState<AgentFormState>(initialState);
  const [activeTab, setActiveTab] = useState<AgentEditorTab>('general');
  const [focusRequest, setFocusRequest] = useState<{ id: string } | null>(null);
  const [promptEditorVersion, setPromptEditorVersion] = useState(0);

  useLayoutEffect(() => {
    if (focusRequest !== null) {
      focusInvalidSaveField(focusRequest.id);
    }
  }, [focusRequest]);
  const [submitted, setSubmitted] = useState(false);
  const [noChangesNotice, setNoChangesNotice] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const deleteRequestedRef = useRef(false);
  const dirty = isAgentFormDirty(state, initialState);
  const issues = agentFormIssues(state);
  const isCreate = mode === 'create' || agent === undefined;

  const errorMessage = (issue: AgentFormIssue): string | undefined => {
    if (!submitted || !issues.includes(issue)) {
      return undefined;
    }
    return issueMessage(issue);
  };

  function issueMessage(issue: AgentFormIssue): string {
    switch (issue) {
      case 'nameRequired':
        return t('editor.errors.nameRequired');
      case 'promptRequired':
        return t('editor.errors.promptRequired');
      case 'permissionsInvalid':
        return t('editor.errors.permissionsInvalid');
      case 'configInvalid':
        return t('editor.errors.configInvalid');
      case 'configForbiddenKey':
        return t('editor.errors.configForbiddenKey');
    }
  }

  const leaveEditor = () => {
    if (!draftGuard.confirmLeave()) {
      return;
    }
    router.push(context.hrefFor('/agents'));
  };

  const saveMutation = useMutation<
    { saved: Agent; scope: NonNullable<typeof scope> },
    ApiError,
    Record<string, unknown>
  >({
    mutationFn: async (body) => {
      const scopeSnapshot = scope;
      if (scopeSnapshot === null) {
        throw new ApiError('server');
      }
      const saved =
        isCreate || agent === undefined
          ? await createAgent({ projectId: scopeSnapshot.projectId, body })
          : await updateAgent({ projectId: scopeSnapshot.projectId, agentId: agent.id, body });
      return { saved, scope: scopeSnapshot };
    },
    onSuccess: ({ saved, scope: scopeSnapshot }) => {
      const savedState = agentFormStateFromAgent(saved);
      setInitialState(savedState);
      setState(savedState);
      setNoChangesNotice(false);
      setSubmitted(false);
      if (isCreate) {
        queryClient.setQueryData(agentQueryKey(scopeSnapshot, saved.id), saved);
        publishResourceCreation(
          queryClient,
          scopeSnapshot,
          'agents',
          agentsQueryKey(scopeSnapshot),
          saved,
        );
        const href = context.hrefFor('/agents');
        saveNotice.success(t('list.created'), href);
        router.replace(href);
        return;
      }
      queryClient.setQueryData(agentQueryKey(scopeSnapshot, saved.id), saved);
      queryClient.setQueryData<Agent[]>(agentsQueryKey(scopeSnapshot), (current) =>
        current === undefined
          ? current
          : current.map((item) => (item.id === saved.id ? saved : item)),
      );
      saveNotice.success(t('editor.saved'));
    },
    onError: (error) => {
      saveNotice.failure(error);
      if (error.kind === 'validation') {
        if (error.fields.name) {
          setActiveTab('general');
          setFocusRequest({ id: 'agent-name' });
        } else if (error.fields.system_prompt) {
          setActiveTab('instructions');
          setPromptEditorVersion((version) => version + 1);
          setFocusRequest({ id: 'agent-prompt' });
        } else if (error.fields.permissions) {
          setActiveTab('permissions');
          setFocusRequest({ id: 'agent-permissions' });
        }
      }
    },
  });

  const deleteMutation = useMutation<
    { scope: NonNullable<typeof scope>; agentId: string },
    ApiError,
    void
  >({
    mutationFn: async () => {
      const scopeSnapshot = scope;
      if (scopeSnapshot === null || agent === undefined) {
        throw new ApiError('server');
      }
      await deleteAgent({ projectId: scopeSnapshot.projectId, agentId: agent.id });
      return { scope: scopeSnapshot, agentId: agent.id };
    },
    onSuccess: ({ scope: scopeSnapshot, agentId }) => {
      queryClient.removeQueries({ queryKey: agentQueryKey(scopeSnapshot, agentId) });
      void queryClient.invalidateQueries({ queryKey: agentsQueryKey(scopeSnapshot) });
      setDeleteOpen(false);
      deleteRequestedRef.current = false;
      router.push(context.hrefFor('/agents'));
    },
    onError: () => {
      setDeleteOpen(false);
      deleteRequestedRef.current = false;
    },
  });

  const busy = saveMutation.isPending || deleteMutation.isPending;
  const draftGuard = useDraftGuard({ dirty, message: t('editor.leaveWarning'), pending: busy });

  const handleSubmit = () => {
    if (busy) {
      return;
    }
    saveNotice.clear?.();
    setNoChangesNotice(false);
    setSubmitted(true);
    const currentIssues = agentFormIssues(state);
    if (currentIssues.length > 0) {
      saveNotice.invalid(t('editor.errors.summary'));
      const firstIssue = currentIssues[0];
      if (firstIssue !== undefined) {
        setActiveTab(issueTab(firstIssue));
        if (firstIssue === 'promptRequired') {
          setPromptEditorVersion((version) => version + 1);
        }
        const target = {
          nameRequired: 'agent-name',
          promptRequired: 'agent-prompt',
          permissionsInvalid: 'agent-permissions',
          configInvalid: 'agent-validation-summary',
          configForbiddenKey: 'agent-validation-summary',
        }[firstIssue];
        setFocusRequest({ id: target });
      }
      return;
    }
    const body = isCreate ? agentCreatePayload(state) : agentUpdatePayload(agent as Agent, state);
    if (body === null) {
      setNoChangesNotice(true);
      return;
    }
    saveMutation.mutate(body);
  };

  const confirmDelete = () => {
    if (busy || deleteRequestedRef.current) {
      return;
    }
    deleteRequestedRef.current = true;
    deleteMutation.mutate();
  };

  const legacyModel =
    agent !== undefined &&
    typeof agent.model === 'string' &&
    !llmModelOptions(models).some((model) => model.id === agent.model)
      ? agent.model
      : null;

  const modelOptions = modelSelectOptions({
    entries: models,
    legacyModel,
    labels: {
      defaultLabel: t('editor.modelDefault'),
      outOfCatalogLabel: (model) => t('editor.modelOutOfCatalog', { model }),
      deprecatedSuffix: t('editor.modelDeprecated'),
    },
  });

  const selectedModel = models.find((model) => model.type === 'llm' && model.id === state.model);

  const toolOptions = toolSelectOptions({
    projectTools,
    storedEntries: initialState.toolsEnabled,
  });

  const permissionsInvalid = submitted && !parseJsonContainer(state.permissionsText).ok;
  const serverFields = saveMutation.error?.kind === 'validation' ? saveMutation.error.fields : {};
  const configIssue = !submitted
    ? undefined
    : issues.includes('configInvalid')
      ? 'configInvalid'
      : issues.includes('configForbiddenKey')
        ? 'configForbiddenKey'
        : undefined;

  const patch = (changes: Partial<AgentFormState>) => {
    setState((current) => ({ ...current, ...changes }));
  };

  return (
    <div
      data-resource-editor=""
      className="flex flex-col gap-8 [&_input]:scroll-my-44 [&_select]:scroll-my-44 [&_textarea]:scroll-my-44"
    >
      <header className="flex flex-col gap-2">
        <BackLink />
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {isCreate ? t('editor.createTitle') : t('editor.editTitle')}
        </h1>
        {!isCreate && agent !== undefined && (
          <p className="font-mono text-sm break-all text-ink-muted">{agent.id}</p>
        )}
      </header>

      <FeatureTabs
        label={t('editor.tabsLabel')}
        active={activeTab}
        onSelect={setActiveTab}
        tabs={[
          {
            id: 'general',
            label: t('editor.tabGeneral'),
            content: (
              <fieldset disabled={busy} className="contents">
                <Field
                  id="agent-name"
                  label={t('editor.name')}
                  error={
                    serverFields.name ? t('editor.errors.serverName') : errorMessage('nameRequired')
                  }
                >
                  {(control) => (
                    <Input
                      {...control}
                      value={state.name}
                      maxLength={255}
                      onChange={(event) => patch({ name: event.target.value })}
                    />
                  )}
                </Field>
                <Field id="agent-mode" label={t('editor.mode')}>
                  {(control) => (
                    <Select
                      {...control}
                      value={state.mode}
                      onChange={(event) =>
                        patch({ mode: event.target.value === 'subagent' ? 'subagent' : 'primary' })
                      }
                    >
                      <option value="primary">{t('modes.primary')}</option>
                      <option value="subagent">{t('modes.subagent')}</option>
                    </Select>
                  )}
                </Field>
                <ModelSelect
                  id="agent-model"
                  label={t('editor.model')}
                  hint={modelCatalogUnavailable ? t('editor.modelUnavailable') : undefined}
                  value={state.model}
                  options={modelOptions}
                  searchPlaceholder={t('editor.modelSearch')}
                  emptyLabel={t('editor.modelEmpty')}
                  onChange={(model) => patch({ model })}
                />
                {selectedModel !== undefined && selectedModel.cost_estimate !== undefined && (
                  <ModelCostCard key={selectedModel.id} estimate={selectedModel.cost_estimate} />
                )}
                <Field id="agent-description" label={t('editor.description')}>
                  {(control) => (
                    <Textarea
                      {...control}
                      rows={3}
                      value={state.description}
                      onChange={(event) => patch({ description: event.target.value })}
                    />
                  )}
                </Field>
              </fieldset>
            ),
          },
          {
            id: 'instructions',
            label: t('editor.tabInstructions'),
            content: (
              <fieldset disabled={busy} className="contents">
                <MarkdownEditor
                  key={promptEditorVersion}
                  id="agent-prompt"
                  label={t('editor.prompt')}
                  value={state.systemPrompt}
                  onChange={(value) => patch({ systemPrompt: value })}
                  error={
                    serverFields.system_prompt
                      ? t('editor.errors.serverPrompt')
                      : errorMessage('promptRequired')
                  }
                />
              </fieldset>
            ),
          },
          {
            id: 'tools',
            label: t('editor.tabTools'),
            content: (
              <fieldset disabled={busy} className="contents">
                <div className="flex flex-col gap-4">
                  <MultiSelect
                    id="agent-tools"
                    label={t('editor.toolsTitle')}
                    emptySelectionLabel={t('editor.toolEmpty')}
                    options={toolOptions}
                    selected={selectedToolNames(state.toolsEnabled)}
                    onChange={(names) =>
                      patch({
                        toolsEnabled: reconcileToolEntries(initialState.toolsEnabled, names),
                      })
                    }
                  />
                  <p className="text-sm leading-relaxed text-ink-muted">{t('editor.toolsHint')}</p>
                </div>
                <AgentToolList
                  idPrefix="agent-external-tools"
                  title={t('editor.externalToolsTitle')}
                  hint={t('editor.externalToolsHint')}
                  emptyText={t('editor.toolEmpty')}
                  suggestionsLabel={t('editor.suggestionsLabel')}
                  entries={state.externalToolsEnabled}
                  suggestions={clientToolNames(projectTools)}
                  onChange={(entries) => patch({ externalToolsEnabled: entries })}
                />
              </fieldset>
            ),
          },
          {
            id: 'permissions',
            label: t('editor.tabPermissions'),
            content: (
              <fieldset disabled={busy} className="contents">
                <fieldset className="flex flex-col gap-3">
                  <legend className="text-sm font-medium text-ink">
                    {t('editor.permissions')}
                  </legend>
                  <AgentSwitch
                    id="agent-write-knowledge"
                    label={t('editor.canWriteKnowledge')}
                    checked={state.canWriteKnowledge}
                    onCheckedChange={(canWriteKnowledge) => patch({ canWriteKnowledge })}
                  />
                  <AgentSwitch
                    id="agent-write-skills"
                    label={t('editor.canWriteSkills')}
                    checked={state.canWriteSkills}
                    onCheckedChange={(canWriteSkills) => patch({ canWriteSkills })}
                  />
                </fieldset>
                <JsonField
                  id="agent-permissions"
                  label={t('editor.permissions')}
                  hint={t('editor.permissionsHint')}
                  error={
                    serverFields.permissions
                      ? t('editor.errors.serverPermissions')
                      : permissionsInvalid
                        ? issueMessage('permissionsInvalid')
                        : undefined
                  }
                  value={state.permissionsText}
                  onChange={(value) => patch({ permissionsText: value })}
                />
              </fieldset>
            ),
          },
        ]}
      />

      <EditorActionBar
        busy={busy}
        feedback={
          (saveMutation.isPending ||
            deleteMutation.isError ||
            (submitted && issues.length > 0) ||
            noChangesNotice) && (
            <>
              {deleteMutation.isError && deleteMutation.error !== null && (
                <DismissibleError
                  error={deleteMutation.error}
                  dismissLabel={t('list.deleteErrorDismiss')}
                  onDismiss={() => deleteMutation.reset()}
                />
              )}

              {submitted && issues.length > 0 && (
                <div id="agent-validation-summary" tabIndex={-1} className="flex flex-col gap-1">
                  <p className="text-sm font-medium text-danger">{t('editor.errors.summary')}</p>
                  {configIssue !== undefined && (
                    <p className="text-sm font-medium text-danger">{issueMessage(configIssue)}</p>
                  )}
                </div>
              )}

              {noChangesNotice && (
                <p role="status" className="text-sm text-ink-muted">
                  {t('editor.noChanges')}
                </p>
              )}
              {saveMutation.isPending && (
                <p role="status" className="text-sm text-ink-muted">
                  {t('editor.saving')}
                </p>
              )}
            </>
          )
        }
      >
        <Button data-editor-save="" onClick={handleSubmit} disabled={busy}>
          {isCreate ? t('editor.saveCreate') : t('editor.saveEdit')}
        </Button>
        <Button variant="secondary" onClick={leaveEditor} disabled={busy}>
          {t(!isCreate && !dirty ? 'editor.returnToList' : 'cancel')}
        </Button>
        {!isCreate && (
          <Button
            variant="ghost"
            className="text-danger"
            disabled={busy}
            onClick={() => {
              deleteRequestedRef.current = false;
              setDeleteOpen(true);
            }}
          >
            {t('editor.delete')}
          </Button>
        )}
      </EditorActionBar>

      <ConfirmDialog
        open={deleteOpen}
        title={t('editor.deleteTitle')}
        description={agent === undefined ? undefined : t('editor.deleteBody', { name: agent.name })}
        confirmLabel={t('editor.deleteConfirm')}
        cancelLabel={t('cancel')}
        onConfirm={confirmDelete}
        onCancel={() => {
          if (!deleteMutation.isPending) {
            setDeleteOpen(false);
          }
        }}
      />
    </div>
  );
}
