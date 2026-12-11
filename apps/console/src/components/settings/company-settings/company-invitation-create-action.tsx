'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useLayoutEffect, useRef, useState } from 'react';
import { CompanyInvitationCreateDialog } from '@/components/settings/company-settings/company-invitation-create-dialog';
import { Button } from '@/components/ui/button';
import { ApiError } from '@/lib/api/errors';
import {
  companyInvitationCreatePayload,
  emptyCompanyInvitationFormState,
  type CompanyInvitationFormState,
} from '@/lib/company-invitations/form-state';
import {
  companyInvitationsQueryPrefix,
  createCompanyInvitation,
  type CompanyInvitationScope,
} from '@/lib/company-invitations/service';
import type { CompanyInvitation, CompanyInvitationCreate } from '@/lib/company-invitations/schemas';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type CompanyInvitationCreateActionProps = {
  companyId: string;
  userId: string;
  onCreated: () => void;
};

type CreateVariables = CompanyInvitationScope & { body: CompanyInvitationCreate };

type LiveIdentity = CompanyInvitationScope & { mounted: boolean };

export function CompanyInvitationCreateAction({
  companyId,
  userId,
  onCreated,
}: CompanyInvitationCreateActionProps) {
  const t = useTranslations('settings.company.invitations');
  const queryClient = useQueryClient();
  const scope: CompanyInvitationScope = { companyId, userId };
  const [createOpen, setCreateOpen] = useState(false);
  const [form, setForm] = useState<CompanyInvitationFormState>(emptyCompanyInvitationFormState);
  const [announcement, setAnnouncement] = useState('');
  const createPendingRef = useRef(false);
  const liveIdentity = useRef<LiveIdentity>({ companyId, userId, mounted: true });

  useLayoutEffect(() => {
    liveIdentity.current = { companyId, userId, mounted: true };
    return () => {
      liveIdentity.current = { companyId, userId, mounted: false };
    };
  }, [companyId, userId]);

  const isLive = (target: CompanyInvitationScope): boolean => {
    const current = liveIdentity.current;
    return (
      current.mounted && current.companyId === target.companyId && current.userId === target.userId
    );
  };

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
      setAnnouncement(t('created'));
      onCreated();
      void queryClient.invalidateQueries({ queryKey: companyInvitationsQueryPrefix(scope) });
    },
    onSettled: () => {
      createPendingRef.current = false;
    },
  });

  const createBusy = createMutation.isPending;
  const dirty = form.email.trim() !== '' || form.role !== 'user';
  useDraftGuard({ dirty, message: t('leaveWarning'), pending: createBusy });

  function openCreateDialog() {
    if (createBusy) {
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
    if (createPendingRef.current || createBusy) {
      return;
    }
    const payload = companyInvitationCreatePayload(body);
    createPendingRef.current = true;
    setAnnouncement('');
    createMutation.mutate({ ...scope, body: payload });
  }

  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <p
        role="status"
        aria-live="polite"
        className={announcement === '' ? 'sr-only' : 'text-sm font-medium text-success'}
      >
        {announcement}
      </p>
      <Button onClick={openCreateDialog} disabled={createBusy}>
        {t('createAction')}
      </Button>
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
    </div>
  );
}
