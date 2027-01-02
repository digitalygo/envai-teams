'use client';

import {
  ArrowDownToLine,
  ArrowUpFromLine,
  ChevronLeft,
  ChevronRight,
  Clock3,
  Wrench,
  X,
} from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useId, useRef, type ReactNode } from 'react';
import { activityEventMetadata } from '@/components/activity/activity-event-metadata';
import { Button } from '@/components/ui/button';
import { formatUtcDateTime } from '@/lib/format-date';
import type { ProjectLogEntry } from '@/lib/overview/schemas';

type DetailRow = readonly [string, string | number | null];

function DetailGroup({ title, rows }: { title: string; rows: readonly DetailRow[] }) {
  const titleId = useId();
  return (
    <section aria-labelledby={titleId} className="border-t border-border pt-5">
      <h3 id={titleId} className="mb-4 text-sm font-semibold">
        {title}
      </h3>
      <dl className="space-y-3">
        {rows
          .filter(([, value]) => value !== null)
          .map(([label, value]) => (
            <div
              key={label}
              className="grid min-w-0 grid-cols-[minmax(0,2fr)_minmax(0,3fr)] gap-4 text-sm"
            >
              <dt className="text-ink-muted">{label}</dt>
              <dd className="min-w-0 break-all font-mono text-xs leading-5 tabular-nums">
                {value}
              </dd>
            </div>
          ))}
      </dl>
    </section>
  );
}

export function ActivityEventDetails({
  entry,
  opener,
  onClose,
  index,
  total,
  onPrevious,
  onNext,
}: {
  entry: ProjectLogEntry;
  opener: HTMLElement;
  onClose: () => void;
  index: number;
  total: number;
  onPrevious: () => void;
  onNext: () => void;
}) {
  const t = useTranslations('activity');
  const events = useTranslations('events');
  const dialogRef = useRef<HTMLDialogElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const titleId = useId();
  const descriptionId = useId();
  const metadata = activityEventMetadata(entry);
  const metrics: readonly (readonly [string, number | null, ReactNode])[] = [
    [
      t('durationMs'),
      metadata.durationMs,
      <Clock3 key="duration" aria-hidden="true" className="size-4" />,
    ],
    [
      t('inputTokens'),
      metadata.inputTokens,
      <ArrowDownToLine key="input" aria-hidden="true" className="size-4" />,
    ],
    [
      t('outputTokens'),
      metadata.outputTokens,
      <ArrowUpFromLine key="output" aria-hidden="true" className="size-4" />,
    ],
    [
      t('toolCalls'),
      metadata.toolCalls,
      <Wrench key="tools" aria-hidden="true" className="size-4" />,
    ],
  ];
  const visibleMetrics = metrics.filter(([, value]) => value !== null);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (dialog === null) return;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    if (typeof dialog.showModal === 'function') dialog.showModal();
    else dialog.open = true;
    closeRef.current?.focus();
    return () => {
      if (typeof dialog.close === 'function') dialog.close();
      else dialog.open = false;
      document.body.style.overflow = previousOverflow;
      if (opener.isConnected) opener.focus();
    };
  }, [opener]);

  return (
    <dialog
      ref={dialogRef}
      aria-modal="true"
      aria-labelledby={titleId}
      aria-describedby={descriptionId}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) return;
        const bounds = event.currentTarget.getBoundingClientRect();
        if (
          event.clientX < bounds.left ||
          event.clientX >= bounds.right ||
          event.clientY < bounds.top ||
          event.clientY >= bounds.bottom
        )
          onClose();
      }}
      onKeyDown={(event) => {
        if (event.key === 'Escape') {
          event.preventDefault();
          onClose();
          return;
        }
        if (event.key !== 'Tab') return;
        const controls = event.currentTarget.querySelectorAll<HTMLElement>(
          'button:not(:disabled), a[href], input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex="0"]',
        );
        const first = controls[0];
        const last = controls[controls.length - 1];
        if (event.shiftKey && document.activeElement === first) {
          event.preventDefault();
          last?.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first?.focus();
        }
      }}
      className="fixed inset-y-0 right-0 left-auto m-0 h-dvh max-h-none w-full max-w-none overflow-hidden border-0 border-l border-border bg-page p-0 text-ink shadow-2xl backdrop:bg-backdrop/40 sm:w-[min(42rem,calc(100vw-3rem))]"
    >
      <div className="flex h-full flex-col">
        <header className="flex shrink-0 items-start justify-between gap-4 border-b border-border px-5 py-5 sm:px-6">
          <div className="min-w-0">
            <h2 id={titleId} className="text-lg font-semibold">
              {t('details')}
            </h2>
            <div className="mt-3 flex flex-wrap gap-2 text-xs">
              {[entry.type, metadata.role, metadata.status]
                .filter((value) => value !== null)
                .map((value, position) => (
                  <span
                    key={`${position}:${value}`}
                    className="max-w-full break-all rounded-md border border-border bg-surface px-2 py-1"
                  >
                    {value}
                  </span>
                ))}
            </div>
          </div>
          <Button
            ref={closeRef}
            variant="ghost"
            className="size-11 shrink-0 p-0"
            aria-label={events('closeDetails')}
            onClick={onClose}
          >
            <X aria-hidden="true" className="size-5" />
          </Button>
        </header>
        <div className="min-h-0 flex-1 space-y-6 overflow-y-auto px-5 py-6 sm:px-6">
          <p id={descriptionId} className="text-xs leading-relaxed text-ink-muted">
            {t('metadataHint')}
          </p>
          {visibleMetrics.length > 0 && (
            <dl className="grid grid-cols-2 gap-3">
              {visibleMetrics.map(([label, value, icon]) => (
                <div
                  key={label}
                  className="min-w-0 rounded-lg border border-border bg-surface px-4 py-3"
                >
                  <dt className="flex items-center gap-2 text-xs text-ink-muted">
                    {icon}
                    {label}
                  </dt>
                  <dd className="mt-2 break-all text-lg font-medium tabular-nums">{value}</dd>
                </div>
              ))}
            </dl>
          )}
          <DetailGroup
            title={events('overview')}
            rows={[
              [t('when'), formatUtcDateTime(entry.ts)],
              [t('type'), entry.type],
              [t('role'), metadata.role],
              [t('model'), metadata.model],
              [t('reasoningEffort'), metadata.reasoningEffort],
              [t('status'), metadata.status],
              [t('finishReason'), metadata.finishReason],
              [t('toolName'), metadata.toolName],
            ]}
          />
          <DetailGroup
            title={events('identifiers')}
            rows={[
              [t('eventId'), entry.id],
              [t('turnId'), entry.turn_id],
              [t('chatId'), entry.chat_id],
              [t('workspaceId'), entry.workspace_id],
              [t('originKey'), entry.api_key_id],
              [t('actorKey'), entry.actor_api_key_id],
              [t('sequence'), entry.seq],
            ]}
          />
        </div>
        <footer className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-border px-5 py-3 sm:px-6">
          <p role="status" className="text-xs text-ink-muted">
            {events('eventPosition', { current: index + 1, total })}
          </p>
          <div className="flex gap-1">
            <Button
              variant="secondary"
              className="size-11 p-0"
              aria-label={events('previousEvent')}
              disabled={index === 0}
              onClick={onPrevious}
            >
              <ChevronLeft aria-hidden="true" className="size-4" />
            </Button>
            <Button
              variant="secondary"
              className="size-11 p-0"
              aria-label={events('nextEvent')}
              disabled={index === total - 1}
              onClick={onNext}
            >
              <ChevronRight aria-hidden="true" className="size-4" />
            </Button>
          </div>
        </footer>
      </div>
    </dialog>
  );
}
