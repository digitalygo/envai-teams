'use client';

import { useTranslations } from 'next-intl';

export function SettingsBreadcrumb({ section }: { section: 'billing' | 'company' | 'project' }) {
  const t = useTranslations('settings.breadcrumb');

  return (
    <nav aria-label={t('label')}>
      <ol className="flex items-center gap-2 text-sm text-ink-muted">
        <li>{t('settings')}</li>
        <li aria-hidden="true">/</li>
        <li aria-current="page" className="text-ink">
          {t(section)}
        </li>
      </ol>
    </nav>
  );
}
