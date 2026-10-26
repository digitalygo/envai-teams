'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useRef, useState } from 'react';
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
import type { Agent, ModelCatalog, ModelCatalogEntry, ProjectTool } from '@/lib/agents/schemas';
import { ApiError } from '@/lib/api/errors';
import { JsonField } from '@/components/agents/json-field';
import { AgentToolList } from '@/components/agents/agent-tool-list';
import { FeatureTabs } from '@/components/agents/feature-tabs';
import { ResourceErrorState, ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { useProjectContext, useDraftGuard } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

type AgentEditorTab = 'general' | 'instructions' | 'tools' | 'permissions' | 'config';

const nativeServerToolNames = ['cron'];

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
      return 'config';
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
      clientToolNames={(toolsQuery.data ?? []).map((tool) => tool.name)}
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
  clientToolNames: readonly string[];
};

function AgentEditorForm({
  mode,
  agent,
  models,
  modelCatalogUnavailable,
  clientToolNames,
}: AgentEditorFormProps) {
  const t = useTranslations('agents');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const scope = context.scope;
  const [initialState, setInitialState] = useState<AgentFormState>(() =>
    agent === undefined ? emptyAgentFormState() : agentFormStateFromAgent(agent),
  );
  const [state, setState] = useState<AgentFormState>(initialState);
  const [activeTab, setActiveTab] = useState<AgentEditorTab>('general');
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
      if (isCreate) {
        void queryClient.invalidateQueries({ queryKey: agentsQueryKey(scopeSnapshot) });
        router.push(context.hrefFor('/agents', { agent: saved.id }));
        return;
      }
      queryClient.setQueryData(agentQueryKey(scopeSnapshot, saved.id), saved);
      queryClient.setQueryData<Agent[]>(agentsQueryKey(scopeSnapshot), (current) =>
        current === undefined
          ? current
          : current.map((item) => (item.id === saved.id ? saved : item)),
      );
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
    setNoChangesNotice(false);
    setSubmitted(true);
    const currentIssues = agentFormIssues(state);
    if (currentIssues.length > 0) {
      const firstIssue = currentIssues[0];
      if (firstIssue !== undefined) {
        setActiveTab(issueTab(firstIssue));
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

  const modelOutOfCatalog =
    !isCreate &&
    agent !== undefined &&
    agent.model !== null &&
    state.model === agent.model &&
    !models.some((model) => model.id === state.model);

  const permissionsInvalid = submitted && !parseJsonContainer(state.permissionsText).ok;
  const parsedConfig = parseJsonContainer(state.configText);
  const configInvalid = submitted && !parsedConfig.ok;
  const configForbidden = submitted && parsedConfig.ok && issues.includes('configForbiddenKey');

  const patch = (changes: Partial<AgentFormState>) => {
    setState((current) => ({ ...current, ...changes }));
  };

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-2">
        <BackLink />
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {isCreate ? t('editor.createTitle') : t('editor.editTitle')}
        </h1>
        {!isCreate && agent !== undefined && (
          <p className="font-mono text-sm break-all text-ink-muted">{agent.id}</p>
        )}
      </header>

      {saveMutation.isError && saveMutation.error !== null && (
        <DismissibleError
          error={saveMutation.error}
          dismissLabel={t('list.deleteErrorDismiss')}
          onDismiss={() => saveMutation.reset()}
        />
      )}

      {deleteMutation.isError && deleteMutation.error !== null && (
        <DismissibleError
          error={deleteMutation.error}
          dismissLabel={t('list.deleteErrorDismiss')}
          onDismiss={() => deleteMutation.reset()}
        />
      )}

      {submitted && issues.length > 0 && (
        <p role="alert" className="text-sm font-medium text-danger">
          {t('editor.errors.summary')}
        </p>
      )}

      {noChangesNotice && (
        <p role="status" className="text-sm text-ink-muted">
          {t('editor.noChanges')}
        </p>
      )}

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
                  hint={t('editor.nameHint')}
                  error={errorMessage('nameRequired')}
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
                <Field
                  id="agent-description"
                  label={t('editor.description')}
                  hint={t('editor.descriptionHint')}
                >
                  {(control) => (
                    <Textarea
                      {...control}
                      rows={3}
                      value={state.description}
                      onChange={(event) => patch({ description: event.target.value })}
                    />
                  )}
                </Field>
                <Field id="agent-mode" label={t('editor.mode')} hint={t('editor.modeHint')}>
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
                <Field
                  id="agent-model"
                  label={t('editor.model')}
                  hint={modelCatalogUnavailable ? t('editor.modelUnavailable') : undefined}
                >
                  {(control) => (
                    <Select
                      {...control}
                      value={state.model}
                      onChange={(event) => patch({ model: event.target.value })}
                    >
                      <option value="">{t('editor.modelDefault')}</option>
                      {modelOutOfCatalog &&
                        agent !== undefined &&
                        typeof agent.model === 'string' && (
                          <option value={agent.model}>
                            {t('editor.modelOutOfCatalog', { model: agent.model })}
                          </option>
                        )}
                      {models.map((model) => (
                        <option key={model.id} value={model.id}>
                          {model.display_name ?? model.id}
                          {model.deprecated === true ? ` ${t('editor.modelDeprecated')}` : ''}
                        </option>
                      ))}
                    </Select>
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
                <Field
                  id="agent-prompt"
                  label={t('editor.prompt')}
                  hint={t('editor.promptHint')}
                  error={errorMessage('promptRequired')}
                >
                  {(control) => (
                    <Textarea
                      {...control}
                      rows={14}
                      spellCheck={false}
                      className="font-mono text-base leading-relaxed sm:text-sm"
                      value={state.systemPrompt}
                      onChange={(event) => patch({ systemPrompt: event.target.value })}
                    />
                  )}
                </Field>
              </fieldset>
            ),
          },
          {
            id: 'tools',
            label: t('editor.tabTools'),
            content: (
              <fieldset disabled={busy} className="contents">
                <AgentToolList
                  idPrefix="agent-tools"
                  title={t('editor.toolsTitle')}
                  hint={t('editor.toolsHint')}
                  emptyText={t('editor.toolEmpty')}
                  suggestionsLabel={t('editor.serverToolSuggestionsLabel')}
                  entries={state.toolsEnabled}
                  suggestions={nativeServerToolNames}
                  onChange={(entries) => patch({ toolsEnabled: entries })}
                />
                <AgentToolList
                  idPrefix="agent-external-tools"
                  title={t('editor.externalToolsTitle')}
                  hint={t('editor.externalToolsHint')}
                  emptyText={t('editor.toolEmpty')}
                  suggestionsLabel={t('editor.suggestionsLabel')}
                  entries={state.externalToolsEnabled}
                  suggestions={clientToolNames}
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
                  <label
                    htmlFor="agent-write-knowledge"
                    className="flex items-center gap-3 text-sm font-medium text-ink"
                  >
                    <input
                      id="agent-write-knowledge"
                      type="checkbox"
                      className="size-4 accent-accent"
                      checked={state.canWriteKnowledge}
                      onChange={(event) => patch({ canWriteKnowledge: event.target.checked })}
                    />
                    {t('editor.canWriteKnowledge')}
                  </label>
                  <label
                    htmlFor="agent-write-skills"
                    className="flex items-center gap-3 text-sm font-medium text-ink"
                  >
                    <input
                      id="agent-write-skills"
                      type="checkbox"
                      className="size-4 accent-accent"
                      checked={state.canWriteSkills}
                      onChange={(event) => patch({ canWriteSkills: event.target.checked })}
                    />
                    {t('editor.canWriteSkills')}
                  </label>
                </fieldset>
                <JsonField
                  id="agent-permissions"
                  label={t('editor.permissions')}
                  hint={t('editor.permissionsHint')}
                  error={permissionsInvalid ? issueMessage('permissionsInvalid') : undefined}
                  value={state.permissionsText}
                  onChange={(value) => patch({ permissionsText: value })}
                />
              </fieldset>
            ),
          },
          {
            id: 'config',
            label: t('editor.tabConfig'),
            content: (
              <fieldset disabled={busy} className="contents">
                <JsonField
                  id="agent-config"
                  label={t('editor.config')}
                  hint={t('editor.configHint')}
                  error={
                    configInvalid
                      ? issueMessage('configInvalid')
                      : configForbidden
                        ? issueMessage('configForbiddenKey')
                        : undefined
                  }
                  value={state.configText}
                  onChange={(value) => patch({ configText: value })}
                />
              </fieldset>
            ),
          },
        ]}
      />

      <div
        aria-busy={saveMutation.isPending || deleteMutation.isPending}
        className="flex flex-wrap items-center gap-3 border-t border-border pt-6"
      >
        <Button onClick={handleSubmit} disabled={busy}>
          {isCreate ? t('editor.saveCreate') : t('editor.saveEdit')}
        </Button>
        <Button variant="secondary" onClick={leaveEditor} disabled={busy}>
          {t('cancel')}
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
      </div>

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
