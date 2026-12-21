'use client';

import Link from 'next/link';
import { ArrowUpRight } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { ActivityMoney } from '@/components/activity/activity-summary-view';
import type { ActivityMetric } from '@/lib/activity/analytics';
import { summarizeActivity } from '@/lib/activity/summary';
import type { UsageReportDay } from '@/lib/overview/schemas';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

export function ActivityUsageHighlights({
  days,
  exploreHref,
}: {
  days: readonly UsageReportDay[];
  exploreHref: (metric: ActivityMetric) => string;
}) {
  const t = useTranslations('activity');
  const summary = summarizeActivity(days);
  const values = {
    spend: <ActivityMoney lines={summary.spend} emptyLabel={t('noCost')} />,
    invocations: summary.invocations.toLocaleString('it-IT'),
    turns: summary.turns.toLocaleString('it-IT'),
  };
  return (
    <section aria-label={t('usageHighlights')} className="grid gap-3 md:grid-cols-3">
      {(['spend', 'invocations', 'turns'] as const).map((metric) => (
        <Link
          key={metric}
          href={exploreHref(metric)}
          onClick={guardNavigationClick}
          aria-label={t('exploreMetric', { metric: t(metric) })}
          className="flex min-w-0 flex-col gap-2 rounded-xl border border-border bg-surface px-5 py-4 hover:border-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
        >
          <span className="flex items-center justify-between gap-2 text-sm text-ink-muted">
            {t(metric)}
            <ArrowUpRight aria-hidden="true" className="size-4 shrink-0 text-accent" />
          </span>
          <div className="text-2xl font-semibold tabular-nums">{values[metric]}</div>
          <span className="text-xs text-ink-muted">
            {t(
              metric === 'spend'
                ? 'spendHint'
                : metric === 'invocations'
                  ? 'invocationsHint'
                  : 'turnsHint',
            )}
          </span>
        </Link>
      ))}
    </section>
  );
}
