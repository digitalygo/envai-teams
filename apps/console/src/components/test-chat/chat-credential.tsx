'use client';

import { KeyRound } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useRef } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';

export type ChatCredentialProps = {
  disabled: boolean;
  connecting: boolean;
  onConnect: (key: string) => Promise<boolean>;
  onDirtyChange: (dirty: boolean) => void;
};

export function ChatCredential({
  disabled,
  connecting,
  onConnect,
  onDirtyChange,
}: ChatCredentialProps) {
  const t = useTranslations('testChat');
  const input = useRef<HTMLInputElement>(null);
  const pending = useRef(false);
  useEffect(() => {
    const clear = () => {
      if (input.current) input.current.value = '';
      onDirtyChange(false);
    };
    window.addEventListener('pagehide', clear);
    return () => window.removeEventListener('pagehide', clear);
  }, [onDirtyChange]);

  return (
    <form
      className="flex flex-col gap-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (disabled || pending.current || input.current === null) return;
        const key = input.current.value.trim();
        if (key === '') return;
        input.current.value = '';
        onDirtyChange(false);
        pending.current = true;
        void onConnect(key).finally(() => {
          pending.current = false;
        });
      }}
    >
      <Field id="test-chat-key" label={t('credential.label')} hint={t('credential.hint')}>
        {(control) => (
          <Input
            {...control}
            ref={input}
            type="password"
            autoComplete="off"
            spellCheck={false}
            autoCapitalize="none"
            required
            disabled={disabled}
            onChange={(event) => onDirtyChange(event.target.value !== '')}
          />
        )}
      </Field>
      <Button type="submit" disabled={disabled} className="self-start">
        <KeyRound size={16} aria-hidden="true" />
        {connecting ? t('connecting') : t('credential.connect')}
      </Button>
    </form>
  );
}
