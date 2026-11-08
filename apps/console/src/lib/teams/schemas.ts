import { z } from 'zod';

export const teamMemberSchema = z.looseObject({
  agent_definition_id: z.string().min(1),
  name: z.string(),
  position: z.number(),
  role: z.string().nullish(),
});

export type TeamMember = z.infer<typeof teamMemberSchema>;

export const teamSchema = z.object({
  id: z.string().min(1),
  project_id: z.string().min(1),
  created_by_user_id: z.string().nullish(),
  name: z.string(),
  description: z.string().nullish(),
  orchestrator_id: z.string().min(1),
  members: z.array(teamMemberSchema),
  created_at: z.string(),
  updated_at: z.string(),
});

export type Team = z.infer<typeof teamSchema>;
