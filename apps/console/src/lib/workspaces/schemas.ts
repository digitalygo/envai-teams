import { z } from 'zod';

const workspaceMetadataSchema = z.union([z.record(z.string(), z.unknown()), z.array(z.unknown())]);

export const workspaceSchema = z.object({
  id: z.string().min(1),
  name: z.string(),
  metadata: workspaceMetadataSchema.nullable().optional(),
  created_at: z.string().nullable().optional(),
  updated_at: z.string().nullable().optional(),
});

export const workspaceListSchema = z.array(workspaceSchema);

export type Workspace = z.infer<typeof workspaceSchema>;

export function workspaceDescription(workspace: Workspace): string {
  const metadata = workspace.metadata;
  if (metadata === null || metadata === undefined || Array.isArray(metadata)) {
    return '';
  }
  const description = metadata.description;
  return typeof description === 'string' ? description : '';
}
