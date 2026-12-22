'use client';

import { AlertCircle, CheckCircle2, Clock, LoaderCircle, Slash, TimerOff } from 'lucide-react';
import { useTranslations } from 'next-intl';
import type { ImageDisplayStatus } from '@/lib/images/filters';
import { cn } from '@/lib/cn';

const statusStyles: Record<ImageDisplayStatus, string> = {
  accepted: 'border-border bg-surface-muted text-ink',
  submitted: 'border-border bg-surface-muted text-ink',
  queued: 'border-border bg-surface-muted text-ink',
  processing: 'border-accent/40 bg-accent-soft text-accent-strong',
  succeeded: 'border-success/30 bg-success-soft text-success',
  failed: 'border-danger/30 bg-danger-soft text-danger',
  cancelled: 'border-border bg-surface-muted text-ink-muted',
  expired_without_result: 'border-border bg-surface-muted text-ink-muted',
};

function StatusIcon({ status }: { status: ImageDisplayStatus }) {
  switch (status) {
    case 'succeeded':
      return <CheckCircle2 aria-hidden="true" className="size-3.5 shrink-0" />;
    case 'failed':
      return <AlertCircle aria-hidden="true" className="size-3.5 shrink-0" />;
    case 'cancelled':
      return <Slash aria-hidden="true" className="size-3.5 shrink-0" />;
    case 'expired_without_result':
      return <TimerOff aria-hidden="true" className="size-3.5 shrink-0" />;
    case 'processing':
      return <LoaderCircle aria-hidden="true" className="size-3.5 shrink-0 animate-spin" />;
    default:
      return <Clock aria-hidden="true" className="size-3.5 shrink-0" />;
  }
}

export function ImagesStatusBadge({ status }: { status: ImageDisplayStatus }) {
  const t = useTranslations('images');
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-xs font-medium whitespace-nowrap',
        statusStyles[status],
      )}
    >
      <StatusIcon status={status} />
      <span>{t(`statuses.${status}`)}</span>
    </span>
  );
}
