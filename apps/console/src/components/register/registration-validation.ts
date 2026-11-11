import {
  registrationEmailIsValid,
  registrationEmailMaxLength,
  registrationNameMaxLength,
  registrationPasswordMaxLength,
  registrationPasswordMinLength,
  registrationPasswordsMatch,
} from '@/lib/auth/schemas';

export type RegistrationValues = {
  name: string;
  email: string;
  companyName: string;
  password: string;
  passwordConfirmation: string;
};

export type RegistrationFieldName = keyof RegistrationValues;

export type RegistrationFieldErrors = Partial<Record<RegistrationFieldName, string>>;

export type RegistrationValidationMessages = {
  nameRequired: string;
  nameInvalid: string;
  emailRequired: string;
  emailInvalid: string;
  emailTooLong: string;
  companyNameRequired: string;
  companyNameInvalid: string;
  passwordRequired: string;
  passwordTooShort: string;
  passwordTooLong: string;
  passwordConfirmationRequired: string;
  passwordMismatch: string;
};

export type ValidateRegistrationOptions = {
  withCompanyName: boolean;
};

export function validationMessagesFor(t: (key: string) => string): RegistrationValidationMessages {
  return {
    nameRequired: t('errors.nameRequired'),
    nameInvalid: t('errors.nameInvalid'),
    emailRequired: t('errors.emailRequired'),
    emailInvalid: t('errors.emailInvalid'),
    emailTooLong: t('errors.emailTooLong'),
    companyNameRequired: t('errors.companyNameRequired'),
    companyNameInvalid: t('errors.companyNameInvalid'),
    passwordRequired: t('errors.passwordRequired'),
    passwordTooShort: t('errors.passwordTooShort'),
    passwordTooLong: t('errors.passwordTooLong'),
    passwordConfirmationRequired: t('errors.passwordConfirmationRequired'),
    passwordMismatch: t('errors.passwordMismatch'),
  };
}

export function describedBy(
  baseId: string,
  error: string | undefined,
  hint?: string,
): string | undefined {
  const ids = [
    hint === undefined ? null : `${baseId}-hint`,
    error === undefined ? null : `${baseId}-error`,
  ].filter((value): value is string => value !== null);
  return ids.length > 0 ? ids.join(' ') : undefined;
}

export function validateRegistrationFields(
  values: RegistrationValues,
  messages: RegistrationValidationMessages,
  options: ValidateRegistrationOptions,
): RegistrationFieldErrors {
  const errors: RegistrationFieldErrors = {};
  const trimmedName = values.name.trim();
  const trimmedEmail = values.email.trim();
  const trimmedCompanyName = values.companyName.trim();

  if (trimmedName === '') {
    errors.name = messages.nameRequired;
  } else if (trimmedName.length > registrationNameMaxLength) {
    errors.name = messages.nameInvalid;
  }

  if (trimmedEmail === '') {
    errors.email = messages.emailRequired;
  } else if (trimmedEmail.length > registrationEmailMaxLength) {
    errors.email = messages.emailTooLong;
  } else if (!registrationEmailIsValid(trimmedEmail)) {
    errors.email = messages.emailInvalid;
  }

  if (options.withCompanyName) {
    if (trimmedCompanyName === '') {
      errors.companyName = messages.companyNameRequired;
    } else if (trimmedCompanyName.length > registrationNameMaxLength) {
      errors.companyName = messages.companyNameInvalid;
    }
  }

  if (values.password === '') {
    errors.password = messages.passwordRequired;
  } else if (values.password.length < registrationPasswordMinLength) {
    errors.password = messages.passwordTooShort;
  } else if (values.password.length > registrationPasswordMaxLength) {
    errors.password = messages.passwordTooLong;
  }

  if (values.passwordConfirmation === '') {
    errors.passwordConfirmation = messages.passwordConfirmationRequired;
  } else if (!registrationPasswordsMatch(values.password, values.passwordConfirmation)) {
    errors.passwordConfirmation = messages.passwordMismatch;
  }

  return errors;
}
