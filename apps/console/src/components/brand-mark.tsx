'use client';

import Image from 'next/image';
import { useTranslations } from 'next-intl';
import { cn } from '@/lib/cn';
import { consoleBasePath } from '@/lib/navigation/console-paths';

type BrandMarkProps = {
  tone?: 'light' | 'dark';
};

export function BrandMark({ tone = 'light' }: BrandMarkProps) {
  const t = useTranslations('common');

  return (
    <div className="flex items-center gap-3">
      <Image
        src={`${consoleBasePath}/brand/envai-logo.svg`}
        alt=""
        width={36}
        height={36}
        className="size-9 shrink-0"
        unoptimized
      />
      <span className="flex flex-col leading-tight">
        <span className="text-base font-semibold">{t('brand.name')}</span>
        <span className={cn('text-xs', tone === 'dark' ? 'text-page/75' : 'text-ink-muted')}>
          {t('brand.product')}
        </span>
      </span>
    </div>
  );
}
