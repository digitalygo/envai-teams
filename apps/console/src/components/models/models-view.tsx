'use client';

import { useQuery } from '@tanstack/react-query';
import { Info, RefreshCw } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ModelComparisonDialog,
  ModelDetailDialog,
  useModalityLabel,
} from '@/components/models/model-dialogs';
import { ModelFilters } from '@/components/models/model-filters';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import type { ModelCatalog, ModelCatalogEntry } from '@/lib/agents/schemas';
import { agentModelsQueryKey, listLlmModels } from '@/lib/agents/service';
import type { ApiError } from '@/lib/api/errors';
import {
  emptyFilters,
  filterDirectory,
  formatRate,
  formatTokens,
  listProviders,
  modelInputs,
  modelName,
  toggleValue,
  type DirectoryFilters,
} from '@/lib/models/directory';
import { canListModelEndpoints, listModelEndpoints } from '@/lib/models/endpoints';
import { useProjectContext } from '@/lib/tenancy/project-context';

const batchSize = 12;
const maxComparison = 3;

type ModelRowProps = {
  model: ModelCatalogEntry;
  checked: boolean;
  canAdd: boolean;
  onSelect: () => void;
  onDetail: () => void;
};

function RowControls({ model, checked, canAdd, onSelect, onDetail }: ModelRowProps) {
  const t = useTranslations('models');
  return (
    <>
      <input
        type="checkbox"
        className="size-4 accent-accent-fill"
        checked={checked}
        disabled={!checked && !canAdd}
        aria-label={t('select', { model: modelName(model) })}
        onChange={onSelect}
      />
      <Button
        className="shrink-0 px-2"
        variant="ghost"
        size="sm"
        aria-label={t('details', { model: modelName(model) })}
        onClick={onDetail}
      >
        <Info aria-hidden="true" className="size-4" />
      </Button>
    </>
  );
}

function ModelIdentity({ model, onDetail }: Pick<ModelRowProps, 'model' | 'onDetail'>) {
  const t = useTranslations('models');
  return (
    <div className="min-w-0">
      <button
        type="button"
        className="text-left font-semibold wrap-break-word hover:underline"
        onClick={onDetail}
      >
        {modelName(model)}
      </button>
      <code className="block text-xs break-all text-ink-muted">{model.id}</code>
      {model.deprecated && (
        <Badge className="mt-1 px-2 py-0 text-xs">{t('status.deprecated')}</Badge>
      )}
    </div>
  );
}

function ModelInput({ model }: { model: ModelCatalogEntry }) {
  const t = useTranslations('models');
  const label = useModalityLabel();
  const inputs = modelInputs(model) ?? [];
  if (inputs.length === 0) return <span className="text-ink-muted">{t('missing')}</span>;
  return (
    <div className="flex flex-wrap gap-1">
      {inputs.slice(0, 2).map((input) => (
        <Badge key={input} className="px-2 py-0.5 text-xs">
          {label(input)}
        </Badge>
      ))}
      {inputs.length > 2 && (
        <Badge
          className="px-2 py-0.5 text-xs"
          title={t('otherModalities', { modalities: inputs.slice(2).map(label).join(', ') })}
        >
          +{inputs.length - 2}
        </Badge>
      )}
    </div>
  );
}

function ModelRow(props: ModelRowProps) {
  const t = useTranslations('models');
  const { model, onDetail } = props;
  const [context, input, output] = [
    formatTokens(model.context_length, true),
    formatRate(model, 'prompt'),
    formatRate(model, 'completion'),
  ].map((text) => text ?? t('missing'));

  return (
    <tr className="border-t border-border align-middle hover:bg-surface-muted/40">
      <td className="w-19 p-3">
        <div className="flex items-center gap-1.5">
          <RowControls {...props} />
        </div>
      </td>
      <td className="p-3">
        <ModelIdentity model={model} onDetail={onDetail} />
      </td>
      <td className="p-3">
        <ModelInput model={model} />
      </td>
      <td
        className="p-3 whitespace-nowrap tabular-nums"
        title={formatTokens(model.context_length) ?? undefined}
      >
        {context}
      </td>
      <td className="p-3 text-right tabular-nums">{input}</td>
      <td className="p-3 text-right tabular-nums">{output}</td>
    </tr>
  );
}

function ModelCard(props: ModelRowProps) {
  const t = useTranslations('models');
  const { model, onDetail } = props;
  const stats = [
    [t('context'), formatTokens(model.context_length, true)],
    [t('rates.prompt'), formatRate(model, 'prompt')],
    [t('rates.completion'), formatRate(model, 'completion')],
  ];
  return (
    <li className="space-y-2 border-t border-border p-3">
      <div className="flex items-start justify-between gap-2">
        <ModelIdentity model={model} onDetail={onDetail} />
        <div className="flex shrink-0 items-center gap-1">
          <RowControls {...props} />
        </div>
      </div>
      <ModelInput model={model} />
      <dl className="grid grid-cols-3 gap-1.5 text-sm">
        {stats.map(([label, value]) => (
          <div key={label}>
            <dt className="text-xs text-ink-muted">{label}</dt>
            <dd className="font-medium tabular-nums">{value ?? t('missing')}</dd>
          </div>
        ))}
      </dl>
    </li>
  );
}

export function ModelDirectory({
  entries,
  projectId,
}: {
  entries: readonly ModelCatalogEntry[];
  projectId?: string;
}) {
  const t = useTranslations('models');
  const [filters, setFilters] = useState(emptyFilters);
  const [limit, setLimit] = useState(batchSize);
  const [selected, setSelected] = useState<readonly string[]>([]);
  const [detailId, setDetailId] = useState<string | null>(null);
  const [comparing, setComparing] = useState(false);
  const sentinel = useRef<HTMLDivElement>(null);

  const providers = useMemo(() => listProviders(entries), [entries]);
  const filtered = useMemo(() => filterDirectory(entries, filters), [entries, filters]);
  const visible = filtered.slice(0, limit);
  const hasMore = limit < filtered.length;
  const detail = entries.find((entry) => entry.id === detailId);
  const compared = selected.flatMap((id) => entries.find((entry) => entry.id === id) ?? []);
  const changed = Boolean(
    filters.query ||
    filters.providers.length ||
    filters.capabilities.length ||
    filters.order !== emptyFilters.order,
  );

  useEffect(() => {
    const target = sentinel.current;
    if (target === null || !hasMore || typeof IntersectionObserver === 'undefined') return;
    let active = true;
    const observer = new IntersectionObserver(
      (entries) => {
        if (active && entries.some((entry) => entry.isIntersecting)) {
          observer.disconnect();
          active = false;
          setLimit((current) => current + batchSize);
        }
      },
      { rootMargin: '0px 0px 160px 0px' },
    );
    observer.observe(target);
    return () => {
      active = false;
      observer.disconnect();
    };
  }, [hasMore, limit, filters]);

  const updateFilters = (next: DirectoryFilters) => {
    setFilters(next);
    setLimit(batchSize);
  };

  const endpointQuery = useQuery({
    queryKey: ['model-endpoint-inventory', projectId, detail?.id],
    enabled: projectId !== undefined && detail !== undefined && canListModelEndpoints(detail.id),
    queryFn: ({ signal }) => listModelEndpoints(detail?.id ?? '', projectId ?? '', signal),
    staleTime: 120_000,
    retry: false,
  });

  const rowProps = (model: ModelCatalogEntry): ModelRowProps => ({
    model,
    checked: selected.includes(model.id),
    canAdd: compared.length < maxComparison,
    onSelect: () =>
      setSelected((current) =>
        toggleValue(
          current.filter((id) => entries.some((entry) => entry.id === id)),
          model.id,
          maxComparison,
        ),
      ),
    onDetail: () => setDetailId(model.id),
  });

  return (
    <section
      className="overflow-hidden rounded-lg border border-border bg-surface"
      aria-label={t('list')}
    >
      <ModelFilters filters={filters} providers={providers} onChange={updateFilters} />
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <strong aria-live="polite" className="text-sm">
            {t('count', { count: filtered.length })}
          </strong>
          {changed && (
            <Button variant="ghost" size="sm" onClick={() => updateFilters(emptyFilters)}>
              {t('reset')}
            </Button>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {compared.length > 0 && (
            <Button size="sm" variant="ghost" onClick={() => setSelected([])}>
              {t('clearSelection')}
            </Button>
          )}
          <Button
            size="sm"
            disabled={compared.length < 2}
            title={t('compareHelp')}
            onClick={() => setComparing(true)}
          >
            {compared.length > 0 ? t('compareCount', { count: compared.length }) : t('compare')}
          </Button>
        </div>
      </div>
      <p className="px-4 pb-3 text-sm text-ink-muted">{t('catalogPriceNote')}</p>
      {visible.length > 0 ? (
        <>
          <div className="hidden overflow-x-auto md:block">
            <table className="w-full min-w-[37rem] border-collapse text-left text-sm">
              <thead className="bg-surface-muted">
                <tr>
                  <th scope="col" className="p-3">
                    <span className="sr-only">{t('comparisonMetric')}</span>
                  </th>
                  <th scope="col" className="p-3">
                    {t('model')}
                  </th>
                  <th scope="col" className="p-3">
                    {t('input')}
                  </th>
                  <th scope="col" className="p-3">
                    {t('context')}
                  </th>
                  {(['prompt', 'completion'] as const).map((key) => (
                    <th scope="col" key={key} className="p-3 text-right">
                      {t(`rates.${key}`)}
                      <span className="block text-xs font-normal text-ink-muted">
                        {t('rateUnit')}
                      </span>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {visible.map((model) => (
                  <ModelRow key={model.id} {...rowProps(model)} />
                ))}
              </tbody>
            </table>
          </div>
          <ul className="md:hidden" aria-label={t('list')}>
            {visible.map((model) => (
              <ModelCard key={model.id} {...rowProps(model)} />
            ))}
          </ul>
          <div className="flex items-center gap-3 border-t border-border p-4 text-sm text-ink-muted">
            <span role="status">
              {t('shown', { visible: visible.length, total: filtered.length })}
            </span>
            {hasMore && (
              <Button
                size="sm"
                variant="secondary"
                className="sr-only focus:not-sr-only"
                onClick={() => setLimit((current) => current + batchSize)}
              >
                {t('more')}
              </Button>
            )}
          </div>
          {hasMore && <div ref={sentinel} aria-hidden="true" className="h-px" />}
        </>
      ) : (
        <div className="border-t border-border p-4">
          <ResourceState
            variant="empty"
            title={t(changed ? 'noMatches' : 'empty')}
            description={changed ? t('noMatchesHelp') : undefined}
          />
        </div>
      )}
      {detail !== undefined && (
        <ModelDetailDialog
          key={detail.id}
          model={detail}
          onClose={() => setDetailId(null)}
          endpointInventory={
            endpointQuery.data != null
              ? { status: 'available', endpoints: endpointQuery.data }
              : { status: endpointQuery.isFetching ? 'loading' : 'unavailable' }
          }
          endpointMetrics={endpointQuery.data}
        />
      )}
      {comparing && compared.length >= 2 && (
        <ModelComparisonDialog models={compared} onClose={() => setComparing(false)} />
      )}
    </section>
  );
}

export function ModelsView() {
  const t = useTranslations('models');
  const { scope } = useProjectContext();
  const query = useQuery<ModelCatalog, ApiError>({
    queryKey: scope === null ? ['models', 'view-idle'] : agentModelsQueryKey(scope),
    queryFn: ({ signal }) => listLlmModels({ projectId: scope?.projectId ?? '', signal }),
    enabled: scope !== null,
  });
  if (scope === null) return null;

  return (
    <section className="min-w-0 space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-2">
          <h1 className="text-2xl font-semibold tracking-tight sm:text-3xl">{t('title')}</h1>
          <p className="text-sm text-ink-muted">{t('description')}</p>
        </div>
        <Button
          variant="secondary"
          size="sm"
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          <RefreshCw aria-hidden="true" className="size-4" />
          {t('refresh')}
        </Button>
      </div>
      {query.data ? (
        <>
          {query.isError && (
            <p role="status" className="text-sm text-ink-muted">
              {t('refreshError')}
            </p>
          )}
          <ModelDirectory
            key={scope.projectId}
            entries={query.data.data}
            projectId={scope.projectId}
          />
        </>
      ) : query.isError ? (
        <ResourceErrorState error={query.error} onRetry={() => void query.refetch()} />
      ) : (
        <ResourceState variant="loading" title={t('loading')} />
      )}
    </section>
  );
}
