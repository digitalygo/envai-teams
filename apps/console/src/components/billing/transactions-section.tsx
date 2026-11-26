'use client';

import { useQuery } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useState } from 'react';
import { ResourceErrorState, ResourceState } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ApiError } from '@/lib/api/errors';
import { formatUtcDateTime } from '@/lib/format-date';
import { formatMoney } from '@/lib/billing/money';
import { billingTransactionsQueryKey, listTransactions } from '@/lib/billing/service';
import type { Transaction, TransactionPage } from '@/lib/billing/schemas';

const pageSize = 10;

function TransactionRow({ transaction }: { transaction: Transaction }) {
  const t = useTranslations('billing.transactions');
  return (
    <li className="flex flex-col gap-2 border-b border-border px-4 py-4 last:border-b-0 sm:px-6">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <p className="text-sm font-medium text-ink">{t(`kind.${transaction.kind}`)}</p>
        <p className="text-base font-semibold text-ink">{formatMoney(transaction.amount)}</p>
      </div>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm text-ink-muted">
        <span>{formatUtcDateTime(transaction.created_at)}</span>
        <span>{transaction.status}</span>
      </div>
      {transaction.credit_amount !== undefined && (
        <details className="rounded-lg border border-border px-3 py-2">
          <summary className="cursor-pointer text-sm font-medium text-ink">
            {t('detailsAction')}
          </summary>
          <dl className="mt-2 flex flex-col gap-1 text-sm">
            <div className="flex justify-between gap-2">
              <dt className="text-ink-muted">{t('creditAmount')}</dt>
              <dd className="text-ink">{formatMoney(transaction.credit_amount)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-ink-muted">{t('amountPaid')}</dt>
              <dd className="text-ink">{formatMoney(transaction.amount_paid ?? null)}</dd>
            </div>
            <div className="flex justify-between gap-2">
              <dt className="text-ink-muted">{t('taxAmount')}</dt>
              <dd className="text-ink">{formatMoney(transaction.tax_amount ?? null)}</dd>
            </div>
          </dl>
        </details>
      )}
    </li>
  );
}

export type TransactionsSectionProps = {
  companyId: string;
  userId: string;
};

export function TransactionsSection({ companyId, userId }: TransactionsSectionProps) {
  const t = useTranslations('billing');
  const [page, setPage] = useState(1);
  const scope = { companyId, userId };

  const transactionsQuery = useQuery<TransactionPage, ApiError>({
    queryKey: billingTransactionsQueryKey(scope, page),
    queryFn: ({ signal }) => listTransactions({ companyId, page, perPage: pageSize, signal }),
  });

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('transactions.title')}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        {transactionsQuery.isPending ? (
          <ResourceState variant="loading" title={t('states.limitsLoading')} compact />
        ) : transactionsQuery.isError && transactionsQuery.error !== null ? (
          <ResourceErrorState
            error={transactionsQuery.error}
            onRetry={() => void transactionsQuery.refetch()}
          />
        ) : (transactionsQuery.data?.data.length ?? 0) === 0 ? (
          <ResourceState
            variant="empty"
            title={t('transactions.emptyTitle')}
            description={t('transactions.emptyBody')}
            compact
          />
        ) : (
          <>
            <ul
              aria-label={t('transactions.tableLabel')}
              className="flex flex-col rounded-lg border border-border"
            >
              {(transactionsQuery.data?.data ?? []).map((transaction) => (
                <TransactionRow key={transaction.id} transaction={transaction} />
              ))}
            </ul>
            <div className="flex flex-wrap items-center gap-3">
              <Button
                variant="secondary"
                size="sm"
                disabled={page <= 1}
                onClick={() => setPage((current) => Math.max(1, current - 1))}
              >
                {t('transactions.previous')}
              </Button>
              <p className="text-sm text-ink-muted">
                {t('transactions.page', {
                  current: page,
                  total: transactionsQuery.data?.meta.last_page ?? page,
                })}
              </p>
              <Button
                variant="secondary"
                size="sm"
                disabled={page >= (transactionsQuery.data?.meta.last_page ?? page)}
                onClick={() => setPage((current) => current + 1)}
              >
                {t('transactions.next')}
              </Button>
            </div>
          </>
        )}
      </CardContent>
    </Card>
  );
}
