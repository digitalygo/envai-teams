import { z } from 'zod';

export const companyMemberRoleSchema = z.enum(['user', 'admin']);

export const companyMemberSchema = z.object({
  id: z.string().min(1),
  company_id: z.string().min(1),
  user_id: z.string().min(1),
  name: z.string().nullable(),
  email: z.string().nullable(),
  role: companyMemberRoleSchema,
  created_at: z.string().min(1),
  updated_at: z.string().min(1),
});

export const companyMemberPageSchema = z.object({
  data: z.array(companyMemberSchema),
  meta: z.object({
    current_page: z.number().int().min(1),
    last_page: z.number().int().min(1),
    per_page: z.number().int().positive(),
    total: z.number().int().min(0),
  }),
});

export const companyMemberRoleUpdateSchema = z
  .object({
    role: companyMemberRoleSchema,
  })
  .strict();

export type CompanyMember = z.infer<typeof companyMemberSchema>;
export type CompanyMemberPage = z.infer<typeof companyMemberPageSchema>;
export type CompanyMemberRole = z.infer<typeof companyMemberRoleSchema>;
export type CompanyMemberRoleUpdate = z.infer<typeof companyMemberRoleUpdateSchema>;
