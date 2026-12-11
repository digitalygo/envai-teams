'use client';

import { useEffect, useRef } from 'react';
import { useTranslations } from 'next-intl';
import { useRouter, useSearchParams } from 'next/navigation';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';
import { buildScopedHref, useProjectContext } from '@/lib/tenancy/project-context';

type LegacyBillingTargetArgs = {
  emailVerified: boolean;
  isSuperAdmin: boolean;
  companyRole: 'user' | 'admin' | null | undefined;
  selectedCompanyId: string | null;
  projects: readonly { id: string }[];
  projectId: string | null;
  requestedCompanyId: string | null;
  requestedProjectId: string | null;
  searchParams: URLSearchParams;
};

export function legacyBillingTarget(args: LegacyBillingTargetArgs): string {
  const companyId =
    args.requestedCompanyId === null || args.requestedCompanyId === ''
      ? args.selectedCompanyId
      : args.requestedCompanyId;
  const canManageWallet = args.isSuperAdmin || args.companyRole === 'admin';
  const companySettings = !args.emailVerified || args.selectedCompanyId === null || canManageWallet;

  return buildScopedHref({
    path: companySettings ? '/settings/company/billing' : '/settings/project',
    searchParams: args.searchParams,
    companyId,
    projectId: companySettings
      ? null
      : args.requestedProjectId !== null && args.requestedProjectId !== ''
        ? args.requestedProjectId
        : (args.projectId ?? args.projects[0]?.id ?? null),
  });
}

export function BillingBookmarkRedirect() {
  const t = useTranslations('common');
  const router = useRouter();
  const searchParams = useSearchParams();
  const requestedCompanyId = searchParams.get('company');
  const requestedProjectId = searchParams.get('project');
  const sessionView = sessionViewFor(useSession());
  const context = useProjectContext();
  const redirectStarted = useRef(false);

  useEffect(() => {
    if (sessionView.status !== 'authenticated' || redirectStarted.current) {
      return;
    }

    if (
      sessionView.user.email_verified &&
      (context.status === 'loading' || context.status === 'error')
    ) {
      return;
    }

    const target = legacyBillingTarget({
      emailVerified: sessionView.user.email_verified,
      isSuperAdmin: sessionView.user.is_super_admin,
      companyRole: context.company?.role,
      selectedCompanyId: context.companyId,
      projects: context.projects,
      projectId: context.projectId,
      requestedCompanyId,
      requestedProjectId,
      searchParams: new URLSearchParams(searchParams.toString()),
    });

    redirectStarted.current = true;
    router.replace(target);
  }, [
    context.company,
    context.companyId,
    context.projects,
    context.projectId,
    context.status,
    requestedCompanyId,
    requestedProjectId,
    router,
    searchParams,
    sessionView,
  ]);

  if (sessionView.status === 'authenticated' && sessionView.user.email_verified && context.error) {
    return <ResourceErrorState error={context.error} onRetry={context.reload} />;
  }

  return <ResourceState variant="loading" title={t('status.loading')} />;
}
