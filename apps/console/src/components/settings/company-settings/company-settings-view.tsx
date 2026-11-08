'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useCallback, useEffect, useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { CompanyInvitationCreateAction } from '@/components/settings/company-settings/company-invitation-create-action';
import { CompanyInvitationsManager } from '@/components/settings/company-settings/company-invitations-manager';
import { CompanyMembersManager } from '@/components/settings/company-settings/company-members-manager';
import { SettingsBreadcrumb } from '@/components/settings/settings-breadcrumb';
import type { ApiError } from '@/lib/api/errors';
import type { AuthUser } from '@/lib/auth/schemas';
import { listCompanies } from '@/lib/tenancy/service';
import { clearCompanyManagementCache, companyQueryKey } from '@/lib/tenancy/query-keys';
import type { Company } from '@/lib/tenancy/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';

export function CompanySettingsView({ user }: { user: AuthUser }) {
  const t = useTranslations('settings.company');
  const tCommon = useTranslations('common');
  const tTenancy = useTranslations('tenancy');
  const context = useProjectContext();
  const queryClient = useQueryClient();
  const [revalidatingCompanyId, setRevalidatingCompanyId] = useState<string | null>(null);
  const [invitationsPage, setInvitationsPage] = useState(1);
  const companiesQuery = useQuery<Company[], ApiError>({
    queryKey: companyQueryKey(),
    queryFn: ({ signal }) => listCompanies({ signal }),
    enabled: user.email_verified,
    refetchOnMount: 'always',
    retry: false,
  });

  const handleSelfMembershipChange = useCallback(() => {
    if (context.companyId === null) {
      return;
    }
    setRevalidatingCompanyId(context.companyId);
  }, [context.companyId]);

  const accessRevalidating = revalidatingCompanyId !== null;

  useEffect(() => {
    if (revalidatingCompanyId === null) {
      return;
    }
    void (async () => {
      await clearCompanyManagementCache(queryClient, revalidatingCompanyId);
      await queryClient.invalidateQueries({ queryKey: companyQueryKey() });
      setRevalidatingCompanyId(null);
    })();
  }, [revalidatingCompanyId, queryClient]);

  if (!user.email_verified) {
    return (
      <ResourceState
        variant="error"
        title={tCommon('errors.titles.emailNotVerified')}
        description={tCommon('errors.emailNotVerified')}
      />
    );
  }

  if (context.status === 'loading') {
    return <ResourceState variant="loading" title={t('loading')} />;
  }

  if (context.status === 'error') {
    return context.error === null ? (
      <ResourceState variant="loading" title={t('loading')} />
    ) : (
      <ResourceErrorState error={context.error} onRetry={context.reload} />
    );
  }

  if (context.status === 'company-not-found') {
    return (
      <ResourceState
        variant="error"
        title={tTenancy('states.companyNotFoundTitle')}
        description={tTenancy('states.companyNotFoundBody')}
      />
    );
  }

  if (
    context.status === 'empty-companies' ||
    context.companyId === null ||
    context.company === null
  ) {
    return (
      <ResourceState
        variant="empty"
        title={tTenancy('states.emptyCompaniesTitle')}
        description={tTenancy('states.emptyCompaniesBody')}
      />
    );
  }

  if (companiesQuery.isPending || !companiesQuery.isFetchedAfterMount) {
    return <ResourceState variant="loading" title={t('loading')} />;
  }

  if (companiesQuery.isError && companiesQuery.error !== null) {
    return (
      <ResourceErrorState
        error={companiesQuery.error}
        onRetry={() => void companiesQuery.refetch()}
      />
    );
  }

  const company = companiesQuery.data?.find((candidate) => candidate.id === context.companyId);
  if (company === undefined) {
    return (
      <ResourceState
        variant="error"
        title={tTenancy('states.companyNotFoundTitle')}
        description={tTenancy('states.companyNotFoundBody')}
      />
    );
  }

  const canManage = user.is_super_admin || company.role === 'admin';
  if (!canManage) {
    return (
      <ResourceState
        variant="error"
        title={t('accessDeniedTitle')}
        description={t('accessDeniedBody')}
      />
    );
  }

  if (accessRevalidating) {
    return <ResourceState variant="loading" title={t('accessRevalidating')} />;
  }

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <SettingsBreadcrumb section="company" />
          <div className="ms-auto">
            <CompanyInvitationCreateAction
              key={`invitation-create:${user.id}:${context.companyId}`}
              companyId={context.companyId}
              userId={user.id}
              onCreated={() => setInvitationsPage(1)}
            />
          </div>
        </div>
        <div className="flex flex-col gap-1">
          <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
            {t('title')}
          </h1>
          <p className="text-base leading-relaxed text-ink-muted">
            {t('description', { name: company.name })}
          </p>
        </div>
      </header>
      <CompanyInvitationsManager
        key={`invitations:${user.id}:${context.companyId}`}
        companyId={context.companyId}
        userId={user.id}
        page={invitationsPage}
        onPageChange={setInvitationsPage}
      />
      <CompanyMembersManager
        key={`members:${user.id}:${context.companyId}`}
        companyId={context.companyId}
        userId={user.id}
        onSelfMembershipChange={handleSelfMembershipChange}
      />
    </div>
  );
}
