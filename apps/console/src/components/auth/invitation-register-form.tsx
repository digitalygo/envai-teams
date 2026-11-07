'use client';

import { LoaderCircle } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import {
  describedBy,
  validateRegistrationFields,
  validationMessagesFor,
  type RegistrationFieldErrors,
  type RegistrationFieldName,
  type RegistrationValues,
} from '@/components/register/registration-validation';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { PasswordInput } from '@/components/ui/password-input';
import type { ApiError, ApiErrorKind } from '@/lib/api/errors';
import { useRegisterFromInvitation } from '@/lib/auth/hooks';

const fieldOrder: RegistrationFieldName[] = ['name', 'email', 'password', 'passwordConfirmation'];

type InvitationRegisterFormProps = {
  invitedEmail: string;
  getToken: () => string | null;
  onAccountExists: () => void;
  onRegistered: () => void;
};

export function InvitationRegisterForm({
  invitedEmail,
  getToken,
  onAccountExists,
  onRegistered,
}: InvitationRegisterFormProps) {
  const t = useTranslations('registration');
  const tCommon = useTranslations('common');
  const [values, setValues] = useState<RegistrationValues>({
    name: '',
    email: '',
    companyName: '',
    password: '',
    passwordConfirmation: '',
  });
  const [fieldErrors, setFieldErrors] = useState<RegistrationFieldErrors>({});
  const [submitError, setSubmitError] = useState<string | null>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const passwordConfirmationRef = useRef<HTMLInputElement>(null);
  const submissionPendingRef = useRef(false);
  const {
    mutate: submitRegistration,
    isPending,
    status: registrationStatus,
    reset: resetRegistration,
  } = useRegisterFromInvitation(getToken, () => ({
    name: values.name,
    email: invitedEmail,
    password: values.password,
    passwordConfirmation: values.passwordConfirmation,
  }));

  useEffect(() => {
    if (registrationStatus === 'success') {
      resetRegistration();
    }
  }, [registrationStatus, resetRegistration]);

  function setValue(field: RegistrationFieldName, value: string) {
    setValues((current) => ({ ...current, [field]: value }));
  }

  function refFor(field: RegistrationFieldName) {
    switch (field) {
      case 'name':
        return nameRef;
      case 'email':
        return emailRef;
      case 'password':
        return passwordRef;
      case 'passwordConfirmation':
        return passwordConfirmationRef;
      case 'companyName':
        return nameRef;
    }
  }

  function focusFirstError(errors: RegistrationFieldErrors) {
    for (const field of fieldOrder) {
      if (errors[field] !== undefined) {
        refFor(field).current?.focus();
        return;
      }
    }
  }

  function messageForKind(kind: ApiErrorKind): string {
    switch (kind) {
      case 'csrf':
        return t('invite.errors.csrf');
      case 'validation':
        return t('errors.invalidData');
      case 'rateLimit':
        return t('invite.errors.rateLimit');
      case 'network':
        return t('invite.errors.network');
      default:
        return t('invite.errors.server');
    }
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submissionPendingRef.current) {
      return;
    }
    setSubmitError(null);
    const submittedValues: RegistrationValues = { ...values, email: invitedEmail };
    const errors = validateRegistrationFields(submittedValues, validationMessagesFor(t), {
      withCompanyName: false,
    });
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) {
      focusFirstError(errors);
      return;
    }
    submissionPendingRef.current = true;
    submitRegistration(undefined, {
      onSuccess: () => {
        setValues({
          name: '',
          email: '',
          companyName: '',
          password: '',
          passwordConfirmation: '',
        });
        onRegistered();
      },
      onError: (error: ApiError) => {
        if (error.kind === 'conflict') {
          onAccountExists();
          return;
        }
        if (error.kind === 'validation' && error.fields.token !== undefined) {
          setSubmitError(t('invite.errors.invalidToken'));
          return;
        }
        if (error.kind === 'validation') {
          const serverErrors: RegistrationFieldErrors = {};
          if (error.fields.email !== undefined) {
            serverErrors.email = t('invite.errors.emailMismatch');
          }
          setFieldErrors(serverErrors);
          focusFirstError(serverErrors);
        }
        setSubmitError(messageForKind(error.kind));
      },
      onSettled: () => {
        submissionPendingRef.current = false;
      },
    });
  }

  const { name, password, passwordConfirmation } = values;

  return (
    <form onSubmit={handleSubmit} noValidate className="flex flex-col gap-6">
      {submitError !== null && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3">
          <p className="text-sm leading-relaxed text-danger">{submitError}</p>
        </div>
      )}
      <div className="flex flex-col gap-2">
        <label htmlFor="invite-register-name" className="text-sm font-medium">
          {t('fields.name.label')}
        </label>
        <Input
          id="invite-register-name"
          name="name"
          type="text"
          autoComplete="name"
          enterKeyHint="next"
          placeholder={t('fields.name.placeholder')}
          required
          ref={nameRef}
          value={name}
          onChange={(event) => setValue('name', event.target.value)}
          aria-invalid={fieldErrors.name !== undefined || undefined}
          aria-describedby={describedBy('invite-register-name', fieldErrors.name)}
        />
        {fieldErrors.name !== undefined && (
          <p id="invite-register-name-error" className="text-sm text-danger">
            {fieldErrors.name}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="invite-register-email" className="text-sm font-medium">
          {t('fields.email.label')}
        </label>
        <Input
          id="invite-register-email"
          name="email"
          type="email"
          inputMode="email"
          autoComplete="email"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="next"
          required
          readOnly
          ref={emailRef}
          value={invitedEmail}
          aria-invalid={fieldErrors.email !== undefined || undefined}
          aria-describedby={describedBy(
            'invite-register-email',
            fieldErrors.email,
            tCommon('email.invitedHint'),
          )}
        />
        <p id="invite-register-email-hint" className="text-sm leading-relaxed text-ink-muted">
          {tCommon('email.invitedHint')}
        </p>
        {fieldErrors.email !== undefined && (
          <p id="invite-register-email-error" className="text-sm text-danger">
            {fieldErrors.email}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="invite-register-password" className="text-sm font-medium">
          {t('fields.password.label')}
        </label>
        <PasswordInput
          id="invite-register-password"
          name="password"
          autoComplete="new-password"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="next"
          required
          ref={passwordRef}
          value={password}
          onChange={(event) => setValue('password', event.target.value)}
          showLabel={t('passwordToggle.show')}
          hideLabel={t('passwordToggle.hide')}
          aria-invalid={fieldErrors.password !== undefined || undefined}
          aria-describedby={describedBy(
            'invite-register-password',
            fieldErrors.password,
            t('fields.password.hint'),
          )}
        />
        <p id="invite-register-password-hint" className="text-sm leading-relaxed text-ink-muted">
          {t('fields.password.hint')}
        </p>
        {fieldErrors.password !== undefined && (
          <p id="invite-register-password-error" className="text-sm text-danger">
            {fieldErrors.password}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="invite-register-password-confirmation" className="text-sm font-medium">
          {t('fields.passwordConfirmation.label')}
        </label>
        <PasswordInput
          id="invite-register-password-confirmation"
          name="password_confirmation"
          autoComplete="new-password"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="go"
          required
          ref={passwordConfirmationRef}
          value={passwordConfirmation}
          onChange={(event) => setValue('passwordConfirmation', event.target.value)}
          showLabel={t('passwordToggle.show')}
          hideLabel={t('passwordToggle.hide')}
          aria-invalid={fieldErrors.passwordConfirmation !== undefined || undefined}
          aria-describedby={describedBy(
            'invite-register-password-confirmation',
            fieldErrors.passwordConfirmation,
          )}
        />
        {fieldErrors.passwordConfirmation !== undefined && (
          <p id="invite-register-password-confirmation-error" className="text-sm text-danger">
            {fieldErrors.passwordConfirmation}
          </p>
        )}
      </div>
      <Button type="submit" variant="primary" disabled={isPending} aria-busy={isPending}>
        {isPending && <LoaderCircle aria-hidden="true" className="size-4 animate-spin" />}
        {t('invite.register.submit')}
      </Button>
      <p role="status" className="sr-only">
        {isPending ? t('invite.register.submitting') : ''}
      </p>
    </form>
  );
}
