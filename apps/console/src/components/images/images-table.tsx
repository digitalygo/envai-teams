'use client';

import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { ImagesStatusBadge } from '@/components/images/images-status-badge';
import { Button } from '@/components/ui/button';
import { formatUtcDateTime } from '@/lib/format-date';
import { displayStatusForRow, formatDurationMs, formatHistoryCost } from '@/lib/images/filters';
import type { ImageHistoryRow } from '@/lib/images/schemas';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { useProjectContext } from '@/lib/tenancy/project-context';

type ImagesTableProps = {
  rows: readonly ImageHistoryRow[];
  nowMs: number;
  pageNumber: number;
  hasPreviousPage: boolean;
  hasNextPage: boolean;
  onPreviousPage: () => void;
  onNextPage: () => void;
  onSelectRow: (row: ImageHistoryRow, opener: HTMLElement | null) => void;
};

export function ImagesTable({
  rows,
  nowMs,
  pageNumber,
  hasPreviousPage,
  hasNextPage,
  onPreviousPage,
  onNextPage,
  onSelectRow,
}: ImagesTableProps) {
  const t = useTranslations('images');
  const { hrefFor } = useProjectContext();

  return (
    <div className="space-y-4">
      <div className="overflow-x-auto rounded-xl border border-border bg-surface">
        <table className="w-full min-w-[54rem] border-collapse text-left text-sm">
          <caption className="sr-only">{t('table.caption')}</caption>
          <thead>
            <tr className="border-b border-border text-xs font-medium text-ink-muted">
              <th scope="col" className="px-4 py-3">
                {t('table.status')}
              </th>
              <th scope="col" className="px-4 py-3">
                {t('table.id')}
              </th>
              <th scope="col" className="px-4 py-3">
                {t('table.model')}
              </th>
              <th scope="col" className="px-4 py-3">
                {t('table.provider')}
              </th>
              <th scope="col" className="px-4 py-3">
                {t('table.origin')}
              </th>
              <th scope="col" className="px-4 py-3">
                {t('table.createdAt')}
              </th>
              <th scope="col" className="px-4 py-3 text-right">
                {t('table.queueMs')}
              </th>
              <th scope="col" className="px-4 py-3 text-right">
                {t('table.runMs')}
              </th>
              <th scope="col" className="px-4 py-3 text-right">
                {t('table.totalMs')}
              </th>
              <th scope="col" className="px-4 py-3 text-right">
                {t('table.cost')}
              </th>
            </tr>
          </thead>
          <tbody className="divide-y divide-border">
            {rows.map((row) => {
              const displayStatus = displayStatusForRow(row, nowMs);
              return (
                <tr key={row.id} className="transition-colors hover:bg-surface-muted/60">
                  <td className="px-4 py-3 align-middle">
                    <ImagesStatusBadge status={displayStatus} />
                  </td>
                  <td className="px-4 py-3 align-middle">
                    <button
                      type="button"
                      aria-label={t('table.openDetails', { id: row.id })}
                      onClick={(event) => onSelectRow(row, event.currentTarget)}
                      className="rounded-md px-1 py-0.5 font-mono text-xs text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                    >
                      {row.id}
                    </button>
                  </td>
                  <td className="px-4 py-3 align-middle font-mono text-xs">
                    {row.model.trim() !== '' ? (
                      <Link
                        href={hrefFor('/images/generate', { model: row.model })}
                        onClick={guardNavigationClick}
                        aria-label={t('table.generateWithModel', { model: row.model })}
                        className="rounded-md px-1 py-0.5 text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
                      >
                        {row.model}
                      </Link>
                    ) : (
                      '—'
                    )}
                  </td>
                  <td className="px-4 py-3 align-middle text-xs text-ink-muted">
                    {row.provider ?? '—'}
                  </td>
                  <td className="px-4 py-3 align-middle text-xs text-ink-muted">
                    {t('table.originNotRecorded')}
                  </td>
                  <td className="px-4 py-3 align-middle text-xs tabular-nums text-ink-muted">
                    {formatUtcDateTime(row.created_at) ?? row.created_at}
                  </td>
                  <td className="px-4 py-3 text-right align-middle text-xs tabular-nums text-ink-muted">
                    {formatDurationMs(row.queue_ms)}
                  </td>
                  <td className="px-4 py-3 text-right align-middle text-xs tabular-nums text-ink-muted">
                    {formatDurationMs(row.run_ms)}
                  </td>
                  <td className="px-4 py-3 text-right align-middle text-xs tabular-nums">
                    {formatDurationMs(row.total_ms)}
                  </td>
                  <td className="px-4 py-3 text-right align-middle text-xs tabular-nums">
                    {formatHistoryCost(row.cost, row.expires_at, nowMs)}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {(hasPreviousPage || hasNextPage) && (
        <div className="flex items-center justify-between gap-4">
          <Button
            variant="secondary"
            size="sm"
            disabled={!hasPreviousPage}
            onClick={onPreviousPage}
          >
            <ChevronLeft aria-hidden="true" className="size-4" />
            {t('table.previousPage')}
          </Button>
          <span className="text-xs text-ink-muted tabular-nums">
            {t('table.pageIndicator', { page: pageNumber })}
          </span>
          <Button variant="secondary" size="sm" disabled={!hasNextPage} onClick={onNextPage}>
            {t('table.nextPage')}
            <ChevronRight aria-hidden="true" className="size-4" />
          </Button>
        </div>
      )}
    </div>
  );
}
