'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { ApiKeysManager } from '@/components/apikeys/api-keys-manager';
import { ApiError } from '@/lib/api/errors';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';
import { listApiKeys, apiKeysQueryKey } from '@/lib/apikeys/service';
import type { ApiKeyMetadata } from '@/lib/apikeys/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';

export function ApiKeysView() {
  const t = useTranslations('apikeys');
  const context = useProjectContext();
  const sessionView = sessionViewFor(useSession());
  const scope = context.scope;

  const keysQuery = useQuery<ApiKeyMetadata[], ApiError>({
    queryKey: scope !== null ? apiKeysQueryKey(scope) : ['api-keys', 'view-idle'],
    queryFn: ({ signal }) => listApiKeys({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });

  if (sessionView.status !== 'authenticated' || scope === null) {
    return null;
  }

  const user = sessionView.user;
  const canConfigureLimit =
    user.email_verified && (user.is_super_admin || context.company?.role === 'admin');

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-2">
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {t('title')}
        </h1>
        <p className="text-base leading-relaxed text-ink-muted">{t('subtitle')}</p>
      </header>

      {keysQuery.isPending ? (
        <ResourceState variant="loading" title={t('states.loading')} />
      ) : keysQuery.isError && keysQuery.error !== null ? (
        <ResourceErrorState error={keysQuery.error} onRetry={() => void keysQuery.refetch()} />
      ) : (
        <ApiKeysManager
          key={`${user.id}:${context.scopeKey}`}
          scope={scope}
          scopeKey={context.scopeKey ?? ''}
          userId={user.id}
          canConfigureLimit={canConfigureLimit}
          keys={keysQuery.data ?? []}
        />
      )}
    </div>
  );
}
