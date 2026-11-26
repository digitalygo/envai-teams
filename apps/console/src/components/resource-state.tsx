'use client';

import { useTranslations } from 'next-intl';
import { AlertTriangle, Inbox, LoaderCircle } from 'lucide-react';
import { Button } from '@/components/ui/button';
import type { ApiError } from '@/lib/api/errors';
import { cn } from '@/lib/cn';

export type ResourceStateProps = {
  variant: 'loading' | 'empty' | 'error';
  title: string;
  description?: string;
  action?: {
    label: string;
    onClick: () => void;
  };
  compact?: boolean;
};

const stateIcon = {
  loading: LoaderCircle,
  empty: Inbox,
  error: AlertTriangle,
};

export function ResourceState({
  variant,
  title,
  description,
  action,
  compact = false,
}: ResourceStateProps) {
  const Icon = stateIcon[variant];
  return (
    <section
      role={variant === 'error' ? 'alert' : 'status'}
      aria-busy={variant === 'loading'}
      className={cn(
        'flex flex-col items-start gap-3 rounded-lg border border-border bg-surface',
        compact ? 'px-4 py-3' : 'px-6 py-6',
      )}
    >
      <div className="flex items-center gap-3">
        <Icon
          aria-hidden="true"
          className={cn(
            'size-5',
            variant === 'error' ? 'text-danger' : 'text-ink-muted',
            variant === 'loading' && 'animate-spin',
          )}
        />
        <p className={cn('font-medium', compact ? 'text-sm' : 'text-base')}>{title}</p>
      </div>
      {description !== undefined && (
        <p className="text-sm leading-relaxed text-ink-muted">{description}</p>
      )}
      {action !== undefined && (
        <Button variant="secondary" size="sm" onClick={action.onClick}>
          {action.label}
        </Button>
      )}
    </section>
  );
}

export function useApiErrorCopy(error: ApiError): { title: string; description: string } {
  const t = useTranslations('common');
  switch (error.kind) {
    case 'unauthenticated':
      return {
        title: t('errors.titles.unauthenticated'),
        description: t('errors.unauthenticated'),
      };
    case 'emailNotVerified':
      return {
        title: t('errors.titles.emailNotVerified'),
        description: t('errors.emailNotVerified'),
      };
    case 'forbidden':
      return { title: t('errors.titles.forbidden'), description: t('errors.forbidden') };
    case 'notFound':
      return { title: t('errors.titles.notFound'), description: t('errors.notFound') };
    case 'conflict':
      return { title: t('errors.titles.conflict'), description: t('errors.conflict') };
    case 'csrf':
      return { title: t('errors.titles.csrf'), description: t('errors.csrf') };
    case 'validation':
      return { title: t('errors.titles.validation'), description: t('errors.validation') };
    case 'rateLimit':
      return { title: t('errors.titles.rateLimit'), description: t('errors.rateLimit') };
    case 'unavailable':
      return { title: t('errors.titles.unavailable'), description: t('errors.unavailable') };
    case 'network':
      return { title: t('errors.titles.network'), description: t('errors.network') };
    default:
      return { title: t('errors.titles.server'), description: t('errors.server') };
  }
}

export function ResourceErrorState({ error, onRetry }: { error: ApiError; onRetry: () => void }) {
  const t = useTranslations('common');
  const copy = useApiErrorCopy(error);
  return (
    <ResourceState
      variant="error"
      title={copy.title}
      description={copy.description}
      action={{ label: t('actions.retry'), onClick: onRetry }}
    />
  );
}
