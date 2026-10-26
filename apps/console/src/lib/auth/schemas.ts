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

export const loginEmailSchema = z.email();

export const loginCredentialsSchema = z.object({
  email: z.string().trim().min(1),
  password: z.string().min(1),
});

export type LoginCredentials = z.infer<typeof loginCredentialsSchema>;
