'use client';

import { useQueryClient } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import { Suspense, useEffect, useRef, type ReactNode } from 'react';
import { SaveOutcomeProvider } from '@/components/save-outcome';
import { FullStatus } from '@/components/full-status';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { EmailVerificationBanner } from '@/components/shell/email-verification-banner';
import { ManagementUserProvider } from '@/components/shell/management-user';
import { ProjectDeletionFeedback } from '@/components/settings/project-settings/deletion-feedback';
import { clearDeletionFeedback } from '@/lib/project-settings/deletion-feedback';
import { ShellHeader } from '@/components/shell/shell-header';
import { ShellSidebar } from '@/components/shell/shell-sidebar';
import { clearCachedSession, sessionViewFor, useSession } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
import { setAppearancePreference } from '@/lib/theme/appearance';
import { useAppearancePreference, useResolvedAppearance } from '@/lib/theme/use-appearance';
import { confirmNavigationLeave } from '@/lib/tenancy/navigation-guard';
import { ProjectProvider, useProjectContext } from '@/lib/tenancy/project-context';

export type ManagementShellChildren = ReactNode | ((user: AuthUser) => ReactNode);

export type ManagementShellProps = {
  projectScoped?: boolean;
  children: ManagementShellChildren;
};

function renderChildren(children: ManagementShellChildren, user: AuthUser): ReactNode {
  return typeof children === 'function' ? children(user) : children;
}

function ShellContentPending() {
  const tCommon = useTranslations('common');
  return (
    <div
      role="status"
      aria-busy="true"
      className="flex items-center gap-2 py-3 text-sm text-ink-muted"
    >
      <LoaderCircle aria-hidden="true" className="size-4 animate-spin" />
      <span className="sr-only">{tCommon('status.loadingContent')}</span>
    </div>
  );
}

function ProjectScopedContent({
  user,
  children,
}: {
  user: AuthUser;
  children: ManagementShellChildren;
}) {
  const t = useTranslations('tenancy');
  const tCommon = useTranslations('common');
  const router = useRouter();
  const context = useProjectContext();
  const redirectStarted = useRef(false);

  useEffect(() => {
    if (user.email_verified || redirectStarted.current) {
      return;
    }
    redirectStarted.current = true;
    router.replace('/account');
  }, [user.email_verified, router]);

  if (!user.email_verified) {
    return <ResourceState variant="loading" title={tCommon('status.redirecting')} />;
  }
  const content = (() => {
    switch (context.status) {
      case 'loading':
        return <ResourceState variant="loading" title={t('states.loadingTitle')} />;
      case 'error':
        return context.error === null ? (
          <ResourceState variant="loading" title={t('states.loadingTitle')} />
        ) : (
          <ResourceErrorState error={context.error} onRetry={context.reload} />
        );
      case 'company-not-found':
        return (
          <ResourceState
            variant="error"
            title={t('states.companyNotFoundTitle')}
            description={t('states.companyNotFoundBody')}
          />
        );
      case 'project-not-found':
        return (
          <ResourceState
            variant="error"
            title={t('states.projectNotFoundTitle')}
            description={t('states.projectNotFoundBody')}
          />
        );
      case 'empty-companies':
        return (
          <ResourceState
            variant="empty"
            title={t('states.emptyCompaniesTitle')}
            description={t('states.emptyCompaniesBody')}
          />
        );
      case 'no-projects':
        return (
          <ResourceState
            variant="empty"
            title={t('states.noProjectsTitle')}
            description={t('states.noProjectsBody')}
            action={
              context.canCreateProject && context.createProjectHref !== null
                ? {
                    label: t('createProject.action'),
                    onClick: () => {
                      if (context.createProjectHref === null || !confirmNavigationLeave()) {
                        return;
                      }
                      router.push(context.createProjectHref);
                    },
                  }
                : undefined
            }
          />
        );
      default:
        return <>{renderChildren(children, user)}</>;
    }
  })();

  return (
    <>
      <ProjectDeletionFeedback userId={user.id} />
      {content}
    </>
  );
}

export function ManagementShell({ projectScoped = true, children }: ManagementShellProps) {
  const t = useTranslations('shell');
  const tCommon = useTranslations('common');
  const router = useRouter();
  const queryClient = useQueryClient();
  const session = useSession();
  const sessionView = sessionViewFor(session);
  const expiryHandled = useRef(false);
  const pathname = usePathname();
  const search = useSearchParams();
  const { refetch: refetchSession } = session;
  const entryPathname = useRef(pathname);
  const themePreference = useAppearancePreference();
  const themeMode = useResolvedAppearance();

  useEffect(() => {
    if (pathname === entryPathname.current) {
      return;
    }
    entryPathname.current = pathname;
    void refetchSession();
  }, [pathname, refetchSession]);

  useEffect(() => {
    if (sessionView.status !== 'unauthenticated' || expiryHandled.current) {
      return;
    }
    expiryHandled.current = true;
    clearDeletionFeedback();
    void clearCachedSession(queryClient).then(() => {
      router.replace('/login');
    });
  }, [sessionView.status, queryClient, router]);

  if (sessionView.status === 'loading') {
    return <FullStatus pending message={tCommon('status.loading')} />;
  }
  if (sessionView.status === 'unauthenticated') {
    return <FullStatus message={t('sessionExpired')} />;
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

  const user = sessionView.user;
  return (
    <ManagementUserProvider user={user}>
      <ProjectProvider user={user} projectScoped={projectScoped}>
        <div
          data-console-theme={themeMode}
          className="flex min-h-dvh flex-col bg-page text-ink lg:flex-row"
        >
          <a
            href="#console-content"
            className="sr-only z-30 rounded-lg bg-surface px-4 py-3 text-accent focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:ring-2 focus:ring-accent"
          >
            {t('skipToContent')}
          </a>
          <ShellSidebar user={user} />
          <div className="flex min-w-0 flex-1 flex-col">
            <ShellHeader
              themeMode={themeMode}
              onThemeModeChange={setAppearancePreference}
              automaticTheme={themePreference === 'system'}
              onAutomaticTheme={() => setAppearancePreference('system')}
            />
            <main
              id="console-content"
              tabIndex={-1}
              className="mx-auto flex w-full max-w-7xl flex-1 scroll-mt-36 flex-col gap-8 [overflow-anchor:none] px-4 py-6 outline-none sm:px-6 lg:scroll-mt-24 lg:px-10 lg:py-8"
            >
              <SaveOutcomeProvider route={`${pathname}?${search.toString()}`}>
                {!user.email_verified && <EmailVerificationBanner />}
                <Suspense fallback={<ShellContentPending />}>
                  {projectScoped ? (
                    <ProjectScopedContent user={user}>{children}</ProjectScopedContent>
                  ) : (
                    renderChildren(children, user)
                  )}
                </Suspense>
              </SaveOutcomeProvider>
            </main>
          </div>
        </div>
      </ProjectProvider>
    </ManagementUserProvider>
  );
}
