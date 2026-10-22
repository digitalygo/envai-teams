import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { Providers } from '@/app/providers';
import { locale, messages } from '@/i18n/messages';
import './globals.css';

export const metadata: Metadata = {
  title: messages.common.meta.title,
  description: messages.common.meta.description,
};

type RootLayoutProps = {
  children: ReactNode;
};

export default function RootLayout({ children }: RootLayoutProps) {
  return (
    <html lang={locale}>
      <body className="min-h-dvh bg-page font-sans text-ink antialiased">
        <Providers messages={messages}>{children}</Providers>
      </body>
    </html>
  );
}
