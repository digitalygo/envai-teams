import { z } from 'zod';
import { laravelPageSchema, mutateResource, readResource } from '@/lib/api/request';
import { companySchema, projectSchema, type Company, type Project } from '@/lib/tenancy/schemas';

const listPageSize = 100;
const maxListPages = 50;

const companiesPageSchema = laravelPageSchema(companySchema);
const projectsPageSchema = laravelPageSchema(projectSchema);

type ListPage<Item> = {
  data: Item[];
  meta: { current_page: number; last_page: number; per_page: number; total: number };
};

async function readEveryPage<Item>(args: {
  path: string;
  schema: z.ZodType<ListPage<Item>>;
  signal?: AbortSignal;
}): Promise<Item[]> {
  const items: Item[] = [];
  let page = 1;
  let lastPage = 1;
  do {
    const result = await readResource({
      path: args.path,
      schema: args.schema,
      params: { page, per_page: listPageSize },
      signal: args.signal,
    });
    items.push(...result.data);
    lastPage = result.meta.last_page;
    page += 1;
  } while (page <= lastPage && page <= maxListPages);
  return items;
}

export async function listCompanies(args: { signal?: AbortSignal } = {}): Promise<Company[]> {
  return readEveryPage<Company>({
    path: '/companies',
    schema: companiesPageSchema,
    signal: args.signal,
  });
}

export async function listCompanyProjects(args: {
  companyId: string;
  signal?: AbortSignal;
}): Promise<Project[]> {
  return readEveryPage<Project>({
    path: `/companies/${encodeURIComponent(args.companyId)}/projects`,
    schema: projectsPageSchema,
    signal: args.signal,
  });
}

export function createCompanyProject(args: { companyId: string; body: unknown }): Promise<Project> {
  return mutateResource({
    method: 'post',
    path: `/companies/${encodeURIComponent(args.companyId)}/projects`,
    body: args.body,
    schema: projectSchema,
    envelope: 'wrapped',
  });
}
