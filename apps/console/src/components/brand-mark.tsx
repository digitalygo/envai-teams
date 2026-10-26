'use client';

import { useTranslations } from 'next-intl';
import { cn } from '@/lib/cn';

type BrandMarkProps = {
  tone?: 'light' | 'dark';
};

export function BrandMark({ tone = 'light' }: BrandMarkProps) {
  const t = useTranslations('common');

  return (
    <div className="flex items-center gap-3">
      <span
        aria-hidden="true"
        className="flex size-9 items-center justify-center rounded-lg bg-accent-mark text-base font-semibold text-accent-mark-contrast"
      >
        E
      </span>
      <span className="flex flex-col leading-tight">
        <span className="text-base font-semibold">{t('brand.name')}</span>
        <span className={cn('text-xs', tone === 'dark' ? 'text-page/75' : 'text-ink-muted')}>
          {t('brand.product')}
        </span>
      </span>
    </div>
  );
}
