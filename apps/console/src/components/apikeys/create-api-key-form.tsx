'use client';

import { useTranslations } from 'next-intl';
import type { FormEvent, RefObject } from 'react';
import { Button } from '@/components/ui/button';
import { Field } from '@/components/ui/field';
import {
  ApiKeyLimitFieldset,
  type ApiKeyLimitFieldsetProps,
} from '@/components/apikeys/api-key-limit-fieldset';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { apiKeyExpirationSchema, type ApiKeyExpiration } from '@/lib/apikeys/schemas';

export type CreateApiKeyFormProps = {
  nameInputRef: RefObject<HTMLInputElement | null>;
  expirationInputRef: RefObject<HTMLSelectElement | null>;
  name: string;
  expiresAt: ApiKeyExpiration | '';
  expirationError: string | null;
  clientNameError: string | null;
  serverNameError: string | null;
  busy: boolean;
  onNameChange: (name: string) => void;
  onExpirationChange: (expiresAt: ApiKeyExpiration) => void;
  limit?: ApiKeyLimitFieldsetProps;
  onSubmit: () => void;
  onCancel: () => void;
};

const expirationOptions = apiKeyExpirationSchema.options;

export function CreateApiKeyForm(props: CreateApiKeyFormProps) {
  const t = useTranslations('apikeys.create');
  const tRoot = useTranslations('apikeys');
  const nameError = props.serverNameError ?? props.clientNameError;

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    props.onSubmit();
  }

  return (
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
              ref={props.nameInputRef}
              value={props.name}
              placeholder={t('namePlaceholder')}
              aria-required="true"
              autoComplete="off"
              onChange={(event) => props.onNameChange(event.target.value)}
            />
          )}
        </Field>
        <Field
          id="api-key-create-expiration"
          label={t('expiration')}
          hint={t('expirationHint')}
          error={props.expirationError ?? undefined}
        >
          {(control) => (
            <Select
              {...control}
              ref={props.expirationInputRef}
              required
              value={props.expiresAt}
              onChange={(event) => {
                const next = expirationOptions.find((option) => option === event.target.value);
                if (next !== undefined) {
                  props.onExpirationChange(next);
                }
              }}
            >
              <option value="" disabled>
                {t('expirationPlaceholder')}
              </option>
              {expirationOptions.map((option) => (
                <option key={option} value={option}>
                  {t(`expirationOptions.${option}`)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        {props.limit !== undefined && <ApiKeyLimitFieldset {...props.limit} />}
        <p className="text-sm leading-relaxed text-ink-muted">{t('scopeHint')}</p>
      </fieldset>
      <div aria-busy={props.busy} className="flex flex-wrap items-center gap-3">
        <Button variant="secondary" disabled={props.busy} onClick={props.onCancel}>
          {tRoot('cancel')}
        </Button>
        <Button type="submit" disabled={props.busy}>
          {props.busy ? t('pending') : t('confirm')}
        </Button>
      </div>
    </form>
  );
}
