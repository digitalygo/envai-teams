'use client';

import { useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { useLayoutEffect, useRef, useState } from 'react';
import { useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { ApiError } from '@/lib/api/errors';
import { sessionQueryKey } from '@/lib/auth/hooks';
import {
  deleteProject,
  getProjectMetadata,
  reconcileDeletedProject,
} from '@/lib/project-settings/service';
import { publishDeletionFeedback } from '@/lib/project-settings/deletion-feedback';
import { projectCleanupOutcome } from '@/lib/project-settings/schemas';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { useDraftGuard, useProjectContext } from '@/lib/tenancy/project-context';
import { companyQueryKey, projectListQueryKey } from '@/lib/tenancy/query-keys';

export type ProjectDeleteSectionProps = {
  companyId: string;
  projectId: string;
  projectName: string;
  userId: string;
};

type DeleteIdentity = {
  userId: string;
  companyId: string;
  projectId: string;
};

type LiveIdentity = DeleteIdentity & { mounted: boolean };

type VerifyOutcome = 'exists' | 'notAccessible' | null;

function isUnconfirmedDeleteOutcome(error: ApiError): boolean {
  return (
    error.kind === 'network' ||
    error.kind === 'server' ||
    error.kind === 'unavailable' ||
    error.kind === 'notFound'
  );
}

function isAccessError(error: ApiError): boolean {
  return (
    error.kind === 'unauthenticated' || error.kind === 'forbidden' || error.kind === 'notFound'
  );
}

export function ProjectDeleteSection({
  companyId,
  projectId,
  projectName,
  userId,
}: ProjectDeleteSectionProps) {
  const t = useTranslations('settings.project.deletion');
  const router = useRouter();
  const queryClient = useQueryClient();
  const context = useProjectContext();
  const scope = { companyId, projectId };
  const [open, setOpen] = useState(false);
  const [typedName, setTypedName] = useState('');
  const [pending, setPending] = useState(false);
  const [failure, setFailure] = useState<ApiError | null>(null);
  const [outcomeUnconfirmed, setOutcomeUnconfirmed] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [verifyOutcome, setVerifyOutcome] = useState<VerifyOutcome>(null);
  const [verifyFailure, setVerifyFailure] = useState<ApiError | null>(null);
  const liveIdentity = useRef<LiveIdentity>({ userId, companyId, projectId, mounted: true });
  const inFlightRef = useRef(false);
  const failureCopy = useApiErrorCopy(failure ?? new ApiError('server'));
  const verifyFailureCopy = useApiErrorCopy(verifyFailure ?? new ApiError('server'));
  const nameMatches = typedName === projectName;

  useLayoutEffect(() => {
    liveIdentity.current = { userId, companyId, projectId, mounted: true };
    return () => {
      liveIdentity.current = { userId, companyId, projectId, mounted: false };
    };
  }, [userId, companyId, projectId]);

  useDraftGuard({
    dirty: pending,
    pending,
    message: t('pendingLeaveWarning'),
  });

  function isLive(target: DeleteIdentity): boolean {
    const current = liveIdentity.current;
    return (
      current.mounted &&
      current.userId === target.userId &&
      current.companyId === target.companyId &&
      current.projectId === target.projectId
    );
  }

  function revalidateAccess(): void {
    void queryClient.invalidateQueries({ queryKey: sessionQueryKey });
    void queryClient.invalidateQueries({ queryKey: companyQueryKey() });
    void queryClient.invalidateQueries({ queryKey: projectListQueryKey(companyId) });
  }

  function resetDialogState(): void {
    setTypedName('');
    if (!outcomeUnconfirmed) {
      setFailure(null);
    }
    setVerifying(false);
    setVerifyOutcome(null);
    setVerifyFailure(null);
  }

  function openDialog(): void {
    resetDialogState();
    setOpen(true);
  }

  function closeDialog(): void {
    if (pending) {
      return;
    }
    setOpen(false);
    resetDialogState();
  }

  async function confirmDelete(): Promise<void> {
    if (inFlightRef.current || pending || !nameMatches || outcomeUnconfirmed) {
      return;
    }
    if (!confirmNavigationLeave()) {
      return;
    }
    const captured: DeleteIdentity = { userId, companyId, projectId };
    inFlightRef.current = true;
    setPending(true);
    setFailure(null);
    setVerifyOutcome(null);
    setVerifyFailure(null);
    try {
      const result = await deleteProject({ scope });
      if (!isLive(captured)) {
        return;
      }
      publishDeletionFeedback({
        userId: captured.userId,
        companyId: captured.companyId,
        projectId: captured.projectId,
        projectName,
        outcome: projectCleanupOutcome(result.cleanup),
      });
      reconcileDeletedProject(queryClient, scope, captured.userId);
      setOpen(false);
      router.push(context.companyHrefFor('/dashboard'));
    } catch (error) {
      if (!isLive(captured)) {
        return;
      }
      const apiError = error instanceof ApiError ? error : new ApiError('server');
      setFailure(apiError);
      if (isUnconfirmedDeleteOutcome(apiError)) {
        setOutcomeUnconfirmed(true);
        setTypedName('');
      }
      if (isAccessError(apiError)) {
        revalidateAccess();
      }
    } finally {
      inFlightRef.current = false;
      if (isLive(captured)) {
        setPending(false);
      }
    }
  }

  async function verifyState(): Promise<void> {
    if (verifying) {
      return;
    }
    setVerifying(true);
    setVerifyOutcome(null);
    setVerifyFailure(null);
    const captured: DeleteIdentity = { userId, companyId, projectId };
    try {
      await getProjectMetadata({ scope });
      if (!isLive(captured)) {
        return;
      }
      setVerifyOutcome('exists');
      if (outcomeUnconfirmed) {
        setOutcomeUnconfirmed(false);
        setFailure(null);
        setTypedName('');
      }
    } catch (error) {
      if (!isLive(captured)) {
        return;
      }
      const apiError = error instanceof ApiError ? error : new ApiError('server');
      if (apiError.kind === 'notFound') {
        setVerifyOutcome('notAccessible');
      } else {
        setVerifyFailure(apiError);
        if (isAccessError(apiError)) {
          revalidateAccess();
        }
      }
    } finally {
      if (isLive(captured)) {
        setVerifying(false);
      }
    }
  }

  function failureTitle(): string {
    if (failure?.kind === 'conflict') {
      return t('conflictTitle');
    }
    if (failure?.kind === 'notFound') {
      return t('notAccessibleTitle');
    }
    if (failure !== null && isUnconfirmedDeleteOutcome(failure)) {
      return t('unknownTitle');
    }
    return failureCopy.title;
  }

  function failureBody(): string {
    if (failure?.kind === 'conflict') {
      return t('conflictBody');
    }
    if (failure?.kind === 'notFound') {
      return t('notAccessibleBody');
    }
    if (failure !== null && isUnconfirmedDeleteOutcome(failure)) {
      return t('unknownBody');
    }
    if (failure?.kind === 'forbidden') {
      return t('forbiddenBody');
    }
    return failureCopy.description;
  }

  return (
    <Card className="border-danger/40">
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <p className="text-base leading-relaxed text-ink-muted">{t('description')}</p>
        <div>
          <Button variant="danger" onClick={openDialog}>
            {t('action')}
          </Button>
        </div>
      </CardContent>
      <Dialog
        open={open}
        title={t('confirmTitle')}
        description={t('confirmBody')}
        dismissible={!pending}
        onClose={closeDialog}
      >
        <div className="flex flex-col gap-4">
          <p className="text-sm leading-relaxed text-ink-muted">{t('confirmWarning')}</p>
          <Field
            id={`project-delete-confirm-${projectId}`}
            label={t('confirmNameLabel')}
            hint={t('confirmNameHint', { name: projectName })}
          >
            {(control) => (
              <Input
                {...control}
                name="confirmation"
                autoComplete="off"
                value={typedName}
                onChange={(event) => setTypedName(event.target.value)}
              />
            )}
          </Field>
          {failure !== null && (
            <div role="alert" className="flex flex-col gap-2">
              <p className="text-sm font-medium text-danger">{failureTitle()}</p>
              <p className="text-sm leading-relaxed text-danger">{failureBody()}</p>
              {outcomeUnconfirmed && (
                <div>
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    disabled={verifying}
                    onClick={() => void verifyState()}
                  >
                    {verifying ? t('verifyPending') : t('verifyAction')}
                  </Button>
                </div>
              )}
            </div>
          )}
          <div role="status" className="flex flex-col gap-2">
            {verifyOutcome === 'exists' && (
              <p className="text-sm leading-relaxed text-ink-muted">{t('verifyStillExists')}</p>
            )}
            {verifyOutcome === 'notAccessible' && (
              <p className="text-sm leading-relaxed text-ink-muted">{t('verifyNotAccessible')}</p>
            )}
            {verifyFailure !== null && (
              <p className="text-sm leading-relaxed text-danger">{verifyFailureCopy.description}</p>
            )}
          </div>
          <div className="flex flex-wrap justify-end gap-3">
            <Button type="button" variant="secondary" disabled={pending} onClick={closeDialog}>
              {t('cancelAction')}
            </Button>
            <Button
              type="button"
              variant="danger"
              disabled={pending || !nameMatches || outcomeUnconfirmed}
              onClick={() => void confirmDelete()}
            >
              {pending ? t('pending') : t('confirmAction')}
            </Button>
          </div>
        </div>
      </Dialog>
    </Card>
  );
}
