import { z } from 'zod';
import { readResource } from '@/lib/api/request';

const endpoint = z.object({
  tag: z.string(),
  name: z.string(),
  provider_name: z.string(),
  latency_p50_seconds: z.number().nonnegative().nullable(),
  throughput_p50_tokens_per_second: z.number().nonnegative().nullable(),
  uptime_percentage: z.number().min(0).max(100).nullable(),
});
const endpointInventory = z.object({ openrouter_endpoints: z.array(endpoint).nullable() });

export type OpenRouterEndpoint = z.infer<typeof endpoint>;

export const canListModelEndpoints = (id: string) =>
  id.length <= 128 && /^[a-z0-9][a-z0-9_.-]*\/[a-z0-9][a-z0-9_.-]*$/i.test(id);

export async function listModelEndpoints(id: string, projectId: string, signal?: AbortSignal) {
  const path = id.split('/').map(encodeURIComponent).join('/');
  return (
    await readResource({
      path: `/models/${path}/endpoints`,
      projectId,
      signal,
      schema: endpointInventory,
      envelope: 'raw',
    })
  ).openrouter_endpoints;
}
