'use client';

import { useId } from 'react';
import { useTranslations } from 'next-intl';
import { Badge } from '@/components/ui/badge';
import { providerName } from '@/lib/models/directory';

export function publicModelDetailText(value: string | null | undefined) {
  return value == null || /open[\s_-]*router/i.test(value) ? null : value;
}

function labeledProviders(values: readonly string[], configured = false): string[] {
  const names = new Map<string, string>();
  for (const raw of values) {
    const value = publicModelDetailText(raw.trim());
    if (!value) continue;
    const slug = configured ? value.split('/')[0]!.toLowerCase() : value.toLowerCase();
    if (configured && !/^[a-z0-9][a-z0-9_-]{0,62}$/.test(slug)) continue;
    const knownName = providerName(slug);
    const label =
      knownName !== slug
        ? knownName
        : configured
          ? slug
              .split(/[-_]+/)
              .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
              .join(' ')
          : value;
    const key = label.toLowerCase();
    if (!names.has(key)) names.set(key, label);
  }
  return [...names.values()];
}

function ProviderBadges({ names }: { names: readonly string[] }) {
  return (
    <ul className="flex flex-wrap gap-1.5">
      {names.map((name) => (
        <li key={name} className="min-w-0">
          <Badge className="max-w-full wrap-anywhere">{name}</Badge>
        </li>
      ))}
    </ul>
  );
}

export function ModelProviderSection({
  laboratory,
  providers,
  routingOnly,
}: {
  laboratory: string;
  providers?: readonly string[] | null;
  routingOnly?: readonly string[] | null;
}) {
  const t = useTranslations('models');
  const titleId = useId();
  const names = labeledProviders(providers ?? []);
  const configured = names.length === 0 ? labeledProviders(routingOnly ?? [], true) : [];

  return (
    <section aria-labelledby={titleId} className="space-y-2 text-sm">
      <h3 id={titleId} className="font-medium">
        {t('provider.title')}
      </h3>
      {names.length === 0 ? (
        <p className="text-ink-muted">{t('provider.noData')}</p>
      ) : (
        <ProviderBadges names={names} />
      )}
      {configured.length > 0 && (
        <div className="space-y-1">
          <h4 className="font-medium">{t('provider.configured')}</h4>
          <ProviderBadges names={configured} />
        </div>
      )}
      <p className="text-ink-muted">
        {t('laboratory')}: <span className="font-medium wrap-anywhere text-ink">{laboratory}</span>
      </p>
    </section>
  );
}
