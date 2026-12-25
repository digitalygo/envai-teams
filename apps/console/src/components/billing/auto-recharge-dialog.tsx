'use client';

import { useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { CheckoutLink } from '@/components/billing/checkout-link';
import { useApiErrorCopy } from '@/components/resource-state';
import { focusInvalidSaveField, useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { ApiError } from '@/lib/api/errors';
import {
  autoRechargeFormIssues,
  autoRechargeFormStateFromSettings,
  autoRechargeUpdateBody,
  isAutoRechargeFormDirty,
  paymentMethodConsentVersion,
  type AutoRechargeFormIssue,
  type AutoRechargeFormState,
} from '@/lib/billing/form-state';
import {
  billingWalletQueryKey,
  setupPaymentMethod,
  trustedCheckoutUrl,
  updateAutoRecharge,
} from '@/lib/billing/service';
import type { Wallet } from '@/lib/billing/schemas';
import { useDraftGuard } from '@/lib/tenancy/project-context';

export type AutoRechargeDialogProps = {
  open: boolean;
  companyId: string;
  userId: string;
  wallet: Wallet;
  onClose: () => void;
};

const readonlyStates = new Set(['submitting', 'pending', 'unknown']);

const amountCandidates: readonly AutoRechargeFormIssue[] = [
  'autoAmountRequired',
  'autoAmountInvalid',
  'autoAmountTooPrecise',
  'autoAmountBelowMinimum',
];

const thresholdCandidates: readonly AutoRechargeFormIssue[] = [
  'autoThresholdRequired',
  'autoThresholdInvalid',
  'autoThresholdBelowMinimum',
];

function firstIssue(
  issues: AutoRechargeFormIssue[],
  candidates: readonly AutoRechargeFormIssue[],
): AutoRechargeFormIssue | undefined {
  return candidates.find((candidate) => issues.includes(candidate));
}

const fallbackError = new ApiError('server');

export function AutoRechargeDialog({
  open,
  companyId,
  userId,
  wallet,
  onClose,
}: AutoRechargeDialogProps) {
  const t = useTranslations('billing');
  const saveNotice = useSaveOutcome();
  const queryClient = useQueryClient();
  const initialForm = autoRechargeFormStateFromSettings(wallet.auto_recharge);
  const [form, setForm] = useState<AutoRechargeFormState>(initialForm);
  const [issues, setIssues] = useState<AutoRechargeFormIssue[]>([]);
  const [failure, setFailure] = useState<ApiError | null>(null);
  const [pending, setPending] = useState<'setup' | 'save' | null>(null);
  const [setupUrl, setSetupUrl] = useState<string | null | undefined>(undefined);
  const scopeTokenRef = useRef(`${userId}:${companyId}`);
  useEffect(() => {
    scopeTokenRef.current = `${userId}:${companyId}`;
  }, [userId, companyId]);

  const failureCopy = useApiErrorCopy(failure ?? fallbackError);
  const readOnly = readonlyStates.has(wallet.auto_recharge.state);
  const fundingAvailable = wallet.enabled && wallet.payments_configured;

  const draftGuard = useDraftGuard({
    dirty: open && isAutoRechargeFormDirty(form, initialForm),
    pending: pending !== null,
    message: t('limits.leaveWarning'),
  });

  const amountIssue = firstIssue(issues, amountCandidates);
  const thresholdIssue = firstIssue(issues, thresholdCandidates);

  async function submitSetup(): Promise<void> {
    setFailure(null);
    const token = scopeTokenRef.current;
    setPending('setup');
    try {
      const result = await setupPaymentMethod({
        companyId,
        consentVersion: paymentMethodConsentVersion,
      });
      if (scopeTokenRef.current !== token) {
        return;
      }
      setSetupUrl(trustedCheckoutUrl(result.checkout_url));
    } catch (error) {
      if (scopeTokenRef.current !== token) {
        return;
      }
      setFailure(error instanceof ApiError ? error : new ApiError('server'));
    } finally {
      if (scopeTokenRef.current === token) {
        setPending(null);
      }
    }
  }

  async function submitForm(): Promise<void> {
    saveNotice.clear?.();
    const detected = autoRechargeFormIssues(form);
    setIssues(detected);
    if (detected.length > 0) {
      saveNotice.invalid(t('autoRecharge.errors.summary'));
      const id =
        detected[0] === 'consentRequired'
          ? 'billing-auto-consent'
          : detected[0]?.toLowerCase().includes('threshold')
            ? 'billing-auto-threshold'
            : 'billing-auto-amount';
      focusInvalidSaveField(id);
      return;
    }
    const body = autoRechargeUpdateBody(form, wallet.auto_recharge.consent_version);
    if (body === null) {
      setIssues(['autoAmountInvalid']);
      return;
    }
    setFailure(null);
    const token = scopeTokenRef.current;
    setPending('save');
    try {
      await updateAutoRecharge({
        companyId,
        update: {
          enabled: body.enabled,
          amount: body.amount,
          threshold: body.threshold,
          consentVersion: body.consentVersion,
        },
      });
      if (scopeTokenRef.current !== token) {
        return;
      }
      saveNotice.success(t('autoRecharge.saved'));
      await queryClient.invalidateQueries({
        queryKey: billingWalletQueryKey({ companyId, userId }),
      });
    } catch (error) {
      if (scopeTokenRef.current !== token) {
        return;
      }
      saveNotice.failure(error instanceof ApiError ? error : new ApiError('server'));
    } finally {
      if (scopeTokenRef.current === token) {
        setPending(null);
      }
    }
  }

  function closeWithGuard(): void {
    if (draftGuard.confirmLeave()) {
      saveNotice.clear?.();
      onClose();
    }
  }

  return (
    <Dialog
      open={open}
      title={t('autoRecharge.dialogTitle')}
      onClose={closeWithGuard}
      dismissible={pending === null}
    >
      <div data-save-outcome-dialog="" />
      <div className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <p className="text-base font-medium text-ink">{t('paymentMethod.title')}</p>
          {wallet.payment_method_configured ? (
            <p className="text-sm leading-relaxed text-ink-muted">
              {t('paymentMethod.alreadyConfigured')}
            </p>
          ) : (
            <div className="flex flex-col gap-3">
              <p className="text-sm leading-relaxed text-ink-muted">
                {t('paymentMethod.consentNote')}
              </p>
              <div>
                <Button
                  variant="secondary"
                  disabled={!fundingAvailable || pending !== null}
                  onClick={() => void submitSetup()}
                >
                  {pending === 'setup' ? t('paymentMethod.pending') : t('paymentMethod.action')}
                </Button>
              </div>
              {setupUrl !== undefined && (
                <div className="flex flex-col gap-2 rounded-lg border border-border bg-surface-muted px-4 py-3">
                  <p className="text-base font-medium text-ink">{t('paymentMethod.readyTitle')}</p>
                  <p className="text-sm leading-relaxed text-ink-muted">
                    {t('paymentMethod.readyBody')}
                  </p>
                  {setupUrl === null ? (
                    <p role="alert" className="text-sm leading-relaxed text-danger">
                      {t('paymentMethod.invalidUrl')}
                    </p>
                  ) : (
                    <CheckoutLink href={setupUrl} label={t('paymentMethod.readyAction')} />
                  )}
                </div>
              )}
            </div>
          )}
        </div>
        <form
          className="flex flex-col gap-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            void submitForm();
          }}
        >
          <label className="flex items-center gap-3 text-sm font-medium text-ink">
            <input
              type="checkbox"
              className="size-5"
              checked={form.enabled}
              disabled={readOnly || !fundingAvailable}
              onChange={(event) => {
                setForm({ ...form, enabled: event.target.checked });
                setIssues([]);
              }}
            />
            {t('autoRecharge.toggleLabel')}
          </label>
          <Field
            id="billing-auto-amount"
            label={t('autoRecharge.amountLabel')}
            hint={t('autoRecharge.amountHint')}
            error={amountIssue === undefined ? undefined : t(`autoRecharge.errors.${amountIssue}`)}
          >
            {(control) => (
              <Input
                {...control}
                name="amount"
                inputMode="decimal"
                autoComplete="off"
                disabled={readOnly || !fundingAvailable || !form.enabled}
                value={form.amount}
                onChange={(event) => {
                  setForm({ ...form, amount: event.target.value });
                  setIssues([]);
                }}
              />
            )}
          </Field>
          <Field
            id="billing-auto-threshold"
            label={t('autoRecharge.thresholdLabel')}
            hint={t('autoRecharge.thresholdHint')}
            error={
              thresholdIssue === undefined ? undefined : t(`autoRecharge.errors.${thresholdIssue}`)
            }
          >
            {(control) => (
              <Input
                {...control}
                name="threshold"
                inputMode="decimal"
                autoComplete="off"
                disabled={readOnly || !fundingAvailable || !form.enabled}
                value={form.threshold}
                onChange={(event) => {
                  setForm({ ...form, threshold: event.target.value });
                  setIssues([]);
                }}
              />
            )}
          </Field>
          <label className="flex items-start gap-3 text-sm leading-relaxed text-ink">
            <input
              type="checkbox"
              className="mt-0.5 size-5"
              id="billing-auto-consent"
              aria-invalid={issues.includes('consentRequired') || undefined}
              checked={form.consent}
              disabled={readOnly || !fundingAvailable || !form.enabled}
              onChange={(event) => {
                setForm({ ...form, consent: event.target.checked });
                setIssues([]);
              }}
            />
            {t('autoRecharge.consentLabel')}
          </label>
          <details className="rounded-lg border border-border px-4 py-3">
            <summary className="cursor-pointer text-sm font-medium text-ink">
              {t('autoRecharge.consentDetailsTitle')}
            </summary>
            <p className="mt-2 text-sm leading-relaxed text-ink-muted">
              {t('autoRecharge.consentNote')}
            </p>
          </details>
          {(readOnly || !form.enabled) && (
            <p className="text-sm leading-relaxed text-ink-muted">
              {t('autoRecharge.disableNote')}
            </p>
          )}
          <div className="flex flex-col gap-2">
            {issues.includes('consentRequired') && (
              <p role="alert" className="text-sm leading-relaxed text-danger">
                {t('autoRecharge.errors.consentRequired')}
              </p>
            )}
            {failure !== null && (
              <p role="alert" className="text-sm leading-relaxed text-danger">
                {failureCopy.description}
              </p>
            )}
          </div>
          <div className="flex flex-col gap-3">
            <Button
              type="submit"
              className="w-full"
              disabled={readOnly || !fundingAvailable || pending !== null}
            >
              {pending === 'save' ? t('autoRecharge.savePending') : t('autoRecharge.saveAction')}
            </Button>
            <Button type="button" variant="secondary" className="w-full" onClick={closeWithGuard}>
              {t('topup.cancel')}
            </Button>
          </div>
        </form>
      </div>
    </Dialog>
  );
}
