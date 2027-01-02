'use client';

import { ChevronRight, ListFilter } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useId, useState } from 'react';
import { ActivityEventDetails } from '@/components/activity/activity-event-details';
import { activityEventMetadata } from '@/components/activity/activity-event-metadata';
import { formatUtcDateTime } from '@/lib/format-date';
import type { ProjectLogEntry } from '@/lib/overview/schemas';

export function ActivityEventsTable({ entries }: { entries: ProjectLogEntry[] }) {
  const t = useTranslations('activity');
  const events = useTranslations('events');
  const hintId = useId();
  const [selection, setSelection] = useState<{ id: string; opener: HTMLElement } | null>(null);
  const selectedIndex = entries.findIndex((entry) => entry.id === selection?.id);
  const selectedEntry = entries[selectedIndex];

  if (selection !== null && selectedEntry === undefined) setSelection(null);

  function selectAdjacent(index: number) {
    const entry = entries[index];
    if (selection !== null && entry !== undefined) setSelection({ ...selection, id: entry.id });
  }

  return (
    <>
      <div className="overflow-hidden rounded-xl border border-border bg-surface">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3">
          <p className="flex items-center gap-2 text-sm font-medium">
            <ListFilter aria-hidden="true" className="size-4 text-ink-muted" />
            {t('eventList')}
          </p>
          <p id={hintId} className="text-xs text-ink-muted">
            {events('tableHint')}
          </p>
        </div>
        <div className="overflow-x-auto">
          <table
            aria-label={t('eventList')}
            className="w-full min-w-[68rem] border-collapse text-left text-sm"
          >
            <thead className="border-b border-border bg-surface-muted/40 text-xs text-ink-muted">
              <tr>
                {[
                  t('when'),
                  t('type'),
                  events('agentModel'),
                  t('inputTokens'),
                  t('outputTokens'),
                  t('durationMs'),
                  t('originKey'),
                ].map((label, index) => (
                  <th
                    key={label}
                    scope="col"
                    className={`px-4 py-3 font-medium ${index >= 3 && index <= 5 ? 'text-right' : ''}`}
                  >
                    {label}
                  </th>
                ))}
                <th scope="col" className="relative w-12">
                  <span className="sr-only">{t('details')}</span>
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {entries.map((entry) => {
                const metadata = activityEventMetadata(entry);
                const rowLabel = events('openDetails', { type: entry.type, id: entry.id });
                return (
                  <tr
                    key={entry.id}
                    tabIndex={0}
                    aria-label={rowLabel}
                    aria-describedby={hintId}
                    aria-haspopup="dialog"
                    onClick={(event) => setSelection({ id: entry.id, opener: event.currentTarget })}
                    onKeyDown={(event) => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault();
                        setSelection({ id: entry.id, opener: event.currentTarget });
                      }
                    }}
                    className="group cursor-pointer transition-colors hover:bg-surface-muted/60 focus-visible:bg-surface-muted focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
                  >
                    <td className="whitespace-nowrap px-4 py-4 text-xs text-ink-muted tabular-nums">
                      {formatUtcDateTime(entry.ts) ?? t('noRole')}
                    </td>
                    <td className="max-w-64 px-4 py-3">
                      <p className="truncate font-medium" title={entry.type}>
                        {entry.type}
                      </p>
                      {metadata.status !== null && (
                        <p className="mt-1 truncate text-xs text-ink-muted" title={metadata.status}>
                          {metadata.status}
                        </p>
                      )}
                    </td>
                    <td className="max-w-56 px-4 py-3">
                      <p className="truncate" title={metadata.model ?? undefined}>
                        {metadata.model ?? t('noRole')}
                      </p>
                      {metadata.role !== null && (
                        <p className="mt-1 truncate text-xs text-ink-muted" title={metadata.role}>
                          {metadata.role}
                        </p>
                      )}
                      {metadata.reasoningEffort !== null && (
                        <p className="mt-1 text-xs text-ink-muted">
                          {t('reasoningEffort')}: {metadata.reasoningEffort}
                        </p>
                      )}
                    </td>
                    {[metadata.inputTokens, metadata.outputTokens, metadata.durationMs].map(
                      (value, index) => (
                        <td
                          key={index}
                          className="whitespace-nowrap px-4 py-4 text-right text-xs text-ink-muted tabular-nums"
                        >
                          {value ?? events('notRecorded')}
                        </td>
                      ),
                    )}
                    <td className="max-w-44 px-4 py-4 font-mono text-xs text-ink-muted">
                      <span className="block truncate" title={entry.api_key_id ?? undefined}>
                        {entry.api_key_id ?? events('notRecorded')}
                      </span>
                    </td>
                    <td className="px-2">
                      <button
                        type="button"
                        tabIndex={-1}
                        aria-label={rowLabel}
                        className="flex size-11 items-center justify-center rounded-lg text-ink-muted group-hover:text-accent"
                      >
                        <ChevronRight aria-hidden="true" className="size-4" />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
      {selectedEntry !== undefined && selection !== null && (
        <ActivityEventDetails
          entry={selectedEntry}
          opener={selection.opener}
          onClose={() => setSelection(null)}
          index={selectedIndex}
          total={entries.length}
          onPrevious={() => selectAdjacent(selectedIndex - 1)}
          onNext={() => selectAdjacent(selectedIndex + 1)}
        />
      )}
    </>
  );
}
