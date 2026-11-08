'use client';

import { useTranslations } from 'next-intl';
import { formatMoney, isStrictlyBelow } from '@/lib/billing/money';
import type { Wallet } from '@/lib/billing/schemas';

const reviewReasonKeys: Record<
  string,
  'refundPartial' | 'refundMismatch' | 'disputePartial' | 'unknown'
> = {
  refund_partial: 'refundPartial',
  refund_mismatch: 'refundMismatch',
  dispute_partial: 'disputePartial',
};

type ReviewReasonKey = 'refundPartial' | 'refundMismatch' | 'disputePartial' | 'unknown';

function reviewReasonKey(reason: string | null | undefined): ReviewReasonKey | null {
  if (reason === null || reason === undefined) {
    return null;
  }
  return reviewReasonKeys[reason] ?? 'unknown';
}

export type WalletSectionProps = {
  wallet: Wallet;
};

export function WalletSection({ wallet }: WalletSectionProps) {
  const t = useTranslations('billing');
  const reviewReason = reviewReasonKey(wallet.financial_review_reason);

  return (
    <section
      role="region"
      aria-label={t('wallet.title')}
      className="flex flex-col gap-5 rounded-lg border border-border bg-surface px-6 py-6 shadow-[0_1px_2px_rgba(35,37,29,0.06)]"
    >
      <dl className="flex flex-col gap-3">
        <div className="flex flex-col gap-1">
          <dt className="text-sm text-ink-muted">{t('wallet.availableLabel')}</dt>
          <dd className="text-4xl leading-tight font-semibold text-ink">
            {formatMoney(wallet.available)}
          </dd>
        </div>
      </dl>
      {wallet.financial_state === 'review_required' && (
        <div
          role="status"
          className="flex flex-col gap-1 rounded-lg border border-accent/40 bg-accent-soft px-4 py-3"
        >
          <p className="text-base font-medium text-ink">{t('wallet.reviewTitle')}</p>
          <p className="text-sm leading-relaxed text-ink-muted">{t('wallet.reviewBody')}</p>
          {reviewReason !== null && (
            <p className="text-sm leading-relaxed text-ink-muted">
              {t(`wallet.reviewReason.${reviewReason}`)}
            </p>
          )}
        </div>
      )}
      {!wallet.enabled && (
        <div className="flex flex-col gap-1 rounded-lg border border-border bg-surface-muted px-4 py-3">
          <p className="text-base font-medium text-ink">{t('wallet.disabledTitle')}</p>
          <p className="text-sm leading-relaxed text-ink-muted">{t('wallet.disabledBody')}</p>
        </div>
      )}
      {wallet.enabled && !wallet.payments_configured && (
        <div className="flex flex-col gap-1 rounded-lg border border-border bg-surface-muted px-4 py-3">
          <p className="text-base font-medium text-ink">{t('wallet.paymentsNotConfiguredTitle')}</p>
          <p className="text-sm leading-relaxed text-ink-muted">
            {t('wallet.paymentsNotConfiguredBody')}
          </p>
        </div>
      )}
      {wallet.balance !== null && isStrictlyBelow(wallet.balance, '0.000000000000') && (
        <p role="alert" className="text-sm leading-relaxed text-danger">
          {t('wallet.negativeNote')}
        </p>
      )}
    </section>
  );
}
