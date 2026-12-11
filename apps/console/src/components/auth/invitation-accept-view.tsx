'use client';

import { useTranslations } from 'next-intl';
import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';
import { InvitationRegisterForm } from '@/components/auth/invitation-register-form';
import { BrandMark } from '@/components/brand-mark';
import { FullStatus } from '@/components/full-status';
import { LoginForm } from '@/components/login/login-form';
import { Button } from '@/components/ui/button';
import type { ApiErrorKind } from '@/lib/api/errors';
import {
  sessionViewFor,
  useAcceptInvitation,
  useInvitationResolution,
  useSession,
} from '@/lib/auth/hooks';
import { parseInvitationToken } from '@/lib/auth/invitation';

type InvitationPhase = 'parsing' | 'missing' | 'ready';

function scrubFragment() {
  window.history.replaceState(null, '', window.location.pathname + window.location.search);
}

function emailsMatch(left: string, right: string): boolean {
  return left.trim().toLowerCase() === right.trim().toLowerCase();
}

function InvitationFlow({
  tokenRef,
  clearInvitationSecrets,
  onInvitationSecretsInvalidated,
}: {
  tokenRef: RefObject<string | null>;
  clearInvitationSecrets: () => void;
  onInvitationSecretsInvalidated: () => void;
}) {
  const t = useTranslations('registration');
  const tCommon = useTranslations('common');
  const router = useRouter();
  const session = useSession();
  const sessionView = sessionViewFor(session);
  const resolution = useInvitationResolution(() => tokenRef.current);
  const acceptInvitation = useAcceptInvitation(() => tokenRef.current);
  const previousIdentityRef = useRef<string | null>(null);
  const inlineLoginRef = useRef(false);
  const acceptPendingRef = useRef(false);
  const loginTitleRef = useRef<HTMLHeadingElement>(null);
  const [draftEpoch, setDraftEpoch] = useState(0);
  const [switchedToLogin, setSwitchedToLogin] = useState(false);
  const [acceptError, setAcceptError] = useState<ApiErrorKind | null>(null);
  const identity =
    sessionView.status === 'authenticated'
      ? sessionView.user.id
      : sessionView.status === 'unauthenticated'
        ? 'anonymous'
        : null;

  useEffect(() => {
    if (identity === null) {
      return;
    }
    const previous = previousIdentityRef.current;
    previousIdentityRef.current = identity;
    if (previous === null || previous === identity) {
      return;
    }
    const intendedInlineLogin = inlineLoginRef.current;
    inlineLoginRef.current = false;
    if (intendedInlineLogin && previous === 'anonymous') {
      return;
    }
    onInvitationSecretsInvalidated();
    setSwitchedToLogin(false);
    setAcceptError(null);
    setDraftEpoch((current) => current + 1);
  }, [identity, onInvitationSecretsInvalidated]);

  useEffect(() => {
    if (switchedToLogin) {
      loginTitleRef.current?.focus();
    }
  }, [switchedToLogin]);

  function acceptErrorMessage(kind: ApiErrorKind): string {
    switch (kind) {
      case 'csrf':
        return t('invite.errors.csrf');
      case 'validation':
        return t('invite.errors.invalidToken');
      case 'conflict':
        return t('invite.errors.alreadyMember');
      case 'rateLimit':
        return t('invite.errors.rateLimit');
      case 'network':
        return t('invite.errors.network');
      default:
        return t('invite.errors.server');
    }
  }

  function resolutionErrorMessage(kind: ApiErrorKind): string {
    switch (kind) {
      case 'validation':
        return t('invite.errors.invalidToken');
      case 'csrf':
        return t('invite.errors.csrf');
      case 'rateLimit':
        return t('invite.errors.rateLimit');
      case 'network':
        return t('invite.errors.network');
      default:
        return t('invite.errors.server');
    }
  }

  function handleAccept() {
    if (acceptPendingRef.current) {
      return;
    }
    setAcceptError(null);
    acceptPendingRef.current = true;
    acceptInvitation.mutate(undefined, {
      onSuccess: () => {
        clearInvitationSecrets();
        router.replace('/account');
      },
      onError: (error) => {
        setAcceptError(error.kind);
      },
      onSettled: () => {
        acceptPendingRef.current = false;
      },
    });
  }

  function handleRegistered() {
    clearInvitationSecrets();
    router.replace('/login?invitation_registered=1');
  }

  if (sessionView.status === 'loading') {
    return <FullStatus pending message={tCommon('status.loading')} />;
  }

  if (sessionView.status === 'failed') {
    return (
      <FullStatus
        tone="error"
        role="alert"
        message={
          sessionView.error.kind === 'network'
            ? t('invite.errors.network')
            : t('invite.errors.server')
        }
      />
    );
  }

  const header = (
    <div className="flex flex-col gap-3">
      <h1 className="text-2xl font-semibold tracking-tight text-balance">{t('invite.title')}</h1>
      <p className="text-base leading-relaxed text-ink-muted">{t('invite.intro')}</p>
    </div>
  );

  const resolutionState = resolution.state;
  if (resolutionState.status === 'idle' || resolutionState.status === 'pending') {
    return <FullStatus pending message={tCommon('status.loading')} />;
  }

  if (resolutionState.status === 'failed') {
    return (
      <div className="flex flex-col gap-8">
        {header}
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3">
          <p className="text-sm leading-relaxed text-danger">
            {resolutionErrorMessage(resolutionState.error.kind)}
          </p>
        </div>
        {resolutionState.error.kind === 'validation' ? (
          <Link
            href="/login"
            className="text-sm font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
          >
            {t('invite.missing.login')}
          </Link>
        ) : (
          <Button variant="secondary" onClick={resolution.retry}>
            {tCommon('actions.retry')}
          </Button>
        )}
      </div>
    );
  }

  const invitedEmail = resolutionState.resolution.email;
  const accountExists = resolutionState.resolution.account_exists;

  if (sessionView.status === 'authenticated') {
    if (!emailsMatch(sessionView.user.email, invitedEmail)) {
      return (
        <div className="flex flex-col gap-8">
          {header}
          <section
            aria-labelledby="invite-identity-heading"
            className="flex flex-col gap-4 rounded-lg border border-border bg-surface px-6 py-6"
          >
            <h2 id="invite-identity-heading" className="sr-only">
              {t('invite.identity.title')}
            </h2>
            <div
              role="alert"
              className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3"
            >
              <p className="text-sm leading-relaxed text-danger">
                {t('invite.errors.identityMismatch')}
              </p>
            </div>
            <Link
              href="/account"
              className="text-sm font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
            >
              {t('invite.account.action')}
            </Link>
          </section>
        </div>
      );
    }
    return (
      <div className="flex flex-col gap-8">
        {header}
        <section
          aria-labelledby="invite-accept-heading"
          className="flex flex-col gap-4 rounded-lg border border-border bg-surface px-6 py-6"
        >
          <h2 id="invite-accept-heading" className="sr-only">
            {t('invite.authenticated.accept')}
          </h2>
          <p className="text-base leading-relaxed text-ink">{t('invite.authenticated.body')}</p>
          {acceptError !== null && (
            <div
              role="alert"
              className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3"
            >
              <p className="text-sm leading-relaxed text-danger">
                {acceptErrorMessage(acceptError)}
              </p>
            </div>
          )}
          <Button
            variant="primary"
            disabled={acceptInvitation.isPending}
            aria-busy={acceptInvitation.isPending}
            onClick={handleAccept}
          >
            {acceptInvitation.isPending
              ? t('invite.authenticated.accepting')
              : t('invite.authenticated.accept')}
          </Button>
          {acceptError === 'conflict' && (
            <Link
              href="/account"
              className="text-sm font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
            >
              {t('invite.account.action')}
            </Link>
          )}
          <p role="status" className="sr-only">
            {acceptInvitation.isPending ? t('invite.authenticated.accepting') : ''}
          </p>
        </section>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-8">
      {header}
      {accountExists || switchedToLogin ? (
        <section
          aria-labelledby="invite-login-heading"
          className="flex flex-col gap-4 rounded-lg border border-border bg-surface px-6 py-6"
        >
          <h2
            id="invite-login-heading"
            ref={loginTitleRef}
            tabIndex={-1}
            className="text-xl font-semibold tracking-tight focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
          >
            {t('invite.login.title')}
          </h2>
          <p className="text-base leading-relaxed text-ink-muted">{t('invite.login.body')}</p>
          {switchedToLogin && (
            <div
              role="alert"
              className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3"
            >
              <p className="text-sm leading-relaxed text-danger">
                {t('invite.errors.accountExists')}
              </p>
            </div>
          )}
          <LoginForm
            key={`invite-login-${draftEpoch}`}
            invitedEmail={invitedEmail}
            onLoginStart={() => {
              inlineLoginRef.current = true;
            }}
            onLoginSuccess={() => {
              void session.refetch();
            }}
          />
        </section>
      ) : (
        <section
          aria-labelledby="invite-register-heading"
          className="flex flex-col gap-4 rounded-lg border border-border bg-surface px-6 py-6"
        >
          <h2 id="invite-register-heading" className="text-xl font-semibold tracking-tight">
            {t('invite.register.title')}
          </h2>
          <p className="text-base leading-relaxed text-ink-muted">{t('invite.register.body')}</p>
          <InvitationRegisterForm
            key={`invite-register-${draftEpoch}`}
            invitedEmail={invitedEmail}
            getToken={() => tokenRef.current}
            onAccountExists={() => {
              setSwitchedToLogin(true);
            }}
            onRegistered={handleRegistered}
          />
        </section>
      )}
    </div>
  );
}

export function InvitationAcceptView() {
  const t = useTranslations('registration');
  const tCommon = useTranslations('common');
  const [phase, setPhase] = useState<InvitationPhase>('parsing');
  const fragmentRef = useRef<string | null>(null);
  const tokenRef = useRef<string | null>(null);

  const clearInvitationSecrets = useCallback(() => {
    fragmentRef.current = null;
    tokenRef.current = null;
  }, []);
  const invalidateInvitationSecrets = useCallback(() => {
    clearInvitationSecrets();
    setPhase('missing');
  }, [clearInvitationSecrets]);

  useEffect(() => {
    if (fragmentRef.current === null) {
      fragmentRef.current = window.location.hash;
      scrubFragment();
    }
    tokenRef.current = parseInvitationToken(fragmentRef.current ?? '');
    setPhase(tokenRef.current === null ? 'missing' : 'ready');
    return () => {
      tokenRef.current = null;
    };
  }, []);

  return (
    <div className="flex min-h-dvh flex-col items-center px-4 py-10">
      <div className="flex w-full max-w-md flex-col gap-8">
        <BrandMark />
        {phase === 'parsing' && <FullStatus pending message={tCommon('status.loading')} />}
        {phase === 'missing' && (
          <FullStatus tone="error" role="alert" message={t('invite.missing.body')}>
            <Link
              href="/login"
              className="text-sm font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
            >
              {t('invite.missing.login')}
            </Link>
          </FullStatus>
        )}
        {phase === 'ready' && (
          <InvitationFlow
            tokenRef={tokenRef}
            clearInvitationSecrets={clearInvitationSecrets}
            onInvitationSecretsInvalidated={invalidateInvitationSecrets}
          />
        )}
      </div>
    </div>
  );
}
