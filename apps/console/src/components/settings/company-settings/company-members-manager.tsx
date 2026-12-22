'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useLayoutEffect, useRef, useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { CompanyMembersList } from '@/components/settings/company-settings/company-members-list';
import { useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { ApiError } from '@/lib/api/errors';
import { fetchPageClamped } from '@/lib/api/pagination';
import {
  companyMemberPageSize,
  companyMembersQueryKey,
  companyMembersQueryPrefix,
  listCompanyMembers,
  removeCompanyMember,
  updateCompanyMemberRole,
  type CompanyMemberScope,
} from '@/lib/company-members/service';
import type {
  CompanyMember,
  CompanyMemberPage,
  CompanyMemberRole,
} from '@/lib/company-members/schemas';
import { companyInvitationsQueryPrefix } from '@/lib/company-invitations/service';
import { useDraftGuard } from '@/lib/tenancy/project-context';
import { projectListQueryKey } from '@/lib/tenancy/query-keys';

export type CompanyMembersManagerProps = {
  companyId: string;
  userId: string;
  onSelfMembershipChange: () => void;
};

type RoleVariables = CompanyMemberScope & { targetUserId: string; role: CompanyMemberRole };
type RemoveVariables = CompanyMemberScope & { targetUserId: string };

type LiveIdentity = CompanyMemberScope & { mounted: boolean };

type RoleTarget = {
  member: CompanyMember;
  role: CompanyMemberRole;
};

export function CompanyMembersManager({
  companyId,
  userId,
  onSelfMembershipChange,
}: CompanyMembersManagerProps) {
  const saveNotice = useSaveOutcome();
  const t = useTranslations('settings.company.members');
  const queryClient = useQueryClient();
  const scope: CompanyMemberScope = { companyId, userId };
  const [page, setPage] = useState(1);
  const [roleTarget, setRoleTarget] = useState<RoleTarget | null>(null);
  const [removeTarget, setRemoveTarget] = useState<CompanyMember | null>(null);
  const [pendingAction, setPendingAction] = useState<{
    targetUserId: string;
    kind: 'role' | 'remove';
  } | null>(null);
  const [announcement, setAnnouncement] = useState('');
  const writePendingRef = useRef(false);
  const liveIdentity = useRef<LiveIdentity>({ companyId, userId, mounted: true });

  useLayoutEffect(() => {
    liveIdentity.current = { companyId, userId, mounted: true };
    return () => {
      liveIdentity.current = { companyId, userId, mounted: false };
    };
  }, [companyId, userId]);

  const membersQuery = useQuery<CompanyMemberPage, ApiError>({
    queryKey: companyMembersQueryKey(scope, page),
    queryFn: ({ signal }) =>
      fetchPageClamped({
        requestedPage: page,
        fetchPage: (targetPage) =>
          listCompanyMembers({
            companyId,
            page: targetPage,
            perPage: companyMemberPageSize,
            signal,
          }),
      }),
    retry: false,
  });

  const isLive = (target: CompanyMemberScope): boolean => {
    const current = liveIdentity.current;
    return (
      current.mounted && current.companyId === target.companyId && current.userId === target.userId
    );
  };

  const isSelfTarget = (targetUserId: string): boolean => targetUserId === userId;

  const invalidateMemberData = () => {
    void queryClient.invalidateQueries({ queryKey: companyMembersQueryPrefix(scope) });
    void queryClient.invalidateQueries({ queryKey: companyInvitationsQueryPrefix(scope) });
  };

  const finishMembershipChange = (targetUserId: string, removed: boolean) => {
    if (isSelfTarget(targetUserId)) {
      onSelfMembershipChange();
      return;
    }
    invalidateMemberData();
    if (removed) {
      void queryClient.invalidateQueries({ queryKey: projectListQueryKey(companyId) });
    }
  };

  const roleMutation = useMutation<CompanyMember, ApiError, RoleVariables>({
    mutationKey: companyMembersQueryPrefix(scope),
    mutationFn: (variables: RoleVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return updateCompanyMemberRole({
        companyId: variables.companyId,
        userId: variables.targetUserId,
        role: variables.role,
      });
    },
    retry: false,
    onSuccess: (_member, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setRoleTarget(null);
      saveNotice.success(t('roleUpdated'));
      finishMembershipChange(variables.targetUserId, false);
    },
    onError: (error, variables) => {
      if (!isLive(variables)) {
        return;
      }
      saveNotice.failure(
        error,
        error.kind === 'conflict' ? t('lastAdminError') : undefined,
        undefined,
        ['server', 'network', 'unavailable'].includes(error.kind) ? retryList : undefined,
      );
      setRoleTarget(null);
    },
    onSettled: () => {
      writePendingRef.current = false;
      if (isLive(scope)) {
        setPendingAction(null);
      }
    },
  });

  const removeMutation = useMutation<void, ApiError, RemoveVariables>({
    mutationKey: companyMembersQueryPrefix(scope),
    mutationFn: (variables: RemoveVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return removeCompanyMember({
        companyId: variables.companyId,
        userId: variables.targetUserId,
      });
    },
    retry: false,
    onSuccess: (_result, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setRemoveTarget(null);
      setAnnouncement(t('removed'));
      finishMembershipChange(variables.targetUserId, true);
    },
    onError: (_error, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setRemoveTarget(null);
    },
    onSettled: () => {
      writePendingRef.current = false;
      if (isLive(scope)) {
        setPendingAction(null);
      }
    },
  });

  const writesBusy = roleMutation.isPending || removeMutation.isPending;
  useDraftGuard({ dirty: false, message: t('leaveWarning'), pending: writesBusy });

  function confirmRoleChange() {
    if (roleTarget === null || writePendingRef.current || writesBusy || membersQuery.isError) {
      return;
    }
    saveNotice.clear?.();
    writePendingRef.current = true;
    setPendingAction({ targetUserId: roleTarget.member.user_id, kind: 'role' });
    roleMutation.reset();
    removeMutation.reset();
    setAnnouncement('');
    roleMutation.mutate({
      ...scope,
      targetUserId: roleTarget.member.user_id,
      role: roleTarget.role,
    });
  }

  function confirmRemove() {
    if (removeTarget === null || writePendingRef.current || writesBusy || membersQuery.isError) {
      return;
    }
    writePendingRef.current = true;
    setPendingAction({ targetUserId: removeTarget.user_id, kind: 'remove' });
    roleMutation.reset();
    removeMutation.reset();
    setAnnouncement('');
    removeMutation.mutate({ ...scope, targetUserId: removeTarget.user_id });
  }

  function closeRoleDialog() {
    if (!roleMutation.isPending) {
      setRoleTarget(null);
    }
  }

  function closeRemoveDialog() {
    if (!removeMutation.isPending) {
      setRemoveTarget(null);
    }
  }

  function retryList() {
    roleMutation.reset();
    removeMutation.reset();
    void membersQuery.refetch();
  }

  const mutationError = removeMutation.error;
  const conflictError = mutationError !== null && mutationError.kind === 'conflict';
  const listError = membersQuery.error;
  const listData = membersQuery.data;
  const pageNumber = listData?.meta.current_page ?? page;
  const pageCount = listData?.meta.last_page ?? 1;
  const roleLabels: Record<CompanyMemberRole, string> = {
    user: t('roles.user'),
    admin: t('roles.admin'),
  };

  return (
    <section aria-labelledby="company-members-title" className="flex flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-1">
          <h2 id="company-members-title" className="text-xl font-semibold tracking-tight">
            {t('title')}
          </h2>
          <p className="text-sm leading-relaxed text-ink-muted">{t('description')}</p>
        </div>
      </header>

      <p
        role="status"
        aria-live="polite"
        className={announcement === '' ? 'sr-only' : 'text-sm font-medium text-success'}
      >
        {announcement}
      </p>

      {conflictError && (
        <p role="alert" className="text-sm font-medium text-danger">
          {t('lastAdminError')}
        </p>
      )}
      {!conflictError && mutationError !== null && (
        <ResourceErrorState error={mutationError} onRetry={retryList} />
      )}

      {membersQuery.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : membersQuery.isError && listError !== null ? (
        <ResourceErrorState error={listError} onRetry={() => void membersQuery.refetch()} />
      ) : listData === undefined ? null : (
        <>
          <CompanyMembersList
            members={listData.data}
            sessionUserId={userId}
            busy={writesBusy}
            pendingUserId={pendingAction?.targetUserId ?? null}
            pendingKind={pendingAction?.kind ?? null}
            onRoleChange={(member, role) => {
              if (!writesBusy && role !== member.role) {
                setRemoveTarget(null);
                roleMutation.reset();
                setAnnouncement('');
                setRoleTarget({ member, role });
              }
            }}
            onRemove={(member) => {
              if (!writesBusy) {
                setRoleTarget(null);
                removeMutation.reset();
                setAnnouncement('');
                setRemoveTarget(member);
              }
            }}
          />
          {pageCount > 1 && (
            <nav
              aria-label={t('pagination.label')}
              className="flex flex-wrap items-center justify-between gap-3"
            >
              <p className="text-sm text-ink-muted">
                {t('pagination.page', { current: pageNumber, total: pageCount })}
              </p>
              <div className="flex flex-wrap gap-3">
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={pageNumber <= 1 || writesBusy}
                  onClick={() => setPage(Math.max(1, pageNumber - 1))}
                >
                  {t('pagination.previous')}
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  disabled={pageNumber >= pageCount || writesBusy}
                  onClick={() => setPage(Math.min(pageCount, pageNumber + 1))}
                >
                  {t('pagination.next')}
                </Button>
              </div>
            </nav>
          )}
        </>
      )}

      <Dialog
        open={roleTarget !== null}
        title={t('roleTitle')}
        description={t('roleDescription', {
          email: roleTarget?.member.email ?? roleTarget?.member.name ?? '',
          role: roleTarget === null ? '' : roleLabels[roleTarget.role],
        })}
        onClose={closeRoleDialog}
        dismissible={!roleMutation.isPending}
      >
        <div className="flex flex-col gap-4">
          {roleTarget !== null && roleTarget.member.user_id === userId && (
            <p className="text-sm leading-relaxed text-danger">{t('roleSelfWarning')}</p>
          )}
          <div className="flex flex-wrap justify-end gap-3">
            <Button variant="secondary" onClick={closeRoleDialog} disabled={roleMutation.isPending}>
              {t('cancel')}
            </Button>
            <Button disabled={roleMutation.isPending} onClick={confirmRoleChange}>
              {roleMutation.isPending ? t('rolePending') : t('roleConfirm')}
            </Button>
          </div>
        </div>
      </Dialog>

      <Dialog
        open={removeTarget !== null}
        title={t('removeTitle')}
        description={t('removeDescription', {
          email: removeTarget?.email ?? removeTarget?.name ?? '',
        })}
        onClose={closeRemoveDialog}
        dismissible={!removeMutation.isPending}
      >
        <div className="flex flex-col gap-4">
          {removeTarget !== null && removeTarget.user_id === userId && (
            <p className="text-sm leading-relaxed text-danger">{t('removeSelfWarning')}</p>
          )}
          <div className="flex flex-wrap justify-end gap-3">
            <Button
              variant="secondary"
              onClick={closeRemoveDialog}
              disabled={removeMutation.isPending}
            >
              {t('cancel')}
            </Button>
            <Button variant="danger" disabled={removeMutation.isPending} onClick={confirmRemove}>
              {removeMutation.isPending ? t('removePending') : t('removeConfirm')}
            </Button>
          </div>
        </div>
      </Dialog>
    </section>
  );
}
