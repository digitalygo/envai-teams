import { z } from 'zod';

export const projectSkillSchema = z.object({
  id: z.string().min(1),
  project_id: z.string().min(1),
  created_by_user_id: z.string().nullable(),
  name: z.string(),
  description: z.string().nullable(),
  content: z.string(),
  created_at: z.string(),
  updated_at: z.string(),
});

export type ProjectSkill = z.infer<typeof projectSkillSchema>;

export const projectSkillListSchema = z.array(projectSkillSchema);
