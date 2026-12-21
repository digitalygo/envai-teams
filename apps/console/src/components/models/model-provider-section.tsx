'use client';

import { useId } from 'react';
import { useTranslations } from 'next-intl';
import { Badge } from '@/components/ui/badge';
import { providerName } from '@/lib/models/directory';

export type ModelOpenRouterEndpoint = {
  provider_name: string;
  name: string;
  tag: string | null;
};

export type ModelEndpointInventory =
  | { status: 'loading' | 'unavailable' }
  | { status: 'available'; endpoints: readonly ModelOpenRouterEndpoint[] };

function ModelEndpointList({ inventory }: { inventory?: ModelEndpointInventory }) {
  const t = useTranslations('models');
  if (inventory?.status === 'loading')
    return (
      <p role="status" className="text-ink-muted">
        {t('provider.endpointsLoading')}
      </p>
    );
  if (inventory?.status !== 'available')
    return <p className="text-ink-muted">{t('provider.endpointsUnknown')}</p>;
  if (inventory.endpoints.length === 0)
    return <p className="text-ink-muted">{t('provider.endpointsEmpty')}</p>;

  return (
    <ul className="divide-y divide-border rounded-lg border border-border">
      {inventory.endpoints.map(({ provider_name: provider, name, tag }) => (
        <li
          key={JSON.stringify([provider, name, tag])}
          className="flex flex-wrap items-start justify-between gap-2 p-3"
        >
          <div className="min-w-0 wrap-anywhere">
            <p className="font-medium">{provider}</p>
            {name !== provider && <p className="text-xs text-ink-muted">{name}</p>}
          </div>
          {tag !== null && <Badge className="max-w-full wrap-anywhere">{tag}</Badge>}
        </li>
      ))}
    </ul>
  );
}

export function ModelProviderSection({
  laboratory,
  routingOnly,
  endpointInventory,
}: {
  laboratory: string;
  routingOnly?: readonly string[] | null;
  endpointInventory?: ModelEndpointInventory;
}) {
  const t = useTranslations('models');
  const titleId = useId();
  return (
    <section aria-labelledby={titleId} className="space-y-3 border-t border-border pt-4 text-sm">
      <h3 id={titleId} className="font-medium">
        {t('provider.title')}
      </h3>
      <dl className="grid gap-3 sm:grid-cols-2">
        <div>
          <dt className="text-ink-muted">{t('laboratory')}</dt>
          <dd className="font-medium wrap-anywhere">{laboratory}</dd>
        </div>
        <div>
          <dt className="text-ink-muted">{t('provider.managedGateway')}</dt>
          <dd className="font-medium">OpenRouter</dd>
        </div>
        <div className="sm:col-span-2">
          <dt className="text-ink-muted">{t('provider.catalogRestrictions')}</dt>
          <dd className="mt-1">
            {routingOnly == null ? (
              <span>{t('status.unknown')}</span>
            ) : routingOnly.length === 0 ? (
              <span>{t('unrestricted')}</span>
            ) : (
              <ul className="flex flex-wrap gap-1.5">
                {routingOnly.map((id) => (
                  <li key={id}>
                    <Badge className="max-w-full wrap-anywhere">{providerName(id)}</Badge>
                  </li>
                ))}
              </ul>
            )}
          </dd>
        </div>
      </dl>
      <div className="space-y-2">
        <h4 className="font-medium">{t('provider.endpointsHeading')}</h4>
        <p className="text-xs leading-relaxed text-ink-muted">{t('provider.endpointsHint')}</p>
        <ModelEndpointList inventory={endpointInventory} />
      </div>
    </section>
  );
}
