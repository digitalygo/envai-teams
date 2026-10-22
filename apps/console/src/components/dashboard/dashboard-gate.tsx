'use client';

import { useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { useEffect, useRef } from 'react';
import { DashboardView } from '@/components/dashboard/dashboard-view';
import { FullStatus } from '@/components/full-status';
import { clearCachedSession, sessionViewFor, useSession } from '@/lib/auth/hooks';

export function DashboardGate() {
  const t = useTranslations('dashboard');
  const tCommon = useTranslations('common');
  const router = useRouter();
  const queryClient = useQueryClient();
  const session = useSession();
  const sessionView = sessionViewFor(session);
  const expiryHandled = useRef(false);

  useEffect(() => {
    if (sessionView.status !== 'unauthenticated' || expiryHandled.current) {
      return;
    }
    expiryHandled.current = true;
    void clearCachedSession(queryClient).then(() => {
      router.replace('/login');
    });
  }, [sessionView.status, queryClient, router]);

  if (sessionView.status === 'authenticated') {
    return <DashboardView user={sessionView.user} />;
  }
  if (sessionView.status === 'unauthenticated') {
    return <FullStatus message={t('errors.sessionExpired')} />;
  }
  if (sessionView.status === 'failed') {
    return (
      <FullStatus
        tone="error"
        role="alert"
        message={
          sessionView.error.kind === 'network'
            ? tCommon('errors.network')
            : tCommon('errors.server')
        }
        action={{
          label: tCommon('actions.retry'),
          onClick: () => {
            void session.refetch();
          },
        }}
      />
    );
  }
  return <FullStatus pending message={t('loading')} />;
}
