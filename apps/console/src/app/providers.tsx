'use client';

import { QueryClientProvider } from '@tanstack/react-query';
import { NextIntlClientProvider } from 'next-intl';
import { useState, type ReactNode } from 'react';
import { AppearanceBoundary } from '@/components/theme/appearance-boundary';
import { createQueryClient } from '@/lib/api/query-client';
import { locale, type Messages } from '@/i18n/messages';

type ProvidersProps = {
  messages: Messages;
  children: ReactNode;
};

export function Providers({ messages, children }: ProvidersProps) {
  const [queryClient] = useState(() =>
    createQueryClient({
      queries: {
        retry: false,
        refetchOnWindowFocus: false,
        staleTime: 30_000,
      },
      mutations: {
        retry: false,
        gcTime: 0,
      },
    }),
  );

  return (
    <NextIntlClientProvider locale={locale} messages={messages} timeZone="Europe/Rome">
      <AppearanceBoundary />
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    </NextIntlClientProvider>
  );
}
