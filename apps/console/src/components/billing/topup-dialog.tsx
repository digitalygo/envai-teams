'use client';

import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { CheckoutLink } from '@/components/billing/checkout-link';
import { useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { ApiError } from '@/lib/api/errors';
import { createTopup, quoteTopup, trustedCheckoutUrl } from '@/lib/billing/service';
import {
  emptyTopupFormState,
  topupCreditAmount,
  topupFormIssues,
  type TopupFormIssue,
  type TopupFormState,
} from '@/lib/billing/form-state';
import { formatMoney } from '@/lib/billing/money';
import type { TopupQuote } from '@/lib/billing/schemas';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type TopupDialogProps = {
  open: boolean;
  companyId: string;
  userId: string;
  onClose: () => void;
};

type CheckoutState = {
  topupId: string;
  url: string | null;
};

const issueKeys: Record<TopupFormIssue, string> = {
  creditAmountRequired: 'creditAmountRequired',
  creditAmountInvalid: 'creditAmountInvalid',
  creditAmountTooPrecise: 'creditAmountTooPrecise',
  creditAmountNegative: 'creditAmountNegative',
};

const fallbackError = new ApiError('server');

export function TopupDialog({ open, companyId, userId, onClose }: TopupDialogProps) {
  const t = useTranslations('billing.topup');
  const [form, setForm] = useState<TopupFormState>(emptyTopupFormState);
  const [issue, setIssue] = useState<TopupFormIssue | null>(null);
  const [quote, setQuote] = useState<TopupQuote | null>(null);
  const [checkout, setCheckout] = useState<CheckoutState | null>(null);
  const [pending, setPending] = useState<'quote' | 'topup' | null>(null);
  const [failure, setFailure] = useState<ApiError | null>(null);
  const summaryRef = useRef<HTMLDivElement>(null);
  const scopeTokenRef = useRef(`${userId}:${companyId}`);
  useEffect(() => {
    scopeTokenRef.current = `${userId}:${companyId}`;
  }, [userId, companyId]);

  const draftGuard = useDraftGuard({
    dirty: open && form.creditAmount.trim() !== '' && checkout === null,
    pending: pending !== null,
    message: t('leaveWarning'),
  });

  function fail(error: unknown): void {
    setFailure(error instanceof ApiError ? error : new ApiError('server'));
  }

  function showIssue(next: TopupFormIssue | null): void {
    setIssue(next);
    if (next !== null) {
      window.setTimeout(() => summaryRef.current?.focus(), 0);
    }
  }

  async function requestQuote(): Promise<void> {
    const detected = topupFormIssues(form);
    if (detected.length > 0) {
      showIssue(detected[0] ?? null);
      return;
    }
    showIssue(null);
    setFailure(null);
    const creditAmount = topupCreditAmount(form);
    if (creditAmount === null) {
      showIssue('creditAmountInvalid');
      return;
    }
    const token = scopeTokenRef.current;
    setPending('quote');
    try {
      const nextQuote = await quoteTopup({ companyId, creditAmount });
      if (scopeTokenRef.current !== token) {
        return;
      }
      setQuote(nextQuote);
    } catch (error) {
      if (scopeTokenRef.current !== token) {
        return;
      }
      fail(error);
    } finally {
      if (scopeTokenRef.current === token) {
        setPending(null);
      }
    }
  }

  async function requestCheckout(): Promise<void> {
    if (quote === null) {
      return;
    }
    setFailure(null);
    const creditAmount = topupCreditAmount(form);
    if (creditAmount === null) {
      setQuote(null);
      showIssue('creditAmountInvalid');
      return;
    }
    const token = scopeTokenRef.current;
    setPending('topup');
    try {
      const created = await createTopup({
        companyId,
        creditAmount,
        quoteVersion: quote.quote_version,
      });
      if (scopeTokenRef.current !== token) {
        return;
      }
      setCheckout({ topupId: created.topup_id, url: trustedCheckoutUrl(created.checkout_url) });
    } catch (error) {
      if (scopeTokenRef.current !== token) {
        return;
      }
      fail(error);
    } finally {
      if (scopeTokenRef.current === token) {
        setPending(null);
      }
    }
  }

  function closeWithGuard(): void {
    if (draftGuard.confirmLeave()) {
      onClose();
    }
  }

  const issueMessage = issue === null ? undefined : t(`errors.${issueKeys[issue]}`);
  const failureCopy = useApiErrorCopy(failure ?? fallbackError);

  return (
    <Dialog
      open={open}
      title={t('dialogTitle')}
      onClose={closeWithGuard}
      dismissible={pending === null}
    >
      {checkout !== null ? (
        <div className="flex flex-col gap-4">
          <p className="text-sm leading-relaxed text-ink-muted">
            {t('quoteCreditLabel')}: {formatMoney(quote?.credit_amount ?? null)}
          </p>
          {checkout.url === null ? (
            <p role="alert" className="text-sm leading-relaxed text-danger">
              {t('invalidCheckoutUrl')}
            </p>
          ) : (
            <CheckoutLink href={checkout.url} label={t('checkoutAction')} />
          )}
          <Button variant="secondary" className="w-full" onClick={onClose}>
            {t('doneAction')}
          </Button>
        </div>
      ) : (
        <form
          className="flex flex-col gap-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            if (quote === null) {
              void requestQuote();
            } else {
              void requestCheckout();
            }
          }}
        >
          <Field id="billing-topup-amount" label={t('amountLabel')} error={issueMessage}>
            {(control) => (
              <Input
                {...control}
                name="creditAmount"
                inputMode="decimal"
                autoComplete="off"
                value={form.creditAmount}
                onChange={(event) => {
                  setForm({ creditAmount: event.target.value });
                  setQuote(null);
                  setIssue(null);
                }}
              />
            )}
          </Field>
          {quote !== null && (
            <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface-muted px-4 py-3">
              <dl className="flex flex-col gap-2">
                <div className="flex items-baseline justify-between gap-3">
                  <dt className="text-sm text-ink-muted">{t('quoteCreditLabel')}</dt>
                  <dd className="text-sm font-medium text-ink">
                    {formatMoney(quote.credit_amount)}
                  </dd>
                </div>
                <div className="flex items-baseline justify-between gap-3">
                  <dt className="text-sm text-ink-muted">{t('quoteBeforeTaxLabel')}</dt>
                  <dd className="text-sm font-medium text-ink">
                    {formatMoney(quote.amount_before_tax)}
                  </dd>
                </div>
              </dl>
            </div>
          )}
          <div ref={summaryRef} tabIndex={-1} className="flex flex-col gap-2 outline-none">
            {issue !== null && (
              <p role="alert" className="text-sm leading-relaxed text-danger">
                {issueMessage}
              </p>
            )}
            {failure !== null && (
              <p role="alert" className="text-sm leading-relaxed text-danger">
                {failureCopy.description}
              </p>
            )}
          </div>
          <div className="flex flex-col gap-3">
            <Button type="submit" className="w-full" disabled={pending !== null}>
              {quote === null
                ? pending === 'quote'
                  ? t('quotePending')
                  : t('quoteAction')
                : pending === 'topup'
                  ? t('continuePending')
                  : t('continueAction')}
            </Button>
            {quote !== null && (
              <Button
                type="button"
                variant="secondary"
                className="w-full"
                onClick={() => {
                  setQuote(null);
                }}
              >
                {t('editAction')}
              </Button>
            )}
            <Button type="button" variant="ghost" className="w-full" onClick={closeWithGuard}>
              {t('cancel')}
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  );
}
