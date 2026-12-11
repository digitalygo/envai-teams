'use client';

import { useQuery, useQueryClient } from '@tanstack/react-query';
import { usePathname, useRouter, useSearchParams } from 'next/navigation';
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  type ReactNode,
} from 'react';
import type { ApiError } from '@/lib/api/errors';
import type { AuthUser } from '@/lib/auth/schemas';
import { confirmNavigationLeave, registerNavigationGuard } from '@/lib/tenancy/navigation-guard';
import { canCreateCompanyProject } from '@/lib/tenancy/project-creation';
import {
  clearManagementCache,
  managementQueryKey,
  managementRootKey,
  projectListQueryKey,
  type TenancyScope,
} from '@/lib/tenancy/query-keys';
import { listCompanies, listCompanyProjects } from '@/lib/tenancy/service';
import type { Company, Project } from '@/lib/tenancy/schemas';

export { clearManagementCache, managementQueryKey };
export type { TenancyScope };

export const scopeQueryParams = ['company', 'project'] as const;

export type ProjectContextStatus =
  | 'loading'
  | 'empty-companies'
  | 'company-not-found'
  | 'no-projects'
  | 'project-not-found'
  | 'error'
  | 'ready';

export type ProjectContextValue = {
  status: ProjectContextStatus;
  pending: boolean;
  error: ApiError | null;
  emailVerified: boolean;
  companies: Company[];
  projects: Project[];
  companyId: string | null;
  projectId: string | null;
  company: Company | null;
  project: Project | null;
  scope: TenancyScope | null;
  scopeKey: string | null;
  canCreateProject: boolean;
  createProjectHref: string | null;
  selectCompany: (companyId: string) => void;
  selectProject: (projectId: string) => void;
  hrefFor: (path: string, extraParams?: Readonly<Record<string, string>>) => string;
  companyHrefFor: (path: string, extraParams?: Readonly<Record<string, string>>) => string;
  projectHrefFor: (path: string, extraParams?: Readonly<Record<string, string>>) => string;
  reload: () => void;
};

const ProjectContext = createContext<ProjectContextValue | null>(null);

const emptyProjects: Project[] = [];

export function useProjectContext(): ProjectContextValue {
  const value = useContext(ProjectContext);
  if (value === null) {
    throw new Error('useProjectContext must be used inside ProjectProvider');
  }
  return value;
}

function isExplicitlyRequested(requestedId: string | null): boolean {
  return requestedId !== null && requestedId !== '';
}

export function resolveCompanyId(args: {
  companies: Company[];
  requestedId: string | null;
}): string | null {
  if (isExplicitlyRequested(args.requestedId)) {
    return args.companies.find((company) => company.id === args.requestedId)?.id ?? null;
  }
  return args.companies[0]?.id ?? null;
}

export function resolveProjectId(args: {
  projects: Project[];
  requestedId: string | null;
}): string | null {
  if (isExplicitlyRequested(args.requestedId)) {
    return args.projects.find((project) => project.id === args.requestedId)?.id ?? null;
  }
  return args.projects[0]?.id ?? null;
}

export function buildScopedHref(args: {
  path: string;
  searchParams: URLSearchParams;
  companyId?: string | null;
  projectId?: string | null;
  extraParams?: Readonly<Record<string, string>>;
}): string {
  const params = new URLSearchParams();
  const resolvedScope: Record<(typeof scopeQueryParams)[number], string | null> = {
    company: args.companyId === undefined ? args.searchParams.get('company') : args.companyId,
    project: args.projectId === undefined ? args.searchParams.get('project') : args.projectId,
  };
  for (const key of scopeQueryParams) {
    const value = resolvedScope[key];
    if (value !== null && value !== '') {
      params.set(key, value);
    }
  }
  for (const [key, value] of Object.entries(args.extraParams ?? {})) {
    params.set(key, value);
  }
  const query = params.toString();
  return query === '' ? args.path : `${args.path}?${query}`;
}

export function scopeKeyFor(scope: TenancyScope | null): string | null {
  return scope === null ? null : `${scope.companyId}:${scope.projectId}`;
}

export type DraftGuardOptions = {
  dirty: boolean;
  message: string;
  pending?: boolean;
};

export type DraftGuard = {
  confirmLeave: () => boolean;
};

export function useDraftGuard(options: DraftGuardOptions): DraftGuard {
  const { dirty, message, pending = false } = options;

  useEffect(() => {
    if (!dirty) {
      return;
    }
    function handleBeforeUnload(event: BeforeUnloadEvent) {
      event.preventDefault();
      event.returnValue = message;
    }
    window.addEventListener('beforeunload', handleBeforeUnload);
    return () => window.removeEventListener('beforeunload', handleBeforeUnload);
  }, [dirty, message]);

  const confirmLeave = useCallback(() => {
    if (pending) {
      return false;
    }
    return dirty ? window.confirm(message) : true;
  }, [dirty, message, pending]);

  useEffect(() => {
    if (!dirty && !pending) {
      return;
    }
    return registerNavigationGuard({ pending, confirmLeave });
  }, [dirty, pending, confirmLeave]);

  return useMemo(() => ({ confirmLeave }), [confirmLeave]);
}

export type ProjectProviderProps = {
  user: AuthUser;
  children: ReactNode;
  projectScoped?: boolean;
};

export function ProjectProvider({ user, children, projectScoped = true }: ProjectProviderProps) {
  const router = useRouter();
  const pathname = usePathname();
  const searchParams = useSearchParams();
  const queryClient = useQueryClient();
  const requestedCompanyId = searchParams.get('company');
  const requestedProjectId = searchParams.get('project');

  const companiesQuery = useQuery<Company[], ApiError>({
    queryKey: managementQueryKey(null, 'companies'),
    queryFn: ({ signal }) => listCompanies({ signal }),
    enabled: user.email_verified,
    refetchOnWindowFocus: true,
    refetchOnReconnect: true,
  });

  const companies = useMemo(() => companiesQuery.data ?? [], [companiesQuery.data]);
  const companyId = useMemo(
    () => resolveCompanyId({ companies, requestedId: requestedCompanyId }),
    [companies, requestedCompanyId],
  );

  const projectsQuery = useQuery<Project[], ApiError>({
    queryKey: projectListQueryKey(companyId),
    queryFn: ({ signal }) => listCompanyProjects({ companyId: companyId ?? '', signal }),
    enabled: companyId !== null,
    refetchOnWindowFocus: true,
    refetchOnReconnect: true,
  });

  const projects = companyId === null ? emptyProjects : (projectsQuery.data ?? emptyProjects);
  const projectId = useMemo(() => {
    if (companyId === null) {
      return null;
    }
    if (!projectScoped && !isExplicitlyRequested(requestedProjectId)) {
      return null;
    }
    return resolveProjectId({ projects, requestedId: requestedProjectId });
  }, [projects, requestedProjectId, companyId, projectScoped]);

  const company = companies.find((candidate) => candidate.id === companyId) ?? null;
  const project = projects.find((candidate) => candidate.id === projectId) ?? null;
  const scope = useMemo<TenancyScope | null>(
    () => (companyId !== null && projectId !== null ? { companyId, projectId } : null),
    [companyId, projectId],
  );
  const scopeKey = scopeKeyFor(scope);

  const canCreateProject = canCreateCompanyProject({
    company,
    emailVerified: user.email_verified,
    isSuperAdmin: user.is_super_admin,
  });

  const createProjectHref = useMemo(() => {
    if (companyId === null) {
      return null;
    }
    return buildScopedHref({
      path: '/projects/new',
      searchParams: new URLSearchParams(searchParams.toString()),
      companyId,
      projectId: null,
    });
  }, [companyId, searchParams]);

  const error = companiesQuery.error ?? (projectScoped ? projectsQuery.error : null);
  const requestedCompanyMissing = isExplicitlyRequested(requestedCompanyId) && companyId === null;
  const requestedProjectMissing = isExplicitlyRequested(requestedProjectId) && projectId === null;
  const status: ProjectContextStatus = (() => {
    if (
      companiesQuery.isPending ||
      (projectScoped && companyId !== null && projectsQuery.isPending)
    ) {
      return 'loading';
    }
    if (error !== null) {
      return 'error';
    }
    if (companyId === null) {
      return requestedCompanyMissing ? 'company-not-found' : 'empty-companies';
    }
    if (projectId === null) {
      return requestedProjectMissing ? 'project-not-found' : 'no-projects';
    }
    return 'ready';
  })();

  const hrefFor = useCallback(
    (path: string, extraParams?: Readonly<Record<string, string>>) =>
      buildScopedHref({
        path,
        searchParams: new URLSearchParams(searchParams.toString()),
        companyId: companyId ?? undefined,
        projectId: projectId ?? undefined,
        extraParams,
      }),
    [searchParams, companyId, projectId],
  );

  const companyHrefFor = useCallback(
    (path: string, extraParams?: Readonly<Record<string, string>>) =>
      buildScopedHref({
        path,
        searchParams: new URLSearchParams(searchParams.toString()),
        companyId: companyId ?? undefined,
        projectId: null,
        extraParams,
      }),
    [searchParams, companyId],
  );

  const projectHrefFor = useCallback(
    (path: string, extraParams?: Readonly<Record<string, string>>) =>
      buildScopedHref({
        path,
        searchParams: new URLSearchParams(searchParams.toString()),
        companyId: companyId ?? undefined,
        projectId: projectId ?? projects[0]?.id ?? null,
        extraParams,
      }),
    [searchParams, companyId, projectId, projects],
  );

  const selectCompany = useCallback(
    (nextCompanyId: string) => {
      if (!confirmNavigationLeave()) {
        return;
      }
      router.replace(
        buildScopedHref({
          path: pathname,
          searchParams: new URLSearchParams(searchParams.toString()),
          companyId: nextCompanyId,
          projectId: null,
        }),
      );
    },
    [pathname, router, searchParams],
  );

  const selectProject = useCallback(
    (nextProjectId: string) => {
      if (!confirmNavigationLeave()) {
        return;
      }
      router.replace(
        buildScopedHref({
          path: pathname,
          searchParams: new URLSearchParams(searchParams.toString()),
          companyId: companyId ?? undefined,
          projectId: nextProjectId,
        }),
      );
    },
    [pathname, router, searchParams, companyId],
  );

  const reload = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: managementRootKey });
  }, [queryClient]);

  useEffect(() => {
    if (!projectScoped || scope === null) {
      return;
    }
    const target = buildScopedHref({
      path: pathname,
      searchParams: new URLSearchParams(searchParams.toString()),
      companyId: scope.companyId,
      projectId: scope.projectId,
    });
    const current = buildScopedHref({
      path: pathname,
      searchParams: new URLSearchParams(searchParams.toString()),
    });
    if (target !== current) {
      router.replace(target);
    }
  }, [projectScoped, scope, pathname, router, searchParams]);

  const previousScope = useRef<TenancyScope | null>(null);
  useEffect(() => {
    const previous = previousScope.current;
    previousScope.current = scope;
    if (previous === null || scopeKeyFor(previous) === scopeKey) {
      return;
    }
    void clearManagementCache(queryClient, { scope: previous });
  }, [scope, scopeKey, queryClient]);

  const value = useMemo<ProjectContextValue>(
    () => ({
      status,
      pending: status === 'loading',
      error,
      emailVerified: user.email_verified,
      companies,
      projects,
      companyId,
      projectId,
      company,
      project,
      scope,
      scopeKey,
      canCreateProject,
      createProjectHref,
      selectCompany,
      selectProject,
      hrefFor,
      companyHrefFor,
      projectHrefFor,
      reload,
    }),
    [
      status,
      error,
      user.email_verified,
      companies,
      projects,
      companyId,
      projectId,
      company,
      project,
      scope,
      scopeKey,
      canCreateProject,
      createProjectHref,
      selectCompany,
      selectProject,
      hrefFor,
      companyHrefFor,
      projectHrefFor,
      reload,
    ],
  );

  return <ProjectContext.Provider value={value}>{children}</ProjectContext.Provider>;
}
