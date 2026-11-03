'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { CompanyInvitationCreateDialog } from '@/components/settings/company-settings/company-invitation-create-dialog';
import { CompanyInvitationsList } from '@/components/settings/company-settings/company-invitations-list';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { ApiError } from '@/lib/api/errors';
import {
  companyInvitationCreatePayload,
  emptyCompanyInvitationFormState,
  isCompanyInvitationActionable,
  type CompanyInvitationFormState,
} from '@/lib/company-invitations/form-state';
import {
  companyInvitationPageSize,
  companyInvitationsQueryKey,
  companyInvitationsQueryPrefix,
  createCompanyInvitation,
  listCompanyInvitations,
  resendCompanyInvitation,
  revokeCompanyInvitation,
  type CompanyInvitationScope,
} from '@/lib/company-invitations/service';
import type {
  CompanyInvitation,
  CompanyInvitationCreate,
  CompanyInvitationPage,
} from '@/lib/company-invitations/schemas';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type CompanyInvitationsManagerProps = {
  companyId: string;
  userId: string;
};

type ScopedMutation = CompanyInvitationScope;
type CreateVariables = ScopedMutation & { body: CompanyInvitationCreate };
type InvitationVariables = ScopedMutation & { invitationId: string };

type LiveIdentity = CompanyInvitationScope & { mounted: boolean };

const companyInvitationClockTickMs = 1000;

export function CompanyInvitationsManager({ companyId, userId }: CompanyInvitationsManagerProps) {
  const t = useTranslations('settings.company.invitations');
  const queryClient = useQueryClient();
  const scope: CompanyInvitationScope = { companyId, userId };
  const [page, setPage] = useState(1);
  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState<CompanyInvitationFormState>(emptyCompanyInvitationFormState);
  const [revokeTarget, setRevokeTarget] = useState<CompanyInvitation | null>(null);
  const [resendingInvitationId, setResendingInvitationId] = useState<string | null>(null);
  const [announcement, setAnnouncement] = useState('');
  const [now, setNow] = useState(() => Date.now());
  const createPendingRef = useRef(false);
  const actionPendingRef = useRef(false);
  const liveIdentity = useRef<LiveIdentity>({ companyId, userId, mounted: true });

  useLayoutEffect(() => {
    liveIdentity.current = { companyId, userId, mounted: true };
    return () => {
      liveIdentity.current = { companyId, userId, mounted: false };
    };
  }, [companyId, userId]);

  const invitationsQuery = useQuery<CompanyInvitationPage, ApiError>({
    queryKey: companyInvitationsQueryKey(scope, page),
    queryFn: async ({ signal }) => {
      let result = await listCompanyInvitations({
        companyId,
        page,
        perPage: companyInvitationPageSize,
        signal,
      });
      while (result.meta.current_page > result.meta.last_page) {
        result = await listCompanyInvitations({
          companyId,
          page: result.meta.last_page,
          perPage: companyInvitationPageSize,
          signal,
        });
      }
      return result;
    },
    retry: false,
  });

  const isLive = (target: ScopedMutation): boolean => {
    const current = liveIdentity.current;
    return (
      current.mounted && current.companyId === target.companyId && current.userId === target.userId
    );
  };

  const invalidateInvitations = () =>
    queryClient.invalidateQueries({ queryKey: companyInvitationsQueryPrefix(scope) });

  const createMutation = useMutation<CompanyInvitation, ApiError, CreateVariables>({
    mutationKey: companyInvitationsQueryPrefix(scope),
    mutationFn: (variables: CreateVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return createCompanyInvitation({ companyId: variables.companyId, body: variables.body });
    },
    retry: false,
    onSuccess: (_invitation, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setForm(emptyCompanyInvitationFormState);
      setCreateOpen(false);
      setPage(1);
      setAnnouncement(t('created'));
      void invalidateInvitations();
    },
    onSettled: () => {
      createPendingRef.current = false;
    },
  });

  const resendMutation = useMutation<CompanyInvitation, ApiError, InvitationVariables>({
    mutationKey: companyInvitationsQueryPrefix(scope),
    mutationFn: (variables: InvitationVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return resendCompanyInvitation({
        companyId: variables.companyId,
        invitationId: variables.invitationId,
      });
    },
    retry: false,
    onSuccess: (_invitation, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setAnnouncement(t('resent'));
      void invalidateInvitations();
    },
    onSettled: (_invitation, _error, variables) => {
      actionPendingRef.current = false;
      if (isLive(variables)) {
        setResendingInvitationId(null);
      }
    },
  });

  const revokeMutation = useMutation<void, ApiError, InvitationVariables>({
    mutationKey: companyInvitationsQueryPrefix(scope),
    mutationFn: (variables: InvitationVariables) => {
      if (!isLive(variables)) {
        throw new ApiError('forbidden');
      }
      return revokeCompanyInvitation({
        companyId: variables.companyId,
        invitationId: variables.invitationId,
      });
    },
    retry: false,
    onSuccess: (_result, variables) => {
      if (!isLive(variables)) {
        return;
      }
      setRevokeTarget(null);
      setAnnouncement(t('revoked'));
      void invalidateInvitations();
    },
    onSettled: () => {
      actionPendingRef.current = false;
    },
  });

  const createBusy = createMutation.isPending;
  const actionBusy = resendMutation.isPending || revokeMutation.isPending;
  const writesBusy = createBusy || actionBusy;
  const dirty = form.email.trim() !== '' || form.role !== 'user';
  useDraftGuard({ dirty, message: t('leaveWarning'), pending: writesBusy });

  const clockTicking =
    invitationsQuery.data?.data.some((invitation) =>
      isCompanyInvitationActionable(invitation, now),
    ) ?? false;

  useEffect(() => {
    if (!clockTicking) {
      return;
    }
    const timer = window.setInterval(() => {
      setNow(Date.now());
    }, companyInvitationClockTickMs);
    return () => {
      window.clearInterval(timer);
    };
  }, [clockTicking]);

  function openCreateDialog() {
    if (writesBusy || invitationsQuery.isError) {
      return;
    }
    createMutation.reset();
    setAnnouncement('');
    setCreateOpen(true);
  }

  function closeCreateDialog() {
    if (createBusy) {
      return;
    }
    if (dirty && !window.confirm(t('discardWarning'))) {
      return;
    }
    setCreateOpen(false);
    setForm(emptyCompanyInvitationFormState);
    createMutation.reset();
  }

  function submitCreate(body: CompanyInvitationCreate) {
    if (createPendingRef.current || createBusy || invitationsQuery.isError) {
      return;
    }
    const payload = companyInvitationCreatePayload(body);
    createPendingRef.current = true;
    setAnnouncement('');
    createMutation.mutate({ ...scope, body: payload });
  }

  function resend(invitation: CompanyInvitation) {
    if (
      actionPendingRef.current ||
      writesBusy ||
      !isCompanyInvitationActionable(invitation) ||
      invitationsQuery.isError
    ) {
      return;
    }
    actionPendingRef.current = true;
    setResendingInvitationId(invitation.id);
    resendMutation.reset();
    revokeMutation.reset();
    setAnnouncement('');
    resendMutation.mutate({ ...scope, invitationId: invitation.id });
  }

  function confirmRevoke() {
    if (
      revokeTarget === null ||
      actionPendingRef.current ||
      writesBusy ||
      !isCompanyInvitationActionable(revokeTarget) ||
      invitationsQuery.isError
    ) {
      return;
    }
    actionPendingRef.current = true;
    resendMutation.reset();
    revokeMutation.reset();
    setAnnouncement('');
    revokeMutation.mutate({ ...scope, invitationId: revokeTarget.id });
  }

  function closeRevokeDialog() {
    if (!revokeMutation.isPending) {
      setRevokeTarget(null);
    }
  }

  function retryList() {
    createMutation.reset();
    resendMutation.reset();
    revokeMutation.reset();
    void invitationsQuery.refetch();
  }

  const actionError = resendMutation.error ?? revokeMutation.error;
  const canWrite = !invitationsQuery.isPending && !invitationsQuery.isError;
  const listData = invitationsQuery.data;
  const pageNumber = listData?.meta.current_page ?? page;
  const pageCount = listData?.meta.last_page ?? 1;
  const listError = invitationsQuery.error;

  return (
    <section aria-labelledby="company-invitations-title" className="flex flex-col gap-5">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-1">
          <h2 id="company-invitations-title" className="text-xl font-semibold tracking-tight">
            {t('title')}
          </h2>
          <p className="text-sm leading-relaxed text-ink-muted">{t('description')}</p>
        </div>
        {canWrite && (
          <Button onClick={openCreateDialog} disabled={writesBusy}>
            {t('createAction')}
          </Button>
        )}
      </header>

      <p
        role="status"
        aria-live="polite"
        className={announcement === '' ? 'sr-only' : 'text-sm font-medium text-success'}
      >
        {announcement}
      </p>

      {actionError !== null && <ResourceErrorState error={actionError} onRetry={retryList} />}

      {invitationsQuery.isPending ? (
        <ResourceState variant="loading" title={t('loading')} />
      ) : invitationsQuery.isError && listError !== null ? (
        <ResourceErrorState error={listError} onRetry={() => void invitationsQuery.refetch()} />
      ) : listData === undefined ? null : listData.data.length === 0 ? (
        <ResourceState variant="empty" title={t('emptyTitle')} description={t('emptyBody')} />
      ) : (
        <>
          <CompanyInvitationsList
            invitations={listData.data}
            now={now}
            busy={writesBusy}
            pendingResendId={resendingInvitationId}
            onResend={resend}
            onRevoke={(invitation) => {
              if (!writesBusy && isCompanyInvitationActionable(invitation)) {
                setRevokeTarget(invitation);
                setAnnouncement('');
                revokeMutation.reset();
              }
            }}
          />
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
        </>
      )}

      <CompanyInvitationCreateDialog
        open={createOpen}
        busy={createBusy}
        form={form}
        error={createMutation.error}
        onChange={(nextForm) => {
          setForm(nextForm);
          if (createMutation.error !== null) {
            createMutation.reset();
          }
        }}
        onClose={closeCreateDialog}
        onSubmit={submitCreate}
      />

      <Dialog
        open={revokeTarget !== null}
        title={t('revokeTitle')}
        description={t('revokeDescription', { email: revokeTarget?.email ?? '' })}
        onClose={closeRevokeDialog}
        dismissible={!revokeMutation.isPending}
      >
        <div className="flex flex-wrap justify-end gap-3">
          <Button
            variant="secondary"
            onClick={closeRevokeDialog}
            disabled={revokeMutation.isPending}
          >
            {t('cancel')}
          </Button>
          <Button variant="danger" disabled={revokeMutation.isPending} onClick={confirmRevoke}>
            {revokeMutation.isPending ? t('revokePending') : t('revokeConfirm')}
          </Button>
        </div>
      </Dialog>
    </section>
  );
}
