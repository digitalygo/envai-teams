'use client';

import { useTranslations } from 'next-intl';
import { AccountCard } from '@/components/dashboard/account-card';
import { StatusCards } from '@/components/dashboard/status-cards';
import { TopBar } from '@/components/dashboard/top-bar';
import type { AuthUser } from '@/lib/auth/schemas';

type DashboardViewProps = {
  user: AuthUser;
};

export function DashboardView({ user }: DashboardViewProps) {
  const t = useTranslations('dashboard');

  return (
    <div className="min-h-dvh">
      <TopBar user={user} />
      <main className="mx-auto flex w-full max-w-5xl flex-col gap-8 px-4 py-10 sm:px-6">
        <header className="flex flex-col gap-2">
          <h1 className="text-3xl font-semibold tracking-tight text-balance">{t('title')}</h1>
          <p className="text-base leading-relaxed text-ink-muted">{t('subtitle')}</p>
        </header>
        <AccountCard user={user} />
        <StatusCards user={user} />
      </main>
    </div>
  );
}
