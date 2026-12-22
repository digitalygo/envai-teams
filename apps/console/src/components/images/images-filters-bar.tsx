'use client';

import { RefreshCw, RotateCcw } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useMemo } from 'react';
import { ModelSelect, type ModelSelectChoice } from '@/components/agents/model-select';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import {
  emptyImageHistoryFilters,
  validateImageDateRange,
  type ImageHistoryFilters,
} from '@/lib/images/filters';
import type { ImageStatusFilter, ModelCatalogEntry } from '@/lib/images/schemas';

type ImagesFiltersBarProps = {
  filters: ImageHistoryFilters;
  models: readonly ModelCatalogEntry[];
  isFetching: boolean;
  onChange: (next: ImageHistoryFilters) => void;
  onRefresh: () => void;
};

export function ImagesFiltersBar({
  filters,
  models,
  isFetching,
  onChange,
  onRefresh,
}: ImagesFiltersBarProps) {
  const t = useTranslations('images');

  const modelOptions: ModelSelectChoice[] = useMemo(() => {
    const base: ModelSelectChoice[] = [
      { id: '', label: t('filters.modelAll'), deprecated: false },
      ...models.map((entry) => ({
        id: entry.model,
        label: entry.model,
        deprecated: false,
      })),
    ];
    if (filters.model !== '' && !base.some((option) => option.id === filters.model)) {
      base.push({
        id: filters.model,
        label: filters.model,
        deprecated: true,
      });
    }
    return base;
  }, [filters.model, models, t]);

  const dateRangeValid = validateImageDateRange(filters.createdAfter, filters.createdBefore);

  const hasActiveFilters =
    filters.status !== '' ||
    filters.model !== '' ||
    filters.createdAfter !== '' ||
    filters.createdBefore !== '';

  return (
    <section aria-label={t('title')} className="rounded-xl border border-border bg-surface p-4">
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Field id="images-filter-status" label={t('filters.statusLabel')}>
          {(control) => (
            <Select
              {...control}
              value={filters.status}
              onChange={(event) =>
                onChange({
                  ...filters,
                  status: event.target.value as ImageStatusFilter | '',
                })
              }
            >
              <option value="">{t('filters.statusAll')}</option>
              <option value="in_progress">{t('filters.statusInProgress')}</option>
              <option value="succeeded">{t('filters.statusSucceeded')}</option>
              <option value="failed">{t('filters.statusFailed')}</option>
              <option value="cancelled">{t('filters.statusCancelled')}</option>
              <option value="expired_without_result">
                {t('filters.statusExpiredWithoutResult')}
              </option>
              <option value="accepted">{t('filters.statusAccepted')}</option>
              <option value="submitted">{t('filters.statusSubmitted')}</option>
              <option value="queued">{t('filters.statusQueued')}</option>
              <option value="processing">{t('filters.statusProcessing')}</option>
            </Select>
          )}
        </Field>

        <ModelSelect
          id="images-filter-model"
          label={t('filters.modelLabel')}
          value={filters.model}
          options={modelOptions}
          searchPlaceholder={t('filters.modelSearchPlaceholder')}
          emptyLabel={t('filters.modelEmpty')}
          allowCustomValue
          formatCustomLabel={(query) => t('filters.modelUseCustom', { model: query })}
          onChange={(model) => onChange({ ...filters, model })}
        />

        <Field
          id="images-filter-after"
          label={t('filters.createdAfterLabel')}
          error={!dateRangeValid ? t('filters.invalidDateRange') : undefined}
        >
          {(control) => (
            <Input
              {...control}
              type="date"
              value={filters.createdAfter}
              onChange={(event) => onChange({ ...filters, createdAfter: event.target.value })}
            />
          )}
        </Field>

        <Field
          id="images-filter-before"
          label={t('filters.createdBeforeLabel')}
          error={!dateRangeValid ? t('filters.invalidDateRangeHint') : undefined}
        >
          {(control) => (
            <Input
              {...control}
              type="date"
              value={filters.createdBefore}
              onChange={(event) => onChange({ ...filters, createdBefore: event.target.value })}
            />
          )}
        </Field>
      </div>

      <div className="mt-4 flex flex-wrap items-center justify-end gap-2">
        {hasActiveFilters && (
          <Button variant="ghost" size="sm" onClick={() => onChange(emptyImageHistoryFilters())}>
            <RotateCcw aria-hidden="true" className="size-4" />
            {t('filters.reset')}
          </Button>
        )}
        <Button variant="secondary" size="sm" disabled={isFetching} onClick={onRefresh}>
          <RefreshCw aria-hidden="true" className={isFetching ? 'size-4 animate-spin' : 'size-4'} />
          {t('filters.refresh')}
        </Button>
      </div>
    </section>
  );
}
