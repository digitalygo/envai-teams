'use client';

import { KeyRound } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useRef } from 'react';
import { Button } from '@/components/ui/button';

export type ChatOpenPanelProps = {
  disabled: boolean;
  connecting: boolean;
  onOpen: () => Promise<boolean>;
};

export function ChatOpenPanel({ disabled, connecting, onOpen }: ChatOpenPanelProps) {
  const t = useTranslations('testChat');
  const pending = useRef(false);
  return (
    <div className="rounded-2xl border border-border bg-surface p-5 sm:p-7">
      <h2 className="mb-2 text-base font-semibold">{t('credential.title')}</h2>
      <p className="mb-5 max-w-2xl text-sm leading-relaxed text-ink-muted">
        {t('credential.description')}
      </p>
      <Button
        type="button"
        disabled={disabled}
        className="self-start"
        onClick={() => {
          if (pending.current) return;
          pending.current = true;
          void onOpen().finally(() => {
            pending.current = false;
          });
        }}
      >
        <KeyRound size={16} aria-hidden="true" />
        {connecting ? t('connecting') : t('credential.connect')}
      </Button>
    </div>
  );
}
