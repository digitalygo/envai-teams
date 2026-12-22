import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { ManagementLayout } from '@/components/shell/management-layout';

export const metadata: Metadata = {
  title: 'Envai Teams',
};

type ManagementRouteLayoutProps = {
  children: ReactNode;
};

export default function ManagementRouteLayout({ children }: ManagementRouteLayoutProps) {
  return <ManagementLayout>{children}</ManagementLayout>;
}
