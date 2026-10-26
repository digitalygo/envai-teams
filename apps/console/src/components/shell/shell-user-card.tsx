'use client';

import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { LoaderCircle, LogOut, UserRound } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { useLogout } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';

type ShellUserCardProps = {
  user: AuthUser;
};

export function ShellUserCard({ user }: ShellUserCardProps) {
  const t = useTranslations('shell');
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
    <section
      aria-label={t('userCardLabel')}
      className="min-w-0 border-t border-border pt-4 lg:mt-auto"
    >
      <div className="flex min-w-0 items-center gap-2">
        <span className="flex size-9 shrink-0 items-center justify-center rounded-full border border-border bg-surface-muted">
          <UserRound aria-hidden="true" className="size-4 text-ink-muted" strokeWidth={1.5} />
        </span>
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="truncate text-sm font-medium" title={user.name}>
            {user.name}
          </span>
          <span className="truncate text-xs text-ink-muted" title={user.email}>
            {user.email}
          </span>
        </div>
        <Button
          variant="ghost"
          className="size-11 shrink-0 px-0 text-ink-muted"
          onClick={handleLogout}
          disabled={logout.isPending}
          aria-busy={logout.isPending}
          title={t('logout.action')}
        >
          {logout.isPending ? (
            <LoaderCircle aria-hidden="true" className="size-4 animate-spin" />
          ) : (
            <LogOut aria-hidden="true" className="size-4" strokeWidth={1.5} />
          )}
          <span className="sr-only">{t('logout.action')}</span>
        </Button>
      </div>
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
