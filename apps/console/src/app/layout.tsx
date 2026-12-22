import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { Providers } from '@/app/providers';
import { locale, messages } from '@/i18n/messages';
import { appearanceBootScript } from '@/lib/theme/appearance';
import './globals.css';

export const metadata: Metadata = {
  title: messages.common.meta.title,
  description: messages.common.meta.description,
  icons: { icon: { url: '/console/brand/favicon.ico', type: 'image/x-icon', sizes: '32x32' } },
};

type RootLayoutProps = {
  children: ReactNode;
};

export default function RootLayout({ children }: RootLayoutProps) {
  return (
    <html lang={locale}>
      <head>
        <script dangerouslySetInnerHTML={{ __html: appearanceBootScript }} />
      </head>
      <body className="min-h-dvh bg-page font-sans text-ink antialiased">
        <Providers messages={messages}>{children}</Providers>
      </body>
    </html>
  );
}
