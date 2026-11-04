'use client';

import { LoaderCircle } from 'lucide-react';
import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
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
import { useRegisterAccount } from '@/lib/auth/hooks';

const fieldOrder: RegistrationFieldName[] = [
  'name',
  'email',
  'companyName',
  'password',
  'passwordConfirmation',
];

export function RegisterForm() {
  const t = useTranslations('registration');
  const router = useRouter();
  const [values, setValues] = useState<RegistrationValues>({
    name: '',
    email: '',
    companyName: '',
    password: '',
    passwordConfirmation: '',
  });
  const [fieldErrors, setFieldErrors] = useState<RegistrationFieldErrors>({});
  const [submitError, setSubmitError] = useState<ApiErrorKind | null>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const companyNameRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const passwordConfirmationRef = useRef<HTMLInputElement>(null);
  const submissionPendingRef = useRef(false);
  const {
    mutate: submitRegistration,
    isPending,
    status: registrationStatus,
    reset: resetRegistration,
  } = useRegisterAccount(() => values);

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
      case 'companyName':
        return companyNameRef;
      case 'password':
        return passwordRef;
      case 'passwordConfirmation':
        return passwordConfirmationRef;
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
        return t('errors.csrf');
      case 'validation':
        return t('errors.invalidData');
      case 'rateLimit':
        return t('errors.rateLimit');
      case 'network':
        return t('errors.network');
      default:
        return t('errors.server');
    }
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submissionPendingRef.current) {
      return;
    }
    setSubmitError(null);
    const errors = validateRegistrationFields(values, validationMessagesFor(t), {
      withCompanyName: true,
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
        router.replace('/login?registered=1');
      },
      onError: (error: ApiError) => {
        if (error.kind === 'validation') {
          const serverErrors: RegistrationFieldErrors = {};
          if (error.fields.email !== undefined) {
            serverErrors.email = t('errors.emailTaken');
          }
          setFieldErrors(serverErrors);
          focusFirstError(serverErrors);
        }
        setSubmitError(error.kind);
      },
      onSettled: () => {
        submissionPendingRef.current = false;
      },
    });
  }

  const { name, email, companyName, password, passwordConfirmation } = values;

  return (
    <form onSubmit={handleSubmit} noValidate className="flex flex-col gap-6">
      {submitError !== null && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3">
          <p className="text-sm leading-relaxed text-danger">{messageForKind(submitError)}</p>
        </div>
      )}
      <div className="flex flex-col gap-2">
        <label htmlFor="register-name" className="text-sm font-medium">
          {t('fields.name.label')}
        </label>
        <Input
          id="register-name"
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
          aria-describedby={describedBy('register-name', fieldErrors.name)}
        />
        {fieldErrors.name !== undefined && (
          <p id="register-name-error" className="text-sm text-danger">
            {fieldErrors.name}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="register-email" className="text-sm font-medium">
          {t('fields.email.label')}
        </label>
        <Input
          id="register-email"
          name="email"
          type="email"
          inputMode="email"
          autoComplete="email"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="next"
          placeholder={t('fields.email.placeholder')}
          required
          ref={emailRef}
          value={email}
          onChange={(event) => setValue('email', event.target.value)}
          aria-invalid={fieldErrors.email !== undefined || undefined}
          aria-describedby={describedBy('register-email', fieldErrors.email)}
        />
        {fieldErrors.email !== undefined && (
          <p id="register-email-error" className="text-sm text-danger">
            {fieldErrors.email}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="register-company-name" className="text-sm font-medium">
          {t('fields.companyName.label')}
        </label>
        <Input
          id="register-company-name"
          name="company_name"
          type="text"
          autoComplete="organization"
          enterKeyHint="next"
          placeholder={t('fields.companyName.placeholder')}
          required
          ref={companyNameRef}
          value={companyName}
          onChange={(event) => setValue('companyName', event.target.value)}
          aria-invalid={fieldErrors.companyName !== undefined || undefined}
          aria-describedby={describedBy('register-company-name', fieldErrors.companyName)}
        />
        {fieldErrors.companyName !== undefined && (
          <p id="register-company-name-error" className="text-sm text-danger">
            {fieldErrors.companyName}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="register-password" className="text-sm font-medium">
          {t('fields.password.label')}
        </label>
        <PasswordInput
          id="register-password"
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
            'register-password',
            fieldErrors.password,
            t('fields.password.hint'),
          )}
        />
        <p id="register-password-hint" className="text-sm leading-relaxed text-ink-muted">
          {t('fields.password.hint')}
        </p>
        {fieldErrors.password !== undefined && (
          <p id="register-password-error" className="text-sm text-danger">
            {fieldErrors.password}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="register-password-confirmation" className="text-sm font-medium">
          {t('fields.passwordConfirmation.label')}
        </label>
        <PasswordInput
          id="register-password-confirmation"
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
            'register-password-confirmation',
            fieldErrors.passwordConfirmation,
          )}
        />
        {fieldErrors.passwordConfirmation !== undefined && (
          <p id="register-password-confirmation-error" className="text-sm text-danger">
            {fieldErrors.passwordConfirmation}
          </p>
        )}
      </div>
      <Button type="submit" variant="primary" disabled={isPending} aria-busy={isPending}>
        {isPending && <LoaderCircle aria-hidden="true" className="size-4 animate-spin" />}
        {t('submit')}
      </Button>
      <p role="status" className="sr-only">
        {isPending ? t('submitting') : ''}
      </p>
    </form>
  );
}
