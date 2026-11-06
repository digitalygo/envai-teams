import type { ReactNode } from 'react';
import { ManagementLayout } from '@/components/shell/management-layout';

type ManagementRouteLayoutProps = {
  children: ReactNode;
};

export default function ManagementRouteLayout({ children }: ManagementRouteLayoutProps) {
  return <ManagementLayout>{children}</ManagementLayout>;
}
