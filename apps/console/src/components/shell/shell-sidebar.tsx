'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import { BrandMark } from '@/components/brand-mark';
import { ContextSelectors } from '@/components/shell/context-selectors';
import { managementNav } from '@/components/shell/shell-nav';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { cn } from '@/lib/cn';

function isActivePath(pathname: string, href: string): boolean {
  const normalized = pathname.replace(/\/+$/, '');
  const withoutBase = normalized.startsWith('/console')
    ? normalized.slice('/console'.length)
    : normalized;
  return withoutBase === href;
}

export function ShellNav() {
  const t = useTranslations('shell');
  const pathname = usePathname();
  const { hrefFor } = useProjectContext();

  return (
    <nav aria-label={t('nav.label')} className="flex flex-wrap gap-2 lg:flex-col lg:gap-1">
      {managementNav.map((item) => {
        const label = t(`nav.${item.id}`);
        if (item.href === null) {
          return (
            <span
              key={item.id}
              aria-disabled="true"
              className="rounded-lg px-3 py-2 text-sm text-ink-muted/70"
            >
              {label}
              <span className="sr-only">{t('nav.unavailable')}</span>
            </span>
          );
        }
        const active = isActivePath(pathname, item.href);
        return (
          <Link
            key={item.id}
            href={hrefFor(item.href)}
            onClick={guardNavigationClick}
            aria-current={active ? 'page' : undefined}
            className={cn(
              'rounded-lg px-3 py-2 text-sm font-medium transition-colors duration-150',
              'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface',
              active
                ? 'bg-accent-soft text-accent'
                : 'text-ink hover:bg-surface-muted hover:text-ink',
            )}
          >
            {label}
          </Link>
        );
      })}
    </nav>
  );
}

export function ShellSidebar() {
  return (
    <aside className="flex flex-col gap-6 border-b border-border bg-surface px-4 py-5 lg:sticky lg:top-0 lg:h-dvh lg:w-72 lg:shrink-0 lg:overflow-y-auto lg:border-b-0 lg:border-r lg:px-5">
      <BrandMark />
      <ContextSelectors />
      <ShellNav />
    </aside>
  );
}
