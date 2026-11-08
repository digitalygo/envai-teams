import { z } from 'zod';

export const projectAssignmentSchema = z.object({
  id: z.string().min(1),
  company_id: z.string().min(1),
  project_id: z.string().min(1),
  user_id: z.string().min(1),
  name: z.string().nullable(),
  email: z.string().nullable(),
  created_at: z.string().min(1),
  updated_at: z.string().min(1),
});

export const projectAssignmentPageSchema = z.object({
  data: z.array(projectAssignmentSchema),
  meta: z.object({
    current_page: z.number().int().min(1),
    last_page: z.number().int().min(1),
    per_page: z.number().int().positive(),
    total: z.number().int().min(0),
  }),
});

export type ProjectAssignment = z.infer<typeof projectAssignmentSchema>;
export type ProjectAssignmentPage = z.infer<typeof projectAssignmentPageSchema>;
