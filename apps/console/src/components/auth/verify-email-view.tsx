'use client';

import { AlertTriangle, CircleCheck, LoaderCircle } from 'lucide-react';
import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { BrandMark } from '@/components/brand-mark';
import { Button } from '@/components/ui/button';
import { resolveVerificationTarget } from '@/lib/auth/email-verification';
import { ApiError, type ApiErrorKind } from '@/lib/api/errors';
import { verifyEmailFromSignedUrl } from '@/lib/auth/service';
import { cn } from '@/lib/cn';

const redirectDelayMs = 10_000;

const redirectCountdownStart = redirectDelayMs / 1000;

type VerificationState =
  | { name: 'verifying' }
  | { name: 'success' }
  | { name: 'invalid-link' }
  | { name: 'expired' }
  | { name: 'network-error' }
  | { name: 'server-error' };

type RedirectTimers = { timeout: number; interval: number };

const loginLinkClassName =
  'font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page';

function stateForError(error: unknown): VerificationState {
  const kind: ApiErrorKind = error instanceof ApiError ? error.kind : 'server';
  switch (kind) {
    case 'network':
      return { name: 'network-error' };
    case 'unauthenticated':
    case 'forbidden':
    case 'notFound':
    case 'validation':
      return { name: 'expired' };
    default:
      return { name: 'server-error' };
  }
}

function graphicFor(state: VerificationState): { icon: ReactNode; tone: string } {
  switch (state.name) {
    case 'verifying':
      return {
        icon: <LoaderCircle aria-hidden="true" className="size-7 animate-spin" />,
        tone: 'bg-accent-soft text-accent',
      };
    case 'success':
      return {
        icon: <CircleCheck aria-hidden="true" className="size-7" />,
        tone: 'bg-success-soft text-success',
      };
    default:
      return {
        icon: <AlertTriangle aria-hidden="true" className="size-7" />,
        tone: 'bg-danger-soft text-danger',
      };
  }
}

export function VerifyEmailView() {
  const t = useTranslations('verifyEmail');
  const router = useRouter();
  const routerRef = useRef(router);
  const fragmentRef = useRef<string | null>(null);
  const signedUrlRef = useRef<string | null>(null);
  const requestRef = useRef<Promise<void> | null>(null);
  const redirectTimersRef = useRef<RedirectTimers | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<VerificationState>({ name: 'verifying' });
  const [secondsLeft, setSecondsLeft] = useState(redirectCountdownStart);

  useEffect(() => {
    routerRef.current = router;
  }, [router]);

  const clearRedirectTimers = useCallback(() => {
    const timers = redirectTimersRef.current;
    if (timers === null) {
      return;
    }
    window.clearTimeout(timers.timeout);
    window.clearInterval(timers.interval);
    redirectTimersRef.current = null;
  }, []);

  useEffect(() => () => clearRedirectTimers(), [clearRedirectTimers]);

  useEffect(() => {
    function startRedirectTimers() {
      if (redirectTimersRef.current !== null) {
        return;
      }
      setSecondsLeft(redirectCountdownStart);
      const interval = window.setInterval(() => {
        setSecondsLeft((current) => Math.max(current - 1, 1));
      }, 1000);
      const timeout = window.setTimeout(() => {
        routerRef.current.replace('/login');
      }, redirectDelayMs);
      redirectTimersRef.current = { timeout, interval };
    }

    if (fragmentRef.current === null) {
      fragmentRef.current = window.location.hash;
      window.history.replaceState(null, '', window.location.pathname + window.location.search);
      signedUrlRef.current = resolveVerificationTarget(fragmentRef.current, window.location.origin);
    }
    const signedUrl = signedUrlRef.current;
    if (signedUrl === null) {
      setState({ name: 'invalid-link' });
      return;
    }
    let active = true;
    setState({ name: 'verifying' });
    if (requestRef.current === null) {
      requestRef.current = verifyEmailFromSignedUrl(signedUrl);
    }
    requestRef.current.then(
      () => {
        if (!active) {
          return;
        }
        setState({ name: 'success' });
        startRedirectTimers();
      },
      (error: unknown) => {
        if (!active) {
          return;
        }
        requestRef.current = null;
        setState(stateForError(error));
      },
    );
    return () => {
      active = false;
    };
  }, [attempt]);

  function handleRetry() {
    if (signedUrlRef.current === null) {
      return;
    }
    requestRef.current = null;
    setAttempt((current) => current + 1);
  }

  const graphic = graphicFor(state);
  const title =
    state.name === 'verifying'
      ? t('verifying.title')
      : state.name === 'success'
        ? t('success.title')
        : state.name === 'invalid-link'
          ? t('invalid.title')
          : state.name === 'expired'
            ? t('expired.title')
            : t('errors.title');
  const body =
    state.name === 'verifying'
      ? t('verifying.body')
      : state.name === 'success'
        ? t('success.body')
        : state.name === 'invalid-link'
          ? t('invalid.body')
          : state.name === 'expired'
            ? t('expired.body')
            : state.name === 'network-error'
              ? t('errors.network')
              : t('errors.server');
  const isRetryable = state.name === 'network-error' || state.name === 'server-error';
  const liveRegionRole =
    state.name === 'verifying' ? 'status' : state.name === 'success' ? undefined : 'alert';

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
          <div className="flex w-full max-w-md flex-col gap-8">
            <div role={liveRegionRole} className="flex flex-col gap-4">
              <div
                aria-hidden="true"
                className={cn('flex size-14 items-center justify-center rounded-2xl', graphic.tone)}
              >
                {graphic.icon}
              </div>
              <h1 className="text-3xl font-semibold tracking-tight text-balance">{title}</h1>
              <p className="text-base leading-relaxed text-ink-muted">{body}</p>
            </div>
            {state.name === 'success' && (
              <p role="status" className="text-sm leading-relaxed text-ink-muted">
                {t('success.countdown', { count: secondsLeft })}
              </p>
            )}
            {isRetryable && (
              <Button variant="primary" onClick={handleRetry}>
                {t('errors.retry')}
              </Button>
            )}
            <p className="text-sm leading-relaxed text-ink-muted">
              <Link href="/login" onClick={clearRedirectTimers} className={loginLinkClassName}>
                {t('login')}
              </Link>
            </p>
          </div>
        </main>
      </div>
    </div>
  );
}
