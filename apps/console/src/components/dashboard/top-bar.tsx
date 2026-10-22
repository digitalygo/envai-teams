'use client';

import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { LoaderCircle, LogOut } from 'lucide-react';
import { BrandMark } from '@/components/brand-mark';
import { Button } from '@/components/ui/button';
import { useLogout } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';

type TopBarProps = {
  user: AuthUser;
};

export function TopBar({ user }: TopBarProps) {
  const t = useTranslations('dashboard');
  const router = useRouter();
  const logout = useLogout();

  function handleLogout() {
    logout.mutate(undefined, {
      onSuccess: () => {
        router.replace('/login');
      },
    });
  }

  return (
    <header className="sticky top-0 z-10 border-b border-border bg-surface/95">
      <div className="mx-auto flex w-full max-w-5xl flex-wrap items-center justify-between gap-x-6 gap-y-4 px-4 py-3 sm:px-6">
        <BrandMark />
        <div className="flex min-w-0 flex-wrap items-center gap-x-5 gap-y-3">
          <div className="flex min-w-0 flex-col">
            <span className="truncate text-sm font-medium" title={user.name}>
              {user.name}
            </span>
            <span className="truncate text-xs text-ink-muted" title={user.email}>
              {user.email}
            </span>
          </div>
          <Button
            variant="secondary"
            onClick={handleLogout}
            disabled={logout.isPending}
            aria-busy={logout.isPending}
          >
            {logout.isPending ? (
              <LoaderCircle aria-hidden="true" className="size-4 animate-spin" />
            ) : (
              <LogOut aria-hidden="true" className="size-4" />
            )}
            {t('logout.action')}
          </Button>
        </div>
        <p role="status" className="sr-only">
          {logout.isPending ? t('logout.pending') : ''}
        </p>
      </div>
      {logout.isError && (
        <div role="alert" className="border-t border-danger/30 bg-danger-soft px-4 py-3 sm:px-6">
          <p className="mx-auto max-w-5xl text-sm leading-relaxed text-danger">
            {t('errors.logoutFailed')}
          </p>
        </div>
      )}
    </header>
  );
}
