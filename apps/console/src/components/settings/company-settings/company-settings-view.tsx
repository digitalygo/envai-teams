'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { CompanyInvitationsManager } from '@/components/settings/company-settings/company-invitations-manager';
import { SettingsBreadcrumb } from '@/components/settings/settings-breadcrumb';
import type { ApiError } from '@/lib/api/errors';
import type { AuthUser } from '@/lib/auth/schemas';
import { listCompanies } from '@/lib/tenancy/service';
import { companyQueryKey } from '@/lib/tenancy/query-keys';
import type { Company } from '@/lib/tenancy/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';

export function CompanySettingsView({ user }: { user: AuthUser }) {
  const t = useTranslations('settings.company');
  const tCommon = useTranslations('common');
  const tTenancy = useTranslations('tenancy');
  const context = useProjectContext();
  const companiesQuery = useQuery<Company[], ApiError>({
    queryKey: companyQueryKey(),
    queryFn: ({ signal }) => listCompanies({ signal }),
    enabled: user.email_verified,
    retry: false,
  });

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

  return (
    <div className="flex flex-col gap-8">
      <header className="flex flex-col gap-3">
        <SettingsBreadcrumb section="company" />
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
        key={`${user.id}:${context.companyId}`}
        companyId={context.companyId}
        userId={user.id}
      />
    </div>
  );
}
