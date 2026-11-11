'use client';

import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { LoaderCircle, LogOut, Settings2, UserRound } from 'lucide-react';
import type { ReactNode } from 'react';
import { useLogout } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
import {
  canViewCompanySection,
  userMenuLinkItems,
  type UserMenuLinkId,
} from '@/components/shell/shell-nav';
import { ShellUserMenu, type ShellUserMenuItem } from '@/components/shell/shell-user-menu';
import { clearDeletionFeedback } from '@/lib/project-settings/deletion-feedback';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';

const userMenuIcons: Record<UserMenuLinkId, typeof UserRound> = {
  account: UserRound,
  companySettings: Settings2,
};

type ShellUserCardProps = {
  user: AuthUser;
};

export function ShellUserCard({ user }: ShellUserCardProps) {
  const t = useTranslations('shell');
  const router = useRouter();
  const logout = useLogout();
  const { company, scopeKey, hrefFor, companyHrefFor } = useProjectContext();

  const companySectionVisible = canViewCompanySection({
    company,
    emailVerified: user.email_verified,
    isSuperAdmin: user.is_super_admin,
  });

  function handleLogout() {
    if (logout.isPending || !confirmNavigationLeave()) {
      return;
    }
    logout.mutate(undefined, {
      onSuccess: () => {
        clearDeletionFeedback();
        router.replace('/login');
      },
    });
  }

  const items: ShellUserMenuItem[] = userMenuLinkItems
    .filter((item) => item.id !== 'companySettings' || companySectionVisible)
    .map((item) => {
      const Icon = userMenuIcons[item.id];
      return {
        kind: 'link' as const,
        id: item.id,
        label: t(`nav.${item.id}`),
        href: item.scope === 'company' ? companyHrefFor(item.href) : hrefFor(item.href),
        icon: <Icon aria-hidden="true" className="size-4 shrink-0" strokeWidth={1.5} />,
      };
    });
  items.push({
    kind: 'button',
    id: 'logout',
    label: t('logout.action'),
    icon: logout.isPending ? (
      <LoaderCircle aria-hidden="true" className="size-4 shrink-0 animate-spin" />
    ) : (
      <LogOut aria-hidden="true" className="size-4 shrink-0" strokeWidth={1.5} />
    ),
    disabled: logout.isPending,
    busy: logout.isPending,
    onActivate: handleLogout,
  });

  const triggerIdentity: ReactNode = (
    <>
      <span className="flex size-9 shrink-0 items-center justify-center rounded-full border border-border bg-surface-muted">
        <UserRound aria-hidden="true" className="size-4 text-ink-muted" strokeWidth={1.5} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="truncate text-sm font-medium" title={user.name}>
          {user.name}
        </span>
        <span className="truncate text-xs text-ink-muted" title={user.email}>
          {user.email}
        </span>
      </span>
    </>
  );

  return (
    <section
      aria-label={t('userCardLabel')}
      className="min-w-0 border-t border-border pt-4 lg:mt-auto"
    >
      <ShellUserMenu
        label={t('userMenu.trigger')}
        resetKey={`${user.id}:${scopeKey ?? ''}`}
        items={items}
      >
        {triggerIdentity}
      </ShellUserMenu>
      <p role="status" className="sr-only">
        {logout.isPending ? t('logout.pending') : ''}
      </p>
      {logout.isError && (
        <p
          role="alert"
          className="mt-3 rounded-lg bg-danger-soft p-3 text-sm leading-relaxed text-danger"
        >
          {t('logout.failed')}
        </p>
      )}
    </section>
  );
}
