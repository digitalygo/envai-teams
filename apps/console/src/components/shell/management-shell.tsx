'use client';

import { useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { useEffect, useRef, type ReactNode } from 'react';
import { FullStatus } from '@/components/full-status';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { EmailVerificationBanner } from '@/components/shell/email-verification-banner';
import { ShellHeader } from '@/components/shell/shell-header';
import { ShellSidebar } from '@/components/shell/shell-sidebar';
import { clearCachedSession, sessionViewFor, useSession } from '@/lib/auth/hooks';
import type { AuthUser } from '@/lib/auth/schemas';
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
}

export function ManagementShell({ projectScoped = true, children }: ManagementShellProps) {
  const t = useTranslations('shell');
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
    <ProjectProvider user={user} projectScoped={projectScoped}>
      <div className="flex min-h-dvh flex-col bg-page lg:flex-row">
        <ShellSidebar />
        <div className="flex min-w-0 flex-1 flex-col">
          <ShellHeader user={user} />
          <main className="mx-auto flex w-full max-w-6xl flex-1 flex-col gap-8 px-4 py-8 sm:px-6 lg:px-10">
            {!user.email_verified && <EmailVerificationBanner />}
            {projectScoped ? (
              <ProjectScopedContent user={user}>{children}</ProjectScopedContent>
            ) : (
              renderChildren(children, user)
            )}
          </main>
        </div>
      </div>
    </ProjectProvider>
  );
}
