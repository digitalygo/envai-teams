'use client';

import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Pencil } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { ApiKeyLimitDialog } from '@/components/apikeys/api-key-limit-dialog';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { ConfirmDialog } from '@/components/ui/dialog';
import { ApiError } from '@/lib/api/errors';
import { apiKeyStatus, type ApiKeyStatus } from '@/lib/apikeys/status';
import { apiKeysQueryKey, revokeApiKey } from '@/lib/apikeys/service';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import { formatUtcDateTime } from '@/lib/format-date';
import type { TenancyScope } from '@/lib/tenancy/query-keys';
import { useDraftGuard } from '@/lib/tenancy/project-context';

const statusBadgeVariant: Record<ApiKeyStatus, 'success' | 'neutral'> = {
  active: 'success',
  expired: 'neutral',
  revoked: 'neutral',
};

function StatusBadge({ status }: { status: ApiKeyStatus }) {
  const t = useTranslations('apikeys.list.state');
  return <Badge variant={statusBadgeVariant[status]}>{t(status)}</Badge>;
}

function ExpiryValue({ expiresAt }: { expiresAt: string | null }) {
  const t = useTranslations('apikeys.list');
  if (expiresAt === null) {
    return <span>{t('expiresNever')}</span>;
  }
  return <span>{formatUtcDateTime(expiresAt) ?? expiresAt}</span>;
}

function DismissibleRevokeError({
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

export type ApiKeysListProps = {
  keys: readonly ApiKeyMetadata[];
  scope: TenancyScope;
  scopeKey: string;
  userId: string;
  createPending: boolean;
  onRevokePendingChange: (pending: boolean) => void;
};

export function ApiKeysList({
  keys,
  scope,
  scopeKey,
  userId,
  createPending,
  onRevokePendingChange,
}: ApiKeysListProps) {
  const t = useTranslations('apikeys.list');
  const tCommon = useTranslations('apikeys');
  const queryClient = useQueryClient();
  const [showInactive, setShowInactive] = useState(false);
  const [revokeTarget, setRevokeTarget] = useState<ApiKeyMetadata | null>(null);
  const [limitTarget, setLimitTarget] = useState<ApiKeyMetadata | null>(null);
  const liveIdentity = useRef({ userId, scopeKey, mounted: true });

  useLayoutEffect(() => {
    liveIdentity.current = { userId, scopeKey, mounted: true };
    return () => {
      liveIdentity.current = { ...liveIdentity.current, mounted: false };
    };
  }, [userId, scopeKey]);

  const revokeMutation = useMutation<
    { target: ApiKeyMetadata; scope: TenancyScope },
    ApiError,
    ApiKeyMetadata
  >({
    mutationFn: async (target) => {
      await revokeApiKey({ projectId: scope.projectId, keyId: target.id });
      return { target, scope };
    },
    onSuccess: ({ target, scope: revokeScope }) => {
      const live = liveIdentity.current;
      if (!(live.mounted && live.userId === userId && live.scopeKey === scopeKey)) {
        return;
      }
      queryClient.setQueryData<ApiKeyMetadata[]>(apiKeysQueryKey(revokeScope), (current) =>
        current === undefined
          ? current
          : current.map((key) =>
              key.id === target.id
                ? { ...key, revoked_at: key.revoked_at ?? new Date().toISOString() }
                : key,
            ),
      );
      void queryClient.invalidateQueries({ queryKey: apiKeysQueryKey(revokeScope) });
      setRevokeTarget(null);
    },
    onError: () => {
      const live = liveIdentity.current;
      if (!(live.mounted && live.userId === userId && live.scopeKey === scopeKey)) {
        return;
      }
      setRevokeTarget(null);
    },
  });

  useDraftGuard({
    dirty: revokeMutation.isPending,
    message: t('revokeLeaveWarning'),
    pending: revokeMutation.isPending,
  });

  useEffect(() => {
    onRevokePendingChange(revokeMutation.isPending);
    return () => onRevokePendingChange(false);
  }, [revokeMutation.isPending, onRevokePendingChange]);

  function confirmRevoke() {
    if (revokeTarget === null || revokeMutation.isPending || createPending) {
      return;
    }
    onRevokePendingChange(true);
    revokeMutation.mutate(revokeTarget);
  }

  if (keys.length === 0) {
    return <ResourceState variant="empty" title={t('emptyTitle')} description={t('emptyBody')} />;
  }

  const now = new Date();
  const visibleKeys = keys
    .map((key) => ({ key, status: apiKeyStatus(key, now) }))
    .filter(({ status }) => showInactive || status === 'active');

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
        <p role="status" className="text-sm text-ink-muted">
          {t('count', { count: visibleKeys.length })}
        </p>
        <Button
          variant="ghost"
          size="sm"
          role="switch"
          aria-checked={showInactive}
          onClick={() => setShowInactive(!showInactive)}
          className="group min-h-11 px-2"
        >
          <span
            aria-hidden="true"
            className="flex h-5 w-9 shrink-0 items-center rounded-full border border-border bg-surface-muted p-0.5 group-aria-checked:bg-accent-fill"
          >
            <span className="size-3.5 rounded-full bg-ink-muted motion-safe:transition-transform group-aria-checked:translate-x-4 group-aria-checked:bg-accent-contrast" />
          </span>
          {t('showInactive')}
        </Button>
      </div>

      {revokeMutation.isError && revokeMutation.error !== null && (
        <DismissibleRevokeError
          error={revokeMutation.error}
          dismissLabel={t('revokeErrorDismiss')}
          onDismiss={() => revokeMutation.reset()}
        />
      )}

      {visibleKeys.length === 0 ? (
        <ResourceState variant="empty" title={t('noActiveTitle')} description={t('noActiveBody')} />
      ) : (
        <ul aria-label={t('tableLabel')} className="flex flex-col gap-3">
          {visibleKeys.map(({ key, status }) => (
            <li key={key.id}>
              <Card className="flex flex-col gap-3 px-4 py-4 lg:px-5">
                <div className="flex items-start justify-between gap-2">
                  <p className="min-w-0 self-center font-medium break-all">{key.name}</p>
                  <div className="flex shrink-0 items-center gap-1">
                    <StatusBadge status={status} />
                    <Button
                      variant="ghost"
                      size="sm"
                      className="size-11 p-0 sm:size-8"
                      aria-label={t('limitActionKey', { name: key.name })}
                      title={t('limitAction')}
                      onClick={() => setLimitTarget(key)}
                    >
                      <Pencil aria-hidden="true" className="size-4" />
                    </Button>
                  </div>
                </div>
                <dl className="grid grid-cols-1 gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
                  <div className="flex min-w-0 flex-col gap-0.5">
                    <dt className="text-ink-muted">{t('idColumn')}</dt>
                    <dd className="font-mono text-xs break-all">{key.id}</dd>
                  </div>
                  {key.scopes.some((scope) => scope !== 'completions:write') && (
                    <div className="flex min-w-0 flex-col gap-0.5">
                      <dt className="text-ink-muted">{t('scopeColumn')}</dt>
                      <dd className="font-mono text-xs break-all">{key.scopes.join(', ')}</dd>
                    </div>
                  )}
                  <div className="flex flex-col gap-0.5">
                    <dt className="text-ink-muted">{t('createdColumn')}</dt>
                    <dd>{formatUtcDateTime(key.created_at) ?? key.created_at}</dd>
                  </div>
                  <div className="flex flex-col gap-0.5">
                    <dt className="text-ink-muted">{t('expiresColumn')}</dt>
                    <dd>
                      <ExpiryValue expiresAt={key.expires_at} />
                    </dd>
                  </div>
                </dl>
                {status === 'active' && (
                  <div>
                    <Button
                      variant="secondary"
                      size="sm"
                      className="text-danger"
                      aria-label={t('revokeKey', { name: key.name })}
                      disabled={revokeMutation.isPending || createPending}
                      onClick={() => setRevokeTarget(key)}
                    >
                      {t('revoke')}
                    </Button>
                  </div>
                )}
              </Card>
            </li>
          ))}
        </ul>
      )}

      <ConfirmDialog
        open={revokeTarget !== null}
        title={t('revokeTitle')}
        description={
          revokeTarget === null ? undefined : t('revokeBody', { name: revokeTarget.name })
        }
        confirmLabel={t('revokeConfirm')}
        cancelLabel={tCommon('cancel')}
        onConfirm={confirmRevoke}
        onCancel={() => {
          if (!revokeMutation.isPending) {
            setRevokeTarget(null);
          }
        }}
      />

      <ApiKeyLimitDialog
        companyId={scope.companyId}
        userId={userId}
        projectId={scope.projectId}
        target={limitTarget}
        onClose={() => setLimitTarget(null)}
      />
    </div>
  );
}
