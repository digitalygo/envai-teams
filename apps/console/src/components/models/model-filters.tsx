'use client';

import { useTranslations } from 'next-intl';
import { Search } from 'lucide-react';
import type { ReactNode } from 'react';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import {
  capabilities,
  modelOrders,
  providerName,
  toggleValue,
  type DirectoryFilters,
  type ModelOrder,
} from '@/lib/models/directory';

type FilterCheckboxProps = {
  checked: boolean;
  onChange: () => void;
  children: ReactNode;
};

function FilterCheckbox({ checked, onChange, children }: FilterCheckboxProps) {
  return (
    <label className="inline-flex min-h-9 cursor-pointer items-center gap-2 rounded-lg border border-border px-3 py-1 text-sm hover:bg-surface-muted has-checked:border-accent has-checked:bg-accent-soft">
      <input
        type="checkbox"
        className="size-4 shrink-0 accent-accent-fill"
        checked={checked}
        onChange={onChange}
      />
      {children}
    </label>
  );
}

export function ModelFilters({
  filters,
  providers,
  onChange,
}: {
  filters: DirectoryFilters;
  providers: readonly string[];
  onChange: (filters: DirectoryFilters) => void;
}) {
  const t = useTranslations('models');
  return (
    <div className="space-y-4 border-b border-border p-4">
      <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(11rem,auto)]">
        <label className="grid min-w-0 gap-1 text-sm font-medium">
          {t('search')}
          <span className="relative block">
            <Search aria-hidden="true" className="absolute top-3 left-3 size-5 text-ink-muted" />
            <Input
              type="search"
              className="w-full pl-10"
              placeholder={t('searchPlaceholder')}
              value={filters.query}
              onChange={(event) => onChange({ ...filters, query: event.target.value })}
            />
          </span>
        </label>
        <label className="grid min-w-0 gap-1 text-sm font-medium">
          {t('order')}
          <Select
            value={filters.order}
            onChange={(event) => onChange({ ...filters, order: event.target.value as ModelOrder })}
          >
            {modelOrders.map((order) => (
              <option key={order} value={order}>
                {t(`orders.${order}`)}
              </option>
            ))}
          </Select>
        </label>
      </div>
      <fieldset className="min-w-0">
        <legend className="mb-2 text-sm font-medium">{t('capabilities')}</legend>
        <div className="flex flex-wrap gap-2">
          {capabilities.map((capability) => (
            <FilterCheckbox
              key={capability}
              checked={filters.capabilities.includes(capability)}
              onChange={() =>
                onChange({
                  ...filters,
                  capabilities: toggleValue(filters.capabilities, capability),
                })
              }
            >
              {t(`features.${capability}`)}
            </FilterCheckbox>
          ))}
        </div>
        <p className="mt-2 text-sm text-ink-muted">{t('capabilitiesHelp')}</p>
      </fieldset>
      {providers.length > 0 && (
        <details>
          <summary className="w-fit cursor-pointer text-sm font-medium">
            {t('providers')}
            {filters.providers.length > 0 ? ` (${filters.providers.length})` : ''}
          </summary>
          <div className="mt-2 flex flex-wrap gap-2" role="group" aria-label={t('providers')}>
            {providers.map((provider) => (
              <FilterCheckbox
                key={provider}
                checked={filters.providers.includes(provider)}
                onChange={() =>
                  onChange({ ...filters, providers: toggleValue(filters.providers, provider) })
                }
              >
                {providerName(provider)}
              </FilterCheckbox>
            ))}
          </div>
        </details>
      )}
    </div>
  );
}
