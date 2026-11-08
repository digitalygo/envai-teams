'use client';

import { useTranslations } from 'next-intl';
import { Info } from 'lucide-react';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { isBillingDisabledError, type ApiError, type ApiErrorKind } from '@/lib/api/errors';
import { cn } from '@/lib/cn';

export type SpendLimitErrorAction = 'load' | 'update';

export type SpendLimitDisabledStateProps = {
  compact?: boolean;
  alert?: boolean;
};

export type SpendLimitErrorStateProps = {
  error: ApiError;
  action: SpendLimitErrorAction;
  onRetry?: () => void;
  compact?: boolean;
};

const retryableKinds = new Set<ApiErrorKind>([
  'network',
  'server',
  'unavailable',
  'rateLimit',
  'conflict',
  'csrf',
]);

export function SpendLimitDisabledState({
  compact = false,
  alert = false,
}: SpendLimitDisabledStateProps) {
  const t = useTranslations('billing.limits');
  return (
    <section
      role={alert ? 'alert' : 'status'}
      className={cn(
        'flex flex-col items-start gap-3 rounded-lg border border-border bg-surface',
        compact ? 'px-4 py-3' : 'px-6 py-6',
      )}
    >
      <div className="flex items-center gap-3">
        <Info aria-hidden="true" className="size-5 text-ink-muted" />
        <p className={cn('font-medium', compact ? 'text-sm' : 'text-base')}>{t('disabledTitle')}</p>
      </div>
      <p className="text-sm leading-relaxed text-ink-muted">{t('disabledBody')}</p>
    </section>
  );
}

export function SpendLimitErrorState({
  error,
  action,
  onRetry,
  compact = false,
}: SpendLimitErrorStateProps) {
  const t = useTranslations('billing.limits');
  const common = useTranslations('common');
  const copy = useApiErrorCopy(error);
  if (isBillingDisabledError(error)) {
    return <SpendLimitDisabledState compact={compact} alert={action === 'update'} />;
  }
  const retry =
    onRetry !== undefined && retryableKinds.has(error.kind)
      ? { label: common('actions.retry'), onClick: onRetry }
      : undefined;
  return (
    <ResourceState
      variant="error"
      title={action === 'load' ? t('loadErrorTitle') : t('updateErrorTitle')}
      description={copy.description}
      action={retry}
      compact={compact}
    />
  );
}
