import { z } from 'zod';

export const companyRoleSchema = z.enum(['user', 'admin']);

export type CompanyRole = z.infer<typeof companyRoleSchema>;

export const companySchema = z.object({
  id: z.string().min(1),
  name: z.string().min(1),
  created_by_user_id: z.string().nullish(),
  role: companyRoleSchema.nullish(),
  created_at: z.string().nullish(),
  updated_at: z.string().nullish(),
});

export type Company = z.infer<typeof companySchema>;

export const projectSchema = z.object({
  id: z.string().min(1),
  company_id: z.string().min(1),
  name: z.string().min(1),
  description: z.string().nullish(),
  created_at: z.string().nullish(),
  updated_at: z.string().nullish(),
});

export type Project = z.infer<typeof projectSchema>;
