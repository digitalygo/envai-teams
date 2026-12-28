'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ResourceErrorState, ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { TeamDiagram } from '@/components/teams/team-diagram';
import {
  TeamMembersEditor,
  type TeamMemberOption,
  type TeamMemberRow,
} from '@/components/teams/team-members-editor';
import { publishResourceCreation, useClearResourceFeedback } from '@/components/resource-feedback';
import { EditorActionBar } from '@/components/editor-action-bar';
import { focusInvalidSaveField, useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';
import { ApiError } from '@/lib/api/errors';
import type { Agent } from '@/lib/agents/schemas';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import {
  createTeam,
  deleteTeam,
  getTeam,
  teamQueryKey,
  teamsQueryKey,
  updateTeam,
} from '@/lib/teams/service';
import type { Team } from '@/lib/teams/schemas';
import {
  availableMemberIds,
  emptyTeamFormState,
  isTeamFormDirty,
  moveMember,
  removeMember,
  teamFormIssues,
  teamFormStateFromTeam,
  teamCreatePayload,
  teamUpdatePayload,
  type TeamFormIssue,
  type TeamFormState,
} from '@/lib/teams/team-form-state';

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

export type TeamEditorPageProps = {
  mode: 'create' | 'edit';
  teamId?: string;
  agents: readonly Agent[];
};

export function TeamEditorPage({ mode, teamId, agents }: TeamEditorPageProps) {
  const t = useTranslations('teams');
  const context = useProjectContext();
  const scope = context.scope;

  const detailQuery = useQuery<Team, ApiError>({
    queryKey:
      scope !== null && teamId !== undefined
        ? teamQueryKey(scope, teamId)
        : ['teams', 'editor-idle'],
    queryFn: ({ signal }) =>
      getTeam({ projectId: scope?.projectId ?? '', teamId: teamId ?? '', signal }),
    enabled: mode === 'edit' && scope !== null && teamId !== undefined,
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

  const team = mode === 'edit' ? detailQuery.data : undefined;

  return (
    <TeamEditorForm
      key={[context.scopeKey ?? 'none', mode, teamId ?? 'create'].join(':')}
      mode={mode}
      team={team}
      agents={agents}
    />
  );
}

function BackLink() {
  const t = useTranslations('teams');
  const context = useProjectContext();
  return (
    <Link
      href={context.hrefFor('/team')}
      onClick={guardNavigationClick}
      className="w-fit rounded text-sm font-medium text-ink-muted transition-colors duration-150 hover:text-ink focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
    >
      {t('editor.backToList')}
    </Link>
  );
}

type TeamEditorFormProps = {
  mode: 'create' | 'edit';
  team: Team | undefined;
  agents: readonly Agent[];
};

function TeamEditorForm({ mode, team, agents }: TeamEditorFormProps) {
  const t = useTranslations('teams');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const scope = context.scope;
  useClearResourceFeedback(queryClient, scope, 'teams');
  const saveNotice = useSaveOutcome();
  const [initialState, setInitialState] = useState<TeamFormState>(() =>
    team === undefined ? emptyTeamFormState() : teamFormStateFromTeam(team),
  );
  const [state, setState] = useState<TeamFormState>(initialState);
  const [submitted, setSubmitted] = useState(false);
  const [noChangesNotice, setNoChangesNotice] = useState(false);
  const [focusRequest, setFocusRequest] = useState<{ id: string } | null>(null);

  useLayoutEffect(() => {
    if (focusRequest !== null) {
      focusInvalidSaveField(focusRequest.id);
    }
  }, [focusRequest]);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const deleteRequestedRef = useRef(false);
  const dirty = isTeamFormDirty(state, initialState);
  const issues = teamFormIssues(state);
  const isCreate = mode === 'create' || team === undefined;

  const patch = (changes: Partial<TeamFormState>) => {
    setState((current) => ({ ...current, ...changes }));
  };

  const errorMessage = (issue: TeamFormIssue): string | undefined => {
    if (!submitted || !issues.includes(issue)) {
      return undefined;
    }
    return issueMessage(issue);
  };

  const liveErrorMessage = (issue: TeamFormIssue): string | undefined =>
    issues.includes(issue) ? issueMessage(issue) : undefined;

  function issueMessage(issue: TeamFormIssue): string {
    switch (issue) {
      case 'nameRequired':
        return t('editor.errors.nameRequired');
      case 'orchestratorRequired':
        return t('editor.errors.orchestratorRequired');
      case 'orchestratorMemberConflict':
        return t('editor.errors.orchestratorMemberConflict');
      case 'duplicateMembers':
        return t('editor.errors.duplicateMembers');
    }
  }

  const leaveEditor = () => {
    if (!draftGuard.confirmLeave()) {
      return;
    }
    router.push(context.hrefFor('/team'));
  };

  const saveMutation = useMutation<
    { saved: Team; scope: NonNullable<typeof scope> },
    ApiError,
    Record<string, unknown>
  >({
    mutationFn: async (body) => {
      const scopeSnapshot = scope;
      if (scopeSnapshot === null) {
        throw new ApiError('server');
      }
      const saved =
        isCreate || team === undefined
          ? await createTeam({ projectId: scopeSnapshot.projectId, body })
          : await updateTeam({
              projectId: scopeSnapshot.projectId,
              teamId: team.id,
              body,
            });
      return { saved, scope: scopeSnapshot };
    },
    onSuccess: ({ saved, scope: scopeSnapshot }) => {
      const savedState = teamFormStateFromTeam(saved);
      setInitialState(savedState);
      setState(savedState);
      setNoChangesNotice(false);
      setSubmitted(false);
      if (isCreate) {
        queryClient.setQueryData(teamQueryKey(scopeSnapshot, saved.id), saved);
        publishResourceCreation(
          queryClient,
          scopeSnapshot,
          'teams',
          teamsQueryKey(scopeSnapshot),
          saved,
        );
        const href = context.hrefFor('/team');
        saveNotice.success(t('list.created'), href);
        router.replace(href);
        return;
      }
      queryClient.setQueryData(teamQueryKey(scopeSnapshot, saved.id), saved);
      queryClient.setQueryData<Team[]>(teamsQueryKey(scopeSnapshot), (current) =>
        current === undefined
          ? current
          : current.map((item) => (item.id === saved.id ? saved : item)),
      );
      saveNotice.success(t('editor.saved'));
    },
    onError: (error) => {
      saveNotice.failure(error);
      if (error.kind === 'validation') {
        if (error.fields.name) setFocusRequest({ id: 'team-name' });
        else if (error.fields.orchestrator_id) setFocusRequest({ id: 'team-orchestrator' });
        else if (Object.keys(error.fields).some((name) => name.startsWith('members'))) {
          setFocusRequest({ id: 'team-members-fields' });
        }
      }
    },
  });

  const deleteMutation = useMutation<
    { scope: NonNullable<typeof scope>; teamId: string },
    ApiError,
    void
  >({
    mutationFn: async () => {
      const scopeSnapshot = scope;
      if (scopeSnapshot === null || team === undefined) {
        throw new ApiError('server');
      }
      await deleteTeam({ projectId: scopeSnapshot.projectId, teamId: team.id });
      return { scope: scopeSnapshot, teamId: team.id };
    },
    onSuccess: ({ scope: scopeSnapshot, teamId }) => {
      queryClient.removeQueries({ queryKey: teamQueryKey(scopeSnapshot, teamId) });
      void queryClient.invalidateQueries({ queryKey: teamsQueryKey(scopeSnapshot) });
      setDeleteOpen(false);
      deleteRequestedRef.current = false;
      router.push(context.hrefFor('/team'));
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
    const [firstIssue] = teamFormIssues(state);
    if (firstIssue !== undefined) {
      saveNotice.invalid(t('editor.errors.summary'));
      const target = {
        nameRequired: 'team-name',
        orchestratorRequired: 'team-orchestrator',
        orchestratorMemberConflict: 'team-orchestrator',
        duplicateMembers: 'team-members-fields',
      }[firstIssue];
      setFocusRequest({ id: target });
      return;
    }
    const body = isCreate ? teamCreatePayload(state) : teamUpdatePayload(team as Team, state);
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

  const orchestratorOptions = useMemo(
    () => agents.filter((agent) => agent.mode === 'primary'),
    [agents],
  );
  const orchestratorOutsideList =
    !isCreate &&
    team !== undefined &&
    state.orchestratorId === team.orchestrator_id &&
    !orchestratorOptions.some((option) => option.id === state.orchestratorId);

  const serverFields = saveMutation.error?.kind === 'validation' ? saveMutation.error.fields : {};
  const membersError = Object.keys(serverFields).some((key) => key.startsWith('members'));
  const memberRows: TeamMemberRow[] = state.members.map((draft) => {
    const agent = agents.find((candidate) => candidate.id === draft.agentDefinitionId);
    return {
      agentDefinitionId: draft.agentDefinitionId,
      name: agent?.name ?? draft.agentDefinitionId,
      mode: agent?.mode ?? null,
      role: draft.role,
    };
  });

  const availableOptions: TeamMemberOption[] = availableMemberIds(
    agents,
    state.orchestratorId,
    state.members,
  ).flatMap((agentId) => {
    const agent = agents.find((candidate) => candidate.id === agentId);
    return agent === undefined ? [] : [{ id: agent.id, name: agent.name, mode: agent.mode }];
  });

  const diagramMembers = memberRows.map((member) => ({
    id: member.agentDefinitionId,
    name: member.name,
    role: member.role === '' ? null : member.role,
  }));
  const diagramOrchestrator =
    agents.find((agent) => agent.id === state.orchestratorId)?.name ??
    (state.orchestratorId === '' ? null : state.orchestratorId);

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
        {!isCreate && team !== undefined && (
          <div className="flex flex-wrap items-center gap-3">
            <p className="font-mono text-sm break-all text-ink-muted">{team.id}</p>
            <Link
              href={context.hrefFor('/team/test', { team_id: team.id })}
              onClick={guardNavigationClick}
              className="inline-flex min-h-9 items-center rounded-lg border border-border px-3 text-sm font-medium text-accent hover:bg-accent-soft focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            >
              {t('test')}
            </Link>
          </div>
        )}
      </header>

      <fieldset disabled={busy} className="contents">
        <div className="flex flex-col gap-6">
          <Field
            id="team-name"
            label={t('editor.name')}
            hint={t('editor.nameHint')}
            error={serverFields.name ? t('editor.errors.serverName') : errorMessage('nameRequired')}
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
            id="team-description"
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
          <Field
            id="team-orchestrator"
            label={t('editor.orchestrator')}
            hint={
              orchestratorOptions.length === 0 && !orchestratorOutsideList
                ? t('editor.orchestratorNoPrimary')
                : t('editor.orchestratorHint')
            }
            error={
              serverFields.orchestrator_id
                ? t('editor.errors.serverOrchestrator')
                : (errorMessage('orchestratorRequired') ??
                  liveErrorMessage('orchestratorMemberConflict'))
            }
          >
            {(control) => (
              <Select
                {...control}
                value={state.orchestratorId}
                onChange={(event) => patch({ orchestratorId: event.target.value })}
              >
                <option value="">{t('editor.orchestratorPlaceholder')}</option>
                {orchestratorOutsideList && team !== undefined && (
                  <option value={team.orchestrator_id}>{t('editor.orchestratorUnknown')}</option>
                )}
                {orchestratorOptions.map((agent) => (
                  <option key={agent.id} value={agent.id}>
                    {agent.name}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </div>

        <div className="grid gap-6 lg:grid-cols-2">
          {diagramOrchestrator !== null && (
            <TeamDiagram orchestratorName={diagramOrchestrator} members={diagramMembers} />
          )}
          <section
            id="team-members-fields"
            tabIndex={-1}
            aria-label={t('editor.membersTitle')}
            className="flex flex-col gap-4"
          >
            <div className="flex flex-col gap-1">
              <h2 className="text-base font-semibold">{t('editor.membersTitle')}</h2>
              <p className="text-sm leading-relaxed text-ink-muted">{t('editor.membersHint')}</p>
              {(membersError || liveErrorMessage('duplicateMembers') !== undefined) && (
                <p role="alert" className="text-sm font-medium text-danger">
                  {membersError
                    ? t('editor.errors.serverMembers')
                    : issueMessage('duplicateMembers')}
                </p>
              )}
            </div>
            <TeamMembersEditor
              members={memberRows}
              available={availableOptions}
              noneAvailableText={t('editor.memberNoneAvailable')}
              emptyText={t('editor.membersEmpty')}
              onAdd={(agentId) =>
                patch({
                  members: [...state.members, { agentDefinitionId: agentId, role: '' }],
                })
              }
              onRoleChange={(index, role) =>
                patch({
                  members: state.members.map((member, position) =>
                    position === index ? { ...member, role } : member,
                  ),
                })
              }
              onRemove={(index) => patch({ members: removeMember(state.members, index) })}
              onMove={(index, direction) =>
                patch({ members: moveMember(state.members, index, direction) })
              }
            />
          </section>
        </div>
      </fieldset>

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
                <p className="text-sm font-medium text-danger">{t('editor.errors.summary')}</p>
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
        description={team === undefined ? undefined : t('editor.deleteBody', { name: team.name })}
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
