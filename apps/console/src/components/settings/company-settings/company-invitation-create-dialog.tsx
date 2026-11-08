'use client';

import { useRef, useState, type FormEvent } from 'react';
import { useTranslations } from 'next-intl';
import { ResourceState, useApiErrorCopy } from '@/components/resource-state';
import { Button } from '@/components/ui/button';
import { Dialog } from '@/components/ui/dialog';
import { Field } from '@/components/ui/field';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { ApiError } from '@/lib/api/errors';
import {
  companyInvitationFormIssues,
  type CompanyInvitationFormState,
} from '@/lib/company-invitations/form-state';
import type { CompanyInvitationCreate } from '@/lib/company-invitations/schemas';

export type CompanyInvitationCreateDialogProps = {
  open: boolean;
  busy: boolean;
  form: CompanyInvitationFormState;
  error: ApiError | null;
  onChange: (form: CompanyInvitationFormState) => void;
  onClose: () => void;
  onSubmit: (body: CompanyInvitationCreate) => void;
};

type CompanyInvitationCreateFormProps = Omit<CompanyInvitationCreateDialogProps, 'open'>;

const fallbackError = new ApiError('server');

export function CompanyInvitationCreateDialog({
  open,
  busy,
  form,
  error,
  onChange,
  onClose,
  onSubmit,
}: CompanyInvitationCreateDialogProps) {
  const t = useTranslations('settings.company.invitations');
  return (
    <Dialog open={open} title={t('createTitle')} onClose={onClose} dismissible={!busy}>
      <CompanyInvitationCreateForm
        key={open ? 'open' : 'closed'}
        busy={busy}
        form={form}
        error={error}
        onChange={onChange}
        onClose={onClose}
        onSubmit={onSubmit}
      />
    </Dialog>
  );
}

function CompanyInvitationCreateForm({
  busy,
  form,
  error,
  onChange,
  onClose,
  onSubmit,
}: CompanyInvitationCreateFormProps) {
  const t = useTranslations('settings.company.invitations');
  const emailInputRef = useRef<HTMLInputElement>(null);
  const [submitted, setSubmitted] = useState(false);
  const formIssues = submitted ? companyInvitationFormIssues(form) : [];
  const emailIssue = formIssues[0];
  const fieldErrors = error?.kind === 'validation' ? error.fields : null;
  const serverEmailError = fieldErrors?.email?.[0];
  const serverRoleError = fieldErrors?.role?.[0];
  const emailError =
    serverEmailError ??
    (emailIssue === undefined
      ? undefined
      : emailIssue === 'emailRequired'
        ? t('errors.emailRequired')
        : t('errors.emailInvalid'));
  const hasServerError = error !== null && error.kind !== 'validation';
  const errorCopy = useApiErrorCopy(error ?? fallbackError);

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitted(true);
    if (companyInvitationFormIssues(form).length > 0) {
      emailInputRef.current?.focus();
      return;
    }
    onSubmit({ email: form.email.trim(), role: form.role });
  }

  return (
    <form className="flex flex-col gap-5" noValidate onSubmit={submit}>
      {hasServerError && (
        <ResourceState
          compact
          variant="error"
          title={errorCopy.title}
          description={errorCopy.description}
        />
      )}
      {error?.kind === 'validation' && (
        <p role="alert" className="text-sm font-medium text-danger">
          {t('serverValidation')}
        </p>
      )}
      <Field id="company-invitation-email" label={t('emailLabel')} error={emailError}>
        {(control) => (
          <Input
            ref={emailInputRef}
            {...control}
            name="email"
            type="email"
            autoComplete="email"
            required
            value={form.email}
            onChange={(event) => onChange({ ...form, email: event.target.value })}
          />
        )}
      </Field>
      <Field id="company-invitation-role" label={t('roleLabel')} error={serverRoleError}>
        {(control) => (
          <Select
            {...control}
            name="role"
            value={form.role}
            onChange={(event) =>
              onChange({
                ...form,
                role: event.target.value as CompanyInvitationFormState['role'],
              })
            }
          >
            <option value="user">{t('roles.user')}</option>
            <option value="admin">{t('roles.admin')}</option>
          </Select>
        )}
      </Field>
      <div className="flex flex-wrap justify-end gap-3">
        <Button variant="secondary" onClick={onClose} disabled={busy}>
          {t('cancel')}
        </Button>
        <Button type="submit" disabled={busy}>
          {busy ? t('createPending') : t('createAction')}
        </Button>
      </div>
    </form>
  );
}
