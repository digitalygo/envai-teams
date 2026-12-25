'use client';

import { useQueryClient } from '@tanstack/react-query';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState } from 'react';
import { AutoRechargeDialog } from '@/components/billing/auto-recharge-dialog';
import { useSaveOutcome } from '@/components/save-outcome';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { ApiError } from '@/lib/api/errors';
import { autoRechargeDisableUpdate } from '@/lib/billing/form-state';
import { billingWalletQueryKey, updateAutoRecharge } from '@/lib/billing/service';
import type { Wallet } from '@/lib/billing/schemas';

export type AutoRechargeSectionProps = {
  companyId: string;
  userId: string;
  wallet: Wallet;
};

export function AutoRechargeSection({ companyId, userId, wallet }: AutoRechargeSectionProps) {
  const t = useTranslations('billing');
  const saveNotice = useSaveOutcome();
  const queryClient = useQueryClient();
  const [configureOpen, setConfigureOpen] = useState(false);
  const [disabling, setDisabling] = useState(false);
  const disableInFlightRef = useRef(false);
  const scopeTokenRef = useRef(`${userId}:${companyId}`);
  useEffect(() => {
    scopeTokenRef.current = `${userId}:${companyId}`;
  }, [userId, companyId]);

  async function submitDisable(): Promise<void> {
    if (disableInFlightRef.current) {
      return;
    }
    disableInFlightRef.current = true;
    saveNotice.clear?.();
    const token = scopeTokenRef.current;
    setDisabling(true);
    try {
      await updateAutoRecharge({
        companyId,
        update: autoRechargeDisableUpdate(wallet.auto_recharge.consent_version),
      });
      if (scopeTokenRef.current !== token) {
        return;
      }
      saveNotice.success(t('autoRecharge.disabled'));
      await queryClient.invalidateQueries({
        queryKey: billingWalletQueryKey({ companyId, userId }),
      });
    } catch (error) {
      if (scopeTokenRef.current !== token) {
        return;
      }
      saveNotice.failure(error instanceof ApiError ? error : new ApiError('server'));
    } finally {
      disableInFlightRef.current = false;
      if (scopeTokenRef.current === token) {
        setDisabling(false);
      }
    }
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <CardTitle>{t('autoRecharge.title')}</CardTitle>
          <Button variant="secondary" size="sm" onClick={() => setConfigureOpen(true)}>
            {t('autoRecharge.configureAction')}
          </Button>
        </div>
        <p role="status" className="text-sm leading-relaxed text-ink-muted">
          {t(`autoRecharge.state.${wallet.auto_recharge.state}`)}
        </p>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        {wallet.auto_recharge.enabled && (
          <div className="flex flex-col gap-2">
            <Button
              variant="secondary"
              className="w-full"
              disabled={disabling}
              onClick={() => void submitDisable()}
            >
              {disabling ? t('autoRecharge.disablePending') : t('autoRecharge.disableAction')}
            </Button>
            <p className="text-sm leading-relaxed text-ink-muted">
              {t('autoRecharge.disableActionNote')}
            </p>
          </div>
        )}
      </CardContent>
      <AutoRechargeDialog
        key={configureOpen ? 'auto-open' : 'auto-closed'}
        open={configureOpen}
        companyId={companyId}
        userId={userId}
        wallet={wallet}
        onClose={() => setConfigureOpen(false)}
      />
    </Card>
  );
}
