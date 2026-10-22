import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { render, type RenderOptions, type RenderResult } from '@testing-library/react';
import type { ReactElement, ReactNode } from 'react';
import { messages } from '@/i18n/messages';
import type { AuthUser } from '@/lib/auth/schemas';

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

export function createTestQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: false,
        refetchOnWindowFocus: false,
        gcTime: Number.POSITIVE_INFINITY,
        staleTime: 0,
      },
      mutations: {
        retry: false,
      },
    },
  });
}

export function createProvidersWrapper(queryClient: QueryClient) {
  return function ProvidersWrapper({ children }: { children: ReactNode }) {
    return (
      <NextIntlClientProvider locale="it" messages={messages} timeZone="Europe/Rome">
        <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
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
