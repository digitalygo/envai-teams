'use client';

import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { useEffect } from 'react';
import { BrandMark } from '@/components/brand-mark';
import { FullStatus } from '@/components/full-status';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';

export default function RootRedirectPage() {
  const t = useTranslations('common');
  const router = useRouter();
  const session = useSession();
  const sessionView = sessionViewFor(session);
  const destination =
    sessionView.status === 'authenticated'
      ? 'dashboard'
      : sessionView.status === 'unauthenticated'
        ? 'login'
        : null;

  useEffect(() => {
    if (destination === null) {
      return;
    }
    router.replace(`/${destination}`);
  }, [destination, router]);

  if (destination !== null) {
    return <FullStatus message={t('status.redirecting')} />;
  }
  if (sessionView.status === 'failed') {
    return (
      <FullStatus
        tone="error"
        role="alert"
        message={sessionView.error.kind === 'network' ? t('errors.network') : t('errors.server')}
        action={{
          label: t('actions.retry'),
          onClick: () => {
            void session.refetch();
          },
        }}
      />
    );
  }
  return (
    <div className="flex min-h-dvh items-center justify-center px-4">
      <div className="flex w-full max-w-sm flex-col items-center gap-6">
        <BrandMark />
        <p role="status" className="text-base text-ink-muted">
          {t('status.loading')}
        </p>
      </div>
    </div>
  );
}
