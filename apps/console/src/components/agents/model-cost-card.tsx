'use client';

import { useTranslations } from 'next-intl';
import { useId, useState } from 'react';
import { Badge } from '@/components/ui/badge';
import { Field } from '@/components/ui/field';
import { Select } from '@/components/ui/select';
import type { ModelCostEstimate } from '@/lib/agents/schemas';
import { formatMoney } from '@/lib/billing/money';

const reasoningLevels = [
  'default',
  'none',
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
] as const;

export function ModelCostCard({ estimate }: { estimate: ModelCostEstimate | null }) {
  const t = useTranslations('agents.modelCost');
  const id = useId();
  const [selectedLevel, setSelectedLevel] = useState('');
  const entries = Object.entries(estimate?.by_reasoning ?? {});
  const knownEntries = reasoningLevels.flatMap((level) =>
    entries.some(([name]) => name === level) ? [{ level, label: t(`levels.${level}`) }] : [],
  );
  const otherEntries = entries
    .filter(([level]) => !reasoningLevels.some((known) => known === level))
    .map(([level]) => ({ level, label: level }));
  const options = [...knownEntries, ...otherEntries];
  const selected = entries.find(([level]) => level === selectedLevel);
  const summary = selected?.[1] ?? estimate?.aggregate;

  return (
    <section
      aria-labelledby={`${id}-heading`}
      className="min-w-0 space-y-3 rounded-lg border border-border bg-surface px-4 py-3"
    >
      <div>
        <h3 id={`${id}-heading`} className="text-sm font-semibold text-ink">
          {t('title')}
        </h3>
        <p className="text-sm text-ink-muted">{t('description')}</p>
      </div>
      {options.length > 0 && (
        <Field id={`${id}-reasoning`} label={t('scope')}>
          {(control) => (
            <Select
              {...control}
              value={selected?.[0] ?? ''}
              onChange={(event) => setSelectedLevel(event.target.value)}
            >
              <option value="">{t('aggregate')}</option>
              {options.map(({ level, label }) => (
                <option key={level} value={level}>
                  {label}
                </option>
              ))}
            </Select>
          )}
        </Field>
      )}
      <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
        {summary === undefined ? (
          <span className="text-ink-muted">{t('unavailable')}</span>
        ) : summary.status === 'insufficient_data' ? (
          <span className="text-ink-muted">{t('insufficientData')}</span>
        ) : (
          <>
            <span className="break-words text-ink">
              {t('range', { min: formatMoney(summary.p25), max: formatMoney(summary.p75) })}
            </span>
            <Badge>{t(`bands.${summary.band}`)}</Badge>
          </>
        )}
      </div>
    </section>
  );
}
