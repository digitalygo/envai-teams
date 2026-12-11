'use client';

import { useEffect, useRef, useState } from 'react';
import { useTranslations } from 'next-intl';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';

export type ApiKeyRevealProps = {
  token: string;
  onDismiss: () => void;
};

type CopyOutcome = 'idle' | 'copied' | 'unavailable' | 'failed';

function modernClipboard(): Pick<Clipboard, 'writeText'> | null {
  if (typeof window === 'undefined' || !window.isSecureContext) {
    return null;
  }
  const clipboard = navigator.clipboard as Pick<Clipboard, 'writeText'> | undefined;
  if (clipboard === undefined || typeof clipboard.writeText !== 'function') {
    return null;
  }
  return clipboard;
}

async function writeClipboardText(
  clipboard: Pick<Clipboard, 'writeText'>,
  value: string,
): Promise<boolean> {
  try {
    await clipboard.writeText(value);
    return true;
  } catch {
    return false;
  }
}

function legacyCopySelection(input: HTMLInputElement): boolean {
  input.focus();
  input.select();
  try {
    return document.execCommand('copy');
  } catch {
    return false;
  }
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
    const clipboard = modernClipboard();
    const modernCopied = clipboard !== null && (await writeClipboardText(clipboard, token));
    if (modernCopied) {
      setCopyOutcome('copied');
      return;
    }
    const input = tokenRef.current;
    if (input !== null && legacyCopySelection(input)) {
      setCopyOutcome('copied');
      return;
    }
    selectToken();
    setCopyOutcome(clipboard === null ? 'unavailable' : 'failed');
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
    <div ref={panelRef} tabIndex={-1} className="flex flex-col gap-4 focus:outline-none">
      <p className="text-sm leading-relaxed text-ink-muted">{t('body')}</p>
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
    </div>
  );
}
