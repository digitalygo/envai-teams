'use client';

import { useTranslations } from 'next-intl';
import type { FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import type { ApiKeyExpiration } from '@/lib/apikeys/schemas';

export type CreateApiKeyFormProps = {
  name: string;
  expiresAt: ApiKeyExpiration;
  submitted: boolean;
  clientNameError: string | null;
  serverNameError: string | null;
  busy: boolean;
  onNameChange: (name: string) => void;
  onExpirationChange: (expiresAt: ApiKeyExpiration) => void;
  onSubmit: () => void;
};

const expirationOptions: readonly ApiKeyExpiration[] = ['30d', '90d', '1y', 'never'];

export function CreateApiKeyForm(props: CreateApiKeyFormProps) {
  const t = useTranslations('apikeys.create');
  const nameError = props.serverNameError ?? props.clientNameError;

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    props.onSubmit();
  }

  return (
    <section aria-labelledby="api-key-create-title" className="flex flex-col gap-4">
      <h2 id="api-key-create-title" className="text-lg font-semibold leading-snug">
        {t('title')}
      </h2>
      <form className="flex flex-col gap-6" onSubmit={handleSubmit} noValidate>
        <fieldset disabled={props.busy} className="flex flex-col gap-6 border-0 p-0">
          <Field
            id="api-key-create-name"
            label={t('name')}
            hint={t('nameHint')}
            error={nameError ?? undefined}
          >
            {(control) => (
              <Input
                {...control}
                value={props.name}
                placeholder={t('namePlaceholder')}
                aria-required="true"
                autoComplete="off"
                onChange={(event) => props.onNameChange(event.target.value)}
              />
            )}
          </Field>
          <Field id="api-key-create-expiration" label={t('expiration')} hint={t('expirationHint')}>
            {(control) => (
              <Select
                {...control}
                value={props.expiresAt}
                onChange={(event) => {
                  const next = expirationOptions.find((option) => option === event.target.value);
                  if (next !== undefined) {
                    props.onExpirationChange(next);
                  }
                }}
              >
                {expirationOptions.map((option) => (
                  <option key={option} value={option}>
                    {t(`expirationOptions.${option}`)}
                  </option>
                ))}
              </Select>
            )}
          </Field>
          <p className="text-sm leading-relaxed text-ink-muted">{t('scopeHint')}</p>
        </fieldset>
        <div aria-busy={props.busy} className="flex flex-wrap items-center gap-3">
          <Button type="submit" disabled={props.busy}>
            {props.busy ? t('pending') : t('submit')}
          </Button>
        </div>
      </form>
    </section>
  );
}
