'use client';

import { useTranslations } from 'next-intl';
import type { RefObject } from 'react';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { timezoneOptionsWith, type SpendLimitFormState } from '@/lib/billing/form-state';

export type ApiKeyLimitErrors = {
  amount?: string;
  unit?: string;
  every?: string;
  anchorAt?: string;
  timezone?: string;
};

export type ApiKeyLimitFieldsetProps = {
  amountInputRef: RefObject<HTMLInputElement | null>;
  state: SpendLimitFormState;
  errors: ApiKeyLimitErrors;
  onChange: (state: SpendLimitFormState) => void;
};

export function ApiKeyLimitFieldset({
  amountInputRef,
  state,
  errors,
  onChange,
}: ApiKeyLimitFieldsetProps) {
  const t = useTranslations('apikeys.create.limit');

  return (
    <fieldset className="flex flex-col gap-3 rounded-xl border border-border p-4">
      <legend className="px-1 text-sm font-medium text-ink">{t('title')}</legend>
      <Field
        id="api-key-create-limit-amount"
        label={t('amount')}
        hint={t('amountHint')}
        error={errors.amount}
      >
        {(control) => (
          <Input
            {...control}
            ref={amountInputRef}
            name="spendLimitAmount"
            inputMode="decimal"
            autoComplete="off"
            value={state.amount}
            placeholder={t('amountPlaceholder')}
            onChange={(event) => onChange({ ...state, amount: event.target.value })}
          />
        )}
      </Field>
      <Field id="api-key-create-limit-reset-mode" label={t('resetMode')}>
        {(control) => (
          <Select
            {...control}
            name="spendLimitResetMode"
            value={state.resetMode}
            onChange={(event) =>
              onChange({
                ...state,
                resetMode: event.target.value === 'calendar' ? 'calendar' : 'none',
              })
            }
          >
            <option value="none">{t('resetModeNone')}</option>
            <option value="calendar">{t('resetModeCalendar')}</option>
          </Select>
        )}
      </Field>
      {state.resetMode === 'calendar' && (
        <>
          <Field id="api-key-create-limit-unit" label={t('unit')} error={errors.unit}>
            {(control) => (
              <Select
                {...control}
                name="spendLimitUnit"
                value={state.unit}
                onChange={(event) =>
                  onChange({
                    ...state,
                    unit: event.target.value as SpendLimitFormState['unit'],
                  })
                }
              >
                <option value="hour">{t('resetUnit.hour')}</option>
                <option value="day">{t('resetUnit.day')}</option>
                <option value="week">{t('resetUnit.week')}</option>
                <option value="month">{t('resetUnit.month')}</option>
              </Select>
            )}
          </Field>
          <Field
            id="api-key-create-limit-every"
            label={t('every')}
            hint={t('everyHint')}
            error={errors.every}
          >
            {(control) => (
              <Input
                {...control}
                name="spendLimitEvery"
                inputMode="numeric"
                value={state.every}
                onChange={(event) => onChange({ ...state, every: event.target.value })}
              />
            )}
          </Field>
          <Field id="api-key-create-limit-anchor" label={t('anchor')} error={errors.anchorAt}>
            {(control) => (
              <Input
                {...control}
                name="spendLimitAnchorAt"
                type="datetime-local"
                value={state.anchorAt}
                onChange={(event) => onChange({ ...state, anchorAt: event.target.value })}
              />
            )}
          </Field>
          <Field id="api-key-create-limit-timezone" label={t('timezone')} error={errors.timezone}>
            {(control) => (
              <Select
                {...control}
                name="spendLimitTimezone"
                value={state.timezone}
                onChange={(event) => onChange({ ...state, timezone: event.target.value })}
              >
                {timezoneOptionsWith(state.timezone).map((timezone) => (
                  <option key={timezone} value={timezone}>
                    {timezone}
                  </option>
                ))}
              </Select>
            )}
          </Field>
        </>
      )}
    </fieldset>
  );
}
