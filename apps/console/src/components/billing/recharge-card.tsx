'use client';

import { useTranslations } from 'next-intl';
import { useState } from 'react';
import { TopupDialog } from '@/components/billing/topup-dialog';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import type { Wallet } from '@/lib/billing/schemas';

export type RechargeCardProps = {
  companyId: string;
  userId: string;
  wallet: Wallet;
};

export function RechargeCard({ companyId, userId, wallet }: RechargeCardProps) {
  const t = useTranslations('billing');
  const [topupOpen, setTopupOpen] = useState(false);
  const fundingAvailable = wallet.enabled && wallet.payments_configured;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('topup.cardTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <Button className="w-full" disabled={!fundingAvailable} onClick={() => setTopupOpen(true)}>
          {t('topup.action')}
        </Button>
        {!fundingAvailable && (
          <p role="status" className="text-sm leading-relaxed text-ink-muted">
            {wallet.enabled ? t('topup.disabledReasonPayments') : t('topup.disabledReasonWallet')}
          </p>
        )}
      </CardContent>
      <TopupDialog
        key={topupOpen ? 'topup-open' : 'topup-closed'}
        open={topupOpen}
        companyId={companyId}
        userId={userId}
        onClose={() => setTopupOpen(false)}
      />
    </Card>
  );
}
