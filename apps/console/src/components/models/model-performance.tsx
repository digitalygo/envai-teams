'use client';

import { useId } from 'react';
import { useFormatter, useTranslations } from 'next-intl';
import type { ModelCatalogEntry } from '@/lib/agents/schemas';
import type { OpenRouterEndpoint } from '@/lib/models/endpoints';

export function ModelPerformance({
  observed,
  endpoints,
}: {
  observed: ModelCatalogEntry['observed_team_performance'];
  endpoints: readonly OpenRouterEndpoint[] | null | undefined;
}) {
  const titleId = useId();
  const t = useTranslations('models.performance');
  const f = useFormatter();
  const measured = endpoints?.filter(
    (entry) =>
      entry.latency_p50_seconds !== null ||
      entry.throughput_p50_tokens_per_second !== null ||
      entry.uptime_percentage !== null,
  );
  if (observed == null && !measured?.length) return null;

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
      {!!measured?.length && (
        <div className="space-y-2">
          <h4 className="font-medium">{t('openRouterTitle')}</h4>
          <p className="text-xs text-ink-muted">{t('openRouterContext')}</p>
          <ul className="divide-y divide-border rounded-lg border border-border">
            {measured.map((entry) => (
              <li key={entry.tag} className="space-y-2 p-3">
                <p className="font-medium wrap-anywhere">
                  {entry.provider_name} <code className="text-xs text-ink-muted">{entry.tag}</code>
                </p>
                <dl className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                  {entry.latency_p50_seconds !== null && (
                    <div>
                      <dt className="text-ink-muted">{t('ttft')}</dt>
                      <dd className="tabular-nums">{seconds(entry.latency_p50_seconds)}</dd>
                    </div>
                  )}
                  {entry.throughput_p50_tokens_per_second !== null && (
                    <div>
                      <dt className="text-ink-muted">{t('throughput')}</dt>
                      <dd className="tabular-nums">
                        {t('tokensPerSecond', {
                          value: f.number(entry.throughput_p50_tokens_per_second, {
                            maximumFractionDigits: 1,
                          }),
                        })}
                      </dd>
                    </div>
                  )}
                  {entry.uptime_percentage !== null && (
                    <div>
                      <dt className="text-ink-muted">{t('uptime')}</dt>
                      <dd className="tabular-nums">
                        {f.number(entry.uptime_percentage / 100, {
                          style: 'percent',
                          maximumFractionDigits: 2,
                        })}
                      </dd>
                    </div>
                  )}
                </dl>
              </li>
            ))}
          </ul>
        </div>
      )}
    </section>
  );
}
