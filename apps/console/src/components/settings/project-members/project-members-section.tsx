'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useSaveOutcome } from '@/components/save-outcome';
import { useTranslations } from 'next-intl';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { AssignUserCombobox } from '@/components/settings/project-members/assign-user-combobox';
import { ProjectMembersTable } from '@/components/settings/project-members/project-members-table';
import { RemoveMemberDialog } from '@/components/settings/project-members/remove-member-dialog';
import { Button } from '@/components/ui/button';
import { ApiError } from '@/lib/api/errors';
import {
  isImplicitAdminRow,
  isRemovableRow,
  type AssignCandidate,
  type ProjectAccessRow,
} from '@/lib/project-members/access';
import {
  assignProjectMember,
  loadProjectAccessSnapshot,
  projectMembersQueryKey,
  projectMembersQueryPrefix,
  removeProjectMember,
  type ProjectAccessSnapshot,
  type ProjectAssignment,
  type ProjectMembersScope,
} from '@/lib/project-members/service';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';

export type ProjectMembersSectionProps = {
  companyId: string;
  projectId: string;
  userId: string;
};

const tablePageSize = 10;

type AssignVariables = ProjectMembersScope & { targetUserId: string };
type RemoveVariables = ProjectMembersScope & { targetUserId: string };
type LiveIdentity = ProjectMembersScope & { mounted: boolean };

function isRightsLoss(error: ApiError): boolean {
  return (
    error.kind === 'unauthenticated' || error.kind === 'forbidden' || error.kind === 'notFound'
  );
}

export function ProjectMembersSection({
  companyId,
  projectId,
  userId,
}: ProjectMembersSectionProps) {
  const saveNotice = useSaveOutcome();
  const t = useTranslations('projectMembers');
  const queryClient = useQueryClient();
  const { reload } = useProjectContext();
  const scope: ProjectMembersScope = { companyId, projectId, userId };
  const [page, setPage] = useState(1);
  const [assignEpoch, setAssignEpoch] = useState(0);
  const [removeTarget, setRemoveTarget] = useState<ProjectAccessRow | null>(null);
  const [pendingAction, setPendingAction] = useState<{
    targetUserId: string;
    kind: 'assign' | 'remove';
  } | null>(null);
  const [announcement, setAnnouncement] = useState('');
  const writePendingRef = useRef(false);
  const liveIdentity = useRef<LiveIdentity>({ companyId, projectId, userId, mounted: true });

  useLayoutEffect(() => {
    liveIdentity.current = { companyId, projectId, userId, mounted: true };
    return () => {
      liveIdentity.current = { companyId, projectId, userId, mounted: false };
    };
  }, [companyId, projectId, userId]);

  const snapshotQuery = useQuery<ProjectAccessSnapshot, ApiError>({
    queryKey: projectMembersQueryKey(scope),
    queryFn: ({ signal }) => loadProjectAccessSnapshot({ ...scope, signal }),
    retry: false,
  });

  const isLive = (target: ProjectMembersScope): boolean => {
    const current = liveIdentity.current;
    return (
      current.mounted &&
      current.companyId === target.companyId &&
      current.projectId === target.projectId &&
      current.userId === target.userId
    );
  };

  const invalidateAccessData = () => {
    void queryClient.invalidateQueries({ queryKey: projectMembersQueryPrefix(scope) });
  };

  const rightsReloadArmedRef = useRef(true);
  useEffect(() => {
    if (!snapshotQuery.isError) {
      rightsReloadArmedRef.current = true;
      return;
    }
    const error = snapshotQuery.error;
    if (error === null || !rightsReloadArmedRef.current || !isRightsLoss(error)) {
      return;
    }
    rightsReloadArmedRef.current = false;
    reload();
  }, [snapshotQuery.isError, snapshotQuery.error, reload]);

  const assignMutation = useMutation<ProjectAssignment, ApiError, AssignVariables>({
    mutationKey: projectMembersQueryPrefix(scope),
    mutationFn: (variables: AssignVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return assignProjectMember(variables);
    },
    retry: false,
    onSuccess: (assignment, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setAssignEpoch((current) => current + 1);
      saveNotice.success(t('assign.assigned', { email: assignment.email ?? t('emailUnknown') }));
      invalidateAccessData();
    },
    onError: (error, variables) => {
      if (!isLive(variables)) {
        return;
      }
      saveNotice.failure(error);
      invalidateAccessData();
      if (isRightsLoss(error)) {
        reload();
      }
    },
    onSettled: () => {
      writePendingRef.current = false;
      if (isLive(scope)) {
        setPendingAction(null);
      }
    },
  });

  const removeMutation = useMutation<void, ApiError, RemoveVariables>({
    mutationKey: projectMembersQueryPrefix(scope),
    mutationFn: (variables: RemoveVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return removeProjectMember(variables);
    },
    retry: false,
    onSuccess: (_result, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setRemoveTarget(null);
      setAnnouncement(t('remove.removed'));
      invalidateAccessData();
    },
    onError: (error, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setRemoveTarget(null);
      invalidateAccessData();
      if (isRightsLoss(error)) {
        reload();
      }
    },
    onSettled: () => {
      writePendingRef.current = false;
      if (isLive(scope)) {
        setPendingAction(null);
      }
    },
  });

  const writesBusy = assignMutation.isPending || removeMutation.isPending;
  useDraftGuard({ dirty: false, pending: writesBusy, message: t('leaveWarning') });

  function handleAssign(candidate: AssignCandidate) {
    if (writePendingRef.current || writesBusy) {
      return;
    }
    const snapshot = snapshotQuery.data;
    if (snapshot === undefined || snapshotQuery.isError) {
      return;
    }
    const currentCandidate = snapshot.candidates.find((item) => item.userId === candidate.userId);
    if (currentCandidate === undefined) {
      return;
    }
    writePendingRef.current = true;
    setPendingAction({ targetUserId: currentCandidate.userId, kind: 'assign' });
    assignMutation.reset();
    removeMutation.reset();
    setAnnouncement('');
    assignMutation.mutate({ ...scope, targetUserId: currentCandidate.userId });
  }

  function handleRemove(row: ProjectAccessRow) {
    if (writesBusy) {
      return;
    }
    assignMutation.reset();
    removeMutation.reset();
    setAnnouncement('');
    setRemoveTarget(row);
  }

  function confirmRemove() {
    if (removeTarget === null || writePendingRef.current || writesBusy) {
      return;
    }
    const snapshot = snapshotQuery.data;
    const resolved =
      snapshot === undefined || snapshotQuery.isError
        ? undefined
        : snapshot.rows.find((row) => row.userId === removeTarget.userId);
    if (resolved === undefined || !isRemovableRow(resolved) || isImplicitAdminRow(resolved)) {
      setRemoveTarget(null);
      setAnnouncement(t('remove.accessChanged'));
      return;
    }
    writePendingRef.current = true;
    setPendingAction({ targetUserId: resolved.userId, kind: 'remove' });
    assignMutation.reset();
    removeMutation.reset();
    setAnnouncement('');
    removeMutation.mutate({ ...scope, targetUserId: resolved.userId });
  }

  function closeRemoveDialog() {
    if (!removeMutation.isPending) {
      setRemoveTarget(null);
    }
  }

  function retryList() {
    assignMutation.reset();
    removeMutation.reset();
    setRemoveTarget(null);
    void snapshotQuery.refetch();
  }

  const snapshot = snapshotQuery.data;
  const rows = snapshot?.rows ?? [];
  const pageCount = Math.max(1, Math.ceil(rows.length / tablePageSize));
  const activePage = Math.min(page, pageCount);

  const pagedRows = rows.slice((activePage - 1) * tablePageSize, activePage * tablePageSize);
  const removalError = removeMutation.error;
  const snapshotError = snapshotQuery.isError ? snapshotQuery.error : null;
  const dialogTarget = snapshotError !== null ? null : removeTarget;
  const comboboxStatus =
    snapshotError !== null
      ? 'error'
      : snapshotQuery.isPending || snapshot === undefined
        ? 'loading'
        : 'ready';

  return (
    <section aria-labelledby="project-members-title" className="flex flex-col gap-5">
      <header className="flex flex-col gap-1">
        <h2 id="project-members-title" className="text-xl font-semibold tracking-tight">
          {t('title')}
        </h2>
        <p className="text-sm leading-relaxed text-ink-muted">{t('description')}</p>
      </header>

      <p
        role="status"
        aria-live="polite"
        className={announcement === '' ? 'sr-only' : 'text-sm font-medium text-success'}
      >
        {announcement}
      </p>

      {removalError !== null && <ResourceErrorState error={removalError} onRetry={retryList} />}

      {snapshotQuery.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : snapshotError !== null ? (
        <ResourceErrorState error={snapshotError} onRetry={retryList} />
      ) : rows.length === 0 ? (
        <ResourceState
          variant="empty"
          title={t('emptyTitle')}
          description={t('emptyDescription')}
        />
      ) : (
        <>
          <ProjectMembersTable
            rows={pagedRows}
            busy={writesBusy}
            pendingUserId={pendingAction?.targetUserId ?? null}
            onRemove={handleRemove}
          />
          {pageCount > 1 && (
            <nav
              aria-label={t('pagination.label')}
              className="flex flex-wrap items-center justify-between gap-3"
            >
              <p className="text-sm text-ink-muted">
                {t('pagination.page', {
                  current: activePage,
                  total: pageCount,
                })}
              </p>
              <div className="flex flex-wrap gap-3">
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={activePage <= 1 || writesBusy}
                  onClick={() => setPage(Math.max(1, activePage - 1))}
                >
                  {t('pagination.previous')}
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={activePage >= pageCount || writesBusy}
                  onClick={() => setPage(Math.min(pageCount, activePage + 1))}
                >
                  {t('pagination.next')}
                </Button>
              </div>
            </nav>
          )}
        </>
      )}

      <div className="flex flex-col gap-3 rounded-xl border border-border bg-surface p-4">
        <h3 className="text-base font-semibold tracking-tight">{t('assign.title')}</h3>
        <p className="text-sm leading-relaxed text-ink-muted">{t('assign.description')}</p>
        <AssignUserCombobox
          key={assignEpoch}
          candidates={snapshotError !== null ? [] : (snapshot?.candidates ?? [])}
          status={comboboxStatus}
          busy={writesBusy}
          onAssign={handleAssign}
        />
      </div>

      <RemoveMemberDialog
        target={dialogTarget}
        companyId={companyId}
        projectId={projectId}
        pending={removeMutation.isPending}
        onCancel={closeRemoveDialog}
        onConfirm={confirmRemove}
      />
    </section>
  );
}
