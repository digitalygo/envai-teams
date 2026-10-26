'use client';

import { useTranslations } from 'next-intl';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import type { AuthUser } from '@/lib/auth/schemas';

type AccountCardProps = {
  user: AuthUser;
};

export function AccountCard({ user }: AccountCardProps) {
  const t = useTranslations('dashboard');

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('account.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        <dl className="grid gap-x-10 gap-y-5 sm:grid-cols-2">
          <div className="flex flex-col gap-1">
            <dt className="text-sm text-ink-muted">{t('account.name')}</dt>
            <dd className="text-base font-medium break-words">{user.name}</dd>
          </div>
          <div className="flex flex-col gap-1">
            <dt className="text-sm text-ink-muted">{t('account.email')}</dt>
            <dd className="text-base break-all">{user.email}</dd>
          </div>
          <div className="flex flex-col gap-1 sm:col-span-2">
            <dt className="text-sm text-ink-muted">{t('account.id')}</dt>
            <dd className="font-mono text-sm break-all">{user.id}</dd>
          </div>
        </dl>
      </CardContent>
    </Card>
  );
}
