import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { render, type RenderOptions, type RenderResult } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { SaveOutcomeProvider } from '@/components/save-outcome';
import { apiClient } from '@/lib/api/client';
import { createQueryClient } from '@/lib/api/query-client';
import { messages } from '@/i18n/messages';
import type { AuthUser } from '@/lib/auth/schemas';
import type { Company, Project } from '@/lib/tenancy/schemas';
import { createTenancyMockApi, type TenancyMockApi, type TenancyMockOptions } from './tenancy-mock';

export const testUser: AuthUser = {
  id: 'usr_01j5abcdefghjkmnpqrstvwxyz',
  name: 'Ada Lovelace',
  email: 'ada@example.com',
  email_verified: true,
  email_verified_at: '2026-03-04T10:15:00.000000Z',
  is_super_admin: false,
};

export const unverifiedUser: AuthUser = {
  ...testUser,
  id: 'usr_01j6abcdefghjkmnpqrstvwxyz',
  name: 'Grace Hopper',
  email: 'grace@example.com',
  email_verified: false,
  email_verified_at: null,
  is_super_admin: true,
};

export const testCompany: Company = {
  id: 'cmp_01j5abcdefghjkmnpqrstvwxyz',
  name: 'Azienda Alpha',
  created_by_user_id: testUser.id,
  role: 'admin',
  created_at: '2026-01-10T09:00:00.000000Z',
  updated_at: '2026-02-11T09:00:00.000000Z',
};

export const testProject: Project = {
  id: 'prj_01j5abcdefghjkmnpqrstvwxyz',
  company_id: testCompany.id,
  name: 'Progetto Demo',
  description: 'Progetto di collaudo per la console di gestione.',
  created_at: '2026-01-12T09:00:00.000000Z',
  updated_at: '2026-02-12T09:00:00.000000Z',
};

export const secondaryCompany: Company = {
  ...testCompany,
  id: 'cmp_01j6abcdefghjkmnpqrstvwxyz',
  name: 'Azienda Beta',
  role: 'user',
};

export const secondaryProject: Project = {
  ...testProject,
  id: 'prj_01j6abcdefghjkmnpqrstvwxyz',
  company_id: secondaryCompany.id,
  name: 'Progetto Beta',
  description: null,
};

export function setTenancyMock(options: TenancyMockOptions = {}): TenancyMockApi {
  const mock = createTenancyMockApi(options);
  apiClient.defaults.adapter = mock.adapter;
  return mock;
}

const defaultTenancyMock = createTenancyMockApi();

apiClient.defaults.adapter = defaultTenancyMock.adapter;

export function createTestQueryClient(): QueryClient {
  return createQueryClient({
    queries: {
      retry: false,
      refetchOnWindowFocus: false,
      gcTime: Number.POSITIVE_INFINITY,
      staleTime: 0,
    },
    mutations: {
      retry: false,
    },
  });
}

export function createProvidersWrapper(queryClient: QueryClient) {
  return function ProvidersWrapper({ children }: { children: ReactNode }) {
    return (
      <NextIntlClientProvider locale="it" messages={messages} timeZone="Europe/Rome">
        <QueryClientProvider client={queryClient}>
          <SaveOutcomeProvider>{children}</SaveOutcomeProvider>
        </QueryClientProvider>
      </NextIntlClientProvider>
    );
  };
}

type RenderWithProvidersOptions = Omit<RenderOptions, 'wrapper'> & {
  queryClient?: QueryClient;
};

export function renderWithProviders(
  ui: ReactElement,
  options: RenderWithProvidersOptions = {},
): RenderResult & { queryClient: QueryClient } {
  const queryClient = options.queryClient ?? createTestQueryClient();
  const result = render(ui, {
    ...options,
    wrapper: createProvidersWrapper(queryClient),
  });
  return { ...result, queryClient };
}
