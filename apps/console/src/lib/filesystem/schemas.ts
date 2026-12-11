import { z } from 'zod';
import { responsePathToRequestPath } from './paths';

const fileDescriptorShape = {
  path: z.string(),
  name: z.string(),
  type: z.enum(['file', 'directory']),
  size: z.number().int().nonnegative(),
  modified_at: z.string().nullable(),
  mime_type: z.string().nullable(),
};

const responseFileDescriptorSchema = z
  .object(fileDescriptorShape)
  .transform((descriptor, context) => {
    const path = responsePathToRequestPath(descriptor.path);
    if (path === null) {
      context.addIssue({ code: 'custom', message: 'Invalid filesystem response path.' });
      return z.NEVER;
    }
    return { ...descriptor, path };
  });

export const workspaceFileSchema = z
  .object({
    ...fileDescriptorShape,
    entries: z.array(responseFileDescriptorSchema).optional(),
    content: z.string().optional(),
  })
  .transform((file, context) => {
    const path = responsePathToRequestPath(file.path);
    if (path === null) {
      context.addIssue({ code: 'custom', message: 'Invalid filesystem response path.' });
      return z.NEVER;
    }
    return { ...file, path };
  });

export type WorkspaceFile = z.infer<typeof workspaceFileSchema>;
