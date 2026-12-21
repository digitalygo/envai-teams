'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ApiKeyReveal } from '@/components/apikeys/api-key-reveal';
import { ApiKeysList } from '@/components/apikeys/api-keys-list';
import type { ApiKeyLimitErrors } from '@/components/apikeys/api-key-limit-fieldset';
import { CreateApiKeyForm } from '@/components/apikeys/create-api-key-form';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import type { ApiError } from '@/lib/api/errors';
import {
  apiKeyCreatePayload,
  apiKeyFormIssues,
  apiKeyLimitFormIssues,
  emptyApiKeyFormState,
  emptyApiKeyLimitFormState,
  isApiKeyFormDirty,
  isApiKeyLimitFormDirty,
  type ApiKeyFormIssue,
  type ApiKeyFormState,
  type ApiKeyLimitFormIssue,
} from '@/lib/apikeys/api-keys-form-state';
import { apiKeysQueryKey, createApiKey } from '@/lib/apikeys/service';
import type { ApiKeyCreateBody, ApiKeyMetadata } from '@/lib/apikeys/schemas';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type ApiKeysManagerProps = {
  scope: TenancyScope;
  scopeKey: string;
  userId: string;
  canConfigureLimit: boolean;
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

export function ApiKeysManager({
  scope,
  scopeKey,
  userId,
  canConfigureLimit,
  keys,
}: ApiKeysManagerProps) {
  const t = useTranslations('apikeys');
  const queryClient = useQueryClient();
  const [createDialogOpen, setCreateDialogOpen] = useState(false);
  const [revealedToken, setRevealedToken] = useState<string | null>(null);
  const [formState, setFormState] = useState<ApiKeyFormState>(emptyApiKeyFormState);
  const [limitState, setLimitState] = useState(emptyApiKeyLimitFormState);
  const [submitted, setSubmitted] = useState(false);
  const [revokePending, setRevokePending] = useState(false);
  const liveIdentity = useRef({ userId, scopeKey, mounted: true });
  const submittingRef = useRef(false);
  const createDialogOpenRef = useRef(false);
  const nameInputRef = useRef<HTMLInputElement>(null);
  const expirationInputRef = useRef<HTMLSelectElement>(null);
  const limitAmountInputRef = useRef<HTMLInputElement>(null);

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

  const createMutation = useMutation<ApiKeyMetadata, ApiError, ApiKeyCreateBody>({
    mutationFn: (body) =>
      createApiKey({
        projectId: scope.projectId,
        body,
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
      setLimitState(emptyApiKeyLimitFormState());
      setSubmitted(false);
      void queryClient.invalidateQueries({ queryKey: apiKeysQueryKey(scope) });
    },
    onSettled: () => {
      submittingRef.current = false;
    },
  });

  const createPending = createMutation.isPending;
  const busy = createPending || revokePending;
  const formIssues = apiKeyFormIssues(formState);
  const nameIssues = formIssues.filter((issue) => issue !== 'expirationRequired');
  const limitIssues = canConfigureLimit ? apiKeyLimitFormIssues(limitState) : [];
  const issues = [...formIssues, ...limitIssues];
  const dirty = isApiKeyFormDirty(formState) || isApiKeyLimitFormDirty(limitState);
  useDraftGuard({
    dirty,
    message: t('create.leaveWarning'),
    pending: busy,
  });

  function issueMessage(issue: ApiKeyFormIssue | ApiKeyLimitFormIssue): string {
    switch (issue) {
      case 'nameRequired':
        return t('create.errors.nameRequired');
      case 'nameTooLong':
        return t('create.errors.nameTooLong');
      case 'expirationRequired':
        return t('create.errors.expirationRequired');
      default:
        return t(`create.limit.errors.${issue}`);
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
    if (nameIssues.length > 0) {
      nameInputRef.current?.focus();
      return;
    }
    const expiresAt = formState.expiresAt;
    if (expiresAt === '') {
      expirationInputRef.current?.focus();
      return;
    }
    if (limitIssues.length > 0) {
      limitAmountInputRef.current?.focus();
      return;
    }
    submittingRef.current = true;
    createMutation.mutate(
      apiKeyCreatePayload({ ...formState, expiresAt }, canConfigureLimit ? limitState : undefined),
    );
  }

  const validationFields =
    createMutation.error?.kind === 'validation' ? createMutation.error.fields : null;
  const serverNameError = validationFields?.name?.[0];
  const expirationError =
    validationFields?.expires_at?.[0] ??
    (submitted && formState.expiresAt === '' ? issueMessage('expirationRequired') : null);
  const clientNameIssue = submitted ? nameIssues[0] : undefined;
  const clientNameError = clientNameIssue === undefined ? null : issueMessage(clientNameIssue);
  const hasBlockingIssues = submitted && issues.length > 0;

  function limitIssueError(issue: ApiKeyLimitFormIssue): string | undefined {
    return submitted && limitIssues.includes(issue) ? issueMessage(issue) : undefined;
  }

  const limitErrors: ApiKeyLimitErrors = canConfigureLimit
    ? {
        amount:
          validationFields?.['spend_limit.amount']?.[0] ??
          validationFields?.spend_limit?.[0] ??
          limitIssueError('limitAmountInvalid') ??
          limitIssueError('limitAmountNegative'),
        unit: validationFields?.['spend_limit.reset.unit']?.[0],
        every:
          validationFields?.['spend_limit.reset.every']?.[0] ??
          limitIssueError('limitEveryInvalid'),
        anchorAt:
          validationFields?.['spend_limit.reset.anchor_at']?.[0] ??
          limitIssueError('limitAnchorRequired'),
        timezone:
          validationFields?.['spend_limit.reset.timezone']?.[0] ??
          limitIssueError('limitTimezoneInvalid'),
      }
    : {};
  const limitFieldset = canConfigureLimit
    ? {
        amountInputRef: limitAmountInputRef,
        state: limitState,
        errors: limitErrors,
        onChange: setLimitState,
      }
    : undefined;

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
              expirationInputRef={expirationInputRef}
              expirationError={expirationError}
              name={formState.name}
              expiresAt={formState.expiresAt}
              clientNameError={clientNameError}
              serverNameError={serverNameError ?? null}
              busy={createPending}
              onNameChange={(name) => setFormState({ ...formState, name })}
              onExpirationChange={(expiresAt) => setFormState({ ...formState, expiresAt })}
              limit={limitFieldset}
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
