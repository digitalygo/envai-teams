'use client';

import { useTranslations } from 'next-intl';
import { AccountCard } from '@/components/dashboard/account-card';
import { StatusCards } from '@/components/dashboard/status-cards';
import type { AuthUser } from '@/lib/auth/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';

type DashboardViewProps = {
  user: AuthUser;
};

export function DashboardView({ user }: DashboardViewProps) {
  const t = useTranslations('dashboard');
  const { company } = useProjectContext();

  return (
    <>
      <header className="flex flex-col gap-2">
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {t('title')}
        </h1>
      </header>
      <AccountCard user={user} />
      <StatusCards user={user} companyAdminName={company?.role === 'admin' ? company.name : null} />
    </>
  );
}
