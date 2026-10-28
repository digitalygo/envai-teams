'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ApiKeyReveal } from '@/components/apikeys/api-key-reveal';
import { ApiKeysList } from '@/components/apikeys/api-keys-list';
import { CreateApiKeyForm } from '@/components/apikeys/create-api-key-form';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import type { ApiError } from '@/lib/api/errors';
import {
  apiKeyCreatePayload,
  apiKeyFormIssues,
  emptyApiKeyFormState,
  isApiKeyFormDirty,
  type ApiKeyFormIssue,
  type ApiKeyFormState,
} from '@/lib/apikeys/api-keys-form-state';
import { apiKeysQueryKey, createApiKey } from '@/lib/apikeys/service';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type ApiKeysManagerProps = {
  scope: TenancyScope;
  scopeKey: string;
  userId: string;
  keys: readonly ApiKeyMetadata[];
};

function CreateErrorBanner({ error, onDismiss }: { error: ApiError; onDismiss: () => void }) {
  const t = useTranslations('apikeys');
  const copy = useApiErrorCopy(error);
  return (
    <ResourceState
      compact
      variant="error"
      title={copy.title}
      description={copy.description}
      action={{ label: t('dismiss'), onClick: onDismiss }}
    />
  );
}

export function ApiKeysManager({ scope, scopeKey, userId, keys }: ApiKeysManagerProps) {
  const t = useTranslations('apikeys');
  const queryClient = useQueryClient();
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [revealedToken, setRevealedToken] = useState<string | null>(null);
  const [formState, setFormState] = useState<ApiKeyFormState>(emptyApiKeyFormState);
  const [submitted, setSubmitted] = useState(false);
  const [revokePending, setRevokePending] = useState(false);
  const liveIdentity = useRef({ userId, scopeKey, mounted: true });
  const submittingRef = useRef(false);
  const createDialogOpenRef = useRef(false);
  const nameInputRef = useRef<HTMLInputElement>(null);

  useLayoutEffect(() => {
    liveIdentity.current = { userId, scopeKey, mounted: true };
    return () => {
      liveIdentity.current = { ...liveIdentity.current, mounted: false };
    };
  }, [userId, scopeKey]);

  useEffect(() => {
    function eraseCreateDialog() {
      createDialogOpenRef.current = false;
      setCreateDialogOpen(false);
      setRevealedToken(null);
    }
    window.addEventListener('pagehide', eraseCreateDialog);
    return () => window.removeEventListener('pagehide', eraseCreateDialog);
  }, []);

  const createMutation = useMutation<ApiKeyMetadata, ApiError, ApiKeyFormState>({
    mutationFn: (candidate) =>
      createApiKey({
        projectId: scope.projectId,
        body: apiKeyCreatePayload(candidate),
        onToken: (token) => {
          const live = liveIdentity.current;
          if (
            live.mounted &&
            live.userId === userId &&
            live.scopeKey === scopeKey &&
            createDialogOpenRef.current
          ) {
            setRevealedToken(token);
          }
        },
      }),
    onSuccess: () => {
      const live = liveIdentity.current;
      if (!(live.mounted && live.userId === userId && live.scopeKey === scopeKey)) {
        return;
      }
      setFormState(emptyApiKeyFormState);
      setSubmitted(false);
      void queryClient.invalidateQueries({ queryKey: apiKeysQueryKey(scope) });
    },
    onSettled: () => {
      submittingRef.current = false;
    },
  });

  const createPending = createMutation.isPending;
  const busy = createPending || revokePending;
  const issues = apiKeyFormIssues(formState);
  const dirty = isApiKeyFormDirty(formState);
  useDraftGuard({
    dirty,
    message: t('create.leaveWarning'),
    pending: busy,
  });

  function issueMessage(issue: ApiKeyFormIssue): string {
    switch (issue) {
      case 'nameRequired':
        return t('create.errors.nameRequired');
      case 'nameTooLong':
        return t('create.errors.nameTooLong');
    }
  }

  function openCreateDialog() {
    if (busy) {
      return;
    }
    createDialogOpenRef.current = true;
    setCreateDialogOpen(true);
  }

  function closeCreateDialog() {
    if (submittingRef.current) {
      return;
    }
    createDialogOpenRef.current = false;
    setCreateDialogOpen(false);
    setRevealedToken(null);
  }

  function submit() {
    if (submittingRef.current || busy) {
      return;
    }
    setSubmitted(true);
    if (issues.length > 0) {
      nameInputRef.current?.focus();
      return;
    }
    submittingRef.current = true;
    createMutation.mutate(formState);
  }

  const serverNameError =
    createMutation.error?.kind === 'validation' ? createMutation.error.fields.name?.[0] : undefined;
  const clientNameIssue = submitted ? issues[0] : undefined;
  const clientNameError = clientNameIssue === undefined ? null : issueMessage(clientNameIssue);
  const hasBlockingIssues = submitted && issues.length > 0;

  return (
    <div className="flex flex-col gap-8">
      <div>
        <Button onClick={openCreateDialog} disabled={busy}>
          {t('create.submit')}
        </Button>
      </div>

      <Dialog
        open={createDialogOpen}
        title={revealedToken !== null ? t('reveal.title') : t('create.title')}
        onClose={closeCreateDialog}
        dismissible={!createPending}
      >
        {revealedToken !== null ? (
          <ApiKeyReveal token={revealedToken} onDismiss={closeCreateDialog} />
        ) : (
          <>
            {createMutation.isError && createMutation.error !== null && (
              <CreateErrorBanner
                error={createMutation.error}
                onDismiss={() => createMutation.reset()}
              />
            )}
            {hasBlockingIssues && (
              <p role="alert" className="text-sm font-medium text-danger">
                {t('create.errors.summary')}
              </p>
            )}
            <CreateApiKeyForm
              nameInputRef={nameInputRef}
              name={formState.name}
              expiresAt={formState.expiresAt}
              clientNameError={clientNameError}
              serverNameError={serverNameError ?? null}
              busy={createPending}
              onNameChange={(name) => setFormState({ ...formState, name })}
              onExpirationChange={(expiresAt) => setFormState({ ...formState, expiresAt })}
              onSubmit={submit}
              onCancel={closeCreateDialog}
            />
          </>
        )}
      </Dialog>

      <ApiKeysList
        keys={keys}
        scope={scope}
        scopeKey={scopeKey}
        userId={userId}
        createPending={createPending}
        onRevokePendingChange={setRevokePending}
      />
    </div>
  );
}
