'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useLayoutEffect, useRef, useState } from 'react';
import { ApiKeyReveal } from '@/components/apikeys/api-key-reveal';
import { ApiKeysList } from '@/components/apikeys/api-keys-list';
import { CreateApiKeyForm } from '@/components/apikeys/create-api-key-form';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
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
  const [revealedToken, setRevealedToken] = useState<string | null>(null);
  const [formState, setFormState] = useState<ApiKeyFormState>(emptyApiKeyFormState);
  const [submitted, setSubmitted] = useState(false);
  const [revokePending, setRevokePending] = useState(false);
  const liveIdentity = useRef({ userId, scopeKey, mounted: true });

  useLayoutEffect(() => {
    liveIdentity.current = { userId, scopeKey, mounted: true };
    return () => {
      liveIdentity.current = { ...liveIdentity.current, mounted: false };
    };
  }, [userId, scopeKey]);

  const createMutation = useMutation<ApiKeyMetadata, ApiError, ApiKeyFormState>({
    mutationFn: (candidate) =>
      createApiKey({
        projectId: scope.projectId,
        body: apiKeyCreatePayload(candidate),
        onToken: (token) => {
          const live = liveIdentity.current;
          if (live.mounted && live.userId === userId && live.scopeKey === scopeKey) {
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
  });

  const busy = createMutation.isPending || revokePending;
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

  function submit() {
    if (busy) {
      return;
    }
    setSubmitted(true);
    if (issues.length > 0) {
      return;
    }
    createMutation.mutate(formState);
  }

  const serverNameError =
    createMutation.error?.kind === 'validation' ? createMutation.error.fields.name?.[0] : undefined;
  const clientNameIssue = submitted ? issues[0] : undefined;
  const clientNameError = clientNameIssue === undefined ? null : issueMessage(clientNameIssue);
  const hasBlockingIssues = submitted && issues.length > 0;

  return (
    <div className="flex flex-col gap-8">
      {revealedToken !== null && (
        <ApiKeyReveal token={revealedToken} onDismiss={() => setRevealedToken(null)} />
      )}

      {createMutation.isError && createMutation.error !== null && (
        <CreateErrorBanner error={createMutation.error} onDismiss={() => createMutation.reset()} />
      )}

      {hasBlockingIssues && (
        <p role="alert" className="text-sm font-medium text-danger">
          {t('create.errors.summary')}
        </p>
      )}

      <CreateApiKeyForm
        name={formState.name}
        expiresAt={formState.expiresAt}
        submitted={submitted}
        clientNameError={clientNameError}
        serverNameError={serverNameError ?? null}
        busy={createMutation.isPending}
        onNameChange={(name) => setFormState({ ...formState, name })}
        onExpirationChange={(expiresAt) => setFormState({ ...formState, expiresAt })}
        onSubmit={submit}
      />

      <ApiKeysList
        keys={keys}
        scope={scope}
        scopeKey={scopeKey}
        userId={userId}
        createPending={createMutation.isPending}
        onRevokePendingChange={setRevokePending}
      />
    </div>
  );
}
