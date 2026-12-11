'use client';

import { useTranslations } from 'next-intl';
import { LoaderCircle, Mail } from 'lucide-react';
import { useState } from 'react';
import { Button } from '@/components/ui/button';
import { useResendVerification } from '@/lib/auth/hooks';

export function EmailVerificationBanner() {
  const t = useTranslations('shell');
  const resend = useResendVerification();
  const [sent, setSent] = useState(false);

  return (
    <section
      aria-labelledby="email-verification-title"
      className="flex flex-col items-start gap-3 rounded-lg border border-accent/40 bg-accent-soft px-5 py-4"
    >
      <div className="flex items-center gap-2.5">
        <Mail aria-hidden="true" className="size-5 text-accent" />
        <h2 id="email-verification-title" className="text-base font-semibold">
          {t('verification.title')}
        </h2>
      </div>
      <p className="text-sm leading-relaxed text-ink">{t('verification.body')}</p>
      <Button
        variant="secondary"
        onClick={() => {
          setSent(false);
          resend.mutate(undefined, {
            onSuccess: () => {
              setSent(true);
            },
          });
        }}
        disabled={resend.isPending}
        aria-busy={resend.isPending}
      >
        {resend.isPending ? (
          <LoaderCircle aria-hidden="true" className="size-4 animate-spin" />
        ) : (
          <Mail aria-hidden="true" className="size-4" />
        )}
        {t('verification.action')}
      </Button>
      <p role="status" className="sr-only">
        {resend.isPending ? t('verification.pending') : ''}
      </p>
      {sent && !resend.isPending && (
        <p role="status" className="text-sm leading-relaxed text-success">
          {t('verification.sent')}
        </p>
      )}
      {resend.isError && (
        <p role="alert" className="text-sm leading-relaxed text-danger">
          {resend.error?.kind === 'rateLimit'
            ? t('verification.rateLimited')
            : t('verification.failed')}
        </p>
      )}
    </section>
  );
}
