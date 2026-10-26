'use client';

import { useEffect, useRef, useState } from 'react';
import { useTranslations } from 'next-intl';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';

export type ApiKeyRevealProps = {
  token: string;
  onDismiss: () => void;
};

type CopyOutcome = 'idle' | 'copied' | 'unavailable' | 'failed';

function clipboardWritable(): boolean {
  return typeof window !== 'undefined' && window.isSecureContext && 'clipboard' in navigator;
}

export function ApiKeyReveal({ token, onDismiss }: ApiKeyRevealProps) {
  const t = useTranslations('apikeys.reveal');
  const panelRef = useRef<HTMLDivElement>(null);
  const tokenRef = useRef<HTMLInputElement>(null);
  const [copyOutcome, setCopyOutcome] = useState<CopyOutcome>('idle');

  useEffect(() => {
    panelRef.current?.focus();
  }, []);

  function selectToken() {
    const input = tokenRef.current;
    if (input === null) {
      return;
    }
    input.focus();
    input.select();
  }

  async function copyToken() {
    if (!clipboardWritable()) {
      setCopyOutcome('unavailable');
      selectToken();
      return;
    }
    try {
      await navigator.clipboard.writeText(token);
      setCopyOutcome('copied');
    } catch {
      setCopyOutcome('failed');
      selectToken();
    }
  }

  const copyMessage =
    copyOutcome === 'copied'
      ? t('copied')
      : copyOutcome === 'unavailable'
        ? t('copyUnavailable')
        : copyOutcome === 'failed'
          ? t('copyFailed')
          : null;

  return (
    <Card
      ref={panelRef}
      tabIndex={-1}
      aria-labelledby="api-key-reveal-title"
      className="flex flex-col gap-4 border-accent/40 px-6 py-5 focus:outline-none"
    >
      <div className="flex flex-col gap-1">
        <h2 id="api-key-reveal-title" className="text-lg font-semibold leading-snug">
          {t('title')}
        </h2>
        <p className="text-sm leading-relaxed text-ink-muted">{t('body')}</p>
      </div>
      <p className="rounded-lg bg-accent-soft px-4 py-3 text-sm leading-relaxed text-ink">
        {t('warning')}
      </p>
      <Field id="api-key-reveal-token" label={t('tokenLabel')}>
        {(control) => (
          <Input
            {...control}
            ref={tokenRef}
            readOnly
            value={token}
            className="font-mono text-base sm:text-xs"
            autoComplete="off"
            spellCheck={false}
            onFocus={selectToken}
          />
        )}
      </Field>
      <div className="flex flex-wrap items-center gap-3">
        <Button onClick={() => void copyToken()}>{t('copy')}</Button>
        <Button variant="secondary" onClick={onDismiss}>
          {t('dismiss')}
        </Button>
      </div>
      <p role="status" className="min-h-5 text-sm text-ink-muted">
        {copyMessage}
      </p>
    </Card>
  );
}
