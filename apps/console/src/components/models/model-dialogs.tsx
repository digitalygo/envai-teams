'use client';

import { useFormatter, useTranslations } from 'next-intl';
import { useState } from 'react';
import {
  ModelProviderSection,
  type ModelEndpointInventory,
} from '@/components/models/model-provider-section';
import { ModelPerformance } from '@/components/models/model-performance';
import type { OpenRouterEndpoint } from '@/lib/models/endpoints';
import { ModelCostCard } from '@/components/agents/model-cost-card';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import type { ModelCatalogEntry } from '@/lib/agents/schemas';
import {
  capabilityValue,
  formatRate,
  formatRelease,
  formatTokens,
  modelInputs,
  modelName,
  modelOutputs,
  modelProvider,
  providerName,
  rateKeys,
} from '@/lib/models/directory';

const knownModalities = ['text', 'image', 'audio', 'video', 'document', 'file'] as const;
type KnownModality = (typeof knownModalities)[number];

export function useModalityLabel() {
  const t = useTranslations('models');
  return (value: string) =>
    (knownModalities as readonly string[]).includes(value)
      ? t(`modalities.${value as KnownModality}`)
      : value;
}

function ModalityBadges({ modalities }: { modalities: readonly string[] | null }) {
  const t = useTranslations('models');
  const label = useModalityLabel();
  if (!modalities?.length) return <span className="text-ink-muted">{t('missing')}</span>;
  return (
    <div className="flex flex-wrap gap-1.5">
      {modalities.map((modality) => (
        <Badge key={modality} className="px-2 py-0.5 text-xs">
          {label(modality)}
        </Badge>
      ))}
    </div>
  );
}

function useModelSummary() {
  const t = useTranslations('models');
  const label = useModalityLabel();
  const status = (value: boolean | null) =>
    value === null ? t('status.unknown') : t(value ? 'status.yes' : 'status.no');
  const author = (model: ModelCatalogEntry) => {
    const id = modelProvider(model);
    return id === null ? t('missing') : providerName(id);
  };
  const routing = (model: ModelCatalogEntry) => {
    const only = model.routing_only;
    if (only == null) return t('status.unknown');
    return only.length === 0 ? t('unrestricted') : only.map(providerName).join(', ');
  };
  const modalities = (values: string[] | null) =>
    values?.length ? values.map(label).join(', ') : t('missing');
  return { status, author, routing, modalities };
}

export function ModelDetailDialog({
  model,
  onClose,
  endpointInventory,
  endpointMetrics,
}: {
  model: ModelCatalogEntry;
  onClose: () => void;
  endpointInventory?: ModelEndpointInventory;
  endpointMetrics?: readonly OpenRouterEndpoint[] | null;
}) {
  const t = useTranslations('models');
  const format = useFormatter();
  const { status, author } = useModelSummary();
  const [copyResult, setCopyResult] = useState<'copied' | 'copyFailed' | null>(null);
  const fields = [
    [t('context'), formatTokens(model.context_length)],
    [t('maxOutput'), formatTokens(model.max_completion_tokens)],
    [t('release'), formatRelease(model.created)],
    [t('features.openWeights'), status(capabilityValue(model, 'openWeights'))],
  ];
  const estimate = model.cost_estimate;
  const cacheRead = model.observed_cache_read;
  const hasPercentiles =
    estimate != null &&
    [estimate.aggregate, ...Object.values(estimate.by_reasoning)].some(
      ({ status }) => status === 'available',
    );
  const rates = rateKeys
    .map((key) => ({ key, value: formatRate(model, key) }))
    .filter(({ value }) => value !== null);
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(model.id);
      setCopyResult('copied');
    } catch {
      setCopyResult('copyFailed');
    }
  };

  return (
    <Dialog
      open
      title={modelName(model)}
      onClose={onClose}
      className="fixed inset-y-0 right-0 left-auto m-0 h-dvh max-h-dvh w-[min(100%,32.5rem)] max-w-full rounded-none"
    >
      <div className="flex flex-wrap items-center gap-2">
        <code className="text-sm break-all text-ink-muted">{model.id}</code>
        <Button size="sm" variant="secondary" onClick={() => void copy()}>
          {t('copyId')}
        </Button>
        {copyResult !== null && (
          <span role="status" className="text-sm text-ink-muted">
            {t(copyResult)}
          </span>
        )}
      </div>
      {(model.deprecated || model.selectable === false) && (
        <div className="flex flex-wrap gap-2">
          {model.deprecated && <Badge>{t('status.deprecated')}</Badge>}
          {model.selectable === false && <Badge>{t('status.notSelectable')}</Badge>}
        </div>
      )}
      {model.description && (
        <p className="leading-relaxed wrap-break-word text-ink">{model.description}</p>
      )}
      <dl className="grid grid-cols-2 gap-3 border-t border-border pt-4 text-sm">
        {fields.map(([title, value]) => (
          <div key={title}>
            <dt className="text-ink-muted">{title}</dt>
            <dd className="font-medium">{value ?? t('missing')}</dd>
          </div>
        ))}
      </dl>
      <div className="space-y-3 border-t border-border pt-4 text-sm">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-medium">{t('input')}</span>
          <ModalityBadges modalities={modelInputs(model)} />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-medium">{t('output')}</span>
          <ModalityBadges modalities={modelOutputs(model)} />
        </div>
        <dl className="grid grid-cols-2 gap-2">
          {(['reasoning', 'tools', 'structured'] as const).map((capability) => (
            <div key={capability}>
              <dt className="text-ink-muted">{t(`features.${capability}`)}</dt>
              <dd>{status(capabilityValue(model, capability))}</dd>
            </div>
          ))}
        </dl>
      </div>
      {hasPercentiles && <ModelCostCard estimate={estimate} showPercentiles />}
      <section className="space-y-2 border-t border-border pt-4 text-sm">
        <h3 className="font-medium">{t('pricing')}</h3>
        {rates.length > 0 ? (
          <dl className="space-y-1">
            {rates.map(({ key, value }) => (
              <div key={key} className="flex justify-between gap-3">
                <dt className="text-ink-muted">{t(`rates.${key}`)}</dt>
                <dd className="font-medium tabular-nums">{value}</dd>
              </div>
            ))}
          </dl>
        ) : (
          <p className="text-ink-muted">{t('noPrices')}</p>
        )}
      </section>
      {cacheRead != null && (
        <section className="space-y-1 border-t border-border pt-4 text-sm">
          <h3 className="font-medium">{t('cacheRead.title')}</h3>
          <p className="font-medium tabular-nums">
            {cacheRead.percentage > 0 && cacheRead.percentage < 0.01
              ? t('cacheRead.belowMinimum', {
                  minimum: format.number(0.0001, { style: 'percent', maximumFractionDigits: 2 }),
                })
              : format.number(cacheRead.percentage / 100, {
                  style: 'percent',
                  maximumFractionDigits: 2,
                })}
          </p>
          <p className="text-ink-muted">
            {t('cacheRead.context', {
              count: cacheRead.measured_calls,
              days: cacheRead.window_days,
            })}
          </p>
        </section>
      )}
      <ModelProviderSection
        laboratory={author(model)}
        routingOnly={model.routing_only}
        endpointInventory={endpointInventory}
      />
      <ModelPerformance observed={model.observed_team_performance} endpoints={endpointMetrics} />
      <Button className="self-end" variant="secondary" onClick={onClose}>
        {t('close')}
      </Button>
    </Dialog>
  );
}

export function ModelComparisonDialog({
  models,
  onClose,
}: {
  models: readonly ModelCatalogEntry[];
  onClose: () => void;
}) {
  const t = useTranslations('models');
  const { status, author, routing, modalities } = useModelSummary();
  const rows: Array<[string, (model: ModelCatalogEntry) => string | null]> = [
    [t('laboratory'), author],
    [t('context'), (model) => formatTokens(model.context_length)],
    [t('maxOutput'), (model) => formatTokens(model.max_completion_tokens)],
    [t('input'), (model) => modalities(modelInputs(model))],
    [t('output'), (model) => modalities(modelOutputs(model))],
    ...(['reasoning', 'tools', 'structured', 'openWeights'] as const).map(
      (capability): [string, (model: ModelCatalogEntry) => string] => [
        t(`features.${capability}`),
        (model) => status(capabilityValue(model, capability)),
      ],
    ),
    ...rateKeys.map((key): [string, (model: ModelCatalogEntry) => string | null] => [
      `${t(`rates.${key}`)} · ${t('rateUnit')}`,
      (model) => formatRate(model, key),
    ]),
    [t('routing'), routing],
  ];

  return (
    <Dialog
      open
      title={t('compareTitle')}
      onClose={onClose}
      className="w-[min(61rem,calc(100%_-_1rem))]"
    >
      <div
        className="max-w-full overflow-x-auto"
        role="region"
        aria-label={t('compareTitle')}
        tabIndex={0}
      >
        <table className="w-full min-w-[32rem] text-left text-sm">
          <thead className="bg-surface-muted">
            <tr>
              <th scope="col" className="p-3">
                {t('comparisonMetric')}
              </th>
              {models.map((model) => (
                <th key={model.id} scope="col" className="p-3">
                  {modelName(model)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map(([title, value]) => (
              <tr key={title} className="border-b border-border align-top">
                <th scope="row" className="px-3 py-2 font-medium">
                  {title}
                </th>
                {models.map((model) => (
                  <td key={model.id} className="px-3 py-2">
                    {value(model) ?? t('missing')}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <Button className="self-end" variant="secondary" onClick={onClose}>
        {t('close')}
      </Button>
    </Dialog>
  );
}
