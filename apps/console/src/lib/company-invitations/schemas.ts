import { z } from 'zod';

export const companyInvitationRoleSchema = z.enum(['user', 'admin']);
export const companyInvitationStatusSchema = z.enum(['pending', 'accepted', 'expired', 'revoked']);

export const companyInvitationSchema = z.object({
  id: z.string().min(1),
  company_id: z.string().min(1),
  email: z.string().email(),
  role: companyInvitationRoleSchema,
  status: companyInvitationStatusSchema,
  expires_at: z.string().min(1),
  accepted_user_id: z.string().nullable(),
  accepted_at: z.string().nullable(),
  invited_by_user_id: z.string().nullable(),
  created_at: z.string().min(1),
  updated_at: z.string().min(1),
});

export const companyInvitationPageSchema = z.object({
  data: z.array(companyInvitationSchema),
  meta: z.object({
    current_page: z.number().int().min(1),
    last_page: z.number().int().min(1),
    per_page: z.number().int().positive(),
    total: z.number().int().min(0),
  }),
});

export const companyInvitationCreateSchema = z.object({
  email: z.string().trim().email(),
  role: companyInvitationRoleSchema,
});

export type CompanyInvitation = z.infer<typeof companyInvitationSchema>;
export type CompanyInvitationPage = z.infer<typeof companyInvitationPageSchema>;
export type CompanyInvitationRole = z.infer<typeof companyInvitationRoleSchema>;
export type CompanyInvitationStatus = z.infer<typeof companyInvitationStatusSchema>;
export type CompanyInvitationCreate = z.infer<typeof companyInvitationCreateSchema>;
