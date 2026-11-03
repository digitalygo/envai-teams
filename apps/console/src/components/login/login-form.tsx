'use client';

import { useTranslations } from 'next-intl';
import { useRouter } from 'next/navigation';
import { LoaderCircle } from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { PasswordInput } from '@/components/ui/password-input';
import type { ApiErrorKind } from '@/lib/api/errors';
import { useLogin } from '@/lib/auth/hooks';
import { loginEmailSchema, type LoginCredentials } from '@/lib/auth/schemas';

type FieldName = 'email' | 'password';
type FieldErrors = Partial<Record<FieldName, string>>;

type LoginFormProps = {
  onLoginStart?: () => void;
  onLoginSuccess?: () => void;
};

export function LoginForm({ onLoginStart, onLoginSuccess }: LoginFormProps) {
  const t = useTranslations('login');
  const router = useRouter();
  const { mutate: submitLogin, isPending, status: loginStatus, reset: resetLogin } = useLogin();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [submitError, setSubmitError] = useState<ApiErrorKind | null>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const passwordRef = useRef<HTMLInputElement>(null);
  const submissionPendingRef = useRef(false);

  useEffect(() => {
    if (loginStatus === 'success') {
      resetLogin();
    }
  }, [loginStatus, resetLogin]);

  function validate(values: LoginCredentials): FieldErrors {
    const errors: FieldErrors = {};
    const trimmedEmail = values.email.trim();
    if (trimmedEmail === '') {
      errors.email = t('errors.emailRequired');
    } else if (!loginEmailSchema.safeParse(trimmedEmail).success) {
      errors.email = t('errors.emailInvalid');
    }
    if (values.password === '') {
      errors.password = t('errors.passwordRequired');
    }
    return errors;
  }

  function messageForKind(kind: ApiErrorKind): string {
    switch (kind) {
      case 'unauthenticated':
        return t('errors.credentials');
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
    const values: LoginCredentials = { email, password };
    const errors = validate(values);
    setFieldErrors(errors);
    if (errors.email !== undefined) {
      emailRef.current?.focus();
      return;
    }
    if (errors.password !== undefined) {
      passwordRef.current?.focus();
      return;
    }
    submissionPendingRef.current = true;
    onLoginStart?.();
    submitLogin(values, {
      onSuccess: () => {
        setEmail('');
        setPassword('');
        if (onLoginSuccess !== undefined) {
          onLoginSuccess();
          return;
        }
        router.replace('/dashboard');
      },
      onError: (error) => {
        if (error.kind === 'validation') {
          const serverErrors: FieldErrors = {};
          if (error.fields.email !== undefined) {
            serverErrors.email = t('errors.fieldInvalid');
          }
          if (error.fields.password !== undefined) {
            serverErrors.password = t('errors.fieldInvalid');
          }
          setFieldErrors(serverErrors);
        }
        setSubmitError(error.kind);
      },
      onSettled: () => {
        submissionPendingRef.current = false;
      },
    });
  }

  return (
    <form onSubmit={handleSubmit} noValidate className="flex flex-col gap-6">
      {submitError !== null && (
        <div role="alert" className="rounded-lg border border-danger/40 bg-danger-soft px-4 py-3">
          <p className="text-sm leading-relaxed text-danger">{messageForKind(submitError)}</p>
        </div>
      )}
      <div className="flex flex-col gap-2">
        <label htmlFor="login-email" className="text-sm font-medium">
          {t('email.label')}
        </label>
        <Input
          id="login-email"
          name="email"
          type="email"
          inputMode="email"
          autoComplete="email"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="next"
          placeholder={t('email.placeholder')}
          required
          ref={emailRef}
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          aria-invalid={fieldErrors.email !== undefined || undefined}
          aria-describedby={fieldErrors.email !== undefined ? 'login-email-error' : undefined}
        />
        {fieldErrors.email !== undefined && (
          <p id="login-email-error" className="text-sm text-danger">
            {fieldErrors.email}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-2">
        <label htmlFor="login-password" className="text-sm font-medium">
          {t('password.label')}
        </label>
        <PasswordInput
          id="login-password"
          name="password"
          autoComplete="current-password"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="go"
          required
          ref={passwordRef}
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          showLabel={t('password.show')}
          hideLabel={t('password.hide')}
          aria-invalid={fieldErrors.password !== undefined || undefined}
          aria-describedby={fieldErrors.password !== undefined ? 'login-password-error' : undefined}
        />
        {fieldErrors.password !== undefined && (
          <p id="login-password-error" className="text-sm text-danger">
            {fieldErrors.password}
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
