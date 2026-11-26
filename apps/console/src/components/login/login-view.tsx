'use client';

import { Mail, UserCheck } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useEffect, useRef, useState } from 'react';
import { BrandMark } from '@/components/brand-mark';
import { LoginForm } from '@/components/login/login-form';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';

export function LoginView() {
  const t = useTranslations('login');
  const router = useRouter();
  const sessionView = sessionViewFor(useSession());
  const loginStarted = useRef(false);
  const registeredFlagRef = useRef(false);
  const [registeredNotice, setRegisteredNotice] = useState(false);
  const [invitationRegisteredNotice, setInvitationRegisteredNotice] = useState(false);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const invitationRegistered = params.get('invitation_registered') === '1';
    registeredFlagRef.current = !invitationRegistered && params.get('registered') === '1';
    setRegisteredNotice(registeredFlagRef.current);
    setInvitationRegisteredNotice(invitationRegistered);
  }, []);

  useEffect(() => {
    if (sessionView.status !== 'authenticated' || loginStarted.current) {
      return;
    }
    router.replace('/dashboard');
  }, [sessionView.status, router]);

  return (
    <div className="min-h-dvh lg:grid lg:grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)]">
      <aside className="hidden bg-ink px-6 py-10 text-page sm:px-10 lg:flex lg:min-h-dvh lg:flex-col lg:justify-between lg:gap-10">
        <BrandMark tone="dark" />
        <div className="flex max-w-md flex-col gap-4">
          <p className="text-3xl font-semibold leading-tight text-balance">
            {t('brandPanel.headline')}
          </p>
          <p className="text-lg leading-relaxed text-page/80">{t('brandPanel.body')}</p>
        </div>
        <p className="max-w-md text-sm leading-relaxed text-page/70">{t('brandPanel.note')}</p>
      </aside>
      <div className="flex min-h-dvh flex-col lg:min-h-0">
        <header className="bg-ink px-5 py-4 text-page lg:hidden">
          <BrandMark tone="dark" />
        </header>
        <main className="flex flex-1 flex-col justify-center px-4 py-8 sm:px-8 lg:py-12">
          <div className="w-full max-w-md">
            <h1 className="text-3xl font-semibold tracking-tight text-balance">{t('title')}</h1>
            <p className="mt-2 text-base leading-relaxed text-ink-muted">{t('subtitle')}</p>
            {invitationRegisteredNotice && (
              <div
                role="status"
                className="mt-6 flex items-start gap-2.5 rounded-lg border border-accent/40 bg-accent-soft px-4 py-3"
              >
                <UserCheck aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-accent" />
                <p className="text-sm leading-relaxed text-ink">
                  {t('invitationRegistered.notice')}
                </p>
              </div>
            )}
            {registeredNotice && !invitationRegisteredNotice && (
              <div
                role="status"
                className="mt-6 flex items-start gap-2.5 rounded-lg border border-accent/40 bg-accent-soft px-4 py-3"
              >
                <Mail aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-accent" />
                <p className="text-sm leading-relaxed text-ink">{t('registered.notice')}</p>
              </div>
            )}
            <div className="mt-8">
              <LoginForm
                onLoginStart={() => {
                  loginStarted.current = true;
                }}
              />
            </div>
            <p className="mt-6 text-sm leading-relaxed text-ink-muted">
              {t('register.prompt')}{' '}
              <Link
                href="/register"
                className="font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
              >
                {t('register.link')}
              </Link>
            </p>
            <p className="mt-6 text-sm leading-relaxed text-ink-muted lg:hidden">
              {t('brandPanel.note')}
            </p>
          </div>
        </main>
      </div>
    </div>
  );
}
