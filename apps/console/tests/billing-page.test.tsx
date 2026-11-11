import type { ReactNode } from 'react';
import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import BillingPage from '@/app/(management)/billing/page';
import CompanyBillingSettingsPage from '@/app/(management)/settings/company/billing/page';
import ProjectSettingsPage from '@/app/(management)/settings/project/page';
import { ManagementLayout } from '@/components/shell/management-layout';

const navigation = vi.hoisted(() => ({
  pathname: '/billing',
}));

vi.mock('next/navigation', () => ({
  useRouter: () => ({ replace: vi.fn(), push: vi.fn(), prefetch: vi.fn(), back: vi.fn() }),
  usePathname: () => navigation.pathname,
  useSearchParams: () => new URLSearchParams(''),
}));

vi.mock('@/components/shell/management-shell', () => ({
  ManagementShell: ({
    children,
    projectScoped = true,
  }: {
    children: ReactNode;
    projectScoped?: boolean;
  }) => (
    <div data-testid="management-shell" data-project-scoped={String(projectScoped)}>
      {children}
    </div>
  ),
}));

vi.mock('@/components/settings/billing-bookmark-redirect', () => ({
  BillingBookmarkRedirect: () => <div data-testid="billing-bookmark-redirect" />,
}));

vi.mock('@/components/billing/billing-view', () => ({
  BillingView: () => <div data-testid="billing-view" />,
}));

vi.mock('@/components/settings/project-settings-view', () => ({
  ProjectSettingsView: () => <div data-testid="project-settings-view" />,
}));

function renderRoute(pathname: string, page: ReactNode) {
  navigation.pathname = pathname;
  render(<ManagementLayout>{page}</ManagementLayout>);
}

beforeEach(() => {
  navigation.pathname = '/billing';
});

describe('settings routes', () => {
  it('keeps the old billing route as a company-scoped bookmark redirect', () => {
    renderRoute('/billing', <BillingPage />);

    const shell = screen.getByTestId('management-shell');
    expect(shell).toHaveAttribute('data-project-scoped', 'false');
    expect(shell).toContainElement(screen.getByTestId('billing-bookmark-redirect'));
    expect(screen.queryByTestId('billing-view')).toBeNull();
  });

  it('renders company billing in a shell that does not require a project', () => {
    renderRoute('/settings/company/billing', <CompanyBillingSettingsPage />);

    const shell = screen.getByTestId('management-shell');
    expect(shell).toHaveAttribute('data-project-scoped', 'false');
    expect(shell).toContainElement(screen.getByTestId('billing-view'));
  });

  it('renders project settings in the project-scoped shell', () => {
    renderRoute('/settings/project', <ProjectSettingsPage />);

    const shell = screen.getByTestId('management-shell');
    expect(shell).toHaveAttribute('data-project-scoped', 'true');
    expect(shell).toContainElement(screen.getByTestId('project-settings-view'));
  });
});
