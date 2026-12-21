'use client';

import { useId } from 'react';
import { useFormatter, useTranslations } from 'next-intl';
import type { ModelCatalogEntry } from '@/lib/agents/schemas';

export function ModelPerformance({
  observed,
  availability,
}: {
  observed: ModelCatalogEntry['observed_team_performance'];
  availability: ModelCatalogEntry['observed_team_availability'];
}) {
  const titleId = useId();
  const t = useTranslations('models.performance');
  const f = useFormatter();
  const seconds = (value: number) =>
    t('seconds', { value: f.number(value, { maximumFractionDigits: 3 }) });

  return (
    <section aria-labelledby={titleId} className="space-y-4 border-t border-border pt-4 text-sm">
      <h3 id={titleId} className="font-medium">
        {t('title')}
      </h3>
      {observed != null && (
        <div className="space-y-2">
          <h4 className="font-medium">{t('teamsTitle')}</h4>
          <p className="text-xs text-ink-muted">
            {t('teamsContext', { count: observed.measured_turns, days: observed.window_days })}
          </p>
          <dl className="grid grid-cols-2 gap-3">
            <div>
              <dt className="text-ink-muted">{t('turnP50')}</dt>
              <dd className="tabular-nums">{seconds(observed.duration_p50_ms / 1000)}</dd>
            </div>
            <div>
              <dt className="text-ink-muted">{t('turnP95')}</dt>
              <dd className="tabular-nums">{seconds(observed.duration_p95_ms / 1000)}</dd>
            </div>
          </dl>
        </div>
      )}
      <div className="space-y-2">
        <h4 className="font-medium">{t('availabilityTitle')}</h4>
        {availability == null ? (
          <p className="text-ink-muted">{t('availabilityNoData')}</p>
        ) : (
          <>
            <p className="font-medium tabular-nums">
              {f.number(availability.percentage / 100, {
                style: 'percent',
                maximumFractionDigits: 2,
              })}
            </p>
            <p className="text-xs text-ink-muted">
              {t('availabilityContext', {
                successful: availability.successful_calls,
                measured: availability.measured_calls,
                days: availability.window_days,
              })}
            </p>
            <p className="text-xs text-ink-muted">{t('availabilityNote')}</p>
          </>
        )}
      </div>
    </section>
  );
}
