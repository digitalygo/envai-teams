'use client';

import { useTranslations } from 'next-intl';
import {
  formatBillingAmount,
  formatBillingReset,
  type ChatBillingNotice,
} from '@/lib/test-chat/billing';

const reasonKeys = new Set([
  'limit_reached',
  'limit_insufficient',
  'limit_reserved',
  'credit_exhausted',
  'credit_reserved',
  'credit_insufficient',
  'credit_unavailable',
  'financial_review_required',
]);

function reasonKey(reason: string): string {
  return reasonKeys.has(reason) ? reason : 'unknown';
}

export function ChatBillingNoticeBanner({ notice }: { notice: ChatBillingNotice }) {
  const t = useTranslations('testChat.billing');
  const reason = reasonKey(notice.reason);
  const scopeKey =
    notice.scope === 'company' ? 'company' : notice.scope === 'project' ? 'project' : 'apiKey';
  const amount = notice.amount === null ? null : formatBillingAmount(notice.amount);
  const remaining = notice.remaining === null ? null : formatBillingAmount(notice.remaining);
  const reset =
    notice.type === 'billing.limit_reached' && notice.resetAt !== null
      ? formatBillingReset(notice.resetAt)
      : null;
  const isLimit = notice.type === 'billing.limit_reached';
  return (
    <section
      role="status"
      aria-live="polite"
      data-testid="billing-notice"
      className="min-w-0 break-words rounded-xl border border-accent/40 bg-accent-soft p-4 text-sm"
    >
      <p className="font-semibold">{t(`reasons.${reason}.title`)}</p>
      <p className="mt-1">{t(`reasons.${reason}.body`, { scope: t(`scope.${scopeKey}`) })}</p>
      {amount !== null && <p className="mt-1">{t('limitAmount', { amount })}</p>}
      {remaining !== null && <p className="mt-1">{t('limitRemaining', { remaining })}</p>}
      {isLimit &&
        (reset !== null ? (
          <p className="mt-1">{t('resetAt', { reset })}</p>
        ) : (
          <p className="mt-1">{t('resetNone')}</p>
        ))}
      <p className="mt-2">{t(`action.${scopeKey}`)}</p>
      <p className="mt-1">{t('manualResend')}</p>
    </section>
  );
}
