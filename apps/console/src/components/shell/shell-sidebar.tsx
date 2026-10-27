'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import {
  ChartNoAxesCombined,
  Bot,
  FileText,
  FolderOpen,
  KeyRound,
  LayoutDashboard,
  ListFilter,
  Network,
  UserRound,
} from 'lucide-react';
import { BrandMark } from '@/components/brand-mark';
import { ShellUserCard } from '@/components/shell/shell-user-card';
import type { AuthUser } from '@/lib/auth/schemas';
import { managementNav } from '@/components/shell/shell-nav';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { cn } from '@/lib/cn';

const navigationIcons = {
  panoramica: LayoutDashboard,
  attivita: ChartNoAxesCombined,
  eventi: ListFilter,
  team: Network,
  agenti: Bot,
  skills: FileText,
  workspace: FolderOpen,
  apikeys: KeyRound,
  account: UserRound,
};

function isActivePath(pathname: string, href: string): boolean {
  const normalized = pathname.replace(/\/+$/, '');
  const withoutBase = normalized.startsWith('/console')
    ? normalized.slice('/console'.length)
    : normalized;
  return withoutBase === href || (href === '/activity' && withoutBase.startsWith('/activity/'));
}

export function ShellNav() {
  const t = useTranslations('shell');
  const pathname = usePathname();
  const { hrefFor } = useProjectContext();

  return (
    <nav
      aria-label={t('nav.label')}
      className="grid grid-cols-3 gap-1 lg:flex lg:flex-col lg:gap-1"
    >
      {managementNav.map((item) => {
        const label = t(`nav.${item.id}`);
        const Icon = navigationIcons[item.id];
        if (item.href === null) {
          return (
            <span
              key={item.id}
              aria-disabled="true"
              className="flex min-h-11 items-center gap-2 rounded-lg px-2 py-2 text-xs text-ink-muted sm:text-sm lg:px-3"
            >
              <Icon aria-hidden="true" className="size-4 shrink-0" strokeWidth={1.5} />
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
              'flex min-h-11 min-w-0 items-center justify-center gap-1.5 rounded-lg px-2 py-2 text-xs font-normal transition-colors duration-150 sm:text-sm lg:justify-start lg:gap-3 lg:px-3',
              'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface',
              item.id === 'account' && 'lg:mt-5',
              active
                ? 'bg-accent-soft text-accent-strong'
                : 'text-ink-muted hover:bg-surface-muted hover:text-ink',
            )}
          >
            <Icon
              aria-hidden="true"
              className="size-4 shrink-0 lg:size-[1.125rem]"
              strokeWidth={1.5}
            />
            <span className="min-w-0 truncate" title={label}>
              {label}
            </span>
          </Link>
        );
      })}
    </nav>
  );
}

type ShellSidebarProps = {
  user: AuthUser;
};

export function ShellSidebar({ user }: ShellSidebarProps) {
  const t = useTranslations('shell');
  return (
    <aside className="flex flex-col gap-4 border-b border-border bg-surface px-3 py-3 lg:sticky lg:top-0 lg:h-dvh lg:w-60 lg:shrink-0 lg:gap-9 lg:overflow-y-auto lg:border-b-0 lg:border-r lg:px-4 lg:py-6">
      <div className="flex min-h-11 items-center px-2">
        <BrandMark />
      </div>
      <div className="flex flex-col gap-3">
        <p className="hidden px-3 text-xs font-normal tracking-wider text-ink-muted uppercase lg:block">
          {t('nav.projectLabel')}
        </p>
        <ShellNav />
      </div>
      <ShellUserCard user={user} />
    </aside>
  );
}
