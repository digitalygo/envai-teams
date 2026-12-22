'use client';

import { useIsFetching, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { AutoRechargeSection } from '@/components/billing/auto-recharge-section';
import { RechargeCard } from '@/components/billing/recharge-card';
import { TransactionsSection } from '@/components/billing/transactions-section';
import { WalletSection } from '@/components/billing/wallet-section';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { DataRefreshButton } from '@/components/data-refresh-button';
import { sessionViewFor, useSession } from '@/lib/auth/hooks';
import Link from 'next/link';
import { ApiError } from '@/lib/api/errors';
import { billingWalletQueryKey, getWallet } from '@/lib/billing/service';
import type { Wallet } from '@/lib/billing/schemas';
import { useProjectContext } from '@/lib/tenancy/project-context';
import { managementQueryKey } from '@/lib/tenancy/query-keys';
import { guardNavigationClick } from '@/lib/tenancy/navigation-guard';

export function BillingView() {
  const t = useTranslations('billing');
  const tTenancy = useTranslations('tenancy');
  const tCommon = useTranslations('common');
  const queryClient = useQueryClient();
  const sessionView = sessionViewFor(useSession());
  const context = useProjectContext();

  const user = sessionView.status === 'authenticated' ? sessionView.user : null;
  const companyId = context.companyId;
  const userId = user?.id ?? '';
  const canManageWallet =
    user !== null &&
    user.email_verified &&
    (user.is_super_admin || context.company?.role === 'admin');
  const walletEnabled = canManageWallet && companyId !== null && user !== null;

  const walletQuery = useQuery<Wallet, ApiError>({
    queryKey: billingWalletQueryKey({ companyId: companyId ?? '', userId }),
    queryFn: ({ signal }) => getWallet({ companyId: companyId ?? '', signal }),
    enabled: walletEnabled,
  });

  const transactionsQueryPrefix = managementQueryKey(
    { companyId: companyId ?? '' },
    'billing',
    userId,
    'transactions',
  );
  const transactionsFetching = useIsFetching({ queryKey: transactionsQueryPrefix });

  if (user === null) {
    return null;
  }

  function refresh(): void {
    void walletQuery.refetch();
    void queryClient.refetchQueries({ queryKey: transactionsQueryPrefix });
  }

  const header = (
    <header className="flex flex-wrap items-start justify-between gap-4">
      <div className="flex flex-col gap-1">
        <h1 className="text-[1.75rem] leading-tight font-semibold tracking-tight text-balance">
          {t('title')}
        </h1>
        {context.company !== null && (
          <p className="text-base leading-relaxed text-ink-muted">
            {t('companyLabel', { name: context.company.name })}
          </p>
        )}
      </div>
      {canManageWallet && companyId !== null && (
        <DataRefreshButton
          label={t('refresh')}
          refreshing={walletQuery.isFetching || transactionsFetching > 0}
          onRefresh={refresh}
        />
      )}
    </header>
  );

  if (!user.email_verified) {
    return (
      <div className="flex flex-col gap-8">
        {header}
        <ResourceState
          variant="error"
          title={tCommon('errors.titles.emailNotVerified')}
          description={tCommon('errors.emailNotVerified')}
        />
      </div>
    );
  }

  if (context.status === 'loading') {
    return (
      <div className="flex flex-col gap-8">
        {header}
        <ResourceState variant="loading" title={t('states.loading')} />
      </div>
    );
  }

  if (context.status === 'error') {
    return (
      <div className="flex flex-col gap-8">
        {header}
        {context.error === null ? (
          <ResourceState variant="loading" title={t('states.loading')} />
        ) : (
          <ResourceErrorState error={context.error} onRetry={context.reload} />
        )}
      </div>
    );
  }

  if (context.status === 'company-not-found') {
    return (
      <div className="flex flex-col gap-8">
        {header}
        <ResourceState
          variant="error"
          title={tTenancy('states.companyNotFoundTitle')}
          description={tTenancy('states.companyNotFoundBody')}
        />
      </div>
    );
  }

  if (context.status === 'empty-companies' || companyId === null) {
    return (
      <div className="flex flex-col gap-8">
        {header}
        <ResourceState
          variant="empty"
          title={t('states.emptyCompaniesTitle')}
          description={t('states.emptyCompaniesBody')}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-8">
      {header}
      {canManageWallet ? (
        walletQuery.isPending ? (
          <ResourceState variant="loading" title={t('states.loading')} />
        ) : walletQuery.isError && walletQuery.error !== null ? (
          <ResourceErrorState
            error={walletQuery.error}
            onRetry={() => void walletQuery.refetch()}
          />
        ) : walletQuery.data === undefined ? null : (
          <>
            <WalletSection wallet={walletQuery.data} />
            <div className="grid grid-cols-1 items-stretch gap-6 sm:grid-cols-2">
              <RechargeCard
                key={`topup:${user.id}:${companyId}`}
                companyId={companyId}
                userId={user.id}
                wallet={walletQuery.data}
              />
              <AutoRechargeSection
                key={`auto:${user.id}:${companyId}`}
                companyId={companyId}
                userId={user.id}
                wallet={walletQuery.data}
              />
            </div>
            <TransactionsSection companyId={companyId} userId={user.id} />
          </>
        )
      ) : (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <p className="text-sm leading-relaxed text-ink-muted">{t('wallet.forbiddenNote')}</p>
          <Link
            href={context.projectHrefFor('/settings/project')}
            onClick={guardNavigationClick}
            className="text-sm font-medium text-accent underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent focus-visible:ring-offset-2 focus-visible:ring-offset-page"
          >
            {t('limits.projectSettingsLink')}
          </Link>
        </div>
      )}
    </div>
  );
}
