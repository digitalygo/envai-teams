import { z } from 'zod';

export const authUserSchema = z.object({
  id: z.string().min(1),
  name: z.string().min(1),
  email: z.string().min(1),
  email_verified: z.boolean(),
  email_verified_at: z.string().nullable(),
  is_super_admin: z.boolean(),
});

export type AuthUser = z.infer<typeof authUserSchema>;

export const authUserEnvelopeSchema = z.object({ data: authUserSchema });

export const csrfEnvelopeSchema = z.object({
  data: z.object({ csrf_token: z.string().min(1) }),
});

export const emailVerificationEnvelopeSchema = z.object({
  data: z.object({ email_verified: z.boolean() }),
});

export const loginEmailSchema = z.email();

export const loginCredentialsSchema = z.object({
  email: z.string().trim().min(1),
  password: z.string().min(1),
});

export type LoginCredentials = z.infer<typeof loginCredentialsSchema>;

export const registrationNameMaxLength = 255;

export const registrationEmailMaxLength = 255;

export const registrationPasswordMinLength = 8;

export const registrationPasswordMaxLength = 255;

export const registrationNameSchema = z.string().trim().min(1).max(registrationNameMaxLength);

export const registrationEmailSchema = z.string().trim().min(1).max(registrationEmailMaxLength);

export const registrationPasswordSchema = z
  .string()
  .min(registrationPasswordMinLength)
  .max(registrationPasswordMaxLength);

export const invitationTokenSchema = z.string().min(1).max(255);

export const publicRegistrationSchema = z.object({
  name: registrationNameSchema,
  email: registrationEmailSchema,
  company_name: registrationNameSchema,
  password: registrationPasswordSchema,
  password_confirmation: z.string().min(1),
});

export type PublicRegistration = z.infer<typeof publicRegistrationSchema>;

export const invitationRegistrationSchema = z.object({
  token: invitationTokenSchema,
  name: registrationNameSchema,
  email: registrationEmailSchema,
  password: registrationPasswordSchema,
  password_confirmation: z.string().min(1),
});

export type InvitationRegistration = z.infer<typeof invitationRegistrationSchema>;

export const invitationResolutionSchema = z.strictObject({
  data: z.strictObject({
    email: z.email(),
    account_exists: z.boolean(),
  }),
});

export type InvitationResolution = z.infer<typeof invitationResolutionSchema>['data'];

export function registrationEmailIsValid(email: string): boolean {
  return loginEmailSchema.safeParse(email).success;
}

export function registrationPasswordsMatch(
  password: string,
  passwordConfirmation: string,
): boolean {
  return password === passwordConfirmation;
}
