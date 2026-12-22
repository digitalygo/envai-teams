'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { usePathname } from 'next/navigation';
import {
  Activity,
  ChartNoAxesCombined,
  Bot,
  FileText,
  FolderOpen,
  Image as ImageIcon,
  KeyRound,
  LayoutDashboard,
  Layers,
  ListFilter,
  Network,
  Receipt,
  Settings2,
} from 'lucide-react';
import { BrandMark } from '@/components/brand-mark';
import { ShellUserCard } from '@/components/shell/shell-user-card';
import type { AuthUser } from '@/lib/auth/schemas';
import { canViewCompanySection, managementNavGroups } from '@/components/shell/shell-nav';
import { normalizeConsolePath } from '@/lib/navigation/console-paths';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';
import { cn } from '@/lib/cn';

const navigationIcons = {
  panoramica: LayoutDashboard,
  attivita: ChartNoAxesCombined,
  chiamate: Activity,
  eventi: ListFilter,
  immagini: ImageIcon,
  team: Network,
  agenti: Bot,
  modelli: Layers,
  skills: FileText,
  workspace: FolderOpen,
  apikeys: KeyRound,
  projectSettings: Settings2,
  fatturazione: Receipt,
};

function isActivePath(pathname: string, href: string): boolean {
  const normalized = normalizeConsolePath(pathname);
  return (
    normalized === href ||
    (href === '/activity' && normalized.startsWith('/activity/')) ||
    (href === '/images' && normalized.startsWith('/images/'))
  );
}

type ShellNavProps = {
  user: AuthUser;
};

export function ShellNav({ user }: ShellNavProps) {
  const t = useTranslations('shell');
  const pathname = usePathname();
  const { company, hrefFor, companyHrefFor, projectHrefFor } = useProjectContext();
  const companySectionVisible = canViewCompanySection({
    company,
    emailVerified: user.email_verified,
    isSuperAdmin: user.is_super_admin,
  });

  return (
    <nav
      aria-label={t('nav.label')}
      className="-mx-1 flex gap-1 overflow-x-auto px-1 py-1 lg:mx-0 lg:flex-col lg:gap-0.5 lg:overflow-x-visible lg:px-0 lg:py-0"
    >
      {managementNavGroups.map((group) => {
        const items = group.scope === 'company' && !companySectionVisible ? [] : group.items;
        if (items.length === 0) {
          return null;
        }
        return (
          <div
            key={group.id}
            className={cn(
              'flex shrink-0 items-center gap-1 lg:flex-col lg:items-stretch lg:gap-0.5',
              group.id !== 'project' && 'lg:mt-5',
            )}
          >
            {group.scope === 'company' && (
              <p className="hidden px-3 text-xs font-normal tracking-wider text-ink-muted uppercase lg:block">
                {t('nav.companyLabel')}
              </p>
            )}
            {items.map((item) => {
              const label = t(`nav.${item.id}`);
              const Icon = navigationIcons[item.id];
              const href =
                group.scope === 'project'
                  ? projectHrefFor(item.href)
                  : group.scope === 'company'
                    ? companyHrefFor(item.href)
                    : hrefFor(item.href);
              const active = isActivePath(pathname, item.href);
              return (
                <Link
                  key={item.id}
                  href={href}
                  onClick={guardNavigationClick}
                  aria-current={active ? 'page' : undefined}
                  className={cn(
                    'flex min-h-11 min-w-0 shrink-0 items-center justify-center gap-1.5 rounded-lg px-2 py-2 text-xs font-normal transition-colors duration-150 sm:text-sm lg:min-h-[34.75px] lg:justify-start lg:gap-3 lg:px-3 lg:py-1.5 lg:leading-[22.75px]',
                    'focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-surface',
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
          </div>
        );
      })}
    </nav>
  );
}

type ShellSidebarProps = {
  user: AuthUser;
};

export function ShellSidebar({ user }: ShellSidebarProps) {
  return (
    <aside className="flex flex-col gap-4 border-b border-border bg-surface px-3 py-3 lg:sticky lg:top-0 lg:h-dvh lg:w-60 lg:shrink-0 lg:gap-9 lg:overflow-y-auto lg:border-b-0 lg:border-r lg:px-4 lg:py-6">
      <div className="flex min-h-11 items-center px-2">
        <BrandMark />
      </div>
      <div className="flex flex-col gap-3">
        <ShellNav user={user} />
      </div>
      <ShellUserCard user={user} />
    </aside>
  );
}
